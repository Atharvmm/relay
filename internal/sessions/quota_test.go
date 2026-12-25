package sessions

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestQuotaFromRolloutDetectsUsageLimitWithoutPrimary(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rollout.jsonl")
	reset := time.Now().UTC().Add(2 * time.Hour).Unix()
	body := "" +
		`{"timestamp":"2026-12-22T07:43:00.736Z","payload":{"rate_limits":{"primary":{"used_percent":97,"resets_at":` + strconv.FormatInt(reset, 10) + `},"secondary":{"used_percent":32,"resets_at":` + strconv.FormatInt(reset+86400, 10) + `}}}}` + "\n" +
		`{"timestamp":"2026-12-22T07:44:02.414Z","payload":{"type":"task_complete","error":{"message":"You’ve hit your usage limit. Try again at 5:39 PM.","codex_error_info":"usage_limit_exceeded"},"rate_limits":{"primary":null}}}` + "\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	q, ok, at := quotaFromRollout(path)
	if !ok {
		t.Fatal("expected quota")
	}
	if !q.Exhausted {
		t.Fatalf("expected exhausted quota, got %+v", q)
	}
	if q.UsedPercent != 100 {
		t.Fatalf("used=%v", q.UsedPercent)
	}
	if q.ResetsAt == nil || q.ResetsAt.Unix() != reset {
		t.Fatalf("reset=%v want %d", q.ResetsAt, reset)
	}
	if q.WeeklyUsedPercent != 32 {
		t.Fatalf("weekly=%v", q.WeeklyUsedPercent)
	}
	if q.WeeklyResetsAt == nil || q.WeeklyResetsAt.Unix() != reset+86400 {
		t.Fatalf("weeklyReset=%v", q.WeeklyResetsAt)
	}
	if at.UTC().Format(time.RFC3339) != "2026-12-22T07:44:02Z" {
		t.Fatalf("at=%s", at.UTC().Format(time.RFC3339))
	}
}

func TestQuotaFromLimitsIncludesWeeklyWindow(t *testing.T) {
	reset := time.Now().UTC().Add(2 * time.Hour).Unix()
	weeklyReset := reset + 86400
	q, ok := quotaFromLimits(map[string]any{
		"primary": map[string]any{
			"used_percent": 41.0,
			"resets_at":    float64(reset),
		},
		"secondary": map[string]any{
			"used_percent": 18.0,
			"resets_at":    float64(weeklyReset),
		},
	})
	if !ok {
		t.Fatal("expected quota")
	}
	if q.Provider != "codex" {
		t.Fatalf("provider=%s", q.Provider)
	}
	if q.UsedPercent != 41 {
		t.Fatalf("used=%v", q.UsedPercent)
	}
	if q.ResetsAt == nil || q.ResetsAt.Unix() != reset {
		t.Fatalf("reset=%v want %d", q.ResetsAt, reset)
	}
	if q.WeeklyUsedPercent != 18 {
		t.Fatalf("weekly=%v", q.WeeklyUsedPercent)
	}
	if q.WeeklyResetsAt == nil || q.WeeklyResetsAt.Unix() != weeklyReset {
		t.Fatalf("weeklyReset=%v want %d", q.WeeklyResetsAt, weeklyReset)
	}
	if q.Exhausted {
		t.Fatalf("expected non-exhausted quota, got %+v", q)
	}
}

func TestQuotaFromLimitsKeepsWeeklyWhenPrimaryMissing(t *testing.T) {
	weeklyReset := time.Now().UTC().Add(24 * time.Hour).Unix()
	q, ok := quotaFromLimits(map[string]any{
		"primary": nil,
		"secondary": map[string]any{
			"used_percent": 33.0,
			"resets_at":    float64(weeklyReset),
		},
	})
	if !ok {
		t.Fatal("expected weekly quota")
	}
	if q.WeeklyUsedPercent != 33 {
		t.Fatalf("weekly=%v", q.WeeklyUsedPercent)
	}
	if q.WeeklyResetsAt == nil || q.WeeklyResetsAt.Unix() != weeklyReset {
		t.Fatalf("weeklyReset=%v want %d", q.WeeklyResetsAt, weeklyReset)
	}
}

func TestLatestQuotasCombinesWindowsByEventTime(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".codex", "sessions", "2026", "12", "25")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	write := func(name string, at time.Time, limits string) {
		t.Helper()
		row := `{"timestamp":"` + at.Format(time.RFC3339Nano) + `","payload":{"rate_limits":` + limits + `}}` + "\n"
		if err := os.WriteFile(filepath.Join(dir, name+".jsonl"), []byte(row), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	short := strconv.FormatInt(now.Add(time.Hour).Unix(), 10)
	weekly := strconv.FormatInt(now.Add(24*time.Hour).Unix(), 10)
	write("one", now.Add(-time.Minute), `{"primary":{"used_percent":42,"resets_at":`+short+`}}`)
	write("two", now, `{"primary":null,"secondary":{"used_percent":100,"resets_at":`+weekly+`}}`)
	write("three", now.Add(time.Second), `{"limit_id":"premium","primary":{"used_percent":100,"resets_at":`+short+`}}`)
	quotas := LatestQuotas()
	if len(quotas) != 1 || quotas[0].UsedPercent != 42 || quotas[0].WeeklyUsedPercent != 100 || !quotas[0].Exhausted || quotas[0].ObservedAt == nil || !quotas[0].ObservedAt.Equal(now) {
		t.Fatalf("unexpected quotas %+v", quotas)
	}
	if reset, ok := SessionBlocked("codex", "two"); !ok || reset.Unix() != now.Add(24*time.Hour).Unix() {
		t.Fatalf("weekly block %v %v", reset, ok)
	}
}

func TestQuotaUsesWindowDurationAndLatestReset(t *testing.T) {
	now := time.Now()
	weekly := now.Add(24 * time.Hour)
	q, ok := quotaFromLimits(map[string]any{
		"primary":   map[string]any{"window_minutes": 10080, "used_percent": 100.0, "resets_at": weekly.UnixMilli()},
		"secondary": map[string]any{"window_minutes": 300, "used_percent": 100.0, "resets_at": now.Add(time.Hour).Unix()},
	})
	if !ok || q.ResetsAt == nil || q.ResetsAt.Unix() != now.Add(time.Hour).Unix() || q.BlockingUntil() == nil || q.BlockingUntil().Unix() != weekly.Unix() {
		t.Fatalf("unexpected quota %+v", q)
	}
}

func TestQuotaExpiredPrimaryDoesNotBlock(t *testing.T) {
	q, ok := quotaFromLimits(map[string]any{
		"primary":   map[string]any{"used_percent": 100.0, "resets_at": time.Now().Add(-time.Hour).Unix()},
		"secondary": map[string]any{"used_percent": 23.0, "resets_at": time.Now().Add(time.Hour).Unix()},
	})
	if !ok || q.Exhausted || q.ResetsAt != nil || q.UsedPercent != 0 || q.WeeklyUsedPercent != 23 {
		t.Fatalf("unexpected quota %+v", q)
	}
}

func TestPassedWindowRetainsResetWithoutStaleUsage(t *testing.T) {
	reset := time.Now().Add(-time.Minute).Unix()
	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	body := "{\"timestamp\":\"2026-01-01T00:00:00Z\",\"payload\":{\"rate_limits\":{\"primary\":{\"used_percent\":100,\"resets_at\":" + strconv.FormatInt(reset, 10) + "}}}}\n"
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	q, ok, _ := quotaFromRollout(path)
	if !ok || q.LastResetAt == nil || q.LastResetAt.Unix() != reset || q.ResetsAt != nil || q.Exhausted || q.UsedPercent != 0 {
		t.Fatalf("expired quota %+v", q)
	}
}
