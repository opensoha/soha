package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadConfigReadsHelmEnvironmentContract(t *testing.T) {
	env := map[string]string{
		"SOHA_NETWORK_RELAY_LISTEN_TLS_TCP":                    "0.0.0.0:8443",
		"SOHA_NETWORK_RELAY_LISTEN_UDP":                        "0.0.0.0:51821",
		"SOHA_NETWORK_RELAY_HEALTH_LISTEN":                     "0.0.0.0:8091",
		"SOHA_NETWORK_RELAY_TLS_CERT_FILE":                     "/tls/tls.crt",
		"SOHA_NETWORK_RELAY_TLS_KEY_FILE":                      "/tls/tls.key",
		"SOHA_NETWORK_RELAY_TICKET_PUBLIC_KEY_FILE":            "/tls/ticket.pub",
		"SOHA_NETWORK_RELAY_RATE_LIMIT_MAX_PACKETS_PER_SECOND": "100",
		"SOHA_NETWORK_RELAY_RATE_LIMIT_MAX_BYTES_PER_SECOND":   "65536",
		"SOHA_NETWORK_RELAY_RATE_LIMIT_MAX_PAIRS":              "32",
	}
	cfg, err := loadConfig(func(key string) string { return env[key] })
	if err != nil {
		t.Fatal(err)
	}
	if cfg.listenTLSTCP != "0.0.0.0:8443" || cfg.listenUDP != "0.0.0.0:51821" || cfg.healthListen != "0.0.0.0:8091" ||
		cfg.certFile != "/tls/tls.crt" || cfg.keyFile != "/tls/tls.key" || cfg.ticketPublicKeyFile != "/tls/ticket.pub" ||
		cfg.maxPacketsPerSecond != 100 || cfg.maxBytesPerSecond != 65536 || cfg.maxPairs != 32 {
		t.Fatalf("config = %#v", cfg)
	}
}

func TestLoadConfigRequiresListenerKeyAndTLSMaterial(t *testing.T) {
	base := map[string]string{
		"SOHA_NETWORK_RELAY_LISTEN_TLS_TCP":         "0.0.0.0:8443",
		"SOHA_NETWORK_RELAY_TICKET_PUBLIC_KEY_FILE": "/tls/ticket.pub",
		"SOHA_NETWORK_RELAY_TLS_CERT_FILE":          "/tls/tls.crt",
		"SOHA_NETWORK_RELAY_TLS_KEY_FILE":           "/tls/tls.key",
	}
	for name, mutate := range map[string]func(map[string]string){
		"no listener":   func(env map[string]string) { delete(env, "SOHA_NETWORK_RELAY_LISTEN_TLS_TCP") },
		"no ticket key": func(env map[string]string) { delete(env, "SOHA_NETWORK_RELAY_TICKET_PUBLIC_KEY_FILE") },
		"no TLS cert":   func(env map[string]string) { delete(env, "SOHA_NETWORK_RELAY_TLS_CERT_FILE") },
		"bad limit":     func(env map[string]string) { env["SOHA_NETWORK_RELAY_RATE_LIMIT_MAX_PAIRS"] = "0" },
	} {
		t.Run(name, func(t *testing.T) {
			env := map[string]string{}
			for key, value := range base {
				env[key] = value
			}
			mutate(env)
			if _, err := loadConfig(func(key string) string { return env[key] }); err == nil {
				t.Fatal("expected configuration error")
			}
		})
	}
}

func TestLoadPublicKeyAcceptsBase64AndPKIXPEM(t *testing.T) {
	publicKey, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	rawPath := filepath.Join(directory, "raw.pub")
	if err := os.WriteFile(rawPath, []byte(base64.StdEncoding.EncodeToString(publicKey)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	restored, err := loadPublicKey(rawPath)
	if err != nil || !restored.Equal(publicKey) {
		t.Fatalf("loadPublicKey(raw) = %v, %v", restored, err)
	}
}
