package handlers

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	contractresource "github.com/opensoha/soha/contracts/resource"
	"github.com/opensoha/soha/internal/api/dto"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	appexecution "github.com/opensoha/soha/internal/application/execution"
	domainapp "github.com/opensoha/soha/internal/domain/application"
	domainbuild "github.com/opensoha/soha/internal/domain/build"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/keyring"
)

type DeliveryApplicationService interface {
	ListApplicationEnvironmentNavigation(context.Context, domainidentity.Principal, string) ([]domaindelivery.ApplicationEnvironmentNavigation, error)
	GetApplicationEnvironmentRuntimeSummary(context.Context, domainidentity.Principal, string, string) (domaindelivery.ApplicationEnvironmentRuntimeSummary, error)
	GetApplicationDetail(context.Context, domainidentity.Principal, string) (domaindelivery.ApplicationDetail, error)
	GetApplicationRuntimeDetail(context.Context, domainidentity.Principal, string) (domaindelivery.ApplicationRuntimeDetail, error)
	GetApplicationWorkloadRuntimeDetail(context.Context, domainidentity.Principal, string, string, string) (domaindelivery.ApplicationWorkloadRuntimeDetail, error)
	GetApplicationEnvironmentDetail(context.Context, domainidentity.Principal, string) (domaindelivery.ApplicationEnvironmentDetail, error)
	TriggerApplicationDeliveryAction(context.Context, domainidentity.Principal, string, domaindelivery.ApplicationDeliveryActionInput) (domaindelivery.ApplicationDeliveryActionResult, error)
}

type DeliveryApplicationPodsService interface {
	GetApplicationServicePods(context.Context, domainidentity.Principal, string, string, string) (domaindelivery.ApplicationServicePods, error)
}

type DeliveryReleaseService interface {
	ListReleaseBoard(context.Context, domainidentity.Principal, domaindelivery.ReleaseBoardFilter) ([]domaindelivery.ReleaseBoardEntry, error)
	ListReleaseBundles(context.Context, domainidentity.Principal, domaindelivery.ReleaseBundleFilter) ([]domaindelivery.ReleaseBundle, error)
	GetReleaseBundle(context.Context, domainidentity.Principal, string) (domaindelivery.ReleaseBundle, error)
}

type DeliveryTargetRelationsService interface {
	GetImportedTargetRelations(context.Context, domainidentity.Principal, string, string) (contractresource.ResourceRelationsView, error)
}

type DeliveryKubernetesImportService interface {
	GetImportedTargetSource(context.Context, domainidentity.Principal, string, string) (domainresource.ResourceYAMLView, error)
	UpdateApplicationEnvironmentTargetOwnership(context.Context, domainidentity.Principal, string, string, sohaapi.ApplicationEnvironmentTargetOwnershipRequest) (domaincatalog.ApplicationEnvironment, error)
	ListKubernetesImportCandidates(context.Context, domainidentity.Principal, domaindelivery.KubernetesImportCandidateFilter) (domaindelivery.KubernetesImportCandidatePage, error)
	ImportKubernetesServices(context.Context, domainidentity.Principal, domaindelivery.KubernetesServiceImportInput) (domaindelivery.KubernetesServiceImportResult, error)
	ImportHelmReleases(context.Context, domainidentity.Principal, domaindelivery.HelmReleaseImportInput) (domaindelivery.HelmReleaseImportResult, error)
}

type DeliveryExecutionQueryService interface {
	ListExecutionTasks(context.Context, domainidentity.Principal, domaindelivery.ExecutionTaskFilter) ([]domaindelivery.ExecutionTask, error)
	GetExecutionTask(context.Context, domainidentity.Principal, string) (domaindelivery.ExecutionTask, error)
	ListExecutionLogs(context.Context, domainidentity.Principal, string, int) ([]domaindelivery.ExecutionLog, error)
	ListArtifacts(context.Context, domainidentity.Principal, domaindelivery.ArtifactFilter) ([]domaindelivery.ExecutionArtifact, error)
	ListExecutionArtifacts(context.Context, domainidentity.Principal, string) ([]domaindelivery.ExecutionArtifact, error)
	ListReleaseBundleArtifacts(context.Context, domainidentity.Principal, string) ([]domaindelivery.ExecutionArtifact, error)
}

type DeliveryRuntimeService interface {
	GetBuildRuntimeDetail(context.Context, domainidentity.Principal, string) (domaindelivery.RuntimeObjectDetail, error)
	GetWorkflowRuntimeDetail(context.Context, domainidentity.Principal, string) (domaindelivery.RuntimeObjectDetail, error)
	GetReleaseRuntimeDetail(context.Context, domainidentity.Principal, string) (domaindelivery.RuntimeObjectDetail, error)
	GetReleaseBundleRuntimeDetail(context.Context, domainidentity.Principal, string) (domaindelivery.RuntimeObjectDetail, error)
	GetExecutionTaskRuntimeDetail(context.Context, domainidentity.Principal, string) (domaindelivery.RuntimeObjectDetail, error)
}

type DeliveryApplicationLogService interface {
	QueryApplicationEnvironmentLogs(context.Context, domainidentity.Principal, string, string, domainresource.LogQuery) (domainresource.LogPage, error)
	IssueApplicationEnvironmentLogStreamTicket(context.Context, domainidentity.Principal, domainidentity.AccessContext, string, string, domainresource.LogQuery) (domainidentity.StreamTicket, error)
	StreamApplicationEnvironmentLogsFromTicket(context.Context, domainidentity.Principal, domainidentity.AccessContext, string, string, func(domainresource.LogStreamEvent) error) error
}

type DeliveryBlueprintService interface {
	ListDeliveryBlueprints(context.Context, domainidentity.Principal) ([]domaindelivery.DeliveryBlueprint, error)
	CreateDeliveryBlueprint(context.Context, domainidentity.Principal, domaindelivery.DeliveryBlueprintInput) (domaindelivery.DeliveryBlueprint, error)
	UpdateDeliveryBlueprint(context.Context, domainidentity.Principal, string, domaindelivery.DeliveryBlueprintInput) (domaindelivery.DeliveryBlueprint, error)
	GetDeliveryBlueprintUsage(context.Context, domainidentity.Principal, string) (domaincatalog.TemplateUsageSummary, error)
	RenderDeliveryBlueprintSpec(context.Context, domainidentity.Principal, string) (domaindelivery.RenderedDeliverySpec, error)
	BootstrapApplicationFromBlueprint(context.Context, domainidentity.Principal, string) (domaindelivery.BlueprintBootstrapResult, error)
}

type DeliveryDraftPlanService interface {
	CreateDeliveryDraft(context.Context, domainidentity.Principal, domaindelivery.DeliveryDraftInput) (domaindelivery.DeliveryDraft, error)
	GetDeliveryDraft(context.Context, domainidentity.Principal, string) (domaindelivery.DeliveryDraft, error)
	ConfirmDeliveryDraft(context.Context, domainidentity.Principal, string) (domaindelivery.DeliveryDraftConfirmResult, error)
	CreateDeliveryPlan(context.Context, domainidentity.Principal, domaindelivery.DeliveryPlanInput) (domaindelivery.DeliveryPlan, error)
	GetDeliveryPlan(context.Context, domainidentity.Principal, string) (domaindelivery.DeliveryPlan, error)
	ConfirmDeliveryPlan(context.Context, domainidentity.Principal, string) (domaindelivery.DeliveryPlanConfirmResult, error)
	DecideDeliveryPlanApproval(context.Context, domainidentity.Principal, string, domaindelivery.DeliveryPlanApprovalInput) (domaindelivery.DeliveryPlan, error)
}

type DeliveryExecutionActionService interface {
	CancelExecutionTask(context.Context, domainidentity.Principal, string, domaindelivery.ExecutionTaskActionInput) (domaindelivery.ExecutionTask, error)
	RetryExecutionTask(context.Context, domainidentity.Principal, string, domaindelivery.ExecutionTaskActionInput) (domaindelivery.ExecutionTask, error)
}

type DeliveryRunnerService interface {
	GetExecutionTaskForRunner(context.Context, string) (domaindelivery.ExecutionTask, error)
	RecordCallback(context.Context, domaindelivery.ExecutionCallbackInput) (domaindelivery.ExecutionTask, error)
	ClaimExecutionTask(context.Context, []string, string, string) (domaindelivery.ExecutionTask, error)
}

type DeliveryService interface {
	DeliveryApplicationService
	DeliveryReleaseService
	DeliveryKubernetesImportService
	DeliveryExecutionQueryService
	DeliveryRuntimeService
	DeliveryApplicationLogService
	DeliveryBlueprintService
	DeliveryDraftPlanService
	DeliveryExecutionActionService
	DeliveryRunnerService
}

type DeliveryAgentAuthenticator interface {
	AuthenticateAgentExecution(context.Context, string, string) error
}

type DeliveryServices struct {
	Helm         DeliveryHelmService
	Agents       DeliveryAgentAuthenticator
	Applications DeliveryApplicationService
	Pods         DeliveryApplicationPodsService
	Releases     DeliveryReleaseService
	Imports      DeliveryKubernetesImportService
	Executions   DeliveryExecutionQueryService
	Runtime      DeliveryRuntimeService
	Blueprints   DeliveryBlueprintService
	Drafts       DeliveryDraftPlanService
	Actions      DeliveryExecutionActionService
	Runner       DeliveryRunnerService
	Logs         DeliveryApplicationLogService
}

type DeliveryHandler struct {
	helm         DeliveryHelmService
	agents       DeliveryAgentAuthenticator
	applications DeliveryApplicationService
	pods         DeliveryApplicationPodsService
	releases     DeliveryReleaseService
	imports      DeliveryKubernetesImportService
	executions   DeliveryExecutionQueryService
	runtime      DeliveryRuntimeService
	blueprints   DeliveryBlueprintService
	drafts       DeliveryDraftPlanService
	actions      DeliveryExecutionActionService
	runner       DeliveryRunnerService
	logs         DeliveryApplicationLogService
	runnerKeys   keyring.Ring
}

func NewDeliveryHandler(service DeliveryService, runnerToken string) *DeliveryHandler {
	return NewDeliveryHandlerWithRunnerKeys(service, legacyRunnerKeyring(runnerToken))
}

func NewDeliveryHandlerWithRunnerKeys(service DeliveryService, keys keyring.Ring) *DeliveryHandler {
	pods, _ := service.(DeliveryApplicationPodsService)
	return NewDeliveryHandlerWithServices(DeliveryServices{
		Applications: service, Releases: service, Executions: service, Runtime: service,
		Imports: service, Blueprints: service, Drafts: service, Actions: service, Runner: service, Logs: service, Pods: pods,
	}, keys)
}

func NewDeliveryHandlerWithServices(services DeliveryServices, keys keyring.Ring) *DeliveryHandler {
	return &DeliveryHandler{
		helm:         services.Helm,
		agents:       services.Agents,
		applications: services.Applications, pods: services.Pods, releases: services.Releases, executions: services.Executions,
		imports: services.Imports, runtime: services.Runtime, blueprints: services.Blueprints, drafts: services.Drafts,
		actions: services.Actions, runner: services.Runner, logs: services.Logs, runnerKeys: keys,
	}
}

func (h *DeliveryHandler) GetApplicationDetail(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.applications.GetApplicationDetail(c.Request.Context(), principal, c.Param("applicationID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) GetApplicationRuntimeDetail(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.applications.GetApplicationRuntimeDetail(c.Request.Context(), principal, c.Param("applicationID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) ListApplicationEnvironmentNavigation(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	items, err := h.applications.ListApplicationEnvironmentNavigation(c.Request.Context(), principal, c.Param("applicationID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, items)
}

func (h *DeliveryHandler) GetApplicationEnvironmentRuntimeSummary(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.applications.GetApplicationEnvironmentRuntimeSummary(c.Request.Context(), principal, c.Param("applicationID"), c.Param("applicationEnvironmentID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.GzipItem(c, item)
}

func (h *DeliveryHandler) GetApplicationServicePods(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if h.pods == nil {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.pods.GetApplicationServicePods(c.Request.Context(), principal, c.Param("applicationID"), c.Param("applicationEnvironmentID"), c.Param("serviceID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.GzipItem(c, item)
}

func (h *DeliveryHandler) GetApplicationWorkloadRuntimeDetail(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.applications.GetApplicationWorkloadRuntimeDetail(
		c.Request.Context(),
		principal,
		c.Param("applicationID"),
		c.Param("applicationEnvironmentID"),
		c.Param("workloadName"),
	)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) GetApplicationEnvironmentDetail(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.applications.GetApplicationEnvironmentDetail(c.Request.Context(), principal, c.Param("applicationEnvironmentID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) UpdateApplicationEnvironmentTargetOwnership(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var payload struct {
		sohaapi.ApplicationEnvironmentTargetOwnershipRequest
		Generation *int64 `json:"rootCRGeneration"`
	}
	body := http.MaxBytesReader(c.Writer, c.Request.Body, 8*1024)
	if err := jsonv2.UnmarshalRead(body, &payload, jsonv2.RejectUnknownMembers(true)); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid target ownership payload")
		return
	}
	req := payload.ApplicationEnvironmentTargetOwnershipRequest
	if !req.OwnershipMode.Valid() || payload.Generation != nil && *payload.Generation < 1 || utf8.RuneCountInString(req.ExecutorKind) > 64 ||
		utf8.RuneCountInString(req.ConfigRef) > 128 || utf8.RuneCountInString(req.ExpectedUID) > 128 || utf8.RuneCountInString(req.ExpectedSpecDigest) > 128 {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid target ownership fields")
		return
	}
	if payload.Generation != nil {
		req.RootCRGeneration = *payload.Generation
	}
	item, err := h.imports.UpdateApplicationEnvironmentTargetOwnership(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("applicationEnvironmentID"), c.Param("targetID"), req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) TriggerApplicationDeliveryAction(c *gin.Context) {
	var req dto.ApplicationDeliveryActionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid application delivery action payload")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	repositoryRefs := make([]domainbuild.RepositoryRef, 0, len(req.RepositoryRefs))
	for _, item := range req.RepositoryRefs {
		repositoryRefs = append(repositoryRefs, domainbuild.RepositoryRef{
			RepositoryID: item.RepositoryID,
			RefType:      item.RefType,
			RefName:      item.RefName,
		})
	}
	item, err := h.applications.TriggerApplicationDeliveryAction(c.Request.Context(), principal, c.Param("applicationID"), domaindelivery.ApplicationDeliveryActionInput{
		Action:                   domaindelivery.ApplicationDeliveryActionKind(req.Action),
		ApplicationEnvironmentID: req.ApplicationEnvironmentID,
		TargetID:                 req.TargetID,
		TargetIDs:                req.TargetIDs,
		BuildSourceID:            req.BuildSourceID,
		RefType:                  req.RefType,
		RefName:                  req.RefName,
		RepositoryRefs:           repositoryRefs,
		ImageTag:                 req.ImageTag,
		ReleaseName:              req.ReleaseName,
		ContainerName:            req.ContainerName,
		ValuesContent:            req.ValuesContent,
		Variables:                req.Variables,
		BuildArgs:                req.BuildArgs,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusAccepted, item)
}

func (h *DeliveryHandler) ListReleaseBoard(c *gin.Context) {
	limit, ok := parseNonNegativeDeliveryQuery(c, "limit", 0)
	if !ok {
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	items, err := h.releases.ListReleaseBoard(c.Request.Context(), principal, domaindelivery.ReleaseBoardFilter{
		ApplicationID: c.Query("applicationId"),
		EnvironmentID: c.Query("environmentId"),
		Limit:         limit,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}

func parseNonNegativeDeliveryQuery(c *gin.Context, name string, fallback int) (int, bool) {
	raw := strings.TrimSpace(c.Query(name))
	if raw == "" {
		return fallback, true
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 0 {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", name+" must be a non-negative integer")
		return 0, false
	}
	return value, true
}

func (h *DeliveryHandler) ListTargetCandidates(c *gin.Context) {
	limit := 0
	if raw := c.Query("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "limit must be an integer")
			return
		}
		limit = parsed
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	page, err := h.imports.ListKubernetesImportCandidates(c.Request.Context(), principal, domaindelivery.KubernetesImportCandidateFilter{
		ClusterID: c.Query("clusterId"), Namespace: c.Query("namespace"), Search: c.Query("search"), Limit: limit,
		WorkloadKind: c.Query("workloadKind"), CRDName: c.Query("crdName"),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.JSON(c, http.StatusOK, page)
}

func (h *DeliveryHandler) GetImportedTargetSource(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")
	item, err := h.imports.GetImportedTargetSource(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("applicationEnvironmentID"), c.Param("targetID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) ImportMappedKubernetesServices(c *gin.Context) {
	h.importKubernetesServices(c, true)
}

func (h *DeliveryHandler) ImportKubernetesServices(c *gin.Context) {
	h.importKubernetesServices(c, false)
}

func (h *DeliveryHandler) importKubernetesServices(c *gin.Context, mapped bool) {
	var request domaindelivery.KubernetesServiceImportInput
	if err := c.ShouldBindJSON(&request); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid Kubernetes service import payload")
		return
	}
	if mapped && !slices.ContainsFunc(request.Workloads, func(item domaindelivery.KubernetesWorkloadImportInput) bool {
		return strings.TrimSpace(item.ServiceID) != ""
	}) {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "mapped import requires an existing serviceId")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.imports.ImportKubernetesServices(c.Request.Context(), principal, request)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) ImportMappedHelmReleases(c *gin.Context) {
	h.importHelmReleases(c, true)
}

func (h *DeliveryHandler) ImportHelmReleases(c *gin.Context) {
	h.importHelmReleases(c, false)
}

func (h *DeliveryHandler) importHelmReleases(c *gin.Context, mapped bool) {
	var request domaindelivery.HelmReleaseImportInput
	if err := c.ShouldBindJSON(&request); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid Helm release import payload")
		return
	}
	if mapped && !slices.ContainsFunc(request.Releases, func(item domaindelivery.HelmReleaseImportItem) bool { return strings.TrimSpace(item.ServiceID) != "" }) {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "mapped import requires an existing serviceId")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.imports.ImportHelmReleases(c.Request.Context(), principal, request)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) ListReleaseBundles(c *gin.Context) {
	limit, ok := parseNonNegativeDeliveryQuery(c, "limit", 50)
	if !ok {
		return
	}
	offset, ok := parseNonNegativeDeliveryQuery(c, "offset", 0)
	if !ok {
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	items, err := h.releases.ListReleaseBundles(c.Request.Context(), principal, domaindelivery.ReleaseBundleFilter{
		ApplicationID:            c.Query("applicationId"),
		ApplicationEnvironmentID: c.Query("applicationEnvironmentId"),
		Status:                   c.Query("status"),
		ArtifactKind:             c.Query("artifactKind"),
		ManifestDigest:           c.Query("manifestDigest"),
		Limit:                    limit,
		Offset:                   offset,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}

func (h *DeliveryHandler) GetReleaseBundle(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.releases.GetReleaseBundle(c.Request.Context(), principal, c.Param("bundleID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) ListExecutionTasks(c *gin.Context) {
	limit, ok := parseNonNegativeDeliveryQuery(c, "limit", 50)
	if !ok {
		return
	}
	offset, ok := parseNonNegativeDeliveryQuery(c, "offset", 0)
	if !ok {
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	items, err := h.executions.ListExecutionTasks(c.Request.Context(), principal, domaindelivery.ExecutionTaskFilter{
		ApplicationID:            c.Query("applicationId"),
		ApplicationEnvironmentID: c.Query("applicationEnvironmentId"),
		ReleaseBundleID:          c.Query("releaseBundleId"),
		Status:                   c.Query("status"),
		ProviderKind:             c.Query("providerKind"),
		Limit:                    limit,
		Offset:                   offset,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	writeDeliveryList(c, items)
}

func (h *DeliveryHandler) GetExecutionTask(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.executions.GetExecutionTask(c.Request.Context(), principal, c.Param("taskID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) ListExecutionLogs(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	items, err := h.executions.ListExecutionLogs(c.Request.Context(), principal, c.Param("taskID"), parseLimit(c.Query("limit"), 200))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}

func (h *DeliveryHandler) ListArtifacts(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	items, err := h.executions.ListArtifacts(c.Request.Context(), principal, domaindelivery.ArtifactFilter{
		ApplicationID:            c.Query("applicationId"),
		ApplicationEnvironmentID: c.Query("applicationEnvironmentId"),
		WorkflowRunID:            c.Query("workflowRunId"),
		WorkflowNodeID:           c.Query("workflowNodeId"),
		ReleaseBundleID:          c.Query("releaseBundleId"),
		ExecutionTaskID:          c.Query("executionTaskId"),
		Kind:                     c.Query("kind"),
		Digest:                   c.Query("digest"),
		Status:                   c.Query("status"),
		Limit:                    parseLimit(c.Query("limit"), 100),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	writeDeliveryList(c, items)
}

func (h *DeliveryHandler) ListExecutionArtifacts(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	items, err := h.executions.ListExecutionArtifacts(c.Request.Context(), principal, c.Param("taskID"))
	if err != nil {
		writeError(c, err)
		return
	}
	writeDeliveryList(c, items)
}

func (h *DeliveryHandler) GetBuildRuntimeDetail(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.runtime.GetBuildRuntimeDetail(c.Request.Context(), principal, c.Param("buildID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) GetWorkflowRuntimeDetail(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.runtime.GetWorkflowRuntimeDetail(c.Request.Context(), principal, c.Param("workflowRunID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) GetReleaseRuntimeDetail(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.runtime.GetReleaseRuntimeDetail(c.Request.Context(), principal, c.Param("releaseID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) GetReleaseBundleRuntimeDetail(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.runtime.GetReleaseBundleRuntimeDetail(c.Request.Context(), principal, c.Param("bundleID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) GetExecutionTaskRuntimeDetail(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.runtime.GetExecutionTaskRuntimeDetail(c.Request.Context(), principal, c.Param("taskID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) ListReleaseBundleArtifacts(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	items, err := h.executions.ListReleaseBundleArtifacts(c.Request.Context(), principal, c.Param("bundleID"))
	if err != nil {
		writeError(c, err)
		return
	}
	writeDeliveryList(c, items)
}

func (h *DeliveryHandler) ListDeliveryBlueprints(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	items, err := h.blueprints.ListDeliveryBlueprints(c.Request.Context(), principal)
	if err != nil {
		writeError(c, err)
		return
	}
	writeDeliveryList(c, items)
}

func (h *DeliveryHandler) CreateDeliveryBlueprint(c *gin.Context) {
	input, err := decodeDeliveryBlueprintRequest(c)
	if err != nil {
		writeError(c, fmt.Errorf("%w: %v", apperrors.ErrInvalidArgument, err))
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.blueprints.CreateDeliveryBlueprint(c.Request.Context(), principal, input)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusCreated, item)
}

func (h *DeliveryHandler) UpdateDeliveryBlueprint(c *gin.Context) {
	input, err := decodeDeliveryBlueprintRequest(c)
	if err != nil {
		writeError(c, fmt.Errorf("%w: %v", apperrors.ErrInvalidArgument, err))
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.blueprints.UpdateDeliveryBlueprint(c.Request.Context(), principal, c.Param("blueprintID"), input)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) GetDeliveryBlueprintUsage(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.blueprints.GetDeliveryBlueprintUsage(c.Request.Context(), principal, c.Param("blueprintID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) RenderDeliveryBlueprintSpec(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.blueprints.RenderDeliveryBlueprintSpec(c.Request.Context(), principal, c.Param("blueprintID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) BootstrapApplicationFromBlueprint(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.blueprints.BootstrapApplicationFromBlueprint(c.Request.Context(), principal, c.Param("blueprintID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) CreateDeliveryDraft(c *gin.Context) {
	input, err := decodeDeliveryDraftRequest(c)
	if err != nil {
		writeError(c, fmt.Errorf("%w: %v", apperrors.ErrInvalidArgument, err))
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.drafts.CreateDeliveryDraft(c.Request.Context(), principal, input)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusCreated, item)
}

func (h *DeliveryHandler) GetDeliveryDraft(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.drafts.GetDeliveryDraft(c.Request.Context(), principal, c.Param("draftID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) ConfirmDeliveryDraft(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.drafts.ConfirmDeliveryDraft(c.Request.Context(), principal, c.Param("draftID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) CreateDeliveryPlan(c *gin.Context) {
	var req dto.DeliveryPlanRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid delivery plan payload")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.drafts.CreateDeliveryPlan(c.Request.Context(), principal, deliveryPlanInputFromRequest(req))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusCreated, item)
}

func (h *DeliveryHandler) GetDeliveryPlan(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.drafts.GetDeliveryPlan(c.Request.Context(), principal, c.Param("planID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) ConfirmDeliveryPlan(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.drafts.ConfirmDeliveryPlan(c.Request.Context(), principal, c.Param("planID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusAccepted, item)
}

func (h *DeliveryHandler) DecideDeliveryPlanApproval(c *gin.Context) {
	var req dto.DeliveryPlanApprovalRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid delivery plan approval payload")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.drafts.DecideDeliveryPlanApproval(c.Request.Context(), principal, c.Param("planID"), domaindelivery.DeliveryPlanApprovalInput{Action: req.Action, Comment: req.Comment})
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) GetExecutionTaskRunnerStatus(c *gin.Context) {
	if !authorizeDeliveryRunnerKeys(c, h.runnerKeys) {
		apiresponse.Error(c, http.StatusUnauthorized, "unauthorized", "invalid runner token")
		return
	}
	item, err := h.runner.GetExecutionTaskForRunner(c.Request.Context(), c.Param("taskID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) RecordExecutionCallback(c *gin.Context) {
	var req dto.ExecutionCallbackRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid execution callback payload")
		return
	}
	item, err := h.runner.RecordCallback(c.Request.Context(), domaindelivery.ExecutionCallbackInput{
		CallbackToken: req.CallbackToken,
		Status:        req.Status,
		Payload:       req.Payload,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusAccepted, item)
}

func (h *DeliveryHandler) ClaimExecutionTask(c *gin.Context) {
	var req dto.ClaimExecutionTaskRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid execution claim payload")
		return
	}
	var serviceAccountID string
	if accessCtx := apiMiddleware.AccessContextFromContext(c); accessCtx.TokenKind == "service_account_token" {
		principal := apiMiddleware.PrincipalFromContext(c)
		if accessCtx.SubjectType != "service_account" || strings.TrimSpace(req.AgentID) == "" || req.AgentID != principal.UserID {
			apiresponse.Error(c, http.StatusForbidden, "access_denied", "authenticated service account does not match claimed agentId")
			return
		}
		serviceAccountID = principal.UserID
	}
	providers := h.authorizedExecutionProviders(c, req.ProviderKinds)
	if len(providers) == 0 {
		apiresponse.Error(c, http.StatusUnauthorized, "unauthorized", "no authorized execution providers")
		return
	}
	c.Header("Cache-Control", "no-store")
	ctx := appexecution.WithRunnerClaimAuthentication(c.Request.Context(), serviceAccountID)
	var item domaindelivery.ExecutionTask
	var err error
	if runner, ok := h.runner.(interface {
		ClaimExecutionTaskWithLabels(context.Context, []string, string, string, map[string]string) (domaindelivery.ExecutionTask, error)
	}); ok {
		item, err = runner.ClaimExecutionTaskWithLabels(ctx, providers, req.AgentID, req.RuntimeEndpoint, req.RunnerLabels)
	} else {
		item, err = h.runner.ClaimExecutionTask(ctx, providers, req.AgentID, req.RuntimeEndpoint)
	}
	if err != nil {
		if errors.Is(err, apperrors.ErrNotFound) {
			c.Status(http.StatusNoContent)
			return
		}
		writeError(c, err)
		return
	}
	if domaindelivery.RequiresManifestAdmission(item) {
		if !item.ManifestAdmissionValidated {
			writeError(c, apperrors.ErrUnsupportedOperation)
			return
		}
		c.Header(domaindelivery.ManifestAdmissionHeader, "1")
	}
	apiresponse.Item(c, http.StatusAccepted, item)
}

func decodeDeliveryBlueprintRequest(c *gin.Context) (domaindelivery.DeliveryBlueprintInput, error) {
	var req dto.DeliveryBlueprintRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		return domaindelivery.DeliveryBlueprintInput{}, errors.New("invalid delivery blueprint payload")
	}
	var input domaindelivery.DeliveryBlueprintInput
	if err := remarshal(req, &input); err != nil {
		return input, errors.New("invalid delivery blueprint payload")
	}
	return input, nil
}

func decodeDeliveryDraftRequest(c *gin.Context) (domaindelivery.DeliveryDraftInput, error) {
	var req dto.DeliveryDraftRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		return domaindelivery.DeliveryDraftInput{}, errors.New("invalid delivery draft payload")
	}
	draft := domaindelivery.BlueprintApplicationDraft{}
	if err := remarshal(req.ApplicationDraft, &draft); err != nil {
		return domaindelivery.DeliveryDraftInput{}, errors.New("invalid applicationDraft payload")
	}
	services := []domaindelivery.DeliveryDraftService{}
	if err := remarshal(req.Services, &services); err != nil {
		return domaindelivery.DeliveryDraftInput{}, errors.New("invalid services payload")
	}
	buildSources := []domainapp.BuildSourceInput{}
	if err := remarshal(req.BuildSources, &buildSources); err != nil {
		return domaindelivery.DeliveryDraftInput{}, errors.New("invalid buildSources payload")
	}
	environmentBindings := []domaindelivery.BlueprintEnvironmentBindingTemplate{}
	if err := remarshal(req.EnvironmentBindings, &environmentBindings); err != nil {
		return domaindelivery.DeliveryDraftInput{}, errors.New("invalid environmentBindings payload")
	}
	files := make([]domaindelivery.BlueprintFileTemplate, 0, len(req.Files))
	for _, item := range req.Files {
		files = append(files, domaindelivery.BlueprintFileTemplate{
			Path:     item.Path,
			Kind:     item.Kind,
			Content:  item.Content,
			Required: item.Required,
			Purpose:  item.Purpose,
		})
	}
	return domaindelivery.DeliveryDraftInput{
		IdempotencyKey:      req.IdempotencyKey,
		ID:                  req.ID,
		Source:              req.Source,
		ApplicationDraft:    draft,
		Services:            services,
		BuildSources:        buildSources,
		EnvironmentBindings: environmentBindings,
		Files:               files,
		ExecutionHints:      req.ExecutionHints,
		PostCreateActions:   req.PostCreateActions,
	}, nil
}

func deliveryPlanInputFromRequest(req dto.DeliveryPlanRequest) domaindelivery.DeliveryPlanInput {
	manifestRevision := 0
	if req.ManifestRevision != nil {
		manifestRevision = *req.ManifestRevision
	}
	helmRevision := 0
	if req.HelmRevision != nil {
		helmRevision = *req.HelmRevision
	}
	return domaindelivery.DeliveryPlanInput{
		ManifestRevision:         manifestRevision,
		HelmRevision:             helmRevision,
		ID:                       req.ID,
		Source:                   req.Source,
		ApplicationID:            req.ApplicationID,
		ApplicationEnvironmentID: req.ApplicationEnvironmentID,
		Action:                   domaindelivery.ApplicationDeliveryActionKind(req.Action),
		TargetID:                 req.TargetID,
		TargetIDs:                req.TargetIDs,
		BuildSourceID:            req.BuildSourceID,
		ReleaseBundleID:          req.ReleaseBundleID,
		RefType:                  req.RefType,
		RefName:                  req.RefName,
		ImageTag:                 req.ImageTag,
		ReleaseName:              req.ReleaseName,
		ContainerName:            req.ContainerName,
		Reason:                   req.Reason,
		Variables:                req.Variables,
		BuildArgs:                req.BuildArgs,
	}
}

func remarshal(source any, target any) error {
	payload, err := json.Marshal(source)
	if err != nil {
		return err
	}
	return json.Unmarshal(payload, target)
}

func (h *DeliveryHandler) GetImportedTargetRelations(c *gin.Context) {
	reader, ok := h.imports.(DeliveryTargetRelationsService)
	if !ok {
		apiresponse.Error(c, 503, "unsupported_operation", "resource relationships unavailable")
		return
	}
	c.Header("Cache-Control", "no-store")
	item, err := reader.GetImportedTargetRelations(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("applicationEnvironmentID"), c.Param("targetID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
