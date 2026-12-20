package main

import (
	"encoding/json"
	"log"
	"net/http"
)

const gitPush = 12

func main() {
	http.HandleFunc("POST /webhook", handleWebhook)
	log.Println("Listening on http://127.0.0.1:8080")
	log.Fatal(http.ListenAndServe("127.0.0.1:8080", nil))
}

func handleWebhook(w http.ResponseWriter, r *http.Request) {
	// Backlog のプロジェクト Webhook からイベント種別だけを読み取る。
	var event struct {
		Type int `json:"type"`
	}
	if err := json.NewDecoder(r.Body).Decode(&event); err != nil || event.Type == 0 {
		http.Error(w, "invalid event", http.StatusBadRequest)
		return
	}

	if event.Type == gitPush {
		log.Println("Git push received")
	}
	w.WriteHeader(http.StatusNoContent)
}
