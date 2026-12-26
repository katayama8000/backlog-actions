package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"backlog-actions/internal/workspace"
)

const workflowDir = ".backlog/workflows"

var ErrNoWorkflow = errors.New("no workflow files found, skipping")

func workflowFiles(dir string) ([]string, error) {
	for _, folder := range []string{".backlog", workflowDir} {
		info, err := os.Lstat(filepath.Join(dir, folder))
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNoWorkflow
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
		return nil, ErrNoWorkflow
	}
	return files, nil
}

func runWorkflows(ctx context.Context, dir, branch, sha string, output io.Writer, pr *PullRequest) error {
	files, err := workflowFiles(dir)
	if err != nil {
		return err
	}
	temp, err := workspace.New()
	if err != nil {
		return err
	}
	defer temp.Close()
	event, err := os.CreateTemp(temp.Path, "backlog-push-*.json")
	if err != nil {
		return err
	}

	kind := "push"
	payload := map[string]any{"ref": "refs/heads/" + branch, "after": sha}
	if pr != nil {
		kind = "pull_request"
		fmt.Fprintf(output, "PR #%d (%s): %s -> %s\n", pr.Number, pr.Action, branch, pr.Base)
		payload = map[string]any{"number": pr.Number, "action": pr.Action, "pull_request": map[string]any{"number": pr.Number, "head": map[string]string{"ref": branch, "sha": sha}, "base": map[string]string{"ref": pr.Base}}}
	}
	err = json.NewEncoder(event).Encode(payload)
	closeErr := event.Close()
	if err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	var failures []error
	ran := false
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(failures, err)...)
		}
		if len(files) > 1 {
			fmt.Fprintf(output, "\nWorkflow file: %q\n", filepath.Base(file))
		}
		match, err := matchesEvent(filepath.Join(dir, file), branch, pr)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", file, err))
			continue
		}
		if !match {
			fmt.Fprintf(output, "Skipping %q for branch %q\n", file, branch)
			continue
		}
		ran = true
		if err := runFile(ctx, dir, file, kind, event.Name(), output); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", file, err))
		}
	}
	if !ran && len(failures) == 0 {
		return ErrNoMatch
	}
	return errors.Join(failures...)
}

func jobRuntime() (image, network string, err error) {
	switch os.Getenv("JOB_NETWORK") {
	case "", "none":
		return "node:26.15.1-trixie-slim", "none", nil
	case "bridge":
		return "offline.invalid/backlog-actions-tools:3", "bridge", nil
	default:
		return "", "", errors.New("JOB_NETWORK must be none or bridge")
	}
}

func runFile(ctx context.Context, dir, workflow, kind, event string, output io.Writer) error {
	image, network, err := jobRuntime()
	if err != nil {
		return err
	}
	refs := map[string]actionSource{}
	if err := validateWorkflow(dir, workflow, network, refs); err != nil {
		return fmt.Errorf("%s: %w", workflow, err)
	}
	var args []string
	if len(refs) > 0 {
		root, err := os.MkdirTemp(filepath.Dir(event), "actions-")
		if err != nil {
			return err
		}
		defer workspace.Remove(root)
		root, err = filepath.EvalSymlinks(root)
		if err != nil {
			return err
		}
		args, err = stageActions(ctx, root, refs, output)
		if err != nil {
			return fmt.Errorf("%s: %w", workflow, err)
		}
	}
	if network == "bridge" {
		fmt.Fprintln(output, "WARNING: JOB_NETWORK=bridge enables outbound traffic. Jobs may reach internal services and cloud metadata. Enforce access restrictions on the worker host.")
	}
	cmd := exec.CommandContext(ctx, "act", kind, "-W", workflow, "--eventpath", event,
		"-P", "ubuntu-latest="+image,
		"--env-file", os.DevNull, "--secret-file", os.DevNull, "--var-file", os.DevNull, "--input-file", os.DevNull,
		"--container-options=--cpus=2 --memory=2g --memory-swap=2g",
		"--network="+network, "--container-daemon-socket=-", "--pull=false", "--rm")
	cmd.Args = append(cmd.Args, args...)
	if len(refs) > 0 {
		cmd.Args = append(cmd.Args, "--no-cache-server")
		cmd.Env = append(os.Environ(), "GITHUB_TOKEN=", "GH_TOKEN=")
	}
	// Give act a chance to remove its containers on cancellation.
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 10 * time.Second
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = output, output
	err = cmd.Run()
	if cmd.ProcessState != nil {
		fmt.Fprintf(output, "act exit code: %d\n", cmd.ProcessState.ExitCode())
	}
	return err
}
