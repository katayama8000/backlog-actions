package main

import (
	"bytes"
	"log"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWebhook(t *testing.T) {
	const push = `{"type":12,"project":{"projectKey":"DEMO"},"content":{
 "repository":{"name":"app"},"change_type":"update","ref":"refs/heads/feature/demo",
 "revisions":[{"rev":"abc123","comment":"private"},{"rev":"def456"}]}}`
	for _, tc := range []struct {
		name, body string
		status     int
		want       string
	}{
		{"push", push, 204, `project="DEMO" repository="app" branch="feature/demo" commits=["abc123" "def456"]`},
		{"no revisions", strings.Replace(push, "revisions", "other", 1), 204, "commits=[]"},
		{"delete", strings.Replace(push, "update", "delete", 1), 204, ""},
		{"tag", strings.Replace(push, "heads", "tags", 1), 204, ""},
		{"PR", strings.Replace(push, "12,", "18,", 1), 204, ""},
		{"missing project", strings.Replace(push, "DEMO", "", 1), 400, ""},
		{"invalid JSON", "{", 400, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			defer log.SetOutput(log.Writer())
			log.SetOutput(&out)
			w := httptest.NewRecorder()
			handleWebhook(w, httptest.NewRequest("POST", "/webhook", strings.NewReader(tc.body)))
			got := out.String()
			if w.Code != tc.status || !strings.Contains(got, tc.want) || (tc.want == "" && got != "") || strings.Contains(got, "private") {
				t.Fatalf("status=%d log=%q", w.Code, got)
			}
		})
	}
}
