package main

import (
	"fmt"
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
	// Keep worker and Backlog credentials out of child process environments.
	workerToken, configured := os.LookupEnv("WORKER_TOKEN")
	os.Unsetenv("WORKER_TOKEN")
	key := os.Getenv("BACKLOG_API_KEY")
	os.Unsetenv("BACKLOG_API_KEY")
	if len(os.Args) > 1 {
		mode := os.Args[1]
		if mode == "worker" {
			os.Unsetenv("WEBHOOK_TOKEN")
			if len(os.Args) != 3 {
				log.Fatal("usage: backlog-actions worker <server-url>")
			}
			log.Fatal(ci.Worker(os.Args[2], workerToken))
		}
		if configured && workerToken == "" && (mode == "serve" || mode == "serve-project") {
			log.Fatal("WORKER_TOKEN cannot be empty")
		}
		if mode == "discover" || mode == "serve-project" {
			if (mode == "discover" && len(os.Args) != 4) || (mode == "serve-project" && len(os.Args) != 5) {
				log.Fatal("usage: discover <host> <project> or serve-project <host> <project> <branch>")
			}
			load := func() ([]string, error) { return ci.Discover(os.Args[2], os.Args[3], key) }
			repos, err := load()
			if err != nil {
				log.Fatal(err)
			}
			if mode == "discover" {
				for _, repo := range repos {
					fmt.Println(repo)
				}
				return
			}
			log.Fatal(ci.Serve(listenAddress("8080"), os.Args[4], repos, load, key, workerToken))
		}
		if os.Args[1] == "dashboard" {
			log.Fatal(dashboard.Serve(listenAddress("8081")))
		}
		if os.Args[1] == "serve" {
			if len(os.Args) < 4 {
				log.Fatal("usage: backlog-actions serve <backlog-ssh-url> <branch> [additional-ssh-url ...]")
			}
			log.Fatal(ci.Serve(listenAddress("8080"), os.Args[3], append([]string{os.Args[2]}, os.Args[4:]...), nil, key, workerToken))
		}
		if os.Args[1] != "run" {
			log.Fatal("expected worker, dashboard, run, serve, discover, serve-project or no arguments")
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
