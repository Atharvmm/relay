package notify

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/Atharvmm/relay/internal/job"
	"github.com/Atharvmm/relay/internal/store"
)

func TestScheduleUsesFiveMinuteLead(t *testing.T) {
	SkipAgent = true
	st, err := store.Open(filepath.Join(t.TempDir(), "relay.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	Now = func() time.Time { return now }
	reset := now.Add(40 * time.Minute)
	got, err := Schedule(st, "codex", reset)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil {
		t.Fatal("expected reminder")
	}
	want := reset.Add(-5 * time.Minute)
	if !got.NotifyAt.Equal(want) {
		t.Fatalf("notifyAt=%s want %s", got.NotifyAt, want)
	}
}

func TestTickDeliversDueReminderOnce(t *testing.T) {
	SkipAgent = true
	st, err := store.Open(filepath.Join(t.TempDir(), "relay.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	Now = func() time.Time { return now }
	delivered := 0
	Deliver = func(*store.Store, job.Reminder) error {
		delivered++
		return nil
	}
	reset := now.Add(3 * time.Minute)
	if _, err := Schedule(st, "claude", reset); err != nil {
		t.Fatal(err)
	}
	if delivered != 1 {
		t.Fatalf("delivered=%d", delivered)
	}
	if err := Tick(st); err != nil {
		t.Fatal(err)
	}
	if delivered != 1 {
		t.Fatalf("second tick delivered=%d", delivered)
	}
}

func TestDeliverPhonePostsToNtfy(t *testing.T) {
	SkipAgent = true
	st, err := store.Open(filepath.Join(t.TempDir(), "relay.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	var gotTitle, gotBody, gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotTitle = r.Header.Get("Title")
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	if err := st.SaveSettings(job.Settings{
		DefaultProvider: "mock",
		DashboardPort:   7420,
		PhoneNotify:     true,
		NtfyTopic:       "relay-testtopic",
		NtfyServer:      server.URL,
	}); err != nil {
		t.Fatal(err)
	}
	if err := deliverPhone(st, "Codex usage resets soon", "Codex usage resets at 5:39 PM, in about 5 minutes.", time.Time{}, ""); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/relay-testtopic" {
		t.Fatalf("path=%s", gotPath)
	}
	if gotTitle != "Codex usage resets soon" {
		t.Fatalf("title=%s", gotTitle)
	}
	if gotBody == "" {
		t.Fatal("expected body")
	}
}

func TestSchedulePublishesDelayedNtfy(t *testing.T) {
	SkipAgent = true
	st, err := store.Open(filepath.Join(t.TempDir(), "relay.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	var gotDelay, gotSeq, gotPath string
	posts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		posts++
		gotPath = r.URL.Path
		gotDelay = r.Header.Get("Delay")
		gotSeq = r.Header.Get("X-Sequence-ID")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	if err := st.SaveSettings(job.Settings{
		DefaultProvider: "mock",
		DashboardPort:   7420,
		PhoneNotify:     true,
		NtfyTopic:       "relay-testtopic",
		NtfyServer:      server.URL,
	}); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	Now = func() time.Time { return now }
	reset := now.Add(40 * time.Minute)
	got, err := Schedule(st, "codex", reset)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || !got.PhoneScheduled {
		t.Fatalf("expected phone schedule, got %+v", got)
	}
	if posts != 1 {
		t.Fatalf("posts=%d", posts)
	}
	if gotPath != "/relay-testtopic" {
		t.Fatalf("path=%s", gotPath)
	}
	wantDelay := reset.Add(-5 * time.Minute).UTC().Unix()
	if gotDelay != strconv.FormatInt(wantDelay, 10) {
		t.Fatalf("delay=%s want %d", gotDelay, wantDelay)
	}
	if gotSeq != got.ID {
		t.Fatalf("sequence=%s want %s", gotSeq, got.ID)
	}
	if err := SyncPhone(st); err != nil {
		t.Fatal(err)
	}
	if posts != 1 {
		t.Fatalf("repeat sync posts=%d", posts)
	}
}
