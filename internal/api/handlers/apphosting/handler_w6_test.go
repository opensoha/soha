package apphosting_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	apphostinghandler "github.com/opensoha/soha/internal/api/handlers/apphosting"
	domainapphosting "github.com/opensoha/soha/internal/domain/apphosting"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
)

type stubGatewayAuthRevoker struct {
	revokedToken   string
	revokedSession string
	revokedUser    string
}

func (s *stubGatewayAuthRevoker) StartBrowserAuth(context.Context, domainidentity.Principal, domainapphosting.BrowserAuthStartInput) (domainapphosting.BrowserAuthStartResult, error) {
	return domainapphosting.BrowserAuthStartResult{LoginRequired: true}, nil
}

func (s *stubGatewayAuthRevoker) ExchangeGatewayTicket(context.Context, string, sohaapi.HostedAppTicketExchangeRequest) (sohaapi.HostedAppTicketExchangeResult, error) {
	return sohaapi.HostedAppTicketExchangeResult{}, nil
}

func (s *stubGatewayAuthRevoker) CheckGatewayAccess(context.Context, string, sohaapi.HostedAppGatewayAccessCheckRequest) (sohaapi.HostedAppGatewayAccessDecision, error) {
	return sohaapi.HostedAppGatewayAccessDecision{}, nil
}

func (s *stubGatewayAuthRevoker) RevokeGatewaySession(_ context.Context, token, sessionID, userID string) error {
	s.revokedToken = token
	s.revokedSession = sessionID
	s.revokedUser = userID
	return nil
}

func TestW6StartBrowserAuthLoginBasePathAndRevokeGatewaySession(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &stubGatewayAuthRevoker{}
	h := apphostinghandler.NewFromCapabilities(
		apphostinghandler.Capabilities{GatewayAuth: stub},
		apphostinghandler.WithAccessURL(func() string { return "https://core.example.org/soha/" }),
	)
	r := gin.New()
	r.GET("/api/v1/app-hosting/auth/start", h.StartBrowserAuth)
	r.POST("/api/v1/app-hosting/gateway/sessions/revoke", h.RevokeGatewaySession)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/app-hosting/auth/start?host=demo.apps.example.net&gatewayState=st1", nil)
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || !strings.HasPrefix(rec.Header().Get("Location"), "/soha/login?return_to=") {
		t.Fatalf("StartBrowserAuth basePath redirect = (%d, %q), want 302 to /soha/login?return_to=...", rec.Code, rec.Header().Get("Location"))
	}

	revokeRec := httptest.NewRecorder()
	revokeReq := httptest.NewRequest(http.MethodPost, "/api/v1/app-hosting/gateway/sessions/revoke", bytes.NewBufferString(`{"sessionId":"sess-9","userId":"usr-9"}`))
	revokeReq.Header.Set("Authorization", "Bearer gw-secret-token")
	revokeReq.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(revokeRec, revokeReq)
	if revokeRec.Code != http.StatusNoContent {
		t.Fatalf("RevokeGatewaySession status = %d, want 204", revokeRec.Code)
	}
	if stub.revokedToken != "gw-secret-token" || stub.revokedSession != "sess-9" || stub.revokedUser != "usr-9" {
		t.Fatalf("RevokeGatewaySession captured = (%q, %q, %q)", stub.revokedToken, stub.revokedSession, stub.revokedUser)
	}
}
