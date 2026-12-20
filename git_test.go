package main

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerifiedTip(t *testing.T) {
	local, remote := t.TempDir(), t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = local
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "--bare", remote)
	git("init", "-b", "feature/demo")
	commit := func(message string) string {
		git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--no-gpg-sign", "--allow-empty", "-m", message)
		return git("rev-parse", "HEAD")
	}
	first := commit("first")
	if err := os.WriteFile(filepath.Join(local, "example.txt"), []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", "example.txt")
	second := commit("second")
	const ref = "refs/heads/feature/demo"
	git("push", remote, ref)
	for _, commits := range [][]string{{first, second}, {second, first}} {
		got, err := verifiedTip(t.Context(), remote, ref, commits)
		if err != nil || got != second {
			t.Fatalf("got %q, %v; want %q", got, err, second)
		}
	}
	dir := t.TempDir()
	if err := checkout(t.Context(), remote, "feature/demo", second, dir); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "example.txt")); err != nil || string(data) != "hello" {
		t.Fatalf("checkout: %q %v", data, err)
	}
	if git("-C", dir, "rev-list", "--count", "HEAD") != "1" {
		t.Fatal("expected a shallow clone")
	}
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("LOCAL_GIT_DIR", remote)
	t.Setenv("BACKLOG_PROJECT", "DEMO")
	t.Setenv("BACKLOG_REPO", "app")
	var logs bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&logs)
	body := fmt.Sprintf(`{"type":12,"project":{"projectKey":"DEMO"},"content":{"repository":{"name":"app"},"ref":%q,"revisions":[{"rev":%q},{"rev":%q}]}}`, ref, first, second)
	handleWebhook(httptest.NewRecorder(), httptest.NewRequest("POST", "/webhook", strings.NewReader(body)))
	if !strings.Contains(logs.String(), "Checked out "+second) {
		t.Fatal(logs.String())
	}

	if entries, err := os.ReadDir(tmp); err != nil || len(entries) != 0 {
		t.Fatalf("temporary files: %v %v", entries, err)
	}
	commit("later push")
	git("push", remote, ref)
	if err := checkout(t.Context(), remote, "feature/demo", second, t.TempDir()); err == nil {
		t.Fatal("unexpected checkout after branch moved")
	}
	got, err := verifiedTip(t.Context(), remote, ref, []string{first, second})
	if got != "" || !errors.Is(err, errTipNotReported) {
		t.Fatalf("stale notification returned %q, %v", got, err)
	}
}
