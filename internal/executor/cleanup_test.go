package executor

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFailedCheckoutCleanup(t *testing.T) {
	for _, canceled := range []bool{true, false} {
		root := t.TempDir()
		t.Setenv("TMPDIR", root)
		ctx, cancel := context.WithCancel(t.Context())
		if canceled {
			cancel()
		}
		err := (Local{}).Run(ctx, Job{Repo: filepath.Join(root, "no-such-repo"), Branch: "main"}, io.Discard)
		cancel()
		if err == nil {
			t.Fatal("expected checkout failure")
		}
		assertClean(t, root)
	}
}

func assertClean(t *testing.T, root string) {
	t.Helper()
	entries, err := filepath.Glob(filepath.Join(root, "backlog-actions-v1-*", "*"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("leftover entries: %v %v", entries, err)
	}
}

func TestEventAndActionCleanup(t *testing.T) {
	dir := t.TempDir()
	root := t.TempDir()
	t.Setenv("TMPDIR", root)
	t.Setenv("JOB_ACTIONS", "actions/*")
	t.Setenv("JOB_NETWORK", "bridge")
	// Simulate a failed Git operation without contacting GitHub.
	t.Setenv("PATH", root)
	folder := filepath.Join(dir, workflowDir)
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "ci.yml"), []byte("on: push\njobs:\n  check:\n    runs-on: ubuntu-latest\n    steps:\n      - uses: actions/setup-node@v4\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runWorkflows(t.Context(), dir, "main", "abc", io.Discard, nil); err == nil {
		t.Fatal("expected staging failure")
	}
	assertClean(t, root)
}

// Cancel only after the real container has started executing its step.
type cancelWriter struct {
	buf       bytes.Buffer
	cancel    context.CancelFunc
	triggered bool
	name      string
	seen      bool
}

func (w *cancelWriter) Write(p []byte) (int, error) {
	n, err := w.buf.Write(p)
	if !w.triggered && strings.Contains(w.buf.String(), "| cleanup-ready") {
		w.triggered = true
		ids, err := exec.Command("docker", "ps", "-q", "--filter", "name="+w.name).Output()
		w.seen = err == nil && len(ids) > 0
		w.cancel()
	}
	return n, err
}

func TestCancelledActCleanup(t *testing.T) {
	if os.Getenv("TEST_ACT") != "1" {
		t.Skip("requires Docker and act")
	}
	root := t.TempDir()
	t.Setenv("TMPDIR", root)
	t.Setenv("JOB_NETWORK", "none")
	dir := t.TempDir()
	folder := filepath.Join(dir, workflowDir)
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("Cleanup%d", time.Now().UnixNano())
	data := "name: " + name + "\non: push\njobs:\n  cancel:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo cleanup-ready && sleep 30\n"
	if err := os.WriteFile(filepath.Join(folder, "ci.yml"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	out := &cancelWriter{cancel: cancel, name: name}
	if err := runWorkflows(ctx, dir, "main", strings.Repeat("a", 40), out, nil); err == nil || !out.triggered || !out.seen {
		t.Fatalf("expected cancellation: %v %s", err, out.buf.String())
	}
	assertClean(t, root)
	ids, err := exec.CommandContext(t.Context(), "docker", "ps", "-aq", "--filter", "name="+name).Output()
	if err != nil || len(ids) != 0 {
		t.Fatalf("container cleanup: %v %s\n%s", err, ids, out.buf.String())
	}
}
