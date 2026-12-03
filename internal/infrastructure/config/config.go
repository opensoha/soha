package config

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-viper/mapstructure/v2"
	"github.com/opensoha/soha/internal/platform/appconfig"
	"github.com/opensoha/soha/internal/platform/keyring"
	"github.com/spf13/viper"
	"go.uber.org/zap/zapcore"
)

const (
	defaultDevPrincipalUserID  = "67d90df8-9de4-4a7b-b3f8-86cd36f899e2"
	defaultSystemSecret        = "soha-123456789012345678901234567890"
	DefaultMarketplaceURL      = "https://marketplace.opensoha.com/marketplace/repositories.json"
	LegacyMarketplaceURL       = "https://marketplace.opensoha.com/marketplace/index.json"
	LegacyPagesMarketplaceURL  = "https://opensoha.github.io/soha-marketplace/marketplace/index.json"
	DefaultMarketplaceSourceID = "opensoha-official"
	jwtKeyID                   = "config-jwt-v1"
	runnerKeyID                = "config-runner-v1"
	webhookKeyID               = "config-webhook-v1"
	encryptionKeyID            = "config-credential-v1"
)

type Config struct {
	EndpointOnboarding EndpointOnboardingConfig `mapstructure:"endpoint_onboarding"`
	DSHRuntime         DSHRuntimeConfig         `mapstructure:"dsh_runtime"`
	Hindsight          HindsightConfig          `mapstructure:"hindsight"`
	App                AppConfig                `mapstructure:"app"`
	HTTP               HTTPConfig               `mapstructure:"http"`
	Logger             LoggerConfig             `mapstructure:"logger"`
	Runtime            RuntimeConfig            `mapstructure:"runtime"`
	Database           DatabaseConfig           `mapstructure:"database"`
	Auth               AuthConfig               `mapstructure:"auth"`
	Monitoring         MonitoringConfig         `mapstructure:"monitoring"`
	Swagger            SwaggerConfig            `mapstructure:"swagger"`
	MCP                MCPConfig                `mapstructure:"mcp"`
	AIGateway          AIGatewayConfig          `mapstructure:"ai_gateway"`
	Plugins            PluginsConfig            `mapstructure:"plugins"`
	LegacySoftware     LegacySoftwareConfig     `mapstructure:"software"`
	Modules            ModulesConfig            `mapstructure:"modules"`
	Assets             AssetsConfig             `mapstructure:"assets"`
	Security           SecurityConfig           `mapstructure:"security"`
	Bootstrap          BootstrapConfig          `mapstructure:"bootstrap"`
	Kubernetes         KubernetesConfig         `mapstructure:"kubernetes"`
	NetworkIngestQuery NetworkIngestQueryConfig `mapstructure:"network_ingest_query"`
	PersonalGuest      PersonalGuestConfig      `mapstructure:"personal_guest"`
}

type AppConfig struct {
	Name string `mapstructure:"name"`
}

type HTTPConfig struct {
	Addr               string        `mapstructure:"addr"`
	AccessURL          string        `mapstructure:"access_url"`
	ReadTimeout        time.Duration `mapstructure:"read_timeout"`
	WriteTimeout       time.Duration `mapstructure:"write_timeout"`
	IdleTimeout        time.Duration `mapstructure:"idle_timeout"`
	MaxHeaderBytes     int           `mapstructure:"max_header_bytes"`
	BasePath           string        `mapstructure:"base_path"`
	CORSAllowedOrigins []string      `mapstructure:"cors_allowed_origins"`
	TrustedProxies     []string      `mapstructure:"trusted_proxies"`
}

type NetworkIngestQueryConfig struct {
	URL              string        `mapstructure:"url"`
	CAFile           string        `mapstructure:"ca_file"`
	CertFile         string        `mapstructure:"cert_file"`
	KeyFile          string        `mapstructure:"key_file"`
	ServerName       string        `mapstructure:"server_name"`
	Timeout          time.Duration `mapstructure:"timeout"`
	MaxResponseBytes int64         `mapstructure:"max_response_bytes"`
}

func (c NetworkIngestQueryConfig) Configured() bool { return strings.TrimSpace(c.URL) != "" }

func (c NetworkIngestQueryConfig) Validate() error {
	values := []string{c.URL, c.CAFile, c.CertFile, c.KeyFile, c.ServerName}
	configured := 0
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			configured++
		}
	}
	if configured == 0 {
		return nil
	}
	if configured != len(values) {
		return fmt.Errorf("network_ingest_query URL, TLS files, and server name must be configured together")
	}
	parsed, err := url.Parse(c.URL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Path != "" && parsed.Path != "/" {
		return fmt.Errorf("network_ingest_query.url must be an HTTPS origin")
	}
	for _, value := range values {
		if strings.TrimSpace(value) != value || strings.ContainsRune(value, '\x00') {
			return fmt.Errorf("network_ingest_query values must not contain surrounding whitespace or NUL")
		}
	}
	if c.Timeout <= 0 || c.Timeout > 30*time.Second || c.MaxResponseBytes < 1024 || c.MaxResponseBytes > 4<<20 {
		return fmt.Errorf("network_ingest_query timeout or response limit is invalid")
	}
	return nil
}

type LoggerConfig struct {
	Level  string `mapstructure:"level"`
	Format string `mapstructure:"format"`
}

type RuntimeConfig struct {
	RadiusSlots                   []RadiusRuntimeSlotConfig      `mapstructure:"radius_slots"`
	RadiusRuntimeExecutors        []RadiusRuntimeExecutorConfig  `mapstructure:"radius_runtime_executors"`
	ProxyProbeProfiles            []ProxyProbeProfileConfig      `mapstructure:"proxy_probe_profiles"`
	ProxySlots                    []ProxyRuntimeSlotConfig       `mapstructure:"proxy_slots"`
	ProxyRuntimeExecutors         []ProxyRuntimeExecutorConfig   `mapstructure:"proxy_runtime_executors"`
	OutpostSlots                  []OutpostRuntimeSlotConfig     `mapstructure:"outpost_slots"`
	OutpostRuntimeExecutors       []OutpostRuntimeExecutorConfig `mapstructure:"outpost_runtime_executors"`
	WorkflowWorkers               int                            `mapstructure:"workflow_workers"`
	WorkflowQueueSize             int                            `mapstructure:"workflow_queue_size"`
	WorkflowNodeParallelism       int                            `mapstructure:"workflow_node_parallelism"`
	ClusterSyncParallelism        int                            `mapstructure:"cluster_sync_parallelism"`
	CopilotInspectionParallelism  int                            `mapstructure:"copilot_inspection_parallelism"`
	AlertUpsertBatchSize          int                            `mapstructure:"alert_upsert_batch_size"`
	VirtualizationStartupSync     bool                           `mapstructure:"virtualization_startup_sync_enabled"`
	VirtualizationWorkerInterval  time.Duration                  `mapstructure:"virtualization_worker_interval"`
	VirtualizationSyncConcurrency int                            `mapstructure:"virtualization_sync_concurrency"`
	ExecutionRunnerToken          string                         `mapstructure:"execution_runner_token"`
	ExecutionRunnerKeys           keyring.Ring                   `mapstructure:"-"`
	ExecutionJobClusterID         string                         `mapstructure:"execution_job_cluster_id"`
	BuildpacksRunnerEndpoint      string                         `mapstructure:"buildpacks_runner_endpoint"`
	ExecutionJobNamespace         string                         `mapstructure:"execution_job_namespace"`
	ExecutionJobImage             string                         `mapstructure:"execution_job_image"`
	ExecutionJobGitImage          string                         `mapstructure:"execution_job_git_image"`
	ExecutionJobTTLSeconds        int                            `mapstructure:"execution_job_ttl_seconds"`
}

type DatabaseConfig struct {
	Driver          string        `mapstructure:"driver"`
	Host            string        `mapstructure:"host"`
	Port            int           `mapstructure:"port"`
	Name            string        `mapstructure:"name"`
	User            string        `mapstructure:"user"`
	Password        string        `mapstructure:"password"`
	SSLMode         string        `mapstructure:"sslmode"`
	MaxOpenConns    int           `mapstructure:"max_open_conns"`
	MaxIdleConns    int           `mapstructure:"max_idle_conns"`
	ConnMaxLifetime time.Duration `mapstructure:"conn_max_lifetime"`
	AutoMigrate     bool          `mapstructure:"auto_migrate"`
	MigrationPath   string        `mapstructure:"migration_path"`
	MigrationFile   string        `mapstructure:"migration_file"`
}

type AuthConfig = appconfig.Auth

type LoginVerificationConfig = appconfig.LoginVerification

type DevPrincipalConfig = appconfig.DevPrincipal

type JWTConfig = appconfig.JWT

type OIDCConfig = appconfig.OIDC

type MonitoringConfig = appconfig.Monitoring

type SwaggerConfig struct {
	Enabled bool   `mapstructure:"enabled"`
	Path    string `mapstructure:"path"`
}

type MCPConfig struct {
	Enabled        bool          `mapstructure:"enabled"`
	DefaultTimeout time.Duration `mapstructure:"default_timeout"`
}

type AIGatewayConfig struct {
	RateLimit          AIGatewayRateLimitConfig          `mapstructure:"rate_limit"`
	Relay              AIGatewayRelayConfig              `mapstructure:"relay"`
	ConnectorRuntime   AIGatewayConnectorRuntimeConfig   `mapstructure:"connector_runtime"`
	ConnectorRuntimes  []AIGatewayConnectorRuntimeConfig `mapstructure:"connector_runtimes"`
	ConnectorEventSink AIGatewayConnectorEventSinkConfig `mapstructure:"connector_event_sink"`
	FeishuMesh         AIGatewayFeishuMeshConfig         `mapstructure:"feishu_mesh"`
}

type AIGatewayRelayConfig struct {
	Enabled                     bool          `mapstructure:"enabled"`
	DefaultTimeout              time.Duration `mapstructure:"default_timeout"`
	StreamTimeout               time.Duration `mapstructure:"stream_timeout"`
	FirstByteTimeout            time.Duration `mapstructure:"first_byte_timeout"`
	StreamIdleTimeout           time.Duration `mapstructure:"stream_idle_timeout"`
	HealthCheckEnabled          bool          `mapstructure:"health_check_enabled"`
	HealthCheckInterval         time.Duration `mapstructure:"health_check_interval"`
	MaxRequestBodyMB            int           `mapstructure:"max_request_body_mb"`
	AllowInsecureUpstreamHTTP   bool          `mapstructure:"allow_insecure_upstream_http"`
	AllowPrivateUpstreamHosts   bool          `mapstructure:"allow_private_upstream_hosts"`
	IncludeUsageForOpenAIStream bool          `mapstructure:"include_usage_for_openai_stream"`
}

type AIGatewayRateLimitConfig struct {
	Backend string                        `mapstructure:"backend"`
	Redis   AIGatewayRateLimitRedisConfig `mapstructure:"redis"`
}

type AIGatewayRateLimitRedisConfig struct {
	Addr      string        `mapstructure:"addr"`
	Username  string        `mapstructure:"username"`
	Password  string        `mapstructure:"password"`
	DB        int           `mapstructure:"db"`
	TLS       bool          `mapstructure:"tls"`
	KeyPrefix string        `mapstructure:"key_prefix"`
	Timeout   time.Duration `mapstructure:"timeout"`
}

type AIGatewayConnectorRuntimeConfig struct {
	Endpoint    string `mapstructure:"endpoint"`
	Token       string `mapstructure:"token"`
	PluginID    string `mapstructure:"plugin_id"`
	ConnectorID string `mapstructure:"connector_id"`
}

// AIGatewayFeishuMeshConfig binds the private channel to one app and directory.
type AIGatewayFeishuMeshConfig struct {
	Enabled      bool   `mapstructure:"enabled"`
	AppID        string `mapstructure:"app_id"`
	TenantKey    string `mapstructure:"tenant_key"`
	BotOpenID    string `mapstructure:"bot_open_id"`
	ConnectionID string `mapstructure:"connection_id"`
	Endpoint     string `mapstructure:"endpoint"`
	IngressToken string `mapstructure:"ingress_token"`
	RuntimeToken string `mapstructure:"runtime_token"`
}

type AIGatewayConnectorEventSinkConfig struct {
	Token string `mapstructure:"token"`
}

type PluginsConfig struct {
	Marketplace PluginMarketplaceConfig `mapstructure:"marketplace"`
	Companion   PluginCompanionConfig   `mapstructure:"companion"`
	Repository  PluginRepositoryConfig  `mapstructure:"repository"`
	Storage     PluginStorageConfig     `mapstructure:"storage"`
	Executable  PluginExecutableConfig  `mapstructure:"executable"`
}

type PluginExecutableConfig struct {
	PackageRoot          string                               `mapstructure:"package_root"`
	RuntimeRoot          string                               `mapstructure:"runtime_root"`
	StorageAccounts      map[string][]PluginExecutableAccount `mapstructure:"-"`
	TrustedPublisherKeys map[string]string                    `mapstructure:"-"`
}

type PluginExecutableAccount struct {
	UID uint32 `mapstructure:"uid"`
	GID uint32 `mapstructure:"gid"`
}

type PluginStorageConfig struct {
	PackageRoot string                      `mapstructure:"package_root"`
	RuntimeRoot string                      `mapstructure:"runtime_root"`
	Drivers     []PluginStorageDriverConfig `mapstructure:"drivers"`
}

type PluginStorageDriverConfig struct {
	PluginID      string `mapstructure:"plugin_id"`
	Version       string `mapstructure:"version"`
	Repository    string `mapstructure:"repository"`
	Commit        string `mapstructure:"commit"`
	PublicKeyPath string `mapstructure:"public_key_path"`
	UID           uint32 `mapstructure:"uid"`
	GID           uint32 `mapstructure:"gid"`
}

type PluginRepositoryConfig struct {
	GitHubToken       string   `mapstructure:"github_token"`
	GiteaToken        string   `mapstructure:"gitea_token"`
	GitLabToken       string   `mapstructure:"gitlab_token"`
	AllowedHosts      []string `mapstructure:"allowed_hosts"`
	PreviewSigningKey string   `mapstructure:"preview_signing_key"`
}

type PluginCompanionConfig struct {
	StorageDir        string            `mapstructure:"storage_dir"`
	MaxPackageBytes   int64             `mapstructure:"max_package_bytes"`
	AllowLive2D       bool              `mapstructure:"allow_live2d"`
	RequireSignature  bool              `mapstructure:"require_signature"`
	TrustedPublicKeys map[string]string `mapstructure:"trusted_public_keys"`
}

func (c PluginCompanionConfig) TrustedKeys() (map[string]ed25519.PublicKey, error) {
	keys := make(map[string]ed25519.PublicKey, len(c.TrustedPublicKeys))
	for keyID, encoded := range c.TrustedPublicKeys {
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
		if err != nil {
			raw, err = base64.RawStdEncoding.DecodeString(strings.TrimSpace(encoded))
		}
		if err != nil || len(raw) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("plugins.companion.trusted_public_keys.%s must be a base64-encoded Ed25519 public key", keyID)
		}
		keys[keyID] = ed25519.PublicKey(append([]byte(nil), raw...))
	}
	return keys, nil
}

type PluginMarketplaceConfig struct {
	URL      string                    `mapstructure:"url"`
	SourceID string                    `mapstructure:"source_id"`
	Sources  []PluginMarketplaceSource `mapstructure:"sources"`
}

type PluginMarketplaceSource struct {
	ID  string `mapstructure:"id"`
	URL string `mapstructure:"url"`
}

// LegacySoftwareConfig is read only to prevent an object-storage cutover from
// silently hiding packages stored at a former custom filesystem path.
type LegacySoftwareConfig struct {
	StorageDir string `mapstructure:"storage_dir"`
}

func (c AIGatewayConfig) ConnectorRuntimeConfigs() []AIGatewayConnectorRuntimeConfig {
	out := make([]AIGatewayConnectorRuntimeConfig, 0, 1+len(c.ConnectorRuntimes))
	if strings.TrimSpace(c.ConnectorRuntime.Endpoint) != "" {
		out = append(out, c.ConnectorRuntime.normalized())
	}
	for _, runtime := range c.ConnectorRuntimes {
		if strings.TrimSpace(runtime.Endpoint) == "" {
			continue
		}
		out = append(out, runtime.normalized())
	}
	return out
}

func (c AIGatewayConnectorRuntimeConfig) normalized() AIGatewayConnectorRuntimeConfig {
	return AIGatewayConnectorRuntimeConfig{
		Endpoint:    strings.TrimSpace(c.Endpoint),
		Token:       strings.TrimSpace(c.Token),
		PluginID:    strings.TrimSpace(c.PluginID),
		ConnectorID: strings.TrimSpace(c.ConnectorID),
	}
}

type ModuleToggleConfig = appconfig.ModuleToggle

type ModulesConfig = appconfig.Modules

type AssetsConfig struct {
	Web  WebAssetsConfig  `mapstructure:"web"`
	Docs DocsAssetsConfig `mapstructure:"docs"`
}

type WebAssetsConfig struct {
	Mode     string `mapstructure:"mode"`
	Dir      string `mapstructure:"dir"`
	ProxyURL string `mapstructure:"proxy_url"`
}

type DocsAssetsConfig struct {
	Mode        string `mapstructure:"mode"`
	Dir         string `mapstructure:"dir"`
	ProxyURL    string `mapstructure:"proxy_url"`
	ExternalURL string `mapstructure:"external_url"`
}

type SecurityConfig struct {
	ProtectedDurableStorage  bool           `mapstructure:"protected_durable_storage"`
	DockerRuntimeIdentityV1  bool           `mapstructure:"docker_runtime_identity_v1"`
	CredentialEncryptionKey  string         `mapstructure:"credential_encryption_key"`
	CredentialEncryptionKeys keyring.Ring   `mapstructure:"-"`
	SecretProvider           string         `mapstructure:"secret_provider"`
	VaultKV2                 VaultKV2Config `mapstructure:"vault_kv2"`
	WebAuthnRPID             string         `mapstructure:"webauthn_rp_id"`
	WebAuthnOrigins          []string       `mapstructure:"webauthn_origins"`
	OutpostSigningKeyID      string         `mapstructure:"outpost_signing_key_id"`
	OutpostSigningPrivateKey string         `mapstructure:"outpost_signing_private_key"`
}

type VaultKV2Config struct {
	Address          string        `mapstructure:"address"`
	Token            string        `mapstructure:"token"`
	Namespace        string        `mapstructure:"namespace"`
	Timeout          time.Duration `mapstructure:"timeout"`
	MaxResponseBytes int64         `mapstructure:"max_response_bytes"`
}

type BootstrapConfig struct {
	SeedDefaults bool `mapstructure:"seed_defaults"`
}

const (
	KubernetesReadCacheInformer = "informer"
	KubernetesReadCacheLive     = "live"
)

type KubernetesConfig struct {
	Clusters      []ClusterConfig `mapstructure:"clusters"`
	ReadCacheMode string          `mapstructure:"read_cache_mode"`
}

type ClusterConfig = appconfig.Cluster

func Load() (Config, error) {
	v := newConfigViper("SOHA", "SOHA_CONFIG_FILE", "config", "configs", ".")
	setDefaults(v)
	if err := v.BindEnv("kubernetes.read_cache_mode", "SOHA_K8S_READ_CACHE_MODE"); err != nil {
		return Config{}, err
	}
	if err := readConfig(v); err != nil {
		return Config{}, err
	}

	var cfg Config
	if err := v.Unmarshal(&cfg, viper.DecodeHook(mapstructure.ComposeDecodeHookFunc(
		mapstructure.StringToTimeDurationHookFunc(),
	))); err != nil {
		return Config{}, fmt.Errorf("unmarshal config: %w", err)
	}

	// Decode these maps as values so Viper does not split dots in plugin IDs
	// and repository URLs into nested configuration keys.
	if err := v.UnmarshalKey("plugins.executable.storage_accounts", &cfg.Plugins.Executable.StorageAccounts); err != nil {
		return Config{}, fmt.Errorf("decode executable storage accounts: %w", err)
	}
	if err := v.UnmarshalKey("plugins.executable.trusted_publisher_keys", &cfg.Plugins.Executable.TrustedPublisherKeys); err != nil {
		return Config{}, fmt.Errorf("decode executable trusted publisher keys: %w", err)
	}
	// Enterprise intranet allowlists are commonly supplied as one comma-separated
	// environment value; YAML lists continue to work through the normal decode.
	if raw, ok := os.LookupEnv("SOHA_PLUGINS_REPOSITORY_ALLOWED_HOSTS"); ok && strings.TrimSpace(raw) != "" {
		cfg.Plugins.Repository.AllowedHosts = splitPluginRepositoryAllowedHosts(raw)
	}

	cfg.expandEnv()
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	if err := cfg.initializeRuntimeKeyrings(); err != nil {
		return Config{}, fmt.Errorf("initialize configured keyrings: %w", err)
	}
	return cfg, nil
}

func newConfigViper(envPrefix, configFileEnv, configName string, configPaths ...string) *viper.Viper {
	v := viper.New()
	v.SetConfigType("yaml")
	v.SetEnvPrefix(envPrefix)
	v.SetEnvKeyReplacer(stringsReplacer())

	configFile := strings.TrimSpace(os.Getenv(configFileEnv))
	if configFile != "" {
		v.SetConfigFile(configFile)
		return v
	}

	v.SetConfigName(configName)
	for _, path := range configPaths {
		if strings.TrimSpace(path) == "" {
			continue
		}
		v.AddConfigPath(path)
	}
	return v
}

func readConfig(v *viper.Viper) error {
	if err := v.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			return fmt.Errorf("read config file: %w", err)
		}
	}
	v.AutomaticEnv()
	return nil
}

func (c *Config) expandEnv() {
	c.EndpointOnboarding.expandEnv()
	c.Database.Password = os.ExpandEnv(c.Database.Password)
	c.Database.MigrationFile = os.ExpandEnv(c.Database.MigrationFile)
	c.Runtime.ExecutionRunnerToken = os.ExpandEnv(c.Runtime.ExecutionRunnerToken)
	c.Auth.DevPrincipal.Password = os.ExpandEnv(c.Auth.DevPrincipal.Password)
	c.Auth.JWT.Secret = os.ExpandEnv(c.Auth.JWT.Secret)
	c.Auth.OIDC.ClientSecret = os.ExpandEnv(c.Auth.OIDC.ClientSecret)
	c.Monitoring.WebhookToken = os.ExpandEnv(c.Monitoring.WebhookToken)
	c.Monitoring.PrometheusBearerToken = os.ExpandEnv(c.Monitoring.PrometheusBearerToken)
	c.AIGateway.RateLimit.Redis.Password = os.ExpandEnv(c.AIGateway.RateLimit.Redis.Password)
	c.AIGateway.ConnectorRuntime.expandEnv()
	for i := range c.AIGateway.ConnectorRuntimes {
		c.AIGateway.ConnectorRuntimes[i].expandEnv()
	}
	c.AIGateway.ConnectorEventSink.Token = os.ExpandEnv(c.AIGateway.ConnectorEventSink.Token)
	c.AIGateway.FeishuMesh.IngressToken = os.ExpandEnv(c.AIGateway.FeishuMesh.IngressToken)
	c.AIGateway.FeishuMesh.RuntimeToken = os.ExpandEnv(c.AIGateway.FeishuMesh.RuntimeToken)
	c.Plugins.Marketplace.URL = os.ExpandEnv(c.Plugins.Marketplace.URL)
	for i := range c.Plugins.Marketplace.Sources {
		c.Plugins.Marketplace.Sources[i].URL = os.ExpandEnv(c.Plugins.Marketplace.Sources[i].URL)
	}
	c.Plugins.Companion.StorageDir = os.ExpandEnv(c.Plugins.Companion.StorageDir)
	c.Plugins.Repository.GitHubToken = os.ExpandEnv(c.Plugins.Repository.GitHubToken)
	c.Plugins.Repository.GiteaToken = os.ExpandEnv(c.Plugins.Repository.GiteaToken)
	c.Plugins.Repository.GitLabToken = os.ExpandEnv(c.Plugins.Repository.GitLabToken)
	c.Plugins.Repository.PreviewSigningKey = os.ExpandEnv(c.Plugins.Repository.PreviewSigningKey)
	for keyID, encoded := range c.Plugins.Companion.TrustedPublicKeys {
		c.Plugins.Companion.TrustedPublicKeys[keyID] = os.ExpandEnv(encoded)
	}
	c.Security.CredentialEncryptionKey = os.ExpandEnv(c.Security.CredentialEncryptionKey)
	c.Security.VaultKV2.Address = os.ExpandEnv(c.Security.VaultKV2.Address)
	c.Security.VaultKV2.Token = os.ExpandEnv(c.Security.VaultKV2.Token)
	c.Security.VaultKV2.Namespace = os.ExpandEnv(c.Security.VaultKV2.Namespace)
	c.Security.OutpostSigningKeyID = os.ExpandEnv(c.Security.OutpostSigningKeyID)
	c.Security.OutpostSigningPrivateKey = os.ExpandEnv(c.Security.OutpostSigningPrivateKey)
	c.NetworkIngestQuery.URL = os.ExpandEnv(c.NetworkIngestQuery.URL)
	c.NetworkIngestQuery.CAFile = os.ExpandEnv(c.NetworkIngestQuery.CAFile)
	c.NetworkIngestQuery.CertFile = os.ExpandEnv(c.NetworkIngestQuery.CertFile)
	c.NetworkIngestQuery.KeyFile = os.ExpandEnv(c.NetworkIngestQuery.KeyFile)
	c.NetworkIngestQuery.ServerName = os.ExpandEnv(c.NetworkIngestQuery.ServerName)
	c.PersonalGuest.Addr = os.ExpandEnv(c.PersonalGuest.Addr)
	c.PersonalGuest.TLS.CertFile = os.ExpandEnv(c.PersonalGuest.TLS.CertFile)
	c.PersonalGuest.TLS.KeyFile = os.ExpandEnv(c.PersonalGuest.TLS.KeyFile)
	c.PersonalGuest.TLS.ClientCAFile = os.ExpandEnv(c.PersonalGuest.TLS.ClientCAFile)
	c.PersonalGuest.Endpoint = os.ExpandEnv(c.PersonalGuest.Endpoint)
	c.PersonalGuest.IssuerKeyFile = os.ExpandEnv(c.PersonalGuest.IssuerKeyFile)
	for i := range c.Kubernetes.Clusters {
		c.Kubernetes.Clusters[i].Kubeconfig = os.ExpandEnv(c.Kubernetes.Clusters[i].Kubeconfig)
		c.Kubernetes.Clusters[i].KubeconfigData = os.ExpandEnv(c.Kubernetes.Clusters[i].KubeconfigData)
		c.Kubernetes.Clusters[i].PrometheusBearerToken = os.ExpandEnv(c.Kubernetes.Clusters[i].PrometheusBearerToken)
	}
}

func (c *AIGatewayConnectorRuntimeConfig) expandEnv() {
	c.Endpoint = os.ExpandEnv(c.Endpoint)
	c.Token = os.ExpandEnv(c.Token)
	c.PluginID = os.ExpandEnv(c.PluginID)
	c.ConnectorID = os.ExpandEnv(c.ConnectorID)
}

func (c Config) Validate() error {
	switch c.Kubernetes.ReadCacheMode {
	case "", KubernetesReadCacheInformer, KubernetesReadCacheLive:
	default:
		return fmt.Errorf("kubernetes.read_cache_mode must be %s or %s", KubernetesReadCacheInformer, KubernetesReadCacheLive)
	}
	if err := c.Auth.CLI.Validate(); err != nil {
		return fmt.Errorf("auth.cli: %w", err)
	}
	problems := c.staticProblems()
	if len(problems) > 0 {
		return fmt.Errorf("config validation failed: %s", strings.Join(problems, "; "))
	}
	return nil
}

func (c Config) staticProblems() []string {
	problems := make([]string, 0)
	problems = append(problems, c.DSHRuntime.problems()...)
	problems = append(problems, c.Hindsight.problems()...)
	var logLevel zapcore.Level
	if err := logLevel.UnmarshalText([]byte(strings.ToLower(strings.TrimSpace(c.Logger.Level)))); err != nil {
		problems = append(problems, fmt.Sprintf("logger.level %q is invalid", c.Logger.Level))
	}
	switch strings.ToLower(strings.TrimSpace(c.Logger.Format)) {
	case "console", "json":
	default:
		problems = append(problems, fmt.Sprintf("logger.format %q must be console or json", c.Logger.Format))
	}
	if c.Auth.EnableDevAuth {
		problems = append(problems, "auth.enable_dev_auth must be false")
	}
	for _, proxy := range c.HTTP.TrustedProxies {
		if !validTrustedProxy(proxy) {
			problems = append(problems, fmt.Sprintf("http.trusted_proxies contains invalid IP or CIDR %q", proxy))
		}
	}
	for _, item := range c.systemSecrets() {
		problems = appendSecretProblem(problems, item.name, item.value, true, 32)
		if strings.TrimSpace(item.value) != item.value {
			problems = append(problems, fmt.Sprintf("%s must not have leading or trailing whitespace", item.name))
		}
	}
	problems = append(problems, validateWebAuthnConfig(c.Security)...)
	problems = append(problems, validateSecretProvider(c.Security)...)
	problems = append(problems, validateCompanionConfig(c.Plugins.Companion)...)
	if key := c.Plugins.Repository.PreviewSigningKey; key != "" && len(key) < 32 {
		problems = append(problems, "plugins.repository.preview_signing_key must contain at least 32 bytes")
	}
	problems = append(problems, validatePluginRepositoryConfig(c.Plugins.Repository)...)
	problems = append(problems, validateOutpostRuntimeConfig(c.Runtime)...)
	problems = append(problems, validateProxyRuntimeConfig(c.Runtime)...)
	problems = append(problems, validateRadiusRuntimeConfig(c.Runtime)...)
	if err := c.EndpointOnboarding.Validate(); err != nil {
		problems = append(problems, err.Error())
	}
	if err := c.NetworkIngestQuery.Validate(); err != nil {
		problems = append(problems, err.Error())
	}
	if err := c.PersonalGuest.Validate(); err != nil {
		problems = append(problems, err.Error())
	}
	if _, _, err := c.Security.OutpostSigningKey(); err != nil {
		problems = append(problems, err.Error())
	}
	problems = append(problems, validateSharedConfigProblems(c)...)
	return problems
}

func splitPluginRepositoryAllowedHosts(raw string) []string {
	hosts := make([]string, 0, 4)
	for _, host := range strings.Split(raw, ",") {
		if host = strings.TrimSpace(host); host != "" {
			hosts = append(hosts, host)
		}
	}
	return hosts
}

func validatePluginRepositoryConfig(repository PluginRepositoryConfig) []string {
	problems := []string{}
	for _, raw := range repository.AllowedHosts {
		host := strings.TrimSpace(raw)
		if host == "" || strings.ContainsAny(host, "/?#@") || strings.Contains(host, "://") {
			problems = append(problems, fmt.Sprintf("plugins.repository.allowed_hosts contains invalid host %q", raw))
			continue
		}
		if strings.Contains(host, ":") {
			if _, port, err := net.SplitHostPort(host); err != nil {
				if ip := net.ParseIP(host); ip == nil || ip.To4() != nil {
					problems = append(problems, fmt.Sprintf("plugins.repository.allowed_hosts contains invalid host %q", raw))
				}
				continue
			} else if port == "" {
				problems = append(problems, fmt.Sprintf("plugins.repository.allowed_hosts contains invalid host %q", raw))
			}
		}
	}
	return problems
}

func (c Config) DefaultSystemSecretKeys() []string {
	keys := make([]string, 0, 4)
	for _, item := range c.systemSecrets() {
		if item.value == defaultSystemSecret {
			keys = append(keys, item.name)
		}
	}
	return keys
}

func (c Config) systemSecrets() []struct {
	name  string
	value string
} {
	return []struct {
		name  string
		value string
	}{
		{name: "auth.jwt.secret", value: c.Auth.JWT.Secret},
		{name: "runtime.execution_runner_token", value: c.Runtime.ExecutionRunnerToken},
		{name: "monitoring.webhook_token", value: c.Monitoring.WebhookToken},
		{name: "security.credential_encryption_key", value: c.Security.CredentialEncryptionKey},
	}
}

func validateCompanionConfig(config PluginCompanionConfig) []string {
	if config.StorageDir == "" && config.MaxPackageBytes == 0 && !config.AllowLive2D && !config.RequireSignature && len(config.TrustedPublicKeys) == 0 {
		return nil
	}
	problems := []string{}
	if value := strings.TrimSpace(config.StorageDir); value == "" || value != config.StorageDir || strings.ContainsRune(value, '\x00') {
		problems = append(problems, "plugins.companion.storage_dir must be a non-empty path without surrounding whitespace")
	}
	if config.MaxPackageBytes < 1<<20 || config.MaxPackageBytes > 256<<20 {
		problems = append(problems, "plugins.companion.max_package_bytes must be between 1048576 and 268435456")
	}
	for keyID, encoded := range config.TrustedPublicKeys {
		if !validCompanionKeyID(keyID) {
			problems = append(problems, "plugins.companion.trusted_public_keys contains an invalid key id")
			continue
		}
		if !validCompanionPublicKey(encoded) {
			problems = append(problems, fmt.Sprintf("plugins.companion.trusted_public_keys.%s must be a base64-encoded Ed25519 public key", keyID))
		}
	}
	if config.RequireSignature && len(config.TrustedPublicKeys) == 0 {
		problems = append(problems, "plugins.companion.require_signature requires at least one trusted public key")
	}
	return problems
}

func validCompanionKeyID(keyID string) bool {
	trimmed := strings.TrimSpace(keyID)
	return trimmed != "" && trimmed == keyID && len(keyID) <= 128 && !strings.ContainsAny(keyID, " \t\r\n")
}

func validCompanionPublicKey(encoded string) bool {
	value := strings.TrimSpace(encoded)
	raw, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(value)
	}
	return err == nil && len(raw) == ed25519.PublicKeySize
}

func validateSecretProvider(config SecurityConfig) []string {
	provider := strings.TrimSpace(config.SecretProvider)
	vault := config.VaultKV2
	if provider != config.SecretProvider {
		return []string{"security.secret_provider must not contain surrounding whitespace"}
	}
	if provider == "" {
		if strings.TrimSpace(vault.Address) != "" || strings.TrimSpace(vault.Token) != "" || strings.TrimSpace(vault.Namespace) != "" {
			return []string{"security.secret_provider must be vault_kv2 when security.vault_kv2 is configured"}
		}
		return nil
	}
	if provider != "vault_kv2" {
		return []string{"security.secret_provider must be empty or vault_kv2"}
	}
	problems := make([]string, 0)
	if err := validateVaultAddress(vault.Address); err != nil {
		problems = append(problems, err.Error())
	}
	if strings.TrimSpace(vault.Token) == "" || strings.TrimSpace(vault.Token) != vault.Token || strings.ContainsAny(vault.Token, " \t\r\n") {
		problems = append(problems, "security.vault_kv2.token must be a non-space token without surrounding whitespace")
	}
	if namespace := strings.TrimSpace(vault.Namespace); namespace != vault.Namespace || len(namespace) > 256 || strings.ContainsAny(namespace, "\r\n") {
		problems = append(problems, "security.vault_kv2.namespace must not contain surrounding whitespace or line breaks and must not exceed 256 characters")
	}
	if vault.Timeout <= 0 || vault.Timeout > 30*time.Second {
		problems = append(problems, "security.vault_kv2.timeout must be between 1ns and 30s")
	}
	if vault.MaxResponseBytes < 1024 || vault.MaxResponseBytes > 4<<20 {
		problems = append(problems, "security.vault_kv2.max_response_bytes must be between 1024 and 4194304")
	}
	return problems
}

func validateVaultAddress(raw string) error {
	if strings.TrimSpace(raw) != raw {
		return fmt.Errorf("security.vault_kv2.address must not contain surrounding whitespace")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Path != "" && parsed.Path != "/") {
		return fmt.Errorf("security.vault_kv2.address must be an absolute Vault server URL without credentials, path, query, or fragment")
	}
	if parsed.Scheme == "https" {
		return nil
	}
	ip := net.ParseIP(parsed.Hostname())
	if parsed.Scheme == "http" && (strings.EqualFold(parsed.Hostname(), "localhost") || ip != nil && ip.IsLoopback()) {
		return nil
	}
	return fmt.Errorf("security.vault_kv2.address must use HTTPS; HTTP is allowed only for loopback development")
}

func (c SecurityConfig) OutpostSigningKey() (string, ed25519.PrivateKey, error) {
	keyID := strings.TrimSpace(c.OutpostSigningKeyID)
	encoded := strings.TrimSpace(c.OutpostSigningPrivateKey)
	if keyID == "" && encoded == "" {
		return "", nil, nil
	}
	if keyID == "" || encoded == "" {
		return "", nil, fmt.Errorf("security.outpost_signing_key_id and security.outpost_signing_private_key must be configured together")
	}
	if len(keyID) > 128 || strings.ContainsAny(keyID, " \t\r\n") {
		return "", nil, fmt.Errorf("security.outpost_signing_key_id must be a non-space identifier of at most 128 characters")
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(encoded)
	}
	if err != nil || (len(raw) != ed25519.SeedSize && len(raw) != ed25519.PrivateKeySize) {
		return "", nil, fmt.Errorf("security.outpost_signing_private_key must be base64-encoded Ed25519 seed or private key material")
	}
	if len(raw) == ed25519.SeedSize {
		return keyID, ed25519.NewKeyFromSeed(raw), nil
	}
	return keyID, ed25519.PrivateKey(append([]byte(nil), raw...)), nil
}

func validateWebAuthnConfig(config SecurityConfig) []string {
	problems := make([]string, 0)
	rpID := strings.TrimSpace(config.WebAuthnRPID)
	if rpID == "" && len(config.WebAuthnOrigins) == 0 {
		return problems
	}
	if rpID == "" || strings.ContainsAny(rpID, "*/:") {
		problems = append(problems, "security.webauthn_rp_id must be a DNS host without scheme, port, or wildcard")
	}
	if len(config.WebAuthnOrigins) == 0 {
		return append(problems, "security.webauthn_origins requires at least one exact origin")
	}
	for _, raw := range config.WebAuthnOrigins {
		origin, err := url.Parse(strings.TrimSpace(raw))
		if err != nil || (origin.Scheme != "https" && origin.Scheme != "http") || origin.Host == "" || origin.User != nil || origin.Path != "" || origin.RawQuery != "" || origin.Fragment != "" || strings.Contains(origin.Host, "*") {
			problems = append(problems, fmt.Sprintf("security.webauthn_origins contains invalid exact origin %q", raw))
			continue
		}
		host := origin.Hostname()
		if rpID != "" && host != rpID && !strings.HasSuffix(host, "."+rpID) {
			problems = append(problems, fmt.Sprintf("security.webauthn_origins origin %q is outside RP ID %q", raw, rpID))
		}
	}
	return problems
}

func validTrustedProxy(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	if net.ParseIP(value) != nil {
		return true
	}
	_, _, err := net.ParseCIDR(value)
	return err == nil
}

func (c *Config) initializeRuntimeKeyrings() error {
	type configuredKey struct {
		id     string
		secret string
		assign func(keyring.Ring)
	}
	items := []configuredKey{
		{id: jwtKeyID, secret: c.Auth.JWT.Secret, assign: func(ring keyring.Ring) { c.Auth.JWT.Keys = ring }},
		{id: runnerKeyID, secret: c.Runtime.ExecutionRunnerToken, assign: func(ring keyring.Ring) { c.Runtime.ExecutionRunnerKeys = ring }},
		{id: webhookKeyID, secret: c.Monitoring.WebhookToken, assign: func(ring keyring.Ring) { c.Monitoring.WebhookKeys = ring }},
		{id: encryptionKeyID, secret: c.Security.CredentialEncryptionKey, assign: func(ring keyring.Ring) { c.Security.CredentialEncryptionKeys = ring }},
	}
	for _, item := range items {
		key, err := keyring.NewKey(item.id, item.secret, time.Unix(0, 0).UTC(), nil)
		if err != nil {
			return fmt.Errorf("build %s: %w", item.id, err)
		}
		ring, err := keyring.New(key, nil)
		if err != nil {
			return fmt.Errorf("build %s keyring: %w", item.id, err)
		}
		item.assign(ring)
	}
	return nil
}

func validateSharedConfigProblems(c Config) []string {
	var problems []string
	if c.Auth.OIDC.Enabled {
		problems = appendRequiredFieldProblem(problems, "auth.oidc.issuer", c.Auth.OIDC.Issuer)
		problems = appendRequiredFieldProblem(problems, "auth.oidc.client_id", c.Auth.OIDC.ClientID)
		if strings.TrimSpace(c.Auth.OIDC.ClientSecret) != "" {
			problems = appendSecretProblem(problems, "auth.oidc.client_secret", c.Auth.OIDC.ClientSecret, false, 20)
		}
	}
	return problems
}

func appendRequiredFieldProblem(problems []string, name, value string) []string {
	if strings.TrimSpace(value) == "" {
		return append(problems, fmt.Sprintf("%s is required", name))
	}
	return problems
}

func appendSecretProblem(problems []string, name, value string, required bool, minLength int) []string {
	secret := strings.TrimSpace(value)
	switch {
	case secret == "" && required:
		return append(problems, fmt.Sprintf("%s is required", name))
	case secret == "":
		return problems
	case minLength > 0 && len(secret) < minLength:
		return append(problems, fmt.Sprintf("%s must be at least %d characters", name, minLength))
	default:
		return problems
	}
}

func (c DatabaseConfig) DSN() string {
	return fmt.Sprintf("host=%s port=%d user=%s password=%s dbname=%s sslmode=%s", c.Host, c.Port, c.User, c.Password, c.Name, c.SSLMode)
}

func (c DatabaseConfig) ResolveMigrationPath() string {
	candidate := strings.TrimSpace(c.MigrationPath)
	if candidate == "" {
		candidate = strings.TrimSpace(c.MigrationFile)
	}
	if candidate == "" {
		candidate = "migrations"
	}
	candidate = os.ExpandEnv(candidate)
	driver := normalizedDatabaseDriver(c.Driver)

	if redirected := resolveLegacyMigrationFile(candidate, driver); redirected != "" {
		return redirected
	}

	info, err := os.Stat(candidate)
	if err == nil && info.IsDir() {
		driverSpecific := filepath.Join(candidate, driver)
		if info, err := os.Stat(driverSpecific); err == nil && info.IsDir() {
			return driverSpecific
		}
		fallback := filepath.Join(candidate, "0001_init.sql")
		if _, err := os.Stat(fallback); err == nil {
			return fallback
		}
	}

	return candidate
}

var configDefaults = []struct {
	key   string
	value any
}{
	{"dsh_runtime.enabled", false},
	{"dsh_runtime.base_url", ""},
	{"dsh_runtime.service_token_file", ""},
	{"dsh_runtime.timeout", "30s"},
	{"dsh_runtime.allow_insecure_http", false},
	{"hindsight.enabled", false},
	{"hindsight.base_url", ""},
	{"hindsight.token_file", ""},
	{"hindsight.instance_namespace", ""},
	{"hindsight.timeout", "15s"},
	{"app.name", "soha"},
	{"http.addr", ":8080"},
	{"http.access_url", ""},
	{"http.read_timeout", "15s"},
	{"http.write_timeout", "15s"},
	{"http.idle_timeout", "120s"},
	{"http.max_header_bytes", 1 << 20},
	{"http.base_path", "/api/v1"},
	{"http.cors_allowed_origins", []string{"http://localhost:*", "http://127.0.0.1:*"}},
	{"http.trusted_proxies", []string{}},
	{"logger.level", "info"},
	{"logger.format", "json"},
	{"runtime.workflow_workers", 4},
	{"runtime.workflow_queue_size", 64},
	{"runtime.workflow_node_parallelism", 4},
	{"runtime.cluster_sync_parallelism", 4},
	{"runtime.copilot_inspection_parallelism", 2},
	{"runtime.alert_upsert_batch_size", 100},
	{"runtime.virtualization_startup_sync_enabled", true},
	{"runtime.virtualization_worker_interval", "2s"},
	{"runtime.virtualization_sync_concurrency", 1},
	{"runtime.execution_runner_token", defaultSystemSecret},
	{"runtime.execution_job_cluster_id", ""},
	{"runtime.buildpacks_runner_endpoint", ""},
	{"runtime.execution_job_namespace", "soha-system"},
	{"runtime.execution_job_image", "alpine:3.20"},
	{"runtime.execution_job_git_image", "alpine/git:2.47.2"},
	{"runtime.execution_job_ttl_seconds", 3600},
	{"database.driver", "postgres"},
	{"database.host", "localhost"},
	{"database.port", 5432},
	{"database.name", "soha"},
	{"database.user", "pgsql"},
	{"database.password", "pgsql"},
	{"database.sslmode", "disable"},
	{"database.max_open_conns", 20},
	{"database.max_idle_conns", 10},
	{"database.conn_max_lifetime", "1h"},
	{"database.auto_migrate", true},
	{"database.migration_path", "migrations"},
	{"database.migration_file", "migrations/postgres/0001_init.sql"},
	{"auth.enable_dev_auth", true},
	{"auth.login_verification.slider_enabled", false},
	{"auth.dev_principal.user_id", defaultDevPrincipalUserID},
	{"auth.dev_principal.name", "OpenSoha"},
	{"auth.dev_principal.email", "opensoha@soha.local"},
	{"auth.dev_principal.password", "opensoha"},
	{"auth.dev_principal.roles", []string{"admin", "ops", "auditor"}},
	{"auth.jwt.issuer", "soha"},
	{"auth.cli.enabled", false},
	{"auth.cli.public_url", ""},
	{"auth.cli.allow_password", true},
	{"auth.cli.device_ttl", "5m"},
	{"auth.cli.poll_interval", "5s"},
	{"auth.cli.access_ttl", "15m"},
	{"auth.cli.idle_ttl", "168h"},
	{"auth.cli.absolute_ttl", "720h"},
	{"auth.cli.create_limit", 10},
	{"auth.cli.source_pending_limit", 5},
	{"auth.cli.active_grant_limit", 1000},
	{"auth.cli.source_attempt_limit", 20},
	{"auth.cli.user_attempt_limit", 5},
	{"auth.jwt.secret", defaultSystemSecret},
	{"auth.jwt.access_ttl", "15m"},
	{"auth.jwt.refresh_ttl", "168h"},
	{"auth.oidc.enabled", false},
	{"auth.oidc.scopes", []string{"openid", "profile", "email"}},
	{"auth.oidc.default_roles", []string{"readonly"}},
	{"monitoring.enabled", true},
	{"monitoring.webhook_token", defaultSystemSecret},
	{"monitoring.prometheus_url", ""},
	{"monitoring.prometheus_bearer_token", ""},
	{"monitoring.prometheus_default_range_minutes", 60},
	{"monitoring.prometheus_step_seconds", 60},
	{"monitoring.prometheus_cluster_label", "cluster"},
	{"monitoring.grafana_base_url", ""},
	{"swagger.enabled", true},
	{"swagger.path", "/swagger/*any"},
	{"mcp.enabled", true},
	{"mcp.default_timeout", "10s"},
	{"ai_gateway.rate_limit.backend", "postgres"},
	{"ai_gateway.rate_limit.redis.addr", ""},
	{"ai_gateway.rate_limit.redis.username", ""},
	{"ai_gateway.rate_limit.redis.password", ""},
	{"ai_gateway.rate_limit.redis.db", 0},
	{"ai_gateway.rate_limit.redis.tls", false},
	{"ai_gateway.rate_limit.redis.key_prefix", "soha:ai-gateway:rate-limit"},
	{"ai_gateway.rate_limit.redis.timeout", "500ms"},
	{"ai_gateway.relay.enabled", true},
	{"ai_gateway.relay.default_timeout", "120s"},
	{"ai_gateway.relay.stream_timeout", "300s"},
	{"ai_gateway.relay.first_byte_timeout", "30s"},
	{"ai_gateway.relay.stream_idle_timeout", "60s"},
	{"ai_gateway.relay.health_check_enabled", false},
	{"ai_gateway.relay.health_check_interval", "1m"},
	{"ai_gateway.relay.max_request_body_mb", 32},
	{"ai_gateway.relay.allow_insecure_upstream_http", false},
	{"ai_gateway.relay.allow_private_upstream_hosts", false},
	{"ai_gateway.relay.include_usage_for_openai_stream", true},
	{"ai_gateway.connector_runtime.endpoint", ""},
	{"ai_gateway.connector_runtime.token", ""},
	{"ai_gateway.connector_runtime.plugin_id", ""},
	{"ai_gateway.connector_runtime.connector_id", ""},
	{"ai_gateway.connector_runtimes", []map[string]any{}},
	{"ai_gateway.connector_event_sink.token", ""},
	{"ai_gateway.feishu_mesh.enabled", false},
	{"ai_gateway.feishu_mesh.app_id", ""},
	{"ai_gateway.feishu_mesh.tenant_key", ""},
	{"ai_gateway.feishu_mesh.bot_open_id", ""},
	{"ai_gateway.feishu_mesh.connection_id", ""},
	{"ai_gateway.feishu_mesh.endpoint", ""},
	{"ai_gateway.feishu_mesh.ingress_token", ""},
	{"ai_gateway.feishu_mesh.runtime_token", ""},
	{"plugins.marketplace.url", DefaultMarketplaceURL},
	{"plugins.marketplace.source_id", DefaultMarketplaceSourceID},
	{"plugins.marketplace.sources", []map[string]any{}},
	{"plugins.repository.github_token", ""},
	{"plugins.repository.gitea_token", ""},
	{"plugins.repository.gitlab_token", ""},
	{"plugins.repository.allowed_hosts", []string{}},
	{"plugins.repository.preview_signing_key", ""},
	{"plugins.companion.storage_dir", ".data/companion"},
	{"plugins.companion.max_package_bytes", 268435456},
	{"plugins.companion.allow_live2d", false},
	{"plugins.companion.require_signature", false},
	{"plugins.companion.trusted_public_keys", map[string]string{}},
	{"modules.home.enabled", true},
	{"modules.delivery.enabled", true},
	{"modules.monitoring.enabled", true},
	{"modules.ai.enabled", true},
	{"modules.ai_gateway.enabled", true},
	{"modules.virtualization.enabled", true},
	{"modules.docker.enabled", true},
	{"modules.security.enabled", true},
	{"modules.cmdb.enabled", false},
	{"assets.web.mode", "embed"},
	{"assets.web.dir", "internal/staticassets/web/dist"},
	{"assets.web.proxy_url", "http://localhost:5173"},
	{"assets.docs.mode", "external"},
	{"assets.docs.dir", "../soha-docs/build"},
	{"assets.docs.proxy_url", "http://localhost:3000"},
	{"assets.docs.external_url", "https://docs.opensoha.com/"},
	{"security.credential_encryption_key", defaultSystemSecret},
	{"security.docker_runtime_identity_v1", false},
	{"security.secret_provider", ""},
	{"security.vault_kv2.address", ""},
	{"security.vault_kv2.token", ""},
	{"security.vault_kv2.namespace", ""},
	{"security.vault_kv2.timeout", 10 * time.Second},
	{"security.vault_kv2.max_response_bytes", int64(2 << 20)},
	{"security.webauthn_rp_id", "localhost"},
	{"security.webauthn_origins", []string{"http://localhost:5173", "http://localhost:8080"}},
	{"network_ingest_query.url", ""},
	{"network_ingest_query.ca_file", ""},
	{"network_ingest_query.cert_file", ""},
	{"network_ingest_query.key_file", ""},
	{"network_ingest_query.server_name", ""},
	{"network_ingest_query.timeout", 5 * time.Second},
	{"network_ingest_query.max_response_bytes", int64(1 << 20)},
	{"personal_guest.enabled", false},
	{"personal_guest.addr", ":8444"},
	{"personal_guest.tls.cert_file", ""},
	{"personal_guest.tls.key_file", ""},
	{"personal_guest.tls.client_ca_file", ""},
	{"personal_guest.endpoint", ""},
	{"personal_guest.issuer_key_file", ""},
	{"personal_guest.artifact_file", ""},
	{"personal_guest.certificate_ttl_seconds", 0},
	{"bootstrap.seed_defaults", true},
	{"kubernetes.clusters", []map[string]any{}},
	{"kubernetes.read_cache_mode", KubernetesReadCacheInformer},
}

func setDefaults(v *viper.Viper) {
	endpointOnboardingDefaults(v)
	for _, item := range configDefaults {
		v.SetDefault(item.key, item.value)
	}
}

func stringsReplacer() *strings.Replacer {
	return strings.NewReplacer(".", "_")
}

func normalizedDatabaseDriver(raw string) string {
	driver := strings.ToLower(strings.TrimSpace(raw))
	if driver == "" {
		return "postgres"
	}
	return driver
}

func resolveLegacyMigrationFile(candidate, driver string) string {
	clean := filepath.Clean(candidate)
	if filepath.Base(clean) != "0001_init.sql" {
		return ""
	}
	if filepath.Base(filepath.Dir(clean)) != "migrations" {
		return ""
	}
	driverSpecific := filepath.Join(filepath.Dir(clean), driver, "0001_init.sql")
	if _, err := os.Stat(driverSpecific); err == nil {
		return driverSpecific
	}
	return ""
}
