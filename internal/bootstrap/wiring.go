package bootstrap

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"io"
	"net/http"
	"strings"
	"time"

	contractenv "github.com/opensoha/soha/contracts/agent/environment"
	apiHandlers "github.com/opensoha/soha/internal/api/handlers"
	accesshandler "github.com/opensoha/soha/internal/api/handlers/access"
	apphostinghandler "github.com/opensoha/soha/internal/api/handlers/apphosting"
	directorysynchandler "github.com/opensoha/soha/internal/api/handlers/directorysync"
	outpostruntimehandler "github.com/opensoha/soha/internal/api/handlers/outpostruntime"
	providerportalhandler "github.com/opensoha/soha/internal/api/handlers/providerportal"
	radiushandler "github.com/opensoha/soha/internal/api/handlers/radiusdeployment"
	apiRoutes "github.com/opensoha/soha/internal/api/routes"
	appaccess "github.com/opensoha/soha/internal/application/access"
	appagentharness "github.com/opensoha/soha/internal/application/agentharness"
	appaieval "github.com/opensoha/soha/internal/application/aieval"
	appaigateway "github.com/opensoha/soha/internal/application/aigateway"
	appaiproduction "github.com/opensoha/soha/internal/application/aiproduction"
	appannouncement "github.com/opensoha/soha/internal/application/announcement"
	appregistry "github.com/opensoha/soha/internal/application/app"
	appapphosting "github.com/opensoha/soha/internal/application/apphosting"
	appaudit "github.com/opensoha/soha/internal/application/audit"
	appbuild "github.com/opensoha/soha/internal/application/build"
	appcatalog "github.com/opensoha/soha/internal/application/catalog"
	appcluster "github.com/opensoha/soha/internal/application/cluster"
	appcollab "github.com/opensoha/soha/internal/application/collaboration"
	appcompanion "github.com/opensoha/soha/internal/application/companion"
	appcompute "github.com/opensoha/soha/internal/application/compute"
	appcontentdlp "github.com/opensoha/soha/internal/application/contentdlp"
	appcontenttransfer "github.com/opensoha/soha/internal/application/contenttransfer"
	appcopilot "github.com/opensoha/soha/internal/application/copilot"
	appdelivery "github.com/opensoha/soha/internal/application/delivery"
	appdeliverygovernance "github.com/opensoha/soha/internal/application/deliverygovernance"
	appdeliverytest "github.com/opensoha/soha/internal/application/deliverytest"
	appdeliverytrigger "github.com/opensoha/soha/internal/application/deliverytrigger"
	appdirectorysync "github.com/opensoha/soha/internal/application/directorysync"
	appdocker "github.com/opensoha/soha/internal/application/docker"
	appendpointcontrol "github.com/opensoha/soha/internal/application/endpointcontrol"
	appevent "github.com/opensoha/soha/internal/application/event"
	appexecution "github.com/opensoha/soha/internal/application/execution"
	appidentity "github.com/opensoha/soha/internal/application/identity"
	appidentityprovider "github.com/opensoha/soha/internal/application/identityprovider"
	appknowledge "github.com/opensoha/soha/internal/application/knowledge"
	appknowledgegraph "github.com/opensoha/soha/internal/application/knowledgegraph"
	appmanifest "github.com/opensoha/soha/internal/application/manifest"
	appmemory "github.com/opensoha/soha/internal/application/memory"
	appmenu "github.com/opensoha/soha/internal/application/menu"
	appmfa "github.com/opensoha/soha/internal/application/mfa"
	appmodule "github.com/opensoha/soha/internal/application/module"
	appmonitoring "github.com/opensoha/soha/internal/application/monitoring"
	appmultiagent "github.com/opensoha/soha/internal/application/multiagent"
	appnetworkaccess "github.com/opensoha/soha/internal/application/networkaccess"
	appnetworkproxy "github.com/opensoha/soha/internal/application/networkproxy"
	appobservability "github.com/opensoha/soha/internal/application/observability"
	appoperation "github.com/opensoha/soha/internal/application/operation"
	appoutpostruntime "github.com/opensoha/soha/internal/application/outpostruntime"
	appplugin "github.com/opensoha/soha/internal/application/plugin"
	appproviderportal "github.com/opensoha/soha/internal/application/providerportal"
	appregistryconn "github.com/opensoha/soha/internal/application/registry"
	apprelease "github.com/opensoha/soha/internal/application/release"
	appresource "github.com/opensoha/soha/internal/application/resource"
	appruntimeconfig "github.com/opensoha/soha/internal/application/runtimeconfig"
	appscopegrant "github.com/opensoha/soha/internal/application/scopegrant"
	appsecret "github.com/opensoha/soha/internal/application/secret"
	appsettings "github.com/opensoha/soha/internal/application/settings"
	appsoftware "github.com/opensoha/soha/internal/application/software"
	appsystemintegration "github.com/opensoha/soha/internal/application/systemintegration"
	apptemplateupdate "github.com/opensoha/soha/internal/application/templateupdate"
	appvirtualization "github.com/opensoha/soha/internal/application/virtualization"
	appwork "github.com/opensoha/soha/internal/application/work"
	appworkflow "github.com/opensoha/soha/internal/application/workflow"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaincluster "github.com/opensoha/soha/internal/domain/cluster"
	domaincopilot "github.com/opensoha/soha/internal/domain/copilot"
	directorysyncdomain "github.com/opensoha/soha/internal/domain/directorysync"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainsettings "github.com/opensoha/soha/internal/domain/settings"
	agentinfra "github.com/opensoha/soha/internal/infrastructure/agent"
	companionartifactinfra "github.com/opensoha/soha/internal/infrastructure/companionartifact"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
	dbinfra "github.com/opensoha/soha/internal/infrastructure/db"
	feishudirectory "github.com/opensoha/soha/internal/infrastructure/directoryconnector/feishu"
	directoryproviders "github.com/opensoha/soha/internal/infrastructure/directoryconnector/providers"
	"github.com/opensoha/soha/internal/infrastructure/endpointcredentials"
	executionbackendinfra "github.com/opensoha/soha/internal/infrastructure/executionbackend"
	gitlabinfra "github.com/opensoha/soha/internal/infrastructure/gitlab"
	informerinfra "github.com/opensoha/soha/internal/infrastructure/informer"
	knowledgeconnectors "github.com/opensoha/soha/internal/infrastructure/knowledge/connectors"
	knowledgemodelgateway "github.com/opensoha/soha/internal/infrastructure/knowledge/modelgateway"
	k8sinfra "github.com/opensoha/soha/internal/infrastructure/kubernetes"
	loggerinfra "github.com/opensoha/soha/internal/infrastructure/logger"
	manifestruntimeinfra "github.com/opensoha/soha/internal/infrastructure/manifestruntime"
	mcpinfra "github.com/opensoha/soha/internal/infrastructure/mcp"
	mcplogsinfra "github.com/opensoha/soha/internal/infrastructure/mcp/logs"
	mcpmetricsinfra "github.com/opensoha/soha/internal/infrastructure/mcp/metrics"
	observabilityproviderinfra "github.com/opensoha/soha/internal/infrastructure/observabilityprovider"
	plugininfra "github.com/opensoha/soha/internal/infrastructure/pluginrepo"
	ratelimitinfra "github.com/opensoha/soha/internal/infrastructure/ratelimit"
	releasebackendinfra "github.com/opensoha/soha/internal/infrastructure/releasebackend"
	resourcebackendinfra "github.com/opensoha/soha/internal/infrastructure/resourcebackend"
	samlinfra "github.com/opensoha/soha/internal/infrastructure/saml"
	softwarefetchinfra "github.com/opensoha/soha/internal/infrastructure/softwarefetch"
	softwareobjectstoreinfra "github.com/opensoha/soha/internal/infrastructure/softwareobjectstore"
	vaultsecretinfra "github.com/opensoha/soha/internal/infrastructure/vaultsecret"
	virtualizationinfra "github.com/opensoha/soha/internal/infrastructure/virtualization"
	webauthninfra "github.com/opensoha/soha/internal/infrastructure/webauthn"
	"github.com/opensoha/soha/internal/networkidentity"
	"github.com/opensoha/soha/internal/networkingestquery"
	"github.com/opensoha/soha/internal/platform/dbtx"
	"github.com/opensoha/soha/internal/platform/keyring"
	"github.com/opensoha/soha/internal/platform/redaction"
	"github.com/opensoha/soha/internal/platform/runtimeinfo"
	"github.com/opensoha/soha/internal/platform/runtimeobs"
	"github.com/opensoha/soha/internal/policy"
	agentharnessrepo "github.com/opensoha/soha/internal/repository/agentharness"
	aievalrepo "github.com/opensoha/soha/internal/repository/aieval"
	aigatewayrepo "github.com/opensoha/soha/internal/repository/aigateway"
	aiproductionrepo "github.com/opensoha/soha/internal/repository/aiproduction"
	alertrepo "github.com/opensoha/soha/internal/repository/alert"
	announcementrepo "github.com/opensoha/soha/internal/repository/announcement"
	applicationrepo "github.com/opensoha/soha/internal/repository/application"
	auditrepo "github.com/opensoha/soha/internal/repository/auditlog"
	buildrepo "github.com/opensoha/soha/internal/repository/build"
	catalogrepo "github.com/opensoha/soha/internal/repository/catalog"
	clusterrepo "github.com/opensoha/soha/internal/repository/cluster"
	companionrepo "github.com/opensoha/soha/internal/repository/companion"
	conditionalmutationrepo "github.com/opensoha/soha/internal/repository/conditionalmutation"
	copilotrepo "github.com/opensoha/soha/internal/repository/copilot"
	dashboardrepo "github.com/opensoha/soha/internal/repository/dashboard"
	deliveryrepo "github.com/opensoha/soha/internal/repository/delivery"
	deliverytestrepo "github.com/opensoha/soha/internal/repository/deliverytest"
	deliverytriggerrepo "github.com/opensoha/soha/internal/repository/deliverytrigger"
	directorysyncrepo "github.com/opensoha/soha/internal/repository/directorysync"
	dockerrepo "github.com/opensoha/soha/internal/repository/docker"
	dockerterminalrepo "github.com/opensoha/soha/internal/repository/dockerterminal"
	eventrepo "github.com/opensoha/soha/internal/repository/eventstream"
	identitymfarepo "github.com/opensoha/soha/internal/repository/identitymfa"
	identityproviderrepo "github.com/opensoha/soha/internal/repository/identityprovider"
	knowledgerepo "github.com/opensoha/soha/internal/repository/knowledge"
	knowledgegraphrepo "github.com/opensoha/soha/internal/repository/knowledgegraph"
	manifestrepo "github.com/opensoha/soha/internal/repository/manifest"
	memoryrepo "github.com/opensoha/soha/internal/repository/memory"
	menurepo "github.com/opensoha/soha/internal/repository/menu"
	multiagentrepo "github.com/opensoha/soha/internal/repository/multiagent"
	networkaccessrepo "github.com/opensoha/soha/internal/repository/networkaccess"
	networkproxyrepo "github.com/opensoha/soha/internal/repository/networkproxy"
	networkruntimerepo "github.com/opensoha/soha/internal/repository/networkruntime"
	operationrepo "github.com/opensoha/soha/internal/repository/operationlog"
	pluginrepo "github.com/opensoha/soha/internal/repository/plugin"
	podexecutionrepo "github.com/opensoha/soha/internal/repository/podexecution"
	podterminalrepo "github.com/opensoha/soha/internal/repository/podterminal"
	policyrepo "github.com/opensoha/soha/internal/repository/policy"
	portforwardrepo "github.com/opensoha/soha/internal/repository/portforward"
	providerportalrepo "github.com/opensoha/soha/internal/repository/providerportal"
	registryrepo "github.com/opensoha/soha/internal/repository/registry"
	releaserepo "github.com/opensoha/soha/internal/repository/release"
	resourcecreationrepo "github.com/opensoha/soha/internal/repository/resourcecreation"
	runtimeconfigrepo "github.com/opensoha/soha/internal/repository/runtimeconfig"
	scopegrantrepo "github.com/opensoha/soha/internal/repository/scopegrant"
	secretrepo "github.com/opensoha/soha/internal/repository/secret"
	settingsrepo "github.com/opensoha/soha/internal/repository/settings"
	softwarerepo "github.com/opensoha/soha/internal/repository/software"
	systemintegrationrepo "github.com/opensoha/soha/internal/repository/systemintegration"
	templateupdaterepo "github.com/opensoha/soha/internal/repository/templateupdate"
	userrepo "github.com/opensoha/soha/internal/repository/user"
	virtualizationrepo "github.com/opensoha/soha/internal/repository/virtualization"
	workrepo "github.com/opensoha/soha/internal/repository/work"
	workflowrepo "github.com/opensoha/soha/internal/repository/workflow"
	skillscatalog "github.com/opensoha/soha/skills"
	"go.uber.org/zap"
)

type infrastructure struct {
	logger          *zap.Logger
	logLevel        zap.AtomicLevel
	databaseStore   *dbinfra.Store
	clusterManager  *k8sinfra.Manager
	informers       *informerinfra.Service
	agentRegistry   *agentinfra.Registry
	mcpRegistry     *mcpinfra.Registry
	runtimeMetrics  *runtimeobs.Registry
	softwareFetcher *softwarefetchinfra.Fetcher
	lifecycleCtx    context.Context
	cancel          context.CancelFunc
}

type repositories struct {
	auditRepository               *auditrepo.Repository
	announcementRepository        *announcementrepo.Repository
	eventRepository               *eventrepo.Repository
	menuRepository                *menurepo.Repository
	operationRepository           *operationrepo.Repository
	alertRepository               *alertrepo.Repository
	applicationRepository         *applicationrepo.Repository
	buildRepository               *buildrepo.Repository
	catalogRepository             *catalogrepo.Repository
	workflowRepository            *workflowrepo.Repository
	deliveryRepository            *deliveryrepo.Repository
	deliveryTestRepository        *deliverytestrepo.Repository
	manifestRepository            *manifestrepo.Repository
	registryRepository            *registryrepo.Repository
	releaseRepository             *releaserepo.Repository
	copilotRepository             *copilotrepo.Repository
	dashboardRepository           *dashboardrepo.Repository
	identityRepository            *userrepo.Repository
	settingsRepository            *settingsrepo.Repository
	scopeGrantRepository          *scopegrantrepo.Repository
	policyRepository              *policyrepo.Repository
	clusterRepository             *clusterrepo.Repository
	virtualizationRepository      *virtualizationrepo.Repository
	dockerRepository              *dockerrepo.Repository
	aiGatewayRepository           *aigatewayrepo.Repository
	pluginRepository              *pluginrepo.Repository
	companionRepository           *companionrepo.Repository
	workRepository                *workrepo.GORMRepository
	identityProviderRepository    *identityproviderrepo.Repository
	identityMFARepository         *identitymfarepo.Repository
	knowledgeRepository           *knowledgerepo.Repository
	agentHarnessRepository        *agentharnessrepo.Repository
	aiProductionRepository        *aiproductionrepo.Repository
	evaluationRepository          *aievalrepo.Repository
	memoryRepository              *memoryrepo.Repository
	knowledgeGraphRepository      *knowledgegraphrepo.Repository
	multiAgentRepository          *multiagentrepo.Repository
	providerPortalRepository      *providerportalrepo.Repository
	portForwardRepository         *portforwardrepo.Repository
	resourceCreationRepository    *resourcecreationrepo.Repository
	podExecutionRepository        *podexecutionrepo.Repository
	conditionalMutationRepository *conditionalmutationrepo.Repository
	podTerminalRepository         *podterminalrepo.Repository
	dockerTerminalRepository      *dockerterminalrepo.Repository
	directorySyncRepository       *directorysyncrepo.Repository
	runtimeConfigRepository       *runtimeconfigrepo.Repository
	systemIntegrationRepository   *systemintegrationrepo.Repository
	secretRepository              *secretrepo.Repository
	networkAccessRepository       *networkaccessrepo.Repository
	networkRuntimeRepository      *networkruntimerepo.Repository
	networkProxyRepository        *networkproxyrepo.Repository
}

type coreServices struct {
	outpostLifecycle               *appoutpostruntime.Service
	outpostExecutor                *appoutpostruntime.ExecutorService
	managedContent                 *appcontenttransfer.Service
	endpointControls               *appendpointcontrol.Service
	permissionResolver             *appaccess.PermissionResolver
	auditService                   *appaudit.Service
	operationService               *appoperation.Service
	announcementService            *appannouncement.Service
	menuService                    *appmenu.Service
	moduleService                  *appmodule.Service
	settingsService                *appsettings.Service
	runtimeConfigService           *appruntimeconfig.Service
	identityService                *appidentity.Service
	policyEngine                   *policy.Engine
	accessService                  *appaccess.Service
	accessCatalogService           *appaccess.CatalogService
	accessManagementService        *appaccess.ManagementService
	accessConsoleService           *appaccess.ConsoleService
	systemIntegrationService       *appsystemintegration.Service
	softwareObjectStore            *softwareobjectstoreinfra.Provider
	secretService                  *appsecret.Service
	deliveryChannelSecrets         appdelivery.ChannelSecretResolver
	networkAccessService           *appnetworkaccess.Service
	networkEndpointOnboarding      *appnetworkaccess.EndpointOnboardingService
	networkEndpointResponseService *appnetworkaccess.EndpointResponseService
	networkVPNService              *appnetworkaccess.VPNService
	networkEnrollmentService       *appnetworkaccess.EnrollmentService
	networkAccessGrantService      *appnetworkaccess.AccessGrantService
	networkIngestQuery             apiHandlers.NetworkTelemetryService
	networkProxyManagement         *appnetworkproxy.Management
	proxyWorkspace                 *proxyWorkspaceServices
	radiusDeployment               *radiusDeploymentServices
	clusterService                 *appcluster.Service
	resourceService                *appresource.Service
	eventService                   *appevent.Service
	monitoringService              *appmonitoring.Service
	observabilityService           *appobservability.Service
	applicationService             *appregistry.Service
	executionService               *appexecution.Service
	buildService                   *appbuild.Service
	catalogService                 *appcatalog.Service
	scopeGrantService              *appscopegrant.Service
	registryService                *appregistryconn.Service
	releaseService                 *apprelease.Service
	pluginService                  *appplugin.Service
	softwareService                *appsoftware.Service
	appHostingService              *appapphosting.Service
	contentDLPService              *appcontentdlp.Service
	companionService               *appcompanion.Service
	workService                    *appwork.Service
	identityProviderService        *appidentityprovider.Service
	identityMFAService             *appmfa.Service
	providerPortalService          *appproviderportal.Service
	applicationOnboardingService   *appproviderportal.OnboardingService
	directorySyncService           *appdirectorysync.Service
	directoryConnections           *appdirectorysync.ConnectionService
	directorySyncConnectors        *directoryproviders.Registry
	pluginExtensions               *appplugin.ExtensionRegistry
}

type deliveryServices struct {
	workflowService           *appworkflow.Service
	computeService            *appcompute.Service
	virtualizationService     *appvirtualization.Service
	dockerService             *appdocker.Service
	dockerTerminals           *appdocker.NativeTerminals
	copilotService            *appcopilot.Service
	knowledgeService          *appknowledge.Service
	contextBuilder            *appcopilot.ContextBuilder
	evaluationService         *appaieval.Service
	advancedEvaluationService *appaieval.AdvancedService
	memoryService             *appmemory.Service
	knowledgeGraphService     *appknowledgegraph.Service
	multiAgentService         *appmultiagent.Service
	aiProductionService       *appaiproduction.Service
	agentProviderService      *appagentharness.ProviderControlPlane
	deliveryService           *appdelivery.Service
	deliveryTestService       *appdeliverytest.Service
}

type copilotProviderCatalogObserver struct {
	service *appcopilot.Service
}

func (o copilotProviderCatalogObserver) ApplyProviderCatalog(catalog appagentharness.ProviderCatalog) {
	providers := make([]domaincopilot.AgentProvider, 0, len(catalog.Providers))
	for _, provider := range catalog.Providers {
		observed := catalog.RuntimeStatuses[provider.ID]
		runtimeStatus := &domaincopilot.AgentProviderRuntimeStatus{State: "unavailable", Reason: "没有就绪的 Agent 运行器", ObservedAt: time.Now().UTC()}
		if observed.Health == "healthy" && !observed.Draining && !observed.ObservedAt.IsZero() {
			runtimeStatus.State = "ready"
			runtimeStatus.Reason = ""
			runtimeStatus.LastHeartbeatAt = &observed.ObservedAt
		}
		providers = append(providers, domaincopilot.AgentProvider{
			ID: provider.ID, Kind: provider.Kind, Name: provider.DisplayName, Enabled: true,
			Capabilities:   append([]string(nil), provider.Capabilities...),
			SupportedModes: append([]string(nil), provider.Capabilities...),
			RuntimeStatus:  runtimeStatus,
			SupportsAsync:  true, SupportsSkills: true, SupportsToolsets: true,
			Config: map[string]any{
				"adapterProtocol": provider.AdapterProtocol,
				"catalogRevision": catalog.Revision,
				"pluginId":        provider.PluginID,
				"pluginVersion":   provider.PluginVersion,
				"providerVersion": provider.ProviderVersion,
				"runtime":         provider.Runtime,
			},
		})
	}
	o.service.SetExternalAgentProviders(providers)
}

type gatewayServices struct {
	aiGatewayService *appaigateway.Service
	rateLimitBackend interface{ Close() error }
}

type handlerSet struct {
	deps                 apiRoutes.Dependencies
	collaborationService *appcollab.Service
}

func newInfrastructure(ctx context.Context, cfg *cfgpkg.Config) (*infrastructure, error) {
	lifecycleCtx, cancel := context.WithCancel(ctx)

	logger, logLevel, err := loggerinfra.NewWithAtomicLevel(cfg.Logger)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("build logger: %w", err)
	}
	softwareFetcher := softwarefetchinfra.New(appsoftware.MaxPackageBytes)

	databaseStore, err := dbinfra.New(cfg.Database, logger)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("connect database: %w", err)
	}
	cleanupDatabase := func() {
		_ = databaseStore.Close()
		cancel()
	}
	if cfg.Database.AutoMigrate {
		if err := databaseStore.MigrateFromFile(ctx, cfg.Database.ResolveMigrationPath()); err != nil {
			cleanupDatabase()
			return nil, fmt.Errorf("run migration: %w", err)
		}
	}
	if cfg.Bootstrap.SeedDefaults {
		if err := seedDefaults(ctx, databaseStore, *cfg); err != nil {
			cleanupDatabase()
			return nil, fmt.Errorf("seed bootstrap data: %w", err)
		}
		if err := syncBootstrapRuntime(ctx, databaseStore, *cfg); err != nil {
			cleanupDatabase()
			return nil, fmt.Errorf("sync bootstrap runtime data: %w", err)
		}
	}
	if err := databaseStore.Ping(ctx); err != nil {
		cleanupDatabase()
		return nil, fmt.Errorf("ping database: %w", err)
	}

	clusterManager := k8sinfra.NewManager(cfg.Kubernetes.Clusters)
	informers := informerinfra.New(clusterManager)
	if err := informers.Start(lifecycleCtx); err != nil {
		cleanupDatabase()
		return nil, fmt.Errorf("start informers: %w", err)
	}

	return &infrastructure{
		logger:          logger,
		logLevel:        logLevel,
		databaseStore:   databaseStore,
		clusterManager:  clusterManager,
		informers:       informers,
		agentRegistry:   newLifecycleAgentRegistry(lifecycleCtx, cfg.MCP.DefaultTimeout),
		mcpRegistry:     mcpinfra.NewRegistry(cfg.MCP.DefaultTimeout),
		runtimeMetrics:  runtimeobs.NewRegistry(),
		softwareFetcher: softwareFetcher,
		lifecycleCtx:    lifecycleCtx,
		cancel:          cancel,
	}, nil
}

func newLifecycleAgentRegistry(ctx context.Context, timeout time.Duration) *agentinfra.Registry {
	registry := agentinfra.NewRegistry(timeout)
	go func() {
		<-ctx.Done()
		_ = registry.Close()
	}()
	return registry
}

func newRepositories(cfg cfgpkg.Config, databaseStore *dbinfra.Store) *repositories {
	db := databaseStore.DB()
	alertRepository := alertrepo.New(db)
	alertRepository.SetUpsertBatchSize(cfg.Runtime.AlertUpsertBatchSize)
	return &repositories{
		auditRepository:               auditrepo.New(db),
		announcementRepository:        announcementrepo.New(db),
		eventRepository:               eventrepo.New(db),
		menuRepository:                menurepo.New(db),
		operationRepository:           operationrepo.New(db),
		alertRepository:               alertRepository,
		applicationRepository:         applicationrepo.New(db),
		buildRepository:               buildrepo.New(db),
		catalogRepository:             catalogrepo.New(db),
		workflowRepository:            workflowrepo.New(db, durableStorageKeys(cfg)),
		deliveryRepository:            deliveryrepo.New(db),
		deliveryTestRepository:        deliverytestrepo.New(db),
		manifestRepository:            manifestrepo.New(db),
		registryRepository:            registryrepo.New(db),
		releaseRepository:             releaserepo.New(db),
		copilotRepository:             copilotrepo.New(db, durableStorageKeys(cfg)),
		dashboardRepository:           dashboardrepo.New(db),
		identityRepository:            userrepo.New(db),
		settingsRepository:            settingsrepo.New(db),
		scopeGrantRepository:          scopegrantrepo.New(db),
		policyRepository:              policyrepo.New(db),
		clusterRepository:             clusterrepo.New(db),
		virtualizationRepository:      virtualizationrepo.New(db, virtualizationrepo.WithWorkerPoolValidation(k8sinfra.ValidateWorkerPoolKubernetesSpec)),
		dockerRepository:              dockerrepo.New(db),
		aiGatewayRepository:           aigatewayrepo.New(db),
		pluginRepository:              pluginrepo.New(db),
		companionRepository:           companionrepo.New(db),
		workRepository:                workrepo.New(db),
		identityProviderRepository:    identityproviderrepo.New(db),
		identityMFARepository:         identitymfarepo.New(db),
		knowledgeRepository:           knowledgerepo.New(db),
		agentHarnessRepository:        agentharnessrepo.New(db),
		aiProductionRepository:        aiproductionrepo.New(db),
		evaluationRepository:          aievalrepo.New(db),
		memoryRepository:              memoryrepo.New(db),
		knowledgeGraphRepository:      knowledgegraphrepo.New(db),
		multiAgentRepository:          multiagentrepo.New(db),
		providerPortalRepository:      providerportalrepo.New(db),
		portForwardRepository:         portforwardrepo.New(db),
		resourceCreationRepository:    resourcecreationrepo.New(db),
		podExecutionRepository:        podexecutionrepo.New(db, cfg.Security.CredentialEncryptionKeys),
		conditionalMutationRepository: conditionalmutationrepo.New(db, cfg.Security.CredentialEncryptionKeys),
		podTerminalRepository:         podterminalrepo.New(db, cfg.Security.CredentialEncryptionKeys),
		dockerTerminalRepository:      dockerterminalrepo.New(db, cfg.Security.CredentialEncryptionKeys),
		directorySyncRepository:       directorysyncrepo.New(db, cfg.Security.CredentialEncryptionKeys),
		runtimeConfigRepository:       runtimeconfigrepo.New(db),
		systemIntegrationRepository:   systemintegrationrepo.New(db),
		secretRepository:              secretrepo.New(db),
		networkAccessRepository:       networkaccessrepo.New(db),
		networkRuntimeRepository:      networkruntimerepo.New(db, appnetworkaccess.VPNGovernancePolicy{}),
		networkProxyRepository:        networkproxyrepo.New(db),
	}
}

func newCoreServices(ctx context.Context, cfg cfgpkg.Config, infra *infrastructure, repos *repositories) (*coreServices, error) {
	permissionResolver := appaccess.NewPermissionResolver(repos.policyRepository)
	auditService := appaudit.New(repos.auditRepository, permissionResolver)
	operationService := appoperation.New(repos.operationRepository, permissionResolver)
	vaultReader, err := newVaultKV2Reader(cfg.Security)
	if err != nil {
		return nil, err
	}
	secretService, err := appsecret.New(repos.secretRepository, permissionResolver, auditService, operationService, cfg.Security.CredentialEncryptionKeys, vaultReader)
	if err != nil {
		return nil, fmt.Errorf("build secret service: %w", err)
	}
	systemIntegrationService := appsystemintegration.New(repos.systemIntegrationRepository, permissionResolver, auditService, operationService, cfg.Security.CredentialEncryptionKeys)
	systemIntegrationService.SetInstrumentation(infra.logger.Named("system_integration").With(
		zap.String("event", "system_integration.evidence.record_failed"),
	))
	systemIntegrationService.RegisterSourceAdapter("gitlab", gitLabSourceAdapterFactory{})
	systemIntegrationService.RegisterSourceAdapter("github", gitHubSourceAdapterFactory{})
	systemIntegrationService.RegisterSourceAdapter("gitea", giteaSourceAdapterFactory{})
	systemIntegrationService.RegisterExternalPipelineAdapter("webhook", pipelineWebhookAdapterFactory{})
	systemIntegrationService.RegisterConnectionTester("ci_cd", "webhook", pipelineWebhookTesterFactory{})
	systemIntegrationService.RegisterOAuthProvider("gitlab", gitlabinfra.NewOAuthProvider())
	objectStoreFactory := softwareobjectstoreinfra.Factory{}
	systemIntegrationService.RegisterConnectionTester("storage", "s3", objectStoreFactory)
	softwareObjectStore := softwareobjectstoreinfra.NewProvider(systemIntegrationService)
	softwareStore, err := softwarerepo.New(infra.databaseStore.DB(), softwareObjectStore)
	if err != nil {
		return nil, fmt.Errorf("build software package storage: %w", err)
	}
	softwareService := appsoftware.New(softwareStore, infra.softwareFetcher, permissionResolver, auditService, operationService)
	runtimeConfigService, err := appruntimeconfig.New(ctx, repos.runtimeConfigRepository, appruntimeconfig.NewRegistry(runtimeRegistryOptions(cfg)), permissionResolver, auditService)
	if err != nil {
		return nil, fmt.Errorf("build runtime config service: %w", err)
	}
	runtimeConfigService.SetInstrumentation(infra.logger.Named("runtime_config").With(
		zap.String("event", "runtime_config.audit.record_failed"),
	))
	runtimeSnapshot := runtimeConfigService.Current()
	cfg = runtimeEffectiveConfig(cfg, runtimeSnapshot)
	if err := syncLoggerLevel(infra.logLevel, cfg.Logger.Level); err != nil {
		return nil, err
	}
	repos.alertRepository.SetUpsertBatchSize(cfg.Runtime.AlertUpsertBatchSize)
	infra.agentRegistry.SetDefaultTimeout(cfg.MCP.DefaultTimeout)
	announcementService := appannouncement.New(repos.announcementRepository, permissionResolver, auditService, operationService)
	menuService := appmenu.New(repos.menuRepository, permissionResolver, auditService, operationService)
	menuService.SetModuleState(runtimeConfigService)
	moduleService := appmodule.NewRuntime(runtimeConfigService)
	settingsService := appsettings.New(repos.settingsRepository, permissionResolver, auditService, operationService)
	if err := configureDefaultSkillsProvider(settingsService); err != nil {
		return nil, err
	}
	settingsService.SetCredentialEncryptionKeys(cfg.Security.CredentialEncryptionKeys)
	settingsService.SetAccessURL(runtimeConfigService.AccessURL)
	settingsService.SetAssistantMeshSettingsDependencies(repos.settingsRepository, repos.identityRepository)
	settingsService.SetInstrumentation(infra.logger.Named("settings").With(
		zap.String("event", "settings.evidence.record_failed"),
	))
	samlLoginRuntime := samlinfra.NewLoginRuntime()
	settingsService.SetSAMLMetadataPinner(samlLoginRuntime)
	directorySyncConnectors := directoryproviders.NewRegistry(directoryproviders.TokenResolver(
		feishudirectory.NewTenantTokenResolver(settingsService, nil, ""),
	), settingsService, repos.directorySyncRepository)

	identityService, err := appidentity.New(appidentity.Dependencies{
		Config:   cfg.Auth,
		Accounts: repos.identityRepository, Passwords: repos.identityRepository,
		Authorization: repos.identityRepository, RoleBindings: repos.identityRepository,
		TeamBindings: repos.identityRepository, Identities: repos.identityRepository,
		Sessions: repos.identityRepository, SessionAdmin: repos.identityRepository,
		EphemeralTokens: repos.identityRepository,
		CLIState:        repos.identityRepository, CLISessions: repos.identityRepository, CLIMFA: repos.identityMFARepository, CLIReceiptKeys: cfg.Security.CredentialEncryptionKeys,
		Audit: auditService, Operations: operationService, Settings: settingsService,
		SAML:        samlLoginRuntime,
		Permissions: permissionResolver, Gateway: repos.aiGatewayRepository,
	})
	if err != nil {
		infra.cancel()
		return nil, fmt.Errorf("build identity service: %w", err)
	}
	webAuthnAdapter, err := webauthninfra.New(cfg.Security.WebAuthnRPID, "Soha", cfg.Security.WebAuthnOrigins)
	if err != nil {
		infra.cancel()
		return nil, fmt.Errorf("build WebAuthn runtime: %w", err)
	}
	identityMFAService, err := appmfa.New(
		repos.identityMFARepository, repos.identityRepository, webAuthnAdapter,
		cfg.Security.CredentialEncryptionKeys, auditService,
	)
	if err != nil {
		infra.cancel()
		return nil, fmt.Errorf("build MFA service: %w", err)
	}
	identityMFAService.SetPermissionResolver(permissionResolver)
	policyEngine := policy.NewEngine()
	accessService := appaccess.New(policyEngine, repos.policyRepository, repos.scopeGrantRepository, repos.catalogRepository)
	accessService.SetPermissionResolver(permissionResolver)
	accessCatalogService := appaccess.NewCatalog(repos.identityRepository, repos.policyRepository, accessService, menuService, permissionResolver)
	accessManagementService := appaccess.NewManagement(repos.identityRepository, repos.policyRepository, permissionResolver, auditService, operationService)
	accessConsoleService := appaccess.NewConsole(accessCatalogService, accessManagementService)
	networkStack, err := newCoreNetworkStack(cfg, repos, permissionResolver, accessService, auditService, operationService, identityMFAService)
	if err != nil {
		infra.cancel()
		return nil, err
	}
	networkAccessService := networkStack.access
	networkEndpointOnboarding := networkStack.onboarding
	networkEnrollmentService := networkStack.enrollment
	networkAccessGrantService := networkStack.grants
	networkVPNService := networkStack.vpn
	networkIngestQuery := networkStack.ingestQuery
	networkProxyManagement := networkStack.proxyManagement
	directorySyncService := appdirectorysync.New(repos.directorySyncRepository, directorysyncrepo.NewDatabaseProjector(infra.databaseStore.DB()))
	directoryConnections, err := appdirectorysync.NewConnectionService(repos.directorySyncRepository, directorySyncConnectors, permissionResolver, auditService, operationService)
	if err != nil {
		return nil, fmt.Errorf("build directory connection service: %w", err)
	}
	directoryScheduler := appdirectorysync.NewScheduler(repos.directorySyncRepository, directorySyncService, func(_ context.Context, connection directorysyncdomain.Connection) (appdirectorysync.Connector, error) {
		return directorySyncConnectors.Connector(connection.ProviderType)
	})
	directoryScheduler.SetAuditRecorder(auditService)
	directoryScheduler.SetInstrumentation(infra.runtimeMetrics)
	go directoryScheduler.Start(infra.lifecycleCtx)

	platformCore, err := newPlatformCoreServices(ctx, cfg, infra, repos, permissionResolver, auditService, operationService, accessService, identityService, identityService, runtimeConfigService)
	if err != nil {
		infra.cancel()
		return nil, err
	}
	networkEndpointResponseService, err := appnetworkaccess.NewEndpointResponseService(networkAccessService, repos.networkAccessRepository, platformCore.monitoring)
	if err != nil {
		infra.cancel()
		return nil, fmt.Errorf("build endpoint response service: %w", err)
	}

	deliveryCore, err := newDeliveryCoreServices(cfg, infra, repos, permissionResolver, auditService, operationService, accessService, systemIntegrationService, identityService, secretService, platformCore.resources.Helm(), runtimeSnapshot)
	if err != nil {
		return nil, err
	}
	proxyWorkspace, radiusDeployment, err := newAdmissionRuntimeServices(cfg, infra, repos, permissionResolver, accessService, auditService, operationService, deliveryCore.execution, networkProxyManagement)
	if err != nil {
		infra.cancel()
		return nil, fmt.Errorf("build proxy workspace services: %w", err)
	}
	networkAccessService.SetMihomoBundleValidator(proxyWorkspace.bundles)
	deliveryCore.identityProvider.SetPublicAccessURL(runtimeConfigService.AccessURL)
	deliveryCore.identityProvider.SetBackchannelFallbackIssuer(defaultBackchannelFallbackIssuer(cfg.HTTP))
	identityService.SetSessionRevocationHook(func(hookCtx context.Context, userID, sessionID string) {
		deliveryCore.identityProvider.NotifyPlatformSessionRevoked(hookCtx, "", userID, sessionID)
	})
	accessManagementService.SetUserSessionRevocationHook(func(hookCtx context.Context, userID string) {
		deliveryCore.identityProvider.NotifyUserSessionsRevoked(hookCtx, "", userID)
	})
	accessManagementService.SetUserDeletionBackchannelHook(func(hookCtx context.Context, userID string) func(context.Context) {
		return deliveryCore.identityProvider.PrepareUserSessionsRevocation(hookCtx, "", userID)
	})
	companionService, err := appcompanion.New(repos.companionRepository, repos.pluginRepository, permissionResolver, auditService)
	if err != nil {
		return nil, fmt.Errorf("build companion service: %w", err)
	}
	workService, err := appwork.New(repos.workRepository, permissionResolver, auditService, appwork.Options{})
	if err != nil {
		return nil, fmt.Errorf("build work service: %w", err)
	}
	runtimeConfigService.RegisterApplier(marketplaceConfigApplier{base: cfg.Plugins.Marketplace, plugins: deliveryCore.plugins})
	runtimeConfigService.RegisterApplier(authConfigApplier{base: cfg.Auth, identity: identityService})
	runtimeConfigService.RegisterApplier(runtimeValueApplier{handlers: map[string]func(context.Context, appruntimeconfig.Snapshot) error{
		appruntimeconfig.KeyLoggerLevel: func(_ context.Context, next appruntimeconfig.Snapshot) error {
			return syncLoggerLevel(infra.logLevel, next.String(appruntimeconfig.KeyLoggerLevel, "info"))
		},
		appruntimeconfig.KeyClusterSyncParallelism: func(_ context.Context, next appruntimeconfig.Snapshot) error {
			platformCore.cluster.SetSyncLimit(next.Int(appruntimeconfig.KeyClusterSyncParallelism, 4))
			return nil
		},
		appruntimeconfig.KeyAlertUpsertBatchSize: func(_ context.Context, next appruntimeconfig.Snapshot) error {
			repos.alertRepository.SetUpsertBatchSize(next.Int(appruntimeconfig.KeyAlertUpsertBatchSize, 100))
			return nil
		},
		appruntimeconfig.KeyMCPDefaultTimeout: func(_ context.Context, next appruntimeconfig.Snapshot) error {
			infra.agentRegistry.SetDefaultTimeout(next.Duration(appruntimeconfig.KeyMCPDefaultTimeout, 10*time.Second))
			return nil
		},
		appruntimeconfig.KeyExecutionJobClusterID: func(_ context.Context, next appruntimeconfig.Snapshot) error {
			applyExecutionJobRuntimeConfig(deliveryCore.execution, next)
			return nil
		},
		appruntimeconfig.KeyExecutionJobNamespace: func(_ context.Context, next appruntimeconfig.Snapshot) error {
			applyExecutionJobRuntimeConfig(deliveryCore.execution, next)
			return nil
		},
		appruntimeconfig.KeyExecutionJobImage: func(_ context.Context, next appruntimeconfig.Snapshot) error {
			applyExecutionJobRuntimeConfig(deliveryCore.execution, next)
			return nil
		},
		appruntimeconfig.KeyExecutionJobGitImage: func(_ context.Context, next appruntimeconfig.Snapshot) error {
			applyExecutionJobRuntimeConfig(deliveryCore.execution, next)
			return nil
		},
		appruntimeconfig.KeyExecutionJobTTLSeconds: func(_ context.Context, next appruntimeconfig.Snapshot) error {
			applyExecutionJobRuntimeConfig(deliveryCore.execution, next)
			return nil
		},
	}})

	deliveryCore.providerPortal.SetMFACredentialReader(identityMFAService)
	settingsService.SetPluginSkillsProvider(pluginSkillsCatalogProvider(deliveryCore.pluginExtensions))
	contentSecurity, err := newContentSecurityServices(ctx, cfg.Database, infra, repos, accessService, permissionResolver, systemIntegrationService, secretService, auditService, identityMFAService, cfg.Security.CredentialEncryptionKeys, runtimeConfigService.AccessURL)
	if err != nil {
		infra.cancel()
		return nil, err
	}

	return &coreServices{
		endpointControls:               contentSecurity.endpoint,
		managedContent:                 contentSecurity.managed,
		appHostingService:              contentSecurity.appHosting,
		permissionResolver:             permissionResolver,
		auditService:                   auditService,
		operationService:               operationService,
		announcementService:            announcementService,
		menuService:                    menuService,
		moduleService:                  moduleService,
		settingsService:                settingsService,
		runtimeConfigService:           runtimeConfigService,
		identityService:                identityService,
		identityMFAService:             identityMFAService,
		policyEngine:                   policyEngine,
		accessService:                  accessService,
		accessCatalogService:           accessCatalogService,
		accessManagementService:        accessManagementService,
		accessConsoleService:           accessConsoleService,
		systemIntegrationService:       systemIntegrationService,
		softwareObjectStore:            softwareObjectStore,
		secretService:                  secretService,
		deliveryChannelSecrets:         deliveryChannelSecretAdapter{service: secretService, repo: repos.secretRepository, keys: cfg.Security.CredentialEncryptionKeys, vault: vaultReader},
		networkAccessService:           networkAccessService,
		networkEndpointOnboarding:      networkEndpointOnboarding,
		networkEndpointResponseService: networkEndpointResponseService,
		networkVPNService:              networkVPNService,
		networkEnrollmentService:       networkEnrollmentService,
		networkAccessGrantService:      networkAccessGrantService,
		networkIngestQuery:             networkIngestQuery,
		networkProxyManagement:         networkProxyManagement,
		proxyWorkspace:                 proxyWorkspace,
		radiusDeployment:               radiusDeployment,
		clusterService:                 platformCore.cluster,
		resourceService:                platformCore.resources,
		eventService:                   platformCore.events,
		monitoringService:              platformCore.monitoring,
		observabilityService:           platformCore.observability,
		applicationService:             deliveryCore.applications,
		executionService:               deliveryCore.execution,
		buildService:                   deliveryCore.builds,
		catalogService:                 deliveryCore.catalog,
		scopeGrantService:              deliveryCore.scopeGrants,
		registryService:                deliveryCore.registries,
		releaseService:                 deliveryCore.releases,
		pluginService:                  deliveryCore.plugins,
		softwareService:                softwareService,
		contentDLPService:              contentSecurity.content,
		companionService:               companionService,
		workService:                    workService,
		pluginExtensions:               deliveryCore.pluginExtensions,
		outpostLifecycle:               deliveryCore.outpostLifecycle,
		outpostExecutor:                deliveryCore.outpostExecutor,
		identityProviderService:        deliveryCore.identityProvider,
		providerPortalService:          deliveryCore.providerPortal,
		applicationOnboardingService:   appproviderportal.NewOnboarding(repos.providerPortalRepository, deliveryCore.providerPortal, deliveryCore.identityProvider),
		directorySyncService:           directorySyncService,
		directoryConnections:           directoryConnections,
		directorySyncConnectors:        directorySyncConnectors,
	}, nil
}

func newNetworkAccessServices(repository *networkaccessrepo.Repository, permissions *appaccess.PermissionResolver, scope appnetworkaccess.ScopeAuthorizer,
	audit appnetworkaccess.AuditRecorder, operations appnetworkaccess.OperationRecorder, keys keyring.Ring,
	credentialConfig cfgpkg.EndpointOnboardingConfig,
) (*appnetworkaccess.Service, *appnetworkaccess.EndpointOnboardingService, error) {
	base, err := appnetworkaccess.New(repository, permissions, scope, audit, operations, keys)
	if err != nil {
		return nil, nil, fmt.Errorf("build network access service: %w", err)
	}
	base.SetAccessNetworkCatalog(repository)
	onboarding, err := appnetworkaccess.NewEndpointOnboardingService(base, repository)
	if err != nil {
		return nil, nil, fmt.Errorf("build endpoint onboarding service: %w", err)
	}
	issuer, err := endpointcredentials.LoadIssuer(credentialConfig)
	if err != nil {
		return nil, nil, fmt.Errorf("load endpoint onboarding issuer: %w", err)
	}
	if issuer != nil {
		if err := onboarding.EnableProvisioning(repository, issuer); err != nil {
			return nil, nil, err
		}
	}
	return base, onboarding, nil
}

func buildNetworkIngestQuery(cfg cfgpkg.Config) (apiHandlers.NetworkTelemetryService, error) {
	if !cfg.NetworkIngestQuery.Configured() {
		return nil, nil
	}
	tlsConfig, err := networkidentity.LoadClientTLS(cfg.NetworkIngestQuery.CertFile, cfg.NetworkIngestQuery.KeyFile, cfg.NetworkIngestQuery.CAFile, cfg.NetworkIngestQuery.ServerName)
	if err != nil {
		return nil, fmt.Errorf("build network ingest query TLS: %w", err)
	}
	baseTransport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, fmt.Errorf("default HTTP transport is not configurable")
	}
	transport := baseTransport.Clone()
	transport.TLSClientConfig = tlsConfig
	client, err := networkingestquery.New(cfg.NetworkIngestQuery.URL, &http.Client{Transport: transport, Timeout: cfg.NetworkIngestQuery.Timeout}, cfg.NetworkIngestQuery.MaxResponseBytes)
	if err != nil {
		return nil, fmt.Errorf("build network ingest query client: %w", err)
	}
	return client, nil
}

func newVaultKV2Reader(config cfgpkg.SecurityConfig) (appsecret.VaultKV2Reader, error) {
	if config.SecretProvider != "vault_kv2" {
		return nil, nil
	}
	client, err := vaultsecretinfra.New(
		config.VaultKV2.Address, config.VaultKV2.Token, config.VaultKV2.Namespace,
		config.VaultKV2.Timeout, config.VaultKV2.MaxResponseBytes,
	)
	if err != nil {
		return nil, fmt.Errorf("build Vault KV v2 secret client: %w", err)
	}
	return client, nil
}

type platformCoreServices struct {
	cluster       *appcluster.Service
	resources     *appresource.Service
	events        *appevent.Service
	monitoring    *appmonitoring.Service
	observability *appobservability.Service
}

func newPlatformCoreServices(ctx context.Context, cfg cfgpkg.Config, infra *infrastructure, repos *repositories, permissions *appaccess.PermissionResolver, audit *appaudit.Service, operations *appoperation.Service, access *appaccess.Service, streamTickets appresource.LogStreamTicketIssuer, executionIdentity appresource.PodExecutionIdentity, accessURL appcluster.AccessURLResolver) (*platformCoreServices, error) {
	infra.clusterManager.SetConfigResolver(currentClusterConfigResolver(repos.clusterRepository))
	clusterService, err := appcluster.New(
		infra.clusterManager, infra.clusterManager, infra.informers,
		func(connection domaincluster.Connection) (appcluster.AgentSummaryClient, error) {
			return infra.agentRegistry.ClientFor(connection)
		},
		repos.clusterRepository, access, audit, operations,
	)
	if err != nil {
		return nil, fmt.Errorf("build cluster service: %w", err)
	}
	clusterService.SetAccessURLResolver(accessURL)
	clusterService.SetSyncLimit(cfg.Runtime.ClusterSyncParallelism)
	clusterService.SetInstrumentation(infra.logger.Named("cluster"), infra.runtimeMetrics)
	clusterService.Start(infra.lifecycleCtx)

	resourceClusters := resourcebackendinfra.NewClusters(infra.clusterManager)
	resourceCache := resourcebackendinfra.NewCache(infra.informers, cfg.Kubernetes.ReadCacheMode == cfgpkg.KubernetesReadCacheLive)
	resourceDirect := resourcebackendinfra.NewDirect(resourceClusters, resourceCache)
	observabilityService, err := appobservability.New(appobservability.Dependencies{
		DataSources:  repos.copilotRepository,
		Permissions:  permissions,
		Logs:         mcplogsinfra.DefaultRegistry(),
		ExternalLogs: observabilityproviderinfra.NewLogClient(),
		Plugins:      repos.pluginRepository,
		Audit:        audit,
		Keys:         cfg.Security.CredentialEncryptionKeys,
	})
	if err != nil {
		return nil, fmt.Errorf("build observability service: %w", err)
	}
	resourceService := appresource.New(appresource.Dependencies{
		PodTerminals: repos.podTerminalRepository, Lifecycle: infra.lifecycleCtx,
		PodExecutions: repos.podExecutionRepository, PodExecutionIdentity: executionIdentity,
		Clusters: resourceClusters, Agents: resourcebackendinfra.NewAgentClients(infra.agentRegistry), Connections: repos.clusterRepository,
		StreamTickets: streamTickets, DurableLogs: observabilityService,
		Authorizer: access, Permissions: permissions, Audit: audit, Operations: operations, CreationOperations: operations, CreationBatches: repos.resourceCreationRepository, PortForwards: repos.portForwardRepository,
		DirectCustom: resourceDirect, DirectConfiguration: resourceDirect, DirectEvents: resourceDirect, DirectResourceEvents: resourceDirect, DirectResourceGraph: resourceDirect, DirectSecurity: resourceDirect, DirectGeneric: resourceDirect, DirectResourceCreate: resourceDirect,
		DirectGateway: resourceDirect, DirectHelm: resourceDirect, DirectInventory: resourceDirect, DirectLogs: resourceDirect, DirectTopologySources: resourceDirect, DirectMonitoringInventory: resourceDirect,
		DirectNetwork: resourceDirect,
		DirectPods:    resourceDirect, DirectRBAC: resourceDirect, DirectStorage: resourceDirect, DirectTunnel: resourceDirect, DirectWorkloads: resourceDirect,
		WorkloadSnapshot: resourceDirect.BuildWorkloadSnapshot,
	})
	observabilityService.ConfigureCollection(appobservability.CollectionDependencies{
		Settings: repos.settingsRepository, Connections: repos.clusterRepository, Helm: resourceService.Helm(), PortForwards: resourceService.PortForwards(), Access: access,
	})
	if err := resourceService.PortForwards().RestorePortForwards(ctx); err != nil {
		infra.logger.Named("platform").Warn("restore port forwards failed",
			zap.String("event", "platform.port_forwards.restore_failed"),
			zap.String("error", redaction.LogText(err.Error(), 2048)),
		)
	}
	eventService := newEventService(repos.eventRepository, audit, cfg.AIGateway.ConnectorEventSink.Token)
	monitoringService, err := appmonitoring.New(appmonitoring.Dependencies{
		AlertReader: repos.alertRepository, AlertWriter: repos.alertRepository, Channels: repos.alertRepository, Silences: repos.alertRepository,
		DeliveryLogs: repos.alertRepository, Rules: repos.alertRepository, RuleRuns: repos.alertRepository, AlertEvents: repos.alertRepository,
		NotificationPolicies: repos.alertRepository, NotificationTemplates: repos.alertRepository, HealingPolicies: repos.alertRepository, HealingRuns: repos.alertRepository,
		OnCallSchedules: repos.alertRepository, OnCallRotations: repos.alertRepository, OnCallEscalations: repos.alertRepository, OnCallAssignments: repos.alertRepository,
		Integrations: repos.alertRepository, Events: repos.eventRepository, DataSources: repos.copilotRepository,
		Dashboards: repos.dashboardRepository, Audit: audit, Permissions: permissions,
		Enabled: cfg.Monitoring.Enabled, WebhookKeys: cfg.Monitoring.WebhookKeys,
	}, appmonitoring.WithTelemetryBackends(mcplogsinfra.DefaultRegistry(), mcpmetricsinfra.DefaultRegistry(), nil))
	if err != nil {
		return nil, fmt.Errorf("build monitoring service: %w", err)
	}
	return &platformCoreServices{cluster: clusterService, resources: resourceService, events: eventService, monitoring: monitoringService, observability: observabilityService}, nil
}

type deliveryCoreServices struct {
	outpostLifecycle *appoutpostruntime.Service
	outpostExecutor  *appoutpostruntime.ExecutorService
	applications     *appregistry.Service
	execution        *appexecution.Service
	builds           *appbuild.Service
	catalog          *appcatalog.Service
	scopeGrants      *appscopegrant.Service
	registries       *appregistryconn.Service
	releases         *apprelease.Service
	plugins          *appplugin.Service
	pluginExtensions *appplugin.ExtensionRegistry
	identityProvider *appidentityprovider.Service
	providerPortal   *appproviderportal.Service
}

func newDeliveryCoreServices(cfg cfgpkg.Config, infra *infrastructure, repos *repositories, permissions *appaccess.PermissionResolver, audit *appaudit.Service, operations *appoperation.Service, access *appaccess.Service, sources appregistry.GitLabClient, identity *appidentity.Service, secretService *appsecret.Service, helm apprelease.HelmReleaseRuntime, runtimeSnapshot appruntimeconfig.Snapshot) (*deliveryCoreServices, error) {
	applications := appregistry.New(repos.applicationRepository, sources, access, audit, operations)
	applications.SetPermissionResolver(permissions)
	applications.SetBuildTemplateReader(repos.catalogRepository)
	executionService := appexecution.New(
		repos.deliveryRepository, repos.buildRepository, repos.releaseRepository, executionbackendinfra.NewClusters(infra.clusterManager),
		cfg.Runtime.ExecutionJobClusterID, cfg.Runtime.ExecutionJobNamespace, cfg.Runtime.ExecutionJobImage, cfg.Runtime.ExecutionJobGitImage,
		cfg.Runtime.ExecutionJobTTLSeconds, cfg.Runtime.ExecutionRunnerToken, permissions,
	)
	executionService.SetSecretLeaseService(secretService)
	executionService.SetUploadTicketRepository(repos.deliveryRepository)
	outpostLifecycle, outpostExecutor, err := newOutpostRuntimeServices(cfg, infra, permissions, audit, executionService)
	if err != nil {
		return nil, fmt.Errorf("build Outpost lifecycle services: %w", err)
	}
	releases := apprelease.New(
		repos.releaseRepository, repos.applicationRepository, repos.catalogRepository, repos.clusterRepository, executionService, access, permissions,
		repos.eventRepository, audit, operations, releasebackendinfra.NewDirectRuntime(infra.clusterManager),
		func(connection domaincluster.Connection) (apprelease.AgentDeploymentClient, error) {
			return infra.agentRegistry.ClientFor(connection)
		},
		helm,
	)
	releases.SetFloorPolicyReader(repos.catalogRepository)
	marketplaceProvider, err := startupMarketplaceProvider(cfg.Plugins.Marketplace, runtimeSnapshot, infra.logger)
	if err != nil {
		return nil, err
	}
	pluginExtensions := appplugin.NewExtensionRegistry()
	companionStore, err := companionartifactinfra.NewStore(cfg.Plugins.Companion.StorageDir, cfg.Plugins.Companion.MaxPackageBytes)
	if err != nil {
		return nil, fmt.Errorf("build companion artifact store: %w", err)
	}
	trustedCompanionKeys, err := cfg.Plugins.Companion.TrustedKeys()
	if err != nil {
		return nil, fmt.Errorf("load companion trust keys: %w", err)
	}
	companionArtifacts, err := appcompanion.NewArtifactService(
		repos.companionRepository,
		companionartifactinfra.NewFetcher(),
		companionStore,
		appcompanion.ArtifactOptions{
			MaxPackageBytes: cfg.Plugins.Companion.MaxPackageBytes, AllowLive2D: cfg.Plugins.Companion.AllowLive2D,
			RequireSignature: cfg.Plugins.Companion.RequireSignature, TrustedPublicKeys: trustedCompanionKeys,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("build companion artifact service: %w", err)
	}
	previewKey := []byte(cfg.Plugins.Repository.PreviewSigningKey)
	if len(previewKey) == 0 {
		previewKey = make([]byte, 32)
		if _, err := rand.Read(previewKey); err != nil {
			return nil, fmt.Errorf("generate repository preview signing key: %w", err)
		}
	}
	repositorySource, err := plugininfra.NewMultiSource(plugininfra.Options{
		GitHubToken:  cfg.Plugins.Repository.GitHubToken,
		GiteaToken:   cfg.Plugins.Repository.GiteaToken,
		GitLabToken:  cfg.Plugins.Repository.GitLabToken,
		AllowedHosts: cfg.Plugins.Repository.AllowedHosts,
	})
	if err != nil {
		return nil, fmt.Errorf("configure plugin repository sources: %w", err)
	}
	plugins := appplugin.NewWithOptions(
		repos.pluginRepository,
		permissions,
		audit,
		appplugin.WithMarketplaceProvider(marketplaceProvider),
		appplugin.WithExtensionRegistry(pluginExtensions),
		appplugin.WithCompanionArtifacts(companionArtifacts),
		appplugin.WithRepositoryDistribution(repositorySource, previewKey),
	)
	if err := plugins.Reconcile(infra.lifecycleCtx); err != nil {
		return nil, err
	}
	identityProvider := appidentityprovider.NewWithEncryptionKeysAndSAML(
		repos.identityProviderRepository, repos.identityRepository, permissions, audit,
		cfg.Security.CredentialEncryptionKeys, samlinfra.NewProviderRuntime(),
	)
	outpostKeyID, outpostSigningKey, err := cfg.Security.OutpostSigningKey()
	if err != nil {
		return nil, fmt.Errorf("configure Outpost signing key: %w", err)
	}
	if len(outpostSigningKey) > 0 {
		identityProvider.SetOutpostSigningKey(outpostKeyID, outpostSigningKey)
	}
	identityProvider.SetOutpostRuntimeControl(outpostLifecycle)
	providerPortal := appproviderportal.New(repos.providerPortalRepository, permissions, audit)
	providerPortal.SetOutpostRuntimeCapability(len(outpostSigningKey) > 0, "Outpost runtime signing key is not configured")
	providerPortal.SetProfileReader(identity)
	catalogService := appcatalog.New(repos.catalogRepository, access, repos.applicationRepository, permissions, audit, operations)
	catalogService.SetDeploymentTemplates(repos.catalogRepository, manifestruntimeinfra.NewRenderer())
	applications.SetDeploymentTemplateReaders(catalogService, repos.manifestRepository)
	buildpacksRuntime, err := executionbackendinfra.NewBuildpacksRunner(cfg.Runtime.BuildpacksRunnerEndpoint, cfg.Runtime.ExecutionRunnerToken)
	if err != nil {
		return nil, err
	}
	buildService := appbuild.New(repos.buildRepository, repos.applicationRepository, repos.catalogRepository, executionService, access, repos.eventRepository, audit, operations)
	buildService.SetBuildpacksRuntime(buildpacksRuntime, secretService)
	return &deliveryCoreServices{
		outpostLifecycle: outpostLifecycle, outpostExecutor: outpostExecutor,
		applications: applications, execution: executionService,
		builds:      buildService,
		catalog:     catalogService,
		scopeGrants: appscopegrant.New(repos.scopeGrantRepository, permissions, audit, operations),
		registries:  appregistryconn.New(repos.registryRepository, permissions, appregistryconn.WithCredentialEncryptionKeys(cfg.Security.CredentialEncryptionKeys)),
		releases:    releases, plugins: plugins,
		pluginExtensions: pluginExtensions,
		identityProvider: identityProvider, providerPortal: providerPortal,
	}, nil
}

func newMarketplaceProvider(cfg cfgpkg.PluginMarketplaceConfig, managed []appplugin.MarketplaceSource) (appplugin.MarketplaceProvider, error) {
	providers := make([]appplugin.MarketplaceProvider, 0, 1+len(cfg.Sources)+len(managed))
	addRemote := func(id, rawURL string, official bool) error {
		if strings.TrimSpace(rawURL) == "" {
			return nil
		}
		provider, err := appplugin.NewRemoteMarketplaceProvider(appplugin.MarketplaceSource{
			ID:       firstNonEmpty(id, cfg.SourceID, cfgpkg.DefaultMarketplaceSourceID),
			URL:      rawURL,
			Official: official,
		}, nil)
		if err != nil {
			return err
		}
		providers = append(providers, provider)
		return nil
	}
	if err := addRemote(
		cfg.SourceID,
		firstNonEmpty(cfg.URL, cfgpkg.DefaultMarketplaceURL),
		firstNonEmpty(cfg.SourceID, cfgpkg.DefaultMarketplaceSourceID) == cfgpkg.DefaultMarketplaceSourceID,
	); err != nil {
		return nil, err
	}
	for _, source := range cfg.Sources {
		if err := addRemote(source.ID, source.URL, false); err != nil {
			return nil, err
		}
	}
	for _, source := range managed {
		provider, err := appplugin.NewManagedMarketplaceProvider(source)
		if err != nil {
			return nil, err
		}
		providers = append(providers, provider)
	}
	return appplugin.NewCompositeMarketplaceProvider(providers...), nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func defaultBackchannelFallbackIssuer(httpCfg cfgpkg.HTTPConfig) string {
	if value := strings.TrimSpace(httpCfg.AccessURL); value != "" {
		return value
	}
	if addr := strings.TrimSpace(httpCfg.Addr); strings.HasPrefix(addr, ":") {
		return "http://127.0.0.1" + addr
	}
	return ""
}

func newVirtualizationService(cfg cfgpkg.Config, infra *infrastructure, repos *repositories, core *coreServices) *appvirtualization.Service {
	virtualizationService := appvirtualization.MustNew(
		appvirtualization.Dependencies{
			Connections:      repos.virtualizationRepository,
			ConnectionWriter: repos.virtualizationRepository,
			DockerLinks:      repos.virtualizationRepository,
			VMs:              repos.virtualizationRepository,
			Images:           repos.virtualizationRepository,
			Flavors:          repos.virtualizationRepository,
			Tasks:            repos.virtualizationRepository,
			TaskQueue:        repos.virtualizationRepository,
			TaskLogs:         repos.virtualizationRepository,
		},
		map[string]appvirtualization.Adapter{
			appvirtualization.ProviderKubeVirt: virtualizationinfra.NewKubeVirtAdapter(infra.clusterManager),
			appvirtualization.ProviderPVE:      virtualizationinfra.NewPVEAdapter(nil),
		},
		core.permissionResolver,
		core.operationService,
		appvirtualization.Options{
			SSH:                    newVMSSHOptions(cfg, infra, repos, core),
			GuestCredentials:       core.secretService,
			CapacityPolicies:       repos.virtualizationRepository,
			WorkerPools:            repos.virtualizationRepository,
			AuthorizeWorkerCluster: core.resourceService.Inventory().AuthorizeWorkerSupply,
			WorkerRuntime: &appvirtualization.WorkerRuntime{
				ValidatePoolSpec: k8sinfra.ValidateWorkerPoolKubernetesSpec,
				InspectCluster:   infra.clusterManager.InspectWorkerCluster,
				PrepareBootstrap: infra.clusterManager.PrepareWorkerBootstrap,
				ClaimNode:        infra.clusterManager.ClaimWorkerNode,
				Observe:          infra.clusterManager.ObserveWorker,
				RevokeBootstrap:  infra.clusterManager.RevokeWorkerBootstrap,
			},
			ExecutionPrincipals:      core.identityService,
			CredentialEncryptionKey:  cfg.Security.CredentialEncryptionKey,
			CredentialEncryptionKeys: cfg.Security.CredentialEncryptionKeys,
			StartupSyncEnabled:       cfg.Runtime.VirtualizationStartupSync,
			WorkerInterval:           cfg.Runtime.VirtualizationWorkerInterval,
			SyncConcurrency:          cfg.Runtime.VirtualizationSyncConcurrency,
			Audit:                    core.auditService,
		},
	)
	virtualizationService.SetInstrumentation(infra.runtimeMetrics)
	return virtualizationService
}

func personalEnvironmentClient(ctx context.Context, principal domainidentity.Principal, nodeID string, infra *infrastructure, core *coreServices) (*agentinfra.Client, error) {
	connection, err := core.clusterService.PersonalExecutionConnection(ctx, principal, nodeID)
	if err != nil {
		return nil, err
	}
	return infra.agentRegistry.ClientFor(connection)
}

func newDeliveryServices(lifecycleCtx context.Context, cfg cfgpkg.Config, infra *infrastructure, repos *repositories, core *coreServices) *deliveryServices {
	cfg = runtimeEffectiveConfig(cfg, core.runtimeConfigService.Current())
	runtimeResources := core.resourceService.Runtime()
	workflowService := appworkflow.New(repos.workflowRepository, repos.applicationRepository, core.accessService, core.permissionResolver, repos.catalogRepository, core.buildService, core.releaseService, runtimeResources)
	workflowService.SetArtifactStore(repos.deliveryRepository)
	workflowService.SetRuntimeOptions(cfg.Runtime.WorkflowWorkers, cfg.Runtime.WorkflowQueueSize, cfg.Runtime.WorkflowNodeParallelism)
	workflowService.SetInstrumentation(infra.logger.Named("workflow"), infra.runtimeMetrics)
	workflowService.SetAlertMutator(core.monitoringService)
	core.executionService.SetWorkflowExecutionTaskSink(workflowService)
	virtualizationService := newVirtualizationService(cfg, infra, repos, core)
	personalVM, err := newPersonalEnvironmentVM(core.identityService, repos.copilotRepository, virtualizationService)
	if err != nil {
		panic(fmt.Errorf("build personal environment VM runtime: %w", err))
	}

	aiProductionService, err := appaiproduction.New(repos.aiProductionRepository, core.clusterService.ValidateExecutionAgent)
	if err != nil {
		panic(fmt.Errorf("build AI production service: %w", err))
	}

	aiProductionService.SetPersonalVMValidator(personalVM.ValidateAssignment)

	copilotService := appcopilot.MustNew(appcopilot.Dependencies{
		Conversations: repos.copilotRepository, Feed: repos.copilotRepository,
		PersonalEnvironment: &appcopilot.PersonalEnvironmentDependencies{
			Store:     repos.copilotRepository,
			Policy:    aiProductionService.ResolvePersonalEnvironmentPolicy,
			Templates: aiProductionService.ListPersonalEnvironmentPolicies,
			ObserveVM: personalVM.Observe,
			InvokeVM:  personalVM.Invoke,
			RecoverVM: personalVM.Recover,
			Transaction: func(ctx context.Context, apply func(context.Context) error) error {
				return dbtx.Within(ctx, infra.databaseStore.DB(), apply)
			},
			Authorize: core.clusterService.ValidatePersonalExecutionAccess,
			OpenMCPStdio: func(ctx context.Context, principal domainidentity.Principal, nodeID string, request contractenv.PersonalMCPStdioRequest) (appcopilot.DSHPersonalStdioPeer, error) {
				client, err := personalEnvironmentClient(ctx, principal, nodeID, infra, core)
				if err != nil {
					return nil, err
				}
				return client.OpenPersonalMCPStdio(ctx, request)
			},
			Preflight: func(ctx context.Context, principal domainidentity.Principal, nodeID string, quota contractenv.Quota) error {
				client, err := personalEnvironmentClient(ctx, principal, nodeID, infra, core)
				if err != nil {
					return err
				}
				_, err = client.PersonalEnvironmentPreflight(ctx, contractenv.PreflightRequest{SchemaVersion: contractenv.PreflightRequestVersion, ID: uuid.NewString(), Quota: quota})
				return err
			},
			Invoke: func(ctx context.Context, principal domainidentity.Principal, nodeID string, request contractenv.Request) (contractenv.Result, error) {
				client, err := personalEnvironmentClient(ctx, principal, nodeID, infra, core)
				if err != nil {
					return contractenv.Result{}, fmt.Errorf("%w: %w", domaincopilot.ErrPersonalEnvironmentNotDispatched, err)
				}
				return client.PersonalEnvironment(ctx, request)
			},
			Export: func(ctx context.Context, principal domainidentity.Principal, nodeID string, request contractenv.Request, target io.Writer) (contractenv.ExportResult, error) {
				client, err := personalEnvironmentClient(ctx, principal, nodeID, infra, core)
				if err != nil {
					return contractenv.ExportResult{}, fmt.Errorf("%w: %w", domaincopilot.ErrPersonalEnvironmentNotDispatched, err)
				}
				return client.ExportPersonalEnvironmentData(ctx, request, target)
			},
		},
		Sessions: repos.copilotRepository, Messages: repos.copilotRepository,
		DataSources: repos.copilotRepository, AnalysisProfiles: repos.copilotRepository,
		AutomationPolicies: repos.copilotRepository, RootCauseRuns: repos.copilotRepository,
		AgentRuns: repos.copilotRepository, InspectionTasks: repos.copilotRepository,
		InspectionRuns: repos.copilotRepository,
		Clusters:       core.clusterService, Alerts: core.monitoringService,
		Events: core.eventService, Audits: core.auditService,
		Applications: repos.applicationRepository, Builds: repos.buildRepository,
		Releases: repos.releaseRepository, Settings: core.settingsService,
		Permissions:         core.permissionResolver,
		AgentPrincipals:     core.identityService,
		NativeAuthorization: core.accessService,
		NativeTasks:         workflowService,
		NativeRuns:          repos.copilotRepository,
		NativeTaskParents:   repos.copilotRepository,
	},
		appcopilot.WithTelemetryBackends(mcplogsinfra.DefaultRegistry(), mcpmetricsinfra.DefaultRegistry(), nil),
		appcopilot.WithRuntimeProfiles(repos.copilotRepository),
		appcopilot.WithRuntimeAssets(repos.copilotRepository),
	)
	copilotService.SetMCPRegistry(infra.mcpRegistry)
	copilotService.SetInspectionParallelism(cfg.Runtime.CopilotInspectionParallelism)
	copilotService.SetInstrumentation(infra.logger.Named("copilot"), infra.runtimeMetrics)
	copilotService.SetSecretLeaseService(core.secretService)
	if core.appHostingService != nil {
		core.appHostingService.SetWorkspaceBundleSource(copilotService)
	}
	agentProviderService, err := appagentharness.NewProviderControlPlane(
		appagentharness.NewProviderReconciler(core.pluginExtensions),
		core.permissionResolver,
		appagentharness.WithProviderCatalogObserver(copilotProviderCatalogObserver{service: copilotService}),
		appagentharness.WithProviderStateStore(repos.agentHarnessRepository),
	)
	if err != nil {
		panic(fmt.Errorf("build agent provider control plane: %w", err))
	}
	connectorValidator := knowledgeconnectors.NewValidator()
	knowledgeService, err := appknowledge.New(
		repos.knowledgeRepository,
		core.permissionResolver,
		nil,
		nil,
		appknowledge.WithSourceLoader(knowledgeconnectors.ProductionLoader(knowledgeconnectors.UnavailableFetcher{}, connectorValidator)),
		appknowledge.WithProductionRepository(repos.knowledgeRepository),
		appknowledge.WithExecutionPrincipalReader(core.identityService),
		appknowledge.WithConnectorValidator(connectorValidator),
		appknowledge.WithOperationRecorder(core.operationService),
	)
	if err != nil {
		panic(fmt.Errorf("build knowledge service: %w", err))
	}
	contextBuilder := appcopilot.NewContextBuilder(knowledgeService, core.permissionResolver)
	copilotService.SetContextBuilder(contextBuilder)
	core.monitoringService.SetWorkflowExecutor(workflowService)
	core.monitoringService.SetAutomation(copilotService)
	if core.runtimeConfigService.ModuleEnabled("monitoring") {
		core.monitoringService.Start(lifecycleCtx)
	}

	dockerService := appdocker.New(
		repos.dockerRepository,
		core.permissionResolver,
		core.operationService,
		appdocker.WithAtomicHostCreation(func(ctx context.Context, key string, apply func(context.Context) error) error {
			return dbtx.Within(ctx, infra.databaseStore.DB(), func(txCtx context.Context) error {
				if err := dbtx.DB(txCtx, infra.databaseStore.DB()).Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?,0))`, "docker-host-create/"+key).Error; err != nil {
					return err
				}
				return apply(txCtx)
			})
		}),
		appdocker.WithHostProvisioner(dockerHostProvisioner{virtualization: virtualizationService}),
		appdocker.WithRuntimeBearerToken(cfg.Runtime.ExecutionRunnerToken),
		appdocker.WithRuntimeIdentityV1(cfg.Security.DockerRuntimeIdentityV1),
		appdocker.WithCredentialEncryptionKeys(cfg.Security.CredentialEncryptionKeys),
		appdocker.WithAccessURLResolver(core.runtimeConfigService),
		appdocker.WithAudit(core.auditService),
		appdocker.WithContentDLP(core.contentDLPService),
		appdocker.WithLogStreamTickets(core.identityService),
		appdocker.WithComposeSourceFetcher(func(ctx context.Context, rawURL string) (io.ReadCloser, error) {
			remote, err := infra.softwareFetcher.Fetch(ctx, rawURL)
			return remote.Content, err
		}),
	)
	dockerTerminals, err := appdocker.NewNativeTerminals(dockerService, repos.dockerTerminalRepository, core.identityService, lifecycleCtx)
	if err != nil {
		panic(fmt.Errorf("build Docker native terminals: %w", err))
	}
	computeService := appcompute.New(repos.virtualizationRepository, repos.dockerRepository, core.permissionResolver, appcompute.Options{
		VirtualizationEnabled: cfg.Modules.Virtualization.Enabled,
		RuntimeEnabled:        cfg.Modules.Docker.Enabled,
		ModuleState:           core.runtimeConfigService,
		VirtualizationControl: computeVirtualizationController{service: virtualizationService},
		RuntimeControl:        dockerService,
	})
	copilotService.SetAgentRuntimeReaders(core.executionService, runtimeResources, dockerService, virtualizationService, core.monitoringService)

	deliveryService := appdelivery.New(core.applicationService, core.catalogService, core.buildService, workflowService, core.releaseService, repos.deliveryRepository, core.executionService, runtimeResources, core.permissionResolver)
	deliveryService.SetRecorders(core.auditService, core.operationService)
	deliveryService.SetServiceReferenceManifestConfigurationReader(repos.manifestRepository)
	deliveryService.SetExecutionPrincipalReader(core.identityService)
	deliveryService.SetDockerDelivery(dockerService)
	deliveryService.SetDockerComposeRuntimeReader(dockerService)
	if virtualizationService != nil {
		deliveryService.SetVMHostExecutionGateway(deliveryVMGatewayAdapter{service: virtualizationService})
	}
	deliveryService.SetVMRunnerIdentityReader(repos.deliveryRepository)
	deliveryService.SetLogRuntime(core.resourceService.Logs(), core.identityService)
	governanceService, governanceErr := appdeliverygovernance.New(repos.deliveryRepository, core.auditService)
	if governanceErr != nil {
		panic(fmt.Errorf("build delivery governance service: %w", governanceErr))
	}
	governanceService.SetTestRunReader(repos.deliveryTestRepository)
	governanceService.SetSigningKeyReader(repos.deliveryRepository)
	deliveryService.SetGovernance(governanceService)
	deliveryService.SetTestPlanKeyResolver(governanceService)
	deliveryService.SetTestRunTraceReader(repos.deliveryTestRepository)
	deliveryService.SetAPIBasePath(cfg.HTTP.BasePath)
	core.executionService.SetRunnerIdentityReader(repos.deliveryRepository)
	wireDeliveryObjectStorage(deliveryService, core)
	wireDeliveryChannelPublishers(deliveryService, core)
	wireDeliveryNotifications(deliveryService, workflowService, core)
	deliveryTestService := newDeliveryTestService(infra, repos, core, deliveryService)
	deliveryTestService.SetGovernanceEvaluator(governanceService)
	core.executionService.SetTestRunCallbackHandler(deliveryTestService.SettleExecutionTaskCallback)
	core.executionService.SetVMDeployCallbackHandler(deliveryService.SettleVMExecutionTaskCallback)
	deliveryService.SetTestStageExecutor(deliveryTestService)
	core.catalogService.SetTemplateUsageRuntimeReaders(appcatalog.TemplateUsageRuntimeReaders{
		Builds:    core.buildService,
		Workflows: workflowService,
		Releases:  core.releaseService,
		Delivery:  repos.deliveryRepository,
	})

	memoryService, err := appmemory.NewService(repos.memoryRepository)
	if err != nil {
		panic(fmt.Errorf("build memory service: %w", err))
	}
	if core.runtimeConfigService.FeatureEnabled("ai", "memory.long_term") {
		copilotService.SetChatMemoryReader(memoryService)
	}
	knowledgeGraphService, err := appknowledgegraph.NewService(repos.knowledgeGraphRepository)
	if err != nil {
		panic(fmt.Errorf("build knowledge graph service: %w", err))
	}
	multiAgentService, err := appmultiagent.NewService(repos.multiAgentRepository)
	if err != nil {
		panic(fmt.Errorf("build multi-agent service: %w", err))
	}
	result := &deliveryServices{
		workflowService:       workflowService,
		computeService:        computeService,
		virtualizationService: virtualizationService,
		dockerService:         dockerService,
		dockerTerminals:       dockerTerminals,
		copilotService:        copilotService,
		knowledgeService:      knowledgeService,
		contextBuilder:        contextBuilder,
		evaluationService:     appaieval.MustNewService(repos.evaluationRepository),
		memoryService:         memoryService,
		knowledgeGraphService: knowledgeGraphService,
		multiAgentService:     multiAgentService,
		aiProductionService:   aiProductionService,
		agentProviderService:  agentProviderService,
		deliveryService:       deliveryService,
		deliveryTestService:   deliveryTestService,
	}
	core.runtimeConfigService.RegisterApplier(newModuleLifecycleApplier(lifecycleCtx, map[string]restartableModule{
		appruntimeconfig.KeyModuleMonitoring:     core.monitoringService,
		appruntimeconfig.KeyModuleAI:             copilotService,
		appruntimeconfig.KeyModuleVirtualization: virtualizationService,
	}))
	syncCopilotMemoryReader := func(_ context.Context, next appruntimeconfig.Snapshot) error {
		if next.FeatureEnabled("ai", "memory.long_term") {
			copilotService.SetChatMemoryReader(memoryService)
		} else {
			copilotService.SetChatMemoryReader(nil)
		}
		return nil
	}
	core.runtimeConfigService.RegisterApplier(runtimeValueApplier{handlers: map[string]func(context.Context, appruntimeconfig.Snapshot) error{
		appruntimeconfig.KeyModuleAI:                      syncCopilotMemoryReader,
		appruntimeconfig.AIFeatureKey("memory.long_term"): syncCopilotMemoryReader,
		appruntimeconfig.KeyWorkflowNodeParallelism: func(_ context.Context, next appruntimeconfig.Snapshot) error {
			workflowService.SetRuntimeOptions(0, 0, next.Int(appruntimeconfig.KeyWorkflowNodeParallelism, 4))
			return nil
		},
		appruntimeconfig.KeyCopilotInspectionParallelism: func(_ context.Context, next appruntimeconfig.Snapshot) error {
			copilotService.SetInspectionParallelism(next.Int(appruntimeconfig.KeyCopilotInspectionParallelism, 2))
			return nil
		},
		appruntimeconfig.KeyVirtualizationWorkerInterval:  virtualizationRuntimeHandler(lifecycleCtx, virtualizationService),
		appruntimeconfig.KeyVirtualizationSyncConcurrency: virtualizationRuntimeHandler(lifecycleCtx, virtualizationService),
	}})
	return result
}

func newGatewayServices(ctx context.Context, cfg cfgpkg.Config, repos *repositories, core *coreServices, delivery *deliveryServices) (*gatewayServices, error) {
	cfg = runtimeEffectiveConfig(cfg, core.runtimeConfigService.Current())
	relayCfg, relayTransport := buildAIGatewayRelayState(cfg)
	aiGatewayService := appaigateway.NewWithDeps(appaigateway.ServiceDeps{
		ProtectedDurableStorage: durableStorageKeys(cfg).Active().ID() != "",
		Permissions:             core.permissionResolver,
		Identity:                core.identityService,
		Audit:                   core.auditService,
		PersonalTokens:          repos.aiGatewayRepository,
		TokenRotations:          repos.aiGatewayRepository,
		ServiceAccounts:         repos.aiGatewayRepository,
		Clients:                 repos.aiGatewayRepository,
		ToolGrants:              repos.aiGatewayRepository,
		AccessPolicies:          repos.aiGatewayRepository,
		SkillBindings:           repos.aiGatewayRepository,
		AuditLogs:               repos.aiGatewayRepository,
		RateLimits:              repos.aiGatewayRepository,
		Approvals:               repos.aiGatewayRepository,
		LLMRelay:                repos.aiGatewayRepository,
		Secrets:                 core.secretService,
		RelayTransport:          relayTransport,
		RelayConfig:             relayCfg,
	})
	if err := aiGatewayService.ValidateRelayTransport(); err != nil {
		return nil, fmt.Errorf("build AI Gateway relay transport: %w", err)
	}
	var rateLimitBackend interface{ Close() error }
	if strings.EqualFold(strings.TrimSpace(cfg.AIGateway.RateLimit.Backend), "redis") {
		redisRateLimitBackend, err := ratelimitinfra.NewRedisBackend(cfg.AIGateway.RateLimit)
		if err != nil {
			return nil, fmt.Errorf("build AI Gateway Redis rate limit backend: %w", err)
		}
		rateLimitBackend = redisRateLimitBackend
		aiGatewayService.SetRateLimitBackend(redisRateLimitBackend)
	}
	aiGatewayService.SetCapabilityApprovalGuard(repos.workflowRepository)
	if err := aiGatewayService.SetNativeTaskGuard(delivery.copilotService); err != nil {
		return nil, fmt.Errorf("bind Native Gateway parent guard: %w", err)
	}
	if err := delivery.workflowService.SetNativeTaskGuard(delivery.copilotService); err != nil {
		return nil, fmt.Errorf("bind Native Workflow parent guard: %w", err)
	}
	delivery.virtualizationService.SetGatewayExecutionAuthorizer(aiGatewayService.CheckExecutionAuthorization)
	delivery.dockerService.SetGatewayExecutionAuthorizer(core.identityService.CurrentExecutionPrincipal, aiGatewayService.CheckExecutionAuthorization)
	delivery.workflowService.SetGatewayExecutionAuthorizer(cfg.Security.CredentialEncryptionKeys, aiGatewayService.CheckExecutionAuthorization)
	delivery.workflowService.SetCapabilityRuntime(aiGatewayService, core.identityService)
	core.identityService.SetGovernedAIBindingValidator(aiGatewayService.ValidateGovernedAIBinding)
	aiGatewayService.SetDeliveryServices(core.applicationService, delivery.deliveryService)
	aiGatewayService.SetOperationsServices(delivery.virtualizationService, delivery.dockerService)
	aiGatewayService.SetComputeService(delivery.computeService)
	aiGatewayService.SetNetworkAccessPreviewService(core.networkAccessService)
	aiGatewayService.SetNetworkEnrollmentService(core.networkEnrollmentService)
	aiGatewayService.SetNetworkAccessGrantService(core.networkAccessGrantService)
	if core.networkIngestQuery != nil {
		aiGatewayService.SetNetworkTelemetryService(core.networkIngestQuery)
	}
	aiGatewayService.SetCatalogService(core.catalogService)
	aiGatewayService.SetResourceService(core.resourceService.Runtime())
	aiGatewayService.SetAnalysisArtifactRecorder(delivery.copilotService)
	if err := bindGatewayCapabilities(aiGatewayService, core, delivery, repos); err != nil {
		return nil, err
	}
	aiGatewayService.SetOperationRecorder(core.operationService)
	aiGatewayService.SetOnCallResolver(core.monitoringService)
	candidateExecutor, err := appaieval.NewGatewayCandidateExecutor(aiGatewayService)
	if err != nil {
		return nil, fmt.Errorf("build evaluation candidate executor: %w", err)
	}
	delivery.advancedEvaluationService, err = appaieval.NewAdvancedService(delivery.evaluationService, repos.evaluationRepository, candidateExecutor)
	if err != nil {
		return nil, fmt.Errorf("build advanced evaluation service: %w", err)
	}
	delivery.advancedEvaluationService.SetGateDecisionSink(delivery.aiProductionService)
	if err := registerAIGatewayConnectorRuntimes(ctx, aiGatewayService, cfg.AIGateway); err != nil {
		if rateLimitBackend != nil {
			_ = rateLimitBackend.Close()
		}
		return nil, err
	}
	connectorFetcher, err := knowledgeconnectors.NewGatewayFetcher(aiGatewayService)
	if err != nil {
		return nil, fmt.Errorf("build knowledge connector Gateway fetcher: %w", err)
	}
	delivery.knowledgeService.SetSourceLoader(knowledgeconnectors.ProductionLoader(connectorFetcher, knowledgeconnectors.NewValidator()))
	knowledgeModels, err := knowledgemodelgateway.New(aiGatewayService, knowledgemodelgateway.Config{
		EmbeddingModel: "text-embedding-3-small",
		RerankModel:    "rerank-v3.5",
	})
	if err != nil {
		return nil, fmt.Errorf("build knowledge model Gateway adapter: %w", err)
	}
	delivery.knowledgeService.SetRetrievalAdapters(knowledgeModels, knowledgeModels)
	go delivery.knowledgeService.RunIngestionWorker(ctx)
	delivery.copilotService.SetInspectionCapabilityRuntime(aiGatewayService, delivery.workflowService)
	if err := delivery.copilotService.ConfigureRuntime(appcopilot.RuntimeDependencies{
		Model: aiGatewayService, Stream: aiGatewayService, Tools: aiGatewayService,
		ApprovalRequests: aiGatewayService, Approvals: aiGatewayService,
		ModelCatalog: aiGatewayService, CapabilityCatalog: aiGatewayService,
		GatewayAuthorization: aiGatewayService, PlanValidator: aiGatewayService, Image: aiGatewayService,
	}); err != nil {
		return nil, fmt.Errorf("bind Copilot runtime: %w", err)
	}
	if err := delivery.copilotService.ValidateRuntimeDependencies(); err != nil {
		return nil, fmt.Errorf("validate Copilot runtime: %w", err)
	}
	aiGatewayService.StartRelayHealthChecks(ctx)
	core.runtimeConfigService.RegisterApplier(aiGatewayRelayApplier{base: cfg, gateway: aiGatewayService})
	return &gatewayServices{
		aiGatewayService: aiGatewayService,
		rateLimitBackend: rateLimitBackend,
	}, nil
}

func newEventService(repo appevent.Repository, audit appevent.AuditRecorder, connectorToken string) *appevent.Service {
	service := appevent.New(repo)
	service.SetAuditRecorder(audit)
	service.SetConnectorEventSinkToken(connectorToken)
	return service
}

func newHandlers(cfg cfgpkg.Config, infra *infrastructure, repos *repositories, core *coreServices, delivery *deliveryServices, gateway *gatewayServices) (*handlerSet, error) {
	platformResources := newPlatformResourceServices(core.resourceService)
	platform, err := apiHandlers.NewPlatformHandlerWithResources(apiHandlers.PlatformDependencies{
		Clusters: core.clusterService, Resources: platformResources, Audit: core.auditService,
		Events: core.eventService, Operations: core.operationService,
	})
	if err != nil {
		return nil, fmt.Errorf("build platform handler: %w", err)
	}
	deps, collabService, err := newRouteDependencies(cfg, infra, repos, core, delivery, gateway, platform)
	if err != nil {
		return nil, err
	}
	return &handlerSet{deps: deps, collaborationService: collabService}, nil
}

func newPlatformResourceServices(service *appresource.Service) apiHandlers.ResourceServices {
	workloads := service.Workloads()
	configuration := service.Configuration()
	network := service.Network()
	storage := service.Storage()
	rbac := service.RBAC()
	helm := service.Helm()
	inventory := service.Inventory()
	return apiHandlers.ResourceServices{
		PodTerminals: service.PodTerminals(),
		PodReader:    workloads, PodEditor: workloads, PodDiagnostics: workloads, PodStreams: workloads, Logs: service.Logs(),
		DeploymentReader: workloads, DeploymentEditor: workloads,
		StatefulSetReader: workloads, StatefulSetEditor: workloads,
		DaemonSetReader: workloads, DaemonSetEditor: workloads,
		Jobs: workloads, CronJobs: workloads, WorkloadInventory: workloads, WorkloadFinOps: workloads,
		Creator: configuration, ConfigMaps: configuration, Secrets: configuration,
		ResourceCreation:       service.ResourceCreation(),
		WorkloadSnapshots:      workloads,
		ConfigurationInventory: configuration,
		NetworkOverview:        network, NetworkInventory: network, GatewayRouting: network, GatewayPolicy: network,
		PersistentVolumeClaims: storage, PersistentVolumes: storage, StorageClasses: storage,
		NamespacedRBAC: rbac, ClusterRBAC: rbac,
		CRDReader: service.CustomResources(), CRDEditor: service.CustomResources(),
		Helm: helm, HelmReleaseReader: helm, HelmReleaseEditor: helm,
		Namespaces: inventory, NodeReader: inventory, NodeEditor: inventory,
		Generic: service.GenericResources(), Events: service.Events(), ResourceEvents: service.GenericResources(), ResourceGraph: service.GenericResources(), SecurityPosture: service.GenericResources(),
		PortForwards: service.PortForwards(), Search: service.Search(),
	}

}

func newRouteDependencies(cfg cfgpkg.Config, infra *infrastructure, repos *repositories, core *coreServices, delivery *deliveryServices, gateway *gatewayServices, platform *apiHandlers.PlatformHandler) (apiRoutes.Dependencies, *appcollab.Service, error) {
	directorySyncHandler := directorysynchandler.New(repos.directorySyncRepository, core.directorySyncService, core.directorySyncConnectors, core.directoryConnections)
	directorySyncHandler.SetRecorders(core.auditService, core.operationService)
	directorySyncHandler.SetPermissionResolver(core.permissionResolver)
	deliveryRoutes, err := newDeliveryRouteServices(cfg, infra, repos, core, delivery)
	if err != nil {
		return apiRoutes.Dependencies{}, nil, err
	}
	if gateway != nil && gateway.aiGatewayService != nil {
		deliveryOpsProvider, err := appaigateway.NewDeliveryOpsCapabilityProvider(deliveryOpsGatewayAdapter{
			delivery:        delivery.deliveryService,
			templateUpdates: deliveryRoutes.templateUpdates,
		})
		if err != nil {
			return apiRoutes.Dependencies{}, nil, fmt.Errorf("build delivery ops capabilities: %w", err)
		}
		if err := gateway.aiGatewayService.AddCapabilityProviders(deliveryOpsProvider); err != nil {
			return apiRoutes.Dependencies{}, nil, fmt.Errorf("register delivery ops capabilities: %w", err)
		}
	}
	if err := deliveryRoutes.startWorkers(cfg.Modules.Delivery.Enabled, infra.lifecycleCtx); err != nil {
		return apiRoutes.Dependencies{}, nil, err
	}
	dependencies := apiRoutes.Dependencies{
		TemplateUpdates:     apiHandlers.NewTemplateUpdateHandler(deliveryRoutes.templateUpdates),
		DeliveryDocuments:   apiHandlers.NewDeliveryDocumentHandler(deliveryRoutes.deliveryDocuments),
		TemplateSources:     apiHandlers.NewTemplateSourceHandler(deliveryRoutes.templateSources),
		DeliveryTriggers:    apiHandlers.NewDeliveryTriggerHandler(deliveryRoutes.deliveryTriggers),
		Manifests:           apiHandlers.NewManifestHandler(deliveryRoutes.manifestService),
		ManifestSources:     apiHandlers.NewManifestSourceHandler(deliveryRoutes.manifestDeclarativeService),
		ManifestBindings:    apiHandlers.NewManifestBindingHandler(deliveryRoutes.manifestDeclarativeService),
		ManifestDeployments: apiHandlers.NewManifestDeploymentHandler(deliveryRoutes.manifestDeclarativeService),
		ManifestIntents:     apiHandlers.NewManifestIntentHandler(deliveryRoutes.manifestDeclarativeService),
		DirectorySync:       directorySyncHandler,
	}
	wireAIRouteHandlers(&dependencies, cfg, core, delivery, gateway)
	if cfg.AIGateway.FeishuMesh.Enabled && (!cfg.Modules.AI.Enabled || !cfg.Modules.AIGateway.Enabled) {
		return apiRoutes.Dependencies{}, nil, errors.New("the Heya Feishu channel requires AI and AI Gateway modules")
	}
	var heya *portalHeyaSource
	if cfg.Modules.AI.Enabled {
		heya, err = wireAssistantMeshRoutes(cfg, &dependencies, infra, repos, core, delivery, gateway)
		if err != nil {
			return apiRoutes.Dependencies{}, nil, err
		}
	}
	collabService, err := wireCollaboration(&dependencies, infra.databaseStore.DB(), repos, core)
	if err != nil {
		return apiRoutes.Dependencies{}, nil, err
	}
	assetService, err := wireAsset(&dependencies, cfg, infra.databaseStore.DB(), repos, core, collabService)
	if err != nil {
		return apiRoutes.Dependencies{}, nil, err
	}
	wirePortalInbox(&dependencies, cfg.Modules, repos, core, delivery, gateway, heya, assetService)
	wirePortalOnboarding(&dependencies, infra.databaseStore.DB(), cfg.Modules, core, heya)
	wireSpaceMap(&dependencies, infra.databaseStore.DB(), core, delivery, gateway, heya)
	wirePlatformRouteHandlers(&dependencies, cfg, infra, core, delivery, platform)
	return dependencies, collabService, nil
}

// deliveryRouteServices holds the bound delivery owners before any of their
// workers start.
type deliveryRouteServices struct {
	manifestService            *appmanifest.Service
	manifestDeclarativeService *appmanifest.DeclarativeService
	deliveryDocuments          *appcatalog.DocumentService
	templateSources            *appcatalog.TemplateSourceService
	deliveryTriggers           *appdeliverytrigger.Service
	templateUpdates            *apptemplateupdate.Service
	workers                    deliveryWorkers
}

func newDeliveryRouteServices(cfg cfgpkg.Config, infra *infrastructure, repos *repositories, core *coreServices, delivery *deliveryServices) (deliveryRouteServices, error) {
	manifestService := appmanifest.New(
		repos.manifestRepository,
		core.applicationService,
		core.catalogService,
		repos.clusterRepository,
		core.accessService,
		core.permissionResolver,
		core.auditService,
		core.operationService,
	)
	delivery.deliveryService.SetManifestPackages(manifestService)
	manifestGit := manifestruntimeinfra.NewGit(repos.applicationRepository, core.systemIntegrationService)
	deliveryGit := manifestruntimeinfra.NewDeliveryGit(core.systemIntegrationService)
	core.buildService.SetRepositoryRefResolver(manifestGit)
	core.buildService.SetExternalPipeline(core.systemIntegrationService, core.registryService)
	core.executionService.SetExternalPipeline(core.systemIntegrationService, core.registryService)
	manifestRenderer := manifestruntimeinfra.NewRenderer()
	manifestDeclarativeService := appmanifest.NewDeclarative(manifestService, repos.manifestRepository, appmanifest.DeclarativeRuntimeDependencies{
		TemplateMigrations:  core.catalogService,
		RootResources:       core.resourceService.Runtime(),
		ImportedRoots:       repos.manifestRepository,
		ExecutionPrincipals: core.identityService,
		Delivery:            delivery.deliveryService,
		Agents: func(connection domaincluster.Connection) (appmanifest.ManifestRuntime, error) {
			return manifestruntimeinfra.NewAgent(infra.agentRegistry, connection)
		},
		DeliveryGit:   deliveryGit,
		Renderer:      manifestRenderer,
		GitOps:        manifestRenderer,
		Direct:        manifestruntimeinfra.NewDirect(infra.clusterManager),
		Git:           manifestGit,
		Tasks:         core.executionService,
		Sources:       repos.applicationRepository,
		FloorPolicies: manifestFloorPolicyAdapter{catalog: repos.catalogRepository},
	})
	manifestDeclarativeService.SetDeploymentTemplateReader(core.catalogService)
	manifestService.SetRevisionPromoter(manifestDeclarativeService)
	delivery.deliveryService.SetManifestDelivery(manifestDeclarativeService)
	delivery.deliveryService.SetHelmDelivery(appdelivery.HelmDeliveryDependencies{
		Charts:      resourcebackendinfra.HelmChartLoader{GitCharts: manifestruntimeinfra.NewHelmGitChartFetcher(deliveryGit, repos.applicationRepository)},
		Runtime:     core.resourceService.Helm(),
		Secrets:     core.secretService,
		Connections: core.registryService,
		Keys:        cfg.Security.CredentialEncryptionKeys,
	})
	core.executionService.SetExecutionTaskHydrator(sshExecutionHydrator{delivery: delivery.deliveryService, virtualization: delivery.virtualizationService})
	core.secretService.SetReferenceReader(delivery.virtualizationService.ListCredentialReferences)
	core.executionService.AddExecutionTaskSink(delivery.virtualizationService)
	core.executionService.AddExecutionTaskSink(deliveryVMResultSink(delivery.deliveryService.RecordExecutionTaskResult))
	delivery.workflowService.SetDeliveryRuntime(delivery.deliveryService, core.identityService)
	core.executionService.AddExecutionTaskSink(manifestDeclarativeService)
	deliveryDocuments := appcatalog.NewDocuments(core.catalogService, delivery.workflowService, core.applicationService, repos.catalogRepository)
	templateSources := appcatalog.NewTemplateSources(deliveryDocuments, repos.catalogRepository, repos.catalogRepository, deliveryGit)
	deliveryTriggers := appdeliverytrigger.New(deliverytriggerrepo.New(infra.databaseStore.DB(), cfg.Security.CredentialEncryptionKeys), core.identityService, templateSources, delivery.workflowService, core.applicationService, deliveryGit, core.permissionResolver, core.auditService, core.operationService)
	templateUpdates, err := apptemplateupdate.New(apptemplateupdate.Dependencies{Repository: templateupdaterepo.New(infra.databaseStore.DB()), Applications: core.applicationService, Environments: core.catalogService, Deployment: core.catalogService, Build: core.catalogService, Workflow: core.catalogService, Manifests: manifestDeclarativeService, Batches: delivery.workflowService, Baselines: delivery.deliveryService, Principals: core.identityService})
	if err != nil {
		return deliveryRouteServices{}, err
	}
	delivery.deliveryService.SetTemplateUpdates(templateUpdates)
	return deliveryRouteServices{
		manifestService: manifestService, manifestDeclarativeService: manifestDeclarativeService,
		deliveryDocuments: deliveryDocuments, templateSources: templateSources,
		deliveryTriggers: deliveryTriggers, templateUpdates: templateUpdates,
		workers: deliveryWorkers{
			execution: core.executionService,
			manifests: manifestDeclarativeService, helms: delivery.deliveryService,
			workflows: delivery.workflowService, triggers: deliveryTriggers, updates: templateUpdates,
		},
	}, nil
}

func (services deliveryRouteServices) startWorkers(enabled bool, ctx context.Context) error {
	if enabled {
		if err := services.workers.start(ctx); err != nil {
			return fmt.Errorf("start delivery workers: %w", err)
		}
	}
	return nil
}

func wireAIRouteHandlers(dependencies *apiRoutes.Dependencies, cfg cfgpkg.Config, core *coreServices, delivery *deliveryServices, gateway *gatewayServices) {
	dependencies.Copilot = apiHandlers.NewCopilotHandlerWithServices(apiHandlers.CopilotServices{
		PersonalAgent:     delivery.copilotService,
		PersonalAssistant: delivery.copilotService,
		Search:            delivery.copilotService, Feed: delivery.copilotService,
		PersonalEnvironment: delivery.copilotService,
		Sessions:            delivery.copilotService, Messages: delivery.copilotService,
		Streams: delivery.copilotService, Workbench: delivery.copilotService,
		DataSources: delivery.copilotService, AnalysisProfiles: delivery.copilotService,
		Automation: delivery.copilotService, RootCause: delivery.copilotService,
		AgentRuns: delivery.copilotService, InspectionTasks: delivery.copilotService,
		InspectionRuns:  delivery.copilotService,
		RuntimeProfiles: delivery.copilotService,
		RuntimeAssets:   delivery.copilotService,
	}, cfg.Runtime.ExecutionRunnerKeys)
	dependencies.Knowledge = apiHandlers.NewKnowledgeHandler(delivery.knowledgeService, delivery.contextBuilder)
	dependencies.Evaluation = apiHandlers.NewEvaluationHandler(delivery.evaluationService, core.permissionResolver)
	aiFeatureChecker := func(feature string) bool {
		return core.runtimeConfigService.FeatureEnabled("ai", feature)
	}
	dependencies.AIAdvanced = apiHandlers.NewAIAdvancedHandler(delivery.advancedEvaluationService, delivery.evaluationService, delivery.memoryService, delivery.knowledgeGraphService, delivery.multiAgentService, delivery.knowledgeService, core.permissionResolver, cfg.Modules.AI.FeatureFlags()).
		WithChatFeedback(delivery.copilotService).
		WithFeatureChecker(aiFeatureChecker)
	dependencies.AIProduction = apiHandlers.NewAIProductionHandler(delivery.aiProductionService, core.permissionResolver, cfg.Modules.AI.FeatureFlags()).
		WithFeatureChecker(aiFeatureChecker)
	dependencies.AgentProviders = apiHandlers.NewAgentProviderHandler(
		delivery.agentProviderService,
		cfg.Runtime.ExecutionRunnerKeys,
	)
	dependencies.AIGateway = apiHandlers.NewAIGatewayHandlerWithServices(apiHandlers.AIGatewayServices{
		Plans: gateway.aiGatewayService, Tasks: delivery.workflowService,
		Capabilities: gateway.aiGatewayService, PersonalTokens: gateway.aiGatewayService,
		ServiceAccounts: gateway.aiGatewayService, Clients: gateway.aiGatewayService,
		ToolGrants: gateway.aiGatewayService, AccessPolicies: gateway.aiGatewayService,
		Governance: gateway.aiGatewayService, Audit: gateway.aiGatewayService,
		Approvals: gateway.aiGatewayService, Upstreams: gateway.aiGatewayService,
		ModelRoutes: gateway.aiGatewayService, RelayObservability: gateway.aiGatewayService,
		Relay: gateway.aiGatewayService,
	})
}

func wirePlatformRouteHandlers(dependencies *apiRoutes.Dependencies, cfg cfgpkg.Config, infra *infrastructure, core *coreServices, delivery *deliveryServices, platform *apiHandlers.PlatformHandler) {
	dependencies.System = apiHandlers.NewSystemHandler(infra.databaseStore, infra.runtimeMetrics)
	dependencies.Platform = platform
	dependencies.AgentConnections = apiHandlers.NewAgentConnectionHandler(core.clusterService, infra.agentRegistry)
	dependencies.Announcements = apiHandlers.NewAnnouncementHandlerWithServices(core.announcementService, core.announcementService)
	dependencies.Menu = apiHandlers.NewMenuHandler(core.menuService)
	dependencies.Module = apiHandlers.NewModuleHandler(core.moduleService)
	dependencies.ModuleState = core.runtimeConfigService
	dependencies.Monitoring = apiHandlers.NewMonitoringHandler(apiHandlers.MonitoringDependencies{
		Alerts: core.monitoringService, Channels: core.monitoringService,
		Silences: core.monitoringService, DeliveryLogs: core.monitoringService, Webhooks: core.monitoringService,
		Integrations: core.monitoringService, Rules: core.monitoringService, Events: core.monitoringService,
		HealingRuns: core.monitoringService, NotificationPolicies: core.monitoringService,
		NotificationTemplates: core.monitoringService, HealingPolicies: core.monitoringService,
		OnCallSchedules: core.monitoringService, OnCallRotations: core.monitoringService,
		OnCallEscalations: core.monitoringService, OnCallAssignments: core.monitoringService,
		OnCallRuntime: core.monitoringService,
	})
	dependencies.Observability = apiHandlers.NewObservabilityHandler(core.observabilityService, core.monitoringService)
	dependencies.DeploymentTemplates = apiHandlers.NewDeploymentTemplateHandler(core.catalogService, core.catalogService)
	dependencies.TemplateVersions = apiHandlers.NewTemplateVersionHandler(core.catalogService, core.catalogService)
	dependencies.Catalog = apiHandlers.NewCatalogHandlerWithServices(
		core.catalogService, core.catalogService, core.catalogService,
	)
	dependencies.Delivery = newDeliveryHandler(delivery.deliveryService, cfg.Runtime.ExecutionRunnerKeys, core.clusterService)
	dependencies.DeliveryTesting = apiHandlers.NewDeliveryTestingHandler(delivery.deliveryTestService).WithUploads(core.executionService)
	dependencies.Applications = apiHandlers.NewApplicationHandlerWithServices(
		core.applicationService, core.applicationService, core.applicationService,
	)
	dependencies.Builds = apiHandlers.NewBuildHandler(core.buildService)
	dependencies.Workflows = apiHandlers.NewWorkflowHandler(delivery.workflowService)
	dependencies.DeliveryBatches = apiHandlers.NewDeliveryBatchHandler(delivery.workflowService)
	dependencies.Registries = apiHandlers.NewRegistryHandler(core.registryService)
	dependencies.Plugins = apiHandlers.NewPluginHandlerWithServices(
		core.pluginService, core.pluginService, core.pluginService, core.pluginService,
	)
	dependencies.Software = apiHandlers.NewSoftwareHandler(core.softwareService)
	dependencies.AppHosting = apphostinghandler.New(
		core.appHostingService,
		apphostinghandler.WithAccessTokenParser(core.identityService),
		apphostinghandler.WithAccessURL(core.runtimeConfigService.AccessURL),
	)
	dependencies.ManagedContentDestinations = apiHandlers.NewManagedContentDestinationsHandler(core.managedContent)
	dependencies.ManagedContentTransfers = apiHandlers.NewManagedContentTransfersHandler(core.managedContent)
	dependencies.ManagedContentWorkflow = apiHandlers.NewManagedContentWorkflowHandler(core.managedContent)
	dependencies.ContentDLP = apiHandlers.NewContentDLPHandler(core.contentDLPService)
	dependencies.EndpointControls = apiHandlers.NewEndpointControlsHandler(core.endpointControls)
	dependencies.EndpointOnboarding = apiHandlers.NewEndpointOnboardingHandler(core.networkEndpointOnboarding)
	dependencies.ContentDLPWorkflow = apiHandlers.NewContentDLPWorkflowHandler(core.contentDLPService)
	dependencies.Companion = apiHandlers.NewCompanionHandler(core.companionService)
	dependencies.Work = apiHandlers.NewWorkHandler(core.workService)
	dependencies.Compute = apiHandlers.NewComputeHandler(delivery.computeService)
	dependencies.Virtualization = newVirtualizationHandler(delivery.virtualizationService)
	dependencies.Docker = newDockerHandler(delivery.dockerService, delivery.dockerTerminals, cfg.Runtime.ExecutionRunnerKeys)
	dependencies.NetworkAccess = apiHandlers.NewNetworkAccessHandler(apiHandlers.NetworkAccessServices{
		AccessNetwork: core.networkAccessService,
		Device:        core.networkAccessService, Site: core.networkAccessService, Space: core.networkAccessService,
		Resource: core.networkAccessService, Gateway: core.networkAccessService, MihomoProfile: core.networkAccessService,
		NASBinding: core.networkAccessService, SiteProfileBinding: core.networkAccessService, Session: core.networkAccessService,
		Policy: core.networkAccessService, PolicyEvaluation: core.networkAccessService, Workload: core.networkAccessService,
	}, core.networkEnrollmentService, core.networkAccessGrantService, core.networkIngestQuery)
	dependencies.NetworkEndpointResponse = apiHandlers.NewNetworkEndpointResponseHandler(core.networkEndpointResponseService, core.networkEndpointResponseService, core.networkEndpointResponseService)
	dependencies.NetworkProxy = apiHandlers.NewNetworkProxyHandler(core.networkProxyManagement, core.networkProxyManagement)
	dependencies.ProxyCommands = apiHandlers.NewNetworkProxyCommandsHandler(core.networkProxyManagement)
	dependencies.ProxySources = apiHandlers.NewProxyPublicationSourcesHandler(core.proxyWorkspace.sources)
	dependencies.ProxyRules = apiHandlers.NewProxyPublicationRulesHandler(core.proxyWorkspace.rules, core.proxyWorkspace.sources)
	dependencies.ProxyBundles = apiHandlers.NewProxyPublicationBundlesHandler(core.proxyWorkspace.bundles)
	dependencies.ProxyDeployment = apiHandlers.NewProxyDeploymentHandler(core.proxyWorkspace.deployment, core.proxyWorkspace.executor)
	dependencies.RadiusDeployment = radiushandler.New(core.radiusDeployment.management, nil)
	dependencies.RadiusExecutor = radiushandler.NewExecutor(core.radiusDeployment.executor)
	dependencies.NetworkVPN = apiHandlers.NewNetworkVPNHandler(core.networkVPNService)
	dependencies.Access = accesshandler.New(accesshandler.Services{
		Users: core.accessConsoleService, Catalog: core.accessConsoleService,
		Roles: core.accessConsoleService, Teams: core.accessConsoleService, Policies: core.accessConsoleService,
	})
	dependencies.ScopeGrants = accesshandler.NewScopeGrantHandler(core.scopeGrantService)
	dependencies.Settings = newSettingsHandler(core.settingsService, core.permissionResolver)
	dependencies.RuntimeConfig = apiHandlers.NewRuntimeConfigHandler(
		core.runtimeConfigService,
		runtimeinfo.NewCollector(infra.runtimeMetrics),
	)
	dependencies.SystemIntegrations = apiHandlers.NewSystemIntegrationHandler(core.systemIntegrationService)
	dependencies.Secrets = apiHandlers.NewSecretHandlerWithRunnerKeys(core.secretService, cfg.Runtime.ExecutionRunnerKeys)
	dependencies.Auth = newAuthHandler(core.identityService, core.accessConsoleService, cfg.Auth).
		WithRuntimeAuthConfig(core.identityService.RuntimeAuthConfig).
		WithApplicationWorkbench(apiHandlers.AuthApplicationWorkbenchServices{
			Tokens: core.identityService, Applications: core.applicationService,
			Environments: delivery.deliveryService, Modules: core.runtimeConfigService,
		})
	dependencies.MFA = apiHandlers.NewMFAHandler(core.identityMFAService)
	dependencies.OutpostLifecycle = outpostruntimehandler.New(core.outpostLifecycle, core.outpostExecutor)
	dependencies.ProviderPortal = providerportalhandler.New(providerportalhandler.Services{
		PortalReader:           core.providerPortalService,
		PortalInteractor:       core.providerPortalService,
		BrowserHandoffs:        core.identityService,
		Applications:           core.providerPortalService,
		ApplicationOnboarding:  core.applicationOnboardingService,
		Policies:               core.providerPortalService,
		Providers:              core.identityProviderService,
		Outposts:               core.identityProviderService,
		OIDCClients:            core.identityProviderService,
		OIDC:                   core.identityProviderService,
		OIDCLogout:             core.identityProviderService,
		UIPreferences:          core.identityService,
		SAML:                   core.identityProviderService,
		Proxy:                  core.identityProviderService,
		OutpostContractRuntime: core.identityProviderService,
		AccessURL:              core.runtimeConfigService,
	})
	dependencies.Authn = core.identityService
}

type deliveryTestCatalog struct{ *appcatalog.Service }

func (c deliveryTestCatalog) ListApplicationEnvironments(ctx context.Context, principal domainidentity.Principal, appID string) ([]domaincatalog.ApplicationEnvironment, error) {
	if appID == "" {
		return c.Service.ListApplicationEnvironments(ctx, principal)
	}
	return c.ListApplicationEnvironmentsByApplication(ctx, principal, appID)
}

func newDeliveryTestService(infra *infrastructure, repos *repositories, core *coreServices, deliveryService *appdelivery.Service) *appdeliverytest.Service {
	service := appdeliverytest.New(repos.deliveryTestRepository, deliveryTestCatalog{core.catalogService}, repos.deliveryRepository, core.permissionResolver)
	service.SetRecorders(core.auditService, core.operationService)
	service.SetPlanAuthorizer(core.applicationService.AuthorizeApplicationPermission)
	var gatewayReader deliveryTestGatewayReader
	if core.resourceService != nil {
		gatewayReader = core.resourceService.Network()
	}
	runtimeAdapter := newDeliveryTestRuntimeAdapter(deliveryService, gatewayReader)
	service.SetTargetProofObserver(runtimeAdapter)
	service.SetEndpointSource(runtimeAdapter)
	if core.softwareObjectStore != nil {
		service.SetObjectStorage(core.softwareObjectStore)
	}
	db := infra.databaseStore.DB()
	service.SetRunTransaction(func(ctx context.Context, id string, apply func(context.Context) error) error {
		return dbtx.Within(ctx, db, func(txCtx context.Context) error {
			if err := dbtx.DB(txCtx, db).Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?,0))`, "delivery-test-run/"+id).Error; err != nil {
				return fmt.Errorf("lock delivery test run: %w", err)
			}
			return apply(txCtx)
		})
	})
	return service
}

func newDeliveryHandler(service *appdelivery.Service, keys keyring.Ring, agents apiHandlers.DeliveryAgentAuthenticator) *apiHandlers.DeliveryHandler {
	return apiHandlers.NewDeliveryHandlerWithServices(apiHandlers.DeliveryServices{
		Agents: agents, Helm: service, Pods: service,
		Applications: service, Releases: service, Executions: service, Runtime: service,
		Imports: service, Blueprints: service, Drafts: service, Actions: service, Runner: service, Logs: service,
	}, keys)
}

func newVirtualizationHandler(service *appvirtualization.Service) *apiHandlers.VirtualizationHandler {
	return apiHandlers.NewVirtualizationHandlerWithServices(apiHandlers.VirtualizationServices{
		Connections: service, Sync: service, VMs: service,
		Images: service, Flavors: service, Operations: service, Runtime: service, Planning: service, WorkerPools: service,
		CapacityPolicies: service, GuestAccess: service, ConsoleDialer: virtualizationinfra.DialConsole,
	})
}

func newDockerHandler(service *appdocker.Service, terminals *appdocker.NativeTerminals, keys keyring.Ring) *apiHandlers.DockerHandler {
	return apiHandlers.NewDockerHandlerWithServices(apiHandlers.DockerServices{
		DeploymentRequests: service,
		VersionedRuntime:   service,
		NativeTerminals:    terminals,
		Configuration:      service,
		Hosts:              service, HostInstallation: service, Projects: service, ProjectRuntime: service,
		ProjectStorage: service, Services: service, PortMappings: service,
		Operations: service, RunnerOperations: service, Planning: service, Identities: service,
	}, keys)
}

func newSettingsHandler(service *appsettings.Service, permissions *appaccess.PermissionResolver) *apiHandlers.SettingsHandler {
	return apiHandlers.NewSettingsHandlerWithServices(service, service, permissions)
}

func newAuthHandler(identity *appidentity.Service, access *appaccess.ConsoleService, cfg cfgpkg.AuthConfig) *apiHandlers.AuthHandler {
	return apiHandlers.NewAuthHandlerWithServices(
		identity, identity, identity, identity, identity, access, cfg,
	)
}

type coreNetworkStack struct {
	access          *appnetworkaccess.Service
	onboarding      *appnetworkaccess.EndpointOnboardingService
	enrollment      *appnetworkaccess.EnrollmentService
	grants          *appnetworkaccess.AccessGrantService
	vpn             *appnetworkaccess.VPNService
	ingestQuery     apiHandlers.NetworkTelemetryService
	proxyManagement *appnetworkproxy.Management
}

func newCoreNetworkStack(
	cfg cfgpkg.Config,
	repos *repositories,
	permissionResolver *appaccess.PermissionResolver,
	accessService *appaccess.Service,
	auditService *appaudit.Service,
	operationService *appoperation.Service,
	identityMFAService *appmfa.Service,
) (*coreNetworkStack, error) {
	networkAccessService, networkEndpointOnboarding, err := newNetworkAccessServices(repos.networkAccessRepository, permissionResolver, accessService, auditService, operationService, cfg.Security.CredentialEncryptionKeys, cfg.EndpointOnboarding)
	if err != nil {
		return nil, err
	}
	networkEnrollmentService, err := appnetworkaccess.NewEnrollmentService(repos.networkRuntimeRepository, repos.networkProxyRepository, permissionResolver, auditService, operationService)
	if err != nil {
		return nil, fmt.Errorf("build network enrollment service: %w", err)
	}
	networkAccessGrantService, err := appnetworkaccess.NewAccessGrantService(repos.networkRuntimeRepository, repos.networkAccessRepository, identityMFAService, permissionResolver, auditService, operationService)
	if err != nil {
		return nil, fmt.Errorf("build network access grant service: %w", err)
	}
	networkVPNService, err := appnetworkaccess.NewVPNService(networkAccessService, repos.networkAccessRepository, repos.networkAccessRepository, repos.networkRuntimeRepository, accessService, identityMFAService)
	if err != nil {
		return nil, fmt.Errorf("build managed VPN service: %w", err)
	}
	networkIngestQuery, networkProxyManagement, err := newNetworkProxyServices(cfg, repos, permissionResolver, accessService, auditService, operationService)
	if err != nil {
		return nil, err
	}
	bindNetworkProxyMetrics(networkIngestQuery, networkVPNService)
	return &coreNetworkStack{
		access:          networkAccessService,
		onboarding:      networkEndpointOnboarding,
		enrollment:      networkEnrollmentService,
		grants:          networkAccessGrantService,
		vpn:             networkVPNService,
		ingestQuery:     networkIngestQuery,
		proxyManagement: networkProxyManagement,
	}, nil
}

func configureDefaultSkillsProvider(settingsService *appsettings.Service) error {
	officialSkills, err := appsettings.ParseOfficialSkillsIndex(skillscatalog.IndexJSON)
	if err != nil {
		return fmt.Errorf("load official skills catalog: %w", err)
	}
	settingsService.SetDefaultSkillsProvider(func(context.Context) []domainsettings.AISkillSettings {
		return append([]domainsettings.AISkillSettings(nil), officialSkills...)
	})
	return nil
}

func pluginSkillsCatalogProvider(registry *appplugin.ExtensionRegistry) appsettings.SkillsCatalogProvider {
	return func(context.Context) []domainsettings.AISkillSettings {
		if registry == nil {
			return nil
		}
		extensions := registry.List("ai")
		out := make([]domainsettings.AISkillSettings, 0)
		for _, record := range extensions {
			if record.Point != "ai.skillPacks" {
				continue
			}
			id := strings.TrimSpace(record.ID)
			if id == "" {
				continue
			}
			name := strings.TrimSpace(record.Label)
			if name == "" {
				name = id
			}
			owner := strings.TrimSpace(record.PluginName)
			if owner == "" {
				owner = strings.TrimSpace(record.PluginID)
			}
			out = append(out, domainsettings.AISkillSettings{
				ID:          id,
				Name:        name,
				Category:    "plugin",
				OwnerModule: owner,
				Description: strings.TrimSpace(record.Description),
				Enabled:     true,
				Source:      "plugin",
			})
		}
		return out
	}
}

func newHTTPServer(cfg cfgpkg.Config, logger *zap.Logger, handlers *handlerSet) *http.Server {
	return apiRoutes.New(cfg, logger, handlers.deps)
}
