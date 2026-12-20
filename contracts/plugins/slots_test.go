package plugins_test

import (
	"reflect"
	"testing"

	"github.com/opensoha/soha/contracts/plugins"
)

func TestPluginSlotsAreClosedStandardSet(t *testing.T) {
	want := []string{
		"storage.driver",
		"ai.auth-provider",
		"observe.signal-provider",
		"identity.credential-broker",
		"network.proxy-engine",
		"collaboration.provider",
	}
	if got := plugins.ValidPluginSlots(); !reflect.DeepEqual(got, want) {
		t.Fatalf("ValidPluginSlots() = %v, want %v", got, want)
	}
	for _, slot := range want {
		if !plugins.IsValidPluginSlot(slot) {
			t.Fatalf("IsValidPluginSlot(%q) = false, want true", slot)
		}
	}
	for _, slot := range []string{"", "storage", "unknown.slot", "storage.driver "} {
		if plugins.IsValidPluginSlot(slot) {
			t.Fatalf("IsValidPluginSlot(%q) = true, want false", slot)
		}
	}
}

func TestValidPluginSlotsReturnsCopy(t *testing.T) {
	got := plugins.ValidPluginSlots()
	got[0] = "mutated"
	if plugins.ValidPluginSlots()[0] != plugins.SlotStorageDriver {
		t.Fatal("ValidPluginSlots must not expose its backing slice")
	}
}

func TestBundleModesAndSourceTypes(t *testing.T) {
	for _, mode := range []string{plugins.BundleModeDynamic, plugins.BundleModePackaged} {
		if !plugins.IsValidBundleMode(mode) {
			t.Fatalf("IsValidBundleMode(%q) = false, want true", mode)
		}
	}
	for _, mode := range []string{"", "bundled", "dynamic "} {
		if plugins.IsValidBundleMode(mode) {
			t.Fatalf("IsValidBundleMode(%q) = true, want false", mode)
		}
	}
	for constant, want := range map[string]string{
		plugins.SourceTypeGitHub:          "github",
		plugins.SourceTypeGitea:           "gitea",
		plugins.SourceTypeGitLab:          "gitlab",
		plugins.SourceTypeHTTPSDescriptor: "https-descriptor",
	} {
		if constant != want {
			t.Fatalf("source type constant = %q, want %q", constant, want)
		}
	}
}
