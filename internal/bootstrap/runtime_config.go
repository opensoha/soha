package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaigateway "github.com/opensoha/soha/internal/application/aigateway"
	appexecution "github.com/opensoha/soha/internal/application/execution"
	appidentity "github.com/opensoha/soha/internal/application/identity"
	appplugin "github.com/opensoha/soha/internal/application/plugin"
	appruntimeconfig "github.com/opensoha/soha/internal/application/runtimeconfig"
	appvirtualization "github.com/opensoha/soha/internal/application/virtualization"
	"github.com/opensoha/soha/internal/infrastructure/aigatewayrelay"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
	"github.com/opensoha/soha/internal/platform/appconfig"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

type restartableModule interface {
	Start(context.Context)
	Stop(context.Context) error
	Running() bool
}

type moduleLifecycleApplier struct {
	lifecycleCtx context.Context
	services     map[string]restartableModule
}

func newModuleLifecycleApplier(lifecycleCtx context.Context, services map[string]restartableModule) moduleLifecycleApplier {
	return moduleLifecycleApplier{lifecycleCtx: lifecycleCtx, services: services}
}

func (a moduleLifecycleApplier) Handles(key string) bool {
	_, ok := a.services[key]
	return ok
}

func (a moduleLifecycleApplier) Apply(ctx context.Context, _, next appruntimeconfig.Snapshot, keys []string) ([]sohaapi.RuntimeConfigAppliedItem, error) {
	items := make([]sohaapi.RuntimeConfigAppliedItem, 0, len(keys))
	var combined error
	for _, key := range keys {
		service := a.services[key]
		enabled := next.Bool(key, false)
		var err error
		if enabled {
			service.Start(a.lifecycleCtx)
			if !service.Running() {
				err = fmt.Errorf("module service did not enter running state")
			}
		} else {
			err = service.Stop(ctx)
			if err == nil && service.Running() {
				err = fmt.Errorf("module service did not stop")
			}
		}
		item := sohaapi.RuntimeConfigAppliedItem{Key: key, ApplyMode: sohaapi.RuntimeConfigApplyModeLifecycle, Status: sohaapi.RuntimeConfigApplicationStatusApplied}
		if err != nil {
			item.Status = sohaapi.RuntimeConfigApplicationStatusFailed
			item.Message = "module lifecycle transition failed"
			combined = errors.Join(combined, fmt.Errorf("apply %s lifecycle: %w", key, err))
		}
		items = append(items, item)
	}
	return items, combined
}

type marketplaceConfigApplier struct {
	base    cfgpkg.PluginMarketplaceConfig
	plugins *appplugin.Service
}

type runtimeValueApplier struct {
	handlers map[string]func(context.Context, appruntimeconfig.Snapshot) error
}

func (a runtimeValueApplier) Handles(key string) bool {
	_, ok := a.handlers[key]
	return ok
}

func (a runtimeValueApplier) Apply(ctx context.Context, _, next appruntimeconfig.Snapshot, keys []string) ([]sohaapi.RuntimeConfigAppliedItem, error) {
	items := make([]sohaapi.RuntimeConfigAppliedItem, 0, len(keys))
	var combined error
	for _, key := range keys {
		err := a.handlers[key](ctx, next)
		item := sohaapi.RuntimeConfigAppliedItem{Key: key, Status: sohaapi.RuntimeConfigApplicationStatusApplied}
		if definition, ok := next.Definition(key); ok {
			item.ApplyMode = definition.ApplyMode
		}
		if err != nil {
			item.Status = sohaapi.RuntimeConfigApplicationStatusFailed
			item.Message = "runtime reconfiguration failed"
			combined = errors.Join(combined, fmt.Errorf("apply %s: %w", key, err))
		}
		items = append(items, item)
	}
	return items, combined
}

func runtimeRegistryOptions(cfg cfgpkg.Config) appruntimeconfig.RegistryOptions {
	aiFeatures := cfg.Modules.AI.FeatureFlags()
	relayEnabled := cfg.AIGateway.Relay.Enabled
	sliderEnabled := cfg.Auth.LoginVerification.SliderEnabled
	autoRedirectSingleProvider := cfg.Auth.Login.AutoRedirectSingleProvider
	return appruntimeconfig.RegistryOptions{
		AccessURL:                           cfg.HTTP.AccessURL,
		LoggerLevel:                         cfg.Logger.Level,
		KubernetesReadCacheMode:             cfg.Kubernetes.ReadCacheMode,
		SwaggerEnabled:                      cfg.Swagger.Enabled,
		DocsExternalURL:                     cfg.Assets.Docs.ExternalURL,
		AssistantGlobal:                     aiFeatures["assistant.global"],
		AIFeatures:                          aiFeatures,
		ModuleHome:                          cfg.Modules.Home.Enabled,
		ModuleAI:                            cfg.Modules.AI.Enabled,
		ModuleMonitoring:                    cfg.Modules.Monitoring.Enabled,
		ModuleVirtualization:                cfg.Modules.Virtualization.Enabled,
		ModuleDocker:                        cfg.Modules.Docker.Enabled,
		ModuleAIGateway:                     cfg.Modules.AIGateway.Enabled,
		ModuleDelivery:                      cfg.Modules.Delivery.Enabled,
		ModuleSecurity:                      cfg.Modules.Security.Enabled,
		ModuleAsset:                         cfg.Modules.Asset.Enabled,
		ModuleCMDB:                          cfg.Modules.CMDB.Enabled,
		MarketplaceURL:                      cfg.Plugins.Marketplace.URL,
		MarketplaceSourceID:                 cfg.Plugins.Marketplace.SourceID,
		MarketplaceSources:                  deploymentMarketplaceSources(cfg.Plugins.Marketplace.Sources),
		CompanionMaxPackageBytes:            cfg.Plugins.Companion.MaxPackageBytes,
		CompanionAllowLive2D:                cfg.Plugins.Companion.AllowLive2D,
		CompanionRequireSignature:           cfg.Plugins.Companion.RequireSignature,
		CompanionHasTrustedKeys:             len(cfg.Plugins.Companion.TrustedPublicKeys) > 0,
		PluginRepositoryAllowedHosts:        cfg.Plugins.Repository.AllowedHosts,
		WorkflowWorkers:                     cfg.Runtime.WorkflowWorkers,
		WorkflowQueueSize:                   cfg.Runtime.WorkflowQueueSize,
		WorkflowNodeParallelism:             cfg.Runtime.WorkflowNodeParallelism,
		ClusterSyncParallelism:              cfg.Runtime.ClusterSyncParallelism,
		CopilotInspectionParallelism:        cfg.Runtime.CopilotInspectionParallelism,
		AlertUpsertBatchSize:                cfg.Runtime.AlertUpsertBatchSize,
		VirtualizationStartupSync:           cfg.Runtime.VirtualizationStartupSync,
		VirtualizationWorkerInterval:        cfg.Runtime.VirtualizationWorkerInterval,
		VirtualizationSyncConcurrency:       cfg.Runtime.VirtualizationSyncConcurrency,
		ExecutionJobClusterID:               cfg.Runtime.ExecutionJobClusterID,
		ExecutionJobNamespace:               cfg.Runtime.ExecutionJobNamespace,
		ExecutionJobImage:                   cfg.Runtime.ExecutionJobImage,
		ExecutionJobGitImage:                cfg.Runtime.ExecutionJobGitImage,
		ExecutionJobTTLSeconds:              cfg.Runtime.ExecutionJobTTLSeconds,
		BuildpacksRunnerEndpoint:            cfg.Runtime.BuildpacksRunnerEndpoint,
		MCPDefaultTimeout:                   cfg.MCP.DefaultTimeout,
		AIGatewayRelayEnabled:               &relayEnabled,
		AIGatewayDefaultTimeout:             cfg.AIGateway.Relay.DefaultTimeout,
		AIGatewayStreamTimeout:              cfg.AIGateway.Relay.StreamTimeout,
		AIGatewayFirstByteTimeout:           cfg.AIGateway.Relay.FirstByteTimeout,
		AIGatewayStreamIdleTimeout:          cfg.AIGateway.Relay.StreamIdleTimeout,
		AIGatewayHealthCheckEnabled:         cfg.AIGateway.Relay.HealthCheckEnabled,
		AIGatewayHealthCheckInterval:        cfg.AIGateway.Relay.HealthCheckInterval,
		AIGatewayMaxRequestBodyMB:           cfg.AIGateway.Relay.MaxRequestBodyMB,
		AIGatewayAllowPrivateUpstream:       cfg.AIGateway.Relay.AllowPrivateUpstreamHosts,
		AIGatewayAllowInsecureHTTP:          cfg.AIGateway.Relay.AllowInsecureUpstreamHTTP,
		AIGatewayIncludeStreamUsage:         cfg.AIGateway.Relay.IncludeUsageForOpenAIStream,
		AuthLoginSliderEnabled:              &sliderEnabled,
		AuthLoginAutoRedirectSingleProvider: &autoRedirectSingleProvider,
		AuthJWTAccessTTL:                    cfg.Auth.JWT.AccessTTL,
		AuthJWTRefreshTTL:                   cfg.Auth.JWT.RefreshTTL,
		AuthCLI:                             cfg.Auth.CLI,
	}
}

func runtimeEffectiveConfig(cfg cfgpkg.Config, snapshot appruntimeconfig.Snapshot) cfgpkg.Config {
	cfg.HTTP.AccessURL = strings.TrimRight(strings.TrimSpace(snapshot.String(appruntimeconfig.KeyAccessURL, cfg.HTTP.AccessURL)), "/")
	cfg.Logger.Level = snapshot.String(appruntimeconfig.KeyLoggerLevel, cfg.Logger.Level)
	cfg.Kubernetes.ReadCacheMode = snapshot.String(appruntimeconfig.KeyKubernetesReadCacheMode, cfg.Kubernetes.ReadCacheMode)
	cfg.Swagger.Enabled = snapshot.Bool(appruntimeconfig.KeySwaggerEnabled, cfg.Swagger.Enabled)
	cfg.Assets.Docs.ExternalURL = snapshot.String(appruntimeconfig.KeyDocsExternalURL, cfg.Assets.Docs.ExternalURL)
	cfg.Plugins.Companion.MaxPackageBytes = int64(snapshot.Int(appruntimeconfig.KeyCompanionMaxPackageBytes, int(cfg.Plugins.Companion.MaxPackageBytes)))
	cfg.Plugins.Companion.AllowLive2D = snapshot.Bool(appruntimeconfig.KeyCompanionAllowLive2D, cfg.Plugins.Companion.AllowLive2D)
	cfg.Plugins.Companion.RequireSignature = snapshot.Bool(appruntimeconfig.KeyCompanionRequireSignature, cfg.Plugins.Companion.RequireSignature)
	cfg.Plugins.Repository.AllowedHosts = snapshot.StringSlice(appruntimeconfig.KeyPluginRepositoryAllowedHosts, cfg.Plugins.Repository.AllowedHosts)
	cfg.Runtime.WorkflowWorkers = snapshot.Int(appruntimeconfig.KeyWorkflowWorkers, cfg.Runtime.WorkflowWorkers)
	cfg.Runtime.WorkflowQueueSize = snapshot.Int(appruntimeconfig.KeyWorkflowQueueSize, cfg.Runtime.WorkflowQueueSize)
	cfg.Runtime.WorkflowNodeParallelism = snapshot.Int(appruntimeconfig.KeyWorkflowNodeParallelism, cfg.Runtime.WorkflowNodeParallelism)
	cfg.Runtime.ClusterSyncParallelism = snapshot.Int(appruntimeconfig.KeyClusterSyncParallelism, cfg.Runtime.ClusterSyncParallelism)
	cfg.Runtime.CopilotInspectionParallelism = snapshot.Int(appruntimeconfig.KeyCopilotInspectionParallelism, cfg.Runtime.CopilotInspectionParallelism)
	cfg.Runtime.AlertUpsertBatchSize = snapshot.Int(appruntimeconfig.KeyAlertUpsertBatchSize, cfg.Runtime.AlertUpsertBatchSize)
	cfg.Runtime.VirtualizationStartupSync = snapshot.Bool(appruntimeconfig.KeyVirtualizationStartupSync, cfg.Runtime.VirtualizationStartupSync)
	cfg.Runtime.VirtualizationWorkerInterval = snapshot.Duration(appruntimeconfig.KeyVirtualizationWorkerInterval, cfg.Runtime.VirtualizationWorkerInterval)
	cfg.Runtime.VirtualizationSyncConcurrency = snapshot.Int(appruntimeconfig.KeyVirtualizationSyncConcurrency, cfg.Runtime.VirtualizationSyncConcurrency)
	cfg.Runtime.ExecutionJobClusterID = snapshot.String(appruntimeconfig.KeyExecutionJobClusterID, cfg.Runtime.ExecutionJobClusterID)
	cfg.Runtime.ExecutionJobNamespace = snapshot.String(appruntimeconfig.KeyExecutionJobNamespace, cfg.Runtime.ExecutionJobNamespace)
	cfg.Runtime.ExecutionJobImage = snapshot.String(appruntimeconfig.KeyExecutionJobImage, cfg.Runtime.ExecutionJobImage)
	cfg.Runtime.ExecutionJobGitImage = snapshot.String(appruntimeconfig.KeyExecutionJobGitImage, cfg.Runtime.ExecutionJobGitImage)
	cfg.Runtime.ExecutionJobTTLSeconds = snapshot.Int(appruntimeconfig.KeyExecutionJobTTLSeconds, cfg.Runtime.ExecutionJobTTLSeconds)
	cfg.Runtime.BuildpacksRunnerEndpoint = snapshot.String(appruntimeconfig.KeyBuildpacksRunnerEndpoint, cfg.Runtime.BuildpacksRunnerEndpoint)
	cfg.MCP.DefaultTimeout = snapshot.Duration(appruntimeconfig.KeyMCPDefaultTimeout, cfg.MCP.DefaultTimeout)
	cfg.AIGateway.Relay.Enabled = snapshot.Bool(appruntimeconfig.KeyAIGatewayRelayEnabled, cfg.AIGateway.Relay.Enabled)
	cfg.AIGateway.Relay.AllowPrivateUpstreamHosts = snapshot.Bool(appruntimeconfig.KeyAIGatewayAllowPrivateUpstream, cfg.AIGateway.Relay.AllowPrivateUpstreamHosts)
	cfg.AIGateway.Relay.AllowInsecureUpstreamHTTP = snapshot.Bool(appruntimeconfig.KeyAIGatewayAllowInsecureHTTP, cfg.AIGateway.Relay.AllowInsecureUpstreamHTTP)
	cfg.AIGateway.Relay.DefaultTimeout = snapshot.Duration(appruntimeconfig.KeyAIGatewayDefaultTimeout, cfg.AIGateway.Relay.DefaultTimeout)
	cfg.AIGateway.Relay.StreamTimeout = snapshot.Duration(appruntimeconfig.KeyAIGatewayStreamTimeout, cfg.AIGateway.Relay.StreamTimeout)
	cfg.AIGateway.Relay.FirstByteTimeout = snapshot.Duration(appruntimeconfig.KeyAIGatewayFirstByteTimeout, cfg.AIGateway.Relay.FirstByteTimeout)
	cfg.AIGateway.Relay.StreamIdleTimeout = snapshot.Duration(appruntimeconfig.KeyAIGatewayStreamIdleTimeout, cfg.AIGateway.Relay.StreamIdleTimeout)
	cfg.AIGateway.Relay.HealthCheckEnabled = snapshot.Bool(appruntimeconfig.KeyAIGatewayHealthCheckEnabled, cfg.AIGateway.Relay.HealthCheckEnabled)
	cfg.AIGateway.Relay.HealthCheckInterval = snapshot.Duration(appruntimeconfig.KeyAIGatewayHealthCheckInterval, cfg.AIGateway.Relay.HealthCheckInterval)
	cfg.AIGateway.Relay.MaxRequestBodyMB = snapshot.Int(appruntimeconfig.KeyAIGatewayMaxRequestBodyMB, cfg.AIGateway.Relay.MaxRequestBodyMB)
	cfg.AIGateway.Relay.IncludeUsageForOpenAIStream = snapshot.Bool(appruntimeconfig.KeyAIGatewayIncludeStreamUsage, cfg.AIGateway.Relay.IncludeUsageForOpenAIStream)
	cfg.Auth = runtimeAuthConfig(cfg.Auth, snapshot)
	aiFlags := cfg.Modules.AI.FeatureFlags()
	aiFeatures := make(map[string]any, len(appconfig.AIFeatureNames))
	for _, name := range appconfig.AIFeatureNames {
		aiFeatures[name] = snapshot.Bool(appruntimeconfig.AIFeatureKey(name), aiFlags[name])
	}
	cfg.Modules.AI.Features = aiFeatures
	return cfg
}

func runtimeAuthConfig(base cfgpkg.AuthConfig, snapshot appruntimeconfig.Snapshot) cfgpkg.AuthConfig {
	base.LoginVerification.SliderEnabled = snapshot.Bool(appruntimeconfig.KeyAuthLoginSliderEnabled, base.LoginVerification.SliderEnabled)
	base.Login.AutoRedirectSingleProvider = snapshot.Bool(appruntimeconfig.KeyAuthLoginAutoRedirectSingleProvider, base.Login.AutoRedirectSingleProvider)
	base.JWT.AccessTTL = snapshot.Duration(appruntimeconfig.KeyAuthJWTAccessTTL, base.JWT.AccessTTL)
	base.JWT.RefreshTTL = snapshot.Duration(appruntimeconfig.KeyAuthJWTRefreshTTL, base.JWT.RefreshTTL)
	base.CLI = snapshot.CLIAuthConfig(base.CLI)
	return base
}

func syncLoggerLevel(atomicLevel zap.AtomicLevel, levelText string) error {
	if atomicLevel == (zap.AtomicLevel{}) {
		return nil
	}
	parsed, err := zapcore.ParseLevel(strings.TrimSpace(strings.ToLower(levelText)))
	if err != nil {
		return fmt.Errorf("parse logger level %q: %w", levelText, err)
	}
	atomicLevel.SetLevel(parsed)
	return nil
}

func buildAIGatewayRelayState(cfg cfgpkg.Config) (appaigateway.LLMRelayConfig, *aigatewayrelay.Adapter) {
	transport := aigatewayrelay.New(aigatewayrelay.Config{
		AllowInsecureUpstreamHTTP: cfg.AIGateway.Relay.AllowInsecureUpstreamHTTP,
		AllowPrivateUpstreamHosts: cfg.AIGateway.Relay.AllowPrivateUpstreamHosts,
	})
	relayCfg := appaigateway.LLMRelayConfig{
		Enabled:                     cfg.AIGateway.Relay.Enabled,
		DefaultTimeout:              cfg.AIGateway.Relay.DefaultTimeout,
		StreamTimeout:               cfg.AIGateway.Relay.StreamTimeout,
		FirstByteTimeout:            cfg.AIGateway.Relay.FirstByteTimeout,
		StreamIdleTimeout:           cfg.AIGateway.Relay.StreamIdleTimeout,
		HealthCheckEnabled:          cfg.AIGateway.Relay.HealthCheckEnabled,
		HealthCheckInterval:         cfg.AIGateway.Relay.HealthCheckInterval,
		MaxRequestBodyBytes:         int64(cfg.AIGateway.Relay.MaxRequestBodyMB) << 20,
		IncludeUsageForOpenAIStream: cfg.AIGateway.Relay.IncludeUsageForOpenAIStream,
		CredentialEncryptionKey:     cfg.Security.CredentialEncryptionKey,
		CredentialEncryptionKeys:    cfg.Security.CredentialEncryptionKeys,
	}
	return relayCfg, transport
}

func appliedBatchItems(keys []string, mode sohaapi.RuntimeConfigApplyMode, err error, failMessage string) []sohaapi.RuntimeConfigAppliedItem {
	items := make([]sohaapi.RuntimeConfigAppliedItem, 0, len(keys))
	for _, key := range keys {
		item := sohaapi.RuntimeConfigAppliedItem{Key: key, ApplyMode: mode, Status: sohaapi.RuntimeConfigApplicationStatusApplied}
		if err != nil {
			item.Status = sohaapi.RuntimeConfigApplicationStatusFailed
			item.Message = failMessage
		}
		items = append(items, item)
	}
	return items
}

type authConfigApplier struct {
	base     cfgpkg.AuthConfig
	identity *appidentity.Service
}

func (a authConfigApplier) Handles(key string) bool {
	return key == appruntimeconfig.KeyAuthLoginSliderEnabled ||
		key == appruntimeconfig.KeyAuthLoginAutoRedirectSingleProvider ||
		key == appruntimeconfig.KeyAuthJWTAccessTTL ||
		key == appruntimeconfig.KeyAuthJWTRefreshTTL ||
		strings.HasPrefix(key, "auth.cli.")
}

func (a authConfigApplier) Apply(_ context.Context, _, next appruntimeconfig.Snapshot, keys []string) ([]sohaapi.RuntimeConfigAppliedItem, error) {
	effective := runtimeAuthConfig(a.base, next)
	var err error
	if a.identity == nil {
		err = fmt.Errorf("identity service is unavailable")
	} else {
		err = a.identity.UpdateRuntimeAuthConfig(
			effective.LoginVerification.SliderEnabled,
			effective.Login.AutoRedirectSingleProvider,
			effective.JWT.AccessTTL,
			effective.JWT.RefreshTTL,
			effective.CLI,
		)
	}
	items := appliedBatchItems(keys, sohaapi.RuntimeConfigApplyModeHot, err, "auth runtime update failed")
	if err != nil {
		return items, fmt.Errorf("apply auth runtime configuration: %w", err)
	}
	return items, nil
}

type aiGatewayRelayApplier struct {
	base    cfgpkg.Config
	gateway *appaigateway.Service
}

func (a aiGatewayRelayApplier) Handles(key string) bool {
	return strings.HasPrefix(key, "ai_gateway.relay.")
}

func (a aiGatewayRelayApplier) Apply(_ context.Context, _, next appruntimeconfig.Snapshot, keys []string) ([]sohaapi.RuntimeConfigAppliedItem, error) {
	effective := runtimeEffectiveConfig(a.base, next)
	relayCfg, transport := buildAIGatewayRelayState(effective)
	var err error
	if a.gateway == nil {
		err = fmt.Errorf("AI Gateway service is unavailable")
	} else {
		err = a.gateway.ReconfigureRelay(relayCfg, transport)
	}
	items := appliedBatchItems(keys, sohaapi.RuntimeConfigApplyModeReconfigure, err, "AI Gateway relay reconfiguration failed")
	if err != nil {
		return items, fmt.Errorf("reconfigure AI Gateway relay: %w", err)
	}
	return items, nil
}

func applyExecutionJobRuntimeConfig(service *appexecution.Service, snapshot appruntimeconfig.Snapshot) {
	service.SetJobRuntimeOptions(appexecution.JobRuntimeOptions{
		ClusterID:  snapshot.String(appruntimeconfig.KeyExecutionJobClusterID, ""),
		Namespace:  snapshot.String(appruntimeconfig.KeyExecutionJobNamespace, "soha-system"),
		Image:      snapshot.String(appruntimeconfig.KeyExecutionJobImage, "alpine:3.20"),
		GitImage:   snapshot.String(appruntimeconfig.KeyExecutionJobGitImage, "alpine/git:2.47.2"),
		TTLSeconds: snapshot.Int(appruntimeconfig.KeyExecutionJobTTLSeconds, 3600),
	})
}

func virtualizationRuntimeHandler(lifecycleCtx context.Context, service *appvirtualization.Service) func(context.Context, appruntimeconfig.Snapshot) error {
	return func(ctx context.Context, snapshot appruntimeconfig.Snapshot) error {
		wasRunning := service.Running()
		if wasRunning {
			if err := service.Stop(ctx); err != nil {
				return err
			}
		}
		if err := service.SetRuntimeOptions(
			snapshot.Duration(appruntimeconfig.KeyVirtualizationWorkerInterval, 2*time.Second),
			snapshot.Int(appruntimeconfig.KeyVirtualizationSyncConcurrency, 1),
		); err != nil {
			return err
		}
		if wasRunning {
			service.Start(lifecycleCtx)
		}
		return nil
	}
}

func (a marketplaceConfigApplier) Handles(key string) bool {
	return key == appruntimeconfig.KeyMarketplaceURL || key == appruntimeconfig.KeyMarketplaceSourceID || key == appruntimeconfig.KeyMarketplaceThirdPartyURLs
}

func (a marketplaceConfigApplier) Apply(_ context.Context, _, next appruntimeconfig.Snapshot, keys []string) ([]sohaapi.RuntimeConfigAppliedItem, error) {
	managed, err := next.ManagedMarketplaceSources()
	if err == nil {
		var provider appplugin.MarketplaceProvider
		provider, err = newMarketplaceProvider(runtimeMarketplaceConfig(a.base, next), managed)
		if err == nil {
			err = a.plugins.ReconfigureMarketplace(provider)
		}
	}
	items := make([]sohaapi.RuntimeConfigAppliedItem, 0, len(keys))
	for _, key := range keys {
		item := sohaapi.RuntimeConfigAppliedItem{Key: key, ApplyMode: sohaapi.RuntimeConfigApplyModeReconfigure, Status: sohaapi.RuntimeConfigApplicationStatusApplied}
		if err != nil {
			item.Status = sohaapi.RuntimeConfigApplicationStatusFailed
			item.Message = "marketplace provider reconfiguration failed"
		}
		items = append(items, item)
	}
	if err != nil {
		return items, fmt.Errorf("reconfigure marketplace: %w", err)
	}
	return items, nil
}

func runtimeMarketplaceConfig(base cfgpkg.PluginMarketplaceConfig, snapshot appruntimeconfig.Snapshot) cfgpkg.PluginMarketplaceConfig {
	base.URL = snapshot.String(appruntimeconfig.KeyMarketplaceURL, cfgpkg.DefaultMarketplaceURL)
	base.SourceID = snapshot.String(appruntimeconfig.KeyMarketplaceSourceID, cfgpkg.DefaultMarketplaceSourceID)
	return base
}

func startupMarketplaceProvider(base cfgpkg.PluginMarketplaceConfig, snapshot appruntimeconfig.Snapshot, logger *zap.Logger) (appplugin.MarketplaceProvider, error) {
	managed, err := snapshot.ManagedMarketplaceSources()
	if err != nil {
		logger.Warn("some stored third-party marketplace sources are inactive", zap.Error(err))
	}
	effective := runtimeMarketplaceConfig(base, snapshot)
	provider, err := newMarketplaceProvider(effective, managed)
	if err == nil || effective.URL == base.URL {
		return provider, err
	}
	// An older failed apply can leave an invalid primary URL in the desired snapshot.
	fallback, fallbackErr := newMarketplaceProvider(base, managed)
	if fallbackErr != nil {
		return nil, err
	}
	logger.Warn("the stored primary marketplace source is inactive")
	return fallback, nil
}

func deploymentMarketplaceSources(configured []cfgpkg.PluginMarketplaceSource) []appplugin.MarketplaceSource {
	sources := make([]appplugin.MarketplaceSource, 0, len(configured))
	for _, source := range configured {
		if strings.TrimSpace(source.URL) != "" {
			sources = append(sources, appplugin.MarketplaceSource{ID: source.ID, URL: source.URL})
		}
	}
	return sources
}
