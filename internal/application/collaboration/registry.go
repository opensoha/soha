package collaboration

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"

	domain "github.com/opensoha/soha/internal/domain/collaboration"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

// Registry holds built-in providers (soha_native, feishu) and registered extension providers.
type Registry struct {
	writes   sync.Mutex
	mu       sync.RWMutex
	builtins map[string]domain.Provider
	plugins  map[string]domain.Provider
}

func NewRegistry(builtins ...domain.Provider) *Registry {
	r := &Registry{
		builtins: make(map[string]domain.Provider, len(builtins)),
		plugins:  make(map[string]domain.Provider),
	}
	for _, p := range builtins {
		if p == nil {
			continue
		}
		desc := p.Descriptor()
		if strings.TrimSpace(desc.ID) != "" {
			r.builtins[desc.ID] = p
		}
	}
	return r
}

func (r *Registry) RegisterPlugin(p domain.Provider) error {
	if p == nil {
		return fmt.Errorf("%w: collaboration provider is required", apperrors.ErrInvalidArgument)
	}
	id := strings.TrimSpace(p.Descriptor().ID)
	if id == "" {
		return fmt.Errorf("%w: collaboration provider id is required", apperrors.ErrInvalidArgument)
	}
	r.writes.Lock()
	defer r.writes.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.builtins[id]; exists {
		return fmt.Errorf("%w: cannot override built-in collaboration provider %q", apperrors.ErrConflict, id)
	}
	r.plugins[id] = p
	return nil
}

func (r *Registry) Get(id string) (domain.Provider, bool) {
	id = strings.TrimSpace(id)
	r.mu.RLock()
	defer r.mu.RUnlock()
	if p, ok := r.builtins[id]; ok {
		return p, true
	}
	if p, ok := r.plugins[id]; ok {
		return p, true
	}
	return nil, false
}

func (r *Registry) List() []domain.ProviderDescriptor {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]domain.ProviderDescriptor, 0, len(r.builtins)+len(r.plugins))
	for _, p := range r.builtins {
		out = append(out, p.Descriptor())
	}
	for _, p := range r.plugins {
		out = append(out, p.Descriptor())
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Source != out[j].Source {
			return out[i].Source < out[j].Source
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func NormalizeCapabilities(caps []domain.Capability) []domain.Capability {
	out := make([]domain.Capability, 0, len(caps))
	for _, c := range caps {
		if (c == domain.CapMessaging || c == domain.CapApproval) && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}
