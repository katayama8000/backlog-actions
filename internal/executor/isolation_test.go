package executor

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestJobIsolation(t *testing.T) {
	if os.Getenv("TEST_ACT") != "1" {
		t.Skip("requires act and Docker")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "checkout")
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	home := filepath.Join(root, "runner")
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("WORKER_TOKEN", "dummy")
	token := filepath.Join(root, "worker_token")
	t.Setenv("WORKER_TOKEN_FILE", token)
	write(token, "dummy")
	write(filepath.Join(home, ".ssh", "id_ed25519"), "dummy")
	write(filepath.Join(root, "other", "marker"), "dummy")
	write(filepath.Join(dir, "control"), root+"\n")
	// Pass only paths to the job. Never print credential values.
	const workflow = `name: Isolation
on: push
jobs:
  probe:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - name: Verify job limits on cgroup v2
        run: |
          set -eu
          cd /sys/fs/cgroup
          cat cpu.max memory.max memory.swap.max
          read -r quota period < cpu.max
          test "$quota" = "$((2 * period))"
          test "$(cat memory.max)" = 2147483648
          test "$(cat memory.swap.max)" = 0
      - run: |
          set -eu
          IFS= read -r PROBE_ROOT < control
          test -n "$PROBE_ROOT"
          test -z "${WORKER_TOKEN:-}${WORKER_TOKEN_FILE:-}${SSH_AUTH_SOCK:-}${DOCKER_HOST:-}"
          for path in /var/run/docker.sock /run/docker.sock /run/secrets/worker_token \
            /home/runner/.ssh/id_ed25519 "$HOME/.ssh/id_ed25519" \
            "$PROBE_ROOT/runner/.ssh/id_ed25519" "$PROBE_ROOT/worker_token" \
            "$PROBE_ROOT/other/marker" ../other/marker; do
            if test -e "$path"; then
              echo "Unexpected path: $path"
              exit 1
            fi
          done
          echo isolation-checks-passed
`
	write(filepath.Join(dir, workflowDir, "probe.yml"), workflow)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	var logs bytes.Buffer
	err := runWorkflows(ctx, dir, "main", strings.Repeat("a", 40), &logs, nil)
	if err != nil || !strings.Contains(logs.String(), "| isolation-checks-passed") {
		t.Fatalf("probe: %v\n%s", err, logs.String())
	}
}
