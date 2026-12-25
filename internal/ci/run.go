package ci

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"time"

	"backlog-actions/internal/executor"
	"backlog-actions/internal/history"
)

// The repository and expected commit come from the operator, never from a webhook.
func Run(args []string) error {
	if len(args) != 3 {
		return errors.New("usage: backlog-actions run <backlog-ssh-url> <branch> <full-sha>")
	}
	repo, branch, sha := args[0], args[1], args[2]
	if _, _, err := repositoryNames(repo); err != nil {
		return err
	}
	if !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(sha) {
		return errors.New("expected a full 40-character commit SHA")
	}
	return build(buildJob{Repo: repo, Branch: branch, Commits: []string{sha}}, "", nil)
}

func build(job buildJob, key string, branches []string) error {
	repo, branch := job.Repo, job.Branch
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	var sha string
	var err error
	if job.PR != nil {
		if err := verifyPR(ctx, repo, key, branch, job.PR); err != nil {
			return err
		}
		if job.PR.Action == "synchronize" {
			sha, err = verifiedTip(ctx, repo, "refs/heads/"+branch, job.Commits)
		} else {
			sha, err = branchTip(ctx, repo, "refs/heads/"+branch)
		}
	} else {
		sha, err = verifiedTip(ctx, repo, "refs/heads/"+branch, job.Commits)
	}
	if err != nil {
		return fmt.Errorf("verify branch tip: %w", err)
	}
	project, name, err := repositoryNames(repo)
	if err != nil {
		return err
	}
	// Only webhook pushes fan out. A failed push workflow must not suppress PR checks.
	var prs []pullRequest
	var lookupErr error
	if job.PR == nil && key != "" {
		lookup, stop := context.WithTimeout(ctx, 30*time.Second)
		prs, lookupErr = openPRs(lookup, repo, key, branch, branches)
		stop()
	}
	result := recordedBuild(ctx, repo, project+"/"+name, branch, sha, os.Stdout, job.PR)
	if lookupErr != nil {
		return errors.Join(result, fmt.Errorf("find open PRs: %w", lookupErr))
	}
	for _, pr := range prs {
		follow := buildJob{Repo: repo, Branch: branch, PR: &pr, Commits: []string{sha}}
		if err := build(follow, key, nil); err != nil {
			result = errors.Join(result, fmt.Errorf("PR #%d: %w", pr.Number, err))
		}
	}
	return result
}

func repositoryNames(repo string) (string, string, error) {
	_, project, name, ok := history.ParseSource(repo)
	if !ok {
		return "", "", errors.New("expected a Backlog SSH URL such as demo@demo.git.backlog.com:/DEMO/app.git")
	}
	return project, name, nil
}

func recordedBuild(ctx context.Context, repo, label, branch, sha string, output io.Writer, pr *pullRequest) error {
	db, err := history.Open()
	if err != nil {
		return err
	}
	defer db.Close()
	source := ""
	if _, _, e := repositoryNames(repo); e == nil {
		source = repo
	}
	record, err := history.Start(db, label, branch, sha, source, pr)
	if err != nil {
		return err
	}
	return executeBuild(ctx, executor.Local{}, executor.Job{Repo: repo, Branch: branch, SHA: sha}, output, record)
}

// The caller owns run history and the deadline. Executors only receive the
// verified job and a stream for its output.
type buildExecutor interface {
	Run(context.Context, executor.Job, io.Writer) error
}

func executeBuild(ctx context.Context, runner buildExecutor, job executor.Job, output io.Writer, record *history.RunLog) error {
	out := io.MultiWriter(output, record)
	job.PR = (*executor.PullRequest)(record.PR)
	err := runner.Run(ctx, job, out)
	status := "passed"
	if errors.Is(err, executor.ErrNoWorkflow) || errors.Is(err, executor.ErrNoMatch) {
		status = "skipped"
		fmt.Fprintln(out, err)
		err = nil
	} else if err != nil {
		status = "failed"
		fmt.Fprintln(out, err)
	}
	return errors.Join(err, record.Finish(status))
}
