package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"regexp"
	"time"
)

// The repository and expected commit come from the operator, never from a webhook.
func runOnce(args []string) error {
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
	dir, err := os.MkdirTemp("", "backlog-actions-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := checkout(ctx, repo, branch, sha, dir); err != nil {
		return fmt.Errorf("checkout: %w", err)
	}
	log.Printf("Checked out %s", sha)
	return runWorkflow(ctx, dir, os.Stdout)
}

func repositoryNames(repo string) (string, string, error) {
	pattern := regexp.MustCompile(`^([a-zA-Z0-9-]+)@([a-zA-Z0-9-]+)\.git\.backlog\.(com|jp):/([A-Za-z0-9_-]+)/([A-Za-z0-9_.-]+)\.git$`)
	parts := pattern.FindStringSubmatch(repo)
	if parts == nil || parts[1] != parts[2] {
		return "", "", errors.New("expected a Backlog SSH URL such as demo@demo.git.backlog.com:/DEMO/app.git")
	}
	return parts[4], parts[5], nil
}
