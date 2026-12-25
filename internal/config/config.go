package config

import (
	"os"
	"path/filepath"
	"strconv"
)

const (
	DefaultPort    = 7420
	DefaultHost    = "127.0.0.1"
	ResumeBuffer   = 30 // seconds, applied to real providers
	AppName        = "relay"
	Version        = "0.1.0"
	ContinuePrompt = `Continue the original task. First inspect git status, git diff, and any unfinished work. Do not redo work that is already complete. Finish the remaining implementation, run relevant tests, and summarize the result.

Original task:
`
)

func Home() string {
	if v := os.Getenv("RELAY_HOME"); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".relay"
	}
	return filepath.Join(home, ".relay")
}

func DBPath() string {
	return filepath.Join(Home(), "relay.db")
}

func LogDir() string {
	return filepath.Join(Home(), "logs")
}

func PIDPath() string {
	return filepath.Join(Home(), "relay.pid")
}

func AddrPath() string {
	return filepath.Join(Home(), "relay.addr")
}

func Port() int {
	if v := os.Getenv("RELAY_PORT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return DefaultPort
}

func ListenAddr(port int) string {
	if port <= 0 {
		port = Port()
	}
	return DefaultHost + ":" + strconv.Itoa(port)
}

func EnsureHome() error {
	if err := os.MkdirAll(Home(), 0o755); err != nil {
		return err
	}
	return os.MkdirAll(LogDir(), 0o755)
}
