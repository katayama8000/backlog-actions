package ci

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log"
	"regexp"
	"time"

	"backlog-actions/internal/executor"
	"backlog-actions/internal/history"
)

// Retry reserves a new run before returning so concurrent clicks cannot
// launch two copies. The browser supplies only the original run ID.
func Retry(db *sql.DB, id int64) (int64, error) {
	tx, err := db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var next int64
	var repo, space, project, name, branch, sha string
	err = tx.QueryRow(`INSERT INTO runs(space,project,repository,branch,sha,status,started)
 SELECT r.space,r.project,r.repository,r.branch,r.sha,'running',? FROM runs r JOIN sources s ON s.run_id=r.id
 WHERE r.id=? AND r.status='failed' AND NOT EXISTS (
 SELECT 1 FROM runs active WHERE active.space=r.space AND active.project=r.project AND active.repository=r.repository AND active.branch=r.branch
 AND active.sha=r.sha AND active.status IN ('running','queued'))
 RETURNING id,space,project,repository,branch,sha`, time.Now().UnixMilli(), id).Scan(&next, &space, &project, &name, &branch, &sha)
	if err != nil {
		return 0, err
	}
	if err = tx.QueryRow("SELECT url FROM sources WHERE run_id=?", id).Scan(&repo); err != nil {
		return 0, err
	}
	sp, p, n, ok := history.ParseSource(repo)
	if !ok || sp != space || p != project || n != name || !regexp.MustCompile("^[a-f0-9]{40}$").MatchString(sha) {
		return 0, errors.New("invalid retry source")
	}
	if _, err = tx.Exec("INSERT INTO sources(run_id,url) VALUES(?,?)", next, repo); err != nil {
		return 0, err
	}
	record := history.NewLog(db, next)
	var pr pullRequest
	err = tx.QueryRow("SELECT number,base,action FROM pull_requests WHERE run_id=?", id).Scan(&pr.Number, &pr.Base, &pr.Action)
	if err == nil {
		if err := pr.Save(tx, next); err != nil {
			return 0, err
		}
		record.PR = &pr
	} else if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	var remote bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM worker_state)").Scan(&remote); err != nil {
		return 0, err
	}
	if remote {
		if _, err := tx.Exec("UPDATE runs SET status='queued' WHERE id=?", next); err != nil {
			return 0, err
		}
		job := buildJob{Repo: repo, Branch: branch, PR: record.PR, Commits: []string{sha}, RetryID: next}
		if err := insertJob(tx, job); err != nil {
			return 0, err
		}
		return next, tx.Commit()
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if err := executeBuild(ctx, executor.Local{}, executor.Job{Repo: repo, Branch: branch, SHA: sha, Retry: true}, io.Discard, record); err != nil {
			log.Printf("Retry #%d: %v", next, err)
		}
	}()
	return next, nil
}
