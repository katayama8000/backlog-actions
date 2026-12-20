package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

func openHistory() (*sql.DB, error) {
	path := os.Getenv("RUNS_DB")
	if path == "" {
		path = "runs.db"
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	f.Close()
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS runs (
 id INTEGER PRIMARY KEY, repo TEXT, branch TEXT, sha TEXT,
 started INTEGER, finished INTEGER, status TEXT, output TEXT DEFAULT ''
 )`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

type runLog struct {
	db   *sql.DB
	id   int64
	buf  bytes.Buffer
	last time.Time
}

// Keep the first MiB and update the dashboard at most once per second.
func (r *runLog) Write(p []byte) (int, error) {
	const limit = 1 << 20
	if n := limit - r.buf.Len(); n > 0 {
		r.buf.Write(p[:min(n, len(p))])
		if r.buf.Len() == limit {
			r.buf.WriteString("\n[Log limit reached]\n")
		}
		if time.Since(r.last) >= time.Second {
			r.last = time.Now()
			if _, err := r.db.Exec("UPDATE runs SET output=? WHERE id=?", r.buf.String(), r.id); err != nil {
				log.Print(err)
			}
		}
	}
	return len(p), nil
}

func recordedBuild(ctx context.Context, repo, label, branch, sha string, output io.Writer) (err error) {
	db, err := openHistory()
	if err != nil {
		return err
	}
	defer db.Close()
	result, err := db.Exec("INSERT INTO runs(repo,branch,sha,started,status) VALUES(?,?,?,?,'running')", label, branch, sha, time.Now().UnixMilli())
	if err != nil {
		return err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return err
	}
	record := &runLog{db: db, id: id}
	out := io.MultiWriter(output, record)
	defer func() {
		status := "passed"
		if errors.Is(err, errNoWorkflow) {
			status = "skipped"
			fmt.Fprintln(out, err)
			err = nil
		} else if err != nil {
			status = "failed"
			fmt.Fprintln(out, err)
		}
		_, saveErr := db.Exec("UPDATE runs SET status=?,finished=?,output=? WHERE id=?", status, time.Now().UnixMilli(), record.buf.String(), id)
		err = errors.Join(err, saveErr)
	}()
	dir, err := os.MkdirTemp("", "backlog-actions-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err = checkout(ctx, repo, branch, sha, dir); err != nil {
		return fmt.Errorf("checkout: %w", err)
	}
	fmt.Fprintf(out, "Checked out %s\n", sha)
	return runWorkflow(ctx, dir, out)
}
