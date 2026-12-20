package main

import (
	"strings"
	"testing"
)

func TestInvalidRunArguments(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"demo@other.git.backlog.com:/DEMO/app.git", "main", strings.Repeat("a", 40)},
		{"demo@demo.git.backlog.com:/DEMO/app.git", "main", "HEAD"},
		{"demo@demo.git.backlog.com:/DEMO/app.git", "../bad", strings.Repeat("a", 40)},
		{"-upload-pack=bad", "main", strings.Repeat("a", 40)},
	} {
		if err := runOnce(args); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
}
