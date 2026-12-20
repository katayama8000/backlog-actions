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

func main() {
	if len(os.Args) > 1 {
		if os.Args[1] != "run" {
			log.Fatal("expected run or no arguments")
		}
		if err := runOnce(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	http.HandleFunc("POST /webhook", handleWebhook)
	log.Println("Listening on http://127.0.0.1:8080")
	log.Fatal(http.ListenAndServe("127.0.0.1:8080", nil))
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

func handleWebhook(w http.ResponseWriter, r *http.Request) {
	var event webhookEvent
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&event); err != nil || event.Type == 0 {
		http.Error(w, "invalid event", http.StatusBadRequest)
		return
	}

	push := event.Content
	branch, isBranch := strings.CutPrefix(push.Ref, "refs/heads/")
	if event.Type != gitPush || push.ChangeType == "delete" || !isBranch || branch == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	if event.Project.Key == "" || push.Repository.Name == "" {
		http.Error(w, "missing project or repository", http.StatusBadRequest)
		return
	}

	// Log all reported revisions without assuming which one is the branch tip.
	var commits []string
	for _, revision := range push.Revisions {
		if revision.SHA != "" {
			commits = append(commits, revision.SHA)
		}
	}
	log.Printf("Git push received project=%q repository=%q branch=%q commits=%q",
		event.Project.Key, push.Repository.Name, branch, commits)
	// Only query a local repository explicitly configured for this project.
	if repo := os.Getenv("LOCAL_GIT_DIR"); filepath.IsAbs(repo) &&
		event.Project.Key == os.Getenv("BACKLOG_PROJECT") && push.Repository.Name == os.Getenv("BACKLOG_REPO") {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		sha, err := verifiedTip(ctx, repo, push.Ref, commits)
		if err != nil {
			log.Printf("Skipping push: %v", err)
		} else {
			log.Printf("Verified branch tip: %s", sha)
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
			if os.Getenv("RUN_ACT") == "1" {
				runCtx, stop := context.WithTimeout(r.Context(), 5*time.Minute)
				defer stop()
				if err := runWorkflow(runCtx, dir, log.Writer()); err != nil {
					log.Printf("Workflow failed: %v", err)
					http.Error(w, "workflow failed", http.StatusInternalServerError)
					return
				}
			}
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
