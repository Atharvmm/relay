package claude

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"

	"github.com/Atharvmm/relay/internal/discover"
	"github.com/Atharvmm/relay/internal/provider"
	"github.com/Atharvmm/relay/internal/provider/execrun"
)

type Provider struct{}

func New() *Provider { return &Provider{} }

func (p *Provider) Name() string { return "claude" }

func (p *Provider) Doctor(ctx context.Context) provider.DoctorCheck {
	bin := discover.Claude()
	check := provider.DoctorCheck{Provider: "claude", Binary: bin}
	if bin == "" {
		check.Detail = "Claude Code CLI was not found. Relay looks on PATH, in ~/.local/bin, ~/.claude/local, and Homebrew."
		return check
	}
	check.Installed = true
	if _, err := os.Stat(os.ExpandEnv("$HOME/.claude")); err == nil {
		check.SignedIn = true
	}
	cmd := exec.CommandContext(ctx, bin, "--version")
	cmd.Env = discover.EnvFor(bin)
	if err := cmd.Run(); err == nil && check.SignedIn {
		check.Ready = true
		check.Detail = "Claude Code CLI found at " + bin + "."
		return check
	}
	check.Detail = "Claude Code CLI found at " + bin + ". Sign in with `claude` if jobs fail authentication."
	check.Ready = check.Installed
	return check
}

func (p *Provider) Start(ctx context.Context, req provider.Request, log provider.LogFunc) (provider.Session, error) {
	bin := discover.Claude()
	if bin == "" {
		return nil, exec.ErrNotFound
	}
	args := []string{"-p", req.Prompt, "--output-format", "stream-json", "--verbose"}
	if req.Resume && req.SessionID != "" {
		args = append(args, "--resume", req.SessionID)
	}
	if req.Unattended {
		args = append(args, "--dangerously-skip-permissions")
	}
	return execrun.Start(ctx, bin, args, req.Cwd, discover.EnvFor(bin), log, parseSession)
}

func parseSession(line string) string {
	var evt map[string]any
	if err := json.Unmarshal([]byte(line), &evt); err != nil {
		return ""
	}
	if id, ok := evt["session_id"].(string); ok {
		return id
	}
	return ""
}
