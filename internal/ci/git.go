package ci

import (
	"context"
	"errors"
	"os/exec"
	"slices"
	"strings"
)

var errTipNotReported = errors.New("current branch tip is absent from the push notification")

// verifiedTip uses a trusted repository path supplied by the caller.
// Never derive the repository URL from webhook data.
func verifiedTip(ctx context.Context, repository, ref string, commits []string) (string, error) {
	sha, err := branchTip(ctx, repository, ref)
	if err != nil {
		return "", err
	}
	if !slices.Contains(commits, sha) {
		return "", errTipNotReported
	}
	return sha, nil
}

func branchTip(ctx context.Context, repository, ref string) (string, error) {
	if !strings.HasPrefix(ref, "refs/heads/") || exec.CommandContext(ctx, "git", "check-ref-format", ref).Run() != nil {
		return "", errors.New("invalid branch ref")
	}
	out, err := exec.CommandContext(ctx, "git", "ls-remote", "--refs", "--exit-code", "--", repository, ref).Output()
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(out), "\n") {
		sha, name, ok := strings.Cut(line, "\t")
		if ok && name == ref {
			return sha, nil
		}
	}
	return "", errTipNotReported
}
