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

func TestSetupActions(t *testing.T) {
	if os.Getenv("TEST_BRIDGE") != "1" {
		t.Skip("requires act, make runner-build and internet access")
	}
	dir := t.TempDir()
	t.Setenv("JOB_ACTIONS", "setup")
	t.Setenv("JOB_NETWORK", "bridge")
	const workflow = `name: Tools
on: push
jobs:
  setup:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/setup-node@v4
        with:
          node-version: '22'
      - uses: actions/setup-python@v5
        with:
          python-version: '3.11'
      - uses: actions/setup-go@v5
        with:
          go-version: '1.25.2'
          cache: false
      - run: |
          set -eu
          node -p 'process.version' | grep '^v22[.]'
          python -V | grep 'Python 3[.]11[.]'
          go version | grep 'go1[.]25[.]2 '
          test ! -S /var/run/docker.sock
          echo tools-ok
`
	if err := os.MkdirAll(filepath.Join(dir, workflowDir), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, workflowDir, "tools.yml"), []byte(workflow), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	var logs bytes.Buffer
	if err := runWorkflows(ctx, dir, "main", strings.Repeat("a", 40), &logs, nil); err != nil || !strings.Contains(logs.String(), "| tools-ok") {
		t.Fatalf("%v\n%s", err, logs.String())
	}
}

func TestActionPolicy(t *testing.T) {
	dir := t.TempDir()
	sha := strings.Repeat("a", 40)
	custom := "example/tool@" + sha
	for _, test := range []struct{ name, config, network, ref, pin string }{
		{"disabled", "", "bridge", "actions/setup-node@v4", ""},
		{"offline", "setup", "none", "actions/setup-node@v4", ""},
		{"preset", "setup", "bridge", "actions/setup-node@v4", setupActions["actions/setup-node@v4"]},
		{"pinned", custom, "bridge", custom, sha},
		{"other-repo", custom, "bridge", "other/tool@" + sha, ""},
		{"other-version", "setup", "bridge", "actions/setup-node@main", ""},
		{"mutable", "example/tool@main", "bridge", "example/tool@main", ""},
		{"local", "setup", "bridge", "./example", ""},
		{"nested", "setup", "bridge", "actions/setup-go/sub@v5", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("JOB_ACTIONS", test.config)
			wf := "on: push\njobs:\n  test:\n    runs-on: ubuntu-latest\n    steps:\n      - uses: " + test.ref + "\n        with:\n          version: '1'\n"
			if err := os.WriteFile(filepath.Join(dir, "ci.yml"), []byte(wf), 0600); err != nil {
				t.Fatal(err)
			}
			refs := map[string]string{}
			err := validateWorkflow(dir, "ci.yml", test.network, refs)
			if (err == nil) != (test.pin != "") || refs[test.ref] != test.pin {
				t.Fatalf("refs=%v error=%v", refs, err)
			}
		})
	}
}

func TestActionMetadata(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.js"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("index.js", filepath.Join(dir, "link.js")); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		using, main string
		ok          bool
	}{
		{"node20", "index.js", true}, {"node24", "index.js", true}, {"docker", "index.js", false}, {"composite", "index.js", false}, {"node20", "../index.js", false}, {"node20", "link.js", false},
	} {
		data := "runs:\n  using: " + tc.using + "\n  main: " + tc.main + "\n"
		if err := os.WriteFile(filepath.Join(dir, "action.yml"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if err := checkAction(dir); (err == nil) != tc.ok {
			t.Errorf("%+v: %v", tc, err)
		}
	}
}
