package ci

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"backlog-actions/internal/history"
)

type pullRequest = history.PullRequest

type prInfo struct {
	Number       int
	Branch, Base string
	Status       struct{ ID int }
}

func verifyPR(ctx context.Context, repo, key, head string, pr *pullRequest) error {
	if pr.Number < 1 {
		return errors.New("invalid PR number")
	}
	body, err := getPR(ctx, repo, key, "/"+strconv.Itoa(pr.Number), url.Values{})
	if err != nil {
		return err
	}
	defer body.Close()
	return checkPR(body, head, pr)
}

// Follow the list API in pages of 100 and avoid repeats if the list shifts.
func openPRs(ctx context.Context, repo, key, head string, branches []string) ([]pullRequest, error) {
	var matches []pullRequest
	seen := map[int]bool{}
	for offset := 0; ; offset += 100 {
		params := url.Values{"statusId[]": {"1"}, "count": {"100"}, "offset": {strconv.Itoa(offset)}}
		body, err := getPR(ctx, repo, key, "", params)
		if err != nil {
			return nil, err
		}
		var page []prInfo
		err = json.NewDecoder(io.LimitReader(body, 16<<20)).Decode(&page)
		body.Close()
		if err != nil || page == nil {
			return nil, errors.New("invalid Backlog PR list")
		}
		for _, item := range page {
			if item.Number > 0 && !seen[item.Number] && item.Status.ID == 1 && item.Branch == head && item.Base != "" && slices.Contains(branches, item.Base) {
				seen[item.Number] = true
				matches = append(matches, pullRequest{Number: item.Number, Base: item.Base, Action: "synchronize"})
			}
		}
		if len(page) < 100 {
			return matches, nil
		}
	}
}

// Derive the API host from a validated SSH URL, never from the delivery.
func getPR(ctx context.Context, repo, key, path string, params url.Values) (io.ReadCloser, error) {
	space, project, name, ok := history.ParseSource(repo)
	if !ok || key == "" || name == "." || name == ".." {
		return nil, errors.New("invalid PR configuration")
	}
	domain := "com"
	if strings.Contains(repo, ".git.backlog.jp:/") {
		domain = "jp"
	}
	params.Set("apiKey", key)
	endpoint := fmt.Sprintf("https://%s.backlog.%s/api/v2/projects/%s/git/repositories/%s/pullRequests%s?%s", space, domain, project, name, path, params.Encode())
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return nil, errors.New("invalid PR endpoint")
	}
	client := http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil, errors.New("cannot reach Backlog PR API")
	}

	if res.StatusCode != 200 {
		res.Body.Close()
		return nil, fmt.Errorf("Backlog PR API returned HTTP %d", res.StatusCode)
	}
	return res.Body, nil
}

func checkPR(body io.Reader, head string, pr *pullRequest) error {
	var actual prInfo
	if err := json.NewDecoder(io.LimitReader(body, 4<<20)).Decode(&actual); err != nil || actual.Number != pr.Number || actual.Branch != head || actual.Base != pr.Base || actual.Status.ID != 1 {
		return errors.New("PR is not open or branches changed")
	}
	return nil
}
