package executor

import (
	"context"
	"errors"
	"os/exec"
)

func checkout(ctx context.Context, repo, branch, sha, dir string) error {
	// --no-local makes Git honor --depth even for a local repository.
	if err := exec.CommandContext(ctx, "git", "clone", "--no-local", "--depth=1",
		"--no-checkout", "--branch", branch, "--", repo, dir).Run(); err != nil {
		return err
	}
	// Pin the verified commit even if the branch moved since ls-remote.
	return exec.CommandContext(ctx, "git", "-C", dir, "checkout", "--detach", sha).Run()
}

// A retry can target an older commit, but only within the trusted branch.
func checkoutRetry(ctx context.Context, repo, branch, sha, dir string) error {
	if err := exec.CommandContext(ctx, "git", "clone", "--single-branch", "--no-tags", "--no-checkout", "--branch", branch, "--", repo, dir).Run(); err != nil {
		return errors.New("cannot clone original branch")
	}
	if err := exec.CommandContext(ctx, "git", "-C", dir, "merge-base", "--is-ancestor", sha, "refs/remotes/origin/"+branch).Run(); err != nil {
		return errors.New("original commit is no longer on this branch")
	}
	return exec.CommandContext(ctx, "git", "-C", dir, "checkout", "--detach", sha).Run()
}
