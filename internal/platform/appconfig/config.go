package appconfig

import (
	"fmt"
	"strings"
	"time"

	"github.com/opensoha/soha/internal/platform/keyring"
)

// Auth contains the authentication settings consumed by the identity application service.
type Auth struct {
	CLI               CLIAuth           `mapstructure:"cli"`
	EnableDevAuth     bool              `mapstructure:"enable_dev_auth"`
	LoginVerification LoginVerification `mapstructure:"login_verification"`
	Login             LoginOptions      `mapstructure:"login"`
	DevPrincipal      DevPrincipal      `mapstructure:"dev_principal"`
	JWT               JWT               `mapstructure:"jwt"`
}

type LoginVerification struct {
	SliderEnabled bool `mapstructure:"slider_enabled"`
}

type LoginOptions struct {
	AutoRedirectSingleProvider bool `mapstructure:"auto_redirect_single_provider"`
}

type DevPrincipal struct {
	UserID   string   `mapstructure:"user_id"`
	Name     string   `mapstructure:"name"`
	Email    string   `mapstructure:"email"`
	Password string   `mapstructure:"password"`
	Roles    []string `mapstructure:"roles"`
}

type JWT struct {
	Secret     string        `mapstructure:"secret"`
	Keys       keyring.Ring  `mapstructure:"-"`
	Issuer     string        `mapstructure:"issuer"`
	AccessTTL  time.Duration `mapstructure:"access_ttl"`
	RefreshTTL time.Duration `mapstructure:"refresh_ttl"`
}

type Monitoring struct {
	Enabled                       bool         `mapstructure:"enabled"`
	WebhookToken                  string       `mapstructure:"webhook_token"`
	WebhookKeys                   keyring.Ring `mapstructure:"-"`
	PrometheusURL                 string       `mapstructure:"prometheus_url"`
	PrometheusBearerToken         string       `mapstructure:"prometheus_bearer_token"`
	PrometheusDefaultRangeMinutes int          `mapstructure:"prometheus_default_range_minutes"`
	PrometheusStepSeconds         int          `mapstructure:"prometheus_step_seconds"`
	PrometheusClusterLabel        string       `mapstructure:"prometheus_cluster_label"`
	GrafanaBaseURL                string       `mapstructure:"grafana_base_url"`
}

// AIFeatureNames is the canonical ordered list of modules.ai.features flags.
var AIFeatureNames = []string{
	"assistant.global",
	"memory.long_term",
	"knowledge.external_connectors",
	"knowledge.async_ingestion",
	"knowledge.gateway_embedding",
	"knowledge.gateway_rerank",
	"retrieval.agentic",
	"retrieval.graphrag",
	"agent.fleet_rollout",
	"agent.environment_management",
	"agent.conformance_suite",
	"agent.multi_agent",
	"evaluation.candidate_executor",
	"evaluation.isolated_replay",
	"evaluation.feedback_sampling",
	"evaluation.release_gate",
	"ai.production_operations",
}

// AIFeatureDefault returns the built-in default state for an AI workbench feature flag.
func AIFeatureDefault(name string) bool {
	switch strings.TrimSpace(name) {
	case "memory.long_term", "retrieval.agentic", "retrieval.graphrag", "agent.multi_agent":
		return false
	default:
		return true
	}
}

type ModuleToggle struct {
	Enabled  bool           `mapstructure:"enabled"`
	Features map[string]any `mapstructure:"features"`
}

func (m ModuleToggle) FeatureFlags() map[string]bool {
	out := map[string]bool{}
	var flatten func(string, map[string]any)
	flatten = func(prefix string, values map[string]any) {
		for key, value := range values {
			name := strings.Trim(strings.TrimSpace(prefix+"."+key), ".")
			switch typed := value.(type) {
			case bool:
				out[name] = typed
			case map[string]any:
				flatten(name, typed)
			case map[any]any:
				nested := make(map[string]any, len(typed))
				for nestedKey, nestedValue := range typed {
					nested[fmt.Sprint(nestedKey)] = nestedValue
				}
				flatten(name, nested)
			}
		}
	}
	flatten("", m.Features)
	return out
}

type Modules struct {
	Home           ModuleToggle `mapstructure:"home"`
	Delivery       ModuleToggle `mapstructure:"delivery"`
	Monitoring     ModuleToggle `mapstructure:"monitoring"`
	AI             ModuleToggle `mapstructure:"ai"`
	AIGateway      ModuleToggle `mapstructure:"ai_gateway"`
	Virtualization ModuleToggle `mapstructure:"virtualization"`
	Docker         ModuleToggle `mapstructure:"docker"`
	Security       ModuleToggle `mapstructure:"security"`
	Asset          ModuleToggle `mapstructure:"asset"`
	CMDB           ModuleToggle `mapstructure:"cmdb"`
}

type Cluster struct {
	ID                          string            `mapstructure:"id"`
	Name                        string            `mapstructure:"name"`
	Kubeconfig                  string            `mapstructure:"kubeconfig"`
	KubeconfigData              string            `mapstructure:"kubeconfig_data"`
	Context                     string            `mapstructure:"context"`
	Region                      string            `mapstructure:"region"`
	Environment                 string            `mapstructure:"environment"`
	Labels                      map[string]string `mapstructure:"labels"`
	PrometheusURL               string            `mapstructure:"prometheus_url"`
	PrometheusBearerToken       string            `mapstructure:"prometheus_bearer_token"`
	PrometheusClusterLabel      string            `mapstructure:"prometheus_cluster_label"`
	PrometheusClusterLabelValue string            `mapstructure:"prometheus_cluster_label_value"`
	GrafanaBaseURL              string            `mapstructure:"grafana_base_url"`
}
