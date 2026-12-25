package sessions

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

func listClaude() []Session {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	root := filepath.Join(home, ".claude", "projects")
	matches, _ := filepath.Glob(filepath.Join(root, "*", "*.jsonl"))
	var out []Session
	for _, path := range matches {
		base := filepath.Base(path)
		id := strings.TrimSuffix(base, ".jsonl")
		if id == "" || strings.Contains(path, string(filepath.Separator)+"subagents"+string(filepath.Separator)) {
			continue
		}
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		title, cwd := claudeMeta(path)
		if title == "" {
			title = "Claude Code session"
		}
		if cwd == "" {
			cwd = claudeCwd(filepath.Base(filepath.Dir(path)))
		}
		out = append(out, Session{
			Provider:  "claude",
			ID:        id,
			Title:     compact(title),
			Cwd:       cwd,
			UpdatedAt: info.ModTime().UTC(),
		})
	}
	return out
}

func claudeMeta(path string) (title, cwd string) {
	f, err := os.Open(path)
	if err != nil {
		return "", ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() && (title == "" || cwd == "") {
		var row map[string]any
		if json.Unmarshal(sc.Bytes(), &row) != nil {
			continue
		}
		if title == "" {
			if t, ok := row["title"].(string); ok {
				title = t
			}
			if typ, _ := row["type"].(string); typ == "ai-title" {
				if t, ok := row["title"].(string); ok {
					title = t
				}
			}
		}
		if cwd == "" {
			if c, ok := row["cwd"].(string); ok {
				cwd = c
			}
		}
	}
	return title, cwd
}

func claudeCwd(dir string) string {
	dir = strings.TrimPrefix(dir, "-")
	if dir == "" {
		return "."
	}
	return "/" + strings.ReplaceAll(dir, "-", "/")
}

func listCursor() []Session {
	var out []Session
	seen := map[string]bool{}
	for _, sess := range cursorCLI() {
		seen[sess.ID] = true
		out = append(out, sess)
	}
	for _, sess := range cursorIDE() {
		if seen[sess.ID] {
			continue
		}
		out = append(out, sess)
	}
	return out
}

func cursorCLI() []Session {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	matches, _ := filepath.Glob(filepath.Join(home, ".cursor", "chats", "*", "*", "meta.json"))
	var out []Session
	for _, meta := range matches {
		raw, err := os.ReadFile(meta)
		if err != nil {
			continue
		}
		var row map[string]any
		if json.Unmarshal(raw, &row) != nil {
			continue
		}
		id := filepath.Base(filepath.Dir(meta))
		title, _ := row["title"].(string)
		cwd, _ := row["cwd"].(string)
		if title == "" {
			title = "Grok Build CLI chat"
		}
		info, _ := os.Stat(meta)
		updated := time.Now().UTC()
		if info != nil {
			updated = info.ModTime().UTC()
		}
		out = append(out, Session{
			Provider:  "cursor",
			ID:        id,
			Title:     compact(title),
			Cwd:       cwd,
			UpdatedAt: updated,
		})
	}
	return out
}

func cursorIDE() []Session {
	dbPath := cursorSearchDB()
	if dbPath == "" {
		return nil
	}
	db, err := sql.Open("sqlite", dbPath+"?mode=ro&_pragma=busy_timeout(2000)")
	if err != nil {
		return nil
	}
	defer db.Close()
	rows, err := db.Query(`SELECT id, title, updated_at FROM conversations WHERE is_archived = 0 AND TRIM(title) != '' ORDER BY updated_at DESC LIMIT 40`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		var id, title string
		var updated int64
		if err := rows.Scan(&id, &title, &updated); err != nil {
			continue
		}
		cwd := cursorCwd(id)
		out = append(out, Session{
			Provider:  "cursor",
			ID:        id,
			Title:     compact(title),
			Cwd:       cwd,
			UpdatedAt: unixTime(updated),
			WatchOnly: true,
		})
	}
	return out
}

func cursorSearchDB() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	candidates := []string{
		filepath.Join(home, "Library", "Application Support", "Cursor", "User", "globalStorage", "conversation-search.db"),
		filepath.Join(home, ".config", "Cursor", "User", "globalStorage", "conversation-search.db"),
	}
	if runtime.GOOS == "windows" {
		if app := os.Getenv("APPDATA"); app != "" {
			candidates = append(candidates, filepath.Join(app, "Cursor", "User", "globalStorage", "conversation-search.db"))
		}
	}
	for _, path := range candidates {
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return ""
}

func cursorCwd(id string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	matches, _ := filepath.Glob(filepath.Join(home, ".cursor", "projects", "*", "agent-transcripts", id, id+".jsonl"))
	if len(matches) == 0 {
		return "."
	}
	project := filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(matches[0]))))
	if decoded := existingPathFromProject(project); decoded != "" {
		return decoded
	}
	return project
}

func existingPathFromProject(project string) string {
	parts := strings.Split(project, "-")
	if len(parts) < 2 {
		return ""
	}
	cur := "/"
	i := 0
	if parts[0] == "Users" || parts[0] == "home" {
		cur = "/" + parts[0]
		i = 1
	} else {
		return ""
	}
	for i < len(parts) {
		matched := false
		for j := len(parts); j > i; j-- {
			cand := filepath.Join(cur, strings.Join(parts[i:j], "-"))
			if st, err := os.Stat(cand); err == nil && st.IsDir() {
				cur = cand
				i = j
				matched = true
				break
			}
		}
		if !matched {
			return ""
		}
	}
	return cur
}
