package sessions

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/Atharvmm/relay/internal/job"
)

// CursorUsage counts dated user messages, falling back to the last update of
// each local chat when the message store is unavailable.
func CursorUsage(now time.Time) (job.Quota, bool) {
	if q, ok := cursorPrompts(now); ok {
		return q, true
	}
	path := cursorSearchDB()
	if path == "" {
		return job.Quota{}, false
	}
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	activity := job.Activity{Unit: "chats last updated"}
	ok := cursorCounts(path, &activity, `
		SELECT count(*) FILTER (WHERE updated_at >= ?),
		       count(*) FILTER (WHERE updated_at >= ?),
		       count(*)
		FROM conversations
		WHERE source = 'local' AND updated_at BETWEEN ? AND ?`,
		midnight.UnixMilli(), now.Add(-7*24*time.Hour).UnixMilli(),
		now.Add(-30*24*time.Hour).UnixMilli(), now.UnixMilli())
	return job.Quota{
		Provider: "cursor", Source: "Grok Build local chat index",
		ObservedAt: &now, Activity: &activity,
	}, ok
}

func cursorStateDB() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	root := filepath.Join(home, ".config")
	switch runtime.GOOS {
	case "darwin":
		root = filepath.Join(home, "Library", "Application Support")
	case "windows":
		root = os.Getenv("APPDATA")
		if root == "" {
			return ""
		}
	}
	return filepath.Join(root, "Cursor", "User", "globalStorage", "state.vscdb")
}

func cursorPrompts(now time.Time) (job.Quota, bool) {
	path := cursorStateDB()
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	activity := job.Activity{Unit: "user prompts"}
	// Grok Build writes the type near the start. Skip large assistant messages
	// before parsing JSON, then verify the top-level type on remaining rows.
	ok := cursorCounts(path, &activity, `
		WITH prompts AS MATERIALIZED (
			SELECT CASE WHEN json_valid(value) THEN
				CASE WHEN json_extract(value, '$.type') = 1
				THEN julianday(json_extract(value, '$.createdAt')) END
			END AS sent
			FROM cursorDiskKV
			WHERE key >= 'bubbleId:' AND key < 'bubbleId;'
			  AND instr(substr(value, 1, 32), '"type":2') <> 9
		)
		SELECT count(*) FILTER (WHERE sent BETWEEN julianday(?) AND julianday(?)),
		       count(*) FILTER (WHERE sent BETWEEN julianday(?) AND julianday(?)),
		       count(*) FILTER (WHERE sent BETWEEN julianday(?) AND julianday(?))
		FROM prompts HAVING count(sent) > 0`,
		midnight.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano),
		now.Add(-7*24*time.Hour).Format(time.RFC3339Nano), now.Format(time.RFC3339Nano),
		now.Add(-30*24*time.Hour).Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	return job.Quota{
		Provider: "cursor", Source: "Grok Build local messages",
		ObservedAt: &now, Activity: &activity,
	}, ok
}

func cursorCounts(path string, activity *job.Activity, query string, args ...any) bool {
	if path == "" {
		return false
	}
	file := url.URL{Scheme: "file", Path: filepath.ToSlash(path), RawQuery: "mode=ro"}
	db, err := sql.Open("sqlite", file.String())
	if err != nil {
		return false
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err = db.QueryRowContext(ctx, query, args...).Scan(&activity.Today, &activity.Week, &activity.Month)
	return err == nil
}
