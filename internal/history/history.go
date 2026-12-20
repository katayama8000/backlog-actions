package history

import (
	"bytes"
	"database/sql"
	"log"
	"os"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

func Open() (*sql.DB, error) {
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
 ); CREATE TABLE IF NOT EXISTS sources (run_id INTEGER PRIMARY KEY, url TEXT NOT NULL)`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

type RunLog struct {
	db   *sql.DB
	id   int64
	buf  bytes.Buffer
	last time.Time
}

// Keep the first MiB and update the dashboard at most once per second.
func (r *RunLog) Write(p []byte) (int, error) {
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

func NewLog(db *sql.DB, id int64) *RunLog { return &RunLog{db: db, id: id} }

func Start(db *sql.DB, label, branch, sha, source string) (*RunLog, error) {
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	result, err := tx.Exec("INSERT INTO runs(repo,branch,sha,started,status) VALUES(?,?,?,?,'running')", label, branch, sha, time.Now().UnixMilli())
	if err != nil {
		return nil, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return nil, err
	}

	if source != "" {
		if _, err = tx.Exec("INSERT INTO sources(run_id,url) VALUES(?,?)", id, source); err != nil {
			return nil, err
		}
	}
	return NewLog(db, id), tx.Commit()
}

func (r *RunLog) Finish(status string) error {
	_, saveErr := r.db.Exec("UPDATE runs SET status=?,finished=?,output=? WHERE id=?", status, time.Now().UnixMilli(), r.buf.String(), r.id)

	return saveErr
}
