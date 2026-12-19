package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appcompute "github.com/opensoha/soha/internal/application/compute"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
)

type computeHandlerFake struct{}

func (*computeHandlerFake) Capabilities(context.Context, domainidentity.Principal) (sohaapi.ComputeCapabilityManifest, error) {
	return sohaapi.ComputeCapabilityManifest{}, nil
}
func (*computeHandlerFake) Overview(context.Context, domainidentity.Principal) (sohaapi.ComputeOverview, error) {
	return sohaapi.ComputeOverview{}, nil
}
func (*computeHandlerFake) ListAccessSources(context.Context, domainidentity.Principal, appcompute.AccessSourceFilter) (sohaapi.ComputeAccessSourceListEnvelope, error) {
	return sohaapi.ComputeAccessSourceListEnvelope{}, nil
}
func (*computeHandlerFake) ListProviders(context.Context, domainidentity.Principal, appcompute.ProviderFilter) (sohaapi.ComputeProviderListEnvelope, error) {
	return sohaapi.ComputeProviderListEnvelope{}, nil
}
func (*computeHandlerFake) ListProviderInstances(context.Context, domainidentity.Principal, appcompute.ProviderInstanceFilter) (sohaapi.ComputeProviderInstanceListEnvelope, error) {
	return sohaapi.ComputeProviderInstanceListEnvelope{}, nil
}
func (*computeHandlerFake) GetProviderInstance(context.Context, domainidentity.Principal, string, string, string) (sohaapi.ComputeProviderInstance, error) {
	return sohaapi.ComputeProviderInstance{}, nil
}
func (*computeHandlerFake) CheckProviderInstanceHealth(context.Context, domainidentity.Principal, string, string, string, sohaapi.ComputeProviderReadRequest) (sohaapi.ConnectionCheckResult, error) {
	return sohaapi.ConnectionCheckResult{Healthy: true, Status: "healthy", CheckedAt: time.Now().UTC()}, nil
}

func (*computeHandlerFake) DiscoverProviderInstance(context.Context, domainidentity.Principal, string, string, string, string, sohaapi.ComputeProviderDiscoverRequest) (sohaapi.ComputeActionReceipt, error) {
	return sohaapi.ComputeActionReceipt{ID: "op-1", Domain: sohaapi.ComputeDomainVirtualization, ProviderKey: "pve", Action: "discover", Status: "queued"}, nil
}
func (*computeHandlerFake) GetResource(context.Context, domainidentity.Principal, string, string, string) (map[string]any, error) {
	return map[string]any{}, nil
}
func (*computeHandlerFake) ListResourceRelations(context.Context, domainidentity.Principal, string, string, string, string, int) (sohaapi.ComputeResourceRelations, error) {
	return sohaapi.ComputeResourceRelations{}, nil
}
func (*computeHandlerFake) ExecuteResourceAction(context.Context, domainidentity.Principal, string, string, string, string, string, sohaapi.ComputeResourceActionRequest) (sohaapi.ComputeActionReceipt, error) {
	return sohaapi.ComputeActionReceipt{ID: "op-1", Domain: sohaapi.ComputeDomainVirtualization, ProviderKey: "pve", Action: "start", Status: "queued"}, nil
}

func TestComputeProviderHealthReturnsCheckAndValidatesCompatibilityHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)
	service := &computeHandlerFake{}
	handler := NewComputeHandler(service)
	router := gin.New()
	router.POST("/compute/provider-instances/:domain/:providerKey/:instanceRef/health-checks", handler.CheckProviderInstanceHealth)

	for _, test := range []struct {
		key    string
		status int
	}{
		{status: http.StatusBadRequest},
		{key: "compute-health-1", status: http.StatusOK},
	} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/compute/provider-instances/virtualization/pve/connection-1/health-checks", strings.NewReader(`{"expectedGeneration":1}`))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Idempotency-Key", test.key)
		router.ServeHTTP(recorder, request)
		if recorder.Code != test.status {
			t.Fatalf("key %q status = %d, body = %s", test.key, recorder.Code, recorder.Body.String())
		}
		if test.status == http.StatusOK && (!strings.Contains(recorder.Body.String(), `"healthy":true`) || strings.Contains(recorder.Body.String(), `"id":`)) {
			t.Fatalf("expected synchronous result, got %s", recorder.Body.String())
		}
	}

}

func TestComputeProviderDiscoveryRemainsAsynchronous(t *testing.T) {
	handler := NewComputeHandler(&computeHandlerFake{})
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/compute/provider-instances/virtualization/pve/connection-1/discoveries", strings.NewReader(`{"expectedGeneration":1}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Request.Header.Set("Idempotency-Key", "discover-1")
	ctx.Params = gin.Params{{Key: "domain", Value: "virtualization"}, {Key: "providerKey", Value: "pve"}, {Key: "instanceRef", Value: "connection-1"}}
	handler.DiscoverProviderInstance(ctx)
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}
