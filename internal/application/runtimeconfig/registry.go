package runtimeconfig

import (
	"fmt"
	"net/url"
	"os"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appplugin "github.com/opensoha/soha/internal/application/plugin"
	"github.com/opensoha/soha/internal/networkprotocol"
	"github.com/opensoha/soha/internal/platform/appconfig"
)

const (
	DefaultMarketplaceURL      = "https://marketplace.opensoha.com/marketplace/repositories.json"
	DefaultMarketplaceSourceID = "opensoha-official"
)

type RegistryOptions struct {
	AccessURL                           string
	LoggerLevel                         string
	KubernetesReadCacheMode             string
	SwaggerEnabled                      bool
	DocsExternalURL                     string
	AssistantGlobal                     bool
	AIFeatures                          map[string]bool
	ModuleHome                          bool
	ModuleAI                            bool
	ModuleMonitoring                    bool
	ModuleVirtualization                bool
	ModuleDocker                        bool
	ModuleAIGateway                     bool
	ModuleDelivery                      bool
	ModuleSecurity                      bool
	ModuleAsset                         bool
	ModuleCMDB                          bool
	MarketplaceURL                      string
	MarketplaceSourceID                 string
	MarketplaceSources                  []appplugin.MarketplaceSource
	WorkflowWorkers                     int
	WorkflowQueueSize                   int
	WorkflowNodeParallelism             int
	ClusterSyncParallelism              int
	CopilotInspectionParallelism        int
	AlertUpsertBatchSize                int
	VirtualizationStartupSync           bool
	VirtualizationWorkerInterval        time.Duration
	VirtualizationSyncConcurrency       int
	ExecutionJobClusterID               string
	ExecutionJobNamespace               string
	ExecutionJobImage                   string
	ExecutionJobGitImage                string
	ExecutionJobTTLSeconds              int
	BuildpacksRunnerEndpoint            string
	MCPDefaultTimeout                   time.Duration
	AIGatewayRelayEnabled               *bool
	AIGatewayDefaultTimeout             time.Duration
	AIGatewayStreamTimeout              time.Duration
	AIGatewayFirstByteTimeout           time.Duration
	AIGatewayStreamIdleTimeout          time.Duration
	AIGatewayHealthCheckEnabled         bool
	AIGatewayHealthCheckInterval        time.Duration
	AIGatewayMaxRequestBodyMB           int
	AIGatewayAllowPrivateUpstream       bool
	AIGatewayAllowInsecureHTTP          bool
	AIGatewayIncludeStreamUsage         bool
	AuthLoginSliderEnabled              *bool
	AuthLoginAutoRedirectSingleProvider *bool
	AuthJWTAccessTTL                    time.Duration
	AuthJWTRefreshTTL                   time.Duration
	AuthCLI                             appconfig.CLIAuth
	CompanionMaxPackageBytes            int64
	CompanionAllowLive2D                bool
	CompanionRequireSignature           bool
	CompanionHasTrustedKeys             bool
	PluginRepositoryAllowedHosts        []string
}

const (
	KeyAccessURL                           = "system.access_url"
	KeyLoggerLevel                         = "logger.level"
	KeyKubernetesReadCacheMode             = "kubernetes.read_cache_mode"
	KeySwaggerEnabled                      = "swagger.enabled"
	KeyDocsExternalURL                     = "assets.docs.external_url"
	KeyAssistantGlobal                     = "modules.ai.features.assistant.global"
	KeyModuleHome                          = "modules.home.enabled"
	KeyModuleAI                            = "modules.ai.enabled"
	KeyModuleMonitoring                    = "modules.monitoring.enabled"
	KeyModuleVirtualization                = "modules.virtualization.enabled"
	KeyModuleDocker                        = "modules.docker.enabled"
	KeyModuleAIGateway                     = "modules.ai_gateway.enabled"
	KeyModuleDelivery                      = "modules.delivery.enabled"
	KeyModuleSecurity                      = "modules.security.enabled"
	KeyModuleAsset                         = "modules.asset.enabled"
	KeyModuleCMDB                          = "modules.cmdb.enabled"
	KeyMarketplaceURL                      = "plugins.marketplace.url"
	KeyMarketplaceSourceID                 = "plugins.marketplace.source_id"
	KeyMarketplaceThirdPartyURLs           = "plugins.marketplace.third_party_urls"
	KeyCompanionMaxPackageBytes            = "plugins.companion.max_package_bytes"
	KeyCompanionAllowLive2D                = "plugins.companion.allow_live2d"
	KeyCompanionRequireSignature           = "plugins.companion.require_signature"
	KeyPluginRepositoryAllowedHosts        = "plugins.repository.allowed_hosts"
	KeyWorkflowWorkers                     = "runtime.workflow_workers"
	KeyWorkflowQueueSize                   = "runtime.workflow_queue_size"
	KeyWorkflowNodeParallelism             = "runtime.workflow_node_parallelism"
	KeyClusterSyncParallelism              = "runtime.cluster_sync_parallelism"
	KeyCopilotInspectionParallelism        = "runtime.copilot_inspection_parallelism"
	KeyAlertUpsertBatchSize                = "runtime.alert_upsert_batch_size"
	KeyVirtualizationStartupSync           = "runtime.virtualization_startup_sync_enabled"
	KeyVirtualizationWorkerInterval        = "runtime.virtualization_worker_interval"
	KeyVirtualizationSyncConcurrency       = "runtime.virtualization_sync_concurrency"
	KeyExecutionJobClusterID               = "runtime.execution_job_cluster_id"
	KeyExecutionJobNamespace               = "runtime.execution_job_namespace"
	KeyExecutionJobImage                   = "runtime.execution_job_image"
	KeyExecutionJobGitImage                = "runtime.execution_job_git_image"
	KeyExecutionJobTTLSeconds              = "runtime.execution_job_ttl_seconds"
	KeyBuildpacksRunnerEndpoint            = "runtime.buildpacks_runner_endpoint"
	KeyMCPDefaultTimeout                   = "mcp.default_timeout"
	KeyAIGatewayRelayEnabled               = "ai_gateway.relay.enabled"
	KeyAIGatewayDefaultTimeout             = "ai_gateway.relay.default_timeout"
	KeyAIGatewayStreamTimeout              = "ai_gateway.relay.stream_timeout"
	KeyAIGatewayFirstByteTimeout           = "ai_gateway.relay.first_byte_timeout"
	KeyAIGatewayStreamIdleTimeout          = "ai_gateway.relay.stream_idle_timeout"
	KeyAIGatewayHealthCheckEnabled         = "ai_gateway.relay.health_check_enabled"
	KeyAIGatewayHealthCheckInterval        = "ai_gateway.relay.health_check_interval"
	KeyAIGatewayMaxRequestBodyMB           = "ai_gateway.relay.max_request_body_mb"
	KeyAIGatewayAllowPrivateUpstream       = "ai_gateway.relay.allow_private_upstream_hosts"
	KeyAIGatewayAllowInsecureHTTP          = "ai_gateway.relay.allow_insecure_upstream_http"
	KeyAIGatewayIncludeStreamUsage         = "ai_gateway.relay.include_usage_for_openai_stream"
	KeyAuthLoginSliderEnabled              = "auth.login_verification.slider_enabled"
	KeyAuthLoginAutoRedirectSingleProvider = "auth.login.auto_redirect_single_provider"
	KeyAuthJWTAccessTTL                    = "auth.jwt.access_ttl"
	KeyAuthJWTRefreshTTL                   = "auth.jwt.refresh_ttl"
	KeyAuthCLIEnabled                      = "auth.cli.enabled"
	KeyAuthCLIPublicURL                    = "auth.cli.public_url"
	KeyAuthCLIDeviceTTL                    = "auth.cli.device_ttl"
	KeyAuthCLIPollInterval                 = "auth.cli.poll_interval"
	KeyAuthCLIAccessTTL                    = "auth.cli.access_ttl"
	KeyAuthCLIIdleTTL                      = "auth.cli.idle_ttl"
	KeyAuthCLIAbsoluteTTL                  = "auth.cli.absolute_ttl"
	KeyAuthCLICreateLimit                  = "auth.cli.create_limit"
	KeyAuthCLISourcePendingLimit           = "auth.cli.source_pending_limit"
	KeyAuthCLIActiveGrantLimit             = "auth.cli.active_grant_limit"
	KeyAuthCLISourceAttemptLimit           = "auth.cli.source_attempt_limit"
	KeyAuthCLIUserAttemptLimit             = "auth.cli.user_attempt_limit"
	KeyNetworkHeartbeatInterval            = "network.runtime.heartbeat_interval_seconds"
	KeyNetworkConfigPollInterval           = "network.runtime.configuration_poll_interval_seconds"
)

type Definition struct {
	Key                 string
	Category            string
	Label               string
	Description         string
	ValueType           sohaapi.RuntimeConfigValueType
	ApplyMode           sohaapi.RuntimeConfigApplyMode
	DefaultValue        any
	BaselineValue       any
	EnvironmentVariable string
	Editable            bool
	Sensitive           bool
	Validate            func(any) error
	normalize           func(any) (any, error)
}

type Registry struct {
	definitions        map[string]Definition
	keys               []string
	marketplaceSources []appplugin.MarketplaceSource
}

func NewRegistry(options RegistryOptions) *Registry {
	marketplaceURL := firstValue(options.MarketplaceURL, DefaultMarketplaceURL)
	marketplaceSourceID := firstValue(options.MarketplaceSourceID, DefaultMarketplaceSourceID)
	cliDefaults := options.AuthCLI.WithDefaults()
	relayEnabled := boolOption(options.AIGatewayRelayEnabled, true)
	sliderEnabled := boolOption(options.AuthLoginSliderEnabled, true)
	autoRedirectSingleProvider := boolOption(options.AuthLoginAutoRedirectSingleProvider, false)
	companionMaxBytes := int(options.CompanionMaxPackageBytes)
	if companionMaxBytes <= 0 {
		companionMaxBytes = 256 << 20
	}
	definitions := []Definition{
		{
			Key: KeyAccessURL, Category: "系统", Label: "访问地址",
			Description: "Soha 对外访问地址，用于生成 Agent 安装清单和建立 Agent 会话",
			ValueType:   sohaapi.RuntimeConfigValueTypeURL, ApplyMode: sohaapi.RuntimeConfigApplyModeHot,
			DefaultValue: "", BaselineValue: strings.TrimRight(strings.TrimSpace(options.AccessURL), "/"),
			EnvironmentVariable: "SOHA_HTTP_ACCESS_URL", Editable: true, Validate: validateHTTPURL,
		},
		{
			Key: KeyLoggerLevel, Category: "系统", Label: "日志级别",
			Description: "动态调整核心服务输出日志级别（debug / info / warn / error），排查问题时可临时切换为 debug",
			ValueType:   sohaapi.RuntimeConfigValueTypeString, ApplyMode: sohaapi.RuntimeConfigApplyModeHot,
			DefaultValue: "info", BaselineValue: normalizeEnumBaseline(options.LoggerLevel, "info"),
			EnvironmentVariable: "SOHA_LOGGER_LEVEL", Editable: true,
			normalize: normalizeEnumValue("debug", "info", "warn", "error"),
		},
		{
			Key: KeyKubernetesReadCacheMode, Category: "系统", Label: "Kubernetes 读取缓存模式",
			Description: "选择集群资源读取模式：informer 使用本地缓存（推荐），live 直连 API Server",
			ValueType:   sohaapi.RuntimeConfigValueTypeString, ApplyMode: sohaapi.RuntimeConfigApplyModeRestart,
			DefaultValue: "informer", BaselineValue: normalizeEnumBaseline(options.KubernetesReadCacheMode, "informer"),
			EnvironmentVariable: "SOHA_K8S_READ_CACHE_MODE", Editable: true,
			normalize: normalizeEnumValue("informer", "live"),
		},
		booleanDefinitionWithDefault(KeySwaggerEnabled, "系统", "Swagger API 文档", "是否挂载 /swagger/*any OpenAPI 文档路由；生产环境可按需关闭", sohaapi.RuntimeConfigApplyModeRestart, true, options.SwaggerEnabled),
		booleanDefinitionWithDescription(KeyModuleHome, "模块", "首页", "门户首页与工作台入口；关闭后从工作台列表和导航中隐藏", sohaapi.RuntimeConfigApplyModeHot, options.ModuleHome),
		booleanDefinitionWithDescription(KeyModuleAI, "模块", "AI 工作台", "启停 AI 工作台运行服务；关闭时下属 AI 特性将一并停用", sohaapi.RuntimeConfigApplyModeLifecycle, options.ModuleAI),
		booleanDefinition(KeyModuleMonitoring, "模块", "可观测性工作台", sohaapi.RuntimeConfigApplyModeLifecycle, options.ModuleMonitoring),
		booleanDefinition(KeyModuleVirtualization, "计算资源", "虚拟化资源", sohaapi.RuntimeConfigApplyModeLifecycle, options.ModuleVirtualization),
		booleanDefinition(KeyModuleDocker, "计算资源", "容器运行时", sohaapi.RuntimeConfigApplyModeHot, options.ModuleDocker),
		booleanDefinitionWithDescription(KeyModuleAIGateway, "模块", "AI Gateway", "独立网关能力，可脱离 AI 工作台运行；关闭后相关接口与菜单即时不可用", sohaapi.RuntimeConfigApplyModeHot, options.ModuleAIGateway),
		booleanDefinition(KeyModuleDelivery, "模块", "交付工作台", sohaapi.RuntimeConfigApplyModeHot, options.ModuleDelivery),
		placeholderModuleDefinition(KeyModuleSecurity, "内网工作台", options.ModuleSecurity),
		booleanDefinitionWithDescription(KeyModuleAsset, "模块", "资产工作台", "企业固定资产、租入资产、损耗耗材、四轨道盘点与联邦轻 CMDB", sohaapi.RuntimeConfigApplyModeHot, options.ModuleAsset || options.ModuleCMDB),
		placeholderModuleDefinition(KeyModuleCMDB, "CMDB 工作台（兼容别名）", options.ModuleCMDB),
		{
			Key: KeyMarketplaceURL, Category: "插件与伴侣", Label: "插件市场地址",
			Description: "默认插件市场索引或仓库目录 URL",
			ValueType:   sohaapi.RuntimeConfigValueTypeURL, ApplyMode: sohaapi.RuntimeConfigApplyModeReconfigure,
			DefaultValue: DefaultMarketplaceURL, BaselineValue: marketplaceURL,
			EnvironmentVariable: "SOHA_PLUGINS_MARKETPLACE_URL", Editable: true, Validate: validateHTTPURL,
		},
		{
			Key: KeyMarketplaceSourceID, Category: "插件与伴侣", Label: "插件市场来源 ID",
			Description: "插件市场主源标识符",
			ValueType:   sohaapi.RuntimeConfigValueTypeString, ApplyMode: sohaapi.RuntimeConfigApplyModeReconfigure,
			DefaultValue: DefaultMarketplaceSourceID, BaselineValue: marketplaceSourceID,
			EnvironmentVariable: "SOHA_PLUGINS_MARKETPLACE_SOURCE_ID", Editable: true,
			Validate: func(value any) error {
				if strings.TrimSpace(fmt.Sprint(value)) == "" {
					return fmt.Errorf("source id is required")
				}
				return nil
			},
		},
		marketplaceThirdPartyURLsDefinition(),
		integerDefinition(KeyCompanionMaxPackageBytes, "插件与伴侣", "伴侣包大小上限 (Bytes)", "桌面伴侣与模型资产包允许上传的最大字节数（1 MiB ~ 256 MiB）", sohaapi.RuntimeConfigApplyModeRestart, 256<<20, companionMaxBytes, 1<<20, 256<<20),
		booleanDefinitionWithDescription(KeyCompanionAllowLive2D, "插件与伴侣", "允许 Live2D 模型", "仅在完成 Cubism SDK 与模型授权确认后开启", sohaapi.RuntimeConfigApplyModeRestart, options.CompanionAllowLive2D),
		{
			Key: KeyCompanionRequireSignature, Category: "插件与伴侣", Label: "强制校验伴侣包签名",
			Description: "要求桌面伴侣包必须通过 Ed25519 公钥签名验证（需先配置受信任公钥）",
			ValueType:   sohaapi.RuntimeConfigValueTypeBoolean, ApplyMode: sohaapi.RuntimeConfigApplyModeRestart,
			DefaultValue: false, BaselineValue: options.CompanionRequireSignature,
			EnvironmentVariable: environmentKey(KeyCompanionRequireSignature), Editable: true,
			Validate: func(value any) error {
				enabled, ok := value.(bool)
				if !ok {
					return fmt.Errorf("must be a boolean")
				}
				if enabled && !options.CompanionHasTrustedKeys {
					return fmt.Errorf("trusted public keys must be configured before requiring companion package signatures")
				}
				return nil
			},
		},
		{
			Key: KeyPluginRepositoryAllowedHosts, Category: "插件与伴侣", Label: "插件仓库允许主机列表",
			Description: "允许安装私有代码托管插件的主机名或 host:port 白名单，不自动覆盖公共平台默认策略",
			ValueType:   sohaapi.RuntimeConfigValueTypeStringList, ApplyMode: sohaapi.RuntimeConfigApplyModeRestart,
			DefaultValue: []string{}, BaselineValue: normalizeHostListBaseline(options.PluginRepositoryAllowedHosts),
			EnvironmentVariable: "SOHA_PLUGINS_REPOSITORY_ALLOWED_HOSTS", Editable: true,
			normalize: normalizeHostListValue,
		},
		{
			Key: KeyDocsExternalURL, Category: "连接", Label: "外部文档站点地址",
			Description: "external 模式下跳转或引导使用的对外文档站点 URL",
			ValueType:   sohaapi.RuntimeConfigValueTypeURL, ApplyMode: sohaapi.RuntimeConfigApplyModeRestart,
			DefaultValue: "https://docs.opensoha.com/", BaselineValue: firstValue(options.DocsExternalURL, "https://docs.opensoha.com/"),
			EnvironmentVariable: environmentKey(KeyDocsExternalURL), Editable: true, Validate: validateHTTPURL,
		},
		durationDefinition(KeyMCPDefaultTimeout, "连接", "MCP 默认超时", "连接 Agent 与 MCP 服务时使用的默认请求超时", sohaapi.RuntimeConfigApplyModeHot, 10*time.Second, options.MCPDefaultTimeout),
		integerDefinition(KeyWorkflowWorkers, "任务调度", "工作流 Worker 数", "并行处理工作流任务的 Worker 数量", sohaapi.RuntimeConfigApplyModeRestart, 4, options.WorkflowWorkers, 1, 256),
		integerDefinition(KeyWorkflowQueueSize, "任务调度", "工作流队列容量", "等待执行的工作流任务队列容量", sohaapi.RuntimeConfigApplyModeRestart, 64, options.WorkflowQueueSize, 1, 65536),
		integerDefinition(KeyWorkflowNodeParallelism, "任务调度", "工作流节点并行度", "单个工作流内可并行执行的节点数量", sohaapi.RuntimeConfigApplyModeHot, 4, options.WorkflowNodeParallelism, 1, 256),
		integerDefinition(KeyClusterSyncParallelism, "任务调度", "集群同步并行度", "集群资源同步的最大并行数量", sohaapi.RuntimeConfigApplyModeHot, 4, options.ClusterSyncParallelism, 1, 256),
		integerDefinition(KeyCopilotInspectionParallelism, "任务调度", "AI 巡检并行度", "AI 巡检任务的最大并行数量", sohaapi.RuntimeConfigApplyModeHot, 2, options.CopilotInspectionParallelism, 1, 128),
		integerDefinition(KeyAlertUpsertBatchSize, "任务调度", "告警写入批量", "单次批量写入的告警数量", sohaapi.RuntimeConfigApplyModeHot, 100, options.AlertUpsertBatchSize, 1, 10000),
		booleanDefinitionWithDefault(KeyVirtualizationStartupSync, "虚拟化", "启动时同步虚拟化资产", "服务启动阶段自动同步集群与宿主机上的虚拟化资产状态", sohaapi.RuntimeConfigApplyModeRestart, true, options.VirtualizationStartupSync),
		durationDefinition(KeyVirtualizationWorkerInterval, "虚拟化", "任务轮询间隔", "虚拟化任务 Worker 的轮询间隔", sohaapi.RuntimeConfigApplyModeReconfigure, 2*time.Second, options.VirtualizationWorkerInterval),
		integerDefinition(KeyVirtualizationSyncConcurrency, "虚拟化", "同步并行度", "虚拟化资产同步的最大并行数量", sohaapi.RuntimeConfigApplyModeReconfigure, 1, options.VirtualizationSyncConcurrency, 1, 128),
		stringDefinition(KeyExecutionJobClusterID, "执行任务", "默认执行集群", "执行任务未指定集群时使用的集群 ID", sohaapi.RuntimeConfigApplyModeHot, "", options.ExecutionJobClusterID, false),
		stringDefinition(KeyExecutionJobNamespace, "执行任务", "执行命名空间", "Kubernetes 执行任务使用的命名空间", sohaapi.RuntimeConfigApplyModeHot, "soha-system", options.ExecutionJobNamespace, true),
		stringDefinition(KeyExecutionJobImage, "执行任务", "默认执行镜像", "普通执行步骤使用的默认容器镜像", sohaapi.RuntimeConfigApplyModeHot, "alpine:3.20", options.ExecutionJobImage, true),
		stringDefinition(KeyExecutionJobGitImage, "执行任务", "Git 执行镜像", "Git 操作步骤使用的默认容器镜像", sohaapi.RuntimeConfigApplyModeHot, "alpine/git:2.47.2", options.ExecutionJobGitImage, true),
		integerDefinition(KeyExecutionJobTTLSeconds, "执行任务", "任务保留时间", "Kubernetes Job 完成后的保留秒数", sohaapi.RuntimeConfigApplyModeHot, 3600, options.ExecutionJobTTLSeconds, 1, 604800),
		{
			Key: KeyBuildpacksRunnerEndpoint, Category: "执行任务", Label: "Buildpacks Runner 地址",
			Description: "Buildpacks 构建执行器 HTTP(S) 服务地址；留空禁用远程 Buildpacks 执行",
			ValueType:   sohaapi.RuntimeConfigValueTypeURL, ApplyMode: sohaapi.RuntimeConfigApplyModeRestart,
			DefaultValue: "", BaselineValue: strings.TrimSpace(options.BuildpacksRunnerEndpoint),
			EnvironmentVariable: environmentKey(KeyBuildpacksRunnerEndpoint), Editable: true, Validate: validateOptionalHTTPURL,
		},
		booleanDefinitionWithDefault(KeyAIGatewayRelayEnabled, "AI Gateway", "启用模型中继 (Relay)", "允许通过 AI Gateway 代理外部大模型请求、路由回退与工作台调用", sohaapi.RuntimeConfigApplyModeReconfigure, true, relayEnabled),
		booleanDefinitionWithDescription(KeyAIGatewayAllowPrivateUpstream, "AI Gateway", "允许私有/Fake-IP 上游主机", "高危开关：允许中继访问私网/保留地址（如本地 Fake-IP 代理 198.18.0.0/15 或内网网关），生产环境请谨慎开启以防 SSRF", sohaapi.RuntimeConfigApplyModeReconfigure, options.AIGatewayAllowPrivateUpstream),
		booleanDefinitionWithDescription(KeyAIGatewayAllowInsecureHTTP, "AI Gateway", "允许明文 HTTP 上游", "高危开关：允许配置非 HTTPS 的明文模型上游地址，仅限完全隔离的受信任内网使用", sohaapi.RuntimeConfigApplyModeReconfigure, options.AIGatewayAllowInsecureHTTP),
		durationDefinition(KeyAIGatewayDefaultTimeout, "AI Gateway", "默认请求超时", "非流式中继请求的总超时时间", sohaapi.RuntimeConfigApplyModeReconfigure, 120*time.Second, options.AIGatewayDefaultTimeout),
		durationDefinition(KeyAIGatewayStreamTimeout, "AI Gateway", "流式请求超时", "流式中继请求的总超时时间", sohaapi.RuntimeConfigApplyModeReconfigure, 300*time.Second, options.AIGatewayStreamTimeout),
		durationDefinition(KeyAIGatewayFirstByteTimeout, "AI Gateway", "首字节超时", "等待上游返回首字节的最长时间", sohaapi.RuntimeConfigApplyModeReconfigure, 30*time.Second, options.AIGatewayFirstByteTimeout),
		durationDefinition(KeyAIGatewayStreamIdleTimeout, "AI Gateway", "流空闲超时", "流式连接无数据传输时的最长等待时间", sohaapi.RuntimeConfigApplyModeReconfigure, 60*time.Second, options.AIGatewayStreamIdleTimeout),
		booleanDefinitionWithDescription(KeyAIGatewayHealthCheckEnabled, "AI Gateway", "上游健康检查", "是否定期检查中继上游健康状态", sohaapi.RuntimeConfigApplyModeReconfigure, options.AIGatewayHealthCheckEnabled),
		durationDefinition(KeyAIGatewayHealthCheckInterval, "AI Gateway", "健康检查间隔", "中继上游健康检查周期", sohaapi.RuntimeConfigApplyModeReconfigure, time.Minute, options.AIGatewayHealthCheckInterval),
		integerDefinition(KeyAIGatewayMaxRequestBodyMB, "AI Gateway", "最大请求体", "中继请求体大小上限（MB）", sohaapi.RuntimeConfigApplyModeReconfigure, 32, options.AIGatewayMaxRequestBodyMB, 1, 1024),
		booleanDefinitionWithDescription(KeyAIGatewayIncludeStreamUsage, "AI Gateway", "流式响应 Usage", "在 OpenAI 流式响应中请求返回 usage 数据", sohaapi.RuntimeConfigApplyModeReconfigure, options.AIGatewayIncludeStreamUsage),
		booleanDefinitionWithDefault(KeyAuthLoginSliderEnabled, "登录与 CLI", "登录滑块人机验证", "浏览器密码登录前要求完成滑块验证；开启时自动禁止 CLI 无交互密码直登", sohaapi.RuntimeConfigApplyModeHot, true, sliderEnabled),
		booleanDefinitionWithDefault(KeyAuthLoginAutoRedirectSingleProvider, "登录与 CLI", "单一第三方源自动跳转登录", "仅启用一个第三方 IM/SSO 登录源时，打开登录页自动跳转至该登录源（可通过 /login?local=1 进入本地登录）", sohaapi.RuntimeConfigApplyModeHot, false, autoRedirectSingleProvider),
		durationRangeDefinition(KeyAuthJWTAccessTTL, "登录与 CLI", "Access Token 有效期", "浏览器与应用会话访问令牌签发有效期（1m ~ 24h）", sohaapi.RuntimeConfigApplyModeHot, 15*time.Minute, options.AuthJWTAccessTTL, time.Minute, 24*time.Hour),
		durationRangeDefinition(KeyAuthJWTRefreshTTL, "登录与 CLI", "Refresh Token 有效期", "会话刷新令牌与 Refresh Cookie 有效期（1h ~ 8760h）", sohaapi.RuntimeConfigApplyModeHot, 168*time.Hour, options.AuthJWTRefreshTTL, time.Hour, 8760*time.Hour),
		booleanDefinitionWithDescription(KeyAuthCLIEnabled, "登录与 CLI", "启用 CLI v2 登录", "允许通过 soha CLI 发起浏览器 PKCE 或设备码交互登录（开启前需配置有效的 CLI 站点地址）", sohaapi.RuntimeConfigApplyModeHot, cliDefaults.Enabled),
		{
			Key: KeyAuthCLIPublicURL, Category: "登录与 CLI", Label: "CLI 登录站点 URL",
			Description: "CLI 设备码授权页面所在的公开访问地址（外网需 HTTPS，本地环回允许 HTTP）",
			ValueType:   sohaapi.RuntimeConfigValueTypeURL, ApplyMode: sohaapi.RuntimeConfigApplyModeHot,
			DefaultValue: "", BaselineValue: strings.TrimSpace(cliDefaults.PublicURL),
			EnvironmentVariable: environmentKey(KeyAuthCLIPublicURL), Editable: true, Validate: validateOptionalHTTPURL,
		},
		durationRangeDefinition(KeyAuthCLIDeviceTTL, "登录与 CLI", "CLI 设备码有效期", "单次设备授权码的过期时长（30s ~ 10m）", sohaapi.RuntimeConfigApplyModeHot, 5*time.Minute, cliDefaults.DeviceTTL, 30*time.Second, 10*time.Minute),
		durationRangeDefinition(KeyAuthCLIPollInterval, "登录与 CLI", "CLI 轮询间隔", "CLI 等待授权完成时的轮询间隔（1s ~ 30s）", sohaapi.RuntimeConfigApplyModeHot, 5*time.Second, cliDefaults.PollInterval, time.Second, 30*time.Second),
		durationRangeDefinition(KeyAuthCLIAccessTTL, "登录与 CLI", "CLI Access Token 有效期", "CLI 会话访问令牌的有效期", sohaapi.RuntimeConfigApplyModeHot, 15*time.Minute, cliDefaults.AccessTTL, time.Second, 24*time.Hour),
		durationRangeDefinition(KeyAuthCLIIdleTTL, "登录与 CLI", "CLI 空闲过期时长", "CLI 会话在无刷新活动后的空闲回收时长", sohaapi.RuntimeConfigApplyModeHot, 168*time.Hour, cliDefaults.IdleTTL, time.Second, 365*24*time.Hour),
		durationRangeDefinition(KeyAuthCLIAbsoluteTTL, "登录与 CLI", "CLI 绝对过期时长", "CLI 会话从创建起算的最大生命周期（上限 365 天）", sohaapi.RuntimeConfigApplyModeHot, 720*time.Hour, cliDefaults.AbsoluteTTL, time.Second, 365*24*time.Hour),
		integerDefinition(KeyAuthCLICreateLimit, "登录与 CLI", "CLI 源发起频率上限", "单个来源每 5 分钟允许创建 CLI 设备授权的最大次数", sohaapi.RuntimeConfigApplyModeHot, 10, cliDefaults.CreateLimit, 1, 10000),
		integerDefinition(KeyAuthCLISourcePendingLimit, "登录与 CLI", "CLI 单源待审批上限", "单个来源允许同时处于 pending 状态的设备授权数", sohaapi.RuntimeConfigApplyModeHot, 5, cliDefaults.SourcePendingLimit, 1, 10000),
		integerDefinition(KeyAuthCLIActiveGrantLimit, "登录与 CLI", "CLI 全局待审批上限", "控制面允许同时待审批的 CLI 设备授权总数", sohaapi.RuntimeConfigApplyModeHot, 1000, cliDefaults.ActiveGrantLimit, 1, 10000),
		integerDefinition(KeyAuthCLISourceAttemptLimit, "登录与 CLI", "CLI 单源校验次数上限", "单个来源对设备码轮询与校验的 5 分钟配额", sohaapi.RuntimeConfigApplyModeHot, 20, cliDefaults.SourceAttemptLimit, 1, 10000),
		integerDefinition(KeyAuthCLIUserAttemptLimit, "登录与 CLI", "CLI 单用户校验次数上限", "单个用户账号对设备码核验的 5 分钟配额", sohaapi.RuntimeConfigApplyModeHot, 5, cliDefaults.UserAttemptLimit, 1, 10000),
		networkIntervalDefinition(KeyNetworkHeartbeatInterval, "设备心跳间隔", "App 与网络网关上报存活状态的基础间隔；各端自动应用 ±20% 抖动"),
		networkIntervalDefinition(KeyNetworkConfigPollInterval, "配置轮询间隔", "App 与网络网关拉取网络配置的基础间隔；各端自动应用 ±20% 抖动"),
	}
	definitions = append(definitions, aiFeatureDefinitions(options)...)
	items := make(map[string]Definition, len(definitions))
	keys := make([]string, 0, len(definitions))
	for _, definition := range definitions {
		items[definition.Key] = definition
		keys = append(keys, definition.Key)
	}
	sort.Strings(keys)
	return &Registry{definitions: items, keys: keys, marketplaceSources: slices.Clone(options.MarketplaceSources)}
}

func aiFeatureDefinitions(options RegistryOptions) []Definition {
	meta := map[string]struct {
		label       string
		description string
	}{
		"assistant.global":              {"全局 AI 助手", "全站右下角悬浮助手与快捷对话入口"},
		"memory.long_term":              {"长期记忆", "跨对话个人偏好与记忆策略（默认关闭）"},
		"knowledge.external_connectors": {"知识库外部连接器", "支持从 Git 等外部数据源同步知识库"},
		"knowledge.async_ingestion":     {"知识库异步入库", "开启大文档异步切分、向量化与索引流水线"},
		"knowledge.gateway_embedding":   {"网关向量化 Embedding", "通过 AI Gateway 模型路由执行知识库向量化"},
		"knowledge.gateway_rerank":      {"网关检索重排 Rerank", "通过 AI Gateway 模型路由执行检索结果重排"},
		"retrieval.agentic":             {"Agentic 自主检索", "启用多步推理与自主迭代式知识检索（默认关闭）"},
		"retrieval.graphrag":            {"GraphRAG 图谱检索", "启用知识图谱版本构建、发布与图检索接口（默认关闭）"},
		"agent.fleet_rollout":           {"Agent 机群发布", "启用外部 Agent 提供商灰度发布与回滚管理"},
		"agent.environment_management":  {"Agent 执行环境管理", "管理 Agent/个人执行环境模板与租约调度"},
		"agent.conformance_suite":       {"Agent 一致性校验", "启用外部 Agent 提供商协议一致性验证任务"},
		"agent.multi_agent":             {"多 Agent 协作编排", "启用多智能体计划拆解与协同执行接口（默认关闭）"},
		"evaluation.candidate_executor": {"评测候选执行器", "支持在评测集上配置候选执行器并并发运行"},
		"evaluation.isolated_replay":    {"评测隔离回放", "允许对历史会话执行隔离回归回放评测"},
		"evaluation.feedback_sampling":  {"评测反馈采样", "启用对话反馈收集与评测数据集抽样"},
		"evaluation.release_gate":       {"评测发布门禁", "基于评测得分自动评估并控制发布放行"},
		"ai.production_operations":      {"AI 生产运维", "启用知识库全量重建与 AI 生产运维 Runbook 操作"},
	}
	items := make([]Definition, 0, len(appconfig.AIFeatureNames))
	for _, name := range appconfig.AIFeatureNames {
		baseline := aiFeatureBaseline(options, name)
		def := booleanDefinitionWithDefault(AIFeatureKey(name), "AI 特性", meta[name].label, meta[name].description, sohaapi.RuntimeConfigApplyModeHot, appconfig.AIFeatureDefault(name), baseline)
		items = append(items, def)
	}
	return items
}

func AIFeatureKey(name string) string {
	return "modules.ai.features." + strings.TrimSpace(name)
}

func aiFeatureBaseline(options RegistryOptions, name string) bool {
	if name == "assistant.global" && options.AIFeatures == nil {
		return options.AssistantGlobal
	}
	if options.AIFeatures != nil {
		if value, ok := options.AIFeatures[name]; ok {
			return value
		}
	}
	return appconfig.AIFeatureDefault(name)
}

func boolOption(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return *value
}

func booleanDefinitionWithDefault(key, category, label, description string, mode sohaapi.RuntimeConfigApplyMode, defaultValue, baseline bool) Definition {
	return Definition{
		Key: key, Category: category, Label: label, Description: description,
		ValueType: sohaapi.RuntimeConfigValueTypeBoolean, ApplyMode: mode,
		DefaultValue: defaultValue, BaselineValue: baseline,
		EnvironmentVariable: environmentKey(key), Editable: true,
	}
}

func durationRangeDefinition(key, category, label, description string, mode sohaapi.RuntimeConfigApplyMode, defaultValue, baseline, minimum, maximum time.Duration) Definition {
	if baseline <= 0 {
		baseline = defaultValue
	}
	return Definition{
		Key: key, Category: category, Label: label, Description: description,
		ValueType: sohaapi.RuntimeConfigValueTypeDuration, ApplyMode: mode,
		DefaultValue: defaultValue.String(), BaselineValue: baseline.String(),
		EnvironmentVariable: environmentKey(key), Editable: true,
		Validate: func(value any) error {
			duration, err := time.ParseDuration(fmt.Sprint(value))
			if err != nil || duration < minimum || (maximum > 0 && duration > maximum) {
				return fmt.Errorf("must be a duration between %s and %s", minimum, maximum)
			}
			return nil
		},
	}
}

func normalizeEnumBaseline(raw, fallback string) string {
	cleaned := strings.ToLower(strings.TrimSpace(raw))
	if cleaned == "" {
		return fallback
	}
	return cleaned
}

func normalizeEnumValue(allowed ...string) func(any) (any, error) {
	return func(value any) (any, error) {
		normalized := strings.ToLower(strings.TrimSpace(fmt.Sprint(value)))
		if !slices.Contains(allowed, normalized) {
			return nil, fmt.Errorf("must be one of: %s", strings.Join(allowed, ", "))
		}
		return normalized, nil
	}
}

func normalizeHostListBaseline(hosts []string) []string {
	out, err := sanitizeHostList(hosts)
	if err != nil {
		return []string{}
	}
	return out
}

func normalizeHostListValue(value any) (any, error) {
	items, ok := value.([]string)
	if !ok {
		return nil, fmt.Errorf("must be a string list")
	}
	return sanitizeHostList(items)
}

func sanitizeHostList(hosts []string) ([]string, error) {
	out := make([]string, 0, len(hosts))
	seen := make(map[string]struct{}, len(hosts))
	for _, raw := range hosts {
		host := strings.ToLower(strings.TrimSpace(raw))
		if host == "" {
			continue
		}
		if strings.Contains(host, "://") || strings.ContainsAny(host, "/?#\\") || strings.ContainsFunc(host, func(r rune) bool { return r <= ' ' || r == 127 }) {
			return nil, fmt.Errorf("allowed host %q must be a host or host:port without scheme or path", raw)
		}
		if _, duplicate := seen[host]; duplicate {
			continue
		}
		seen[host] = struct{}{}
		out = append(out, host)
	}
	return out, nil
}

func validateOptionalHTTPURL(value any) error {
	trimmed := strings.TrimSpace(fmt.Sprint(value))
	if trimmed == "" {
		return nil
	}
	return validateHTTPURL(trimmed)
}

func networkIntervalDefinition(key, label, description string) Definition {
	definition := integerDefinition(
		key, "内网工作台 · 设备通信", label, description, sohaapi.RuntimeConfigApplyModeHot,
		networkprotocol.DefaultRuntimeIntervalSeconds, networkprotocol.DefaultRuntimeIntervalSeconds,
		networkprotocol.MinRuntimeIntervalSeconds, networkprotocol.MaxRuntimeIntervalSeconds,
	)
	definition.EnvironmentVariable = ""
	return definition
}

func booleanDefinition(key, category, label string, mode sohaapi.RuntimeConfigApplyMode, baseline bool) Definition {
	return Definition{
		Key: key, Category: category, Label: label, ValueType: sohaapi.RuntimeConfigValueTypeBoolean,
		ApplyMode: mode, DefaultValue: baseline, BaselineValue: baseline,
		EnvironmentVariable: environmentKey(key), Editable: true,
	}
}

func booleanDefinitionWithDescription(key, category, label, description string, mode sohaapi.RuntimeConfigApplyMode, baseline bool) Definition {
	definition := booleanDefinition(key, category, label, mode, baseline)
	definition.Description = description
	return definition
}

func integerDefinition(key, category, label, description string, mode sohaapi.RuntimeConfigApplyMode, defaultValue, baseline, minimum, maximum int) Definition {
	if baseline <= 0 {
		baseline = defaultValue
	}
	return Definition{
		Key: key, Category: category, Label: label, Description: description,
		ValueType: sohaapi.RuntimeConfigValueTypeInteger, ApplyMode: mode,
		DefaultValue: int64(defaultValue), BaselineValue: int64(baseline),
		EnvironmentVariable: environmentKey(key), Editable: true,
		Validate: func(value any) error {
			integer, ok := value.(int64)
			if !ok || integer < int64(minimum) || integer > int64(maximum) {
				return fmt.Errorf("must be between %d and %d", minimum, maximum)
			}
			return nil
		},
	}
}

func durationDefinition(key, category, label, description string, mode sohaapi.RuntimeConfigApplyMode, defaultValue, baseline time.Duration) Definition {
	if baseline <= 0 {
		baseline = defaultValue
	}
	return Definition{
		Key: key, Category: category, Label: label, Description: description,
		ValueType: sohaapi.RuntimeConfigValueTypeDuration, ApplyMode: mode,
		DefaultValue: defaultValue.String(), BaselineValue: baseline.String(),
		EnvironmentVariable: environmentKey(key), Editable: true,
		Validate: func(value any) error {
			duration, err := time.ParseDuration(fmt.Sprint(value))
			if err != nil || duration <= 0 {
				return fmt.Errorf("must be a positive duration")
			}
			return nil
		},
	}
}

func stringDefinition(key, category, label, description string, mode sohaapi.RuntimeConfigApplyMode, defaultValue, baseline string, required bool) Definition {
	if strings.TrimSpace(baseline) == "" {
		baseline = defaultValue
	}
	definition := Definition{
		Key: key, Category: category, Label: label, Description: description,
		ValueType: sohaapi.RuntimeConfigValueTypeString, ApplyMode: mode,
		DefaultValue: defaultValue, BaselineValue: strings.TrimSpace(baseline),
		EnvironmentVariable: environmentKey(key), Editable: true,
	}
	if required {
		definition.Validate = func(value any) error {
			if strings.TrimSpace(fmt.Sprint(value)) == "" {
				return fmt.Errorf("must not be empty")
			}
			return nil
		}
	}
	return definition
}

func environmentKey(key string) string {
	return "SOHA_" + strings.ToUpper(strings.NewReplacer(".", "_", "-", "_").Replace(key))
}

func placeholderModuleDefinition(key, label string, baseline bool) Definition {
	definition := booleanDefinition(key, "模块", label, sohaapi.RuntimeConfigApplyModeRestart, baseline)
	definition.Description = "尚未接入运行时启停，修改后需重启 Soha"
	return definition
}

func (r *Registry) Definition(key string) (Definition, bool) {
	definition, ok := r.definitions[strings.TrimSpace(key)]
	return definition, ok
}

func (r *Registry) Definitions() []Definition {
	items := make([]Definition, 0, len(r.keys))
	for _, key := range r.keys {
		items = append(items, r.definitions[key])
	}
	return items
}

func (d Definition) lockedByEnvironment() bool {
	if d.EnvironmentVariable == "" {
		return false
	}
	_, ok := os.LookupEnv(d.EnvironmentVariable)
	return ok
}

func validateHTTPURL(value any) error {
	parsed, err := url.Parse(strings.TrimSpace(fmt.Sprint(value)))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return fmt.Errorf("must be an absolute http or https URL")
	}
	return nil
}

func firstValue(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

type Snapshot struct {
	Version          int64
	ActiveRevisionID string
	Overrides        map[string]any
	registry         *Registry
}

func (s Snapshot) Definition(key string) (Definition, bool) {
	if s.registry == nil {
		return Definition{}, false
	}
	return s.registry.Definition(key)
}

func (s Snapshot) Value(key string) (any, bool) {
	definition, ok := s.registry.Definition(key)
	if !ok {
		return nil, false
	}
	if definition.lockedByEnvironment() {
		return definition.BaselineValue, true
	}
	if value, exists := s.Overrides[key]; exists {
		return value, true
	}
	return definition.BaselineValue, true
}

func (s Snapshot) Bool(key string, fallback bool) bool {
	value, ok := s.Value(key)
	if !ok {
		return fallback
	}
	result, ok := value.(bool)
	if !ok {
		return fallback
	}
	return result
}

func (s Snapshot) String(key, fallback string) string {
	value, ok := s.Value(key)
	if !ok {
		return fallback
	}
	result, ok := value.(string)
	if !ok {
		return fallback
	}
	return result
}

func (s Snapshot) Int(key string, fallback int) int {
	value, ok := s.Value(key)
	if !ok {
		return fallback
	}
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	default:
		return fallback
	}
}

func (s Snapshot) Duration(key string, fallback time.Duration) time.Duration {
	value := s.String(key, "")
	duration, err := time.ParseDuration(value)
	if err != nil || duration <= 0 {
		return fallback
	}
	return duration
}

func (s Snapshot) StringSlice(key string, fallback []string) []string {
	raw, ok := s.Value(key)
	if !ok {
		return slices.Clone(fallback)
	}
	switch typed := raw.(type) {
	case []string:
		return slices.Clone(typed)
	case []any:
		out := make([]string, 0, len(typed))
		for _, entry := range typed {
			if text, ok := entry.(string); ok {
				out = append(out, text)
			}
		}
		return out
	default:
		return slices.Clone(fallback)
	}
}

func (s Snapshot) CLIAuthConfig(fallback appconfig.CLIAuth) appconfig.CLIAuth {
	defaults := fallback.WithDefaults()
	return appconfig.CLIAuth{
		Enabled:            s.Bool(KeyAuthCLIEnabled, defaults.Enabled),
		PublicURL:          s.String(KeyAuthCLIPublicURL, defaults.PublicURL),
		DeviceTTL:          s.Duration(KeyAuthCLIDeviceTTL, defaults.DeviceTTL),
		PollInterval:       s.Duration(KeyAuthCLIPollInterval, defaults.PollInterval),
		AccessTTL:          s.Duration(KeyAuthCLIAccessTTL, defaults.AccessTTL),
		IdleTTL:            s.Duration(KeyAuthCLIIdleTTL, defaults.IdleTTL),
		AbsoluteTTL:        s.Duration(KeyAuthCLIAbsoluteTTL, defaults.AbsoluteTTL),
		CreateLimit:        s.Int(KeyAuthCLICreateLimit, defaults.CreateLimit),
		SourcePendingLimit: s.Int(KeyAuthCLISourcePendingLimit, defaults.SourcePendingLimit),
		ActiveGrantLimit:   s.Int(KeyAuthCLIActiveGrantLimit, defaults.ActiveGrantLimit),
		SourceAttemptLimit: s.Int(KeyAuthCLISourceAttemptLimit, defaults.SourceAttemptLimit),
		UserAttemptLimit:   s.Int(KeyAuthCLIUserAttemptLimit, defaults.UserAttemptLimit),
	}.WithDefaults()
}

func (s Snapshot) ModuleEnabled(id string) bool {
	switch strings.TrimSpace(id) {
	case "home":
		return s.Bool(KeyModuleHome, true)
	case "platform":
		return true
	case "compute":
		return s.Bool(KeyModuleVirtualization, false) || s.Bool(KeyModuleDocker, false)
	case "ai":
		return s.Bool(KeyModuleAI, false)
	case "monitoring":
		return s.Bool(KeyModuleMonitoring, false)
	case "virtualization":
		return s.Bool(KeyModuleVirtualization, false)
	case "docker":
		return s.Bool(KeyModuleDocker, false)
	case "delivery":
		return s.Bool(KeyModuleDelivery, false)
	case "security":
		return s.Bool(KeyModuleSecurity, false)
	case "asset":
		return s.Bool(KeyModuleAsset, false) || s.Bool(KeyModuleCMDB, false)
	case "cmdb":
		return s.Bool(KeyModuleCMDB, false)
	case "aiGateway", "ai-gateway", "ai_gateway":
		return s.Bool(KeyModuleAIGateway, false)
	default:
		return true
	}
}

func (s Snapshot) FeatureEnabled(moduleID, feature string) bool {
	if strings.TrimSpace(moduleID) != "ai" {
		return false
	}
	return s.Bool(KeyModuleAI, false) && s.Bool(AIFeatureKey(feature), false)
}

type snapshotPointer struct {
	value atomic.Pointer[Snapshot]
}

func (p *snapshotPointer) Load() Snapshot {
	value := p.value.Load()
	if value == nil {
		return Snapshot{}
	}
	return *value
}

func (p *snapshotPointer) Store(snapshot Snapshot) {
	snapshot.Overrides = cloneValues(snapshot.Overrides)
	p.value.Store(&snapshot)
}

func cloneValues(source map[string]any) map[string]any {
	out := make(map[string]any, len(source))
	for key, value := range source {
		out[key] = value
	}
	return out
}
