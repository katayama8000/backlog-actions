package history

import (
	"database/sql"
	"errors"
	"log"
	"strconv"
	"time"
)

const expiredOutput = "[Log expired by retention policy]"
const retentionBatch = 16

// RetentionDays accepts whole 24-hour periods. Empty or zero keeps all output.
func RetentionDays(raw string) (int, error) {
	if raw == "" {
		return 0, nil
	}
	days, err := strconv.Atoi(raw)
	if err != nil || days < 0 || days > 36500 {
		return 0, errors.New("LOG_RETENTION_DAYS must be a whole number from 0 (disabled) to 36500")
	}
	return days, nil
}

// Preserve run IDs, status, source and PR information used by retries.
// Limit each write transaction so the queue can keep using SQLite.
func expireLogs(db *sql.DB, cutoff time.Time, stop <-chan struct{}) error {
	var after int64
	for {
		select {
		case <-stop:
			return nil
		default:
		}
		rows, err := db.Query(`UPDATE runs SET output=? WHERE id IN (
 SELECT id FROM runs WHERE id>? AND status IN ('passed','failed','skipped')
 AND finished>0 AND finished<? AND output<>'' AND output<>? ORDER BY id LIMIT ?) RETURNING id`,
			expiredOutput, after, cutoff.UnixMilli(), expiredOutput, retentionBatch)
		if err != nil {
			return err
		}
		n := 0
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			after = max(after, id)
			n++
		}
		if err := rows.Err(); err != nil || n < retentionBatch {
			return err
		}
	}
}

func MaintainLogs(db *sql.DB, days int, stop <-chan struct{}) {
	if days <= 0 {
		return
	}
	log.Printf("Log retention enabled: expiring completed run output older than %d days", days)
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		if err := expireLogs(db, time.Now().UTC().AddDate(0, 0, -days), stop); err != nil {
			log.Printf("Log cleanup failed: %v", err)
		}
		select {
		case <-stop:
			return
		case <-ticker.C:
		}
	}
}
