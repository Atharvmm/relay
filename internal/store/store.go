package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Atharvmm/relay/internal/config"
	"github.com/Atharvmm/relay/internal/job"
	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
}

type LogLine struct {
	ID        int64     `json:"id"`
	JobID     string    `json:"jobId"`
	Stream    string    `json:"stream"`
	Line      string    `json:"line"`
	CreatedAt time.Time `json:"createdAt"`
}

type Event struct {
	ID        int64     `json:"id"`
	JobID     string    `json:"jobId,omitempty"`
	Type      string    `json:"type"`
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"createdAt"`
}

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)")
	if err != nil {
		return nil, err
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func OpenDefault() (*Store, error) {
	if err := config.EnsureHome(); err != nil {
		return nil, err
	}
	return Open(config.DBPath())
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS jobs (
  id TEXT PRIMARY KEY,
  provider TEXT NOT NULL,
  cwd TEXT NOT NULL,
  prompt TEXT NOT NULL,
  status TEXT NOT NULL,
  session_id TEXT,
  last_error TEXT,
  pause_reason TEXT,
  resume_at INTEGER,
  unattended INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS logs (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  job_id TEXT NOT NULL,
  stream TEXT NOT NULL,
  line TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS events (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  job_id TEXT,
  type TEXT NOT NULL,
  message TEXT,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS settings (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS reminders (
  id TEXT PRIMARY KEY,
  provider TEXT NOT NULL,
  resets_at INTEGER NOT NULL,
  notify_at INTEGER NOT NULL,
  status TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  sent_at INTEGER,
  phone_scheduled INTEGER NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_reminders_provider_reset ON reminders(provider, resets_at);
CREATE INDEX IF NOT EXISTS idx_logs_job ON logs(job_id, id);
CREATE INDEX IF NOT EXISTS idx_jobs_status ON jobs(status);
CREATE INDEX IF NOT EXISTS idx_jobs_session ON jobs(provider, session_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_jobs_session_unique ON jobs(provider, session_id) WHERE session_id IS NOT NULL AND session_id != '';
`)
	if err != nil {
		return err
	}
	addedAuto, err := s.ensureColumn("jobs", "auto_resume", "INTEGER NOT NULL DEFAULT 0")
	if err != nil {
		return err
	}
	if _, err := s.ensureColumn("jobs", "watch_only", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if _, err := s.ensureColumn("reminders", "phone_scheduled", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if addedAuto {
		_, err = s.db.Exec(`UPDATE jobs SET auto_resume = 1 WHERE status IN ('queued', 'running', 'paused_quota', 'completed')`)
	}
	return err
}

func (s *Store) ensureColumn(table, column, ddl string) (bool, error) {
	rows, err := s.db.Query(`SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return false, err
		}
		if name == column {
			return false, nil
		}
	}
	_, err = s.db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + column + ` ` + ddl)
	return err == nil, err
}

const jobColumns = `id, provider, cwd, prompt, status, session_id, last_error, pause_reason, resume_at, unattended, auto_resume, watch_only, created_at, updated_at`

func (s *Store) CreateJob(provider, cwd, prompt string, unattended bool) (*job.Job, error) {
	now := time.Now().UTC()
	j := &job.Job{
		ID:         uuid.NewString(),
		Provider:   provider,
		Cwd:        cwd,
		Prompt:     prompt,
		Status:     job.StatusQueued,
		Unattended: unattended,
		AutoResume: true,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	_, err := s.db.Exec(`INSERT INTO jobs (id, provider, cwd, prompt, status, unattended, auto_resume, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?)`,
		j.ID, j.Provider, j.Cwd, j.Prompt, j.Status, boolToInt(j.Unattended), j.CreatedAt.Unix(), j.UpdatedAt.Unix())
	if err != nil {
		return nil, err
	}
	_ = s.AddEvent(j.ID, "job.created", "Job queued")
	return j, nil
}

func (s *Store) FindBySession(provider, sessionID string) (*job.Job, error) {
	row := s.db.QueryRow(`SELECT `+jobColumns+` FROM jobs WHERE provider = ? AND session_id = ?`, provider, sessionID)
	j, err := scanJob(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return j, err
}

func (s *Store) ImportSession(provider, sessionID, cwd, prompt string, updatedAt time.Time) (*job.Job, error) {
	return s.importSession(provider, sessionID, cwd, prompt, updatedAt, false)
}

func (s *Store) ImportWatchSession(provider, sessionID, cwd, prompt string, updatedAt time.Time) (*job.Job, error) {
	return s.importSession(provider, sessionID, cwd, prompt, updatedAt, true)
}

func (s *Store) importSession(provider, sessionID, cwd, prompt string, updatedAt time.Time, watchOnly bool) (*job.Job, error) {
	if existing, err := s.FindBySession(provider, sessionID); err != nil {
		return nil, err
	} else if existing != nil {
		return existing, nil
	}
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	j := &job.Job{
		ID:        uuid.NewString(),
		Provider:  provider,
		Cwd:       cwd,
		Prompt:    prompt,
		Status:    job.StatusImported,
		SessionID: sessionID,
		WatchOnly: watchOnly,
		CreatedAt: updatedAt,
		UpdatedAt: updatedAt,
	}
	_, err := s.db.Exec(`INSERT INTO jobs (id, provider, cwd, prompt, status, session_id, unattended, auto_resume, watch_only, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, 0, 0, ?, ?, ?)`,
		j.ID, j.Provider, j.Cwd, j.Prompt, j.Status, j.SessionID, boolToInt(j.WatchOnly), j.CreatedAt.Unix(), j.UpdatedAt.Unix())
	if err != nil {
		if existing, findErr := s.FindBySession(provider, sessionID); findErr == nil && existing != nil {
			return existing, nil
		}
		return nil, err
	}
	_ = s.AddEvent(j.ID, "job.imported", "Loaded existing "+provider+" session")
	_ = s.AppendLog(j.ID, "system", "Loaded existing "+provider+" session "+sessionID+". Continue it to resume the same chat.")
	return j, nil
}

func (s *Store) GetJob(id string) (*job.Job, error) {
	row := s.db.QueryRow(`SELECT `+jobColumns+` FROM jobs WHERE id = ?`, id)
	return scanJob(row)
}

func (s *Store) ListJobs() ([]job.Job, error) {
	rows, err := s.db.Query(`SELECT ` + jobColumns + ` FROM jobs ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []job.Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	if out == nil {
		out = []job.Job{}
	}
	return out, rows.Err()
}

func (s *Store) UpdateJob(j *job.Job) error {
	j.UpdatedAt = time.Now().UTC()
	var resume any
	if j.ResumeAt != nil {
		resume = j.ResumeAt.Unix()
	}
	_, err := s.db.Exec(`UPDATE jobs SET provider=?, cwd=?, prompt=?, status=?, session_id=?, last_error=?, pause_reason=?, resume_at=?, unattended=?, auto_resume=?, watch_only=?, updated_at=? WHERE id=?`,
		j.Provider, j.Cwd, j.Prompt, j.Status, nullIfEmpty(j.SessionID), nullIfEmpty(j.LastError), nullIfEmpty(j.PauseReason), resume, boolToInt(j.Unattended), boolToInt(j.AutoResume), boolToInt(j.WatchOnly), j.UpdatedAt.Unix(), j.ID)
	return err
}

func (s *Store) JobsByStatus(status job.Status) ([]job.Job, error) {
	rows, err := s.db.Query(`SELECT `+jobColumns+` FROM jobs WHERE status = ? ORDER BY created_at ASC`, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []job.Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	return out, rows.Err()
}

func (s *Store) UpsertReminder(provider string, resetsAt, notifyAt time.Time) (*job.Reminder, error) {
	id := provider + "-" + resetsAt.UTC().Format("20060102150405")
	now := time.Now().UTC()
	_, err := s.db.Exec(`INSERT INTO reminders (id, provider, resets_at, notify_at, status, created_at, phone_scheduled) VALUES (?, ?, ?, ?, 'scheduled', ?, 0)
ON CONFLICT(provider, resets_at) DO UPDATE SET
  notify_at=excluded.notify_at,
  phone_scheduled=CASE WHEN reminders.notify_at != excluded.notify_at THEN 0 ELSE reminders.phone_scheduled END
WHERE reminders.status='scheduled'`,
		id, provider, resetsAt.UTC().Unix(), notifyAt.UTC().Unix(), now.Unix())
	if err != nil {
		return nil, err
	}
	row := s.db.QueryRow(`SELECT id, provider, resets_at, notify_at, status, created_at, sent_at, phone_scheduled FROM reminders WHERE provider = ? AND resets_at = ?`, provider, resetsAt.UTC().Unix())
	return scanReminder(row)
}

func (s *Store) GetReminder(id string) (*job.Reminder, error) {
	row := s.db.QueryRow(`SELECT id, provider, resets_at, notify_at, status, created_at, sent_at, phone_scheduled FROM reminders WHERE id = ?`, id)
	return scanReminder(row)
}

func (s *Store) ListReminders() ([]job.Reminder, error) {
	rows, err := s.db.Query(`SELECT id, provider, resets_at, notify_at, status, created_at, sent_at, phone_scheduled FROM reminders ORDER BY notify_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []job.Reminder
	for rows.Next() {
		r, err := scanReminder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	if out == nil {
		out = []job.Reminder{}
	}
	return out, rows.Err()
}

func (s *Store) DueReminders(now time.Time) ([]job.Reminder, error) {
	rows, err := s.db.Query(`SELECT id, provider, resets_at, notify_at, status, created_at, sent_at, phone_scheduled FROM reminders WHERE status = 'scheduled' AND notify_at <= ? ORDER BY notify_at ASC`, now.UTC().Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []job.Reminder
	for rows.Next() {
		r, err := scanReminder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

func (s *Store) MarkReminderSent(id string, sentAt time.Time) error {
	_, err := s.db.Exec(`UPDATE reminders SET status='sent', sent_at=? WHERE id=?`, sentAt.UTC().Unix(), id)
	return err
}

func (s *Store) MarkPhoneScheduled(id string, scheduled bool) error {
	value := 0
	if scheduled {
		value = 1
	}
	_, err := s.db.Exec(`UPDATE reminders SET phone_scheduled=? WHERE id=?`, value, id)
	return err
}

func scanReminder(row scanner) (*job.Reminder, error) {
	var r job.Reminder
	var resets, notify, created int64
	var sent sql.NullInt64
	var phoneScheduled int
	if err := row.Scan(&r.ID, &r.Provider, &resets, &notify, &r.Status, &created, &sent, &phoneScheduled); err != nil {
		return nil, err
	}
	r.ResetsAt = time.Unix(resets, 0).UTC()
	r.NotifyAt = time.Unix(notify, 0).UTC()
	r.CreatedAt = time.Unix(created, 0).UTC()
	r.PhoneScheduled = phoneScheduled == 1
	if sent.Valid {
		t := time.Unix(sent.Int64, 0).UTC()
		r.SentAt = &t
	}
	return &r, nil
}

func (s *Store) SetAutoResume(id string, enabled bool) (*job.Job, error) {
	j, err := s.GetJob(id)
	if err != nil {
		return nil, err
	}
	j.AutoResume = enabled
	if err := s.UpdateJob(j); err != nil {
		return nil, err
	}
	return j, nil
}

func (s *Store) RecoverRunning() error {
	jobs, err := s.JobsByStatus(job.StatusRunning)
	if err != nil {
		return err
	}
	for i := range jobs {
		j := jobs[i]
		j.Status = job.StatusQueued
		j.LastError = "Recovered after daemon restart"
		if err := s.UpdateJob(&j); err != nil {
			return err
		}
		_ = s.AddEvent(j.ID, "job.recovered", "Daemon restarted; job re-queued")
		_ = s.AppendLog(j.ID, "system", "Relay recovered this job after a restart.")
	}
	return nil
}

func (s *Store) AppendLog(jobID, stream, line string) error {
	_, err := s.db.Exec(`INSERT INTO logs (job_id, stream, line, created_at) VALUES (?, ?, ?, ?)`, jobID, stream, line, time.Now().UTC().Unix())
	return err
}

func (s *Store) Logs(jobID string, afterID int64) ([]LogLine, error) {
	rows, err := s.db.Query(`SELECT id, job_id, stream, line, created_at FROM logs WHERE job_id = ? AND id > ? ORDER BY id ASC`, jobID, afterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LogLine
	for rows.Next() {
		var l LogLine
		var ts int64
		if err := rows.Scan(&l.ID, &l.JobID, &l.Stream, &l.Line, &ts); err != nil {
			return nil, err
		}
		l.CreatedAt = time.Unix(ts, 0).UTC()
		out = append(out, l)
	}
	if out == nil {
		out = []LogLine{}
	}
	return out, rows.Err()
}

func (s *Store) AddEvent(jobID, typ, message string) error {
	_, err := s.db.Exec(`INSERT INTO events (job_id, type, message, created_at) VALUES (?, ?, ?, ?)`, nullIfEmpty(jobID), typ, message, time.Now().UTC().Unix())
	return err
}

func (s *Store) EventsAfter(afterID int64) ([]Event, error) {
	rows, err := s.db.Query(`SELECT id, job_id, type, message, created_at FROM events WHERE id > ? ORDER BY id ASC LIMIT 200`, afterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		var jobID sql.NullString
		var ts int64
		if err := rows.Scan(&e.ID, &jobID, &e.Type, &e.Message, &ts); err != nil {
			return nil, err
		}
		e.JobID = jobID.String
		e.CreatedAt = time.Unix(ts, 0).UTC()
		out = append(out, e)
	}
	if out == nil {
		out = []Event{}
	}
	return out, rows.Err()
}

func (s *Store) LatestEventID() (int64, error) {
	var id sql.NullInt64
	err := s.db.QueryRow(`SELECT MAX(id) FROM events`).Scan(&id)
	if err != nil {
		return 0, err
	}
	return id.Int64, nil
}

func (s *Store) GetSettings() (job.Settings, error) {
	settings := job.DefaultSettings()
	rows, err := s.db.Query(`SELECT key, value FROM settings`)
	if err != nil {
		return settings, err
	}
	defer rows.Close()
	kv := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return settings, err
		}
		kv[k] = v
	}
	if raw, ok := kv["settings"]; ok {
		if err := json.Unmarshal([]byte(raw), &settings); err != nil {
			return job.DefaultSettings(), err
		}
	}
	normalized, err := job.NormalizeSettings(settings)
	if err != nil {
		return settings, err
	}
	return normalized, rows.Err()
}

func (s *Store) SaveSettings(settings job.Settings) error {
	normalized, err := job.NormalizeSettings(settings)
	if err != nil {
		return err
	}
	settings = normalized
	if settings.PhoneNotify && settings.NtfyTopic == "" {
		topic, err := job.NewNtfyTopic()
		if err != nil {
			return err
		}
		settings.NtfyTopic = topic
	}
	if !job.ValidProvider(settings.DefaultProvider) {
		return fmt.Errorf("unknown provider %q", settings.DefaultProvider)
	}
	raw, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO settings(key, value) VALUES('settings', ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, string(raw))
	return err
}

type scanner interface {
	Scan(dest ...any) error
}

func scanJob(row scanner) (*job.Job, error) {
	var j job.Job
	var session, lastErr, pause sql.NullString
	var resume sql.NullInt64
	var unattended, autoResume, watchOnly int
	var created, updated int64
	if err := row.Scan(&j.ID, &j.Provider, &j.Cwd, &j.Prompt, &j.Status, &session, &lastErr, &pause, &resume, &unattended, &autoResume, &watchOnly, &created, &updated); err != nil {
		return nil, err
	}
	j.SessionID = session.String
	j.LastError = lastErr.String
	j.PauseReason = pause.String
	j.Unattended = unattended == 1
	j.AutoResume = autoResume == 1
	j.WatchOnly = watchOnly == 1
	j.CreatedAt = time.Unix(created, 0).UTC()
	j.UpdatedAt = time.Unix(updated, 0).UTC()
	if resume.Valid {
		t := time.Unix(resume.Int64, 0).UTC()
		j.ResumeAt = &t
	}
	return &j, nil
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
