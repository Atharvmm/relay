package sessions

import (
	"database/sql"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type Session struct {
	Provider  string
	ID        string
	Title     string
	Cwd       string
	UpdatedAt time.Time
	Active    bool
	WatchOnly bool
}

func ListExisting() []Session {
	var out []Session
	out = append(out, listCodex()...)
	out = append(out, listClaude()...)
	out = append(out, listCursor()...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Active != out[j].Active {
			return out[i].Active
		}
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

func listCodex() []Session {
	dbPath := latestCodexStateDB()
	if dbPath == "" {
		return nil
	}
	db, err := sql.Open("sqlite", dbPath+"?mode=ro&_pragma=busy_timeout(2000)")
	if err != nil {
		return nil
	}
	defer db.Close()

	rows, err := db.Query(`
SELECT id, COALESCE(name, ''), COALESCE(title, ''), COALESCE(preview, ''), COALESCE(first_user_message, ''), cwd, updated_at
FROM threads
WHERE archived = 0 AND COALESCE(thread_source, 'user') = 'user'
ORDER BY updated_at DESC`)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var out []Session
	for rows.Next() {
		var id, name, title, preview, first, cwd string
		var updated int64
		if err := rows.Scan(&id, &name, &title, &preview, &first, &cwd, &updated); err != nil {
			continue
		}
		label := firstNonEmpty(name, title, preview, first, "Codex session")
		out = append(out, Session{
			Provider:  "codex",
			ID:        id,
			Title:     compact(label),
			Cwd:       cwd,
			UpdatedAt: unixTime(updated),
			Active:    codexLockHeld(id),
		})
	}
	return out
}

func latestCodexStateDB() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	matches, _ := filepath.Glob(filepath.Join(home, ".codex", "state_*.sqlite"))
	if len(matches) == 0 {
		return ""
	}
	sort.Strings(matches)
	return matches[len(matches)-1]
}

func unixTime(v int64) time.Time {
	if v > 1_000_000_000_000 {
		return time.UnixMilli(v).UTC()
	}
	return time.Unix(v, 0).UTC()
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func compact(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 240 {
		return s[:240] + "…"
	}
	return s
}
