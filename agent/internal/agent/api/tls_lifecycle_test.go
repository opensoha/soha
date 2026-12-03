package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	cfgpkg "github.com/opensoha/soha/agent/internal/agent/config"
	cr "github.com/opensoha/soha/contracts/resource"
)

type tlsLifecycleStub struct{ writes int }

func (*tlsLifecycleStub) ListTLSCertificateManagers(context.Context, string) (cr.TLSCertificateManagerList, error) {
	return cr.TLSCertificateManagerList{}, nil
}

func (stub *tlsLifecycleStub) RetryTLSCertificate(_ context.Context, req cr.TLSCertificateRetryRequest) (cr.TLSCertificateRetryResult, error) {
	stub.writes++
	return cr.TLSCertificateRetryResult{Outcome: "accepted", Certificate: cr.TLSCertificateManager{UID: req.UID}}, nil
}

func TestTLSRetryAgentRequiresDedicatedAllowlistAndObservedIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, action, body string
		status, writes     int
	}{
		{"wrong action", actionPlatformResourcesApply, `{"namespace":"team","name":"cert","uid":"uid","resourceVersion":"1","secretName":"secret"}`, http.StatusForbidden, 0},
		{"missing version", cr.TLSCertificateRetryAction, `{"namespace":"team","name":"cert","uid":"uid","secretName":"secret"}`, http.StatusBadRequest, 0},
		{"extra write data", cr.TLSCertificateRetryAction, `{"namespace":"team","name":"cert","uid":"uid","resourceVersion":"1","secretName":"secret","spec":{}}`, http.StatusBadRequest, 0},
		{"scoped action", cr.TLSCertificateRetryAction, `{"namespace":"team","name":"cert","uid":"uid","resourceVersion":"1","secretName":"secret"}`, http.StatusOK, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			router := gin.New()
			stub := &tlsLifecycleStub{}
			registerTLSLifecycleRoutes(router.Group("/api/v1/platform"), stub, newActionPolicy(cfgpkg.SecurityConfig{AllowedActions: []string{tc.action}}, nil, nil))
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, cr.TLSCertificateRetryAgentPath, strings.NewReader(tc.body)))
			if recorder.Code != tc.status || stub.writes != tc.writes {
				t.Fatalf("status=%d writes=%d response=%s", recorder.Code, stub.writes, recorder.Body.String())
			}
		})
	}
}
