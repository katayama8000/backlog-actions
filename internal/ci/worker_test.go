package ci

import (
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func workerPair(t *testing.T, q *buildQueue) (*workerAPI, *workerClient) {
	t.Helper()
	token := strings.Repeat("a", 64)
	if err := configureWorker(q.db, token); err != nil {
		t.Fatal(err)
	}
	var current atomic.Pointer[map[string]string]
	current.Store(&map[string]string{"app": queueRepo})
	api := &workerAPI{db: q.db, token: token, repos: &current, branches: []string{"main", "develop"}}
	srv := httptest.NewTLSServer(api)
	t.Cleanup(srv.Close)
	c, err := newWorkerClient(srv.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	// Keep mock Backlog responses separate from real localhost traffic.
	c.http.Transport = srv.Client().Transport
	return api, c
}

func TestWorkerLease(t *testing.T) {
	q := testQueue(t)
	api, c := workerPair(t, q)
	if configureWorker(q.db, "") == nil {
		t.Fatal("local fallback allowed")
	}
	for _, base := range []string{"http://example.com", "https://user@example.com", "https://example.com/path"} {
		if _, err := newWorkerClient(base, c.token); err == nil {
			t.Fatal(base)
		}
	}
	sha := strings.Repeat("d", 40)
	for range 2 {
		if err := q.enqueue(buildJob{Repo: queueRepo, Branch: "main", Commits: []string{sha}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.post(t.Context(), "health", report{}, nil); err != nil || queueSize(t, q) != 2 {
		t.Fatal("health probe must leave both jobs waiting", err)
	}
	bad := *c
	bad.token = strings.Repeat("b", 64)
	if err := bad.post(t.Context(), "health", report{}, nil); err == nil {
		t.Fatal("health accepted invalid credentials")
	}
	if _, err := bad.once(t.Context()); err == nil || queueSize(t, q) != 2 {
		t.Fatal("invalid token claimed work")
	}
	var task assignment
	if err := c.post(t.Context(), "claim", report{}, &task); err != nil || task.Lease == "" {
		t.Fatal(err)
	}
	if _, err := api.claim(); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("double claim")
	}
	m := report{Lease: task.Lease, SHA: strings.Repeat("e", 40), Status: "passed"}
	send := func(action string, want bool) {
		t.Helper()
		if err := c.post(t.Context(), action, m, nil); (err == nil) != want {
			t.Fatalf("%s: %v", action, err)
		}
	}
	send("start", false)
	send("finish", false)
	m.SHA = sha
	send("start", true)
	send("start", false)
	m.Output = []byte("partial")
	send("log", true)
	if err := q.db.Close(); err != nil {
		t.Fatal(err)
	}
	q = openTestQueue(t)
	api, c = workerPair(t, q)
	if _, err := api.claim(); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("restart lost lease")
	}
	if _, err := q.db.Exec("UPDATE worker_state SET expires=0"); err != nil {
		t.Fatal(err)
	}
	send("finish", false)
	if err := api.expire(); err != nil {
		t.Fatal(err)
	}
	if _, err := api.claim(); err != nil {
		t.Fatal(err)
	}
	send("finish", false)
	var output string
	if err := q.db.QueryRow("SELECT output FROM runs WHERE id=1 AND status='failed'").Scan(&output); err != nil || !strings.Contains(output, "partial\nWorker lease expired") {
		t.Fatal(output, err)
	}
}

func TestRemoteExecution(t *testing.T) {
	q := testQueue(t)
	api, c := workerPair(t, q)
	api.key = "dummy"
	mockPRs(t, func(r *http.Request) string {
		if strings.HasSuffix(r.URL.Path, "/42") {
			return openPR
		}
		return "[" + openPR + "]"
	})
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		b, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(err, string(b))
		}
		return strings.TrimSpace(string(b))
	}
	git("init", "-b", "develop")
	want := "skipped"
	if os.Getenv("TEST_ACT") == "1" {
		want = "passed"
		folder := filepath.Join(dir, ".backlog", "workflows")
		if err := os.MkdirAll(folder, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, "ci.yml"), []byte("on: [push, pull_request]\njobs:\n  check:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo remote-$GITHUB_EVENT_NAME\n"), 0600); err != nil {
			t.Fatal(err)
		}
		git("add", ".backlog")
	}
	commit := func() {
		git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "--no-gpg-sign", "-m", "test")
	}
	commit()
	sha := git("rev-parse", "HEAD")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+dir+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", queueRepo)
	if err := q.enqueue(buildJob{Repo: queueRepo, Branch: "develop", Commits: []string{sha}}); err != nil {
		t.Fatal(err)
	}
	run := func(id int64, event string) {
		t.Helper()
		if ok, err := c.once(t.Context()); !ok || err != nil {
			t.Fatal(ok, err)
		}
		var status, output, revision string
		if err := q.db.QueryRow("SELECT status,output,sha FROM runs WHERE id=?", id).Scan(&status, &output, &revision); err != nil {
			t.Fatal(err)
		}
		if revision != sha || status != want || !strings.Contains(output, "Checked out "+sha) || want == "passed" && !strings.Contains(output, "| remote-"+event) {
			t.Fatal(status, revision, output)
		}
	}
	run(1, "push")
	run(2, "pull_request")
	commit()
	if _, err := q.db.Exec("UPDATE runs SET status='failed' WHERE id=2"); err != nil {
		t.Fatal(err)
	}
	next, err := Retry(q.db, 2)
	if err != nil || queueSize(t, q) != 1 {
		t.Fatal(next, err)
	}
	if _, err := Retry(q.db, 2); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("duplicate queued retry", err)
	}
	run(next, "pull_request")
	if ok, err := c.once(t.Context()); ok || err != nil {
		t.Fatal("expected idle", err)
	}
}

func TestWorkerLogLimit(t *testing.T) {
	var w workerLog
	data := make([]byte, logLimit+100)
	for range 2 {
		if n, err := w.Write(data); n != len(data) || err != nil {
			t.Fatal(n, err)
		}
	}
	if got := w.snapshot(); len(got) != logLimit+len(logMarker) || string(got[logLimit:]) != logMarker {
		t.Fatal("bad log truncation")
	}
}
