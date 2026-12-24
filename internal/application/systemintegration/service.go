package systemintegration

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domainbuild "github.com/opensoha/soha/internal/domain/build"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainoperation "github.com/opensoha/soha/internal/domain/operation"
	domain "github.com/opensoha/soha/internal/domain/systemintegration"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/keyring"
	"github.com/opensoha/soha/internal/platform/netguard"
	"github.com/opensoha/soha/internal/platform/operationentry"
	"github.com/opensoha/soha/internal/platform/redaction"
	"github.com/opensoha/soha/internal/platform/requestctx"
	"github.com/opensoha/soha/internal/platform/s3endpoint"
	"github.com/opensoha/soha/internal/platform/secretcrypto"
	"go.uber.org/zap"
)

var keyPattern = regexp.MustCompile(`^[a-z][a-z0-9._-]*$`)

type AuditRecorder interface {
	Record(context.Context, domainaudit.Entry) error
}
type OperationRecorder interface {
	Record(context.Context, domainoperation.Entry) error
}

type SourceAdapter interface {
	TestConnection(context.Context) error
	ListRepositories(context.Context, string, string, int) ([]sohaapi.SourceRepository, string, error)
	ListRepositoryBranches(context.Context, string, string, int) ([]sohaapi.SourceBranch, error)
	ListRepositoryTags(context.Context, string, string, int) ([]sohaapi.SourceTag, error)
	GetRepositoryFile(context.Context, string, string, string) (sohaapi.SourceFile, error)
}

type SourceAdapterFactory interface {
	Build(domain.Integration, map[string]string, *http.Client) (SourceAdapter, error)
}

type ExternalPipelineAdapterFactory interface {
	Build(domain.Integration, map[string]string, *http.Client) (domainbuild.PipelineProvider, error)
}

type ConnectionTester interface {
	TestConnection(context.Context) error
}

type ConnectionTesterFactory interface {
	Build(domain.Integration, map[string]string) (ConnectionTester, error)
	Capabilities() []string
}

type Service struct {
	repo            domain.Repository
	permissions     *appaccess.PermissionResolver
	audit           AuditRecorder
	operations      OperationRecorder
	keys             keyring.Ring
	adapters         map[string]SourceAdapterFactory
	pipelineAdapters map[string]ExternalPipelineAdapterFactory
	testers          map[string]ConnectionTesterFactory
	oauth            map[string]OAuthProvider
	now              func() time.Time
	logger           *zap.Logger
	storageDrivers   *StorageDriverRegistry
	storageSecrets   storageSecrets
	storageMutation  sync.Mutex
}

func New(repo domain.Repository, permissions *appaccess.PermissionResolver, audit AuditRecorder, operations OperationRecorder, keys keyring.Ring) *Service {
	return &Service{repo: repo, permissions: permissions, audit: audit, operations: operations, keys: keys, adapters: map[string]SourceAdapterFactory{}, pipelineAdapters: map[string]ExternalPipelineAdapterFactory{}, testers: map[string]ConnectionTesterFactory{}, oauth: map[string]OAuthProvider{}, now: time.Now}
}

func (s *Service) SetInstrumentation(logger *zap.Logger) { s.logger = logger }

func (s *Service) RegisterSourceAdapter(providerType string, factory SourceAdapterFactory) {
	providerType = strings.ToLower(strings.TrimSpace(providerType))
	if providerType != "" && factory != nil {
		s.adapters[providerType] = factory
	}
}

func (s *Service) RegisterExternalPipelineAdapter(providerType string, factory ExternalPipelineAdapterFactory) {
	providerType = strings.ToLower(strings.TrimSpace(providerType))
	if providerType != "" && factory != nil {
		s.pipelineAdapters[providerType] = factory
	}
}

func (s *Service) RegisterConnectionTester(category, providerType string, factory ConnectionTesterFactory) {
	key := connectionTesterKey(category, providerType)
	if key != "/" && factory != nil {
		s.testers[key] = factory
	}
}

func (s *Service) RegisterOAuthProvider(providerType string, provider OAuthProvider) {
	providerType = strings.ToLower(strings.TrimSpace(providerType))
	if providerType != "" && provider != nil {
		s.oauth[providerType] = provider
	}
}

func (s *Service) List(ctx context.Context, principal domainidentity.Principal, filter domain.Filter) ([]sohaapi.SystemIntegration, error) {
	if err := s.authorize(ctx, principal, appaccess.PermSettingsSystemIntegrationsView); err != nil {
		return nil, err
	}
	items, err := s.repo.List(ctx, normalizeFilter(filter))
	if err != nil {
		return nil, err
	}
	result := make([]sohaapi.SystemIntegration, 0, len(items))
	for _, item := range items {
		result = append(result, publicIntegration(item))
	}
	return result, nil
}

func (s *Service) Get(ctx context.Context, principal domainidentity.Principal, id string) (sohaapi.SystemIntegration, error) {
	if err := s.authorize(ctx, principal, appaccess.PermSettingsSystemIntegrationsView); err != nil {
		return sohaapi.SystemIntegration{}, err
	}
	item, err := s.repo.Get(ctx, strings.TrimSpace(id))
	if err != nil {
		return sohaapi.SystemIntegration{}, err
	}
	return publicIntegration(item), nil
}

func (s *Service) Create(ctx context.Context, principal domainidentity.Principal, request sohaapi.SystemIntegrationCreateRequest) (sohaapi.SystemIntegration, error) {
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermSettingsSystemIntegrationsManage, "create")); err != nil {
		return sohaapi.SystemIntegration{}, err
	}
	s.storageMutation.Lock()
	defer s.storageMutation.Unlock()
	item, credentials, err := s.normalizeCreate(ctx, principal, request)
	if err != nil {
		return sohaapi.SystemIntegration{}, err
	}
	created, err := s.repo.Create(ctx, item, credentials)
	if err != nil {
		return sohaapi.SystemIntegration{}, err
	}
	s.recordMutation(ctx, principal, "settings.system-integration.create", created, "created system integration")
	return publicIntegration(created), nil
}

func (s *Service) Update(ctx context.Context, principal domainidentity.Principal, id string, input domain.UpdateInput) (sohaapi.SystemIntegration, error) {
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermSettingsSystemIntegrationsManage, "update")); err != nil {
		return sohaapi.SystemIntegration{}, err
	}
	s.storageMutation.Lock()
	defer s.storageMutation.Unlock()
	current, err := s.repo.Get(ctx, strings.TrimSpace(id))
	if err != nil {
		return sohaapi.SystemIntegration{}, err
	}
	item, credentials, clearKeys, err := s.normalizeUpdate(ctx, principal, current, input)
	if err != nil {
		return sohaapi.SystemIntegration{}, err
	}
	updated, err := s.repo.Update(ctx, item, input.ExpectedVersion, credentials, clearKeys)
	if err != nil {
		return sohaapi.SystemIntegration{}, err
	}
	s.recordMutation(ctx, principal, "settings.system-integration.update", updated, "updated system integration")
	return publicIntegration(updated), nil
}

func (s *Service) Delete(ctx context.Context, principal domainidentity.Principal, id string) error {
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermSettingsSystemIntegrationsManage, "delete")); err != nil {
		return err
	}
	s.storageMutation.Lock()
	defer s.storageMutation.Unlock()
	item, err := s.repo.Get(ctx, strings.TrimSpace(id))
	if err != nil {
		return err
	}
	if err := s.repo.Delete(ctx, item.ID); err != nil {
		return err
	}
	s.recordMutation(ctx, principal, "settings.system-integration.delete", item, "deleted system integration")
	return nil
}

func (s *Service) Test(ctx context.Context, principal domainidentity.Principal, id string) (sohaapi.SystemIntegrationTestResult, error) {
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermSettingsSystemIntegrationsManage, "test")); err != nil {
		return sohaapi.SystemIntegrationTestResult{}, err
	}
	item, adapter, capabilities, err := s.connectionTester(ctx, principal, strings.TrimSpace(id))
	if err != nil {
		return sohaapi.SystemIntegrationTestResult{}, err
	}
	started := s.now().UTC()
	err = adapter.TestConnection(ctx)
	checkedAt := s.now().UTC()
	result := sohaapi.SystemIntegrationTestResult{IntegrationID: item.ID, CheckedAt: checkedAt, LatencyMs: max(0, checkedAt.Sub(started).Milliseconds()), Capabilities: capabilities}
	if err != nil {
		result.Status = sohaapi.SystemIntegrationTestStatusFailed
		result.Message = "connection test failed"
		_ = s.repo.UpdateHealth(ctx, item.ID, domain.HealthUnhealthy, redactProviderError(err), checkedAt)
		return result, nil
	}
	result.Status = sohaapi.SystemIntegrationTestStatusSucceeded
	_ = s.repo.UpdateHealth(ctx, item.ID, domain.HealthHealthy, "", checkedAt)
	return result, nil
}

func (s *Service) connectionTester(ctx context.Context, principal domainidentity.Principal, id string) (domain.Integration, ConnectionTester, []string, error) {
	item, err := s.repo.Get(ctx, id)
	if err != nil {
		return domain.Integration{}, nil, nil, err
	}
	if item.Category == domain.CategoryStorage && item.ProviderType != domain.ProviderS3 {
		driver, binding, err := s.resolveDriverBinding(ctx, principal, item)
		return item, driverConnectionTest{driver: driver, binding: binding}, []string{"object.get", "object.put", "object.delete", "object.list"}, err
	}
	if factory := s.testers[connectionTesterKey(item.Category, item.ProviderType)]; factory != nil {
		credentials, err := s.decryptCredentials(ctx, item.ID)
		if err != nil {
			return domain.Integration{}, nil, nil, err
		}
		tester, err := factory.Build(item, credentials)
		return item, tester, append([]string(nil), factory.Capabilities()...), err
	}
	if item.Category == domain.CategorySourceControl {
		item, adapter, err := s.sourceAdapter(ctx, id, false)
		return item, adapter, sourceCapabilities(), err
	}
	return domain.Integration{}, nil, nil, fmt.Errorf("%w: integration provider is unsupported", apperrors.ErrUnsupportedOperation)
}

func connectionTesterKey(category, providerType string) string {
	return strings.ToLower(strings.TrimSpace(category)) + "/" + strings.ToLower(strings.TrimSpace(providerType))
}

// ResolveStorageConnection is the internal execution boundary for the active
// software object-store connection. Plaintext credentials must not be persisted.
func (s *Service) ResolveStorageConnection(ctx context.Context, id string, requireEnabled bool) (domain.Integration, map[string]string, error) {
	id = strings.TrimSpace(id)
	var item domain.Integration
	if id == "" {
		enabled := true
		items, err := s.repo.List(ctx, domain.Filter{Category: domain.CategoryStorage, ProviderType: domain.ProviderS3, Enabled: &enabled})
		if err != nil {
			return domain.Integration{}, nil, err
		}
		if len(items) == 0 {
			return domain.Integration{}, nil, fmt.Errorf("%w: no enabled software object storage integration is available", apperrors.ErrServiceUnavailable)
		}
		if len(items) > 1 {
			return domain.Integration{}, nil, fmt.Errorf("%w: storageIntegrationId is required when multiple object storage integrations are enabled", apperrors.ErrInvalidArgument)
		}
		item = items[0]
	} else {
		var err error
		item, err = s.repo.Get(ctx, id)
		if err != nil {
			return domain.Integration{}, nil, err
		}
	}
	if item.Category != domain.CategoryStorage || item.ProviderType != domain.ProviderS3 || requireEnabled && !item.Enabled {
		return domain.Integration{}, nil, fmt.Errorf("%w: software object storage integration is unavailable", apperrors.ErrServiceUnavailable)
	}
	credentials, err := s.decryptCredentials(ctx, item.ID)
	return item, credentials, err
}

func (s *Service) normalizeCreate(ctx context.Context, principal domainidentity.Principal, request sohaapi.SystemIntegrationCreateRequest) (domain.Integration, map[string]string, error) {
	category := strings.ToLower(strings.TrimSpace(string(request.Category)))
	providerType := strings.ToLower(strings.TrimSpace(request.ProviderType))
	name := strings.TrimSpace(request.Name)
	description := strings.TrimSpace(request.Description)
	if name == "" || len(name) > 200 || len(description) > 1000 || !validKey(providerType) || !validCategory(category) {
		return domain.Integration{}, nil, fmt.Errorf("%w: invalid system integration identity", apperrors.ErrInvalidArgument)
	}
	configuration, err := normalizeConfiguration(request.Configuration)
	if err != nil {
		return domain.Integration{}, nil, err
	}
	credentials, err := s.encryptCredentialInputs(request.Credentials)
	if err != nil {
		return domain.Integration{}, nil, err
	}
	now := s.now().UTC()
	item := domain.Integration{ID: uuid.NewString(), Category: category, ProviderType: providerType, Name: name, Description: description, Enabled: request.Enabled, Configuration: configuration, HealthStatus: domain.HealthUnknown, Version: 1, CreatedBy: principal.UserID, UpdatedBy: principal.UserID, CreatedAt: now, UpdatedAt: now}
	if err := s.validateIntegrationProvider(ctx, principal, item, credentialKeySet(credentials)); err != nil {
		return domain.Integration{}, nil, err
	}
	return item, credentials, nil
}

func (s *Service) normalizeUpdate(ctx context.Context, principal domainidentity.Principal, current domain.Integration, input domain.UpdateInput) (domain.Integration, map[string]string, []string, error) {
	if input.ExpectedVersion < 1 {
		return domain.Integration{}, nil, nil, fmt.Errorf("%w: expectedVersion is required", apperrors.ErrInvalidArgument)
	}
	item := current
	if input.Name != nil {
		item.Name = strings.TrimSpace(*input.Name)
	}
	if input.Description != nil {
		item.Description = strings.TrimSpace(*input.Description)
	}
	if input.Enabled != nil {
		item.Enabled = *input.Enabled
	}
	if input.Configuration != nil {
		configuration, err := normalizeConfiguration(*input.Configuration)
		if err != nil {
			return domain.Integration{}, nil, nil, err
		}
		if current.Category == domain.CategoryStorage && !slices.Equal(current.Configuration, configuration) {
			return domain.Integration{}, nil, nil, fmt.Errorf("%w: create a new storage integration to change endpoint or bucket", apperrors.ErrConflict)
		}
		item.Configuration = configuration
	}
	if item.Name == "" || len(item.Name) > 200 || len(item.Description) > 1000 {
		return domain.Integration{}, nil, nil, fmt.Errorf("%w: integration name is required", apperrors.ErrInvalidArgument)
	}
	credentials, err := s.encryptCredentialInputs(input.Credentials)
	if err != nil {
		return domain.Integration{}, nil, nil, err
	}
	clearKeys, err := normalizeKeys(input.ClearCredentialKeys)
	if err != nil {
		return domain.Integration{}, nil, nil, err
	}
	configuredKeys := make(map[string]struct{}, len(current.CredentialKeys)+len(credentials))
	for _, key := range current.CredentialKeys {
		configuredKeys[key] = struct{}{}
	}
	for _, key := range clearKeys {
		delete(configuredKeys, key)
	}
	// Repository updates clear old values before writing replacements. Mirror that
	// ordering so clearing and replacing a credential in one request is valid.
	for key := range credentials {
		configuredKeys[key] = struct{}{}
	}
	if err := s.validateIntegrationProvider(ctx, principal, item, configuredKeys); err != nil {
		return domain.Integration{}, nil, nil, err
	}
	item.UpdatedBy = principal.UserID
	item.UpdatedAt = s.now().UTC()
	return item, credentials, clearKeys, nil
}

func (s *Service) encryptCredentialInputs(inputs []sohaapi.SystemIntegrationCredentialInput) (map[string]string, error) {
	if len(inputs) > 20 {
		return nil, fmt.Errorf("%w: too many system integration credentials", apperrors.ErrInvalidArgument)
	}
	credentials := make(map[string]string, len(inputs))
	for _, input := range inputs {
		key := strings.ToLower(strings.TrimSpace(input.Key))
		value := strings.TrimSpace(input.Value)
		if !validKey(key) || value == "" || len(value) > 16384 {
			return nil, fmt.Errorf("%w: invalid system integration credential", apperrors.ErrInvalidArgument)
		}
		if _, exists := credentials[key]; exists {
			return nil, fmt.Errorf("%w: duplicate credential key %s", apperrors.ErrInvalidArgument, key)
		}
		encrypted, err := secretcrypto.EncryptStringWithKeyring(s.keys, value)
		if err != nil {
			return nil, fmt.Errorf("%w: encrypt system integration credential", apperrors.ErrInvalidArgument)
		}
		credentials[key] = encrypted
	}
	return credentials, nil
}

func (s *Service) sourceAdapter(ctx context.Context, id string, requireEnabled bool) (domain.Integration, SourceAdapter, error) {
	item, credentials, client, err := s.sourceCredentials(ctx, id, requireEnabled)
	if err != nil {
		return domain.Integration{}, nil, err
	}
	factory := s.adapters[item.ProviderType]
	if factory == nil {
		return domain.Integration{}, nil, fmt.Errorf("%w: source provider is unsupported", apperrors.ErrInvalidArgument)
	}
	adapter, err := factory.Build(item, credentials, client)
	if err != nil {
		return domain.Integration{}, nil, err
	}
	return item, adapter, nil
}

// ResolveSourceCredentials is the internal execution-time boundary for source
// credentials. Callers must not persist the returned plaintext values.
func (s *Service) ResolveSourceCredentials(ctx context.Context, id string) (map[string]string, error) {
	_, credentials, client, err := s.sourceCredentials(ctx, strings.TrimSpace(id), true)
	if client != nil {
		client.CloseIdleConnections()
	}
	return credentials, err
}

func (s *Service) sourceCredentials(ctx context.Context, id string, requireEnabled bool) (domain.Integration, map[string]string, *http.Client, error) {
	item, err := s.repo.Get(ctx, id)
	if err != nil {
		return domain.Integration{}, nil, nil, err
	}
	if item.Category != domain.CategorySourceControl || (requireEnabled && !item.Enabled) {
		return domain.Integration{}, nil, nil, fmt.Errorf("%w: source connection is unavailable", apperrors.ErrAccessDenied)
	}
	client, err := sourceConnectionHTTPClient(ctx, item)
	if err != nil {
		return domain.Integration{}, nil, nil, err
	}
	credentials, err := s.decryptCredentials(ctx, item.ID)
	if err != nil {
		return domain.Integration{}, nil, client, err
	}
	item, credentials, err = s.refreshOAuthCredentials(ctx, item, credentials, client)
	if err != nil {
		if client != nil {
			client.CloseIdleConnections()
		}
		return domain.Integration{}, nil, client, err
	}
	return item, credentials, client, nil
}

func (s *Service) decryptCredentials(ctx context.Context, id string) (map[string]string, error) {
	encrypted, err := s.repo.Credentials(ctx, id)
	if err != nil {
		return nil, err
	}
	result := make(map[string]string, len(encrypted))
	for key, value := range encrypted {
		plain, err := secretcrypto.DecryptStringWithKeyring(s.keys, value)
		if err != nil {
			return nil, fmt.Errorf("decrypt system integration credential %s: %w", key, err)
		}
		result[key] = plain
	}
	return result, nil
}

func (s *Service) authorize(ctx context.Context, principal domainidentity.Principal, permission string) error {
	return appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, permission)
}

func (s *Service) recordMutation(ctx context.Context, principal domainidentity.Principal, operationType string, item domain.Integration, summary string) {
	metadata := requestctx.FromContext(ctx)
	if s.audit != nil {
		if err := s.audit.Record(ctx, domainaudit.Entry{ActorID: principal.UserID, ActorName: principal.UserName, Roles: principal.Roles, Teams: principal.Teams, ResourceKind: "SystemIntegration", ResourceName: item.ID, Action: operationType, Result: "success", Summary: summary, RequestPath: metadata.Path, RequestMethod: metadata.Method, RequestID: metadata.RequestID, SourceIP: metadata.SourceIP, CreatedAt: s.now().UTC()}); err != nil {
			s.logRecordFailure(ctx, "audit", operationType, item.ID, err)
		}
	}
	if s.operations != nil {
		if err := s.operations.Record(ctx, operationentry.New(ctx, principal, operationType, map[string]any{"resourceKind": "SystemIntegration", "resourceName": item.ID}, "success", summary, map[string]any{"providerType": item.ProviderType, "category": item.Category})); err != nil {
			s.logRecordFailure(ctx, "operation", operationType, item.ID, err)
		}
	}
}

func (s *Service) logRecordFailure(ctx context.Context, recorder, operationType, resourceName string, err error) {
	if s.logger != nil {
		s.logger.Warn("system integration evidence record failed", append(requestctx.LoggerFields(requestctx.FromContext(ctx)),
			zap.String("recorder", recorder), zap.String("operation_type", operationType),
			zap.String("resource_kind", "SystemIntegration"), zap.String("resource_name", resourceName),
			zap.String("error", redaction.LogText(err.Error(), 2048)),
		)...)
	}
}

func publicIntegration(item domain.Integration) sohaapi.SystemIntegration {
	credentialKeys := append([]string(nil), item.CredentialKeys...)
	sort.Strings(credentialKeys)
	return sohaapi.SystemIntegration{ID: item.ID, Category: sohaapi.SystemIntegrationCategory(item.Category), ProviderType: item.ProviderType, Name: item.Name, Description: item.Description, Enabled: item.Enabled, Configuration: append([]sohaapi.SystemIntegrationConfigurationField(nil), item.Configuration...), CredentialKeys: credentialKeys, HealthStatus: sohaapi.SystemIntegrationHealthStatus(item.HealthStatus), LastCheckedAt: item.LastCheckedAt, Version: item.Version, CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt}
}

func normalizeFilter(filter domain.Filter) domain.Filter {
	filter.Category = strings.ToLower(strings.TrimSpace(filter.Category))
	filter.ProviderType = strings.ToLower(strings.TrimSpace(filter.ProviderType))
	return filter
}

func normalizeConfiguration(fields []sohaapi.SystemIntegrationConfigurationField) ([]sohaapi.SystemIntegrationConfigurationField, error) {
	if len(fields) > 100 {
		return nil, fmt.Errorf("%w: too many system integration configuration fields", apperrors.ErrInvalidArgument)
	}
	result := make([]sohaapi.SystemIntegrationConfigurationField, 0, len(fields))
	seen := map[string]struct{}{}
	for _, field := range fields {
		key := strings.ToLower(strings.TrimSpace(field.Key))
		if !validKey(key) || len(field.Value) > 8192 {
			return nil, fmt.Errorf("%w: invalid system integration configuration", apperrors.ErrInvalidArgument)
		}
		if _, exists := seen[key]; exists {
			return nil, fmt.Errorf("%w: duplicate configuration key %s", apperrors.ErrInvalidArgument, key)
		}
		seen[key] = struct{}{}
		result = append(result, sohaapi.SystemIntegrationConfigurationField{Key: key, Value: strings.TrimSpace(field.Value)})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Key < result[j].Key })
	return result, nil
}

func normalizeKeys(keys []string) ([]string, error) {
	seen := map[string]struct{}{}
	result := make([]string, 0, len(keys))
	for _, value := range keys {
		key := strings.ToLower(strings.TrimSpace(value))
		if !validKey(key) {
			return nil, fmt.Errorf("%w: invalid credential key", apperrors.ErrInvalidArgument)
		}
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, key)
	}
	return result, nil
}

func validateProviderConfiguration(category, providerType string, enabled bool, fields []sohaapi.SystemIntegrationConfigurationField, credentials map[string]struct{}) error {
	if category == domain.CategoryStorage {
		if providerType != domain.ProviderS3 {
			return fmt.Errorf("%w: storage provider must be s3", apperrors.ErrInvalidArgument)
		}
		return validateS3StorageConfiguration(enabled, fields, credentials)
	}
	if category == domain.CategoryCICD && providerType == domain.ProviderWebhook {
		return validateWebhookPipelineConfiguration(enabled, fields, credentials)
	}
	if category != domain.CategorySourceControl {
		return nil
	}
	config := configurationMap(fields)
	switch providerType {
	case domain.ProviderGitLab:
		baseURL := strings.TrimRight(config["base_url"], "/")
		parsed, err := url.Parse(baseURL)
		if baseURL == "" || err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return fmt.Errorf("%w: gitlab base_url must be an HTTP(S) URL", apperrors.ErrInvalidArgument)
		}
		if _, _, err := sourceGitAllowlist(config); err != nil {
			return err
		}
		if value := config["per_page"]; value != "" {
			parsedValue, err := strconv.Atoi(value)
			if err != nil || parsedValue < 1 || parsedValue > 200 {
				return fmt.Errorf("%w: gitlab per_page must be between 1 and 200", apperrors.ErrInvalidArgument)
			}
		}
		return validateGitLabAuthentication(config, enabled, credentials)
	case domain.ProviderGitHub:
		if baseURL := strings.TrimRight(config["base_url"], "/"); baseURL != "" && !validHTTPURL(baseURL) {
			return fmt.Errorf("%w: github base_url must be an HTTP(S) URL", apperrors.ErrInvalidArgument)
		}
		if _, _, err := sourceGitAllowlist(config); err != nil {
			return err
		}
		if value := config["per_page"]; value != "" {
			parsedValue, err := strconv.Atoi(value)
			if err != nil || parsedValue < 1 || parsedValue > 200 {
				return fmt.Errorf("%w: github per_page must be between 1 and 200", apperrors.ErrInvalidArgument)
			}
		}
		if enabled {
			if _, ok := credentials["token"]; !ok {
				return fmt.Errorf("%w: github token is required when enabled", apperrors.ErrInvalidArgument)
			}
		}
		return nil
	case domain.ProviderGitea:
		baseURL := strings.TrimRight(config["base_url"], "/")
		if baseURL == "" || !validHTTPURL(baseURL) {
			return fmt.Errorf("%w: gitea base_url must be an HTTP(S) URL", apperrors.ErrInvalidArgument)
		}
		if _, _, err := sourceGitAllowlist(config); err != nil {
			return err
		}
		if value := config["per_page"]; value != "" {
			parsedValue, err := strconv.Atoi(value)
			if err != nil || parsedValue < 1 || parsedValue > 200 {
				return fmt.Errorf("%w: gitea per_page must be between 1 and 200", apperrors.ErrInvalidArgument)
			}
		}
		if enabled {
			if _, ok := credentials["token"]; !ok {
				return fmt.Errorf("%w: gitea token is required when enabled", apperrors.ErrInvalidArgument)
			}
		}
		return nil
	default:
		return nil
	}
}

func validateWebhookPipelineConfiguration(enabled bool, fields []sohaapi.SystemIntegrationConfigurationField, credentials map[string]struct{}) error {
	config := configurationMap(fields)
	baseURL := strings.TrimRight(config["base_url"], "/")
	parsed, err := parseSourceGitURL(baseURL)
	if baseURL == "" || err != nil || parsed.Scheme != "https" || parsed.User != nil {
		return fmt.Errorf("%w: webhook pipeline base_url must be an HTTPS URL", apperrors.ErrInvalidArgument)
	}
	if _, _, err := sourceGitAllowlist(config); err != nil {
		return err
	}
	for _, key := range []string{"dispatch_path", "status_path", "cancel_path", "lookup_path"} {
		value := strings.TrimSpace(config[key])
		if value == "" {
			continue
		}
		if !strings.HasPrefix(value, "/") || strings.Contains(value, "..") || len(value) > 256 || strings.ContainsAny(value, "\x00\r\n\\") {
			return fmt.Errorf("%w: invalid webhook pipeline %s", apperrors.ErrInvalidArgument, key)
		}
	}
	if enabled {
		_, hasToken := credentials["token"]
		_, hasSecret := credentials["signing_secret"]
		if !hasToken && !hasSecret {
			return fmt.Errorf("%w: webhook pipeline requires token or signing_secret when enabled", apperrors.ErrInvalidArgument)
		}
	}
	return nil
}

func validateS3StorageConfiguration(enabled bool, fields []sohaapi.SystemIntegrationConfigurationField, credentials map[string]struct{}) error {
	config := configurationMap(fields)
	if err := validateS3ConfigurationKeys(config); err != nil {
		return err
	}
	insecure, err := parseOptionalBool(config["insecure"])
	if err != nil {
		return fmt.Errorf("%w: s3 insecure must be a boolean", apperrors.ErrInvalidArgument)
	}
	allowPrivate, err := parseOptionalBool(config["allow_private"])
	if err != nil {
		return fmt.Errorf("%w: s3 allow_private must be a boolean", apperrors.ErrInvalidArgument)
	}
	if err := validateS3Endpoint(config["endpoint"], insecure, allowPrivate); err != nil {
		return err
	}
	if err := validateS3Location(config); err != nil {
		return err
	}
	pathStyle, err := parseOptionalBool(config["path_style"])
	if err != nil {
		return fmt.Errorf("%w: s3 path_style must be a boolean", apperrors.ErrInvalidArgument)
	}
	bucketEndpoint, err := parseOptionalBool(config["bucket_endpoint"])
	if err != nil {
		return fmt.Errorf("%w: s3 bucket_endpoint must be a boolean", apperrors.ErrInvalidArgument)
	}
	if bucketEndpoint {
		if err := s3endpoint.ValidateBucketEndpoint(config["endpoint"], pathStyle, insecure); err != nil {
			return fmt.Errorf("%w: %w", apperrors.ErrInvalidArgument, err)
		}
	}
	if prefix := strings.Trim(config["prefix"], "/"); strings.Contains(prefix, "..") || len(prefix) > 512 {
		return fmt.Errorf("%w: invalid s3 object prefix", apperrors.ErrInvalidArgument)
	}
	if enabled {
		return validateS3Credentials(credentials)
	}
	return nil
}

func validateS3ConfigurationKeys(config map[string]string) error {
	allowed := map[string]bool{"endpoint": true, "bucket": true, "region": true, "path_style": true, "bucket_endpoint": true, "insecure": true, "allow_private": true, "prefix": true}
	for key := range config {
		if !allowed[key] {
			return fmt.Errorf("%w: unsupported s3 storage configuration key %s", apperrors.ErrInvalidArgument, key)
		}
	}
	return nil
}

func validateS3Endpoint(value string, insecure, allowPrivate bool) error {
	endpoint := strings.TrimRight(value, "/")
	if insecure {
		if endpoint == "" {
			return fmt.Errorf("%w: insecure s3 mode requires an explicit endpoint", apperrors.ErrInvalidArgument)
		}
		if parsed, err := url.Parse(endpoint); err == nil && parsed.Scheme == "https" && !allowPrivate {
			return fmt.Errorf("%w: insecure HTTPS s3 endpoint requires allow_private=true", apperrors.ErrInvalidArgument)
		}
	}
	if endpoint == "" {
		return nil
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return fmt.Errorf("%w: s3 endpoint must be an HTTP(S) base URL", apperrors.ErrInvalidArgument)
	}
	if parsed.Scheme == "http" && !insecure {
		return fmt.Errorf("%w: s3 HTTP endpoint requires insecure=true", apperrors.ErrInvalidArgument)
	}
	if ip := net.ParseIP(parsed.Hostname()); ip != nil && netguard.BlockedOutboundIP(ip) && !allowPrivate {
		return fmt.Errorf("%w: private s3 endpoint requires allow_private=true", apperrors.ErrInvalidArgument)
	}
	return nil
}

func validateS3Location(config map[string]string) error {
	if bucket := strings.TrimSpace(config["bucket"]); bucket == "" || len(bucket) > 255 {
		return fmt.Errorf("%w: s3 bucket is required", apperrors.ErrInvalidArgument)
	}
	if region := strings.TrimSpace(config["region"]); region == "" || len(region) > 128 {
		return fmt.Errorf("%w: s3 region is required", apperrors.ErrInvalidArgument)
	}
	return nil
}

func validateS3Credentials(credentials map[string]struct{}) error {
	for _, key := range []string{"access_key_id", "secret_access_key"} {
		if _, ok := credentials[key]; !ok {
			return fmt.Errorf("%w: s3 %s credential is required when enabled", apperrors.ErrInvalidArgument, key)
		}
	}
	return nil
}

func parseOptionalBool(value string) (bool, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return false, nil
	}
	return strconv.ParseBool(value)
}

func validateGitLabAuthentication(config map[string]string, enabled bool, credentials map[string]struct{}) error {
	switch strings.ToLower(strings.TrimSpace(config["auth_mode"])) {
	case "", gitLabAuthModeToken:
		if enabled {
			if _, ok := credentials["token"]; !ok {
				return fmt.Errorf("%w: gitlab token is required when enabled", apperrors.ErrInvalidArgument)
			}
		}
	case gitLabAuthModeOAuth:
		if strings.TrimSpace(config["client_id"]) == "" {
			return fmt.Errorf("%w: gitlab oauth client_id is required", apperrors.ErrInvalidArgument)
		}
		if !validHTTPURL(config["oauth_redirect_uri"]) {
			return fmt.Errorf("%w: gitlab oauth_redirect_uri must be an HTTP(S) URL", apperrors.ErrInvalidArgument)
		}
		if value := strings.TrimSpace(config["oauth_return_uri"]); value != "" && !validHTTPURL(value) {
			return fmt.Errorf("%w: gitlab oauth_return_uri must be an HTTP(S) URL", apperrors.ErrInvalidArgument)
		}
		if _, ok := credentials["client_secret"]; !ok {
			return fmt.Errorf("%w: gitlab oauth client_secret is required", apperrors.ErrInvalidArgument)
		}
	default:
		return fmt.Errorf("%w: gitlab auth_mode must be access_token or oauth", apperrors.ErrInvalidArgument)
	}
	return nil
}

func validHTTPURL(value string) bool {
	parsed, err := url.Parse(strings.TrimSpace(value))
	return err == nil && parsed.Host != "" && (parsed.Scheme == "http" || parsed.Scheme == "https")
}

func configurationMap(fields []sohaapi.SystemIntegrationConfigurationField) map[string]string {
	result := make(map[string]string, len(fields))
	for _, field := range fields {
		result[field.Key] = field.Value
	}
	return result
}

func credentialKeySet(values map[string]string) map[string]struct{} {
	result := make(map[string]struct{}, len(values))
	for key := range values {
		result[key] = struct{}{}
	}
	return result
}

func validKey(value string) bool {
	return value != "" && len(value) <= 128 && keyPattern.MatchString(value)
}

func validCategory(value string) bool {
	switch value {
	case "identity", "project_management", "source_control", "configuration", "ci_cd", "code_quality", "api_gateway", "monitoring", "messaging", "ai", "cloud", "storage", "other":
		return true
	default:
		return false
	}
}

func sourceCapabilities() []string {
	return []string{"repositories", "branches", "tags", "commits", "files"}
}

func redactProviderError(err error) string {
	if err == nil {
		return ""
	}
	return "connection test failed"
}
