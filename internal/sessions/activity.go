package sessions

import (
	"os"
	"path/filepath"
	"syscall"
)

func Activity(provider, sessionID string, relayRunning bool) string {
	if relayRunning {
		return "running"
	}
	if provider == "codex" && codexLockHeld(sessionID) {
		return "active"
	}
	return "idle"
}

func codexLockHeld(sessionID string) bool {
	if sessionID == "" {
		return false
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	path := filepath.Join(home, ".codex", "thread-writer-locks", sessionID+".lock")
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err != nil {
		return true
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return false
}
