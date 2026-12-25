package sessions

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func cursorUsageDB(t *testing.T, name string) *sql.DB {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	if _, ok := CursorUsage(time.Now()); ok {
		t.Fatal("missing index must not report zero activity")
	}
	t.Setenv("APPDATA", home)
	dir := filepath.Dir(cursorStateDB())
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestCursorUsagePrompts(t *testing.T) {
	now := time.Date(2026, 5, 20, 1, 0, 0, 0, time.FixedZone("local", 19800))
	db := cursorUsageDB(t, "state.vscdb")
	if _, err := db.Exec("CREATE TABLE cursorDiskKV (key TEXT PRIMARY KEY, value BLOB)"); err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{
		"bubbleId:a": `{"type":1,"createdAt":"2026-05-19T19:00:00Z"}`,
		"bubbleId:b": `{"createdAt":"2026-05-18T12:00:00Z","type":1}`,
		"bubbleId:c": `{"type":1,"createdAt":"2026-05-01T12:00:00Z"}`,
		"bubbleId:d": `{"type":1,"createdAt":"2026-04-01T12:00:00Z"}`,
		"bubbleId:e": `{"type":2,"createdAt":"2026-05-19T19:00:00Z"}`,
		"bubbleId:f": `{"type":1,"createdAt":"2026-05-20T01:00:00Z"}`,
		"bubbleId:g": `{"type":1}`,
		"bubbleId:h": `{"type":1,`,
		"other":      `{"type":1,"createdAt":"2026-05-19T19:00:00Z"}`,
	} {
		if _, err := db.Exec("INSERT INTO cursorDiskKV VALUES (?, ?)", key, []byte(value)); err != nil {
			t.Fatal(err)
		}
	}
	q, ok := CursorUsage(now)
	if !ok || q.Activity == nil || q.Activity.Unit != "user prompts" || q.Activity.Today != 1 || q.Activity.Week != 2 || q.Activity.Month != 3 {
		t.Fatalf("unexpected prompt counts: %+v", q.Activity)
	}
}

func TestCursorUsageLocalChats(t *testing.T) {
	now := time.Date(2026, 5, 20, 1, 0, 0, 0, time.FixedZone("local", 19800))
	db := cursorUsageDB(t, "conversation-search.db")
	if _, err := db.Exec("CREATE TABLE conversations (source TEXT, updated_at INTEGER, is_archived INTEGER)"); err != nil {
		t.Fatal(err)
	}
	for _, age := range []time.Duration{-time.Hour, 0, time.Hour, 2 * time.Hour, 7 * 24 * time.Hour, 30 * 24 * time.Hour, 31 * 24 * time.Hour} {
		if _, err := db.Exec("INSERT INTO conversations VALUES ('local', ?, 1)", now.Add(-age).UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("INSERT INTO conversations VALUES ('cloud-cache', ?, 0)", now.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	q, ok := CursorUsage(now)
	if !ok || q.Provider != "cursor" || q.Activity == nil || q.ObservedAt == nil || !q.ObservedAt.Equal(now) {
		t.Fatalf("missing Cursor activity: %+v", q)
	}
	if a := q.Activity; a.Today != 2 || a.Week != 4 || a.Month != 5 || a.Unit != "chats last updated" {
		t.Fatalf("unexpected counts: %+v", a)
	}
	if q.Exhausted || q.ResetsAt != nil || q.WeeklyResetsAt != nil {
		t.Fatalf("chat counts cannot signal a limit: %+v", q)
	}
}
