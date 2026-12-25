package scheduler

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/Atharvmm/relay/internal/config"
	"github.com/Atharvmm/relay/internal/job"
	"github.com/Atharvmm/relay/internal/notify"
	"github.com/Atharvmm/relay/internal/provider"
	"github.com/Atharvmm/relay/internal/registry"
	"github.com/Atharvmm/relay/internal/sessions"
	"github.com/Atharvmm/relay/internal/store"
)

type Scheduler struct {
	store     *store.Store
	registry  *registry.Registry
	mu        sync.Mutex
	running   map[string]provider.Session
	busyProv  map[string]string
	cancel    context.CancelFunc
	stopped   chan struct{}
}

func New(st *store.Store, reg *registry.Registry) *Scheduler {
	return &Scheduler{
		store:    st,
		registry: reg,
		running:  map[string]provider.Session{},
		busyProv: map[string]string{},
		stopped:  make(chan struct{}),
	}
}

func (s *Scheduler) Start(ctx context.Context) {
	ctx, s.cancel = context.WithCancel(ctx)
	go s.loop(ctx)
}

func (s *Scheduler) Stop() {
	if s.cancel != nil {
		s.cancel()
	}
	s.mu.Lock()
	for _, sess := range s.running {
		sess.Cancel()
	}
	s.mu.Unlock()
	select {
	case <-s.stopped:
	case <-time.After(2 * time.Second):
	}
}

func (s *Scheduler) CancelJob(id string) error {
	j, err := s.store.GetJob(id)
	if err != nil {
		return err
	}
	if j.Status.Terminal() {
		return fmt.Errorf("job is already %s", j.Status)
	}
	s.mu.Lock()
	if sess, ok := s.running[id]; ok {
		sess.Cancel()
	}
	s.mu.Unlock()
	if err := job.Transition(j, job.StatusCancelled); err != nil {
		j.Status = job.StatusCancelled
	}
	j.PauseReason = ""
	j.ResumeAt = nil
	if err := s.store.UpdateJob(j); err != nil {
		return err
	}
	_ = s.store.AddEvent(j.ID, "job.cancelled", "Job cancelled")
	_ = s.store.AppendLog(j.ID, "system", "Job cancelled.")
	return nil
}

func (s *Scheduler) ResumeJob(id string) error {
	j, err := s.store.GetJob(id)
	if err != nil {
		return err
	}
	if j.WatchOnly {
		return fmt.Errorf("this %s chat is open in the editor and cannot be resumed from the CLI", j.Provider)
	}
	if sessions.Activity(j.Provider, j.SessionID, false) == "active" {
		return fmt.Errorf("this chat is already open in %s. Close it there before Relay continues it", j.Provider)
	}
	if j.Status != job.StatusPausedQuota && j.Status != job.StatusFailed && j.Status != job.StatusImported {
		return fmt.Errorf("job cannot be resumed from %s", j.Status)
	}
	if j.Status == job.StatusFailed {
		j.Status = job.StatusQueued
	} else {
		if err := job.Transition(j, job.StatusQueued); err != nil {
			return err
		}
	}
	j.ResumeAt = nil
	j.PauseReason = ""
	if err := s.store.UpdateJob(j); err != nil {
		return err
	}
	_ = s.store.AddEvent(j.ID, "job.resumed", "Manual resume requested")
	return nil
}

func (s *Scheduler) loop(ctx context.Context) {
	defer close(s.stopped)
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.tick(ctx)
		}
	}
}

func (s *Scheduler) tick(ctx context.Context) {
	jobs, err := s.store.ListJobs()
	if err != nil {
		return
	}
	now := time.Now().UTC()
	for i := range jobs {
		j := jobs[i]
		if j.Status == job.StatusPausedQuota {
			if sessions.AutoResumeDue(j, now) {
				_ = job.Transition(&j, job.StatusQueued)
				j.PauseReason = ""
				_ = s.store.UpdateJob(&j)
				_ = s.store.AddEvent(j.ID, "job.unpaused", "Usage window reset; job queued to resume")
				_ = s.store.AppendLog(j.ID, "system", "Usage limit window reset. Resuming the same session.")
			}
			continue
		}
		if j.Status != job.StatusQueued {
			continue
		}
		s.mu.Lock()
		_, providerBusy := s.busyProv[j.Provider]
		_, already := s.running[j.ID]
		s.mu.Unlock()
		if providerBusy || already {
			continue
		}
		go s.runJob(ctx, j.ID)
		// mark busy immediately to avoid double start
		s.mu.Lock()
		s.busyProv[j.Provider] = j.ID
		s.mu.Unlock()
	}
}

func (s *Scheduler) runJob(ctx context.Context, id string) {
	j, err := s.store.GetJob(id)
	if err != nil {
		s.release(id, "")
		return
	}
	if j.Status != job.StatusQueued {
		s.release(id, j.Provider)
		return
	}
	if sessions.Activity(j.Provider, j.SessionID, false) == "active" {
		_ = job.Transition(j, job.StatusImported)
		j.LastError = sessions.Activity(j.Provider, j.SessionID, false)
		j.LastError = "This chat is already open in " + j.Provider + "."
		_ = s.store.UpdateJob(j)
		_ = s.store.AppendLog(j.ID, "system", j.LastError)
		s.release(id, j.Provider)
		return
	}
	prov, err := s.registry.Get(j.Provider)
	if err != nil {
		s.fail(j, err.Error())
		s.release(id, j.Provider)
		return
	}
	if err := job.Transition(j, job.StatusRunning); err != nil {
		s.release(id, j.Provider)
		return
	}
	_ = s.store.UpdateJob(j)
	_ = s.store.AddEvent(j.ID, "job.running", "Job started")

	prompt := j.Prompt
	resume := j.SessionID != ""
	if resume {
		prompt = config.ContinuePrompt + j.Prompt
		_ = s.store.AppendLog(j.ID, "system", "Resuming provider session "+j.SessionID)
	}

	sess, err := prov.Start(ctx, provider.Request{
		JobID:      j.ID,
		Cwd:        j.Cwd,
		Prompt:     prompt,
		SessionID:  j.SessionID,
		Unattended: j.Unattended,
		Resume:     resume,
	}, func(stream, line string) {
		_ = s.store.AppendLog(j.ID, stream, line)
		_ = s.store.AddEvent(j.ID, "job.log", line)
	})
	if err != nil {
		s.fail(j, err.Error())
		s.release(id, j.Provider)
		return
	}
	s.mu.Lock()
	s.running[id] = sess
	s.mu.Unlock()

	if sid := sess.ID(); sid != "" {
		j.SessionID = sid
		_ = s.store.UpdateJob(j)
	}

	result := sess.Wait()
	if sid := sess.ID(); sid != "" {
		result.SessionID = sid
	}

	fresh, err := s.store.GetJob(id)
	if err != nil {
		s.release(id, j.Provider)
		return
	}
	if fresh.Status == job.StatusCancelled {
		s.release(id, j.Provider)
		return
	}
	if result.SessionID != "" {
		fresh.SessionID = result.SessionID
	}

	switch result.Outcome {
	case provider.OutcomeCompleted:
		_ = job.Transition(fresh, job.StatusCompleted)
		fresh.LastError = ""
		fresh.ResumeAt = nil
		fresh.PauseReason = ""
		_ = s.store.UpdateJob(fresh)
		_ = s.store.AddEvent(fresh.ID, "job.completed", "Job completed")
		_ = s.store.AppendLog(fresh.ID, "system", "Job completed.")
	case provider.OutcomeQuota:
		_ = job.Transition(fresh, job.StatusPausedQuota)
		fresh.LastError = result.Error
		fresh.PauseReason = "Usage limit reached"
		resumeAt := result.ResumeAt
		if resumeAt == nil {
			t := time.Now().UTC().Add(backoff(fresh))
			resumeAt = &t
			fresh.PauseReason = "Usage limit reached; probing after backoff"
		} else {
			_, _ = notify.Schedule(s.store, fresh.Provider, *resumeAt)
			if fresh.Provider != "mock" {
				t := resumeAt.Add(time.Duration(config.ResumeBuffer) * time.Second)
				resumeAt = &t
			}
		}
		fresh.ResumeAt = resumeAt
		_ = s.store.UpdateJob(fresh)
		_ = s.store.AddEvent(fresh.ID, "job.paused", "Paused until usage resets")
		_ = s.store.AppendLog(fresh.ID, "system", fmt.Sprintf("Paused for usage limit. Resume at %s.", resumeAt.Format(time.RFC3339)))
	case provider.OutcomeCancelled:
		_ = job.Transition(fresh, job.StatusCancelled)
		_ = s.store.UpdateJob(fresh)
	case provider.OutcomeAuth:
		s.fail(fresh, "Authentication required: "+result.Error)
	case provider.OutcomeBusy:
		_ = job.Transition(fresh, job.StatusImported)
		fresh.LastError = result.Error
		fresh.PauseReason = ""
		fresh.ResumeAt = nil
		_ = s.store.UpdateJob(fresh)
		_ = s.store.AddEvent(fresh.ID, "job.busy", result.Error)
		_ = s.store.AppendLog(fresh.ID, "system", result.Error)
	default:
		msg := result.Error
		if msg == "" {
			msg = fmt.Sprintf("provider exited with code %d", result.ExitCode)
		}
		s.fail(fresh, msg)
	}
	s.release(id, j.Provider)
}

func (s *Scheduler) fail(j *job.Job, msg string) {
	_ = job.Transition(j, job.StatusFailed)
	j.LastError = msg
	j.ResumeAt = nil
	_ = s.store.UpdateJob(j)
	_ = s.store.AddEvent(j.ID, "job.failed", msg)
	_ = s.store.AppendLog(j.ID, "system", "Job failed: "+msg)
}

func (s *Scheduler) release(id, providerName string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.running, id)
	if providerName != "" && s.busyProv[providerName] == id {
		delete(s.busyProv, providerName)
	}
}

func backoff(j *job.Job) time.Duration {
	// capped probe interval when reset time is unknown
	return 2 * time.Minute
}
