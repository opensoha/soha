package delivery

import (
	"context"
	"fmt"
	"sort"
	"testing"
	"time"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainapp "github.com/opensoha/soha/internal/domain/application"
	domainbuild "github.com/opensoha/soha/internal/domain/build"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainrelease "github.com/opensoha/soha/internal/domain/release"
	domainworkflow "github.com/opensoha/soha/internal/domain/workflow"
)

type releaseBoardBatchRepository struct {
	stubRepository
	bundles     []domaindelivery.ReleaseBundle
	tasks       []domaindelivery.ExecutionTask
	bundleBatch int
	taskBatch   int
	bundleList  int
	taskList    int
}

func (r *releaseBoardBatchRepository) ListLatestReleaseBundlesForApplications(context.Context, []string) ([]domaindelivery.ReleaseBundle, error) {
	r.bundleBatch++
	items := append([]domaindelivery.ReleaseBundle(nil), r.bundles...)
	sort.Slice(items, func(i, j int) bool {
		if !items[i].CreatedAt.Equal(items[j].CreatedAt) {
			return items[i].CreatedAt.After(items[j].CreatedAt)
		}
		return items[i].ID > items[j].ID
	})
	return items, nil
}

func (r *releaseBoardBatchRepository) ListLatestExecutionTasksForApplications(context.Context, []string) ([]domaindelivery.ExecutionTask, error) {
	r.taskBatch++
	items := append([]domaindelivery.ExecutionTask(nil), r.tasks...)
	sort.Slice(items, func(i, j int) bool {
		if !items[i].CreatedAt.Equal(items[j].CreatedAt) {
			return items[i].CreatedAt.After(items[j].CreatedAt)
		}
		return items[i].ID > items[j].ID
	})
	return items, nil
}

func (r *releaseBoardBatchRepository) ListReleaseBundles(context.Context, domaindelivery.ReleaseBundleFilter) ([]domaindelivery.ReleaseBundle, error) {
	r.bundleList++
	return nil, nil
}

func (r *releaseBoardBatchRepository) ListExecutionTasks(context.Context, domaindelivery.ExecutionTaskFilter) ([]domaindelivery.ExecutionTask, error) {
	r.taskList++
	return nil, nil
}

type releaseBoardBatchBuilds struct {
	stubBuildReader
	items     []domainbuild.Record
	batchCall int
	listCall  int
}

func (b *releaseBoardBatchBuilds) ListLatestForApplications(context.Context, domainidentity.Principal, []string) ([]domainbuild.Record, error) {
	b.batchCall++
	items := append([]domainbuild.Record(nil), b.items...)
	sort.Slice(items, func(i, j int) bool {
		if !items[i].CreatedAt.Equal(items[j].CreatedAt) {
			return items[i].CreatedAt.After(items[j].CreatedAt)
		}
		return items[i].ID > items[j].ID
	})
	return items, nil
}

func (b *releaseBoardBatchBuilds) List(context.Context, domainidentity.Principal, domainbuild.Filter) ([]domainbuild.Record, error) {
	b.listCall++
	return nil, nil
}

type releaseBoardBatchWorkflows struct {
	stubWorkflowReader
	items     []domainworkflow.Run
	batchCall int
	listCall  int
}

func (w *releaseBoardBatchWorkflows) ListLatestForApplications(context.Context, domainidentity.Principal, []string) ([]domainworkflow.Run, error) {
	w.batchCall++
	return w.items, nil
}

func (w *releaseBoardBatchWorkflows) List(context.Context, domainidentity.Principal, string, string, int) ([]domainworkflow.Run, error) {
	w.listCall++
	return nil, nil
}

type releaseBoardBatchReleases struct {
	stubReleaseReader
	items     []domainrelease.Record
	batchCall int
	listCall  int
}

func (r *releaseBoardBatchReleases) ListLatestForApplications(context.Context, domainidentity.Principal, []string) ([]domainrelease.Record, error) {
	r.batchCall++
	items := append([]domainrelease.Record(nil), r.items...)
	sort.Slice(items, func(i, j int) bool {
		if !items[i].CreatedAt.Equal(items[j].CreatedAt) {
			return items[i].CreatedAt.After(items[j].CreatedAt)
		}
		return items[i].ID > items[j].ID
	})
	return items, nil
}

func (r *releaseBoardBatchReleases) List(context.Context, domainidentity.Principal, domainrelease.Filter) ([]domainrelease.Record, error) {
	r.listCall++
	return nil, nil
}

type releaseBoardBatchFixture struct {
	appCount       int
	bindingsPerApp int
	now            time.Time
	apps           []domainapp.App
	bindings       []domaincatalog.ApplicationEnvironment
	repo           *releaseBoardBatchRepository
	builds         *releaseBoardBatchBuilds
	workflows      *releaseBoardBatchWorkflows
	releases       *releaseBoardBatchReleases
}

func newReleaseBoardBatchFixture(appCount, bindingsPerApp int) *releaseBoardBatchFixture {
	return &releaseBoardBatchFixture{
		appCount:       appCount,
		bindingsPerApp: bindingsPerApp,
		now:            time.Now().UTC(),
		apps:           make([]domainapp.App, 0, appCount),
		bindings:       make([]domaincatalog.ApplicationEnvironment, 0, appCount*bindingsPerApp),
		repo:           &releaseBoardBatchRepository{},
		builds:         &releaseBoardBatchBuilds{},
		workflows:      &releaseBoardBatchWorkflows{},
		releases:       &releaseBoardBatchReleases{},
	}
}

func (f *releaseBoardBatchFixture) seed() {
	for a := 0; a < f.appCount; a++ {
		appID := fmt.Sprintf("app-%02d", a)
		f.seedApplication(appID)
		for e := 0; e < f.bindingsPerApp; e++ {
			f.seedBinding(appID, fmt.Sprintf("binding-%02d-%d", a, e), e)
		}
	}
	f.releases.items = append(f.releases.items, domainrelease.Record{
		ID: "release-e0-" + f.bindings[0].ID, ApplicationID: f.bindings[0].ApplicationID,
		ClusterID: "cluster", Namespace: "ns", DeploymentName: f.bindings[0].ID, CreatedAt: f.now,
	})
}

func (f *releaseBoardBatchFixture) seedApplication(appID string) {
	f.apps = append(f.apps, domainapp.App{ID: appID, Name: "Application " + appID})
	f.repo.bundles = append(f.repo.bundles, domaindelivery.ReleaseBundle{
		ID: "bundle-app-" + appID, ApplicationID: appID, CreatedAt: f.now.Add(10 * time.Minute),
	})
	f.repo.tasks = append(f.repo.tasks, domaindelivery.ExecutionTask{
		ID: "task-app-" + appID, ApplicationID: appID, TaskKind: "manifest_apply", ProviderKind: "manifest_direct",
		Status: "succeeded", Payload: map[string]any{}, CreatedAt: f.now.Add(10 * time.Minute),
	})
	f.builds.items = append(f.builds.items, domainbuild.Record{
		ID: "build-app-" + appID, ApplicationID: appID, Metadata: map[string]any{}, CreatedAt: f.now.Add(10 * time.Minute),
	})
}

func (f *releaseBoardBatchFixture) seedBinding(appID, bindingID string, environmentIndex int) {
	target := domaincatalog.ReleaseTarget{
		ID: "target-" + bindingID, ClusterID: "cluster", Namespace: "ns",
		WorkloadKind: "Deployment", WorkloadName: bindingID, Enabled: true,
	}
	f.bindings = append(f.bindings, domaincatalog.ApplicationEnvironment{
		ID: bindingID, ApplicationID: appID, EnvironmentID: fmt.Sprintf("catalog-env-%d", environmentIndex),
		EnvironmentKey: fmt.Sprintf("env-%d", environmentIndex), Targets: []domaincatalog.ReleaseTarget{target},
	})
	switch environmentIndex {
	case 0:
		f.seedEnvironmentZero(appID, bindingID)
	case 1:
		f.seedEnvironmentOne(appID, bindingID)
	case 2:
		f.seedEnvironmentTwo(appID, bindingID)
	}
}

func (f *releaseBoardBatchFixture) seedEnvironmentZero(appID, bindingID string) {
	f.repo.bundles = append(f.repo.bundles, domaindelivery.ReleaseBundle{
		ID: "bundle-" + bindingID, ApplicationID: appID, ApplicationEnvironmentID: bindingID, CreatedAt: f.now.Add(time.Minute),
	})
	f.repo.tasks = append(f.repo.tasks, domaindelivery.ExecutionTask{
		ID: "task-" + bindingID, ApplicationID: appID, ApplicationEnvironmentID: bindingID,
		TaskKind: "manifest_apply", ProviderKind: "manifest_direct", Status: "succeeded",
		Payload: map[string]any{}, CreatedAt: f.now.Add(time.Minute),
	})
	f.builds.items = append(f.builds.items, domainbuild.Record{
		ID: "build-" + bindingID, ApplicationID: appID,
		Metadata: map[string]any{"applicationEnvironmentId": bindingID}, CreatedAt: f.now.Add(time.Minute),
	})
	f.workflows.items = append(f.workflows.items, domainworkflow.Run{
		ID: "workflow-" + bindingID, ApplicationID: appID,
		ClusterID: "cluster", Namespace: "ns", DeploymentName: bindingID,
		Metadata: map[string]any{"bindingId": bindingID}, CreatedAt: f.now.Add(time.Minute).Format(time.RFC3339Nano),
	})
}

func (f *releaseBoardBatchFixture) seedEnvironmentOne(appID, bindingID string) {
	f.workflows.items = append(f.workflows.items, domainworkflow.Run{
		ID: "workflow-target-" + bindingID, ApplicationID: appID,
		ClusterID: "cluster", Namespace: "ns", DeploymentName: bindingID,
		Metadata: map[string]any{}, CreatedAt: f.now.Add(2 * time.Minute).Format(time.RFC3339Nano),
	})
}

func (f *releaseBoardBatchFixture) seedEnvironmentTwo(appID, bindingID string) {
	f.repo.bundles = append(f.repo.bundles,
		domaindelivery.ReleaseBundle{ID: "bundle-e2-old-" + bindingID, ApplicationID: appID, ApplicationEnvironmentID: bindingID, CreatedAt: f.now.Add(2 * time.Minute)},
		domaindelivery.ReleaseBundle{ID: "bundle-e2-new-" + bindingID, ApplicationID: appID, ApplicationEnvironmentID: bindingID, CreatedAt: f.now.Add(3 * time.Minute)},
	)
	f.releases.items = append(f.releases.items, domainrelease.Record{
		ID: "release-" + bindingID, ApplicationID: appID, ClusterID: "cluster", Namespace: "ns",
		DeploymentName: bindingID, CreatedAt: f.now.Add(time.Minute),
	})
}

func (f *releaseBoardBatchFixture) service() *Service {
	return New(
		stubApplicationReader{apps: f.apps},
		stubCatalogReader{bindings: f.bindings, envs: []domaincatalog.Environment{
			{ID: "catalog-env-0", Name: "env-0"}, {ID: "catalog-env-1", Name: "env-1"},
			{ID: "catalog-env-2", Name: "env-2"}, {ID: "catalog-env-3", Name: "env-3"},
		}},
		f.builds, f.workflows, f.releases, f.repo, nil, nil, deliveryActionPermissions(appaccess.PermDeliveryReleaseBoardView),
	)
}

func TestListReleaseBoardUsesBatchReadersAndMatchesBindingSemantics(t *testing.T) {
	const appCount = 55
	const bindingsPerApp = 4
	fixture := newReleaseBoardBatchFixture(appCount, bindingsPerApp)
	fixture.seed()
	service := fixture.service()
	principal := deliveryActionPrincipal()

	entries, err := service.ListReleaseBoard(t.Context(), principal, domaindelivery.ReleaseBoardFilter{})
	if err != nil {
		t.Fatal(err)
	}
	assertReleaseBoardBatchReaders(t, fixture, entries, appCount*bindingsPerApp)
	byID := indexReleaseBoardEntries(entries)
	assertReleaseBoardBundleProjection(t, byID)
	assertReleaseBoardTaskProjection(t, byID)
	assertReleaseBoardBuildProjection(t, byID)
	assertReleaseBoardWorkflowProjection(t, byID)
	assertReleaseBoardReleaseProjection(t, byID)
	assertReleaseBoardFilters(t, service, principal, appCount, bindingsPerApp)
}

func assertReleaseBoardBatchReaders(t *testing.T, fixture *releaseBoardBatchFixture, entries []domaindelivery.ReleaseBoardEntry, wantEntries int) {
	t.Helper()
	if len(entries) != wantEntries {
		t.Fatalf("entries = %d, want %d", len(entries), wantEntries)
	}
	repo := fixture.repo
	if repo.bundleBatch != 1 || repo.taskBatch != 1 || repo.bundleList != 0 || repo.taskList != 0 {
		t.Fatalf("release-board used per-binding/per-app reads: bundle batch=%d list=%d task batch=%d list=%d", repo.bundleBatch, repo.bundleList, repo.taskBatch, repo.taskList)
	}
	builds, workflows, releases := fixture.builds, fixture.workflows, fixture.releases
	if builds.batchCall != 1 || builds.listCall != 0 || workflows.batchCall != 1 || workflows.listCall != 0 || releases.batchCall != 1 || releases.listCall != 0 {
		t.Fatalf("dependent batch readers not used: builds=%d/%d workflows=%d/%d releases=%d/%d", builds.batchCall, builds.listCall, workflows.batchCall, workflows.listCall, releases.batchCall, releases.listCall)
	}
}

func indexReleaseBoardEntries(entries []domaindelivery.ReleaseBoardEntry) map[string]domaindelivery.ReleaseBoardEntry {
	byID := make(map[string]domaindelivery.ReleaseBoardEntry, len(entries))
	for _, entry := range entries {
		byID[entry.ApplicationEnvironmentID] = entry
	}
	return byID
}

func assertReleaseBoardBundleProjection(t *testing.T, byID map[string]domaindelivery.ReleaseBoardEntry) {
	t.Helper()
	assertLatestBundleID(t, byID, "binding-00-0", "bundle-binding-00-0")
	assertLatestBundleID(t, byID, "binding-00-1", "bundle-app-app-00")
	assertLatestBundleID(t, byID, "binding-00-2", "bundle-e2-new-binding-00-2")
	assertLatestBundleID(t, byID, "binding-00-3", "bundle-app-app-00")
	assertLatestBundleID(t, byID, "binding-54-1", "bundle-app-app-54")
}

func assertLatestBundleID(t *testing.T, byID map[string]domaindelivery.ReleaseBoardEntry, bindingID, want string) {
	t.Helper()
	entry, ok := byID[bindingID]
	if !ok || entry.LatestBundle == nil || entry.LatestBundle.ID != want {
		t.Fatalf("%s latest bundle = %+v, want %s", bindingID, entry.LatestBundle, want)
	}
}

func assertReleaseBoardTaskProjection(t *testing.T, byID map[string]domaindelivery.ReleaseBoardEntry) {
	t.Helper()
	assertLatestExecutionTaskID(t, byID, "binding-00-0", "task-binding-00-0", "binding task = %q")
	assertLatestExecutionTaskID(t, byID, "binding-00-1", "task-app-app-00", "fallback task = %q")
}

func assertLatestExecutionTaskID(t *testing.T, byID map[string]domaindelivery.ReleaseBoardEntry, bindingID, want, message string) {
	t.Helper()
	got := ""
	if entry, ok := byID[bindingID]; ok && entry.LatestExecutionTask != nil {
		got = entry.LatestExecutionTask.ID
	}
	if got != want {
		t.Fatalf(message, got)
	}
}

func assertReleaseBoardBuildProjection(t *testing.T, byID map[string]domaindelivery.ReleaseBoardEntry) {
	t.Helper()
	assertLatestBuildID(t, byID, "binding-00-0", "build-binding-00-0", "binding build = %q")
	assertLatestBuildID(t, byID, "binding-00-1", "build-app-app-00", "fallback build = %q")
}

func assertLatestBuildID(t *testing.T, byID map[string]domaindelivery.ReleaseBoardEntry, bindingID, want, message string) {
	t.Helper()
	got := ""
	if entry, ok := byID[bindingID]; ok && entry.LatestBuild != nil {
		got = entry.LatestBuild.ID
	}
	if got != want {
		t.Fatalf(message, got)
	}
}

func assertReleaseBoardWorkflowProjection(t *testing.T, byID map[string]domaindelivery.ReleaseBoardEntry) {
	t.Helper()
	assertLatestWorkflowID(t, byID, "binding-00-0", "workflow-binding-00-0", "binding workflow = %q")
	assertLatestWorkflowID(t, byID, "binding-00-1", "workflow-target-binding-00-1", "target workflow = %q")
	assertLatestWorkflowID(t, byID, "binding-00-2", "", "unmatched workflow = %q")
}

func assertLatestWorkflowID(t *testing.T, byID map[string]domaindelivery.ReleaseBoardEntry, bindingID, want, message string) {
	t.Helper()
	got := ""
	if entry, ok := byID[bindingID]; ok && entry.LatestWorkflow != nil {
		got = entry.LatestWorkflow.ID
	}
	if got != want {
		t.Fatalf(message, got)
	}
}

func assertReleaseBoardReleaseProjection(t *testing.T, byID map[string]domaindelivery.ReleaseBoardEntry) {
	t.Helper()
	assertLatestReleaseID(t, byID, "binding-00-2", "release-binding-00-2", "binding release = %q")
	assertLatestReleaseID(t, byID, "binding-00-1", "", "unmatched release = %q")
}

func assertLatestReleaseID(t *testing.T, byID map[string]domaindelivery.ReleaseBoardEntry, bindingID, want, message string) {
	t.Helper()
	got := ""
	if entry, ok := byID[bindingID]; ok && entry.LatestRelease != nil {
		got = entry.LatestRelease.ID
	}
	if got != want {
		t.Fatalf(message, got)
	}
}

func assertReleaseBoardFilters(t *testing.T, service *Service, principal domainidentity.Principal, appCount, bindingsPerApp int) {
	t.Helper()
	filtered, err := service.ListReleaseBoard(t.Context(), principal, domaindelivery.ReleaseBoardFilter{ApplicationID: "app-03"})
	if err != nil || len(filtered) != bindingsPerApp {
		t.Fatalf("application filter = %d, %v", len(filtered), err)
	}
	filtered, err = service.ListReleaseBoard(t.Context(), principal, domaindelivery.ReleaseBoardFilter{EnvironmentID: "catalog-env-1"})
	if err != nil || len(filtered) != appCount {
		t.Fatalf("environment filter = %d, %v", len(filtered), err)
	}
	filtered, err = service.ListReleaseBoard(t.Context(), principal, domaindelivery.ReleaseBoardFilter{Limit: 7})
	if err != nil || len(filtered) != 7 {
		t.Fatalf("limit = %d, %v", len(filtered), err)
	}
}
