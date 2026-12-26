package executor

import (
	"bytes"
	"context"
	"errors"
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
	t.Setenv("JOB_ACTIONS", "actions/*")
	t.Setenv("JOB_NETWORK", "bridge")
	const workflow = `name: Tools
on: push
jobs:
  setup:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/setup-node@49933ea5288caeca8642d1e84afbd3f7d6820020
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
	if !strings.Contains(logs.String(), "WARNING: Action tags can move") {
		t.Fatal("missing tag warning")
	}
	for _, ref := range []string{"actions/setup-node@49933ea5288caeca8642d1e84afbd3f7d6820020", "actions/setup-python@v5", "actions/setup-go@v5"} {
		_, tail, found := strings.Cut(logs.String(), "Using "+ref+" at ")
		sha, _, _ := strings.Cut(tail, "\n")
		if !found || !commitSHA.MatchString(sha) {
			t.Errorf("missing resolved commit for %s", ref)
		}
	}
}

func TestInvalidRules(t *testing.T) {
	for _, config := range []string{"setup", "none,*", "*,example/*", "actions/*,", "actions/checkout@" + strings.Repeat("a", 40), "actions/**", "example/tool@v1"} {
		if _, err := allowedActions(config); err == nil {
			t.Errorf("accepted %q", config)
		}
	}
}

func TestActionPolicy(t *testing.T) {
	dir := t.TempDir()
	sha := strings.Repeat("a", 40)
	custom := "example/tool@" + sha
	for _, test := range []struct{ name, config, network, ref, pin string }{
		{"disabled", "", "bridge", "actions/setup-node@v4", ""},
		{"offline", "*", "none", "actions/setup-node@v4", ""},
		{"owner", "actions/*", "bridge", "actions/setup-node@v4", "refs/tags/v4"},
		{"none", "none", "bridge", custom, ""},
		{"all", "*", "bridge", "example/tool@v1.2.3", "refs/tags/v1.2.3"},
		{"all-sha", "*", "bridge", custom, sha},
		{"lookalike", "actions/*", "bridge", "actions-other/tool@v1", ""},
		{"multiple", "actions/*, example/*", "bridge", custom, sha},
		{"mixed", "actions/*," + custom, "bridge", custom, sha},
		{"no-checkout-override", "*", "bridge", "actions/checkout@v3", ""},
		{"no-inputs-for-local-checkout", "*", "bridge", "actions/checkout@v4", ""},
		{"invalid-ref", "*", "bridge", "example/tool@-main", ""},
		{"no-expression", "*", "bridge", "example/tool@${{ env.TAG }}", ""},
		{"pinned", custom, "bridge", custom, sha},
		{"tag-cannot-match-pin", custom, "bridge", "example/tool@v1", ""},
		{"different-commit", custom, "bridge", "example/tool@" + strings.Repeat("b", 40), ""},
		{"other-repo", custom, "bridge", "other/tool@" + sha, ""},
		{"other-version", custom, "bridge", "actions/setup-node@main", ""},
		{"mutable", "example/tool@main", "bridge", "example/tool@main", ""},
		{"local", "*", "bridge", "./example", ""},
		{"nested", "*", "bridge", "actions/setup-go/sub@v5", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("JOB_ACTIONS", test.config)
			wf := "on: push\njobs:\n  test:\n    runs-on: ubuntu-latest\n    steps:\n      - uses: " + test.ref + "\n        with:\n          version: '1'\n"
			if err := os.WriteFile(filepath.Join(dir, "ci.yml"), []byte(wf), 0600); err != nil {
				t.Fatal(err)
			}
			refs := map[string]actionSource{}
			err := validateWorkflow(dir, "ci.yml", test.network, refs)
			if (err == nil) != (test.pin != "") || refs[test.ref].revision != test.pin {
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

func TestTagRequirement(t *testing.T) {
	sha := strings.Repeat("a", 40)
	ref := "example/tool@" + sha
	for _, tc := range []struct {
		config, ref string
		check       bool
	}{
		{"example/*", ref, true},
		{"example/*", "example/tool@v1", false},
		{ref, ref, false},
		{"example/*," + ref, ref, false},
		{"*", ref, false},
	} {
		rules, err := allowedActions(tc.config)
		if err != nil {
			t.Fatal(err)
		}
		got, ok := rules.source(tc.ref)
		if !ok || got.requireTag != tc.check {
			t.Errorf("%s %s: %+v", tc.config, tc.ref, got)
		}
	}
}

func TestVerifyTaggedCommit(t *testing.T) {
	sha := strings.Repeat("a", 40)
	ref := "example/tool@" + sha
	other := strings.Repeat("b", 40)
	for _, tc := range []struct {
		name, tags string
		failure    error
		want       string
	}{
		{"lightweight", sha + "\trefs/tags/v1", nil, ""},
		{"annotated", other + "\trefs/tags/v2\n" + sha + "\trefs/tags/v2^{}\n", nil, ""},
		{"untagged", sha + "\trefs/heads/main\n" + other + "\trefs/tags/v3", nil, "no current tag"},
		{"empty", "", nil, "no current tag"},
		{"unavailable", "", errors.New("network failure"), "could not list tags"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := verifyTaggedCommit(ref, func() (string, error) { return tc.tags, tc.failure })
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), ref) || !strings.Contains(err.Error(), "administrator") {
				t.Fatalf("missing user guidance: %v", err)
			}
		})
	}
}

func TestActionErrorGuidance(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, workflowDir), 0700); err != nil {
		t.Fatal(err)
	}
	const wf = "on: push\njobs:\n  checks:\n    runs-on: ubuntu-latest\n    steps:\n      - uses: actions/setup-node@v4\n"
	if err := os.WriteFile(filepath.Join(dir, workflowDir, "ci.yml"), []byte(wf), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ network, policy, reason string }{
		{"none", "*", "offline"}, {"bridge", "none", "JOB_ACTIONS"},
	} {
		t.Setenv("JOB_NETWORK", tc.network)
		t.Setenv("JOB_ACTIONS", tc.policy)
		err := runWorkflows(t.Context(), dir, "main", strings.Repeat("a", 40), &bytes.Buffer{}, nil)
		for _, want := range []string{"ci.yml", "checks", "step 1", "actions/setup-node@v4", tc.reason, "administrator"} {
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("missing %s: %v", want, err)
			}
		}
	}
}
