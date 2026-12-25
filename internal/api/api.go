package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Atharvmm/relay/internal/config"
	"github.com/Atharvmm/relay/internal/job"
	"github.com/Atharvmm/relay/internal/launcher"
	"github.com/Atharvmm/relay/internal/notify"
	"github.com/Atharvmm/relay/internal/registry"
	"github.com/Atharvmm/relay/internal/scheduler"
	"github.com/Atharvmm/relay/internal/sessions"
	"github.com/Atharvmm/relay/internal/store"
)

type Server struct {
	store         *store.Store
	sched         *scheduler.Scheduler
	registry      *registry.Registry
	static        fs.FS
	startedAt     time.Time
	cursorMu      sync.Mutex
	cursorChecked time.Time
	cursorQuota   job.Quota
}

func New(st *store.Store, sched *scheduler.Scheduler, reg *registry.Registry, static fs.FS) *Server {
	return &Server{store: st, sched: sched, registry: reg, static: static, startedAt: time.Now().UTC()}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/doctor", s.handleDoctor)
	mux.HandleFunc("POST /api/desktop-icon", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/json" {
			w.WriteHeader(http.StatusUnsupportedMediaType)
			return
		}
		if err := launcher.Install(); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
	mux.HandleFunc("/api/settings", s.handleSettings)
	mux.HandleFunc("/api/notify/test", s.handleNotifyTest)
	mux.HandleFunc("GET /api/usage/cursor", s.handleCursorUsage)
	mux.HandleFunc("/api/jobs", s.handleJobs)
	mux.HandleFunc("/api/jobs/", s.handleJob)
	mux.HandleFunc("/api/events", s.handleEvents)
	if s.static != nil {
		fileServer := http.FileServer(http.FS(s.static))
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				http.NotFound(w, r)
				return
			}
			path := strings.TrimPrefix(r.URL.Path, "/")
			if path == "" {
				path = "index.html"
			}
			if _, err := fs.Stat(s.static, path); err != nil {
				r.URL.Path = "/"
				http.ServeFileFS(w, r, s.static, "index.html")
				return
			}
			fileServer.ServeHTTP(w, r)
		})
	}
	return withCORS(mux)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"daemon":    true,
		"version":   config.Version,
		"startedAt": s.startedAt,
	})
}

func (s *Server) handleDoctor(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, map[string]any{"checks": s.registry.Doctor(ctx)})
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		settings, err := s.store.GetSettings()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, settings)
	case http.MethodPut:
		var settings job.Settings
		if err := json.NewDecoder(r.Body).Decode(&settings); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		if err := s.store.SaveSettings(settings); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		stored, err := s.store.GetSettings()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		_ = notify.SyncPhone(s.store)
		writeJSON(w, http.StatusOK, stored)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleNotifyTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if err := notify.SendTest(s.store); err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// Cursor's editor database can be large. Share one bounded scan across tabs,
// invalidating at local midnight so yesterday's prompts never count as today.
func (s *Server) handleCursorUsage(w http.ResponseWriter, r *http.Request) {
	s.cursorMu.Lock()
	defer s.cursorMu.Unlock()
	now := time.Now()
	if now.Sub(s.cursorChecked) >= 2*time.Minute || now.YearDay() != s.cursorChecked.YearDay() {
		q, ok := sessions.CursorUsage(now)
		if !ok {
			q = job.Quota{Provider: "cursor"}
		}
		s.cursorQuota = q
		s.cursorChecked = now
	}
	writeJSON(w, http.StatusOK, s.cursorQuota)
}

func (s *Server) handleJobs(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		jobs, err := s.store.ListJobs()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		for i := range jobs {
			sessions.Enrich(&jobs[i])
		}
		reminders, _ := s.store.ListReminders()
		writeJSON(w, http.StatusOK, map[string]any{"jobs": jobs, "quotas": sessions.LatestQuotas(), "reminders": reminders})
	case http.MethodPost:
		var req struct {
			Provider   string `json:"provider"`
			Cwd        string `json:"cwd"`
			Prompt     string `json:"prompt"`
			Unattended bool   `json:"unattended"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		settings, _ := s.store.GetSettings()
		if req.Provider == "" {
			req.Provider = settings.DefaultProvider
		}
		if req.Cwd == "" {
			req.Cwd = settings.DefaultCwd
		}
		if req.Cwd == "" {
			cwd, _ := os.Getwd()
			req.Cwd = cwd
		}
		if !job.ValidProvider(req.Provider) {
			writeError(w, http.StatusBadRequest, fmt.Errorf("unknown provider"))
			return
		}
		if strings.TrimSpace(req.Prompt) == "" {
			writeError(w, http.StatusBadRequest, fmt.Errorf("prompt is required"))
			return
		}
		abs, err := filepath.Abs(req.Cwd)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		if st, err := os.Stat(abs); err != nil || !st.IsDir() {
			writeError(w, http.StatusBadRequest, fmt.Errorf("working directory does not exist"))
			return
		}
		created, err := s.store.CreateJob(req.Provider, abs, req.Prompt, req.Unattended)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusCreated, created)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleJob(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/jobs/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	id := parts[0]
	if len(parts) == 1 && r.Method == http.MethodGet {
		j, err := s.store.GetJob(id)
		if err != nil {
			writeError(w, http.StatusNotFound, err)
			return
		}
		sessions.Enrich(j)
		writeJSON(w, http.StatusOK, j)
		return
	}
	if len(parts) == 2 && parts[1] == "logs" && r.Method == http.MethodGet {
		after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
		logs, err := s.store.Logs(id, after)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"logs": logs})
		return
	}
	if len(parts) == 2 && parts[1] == "auto-resume" && r.Method == http.MethodPost {
		var req struct {
			Enabled bool `json:"enabled"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		j, err := s.store.SetAutoResume(id, req.Enabled)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		sessions.Enrich(j)
		writeJSON(w, http.StatusOK, j)
		return
	}
	if len(parts) == 2 && parts[1] == "resume" && r.Method == http.MethodPost {
		if err := s.sched.ResumeJob(id); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		j, _ := s.store.GetJob(id)
		writeJSON(w, http.StatusOK, j)
		return
	}
	if len(parts) == 2 && parts[1] == "cancel" && r.Method == http.MethodPost {
		if err := s.sched.CancelJob(id); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		j, _ := s.store.GetJob(id)
		writeJSON(w, http.StatusOK, j)
		return
	}
	http.NotFound(w, r)
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, fmt.Errorf("streaming unsupported"))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	after, _ := s.store.LatestEventID()
	if v := r.URL.Query().Get("after"); v != "" {
		after, _ = strconv.ParseInt(v, 10, 64)
	}
	ctx := r.Context()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	fmt.Fprintf(w, "event: ready\ndata: {\"ok\":true}\n\n")
	flusher.Flush()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			events, err := s.store.EventsAfter(after)
			if err != nil {
				return
			}
			for _, evt := range events {
				payload, _ := json.Marshal(evt)
				fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", evt.ID, evt.Type, payload)
				after = evt.ID
			}
			flusher.Flush()
		}
	}
}

func ListenAndServe(addr string, handler http.Handler) error {
	srv := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	return srv.ListenAndServe()
}

func ListenAndServeListener(ln net.Listener, handler http.Handler) error {
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	return srv.Serve(ln)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "http://127.0.0.1")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func DecodeJSON(r io.Reader, v any) error {
	return json.NewDecoder(r).Decode(v)
}

func Ping(ctx context.Context, addr string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/api/health", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health status %d", resp.StatusCode)
	}
	return nil
}
