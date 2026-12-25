package registry

import (
	"context"

	"github.com/Atharvmm/relay/internal/provider"
	"github.com/Atharvmm/relay/internal/provider/claude"
	"github.com/Atharvmm/relay/internal/provider/codex"
	"github.com/Atharvmm/relay/internal/provider/cursor"
	"github.com/Atharvmm/relay/internal/provider/mock"
)

type Registry struct {
	providers map[string]provider.Provider
}

func Default() *Registry {
	r := &Registry{providers: map[string]provider.Provider{}}
	r.Register(mock.New())
	r.Register(codex.New())
	r.Register(claude.New())
	r.Register(cursor.New())
	return r
}

func (r *Registry) Register(p provider.Provider) {
	r.providers[p.Name()] = p
}

func (r *Registry) Get(name string) (provider.Provider, error) {
	p, ok := r.providers[name]
	if !ok {
		return nil, errUnknown(name)
	}
	return p, nil
}

func (r *Registry) Doctor(ctx context.Context) []provider.DoctorCheck {
	names := []string{"mock", "codex", "claude", "cursor"}
	out := make([]provider.DoctorCheck, 0, len(names))
	for _, name := range names {
		out = append(out, r.providers[name].Doctor(ctx))
	}
	return out
}

type unknownError string

func (e unknownError) Error() string { return "unknown provider " + string(e) }

func errUnknown(name string) error { return unknownError(name) }
