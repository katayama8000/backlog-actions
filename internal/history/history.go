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
	err = initSchema(db)
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

type PullRequest struct {
	Number       int
	Base, Action string
}

func (p *PullRequest) Save(tx *sql.Tx, id int64) error {
	if p == nil {
		return nil
	}
	_, err := tx.Exec("INSERT INTO pull_requests(run_id,number,base,action) VALUES(?,?,?,?)", id, p.Number, p.Base, p.Action)
	return err
}

type RunLog struct {
	PR   *PullRequest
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

func Start(db *sql.DB, label, branch, sha, source string, pr *PullRequest) (*RunLog, error) {
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	id, err := InsertRun(tx, label, branch, sha, source, pr)
	if err != nil {
		return nil, err
	}
	record := NewLog(db, id)
	record.PR = pr
	return record, tx.Commit()
}

// InsertRun lets the remote receiver reserve a run and a worker lease atomically.
func InsertRun(tx *sql.Tx, label, branch, sha, source string, pr *PullRequest) (int64, error) {
	space, project, name := identity(label, source)
	result, err := tx.Exec("INSERT INTO runs(space,project,repository,branch,sha,started,status) VALUES(?,?,?,?,?,?,'running')", space, project, name, branch, sha, time.Now().UnixMilli())
	if err != nil {
		return 0, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, err
	}

	if source != "" {
		if _, err = tx.Exec("INSERT INTO sources(run_id,url) VALUES(?,?)", id, source); err != nil {
			return 0, err
		}
	}
	if err := pr.Save(tx, id); err != nil {
		return 0, err
	}
	return id, nil
}

func (r *RunLog) Finish(status string) error {
	_, saveErr := r.db.Exec("UPDATE runs SET status=?,finished=?,output=? WHERE id=?", status, time.Now().UnixMilli(), r.buf.String(), r.id)

	return saveErr
}
