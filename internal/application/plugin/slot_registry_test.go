package plugin

import (
	"testing"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainplugin "github.com/opensoha/soha/internal/domain/plugin"
	"github.com/stretchr/testify/require"
)

func TestPluginSlotRegistryProjectsAndReplacesCapabilities(t *testing.T) {
	registry := NewExtensionRegistry()
	item := domainplugin.InstalledPlugin{
		ID: "example.storage-demo", Name: "Example", Version: "1.0.0", Status: statusEnabled,
		Manifest: domainplugin.PluginManifest{
			BundleMode: "dynamic",
			Components: &sohaapi.PluginPackageComponents{
				Backend: &sohaapi.PluginStorageDriverPackage{DriverID: "demo", Protocol: "object-storage/v1"},
			},
			Capabilities: &sohaapi.PluginCapabilityRequest{
				Slots:  []sohaapi.PluginSlotKind{"storage.driver", "unknown", "storage.driver"},
				Skills: []string{"format-report"}, MCPPresets: []string{"reporting"}, DshHooks: []string{"prepare"},
			},
			Assets: &sohaapi.PluginAssetSnapshot{DshHooks: []string{"prepare", "finish"}},
		},
	}
	registry.RegisterPlugin(item, true)
	records := registry.List("runtime")
	require.Len(t, records, 5)
	slot := records[len(records)-1]
	require.Equal(t, "slot", slot.Point)
	require.Equal(t, "runtime", slot.Scope)
	require.Equal(t, map[string]any{"slotKind": "storage.driver", "bundleMode": "dynamic", "protocol": "object-storage/v1"}, slot.Metadata)

	ai := registry.List("ai")
	require.Len(t, ai, 4)
	require.Equal(t, "finish", ai[0].ID)
	require.Equal(t, "ai.dshHooks", ai[0].Point)
	require.Equal(t, "prepare", ai[1].ID)
	require.Equal(t, "ai.mcpPresets", ai[2].Point)
	require.Equal(t, "ai.skillPacks", ai[3].Point)

	item.Version = "2.0.0"
	item.Manifest.Capabilities = &sohaapi.PluginCapabilityRequest{Skills: []string{"new-skill"}}
	item.Manifest.Assets = nil
	registry.RegisterPlugin(item, false)
	records = registry.List("runtime")
	require.Len(t, records, 1)
	require.Equal(t, "2.0.0", records[0].PluginVersion)
	require.Equal(t, "new-skill", records[0].ID)
	require.False(t, records[0].Configured)

	item.Status = statusDisabled
	registry.RegisterPlugin(item, false)
	require.Empty(t, registry.List("runtime"))

	item.Status = statusEnabled
	registry.RegisterPlugin(item, true)
	registry.UnregisterPlugin(item.ID)
	require.Empty(t, registry.List("ai"))
}

func TestPluginSlotRegistryFollowsManifestLifecycle(t *testing.T) {
	repo := newMemoryPluginRepo()
	item := domainplugin.InstalledPlugin{
		ID: "example.capabilities", Version: "1.0.0", Status: statusDisabled,
		Manifest: domainplugin.PluginManifest{
			Capabilities: &sohaapi.PluginCapabilityRequest{Slots: []sohaapi.PluginSlotKind{"ai.auth-provider"}},
			Assets:       &sohaapi.PluginAssetSnapshot{DshHooks: []string{"prepare"}},
		},
	}
	repo.items[item.ID] = item
	registry := NewExtensionRegistry()
	service := NewWithOptions(repo, appaccess.NewPermissionResolver(stubRolePermissions{
		"operator": {appaccess.PermPluginLifecycle, appaccess.PermPluginRemove, appaccess.PermPlatformExtensionsView},
	}), nil, WithExtensionRegistry(registry))
	actor := domainidentity.Principal{UserID: "operator", Roles: []string{"operator"}}

	_, err := service.Enable(t.Context(), actor, item.ID)
	require.NoError(t, err)
	records, err := service.ListExtensions(t.Context(), actor, "runtime")
	require.NoError(t, err)
	require.Len(t, records, 2)
	require.Equal(t, "ai.dshHooks", records[0].Point)
	require.Equal(t, "slot", records[1].Point)

	_, err = service.Disable(t.Context(), actor, item.ID)
	require.NoError(t, err)
	require.Empty(t, registry.List("runtime"))

	_, err = service.Enable(t.Context(), actor, item.ID)
	require.NoError(t, err)
	require.NoError(t, service.Remove(t.Context(), actor, item.ID))
	require.Empty(t, registry.List("runtime"))
}
