package discover

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFindUsesExtraCandidate(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "codex")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	got := Find([]string{"relay-missing-codex-binary"}, []string{bin})
	if got != bin {
		t.Fatalf("got %q want %q", got, bin)
	}
}

func TestFindMissing(t *testing.T) {
	got := Find([]string{"relay-missing-codex-binary"}, []string{filepath.Join(t.TempDir(), "nope")})
	if got != "" {
		t.Fatalf("expected empty, got %q", got)
	}
}

func TestCodexCandidatesIncludeChatGPTBundle(t *testing.T) {
	found := false
	for _, path := range CodexCandidates() {
		if path == "/Applications/ChatGPT.app/Contents/Resources/codex-cli/bin/codex" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("expected ChatGPT app Codex path")
	}
}
