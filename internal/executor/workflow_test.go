package executor

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestWorkflowFiles(t *testing.T) {
	dir := t.TempDir()
	if _, err := workflowFiles(dir); !errors.Is(err, ErrNoWorkflow) {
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
	if _, err := workflowFiles(dir); !errors.Is(err, ErrNoWorkflow) {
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

func TestPushBranches(t *testing.T) {
	file := filepath.Join(t.TempDir(), "test.yml")
	for _, tc := range []struct {
		on, branch string
		want       bool
	}{
		{"push", "main", true}, {"[push, pull_request]", "develop", true}, {"pull_request", "main", false},
		{"{push: null}", "main", true},
		{"{push: {branches: [main, develop]}}", "develop", true},
		{"{push: {branches: [main, develop]}}", "other", false},
		{"{push: {branches: ['feature/**', '!feature/private/**']}}", "feature/ui/nav", true},
		{"{push: {branches: ['feature/**', '!feature/private/**']}}", "feature/private/key", false},
		{"{push: {branches-ignore: [main]}}", "main", false},
		{"{push: {tags: ['v*']}}", "main", false},
	} {
		if err := os.WriteFile(file, []byte("on: "+tc.on), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := matchesEvent(file, tc.branch, nil)
		if err != nil || got != tc.want {
			t.Errorf("%s %s got %v %v", tc.on, tc.branch, got, err)
		}
	}
}
func TestSkippedBranch(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, workflowDir)
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(folder, "ci.yml")
	if err := os.WriteFile(file, []byte("on:\n  push:\n    branches: [main]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runWorkflows(t.Context(), dir, "develop", "abc", io.Discard, nil); !errors.Is(err, ErrNoMatch) {
		t.Fatal(err)
	}
}
