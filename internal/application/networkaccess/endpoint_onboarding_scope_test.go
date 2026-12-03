package networkaccess

import (
	"context"
	"testing"
	"time"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaccess "github.com/opensoha/soha/internal/domain/access"
	identity "github.com/opensoha/soha/internal/domain/identity"
	domain "github.com/opensoha/soha/internal/domain/networkaccess"
)

type onboardingListStore struct {
	EndpointOnboardingStore
	requests []domain.EndpointOnboardingRequest
	offsets  []int
}

func (s *onboardingListStore) ListEndpointOnboardingRequests(_ context.Context, _ string, limit, offset int, _ time.Time) ([]domain.EndpointOnboardingRequest, error) {
	s.offsets = append(s.offsets, offset)
	return s.requests[offset:min(offset+limit, len(s.requests))], nil
}

func TestEndpointOnboardingAdminListAppliesScopeBeforeLimit(t *testing.T) {
	requests := make([]domain.EndpointOnboardingRequest, 200)
	for i := range requests {
		requests[i] = domain.EndpointOnboardingRequest{ID: "hidden", UserID: "other-owner"}
	}
	requests = append(requests, domain.EndpointOnboardingRequest{ID: "visible", UserID: "visible-owner"})
	store := &onboardingListStore{requests: requests}
	base := &Service{
		permissions: appaccess.NewPermissionResolver(enrollmentRoleReader{"operator": {appaccess.PermNetworkAccessEnrollmentsView}}),
		scope: scopeAuthorizerFunc(func(_ context.Context, request domainaccess.Request) (domainaccess.Decision, error) {
			return domainaccess.Decision{Allowed: request.Resource.Labels["network.ownerUserId"] == "visible-owner"}, nil
		}),
	}
	service, err := NewEndpointOnboardingService(base, store)
	if err != nil {
		t.Fatal(err)
	}
	principal := identity.Principal{UserID: "operator-1", Roles: []string{"operator"}}
	items, err := service.AdminRequests(context.Background(), principal, 1)
	if err != nil || len(items) != 1 || items[0].ID != "visible" {
		t.Fatalf("admin list = %#v, error = %v", items, err)
	}
	if len(store.offsets) != 2 || store.offsets[0] != 0 || store.offsets[1] != 200 {
		t.Fatalf("list offsets = %v, want [0 200]", store.offsets)
	}
}
