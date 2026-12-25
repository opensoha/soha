package docker

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaigateway "github.com/opensoha/soha/internal/domain/aigateway"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domaindocker "github.com/opensoha/soha/internal/domain/docker"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainoperation "github.com/opensoha/soha/internal/domain/operation"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/idempotency"
	"github.com/opensoha/soha/internal/platform/keyring"
	"github.com/opensoha/soha/internal/platform/operationentry"
	"github.com/opensoha/soha/internal/platform/requestctx"
	"sigs.k8s.io/yaml"
)

const (
	OperationKindHostProvision  = "host_provision"
	OperationKindContainerStart = "container_start"
	OperationKindProjectDeploy  = "project_deploy"
	OperationKindServiceAction  = "service_action"
	OperationKindPortReserve    = "port_reserve"
	OperationKindHostSync       = "host_sync"
	OperationStatusQueued       = "queued"
	OperationStatusRunning      = "running"
	OperationStatusCompleted    = "completed"
	OperationStatusFailed       = "failed"
	OperationStatusCanceled     = "canceled"
	OperationStatusCanceling    = "canceling"
	OperationStatusTimeout      = "callback_timeout"
	HostStatusVMReady           = "vm_ready"
	HostStatusWaitingAgent      = "provisioned_waiting_agent"
	HostStatusAgentBootstrap    = "agent_bootstrapping"
	HostStatusAgentRegistered   = "agent_registered"
	HostStatusDockerReady       = "docker_ready"
	HostStatusAgentFailed       = "agent_failed"
	defaultOperationMaxRetries  = 1
	defaultOperationTimeout     = 1800
	maxRemoteComposeBytes       = 1 << 20
	remoteComposeTimeout        = 30 * time.Second
)

type Repository = domaindocker.Repository

type OperationRecorder interface {
	Record(context.Context, domainoperation.Entry) error
}

type AuditRecorder interface {
	Record(context.Context, domainaudit.Entry) error
}

type LogStreamTicketIssuer interface {
	IssueStreamTicket(context.Context, domainidentity.Principal, domainidentity.AccessContext, domainidentity.StreamTicketRequest) (domainidentity.StreamTicket, error)
}

type HostProvisionInput struct {
	RequireCapacity   bool
	IdempotencyKey    string
	ConnectionID      string
	Name              string
	Architecture      string
	CPU               int
	MemoryMiB         int
	DiskGiB           int
	BootImageID       string
	ImageID           string
	FlavorID          string
	Network           string
	CloudInit         string
	GuestAccess       *sohaapi.VirtualMachineGuestAccessInput
	StartAfterCreate  bool
	TemplateID        string
	ProviderParams    map[string]any
	ProviderExtraJSON map[string]any
}

type HostProvisionTask struct {
	ID           string
	Provider     string
	ConnectionID string
	Status       string
	VMID         string
	VMName       string
	Result       map[string]any
}

type OperationMutationInput struct {
	IdempotencyKey string
	Reason         string
}

type HostProvisioner interface {
	ProvisionDockerHost(context.Context, domainidentity.Principal, HostProvisionInput) (HostProvisionTask, error)
}

type HostProvisionTaskReader interface {
	GetProvisionTask(context.Context, string) (HostProvisionTask, error)
}

type HostProvisionTaskController interface {
	CancelProvisionTask(context.Context, domainidentity.Principal, string) (HostProvisionTask, error)
	RetryProvisionTask(context.Context, domainidentity.Principal, string) (HostProvisionTask, error)
}

type Option func(*Service)

type ComposeSourceFetcher func(context.Context, string) (io.ReadCloser, error)

func WithHostProvisioner(provisioner HostProvisioner) Option {
	return func(s *Service) {
		s.hostProvisioner = provisioner
	}
}

func WithRuntimeBearerToken(token string) Option {
	return func(s *Service) {
		s.runtimeBearerToken = strings.TrimSpace(token)
	}
}

// Enable only after every Core and Docker runner supports the protocol.
// Disabling prevents new opt-ins; existing bound projects never downgrade.
func WithRuntimeIdentityV1(enabled bool) Option {
	return func(s *Service) { s.runtimeIdentityV1 = enabled }
}

func WithCredentialEncryptionKeys(keys keyring.Ring) Option {
	return func(s *Service) {
		s.credentialEncryptionKeys = keys
	}
}

func WithAccessURLResolver(resolver AccessURLResolver) Option {
	return func(s *Service) { s.accessURL = resolver }
}

func WithAudit(audit AuditRecorder) Option {
	return func(s *Service) { s.audit = audit }
}

func WithLogStreamTickets(tickets LogStreamTicketIssuer) Option {
	return func(s *Service) { s.logStreamTickets = tickets }
}

func WithComposeSourceFetcher(fetcher ComposeSourceFetcher) Option {
	return func(s *Service) { s.composeSourceFetcher = fetcher }
}

func WithAtomicHostCreation(apply func(context.Context, string, func(context.Context) error) error) Option {
	return func(s *Service) { s.atomicHostCreation = apply }
}

type Service struct {
	contentDLP                ContentDLP
	volumeReads               chan struct{}
	executionMu               sync.RWMutex
	executionPrincipals       func(context.Context, string, string) (domainidentity.Principal, error)
	authorizeGatewayExecution func(context.Context, domainidentity.Principal, domainaigateway.ExecutionAuthorization) error
	repo                      Repository
	permissions               *appaccess.PermissionResolver
	operations                OperationRecorder
	audit                     AuditRecorder
	logStreamTickets          LogStreamTicketIssuer
	hostProvisioner           HostProvisioner
	runtimeBearerToken        string
	runtimeIdentityV1         bool
	credentialEncryptionKeys  keyring.Ring
	accessURL                 AccessURLResolver
	composeSourceFetcher      ComposeSourceFetcher
	atomicHostCreation        func(context.Context, string, func(context.Context) error) error
}

func New(repo Repository, permissions *appaccess.PermissionResolver, operations OperationRecorder, opts ...Option) *Service {
	service := &Service{repo: repo, permissions: permissions, operations: operations, volumeReads: make(chan struct{}, 8)}
	for _, opt := range opts {
		opt(service)
	}
	return service
}

func (s *Service) ListHosts(ctx context.Context, principal domainidentity.Principal, filter domaindocker.HostFilter) (domaindocker.Page[domaindocker.Host], error) {
	if err := s.authorize(ctx, principal, appaccess.PermDockerHostsView); err != nil {
		return domaindocker.Page[domaindocker.Host]{}, err
	}
	s.reconcileHostProvisionOperations(ctx)
	items, err := s.repo.ListHosts(ctx, filter)
	if err != nil {
		return domaindocker.Page[domaindocker.Host]{}, err
	}
	total, err := s.repo.CountHosts(ctx, filter)
	if err != nil {
		return domaindocker.Page[domaindocker.Host]{}, err
	}
	return pageOf(items, total, filter.Page, filter.PageSize), nil
}

func (s *Service) GetHost(ctx context.Context, principal domainidentity.Principal, id string) (domaindocker.Host, error) {
	if err := s.authorize(ctx, principal, appaccess.PermDockerHostsView); err != nil {
		return domaindocker.Host{}, err
	}
	s.reconcileHostProvisionOperations(ctx)
	return s.repo.GetHost(ctx, id)
}

func (s *Service) CreateHost(ctx context.Context, principal domainidentity.Principal, input domaindocker.HostInput) (_ domaindocker.Host, retErr error) {
	defer func() {
		s.recordMutationFailure(ctx, principal, "docker.host.create", input.ID, input.Name, retErr, nil)
	}()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermDockerHostsManage, "create")); err != nil {
		return domaindocker.Host{}, err
	}
	if err := validateHostInput(input); err != nil {
		return domaindocker.Host{}, err
	}
	item, err := s.repo.CreateHost(ctx, input)
	if err != nil {
		return domaindocker.Host{}, err
	}
	s.recordOperation(ctx, principal, "docker.host.create", item.ID, item.Name, "success", "created docker host", nil)
	return item, nil
}

func (s *Service) UpdateHost(ctx context.Context, principal domainidentity.Principal, id string, input domaindocker.HostInput) (_ domaindocker.Host, retErr error) {
	defer func() { s.recordMutationFailure(ctx, principal, "docker.host.update", id, input.Name, retErr, nil) }()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermDockerHostsManage, "update")); err != nil {
		return domaindocker.Host{}, err
	}
	if err := validateHostInput(input); err != nil {
		return domaindocker.Host{}, err
	}
	current, err := s.repo.GetHost(ctx, id)
	if err != nil {
		return domaindocker.Host{}, err
	}
	input.Status = current.Status
	input.AgentID = current.AgentID
	input.AgentVersion = current.AgentVersion
	input.DockerVersion = current.DockerVersion
	input.ComposeVersion = current.ComposeVersion
	input.Architecture = current.Architecture
	input.IPAddress = current.IPAddress
	item, err := s.repo.UpdateHost(ctx, id, input)
	if err != nil {
		return domaindocker.Host{}, err
	}
	s.recordOperation(ctx, principal, "docker.host.update", item.ID, item.Name, "success", "updated docker host", nil)
	return item, nil
}

func (s *Service) DeleteHost(ctx context.Context, principal domainidentity.Principal, id string) (retErr error) {
	defer func() { s.recordMutationFailure(ctx, principal, "docker.host.delete", id, id, retErr, nil) }()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermDockerHostsManage, "delete")); err != nil {
		return err
	}
	current, _ := s.repo.GetHost(ctx, id)
	if err := s.repo.DeleteHost(ctx, id); err != nil {
		return err
	}
	s.recordOperation(ctx, principal, "docker.host.delete", id, firstNonEmpty(current.Name, id), "success", "deleted docker host", nil)
	return nil
}

func (s *Service) PlanQuickCreateHost(ctx context.Context, principal domainidentity.Principal, input domaindocker.QuickCreateHostInput) (domainoperation.Plan, error) {
	for _, permission := range []string{appaccess.PermDockerHostsView, appaccess.PermVirtualizationVMsView} {
		if err := s.authorize(ctx, principal, permission); err != nil {
			return domainoperation.Plan{}, err
		}
	}
	input, architecture, err := s.prepareQuickCreateHost(input)
	if err != nil {
		return domainoperation.Plan{}, err
	}
	if err := domaindocker.CheckScope(ctx, map[string]string{"resourceKind": "docker.host", "virtualizationConnectionId": input.VirtualizationConnectionID}); err != nil {
		return domainoperation.Plan{}, err
	}
	_, inputHash, err := idempotency.Derive("docker.host.quick_create.plan", "", "plan", input)
	if err != nil {
		return domainoperation.Plan{}, fmt.Errorf("hash Docker host quick-create plan: %w", err)
	}
	changes := []domainoperation.PlanChange{{
		Action: "create", Resource: "docker.host", Summary: "create Docker host " + input.Name,
	}}
	if strings.TrimSpace(input.VirtualizationConnectionID) != "" {
		changes = append(changes, domainoperation.PlanChange{
			Action: "create", Resource: "virtualization.vm", Summary: "provision host VM on " + input.VirtualizationConnectionID,
			SensitiveValuesRedacted: strings.TrimSpace(s.quickCreateCloudInitRaw(input)) != "",
		})
	}
	warnings := []string{}
	if architecture == "" {
		warnings = append(warnings, "host architecture will be detected by the runtime")
	}
	return domainoperation.Plan{
		Capability: "docker.hosts.quick_create.trigger", Target: input.Name, Ready: true,
		RiskLevel: "execute", RequiresApproval: true, InputHash: inputHash, Changes: changes, Warnings: warnings,
	}, nil
}

func (s *Service) QuickCreateHost(ctx context.Context, principal domainidentity.Principal, input domaindocker.QuickCreateHostInput) (_ domaindocker.Operation, retErr error) {
	if s.atomicHostCreation == nil {
		if input.RequireCapacity {
			return domaindocker.Operation{}, fmt.Errorf("%w: atomic Docker host creation is unavailable", apperrors.ErrConflict)
		}
		return s.quickCreateHost(ctx, principal, input)
	}
	key := firstNonEmpty(principal.UserID, principal.UserName) + "/" + input.IdempotencyKey
	if input.IdempotencyKey == "" {
		key = uuid.NewString()
	}
	var created domaindocker.Operation
	err := s.atomicHostCreation(ctx, key, func(txCtx context.Context) error {
		var err error
		created, err = s.quickCreateHost(txCtx, principal, input)
		return err
	})
	if err != nil {
		s.recordMutationFailure(ctx, principal, "docker.host.provision.enqueue", "", input.Name, err, nil)
	}
	return created, err
}

func (s *Service) quickCreateHost(ctx context.Context, principal domainidentity.Principal, input domaindocker.QuickCreateHostInput) (_ domaindocker.Operation, retErr error) {
	defer func() {
		s.recordMutationFailure(ctx, principal, "docker.host.provision.enqueue", "", input.Name, retErr, nil)
	}()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermDockerHostsManage, "create")); err != nil {
		return domaindocker.Operation{}, err
	}
	input, architecture, err := s.prepareQuickCreateHost(input)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	claim, err := operationClaimFor("docker.host.quick_create", principal, input.IdempotencyKey, input)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	if existing, found, err := s.findClaimedOperation(ctx, claim); err != nil || found {
		return existing, err
	}
	hostID, err := quickCreateHostIdentity(principal, input)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	if err := domaindocker.CheckScope(ctx, map[string]string{"resourceKind": "docker.host", "hostId": hostID, "virtualizationConnectionId": input.VirtualizationConnectionID}); err != nil {
		return domaindocker.Operation{}, err
	}
	hostConfig := quickCreateHostConfig(input.Config)
	if claim.inputHash != "" {
		hostConfig[idempotency.PayloadHashKey] = claim.inputHash
	}
	host, err := s.repo.CreateHost(ctx, domaindocker.HostInput{
		ID:   hostID,
		Name: input.Name, Status: "provisioning", Environment: input.Environment,
		Owner: firstNonEmpty(input.Owner, principal.UserName, principal.UserID), Team: input.Team,
		VirtualizationConnectionID: input.VirtualizationConnectionID, Architecture: architecture,
		CPUCoreCount: input.CPUCoreCount, MemoryBytes: input.MemoryBytes, DiskBytes: input.DiskBytes,
		AvailablePortStart: input.AvailablePortStart, AvailablePortEnd: input.AvailablePortEnd,
		Labels: input.Labels, Config: hostConfig,
	})
	if err != nil {
		if claim.id != "" {
			if existing, found, lookupErr := s.findClaimedOperation(ctx, claim); found || lookupErr != nil {
				return existing, lookupErr
			}
			return domaindocker.Operation{}, fmt.Errorf("%w: Docker host provisioning request is already in progress", apperrors.ErrConflict)
		}
		return domaindocker.Operation{}, err
	}
	cloudInit := s.quickCreateCloudInit(input, host.ID)
	vmTask, err := s.provisionQuickCreateHost(ctx, principal, input, host, architecture, cloudInit)
	if err != nil {
		_ = s.repo.DeleteHost(ctx, host.ID)
		return domaindocker.Operation{}, err
	}
	if vmTask != nil {
		host, err = s.attachQuickCreateTask(ctx, host, hostConfig, *vmTask)
		if err != nil {
			return domaindocker.Operation{}, err
		}
	}
	payload := map[string]any{
		"hostId": host.ID, "hostName": host.Name,
		"virtualizationConnectionId": strings.TrimSpace(input.VirtualizationConnectionID),
		"vmTemplateId":               strings.TrimSpace(input.VMTemplateID), "flavorId": strings.TrimSpace(input.FlavorID),
		"imageId": strings.TrimSpace(input.ImageID), "architecture": architecture,
		"network": strings.TrimSpace(input.Network), "cloudInitConfigured": cloudInit != "", "ttlSeconds": input.TTLSeconds,
	}
	if vmTask != nil {
		payload["virtualizationTaskId"] = vmTask.ID
		payload["virtualizationTaskStatus"] = vmTask.Status
		payload["virtualizationProvider"] = vmTask.Provider
	}
	task, err := s.enqueueClaimedOperation(ctx, principal, OperationKindHostProvision, host.ID, "", "", payload, claim)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	if vmTask != nil {
		task, err = s.markQuickCreateOperationRunning(ctx, task, *vmTask)
		if err != nil {
			return domaindocker.Operation{}, err
		}
	}
	s.recordOperation(ctx, principal, "docker.host.provision.enqueue", host.ID, host.Name, "success", "enqueued docker host provisioning", map[string]any{"operationId": task.ID})
	return domaindocker.WithOperationState(task, time.Now().UTC()), nil
}

func quickCreateHostIdentity(principal domainidentity.Principal, input domaindocker.QuickCreateHostInput) (string, error) {
	if input.IdempotencyKey == "" {
		return "", nil
	}
	id, _, err := idempotency.Derive("docker.host.quick_create.host", firstNonEmpty(principal.UserID, principal.UserName), input.IdempotencyKey, input)
	return id, err
}

func (s *Service) prepareQuickCreateHost(input domaindocker.QuickCreateHostInput) (domaindocker.QuickCreateHostInput, string, error) {
	if strings.TrimSpace(input.Name) == "" {
		return input, "", fmt.Errorf("%w: docker host name is required", apperrors.ErrInvalidArgument)
	}
	architecture, err := normalizeArchitecture(input.Architecture)
	if err != nil {
		return input, "", err
	}
	if s.hostProvisioner != nil && strings.TrimSpace(input.VirtualizationConnectionID) != "" && strings.TrimSpace(s.quickCreateCloudInitRaw(input)) == "" {
		return input, "", fmt.Errorf("%w: docker quick-create requires cloudInit or config.providerParams.controlPlaneBaseURL with a runner token", apperrors.ErrInvalidArgument)
	}
	if input.AvailablePortStart < 0 || input.AvailablePortEnd < 0 || input.AvailablePortStart > 65535 || input.AvailablePortEnd > 65535 || (input.AvailablePortStart > 0 && input.AvailablePortEnd > 0 && input.AvailablePortStart > input.AvailablePortEnd) {
		return input, "", fmt.Errorf("%w: invalid available port range", apperrors.ErrInvalidArgument)
	}
	input.Architecture = architecture
	return input, architecture, nil
}

func (s *Service) provisionQuickCreateHost(ctx context.Context, principal domainidentity.Principal, input domaindocker.QuickCreateHostInput, host domaindocker.Host, architecture, cloudInit string) (*HostProvisionTask, error) {
	if s.hostProvisioner == nil || strings.TrimSpace(input.VirtualizationConnectionID) == "" {
		return nil, nil
	}
	providerParams := publicBootstrapConfig(mapValueAny(input.Config["providerParams"]))
	if _, exists := providerParams["dockerHostId"]; !exists && strings.TrimSpace(host.ID) != "" {
		providerParams["dockerHostId"] = host.ID
	}
	task, err := s.hostProvisioner.ProvisionDockerHost(ctx, principal, HostProvisionInput{
		RequireCapacity: input.RequireCapacity, IdempotencyKey: "docker-host/" + host.ID,
		ConnectionID: strings.TrimSpace(input.VirtualizationConnectionID), Name: strings.TrimSpace(input.Name), Architecture: architecture,
		CPU: input.CPUCoreCount, MemoryMiB: bytesToMiB(input.MemoryBytes), DiskGiB: bytesToGiB(input.DiskBytes),
		BootImageID: strings.TrimSpace(input.ImageID), ImageID: strings.TrimSpace(input.ImageID), FlavorID: strings.TrimSpace(input.FlavorID),
		Network: strings.TrimSpace(input.Network), CloudInit: cloudInit, GuestAccess: input.GuestAccess, StartAfterCreate: true, TemplateID: strings.TrimSpace(input.VMTemplateID),
		ProviderParams: providerParams, ProviderExtraJSON: mapValueAny(firstNonNil(input.Config["providerExtra"], input.Config["providerExtraJSON"])),
	})
	if err != nil {
		return nil, err
	}
	return &task, nil
}

func (s *Service) attachQuickCreateTask(ctx context.Context, host domaindocker.Host, config map[string]any, task HostProvisionTask) (domaindocker.Host, error) {
	config = mergeMap(config, map[string]any{"virtualizationTaskId": task.ID, "virtualizationTaskStatus": task.Status, "virtualizationProvider": task.Provider})
	updated, err := s.repo.UpdateHost(ctx, host.ID, domaindocker.HostInput{
		Name: host.Name, Status: host.Status, Environment: host.Environment, Owner: host.Owner, Team: host.Team,
		VirtualizationConnectionID: host.VirtualizationConnectionID, Architecture: host.Architecture,
		CPUCoreCount: host.CPUCoreCount, MemoryBytes: host.MemoryBytes, DiskBytes: host.DiskBytes,
		AvailablePortStart: host.AvailablePortStart, AvailablePortEnd: host.AvailablePortEnd, Labels: host.Labels, Config: config,
	})
	if err != nil {
		return host, err
	}
	return updated, nil
}

func (s *Service) markQuickCreateOperationRunning(ctx context.Context, operation domaindocker.Operation, task HostProvisionTask) (domaindocker.Operation, error) {
	now := time.Now().UTC()
	operation.Status = OperationStatusRunning
	operation.StartedAt = &now
	operation.LastHeartbeatAt = &now
	operation.Result = mergeMap(operation.Result, map[string]any{"virtualizationTaskId": task.ID, "virtualizationTaskStatus": task.Status, "message": "virtualization VM creation task enqueued"})
	updated, err := s.repo.UpdateOperation(ctx, operation)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	_ = s.repo.CreateOperationLog(ctx, domaindocker.OperationLog{ID: uuid.NewString(), OperationID: updated.ID, LogLevel: "info", Message: "virtualization VM creation task enqueued", Payload: map[string]any{"virtualizationTaskId": task.ID, "provider": task.Provider}})
	return updated, nil
}

func (s *Service) ListProjects(ctx context.Context, principal domainidentity.Principal, filter domaindocker.ProjectFilter) (domaindocker.Page[domaindocker.Project], error) {
	if err := s.authorize(ctx, principal, appaccess.PermDockerProjectsView); err != nil {
		return domaindocker.Page[domaindocker.Project]{}, err
	}
	items, err := s.repo.ListProjects(ctx, filter)
	if err != nil {
		return domaindocker.Page[domaindocker.Project]{}, err
	}
	total, err := s.repo.CountProjects(ctx, filter)
	if err != nil {
		return domaindocker.Page[domaindocker.Project]{}, err
	}
	return pageOf(items, total, filter.Page, filter.PageSize), nil
}

func (s *Service) GetProject(ctx context.Context, principal domainidentity.Principal, id string) (domaindocker.Project, error) {
	if err := s.authorize(ctx, principal, appaccess.PermDockerProjectsView); err != nil {
		return domaindocker.Project{}, err
	}
	return s.repo.GetProject(ctx, id)
}

func (s *Service) CreateProject(ctx context.Context, principal domainidentity.Principal, input domaindocker.ProjectInput) (_ domaindocker.Project, retErr error) {
	defer func() {
		s.recordMutationFailure(ctx, principal, "docker.project.create", input.ID, input.Name, retErr, nil)
	}()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermDockerProjectsManage, "create")); err != nil {
		return domaindocker.Project{}, err
	}
	input.RuntimeIdentityVersion = 0
	if s.runtimeIdentityV1 {
		input.RuntimeIdentityVersion = 1
	}
	if input.IdempotencyKey != "" {
		return s.createProjectIdempotent(ctx, principal, input)
	}
	writer, ok := s.repo.(ProjectConfigurationWriter)
	if !ok {
		return domaindocker.Project{}, fmt.Errorf("%w: atomic Docker project configuration writer unavailable", apperrors.ErrUnsupportedOperation)
	}
	if err := s.resolveRemoteCompose(ctx, &input); err != nil {
		return domaindocker.Project{}, err
	}
	if err := validateProjectInput(input); err != nil {
		return domaindocker.Project{}, err
	}
	if _, err := s.repo.GetHost(ctx, input.HostID); err != nil {
		return domaindocker.Project{}, fmt.Errorf("%w: docker host %s", apperrors.ErrNotFound, strings.TrimSpace(input.HostID))
	}
	item, err := writer.CreateProjectConfiguration(ctx, input, composeServiceNames(input.ComposeContent))
	if err != nil {
		return domaindocker.Project{}, err
	}
	s.recordOperation(ctx, principal, "docker.project.create", item.ID, item.Name, "success", "created docker compose project", nil)
	return item, nil
}

func (s *Service) UpdateProject(ctx context.Context, principal domainidentity.Principal, id string, input domaindocker.ProjectInput) (_ domaindocker.Project, retErr error) {
	if input.IdempotencyKey != "" {
		return domaindocker.Project{}, fmt.Errorf("%w: idempotencyKey is only supported for creation", apperrors.ErrInvalidArgument)
	}
	defer func() { s.recordMutationFailure(ctx, principal, "docker.project.update", id, input.Name, retErr, nil) }()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermDockerProjectsManage, "update")); err != nil {
		return domaindocker.Project{}, err
	}
	writer, ok := s.repo.(ProjectConfigurationWriter)
	if !ok {
		return domaindocker.Project{}, fmt.Errorf("%w: atomic Docker project configuration writer unavailable", apperrors.ErrUnsupportedOperation)
	}
	if err := s.resolveRemoteCompose(ctx, &input); err != nil {
		return domaindocker.Project{}, err
	}
	if err := validateProjectInput(input); err != nil {
		return domaindocker.Project{}, err
	}
	item, err := writer.UpdateProjectConfiguration(ctx, id, input, composeServiceNames(input.ComposeContent))
	if err != nil {
		return domaindocker.Project{}, err
	}
	s.recordOperation(ctx, principal, "docker.project.update", item.ID, item.Name, "success", "updated docker compose project", nil)
	return item, nil
}

func (s *Service) DeleteProject(ctx context.Context, principal domainidentity.Principal, id string) (retErr error) {
	defer func() { s.recordMutationFailure(ctx, principal, "docker.project.delete", id, id, retErr, nil) }()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermDockerProjectsManage, "delete")); err != nil {
		return err
	}
	current, _ := s.repo.GetProject(ctx, id)
	if err := s.repo.DeleteProject(ctx, id); err != nil {
		return err
	}
	s.recordOperation(ctx, principal, "docker.project.delete", id, firstNonEmpty(current.Name, id), "success", "deleted docker compose project", nil)
	return nil
}

func (s *Service) PlanProjectDeploy(ctx context.Context, principal domainidentity.Principal, id string, input domaindocker.ProjectDeployInput) (domainoperation.Plan, error) {
	if err := s.authorize(ctx, principal, appaccess.PermDockerProjectsView); err != nil {
		return domainoperation.Plan{}, err
	}
	project, action, err := s.prepareProjectDeploy(ctx, id, input.Action)
	if err != nil {
		return domainoperation.Plan{}, err
	}
	conditions, err := s.projectDeployPlanBinding(ctx, project)
	if err != nil {
		return domainoperation.Plan{}, err
	}
	input.Action, input.Preconditions = action, conditions
	_, inputHash, err := idempotency.Derive("docker.project.deploy.plan:"+project.ID, "", "plan", input)
	if err != nil {
		return domainoperation.Plan{}, fmt.Errorf("hash Docker project deploy plan: %w", err)
	}
	return domainoperation.Plan{
		Capability: "docker.projects.deploy.trigger", Target: project.ID, Ready: true,
		RiskLevel: "execute", RequiresApproval: true, InputHash: inputHash, DockerProjectDeploy: conditions,
		Changes: []domainoperation.PlanChange{{Action: action, Resource: "docker.compose.project", Summary: action + " project " + project.Name, SensitiveValuesRedacted: strings.TrimSpace(project.EnvContent) != ""}},
	}, nil
}

func (s *Service) DeployProject(ctx context.Context, principal domainidentity.Principal, id string, input domaindocker.ProjectDeployInput) (_ domaindocker.Operation, retErr error) {
	defer func() {
		s.recordMutationFailure(ctx, principal, "docker.project.deploy.enqueue", id, id, retErr, map[string]any{"action": input.Action})
	}()
	if err := s.authorize(ctx, principal, appaccess.PermDockerProjectsDeploy); err != nil {
		return domaindocker.Operation{}, err
	}
	if input.Preconditions != nil {
		return s.deployReviewedProject(ctx, principal, id, input)
	}
	project, normalizedAction, err := s.prepareProjectDeploy(ctx, id, input.Action)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	task, err := s.enqueueIdempotentOperation(ctx, "docker.project.deploy:"+project.ID, principal, input.IdempotencyKey, input, OperationKindProjectDeploy, project.HostID, project.ID, "", buildProjectDeployPayload(project, normalizedAction))
	if err != nil {
		return domaindocker.Operation{}, err
	}
	s.recordOperation(ctx, principal, "docker.project.deploy.enqueue", project.ID, project.Name, "success", "enqueued docker compose action", map[string]any{"operationId": task.ID, "action": normalizedAction})
	return domaindocker.WithOperationState(task, time.Now().UTC()), nil
}

func (s *Service) prepareProjectDeploy(ctx context.Context, id, action string) (domaindocker.Project, string, error) {
	project, err := s.repo.GetProject(ctx, id)
	if err != nil {
		return domaindocker.Project{}, "", err
	}
	if err := checkProjectScope(ctx, project); err != nil {
		return domaindocker.Project{}, "", err
	}
	normalizedAction := strings.TrimSpace(action)
	if normalizedAction == "" {
		normalizedAction = "deploy"
	}
	if !slices.Contains([]string{"deploy", "redeploy", "start", "stop", "restart", "down", "pull", "build", "destroy"}, normalizedAction) {
		return domaindocker.Project{}, "", fmt.Errorf("%w: unsupported compose action %s", apperrors.ErrInvalidArgument, normalizedAction)
	}
	if project.RuntimeIdentityVersion != 0 {
		if _, err := s.bindProjectRuntimePayload(ctx, project.HostID, project.ID, buildProjectDeployPayload(project, normalizedAction)); err != nil {
			return domaindocker.Project{}, "", fmt.Errorf("%w: identity-bound Compose configuration is unsupported", apperrors.ErrInvalidArgument)
		}
	}
	return project, normalizedAction, nil
}

func buildProjectDeployPayload(project domaindocker.Project, action string) map[string]any {
	payload := map[string]any{
		"action":         action,
		"composeContent": project.ComposeContent,
		"envContent":     project.EnvContent,
		"projectSlug":    project.Slug,
	}
	if action != "redeploy" || !slices.Contains([]string{"single_container", "git_dockerfile"}, project.SourceKind) {
		return payload
	}
	payload["sourceKind"] = project.SourceKind
	for _, key := range []string{"image", "architecture", "platform", "gitBuild"} {
		if value, ok := project.Config[key]; ok {
			payload[key] = value
		}
	}
	return payload
}

func (s *Service) StartContainer(ctx context.Context, principal domainidentity.Principal, input domaindocker.ContainerStartInput) (_ domaindocker.Operation, retErr error) {
	defer func() {
		s.recordMutationFailure(ctx, principal, "docker.container.start.enqueue", input.HostID, input.Name, retErr, nil)
	}()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermDockerServicesManage, "start")); err != nil {
		return domaindocker.Operation{}, err
	}
	if err := validateContainerStartInput(input); err != nil {
		return domaindocker.Operation{}, err
	}
	host, err := s.repo.GetHost(ctx, input.HostID)
	if err != nil {
		return domaindocker.Operation{}, fmt.Errorf("%w: docker host %s", apperrors.ErrNotFound, strings.TrimSpace(input.HostID))
	}
	createInput, err := s.prepareContainerStart(ctx, principal, input, host)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	created, err := s.repo.CreateContainerStart(ctx, createInput)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	_ = s.repo.CreateOperationLog(ctx, domaindocker.OperationLog{
		ID:          uuid.NewString(),
		OperationID: created.Operation.ID,
		LogLevel:    "info",
		Message:     "operation queued by control plane",
		Payload:     map[string]any{"kind": OperationKindContainerStart},
		CreatedAt:   time.Now().UTC(),
	})
	s.recordOperation(ctx, principal, "docker.container.start.enqueue", created.Project.ID, created.Project.Name, "success", "enqueued single container start", map[string]any{"operationId": created.Operation.ID, "serviceId": created.Service.ID, "portMappingId": created.PortMapping.ID, "portMappingCount": len(created.PortMappings), "domainName": created.PortMapping.DomainName})
	return domaindocker.WithOperationState(created.Operation, time.Now().UTC()), nil
}

type containerStartPlan struct {
	input         domaindocker.ContainerStartInput
	serviceName   string
	architecture  string
	ports         []domaindocker.ContainerPortInput
	volumes       []domaindocker.ContainerVolumeInput
	envVars       []domaindocker.ContainerEnvironmentVariableInput
	resources     domaindocker.ContainerResourceInput
	compose       string
	portInputs    []domaindocker.PortMappingInput
	portSummaries []map[string]any
}

func (s *Service) prepareContainerStart(ctx context.Context, principal domainidentity.Principal, input domaindocker.ContainerStartInput, host domaindocker.Host) (domaindocker.ContainerStartCreateInput, error) {
	plan, err := s.normalizeContainerStart(ctx, principal, input, host)
	if err != nil {
		return domaindocker.ContainerStartCreateInput{}, err
	}
	project := buildContainerStartProject(plan)
	if s.runtimeIdentityV1 {
		project.RuntimeIdentityVersion = 1
	}
	service := buildContainerStartService(plan)
	return domaindocker.ContainerStartCreateInput{
		Project:      project,
		Service:      service,
		PortMappings: plan.portInputs,
		Operation: domaindocker.OperationInput{
			HostID:         plan.input.HostID,
			OperationKind:  OperationKindContainerStart,
			Status:         OperationStatusQueued,
			RequestedBy:    firstNonEmpty(principal.UserID, principal.UserName),
			MaxRetries:     defaultOperationMaxRetries,
			TimeoutSeconds: defaultOperationTimeout,
			Payload:        buildContainerStartOperationPayload(plan, project, service),
		},
	}, nil
}

func (s *Service) normalizeContainerStart(ctx context.Context, principal domainidentity.Principal, input domaindocker.ContainerStartInput, host domaindocker.Host) (containerStartPlan, error) {
	input.SourceKind = normalizedContainerSourceKind(input.SourceKind)
	if input.SourceKind == "git_dockerfile" {
		input.GitBuild = normalizeContainerGitBuild(input.GitBuild)
		if strings.TrimSpace(input.ImagePullPolicy) == "" {
			input.ImagePullPolicy = "never"
		}
	}
	architecture, err := normalizeArchitecture(input.Architecture)
	if err != nil {
		return containerStartPlan{}, err
	}
	if architecture == "" {
		architecture = strings.TrimSpace(host.Architecture)
	}
	ports, err := normalizeContainerPorts(input)
	if err != nil {
		return containerStartPlan{}, err
	}
	volumes, err := normalizeContainerVolumes(input.Volumes)
	if err != nil {
		return containerStartPlan{}, err
	}
	envVars, err := normalizeContainerEnvironmentVariables(input.EnvironmentVariables)
	if err != nil {
		return containerStartPlan{}, err
	}
	input.RestartPolicy = normalizedRestartPolicy(input.RestartPolicy)
	input.Owner = firstNonEmpty(input.Owner, principal.UserName, principal.UserID)
	serviceName := NormalizeSlug(input.Name)
	portInputs, portSummaries, err := s.prepareContainerPorts(ctx, input, serviceName, ports, host)
	if err != nil {
		return containerStartPlan{}, err
	}
	resources := normalizeContainerResources(input.Resources)
	compose, err := singleContainerComposeContent(serviceName, input, ports, volumes, envVars, resources, architecture)
	if err != nil {
		return containerStartPlan{}, err
	}
	return containerStartPlan{input: input, serviceName: serviceName, architecture: architecture, ports: ports, volumes: volumes, envVars: envVars, resources: resources, compose: compose, portInputs: portInputs, portSummaries: portSummaries}, nil
}

func (s *Service) prepareContainerPorts(ctx context.Context, input domaindocker.ContainerStartInput, serviceName string, ports []domaindocker.ContainerPortInput, host domaindocker.Host) ([]domaindocker.PortMappingInput, []map[string]any, error) {
	seen := make(map[string]struct{}, len(ports))
	inputs := make([]domaindocker.PortMappingInput, 0, len(ports))
	summaries := make([]map[string]any, 0, len(ports))
	for _, port := range ports {
		key := strings.Join([]string{input.HostID, firstNonEmpty(port.HostIP, "0.0.0.0"), strconv.Itoa(port.HostPort), normalizedProtocol(port.Protocol)}, "|")
		if _, ok := seen[key]; ok {
			return nil, nil, fmt.Errorf("%w: duplicate host port %d/%s in request", apperrors.ErrInvalidArgument, port.HostPort, normalizedProtocol(port.Protocol))
		}
		seen[key] = struct{}{}
		portInput := portMappingInputForContainer(input, serviceName, port, host, uuid.NewString())
		if err := s.validatePortMapping(ctx, portInput, ""); err != nil {
			return nil, nil, err
		}
		inputs = append(inputs, portInput)
		summaries = append(summaries, map[string]any{"id": portInput.ID, "name": firstNonEmpty(port.Name, input.Name), "hostIp": portInput.HostIP, "hostPort": portInput.HostPort, "containerPort": portInput.ContainerPort, "protocol": portInput.Protocol, "accessUrl": portInput.AccessURL, "domainName": portInput.DomainName})
	}
	return inputs, summaries, nil
}

func buildContainerStartProject(plan containerStartPlan) domaindocker.ProjectInput {
	primary := plan.ports[0]
	sourceKind := containerProjectSourceKind(plan.input)
	config := map[string]any{
		"sourceKind": sourceKind, "serviceName": plan.serviceName, "image": plan.input.Image, "architecture": plan.architecture,
		"platform": dockerPlatformForArchitecture(plan.architecture), "ports": containerPortMaps(plan.ports), "volumes": containerVolumeMaps(plan.volumes),
		"environmentVariables": containerEnvironmentVariableMaps(plan.envVars), "resources": containerResourceMap(plan.resources),
		"containerPort": primary.ContainerPort, "hostPort": primary.HostPort, "protocol": primary.Protocol, "domainName": primary.DomainName,
		"domainScheme": primary.DomainScheme, "domainTlsEnabled": primary.DomainTLSEnabled,
	}
	if gitBuild := containerGitBuildMap(plan.input.GitBuild); gitBuild != nil {
		config["gitBuild"] = gitBuild
	}
	return domaindocker.ProjectInput{
		HostID: plan.input.HostID, Name: plan.input.Name, Slug: plan.serviceName,
		Description: "Single container: " + strings.TrimSpace(plan.input.Image), Environment: plan.input.Environment,
		Owner: plan.input.Owner, Team: plan.input.Team, SourceKind: sourceKind, ComposeContent: plan.compose,
		EnvContent: plan.input.EnvContent, Status: "defined", DesiredState: "running", TTLSeconds: plan.input.TTLSeconds, Labels: plan.input.Labels,
		Config: mergeMap(plan.input.Config, config),
	}
}

func buildContainerStartService(plan containerStartPlan) domaindocker.ServiceInput {
	primary := plan.ports[0]
	config := map[string]any{
		"sourceKind": containerProjectSourceKind(plan.input), "architecture": plan.architecture, "platform": dockerPlatformForArchitecture(plan.architecture),
		"containerPort": primary.ContainerPort, "hostPort": primary.HostPort, "protocol": primary.Protocol, "domainName": primary.DomainName,
		"ports": containerPortMaps(plan.ports), "volumes": containerVolumeMaps(plan.volumes), "resources": containerResourceMap(plan.resources),
	}
	if gitBuild := containerGitBuildMap(plan.input.GitBuild); gitBuild != nil {
		config["gitBuild"] = gitBuild
	}
	return domaindocker.ServiceInput{HostID: plan.input.HostID, Name: plan.serviceName, Image: plan.input.Image, Status: "defined", Config: config}
}

func buildContainerStartOperationPayload(plan containerStartPlan, project domaindocker.ProjectInput, service domaindocker.ServiceInput) map[string]any {
	primary := plan.ports[0]
	payload := map[string]any{
		"action": "deploy", "sourceKind": containerProjectSourceKind(plan.input), "projectSlug": project.Slug, "serviceName": service.Name,
		"composeContent": project.ComposeContent, "envContent": project.EnvContent, "image": plan.input.Image, "architecture": plan.architecture,
		"platform": dockerPlatformForArchitecture(plan.architecture), "ports": containerPortMaps(plan.ports), "volumes": containerVolumeMaps(plan.volumes),
		"resources": containerResourceMap(plan.resources), "portMappingId": plan.portInputs[0].ID, "portMappings": plan.portSummaries,
		"accessUrl": plan.portInputs[0].AccessURL, "domainName": primary.DomainName,
	}
	if gitBuild := containerGitBuildMap(plan.input.GitBuild); gitBuild != nil {
		payload["gitBuild"] = gitBuild
	}
	return payload
}

func (s *Service) ListServices(ctx context.Context, principal domainidentity.Principal, filter domaindocker.ServiceFilter) (domaindocker.Page[domaindocker.Service], error) {
	if err := s.authorize(ctx, principal, appaccess.PermDockerServicesView); err != nil {
		return domaindocker.Page[domaindocker.Service]{}, err
	}
	items, err := s.repo.ListServices(ctx, filter)
	if err != nil {
		return domaindocker.Page[domaindocker.Service]{}, err
	}
	total, err := s.repo.CountServices(ctx, filter)
	if err != nil {
		return domaindocker.Page[domaindocker.Service]{}, err
	}
	return pageOf(items, total, filter.Page, filter.PageSize), nil
}

func (s *Service) ServiceAction(ctx context.Context, principal domainidentity.Principal, id string, input domaindocker.ServiceActionInput) (_ domaindocker.Operation, retErr error) {
	defer func() {
		s.recordMutationFailure(ctx, principal, "docker.service.action.enqueue", id, id, retErr, map[string]any{"action": input.Action})
	}()
	normalizedAction := strings.TrimSpace(input.Action)
	if normalizedAction == "logs" {
		return domaindocker.Operation{}, fmt.Errorf("%w: logs are read directly via /docker/projects/{projectID}/logs/query, not queued as a service action", apperrors.ErrInvalidArgument)
	}
	if !slices.Contains([]string{"restart", "start", "stop"}, normalizedAction) {
		return domaindocker.Operation{}, fmt.Errorf("%w: unsupported service action %s", apperrors.ErrInvalidArgument, normalizedAction)
	}
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermDockerServicesManage, normalizedAction)); err != nil {
		return domaindocker.Operation{}, err
	}
	service, err := s.repo.GetService(ctx, id)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	project, err := s.repo.GetProject(ctx, service.ProjectID)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	if err := checkServiceProject(ctx, service, project); err != nil {
		return domaindocker.Operation{}, err
	}
	payload := map[string]any{"action": normalizedAction, "serviceName": service.Name, "composeContent": project.ComposeContent, "envContent": project.EnvContent, "projectSlug": project.Slug}
	if project.RuntimeIdentityVersion != 0 {
		payload["runtimeContainerId"] = service.ContainerID
	}
	task, err := s.enqueueIdempotentOperation(ctx, "docker.service.action:"+service.ID, principal, input.IdempotencyKey, input, OperationKindServiceAction, service.HostID, service.ProjectID, service.ID, payload)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	s.recordOperation(ctx, principal, "docker.service.action.enqueue", service.ID, service.Name, "success", "enqueued docker service action", map[string]any{"operationId": task.ID, "action": normalizedAction})
	return domaindocker.WithOperationState(task, time.Now().UTC()), nil
}

func (s *Service) ListPortMappings(ctx context.Context, principal domainidentity.Principal, filter domaindocker.PortMappingFilter) (domaindocker.Page[domaindocker.PortMapping], error) {
	if err := s.authorize(ctx, principal, appaccess.PermDockerPortsView); err != nil {
		return domaindocker.Page[domaindocker.PortMapping]{}, err
	}
	items, err := s.repo.ListPortMappings(ctx, filter)
	if err != nil {
		return domaindocker.Page[domaindocker.PortMapping]{}, err
	}
	total, err := s.repo.CountPortMappings(ctx, filter)
	if err != nil {
		return domaindocker.Page[domaindocker.PortMapping]{}, err
	}
	return pageOf(items, total, filter.Page, filter.PageSize), nil
}

func (s *Service) CreatePortMapping(ctx context.Context, principal domainidentity.Principal, input domaindocker.PortMappingInput) (_ domaindocker.PortMapping, retErr error) {
	defer func() {
		s.recordMutationFailure(ctx, principal, "docker.port.create", input.ID, input.Name, retErr, nil)
	}()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermDockerPortsManage, "create")); err != nil {
		return domaindocker.PortMapping{}, err
	}
	input = normalizePortMappingInput(input)
	if err := s.validatePortMapping(ctx, input, ""); err != nil {
		return domaindocker.PortMapping{}, err
	}
	item, err := s.repo.CreatePortMapping(ctx, input)
	if err != nil {
		return domaindocker.PortMapping{}, err
	}
	s.recordOperation(ctx, principal, "docker.port.create", item.ID, item.Name, "success", "reserved docker port mapping", map[string]any{"hostPort": item.HostPort, "protocol": item.Protocol})
	return item, nil
}

func (s *Service) UpdatePortMapping(ctx context.Context, principal domainidentity.Principal, id string, input domaindocker.PortMappingInput) (_ domaindocker.PortMapping, retErr error) {
	defer func() { s.recordMutationFailure(ctx, principal, "docker.port.update", id, input.Name, retErr, nil) }()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermDockerPortsManage, "update")); err != nil {
		return domaindocker.PortMapping{}, err
	}
	input = normalizePortMappingInput(input)
	if err := s.validatePortMapping(ctx, input, id); err != nil {
		return domaindocker.PortMapping{}, err
	}
	item, err := s.repo.UpdatePortMapping(ctx, id, input)
	if err != nil {
		return domaindocker.PortMapping{}, err
	}
	s.recordOperation(ctx, principal, "docker.port.update", item.ID, item.Name, "success", "updated docker port mapping", map[string]any{"hostPort": item.HostPort, "protocol": item.Protocol})
	return item, nil
}

func (s *Service) DeletePortMapping(ctx context.Context, principal domainidentity.Principal, id string) (retErr error) {
	defer func() { s.recordMutationFailure(ctx, principal, "docker.port.delete", id, id, retErr, nil) }()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermDockerPortsManage, "delete")); err != nil {
		return err
	}
	current, _ := s.repo.GetPortMapping(ctx, id)
	if err := s.repo.DeletePortMapping(ctx, id); err != nil {
		return err
	}
	s.recordOperation(ctx, principal, "docker.port.delete", id, firstNonEmpty(current.Name, id), "success", "released docker port mapping", map[string]any{"hostPort": current.HostPort, "protocol": current.Protocol})
	return nil
}

func (s *Service) ListOperations(ctx context.Context, principal domainidentity.Principal, filter domaindocker.OperationFilter) (domaindocker.Page[domaindocker.Operation], error) {
	if err := s.authorize(ctx, principal, appaccess.PermDockerOperationsView); err != nil {
		return domaindocker.Page[domaindocker.Operation]{}, err
	}
	s.reconcileHostProvisionOperations(ctx)
	items, err := s.repo.ListOperations(ctx, filter)
	if err != nil {
		return domaindocker.Page[domaindocker.Operation]{}, err
	}
	total, err := s.repo.CountOperations(ctx, filter)
	if err != nil {
		return domaindocker.Page[domaindocker.Operation]{}, err
	}
	items = domaindocker.WithOperationStates(items, time.Now().UTC())
	return pageOf(items, total, filter.Page, filter.PageSize), nil
}

func (s *Service) GetOperation(ctx context.Context, principal domainidentity.Principal, id string) (domaindocker.Operation, error) {
	if err := s.authorize(ctx, principal, appaccess.PermDockerOperationsView); err != nil {
		return domaindocker.Operation{}, err
	}
	item, err := s.repo.GetOperation(ctx, id)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	if err := domaindocker.CheckScope(ctx, operationScope(item)); err != nil {
		return domaindocker.Operation{}, err
	}
	if reader, ok := s.hostProvisioner.(HostProvisionTaskReader); ok && reader != nil && item.OperationKind == OperationKindHostProvision && !operationTerminal(item.Status) {
		s.reconcileHostProvisionOperation(ctx, reader, item)
		item, err = s.repo.GetOperation(ctx, id)
		if err != nil {
			return domaindocker.Operation{}, err
		}
		if err := domaindocker.CheckScope(ctx, operationScope(item)); err != nil {
			return domaindocker.Operation{}, err
		}
	}
	return domaindocker.WithOperationState(item, time.Now().UTC()), nil
}

func (s *Service) ListOperationLogs(ctx context.Context, principal domainidentity.Principal, id string, limit int) ([]domaindocker.OperationLog, error) {
	if err := s.authorize(ctx, principal, appaccess.PermDockerOperationsView); err != nil {
		return nil, err
	}
	return s.repo.ListOperationLogs(ctx, id, limit)
}

func (s *Service) CancelOperation(ctx context.Context, principal domainidentity.Principal, id string) (_ domaindocker.Operation, retErr error) {
	return s.CancelOperationIdempotent(ctx, principal, id, OperationMutationInput{})
}

func (s *Service) CancelOperationIdempotent(ctx context.Context, principal domainidentity.Principal, id string, input OperationMutationInput) (_ domaindocker.Operation, retErr error) {
	defer func() { s.recordMutationFailure(ctx, principal, "docker.operation.cancel", id, id, retErr, nil) }()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermDockerOperationsManage, "cancel")); err != nil {
		return domaindocker.Operation{}, err
	}
	return s.cancelOperation(ctx, principal, id, input)
}

func (s *Service) cancelOperation(ctx context.Context, principal domainidentity.Principal, id string, input OperationMutationInput) (domaindocker.Operation, error) {
	item, err := s.repo.GetOperation(ctx, id)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	if err := domaindocker.CheckScope(ctx, operationScope(item)); err != nil {
		return domaindocker.Operation{}, err
	}
	receiptID, inputHash, replayed, err := dockerOperationMutationReceipt(item.Payload, "docker.operation.cancel/"+item.ID, principal, input)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	if replayed || item.Status == OperationStatusCanceling {
		return domaindocker.WithOperationState(item, time.Now().UTC()), nil
	}
	if !slices.Contains([]string{OperationStatusQueued, OperationStatusRunning}, item.Status) {
		return domaindocker.Operation{}, fmt.Errorf("%w: operation is not cancelable", apperrors.ErrInvalidArgument)
	}
	now := time.Now().UTC()
	unclaimed := item.Status == OperationStatusQueued && item.ClaimedByWorkerID == "" && stringValue(item.Payload, "virtualizationTaskId") == ""
	item.Status, item.FinishedAt = OperationStatusCanceling, nil
	item.Result = mergeMap(item.Result, map[string]any{"canceledBy": principal.UserID, "cancellationRequestedAt": now.Format(time.RFC3339)})
	if unclaimed {
		// The optimistic update fences a simultaneous claim. No executor ran.
		item.Status, item.FinishedAt = OperationStatusCanceled, &now
		item.Result["cancellationAcknowledged"] = true
	}
	if reason := strings.TrimSpace(input.Reason); reason != "" {
		item.Result["cancelReason"] = reason
	}
	if item.Payload == nil {
		item.Payload = map[string]any{}
	}
	idempotency.RecordReceipt(item.Payload, receiptID, inputHash)
	updated, err := s.repo.UpdateOperation(ctx, item)
	if err != nil {
		if replay, ok := s.replayedDockerOperationMutation(ctx, item.ID, "docker.operation.cancel/"+item.ID, principal, input); ok {
			return replay, nil
		}
		return domaindocker.Operation{}, err
	}
	updated = s.cancelLinkedHostProvisionTask(ctx, principal, updated)
	logMetadata := map[string]any{"userId": principal.UserID}
	operationMetadata := map[string]any{"operationId": updated.ID}
	if reason := strings.TrimSpace(input.Reason); reason != "" {
		logMetadata["reason"] = reason
		operationMetadata["reason"] = reason
	}
	_ = s.repo.CreateOperationLog(ctx, domaindocker.OperationLog{ID: uuid.NewString(), OperationID: updated.ID, LogLevel: "warn", Message: "operation cancellation requested by control plane", Payload: logMetadata})
	s.recordOperation(ctx, principal, "docker.operation.cancel", updated.ID, updated.OperationKind, "success", "requested docker operation cancellation", operationMetadata)
	return domaindocker.WithOperationState(updated, time.Now().UTC()), nil
}

func (s *Service) RetryOperation(ctx context.Context, principal domainidentity.Principal, id string) (_ domaindocker.Operation, retErr error) {
	return s.RetryOperationIdempotent(ctx, principal, id, OperationMutationInput{})
}

func (s *Service) RetryOperationIdempotent(ctx context.Context, principal domainidentity.Principal, id string, input OperationMutationInput) (_ domaindocker.Operation, retErr error) {
	defer func() { s.recordMutationFailure(ctx, principal, "docker.operation.retry", id, id, retErr, nil) }()
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermDockerOperationsManage, "retry")); err != nil {
		return domaindocker.Operation{}, err
	}
	if s.atomicHostCreation == nil {
		return s.retryOperation(ctx, principal, id, input)
	}
	var result domaindocker.Operation
	err := s.atomicHostCreation(ctx, "retry/"+id, func(txCtx context.Context) error {
		var err error
		result, err = s.retryOperation(txCtx, principal, id, input)
		return err
	})
	return result, err
}

func (s *Service) retryOperation(ctx context.Context, principal domainidentity.Principal, id string, input OperationMutationInput) (domaindocker.Operation, error) {
	item, err := s.repo.GetOperation(ctx, id)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	if err := domaindocker.CheckScope(ctx, operationScope(item)); err != nil {
		return domaindocker.Operation{}, err
	}
	receiptID, inputHash, replayed, err := dockerOperationMutationReceipt(item.Payload, "docker.operation.retry/"+item.ID, principal, input)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	if replayed {
		return domaindocker.WithOperationState(item, time.Now().UTC()), nil
	}
	if !domaindocker.BuildOperationState(item, time.Now().UTC()).Retryable {
		return domaindocker.Operation{}, fmt.Errorf("%w: operation is not retryable", apperrors.ErrInvalidArgument)
	}
	if item.MaxRetries == 0 {
		item.MaxRetries = defaultOperationMaxRetries
	}
	if item.AttemptCount > item.MaxRetries {
		return domaindocker.Operation{}, fmt.Errorf("%w: operation retry limit reached", apperrors.ErrInvalidArgument)
	}
	if err := s.authorizeQueuedOperation(ctx, item); err != nil {
		return domaindocker.Operation{}, err
	}
	item.Status = OperationStatusQueued
	item.ClaimedByWorkerID = ""
	item.CallbackToken = ""
	item.StartedAt = nil
	item.LastHeartbeatAt = nil
	item.FinishedAt = nil
	item.Result = mergeMap(item.Result, map[string]any{"retriedBy": principal.UserID})
	delete(item.Result, "cancellationAcknowledged")
	delete(item.Result, "cancellationRequestedAt")
	if reason := strings.TrimSpace(input.Reason); reason != "" {
		item.Result["retryReason"] = reason
	}
	if item.Payload == nil {
		item.Payload = map[string]any{}
	}
	idempotency.RecordReceipt(item.Payload, receiptID, inputHash)
	item, err = s.retryLinkedHostProvisionTask(ctx, principal, item)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	updated, err := s.repo.UpdateOperation(ctx, item)
	if err != nil {
		if replay, ok := s.replayedDockerOperationMutation(ctx, item.ID, "docker.operation.retry/"+item.ID, principal, input); ok {
			return replay, nil
		}
		return domaindocker.Operation{}, err
	}
	logMetadata := map[string]any{"userId": principal.UserID}
	operationMetadata := map[string]any{"operationId": updated.ID}
	if reason := strings.TrimSpace(input.Reason); reason != "" {
		logMetadata["reason"] = reason
		operationMetadata["reason"] = reason
	}
	_ = s.repo.CreateOperationLog(ctx, domaindocker.OperationLog{ID: uuid.NewString(), OperationID: updated.ID, LogLevel: "info", Message: "operation retry queued", Payload: logMetadata})
	s.recordOperation(ctx, principal, "docker.operation.retry", updated.ID, updated.OperationKind, "success", "queued docker operation retry", operationMetadata)
	return domaindocker.WithOperationState(updated, time.Now().UTC()), nil
}

func dockerOperationMutationReceipt(payload map[string]any, scope string, principal domainidentity.Principal, input OperationMutationInput) (string, string, bool, error) {
	if strings.TrimSpace(input.IdempotencyKey) == "" {
		return "", "", false, nil
	}
	receiptID, inputHash, replayed, err := idempotency.LookupReceipt(payload, scope, firstNonEmpty(principal.UserID, principal.UserName), input.IdempotencyKey, map[string]string{"reason": strings.TrimSpace(input.Reason)})
	if errors.Is(err, idempotency.ErrInputMismatch) {
		return "", "", false, fmt.Errorf("%w: %s", apperrors.ErrConflict, err)
	}
	return receiptID, inputHash, replayed, err
}

func (s *Service) replayedDockerOperationMutation(ctx context.Context, operationID, scope string, principal domainidentity.Principal, input OperationMutationInput) (domaindocker.Operation, bool) {
	latest, err := s.repo.GetOperation(ctx, operationID)
	if err != nil {
		return domaindocker.Operation{}, false
	}
	_, _, replayed, err := dockerOperationMutationReceipt(latest.Payload, scope, principal, input)
	return domaindocker.WithOperationState(latest, time.Now().UTC()), err == nil && replayed
}

func (s *Service) ClaimOperation(ctx context.Context, input domaindocker.OperationClaimInput) (_ domaindocker.Operation, retErr error) {
	var prepareErr error
	input, prepareErr = s.prepareRuntimeClaimInput(ctx, input)
	if prepareErr != nil {
		return domaindocker.Operation{}, prepareErr
	}
	s.reconcileHostProvisionOperations(ctx)
	workerID := firstNonEmpty(input.WorkerID, input.AgentID)
	principal := runnerPrincipal(workerID)
	defer func() {
		if !errors.Is(retErr, apperrors.ErrNotFound) {
			s.recordMutationFailure(ctx, principal, "docker.operation.claim", "", workerID, retErr, nil)
		}
	}()
	if workerID == "" {
		return domaindocker.Operation{}, fmt.Errorf("%w: docker worker id is required", apperrors.ErrInvalidArgument)
	}
	kinds := input.OperationKinds
	if len(kinds) == 0 {
		kinds = []string{OperationKindHostProvision, OperationKindContainerStart, OperationKindProjectDeploy, OperationKindServiceAction, OperationKindPortReserve}
		if input.Authorization.HostBound() {
			kinds = append(kinds, OperationKindHostSync)
		}
	} else if !input.Authorization.HostBound() {
		kinds = slices.DeleteFunc(slices.Clone(kinds), func(kind string) bool {
			return strings.TrimSpace(kind) == OperationKindHostSync
		})
		if len(kinds) == 0 {
			return domaindocker.Operation{}, apperrors.ErrNotFound
		}
	}
	callbackToken, tokenErr := newDockerCallbackToken()
	if tokenErr != nil {
		return domaindocker.Operation{}, tokenErr
	}
	item, err := s.claimRuntimeOperation(ctx, input, workerID, kinds, callbackToken)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	if err := s.authorizeQueuedOperation(ctx, item); err != nil {
		if saveErr := s.denyClaimedOperation(ctx, item); saveErr != nil {
			return domaindocker.Operation{}, saveErr
		}
		return domaindocker.Operation{}, err
	}
	_ = s.repo.CreateOperationLog(ctx, domaindocker.OperationLog{
		ID:          uuid.NewString(),
		OperationID: item.ID,
		LogLevel:    "info",
		Message:     "operation claimed by docker worker",
		Payload:     map[string]any{"workerId": workerID, "agentId": input.AgentID},
	})
	if item.HostID != "" {
		hostStatus := "online"
		config := map[string]any{"lastClaimedOperationId": item.ID, "lastClaimedAt": time.Now().UTC().Format(time.RFC3339)}
		if item.OperationKind == OperationKindHostProvision {
			hostStatus = HostStatusAgentRegistered
			config["hostProvisionStage"] = HostStatusAgentRegistered
		}
		_, _ = s.repo.TouchHostRuntime(ctx, item.HostID, domaindocker.HostInput{
			Status:  hostStatus,
			AgentID: input.AgentID,
			Config:  config,
		})
	}
	s.recordOperation(ctx, principal, "docker.operation.claim", item.ID, item.OperationKind, "success", "claimed docker operation", map[string]any{"attemptCount": item.AttemptCount})
	item, err = s.hydrateDeliveryOperation(item)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	return domaindocker.WithOperationState(item, time.Now().UTC()), nil
}

func (s *Service) GetOperationForRunner(ctx context.Context, id string, authorization domaindocker.RunnerAuthorization) (domaindocker.Operation, error) {
	s.reconcileHostProvisionOperations(ctx)
	item, err := s.repo.GetOperation(ctx, id)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	if err := authorizeRunnerOperation(item, authorization); err != nil {
		return domaindocker.Operation{}, err
	}
	item, err = s.stopUnauthorizedOperation(ctx, item)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	return domaindocker.WithOperationState(item, time.Now().UTC()), nil
}

func (s *Service) recordOperationCallback(ctx context.Context, input domaindocker.OperationCallbackInput) (_ domaindocker.Operation, retErr error) {
	principal := runnerPrincipal(input.WorkerID)
	item, err := s.repo.GetOperation(ctx, input.OperationID)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	workerID, status, err := validateDockerOperationCallback(item, input)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	if operationTerminal(item.Status) {
		s.recordOperation(ctx, principal, "docker.operation.callback", item.ID, item.OperationKind, "success", "accepted idempotent docker operation callback", map[string]any{"callbackStatus": status, "idempotent": true})
		return domaindocker.WithOperationState(item, time.Now().UTC()), nil
	}
	if item.Status == OperationStatusCanceling && status == OperationStatusCanceled && !input.CancellationAcknowledged {
		return domaindocker.Operation{}, fmt.Errorf("%w: runner must acknowledge stopped commands before cancellation completes", apperrors.ErrConflict)
	}
	if status == OperationStatusRunning {
		item, err = s.stopUnauthorizedOperation(ctx, item)
		if err != nil {
			return domaindocker.Operation{}, err
		}
	}
	now := time.Now().UTC()
	item.ClaimedByWorkerID = workerID
	item.LastHeartbeatAt = &now
	callbackPayload := sanitizeMetadata(input.Payload)
	if item.OperationKind == OperationKindHostProvision {
		callbackPayload["hostProvisionStage"] = hostProvisionStageForCallbackStatus(status)
	}
	item.Result = mergeMap(item.Result, callbackPayload)
	if input.CancellationAcknowledged && status == OperationStatusCanceled {
		item.Result["cancellationAcknowledged"] = true
	}
	if status == OperationStatusRunning {
		if item.Status != OperationStatusCanceling {
			item.Status = OperationStatusRunning
		}
	} else {
		item.Status = status
		item.FinishedAt = &now
	}
	updated, err := s.repo.UpdateOperation(ctx, item)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	s.appendCallbackLogs(ctx, updated.ID, status, input)
	if updated.HostID != "" {
		s.touchHostFromCallback(ctx, updated.HostID, workerID, updated.OperationKind, status, input.Payload)
	}
	if err := s.applyCallbackRuntimeState(ctx, updated, status, input.Payload); err != nil {
		return domaindocker.Operation{}, err
	}
	s.recordOperation(ctx, principal, "docker.operation.callback", updated.ID, updated.OperationKind, "success", "accepted docker operation callback", map[string]any{"callbackStatus": status, "attemptCount": updated.AttemptCount})
	if operationTerminal(status) {
		terminalResult := status
		if status == OperationStatusCompleted {
			terminalResult = "success"
		}
		targetID := firstNonEmpty(updated.ProjectID, updated.ServiceID, updated.HostID, updated.ID)
		s.recordOperation(ctx, principal, "docker.operation.terminal", targetID, updated.OperationKind, terminalResult, fmt.Sprintf("docker operation %s %s", updated.OperationKind, status), map[string]any{
			"operationId":   updated.ID,
			"operationKind": updated.OperationKind,
			"hostId":        updated.HostID,
			"projectId":     updated.ProjectID,
			"serviceId":     updated.ServiceID,
			"status":        status,
			"error":         firstNonEmpty(stringValue(input.Payload, "error"), stringValue(input.Payload, "message")),
		})
	}
	return domaindocker.WithOperationState(updated, time.Now().UTC()), nil
}

func runnerIdentityMatches(requested, bound string) bool {
	requested = strings.TrimSpace(requested)
	return requested == "" || requested == strings.TrimSpace(bound)
}

func runnerHostsMatch(requested []string, bound string) bool {
	for _, hostID := range requested {
		if strings.TrimSpace(hostID) != strings.TrimSpace(bound) {
			return false
		}
	}
	return true
}

func authorizeRunnerOperation(item domaindocker.Operation, authorization domaindocker.RunnerAuthorization) error {
	if authorization.HostBound() {
		if strings.TrimSpace(item.HostID) != strings.TrimSpace(authorization.HostID) {
			return fmt.Errorf("%w: Docker runner credential is bound to another host", apperrors.ErrAccessDenied)
		}
		return nil
	}
	if item.OperationKind == OperationKindHostSync {
		return fmt.Errorf("%w: Docker host synchronization requires a host-bound runner credential", apperrors.ErrAccessDenied)
	}
	return nil
}

func newDockerCallbackToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate docker callback token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func validateRuntimeEndpoint(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("%w: invalid docker runtime endpoint", apperrors.ErrInvalidArgument)
	}
	return nil
}

func (s *Service) enqueueOperation(ctx context.Context, principal domainidentity.Principal, kind, hostID, projectID, serviceID string, payload map[string]any) (domaindocker.Operation, error) {
	return s.enqueueClaimedOperation(ctx, principal, kind, hostID, projectID, serviceID, payload, operationClaim{})
}

type operationClaim struct {
	id        string
	inputHash string
}

func operationClaimFor(scope string, principal domainidentity.Principal, key string, input any) (operationClaim, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return operationClaim{}, nil
	}
	if len(key) < 8 || len(key) > 128 {
		return operationClaim{}, fmt.Errorf("%w: Idempotency-Key must contain 8 to 128 characters", apperrors.ErrInvalidArgument)
	}
	id, inputHash, err := idempotency.Derive(scope, firstNonEmpty(principal.UserID, principal.UserName), key, input)
	if err != nil {
		return operationClaim{}, fmt.Errorf("derive Docker operation identity: %w", err)
	}
	return operationClaim{id: id, inputHash: inputHash}, nil
}

func (s *Service) findClaimedOperation(ctx context.Context, claim operationClaim) (domaindocker.Operation, bool, error) {
	if claim.id == "" {
		return domaindocker.Operation{}, false, nil
	}
	item, err := s.repo.GetOperation(ctx, claim.id)
	if errors.Is(err, apperrors.ErrNotFound) {
		return domaindocker.Operation{}, false, nil
	}
	if err != nil {
		return domaindocker.Operation{}, false, err
	}
	if !idempotency.Matches(item.Payload, claim.inputHash) {
		return domaindocker.Operation{}, false, fmt.Errorf("%w: Idempotency-Key is already bound to different input", apperrors.ErrConflict)
	}
	if err := domaindocker.CheckScope(ctx, operationScope(item)); err != nil {
		return domaindocker.Operation{}, false, err
	}
	return domaindocker.WithOperationState(item, time.Now().UTC()), true, nil
}

func (s *Service) enqueueIdempotentOperation(ctx context.Context, scope string, principal domainidentity.Principal, key string, input any, kind, hostID, projectID, serviceID string, payload map[string]any) (domaindocker.Operation, error) {
	claim, err := operationClaimFor(scope, principal, key, input)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	if existing, found, err := s.findClaimedOperation(ctx, claim); err != nil || found {
		return existing, err
	}
	return s.enqueueClaimedOperation(ctx, principal, kind, hostID, projectID, serviceID, payload, claim)
}

func (s *Service) enqueueClaimedOperation(ctx context.Context, principal domainidentity.Principal, kind, hostID, projectID, serviceID string, payload map[string]any, claim operationClaim) (domaindocker.Operation, error) {
	var bindErr error
	if kind == OperationKindProjectDeploy || kind == OperationKindContainerStart || kind == OperationKindServiceAction {
		payload, bindErr = s.bindProjectRuntimePayload(ctx, hostID, projectID, payload)
	}
	if bindErr != nil {
		return domaindocker.Operation{}, bindErr
	}
	if err := domaindocker.CheckScope(ctx, operationScope(domaindocker.Operation{ID: claim.id, HostID: hostID, ProjectID: projectID, ServiceID: serviceID, Payload: payload})); err != nil {
		return domaindocker.Operation{}, err
	}
	if claim.inputHash != "" {
		payload = mergeMap(payload, map[string]any{idempotency.PayloadHashKey: claim.inputHash})
	}
	authorization, err := s.sealOperationAuthorization(ctx, principal)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	task, err := s.repo.CreateOperation(ctx, domaindocker.OperationInput{
		ExecutionAuthorization: authorization,
		ID:                     claim.id,
		HostID:                 hostID,
		ProjectID:              projectID,
		ServiceID:              serviceID,
		OperationKind:          kind,
		Status:                 OperationStatusQueued,
		RequestedBy:            firstNonEmpty(principal.UserID, principal.UserName),
		MaxRetries:             defaultOperationMaxRetries,
		TimeoutSeconds:         defaultOperationTimeout,
		Payload:                payload,
	})
	if err != nil {
		if existing, found, lookupErr := s.findClaimedOperation(ctx, claim); found || lookupErr != nil {
			return existing, lookupErr
		}
		return domaindocker.Operation{}, err
	}
	_ = s.repo.CreateOperationLog(ctx, domaindocker.OperationLog{
		ID:          uuid.NewString(),
		OperationID: task.ID,
		LogLevel:    "info",
		Message:     "operation queued by control plane",
		Payload:     map[string]any{"kind": kind},
		CreatedAt:   time.Now().UTC(),
	})
	return task, nil
}

func (s *Service) appendCallbackLogs(ctx context.Context, operationID, status string, input domaindocker.OperationCallbackInput) {
	logLevel := "info"
	switch status {
	case OperationStatusFailed, OperationStatusTimeout:
		logLevel = "error"
	case OperationStatusCanceled:
		logLevel = "warn"
	}
	if len(input.Logs) == 0 {
		if logsRaw, ok := input.Payload["logs"]; ok {
			input.Logs = stringSlice(logsRaw)
		}
	}
	for _, line := range input.Logs {
		message := strings.TrimSpace(line)
		if message == "" {
			continue
		}
		_ = s.repo.CreateOperationLog(ctx, domaindocker.OperationLog{
			ID:          uuid.NewString(),
			OperationID: operationID,
			LogLevel:    logLevel,
			Message:     message,
			Payload:     map[string]any{"workerId": input.WorkerID, "callbackStatus": status},
		})
	}
}

func (s *Service) touchHostFromCallback(ctx context.Context, hostID, workerID, operationKind, status string, payload map[string]any) {
	hostStatus := "online"
	if status == OperationStatusFailed || status == OperationStatusTimeout {
		hostStatus = "degraded"
	}
	config := map[string]any{
		"lastDockerOperationStatus": status,
		"lastDockerOperationAt":     time.Now().UTC().Format(time.RFC3339),
	}
	if operationKind == OperationKindHostProvision {
		hostStatus = hostProvisionStatusForCallbackStatus(status)
		config["hostProvisionStage"] = hostProvisionStageForCallbackStatus(status)
		config["hostProvisionStatus"] = hostStatus
	}
	if fp := sanitizeHardwareFingerprint(payload["hardwareFingerprint"]); len(fp) > 0 {
		fp["observedAt"] = time.Now().UTC().Format(time.RFC3339)
		config["hardwareFingerprint"] = fp
	}
	_, _ = s.repo.TouchHostRuntime(ctx, hostID, domaindocker.HostInput{
		Status:         hostStatus,
		AgentID:        stringValue(payload, "agentId"),
		AgentVersion:   stringValue(payload, "agentVersion"),
		DockerVersion:  stringValue(payload, "dockerVersion"),
		ComposeVersion: stringValue(payload, "composeVersion"),
		Architecture:   firstNonEmpty(stringValue(payload, "architecture"), stringValue(payload, "dockerArchitecture"), stringValue(payload, "hostArchitecture")),
		Endpoint:       stringValue(payload, "endpoint"),
		IPAddress:      stringValue(payload, "ipAddress"),
		Config:         config,
	})
}

func (s *Service) applyCallbackRuntimeState(ctx context.Context, item domaindocker.Operation, status string, payload map[string]any) error {
	return s.applyIdentityCallback(ctx, item, status, payload)
}

func (s *Service) applyCallbackRuntimeStateUnchecked(ctx context.Context, item domaindocker.Operation, status string, payload map[string]any) {
	if status == OperationStatusRunning || stringValue(item.Payload, "action") == "validate" {
		return
	}
	s.applyPortMappingRuntimeState(ctx, item, status)
	if item.ProjectID != "" {
		nextStatus, desired := projectStatusForOperation(item, status)
		var deployedAt *time.Time
		if status == OperationStatusCompleted && (item.OperationKind == OperationKindProjectDeploy || item.OperationKind == OperationKindContainerStart) {
			now := time.Now().UTC()
			deployedAt = &now
		}
		if nextStatus != "" || desired != "" || deployedAt != nil {
			_, _ = s.repo.UpdateProjectRuntime(ctx, item.ProjectID, nextStatus, desired, deployedAt)
		}
	}
	if item.Payload["runtimeBinding"] != nil {
		return
	}
	if item.ServiceID != "" {
		if current, err := s.repo.GetService(ctx, item.ServiceID); err == nil {
			nextStatus := serviceStatusForOperation(item, status, current.Status)
			if nextStatus != "" {
				current.Status = nextStatus
			}
			current.Config = mergeMap(current.Config, map[string]any{"lastAction": stringValue(item.Payload, "action")})
			_, _ = s.repo.UpsertService(ctx, domaindocker.ServiceInput{
				ID:             current.ID,
				ProjectID:      current.ProjectID,
				HostID:         current.HostID,
				Name:           current.Name,
				Image:          current.Image,
				Status:         current.Status,
				ContainerID:    current.ContainerID,
				RestartCount:   current.RestartCount,
				CPUPercent:     current.CPUPercent,
				MemoryBytes:    current.MemoryBytes,
				NetworkRxBytes: current.NetworkRxBytes,
				NetworkTxBytes: current.NetworkTxBytes,
				Config:         current.Config,
			})
		}
	}
	if services := serviceInputsFromPayload(item, payload); len(services) > 0 {
		for _, service := range services {
			_, _ = s.repo.UpsertService(ctx, service)
		}
	}
}

func (s *Service) applyPortMappingRuntimeState(ctx context.Context, item domaindocker.Operation, status string) {
	nextStatus := portMappingStatusForOperation(status)
	if nextStatus == "" {
		return
	}
	for _, id := range operationPortMappingIDs(item.Payload) {
		current, err := s.repo.GetPortMapping(ctx, id)
		if err != nil {
			continue
		}
		current.Status = nextStatus
		current.Config = mergeMap(current.Config, map[string]any{
			"lastDockerOperationId":     item.ID,
			"lastDockerOperationKind":   item.OperationKind,
			"lastDockerOperationStatus": status,
		})
		_, _ = s.repo.UpdatePortMapping(ctx, current.ID, portMappingInputFromRuntime(current))
	}
}

func (s *Service) cancelLinkedHostProvisionTask(ctx context.Context, principal domainidentity.Principal, item domaindocker.Operation) domaindocker.Operation {
	if item.OperationKind != OperationKindHostProvision {
		return item
	}
	controller, ok := s.hostProvisioner.(HostProvisionTaskController)
	if !ok || controller == nil {
		return item
	}
	taskID := stringValue(item.Payload, "virtualizationTaskId")
	if taskID == "" {
		return item
	}
	task, err := controller.CancelProvisionTask(ctx, principal, taskID)
	if err != nil {
		_ = s.repo.CreateOperationLog(ctx, domaindocker.OperationLog{
			ID:          uuid.NewString(),
			OperationID: item.ID,
			LogLevel:    "warn",
			Message:     "failed to cancel linked virtualization task",
			Payload:     map[string]any{"virtualizationTaskId": taskID, "error": err.Error()},
		})
		return item
	}
	item.Result = mergeMap(item.Result, map[string]any{
		"virtualizationTaskId":     task.ID,
		"virtualizationTaskStatus": task.Status,
		"virtualizationProvider":   task.Provider,
	})
	if updated, updateErr := s.repo.UpdateOperation(ctx, item); updateErr == nil {
		item = updated
	}
	_ = s.repo.CreateOperationLog(ctx, domaindocker.OperationLog{
		ID:          uuid.NewString(),
		OperationID: item.ID,
		LogLevel:    "warn",
		Message:     "linked virtualization task canceled",
		Payload:     map[string]any{"virtualizationTaskId": task.ID, "status": task.Status},
	})
	return item
}

func (s *Service) retryLinkedHostProvisionTask(ctx context.Context, principal domainidentity.Principal, item domaindocker.Operation) (domaindocker.Operation, error) {
	if item.OperationKind != OperationKindHostProvision {
		return item, nil
	}
	taskID := stringValue(item.Payload, "virtualizationTaskId")
	if taskID == "" {
		return item, nil
	}
	task, err := s.resumeHostProvisionTask(ctx, principal, taskID)
	if err != nil {
		return item, err
	}
	item.Payload = mergeMap(item.Payload, map[string]any{
		"virtualizationTaskId": task.ID,
	})
	item.Result = mergeMap(item.Result, map[string]any{
		"virtualizationTaskId":     task.ID,
		"virtualizationTaskStatus": task.Status,
		"virtualizationProvider":   task.Provider,
	})
	item.Result["hostProvisionStage"] = "vm_retrying"
	_ = s.repo.CreateOperationLog(ctx, domaindocker.OperationLog{
		ID:          uuid.NewString(),
		OperationID: item.ID,
		LogLevel:    "info",
		Message:     "linked virtualization task retry queued",
		Payload:     map[string]any{"virtualizationTaskId": task.ID, "status": task.Status},
	})
	return item, nil
}

func (s *Service) resumeHostProvisionTask(ctx context.Context, principal domainidentity.Principal, id string) (HostProvisionTask, error) {
	reader, ok := s.hostProvisioner.(HostProvisionTaskReader)
	if !ok || reader == nil {
		return HostProvisionTask{}, fmt.Errorf("%w: VM provision task reader is unavailable", apperrors.ErrConflict)
	}
	task, err := reader.GetProvisionTask(ctx, id)
	if err != nil {
		return task, err
	}
	if slices.Contains([]string{OperationStatusCompleted, OperationStatusQueued, OperationStatusRunning}, task.Status) {
		return task, nil
	}
	controller, ok := s.hostProvisioner.(HostProvisionTaskController)
	if !ok || controller == nil {
		return task, fmt.Errorf("%w: VM provision task controller is unavailable", apperrors.ErrConflict)
	}
	return controller.RetryProvisionTask(ctx, principal, id)
}

func (s *Service) reconcileHostProvisionOperations(ctx context.Context) {
	reader, ok := s.hostProvisioner.(HostProvisionTaskReader)
	if !ok || reader == nil {
		return
	}
	items, err := s.repo.ListOperations(ctx, domaindocker.OperationFilter{
		OperationKind: OperationKindHostProvision,
		Statuses:      []string{OperationStatusQueued, OperationStatusRunning, OperationStatusCanceling},
		Limit:         100,
	})
	if err != nil {
		return
	}
	for _, item := range items {
		s.reconcileHostProvisionOperation(ctx, reader, item)
	}
}

func (s *Service) reconcileHostProvisionOperation(ctx context.Context, reader HostProvisionTaskReader, item domaindocker.Operation) {
	if item.OperationKind != OperationKindHostProvision || operationTerminal(item.Status) || item.ClaimedByWorkerID != "" {
		return
	}
	taskID := stringValue(item.Payload, "virtualizationTaskId")
	if taskID == "" {
		return
	}
	task, err := reader.GetProvisionTask(ctx, taskID)
	if err != nil {
		_ = s.repo.CreateOperationLog(ctx, domaindocker.OperationLog{
			ID:          uuid.NewString(),
			OperationID: item.ID,
			LogLevel:    "warn",
			Message:     "failed to inspect virtualization provision task",
			Payload:     map[string]any{"virtualizationTaskId": taskID, "error": err.Error()},
		})
		return
	}
	status := strings.TrimSpace(task.Status)
	if status == "" {
		status = OperationStatusRunning
	}
	now := time.Now().UTC()
	item.Result = mergeMap(item.Result, map[string]any{
		"virtualizationTaskId":     task.ID,
		"virtualizationTaskStatus": status,
		"virtualizationProvider":   task.Provider,
		"vmId":                     firstNonEmpty(task.VMID, stringValue(task.Result, "vmId")),
		"vmName":                   firstNonEmpty(task.VMName, stringValue(task.Result, "name")),
	})
	if item.StartedAt == nil {
		item.StartedAt = &now
	}
	if item.Status == OperationStatusCanceling || status == OperationStatusCanceling {
		s.reconcileCanceledHostProvision(ctx, item, task)
		return
	}
	switch status {
	case OperationStatusCompleted:
		alreadyVMCreated := stringValue(item.Result, "hostProvisionStage") == "vm_created"
		item.Status = OperationStatusRunning
		item.FinishedAt = nil
		if !alreadyVMCreated {
			item.LastHeartbeatAt = &now
		}
		item.Result = mergeMap(item.Result, map[string]any{
			"message":            "virtualization VM created; waiting for docker agent registration",
			"hostProvisionStage": "vm_created",
		})
		updated, err := s.repo.UpdateOperation(ctx, item)
		if err != nil {
			return
		}
		item = updated
		s.touchProvisionedDockerHost(ctx, item, task, HostStatusWaitingAgent)
		if !alreadyVMCreated {
			_ = s.repo.CreateOperationLog(ctx, domaindocker.OperationLog{
				ID:          uuid.NewString(),
				OperationID: item.ID,
				LogLevel:    "info",
				Message:     "virtualization VM created; waiting for docker agent registration",
				Payload:     map[string]any{"virtualizationTaskId": task.ID, "vmId": firstNonEmpty(task.VMID, stringValue(task.Result, "vmId")), "hostProvisionStage": "vm_created"},
			})
		}
	case OperationStatusFailed, OperationStatusTimeout, OperationStatusCanceled:
		item.Status = status
		item.FinishedAt = &now
		item.LastHeartbeatAt = &now
		item.Result = mergeMap(item.Result, map[string]any{
			"message":            firstNonEmpty(stringValue(task.Result, "error"), stringValue(task.Result, "message"), "virtualization VM provision failed"),
			"hostProvisionStage": "vm_failed",
		})
		updated, err := s.repo.UpdateOperation(ctx, item)
		if err != nil {
			return
		}
		item = updated
		s.touchProvisionedDockerHost(ctx, item, task, "degraded")
		_ = s.repo.CreateOperationLog(ctx, domaindocker.OperationLog{
			ID:          uuid.NewString(),
			OperationID: item.ID,
			LogLevel:    "error",
			Message:     "virtualization VM provision failed",
			Payload:     map[string]any{"virtualizationTaskId": task.ID, "status": status},
		})
	default:
		item.Status = OperationStatusRunning
		item.LastHeartbeatAt = &now
		item.Result = mergeMap(item.Result, map[string]any{"message": "waiting for virtualization VM provision", "hostProvisionStage": "vm_creating"})
		_, _ = s.repo.UpdateOperation(ctx, item)
	}
}

func (s *Service) reconcileCanceledHostProvision(ctx context.Context, item domaindocker.Operation, task HostProvisionTask) {
	item.Status, item.FinishedAt = OperationStatusCanceling, nil
	item.Result = mergeMap(item.Result, map[string]any{"message": "waiting for virtualization creation cancellation", "hostProvisionStage": "vm_canceling"})
	// A completed VM can be retained when cancellation arrives after creation.
	// Legacy canceled tasks without a provider acknowledgment remain unknown.
	confirmed := task.Status == OperationStatusCompleted || task.Status == OperationStatusCanceled && task.Result["cancellationConfirmed"] == true
	if confirmed {
		now := time.Now().UTC()
		item.Status, item.FinishedAt = OperationStatusCanceled, &now
		item.Result["cancellationAcknowledged"] = true
		item.Result["hostProvisionStage"] = "vm_canceled"
		item.Result["message"] = "host provisioning canceled; provider resources are retained"
	}
	updated, err := s.repo.UpdateOperation(ctx, item)
	if err == nil && confirmed {
		s.touchProvisionedDockerHost(ctx, updated, task, "degraded")
	}
}

func (s *Service) touchProvisionedDockerHost(ctx context.Context, item domaindocker.Operation, task HostProvisionTask, status string) {
	if item.HostID == "" {
		return
	}
	vmID := firstNonEmpty(task.VMID, stringValue(task.Result, "vmId"))
	vmName := firstNonEmpty(task.VMName, stringValue(task.Result, "name"))
	endpoint := firstNonEmpty(stringValue(task.Result, "endpoint"), stringValue(task.Result, "accessUrl"))
	if err := validateRuntimeEndpoint(endpoint); err != nil {
		endpoint = ""
	}
	_, _ = s.repo.TouchHostRuntime(ctx, item.HostID, domaindocker.HostInput{
		Status:       status,
		VMID:         vmID,
		VMName:       vmName,
		Endpoint:     endpoint,
		IPAddress:    firstNonEmpty(stringValue(task.Result, "ipAddress"), stringValue(task.Result, "ip")),
		Architecture: firstNonEmpty(stringValue(task.Result, "architecture"), stringValue(item.Payload, "architecture")),
		Config: map[string]any{
			"virtualizationTaskId":     task.ID,
			"virtualizationTaskStatus": task.Status,
			"virtualizationProvider":   task.Provider,
			"vmId":                     vmID,
			"vmName":                   vmName,
			"architecture":             firstNonEmpty(stringValue(task.Result, "architecture"), stringValue(item.Payload, "architecture")),
			"hostProvisionStatus":      status,
			"hostProvisionStage":       hostProvisionStageForStatus(status),
			"hostProvisionUpdatedAt":   time.Now().UTC().Format(time.RFC3339),
		},
	})
}

func hostProvisionStageForStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case HostStatusWaitingAgent, HostStatusVMReady:
		return "vm_created"
	case HostStatusAgentBootstrap:
		return HostStatusAgentBootstrap
	case HostStatusAgentRegistered:
		return HostStatusAgentRegistered
	case "online", "ready", HostStatusDockerReady:
		return "docker_ready"
	case "degraded", OperationStatusFailed, OperationStatusTimeout, OperationStatusCanceled:
		return "vm_failed"
	default:
		return strings.TrimSpace(status)
	}
}

func hostProvisionStageForCallbackStatus(status string) string {
	switch strings.TrimSpace(status) {
	case OperationStatusRunning:
		return HostStatusAgentBootstrap
	case OperationStatusCompleted:
		return HostStatusDockerReady
	case OperationStatusFailed, OperationStatusTimeout, OperationStatusCanceled:
		return HostStatusAgentFailed
	default:
		return strings.TrimSpace(status)
	}
}

func hostProvisionStatusForCallbackStatus(status string) string {
	switch strings.TrimSpace(status) {
	case OperationStatusRunning:
		return HostStatusAgentBootstrap
	case OperationStatusCompleted:
		return HostStatusDockerReady
	case OperationStatusFailed, OperationStatusTimeout, OperationStatusCanceled:
		return "degraded"
	default:
		return strings.TrimSpace(status)
	}
}

func (s *Service) validatePortMapping(ctx context.Context, input domaindocker.PortMappingInput, excludeID string) error {
	if strings.TrimSpace(input.HostID) == "" {
		return fmt.Errorf("%w: hostId is required", apperrors.ErrInvalidArgument)
	}
	if input.HostPort <= 0 || input.HostPort > 65535 {
		return fmt.Errorf("%w: hostPort must be between 1 and 65535", apperrors.ErrInvalidArgument)
	}
	if input.ContainerPort <= 0 || input.ContainerPort > 65535 {
		return fmt.Errorf("%w: containerPort must be between 1 and 65535", apperrors.ErrInvalidArgument)
	}
	protocol := strings.ToLower(strings.TrimSpace(input.Protocol))
	if protocol == "" {
		protocol = "tcp"
	}
	if protocol != "tcp" && protocol != "udp" {
		return fmt.Errorf("%w: protocol must be tcp or udp", apperrors.ErrInvalidArgument)
	}
	if err := validateDomainAccess(input.DomainName, input.DomainScheme); err != nil {
		return err
	}
	if accessURL := strings.TrimSpace(input.AccessURL); accessURL != "" {
		parsed, err := url.Parse(accessURL)
		scheme := strings.ToLower(parsed.Scheme)
		if err != nil || (scheme != "http" && scheme != "https") || parsed.Hostname() == "" || parsed.User != nil {
			return fmt.Errorf("%w: accessUrl must be a valid http or https URL without credentials", apperrors.ErrInvalidArgument)
		}
	}
	existing, err := s.repo.ListPortMappings(ctx, domaindocker.PortMappingFilter{
		HostID:    input.HostID,
		HostIP:    strings.TrimSpace(input.HostIP),
		HostPort:  input.HostPort,
		Protocol:  protocol,
		ExcludeID: excludeID,
		Limit:     20,
	})
	if err != nil {
		return err
	}
	for _, item := range existing {
		if item.Status != "released" {
			return fmt.Errorf("%w: host port %d/%s is already reserved", apperrors.ErrInvalidArgument, input.HostPort, protocol)
		}
	}
	return s.validatePortMappingDomainAvailability(ctx, strings.TrimSpace(input.DomainName), excludeID)
}

func (s *Service) validatePortMappingDomainAvailability(ctx context.Context, domain, excludeID string) error {
	if domain == "" {
		return nil
	}
	matches, err := s.repo.ListPortMappings(ctx, domaindocker.PortMappingFilter{
		DomainName: strings.ToLower(domain),
		ExcludeID:  excludeID,
		Limit:      20,
	})
	if err != nil {
		return err
	}
	for _, item := range matches {
		if item.Status != "released" {
			return fmt.Errorf("%w: domain %s is already reserved", apperrors.ErrInvalidArgument, domain)
		}
	}
	return nil
}

func (s *Service) authorize(ctx context.Context, principal domainidentity.Principal, permissionKey string) error {
	return appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, permissionKey)
}

func (s *Service) recordOperation(ctx context.Context, principal domainidentity.Principal, operationType, targetID, targetLabel, result, summary string, metadata map[string]any) {
	targetScope := map[string]any{"module": "docker"}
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
		ResourceKind: "DockerRuntime", ResourceName: firstNonEmpty(targetLabel, targetID), Action: operationType,
		Result: dockerAuditResult(result), Summary: summary,
		RequestPath: meta.Path, RequestMethod: meta.Method, RequestID: meta.RequestID, SourceIP: meta.SourceIP,
		Metadata: auditMetadata,
	})
}

func (s *Service) recordMutationFailure(ctx context.Context, principal domainidentity.Principal, operationType, targetID, targetLabel string, err error, metadata map[string]any) {
	if err == nil {
		return
	}
	result, code := dockerMutationErrorResult(err)
	metadata = sanitizeMetadata(metadata)
	metadata["errorCode"] = code
	summary := "docker mutation failed"
	if result == "deny" {
		summary = "docker mutation denied"
	}
	s.recordOperation(ctx, principal, operationType, targetID, targetLabel, result, summary, metadata)
}

func dockerMutationErrorResult(err error) (string, string) {
	switch {
	case errors.Is(err, apperrors.ErrAccessDenied), errors.Is(err, apperrors.ErrUnauthorized), errors.Is(err, apperrors.ErrMFARequired):
		return "deny", "access_denied"
	case errors.Is(err, apperrors.ErrInvalidArgument):
		return "failure", "invalid_argument"
	case errors.Is(err, apperrors.ErrConflict):
		return "failure", "conflict"
	case errors.Is(err, apperrors.ErrNotFound):
		return "failure", "not_found"
	case errors.Is(err, apperrors.ErrUnsupportedOperation):
		return "failure", "unsupported"
	default:
		return "failure", "internal"
	}
}

func dockerAuditResult(result string) string {
	switch strings.TrimSpace(result) {
	case "success", OperationStatusCompleted:
		return "success"
	case "deny":
		return "deny"
	default:
		return "failure"
	}
}

func runnerPrincipal(workerID string) domainidentity.Principal {
	workerID = strings.TrimSpace(workerID)
	return domainidentity.Principal{UserID: workerID, UserName: workerID, Roles: []string{"runner"}}
}

func validateHostInput(input domaindocker.HostInput) error {
	if strings.TrimSpace(input.Name) == "" {
		return fmt.Errorf("%w: docker host name is required", apperrors.ErrInvalidArgument)
	}
	if err := validateRuntimeEndpoint(input.Endpoint); err != nil {
		return err
	}
	if input.AvailablePortStart > 0 && input.AvailablePortEnd > 0 && input.AvailablePortStart > input.AvailablePortEnd {
		return fmt.Errorf("%w: available port range is invalid", apperrors.ErrInvalidArgument)
	}
	return nil
}

func validateProjectInput(input domaindocker.ProjectInput) error {
	if strings.EqualFold(strings.TrimSpace(input.SourceKind), "template") {
		return fmt.Errorf("%w: template sourceKind is removed", apperrors.ErrInvalidArgument)
	}
	if strings.TrimSpace(input.HostID) == "" {
		return fmt.Errorf("%w: hostId is required", apperrors.ErrInvalidArgument)
	}
	if strings.TrimSpace(input.Name) == "" {
		return fmt.Errorf("%w: docker project name is required", apperrors.ErrInvalidArgument)
	}
	if strings.TrimSpace(input.ComposeContent) == "" {
		return fmt.Errorf("%w: composeContent is required", apperrors.ErrInvalidArgument)
	}
	if names := composeServiceNames(input.ComposeContent); len(names) == 0 {
		return fmt.Errorf("%w: composeContent must define at least one service", apperrors.ErrInvalidArgument)
	}
	return nil
}

func (s *Service) resolveRemoteCompose(ctx context.Context, input *domaindocker.ProjectInput) error {
	input.SourceKind = strings.TrimSpace(input.SourceKind)
	if input.SourceKind != "url" {
		return nil
	}
	input.SourceRef = strings.TrimSpace(input.SourceRef)
	if input.SourceRef == "" {
		return fmt.Errorf("%w: compose URL is required", apperrors.ErrInvalidArgument)
	}
	if s.composeSourceFetcher == nil {
		return fmt.Errorf("%w: compose URL source is unavailable", apperrors.ErrInvalidArgument)
	}
	fetchCtx, cancel := context.WithTimeout(ctx, remoteComposeTimeout)
	defer cancel()
	content, err := s.composeSourceFetcher(fetchCtx, input.SourceRef)
	if err != nil {
		return fmt.Errorf("%w: compose URL could not be fetched", apperrors.ErrInvalidArgument)
	}
	if content == nil {
		return fmt.Errorf("%w: compose URL returned no content", apperrors.ErrInvalidArgument)
	}
	defer func() { _ = content.Close() }()
	data, err := io.ReadAll(io.LimitReader(content, maxRemoteComposeBytes+1))
	if err != nil {
		return fmt.Errorf("%w: read compose URL", apperrors.ErrInvalidArgument)
	}
	if len(data) > maxRemoteComposeBytes {
		return fmt.Errorf("%w: remote compose exceeds 1 MiB", apperrors.ErrInvalidArgument)
	}
	input.ComposeContent = string(data)
	return nil
}

func validateContainerStartInput(input domaindocker.ContainerStartInput) error {
	if strings.TrimSpace(input.HostID) == "" {
		return fmt.Errorf("%w: hostId is required", apperrors.ErrInvalidArgument)
	}
	if strings.TrimSpace(input.Name) == "" {
		return fmt.Errorf("%w: container name is required", apperrors.ErrInvalidArgument)
	}
	if strings.TrimSpace(input.Image) == "" {
		return fmt.Errorf("%w: image is required", apperrors.ErrInvalidArgument)
	}
	sourceKind := normalizedContainerSourceKind(input.SourceKind)
	if sourceKind == "" {
		return fmt.Errorf("%w: sourceKind is invalid", apperrors.ErrInvalidArgument)
	}
	if sourceKind == "git_dockerfile" {
		if err := validateContainerGitBuild(input.GitBuild); err != nil {
			return err
		}
	} else if input.GitBuild != nil {
		return fmt.Errorf("%w: gitBuild requires sourceKind git_dockerfile", apperrors.ErrInvalidArgument)
	}
	ports, err := normalizeContainerPorts(input)
	if err != nil {
		return err
	}
	for _, port := range ports {
		if err := validateContainerPort(port); err != nil {
			return err
		}
	}
	if policy := normalizedRestartPolicy(input.RestartPolicy); policy == "" {
		return fmt.Errorf("%w: restartPolicy is invalid", apperrors.ErrInvalidArgument)
	}
	if policy := strings.TrimSpace(input.ImagePullPolicy); policy != "" && normalizedImagePullPolicy(policy) == "" {
		return fmt.Errorf("%w: imagePullPolicy is invalid", apperrors.ErrInvalidArgument)
	}
	if _, err := normalizeArchitecture(input.Architecture); err != nil {
		return err
	}
	if _, err := normalizeContainerVolumes(input.Volumes); err != nil {
		return err
	}
	if _, err := normalizeContainerEnvironmentVariables(input.EnvironmentVariables); err != nil {
		return err
	}
	if resources := normalizeContainerResources(input.Resources); resources.CPUS < 0 || resources.MemoryBytes < 0 || resources.MemoryReservationBytes < 0 {
		return fmt.Errorf("%w: resource limits cannot be negative", apperrors.ErrInvalidArgument)
	}
	return nil
}

func normalizedContainerSourceKind(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "image", "single_container":
		return "image"
	case "git_dockerfile":
		return "git_dockerfile"
	default:
		return ""
	}
}

func normalizeContainerGitBuild(input *domaindocker.ContainerGitBuildInput) *domaindocker.ContainerGitBuildInput {
	if input == nil {
		return nil
	}
	next := *input
	next.RepositoryURL = strings.TrimSpace(next.RepositoryURL)
	next.Ref = firstNonEmpty(strings.TrimSpace(next.Ref), "main")
	next.DockerfilePath = firstNonEmpty(strings.TrimSpace(next.DockerfilePath), "Dockerfile")
	next.ContextDir = firstNonEmpty(strings.TrimSpace(next.ContextDir), ".")
	return &next
}

func validateContainerGitBuild(input *domaindocker.ContainerGitBuildInput) error {
	input = normalizeContainerGitBuild(input)
	if input == nil || input.RepositoryURL == "" {
		return fmt.Errorf("%w: gitBuild.repositoryUrl is required", apperrors.ErrInvalidArgument)
	}
	repositoryURL, err := url.Parse(input.RepositoryURL)
	if err != nil || repositoryURL.Host == "" || !slices.Contains([]string{"http", "https", "ssh"}, strings.ToLower(repositoryURL.Scheme)) {
		return fmt.Errorf("%w: gitBuild.repositoryUrl must use http, https, or ssh", apperrors.ErrInvalidArgument)
	}
	if repositoryURL.User != nil && (repositoryURL.Scheme != "ssh" || repositoryURL.User.Username() != "git") {
		return fmt.Errorf("%w: gitBuild.repositoryUrl must not contain credentials", apperrors.ErrInvalidArgument)
	}
	if repositoryURL.User != nil {
		if _, hasPassword := repositoryURL.User.Password(); hasPassword {
			return fmt.Errorf("%w: gitBuild.repositoryUrl must not contain credentials", apperrors.ErrInvalidArgument)
		}
	}
	if strings.HasPrefix(input.Ref, "-") || strings.ContainsAny(input.Ref, "\r\n") {
		return fmt.Errorf("%w: gitBuild.ref is invalid", apperrors.ErrInvalidArgument)
	}
	for name, value := range map[string]string{"dockerfilePath": input.DockerfilePath, "contextDir": input.ContextDir} {
		cleaned := path.Clean(strings.ReplaceAll(value, "\\", "/"))
		if path.IsAbs(cleaned) || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
			return fmt.Errorf("%w: gitBuild.%s must stay inside the repository", apperrors.ErrInvalidArgument, name)
		}
	}
	return nil
}

func containerProjectSourceKind(input domaindocker.ContainerStartInput) string {
	if normalizedContainerSourceKind(input.SourceKind) == "git_dockerfile" {
		return "git_dockerfile"
	}
	return "single_container"
}

func containerGitBuildMap(input *domaindocker.ContainerGitBuildInput) map[string]any {
	input = normalizeContainerGitBuild(input)
	if input == nil {
		return nil
	}
	return map[string]any{
		"repositoryUrl":  input.RepositoryURL,
		"ref":            input.Ref,
		"dockerfilePath": input.DockerfilePath,
		"contextDir":     input.ContextDir,
		"pull":           input.Pull,
		"noCache":        input.NoCache,
	}
}

func normalizePortMappingInput(input domaindocker.PortMappingInput) domaindocker.PortMappingInput {
	input.Protocol = normalizedProtocol(input.Protocol)
	input.ExposureScope = firstNonEmpty(input.ExposureScope, "internal")
	input.DomainName = strings.ToLower(strings.TrimSpace(input.DomainName))
	if input.DomainName != "" {
		input.DomainScheme = normalizedDomainScheme(input.DomainScheme, input.DomainTLSEnabled)
		if input.AccessURL == "" {
			input.AccessURL = input.DomainScheme + "://" + input.DomainName
		}
	} else {
		input.DomainScheme = ""
		input.DomainTLSEnabled = false
	}
	return input
}

func singleContainerComposeContent(serviceName string, input domaindocker.ContainerStartInput, ports []domaindocker.ContainerPortInput, volumes []domaindocker.ContainerVolumeInput, envVars []domaindocker.ContainerEnvironmentVariableInput, resources domaindocker.ContainerResourceInput, architecture string) (string, error) {
	portSpecs := make([]string, 0, len(ports))
	for _, port := range ports {
		portSpecs = append(portSpecs, composePortSpec(port))
	}
	service := map[string]any{
		"image":   strings.TrimSpace(input.Image),
		"restart": normalizedRestartPolicy(input.RestartPolicy),
		"ports":   portSpecs,
	}
	if platform := dockerPlatformForArchitecture(architecture); platform != "" {
		service["platform"] = platform
	}
	if value := normalizedImagePullPolicy(input.ImagePullPolicy); value != "" {
		service["pull_policy"] = value
	} else if normalizedContainerSourceKind(input.SourceKind) == "git_dockerfile" {
		service["pull_policy"] = "never"
	}
	if strings.TrimSpace(input.EnvContent) != "" {
		service["env_file"] = []string{".env"}
	}
	if envMap := composeEnvironmentMap(envVars); len(envMap) > 0 {
		service["environment"] = envMap
	}
	if value := strings.TrimSpace(input.Command); value != "" {
		service["command"] = value
	}
	if value := strings.TrimSpace(input.Entrypoint); value != "" {
		service["entrypoint"] = value
	}
	if volumeSpecs := composeVolumeSpecs(volumes); len(volumeSpecs) > 0 {
		service["volumes"] = volumeSpecs
	}
	if value := composeCPUS(resources.CPUS); value != "" {
		service["cpus"] = value
	}
	if value := composeMemoryValue(resources.MemoryBytes); value != "" {
		service["mem_limit"] = value
	}
	if value := composeMemoryValue(resources.MemoryReservationBytes); value != "" {
		service["mem_reservation"] = value
	}
	if value := strings.TrimSpace(input.Network); value != "" {
		service["networks"] = []string{value}
	}
	if labels := domainProxyLabels(serviceName, ports); len(labels) > 0 {
		service["labels"] = labels
	}
	doc := map[string]any{
		"services": map[string]any{
			serviceName: service,
		},
	}
	if value := strings.TrimSpace(input.Network); value != "" {
		doc["networks"] = map[string]any{
			value: map[string]any{"external": true},
		}
	}
	raw, err := yaml.Marshal(doc)
	if err != nil {
		return "", fmt.Errorf("marshal single container compose: %w", err)
	}
	return string(raw), nil
}

func domainProxyLabels(serviceName string, ports []domaindocker.ContainerPortInput) []string {
	labels := []string{}
	for _, port := range ports {
		domain := strings.ToLower(strings.TrimSpace(port.DomainName))
		if domain == "" {
			continue
		}
		routerName := NormalizeSlug(fmt.Sprintf("%s-%s-%d", serviceName, domain, port.ContainerPort))
		entrypoint := "web"
		if port.DomainTLSEnabled || strings.EqualFold(port.DomainScheme, "https") {
			entrypoint = "websecure"
		}
		if len(labels) == 0 {
			labels = append(labels, "traefik.enable=true")
		}
		labels = append(labels,
			fmt.Sprintf("traefik.http.routers.%s.rule=Host(`%s`)", routerName, domain),
			fmt.Sprintf("traefik.http.routers.%s.entrypoints=%s", routerName, entrypoint),
			fmt.Sprintf("traefik.http.services.%s.loadbalancer.server.port=%d", routerName, port.ContainerPort),
		)
		if entrypoint == "websecure" {
			labels = append(labels, fmt.Sprintf("traefik.http.routers.%s.tls=true", routerName))
		}
	}
	return labels
}

func singleContainerAccessURL(port domaindocker.ContainerPortInput, host domaindocker.Host) string {
	if domain := strings.TrimSpace(port.DomainName); domain != "" {
		return normalizedDomainScheme(port.DomainScheme, port.DomainTLSEnabled) + "://" + strings.ToLower(domain)
	}
	accessHost := strings.TrimSpace(port.HostIP)
	if accessHost == "" || accessHost == "0.0.0.0" {
		accessHost = firstNonEmpty(host.IPAddress, endpointHost(host.Endpoint), host.ID)
	}
	if accessHost == "" {
		return ""
	}
	return fmt.Sprintf("http://%s:%d", accessHost, port.HostPort)
}

func portMappingInputForContainer(input domaindocker.ContainerStartInput, serviceName string, port domaindocker.ContainerPortInput, host domaindocker.Host, id string) domaindocker.PortMappingInput {
	return domaindocker.PortMappingInput{
		ID:               id,
		HostID:           input.HostID,
		Name:             firstNonEmpty(port.Name, input.Name),
		HostIP:           firstNonEmpty(port.HostIP, "0.0.0.0"),
		HostPort:         port.HostPort,
		ContainerPort:    port.ContainerPort,
		Protocol:         normalizedProtocol(port.Protocol),
		ExposureScope:    firstNonEmpty(port.ExposureScope, "internal"),
		Status:           "active",
		DomainName:       port.DomainName,
		DomainScheme:     port.DomainScheme,
		DomainTLSEnabled: port.DomainTLSEnabled,
		AccessURL:        singleContainerAccessURL(port, host),
		Owner:            input.Owner,
		Config: mergeMap(input.Config, map[string]any{
			"sourceKind":    "single_container",
			"containerName": serviceName,
			"image":         input.Image,
			"portName":      port.Name,
		}),
	}
}

func normalizeContainerPorts(input domaindocker.ContainerStartInput) ([]domaindocker.ContainerPortInput, error) {
	raw := append([]domaindocker.ContainerPortInput(nil), input.Ports...)
	if len(raw) == 0 {
		raw = append(raw, domaindocker.ContainerPortInput{
			Name:             input.Name,
			HostIP:           input.HostIP,
			HostPort:         input.HostPort,
			ContainerPort:    input.ContainerPort,
			Protocol:         input.Protocol,
			ExposureScope:    input.ExposureScope,
			DomainName:       input.DomainName,
			DomainScheme:     input.DomainScheme,
			DomainTLSEnabled: input.DomainTLSEnabled,
		})
	}
	out := make([]domaindocker.ContainerPortInput, 0, len(raw))
	for index, port := range raw {
		if port.HostIP == "" {
			port.HostIP = firstNonEmpty(input.HostIP, "0.0.0.0")
		}
		port.Protocol = normalizedProtocol(firstNonEmpty(port.Protocol, input.Protocol))
		port.ExposureScope = firstNonEmpty(strings.TrimSpace(port.ExposureScope), strings.TrimSpace(input.ExposureScope), "internal")
		if strings.TrimSpace(port.Name) == "" {
			if index == 0 {
				port.Name = input.Name
			} else {
				port.Name = fmt.Sprintf("port-%d", port.ContainerPort)
			}
		}
		if index == 0 && strings.TrimSpace(port.DomainName) == "" {
			port.DomainName = input.DomainName
			port.DomainScheme = input.DomainScheme
			port.DomainTLSEnabled = input.DomainTLSEnabled
		}
		port.DomainName = strings.ToLower(strings.TrimSpace(port.DomainName))
		if port.DomainName != "" {
			port.DomainScheme = normalizedDomainScheme(port.DomainScheme, port.DomainTLSEnabled)
		} else {
			port.DomainScheme = ""
			port.DomainTLSEnabled = false
		}
		if err := validateContainerPort(port); err != nil {
			return nil, err
		}
		out = append(out, port)
	}
	return out, nil
}

func validateContainerPort(port domaindocker.ContainerPortInput) error {
	if port.ContainerPort <= 0 || port.ContainerPort > 65535 {
		return fmt.Errorf("%w: containerPort must be between 1 and 65535", apperrors.ErrInvalidArgument)
	}
	if port.HostPort <= 0 || port.HostPort > 65535 {
		return fmt.Errorf("%w: hostPort must be between 1 and 65535", apperrors.ErrInvalidArgument)
	}
	protocol := normalizedProtocol(port.Protocol)
	if protocol != "tcp" && protocol != "udp" {
		return fmt.Errorf("%w: protocol must be tcp or udp", apperrors.ErrInvalidArgument)
	}
	return validateDomainAccess(port.DomainName, port.DomainScheme)
}

func normalizeContainerVolumes(volumes []domaindocker.ContainerVolumeInput) ([]domaindocker.ContainerVolumeInput, error) {
	out := make([]domaindocker.ContainerVolumeInput, 0, len(volumes))
	for _, volume := range volumes {
		volume.Name = strings.TrimSpace(volume.Name)
		volume.Type = strings.ToLower(strings.TrimSpace(volume.Type))
		volume.Source = strings.TrimSpace(volume.Source)
		volume.Target = strings.TrimSpace(volume.Target)
		volume.SubPath = strings.TrimSpace(volume.SubPath)
		if volume.Source == "" && volume.Target == "" {
			continue
		}
		if volume.Type == "" {
			if strings.HasPrefix(volume.Source, "/") || strings.HasPrefix(volume.Source, ".") {
				volume.Type = "bind"
			} else {
				volume.Type = "volume"
			}
		}
		if volume.Type != "bind" && volume.Type != "volume" {
			return nil, fmt.Errorf("%w: volume type must be bind or volume", apperrors.ErrInvalidArgument)
		}
		if volume.Source == "" || volume.Target == "" {
			return nil, fmt.Errorf("%w: volume source and target are required", apperrors.ErrInvalidArgument)
		}
		if !strings.HasPrefix(volume.Target, "/") {
			return nil, fmt.Errorf("%w: volume target must be an absolute container path", apperrors.ErrInvalidArgument)
		}
		out = append(out, volume)
	}
	return out, nil
}

func normalizeContainerEnvironmentVariables(items []domaindocker.ContainerEnvironmentVariableInput) ([]domaindocker.ContainerEnvironmentVariableInput, error) {
	out := make([]domaindocker.ContainerEnvironmentVariableInput, 0, len(items))
	seen := map[string]struct{}{}
	for _, item := range items {
		name := strings.TrimSpace(item.Name)
		if name == "" && strings.TrimSpace(item.Value) == "" {
			continue
		}
		if !envNamePattern.MatchString(name) {
			return nil, fmt.Errorf("%w: environment variable name %q is invalid", apperrors.ErrInvalidArgument, name)
		}
		if _, ok := seen[name]; ok {
			return nil, fmt.Errorf("%w: duplicate environment variable %s", apperrors.ErrInvalidArgument, name)
		}
		seen[name] = struct{}{}
		out = append(out, domaindocker.ContainerEnvironmentVariableInput{Name: name, Value: item.Value})
	}
	return out, nil
}

func normalizeContainerResources(resources domaindocker.ContainerResourceInput) domaindocker.ContainerResourceInput {
	if resources.CPUS < 0 {
		resources.CPUS = -1
	}
	if resources.MemoryBytes < 0 {
		resources.MemoryBytes = -1
	}
	if resources.MemoryReservationBytes < 0 {
		resources.MemoryReservationBytes = -1
	}
	return resources
}

func composePortSpec(port domaindocker.ContainerPortInput) string {
	return fmt.Sprintf("%s:%d:%d/%s", firstNonEmpty(port.HostIP, "0.0.0.0"), port.HostPort, port.ContainerPort, normalizedProtocol(port.Protocol))
}

func composeVolumeSpecs(volumes []domaindocker.ContainerVolumeInput) []string {
	out := make([]string, 0, len(volumes))
	for _, volume := range volumes {
		spec := volume.Source + ":" + volume.Target
		if volume.ReadOnly {
			spec += ":ro"
		}
		out = append(out, spec)
	}
	return out
}

func composeEnvironmentMap(items []domaindocker.ContainerEnvironmentVariableInput) map[string]string {
	out := map[string]string{}
	for _, item := range items {
		if strings.TrimSpace(item.Name) != "" {
			out[strings.TrimSpace(item.Name)] = item.Value
		}
	}
	return out
}

func composeCPUS(value float64) string {
	if value <= 0 {
		return ""
	}
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func composeMemoryValue(bytes int64) string {
	if bytes <= 0 {
		return ""
	}
	if bytes%(1024*1024) == 0 {
		return fmt.Sprintf("%dm", bytes/(1024*1024))
	}
	return strconv.FormatInt(bytes, 10)
}

func containerPortMaps(ports []domaindocker.ContainerPortInput) []map[string]any {
	out := make([]map[string]any, 0, len(ports))
	for _, port := range ports {
		out = append(out, map[string]any{
			"name":             port.Name,
			"hostIp":           port.HostIP,
			"hostPort":         port.HostPort,
			"containerPort":    port.ContainerPort,
			"protocol":         port.Protocol,
			"exposureScope":    port.ExposureScope,
			"domainName":       port.DomainName,
			"domainScheme":     port.DomainScheme,
			"domainTlsEnabled": port.DomainTLSEnabled,
		})
	}
	return out
}

func containerVolumeMaps(volumes []domaindocker.ContainerVolumeInput) []map[string]any {
	out := make([]map[string]any, 0, len(volumes))
	for _, volume := range volumes {
		out = append(out, map[string]any{
			"name":     volume.Name,
			"type":     volume.Type,
			"source":   volume.Source,
			"target":   volume.Target,
			"readOnly": volume.ReadOnly,
			"subPath":  volume.SubPath,
		})
	}
	return out
}

func containerEnvironmentVariableMaps(items []domaindocker.ContainerEnvironmentVariableInput) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		out = append(out, map[string]any{"name": item.Name, "value": item.Value})
	}
	return out
}

func containerResourceMap(resources domaindocker.ContainerResourceInput) map[string]any {
	out := map[string]any{}
	if resources.CPUS > 0 {
		out["cpus"] = resources.CPUS
	}
	if resources.MemoryBytes > 0 {
		out["memoryBytes"] = resources.MemoryBytes
	}
	if resources.MemoryReservationBytes > 0 {
		out["memoryReservationBytes"] = resources.MemoryReservationBytes
	}
	return out
}

func validateDomainAccess(domainName string, domainScheme string) error {
	domain := strings.ToLower(strings.TrimSpace(domainName))
	if domain == "" {
		return nil
	}
	if strings.Contains(domain, "://") || strings.ContainsAny(domain, "/\\:") || !domainPattern.MatchString(domain) {
		return fmt.Errorf("%w: domainName must be a hostname without scheme, port, or path", apperrors.ErrInvalidArgument)
	}
	if strings.HasPrefix(domain, "*.") {
		return fmt.Errorf("%w: wildcard domain is not supported for container access", apperrors.ErrInvalidArgument)
	}
	scheme := strings.ToLower(strings.TrimSpace(domainScheme))
	if scheme != "" && scheme != "http" && scheme != "https" {
		return fmt.Errorf("%w: domainScheme must be http or https", apperrors.ErrInvalidArgument)
	}
	return nil
}

func normalizedProtocol(value string) string {
	protocol := strings.ToLower(strings.TrimSpace(value))
	if protocol == "" {
		return "tcp"
	}
	return protocol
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

func dockerPlatformForArchitecture(value string) string {
	arch, err := normalizeArchitecture(value)
	if err != nil || arch == "" {
		return ""
	}
	return "linux/" + arch
}

func normalizedDomainScheme(value string, tlsEnabled bool) string {
	scheme := strings.ToLower(strings.TrimSpace(value))
	if scheme == "" {
		if tlsEnabled {
			return "https"
		}
		return "http"
	}
	return scheme
}

func normalizedRestartPolicy(value string) string {
	policy := strings.TrimSpace(value)
	if policy == "" {
		return "unless-stopped"
	}
	if slices.Contains([]string{"no", "always", "on-failure", "unless-stopped"}, policy) {
		return policy
	}
	return ""
}

func normalizedImagePullPolicy(value string) string {
	policy := strings.ToLower(strings.TrimSpace(value))
	policy = strings.ReplaceAll(policy, "-", "_")
	switch policy {
	case "":
		return ""
	case "ifnotpresent":
		return "if_not_present"
	case "always", "never", "build", "if_not_present", "missing", "refresh", "daily", "weekly":
		return policy
	default:
		if imagePullEveryPattern.MatchString(policy) {
			return policy
		}
		return ""
	}
}

func endpointHost(value string) string {
	trimmed := strings.TrimSpace(value)
	trimmed = strings.TrimPrefix(trimmed, "tcp://")
	trimmed = strings.TrimPrefix(trimmed, "http://")
	trimmed = strings.TrimPrefix(trimmed, "https://")
	if trimmed == "" {
		return ""
	}
	if host, _, found := strings.Cut(trimmed, ":"); found {
		return host
	}
	return trimmed
}

func composeServiceNames(content string) []string {
	raw := map[string]any{}
	if err := yaml.Unmarshal([]byte(content), &raw); err != nil {
		return nil
	}
	servicesRaw, ok := raw["services"]
	if !ok {
		return nil
	}
	services, ok := servicesRaw.(map[string]any)
	if !ok {
		return nil
	}
	names := make([]string, 0, len(services))
	for name := range services {
		trimmed := strings.TrimSpace(name)
		if trimmed != "" {
			names = append(names, trimmed)
		}
	}
	return names
}

func pageOf[T any](items []T, total, page, pageSize int) domaindocker.Page[T] {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 50
	}
	if pageSize > 500 {
		pageSize = 500
	}
	return domaindocker.Page[T]{Items: items, Total: total, Page: page, PageSize: pageSize}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func mergeMap(base map[string]any, updates map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range base {
		out[key] = value
	}
	for key, value := range updates {
		out[key] = value
	}
	return out
}

func isSensitiveMetadataKey(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	switch lower {
	case "credential", "token", "password", "secret", "envcontent", "authorization", "apikey", "api_key", "privatekey", "private_key":
		return true
	}
	return strings.Contains(lower, "secret") || strings.Contains(lower, "password") || strings.Contains(lower, "token")
}

func sanitizeMetadataValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return sanitizeMetadata(typed)
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = sanitizeMetadataValue(item)
		}
		return out
	default:
		return value
	}
}

func sanitizeMetadata(metadata map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range metadata {
		if isSensitiveMetadataKey(key) {
			continue
		}
		out[key] = sanitizeMetadataValue(value)
	}
	return out
}

func validCallbackStatus(status string) bool {
	return slices.Contains([]string{OperationStatusRunning, OperationStatusCompleted, OperationStatusFailed, OperationStatusCanceled, OperationStatusTimeout}, strings.TrimSpace(status))
}

func operationTerminal(status string) bool {
	return slices.Contains([]string{OperationStatusCompleted, OperationStatusFailed, OperationStatusCanceled, OperationStatusTimeout}, strings.TrimSpace(status))
}

func projectStatusForOperation(item domaindocker.Operation, callbackStatus string) (string, string) {
	if callbackStatus == OperationStatusFailed || callbackStatus == OperationStatusTimeout {
		return "failed", ""
	}
	if callbackStatus == OperationStatusCanceled {
		return "stopped", ""
	}
	if callbackStatus != OperationStatusCompleted || (item.OperationKind != OperationKindProjectDeploy && item.OperationKind != OperationKindContainerStart) {
		return "", ""
	}
	action := stringValue(item.Payload, "action")
	switch action {
	case "deploy", "redeploy", "delivery_deploy", "start", "restart":
		return "running", "running"
	case "stop":
		return "stopped", "stopped"
	case "down", "destroy":
		return "stopped", "removed"
	case "pull", "build":
		return "", ""
	default:
		return "running", "running"
	}
}

func serviceStatusForAction(action string) string {
	switch strings.TrimSpace(action) {
	case "stop":
		return "stopped"
	case "start", "restart":
		return "running"
	default:
		return ""
	}
}

func serviceStatusForOperation(item domaindocker.Operation, callbackStatus string, currentStatus string) string {
	switch callbackStatus {
	case OperationStatusFailed, OperationStatusTimeout:
		return "failed"
	case OperationStatusCanceled:
		return "stopped"
	case OperationStatusCompleted:
		if nextStatus := serviceStatusForAction(stringValue(item.Payload, "action")); nextStatus != "" {
			return nextStatus
		}
		return currentStatus
	default:
		return ""
	}
}

func portMappingStatusForOperation(callbackStatus string) string {
	switch callbackStatus {
	case OperationStatusCompleted:
		return "active"
	case OperationStatusFailed, OperationStatusTimeout:
		return "failed"
	case OperationStatusCanceled:
		return "canceled"
	default:
		return ""
	}
}

func operationPortMappingIDs(payload map[string]any) []string {
	ids := []string{}
	seen := map[string]struct{}{}
	appendID := func(value string) {
		id := strings.TrimSpace(value)
		if id == "" {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	appendID(stringValue(payload, "portMappingId"))
	switch records := payload["portMappings"].(type) {
	case []map[string]any:
		for _, record := range records {
			appendID(stringValue(record, "id"))
		}
	case []any:
		for _, raw := range records {
			record, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			appendID(stringValue(record, "id"))
		}
	}
	return ids
}

func portMappingInputFromRuntime(item domaindocker.PortMapping) domaindocker.PortMappingInput {
	return domaindocker.PortMappingInput{
		ID:               item.ID,
		HostID:           item.HostID,
		ProjectID:        item.ProjectID,
		ServiceID:        item.ServiceID,
		Name:             item.Name,
		HostIP:           item.HostIP,
		HostPort:         item.HostPort,
		ContainerPort:    item.ContainerPort,
		Protocol:         item.Protocol,
		ExposureScope:    item.ExposureScope,
		Status:           item.Status,
		DomainName:       item.DomainName,
		DomainScheme:     item.DomainScheme,
		DomainTLSEnabled: item.DomainTLSEnabled,
		AccessURL:        item.AccessURL,
		Owner:            item.Owner,
		ExpiresAt:        item.ExpiresAt,
		Config:           item.Config,
	}
}

func serviceInputsFromPayload(item domaindocker.Operation, payload map[string]any) []domaindocker.ServiceInput {
	raw, ok := payload["services"]
	if !ok {
		return nil
	}
	records, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]domaindocker.ServiceInput, 0, len(records))
	for _, record := range records {
		mapped, ok := record.(map[string]any)
		if !ok {
			continue
		}
		name := strings.TrimSpace(fmt.Sprint(mapped["name"]))
		if name == "" {
			continue
		}
		out = append(out, domaindocker.ServiceInput{
			ProjectID:      item.ProjectID,
			HostID:         item.HostID,
			Name:           name,
			Image:          strings.TrimSpace(fmt.Sprint(mapped["image"])),
			Status:         firstNonEmpty(strings.TrimSpace(fmt.Sprint(mapped["status"])), "unknown"),
			ContainerID:    strings.TrimSpace(fmt.Sprint(mapped["containerId"])),
			RestartCount:   intValue(mapped["restartCount"]),
			CPUPercent:     floatValue(mapped["cpuPercent"]),
			MemoryBytes:    int64Value(mapped["memoryBytes"]),
			NetworkRxBytes: int64Value(mapped["networkRxBytes"]),
			NetworkTxBytes: int64Value(mapped["networkTxBytes"]),
			Config:         mapValueAny(mapped["config"]),
		})
	}
	return out
}

func stringValue(values map[string]any, key string) string {
	if values == nil {
		return ""
	}
	value, ok := values[key]
	if !ok || value == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}

func intValue(raw any) int {
	switch value := raw.(type) {
	case int:
		return value
	case int64:
		return int(value)
	case float64:
		return int(value)
	case json.Number:
		i, _ := value.Int64()
		return int(i)
	default:
		return 0
	}
}

func int64Value(raw any) int64 {
	switch value := raw.(type) {
	case int64:
		return value
	case int:
		return int64(value)
	case float64:
		return int64(value)
	case json.Number:
		i, _ := value.Int64()
		return i
	default:
		return 0
	}
}

func floatValue(raw any) float64 {
	switch value := raw.(type) {
	case float64:
		return value
	case int:
		return float64(value)
	case int64:
		return float64(value)
	case json.Number:
		f, _ := value.Float64()
		return f
	default:
		return 0
	}
}

func mapValueAny(raw any) map[string]any {
	mapped, ok := raw.(map[string]any)
	if !ok || mapped == nil {
		return map[string]any{}
	}
	return mapped
}

func publicBootstrapConfig(config map[string]any) map[string]any {
	out := mergeMap(config, nil)
	for _, field := range []string{"cloudInit", "runnerToken", "bearerToken", "agentInstallScript"} {
		delete(out, field)
	}
	return out
}

func quickCreateHostConfig(config map[string]any) map[string]any {
	out := publicBootstrapConfig(config)
	if parameters, ok := config["providerParams"].(map[string]any); ok {
		out["providerParams"] = publicBootstrapConfig(parameters)
	}
	return out
}

func (s *Service) quickCreateCloudInit(input domaindocker.QuickCreateHostInput, hostID string) string {
	return renderQuickCreateCloudInit(s.quickCreateCloudInitRaw(input), map[string]string{
		"SOHA_DOCKER_HOST_ID":   hostID,
		"SOHA_DOCKER_HOST_NAME": strings.TrimSpace(input.Name),
	})
}

func (s *Service) quickCreateCloudInitRaw(input domaindocker.QuickCreateHostInput) string {
	if value := strings.TrimSpace(input.CloudInit); value != "" {
		return value
	}
	if value := stringValue(input.Config, "cloudInit"); value != "" {
		return value
	}
	providerParams := mapValueAny(input.Config["providerParams"])
	if value := stringValue(providerParams, "cloudInit"); value != "" {
		return value
	}
	return s.defaultQuickCreateCloudInit(input, providerParams)
}

func (s *Service) defaultQuickCreateCloudInit(input domaindocker.QuickCreateHostInput, providerParams map[string]any) string {
	controlPlaneURL := firstNonEmpty(
		stringValue(providerParams, "controlPlaneBaseURL"),
		stringValue(providerParams, "controlPlaneBaseUrl"),
		stringValue(providerParams, "baseURL"),
		stringValue(providerParams, "baseUrl"),
		stringValue(input.Config, "controlPlaneBaseURL"),
		stringValue(input.Config, "controlPlaneBaseUrl"),
	)
	token := firstNonEmpty(
		stringValue(providerParams, "runnerToken"),
		stringValue(providerParams, "bearerToken"),
	)
	if controlPlaneURL == "" || token == "" {
		return ""
	}
	runtimeEndpoint := firstNonEmpty(
		stringValue(providerParams, "runtimeEndpoint"),
		stringValue(input.Config, "runtimeEndpoint"),
		"http://__SOHA_VM_IP__:18080",
	)
	installScript := firstNonEmpty(
		stringValue(providerParams, "agentInstallScript"),
		stringValue(input.Config, "agentInstallScript"),
	)
	return renderDefaultQuickCreateCloudInit(controlPlaneURL, token, runtimeEndpoint, installScript)
}

func renderDefaultQuickCreateCloudInit(controlPlaneURL, token, runtimeEndpoint, installScript string) string {
	agentConfig := map[string]any{
		"http": map[string]any{
			"addr":      ":18080",
			"base_path": "/api/v1",
		},
		"auth": map[string]any{"bearer_token": token},
		"kubernetes": map[string]any{
			"enabled": false,
		},
		"control_plane": map[string]any{
			"enabled":          true,
			"base_url":         strings.TrimRight(controlPlaneURL, "/"),
			"bearer_token":     token,
			"agent_id":         "${SOHA_DOCKER_HOST_ID}",
			"runtime_endpoint": runtimeEndpoint,
			"provider_kinds":   []string{"ci_agent_runner"},
			"docker": map[string]any{
				"enabled":   true,
				"worker_id": "${SOHA_DOCKER_HOST_ID}",
				"host_ids":  []string{"${SOHA_DOCKER_HOST_ID}"},
				"operation_kinds": []string{
					OperationKindHostProvision,
					OperationKindContainerStart,
					OperationKindProjectDeploy,
					OperationKindServiceAction,
					OperationKindPortReserve,
					OperationKindHostSync,
				},
			},
		},
	}
	rawAgentConfig, err := yaml.Marshal(agentConfig)
	if err != nil {
		return ""
	}
	lines := []string{
		"#cloud-config",
		"write_files:",
		"  - path: /etc/soha-agent.yaml",
		"    permissions: '0600'",
		"    content: |",
	}
	for _, line := range strings.Split(strings.TrimRight(string(rawAgentConfig), "\n"), "\n") {
		lines = append(lines, "      "+line)
	}
	lines = append(lines,
		"runcmd:",
		"  - [/bin/sh, -lc, \"ip route get 1.1.1.1 | awk '{print $7; exit}' | xargs -I{} sed -i 's#__SOHA_VM_IP__#{}#g' /etc/soha-agent.yaml\"]",
	)
	if installScript != "" {
		lines = append(lines, "  - [/bin/sh, -lc, "+strconv.Quote(installScript)+"]")
	}
	lines = append(lines,
		"  - [/bin/sh, -lc, "+strconv.Quote("if command -v apk >/dev/null 2>&1; then apk add --no-cache docker docker-cli-compose bash curl ca-certificates; elif command -v apt-get >/dev/null 2>&1; then export DEBIAN_FRONTEND=noninteractive; apt-get update && (apt-get install -y docker.io docker-compose-v2 || apt-get install -y docker.io docker-compose-plugin || apt-get install -y docker.io); else echo 'unsupported package manager'; fi >>/var/log/soha-docker-bootstrap.log 2>&1 || true")+"]",
		"  - [/bin/sh, -lc, "+strconv.Quote("if command -v systemctl >/dev/null 2>&1; then systemctl enable --now docker; elif command -v rc-update >/dev/null 2>&1; then rc-update add docker default && rc-service docker start; fi >>/var/log/soha-docker-bootstrap.log 2>&1 || true")+"]",
	)
	lines = append(lines, "  - [/bin/sh, -lc, "+strconv.Quote("if command -v soha-agent >/dev/null 2>&1; then if command -v systemctl >/dev/null 2>&1; then systemctl enable --now soha-agent; elif command -v rc-update >/dev/null 2>&1 && [ -x /etc/init.d/soha-agent ]; then rc-update add soha-agent default && rc-service soha-agent start; fi; fi")+"]")
	return strings.Join(lines, "\n") + "\n"
}

func renderQuickCreateCloudInit(content string, values map[string]string) string {
	rendered := content
	for key, value := range values {
		rendered = strings.ReplaceAll(rendered, "${"+key+"}", value)
		rendered = strings.ReplaceAll(rendered, "{{"+key+"}}", value)
	}
	return rendered
}

func firstNonNil(values ...any) any {
	for _, value := range values {
		if value != nil {
			return value
		}
	}
	return nil
}

func bytesToMiB(value int64) int {
	if value <= 0 {
		return 0
	}
	return int(value / (1024 * 1024))
}

func bytesToGiB(value int64) int {
	if value <= 0 {
		return 0
	}
	return int(value / (1024 * 1024 * 1024))
}

func sanitizeHardwareFingerprint(raw any) map[string]any {
	input, ok := raw.(map[string]any)
	if !ok || len(input) == 0 {
		return nil
	}
	out := make(map[string]any)
	for _, key := range []string{"productSerial", "productUuid", "productName", "sysVendor"} {
		str, ok := input[key].(string)
		if !ok {
			continue
		}
		val := strings.TrimSpace(str)
		if val == "" || len(val) > 128 {
			continue
		}
		out[key] = val
	}
	if rawMACs := stringSlice(input["macAddresses"]); len(rawMACs) > 0 {
		seen := make(map[string]struct{}, len(rawMACs))
		macs := make([]string, 0, len(rawMACs))
		for _, mac := range rawMACs {
			mac = strings.ToLower(strings.TrimSpace(mac))
			if mac == "" || len(mac) > 32 {
				continue
			}
			if _, exists := seen[mac]; exists {
				continue
			}
			seen[mac] = struct{}{}
			macs = append(macs, mac)
			if len(macs) >= 32 {
				break
			}
		}
		if len(macs) > 0 {
			slices.Sort(macs)
			out["macAddresses"] = macs
		}
	}
	return out
}

func stringSlice(raw any) []string {
	switch value := raw.(type) {
	case []string:
		return append([]string(nil), value...)
	case []any:
		items := make([]string, 0, len(value))
		for _, item := range value {
			if text := strings.TrimSpace(fmt.Sprint(item)); text != "" {
				items = append(items, text)
			}
		}
		return items
	default:
		return nil
	}
}

var (
	slugPattern           = regexp.MustCompile(`[^a-z0-9._-]+`)
	domainPattern         = regexp.MustCompile(`^(\*\.)?[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)*$`)
	envNamePattern        = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	imagePullEveryPattern = regexp.MustCompile(`^every_([0-9]+[wdhms])+$`)
)

func NormalizeSlug(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = slugPattern.ReplaceAllString(value, "-")
	value = strings.Trim(value, "-")
	if value == "" {
		return "docker-project"
	}
	return value
}

func validateDockerOperationCallback(item domaindocker.Operation, input domaindocker.OperationCallbackInput) (string, string, error) {
	if err := authorizeRunnerOperation(item, input.Authorization); err != nil {
		return "", "", err
	}
	workerID := strings.TrimSpace(input.WorkerID)
	if input.Authorization.HostBound() && workerID != input.Authorization.HostID {
		return "", "", fmt.Errorf("%w: Docker runner credential is bound to another worker", apperrors.ErrAccessDenied)
	}
	if workerID == "" {
		return "", "", fmt.Errorf("%w: docker worker id is required", apperrors.ErrInvalidArgument)
	}
	claimedBy := strings.TrimSpace(item.ClaimedByWorkerID)
	if claimedBy == "" {
		return "", "", fmt.Errorf("%w: docker operation must be claimed before callback", apperrors.ErrAccessDenied)
	}
	if claimedBy != workerID {
		return "", "", fmt.Errorf("%w: docker operation is claimed by another worker", apperrors.ErrAccessDenied)
	}
	if item.CallbackToken == "" || subtle.ConstantTimeCompare([]byte(item.CallbackToken), []byte(strings.TrimSpace(input.CallbackToken))) != 1 {
		return "", "", fmt.Errorf("%w: invalid docker operation callback token", apperrors.ErrAccessDenied)
	}
	status := strings.TrimSpace(input.Status)
	if status == "" {
		status = OperationStatusRunning
	}
	if !validCallbackStatus(status) {
		return "", "", fmt.Errorf("%w: unsupported docker callback status %s", apperrors.ErrInvalidArgument, status)
	}
	if err := validateRuntimeEndpoint(stringValue(input.Payload, "endpoint")); err != nil {
		return "", "", err
	}
	return workerID, status, nil
}
