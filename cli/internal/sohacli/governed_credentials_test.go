package sohacli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
)

func TestGovernedCredentialMintingFailsClosedAcrossServerVersions(t *testing.T) {
	for _, serviceAccount := range []bool{false, true} {
		for _, rotate := range []bool{false, true} {
			for _, scenario := range []string{"supported", "missing-capability", "capability-error", "downgraded-mode", "wrong-prefix", "changed-binding", "ordinary"} {
				name := scenario
				if serviceAccount {
					name += "/service"
				} else {
					name += "/personal"
				}
				if rotate {
					name += "/rotate"
				} else {
					name += "/create"
				}
				t.Run(name, func(t *testing.T) {
					binding := map[string]any{"mode": "gateway_only", "aiClientId": "codex", "skillId": "k8s-sre"}
					var accessMode any = "gateway_only"
					if scenario == "ordinary" {
						accessMode = "standard"
						binding = nil
					}
					var unifiedWrites, legacyGovernedWrites, optionsCalls, revocations atomic.Int32
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						w.Header().Set("Content-Type", "application/json")
						if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/auth/cli/options") {
							optionsCalls.Add(1)
							if scenario == "capability-error" {
								w.WriteHeader(503)
								return
							}
							_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"supportsGovernedAI": scenario != "missing-capability"}})
							return
						}
						if r.Method == http.MethodGet {
							item := map[string]any{"id": "previous", "accessMode": accessMode}
							if binding != nil {
								item["governedAI"] = binding
							}
							_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{item}})
							return
						}
						if strings.HasSuffix(r.URL.Path, "/revoke") {
							revocations.Add(1)
							_, _ = w.Write([]byte(`{"status":"ok"}`))
							return
						}
						if strings.Contains(r.URL.Path, "/governed-credentials/") {
							legacyGovernedWrites.Add(1)
						} else {
							unifiedWrites.Add(1)
						}
						prefix := "soha_pat_test"
						if serviceAccount {
							prefix = "soha_sat_test"
						}
						if scenario == "wrong-prefix" {
							prefix = "soha_gpat_legacy"
						}
						respMode := accessMode
						respBinding := binding
						if scenario == "downgraded-mode" {
							respMode = "standard"
							respBinding = nil
						}
						if scenario == "changed-binding" {
							respBinding = map[string]any{"mode": "gateway_only", "aiClientId": "spoofed", "skillId": "k8s-sre"}
						}
						tokenResp := map[string]any{"id": "new", "tokenPrefix": prefix, "accessMode": respMode}
						if respBinding != nil {
							tokenResp["governedAI"] = respBinding
						}
						_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"token": tokenResp, "value": prefix + "secret-never-print"}})
					}))
					defer server.Close()
					client := APIClient{ServerURL: server.URL, Client: server.Client(), Token: "management-test-key"}
					payload := map[string]any{"name": "test"}
					if scenario != "ordinary" {
						payload["accessMode"] = "gateway_only"
						payload["governedAI"] = binding
					}
					var err error
					if rotate {
						kind := "personal_access_token"
						if serviceAccount {
							kind = "service_account_token"
						}
						_, err = client.RotateGatewayCredential(t.Context(), kind, "previous", sohaapi.TokenRotationInput{})
					} else if serviceAccount {
						_, err = client.CreateServiceAccountToken(t.Context(), "account", payload, nil)
					} else {
						_, err = client.CreatePersonalAccessToken(t.Context(), payload, nil)
					}
					wantSuccess := scenario == "supported" || scenario == "ordinary"
					if (err == nil) != wantSuccess {
						t.Fatalf("result for %s: %v", name, err)
					}
					if err != nil && strings.Contains(err.Error(), "secret-never-print") {
						t.Fatal("one-time secret leaked in an error")
					}
					if legacyGovernedWrites.Load() != 0 {
						t.Fatal("deprecated /governed-credentials/ route was called")
					}
					if scenario == "ordinary" {
						if unifiedWrites.Load() != 1 || optionsCalls.Load() != 0 {
							t.Fatal("ordinary credential behavior changed")
						}
					} else {
						if optionsCalls.Load() != 1 {
							t.Fatal("missing capability check for governed credential")
						}
						blocked := scenario == "missing-capability" || scenario == "capability-error"
						if (unifiedWrites.Load() == 0) != blocked {
							t.Fatal("capability failure did not stop minting")
						}
					}
					wantRevoke := scenario == "downgraded-mode" || scenario == "wrong-prefix" || scenario == "changed-binding"
					if (revocations.Load() == 1) != wantRevoke {
						t.Fatalf("unexpected revocation count %d for %s (wantRevoke=%v)", revocations.Load(), name, wantRevoke)
					}
				})
			}
		}
	}
}

func TestGovernedKeyImportUsesServerBoundIdentity(t *testing.T) {
	for _, spoof := range []bool{false, true} {
		t.Run(map[bool]string{false: "bound", true: "spoofed"}[spoof], func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"data":{"credentialKind":"personal_access_token","accessMode":"gateway_only","subjectType":"user","subjectId":"u","displayName":"test","governedAI":{"mode":"gateway_only","aiClientId":"codex","skillId":"k8s-sre"}}}`))
			}))
			defer server.Close()
			path := authV2ConfigPath(t)
			var out, stderr bytes.Buffer
			args := []string{"login", "--server", server.URL, "--profile", "local", "--with-token", "--credential-store", "file"}
			if spoof {
				args = append(args, "--ai-client-id", "other")
			}
			code := Run(t.Context(), args, Runtime{ConfigPath: path, In: strings.NewReader("soha_pat_synthetic-test\n"), Out: &out, Err: &stderr})
			if spoof {
				if code == 0 || !strings.Contains(stderr.String(), "governed_ai_identity_mismatch") {
					t.Fatal("spoofed client binding was accepted")
				}
				return
			}
			if code != 0 {
				t.Fatalf("import failed: %s", stderr.String())
			}
			cfg, err := loadConfig(path)
			if err != nil || cfg.Profiles["local"].AccessMode != "gateway_only" || cfg.Profiles["local"].AIClientID != "codex" || cfg.Profiles["local"].SkillID != "k8s-sre" {
				t.Fatalf("server binding was not used in the saved profile: %+v %v", cfg.Profiles["local"], err)
			}
			if strings.Contains(out.String(), "synthetic-test") || strings.Contains(stderr.String(), "synthetic-test") {
				t.Fatal("Key was printed")
			}
		})
	}
}

func TestGovernedDeviceLoginAndMCPRequireGoverned(t *testing.T) {
	var capturedCreate sohaapi.CLIDeviceAuthorizationCreateRequest
	var serverURL string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/auth/cli/options"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"enabled":                  true,
					"supportsGovernedAI":       true,
					"protocolVersion":          2,
					"supportedMethods":         []string{"device_code", "key"},
					"verificationOrigin":       serverURL,
					"deviceCodeExpiresIn":      300,
					"interval":                 1,
					"sessionIdleExpiresIn":     3600,
					"sessionAbsoluteExpiresIn": 86400,
				},
			})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/auth/cli/device-authorizations"):
			_ = json.NewDecoder(r.Body).Decode(&capturedCreate)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"grantId":         uuid.NewString(),
					"deviceCode":      strings.Repeat("d", 43),
					"userCode":        "123456",
					"verificationUri": serverURL + "/auth/device#handle=" + strings.Repeat("h", 43),
					"expiresIn":       300,
					"expiresAt":       time.Now().UTC().Add(5 * time.Minute),
					"interval":        1,
				},
			})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/auth/cli/device-token"):
			now := time.Now().UTC()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"user": map[string]any{"userId": "u-1", "userName": "Ada"},
					"tokens": map[string]any{
						"accessToken":              "jwt-access-token",
						"refreshToken":             "soha_cr_refresh-token",
						"tokenType":                "Bearer",
						"expiresAt":                now.Add(15 * time.Minute),
						"expiresIn":                900,
						"credentialKind":           "session",
						"protocolVersion":          2,
						"sessionId":                uuid.NewString(),
						"refreshExpiresAt":         now.Add(time.Hour),
						"sessionAbsoluteExpiresAt": now.Add(24 * time.Hour),
					},
				},
			})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/auth/context"):
			if r.Header.Get("Authorization") == "Bearer standard-token" {
				_, _ = w.Write([]byte(`{"data":{"credentialKind":"personal_access_token","accessMode":"standard","subjectType":"user","subjectId":"u-1","displayName":"Ada"}}`))
				return
			}
			_, _ = w.Write([]byte(`{"data":{"credentialKind":"session","accessMode":"gateway_only","subjectType":"user","subjectId":"u-1","displayName":"Ada","governedAI":{"mode":"gateway_only","aiClientId":"codex","skillId":"soha"}}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	serverURL = server.URL

	path := authV2ConfigPath(t)
	var out, stderr bytes.Buffer
	code := Run(t.Context(), []string{
		"login", "--server", server.URL, "--profile", "codex",
		"--governed-ai", "--ai-client-id", "codex", "--skill-id", "soha",
		"--device-code", "--no-browser", "--credential-store", "file",
	}, Runtime{ConfigPath: path, In: strings.NewReader(""), Out: &out, Err: &stderr})
	if code != 0 {
		t.Fatalf("governed device login failed (code %d): %s", code, stderr.String())
	}
	if capturedCreate.AccessMode != sohaapi.CredentialAccessModeGatewayOnly || capturedCreate.GovernedAI == nil || capturedCreate.GovernedAI.AIClientID != "codex" || capturedCreate.GovernedAI.SkillID != "soha" {
		t.Fatalf("device create request missing governedAI binding: %+v", capturedCreate)
	}
	if !strings.Contains(out.String(), "Mode: gateway_only (AI client=codex, skill=soha)") {
		t.Fatalf("device login output missing governed mode summary: %s", out.String())
	}
	cfg, err := loadConfig(path)
	if err != nil || cfg.Profiles["codex"].AccessMode != "gateway_only" || cfg.Profiles["codex"].AIClientID != "codex" || cfg.Profiles["codex"].SkillID != "soha" {
		t.Fatalf("governed profile metadata not persisted: %+v %v", cfg.Profiles["codex"], err)
	}

	// Standard credential is rejected by soha mcp --require-governed.
	standardCfg := writeTestConfigWithProfile(t, ProfileConfig{ServerURL: server.URL, AccessToken: "standard-token"})
	var mcpOut, mcpErr bytes.Buffer
	mcpCode := Run(t.Context(), []string{"mcp", "--profile", "dev", "--base-url", server.URL, "--require-governed"}, Runtime{
		ConfigPath: standardCfg,
		In:         strings.NewReader(""),
		Out:        &mcpOut,
		Err:        &mcpErr,
	})
	if mcpCode == 0 || !strings.Contains(mcpErr.String(), "governed_ai_required") {
		t.Fatalf("standard credential should be rejected by --require-governed: code=%d err=%s", mcpCode, mcpErr.String())
	}
}
