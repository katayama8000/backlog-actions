package ci

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"time"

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
	return build(repo, branch, []string{sha})
}

func build(repo, branch string, commits []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	sha, err := verifiedTip(ctx, repo, "refs/heads/"+branch, commits)
	if err != nil {
		return fmt.Errorf("verify branch tip: %w", err)
	}
	project, name, err := repositoryNames(repo)
	if err != nil {
		return err
	}
	return recordedBuild(ctx, repo, project+"/"+name, branch, sha, os.Stdout)
}

func repositoryNames(repo string) (string, string, error) {
	pattern := regexp.MustCompile(`^([a-zA-Z0-9-]+)@([a-zA-Z0-9-]+)\.git\.backlog\.(com|jp):/([A-Za-z0-9_-]+)/([A-Za-z0-9_.-]+)\.git$`)
	parts := pattern.FindStringSubmatch(repo)
	if parts == nil || parts[1] != parts[2] {
		return "", "", errors.New("expected a Backlog SSH URL such as demo@demo.git.backlog.com:/DEMO/app.git")
	}
	return parts[4], parts[5], nil
}

func recordedBuild(ctx context.Context, repo, label, branch, sha string, output io.Writer) (err error) {
	db, err := history.Open()
	if err != nil {
		return err
	}
	defer db.Close()
	source := ""
	if _, _, e := repositoryNames(repo); e == nil {
		source = repo
	}
	record, err := history.Start(db, label, branch, sha, source)
	if err != nil {
		return err
	}
	return executeBuild(ctx, repo, branch, sha, output, record, checkout)
}
func executeBuild(ctx context.Context, repo, branch, sha string, output io.Writer, record *history.RunLog, clone func(context.Context, string, string, string, string) error) (err error) {
	out := io.MultiWriter(output, record)
	defer func() {
		status := "passed"
		if errors.Is(err, errNoWorkflow) {
			status = "skipped"
			fmt.Fprintln(out, err)
			err = nil
		} else if err != nil {
			status = "failed"
			fmt.Fprintln(out, err)
		}
		saveErr := record.Finish(status)
		err = errors.Join(err, saveErr)
	}()
	dir, err := os.MkdirTemp("", "backlog-actions-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err = clone(ctx, repo, branch, sha, dir); err != nil {
		return fmt.Errorf("checkout: %w", err)
	}
	fmt.Fprintf(out, "Checked out %s\n", sha)
	return runWorkflow(ctx, dir, out)
}
