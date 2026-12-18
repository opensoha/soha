package sohacli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHighFrequencyOpsAlignmentCommands(t *testing.T) {
	type capturedCall struct {
		Method string
		Path   string
		Query  string
		Body   map[string]any
	}
	var last capturedCall
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		last = capturedCall{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Body: body}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"ok": true, "path": r.URL.Path}})
	}))
	defer server.Close()

	configPath := writeTestConfig(t, server.URL)

	cases := []struct {
		name       string
		args       []string
		wantMethod string
		wantPath   string
		wantQuery  string
	}{
		{
			name:       "k8s overview",
			args:       []string{"k8s", "overview", "--cluster-id", "cluster-1", "--namespace", "prod", "--profile", "dev"},
			wantMethod: http.MethodGet,
			wantPath:   "/api/v1/clusters/cluster-1/workloads/overview",
			wantQuery:  "namespaces=prod",
		},
		{
			name:       "k8s tls-certs list",
			args:       []string{"k8s", "tls-certs", "list", "--cluster-id", "cluster-1", "--profile", "dev"},
			wantMethod: http.MethodGet,
			wantPath:   "/api/v1/clusters/cluster-1/network/tls-certificates",
		},
		{
			name:       "k8s tls-certs list scoped",
			args:       []string{"k8s", "tls-certs", "list", "--cluster-id", "cluster-1", "--namespace", "prod", "--profile", "dev"},
			wantMethod: http.MethodGet,
			wantPath:   "/api/v1/clusters/cluster-1/network/tls-certificates",
			wantQuery:  "namespaces=prod",
		},
		{
			name:       "k8s tls-certs retry",
			args:       []string{"k8s", "tls-certs", "retry", "api-tls", "--cluster-id", "cluster-1", "--namespace", "default", "--yes", "--profile", "dev"},
			wantMethod: http.MethodPost,
			wantPath:   "/api/v1/clusters/cluster-1/network/tls-certificates/default/api-tls/retry",
		},
		{
			name:       "k8s tls-certs secret-cert",
			args:       []string{"k8s", "tls-certs", "secret-cert", "api-tls", "--cluster-id", "cluster-1", "--namespace", "prod", "--profile", "dev"},
			wantMethod: http.MethodGet,
			wantPath:   "/api/v1/clusters/cluster-1/configuration/secrets/api-tls/certificate",
			wantQuery:  "namespace=prod",
		},
		{
			name:       "k8s finops",
			args:       []string{"k8s", "finops", "Deployment", "api", "--cluster-id", "cluster-1", "--namespace", "prod", "--window", "7d", "--profile", "dev"},
			wantMethod: http.MethodGet,
			wantPath:   "/api/v1/clusters/cluster-1/workloads/Deployment/api/finops",
			wantQuery:  "namespace=prod&window=7d",
		},
		{
			name:       "network-access vpn dashboard",
			args:       []string{"network-access", "vpn", "dashboard", "--profile", "dev"},
			wantMethod: http.MethodGet,
			wantPath:   "/api/v1/network-access/vpn/dashboard",
		},
		{
			name:       "network-access vpn profiles publish",
			args:       []string{"network-access", "vpn", "profiles", "publish", "prof-1", "--yes", "--profile", "dev"},
			wantMethod: http.MethodPost,
			wantPath:   "/api/v1/network-access/vpn/profiles/prof-1/publish",
		},
		{
			name:       "network-access onboarding admin-requests approve",
			args:       []string{"network-access", "onboarding", "admin-requests", "approve", "req-1", "--yes", "--profile", "dev"},
			wantMethod: http.MethodPost,
			wantPath:   "/api/v1/network-access/endpoint-onboarding/admin/requests/req-1/approve",
		},
		{
			name:       "network-access response events restore",
			args:       []string{"network-access", "response", "events", "restore", "evt-1", "--yes", "--profile", "dev"},
			wantMethod: http.MethodPost,
			wantPath:   "/api/v1/network-access/endpoint-response-events/evt-1/restore",
		},
		{
			name:       "network-access proxy-instances close-connection",
			args:       []string{"network-access", "proxy-instances", "close-connection", "inst-1", "conn-9", "--yes", "--profile", "dev"},
			wantMethod: http.MethodPost,
			wantPath:   "/api/v1/network-access/proxy-instances/inst-1/connections/conn-9/close",
		},
		{
			name:       "host settings rotate-gateway-token",
			args:       []string{"host", "settings", "rotate-gateway-token", "--yes", "--profile", "dev"},
			wantMethod: http.MethodPost,
			wantPath:   "/api/v1/app-hosting/settings/gateway-token/rotate",
		},
		{
			name:       "host approvals approve",
			args:       []string{"host", "approvals", "approve", "apr-1", "--reason", "approved", "--yes", "--profile", "dev"},
			wantMethod: http.MethodPost,
			wantPath:   "/api/v1/app-hosting/approvals/apr-1/approve",
		},
		{
			name:       "host suspend",
			args:       []string{"host", "suspend", "app-1", "--reason", "policy", "--yes", "--profile", "dev"},
			wantMethod: http.MethodPost,
			wantPath:   "/api/v1/app-hosting/apps/app-1/suspend",
		},
		{
			name:       "host transfer",
			args:       []string{"host", "transfer", "app-1", "--new-owner-user-id", "usr-2", "--yes", "--profile", "dev"},
			wantMethod: http.MethodPost,
			wantPath:   "/api/v1/app-hosting/apps/app-1/transfer",
		},
		{
			name:       "host logs",
			args:       []string{"host", "logs", "app-1", "--revision", "rev-3", "--tail", "100", "--profile", "dev"},
			wantMethod: http.MethodGet,
			wantPath:   "/api/v1/app-hosting/apps/app-1/revisions/rev-3/logs",
			wantQuery:  "tail=100",
		},
		{
			name:       "host runtime-usage",
			args:       []string{"host", "runtime-usage", "app-1", "--profile", "dev"},
			wantMethod: http.MethodGet,
			wantPath:   "/api/v1/app-hosting/apps/app-1/runtime-usage",
		},
		{
			name:       "host portal list",
			args:       []string{"host", "portal", "list", "--query", "ops", "--limit", "10", "--profile", "dev"},
			wantMethod: http.MethodGet,
			wantPath:   "/api/v1/app-hosting/portal/apps",
			wantQuery:  "limit=10&query=ops",
		},
		{
			name:       "delivery applications runtime-summary",
			args:       []string{"delivery", "applications", "runtime-summary", "app-1", "--application-environment-id", "env-1", "--profile", "dev"},
			wantMethod: http.MethodGet,
			wantPath:   "/api/v1/applications/app-1/application-environments/env-1/runtime-summary",
		},
		{
			name:       "delivery applications pods",
			args:       []string{"delivery", "applications", "pods", "app-1", "--application-environment-id", "env-1", "--service-id", "svc-1", "--profile", "dev"},
			wantMethod: http.MethodGet,
			wantPath:   "/api/v1/applications/app-1/application-environments/env-1/services/svc-1/pods",
		},
		{
			name:       "delivery applications service-directory",
			args:       []string{"delivery", "applications", "service-directory", "app-1", "--profile", "dev"},
			wantMethod: http.MethodGet,
			wantPath:   "/api/v1/applications/app-1/service-directory",
		},
		{
			name:       "delivery template-updates targets",
			args:       []string{"delivery", "template-updates", "targets", "--profile", "dev"},
			wantMethod: http.MethodGet,
			wantPath:   "/api/v1/delivery/template-updates/targets",
		},
		{
			name:       "portal inbox list",
			args:       []string{"portal", "inbox", "list", "--status", "pending", "--profile", "dev"},
			wantMethod: http.MethodGet,
			wantPath:   "/api/v1/portal/inbox",
			wantQuery:  "status=pending",
		},
		{
			name:       "portal onboarding get",
			args:       []string{"portal", "onboarding", "get", "--profile", "dev"},
			wantMethod: http.MethodGet,
			wantPath:   "/api/v1/portal/onboarding",
		},
		{
			name:       "ai mesh inquiries list",
			args:       []string{"ai", "mesh", "inquiries", "list", "--profile", "dev"},
			wantMethod: http.MethodGet,
			wantPath:   "/api/v1/copilot/assistant-mesh/inquiries",
		},
		{
			name:       "ai mesh assets action",
			args:       []string{"ai", "mesh", "assets", "action", "asset-1", "publish", "--yes", "--profile", "dev"},
			wantMethod: http.MethodPost,
			wantPath:   "/api/v1/copilot/assistant-mesh/assets/asset-1/actions/publish",
		},
		{
			name:       "ai mesh delegations approve",
			args:       []string{"ai", "mesh", "delegations", "approve", "del-1", "--yes", "--profile", "dev"},
			wantMethod: http.MethodPost,
			wantPath:   "/api/v1/copilot/assistant-mesh/delegations/del-1/approve",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			code := Run(context.Background(), tc.args, Runtime{
				ConfigPath: configPath,
				Out:        &out,
				Err:        &errOut,
				HTTPClient: server.Client(),
			})
			if code != 0 {
				t.Fatalf("expected exit 0, got %d; stderr=%s stdout=%s", code, errOut.String(), out.String())
			}
			if last.Method != tc.wantMethod || last.Path != tc.wantPath {
				t.Fatalf("request = %s %s, want %s %s", last.Method, last.Path, tc.wantMethod, tc.wantPath)
			}
			if tc.wantQuery != "" && last.Query != tc.wantQuery {
				t.Fatalf("query = %q, want %q", last.Query, tc.wantQuery)
			}
		})
	}
}

func TestBashCompletionRecursesToThirdLevelSubcommands(t *testing.T) {
	script := buildBashCompletionScript()
	for _, want := range []string{
		`if [[ $COMP_CWORD -ge 4 && "${COMP_WORDS[2]}" == "assistant" && "${COMP_WORDS[3]}" == "environment" ]]; then`,
		`if [[ $COMP_CWORD -ge 4 && "${COMP_WORDS[2]}" == "vpn" && "${COMP_WORDS[3]}" == "profiles" ]]; then`,
		`if [[ $COMP_CWORD -ge 4 && "${COMP_WORDS[2]}" == "mesh" && "${COMP_WORDS[3]}" == "inquiries" ]]; then`,
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("bash completion script missing 3rd-level rule %q", want)
		}
	}
}
