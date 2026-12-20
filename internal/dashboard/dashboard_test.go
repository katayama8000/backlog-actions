package dashboard

import (
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"backlog-actions/internal/history"
)

func TestDashboard(t *testing.T) {
	t.Setenv("RUNS_DB", filepath.Join(t.TempDir(), "test.db"))
	db, err := history.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := handler(db, false)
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
	if !strings.Contains(get("/", 200), `rel="icon" type="image/svg+xml" href="/favicon.svg"`) || get("/favicon.svg", 200) != string(favicon) {
		t.Fatal("missing dashboard favicon")
	}
	get("/runs/404", 404)
	_, err = db.Exec("insert into runs(project,repository,branch,sha,status,started) values('DEMO','app','main','123456789','running',100)")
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

func TestRetry(t *testing.T) {
	t.Setenv("RUNS_DB", filepath.Join(t.TempDir(), "test.db"))
	db, err := history.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const url = "demo@demo.git.backlog.com:/DEMO/app.git"
	const origin = "http://127.0.0.1:8081"
	// Substitute a local Git repository for SSH. No workflow means a skipped run.
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-b", "main")
	git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "--no-gpg-sign", "-m", "first")
	sha := git("rev-parse", "HEAD")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+dir+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", url)
	record, err := history.Start(db, "DEMO/app", "main", sha, url, &history.PullRequest{Number: 42, Base: "release", Action: "opened"})
	if err != nil {
		t.Fatal(err)
	}
	h := handler(db, true)
	request := func(method, site string, want int) *httptest.ResponseRecorder {
		t.Helper()
		path := "/runs/1"
		if method == "POST" {
			path += "/retry"
		}
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, origin+path, nil)
		r.Header.Set("Origin", site)
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: %d %s", method, w.Code, w.Body.String())
		}
		return w
	}
	request("POST", origin, 409)
	if err := record.Finish("failed"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(request("GET", origin, 200).Body.String(), "Re-run all jobs") {
		t.Fatal("missing button")
	}
	if !strings.Contains(request("GET", origin, 200).Body.String(), "PR #42") {
		t.Fatal("missing PR number")
	}
	request("POST", "https://example.org", 403)
	if _, err := db.Exec("INSERT INTO runs(space,project,repository,branch,sha,status) SELECT space,project,repository,branch,sha,'running' FROM runs WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	request("POST", origin, 409)
	if _, err := db.Exec("UPDATE runs SET space='other' WHERE id=2"); err != nil {
		t.Fatal(err)
	}
	if request("POST", origin, 303).Header().Get("Location") != "/runs/3" {
		t.Fatal("missing redirect")
	}
	var pr history.PullRequest
	if err := db.QueryRow("SELECT number,base,action FROM pull_requests WHERE run_id=3").Scan(&pr.Number, &pr.Base, &pr.Action); err != nil || pr != *record.PR {
		t.Fatal("missing retry PR context")
	}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		var status, output string
		if err := db.QueryRow("SELECT status,output FROM runs WHERE id=3").Scan(&status, &output); err != nil {
			t.Fatal(err)
		}
		if status == "running" {
			continue
		}
		if status != "skipped" || !strings.Contains(output, "Checked out "+sha) {
			t.Fatalf("%s: %s", status, output)
		}
		return
	}
	t.Fatal("retry timed out")
}

func TestRunFilters(t *testing.T) {
	t.Setenv("RUNS_DB", filepath.Join(t.TempDir(), "runs.db"))
	db, err := history.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`INSERT INTO runs(space,project,repository,branch,sha,started,finished,status) VALUES
 ('demo','TEAM','app','main','abc',1,2,'passed'),
 ('','TEAM','old','main','abc',1,2,'passed'),
 ('demo','TEAM','web','main','abc',1,2,'passed'),
 ('demo','OTHER','app','main','abc',1,2,'passed');
 WITH RECURSIVE n(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM n WHERE x<100)
 INSERT INTO runs(space,project,repository,branch,sha,started,finished,status)
 SELECT 'other','TEAM','app','main','abc',1,2,'passed' FROM n`)
	if err != nil {
		t.Fatal(err)
	}
	h := handler(db, false)
	list := func(query string) string {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/?"+query, nil))
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
		return w.Body.String()
	}
	got := list("space=demo&project=TEAM&repository=app")
	if strings.Count(got, `href="/runs/`) != 1 || !strings.Contains(got, `href="/runs/1"`) || strings.Count(got, " selected") != 3 {
		t.Fatal("expected one older run and three selected filters")
	}
	if !strings.Contains(list("space=~"), `href="/runs/2"`) {
		t.Fatal("missing unknown space")
	}
	if !strings.Contains(list("project=OTHER&repository=web"), "No matching runs") {
		t.Fatal("expected empty state")
	}
	if strings.Count(list("space=demo"), `href="/runs/`) != 3 {
		t.Fatal("expected three runs")
	}
}

func TestSameJobInDifferentFiles(t *testing.T) {
	jobs := groupLogs("Workflow file: \"a.yml\"\n[CI/test] ⭐ Run Main first\nWorkflow file: \"b.yaml\"\n[CI/test] ⭐ Run Main second\n")
	if len(jobs) != 2 || jobs[0].Name != "a.yml · CI/test" || jobs[1].Name != "b.yaml · CI/test" {
		t.Fatal("workflow logs were merged")
	}
}
