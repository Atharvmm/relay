package notify

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/Atharvmm/relay/internal/job"
	"github.com/Atharvmm/relay/internal/store"
)

const (
	Lead         = 5 * time.Minute
	ntfyMinDelay = 10 * time.Second
	ntfyMaxDelay = 3 * 24 * time.Hour
)

var (
	Now       = func() time.Time { return time.Now().UTC() }
	Deliver   = deliver
	Install   = installAgent
	SkipAgent = skipAgentByDefault()
	HTTP      = &http.Client{Timeout: 10 * time.Second}
)

func skipAgentByDefault() bool {
	if os.Getenv("RELAY_NOTIFY_AGENT") == "0" {
		return true
	}
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	return strings.HasSuffix(exe, ".test")
}

func Schedule(st *store.Store, provider string, resetsAt time.Time) (*job.Reminder, error) {
	if provider == "" || provider == "mock" || resetsAt.IsZero() {
		return nil, nil
	}
	now := Now()
	if !resetsAt.After(now) {
		return nil, nil
	}
	notifyAt := resetsAt.Add(-Lead)
	if notifyAt.Before(now) {
		notifyAt = now
	}
	reminder, err := st.UpsertReminder(provider, resetsAt.UTC(), notifyAt.UTC())
	if err != nil {
		return nil, err
	}
	if !SkipAgent {
		_ = Install()
	}
	_ = SyncPhone(st)
	if !reminder.NotifyAt.After(now) && reminder.Status == "scheduled" {
		_ = Tick(st)
		return st.GetReminder(reminder.ID)
	}
	return st.GetReminder(reminder.ID)
}

func Tick(st *store.Store) error {
	_ = SyncPhone(st)
	due, err := st.DueReminders(Now())
	if err != nil {
		return err
	}
	for _, reminder := range due {
		if err := Deliver(st, reminder); err != nil {
			return err
		}
		if err := st.MarkReminderSent(reminder.ID, Now()); err != nil {
			return err
		}
	}
	return nil
}

func SyncPhone(st *store.Store) error {
	settings, err := st.GetSettings()
	if err != nil {
		return err
	}
	reminders, err := st.ListReminders()
	if err != nil {
		return err
	}
	var firstErr error
	for _, reminder := range reminders {
		if reminder.Status != "scheduled" {
			continue
		}
		if !settings.PhoneNotify {
			if reminder.PhoneScheduled {
				if err := cancelPhone(settings, reminder); err != nil && firstErr == nil {
					firstErr = err
				}
				_ = st.MarkPhoneScheduled(reminder.ID, false)
			}
			continue
		}
		if reminder.PhoneScheduled {
			continue
		}
		if err := schedulePhone(st, settings, reminder); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func Message(r job.Reminder) (title, body string) {
	name := providerName(r.Provider)
	reset := r.ResetsAt.Local().Format("3:04 PM")
	title = name + " usage resets soon"
	if r.ResetsAt.Sub(Now()) <= time.Minute {
		body = name + " usage is about to reset. You can continue your sessions."
		return title, body
	}
	body = fmt.Sprintf("%s usage resets at %s, in about 5 minutes.", name, reset)
	return title, body
}

func SendTest(st *store.Store) error {
	return deliverMessage(st, "Relay", "Phone notifications are working.", false)
}

func providerName(provider string) string {
	switch provider {
	case "codex":
		return "Codex"
	case "claude":
		return "Claude"
	case "cursor":
		return "Grok Build"
	default:
		return provider
	}
}

func deliver(st *store.Store, r job.Reminder) error {
	title, body := Message(r)
	return deliverMessage(st, title, body, r.PhoneScheduled)
}

func deliverMessage(st *store.Store, title, body string, skipPhone bool) error {
	osErr := deliverOS(title, body)
	var phoneErr error
	if !skipPhone {
		phoneErr = deliverPhone(st, title, body, time.Time{}, "")
	}
	if phoneErr != nil {
		fmt.Fprintf(os.Stderr, "phone notification: %v\n", phoneErr)
	}
	if osErr != nil && phoneErr != nil {
		return osErr
	}
	if osErr != nil && phoneErr == nil {
		settings, err := st.GetSettings()
		if err != nil || !settings.PhoneNotify || skipPhone {
			return osErr
		}
	}
	return nil
}

func deliverOS(title, body string) error {
	switch runtime.GOOS {
	case "darwin":
		script := fmt.Sprintf(`display notification %q with title %q sound name "Glass"`, body, title)
		return exec.Command("osascript", "-e", script).Run()
	case "linux":
		if _, err := exec.LookPath("notify-send"); err == nil {
			return exec.Command("notify-send", title, body).Run()
		}
	}
	fmt.Fprintf(os.Stderr, "%s: %s\n", title, body)
	return nil
}

func schedulePhone(st *store.Store, settings job.Settings, reminder job.Reminder) error {
	title, body := Message(reminder)
	delay := reminder.NotifyAt.Sub(Now())
	if delay > ntfyMaxDelay {
		return nil
	}
	deliverAt := reminder.NotifyAt
	if delay < ntfyMinDelay {
		deliverAt = time.Time{}
	}
	if err := deliverPhone(st, title, body, deliverAt, reminder.ID); err != nil {
		return err
	}
	return st.MarkPhoneScheduled(reminder.ID, true)
}

func deliverPhone(st *store.Store, title, body string, deliverAt time.Time, sequenceID string) error {
	settings, err := st.GetSettings()
	if err != nil {
		return err
	}
	if !settings.PhoneNotify {
		return nil
	}
	if settings.NtfyTopic == "" {
		return fmt.Errorf("phone notifications are on, but no ntfy topic is set")
	}
	endpoint := strings.TrimRight(settings.NtfyServer, "/") + "/" + url.PathEscape(settings.NtfyTopic)
	req, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Title", title)
	req.Header.Set("Priority", "high")
	req.Header.Set("Tags", "hourglass_flowing_sand")
	if sequenceID != "" {
		req.Header.Set("X-Sequence-ID", sequenceID)
	}
	if !deliverAt.IsZero() {
		req.Header.Set("Delay", strconv.FormatInt(deliverAt.UTC().Unix(), 10))
	}
	res, err := HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("ntfy returned %s", res.Status)
	}
	return nil
}

func cancelPhone(settings job.Settings, reminder job.Reminder) error {
	if settings.NtfyTopic == "" || reminder.ID == "" {
		return nil
	}
	endpoint := strings.TrimRight(settings.NtfyServer, "/") + "/" + url.PathEscape(settings.NtfyTopic) + "/" + url.PathEscape(reminder.ID)
	req, err := http.NewRequest(http.MethodDelete, endpoint, nil)
	if err != nil {
		return err
	}
	res, err := HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	if res.StatusCode == http.StatusNotFound {
		return nil
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("ntfy cancel returned %s", res.Status)
	}
	return nil
}
