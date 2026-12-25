package runner

import (
	"net"
	"os"
	"runtime"
	"slices"
	"strings"
)

const defaultLinuxDMIDir = "/sys/class/dmi/id"

var dmiPlaceholderValues = map[string]bool{
	"none":                                 true,
	"n/a":                                  true,
	"na":                                   true,
	"default string":                       true,
	"to be filled by o.e.m.":               true,
	"not specified":                        true,
	"system serial number":                 true,
	"00000000-0000-0000-0000-000000000000": true,
}

var virtualInterfacePrefixes = []string{
	"lo",
	"docker",
	"veth",
	"br-",
	"virbr",
	"cni",
	"flannel",
	"cali",
	"tun",
	"tap",
	"wg",
	"tailscale",
	"podman",
	"kube",
}

func collectHardwareFingerprint() map[string]any {
	return collectHardwareFingerprintFrom(runtime.GOOS, defaultLinuxDMIDir, net.Interfaces)
}

func collectHardwareFingerprintFrom(goos, dmiDir string, listIfaces func() ([]net.Interface, error)) map[string]any {
	out := make(map[string]any)
	if strings.EqualFold(strings.TrimSpace(goos), "linux") && strings.TrimSpace(dmiDir) != "" {
		collectDMIValues(out, dmiDir)
	}
	if listIfaces != nil {
		if ifaces, err := listIfaces(); err == nil {
			if macs := collectPhysicalMACs(ifaces); len(macs) > 0 {
				out["macAddresses"] = macs
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func collectDMIValues(out map[string]any, dir string) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer func() { _ = root.Close() }()
	for _, field := range []struct {
		file string
		key  string
	}{
		{file: "product_serial", key: "productSerial"},
		{file: "product_uuid", key: "productUuid"},
		{file: "product_name", key: "productName"},
		{file: "sys_vendor", key: "sysVendor"},
	} {
		if value := readDMIValue(root, field.file); value != "" {
			out[field.key] = value
		}
	}
}

func readDMIValue(root *os.Root, name string) string {
	raw, err := root.ReadFile(name)
	if err != nil {
		return ""
	}
	val := strings.TrimSpace(string(raw))
	if val == "" || len(val) > 128 {
		return ""
	}
	if dmiPlaceholderValues[strings.ToLower(val)] {
		return ""
	}
	return val
}

func collectPhysicalMACs(ifaces []net.Interface) []string {
	seen := make(map[string]struct{}, len(ifaces))
	macs := make([]string, 0, len(ifaces))
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if len(iface.HardwareAddr) == 0 || isVirtualInterfaceName(iface.Name) {
			continue
		}
		mac := strings.ToLower(strings.TrimSpace(iface.HardwareAddr.String()))
		if mac == "" {
			continue
		}
		if _, exists := seen[mac]; exists {
			continue
		}
		seen[mac] = struct{}{}
		macs = append(macs, mac)
		if len(macs) >= 32 {
			break
		}
	}
	slices.Sort(macs)
	return macs
}

func isVirtualInterfaceName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return true
	}
	for _, prefix := range virtualInterfacePrefixes {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}
