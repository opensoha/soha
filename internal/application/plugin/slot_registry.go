package plugin

import (
	"slices"
	"strings"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	contract "github.com/opensoha/soha/contracts/plugins"
	domainplugin "github.com/opensoha/soha/internal/domain/plugin"
)

func manifestSlotKinds(manifest domainplugin.PluginManifest) []string {
	slots := []string{}
	if manifest.Capabilities != nil {
		for _, kind := range manifest.Capabilities.Slots {
			slot := string(kind)
			if contract.IsValidPluginSlot(slot) && !slices.Contains(slots, slot) {
				slots = append(slots, slot)
			}
		}
	}
	return slots
}

func appendManifestCapabilities(item domainplugin.InstalledPlugin, configured bool, runtimeMode string, records []domainplugin.ExtensionRecord) []domainplugin.ExtensionRecord {
	for _, slot := range manifestSlotKinds(item.Manifest) {
		metadata := map[string]any{"slotKind": slot}
		if mode := manifestSlotBundleMode(item.Manifest, slot); mode != "" {
			metadata["bundleMode"] = mode
		}
		if protocol := manifestSlotProtocol(item.Manifest, slot); protocol != "" {
			metadata["protocol"] = protocol
		}
		records = append(records, extensionRecord(item, configured, runtimeMode, "runtime", "slot",
			sohaapi.PluginExtensionContribution{ID: slot, Label: item.Name, Metadata: metadata}))
	}
	capabilities, assets := item.Manifest.Capabilities, item.Manifest.Assets
	if capabilities != nil {
		records = appendAICapabilities(records, item, configured, runtimeMode, "ai.mcpPresets", capabilities.MCPPresets)
		records = appendAICapabilities(records, item, configured, runtimeMode, "ai.skillPacks", capabilities.Skills)
		records = appendAICapabilities(records, item, configured, runtimeMode, "ai.dshHooks", capabilities.DshHooks)
	}
	if assets != nil {
		records = appendAICapabilities(records, item, configured, runtimeMode, "ai.dshHooks", assets.DshHooks)
	}
	return records
}

func manifestSlotBundleMode(manifest domainplugin.PluginManifest, slot string) string {
	if slot == contract.SlotNetworkProxyEngine && manifest.Components != nil && manifest.Components.Desktop != nil && manifest.Components.Desktop.BundleMode != "" {
		return string(manifest.Components.Desktop.BundleMode)
	}
	if manifest.BundleMode != "" {
		return string(manifest.BundleMode)
	}
	if manifest.Runtime != nil {
		return string(manifest.Runtime.BundleMode)
	}
	return ""
}

func manifestSlotProtocol(manifest domainplugin.PluginManifest, slot string) string {
	if manifest.Components == nil {
		return ""
	}
	switch slot {
	case contract.SlotStorageDriver:
		if backend := manifest.Components.Backend; backend != nil {
			return string(backend.Protocol)
		}
	case contract.SlotNetworkProxyEngine:
		if desktop := manifest.Components.Desktop; desktop != nil && desktop.ExternalRuntime != nil {
			return desktop.ExternalRuntime.Protocol
		}
	}
	return ""
}

func appendAICapabilities(records []domainplugin.ExtensionRecord, item domainplugin.InstalledPlugin, configured bool, runtimeMode, point string, ids []string) []domainplugin.ExtensionRecord {
	if len(ids) == 0 {
		return records
	}
	seen := make(map[string]bool, len(ids))
	for _, record := range records {
		if record.Point == point {
			seen[record.ID] = true
		}
	}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		records = append(records, extensionRecord(item, configured, runtimeMode, "ai", point, sohaapi.PluginExtensionContribution{ID: id}))
	}
	return records
}
