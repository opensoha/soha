package aigateway

import (
	"context"
	"fmt"
	"strings"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainai "github.com/opensoha/soha/internal/domain/aigateway"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainplugin "github.com/opensoha/soha/internal/domain/plugin"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type PluginCapabilityService interface {
	ListInstalled(ctx context.Context, principal domainidentity.Principal) ([]domainplugin.InstalledPlugin, error)
	GetInstalled(ctx context.Context, principal domainidentity.Principal, pluginID string) (domainplugin.InstalledPlugin, error)
	ListMarketplace(ctx context.Context, principal domainidentity.Principal, filter domainplugin.MarketplaceFilter) ([]domainplugin.MarketplacePlugin, error)
	ListUpdates(ctx context.Context, principal domainidentity.Principal, pluginIDs ...string) ([]domainplugin.PluginUpdate, error)
	Install(ctx context.Context, principal domainidentity.Principal, input domainplugin.PluginInstallRequest) (domainplugin.InstalledPlugin, error)
	Enable(ctx context.Context, principal domainidentity.Principal, pluginID string) (domainplugin.InstalledPlugin, error)
	Disable(ctx context.Context, principal domainidentity.Principal, pluginID string) (domainplugin.InstalledPlugin, error)
	Upgrade(ctx context.Context, principal domainidentity.Principal, pluginID string, input domainplugin.PluginInstallRequest) (domainplugin.InstalledPlugin, error)
	RollbackRepository(ctx context.Context, principal domainidentity.Principal, pluginID string, input domainplugin.PluginRepositoryRollbackRequest) (domainplugin.InstalledPlugin, error)
}

type pluginCapabilityProvider struct {
	service PluginCapabilityService
	tools   []domainai.ToolCapability
}

func NewPluginCapabilityProvider(service PluginCapabilityService) (CapabilityProvider, error) {
	if isNilCapabilityService(service) {
		return nil, fmt.Errorf("%w: plugin service is required", apperrors.ErrInvalidArgument)
	}
	tools := pluginCapabilityTools()
	for i := range tools {
		tools[i].Version = "1"
		tools[i].Domain = "plugins"
		tools[i].MCPAdapterID = "plugins.v1"
		tools[i].MCPToolName = tools[i].Name
		tools[i].RequiredScopes = []string{"aiClient", "skill"}
		if _, err := compileCapabilityInputSchema(tools[i].InputSchema); err != nil {
			return nil, fmt.Errorf("%s: %w", tools[i].Name, err)
		}
	}
	return &pluginCapabilityProvider{service: service, tools: tools}, nil
}

func pluginCapabilityTools() []domainai.ToolCapability {
	syncIdempotent := &domainai.ToolExecutionContract{Mode: "sync", Idempotent: true}
	syncMutate := &domainai.ToolExecutionContract{Mode: "sync", Idempotent: false}
	return []domainai.ToolCapability{
		{
			Name: "plugins.installed.list", Title: "List Installed Plugins",
			Description: "List installed Soha plugins, versions, slots, signature status, and enabled state.",
			Action:      "list", RiskLevel: domainai.RiskLevelRead, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermPluginView},
			InputSchema:    gatewayObjectSchema(nil, map[string]any{}),
		},
		{
			Name: "plugins.installed.get", Title: "Get Installed Plugin",
			Description: "Inspect one installed plugin's metadata, slot bindings, and signature verification status.",
			Action:      "get", RiskLevel: domainai.RiskLevelRead, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermPluginView},
			InputSchema:    gatewayObjectSchema([]string{"pluginId"}, map[string]any{"pluginId": gatewayStringSchema("Installed plugin id.")}),
		},
		{
			Name: "plugins.marketplace.search", Title: "Search Plugin Marketplace",
			Description: "Search verified marketplace plugin entries by query, publisher, slot, or bundle mode.",
			Action:      "search", RiskLevel: domainai.RiskLevelRead, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermPluginView},
			InputSchema: gatewayObjectSchema(nil, map[string]any{
				"query":      gatewayStringSchema("Optional search keyword."),
				"publisher":  gatewayStringSchema("Optional publisher filter."),
				"slot":       gatewayStringSchema("Optional capability slot filter."),
				"bundleMode": gatewayStringSchema("Optional bundle mode filter."),
			}),
		},
		{
			Name: "plugins.updates.list", Title: "Check Plugin Updates",
			Description: "Check installed plugins for available signed updates from configured marketplaces or repositories.",
			Action:      "list", RiskLevel: domainai.RiskLevelRead, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermPluginView},
			InputSchema: gatewayObjectSchema(nil, map[string]any{
				"pluginId": gatewayStringSchema("Optional plugin id to check."),
			}),
		},
		{
			Name: "plugins.install", Title: "Install Plugin",
			Description: "Install a verified marketplace, repository, or signed manifest plugin under server signature and permission checks.",
			Action:      "install", RiskLevel: domainai.RiskLevelMutate, RequiresApproval: true, Execution: syncMutate,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermPluginInstall},
			Effects:        []string{"plugin.installed"},
			InputSchema:    pluginInstallSchema(),
		},
		{
			Name: "plugins.lifecycle", Title: "Enable Or Disable Plugin",
			Description: "Enable or disable an installed Soha plugin.",
			Action:      "lifecycle", RiskLevel: domainai.RiskLevelMutate, RequiresApproval: true, Execution: syncIdempotent,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermPluginLifecycle},
			Effects:        []string{"plugin.lifecycle_changed"},
			InputSchema: gatewayObjectSchema([]string{"pluginId", "action"}, map[string]any{
				"pluginId": gatewayStringSchema("Installed plugin id."),
				"action":   map[string]any{"type": "string", "enum": []any{"enable", "disable"}},
			}),
		},
		{
			Name: "plugins.upgrade", Title: "Upgrade Installed Plugin",
			Description: "Upgrade an installed Soha plugin to a target version or ref under signature verification.",
			Action:      "upgrade", RiskLevel: domainai.RiskLevelMutate, RequiresApproval: true, Execution: syncMutate,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermPluginUpgrade},
			Effects:        []string{"plugin.upgraded"},
			InputSchema:    pluginUpgradeSchema(),
		},
		{
			Name: "plugins.rollback", Title: "Rollback Installed Plugin",
			Description: "Roll back a repository-distributed plugin to a previously verified release.",
			Action:      "rollback", RiskLevel: domainai.RiskLevelMutate, RequiresApproval: true, Execution: syncMutate,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermPluginUpgrade},
			Effects:        []string{"plugin.rolled_back"},
			InputSchema:    pluginRollbackSchema(),
		},
	}
}

func pluginInstallSchema() map[string]any {
	return gatewayObjectSchema(nil, map[string]any{
		"pluginId":             gatewayStringSchema("Marketplace or manifest plugin id."),
		"version":              gatewayStringSchema("Target plugin version."),
		"sourceId":             gatewayStringSchema("Optional configured marketplace source id."),
		"marketplaceUrl":       gatewayStringSchema("Optional marketplace catalog URL."),
		"repository":           gatewayStringSchema("Optional repository URL or owner/repo for repository-distributed plugins."),
		"ref":                  gatewayStringSchema("Optional tag or commit ref for repository-distributed plugins."),
		"sourceType":           gatewayStringSchema("Optional source type (marketplace, github_repo, gitea_repo, gitlab_repo, https_descriptor)."),
		"enable":               gatewayBooleanSchema("Enable the plugin immediately after installation."),
		"acknowledgePublisher": gatewayBooleanSchema("Explicitly acknowledge an untrusted third-party publisher when authorized."),
	})
}

func pluginUpgradeSchema() map[string]any {
	return gatewayObjectSchema([]string{"pluginId"}, map[string]any{
		"pluginId":       gatewayStringSchema("Installed plugin id to upgrade."),
		"version":        gatewayStringSchema("Target plugin version."),
		"sourceId":       gatewayStringSchema("Optional configured marketplace source id."),
		"marketplaceUrl": gatewayStringSchema("Optional marketplace catalog URL."),
		"repository":     gatewayStringSchema("Optional repository URL or owner/repo."),
		"ref":            gatewayStringSchema("Optional tag or commit ref."),
		"sourceType":     gatewayStringSchema("Optional source type."),
	})
}

func pluginRollbackSchema() map[string]any {
	return gatewayObjectSchema([]string{"pluginId"}, map[string]any{
		"pluginId":      gatewayStringSchema("Installed plugin id to roll back."),
		"targetVersion": gatewayStringSchema("Optional target version to roll back to."),
		"targetRef":     gatewayStringSchema("Optional target ref to roll back to."),
		"reason":        gatewayStringSchema("Reason for rolling back the plugin."),
	})
}

func (p *pluginCapabilityProvider) Tools() []domainai.ToolCapability       { return p.tools }
func (*pluginCapabilityProvider) Resources() []domainai.ResourceCapability { return nil }
func (*pluginCapabilityProvider) Prompts() []domainai.PromptCapability     { return nil }

func (*pluginCapabilityProvider) Skills() []domainai.SkillCapability {
	return []domainai.SkillCapability{
		{
			ID:          "plugin-administration",
			Name:        "Plugin Administration",
			Category:    "security",
			Description: "Audit, install, enable, disable, upgrade, and roll back signed Soha plugins across capability slots under explicit approval gates.",
			CapabilityRefs: []string{
				"plugins.installed.list",
				"plugins.installed.get",
				"plugins.marketplace.search",
				"plugins.updates.list",
				"plugins.install",
				"plugins.lifecycle",
				"plugins.upgrade",
				"plugins.rollback",
			},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermPluginView},
			RequiredScopes: []string{"aiClient", "skill"},
		},
	}
}

func (p *pluginCapabilityProvider) InvokeTool(ctx context.Context, principal domainidentity.Principal, tool domainai.ToolCapability, input map[string]any) (any, map[string]any, error) {
	if p == nil || p.service == nil {
		return nil, nil, fmt.Errorf("%w: plugin capability provider is unavailable", apperrors.ErrServiceUnavailable)
	}
	pluginID := firstMapString(input, "pluginId")
	meta := map[string]any{}
	if pluginID != "" {
		meta["pluginId"] = pluginID
	}
	switch tool.Name {
	case "plugins.installed.list":
		out, err := p.service.ListInstalled(ctx, principal)
		return map[string]any{"items": out}, nil, err
	case "plugins.installed.get":
		out, err := p.service.GetInstalled(ctx, principal, pluginID)
		return out, meta, err
	case "plugins.marketplace.search":
		filter := domainplugin.MarketplaceFilter{
			Query:      firstMapString(input, "query"),
			Publisher:  firstMapString(input, "publisher"),
			Slot:       domainplugin.PluginSlotKind(firstMapString(input, "slot")),
			BundleMode: domainplugin.PluginBundleMode(firstMapString(input, "bundleMode")),
		}
		out, err := p.service.ListMarketplace(ctx, principal, filter)
		return map[string]any{"items": out}, nil, err
	case "plugins.updates.list":
		var ids []string
		if pluginID != "" {
			ids = []string{pluginID}
		}
		out, err := p.service.ListUpdates(ctx, principal, ids...)
		return map[string]any{"items": out}, meta, err
	case "plugins.install":
		var req domainplugin.PluginInstallRequest
		if err := mapInput(input, &req); err != nil {
			return nil, nil, err
		}
		out, err := p.service.Install(ctx, principal, req)
		return out, map[string]any{"pluginId": out.ID}, err
	case "plugins.lifecycle":
		action := strings.ToLower(firstMapString(input, "action"))
		switch action {
		case "enable":
			out, err := p.service.Enable(ctx, principal, pluginID)
			return out, meta, err
		case "disable":
			out, err := p.service.Disable(ctx, principal, pluginID)
			return out, meta, err
		default:
			return nil, nil, fmt.Errorf("%w: action must be enable or disable", apperrors.ErrInvalidArgument)
		}
	case "plugins.upgrade":
		var req domainplugin.PluginInstallRequest
		if err := mapInput(stripField(input, "pluginId"), &req); err != nil {
			return nil, nil, err
		}
		out, err := p.service.Upgrade(ctx, principal, pluginID, req)
		return out, meta, err
	case "plugins.rollback":
		var req domainplugin.PluginRepositoryRollbackRequest
		if err := mapInput(stripField(input, "pluginId"), &req); err != nil {
			return nil, nil, err
		}
		out, err := p.service.RollbackRepository(ctx, principal, pluginID, req)
		return out, meta, err
	default:
		return nil, nil, apperrors.ErrUnsupportedOperation
	}
}

func stripField(input map[string]any, key string) map[string]any {
	cloned := make(map[string]any, len(input))
	for k, v := range input {
		if k != key {
			cloned[k] = v
		}
	}
	return cloned
}
