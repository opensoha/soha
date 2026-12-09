package deliverytest

import (
	"context"
	"io"

	"github.com/opensoha/soha/internal/application/deliverygovernance"

	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domaintest "github.com/opensoha/soha/internal/domain/deliverytest"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
)

type Repository interface {
	ListTestPlans(context.Context, domaintest.TestPlanFilter) ([]domaintest.TestPlan, error)
	GetTestPlan(context.Context, string) (domaintest.TestPlan, error)
	CreateTestPlan(context.Context, domaintest.TestPlan) (domaintest.TestPlan, error)
	UpdateTestPlan(context.Context, domaintest.TestPlan, int) (domaintest.TestPlan, error)
	DeleteTestPlan(context.Context, string) error

	ListTestRuns(context.Context, domaintest.TestRunFilter) ([]domaintest.TestRun, error)
	GetTestRun(context.Context, string) (domaintest.TestRun, error)
	GetTestRunByExecutionTaskID(context.Context, string) (domaintest.TestRun, error)
	CreateTestRun(context.Context, domaintest.TestRun) (domaintest.TestRun, error)
	UpdateTestRun(context.Context, domaintest.TestRun) (domaintest.TestRun, error)

	CreateUploadTicket(context.Context, domaintest.ArtifactUploadTicket) (domaintest.ArtifactUploadTicket, error)
	GetUploadTicket(context.Context, string) (domaintest.ArtifactUploadTicket, error)
	CompleteUploadTicket(context.Context, domaintest.ArtifactUploadTicket) (domaintest.ArtifactUploadTicket, error)
}

type CatalogReader interface {
	GetApplicationEnvironment(context.Context, domainidentity.Principal, string) (domaincatalog.ApplicationEnvironment, error)
	ListApplicationEnvironments(context.Context, domainidentity.Principal, string) ([]domaincatalog.ApplicationEnvironment, error)
	GetEnvironment(context.Context, domainidentity.Principal, string) (domaincatalog.Environment, error)
}

type ExecutionReader interface {
	GetReleaseBundle(context.Context, string) (domaindelivery.ReleaseBundle, error)
	ListReleaseBundles(context.Context, domaindelivery.ReleaseBundleFilter) ([]domaindelivery.ReleaseBundle, error)
	GetExecutionTask(context.Context, string) (domaindelivery.ExecutionTask, error)
	CreateExecutionTask(context.Context, domaindelivery.ExecutionTask) (domaindelivery.ExecutionTask, error)
	UpsertExecutionArtifact(context.Context, domaindelivery.ExecutionArtifact) (domaindelivery.ExecutionArtifact, error)
	ListExecutionArtifacts(context.Context, string) ([]domaindelivery.ExecutionArtifact, error)
}

type GovernanceReadOnlyEvaluator interface {
	EvaluateReadOnly(context.Context, deliverygovernance.Request) (deliverygovernance.Decision, error)
	ResolveTestPlanIDsByKeys(context.Context, string, []string) ([]string, []string, error)
}

type targetChangeReader interface {
	ListExecutionTasks(context.Context, domaindelivery.ExecutionTaskFilter) ([]domaindelivery.ExecutionTask, error)
}

type targetReferenceChangeReader interface {
	List(context.Context, domainaudit.Filter) ([]domainaudit.Entry, error)
}

type testRunPrincipalReader interface {
	ResolveTestRunPrincipal(context.Context, string, string) (domainidentity.Principal, error)
}

type TargetProofObserver interface {
	ObserveTargetSnapshots(context.Context, domainidentity.Principal, domaincatalog.ApplicationEnvironment, string) ([]domaintest.TargetProofSnapshot, error)
}

type EndpointSource interface {
	ResolveServiceEndpoints(context.Context, domainidentity.Principal, domaincatalog.ApplicationEnvironment, string) ([]domaintest.ResolvedEndpoint, []string, error)
}

type ObjectStorage interface {
	Put(ctx context.Context, integrationID, key string, content io.Reader) (int64, string, error)
	Open(ctx context.Context, integrationID, key string) (io.ReadCloser, error)
}

type ParsedReport struct {
	Format         string
	TotalCases     int
	PassedCases    int
	FailedCases    int
	SkippedCases   int
	DurationMs     int64
	FailureSamples []domaintest.FailureSample
	PreviewHTML    string
	ContentType    string
}
