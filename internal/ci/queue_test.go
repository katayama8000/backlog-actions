package ci

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"backlog-actions/internal/history"
)

func testQueue(t *testing.T) *buildQueue {
	t.Helper()
	t.Setenv("RUNS_DB", filepath.Join(t.TempDir(), "runs.db"))
	return openTestQueue(t)
}

func openTestQueue(t *testing.T) *buildQueue {
	t.Helper()
	db, err := history.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return newBuildQueue(db)
}

func testHandler(project string, repos map[string]string, branch, token string, q *buildQueue, reload repoLoader, allowPR bool) http.Handler {
	var current atomic.Pointer[map[string]string]
	current.Store(&repos)
	return remoteHandler(project, &current, branch, token, q, reload, allowPR)
}

func queueSize(t *testing.T, q *buildQueue) int {
	t.Helper()
	var n int
	if err := q.db.QueryRow("SELECT count(*) FROM jobs").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func takeJob(t *testing.T, q *buildQueue) buildJob {
	t.Helper()
	job, err := q.take()
	if err != nil {
		t.Fatal(err)
	}
	return job
}

const queueRepo = "demo@demo.git.backlog.com:/DEMO/app.git"
const queuePush = `{"type":12,"project":{"projectKey":"DEMO"},"content":{"repository":{"name":"app"},"ref":"refs/heads/main","revisions":[{"rev":"abc"}]}}`

func postJob(h http.Handler, body string) int {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/webhook/secret", strings.NewReader(body)))
	return w.Code
}

func TestQueueRestart(t *testing.T) {
	t.Setenv("BACKLOG_EXTRA_BRANCHES", "develop")
	q := testQueue(t)
	repos := map[string]string{"app": queueRepo}
	h := testHandler("DEMO", repos, "main", "secret", q, nil, true)
	const pr = `{"type":18,"project":{"projectKey":"DEMO"},"content":{"number":42,"branch":"develop","base":"main","repository":{"name":"app"}}}`
	for _, body := range []string{queuePush, pr} {
		if code := postJob(h, body); code != 202 {
			t.Fatal(code)
		}
	}
	if err := q.db.Close(); err != nil {
		t.Fatal(err)
	}
	q = openTestQueue(t)
	stop := make(chan struct{})
	defer close(stop)
	results := make(chan buildJob, 3)
	go q.work(stop, func(job buildJob) { results <- job })
	next := func() buildJob {
		select {
		case j := <-results:
			return j
		case <-time.After(3 * time.Second):
			t.Fatal("worker stalled")
			return buildJob{}
		}
	}
	if j := next(); j.Repo != queueRepo || j.Branch != "main" || strings.Join(j.Commits, ",") != "abc" {
		t.Fatal(j)
	}
	j := next()
	if j.PR == nil || *j.PR != (pullRequest{Number: 42, Action: "opened", Base: "main"}) || j.Branch != "develop" {
		t.Fatal(j)
	}
	branches := []string{"main", "develop"}
	if !j.allowed(repos, branches, true) || j.allowed(nil, branches, true) || j.allowed(repos, branches, false) || j.allowed(repos, branches[:1], true) || j.allowed(repos, branches[1:], true) {
		t.Fatal("incorrect restart permissions")
	}
	if err := q.enqueue(buildJob{Branch: "last"}); err != nil {
		t.Fatal(err)
	}
	if next().Branch != "last" || queueSize(t, q) != 0 {
		t.Fatal("unexpected queue contents")
	}
}

func TestQueueCapacityAndFailure(t *testing.T) {
	q := testQueue(t)
	h := testHandler("DEMO", map[string]string{"app": queueRepo}, "main", "secret", q, nil, false)
	codes := make(chan int, 16)
	for i := range cap(codes) {
		body := fmt.Sprintf(`{"id":%d,%s`, i+1, queuePush[1:])
		go func() { codes <- postJob(h, body) }()
	}
	accepted := 0
	for range cap(codes) {
		switch code := <-codes; code {
		case 202:
			accepted++
		case 503:
		default:
			t.Fatal(code)
		}
	}
	if accepted != 8 || queueSize(t, q) != 8 {
		t.Fatalf("accepted %d", accepted)
	}
	takeJob(t, q)
	if postJob(h, queuePush) != 202 {
		t.Fatal("slot not reused")
	}
	q.db.Close()
	if postJob(h, queuePush) != 503 {
		t.Fatal("accepted job without storage")
	}
}

func TestDuplicateDelivery(t *testing.T) {
	q := testQueue(t)
	handler := func() http.Handler {
		return testHandler("DEMO", map[string]string{"app": queueRepo}, "main", "secret", q, nil, true)
	}
	h := handler()
	body := `{"id":9007199254740993,` + queuePush[1:]
	codes := make(chan int, 16)
	for range cap(codes) {
		go func() { codes <- postJob(h, body) }()
	}
	accepted := 0
	for range cap(codes) {
		switch code := <-codes; code {
		case 202:
			accepted++
		case 204:
		default:
			t.Fatal(code)
		}
	}
	if accepted != 1 || queueSize(t, q) != 1 {
		t.Fatal(accepted)
	}
	job := takeJob(t, q)
	if err := q.db.Close(); err != nil {
		t.Fatal(err)
	}
	q = openTestQueue(t)
	h = handler()
	if postJob(h, strings.Replace(body, "{", `{"extra":true,`, 1)) != 204 || queueSize(t, q) != 0 {
		t.Fatal("replayed after restart")
	}
	if err := q.enqueue(job); err != nil {
		t.Fatal(err)
	}
	takeJob(t, q)
	if _, err := q.db.Exec("UPDATE deliveries SET received=0"); err != nil {
		t.Fatal(err)
	}
	if postJob(h, body) != 202 {
		t.Fatal("expired receipt")
	}
}

func TestDistinctEdits(t *testing.T) {
	q := testQueue(t)
	h := testHandler("DEMO", map[string]string{"app": queueRepo}, "main", "secret", q, nil, true)
	const edit = `{"type":19,"project":{"projectKey":"DEMO"},"content":{"number":42,"branch":"main","base":"main","repository":{"name":"app"},"description":"first"}}`
	if postJob(h, edit) != 202 || postJob(h, strings.Replace(edit, `"type":19,`, ` "type": 19, `, 1)) != 204 || postJob(h, strings.Replace(edit, "first", "second", 1)) != 202 || queueSize(t, q) != 2 {
		t.Fatal("incorrect edit deduplication")
	}
}

func TestDeliveryQueueFull(t *testing.T) {
	q := testQueue(t)
	h := testHandler("DEMO", map[string]string{"app": queueRepo}, "main", "secret", q, nil, false)
	if postJob(h, queuePush) != 202 {
		t.Fatal("first push")
	}
	for range 7 {
		if err := q.enqueue(buildJob{}); err != nil {
			t.Fatal(err)
		}
	}
	next := strings.Replace(queuePush, "abc", "def", 1)
	if postJob(h, queuePush) != 204 || postJob(h, next) != 503 {
		t.Fatal("full queue")
	}
	takeJob(t, q)
	if postJob(h, next) != 202 || queueSize(t, q) != 8 {
		t.Fatal("lost redelivery")
	}
}

func (q *buildQueue) enqueue(job buildJob) error {
	if err := insertJob(q.db, job); err != nil {
		return err
	}
	q.notify()
	return nil
}
