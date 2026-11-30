package app

import (
	"context"
	"fmt"
	"slices"
	"testing"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainapp "github.com/opensoha/soha/internal/domain/application"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
)

type countingServicePermissionReader struct {
	calls int
}

func (r *countingServicePermissionReader) ListRolePermissions(context.Context) (map[string][]string, error) {
	r.calls++
	return map[string][]string{
		"app-reader":     {appaccess.PermDeliveryApplicationsView},
		"service-reader": {appaccess.PermDeliveryApplicationsView, appaccess.PermDeliveryApplicationServicesView},
	}, nil
}

func TestListApplicationServiceSummariesUsesSingleBatchLookup(t *testing.T) {
	items := make(map[string]domainapp.App, 100)
	for index := range 100 {
		id := fmt.Sprintf("app-%03d", index)
		items[id] = domainapp.App{ID: id, Name: id, Key: id}
	}
	repo := &captureAppRepository{
		items: items,
		serviceSummaries: map[string]domainapp.ServiceSummary{
			"app-000": {Count: 3, Kinds: []string{"helm_release", "kubernetes_workload"}},
			"app-005": {Count: 0, Kinds: []string{}},
		},
	}
	roles := &countingServicePermissionReader{}
	service := New(repo, nil, &captureAppAuthorizer{allowed: true}, nil, nil)
	service.SetPermissionResolver(appaccess.NewPermissionResolver(roles))

	got, err := service.List(t.Context(), domainidentity.Principal{UserID: "reader", Roles: []string{"service-reader"}}, domainapp.Filter{Limit: 100})
	if err != nil || len(got) != 100 {
		t.Fatalf("List = %d applications, %v", len(got), err)
	}
	if repo.summaryCalls != 1 || len(repo.summaryApplicationIDs) != 100 || roles.calls != 1 {
		t.Fatalf("summary lookups = %d, ids = %d, permission checks = %d", repo.summaryCalls, len(repo.summaryApplicationIDs), roles.calls)
	}
	first := applicationByID(t, got, "app-000")
	if first.ServiceCount == nil || *first.ServiceCount != 3 || !slices.Equal(first.ServiceKinds, []string{"helm_release", "kubernetes_workload"}) {
		t.Fatalf("application service summary = %#v", first)
	}
	empty := applicationByID(t, got, "app-005")
	if empty.ServiceCount == nil || *empty.ServiceCount != 0 || empty.ServiceKinds == nil || len(empty.ServiceKinds) != 0 {
		t.Fatalf("empty application service summary = %#v", empty)
	}
	missing := applicationByID(t, got, "app-099")
	if missing.ServiceCount == nil || *missing.ServiceCount != 0 || missing.ServiceKinds == nil || len(missing.ServiceKinds) != 0 {
		t.Fatalf("default application service summary = %#v", missing)
	}
}

func TestGetApplicationServiceSummaryIncludesZeroServices(t *testing.T) {
	repo := &captureAppRepository{items: map[string]domainapp.App{
		"app-1": {ID: "app-1", Name: "Example", Key: "example"},
	}}
	service := New(repo, nil, &captureAppAuthorizer{allowed: true}, nil, nil)
	service.SetPermissionResolver(appaccess.NewPermissionResolver(serviceListPermissionReader{}))

	item, err := service.Get(t.Context(), domainidentity.Principal{UserID: "reader", Roles: []string{"service-reader"}}, "app-1")
	if err != nil {
		t.Fatal(err)
	}
	if repo.summaryCalls != 1 || item.ServiceCount == nil || *item.ServiceCount != 0 || item.ServiceKinds == nil || len(item.ServiceKinds) != 0 {
		t.Fatalf("Get summary = %#v, lookups = %d", item, repo.summaryCalls)
	}
}

func TestListAndGetApplicationsOmitServiceSummariesWithoutPermission(t *testing.T) {
	repo := &captureAppRepository{
		items: map[string]domainapp.App{
			"app-1": {ID: "app-1", Name: "Example", Key: "example"},
		},
		serviceSummaries: map[string]domainapp.ServiceSummary{
			"app-1": {Count: 2, Kinds: []string{"helm_release"}},
		},
	}
	roles := &countingServicePermissionReader{}
	service := New(repo, nil, &captureAppAuthorizer{allowed: true}, nil, nil)
	service.SetPermissionResolver(appaccess.NewPermissionResolver(roles))
	principal := domainidentity.Principal{UserID: "reader", Roles: []string{"app-reader"}}

	items, err := service.List(t.Context(), principal, domainapp.Filter{Limit: 100})
	if err != nil || len(items) != 1 || items[0].ServiceCount != nil || items[0].ServiceKinds != nil {
		t.Fatalf("List without service permission = %#v, %v", items, err)
	}
	item, err := service.Get(t.Context(), principal, "app-1")
	if err != nil || item.ServiceCount != nil || item.ServiceKinds != nil {
		t.Fatalf("Get without service permission = %#v, %v", item, err)
	}
	if repo.summaryCalls != 0 || roles.calls != 2 {
		t.Fatalf("summary lookups = %d, permission checks = %d", repo.summaryCalls, roles.calls)
	}
}

func TestListApplicationServiceSummariesWithoutResolverUsesBatch(t *testing.T) {
	repo := &captureAppRepository{
		items:            map[string]domainapp.App{"app-1": {ID: "app-1", Name: "Example"}},
		serviceSummaries: map[string]domainapp.ServiceSummary{"app-1": {Count: 1, Kinds: []string{"job"}}},
	}
	service := New(repo, nil, &captureAppAuthorizer{allowed: true}, nil, nil)
	items, err := service.List(t.Context(), domainidentity.Principal{}, domainapp.Filter{Limit: 100})
	if err != nil || len(items) != 1 || repo.summaryCalls != 1 || items[0].ServiceCount == nil || *items[0].ServiceCount != 1 {
		t.Fatalf("List without resolver = %#v, %v, lookups = %d", items, err, repo.summaryCalls)
	}
}

func applicationByID(t *testing.T, items []domainapp.App, id string) domainapp.App {
	t.Helper()
	for _, item := range items {
		if item.ID == id {
			return item
		}
	}
	t.Fatalf("application %s not found", id)
	return domainapp.App{}
}
