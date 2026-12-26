package workspace

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOnlyOldUnlockedWorkspacesAreRemoved(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	newDir := func() *Dir {
		d, err := New()
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	active, crashed, recent := newDir(), newDir(), newDir()
	base := filepath.Dir(active.Path)
	old := time.Now().Add(-2 * time.Hour)
	for _, d := range []*Dir{active, crashed} {
		if err := os.Chtimes(filepath.Join(d.Path, marker), old, old); err != nil {
			t.Fatal(err)
		}
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(crashed.Path, "checkout")); err != nil {
		t.Fatal(err)
	}
	unmarked := filepath.Join(base, "run-12345678901")
	if err := os.Mkdir(unmarked, 0700); err != nil {
		t.Fatal(err)
	}
	if err := crashed.lock.Close(); err != nil {
		t.Fatal(err)
	}
	if err := recent.lock.Close(); err != nil {
		t.Fatal(err)
	}
	next := newDir()
	next.Close()
	for _, path := range []string{outside, active.Path, recent.Path, unmarked} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
	}
	active.Close()
	for _, path := range []string{active.Path, crashed.Path, next.Path} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("expected cleanup of %s: %v", path, err)
		}
	}
}

func TestRejectUnsafeParent(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	root, err := parent()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := New(); err == nil {
		t.Fatal("accepted shared directory")
	}
}
