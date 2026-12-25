package sessions

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestListCodexUserThreads(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	codexDir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(codexDir, "state_5.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
CREATE TABLE threads (
  id TEXT PRIMARY KEY,
  title TEXT NOT NULL,
  cwd TEXT NOT NULL,
  updated_at INTEGER NOT NULL,
  archived INTEGER NOT NULL DEFAULT 0,
  thread_source TEXT,
  name TEXT,
  preview TEXT,
  first_user_message TEXT
);
INSERT INTO threads (id, title, cwd, updated_at, archived, thread_source, name, preview, first_user_message)
VALUES
  ('user-1', 'long title', '/tmp/app', 100, 0, 'user', 'Implement Sluice CDC pipeline', 'preview', 'first'),
  ('guard-1', 'Guardian review', '/tmp/app', 200, 0, 'guardian_review', 'Guardian review', '', ''),
  ('old-1', 'archived', '/tmp/app', 50, 1, 'user', 'Archived chat', '', '');
`)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	got := ListExisting()
	if len(got) != 1 {
		t.Fatalf("got %d sessions: %+v", len(got), got)
	}
	if got[0].ID != "user-1" || got[0].Title != "Implement Sluice CDC pipeline" {
		t.Fatalf("unexpected session %+v", got[0])
	}
}
