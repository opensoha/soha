package providerportal

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	appidentityprovider "github.com/opensoha/soha/internal/application/identityprovider"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	domainportal "github.com/opensoha/soha/internal/domain/providerportal"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type stubStepUpOIDC struct {
	OIDCService
	err error
}

func (s *stubStepUpOIDC) Authorize(context.Context, string, domainidentity.Principal, domainprovider.AuthorizeInput) (domainprovider.AuthorizeResult, error) {
	return domainprovider.AuthorizeResult{}, s.err
}

type stubStepUpSAML struct {
	SAMLService
	ssoErr      error
	preparedTok string
}

func (s *stubStepUpSAML) SAMLSSO(context.Context, string, string, string, domainidentity.Principal, appidentityprovider.SAMLRequestInput) (appidentityprovider.SAMLSSOResult, error) {
	return appidentityprovider.SAMLSSOResult{}, s.ssoErr
}

func (s *stubStepUpSAML) PrepareSAMLSSOLogin(context.Context, string, string, appidentityprovider.SAMLRequestInput) (string, error) {
	return s.preparedTok, nil
}

type stubStepUpProxy struct {
	ProxyService
	result domainprovider.ProxyAuthResult
}

func (s *stubStepUpProxy) ProxyAuth(context.Context, domainidentity.Principal, domainprovider.ProxyAuthInput) (domainprovider.ProxyAuthResult, error) {
	return s.result, nil
}

type stubTwoPhaseInteractor struct {
	PortalInteractor
	authorized bool
	completed  bool
	denied     []string
}

func (s *stubTwoPhaseInteractor) AuthorizeLaunch(context.Context, domainidentity.Principal, string) (domainportal.LaunchDecision, error) {
	s.authorized = true
	return domainportal.LaunchDecision{
		Application:  domainportal.Application{ID: "app-1", Name: "Grafana", LaunchURL: "https://grafana.example.org", ProviderType: "oidc"},
		LaunchURL:    "https://grafana.example.org",
		ProviderType: "oidc",
		Decision:     "allow",
	}, nil
}

func (s *stubTwoPhaseInteractor) CompleteLaunch(context.Context, domainidentity.Principal, domainportal.LaunchDecision) {
	s.completed = true
}

func (s *stubTwoPhaseInteractor) RecordDeniedLaunch(_ context.Context, _ domainidentity.Principal, _ domainportal.Application, reason string) {
	s.denied = append(s.denied, reason)
}

type failingBrowserHandoffCreator struct {
	err error
}

func (f failingBrowserHandoffCreator) CreateBrowserHandoff(context.Context, domainidentity.Principal, domainidentity.AccessContext, domainportal.Application, string) (domainportal.BrowserHandoff, error) {
	if f.err != nil {
		return domainportal.BrowserHandoff{}, f.err
	}
	return domainportal.BrowserHandoff{ID: "h-1", ExpiresAt: time.Now().UTC().Add(time.Minute)}, nil
}

func (f failingBrowserHandoffCreator) AuditBrowserHandoffFailure(context.Context, domainidentity.Principal, string, string) {
}

func TestW7AccessContextMFAParsesJSONBAnySlice(t *testing.T) {
	if !accessContextMFA(domainidentity.AccessContext{
		Metadata: map[string]any{"amr": []any{"pwd", "mfa"}},
	}) {
		t.Fatal("accessContextMFA must accept JSONB-decoded []any amr slice containing mfa")
	}
	if accessContextMFA(domainidentity.AccessContext{
		Metadata: map[string]any{"amr": []any{"pwd"}},
	}) {
		t.Fatal("accessContextMFA must return false when amr only contains pwd")
	}
}

func TestW7OIDCSAMLProxyRedirectToStepUpOnErrMFARequired(t *testing.T) {
	gin.SetMode(gin.TestMode)

	h := New(Services{
		OIDC: &stubStepUpOIDC{err: apperrors.ErrMFARequired},
		SAML: &stubStepUpSAML{ssoErr: apperrors.ErrMFARequired, preparedTok: "saml-resume-1"},
		Proxy: &stubStepUpProxy{result: domainprovider.ProxyAuthResult{
			Decision: domainprovider.ProxyDecisionDeny,
			Reason:   "mfa_required",
		}},
	})
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("principal", domainidentity.Principal{UserID: "usr-1"})
		c.Set("accessContext", domainidentity.AccessContext{SessionID: "sess-1", TokenKind: "session_access"})
		c.Next()
	})
	router.GET("/oauth2/authorize", h.OIDCAuthorize)
	router.GET("/saml2/idp/:providerID/sso", h.SAMLSSO)
	router.GET("/api/v1/provider/proxy/callback", h.ProxyCallback)

	oidcRec := httptest.NewRecorder()
	router.ServeHTTP(oidcRec, httptest.NewRequest(http.MethodGet, "/oauth2/authorize?client_id=c1&redirect_uri=https://rp.example/cb&response_type=code", nil))
	if oidcRec.Code != http.StatusFound || !strings.HasPrefix(oidcRec.Header().Get("Location"), "/auth/step-up?return_to=") {
		t.Fatalf("OIDC step-up redirect = (%d, %q)", oidcRec.Code, oidcRec.Header().Get("Location"))
	}

	samlRec := httptest.NewRecorder()
	router.ServeHTTP(samlRec, httptest.NewRequest(http.MethodGet, "/saml2/idp/p1/sso?SAMLRequest=abc", nil))
	if samlRec.Code != http.StatusFound || !strings.HasPrefix(samlRec.Header().Get("Location"), "/auth/step-up?return_to=") || !strings.Contains(samlRec.Header().Get("Location"), "saml-resume-1") {
		t.Fatalf("SAML step-up redirect = (%d, %q)", samlRec.Code, samlRec.Header().Get("Location"))
	}

	proxyRec := httptest.NewRecorder()
	router.ServeHTTP(proxyRec, httptest.NewRequest(http.MethodGet, "/api/v1/provider/proxy/callback?provider_id=p1&return_to=https://app.example/", nil))
	if proxyRec.Code != http.StatusFound || !strings.HasPrefix(proxyRec.Header().Get("Location"), "/auth/step-up?return_to=") {
		t.Fatalf("Proxy step-up redirect = (%d, %q)", proxyRec.Code, proxyRec.Header().Get("Location"))
	}
}

func TestW7DesktopHandoffFailurePreventsAllowAuditAndRecordsDenied(t *testing.T) {
	gin.SetMode(gin.TestMode)
	interactor := &stubTwoPhaseInteractor{}
	h := New(Services{
		PortalInteractor: interactor,
		BrowserHandoffs:  failingBrowserHandoffCreator{err: errors.New("handoff unavailable")},
	})
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("principal", domainidentity.Principal{UserID: "usr-1"})
		c.Set("accessContext", domainidentity.AccessContext{SessionID: "sess-1", TokenKind: "session_access"})
		c.Next()
	})
	router.POST("/api/v1/portal/applications/:applicationID/launch", h.LaunchPortalApplication)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/portal/applications/app-1/launch", bytes.NewBufferString(`{"surface":"desktop"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code < 400 {
		t.Fatalf("expected error status when handoff creation fails, got %d", rec.Code)
	}
	if !interactor.authorized {
		t.Fatal("expected AuthorizeLaunch to run before CreateBrowserHandoff")
	}
	if interactor.completed {
		t.Fatal("CompleteLaunch must NOT run when CreateBrowserHandoff fails")
	}
	if len(interactor.denied) != 1 {
		t.Fatalf("expected RecordDeniedLaunch called once, got %#v", interactor.denied)
	}
}
