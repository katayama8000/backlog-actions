package ci

import (
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"backlog-actions/internal/history"
)

const syncRepo = "demo@demo.git.backlog.com:/DEMO/app.git"
const openPR = `{"number":42,"branch":"develop","base":"main","status":{"id":1}}`

func mockPRs(t *testing.T, respond func(*http.Request) string) {
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "demo.backlog.com" || r.URL.Query().Get("apiKey") != "dummy" {
			t.Fatal("unexpected request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(respond(r)))}, nil
	})
}

func TestOpenPRs(t *testing.T) {
	mockPRs(t, func(r *http.Request) string {
		q := r.URL.Query()
		if q.Get("statusId[]") != "1" || q.Get("count") != "100" {
			t.Fatal("missing status or count")
		}
		switch q.Get("offset") {
		case "0":
			return "[" + strings.Repeat(openPR+",", 99) + openPR + "]"
		case "100":
			return `[{"number":43,"branch":"other","base":"main","status":{"id":1}},
 {"number":44,"branch":"develop","base":"main","status":{"id":2}},
 {"number":45,"branch":"develop","base":"other","status":{"id":1}},
 {"number":46,"branch":"develop","base":"release","status":{"id":1}}]`
		default:
			t.Fatal("unexpected offset")
			return ""
		}
	})
	prs, err := openPRs(t.Context(), syncRepo, "dummy", "develop", []string{"main", "release"})
	if err != nil || len(prs) != 2 || prs[0].Number != 42 || prs[1].Number != 46 || prs[1].Action != "synchronize" {
		t.Fatalf("%v %v", prs, err)
	}
}

func TestPushAndSynchronize(t *testing.T) {
	if os.Getenv("TEST_ACT") != "1" {
		t.Skip("requires act and Docker")
	}
	mockPRs(t, func(r *http.Request) string {
		if strings.HasSuffix(r.URL.Path, "/pullRequests/42") {
			return openPR
		}
		return "[" + openPR + "]"
	})
	dir := t.TempDir()
	git := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(string(out))
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-b", "develop")
	if err := os.MkdirAll(filepath.Join(dir, ".backlog/workflows"), 0700); err != nil {
		t.Fatal(err)
	}
	const yaml = `name: Check
on: [push, pull_request]
jobs:
  check:
    runs-on: ubuntu-latest
    steps:
      - run: |
          if [ "$GITHUB_EVENT_NAME" = "pull_request" ]; then
            node -e 'const p=require(process.env.GITHUB_EVENT_PATH); if(p.action!=="synchronize" || p.number!==42 || p.pull_request.head.sha!==process.env.GITHUB_SHA)process.exit(1)'
          fi
          echo "verified $GITHUB_EVENT_NAME"
`
	if err := os.WriteFile(filepath.Join(dir, ".backlog/workflows", "ci.yml"), []byte(yaml), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", ".backlog")
	git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--no-gpg-sign", "-m", "test")
	sha := git("rev-parse", "HEAD")
	t.Setenv("RUNS_DB", filepath.Join(t.TempDir(), "test.db"))
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+dir+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", syncRepo)
	if err := build(buildJob{Repo: syncRepo, Branch: "develop", Commits: []string{sha}}, "dummy", []string{"main", "develop"}); err != nil {
		t.Fatal(err)
	}
	db, err := history.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i, event := range []string{"push", "pull_request"} {
		var output string
		if err := db.QueryRow("SELECT output FROM runs WHERE id=? AND sha=? AND status='passed'", i+1, sha).Scan(&output); err != nil || !strings.Contains(output, "| verified "+event) {
			t.Fatalf("%v %s", err, output)
		}
	}
}
