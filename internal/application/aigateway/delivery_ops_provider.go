package aigateway

import (
	"context"
	"fmt"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainai "github.com/opensoha/soha/internal/domain/aigateway"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type DeliveryOpsCapabilityService interface {
	GetApplicationEnvironmentRuntimeSummary(ctx context.Context, principal domainidentity.Principal, applicationID, bindingID string) (domaindelivery.ApplicationEnvironmentRuntimeSummary, error)
	GetApplicationServicePods(ctx context.Context, principal domainidentity.Principal, applicationID, bindingID, serviceID string) (domaindelivery.ApplicationServicePods, error)
	ListTemplateUpdateTargets(ctx context.Context, principal domainidentity.Principal, templateKind, templateID, applicationID string, page, pageSize int) (sohaapi.TemplateUpdateTargetPage, error)
}

type deliveryOpsCapabilityProvider struct {
	service DeliveryOpsCapabilityService
	tools   []domainai.ToolCapability
}

func NewDeliveryOpsCapabilityProvider(service DeliveryOpsCapabilityService) (CapabilityProvider, error) {
	if isNilCapabilityService(service) {
		return nil, fmt.Errorf("%w: delivery ops service is required", apperrors.ErrInvalidArgument)
	}
	syncIdempotent := &domainai.ToolExecutionContract{Mode: "sync", Idempotent: true}
	tools := []domainai.ToolCapability{
		{
			Name: "delivery.application_environments.runtime_summary", Title: "Read Application Environment Runtime Summary",
			Description: "Inspect live workload health, rollout progress, and recent deployment summary for an application environment binding.",
			Action:      "read", RiskLevel: domainai.RiskLevelRead, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationsView},
			RequiredScopes: []string{"application", "environment"},
			InputSchema: gatewayObjectSchema([]string{"applicationId", "applicationEnvironmentId"}, map[string]any{
				"applicationId":            gatewayStringSchema("Application id."),
				"applicationEnvironmentId": gatewayStringSchema("Application environment binding id."),
			}),
		},
		{
			Name: "delivery.application_environments.pods.list", Title: "List Application Service Pods",
			Description: "Inspect live pods belonging to an application service in a specific environment binding.",
			Action:      "list", RiskLevel: domainai.RiskLevelRead, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationsView},
			RequiredScopes: []string{"application", "environment"},
			InputSchema: gatewayObjectSchema([]string{"applicationId", "applicationEnvironmentId", "serviceId"}, map[string]any{
				"applicationId":            gatewayStringSchema("Application id."),
				"applicationEnvironmentId": gatewayStringSchema("Application environment binding id."),
				"serviceId":                gatewayStringSchema("Application service id."),
			}),
		},
		{
			Name: "delivery.template_updates.targets.list", Title: "List Delivery Template Update Targets",
			Description: "List applications and environments bound to delivery templates that have available updates.",
			Action:      "list", RiskLevel: domainai.RiskLevelRead, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationsView},
			RequiredScopes: []string{"application", "environment"},
			InputSchema: gatewayObjectSchema(nil, map[string]any{
				"templateKind":  gatewayStringSchema("Optional template kind filter (build, workflow, deployment)."),
				"templateId":    gatewayStringSchema("Optional template id filter."),
				"applicationId": gatewayStringSchema("Optional application id filter."),
				"page":          map[string]any{"type": "integer", "minimum": 1},
				"pageSize":      map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
			}),
		},
	}
	for i := range tools {
		tools[i].Version = "1"
		tools[i].Domain = "delivery"
		tools[i].MCPAdapterID = "delivery.v1"
		tools[i].MCPToolName = tools[i].Name
		if _, err := compileCapabilityInputSchema(tools[i].InputSchema); err != nil {
			return nil, fmt.Errorf("%s: %w", tools[i].Name, err)
		}
	}
	return &deliveryOpsCapabilityProvider{service: service, tools: tools}, nil
}

func (p *deliveryOpsCapabilityProvider) Tools() []domainai.ToolCapability       { return p.tools }
func (*deliveryOpsCapabilityProvider) Resources() []domainai.ResourceCapability { return nil }
func (*deliveryOpsCapabilityProvider) Prompts() []domainai.PromptCapability     { return nil }
func (*deliveryOpsCapabilityProvider) Skills() []domainai.SkillCapability       { return nil }

func (p *deliveryOpsCapabilityProvider) InvokeTool(ctx context.Context, principal domainidentity.Principal, tool domainai.ToolCapability, input map[string]any) (any, map[string]any, error) {
	if p == nil || p.service == nil {
		return nil, nil, fmt.Errorf("%w: delivery ops capability provider is unavailable", apperrors.ErrServiceUnavailable)
	}
	switch tool.Name {
	case "delivery.application_environments.runtime_summary":
		appID := firstMapString(input, "applicationId")
		envID := firstMapString(input, "applicationEnvironmentId")
		out, err := p.service.GetApplicationEnvironmentRuntimeSummary(ctx, principal, appID, envID)
		return out, map[string]any{"applicationId": appID, "applicationEnvironmentId": envID}, err
	case "delivery.application_environments.pods.list":
		appID := firstMapString(input, "applicationId")
		envID := firstMapString(input, "applicationEnvironmentId")
		svcID := firstMapString(input, "serviceId")
		out, err := p.service.GetApplicationServicePods(ctx, principal, appID, envID, svcID)
		return out, map[string]any{"applicationId": appID, "applicationEnvironmentId": envID, "serviceId": svcID}, err
	case "delivery.template_updates.targets.list":
		out, err := p.service.ListTemplateUpdateTargets(ctx, principal,
			firstMapString(input, "templateKind"),
			firstMapString(input, "templateId"),
			firstMapString(input, "applicationId"),
			intFromMap(input, "page", 1),
			intFromMap(input, "pageSize", 20),
		)
		return out, nil, err
	default:
		return nil, nil, apperrors.ErrUnsupportedOperation
	}
}
