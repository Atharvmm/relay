package mock

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/Atharvmm/relay/internal/provider"
	"github.com/google/uuid"
)

var quotaSpec = regexp.MustCompile(`\[quota(?::(\d+)s)?\]`)

type Provider struct{}

func New() *Provider { return &Provider{} }

func (p *Provider) Name() string { return "mock" }

func (p *Provider) Doctor(ctx context.Context) provider.DoctorCheck {
	return provider.DoctorCheck{
		Provider:  "mock",
		Installed: true,
		SignedIn:  true,
		Ready:     true,
		Detail:    "Built-in demo provider. No quota is consumed.",
	}
}

func (p *Provider) Start(ctx context.Context, req provider.Request, log provider.LogFunc) (provider.Session, error) {
	ctx, cancel := context.WithCancel(ctx)
	s := &session{
		id:     req.SessionID,
		cancel: cancel,
		done:   make(chan provider.Result, 1),
	}
	if s.id == "" {
		s.id = "mock-" + uuid.NewString()
	}
	go s.run(ctx, req, log)
	return s, nil
}

type session struct {
	id     string
	cancel context.CancelFunc
	done   chan provider.Result
	once   sync.Once
}

func (s *session) ID() string { return s.id }

func (s *session) Wait() provider.Result { return <-s.done }

func (s *session) Cancel() {
	s.once.Do(s.cancel)
}

func (s *session) run(ctx context.Context, req provider.Request, log provider.LogFunc) {
	write := func(line string) {
		if log != nil {
			log("stdout", line)
		}
	}
	if req.Resume {
		write("Mock provider resumed session " + s.id)
	} else {
		write("Mock provider started session " + s.id)
	}
	write("Working directory: " + req.Cwd)
	write("Task: " + req.Prompt)

	if contains(req.Prompt, "[fail]") && !req.Resume {
		sleep(ctx, 400*time.Millisecond)
		s.done <- provider.Result{SessionID: s.id, Outcome: provider.OutcomeFailed, Error: "mock failure requested", ExitCode: 1}
		return
	}

	quotaWait, wantsQuota := parseQuota(req.Prompt)
	if wantsQuota && !req.Resume {
		write("Simulating implementation progress...")
		if !sleep(ctx, 700*time.Millisecond) {
			s.done <- provider.Result{SessionID: s.id, Outcome: provider.OutcomeCancelled, Error: "cancelled"}
			return
		}
		resumeAt := time.Now().UTC().Add(quotaWait)
		write(fmt.Sprintf("You've hit your usage limit. resetsAt: %d", resumeAt.Unix()))
		s.done <- provider.Result{
			SessionID: s.id,
			Outcome:   provider.OutcomeQuota,
			ResumeAt:  &resumeAt,
			Error:     "You've hit your usage limit",
			ExitCode:  1,
		}
		return
	}

	write("Inspecting workspace and continuing remaining work...")
	if !sleep(ctx, 800*time.Millisecond) {
		s.done <- provider.Result{SessionID: s.id, Outcome: provider.OutcomeCancelled, Error: "cancelled"}
		return
	}
	write("Mock task completed.")
	s.done <- provider.Result{SessionID: s.id, Outcome: provider.OutcomeCompleted}
}

func parseQuota(prompt string) (time.Duration, bool) {
	m := quotaSpec.FindStringSubmatch(prompt)
	if m == nil {
		return 0, false
	}
	sec := 8
	if m[1] != "" {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
			sec = n
		}
	}
	return time.Duration(sec) * time.Second, true
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func contains(s, sub string) bool {
	return regexp.MustCompile(regexp.QuoteMeta(sub)).MatchString(s)
}
