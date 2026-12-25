package ci

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRemoteWebhook(t *testing.T) {
	t.Setenv("BACKLOG_EXTRA_BRANCHES", "develop")
	const body = `{"type":12,"project":{"projectKey":"DEMO"},"content":{
 "repository":{"name":"app"},"ref":"refs/heads/main","revisions":[{"rev":"abc"},{"rev":"def"}]}}`
	const app = "demo@demo.git.backlog.com:/DEMO/app.git"
	const web = "demo@demo.git.backlog.com:/DEMO/web.git"
	project, repos, err := projectRepos([]string{app, web})
	if err != nil {
		t.Fatal(err)
	}
	jobs := testQueue(t)
	handler := testHandler(project, repos, "main", "secret", jobs, nil, false)
	for _, tc := range []struct {
		name, token, payload string
		status               int
	}{
		{"wrong token", "other", body, 404},
		{"wrong project", "secret", strings.Replace(body, "DEMO", "OTHER", 1), 204},
		{"wrong repo", "secret", strings.Replace(body, "app", "other", 1), 204},
		{"wrong branch", "secret", strings.Replace(body, "main", "other", 1), 204},
		{"missing revisions", "secret", strings.Replace(body, "revisions", "other", 1), 204},
		{"push", "secret", body, 202},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest("POST", "/webhook/"+tc.token, strings.NewReader(tc.payload)))
			if w.Code != tc.status {
				t.Fatalf("status %d, want %d", w.Code, tc.status)
			}
		})
	}
	if queueSize(t, jobs) != 1 {
		t.Fatal("expected one job")
	}
	job := takeJob(t, jobs)
	if job.Repo != app || strings.Join(job.Commits, ",") != "abc,def" {
		t.Fatal("expected only the matching push")
	}

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("POST", "/webhook/secret", strings.NewReader(strings.Replace(strings.Replace(body, "app", "web", 1), "main", "develop", 1))))
	if w.Code != 202 || queueSize(t, jobs) != 1 {
		t.Fatal("second repository routed incorrectly")
	}
	if got := takeJob(t, jobs); got.Repo != web || got.Branch != "develop" {
		t.Fatal("wrong branch or repository")
	}
}

func TestProjectRepos(t *testing.T) {
	const app = "demo@demo.git.backlog.com:/DEMO/app.git"
	for _, other := range []string{app, "other@other.git.backlog.com:/DEMO/web.git", "demo@demo.git.backlog.jp:/DEMO/web.git", "demo@demo.git.backlog.com:/OTHER/web.git", "invalid"} {
		if _, _, err := projectRepos([]string{app, other}); err == nil {
			t.Errorf("accepted %s", other)
		}
	}
}

func TestDiscoverOnPush(t *testing.T) {
	t.Setenv("BACKLOG_EXTRA_BRANCHES", "")
	const app = "demo@demo.git.backlog.com:/DEMO/app.git"
	const web = "demo@demo.git.backlog.com:/DEMO/web.git"
	jobs := testQueue(t)
	calls := 0
	load := func() ([]string, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("unavailable")
		}
		return []string{app, web}, nil
	}
	h := testHandler("DEMO", map[string]string{"app": app}, "main", "secret", jobs, load, false)
	push := func(name, branch, token string, want, callsExpected int, repo string) {
		t.Helper()
		body := `{"type":12,"project":{"projectKey":"DEMO"},"content":{"repository":{"name":"` + name + `"},"ref":"refs/heads/` + branch + `","revisions":[{"rev":"abc"}]}}`
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/webhook/"+token, strings.NewReader(body)))
		if w.Code != want || calls != callsExpected {
			t.Fatalf("status %d, API calls %d", w.Code, calls)
		}
		if repo != "" && (queueSize(t, jobs) != 1 || takeJob(t, jobs).Repo != repo) {
			t.Fatal("wrong job")
		}
		if queueSize(t, jobs) != 0 {
			t.Fatal("unexpected queued job")
		}
	}
	push("web", "main", "wrong", 404, 0, "")
	push("web", "dev", "secret", 204, 0, "")
	push("web", "main", "secret", 503, 1, "")
	push("app", "main", "secret", 202, 1, app)
	push("web", "main", "secret", 202, 2, web)
	push("web", "main", "secret", 202, 2, web)
	push("unknown", "main", "secret", 204, 3, "")
}
