package ci

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log"
	"regexp"
	"time"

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
	var repo, label, branch, sha string
	err = tx.QueryRow(`INSERT INTO runs(repo,branch,sha,status,started)
 SELECT r.repo,r.branch,r.sha,'running',? FROM runs r JOIN sources s ON s.run_id=r.id
 WHERE r.id=? AND r.status='failed' AND NOT EXISTS (
 SELECT 1 FROM runs active WHERE active.repo=r.repo AND active.branch=r.branch
 AND active.sha=r.sha AND active.status='running')
 RETURNING id,repo,branch,sha`, time.Now().UnixMilli(), id).Scan(&next, &label, &branch, &sha)
	if err != nil {
		return 0, err
	}
	if err = tx.QueryRow("SELECT url FROM sources WHERE run_id=?", id).Scan(&repo); err != nil {
		return 0, err
	}
	project, name, err := repositoryNames(repo)
	if err != nil || project+"/"+name != label || !regexp.MustCompile("^[a-f0-9]{40}$").MatchString(sha) {
		return 0, errors.New("invalid retry source")
	}
	if _, err = tx.Exec("INSERT INTO sources(run_id,url) VALUES(?,?)", next, repo); err != nil {
		return 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if err := executeBuild(ctx, repo, branch, sha, io.Discard, history.NewLog(db, next), checkoutRetry); err != nil {
			log.Printf("Retry #%d: %v", next, err)
		}
	}()
	return next, nil
}
