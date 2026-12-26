package executor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestJobImage(t *testing.T) {
	t.Setenv("JOB_NPM_CACHE_ID", "")
	if image, err := jobImage(); err != nil || image != "node:26.15.1-trixie-slim" {
		t.Fatal(image, err)
	}
	t.Setenv("JOB_NPM_CACHE_ID", "untrusted/image:latest")
	if _, err := jobImage(); err == nil {
		t.Fatal("accepted arbitrary image")
	}
}

func TestOfflineNPM(t *testing.T) {
	if os.Getenv("TEST_ACT") != "1" {
		t.Skip("requires Docker, act and public npm registry for image preparation")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("testdata/npm")); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(dir, "package-lock.json")
	data, err := os.ReadFile(lock)
	if err != nil {
		t.Fatal(err)
	}
	// Reject the entire lock before fetching from an unapproved source.
	for _, tc := range []struct{ from, to, want string }{
		{"registry.npmjs.org", "registry.example.invalid", "Expected a public registry"},
		{"sha512-41", "sha512-01", "Tarball integrity mismatch"},
	} {
		badLock := filepath.Join(t.TempDir(), "package-lock.json")
		if err := os.WriteFile(badLock, bytes.Replace(data, []byte(tc.from), []byte(tc.to), 1), 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(ctx, "sh", "../../deploy/compose/npm/prepare.sh", badLock)
		if out, err := cmd.CombinedOutput(); err == nil || !bytes.Contains(out, []byte(tc.want)) {
			t.Fatalf("expected %s: %v\n%s", tc.want, err, out)
		}
	}
	id := fmt.Sprintf("%x", sha256.Sum256(data))
	cmd := exec.CommandContext(ctx, "sh", "../../deploy/compose/npm/prepare.sh", lock)
	if out, err := cmd.CombinedOutput(); err != nil || !bytes.Contains(out, []byte("JOB_NPM_CACHE_ID="+id)) {
		t.Fatalf("prepare: %v\n%s", err, out)
	}
	t.Setenv("JOB_NPM_CACHE_ID", id)
	const workflow = `name: OfflineNPM
on: push
jobs:
  npm:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - run: npm ci
      - run: npm test
      - run: npm run build
      - run: |
          set -eu
          test "$(ls -A /sys/class/net)" = lo
          test "$(npm config get offline)" = true
          mv node_modules previous
          npm install
          npm test
          if npm install --no-save is-number@6.0.0 >miss.log 2>&1; then exit 1; fi
          grep -q ENOTCACHED miss.log
          echo npm-offline-ok
`
	if err := os.MkdirAll(filepath.Join(dir, workflowDir), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, workflowDir, "npm.yml"), []byte(workflow), 0600); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	if err := runWorkflows(ctx, dir, "main", strings.Repeat("a", 40), &logs, nil); err != nil || !strings.Contains(logs.String(), "| npm-offline-ok") {
		t.Fatalf("%v\n%s", err, logs.String())
	}
}
