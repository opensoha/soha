package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	domain "github.com/opensoha/soha/internal/domain/deliverytrigger"
)

type triggerHandlerStub struct {
	DeliveryTriggerService
	body  string
	calls int
}

func (s *triggerHandlerStub) ReceiveWebhook(_ context.Context, id, eventID, timestamp, signature string, body []byte) (domain.Event, error) {
	s.body, s.calls = string(body), s.calls+1
	return domain.Event{ID: id, EventID: eventID}, nil
}

func TestDeliveryWebhookPreservesSignedBytesAndRejectsAmbiguousHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name, body         string
		duplicate, missing bool
		status             int
	}{
		{name: "raw bytes", body: "{ \"project\": {\"id\": 42} }\n", status: 202},
		{name: "duplicate credential", body: "{}", duplicate: true, status: 401},
		{name: "missing signature", body: "{}", missing: true, status: 401},
		{name: "body limit", body: strings.Repeat("x", (1<<20)+1), status: 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &triggerHandlerStub{}
			router := gin.New()
			router.POST("/triggers/:triggerID/webhook", NewDeliveryTriggerHandler(service).Webhook)
			request := httptest.NewRequest(http.MethodPost, "/triggers/trigger/webhook", strings.NewReader(tc.body))
			for key, value := range map[string]string{"webhook-id": "event", "webhook-timestamp": "123", "webhook-signature": "v1,signed"} {
				request.Header.Set(key, value)
			}
			if tc.duplicate {
				request.Header.Add("webhook-id", "other")
			}
			if tc.missing {
				request.Header.Del("webhook-signature")
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != tc.status {
				t.Fatalf("status %d, want %d", response.Code, tc.status)
			}
			if tc.status == 202 {
				if service.calls != 1 || service.body != tc.body {
					t.Fatal("signed bytes changed")
				}
			} else if service.calls != 0 {
				t.Fatal("invalid request reached application")
			}
		})
	}
}

func TestDeliveryTriggerRejectsExecutionInjection(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, body := range []string{`{"executionTokenId":"other"}`, `{"serviceAccountId":"admin"}`, `{"revision":10}`, `{"schedule":{"timeZone":"UTC","executeAs":"admin"}}`, `{} {}`, `{"name":"` + strings.Repeat("x", 64<<10) + `"}`} {
		router := gin.New()
		router.POST("/triggers", NewDeliveryTriggerHandler(&triggerHandlerStub{}).Save)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/triggers", strings.NewReader(body)))
		if response.Code != 400 {
			t.Fatalf("unexpected status %d", response.Code)
		}
	}
}

type providerTriggerHandlerStub struct {
	DeliveryTriggerService
	headers domain.WebhookHeaders
	body    string
	calls   int
}

func (s *providerTriggerHandlerStub) ReceiveProviderWebhook(_ context.Context, id string, headers domain.WebhookHeaders, body []byte) (domain.Event, error) {
	s.headers, s.body, s.calls = headers, string(body), s.calls+1
	return domain.Event{ID: id, EventID: headers.GitHubDelivery + headers.GiteaDelivery + headers.WebhookID}, nil
}

func TestDeliveryProviderWebhookDispatchesAndRejectsMixedHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	service := &providerTriggerHandlerStub{}
	router := gin.New()
	router.POST("/triggers/:triggerID/webhooks/:provider", NewDeliveryTriggerHandler(service).ProviderWebhook)

	// Valid GitHub headers
	req := httptest.NewRequest(http.MethodPost, "/triggers/t1/webhooks/github", strings.NewReader(`{"ref":"refs/heads/main"}`))
	req.Header.Set("X-Hub-Signature-256", "sha256="+strings.Repeat("a", 64))
	req.Header.Set("X-GitHub-Event", "push")
	req.Header.Set("X-GitHub-Delivery", "d1")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted || service.calls != 1 || service.headers.Provider != "github" {
		t.Fatalf("github dispatch failed: code=%d calls=%d headers=%+v", rec.Code, service.calls, service.headers)
	}

	// Mixed header families rejected
	mixed := httptest.NewRequest(http.MethodPost, "/triggers/t1/webhooks/github", strings.NewReader(`{}`))
	mixed.Header.Set("X-Hub-Signature-256", "sha256="+strings.Repeat("a", 64))
	mixed.Header.Set("X-GitHub-Event", "push")
	mixed.Header.Set("X-GitHub-Delivery", "d2")
	mixed.Header.Set("X-Gitea-Signature", strings.Repeat("b", 64))
	mixedRec := httptest.NewRecorder()
	router.ServeHTTP(mixedRec, mixed)
	if mixedRec.Code != http.StatusUnauthorized || service.calls != 1 {
		t.Fatalf("expected 401 for mixed headers, got %d", mixedRec.Code)
	}

	// Route provider mismatch rejected
	mismatch := httptest.NewRequest(http.MethodPost, "/triggers/t1/webhooks/gitea", strings.NewReader(`{}`))
	mismatch.Header.Set("X-Hub-Signature-256", "sha256="+strings.Repeat("a", 64))
	mismatch.Header.Set("X-GitHub-Event", "push")
	mismatch.Header.Set("X-GitHub-Delivery", "d3")
	mismatchRec := httptest.NewRecorder()
	router.ServeHTTP(mismatchRec, mismatch)
	if mismatchRec.Code != http.StatusUnauthorized || service.calls != 1 {
		t.Fatalf("expected 401 for provider mismatch, got %d", mismatchRec.Code)
	}

	// Gitea legitimately includes X-Hub-Signature-256 alongside X-Gitea-* headers.
	gitea := httptest.NewRequest(http.MethodPost, "/triggers/t1/webhooks/gitea", strings.NewReader(`{"ref":"refs/heads/main"}`))
	gitea.Header.Set("X-Gitea-Signature", strings.Repeat("b", 64))
	gitea.Header.Set("X-Gitea-Event", "push")
	gitea.Header.Set("X-Gitea-Delivery", "gd-1")
	gitea.Header.Set("X-Hub-Signature-256", "sha256="+strings.Repeat("b", 64))
	giteaRec := httptest.NewRecorder()
	router.ServeHTTP(giteaRec, gitea)
	if giteaRec.Code != http.StatusAccepted || service.calls != 2 || service.headers.Provider != "gitea" || service.headers.GiteaDelivery != "gd-1" {
		t.Fatalf("expected Gitea webhook with X-Hub-Signature-256 to succeed, got code=%d calls=%d headers=%+v", giteaRec.Code, service.calls, service.headers)
	}
}
