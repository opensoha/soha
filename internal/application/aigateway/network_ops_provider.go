package aigateway

import (
	"context"
	"fmt"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainai "github.com/opensoha/soha/internal/domain/aigateway"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type NetworkOpsCapabilityService interface {
	GetVPNDashboard(ctx context.Context, principal domainidentity.Principal, siteID, gatewayID string) (any, error)
	ListVPNProfiles(ctx context.Context, principal domainidentity.Principal, siteID, status string) (any, error)
	ListVPNSelectionPolicies(ctx context.Context, principal domainidentity.Principal, siteID, status string) (any, error)
	ListEndpointOnboardingRequests(ctx context.Context, principal domainidentity.Principal, limit int) (any, error)
	ListEndpointResponseEvents(ctx context.Context, principal domainidentity.Principal, deviceID, status string, limit int) (any, error)
	ListProxyInstances(ctx context.Context, principal domainidentity.Principal, search, engine string, limit int) (any, error)
	ListProxyConnections(ctx context.Context, principal domainidentity.Principal, instanceID string) (any, error)
}

type networkOpsCapabilityProvider struct {
	service NetworkOpsCapabilityService
	tools   []domainai.ToolCapability
}

func NewNetworkOpsCapabilityProvider(service NetworkOpsCapabilityService) (CapabilityProvider, error) {
	if isNilCapabilityService(service) {
		return nil, fmt.Errorf("%w: network ops service is required", apperrors.ErrInvalidArgument)
	}
	syncIdempotent := &domainai.ToolExecutionContract{Mode: "sync", Idempotent: true}
	tools := []domainai.ToolCapability{
		{
			Name: "network_access.vpn.dashboard.read", Title: "Read VPN Dashboard",
			Description: "Inspect VPN gateway status, active sessions, and policy coverage across authorized sites.",
			Action:      "read", RiskLevel: domainai.RiskLevelRead, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermNetworkAccessVPNDashboardView},
			InputSchema: gatewayObjectSchema(nil, map[string]any{
				"siteId":    gatewayStringSchema("Optional site filter."),
				"gatewayId": gatewayStringSchema("Optional gateway filter."),
			}),
		},
		{
			Name: "network_access.vpn.profiles.list", Title: "List VPN Profiles",
			Description: "List authorized VPN profiles and revision states.",
			Action:      "list", RiskLevel: domainai.RiskLevelRead, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermNetworkAccessVPNProfilesView},
			InputSchema: gatewayObjectSchema(nil, map[string]any{
				"siteId": gatewayStringSchema("Optional site filter."),
				"status": gatewayStringSchema("Optional status filter."),
			}),
		},
		{
			Name: "network_access.vpn.selection_policies.list", Title: "List VPN Selection Policies",
			Description: "List authorized VPN selection policies and revision states.",
			Action:      "list", RiskLevel: domainai.RiskLevelRead, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermNetworkAccessVPNSelectionPoliciesView},
			InputSchema: gatewayObjectSchema(nil, map[string]any{
				"siteId": gatewayStringSchema("Optional site filter."),
				"status": gatewayStringSchema("Optional status filter."),
			}),
		},
		{
			Name: "network_access.endpoint_onboarding.requests.list", Title: "List Endpoint Onboarding Requests",
			Description: "List administrative endpoint device onboarding requests.",
			Action:      "list", RiskLevel: domainai.RiskLevelRead, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermNetworkAccessEnrollmentsView},
			InputSchema: gatewayObjectSchema(nil, map[string]any{
				"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 200},
			}),
		},
		{
			Name: "network_access.endpoint_response.events.list", Title: "List Endpoint Response Events",
			Description: "List endpoint quarantine and response events across authorized devices.",
			Action:      "list", RiskLevel: domainai.RiskLevelRead, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermNetworkAccessEndpointResponseEventsView},
			InputSchema: gatewayObjectSchema(nil, map[string]any{
				"deviceId": gatewayStringSchema("Optional device id filter."),
				"status":   gatewayStringSchema("Optional status filter."),
				"limit":    map[string]any{"type": "integer", "minimum": 1, "maximum": 200},
			}),
		},
		{
			Name: "network_access.proxy_instances.list", Title: "List Proxy Instances",
			Description: "List registered proxy instances and runtime status.",
			Action:      "list", RiskLevel: domainai.RiskLevelRead, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermNetworkAccessProxyInstancesView},
			InputSchema: gatewayObjectSchema(nil, map[string]any{
				"search": gatewayStringSchema("Optional search query."),
				"engine": gatewayStringSchema("Optional engine filter (mihomo or external)."),
				"limit":  map[string]any{"type": "integer", "minimum": 1, "maximum": 200},
			}),
		},
		{
			Name: "network_access.proxy_connections.list", Title: "List Proxy Connections",
			Description: "Inspect active proxy connections observed on a registered proxy instance.",
			Action:      "list", RiskLevel: domainai.RiskLevelRead, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermNetworkAccessProxyInstancesView, appaccess.PermNetworkAccessProxyConnectionsView},
			InputSchema: gatewayObjectSchema([]string{"instanceId"}, map[string]any{
				"instanceId": gatewayStringSchema("Proxy instance id."),
			}),
		},
	}
	for i := range tools {
		tools[i].Version = "1"
		tools[i].Domain = "network_access"
		tools[i].MCPAdapterID = "network_access.v1"
		tools[i].MCPToolName = tools[i].Name
		tools[i].RequiredScopes = []string{"aiClient", "skill"}
		if _, err := compileCapabilityInputSchema(tools[i].InputSchema); err != nil {
			return nil, fmt.Errorf("%s: %w", tools[i].Name, err)
		}
	}
	return &networkOpsCapabilityProvider{service: service, tools: tools}, nil
}

func (p *networkOpsCapabilityProvider) Tools() []domainai.ToolCapability       { return p.tools }
func (*networkOpsCapabilityProvider) Resources() []domainai.ResourceCapability { return nil }
func (*networkOpsCapabilityProvider) Prompts() []domainai.PromptCapability     { return nil }

func (*networkOpsCapabilityProvider) Skills() []domainai.SkillCapability {
	return []domainai.SkillCapability{
		{
			ID:          "network-access-operator",
			Name:        "Network Access Operator",
			Category:    "security",
			Description: "Inspect VPN dashboards, VPN profiles and selection policies, endpoint onboarding/response events, and proxy instance connections under scoped permissions.",
			CapabilityRefs: []string{
				"network_access.vpn.dashboard.read",
				"network_access.vpn.profiles.list",
				"network_access.vpn.selection_policies.list",
				"network_access.endpoint_onboarding.requests.list",
				"network_access.endpoint_response.events.list",
				"network_access.proxy_instances.list",
				"network_access.proxy_connections.list",
			},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke},
			RequiredScopes: []string{"aiClient", "skill"},
		},
	}
}

func (p *networkOpsCapabilityProvider) InvokeTool(ctx context.Context, principal domainidentity.Principal, tool domainai.ToolCapability, input map[string]any) (any, map[string]any, error) {
	if p == nil || p.service == nil {
		return nil, nil, fmt.Errorf("%w: network ops capability provider is unavailable", apperrors.ErrServiceUnavailable)
	}
	switch tool.Name {
	case "network_access.vpn.dashboard.read":
		out, err := p.service.GetVPNDashboard(ctx, principal, firstMapString(input, "siteId"), firstMapString(input, "gatewayId"))
		return out, nil, err
	case "network_access.vpn.profiles.list":
		out, err := p.service.ListVPNProfiles(ctx, principal, firstMapString(input, "siteId"), firstMapString(input, "status"))
		return out, nil, err
	case "network_access.vpn.selection_policies.list":
		out, err := p.service.ListVPNSelectionPolicies(ctx, principal, firstMapString(input, "siteId"), firstMapString(input, "status"))
		return out, nil, err
	case "network_access.endpoint_onboarding.requests.list":
		out, err := p.service.ListEndpointOnboardingRequests(ctx, principal, intFromMap(input, "limit", 50))
		return out, nil, err
	case "network_access.endpoint_response.events.list":
		out, err := p.service.ListEndpointResponseEvents(ctx, principal, firstMapString(input, "deviceId"), firstMapString(input, "status"), intFromMap(input, "limit", 50))
		return out, nil, err
	case "network_access.proxy_instances.list":
		out, err := p.service.ListProxyInstances(ctx, principal, firstMapString(input, "search"), firstMapString(input, "engine"), intFromMap(input, "limit", 50))
		return out, nil, err
	case "network_access.proxy_connections.list":
		instanceID := firstMapString(input, "instanceId")
		out, err := p.service.ListProxyConnections(ctx, principal, instanceID)
		return out, map[string]any{"instanceId": instanceID}, err
	default:
		return nil, nil, apperrors.ErrUnsupportedOperation
	}
}

func intFromMap(input map[string]any, key string, fallback int) int {
	raw, ok := input[key]
	if !ok {
		return fallback
	}
	switch v := raw.(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	default:
		return fallback
	}
}
