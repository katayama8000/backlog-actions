package ci

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

const workflowDir = ".backlog/workflows"

var errNoWorkflow = errors.New("no workflow files found, skipping")

func workflowFiles(dir string) ([]string, error) {
	for _, folder := range []string{".backlog", workflowDir} {
		info, err := os.Lstat(filepath.Join(dir, folder))
		if errors.Is(err, os.ErrNotExist) {
			return nil, errNoWorkflow
		}
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("%s must be a directory", folder)
		}
	}
	entries, err := os.ReadDir(filepath.Join(dir, workflowDir))
	if err != nil {
		return nil, err
	}
	var files []string
	for _, entry := range entries {
		ext := filepath.Ext(entry.Name())
		if entry.Type().IsRegular() && (ext == ".yml" || ext == ".yaml") {
			files = append(files, filepath.Join(workflowDir, entry.Name()))
		}
	}
	if len(files) == 0 {
		return nil, errNoWorkflow
	}
	return files, nil
}

func runWorkflows(ctx context.Context, dir string, output io.Writer) error {
	files, err := workflowFiles(dir)
	if err != nil {
		return err
	}
	var failures []error
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(failures, err)...)
		}
		if len(files) > 1 {
			fmt.Fprintf(output, "\nWorkflow file: %q\n", filepath.Base(file))
		}
		if err := runFile(ctx, dir, file, output); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", file, err))
		}
	}
	return errors.Join(failures...)
}

func runFile(ctx context.Context, dir, workflow string, output io.Writer) error {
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
