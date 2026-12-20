package ci

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestWorkflowFiles(t *testing.T) {
	dir := t.TempDir()
	if _, err := workflowFiles(dir); !errors.Is(err, errNoWorkflow) {
		t.Fatal(err)
	}
	folder := filepath.Join(dir, workflowDir)
	if err := os.MkdirAll(filepath.Join(folder, "nested.yml"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"README.md", "nested.yml/sub.yml"} {
		if err := os.WriteFile(filepath.Join(folder, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("README.md", filepath.Join(folder, "link.yml")); err != nil {
		t.Fatal(err)
	}
	if _, err := workflowFiles(dir); !errors.Is(err, errNoWorkflow) {
		t.Fatal(err)
	}
	for _, name := range []string{"lint.yml", "build.yaml"} {
		if err := os.WriteFile(filepath.Join(folder, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := workflowFiles(dir)
	if err != nil || !slices.Equal(got, []string{workflowDir + "/build.yaml", workflowDir + "/lint.yml"}) {
		t.Fatalf("%v %v", got, err)
	}
}
