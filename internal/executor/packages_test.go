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

func TestJobRuntime(t *testing.T) {
	for _, mode := range []string{"", "none", "bridge", "host", "packages", "internet", "invalid"} {
		t.Run("mode="+mode, func(t *testing.T) {
			t.Setenv("JOB_NETWORK", mode)
			_, network, err := jobRuntime()
			switch mode {
			case "", "none":
				if err != nil || network != "none" {
					t.Fatal(network, err)
				}
			case "bridge":
				if err != nil || network != "bridge" {
					t.Fatal(network, err)
				}
			default:
				if err == nil {
					t.Fatal("accepted unsupported network")
				}
			}
		})
	}
}

func TestBridgeJobs(t *testing.T) {
	if os.Getenv("TEST_BRIDGE") != "1" {
		t.Skip("requires make runner-build, act and internet access")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("testdata/npm")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("JOB_NETWORK", "bridge")
	const workflow = `name: Packages
on: push
jobs:
  install:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - run: |
          set -eu
          test ! -S /var/run/docker.sock
          read -r quota period < /sys/fs/cgroup/cpu.max
          test "$quota" = "$((2 * period))"
          test "$(cat /sys/fs/cgroup/memory.max)" = 2147483648
          test "$(cat /sys/fs/cgroup/memory.swap.max)" = 0
          curl -fsSL --max-time 25 https://example.com/ | grep -q 'Example Domain'
      - run: npm ci
      - run: npm test
      - run: npm run build
      - run: npm install --no-save is-number@6.0.0
      - run: python -m pip install --disable-pip-version-check idna==3.10
      - run: go mod download rsc.io/quote@v1.5.2
      - run: echo packages-ok
`
	if err := os.MkdirAll(filepath.Join(dir, workflowDir), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, workflowDir, "packages.yml"), []byte(workflow), 0600); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	if err := runWorkflows(ctx, dir, "main", strings.Repeat("a", 40), &logs, nil); err != nil || !strings.Contains(logs.String(), "| packages-ok") || !strings.Contains(logs.String(), "WARNING: JOB_NETWORK=bridge") {
		t.Fatalf("%v\n%s", err, logs.String())
	}
}
