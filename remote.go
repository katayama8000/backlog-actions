package main

import (
	"crypto/subtle"
	"errors"
	"log"
	"net/http"
	"os"
	"regexp"
	"time"
)

func serveRemote(repo, branch string) error {
	project, name, err := repositoryNames(repo)
	if err != nil {
		return err
	}
	token := os.Getenv("WEBHOOK_TOKEN")
	if !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(token) {
		return errors.New("set WEBHOOK_TOKEN to 32 random bytes encoded as lowercase hex")
	}
	os.Unsetenv("WEBHOOK_TOKEN")
	jobs := make(chan []string, 8)
	go func() {
		for commits := range jobs {
			if err := build(repo, branch, commits); err != nil {
				log.Printf("Build failed or skipped: %v", err)
			}
		}
	}()
	server := http.Server{Addr: listenAddress("8080"), Handler: remoteHandler(project, name, branch, token, jobs), ReadTimeout: 10 * time.Second}
	log.Printf("Listening on %s for %s/%s %s", server.Addr, project, name, branch)
	return server.ListenAndServe()
}

func remoteHandler(project, name, branch, token string, jobs chan<- []string) http.Handler {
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
		if push.project != project || push.repository != name || push.branch != branch || len(push.commits) == 0 {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		select {
		case jobs <- push.commits:
			log.Printf("Queued %s/%s branch=%q commits=%q", project, name, branch, push.commits)
			w.WriteHeader(http.StatusAccepted)
		default:
			http.Error(w, "queue full", http.StatusServiceUnavailable)
		}
	})
	return mux
}
