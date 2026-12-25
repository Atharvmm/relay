package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/Atharvmm/relay/internal/job"
	"github.com/Atharvmm/relay/internal/registry"
	"github.com/Atharvmm/relay/internal/scheduler"
	"github.com/Atharvmm/relay/internal/store"
)

func TestCreateAndListJobs(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	st, err := store.Open(filepath.Join(t.TempDir(), "relay.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	reg := registry.Default()
	sch := scheduler.New(st, reg)
	srv := New(st, sch, reg, nil)
	handler := srv.Handler()

	body, _ := json.Marshal(map[string]any{
		"provider": "mock",
		"cwd":      t.TempDir(),
		"prompt":   "hello",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/jobs", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/jobs", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status=%d", rec.Code)
	}
	var wrap struct {
		Jobs []job.Job `json:"jobs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &wrap); err != nil {
		t.Fatal(err)
	}
	if len(wrap.Jobs) != 1 {
		t.Fatalf("jobs=%d", len(wrap.Jobs))
	}
}

func TestCursorUsageUnavailable(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	handler := New(nil, nil, nil, nil).Handler()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/usage/cursor", nil))
	var q job.Quota
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &q) != nil || q.Provider != "cursor" || q.Activity != nil {
		t.Fatalf("missing history should not imply zero prompts: %s", rec.Body)
	}
}
