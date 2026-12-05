package sohacli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestQ4MidFrequencyCLICommandsEndToEnd(t *testing.T) {
	type recordedReq struct {
		method string
		path   string
		query  string
		auth   string
		body   map[string]any
	}
	var got recordedReq
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = recordedReq{
			method: r.Method,
			path:   r.URL.Path,
			query:  r.URL.RawQuery,
			auth:   r.Header.Get("Authorization"),
		}
		if r.Body != nil {
			var decoded map[string]any
			if err := json.NewDecoder(r.Body).Decode(&decoded); err == nil {
				got.body = decoded
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"id":"ok-1","status":"ok"}}`))
	}))
	defer server.Close()

	rt := newOpsTestRuntime(t, server)

	cases := []struct {
		name       string
		args       []string
		wantMethod string
		wantPath   string
		wantQuery  string
	}{
		// 1. access (read-only)
		{name: "access users list", args: []string{"access", "users", "list", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/access/users"},
		{name: "access roles list", args: []string{"access", "roles", "list", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/access/roles"},
		{name: "access roles get", args: []string{"access", "roles", "get", "role-admin", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/access/roles/role-admin"},
		{name: "access teams list", args: []string{"access", "teams", "list", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/access/teams"},
		{name: "access policies list", args: []string{"access", "policies", "list", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/access/policies"},
		{name: "access permissions", args: []string{"access", "permissions", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/access/permissions"},
		{name: "access snapshot", args: []string{"access", "snapshot", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/access/permission-snapshot"},

		// 2. network-access infrastructure (sites, gateways, radius-pools)
		{name: "network-access sites list", args: []string{"network-access", "sites", "list", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/network-access/sites"},
		{name: "network-access sites get", args: []string{"network-access", "sites", "get", "site-1", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/network-access/sites/site-1"},
		{name: "network-access sites create", args: []string{"network-access", "sites", "create", "--input-json", `{"name":"hq"}`, "--yes", "--profile", "ops"}, wantMethod: http.MethodPost, wantPath: "/api/v1/network-access/sites"},
		{name: "network-access sites update", args: []string{"network-access", "sites", "update", "site-1", "--input-json", `{"name":"hq-v2"}`, "--yes", "--profile", "ops"}, wantMethod: http.MethodPut, wantPath: "/api/v1/network-access/sites/site-1"},
		{name: "network-access sites delete", args: []string{"network-access", "sites", "delete", "site-1", "--yes", "--profile", "ops"}, wantMethod: http.MethodDelete, wantPath: "/api/v1/network-access/sites/site-1"},
		{name: "network-access gateways list", args: []string{"network-access", "gateways", "list", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/network-access/gateways"},
		{name: "network-access gateways get", args: []string{"network-access", "gateways", "get", "gw-1", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/network-access/gateways/gw-1"},
		{name: "network-access gateways create", args: []string{"network-access", "gateways", "create", "--input-json", `{"name":"gw-hq"}`, "--yes", "--profile", "ops"}, wantMethod: http.MethodPost, wantPath: "/api/v1/network-access/gateways"},
		{name: "network-access gateways update", args: []string{"network-access", "gateways", "update", "gw-1", "--input-json", `{"name":"gw-hq2"}`, "--yes", "--profile", "ops"}, wantMethod: http.MethodPut, wantPath: "/api/v1/network-access/gateways/gw-1"},
		{name: "network-access radius-pools list", args: []string{"network-access", "radius-pools", "list", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/network-access/radius-pools"},
		{name: "network-access radius-pools options", args: []string{"network-access", "radius-pools", "options", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/network-access/radius-pools/options"},
		{name: "network-access radius-pools get", args: []string{"network-access", "radius-pools", "get", "pool-1", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/network-access/radius-pools/pool-1"},
		{name: "network-access radius-pools create", args: []string{"network-access", "radius-pools", "create", "--input-json", `{"name":"rad-1"}`, "--yes", "--profile", "ops"}, wantMethod: http.MethodPost, wantPath: "/api/v1/network-access/radius-pools"},
		{name: "network-access radius-pools configure", args: []string{"network-access", "radius-pools", "configure", "pool-1", "--input-json", `{"mode":"active"}`, "--yes", "--profile", "ops"}, wantMethod: http.MethodPut, wantPath: "/api/v1/network-access/radius-pools/pool-1/configuration"},
		{name: "network-access radius-pools control", args: []string{"network-access", "radius-pools", "control", "pool-1", "--input-json", `{"action":"reload"}`, "--yes", "--profile", "ops"}, wantMethod: http.MethodPost, wantPath: "/api/v1/network-access/radius-pools/pool-1/control"},

		// 3. observe oncall
		{name: "observe oncall schedules list", args: []string{"observe", "oncall", "schedules", "list", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/oncall/schedules"},
		{name: "observe oncall schedules create", args: []string{"observe", "oncall", "schedules", "create", "--input-json", `{"name":"primary"}`, "--yes", "--profile", "ops"}, wantMethod: http.MethodPost, wantPath: "/api/v1/oncall/schedules"},
		{name: "observe oncall schedules update", args: []string{"observe", "oncall", "schedules", "update", "sched-1", "--input-json", `{"name":"primary-2"}`, "--yes", "--profile", "ops"}, wantMethod: http.MethodPut, wantPath: "/api/v1/oncall/schedules/sched-1"},
		{name: "observe oncall rotations list", args: []string{"observe", "oncall", "rotations", "list", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/oncall/rotations"},
		{name: "observe oncall escalation-policies list", args: []string{"observe", "oncall", "escalation-policies", "list", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/oncall/escalation-policies"},
		{name: "observe oncall assignment-rules list", args: []string{"observe", "oncall", "assignment-rules", "list", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/oncall/assignment-rules"},
		{name: "observe oncall current", args: []string{"observe", "oncall", "current", "--ref", "sched-1", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/oncall/current", wantQuery: "ref=sched-1"},
		{name: "observe oncall resolve", args: []string{"observe", "oncall", "resolve", "--service", "api", "--severity", "critical", "--alert-category", "infra", "--alert-name", "HighCPU", "--role", "primary", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/oncall/resolve", wantQuery: "alertCategory=infra&alertName=HighCPU&role=primary&service=api&severity=critical"},
		{name: "observe oncall tasks", args: []string{"observe", "oncall", "tasks", "--limit", "25", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/oncall/tasks", wantQuery: "limit=25"},

		// 4. delivery build-templates & deployment-templates
		{name: "delivery build-templates list", args: []string{"delivery", "build-templates", "list", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/build-templates"},
		{name: "delivery build-templates get", args: []string{"delivery", "build-templates", "get", "bt-1", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/build-templates/bt-1"},
		{name: "delivery build-templates create", args: []string{"delivery", "build-templates", "create", "--input-json", `{"name":"go-build"}`, "--yes", "--profile", "ops"}, wantMethod: http.MethodPost, wantPath: "/api/v1/build-templates"},
		{name: "delivery build-templates update", args: []string{"delivery", "build-templates", "update", "bt-1", "--input-json", `{"name":"go-build-v2"}`, "--yes", "--profile", "ops"}, wantMethod: http.MethodPut, wantPath: "/api/v1/build-templates/bt-1"},
		{name: "delivery build-templates delete", args: []string{"delivery", "build-templates", "delete", "bt-1", "--yes", "--profile", "ops"}, wantMethod: http.MethodDelete, wantPath: "/api/v1/build-templates/bt-1"},
		{name: "delivery build-templates publish", args: []string{"delivery", "build-templates", "publish", "bt-1", "--expected-revision", "3", "--yes", "--profile", "ops"}, wantMethod: http.MethodPost, wantPath: "/api/v1/build-templates/bt-1/publish"},
		{name: "delivery build-templates usage", args: []string{"delivery", "build-templates", "usage", "bt-1", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/build-templates/bt-1/usage"},
		{name: "delivery build-templates versions", args: []string{"delivery", "build-templates", "versions", "bt-1", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/build-templates/bt-1/versions"},
		{name: "delivery build-templates version", args: []string{"delivery", "build-templates", "version", "bt-1", "--version", "3", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/build-templates/bt-1/versions/3"},
		{name: "delivery deployment-templates list", args: []string{"delivery", "deployment-templates", "list", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/deployment-templates"},
		{name: "delivery deployment-templates get", args: []string{"delivery", "deployment-templates", "get", "dt-1", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/deployment-templates/dt-1"},
		{name: "delivery deployment-templates create", args: []string{"delivery", "deployment-templates", "create", "--input-json", `{"name":"k8s-app"}`, "--yes", "--profile", "ops"}, wantMethod: http.MethodPost, wantPath: "/api/v1/deployment-templates"},
		{name: "delivery deployment-templates update", args: []string{"delivery", "deployment-templates", "update", "dt-1", "--input-json", `{"name":"k8s-app-v2"}`, "--yes", "--profile", "ops"}, wantMethod: http.MethodPut, wantPath: "/api/v1/deployment-templates/dt-1"},
		{name: "delivery deployment-templates delete", args: []string{"delivery", "deployment-templates", "delete", "dt-1", "--yes", "--profile", "ops"}, wantMethod: http.MethodDelete, wantPath: "/api/v1/deployment-templates/dt-1"},
		{name: "delivery deployment-templates publish", args: []string{"delivery", "deployment-templates", "publish", "dt-1", "--input-json", `{"expectedRevision":2}`, "--yes", "--profile", "ops"}, wantMethod: http.MethodPost, wantPath: "/api/v1/deployment-templates/dt-1/publish"},
		{name: "delivery deployment-templates versions", args: []string{"delivery", "deployment-templates", "versions", "dt-1", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/deployment-templates/dt-1/versions"},
		{name: "delivery deployment-templates version", args: []string{"delivery", "deployment-templates", "version", "dt-1", "--version", "2", "--profile", "ops"}, wantMethod: http.MethodGet, wantPath: "/api/v1/deployment-templates/dt-1/versions/2"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			runRT := rt
			runRT.Out = &out
			runRT.Err = &errOut
			got = recordedReq{}

			code := Run(context.Background(), tc.args, runRT)
			if code != 0 {
				t.Fatalf("Run(%v) exited %d, stderr=%s", tc.args, code, errOut.String())
			}
			if got.method != tc.wantMethod || got.path != tc.wantPath {
				t.Fatalf("request = %s %s, want %s %s", got.method, got.path, tc.wantMethod, tc.wantPath)
			}
			if tc.wantQuery != "" && got.query != tc.wantQuery {
				t.Fatalf("query = %q, want %q", got.query, tc.wantQuery)
			}
			if got.auth != "Bearer ops-secret-token" {
				t.Fatalf("Authorization = %q, want Bearer ops-secret-token", got.auth)
			}
			if tc.name == "delivery build-templates publish" && got.body["expectedRevision"] != float64(3) {
				t.Fatalf("build-templates publish body = %v, want expectedRevision=3", got.body)
			}
			if tc.name == "delivery deployment-templates publish" && got.body["expectedRevision"] != float64(2) {
				t.Fatalf("deployment-templates publish body = %v, want expectedRevision=2", got.body)
			}
			if tc.name == "network-access radius-pools control" && got.body["action"] != "reload" {
				t.Fatalf("radius-pools control body = %v, want action=reload", got.body)
			}
			if !strings.Contains(out.String(), `"ok-1"`) {
				t.Fatalf("unexpected stdout: %s", out.String())
			}
		})
	}
}

func TestQ4MidFrequencyCLIGuardsAndValidation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("guard test should not send HTTP request: %s %s", r.Method, r.URL.Path)
	}))
	defer server.Close()

	rt := newOpsTestRuntime(t, server)
	badCases := []struct {
		name string
		args []string
	}{
		{name: "access rejects mutation", args: []string{"access", "users", "delete", "u-1", "--profile", "ops"}},
		{name: "access roles get rejects path traversal", args: []string{"access", "roles", "get", "../admin", "--profile", "ops"}},
		{name: "network-access sites delete requires yes", args: []string{"network-access", "sites", "delete", "site-1", "--profile", "ops"}},
		{name: "observe oncall current requires ref", args: []string{"observe", "oncall", "current", "--profile", "ops"}},
		{name: "observe oncall tasks rejects bad limit", args: []string{"observe", "oncall", "tasks", "--limit", "500", "--profile", "ops"}},
		{name: "delivery build-templates version requires positive version", args: []string{"delivery", "build-templates", "version", "bt-1", "--version", "0", "--profile", "ops"}},
		{name: "delivery build-templates publish requires body or expected-revision", args: []string{"delivery", "build-templates", "publish", "bt-1", "--yes", "--profile", "ops"}},
		{name: "delivery deployment-templates publish rejects both expected-revision and input-json", args: []string{"delivery", "deployment-templates", "publish", "dt-1", "--expected-revision", "1", "--input-json", `{"expectedRevision":1}`, "--yes", "--profile", "ops"}},
		{name: "network-access radius-pools control requires body", args: []string{"network-access", "radius-pools", "control", "pool-1", "--yes", "--profile", "ops"}},
		{name: "delivery deployment-templates rejects unsupported usage", args: []string{"delivery", "deployment-templates", "usage", "dt-1", "--profile", "ops"}},
	}

	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			runRT := rt
			runRT.Out = &out
			runRT.Err = &errOut
			runRT.In = strings.NewReader("n\n")
			if code := Run(context.Background(), tc.args, runRT); code == 0 {
				t.Fatalf("expected non-zero exit code for %v", tc.args)
			}
		})
	}
}

func newOpsTestRuntime(t *testing.T, server *httptest.Server) Runtime {
	t.Helper()
	cfgPath := filepath.Join(t.TempDir(), "private", "config.json")
	cfg := Config{
		CurrentProfile: "ops",
		Profiles: map[string]ProfileConfig{
			"ops": {
				ServerURL:   server.URL,
				AccessToken: "ops-secret-token",
			},
		},
	}
	if err := saveConfig(cfgPath, cfg); err != nil {
		t.Fatalf("save test config: %v", err)
	}
	return Runtime{
		ConfigPath: cfgPath,
		In:         strings.NewReader(""),
		Out:        &bytes.Buffer{},
		Err:        &bytes.Buffer{},
		HTTPClient: server.Client(),
	}
}
