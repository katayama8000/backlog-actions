package main

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
)

const gitPush = 12

func main() {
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
	w.WriteHeader(http.StatusNoContent)
}
