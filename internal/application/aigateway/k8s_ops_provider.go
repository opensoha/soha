package aigateway

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	cr "github.com/opensoha/soha/contracts/resource"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainai "github.com/opensoha/soha/internal/domain/aigateway"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type K8sTLSCertificateListInput struct {
	ClusterID  string `json:"clusterId"`
	Namespace  string `json:"namespace"`
	SourceKind string `json:"sourceKind"`
	SourceName string `json:"sourceName"`
	State      string `json:"state"`
	Cursor     string `json:"cursor"`
	WindowDays int    `json:"windowDays"`
	Limit      int    `json:"limit"`
}

type K8sOpsCapabilityService interface {
	ListTLSCertificates(ctx context.Context, principal domainidentity.Principal, input K8sTLSCertificateListInput) (any, error)
	GetSecretCertificate(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, name string) (domainresource.SecretCertificateView, error)
	RetryTLSCertificate(ctx context.Context, principal domainidentity.Principal, clusterID string, req cr.TLSCertificateRetryRequest) (cr.TLSCertificateRetryResult, error)
	GetWorkloadFinOps(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, kind, name string) (sohaapi.KubernetesWorkloadFinOps, error)
}

type k8sOpsCapabilityProvider struct {
	service K8sOpsCapabilityService
	tools   []domainai.ToolCapability
}

func NewK8sOpsCapabilityProvider(service K8sOpsCapabilityService) (CapabilityProvider, error) {
	if isNilCapabilityService(service) {
		return nil, fmt.Errorf("%w: k8s ops service is required", apperrors.ErrInvalidArgument)
	}
	syncIdempotent := &domainai.ToolExecutionContract{Mode: "sync", Idempotent: true}
	tools := []domainai.ToolCapability{
		{
			Name: "k8s.tls_certificates.list", Title: "List Cluster TLS Certificates",
			Description: "List TLS certificate bindings, expiry status, and cert-manager issuance state across authorized namespaces.",
			Action:      "list", RiskLevel: domainai.RiskLevelRead, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermWorkspaceResourceView},
			RequiredScopes: []string{"cluster", "namespace"},
			InputSchema: gatewayObjectSchema([]string{"clusterId"}, map[string]any{
				"clusterId":  gatewayStringSchema("Cluster id."),
				"namespace":  gatewayStringSchema("Optional namespace filter."),
				"sourceKind": map[string]any{"type": "string", "enum": []any{"Ingress", "Gateway"}},
				"sourceName": gatewayStringSchema("Optional Ingress or Gateway name when sourceKind and namespace are provided."),
				"state":      map[string]any{"type": "string", "enum": []any{"failed", "expiring", "unknown", "healthy", "issuing", "issued"}},
				"windowDays": map[string]any{"type": "integer", "enum": []any{7, 30}},
				"limit":      map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
				"cursor":     gatewayStringSchema("Pagination cursor."),
			}),
		},
		{
			Name: "k8s.secrets.certificate.read", Title: "Read Secret Public Certificate Metadata",
			Description: "Inspect parsed public X.509 certificate metadata (subject, issuer, SANs, validity) of a TLS Secret without revealing private key or raw Secret data.",
			Action:      "read", RiskLevel: domainai.RiskLevelRead, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermPlatformConfigurationSecretsView},
			RequiredScopes: []string{"cluster", "namespace"},
			InputSchema: gatewayObjectSchema([]string{"clusterId", "namespace", "name"}, map[string]any{
				"clusterId": gatewayStringSchema("Cluster id."),
				"namespace": gatewayStringSchema("Secret namespace."),
				"name":      gatewayStringSchema("Secret name."),
			}),
		},
		{
			Name: "k8s.tls_certificates.retry", Title: "Retry TLS Certificate Issuance",
			Description: "Request a fenced cert-manager retry for a failed TLS Certificate against its reviewed UID, resourceVersion, and bound Secret name.",
			Action:      "retry", RiskLevel: domainai.RiskLevelMutate, RequiresApproval: true,
			Execution:      &domainai.ToolExecutionContract{Mode: "sync", Idempotent: false},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermPlatformNetworkCertificatesRetry, appaccess.PermPlatformConfigurationSecretsView},
			RequiredScopes: []string{"cluster", "namespace"},
			Effects:        []string{"k8s.tls_certificate.retried"},
			InputSchema: gatewayObjectSchema([]string{"clusterId", "namespace", "name", "uid", "resourceVersion", "secretName"}, map[string]any{
				"clusterId":       gatewayStringSchema("Cluster id."),
				"namespace":       gatewayStringSchema("Certificate namespace."),
				"name":            gatewayStringSchema("Certificate name."),
				"uid":             gatewayStringSchema("Reviewed Certificate UID."),
				"resourceVersion": gatewayStringSchema("Reviewed Certificate resourceVersion."),
				"secretName":      gatewayStringSchema("Bound TLS Secret name."),
			}),
		},
		{
			Name: "k8s.workloads.finops.read", Title: "Read Workload FinOps Insights",
			Description: "Read 14-day container CPU/memory utilization recommendations and replica right-sizing signals for an authorized Kubernetes workload.",
			Action:      "read", RiskLevel: domainai.RiskLevelRead, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermWorkspaceResourceView},
			RequiredScopes: []string{"cluster", "namespace"},
			InputSchema: gatewayObjectSchema([]string{"clusterId", "namespace", "kind", "name"}, map[string]any{
				"clusterId": gatewayStringSchema("Cluster id."),
				"namespace": gatewayStringSchema("Workload namespace."),
				"kind":      gatewayStringSchema("Workload kind (e.g., deployments, statefulsets, daemonsets, Deployment, StatefulSet, DaemonSet)."),
				"name":      gatewayStringSchema("Workload name."),
			}),
		},
	}
	for i := range tools {
		tools[i].Version = "1"
		tools[i].Domain = "k8s"
		tools[i].MCPAdapterID = "k8s.v1"
		tools[i].MCPToolName = tools[i].Name
		if _, err := compileCapabilityInputSchema(tools[i].InputSchema); err != nil {
			return nil, fmt.Errorf("%s: %w", tools[i].Name, err)
		}
	}
	return &k8sOpsCapabilityProvider{service: service, tools: tools}, nil
}

func (p *k8sOpsCapabilityProvider) Tools() []domainai.ToolCapability       { return p.tools }
func (*k8sOpsCapabilityProvider) Resources() []domainai.ResourceCapability { return nil }
func (*k8sOpsCapabilityProvider) Prompts() []domainai.PromptCapability     { return nil }
func (*k8sOpsCapabilityProvider) Skills() []domainai.SkillCapability       { return nil }

func (p *k8sOpsCapabilityProvider) InvokeTool(ctx context.Context, principal domainidentity.Principal, tool domainai.ToolCapability, input map[string]any) (any, map[string]any, error) {
	if p == nil || p.service == nil {
		return nil, nil, fmt.Errorf("%w: k8s ops capability provider is unavailable", apperrors.ErrServiceUnavailable)
	}
	clusterID := firstMapString(input, "clusterId")
	namespace := firstMapString(input, "namespace")
	meta := map[string]any{"clusterId": clusterID}
	if namespace != "" {
		meta["namespace"] = namespace
	}
	switch tool.Name {
	case "k8s.tls_certificates.list":
		var params K8sTLSCertificateListInput
		if err := mapInput(input, &params); err != nil {
			return nil, nil, err
		}
		if params.WindowDays == 0 {
			params.WindowDays = 30
		}
		if params.Limit == 0 {
			params.Limit = 50
		}
		out, err := p.service.ListTLSCertificates(ctx, principal, params)
		return out, meta, err
	case "k8s.secrets.certificate.read":
		out, err := p.service.GetSecretCertificate(ctx, principal, clusterID, namespace, firstMapString(input, "name"))
		return out, meta, err
	case "k8s.tls_certificates.retry":
		req := cr.TLSCertificateRetryRequest{
			Namespace: namespace,
			Name:      firstMapString(input, "name"),
			TLSCertificateRetryInput: cr.TLSCertificateRetryInput{
				UID:             firstMapString(input, "uid"),
				ResourceVersion: firstMapString(input, "resourceVersion"),
				SecretName:      firstMapString(input, "secretName"),
			},
		}
		out, err := p.service.RetryTLSCertificate(ctx, principal, clusterID, req)
		return out, meta, err
	case "k8s.workloads.finops.read":
		kind := normalizeFinOpsKind(firstMapString(input, "kind"))
		out, err := p.service.GetWorkloadFinOps(ctx, principal, clusterID, namespace, kind, firstMapString(input, "name"))
		return out, meta, err
	default:
		return nil, nil, apperrors.ErrUnsupportedOperation
	}
}

func normalizeFinOpsKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "deployment", "deployments":
		return "deployments"
	case "statefulset", "statefulsets":
		return "statefulsets"
	case "daemonset", "daemonsets":
		return "daemonsets"
	default:
		return strings.TrimSpace(kind)
	}
}

func isNilCapabilityService(service any) bool {
	if service == nil {
		return true
	}
	v := reflect.ValueOf(service)
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Slice, reflect.Map, reflect.Func, reflect.Chan:
		return v.IsNil()
	default:
		return false
	}
}
