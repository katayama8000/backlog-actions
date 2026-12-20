package dashboard

import (
	"database/sql"
	"net/url"
)

type runFilter struct {
	Key, Label, Selected string
	Options              []string
}

// Only the three fixed column names below are interpolated into SQL.
func runFilters(db *sql.DB, values url.Values) ([]runFilter, string, []any, error) {
	filters := []runFilter{{Key: "space", Label: "Space"}, {Key: "project", Label: "Project"}, {Key: "repository", Label: "Repository"}}
	where := " WHERE 1=1"
	var args []any
	for i := range filters {
		f := &filters[i]
		rows, err := db.Query("SELECT DISTINCT " + f.Key + " FROM runs WHERE " + f.Key + " IS NOT NULL ORDER BY 1")
		if err != nil {
			return nil, "", nil, err
		}
		for rows.Next() {
			var option string
			if err := rows.Scan(&option); err != nil {
				rows.Close()
				return nil, "", nil, err
			}
			if option == "" {
				option = "~"
			}
			f.Options = append(f.Options, option)
		}
		if err := rows.Err(); err != nil {
			return nil, "", nil, err
		}
		f.Selected = values.Get(f.Key)
		if f.Selected != "" {
			where += " AND " + f.Key + "=?"
			value := f.Selected
			if value == "~" {
				value = ""
			}
			args = append(args, value)
		}
	}
	return filters, where, args, nil
}
