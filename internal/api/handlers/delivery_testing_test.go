package handlers

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	appdeliverytest "github.com/opensoha/soha/internal/application/deliverytest"
	appexecution "github.com/opensoha/soha/internal/application/execution"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domaintest "github.com/opensoha/soha/internal/domain/deliverytest"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/stretchr/testify/require"
)

type testingHTTPService struct {
	DeliveryTestingPlans
	DeliveryTestingRuns
	DeliveryTestingUploads
	filter  domaintest.TestPlanFilter
	uploads int
}

type chunkedUploadHTTPService struct {
	*testingHTTPService
	options appexecution.UploadTicketOptions
	part    int
	body    string
}

func (s *chunkedUploadHTTPService) IssueUploadTicketWithOptions(_ context.Context, taskID, token string, options appexecution.UploadTicketOptions) (domaindelivery.ArtifactUploadTicket, error) {
	if taskID != "task-1" || token != "callback" {
		return domaindelivery.ArtifactUploadTicket{}, apperrors.ErrUnauthorized
	}
	s.options = options
	return domaindelivery.ArtifactUploadTicket{ID: "ticket-1", UploadToken: "upload", UploadMode: options.UploadMode}, nil
}

func (s *chunkedUploadHTTPService) UploadTicketPart(_ context.Context, ticketID, token string, part int, body io.Reader) (domaindelivery.ArtifactUploadTicket, error) {
	if ticketID != "ticket-1" || token != "upload" {
		return domaindelivery.ArtifactUploadTicket{}, apperrors.ErrUnauthorized
	}
	raw, err := io.ReadAll(body)
	s.part, s.body = part, string(raw)
	return domaindelivery.ArtifactUploadTicket{ID: ticketID, Status: "issued"}, err
}

func (*chunkedUploadHTTPService) CompleteChunkedUploadTicket(_ context.Context, ticketID, token string) (domaindelivery.ArtifactUploadTicket, domaindelivery.ExecutionArtifact, error) {
	if ticketID != "ticket-1" || token != "upload" {
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, apperrors.ErrUnauthorized
	}
	return domaindelivery.ArtifactUploadTicket{ID: ticketID, Status: "completed"}, domaindelivery.ExecutionArtifact{ID: "artifact-1"}, nil
}

func (s *testingHTTPService) ListTestPlans(_ context.Context, _ domainidentity.Principal, filter domaintest.TestPlanFilter) ([]domaintest.TestPlan, error) {
	s.filter = filter
	return nil, nil
}

func (*testingHTTPService) CreateTestPlan(_ context.Context, _ domainidentity.Principal, input domaintest.TestPlanInput) (domaintest.TestPlan, error) {
	return domaintest.TestPlan{ID: "plan-1", ApplicationID: input.ApplicationID, Key: input.Key, Version: 1}, nil
}

func (*testingHTTPService) UpdateTestPlan(_ context.Context, _ domainidentity.Principal, id string, input domaintest.TestPlanInput) (domaintest.TestPlan, error) {
	if input.ExpectedVersion != 1 {
		return domaintest.TestPlan{}, apperrors.ErrConflict
	}
	return domaintest.TestPlan{ID: id, Version: 2}, nil
}

func (*testingHTTPService) DeleteTestPlan(context.Context, domainidentity.Principal, string) error {
	return nil
}

func (s *testingHTTPService) PreviewReport(_ context.Context, _ domainidentity.Principal, id string) ([]byte, string, string, error) {
	if id != "run-1" {
		return nil, "", "", apperrors.ErrAccessDenied
	}
	contentType, csp := appdeliverytest.SafePreviewHeaders(domaintest.ReportFormatHTMLFile)
	return []byte("<p>report</p>"), contentType, csp, nil
}

func (*testingHTTPService) IssueUploadTicketForTask(_ context.Context, id, token, kind, path, contentType string, maxBytes int64) (domaintest.ArtifactUploadTicket, error) {
	if id != "task-1" || token != "callback" {
		return domaintest.ArtifactUploadTicket{}, apperrors.ErrUnauthorized
	}
	return domaintest.ArtifactUploadTicket{
		ID: "ticket-1", UploadToken: "upload", ExecutionTaskID: id, ArtifactKind: kind, RelativePath: path,
		ContentType: contentType, MaxBytes: maxBytes,
	}, nil
}

func (s *testingHTTPService) CompleteUploadTicket(_ context.Context, id, token string, body io.Reader) (domaintest.ArtifactUploadTicket, domaindelivery.ExecutionArtifact, error) {
	raw, err := io.ReadAll(body)
	if err != nil {
		return domaintest.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, err
	}
	if id != "ticket-1" || token != "upload" || string(raw) != "<testsuite/>" {
		return domaintest.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, apperrors.ErrUnauthorized
	}
	s.uploads++
	return domaintest.ArtifactUploadTicket{ID: id, Status: "completed"}, domaindelivery.ExecutionArtifact{ID: "artifact"}, nil
}

func TestDeliveryTestingPlanHTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	service := &testingHTTPService{}
	handler := &DeliveryTestingHandler{plans: service}
	router := gin.New()
	router.GET("/delivery/test-plans", handler.ListTestPlans)
	router.POST("/delivery/test-plans", handler.CreateTestPlan)
	router.PUT("/delivery/test-plans/:testPlanID", handler.UpdateTestPlan)
	router.DELETE("/delivery/test-plans/:testPlanID", handler.DeleteTestPlan)

	for _, tc := range []struct {
		name, method, path, body, response string
		status                             int
	}{
		{"list", "GET", "?enabled=false&limit=13&offset=2", "", `"data":[]`, 200},
		{"create", "POST", "", `{"applicationId":"app","key":"smoke","name":"Smoke","testKind":"smoke","executionMode":"ci_agent_runner"}`, `"id":"plan-1"`, 201},
		{"update", "PUT", "/plan-1", `{"expectedVersion":1}`, `"version":2`, 200},
		{"stale version", "PUT", "/plan-1", `{"expectedVersion":9}`, `"code":"conflict"`, 409},
		{"delete", "DELETE", "/plan-1", "", "", 204},
		{"bad query", "GET", "?limit=abc", "", `"code":"invalid_argument"`, 400},
		{"trailing JSON", "POST", "", `{}{}`, `"code":"invalid_argument"`, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			request := httptest.NewRequest(tc.method, "/delivery/test-plans"+tc.path, strings.NewReader(tc.body))
			router.ServeHTTP(response, request)
			require.Equal(t, tc.status, response.Code, response.Body.String())
			if tc.response != "" {
				require.Contains(t, response.Body.String(), tc.response)
			}
			if tc.status == 204 {
				require.Empty(t, response.Body.String())
			}
			if tc.name == "list" {
				require.NotNil(t, service.filter.Enabled)
				require.False(t, *service.filter.Enabled)
				require.Equal(t, 13, service.filter.Limit)
				require.Equal(t, 2, service.filter.Offset)
			}
		})
	}
}

func TestDeliveryTestingReportPreviewHTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := &DeliveryTestingHandler{runs: &testingHTTPService{}}
	router := gin.New()
	router.GET("/delivery/test-runs/:testRunID/report/preview", handler.PreviewReport)

	for _, tc := range []struct {
		name, runID, contentType string
		status                   int
	}{
		{"allowed", "run-1", "text/html; charset=utf-8", http.StatusOK},
		{"forbidden", "run-2", "application/json; charset=utf-8", http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest("GET", "/delivery/test-runs/"+tc.runID+"/report/preview", nil))
			require.Equal(t, tc.status, response.Code)
			require.Equal(t, tc.contentType, response.Header().Get("Content-Type"))
			require.Equal(t, "nosniff", response.Header().Get("X-Content-Type-Options"))
			require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
			require.Contains(t, response.Header().Get("Content-Security-Policy"), "default-src 'none'; sandbox")
			if tc.status == http.StatusOK {
				require.Equal(t, "<p>report</p>", response.Body.String())
			}
		})
	}
}

func TestDeliveryTestingArtifactUploadHTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	service := &testingHTTPService{}
	handler := &DeliveryTestingHandler{uploads: service}
	router := gin.New()
	router.POST("/delivery/execution-tasks/:taskID/artifact-upload-tickets", handler.IssueUploadTicket)
	router.PUT("/delivery/artifact-uploads/:ticketID", handler.CompleteUploadTicket)

	for _, tc := range []struct {
		name, token string
		status      int
	}{{"valid callback", "callback", 201}, {"invalid callback", "wrong", 401}} {
		t.Run(tc.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			body := `{"callbackToken":"` + tc.token + `","artifactKind":"test_report","relativePath":"report.xml","contentType":"application/xml","maxBytes":200}`
			router.ServeHTTP(response, httptest.NewRequest("POST", "/delivery/execution-tasks/task-1/artifact-upload-tickets", strings.NewReader(body)))
			require.Equal(t, tc.status, response.Code, response.Body.String())
			require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
			if tc.status == 201 {
				require.Contains(t, response.Body.String(), `"uploadToken":"upload"`)
				require.Contains(t, response.Body.String(), `"relativePath":"report.xml"`)
			}
		})
	}
	for _, tc := range []struct {
		name          string
		token, bearer string
		duplicate     bool
		status        int
	}{
		{name: "upload header", token: "upload", status: 200},
		{name: "bearer header", bearer: "Bearer upload", status: 200},
		{name: "wrong token", bearer: "Bearer wrong", status: 401},
		{name: "missing token", status: 401},
		{name: "both credentials", token: "upload", bearer: "Bearer upload", status: 401},
		{name: "duplicate token header", token: "upload", duplicate: true, status: 401},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := service.uploads
			request := httptest.NewRequest("PUT", "/delivery/artifact-uploads/ticket-1", strings.NewReader("<testsuite/>"))
			if tc.token != "" {
				request.Header.Set("X-Soha-Upload-Token", tc.token)
			}
			if tc.duplicate {
				request.Header.Add("X-Soha-Upload-Token", tc.token)
			}
			if tc.bearer != "" {
				request.Header.Set("Authorization", tc.bearer)
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			require.Equal(t, tc.status, response.Code, response.Body.String())
			if tc.status == 200 {
				require.Equal(t, calls+1, service.uploads)
				require.Contains(t, response.Body.String(), `"status":"completed"`)
			} else {
				require.Equal(t, calls, service.uploads)
			}
		})
	}
}

func TestDeliveryTestingIssueChunkedUploadTicketPassesOptions(t *testing.T) {
	service := &chunkedUploadHTTPService{testingHTTPService: &testingHTTPService{}}
	handler := &DeliveryTestingHandler{uploads: service}
	router := gin.New()
	router.POST("/delivery/execution-tasks/:taskID/artifact-upload-tickets", handler.IssueUploadTicket)
	response := httptest.NewRecorder()
	body := `{"callbackToken":"callback","artifactKind":"file_artifact","relativePath":"dist/app.zip","contentType":"application/zip","maxBytes":200,"storageIntegrationId":"storage-1","uploadMode":"chunked","expectedPartCount":3,"fileMetadata":{"format":"zip"}}`
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/delivery/execution-tasks/task-1/artifact-upload-tickets", strings.NewReader(body)))
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), `"uploadMode":"chunked"`)
	require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
	require.Equal(t, appexecution.UploadTicketOptions{
		ArtifactKind: "file_artifact", RelativePath: "dist/app.zip", ContentType: "application/zip",
		MaxBytes: 200, StorageIntegrationID: "storage-1", UploadMode: "chunked", ExpectedPartCount: 3,
		FileMetadata: map[string]string{"format": "zip"},
	}, service.options)
}

func TestDeliveryTestingChunkedUploadHTTP(t *testing.T) {
	for _, tc := range []struct {
		name, method, path, token, response string
		status, part                        int
		legacy                              bool
	}{
		{name: "part number lower limit", method: http.MethodPut, path: "/parts/1", token: "upload", status: 200, part: 1, response: `"status":"issued"`},
		{name: "part number upper limit", method: http.MethodPut, path: "/parts/1000", token: "upload", status: 200, part: 1000, response: `"status":"issued"`},
		{name: "complete", method: http.MethodPost, path: "/complete", token: "upload", status: 200, response: `"status":"completed"`},
		{name: "part missing token", method: http.MethodPut, path: "/parts/1", status: 401, response: `"code":"unauthorized"`},
		{name: "part wrong token", method: http.MethodPut, path: "/parts/1", token: "wrong", status: 401, response: `"code":"unauthorized"`},
		{name: "complete missing token", method: http.MethodPost, path: "/complete", status: 401, response: `"code":"unauthorized"`},
		{name: "complete wrong token", method: http.MethodPost, path: "/complete", token: "wrong", status: 401, response: `"code":"unauthorized"`},
		{name: "zero part", method: http.MethodPut, path: "/parts/0", token: "upload", status: 400, response: `"code":"invalid_argument"`},
		{name: "too large part", method: http.MethodPut, path: "/parts/1001", token: "upload", status: 400, response: `"code":"invalid_argument"`},
		{name: "nonnumeric part", method: http.MethodPut, path: "/parts/first", token: "upload", status: 400, response: `"code":"invalid_argument"`},
		{name: "part unavailable", method: http.MethodPut, path: "/parts/1", token: "upload", status: 503, legacy: true, response: `"code":"unsupported_operation"`},
		{name: "complete unavailable", method: http.MethodPost, path: "/complete", token: "upload", status: 503, legacy: true, response: `"code":"unsupported_operation"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &chunkedUploadHTTPService{testingHTTPService: &testingHTTPService{}}
			handler := &DeliveryTestingHandler{uploads: service}
			if tc.legacy {
				handler.uploads = service.testingHTTPService
			}
			router := gin.New()
			router.PUT("/delivery/artifact-uploads/:ticketID/parts/:partNumber", handler.UploadTicketPart)
			router.POST("/delivery/artifact-uploads/:ticketID/complete", handler.CompleteChunkedUploadTicket)
			const body = "\x00artifact part"
			request := httptest.NewRequest(tc.method, "/delivery/artifact-uploads/ticket-1"+tc.path, strings.NewReader(body))
			if tc.token != "" {
				request.Header.Set("Authorization", "Bearer "+tc.token)
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			require.Equal(t, tc.status, response.Code, response.Body.String())
			require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
			require.Contains(t, response.Body.String(), tc.response)
			require.Equal(t, tc.part, service.part)
			if tc.part != 0 {
				require.Equal(t, body, service.body)
			}
		})
	}
}
