package config

import (
	"encoding/base64"
	"testing"
	"time"
)

func TestW5ValidateOutpostConfigRequiresHTTPSAndBoundedCacheTTL(t *testing.T) {
	pub := base64.StdEncoding.EncodeToString(make([]byte, 32))
	base := ControlPlaneConfig{
		Enabled:     true,
		BaseURL:     "https://soha.example.com",
		BearerToken: "token-1",
		Outpost: OutpostConfig{
			Enabled:          true,
			AgentID:          "agent-1",
			ProtocolVersion:  "v1",
			TrustKeyID:       "k1",
			TrustPublicKey:   pub,
			DecisionCacheTTL: 5 * time.Second,
		},
	}
	if err := validateOutpostConfig(base); err != nil {
		t.Fatalf("valid HTTPS outpost config err = %v", err)
	}
	httpRemote := base
	httpRemote.BaseURL = "http://soha.example.com"
	if err := validateOutpostConfig(httpRemote); err == nil {
		t.Fatal("non-loopback HTTP base_url accepted for outpost")
	}
	httpLoopback := base
	httpLoopback.BaseURL = "http://127.0.0.1:8080"
	if err := validateOutpostConfig(httpLoopback); err != nil {
		t.Fatalf("loopback HTTP base_url rejected: %v", err)
	}
	tooLongTTL := base
	tooLongTTL.Outpost.DecisionCacheTTL = 30 * time.Second
	if err := validateOutpostConfig(tooLongTTL); err == nil {
		t.Fatal("decision_cache_ttl > 10s accepted")
	}
}

func TestOutpostTrustedKeys(t *testing.T) {
	first := base64.StdEncoding.EncodeToString(make([]byte, 32))
	second := base64.StdEncoding.EncodeToString([]byte("12345678901234567890123456789012"))
	for _, test := range []struct {
		name   string
		config OutpostConfig
		want   int
	}{
		{"legacy", OutpostConfig{TrustKeyID: "old", TrustPublicKey: first}, 1},
		{"overlap", OutpostConfig{TrustKeyID: "old", TrustPublicKey: first, TrustPublicKeys: map[string]string{"new": second}}, 2},
		{"map only", OutpostConfig{TrustPublicKeys: map[string]string{"new": second}}, 1},
		{"same duplicate", OutpostConfig{TrustKeyID: "old", TrustPublicKey: first, TrustPublicKeys: map[string]string{"old": first}}, 1},
		{"conflicting duplicate", OutpostConfig{TrustKeyID: "old", TrustPublicKey: first, TrustPublicKeys: map[string]string{"old": second}}, 0},
		{"empty", OutpostConfig{}, 0},
		{"missing legacy ID", OutpostConfig{TrustPublicKey: first}, 0},
		{"malformed", OutpostConfig{TrustPublicKeys: map[string]string{"new": "bad"}}, 0},
		{"empty ID", OutpostConfig{TrustPublicKeys: map[string]string{"": first}}, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			keys, err := test.config.TrustedKeys()
			if (err != nil) != (test.want == 0) || len(keys) != test.want {
				t.Fatalf("keys=%d, error=%v, want %d", len(keys), err, test.want)
			}
		})
	}
}
