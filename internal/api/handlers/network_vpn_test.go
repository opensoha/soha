package handlers

import (
	"testing"

	api "github.com/opensoha/soha/contracts/gen/go/sohaapi"
)

func TestVPNProfileConfigFallsBackToFlattenedB4Mirrors(t *testing.T) {
	input := api.NetworkVPNProfileInput{
		Configuration:          api.NetworkVPNProfileConfig{Name: "profile-a"},
		RoutingMode:            api.NetworkVPNRoutingMode("global"),
		CoexistencePolicy:      api.NetworkVPNCoexistencePolicy("intersection"),
		InterceptionPreference: api.NetworkVPNInterceptionPreference("tun"),
		SubnetMappings: []api.NetworkVPNSubnetMapping{{
			SiteID: "site-a", RealCidr: "192.168.1.0/24", VirtualCidr: "100.96.1.0/24", PrimaryForRawCidr: true,
		}},
	}
	config := vpnProfileConfig(input)
	if config.RoutingMode != "global" || config.CoexistencePolicy != "intersection" || config.InterceptionPreference != "tun" {
		t.Fatalf("flattened B4 mirrors not applied: %#v", config)
	}
	if len(config.SubnetMappings) != 1 {
		t.Fatalf("flattened subnet mappings not applied: %#v", config.SubnetMappings)
	}
	mapping := config.SubnetMappings[0]
	if mapping.SiteID != "site-a" || mapping.RealCIDR != "192.168.1.0/24" || mapping.VirtualCIDR != "100.96.1.0/24" || !mapping.PrimaryForRawCIDR {
		t.Fatalf("subnet mapping mismatch: %#v", mapping)
	}
}

func TestVPNProfileConfigPrefersNestedB4Fields(t *testing.T) {
	input := api.NetworkVPNProfileInput{
		Configuration: api.NetworkVPNProfileConfig{
			Name:                   "profile-a",
			RoutingMode:            api.NetworkVPNRoutingMode("split"),
			CoexistencePolicy:      api.NetworkVPNCoexistencePolicy("vpn_global_priority"),
			InterceptionPreference: api.NetworkVPNInterceptionPreference("routing"),
			SubnetMappings:         []api.NetworkVPNSubnetMapping{{RealCidr: "10.0.0.0/8", VirtualCidr: "100.64.0.0/8"}},
		},
		RoutingMode:            api.NetworkVPNRoutingMode("global"),
		CoexistencePolicy:      api.NetworkVPNCoexistencePolicy("intersection"),
		InterceptionPreference: api.NetworkVPNInterceptionPreference("tun"),
		SubnetMappings:         []api.NetworkVPNSubnetMapping{{RealCidr: "192.168.1.0/24", VirtualCidr: "100.96.1.0/24"}},
	}
	config := vpnProfileConfig(input)
	if config.RoutingMode != "split" || config.CoexistencePolicy != "vpn_global_priority" || config.InterceptionPreference != "routing" {
		t.Fatalf("nested B4 fields were not authoritative: %#v", config)
	}
	if len(config.SubnetMappings) != 1 || config.SubnetMappings[0].RealCIDR != "10.0.0.0/8" {
		t.Fatalf("nested subnet mappings were not authoritative: %#v", config.SubnetMappings)
	}
}
