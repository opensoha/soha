package networkproxy

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domain "github.com/opensoha/soha/internal/domain/networkproxy"
	runtime "github.com/opensoha/soha/internal/domain/networkruntime"
	"github.com/opensoha/soha/internal/networkidentity"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/keyring"
)

type retirementStore struct {
	ManagementStore
	item       domain.Instance
	created    bool
	updated    bool
	listedWith string
}

func (s *retirementStore) Get(context.Context, string) (domain.Instance, error) {
	return s.item, nil
}

func (s *retirementStore) List(_ context.Context, _, engine string, _, _ int) ([]domain.Instance, error) {
	s.listedWith = engine
	return []domain.Instance{s.item}, nil
}

func (s *retirementStore) Create(context.Context, domain.InstanceInput, time.Time) (domain.Instance, error) {
	s.created = true
	return s.item, nil
}

func (s *retirementStore) UpdateConfiguration(_ context.Context, _ string, _ int64, enabled bool, _ string, _ string, _ *domain.Binding, _ bool, _ time.Time) (domain.Instance, error) {
	s.updated = true
	s.item.Enabled = enabled
	return s.item, nil
}

func (s *retirementStore) ConfigurationHistory(context.Context, string) ([]domain.ConfigurationRevision, error) {
	return []domain.ConfigurationRevision{{Revision: 3, ContentHash: "sha256:" + strings.Repeat("a", 64)}}, nil
}

func (s *retirementStore) ConfigurationRevision(context.Context, string, int64) (domain.ConfigurationRevision, error) {
	return domain.ConfigurationRevision{Revision: 3, ContentHash: "sha256:" + strings.Repeat("a", 64)}, nil
}

func retirementManagement(store *retirementStore, keys ...string) *Management {
	return &Management{
		store:       store,
		permissions: appaccess.NewPermissionResolver(proxyTestRoles{keys: keys}),
		scope:       commandScope{allowed: true},
		audit:       closeTestAudit{},
		operations:  commandOperations{},
		now:         func() time.Time { return time.Now().UTC() },
	}
}

func TestRetiredEngineRemainsReadableAndDisabled(t *testing.T) {
	for _, engine := range []string{domain.EngineSingBox, domain.EngineV2Ray} {
		t.Run(engine, func(t *testing.T) {
			store := &retirementStore{item: domain.Instance{ID: "proxy-1", Name: "legacy", Engine: engine, Enabled: true, Registered: true, DesiredRevision: 3, ObservedRevision: 3}}
			service := retirementManagement(store, appaccess.PermNetworkAccessProxyInstancesView)
			principal := domainidentity.Principal{UserID: "operator-1", Roles: []string{"viewer"}}
			for name, load := range map[string]func() (domain.Instance, error){
				"get": func() (domain.Instance, error) { return service.Get(context.Background(), principal, "proxy-1") },
				"list": func() (domain.Instance, error) {
					items, err := service.List(context.Background(), principal, "", engine, 10)
					if err != nil {
						return domain.Instance{}, err
					}
					return items[0], nil
				},
			} {
				t.Run(name, func(t *testing.T) {
					item, err := load()
					if err != nil {
						t.Fatal(err)
					}
					if item.Engine != engine || item.Status != "disabled" || item.Enabled || item.ReasonCode != domain.RetiredEngineReason {
						t.Fatalf("retired instance projection = %+v", item)
					}
				})
			}
			if store.listedWith != engine {
				t.Fatalf("historical filter was not preserved: %q", store.listedWith)
			}
			history, err := service.ConfigurationHistory(context.Background(), principal, "proxy-1")
			if err != nil || len(history) != 1 || history[0].Revision != 3 {
				t.Fatalf("retired history = %+v, err = %v", history, err)
			}
		})
	}
}

func TestRetiredEngineRejectsCreationAndExecutionConfiguration(t *testing.T) {
	for _, engine := range []string{domain.EngineSingBox, domain.EngineV2Ray} {
		t.Run(engine, func(t *testing.T) {
			store := &retirementStore{item: domain.Instance{ID: "proxy-1", Engine: engine, Enabled: false, DesiredRevision: 2, DesiredContentEncrypted: "encrypted", DesiredHash: "sha256:" + strings.Repeat("a", 64)}}
			service := retirementManagement(store, appaccess.PermNetworkAccessProxyInstancesCreate, appaccess.PermNetworkAccessProxyInstancesUpdate)
			principal := domainidentity.Principal{UserID: "operator-1", Roles: []string{"viewer"}}
			if _, err := service.Create(context.Background(), principal, domain.InstanceInput{ID: "new", Name: "new", Engine: engine, Host: "edge"}); !errors.Is(err, apperrors.ErrUnsupportedOperation) || store.created {
				t.Fatalf("retired creation error = %v created=%v", err, store.created)
			}
			content := "{}"
			if _, err := service.UpdateConfiguration(context.Background(), principal, "proxy-1", domain.ConfigurationInput{ExpectedRevision: 2, Enabled: true, Content: &content}); !errors.Is(err, apperrors.ErrUnsupportedOperation) || store.updated {
				t.Fatalf("retired enable error = %v updated=%v", err, store.updated)
			}
			if _, err := service.UpdateConfiguration(context.Background(), principal, "proxy-1", domain.ConfigurationInput{ExpectedRevision: 2}); err != nil || !store.updated {
				t.Fatalf("retired disable-only error = %v updated=%v", err, store.updated)
			}
		})
	}
}

func TestRetiredEngineRejectsRuntimeAuthenticationAndLease(t *testing.T) {
	for _, engine := range []string{domain.EngineSingBox, domain.EngineV2Ray} {
		t.Run(engine, func(t *testing.T) {
			now := time.Now().UTC()
			key, err := keyring.NewKey("test", "retired-runtime-test-key", now, nil)
			if err != nil {
				t.Fatal(err)
			}
			keys, err := keyring.New(key, nil)
			if err != nil {
				t.Fatal(err)
			}
			store := &retirementRuntimeStore{item: domain.Instance{ID: "proxy-1", Engine: engine, DesiredRevision: 1}}
			credentials := retirementCredentialStore{runtime.Credential{RuntimeID: "proxy-1", RuntimeKind: "proxy", CertificateFingerprint: "fp-1", Capabilities: []string{"proxy-policy-v1", "proxy-guarded-dns-v1"}, ExpiresAt: now.Add(time.Minute)}}
			service, err := NewRuntime(store, credentials, keys)
			if err != nil {
				t.Fatal(err)
			}
			service.now = func() time.Time { return now }
			if _, err := service.Configuration(context.Background(), networkidentity.Identity{Scope: networkidentity.ScopeNetworkControl, Kind: "proxy", ID: "proxy-1", CertificateFingerprint: "fp-1"}); !errors.Is(err, apperrors.ErrUnsupportedOperation) || store.prepared || store.granted {
				t.Fatalf("retired runtime configuration error = %v prepared=%v granted=%v", err, store.prepared, store.granted)
			}
		})
	}
}

type retirementCredentialStore struct{ credential runtime.Credential }

func (s retirementCredentialStore) ActiveCredential(context.Context, string, time.Time) (runtime.Credential, error) {
	return s.credential, nil
}

type retirementRuntimeStore struct {
	RuntimeStore
	item     domain.Instance
	prepared bool
	granted  bool
}

func (s *retirementRuntimeStore) Get(context.Context, string) (domain.Instance, error) {
	return s.item, nil
}

func (s *retirementRuntimeStore) Touch(context.Context, string, time.Time) error {
	return nil
}

func (s *retirementRuntimeStore) PrepareConfiguration(context.Context, string, time.Time) (domain.Instance, error) {
	s.prepared = true
	return s.item, nil
}

func (s *retirementRuntimeStore) GrantConfigurationLease(context.Context, string, int64, string, time.Time, time.Time) error {
	s.granted = true
	return nil
}

func TestRetiredEngineRejectsCommandsAndDesiredExecution(t *testing.T) {
	for _, engine := range []string{domain.EngineSingBox, domain.EngineV2Ray} {
		t.Run(engine, func(t *testing.T) {
			now := time.Now().UTC()
			commandStore := &retirementCommandStore{item: domain.Instance{ID: "proxy-1", Engine: engine, ProcessEpoch: "epoch-1", LastSampleAt: &now, Capabilities: []string{"groups"}}}
			service := retirementManagement(nil, appaccess.PermNetworkAccessProxyInstancesView)
			service.store = commandStore
			principal := domainidentity.Principal{UserID: "operator-1", Roles: []string{"viewer"}}
			input := domain.RuntimeCommandInput{RequestID: "request-1", ProcessEpoch: "epoch-1", Kind: "groups", IssuedAt: now, ExpiresAt: now.Add(20 * time.Second)}
			if _, err := service.QueueCommand(context.Background(), principal, "proxy-1", input); !errors.Is(err, apperrors.ErrUnsupportedOperation) || commandStore.queued {
				t.Fatalf("retired command error = %v queued=%v", err, commandStore.queued)
			}
			closeService := retirementManagement(nil, appaccess.PermNetworkAccessProxyConnectionsClose)
			closeService.store = commandStore
			if _, err := closeService.Close(context.Background(), principal, "proxy-1", "connection-1"); !errors.Is(err, apperrors.ErrUnsupportedOperation) {
				t.Fatalf("retired connection close error = %v", err)
			}
			restoreService := retirementManagement(nil, appaccess.PermNetworkAccessProxyInstancesUpdate)
			restoreService.store = commandStore
			if _, err := restoreService.RestoreConfiguration(context.Background(), principal, "proxy-1", 1, 0); !errors.Is(err, apperrors.ErrUnsupportedOperation) {
				t.Fatalf("retired configuration restore error = %v", err)
			}

			batchStore := &retirementBatchStore{items: map[string]domain.Instance{
				"master":   {ID: "master", Engine: engine},
				"member-1": {ID: "member-1", Engine: engine, DesiredRevision: 1, DesiredContentEncrypted: "encrypted", DesiredHash: "sha256:" + strings.Repeat("a", 64)},
			}}
			batchService := retirementManagement(nil, appaccess.PermNetworkAccessProxyInstancesUpdate)
			batchService.store = batchStore
			content := "{}"
			batch := domain.DesiredBatch{PublicationID: "batch-1", MasterID: "master", MemberSetHash: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Members: []domain.DesiredMember{{InstanceID: "member-1", ExpectedRevision: 1, Enabled: true, Content: &content}}}
			if err := batchService.CommitDesiredBatch(context.Background(), principal, batch); !errors.Is(err, apperrors.ErrUnsupportedOperation) || batchStore.committed {
				t.Fatalf("retired desired member error = %v committed=%v", err, batchStore.committed)
			}
		})
	}
}

type retirementCommandStore struct {
	ManagementStore
	item   domain.Instance
	queued bool
}

func (s *retirementCommandStore) Get(context.Context, string) (domain.Instance, error) {
	return s.item, nil
}

func (s *retirementCommandStore) QueueCommand(context.Context, string, string, domain.RuntimeCommandInput, time.Time) (domain.RuntimeCommandReceipt, error) {
	s.queued = true
	return domain.RuntimeCommandReceipt{Status: "pending"}, nil
}

type retirementBatchStore struct {
	ManagementStore
	items     map[string]domain.Instance
	committed bool
}

func (s *retirementBatchStore) Get(_ context.Context, id string) (domain.Instance, error) {
	return s.items[id], nil
}

func (s *retirementBatchStore) CommitDesiredBatch(context.Context, domain.DesiredBatch, time.Time) error {
	s.committed = true
	return nil
}
