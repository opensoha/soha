package aigateway

import (
	"context"
	"fmt"
	"strings"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainai "github.com/opensoha/soha/internal/domain/aigateway"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type AppHostingGovernanceCapabilityService interface {
	ListVisibilityApprovals(ctx context.Context, principal domainidentity.Principal, params sohaapi.ListHostedAppVisibilityApprovalsParams) (sohaapi.HostedAppVisibilityApprovalList, error)
	ApproveVisibilityApproval(ctx context.Context, principal domainidentity.Principal, approvalID, comment string) (sohaapi.HostedAppVisibilityApprovalDecisionResult, error)
	RejectVisibilityApproval(ctx context.Context, principal domainidentity.Principal, approvalID, comment string) (sohaapi.HostedAppVisibilityApprovalDecisionResult, error)
	SuspendApp(ctx context.Context, principal domainidentity.Principal, appID, reason string) (sohaapi.HostedApp, error)
	UnsuspendApp(ctx context.Context, principal domainidentity.Principal, appID, reason string) (sohaapi.HostedApp, error)
	GetRevisionLogs(ctx context.Context, principal domainidentity.Principal, appID, revisionID string) (sohaapi.HostedAppRevisionLogs, error)
	GetRuntimeUsage(ctx context.Context, principal domainidentity.Principal, appID string) (sohaapi.HostedAppRuntimeUsage, error)
}

type appHostingGovernanceProvider struct {
	service AppHostingGovernanceCapabilityService
	tools   []domainai.ToolCapability
}

func NewAppHostingGovernanceCapabilityProvider(service AppHostingGovernanceCapabilityService) (CapabilityProvider, error) {
	if isNilCapabilityService(service) {
		return nil, fmt.Errorf("%w: app hosting governance service is required", apperrors.ErrInvalidArgument)
	}
	appIDProp := map[string]any{"type": "string", "minLength": 1, "maxLength": 128}
	syncIdempotent := &domainai.ToolExecutionContract{Mode: "sync", Idempotent: true}
	tools := []domainai.ToolCapability{
		{
			Name: "apphosting.approvals.list", Title: "List App Hosting Visibility Approvals",
			Description: "List organization-wide visibility approval requests for hosted applications.",
			Action:      "list", RiskLevel: domainai.RiskLevelRead, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermAppHostingAdminView},
			InputSchema: gatewayObjectSchema(nil, map[string]any{
				"scope":  map[string]any{"type": "string", "enum": []any{"mine", "all"}},
				"status": map[string]any{"type": "string", "enum": []any{"pending", "approved", "rejected", "withdrawn"}},
				"appId":  map[string]any{"type": "string", "maxLength": 128},
				"limit":  map[string]any{"type": "integer", "minimum": 1, "maximum": 200},
				"offset": map[string]any{"type": "integer", "minimum": 0},
			}),
		},
		{
			Name: "apphosting.approvals.decide", Title: "Decide App Hosting Visibility Approval",
			Description: "Approve or reject a pending hosted application organization-wide visibility approval request.",
			Action:      "decide", RiskLevel: domainai.RiskLevelMutate, RequiresApproval: true, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermAppHostingAdminManage},
			Effects:        []string{"apphosting.approval.decided"},
			InputSchema: gatewayObjectSchema([]string{"approvalId", "decision"}, map[string]any{
				"approvalId": gatewayStringSchema("Approval request id."),
				"decision":   map[string]any{"type": "string", "enum": []any{"approve", "reject"}},
				"comment":    map[string]any{"type": "string", "maxLength": 500},
			}),
		},
		{
			Name: "apphosting.apps.suspend", Title: "Suspend Hosted Application",
			Description: "Administratively suspend a hosted application and immediately revoke visitor access.",
			Action:      "suspend", RiskLevel: domainai.RiskLevelMutate, RequiresApproval: true, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermAppHostingAdminManage},
			Effects:        []string{"apphosting.app.suspended"},
			InputSchema: gatewayObjectSchema([]string{"appId"}, map[string]any{
				"appId":  appIDProp,
				"reason": map[string]any{"type": "string", "maxLength": 512},
			}),
		},
		{
			Name: "apphosting.apps.unsuspend", Title: "Unsuspend Hosted Application",
			Description: "Lift administrative suspension on a hosted application.",
			Action:      "unsuspend", RiskLevel: domainai.RiskLevelMutate, RequiresApproval: true, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermAppHostingAdminManage},
			Effects:        []string{"apphosting.app.unsuspended"},
			InputSchema: gatewayObjectSchema([]string{"appId"}, map[string]any{
				"appId":  appIDProp,
				"reason": map[string]any{"type": "string", "maxLength": 512},
			}),
		},
		{
			Name: "apphosting.revisions.logs.read", Title: "Read Hosted App Revision Logs",
			Description: "Read build and runtime diagnostic logs for a hosted application revision.",
			Action:      "read", RiskLevel: domainai.RiskLevelRead, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermAppHostingAppsView},
			InputSchema: gatewayObjectSchema([]string{"appId", "revisionId"}, map[string]any{
				"appId":      appIDProp,
				"revisionId": gatewayStringSchema("Revision id."),
			}),
		},
		{
			Name: "apphosting.runtime_usage.read", Title: "Read Hosted App Runtime Usage",
			Description: "Inspect dynamic runtime resource usage for a hosted application.",
			Action:      "read", RiskLevel: domainai.RiskLevelRead, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermAppHostingAppsView},
			InputSchema:    gatewayObjectSchema([]string{"appId"}, map[string]any{"appId": appIDProp}),
		},
	}
	for i := range tools {
		tools[i].Version = "1"
		tools[i].Domain = "apphosting"
		tools[i].MCPAdapterID = "apphosting.v1"
		tools[i].MCPToolName = tools[i].Name
		tools[i].RequiredScopes = []string{"aiClient", "skill"}
		if _, err := compileCapabilityInputSchema(tools[i].InputSchema); err != nil {
			return nil, fmt.Errorf("%s: %w", tools[i].Name, err)
		}
	}
	return &appHostingGovernanceProvider{service: service, tools: tools}, nil
}

func (p *appHostingGovernanceProvider) Tools() []domainai.ToolCapability       { return p.tools }
func (*appHostingGovernanceProvider) Resources() []domainai.ResourceCapability { return nil }
func (*appHostingGovernanceProvider) Prompts() []domainai.PromptCapability     { return nil }
func (*appHostingGovernanceProvider) Skills() []domainai.SkillCapability       { return nil }

func (p *appHostingGovernanceProvider) InvokeTool(ctx context.Context, principal domainidentity.Principal, tool domainai.ToolCapability, input map[string]any) (any, map[string]any, error) {
	if p == nil || p.service == nil {
		return nil, nil, fmt.Errorf("%w: app hosting governance provider is unavailable", apperrors.ErrServiceUnavailable)
	}
	switch tool.Name {
	case "apphosting.approvals.list":
		params := sohaapi.ListHostedAppVisibilityApprovalsParams{
			Scope:  sohaapi.HostedAppApprovalListScope(firstMapString(input, "scope")),
			Status: sohaapi.HostedAppVisibilityApprovalStatus(firstMapString(input, "status")),
			AppID:  firstMapString(input, "appId"),
			Limit:  intFromMap(input, "limit", 50),
			Offset: intFromMap(input, "offset", 0),
		}
		out, err := p.service.ListVisibilityApprovals(ctx, principal, params)
		return out, nil, err
	case "apphosting.approvals.decide":
		id := firstMapString(input, "approvalId")
		comment := firstMapString(input, "comment")
		switch strings.ToLower(firstMapString(input, "decision")) {
		case "approve":
			out, err := p.service.ApproveVisibilityApproval(ctx, principal, id, comment)
			return out, map[string]any{"approvalId": id}, err
		case "reject":
			out, err := p.service.RejectVisibilityApproval(ctx, principal, id, comment)
			return out, map[string]any{"approvalId": id}, err
		default:
			return nil, nil, fmt.Errorf("%w: decision must be approve or reject", apperrors.ErrInvalidArgument)
		}
	case "apphosting.apps.suspend":
		appID := firstMapString(input, "appId")
		out, err := p.service.SuspendApp(ctx, principal, appID, firstMapString(input, "reason"))
		return out, appIDMeta(appID), err
	case "apphosting.apps.unsuspend":
		appID := firstMapString(input, "appId")
		out, err := p.service.UnsuspendApp(ctx, principal, appID, firstMapString(input, "reason"))
		return out, appIDMeta(appID), err
	case "apphosting.revisions.logs.read":
		appID := firstMapString(input, "appId")
		revID := firstMapString(input, "revisionId")
		out, err := p.service.GetRevisionLogs(ctx, principal, appID, revID)
		return out, map[string]any{"appId": appID, "revisionId": revID}, err
	case "apphosting.runtime_usage.read":
		appID := firstMapString(input, "appId")
		out, err := p.service.GetRuntimeUsage(ctx, principal, appID)
		return out, appIDMeta(appID), err
	default:
		return nil, nil, apperrors.ErrUnsupportedOperation
	}
}
