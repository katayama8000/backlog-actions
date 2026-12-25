package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTokenFromEnv(t *testing.T) {
	const name = "BACKLOG_ACTIONS_TEST_SECRET"
	path := filepath.Join(t.TempDir(), "token")
	t.Setenv(name+"_FILE", path)
	if _, err := tokenFromEnv(name); err == nil {
		t.Fatal("missing secret accepted")
	}
	if err := os.WriteFile(path, []byte("\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := tokenFromEnv(name); err == nil {
		t.Fatal("empty secret accepted")
	}
	if err := os.WriteFile(path, []byte("abc\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := tokenFromEnv(name); got != "abc" || err != nil {
		t.Fatal(got, err)
	}
	t.Setenv(name, "other")
	if _, err := tokenFromEnv(name); err == nil {
		t.Fatal("ambiguous secret accepted")
	}
}
