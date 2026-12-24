package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainwork "github.com/opensoha/soha/internal/domain/work"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type stubWorkService struct {
	WorkService
	err error
}

func (s stubWorkService) RegisterDevice(context.Context, domainidentity.Principal, domainwork.DeviceRegisterRequest) (domainwork.Device, bool, error) {
	return domainwork.Device{ID: "d1", DeviceID: "dev-1"}, true, s.err
}
func (s stubWorkService) GetPolicy(context.Context, domainidentity.Principal, string, string) (domainwork.Policy, error) {
	return domainwork.Policy{PolicyVersion: "v1", MandatorySync: true}, s.err
}
func (s stubWorkService) IngestOutbox(context.Context, domainidentity.Principal, domainwork.OutboxIngestRequest) (domainwork.OutboxIngestResult, error) {
	return domainwork.OutboxIngestResult{DeviceID: "dev-1", AcceptedCount: 1}, s.err
}
func (s stubWorkService) ReconcileSync(context.Context, domainidentity.Principal, domainwork.SyncReconcileRequest) (domainwork.SyncReconcileResult, error) {
	return domainwork.SyncReconcileResult{InSync: true}, s.err
}
func (s stubWorkService) CreateArtifactUploadTicket(context.Context, domainidentity.Principal, domainwork.ArtifactUploadTicketRequest) (domainwork.ArtifactUploadTicket, error) {
	return domainwork.ArtifactUploadTicket{ArtifactID: "a1", UploadMode: domainwork.UploadModeMetadataOnly}, s.err
}
func (s stubWorkService) GetUsageSummary(context.Context, domainidentity.Principal) (domainwork.UsageSummary, error) {
	return domainwork.UsageSummary{UserID: "u1"}, s.err
}
func (s stubWorkService) SubmitFeedback(context.Context, domainidentity.Principal, domainwork.FeedbackRequest) (domainwork.FeedbackReceipt, error) {
	return domainwork.FeedbackReceipt{FeedbackID: "f1", Status: "received"}, s.err
}
func (s stubWorkService) GetAdminOverview(context.Context, domainidentity.Principal) (domainwork.AdminOverview, error) {
	return domainwork.AdminOverview{ActiveDevices: 2, TotalSessions: 5}, s.err
}
func (s stubWorkService) ListCatalogAssets(context.Context, domainidentity.Principal, domainwork.CatalogFilter) ([]domainwork.CatalogAsset, error) {
	return []domainwork.CatalogAsset{}, s.err
}
func (s stubWorkService) GetMySeatStatus(context.Context, domainidentity.Principal) (domainwork.SeatMeStatus, error) {
	return domainwork.SeatMeStatus{HasSeat: true, Enforced: false, Status: "active", OrgID: "default", Role: "member"}, s.err
}
func (s stubWorkService) AcceptInvite(context.Context, domainidentity.Principal, string) (domainwork.SeatMeStatus, error) {
	return domainwork.SeatMeStatus{HasSeat: true, Enforced: true, Status: "active", OrgID: "sales", Role: "member"}, s.err
}
func (s stubWorkService) ListAdminSeats(context.Context, domainidentity.Principal) (domainwork.AdminSeatsOverview, error) {
	return domainwork.AdminSeatsOverview{ActiveSeats: 1, Seats: []domainwork.Seat{}}, s.err
}
func (s stubWorkService) UpsertAdminSeat(context.Context, domainidentity.Principal, domainwork.SeatGrantRequest) (domainwork.Seat, error) {
	return domainwork.Seat{ID: "s1", UserID: "u1", Status: "active"}, s.err
}
func (s stubWorkService) RevokeAdminSeat(context.Context, domainidentity.Principal, string) (domainwork.Seat, error) {
	return domainwork.Seat{ID: "s1", UserID: "u1", Status: "revoked"}, s.err
}
func (s stubWorkService) UpdateSeatSettings(context.Context, domainidentity.Principal, domainwork.SeatSettingsUpdateRequest) (domainwork.SeatSettings, error) {
	return domainwork.SeatSettings{EnforceSeatCheck: true, SeatLimit: 50}, s.err
}
func (s stubWorkService) ListAdminInvites(context.Context, domainidentity.Principal) ([]domainwork.Invite, error) {
	return []domainwork.Invite{}, s.err
}
func (s stubWorkService) CreateAdminInvite(context.Context, domainidentity.Principal, domainwork.InviteCreateRequest) (domainwork.Invite, error) {
	return domainwork.Invite{ID: "i1", Code: "SOHA-TEST-1234", Status: "active"}, s.err
}
func (s stubWorkService) RevokeAdminInvite(context.Context, domainidentity.Principal, string) (domainwork.Invite, error) {
	return domainwork.Invite{ID: "i1", Code: "SOHA-TEST-1234", Status: "revoked"}, s.err
}

func TestWorkHandlerEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := NewWorkHandler(stubWorkService{})
	r.POST("/work/devices/register", h.RegisterDevice)
	r.GET("/work/policy", h.GetPolicy)
	r.POST("/work/sync/outbox", h.IngestOutbox)
	r.GET("/work/admin/overview", h.GetAdminOverview)
	r.GET("/work/catalog/assets", h.ListCatalogAssets)
	r.GET("/work/seats/me", h.GetMySeatStatus)
	r.POST("/work/invites/:code/accept", h.AcceptInvite)
	r.GET("/work/admin/seats", h.ListAdminSeats)
	r.POST("/work/admin/seats", h.UpsertAdminSeat)
	r.DELETE("/work/admin/seats/:userID", h.RevokeAdminSeat)
	r.PATCH("/work/admin/seats/settings", h.UpdateSeatSettings)
	r.GET("/work/admin/invites", h.ListAdminInvites)
	r.POST("/work/admin/invites", h.CreateAdminInvite)
	r.POST("/work/admin/invites/:inviteID/revoke", h.RevokeAdminInvite)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/work/devices/register", strings.NewReader(`{invalid`))
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid JSON, got %d", w.Code)
	}

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/work/devices/register", strings.NewReader(`{"deviceId":"dev-1"}`))
	r.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201 on register, got %d", w.Code)
	}

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/work/policy?appVersion=2.2.2", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on policy, got %d", w.Code)
	}

	rf := gin.New()
	rf.GET("/work/policy", NewWorkHandler(stubWorkService{err: apperrors.ErrAccessDenied}).GetPolicy)
	wf := httptest.NewRecorder()
	rf.ServeHTTP(wf, httptest.NewRequest(http.MethodGet, "/work/policy", nil))
	if wf.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on forbidden service error, got %d", wf.Code)
	}

	wBig := httptest.NewRecorder()
	bigReg := `{"deviceId":"` + strings.Repeat("a", int(maxWorkJSONBytes)+16) + `"}`
	r.ServeHTTP(wBig, httptest.NewRequest(http.MethodPost, "/work/devices/register", strings.NewReader(bigReg)))
	if wBig.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 on oversized register payload, got %d", wBig.Code)
	}

	wBigOutbox := httptest.NewRecorder()
	bigOutbox := `{"deviceId":"` + strings.Repeat("a", int(maxWorkOutboxBytes)+16) + `"}`
	r.ServeHTTP(wBigOutbox, httptest.NewRequest(http.MethodPost, "/work/sync/outbox", strings.NewReader(bigOutbox)))
	if wBigOutbox.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 on oversized outbox payload, got %d", wBigOutbox.Code)
	}

	wo := httptest.NewRecorder()
	r.ServeHTTP(wo, httptest.NewRequest(http.MethodGet, "/work/admin/overview", nil))
	if wo.Code != http.StatusOK {
		t.Fatalf("expected 200 on admin overview, got %d", wo.Code)
	}
	wc := httptest.NewRecorder()
	r.ServeHTTP(wc, httptest.NewRequest(http.MethodGet, "/work/catalog/assets", nil))
	if wc.Code != http.StatusOK {
		t.Fatalf("expected 200 on catalog assets, got %d", wc.Code)
	}
	for _, tc := range []struct {
		method string
		path   string
		body   string
		status int
	}{
		{http.MethodGet, "/work/seats/me", "", http.StatusOK},
		{http.MethodPost, "/work/invites/SOHA-TEST-1234/accept", "", http.StatusOK},
		{http.MethodGet, "/work/admin/seats", "", http.StatusOK},
		{http.MethodPost, "/work/admin/seats", `{"userId":"u1"}`, http.StatusOK},
		{http.MethodDelete, "/work/admin/seats/u1", "", http.StatusOK},
		{http.MethodPatch, "/work/admin/seats/settings", `{"enforceSeatCheck":true,"seatLimit":50}`, http.StatusOK},
		{http.MethodGet, "/work/admin/invites", "", http.StatusOK},
		{http.MethodPost, "/work/admin/invites", `{"orgId":"sales","maxUses":5}`, http.StatusCreated},
		{http.MethodPost, "/work/admin/invites/i1/revoke", "", http.StatusOK},
	} {
		rec := httptest.NewRecorder()
		var req *http.Request
		if tc.body != "" {
			req = httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
		} else {
			req = httptest.NewRequest(tc.method, tc.path, nil)
		}
		r.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Fatalf("%s %s expected %d, got %d (%s)", tc.method, tc.path, tc.status, rec.Code, rec.Body.String())
		}
	}
}
