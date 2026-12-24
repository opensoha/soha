package virtualization

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	guest "github.com/opensoha/soha/contracts/agent/guest"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	"github.com/opensoha/soha/internal/application/virtualization/consoleport"
	domainaigateway "github.com/opensoha/soha/internal/domain/aigateway"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainoperation "github.com/opensoha/soha/internal/domain/operation"
	domainsecret "github.com/opensoha/soha/internal/domain/secret"
	domainvirtualization "github.com/opensoha/soha/internal/domain/virtualization"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/idempotency"
	"github.com/opensoha/soha/internal/platform/keyring"
	"github.com/opensoha/soha/internal/platform/operationentry"
	"github.com/opensoha/soha/internal/platform/requestctx"
	"github.com/opensoha/soha/internal/platform/runtimeobs"
	"github.com/opensoha/soha/internal/platform/secretcrypto"
)

const (
	ProviderKubeVirt = "kubevirt"
	ProviderPVE      = "pve"

	TaskKindConnectionTest = "connection_test"
	TaskKindVMCreate       = "vm_create"
	TaskKindVMAction       = "vm_action"
	TaskKindAssetSync      = "asset_sync"
	TaskKindPersonalGuest  = "personal_guest_prepare"

	TaskStatusQueued    = "queued"
	TaskStatusRunning   = "running"
	TaskStatusSucceeded = "completed"
	TaskStatusFailed    = "failed"
	TaskStatusCanceled  = "canceled"
	TaskStatusCanceling = "canceling"
	TaskStatusTimeout   = "callback_timeout"

	defaultTaskMaxRetries     = 1
	defaultTaskTimeoutSeconds = 1800
)

type Adapter interface {
	domainvirtualization.Adapter
	consoleport.Adapter
}

type OperationRecorder interface {
	Record(context.Context, domainoperation.Entry) error
}

type AuditRecorder interface {
	Record(context.Context, domainaudit.Entry) error
}

type Service struct {
	connections                  ConnectionReader
	connectionWriter             ConnectionWriter
	dockerLinks                  DockerLinkRepository
	vms                          VMRepository
	images                       ImageRepository
	flavors                      FlavorRepository
	tasks                        TaskRepository
	capacityPolicies             CapacityPolicyRepository
	taskQueue                    TaskQueueRepository
	taskLogs                     TaskLogRepository
	adapters                     map[string]Adapter
	permissions                  *appaccess.PermissionResolver
	operations                   OperationRecorder
	audit                        AuditRecorder
	credentialKey                string
	credentialKeys               keyring.Ring
	workerInterval               time.Duration
	syncConcurrency              int
	startupSyncEnabled           bool
	workerMu                     sync.Mutex
	workerCancel                 context.CancelFunc
	workerDone                   chan struct{}
	running                      bool
	workerID                     string
	workerPrincipal              domainidentity.Principal
	metrics                      *runtimeobs.Registry
	secretProvider               CredentialProvider
	guestCredentials             GuestCredentialProvider
	ssh                          SSHOptions
	executionPrincipals          ExecutionPrincipalReader
	workerPools                  WorkerPoolRepository
	workerRuntime                *WorkerRuntime
	authorizeWorkerCluster       func(context.Context, domainidentity.Principal, string, bool) error
	authorizeGatewayExecution    func(context.Context, domainidentity.Principal, domainaigateway.ExecutionAuthorization) error
	personalGuestAuthorize       func(context.Context, guest.Binding) error
	personalGuestCheckpoint      func(context.Context, guest.DataPlan, string, guest.DataResult) error
	personalGuestToolsCheckpoint func(context.Context, guest.ToolsPlan) error
	personalRuntimeAuthorize     func(context.Context, guest.RuntimeOperation) error
	personalRuntimeArtifact      string
	personalRuntimeComplete      func(context.Context, guest.RuntimeOperation, guest.RuntimeResult, bool) error
	personalGuestTransaction     func(context.Context, func(context.Context) error) error
}

type ExecutionPrincipalReader interface {
	CurrentExecutionPrincipal(context.Context, string, string) (domainidentity.Principal, error)
}

type Options struct {
	SSH                      SSHOptions
	GuestCredentials         GuestCredentialProvider
	CapacityPolicies         CapacityPolicyRepository
	AuthorizeWorkerCluster   func(context.Context, domainidentity.Principal, string, bool) error
	WorkerPools              WorkerPoolRepository
	WorkerRuntime            *WorkerRuntime
	ExecutionPrincipals      ExecutionPrincipalReader
	CredentialEncryptionKey  string
	CredentialEncryptionKeys keyring.Ring
	StartupSyncEnabled       bool
	WorkerInterval           time.Duration
	SyncConcurrency          int
	CredentialProvider       CredentialProvider
	Audit                    AuditRecorder
}

type CredentialProvider interface {
	ResolveVirtualizationCredential(context.Context, domainvirtualization.Connection) (map[string]any, error)
}

type GuestCredentialProvider interface {
	PinSSHPublicKeys(context.Context, domainidentity.Principal, map[string]string, domainsecret.Target) ([]domainsecret.Reference, []domainsecret.SSHPublicKey, error)
}

type ConnectionInput struct {
	ID                  string         `json:"id,omitempty"`
	Provider            string         `json:"provider"`
	Name                string         `json:"name"`
	Endpoint            string         `json:"endpoint,omitempty"`
	KubernetesClusterID string         `json:"kubernetesClusterId,omitempty"`
	DefaultNamespace    string         `json:"defaultNamespace,omitempty"`
	Enabled             *bool          `json:"enabled,omitempty"`
	VerifyTLS           *bool          `json:"verifyTls,omitempty"`
	Credential          map[string]any `json:"credential,omitempty"`
	Config              map[string]any `json:"config,omitempty"`
	Region              string         `json:"region,omitempty"`
	Description         string         `json:"description,omitempty"`
}

type CreateVMInput struct {
	GuestAccess       *sohaapi.VirtualMachineGuestAccessInput `json:"guestAccess,omitempty"`
	RequireCapacity   bool                                    `json:"requireCapacity,omitempty"`
	ConnectionID      string                                  `json:"connectionId"`
	Name              string                                  `json:"name"`
	Architecture      string                                  `json:"architecture,omitempty"`
	Namespace         string                                  `json:"namespace,omitempty"`
	Node              string                                  `json:"node,omitempty"`
	CPU               int                                     `json:"cpu,omitempty"`
	MemoryMiB         int                                     `json:"memoryMiB,omitempty"`
	BootImageID       string                                  `json:"bootImageId,omitempty"`
	ImageID           string                                  `json:"imageId,omitempty"`
	SourceMode        string                                  `json:"sourceMode,omitempty"`
	SourceID          string                                  `json:"sourceId,omitempty"`
	FlavorID          string                                  `json:"flavorId,omitempty"`
	DiskGiB           int                                     `json:"diskGiB,omitempty"`
	Network           string                                  `json:"network,omitempty"`
	CloudInit         string                                  `json:"cloudInit,omitempty"`
	StartAfterCreate  bool                                    `json:"startAfterCreate,omitempty"`
	TemplateID        string                                  `json:"templateId,omitempty"`
	ProviderParams    map[string]any                          `json:"providerParams,omitempty"`
	ProviderExtraJSON map[string]any
	Disks             []domainvirtualization.AdapterDiskChange    `json:"disks,omitempty"`
	Networks          []domainvirtualization.AdapterNetworkChange `json:"networks,omitempty"`
	IdempotencyKey    string                                      `json:"-"`
}

type DeleteConnectionOptions struct {
	Force bool `json:"force,omitempty"`
}

type VMActionInput struct {
	Action          string                                      `json:"action"`
	Config          map[string]any                              `json:"config,omitempty"`
	CPU             int                                         `json:"cpu,omitempty"`
	MemoryMiB       int                                         `json:"memoryMiB,omitempty"`
	DiskGiB         int                                         `json:"diskGiB,omitempty"`
	RequireCapacity bool                                        `json:"requireCapacity,omitempty"`
	Disks           []domainvirtualization.AdapterDiskChange    `json:"disks,omitempty"`
	Networks        []domainvirtualization.AdapterNetworkChange `json:"networks,omitempty"`
	IdempotencyKey  string                                      `json:"-"`
}

type OperationMutationInput struct {
	IdempotencyKey string
	Reason         string
}

type ImageInput struct {
	ID           string         `json:"id,omitempty"`
	Provider     string         `json:"provider,omitempty"`
	ConnectionID string         `json:"connectionId"`
	ExternalID   string         `json:"externalId,omitempty"`
	Name         string         `json:"name"`
	Status       string         `json:"status,omitempty"`
	Description  string         `json:"description,omitempty"`
	OSType       string         `json:"osType,omitempty"`
	Architecture string         `json:"architecture,omitempty"`
	SizeBytes    int64          `json:"sizeBytes,omitempty"`
	SizeGiB      int64          `json:"sizeGiB,omitempty"`
	SourceKind   string         `json:"sourceKind,omitempty"`
	SourceRef    string         `json:"sourceRef,omitempty"`
	Namespace    string         `json:"namespace,omitempty"`
	StorageClass string         `json:"storageClass,omitempty"`
	URL          string         `json:"url,omitempty"`
	Config       map[string]any `json:"config,omitempty"`
}

type FlavorInput struct {
	ID           string         `json:"id,omitempty"`
	Provider     string         `json:"provider,omitempty"`
	ConnectionID string         `json:"connectionId,omitempty"`
	ExternalID   string         `json:"externalId,omitempty"`
	Name         string         `json:"name"`
	Description  string         `json:"description,omitempty"`
	CPUCores     int            `json:"cpuCores,omitempty"`
	CPU          int            `json:"cpu,omitempty"`
	MemoryMB     int            `json:"memoryMb,omitempty"`
	MemoryMiB    int            `json:"memoryMiB,omitempty"`
	DiskGB       int            `json:"diskGb,omitempty"`
	DiskGiB      int            `json:"diskGiB,omitempty"`
	Enabled      *bool          `json:"enabled,omitempty"`
	Config       map[string]any `json:"config,omitempty"`
}

type VMDetail struct {
	VM         domainvirtualization.VM          `json:"vm"`
	Connection *domainvirtualization.Connection `json:"connection,omitempty"`
	Image      *domainvirtualization.Image      `json:"image,omitempty"`
	Flavor     *domainvirtualization.Flavor     `json:"flavor,omitempty"`
	Operations []OperationWithLogs              `json:"operations"`
	Logs       []domainvirtualization.TaskLog   `json:"logs"`
}

type OperationWithLogs struct {
	Task domainvirtualization.Task      `json:"task"`
	Logs []domainvirtualization.TaskLog `json:"logs,omitempty"`
}

type ConnectionHealthStats struct {
	Total       int `json:"total"`
	Healthy     int `json:"healthy"`
	Degraded    int `json:"degraded"`
	Unavailable int `json:"unavailable"`
}

func New(deps Dependencies, adapters map[string]Adapter, permissions *appaccess.PermissionResolver, operations OperationRecorder, opts Options) (*Service, error) {
	if err := deps.validate(); err != nil {
		return nil, err
	}
	normalized := make(map[string]Adapter, len(adapters))
	for provider, adapter := range adapters {
		if adapter != nil {
			normalized[normalizeProvider(provider)] = adapter
		}
	}
	interval := opts.WorkerInterval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	syncConcurrency := opts.SyncConcurrency
	if syncConcurrency <= 0 {
		syncConcurrency = 1
	}
	return &Service{
		ssh:                    opts.SSH,
		guestCredentials:       opts.GuestCredentials,
		capacityPolicies:       opts.CapacityPolicies,
		connections:            deps.Connections,
		executionPrincipals:    opts.ExecutionPrincipals,
		workerPools:            opts.WorkerPools,
		workerRuntime:          opts.WorkerRuntime,
		authorizeWorkerCluster: opts.AuthorizeWorkerCluster,
		connectionWriter:       deps.ConnectionWriter,
		dockerLinks:            deps.DockerLinks,
		vms:                    deps.VMs,
		images:                 deps.Images,
		flavors:                deps.Flavors,
		tasks:                  deps.Tasks,
		taskQueue:              deps.TaskQueue,
		taskLogs:               deps.TaskLogs,
		adapters:               normalized,
		permissions:            permissions,
		operations:             operations,
		audit:                  opts.Audit,
		credentialKey:          strings.TrimSpace(opts.CredentialEncryptionKey),
		credentialKeys:         opts.CredentialEncryptionKeys,
		workerInterval:         interval,
		syncConcurrency:        syncConcurrency,
		startupSyncEnabled:     opts.StartupSyncEnabled,
		secretProvider:         opts.CredentialProvider,
		workerID:               "virtualization-worker-" + uuid.NewString(),
		workerPrincipal: domainidentity.Principal{
			UserID:   "system",
			UserName: "System",
			Roles:    []string{"admin"},
		},
	}, nil
}

func MustNew(deps Dependencies, adapters map[string]Adapter, permissions *appaccess.PermissionResolver, operations OperationRecorder, opts Options) *Service {
	service, err := New(deps, adapters, permissions, operations, opts)
	if err != nil {
		panic(err)
	}
	return service
}

func (s *Service) SetInstrumentation(metrics *runtimeobs.Registry) {
	s.metrics = metrics
}

func (s *Service) ListConnections(ctx context.Context, principal domainidentity.Principal, filter domainvirtualization.ConnectionFilter) ([]domainvirtualization.Connection, error) {
	if err := s.authorize(ctx, principal, appaccess.PermVirtualizationClustersView); err != nil {
		return nil, err
	}
	items, err := s.connections.ListConnections(ctx, filter)
	if err != nil {
		return nil, err
	}
	return s.decorateConnections(sanitizeConnections(items)), nil
}

func (s *Service) ListConnectionsPage(ctx context.Context, principal domainidentity.Principal, filter domainvirtualization.ConnectionFilter) (domainvirtualization.Page[domainvirtualization.Connection], error) {
	if err := s.authorize(ctx, principal, appaccess.PermVirtualizationClustersView); err != nil {
		return domainvirtualization.Page[domainvirtualization.Connection]{}, err
	}
	filter.Page, filter.PageSize = normalizedPageRequest(filter.Page, filter.PageSize, filter.Limit)
	items, err := s.connections.ListConnections(ctx, filter)
	if err != nil {
		return domainvirtualization.Page[domainvirtualization.Connection]{}, err
	}
	total, err := s.connections.CountConnections(ctx, filter)
	if err != nil {
		return domainvirtualization.Page[domainvirtualization.Connection]{}, err
	}
	return pageOf(s.decorateConnections(sanitizeConnections(items)), total, filter.Page, filter.PageSize), nil
}

func (s *Service) decorateConnections(items []domainvirtualization.Connection) []domainvirtualization.Connection {
	for index := range items {
		if provider, ok := s.adapters[normalizeProvider(items[index].Provider)].(domainvirtualization.VMCapabilityProvider); ok {
			items[index].Capabilities = provider.VMCapabilities()
		}
	}
	return items
}

func (s *Service) CreateConnection(ctx context.Context, principal domainidentity.Principal, input ConnectionInput) (_ domainvirtualization.Connection, retErr error) {
	defer func() {
		s.recordMutationFailure(ctx, principal, "virtualization.connection.create", input.ID, input.Name, retErr, nil)
	}()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermVirtualizationClustersManage, "create")); err != nil {
		return domainvirtualization.Connection{}, err
	}
	repoInput, err := s.connectionInput(input, nil)
	if err != nil {
		return domainvirtualization.Connection{}, err
	}
	item, err := s.connectionWriter.CreateConnection(ctx, repoInput)
	if err != nil {
		return domainvirtualization.Connection{}, err
	}
	s.recordOperation(ctx, principal, "virtualization.connection.create", item.ID, item.Name, "success", "created virtualization connection", nil)
	return sanitizeConnection(item), nil
}

func (s *Service) UpdateConnection(ctx context.Context, principal domainidentity.Principal, id string, input ConnectionInput) (_ domainvirtualization.Connection, retErr error) {
	defer func() {
		s.recordMutationFailure(ctx, principal, "virtualization.connection.update", id, input.Name, retErr, nil)
	}()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermVirtualizationClustersManage, "update")); err != nil {
		return domainvirtualization.Connection{}, err
	}
	current, err := s.connections.GetConnection(ctx, strings.TrimSpace(id))
	if err != nil {
		return domainvirtualization.Connection{}, mapNotFound(err)
	}
	repoInput, err := s.connectionInput(input, &current)
	if err != nil {
		return domainvirtualization.Connection{}, err
	}
	item, err := s.connectionWriter.UpdateConnection(ctx, id, repoInput)
	if err != nil {
		return domainvirtualization.Connection{}, mapNotFound(err)
	}
	s.recordOperation(ctx, principal, "virtualization.connection.update", item.ID, item.Name, "success", "updated virtualization connection", nil)
	return sanitizeConnection(item), nil
}

func (s *Service) GetConnectionDeleteDependencies(ctx context.Context, principal domainidentity.Principal, id string) (domainvirtualization.ConnectionDeleteDependencies, error) {
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermVirtualizationClustersManage, "delete")); err != nil {
		return domainvirtualization.ConnectionDeleteDependencies{}, err
	}
	current, err := s.connections.GetConnection(ctx, strings.TrimSpace(id))
	if err != nil {
		return domainvirtualization.ConnectionDeleteDependencies{}, mapNotFound(err)
	}
	deps, err := s.connectionDeleteDependencies(ctx, current)
	if err != nil {
		return domainvirtualization.ConnectionDeleteDependencies{}, err
	}
	deps.Connection = sanitizeConnection(deps.Connection)
	return deps, nil
}

func (s *Service) DeleteConnection(ctx context.Context, principal domainidentity.Principal, id string, opts DeleteConnectionOptions) (retErr error) {
	defer func() {
		s.recordMutationFailure(ctx, principal, "virtualization.connection.delete", id, id, retErr, map[string]any{"force": opts.Force})
	}()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermVirtualizationClustersManage, "delete")); err != nil {
		return err
	}
	current, err := s.connections.GetConnection(ctx, strings.TrimSpace(id))
	if err != nil {
		return mapNotFound(err)
	}
	deps, err := s.connectionDeleteDependencies(ctx, current)
	if err != nil {
		return err
	}
	if !opts.Force && deps.ForceRequired {
		return fmt.Errorf("%w: virtualization connection %q has dependent resources; review delete dependencies before confirming force delete", apperrors.ErrInvalidArgument, current.Name)
	}
	if opts.Force && deps.PendingTaskCount > 0 {
		return fmt.Errorf("%w: virtualization connection %q has queued or running tasks and cannot be force deleted", apperrors.ErrInvalidArgument, current.Name)
	}
	if opts.Force {
		if err := s.snapshotConnectionDeleteTasks(ctx, current, principal); err != nil {
			return err
		}
		if err := s.dockerLinks.MarkDockerHostsUnavailableByConnection(ctx, current.ID); err != nil {
			return err
		}
	}
	if err := s.connectionWriter.DeleteConnection(ctx, current.ID); err != nil {
		return mapNotFound(err)
	}
	s.recordOperation(ctx, principal, "virtualization.connection.delete", current.ID, firstNonEmpty(current.Name, current.ID), "success", "deleted virtualization connection", map[string]any{
		"force":                opts.Force,
		"vmCount":              deps.VMCount,
		"imageCount":           deps.ImageCount,
		"flavorCount":          deps.FlavorCount,
		"taskCount":            deps.TaskCount,
		"dockerHostCount":      deps.DockerHostCount,
		"taskSnapshotsWritten": opts.Force,
	})
	return nil
}

func (s *Service) TestConnection(ctx context.Context, principal domainidentity.Principal, id string) (_ sohaapi.ConnectionCheckResult, retErr error) {
	defer func() { s.recordMutationFailure(ctx, principal, "virtualization.connection.test", id, id, retErr, nil) }()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermVirtualizationClustersManage, "test")); err != nil {
		return sohaapi.ConnectionCheckResult{}, err
	}
	connection, err := s.connections.GetConnection(ctx, strings.TrimSpace(id))
	if err != nil {
		return sohaapi.ConnectionCheckResult{}, mapNotFound(err)
	}
	adapterConnection, err := s.adapterConnection(ctx, connection)
	if err != nil {
		return sohaapi.ConnectionCheckResult{}, err
	}
	adapter, err := s.adapterFor(connection.Provider)
	if err != nil {
		return sohaapi.ConnectionCheckResult{}, err
	}
	probe, err := adapter.TestConnection(ctx, adapterConnection)
	result := sohaapi.ConnectionCheckResult{
		Healthy:    probe.Healthy && err == nil,
		Status:     probe.Status,
		Message:    probe.Message,
		Reason:     probe.Reason,
		NextAction: probe.NextAction,
		HTTPStatus: probe.HTTPStatus,
		CheckedAt:  time.Now().UTC(),
	}
	status := TaskStatusSucceeded
	if !result.Healthy {
		status = TaskStatusFailed
	}
	result.Status = firstNonEmpty(result.Status, status)
	if err != nil {
		result.Status = "unavailable"
		result.Message = err.Error()
	}
	health := map[string]any{
		"status":     result.Status,
		"healthy":    result.Healthy,
		"message":    result.Message,
		"reason":     result.Reason,
		"nextAction": result.NextAction,
		"httpStatus": result.HTTPStatus,
		"checkedAt":  result.CheckedAt.Format(time.RFC3339),
	}
	if _, err := s.connectionWriter.UpdateConnectionHealth(ctx, connection.ID, health, nil); err != nil {
		return sohaapi.ConnectionCheckResult{}, err
	}
	s.recordOperation(ctx, principal, "virtualization.connection.test", connection.ID, connection.Name, status, "tested virtualization connection", health)
	return result, nil
}

func (s *Service) SyncConnection(ctx context.Context, principal domainidentity.Principal, id string) (_ domainvirtualization.Task, retErr error) {
	return s.SyncConnectionIdempotent(ctx, principal, id, "")
}

func (s *Service) SyncConnectionIdempotent(ctx context.Context, principal domainidentity.Principal, id, idempotencyKey string) (_ domainvirtualization.Task, retErr error) {
	defer func() { s.recordMutationFailure(ctx, principal, "virtualization.sync.enqueue", id, id, retErr, nil) }()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermVirtualizationSyncManage, "sync")); err != nil {
		return domainvirtualization.Task{}, err
	}
	connection, err := s.connections.GetConnection(ctx, strings.TrimSpace(id))
	if err != nil {
		return domainvirtualization.Task{}, mapNotFound(err)
	}
	task, err := s.enqueueSyncTaskIdempotently(ctx, principal, connection, map[string]any{"source": "manual"}, idempotencyKey)
	if err != nil {
		return domainvirtualization.Task{}, err
	}
	s.recordOperation(ctx, principal, "virtualization.sync.enqueue", connection.ID, connection.Name, "success", "enqueued virtualization asset sync", map[string]any{"taskId": task.ID})
	return domainvirtualization.WithOperationState(task, time.Now().UTC()), nil
}

func (s *Service) SyncAll(ctx context.Context, principal domainidentity.Principal) (_ domainvirtualization.Task, retErr error) {
	defer func() {
		s.recordMutationFailure(ctx, principal, "virtualization.sync.global", "", "all connections", retErr, nil)
	}()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermVirtualizationSyncManage, "sync")); err != nil {
		return domainvirtualization.Task{}, err
	}
	tasks, err := s.enqueueStartupSync(ctx, principal, map[string]any{"source": "manual_global"})
	if err != nil {
		return domainvirtualization.Task{}, err
	}
	if len(tasks) == 0 {
		return domainvirtualization.Task{}, fmt.Errorf("%w: no enabled virtualization connections to sync", apperrors.ErrInvalidArgument)
	}
	s.recordOperation(ctx, principal, "virtualization.sync.global", "", "all connections", "success", "enqueued global virtualization asset sync", map[string]any{"taskCount": len(tasks)})
	return domainvirtualization.WithOperationState(tasks[0], time.Now().UTC()), nil
}

func (s *Service) ListVMs(ctx context.Context, principal domainidentity.Principal, filter domainvirtualization.VMFilter) ([]domainvirtualization.VM, error) {
	if err := s.authorize(ctx, principal, appaccess.PermVirtualizationVMsView); err != nil {
		return nil, err
	}
	items, err := s.vms.ListVMs(ctx, filter)
	if err != nil {
		return nil, err
	}
	return s.decorateVMs(ctx, principal, items)
}

func (s *Service) ListVMsPage(ctx context.Context, principal domainidentity.Principal, filter domainvirtualization.VMFilter) (domainvirtualization.Page[domainvirtualization.VM], error) {
	if err := s.authorize(ctx, principal, appaccess.PermVirtualizationVMsView); err != nil {
		return domainvirtualization.Page[domainvirtualization.VM]{}, err
	}
	filter.Page, filter.PageSize = normalizedPageRequest(filter.Page, filter.PageSize, filter.Limit)
	items, err := s.vms.ListVMs(ctx, filter)
	if err != nil {
		return domainvirtualization.Page[domainvirtualization.VM]{}, err
	}
	total, err := s.vms.CountVMs(ctx, filter)
	if err != nil {
		return domainvirtualization.Page[domainvirtualization.VM]{}, err
	}
	items, err = s.decorateVMs(ctx, principal, items)
	if err != nil {
		return domainvirtualization.Page[domainvirtualization.VM]{}, err
	}
	return pageOf(items, total, filter.Page, filter.PageSize), nil
}

func (s *Service) GetVM(ctx context.Context, principal domainidentity.Principal, id string) (domainvirtualization.VM, error) {
	if err := s.authorize(ctx, principal, appaccess.PermVirtualizationVMsView); err != nil {
		return domainvirtualization.VM{}, err
	}
	item, err := s.vms.GetVM(ctx, strings.TrimSpace(id))
	if err != nil {
		return domainvirtualization.VM{}, mapNotFound(err)
	}
	if err := domainvirtualization.CheckScope(ctx, map[string]string{
		"vmId":                       item.ID,
		"virtualizationConnectionId": item.ConnectionID,
		"namespace":                  item.Namespace,
	}); err != nil {
		return domainvirtualization.VM{}, err
	}
	permissionKeys, err := appaccess.RuntimePermissionKeys(ctx, s.permissions, principal)
	if err != nil {
		return domainvirtualization.VM{}, err
	}
	return s.decorateVM(item, permissionKeys), nil
}

func (s *Service) decorateVM(vm domainvirtualization.VM, permissionKeys []string) domainvirtualization.VM {
	if provider, ok := s.adapters[normalizeProvider(vm.Provider)].(domainvirtualization.VMCapabilityProvider); ok {
		vm.Capabilities = provider.VMCapabilities()
	}
	vm.AllowedActions = vmAllowedActions(vm, permissionKeys)
	return vm
}

func (s *Service) decorateVMs(ctx context.Context, principal domainidentity.Principal, items []domainvirtualization.VM) ([]domainvirtualization.VM, error) {
	permissionKeys, err := appaccess.RuntimePermissionKeys(ctx, s.permissions, principal)
	if err != nil {
		return nil, err
	}
	for index := range items {
		items[index] = s.decorateVM(items[index], permissionKeys)
	}
	return items, nil
}

func vmAllowedActions(vm domainvirtualization.VM, permissionKeys []string) []string {
	if strings.EqualFold(strings.TrimSpace(vm.Status), "deleted") {
		return nil
	}
	actions := make([]string, 0, 6)
	if slices.Contains(permissionKeys, appaccess.PermVirtualizationVMsPower) {
		switch strings.ToLower(firstNonEmpty(vm.PowerState, vm.Status)) {
		case "running", "started", "on":
			actions = append(actions, "stop", "restart", "shutdown")
		case "stopped", "halted", "off":
			actions = append(actions, "start")
		default:
			actions = append(actions, "start", "stop", "restart", "shutdown")
		}
	}
	if slices.Contains(permissionKeys, appaccess.PermVirtualizationVMsResize) && len(vm.Capabilities) > 0 {
		actions = append(actions, "resize")
	}
	if slices.Contains(permissionKeys, appaccess.PermVirtualizationVMsDelete) {
		actions = append(actions, "delete")
	}
	return actions
}

func (s *Service) GetVMDetail(ctx context.Context, principal domainidentity.Principal, id string) (VMDetail, error) {
	vm, err := s.GetVM(ctx, principal, id)
	if err != nil {
		return VMDetail{}, err
	}
	permissionKeys, err := appaccess.RuntimePermissionKeys(ctx, s.permissions, principal)
	if err != nil {
		return VMDetail{}, err
	}
	detail := VMDetail{VM: vm}
	if slices.Contains(permissionKeys, appaccess.PermVirtualizationClustersView) {
		connection, err := s.connections.GetConnection(ctx, vm.ConnectionID)
		if err == nil {
			sanitized := sanitizeConnection(connection)
			detail.Connection = &sanitized
		}
	}
	if slices.Contains(permissionKeys, appaccess.PermVirtualizationImagesView) && vm.ImageID != "" {
		if image, err := s.images.GetImage(ctx, vm.ImageID); err == nil {
			detail.Image = &image
		}
	}
	if slices.Contains(permissionKeys, appaccess.PermVirtualizationFlavorsView) && vm.FlavorID != "" {
		if flavor, err := s.flavors.GetFlavor(ctx, vm.FlavorID); err == nil {
			detail.Flavor = &flavor
		}
	}
	if !slices.Contains(permissionKeys, appaccess.PermVirtualizationOperationsView) {
		return detail, nil
	}
	tasks, err := s.tasks.ListTasks(ctx, domainvirtualization.TaskFilter{VMID: vm.ID, Limit: 20})
	if err != nil {
		return VMDetail{}, err
	}
	tasks = domainvirtualization.WithOperationStates(tasks, time.Now().UTC())
	const maxDetailTaskLogs = 5
	detail.Operations = make([]OperationWithLogs, 0, len(tasks))
	for index, task := range tasks {
		var logs []domainvirtualization.TaskLog
		if index < maxDetailTaskLogs {
			logs, _ = s.taskLogs.ListTaskLogs(ctx, task.ID, 100)
		}
		detail.Operations = append(detail.Operations, OperationWithLogs{Task: task, Logs: logs})
		if index == 0 {
			detail.Logs = logs
		}
	}
	return detail, nil
}

func (s *Service) ListVMDevices(ctx context.Context, principal domainidentity.Principal, id string) ([]domainvirtualization.VMDevice, error) {
	vm, err := s.GetVM(ctx, principal, id)
	if err != nil {
		return nil, err
	}
	connection, err := s.connections.GetConnection(ctx, vm.ConnectionID)
	if err != nil {
		return nil, err
	}
	scope := connectionCapabilityScope(connection, vm.Namespace)
	scope["vmId"] = vm.ID
	if err := domainvirtualization.CheckScope(ctx, scope); err != nil {
		return nil, err
	}
	adapter, adapterConnection, err := s.adapterForConnection(ctx, connection)
	if err != nil {
		return nil, err
	}
	provider, ok := adapter.(domainvirtualization.VMDeviceProvider)
	if !ok {
		return nil, domainvirtualization.ErrUnsupported
	}
	return provider.ListVMDevices(ctx, adapterConnection, domainvirtualization.AdapterVM{ID: firstNonEmpty(vm.ExternalID, vm.ID), Name: vm.Name, Namespace: vm.Namespace, Node: vm.NodeName, Status: vm.Status})
}

type preparedVMCreate struct {
	guestSourceProof domainvirtualization.VMIdentity
	guestPublicKeys  []domainsecret.SSHPublicKey
	input            CreateVMInput
	connection       domainvirtualization.Connection
	image            domainvirtualization.Image
	imageID          string
	sourceRef        string
}

func (s *Service) PlanVMCreate(ctx context.Context, principal domainidentity.Principal, input CreateVMInput) (domainoperation.Plan, error) {
	if err := s.authorize(ctx, principal, appaccess.PermVirtualizationVMsView); err != nil {
		return domainoperation.Plan{}, err
	}
	if strings.TrimSpace(input.FlavorID) != "" {
		if err := s.authorize(ctx, principal, appaccess.PermVirtualizationFlavorsView); err != nil {
			return domainoperation.Plan{}, err
		}
	}
	if strings.TrimSpace(firstNonEmpty(input.ImageID, input.BootImageID)) != "" {
		if err := s.authorize(ctx, principal, appaccess.PermVirtualizationImagesView); err != nil {
			return domainoperation.Plan{}, err
		}
	}
	prepared, err := s.prepareVMCreate(ctx, input)
	if err != nil {
		return domainoperation.Plan{}, err
	}
	if err := domainvirtualization.CheckScope(ctx, connectionCapabilityScope(prepared.connection, prepared.input.Namespace)); err != nil {
		return domainoperation.Plan{}, err
	}
	if _, _, err := s.prepareGuestBootstrap(ctx, principal, &prepared); err != nil {
		return domainoperation.Plan{}, err
	}
	_, inputHash, err := idempotency.Derive("virtualization.vm.create.plan", "", "plan", prepared.input)
	if err != nil {
		return domainoperation.Plan{}, fmt.Errorf("hash virtual machine create plan: %w", err)
	}
	warnings := []string{}
	if prepared.input.CPU == 0 || prepared.input.MemoryMiB == 0 || prepared.input.DiskGiB == 0 {
		warnings = append(warnings, "provider defaults will be used for unspecified compute resources")
	}
	changes := []domainoperation.PlanChange{{
		Action: "create", Resource: "virtualization.vm",
		Summary: fmt.Sprintf("create %s on %s", prepared.input.Name, prepared.connection.ID),
	}}
	if strings.TrimSpace(prepared.input.CloudInit) != "" || prepared.input.GuestAccess != nil {
		changes = append(changes, domainoperation.PlanChange{
			Action: "configure", Resource: "virtualization.vm.cloud-init",
			Summary: "apply redacted cloud-init bootstrap content", SensitiveValuesRedacted: true,
		})
	}
	return domainoperation.Plan{
		Capability: "virtualization.vms.create.trigger", Target: prepared.connection.ID + "/" + prepared.input.Name,
		Ready: true, RiskLevel: "execute", RequiresApproval: true, InputHash: inputHash,
		Changes: changes, Warnings: warnings,
	}, nil
}

func (s *Service) CreateVM(ctx context.Context, principal domainidentity.Principal, input CreateVMInput) (_ domainvirtualization.Task, retErr error) {
	return s.createVM(ctx, principal, input, nil)
}

func (s *Service) createVM(ctx context.Context, principal domainidentity.Principal, input CreateVMInput, worker *workerCreation) (_ domainvirtualization.Task, retErr error) {
	defer func() {
		s.recordMutationFailure(ctx, principal, "virtualization.vm.create.enqueue", input.ConnectionID, input.Name, retErr, nil)
	}()
	if err := s.authorize(ctx, principal, appaccess.PermVirtualizationVMsCreate); err != nil {
		return domainvirtualization.Task{}, err
	}
	prepared, err := s.prepareVMCreate(ctx, input)
	if err != nil {
		return domainvirtualization.Task{}, err
	}
	scope := connectionCapabilityScope(prepared.connection, prepared.input.Namespace)
	if worker != nil {
		if worker.pool.Identity.ConnectionIdentity != vmCreateConnectionIdentity(prepared.connection) {
			return domainvirtualization.Task{}, apperrors.ErrConflict
		}
		scope = workerPoolScope(worker.pool)
	}
	if err := domainvirtualization.CheckScope(ctx, scope); err != nil {
		return domainvirtualization.Task{}, err
	}
	input = prepared.input
	connection, imageID, image, sourceRef := prepared.connection, prepared.imageID, prepared.image, prepared.sourceRef
	bootstrap, guestRefs, err := s.prepareGuestBootstrap(ctx, principal, &prepared)
	if err != nil {
		return domainvirtualization.Task{}, err
	}
	payload := map[string]any{
		"providerConnectionIdentity": vmCreateConnectionIdentity(connection),
		"providerSourceId":           domainvirtualization.CapacitySourceID(domainvirtualization.AdapterConnection{Provider: connection.Provider, Endpoint: connection.Endpoint, ClusterID: connection.KubernetesClusterID, Options: connection.Config}),
		"providerIdentityDynamic":    connection.Provider == ProviderPVE && firstNonEmpty(stringValue(input.ProviderParams, "vmid"), stringValue(connection.Config, "vmid"), stringValue(connection.Config, "nextVmid")) == "",
		"requireCapacity":            input.RequireCapacity,
		"creationVersion":            2,
		"name":                       input.Name,
		"architecture":               input.Architecture,
		"namespace":                  input.Namespace,
		"node":                       input.Node,
		"flavorId":                   input.FlavorID,
		"cpu":                        input.CPU,
		"memoryMiB":                  input.MemoryMiB,
		"bootImageId":                input.BootImageID,
		"imageId":                    imageID,
		"sourceMode":                 firstNonEmpty(input.SourceMode, sourceModeForProvider(connection.Provider, input.TemplateID, image)),
		"sourceId":                   firstNonEmpty(sourceRef, strings.TrimSpace(input.SourceID)),
		"diskGiB":                    input.DiskGiB,
		"network":                    input.Network,
		"startAfterCreate":           input.StartAfterCreate,
		"templateId":                 input.TemplateID,
		"providerParams":             input.ProviderParams,
		"providerExtra":              input.ProviderExtraJSON,
		"disks":                      input.Disks,
		"networks":                   input.Networks,
	}
	if input.GuestAccess != nil {
		payload["guestAccess"], payload["guestPublicKeyRefs"], payload["guestSourceProof"] = input.GuestAccess, guestRefs, prepared.guestSourceProof
		payload["guestPublicKeys"] = prepared.guestPublicKeys
		if connection.Provider == ProviderPVE {
			payload["providerGenerationRequired"] = true
		}
	}
	if err := s.sealVMBootstrap(payload, bootstrap); err != nil {
		return domainvirtualization.Task{}, err
	}
	task := domainvirtualization.Task{
		Provider: connection.Provider, ConnectionID: connection.ID, TaskKind: TaskKindVMCreate,
		Status: TaskStatusQueued, RequestedBy: principal.UserID, MaxRetries: defaultTaskMaxRetries,
		TimeoutSeconds: defaultTaskTimeoutSeconds, Payload: payload,
	}
	if worker != nil {
		task, err = s.saveWorkerCreation(ctx, principal, task, *worker)
	} else {
		task, err = s.createTaskIdempotently(ctx, "virtualization.vm.create", principal, input.IdempotencyKey, input, task)
	}
	if err != nil {
		return domainvirtualization.Task{}, err
	}
	s.recordOperation(ctx, principal, "virtualization.vm.create.enqueue", connection.ID, input.Name, "success", "enqueued virtual machine creation", map[string]any{"taskId": task.ID})
	return domainvirtualization.WithOperationState(task, time.Now().UTC()), nil
}

func (s *Service) prepareVMCreate(ctx context.Context, input CreateVMInput) (preparedVMCreate, error) {
	for _, disk := range input.Disks {
		if !disk.ValidSerial() {
			return preparedVMCreate{}, fmt.Errorf("%w: serial requires a new disk and 1–20 safe ASCII characters", apperrors.ErrInvalidArgument)
		}
	}
	connection, err := s.connections.GetConnection(ctx, strings.TrimSpace(input.ConnectionID))
	if err != nil {
		return preparedVMCreate{}, mapNotFound(err)
	}
	if strings.TrimSpace(input.Name) == "" {
		return preparedVMCreate{}, fmt.Errorf("%w: vm name is required", apperrors.ErrInvalidArgument)
	}
	architecture, err := normalizeArchitecture(input.Architecture)
	if err != nil {
		return preparedVMCreate{}, err
	}
	input.Architecture = architecture
	input.ConnectionID, input.Name = connection.ID, strings.TrimSpace(input.Name)
	if connection.Provider == ProviderKubeVirt {
		input.Namespace = connectionCapabilityScope(connection, strings.TrimSpace(input.Namespace))["namespace"]
	}
	flavor := domainvirtualization.Flavor{}
	if strings.TrimSpace(input.FlavorID) != "" {
		flavor, err = s.flavors.GetFlavor(ctx, strings.TrimSpace(input.FlavorID))
		if err != nil {
			return preparedVMCreate{}, mapNotFound(err)
		}
		if flavor.ConnectionID != "" && flavor.ConnectionID != connection.ID {
			return preparedVMCreate{}, fmt.Errorf("%w: flavor does not belong to connection", apperrors.ErrInvalidArgument)
		}
		if input.CPU == 0 {
			input.CPU = flavor.CPUCores
		}
		if input.MemoryMiB == 0 {
			input.MemoryMiB = flavor.MemoryMB
		}
		if input.DiskGiB == 0 {
			input.DiskGiB = flavor.DiskGB
		}
	}
	imageID := firstNonEmpty(input.ImageID, input.BootImageID)
	image := domainvirtualization.Image{}
	if strings.TrimSpace(imageID) != "" {
		image, err = s.images.GetImage(ctx, strings.TrimSpace(imageID))
		if err != nil {
			return preparedVMCreate{}, mapNotFound(err)
		}
		if image.ConnectionID != connection.ID {
			return preparedVMCreate{}, fmt.Errorf("%w: image does not belong to connection", apperrors.ErrInvalidArgument)
		}
		input.BootImageID = image.ID
	}
	sourceRef := firstNonEmpty(stringValue(image.Config, "sourceRef"), image.ExternalID, imageID)
	if normalizeProvider(connection.Provider) == ProviderKubeVirt &&
		firstNonEmpty(input.SourceMode, sourceModeForProvider(connection.Provider, input.TemplateID, image)) == "datasource_clone" &&
		input.DiskGiB <= 0 {
		return preparedVMCreate{}, fmt.Errorf("%w: diskGiB must be greater than zero for a KubeVirt DataSource clone", apperrors.ErrInvalidArgument)
	}
	return preparedVMCreate{input: input, connection: connection, image: image, imageID: imageID, sourceRef: sourceRef}, nil
}

func (s *Service) VMAction(ctx context.Context, principal domainidentity.Principal, id string, input VMActionInput) (_ domainvirtualization.Task, retErr error) {
	defer func() {
		s.recordMutationFailure(ctx, principal, "virtualization.vm.action.enqueue", id, id, retErr, map[string]any{"action": input.Action})
	}()
	action, err := normalizeAction(input.Action)
	if err != nil {
		return domainvirtualization.Task{}, err
	}
	if err := s.authorize(ctx, principal, vmActionPermission(action)); err != nil {
		return domainvirtualization.Task{}, err
	}
	vm, err := s.vms.GetVM(ctx, strings.TrimSpace(id))
	if err != nil {
		return domainvirtualization.Task{}, mapNotFound(err)
	}
	if strings.EqualFold(strings.TrimSpace(vm.Status), "deleted") {
		return domainvirtualization.Task{}, fmt.Errorf("%w: virtual machine is deleted", apperrors.ErrInvalidArgument)
	}
	if action == "resize" {
		if err := validateVMResize(vm, input); err != nil {
			return domainvirtualization.Task{}, err
		}
	}
	task, err := s.createTaskIdempotently(ctx, "virtualization.vm.action:"+vm.ID, principal, input.IdempotencyKey, input, domainvirtualization.Task{
		Provider:       vm.Provider,
		ConnectionID:   vm.ConnectionID,
		VMID:           vm.ID,
		TaskKind:       TaskKindVMAction,
		Status:         TaskStatusQueued,
		RequestedBy:    principal.UserID,
		MaxRetries:     defaultTaskMaxRetries,
		TimeoutSeconds: defaultTaskTimeoutSeconds,
		Payload: map[string]any{
			"action":          string(action),
			"vmId":            vm.ID,
			"requireCapacity": input.RequireCapacity,
			"cpu":             input.CPU, "memoryMiB": input.MemoryMiB, "diskGiB": input.DiskGiB,
			"disks": input.Disks, "networks": input.Networks,
		},
	})
	if err != nil {
		return domainvirtualization.Task{}, err
	}
	s.recordOperation(ctx, principal, "virtualization.vm.action.enqueue", vm.ID, vm.Name, "success", "enqueued virtual machine action", map[string]any{"taskId": task.ID, "action": string(action)})
	return domainvirtualization.WithOperationState(task, time.Now().UTC()), nil
}

func vmDiskValue(config map[string]any, key string) int {
	value, _ := strconv.Atoi(fmt.Sprint(config[key]))
	return value
}

func vmCurrentRootDiskGiB(vm domainvirtualization.VM) (int, bool) {
	if normalizeProvider(vm.Provider) != ProviderPVE {
		return payloadInt(vm.Config, "diskGiB"), true
	}
	if root := vmDiskValue(vm.Config, "rootDiskGiB"); root > 0 {
		return root, true
	}
	if vmDiskValue(vm.Config, "diskCount") > 1 {
		return 0, false
	}
	return vmDiskValue(vm.Config, "diskGiB"), true
}

func validateVMResize(vm domainvirtualization.VM, input VMActionInput) error {
	currentDisk, known := vmCurrentRootDiskGiB(vm)
	if input.DiskGiB > 0 && !known {
		return fmt.Errorf("%w: root disk size is unknown; synchronize the VM or select a disk device", apperrors.ErrInvalidArgument)
	}
	if input.CPU < 0 || input.MemoryMiB < 0 || input.DiskGiB < 0 {
		return fmt.Errorf("%w: resize values cannot be negative", apperrors.ErrInvalidArgument)
	}
	if input.CPU == 0 && input.MemoryMiB == 0 && input.DiskGiB == 0 && len(input.Disks) == 0 && len(input.Networks) == 0 {
		return fmt.Errorf("%w: at least one resize change is required", apperrors.ErrInvalidArgument)
	}
	if input.DiskGiB > 0 && input.DiskGiB < currentDisk {
		return fmt.Errorf("%w: virtual machine disks cannot be reduced", apperrors.ErrInvalidArgument)
	}
	for _, disk := range input.Disks {
		if disk.SizeGiB <= 0 || !disk.ValidSerial() {
			return fmt.Errorf("%w: disk sizeGiB must be positive", apperrors.ErrInvalidArgument)
		}
	}
	return nil
}

func vmActionPermission(action domainvirtualization.PowerAction) string {
	switch action {
	case domainvirtualization.PowerActionDelete:
		return appaccess.PermVirtualizationVMsDelete
	case "resize":
		return appaccess.PermVirtualizationVMsResize
	default:
		return appaccess.PermVirtualizationVMsPower
	}
}

func (s *Service) createTaskIdempotently(ctx context.Context, scope string, principal domainidentity.Principal, key string, input any, task domainvirtualization.Task) (domainvirtualization.Task, error) {
	if task.TaskKind == TaskKindVMCreate || task.TaskKind == TaskKindVMAction {
		if task.Payload == nil {
			task.Payload = map[string]any{}
		}
		task.Payload["executionActorId"], task.Payload["executionTokenId"] = principal.UserID, principal.AccessTokenID
		if err := s.sealGatewayExecution(ctx, task.Payload); err != nil {
			return domainvirtualization.Task{}, err
		}
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return s.createTaskWithAdmission(ctx, task)
	}
	id, inputHash, err := idempotentTaskIdentity(scope, principal, key, input)
	if err != nil {
		return domainvirtualization.Task{}, err
	}
	if task.Payload == nil {
		task.Payload = map[string]any{}
	}
	task.ID = id
	task.Payload[idempotency.PayloadHashKey] = inputHash
	created, err := s.createTaskWithAdmission(ctx, task)
	if err == nil {
		return created, nil
	}
	existing, getErr := s.tasks.GetTask(ctx, id)
	if getErr != nil {
		return domainvirtualization.Task{}, err
	}
	if !idempotency.Matches(existing.Payload, inputHash) {
		return domainvirtualization.Task{}, fmt.Errorf("%w: Idempotency-Key is already bound to different input", apperrors.ErrConflict)
	}
	return existing, nil
}

func (s *Service) existingIdempotentTask(ctx context.Context, scope string, principal domainidentity.Principal, key string, input any) (domainvirtualization.Task, bool, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return domainvirtualization.Task{}, false, nil
	}
	id, inputHash, err := idempotentTaskIdentity(scope, principal, key, input)
	if err != nil {
		return domainvirtualization.Task{}, false, err
	}
	existing, err := s.tasks.GetTask(ctx, id)
	if errors.Is(err, apperrors.ErrNotFound) {
		return domainvirtualization.Task{}, false, nil
	}
	if err != nil {
		return domainvirtualization.Task{}, false, err
	}
	if !idempotency.Matches(existing.Payload, inputHash) {
		return domainvirtualization.Task{}, false, fmt.Errorf("%w: Idempotency-Key is already bound to different input", apperrors.ErrConflict)
	}
	return existing, true, nil
}

func idempotentTaskIdentity(scope string, principal domainidentity.Principal, key string, input any) (string, string, error) {
	if len(key) < 8 || len(key) > 128 {
		return "", "", fmt.Errorf("%w: Idempotency-Key must contain 8 to 128 characters", apperrors.ErrInvalidArgument)
	}
	id, inputHash, err := idempotency.Derive(scope, firstNonEmpty(principal.UserID, principal.UserName), key, input)
	if err != nil {
		return "", "", fmt.Errorf("derive virtualization task identity: %w", err)
	}
	return id, inputHash, nil
}

func (s *Service) ListImages(ctx context.Context, principal domainidentity.Principal, filter domainvirtualization.ImageFilter) ([]domainvirtualization.Image, error) {
	if err := s.authorize(ctx, principal, imageListPermission(filter.Category)); err != nil {
		return nil, err
	}
	return s.images.ListImages(ctx, filter)
}

func (s *Service) ListImagesPage(ctx context.Context, principal domainidentity.Principal, filter domainvirtualization.ImageFilter) (domainvirtualization.Page[domainvirtualization.Image], error) {
	if err := s.authorize(ctx, principal, imageListPermission(filter.Category)); err != nil {
		return domainvirtualization.Page[domainvirtualization.Image]{}, err
	}
	filter.Page, filter.PageSize = normalizedPageRequest(filter.Page, filter.PageSize, filter.Limit)
	items, err := s.images.ListImages(ctx, filter)
	if err != nil {
		return domainvirtualization.Page[domainvirtualization.Image]{}, err
	}
	total, err := s.images.CountImages(ctx, filter)
	if err != nil {
		return domainvirtualization.Page[domainvirtualization.Image]{}, err
	}
	return pageOf(items, total, filter.Page, filter.PageSize), nil
}

func imageListPermission(category string) string {
	if strings.EqualFold(strings.TrimSpace(category), "storage") {
		return appaccess.PermVirtualizationStorageView
	}
	return appaccess.PermVirtualizationImagesView
}

func (s *Service) CreateImage(ctx context.Context, principal domainidentity.Principal, input ImageInput) (_ domainvirtualization.Image, retErr error) {
	defer func() {
		s.recordMutationFailure(ctx, principal, "virtualization.image.create", input.ID, input.Name, retErr, nil)
	}()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermVirtualizationImagesManage, "create")); err != nil {
		return domainvirtualization.Image{}, err
	}
	item, err := s.imageFromInput(ctx, input, "")
	if err != nil {
		return domainvirtualization.Image{}, err
	}
	stored, err := s.images.UpsertImage(ctx, item)
	if err != nil {
		return domainvirtualization.Image{}, err
	}
	s.recordOperation(ctx, principal, "virtualization.image.create", stored.ID, stored.Name, "success", "created virtualization image or template", nil)
	return stored, nil
}

func (s *Service) UpdateImage(ctx context.Context, principal domainidentity.Principal, id string, input ImageInput) (_ domainvirtualization.Image, retErr error) {
	defer func() {
		s.recordMutationFailure(ctx, principal, "virtualization.image.update", id, input.Name, retErr, nil)
	}()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermVirtualizationImagesManage, "update")); err != nil {
		return domainvirtualization.Image{}, err
	}
	item, err := s.imageFromInput(ctx, input, strings.TrimSpace(id))
	if err != nil {
		return domainvirtualization.Image{}, err
	}
	stored, err := s.images.UpsertImage(ctx, item)
	if err != nil {
		return domainvirtualization.Image{}, err
	}
	s.recordOperation(ctx, principal, "virtualization.image.update", stored.ID, stored.Name, "success", "updated virtualization image or template", nil)
	return stored, nil
}

func (s *Service) DeleteImage(ctx context.Context, principal domainidentity.Principal, id string) (retErr error) {
	defer func() { s.recordMutationFailure(ctx, principal, "virtualization.image.delete", id, id, retErr, nil) }()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermVirtualizationImagesManage, "delete")); err != nil {
		return err
	}
	current, err := s.images.GetImage(ctx, strings.TrimSpace(id))
	if err != nil {
		return mapNotFound(err)
	}
	current.Status = "deleted"
	if _, err := s.images.UpsertImage(ctx, current); err != nil {
		return err
	}
	s.recordOperation(ctx, principal, "virtualization.image.delete", current.ID, current.Name, "success", "deleted virtualization image or template", nil)
	return nil
}

func (s *Service) ListFlavors(ctx context.Context, principal domainidentity.Principal, filter domainvirtualization.FlavorFilter) ([]domainvirtualization.Flavor, error) {
	if err := s.authorize(ctx, principal, appaccess.PermVirtualizationFlavorsView); err != nil {
		return nil, err
	}
	return s.flavors.ListFlavors(ctx, filter)
}

func (s *Service) ListFlavorsPage(ctx context.Context, principal domainidentity.Principal, filter domainvirtualization.FlavorFilter) (domainvirtualization.Page[domainvirtualization.Flavor], error) {
	if err := s.authorize(ctx, principal, appaccess.PermVirtualizationFlavorsView); err != nil {
		return domainvirtualization.Page[domainvirtualization.Flavor]{}, err
	}
	filter.Page, filter.PageSize = normalizedPageRequest(filter.Page, filter.PageSize, filter.Limit)
	items, err := s.flavors.ListFlavors(ctx, filter)
	if err != nil {
		return domainvirtualization.Page[domainvirtualization.Flavor]{}, err
	}
	total, err := s.flavors.CountFlavors(ctx, filter)
	if err != nil {
		return domainvirtualization.Page[domainvirtualization.Flavor]{}, err
	}
	return pageOf(items, total, filter.Page, filter.PageSize), nil
}

func (s *Service) CreateFlavor(ctx context.Context, principal domainidentity.Principal, input FlavorInput) (_ domainvirtualization.Flavor, retErr error) {
	defer func() {
		s.recordMutationFailure(ctx, principal, "virtualization.flavor.create", input.ID, input.Name, retErr, nil)
	}()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermVirtualizationFlavorsManage, "create")); err != nil {
		return domainvirtualization.Flavor{}, err
	}
	item, err := s.flavors.UpsertFlavor(ctx, flavorFromInput(input, ""))
	if err != nil {
		return domainvirtualization.Flavor{}, err
	}
	s.recordOperation(ctx, principal, "virtualization.flavor.create", item.ID, item.Name, "success", "created virtualization flavor", nil)
	return item, nil
}

func (s *Service) UpdateFlavor(ctx context.Context, principal domainidentity.Principal, id string, input FlavorInput) (_ domainvirtualization.Flavor, retErr error) {
	defer func() {
		s.recordMutationFailure(ctx, principal, "virtualization.flavor.update", id, input.Name, retErr, nil)
	}()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermVirtualizationFlavorsManage, "update")); err != nil {
		return domainvirtualization.Flavor{}, err
	}
	item, err := s.flavors.UpsertFlavor(ctx, flavorFromInput(input, strings.TrimSpace(id)))
	if err != nil {
		return domainvirtualization.Flavor{}, err
	}
	s.recordOperation(ctx, principal, "virtualization.flavor.update", item.ID, item.Name, "success", "updated virtualization flavor", nil)
	return item, nil
}

func (s *Service) DeleteFlavor(ctx context.Context, principal domainidentity.Principal, id string) (retErr error) {
	defer func() { s.recordMutationFailure(ctx, principal, "virtualization.flavor.delete", id, id, retErr, nil) }()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermVirtualizationFlavorsManage, "delete")); err != nil {
		return err
	}
	current, err := s.flavors.GetFlavor(ctx, strings.TrimSpace(id))
	if err != nil {
		return mapNotFound(err)
	}
	item := current
	item.Status = "deleted"
	if _, err := s.flavors.UpsertFlavor(ctx, item); err != nil {
		return err
	}
	s.recordOperation(ctx, principal, "virtualization.flavor.delete", id, firstNonEmpty(current.Name, id), "success", "deleted virtualization flavor", nil)
	return nil
}

func (s *Service) ListOperations(ctx context.Context, principal domainidentity.Principal, filter domainvirtualization.TaskFilter) ([]domainvirtualization.Task, error) {
	filter.PersonalGuestOwnerID = principal.UserID
	canOperations, canSync, err := s.operationReadAccess(ctx, principal)
	if err != nil {
		return nil, err
	}
	filter, visible := restrictOperationTaskFilter(filter, canOperations, canSync)
	if !visible {
		return []domainvirtualization.Task{}, nil
	}
	items, err := s.tasks.ListTasks(ctx, filter)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if err := s.authorizeWorkerTaskRead(ctx, principal, item); err != nil {
			return nil, err
		}
	}
	return domainvirtualization.WithOperationStates(items, time.Now().UTC()), nil
}

func (s *Service) ListOperationsPage(ctx context.Context, principal domainidentity.Principal, filter domainvirtualization.TaskFilter) (domainvirtualization.Page[domainvirtualization.Task], error) {
	filter.PersonalGuestOwnerID = principal.UserID
	canOperations, canSync, err := s.operationReadAccess(ctx, principal)
	if err != nil {
		return domainvirtualization.Page[domainvirtualization.Task]{}, err
	}
	filter.Page, filter.PageSize = normalizedPageRequest(filter.Page, filter.PageSize, filter.Limit)
	filter, visible := restrictOperationTaskFilter(filter, canOperations, canSync)
	if !visible {
		return pageOf([]domainvirtualization.Task{}, 0, filter.Page, filter.PageSize), nil
	}
	items, err := s.tasks.ListTasks(ctx, filter)
	if err != nil {
		return domainvirtualization.Page[domainvirtualization.Task]{}, err
	}
	for _, item := range items {
		if err := s.authorizeWorkerTaskRead(ctx, principal, item); err != nil {
			return domainvirtualization.Page[domainvirtualization.Task]{}, err
		}
	}
	items = domainvirtualization.WithOperationStates(items, time.Now().UTC())
	total, err := s.tasks.CountTasks(ctx, filter)
	if err != nil {
		return domainvirtualization.Page[domainvirtualization.Task]{}, err
	}
	return pageOf(items, total, filter.Page, filter.PageSize), nil
}

func (s *Service) GetOperation(ctx context.Context, principal domainidentity.Principal, taskID string) (domainvirtualization.Task, error) {
	canOperations, canSync, err := s.operationReadAccess(ctx, principal)
	if err != nil {
		return domainvirtualization.Task{}, err
	}
	item, err := s.tasks.GetTask(ctx, strings.TrimSpace(taskID))
	if err != nil {
		return domainvirtualization.Task{}, mapNotFound(err)
	}
	if !operationTaskKindVisible(canOperations, canSync, item.TaskKind) {
		return domainvirtualization.Task{}, fmt.Errorf("%w: virtualization task is not visible", apperrors.ErrAccessDenied)
	}
	if err := s.authorizeWorkerTaskRead(ctx, principal, item); err != nil {
		return domainvirtualization.Task{}, err
	}
	if err := domainvirtualization.CheckScope(ctx, taskCapabilityScope(item)); err != nil {
		return domainvirtualization.Task{}, err
	}
	return domainvirtualization.WithOperationState(item, time.Now().UTC()), nil
}

func (s *Service) ListOperationLogs(ctx context.Context, principal domainidentity.Principal, taskID string, limit int) ([]domainvirtualization.TaskLog, error) {
	if _, err := s.GetOperation(ctx, principal, taskID); err != nil {
		return nil, err
	}
	return s.taskLogs.ListTaskLogs(ctx, strings.TrimSpace(taskID), limit)
}

func (s *Service) operationReadAccess(ctx context.Context, principal domainidentity.Principal) (bool, bool, error) {
	keys, err := appaccess.RuntimePermissionKeys(ctx, s.permissions, principal)
	if err != nil {
		return false, false, err
	}
	canOperations := slices.Contains(keys, appaccess.PermVirtualizationOperationsView)
	canSync := slices.Contains(keys, appaccess.PermVirtualizationSyncView)
	if !canOperations && !canSync {
		return false, false, fmt.Errorf("%w: missing virtualization operation permission", apperrors.ErrAccessDenied)
	}
	return canOperations, canSync, nil
}

func restrictOperationTaskFilter(filter domainvirtualization.TaskFilter, canOperations, canSync bool) (domainvirtualization.TaskFilter, bool) {
	if kind := strings.TrimSpace(filter.TaskKind); kind != "" {
		filter.TaskKind = kind
		filter.TaskKinds = nil
		return filter, operationTaskKindVisible(canOperations, canSync, kind)
	}
	allowed := allowedOperationTaskKinds(canOperations, canSync)
	if len(filter.TaskKinds) > 0 {
		requested := filter.TaskKinds
		allowed = slices.DeleteFunc(allowed, func(kind string) bool { return !slices.Contains(requested, kind) })
	}
	filter.TaskKinds = allowed
	return filter, len(allowed) > 0
}

func allowedOperationTaskKinds(canOperations, canSync bool) []string {
	kinds := []string{}
	if canOperations {
		kinds = append(kinds, TaskKindConnectionTest, TaskKindVMCreate, TaskKindVMAction, TaskKindPersonalGuest, TaskKindPersonalGuestTools)
	}
	if canSync {
		kinds = append(kinds, TaskKindAssetSync)
	}
	return kinds
}

func operationTaskKindVisible(canOperations, canSync bool, kind string) bool {
	switch strings.TrimSpace(kind) {
	case TaskKindAssetSync:
		return canSync
	case TaskKindConnectionTest, TaskKindVMCreate, TaskKindVMAction, TaskKindPersonalGuest, TaskKindPersonalGuestTools:
		return canOperations
	default:
		return false
	}
}

func (s *Service) CancelOperation(ctx context.Context, principal domainidentity.Principal, taskID string) (_ domainvirtualization.Task, retErr error) {
	return s.CancelOperationIdempotent(ctx, principal, taskID, OperationMutationInput{})
}

func (s *Service) CancelOperationIdempotent(ctx context.Context, principal domainidentity.Principal, taskID string, input OperationMutationInput) (_ domainvirtualization.Task, retErr error) {
	defer func() {
		s.recordMutationFailure(ctx, principal, "virtualization.operation.cancel", taskID, taskID, retErr, nil)
	}()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermVirtualizationOperationsManage, "cancel")); err != nil {
		return domainvirtualization.Task{}, err
	}
	task, err := s.tasks.GetTask(ctx, strings.TrimSpace(taskID))
	if err != nil {
		return domainvirtualization.Task{}, mapNotFound(err)
	}
	if err := s.authorizeWorkerTaskRead(ctx, principal, task); err != nil {
		return domainvirtualization.Task{}, err
	}
	if err := domainvirtualization.CheckScope(ctx, taskCapabilityScope(task)); err != nil {
		return domainvirtualization.Task{}, err
	}
	receiptID, inputHash, replayed, err := operationMutationReceipt(task.Payload, "virtualization.operation.cancel/"+task.ID, principal, input)
	if err != nil {
		return domainvirtualization.Task{}, err
	}
	if replayed {
		return domainvirtualization.WithOperationState(task, time.Now().UTC()), nil
	}
	if !isCancelableTaskStatus(task.Status) && !cancelableFailedCreation(task) {
		return domainvirtualization.Task{}, fmt.Errorf("%w: virtualization operation %s cannot be canceled from status %s", apperrors.ErrInvalidArgument, task.ID, task.Status)
	}
	if task.TaskKind == TaskKindPersonalGuest || task.TaskKind == TaskKindPersonalGuestTools {
		return domainvirtualization.Task{}, apperrors.ErrUnsupportedOperation
	}
	now := time.Now().UTC()
	task.Status = TaskStatusCanceled
	task.FinishedAt = &now
	if vmCreateMayHaveDispatched(task) || isWorkerCreation(task) && payloadString(task.Payload, "workerBootstrapDeadline") != "" {
		task.Status = TaskStatusCanceling
		task.FinishedAt = nil
	}
	task.Result = mergeMaps(task.Result, map[string]any{
		"message":               "cancellation requested; provider effects are retained",
		"canceledBy":            principal.UserID,
		"canceledAt":            now.Format(time.RFC3339),
		"cancellationConfirmed": task.Status == TaskStatusCanceled,
	})
	if reason := strings.TrimSpace(input.Reason); reason != "" {
		task.Result["cancelReason"] = reason
	}
	if task.Payload == nil {
		task.Payload = map[string]any{}
	}
	idempotency.RecordReceipt(task.Payload, receiptID, inputHash)
	updated, err := s.tasks.UpdateTask(ctx, task)
	if err != nil {
		if replay, ok := s.replayedOperationMutation(ctx, task.ID, "virtualization.operation.cancel/"+task.ID, principal, input); ok {
			return replay, nil
		}
		return domainvirtualization.Task{}, err
	}
	metadata := map[string]any{"actor": principal.UserID}
	operationMetadata := map[string]any{"taskId": updated.ID}
	if reason := strings.TrimSpace(input.Reason); reason != "" {
		metadata["reason"] = reason
		operationMetadata["reason"] = reason
	}
	_ = s.taskLogs.CreateTaskLog(ctx, domainvirtualization.TaskLog{TaskID: updated.ID, LogLevel: "warn", Message: "operation canceled", Payload: metadata})
	s.recordOperation(ctx, principal, "virtualization.operation.cancel", updated.ID, updated.TaskKind, "success", "canceled virtualization operation", operationMetadata)
	return domainvirtualization.WithOperationState(updated, time.Now().UTC()), nil
}

func (s *Service) RetryOperation(ctx context.Context, principal domainidentity.Principal, taskID string) (_ domainvirtualization.Task, retErr error) {
	return s.RetryOperationIdempotent(ctx, principal, taskID, OperationMutationInput{})
}

func (s *Service) RetryOperationIdempotent(ctx context.Context, principal domainidentity.Principal, taskID string, input OperationMutationInput) (_ domainvirtualization.Task, retErr error) {
	defer func() {
		s.recordMutationFailure(ctx, principal, "virtualization.operation.retry", taskID, taskID, retErr, nil)
	}()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermVirtualizationOperationsManage, "retry")); err != nil {
		return domainvirtualization.Task{}, err
	}
	task, err := s.tasks.GetTask(ctx, strings.TrimSpace(taskID))
	if err != nil {
		return domainvirtualization.Task{}, mapNotFound(err)
	}
	if err := domainvirtualization.CheckScope(ctx, taskCapabilityScope(task)); err != nil {
		return domainvirtualization.Task{}, err
	}
	if err := s.authorizeVMRetry(ctx, principal, task); err != nil {
		return domainvirtualization.Task{}, err
	}
	receiptID, inputHash, replayed, err := operationMutationReceipt(task.Payload, "virtualization.operation.retry/"+task.ID, principal, input)
	if err != nil {
		return domainvirtualization.Task{}, err
	}
	if replayed {
		return domainvirtualization.WithOperationState(task, time.Now().UTC()), nil
	}
	if !domainvirtualization.BuildOperationState(task, time.Now().UTC()).Retryable {
		return domainvirtualization.Task{}, fmt.Errorf("%w: virtualization operation %s (%s) cannot be retried from status %s", apperrors.ErrInvalidArgument, task.ID, task.TaskKind, task.Status)
	}
	if task.TaskKind == TaskKindPersonalGuestTools {
		return domainvirtualization.Task{}, apperrors.ErrUnsupportedOperation
	}
	if task.TaskKind == TaskKindVMCreate && payloadString(task.Result, "providerEffect") == "created" && !isWorkerCreation(task) {
		return domainvirtualization.Task{}, fmt.Errorf("%w: VM creation already has a provider receipt; use the existing VM", apperrors.ErrConflict)
	}
	if task.MaxRetries == 0 {
		task.MaxRetries = defaultTaskMaxRetries
	}
	if task.AttemptCount > task.MaxRetries {
		return domainvirtualization.Task{}, fmt.Errorf("%w: virtualization operation %s retry limit reached", apperrors.ErrInvalidArgument, task.ID)
	}
	task.Status = TaskStatusQueued
	task.ClaimedByWorkerID = ""
	task.StartedAt = nil
	task.LastHeartbeatAt = nil
	task.FinishedAt = nil
	task.Result = mergeMaps(task.Result, map[string]any{
		"message":   "operation queued for retry",
		"retriedBy": principal.UserID,
		"retriedAt": time.Now().UTC().Format(time.RFC3339),
	})
	delete(task.Result, "providerAttemptFinished")
	delete(task.Result, "cancellationConfirmed")
	if reason := strings.TrimSpace(input.Reason); reason != "" {
		task.Result["retryReason"] = reason
	}
	if task.Payload == nil {
		task.Payload = map[string]any{}
	}
	task.Payload["executionActorId"], task.Payload["executionTokenId"] = principal.UserID, principal.AccessTokenID
	if err := s.prepareRetryAuthorization(ctx, principal, &task); err != nil {
		return domainvirtualization.Task{}, err
	}
	idempotency.RecordReceipt(task.Payload, receiptID, inputHash)
	updated, err := s.retryTaskWithAdmission(ctx, task)
	if err != nil {
		if replay, ok := s.replayedOperationMutation(ctx, task.ID, "virtualization.operation.retry/"+task.ID, principal, input); ok {
			return replay, nil
		}
		return domainvirtualization.Task{}, err
	}
	metadata := map[string]any{"actor": principal.UserID}
	operationMetadata := map[string]any{"taskId": updated.ID}
	if reason := strings.TrimSpace(input.Reason); reason != "" {
		metadata["reason"] = reason
		operationMetadata["reason"] = reason
	}
	_ = s.taskLogs.CreateTaskLog(ctx, domainvirtualization.TaskLog{TaskID: updated.ID, LogLevel: "info", Message: "operation queued for retry", Payload: metadata})
	s.recordOperation(ctx, principal, "virtualization.operation.retry", updated.ID, updated.TaskKind, "success", "queued virtualization operation retry", operationMetadata)
	return domainvirtualization.WithOperationState(updated, time.Now().UTC()), nil
}

func operationMutationReceipt(payload map[string]any, scope string, principal domainidentity.Principal, input OperationMutationInput) (string, string, bool, error) {
	if strings.TrimSpace(input.IdempotencyKey) == "" {
		return "", "", false, nil
	}
	receiptID, inputHash, replayed, err := idempotency.LookupReceipt(payload, scope, firstNonEmpty(principal.UserID, principal.UserName), input.IdempotencyKey, map[string]string{"reason": strings.TrimSpace(input.Reason)})
	if errors.Is(err, idempotency.ErrInputMismatch) {
		return "", "", false, fmt.Errorf("%w: %s", apperrors.ErrConflict, err)
	}
	return receiptID, inputHash, replayed, err
}

func (s *Service) replayedOperationMutation(ctx context.Context, taskID, scope string, principal domainidentity.Principal, input OperationMutationInput) (domainvirtualization.Task, bool) {
	latest, err := s.tasks.GetTask(ctx, taskID)
	if err != nil {
		return domainvirtualization.Task{}, false
	}
	_, _, replayed, err := operationMutationReceipt(latest.Payload, scope, principal, input)
	return domainvirtualization.WithOperationState(latest, time.Now().UTC()), err == nil && replayed
}

func (s *Service) GetVMMetrics(ctx context.Context, principal domainidentity.Principal, vmID string, rangeMinutes, stepSeconds int) (domainvirtualization.VMMetricsResult, error) {
	if err := s.authorize(ctx, principal, appaccess.PermVirtualizationVMsMetrics); err != nil {
		return domainvirtualization.VMMetricsResult{}, err
	}

	vm, err := s.vms.GetVM(ctx, strings.TrimSpace(vmID))
	if err != nil {
		return domainvirtualization.VMMetricsResult{}, mapNotFound(err)
	}

	connection, err := s.connections.GetConnection(ctx, vm.ConnectionID)
	if err != nil {
		return domainvirtualization.VMMetricsResult{}, mapNotFound(err)
	}

	adapter, err := s.adapterFor(connection.Provider)
	if err != nil {
		return domainvirtualization.VMMetricsResult{}, err
	}

	adapterConn, err := s.adapterConnection(ctx, connection)
	if err != nil {
		return domainvirtualization.VMMetricsResult{}, err
	}

	adapterVM := domainvirtualization.AdapterVM{
		ID:        vm.ID,
		Name:      vm.Name,
		Namespace: vm.Namespace,
		Node:      vm.NodeName,
		Status:    vm.Status,
		Metadata:  adapterVMMetadata(vm),
	}

	return adapter.GetVMMetrics(ctx, adapterConn, adapterVM, rangeMinutes, stepSeconds)
}

func (s *Service) GetConsoleURL(ctx context.Context, principal domainidentity.Principal, vmID string) (consoleport.ConsoleURLResult, error) {
	if err := s.authorize(ctx, principal, appaccess.PermVirtualizationVMsConsole); err != nil {
		return consoleport.ConsoleURLResult{}, err
	}

	vm, err := s.vms.GetVM(ctx, strings.TrimSpace(vmID))
	if err != nil {
		return consoleport.ConsoleURLResult{}, mapNotFound(err)
	}
	if strings.EqualFold(strings.TrimSpace(vm.Status), "deleted") {
		return consoleport.ConsoleURLResult{}, fmt.Errorf("%w: deleted VM does not support console access", apperrors.ErrConflict)
	}

	connection, err := s.connections.GetConnection(ctx, vm.ConnectionID)
	if err != nil {
		return consoleport.ConsoleURLResult{}, mapNotFound(err)
	}
	if !connection.Enabled {
		return consoleport.ConsoleURLResult{}, fmt.Errorf("%w: virtualization connection is disabled", apperrors.ErrConflict)
	}
	scope := connectionCapabilityScope(connection, vm.Namespace)
	scope["vmId"] = vm.ID
	if err := domainvirtualization.CheckScope(ctx, scope); err != nil {
		return consoleport.ConsoleURLResult{}, err
	}

	adapter, err := s.adapterFor(connection.Provider)
	if err != nil {
		return consoleport.ConsoleURLResult{}, err
	}

	adapterConn, err := s.adapterConnection(ctx, connection)
	if err != nil {
		return consoleport.ConsoleURLResult{}, err
	}

	adapterVM := domainvirtualization.AdapterVM{
		ID:        vm.ID,
		Name:      vm.Name,
		Namespace: vm.Namespace,
		Node:      vm.NodeName,
		Status:    vm.Status,
		Metadata:  adapterVMMetadata(vm),
	}

	return adapter.GetConsoleURL(ctx, adapterConn, adapterVM)
}

func (s *Service) Start(ctx context.Context) {
	s.workerMu.Lock()
	if s.running {
		s.workerMu.Unlock()
		return
	}
	workerCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	s.workerCancel = cancel
	s.workerDone = done
	s.running = true
	concurrency := s.syncConcurrency
	s.workerMu.Unlock()

	go func() {
		var workers sync.WaitGroup
		workers.Add(concurrency)
		for i := 0; i < concurrency; i++ {
			go func() {
				defer workers.Done()
				s.runWorker(workerCtx)
			}()
		}
		workers.Wait()
		s.finishWorkers(done)
	}()
	if s.startupSyncEnabled {
		_, _ = s.enqueueStartupSync(workerCtx, s.workerPrincipal, map[string]any{"source": "startup"})
	}
}

func (s *Service) Stop(ctx context.Context) error {
	s.workerMu.Lock()
	if !s.running {
		s.workerMu.Unlock()
		return nil
	}
	cancel := s.workerCancel
	done := s.workerDone
	s.workerMu.Unlock()

	cancel()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) Running() bool {
	s.workerMu.Lock()
	defer s.workerMu.Unlock()
	return s.running
}

func (s *Service) SetRuntimeOptions(workerInterval time.Duration, syncConcurrency int) error {
	if workerInterval <= 0 || syncConcurrency <= 0 {
		return fmt.Errorf("virtualization runtime options must be positive")
	}
	s.workerMu.Lock()
	defer s.workerMu.Unlock()
	if s.running {
		return fmt.Errorf("virtualization workers must be stopped before reconfiguration")
	}
	s.workerInterval = workerInterval
	s.syncConcurrency = syncConcurrency
	return nil
}

func (s *Service) Shutdown() {
	_ = s.Stop(context.Background())
}

func (s *Service) finishWorkers(done chan struct{}) {
	s.workerMu.Lock()
	if s.workerDone == done {
		s.workerCancel = nil
		s.workerDone = nil
		s.running = false
	}
	s.workerMu.Unlock()
	close(done)
}

func (s *Service) authorize(ctx context.Context, principal domainidentity.Principal, permissionKey string) error {
	return appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, permissionKey)
}

func (s *Service) authorizeAny(ctx context.Context, principal domainidentity.Principal, permissionKeys ...string) error {
	var last error
	for _, permissionKey := range permissionKeys {
		if err := s.authorize(ctx, principal, permissionKey); err == nil {
			return nil
		} else {
			last = err
		}
	}
	if last != nil {
		return last
	}
	return fmt.Errorf("%w: missing virtualization permission", apperrors.ErrAccessDenied)
}

func (s *Service) connectionInput(input ConnectionInput, current *domainvirtualization.Connection) (domainvirtualization.ConnectionInput, error) {
	provider, err := connectionInputProvider(input.Provider, current)
	if err != nil {
		return domainvirtualization.ConnectionInput{}, err
	}
	config, credentialInput := connectionConfigAndCredential(input, provider, current)
	enabled, verifyTLS := connectionInputFlags(input, current)
	encrypted, err := s.connectionEncryptedCredential(provider, credentialInput, current)
	if err != nil {
		return domainvirtualization.ConnectionInput{}, err
	}
	return domainvirtualization.ConnectionInput{
		ID:                  input.ID,
		Provider:            provider,
		Name:                strings.TrimSpace(input.Name),
		Endpoint:            strings.TrimSpace(input.Endpoint),
		KubernetesClusterID: strings.TrimSpace(input.KubernetesClusterID),
		DefaultNamespace:    strings.TrimSpace(input.DefaultNamespace),
		Enabled:             enabled,
		VerifyTLS:           verifyTLS,
		EncryptedCredential: encrypted,
		Config:              config,
		Health:              connectionInputHealth(current),
	}, nil
}

func connectionInputProvider(
	provider string,
	current *domainvirtualization.Connection,
) (string, error) {
	provider = normalizeProvider(provider)
	if provider == "" && current != nil {
		provider = current.Provider
	}
	if provider == "" {
		provider = ProviderKubeVirt
	}
	if provider != ProviderKubeVirt && provider != ProviderPVE {
		return "", fmt.Errorf(
			"%w: unsupported virtualization provider %q", apperrors.ErrInvalidArgument, provider,
		)
	}
	return provider, nil
}

func connectionConfigAndCredential(
	input ConnectionInput,
	provider string,
	current *domainvirtualization.Connection,
) (map[string]any, map[string]any) {
	config := cloneMap(input.Config)
	if config == nil && current != nil {
		config = cloneMap(current.Config)
	}
	if config == nil {
		config = map[string]any{}
	}
	if input.Region != "" {
		config["region"] = input.Region
	}
	if input.Description != "" {
		config["description"] = input.Description
	}
	credential := compactCredential(cloneMap(input.Credential))
	token := strings.TrimSpace(stringValue(config, "prometheusBearerToken"))
	delete(config, "prometheusBearerToken")
	if provider != ProviderKubeVirt {
		return config, credential
	}
	if token != "" {
		if credential == nil {
			credential = map[string]any{}
		}
		credential["prometheusBearerToken"] = token
	}
	return config, credential
}

func connectionInputFlags(
	input ConnectionInput,
	current *domainvirtualization.Connection,
) (enabled, verifyTLS bool) {
	enabled, verifyTLS = true, true
	if current != nil {
		enabled, verifyTLS = current.Enabled, current.VerifyTLS
	}
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	if input.VerifyTLS != nil {
		verifyTLS = *input.VerifyTLS
	}
	return enabled, verifyTLS
}

func (s *Service) connectionEncryptedCredential(
	provider string,
	credential map[string]any,
	current *domainvirtualization.Connection,
) (map[string]any, error) {
	encrypted := map[string]any{}
	if current != nil {
		encrypted = cloneMap(current.EncryptedCredential)
	}
	if len(credential) == 0 {
		return encrypted, nil
	}
	if s.credentialKeys.Active().ID() == "" && strings.TrimSpace(s.credentialKey) == "" {
		return nil, fmt.Errorf(
			"%w: security.credential_encryption_key is required for %s credentials",
			apperrors.ErrInvalidArgument,
			provider,
		)
	}
	ciphertext, err := s.encryptCredentialJSON(credential)
	if err != nil {
		return nil, fmt.Errorf(
			"%w: encrypt %s credential: %v", apperrors.ErrInvalidArgument, provider, err,
		)
	}
	return map[string]any{"ciphertext": ciphertext}, nil
}

func connectionInputHealth(current *domainvirtualization.Connection) map[string]any {
	if current != nil && len(current.Health) > 0 {
		return cloneMap(current.Health)
	}
	return map[string]any{"status": "unknown"}
}

func (s *Service) adapterFor(provider string) (Adapter, error) {
	adapter := s.adapters[normalizeProvider(provider)]
	if adapter == nil {
		return nil, fmt.Errorf("%w: virtualization adapter %q is not configured", apperrors.ErrInvalidArgument, provider)
	}
	return adapter, nil
}

func (s *Service) adapterConnection(ctx context.Context, connection domainvirtualization.Connection) (domainvirtualization.AdapterConnection, error) {
	credential := map[string]any{}
	secretRef := strings.TrimSpace(stringValue(connection.Config, "credentialSecretRef"))
	if s.secretProvider != nil {
		if resolved, err := s.secretProvider.ResolveVirtualizationCredential(ctx, connection); err != nil {
			return domainvirtualization.AdapterConnection{}, fmt.Errorf("%w: resolve virtualization credential: %w", apperrors.ErrInvalidArgument, err)
		} else if len(resolved) > 0 {
			credential = resolved
		}
	} else if secretRef != "" {
		return domainvirtualization.AdapterConnection{}, fmt.Errorf("%w: credential secret provider is not configured for %s", apperrors.ErrInvalidArgument, secretRef)
	}
	if len(connection.EncryptedCredential) > 0 {
		if s.credentialKeys.Active().ID() == "" && strings.TrimSpace(s.credentialKey) == "" {
			return domainvirtualization.AdapterConnection{}, fmt.Errorf("%w: security.credential_encryption_key is required for %s credentials", apperrors.ErrInvalidArgument, connection.Provider)
		}
		encoded := stringValue(connection.EncryptedCredential, "ciphertext")
		if encoded == "" {
			return domainvirtualization.AdapterConnection{}, fmt.Errorf("%w: encrypted virtualization credential payload is invalid", apperrors.ErrInvalidArgument)
		}
		decrypted, err := s.decryptCredentialJSON(encoded)
		if err != nil {
			return domainvirtualization.AdapterConnection{}, fmt.Errorf("%w: decrypt %s credential: %v", apperrors.ErrInvalidArgument, connection.Provider, err)
		}
		credential = mergeMaps(credential, decrypted)
	}
	options := cloneMap(connection.Config)
	if options == nil {
		options = map[string]any{}
	}
	if connection.DefaultNamespace != "" {
		options["namespace"] = connection.DefaultNamespace
	}
	return domainvirtualization.AdapterConnection{
		ID:                    connection.ID,
		Name:                  connection.Name,
		Provider:              connection.Provider,
		Mode:                  stringValue(options, "mode"),
		ClusterID:             connection.KubernetesClusterID,
		Endpoint:              connection.Endpoint,
		Credential:            credential,
		Options:               options,
		BackendURL:            stringValue(options, "backendUrl"),
		InsecureSkipTLSVerify: !connection.VerifyTLS,
	}, nil
}

func (s *Service) encryptCredentialJSON(credential map[string]any) (string, error) {
	if s.credentialKeys.Active().ID() != "" {
		plain, err := json.Marshal(credential)
		if err != nil {
			return "", fmt.Errorf("marshal credential json: %w", err)
		}
		return secretcrypto.EncryptStringWithKeyring(s.credentialKeys, string(plain))
	}
	sealed, err := secretcrypto.EncryptJSON(s.credentialKey, credential)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(sealed), nil
}

func (s *Service) decryptCredentialJSON(ciphertext string) (map[string]any, error) {
	if strings.HasPrefix(ciphertext, secretcrypto.Prefix) || strings.HasPrefix(ciphertext, secretcrypto.PrefixV2) {
		var plaintext string
		var err error
		if s.credentialKeys.Active().ID() != "" {
			plaintext, err = secretcrypto.DecryptStringWithKeyring(s.credentialKeys, ciphertext)
		} else {
			plaintext, err = secretcrypto.DecryptString(s.credentialKey, ciphertext)
		}
		if err != nil {
			return nil, err
		}
		var credential map[string]any
		if err := json.Unmarshal([]byte(plaintext), &credential); err != nil {
			return nil, fmt.Errorf("unmarshal credential json: %w", err)
		}
		return credential, nil
	}
	sealed, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return nil, errors.New("encrypted virtualization credential payload is invalid")
	}
	if s.credentialKeys.Active().ID() == "" {
		return secretcrypto.DecryptJSON(s.credentialKey, sealed)
	}
	for _, key := range s.credentialKeys.ValidKeys(time.Now().UTC()) {
		credential, err := secretcrypto.DecryptJSON(key.Secret(), sealed)
		if err == nil {
			return credential, nil
		}
	}
	return nil, errors.New("decrypt virtualization credential with credential keyring")
}

func adapterVMMetadata(vm domainvirtualization.VM) map[string]string {
	metadata := map[string]string{}
	for _, source := range []map[string]any{vm.Config, vm.Labels, vm.Raw} {
		for key := range source {
			if value := stringValue(source, key); value != "" {
				metadata[key] = value
			}
		}
	}
	if metadata["vmid"] == "" {
		if value := firstNonEmpty(metadata["providerVmId"], vm.ExternalID); value != "" {
			metadata["vmid"] = value
		}
	}
	return metadata
}

func sanitizeConnections(items []domainvirtualization.Connection) []domainvirtualization.Connection {
	out := make([]domainvirtualization.Connection, len(items))
	for i := range items {
		out[i] = sanitizeConnection(items[i])
	}
	return out
}

func sanitizeConnection(item domainvirtualization.Connection) domainvirtualization.Connection {
	tokenConfigured := false
	if item.Provider == ProviderKubeVirt {
		tokenConfigured = item.CredentialConfigured ||
			len(item.EncryptedCredential) > 0 ||
			strings.TrimSpace(stringValue(item.Config, "prometheusBearerToken")) != "" ||
			boolValue(item.Config, "prometheusBearerTokenConfigured")
	}
	item.CredentialConfigured = item.CredentialConfigured || len(item.EncryptedCredential) > 0
	item.EncryptedCredential = nil
	item.Config = sanitizeConnectionConfig(item.Provider, item.Config, tokenConfigured)
	return item
}

func sanitizeConnectionConfig(provider string, config map[string]any, prometheusTokenConfigured bool) map[string]any {
	out := cloneMap(config)
	if out == nil {
		return nil
	}
	delete(out, "prometheusBearerToken")
	if normalizeProvider(provider) == ProviderKubeVirt && prometheusTokenConfigured {
		out["prometheusBearerTokenConfigured"] = true
	}
	return out
}

func (s *Service) connectionDeleteDependencies(ctx context.Context, connection domainvirtualization.Connection) (domainvirtualization.ConnectionDeleteDependencies, error) {
	connectionID := strings.TrimSpace(connection.ID)
	deps := domainvirtualization.ConnectionDeleteDependencies{
		Connection: sanitizeConnection(connection),
	}
	if err := s.addConnectionDeleteCounts(ctx, connectionID, &deps); err != nil {
		return domainvirtualization.ConnectionDeleteDependencies{}, err
	}
	if err := s.addConnectionDeleteSamples(ctx, connectionID, &deps); err != nil {
		return domainvirtualization.ConnectionDeleteDependencies{}, err
	}
	finalizeConnectionDeleteDependencies(&deps)
	return deps, nil
}

func (s *Service) addConnectionDeleteCounts(
	ctx context.Context,
	connectionID string,
	deps *domainvirtualization.ConnectionDeleteDependencies,
) error {
	var err error
	if deps.VMCount, err = s.vms.CountVMs(ctx, domainvirtualization.VMFilter{ConnectionID: connectionID}); err != nil {
		return fmt.Errorf("count virtualization vms for connection delete: %w", err)
	}
	if deps.ImageCount, err = s.images.CountImages(ctx, domainvirtualization.ImageFilter{ConnectionID: connectionID}); err != nil {
		return fmt.Errorf("count virtualization images for connection delete: %w", err)
	}
	if deps.FlavorCount, err = s.flavors.CountFlavors(ctx, domainvirtualization.FlavorFilter{ConnectionID: connectionID}); err != nil {
		return fmt.Errorf("count virtualization flavors for connection delete: %w", err)
	}
	if deps.TaskCount, err = s.tasks.CountTasks(ctx, domainvirtualization.TaskFilter{ConnectionID: connectionID}); err != nil {
		return fmt.Errorf("count virtualization tasks for connection delete: %w", err)
	}
	if deps.PendingTaskCount, err = s.tasks.CountTasks(
		ctx, domainvirtualization.TaskFilter{ConnectionID: connectionID, Pending: true},
	); err != nil {
		return fmt.Errorf("count pending virtualization tasks for connection delete: %w", err)
	}
	if deps.DockerHostCount, err = s.dockerLinks.CountDockerHostsByConnection(ctx, connectionID); err != nil {
		return fmt.Errorf("count docker hosts for connection delete: %w", err)
	}
	return nil
}

func (s *Service) addConnectionDeleteSamples(
	ctx context.Context,
	connectionID string,
	deps *domainvirtualization.ConnectionDeleteDependencies,
) error {
	vms, err := s.vms.ListVMs(ctx, domainvirtualization.VMFilter{ConnectionID: connectionID, Limit: 5})
	if err != nil {
		return fmt.Errorf("list virtualization vm delete samples: %w", err)
	}
	deps.VMSamples = vmDeleteSamples(vms)
	images, err := s.images.ListImages(ctx, domainvirtualization.ImageFilter{ConnectionID: connectionID, Limit: 5})
	if err != nil {
		return fmt.Errorf("list virtualization image delete samples: %w", err)
	}
	deps.ImageSamples = imageDeleteSamples(images)
	flavors, err := s.flavors.ListFlavors(ctx, domainvirtualization.FlavorFilter{ConnectionID: connectionID, Limit: 5})
	if err != nil {
		return fmt.Errorf("list virtualization flavor delete samples: %w", err)
	}
	deps.FlavorSamples = flavorDeleteSamples(flavors)
	tasks, err := s.tasks.ListTasks(ctx, domainvirtualization.TaskFilter{ConnectionID: connectionID, Limit: 5})
	if err != nil {
		return fmt.Errorf("list virtualization task delete samples: %w", err)
	}
	deps.TaskSamples = taskDeleteSamples(tasks)
	return nil
}

func finalizeConnectionDeleteDependencies(
	deps *domainvirtualization.ConnectionDeleteDependencies,
) {
	if deps.VMCount > 0 {
		deps.BlockingReasons = append(deps.BlockingReasons, "virtual_machines")
	}
	if deps.ImageCount > 0 {
		deps.BlockingReasons = append(deps.BlockingReasons, "images")
	}
	if deps.FlavorCount > 0 {
		deps.BlockingReasons = append(deps.BlockingReasons, "flavors")
	}
	if deps.TaskCount > 0 {
		deps.BlockingReasons = append(deps.BlockingReasons, "tasks")
	}
	if deps.DockerHostCount > 0 {
		deps.BlockingReasons = append(deps.BlockingReasons, "docker_hosts")
	}
	if deps.PendingTaskCount > 0 {
		deps.BlockingReasons = append(deps.BlockingReasons, "pending_tasks")
	}
	deps.ForceRequired = deps.VMCount > 0 || deps.ImageCount > 0 || deps.FlavorCount > 0 || deps.TaskCount > 0 || deps.DockerHostCount > 0
	deps.Blocking = deps.ForceRequired || deps.PendingTaskCount > 0
}

func (s *Service) snapshotConnectionDeleteTasks(ctx context.Context, connection domainvirtualization.Connection, principal domainidentity.Principal) error {
	tasks, err := s.listAllConnectionTasks(ctx, connection.ID)
	if err != nil {
		return err
	}
	vms, err := s.listAllConnectionVMs(ctx, connection.ID)
	if err != nil {
		return err
	}
	vmByID := make(map[string]domainvirtualization.VM, len(vms))
	for _, vm := range vms {
		vmByID[vm.ID] = vm
	}
	connectionSnapshot := connectionDeleteSnapshot(connection)
	now := time.Now().UTC().Format(time.RFC3339)
	for _, task := range tasks {
		if task.Status == TaskStatusQueued || task.Status == TaskStatusRunning {
			return fmt.Errorf("%w: virtualization connection %q has queued or running tasks and cannot be force deleted", apperrors.ErrInvalidArgument, connection.Name)
		}
		result := cloneMap(task.Result)
		if result == nil {
			result = map[string]any{}
		}
		result["connectionSnapshot"] = connectionSnapshot
		result["connectionDeletedAt"] = now
		result["connectionDeletedBy"] = principal.UserID
		if vmID := firstNonEmpty(task.VMID, stringValue(task.Payload, "vmId")); vmID != "" {
			if vm, ok := vmByID[vmID]; ok {
				result["vmSnapshot"] = vmDeleteSnapshot(vm)
			}
		}
		if err := s.tasks.UpdateTaskResult(ctx, task.ID, result); err != nil {
			return fmt.Errorf("snapshot virtualization task %s before connection delete: %w", task.ID, err)
		}
	}
	return nil
}

func (s *Service) listAllConnectionTasks(ctx context.Context, connectionID string) ([]domainvirtualization.Task, error) {
	var out []domainvirtualization.Task
	for page := 1; ; page++ {
		items, err := s.tasks.ListTasks(ctx, domainvirtualization.TaskFilter{ConnectionID: connectionID, Page: page, PageSize: 500})
		if err != nil {
			return nil, fmt.Errorf("list virtualization tasks for connection delete snapshot: %w", err)
		}
		out = append(out, items...)
		if len(items) < 500 {
			return out, nil
		}
	}
}

func (s *Service) listAllConnectionVMs(ctx context.Context, connectionID string) ([]domainvirtualization.VM, error) {
	var out []domainvirtualization.VM
	for page := 1; ; page++ {
		items, err := s.vms.ListVMs(ctx, domainvirtualization.VMFilter{ConnectionID: connectionID, Page: page, PageSize: 500})
		if err != nil {
			return nil, fmt.Errorf("list virtualization vms for connection delete snapshot: %w", err)
		}
		out = append(out, items...)
		if len(items) < 500 {
			return out, nil
		}
	}
}

func connectionDeleteSnapshot(connection domainvirtualization.Connection) map[string]any {
	sanitized := sanitizeConnection(connection)
	return map[string]any{
		"id":                  connection.ID,
		"provider":            connection.Provider,
		"name":                connection.Name,
		"endpoint":            connection.Endpoint,
		"kubernetesClusterId": connection.KubernetesClusterID,
		"defaultNamespace":    connection.DefaultNamespace,
		"enabled":             connection.Enabled,
		"verifyTls":           connection.VerifyTLS,
		"config":              cloneMap(sanitized.Config),
		"health":              cloneMap(connection.Health),
		"lastSyncedAt":        connection.LastSyncedAt,
	}
}

func vmDeleteSnapshot(vm domainvirtualization.VM) map[string]any {
	return map[string]any{
		"id":          vm.ID,
		"provider":    vm.Provider,
		"externalId":  vm.ExternalID,
		"name":        vm.Name,
		"namespace":   vm.Namespace,
		"status":      vm.Status,
		"powerState":  vm.PowerState,
		"nodeName":    vm.NodeName,
		"ipAddresses": slices.Clone(vm.IPAddresses),
		"config":      cloneMap(vm.Config),
		"raw":         cloneMap(vm.Raw),
	}
}

func vmDeleteSamples(items []domainvirtualization.VM) []domainvirtualization.ConnectionDeleteDependencySample {
	out := make([]domainvirtualization.ConnectionDeleteDependencySample, 0, len(items))
	for _, item := range items {
		out = append(out, domainvirtualization.ConnectionDeleteDependencySample{
			ID:         item.ID,
			Kind:       "vm",
			Name:       item.Name,
			ExternalID: item.ExternalID,
			Status:     firstNonEmpty(item.PowerState, item.Status),
			NodeName:   item.NodeName,
		})
	}
	return out
}

func imageDeleteSamples(items []domainvirtualization.Image) []domainvirtualization.ConnectionDeleteDependencySample {
	out := make([]domainvirtualization.ConnectionDeleteDependencySample, 0, len(items))
	for _, item := range items {
		out = append(out, domainvirtualization.ConnectionDeleteDependencySample{
			ID:         item.ID,
			Kind:       firstNonEmpty(stringValue(item.Config, "assetKind"), stringValue(item.Config, "sourceKind"), "image"),
			Name:       item.Name,
			ExternalID: item.ExternalID,
			Status:     item.Status,
		})
	}
	return out
}

func flavorDeleteSamples(items []domainvirtualization.Flavor) []domainvirtualization.ConnectionDeleteDependencySample {
	out := make([]domainvirtualization.ConnectionDeleteDependencySample, 0, len(items))
	for _, item := range items {
		out = append(out, domainvirtualization.ConnectionDeleteDependencySample{
			ID:         item.ID,
			Kind:       "flavor",
			Name:       item.Name,
			ExternalID: item.ExternalID,
			Status:     item.Status,
		})
	}
	return out
}

func taskDeleteSamples(items []domainvirtualization.Task) []domainvirtualization.ConnectionDeleteDependencySample {
	out := make([]domainvirtualization.ConnectionDeleteDependencySample, 0, len(items))
	for _, item := range items {
		out = append(out, domainvirtualization.ConnectionDeleteDependencySample{
			ID:       item.ID,
			Kind:     "task",
			Name:     item.TaskKind,
			Status:   item.Status,
			TaskKind: item.TaskKind,
			VMID:     item.VMID,
		})
	}
	return out
}

func normalizeProvider(provider string) string {
	return strings.ToLower(strings.TrimSpace(provider))
}

func normalizeAction(action string) (domainvirtualization.PowerAction, error) {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "start":
		return domainvirtualization.PowerActionStart, nil
	case "stop", "shutdown":
		return domainvirtualization.PowerActionStop, nil
	case "restart", "reboot":
		return domainvirtualization.PowerActionRestart, nil
	case "delete":
		return domainvirtualization.PowerActionDelete, nil
	case "resize":
		return "resize", nil
	default:
		return "", fmt.Errorf("%w: unsupported vm action %q", apperrors.ErrInvalidArgument, action)
	}
}

func mapNotFound(err error) error {
	if err == nil {
		return nil
	}
	return err
}

func stringValue(values map[string]any, key string) string {
	if values == nil {
		return ""
	}
	switch value := values[key].(type) {
	case string:
		return value
	case fmt.Stringer:
		return value.String()
	case float64:
		return fmt.Sprintf("%.0f", value)
	case int:
		return fmt.Sprintf("%d", value)
	case int64:
		return fmt.Sprintf("%d", value)
	default:
		return ""
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func cloneMap(values map[string]any) map[string]any {
	if values == nil {
		return nil
	}
	out := make(map[string]any, len(values))
	for key, value := range values {
		out[key] = value
	}
	return out
}

func compactCredential(values map[string]any) map[string]any {
	if len(values) == 0 {
		return nil
	}
	out := map[string]any{}
	for key, value := range values {
		switch typed := value.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				out[key] = typed
			}
		case nil:
			continue
		default:
			out[key] = value
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func mergeMaps(base map[string]any, patch map[string]any) map[string]any {
	out := cloneMap(base)
	if out == nil {
		out = map[string]any{}
	}
	for key, value := range patch {
		out[key] = value
	}
	return out
}

func flavorFromInput(input FlavorInput, id string) domainvirtualization.Flavor {
	cpu := input.CPUCores
	if cpu == 0 {
		cpu = input.CPU
	}
	memory := input.MemoryMB
	if memory == 0 {
		memory = input.MemoryMiB
	}
	disk := input.DiskGB
	if disk == 0 {
		disk = input.DiskGiB
	}
	status := "active"
	if input.Enabled != nil && !*input.Enabled {
		status = "disabled"
	}
	config := cloneMap(input.Config)
	if config == nil {
		config = map[string]any{}
	}
	if input.Description != "" {
		config["description"] = input.Description
	}
	if id == "" {
		id = strings.TrimSpace(input.ID)
	}
	externalID := firstNonEmpty(input.ExternalID, id, input.Name)
	return domainvirtualization.Flavor{
		ID:           id,
		Provider:     firstNonEmpty(normalizeProvider(input.Provider), "manual"),
		ConnectionID: strings.TrimSpace(input.ConnectionID),
		ExternalID:   externalID,
		Name:         strings.TrimSpace(input.Name),
		Status:       status,
		CPUCores:     cpu,
		MemoryMB:     memory,
		DiskGB:       disk,
		Config:       config,
	}
}

func (s *Service) imageFromInput(ctx context.Context, input ImageInput, id string) (domainvirtualization.Image, error) {
	connectionID := strings.TrimSpace(input.ConnectionID)
	if connectionID == "" {
		return domainvirtualization.Image{}, fmt.Errorf("%w: connectionId is required", apperrors.ErrInvalidArgument)
	}
	connection, err := s.connections.GetConnection(ctx, connectionID)
	if err != nil {
		return domainvirtualization.Image{}, mapNotFound(err)
	}
	if id == "" {
		id = strings.TrimSpace(input.ID)
	}
	config := cloneMap(input.Config)
	if config == nil {
		config = map[string]any{}
	}
	if input.Description != "" {
		config["description"] = input.Description
	}
	if input.SourceKind != "" {
		config["sourceKind"] = strings.TrimSpace(input.SourceKind)
	}
	if input.Namespace != "" {
		config["namespace"] = strings.TrimSpace(input.Namespace)
	}
	if input.StorageClass != "" {
		config["storageClass"] = strings.TrimSpace(input.StorageClass)
	}
	if input.URL != "" {
		config["url"] = strings.TrimSpace(input.URL)
	}
	sourceRef := firstNonEmpty(strings.TrimSpace(input.SourceRef), stringValue(config, "sourceRef"), input.ExternalID)
	if sourceRef != "" {
		config["sourceRef"] = sourceRef
	}
	sizeBytes := input.SizeBytes
	if sizeBytes == 0 && input.SizeGiB > 0 {
		sizeBytes = input.SizeGiB * 1024 * 1024 * 1024
	}
	externalID := firstNonEmpty(input.ExternalID, sourceRef, input.Name, id)
	status := firstNonEmpty(input.Status, "active")
	return domainvirtualization.Image{
		ID:           id,
		Provider:     firstNonEmpty(normalizeProvider(input.Provider), connection.Provider),
		ConnectionID: connection.ID,
		ExternalID:   externalID,
		Name:         strings.TrimSpace(input.Name),
		Status:       status,
		OSType:       strings.TrimSpace(input.OSType),
		Architecture: strings.TrimSpace(input.Architecture),
		SizeBytes:    sizeBytes,
		Config:       config,
		Raw:          map[string]any{"managedBy": "soha"},
	}, nil
}

func sourceModeForProvider(provider, templateID string, image domainvirtualization.Image) string {
	provider = normalizeProvider(provider)
	if provider == ProviderPVE {
		sourceKind := strings.ToLower(strings.TrimSpace(stringValue(image.Config, "sourceKind")))
		if strings.TrimSpace(templateID) != "" || sourceKind == "template" {
			return "template_clone"
		}
		if sourceKind == "qemu" || sourceKind == "vm" {
			return "vm_clone"
		}
		if sourceKind == "cloud_image" {
			return "cloud_image"
		}
		return "iso_install"
	}
	if strings.EqualFold(stringValue(image.Config, "sourceKind"), "pvc") {
		return "pvc_clone"
	}
	return "datasource_clone"
}

func normalizeArchitecture(value string) (string, error) {
	arch := strings.ToLower(strings.TrimSpace(value))
	arch = strings.TrimPrefix(arch, "linux/")
	switch arch {
	case "":
		return "", nil
	case "amd64", "x86_64", "x64", "x86":
		return "amd64", nil
	case "arm64", "aarch64":
		return "arm64", nil
	default:
		return "", fmt.Errorf("%w: architecture must be amd64 or arm64", apperrors.ErrInvalidArgument)
	}
}

func normalizedPageRequest(page, pageSize, limit int) (int, int) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = limit
	}
	if pageSize <= 0 {
		pageSize = 50
	}
	if pageSize > 500 {
		pageSize = 500
	}
	return page, pageSize
}

func pageOf[T any](items []T, total, page, pageSize int) domainvirtualization.Page[T] {
	page, pageSize = normalizedPageRequest(page, pageSize, 0)
	return domainvirtualization.Page[T]{Items: items, Total: total, Page: page, PageSize: pageSize}
}

func (s *Service) recordOperation(ctx context.Context, principal domainidentity.Principal, operationType, targetID, targetLabel, result, summary string, metadata map[string]any) {
	targetScope := map[string]any{"module": "virtualization"}
	if targetID != "" {
		targetScope["targetId"] = targetID
	}
	if targetLabel != "" {
		targetScope["targetLabel"] = targetLabel
	}
	cleanMetadata := sanitizeMetadata(metadata)
	if s.operations != nil {
		_ = s.operations.Record(ctx, operationentry.New(ctx, principal, operationType, targetScope, result, summary, cleanMetadata))
	}
	if s.audit == nil {
		return
	}
	meta := requestctx.FromContext(ctx)
	auditMetadata := sanitizeMetadata(cleanMetadata)
	auditMetadata["source"] = meta.Source
	if targetID != "" {
		auditMetadata["targetId"] = targetID
	}
	_ = s.audit.Record(ctx, domainaudit.Entry{
		ActorID: principal.UserID, ActorName: principal.UserName, Roles: principal.Roles, Teams: principal.Teams,
		ResourceKind: "Virtualization", ResourceName: firstNonEmpty(targetLabel, targetID), Action: operationType,
		Result: auditResult(result), Summary: summary,
		RequestPath: meta.Path, RequestMethod: meta.Method, RequestID: meta.RequestID, SourceIP: meta.SourceIP,
		Metadata: auditMetadata,
	})
}

func (s *Service) recordMutationFailure(ctx context.Context, principal domainidentity.Principal, operationType, targetID, targetLabel string, err error, metadata map[string]any) {
	if err == nil {
		return
	}
	result, code := mutationErrorResult(err)
	metadata = sanitizeMetadata(metadata)
	metadata["errorCode"] = code
	summary := "virtualization mutation failed"
	if result == "deny" {
		summary = "virtualization mutation denied"
	}
	s.recordOperation(ctx, principal, operationType, targetID, targetLabel, result, summary, metadata)
}

func mutationErrorResult(err error) (string, string) {
	switch {
	case errors.Is(err, apperrors.ErrAccessDenied), errors.Is(err, apperrors.ErrUnauthorized), errors.Is(err, apperrors.ErrMFARequired):
		return "deny", "access_denied"
	case errors.Is(err, apperrors.ErrInvalidArgument):
		return "failure", "invalid_argument"
	case errors.Is(err, apperrors.ErrConflict):
		return "failure", "conflict"
	case errors.Is(err, apperrors.ErrNotFound):
		return "failure", "not_found"
	case errors.Is(err, apperrors.ErrUnsupportedOperation), errors.Is(err, domainvirtualization.ErrUnsupported):
		return "failure", "unsupported"
	default:
		return "failure", "internal"
	}
}

func auditResult(result string) string {
	switch strings.TrimSpace(result) {
	case "success", TaskStatusSucceeded:
		return "success"
	case "deny":
		return "deny"
	default:
		return "failure"
	}
}

func sanitizeMetadata(metadata map[string]any) map[string]any {
	out := cloneMap(metadata)
	if out == nil {
		out = map[string]any{}
	}
	for _, key := range []string{"credential", "token", "tokenSecret", "ticket", "csrfToken", "password"} {
		delete(out, key)
	}
	return out
}

func payloadString(payload map[string]any, key string) string {
	return stringValue(payload, key)
}

func payloadInt(payload map[string]any, key string) int {
	switch value := payload[key].(type) {
	case int:
		return value
	case int64:
		return int(value)
	case float64:
		return int(value)
	default:
		return 0
	}
}

func taskTerminal(status string) bool {
	return slices.Contains([]string{TaskStatusSucceeded, TaskStatusFailed, TaskStatusCanceled, TaskStatusTimeout}, status)
}

func isCancelableTaskStatus(status string) bool {
	return slices.Contains([]string{TaskStatusQueued, TaskStatusRunning, TaskStatusCanceling}, strings.TrimSpace(status))
}

func cancelableFailedCreation(task domainvirtualization.Task) bool {
	return vmCreateMayHaveDispatched(task) && (task.Status == TaskStatusFailed || task.Status == TaskStatusTimeout)
}

func isUnsupported(err error) bool {
	return errors.Is(err, domainvirtualization.ErrUnsupported)
}

func newID() string {
	return uuid.NewString()
}
