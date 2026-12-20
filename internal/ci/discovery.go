package ci

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Discover reads the project once. Never expose the API key in request errors.
func Discover(host, project, key string) ([]string, error) {
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return discover(client, host, project, key)
}

func discover(client *http.Client, host, project, key string) ([]string, error) {
	if !regexp.MustCompile(`^[a-z0-9-]+\.backlog\.(com|jp)$`).MatchString(host) || !regexp.MustCompile(`^[A-Za-z0-9_-]+$`).MatchString(project) {
		return nil, errors.New("expected a Backlog hostname and project key")
	}
	if key == "" {
		return nil, errors.New("set BACKLOG_API_KEY for repository discovery")
	}
	endpoint := "https://" + host + "/api/v2/projects/" + project + "/git/repositories?apiKey=" + url.QueryEscape(key)
	res, err := client.Get(endpoint)
	if err != nil {
		return nil, errors.New("cannot reach Backlog repository API")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Backlog repository API returned HTTP %d", res.StatusCode)
	}
	var items []struct {
		Name   string
		SSHURL string `json:"sshUrl"`
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil || json.Unmarshal(data, &items) != nil {
		return nil, errors.New("invalid Backlog repository list")
	}
	if len(items) == 0 {
		return nil, errors.New("no Git repositories found")
	}
	space, domain, _ := strings.Cut(host, ".")
	prefix := space + "@" + space + ".git." + domain + ":/" + project + "/"
	var urls []string
	for _, item := range items {
		if item.SSHURL != prefix+item.Name+".git" {
			return nil, errors.New("unexpected Backlog repository URL")
		}
		urls = append(urls, item.SSHURL)
	}
	if _, _, err := projectRepos(urls); err != nil {
		return nil, err
	}
	sort.Strings(urls)
	return urls, nil
}
