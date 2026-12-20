package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const gitPush = 12

func listenAddress(port string) string {
	host := os.Getenv("LISTEN_HOST")
	if host == "" {
		host = "127.0.0.1"
	}
	return host + ":" + port
}

func main() {
	if len(os.Args) > 1 {
		if os.Args[1] == "dashboard" {
			log.Fatal(serveDashboard())
		}
		if os.Args[1] == "serve" {
			if len(os.Args) != 4 {
				log.Fatal("usage: backlog-actions serve <backlog-ssh-url> <branch>")
			}
			log.Fatal(serveRemote(os.Args[2], os.Args[3]))
		}
		if os.Args[1] != "run" {
			log.Fatal("expected dashboard, run, serve or no arguments")
		}
		if err := runOnce(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	http.HandleFunc("POST /webhook", handleWebhook)
	log.Printf("Listening on http://%s", listenAddress("8080"))
	log.Fatal(http.ListenAndServe(listenAddress("8080"), nil))
}

type webhookEvent struct {
	Type    int `json:"type"`
	Project struct {
		Key string `json:"projectKey"`
	} `json:"project"`
	Content struct {
		ChangeType string `json:"change_type"`
		Ref        string `json:"ref"`
		Repository struct {
			Name string `json:"name"`
		} `json:"repository"`
		Revisions []struct {
			SHA string `json:"rev"`
		} `json:"revisions"`
	} `json:"content"`
}

type pushInfo struct {
	project, repository, branch string
	commits                     []string
}

func readPush(w http.ResponseWriter, r *http.Request) *pushInfo {
	var event webhookEvent
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&event); err != nil || event.Type == 0 {
		http.Error(w, "invalid event", http.StatusBadRequest)
		return nil
	}

	push := event.Content
	branch, isBranch := strings.CutPrefix(push.Ref, "refs/heads/")
	if event.Type != gitPush || push.ChangeType == "delete" || !isBranch || branch == "" {
		w.WriteHeader(http.StatusNoContent)
		return nil
	}

	if event.Project.Key == "" || push.Repository.Name == "" {
		http.Error(w, "missing project or repository", http.StatusBadRequest)
		return nil
	}

	// Log all reported revisions without assuming which one is the branch tip.
	var commits []string
	for _, revision := range push.Revisions {
		if revision.SHA != "" {
			commits = append(commits, revision.SHA)
		}
	}

	return &pushInfo{event.Project.Key, push.Repository.Name, branch, commits}
}

func handleWebhook(w http.ResponseWriter, r *http.Request) {
	info := readPush(w, r)
	if info == nil {
		return
	}
	branch, commits := info.branch, info.commits
	log.Printf("Git push received project=%q repository=%q branch=%q commits=%q", info.project, info.repository, branch, commits)
	// Only query a local repository explicitly configured for this project.
	if repo := os.Getenv("LOCAL_GIT_DIR"); filepath.IsAbs(repo) &&
		info.project == os.Getenv("BACKLOG_PROJECT") && info.repository == os.Getenv("BACKLOG_REPO") {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		sha, err := verifiedTip(ctx, repo, "refs/heads/"+branch, commits)
		if err != nil {
			log.Printf("Skipping push: %v", err)
		} else {
			log.Printf("Verified branch tip: %s", sha)
			if os.Getenv("RUN_ACT") == "1" {
				runCtx, stop := context.WithTimeout(r.Context(), 5*time.Minute)
				defer stop()
				if err := recordedBuild(runCtx, repo, info.project+"/"+info.repository, branch, sha, log.Writer()); err != nil {
					log.Printf("Workflow failed: %v", err)
					http.Error(w, "workflow failed", http.StatusInternalServerError)
					return
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}
			dir, err := os.MkdirTemp("", "backlog-actions-*")
			if err != nil {
				http.Error(w, "cannot create workspace", http.StatusInternalServerError)
				return
			}
			defer os.RemoveAll(dir)
			if err := checkout(ctx, repo, branch, sha, dir); err != nil {
				log.Printf("Skipping checkout: %v", err)
				http.Error(w, "checkout failed", http.StatusInternalServerError)
				return
			}
			log.Printf("Checked out %s", sha)

		}
	}
	w.WriteHeader(http.StatusNoContent)
}
