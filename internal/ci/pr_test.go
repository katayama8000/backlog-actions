package ci

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPRWebhook(t *testing.T) {
	t.Setenv("BACKLOG_EXTRA_BRANCHES", "develop")
	jobs := testQueue(t)
	const body = `{"type":18,"project":{"projectKey":"DEMO"},"content":{"number":42,"branch":"develop","base":"main","repository":{"name":"app"}}}`
	for _, tc := range []struct {
		payload string
		enabled bool
		code    int
		action  string
	}{
		{body, false, 204, ""},
		{strings.Replace(body, "develop", "unsafe", 1), true, 204, ""},
		{strings.Replace(body, "main", "unsafe", 1), true, 204, ""},
		{strings.Replace(body, "18", "20", 1), true, 204, ""},
		{body, true, 202, "opened"},
		{strings.Replace(body, "18", "19", 1), true, 202, "edited"},
	} {
		h := testHandler("DEMO", map[string]string{"app": "url"}, "main", "secret", jobs, nil, tc.enabled)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/webhook/secret", strings.NewReader(tc.payload)))
		if w.Code != tc.code {
			t.Fatalf("got %d for %s", w.Code, tc.payload)
		}
		if tc.code != 202 {
			if queueSize(t, jobs) != 0 {
				t.Fatal("unexpected job")
			}
			continue
		}
		job := takeJob(t, jobs)
		if job.PR == nil || job.PR.Number != 42 || job.PR.Base != "main" || job.PR.Action != tc.action || job.Branch != "develop" {
			t.Fatal("bad event")
		}
		const response = `{"number":42,"branch":"develop","base":"main","status":{"id":1}}`
		if checkPR(strings.NewReader(response), job.Branch, job.PR) != nil {
			t.Fatal("valid PR rejected")
		}
		for _, bad := range []string{strings.Replace(response, "42", "43", 1), strings.Replace(response, "main", "other", 1), strings.Replace(response, "1", "2", 1)} {
			if checkPR(strings.NewReader(bad), job.Branch, job.PR) == nil {
				t.Fatal("accepted invalid PR")
			}
		}
	}
}
