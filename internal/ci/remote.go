package ci

import (
	"crypto/subtle"
	"errors"
	"log"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type buildJob struct {
	pr           *pullRequest
	repo, branch string
	commits      []string
}

// Validate configured and discovered URLs before accepting pushes. The webhook selects a name.
func projectRepos(urls []string) (string, map[string]string, error) {
	repos := make(map[string]string)
	var project, host string
	for _, url := range urls {
		key, name, err := repositoryNames(url)
		if err != nil {
			return "", nil, err
		}
		server, _, _ := strings.Cut(url, ":")
		if len(repos) > 0 && (key != project || server != host) {
			return "", nil, errors.New("all repositories must share a Backlog host and project")
		}
		if _, exists := repos[name]; exists {
			return "", nil, errors.New("duplicate repository")
		}
		project, host = key, server
		repos[name] = url
	}
	return project, repos, nil
}

type repoLoader func() ([]string, error)

func trustedBranches(branch string) []string {
	return append([]string{branch}, strings.Split(os.Getenv("BACKLOG_EXTRA_BRANCHES"), ",")...)
}

func Serve(addr, branch string, urls []string, reload repoLoader, key string) error {
	project, repos, err := projectRepos(urls)
	if err != nil {
		return err
	}
	token := os.Getenv("WEBHOOK_TOKEN")
	if !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(token) {
		return errors.New("set WEBHOOK_TOKEN to 32 random bytes encoded as lowercase hex")
	}
	os.Unsetenv("WEBHOOK_TOKEN")
	jobs := make(chan buildJob, 8)
	branches := trustedBranches(branch)
	go func() {
		for job := range jobs {
			if err := build(job, key, branches); err != nil {
				log.Printf("Build failed or skipped: %v", err)
			}
		}
	}()
	server := http.Server{Addr: addr, Handler: remoteHandler(project, repos, branch, token, jobs, reload, key != ""), ReadTimeout: 10 * time.Second}
	log.Printf("Listening on %s for %s (%d repositories) %s", server.Addr, project, len(repos), branch)
	return server.ListenAndServe()
}

func remoteHandler(project string, repos map[string]string, branch, token string, jobs chan<- buildJob, reload repoLoader, allowPR bool) http.Handler {
	// Publish immutable snapshots. Only a cache miss waits for the API.
	branches := trustedBranches(branch)
	var current atomic.Pointer[map[string]string]
	current.Store(&repos)
	var refresh sync.Mutex
	lookup := func(name string) (string, error) {
		snapshot := current.Load()
		if repo := (*snapshot)[name]; repo != "" || reload == nil {
			return repo, nil
		}
		refresh.Lock()
		defer refresh.Unlock()
		if latest := current.Load(); latest != snapshot {
			return (*latest)[name], nil
		}
		urls, err := reload()
		if err != nil {
			return "", err
		}
		key, next, err := projectRepos(urls)
		if err != nil || key != project {
			return "", errors.New("invalid repository refresh")
		}
		current.Store(&next)
		return next[name], nil
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /webhook/{token}", func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.PathValue("token")), []byte(token)) != 1 {
			http.NotFound(w, r)
			return
		}
		push := readEvent(w, r, allowPR)
		if push == nil {
			return
		}
		if push.project != project || !slices.Contains(branches, push.branch) || (push.pr == nil && len(push.commits) == 0) || (push.pr != nil && !slices.Contains(branches, push.pr.Base)) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		repo, err := lookup(push.repository)
		if err != nil {
			log.Printf("Repository refresh failed: %v", err)
			http.Error(w, "repository discovery unavailable", http.StatusServiceUnavailable)
			return
		}
		if repo == "" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		select {
		case jobs <- buildJob{pr: push.pr, repo: repo, branch: push.branch, commits: push.commits}:
			log.Printf("Queued %s/%s branch=%q commits=%q", project, push.repository, push.branch, push.commits)
			w.WriteHeader(http.StatusAccepted)
		default:
			http.Error(w, "queue full", http.StatusServiceUnavailable)
		}
	})
	return mux
}
