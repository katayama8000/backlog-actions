package ci

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"
)

// Healthcheck checks the dependencies of each service in the Compose stacks.
func Healthcheck(args []string, token string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	var origin string
	switch {
	case len(args) == 1 && args[0] == "dashboard":
		req, err := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1:8081/", nil)
		if err != nil {
			return err
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return fmt.Errorf("dashboard: %s", res.Status)
		}
		return nil
	case len(args) == 1 && args[0] == "server":
		origin = "http://127.0.0.1:8080"
	case len(args) == 2 && args[0] == "worker":
		origin = args[1]
		for _, name := range []string{"id_ed25519", "known_hosts"} {
			f, err := os.Open("/home/runner/.ssh/" + name)
			if err != nil {
				return err
			}
			info, err := f.Stat()
			f.Close()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() || info.Size() == 0 {
				return fmt.Errorf("missing SSH data in %s", name)
			}
		}
		client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", "/var/run/docker.sock")
		}}}
		req, err := http.NewRequestWithContext(ctx, "GET", "http://docker/_ping", nil)
		if err != nil {
			return err
		}
		res, err := client.Do(req)
		if err != nil {
			return err
		}
		res.Body.Close()
		if res.StatusCode != 200 {
			return fmt.Errorf("Docker: %s", res.Status)
		}
	default:
		return errors.New("usage: backlog-actions healthcheck server|dashboard|worker <server-url>")
	}
	c, err := newWorkerClient(origin, token)
	if err != nil {
		return err
	}
	return c.post(ctx, "health", report{}, nil)
}
