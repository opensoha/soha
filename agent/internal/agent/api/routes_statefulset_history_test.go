package api

import (
	cfgpkg "github.com/opensoha/soha/agent/internal/agent/config"
	k8sagent "github.com/opensoha/soha/agent/internal/agent/kubernetes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStatefulSetHistoryRequiresAgentAuthentication(t *testing.T) {
	server := New(cfgpkg.Config{HTTP: cfgpkg.HTTPConfig{BasePath: "/api/v1"}, Auth: cfgpkg.AuthConfig{BearerToken: "history-test-token-which-is-never-a-real-credential"}}, nil, &k8sagent.Client{}, &fakeRuntimeController{})
	for _, suffix := range []string{"/workloads/statefulsets/db/rollouts?namespace=team", "/workloads/statefulsets/db/rollouts/db-1/yaml?namespace=team"} {
		path := "/api/v1/platform" + suffix
		response := httptest.NewRecorder()
		server.httpServer.Handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated history route %s returned %d", path, response.Code)
		}
		for _, legacyPrefix := range []string{"/api/v1/platform/ownership-v1", "/api/v1/platform/ownership-v2"} {
			legacyPath := legacyPrefix + suffix
			req := httptest.NewRequest(http.MethodGet, legacyPath, nil)
			req.Header.Set("Authorization", "Bearer history-test-token-which-is-never-a-real-credential")
			legacyResp := httptest.NewRecorder()
			server.httpServer.Handler.ServeHTTP(legacyResp, req)
			if legacyResp.Code != http.StatusNotFound {
				t.Fatalf("duplicate history route %s returned %d, want 404", legacyPath, legacyResp.Code)
			}
		}
	}
}
