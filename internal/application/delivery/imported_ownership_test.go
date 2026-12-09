package delivery

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	"github.com/opensoha/soha/internal/api/handlers"
	appaccess "github.com/opensoha/soha/internal/application/access"
	appcatalog "github.com/opensoha/soha/internal/application/catalog"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/keyring"
)

type ownershipCatalogRepo struct {
	domaincatalog.Repository
	binding  domaincatalog.ApplicationEnvironment
	input    domaincatalog.ApplicationEnvironmentInput
	writeErr error
	writes   int
}

func (r *ownershipCatalogRepo) GetApplicationEnvironment(_ context.Context, id string) (domaincatalog.ApplicationEnvironment, error) {
	if r.binding.ID != id {
		return domaincatalog.ApplicationEnvironment{}, apperrors.ErrNotFound
	}
	return r.binding, nil
}

func (r *ownershipCatalogRepo) UpdateApplicationEnvironment(ctx context.Context, id string, input domaincatalog.ApplicationEnvironmentInput) (domaincatalog.ApplicationEnvironment, error) {
	r.writes++
	r.input = input
	if input.ExpectedUpdatedAt == nil || !input.ExpectedUpdatedAt.Equal(r.binding.UpdatedAt) {
		return domaincatalog.ApplicationEnvironment{}, apperrors.ErrConflict
	}
	if r.writeErr != nil {
		return domaincatalog.ApplicationEnvironment{}, r.writeErr
	}
	for i, next := range input.Targets {
		target := &r.binding.Targets[i]
		target.ExecutorKind, target.ConfigRef, target.Metadata, target.Enabled = next.ExecutorKind, next.ConfigRef, next.Metadata, next.Enabled
	}
	r.binding.UpdatedAt = r.binding.UpdatedAt.Add(time.Second)
	return r.GetApplicationEnvironment(ctx, id)
}

type ownershipSources struct {
	stubTargetReader
	live             domainresource.ResourceSourceSnapshot
	readCoordinates  []string
	writeCoordinates []string
	writeErr         error
}

func (r *ownershipSources) GetImportSource(_ context.Context, _ domainidentity.Principal, cluster, namespace, kind, name, crd string) (domainresource.ResourceSourceSnapshot, error) {
	r.readCoordinates = []string{cluster, namespace, kind, name, crd}
	return r.live, nil
}

func (r *ownershipSources) AuthorizeImportManagement(_ context.Context, _ domainidentity.Principal, cluster, namespace, kind, name string) error {
	r.writeCoordinates = []string{cluster, namespace, kind, name}
	return r.writeErr
}

func (r *ownershipSources) AuthorizeRootCRUpdate(_ context.Context, _ domainidentity.Principal, source domainresource.ResourceSourceSnapshot) error {
	ref := source.Resource
	r.writeCoordinates = []string{ref.ClusterID, ref.Namespace, ref.Kind, ref.Name, source.CRDName}
	return r.writeErr
}

func ownershipRouter(service *Service) *gin.Engine {
	handler := handlers.NewDeliveryHandlerWithServices(handlers.DeliveryServices{Imports: service}, keyring.Ring{})
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("principal", deliveryActionPrincipal())
	})
	router.PUT("/application-environments/:applicationEnvironmentID/targets/:targetID/ownership", handler.UpdateApplicationEnvironmentTargetOwnership)
	return router
}

const ownershipTestPath = "/application-environments/environment/targets/target/ownership"

func ownershipRequest(t *testing.T, router http.Handler, req sohaapi.ApplicationEnvironmentTargetOwnershipRequest) *httptest.ResponseRecorder {
	t.Helper()
	payload, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPut, ownershipTestPath, strings.NewReader(string(payload))))
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q", response.Header().Get("Cache-Control"))
	}
	return response
}

func ownershipFixture(t *testing.T, stored domainresource.ResourceSourceSnapshot, root, canUpdate bool) (*ownershipCatalogRepo, *ownershipSources, *gin.Engine) {
	t.Helper()
	target := handoffTarget(t, stored, observeOnlyOwnershipMode)
	target.ExecutorKind, target.Enabled = "observe_only", false
	if root {
		target.WorkloadKind = "CustomResource"
	}
	other := domaincatalog.ReleaseTarget{ID: "other", ClusterID: "cluster", Namespace: "team", WorkloadKind: "Job", WorkloadName: "other", Enabled: true}
	repo := &ownershipCatalogRepo{binding: domaincatalog.ApplicationEnvironment{
		ID: "environment", ApplicationID: "app", EnvironmentID: "stage", Alias: "staging",
		UpdatedAt: time.Unix(42, 0).UTC(), Targets: []domaincatalog.ReleaseTarget{other, target},
	}}
	keys := []string{appaccess.PermDeliveryApplicationEnvView}
	if canUpdate {
		keys = append(keys, appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, "update"))
	}
	permissions := deliveryActionPermissions(keys...)
	sources := &ownershipSources{live: stored}
	service := &Service{catalog: appcatalog.New(repo, nil, nil, permissions, nil, nil), targets: sources, permissions: permissions}
	return repo, sources, ownershipRouter(service)
}

func TestOwnershipRouteNativeHandoff(t *testing.T) {
	for _, tc := range []struct {
		name       string
		change     func(*ownershipSources, *sohaapi.ApplicationEnvironmentTargetOwnershipRequest)
		wantStatus int
	}{
		{name: "managed deployment", wantStatus: http.StatusOK},
		{name: "preview UID mismatch", change: func(_ *ownershipSources, req *sohaapi.ApplicationEnvironmentTargetOwnershipRequest) {
			req.ExpectedUID = "different"
		}, wantStatus: http.StatusConflict},
		{name: "live UID replacement", change: func(source *ownershipSources, _ *sohaapi.ApplicationEnvironmentTargetOwnershipRequest) {
			source.live.Resource.UID = "different"
		}, wantStatus: http.StatusConflict},
		{name: "spec digest mismatch", change: func(source *ownershipSources, _ *sohaapi.ApplicationEnvironmentTargetOwnershipRequest) {
			source.live.SpecDigest = "different"
		}, wantStatus: http.StatusConflict},
		{name: "preview digest missing", change: func(_ *ownershipSources, req *sohaapi.ApplicationEnvironmentTargetOwnershipRequest) {
			req.ExpectedSpecDigest = ""
		}, wantStatus: http.StatusBadRequest},
		{name: "external controller", change: func(source *ownershipSources, _ *sohaapi.ApplicationEnvironmentTargetOwnershipRequest) {
			source.live.ExternallyManaged = true
		}, wantStatus: http.StatusConflict},
		{name: "write denied", change: func(source *ownershipSources, _ *sohaapi.ApplicationEnvironmentTargetOwnershipRequest) {
			source.writeErr = apperrors.ErrAccessDenied
		}, wantStatus: http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stored := identityImportSource("Deployment")
			repo, sources, router := ownershipFixture(t, stored, false, true)
			other := repo.binding.Targets[0].Input()
			revision := repo.binding.UpdatedAt
			req := sohaapi.ApplicationEnvironmentTargetOwnershipRequest{OwnershipMode: managedOwnershipMode, ExpectedUID: stored.Resource.UID, ExpectedSpecDigest: stored.SpecDigest, ExpectedUpdatedAt: &revision}
			if tc.change != nil {
				tc.change(sources, &req)
			}
			response := ownershipRequest(t, router, req)
			if response.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d: %s", response.Code, tc.wantStatus, response.Body)
			}
			if tc.wantStatus != http.StatusOK {
				if repo.writes != 0 {
					t.Fatalf("rejected handoff made %d writes", repo.writes)
				}
				return
			}
			if next := repo.binding.Targets[1]; !next.Enabled || next.ExecutorKind != "k8s_job_runner" || next.Metadata["ownershipMode"] != "managed" {
				t.Fatalf("saved target = %+v", next)
			}
			if !reflect.DeepEqual(repo.input.Targets[0], other) || repo.input.Alias != "staging" || !repo.input.ExpectedUpdatedAt.Equal(revision) {
				t.Fatalf("binding CAS or unrelated target changed: %+v", repo.input)
			}
			if !reflect.DeepEqual(sources.writeCoordinates, []string{"cluster", "team", "Deployment", "api"}) {
				t.Fatalf("write authorization = %v", sources.writeCoordinates)
			}
		})
	}
}

func TestOwnershipRouteRootCR(t *testing.T) {
	stored := identityImportSource("Widget")
	stored.CRDName, stored.Resource.APIVersion, stored.Generation = "widgets.example.com", "example.com/v1", 3
	for _, tc := range []struct {
		name       string
		change     func(*ownershipSources, *sohaapi.ApplicationEnvironmentTargetOwnershipRequest)
		wantStatus int
	}{
		{name: "manage then observe", wantStatus: http.StatusOK},
		{name: "stored UID mismatch", change: func(_ *ownershipSources, req *sohaapi.ApplicationEnvironmentTargetOwnershipRequest) {
			req.ExpectedUID = "different"
		}, wantStatus: http.StatusConflict},
		{name: "live UID replacement", change: func(source *ownershipSources, _ *sohaapi.ApplicationEnvironmentTargetOwnershipRequest) {
			source.live.Resource.UID = "different"
		}, wantStatus: http.StatusConflict},
		{name: "missing configRef", change: func(_ *ownershipSources, req *sohaapi.ApplicationEnvironmentTargetOwnershipRequest) {
			req.ConfigRef = ""
		}, wantStatus: http.StatusBadRequest},
		{name: "live generation advanced", change: func(source *ownershipSources, _ *sohaapi.ApplicationEnvironmentTargetOwnershipRequest) {
			source.live.Generation++
		}, wantStatus: http.StatusConflict},
		{name: "owned resource", change: func(source *ownershipSources, _ *sohaapi.ApplicationEnvironmentTargetOwnershipRequest) {
			source.live.Owners = []domainresource.ResourceOwnerReference{{UID: "controller"}}
		}, wantStatus: http.StatusConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, sources, router := ownershipFixture(t, stored, true, true)
			req := sohaapi.ApplicationEnvironmentTargetOwnershipRequest{OwnershipMode: managedOwnershipMode, ConfigRef: "manifest-binding", ExpectedUID: stored.Resource.UID, RootCRGeneration: stored.Generation}
			if tc.change != nil {
				tc.change(sources, &req)
			}
			response := ownershipRequest(t, router, req)
			if response.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d: %s", response.Code, tc.wantStatus, response.Body)
			}
			if tc.wantStatus != http.StatusOK {
				if repo.writes != 0 {
					t.Fatalf("rejected handoff made %d writes", repo.writes)
				}
				return
			}
			if next := repo.binding.Targets[1]; !next.Enabled || next.ExecutorKind != "manifest_ssa" || next.ConfigRef != req.ConfigRef || next.Metadata["rootCRGeneration"] != stored.Generation || next.Metadata["ownershipMode"] != "managed" {
				t.Fatalf("saved managed target = %+v", next)
			}
			if !reflect.DeepEqual(sources.readCoordinates, []string{"cluster", "team", "CustomResource", "api", stored.CRDName}) ||
				!reflect.DeepEqual(sources.writeCoordinates, []string{"cluster", "team", "Widget", "api", stored.CRDName}) {
				t.Fatalf("live read = %v, write authorization = %v", sources.readCoordinates, sources.writeCoordinates)
			}
			response = ownershipRequest(t, router, sohaapi.ApplicationEnvironmentTargetOwnershipRequest{OwnershipMode: observeOnlyOwnershipMode})
			if response.Code != http.StatusOK {
				t.Fatalf("observe response = %d: %s", response.Code, response.Body)
			}
			if next := repo.binding.Targets[1]; next.Enabled || next.ExecutorKind != "observe_only" || next.ConfigRef != "" || next.Metadata["ownershipMode"] != "observe_only" {
				t.Fatalf("saved observe-only target = %+v", next)
			}
		})
	}
}

func TestOwnershipRouteCASAndPermission(t *testing.T) {
	for _, tc := range []struct {
		name       string
		canUpdate  bool
		stale      bool
		writeErr   error
		wantStatus int
		wantWrites int
	}{
		{name: "permission denied", wantStatus: http.StatusForbidden},
		{name: "stale request", canUpdate: true, stale: true, wantStatus: http.StatusConflict},
		{name: "concurrent binding write", canUpdate: true, writeErr: apperrors.ErrConflict, wantStatus: http.StatusConflict, wantWrites: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stored := identityImportSource("Deployment")
			repo, sources, router := ownershipFixture(t, stored, false, tc.canUpdate)
			repo.writeErr = tc.writeErr
			revision := repo.binding.UpdatedAt
			if tc.stale {
				revision = revision.Add(-time.Second)
			}
			response := ownershipRequest(t, router, sohaapi.ApplicationEnvironmentTargetOwnershipRequest{
				OwnershipMode: managedOwnershipMode, ExpectedUpdatedAt: &revision, ExpectedUID: stored.Resource.UID, ExpectedSpecDigest: stored.SpecDigest,
			})
			if response.Code != tc.wantStatus || repo.writes != tc.wantWrites {
				t.Fatalf("status = %d, writes = %d, want %d/%d: %s", response.Code, repo.writes, tc.wantStatus, tc.wantWrites, response.Body)
			}
			if tc.wantWrites == 0 && len(sources.readCoordinates) > 0 {
				t.Fatalf("unexpected live read: %v", sources.readCoordinates)
			}
		})
	}
}

func TestOwnershipRouteRejectsMalformedJSON(t *testing.T) {
	repo, _, router := ownershipFixture(t, identityImportSource("Deployment"), false, true)
	for _, payload := range []string{
		`{"ownershipMode":"unknown"}`, `{"ownershipMode":"managed","clusterId":"other"}`,
		`{"ownershipMode":"observe_only","ownershipMode":"managed"}`, `{"ownershipMode":"observe_only"}{}`,
		`{"ownershipMode":"observe_only","rootCRGeneration":0}`,
	} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodPut, ownershipTestPath, strings.NewReader(payload)))
		if response.Code != http.StatusBadRequest || repo.writes != 0 {
			t.Fatalf("payload %s returned %d with %d writes", payload, response.Code, repo.writes)
		}
	}
}
