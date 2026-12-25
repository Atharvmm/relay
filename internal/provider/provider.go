package provider

import (
	"context"
	"time"
)

type Outcome string

const (
	OutcomeCompleted Outcome = "completed"
	OutcomeQuota     Outcome = "quota"
	OutcomeFailed    Outcome = "failed"
	OutcomeCancelled Outcome = "cancelled"
	OutcomeAuth      Outcome = "auth"
	OutcomeBusy      Outcome = "busy"
)

type Request struct {
	JobID      string
	Cwd        string
	Prompt     string
	SessionID  string
	Unattended bool
	Resume     bool
}

type Result struct {
	SessionID string
	Outcome   Outcome
	ResumeAt  *time.Time
	Error     string
	ExitCode  int
}

type LogFunc func(stream, line string)

type Session interface {
	ID() string
	Wait() Result
	Cancel()
}

type DoctorCheck struct {
	Provider  string `json:"provider"`
	Installed bool   `json:"installed"`
	SignedIn  bool   `json:"signedIn"`
	Binary    string `json:"binary,omitempty"`
	Detail    string `json:"detail"`
	Ready     bool   `json:"ready"`
}

type Provider interface {
	Name() string
	Doctor(ctx context.Context) DoctorCheck
	Start(ctx context.Context, req Request, log LogFunc) (Session, error)
}
