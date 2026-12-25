package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"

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

// Read Compose secrets before starting any child processes. Never let an
// empty or unreadable mount silently switch the receiver to local execution.
func tokenFromEnv(name string) (string, error) {
	value, set := os.LookupEnv(name)
	path, file := os.LookupEnv(name + "_FILE")
	if !file {
		return value, nil
	}
	if set {
		return "", fmt.Errorf("set only one of %s and %s_FILE", name, name)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read %s_FILE: %w", name, err)
	}
	value = strings.TrimSpace(string(data))
	if value == "" {
		return "", fmt.Errorf("%s_FILE is empty", name)
	}
	return value, nil
}

func main() {
	// Keep worker and Backlog credentials out of child process environments.
	_, configured := os.LookupEnv("WORKER_TOKEN")
	workerToken, err := tokenFromEnv("WORKER_TOKEN")
	if err != nil {
		log.Fatal(err)
	}
	os.Unsetenv("WORKER_TOKEN_FILE")
	os.Unsetenv("WORKER_TOKEN")
	key := os.Getenv("BACKLOG_API_KEY")
	os.Unsetenv("BACKLOG_API_KEY")
	if len(os.Args) > 1 {
		mode := os.Args[1]
		if mode == "healthcheck" {
			if err := ci.Healthcheck(os.Args[2:], workerToken); err != nil {
				log.Fatal(err)
			}
			return
		}
		if mode == "worker" {
			os.Unsetenv("WEBHOOK_TOKEN")
			if len(os.Args) != 3 {
				log.Fatal("usage: backlog-actions worker <server-url>")
			}
			log.Fatal(ci.Worker(os.Args[2], workerToken))
		}
		var webhookToken string
		if mode == "serve" || mode == "serve-project" {
			webhookToken, err = tokenFromEnv("WEBHOOK_TOKEN")
			if err != nil {
				log.Fatal(err)
			}
			os.Unsetenv("WEBHOOK_TOKEN")
			os.Unsetenv("WEBHOOK_TOKEN_FILE")
			if configured && workerToken == "" {
				log.Fatal("WORKER_TOKEN cannot be empty")
			}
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
			log.Fatal(ci.Serve(listenAddress("8080"), os.Args[4], repos, load, key, workerToken, webhookToken))
		}
		if os.Args[1] == "dashboard" {
			log.Fatal(dashboard.Serve(listenAddress("8081")))
		}
		if os.Args[1] == "serve" {
			if len(os.Args) < 4 {
				log.Fatal("usage: backlog-actions serve <backlog-ssh-url> <branch> [additional-ssh-url ...]")
			}
			log.Fatal(ci.Serve(listenAddress("8080"), os.Args[3], append([]string{os.Args[2]}, os.Args[4:]...), nil, key, workerToken, webhookToken))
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
