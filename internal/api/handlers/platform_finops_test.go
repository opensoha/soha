package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
)

type finOpsHandlerStub struct{ calls int }

func (s *finOpsHandlerStub) GetWorkloadFinOps(_ context.Context, _ domainidentity.Principal, clusterID, namespace, kind, name string) (sohaapi.KubernetesWorkloadFinOps, error) {
	s.calls++
	if clusterID != "cluster-a" || namespace != "team-a" || kind != "deployments" || name != "api" {
		panic("unexpected FinOps selection")
	}
	return sohaapi.KubernetesWorkloadFinOps{}, nil
}

func TestWorkloadFinOpsRequiresExplicitNamespaceAndDisablesCaching(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &finOpsHandlerStub{}
	handler := &workloadFinOpsHandler{service: stub}
	router := gin.New()
	router.GET("/clusters/:clusterID/workloads/deployments/:deploymentName/detail", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	router.GET("/clusters/:clusterID/workloads/:kind/:name/finops", handler.GetWorkloadFinOps)
	endpoint := "/clusters/cluster-a/workloads/deployments/api/finops"
	for _, query := range []string{"", "?namespace=", "?namespace=team-a&namespace=team-b"} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, endpoint+query, nil))
		if response.Code != http.StatusBadRequest || stub.calls != 0 {
			t.Fatalf("query %q resulted in %d and %d calls", query, response.Code, stub.calls)
		}
	}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, endpoint+"?namespace=team-a", nil))
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" || stub.calls != 1 {
		t.Fatalf("request result %d, cache control %q, calls %d", response.Code, response.Header().Get("Cache-Control"), stub.calls)
	}
	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, endpoint+"?namespace=team-a", nil))
	if response.Code != http.StatusNotFound || stub.calls != 1 {
		t.Fatalf("POST resulted in %d and %d calls", response.Code, stub.calls)
	}
}
