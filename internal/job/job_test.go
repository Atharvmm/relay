package job

import "testing"

func TestTransitions(t *testing.T) {
	j := &Job{Status: StatusQueued}
	if err := Transition(j, StatusRunning); err != nil {
		t.Fatal(err)
	}
	if err := Transition(j, StatusPausedQuota); err != nil {
		t.Fatal(err)
	}
	if err := Transition(j, StatusRunning); err != nil {
		t.Fatal(err)
	}
	if err := Transition(j, StatusCompleted); err != nil {
		t.Fatal(err)
	}
	if err := Transition(j, StatusQueued); err == nil {
		t.Fatal("completed jobs must stay completed")
	}
}

func TestCancelFromPaused(t *testing.T) {
	j := &Job{Status: StatusPausedQuota}
	if err := Transition(j, StatusCancelled); err != nil {
		t.Fatal(err)
	}
}

func TestImportedCanContinue(t *testing.T) {
	j := &Job{Status: StatusImported}
	if err := Transition(j, StatusQueued); err != nil {
		t.Fatal(err)
	}
}
