package ci

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"time"
)

type buildQueue struct {
	db   *sql.DB
	wake chan struct{}
}

func newBuildQueue(db *sql.DB) *buildQueue {
	return &buildQueue{db: db, wake: make(chan struct{}, 1)}
}

var ErrQueueFull = errors.New("queue full")

// The capacity check and insert share a single SQLite write statement.
func (q *buildQueue) enqueue(job buildJob) error {
	if err := insertJob(q.db, job); err != nil {
		return err
	}
	select {
	case q.wake <- struct{}{}:
	default:
	}
	return nil
}

func insertJob(db interface {
	Exec(string, ...any) (sql.Result, error)
}, job buildJob) error {
	payload, err := json.Marshal(job)
	if err != nil {
		return err
	}
	result, err := db.Exec(`INSERT INTO jobs(payload)
 SELECT ? WHERE (SELECT count(*) FROM jobs) < 8`, string(payload))
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrQueueFull
	}
	return nil
}

// Only waiting jobs survive restart. Never replay an already claimed workflow
// automatically, since it may have performed external side effects.
func (q *buildQueue) take() (buildJob, error) {
	var payload string
	err := q.db.QueryRow(`DELETE FROM jobs WHERE id = (SELECT min(id) FROM jobs)
 RETURNING payload`).Scan(&payload)
	if err != nil {
		return buildJob{}, err
	}
	var job buildJob
	err = json.Unmarshal([]byte(payload), &job)
	return job, err
}

func (q *buildQueue) work(stop <-chan struct{}, run func(buildJob)) {
	for {
		select {
		case <-stop:
			return
		default:
		}
		job, err := q.take()
		switch {
		case errors.Is(err, sql.ErrNoRows):
			select {
			case <-stop:
				return
			case <-q.wake:
			}
		case err != nil:
			log.Printf("Cannot read queued build: %v", err)
			select {
			case <-stop:
				return
			case <-time.After(time.Second):
			}
		default:
			run(job)
		}
	}
}
