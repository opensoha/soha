package delivery

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	deliverygovernance "github.com/opensoha/soha/internal/application/deliverygovernance"
	domainapp "github.com/opensoha/soha/internal/domain/application"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domainbuild "github.com/opensoha/soha/internal/domain/build"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainmanifest "github.com/opensoha/soha/internal/domain/manifest"
	domainoperation "github.com/opensoha/soha/internal/domain/operation"
	domainrelease "github.com/opensoha/soha/internal/domain/release"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	domainworkflow "github.com/opensoha/soha/internal/domain/workflow"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/operationentry"
	"github.com/opensoha/soha/internal/platform/requestctx"
)

type ApplicationReader interface {
	List(context.Context, domainidentity.Principal, domainapp.Filter) ([]domainapp.App, error)
	Get(context.Context, domainidentity.Principal, string) (domainapp.App, error)
	Create(context.Context, domainidentity.Principal, domainapp.UpsertInput) (domainapp.App, error)
	Update(context.Context, domainidentity.Principal, string, domainapp.UpsertInput) (domainapp.App, error)
	ListServices(context.Context, domainidentity.Principal, string) ([]domainapp.Service, error)
	ListServiceIdentities(context.Context, domainidentity.Principal, string) ([]domainapp.ServiceIdentity, error)
	GetService(context.Context, domainidentity.Principal, string, string) (domainapp.Service, error)
	CreateService(context.Context, domainidentity.Principal, string, domainapp.ServiceInput) (domainapp.Service, error)
	UpdateService(context.Context, domainidentity.Principal, string, string, domainapp.ServiceInput) (domainapp.Service, error)
}

type CatalogReader interface {
	ListEnvironmentNavigation(context.Context, domainidentity.Principal, string) ([]domaincatalog.EnvironmentNavigationRow, error)
	ListEnvironments(context.Context, domainidentity.Principal) ([]domaincatalog.Environment, error)
	GetEnvironment(context.Context, domainidentity.Principal, string) (domaincatalog.Environment, error)
	ListApplicationEnvironments(context.Context, domainidentity.Principal) ([]domaincatalog.ApplicationEnvironment, error)
	ListApplicationEnvironmentsByApplication(context.Context, domainidentity.Principal, string) ([]domaincatalog.ApplicationEnvironment, error)
	GetApplicationEnvironment(context.Context, domainidentity.Principal, string) (domaincatalog.ApplicationEnvironment, error)
	AuthorizeApplicationEnvironmentPermission(context.Context, domainidentity.Principal, string, string) (domaincatalog.ApplicationEnvironment, error)
	CreateApplicationEnvironment(context.Context, domainidentity.Principal, domaincatalog.ApplicationEnvironmentInput) (domaincatalog.ApplicationEnvironment, error)
	UpdateApplicationEnvironment(context.Context, domainidentity.Principal, string, domaincatalog.ApplicationEnvironmentInput) (domaincatalog.ApplicationEnvironment, error)
}

type ManifestPackageWriter interface {
	List(context.Context, domainidentity.Principal, domainmanifest.Filter) (domainmanifest.Page, error)
	Create(context.Context, domainidentity.Principal, domainmanifest.Input) (domainmanifest.Package, error)
}

type BuildReader interface {
	List(context.Context, domainidentity.Principal, domainbuild.Filter) ([]domainbuild.Record, error)
	Get(context.Context, domainidentity.Principal, string) (domainbuild.Record, error)
	Trigger(context.Context, domainidentity.Principal, domainbuild.TriggerInput) (domainbuild.Record, error)
}

type WorkflowReader interface {
	List(context.Context, domainidentity.Principal, string, string, int) ([]domainworkflow.Run, error)
	Get(context.Context, domainidentity.Principal, string) (domainworkflow.Run, error)
	Trigger(context.Context, domainidentity.Principal, domainworkflow.Input) (domainworkflow.Run, error)
	TriggerValidation(context.Context, domainidentity.Principal, domainworkflow.Input) (domainworkflow.Run, error)
	TriggerRollback(context.Context, domainidentity.Principal, domainworkflow.Input) (domainworkflow.Run, error)
}

type ReleaseReader interface {
	List(context.Context, domainidentity.Principal, domainrelease.Filter) ([]domainrelease.Record, error)
	Get(context.Context, domainidentity.Principal, string) (domainrelease.Record, error)
	Trigger(context.Context, domainidentity.Principal, domainrelease.TriggerInput) (domainrelease.Record, error)
}

type ExecutionController interface {
	ClaimExecutionTask(context.Context, []string, string, string) (domaindelivery.ExecutionTask, error)
	GetExecutionTask(context.Context, domainidentity.Principal, string) (domaindelivery.ExecutionTask, error)
	ListExecutionArtifacts(context.Context, domainidentity.Principal, string) ([]domaindelivery.ExecutionArtifact, error)
	ListReleaseBundleArtifacts(context.Context, domainidentity.Principal, string) ([]domaindelivery.ExecutionArtifact, error)
	RecordCallback(context.Context, domaindelivery.ExecutionCallbackInput) (domaindelivery.ExecutionTask, error)
	CancelExecutionTask(context.Context, string, domaindelivery.ExecutionTaskActionInput) (domaindelivery.ExecutionTask, error)
	RetryExecutionTask(context.Context, string, domaindelivery.ExecutionTaskActionInput) (domaindelivery.ExecutionTask, error)
}

type TargetReader interface {
	ListPods(context.Context, domainidentity.Principal, string, string) ([]domainresource.PodView, error)
	ListDeployments(context.Context, domainidentity.Principal, string, string) ([]domainresource.DeploymentView, error)
	GetDeploymentDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.DeploymentDetailView, error)
	ListServices(context.Context, domainidentity.Principal, string, string) ([]domainresource.ServiceView, error)
	ListIngresses(context.Context, domainidentity.Principal, string, string) ([]domainresource.IngressView, error)
}

type KubernetesImportTargetReader interface {
	ListDeployments(context.Context, domainidentity.Principal, string, string) ([]domainresource.DeploymentView, error)
	GetDeploymentDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.DeploymentDetailView, error)
	ListStatefulSets(context.Context, domainidentity.Principal, string, string) ([]domainresource.StatefulSetView, error)
	ListDaemonSets(context.Context, domainidentity.Principal, string, string) ([]domainresource.DaemonSetView, error)
	ListServices(context.Context, domainidentity.Principal, string, string) ([]domainresource.ServiceView, error)
	ListIngresses(context.Context, domainidentity.Principal, string, string) ([]domainresource.IngressView, error)
	ListHorizontalPodAutoscalers(context.Context, domainidentity.Principal, string, string) ([]domainresource.HorizontalPodAutoscalerView, error)
}

type HelmImportTargetReader interface {
	ListHelmReleases(context.Context, domainidentity.Principal, string, string) ([]domainresource.HelmReleaseView, error)
}

type KubernetesImportSourceReader interface {
	GetImportSource(context.Context, domainidentity.Principal, string, string, string, string, string) (domainresource.ResourceSourceSnapshot, error)
	AuthorizeImportManagement(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, workloadKind, name string) error
}

type KubernetesImportExtendedReader interface {
	ListJobs(context.Context, domainidentity.Principal, string, string) ([]domainresource.JobView, error)
	ListCronJobs(context.Context, domainidentity.Principal, string, string) ([]domainresource.CronJobView, error)
	ListCRDResources(context.Context, domainidentity.Principal, string, string, string) ([]domainresource.CustomResourceView, error)
}

type KubernetesImportRepository interface {
	ResolveImportDestination(context.Context, string, string) (domaindelivery.ImportDestination, error)
	ImportKubernetesServices(context.Context, domaindelivery.KubernetesServiceImportInput) (domaindelivery.KubernetesServiceImportResult, error)
	ImportHelmReleases(context.Context, domaindelivery.HelmReleaseImportInput) (domaindelivery.HelmReleaseImportResult, error)
}

type AuditRecorder interface {
	Record(context.Context, domainaudit.Entry) error
}

type LogRuntime interface {
	QueryClusterLogs(context.Context, domainidentity.Principal, string, domainresource.LogQuery) (domainresource.LogPage, error)
	AuthorizeClusterLogs(context.Context, domainidentity.Principal, string, domainresource.LogQuery, bool) error
	StreamClusterLogs(context.Context, domainidentity.Principal, string, domainresource.LogQuery, func(domainresource.LogStreamEvent) error) error
}

type LogStreamTicketIssuer interface {
	IssueStreamTicket(context.Context, domainidentity.Principal, domainidentity.AccessContext, domainidentity.StreamTicketRequest) (domainidentity.StreamTicket, error)
}

type OperationRecorder interface {
	Record(context.Context, domainoperation.Entry) error
}

type TestPlanKeyResolver interface {
	ResolveTestPlanIDsByKeys(context.Context, string, []string) (resolvedIDs []string, missingKeys []string, err error)
}

type Service struct {
	executionPrincipals ExecutionPrincipalReader
	templateUpdates     TemplateUpdates
	applications        ApplicationReader
	catalog             CatalogReader
	builds              BuildReader
	workflows           WorkflowReader
	releases            ReleaseReader
	repository          domaindelivery.Repository
	importRepository    KubernetesImportRepository
	execution           ExecutionController
	targets             TargetReader
	importTargets       KubernetesImportTargetReader
	helmImportTargets   HelmImportTargetReader
	permissions         *appaccess.PermissionResolver
	audit               AuditRecorder
	operations          OperationRecorder
	governance          *deliverygovernance.Service
	testPlanKeys        TestPlanKeyResolver
	artifactStorage     ArtifactObjectReader
	testRunTraceReader  TestRunTraceReader
	logs                LogRuntime
	logTickets          LogStreamTicketIssuer
	manifestPackages    ManifestPackageWriter
	manifestDelivery    ManifestDelivery
	referenceManifests  ServiceReferenceManifestConfigurationReader
	docker              DockerDelivery
	dockerRuntime       DockerComposeRuntimeReader
	channelSoftware     ChannelSoftwarePublisher
	channelObjectStore  ChannelObjectWriter
	channelAppHosting   ChannelAppHostingPublisher
	channelSecrets      ChannelSecretResolver
	channelHTTPClient   ChannelHTTPClientFactory
	vmGateway           VMHostExecutionGateway
	vmRunners           VMRunnerIdentityReader
	notifier            DeliveryNotifier
	helm                HelmDeliveryDependencies
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func New(applications ApplicationReader, catalog CatalogReader, builds BuildReader, workflows WorkflowReader, releases ReleaseReader, repository domaindelivery.Repository, execution ExecutionController, targets TargetReader, permissions *appaccess.PermissionResolver) *Service {
	service := &Service{
		applications: applications,
		catalog:      catalog,
		builds:       builds,
		workflows:    workflows,
		releases:     releases,
		repository:   repository,
		execution:    execution,
		targets:      targets,
		permissions:  permissions,
	}
	service.importTargets, _ = targets.(KubernetesImportTargetReader)
	service.helmImportTargets, _ = targets.(HelmImportTargetReader)
	service.importRepository, _ = repository.(KubernetesImportRepository)
	return service
}

func (s *Service) SetRecorders(audit AuditRecorder, operations OperationRecorder) {
	s.audit = audit
	s.operations = operations
}

func (s *Service) SetManifestPackages(writer ManifestPackageWriter) {
	s.manifestPackages = writer
}

func (s *Service) SetManifestDelivery(runtime ManifestDelivery) {
	s.manifestDelivery = runtime
}

func (s *Service) SetGovernance(service *deliverygovernance.Service) {
	s.governance = service
}

func (s *Service) SetTestPlanKeyResolver(resolver TestPlanKeyResolver) {
	s.testPlanKeys = resolver
}

func (s *Service) SetLogRuntime(logs LogRuntime, tickets LogStreamTicketIssuer) {
	s.logs = logs
	s.logTickets = tickets
}

func (s *Service) GetApplicationDetail(ctx context.Context, principal domainidentity.Principal, applicationID string) (domaindelivery.ApplicationDetail, error) {
	app, err := s.applications.Get(ctx, principal, strings.TrimSpace(applicationID))
	if err != nil {
		return domaindelivery.ApplicationDetail{}, err
	}
	bindings, environments, bundles, tasks, builds, workflows, releases, err := s.loadDeliveryContext(ctx, principal, app.ID)
	if err != nil {
		return domaindelivery.ApplicationDetail{}, err
	}
	envByID := make(map[string]domaincatalog.Environment, len(environments))
	for _, item := range environments {
		envByID[item.ID] = item
	}
	items := make([]domaindelivery.ApplicationBindingSummary, 0)
	for _, binding := range bindings {
		if binding.ApplicationID != app.ID {
			continue
		}
		environment := envByID[binding.EnvironmentID]
		items = append(items, domaindelivery.ApplicationBindingSummary{
			ApplicationEnvironmentID: binding.ID,
			EnvironmentID:            binding.EnvironmentID,
			EnvironmentName:          environment.Name,
			EnvironmentKey:           binding.EnvironmentKey,
			ActionKind:               actionKindForBinding(binding, environment),
			RequiresApproval:         requiresApproval(binding, environment),
			WorkflowTemplateID:       binding.WorkflowTemplateID,
			WorkflowTemplateName:     workflowTemplateName(binding),
			WorkflowTemplate:         binding.WorkflowTemplate,
			TargetCount:              len(binding.Targets),
			Targets:                  binding.Targets,
			BuildSourceID:            binding.BuildPolicy.SourceID,
			BuildSource:              resolveBuildSource(app, binding.BuildPolicy.SourceID),
			BuildPolicy:              binding.BuildPolicy,
			LatestBundle:             latestBundleForBinding(binding, bundles),
			LatestExecutionTask:      latestExecutionTaskForBinding(binding, tasks),
			LatestBuild:              latestBuildForBinding(binding, builds),
			LatestWorkflow:           latestWorkflowForBinding(binding, workflows),
			LatestRelease:            latestReleaseForBinding(binding, releases),
		})
	}
	return domaindelivery.ApplicationDetail{
		Application:         app,
		Bindings:            items,
		LatestBundle:        latestBundleForApplication(app.ID, bundles),
		LatestExecutionTask: latestExecutionTaskForApplication(app.ID, tasks),
		LatestBuild:         latestBuildForApplication(app.ID, builds),
		LatestWorkflow:      latestWorkflowForApplication(app.ID, workflows),
		LatestRelease:       latestReleaseForApplication(app.ID, releases),
	}, nil
}

func (s *Service) GetApplicationRuntimeDetail(ctx context.Context, principal domainidentity.Principal, applicationID string) (domaindelivery.ApplicationRuntimeDetail, error) {
	app, err := s.applications.Get(ctx, principal, strings.TrimSpace(applicationID))
	if err != nil {
		return domaindelivery.ApplicationRuntimeDetail{}, err
	}
	bindings, environments, bundles, tasks, builds, workflows, releases, err := s.loadDeliveryContext(ctx, principal, app.ID)
	if err != nil {
		return domaindelivery.ApplicationRuntimeDetail{}, err
	}
	envByID := make(map[string]domaincatalog.Environment, len(environments))
	for _, item := range environments {
		envByID[item.ID] = item
	}
	applicationBindings := make([]domaincatalog.ApplicationEnvironment, 0, len(bindings))
	for _, binding := range bindings {
		if binding.ApplicationID == app.ID {
			applicationBindings = append(applicationBindings, binding)
		}
	}
	items := make([]domaindelivery.ApplicationRuntimeEnvironment, len(applicationBindings))
	errs := make([]error, len(applicationBindings))
	var group sync.WaitGroup
	for index, binding := range applicationBindings {
		group.Go(func() {
			environment := envByID[binding.EnvironmentID]
			runtimeBinding, manifestDeployments, workloadsErr := s.manifestRuntimeBinding(ctx, principal, binding)
			var workloads []domaindelivery.ApplicationRuntimeWorkload
			if workloadsErr == nil {
				workloads, workloadsErr = s.listRuntimeWorkloadsForBinding(ctx, principal, app, runtimeBinding, bundles, tasks, builds, workflows, releases)
			}
			if workloadsErr != nil && !isRuntimeObservationFailure(workloadsErr) {
				errs[index] = workloadsErr
				return
			}
			status := runtimeEnvironmentAvailable
			if workloadsErr != nil {
				status = runtimeEnvironmentUnavailable
			}
			items[index] = domaindelivery.ApplicationRuntimeEnvironment{
				ApplicationEnvironmentID: binding.ID,
				EnvironmentID:            binding.EnvironmentID,
				EnvironmentName:          environment.Name,
				EnvironmentKey:           binding.EnvironmentKey,
				Status:                   status,
				ActionKind:               actionKindForBinding(binding, environment),
				RequiresApproval:         requiresApproval(binding, environment),
				ResourceSelector:         binding.ResourceSelector,
				Targets:                  binding.Targets,
				Workloads:                workloads,
				ManifestDeployments:      manifestDeployments,
			}
		})
	}
	group.Wait()
	for _, itemErr := range errs {
		if itemErr != nil {
			return domaindelivery.ApplicationRuntimeDetail{}, itemErr
		}
	}
	detail := domaindelivery.ApplicationRuntimeDetail{
		Application:  app,
		Environments: items,
	}
	if err := s.enrichApplicationRuntimeDetail(ctx, principal, &detail, bundles, tasks); err != nil {
		return domaindelivery.ApplicationRuntimeDetail{}, err
	}
	return detail, nil
}

func isRuntimeObservationFailure(err error) bool {
	return errors.Is(err, apperrors.ErrClusterUnready) ||
		errors.Is(err, apperrors.ErrServiceUnavailable) ||
		errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, apperrors.ErrAccessDenied) ||
		errors.Is(err, apperrors.ErrUnauthorized)
}

func (s *Service) GetApplicationEnvironmentDetail(ctx context.Context, principal domainidentity.Principal, bindingID string) (domaindelivery.ApplicationEnvironmentDetail, error) {
	binding, err := s.catalog.GetApplicationEnvironment(ctx, principal, strings.TrimSpace(bindingID))
	if err != nil {
		return domaindelivery.ApplicationEnvironmentDetail{}, err
	}
	app, err := s.applications.Get(ctx, principal, binding.ApplicationID)
	if err != nil {
		return domaindelivery.ApplicationEnvironmentDetail{}, err
	}
	_, environments, bundles, tasks, builds, workflows, releases, err := s.loadDeliveryContext(ctx, principal, app.ID)
	if err != nil {
		return domaindelivery.ApplicationEnvironmentDetail{}, err
	}
	var environment *domaincatalog.Environment
	for _, item := range environments {
		if item.ID == binding.EnvironmentID {
			copyItem := item
			environment = &copyItem
			break
		}
	}
	return domaindelivery.ApplicationEnvironmentDetail{
		Binding:             binding,
		Application:         app,
		Environment:         environment,
		ActionKind:          actionKindForBinding(binding, derefEnvironment(environment)),
		RequiresApproval:    requiresApproval(binding, derefEnvironment(environment)),
		BuildSource:         resolveBuildSource(app, binding.BuildPolicy.SourceID),
		LatestBundle:        latestBundleForBinding(binding, bundles),
		LatestExecutionTask: latestExecutionTaskForBinding(binding, tasks),
		LatestBuild:         latestBuildForBinding(binding, builds),
		LatestWorkflow:      latestWorkflowForBinding(binding, workflows),
		LatestRelease:       latestReleaseForBinding(binding, releases),
	}, nil
}

func (s *Service) ListReleaseBoard(ctx context.Context, principal domainidentity.Principal, filter domaindelivery.ReleaseBoardFilter) ([]domaindelivery.ReleaseBoardEntry, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryReleaseBoardView); err != nil {
		return nil, err
	}
	apps, err := s.applications.List(ctx, principal, domainapp.Filter{Limit: 200})
	if err != nil {
		return nil, err
	}
	bindings, err := s.catalog.ListApplicationEnvironments(ctx, principal)
	if err != nil {
		return nil, err
	}
	environments, err := s.catalog.ListEnvironments(ctx, principal)
	if err != nil {
		return nil, err
	}
	envByID := make(map[string]domaincatalog.Environment, len(environments))
	for _, item := range environments {
		envByID[item.ID] = item
	}
	bindingByID := releaseBoardBindingByID(bindings)
	bindings, appByID := filterReleaseBoardBindings(bindings, apps, filter)
	applicationIDs := releaseBoardApplicationIDs(bindings)
	bundles := s.releaseBoardBundles(ctx, applicationIDs)
	tasks := domaindelivery.PublicExecutionTasks(domaindelivery.WithOperationStates(s.releaseBoardTasks(ctx, applicationIDs), time.Now().UTC()))
	builds := s.releaseBoardBuilds(ctx, principal, appByID, applicationIDs)
	workflows := s.releaseBoardWorkflows(ctx, principal, appByID, bindingByID, applicationIDs)
	releases := s.releaseBoardReleases(ctx, principal, appByID, applicationIDs)
	items := make([]domaindelivery.ReleaseBoardEntry, 0, len(bindings))
	for _, binding := range bindings {
		app, ok := appByID[binding.ApplicationID]
		if !ok {
			continue
		}
		environment := envByID[binding.EnvironmentID]
		items = append(items, domaindelivery.ReleaseBoardEntry{
			ApplicationEnvironmentID: binding.ID,
			ApplicationID:            app.ID,
			ApplicationName:          app.Name,
			BusinessLineID:           binding.BusinessLineID,
			EnvironmentID:            binding.EnvironmentID,
			EnvironmentName:          environment.Name,
			EnvironmentKey:           binding.EnvironmentKey,
			ActionKind:               actionKindForBinding(binding, environment),
			RequiresApproval:         requiresApproval(binding, environment),
			WorkflowTemplateID:       binding.WorkflowTemplateID,
			WorkflowTemplateName:     workflowTemplateName(binding),
			BuildSourceID:            binding.BuildPolicy.SourceID,
			BuildSource:              resolveBuildSource(app, binding.BuildPolicy.SourceID),
			BuildPolicy:              binding.BuildPolicy,
			LatestBundle:             latestBundleForBinding(binding, bundles),
			LatestExecutionTask:      latestExecutionTaskForBinding(binding, tasks),
			Targets:                  binding.Targets,
			LatestBuild:              latestBuildForBinding(binding, builds),
			LatestWorkflow:           latestWorkflowForBinding(binding, workflows),
			LatestRelease:            latestReleaseForBinding(binding, releases),
		})
	}
	if filter.Limit > 0 && len(items) > filter.Limit {
		items = items[:filter.Limit]
	}
	return items, nil
}

func filterReleaseBoardBindings(bindings []domaincatalog.ApplicationEnvironment, apps []domainapp.App, filter domaindelivery.ReleaseBoardFilter) ([]domaincatalog.ApplicationEnvironment, map[string]domainapp.App) {
	appByID := make(map[string]domainapp.App, len(apps))
	for _, item := range apps {
		appByID[item.ID] = item
	}
	applicationID := strings.TrimSpace(filter.ApplicationID)
	environmentID := strings.TrimSpace(filter.EnvironmentID)
	filtered := make([]domaincatalog.ApplicationEnvironment, 0, len(bindings))
	for _, binding := range bindings {
		if _, ok := appByID[binding.ApplicationID]; !ok {
			continue
		}
		if applicationID != "" && binding.ApplicationID != applicationID {
			continue
		}
		if environmentID != "" && binding.EnvironmentID != environmentID && binding.ID != environmentID {
			continue
		}
		filtered = append(filtered, binding)
	}
	return filtered, appByID
}

func releaseBoardBindingByID(bindings []domaincatalog.ApplicationEnvironment) map[string]domaincatalog.ApplicationEnvironment {
	byID := make(map[string]domaincatalog.ApplicationEnvironment, len(bindings))
	for _, binding := range bindings {
		byID[binding.ID] = binding
	}
	return byID
}

func releaseBoardApplicationIDs(bindings []domaincatalog.ApplicationEnvironment) []string {
	seen := make(map[string]struct{}, len(bindings))
	ids := make([]string, 0, len(bindings))
	for _, binding := range bindings {
		if binding.ApplicationID == "" {
			continue
		}
		if _, ok := seen[binding.ApplicationID]; ok {
			continue
		}
		seen[binding.ApplicationID] = struct{}{}
		ids = append(ids, binding.ApplicationID)
	}
	return ids
}

func (s *Service) releaseBoardBundles(ctx context.Context, applicationIDs []string) []domaindelivery.ReleaseBundle {
	if len(applicationIDs) == 0 {
		return nil
	}
	if reader, ok := s.repository.(interface {
		ListLatestReleaseBundlesForApplications(context.Context, []string) ([]domaindelivery.ReleaseBundle, error)
	}); ok {
		items, _ := reader.ListLatestReleaseBundlesForApplications(ctx, applicationIDs)
		return items
	}
	items := make([]domaindelivery.ReleaseBundle, 0, len(applicationIDs))
	for _, applicationID := range applicationIDs {
		rows, _ := s.repository.ListReleaseBundles(ctx, domaindelivery.ReleaseBundleFilter{ApplicationID: applicationID, Limit: 20})
		items = append(items, rows...)
	}
	return items
}

func (s *Service) releaseBoardTasks(ctx context.Context, applicationIDs []string) []domaindelivery.ExecutionTask {
	if len(applicationIDs) == 0 {
		return nil
	}
	if reader, ok := s.repository.(interface {
		ListLatestExecutionTasksForApplications(context.Context, []string) ([]domaindelivery.ExecutionTask, error)
	}); ok {
		items, _ := reader.ListLatestExecutionTasksForApplications(ctx, applicationIDs)
		return items
	}
	items := make([]domaindelivery.ExecutionTask, 0, len(applicationIDs))
	for _, applicationID := range applicationIDs {
		rows, _ := s.repository.ListExecutionTasks(ctx, domaindelivery.ExecutionTaskFilter{ApplicationID: applicationID, Limit: 20})
		items = append(items, rows...)
	}
	return items
}

func (s *Service) releaseBoardBuilds(ctx context.Context, principal domainidentity.Principal, apps map[string]domainapp.App, applicationIDs []string) []domainbuild.Record {
	return releaseBoardScopedLatest(ctx, s.builds, principal, apps, applicationIDs, func(applicationID string) ([]domainbuild.Record, error) {
		return s.builds.List(ctx, principal, domainbuild.Filter{ApplicationID: applicationID, Limit: 20})
	})
}

func (s *Service) releaseBoardWorkflows(ctx context.Context, principal domainidentity.Principal, apps map[string]domainapp.App, bindings map[string]domaincatalog.ApplicationEnvironment, applicationIDs []string) []domainworkflow.Run {
	return releaseBoardLatest(applicationIDs,
		func(ids []string) ([]domainworkflow.Run, bool) {
			reader, ok := s.workflows.(interface {
				ListLatestForApplicationsWithScope(context.Context, domainidentity.Principal, map[string]domainapp.App, map[string]domaincatalog.ApplicationEnvironment, []string) ([]domainworkflow.Run, error)
			})
			if !ok {
				return nil, false
			}
			items, _ := reader.ListLatestForApplicationsWithScope(ctx, principal, apps, bindings, ids)
			return items, true
		},
		func(ids []string) ([]domainworkflow.Run, bool) {
			reader, ok := s.workflows.(interface {
				ListLatestForApplications(context.Context, domainidentity.Principal, []string) ([]domainworkflow.Run, error)
			})
			if !ok {
				return nil, false
			}
			items, _ := reader.ListLatestForApplications(ctx, principal, ids)
			return items, true
		},
		func(applicationID string) ([]domainworkflow.Run, error) {
			return s.workflows.List(ctx, principal, applicationID, "", 20)
		})
}

func (s *Service) releaseBoardReleases(ctx context.Context, principal domainidentity.Principal, apps map[string]domainapp.App, applicationIDs []string) []domainrelease.Record {
	return releaseBoardScopedLatest(ctx, s.releases, principal, apps, applicationIDs, func(applicationID string) ([]domainrelease.Record, error) {
		return s.releases.List(ctx, principal, domainrelease.Filter{ApplicationID: applicationID, Limit: 20})
	})
}

func releaseBoardScopedLatest[T any](ctx context.Context, service any, principal domainidentity.Principal, apps map[string]domainapp.App, applicationIDs []string, perApplication func(string) ([]T, error)) []T {
	return releaseBoardLatest(applicationIDs,
		func(ids []string) ([]T, bool) {
			reader, ok := service.(interface {
				ListLatestForApplicationsWithScope(context.Context, domainidentity.Principal, map[string]domainapp.App, []string) ([]T, error)
			})
			if !ok {
				return nil, false
			}
			items, _ := reader.ListLatestForApplicationsWithScope(ctx, principal, apps, ids)
			return items, true
		},
		func(ids []string) ([]T, bool) {
			reader, ok := service.(interface {
				ListLatestForApplications(context.Context, domainidentity.Principal, []string) ([]T, error)
			})
			if !ok {
				return nil, false
			}
			items, _ := reader.ListLatestForApplications(ctx, principal, ids)
			return items, true
		},
		perApplication,
	)
}

func releaseBoardLatest[T any](applicationIDs []string, scoped, batch func([]string) ([]T, bool), perApplication func(string) ([]T, error)) []T {
	if len(applicationIDs) == 0 {
		return nil
	}
	if items, ok := scoped(applicationIDs); ok {
		return items
	}
	if items, ok := batch(applicationIDs); ok {
		return items
	}
	items := make([]T, 0, len(applicationIDs))
	for _, applicationID := range applicationIDs {
		rows, err := perApplication(applicationID)
		if err != nil {
			continue
		}
		items = append(items, rows...)
	}
	return items
}

func (s *Service) ListReleaseBundles(ctx context.Context, principal domainidentity.Principal, filter domaindelivery.ReleaseBundleFilter) ([]domaindelivery.ReleaseBundle, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryReleaseBundlesView); err != nil {
		return nil, err
	}
	if strings.TrimSpace(filter.ApplicationID) != "" || strings.TrimSpace(filter.ApplicationEnvironmentID) != "" {
		if err := s.authorizeRuntimeScope(ctx, principal, filter.ApplicationID, filter.ApplicationEnvironmentID); err != nil {
			return nil, err
		}
	}
	items, err := s.repository.ListReleaseBundles(ctx, filter)
	if err != nil {
		return nil, err
	}
	filtered := make([]domaindelivery.ReleaseBundle, 0, len(items))
	for _, item := range items {
		if err := s.authorizeRuntimeScope(ctx, principal, item.ApplicationID, item.ApplicationEnvironmentID); err == nil {
			filtered = append(filtered, item)
		} else if !isHiddenRuntimeScopeError(err) {
			return nil, err
		}
	}
	return filtered, nil
}

func (s *Service) GetReleaseBundle(ctx context.Context, principal domainidentity.Principal, bundleID string) (domaindelivery.ReleaseBundle, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryReleaseBundlesView); err != nil {
		return domaindelivery.ReleaseBundle{}, err
	}
	bundle, err := s.repository.GetReleaseBundle(ctx, strings.TrimSpace(bundleID))
	if err != nil {
		return domaindelivery.ReleaseBundle{}, err
	}
	if err := s.authorizeRuntimeScope(ctx, principal, bundle.ApplicationID, bundle.ApplicationEnvironmentID); err != nil {
		return domaindelivery.ReleaseBundle{}, err
	}
	artifacts, artifactErr := s.repository.ListExecutionArtifactsByBundle(ctx, bundle.ID)
	if artifactErr == nil {
		bundle.Artifacts = artifacts
	}
	return bundle, nil
}

func (s *Service) ListExecutionTasks(ctx context.Context, principal domainidentity.Principal, filter domaindelivery.ExecutionTaskFilter) ([]domaindelivery.ExecutionTask, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryExecutionTasksView); err != nil {
		return nil, err
	}
	if strings.TrimSpace(filter.ApplicationID) != "" || strings.TrimSpace(filter.ApplicationEnvironmentID) != "" {
		if err := s.authorizeRuntimeScope(ctx, principal, filter.ApplicationID, filter.ApplicationEnvironmentID); err != nil {
			return nil, err
		}
	}
	items, err := s.repository.ListExecutionTasks(ctx, filter)
	if err != nil {
		return nil, err
	}
	filtered := make([]domaindelivery.ExecutionTask, 0, len(items))
	for _, item := range items {
		if item.TaskKind == "vm_ssh_command" {
			continue
		}
		if err := s.authorizeRuntimeScope(ctx, principal, item.ApplicationID, item.ApplicationEnvironmentID); err == nil {
			filtered = append(filtered, domaindelivery.PublicExecutionTask(item))
		} else if !isHiddenRuntimeScopeError(err) {
			return nil, err
		}
	}
	return domaindelivery.WithOperationStates(filtered, time.Now().UTC()), nil
}

func (s *Service) GetExecutionTask(ctx context.Context, principal domainidentity.Principal, taskID string) (domaindelivery.ExecutionTask, error) {
	task, _, err := s.getExecutionTaskView(ctx, principal, taskID)
	return task, err
}

func (s *Service) getExecutionTaskView(ctx context.Context, principal domainidentity.Principal, taskID string) (domaindelivery.ExecutionTask, bool, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryExecutionTasksView); err != nil {
		return domaindelivery.ExecutionTask{}, false, err
	}
	task, err := s.repository.GetExecutionTask(ctx, strings.TrimSpace(taskID))
	if err != nil {
		return domaindelivery.ExecutionTask{}, false, err
	}
	if err := s.authorizeRuntimeScope(ctx, principal, task.ApplicationID, task.ApplicationEnvironmentID); err != nil {
		return domaindelivery.ExecutionTask{}, false, err
	}
	if task.TaskKind == "vm_ssh_command" {
		return domaindelivery.ExecutionTask{}, false, apperrors.ErrUnsupportedOperation
	}
	task = domaindelivery.PublicExecutionTask(task)
	if domaindelivery.SensitiveExecutionTask(task) && appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermPlatformConfigurationSecretDataView) != nil {
		return domaindelivery.WithOperationState(task, time.Now().UTC()), false, nil
	}
	artifacts, artifactErr := s.repository.ListExecutionArtifacts(ctx, task.ID)
	if artifactErr == nil && len(artifacts) > 0 {
		task.Artifacts = artifacts
	}
	task.OperationState = domaindelivery.BuildOperationState(task, time.Now().UTC())
	return task, true, nil
}

func (s *Service) ListExecutionLogs(ctx context.Context, principal domainidentity.Principal, taskID string, limit int) ([]domaindelivery.ExecutionLog, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryExecutionTasksView); err != nil {
		return nil, err
	}
	taskID = strings.TrimSpace(taskID)
	task, err := s.repository.GetExecutionTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if task.TaskKind == "vm_ssh_command" {
		return nil, apperrors.ErrUnsupportedOperation
	}
	if err := s.authorizeRuntimeScope(ctx, principal, task.ApplicationID, task.ApplicationEnvironmentID); err != nil {
		return nil, err
	}
	if domaindelivery.SensitiveExecutionTask(task) {
		if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermPlatformConfigurationSecretDataView); err != nil {
			return nil, err
		}
	}
	return s.repository.ListExecutionLogs(ctx, taskID, limit)
}

func (s *Service) ListArtifacts(ctx context.Context, principal domainidentity.Principal, filter domaindelivery.ArtifactFilter) ([]domaindelivery.ExecutionArtifact, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryExecutionTasksView); err != nil {
		return nil, err
	}
	scopeApplicationID := strings.TrimSpace(filter.ApplicationID)
	scopeEnvironmentID := strings.TrimSpace(filter.ApplicationEnvironmentID)
	if scopeApplicationID == "" && strings.TrimSpace(filter.ExecutionTaskID) != "" {
		task, err := s.repository.GetExecutionTask(ctx, strings.TrimSpace(filter.ExecutionTaskID))
		if err != nil {
			return nil, err
		}
		scopeApplicationID = task.ApplicationID
		scopeEnvironmentID = task.ApplicationEnvironmentID
	}
	if scopeApplicationID == "" && strings.TrimSpace(filter.ReleaseBundleID) != "" {
		bundle, err := s.repository.GetReleaseBundle(ctx, strings.TrimSpace(filter.ReleaseBundleID))
		if err != nil {
			return nil, err
		}
		scopeApplicationID = bundle.ApplicationID
		scopeEnvironmentID = bundle.ApplicationEnvironmentID
	}
	if scopeApplicationID != "" || scopeEnvironmentID != "" {
		if err := s.authorizeRuntimeScope(ctx, principal, scopeApplicationID, scopeEnvironmentID); err != nil {
			return nil, err
		}
	}
	return s.listVisibleArtifacts(ctx, principal, filter, scopeApplicationID != "" || scopeEnvironmentID != "")
}

func (s *Service) listVisibleArtifacts(ctx context.Context, principal domainidentity.Principal, filter domaindelivery.ArtifactFilter, preScoped bool) ([]domaindelivery.ExecutionArtifact, error) {
	const maxArtifactFilterBatches = 10
	targetLimit := filter.Limit
	if preScoped || targetLimit <= 0 {
		return s.filterVisibleArtifacts(ctx, principal, filter)
	}
	batch := filter
	batch.Limit = max(targetLimit, 50)
	filtered := make([]domaindelivery.ExecutionArtifact, 0, targetLimit)
	for step := 0; step < maxArtifactFilterBatches && len(filtered) < targetLimit; step++ {
		raw, err := s.repository.ListArtifacts(ctx, batch)
		if err != nil {
			return nil, err
		}
		for _, item := range raw {
			if err := s.authorizeRuntimeScope(ctx, principal, item.ApplicationID, item.ApplicationEnvironmentID); err == nil {
				filtered = append(filtered, item)
				if len(filtered) >= targetLimit {
					return filtered, nil
				}
			} else if !isHiddenRuntimeScopeError(err) {
				return nil, err
			}
		}
		if len(raw) < batch.Limit {
			break
		}
		batch.Offset += len(raw)
	}
	return filtered, nil
}

func (s *Service) filterVisibleArtifacts(ctx context.Context, principal domainidentity.Principal, filter domaindelivery.ArtifactFilter) ([]domaindelivery.ExecutionArtifact, error) {
	items, err := s.repository.ListArtifacts(ctx, filter)
	if err != nil {
		return nil, err
	}
	filtered := make([]domaindelivery.ExecutionArtifact, 0, len(items))
	for _, item := range items {
		if err := s.authorizeRuntimeScope(ctx, principal, item.ApplicationID, item.ApplicationEnvironmentID); err == nil {
			filtered = append(filtered, item)
		} else if !isHiddenRuntimeScopeError(err) {
			return nil, err
		}
	}
	return filtered, nil
}

func (s *Service) ListExecutionArtifacts(ctx context.Context, principal domainidentity.Principal, taskID string) ([]domaindelivery.ExecutionArtifact, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryExecutionTasksView); err != nil {
		return nil, err
	}
	taskID = strings.TrimSpace(taskID)
	task, err := s.repository.GetExecutionTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeRuntimeScope(ctx, principal, task.ApplicationID, task.ApplicationEnvironmentID); err != nil {
		return nil, err
	}
	if s.execution != nil {
		return s.execution.ListExecutionArtifacts(ctx, principal, taskID)
	}
	return s.repository.ListExecutionArtifacts(ctx, taskID)
}

func (s *Service) ListReleaseBundleArtifacts(ctx context.Context, principal domainidentity.Principal, bundleID string) ([]domaindelivery.ExecutionArtifact, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryReleaseBundlesView); err != nil {
		return nil, err
	}
	bundleID = strings.TrimSpace(bundleID)
	bundle, err := s.repository.GetReleaseBundle(ctx, bundleID)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeRuntimeScope(ctx, principal, bundle.ApplicationID, bundle.ApplicationEnvironmentID); err != nil {
		return nil, err
	}
	if s.execution != nil {
		return s.execution.ListReleaseBundleArtifacts(ctx, principal, bundleID)
	}
	return s.repository.ListExecutionArtifactsByBundle(ctx, bundleID)
}

func (s *Service) authorizeApplicationView(ctx context.Context, principal domainidentity.Principal, applicationID string) error {
	applicationID = strings.TrimSpace(applicationID)
	if applicationID == "" || s.applications == nil {
		return fmt.Errorf("%w: application scope unavailable", apperrors.ErrAccessDenied)
	}
	_, err := s.applications.Get(ctx, principal, applicationID)
	return err
}

func (s *Service) authorizeRuntimeScope(ctx context.Context, principal domainidentity.Principal, applicationID, applicationEnvironmentID string) error {
	applicationID = strings.TrimSpace(applicationID)
	applicationEnvironmentID = strings.TrimSpace(applicationEnvironmentID)
	if applicationEnvironmentID == "" {
		return s.authorizeApplicationView(ctx, principal, applicationID)
	}
	if s.catalog == nil {
		return fmt.Errorf("%w: application environment scope unavailable", apperrors.ErrAccessDenied)
	}
	binding, err := s.catalog.GetApplicationEnvironment(ctx, principal, applicationEnvironmentID)
	if err != nil {
		return err
	}
	if applicationID != "" && strings.TrimSpace(binding.ApplicationID) != applicationID {
		return fmt.Errorf("%w: application environment does not belong to application", apperrors.ErrAccessDenied)
	}
	return nil
}

func isHiddenRuntimeScopeError(err error) bool {
	return errors.Is(err, apperrors.ErrAccessDenied) || errors.Is(err, apperrors.ErrNotFound)
}

func (s *Service) GetBuildRuntimeDetail(ctx context.Context, principal domainidentity.Principal, buildID string) (domaindelivery.RuntimeObjectDetail, error) {
	record, err := s.builds.Get(ctx, principal, strings.TrimSpace(buildID))
	if err != nil {
		return domaindelivery.RuntimeObjectDetail{}, err
	}
	bindingID := metadataString(record.Metadata, "applicationEnvironmentId")
	if err := s.authorizeRuntimeScope(ctx, principal, record.ApplicationID, bindingID); err != nil {
		return domaindelivery.RuntimeObjectDetail{}, err
	}
	artifacts := s.artifactsForRuntimeObject(ctx, domaindelivery.ArtifactFilter{
		ApplicationID:   record.ApplicationID,
		ExecutionTaskID: metadataString(record.Metadata, "executionTaskId"),
		ReleaseBundleID: metadataString(record.Metadata, "releaseBundleId"),
		WorkflowRunID:   metadataString(record.Metadata, "triggeredByWorkflowRunId"),
		Limit:           100,
	})
	return s.buildRuntimeObjectDetail(ctx, principal, "build", record.ID, record.ApplicationID, bindingID, record, record.Metadata, artifacts, map[string]any{
		"sourceSystem": record.SourceSystem,
		"metadata":     record.Metadata,
		"startedAt":    record.StartedAt,
		"finishedAt":   record.FinishedAt,
	})
}

func (s *Service) GetWorkflowRuntimeDetail(ctx context.Context, principal domainidentity.Principal, workflowRunID string) (domaindelivery.RuntimeObjectDetail, error) {
	run, err := s.workflows.Get(ctx, principal, strings.TrimSpace(workflowRunID))
	if err != nil {
		return domaindelivery.RuntimeObjectDetail{}, err
	}
	bindingID := metadataString(run.Metadata, "bindingId")
	if err := s.authorizeRuntimeScope(ctx, principal, run.ApplicationID, bindingID); err != nil {
		return domaindelivery.RuntimeObjectDetail{}, err
	}
	artifacts := s.artifactsForRuntimeObject(ctx, domaindelivery.ArtifactFilter{WorkflowRunID: run.ID, Limit: 500})
	return s.buildRuntimeObjectDetail(ctx, principal, "workflow", run.ID, run.ApplicationID, bindingID, run, run.Metadata, artifacts, map[string]any{
		"workflowName": run.WorkflowName,
		"steps":        run.Steps,
		"nodeRuns":     run.NodeRuns,
		"nodeOutputs":  run.Metadata["nodeOutputs"],
		"events":       run.Metadata["events"],
	})
}

func (s *Service) GetReleaseRuntimeDetail(ctx context.Context, principal domainidentity.Principal, releaseID string) (domaindelivery.RuntimeObjectDetail, error) {
	record, err := s.releases.Get(ctx, principal, strings.TrimSpace(releaseID))
	if err != nil {
		return domaindelivery.RuntimeObjectDetail{}, err
	}
	bindingID := metadataString(record.Metadata, "applicationEnvironmentId")
	if err := s.authorizeRuntimeScope(ctx, principal, record.ApplicationID, bindingID); err != nil {
		return domaindelivery.RuntimeObjectDetail{}, err
	}
	artifacts := s.artifactsForRuntimeObject(ctx, domaindelivery.ArtifactFilter{
		ApplicationID:   record.ApplicationID,
		ExecutionTaskID: metadataString(record.Metadata, "executionTaskId"),
		ReleaseBundleID: metadataString(record.Metadata, "releaseBundleId"),
		WorkflowRunID:   metadataString(record.Metadata, "workflowRunId"),
		Limit:           100,
	})
	return s.buildRuntimeObjectDetail(ctx, principal, "release", record.ID, record.ApplicationID, bindingID, record, record.Metadata, artifacts, map[string]any{
		"clusterId":      record.ClusterID,
		"namespace":      record.Namespace,
		"deploymentName": record.DeploymentName,
		"deployedAt":     record.DeployedAt,
		"metadata":       record.Metadata,
	})
}

func (s *Service) GetReleaseBundleRuntimeDetail(ctx context.Context, principal domainidentity.Principal, bundleID string) (domaindelivery.RuntimeObjectDetail, error) {
	bundle, err := s.GetReleaseBundle(ctx, principal, strings.TrimSpace(bundleID))
	if err != nil {
		return domaindelivery.RuntimeObjectDetail{}, err
	}
	artifacts := bundle.Artifacts
	if len(artifacts) == 0 {
		artifacts = s.artifactsForRuntimeObject(ctx, domaindelivery.ArtifactFilter{ReleaseBundleID: bundle.ID, Limit: 500})
	}
	return s.buildRuntimeObjectDetail(ctx, principal, "release_bundle", bundle.ID, bundle.ApplicationID, bundle.ApplicationEnvironmentID, bundle, bundle.Metadata, artifacts, map[string]any{
		"version":        bundle.Version,
		"sourceType":     bundle.SourceType,
		"artifactRef":    bundle.ArtifactRef,
		"artifactDigest": bundle.ArtifactDigest,
		"metadata":       bundle.Metadata,
	})
}

func (s *Service) GetExecutionTaskRuntimeDetail(ctx context.Context, principal domainidentity.Principal, taskID string) (domaindelivery.RuntimeObjectDetail, error) {
	task, canReadDiagnostics, err := s.getExecutionTaskView(ctx, principal, taskID)
	if err != nil {
		return domaindelivery.RuntimeObjectDetail{}, err
	}
	artifacts := task.Artifacts
	var logs []domaindelivery.ExecutionLog
	if canReadDiagnostics {
		if len(artifacts) == 0 {
			artifacts = s.artifactsForRuntimeObject(ctx, domaindelivery.ArtifactFilter{ExecutionTaskID: task.ID, Limit: 500})
		}
		logs, _ = s.repository.ListExecutionLogs(ctx, task.ID, 50)
	}
	return s.buildRuntimeObjectDetail(ctx, principal, "execution_task", task.ID, task.ApplicationID, task.ApplicationEnvironmentID, task, mergeMaps(task.Payload, task.Result), artifacts, map[string]any{
		"taskKind":       task.TaskKind,
		"providerKind":   task.ProviderKind,
		"targetKind":     task.TargetKind,
		"operationState": task.OperationState,
		"payload":        task.Payload,
		"result":         task.Result,
		"logs":           logs,
	})
}

func (s *Service) ListDeliveryBlueprints(ctx context.Context, principal domainidentity.Principal) ([]domaindelivery.DeliveryBlueprint, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryApplicationsView); err != nil {
		return nil, err
	}
	return s.repository.ListDeliveryBlueprints(ctx)
}

func (s *Service) CreateDeliveryBlueprint(ctx context.Context, principal domainidentity.Principal, input domaindelivery.DeliveryBlueprintInput) (domaindelivery.DeliveryBlueprint, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryApplicationsUpdate); err != nil {
		return domaindelivery.DeliveryBlueprint{}, err
	}
	if strings.TrimSpace(input.Key) == "" || strings.TrimSpace(input.Name) == "" {
		return domaindelivery.DeliveryBlueprint{}, fmt.Errorf("delivery blueprint key and name are required")
	}
	if err := validateDeliveryServices(input.Services); err != nil {
		return domaindelivery.DeliveryBlueprint{}, err
	}
	item, err := s.repository.CreateDeliveryBlueprint(ctx, input)
	if err == nil {
		usage, usageErr := s.GetDeliveryBlueprintUsage(ctx, principal, item.ID)
		if usageErr != nil {
			usage = domaincatalog.TemplateUsageSummary{}
		}
		s.recordTemplateUsageChange(ctx, principal, "delivery.delivery_blueprint.create", "DeliveryBlueprint", item.ID, item.Name, "created delivery blueprint", templateUsageAuditSnapshot(usage))
	}
	return item, err
}

func (s *Service) UpdateDeliveryBlueprint(ctx context.Context, principal domainidentity.Principal, blueprintID string, input domaindelivery.DeliveryBlueprintInput) (domaindelivery.DeliveryBlueprint, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryApplicationsUpdate); err != nil {
		return domaindelivery.DeliveryBlueprint{}, err
	}
	if strings.TrimSpace(input.Key) == "" || strings.TrimSpace(input.Name) == "" {
		return domaindelivery.DeliveryBlueprint{}, fmt.Errorf("delivery blueprint key and name are required")
	}
	if err := validateDeliveryServices(input.Services); err != nil {
		return domaindelivery.DeliveryBlueprint{}, err
	}
	beforeUsage, beforeUsageErr := s.GetDeliveryBlueprintUsage(ctx, principal, strings.TrimSpace(blueprintID))
	var beforeSnapshot *domaincatalog.TemplateUsageSummary
	if beforeUsageErr == nil {
		beforeSnapshot = &beforeUsage
	}
	item, err := s.repository.UpdateDeliveryBlueprint(ctx, strings.TrimSpace(blueprintID), input)
	if err == nil {
		usage, usageErr := s.GetDeliveryBlueprintUsage(ctx, principal, strings.TrimSpace(blueprintID))
		if usageErr != nil {
			usage = domaincatalog.TemplateUsageSummary{}
		}
		s.recordTemplateUsageChange(ctx, principal, "delivery.delivery_blueprint.update", "DeliveryBlueprint", item.ID, item.Name, "updated delivery blueprint", templateUsageAuditChangeSnapshot(beforeSnapshot, &usage))
	}
	return item, err
}

func (s *Service) GetDeliveryBlueprintUsage(ctx context.Context, principal domainidentity.Principal, blueprintID string) (domaincatalog.TemplateUsageSummary, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryApplicationsView); err != nil {
		return domaincatalog.TemplateUsageSummary{}, err
	}
	blueprint, err := s.repository.GetDeliveryBlueprint(ctx, strings.TrimSpace(blueprintID))
	if err != nil {
		return domaincatalog.TemplateUsageSummary{}, err
	}
	return s.deliveryBlueprintUsage(ctx, principal, blueprint)
}

func (s *Service) RenderDeliveryBlueprintSpec(ctx context.Context, principal domainidentity.Principal, blueprintID string) (domaindelivery.RenderedDeliverySpec, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryApplicationsView); err != nil {
		return domaindelivery.RenderedDeliverySpec{}, err
	}
	blueprint, err := s.repository.GetDeliveryBlueprint(ctx, strings.TrimSpace(blueprintID))
	if err != nil {
		return domaindelivery.RenderedDeliverySpec{}, err
	}
	return renderedSpecFromBlueprint(blueprint), nil
}

func (s *Service) BootstrapApplicationFromBlueprint(ctx context.Context, principal domainidentity.Principal, blueprintID string) (domaindelivery.BlueprintBootstrapResult, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryApplicationsUpdate); err != nil {
		return domaindelivery.BlueprintBootstrapResult{}, err
	}
	blueprint, err := s.repository.GetDeliveryBlueprint(ctx, strings.TrimSpace(blueprintID))
	if err != nil {
		return domaindelivery.BlueprintBootstrapResult{}, err
	}
	spec := renderedSpecFromBlueprint(blueprint)
	if err := validateDeliveryServices(spec.Services); err != nil {
		return domaindelivery.BlueprintBootstrapResult{}, err
	}
	draft, err := s.CreateDeliveryDraft(ctx, principal, domaindelivery.DeliveryDraftInput{
		Source:              domaindelivery.DeliveryDraftSourceBlueprint,
		ApplicationDraft:    spec.ApplicationDraft,
		Services:            spec.Services,
		BuildSources:        spec.BuildSources,
		EnvironmentBindings: spec.EnvironmentBindings,
		Files:               spec.Files,
		ExecutionHints:      spec.ExecutionHints,
		PostCreateActions:   spec.PostCreateActions,
	})
	if err != nil {
		return domaindelivery.BlueprintBootstrapResult{}, err
	}
	spec.ApplicationDraft = draft.ApplicationDraft
	return domaindelivery.BlueprintBootstrapResult{
		Draft: draft,
		Spec:  spec,
	}, nil
}

func (s *Service) CreateDeliveryDraft(ctx context.Context, principal domainidentity.Principal, input domaindelivery.DeliveryDraftInput) (domaindelivery.DeliveryDraft, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryApplicationsUpdate); err != nil {
		return domaindelivery.DeliveryDraft{}, err
	}
	digest, err := deliveryDraftCreationDigest(input)
	if err != nil {
		return domaindelivery.DeliveryDraft{}, err
	}
	if input.IdempotencyKey != "" {
		if principal.UserID == "" {
			return domaindelivery.DeliveryDraft{}, apperrors.ErrUnauthorized
		}
		existing, err := s.repository.FindDeliveryDraftCreation(ctx, principal.UserID, input.IdempotencyKey, digest)
		if err == nil {
			return existing, domaindelivery.CheckDraftScope(ctx, existing)
		}
		if !errors.Is(err, apperrors.ErrNotFound) {
			return domaindelivery.DeliveryDraft{}, err
		}
	}
	input, err = s.PrepareDeliveryDraft(ctx, principal, input)
	if err != nil {
		return domaindelivery.DeliveryDraft{}, err
	}
	if err := domaindelivery.CheckDraftScope(ctx, domaindelivery.DeliveryDraft{ApplicationDraft: input.ApplicationDraft, EnvironmentBindings: input.EnvironmentBindings}); err != nil {
		return domaindelivery.DeliveryDraft{}, err
	}
	if input.IdempotencyKey != "" {
		return s.repository.CreateDeliveryDraftIdempotent(ctx, input, principal.UserID, digest)
	}
	return s.repository.CreateDeliveryDraft(ctx, input, principal.UserID)
}

// PrepareDeliveryDraft resolves the same application and environment references
// used at creation without persisting a draft or applying platform objects.
func (s *Service) PrepareDeliveryDraft(ctx context.Context, principal domainidentity.Principal, input domaindelivery.DeliveryDraftInput) (domaindelivery.DeliveryDraftInput, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryApplicationsUpdate); err != nil {
		return input, err
	}
	if strings.TrimSpace(input.ApplicationDraft.Name) == "" || strings.TrimSpace(input.ApplicationDraft.Key) == "" {
		return input, fmt.Errorf("%w: delivery draft application name and key are required", apperrors.ErrInvalidArgument)
	}
	if err := validateDeliveryServices(input.Services); err != nil {
		return input, err
	}
	if err := s.captureApplicationVersion(ctx, principal, &input.ApplicationDraft); err != nil {
		return input, err
	}
	if len(input.EnvironmentBindings) > 0 {
		environments, err := s.catalog.ListEnvironments(ctx, principal)
		if err != nil {
			return input, err
		}
		input.EnvironmentBindings = append([]domaindelivery.BlueprintEnvironmentBindingTemplate(nil), input.EnvironmentBindings...)
		for i, binding := range input.EnvironmentBindings {
			if binding.EnvironmentID != "" {
				continue
			}
			for _, environment := range environments {
				if environment.Key == binding.EnvironmentKey {
					input.EnvironmentBindings[i].EnvironmentID = environment.ID
					break
				}
			}
			if input.EnvironmentBindings[i].EnvironmentID == "" {
				return input, fmt.Errorf("%w: draft environment is unavailable", apperrors.ErrInvalidArgument)
			}
		}
	}
	return input, nil
}

func (s *Service) GetDeliveryDraft(ctx context.Context, principal domainidentity.Principal, draftID string) (domaindelivery.DeliveryDraft, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryApplicationsView); err != nil {
		return domaindelivery.DeliveryDraft{}, err
	}
	return s.repository.GetDeliveryDraft(ctx, strings.TrimSpace(draftID))
}

func (s *Service) ConfirmDeliveryDraft(ctx context.Context, principal domainidentity.Principal, draftID string) (domaindelivery.DeliveryDraftConfirmResult, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryApplicationsUpdate); err != nil {
		return domaindelivery.DeliveryDraftConfirmResult{}, err
	}
	return s.repository.WithDeliveryDraftConfirmation(ctx, strings.TrimSpace(draftID), func(ctx context.Context, draft domaindelivery.DeliveryDraft, receipt *domaindelivery.DeliveryDraftConfirmResult) (domaindelivery.DeliveryDraftConfirmResult, error) {
		if err := domaindelivery.CheckDraftScope(ctx, draft); err != nil {
			return domaindelivery.DeliveryDraftConfirmResult{}, err
		}
		if receipt != nil {
			return *receipt, s.authorizeDraftReceipt(ctx, principal, *receipt)
		}
		if draft.Status != domaindelivery.DeliveryDraftStatusDraft {
			return domaindelivery.DeliveryDraftConfirmResult{}, fmt.Errorf("%w: draft has no replayable confirmation receipt", apperrors.ErrConflict)
		}
		spec := renderedSpecFromDraft(draft)
		app, services, bindings, err := s.applyRenderedDeliverySpec(ctx, principal, spec)
		if err != nil {
			return domaindelivery.DeliveryDraftConfirmResult{}, err
		}
		if err := s.ensureManifestSeed(ctx, principal, app, bindings, spec); err != nil {
			return domaindelivery.DeliveryDraftConfirmResult{}, err
		}
		now := time.Now().UTC()
		draft.ApplicationDraft.ID, draft.ApplicationDraft.ExpectedVersion = app.ID, &app.Version
		draft.Status, draft.ConfirmedAt, draft.UpdatedAt = domaindelivery.DeliveryDraftStatusConfirmed, &now, now
		return domaindelivery.DeliveryDraftConfirmResult{Draft: draft, Application: app, Services: services, EnvironmentBindings: bindings, Spec: spec}, nil
	})
}

func (s *Service) CreateDeliveryPlan(ctx context.Context, principal domainidentity.Principal, input domaindelivery.DeliveryPlanInput) (domaindelivery.DeliveryPlan, error) {
	return s.createDeliveryPlan(ctx, principal, input, nil)
}

func (s *Service) createDeliveryPlan(ctx context.Context, principal domainidentity.Principal, input domaindelivery.DeliveryPlanInput, workflowFloor *sohaapi.DeliveryFloorPolicy) (domaindelivery.DeliveryPlan, error) {
	if input.Source == "delivery_batch_rollback" {
		return domaindelivery.DeliveryPlan{}, apperrors.ErrConflict
	}
	if input.Source == domainworkflow.ScopeDeliveryBatch {
		node, ok := domainworkflow.NodeExecutionFrom(ctx)
		if !ok || node.Stage != "plan" {
			return domaindelivery.DeliveryPlan{}, apperrors.ErrConflict
		}
		input.ID = node.ResourceID("plan")
	}
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryApplicationsView); err != nil {
		return domaindelivery.DeliveryPlan{}, err
	}
	action := normalizeApplicationDeliveryAction(input.Action)
	if input.TemplateCandidateID != "" {
		if action != domaindelivery.ApplicationDeliveryActionDeploy {
			return domaindelivery.DeliveryPlan{}, apperrors.ErrInvalidArgument
		}
		return s.createTemplateAdoptionPlan(ctx, principal, input)
	}
	app, err := s.applications.Get(ctx, principal, strings.TrimSpace(input.ApplicationID))
	if err != nil {
		return domaindelivery.DeliveryPlan{}, err
	}
	bindingID := strings.TrimSpace(input.ApplicationEnvironmentID)
	if bindingID == "" {
		return domaindelivery.DeliveryPlan{}, fmt.Errorf("%w: applicationEnvironmentId is required", apperrors.ErrInvalidArgument)
	}
	binding, err := s.catalog.GetApplicationEnvironment(ctx, principal, bindingID)
	if err != nil {
		return domaindelivery.DeliveryPlan{}, err
	}
	if binding.ApplicationID != app.ID {
		return domaindelivery.DeliveryPlan{}, fmt.Errorf("%w: application environment does not belong to application", apperrors.ErrInvalidArgument)
	}
	targets, err := selectReleaseTargets(binding, input.TargetID, input.TargetIDs)
	if err != nil {
		return domaindelivery.DeliveryPlan{}, err
	}
	if action != domaindelivery.ApplicationDeliveryActionBuild && len(targets) == 0 {
		return domaindelivery.DeliveryPlan{}, fmt.Errorf("%w: no enabled release target is configured", apperrors.ErrInvalidArgument)
	}
	environment, err := s.loadDeliveryEnvironment(ctx, principal, binding)
	if err != nil {
		return domaindelivery.DeliveryPlan{}, err
	}
	floor, err := s.resolveFloorTestPlans(ctx, app.ID, domaincatalog.EffectiveFloorPolicy(environment, binding))
	if err != nil {
		return domaindelivery.DeliveryPlan{}, err
	}
	if workflowFloor != nil {
		floor.RequireApproval = floor.RequireApproval || workflowFloor.RequireApproval
		floor.RequirePreflight = floor.RequirePreflight || workflowFloor.RequirePreflight
	}
	planInput := input
	planInput.Action = action
	planInput.ApplicationID = app.ID
	planInput.ApplicationName = app.Name
	planInput.ApplicationEnvironmentID = binding.ID
	planInput.EnvironmentKey = firstNonEmpty(environment.Key, binding.EnvironmentKey)
	planInput.TargetID = firstTargetID(targets, input.TargetID)
	planInput.TargetIDs = targetIDs(targets, input.TargetIDs)
	planInput.TargetSummary = deliveryPlanTargetSummary(targets)
	planInput.RiskLevel = deliveryPlanRiskLevel(action, environment, floor.RequireApproval)
	planInput.RequiresApproval = floor.RequireApproval
	planInput.Impact = deliveryPlanImpact(app, binding, environment, firstTarget(targets), planInput)
	planInput.Impact["floorPolicy"] = floor
	planInput.RollbackStrategy = deliveryPlanRollbackStrategy(action, binding)
	planInput.ID = firstNonEmpty(strings.TrimSpace(planInput.ID), uuid.NewString())
	return s.prepareRuntimeDeliveryPlan(ctx, principal, binding, targets, planInput)
}

func (s *Service) prepareRuntimeDeliveryPlan(ctx context.Context, principal domainidentity.Principal, binding domaincatalog.ApplicationEnvironment, targets []domaincatalog.ReleaseTarget, planInput domaindelivery.DeliveryPlanInput) (domaindelivery.DeliveryPlan, error) {
	if err := s.freezeDeploymentBundle(ctx, &planInput, targets); err != nil {
		return domaindelivery.DeliveryPlan{}, err
	}
	ctx, _ = domainmanifest.WithPreparedOperations(ctx)
	var err error
	planInput.ManifestSnapshots, err = s.prepareManifestDelivery(ctx, principal, planInput.ApplicationID, binding.ID, targets, planInput)
	if err != nil {
		return domaindelivery.DeliveryPlan{}, err
	}
	planInput.HelmSnapshots, planInput.HelmPreparedCiphertext, err = s.prepareHelmDelivery(ctx, principal, binding, targets, planInput)
	if err != nil {
		return domaindelivery.DeliveryPlan{}, err
	}
	planInput.DockerSnapshots, planInput.DockerPrepared, err = s.prepareDockerDelivery(ctx, principal, binding, targets, planInput)
	if err != nil {
		return domaindelivery.DeliveryPlan{}, err
	}
	if planInput.HelmRevision > 0 && len(planInput.HelmSnapshots) == 1 {
		planInput.ReleaseBundleID = planInput.HelmSnapshots[0].ReleaseBundleID
		planInput.Impact["helmRevision"] = planInput.HelmRevision
	}
	freezePlanMigration(&planInput)
	return s.createPreparedDeliveryPlan(ctx, principal, planInput)
}

func (s *Service) createPreparedDeliveryPlan(ctx context.Context, principal domainidentity.Principal, planInput domaindelivery.DeliveryPlanInput) (domaindelivery.DeliveryPlan, error) {
	plan, err := s.createPlanWithServiceReferenceImpact(ctx, principal, planInput)
	if err == nil {
		err = s.ensureHelmPreflights(ctx, principal, plan)
	}
	if err == nil {
		err = s.ensureDockerPreflights(ctx, principal, plan)
	}
	return plan, err
}

func (s *Service) GetDeliveryPlan(ctx context.Context, principal domainidentity.Principal, planID string) (domaindelivery.DeliveryPlan, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryApplicationsView); err != nil {
		return domaindelivery.DeliveryPlan{}, err
	}
	plan, err := s.repository.GetDeliveryPlan(ctx, strings.TrimSpace(planID))
	if err != nil {
		return domaindelivery.DeliveryPlan{}, err
	}
	if err := s.authorizeRuntimeScope(ctx, principal, plan.ApplicationID, plan.ApplicationEnvironmentID); err != nil {
		return domaindelivery.DeliveryPlan{}, err
	}
	if err := s.authorizeRootPlanRead(ctx, principal, plan); err != nil {
		return domaindelivery.DeliveryPlan{}, err
	}
	return plan, nil
}

func (s *Service) ConfirmDeliveryPlan(ctx context.Context, principal domainidentity.Principal, planID string) (domaindelivery.DeliveryPlanConfirmResult, error) {
	plan, err := s.repository.GetDeliveryPlan(ctx, strings.TrimSpace(planID))
	if err != nil {
		return domaindelivery.DeliveryPlanConfirmResult{}, err
	}
	if err := s.authorizeRootPlanRead(ctx, principal, plan); err != nil {
		return domaindelivery.DeliveryPlanConfirmResult{}, err
	}

	if err := s.authorizeRuntimeScope(ctx, principal, plan.ApplicationID, plan.ApplicationEnvironmentID); err != nil {
		return domaindelivery.DeliveryPlanConfirmResult{}, err
	}
	if err := requireBatchPlanWorker(ctx, plan); err != nil {
		return domaindelivery.DeliveryPlanConfirmResult{}, err
	}
	if plan.TemplateCandidateID != "" {
		return s.confirmTemplateAdoptionPlan(ctx, principal, plan)
	}
	return s.confirmRuntimeDeliveryPlan(ctx, principal, plan)
}

func (s *Service) confirmRuntimeDeliveryPlan(ctx context.Context, principal domainidentity.Principal, plan domaindelivery.DeliveryPlan) (domaindelivery.DeliveryPlanConfirmResult, error) {
	if plan.Source == domainworkflow.ScopeDeliveryBatch && plan.Status == domaindelivery.DeliveryPlanStatusConfirmed {
		return domaindelivery.DeliveryPlanConfirmResult{Plan: plan}, nil
	}
	if err := s.authorizeApplicationDeliveryAction(ctx, principal, plan.ApplicationEnvironmentID, plan.Action); err != nil {
		return domaindelivery.DeliveryPlanConfirmResult{}, err
	}
	if result, recovered, err := s.recoverHelmPlanConfirmation(ctx, plan); recovered || err != nil {
		return result, err
	}
	if result, recovered, err := s.recoverDockerPlanConfirmation(ctx, principal, plan); recovered || err != nil {
		return result, err
	}
	if err := validateDeliveryPlanConfirmStatus(plan); err != nil {
		return domaindelivery.DeliveryPlanConfirmResult{}, err
	}
	floor, err := s.confirmationFloor(ctx, principal, plan)
	if err != nil {
		return domaindelivery.DeliveryPlanConfirmResult{}, err
	}
	if err := s.validateServiceReferenceImpact(ctx, principal, plan); err != nil {
		return domaindelivery.DeliveryPlanConfirmResult{}, err
	}
	if plan.RequiresApproval && !deliveryPlanApprovalGranted(plan) {
		plan.Status = domaindelivery.DeliveryPlanStatusWaitingApproval
		plan.UpdatedAt = time.Now().UTC()
		plan.Impact = deliveryPlanApprovalImpact(plan, principal, "requested", "")
		updated, updateErr := s.repository.UpdateDeliveryPlan(ctx, plan)
		if updateErr != nil {
			return domaindelivery.DeliveryPlanConfirmResult{}, updateErr
		}
		s.recordDeliveryPlanApproval(ctx, principal, updated, "requested", "")
		return domaindelivery.DeliveryPlanConfirmResult{Plan: updated}, nil
	}
	if err := s.validateDeliveryPlanGovernanceForFloor(ctx, principal, plan, floor); err != nil {
		return domaindelivery.DeliveryPlanConfirmResult{}, err
	}
	return s.dispatchConfirmedPlan(ctx, principal, plan)
}

func (s *Service) dispatchConfirmedPlan(ctx context.Context, principal domainidentity.Principal, plan domaindelivery.DeliveryPlan) (domaindelivery.DeliveryPlanConfirmResult, error) {
	now := time.Now().UTC()
	plan.Status = domaindelivery.DeliveryPlanStatusConfirming
	plan.UpdatedAt = now
	var updated domaindelivery.DeliveryPlan
	err := s.withValidatedServiceReferenceImpact(ctx, principal, plan, func(lockctx context.Context) error {
		var updateErr error
		updated, updateErr = s.repository.UpdateDeliveryPlan(lockctx, plan)
		return updateErr
	})
	if err != nil {
		return domaindelivery.DeliveryPlanConfirmResult{}, err
	}
	plan = updated
	result, err := s.TriggerApplicationDeliveryAction(context.WithValue(ctx, referenceExecutionPlanKey{}, plan), principal, plan.ApplicationID, deliveryActionInputFromPlan(plan))
	if err != nil {
		return domaindelivery.DeliveryPlanConfirmResult{}, s.restoreDeliveryPlanConfirmFailure(ctx, plan, err)
	}
	now = time.Now().UTC()
	plan.Status = domaindelivery.DeliveryPlanStatusConfirmed
	plan.ConfirmedAt = &now
	plan.UpdatedAt = now
	plan, err = s.repository.UpdateDeliveryPlan(ctx, plan)
	if err != nil {
		return domaindelivery.DeliveryPlanConfirmResult{}, err
	}
	return domaindelivery.DeliveryPlanConfirmResult{
		Plan:   plan,
		Result: result,
	}, nil
}

func validateDeliveryPlanConfirmStatus(plan domaindelivery.DeliveryPlan) error {
	if plan.Status == domaindelivery.DeliveryPlanStatusDraft || (plan.Source == domainworkflow.ScopeDeliveryBatch || standaloneHelmDeployPlan(plan)) && plan.Status == domaindelivery.DeliveryPlanStatusConfirming {
		return nil
	}
	return fmt.Errorf("%w: delivery plan status %s cannot be confirmed", apperrors.ErrInvalidArgument, plan.Status)
}

func (s *Service) validateDeliveryPlanGovernance(ctx context.Context, principal domainidentity.Principal, plan domaindelivery.DeliveryPlan) error {
	request, err := s.deliveryGovernanceRequest(ctx, principal, plan)
	if err != nil {
		return err
	}
	return s.evaluateDeliveryPlanGovernance(ctx, principal, request)
}

func (s *Service) validateDeliveryPlanGovernanceForFloor(ctx context.Context, principal domainidentity.Principal, plan domaindelivery.DeliveryPlan, floor sohaapi.DeliveryFloorPolicy) error {
	request, err := s.deliveryGovernanceRequestForFloor(ctx, principal, plan, floor)
	if err != nil {
		if errors.Is(err, apperrors.ErrInvalidArgument) || errors.Is(err, apperrors.ErrConflict) || errors.Is(err, apperrors.ErrNotFound) {
			return floorEvidenceMissing(err.Error())
		}
		return err
	}
	return s.evaluateDeliveryPlanGovernance(ctx, principal, request)
}

func (s *Service) evaluateDeliveryPlanGovernance(ctx context.Context, principal domainidentity.Principal, request deliverygovernance.Request) error {
	if request.RequiresApproval && request.ApprovalStatus != "approved" {
		return apperrors.NewBusiness(apperrors.ErrInvalidArgument, "floor_policy_violation", "Approval is required before execution.", "执行前必须获得审批。")
	}
	requiresBundleEvidence := len(request.RequiredTestPlanIDs) > 0 || request.RequireSignedBundle
	if !requiresBundleEvidence && (!request.RequiresValidation || strings.TrimSpace(request.ReleaseBundleID) == "" || s.governance == nil) {
		return nil
	}
	if s.governance == nil {
		if request.RequireSignedBundle {
			return floorEvidenceMissing(deliverygovernance.SignatureVerificationUnavailable)
		}
		return floorEvidenceMissing("Required bundle evidence cannot be verified.")
	}
	decision, err := s.governance.Evaluate(ctx, principal, request)
	if err != nil {
		if errors.Is(err, apperrors.ErrNotFound) {
			return floorEvidenceMissing("The candidate release bundle is missing.")
		}
		return err
	}
	if !decision.Allowed {
		return floorEvidenceMissing(strings.Join(decision.Reasons, "; "))
	}
	return nil
}

func floorEvidenceMissing(reason string) error {
	return apperrors.NewBusiness(apperrors.ErrInvalidArgument, "floor_policy_evidence_missing",
		"Delivery evidence is missing or invalid. Complete the required checks before confirming. "+reason,
		"交付证据缺失或无效，请补跑要求的检查后再确认。"+reason)
}

func (s *Service) DecideDeliveryPlanApproval(ctx context.Context, principal domainidentity.Principal, planID string, input domaindelivery.DeliveryPlanApprovalInput) (domaindelivery.DeliveryPlan, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryApplicationEnvApprove); err != nil {
		return domaindelivery.DeliveryPlan{}, err
	}
	plan, err := s.repository.GetDeliveryPlan(ctx, strings.TrimSpace(planID))
	if err != nil {
		return domaindelivery.DeliveryPlan{}, err
	}
	if !plan.RequiresApproval {
		return domaindelivery.DeliveryPlan{}, fmt.Errorf("%w: delivery plan does not require approval", apperrors.ErrInvalidArgument)
	}
	if plan.Status != domaindelivery.DeliveryPlanStatusWaitingApproval {
		return domaindelivery.DeliveryPlan{}, fmt.Errorf("%w: delivery plan is not waiting for approval", apperrors.ErrInvalidArgument)
	}
	if err := s.authorizeDeliveryPlanApprover(ctx, principal, plan); err != nil {
		return domaindelivery.DeliveryPlan{}, err
	}
	action := strings.ToLower(strings.TrimSpace(input.Action))
	switch action {
	case "approve", "approved":
		action = "approved"
	case "reject", "rejected":
		action = "rejected"
	default:
		return domaindelivery.DeliveryPlan{}, fmt.Errorf("%w: approval action must be approved or rejected", apperrors.ErrInvalidArgument)
	}
	if action == "approved" && planHasMigration(plan) && strings.TrimSpace(input.Comment) == "" {
		return domaindelivery.DeliveryPlan{}, fmt.Errorf("%w: 迁移变更批准前必须填写审批意见，核对迁移指引与恢复方案", apperrors.ErrInvalidArgument)
	}
	if action == "approved" {
		if err := s.validateManifestApprovalControl(ctx, principal, plan); err != nil {
			return domaindelivery.DeliveryPlan{}, err
		}
	}
	plan.Status = domaindelivery.DeliveryPlanStatusDraft
	plan.UpdatedAt = time.Now().UTC()
	plan.Impact = deliveryPlanApprovalImpact(plan, principal, action, input.Comment)
	var updated domaindelivery.DeliveryPlan
	apply := func(lockctx context.Context) error {
		var updateErr error
		updated, updateErr = s.repository.UpdateDeliveryPlan(lockctx, plan)
		return updateErr
	}
	if action == "approved" {
		err = s.withValidatedServiceReferenceImpact(ctx, principal, plan, apply)
	} else {
		err = apply(ctx)
	}
	if err != nil {
		return domaindelivery.DeliveryPlan{}, err
	}
	s.recordDeliveryPlanApproval(ctx, principal, updated, action, input.Comment)
	return updated, nil
}

func deliveryPlanApprovalImpact(plan domaindelivery.DeliveryPlan, principal domainidentity.Principal, status, comment string) map[string]any {
	impact := map[string]any{}
	for key, value := range plan.Impact {
		impact[key] = value
	}
	history, _ := impact["approval"].([]any)
	history = append(history, map[string]any{"status": status, "comment": strings.TrimSpace(comment), "actorId": principal.UserID, "actorName": principal.UserName, "at": time.Now().UTC().Format(time.RFC3339)})
	impact["approval"] = history
	return impact
}

func deliveryPlanApprovalGranted(plan domaindelivery.DeliveryPlan) bool {
	return strings.EqualFold(metadataString(latestDeliveryPlanApproval(plan), "status"), "approved")
}

// GetExecutingDeliveryPlan permits the confirmation-to-dispatch window without bypassing approval.
func (s *Service) GetExecutingDeliveryPlan(ctx context.Context, p domainidentity.Principal, id string) (domaindelivery.DeliveryPlan, error) {
	plan, err := s.GetDeliveryPlan(ctx, p, id)
	if err != nil {
		return plan, err
	}
	if (plan.Status != domaindelivery.DeliveryPlanStatusConfirming && plan.Status != domaindelivery.DeliveryPlanStatusConfirmed) || (plan.RequiresApproval && !deliveryPlanApprovalGranted(plan)) {
		return domaindelivery.DeliveryPlan{}, apperrors.ErrConflict
	}
	if err := s.authorizeApplicationDeliveryAction(ctx, p, plan.ApplicationEnvironmentID, plan.Action); err != nil {
		return domaindelivery.DeliveryPlan{}, err
	}
	if err := s.validateServiceReferenceImpact(ctx, p, plan); err != nil {
		return domaindelivery.DeliveryPlan{}, err
	}
	return plan, nil
}

// GetConfirmedDeliveryPlan is used by native controls of an existing execution.
// Publication impact must still be current for these write controls.
func (s *Service) GetConfirmedDeliveryPlan(ctx context.Context, principal domainidentity.Principal, planID string) (domaindelivery.DeliveryPlan, error) {
	plan, err := s.GetConfirmedDeliveryObservationPlan(ctx, principal, planID)
	if err != nil {
		return domaindelivery.DeliveryPlan{}, err
	}
	if err := s.validateServiceReferenceImpact(ctx, principal, plan); err != nil {
		return domaindelivery.DeliveryPlan{}, err
	}
	return plan, nil
}

// GetConfirmedDeliveryObservationPlan permits read-only observation of an existing
// execution. It retains current application/environment authorization and approval;
// publication impact is checked separately by callers that authorize writes.
func (s *Service) GetConfirmedDeliveryObservationPlan(ctx context.Context, principal domainidentity.Principal, planID string) (domaindelivery.DeliveryPlan, error) {
	plan, err := s.GetDeliveryPlan(ctx, principal, planID)
	if err != nil {
		return domaindelivery.DeliveryPlan{}, err
	}
	if plan.Status != domaindelivery.DeliveryPlanStatusConfirmed || plan.RequiresApproval && !deliveryPlanApprovalGranted(plan) {
		return domaindelivery.DeliveryPlan{}, fmt.Errorf("%w: execution requires its confirmed approved delivery plan", apperrors.ErrConflict)
	}
	return plan, nil
}

func (s *Service) authorizeDeliveryPlanApprover(ctx context.Context, principal domainidentity.Principal, plan domaindelivery.DeliveryPlan) error {
	if plan.TemplateCandidateID != "" {
		if s.templateUpdates == nil {
			return apperrors.ErrConflict
		}
		return s.templateUpdates.AuthorizeApproval(ctx, principal, plan.TemplateCandidateID)
	}
	if err := s.authorizeRootPlanRead(ctx, principal, plan); err != nil {
		return err
	}
	binding, err := s.catalog.AuthorizeApplicationEnvironmentPermission(ctx, principal, plan.ApplicationEnvironmentID, appaccess.PermDeliveryApplicationEnvApprove)
	if err != nil {
		return err
	}
	return authorizeDeliveryApproverRoles(principal, binding.ReleasePolicy.ApproverRoles)
}

func (s *Service) DeliveryActionRequiresApproval(ctx context.Context, principal domainidentity.Principal, applicationID, applicationEnvironmentID string) (bool, error) {
	app, err := s.applications.Get(ctx, principal, strings.TrimSpace(applicationID))
	if err != nil {
		return false, err
	}
	bindingID := strings.TrimSpace(applicationEnvironmentID)
	if bindingID == "" {
		return false, fmt.Errorf("%w: applicationEnvironmentId is required", apperrors.ErrInvalidArgument)
	}
	binding, err := s.catalog.GetApplicationEnvironment(ctx, principal, bindingID)
	if err != nil {
		return false, err
	}
	if binding.ApplicationID != app.ID {
		return false, fmt.Errorf("%w: application environment does not belong to application", apperrors.ErrInvalidArgument)
	}
	environment, err := s.loadDeliveryEnvironment(ctx, principal, binding)
	if err != nil {
		return false, err
	}
	return requiresApproval(binding, environment), nil
}

func (s *Service) AuthorizeDeliveryEnvironmentApproval(ctx context.Context, approver domainidentity.Principal, applicationID, applicationEnvironmentID string) error {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, approver, appaccess.PermDeliveryApplicationEnvApprove); err != nil {
		return err
	}
	bindingID := strings.TrimSpace(applicationEnvironmentID)
	if bindingID == "" {
		return fmt.Errorf("%w: applicationEnvironmentId is required", apperrors.ErrInvalidArgument)
	}
	binding, err := s.catalog.AuthorizeApplicationEnvironmentPermission(ctx, approver, bindingID, appaccess.PermDeliveryApplicationEnvApprove)
	if err != nil {
		return err
	}
	if appID := strings.TrimSpace(applicationID); appID != "" && binding.ApplicationID != appID {
		return fmt.Errorf("%w: application environment does not belong to application", apperrors.ErrInvalidArgument)
	}
	return authorizeDeliveryApproverRoles(approver, binding.ReleasePolicy.ApproverRoles)
}

func authorizeDeliveryApproverRoles(principal domainidentity.Principal, requiredRoles []string) error {
	if len(requiredRoles) == 0 {
		return nil
	}
	for _, required := range requiredRoles {
		for _, role := range principal.Roles {
			if strings.EqualFold(strings.TrimSpace(required), strings.TrimSpace(role)) {
				return nil
			}
		}
	}
	return fmt.Errorf("%w: principal is not assigned an approver role", apperrors.ErrAccessDenied)
}

func (s *Service) recordDeliveryPlanApproval(ctx context.Context, principal domainidentity.Principal, plan domaindelivery.DeliveryPlan, status, comment string) {
	meta := requestctx.FromContext(ctx)
	metadata := map[string]any{"planId": plan.ID, "approvalStatus": status, "comment": strings.TrimSpace(comment)}
	if s.audit != nil {
		_ = s.audit.Record(ctx, domainaudit.Entry{ActorID: principal.UserID, ActorName: principal.UserName, Roles: principal.Roles, Teams: principal.Teams, ResourceKind: "DeliveryPlan", ResourceName: plan.ID, Action: "delivery.plan.approval", Result: "success", Summary: "delivery plan approval " + status, RequestPath: meta.Path, RequestMethod: meta.Method, RequestID: meta.RequestID, SourceIP: meta.SourceIP, Metadata: metadata})
	}
	if s.operations != nil {
		_ = s.operations.Record(ctx, operationentry.New(ctx, principal, "delivery.plan.approval", map[string]any{"resourceKind": "DeliveryPlan", "planId": plan.ID}, "success", "delivery plan approval "+status, metadata))
	}
}

func (s *Service) restoreDeliveryPlanConfirmFailure(ctx context.Context, plan domaindelivery.DeliveryPlan, cause error) error {
	plan.Status = domaindelivery.DeliveryPlanStatusDraft
	plan.UpdatedAt = time.Now().UTC()
	if _, err := s.repository.UpdateDeliveryPlan(ctx, plan); err != nil {
		return errors.Join(cause, fmt.Errorf("restore delivery plan confirmation state: %w", err))
	}
	return cause
}

func (s *Service) TriggerApplicationDeliveryAction(ctx context.Context, principal domainidentity.Principal, applicationID string, input domaindelivery.ApplicationDeliveryActionInput) (domaindelivery.ApplicationDeliveryActionResult, error) {
	action := normalizeApplicationDeliveryAction(input.Action)
	app, err := s.applications.Get(ctx, principal, strings.TrimSpace(applicationID))
	if err != nil {
		return domaindelivery.ApplicationDeliveryActionResult{}, err
	}
	bindingID := strings.TrimSpace(input.ApplicationEnvironmentID)
	if bindingID == "" {
		return domaindelivery.ApplicationDeliveryActionResult{}, fmt.Errorf("%w: applicationEnvironmentId is required", apperrors.ErrInvalidArgument)
	}
	binding, err := s.catalog.GetApplicationEnvironment(ctx, principal, bindingID)
	if err != nil {
		return domaindelivery.ApplicationDeliveryActionResult{}, err
	}
	if binding.ApplicationID != app.ID {
		return domaindelivery.ApplicationDeliveryActionResult{}, fmt.Errorf("%w: application environment does not belong to application", apperrors.ErrInvalidArgument)
	}
	environment, err := s.loadDeliveryEnvironment(ctx, principal, binding)
	if err != nil {
		return domaindelivery.ApplicationDeliveryActionResult{}, err
	}
	if err := validateDeliveryActionFloor(ctx, binding, environment, input, action); err != nil {
		return domaindelivery.ApplicationDeliveryActionResult{}, err
	}
	targets, err := selectReleaseTargets(binding, input.TargetID, input.TargetIDs)
	if err != nil {
		return domaindelivery.ApplicationDeliveryActionResult{}, err
	}
	if action != domaindelivery.ApplicationDeliveryActionBuild && len(targets) == 0 {
		return domaindelivery.ApplicationDeliveryActionResult{}, fmt.Errorf("%w: no enabled release target is configured", apperrors.ErrInvalidArgument)
	}
	if err := s.authorizeApplicationDeliveryAction(ctx, principal, binding.ID, action); err != nil {
		return domaindelivery.ApplicationDeliveryActionResult{}, err
	}
	if err := s.validateReferenceTrigger(ctx, principal, app.ID, binding.ID); err != nil {
		return domaindelivery.ApplicationDeliveryActionResult{}, err
	}
	result := domaindelivery.ApplicationDeliveryActionResult{
		Action:                   action,
		ApplicationID:            app.ID,
		ApplicationEnvironmentID: binding.ID,
		Target:                   firstTarget(targets),
		Targets:                  targets,
	}
	if err := s.validateExecutionDeploymentBundle(ctx, binding, environment, targets, action); err != nil {
		return result, err
	}
	if err := s.validateManifestDelivery(ctx, principal, app.ID, binding.ID, targets, input); err != nil {
		return result, err
	}
	if err := s.validateHelmDelivery(ctx, principal, targets, input); err != nil {
		return result, err
	}
	if err := s.validateDockerDelivery(ctx, principal, targets, input); err != nil {
		return result, err
	}
	return s.executeApplicationDeliveryAction(ctx, principal, app, binding, targets, input, result)
}

func validateDeliveryActionFloor(ctx context.Context, binding domaincatalog.ApplicationEnvironment, environment domaincatalog.Environment, input domaindelivery.ApplicationDeliveryActionInput, action domaindelivery.ApplicationDeliveryActionKind) error {
	floor := domaincatalog.EffectiveFloorPolicy(environment, binding)
	if floor.RequireApproval && !input.ApprovalGranted {
		return apperrors.NewBusiness(apperrors.ErrInvalidArgument, "floor_policy_violation", "Delivery approval is required.", "交付执行前必须获得审批。")
	}
	if action == domaindelivery.ApplicationDeliveryActionBuild || action == domaindelivery.ApplicationDeliveryActionVerify ||
		!hasDeliveryFloor(floor) {
		return nil
	}
	plan, ok := ctx.Value(referenceExecutionPlanKey{}).(domaindelivery.DeliveryPlan)
	if !ok || plan.ApplicationID != binding.ApplicationID || plan.ApplicationEnvironmentID != binding.ID || plan.Action != action {
		return apperrors.NewBusiness(apperrors.ErrInvalidArgument, "floor_policy_violation", "A governed delivery plan is required for this action.", "此操作必须通过受治理的交付计划执行。")
	}
	recorded, err := recordedDeliveryPlanFloor(plan)
	if err != nil {
		return err
	}
	recorded.RequireApproval = recorded.RequireApproval || plan.RequiresApproval
	return tightenedFloorError(floor, recorded)
}

func hasDeliveryFloor(floor sohaapi.DeliveryFloorPolicy) bool {
	return floor.RequireApproval || floor.RequirePreflight || floor.RequireSignedBundle ||
		len(floor.RequiredTestPlanIDs) > 0 || len(floor.RequiredTestPlanKeys) > 0
}

func tightenedFloorError(floor, recorded sohaapi.DeliveryFloorPolicy) error {
	missingEN, missingZH := missingTightenedFloorGates(floor, recorded)
	if len(missingEN) == 0 {
		return nil
	}
	return apperrors.NewBusiness(apperrors.ErrInvalidArgument, "floor_policy_tightened",
		fmt.Sprintf("The delivery floor tightened after plan freeze (changed: %s). Create a new delivery plan and obtain approval if required.", strings.Join(missingEN, ", ")),
		fmt.Sprintf("交付计划冻结后环境安全下限已收紧（变更：%s），请重新生成交付计划，必要时重新审批。", strings.Join(missingZH, "、")))
}

func missingTightenedFloorGates(floor, recorded sohaapi.DeliveryFloorPolicy) ([]string, []string) {
	var en, zh []string
	if floor.RequireApproval && !recorded.RequireApproval {
		en = append(en, "approval")
		zh = append(zh, "人工审批")
	}
	if floor.RequirePreflight && !recorded.RequirePreflight {
		en = append(en, "preflight")
		zh = append(zh, "配置预检")
	}
	if floor.RequireSignedBundle && !recorded.RequireSignedBundle {
		en = append(en, "signed bundle")
		zh = append(zh, "签名制品")
	}
	for _, id := range floor.RequiredTestPlanIDs {
		if !slices.Contains(recorded.RequiredTestPlanIDs, id) {
			en = append(en, fmt.Sprintf("test plan %s", id))
			zh = append(zh, fmt.Sprintf("测试计划 %s", id))
		}
	}
	for _, key := range floor.RequiredTestPlanKeys {
		if !slices.Contains(recorded.RequiredTestPlanKeys, key) {
			en = append(en, fmt.Sprintf("plan_key %s", key))
			zh = append(zh, fmt.Sprintf("测试计划键 %s", key))
		}
	}
	for _, id := range recorded.AllowedTestSourceEnvIDs {
		if !slices.Contains(floor.AllowedTestSourceEnvIDs, id) {
			en = append(en, fmt.Sprintf("test source environment %s removed", id))
			zh = append(zh, fmt.Sprintf("测试来源环境 %s 已移除", id))
		}
	}
	return en, zh
}

func (s *Service) executeApplicationDeliveryAction(
	ctx context.Context,
	principal domainidentity.Principal,
	app domainapp.App,
	binding domaincatalog.ApplicationEnvironment,
	targets []domaincatalog.ReleaseTarget,
	input domaindelivery.ApplicationDeliveryActionInput,
	result domaindelivery.ApplicationDeliveryActionResult,
) (domaindelivery.ApplicationDeliveryActionResult, error) {
	action := result.Action
	switch action {
	case domaindelivery.ApplicationDeliveryActionBuild:
		buildRecord, buildErr := s.triggerApplicationBuild(ctx, principal, app, binding, input)
		if buildErr != nil {
			return result, buildErr
		}
		result.Build = &buildRecord
		applyBuildRelatedIDs(&result, buildRecord)
	case domaindelivery.ApplicationDeliveryActionDeploy:
		return s.executeApplicationDeploy(ctx, principal, app, binding, targets, input, result)
	case domaindelivery.ApplicationDeliveryActionWorkflow:
		for _, target := range targets {
			run, runErr := s.workflows.Trigger(ctx, principal, workflowInputForDeliveryAction(app, binding, &target, input, action, false))
			if runErr != nil {
				return result, runErr
			}
			appendWorkflowResult(&result, run)
		}
	case domaindelivery.ApplicationDeliveryActionBuildDeploy:
		if err := requireDeliveryWorkflowTemplate(binding, "workflow template is required"); err != nil {
			return domaindelivery.ApplicationDeliveryActionResult{}, err
		}
		for _, target := range targets {
			run, runErr := s.workflows.Trigger(ctx, principal, workflowInputForDeliveryAction(app, binding, &target, input, action, false))
			if runErr != nil {
				return result, runErr
			}
			appendWorkflowResult(&result, run)
		}
	case domaindelivery.ApplicationDeliveryActionVerify:
		if err := requireDeliveryWorkflowTemplate(binding, "workflow template is required"); err != nil {
			return domaindelivery.ApplicationDeliveryActionResult{}, err
		}
		for _, target := range targets {
			run, runErr := s.workflows.TriggerValidation(ctx, principal, workflowInputForDeliveryAction(app, binding, &target, input, action, true))
			if runErr != nil {
				return result, runErr
			}
			appendWorkflowResult(&result, run)
		}
	case domaindelivery.ApplicationDeliveryActionRollback:
		if err := requireDeliveryWorkflowTemplate(binding, "rollback workflow template is required"); err != nil {
			return domaindelivery.ApplicationDeliveryActionResult{}, err
		}
		for _, target := range targets {
			run, runErr := s.workflows.TriggerRollback(ctx, principal, workflowInputForDeliveryAction(app, binding, &target, input, action, false))
			if runErr != nil {
				return result, runErr
			}
			appendWorkflowResult(&result, run)
		}
	default:
		return domaindelivery.ApplicationDeliveryActionResult{}, fmt.Errorf("%w: unsupported application delivery action %q", apperrors.ErrInvalidArgument, action)
	}
	return result, nil
}

func (s *Service) executeApplicationDeploy(ctx context.Context, principal domainidentity.Principal, app domainapp.App, binding domaincatalog.ApplicationEnvironment, targets []domaincatalog.ReleaseTarget, input domaindelivery.ApplicationDeliveryActionInput, result domaindelivery.ApplicationDeliveryActionResult) (domaindelivery.ApplicationDeliveryActionResult, error) {
	for _, target := range targets {
		if target.WorkloadKind != "CustomResource" && (target.ExecutorKind == "manifest_ssa" || target.Helm != nil || target.Docker != nil) {
			if _, err := s.verifyManagedImportTargetLiveIdentity(ctx, principal, target); err != nil {
				return result, err
			}
		}
		if target.Docker != nil {
			if err := s.applyDockerDelivery(ctx, principal, target.ID, input, &result); err != nil {
				return result, err
			}
			continue
		}
		if target.Helm != nil {
			if err := s.applyHelmDelivery(ctx, principal, target.ID, input, &result); err != nil {
				return result, err
			}
			continue
		}
		if target.ExecutorKind == "manifest_ssa" {
			if err := s.applyManifestDelivery(ctx, principal, target.ID, input.ManifestSnapshots, &result); err != nil {
				return result, err
			}
			continue
		}
		if packagePreflightTarget(target) {
			return result, fmt.Errorf("%w: %s targets must execute via delivery batch or dedicated runtime endpoint", apperrors.ErrUnsupportedOperation, target.ExecutorKind)
		}
		releaseRecord, err := s.triggerApplicationRelease(ctx, principal, app, binding, target, input)
		if err != nil {
			return result, err
		}
		result.Releases = append(result.Releases, releaseRecord)
		if result.Release == nil {
			result.Release = &result.Releases[0]
		}
		applyReleaseRelatedIDs(&result, releaseRecord)
	}
	return result, nil
}

func requireDeliveryWorkflowTemplate(binding domaincatalog.ApplicationEnvironment, message string) error {
	if binding.WorkflowTemplate == nil || len(binding.WorkflowTemplate.Definition) == 0 {
		return fmt.Errorf("%w: %s", apperrors.ErrInvalidArgument, message)
	}
	return nil
}

func normalizeApplicationDeliveryAction(action domaindelivery.ApplicationDeliveryActionKind) domaindelivery.ApplicationDeliveryActionKind {
	normalized := domaindelivery.ApplicationDeliveryActionKind(strings.TrimSpace(string(action)))
	if normalized == "" {
		return domaindelivery.ApplicationDeliveryActionBuildDeploy
	}
	return normalized
}

func (s *Service) authorizeApplicationDeliveryAction(ctx context.Context, principal domainidentity.Principal, bindingID string, action domaindelivery.ApplicationDeliveryActionKind) error {
	permissionKeys := []string{}
	switch action {
	case domaindelivery.ApplicationDeliveryActionBuild:
		permissionKeys = append(permissionKeys, appaccess.PermDeliveryBuildsTrigger)
	case domaindelivery.ApplicationDeliveryActionDeploy:
		permissionKeys = append(permissionKeys, appaccess.PermDeliveryReleasesTrigger)
	case domaindelivery.ApplicationDeliveryActionWorkflow, domaindelivery.ApplicationDeliveryActionVerify, domaindelivery.ApplicationDeliveryActionRollback:
		permissionKeys = append(permissionKeys, appaccess.PermDeliveryWorkflowsTrigger)
	case domaindelivery.ApplicationDeliveryActionBuildDeploy:
		permissionKeys = append(permissionKeys, appaccess.PermDeliveryBuildsTrigger, appaccess.PermDeliveryWorkflowsTrigger)
	default:
		return fmt.Errorf("%w: unsupported application delivery action %q", apperrors.ErrInvalidArgument, action)
	}
	if s.catalog == nil {
		return fmt.Errorf("%w: application environment scope unavailable", apperrors.ErrAccessDenied)
	}
	for _, permissionKey := range permissionKeys {
		if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, permissionKey); err != nil {
			return err
		}
		if _, err := s.catalog.AuthorizeApplicationEnvironmentPermission(ctx, principal, bindingID, permissionKey); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) triggerApplicationBuild(ctx context.Context, principal domainidentity.Principal, app domainapp.App, binding domaincatalog.ApplicationEnvironment, input domaindelivery.ApplicationDeliveryActionInput) (domainbuild.Record, error) {
	buildSourceID, _, refType, refName, imageTag := resolveDeliveryBuildDefaults(app, binding, input)
	return s.builds.Trigger(ctx, principal, domainbuild.TriggerInput{
		ApplicationID:            app.ID,
		ApplicationEnvironmentID: binding.ID,
		BuildSourceID:            buildSourceID,
		RefType:                  refType,
		RefName:                  refName,
		RepositoryRefs:           input.RepositoryRefs,
		ImageTag:                 imageTag,
		BuildArgs:                mergeActionMaps(binding.BuildPolicy.BuildArgs, input.BuildArgs),
		Variables:                mergeActionMaps(binding.BuildPolicy.Variables, input.Variables),
	})
}

func (s *Service) triggerApplicationRelease(ctx context.Context, principal domainidentity.Principal, app domainapp.App, binding domaincatalog.ApplicationEnvironment, target domaincatalog.ReleaseTarget, input domaindelivery.ApplicationDeliveryActionInput) (domainrelease.Record, error) {
	uid, err := s.verifyManagedImportTargetLiveIdentity(ctx, principal, target)
	if err != nil {
		return domainrelease.Record{}, err
	}
	if uid != "" && target.WorkloadKind != "Deployment" {
		return domainrelease.Record{}, fmt.Errorf("%w: use a Manifest delivery target for %s", apperrors.ErrUnsupportedOperation, target.WorkloadKind)
	}
	if uid != "" {
		ctx = context.WithValue(ctx, expectedResourceUIDKey{}, uid)
		ctx = domainrelease.WithExpectedResourceUID(ctx, uid)
	}
	_, buildSource, _, _, imageTag := resolveDeliveryBuildDefaults(app, binding, input)
	bundleID := firstNonEmpty(input.ReleaseBundleID, metadataString(input.Variables, "releaseBundleId"))
	image := resolveDeliveryImageRef(app, buildSource, imageTag)
	pinned := false
	if plan, ok := executingDeploymentPlan(ctx, app.ID, binding.ID); ok {
		bundleID = plan.ReleaseBundleID
		auth := domainrelease.InternalReleaseAuthorization{
			PlanID: plan.ID, ApplicationID: plan.ApplicationID, ApplicationEnvironmentID: plan.ApplicationEnvironmentID,
			TargetID: target.ID, ReleaseBundleID: bundleID,
		}
		if nativeDeploymentTarget(target) {
			auth.ImmutableImage = metadataString(plan.Impact, "frozenDeploymentImage")
			auth.ArtifactDigest = metadataString(plan.Impact, "frozenDeploymentDigest")
			if auth.ImmutableImage != "" {
				image = auth.ImmutableImage
				pinned = true
			}
		}
		ctx = domainrelease.WithInternalAuthorization(ctx, auth)
	}
	if target.TargetKind != "helm_release" && imageTag == "" && !pinned {
		return domainrelease.Record{}, fmt.Errorf("%w: imageTag or defaultTag is required", apperrors.ErrInvalidArgument)
	}
	return s.releases.Trigger(ctx, principal, domainrelease.TriggerInput{
		ApplicationID:            app.ID,
		ApplicationEnvironmentID: binding.ID,
		ReleaseBundleID:          bundleID,
		ClusterID:                target.ClusterID,
		Namespace:                target.Namespace,
		DeploymentName:           target.WorkloadName,
		ContainerName:            firstNonEmpty(input.ContainerName, target.ContainerName),
		ImageTag:                 imageTag,
		Image:                    image,
		ReleaseName:              firstNonEmpty(input.ReleaseName, imageTag, binding.ID),
		ActionKind:               actionKindForBinding(binding, domaincatalog.Environment{}),
		ValuesContent:            input.ValuesContent,
	})
}

func workflowInputForDeliveryAction(app domainapp.App, binding domaincatalog.ApplicationEnvironment, target *domaincatalog.ReleaseTarget, input domaindelivery.ApplicationDeliveryActionInput, action domaindelivery.ApplicationDeliveryActionKind, validationOnly bool) domainworkflow.Input {
	workflowName := workflowTemplateName(binding)
	if workflowName == "" {
		workflowName = "build-release-verify"
	}
	buildSourceID, _, refType, refName, imageTag := resolveDeliveryBuildDefaults(app, binding, input)
	resolvedTarget := domaincatalog.ReleaseTarget{}
	if target != nil {
		resolvedTarget = *target
	}
	variables := mergeActionMaps(binding.BuildPolicy.Variables, input.Variables)
	if strings.TrimSpace(input.ReleaseBundleID) != "" {
		variables["releaseBundleId"] = strings.TrimSpace(input.ReleaseBundleID)
	}
	return domainworkflow.Input{
		ApplicationID:            app.ID,
		ApplicationEnvironmentID: binding.ID,
		WorkflowName:             workflowName,
		ClusterID:                resolvedTarget.ClusterID,
		Namespace:                resolvedTarget.Namespace,
		DeploymentName:           resolvedTarget.WorkloadName,
		BuildSourceID:            buildSourceID,
		RefType:                  refType,
		RefName:                  refName,
		RepositoryRefs:           input.RepositoryRefs,
		ImageTag:                 imageTag,
		ReleaseName:              firstNonEmpty(input.ReleaseName, imageTag, binding.ID),
		ContainerName:            firstNonEmpty(input.ContainerName, resolvedTarget.ContainerName),
		Variables:                variables,
		BuildArgs:                mergeActionMaps(binding.BuildPolicy.BuildArgs, input.BuildArgs),
		TriggerBuild:             action == domaindelivery.ApplicationDeliveryActionBuildDeploy || action == domaindelivery.ApplicationDeliveryActionWorkflow,
		TriggerRelease:           action == domaindelivery.ApplicationDeliveryActionBuildDeploy,
		ValidationOnly:           validationOnly,
		RollbackOnly:             action == domaindelivery.ApplicationDeliveryActionRollback,
	}
}

func resolveDeliveryBuildDefaults(app domainapp.App, binding domaincatalog.ApplicationEnvironment, input domaindelivery.ApplicationDeliveryActionInput) (string, *domainapp.BuildSource, string, string, string) {
	buildSourceID := firstNonEmpty(input.BuildSourceID, binding.BuildPolicy.SourceID)
	buildSource := resolveBuildSource(app, buildSourceID)
	if buildSourceID == "" && buildSource != nil {
		buildSourceID = strings.TrimSpace(buildSource.ID)
	}
	refType := firstNonEmpty(input.RefType, binding.BuildPolicy.RefType, "branch")
	refName := firstNonEmpty(input.RefName, binding.BuildPolicy.RefValue, app.DefaultBranch, "main")
	imageTag := firstNonEmpty(input.ImageTag)
	if imageTag == "" && buildSource != nil {
		imageTag = strings.TrimSpace(buildSource.DefaultTag)
	}
	if imageTag == "" {
		imageTag = strings.TrimSpace(app.DefaultTag)
	}
	return buildSourceID, buildSource, refType, refName, imageTag
}

func resolveDeliveryImageRef(app domainapp.App, source *domainapp.BuildSource, imageTag string) string {
	base := strings.TrimSpace(app.BuildImage)
	if source != nil && strings.TrimSpace(source.BuildImage) != "" {
		base = strings.TrimSpace(source.BuildImage)
	}
	if base == "" {
		return ""
	}
	if strings.TrimSpace(imageTag) == "" {
		return base
	}
	return fmt.Sprintf("%s:%s", base, strings.TrimSpace(imageTag))
}

func selectReleaseTargets(binding domaincatalog.ApplicationEnvironment, targetID string, targetIDs []string) ([]domaincatalog.ReleaseTarget, error) {
	requested := uniqueStrings(append(append([]string(nil), targetIDs...), targetID))
	if len(requested) == 0 {
		for _, item := range binding.Targets {
			if item.Enabled {
				return []domaincatalog.ReleaseTarget{item}, nil
			}
		}
		return nil, nil
	}
	byID := make(map[string]domaincatalog.ReleaseTarget, len(binding.Targets))
	for _, item := range binding.Targets {
		byID[item.ID] = item
	}
	selected := make([]domaincatalog.ReleaseTarget, 0, len(requested))
	for _, id := range requested {
		item, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("%w: release target %q not found", apperrors.ErrInvalidArgument, id)
		}
		if !item.Enabled {
			return nil, fmt.Errorf("%w: release target %q is disabled", apperrors.ErrInvalidArgument, id)
		}
		selected = append(selected, item)
	}
	return selected, nil
}

func firstTarget(targets []domaincatalog.ReleaseTarget) *domaincatalog.ReleaseTarget {
	if len(targets) == 0 {
		return nil
	}
	return &targets[0]
}

func firstTargetID(targets []domaincatalog.ReleaseTarget, fallback string) string {
	if target := firstTarget(targets); target != nil {
		return target.ID
	}
	return strings.TrimSpace(fallback)
}

func targetIDs(targets []domaincatalog.ReleaseTarget, fallback []string) []string {
	if len(targets) == 0 {
		return uniqueStrings(fallback)
	}
	ids := make([]string, 0, len(targets))
	for _, target := range targets {
		ids = append(ids, target.ID)
	}
	return ids
}

func (s *Service) environmentForBinding(ctx context.Context, principal domainidentity.Principal, binding domaincatalog.ApplicationEnvironment) domaincatalog.Environment {
	environments, err := s.catalog.ListEnvironments(ctx, principal)
	if err != nil {
		return domaincatalog.Environment{ID: binding.EnvironmentID, Key: binding.EnvironmentKey}
	}
	for _, item := range environments {
		if item.ID == binding.EnvironmentID {
			return item
		}
	}
	return domaincatalog.Environment{ID: binding.EnvironmentID, Key: binding.EnvironmentKey}
}

func deliveryPlanTargetSummary(targets []domaincatalog.ReleaseTarget) string {
	if len(targets) == 0 {
		return ""
	}
	summaries := make([]string, 0, len(targets))
	for _, target := range targets {
		summaries = append(summaries, strings.Join([]string{
			strings.TrimSpace(target.ClusterID),
			strings.TrimSpace(target.Namespace),
			strings.TrimSpace(target.WorkloadName),
		}, " / "))
	}
	return strings.Join(summaries, "; ")
}

func deliveryPlanRiskLevel(action domaindelivery.ApplicationDeliveryActionKind, environment domaincatalog.Environment, requiresApproval bool) string {
	if action == domaindelivery.ApplicationDeliveryActionRollback || environment.IsProduction || requiresApproval {
		return "high"
	}
	switch action {
	case domaindelivery.ApplicationDeliveryActionBuild:
		return "low"
	case domaindelivery.ApplicationDeliveryActionVerify:
		return "medium"
	default:
		return "medium"
	}
}

func deliveryPlanRollbackStrategy(action domaindelivery.ApplicationDeliveryActionKind, binding domaincatalog.ApplicationEnvironment) string {
	switch action {
	case domaindelivery.ApplicationDeliveryActionBuild:
		return "Build only; no runtime rollback required."
	case domaindelivery.ApplicationDeliveryActionVerify:
		return "Verification only; retry validation after fixing evidence gaps."
	case domaindelivery.ApplicationDeliveryActionRollback:
		return "Rollback workflow uses the selected release bundle or previous runtime image."
	default:
		if binding.ReleasePolicy.AutoRollback {
			return "Auto rollback is enabled by release policy; confirm previous release bundle before manual rollback."
		}
		return "Use rollback context and previous release bundle if validation or rollout fails."
	}
}

func deliveryPlanImpact(app domainapp.App, binding domaincatalog.ApplicationEnvironment, environment domaincatalog.Environment, target *domaincatalog.ReleaseTarget, input domaindelivery.DeliveryPlanInput) map[string]any {
	impact := map[string]any{
		"applicationId":            app.ID,
		"applicationName":          app.Name,
		"applicationEnvironmentId": binding.ID,
		"environmentId":            binding.EnvironmentID,
		"environmentKey":           firstNonEmpty(environment.Key, binding.EnvironmentKey),
		"action":                   string(input.Action),
		"buildSourceId":            firstNonEmpty(input.BuildSourceID, binding.BuildPolicy.SourceID),
		"workflowTemplateId":       binding.WorkflowTemplateID,
		"requiresApproval":         input.RequiresApproval,
	}
	if strings.TrimSpace(input.RefName) != "" {
		impact["ref"] = map[string]any{"type": firstNonEmpty(input.RefType, "branch"), "name": strings.TrimSpace(input.RefName)}
	}
	if target != nil {
		impact["target"] = map[string]any{
			"id":           target.ID,
			"clusterId":    target.ClusterID,
			"namespace":    target.Namespace,
			"workloadKind": target.WorkloadKind,
			"workloadName": target.WorkloadName,
			"container":    firstNonEmpty(input.ContainerName, target.ContainerName),
		}
	}
	return impact
}

func (s *Service) deliveryBlueprintUsage(ctx context.Context, principal domainidentity.Principal, blueprint domaindelivery.DeliveryBlueprint) (domaincatalog.TemplateUsageSummary, error) {
	templateID := strings.TrimSpace(blueprint.ID)
	if templateID == "" {
		return domaincatalog.TemplateUsageSummary{}, fmt.Errorf("%w: blueprintID is required", apperrors.ErrInvalidArgument)
	}
	apps, err := s.applications.List(ctx, principal, domainapp.Filter{Limit: 500})
	if err != nil {
		return domaincatalog.TemplateUsageSummary{}, err
	}
	bindings, err := s.catalog.ListApplicationEnvironments(ctx, principal)
	if err != nil {
		return domaincatalog.TemplateUsageSummary{}, err
	}
	environments, err := s.catalog.ListEnvironments(ctx, principal)
	if err != nil {
		return domaincatalog.TemplateUsageSummary{}, err
	}
	envByID := mapDeliveryEnvironmentsByID(environments)
	matchedApps := matchedBlueprintApplications(apps, blueprint)
	matchedAppIDs := make(map[string]struct{}, len(matchedApps))
	for _, app := range matchedApps {
		matchedAppIDs[app.ID] = struct{}{}
	}
	summary := domaincatalog.TemplateUsageSummary{
		TemplateKind:         domaincatalog.TemplateUsageKindBlueprint,
		TemplateID:           templateID,
		Applications:         make([]domaincatalog.TemplateUsageApplication, 0, len(matchedApps)),
		Bindings:             []domaincatalog.TemplateUsageBinding{},
		BuildSources:         []domaincatalog.TemplateUsageBuildSource{},
		FileKindCounts:       blueprintFileKindCounts(blueprint.Files),
		LastExecutionSummary: map[string]any{},
	}
	for _, app := range matchedApps {
		summary.Applications = append(summary.Applications, deliveryTemplateUsageApplication(app))
		for _, source := range app.BuildSources {
			summary.BuildSources = append(summary.BuildSources, domaincatalog.TemplateUsageBuildSource{
				ApplicationID:   app.ID,
				BuildSourceID:   source.ID,
				BuildSourceName: source.Name,
				Application:     deliveryTemplateUsageApplication(app),
				BindingCount:    bindingCountForApplication(bindings, app.ID),
				RiskLevel:       domaincatalog.TemplateUsageRiskLow,
			})
		}
	}
	environmentIDs := map[string]struct{}{}
	for _, binding := range bindings {
		if _, ok := matchedAppIDs[binding.ApplicationID]; !ok {
			continue
		}
		env := envByID[binding.EnvironmentID]
		requiresApproval := requiresApproval(binding, env)
		risk := deliveryBindingUsageRisk(env, requiresApproval, len(binding.Targets))
		app := appByID(matchedApps, binding.ApplicationID)
		summary.Bindings = append(summary.Bindings, domaincatalog.TemplateUsageBinding{
			ID:               binding.ID,
			ApplicationID:    binding.ApplicationID,
			EnvironmentID:    binding.EnvironmentID,
			EnvironmentKey:   firstNonEmpty(strings.TrimSpace(binding.EnvironmentKey), env.Key),
			RequiresApproval: requiresApproval,
			TargetCount:      len(binding.Targets),
			RiskLevel:        risk,
			Application:      deliveryTemplateUsageApplication(app),
			Environment:      deliveryTemplateUsageEnvironment(env),
		})
		if binding.EnvironmentID != "" {
			environmentIDs[binding.EnvironmentID] = struct{}{}
		}
		if env.IsProduction {
			summary.ProductionEnvironmentCount++
		}
		if requiresApproval {
			summary.ApprovalBindingCount++
		}
		summary.TargetCount += len(binding.Targets)
	}
	summary.ApplicationCount = len(matchedApps)
	summary.EnvironmentCount = len(environmentIDs)
	summary.UsageCount = summary.ApplicationCount
	finalizeDeliveryTemplateUsageSummary(&summary, len(blueprint.EnvironmentBindings), len(blueprint.Files))
	summary.LastExecutionSummary = s.deliveryBlueprintRuntimeSummary(ctx, principal, matchedApps, summary.Bindings, summary.BuildSources)
	return summary, nil
}

func matchedBlueprintApplications(apps []domainapp.App, blueprint domaindelivery.DeliveryBlueprint) []domainapp.App {
	key := strings.TrimSpace(blueprint.ApplicationDraft.Key)
	name := strings.TrimSpace(blueprint.ApplicationDraft.Name)
	out := make([]domainapp.App, 0)
	for _, app := range apps {
		if key != "" && strings.TrimSpace(app.Key) == key {
			out = append(out, app)
			continue
		}
		if key == "" && name != "" && strings.TrimSpace(app.Name) == name {
			out = append(out, app)
		}
	}
	return out
}

func blueprintFileKindCounts(files []domaindelivery.BlueprintFileTemplate) map[string]int {
	if len(files) == 0 {
		return nil
	}
	counts := make(map[string]int)
	for _, file := range files {
		kind := firstNonEmpty(strings.TrimSpace(file.Kind), "other")
		counts[kind]++
	}
	return counts
}

func mapDeliveryEnvironmentsByID(items []domaincatalog.Environment) map[string]domaincatalog.Environment {
	out := make(map[string]domaincatalog.Environment, len(items))
	for _, item := range items {
		out[item.ID] = item
	}
	return out
}

func appByID(items []domainapp.App, id string) domainapp.App {
	for _, item := range items {
		if item.ID == id {
			return item
		}
	}
	return domainapp.App{ID: id}
}

func bindingCountForApplication(bindings []domaincatalog.ApplicationEnvironment, applicationID string) int {
	count := 0
	for _, binding := range bindings {
		if binding.ApplicationID == applicationID {
			count++
		}
	}
	return count
}

func deliveryTemplateUsageApplication(app domainapp.App) domaincatalog.TemplateUsageApplication {
	return domaincatalog.TemplateUsageApplication{
		ID:             app.ID,
		Name:           app.Name,
		Key:            app.Key,
		BusinessLineID: app.BusinessLineID,
		Group:          app.Group,
	}
}

func deliveryTemplateUsageEnvironment(env domaincatalog.Environment) domaincatalog.TemplateUsageEnvironment {
	return domaincatalog.TemplateUsageEnvironment{
		ID:               env.ID,
		Key:              env.Key,
		Name:             env.Name,
		IsProduction:     env.IsProduction,
		RequiresApproval: env.RequiresApproval,
	}
}

func deliveryBindingUsageRisk(env domaincatalog.Environment, requiresApproval bool, targetCount int) domaincatalog.TemplateUsageRiskLevel {
	if env.IsProduction || requiresApproval {
		return domaincatalog.TemplateUsageRiskHigh
	}
	if targetCount > 1 {
		return domaincatalog.TemplateUsageRiskMedium
	}
	return domaincatalog.TemplateUsageRiskLow
}

func maxDeliveryTemplateUsageRisk(current, next domaincatalog.TemplateUsageRiskLevel) domaincatalog.TemplateUsageRiskLevel {
	if deliveryTemplateRiskWeight(next) > deliveryTemplateRiskWeight(current) {
		return next
	}
	return current
}

func deliveryTemplateRiskWeight(risk domaincatalog.TemplateUsageRiskLevel) int {
	switch risk {
	case domaincatalog.TemplateUsageRiskHigh:
		return 3
	case domaincatalog.TemplateUsageRiskMedium:
		return 2
	case domaincatalog.TemplateUsageRiskLow:
		return 1
	default:
		return 0
	}
}

func finalizeDeliveryTemplateUsageSummary(summary *domaincatalog.TemplateUsageSummary, plannedBindingCount, fileCount int) {
	risk := domaincatalog.TemplateUsageRiskLow
	for _, binding := range summary.Bindings {
		risk = maxDeliveryTemplateUsageRisk(risk, binding.RiskLevel)
	}
	for _, source := range summary.BuildSources {
		risk = maxDeliveryTemplateUsageRisk(risk, source.RiskLevel)
	}
	if summary.UsageCount == 0 {
		risk = domaincatalog.TemplateUsageRiskLow
	}
	summary.RiskLevel = risk
	reasons := make([]string, 0)
	if summary.ProductionEnvironmentCount > 0 {
		reasons = append(reasons, fmt.Sprintf("%d production environment bindings", summary.ProductionEnvironmentCount))
	}
	if summary.ApprovalBindingCount > 0 {
		reasons = append(reasons, fmt.Sprintf("%d approval-gated bindings", summary.ApprovalBindingCount))
	}
	if summary.TargetCount > summary.UsageCount && summary.TargetCount > 1 {
		reasons = append(reasons, fmt.Sprintf("%d release targets", summary.TargetCount))
	}
	if plannedBindingCount > 0 {
		reasons = append(reasons, fmt.Sprintf("%d default environment binding templates", plannedBindingCount))
	}
	if fileCount > 0 {
		reasons = append(reasons, fmt.Sprintf("%d spec file templates", fileCount))
	}
	if summary.UsageCount == 0 {
		reasons = append(reasons, "no created applications matched this blueprint")
	}
	summary.RiskReasons = reasons
	switch risk {
	case domaincatalog.TemplateUsageRiskHigh:
		summary.RecommendedAction = "copy_template_before_editing"
	case domaincatalog.TemplateUsageRiskMedium:
		summary.RecommendedAction = "review_impact_before_saving"
	default:
		summary.RecommendedAction = "save_with_standard_review"
	}
	summary.LastExecutionSummary = staticDeliveryTemplateUsageRuntimeSummary("delivery_blueprint_matched_applications", "blueprint usage is inferred from application key and application environment bindings")
}

func staticDeliveryTemplateUsageRuntimeSummary(source, note string) map[string]any {
	return map[string]any{
		"source":       source,
		"note":         note,
		"items":        []map[string]any{},
		"statusCounts": map[string]int{},
		"stateCounts":  map[string]int{},
	}
}

type deliveryTemplateUsageRuntimeCollector struct {
	source       string
	items        []map[string]any
	statusCounts map[string]int
	stateCounts  map[string]int
	kindCounts   map[string]int
	latest       map[string]any
	latestAt     time.Time
}

func newDeliveryTemplateUsageRuntimeCollector(source string) *deliveryTemplateUsageRuntimeCollector {
	return &deliveryTemplateUsageRuntimeCollector{
		source:       source,
		items:        []map[string]any{},
		statusCounts: map[string]int{},
		stateCounts:  map[string]int{},
		kindCounts:   map[string]int{},
	}
}

func (c *deliveryTemplateUsageRuntimeCollector) add(kind, id, status string, eventAt time.Time, fields map[string]any) {
	if c == nil || strings.TrimSpace(id) == "" {
		return
	}
	item := map[string]any{
		"kind":   strings.TrimSpace(kind),
		"id":     strings.TrimSpace(id),
		"status": strings.TrimSpace(status),
	}
	if !eventAt.IsZero() {
		item["observedAt"] = eventAt.Format(time.RFC3339)
	}
	for key, value := range fields {
		if value == nil {
			continue
		}
		if text, ok := value.(string); ok && strings.TrimSpace(text) == "" {
			continue
		}
		item[key] = value
	}
	statusKey := firstNonEmpty(strings.TrimSpace(status), "unknown")
	stateKey := deliveryTemplateUsageRuntimeState(statusKey)
	c.statusCounts[statusKey]++
	c.stateCounts[stateKey]++
	c.kindCounts[firstNonEmpty(strings.TrimSpace(kind), "unknown")]++
	if len(c.items) < 20 {
		c.items = append(c.items, item)
	}
	if c.latest == nil || (!eventAt.IsZero() && (c.latestAt.IsZero() || eventAt.After(c.latestAt))) {
		c.latest = item
		c.latestAt = eventAt
	}
}

func (c *deliveryTemplateUsageRuntimeCollector) summary(note string) map[string]any {
	if c == nil {
		return nil
	}
	out := map[string]any{
		"source":       c.source,
		"items":        c.items,
		"statusCounts": c.statusCounts,
		"stateCounts":  c.stateCounts,
		"kindCounts":   c.kindCounts,
	}
	if strings.TrimSpace(note) != "" {
		out["note"] = strings.TrimSpace(note)
	}
	if c.latest != nil {
		out["latest"] = c.latest
	}
	if !c.latestAt.IsZero() {
		out["latestAt"] = c.latestAt.Format(time.RFC3339)
	}
	return out
}

func deliveryTemplateUsageRuntimeState(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "completed", "complete", "succeeded", "success", "ready", "deployed":
		return "succeeded"
	case "failed", "failure", "error", "errored", "canceled", "cancelled", "callback_timeout", "timeout", "timed_out":
		return "failed"
	case "running", "dispatching", "building", "releasing", "deploying", "in_progress", "processing":
		return "running"
	case "queued", "pending", "waiting", "waiting_approval", "blocked":
		return "pending"
	default:
		if strings.TrimSpace(status) == "" {
			return "unknown"
		}
		return "unknown"
	}
}

func (s *Service) deliveryBlueprintRuntimeSummary(ctx context.Context, principal domainidentity.Principal, apps []domainapp.App, bindings []domaincatalog.TemplateUsageBinding, sources []domaincatalog.TemplateUsageBuildSource) map[string]any {
	if len(apps) == 0 {
		return staticDeliveryTemplateUsageRuntimeSummary("delivery_blueprint_matched_applications", "no created applications matched this blueprint")
	}
	collector := newDeliveryTemplateUsageRuntimeCollector("delivery_blueprint_runtime")
	for _, app := range apps {
		if strings.TrimSpace(app.ID) == "" {
			continue
		}
		if builds, err := s.builds.List(ctx, principal, domainbuild.Filter{ApplicationID: app.ID, Limit: 20}); err == nil {
			for _, build := range builds {
				collector.add("build", build.ID, build.Status, build.CreatedAt, map[string]any{
					"applicationId":            build.ApplicationID,
					"applicationEnvironmentId": metadataString(build.Metadata, "applicationEnvironmentId"),
					"buildSourceId":            metadataString(build.Metadata, "buildSourceId"),
					"releaseBundleId":          metadataString(build.Metadata, "releaseBundleId"),
					"executionTaskId":          metadataString(build.Metadata, "executionTaskId"),
					"sourceSystem":             build.SourceSystem,
				})
			}
		}
		if workflows, err := s.workflows.List(ctx, principal, app.ID, "", 20); err == nil {
			for _, run := range workflows {
				collector.add("workflow", run.ID, run.Status, parseDeliveryTemplateUsageTime(run.UpdatedAt, run.CreatedAt), map[string]any{
					"applicationId":            run.ApplicationID,
					"applicationEnvironmentId": metadataString(run.Metadata, "bindingId"),
					"workflowName":             run.WorkflowName,
					"workflowTemplateId":       metadataString(run.Metadata, "workflowTemplateId"),
				})
			}
		}
		if releases, err := s.releases.List(ctx, principal, domainrelease.Filter{ApplicationID: app.ID, Limit: 20}); err == nil {
			for _, release := range releases {
				if !deliveryReleaseMatchesUsageBindings(release, bindings) {
					continue
				}
				collector.add("release", release.ID, release.Status, release.CreatedAt, map[string]any{
					"applicationId":            release.ApplicationID,
					"applicationEnvironmentId": metadataString(release.Metadata, "applicationEnvironmentId"),
					"releaseBundleId":          metadataString(release.Metadata, "releaseBundleId"),
					"executionTaskId":          metadataString(release.Metadata, "executionTaskId"),
					"clusterId":                release.ClusterID,
					"namespace":                release.Namespace,
					"deploymentName":           release.DeploymentName,
				})
			}
		}
		if bundles, err := s.repository.ListReleaseBundles(ctx, domaindelivery.ReleaseBundleFilter{ApplicationID: app.ID, Limit: 20}); err == nil {
			for _, bundle := range bundles {
				if !deliveryBundleMatchesUsageBindings(bundle, bindings) && !deliveryBundleMatchesBuildSources(bundle, sources) {
					continue
				}
				collector.add("release_bundle", bundle.ID, bundle.Status, bundle.UpdatedAt, map[string]any{
					"applicationId":            bundle.ApplicationID,
					"applicationEnvironmentId": bundle.ApplicationEnvironmentID,
					"version":                  bundle.Version,
					"sourceType":               bundle.SourceType,
					"artifactRef":              bundle.ArtifactRef,
				})
			}
		}
		if tasks, err := s.repository.ListExecutionTasks(ctx, domaindelivery.ExecutionTaskFilter{ApplicationID: app.ID, Limit: 20}); err == nil {
			tasks = domaindelivery.PublicExecutionTasks(domaindelivery.WithOperationStates(tasks, time.Now().UTC()))
			for _, task := range tasks {
				if !deliveryTaskMatchesUsageBindings(task, bindings) && !deliveryTaskMatchesBuildSources(task, sources) {
					continue
				}
				collector.add("execution_task", task.ID, task.Status, task.UpdatedAt, map[string]any{
					"applicationId":            task.ApplicationID,
					"applicationEnvironmentId": task.ApplicationEnvironmentID,
					"releaseBundleId":          task.ReleaseBundleID,
					"taskKind":                 task.TaskKind,
					"providerKind":             task.ProviderKind,
					"operationState":           task.OperationState,
				})
			}
		}
	}
	return collector.summary("latest onboarding, build, workflow, release, and execution evidence for matched applications")
}

func deliveryReleaseMatchesUsageBindings(record domainrelease.Record, bindings []domaincatalog.TemplateUsageBinding) bool {
	bindingID := metadataString(record.Metadata, "applicationEnvironmentId")
	for _, binding := range bindings {
		if strings.TrimSpace(record.ApplicationID) != strings.TrimSpace(binding.ApplicationID) {
			continue
		}
		if bindingID != "" && bindingID == strings.TrimSpace(binding.ID) {
			return true
		}
		if bindingID == "" && strings.TrimSpace(record.ClusterID) != "" && strings.TrimSpace(record.Namespace) != "" && strings.TrimSpace(record.DeploymentName) != "" {
			return true
		}
	}
	return false
}

func deliveryBundleMatchesUsageBindings(bundle domaindelivery.ReleaseBundle, bindings []domaincatalog.TemplateUsageBinding) bool {
	for _, binding := range bindings {
		if strings.TrimSpace(bundle.ApplicationID) != strings.TrimSpace(binding.ApplicationID) {
			continue
		}
		if strings.TrimSpace(bundle.ApplicationEnvironmentID) == "" || strings.TrimSpace(bundle.ApplicationEnvironmentID) == strings.TrimSpace(binding.ID) {
			return true
		}
	}
	return false
}

func deliveryBundleMatchesBuildSources(bundle domaindelivery.ReleaseBundle, sources []domaincatalog.TemplateUsageBuildSource) bool {
	buildSourceID := metadataString(bundle.Metadata, "buildSourceId")
	if buildSourceID == "" {
		return false
	}
	for _, source := range sources {
		if strings.TrimSpace(bundle.ApplicationID) == strings.TrimSpace(source.ApplicationID) && buildSourceID == strings.TrimSpace(source.BuildSourceID) {
			return true
		}
	}
	return false
}

func deliveryTaskMatchesUsageBindings(task domaindelivery.ExecutionTask, bindings []domaincatalog.TemplateUsageBinding) bool {
	for _, binding := range bindings {
		if strings.TrimSpace(task.ApplicationID) != strings.TrimSpace(binding.ApplicationID) {
			continue
		}
		if strings.TrimSpace(task.ApplicationEnvironmentID) == "" || strings.TrimSpace(task.ApplicationEnvironmentID) == strings.TrimSpace(binding.ID) {
			return true
		}
	}
	return false
}

func deliveryTaskMatchesBuildSources(task domaindelivery.ExecutionTask, sources []domaincatalog.TemplateUsageBuildSource) bool {
	buildSourceID := metadataString(task.Payload, "buildSourceId")
	if buildSourceID == "" {
		buildSourceID = metadataString(task.Result, "buildSourceId")
	}
	if buildSourceID == "" {
		return false
	}
	for _, source := range sources {
		if strings.TrimSpace(task.ApplicationID) == strings.TrimSpace(source.ApplicationID) && buildSourceID == strings.TrimSpace(source.BuildSourceID) {
			return true
		}
	}
	return false
}

func parseDeliveryTemplateUsageTime(values ...string) time.Time {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if parsed, err := time.Parse(time.RFC3339, value); err == nil {
			return parsed
		}
	}
	return time.Time{}
}

func (s *Service) recordTemplateUsageChange(ctx context.Context, principal domainidentity.Principal, operationType, resourceKind, targetID, targetLabel, summary string, usageSnapshot map[string]any) {
	meta := requestctx.FromContext(ctx)
	auditMetadata := map[string]any{
		"targetId": targetID,
		"source":   meta.Source,
	}
	operationMetadata := map[string]any{
		"targetId": targetID,
	}
	if usageSnapshot != nil {
		auditMetadata["usageSnapshot"] = usageSnapshot
		operationMetadata["usageSnapshot"] = usageSnapshot
	}
	if s.audit != nil {
		_ = s.audit.Record(ctx, domainaudit.Entry{
			ActorID:       principal.UserID,
			ActorName:     principal.UserName,
			Roles:         principal.Roles,
			Teams:         principal.Teams,
			ResourceKind:  resourceKind,
			ResourceName:  targetLabel,
			Action:        strings.TrimPrefix(operationType, "delivery."),
			Result:        "success",
			Summary:       summary,
			RequestPath:   meta.Path,
			RequestMethod: meta.Method,
			RequestID:     meta.RequestID,
			SourceIP:      meta.SourceIP,
			Metadata:      auditMetadata,
		})
	}
	if s.operations != nil {
		_ = s.operations.Record(ctx, operationentry.New(
			ctx,
			principal,
			operationType,
			map[string]any{
				"module":       "delivery",
				"resourceKind": resourceKind,
				"targetId":     targetID,
				"targetLabel":  targetLabel,
			},
			"success",
			summary,
			operationMetadata,
		))
	}
}

func templateUsageAuditSnapshot(usage domaincatalog.TemplateUsageSummary) map[string]any {
	if strings.TrimSpace(usage.TemplateID) == "" {
		return nil
	}
	return map[string]any{
		"templateKind":               usage.TemplateKind,
		"templateId":                 usage.TemplateID,
		"usageCount":                 usage.UsageCount,
		"applicationCount":           usage.ApplicationCount,
		"environmentCount":           usage.EnvironmentCount,
		"productionEnvironmentCount": usage.ProductionEnvironmentCount,
		"approvalBindingCount":       usage.ApprovalBindingCount,
		"targetCount":                usage.TargetCount,
		"riskLevel":                  usage.RiskLevel,
		"riskReasons":                usage.RiskReasons,
		"recommendedAction":          usage.RecommendedAction,
		"lastExecutionSummary":       usage.LastExecutionSummary,
	}
}

func templateUsageAuditChangeSnapshot(before, after *domaincatalog.TemplateUsageSummary) map[string]any {
	if after == nil && before == nil {
		return nil
	}
	if after == nil {
		return templateUsageAuditSnapshot(*before)
	}
	snapshot := templateUsageAuditSnapshot(*after)
	if before != nil && snapshot != nil {
		snapshot["before"] = templateUsageAuditSnapshot(*before)
		snapshot["after"] = templateUsageAuditSnapshot(*after)
	}
	return snapshot
}

func deliveryActionInputFromPlan(plan domaindelivery.DeliveryPlan) domaindelivery.ApplicationDeliveryActionInput {
	return domaindelivery.ApplicationDeliveryActionInput{
		DockerSnapshots: plan.DockerSnapshots, DockerPrepared: plan.DockerPrepared,
		ManifestSnapshots:        plan.ManifestSnapshots,
		HelmSnapshots:            plan.HelmSnapshots,
		HelmPreparedCiphertext:   plan.HelmPreparedCiphertext,
		Action:                   plan.Action,
		ApplicationEnvironmentID: plan.ApplicationEnvironmentID,
		TargetID:                 plan.TargetID,
		TargetIDs:                append([]string(nil), plan.TargetIDs...),
		BuildSourceID:            plan.BuildSourceID,
		ReleaseBundleID:          plan.ReleaseBundleID,
		RefType:                  plan.RefType,
		RefName:                  plan.RefName,
		ImageTag:                 plan.ImageTag,
		ReleaseName:              plan.ReleaseName,
		ContainerName:            plan.ContainerName,
		Variables:                ensureMap(plan.Variables),
		BuildArgs:                ensureMap(plan.BuildArgs),
		ApprovalGranted:          deliveryPlanApprovalGranted(plan),
	}
}

func (s *Service) ClaimExecutionTask(ctx context.Context, providerKinds []string, agentID, runtimeEndpoint string) (domaindelivery.ExecutionTask, error) {
	if s.execution != nil {
		return s.execution.ClaimExecutionTask(ctx, providerKinds, strings.TrimSpace(agentID), strings.TrimSpace(runtimeEndpoint))
	}
	task, err := s.repository.ClaimExecutionTask(ctx, providerKinds, strings.TrimSpace(agentID), strings.TrimSpace(runtimeEndpoint))
	return domaindelivery.WithOperationState(task, time.Now().UTC()), err
}

func (s *Service) RecordCallback(ctx context.Context, input domaindelivery.ExecutionCallbackInput) (domaindelivery.ExecutionTask, error) {
	if s.execution != nil {
		return s.execution.RecordCallback(ctx, input)
	}
	task, err := s.repository.GetExecutionTaskByCallbackToken(ctx, strings.TrimSpace(input.CallbackToken))
	if err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	if domaindelivery.IsPrivateRuntimeTask(task) {
		return domaindelivery.ExecutionTask{}, apperrors.ErrAccessDenied
	}
	callback := domaindelivery.ExecutionCallback{
		ID:              uuid.NewString(),
		ExecutionTaskID: task.ID,
		ProviderKind:    task.ProviderKind,
		Status:          strings.TrimSpace(input.Status),
		Payload:         ensureMap(input.Payload),
		CreatedAt:       time.Now().UTC(),
	}
	if err := s.repository.CreateExecutionCallback(ctx, callback); err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	now := time.Now().UTC()
	if task.Status == "queued" || task.Status == "dispatching" {
		task.StartedAt = &now
	}
	task.Status = firstNonEmpty(strings.TrimSpace(input.Status), task.Status)
	task.AttemptCount = maxInt(task.AttemptCount, 1)
	task.Result = mergeMaps(task.Result, ensureMap(input.Payload))
	if task.Status == "completed" || task.Status == "failed" {
		task.FinishedAt = &now
	}
	task.UpdatedAt = now
	updated, err := s.repository.UpdateExecutionTask(ctx, task)
	if err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	if strings.TrimSpace(updated.ReleaseBundleID) != "" && (updated.Status == "completed" || updated.Status == "failed") {
		bundle, bundleErr := s.repository.GetReleaseBundle(ctx, updated.ReleaseBundleID)
		if bundleErr == nil {
			bundle.Status = updated.Status
			bundle.Metadata = mergeMaps(bundle.Metadata, updated.Result)
			bundle.UpdatedAt = now
			_, _ = s.repository.UpdateReleaseBundle(ctx, bundle)
		}
	}
	return domaindelivery.WithOperationState(updated, time.Now().UTC()), nil
}

func (s *Service) GetExecutionTaskForRunner(ctx context.Context, taskID string) (domaindelivery.ExecutionTask, error) {
	task, err := s.repository.GetExecutionTask(ctx, strings.TrimSpace(taskID))
	if err == nil && (task.TaskKind == "vm_ssh_command" || domaindelivery.IsPrivateRuntimeTask(task)) {
		return domaindelivery.ExecutionTask{}, apperrors.ErrAccessDenied
	}
	return domaindelivery.WithOperationState(task, time.Now().UTC()), err
}

func (s *Service) CancelExecutionTask(ctx context.Context, principal domainidentity.Principal, taskID string, input domaindelivery.ExecutionTaskActionInput) (domaindelivery.ExecutionTask, error) {
	permission := appaccess.ManagedActionPermission(appaccess.PermDeliveryExecutionTasksManage, "cancel")
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, permission); err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	if s.execution == nil {
		return domaindelivery.ExecutionTask{}, fmt.Errorf("execution task controller is not configured")
	}
	task, err := s.repository.GetExecutionTask(ctx, strings.TrimSpace(taskID))
	if err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	if err := s.authorizeExecutionTaskScope(ctx, principal, task, permission); err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	switch task.TaskKind {
	case "vm_ssh_command", domaindelivery.VMTaskKindDeploy, domaindelivery.VMTaskKindProbe:
		return domaindelivery.ExecutionTask{}, apperrors.ErrUnsupportedOperation
	}
	result, err := s.execution.CancelExecutionTask(ctx, strings.TrimSpace(taskID), input)
	if err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	return domaindelivery.PublicExecutionTask(result), nil
}

func (s *Service) RetryExecutionTask(ctx context.Context, principal domainidentity.Principal, taskID string, input domaindelivery.ExecutionTaskActionInput) (domaindelivery.ExecutionTask, error) {
	permission := appaccess.ManagedActionPermission(appaccess.PermDeliveryExecutionTasksManage, "retry")
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, permission); err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	if s.execution == nil {
		return domaindelivery.ExecutionTask{}, fmt.Errorf("execution task controller is not configured")
	}
	task, err := s.repository.GetExecutionTask(ctx, strings.TrimSpace(taskID))
	if err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	if err := s.authorizeExecutionTaskScope(ctx, principal, task, permission); err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	switch task.TaskKind {
	case "vm_ssh_command", domaindelivery.VMTaskKindDeploy, domaindelivery.VMTaskKindProbe:
		return domaindelivery.ExecutionTask{}, apperrors.ErrUnsupportedOperation
	}
	result, err := s.execution.RetryExecutionTask(ctx, strings.TrimSpace(taskID), input)
	if err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	return domaindelivery.PublicExecutionTask(result), nil
}

func ensureMap(value map[string]any) map[string]any {
	if value == nil {
		return map[string]any{}
	}
	return value
}

func mergeActionMaps(base, override map[string]any) map[string]any {
	result := make(map[string]any, len(base)+len(override))
	for key, value := range base {
		result[key] = value
	}
	for key, value := range override {
		result[key] = value
	}
	return result
}

func mergeMaps(base, overlay map[string]any) map[string]any {
	next := ensureMap(base)
	for key, value := range ensureMap(overlay) {
		next[key] = value
	}
	return next
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func maxInt(values ...int) int {
	result := 0
	for _, value := range values {
		if value > result {
			result = value
		}
	}
	return result
}

func metadataString(metadata map[string]any, key string) string {
	if len(metadata) == 0 {
		return ""
	}
	value, ok := metadata[key]
	if !ok || value == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}

func applyBuildRelatedIDs(result *domaindelivery.ApplicationDeliveryActionResult, record domainbuild.Record) {
	applyRelatedIDsFromMetadata(result, record.Metadata)
}

func applyReleaseRelatedIDs(result *domaindelivery.ApplicationDeliveryActionResult, record domainrelease.Record) {
	applyRelatedIDsFromMetadata(result, record.Metadata)
}

func applyWorkflowRelatedIDs(result *domaindelivery.ApplicationDeliveryActionResult, run domainworkflow.Run) {
	if result == nil {
		return
	}
	if strings.TrimSpace(run.ID) != "" {
		result.RelatedIDs.WorkflowRunID = strings.TrimSpace(run.ID)
		result.RelatedIDs.WorkflowRunIDs = append(result.RelatedIDs.WorkflowRunIDs, strings.TrimSpace(run.ID))
	}
}

func appendWorkflowResult(result *domaindelivery.ApplicationDeliveryActionResult, run domainworkflow.Run) {
	if result == nil {
		return
	}
	result.Workflows = append(result.Workflows, run)
	if result.Workflow == nil {
		result.Workflow = &result.Workflows[0]
	}
	applyWorkflowRelatedIDs(result, run)
}

func applyRelatedIDsFromMetadata(result *domaindelivery.ApplicationDeliveryActionResult, metadata map[string]any) {
	if result == nil {
		return
	}
	if bundleID := metadataString(metadata, "releaseBundleId"); bundleID != "" {
		result.RelatedIDs.ReleaseBundleID = bundleID
		result.RelatedIDs.ReleaseBundleIDs = append(result.RelatedIDs.ReleaseBundleIDs, bundleID)
	}
	if taskID := metadataString(metadata, "executionTaskId"); taskID != "" {
		result.RelatedIDs.ExecutionTaskID = taskID
		result.RelatedIDs.ExecutionTaskIDs = append(result.RelatedIDs.ExecutionTaskIDs, taskID)
	}
}

func (s *Service) artifactsForRuntimeObject(ctx context.Context, filter domaindelivery.ArtifactFilter) []domaindelivery.ExecutionArtifact {
	if strings.TrimSpace(filter.ExecutionTaskID) == "" &&
		strings.TrimSpace(filter.ReleaseBundleID) == "" &&
		strings.TrimSpace(filter.WorkflowRunID) == "" &&
		strings.TrimSpace(filter.ApplicationID) == "" {
		return nil
	}
	items, err := s.repository.ListArtifacts(ctx, filter)
	if err != nil {
		return nil
	}
	return items
}

func (s *Service) buildRuntimeObjectDetail(
	ctx context.Context,
	principal domainidentity.Principal,
	kind string,
	id string,
	applicationID string,
	bindingID string,
	object any,
	metadata map[string]any,
	artifacts []domaindelivery.ExecutionArtifact,
	evidence map[string]any,
) (domaindelivery.RuntimeObjectDetail, error) {
	applicationID = strings.TrimSpace(applicationID)
	bindingID = firstNonEmpty(bindingID, metadataString(metadata, "applicationEnvironmentId"), metadataString(metadata, "bindingId"))
	app, err := s.applications.Get(ctx, principal, applicationID)
	if err != nil {
		return domaindelivery.RuntimeObjectDetail{}, err
	}
	binding, environment := s.runtimeBindingContext(ctx, principal, app.ID, bindingID)
	var buildSource *domainapp.BuildSource
	buildSourceID := firstNonEmpty(metadataString(metadata, "buildSourceId"))
	if binding != nil {
		buildSourceID = firstNonEmpty(buildSourceID, binding.BuildPolicy.SourceID)
	}
	buildSource = resolveBuildSource(app, buildSourceID)
	var workflowTemplate *domaincatalog.WorkflowTemplate
	if binding != nil {
		workflowTemplate = binding.WorkflowTemplate
	}
	if evidence == nil {
		evidence = map[string]any{}
	}
	if len(artifacts) > 0 {
		evidence["artifactCount"] = len(artifacts)
	}
	return domaindelivery.RuntimeObjectDetail{
		Kind:             kind,
		ID:               strings.TrimSpace(id),
		Object:           object,
		Application:      &app,
		Binding:          binding,
		Environment:      environment,
		BuildSource:      buildSource,
		WorkflowTemplate: workflowTemplate,
		Evidence:         evidence,
		Artifacts:        artifacts,
		Links:            runtimeObjectLinks(kind, strings.TrimSpace(id), app.ID),
		Permissions:      s.runtimeObjectPermissions(ctx, principal, kind),
	}, nil
}

func (s *Service) runtimeBindingContext(ctx context.Context, principal domainidentity.Principal, applicationID, bindingID string) (*domaincatalog.ApplicationEnvironment, *domaincatalog.Environment) {
	bindings, err := s.catalog.ListApplicationEnvironments(ctx, principal)
	if err != nil {
		return nil, nil
	}
	environments, err := s.catalog.ListEnvironments(ctx, principal)
	if err != nil {
		environments = nil
	}
	envByID := make(map[string]domaincatalog.Environment, len(environments))
	for _, item := range environments {
		envByID[item.ID] = item
	}
	var fallback *domaincatalog.ApplicationEnvironment
	for _, item := range bindings {
		if strings.TrimSpace(item.ApplicationID) != strings.TrimSpace(applicationID) {
			continue
		}
		copyItem := item
		if fallback == nil {
			fallback = &copyItem
		}
		if strings.TrimSpace(bindingID) != "" && strings.TrimSpace(item.ID) == strings.TrimSpace(bindingID) {
			env := envByID[item.EnvironmentID]
			if env.ID == "" {
				return &copyItem, nil
			}
			return &copyItem, &env
		}
	}
	if strings.TrimSpace(bindingID) == "" && fallback != nil {
		env := envByID[fallback.EnvironmentID]
		if env.ID == "" {
			return fallback, nil
		}
		return fallback, &env
	}
	return nil, nil
}

func runtimeObjectLinks(kind, id, applicationID string) domaindelivery.RuntimeObjectLinks {
	focusKey := map[string]string{
		"build":          "buildId",
		"workflow":       "workflowRunId",
		"release":        "releaseId",
		"release_bundle": "releaseBundleId",
		"execution_task": "executionTaskId",
	}[kind]
	encodedID := url.QueryEscape(strings.TrimSpace(id))
	application := "/applications/" + url.PathEscape(strings.TrimSpace(applicationID)) + "?tab=delivery"
	if focusKey != "" && strings.TrimSpace(id) != "" {
		application += "&" + focusKey + "=" + encodedID
	}
	return domaindelivery.RuntimeObjectLinks{
		Application: application,
		Audit:       "/system/audit?metadataKey=runtime." + url.QueryEscape(kind) + ".id&metadataValue=" + encodedID,
		Operations:  "/system/operations?metadataKey=runtime." + url.QueryEscape(kind) + ".id&metadataValue=" + encodedID,
		Artifacts:   runtimeArtifactLink(kind, id),
	}
}

func runtimeArtifactLink(kind, id string) string {
	switch kind {
	case "workflow":
		return "/delivery/artifacts?workflowRunId=" + url.QueryEscape(strings.TrimSpace(id))
	case "release_bundle":
		return "/delivery/artifacts?releaseBundleId=" + url.QueryEscape(strings.TrimSpace(id))
	case "execution_task":
		return "/delivery/artifacts?executionTaskId=" + url.QueryEscape(strings.TrimSpace(id))
	default:
		return "/delivery/artifacts"
	}
}

func (s *Service) runtimeObjectPermissions(ctx context.Context, principal domainidentity.Principal, kind string) domaindelivery.RuntimeObjectPermissions {
	return domaindelivery.RuntimeObjectPermissions{
		CanViewArtifacts:  s.hasRuntimePermission(ctx, principal, appaccess.PermDeliveryExecutionTasksView),
		CanViewAudit:      s.hasRuntimePermission(ctx, principal, appaccess.PermSystemAuditView),
		CanViewOperations: s.hasRuntimePermission(ctx, principal, appaccess.PermSystemOperationsView),
		CanRetry:          kind == "execution_task" && s.hasRuntimePermission(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermDeliveryExecutionTasksManage, "retry")),
		CanCancel:         kind == "execution_task" && s.hasRuntimePermission(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermDeliveryExecutionTasksManage, "cancel")),
	}
}

func (s *Service) hasRuntimePermission(ctx context.Context, principal domainidentity.Principal, permissionKey string) bool {
	if s.permissions == nil {
		return true
	}
	allowed, err := s.permissions.HasPermission(ctx, principal, permissionKey)
	return err == nil && allowed
}

func (s *Service) loadDeliveryContext(ctx context.Context, principal domainidentity.Principal, applicationID string) ([]domaincatalog.ApplicationEnvironment, []domaincatalog.Environment, []domaindelivery.ReleaseBundle, []domaindelivery.ExecutionTask, []domainbuild.Record, []domainworkflow.Run, []domainrelease.Record, error) {
	var (
		bindings     []domaincatalog.ApplicationEnvironment
		environments []domaincatalog.Environment
		bundles      []domaindelivery.ReleaseBundle
		tasks        []domaindelivery.ExecutionTask
		builds       []domainbuild.Record
		workflows    []domainworkflow.Run
		releases     []domainrelease.Record
		errs         [7]error
		group        sync.WaitGroup
	)
	group.Go(func() {
		bindings, errs[0] = s.catalog.ListApplicationEnvironmentsByApplication(ctx, principal, applicationID)
	})
	group.Go(func() { environments, errs[1] = s.catalog.ListEnvironments(ctx, principal) })
	group.Go(func() {
		bundles, errs[2] = s.repository.ListReleaseBundles(ctx, domaindelivery.ReleaseBundleFilter{ApplicationID: applicationID, Limit: 20})
	})
	group.Go(func() {
		tasks, errs[3] = s.repository.ListExecutionTasks(ctx, domaindelivery.ExecutionTaskFilter{ApplicationID: applicationID, Limit: 20})
	})
	group.Go(func() {
		builds, errs[4] = s.builds.List(ctx, principal, domainbuild.Filter{ApplicationID: applicationID, Limit: 20})
	})
	group.Go(func() { workflows, errs[5] = s.workflows.List(ctx, principal, applicationID, "", 20) })
	group.Go(func() {
		releases, errs[6] = s.releases.List(ctx, principal, domainrelease.Filter{ApplicationID: applicationID, Limit: 20})
	})
	group.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, nil, nil, nil, nil, nil, nil, err
		}
	}
	tasks = domaindelivery.PublicExecutionTasks(domaindelivery.WithOperationStates(tasks, time.Now().UTC()))
	return bindings, environments, bundles, tasks, builds, workflows, releases, nil
}

func resolveBuildSource(app domainapp.App, sourceID string) *domainapp.BuildSource {
	sourceID = strings.TrimSpace(sourceID)
	for _, item := range app.BuildSources {
		if sourceID != "" && item.ID == sourceID {
			copyItem := item
			return &copyItem
		}
	}
	for _, item := range app.BuildSources {
		if item.IsDefault {
			copyItem := item
			return &copyItem
		}
	}
	return nil
}

func actionKindForBinding(binding domaincatalog.ApplicationEnvironment, environment domaincatalog.Environment) string {
	if strings.TrimSpace(binding.ReleasePolicy.ActionKind) != "" {
		return strings.TrimSpace(binding.ReleasePolicy.ActionKind)
	}
	if environment.IsProduction {
		return "release"
	}
	return "deploy"
}

func requiresApproval(binding domaincatalog.ApplicationEnvironment, environment domaincatalog.Environment) bool {
	return domaincatalog.EffectiveFloorPolicy(environment, binding).RequireApproval
}

func workflowTemplateName(binding domaincatalog.ApplicationEnvironment) string {
	if binding.WorkflowTemplate != nil && strings.TrimSpace(binding.WorkflowTemplate.Name) != "" {
		return binding.WorkflowTemplate.Name
	}
	return strings.TrimSpace(binding.WorkflowTemplateID)
}

func latestBuildForApplication(applicationID string, items []domainbuild.Record) *domainbuild.Record {
	for _, item := range items {
		if item.ApplicationID == applicationID {
			copyItem := item
			return &copyItem
		}
	}
	return nil
}

func latestWorkflowForApplication(applicationID string, items []domainworkflow.Run) *domainworkflow.Run {
	for _, item := range items {
		if item.ApplicationID == applicationID {
			copyItem := item
			return &copyItem
		}
	}
	return nil
}

func latestReleaseForApplication(applicationID string, items []domainrelease.Record) *domainrelease.Record {
	for _, item := range items {
		if item.ApplicationID == applicationID {
			copyItem := item
			return &copyItem
		}
	}
	return nil
}

func latestBundleForApplication(applicationID string, items []domaindelivery.ReleaseBundle) *domaindelivery.ReleaseBundle {
	for _, item := range items {
		if item.ApplicationID == applicationID {
			copyItem := item
			return &copyItem
		}
	}
	return nil
}

func latestExecutionTaskForApplication(applicationID string, items []domaindelivery.ExecutionTask) *domaindelivery.ExecutionTask {
	for _, item := range items {
		if item.ApplicationID == applicationID {
			copyItem := domaindelivery.PublicExecutionTask(item)
			return &copyItem
		}
	}
	return nil
}

func latestBuildForBinding(binding domaincatalog.ApplicationEnvironment, items []domainbuild.Record) *domainbuild.Record {
	for _, item := range items {
		if item.ApplicationID != binding.ApplicationID {
			continue
		}
		if bindingID := strings.TrimSpace(fmt.Sprint(item.Metadata["applicationEnvironmentId"])); bindingID != "" && bindingID == binding.ID {
			copyItem := item
			return &copyItem
		}
	}
	return latestBuildForApplication(binding.ApplicationID, items)
}

func latestWorkflowForBinding(binding domaincatalog.ApplicationEnvironment, items []domainworkflow.Run) *domainworkflow.Run {
	for _, item := range items {
		if item.ApplicationID != binding.ApplicationID {
			continue
		}
		if bindingID := metadataString(item.Metadata, "bindingId"); bindingID != "" && bindingID == binding.ID {
			copyItem := item
			return &copyItem
		}
	}
	for _, item := range items {
		if item.ApplicationID != binding.ApplicationID || metadataString(item.Metadata, "bindingId") != "" {
			continue
		}
		if matchesBindingTarget(binding, item.ClusterID, item.Namespace, item.DeploymentName) {
			copyItem := item
			return &copyItem
		}
	}
	return nil
}

func latestReleaseForBinding(binding domaincatalog.ApplicationEnvironment, items []domainrelease.Record) *domainrelease.Record {
	for _, item := range items {
		if item.ApplicationID != binding.ApplicationID {
			continue
		}
		if matchesBindingTarget(binding, item.ClusterID, item.Namespace, item.DeploymentName) {
			copyItem := item
			return &copyItem
		}
	}
	return nil
}

func latestBundleForBinding(binding domaincatalog.ApplicationEnvironment, items []domaindelivery.ReleaseBundle) *domaindelivery.ReleaseBundle {
	for _, item := range items {
		if item.ApplicationID != binding.ApplicationID {
			continue
		}
		if strings.TrimSpace(item.ApplicationEnvironmentID) == binding.ID {
			copyItem := item
			return &copyItem
		}
	}
	return latestBundleForApplication(binding.ApplicationID, items)
}

func latestExecutionTaskForBinding(binding domaincatalog.ApplicationEnvironment, items []domaindelivery.ExecutionTask) *domaindelivery.ExecutionTask {
	for _, item := range items {
		if item.ApplicationID != binding.ApplicationID {
			continue
		}
		if strings.TrimSpace(item.ApplicationEnvironmentID) == binding.ID {
			copyItem := domaindelivery.PublicExecutionTask(item)
			return &copyItem
		}
	}
	return latestExecutionTaskForApplication(binding.ApplicationID, items)
}

func selectorMatchesLabels(selector map[string]string, labels map[string]string) bool {
	if len(selector) == 0 {
		return false
	}
	for key, value := range selector {
		if strings.TrimSpace(key) == "" {
			continue
		}
		if labels[key] != value {
			return false
		}
	}
	return true
}

func filterPodsBySelector(items []domainresource.PodView, selector map[string]string) []domainresource.PodView {
	if len(selector) == 0 {
		return nil
	}
	filtered := make([]domainresource.PodView, 0)
	for _, item := range items {
		if selectorMatchesLabels(selector, item.Labels) {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func filterServicesBySelector(items []domainresource.ServiceView, selector map[string]string) []domainresource.ServiceView {
	if len(selector) == 0 {
		return nil
	}
	filtered := make([]domainresource.ServiceView, 0)
	for _, item := range items {
		if selectorMatchesLabels(item.Selector, selector) || selectorMatchesLabels(selector, item.Selector) {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func filterIngressesByServices(items []domainresource.IngressView, services []domainresource.ServiceView) []domainresource.IngressView {
	if len(services) == 0 {
		return nil
	}
	serviceNames := make(map[string]struct{}, len(services))
	for _, item := range services {
		serviceNames[item.Name] = struct{}{}
	}
	filtered := make([]domainresource.IngressView, 0)
	for _, item := range items {
		for _, backend := range item.BackendServices {
			if _, ok := serviceNames[backend]; ok {
				filtered = append(filtered, item)
				break
			}
		}
	}
	return filtered
}

func (s *Service) listRuntimeWorkloadsForBinding(
	ctx context.Context,
	principal domainidentity.Principal,
	app domainapp.App,
	binding domaincatalog.ApplicationEnvironment,
	bundles []domaindelivery.ReleaseBundle,
	tasks []domaindelivery.ExecutionTask,
	builds []domainbuild.Record,
	workflows []domainworkflow.Run,
	releases []domainrelease.Record,
) ([]domaindelivery.ApplicationRuntimeWorkload, error) {
	return s.collectRuntimeWorkloadsForBinding(ctx, principal, app, binding, bundles, tasks, builds, workflows, releases, false)
}

func (s *Service) collectRuntimeWorkloadsForBinding(
	ctx context.Context,
	principal domainidentity.Principal,
	app domainapp.App,
	binding domaincatalog.ApplicationEnvironment,
	bundles []domaindelivery.ReleaseBundle,
	tasks []domaindelivery.ExecutionTask,
	builds []domainbuild.Record,
	workflows []domainworkflow.Run,
	releases []domainrelease.Record,
	allowPartial bool,
) ([]domaindelivery.ApplicationRuntimeWorkload, error) {
	type namespaceRead struct {
		items []domainresource.DeploymentView
		err   error
	}
	reads := make(map[[2]string]namespaceRead)
	var observationErr error
	workloads := make([]domaindelivery.ApplicationRuntimeWorkload, 0)
	seen := make(map[string]struct{})
	imported, importErr := s.importedRuntimeWorkloads(ctx, principal, binding)
	if allowPartial {
		observationErr = importErr
	}
	for _, target := range binding.Targets {
		clusterID := strings.TrimSpace(target.ClusterID)
		namespace := strings.TrimSpace(target.Namespace)
		if clusterID == "" || namespace == "" {
			continue
		}
		if metadataString(target.Metadata, "importSource") == "helm" || target.Helm != nil {
			workloads = append(workloads, s.helmRuntimeWorkloads(ctx, principal, binding.ID, target)...)
			continue
		}
		if metadataString(target.Metadata, "importSource") == "kubernetes" {
			workloads = append(workloads, imported[target.ID])
			continue
		}
		key := [2]string{clusterID, namespace}
		read, cached := reads[key]
		if !cached {
			read.items, read.err = s.targets.ListDeployments(ctx, principal, clusterID, namespace)
			reads[key] = read
			observationErr = errors.Join(observationErr, read.err)
		}
		if read.err != nil {
			if !allowPartial {
				return nil, read.err
			}
			continue
		}
		matched := false
		for _, item := range read.items {
			if !matchesRuntimeDeployment(binding, target, item, allowPartial) {
				continue
			}
			matched = true
			key := fmt.Sprintf("%s/%s/%s", clusterID, namespace, item.Name)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			workloads = append(workloads, domaindelivery.ApplicationRuntimeWorkload{
				ApplicationEnvironmentID: binding.ID,
				ClusterID:                clusterID,
				Namespace:                namespace,
				WorkloadKind:             "Deployment",
				WorkloadName:             item.Name,
				ServiceID:                target.ResolvedServiceID(),
				Labels:                   item.Labels,
				DesiredReplicas:          item.DesiredReplicas,
				ReadyReplicas:            item.ReadyReplicas,
				UpdatedReplicas:          item.UpdatedReplicas,
				AvailableReplicas:        item.Available,
				BuildSource:              resolveBuildSource(app, binding.BuildPolicy.SourceID),
				LatestBundle:             latestBundleForBinding(binding, bundles),
				LatestExecutionTask:      latestExecutionTaskForBinding(binding, tasks),
				LatestBuild:              latestBuildForBinding(binding, builds),
				LatestWorkflow:           latestWorkflowForBinding(binding, workflows),
				LatestRelease:            latestReleaseForBinding(binding, releases),
			})
		}
		if allowPartial && !matched {
			observationErr = errors.Join(observationErr, apperrors.ErrNotFound)
		}
	}
	return workloads, observationErr
}

const runtimeInventoryUID = "runtimeInventoryUid"

func matchesRuntimeDeployment(binding domaincatalog.ApplicationEnvironment, target domaincatalog.ReleaseTarget, item domainresource.DeploymentView, scoped bool) bool {
	if target.ExecutorKind == "manifest_inventory" {
		return target.WorkloadName == item.Name &&
			(!scoped || (item.UID != "" && metadataString(target.Metadata, runtimeInventoryUID) == item.UID))
	}
	name := strings.TrimSpace(target.WorkloadName)
	if scoped && target.WorkloadKind != "" && !strings.EqualFold(target.WorkloadKind, "Deployment") {
		return false
	}
	if len(binding.ResourceSelector.MatchLabels) > 0 && (!scoped || name == "") {
		return selectorMatchesLabels(binding.ResourceSelector.MatchLabels, item.Labels)
	}
	return name == strings.TrimSpace(item.Name)
}

func matchesBindingTarget(binding domaincatalog.ApplicationEnvironment, clusterID, namespace, workloadName string) bool {
	for _, item := range binding.Targets {
		if !item.Enabled {
			continue
		}
		if item.ClusterID == clusterID && item.Namespace == namespace && item.WorkloadName == workloadName && strings.EqualFold(item.WorkloadKind, "deployment") {
			return true
		}
	}
	return false
}

func derefEnvironment(item *domaincatalog.Environment) domaincatalog.Environment {
	if item == nil {
		return domaincatalog.Environment{}
	}
	return *item
}

func renderedSpecFromBlueprint(blueprint domaindelivery.DeliveryBlueprint) domaindelivery.RenderedDeliverySpec {
	return domaindelivery.RenderedDeliverySpec{
		ApplicationDraft:    blueprint.ApplicationDraft,
		Services:            append([]domaindelivery.DeliveryDraftService(nil), blueprint.Services...),
		BuildSources:        append([]domainapp.BuildSourceInput(nil), blueprint.BuildSources...),
		EnvironmentBindings: append([]domaindelivery.BlueprintEnvironmentBindingTemplate(nil), blueprint.EnvironmentBindings...),
		Files:               append([]domaindelivery.BlueprintFileTemplate(nil), blueprint.Files...),
		ExecutionHints:      ensureMap(blueprint.ExecutionHints),
		PostCreateActions:   append([]string(nil), blueprint.PostCreateActions...),
	}
}

func renderedSpecFromDraft(draft domaindelivery.DeliveryDraft) domaindelivery.RenderedDeliverySpec {
	return domaindelivery.RenderedDeliverySpec{
		ApplicationDraft:    draft.ApplicationDraft,
		Services:            append([]domaindelivery.DeliveryDraftService(nil), draft.Services...),
		BuildSources:        append([]domainapp.BuildSourceInput(nil), draft.BuildSources...),
		EnvironmentBindings: append([]domaindelivery.BlueprintEnvironmentBindingTemplate(nil), draft.EnvironmentBindings...),
		Files:               append([]domaindelivery.BlueprintFileTemplate(nil), draft.Files...),
		ExecutionHints:      ensureMap(draft.ExecutionHints),
		PostCreateActions:   append([]string(nil), draft.PostCreateActions...),
	}
}

func applicationInputFromDraft(draft domaindelivery.BlueprintApplicationDraft, buildSources []domainapp.BuildSourceInput) domainapp.UpsertInput {
	return domainapp.UpsertInput{
		ExpectedVersion:     draft.ExpectedVersion,
		ID:                  strings.TrimSpace(draft.ID),
		Name:                strings.TrimSpace(draft.Name),
		Key:                 strings.TrimSpace(draft.Key),
		Group:               strings.TrimSpace(draft.Group),
		BusinessLineID:      strings.TrimSpace(draft.BusinessLineID),
		Language:            strings.TrimSpace(draft.Language),
		Description:         strings.TrimSpace(draft.Description),
		OwnerTeam:           strings.TrimSpace(draft.OwnerTeam),
		RepositoryProvider:  strings.TrimSpace(draft.RepositoryProvider),
		RepositoryProjectID: strings.TrimSpace(draft.RepositoryProjectID),
		RepositoryPath:      strings.TrimSpace(draft.RepositoryPath),
		DefaultBranch:       strings.TrimSpace(draft.DefaultBranch),
		DefaultTag:          strings.TrimSpace(draft.DefaultTag),
		BuildImage:          strings.TrimSpace(draft.BuildImage),
		BuildContextDir:     strings.TrimSpace(draft.BuildContextDir),
		DockerfilePath:      strings.TrimSpace(draft.DockerfilePath),
		Enabled:             draft.Enabled,
		Metadata:            ensureMap(draft.Metadata),
		BuildSources:        buildSources,
	}
}

func (s *Service) upsertApplication(ctx context.Context, principal domainidentity.Principal, input domainapp.UpsertInput) (domainapp.App, error) {
	if strings.TrimSpace(input.ID) != "" {
		if input.ExpectedVersion == nil || *input.ExpectedVersion < 1 {
			return domainapp.App{}, fmt.Errorf("%w: recreate the delivery draft to capture the application configuration version", apperrors.ErrConflict)
		}
		existing, err := s.applications.Get(ctx, principal, input.ID)
		if err != nil {
			return domainapp.App{}, err
		}
		// Drafts do not edit repository associations. Keep them while the CAS
		// still compares the version originally captured in the draft.
		input.RepositoryIDs = existing.RepositoryIDs
		return s.applications.Update(ctx, principal, input.ID, input)
	}
	items, err := s.applications.List(ctx, principal, domainapp.Filter{Limit: 200})
	if err != nil {
		return domainapp.App{}, err
	}
	for _, item := range items {
		if strings.TrimSpace(item.Key) == strings.TrimSpace(input.Key) {
			return domainapp.App{}, fmt.Errorf("%w: application already exists; recreate the delivery draft", apperrors.ErrConflict)
		}
	}
	return s.applications.Create(ctx, principal, input)
}

func (s *Service) applyRenderedDeliverySpec(ctx context.Context, principal domainidentity.Principal, spec domaindelivery.RenderedDeliverySpec) (domainapp.App, []domainapp.Service, []domaincatalog.ApplicationEnvironment, error) {
	if err := validateDeliveryServices(spec.Services); err != nil {
		return domainapp.App{}, nil, nil, err
	}
	appInput := applicationInputFromDraft(spec.ApplicationDraft, spec.BuildSources)
	app, err := s.upsertApplication(ctx, principal, appInput)
	if err != nil {
		return domainapp.App{}, nil, nil, err
	}
	services, err := s.upsertApplicationServices(ctx, principal, app.ID, spec.Services)
	if err != nil {
		return app, nil, nil, err
	}
	bindings, err := s.upsertEnvironmentBindings(ctx, principal, app, spec)
	if err != nil {
		return app, services, nil, err
	}
	return app, services, bindings, nil
}

const manifestSeedDescription = "由应用接入模板生成，可在应用内继续调整。"

func (s *Service) ensureManifestSeed(ctx context.Context, principal domainidentity.Principal, app domainapp.App, environments []domaincatalog.ApplicationEnvironment, spec domaindelivery.RenderedDeliverySpec) error {
	files := manifestSeedFiles(spec.Files)
	if s.manifestPackages == nil || len(files) == 0 || !shouldCreateManifestSeed(spec.PostCreateActions) {
		return nil
	}
	name := strings.TrimSpace(app.Name) + " 接入资源"
	existing, err := s.manifestPackages.List(ctx, principal, domainmanifest.Filter{ApplicationID: app.ID, Search: name, PageSize: 200})
	if err != nil {
		return fmt.Errorf("list manifest seeds: %w", err)
	}
	for _, item := range existing.Items {
		if item.Name == name && item.Description == manifestSeedDescription {
			return nil
		}
	}
	_, err = s.manifestPackages.Create(ctx, principal, domainmanifest.Input{
		Name:          name,
		Description:   manifestSeedDescription,
		ApplicationID: app.ID,
		Renderer:      domainmanifest.RendererRaw,
		Files:         files,
		Bindings:      manifestSeedBindings(environments),
	})
	if err != nil {
		return fmt.Errorf("create manifest seed: %w", err)
	}
	return nil
}

func shouldCreateManifestSeed(actions []string) bool {
	for _, action := range actions {
		switch strings.TrimSpace(action) {
		case "create_manifest_package", "render_spec":
			return true
		}
	}
	return false
}

func manifestSeedFiles(files []domaindelivery.BlueprintFileTemplate) []domainmanifest.File {
	result := make([]domainmanifest.File, 0, len(files))
	for _, file := range files {
		switch strings.TrimSpace(file.Kind) {
		case "yaml_manifest", "deployment", "service":
			result = append(result, domainmanifest.File{Path: file.Path, Content: file.Content})
		}
	}
	return result
}

func manifestSeedBindings(environments []domaincatalog.ApplicationEnvironment) []domainmanifest.Binding {
	result := make([]domainmanifest.Binding, 0)
	seen := map[string]struct{}{}
	for _, environment := range environments {
		for _, target := range environment.Targets {
			clusterID := strings.TrimSpace(target.ClusterID)
			namespace := strings.TrimSpace(target.Namespace)
			key := clusterID + "\x00" + namespace
			if !target.Enabled || clusterID == "" || namespace == "" {
				continue
			}
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			result = append(result, domainmanifest.Binding{
				ApplicationEnvironmentID: environment.ID,
				EnvironmentKey:           environment.EnvironmentKey,
				ClusterID:                clusterID,
				Namespace:                namespace,
			})
		}
	}
	return result
}

func validateDeliveryServices(services []domaindelivery.DeliveryDraftService) error {
	seen := make(map[string]struct{}, len(services))
	for _, service := range services {
		if service.ExpectedVersion != nil && *service.ExpectedVersion < 1 {
			return fmt.Errorf("%w: service expectedVersion must be positive", apperrors.ErrInvalidArgument)
		}
		key := strings.TrimSpace(service.Key)
		if key == "" {
			return fmt.Errorf("%w: delivery service key is required", apperrors.ErrInvalidArgument)
		}
		if strings.TrimSpace(service.Name) == "" {
			return fmt.Errorf("%w: delivery service name is required", apperrors.ErrInvalidArgument)
		}
		switch service.ServiceKind {
		case "", domainapp.ServiceKindKubernetesWorkload, domainapp.ServiceKindHelmRelease, domainapp.ServiceKindExternalService, domainapp.ServiceKindJob:
		default:
			return fmt.Errorf("%w: unsupported delivery service kind %s", apperrors.ErrInvalidArgument, service.ServiceKind)
		}
		for _, container := range service.Containers {
			if strings.TrimSpace(container.Name) == "" {
				return fmt.Errorf("%w: delivery service container name is required", apperrors.ErrInvalidArgument)
			}
		}
		if _, exists := seen[key]; exists {
			return fmt.Errorf("%w: duplicate delivery service key %q", apperrors.ErrInvalidArgument, key)
		}
		seen[key] = struct{}{}
	}
	return nil
}

func (s *Service) upsertApplicationServices(ctx context.Context, principal domainidentity.Principal, applicationID string, services []domaindelivery.DeliveryDraftService) ([]domainapp.Service, error) {
	if len(services) == 0 {
		return nil, nil
	}
	existing, err := s.applications.ListServices(ctx, principal, applicationID)
	if err != nil {
		return nil, err
	}
	existingByKey := make(map[string]domainapp.Service, len(existing))
	for _, item := range existing {
		existingByKey[strings.TrimSpace(item.Key)] = item
	}
	result := make([]domainapp.Service, 0, len(services))
	for _, service := range services {
		input := serviceInputFromDraft(service)
		existingID := strings.TrimSpace(input.ID)
		if existingID == "" {
			if item, ok := existingByKey[strings.TrimSpace(input.Key)]; ok {
				existingID = item.ID
			}
		}
		var saved domainapp.Service
		if existingID != "" {
			saved, err = s.applications.UpdateService(ctx, principal, applicationID, existingID, input)
		} else {
			saved, err = s.applications.CreateService(ctx, principal, applicationID, input)
		}
		if err != nil {
			return nil, err
		}
		result = append(result, saved)
	}
	return result, nil
}

func serviceInputFromDraft(draft domaindelivery.DeliveryDraftService) domainapp.ServiceInput {
	serviceKind := draft.ServiceKind
	if serviceKind == "" {
		serviceKind = domainapp.ServiceKindKubernetesWorkload
	}
	return domainapp.ServiceInput{
		ExpectedVersion:     draft.ExpectedVersion,
		ID:                  strings.TrimSpace(draft.ID),
		Key:                 strings.TrimSpace(draft.Key),
		Name:                strings.TrimSpace(draft.Name),
		Description:         strings.TrimSpace(draft.Description),
		ServiceKind:         serviceKind,
		OwnerTeam:           strings.TrimSpace(draft.OwnerTeam),
		RepositoryProvider:  strings.TrimSpace(draft.RepositoryProvider),
		RepositoryProjectID: strings.TrimSpace(draft.RepositoryProjectID),
		RepositoryPath:      strings.TrimSpace(draft.RepositoryPath),
		DefaultBranch:       strings.TrimSpace(draft.DefaultBranch),
		BuildSourceID:       strings.TrimSpace(draft.BuildSourceID),
		DeploymentTemplate:  draft.DeploymentTemplate,
		Enabled:             draft.Enabled,
		Metadata:            ensureMap(draft.Metadata),
		Containers:          draft.Containers,
	}
}

func (s *Service) upsertEnvironmentBindings(ctx context.Context, principal domainidentity.Principal, app domainapp.App, spec domaindelivery.RenderedDeliverySpec) ([]domaincatalog.ApplicationEnvironment, error) {
	environments, err := s.catalog.ListEnvironments(ctx, principal)
	if err != nil {
		return nil, err
	}
	envByKey := make(map[string]domaincatalog.Environment, len(environments))
	for _, item := range environments {
		envByKey[item.Key] = item
	}
	existingBindings, err := s.catalog.ListApplicationEnvironments(ctx, principal)
	if err != nil {
		return nil, err
	}
	resultBindings := make([]domaincatalog.ApplicationEnvironment, 0, len(spec.EnvironmentBindings))
	for _, binding := range spec.EnvironmentBindings {
		environmentID := strings.TrimSpace(binding.EnvironmentID)
		if environmentID == "" {
			if item, ok := envByKey[strings.TrimSpace(binding.EnvironmentKey)]; ok {
				environmentID = item.ID
			}
		}
		if environmentID == "" {
			return nil, fmt.Errorf("%w: delivery draft binding is missing environment mapping", apperrors.ErrInvalidArgument)
		}
		if binding.BuildPolicy.SourceID == "" && len(spec.BuildSources) > 0 {
			binding.BuildPolicy.SourceID = spec.BuildSources[0].ID
		}
		input := domaincatalog.ApplicationEnvironmentInput{
			ApplicationID:      app.ID,
			EnvironmentID:      environmentID,
			StrategyProfileID:  binding.StrategyProfileID,
			PromotionPolicyID:  binding.PromotionPolicyID,
			ArtifactPolicyID:   binding.ArtifactPolicyID,
			WorkflowTemplateID: binding.WorkflowTemplateID,
			BuildPolicy:        binding.BuildPolicy,
			ReleasePolicy:      binding.ReleasePolicy,
			ResourceSelector:   binding.ResourceSelector,
			Targets:            binding.Targets,
		}
		existingID := ""
		for _, item := range existingBindings {
			if item.ApplicationID == app.ID && item.EnvironmentID == environmentID {
				existingID = item.ID
				input.Alias = item.Alias
				input.ClusterID = item.ClusterID
				input.Namespace = item.Namespace
				input.RegistryID = item.RegistryID
				break
			}
		}
		var saved domaincatalog.ApplicationEnvironment
		if existingID != "" {
			saved, err = s.catalog.UpdateApplicationEnvironment(ctx, principal, existingID, input)
		} else {
			saved, err = s.catalog.CreateApplicationEnvironment(ctx, principal, input)
		}
		if err != nil {
			return nil, err
		}
		resultBindings = append(resultBindings, saved)
	}
	return resultBindings, nil
}
