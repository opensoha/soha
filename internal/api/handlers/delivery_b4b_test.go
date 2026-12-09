package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/stretchr/testify/require"
)

const (
	b4bRuntimeRoute     = "/applications/:applicationID/application-environments/:applicationEnvironmentID/services/:serviceID/vm-runtime"
	b4bRuntimePath      = "/applications/app/application-environments/env/services/svc/vm-runtime"
	b4bDeploymentPath   = "/delivery/vm-deployments"
	b4bDeploymentDetail = b4bDeploymentPath + "/deployment"
	b4bCreateFields     = `"applicationId":"app","applicationEnvironmentId":"env","releaseBundleId":"bundle"`
)

type deliveryB4bCall struct {
	operation    string
	principalID  string
	deploymentID string
	input        any
}

type deliveryB4bService struct {
	DeliveryApplicationPodsService
	DeliveryReleaseService
	call deliveryB4bCall
	err  error
}

func (s *deliveryB4bService) GetServiceVMRuntime(_ context.Context, p domainidentity.Principal, app, env, service string) (domaindelivery.VMRuntime, error) {
	s.call = deliveryB4bCall{operation: "runtime", principalID: p.UserID, input: [3]string{app, env, service}}
	return domaindelivery.VMRuntime{ApplicationID: app, ApplicationEnvironmentID: env, ServiceID: service}, s.err
}

func (s *deliveryB4bService) ListVMDeployments(_ context.Context, p domainidentity.Principal, filter domaindelivery.VMDeploymentFilter) ([]domaindelivery.VMDeployment, error) {
	s.call = deliveryB4bCall{operation: "list", principalID: p.UserID, input: filter}
	return nil, s.err
}

func (s *deliveryB4bService) CreateVMDeployment(_ context.Context, p domainidentity.Principal, input domaindelivery.VMDeployInput) (domaindelivery.VMDeployment, error) {
	return s.deploymentResult("create", p, "", input)
}

func (s *deliveryB4bService) GetVMDeployment(_ context.Context, p domainidentity.Principal, id string) (domaindelivery.VMDeployment, error) {
	return s.deploymentResult("get", p, id, nil)
}

func (s *deliveryB4bService) ReprobeVMDeployment(_ context.Context, p domainidentity.Principal, id string, input domaindelivery.VMReprobeInput) (domaindelivery.VMDeployment, error) {
	return s.deploymentResult("reprobe", p, id, input)
}

func (s *deliveryB4bService) RetryFailedVMDeployment(_ context.Context, p domainidentity.Principal, id string, input domaindelivery.VMRetryFailedInput) (domaindelivery.VMDeployment, error) {
	return s.deploymentResult("retry-failed", p, id, input)
}

func (s *deliveryB4bService) CreateVMRollbackDeployment(_ context.Context, p domainidentity.Principal, id string, input domaindelivery.VMRollbackInput) (domaindelivery.VMDeployment, error) {
	return s.deploymentResult("rollback", p, id, input)
}

func (s *deliveryB4bService) CancelVMDeployment(_ context.Context, p domainidentity.Principal, id string, input domaindelivery.VMCancelInput) (domaindelivery.VMDeployment, error) {
	return s.deploymentResult("cancel", p, id, input)
}

func (s *deliveryB4bService) deploymentResult(operation string, p domainidentity.Principal, id string, input any) (domaindelivery.VMDeployment, error) {
	s.call = deliveryB4bCall{operation: operation, principalID: p.UserID, deploymentID: id, input: input}
	return domaindelivery.VMDeployment{ID: "result-" + operation}, s.err
}

func deliveryB4bTestRouter(service *deliveryB4bService) *gin.Engine {
	h := &DeliveryHandler{pods: service, releases: service}
	router := gin.New()
	protected := router.Group("", func(c *gin.Context) { c.Set("principal", domainidentity.Principal{UserID: "operator"}) })
	protected.GET(b4bRuntimeRoute, h.GetApplicationServiceVMRuntime)
	protected.GET(b4bDeploymentPath, h.ListVMDeployments)
	protected.POST(b4bDeploymentPath, h.CreateVMDeployment)
	protected.GET(b4bDeploymentPath+"/:deploymentID", h.GetVMDeployment)
	protected.POST(b4bDeploymentPath+"/:deploymentID/reprobe", h.ReprobeVMDeployment)
	protected.POST(b4bDeploymentPath+"/:deploymentID/retry-failed", h.RetryFailedVMDeployment)
	protected.POST(b4bDeploymentPath+"/:deploymentID/rollback", h.CreateVMRollbackDeployment)
	protected.POST(b4bDeploymentPath+"/:deploymentID/cancel", h.CancelVMDeployment)
	return router
}

func deliveryB4bRequest(router *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	out := httptest.NewRecorder()
	router.ServeHTTP(out, req)
	return out
}

func TestDeliveryB4bVMRuntime(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
	}{
		{"runtime", nil, http.StatusOK},
		{"forbidden", apperrors.ErrAccessDenied, http.StatusForbidden},
		{"missing", apperrors.ErrNotFound, http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &deliveryB4bService{err: tc.err}
			out := deliveryB4bRequest(deliveryB4bTestRouter(service), http.MethodGet, b4bRuntimePath, "")
			require.Equal(t, tc.status, out.Code, out.Body.String())
			require.Equal(t, "no-store", out.Header().Get("Cache-Control"))
			require.Equal(t, deliveryB4bCall{operation: "runtime", principalID: "operator", input: [3]string{"app", "env", "svc"}}, service.call)
			if tc.err == nil {
				var envelope struct{ Data domaindelivery.VMRuntime }
				require.NoError(t, json.Unmarshal(out.Body.Bytes(), &envelope))
				require.Equal(t, "app", envelope.Data.ApplicationID)
				require.Equal(t, "env", envelope.Data.ApplicationEnvironmentID)
				require.Equal(t, "svc", envelope.Data.ServiceID)
			}
		})
	}
}

func TestDeliveryB4bListVMDeployments(t *testing.T) {
	for _, tc := range []struct {
		name, query string
		filter      domaindelivery.VMDeploymentFilter
	}{
		{"defaults", "", domaindelivery.VMDeploymentFilter{}},
		{"minimum limit and offset", "?limit=1&offset=0", domaindelivery.VMDeploymentFilter{Limit: 1}},
		{"all filters", "?applicationId=app&applicationEnvironmentId=env&serviceId=svc&status=partial_success&limit=200&offset=7",
			domaindelivery.VMDeploymentFilter{ApplicationID: "app", ApplicationEnvironmentID: "env", ServiceID: "svc", Status: "partial_success", Limit: 200, Offset: 7}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &deliveryB4bService{}
			out := deliveryB4bRequest(deliveryB4bTestRouter(service), http.MethodGet, b4bDeploymentPath+tc.query, "")
			require.Equal(t, http.StatusOK, out.Code, out.Body.String())
			require.JSONEq(t, `{"data":[]}`, out.Body.String())
			require.Equal(t, deliveryB4bCall{operation: "list", principalID: "operator", input: tc.filter}, service.call)
		})
	}
}

func TestDeliveryB4bListVMDeploymentsRejectsInvalidQuery(t *testing.T) {
	for _, query := range []string{"limit=", "limit=0", "limit=-1", "limit=201", "limit=no", "offset=", "offset=-1", "offset=1.5", "status=", "status=invalid"} {
		t.Run(query, func(t *testing.T) {
			service := &deliveryB4bService{}
			out := deliveryB4bRequest(deliveryB4bTestRouter(service), http.MethodGet, b4bDeploymentPath+"?"+query, "")
			require.Equal(t, http.StatusBadRequest, out.Code, out.Body.String())
			require.Empty(t, service.call)
		})
	}
}

func TestDeliveryB4bCreateVMDeployment(t *testing.T) {
	const fields = b4bCreateFields + `,"serviceId":"svc","targetId":"target","artifactFilePath":"app.zip","expectedCommandRevision":7,"vmIds":["vm-1","vm-2"],"waveSize":2`
	stop, continueOnFailure := true, false
	for _, tc := range []struct {
		name, override string
		stop           *bool
	}{
		{"inherits target configuration", "", nil},
		{"explicit true", `,"stopOnWaveFailure":true`, &stop},
		{"explicit false", `,"stopOnWaveFailure":false`, &continueOnFailure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &deliveryB4bService{}
			out := deliveryB4bRequest(deliveryB4bTestRouter(service), http.MethodPost, b4bDeploymentPath, "{"+fields+tc.override+"}")
			requireDeliveryB4bDeployment(t, out, http.StatusCreated, "result-create")
			require.Equal(t, deliveryB4bCall{operation: "create", principalID: "operator", input: domaindelivery.VMDeployInput{
				ApplicationID: "app", ApplicationEnvironmentID: "env", ReleaseBundleID: "bundle", ServiceID: "svc", TargetID: "target",
				ArtifactFilePath: "app.zip", ExpectedCommandRevision: 7, VMIDs: []string{"vm-1", "vm-2"}, WaveSize: 2, StopOnWaveFailure: tc.stop,
			}}, service.call)
		})
	}
}

func TestDeliveryB4bGetVMDeployment(t *testing.T) {
	service := &deliveryB4bService{}
	out := deliveryB4bRequest(deliveryB4bTestRouter(service), http.MethodGet, b4bDeploymentDetail, "")
	requireDeliveryB4bDeployment(t, out, http.StatusOK, "result-get")
	require.Equal(t, deliveryB4bCall{operation: "get", principalID: "operator", deploymentID: "deployment"}, service.call)
}

func TestDeliveryB4bVMDeploymentRecovery(t *testing.T) {
	ids := []string{"vm-1"}
	for _, tc := range []struct {
		action, body string
		status       int
		input, empty any
	}{
		{"reprobe", `{"vmIds":["vm-1"]}`, http.StatusOK, domaindelivery.VMReprobeInput{VMIDs: ids}, domaindelivery.VMReprobeInput{}},
		{"retry-failed", `{"vmIds":["vm-1"],"expectedCommandRevision":7}`, http.StatusCreated,
			domaindelivery.VMRetryFailedInput{VMIDs: ids, ExpectedCommandRevision: 7}, domaindelivery.VMRetryFailedInput{}},
		{"rollback", `{"vmIds":["vm-1"],"releaseBundleId":"prior-bundle","reason":"restore"}`, http.StatusCreated,
			domaindelivery.VMRollbackInput{VMIDs: ids, ReleaseBundleID: "prior-bundle", Reason: "restore"}, domaindelivery.VMRollbackInput{}},
		{"cancel", `{"vmIds":["vm-1"],"reason":"manual stop"}`, http.StatusOK,
			domaindelivery.VMCancelInput{VMIDs: ids, Reason: "manual stop"}, domaindelivery.VMCancelInput{}},
	} {
		t.Run(tc.action, func(t *testing.T) {
			for _, body := range []struct {
				name, value string
				want        any
			}{
				{"provided", tc.body, tc.input}, {"omitted", "", tc.empty}, {"empty object", "{}", tc.empty},
			} {
				t.Run(body.name, func(t *testing.T) {
					service := &deliveryB4bService{}
					out := deliveryB4bRequest(deliveryB4bTestRouter(service), http.MethodPost, b4bDeploymentDetail+"/"+tc.action, body.value)
					requireDeliveryB4bDeployment(t, out, tc.status, "result-"+tc.action)
					require.Equal(t, deliveryB4bCall{operation: tc.action, principalID: "operator", deploymentID: "deployment", input: body.want}, service.call)
				})
			}
		})
	}
}

func TestDeliveryB4bRejectsInvalidVMDeploymentJSON(t *testing.T) {
	for _, tc := range []struct{ name, path, body string }{
		{"empty create body", b4bDeploymentPath, ""},
		{"missing required field", b4bDeploymentPath, `{"applicationId":"app","applicationEnvironmentId":"env"}`},
		{"unknown create field", b4bDeploymentPath, "{" + b4bCreateFields + `,"unexpected":true}`},
		{"null wave flag", b4bDeploymentPath, "{" + b4bCreateFields + `,"stopOnWaveFailure":null}`},
		{"string wave flag", b4bDeploymentPath, "{" + b4bCreateFields + `,"stopOnWaveFailure":"false"}`},
		{"duplicate wave flag", b4bDeploymentPath, "{" + b4bCreateFields + `,"stopOnWaveFailure":true,"stopOnWaveFailure":false}`},
		{"unknown reprobe field", b4bDeploymentDetail + "/reprobe", `{"unexpected":true}`},
		{"unknown retry field", b4bDeploymentDetail + "/retry-failed", `{"unexpected":true}`},
		{"unknown rollback field", b4bDeploymentDetail + "/rollback", `{"unexpected":true}`},
		{"unknown cancel field", b4bDeploymentDetail + "/cancel", `{"unexpected":true}`},
		{"null recovery body", b4bDeploymentDetail + "/cancel", `null`},
		{"trailing value", b4bDeploymentDetail + "/cancel", `{} {}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &deliveryB4bService{}
			out := deliveryB4bRequest(deliveryB4bTestRouter(service), http.MethodPost, tc.path, tc.body)
			require.Equal(t, http.StatusBadRequest, out.Code, out.Body.String())
			require.Empty(t, service.call)
		})
	}
}

func requireDeliveryB4bDeployment(t *testing.T, out *httptest.ResponseRecorder, status int, id string) {
	t.Helper()
	require.Equal(t, status, out.Code, out.Body.String())
	var envelope struct{ Data domaindelivery.VMDeployment }
	require.NoError(t, json.Unmarshal(out.Body.Bytes(), &envelope))
	require.Equal(t, id, envelope.Data.ID)
}
