package dashboard

import (
	"database/sql"
	_ "embed"
	"html/template"
	"log"
	"net/http"
	"regexp"
	"time"

	"backlog-actions/internal/history"
)

//go:embed dashboard.html
var page string

//go:embed dashboard.css
var stylesheet []byte

var dashboard = template.Must(template.New("runs").Parse(page))
var ansi = regexp.MustCompile("\x1b" + `\[[0-9;]*m`)

type runRow struct {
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
	return http.ListenAndServe(addr, dashboardHandler(db))
}

func dashboardHandler(db *sql.DB) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /dashboard.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Write(stylesheet)
	})
	show := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; frame-ancestors 'none'")
		id := r.PathValue("id")
		query := "SELECT id,repo,branch,sha,status,started,finished,'' FROM runs ORDER BY id DESC LIMIT 100"
		var args []any
		if id != "" {
			query = "SELECT id,repo,branch,sha,status,started,finished,output FROM runs WHERE id=?"
			args = []any{id}
		}
		rows, err := db.Query(query, args...)
		if err != nil {
			http.Error(w, "Cannot read runs", 500)
			return
		}
		defer rows.Close()
		data := struct {
			Runs            []runRow
			Detail, Refresh bool
		}{Detail: id != ""}
		for rows.Next() {
			var row runRow
			var start int64
			var end sql.NullInt64
			if err := rows.Scan(&row.ID, &row.Repo, &row.Branch, &row.SHA, &row.Status, &start, &end, &row.Output); err != nil {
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
