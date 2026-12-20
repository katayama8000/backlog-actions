package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

var errNoWorkflow = errors.New("no ci.yml found, skipping")

func runWorkflow(ctx context.Context, dir string, output io.Writer) error {
	const workflow = ".backlog/workflows/ci.yml"
	if _, err := os.Stat(filepath.Join(dir, workflow)); errors.Is(err, os.ErrNotExist) {
		return errNoWorkflow
	} else if err != nil {
		return err
	}

	cmd := exec.CommandContext(ctx, "act", "push", "-W", workflow,
		"-P", "ubuntu-latest=node:26.15.1-trixie-slim",
		"--container-daemon-socket=-", "--pull=false", "--rm")
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = output, output
	err := cmd.Run()
	if cmd.ProcessState != nil {
		fmt.Fprintf(output, "act exit code: %d\n", cmd.ProcessState.ExitCode())
	}
	return err
}
