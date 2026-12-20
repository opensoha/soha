package bootstrap

import (
	"context"

	apihandlers "github.com/opensoha/soha/internal/api/handlers"
	apiroutes "github.com/opensoha/soha/internal/api/routes"
	appaigateway "github.com/opensoha/soha/internal/application/aigateway"
	appmesh "github.com/opensoha/soha/internal/application/assistantmesh"
	appcopilot "github.com/opensoha/soha/internal/application/copilot"
	domaincopilot "github.com/opensoha/soha/internal/domain/copilot"
	identity "github.com/opensoha/soha/internal/domain/identity"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
	meshrepo "github.com/opensoha/soha/internal/repository/assistantmesh"
)

type assistantMeshRunner struct{ copilot *appcopilot.Service }

func (r assistantMeshRunner) LaunchMeshSkill(ctx context.Context, principal identity.Principal, spec appmesh.RunSpec) (string, error) {
	return r.copilot.LaunchAssistantMeshSkill(ctx, principal, spec.SessionID, spec.RequestID, spec.Prompt,
		domaincopilot.AssistantMeshSkill{AssetID: spec.AssetID, Digest: spec.Digest, Version: spec.Version, Trial: spec.Trial, Parameters: spec.Parameters})
}

func (r assistantMeshRunner) MeshRunStatus(ctx context.Context, principal identity.Principal, runID, assetID, digest string) (string, error) {
	return r.copilot.AssistantMeshRunStatus(ctx, principal, runID, assetID, digest)
}

func wireAssistantMeshRoutes(cfg cfgpkg.Config, deps *apiroutes.Dependencies, infra *infrastructure, repos *repositories, core *coreServices, delivery *deliveryServices, gateway *gatewayServices) (*portalHeyaSource, error) {
	runner := assistantMeshRunner{copilot: delivery.copilotService}
	store := meshrepo.New(infra.databaseStore.DB())
	service := appmesh.New(store, core.settingsService, runner, repos.identityRepository, core.identityService, core.permissionResolver, core.auditService)
	sharedMCP := appmesh.NewMCPService(store, core.settingsService, core.permissionResolver, gateway.aiGatewayService, core.auditService, repos.identityRepository)
	delivery.copilotService.SetAssistantMeshSkills(service)
	delivery.copilotService.SetAssistantMeshMCP(sharedMCP)
	wireWorkB3Adapters(core.workService, delivery.evaluationService, service)
	model := appmesh.GatewayReceptionModel{Gateway: gateway.aiGatewayService, Settings: core.settingsService}
	if cfg.DSHRuntime.Enabled {
		model.Runtime = delivery.copilotService
	}
	reception := appmesh.NewReception(service, store, core.identityService, delivery.copilotService, model)
	startPlatformReceiptCleanup(infra.lifecycleCtx, assistantMeshCleanup{service, store}, infra.logger, "assistant_mesh_inquiry_retention")
	delegations := appmesh.NewDelegations(reception, store)
	if gateway != nil && gateway.aiGatewayService != nil {
		meshProvider, err := appaigateway.NewAssistantMeshCapabilityProvider(assistantMeshGatewayAdapter{
			assets:      service,
			reception:   reception,
			delegations: delegations,
		})
		if err != nil {
			return nil, err
		}
		if err := gateway.aiGatewayService.AddCapabilityProviders(meshProvider); err != nil {
			return nil, err
		}
	}
	deps.AssistantMesh = apihandlers.NewAssistantMeshHandler(service, delivery.copilotService, sharedMCP, reception,
		delegations, appmesh.NewInquiryAudit(service, store), appmesh.NewInheritance(service, store, repos.announcementRepository))
	if err := wireFeishuMesh(cfg.AIGateway, infra, repos, core, reception, store); err != nil {
		return nil, err
	}
	return &portalHeyaSource{
		reception: reception, delegations: delegations, assets: service, access: delivery.copilotService, visitStore: store,
		visitModuleEnabled: func() bool { return core.runtimeConfigService.ModuleEnabled("ai") },
	}, nil
}

type assistantMeshCleanup struct {
	service *appmesh.Service
	store   *meshrepo.Repository
}

func (c assistantMeshCleanup) Cleanup(ctx context.Context) error {
	policy, err := c.service.InquiryPolicy(ctx)
	if err != nil {
		return err
	}
	return c.store.CleanupWithInquiryPolicy(ctx, policy.Limits)
}
