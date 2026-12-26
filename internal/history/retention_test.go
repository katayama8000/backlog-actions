package history

import (
	"path/filepath"
	"testing"
	"time"
)

func TestRetention(t *testing.T) {
	for _, raw := range []string{"-1", "1h", "1.5", "36501"} {
		if _, err := RetentionDays(raw); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
	for raw, want := range map[string]int{"": 0, "0": 0, "30": 30} {
		if n, err := RetentionDays(raw); err != nil || n != want {
			t.Fatal(raw, n, err)
		}
	}
	t.Setenv("RUNS_DB", filepath.Join(t.TempDir(), "runs.db"))
	db, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO runs(id,status,finished,output) VALUES
 (1,'running',1,'active'),(2,'queued',1,'waiting'),(3,'failed',100,'boundary'),
 (4,'passed',101,'recent'),(5,'failed',NULL,'missing'),(6,'failed',99,'old'),(7,'skipped',1,'old');
 INSERT INTO sources(run_id,url) VALUES(6,'repo');
 INSERT INTO pull_requests(run_id,number,base,action) VALUES(6,42,'main','opened')`); err != nil {
		t.Fatal(err)
	}
	for range retentionBatch + 1 {
		if _, err := db.Exec("INSERT INTO runs(status,finished,output) VALUES('passed',2,'old')"); err != nil {
			t.Fatal(err)
		}
	}
	MaintainLogs(db, 0, nil)
	var count int
	if err := db.QueryRow("SELECT count(*) FROM runs WHERE output='old'").Scan(&count); err != nil || count != retentionBatch+3 {
		t.Fatal(count, err)
	}
	for range 2 {
		if err := expireLogs(db, time.UnixMilli(100), nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.QueryRow("SELECT count(*) FROM runs WHERE output=?", expiredOutput).Scan(&count); err != nil || count != retentionBatch+3 {
		t.Fatal(count, err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM runs JOIN sources ON id=sources.run_id JOIN pull_requests ON id=pull_requests.run_id WHERE id=6 AND status='failed' AND url='repo' AND number=42 AND output=?`, expiredOutput).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}
