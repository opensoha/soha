package spacemap

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appspacemap "github.com/opensoha/soha/internal/application/spacemap"
	domainmesh "github.com/opensoha/soha/internal/domain/assistantmesh"
	"github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type assistantVisitHandlerFunc func(appspacemap.AssistantVisitRequest) (appspacemap.AssistantVisitPage, error)

func (f assistantVisitHandlerFunc) ListAssistantVisits(_ context.Context, _ identity.Principal, _ identity.AccessContext, request appspacemap.AssistantVisitRequest) (appspacemap.AssistantVisitPage, error) {
	return f(request)
}

func TestAssistantVisitHTTPProjectionAndNoStore(t *testing.T) {
	actor := uuid.New()
	visited := time.Date(2026, 12, 1, 1, 25, 34, 123456000, time.UTC)
	var calls int
	h := New(nil, assistantVisitHandlerFunc(func(input appspacemap.AssistantVisitRequest) (appspacemap.AssistantVisitPage, error) {
		calls++
		if input.Scope == "organization" {
			return appspacemap.AssistantVisitPage{}, apperrors.ErrAccessDenied
		}
		if input.VisitorUserID != actor.String() || input.Limit != "1" {
			t.Fatalf("query = %+v", input)
		}
		return appspacemap.AssistantVisitPage{
			ViewerUserID: actor, Scope: "self", From: visited.Add(-time.Hour), Until: visited.Add(time.Hour),
			VisitProjection: domainmesh.VisitProjection{Records: []domainmesh.VisitRecord{{
				VisitPosition: domainmesh.VisitPosition{VisitedAt: visited, Kind: domainmesh.VisitInquiry, ID: uuid.New()},
				VisitorID:     actor, RecipientID: uuid.New(),
			}}},
		}, nil
	}))
	router := gin.New()
	const path = "/space-map/assistant-visits"
	router.GET(path, h.ListAssistantVisits)
	for _, tt := range []struct {
		query    string
		wantCode int
	}{
		{"visitorUserId=" + actor.String() + "&limit=1", http.StatusOK},
		{"scope=organization", http.StatusForbidden},
		{"scope=self&scope=organization", http.StatusBadRequest},
	} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path+"?"+tt.query, nil))
		if w.Code != tt.wantCode || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("query %s: code=%d cache=%s body=%s", tt.query, w.Code, w.Header().Get("Cache-Control"), w.Body)
		}
		if tt.wantCode == http.StatusOK {
			var envelope sohaapi.SpaceMapAssistantVisitEnvelope
			if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil || envelope.Data.ViewerUserID != actor || len(envelope.Data.Records) != 1 ||
				!envelope.Data.Records[0].VisitedAt.Equal(visited) || envelope.Data.People == nil || envelope.Data.Directions == nil {
				t.Fatalf("response=%s, err=%v", w.Body, err)
			}
		}
	}
	if calls != 2 {
		t.Fatalf("service received %d calls", calls)
	}
}
