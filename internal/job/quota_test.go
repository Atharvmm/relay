package job

import (
	"testing"
	"time"
)

func TestBlockingUntil(t *testing.T) {
	now := time.Now()
	past, short, long := now.Add(-time.Hour), now.Add(time.Hour), now.Add(24*time.Hour)
	q := Quota{UsedPercent: 100, ResetsAt: &short, WeeklyUsedPercent: 100, WeeklyResetsAt: &long}
	if q.BlockingUntil() != &long {
		t.Fatal("weekly limit must outlast short window")
	}
	q.WeeklyUsedPercent = 99
	if q.BlockingUntil() != &short {
		t.Fatal("99 percent must not block")
	}
	q.ResetsAt = &past
	if q.BlockingUntil() != nil {
		t.Fatal("expired limit must not block")
	}
}
