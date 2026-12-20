package ci

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"backlog-actions/internal/history"
)

type pullRequest = history.PullRequest

// Derive the API host from a validated SSH URL, never from the delivery.
func verifyPR(ctx context.Context, repo, key, head string, pr *pullRequest) error {
	space, project, name, ok := history.ParseSource(repo)
	if !ok || key == "" || pr.Number < 1 || name == "." || name == ".." {
		return errors.New("invalid PR configuration")
	}
	domain := "com"
	if strings.Contains(repo, ".git.backlog.jp:/") {
		domain = "jp"
	}
	endpoint := fmt.Sprintf("https://%s.backlog.%s/api/v2/projects/%s/git/repositories/%s/pullRequests/%d?apiKey=%s", space, domain, project, name, pr.Number, url.QueryEscape(key))
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return errors.New("invalid PR endpoint")
	}
	client := http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return errors.New("cannot reach Backlog PR API")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("Backlog PR API returned HTTP %d", res.StatusCode)
	}
	return checkPR(res.Body, head, pr)
}

func checkPR(body io.Reader, head string, pr *pullRequest) error {
	var actual struct {
		Number       int
		Branch, Base string
		Status       struct{ ID int }
	}
	if err := json.NewDecoder(io.LimitReader(body, 4<<20)).Decode(&actual); err != nil || actual.Number != pr.Number || actual.Branch != head || actual.Base != pr.Base || actual.Status.ID != 1 {
		return errors.New("PR is not open or branches changed")
	}
	return nil
}
