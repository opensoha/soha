package runner

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"

	cfgpkg "github.com/opensoha/soha/agent/internal/agent/config"
)

func TestCollectHardwareFingerprintFromLinuxDMIAndPhysicalMACs(t *testing.T) {
	dmiDir := t.TempDir()
	files := map[string]string{
		"product_serial": "SN-998877\n",
		"product_uuid":   "550E8400-E29B-41D4-A716-446655440000\n",
		"product_name":   "ProLiant DL380 Gen10\n",
		"sys_vendor":     "To Be Filled By O.E.M.\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dmiDir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	ifaces := []net.Interface{
		{Name: "lo", Flags: net.FlagLoopback, HardwareAddr: net.HardwareAddr{0x00, 0x00, 0x00, 0x00, 0x00, 0x01}},
		{Name: "docker0", HardwareAddr: net.HardwareAddr{0x02, 0x42, 0xac, 0x11, 0x00, 0x01}},
		{Name: "veth1234", HardwareAddr: net.HardwareAddr{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x11}},
		{Name: "eth1", HardwareAddr: net.HardwareAddr{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x02}},
		{Name: "eth0", HardwareAddr: net.HardwareAddr{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x01}},
	}

	fp := collectHardwareFingerprintFrom("linux", dmiDir, func() ([]net.Interface, error) {
		return ifaces, nil
	})
	if fp["productSerial"] != "SN-998877" || fp["productName"] != "ProLiant DL380 Gen10" {
		t.Fatalf("unexpected DMI values: %#v", fp)
	}
	if _, hasPlaceholder := fp["sysVendor"]; hasPlaceholder {
		t.Fatalf("placeholder sysVendor should be omitted: %#v", fp)
	}
	macs, _ := fp["macAddresses"].([]string)
	if !slices.Equal(macs, []string{"aa:bb:cc:dd:ee:01", "aa:bb:cc:dd:ee:02"}) {
		t.Fatalf("macAddresses = %#v", macs)
	}
}

func TestCollectHardwareFingerprintNonLinuxAndErrorsFailOpen(t *testing.T) {
	dmiDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dmiDir, "product_serial"), []byte("SN-1"), 0o600)

	fp := collectHardwareFingerprintFrom("darwin", dmiDir, func() ([]net.Interface, error) {
		return nil, errors.New("permission denied")
	})
	if fp != nil {
		t.Fatalf("expected nil fingerprint when non-linux and iface error, got %#v", fp)
	}
}

func TestDockerRuntimePayloadDoesNotFailWithoutFingerprint(t *testing.T) {
	payload := dockerRuntimePayload(context.Background(), cfgpkg.ControlPlaneConfig{
		AgentID:         "agent-1",
		RuntimeEndpoint: "https://docker-host.internal:2376",
	}, map[string]any{"progress": 50})
	if payload["agentId"] != "agent-1" || payload["progress"] != 50 {
		t.Fatalf("payload = %#v", payload)
	}
}
