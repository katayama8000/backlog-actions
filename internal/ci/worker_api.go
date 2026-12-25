package ci

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"regexp"
	"slices"
	"sync/atomic"
	"time"

	"backlog-actions/internal/history"
)

// A permanent row prevents an accidental downgrade to local execution on
// restart. One receiver owns this database, with one active attempt at a time.
func configureWorker(db *sql.DB, token string) error {
	if token != "" {
		_, err := db.Exec("INSERT OR IGNORE INTO worker_state(singleton) VALUES(1)")
		return err
	}
	var remote bool
	if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM worker_state)").Scan(&remote); err != nil {
		return err
	}
	if remote {
		return errors.New("this database requires WORKER_TOKEN")
	}
	return nil
}

type workerAPI struct {
	db         *sql.DB
	token, key string
	branches   []string
	repos      *atomic.Pointer[map[string]string]
}

type assignment struct {
	Lease string
	Job   buildJob
}

type report struct {
	Lease, SHA, Status string
	Output             []byte
}

const leaseDuration = 6 * time.Minute
const logLimit = 1 << 20

var fullSHA = regexp.MustCompile("^[0-9a-f]{40}$")
var errRejected = errors.New("invalid or expired worker report")

var validWorkerToken = regexp.MustCompile("^[a-f0-9]{64}$").MatchString

func (a *workerAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if a.token == "" || r.Method != "POST" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+a.token)) != 1 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	var err error
	switch r.URL.Path {
	case "/worker/health":
		// Authenticated read-only probe. Never take a lease for a health check.
		var singleton int
		err = a.db.QueryRowContext(r.Context(), "SELECT singleton FROM worker_state WHERE singleton=1").Scan(&singleton)
	case "/worker/claim":
		var task assignment
		task, err = a.claim()
		if errors.Is(err, sql.ErrNoRows) {
			w.WriteHeader(204)
			return
		}
		if err == nil {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(task)
			return
		}
	case "/worker/start", "/worker/log", "/worker/finish":
		var m report
		body, readErr := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
		if readErr != nil || json.Unmarshal(body, &m) != nil || m.Lease == "" || len(m.Output) > logLimit+len(logMarker) {
			http.Error(w, "invalid report", 400)
			return
		}
		if r.URL.Path == "/worker/start" {
			err = a.start(r.Context(), m)
		} else {
			err = a.update(m, r.URL.Path == "/worker/finish")
		}
	default:
		http.NotFound(w, r)
		return
	}
	if errors.Is(err, errRejected) || errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "claim rejected", 409)
		return
	}
	if err != nil {
		log.Printf("Worker API: %v", err)
		http.Error(w, "worker unavailable", 503)
		return
	}
	w.WriteHeader(204)
}

func (a *workerAPI) allowed(j buildJob) bool {
	return j.allowed(*a.repos.Load(), a.branches, a.key != "" || j.RetryID != 0)
}

func (a *workerAPI) claim() (assignment, error) {
	var task assignment
	tx, err := a.db.Begin()
	if err != nil {
		return task, err
	}
	defer tx.Rollback()
	var payload string
	err = tx.QueryRow(`DELETE FROM jobs WHERE id=(SELECT min(id) FROM jobs)
 AND EXISTS(SELECT 1 FROM worker_state WHERE lease IS NULL) RETURNING payload`).Scan(&payload)
	if err != nil {
		return task, err
	}
	j := &task.Job
	if err = json.Unmarshal([]byte(payload), j); err != nil {
		return task, err
	}
	id := j.RetryID
	if !a.allowed(*j) {
		log.Printf("Skipping queued build outside current configuration: %q %q", j.Repo, j.Branch)
		if id != 0 {
			if _, err = tx.Exec("UPDATE runs SET status='skipped',finished=?,output='Outside current configuration' WHERE id=?", time.Now().UnixMilli(), id); err != nil {
				return task, err
			}
		}
		if err = tx.Commit(); err != nil {
			return task, err
		}
		return task, sql.ErrNoRows
	}
	if id == 0 {
		project, name, _ := repositoryNames(j.Repo)
		id, err = history.InsertRun(tx, project+"/"+name, j.Branch, "", j.Repo, j.PR)
		if err != nil {
			return task, err
		}
	}
	if j.RetryID != 0 {
		if err := tx.QueryRow("UPDATE runs SET status='running',started=? WHERE id=? AND status='queued' RETURNING id", time.Now().UnixMilli(), id).Scan(&id); err != nil {
			return task, err
		}
	}
	task.Lease = rand.Text()
	_, err = tx.Exec("UPDATE worker_state SET lease=?,expires=?,run_id=?,payload=?,started=0", task.Lease, time.Now().Add(leaseDuration).UnixMilli(), id, payload)
	if err != nil {
		return task, err
	}
	return task, tx.Commit()
}

// Verify the worker's proposed revision before allowing checkout. Never hold
// the database lock while calling Backlog. Recheck ownership in the write.
func (a *workerAPI) start(ctx context.Context, m report) error {
	var payload string
	err := a.db.QueryRow("SELECT payload FROM worker_state WHERE lease=? AND started=0 AND expires>?", m.Lease, time.Now().UnixMilli()).Scan(&payload)
	if err != nil {
		return err
	}
	var j buildJob
	if err = json.Unmarshal([]byte(payload), &j); err != nil {
		return err
	}
	pinned := j.PR == nil || j.PR.Action == "synchronize" || j.RetryID != 0
	if !a.allowed(j) || !fullSHA.MatchString(m.SHA) || (pinned && !slices.Contains(j.Commits, m.SHA)) {
		return errRejected
	}
	var prs []pullRequest
	if j.RetryID == 0 && a.key != "" {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if j.PR != nil {
			if err := verifyPR(ctx, j.Repo, a.key, j.Branch, j.PR); err != nil {
				return err
			}
		} else {
			prs, err = openPRs(ctx, j.Repo, a.key, j.Branch, a.branches)
			if err != nil {
				log.Printf("PR synchronization skipped: %v", err)
			}
		}
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id int64
	if err = tx.QueryRow("UPDATE worker_state SET started=1 WHERE lease=? AND started=0 AND expires>? RETURNING run_id", m.Lease, time.Now().UnixMilli()).Scan(&id); err != nil {
		return err
	}
	if _, err = tx.Exec("UPDATE runs SET sha=? WHERE id=?", m.SHA, id); err != nil {
		return err
	}
	// Internal fan-out is part of the accepted push, independent of the
	// admission limit on new webhook requests.
	for _, pr := range prs {
		follow := buildJob{Repo: j.Repo, Branch: j.Branch, Commits: []string{m.SHA}, PR: &pr}
		data, err := json.Marshal(follow)
		if err != nil {
			return err
		}
		if _, err = tx.Exec("INSERT INTO jobs(payload) VALUES(?)", string(data)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (a *workerAPI) update(m report, final bool) error {
	status := "running"
	var finished any
	if final {
		if !slices.Contains([]string{"passed", "failed", "skipped"}, m.Status) {
			return errRejected
		}
		status = m.Status
		finished = time.Now().UnixMilli()
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id int64
	err = tx.QueryRow(`UPDATE runs SET status=?,finished=?,output=? WHERE id=(
 SELECT run_id FROM worker_state WHERE lease=? AND expires>? AND
 (started=1 OR ? IN ('failed','skipped'))) AND status='running' RETURNING id`, status, finished, string(m.Output), m.Lease, time.Now().UnixMilli(), status).Scan(&id)
	if err != nil {
		return err
	}
	if final {
		if _, err = tx.Exec(clearLease); err != nil {
			return err
		}
	}
	return tx.Commit()
}

const clearLease = "UPDATE worker_state SET lease=NULL,expires=NULL,run_id=NULL,payload=NULL,started=0"

func (a *workerAPI) expire() error {
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id int64
	now := time.Now().UnixMilli()
	err = tx.QueryRow("SELECT run_id FROM worker_state WHERE expires<=?", now).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec("UPDATE runs SET status='failed',finished=?,output=output||? WHERE id=?", now, "\nWorker lease expired\n", id); err != nil {
		return err
	}
	if _, err = tx.Exec(clearLease); err != nil {
		return err
	}
	return tx.Commit()
}

func (a *workerAPI) reap(stop <-chan struct{}) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		if err := a.expire(); err != nil {
			log.Printf("Worker expiry: %v", err)
		}
		select {
		case <-stop:
			return
		case <-tick.C:
		}
	}
}
