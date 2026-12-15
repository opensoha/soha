package aigateway

import (
	"context"
	"fmt"
	"reflect"
	"regexp"
	"sync"
	"time"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	"github.com/opensoha/soha/internal/application/aigateway/relayport"
	appcompute "github.com/opensoha/soha/internal/application/compute"
	appvirtualization "github.com/opensoha/soha/internal/application/virtualization"
	domainaigateway "github.com/opensoha/soha/internal/domain/aigateway"
	domainalert "github.com/opensoha/soha/internal/domain/alert"
	domainapp "github.com/opensoha/soha/internal/domain/application"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaincopilot "github.com/opensoha/soha/internal/domain/copilot"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domaindocker "github.com/opensoha/soha/internal/domain/docker"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainoperation "github.com/opensoha/soha/internal/domain/operation"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	domainvirtualization "github.com/opensoha/soha/internal/domain/virtualization"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const manifestVersion = "v1alpha1"

const rotatedTokenDefaultTTL = 90 * 24 * time.Hour

const (
	defaultRelayTimeout           = 120 * time.Second
	defaultRelayStreamTimeout     = 300 * time.Second
	defaultRelayFirstByteTimeout  = 30 * time.Second
	defaultRelayStreamIdleTimeout = 60 * time.Second
	defaultRelayMaxRequestBytes   = 32 << 20
)

var gatewaySensitiveValuePattern = regexp.MustCompile(`(?i)(token|password|passwd|secret|api[_-]?key|authorization|credential)(\s*[:=]\s*)((?:Bearer\s+)?[^\s,;]+)`)

type AuditRecorder interface {
	Record(context.Context, domainaudit.Entry) error
}

type OperationRecorder interface {
	Record(context.Context, domainoperation.Entry) error
}

type RateLimitBackend interface {
	IncrementRateLimitCounter(context.Context, domainaigateway.RateLimitCounter) (domainaigateway.RateLimitCounter, error)
	ApplyRateLimitState(context.Context, domainaigateway.RateLimitState) (domainaigateway.RateLimitState, error)
}

type ApplicationService interface {
	List(context.Context, domainidentity.Principal, domainapp.Filter) ([]domainapp.App, error)
	Create(context.Context, domainidentity.Principal, domainapp.UpsertInput) (domainapp.App, error)
	ListServices(context.Context, domainidentity.Principal, string) ([]domainapp.Service, error)
}

type DeliveryApplicationReader interface {
	GetApplicationDetail(context.Context, domainidentity.Principal, string) (domaindelivery.ApplicationDetail, error)
	GetApplicationEnvironmentDetail(context.Context, domainidentity.Principal, string) (domaindelivery.ApplicationEnvironmentDetail, error)
}

type DeliveryActionExecutor interface {
	TriggerApplicationDeliveryAction(context.Context, domainidentity.Principal, string, domaindelivery.ApplicationDeliveryActionInput) (domaindelivery.ApplicationDeliveryActionResult, error)
}

type DeliveryEnvironmentApprovalGate interface {
	DeliveryActionRequiresApproval(context.Context, domainidentity.Principal, string, string) (bool, error)
	AuthorizeDeliveryEnvironmentApproval(context.Context, domainidentity.Principal, string, string) error
}

type DeliveryWorkflowService interface {
	CreateDeliveryPlan(context.Context, domainidentity.Principal, domaindelivery.DeliveryPlanInput) (domaindelivery.DeliveryPlan, error)
	ConfirmDeliveryPlan(context.Context, domainidentity.Principal, string) (domaindelivery.DeliveryPlanConfirmResult, error)
}

type ReleaseBundleReader interface {
	ListReleaseBundles(context.Context, domainidentity.Principal, domaindelivery.ReleaseBundleFilter) ([]domaindelivery.ReleaseBundle, error)
	GetReleaseBundle(context.Context, domainidentity.Principal, string) (domaindelivery.ReleaseBundle, error)
	ListReleaseBundleArtifacts(context.Context, domainidentity.Principal, string) ([]domaindelivery.ExecutionArtifact, error)
}

type ExecutionTaskReader interface {
	ListExecutionTasks(context.Context, domainidentity.Principal, domaindelivery.ExecutionTaskFilter) ([]domaindelivery.ExecutionTask, error)
	GetExecutionTask(context.Context, domainidentity.Principal, string) (domaindelivery.ExecutionTask, error)
	ListExecutionLogs(context.Context, domainidentity.Principal, string, int) ([]domaindelivery.ExecutionLog, error)
}

type DeliveryService interface {
	DeliveryApplicationReader
	DeliveryActionExecutor
	DeliveryWorkflowService
	ReleaseBundleReader
	ExecutionTaskReader
}

type CatalogService interface {
	ListWorkflowTemplates(context.Context, domainidentity.Principal) ([]domaincatalog.WorkflowTemplate, error)
}

type PodResourceReader interface {
	ListPods(context.Context, domainidentity.Principal, string, string) ([]domainresource.PodView, error)
	GetPodDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.PodDetailView, error)
	GetPodLogs(context.Context, domainidentity.Principal, string, string, string, string, int64, int64, bool, string) (domainresource.PodLogsView, error)
}

type DeploymentResourceReader interface {
	ListDeployments(context.Context, domainidentity.Principal, string, string) ([]domainresource.DeploymentView, error)
	GetDeploymentRolloutStatus(context.Context, domainidentity.Principal, string, string, string) (domainresource.DeploymentRolloutStatusView, error)
}

type NetworkResourceReader interface {
	ListServices(context.Context, domainidentity.Principal, string, string) ([]domainresource.ServiceView, error)
	ListIngresses(context.Context, domainidentity.Principal, string, string) ([]domainresource.IngressView, error)
}

type GatewayResourceReader interface {
	ListGatewayClasses(context.Context, domainidentity.Principal, string) ([]domainresource.GatewayClassView, error)
	ListGateways(context.Context, domainidentity.Principal, string, string) ([]domainresource.GatewayView, error)
	ListHTTPRoutes(context.Context, domainidentity.Principal, string, string) ([]domainresource.HTTPRouteView, error)
}

type GatewayPolicyResourceReader interface {
	ListBackendTLSPolicies(context.Context, domainidentity.Principal, string, string) ([]domainresource.BackendTLSPolicyView, error)
	ListGRPCRoutes(context.Context, domainidentity.Principal, string, string) ([]domainresource.GRPCRouteView, error)
	ListReferenceGrants(context.Context, domainidentity.Principal, string, string) ([]domainresource.ReferenceGrantView, error)
}

type StorageResourceReader interface {
	ListPersistentVolumeClaims(context.Context, domainidentity.Principal, string, string) ([]domainresource.PersistentVolumeClaimView, error)
	ListPersistentVolumes(context.Context, domainidentity.Principal, string) ([]domainresource.PersistentVolumeView, error)
	ListStorageClasses(context.Context, domainidentity.Principal, string) ([]domainresource.StorageClassView, error)
}

type NodeResourceReader interface {
	GetNodeDetail(context.Context, domainidentity.Principal, string, string) (domainresource.NodeDetailView, error)
}

type ClusterEventReader interface {
	ListClusterEvents(context.Context, domainidentity.Principal, string, string, int) ([]domainresource.ClusterEventView, error)
}

type ResourceService interface {
	PodResourceReader
	DeploymentResourceReader
	NetworkResourceReader
	GatewayResourceReader
	GatewayPolicyResourceReader
	StorageResourceReader
	NodeResourceReader
	ClusterEventReader
}

type KubernetesWorkbenchReadService interface {
	ListNamespaces(context.Context, domainidentity.Principal, string) ([]domainresource.NamespaceView, error)
	GetWorkloadOverview(context.Context, domainidentity.Principal, string, string) (domainresource.WorkloadOverviewView, error)
	ListConfigMaps(context.Context, domainidentity.Principal, string, string) ([]domainresource.ConfigMapView, error)
	ListSecrets(context.Context, domainidentity.Principal, string, string) ([]domainresource.SecretView, error)
	ListHelmReleases(context.Context, domainidentity.Principal, string, string) ([]domainresource.HelmReleaseView, error)
}

type KubernetesDiagnosticReadService interface {
	ListCRDs(context.Context, domainidentity.Principal, string) ([]domainresource.CRDView, error)
	ListCRDResources(context.Context, domainidentity.Principal, string, string, string) ([]domainresource.CustomResourceView, error)
	GetPodMetrics(context.Context, domainidentity.Principal, string, string, string, int, int) (domainresource.PodMetricsView, error)
	GetDeploymentMetrics(context.Context, domainidentity.Principal, string, string, string, int, int) (domainresource.ResourceMetricsView, error)
}

type KubernetesWorkloadSnapshotService interface {
	GenerateWorkloadSnapshot(context.Context, domainidentity.Principal, string, domainresource.WorkloadSnapshotRequest) (domainresource.WorkloadSnapshot, error)
}

type AnalysisArtifactRecorder interface {
	RecordGatewayAnalysisArtifact(context.Context, domainidentity.Principal, domaincopilot.GatewayAnalysisArtifactInput) (domaincopilot.AgentRun, error)
	QueueGatewayAnalysisAgentRun(context.Context, domainidentity.Principal, domaincopilot.GatewayAnalysisAgentRunInput) (domaincopilot.AgentRun, error)
}

type OnCallResolver interface {
	GetCurrentOnCall(context.Context, domainidentity.Principal, string) (map[string]any, error)
	ResolveOnCall(context.Context, domainidentity.Principal, domainalert.OnCallResolveInput) (map[string]any, error)
}

type VirtualizationOperationsService interface {
	VMAction(context.Context, domainidentity.Principal, string, appvirtualization.VMActionInput) (domainvirtualization.Task, error)
}

type DockerOperationsService interface {
	GetOperation(context.Context, domainidentity.Principal, string) (domaindocker.Operation, error)
	PlanQuickCreateHost(context.Context, domainidentity.Principal, domaindocker.QuickCreateHostInput) (domainoperation.Plan, error)
	QuickCreateHost(context.Context, domainidentity.Principal, domaindocker.QuickCreateHostInput) (domaindocker.Operation, error)
	PlanProjectDeploy(context.Context, domainidentity.Principal, string, domaindocker.ProjectDeployInput) (domainoperation.Plan, error)
	DeployProject(context.Context, domainidentity.Principal, string, domaindocker.ProjectDeployInput) (domaindocker.Operation, error)
	ServiceAction(context.Context, domainidentity.Principal, string, domaindocker.ServiceActionInput) (domaindocker.Operation, error)
}

type ComputeReadService interface {
	Overview(context.Context, domainidentity.Principal) (sohaapi.ComputeOverview, error)
	GetResource(context.Context, domainidentity.Principal, string, string, string) (map[string]any, error)
	ListResourceRelations(context.Context, domainidentity.Principal, string, string, string, string, int) (sohaapi.ComputeResourceRelations, error)
	ListTasks(context.Context, domainidentity.Principal, appcompute.TaskFilter) (sohaapi.ComputeTaskListEnvelope, error)
	GetTask(context.Context, domainidentity.Principal, string, string) (sohaapi.ComputeTaskView, error)
	ListTaskLogs(context.Context, domainidentity.Principal, string, string) (sohaapi.ComputeTaskLogListEnvelope, error)
}

type Service struct {
	permissions             *appaccess.PermissionResolver
	identity                CurrentPrincipalReader
	audit                   AuditRecorder
	operations              OperationRecorder
	capabilityGuard         CapabilityApprovalGuard
	nativeTaskGuard         NativeTaskGuard
	protectedDurableStorage bool

	personalTokens  PersonalAccessTokenRepository
	tokenRotations  TokenRotationRepository
	serviceAccounts ServiceAccountRepository
	clients         AIClientRepository
	toolGrants      ToolGrantRepository
	accessPolicies  AccessPolicyRepository
	skillBindings   SkillBindingRepository
	auditLogs       AuditLogRepository
	approvals       ApprovalRepository
	rateLimitRepo   RateLimitRepository
	llmRelayRepo    LLMRelayRepository
	secrets         SecretReferenceResolver

	rateLimits          RateLimitBackend
	relayMu             sync.RWMutex
	relayConfig         LLMRelayConfig
	relaySelector       *relaySelector
	relayCredentials    *relayCredentialCodec
	relayTransport      relayport.Transport
	relayCache          *relayResponseCache
	relayConcurrencyMu  sync.Mutex
	relayConcurrency    map[string]int
	relayHealthMu       sync.Mutex
	relayHealthCtx      context.Context
	relayHealthCancel   context.CancelFunc
	apps                ApplicationService
	delivery            DeliveryService
	catalog             CatalogService
	resources           ResourceService
	copilot             AnalysisArtifactRecorder
	oncall              OnCallResolver
	virtualization      VirtualizationOperationsService
	docker              DockerOperationsService
	compute             ComputeReadService
	networkAccess       NetworkAccessPreviewService
	networkEnrollments  NetworkEnrollmentService
	networkAccessGrants NetworkAccessGrantService
	networkTelemetry    NetworkTelemetryService
	registry            *capabilityRegistry
}

func NewWithDeps(deps ServiceDeps) *Service {
	relayConfig := normalizedRelayConfig(deps.RelayConfig)
	credentials := newRelayCredentialCodec(relayConfig)
	service := &Service{
		protectedDurableStorage: deps.ProtectedDurableStorage && relayConfig.CredentialEncryptionKeys.Active().ID() != "",
		permissions:             deps.Permissions,
		identity:                deps.Identity,
		audit:                   deps.Audit,
		personalTokens:          deps.PersonalTokens,
		tokenRotations:          deps.TokenRotations,
		serviceAccounts:         deps.ServiceAccounts,
		clients:                 deps.Clients,
		toolGrants:              deps.ToolGrants,
		accessPolicies:          deps.AccessPolicies,
		skillBindings:           deps.SkillBindings,
		auditLogs:               deps.AuditLogs,
		approvals:               deps.Approvals,
		rateLimitRepo:           deps.RateLimits,
		llmRelayRepo:            deps.LLMRelay,
		secrets:                 deps.Secrets,
		rateLimits:              deps.RateLimitBackend,
		relayConfig:             relayConfig,
		relayTransport:          deps.RelayTransport,
		relaySelector:           newRelaySelector(deps.LLMRelay),
		relayCredentials:        credentials,
		registry:                newDefaultCapabilityRegistry(),
	}
	service.relayCache = newRelayResponseCache(deps.LLMRelay, credentials, relayConfig)
	return service
}

func (s *Service) SetCapabilityProviders(providers ...CapabilityProvider) error {
	registry, err := newCapabilityRegistry(providers...)
	if err != nil {
		return err
	}
	s.registry = registry
	return nil
}

func (s *Service) AddCapabilityProviders(providers ...CapabilityProvider) error {
	registry := s.gatewayRegistry()
	if err := registry.addProviders(providers...); err != nil {
		return err
	}
	s.registry = registry
	return nil
}

func (s *Service) SetDeliveryServices(apps ApplicationService, delivery DeliveryService) {
	s.apps = apps
	s.delivery = delivery
}

func (s *Service) SetCatalogService(catalog CatalogService) {
	s.catalog = catalog
}

func (s *Service) SetResourceService(resources ResourceService) {
	s.resources = resources
}

func (s *Service) SetAnalysisArtifactRecorder(copilot AnalysisArtifactRecorder) {
	s.copilot = copilot
}

func (s *Service) SetOperationRecorder(operations OperationRecorder) {
	s.operations = operations
}

func (s *Service) SetRateLimitBackend(rateLimits RateLimitBackend) {
	s.rateLimits = rateLimits
}

func (s *Service) SetOnCallResolver(oncall OnCallResolver) {
	s.oncall = oncall
}

func (s *Service) SetOperationsServices(virtualization VirtualizationOperationsService, docker DockerOperationsService) {
	s.virtualization = virtualization
	s.docker = docker
}

func (s *Service) SetComputeService(compute ComputeReadService) {
	s.compute = compute
}

func (s *Service) personalTokenRepository() PersonalAccessTokenRepository {
	if s != nil && s.personalTokens != nil {
		return s.personalTokens
	}
	return nil
}

func (s *Service) serviceAccountRepository() ServiceAccountRepository {
	if s != nil && s.serviceAccounts != nil {
		return s.serviceAccounts
	}
	return nil
}

func (s *Service) clientRepository() AIClientRepository {
	if s != nil && s.clients != nil {
		return s.clients
	}
	return nil
}

func (s *Service) toolGrantRepository() ToolGrantRepository {
	if s != nil && s.toolGrants != nil {
		return s.toolGrants
	}
	return nil
}

func (s *Service) accessPolicyRepository() AccessPolicyRepository {
	if s != nil && s.accessPolicies != nil {
		return s.accessPolicies
	}
	return nil
}

func (s *Service) skillBindingRepository() SkillBindingRepository {
	if s != nil && s.skillBindings != nil {
		return s.skillBindings
	}
	return nil
}

func (s *Service) auditLogRepository() AuditLogRepository {
	if s != nil && s.auditLogs != nil {
		return s.auditLogs
	}
	return nil
}

func (s *Service) approvalRepository() ApprovalRepository {
	if s != nil && s.approvals != nil {
		return s.approvals
	}
	return nil
}

func (s *Service) rateLimitRepository() RateLimitRepository {
	if s != nil && s.rateLimitRepo != nil {
		return s.rateLimitRepo
	}
	return nil
}

func (s *Service) llmRelayRepository() LLMRelayRepository {
	if s != nil && s.llmRelayRepo != nil {
		return s.llmRelayRepo
	}
	return nil
}

func normalizedRelayConfig(cfg LLMRelayConfig) LLMRelayConfig {
	if cfg.DefaultTimeout <= 0 {
		cfg.DefaultTimeout = defaultRelayTimeout
	}
	if cfg.StreamTimeout <= 0 {
		cfg.StreamTimeout = defaultRelayStreamTimeout
	}
	if cfg.FirstByteTimeout <= 0 {
		cfg.FirstByteTimeout = defaultRelayFirstByteTimeout
	}
	if cfg.StreamIdleTimeout <= 0 {
		cfg.StreamIdleTimeout = defaultRelayStreamIdleTimeout
	}
	if cfg.HealthCheckInterval <= 0 {
		cfg.HealthCheckInterval = time.Minute
	}
	if cfg.MaxRequestBodyBytes <= 0 {
		cfg.MaxRequestBodyBytes = defaultRelayMaxRequestBytes
	}
	return cfg
}

func (s *Service) currentRelayState() (LLMRelayConfig, relayport.Transport) {
	s.relayMu.RLock()
	defer s.relayMu.RUnlock()
	return s.relayConfig, s.relayTransport
}

func (s *Service) currentRelayConfig() LLMRelayConfig {
	s.relayMu.RLock()
	defer s.relayMu.RUnlock()
	return s.relayConfig
}

func (s *Service) currentRelayTransport() relayport.Transport {
	s.relayMu.RLock()
	defer s.relayMu.RUnlock()
	return s.relayTransport
}

func (s *Service) ReconfigureRelay(cfg LLMRelayConfig, transport relayport.Transport) error {
	if s == nil {
		return fmt.Errorf("%w: AI Gateway service is required", apperrors.ErrInvalidArgument)
	}
	prev := s.currentRelayConfig()
	if cfg.CredentialEncryptionKey == "" {
		cfg.CredentialEncryptionKey = prev.CredentialEncryptionKey
	}
	if cfg.CredentialEncryptionKeys.Active().ID() == "" {
		cfg.CredentialEncryptionKeys = prev.CredentialEncryptionKeys
	}
	nextCfg := normalizedRelayConfig(cfg)
	if nextCfg.Enabled {
		if err := validateRelayTransportValue(transport); err != nil {
			return err
		}
	}
	credentials := newRelayCredentialCodec(nextCfg)
	cache := newRelayResponseCache(s.llmRelayRepository(), credentials, nextCfg)

	s.relayMu.Lock()
	s.relayConfig = nextCfg
	s.relayTransport = transport
	s.relayCredentials = credentials
	s.relayCache = cache
	s.relayMu.Unlock()

	s.restartRelayHealthChecks()
	return nil
}

func (s *Service) ValidateRelayTransport() error {
	cfg, transport := s.currentRelayState()
	if !cfg.Enabled {
		return nil
	}
	return validateRelayTransportValue(transport)
}

func (s *Service) requireRelayTransport() error {
	return validateRelayTransportValue(s.currentRelayTransport())
}

func validateRelayTransportValue(transport relayport.Transport) error {
	if transport != nil {
		value := reflect.ValueOf(transport)
		switch value.Kind() {
		case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
			if !value.IsNil() {
				return nil
			}
		default:
			return nil
		}
	}
	return fmt.Errorf("%w: AI Gateway relay transport is not configured", apperrors.ErrServiceUnavailable)
}
