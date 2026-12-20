package plugins

// PluginSlotKind identifies a standard infrastructure slot a plugin may extend.
type PluginSlotKind = string

// Standard infrastructure slots a plugin may extend.
const (
	SlotStorageDriver            PluginSlotKind = "storage.driver"
	SlotAIAuthProvider           PluginSlotKind = "ai.auth-provider"
	SlotObserveSignalProvider    PluginSlotKind = "observe.signal-provider"
	SlotIdentityCredentialBroker PluginSlotKind = "identity.credential-broker"
	SlotNetworkProxyEngine       PluginSlotKind = "network.proxy-engine"
	SlotCollaborationProvider    PluginSlotKind = "collaboration.provider"
)

var pluginSlots = []string{
	SlotStorageDriver,
	SlotAIAuthProvider,
	SlotObserveSignalProvider,
	SlotIdentityCredentialBroker,
	SlotNetworkProxyEngine,
	SlotCollaborationProvider,
}

// PluginBundleMode identifies how a desktop-capable plugin is delivered.
type PluginBundleMode = string

// Plugin bundle modes for desktop and marketplace declarations.
const (
	BundleModeDynamic  PluginBundleMode = "dynamic"
	BundleModePackaged PluginBundleMode = "packaged"
)

// PluginRepositorySourceType identifies a controlled plugin source protocol.
type PluginRepositorySourceType = string

// Supported controlled plugin repository source types.
const (
	SourceTypeGitHub          PluginRepositorySourceType = "github"
	SourceTypeGitea           PluginRepositorySourceType = "gitea"
	SourceTypeGitLab          PluginRepositorySourceType = "gitlab"
	SourceTypeHTTPSDescriptor PluginRepositorySourceType = "https-descriptor"
)

// ValidPluginSlots returns the closed set of standard infrastructure slots.
func ValidPluginSlots() []string {
	return append([]string(nil), pluginSlots...)
}

// IsValidPluginSlot reports whether value is a standard infrastructure slot.
func IsValidPluginSlot(value string) bool {
	for _, slot := range pluginSlots {
		if value == slot {
			return true
		}
	}
	return false
}

// IsValidBundleMode reports whether value is a supported plugin bundle mode.
func IsValidBundleMode(value string) bool {
	return value == BundleModeDynamic || value == BundleModePackaged
}
