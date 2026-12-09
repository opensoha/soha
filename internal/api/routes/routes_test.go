package routes

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	apiHandlers "github.com/opensoha/soha/internal/api/handlers"
	accesshandler "github.com/opensoha/soha/internal/api/handlers/access"
	apphostinghandler "github.com/opensoha/soha/internal/api/handlers/apphosting"
	backuphandler "github.com/opensoha/soha/internal/api/handlers/backup"
	portalinboxhandler "github.com/opensoha/soha/internal/api/handlers/portalinbox"
	portalonboardinghandler "github.com/opensoha/soha/internal/api/handlers/portalonboarding"
	providerportalhandler "github.com/opensoha/soha/internal/api/handlers/providerportal"
	spacemaphandler "github.com/opensoha/soha/internal/api/handlers/spacemap"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domaincluster "github.com/opensoha/soha/internal/domain/cluster"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
)

type disabledModuleState struct{}

func (disabledModuleState) ModuleEnabled(string) bool { return false }

func routeMethodPaths(routes []gin.RouteInfo) []string {
	items := make([]string, 0, len(routes))
	for _, route := range routes {
		items = append(items, route.Method+" "+route.Path)
	}
	return items
}

func TestRegisterSettingsRoutesDoesNotExposeGlobalPrometheusSettings(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()
	registerSettingsRoutes(router.Group("/api/v1"), Dependencies{Settings: &apiHandlers.SettingsHandler{}})

	registered := routeMethodPaths(router.Routes())
	for _, removed := range []string{
		"GET /api/v1/settings/monitoring",
		"PUT /api/v1/settings/monitoring/prometheus",
	} {
		if slices.Contains(registered, removed) {
			t.Fatalf("global Prometheus settings route remains registered: %s", removed)
		}
	}
}

func TestRegisterSettingsRoutesExposeControlPlaneBackup(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	registerSettingsRoutes(router.Group("/api/v1"), routeTestDependencies())
	registered := routeMethodPaths(router.Routes())
	for _, route := range []string{
		"GET /api/v1/settings/backups/config",
		"PUT /api/v1/settings/backups/config",
		"POST /api/v1/settings/backups/config/test",
		"GET /api/v1/settings/backups",
		"POST /api/v1/settings/backups",
		"GET /api/v1/settings/backups/:backupId",
		"POST /api/v1/settings/backups/:backupId/restore",
		"DELETE /api/v1/settings/backups/:backupId",
	} {
		if !slices.Contains(registered, route) {
			t.Errorf("missing backup route %s", route)
		}
	}
}

func TestApplicationWorkbenchRefreshIsRateLimitedIndependentlyOfRegularRefresh(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	registerPublicRoutes(router.Group("/api/v1"), cfgpkg.Config{}, routeTestDependencies())

	const workbench = "/api/v1/auth/refresh/application-workbench"
	for i := 0; i < 120; i++ {
		request := httptest.NewRequest(http.MethodPost, "https://console.example"+workbench, strings.NewReader(`{"applicationId":"app-1"}`))
		request.Header.Set("Origin", "https://console.example")
		request.Header.Set("Content-Type", "application/json")
		result := httptest.NewRecorder()
		router.ServeHTTP(result, request)
		if result.Code != http.StatusUnauthorized {
			t.Fatalf("workbench refresh without cookie after %d attempts returned %d", i+1, result.Code)
		}
	}
	result := httptest.NewRecorder()
	router.ServeHTTP(result, httptest.NewRequest(http.MethodPost, workbench, nil))
	if result.Code != http.StatusTooManyRequests || result.Header().Get("Cache-Control") != "no-store" ||
		result.Header().Get("Retry-After") == "" {
		t.Fatalf("rate limited refresh returned %d with headers %v", result.Code, result.Header())
	}
	result = httptest.NewRecorder()
	router.ServeHTTP(result, httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", nil))
	if result.Code != http.StatusUnauthorized {
		t.Fatalf("regular refresh without credentials returned %d", result.Code)
	}
}

func TestRegisterAlertRuleRoutesIncludesDetail(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()
	registerAlertRuleRoutes(router.Group("/api/v1"), Dependencies{Monitoring: &apiHandlers.MonitoringHandler{}})

	const detailRoute = "GET /api/v1/alert-rules/:ruleID"
	if !slices.Contains(routeMethodPaths(router.Routes()), detailRoute) {
		t.Fatalf("alert rule detail route is not registered: %s", detailRoute)
	}
}

func TestRegisterPlatformRoutesKeepsCoreOperationalSurface(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()
	group := router.Group("/api/v1")
	registerPlatformRoutes(group, Dependencies{Platform: &apiHandlers.PlatformHandler{}})

	registered := make(map[string]struct{})
	for _, route := range router.Routes() {
		registered[route.Method+" "+route.Path] = struct{}{}
	}

	for _, route := range []string{
		"GET /api/v1/clusters/capabilities",
		"POST /api/v1/clusters/:clusterID/logs/query",
		"POST /api/v1/clusters/:clusterID/logs/stream-ticket",
		"GET /api/v1/clusters/:clusterID/logs/stream",
		"GET /api/v1/clusters/:clusterID/workloads/pods",
		"PUT /api/v1/clusters/:clusterID/workloads/pods/:podName/yaml",
		"POST /api/v1/clusters/:clusterID/workloads/deployments/restart",
		"POST /api/v1/clusters/:clusterID/workloads/statefulsets/restart",
		"POST /api/v1/clusters/:clusterID/workloads/statefulsets/scale",
		"POST /api/v1/clusters/:clusterID/workloads/daemonsets/restart",
		"DELETE /api/v1/clusters/:clusterID/workloads/replicasets/:replicaSetName",
		"GET /api/v1/clusters/:clusterID/workloads/replicasets/:replicaSetName/yaml",
		"PUT /api/v1/clusters/:clusterID/workloads/replicasets/:replicaSetName/yaml",
		"GET /api/v1/clusters/:clusterID/network/services",
		"GET /api/v1/clusters/:clusterID/network/topology",
		"GET /api/v1/clusters/:clusterID/network/gatewayclasses",
		"GET /api/v1/clusters/:clusterID/network/gateways",
		"GET /api/v1/clusters/:clusterID/network/httproutes",
		"GET /api/v1/clusters/:clusterID/network/backendtlspolicies",
		"GET /api/v1/clusters/:clusterID/network/grpcroutes",
		"GET /api/v1/clusters/:clusterID/network/referencegrants",
		"GET /api/v1/clusters/:clusterID/helm/releases/:releaseName/values",
		"POST /api/v1/clusters/:clusterID/helm/charts/install",
		"GET /api/v1/clusters/:clusterID/extensions/crds/:crdName/resources",
	} {
		if _, ok := registered[route]; !ok {
			t.Fatalf("missing route %s", route)
		}
	}

	for _, route := range []string{
		"GET /api/v1/clusters/:clusterID/network/httproutes/:name/yaml",
		"PUT /api/v1/clusters/:clusterID/network/httproutes/:name/yaml",
		"DELETE /api/v1/clusters/:clusterID/network/httproutes/:name",
		"GET /api/v1/clusters/:clusterID/network/backendtlspolicies/:name/yaml",
		"PUT /api/v1/clusters/:clusterID/network/backendtlspolicies/:name/yaml",
		"DELETE /api/v1/clusters/:clusterID/network/backendtlspolicies/:name",
		"GET /api/v1/clusters/:clusterID/network/grpcroutes/:name/yaml",
		"PUT /api/v1/clusters/:clusterID/network/grpcroutes/:name/yaml",
		"DELETE /api/v1/clusters/:clusterID/network/grpcroutes/:name",
		"GET /api/v1/clusters/:clusterID/network/referencegrants/:name/yaml",
		"PUT /api/v1/clusters/:clusterID/network/referencegrants/:name/yaml",
		"DELETE /api/v1/clusters/:clusterID/network/referencegrants/:name",
	} {
		if _, ok := registered[route]; !ok {
			t.Fatalf("missing Gateway API CRUD route: %s", route)
		}
	}
}

func TestRegisterDeliveryCatalogRoutesExposesEnvironmentDirectory(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()
	registerDeliveryRoutes(
		router.Group("/api/v1"),
		allRoutesEnabledConfig(),
		Dependencies{Catalog: &apiHandlers.CatalogHandler{}},
	)

	if !slices.Contains(routeMethodPaths(router.Routes()), "GET /api/v1/delivery/environments") {
		t.Fatal("delivery environment directory route is not registered")
	}
}

func TestRegisterCopilotRoutesExposesAgentRunCancel(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()
	group := router.Group("/api/v1")
	registerCopilotRoutes(group, cfgpkg.Config{Modules: cfgpkg.ModulesConfig{AI: cfgpkg.ModuleToggleConfig{Enabled: true}}}, Dependencies{Copilot: &apiHandlers.CopilotHandler{}})

	registered := make(map[string]struct{})
	for _, route := range router.Routes() {
		registered[route.Method+" "+route.Path] = struct{}{}
	}
	for _, route := range []string{
		"POST /api/v1/copilot/agent-runs/:runID/cancel",
		"GET /api/v1/copilot/agent-runs/:runID/events",
		"POST /api/v1/copilot/agent-runs/:runID/resume",
		"POST /api/v1/copilot/sessions/:sessionID/messages/stream",
	} {
		if _, ok := registered[route]; !ok {
			t.Fatalf("missing route %s", route)
		}
	}
}

func TestRegisterComputeRoutesAlwaysRegistersStableSurface(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, test := range []struct {
		name string
		cfg  cfgpkg.Config
		want int
	}{
		{name: "disabled", cfg: cfgpkg.Config{}, want: 17},
		{name: "virtualization", cfg: cfgpkg.Config{Modules: cfgpkg.ModulesConfig{Virtualization: cfgpkg.ModuleToggleConfig{Enabled: true}}}, want: 17},
		{name: "docker", cfg: cfgpkg.Config{Modules: cfgpkg.ModulesConfig{Docker: cfgpkg.ModuleToggleConfig{Enabled: true}}}, want: 17},
	} {
		t.Run(test.name, func(t *testing.T) {
			router := gin.New()
			group := router.Group("/api/v1")
			registerComputeRoutes(group, Dependencies{Compute: &apiHandlers.ComputeHandler{}})
			count := 0
			for _, route := range router.Routes() {
				if strings.HasPrefix(route.Path, "/api/v1/compute") {
					count++
				}
			}
			if count != test.want {
				t.Fatalf("compute routes = %d, want %d", count, test.want)
			}
			if test.want > 0 {
				registered := routeMethodPaths(router.Routes())
				for _, route := range []string{
					"GET /api/v1/compute/capabilities",
					"GET /api/v1/compute/providers",
					"GET /api/v1/compute/provider-instances",
					"GET /api/v1/compute/provider-instances/:domain/:providerKey/:instanceRef",
					"POST /api/v1/compute/provider-instances/:domain/:providerKey/:instanceRef/health-checks",
					"POST /api/v1/compute/provider-instances/:domain/:providerKey/:instanceRef/discoveries",
					"GET /api/v1/compute/resources/:domain/:kind/:id",
					"GET /api/v1/compute/resources/:domain/:kind/:id/relations",
					"POST /api/v1/compute/resources/:domain/:kind/:id/actions/:action",
					"GET /api/v1/compute/tasks/:domain/:id",
					"GET /api/v1/compute/tasks/:domain/:id/logs",
					"GET /api/v1/compute/tasks/:domain/:id/stream",
					"POST /api/v1/compute/tasks/:domain/:id/cancel",
					"POST /api/v1/compute/tasks/:domain/:id/retry",
				} {
					if !slices.Contains(registered, route) {
						t.Fatalf("missing route %s", route)
					}
				}
			}
		})
	}
}

func TestRegisterKnowledgeRoutesExposesKnowledgeAndContextSurface(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()
	group := router.Group("/api/v1")
	apiHandlers.RegisterKnowledgeRoutes(group, &apiHandlers.KnowledgeHandler{})

	registered := make(map[string]struct{})
	for _, route := range router.Routes() {
		registered[route.Method+" "+route.Path] = struct{}{}
	}
	for _, route := range []string{
		"GET /api/v1/ai/knowledge-bases",
		"POST /api/v1/ai/knowledge-bases",
		"GET /api/v1/ai/knowledge-bases/:baseID",
		"PATCH /api/v1/ai/knowledge-bases/:baseID",
		"DELETE /api/v1/ai/knowledge-bases/:baseID",
		"GET /api/v1/ai/knowledge-bases/:baseID/sources",
		"POST /api/v1/ai/knowledge-bases/:baseID/sources",
		"POST /api/v1/ai/knowledge-bases/:baseID/sources/:sourceID/sync",
		"GET /api/v1/ai/knowledge-bases/:baseID/documents",
		"GET /api/v1/ai/knowledge-bases/:baseID/sync-runs",
		"GET /api/v1/ai/knowledge-bases/:baseID/index-revisions",
		"POST /api/v1/ai/knowledge/search",
		"GET /api/v1/ai/knowledge/connectors",
		"POST /api/v1/ai/knowledge/connectors",
		"POST /api/v1/ai/knowledge/connectors/:connectorID/validate",
		"POST /api/v1/ai/knowledge-bases/:baseID/sync-jobs",
		"GET /api/v1/ai/knowledge/sync-jobs/:jobID",
		"POST /api/v1/ai/knowledge/sync-jobs/:jobID/cancel",
		"POST /api/v1/ai/knowledge/sync-jobs/:jobID/retry",
		"POST /api/v1/ai/context/inspect",
	} {
		if _, ok := registered[route]; !ok {
			t.Fatalf("missing route %s", route)
		}
	}
}

func TestRegisterAgentProviderRoutesExposesConsoleAndRunnerSurfaces(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	group := router.Group("/api/v1")
	handler := &apiHandlers.AgentProviderHandler{}
	apiHandlers.RegisterProtectedAgentProviderRoutes(group, handler)
	apiHandlers.RegisterRunnerAgentProviderRoutes(group, handler)

	registered := make(map[string]struct{})
	for _, route := range router.Routes() {
		registered[route.Method+" "+route.Path] = struct{}{}
	}
	for _, route := range []string{
		"GET /api/v1/ai/agent-providers/catalog",
		"GET /api/v1/ai/agent-providers/registry-snapshot",
		"POST /api/v1/ai/agent-providers/registry-acks",
		"GET /api/v1/ai/agent-providers/runtime-status",
	} {
		if _, ok := registered[route]; !ok {
			t.Fatalf("missing route %s", route)
		}
	}
}

func TestRegisterEvaluationRoutesExposesDatasetRunAndResultSurface(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()
	group := router.Group("/api/v1")
	apiHandlers.RegisterEvaluationRoutes(group, &apiHandlers.EvaluationHandler{})

	registered := make(map[string]struct{})
	for _, route := range router.Routes() {
		registered[route.Method+" "+route.Path] = struct{}{}
	}
	for _, route := range []string{
		"GET /api/v1/ai/evaluations/datasets",
		"POST /api/v1/ai/evaluations/datasets",
		"GET /api/v1/ai/evaluations/runs",
		"POST /api/v1/ai/evaluations/runs",
		"GET /api/v1/ai/evaluations/runs/:runID",
		"GET /api/v1/ai/evaluations/runs/:runID/results",
		"POST /api/v1/ai/evaluations/runs/:runID/complete",
	} {
		if _, ok := registered[route]; !ok {
			t.Fatalf("missing route %s", route)
		}
	}
}

func TestAdvancedAIRoutesRespectIndependentFeatureFlags(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	group := router.Group("/api/v1")
	apiHandlers.RegisterAIAdvancedRoutes(group, apiHandlers.NewAIAdvancedHandler(nil, nil, nil, nil, nil, nil, nil, map[string]bool{
		"evaluation.release_gate": true,
	}))
	paths := routeMethodPaths(router.Routes())
	if !slices.Contains(paths, "POST /api/v1/ai/evaluations/gates/evaluate") {
		t.Fatalf("release gate route missing: %#v", paths)
	}
	if slices.Contains(paths, "GET /api/v1/ai/memory") || slices.Contains(paths, "POST /api/v1/ai/agent-runs/multi-agent") {
		t.Fatalf("default-off advanced routes exposed: %#v", paths)
	}
}

func TestRegisterProtectedRoutesExposesFirstClassOpenAICompatibleRelayRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()
	group := router.Group("/api/v1")
	registerProtectedRoutes(group, allRoutesEnabledConfig(), routeTestDependencies())

	registered := make(map[string]struct{})
	for _, route := range router.Routes() {
		registered[route.Method+" "+route.Path] = struct{}{}
	}
	for _, route := range []string{
		"POST /api/v1/ai-gateway/llm/openai/v1/images/generations",
		"POST /api/v1/ai-gateway/llm/openai/v1/images/edits",
		"POST /api/v1/ai-gateway/llm/openai/v1/images/variations",
		"POST /api/v1/ai-gateway/llm/openai/v1/audio/speech",
		"POST /api/v1/ai-gateway/llm/openai/v1/audio/transcriptions",
		"POST /api/v1/ai-gateway/llm/openai/v1/audio/translations",
		"GET /api/v1/ai-gateway/llm/openai/v1/realtime",
		"GET /api/v1/ai-gateway/llm/deepseek/v1/models",
		"POST /api/v1/ai-gateway/llm/deepseek/v1/chat/completions",
		"POST /api/v1/ai-gateway/llm/deepseek/v1/responses",
		"POST /api/v1/ai-gateway/llm/deepseek/v1/embeddings",
		"POST /api/v1/ai-gateway/llm/deepseek/v1/images/generations",
		"POST /api/v1/ai-gateway/llm/deepseek/v1/images/edits",
		"POST /api/v1/ai-gateway/llm/deepseek/v1/images/variations",
		"POST /api/v1/ai-gateway/llm/deepseek/v1/audio/speech",
		"POST /api/v1/ai-gateway/llm/deepseek/v1/audio/transcriptions",
		"POST /api/v1/ai-gateway/llm/deepseek/v1/audio/translations",
		"GET /api/v1/ai-gateway/llm/qwen/v1/models",
		"POST /api/v1/ai-gateway/llm/qwen/v1/chat/completions",
		"POST /api/v1/ai-gateway/llm/qwen/v1/responses",
		"POST /api/v1/ai-gateway/llm/qwen/v1/embeddings",
		"POST /api/v1/ai-gateway/llm/qwen/v1/images/generations",
		"POST /api/v1/ai-gateway/llm/qwen/v1/images/edits",
		"POST /api/v1/ai-gateway/llm/qwen/v1/images/variations",
		"POST /api/v1/ai-gateway/llm/qwen/v1/audio/speech",
		"POST /api/v1/ai-gateway/llm/qwen/v1/audio/transcriptions",
		"POST /api/v1/ai-gateway/llm/qwen/v1/audio/translations",
		"GET /api/v1/ai-gateway/llm/openrouter/v1/models",
		"POST /api/v1/ai-gateway/llm/openrouter/v1/chat/completions",
		"POST /api/v1/ai-gateway/llm/openrouter/v1/responses",
		"POST /api/v1/ai-gateway/llm/openrouter/v1/embeddings",
		"POST /api/v1/ai-gateway/llm/openrouter/v1/images/generations",
		"POST /api/v1/ai-gateway/llm/openrouter/v1/images/edits",
		"POST /api/v1/ai-gateway/llm/openrouter/v1/images/variations",
		"POST /api/v1/ai-gateway/llm/openrouter/v1/audio/speech",
		"POST /api/v1/ai-gateway/llm/openrouter/v1/audio/transcriptions",
		"POST /api/v1/ai-gateway/llm/openrouter/v1/audio/translations",
		"GET /api/v1/ai-gateway/llm/azure-openai/v1/models",
		"POST /api/v1/ai-gateway/llm/azure-openai/v1/chat/completions",
		"POST /api/v1/ai-gateway/llm/azure-openai/v1/responses",
		"POST /api/v1/ai-gateway/llm/azure-openai/v1/embeddings",
		"POST /api/v1/ai-gateway/llm/azure-openai/v1/images/generations",
		"POST /api/v1/ai-gateway/llm/azure-openai/v1/images/edits",
		"POST /api/v1/ai-gateway/llm/azure-openai/v1/images/variations",
		"POST /api/v1/ai-gateway/llm/azure-openai/v1/audio/speech",
		"POST /api/v1/ai-gateway/llm/azure-openai/v1/audio/transcriptions",
		"POST /api/v1/ai-gateway/llm/azure-openai/v1/audio/translations",
		"GET /api/v1/ai-gateway/llm/gemini/v1beta/models",
		"POST /api/v1/ai-gateway/llm/gemini/v1beta/interactions",
		"POST /api/v1/ai-gateway/llm/gemini/v1beta/models/*modelAction",
		"POST /api/v1/ai-gateway/llm/cohere/v2/rerank",
	} {
		if _, ok := registered[route]; !ok {
			t.Fatalf("missing route %s", route)
		}
	}
}

func TestRegisterOperationalAuditRoutesExposeAuditOperations(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()
	group := router.Group("/api/v1")
	registerOperationalAuditRoutes(group, Dependencies{Platform: &apiHandlers.PlatformHandler{}})

	registered := make(map[string]struct{})
	for _, route := range router.Routes() {
		registered[route.Method+" "+route.Path] = struct{}{}
	}
	for _, route := range []string{
		"GET /api/v1/audit/logs",
		"GET /api/v1/audit/logs/export",
		"GET /api/v1/audit/summary",
		"GET /api/v1/operations/logs",
		"GET /api/v1/operations/logs/export",
		"GET /api/v1/operations/summary",
	} {
		if _, ok := registered[route]; !ok {
			t.Fatalf("missing route %s", route)
		}
	}
}

func TestRegisterProviderProtocolRoutesExposeProxyLogout(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()
	group := router.Group("/api/v1")
	registerProviderProtocolRoutes(group, Dependencies{ProviderPortal: &providerportalhandler.Handler{}})

	registered := make(map[string]struct{})
	for _, route := range router.Routes() {
		registered[route.Method+" "+route.Path] = struct{}{}
	}
	for _, route := range []string{
		"GET /api/v1/provider/proxy/auth",
		"POST /api/v1/provider/proxy/auth",
		"GET /api/v1/provider/proxy/start",
		"GET /api/v1/provider/proxy/callback",
		"POST /api/v1/provider/proxy/logout",
		"POST /api/v1/identity/outposts/runtime/claim",
		"POST /api/v1/identity/outposts/:outpostID/heartbeat",
		"POST /api/v1/identity/outposts/:outpostID/check",
		"POST /api/v1/identity/outposts/:outpostID/events",
	} {
		if _, ok := registered[route]; !ok {
			t.Fatalf("missing route %s", route)
		}
	}
}

func TestPlatformMutatingRoutesHaveSecuritySurface(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()
	group := router.Group("/api/v1")
	registerPlatformRoutes(group, Dependencies{Platform: &apiHandlers.PlatformHandler{}})

	capabilityKeys := map[string]struct{}{}
	for _, entry := range domaincluster.DefaultCapabilityMatrix() {
		capabilityKeys[entry.Key] = struct{}{}
	}

	checked := 0
	for _, route := range router.Routes() {
		if !isMutationMethod(route.Method) || isPlatformReadOnlyPOST(route.Method, route.Path) || !hasPlatformClusterPrefix(route.Path) {
			continue
		}
		checked++
		entry, ok := platformMutationSecuritySurface(route.Method, route.Path)
		if !ok {
			t.Fatalf("missing platform mutation security surface for %s %s", route.Method, route.Path)
		}
		if entry.ResourceKind == "" || entry.Action == "" || entry.PermissionKey == "" || entry.CapabilityKey == "" {
			t.Fatalf("incomplete security surface for %s %s: %#v", route.Method, route.Path, entry)
		}
		if !entry.AuditRequired || !entry.OperationRequired {
			t.Fatalf("mutation route must require audit and operation records for %s %s: %#v", route.Method, route.Path, entry)
		}
		if _, ok := capabilityKeys[entry.CapabilityKey]; !ok {
			t.Fatalf("unknown capability key for %s %s: %#v", route.Method, route.Path, entry)
		}
		if !entry.DynamicPermission && !appaccess.IsActiveAssignablePermission(entry.PermissionKey) {
			t.Fatalf("platform mutation route must use an active exact permission for %s %s: %#v", route.Method, route.Path, entry)
		}
	}
	if checked == 0 {
		t.Fatal("expected at least one mutating platform route")
	}
}

func TestNonPlatformMutatingRoutesHaveSecuritySurface(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()
	group := router.Group("/api/v1")
	registerProtectedRoutes(group, allRoutesEnabledConfig(), routeTestDependencies())

	checked := 0
	for _, route := range router.Routes() {
		if route.Method == http.MethodPost && route.Path == "/api/v1/delivery/test-plans/:testPlanID/endpoint-preview" {
			continue
		}
		if !isMutationMethod(route.Method) || isReadOnlyPOST(route.Method, route.Path) || hasPlatformClusterPrefix(route.Path) || hasProtectedAuthPrefix(route.Path) {
			continue
		}
		checked++
		entry, ok := nonPlatformMutationSecuritySurface(route.Method, route.Path)
		if !ok {
			entry, ok = deliveryTestingMutationSecuritySurface(route.Method, route.Path)
		}
		if !ok {
			t.Fatalf("missing non-platform mutation security surface for %s %s", route.Method, route.Path)
		}
		if entry.ResourceKind == "" || entry.Action == "" || entry.PermissionKey == "" {
			t.Fatalf("incomplete security surface for %s %s: %#v", route.Method, route.Path, entry)
		}
		if !entry.AuditRequired || !entry.OperationRequired {
			t.Fatalf("mutation route must require audit and operation records for %s %s: %#v", route.Method, route.Path, entry)
		}
		if !entry.DynamicPermission && !appaccess.IsActiveAssignablePermission(entry.PermissionKey) {
			t.Fatalf("mutation route must use an active exact permission for %s %s: %#v", route.Method, route.Path, entry)
		}
	}
	if checked == 0 {
		t.Fatal("expected at least one mutating non-platform route")
	}
}

func deliveryTestingMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	switch method + " " + path {
	case "POST /api/v1/delivery/test-plans", "PUT /api/v1/delivery/test-plans/:testPlanID", "DELETE /api/v1/delivery/test-plans/:testPlanID":
		return nonPlatformMutationSecuritySurfaceEntry{
			ResourceKind: "DeliveryTestPlan", Action: nonPlatformMutationAction(method, path), PermissionKey: appaccess.PermDeliveryWorkflowsTrigger,
			AuditRequired: true, OperationRequired: true,
		}, true
	case "POST /api/v1/delivery/test-plans/:testPlanID/runs", "POST /api/v1/delivery/test-runs/:testRunID/manual-result", "POST /api/v1/delivery/test-runs/:testRunID/report":
		return nonPlatformMutationSecuritySurfaceEntry{
			ResourceKind: "DeliveryTestRun", Action: "trigger", PermissionKey: appaccess.PermDeliveryWorkflowsTrigger,
			ScopeRequired: true, AuditRequired: true, OperationRequired: true,
		}, true
	default:
		return nonPlatformMutationSecuritySurfaceEntry{}, false
	}
}

func TestDeliveryTestingRoutesMatchOpenAPI(t *testing.T) {
	gin.SetMode(gin.TestMode)
	document := decodeOpenAPIDocument(t)
	base := strings.TrimSuffix(document.Servers[0].URL, "/")
	deps := routeTestDependencies()
	protected, runner := gin.New(), gin.New()
	registerDeliveryTestingRoutes(protected.Group(base), deps.DeliveryTesting)
	registerDeliveryUploadRoutes(runner.Group(base), deps)
	parameters := strings.NewReplacer(":testPlanID", "{testPlanID}", ":testRunID", "{testRunID}", ":taskID", "{taskID}", ":ticketID", "{ticketID}", ":partNumber", "{partNumber}")
	for _, surface := range []struct {
		router *gin.Engine
		public bool
		count  int
	}{{protected, false, 13}, {runner, true, 4}} {
		if routes := surface.router.Routes(); len(routes) != surface.count {
			t.Fatalf("public=%t: got %d testing routes, want %d", surface.public, len(routes), surface.count)
		}
		for _, route := range surface.router.Routes() {
			path := parameters.Replace(strings.TrimPrefix(route.Path, base))
			operation := pathItemOperations(document.Paths[path])[route.Method]
			if operation == nil || (strings.TrimSpace(string(operation.Security)) == "[]") != surface.public {
				t.Errorf("%s %s has incorrect OpenAPI security for public=%t", route.Method, path, surface.public)
			}
			if route.Method == http.MethodPost && strings.HasSuffix(path, "/endpoint-preview") {
				want := []string{appaccess.PermDeliveryReleaseBundlesView, appaccess.PermDeliveryExecutionTasksView, appaccess.PermDeliveryWorkflowsView, appaccess.PermDeliveryApplicationsView}
				if operation == nil || operation.Permissions == nil || operation.Permissions.Mode != "any" || !slices.Equal(operation.Permissions.Keys, want) {
					t.Errorf("endpoint preview must use the testing read permissions")
				}
			}
		}
	}
}

func TestRegisterProtectedRoutesExposeAIGatewayRelayCacheManagement(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()
	group := router.Group("/api/v1")
	registerProtectedRoutes(group, allRoutesEnabledConfig(), routeTestDependencies())

	registered := make(map[string]struct{})
	for _, route := range router.Routes() {
		registered[route.Method+" "+route.Path] = struct{}{}
	}
	for _, route := range []string{
		"GET /api/v1/ai-gateway/relay/cache/stats",
		"POST /api/v1/ai-gateway/relay/cache/purge",
	} {
		if _, ok := registered[route]; !ok {
			t.Fatalf("missing route %s", route)
		}
	}
}

func TestRegisterProviderPortalRoutesExposeIdentityProviderWorkbenchAndOIDCProtocol(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()
	v1 := router.Group("/api/v1")
	registerProviderPortalRoutes(v1, routeTestDependencies())
	registerProviderProtocolRoutes(v1, routeTestDependencies())
	registerStandardProviderProtocolRoutes(router, routeTestDependencies())

	registered := make(map[string]struct{})
	for _, route := range router.Routes() {
		registered[route.Method+" "+route.Path] = struct{}{}
	}
	for _, route := range []string{
		"GET /api/v1/portal/inbox",
		"POST /api/v1/portal/inbox/:itemId/decide",
		"GET /api/v1/portal/onboarding",
		"PUT /api/v1/portal/onboarding/state",
		"GET /api/v1/identity/providers",
		"POST /api/v1/identity/providers",
		"PATCH /api/v1/identity/providers/:providerID",
		"GET /api/v1/identity/policies",
		"GET /api/v1/identity/policies/:applicationID",
		"PATCH /api/v1/identity/policies/:applicationID",
		"GET /api/v1/identity/providers/:providerID/oidc-clients",
		"POST /api/v1/identity/providers/:providerID/oidc-clients",
		"POST /api/v1/identity/providers/:providerID/signing-keys/rotate",
		"POST /api/v1/identity/providers/:providerID/saml/certificate/rotate",
		"GET /api/v1/identity/oidc-clients/:clientID",
		"PATCH /api/v1/identity/oidc-clients/:clientID",
		"DELETE /api/v1/identity/oidc-clients/:clientID",
		"GET /api/v1/identity/outposts",
		"POST /api/v1/identity/outposts",
		"PATCH /api/v1/identity/outposts/:outpostID",
		"POST /api/v1/identity/outposts/:outpostID/token/rotate",
		"DELETE /api/v1/identity/outposts/:outpostID",
		"GET /api/v1/identity/audit/events",
		"GET /.well-known/openid-configuration",
		"GET /oauth2/authorize",
		"POST /oauth2/token",
		"GET /oauth2/userinfo",
		"POST /oauth2/userinfo",
		"GET /oauth2/jwks",
		"POST /oauth2/introspect",
		"POST /oauth2/revoke",
		"GET /saml2/idp/:providerID/metadata",
		"GET /saml2/idp/:providerID/sso",
		"POST /saml2/idp/:providerID/sso",
	} {
		if _, ok := registered[route]; !ok {
			t.Fatalf("missing route %s", route)
		}
	}
	for _, removed := range []string{
		"GET /api/v1/provider/oidc/.well-known/openid-configuration",
		"GET /api/v1/provider/oidc/authorize",
		"POST /api/v1/provider/oidc/token",
		"POST /api/v1/provider/oidc/userinfo",
		"POST /api/v1/provider/oidc/introspect",
		"POST /api/v1/provider/oidc/revoke",
		"GET /api/v1/saml2/idp/:providerID/metadata",
		"GET /api/v1/saml2/idp/:providerID/sso",
		"POST /api/v1/saml2/idp/:providerID/sso",
	} {
		if _, ok := registered[removed]; ok {
			t.Fatalf("duplicate protocol route should be removed: %s", removed)
		}
	}
}

func TestRegisterProtectedRoutesExposeSystemIntegrationAndSourceControl(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	registerProtectedRoutes(router.Group("/api/v1"), allRoutesEnabledConfig(), routeTestDependencies())
	registered := make(map[string]struct{})
	for _, route := range router.Routes() {
		registered[route.Method+" "+route.Path] = struct{}{}
	}
	for _, expected := range []string{
		"GET /api/v1/system-integrations",
		"POST /api/v1/system-integrations",
		"PATCH /api/v1/system-integrations/:integrationID",
		"POST /api/v1/system-integrations/:integrationID/test",
		"POST /api/v1/system-integrations/:integrationID/oauth/authorize",
		"GET /api/v1/source-connections",
		"GET /api/v1/source-connections/:sourceConnectionID/repositories/:repositoryID/files",
	} {
		if _, ok := registered[expected]; !ok {
			t.Fatalf("missing route %s", expected)
		}
	}
}

func TestRegisterPublicRoutesExposesGitLabOAuthCallback(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	registerPublicRoutes(router.Group("/api/v1"), cfgpkg.Config{}, routeTestDependencies())
	for _, route := range router.Routes() {
		if route.Method == http.MethodGet && route.Path == "/api/v1/system-integrations/oauth/gitlab/callback" {
			return
		}
	}
	t.Fatal("missing public GitLab OAuth callback route")
}

func TestSAMLACSRouteRateLimitsPerProvider(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	registerPublicRoutes(router.Group("/api/v1"), cfgpkg.Config{}, routeTestDependencies())

	for requestNumber := 1; requestNumber <= 61; requestNumber++ {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login/provider-1/acs", strings.NewReader("SAMLResponse=test"))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.RemoteAddr = "192.0.2.10:1234"
		router.ServeHTTP(recorder, request)
		if requestNumber < 61 && recorder.Code == http.StatusTooManyRequests {
			t.Fatalf("request %d was rate limited early", requestNumber)
		}
		if requestNumber == 61 && recorder.Code != http.StatusTooManyRequests {
			t.Fatalf("request %d status = %d, want %d", requestNumber, recorder.Code, http.StatusTooManyRequests)
		}
	}
}

func TestRegisterAccessRoutesPreservesEndpointContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	registerAccessRoutes(router.Group("/api/v1"), routeTestDependencies())

	registered := make(map[string]struct{})
	for _, route := range router.Routes() {
		registered[route.Method+" "+route.Path] = struct{}{}
	}
	for _, route := range []string{
		"GET /api/v1/access/users",
		"POST /api/v1/access/users",
		"PUT /api/v1/access/users/:userID",
		"DELETE /api/v1/access/users/:userID",
		"POST /api/v1/access/users/:userID/revoke-sessions",
		"PUT /api/v1/access/users/:userID/roles",
		"PUT /api/v1/access/users/:userID/teams",
		"GET /api/v1/access/permission-snapshot",
		"GET /api/v1/access/roles",
		"POST /api/v1/access/roles",
		"PUT /api/v1/access/roles/:roleID",
		"DELETE /api/v1/access/roles/:roleID",
		"GET /api/v1/access/teams",
		"POST /api/v1/access/teams",
		"PUT /api/v1/access/teams/:teamID",
		"DELETE /api/v1/access/teams/:teamID",
		"GET /api/v1/access/policies",
		"POST /api/v1/access/policies",
		"PUT /api/v1/access/policies/:policyID",
		"DELETE /api/v1/access/policies/:policyID",
		"GET /api/v1/access/scope-grants",
		"GET /api/v1/access/users/:userID/scope-grants",
		"POST /api/v1/access/users/:userID/scope-grants",
		"PUT /api/v1/access/users/:userID/scope-grants/:scopeGrantID",
		"DELETE /api/v1/access/users/:userID/scope-grants/:scopeGrantID",
		"GET /api/v1/access/teams/:teamID/scope-grants",
		"POST /api/v1/access/teams/:teamID/scope-grants",
		"PUT /api/v1/access/teams/:teamID/scope-grants/:scopeGrantID",
		"DELETE /api/v1/access/teams/:teamID/scope-grants/:scopeGrantID",
	} {
		if _, ok := registered[route]; !ok {
			t.Fatalf("missing route %s", route)
		}
	}
}

func TestPlatformMutationSecuritySurfaceClassifiesHighRiskRoutes(t *testing.T) {
	for _, tc := range []struct {
		name          string
		method        string
		path          string
		resourceKind  string
		action        string
		capabilityKey string
	}{
		{
			name:          "pod exec",
			method:        "POST",
			path:          "/api/v1/clusters/:clusterID/workloads/pods/:podName/exec",
			resourceKind:  "Pod",
			action:        "exec",
			capabilityKey: "pod.exec",
		},
		{
			name:          "pod yaml apply",
			method:        "PUT",
			path:          "/api/v1/clusters/:clusterID/workloads/pods/:podName/yaml",
			resourceKind:  "Pod",
			action:        "update",
			capabilityKey: "resource.yaml.apply",
		},
		{
			name:          "deployment restart",
			method:        "POST",
			path:          "/api/v1/clusters/:clusterID/workloads/deployments/restart",
			resourceKind:  "Deployment",
			action:        "restart",
			capabilityKey: "workload.mutations",
		},
		{
			name:          "statefulset scale",
			method:        "POST",
			path:          "/api/v1/clusters/:clusterID/workloads/statefulsets/scale",
			resourceKind:  "StatefulSet",
			action:        "scale",
			capabilityKey: "workload.mutations",
		},
		{
			name:          "daemonset restart",
			method:        "POST",
			path:          "/api/v1/clusters/:clusterID/workloads/daemonsets/restart",
			resourceKind:  "DaemonSet",
			action:        "restart",
			capabilityKey: "workload.mutations",
		},
		{
			name:          "replicaset delete",
			method:        "DELETE",
			path:          "/api/v1/clusters/:clusterID/workloads/replicasets/:replicaSetName",
			resourceKind:  "ReplicaSet",
			action:        "delete",
			capabilityKey: "workload.mutations",
		},
		{
			name:          "port forward",
			method:        "POST",
			path:          "/api/v1/clusters/:clusterID/network/port-forwards",
			resourceKind:  "PortForward",
			action:        "create",
			capabilityKey: "port.forward",
		},
		{
			name:          "custom resource apply",
			method:        "PUT",
			path:          "/api/v1/clusters/:clusterID/extensions/crds/:crdName/resources/:name/yaml",
			resourceKind:  "CustomResource",
			action:        "update",
			capabilityKey: "custom.resources",
		},
		{
			name:          "horizontal pod autoscaler apply",
			method:        "PUT",
			path:          "/api/v1/clusters/:clusterID/configuration/hpas/:name/yaml",
			resourceKind:  "HorizontalPodAutoscaler",
			action:        "update",
			capabilityKey: "resource.yaml.apply",
		},
		{
			name:          "helm install",
			method:        "POST",
			path:          "/api/v1/clusters/:clusterID/helm/charts/install",
			resourceKind:  "HelmRelease",
			action:        "create",
			capabilityKey: "helm.releases",
		},
		{
			name: "cluster Agent upgrade", method: "POST", path: "/api/v1/clusters/:clusterID/agent-upgrade",
			resourceKind: "Cluster", action: "update", capabilityKey: "cluster.inventory",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry, ok := platformMutationSecuritySurface(tc.method, tc.path)
			if !ok {
				t.Fatalf("platformMutationSecuritySurface() not found")
			}
			if entry.ResourceKind != tc.resourceKind || entry.Action != tc.action || entry.CapabilityKey != tc.capabilityKey {
				t.Fatalf("entry = %#v, want kind=%s action=%s capability=%s", entry, tc.resourceKind, tc.action, tc.capabilityKey)
			}
		})
	}
}

func TestNonPlatformMutationSecuritySurfaceClassifiesScopedRoutes(t *testing.T) {
	for _, tc := range []struct {
		name         string
		method       string
		path         string
		resourceKind string
		action       string
		permission   string
		scoped       bool
	}{
		{name: "access network update", method: "PUT", path: "/api/v1/network-access/access-networks/:accessNetworkId", resourceKind: "NetworkAccessNetwork", action: "update", permission: appaccess.PermNetworkAccessSitesUpdate, scoped: true},
		{name: "proxy typed command permission is kind dependent", method: "POST", path: "/api/v1/network-access/proxy-instances/:instanceID/commands", resourceKind: "NetworkProxyCommand", action: "execute", permission: "network_access.proxy_instances.<command>", scoped: true},
		{name: "proxy source deletion updates existing instance", method: "DELETE", path: "/api/v1/network-access/proxy-instances/:instanceID/sources/:sourceID", resourceKind: "NetworkProxyInstance", action: "update", permission: appaccess.PermNetworkAccessProxyInstancesUpdate, scoped: true},
		{name: "proxy deployment control updates existing instance", method: "POST", path: "/api/v1/network-access/proxy-instances/:instanceID/deployment/control", resourceKind: "NetworkProxyInstance", action: "update", permission: appaccess.PermNetworkAccessProxyInstancesUpdate, scoped: true},
		{name: "proxy command cancellation updates existing instance", method: "POST", path: "/api/v1/network-access/proxy-instances/:instanceID/commands/:commandID/cancel", resourceKind: "NetworkProxyInstance", action: "update", permission: appaccess.PermNetworkAccessProxyInstancesUpdate, scoped: true},
		{name: "application create", method: "POST", path: "/api/v1/applications", resourceKind: "Application", action: "create", permission: appaccess.PermDeliveryApplicationsCreate, scoped: true},
		{name: "original workflow request", method: "POST", path: "/api/v1/workflow-requests", resourceKind: "WorkflowRequest", action: "trigger", permission: appaccess.PermDeliveryWorkflowsTrigger, scoped: true},
		{name: "gateway approval approve", method: "POST", path: "/api/v1/ai-gateway/approval-requests/:requestID/approve", resourceKind: "AIGatewayApprovalRequest", action: "approve", permission: "ai.gateway.approvals.approve", scoped: true},
		{name: "gateway llm relay invoke", method: "POST", path: "/api/v1/ai-gateway/llm/openai/v1/chat/completions", resourceKind: "AIGatewayLLMRelayInvocation", action: "invoke", permission: appaccess.PermAIGatewayRelayInvoke, scoped: true},
		{name: "gateway llm relay embeddings invoke", method: "POST", path: "/api/v1/ai-gateway/llm/openai/v1/embeddings", resourceKind: "AIGatewayLLMRelayInvocation", action: "invoke", permission: appaccess.PermAIGatewayRelayInvoke, scoped: true},
		{name: "gateway llm relay manage", method: "POST", path: "/api/v1/ai-gateway/relay/upstreams", resourceKind: "AIGatewayLLMRelay", action: "create", permission: "ai.gateway.relay.create"},
		{name: "gateway llm relay cache purge", method: "POST", path: "/api/v1/ai-gateway/relay/cache/purge", resourceKind: "AIGatewayLLMRelay", action: "create", permission: "ai.gateway.relay.create"},
		{name: "secret rotate", method: "POST", path: "/api/v1/secrets/:secretID/versions", resourceKind: "SecretVersion", action: "rotate", permission: appaccess.PermSecretRotate, scoped: true},
		{name: "docker native terminal create", method: "POST", path: "/api/v1/docker/projects/:id/terminal-sessions", resourceKind: "DockerNativeTerminal", action: "terminal", permission: appaccess.ManagedActionPermission(appaccess.PermDockerServicesManage, "terminal")},
		{name: "docker native terminal close", method: "DELETE", path: "/api/v1/docker/projects/:id/terminal-sessions/:sessionID", resourceKind: "DockerNativeTerminal", action: "terminal", permission: appaccess.ManagedActionPermission(appaccess.PermDockerServicesManage, "terminal")},
		{name: "docker project deploy", method: "POST", path: "/api/v1/docker/projects/:id/deploy", resourceKind: "DockerProject", action: "deploy", permission: appaccess.PermDockerProjectsDeploy},
		{name: "docker host Agent installation", method: "POST", path: "/api/v1/docker/hosts/:id/agent-installation", resourceKind: "DockerHost", action: "update", permission: appaccess.ManagedActionPermission(appaccess.PermDockerHostsManage, "update")},
		{name: "docker host conditional deletion", method: "POST", path: "/api/v1/docker/hosts/:id/configuration-deletion", resourceKind: "DockerHost", action: "delete", permission: appaccess.ManagedActionPermission(appaccess.PermDockerHostsManage, "delete")},
		{name: "docker project conditional deletion", method: "POST", path: "/api/v1/docker/projects/:id/configuration-deletion", resourceKind: "DockerProject", action: "delete", permission: appaccess.ManagedActionPermission(appaccess.PermDockerProjectsManage, "delete")},
		{name: "docker host conditional update", method: "PATCH", path: "/api/v1/docker/hosts/:id/configuration", resourceKind: "DockerHost", action: "update", permission: appaccess.ManagedActionPermission(appaccess.PermDockerHostsManage, "update")},
		{name: "access user scope grant update", method: "PUT", path: "/api/v1/access/users/:userID/scope-grants/:scopeGrantID", resourceKind: "ScopeGrant", action: "update", permission: "access.scope-grants.update"},
		{name: "access team scope grant delete", method: "DELETE", path: "/api/v1/access/teams/:teamID/scope-grants/:scopeGrantID", resourceKind: "ScopeGrant", action: "delete", permission: "access.scope-grants.delete"},
		{name: "portal inbox decision", method: "POST", path: "/api/v1/portal/inbox/:itemId/decide", resourceKind: "PortalInboxItem", action: "decide", permission: appaccess.PermIdentityPortalView, scoped: true},
		{name: "portal onboarding state", method: "PUT", path: "/api/v1/portal/onboarding/state", resourceKind: "PortalOnboardingState", action: "update", permission: appaccess.PermIdentityPortalView},
		{name: "backup config update", method: "PUT", path: "/api/v1/settings/backups/config", resourceKind: "ControlPlaneBackupConfig", action: "update", permission: appaccess.PermSettingsBackupManage},
		{name: "backup config test", method: "POST", path: "/api/v1/settings/backups/config/test", resourceKind: "ControlPlaneBackupConfig", action: "test", permission: appaccess.PermSettingsBackupManage},
		{name: "backup create", method: "POST", path: "/api/v1/settings/backups", resourceKind: "ControlPlaneBackup", action: "create", permission: appaccess.PermSettingsBackupManage},
		{name: "backup restore", method: "POST", path: "/api/v1/settings/backups/:backupId/restore", resourceKind: "ControlPlaneBackup", action: "restore", permission: appaccess.PermSettingsBackupManage},
		{name: "backup delete", method: "DELETE", path: "/api/v1/settings/backups/:backupId", resourceKind: "ControlPlaneBackup", action: "delete", permission: appaccess.PermSettingsBackupManage},
		{name: "identity policy update", method: "PATCH", path: "/api/v1/identity/policies/:applicationID", resourceKind: "IdentityPolicy", action: "update", permission: "identity.policies.update"},
		{name: "identity outpost update", method: "PATCH", path: "/api/v1/identity/outposts/:outpostID", resourceKind: "IdentityOutpost", action: "update", permission: "identity.outposts.update"},
		{name: "identity outpost runtime binding", method: "PUT", path: "/api/v1/identity/outposts/:outpostID/runtime", resourceKind: "IdentityOutpost", action: "update", permission: "identity.outposts.update"},
		{name: "identity outpost lifecycle control", method: "POST", path: "/api/v1/identity/outposts/:outpostID/runtime/control", resourceKind: "IdentityOutpost", action: "update", permission: "identity.outposts.update"},
		{name: "identity outpost create remains create", method: "POST", path: "/api/v1/identity/outposts", resourceKind: "IdentityOutpost", action: "create", permission: "identity.outposts.create"},
		{name: "identity outpost rotate remains rotate", method: "POST", path: "/api/v1/identity/outposts/:outpostID/token/rotate", resourceKind: "IdentityOutpost", action: "rotate", permission: "identity.outposts.rotate"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry, ok := nonPlatformMutationSecuritySurface(tc.method, tc.path)
			if !ok {
				t.Fatalf("nonPlatformMutationSecuritySurface() not found")
			}
			if entry.ResourceKind != tc.resourceKind || entry.Action != tc.action || entry.PermissionKey != tc.permission || entry.ScopeRequired != tc.scoped {
				t.Fatalf("entry = %#v, want kind=%s action=%s permission=%s scoped=%t", entry, tc.resourceKind, tc.action, tc.permission, tc.scoped)
			}
		})
	}
}

func TestDeliveryMutationSecuritySurfaceRules(t *testing.T) {
	tests := []struct {
		name         string
		method       string
		path         string
		resourceKind string
		action       string
		permission   string
		scoped       bool
	}{
		{name: "application service precedes application", method: "POST", path: "/api/v1/applications/:applicationID/services", resourceKind: "ApplicationService", action: "create", permission: "delivery.application-services.create", scoped: true},
		{name: "application delete permission", method: "DELETE", path: "/api/v1/applications/:applicationID", resourceKind: "Application", action: "delete", permission: appaccess.PermDeliveryApplicationsDelete, scoped: true},
		{name: "environment update", method: "PATCH", path: "/api/v1/application-environments/:environmentID", resourceKind: "ApplicationEnvironment", action: "update", permission: "delivery.application-environments.update", scoped: true},
		{name: "service reference activate", method: "PUT", path: "/api/v1/application-environments/:applicationEnvironmentID/service-references/:serviceID", resourceKind: "ApplicationEnvironment", action: "update", permission: "delivery.application-environments.update", scoped: true},
		{name: "service reference deactivate", method: "DELETE", path: "/api/v1/application-environments/:applicationEnvironmentID/service-references/:serviceID", resourceKind: "ApplicationEnvironment", action: "update", permission: "delivery.application-environments.update", scoped: true},
		{name: "service candidate save", method: "PUT", path: "/api/v1/application-environments/:applicationEnvironmentID/service-reference-candidates/:serviceID", resourceKind: "ApplicationEnvironment", action: "update", permission: "delivery.application-environments.update", scoped: true},
		{name: "service candidate delete uses configuration permission", method: "DELETE", path: "/api/v1/application-environments/:applicationEnvironmentID/service-reference-candidates/:serviceID", resourceKind: "ApplicationEnvironment", action: "update", permission: "delivery.application-environments.update", scoped: true},
		{name: "service reference preview", method: "POST", path: "/api/v1/application-environments/:applicationEnvironmentID/service-reference-previews", resourceKind: "ApplicationEnvironment", action: "view", permission: "delivery.application-environments.update", scoped: true},
		{name: "build template", method: "POST", path: "/api/v1/build-templates", resourceKind: "BuildTemplate", action: "create", permission: "delivery.build-templates.create", scoped: true},
		{name: "workflow template", method: "PUT", path: "/api/v1/workflow-templates/:templateID", resourceKind: "WorkflowTemplate", action: "update", permission: "delivery.workflow-templates.update", scoped: true},
		{name: "build trigger", method: "POST", path: "/api/v1/builds/trigger", resourceKind: "Build", action: "trigger", permission: appaccess.PermDeliveryBuildsTrigger, scoped: true},
		{name: "workflow approve", method: "POST", path: "/api/v1/workflows/:workflowID/approve", resourceKind: "WorkflowApproval", action: "approve", permission: appaccess.PermDeliveryWorkflowsTrigger, scoped: true},
		{name: "registry is global", method: "POST", path: "/api/v1/registries", resourceKind: "RegistryConnection", action: "create", permission: "delivery.registries.create"},
		{name: "release trigger", method: "POST", path: "/api/v1/releases/trigger", resourceKind: "Release", action: "trigger", permission: appaccess.PermDeliveryReleasesTrigger, scoped: true},
		{name: "execution task action-scoped control", method: "POST", path: "/api/v1/delivery/execution-tasks/:taskID/control", resourceKind: "ExecutionTask", action: "control", permission: "delivery.execution-tasks.<action>", scoped: true},
		{name: "manifest update", method: "PUT", path: "/api/v1/delivery/manifest-packages/:manifestPackageID", resourceKind: "ManifestPackage", action: "update", permission: appaccess.PermDeliveryApplicationsUpdate, scoped: true},
		{name: "manifest source update", method: "PUT", path: "/api/v1/delivery/manifest-packages/:manifestPackageID/source", resourceKind: "ManifestSource", action: "update", permission: "delivery.manifest-sources.update", scoped: true},
		{name: "manifest binding create", method: "POST", path: "/api/v1/delivery/manifest-packages/:manifestPackageID/bindings", resourceKind: "ManifestBinding", action: "create", permission: "delivery.manifest-deployments.create", scoped: true},
		{name: "manifest binding update", method: "PUT", path: "/api/v1/delivery/manifest-bindings/:manifestBindingID", resourceKind: "ManifestBinding", action: "update", permission: "delivery.manifest-deployments.update", scoped: true},
		{name: "manifest binding delete", method: "DELETE", path: "/api/v1/delivery/manifest-bindings/:manifestBindingID", resourceKind: "ManifestBinding", action: "delete", permission: "delivery.manifest-deployments.delete", scoped: true},
		{name: "manifest publish", method: "POST", path: "/api/v1/delivery/manifest-packages/:manifestPackageID/publish", resourceKind: "ManifestPackage", action: "publish", permission: appaccess.PermDeliveryReleasesTrigger, scoped: true},
		{name: "manifest delete", method: "DELETE", path: "/api/v1/delivery/manifest-packages/:manifestPackageID", resourceKind: "ManifestPackage", action: "delete", permission: appaccess.PermDeliveryApplicationsDelete, scoped: true},
		{name: "blueprint render precedes blueprint", method: "POST", path: "/api/v1/delivery/blueprints/:blueprintID/render-spec", resourceKind: "DeliveryBlueprint", action: "render", permission: appaccess.PermDeliveryApplicationsCreate, scoped: true},
		{name: "draft confirm precedes draft", method: "POST", path: "/api/v1/delivery/drafts/:draftID/confirm", resourceKind: "DeliveryDraft", action: "confirm", permission: appaccess.PermDeliveryApplicationsUpdate, scoped: true},
		{name: "plan confirm precedes plan", method: "POST", path: "/api/v1/delivery/plans/:planID/confirm", resourceKind: "DeliveryPlan", action: "confirm", permission: appaccess.PermDeliveryWorkflowsTrigger, scoped: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entry, ok := deliveryMutationSecuritySurface(tt.method, tt.path)
			if !ok {
				t.Fatal("deliveryMutationSecuritySurface() not found")
			}
			if entry.ResourceKind != tt.resourceKind || entry.Action != tt.action || entry.PermissionKey != tt.permission || entry.ScopeRequired != tt.scoped {
				t.Fatalf("entry = %#v, want kind=%s action=%s permission=%s scoped=%v", entry, tt.resourceKind, tt.action, tt.permission, tt.scoped)
			}
		})
	}
}

func TestPlatformMutationResourceKindMappings(t *testing.T) {
	tests := []struct {
		name string
		path string
		kind string
	}{
		{name: "cluster collection", path: "/api/v1/clusters", kind: "Cluster"},
		{name: "cluster item", path: "/api/v1/clusters/:clusterID", kind: "Cluster"},
		{name: "namespace", path: "/api/v1/clusters/:clusterID/namespaces/:namespace", kind: "Namespace"},
		{name: "node", path: "/api/v1/clusters/:clusterID/infrastructure/nodes/:nodeName", kind: "Node"},
		{name: "pod", path: "/api/v1/clusters/:clusterID/workloads/pods/:podName", kind: "Pod"},
		{name: "cron job", path: "/api/v1/clusters/:clusterID/workloads/cronjobs/:name", kind: "CronJob"},
		{name: "config map", path: "/api/v1/clusters/:clusterID/configuration/configmaps/:name", kind: "ConfigMap"},
		{name: "mutating webhook", path: "/api/v1/clusters/:clusterID/configuration/mutatingwebhookconfigurations/:name", kind: "MutatingWebhookConfiguration"},
		{name: "role binding", path: "/api/v1/clusters/:clusterID/access-control/rolebindings/:name", kind: "RoleBinding"},
		{name: "cluster role binding", path: "/api/v1/clusters/:clusterID/access-control/clusterrolebindings/:name", kind: "ClusterRoleBinding"},
		{name: "gateway class", path: "/api/v1/clusters/:clusterID/network/gatewayclasses/:name", kind: "GatewayClass"},
		{name: "port forward", path: "/api/v1/clusters/:clusterID/network/port-forwards/:sessionID", kind: "PortForward"},
		{name: "persistent volume claim", path: "/api/v1/clusters/:clusterID/storage/persistentvolumeclaims/:name", kind: "PersistentVolumeClaim"},
		{name: "custom resource", path: "/api/v1/clusters/:clusterID/extensions/crds/:crdName/resources/:name", kind: "CustomResource"},
		{name: "helm release", path: "/api/v1/clusters/:clusterID/helm/releases/:name", kind: "HelmRelease"},
		{name: "unknown cluster route", path: "/api/v1/clusters/:clusterID/read-only", kind: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := platformMutationResourceKind(tt.path); got != tt.kind {
				t.Fatalf("platformMutationResourceKind(%q) = %q, want %q", tt.path, got, tt.kind)
			}
		})
	}
}

func TestRegisterPublicRoutesIncludesConnectorEventSinkWhenAIGatewayEnabled(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()
	group := router.Group("/api/v1")
	registerPublicRoutes(group, cfgpkg.Config{
		Modules: cfgpkg.ModulesConfig{
			AIGateway: cfgpkg.ModuleToggleConfig{Enabled: true},
		},
	}, Dependencies{
		System:   &apiHandlers.SystemHandler{},
		Auth:     &apiHandlers.AuthHandler{},
		Platform: &apiHandlers.PlatformHandler{},
	})

	registered := make(map[string]struct{})
	for _, route := range router.Routes() {
		registered[route.Method+" "+route.Path] = struct{}{}
	}
	if _, ok := registered["GET /api/v1/auth/login/:providerID/start"]; !ok {
		t.Fatal("missing GET /api/v1/auth/login/:providerID/start")
	}
	if _, ok := registered["GET /api/v1/auth/providers/:providerID/login"]; ok {
		t.Fatal("duplicate GET /api/v1/auth/providers/:providerID/login should be removed")
	}
	if _, ok := registered["POST /api/v1/connectors/events"]; !ok {
		t.Fatal("missing POST /api/v1/connectors/events")
	}
}

func TestRegisterPublicRoutesKeepsConnectorEventSinkWhenAIGatewayDisabled(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()
	group := router.Group("/api/v1")
	registerPublicRoutes(group, cfgpkg.Config{}, Dependencies{
		System:   &apiHandlers.SystemHandler{},
		Auth:     &apiHandlers.AuthHandler{},
		Platform: &apiHandlers.PlatformHandler{},
	})

	for _, route := range router.Routes() {
		if route.Method == "POST" && route.Path == "/api/v1/connectors/events" {
			return
		}
	}
	t.Fatal("POST /api/v1/connectors/events should remain registered for runtime gating")
}

func TestDeliveryChunkedUploadBearerReachesTicketHandlers(t *testing.T) {
	cfg := allRoutesEnabledConfig()
	cfg.HTTP.BasePath = "/api/v1"
	deps := routeTestDependencies()
	deps.Authn = sshAgentUserParser{}
	router := New(cfg, nil, deps).Handler

	for _, tc := range []struct {
		name, method, path, token, cacheControl string
		status                                  int
	}{
		{"put part with ticket", http.MethodPut, "/artifact-uploads/ticket-1/parts/1", "upload", "no-store", http.StatusServiceUnavailable},
		{"complete with ticket", http.MethodPost, "/artifact-uploads/ticket-1/complete", "upload", "no-store", http.StatusServiceUnavailable},
		{"complete without ticket", http.MethodPost, "/artifact-uploads/ticket-1/complete", "", "no-store", http.StatusUnauthorized},
		{"protected download with ticket", http.MethodGet, "/artifacts/artifact-1/download", "upload", "", http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(tc.method, cfg.HTTP.BasePath+"/delivery"+tc.path, nil)
			if tc.token != "" {
				request.Header.Set("Authorization", "Bearer "+tc.token)
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != tc.status || response.Header().Get("Cache-Control") != tc.cacheControl {
				t.Fatalf("status = %d, Cache-Control = %q, body = %s", response.Code, response.Header().Get("Cache-Control"), response.Body)
			}
		})
	}
}

func TestDisabledModulesRejectNewRunnerClaimsButKeepCompletionRoutesReachable(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(gin.Recovery())
	registerPublicRoutes(router.Group("/api/v1"), cfgpkg.Config{}, Dependencies{
		System:                   &apiHandlers.SystemHandler{},
		Auth:                     &apiHandlers.AuthHandler{},
		Delivery:                 &apiHandlers.DeliveryHandler{},
		DeliveryTesting:          &apiHandlers.DeliveryTestingHandler{},
		Docker:                   &apiHandlers.DockerHandler{},
		Copilot:                  &apiHandlers.CopilotHandler{},
		PersonalGuestPreparation: apiHandlers.NewPersonalGuestPreparationHandler(nil),
		AgentProviders:           &apiHandlers.AgentProviderHandler{},
		ModuleState:              disabledModuleState{},
	})

	tests := []struct {
		name   string
		method string
		path   string
		claim  bool
	}{
		{name: "delivery claim", method: http.MethodPost, path: "/api/v1/delivery/execution-tasks/claim", claim: true},
		{name: "delivery upload ticket", method: http.MethodPost, path: "/api/v1/delivery/execution-tasks/task-1/artifact-upload-tickets", claim: true},
		{name: "delivery artifact upload", method: http.MethodPut, path: "/api/v1/delivery/artifact-uploads/ticket-1", claim: true},
		{name: "delivery artifact part upload", method: http.MethodPut, path: "/api/v1/delivery/artifact-uploads/ticket-1/parts/1", claim: true},
		{name: "delivery chunked upload completion", method: http.MethodPost, path: "/api/v1/delivery/artifact-uploads/ticket-1/complete", claim: true},
		{name: "docker claim", method: http.MethodPost, path: "/api/v1/docker/operations/claim", claim: true},
		{name: "agent run claim", method: http.MethodPost, path: "/api/v1/copilot/agent-runs/claim", claim: true},
		{name: "delivery callback", method: http.MethodPost, path: "/api/v1/delivery/execution-callbacks"},
		{name: "delivery runner status", method: http.MethodGet, path: "/api/v1/delivery/execution-tasks/task-1/runner-status"},
		{name: "docker callback", method: http.MethodPost, path: "/api/v1/docker/operation-callbacks"},
		{name: "docker runner status", method: http.MethodGet, path: "/api/v1/docker/operations/task-1/runner-status"},
		{name: "agent run callback", method: http.MethodPost, path: "/api/v1/copilot/agent-runs/callback"},
		{name: "agent run tool call", method: http.MethodPost, path: "/api/v1/copilot/agent-runs/tool-call"},
		{name: "agent provider snapshot", method: http.MethodGet, path: "/api/v1/ai/agent-providers/registry-snapshot"},
		{name: "agent provider acknowledgement", method: http.MethodPost, path: "/api/v1/ai/agent-providers/registry-acks"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			request := httptest.NewRequest(test.method, test.path, strings.NewReader("{}"))
			request.Header.Set("Content-Type", "application/json")
			router.ServeHTTP(response, request)
			if test.claim && response.Code != http.StatusNotFound {
				t.Fatalf("claim status = %d, want %d; body=%s", response.Code, http.StatusNotFound, response.Body.String())
			}
			if !test.claim && response.Code == http.StatusNotFound {
				t.Fatalf("completion route was blocked by disabled module; body=%s", response.Body.String())
			}
		})
	}
}

func hasPlatformClusterPrefix(path string) bool {
	return len(path) >= len("/api/v1/clusters") && path[:len("/api/v1/clusters")] == "/api/v1/clusters"
}

func hasProtectedAuthPrefix(path string) bool {
	return len(path) >= len("/api/v1/auth/") && path[:len("/api/v1/auth/")] == "/api/v1/auth/"
}

func allRoutesEnabledConfig() cfgpkg.Config {
	return cfgpkg.Config{
		Modules: cfgpkg.ModulesConfig{
			Delivery:       cfgpkg.ModuleToggleConfig{Enabled: true},
			Monitoring:     cfgpkg.ModuleToggleConfig{Enabled: true},
			AI:             cfgpkg.ModuleToggleConfig{Enabled: true},
			AIGateway:      cfgpkg.ModuleToggleConfig{Enabled: true},
			Virtualization: cfgpkg.ModuleToggleConfig{Enabled: true},
			Docker:         cfgpkg.ModuleToggleConfig{Enabled: true},
		},
	}
}

func routeTestDependencies() Dependencies {
	return Dependencies{
		ContentDLP:                 &apiHandlers.ContentDLPHandler{},
		ContentDLPWorkflow:         &apiHandlers.ContentDLPWorkflowHandler{},
		ManagedContentDestinations: &apiHandlers.ManagedContentDestinationsHandler{},
		ManagedContentTransfers:    &apiHandlers.ManagedContentTransfersHandler{},
		ManagedContentWorkflow:     &apiHandlers.ManagedContentWorkflowHandler{},
		EndpointControls:           &apiHandlers.EndpointControlsHandler{},
		EndpointOnboarding:         &apiHandlers.EndpointOnboardingHandler{},
		NetworkEndpointResponse:    &apiHandlers.NetworkEndpointResponseHandler{},
		NetworkProxy:               &apiHandlers.NetworkProxyHandler{},
		ProxyCommands:              &apiHandlers.NetworkProxyCommandsHandler{},
		ProxySources:               &apiHandlers.ProxyPublicationSourcesHandler{},
		ProxyBundles:               &apiHandlers.ProxyPublicationBundlesHandler{},
		ProxyRules:                 &apiHandlers.ProxyPublicationRulesHandler{},
		ProxyDeployment:            &apiHandlers.ProxyDeploymentHandler{},
		NetworkVPN:                 &apiHandlers.NetworkVPNHandler{},
		System:                     &apiHandlers.SystemHandler{},
		Platform:                   &apiHandlers.PlatformHandler{},
		Announcements:              &apiHandlers.AnnouncementHandler{},
		Module:                     &apiHandlers.ModuleHandler{},
		Monitoring:                 &apiHandlers.MonitoringHandler{},
		Catalog:                    &apiHandlers.CatalogHandler{},
		Delivery:                   &apiHandlers.DeliveryHandler{},
		DeliveryTesting:            &apiHandlers.DeliveryTestingHandler{},
		Applications:               &apiHandlers.ApplicationHandler{},
		Builds:                     &apiHandlers.BuildHandler{},
		Workflows:                  &apiHandlers.WorkflowHandler{},
		DeliveryBatches:            &apiHandlers.DeliveryBatchHandler{},
		DeliveryTriggers:           &apiHandlers.DeliveryTriggerHandler{},
		Registries:                 &apiHandlers.RegistryHandler{},
		Releases:                   &apiHandlers.ReleaseHandler{},
		Copilot:                    &apiHandlers.CopilotHandler{},
		PersonalGuestPreparation:   apiHandlers.NewPersonalGuestPreparationHandler(nil),
		AIGateway:                  &apiHandlers.AIGatewayHandler{},
		Plugins:                    &apiHandlers.PluginHandler{},
		Software:                   &apiHandlers.SoftwareHandler{},
		AppHosting:                 &apphostinghandler.Handler{},
		Virtualization:             &apiHandlers.VirtualizationHandler{},
		Docker:                     &apiHandlers.DockerHandler{},
		NetworkAccess:              &apiHandlers.NetworkAccessHandler{},
		Access:                     &accesshandler.Handler{},
		ScopeGrants:                &accesshandler.ScopeGrantHandler{},
		Menu:                       &apiHandlers.MenuHandler{},
		Settings:                   &apiHandlers.SettingsHandler{},
		SystemIntegrations:         &apiHandlers.SystemIntegrationHandler{},
		Auth:                       &apiHandlers.AuthHandler{},
		PortalInbox:                &portalinboxhandler.Handler{},
		PortalOnboarding:           &portalonboardinghandler.Handler{},
		SpaceMap:                   &spacemaphandler.Handler{},
		ControlPlaneBackup:         &backuphandler.Handler{},
		ProviderPortal:             &providerportalhandler.Handler{},
	}
}
