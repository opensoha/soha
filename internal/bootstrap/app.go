package bootstrap

import (
	"context"
	"fmt"
	"time"

	apiHandlers "github.com/opensoha/soha/internal/api/handlers"
	appaigateway "github.com/opensoha/soha/internal/application/aigateway"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
	"go.uber.org/zap"
)

func New(ctx context.Context) (*App, error) {
	cfg, err := cfgpkg.Load()
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}

	infra, initErr := newInfrastructure(ctx, &cfg)
	if initErr != nil {
		return nil, initErr
	}
	if keys := cfg.DefaultSystemSecretKeys(); len(keys) > 0 {
		infra.logger.Named("bootstrap").Warn(
			"public default system secrets are configured; override them before exposing Soha",
			zap.String("event", "security.default_secrets.configured"),
			zap.Strings("config_keys", keys),
		)
	}

	repos := newRepositories(cfg, infra.databaseStore)
	core, err := newCoreServices(ctx, cfg, infra, repos)
	if err != nil {
		infra.cancel()
		return nil, err
	}
	storageRegistry := storageDriverRegistry(core.systemIntegrationService, core.secretService)
	staticDrivers, err := startStorageDrivers(infra.lifecycleCtx, cfg.Plugins.Storage, storageRegistry)
	if err != nil {
		infra.cancel()
		return nil, err
	}
	storageDrivers := &storageDriverRuntimes{static: staticDrivers}
	initialized := false
	defer func() {
		if !initialized {
			closeStorageDrivers(storageDrivers)
		}
	}()
	storageDrivers.managed, err = startExecutablePlugins(infra.lifecycleCtx, cfg.Plugins, core, storageRegistry)
	if err != nil {
		infra.cancel()
		return nil, err
	}
	if err := core.pluginService.RestoreExecutablePlugins(infra.lifecycleCtx); err != nil {
		infra.logger.Named("plugins").Warn("could not restore all executable plugins", zap.Error(err))
	}
	delivery := newDeliveryServices(infra.lifecycleCtx, cfg, infra, repos, core)
	gateway, err := newGatewayServices(infra.lifecycleCtx, cfg, repos, core, delivery)
	if err != nil {
		infra.cancel()
		return nil, err
	}
	optionalRuntimes, err := configureOptionalRuntimes(cfg, repos, delivery)
	if err != nil {
		infra.cancel()
		return nil, err
	}
	defer func() {
		if !initialized {
			_ = optionalRuntimes.Close(context.Background())
		}
	}()
	handlers, err := newHandlers(cfg, infra, repos, core, delivery, gateway)
	if err != nil {
		infra.cancel()
		return nil, err
	}
	cliAuth, err := apiHandlers.NewCLIAuthHandler(core.identityService, core.identityService)
	if err != nil {
		infra.cancel()
		return nil, err
	}
	handlers.deps.CLIAuth = cliAuth
	handlers.deps.DSHRuntime = optionalRuntimes.callback
	guestServer, guestPreparation, err := newPersonalGuestServer(cfg.PersonalGuest, core, delivery, repos)
	if err != nil {
		infra.cancel()
		return nil, err
	}
	handlers.deps.PersonalGuestPreparation = apiHandlers.NewPersonalGuestPreparationHandler(guestPreparation)
	backupService := newControlPlaneBackup(cfg, infra.databaseStore.DB(), core)
	if err := registerBackupGatewayCapability(gateway, backupService); err != nil {
		infra.cancel()
		return nil, err
	}
	wireControlPlaneBackup(&handlers.deps, backupService)
	httpServer := newHTTPServer(cfg, infra.logger, handlers)
	startPrivateExecutionMonitors(infra.lifecycleCtx, cfg.Runtime, core.executionService)
	core.runtimeConfigService.Start(infra.lifecycleCtx, 0)
	startCLIAuthCleanup(infra.lifecycleCtx, cfg.Auth.CLI.Enabled, core.identityService, infra.logger)
	startPlatformReceiptCleanup(infra.lifecycleCtx, repos.podExecutionRepository, infra.logger, "platform.pod.execution.cleanup.failed")
	startPlatformReceiptCleanup(infra.lifecycleCtx, repos.podTerminalRepository, infra.logger, "platform.pod.terminal.cleanup.failed")
	startPlatformReceiptCleanup(infra.lifecycleCtx, repos.dockerTerminalRepository, infra.logger, "docker.native.terminal.cleanup.failed")
	startPlatformReceiptCleanup(infra.lifecycleCtx, repos.conditionalMutationRepository, infra.logger, "platform.resource.mutation.cleanup.failed")
	go core.networkEndpointResponseService.Run(infra.lifecycleCtx, func(err error) {
		infra.logger.Named("network-endpoint-response").Warn("endpoint response reconciliation failed", zap.Error(err))
	})
	go core.networkEndpointResponseService.RunNotifications(infra.lifecycleCtx, func(err error) {
		infra.logger.Named("network-endpoint-response").Warn("endpoint notification delivery failed", zap.Error(err))
	})

	if core.runtimeConfigService.ModuleEnabled("virtualization") {
		delivery.virtualizationService.Start(infra.lifecycleCtx)
	}
	if core.runtimeConfigService.ModuleEnabled("ai") {
		delivery.copilotService.Start(infra.lifecycleCtx)
	}
	if core.runtimeConfigService.ModuleEnabled("asset") && handlers.collaborationService != nil {
		handlers.collaborationService.StartReconciler(infra.lifecycleCtx, 15*time.Minute)
	}
	optionalRuntimes.Start(infra.lifecycleCtx, infra.logger)
	backupDone := startBackupScheduler(infra.lifecycleCtx, backupService, infra.logger)
	hostingDone := startHostedDynamicWorker(infra.lifecycleCtx, core.appHostingService, core.monitoringService, infra.logger)
	authCleanupDone := startAuthStateCleanup(infra.lifecycleCtx, infra.databaseStore.DB(), infra.logger)
	initialized = true
	app := &App{
		OptionalRuntimes:      optionalRuntimes,
		CopilotService:        delivery.copilotService,
		PodTerminals:          core.resourceService.PodTerminals(),
		DockerTerminals:       delivery.dockerTerminals,
		Config:                cfg,
		Logger:                infra.logger.Named("server"),
		Database:              infra.databaseStore,
		Informers:             infra.informers,
		WorkflowService:       delivery.workflowService,
		VirtualizationService: delivery.virtualizationService,
		RateLimitBackend:      gateway.rateLimitBackend,
		HTTP:                  httpServer,
		PersonalGuest:         guestServer,
		cancel:                infra.cancel,
		appHostingDone:        hostingDone,
		backupDone:            backupDone,
		authCleanupDone:       authCleanupDone,
	}
	if storageDrivers != nil {
		app.StorageDrivers = storageDrivers
	}
	return app, nil
}

func registerBackupGatewayCapability(gateway *gatewayServices, backupService appaigateway.BackupCapabilityService) error {
	if gateway == nil || gateway.aiGatewayService == nil {
		return nil
	}
	backupProvider, err := appaigateway.NewBackupCapabilityProvider(backupService)
	if err != nil {
		return err
	}
	return gateway.aiGatewayService.AddCapabilityProviders(backupProvider)
}
