package history

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestUpgradeHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runs.db")
	t.Setenv("RUNS_DB", path)
	old, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = old.Exec(`CREATE TABLE runs(id INTEGER PRIMARY KEY,repo TEXT,branch TEXT,sha TEXT,started INTEGER,finished INTEGER,status TEXT,output TEXT DEFAULT '');
 CREATE TABLE sources(run_id INTEGER PRIMARY KEY,url TEXT NOT NULL);
 INSERT INTO runs(id,repo,status,output) VALUES(1,'DEMO/app','passed','first'),(2,'DEMO/app','failed','second'),(3,'legacy','passed','third');
 INSERT INTO sources VALUES(2,'demo@demo.git.backlog.jp:/DEMO/app.git');`)
	old.Close()
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		db, err := Open()
		if err != nil {
			t.Fatal(err)
		}
		for i, want := range [][5]string{{"", "DEMO", "app", "passed", "first"}, {"demo", "DEMO", "app", "failed", "second"}, {"", "", "legacy", "passed", "third"}} {
			var got [5]string
			if err := db.QueryRow("SELECT space,project,repository,status,output FROM runs WHERE id=?", i+1).Scan(&got[0], &got[1], &got[2], &got[3], &got[4]); err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		}
		db.Close()
	}
}
