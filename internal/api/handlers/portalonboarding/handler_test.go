package portalonboarding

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
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domain "github.com/opensoha/soha/internal/domain/portalonboarding"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type stubService struct {
	checklist domain.Checklist
	err       error
	updates   []domain.StateInput
}

func (s *stubService) Checklist(context.Context, domainidentity.Principal) (domain.Checklist, error) {
	return s.checklist, s.err
}

func (s *stubService) UpdateState(_ context.Context, _ domainidentity.Principal, input domain.StateInput) (domain.Checklist, error) {
	s.updates = append(s.updates, input)
	return s.checklist, s.err
}

func TestGetPortalOnboardingReturnsChecklistEnvelope(t *testing.T) {
	completedAt := time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC)
	service := &stubService{checklist: domain.Checklist{
		Dismissed:      false,
		CompletedCount: 1,
		TotalCount:     5,
		AllCompleted:   false,
		UpdatedAt:      completedAt,
		Steps: []domain.Step{{
			Key:                domain.StepDesktopClient,
			Title:              "安装并登录",
			Description:        "桌面端",
			Completed:          true,
			VerificationSource: domain.VerificationManual,
			ActionLabel:        "管理",
			ActionPath:         "/portal/profile?tab=devices",
			CompletedAt:        &completedAt,
		}},
	}}
	router := gin.New()
	handler := New(service)
	router.GET("/portal/onboarding", func(c *gin.Context) {
		c.Set("principal", domainidentity.Principal{UserID: "user-1"})
		handler.GetPortalOnboarding(c)
	})

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/portal/onboarding", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var body struct {
		Data struct {
			CompletedCount int `json:"completedCount"`
			Steps          []struct {
				Key                string `json:"key"`
				VerificationSource string `json:"verificationSource"`
			} `json:"steps"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Data.CompletedCount != 1 || len(body.Data.Steps) != 1 {
		t.Fatalf("unexpected response: %s", response.Body.String())
	}
	if body.Data.Steps[0].Key != "desktop_client" || body.Data.Steps[0].VerificationSource != "manual" {
		t.Fatalf("unexpected step: %#v", body.Data.Steps[0])
	}
}

func TestUpdatePortalOnboardingStateMapsInputAndValidationError(t *testing.T) {
	service := &stubService{}
	router := gin.New()
	handler := New(service)
	router.PUT("/portal/onboarding/state", func(c *gin.Context) {
		c.Set("principal", domainidentity.Principal{UserID: "user-1"})
		handler.UpdatePortalOnboardingState(c)
	})

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPut, "/portal/onboarding/state", strings.NewReader(`{"dismissed":true,"markStepCompleted":"desktop_client"}`)))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	if len(service.updates) != 1 || !service.updates[0].Dismissed || service.updates[0].MarkStepCompleted != domain.StepDesktopClient {
		t.Fatalf("unexpected update input: %#v", service.updates)
	}

	service.err = fmt.Errorf("%w: account_mfa must be verified by the identity system", apperrors.ErrInvalidArgument)
	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPut, "/portal/onboarding/state", strings.NewReader(`{"markStepCompleted":"account_mfa"}`)))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body = %s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), "invalid_argument") {
		t.Fatalf("body = %s, want invalid_argument", response.Body.String())
	}
}

func TestHandlerMapsMalformedAndForbiddenRequests(t *testing.T) {
	router := gin.New()
	handler := New(&stubService{})
	router.PUT("/portal/onboarding/state", func(c *gin.Context) {
		c.Set("principal", domainidentity.Principal{UserID: "user-1"})
		handler.UpdatePortalOnboardingState(c)
	})

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPut, "/portal/onboarding/state", strings.NewReader(`{`)))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("malformed status = %d, want 400", response.Code)
	}

	service := &stubService{err: fmt.Errorf("%w: no portal access", apperrors.ErrAccessDenied)}
	router = gin.New()
	handler = New(service)
	router.GET("/portal/onboarding", func(c *gin.Context) {
		c.Set("principal", domainidentity.Principal{UserID: "user-1"})
		handler.GetPortalOnboarding(c)
	})
	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/portal/onboarding", nil))
	if response.Code != http.StatusForbidden {
		t.Fatalf("forbidden status = %d, want 403; body = %s", response.Code, response.Body.String())
	}
}

func TestHandlerReportsUnconfiguredService(t *testing.T) {
	router := gin.New()
	handler := New(nil)
	router.GET("/portal/onboarding", handler.GetPortalOnboarding)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/portal/onboarding", nil))
	if response.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501", response.Code)
	}
}
