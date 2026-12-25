package sessions

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestCodexLockHeld(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".codex", "thread-writer-locks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "sess-1.lock")
	holder, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	if err := syscall.Flock(int(holder.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	if !codexLockHeld("sess-1") {
		t.Fatal("expected held lock")
	}
	_ = syscall.Flock(int(holder.Fd()), syscall.LOCK_UN)
	if codexLockHeld("sess-1") {
		t.Fatal("expected free lock")
	}
}
