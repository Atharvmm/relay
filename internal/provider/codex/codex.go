package codex

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Atharvmm/relay/internal/discover"
	"github.com/Atharvmm/relay/internal/provider"
	"github.com/Atharvmm/relay/internal/provider/execrun"
)

type Provider struct{}

func New() *Provider { return &Provider{} }

func (p *Provider) Name() string { return "codex" }

func (p *Provider) Doctor(ctx context.Context) provider.DoctorCheck {
	bin := discover.Codex()
	check := provider.DoctorCheck{Provider: "codex", Binary: bin}
	if bin == "" {
		check.Detail = "Codex CLI was not found. Relay looks on PATH, in ~/.local/bin, Homebrew, and the ChatGPT app bundle."
		return check
	}
	check.Installed = true
	cmd := exec.CommandContext(ctx, bin, "login", "status")
	cmd.Env = discover.EnvFor(bin)
	out, err := cmd.CombinedOutput()
	text := strings.ToLower(string(out))
	if err == nil && !strings.Contains(text, "not logged") && !strings.Contains(text, "login") {
		check.SignedIn = true
	}
	if _, statErr := os.Stat(os.ExpandEnv("$HOME/.codex/auth.json")); statErr == nil {
		check.SignedIn = true
	}
	check.Ready = check.Installed && check.SignedIn
	if check.Ready {
		check.Detail = "Codex CLI found at " + bin + " and a local auth file is present."
	} else if check.Installed {
		check.Detail = "Codex CLI found at " + bin + " but does not appear to be signed in. Run `codex login`."
	}
	return check
}

func (p *Provider) Start(ctx context.Context, req provider.Request, log provider.LogFunc) (provider.Session, error) {
	bin := discover.Codex()
	if bin == "" {
		return nil, exec.ErrNotFound
	}
	args := []string{"exec", "--json", "--sandbox", "workspace-write", "--config", `approval_policy="never"`, "-C", req.Cwd}
	if _, err := exec.LookPath("git"); err == nil {
		if _, statErr := os.Stat(filepath.Join(req.Cwd, ".git")); statErr != nil {
			args = append(args, "--skip-git-repo-check")
		}
	} else {
		args = append(args, "--skip-git-repo-check")
	}
	if req.Resume && req.SessionID != "" {
		args = append(args, "resume", req.SessionID, req.Prompt)
	} else {
		args = append(args, req.Prompt)
	}
	return execrun.Start(ctx, bin, args, req.Cwd, discover.EnvFor(bin), log, parseSession)
}

func parseSession(line string) string {
	var evt map[string]any
	if err := json.Unmarshal([]byte(line), &evt); err != nil {
		return ""
	}
	if id, ok := evt["thread_id"].(string); ok {
		return id
	}
	if id, ok := evt["session_id"].(string); ok {
		return id
	}
	return ""
}
