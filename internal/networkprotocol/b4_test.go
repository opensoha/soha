package networkprotocol

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestB4ConfigurationRoundTripsThroughRuntimeSchema(t *testing.T) {
	schemas, err := CompileSchemas()
	if err != nil {
		t.Fatal(err)
	}
	observedAt := time.Date(2026, 9, 2, 8, 0, 0, 0, time.UTC)
	validUntil := observedAt.Add(5 * time.Minute)
	desired := ConfigurationDesired{
		ConfigurationVersion: 1,
		PolicyVersion:        1,
		ValidUntil:           validUntil,
		AccessProfile:        "full",
		ProtectedResourceIDs: []string{},
		NetworkLeases:        []NetworkLease{},
		ResourceLeases:       []ResourceLease{},
		WireGuard: &WireGuardConfiguration{
			Role:                   "gateway",
			InterfaceName:          "soha0",
			PublicKey:              "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			Addresses:              []string{"100.96.10.1/32"},
			ListenPort:             51820,
			MTU:                    1380,
			RoutingMode:            "routed",
			FirewallDefault:        "deny",
			Peers:                  []WireGuardPeer{},
			Routes:                 []string{"10.20.0.0/16"},
			DNSServers:             []string{"10.20.0.53"},
			FirewallRules:          []WireGuardFirewallRule{},
			RoutingFlavor:          "split",
			CoexistencePolicy:      "intersection",
			InterceptionPreference: "routing",
			WildcardDomains:        []string{"*.corp.internal"},
			SplitDNSRules: []SplitDNSRule{{
				Kind:        "wildcard_domain",
				Domain:      "*.corp.internal",
				Nameservers: []string{"10.20.0.53"},
				SiteID:      "site-a",
			}},
			SubnetMappings: []WireGuardSubnetMapping{{
				SiteID:            "site-a",
				RealCIDR:          "192.168.1.0/24",
				VirtualCIDR:       "100.96.1.0/24",
				PrimaryForRawCIDR: true,
			}},
		},
		VPNConnectivity: &WireGuardPathPlan{
			Version: WireGuardPeerPathVersion,
			Peers: []WireGuardPathGrant{{
				Scope: WireGuardPathScope{
					DeploymentID:  "lab",
					SessionID:     "session-1",
					PairID:        "pair-1",
					PeerRuntimeID: "gateway-site-a",
					LeaseID:       "lease-1",
					PolicyEpoch:   2,
					ValidUntil:    validUntil,
				},
				Relay: &WireGuardPathRelay{
					RelayID:    "relay-a",
					Transports: []string{"tls_tcp"},
					TicketRef:  "ticket-1",
				},
				Candidates: []string{"203.0.113.10:51820", "[2001:db8::10]:51820"},
			}},
		},
	}
	if err := schemas.ValidateRuntime(runtimeEnvelope(t, observedAt, validUntil, "gateway", MessageConfiguration, desired)); err != nil {
		t.Fatalf("valid B4 configuration rejected: %v", err)
	}

	bareWildcard := desired
	wireGuard := *desired.WireGuard
	wireGuard.WildcardDomains = []string{"*"}
	bareWildcard.WireGuard = &wireGuard
	if err := schemas.ValidateRuntime(runtimeEnvelope(t, observedAt, validUntil, "gateway", MessageConfiguration, bareWildcard)); err == nil {
		t.Fatal("bare wildcard domain must fail schema validation")
	}

	rtt := 12.5
	applied := ConfigurationApplied{
		ConfigurationVersion: 1,
		PolicyVersion:        1,
		Status:               "applied",
		ReadbackHash:         "sha256:" + strings.Repeat("9", 64),
		VPNConnectivity: &WireGuardPathReadback{
			Version: WireGuardPeerPathVersion,
			Peers: []WireGuardPathObservation{{
				PairID:      "pair-1",
				PolicyEpoch: 2,
				Mode:        WireGuardPathModeDirect,
				ObservedAt:  observedAt,
				RTTMillis:   &rtt,
			}},
		},
	}
	if err := schemas.ValidateRuntime(runtimeEnvelope(t, observedAt, validUntil, "endpoint", MessageConfigurationApply, applied)); err != nil {
		t.Fatalf("valid B4 readback rejected: %v", err)
	}
}

func runtimeEnvelope(t *testing.T, occurredAt, expiresAt time.Time, runtimeKind, messageType string, payload any) []byte {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(RuntimeMessage{
		SchemaVersion: RuntimeSchemaVersion,
		MessageID:     "message-b4-1",
		MessageType:   messageType,
		ProducerID:    "network-control",
		RuntimeID:     "runtime-b4",
		RuntimeKind:   runtimeKind,
		OccurredAt:    occurredAt,
		ExpiresAt:     expiresAt,
		Payload:       body,
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
