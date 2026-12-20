package dashboard

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"backlog-actions/internal/history"
)

func TestDashboard(t *testing.T) {
	t.Setenv("RUNS_DB", filepath.Join(t.TempDir(), "test.db"))
	db, err := history.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := dashboardHandler(db)
	get := func(path string, want int) string {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want {
			t.Fatalf("%s: %d", path, w.Code)
		}
		return w.Body.String()
	}
	if !strings.Contains(get("/", 200), "No workflow runs yet") {
		t.Fatal("missing empty state")
	}
	if !strings.Contains(get("/", 200), `href="/dashboard.css"`) || get("/dashboard.css", 200) != string(stylesheet) {
		t.Fatal("missing dashboard stylesheet")
	}
	get("/runs/404", 404)
	_, err = db.Exec("insert into runs(repo,branch,sha,status,started) values('DEMO/app','main','123456789','running',100)")
	if err != nil {
		t.Fatal(err)
	}
	log := history.NewLog(db, 1)
	log.Write([]byte("\x1b[31m<script>alert(1)</script>\x1b[0m"))
	list := get("/", 200)
	if !strings.Contains(list, `href="/runs/1"`) || strings.Contains(list, "alert(1)") {
		t.Fatal("bad list")
	}
	detail := get("/runs/1", 200)
	if strings.Contains(detail, "<script>") || !strings.Contains(detail, "&lt;script&gt;") || strings.Contains(detail, "[31m") || !strings.Contains(detail, `http-equiv="refresh"`) {
		t.Fatal("bad log rendering")
	}
	if strings.Contains(detail, "<details") {
		t.Fatal("expected plain log")
	}
	log.Write([]byte("\n[ci/test] ⭐ Run Main <script>\n[ci/test]   ❌  Failure - Main <script>\n"))
	if err := log.Finish("failed"); err != nil {
		t.Fatal(err)
	}
	detail = get("/runs/1", 200)
	if !strings.Contains(detail, "<details open>") || !strings.Contains(detail, "Full log in original order") || strings.Contains(detail, "<script>") {
		t.Fatal("bad grouped output")
	}
	if _, err := db.Exec("update runs set status='failed', finished=2100"); err != nil {
		t.Fatal(err)
	}
	detail = get("/runs/1", 200)
	if !strings.Contains(detail, "failed") || !strings.Contains(detail, "2s") || strings.Contains(detail, `http-equiv="refresh"`) {
		t.Fatal("bad final state")
	}
}

func TestParallelJobs(t *testing.T) {
	jobs := groupLogs("[ci/a ] ⭐ Run Main test\n[ci/b] ⭐ Run Main build\n[ci/a]   | ❌  Failure - fake\n[ci/b]   ✅  Success - Main build\n[ci/a] ⭐ Run Complete job\n[ci/b] 🏁  Job succeeded")
	if len(jobs) != 2 || jobs[0].Name != "ci/a" || len(jobs[0].Steps) != 2 || jobs[1].Status != "passed" || jobs[1].Steps[0].Status != "passed" {
		t.Fatal("incorrect job or step grouping")
	}
	first := jobs[0].Steps[0]
	if first.Status != "" || !strings.Contains(first.Output(), "fake") || strings.Contains(first.Output(), "build") {
		t.Fatal("incorrect step output")
	}
}
