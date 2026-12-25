package ci

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"backlog-actions/internal/executor"
)

type workerClient struct {
	base, token string
	http        *http.Client
}

func newWorkerClient(base, token string) (*workerClient, error) {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" && u.Path != "/" {
		return nil, errors.New("expected a worker server origin")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback()) {
		return nil, errors.New("worker requires HTTPS except on a loopback IP")
	}
	if !validWorkerToken(token) {
		return nil, errors.New("set WORKER_TOKEN to 32 random bytes encoded as lowercase hex")
	}
	return &workerClient{strings.TrimSuffix(base, "/"), token, &http.Client{
		Timeout:       40 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func Worker(base, token string) error {
	c, err := newWorkerClient(base, token)
	if err != nil {
		return err
	}
	for {
		worked, err := c.once(context.Background())
		if err != nil {
			log.Printf("Worker: %v", err)
		}
		if !worked || err != nil {
			time.Sleep(2 * time.Second)
		}
	}
}

func (c *workerClient) post(ctx context.Context, action string, m report, task *assignment) error {
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", c.base+"/worker/"+action, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNoContent {
		return nil
	}
	if task != nil && resp.StatusCode == http.StatusOK {
		return json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(task)
	}
	return fmt.Errorf("worker %s: HTTP %d", action, resp.StatusCode)
}

func (c *workerClient) once(parent context.Context) (bool, error) {
	ctx, cancel := context.WithTimeout(parent, 5*time.Minute)
	defer cancel()
	var task assignment
	if err := c.post(ctx, "claim", report{}, &task); err != nil {
		return false, err
	}
	if task.Lease == "" {
		return false, nil
	}
	var out workerLog
	err := c.execute(ctx, task, &out)
	status := "passed"
	if err != nil {
		status = "failed"
		if errors.Is(err, errTipNotReported) || errors.Is(err, executor.ErrNoMatch) || errors.Is(err, executor.ErrNoWorkflow) {
			status = "skipped"
		}
		fmt.Fprintln(&out, err)
	}
	// A workflow timeout must still leave time to report its outcome.
	finish, stop := context.WithTimeout(parent, 15*time.Second)
	defer stop()
	m := report{Lease: task.Lease, Status: status, Output: out.snapshot()}
	return true, c.post(finish, "finish", m, nil)
}

func (c *workerClient) execute(ctx context.Context, task assignment, out *workerLog) error {
	j := task.Job
	if _, _, err := repositoryNames(j.Repo); err != nil {
		return err
	}
	var sha string
	var err error
	switch {
	case j.RetryID != 0:
		if len(j.Commits) != 1 {
			return errors.New("missing original commit")
		}
		sha = j.Commits[0]
	case j.PR != nil && j.PR.Action != "synchronize":
		sha, err = branchTip(ctx, j.Repo, "refs/heads/"+j.Branch)
	default:
		sha, err = verifiedTip(ctx, j.Repo, "refs/heads/"+j.Branch, j.Commits)
	}
	if err != nil {
		return fmt.Errorf("verify branch tip: %w", err)
	}
	if !fullSHA.MatchString(sha) {
		return errors.New("invalid revision")
	}
	if err := c.post(ctx, "start", report{Lease: task.Lease, SHA: sha}, nil); err != nil {
		return err
	}
	job := executor.Job{Repo: j.Repo, Branch: j.Branch, SHA: sha, Retry: j.RetryID != 0, PR: (*executor.PullRequest)(j.PR)}
	done := make(chan error, 1)
	go func() { done <- (executor.Local{}).Run(ctx, job, out) }()
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	sent := 0
	for {
		select {
		case err := <-done:
			return err
		case <-tick.C:
			data := out.snapshot()
			if len(data) == sent {
				continue
			}
			upload, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := c.post(upload, "log", report{Lease: task.Lease, Output: data}, nil)
			cancel()
			if err != nil {
				log.Printf("Log update: %v", err)
			} else {
				sent = len(data)
			}
		}
	}
}

// Snapshot writes are idempotent. A dropped update is covered by the next
// snapshot or final report, without blocking act's stdout and stderr.
const logMarker = "\n[Log limit reached]\n"

type workerLog struct {
	mu   sync.Mutex
	data []byte
}

func (w *workerLog) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if n := logLimit - len(w.data); n > 0 {
		w.data = append(w.data, p[:min(n, len(p))]...)
		if len(w.data) == logLimit {
			w.data = append(w.data, logMarker...)
		}
	}
	return len(p), nil
}

func (w *workerLog) snapshot() []byte {
	w.mu.Lock()
	defer w.mu.Unlock()
	return bytes.Clone(w.data)
}
