package ci

import (
	"bytes"
	"net/http/httptest"
	"os"
	"path/filepath"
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
func TestPRWorkflow(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, workflowDir)
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(folder, "pr.yml")
	const yaml = `name: PR
on:
  pull_request:
    branches: [main]
    types: [opened, edited]
jobs:
  refs:
    runs-on: ubuntu-latest
    steps:
      - run: |
          test "$GITHUB_EVENT_NAME" = pull_request
          test "$GITHUB_HEAD_REF" = develop
          test "$GITHUB_BASE_REF" = main
          node -e 'const p=require(process.env.GITHUB_EVENT_PATH); if(p.number!==42 || p.action!=="opened")process.exit(1)'
          echo "PR verified"
`
	if err := os.WriteFile(file, []byte(yaml), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		pr   *pullRequest
		want bool
	}{
		{nil, false}, {&pullRequest{Number: 42, Base: "main", Action: "opened"}, true}, {&pullRequest{Number: 42, Base: "main", Action: "edited"}, true}, {&pullRequest{Number: 42, Base: "other", Action: "opened"}, false}, {&pullRequest{Number: 42, Base: "main", Action: "closed"}, false},
	} {
		if ok, err := matchesEvent(file, "develop", tc.pr); ok != tc.want || err != nil {
			t.Fatalf("match %v %v", ok, err)
		}
	}
	if os.Getenv("TEST_ACT") != "1" {
		return
	}
	if err := os.WriteFile(filepath.Join(folder, "push.yml"), []byte("on: push\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := runWorkflows(t.Context(), dir, "develop", strings.Repeat("a", 40), &out, &pullRequest{Number: 42, Base: "main", Action: "opened"})
	if err != nil || !strings.Contains(out.String(), "| PR verified") || !strings.Contains(out.String(), "Skipping") {
		t.Fatalf("%v %s", err, out.String())
	}
}
