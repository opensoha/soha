package aigateway

import (
	"context"
	"fmt"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainai "github.com/opensoha/soha/internal/domain/aigateway"
	domainbackup "github.com/opensoha/soha/internal/domain/backup"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domaininbox "github.com/opensoha/soha/internal/domain/portalinbox"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type BackupCapabilityService interface {
	GetConfig(ctx context.Context, principal domainidentity.Principal) (domainbackup.Config, error)
	ListBackups(ctx context.Context, principal domainidentity.Principal, limit int) ([]domainbackup.Record, error)
	CreateBackup(ctx context.Context, principal domainidentity.Principal, note string) (domainbackup.Record, error)
}

type backupCapabilityProvider struct {
	service BackupCapabilityService
	tools   []domainai.ToolCapability
}

func NewBackupCapabilityProvider(service BackupCapabilityService) (CapabilityProvider, error) {
	if isNilCapabilityService(service) {
		return nil, fmt.Errorf("%w: backup service is required", apperrors.ErrInvalidArgument)
	}
	syncIdempotent := &domainai.ToolExecutionContract{Mode: "sync", Idempotent: true}
	syncCreate := &domainai.ToolExecutionContract{Mode: "sync", Idempotent: false}
	tools := []domainai.ToolCapability{
		{
			Name: "backup.config.read", Title: "Read Backup Configuration",
			Description: "Read redacted encrypted control-plane backup configuration, schedule status, and destination readiness.",
			Action:      "read", RiskLevel: domainai.RiskLevelRead, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermSettingsBackupView},
			InputSchema:    gatewayObjectSchema(nil, map[string]any{}),
		},
		{
			Name: "backup.records.list", Title: "List Control-Plane Backups",
			Description: "List encrypted control-plane backup records newest first.",
			Action:      "list", RiskLevel: domainai.RiskLevelRead, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermSettingsBackupView},
			InputSchema: gatewayObjectSchema(nil, map[string]any{
				"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 200},
			}),
		},
		{
			Name: "backup.create", Title: "Create Control-Plane Backup",
			Description: "Create a new encrypted control-plane backup snapshot in the configured object store.",
			Action:      "create", RiskLevel: domainai.RiskLevelMutate, RequiresApproval: true, Execution: syncCreate,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermSettingsBackupManage},
			Effects:        []string{"backup.created"},
			InputSchema: gatewayObjectSchema(nil, map[string]any{
				"note": map[string]any{"type": "string", "maxLength": 500},
			}),
		},
	}
	for i := range tools {
		tools[i].Version = "1"
		tools[i].Domain = "backup"
		tools[i].MCPAdapterID = "backup.v1"
		tools[i].MCPToolName = tools[i].Name
		tools[i].RequiredScopes = []string{"aiClient", "skill"}
		if _, err := compileCapabilityInputSchema(tools[i].InputSchema); err != nil {
			return nil, fmt.Errorf("%s: %w", tools[i].Name, err)
		}
	}
	return &backupCapabilityProvider{service: service, tools: tools}, nil
}

func (p *backupCapabilityProvider) Tools() []domainai.ToolCapability       { return p.tools }
func (*backupCapabilityProvider) Resources() []domainai.ResourceCapability { return nil }
func (*backupCapabilityProvider) Prompts() []domainai.PromptCapability     { return nil }

func (*backupCapabilityProvider) Skills() []domainai.SkillCapability {
	return []domainai.SkillCapability{
		{
			ID:             "platform-backup-operator",
			Name:           "Platform Backup Operator",
			Category:       "platform",
			Description:    "Inspect encrypted control-plane backup readiness and records, and trigger approval-bound backup snapshots without exposing encryption passphrases.",
			CapabilityRefs: []string{"backup.config.read", "backup.records.list", "backup.create"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermSettingsBackupView},
			RequiredScopes: []string{"aiClient", "skill"},
		},
	}
}

func (p *backupCapabilityProvider) InvokeTool(ctx context.Context, principal domainidentity.Principal, tool domainai.ToolCapability, input map[string]any) (any, map[string]any, error) {
	if p == nil || p.service == nil {
		return nil, nil, fmt.Errorf("%w: backup capability provider is unavailable", apperrors.ErrServiceUnavailable)
	}
	switch tool.Name {
	case "backup.config.read":
		out, err := p.service.GetConfig(ctx, principal)
		return out, nil, err
	case "backup.records.list":
		out, err := p.service.ListBackups(ctx, principal, intFromMap(input, "limit", 50))
		return map[string]any{"items": out}, nil, err
	case "backup.create":
		out, err := p.service.CreateBackup(ctx, principal, firstMapString(input, "note"))
		return out, map[string]any{"backupId": out.ID}, err
	default:
		return nil, nil, apperrors.ErrUnsupportedOperation
	}
}

type PortalInboxCapabilityService interface {
	List(ctx context.Context, principal domainidentity.Principal, filter domaininbox.Filter) (domaininbox.ListResult, error)
}

type portalInboxCapabilityProvider struct {
	service PortalInboxCapabilityService
	tools   []domainai.ToolCapability
}

func NewPortalInboxCapabilityProvider(service PortalInboxCapabilityService) (CapabilityProvider, error) {
	if isNilCapabilityService(service) {
		return nil, fmt.Errorf("%w: portal inbox service is required", apperrors.ErrInvalidArgument)
	}
	tool := domainai.ToolCapability{
		Name: "portal.inbox.list", Title: "List Portal Inbox Items",
		Description: "List pending approvals, inquiries, and action items visible in the caller's personal portal inbox.",
		Version:     "1", Domain: "portal", Action: "list", RiskLevel: domainai.RiskLevelRead,
		MCPAdapterID: "portal.v1", MCPToolName: "portal.inbox.list",
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermIdentityPortalView},
		RequiredScopes: []string{"aiClient", "skill"},
		Execution:      &domainai.ToolExecutionContract{Mode: "sync", Idempotent: true},
		InputSchema: gatewayObjectSchema(nil, map[string]any{
			"category": gatewayStringSchema("Optional inbox category filter."),
			"limit":    map[string]any{"type": "integer", "minimum": 1, "maximum": 200},
		}),
	}
	if _, err := compileCapabilityInputSchema(tool.InputSchema); err != nil {
		return nil, fmt.Errorf("%s: %w", tool.Name, err)
	}
	return &portalInboxCapabilityProvider{service: service, tools: []domainai.ToolCapability{tool}}, nil
}

func (p *portalInboxCapabilityProvider) Tools() []domainai.ToolCapability       { return p.tools }
func (*portalInboxCapabilityProvider) Resources() []domainai.ResourceCapability { return nil }
func (*portalInboxCapabilityProvider) Prompts() []domainai.PromptCapability     { return nil }
func (*portalInboxCapabilityProvider) Skills() []domainai.SkillCapability       { return nil }

func (p *portalInboxCapabilityProvider) InvokeTool(ctx context.Context, principal domainidentity.Principal, tool domainai.ToolCapability, input map[string]any) (any, map[string]any, error) {
	if p == nil || p.service == nil {
		return nil, nil, fmt.Errorf("%w: portal inbox capability provider is unavailable", apperrors.ErrServiceUnavailable)
	}
	if tool.Name != "portal.inbox.list" {
		return nil, nil, apperrors.ErrUnsupportedOperation
	}
	out, err := p.service.List(ctx, principal, domaininbox.Filter{
		Category: domaininbox.Category(firstMapString(input, "category")),
		Limit:    intFromMap(input, "limit", 50),
	})
	return out, nil, err
}

type AssistantMeshCapabilityService interface {
	ListAssets(ctx context.Context, principal domainidentity.Principal, view, kind string, offset int) (any, error)
	ListInquiries(ctx context.Context, principal domainidentity.Principal, direction string) (any, error)
	GetInquiry(ctx context.Context, principal domainidentity.Principal, inquiryID string) (any, error)
	ListDelegations(ctx context.Context, principal domainidentity.Principal, direction string) (any, error)
}

type assistantMeshCapabilityProvider struct {
	service AssistantMeshCapabilityService
	tools   []domainai.ToolCapability
}

func NewAssistantMeshCapabilityProvider(service AssistantMeshCapabilityService) (CapabilityProvider, error) {
	if isNilCapabilityService(service) {
		return nil, fmt.Errorf("%w: assistant mesh service is required", apperrors.ErrInvalidArgument)
	}
	syncIdempotent := &domainai.ToolExecutionContract{Mode: "sync", Idempotent: true}
	tools := []domainai.ToolCapability{
		{
			Name: "assistant_mesh.assets.list", Title: "List Assistant Mesh Assets",
			Description: "List Heya assistant mesh assets visible to the caller.",
			Action:      "list", RiskLevel: domainai.RiskLevelRead, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermObserveAIChatUse},
			InputSchema: gatewayObjectSchema(nil, map[string]any{
				"view":   gatewayStringSchema("Optional view filter (mine, shared, review)."),
				"kind":   gatewayStringSchema("Optional asset kind filter."),
				"offset": map[string]any{"type": "integer", "minimum": 0},
			}),
		},
		{
			Name: "assistant_mesh.inquiries.list", Title: "List Assistant Mesh Inquiries",
			Description: "List colleague assistant inquiries sent or received by the caller.",
			Action:      "list", RiskLevel: domainai.RiskLevelRead, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermObserveAIChatUse},
			InputSchema: gatewayObjectSchema(nil, map[string]any{
				"direction": gatewayStringSchema("Optional direction filter (all, incoming, outgoing)."),
			}),
		},
		{
			Name: "assistant_mesh.inquiries.get", Title: "Get Assistant Mesh Inquiry",
			Description: "Inspect one colleague assistant inquiry thread and grounded answer metadata.",
			Action:      "get", RiskLevel: domainai.RiskLevelRead, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermObserveAIChatUse},
			InputSchema: gatewayObjectSchema([]string{"inquiryId"}, map[string]any{
				"inquiryId": gatewayStringSchema("Inquiry id."),
			}),
		},
		{
			Name: "assistant_mesh.delegations.list", Title: "List Assistant Mesh Delegations",
			Description: "List cross-assistant task delegations visible to the caller.",
			Action:      "list", RiskLevel: domainai.RiskLevelRead, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermObserveAIChatUse},
			InputSchema: gatewayObjectSchema(nil, map[string]any{
				"direction": gatewayStringSchema("Optional direction filter (all, incoming, outgoing)."),
			}),
		},
	}
	for i := range tools {
		tools[i].Version = "1"
		tools[i].Domain = "assistant_mesh"
		tools[i].MCPAdapterID = "assistant_mesh.v1"
		tools[i].MCPToolName = tools[i].Name
		tools[i].RequiredScopes = []string{"aiClient", "skill"}
		if _, err := compileCapabilityInputSchema(tools[i].InputSchema); err != nil {
			return nil, fmt.Errorf("%s: %w", tools[i].Name, err)
		}
	}
	return &assistantMeshCapabilityProvider{service: service, tools: tools}, nil
}

func (p *assistantMeshCapabilityProvider) Tools() []domainai.ToolCapability       { return p.tools }
func (*assistantMeshCapabilityProvider) Resources() []domainai.ResourceCapability { return nil }
func (*assistantMeshCapabilityProvider) Prompts() []domainai.PromptCapability     { return nil }
func (*assistantMeshCapabilityProvider) Skills() []domainai.SkillCapability       { return nil }

func (p *assistantMeshCapabilityProvider) InvokeTool(ctx context.Context, principal domainidentity.Principal, tool domainai.ToolCapability, input map[string]any) (any, map[string]any, error) {
	if p == nil || p.service == nil {
		return nil, nil, fmt.Errorf("%w: assistant mesh capability provider is unavailable", apperrors.ErrServiceUnavailable)
	}
	switch tool.Name {
	case "assistant_mesh.assets.list":
		out, err := p.service.ListAssets(ctx, principal, firstMapString(input, "view"), firstMapString(input, "kind"), intFromMap(input, "offset", 0))
		return out, nil, err
	case "assistant_mesh.inquiries.list":
		out, err := p.service.ListInquiries(ctx, principal, firstMapString(input, "direction"))
		return map[string]any{"items": out}, nil, err
	case "assistant_mesh.inquiries.get":
		id := firstMapString(input, "inquiryId")
		out, err := p.service.GetInquiry(ctx, principal, id)
		return out, map[string]any{"inquiryId": id}, err
	case "assistant_mesh.delegations.list":
		out, err := p.service.ListDelegations(ctx, principal, firstMapString(input, "direction"))
		return map[string]any{"items": out}, nil, err
	default:
		return nil, nil, apperrors.ErrUnsupportedOperation
	}
}
