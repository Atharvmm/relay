package sessions

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Atharvmm/relay/internal/detect"
	"github.com/Atharvmm/relay/internal/job"
)

func LatestQuotas() []job.Quota {
	if q, ok := latestCodexQuota(); ok {
		return []job.Quota{q}
	}
	return []job.Quota{}
}

func latestCodexQuota() (job.Quota, bool) {
	home, err := os.UserHomeDir()
	if err != nil {
		return job.Quota{}, false
	}
	matches, _ := filepath.Glob(filepath.Join(home, ".codex", "sessions", "*", "*", "*", "*.jsonl"))
	if len(matches) == 0 {
		return job.Quota{}, false
	}
	modified := make(map[string]time.Time, len(matches))
	for _, path := range matches {
		if info, err := os.Stat(path); err == nil {
			modified[path] = info.ModTime()
		}
	}
	sort.Slice(matches, func(i, j int) bool { return modified[matches[i]].After(modified[matches[j]]) })
	limit := 24
	if len(matches) < limit {
		limit = len(matches)
	}
	return readQuotas(matches[:limit])
}

type quotaEvent struct {
	at      time.Time
	limits  map[string]any
	message string
	hit     bool
}

func quotaFromRollout(path string) (job.Quota, bool, time.Time) {
	q, ok := readQuotas([]string{path})
	if !ok {
		return q, false, time.Time{}
	}
	return q, true, *q.ObservedAt
}

func readQuotas(paths []string) (job.Quota, bool) {
	var events []quotaEvent
	for _, path := range paths {
		events = append(events, rolloutEvents(path)...)
	}
	sort.SliceStable(events, func(i, j int) bool {
		return events[i].at.Before(events[j].at)
	})
	var q job.Quota
	for _, event := range events {
		next, seen := quotaFromLimits(event.limits)
		if !seen && !event.hit {
			continue
		}
		if seen {
			q = mergeQuota(q, next)
		}
		if event.hit {
			q = exhaustQuota(q, event.message, event.at)
		}
		q.ObservedAt = &event.at
	}
	return q, q.ObservedAt != nil
}

func rolloutEvents(path string) []quotaEvent {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	info, _ := f.Stat()
	if info != nil && info.Size() > 256*1024 {
		_, _ = f.Seek(info.Size()-256*1024, 0)
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)
	var events []quotaEvent
	for sc.Scan() {
		// Most rollout lines contain tool output, sometimes hundreds of KiB.
		line := sc.Bytes()
		if !bytes.Contains(line, []byte(`"rate_limits"`)) && !bytes.Contains(line, []byte(`"error"`)) && !bytes.Contains(line, []byte(`"codex_error_info"`)) {
			continue
		}
		var row struct {
			Timestamp time.Time
			Payload   map[string]any
		}
		if json.Unmarshal(sc.Bytes(), &row) != nil || row.Timestamp.IsZero() {
			continue
		}
		limits, _ := row.Payload["rate_limits"].(map[string]any)
		if id, _ := limits["limit_id"].(string); id != "" && id != "codex" {
			continue
		}
		msg, hit := usageLimitMessage(row.Payload)
		if limits != nil || hit {
			events = append(events, quotaEvent{row.Timestamp, limits, msg, hit})
		}
	}
	return events
}

func usageLimitMessage(payload map[string]any) (string, bool) {
	if info, _ := payload["codex_error_info"].(string); strings.Contains(strings.ToLower(info), "usage_limit") {
		msg, _ := payload["message"].(string)
		return msg, true
	}
	errObj, _ := payload["error"].(map[string]any)
	if errObj == nil {
		return "", false
	}
	info, _ := errObj["codex_error_info"].(string)
	msg, _ := errObj["message"].(string)
	if strings.Contains(strings.ToLower(info), "usage_limit") || strings.Contains(strings.ToLower(msg), "usage limit") {
		return msg, true
	}
	return "", false
}

func exhaustQuota(q job.Quota, msg string, at time.Time) job.Quota {
	q.Provider = "codex"
	if q.BlockingUntil() != nil {
		return q
	}
	if q.ResetsAt == nil {
		// Clock-only messages can roll over to tomorrow when replayed.
		// A 5-hour window cannot extend beyond five hours from the event.
		if reset := detect.ParseResumeAt(msg); reset != nil && reset.After(time.Now()) && !reset.After(at.Add(5*time.Hour)) {
			q.ResetsAt = reset
		}
	}
	if q.ResetsAt != nil && q.ResetsAt.After(time.Now()) {
		q.UsedPercent = 100
		q.Exhausted = true
		q.Detail = "Codex usage resets at " + q.ResetsAt.Local().Format("3:04 PM")
	}
	return q
}

func quotaFromLimits(limits map[string]any) (job.Quota, bool) {
	q := job.Quota{Provider: "codex"}
	now := time.Now()
	for _, key := range []string{"primary", "secondary"} {
		window, _ := limits[key].(map[string]any)
		used, ok := window["used_percent"].(float64)
		if !ok || used < 0 {
			continue
		}
		reset := int64From(window["resets_at"])
		if reset > 1_000_000_000_000 {
			reset /= 1000
		}
		at := time.Unix(reset, 0).UTC()
		if reset <= 0 {
			continue
		}
		minutes := int64From(window["window_minutes"])
		switch {
		case minutes == 300 || minutes == 0 && key == "primary":
			if at.After(now) {
				q.UsedPercent, q.ResetsAt = used, &at
			} else {
				q.LastResetAt = &at
			}
		case minutes == 10080 || minutes == 0 && key == "secondary":
			if at.After(now) {
				q.WeeklyUsedPercent, q.WeeklyResetsAt = used, &at
			} else {
				q.LastWeeklyResetAt = &at
			}
		}
	}
	q.Exhausted = q.BlockingUntil() != nil
	return q, q.ResetsAt != nil || q.WeeklyResetsAt != nil || q.LastResetAt != nil || q.LastWeeklyResetAt != nil
}

func mergeQuota(prev, next job.Quota) job.Quota {
	if next.ResetsAt == nil && next.LastResetAt == nil {
		next.LastResetAt = prev.LastResetAt
		next.UsedPercent = prev.UsedPercent
		next.ResetsAt = prev.ResetsAt
		if next.Detail == "" {
			next.Detail = prev.Detail
		}
	}
	if next.WeeklyResetsAt == nil && next.LastWeeklyResetAt == nil {
		next.LastWeeklyResetAt = prev.LastWeeklyResetAt
		next.WeeklyUsedPercent = prev.WeeklyUsedPercent
		next.WeeklyResetsAt = prev.WeeklyResetsAt
	}
	next.Exhausted = next.BlockingUntil() != nil
	return next
}

func int64From(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int:
		return int64(n)
	case int64:
		return n
	case json.Number:
		i, _ := n.Int64()
		return i
	default:
		return 0
	}
}

func SessionBlocked(provider, sessionID string) (time.Time, bool) {
	if provider != "codex" || sessionID == "" {
		return time.Time{}, false
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return time.Time{}, false
	}
	matches, _ := filepath.Glob(filepath.Join(home, ".codex", "sessions", "*", "*", "*", "*"+sessionID+".jsonl"))
	if len(matches) == 0 {
		return time.Time{}, false
	}
	q, ok := readQuotas(matches)
	if !ok {
		return time.Time{}, false
	}
	if reset := q.BlockingUntil(); reset != nil {
		return *reset, true
	}
	return time.Time{}, false
}
