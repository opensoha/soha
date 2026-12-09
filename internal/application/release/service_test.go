package release

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	"github.com/opensoha/soha/internal/application/execution"
	domainapp "github.com/opensoha/soha/internal/domain/application"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaincluster "github.com/opensoha/soha/internal/domain/cluster"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainrelease "github.com/opensoha/soha/internal/domain/release"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
	apprepo "github.com/opensoha/soha/internal/repository/application"
	clusterrepo "github.com/opensoha/soha/internal/repository/cluster"
)

type stubReleaseRepository struct {
	items       []domainrelease.Record
	deletedIDs  []string
	createCalls int
	created     domainrelease.Record
}

func (r *stubReleaseRepository) List(context.Context, domainrelease.Filter) ([]domainrelease.Record, error) {
	return append([]domainrelease.Record(nil), r.items...), nil
}

func (r *stubReleaseRepository) Get(_ context.Context, id string) (domainrelease.Record, error) {
	for _, item := range r.items {
		if item.ID == id {
			return item, nil
		}
	}
	return domainrelease.Record{}, apperrors.ErrNotFound
}

func (r *stubReleaseRepository) Create(_ context.Context, record domainrelease.Record) (domainrelease.Record, error) {
	r.createCalls++
	r.created = record
	return record, nil
}

type stubReleaseBindings struct {
	binding domaincatalog.ApplicationEnvironment
}

func (s stubReleaseBindings) GetApplicationEnvironment(context.Context, string) (domaincatalog.ApplicationEnvironment, error) {
	return s.binding, nil
}

type stubHelmReleaseRuntime struct {
	content string
	calls   int
}

func (s *stubHelmReleaseRuntime) UpdateHelmReleaseValues(_ context.Context, _ domainidentity.Principal, _, namespace, name, content string) (domainresource.HelmValuesView, error) {
	s.calls++
	s.content = content
	return domainresource.HelmValuesView{Name: name, Namespace: namespace, Revision: "8"}, nil
}

func (r *stubReleaseRepository) DeleteByIDs(_ context.Context, ids []string) error {
	r.deletedIDs = append(r.deletedIDs, ids...)
	return nil
}

type stubReleaseApps struct {
	missing map[string]bool
}

func (a *stubReleaseApps) Get(_ context.Context, applicationID string) (domainapp.App, error) {
	if a.missing[applicationID] {
		return domainapp.App{}, apprepo.ErrNotFound
	}
	return domainapp.App{ID: applicationID, Name: "ok"}, nil
}

type stubReleaseResolver struct {
	missing map[string]bool
}

type stubReleaseRolePermissionReader struct {
	matrix map[string][]string
}

func (s stubReleaseRolePermissionReader) ListRolePermissions(context.Context) (map[string][]string, error) {
	return s.matrix, nil
}

func releasePermissions(role string, keys ...string) *appaccess.PermissionResolver {
	return appaccess.NewPermissionResolver(stubReleaseRolePermissionReader{
		matrix: map[string][]string{
			role: keys,
		},
	})
}

func (r *stubReleaseResolver) GetConnection(_ context.Context, clusterID string) (domaincluster.Connection, error) {
	if r.missing[clusterID] {
		return domaincluster.Connection{}, clusterrepo.ErrNotFound
	}
	return domaincluster.Connection{
		Summary: domaincluster.Summary{
			ID:             clusterID,
			Name:           clusterID,
			ConnectionMode: domaincluster.ConnectionModeDirectKubeconfig,
			Health:         domaincluster.Health{Status: "healthy", LastChecked: time.Now().UTC()},
		},
	}, nil
}

func TestListPrunesStaleDependencies(t *testing.T) {
	repo := &stubReleaseRepository{
		items: []domainrelease.Record{
			{ID: "keep", ApplicationID: "app-ok", ClusterID: "cluster-ok", Namespace: "default", DeploymentName: "dep"},
			{ID: "stale-app", ApplicationID: "app-missing", ClusterID: "cluster-ok", Namespace: "default", DeploymentName: "dep"},
			{ID: "stale-cluster", ApplicationID: "app-ok", ClusterID: "cluster-missing", Namespace: "default", DeploymentName: "dep"},
			{ID: "stale-empty-cluster", ApplicationID: "app-ok", ClusterID: "", Namespace: "default", DeploymentName: "dep"},
		},
	}
	service := &Service{
		repo: repo,
		apps: &stubReleaseApps{missing: map[string]bool{"app-missing": true}},
		resolver: &stubReleaseResolver{
			missing: map[string]bool{"cluster-missing": true},
		},
		permissions: releasePermissions("developer", appaccess.PermDeliveryReleasesView),
	}

	items, err := service.List(context.Background(), domainidentity.Principal{Roles: []string{"developer"}}, domainrelease.Filter{})
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(items) != 1 || items[0].ID != "keep" {
		t.Fatalf("List() items = %+v, want only keep", items)
	}

	sort.Strings(repo.deletedIDs)
	expectedDeleted := []string{"stale-app", "stale-cluster", "stale-empty-cluster"}
	sort.Strings(expectedDeleted)
	if len(repo.deletedIDs) != len(expectedDeleted) {
		t.Fatalf("deletedIDs len = %d, want %d (%v)", len(repo.deletedIDs), len(expectedDeleted), repo.deletedIDs)
	}
	for i := range expectedDeleted {
		if repo.deletedIDs[i] != expectedDeleted[i] {
			t.Fatalf("deletedIDs = %v, want %v", repo.deletedIDs, expectedDeleted)
		}
	}
}

func TestTriggerReturnsNotFoundWhenApplicationMissing(t *testing.T) {
	repo := &stubReleaseRepository{}
	service := &Service{
		repo:        repo,
		apps:        &stubReleaseApps{missing: map[string]bool{"missing-app": true}},
		permissions: releasePermissions("developer", appaccess.PermDeliveryReleasesTrigger),
	}

	_, err := service.Trigger(context.Background(), domainidentity.Principal{Roles: []string{"developer"}}, domainrelease.TriggerInput{
		ApplicationID:  "missing-app",
		ClusterID:      "cluster-ok",
		Namespace:      "default",
		DeploymentName: "dep",
		Image:          "repo/image:tag",
	})
	if !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("Trigger() error = %v, want ErrNotFound", err)
	}
	if repo.createCalls != 0 {
		t.Fatalf("Create() called %d times, want 0", repo.createCalls)
	}
}

func TestTriggerRequiresReleaseTriggerPermission(t *testing.T) {
	repo := &stubReleaseRepository{}
	service := &Service{
		repo: repo,
		apps: &stubReleaseApps{},
	}

	_, err := service.Trigger(context.Background(), domainidentity.Principal{Roles: []string{"readonly"}}, domainrelease.TriggerInput{
		ApplicationID:  "app-ok",
		ClusterID:      "cluster-ok",
		Namespace:      "default",
		DeploymentName: "dep",
		Image:          "repo/image:tag",
	})
	if !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("Trigger() error = %v, want ErrAccessDenied", err)
	}
	if repo.createCalls != 0 {
		t.Fatalf("Create() called %d times, want 0", repo.createCalls)
	}
}

func TestTriggerAllowsDelegatedReleasePermission(t *testing.T) {
	repo := &stubReleaseRepository{}
	service := &Service{
		repo: repo,
		apps: &stubReleaseApps{missing: map[string]bool{"app-ok": true}},
		permissions: appaccess.NewPermissionResolver(stubReleaseRolePermissionReader{
			matrix: map[string][]string{
				"delegated": {appaccess.PermDeliveryReleasesTrigger},
			},
		}),
	}

	_, err := service.Trigger(context.Background(), domainidentity.Principal{Roles: []string{"delegated"}}, domainrelease.TriggerInput{
		ApplicationID:  "app-ok",
		ClusterID:      "cluster-ok",
		Namespace:      "default",
		DeploymentName: "dep",
		Image:          "repo/image:tag",
	})
	if !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("Trigger() error = %v, want ErrNotFound after passing permission gate", err)
	}
}

func TestTriggerFailsClosedWithoutRuntimeResolver(t *testing.T) {
	repo := &stubReleaseRepository{}
	service := &Service{
		repo: repo,
		apps: &stubReleaseApps{},
	}

	_, err := service.Trigger(context.Background(), domainidentity.Principal{Roles: []string{"developer"}}, domainrelease.TriggerInput{
		ApplicationID:  "app-ok",
		ClusterID:      "cluster-ok",
		Namespace:      "default",
		DeploymentName: "dep",
		Image:          "repo/image:tag",
	})
	if !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("Trigger() error = %v, want ErrAccessDenied when runtime resolver is missing", err)
	}
	if repo.createCalls != 0 {
		t.Fatalf("Create() called %d times, want 0", repo.createCalls)
	}
}

func TestTriggerManagedHelmReleaseUpdatesValuesWithoutPersistingContent(t *testing.T) {
	t.Parallel()
	repo := &stubReleaseRepository{}
	helm := &stubHelmReleaseRuntime{}
	service := &Service{
		repo: repo,
		apps: &stubReleaseApps{},
		bindings: stubReleaseBindings{binding: domaincatalog.ApplicationEnvironment{ApplicationID: "app-ok", Targets: []domaincatalog.ReleaseTarget{{
			ID: "target-helm", ClusterID: "cluster-ok", Namespace: "payments", TargetKind: "helm_release", ExecutorKind: "helm_sdk",
			WorkloadKind: "HelmRelease", WorkloadName: "payments", Enabled: true,
		}}}},
		resolver:    &stubReleaseResolver{},
		permissions: releasePermissions("developer", appaccess.PermDeliveryReleasesTrigger),
		helm:        helm,
	}
	values := "replicaCount: 3\nimage:\n  tag: 2026.08\n"
	record, err := service.Trigger(context.Background(), domainidentity.Principal{Roles: []string{"developer"}}, domainrelease.TriggerInput{
		ApplicationID: "app-ok", ApplicationEnvironmentID: "binding-1", ClusterID: "cluster-ok", Namespace: "payments",
		DeploymentName: "payments", ReleaseName: "payments-2026.08", ValuesContent: values,
	})
	if err != nil {
		t.Fatal(err)
	}
	if helm.calls != 1 || helm.content != values {
		t.Fatalf("Helm update calls = %d, content = %q", helm.calls, helm.content)
	}
	if record.Status != "deployed" || record.Metadata["helmRevision"] != "8" || record.Metadata["targetKind"] != "helm_release" {
		t.Fatalf("record = %#v", record)
	}
	payload, _ := json.Marshal(record.Metadata)
	if strings.Contains(string(payload), "replicaCount") {
		t.Fatalf("release metadata persisted Helm values: %s", payload)
	}
}

func TestResolveTargetRejectsObserveOnlyTarget(t *testing.T) {
	t.Parallel()
	service := &Service{bindings: stubReleaseBindings{binding: domaincatalog.ApplicationEnvironment{ApplicationID: "app-ok", Targets: []domaincatalog.ReleaseTarget{{
		ID: "target-observe", ClusterID: "cluster-ok", Namespace: "payments", TargetKind: "helm_release", ExecutorKind: "observe_only",
		WorkloadKind: "HelmRelease", WorkloadName: "payments", Enabled: false,
	}}}}}
	_, _, err := service.resolveTarget(context.Background(), domainrelease.TriggerInput{
		ApplicationEnvironmentID: "binding-1", ClusterID: "cluster-ok", Namespace: "payments", DeploymentName: "payments",
	}, "app-ok")
	if !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("resolveTarget() error = %v, want ErrInvalidArgument", err)
	}
}

func TestTriggerKustomizeRequiresManifestDeliveryPlan(t *testing.T) {
	for _, executor := range []string{"k8s_job_runner", "manifest_ssa"} {
		t.Run(executor, func(t *testing.T) {
			repo := &stubReleaseRepository{}
			service := &Service{
				repo: repo, apps: &stubReleaseApps{}, resolver: &stubReleaseResolver{},
				permissions: releasePermissions("developer", appaccess.PermDeliveryReleasesTrigger),
				bindings: stubReleaseBindings{binding: domaincatalog.ApplicationEnvironment{ApplicationID: "app-ok", Targets: []domaincatalog.ReleaseTarget{{
					ID: "target", ClusterID: "cluster-ok", Namespace: "payments", TargetKind: "kustomize_overlay", ExecutorKind: executor,
					WorkloadKind: "Deployment", WorkloadName: "payments", Enabled: true,
					Metadata: map[string]any{"commands": []any{"kubectl apply -k ."}},
				}}}},
			}
			_, err := service.Trigger(context.Background(), domainidentity.Principal{Roles: []string{"developer"}}, domainrelease.TriggerInput{
				ApplicationID: "app-ok", ApplicationEnvironmentID: "binding-1", ClusterID: "cluster-ok", Namespace: "payments",
				DeploymentName: "payments", ImageTag: "v2",
			})
			if !errors.Is(err, apperrors.ErrInvalidArgument) || !strings.Contains(err.Error(), "交付计划") || repo.createCalls != 0 {
				t.Fatalf("legacy trigger must reject before execution/persistence: error=%v writes=%d", err, repo.createCalls)
			}
		})
	}
}

type releaseFloorCatalog struct {
	stubReleaseBindings
	env             domaincatalog.Environment
	listErr, envErr error
	otherBindings   []domaincatalog.ApplicationEnvironment
}

func (s releaseFloorCatalog) GetEnvironment(context.Context, string) (domaincatalog.Environment, error) {
	return s.env, s.envErr
}

func (s releaseFloorCatalog) ListApplicationEnvironments(context.Context) ([]domaincatalog.ApplicationEnvironment, error) {
	return append([]domaincatalog.ApplicationEnvironment{s.binding}, s.otherBindings...), s.listErr
}

func (s releaseFloorCatalog) ListApplicationEnvironmentsByApplication(ctx context.Context, appID string) ([]domaincatalog.ApplicationEnvironment, error) {
	all, err := s.ListApplicationEnvironments(ctx)
	matched := all[:0]
	for _, binding := range all {
		if binding.ApplicationID == appID {
			matched = append(matched, binding)
		}
	}
	return matched, err
}

type frozenReleaseRuntime struct {
	image, uid string
	calls      int
}

func (r *frozenReleaseRuntime) Metadata(string) (domaincluster.Summary, error) {
	return domaincluster.Summary{}, nil
}

func (r *frozenReleaseRuntime) UpdateDeploymentImage(ctx context.Context, _, _, _, _, image string) (string, string, error) {
	r.calls++
	r.image, r.uid = image, domainrelease.ExpectedResourceUID(ctx)
	return "api", "registry.example/api:v1", nil
}

type floorReleaseExecution struct {
	writes int
}

func (s *floorReleaseExecution) StartReleaseExecution(_ context.Context, plan execution.ReleasePlan) (domaindelivery.ReleaseBundle, domaindelivery.ExecutionTask, error) {
	s.writes++
	return domaindelivery.ReleaseBundle{ID: plan.ReleaseBundleID}, domaindelivery.ExecutionTask{ID: "task"}, nil
}

func (*floorReleaseExecution) CompleteReleaseExecution(context.Context, string, string, string, map[string]any) error {
	return nil
}

type releaseTriggerFloorCase struct {
	name      string
	configure func(*releaseFloorCatalog, *domainrelease.TriggerInput, *domainrelease.InternalReleaseAuthorization)
	withAuth  bool
	want      error
}

func releaseTriggerFloorCases() []releaseTriggerFloorCase {
	return []releaseTriggerFloorCase{
		{name: "explicit production binding denied", want: apperrors.ErrAccessDenied},
		{name: "omitted binding cannot bypass policy", want: apperrors.ErrAccessDenied, configure: func(_ *releaseFloorCatalog, in *domainrelease.TriggerInput, _ *domainrelease.InternalReleaseAuthorization) {
			in.ApplicationEnvironmentID = ""
		}},
		{name: "binding belongs to another app", want: apperrors.ErrInvalidArgument, configure: func(c *releaseFloorCatalog, _ *domainrelease.TriggerInput, _ *domainrelease.InternalReleaseAuthorization) {
			c.binding.ApplicationID = "other"
		}},
		{name: "another application ID cannot bypass a Deployment floor", want: apperrors.ErrAccessDenied, configure: func(_ *releaseFloorCatalog, in *domainrelease.TriggerInput, _ *domainrelease.InternalReleaseAuthorization) {
			in.ApplicationID, in.ApplicationEnvironmentID = "other", ""
		}},
		{name: "wrong coordinates have no fallback", want: apperrors.ErrInvalidArgument, configure: func(_ *releaseFloorCatalog, in *domainrelease.TriggerInput, _ *domainrelease.InternalReleaseAuthorization) {
			in.DeploymentName = "another"
		}},
		{name: "ambiguous implied binding", want: apperrors.ErrAccessDenied, configure: func(c *releaseFloorCatalog, in *domainrelease.TriggerInput, _ *domainrelease.InternalReleaseAuthorization) {
			in.ApplicationEnvironmentID = ""
			other := c.binding
			other.ID = "other"
			c.otherBindings = []domaincatalog.ApplicationEnvironment{other}
		}},
		{name: "catalog list unavailable", want: apperrors.ErrServiceUnavailable, configure: func(c *releaseFloorCatalog, in *domainrelease.TriggerInput, _ *domainrelease.InternalReleaseAuthorization) {
			in.ApplicationEnvironmentID = ""
			c.listErr = apperrors.ErrServiceUnavailable
		}},
		{name: "environment read unavailable", want: apperrors.ErrServiceUnavailable, configure: func(c *releaseFloorCatalog, _ *domainrelease.TriggerInput, _ *domainrelease.InternalReleaseAuthorization) {
			c.envErr = apperrors.ErrServiceUnavailable
		}},
		{name: "keys alone activate floor", want: apperrors.ErrAccessDenied, configure: func(c *releaseFloorCatalog, _ *domainrelease.TriggerInput, _ *domainrelease.InternalReleaseAuthorization) {
			c.env.IsProduction = false
			c.env.FloorPolicy = &sohaapi.DeliveryFloorPolicy{RequiredTestPlanKeys: []string{"smoke"}}
		}},
		{name: "approval from binding activates floor", want: apperrors.ErrAccessDenied, configure: func(c *releaseFloorCatalog, _ *domainrelease.TriggerInput, _ *domainrelease.InternalReleaseAuthorization) {
			c.env.IsProduction = false
			c.binding.ReleasePolicy.RequiresApproval = true
		}},
		{name: "Helm guarded before write", want: apperrors.ErrAccessDenied, configure: func(c *releaseFloorCatalog, in *domainrelease.TriggerInput, _ *domainrelease.InternalReleaseAuthorization) {
			target := &c.binding.Targets[0]
			target.TargetKind, target.ExecutorKind, target.WorkloadKind = "helm_release", "helm_sdk", "HelmRelease"
			in.ValuesContent = "replicaCount: 2"
		}},
		{name: "empty floor preserves direct release", configure: func(c *releaseFloorCatalog, _ *domainrelease.TriggerInput, _ *domainrelease.InternalReleaseAuthorization) {
			c.env.IsProduction = false
		}},
		{name: "unbound Deployment preserves release", configure: func(c *releaseFloorCatalog, in *domainrelease.TriggerInput, _ *domainrelease.InternalReleaseAuthorization) {
			c.binding.Targets = nil
			in.ApplicationEnvironmentID = ""
		}},
		{name: "confirmed plan applies frozen image", withAuth: true},
		{name: "authorization for different app", withAuth: true, want: apperrors.ErrAccessDenied, configure: func(_ *releaseFloorCatalog, _ *domainrelease.TriggerInput, auth *domainrelease.InternalReleaseAuthorization) {
			auth.ApplicationID = "other"
		}},
		{name: "authorization for different environment", withAuth: true, want: apperrors.ErrAccessDenied, configure: func(_ *releaseFloorCatalog, _ *domainrelease.TriggerInput, auth *domainrelease.InternalReleaseAuthorization) {
			auth.ApplicationEnvironmentID = "other"
		}},
		{name: "authorization for different target", withAuth: true, want: apperrors.ErrAccessDenied, configure: func(_ *releaseFloorCatalog, _ *domainrelease.TriggerInput, auth *domainrelease.InternalReleaseAuthorization) {
			auth.TargetID = "other"
		}},
		{name: "mutable image conflicts", withAuth: true, want: apperrors.ErrConflict, configure: func(_ *releaseFloorCatalog, in *domainrelease.TriggerInput, _ *domainrelease.InternalReleaseAuthorization) {
			in.Image = "registry.example/api:v2"
		}},
		{name: "empty resolved image conflicts", withAuth: true, want: apperrors.ErrConflict, configure: func(_ *releaseFloorCatalog, in *domainrelease.TriggerInput, _ *domainrelease.InternalReleaseAuthorization) {
			in.Image = ""
		}},
		{name: "bundle substitution conflicts", withAuth: true, want: apperrors.ErrConflict, configure: func(_ *releaseFloorCatalog, in *domainrelease.TriggerInput, _ *domainrelease.InternalReleaseAuthorization) {
			in.ReleaseBundleID = "other"
		}},
	}
}

func TestReleaseTriggerFloorAndFrozenImage(t *testing.T) {
	for _, tc := range releaseTriggerFloorCases() {
		t.Run(tc.name, func(t *testing.T) {
			digest := "sha256:" + strings.Repeat("a", 64)
			image := "registry.example/api@" + digest
			catalog := &releaseFloorCatalog{
				stubReleaseBindings: stubReleaseBindings{binding: domaincatalog.ApplicationEnvironment{
					ID: "binding", ApplicationID: "app", EnvironmentID: "prod", Targets: []domaincatalog.ReleaseTarget{
						{ID: "target", ClusterID: "cluster", Namespace: "apps", WorkloadKind: "Deployment", WorkloadName: "api", Enabled: true},
					},
				}},
				env: domaincatalog.Environment{ID: "prod", IsProduction: true},
			}
			input := domainrelease.TriggerInput{
				ApplicationID: "app", ApplicationEnvironmentID: "binding", ReleaseBundleID: "bundle",
				ClusterID: "cluster", Namespace: "apps", DeploymentName: "api", Image: image,
			}
			auth := domainrelease.InternalReleaseAuthorization{PlanID: "plan", ApplicationID: "app", ApplicationEnvironmentID: "binding",
				TargetID: "target", ReleaseBundleID: "bundle", ImmutableImage: image, ArtifactDigest: digest}
			if tc.configure != nil {
				tc.configure(catalog, &input, &auth)
			}
			ctx := t.Context()
			if tc.withAuth {
				ctx = domainrelease.WithInternalAuthorization(domainrelease.WithExpectedResourceUID(ctx, "live-uid"), auth)
			}
			repo, direct, exec, helm := &stubReleaseRepository{}, &frozenReleaseRuntime{}, &floorReleaseExecution{}, &stubHelmReleaseRuntime{}
			service := New(repo, &stubReleaseApps{}, catalog, &stubReleaseResolver{}, exec, nil,
				releasePermissions("developer", appaccess.PermDeliveryReleasesTrigger), nil, nil, nil, direct, nil, helm)
			_, err := service.Trigger(ctx, domainidentity.Principal{Roles: []string{"developer"}}, input)
			if tc.want != nil {
				if !errors.Is(err, tc.want) || repo.createCalls+direct.calls+exec.writes+helm.calls != 0 {
					t.Fatalf("trigger error = %v, want %v, writes = release %d runtime %d task %d helm %d", err, tc.want, repo.createCalls, direct.calls, exec.writes, helm.calls)
				}
			} else if err != nil || direct.calls != 1 || direct.image != image || (tc.withAuth && direct.uid != "live-uid") {
				t.Fatalf("trigger error = %v, runtime calls = %d, image = %q, uid = %q", err, direct.calls, direct.image, direct.uid)
			}
		})
	}
}
