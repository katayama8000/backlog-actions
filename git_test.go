package main

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"net/http/httptest"
	"os/exec"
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
	second := commit("second")
	const ref = "refs/heads/feature/demo"
	git("push", remote, ref)
	for _, commits := range [][]string{{first, second}, {second, first}} {
		got, err := verifiedTip(t.Context(), remote, ref, commits)
		if err != nil || got != second {
			t.Fatalf("got %q, %v; want %q", got, err, second)
		}
	}
	t.Setenv("LOCAL_GIT_DIR", remote)
	t.Setenv("BACKLOG_PROJECT", "DEMO")
	t.Setenv("BACKLOG_REPO", "app")
	var logs bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&logs)
	body := fmt.Sprintf(`{"type":12,"project":{"projectKey":"DEMO"},"content":{"repository":{"name":"app"},"ref":%q,"revisions":[{"rev":%q},{"rev":%q}]}}`, ref, first, second)
	handleWebhook(httptest.NewRecorder(), httptest.NewRequest("POST", "/webhook", strings.NewReader(body)))
	if !strings.Contains(logs.String(), "Verified branch tip: "+second) {
		t.Fatal(logs.String())
	}

	commit("later push")
	git("push", remote, ref)
	got, err := verifiedTip(t.Context(), remote, ref, []string{first, second})
	if got != "" || !errors.Is(err, errTipNotReported) {
		t.Fatalf("stale notification returned %q, %v", got, err)
	}
}
