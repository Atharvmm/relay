package cursor

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"

	"github.com/Atharvmm/relay/internal/discover"
	"github.com/Atharvmm/relay/internal/provider"
	"github.com/Atharvmm/relay/internal/provider/execrun"
)

type Provider struct{}

func New() *Provider { return &Provider{} }

func (p *Provider) Name() string { return "cursor" }

func (p *Provider) Doctor(ctx context.Context) provider.DoctorCheck {
	bin := discover.Cursor()
	check := provider.DoctorCheck{Provider: "cursor", Binary: bin}
	if bin == "" {
		check.Detail = "Grok Build CLI was not found. Relay looks for cursor-agent or agent on PATH, in ~/.local/bin, and Homebrew."
		return check
	}
	check.Installed = true
	cmd := exec.CommandContext(ctx, bin, "status")
	cmd.Env = discover.EnvFor(bin)
	out, err := cmd.CombinedOutput()
	text := strings.ToLower(string(out))
	if err == nil && !strings.Contains(text, "not logged") && !strings.Contains(text, "login") {
		check.SignedIn = true
	}
	check.Ready = check.Installed && check.SignedIn
	if check.Ready {
		check.Detail = "Grok Build CLI found at " + bin + " and signed in."
	} else {
		check.Detail = "Grok Build CLI found at " + bin + " but does not appear to be signed in. Run `cursor-agent login`."
	}
	return check
}

func (p *Provider) Start(ctx context.Context, req provider.Request, log provider.LogFunc) (provider.Session, error) {
	bin := discover.Cursor()
	if bin == "" {
		return nil, exec.ErrNotFound
	}
	args := []string{"-p", "--output-format", "stream-json", "--workspace", req.Cwd}
	if req.Resume && req.SessionID != "" {
		args = append(args, "--resume", req.SessionID)
	}
	if req.Unattended {
		args = append(args, "--force")
	}
	args = append(args, req.Prompt)
	return execrun.Start(ctx, bin, args, req.Cwd, discover.EnvFor(bin), log, parseSession)
}

func parseSession(line string) string {
	var evt map[string]any
	if err := json.Unmarshal([]byte(line), &evt); err != nil {
		return ""
	}
	for _, key := range []string{"session_id", "chatId", "chat_id", "id"} {
		if id, ok := evt[key].(string); ok && id != "" {
			return id
		}
	}
	return ""
}
