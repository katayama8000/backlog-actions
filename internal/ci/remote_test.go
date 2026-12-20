package ci

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRemoteWebhook(t *testing.T) {
	const body = `{"type":12,"project":{"projectKey":"DEMO"},"content":{
 "repository":{"name":"app"},"ref":"refs/heads/main","revisions":[{"rev":"abc"},{"rev":"def"}]}}`
	const app = "demo@demo.git.backlog.com:/DEMO/app.git"
	const web = "demo@demo.git.backlog.com:/DEMO/web.git"
	project, repos, err := projectRepos([]string{app, web})
	if err != nil {
		t.Fatal(err)
	}
	jobs := make(chan pushJob, 1)
	handler := remoteHandler(project, repos, "main", "secret", jobs)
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
		{"queue full", "secret", body, 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest("POST", "/webhook/"+tc.token, strings.NewReader(tc.payload)))
			if w.Code != tc.status {
				t.Fatalf("status %d, want %d", w.Code, tc.status)
			}
		})
	}
	if len(jobs) != 1 {
		t.Fatal("expected one job")
	}
	job := <-jobs
	if job.repo != app || strings.Join(job.commits, ",") != "abc,def" {
		t.Fatal("expected only the matching push")
	}

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("POST", "/webhook/secret", strings.NewReader(strings.Replace(body, "app", "web", 1))))
	if w.Code != 202 || len(jobs) != 1 || (<-jobs).repo != web {
		t.Fatal("second repository routed incorrectly")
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
