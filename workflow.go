package main

import (
	"context"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
)

func runWorkflow(ctx context.Context, dir string, output io.Writer) error {
	const workflow = ".backlog/workflows/ci.yml"
	if _, err := os.Stat(filepath.Join(dir, workflow)); errors.Is(err, os.ErrNotExist) {
		log.Print("No ci.yml found, skipping")
		return nil
	} else if err != nil {
		return err
	}

	cmd := exec.CommandContext(ctx, "act", "push", "-W", workflow,
		"-P", "ubuntu-latest=node:22-bookworm-slim",
		"--container-daemon-socket=-", "--pull=false", "--rm")
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = output, output
	err := cmd.Run()
	if cmd.ProcessState != nil {
		log.Printf("act exit code: %d", cmd.ProcessState.ExitCode())
	}
	return err
}
