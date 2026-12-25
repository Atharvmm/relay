package discover

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func Codex() string {
	return Find([]string{"codex"}, CodexCandidates())
}

func Claude() string {
	return Find([]string{"claude"}, ClaudeCandidates())
}

func Cursor() string {
	return Find([]string{"cursor-agent", "agent"}, CursorCandidates())
}

func Find(names []string, extras []string) string {
	for _, name := range names {
		if path, err := exec.LookPath(name); err == nil && isExecutable(path) {
			return path
		}
	}
	for _, path := range extras {
		if isExecutable(path) {
			return path
		}
	}
	for _, name := range names {
		if path := loginWhich(name); path != "" {
			return path
		}
	}
	return ""
}

func EnvFor(bin string) []string {
	env := os.Environ()
	if bin == "" {
		return env
	}
	dir := filepath.Dir(bin)
	path := dir
	for _, extra := range commonBinDirs() {
		path += string(os.PathListSeparator) + extra
	}
	if current := os.Getenv("PATH"); current != "" {
		path += string(os.PathListSeparator) + current
	}
	return setEnv(env, "PATH", path)
}

func CodexCandidates() []string {
	home := homeDir()
	return unique(append(commonNamed("codex"),
		filepath.Join(home, ".codex", "bin", "codex"),
		"/Applications/ChatGPT.app/Contents/Resources/codex-cli/bin/codex",
		"/Applications/ChatGPT.app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex",
		"/Applications/Codex.app/Contents/Resources/codex-cli/bin/codex",
		filepath.Join(home, "Applications", "ChatGPT.app", "Contents", "Resources", "codex-cli", "bin", "codex"),
	))
}

func ClaudeCandidates() []string {
	home := homeDir()
	return unique(append(commonNamed("claude"),
		filepath.Join(home, ".claude", "local", "claude"),
		filepath.Join(home, ".claude", "bin", "claude"),
		"/Applications/Claude.app/Contents/Resources/claude-cli/bin/claude",
		filepath.Join(home, "Applications", "Claude.app", "Contents", "Resources", "claude-cli", "bin", "claude"),
	))
}

func CursorCandidates() []string {
	home := homeDir()
	out := append(commonNamed("cursor-agent"), commonNamed("agent")...)
	out = append(out,
		filepath.Join(home, ".local", "bin", "cursor-agent"),
		filepath.Join(home, ".local", "bin", "agent"),
		"/Applications/Cursor.app/Contents/Resources/app/bin/cursor-agent",
		"/Applications/Cursor.app/Contents/Resources/app/bin/agent",
		filepath.Join(home, "Applications", "Cursor.app", "Contents", "Resources", "app", "bin", "cursor-agent"),
	)
	return unique(out)
}

func commonNamed(name string) []string {
	var out []string
	for _, dir := range commonBinDirs() {
		out = append(out, filepath.Join(dir, name))
	}
	return out
}

func commonBinDirs() []string {
	home := homeDir()
	dirs := []string{
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, "bin"),
		"/opt/homebrew/bin",
		"/usr/local/bin",
		"/usr/bin",
	}
	if runtime.GOOS == "windows" {
		dirs = append(dirs, filepath.Join(home, "AppData", "Roaming", "npm"))
	}
	return dirs
}

func loginWhich(name string) string {
	shell := os.Getenv("SHELL")
	if shell == "" {
		if runtime.GOOS == "windows" {
			return ""
		}
		shell = "/bin/zsh"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-lic", "command -v "+shellQuote(name))
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	path := strings.TrimSpace(string(out))
	if path == "" || strings.Contains(path, "\n") {
		return ""
	}
	if isExecutable(path) {
		return path
	}
	return ""
}

func isExecutable(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode()&0o111 != 0
}

func homeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}

func unique(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, item := range in {
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}

func setEnv(env []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, item := range env {
		if strings.HasPrefix(item, prefix) {
			out = append(out, prefix+value)
			replaced = true
			continue
		}
		out = append(out, item)
	}
	if !replaced {
		out = append(out, prefix+value)
	}
	return out
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}
