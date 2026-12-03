package portalinbox

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	appportalinbox "github.com/opensoha/soha/internal/application/portalinbox"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domain "github.com/opensoha/soha/internal/domain/portalinbox"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type fakeService struct {
	listResult    domain.ListResult
	listErr       error
	decideResult  domain.DecisionResult
	decideErr     error
	listCalls     int
	decideCalls   int
	listFilter    domain.Filter
	listPrincipal domainidentity.Principal
	decideItemID  string
	decideInput   domain.DecisionInput
	decideActor   domainidentity.Principal
}

func (f *fakeService) List(_ context.Context, principal domainidentity.Principal, filter domain.Filter) (domain.ListResult, error) {
	f.listCalls++
	f.listPrincipal = principal
	f.listFilter = filter
	return f.listResult, f.listErr
}

func (f *fakeService) Decide(_ context.Context, principal domainidentity.Principal, itemID string, input domain.DecisionInput) (domain.DecisionResult, error) {
	f.decideCalls++
	f.decideActor = principal
	f.decideItemID = itemID
	f.decideInput = input
	return f.decideResult, f.decideErr
}

func testRouter(service Service, principal domainidentity.Principal) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("principal", principal)
		c.Next()
	})
	handler := New(service)
	router.GET("/portal/inbox", handler.List)
	router.POST("/portal/inbox/:itemId/decide", handler.Decide)
	return router
}

func perform(router *gin.Engine, method, target, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func TestListMapsContractAndFilter(t *testing.T) {
	expires := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	service := newListFixture(expires)
	principal := domainidentity.Principal{UserID: "user-1", Roles: []string{"portal-user"}}
	recorder := perform(testRouter(service, principal), http.MethodGet, "/portal/inbox?category=heya&view=all&query=deploy&limit=20", "")
	assertListResponse(t, recorder, service, expires)
}

func newListFixture(expires time.Time) *fakeService {
	service := &fakeService{listResult: domain.ListResult{
		Items: []domain.Item{{
			ID:                     "heya_inquiry:inq-1",
			Category:               domain.CategoryHeya,
			SubKind:                domain.SubKindHeyaInquiry,
			SourceID:               "inq-1",
			Status:                 domain.StatusPending,
			Priority:               domain.PriorityUrgent,
			RiskLevel:              domain.RiskHigh,
			CreatedAt:              expires.Add(-time.Hour),
			ExpiresAt:              &expires,
			Title:                  "Deploy question",
			Summary:                "Please review",
			ResourceName:           "prod",
			EnvironmentOrScope:     "production",
			RequesterUserID:        "user-9",
			RequesterName:          "Asker",
			RequesterDepartment:    "Platform",
			ExpectedDigest:         "sha256:abc",
			TargetPath:             "/ai/workbench",
			CanReply:               true,
			RequiresReasonOnReject: false,
			Metadata:               []domain.MetadataEntry{{Key: "risk", Label: "Risk", Value: "high"}},
		}},
		Counts:          domain.Counts{TotalActionable: 1, Heya: 1, SubmittedPending: 2},
		DegradedSources: []domain.DegradedSource{{Category: domain.CategoryDelivery, Reason: "disabled"}},
	}}
	return service
}

func assertListResponse(t *testing.T, recorder *httptest.ResponseRecorder, service *fakeService, expires time.Time) {
	t.Helper()
	assertListRequest(t, recorder, service)
	envelope := decodeListEnvelope(t, recorder)
	assertListItems(t, envelope, expires)
	assertListAggregates(t, envelope)
}

func assertListRequest(t *testing.T, recorder *httptest.ResponseRecorder, service *fakeService) {
	t.Helper()
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	if recorder.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q", recorder.Header().Get("Cache-Control"))
	}
	if service.listFilter != (domain.Filter{Category: domain.CategoryHeya, View: domain.ViewAll, Query: "deploy", Limit: 20}) {
		t.Fatalf("filter = %#v", service.listFilter)
	}
	if service.listPrincipal.UserID != "user-1" {
		t.Fatalf("principal = %#v", service.listPrincipal)
	}
}

func decodeListEnvelope(t *testing.T, recorder *httptest.ResponseRecorder) sohaapi.PortalInboxListEnvelope {
	t.Helper()
	var envelope sohaapi.PortalInboxListEnvelope
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode: %v body=%s", err, recorder.Body.String())
	}
	return envelope
}

func assertListItems(t *testing.T, envelope sohaapi.PortalInboxListEnvelope, expires time.Time) {
	t.Helper()
	if len(envelope.Data.Items) != 1 {
		t.Fatalf("items = %#v", envelope.Data.Items)
	}
	got := envelope.Data.Items[0]
	if got.ID != "heya_inquiry:inq-1" || got.Category != sohaapi.PortalInboxCategoryHeya || got.Status != sohaapi.PortalInboxItemStatusPending {
		t.Fatalf("item = %#v", got)
	}
	if got.Priority != sohaapi.PortalInboxItemPriorityUrgent || got.RiskLevel != sohaapi.PortalInboxItemRiskLevelHigh || !got.CanReply {
		t.Fatalf("item flags = %#v", got)
	}
	if got.TargetPath != "/ai/workbench" || got.ExpectedDigest != "sha256:abc" || got.ExpiresAt == nil || !got.ExpiresAt.Equal(expires) {
		t.Fatalf("item fields = %#v", got)
	}
	if len(got.Metadata) != 1 || got.Metadata[0].Key != "risk" {
		t.Fatalf("metadata = %#v", got.Metadata)
	}
}

func assertListAggregates(t *testing.T, envelope sohaapi.PortalInboxListEnvelope) {
	t.Helper()
	if envelope.Data.Counts.TotalActionable != 1 || envelope.Data.Counts.Heya != 1 || envelope.Data.Counts.SubmittedPending != 2 {
		t.Fatalf("counts = %#v", envelope.Data.Counts)
	}
	if len(envelope.Data.DegradedSources) != 1 || envelope.Data.DegradedSources[0].Category != sohaapi.PortalInboxCategoryDelivery {
		t.Fatalf("degraded = %#v", envelope.Data.DegradedSources)
	}
}

func TestListForbidden(t *testing.T) {
	service := &fakeService{listErr: fmt.Errorf("%w: missing permission identity.portal.view", apperrors.ErrAccessDenied)}
	recorder := perform(testRouter(service, domainidentity.Principal{UserID: "user-1"}), http.MethodGet, "/portal/inbox", "")
	assertError(t, recorder, http.StatusForbidden, "access_denied")
}

func TestListValidation(t *testing.T) {
	tests := []struct {
		name       string
		target     string
		wantStatus int
		wantCalled bool
	}{
		{name: "invalid category", target: "/portal/inbox?category=bogus", wantStatus: http.StatusBadRequest},
		{name: "invalid view", target: "/portal/inbox?view=bogus", wantStatus: http.StatusBadRequest},
		{name: "invalid limit", target: "/portal/inbox?limit=abc", wantStatus: http.StatusBadRequest},
		{name: "negative limit passes to service", target: "/portal/inbox?limit=-5", wantStatus: http.StatusOK, wantCalled: true},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			service := &fakeService{}
			recorder := perform(testRouter(service, domainidentity.Principal{UserID: "user-1"}), http.MethodGet, tc.target, "")
			if recorder.Code != tc.wantStatus {
				t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
			}
			if tc.wantCalled != (service.listCalls == 1) {
				t.Fatalf("service list calls = %d, wantCalled = %v", service.listCalls, tc.wantCalled)
			}
		})
	}
}

func TestDecideMapsContract(t *testing.T) {
	decidedAt := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	service := &fakeService{decideResult: domain.DecisionResult{
		ID:        "heya_asset_review:asset-1",
		Category:  domain.CategoryHeya,
		Decision:  domain.DecisionApprove,
		Status:    domain.StatusApproved,
		Message:   "approved",
		DecidedAt: decidedAt,
	}}
	body := `{"decision":"approve","reason":"looks good","replyContent":"done","expectedDigest":"sha256:abc"}`
	recorder := perform(testRouter(service, domainidentity.Principal{UserID: "user-1"}), http.MethodPost, "/portal/inbox/heya_asset_review:asset-1/decide", body)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	if service.decideItemID != "heya_asset_review:asset-1" {
		t.Fatalf("item id = %q", service.decideItemID)
	}
	wantInput := domain.DecisionInput{Decision: domain.DecisionApprove, Reason: "looks good", ReplyContent: "done", ExpectedDigest: "sha256:abc"}
	if service.decideInput != wantInput {
		t.Fatalf("input = %#v", service.decideInput)
	}
	if service.decideActor.UserID != "user-1" {
		t.Fatalf("actor = %#v", service.decideActor)
	}
	var envelope sohaapi.PortalInboxDecisionEnvelope
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode: %v body=%s", err, recorder.Body.String())
	}
	data := envelope.Data
	if data.ID != "heya_asset_review:asset-1" || data.Category != sohaapi.PortalInboxCategoryHeya || data.Decision != sohaapi.PortalInboxDecisionActionApprove || data.Status != sohaapi.PortalInboxItemStatusApproved || data.Message != "approved" {
		t.Fatalf("decision data = %#v", data)
	}
	if !data.DecidedAt.Equal(decidedAt) {
		t.Fatalf("decidedAt = %v", data.DecidedAt)
	}
}

func TestDecideForbiddenAndNotFound(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{name: "missing permission", err: fmt.Errorf("%w: missing identity.portal.view", apperrors.ErrAccessDenied), wantStatus: http.StatusForbidden, wantCode: "access_denied"},
		{name: "reason required", err: apperrors.NewBusiness(apperrors.ErrInvalidArgument, "reason_required", "reason required", "原因必填"), wantStatus: http.StatusBadRequest, wantCode: "reason_required"},
		{name: "not found", err: apperrors.ErrNotFound, wantStatus: http.StatusNotFound, wantCode: "not_found"},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			service := &fakeService{decideErr: tc.err}
			recorder := perform(testRouter(service, domainidentity.Principal{UserID: "user-1"}), http.MethodPost, "/portal/inbox/heya_inquiry:inq-1/decide", `{"decision":"reject"}`)
			assertError(t, recorder, tc.wantStatus, tc.wantCode)
		})
	}
}

func TestDecideValidation(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		wantStatus int
	}{
		{name: "invalid json", body: `{`, wantStatus: http.StatusBadRequest},
		{name: "invalid decision", body: `{"decision":"bogus"}`, wantStatus: http.StatusBadRequest},
		{name: "empty decision", body: `{}`, wantStatus: http.StatusBadRequest},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			service := &fakeService{}
			recorder := perform(testRouter(service, domainidentity.Principal{UserID: "user-1"}), http.MethodPost, "/portal/inbox/heya_inquiry:inq-1/decide", tc.body)
			if recorder.Code != tc.wantStatus {
				t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
			}
			if service.decideCalls != 0 {
				t.Fatalf("service decide calls = %d, want 0", service.decideCalls)
			}
		})
	}
}

func TestNilServiceFailsClosed(t *testing.T) {
	router := testRouter(nil, domainidentity.Principal{UserID: "user-1"})
	list := perform(router, http.MethodGet, "/portal/inbox", "")
	assertError(t, list, http.StatusServiceUnavailable, "service_unavailable")
	decide := perform(router, http.MethodPost, "/portal/inbox/heya_inquiry:inq-1/decide", `{"decision":"reply"}`)
	assertError(t, decide, http.StatusServiceUnavailable, "service_unavailable")
}

type roleMatrixReader struct {
	matrix map[string][]string
}

func (r roleMatrixReader) ListRolePermissions(context.Context) (map[string][]string, error) {
	return r.matrix, nil
}

type appHostingPortStub struct {
	items     []domain.Item
	decisions int
}

func (p *appHostingPortStub) ListAppHostingItems(context.Context, domainidentity.Principal) ([]domain.Item, error) {
	return p.items, nil
}

func (p *appHostingPortStub) DecideAppHosting(context.Context, domainidentity.Principal, string, string, domain.DecisionInput) (domain.DecisionResult, error) {
	p.decisions++
	return domain.DecisionResult{Status: domain.StatusRejected}, nil
}

func TestHandlerAndServiceEnforcePermissionAndRejectReason(t *testing.T) {
	port := &appHostingPortStub{items: []domain.Item{{
		SubKind:                domain.SubKindAppHostingVisibility,
		SourceID:               "appr-1",
		RequesterUserID:        "requester",
		CanReject:              true,
		RequiresReasonOnReject: true,
	}}}
	resolver := appaccess.NewPermissionResolver(roleMatrixReader{matrix: map[string][]string{
		"portal-user": {"identity.portal.view"},
		"no-portal":   {"workbench.home.view"},
	}})
	service := appportalinbox.New(resolver, appportalinbox.WithAppHostingSource(port))

	denied := perform(testRouter(service, domainidentity.Principal{UserID: "user-1", Roles: []string{"no-portal"}}), http.MethodPost, "/portal/inbox/app_hosting_visibility:appr-1/decide", `{"decision":"reject","reason":"x"}`)
	assertError(t, denied, http.StatusForbidden, "access_denied")

	allowed := testRouter(service, domainidentity.Principal{UserID: "user-1", Roles: []string{"portal-user"}})
	missingReason := perform(allowed, http.MethodPost, "/portal/inbox/app_hosting_visibility:appr-1/decide", `{"decision":"reject"}`)
	assertError(t, missingReason, http.StatusBadRequest, "reason_required")
	if port.decisions != 0 {
		t.Fatalf("port decisions = %d, want 0 before a valid request", port.decisions)
	}
	rejected := perform(allowed, http.MethodPost, "/portal/inbox/app_hosting_visibility:appr-1/decide", `{"decision":"reject","reason":"no"}`)
	if rejected.Code != http.StatusOK || port.decisions != 1 {
		t.Fatalf("status = %d, decisions = %d, body = %s", rejected.Code, port.decisions, rejected.Body.String())
	}
}

func assertError(t *testing.T, recorder *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if recorder.Code != status {
		t.Fatalf("status = %d, want %d, body = %s", recorder.Code, status, recorder.Body.String())
	}
	var payload struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode error body: %v body=%s", err, recorder.Body.String())
	}
	if payload.Error.Code != code {
		t.Fatalf("error code = %q, want %q, body = %s", payload.Error.Code, code, recorder.Body.String())
	}
}
