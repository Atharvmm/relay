package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/Atharvmm/relay/internal/job"
)

func TestJobLifecycle(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "relay.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	created, err := s.CreateJob("mock", t.TempDir(), "do the thing", false)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetJob(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != job.StatusQueued {
		t.Fatalf("status=%s", got.Status)
	}
	got.Status = job.StatusRunning
	got.SessionID = "sess-1"
	if err := s.UpdateJob(got); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendLog(got.ID, "stdout", "hello"); err != nil {
		t.Fatal(err)
	}
	logs, err := s.Logs(got.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 || logs[0].Line != "hello" {
		t.Fatalf("logs=%v", logs)
	}
}

func TestImportSessionOnce(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "relay.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	first, err := s.ImportSession("codex", "sess-1", t.TempDir(), "Implement Sluice CDC pipeline", time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.ImportSession("codex", "sess-1", t.TempDir(), "Implement Sluice CDC pipeline", time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != second.ID || first.Status != job.StatusImported {
		t.Fatalf("import mismatch: %+v %+v", first, second)
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "relay.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	in := job.Settings{DefaultProvider: "codex", DefaultCwd: "/tmp", Unattended: true, DashboardPort: 7420}
	if err := s.SaveSettings(in); err != nil {
		t.Fatal(err)
	}
	out, err := s.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if out.DefaultProvider != "codex" || !out.Unattended {
		t.Fatalf("settings=%+v", out)
	}
}
