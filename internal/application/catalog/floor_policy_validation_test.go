package catalog

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type floorPolicyRepo struct {
	stubCatalogRepository
	writes          int
	expectedVersion time.Time
}

func (r *floorPolicyRepo) CreateEnvironment(_ context.Context, env domaincatalog.Environment) (domaincatalog.Environment, error) {
	r.writes++
	return env, nil
}

func (r *floorPolicyRepo) UpdateEnvironment(_ context.Context, _ string, env domaincatalog.Environment, expected time.Time) (domaincatalog.Environment, error) {
	r.writes++
	r.expectedVersion = expected
	return env, nil
}

func TestPlatformFloorPolicyWrites(t *testing.T) {
	for _, tc := range []struct {
		name            string
		current, next   *sohaapi.DeliveryFloorPolicy
		update, invalid bool
	}{
		{name: "create keys", next: &sohaapi.DeliveryFloorPolicy{RequiredTestPlanKeys: []string{" Smoke ", "smoke", "E2E"}}},
		{name: "create IDs rejected", next: &sohaapi.DeliveryFloorPolicy{RequiredTestPlanIDs: []string{"legacy"}}, invalid: true},
		{name: "create requires signature", next: &sohaapi.DeliveryFloorPolicy{RequireSignedBundle: true}},
		{name: "update preserves subset of legacy IDs and signature", update: true,
			current: &sohaapi.DeliveryFloorPolicy{RequiredTestPlanIDs: []string{"legacy", "removed"}, RequireSignedBundle: true},
			next:    &sohaapi.DeliveryFloorPolicy{RequiredTestPlanIDs: []string{"legacy"}, RequireSignedBundle: true, RequiredTestPlanKeys: []string{"E2E", "smoke", "SMOKE"}}},
		{name: "update clears legacy IDs and signature", update: true, current: &sohaapi.DeliveryFloorPolicy{RequiredTestPlanIDs: []string{"legacy"}, RequireSignedBundle: true}},
		{name: "update rejects a new ID", update: true, current: &sohaapi.DeliveryFloorPolicy{RequiredTestPlanIDs: []string{"legacy"}},
			next: &sohaapi.DeliveryFloorPolicy{RequiredTestPlanIDs: []string{"legacy", "new"}}, invalid: true},
		{name: "update enables signature", update: true, next: &sohaapi.DeliveryFloorPolicy{RequireSignedBundle: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			version := time.Unix(200, 0)
			repo := &floorPolicyRepo{stubCatalogRepository: stubCatalogRepository{environments: []domaincatalog.Environment{{ID: "env", FloorPolicy: tc.current, UpdatedAt: version}}}}
			service := New(repo, nil, nil, catalogPermissions(
				appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, "create"),
				appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, "update"),
			), nil, nil)
			input := domaincatalog.Environment{ID: "env", FloorPolicy: tc.next}
			actor := domainidentity.Principal{Roles: []string{"admin"}}
			var got domaincatalog.Environment
			var err error
			if tc.update {
				got, err = service.UpdateEnvironment(t.Context(), actor, "env", input)
			} else {
				got, err = service.CreateEnvironment(t.Context(), actor, input)
			}
			if tc.invalid {
				if !errors.Is(err, apperrors.ErrInvalidArgument) || repo.writes != 0 {
					t.Fatalf("invalid policy err = %v, writes = %d", err, repo.writes)
				}
				return
			}
			if err != nil || repo.writes != 1 || (tc.update && !repo.expectedVersion.Equal(version)) {
				t.Fatalf("policy write err = %v, writes = %d, version = %v", err, repo.writes, repo.expectedVersion)
			}
			if tc.next != nil && got.FloorPolicy.RequireSignedBundle != tc.next.RequireSignedBundle {
				t.Fatalf("written signature requirement = %v", got.FloorPolicy.RequireSignedBundle)
			}
			if tc.next != nil && len(tc.next.RequiredTestPlanKeys) > 0 && !slices.Equal(got.FloorPolicy.RequiredTestPlanKeys, []string{"e2e", "smoke"}) {
				t.Fatalf("written test keys = %v", got.FloorPolicy.RequiredTestPlanKeys)
			}
		})
	}
}

func TestApplicationEnvironmentSignedBundleTransitions(t *testing.T) {
	principal := domainidentity.Principal{Roles: []string{"admin"}}
	repo := &stubCatalogRepository{applicationEnvironments: map[string]domaincatalog.ApplicationEnvironment{
		"binding": {ID: "binding", ApplicationID: "app", EnvironmentID: "env"},
	}}
	service := New(repo, nil, nil, catalogPermissions(
		appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, "create"),
		appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, "update"),
	), nil, nil)
	floor := &sohaapi.DeliveryFloorPolicy{RequireSignedBundle: true, RequiredTestPlanIDs: []string{"app-plan"}}
	input := domaincatalog.ApplicationEnvironmentInput{ApplicationID: "app", EnvironmentID: "env", ReleasePolicy: domaincatalog.ReleasePolicy{FloorPolicy: floor}}
	if _, err := service.CreateApplicationEnvironment(t.Context(), principal, input); err != nil {
		t.Fatalf("signed create = %v", err)
	}
	if _, err := service.UpdateApplicationEnvironment(t.Context(), principal, "binding", input); err != nil {
		t.Fatalf("new signature on update = %v", err)
	}
	binding := repo.applicationEnvironments["binding"]
	binding.ReleasePolicy.FloorPolicy = floor
	repo.applicationEnvironments["binding"] = binding
	if _, err := service.UpdateApplicationEnvironment(t.Context(), principal, "binding", input); err != nil {
		t.Fatalf("preserve legacy signature = %v", err)
	}
	input.ReleasePolicy.FloorPolicy = &sohaapi.DeliveryFloorPolicy{RequiredTestPlanIDs: []string{"app-plan"}}
	if _, err := service.UpdateApplicationEnvironment(t.Context(), principal, "binding", input); err != nil {
		t.Fatalf("remove legacy signature = %v", err)
	}
}
