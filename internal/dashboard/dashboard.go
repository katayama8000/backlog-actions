package dashboard

import (
	"backlog-actions/internal/ci"
	"database/sql"
	_ "embed"
	"errors"
	"html/template"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"backlog-actions/internal/history"
)

//go:embed dashboard.html
var page string

//go:embed favicon.svg
var favicon []byte

//go:embed dashboard.css
var stylesheet []byte

var dashboard = template.Must(template.New("runs").Parse(page))
var ansi = regexp.MustCompile("\x1b" + `\[[0-9;]*m`)

type runRow struct {
	PR                                                   int
	CanRetry                                             bool
	Jobs                                                 []*jobLog
	ID                                                   int64
	Repo, Branch, SHA, Status, Started, Duration, Output string
}

func Serve(addr string) error {
	db, err := history.Open()
	if err != nil {
		return err
	}
	defer db.Close()
	log.Printf("Dashboard: http://%s", addr)
	return http.ListenAndServe(addr, handler(db, addr == "127.0.0.1:8081"))
}

func handler(db *sql.DB, retries bool) http.Handler {
	mux := http.NewServeMux()
	if retries {
		mux.HandleFunc("POST /runs/{id}/retry", func(w http.ResponseWriter, r *http.Request) {
			if (r.Host != "127.0.0.1:8081" && r.Host != "localhost:8081") || r.Header.Get("Origin") != "http://"+r.Host {
				http.Error(w, "Local dashboard only", 403)
				return
			}
			id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
			if err != nil || id < 1 {
				http.NotFound(w, r)
				return
			}
			next, err := ci.Retry(db, id)
			if errors.Is(err, ci.ErrQueueFull) {
				http.Error(w, "Build queue full", http.StatusServiceUnavailable)
				return
			}
			if errors.Is(err, sql.ErrNoRows) {
				http.Error(w, "Run unavailable or already running", 409)
				return
			}
			if err != nil {
				log.Print(err)
				http.Error(w, "Cannot start retry", 500)
				return
			}
			http.Redirect(w, r, "/runs/"+strconv.FormatInt(next, 10), http.StatusSeeOther)
		})
	}
	mux.HandleFunc("GET /favicon.svg", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write(favicon)
	})
	mux.HandleFunc("GET /dashboard.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Write(stylesheet)
	})
	show := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; form-action 'self'; frame-ancestors 'none'")
		id := r.PathValue("id")
		const columns = "SELECT id,coalesce((SELECT number FROM pull_requests WHERE run_id=runs.id),0),concat_ws('/',nullif(space,''),nullif(project,''),repository),branch,sha,status,started,finished,"
		var query string
		var filters []runFilter
		var args []any
		if id != "" {
			query = columns + "output,EXISTS(SELECT 1 FROM sources WHERE run_id=runs.id) FROM runs WHERE id=?"
			args = []any{id}
		} else {
			var where string
			var err error
			filters, where, args, err = runFilters(db, r.URL.Query())
			if err != nil {
				http.Error(w, "Cannot load filters", 500)
				return
			}
			query = columns + "'',0 FROM runs" + where + " ORDER BY id DESC LIMIT 100"
		}
		rows, err := db.Query(query, args...)
		if err != nil {
			http.Error(w, "Cannot read runs", 500)
			return
		}
		defer rows.Close()
		data := struct {
			Filters         []runFilter
			Filtered        bool
			Runs            []runRow
			Detail, Refresh bool
		}{Detail: id != "", Filters: filters, Filtered: id == "" && len(args) > 0}
		for rows.Next() {
			var row runRow
			var start int64
			var end sql.NullInt64
			if err := rows.Scan(&row.ID, &row.PR, &row.Repo, &row.Branch, &row.SHA, &row.Status, &start, &end, &row.Output, &row.CanRetry); err != nil {
				http.Error(w, "Cannot read run", 500)
				return
			}
			if !end.Valid {
				end.Int64 = time.Now().UnixMilli()
				data.Refresh = true
			}
			row.Duration = (time.Duration(end.Int64-start) * time.Millisecond).Round(100 * time.Millisecond).String()
			row.Started = time.UnixMilli(start).Local().Format("Jan 02, 2006 · 15:04:05 MST")
			row.Output = ansi.ReplaceAllString(row.Output, "")
			row.CanRetry = retries && len(row.SHA) == 40 && row.CanRetry && row.Status == "failed"
			row.Jobs = groupLogs(row.Output)
			data.Runs = append(data.Runs, row)
		}
		if rows.Err() != nil {
			http.Error(w, "Cannot read runs", 500)
			return
		}
		if data.Detail && len(data.Runs) == 0 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := dashboard.Execute(w, data); err != nil {
			log.Print(err)
		}
	}
	mux.HandleFunc("GET /{$}", show)
	mux.HandleFunc("GET /runs/{id}", show)
	return mux
}
