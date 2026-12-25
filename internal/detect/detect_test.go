package detect

import (
	"testing"
	"time"
)

func TestClassifyQuota(t *testing.T) {
	out := "Reading additional input from stdin.\n" + `{"type":"error","message":"You've hit your usage limit"}` + "\n" + `resetsAt: 1790000000`
	got := Classify(1, out)
	if got.Kind != KindQuota {
		t.Fatalf("kind=%s", got.Kind)
	}
	if got.ResumeAt == nil || got.ResumeAt.Unix() != 1790000000 {
		t.Fatalf("resumeAt=%v", got.ResumeAt)
	}
	if got.Message == "Reading additional input from stdin." {
		t.Fatalf("quota message should not be the stdin warning: %q", got.Message)
	}
}

func TestClassifyClaudeClock(t *testing.T) {
	got := Classify(1, "You've hit your session limit · resets 3:45pm")
	if got.Kind != KindQuota {
		t.Fatalf("kind=%s", got.Kind)
	}
	if got.ResumeAt == nil {
		t.Fatal("expected parsed clock reset")
	}
	if got.ResumeAt.Before(time.Now().Add(-time.Minute)) {
		t.Fatalf("reset should be in the future or soon: %v", got.ResumeAt)
	}
}

func TestClassifyAuth(t *testing.T) {
	got := Classify(1, "Error: not logged in")
	if got.Kind != KindAuth {
		t.Fatalf("kind=%s", got.Kind)
	}
}

func TestClassifyOK(t *testing.T) {
	got := Classify(0, "done")
	if got.Kind != KindOK {
		t.Fatalf("kind=%s", got.Kind)
	}
}

func TestClassifyBusyWriter(t *testing.T) {
	out := "Reading additional input from stdin. Close stdin to start the turn.\nError: thread/resume: thread/resume failed: thread abc already has an active writer (code -32600)"
	got := Classify(1, out)
	if got.Kind != KindBusy {
		t.Fatalf("kind=%s message=%q", got.Kind, got.Message)
	}
	if got.Message == "Reading additional input from stdin. Close stdin to start the turn." {
		t.Fatalf("busy message should not be the stdin warning")
	}
}

func TestClassifyFailureSkipsStdinWarning(t *testing.T) {
	out := "Reading additional input from stdin. Close stdin to start the turn.\nError: model refused the request"
	got := Classify(1, out)
	if got.Kind != KindFailure {
		t.Fatalf("kind=%s", got.Kind)
	}
	if got.Message != "Error: model refused the request" {
		t.Fatalf("message=%q", got.Message)
	}
}
