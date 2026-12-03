package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	domain "github.com/opensoha/soha/internal/domain/networkaccess"
)

func TestEndpointOnboardingStrictRequestAndPolicyJSON(t *testing.T) {
	router := gin.New()
	handler := &EndpointOnboardingHandler{}
	router.POST("/requests", handler.Request)
	router.POST("/requests/:requestID/handoff", handler.Handoff)
	router.PUT("/policy", handler.PutPolicy)
	cases := []struct{ method, path, body string }{
		{http.MethodPost, "/requests", `{"runtimeId":"client-chosen"}`},
		{http.MethodPost, "/requests", `{} {}`},
		{http.MethodPost, "/requests/request-1/handoff", `{"deviceId":"device-1","challenge":"testChallenge0123456789abcdef____","userId":"client-chosen"}`},
		{http.MethodPut, "/policy", `{"mode":"automatic","autoApproveTeamIds":[]}`},
	}
	for _, item := range cases {
		t.Run(item.method+" "+item.path+" "+item.body, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(item.method, "https://soha.test"+item.path, strings.NewReader(item.body))
			request.Header.Set("Content-Type", "application/json")
			router.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("invalid onboarding payload returned %d: %s", recorder.Code, recorder.Body.String())
			}
		})
	}
}

func TestEndpointOnboardingCredentialEndpointsRequireHTTPS(t *testing.T) {
	router := gin.New()
	handler := &EndpointOnboardingHandler{}
	router.POST("/requests", handler.Request)
	router.POST("/requests/:requestID/handoff", handler.Handoff)
	router.POST("/requests/:requestID/authorize", handler.AuthorizeCertificate)
	router.POST("/requests/:requestID/exchange", handler.ExchangeCertificate)
	for _, path := range []string{"/requests", "/requests/request-1/handoff", "/requests/request-1/authorize", "/requests/request-1/exchange"} {
		t.Run(path, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, path, strings.NewReader("invalid JSON"))
			router.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusForbidden || recorder.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("insecure onboarding returned %d: %s", recorder.Code, recorder.Body.String())
			}
		})
	}
}

func TestEndpointOnboardingResponseUsesContractEnvelopeAndOmitsBindings(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	respondEndpointOnboarding(c, []domain.EndpointOnboardingRequest{{
		ID: "request-1", Status: domain.OnboardingPending, SessionID: "session-private",
		BindingDigest: "binding-private", IdempotencyKey: "idempotency-private", ControlKeyFingerprint: "fingerprint-private",
	}}, nil)
	var result struct {
		Success bool
		Data    []map[string]any
	}
	err := json.Unmarshal(recorder.Body.Bytes(), &result)
	if err != nil || !result.Success || len(result.Data) != 1 || result.Data[0]["id"] != "request-1" {
		t.Fatalf("invalid onboarding result: %s, %v", recorder.Body.String(), err)
	}
	if strings.Contains(recorder.Body.String(), "-private") || recorder.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("onboarding metadata was exposed or cacheable: %s", recorder.Body.String())
	}
}
