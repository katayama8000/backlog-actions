package executor

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPRWorkflow(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, workflowDir)
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(folder, "pr.yml")
	const yaml = `name: PR
on:
  pull_request:
    branches: [main]
    types: [opened, edited]
jobs:
  refs:
    runs-on: ubuntu-latest
    steps:
      - run: |
          test "$GITHUB_EVENT_NAME" = pull_request
          test "$GITHUB_HEAD_REF" = develop
          test "$GITHUB_BASE_REF" = main
          node -e 'const p=require(process.env.GITHUB_EVENT_PATH); if(p.number!==42 || p.action!=="opened")process.exit(1)'
          echo "PR verified"
`
	if err := os.WriteFile(file, []byte(yaml), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		pr   *PullRequest
		want bool
	}{
		{nil, false}, {&PullRequest{Number: 42, Base: "main", Action: "opened"}, true}, {&PullRequest{Number: 42, Base: "main", Action: "edited"}, true}, {&PullRequest{Number: 42, Base: "other", Action: "opened"}, false}, {&PullRequest{Number: 42, Base: "main", Action: "closed"}, false},
	} {
		if ok, err := matchesEvent(file, "develop", tc.pr); ok != tc.want || err != nil {
			t.Fatalf("match %v %v", ok, err)
		}
	}
	if os.Getenv("TEST_ACT") != "1" {
		return
	}
	if err := os.WriteFile(filepath.Join(folder, "push.yml"), []byte("on: push\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := runWorkflows(t.Context(), dir, "develop", strings.Repeat("a", 40), &out, &PullRequest{Number: 42, Base: "main", Action: "opened"})
	if err != nil || !strings.Contains(out.String(), "| PR verified") || !strings.Contains(out.String(), "Skipping") {
		t.Fatalf("%v %s", err, out.String())
	}
}
