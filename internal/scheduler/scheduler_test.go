package scheduler

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/Atharvmm/relay/internal/job"
	"github.com/Atharvmm/relay/internal/registry"
	"github.com/Atharvmm/relay/internal/store"
)

func TestMockQuotaPauseAndResume(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "relay.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	sch := New(st, registry.Default())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sch.Start(ctx)
	defer sch.Stop()

	created, err := st.CreateJob("mock", t.TempDir(), "demo [quota:2s]", false)
	if err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(8 * time.Second)
	var paused bool
	for time.Now().Before(deadline) {
		j, _ := st.GetJob(created.ID)
		if j.Status == job.StatusPausedQuota {
			paused = true
			if j.SessionID == "" {
				t.Fatal("expected session id while paused")
			}
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !paused {
		j, _ := st.GetJob(created.ID)
		t.Fatalf("job did not pause, status=%s err=%s", j.Status, j.LastError)
	}

	deadline = time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		j, _ := st.GetJob(created.ID)
		if j.Status == job.StatusCompleted {
			return
		}
		if j.Status == job.StatusFailed {
			t.Fatalf("job failed: %s", j.LastError)
		}
		time.Sleep(100 * time.Millisecond)
	}
	j, _ := st.GetJob(created.ID)
	t.Fatalf("job did not complete, status=%s", j.Status)
}

func TestImportedJobsStayIdle(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "relay.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	imported, err := st.ImportSession("mock", "sess-idle", t.TempDir(), "existing chat", time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	sch := New(st, registry.Default())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sch.Start(ctx)
	defer sch.Stop()
	time.Sleep(800 * time.Millisecond)
	got, err := st.GetJob(imported.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != job.StatusImported {
		t.Fatalf("imported job started: %s", got.Status)
	}
}
