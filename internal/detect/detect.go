package detect

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Kind string

const (
	KindOK      Kind = "ok"
	KindQuota   Kind = "quota"
	KindAuth    Kind = "auth"
	KindBusy    Kind = "busy"
	KindFailure Kind = "failure"
)

type Result struct {
	Kind     Kind
	ResumeAt *time.Time
	Message  string
}

var (
	quotaHints = []string{
		"usage limit",
		"hit your usage limit",
		"hit your session limit",
		"hit your weekly limit",
		"hit your opus limit",
		"hit your sonnet limit",
		"quota exceeded",
		"usage_limit",
		"usagelimitexceeded",
		"rate limit exceeded",
		"usage limit exceeded",
		"you've hit your",
		"you have hit your",
	}
	authHints = []string{
		"not logged in",
		"unauthorized",
		"authentication",
		"please log in",
		"please login",
		"invalid api key",
		"sign in",
	}
	busyHints = []string{
		"already has an active writer",
		"thread-store conflict",
		"thread/resume failed",
	}
	noiseHints = []string{
		"reading additional input from stdin",
		"close stdin to start the turn",
		"configured to ask a human for approval",
		"immediately rejects approval requests",
	}
	unixReset = regexp.MustCompile(`(?i)(?:resets_at|resetsAt|reset(?:s)?(?: at)?)["\s:=]+(\d{10,13})`)
	clockReset = regexp.MustCompile(`(?i)resets?\s+(\d{1,2}:\d{2}\s*(?:am|pm)?)`)
	tryAgain = regexp.MustCompile(`(?i)try again at\s+([^\n.]+)`)
)

func Classify(exitCode int, output string) Result {
	text := strings.ToLower(output)
	if containsAny(text, quotaHints) {
		return Result{Kind: KindQuota, ResumeAt: ParseResumeAt(output), Message: matchingLine(output, quotaHints)}
	}
	if containsAny(text, authHints) {
		return Result{Kind: KindAuth, Message: matchingLine(output, authHints)}
	}
	if containsAny(text, busyHints) {
		return Result{Kind: KindBusy, Message: matchingLine(output, busyHints)}
	}
	if exitCode == 0 {
		return Result{Kind: KindOK}
	}
	return Result{Kind: KindFailure, Message: lastMeaningfulLine(output)}
}

func ParseResumeAt(output string) *time.Time {
	if m := unixReset.FindStringSubmatch(output); len(m) == 2 {
		n, err := strconv.ParseInt(m[1], 10, 64)
		if err == nil {
			if n > 1_000_000_000_000 {
				n = n / 1000
			}
			t := time.Unix(n, 0).UTC()
			return &t
		}
	}
	now := time.Now()
	if m := clockReset.FindStringSubmatch(output); len(m) == 2 {
		if t, ok := parseClock(now, m[1]); ok {
			return &t
		}
	}
	if m := tryAgain.FindStringSubmatch(output); len(m) == 2 {
		if t, ok := parseClock(now, strings.TrimSpace(m[1])); ok {
			return &t
		}
		if parsed, err := time.Parse(time.RFC1123, strings.TrimSpace(m[1])); err == nil {
			return &parsed
		}
	}
	return nil
}

func parseClock(now time.Time, raw string) (time.Time, bool) {
	raw = strings.ToUpper(strings.TrimSpace(raw))
	layouts := []string{"3:04PM", "3:04 PM", "15:04"}
	for _, layout := range layouts {
		if parsed, err := time.ParseInLocation(layout, raw, now.Location()); err == nil {
			t := time.Date(now.Year(), now.Month(), now.Day(), parsed.Hour(), parsed.Minute(), 0, 0, now.Location())
			if !t.After(now) {
				t = t.Add(24 * time.Hour)
			}
			utc := t.UTC()
			return utc, true
		}
	}
	return time.Time{}, false
}

func containsAny(text string, hints []string) bool {
	for _, h := range hints {
		if strings.Contains(text, h) {
			return true
		}
	}
	return false
}

func matchingLine(output string, hints []string) string {
	for _, line := range strings.Split(output, "\n") {
		if containsAny(strings.ToLower(line), hints) {
			return firstLine(line)
		}
	}
	return firstLine(output)
}

func lastMeaningfulLine(output string) string {
	lines := strings.Split(output, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" || isNoise(line) {
			continue
		}
		return firstLine(line)
	}
	return firstLine(output)
}

func isNoise(line string) bool {
	return containsAny(strings.ToLower(line), noiseHints)
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	if len(s) > 240 {
		return s[:240]
	}
	return s
}
