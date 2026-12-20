package main

import (
	"log"
	"net/http"
	"os"

	"backlog-actions/internal/ci"
	"backlog-actions/internal/dashboard"
)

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
			log.Fatal(dashboard.Serve(listenAddress("8081")))
		}
		if os.Args[1] == "serve" {
			if len(os.Args) < 4 {
				log.Fatal("usage: backlog-actions serve <backlog-ssh-url> <branch> [additional-ssh-url ...]")
			}
			log.Fatal(ci.Serve(listenAddress("8080"), os.Args[2], os.Args[3], os.Args[4:]...))
		}
		if os.Args[1] != "run" {
			log.Fatal("expected dashboard, run, serve or no arguments")
		}
		if err := ci.Run(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	http.HandleFunc("POST /webhook", ci.HandleWebhook)
	log.Printf("Listening on http://%s", listenAddress("8080"))
	log.Fatal(http.ListenAndServe(listenAddress("8080"), nil))
}
