package ci

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"backlog-actions/internal/executor"
	"backlog-actions/internal/workspace"
)

const gitPush = 12

type webhookEvent struct {
	Type    int `json:"type"`
	Project struct {
		Key string `json:"projectKey"`
	} `json:"project"`
	Content struct {
		Number       int
		Base, Branch string
		ChangeType   string `json:"change_type"`
		Ref          string `json:"ref"`
		Repository   struct {
			Name string `json:"name"`
		} `json:"repository"`
		Revisions []struct {
			SHA string `json:"rev"`
		} `json:"revisions"`
	} `json:"content"`
}

type eventInfo struct {
	delivery                    []byte
	pr                          *pullRequest
	project, repository, branch string
	commits                     []string
}

func readEvent(w http.ResponseWriter, r *http.Request, allowPR bool) *eventInfo {
	var raw json.RawMessage
	var event webhookEvent
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&raw); err != nil || json.Unmarshal(raw, &event) != nil || event.Type == 0 {
		http.Error(w, "invalid event", http.StatusBadRequest)
		return nil
	}

	push := event.Content
	if allowPR && (event.Type == 18 || event.Type == 19) {
		if push.Number <= 0 || push.Branch == "" || push.Base == "" || event.Project.Key == "" || push.Repository.Name == "" {
			http.Error(w, "invalid PR", 400)
			return nil
		}
		action := "opened"
		if event.Type == 19 {
			action = "edited"
		}
		return &eventInfo{delivery: raw, project: event.Project.Key, repository: push.Repository.Name, branch: push.Branch, pr: &pullRequest{Number: push.Number, Base: push.Base, Action: action}}
	}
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

	return &eventInfo{delivery: raw, project: event.Project.Key, repository: push.Repository.Name, branch: branch, commits: commits}
}

// Scope activity IDs to the repository and event type. Without an ID, include every field so
// different edits of the same PR can still trigger separate runs.
func deliveryKey(repo string, raw []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var body map[string]any
	if err := dec.Decode(&body); err != nil {
		return nil, err
	}
	identity := any(body)
	if id, ok := body["id"].(json.Number); ok {
		if n, err := id.Int64(); err == nil && n > 0 {
			identity = []any{body["type"], n}
		}
	}
	h := sha256.New()
	if err := json.NewEncoder(h).Encode([]any{repo, identity}); err != nil {
		return nil, err
	}
	return h.Sum(nil), nil
}

func HandleWebhook(w http.ResponseWriter, r *http.Request) {
	info := readEvent(w, r, false)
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
				if err := recordedBuild(runCtx, repo, info.project+"/"+info.repository, branch, sha, log.Writer(), nil); err != nil {
					log.Printf("Workflow failed: %v", err)
					http.Error(w, "workflow failed", http.StatusInternalServerError)
					return
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}
			temp, err := workspace.New()
			if err != nil {
				http.Error(w, "cannot create workspace", http.StatusInternalServerError)
				return
			}
			defer temp.Close()
			dir := filepath.Join(temp.Path, "checkout")
			job := executor.Job{Repo: repo, Branch: branch, SHA: sha}
			if err := job.Checkout(ctx, dir); err != nil {
				log.Printf("Skipping checkout: %v", err)
				http.Error(w, "checkout failed", http.StatusInternalServerError)
				return
			}
			log.Printf("Checked out %s", sha)

		}
	}
	w.WriteHeader(http.StatusNoContent)
}
