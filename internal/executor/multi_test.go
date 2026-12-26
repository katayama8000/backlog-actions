package executor

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMultipleWorkflows(t *testing.T) {
	if os.Getenv("TEST_ACT") != "1" {
		t.Skip("requires act and Docker")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, workflowDir), 0700); err != nil {
		t.Fatal(err)
	}
	const yaml = `name: MultipleWorkflows
on: push
jobs:
  hello:
    runs-on: ubuntu-latest
    steps:
      - run: echo "Hello Backlog Actions!"
`

	failing := strings.Replace(yaml, `echo "Hello Backlog Actions!"`, "exit 1", 1)
	if err := os.WriteFile(filepath.Join(dir, ".backlog/workflows/ci.yml"), []byte(failing), 0600); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	yamlForBranch := strings.Replace(yaml, "on: push", "on:\n  push:\n    branches: [feature/demo]", 1)
	yamlForBranch = strings.Replace(yamlForBranch, "echo ", `test "$GITHUB_REF" = "refs/heads/feature/demo" && echo `, 1)
	if err := os.WriteFile(filepath.Join(dir, workflowDir, "second.yaml"), []byte(yamlForBranch), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runWorkflows(t.Context(), dir, "feature/demo", strings.Repeat("a", 40), &logs, nil); err == nil || !strings.Contains(logs.String(), "act exit code: 1") || !strings.Contains(logs.String(), "| Hello Backlog Actions!") || !strings.Contains(logs.String(), "act exit code: 0") {
		t.Fatal(logs.String())
	}
}
