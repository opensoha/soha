package api

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	cfgpkg "github.com/opensoha/soha/agent/internal/agent/config"
	k8sagent "github.com/opensoha/soha/agent/internal/agent/kubernetes"
	contractresource "github.com/opensoha/soha/contracts/resource"
)

func TestNewRegistersRouteFamilies(t *testing.T) {
	gin.SetMode(gin.TestMode)
	server := New(
		cfgpkg.Config{HTTP: cfgpkg.HTTPConfig{BasePath: "/api/v1"}},
		nil,
		&k8sagent.Client{},
		&fakeRuntimeController{},
	)
	router, ok := server.httpServer.Handler.(*gin.Engine)
	if !ok {
		t.Fatalf("handler type = %T, want *gin.Engine", server.httpServer.Handler)
	}
	const graphPage = http.MethodPost + " /api/v1/platform/extensions/custom-resources/graph-page"
	const graphObject = http.MethodPost + " /api/v1/platform" + contractresource.CustomResourceGraphObjectPath
	const graphProbe = http.MethodHead + " /api/v1/platform/resources/graph"
	const relationSnapshot = http.MethodPost + " /api/v1/platform/resources/relations/snapshot"
	const uidBoundPod = http.MethodGet + " /api/v1/platform/workloads/pods/:name/uid-bound"
	const uidBoundLogs = uidBoundPod + "/logs"
	const uidBoundLogStream = uidBoundPod + "/logs/stream"
	const uidBoundTerminal = uidBoundPod + "/terminal"
	task115RuntimeRoutes := []string{
		"GET /api/v1/docker/runtime/v1/terminal/capabilities",
		"GET /api/v1/docker/runtime/v1/terminal/stream",
		"GET /api/v1/platform/resource-presence-v1/resources",
		"POST /api/v1/docker/runtime/v1/files/list",
		"POST /api/v1/docker/runtime/v1/files/read",
		"POST /api/v1/docker/runtime/v1/logs",
		"POST /api/v1/docker/runtime/v1/volumes",
		"GET /api/v1/platform/pod-execution-v1/pods/:podName/terminal",
		"GET /api/v1/platform/pod-execution-v1/capabilities",
		"GET /api/v1/platform/pod-execution-v1/pods/:podName/target",
		"POST /api/v1/platform/pod-execution-v1/pods/:podName/argv",
	}
	task115GuardedRoutes := []string{
		http.MethodPost + " /api/v1/platform/preconditions-v1/resources/:kind/:name/actions/:action",
		http.MethodGet + " /api/v1/platform/preconditions-v1/resources/identity",
		http.MethodPost + " /api/v1/platform/preconditions-v1/resources/yaml/preflight",
		http.MethodPut + " /api/v1/platform/preconditions-v1/resources/yaml",
		http.MethodDelete + " /api/v1/platform/preconditions-v1/resources",
	}
	task117Routes := []string{
		graphProbe,
		graphPage,
		graphObject,
		http.MethodGet + " /api/v1/platform/ownership-v2/configuration/secrets/:name/certificate",
		http.MethodGet + " /api/v1/platform/workloads/daemonsets/:name/rollouts",
		http.MethodGet + " /api/v1/platform/workloads/daemonsets/:name/rollouts/:revisionName/yaml",
		http.MethodGet + " /api/v1/platform/workloads/statefulsets/:name/rollouts",
		http.MethodGet + " /api/v1/platform/workloads/statefulsets/:name/rollouts/:revisionName/yaml",
	}
	tlsLifecycleRoutes := []string{
		http.MethodGet + " /api/v1/platform/network/tls-certificates/capabilities",
		http.MethodGet + " /api/v1/platform/network/tls-certificates/managers",
		http.MethodPost + " /api/v1/platform/network/tls-certificates/retry",
	}
	observedMutations := []string{
		http.MethodDelete + " /api/v1/platform/ownership-v2/resources/observed",
		http.MethodPost + " /api/v1/platform/ownership-v2/resources/yaml/observed/preflight",
		http.MethodPut + " /api/v1/platform/ownership-v2/resources/yaml/observed",
		http.MethodPut + " /api/v1/platform/helm/releases/:name/values/conditional",
	}
	registered := make(map[string]struct{}, len(router.Routes()))
	signatures := make([]string, 0, len(router.Routes()))
	for _, route := range router.Routes() {
		signature := route.Method + " " + route.Path
		if strings.Contains(route.Path, "/ownership-v1") {
			t.Errorf("removed legacy route %q is still registered", signature)
		}
		registered[signature] = struct{}{}
		signatures = append(signatures, signature)
	}
	sort.Strings(signatures)
	const expectedRouteCount = 209
	const expectedRouteDigest = "1a49a2271d07f344a3233fc4650f459a58f193e900f0476d8a3086c8b5f2bf50"
	routeDigest := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(signatures, "\n"))))
	if len(signatures) != expectedRouteCount || routeDigest != expectedRouteDigest {
		t.Fatalf("route surface has %d routes and digest %s, want %d and %s", len(signatures), routeDigest, expectedRouteCount, expectedRouteDigest)
	}

	expected := slices.Concat(task115RuntimeRoutes, task115GuardedRoutes, task117Routes, tlsLifecycleRoutes, observedMutations, []string{
		relationSnapshot,
		uidBoundLogs,
		uidBoundLogStream,
		uidBoundTerminal,
		http.MethodGet + " /api/v1/platform/infrastructure/resource-monitoring",
		http.MethodPost + " /api/v1/platform/network/topology/snapshot",
		http.MethodGet + " /api/v1/diagnostics/actions",
		http.MethodGet + " /api/v1/ssh/capability",
		http.MethodPost + " /api/v1/ssh/sessions",
		http.MethodGet + " /api/v1/ssh/sessions/:id/stream",
		http.MethodDelete + " /api/v1/platform/extensions/crds/:name",
		http.MethodPost + " /api/v1/platform/extensions/custom-resources/access",
		http.MethodPost + " /api/v1/platform/extensions/custom-resources/list",
		http.MethodPost + " /api/v1/platform/extensions/custom-resources/yaml",
		http.MethodPost + " /api/v1/platform/metrics/prometheus/query",
		http.MethodGet + " /api/v1/platform/ownership-v2/configuration/secrets/:name/detail",
		http.MethodPut + " /api/v1/platform/ownership-v2/configuration/configmaps/:name/data",
		http.MethodPost + " /api/v1/platform/ownership-v2/namespaces",
		http.MethodPost + " /api/v1/platform/ownership-v2/infrastructure/nodes/:name/drain",
		http.MethodPost + " /api/v1/platform/ownership-v2/workloads/cronjobs/:name/suspend",
		http.MethodGet + " /api/v1/platform/ownership-v2/workloads/deployments/:name/rollout-status",
		http.MethodPost + " /api/v1/platform/ownership-v2/resources/yaml/preflight",
		http.MethodPut + " /api/v1/platform/ownership-v2/resources/yaml",
		http.MethodDelete + " /api/v1/platform/ownership-v2/resources",
		http.MethodPost + " /api/v1/platform/ownership-v2/extensions/custom-resources",
		http.MethodPut + " /api/v1/platform/ownership-v2/extensions/custom-resources/yaml",
		http.MethodPost + " /api/v1/platform/ownership-v2/extensions/custom-resources/delete-observed",
		http.MethodPost + " /api/v1/platform/ownership-v2/actions/deployments/restart",
		http.MethodPost + " /api/v1/platform/ownership-v2/actions/deployments/scale",
		http.MethodPost + " /api/v1/platform/ownership-v2/actions/deployments/image",
		http.MethodPost + " /api/v1/platform/ownership-v2/actions/deployments/rollback",
		http.MethodPost + " /api/v1/platform/ownership-v2/actions/statefulsets/restart",
		http.MethodPost + " /api/v1/platform/ownership-v2/actions/statefulsets/scale",
		http.MethodPost + " /api/v1/platform/ownership-v2/actions/daemonsets/restart",
		http.MethodPost + " /api/v1/platform/ownership-v2/manifests/rollout/observe",
		http.MethodPost + " /api/v1/platform/ownership-v2/manifests/rollout/control",
		http.MethodPost + " /api/v1/platform/helm/delivery/prepare",
		http.MethodPost + " /api/v1/platform/helm/delivery/preflight",
		http.MethodPost + " /api/v1/platform/helm/delivery/observe",
		http.MethodGet + " /healthz",
		http.MethodGet + " /api/v1/diagnostics",
		http.MethodGet + " /api/v1/platform/workloads/pods",
		http.MethodGet + " /api/v1/platform/workloads/pods/:name/logs",
		http.MethodGet + " /api/v1/platform/workloads/pods/:name/logs/stream",
		http.MethodGet + " /api/v1/platform/workloads/pods/:name/terminal",
		http.MethodPost + " /api/v1/platform/logs/query",
		http.MethodPost + " /api/v1/platform/logs/stream",
		http.MethodGet + " /api/v1/platform/configuration/configmaps",
		http.MethodGet + " /api/v1/platform/access-control/roles",
		http.MethodPost + " /api/v1/platform/access-control/access-reviews",
		http.MethodGet + " /api/v1/platform/network/services",
		http.MethodGet + " /api/v1/platform/network/services/:name/detail",
		http.MethodGet + " /api/v1/platform/resources/yaml",
		http.MethodGet + " /api/v1/platform/resources/graph",
		http.MethodGet + " /api/v1/platform/resources/stream",
		http.MethodGet + " /api/v1/platform/security/posture",
		http.MethodGet + " /api/v1/platform/helm/releases/:name/manifest",
		http.MethodPost + " /api/v1/platform/helm/releases/:name/rollback/preflight",
		http.MethodPost + " /api/v1/platform/helm/releases/:name/rollback",
		http.MethodGet + " /api/v1/platform/storage/persistentvolumes",
		http.MethodGet + " /api/v1/platform/helm/releases",
		http.MethodGet + " /api/v1/runtime/execution-tasks",
		http.MethodPost + " /api/v1/docker/runtime/logs",
	})
	for _, route := range expected {
		if _, ok := registered[route]; !ok {
			t.Errorf("route %q is not registered", route)
		}
	}

	removed := []string{
		http.MethodPost + " /api/v1/platform/resources/yaml/preflight",
		http.MethodPut + " /api/v1/platform/resources/yaml",
		http.MethodDelete + " /api/v1/platform/resources",
		http.MethodPost + " /api/v1/platform/extensions/custom-resources",
		http.MethodPut + " /api/v1/platform/extensions/custom-resources/yaml",
		http.MethodDelete + " /api/v1/platform/extensions/custom-resources",
		http.MethodPost + " /api/v1/platform/extensions/custom-resources/delete-observed",
		http.MethodDelete + " /api/v1/platform/ownership-v2/extensions/custom-resources",
		http.MethodGet + " /api/v1/platform/ownership-v2/resources/yaml",
		http.MethodGet + " /api/v1/platform/ownership-v2/workloads/pods",
		http.MethodPost + " /api/v1/platform/actions/deployments/restart",
		http.MethodPost + " /api/v1/platform/actions/deployments/scale",
		http.MethodPost + " /api/v1/platform/actions/deployments/image",
		http.MethodPost + " /api/v1/platform/actions/deployments/rollback",
		http.MethodPost + " /api/v1/platform/actions/statefulsets/restart",
		http.MethodPost + " /api/v1/platform/actions/statefulsets/scale",
		http.MethodPost + " /api/v1/platform/actions/daemonsets/restart",
	}
	for _, route := range removed {
		if _, ok := registered[route]; ok {
			t.Errorf("removed legacy/duplicate route %q is still registered", route)
		}
	}
}
