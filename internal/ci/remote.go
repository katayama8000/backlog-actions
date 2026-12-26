package ci

import (
	"crypto/subtle"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"backlog-actions/internal/history"
)

type buildJob struct {
	RetryID      int64 `json:",omitempty"`
	PR           *pullRequest
	Repo, Branch string
	Commits      []string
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

func Serve(addr, branch string, urls []string, reload repoLoader, key, workerToken, token string) error {
	project, repos, err := projectRepos(urls)
	if err != nil {
		return err
	}
	if !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(token) {
		return errors.New("set WEBHOOK_TOKEN to 32 random bytes encoded as lowercase hex")
	}
	if workerToken != "" && (!validWorkerToken(workerToken) || workerToken == token) {
		return errors.New("use a separate 64-character lowercase hex WORKER_TOKEN")
	}
	days, err := history.RetentionDays(os.Getenv("LOG_RETENTION_DAYS"))
	if err != nil {
		return err
	}
	db, err := history.Open()
	if err != nil {
		return err
	}
	defer db.Close()
	jobs := newBuildQueue(db)
	branches := trustedBranches(branch)
	var current atomic.Pointer[map[string]string]
	current.Store(&repos)
	server := http.Server{Addr: addr, Handler: remoteHandler(project, &current, branch, token, jobs, reload, key != ""), ReadTimeout: 10 * time.Second}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	stop := make(chan struct{})
	defer close(stop)
	if err := configureWorker(db, workerToken); err != nil {
		listener.Close()
		return err
	}
	if workerToken != "" {
		api := &workerAPI{db: db, token: workerToken, key: key, branches: branches, repos: &current}
		mux := http.NewServeMux()
		mux.Handle("/worker/", api)
		mux.Handle("/", server.Handler)
		server.Handler = mux
		go api.reap(stop)
		log.Print("Remote worker mode enabled")
	} else {
		go jobs.work(stop, func(job buildJob) {
			if !job.allowed(*current.Load(), branches, key != "") {
				log.Printf("Skipping queued build outside current configuration: %q %q", job.Repo, job.Branch)
				return
			}
			if err := build(job, key, branches); err != nil {
				log.Printf("Build failed or skipped: %v", err)
			}
		})
	}
	if days > 0 {
		go history.MaintainLogs(db, days, stop)
	}
	log.Printf("Listening on %s for %s (%d repositories) %s", server.Addr, project, len(repos), branch)
	return server.Serve(listener)
}

func (job buildJob) allowed(repos map[string]string, branches []string, allowPR bool) bool {
	_, name, err := repositoryNames(job.Repo)
	return err == nil && repos[name] == job.Repo && job.Branch != "" && slices.Contains(branches, job.Branch) &&
		(job.PR == nil || (allowPR && job.PR.Base != "" && slices.Contains(branches, job.PR.Base)))
}

func remoteHandler(project string, current *atomic.Pointer[map[string]string], branch, token string, jobs *buildQueue, reload repoLoader, allowPR bool) http.Handler {
	// Publish immutable snapshots. Only a cache miss waits for the API.
	branches := trustedBranches(branch)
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
		job := buildJob{PR: push.pr, Repo: repo, Branch: push.branch, Commits: push.commits}
		queued, err := jobs.receive(job, push.delivery)
		if err != nil {
			if errors.Is(err, ErrQueueFull) {
				http.Error(w, "queue full", http.StatusServiceUnavailable)
			} else {
				log.Printf("Cannot queue build: %v", err)
				http.Error(w, "queue unavailable", http.StatusServiceUnavailable)
			}
			return
		}
		if !queued {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		log.Printf("Queued %s/%s branch=%q commits=%q", project, push.repository, push.branch, push.commits)
		w.WriteHeader(http.StatusAccepted)
	})
	return mux
}
