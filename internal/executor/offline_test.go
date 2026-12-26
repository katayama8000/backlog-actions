package executor

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOfflinePolicy(t *testing.T) {
	dir := t.TempDir()
	const job = "on: push\njobs:\n  test:\n    runs-on: ubuntu-latest\n"
	const run = "    steps:\n      - run: echo ok\n"
	const valid = job + run
	for _, tc := range []struct {
		name, body string
		allowed    bool
	}{
		{"run", valid, true},
		{"checkout", job + "    steps:\n      - uses: actions/checkout@v4\n", true},
		{"services", valid + "    services: {}\n", false},
		{"container", valid + "    container: node\n", false},
		{"action", job + "    steps:\n      - uses: example/action@v1\n", false},
		{"checkout options", job + "    steps:\n      - uses: actions/checkout@v4\n        with: {}\n", false},
		{"runner", "jobs: {test: {runs-on: custom, steps: [{run: echo}]}}", false},
		{"reusable", "jobs: {test: {uses: example/build.yml}}", false},
		{"duplicate", valid + run, false},
		{"second document", valid + "---\n" + valid, false},
		{"merged fields", valid + "    <<: {services: {}}\n", false},
		{"config", valid, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(dir, "ci.yml"), []byte(tc.body), 0600); err != nil {
				t.Fatal(err)
			}
			if tc.name == "config" {
				if err := os.WriteFile(filepath.Join(dir, ".actrc"), nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err := validateWorkflow(dir, "ci.yml", "none", map[string]actionSource{}); (err == nil) != tc.allowed {
				t.Fatalf("allowed=%t, error=%v", tc.allowed, err)
			}
		})
	}
}
