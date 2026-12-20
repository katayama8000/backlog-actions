package ci

import (
	"crypto/subtle"
	"errors"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

type pushJob struct {
	repo    string
	commits []string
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

func Serve(addr, repo, branch string, additional ...string) error {
	project, repos, err := projectRepos(append([]string{repo}, additional...))
	if err != nil {
		return err
	}
	token := os.Getenv("WEBHOOK_TOKEN")
	if !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(token) {
		return errors.New("set WEBHOOK_TOKEN to 32 random bytes encoded as lowercase hex")
	}
	os.Unsetenv("WEBHOOK_TOKEN")
	jobs := make(chan pushJob, 8)
	go func() {
		for job := range jobs {
			if err := build(job.repo, branch, job.commits); err != nil {
				log.Printf("Build failed or skipped: %v", err)
			}
		}
	}()
	server := http.Server{Addr: addr, Handler: remoteHandler(project, repos, branch, token, jobs), ReadTimeout: 10 * time.Second}
	log.Printf("Listening on %s for %s (%d repositories) %s", server.Addr, project, len(repos), branch)
	return server.ListenAndServe()
}

func remoteHandler(project string, repos map[string]string, branch, token string, jobs chan<- pushJob) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /webhook/{token}", func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.PathValue("token")), []byte(token)) != 1 {
			http.NotFound(w, r)
			return
		}
		push := readPush(w, r)
		if push == nil {
			return
		}
		repo, allowed := repos[push.repository]
		if push.project != project || !allowed || push.branch != branch || len(push.commits) == 0 {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		select {
		case jobs <- pushJob{repo: repo, commits: push.commits}:
			log.Printf("Queued %s/%s branch=%q commits=%q", project, push.repository, branch, push.commits)
			w.WriteHeader(http.StatusAccepted)
		default:
			http.Error(w, "queue full", http.StatusServiceUnavailable)
		}
	})
	return mux
}
