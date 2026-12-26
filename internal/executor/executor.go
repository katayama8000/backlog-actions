// Package executor checks out a verified commit and runs its workflows.
// It does not access the queue, run history or Backlog API.
package executor

import (
	"context"
	"fmt"
	"io"
	"path/filepath"

	"backlog-actions/internal/workspace"
)

type PullRequest struct {
	Number       int
	Base, Action string
}

// Job describes one attempt at a specific commit of a trusted repository.
type Job struct {
	Repo, Branch, SHA string
	PR                *PullRequest
	Retry             bool
}

// Checkout also supports the local webhook's checkout-only mode.
func (j Job) Checkout(ctx context.Context, dir string) error {
	if j.Retry {
		return checkoutRetry(ctx, j.Repo, j.Branch, j.SHA, dir)
	}
	return checkout(ctx, j.Repo, j.Branch, j.SHA, dir)
}

// Local runs Git and act on the current machine.
type Local struct{}

func (Local) Run(ctx context.Context, job Job, out io.Writer) error {
	temp, err := workspace.New()
	if err != nil {
		return err
	}
	defer temp.Close()
	dir := filepath.Join(temp.Path, "checkout")
	if err := job.Checkout(ctx, dir); err != nil {
		return fmt.Errorf("checkout: %w", err)
	}
	fmt.Fprintf(out, "Checked out %s\n", job.SHA)
	return runWorkflows(ctx, dir, job.Branch, job.SHA, out, job.PR)
}
