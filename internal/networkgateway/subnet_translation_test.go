package networkgateway

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/opensoha/soha/internal/networkprotocol"
)

func TestTranslateAddr1To1PreservesHostBits(t *testing.T) {
	tests := []struct {
		name string
		addr string
		from string
		to   string
		want string
	}{
		{"IPv4 host", "192.168.1.77", "192.168.1.0/24", "100.96.1.0/24", "100.96.1.77"},
		{"IPv4 first", "10.20.0.0", "10.20.0.0/16", "100.96.0.0/16", "100.96.0.0"},
		{"IPv6 host", "fd00:1::abcd", "fd00:1::/64", "fd00:96::/64", "fd00:96::abcd"},
		{"IPv6 high host bits", "fd00:1::1:2:3:4", "fd00:1::/64", "fd00:96::/64", "fd00:96::1:2:3:4"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, ok := TranslateAddr1To1(netip.MustParseAddr(test.addr), netip.MustParsePrefix(test.from), netip.MustParsePrefix(test.to))
			if !ok || got.String() != test.want {
				t.Fatalf("TranslateAddr1To1() = %v, %v; want %s", got, ok, test.want)
			}
		})
	}
	for _, test := range []struct{ addr, from, to string }{
		{"192.168.1.1", "192.168.1.0/24", "100.96.1.0/16"},
		{"192.168.1.1", "192.168.1.0/24", "fd00:96::/64"},
		{"10.20.0.1", "192.168.1.0/24", "100.96.1.0/24"},
		{"192.168.1.1", "192.168.1.5/24", "100.96.1.0/24"},
	} {
		if _, ok := TranslateAddr1To1(netip.MustParseAddr(test.addr), netip.MustParsePrefix(test.from), netip.MustParsePrefix(test.to)); ok {
			t.Fatalf("expected rejection for %+v", test)
		}
	}
}

func TestValidateGatewaySubnetMappingsRequiresPrimaryAcrossPeers(t *testing.T) {
	mappings := []networkprotocol.WireGuardSubnetMapping{
		{SiteID: "site-a", RealCIDR: "192.168.1.0/24", VirtualCIDR: "100.96.1.0/24", PrimaryForRawCIDR: true},
		{SiteID: "site-b", RealCIDR: "192.168.1.0/24", VirtualCIDR: "100.96.2.0/24"},
	}
	peers := map[string][]netip.Prefix{
		"runtime-a": {netip.MustParsePrefix("100.96.1.0/24")},
		"runtime-b": {netip.MustParsePrefix("100.96.2.0/24")},
	}
	if err := ValidateGatewaySubnetMappings(mappings, peers); err != nil {
		t.Fatalf("valid multi-peer mappings rejected: %v", err)
	}
	mappings[0].PrimaryForRawCIDR = false
	if err := ValidateGatewaySubnetMappings(mappings, peers); err == nil {
		t.Fatal("missing primary among peers was accepted")
	}
	mappings[0].PrimaryForRawCIDR = true
	mappings[1].VirtualCIDR = "100.96.3.0/24"
	if err := ValidateGatewaySubnetMappings(mappings, peers); err == nil || !strings.Contains(err.Error(), "not routed") {
		t.Fatalf("unrouted virtual CIDR error = %v", err)
	}
}

func TestSubnetTranslationNftRulesUseEqualRanges(t *testing.T) {
	rules, err := SubnetTranslationNftRules([]networkprotocol.WireGuardSubnetMapping{
		{RealCIDR: "192.168.1.0/24", VirtualCIDR: "100.96.1.0/24"},
		{RealCIDR: "fd00:1::/64", VirtualCIDR: "fd00:96::/64"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"ip daddr 100.96.1.0-100.96.1.255 dnat ip to 192.168.1.0-192.168.1.255",
		"ip saddr 192.168.1.0-192.168.1.255 snat ip to 100.96.1.0-100.96.1.255",
		"ip6 daddr fd00:96::-fd00:96::ffff:ffff:ffff:ffff dnat ip6 to fd00:1::-fd00:1::ffff:ffff:ffff:ffff",
		"ip6 saddr fd00:1::-fd00:1::ffff:ffff:ffff:ffff snat ip6 to fd00:96::-fd00:96::ffff:ffff:ffff:ffff",
	}
	if len(rules) != len(want) {
		t.Fatalf("rules = %#v", rules)
	}
	for index := range want {
		if rules[index] != want[index] {
			t.Fatalf("rule %d = %q want %q", index, rules[index], want[index])
		}
	}
}
