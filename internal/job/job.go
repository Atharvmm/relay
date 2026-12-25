package job

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"time"
)

type Status string

const (
	StatusQueued      Status = "queued"
	StatusRunning     Status = "running"
	StatusPausedQuota Status = "paused_quota"
	StatusImported    Status = "imported"
	StatusCompleted   Status = "completed"
	StatusFailed      Status = "failed"
	StatusCancelled   Status = "cancelled"
)

type Job struct {
	ID          string     `json:"id"`
	Provider    string     `json:"provider"`
	Cwd         string     `json:"cwd"`
	Prompt      string     `json:"prompt"`
	Status      Status     `json:"status"`
	SessionID   string     `json:"sessionId,omitempty"`
	LastError   string     `json:"lastError,omitempty"`
	PauseReason string     `json:"pauseReason,omitempty"`
	ResumeAt    *time.Time `json:"resumeAt,omitempty"`
	Unattended  bool       `json:"unattended"`
	AutoResume  bool       `json:"autoResume"`
	WatchOnly   bool       `json:"watchOnly"`
	Activity    string     `json:"activity,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
}

type Activity struct {
	Unit  string `json:"unit"`
	Today int    `json:"today"`
	Week  int    `json:"week"`
	Month int    `json:"month"`
}

// BlockingUntil returns the last reset still preventing work.
func (q Quota) BlockingUntil() *time.Time {
	now := time.Now()
	var until *time.Time
	if q.UsedPercent >= 100 && q.ResetsAt != nil && q.ResetsAt.After(now) {
		until = q.ResetsAt
	}
	if q.WeeklyUsedPercent >= 100 && q.WeeklyResetsAt != nil && q.WeeklyResetsAt.After(now) && (until == nil || q.WeeklyResetsAt.After(*until)) {
		until = q.WeeklyResetsAt
	}
	return until
}

type Quota struct {
	LastResetAt       *time.Time `json:"lastResetAt,omitempty"`
	LastWeeklyResetAt *time.Time `json:"lastWeeklyResetAt,omitempty"`
	ObservedAt        *time.Time `json:"observedAt,omitempty"`
	Source            string     `json:"source,omitempty"`
	Activity          *Activity  `json:"activity,omitempty"`
	Provider          string     `json:"provider"`
	UsedPercent       float64    `json:"usedPercent"`
	ResetsAt          *time.Time `json:"resetsAt,omitempty"`
	WeeklyUsedPercent float64    `json:"weeklyUsedPercent"`
	WeeklyResetsAt    *time.Time `json:"weeklyResetsAt,omitempty"`
	Exhausted         bool       `json:"exhausted"`
	Detail            string     `json:"detail,omitempty"`
}

type Reminder struct {
	ID             string     `json:"id"`
	Provider       string     `json:"provider"`
	ResetsAt       time.Time  `json:"resetsAt"`
	NotifyAt       time.Time  `json:"notifyAt"`
	Status         string     `json:"status"`
	CreatedAt      time.Time  `json:"createdAt"`
	SentAt         *time.Time `json:"sentAt,omitempty"`
	PhoneScheduled bool       `json:"phoneScheduled"`
}

type Settings struct {
	DefaultProvider string `json:"defaultProvider"`
	DefaultCwd      string `json:"defaultCwd"`
	Unattended      bool   `json:"unattended"`
	DashboardPort   int    `json:"dashboardPort"`
	PhoneNotify     bool   `json:"phoneNotify"`
	NtfyTopic       string `json:"ntfyTopic"`
	NtfyServer      string `json:"ntfyServer"`
}

func DefaultSettings() Settings {
	return Settings{
		DefaultProvider: "mock",
		DefaultCwd:      "",
		Unattended:      false,
		DashboardPort:   7420,
		NtfyServer:      "https://ntfy.sh",
	}
}

func NormalizeSettings(s Settings) (Settings, error) {
	if s.DashboardPort == 0 {
		s.DashboardPort = 7420
	}
	if s.DefaultProvider == "" {
		s.DefaultProvider = "mock"
	}
	s.NtfyServer = strings.TrimRight(strings.TrimSpace(s.NtfyServer), "/")
	if s.NtfyServer == "" {
		s.NtfyServer = "https://ntfy.sh"
	}
	s.NtfyTopic = strings.TrimSpace(s.NtfyTopic)
	if s.NtfyTopic != "" && !ValidNtfyTopic(s.NtfyTopic) {
		return s, fmt.Errorf("ntfy topic can only use letters, numbers, dash, and underscore")
	}
	parsed, err := url.Parse(s.NtfyServer)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return s, fmt.Errorf("ntfy server must be an http or https URL")
	}
	return s, nil
}

func NewNtfyTopic() (string, error) {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return "relay-" + hex.EncodeToString(buf[:]), nil
}

func ValidNtfyTopic(topic string) bool {
	if topic == "" || len(topic) > 64 {
		return false
	}
	for _, r := range topic {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			continue
		}
		return false
	}
	return true
}

func (s Status) Terminal() bool {
	return s == StatusCompleted || s == StatusFailed || s == StatusCancelled
}

func CanTransition(from, to Status) bool {
	switch from {
	case StatusQueued:
		return to == StatusRunning || to == StatusCancelled || to == StatusImported
	case StatusRunning:
		return to == StatusPausedQuota || to == StatusCompleted || to == StatusFailed || to == StatusCancelled || to == StatusQueued || to == StatusImported
	case StatusPausedQuota:
		return to == StatusRunning || to == StatusQueued || to == StatusCancelled || to == StatusImported
	case StatusImported:
		return to == StatusQueued || to == StatusCancelled || to == StatusPausedQuota
	case StatusFailed:
		return to == StatusQueued || to == StatusCancelled || to == StatusImported || to == StatusPausedQuota
	case StatusCompleted, StatusCancelled:
		return false
	default:
		return false
	}
}

func Transition(j *Job, to Status) error {
	if j.Status == to {
		return nil
	}
	if !CanTransition(j.Status, to) {
		return fmt.Errorf("invalid transition %s -> %s", j.Status, to)
	}
	j.Status = to
	j.UpdatedAt = time.Now().UTC()
	return nil
}

func ValidProvider(name string) bool {
	switch name {
	case "mock", "codex", "claude", "cursor":
		return true
	default:
		return false
	}
}
