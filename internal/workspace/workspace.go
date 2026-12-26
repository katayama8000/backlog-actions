// Package workspace owns temporary CI files on a local Linux or macOS filesystem.
package workspace

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
	"time"
)

const marker = ".backlog-actions-lock"

var runName = regexp.MustCompile(`^run-[0-9]+$`)

// Never search the shared temp directory for checkout names. Only use our
// private namespace, and only reclaim marked, unlocked directories.
func parent() (string, error) {
	path := filepath.Join(os.TempDir(), fmt.Sprintf("backlog-actions-v1-%d", os.Geteuid()))
	if err := os.Mkdir(path, 0700); err != nil && !os.IsExist(err) {
		return "", err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || info.Mode().Perm() != 0700 || int(info.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() {
		return "", fmt.Errorf("workspace root %s must be a private directory owned by the executor", path)
	}
	return path, nil
}

type Dir struct {
	Path string
	lock *os.File
}

func New() (*Dir, error) {
	base, err := parent()
	if err != nil {
		return nil, err
	}
	sweep(base, time.Now().Add(-time.Hour))
	path, err := os.MkdirTemp(base, "run-")
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(path, marker), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		Remove(path)
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		Remove(path)
		return nil, err
	}
	return &Dir{Path: path, lock: f}, nil
}

func (d *Dir) Close() {
	defer d.lock.Close()
	removeRun(d.Path)
}

func Remove(path string) {
	if err := os.RemoveAll(path); err != nil {
		log.Printf("Temporary file cleanup failed: %v", err)
	}
}

// Keep the marker if cleanup fails so a later sweep can retry.
func removeRun(path string) {
	entries, err := os.ReadDir(path)
	if err != nil {
		log.Printf("Cannot read workspace for cleanup: %v", err)
		return
	}
	for _, entry := range entries {
		if entry.Name() == marker {
			continue
		}
		if err := os.RemoveAll(filepath.Join(path, entry.Name())); err != nil {
			log.Printf("Workspace cleanup failed: %v", err)
			return
		}
	}
	Remove(path)
}

func sweep(base string, cutoff time.Time) {
	entries, err := os.ReadDir(base)
	if err != nil {
		log.Printf("Cannot scan workspaces: %v", err)
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || !runName.MatchString(entry.Name()) {
			continue
		}
		path := filepath.Join(base, entry.Name())
		if err := reclaim(path, cutoff); err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, syscall.EWOULDBLOCK) {
			log.Printf("Cannot reclaim %s: %v", path, err)
		}
	}
}

func reclaim(path string, cutoff time.Time) error {
	name := filepath.Join(path, marker)
	info, err := os.Lstat(name)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || !info.ModTime().Before(cutoff) {
		return nil
	}
	f, err := os.OpenFile(name, os.O_RDWR|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return err
	}
	current, err := os.Lstat(name)
	if err != nil {
		return err
	}
	if os.SameFile(info, current) {
		removeRun(path)
	}
	return nil
}
