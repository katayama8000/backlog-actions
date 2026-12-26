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

// Claim a delivery and queue it atomically. Even a full queue can acknowledge
// an already accepted delivery. Failed inserts leave no receipt behind.
func (q *buildQueue) receive(job buildJob, raw []byte) (bool, error) {
	key, err := deliveryKey(job.Repo, raw)
	if err != nil {
		return false, err
	}
	tx, err := q.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	now := time.Now()
	if _, err := tx.Exec("DELETE FROM deliveries WHERE received <= ?", now.Add(-24*time.Hour).UnixMilli()); err != nil {
		return false, err
	}
	res, err := tx.Exec("INSERT INTO deliveries(key,received) VALUES(?,?) ON CONFLICT(key) DO NOTHING", key, now.UnixMilli())
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return false, err
	}
	if err := insertJob(tx, job); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	q.notify()
	return true, nil
}

func (q *buildQueue) notify() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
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
