package ci

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestDiscovery(t *testing.T) {
	const host = "demo.backlog.com"
	const key = "private+key"
	const app = "demo@demo.git.backlog.com:/DEMO/app.git"
	const web = "demo@demo.git.backlog.com:/DEMO/web.git"
	const valid = `[{"name":"web","sshUrl":"` + web + `"},{"name":"app","sshUrl":"` + app + `"}]`
	for _, tc := range []struct {
		name, body string
		status     int
	}{
		{"project", valid, 200},
		{"empty", "[]", 200},
		{"malformed", "[", 200},
		{"other host", strings.ReplaceAll(valid, ".com:", ".jp:"), 200},
		{"other project", strings.ReplaceAll(valid, "/DEMO/", "/OTHER/"), 200},
		{"wrong name", strings.Replace(valid, "web", "fake", 1), 200},
		{"duplicate", strings.ReplaceAll(valid, "web", "app"), 200},
		{"unauthorized", key, 401},
		{"network", "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.Method != "GET" || r.URL.Scheme != "https" || r.URL.Host != host || r.URL.Path != "/api/v2/projects/DEMO/git/repositories" || r.URL.Query().Get("apiKey") != key {
					t.Fatal("incorrect repository request")
				}
				if tc.status == 0 {
					return nil, errors.New(key)
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			got, err := discover(client, host, "DEMO", key)
			if tc.name == "project" {
				if err != nil || strings.Join(got, ",") != app+","+web {
					t.Fatalf("unexpected discovery: %v %v", got, err)
				}
			} else if err == nil || len(got) != 0 || strings.Contains(err.Error(), "private") {
				t.Fatal("expected safe discovery failure")
			}
		})
	}
	for _, args := range [][3]string{{"example.org", "DEMO", key}, {host, "../other", key}, {host, "DEMO", ""}} {
		if _, err := discover(nil, args[0], args[1], args[2]); err == nil {
			t.Fatal("invalid configuration accepted")
		}
	}
}
