package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRemoteWebhook(t *testing.T) {
	const body = `{"type":12,"project":{"projectKey":"DEMO"},"content":{
 "repository":{"name":"app"},"ref":"refs/heads/main","revisions":[{"rev":"abc"},{"rev":"def"}]}}`
	jobs := make(chan []string, 1)
	handler := remoteHandler("DEMO", "app", "main", "secret", jobs)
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
	if len(jobs) != 1 || strings.Join(<-jobs, ",") != "abc,def" {
		t.Fatal("expected only the matching push")
	}
}
