package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/gin-gonic/gin"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainmanifest "github.com/opensoha/soha/internal/domain/manifest"
)

type manifestListRecorder struct {
	ManifestService
	filter domainmanifest.Filter
	calls  int
}

func (r *manifestListRecorder) List(_ context.Context, _ domainidentity.Principal, filter domainmanifest.Filter) (domainmanifest.Page, error) {
	r.calls++
	r.filter = filter
	return domainmanifest.Page{}, nil
}

func TestManifestListNamespaceParameter(t *testing.T) {
	tests := []struct {
		name       string
		query      string
		namespaces []string
		status     int
	}{
		{name: "all namespaces", status: http.StatusOK},
		{name: "one namespace", query: "?namespaces=team-a", namespaces: []string{"team-a"}, status: http.StatusOK},
		{name: "multiple namespaces", query: "?namespaces=team-a,team-b,team-a", namespaces: []string{"team-a", "team-b"}, status: http.StatusOK},
		{name: "legacy namespace", query: "?namespace=team-a,team-b", status: http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := &manifestListRecorder{}
			response := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(response)
			ctx.Request = httptest.NewRequest(http.MethodGet, "/delivery/manifest-packages"+tt.query, nil)
			NewManifestHandler(service).List(ctx)

			if response.Code != tt.status {
				t.Fatalf("status = %d, want %d: %s", response.Code, tt.status, response.Body)
			}
			if tt.status != http.StatusOK {
				if service.calls != 0 {
					t.Fatalf("invalid filter reached manifest service: %+v", service.filter)
				}
				return
			}
			if service.calls != 1 || !slices.Equal(service.filter.Namespaces, tt.namespaces) {
				t.Fatalf("calls = %d, namespaces = %v, want %v", service.calls, service.filter.Namespaces, tt.namespaces)
			}
		})
	}
}
