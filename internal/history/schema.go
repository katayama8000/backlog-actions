package history

import (
	"database/sql"
	"regexp"
	"strings"
)

var sshURL = regexp.MustCompile(`^([a-zA-Z0-9-]+)@([a-zA-Z0-9-]+)\.git\.backlog\.(com|jp):/([A-Za-z0-9_-]+)/([A-Za-z0-9_.-]+)\.git$`)

func ParseSource(url string) (space, project, repository string, ok bool) {
	p := sshURL.FindStringSubmatch(url)
	if p == nil || p[1] != p[2] {
		return "", "", "", false
	}
	return p[1], p[4], p[5], true
}

func identity(label, source string) (string, string, string) {
	project, name, ok := strings.Cut(label, "/")
	if !ok {
		return "", "", label
	}
	space, p, n, valid := ParseSource(source)
	if !valid || p != project || n != name {
		space = ""
	}
	return space, project, name
}

func initSchema(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.Exec(`CREATE TABLE IF NOT EXISTS jobs (id INTEGER PRIMARY KEY, payload TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS deliveries (key BLOB PRIMARY KEY NOT NULL, received INTEGER NOT NULL);
 CREATE INDEX IF NOT EXISTS deliveries_received ON deliveries(received);
 CREATE TABLE IF NOT EXISTS worker_state (
 singleton INTEGER PRIMARY KEY CHECK(singleton=1), lease TEXT, expires INTEGER,
 run_id INTEGER, payload TEXT, started INTEGER NOT NULL DEFAULT 0
 );
 CREATE TABLE IF NOT EXISTS runs (
 id INTEGER PRIMARY KEY, space TEXT NOT NULL DEFAULT '', project TEXT NOT NULL DEFAULT '', repository TEXT,
 branch TEXT, sha TEXT, started INTEGER, finished INTEGER, status TEXT, output TEXT DEFAULT ''
 ); CREATE TABLE IF NOT EXISTS sources (run_id INTEGER PRIMARY KEY, url TEXT NOT NULL); CREATE TABLE IF NOT EXISTS pull_requests(run_id INTEGER PRIMARY KEY, number INTEGER NOT NULL, base TEXT NOT NULL, action TEXT NOT NULL)`)
	if err != nil {
		return err
	}
	var legacy bool
	if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('runs') WHERE name='repo')").Scan(&legacy); err != nil {
		return err
	}
	if legacy {
		if err = migrateLabels(tx); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Read only labels and URLs, leaving potentially large logs in SQLite.
func migrateLabels(tx *sql.Tx) error {
	rows, err := tx.Query("SELECT id,repo,coalesce(url,'') FROM runs LEFT JOIN sources ON run_id=id WHERE repo IS NOT NULL")
	if err != nil {
		return err
	}
	defer rows.Close()
	type entry struct {
		id         int64
		label, url string
	}
	var entries []entry
	for rows.Next() {
		var e entry
		if err = rows.Scan(&e.id, &e.label, &e.url); err != nil {
			return err
		}
		entries = append(entries, e)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if _, err = tx.Exec(`ALTER TABLE runs RENAME COLUMN repo TO repository;
 ALTER TABLE runs ADD COLUMN space TEXT NOT NULL DEFAULT '';
 ALTER TABLE runs ADD COLUMN project TEXT NOT NULL DEFAULT '';`); err != nil {
		return err
	}
	for _, e := range entries {
		space, project, name := identity(e.label, e.url)
		if _, err = tx.Exec("UPDATE runs SET space=?,project=?,repository=? WHERE id=?", space, project, name, e.id); err != nil {
			return err
		}
	}
	return nil
}
