package sessions

import (
	"strings"
	"time"

	"github.com/Atharvmm/relay/internal/job"
	"github.com/Atharvmm/relay/internal/notify"
	"github.com/Atharvmm/relay/internal/store"
)

func Sync(st *store.Store) (int, error) {
	existing := ListExisting()
	n, err := importSessions(st, existing)
	if err != nil {
		return n, err
	}
	jobs, err := st.ListJobs()
	if err != nil {
		return n, err
	}
	quotas := LatestQuotas()
	var codexUntil *time.Time
	for _, q := range quotas {
		if q.Provider == "codex" {
			codexUntil = q.BlockingUntil()
		}
	}
	known := map[string]Session{}
	for _, sess := range existing {
		known[sess.Provider+"|"+sess.ID] = sess
	}
	for i := range jobs {
		j := jobs[i]
		sess, ok := known[j.Provider+"|"+j.SessionID]
		if !ok || sess.Cwd == "" || sess.Cwd == "." || sess.Cwd == j.Cwd {
			continue
		}
		if j.Status == job.StatusImported || j.Status == job.StatusPausedQuota || j.Status == job.StatusFailed {
			j.Cwd = sess.Cwd
			_ = st.UpdateJob(&j)
		}
	}
	jobs, err = st.ListJobs()
	if err != nil {
		return n, err
	}
	for i := range jobs {
		j := jobs[i]
		if j.Status == job.StatusFailed && recoverableFailure(j.LastError) {
			target := job.StatusImported
			if reset, blocked := SessionBlocked(j.Provider, j.SessionID); blocked {
				target = job.StatusPausedQuota
				j.ResumeAt = &reset
				j.PauseReason = "Usage limit reached"
			}
			j.LastError = busyMessage(j.Provider)
			_ = job.Transition(&j, target)
			_ = st.UpdateJob(&j)
			_ = st.AppendLog(j.ID, "system", j.LastError)
			continue
		}
		if j.Status == job.StatusImported || j.Status == job.StatusPausedQuota {
			reset, blocked := SessionBlocked(j.Provider, j.SessionID)
			// A weekly block can be reported by another chat. Only extend an
			// existing pause, never activate an unrelated imported session.
			if j.Provider == "codex" && (blocked || j.Status == job.StatusPausedQuota) && codexUntil != nil && codexUntil.After(reset) {
				reset, blocked = *codexUntil, true
			}
			switch {
			case blocked && j.Status == job.StatusImported:
				_ = job.Transition(&j, job.StatusPausedQuota)
				j.ResumeAt = &reset
				j.PauseReason = "Usage limit reached"
				j.LastError = ""
			case blocked && (j.ResumeAt == nil || reset.After(*j.ResumeAt)):
				j.ResumeAt = &reset
			case !blocked && j.Provider == "codex" && !j.AutoResume && j.Status == job.StatusPausedQuota && j.ResumeAt != nil && !j.ResumeAt.After(time.Now()):
				// A passive import has no scheduler action to clear its expired pause.
				_ = job.Transition(&j, job.StatusImported)
				j.ResumeAt = nil
				j.PauseReason = ""
				j.LastError = ""
			default:
				continue
			}
			if err := st.UpdateJob(&j); err != nil {
				return n, err
			}
		}
	}
	scheduleReminders(st, quotas)
	_ = notify.Tick(st)
	return n, nil
}

func scheduleReminders(st *store.Store, quotas []job.Quota) {
	for _, quota := range quotas {
		if until := quota.BlockingUntil(); until != nil {
			_, _ = notify.Schedule(st, quota.Provider, *until)
		}
	}
	jobs, err := st.ListJobs()
	if err != nil {
		return
	}
	for _, j := range jobs {
		if j.Status == job.StatusPausedQuota && j.ResumeAt != nil && j.Provider != "mock" {
			_, _ = notify.Schedule(st, j.Provider, *j.ResumeAt)
		}
	}
}

func recoverableFailure(msg string) bool {
	text := strings.ToLower(msg)
	return strings.Contains(text, "stdin") || strings.Contains(text, "active writer") || strings.Contains(text, "thread-store")
}

func busyMessage(provider string) string {
	name := provider
	if name == "" {
		name = "the provider"
	}
	return "This chat is already open in " + name + ". Relay will not start a second writer. Close it there, or turn on auto-resume and Relay will continue after the usage limit resets and the chat is free."
}

func Enrich(j *job.Job) {
	running := j.Status == job.StatusRunning || j.Status == job.StatusQueued
	j.Activity = Activity(j.Provider, j.SessionID, running)
	if j.Activity == "active" && j.Status != job.StatusRunning {
		j.LastError = busyMessage(j.Provider)
	}
}

func AutoResumeDue(j job.Job, now time.Time) bool {
	if !j.AutoResume || j.Status != job.StatusPausedQuota || j.ResumeAt == nil || j.ResumeAt.After(now) {
		return false
	}
	// The scheduler can reach a deadline before the next daemon sync.
	if j.Provider == "codex" {
		if q, ok := latestCodexQuota(); ok && q.BlockingUntil() != nil {
			return false
		}
	}
	if Activity(j.Provider, j.SessionID, false) == "active" {
		return false
	}
	return true
}
