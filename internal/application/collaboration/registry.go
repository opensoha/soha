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

// Registry mirrors StorageDriverRegistry: built-in providers (soha_native, feishu)
// and dynamically managed Marketplace collaboration.provider plugins coexist safely.
type Registry struct {
	writes    sync.Mutex
	mu        sync.RWMutex
	builtins  map[string]domain.Provider
	plugins   map[string]pluginEntry
}

type pluginEntry struct {
	provider domain.Provider
	owner    *ManagedProviders
	version  string
}

func NewRegistry(builtins ...domain.Provider) *Registry {
	r := &Registry{
		builtins: make(map[string]domain.Provider, len(builtins)),
		plugins:  make(map[string]pluginEntry),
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
	r.plugins[id] = pluginEntry{provider: p}
	return nil
}

func (r *Registry) Get(id string) (domain.Provider, bool) {
	id = strings.TrimSpace(id)
	r.mu.RLock()
	defer r.mu.RUnlock()
	if p, ok := r.builtins[id]; ok {
		return p, true
	}
	if entry, ok := r.plugins[id]; ok {
		return entry.provider, true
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
	for _, entry := range r.plugins {
		out = append(out, entry.provider.Descriptor())
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Source != out[j].Source {
			return out[i].Source < out[j].Source
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// ManagedProviders is an ownership token for dynamically hot-swapped plugins.
type ManagedProviders struct {
	registry *Registry
}

func (r *Registry) Managed() *ManagedProviders {
	return &ManagedProviders{registry: r}
}

func (m *ManagedProviders) Switch(version string, p domain.Provider, commit func() error) error {
	if p == nil || strings.TrimSpace(p.Descriptor().ID) == "" || strings.TrimSpace(version) == "" {
		return fmt.Errorf("%w: invalid managed collaboration provider", apperrors.ErrInvalidArgument)
	}
	id := strings.TrimSpace(p.Descriptor().ID)
	r := m.registry
	r.writes.Lock()
	defer r.writes.Unlock()
	if _, isBuiltin := r.builtins[id]; isBuiltin {
		return fmt.Errorf("%w: collaboration provider %q is built-in", apperrors.ErrConflict, id)
	}
	if existing, exists := r.plugins[id]; exists && existing.owner != nil && existing.owner != m {
		return fmt.Errorf("%w: collaboration provider %q belongs to another runtime", apperrors.ErrConflict, id)
	}
	if commit != nil {
		if err := commit(); err != nil {
			return err
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.plugins[id] = pluginEntry{provider: p, owner: m, version: version}
	return nil
}

func (m *ManagedProviders) Remove(id string) {
	r := m.registry
	r.writes.Lock()
	defer r.writes.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	if existing, exists := r.plugins[id]; exists && existing.owner == m {
		delete(r.plugins, id)
	}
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
