package ci

import (
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"

	"strings"
	"testing"

	"backlog-actions/internal/executor"
	"backlog-actions/internal/history"
)

func TestInvalidRunArguments(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"demo@other.git.backlog.com:/DEMO/app.git", "main", strings.Repeat("a", 40)},
		{"demo@demo.git.backlog.com:/DEMO/app.git", "main", "HEAD"},
		{"demo@demo.git.backlog.com:/DEMO/app.git", "../bad", strings.Repeat("a", 40)},
		{"-upload-pack=bad", "main", strings.Repeat("a", 40)},
	} {
		if err := Run(args); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
}

type stubExecutor struct {
	job    executor.Job
	result error
}

func (s *stubExecutor) Run(ctx context.Context, job executor.Job, out io.Writer) error {
	s.job = job
	io.WriteString(out, "step output\n")
	return s.result
}

func TestExecuteBuild(t *testing.T) {
	t.Setenv("RUNS_DB", filepath.Join(t.TempDir(), "runs.db"))
	db, err := history.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, tc := range []struct {
		status string
		result error
	}{
		{"passed", nil},
		{"skipped", executor.ErrNoWorkflow},
		{"skipped", executor.ErrNoMatch},
		{"failed", context.Canceled},
		{"failed", errors.New("checkout failed")},
	} {
		t.Run(tc.status, func(t *testing.T) {
			pr := &history.PullRequest{Number: 42, Base: "main", Action: "opened"}
			job := executor.Job{Repo: "local", Branch: "feature", SHA: "abc", Retry: true}
			record, err := history.Start(db, "DEMO/app", job.Branch, job.SHA, "", pr)
			if err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			runner := &stubExecutor{result: tc.result}
			err = executeBuild(t.Context(), runner, job, &output, record)
			if tc.status == "failed" {
				if !errors.Is(err, tc.result) {
					t.Fatalf("lost failure: %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if runner.job.PR == nil || *runner.job.PR != executor.PullRequest(*pr) {
				t.Fatal("missing PR context")
			}
			runner.job.PR = nil
			if runner.job != job {
				t.Fatal("job changed")
			}
			var status, logs string
			if err := db.QueryRow("SELECT status,output FROM runs ORDER BY id DESC LIMIT 1").Scan(&status, &logs); err != nil {
				t.Fatal(err)
			}
			want := "step output\n"
			if tc.result != nil {
				want += tc.result.Error() + "\n"
			}
			if status != tc.status || logs != want || output.String() != want {
				t.Fatalf("status=%q logs=%q output=%q", status, logs, output.String())
			}
		})
	}
}
