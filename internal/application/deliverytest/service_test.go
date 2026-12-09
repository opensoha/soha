package deliverytest

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	"github.com/opensoha/soha/internal/application/deliverygovernance"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domaintest "github.com/opensoha/soha/internal/domain/deliverytest"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainworkflow "github.com/opensoha/soha/internal/domain/workflow"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/stretchr/testify/require"
)

const greenJUnit = `<testsuite name="TestA"><testcase name="login"/><testcase name="checkout"/></testsuite>`

type testingCenterRepo struct {
	uploadTicketRepository
	plans map[string]domaintest.TestPlan
	runs  []domaintest.TestRun
}

func (r *testingCenterRepo) ListTestPlans(_ context.Context, f domaintest.TestPlanFilter) ([]domaintest.TestPlan, error) {
	items := []domaintest.TestPlan{}
	for _, plan := range r.plans {
		if (f.ApplicationID == "" || f.ApplicationID == plan.ApplicationID) &&
			(f.ServiceID == "" || f.ServiceID == plan.ServiceID) &&
			(f.Enabled == nil || *f.Enabled == plan.Enabled) {
			items = append(items, plan)
		}
	}
	return items, nil
}

func (r *testingCenterRepo) GetTestPlan(_ context.Context, id string) (domaintest.TestPlan, error) {
	if plan, ok := r.plans[id]; ok {
		return plan, nil
	}
	return domaintest.TestPlan{}, apperrors.ErrNotFound
}

func (r *testingCenterRepo) CreateTestPlan(_ context.Context, plan domaintest.TestPlan) (domaintest.TestPlan, error) {
	r.plans[plan.ID] = plan
	return plan, nil
}

func (r *testingCenterRepo) UpdateTestPlan(ctx context.Context, plan domaintest.TestPlan, version int) (domaintest.TestPlan, error) {
	current, err := r.GetTestPlan(ctx, plan.ID)
	if err != nil {
		return domaintest.TestPlan{}, err
	}
	if current.Version != version {
		return domaintest.TestPlan{}, apperrors.ErrConflict
	}
	plan.Version = version + 1
	r.plans[plan.ID] = plan
	return plan, nil
}

func (r *testingCenterRepo) DeleteTestPlan(ctx context.Context, id string) error {
	if _, err := r.GetTestPlan(ctx, id); err != nil {
		return err
	}
	delete(r.plans, id)
	return nil
}

func (r *testingCenterRepo) ListTestRuns(_ context.Context, f domaintest.TestRunFilter) ([]domaintest.TestRun, error) {
	items := []domaintest.TestRun{}
	for _, run := range slices.Backward(r.runs) {
		if (f.ApplicationID == "" || f.ApplicationID == run.ApplicationID) &&
			(f.ApplicationEnvironmentID == "" || f.ApplicationEnvironmentID == run.ApplicationEnvironmentID) &&
			(f.ReleaseBundleID == "" || f.ReleaseBundleID == run.ReleaseBundleID) &&
			(f.TestPlanID == "" || f.TestPlanID == run.TestPlanID) {
			items = append(items, run)
			if len(items) == f.Limit {
				break
			}
		}
	}
	return items, nil
}

func (r *testingCenterRepo) GetTestRun(_ context.Context, id string) (domaintest.TestRun, error) {
	for _, run := range r.runs {
		if run.ID == id {
			return run, nil
		}
	}
	return domaintest.TestRun{}, apperrors.ErrNotFound
}

func (r *testingCenterRepo) GetTestRunByExecutionTaskID(_ context.Context, id string) (domaintest.TestRun, error) {
	for _, run := range r.runs {
		if run.ExecutionTaskID == id {
			return run, nil
		}
	}
	return domaintest.TestRun{}, apperrors.ErrNotFound
}

func (r *testingCenterRepo) CreateTestRun(_ context.Context, run domaintest.TestRun) (domaintest.TestRun, error) {
	r.runs = append(r.runs, run)
	return run, nil
}

func (r *testingCenterRepo) UpdateTestRun(_ context.Context, run domaintest.TestRun) (domaintest.TestRun, error) {
	for i := range r.runs {
		if r.runs[i].ID == run.ID {
			r.runs[i] = run
			return run, nil
		}
	}
	return domaintest.TestRun{}, apperrors.ErrNotFound
}

type testingCenterCatalog struct {
	binding     domaincatalog.ApplicationEnvironment
	environment domaincatalog.Environment
}

func (c *testingCenterCatalog) GetApplicationEnvironment(_ context.Context, _ domainidentity.Principal, id string) (domaincatalog.ApplicationEnvironment, error) {
	switch id {
	case c.binding.ID:
		return c.binding, nil
	case "forbidden":
		return domaincatalog.ApplicationEnvironment{}, apperrors.ErrAccessDenied
	default:
		return domaincatalog.ApplicationEnvironment{}, apperrors.ErrNotFound
	}
}

func (c *testingCenterCatalog) ListApplicationEnvironments(_ context.Context, _ domainidentity.Principal, appID string) ([]domaincatalog.ApplicationEnvironment, error) {
	if appID == "" || appID == c.binding.ApplicationID {
		return []domaincatalog.ApplicationEnvironment{c.binding}, nil
	}
	return nil, nil
}

func (c *testingCenterCatalog) GetEnvironment(context.Context, domainidentity.Principal, string) (domaincatalog.Environment, error) {
	return c.environment, nil
}

type testingCenterExecution struct {
	bundle       domaindelivery.ReleaseBundle
	sourceBundle domaindelivery.ReleaseBundle
	tasks        map[string]domaindelivery.ExecutionTask
	artifacts    []domaindelivery.ExecutionArtifact
}

func (r *testingCenterExecution) GetReleaseBundle(_ context.Context, id string) (domaindelivery.ReleaseBundle, error) {
	if id != "" && id == r.sourceBundle.ID {
		return r.sourceBundle, nil
	}
	if id != r.bundle.ID {
		return domaindelivery.ReleaseBundle{}, apperrors.ErrNotFound
	}
	return r.bundle, nil
}

func (r *testingCenterExecution) ListReleaseBundles(_ context.Context, f domaindelivery.ReleaseBundleFilter) ([]domaindelivery.ReleaseBundle, error) {
	if f.ApplicationID == r.bundle.ApplicationID {
		return []domaindelivery.ReleaseBundle{r.bundle}, nil
	}
	return nil, nil
}

func (r *testingCenterExecution) GetExecutionTask(_ context.Context, id string) (domaindelivery.ExecutionTask, error) {
	if task, ok := r.tasks[id]; ok {
		return task, nil
	}
	return domaindelivery.ExecutionTask{}, apperrors.ErrNotFound
}

func (r *testingCenterExecution) CreateExecutionTask(_ context.Context, task domaindelivery.ExecutionTask) (domaindelivery.ExecutionTask, error) {
	r.tasks[task.ID] = task
	return task, nil
}

func (r *testingCenterExecution) UpsertExecutionArtifact(_ context.Context, artifact domaindelivery.ExecutionArtifact) (domaindelivery.ExecutionArtifact, error) {
	r.artifacts = append(r.artifacts, artifact)
	return artifact, nil
}

func (r *testingCenterExecution) ListExecutionArtifacts(_ context.Context, taskID string) ([]domaindelivery.ExecutionArtifact, error) {
	items := make([]domaindelivery.ExecutionArtifact, 0)
	for _, artifact := range r.artifacts {
		if artifact.ExecutionTaskID == taskID {
			items = append(items, artifact)
		}
	}
	return items, nil
}

func (r *testingCenterExecution) ListExecutionTasks(_ context.Context, filter domaindelivery.ExecutionTaskFilter) ([]domaindelivery.ExecutionTask, error) {
	var tasks []domaindelivery.ExecutionTask
	for _, task := range r.tasks {
		if task.ApplicationID == filter.ApplicationID || filter.ApplicationID == "" {
			if (filter.ApplicationEnvironmentID == "" || filter.ApplicationEnvironmentID == task.ApplicationEnvironmentID) &&
				(filter.ReleaseBundleID == "" || filter.ReleaseBundleID == task.ReleaseBundleID) &&
				(len(filter.TaskKinds) == 0 || slices.Contains(filter.TaskKinds, task.TaskKind)) {
				tasks = append(tasks, task)
			}
		}
	}
	return tasks, nil
}

func (r *testingCenterExecution) ListArtifacts(_ context.Context, filter domaindelivery.ArtifactFilter) ([]domaindelivery.ExecutionArtifact, error) {
	var artifacts []domaindelivery.ExecutionArtifact
	for _, artifact := range r.artifacts {
		if filter.ReleaseBundleID == artifact.ReleaseBundleID {
			artifacts = append(artifacts, artifact)
		}
	}
	return artifacts, nil
}

type testingCenterAudit struct{ records []domainaudit.Entry }

func (a *testingCenterAudit) Record(_ context.Context, entry domainaudit.Entry) error {
	a.records = append(a.records, entry)
	return nil
}

type testingCenterRoles struct{}

func (testingCenterRoles) ListRolePermissions(context.Context) (map[string][]string, error) {
	return map[string][]string{
		"writer": {appaccess.PermDeliveryWorkflowsTrigger},
		"viewer": {appaccess.PermDeliveryExecutionTasksView},
	}, nil
}

var testingCenterActor = domainidentity.Principal{UserID: "user", Roles: []string{"writer", "viewer"}}

type testingEndpointSource struct {
	endpoints []domaintest.ResolvedEndpoint
	calls     int
}

func (s *testingEndpointSource) ResolveServiceEndpoints(context.Context, domainidentity.Principal, domaincatalog.ApplicationEnvironment, string) ([]domaintest.ResolvedEndpoint, []string, error) {
	s.calls++
	return s.endpoints, nil, nil
}

type testingProofObserver struct{ digest string }

func (o testingProofObserver) ObserveTargetSnapshots(context.Context, domainidentity.Principal, domaincatalog.ApplicationEnvironment, string) ([]domaintest.TargetProofSnapshot, error) {
	return []domaintest.TargetProofSnapshot{{TargetID: "live", ObservedDigests: []string{o.digest}}}, nil
}

func newTestingCenter() (*Service, *testingCenterRepo, *testingCenterCatalog, *testingCenterExecution) {
	repo := &testingCenterRepo{plans: map[string]domaintest.TestPlan{}}
	catalog := &testingCenterCatalog{
		binding:     domaincatalog.ApplicationEnvironment{ID: "test-a", ApplicationID: "app", EnvironmentID: "test", EnvironmentKey: "TestA"},
		environment: domaincatalog.Environment{ID: "test"},
	}
	execution := &testingCenterExecution{
		bundle: domaindelivery.ReleaseBundle{ID: "bundle-v2", ApplicationID: "app", Version: "v2", ArtifactDigest: "sha256:v2", Status: "completed"},
		tasks:  map[string]domaindelivery.ExecutionTask{},
	}
	service := New(repo, catalog, execution, appaccess.NewPermissionResolver(testingCenterRoles{}))
	service.SetRecorders(&testingCenterAudit{}, nil)
	return service, repo, catalog, execution
}

func testingPlanInput() domaintest.TestPlanInput {
	return domaintest.TestPlanInput{
		ApplicationID: "app", ServiceID: "service-id", Key: "smoke", Name: "Smoke Test",
		TestKind: domaintest.TestKindSmoke, ExecutionMode: domaintest.ExecutionModeCIAgentRunner,
		RunnerLabels: map[string]string{"zone": "local"}, Commands: []string{"run-tests"},
		ReportFormat: domaintest.ReportFormatJUnitXML, ReportPaths: []string{"report.xml"},
	}
}

func createTestingPlan(t *testing.T, service *Service, input domaintest.TestPlanInput) domaintest.TestPlan {
	t.Helper()
	plan, err := service.CreateTestPlan(t.Context(), testingCenterActor, input)
	require.NoError(t, err)
	return plan
}

func triggerTestingRun(t *testing.T, service *Service, plan domaintest.TestPlan) domaintest.TestRun {
	t.Helper()
	run, err := service.TriggerTestRun(t.Context(), testingCenterActor, plan.ID, domaintest.TriggerTestRunInput{
		ApplicationEnvironmentID: "test-a", ReleaseBundleID: "bundle-v2",
	})
	require.NoError(t, err)
	return run
}

func TestDeliveryTestingPlanCRUD(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	service, _, _, _ := newTestingCenter()
	input := testingPlanInput()
	plan := createTestingPlan(t, service, input)
	require.NotEmpty(t, plan.ID)
	require.Equal(t, 1, plan.Version)
	require.True(t, plan.Enabled)

	readOnly := domainidentity.Principal{Roles: []string{"viewer"}}
	plans, err := service.ListTestPlans(ctx, readOnly, domaintest.TestPlanFilter{ApplicationID: input.ApplicationID})
	require.NoError(t, err)
	require.Equal(t, []domaintest.TestPlan{plan}, plans)
	got, err := service.GetTestPlan(ctx, readOnly, plan.ID)
	require.NoError(t, err)
	require.Equal(t, plan, got)
	require.ErrorIs(t, service.DeleteTestPlan(ctx, readOnly, plan.ID), apperrors.ErrAccessDenied)

	input.Name = "Updated smoke test"
	updated, err := service.UpdateTestPlan(ctx, testingCenterActor, plan.ID, input)
	require.NoError(t, err)
	require.Equal(t, 2, updated.Version)
	require.Equal(t, input.Name, updated.Name)
	require.Equal(t, plan.CreatedAt, updated.CreatedAt)
	input.ExpectedVersion = plan.Version
	_, err = service.UpdateTestPlan(ctx, testingCenterActor, plan.ID, input)
	require.ErrorIs(t, err, apperrors.ErrConflict)

	require.NoError(t, service.DeleteTestPlan(ctx, testingCenterActor, plan.ID))
	_, err = service.GetTestPlan(ctx, testingCenterActor, plan.ID)
	require.ErrorIs(t, err, apperrors.ErrNotFound)
}

func TestDeliveryTestingPlanWriteScope(t *testing.T) {
	t.Parallel()
	s, _, _, _ := newTestingCenter()
	plan := createTestingPlan(t, s, testingPlanInput())
	otherInput := testingPlanInput()
	otherInput.ApplicationID, otherInput.Key = "other-app", "other-smoke"
	otherPlan := createTestingPlan(t, s, otherInput)
	run := triggerTestingRun(t, s, plan)

	s.SetPlanAuthorizer(func(_ context.Context, _ domainidentity.Principal, appID, permission string) error {
		if appID == plan.ApplicationID && permission != appaccess.PermDeliveryWorkflowsTrigger {
			return nil
		}
		return apperrors.ErrAccessDenied
	})

	_, err := s.CreateTestPlan(t.Context(), testingCenterActor, testingPlanInput())
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)
	_, err = s.UpdateTestPlan(t.Context(), testingCenterActor, plan.ID, testingPlanInput())
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)
	require.ErrorIs(t, s.DeleteTestPlan(t.Context(), testingCenterActor, plan.ID), apperrors.ErrAccessDenied)
	_, err = s.TriggerTestRun(t.Context(), testingCenterActor, plan.ID, domaintest.TriggerTestRunInput{ApplicationEnvironmentID: "test-a"})
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)
	_, err = s.IngestReport(t.Context(), testingCenterActor, run.ID, domaintest.ReportIngestionInput{Format: plan.ReportFormat, Content: greenJUnit})
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)

	got, err := s.GetTestPlan(t.Context(), testingCenterActor, plan.ID)
	require.NoError(t, err)
	require.Equal(t, plan, got)
	visible, err := s.ListTestPlans(t.Context(), testingCenterActor, domaintest.TestPlanFilter{})
	require.NoError(t, err)
	require.Equal(t, []domaintest.TestPlan{plan}, visible)

	_, err = s.GetTestPlan(t.Context(), testingCenterActor, otherPlan.ID)
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)
	_, err = s.ListTestPlans(t.Context(), testingCenterActor, domaintest.TestPlanFilter{ApplicationID: otherPlan.ApplicationID})
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)
}

func TestDeliveryTestingEndpointPreview(t *testing.T) {
	t.Parallel()
	all := []domaintest.ResolvedEndpoint{
		{Name: "internal", ServiceKey: "api", Scope: "internal", URL: "https://api.svc"},
		{Name: "external", ServiceKey: "api", Scope: "external", URL: "https://app.example"},
	}
	for _, tc := range []struct {
		name, env, selector, selected string
		count                         int
		selection                     bool
		err                           error
	}{
		{name: "zero endpoints", env: "test-a"},
		{name: "one endpoint", env: "test-a", count: 1, selected: "internal"},
		{name: "multiple endpoints", env: "test-a", count: 2, selection: true},
		{name: "selector override", env: "test-a", count: 2, selector: "external", selected: "external"},
		{name: "unauthorized environment", env: "forbidden", count: 2, err: apperrors.ErrAccessDenied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service, _, _, _ := newTestingCenter()
			plan := createTestingPlan(t, service, testingPlanInput())
			source := &testingEndpointSource{endpoints: all[:tc.count]}
			service.SetEndpointSource(source)
			preview, err := service.PreviewEndpoints(t.Context(), testingCenterActor, plan.ID, tc.env, tc.selector)
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err)
				require.Empty(t, preview)
				require.Zero(t, source.calls)
				_, err := service.TriggerTestRun(t.Context(), testingCenterActor, plan.ID, domaintest.TriggerTestRunInput{ApplicationEnvironmentID: tc.env})
				require.ErrorIs(t, err, tc.err)
				require.Zero(t, source.calls)
				return
			}
			require.NoError(t, err)
			require.Len(t, preview.Endpoints, tc.count)
			require.Equal(t, tc.selection, preview.RequiresSelection)
			require.Equal(t, tc.selected, preview.SelectedEndpoint)
			require.Equal(t, "TestA", preview.InjectedEnv["SOHA_ENV_KEY"])
			if tc.selection {
				_, err := service.TriggerTestRun(t.Context(), testingCenterActor, plan.ID, domaintest.TriggerTestRunInput{ApplicationEnvironmentID: tc.env})
				require.ErrorIs(t, err, apperrors.ErrInvalidArgument)
				require.ErrorContains(t, err, "specify endpointSelector")
			}
		})
	}
}

func TestDeliveryTestingTargetProofAndGovernance(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, digest, scope, reason, decision string }{
		{"selected v2, TestA live v1", "sha256:v1", domaintest.VerdictScopeDiagnosticOnly, domaintest.InvalidationObservedVersionMismatch, "blocked"},
		{"selected v2, TestA live v2", "sha256:v2", domaintest.VerdictScopePromotionEligible, "", "allowed"},
		{"caller proof without live observer", "", domaintest.VerdictScopeDiagnosticOnly, domaintest.InvalidationStandaloneNoTargetProof, "blocked"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service, repo, catalog, execution := newTestingCenter()
			if tc.digest != "" {
				service.SetTargetProofObserver(testingProofObserver{digest: tc.digest})
			}
			plan := createTestingPlan(t, service, testingPlanInput())
			catalog.environment.FloorPolicy = &sohaapi.DeliveryFloorPolicy{RequiredTestPlanIDs: []string{plan.ID}}
			matrix, err := service.ListGovernanceMatrix(t.Context(), testingCenterActor, "app", "test-a", "", 100)
			require.NoError(t, err)
			require.Len(t, matrix, 1)
			require.Equal(t, "missing", matrix[0].RequiredPlans[0].Status)

			run := triggerTestingRun(t, service, plan)
			task := execution.tasks[run.ExecutionTaskID]
			require.NotEmpty(t, task.ID)
			require.Equal(t, "queued", run.Status)
			require.Equal(t, "test_plan", task.TaskKind)
			require.Equal(t, plan.ExecutionMode, task.ProviderKind)
			require.Equal(t, plan.RunnerLabels, task.RequiredRunnerLabels)
			require.Equal(t, run.ID, task.Payload["testRunId"])
			require.Equal(t, plan.Commands, task.Payload["commands"])
			require.Equal(t, "TestA", run.InjectedEndpointsSummary["SOHA_ENV_KEY"])

			workspacePayload, ok := task.Payload["workspace"].(map[string]any)
			require.True(t, ok)
			require.Equal(t, plan.ReportPaths, workspacePayload["artifactPaths"])
			task = completeTestingTask(t, service, execution, run, greenJUnit)
			require.NoError(t, service.SettleExecutionTaskCallback(t.Context(), task))
			completed, err := repo.GetTestRun(t.Context(), run.ID)
			require.NoError(t, err)
			require.Equal(t, domaintest.RunStatusPassed, completed.Status)
			require.Equal(t, 2, completed.PassedCases)
			require.Equal(t, tc.scope, completed.VerdictScope)
			require.Equal(t, tc.reason, completed.InvalidationReason)
			require.NotEmpty(t, completed.ReportArtifactID)
			matrix, err = service.ListGovernanceMatrix(t.Context(), testingCenterActor, "app", "test-a", "bundle-v2", 50)
			require.NoError(t, err)
			require.Len(t, matrix, 1)
			require.Equal(t, tc.decision, matrix[0].Decision)
			require.Equal(t, tc.scope, matrix[0].RequiredPlans[0].VerdictScope)
			require.Equal(t, tc.digest, matrix[0].RequiredPlans[0].ObservedDigest)
			require.Equal(t, tc.reason, matrix[0].RequiredPlans[0].InvalidationReason)
		})
	}
}

func TestDeliveryTestingRunVisibility(t *testing.T) {
	t.Parallel()
	s, repo, _, _ := newTestingCenter()
	visible := triggerTestingRun(t, s, createTestingPlan(t, s, testingPlanInput()))
	hidden := visible
	hidden.ID, hidden.ApplicationEnvironmentID = "hidden", "forbidden"
	repo.runs = append(repo.runs, hidden)
	runs, err := s.ListTestRuns(t.Context(), testingCenterActor, domaintest.TestRunFilter{})
	require.NoError(t, err)
	require.Equal(t, []domaintest.TestRun{visible}, runs)
	_, err = s.ListTestRuns(t.Context(), testingCenterActor, domaintest.TestRunFilter{ApplicationEnvironmentID: hidden.ApplicationEnvironmentID})
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)
	_, err = s.GetTestRun(t.Context(), testingCenterActor, hidden.ID)
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)
	_, _, _, err = s.PreviewReport(t.Context(), testingCenterActor, hidden.ID)
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)
	_, err = s.ListGovernanceMatrix(t.Context(), testingCenterActor, "app", hidden.ApplicationEnvironmentID, "", 50)
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)
}

func TestDeliveryTestingManualResult(t *testing.T) {
	t.Parallel()
	s, _, _, _ := newTestingCenter()
	input := testingPlanInput()
	input.TestKind, input.ExecutionMode, input.ReportFormat = domaintest.TestKindManualChecklist, domaintest.ExecutionModeManual, domaintest.ReportFormatNone
	input.ChecklistSchema = []domaintest.ChecklistItem{{Key: "login", Title: "Login", Required: true}}
	run := triggerTestingRun(t, s, createTestingPlan(t, s, input))
	require.Equal(t, domaintest.RunStatusRunning, run.Status)
	require.Empty(t, run.ExecutionTaskID)
	submission := domaintest.ManualChecklistSubmission{Passed: true}
	_, err := s.SubmitManualResult(t.Context(), testingCenterActor, run.ID, submission)
	require.ErrorIs(t, err, apperrors.ErrInvalidArgument)
	submission.ChecklistResults = []domaintest.ChecklistResult{{Key: "login", Passed: true}}
	result, err := s.SubmitManualResult(t.Context(), testingCenterActor, run.ID, submission)
	require.NoError(t, err)
	require.Equal(t, domaintest.RunStatusPassed, result.Status)
	require.Equal(t, domaintest.VerdictScopeDiagnosticOnly, result.VerdictScope)
	require.Equal(t, 1, result.PassedCases)
	require.Equal(t, testingCenterActor.UserID, result.SubmittedBy)
	require.NotNil(t, result.FinishedAt)
	_, err = s.SubmitManualResult(t.Context(), testingCenterActor, run.ID, submission)
	require.ErrorIs(t, err, apperrors.ErrConflict)
}

func TestDeliveryTestingRejectsXXE(t *testing.T) {
	t.Parallel()
	s, _, _, _ := newTestingCenter()
	run := triggerTestingRun(t, s, createTestingPlan(t, s, testingPlanInput()))
	_, err := s.IngestReport(t.Context(), testingCenterActor, run.ID, domaintest.ReportIngestionInput{
		Format:  domaintest.ReportFormatJUnitXML,
		Content: `<!DOCTYPE testsuite [<!ENTITY xxe SYSTEM "file:///nonexistent">]><testsuite><testcase name="&xxe;"/></testsuite>`,
	})
	require.ErrorIs(t, err, apperrors.ErrInvalidArgument)
	failed, err := s.GetTestRun(t.Context(), testingCenterActor, run.ID)
	require.NoError(t, err)
	require.Equal(t, domaintest.RunStatusFailed, failed.Status)
	require.Equal(t, domaintest.VerdictScopeDiagnosticOnly, failed.VerdictScope)
	require.Equal(t, domaintest.InvalidationReportParseFailed, failed.InvalidationReason)
}

func TestDeliveryTestingReportPreviewSandbox(t *testing.T) {
	t.Parallel()
	s, _, _, _ := newTestingCenter()
	input := testingPlanInput()
	input.ReportFormat = domaintest.ReportFormatHTMLFile
	run := triggerTestingRun(t, s, createTestingPlan(t, s, input))
	html := "<h1>Test report</h1>"
	_, err := s.IngestReport(t.Context(), testingCenterActor, run.ID, domaintest.ReportIngestionInput{Format: input.ReportFormat, Content: html})
	require.NoError(t, err)
	body, contentType, csp, err := s.PreviewReport(t.Context(), testingCenterActor, run.ID)
	require.NoError(t, err)
	require.Equal(t, html, string(body))
	require.Equal(t, "text/html; charset=utf-8", contentType)
	require.Contains(t, csp, "default-src 'none'; sandbox;")
	require.Contains(t, csp, "form-action 'none'")
	require.NotContains(t, csp, "allow-scripts")
	require.NotContains(t, csp, "allow-same-origin")
}

type testingReportStore struct{ uploadStore }

func (s *testingReportStore) Open(_ context.Context, _, key string) (io.ReadCloser, error) {
	if key != s.key {
		return nil, apperrors.ErrNotFound
	}
	return io.NopCloser(strings.NewReader(s.data)), nil
}

func TestDeliveryTestingUploadTicketAndReport(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _, execution := newTestingCenter()
	store := &testingReportStore{}
	s.SetObjectStorage(store)
	plan := createTestingPlan(t, s, testingPlanInput())
	run := triggerTestingRun(t, s, plan)
	task := execution.tasks[run.ExecutionTaskID]
	_, err := s.IssueUploadTicketForTask(ctx, task.ID, "wrong", "test_report", "results.xml", "application/xml", 0)
	require.ErrorIs(t, err, apperrors.ErrUnauthorized)
	ticket, err := s.IssueUploadTicketForTask(ctx, task.ID, task.CallbackToken, "test_report", "results.xml", "application/xml", 0)
	require.NoError(t, err)
	require.NotEmpty(t, ticket.UploadToken)
	_, _, err = s.CompleteUploadTicket(ctx, ticket.ID, "wrong", strings.NewReader(greenJUnit))
	require.ErrorIs(t, err, apperrors.ErrUnauthorized)
	done, artifact, err := s.CompleteUploadTicket(ctx, ticket.ID, ticket.UploadToken, strings.NewReader(greenJUnit))
	require.NoError(t, err)
	require.Equal(t, domaintest.UploadTicketStatusCompleted, done.Status)
	require.Equal(t, fmt.Sprintf("%x", sha256.Sum256([]byte(greenJUnit))), done.SHA256)
	require.Equal(t, "sha256:"+done.SHA256, artifact.Digest)
	require.Empty(t, done.UploadToken)
	_, _, err = s.CompleteUploadTicket(ctx, ticket.ID, ticket.UploadToken, strings.NewReader("replay"))
	require.ErrorIs(t, err, apperrors.ErrConflict)
	require.Equal(t, greenJUnit, store.data)

	input := domaintest.ReportIngestionInput{Format: domaintest.ReportFormatJUnitXML, UploadTicketID: done.ID}
	other := triggerTestingRun(t, s, plan)
	otherTask := execution.tasks[other.ExecutionTaskID]
	otherTask.Status = "completed"
	execution.tasks[otherTask.ID] = otherTask
	_, err = s.IngestReport(ctx, testingCenterActor, other.ID, input)
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)
	_, err = s.IngestReport(ctx, testingCenterActor, run.ID, input)
	require.ErrorIs(t, err, apperrors.ErrConflict)
	task.Status, task.AttemptCount = "completed", 1
	execution.tasks[task.ID] = task
	store.data = strings.Replace(greenJUnit, "login", "other", 1)
	_, err = s.IngestReport(ctx, testingCenterActor, run.ID, input)
	require.ErrorIs(t, err, apperrors.ErrConflict)
	store.data = greenJUnit
	result, err := s.IngestReport(ctx, testingCenterActor, run.ID, input)
	require.NoError(t, err)
	require.Equal(t, 2, result.PassedCases)
}

func TestDeliveryTestingBatchStage(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, digest, result, status string }{
		{"promotion evidence", "sha256:v2", greenJUnit, "completed"},
		{"diagnostic result", "sha256:v1", greenJUnit, "failed"},
		{"failed result", "sha256:v2", `<testsuite><testcase name="failure"><failure/></testcase></testsuite>`, "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, repo, catalog, execution := newTestingCenter()
			s.SetTargetProofObserver(testingProofObserver{digest: tc.digest})
			batch := domainworkflow.Run{ID: "workflow"}
			snapshot := domainworkflow.DeliveryTargetSnapshot{Target: domainworkflow.DeliveryTargetInput{
				ApplicationID: "app", ServiceID: "service-id", ApplicationEnvironmentID: "test-a", ReleaseBundleID: "bundle-v2",
			}}
			node := domainworkflow.NodeRun{NodeID: "test-stage"}
			empty, err := s.ExecuteBatchTestStage(t.Context(), testingCenterActor, batch, snapshot, node)
			require.NoError(t, err)
			require.Equal(t, "completed", empty.Status)
			plan := createTestingPlan(t, s, testingPlanInput())
			catalog.binding.ReleasePolicy.FloorPolicy = &sohaapi.DeliveryFloorPolicy{RequiredTestPlanIDs: []string{plan.ID}}
			waiting, err := s.ExecuteBatchTestStage(t.Context(), testingCenterActor, batch, snapshot, node)
			require.NoError(t, err)
			require.Equal(t, "waiting_execution", waiting.Status)
			replayed, err := s.ExecuteBatchTestStage(t.Context(), testingCenterActor, batch, snapshot, node)
			require.NoError(t, err)
			require.Equal(t, waiting, replayed)
			require.Len(t, execution.tasks, 1)
			run, err := repo.GetTestRunByExecutionTaskID(t.Context(), waiting.ExecutionTaskID)
			require.NoError(t, err)
			completeTestingTask(t, s, execution, run, tc.result)
			resolved, err := s.ExecuteBatchTestStage(t.Context(), testingCenterActor, batch, snapshot, waiting)
			require.NoError(t, err)
			require.Equal(t, tc.status, resolved.Status)
		})
	}
}

func completeTestingTask(t *testing.T, s *Service, execution *testingCenterExecution, run domaintest.TestRun, report string) domaindelivery.ExecutionTask {
	t.Helper()
	s.SetObjectStorage(&testingReportStore{})
	task := execution.tasks[run.ExecutionTaskID]
	ticket, err := s.IssueUploadTicketForTask(t.Context(), task.ID, task.CallbackToken, "test_report", "report.xml", "application/xml", 0)
	require.NoError(t, err)
	done, _, err := s.CompleteUploadTicket(t.Context(), ticket.ID, ticket.UploadToken, strings.NewReader(report))
	require.NoError(t, err)
	task.Status, task.AttemptCount, task.Result = "completed", 1, map[string]any{"uploadTicketId": done.ID}
	execution.tasks[task.ID] = task
	return task
}

func TestDeliveryTestingDirectContentRemainsDiagnostic(t *testing.T) {
	s, _, _, _ := newTestingCenter()
	s.SetTargetProofObserver(testingProofObserver{digest: "sha256:v2"})
	plan := createTestingPlan(t, s, testingPlanInput())
	run := triggerTestingRun(t, s, plan)
	result, err := s.IngestReport(t.Context(), testingCenterActor, run.ID, domaintest.ReportIngestionInput{
		Format: plan.ReportFormat, Content: greenJUnit, UploadTicketID: "unverified", ObservedDigests: []string{"sha256:v2"},
	})
	require.NoError(t, err)
	require.Equal(t, 2, result.PassedCases)
	require.Equal(t, domaintest.VerdictScopeDiagnosticOnly, result.VerdictScope)
	require.Equal(t, domaintest.InvalidationManualImportOnly, result.InvalidationReason)
	require.False(t, result.ObservedTargetProof.ProofComplete)
}

func TestDeliveryTestingManualNoAnswersRemainDiagnostic(t *testing.T) {
	s, _, _, _ := newTestingCenter()
	s.SetTargetProofObserver(testingProofObserver{digest: "sha256:v2"})
	input := testingPlanInput()
	input.TestKind, input.ExecutionMode, input.ReportFormat = domaintest.TestKindManualChecklist, domaintest.ExecutionModeManual, domaintest.ReportFormatNone
	run := triggerTestingRun(t, s, createTestingPlan(t, s, input))
	result, err := s.SubmitManualResult(t.Context(), testingCenterActor, run.ID, domaintest.ManualChecklistSubmission{Passed: true})
	require.NoError(t, err)
	require.Equal(t, domaintest.VerdictScopeDiagnosticOnly, result.VerdictScope)
	require.Equal(t, domaintest.InvalidationNoExecutedCases, result.InvalidationReason)
	require.Equal(t, testingCenterActor.UserID, result.SubmittedBy)
}

func TestDeliveryTestingCallbackSettlesAttemptAndWindowEvidence(t *testing.T) {
	const report = `<testsuite><testcase/><testcase><failure/></testcase><testcase><skipped/></testcase></testsuite>`
	one := 1
	for _, tc := range []struct {
		name, taskStatus, runStatus, scope, reason string
		redeploy, staleTicket, fallback            bool
	}{
		{"threshold honors tolerated failure", "completed", "passed", "promotion_eligible", "", false, false, true},
		{"deployment ABA", "completed", "passed", "diagnostic_only", "target_redeployed_during_run", true, false, false},
		{"stale upload attempt", "completed", "error", "diagnostic_only", "test_report_unverified", false, true, false},
		{"failed", "failed", "failed", "diagnostic_only", "test_execution_failed", false, false, false},
		{"canceled", "canceled", "canceled", "diagnostic_only", "test_execution_canceled", false, false, false},
		{"timeout", "callback_timeout", "error", "diagnostic_only", "test_execution_callback_timeout", false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, repo, _, execution := newTestingCenter()
			s.SetTargetProofObserver(testingProofObserver{digest: "sha256:v2"})
			planInput := testingPlanInput()
			planInput.PassThreshold = domaintest.PassThreshold{MaxFailedCases: &one, MinPassRate: 50}
			run := triggerTestingRun(t, s, createTestingPlan(t, s, planInput))
			task := completeTestingTask(t, s, execution, run, report)
			repo.ticket.ExecutionAttempt = 1
			if tc.staleTicket {
				task.AttemptCount++
			}
			if tc.fallback {
				task.Result = nil
			}
			task.Status = tc.taskStatus
			execution.tasks[task.ID] = task
			if tc.redeploy {
				execution.tasks["release"] = domaindelivery.ExecutionTask{ID: "release", ApplicationID: "app", ApplicationEnvironmentID: "test-a", TaskKind: "release", CreatedAt: time.Now().UTC()}
			}
			stale := task
			stale.AttemptCount--
			require.NoError(t, s.RecordExecutionTaskResult(t.Context(), stale))
			before, err := repo.GetTestRun(t.Context(), run.ID)
			require.NoError(t, err)
			require.Equal(t, domaintest.RunStatusQueued, before.Status)
			require.NoError(t, s.RecordExecutionTaskResult(t.Context(), task))
			got, err := repo.GetTestRun(t.Context(), run.ID)
			require.NoError(t, err)
			require.Equal(t, tc.runStatus, got.Status)
			require.Equal(t, tc.scope, got.VerdictScope)
			require.Equal(t, tc.reason, got.InvalidationReason)
			require.Equal(t, task.AttemptCount, got.ExecutionAttempt)
			require.NotNil(t, got.FinishedAt)
			require.NoError(t, s.RecordExecutionTaskResult(t.Context(), task))
			repeated, err := repo.GetTestRun(t.Context(), run.ID)
			require.NoError(t, err)
			require.Equal(t, got, repeated)
		})
	}
}

func TestDeliveryTestingBatchStageWaitsForEveryRequiredPlan(t *testing.T) {
	s, repo, catalog, execution := newTestingCenter()
	s.SetTargetProofObserver(testingProofObserver{digest: "sha256:v2"})
	auto := createTestingPlan(t, s, testingPlanInput())
	input := testingPlanInput()
	input.Key, input.TestKind, input.ExecutionMode, input.ReportFormat = "review", domaintest.TestKindManualChecklist, domaintest.ExecutionModeManual, domaintest.ReportFormatNone
	input.ChecklistSchema = []domaintest.ChecklistItem{{Key: "health", Required: true}}
	manual := createTestingPlan(t, s, input)
	catalog.environment.FloorPolicy = &sohaapi.DeliveryFloorPolicy{RequiredTestPlanKeys: []string{auto.Key}}
	catalog.binding.ReleasePolicy.FloorPolicy = &sohaapi.DeliveryFloorPolicy{RequiredTestPlanIDs: []string{manual.ID}}
	batch := domainworkflow.Run{ID: "workflow"}
	node := domainworkflow.NodeRun{NodeID: "test-stage"}
	snapshot := domainworkflow.DeliveryTargetSnapshot{Target: domainworkflow.DeliveryTargetInput{
		ApplicationID: "app", ApplicationEnvironmentID: "test-a", ReleaseBundleID: "bundle-v2",
	}}
	waiting, err := s.ExecuteBatchTestStage(t.Context(), testingCenterActor, batch, snapshot, node)
	require.NoError(t, err)
	require.Equal(t, "waiting_execution", waiting.Status)
	capability := domainworkflow.NodeExecution{RunID: batch.ID, NodeID: node.NodeID, Attempt: 1}
	automaticRun, err := repo.GetTestRun(t.Context(), capability.ResourceID("test-run/"+auto.ID))
	require.NoError(t, err)
	task := completeTestingTask(t, s, execution, automaticRun, greenJUnit)
	require.NoError(t, s.SettleExecutionTaskCallback(t.Context(), task))
	waiting, err = s.ExecuteBatchTestStage(t.Context(), testingCenterActor, batch, snapshot, waiting)
	require.NoError(t, err)
	require.Equal(t, "waiting_execution", waiting.Status)
	_, err = s.SubmitManualResult(t.Context(), testingCenterActor, capability.ResourceID("test-run/"+manual.ID), domaintest.ManualChecklistSubmission{
		Passed: true, ChecklistResults: []domaintest.ChecklistResult{{Key: "health", Passed: true}},
	})
	require.NoError(t, err)
	finished, err := s.ExecuteBatchTestStage(t.Context(), testingCenterActor, batch, snapshot, waiting)
	require.NoError(t, err)
	require.Equal(t, "completed", finished.Status)
	require.Len(t, repo.runs, 2)
}

func TestDeliveryTestingMatrixSharesReadOnlyGateAndSourceLineage(t *testing.T) {
	s, repo, catalog, execution := newTestingCenter()
	audit := &testingCenterAudit{}
	s.SetRecorders(audit, nil)
	plan := createTestingPlan(t, s, testingPlanInput())
	execution.sourceBundle = domaindelivery.ReleaseBundle{ID: "source-bundle", ApplicationID: "app", ApplicationEnvironmentID: "test-b", ArtifactDigest: "sha256:v2", Status: "completed"}
	execution.bundle.Metadata = map[string]any{"sourceReleaseBundleId": execution.sourceBundle.ID}
	repo.runs = append(repo.runs, domaintest.TestRun{ID: "source-run", ApplicationID: "app", ApplicationEnvironmentID: "test-b", ReleaseBundleID: execution.sourceBundle.ID,
		TestPlanID: plan.ID, Status: "passed", VerdictScope: "promotion_eligible", TotalCases: 1, PassedCases: 1, BundleArtifactDigest: "sha256:v2",
		ObservedTargetProof: domaintest.ObservedTargetProof{ObservedDigest: "sha256:v2", ProofComplete: true}})
	floor := &sohaapi.DeliveryFloorPolicy{RequiredTestPlanKeys: []string{plan.Key}}
	catalog.environment.FloorPolicy = floor
	audit.records = nil
	list := func() domaintest.GovernanceMatrixEntry {
		entries, err := s.ListGovernanceMatrix(t.Context(), testingCenterActor, "app", "test-a", execution.bundle.ID, 1)
		require.NoError(t, err)
		require.Len(t, entries, 1)
		require.Empty(t, audit.records)
		return entries[0]
	}
	require.Equal(t, "blocked", list().Decision)
	floor.AllowedTestSourceEnvIDs = []string{"test-b"}
	entry := list()
	require.Equal(t, "allowed", entry.Decision)
	require.Equal(t, []string{"test-a", "test-b"}, entry.SourceEnvironmentIDs)
	require.Equal(t, "source-run", entry.RequiredPlans[0].LatestRunID)
	floor.RequireApproval, floor.RequirePreflight, floor.RequireSignedBundle = true, true, true
	entry = list()
	require.Equal(t, "blocked", entry.Decision)
	require.True(t, entry.RequiresApproval)
	require.True(t, entry.RequirePreflight)
	require.True(t, entry.RequireSignedBundle)
	require.Equal(t, "unavailable", entry.SignatureStatus)
	require.Len(t, entry.Reasons, 3)
	floor.RequireApproval, floor.RequirePreflight, floor.RequireSignedBundle = false, false, false
	floor.RequiredTestPlanKeys = append(floor.RequiredTestPlanKeys, "missing")
	require.Contains(t, strings.Join(list().Reasons, " "), "missing")
}

type testingMatrixSigningKey struct{ key domaindelivery.SigningKey }

func (k testingMatrixSigningKey) GetSigningKeyByKeyID(context.Context, string) (domaindelivery.SigningKey, error) {
	return k.key, nil
}

func TestDeliveryTestingMatrixShowsCryptographicSignatureStatus(t *testing.T) {
	s, _, catalog, execution := newTestingCenter()
	catalog.environment.FloorPolicy = &sohaapi.DeliveryFloorPolicy{RequireSignedBundle: true}
	bundle := &execution.bundle
	bundle.ArtifactDigest = "sha256:" + strings.Repeat("a", 64)
	pub, priv, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	der, err := x509.MarshalPKIXPublicKey(pub)
	require.NoError(t, err)
	key := domaindelivery.SigningKey{Enabled: true, PublicKeyPEM: string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))}
	govService, ok := s.governance.(*deliverygovernance.Service)
	require.True(t, ok)
	govService.SetSigningKeyReader(testingMatrixSigningKey{key})
	assertStatus := func(status, decision string) {
		t.Helper()
		entries, err := s.ListGovernanceMatrix(t.Context(), testingCenterActor, "app", "test-a", bundle.ID, 1)
		require.NoError(t, err)
		require.Len(t, entries, 1)
		require.Equal(t, status, entries[0].SignatureStatus)
		require.Equal(t, decision, entries[0].Decision)
	}
	assertStatus("unsigned", "blocked")
	bundle.SignatureKeyID = "key"
	bundle.SignaturePayload = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, domaindelivery.CanonicalBundleSigningPayload(bundle.ApplicationID, bundle.ArtifactDigest)))
	assertStatus("verified", "allowed")
	bundle.ArtifactDigest = "sha256:" + strings.Repeat("b", 64)
	assertStatus("invalid", "blocked")
	s.SetGovernanceEvaluator(nil)
	assertStatus("unavailable", "blocked")
}
