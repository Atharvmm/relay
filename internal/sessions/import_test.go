package sessions

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Atharvmm/relay/internal/job"
	"github.com/Atharvmm/relay/internal/store"
	_ "modernc.org/sqlite"
)

func TestImportIntoCreatesIdleJobs(t *testing.T) {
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
INSERT INTO threads (id, title, cwd, updated_at, archived, thread_source, name)
VALUES ('user-1', 'long title', '/tmp/app', 100, 0, 'user', 'Implement Sluice CDC pipeline');
`)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "relay.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	n, err := ImportInto(st)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("imported=%d", n)
	}
	n, err = ImportInto(st)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("second import=%d", n)
	}
	jobs, err := st.ListJobs()
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].Status != job.StatusImported || jobs[0].SessionID != "user-1" {
		t.Fatalf("jobs=%+v", jobs)
	}
}

func TestExpiredImportedPauseClearsWithoutLaunching(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	past := time.Now().Add(-time.Hour)
	j, err := st.ImportSession("codex", "idle", ".", "test", past)
	if err != nil {
		t.Fatal(err)
	}
	j.Status = job.StatusPausedQuota
	j.ResumeAt = &past
	j.PauseReason = "Usage limit reached"
	if err := st.UpdateJob(j); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(st); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetJob(j.ID)
	if err != nil || got.Status != job.StatusImported || got.ResumeAt != nil || got.AutoResume {
		t.Fatalf("after reset: %+v %v", got, err)
	}
}

func TestAutoResumeRespectsWeeklyLimitFromAnotherChat(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".codex", "sessions", "2026", "12", "25")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	row := fmt.Sprintf(`{"timestamp":%q,"payload":{"rate_limits":{"secondary":{"used_percent":100,"resets_at":%d}}}}`, now.Format(time.RFC3339Nano), now.Add(time.Hour).Unix())
	if err := os.WriteFile(filepath.Join(dir, "other.jsonl"), []byte(row), 0600); err != nil {
		t.Fatal(err)
	}
	j := job.Job{Provider: "codex", SessionID: "short", AutoResume: true, Status: job.StatusPausedQuota, ResumeAt: &now}
	if AutoResumeDue(j, now) {
		t.Fatal("weekly quota still exhausted")
	}
}
