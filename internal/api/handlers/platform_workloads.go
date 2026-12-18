package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	contractresource "github.com/opensoha/soha/contracts/resource"
	"github.com/opensoha/soha/internal/api/dto"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func (h *podResourceHandler) ListPods(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace, ok := parseListNamespaces(c)
	if !ok {
		return
	}
	items, err := h.reader.ListPods(c.Request.Context(), principal, c.Param("clusterID"), namespace)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}
func (h *podResourceHandler) GetWorkloadOverview(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace, ok := parseListNamespaces(c)
	if !ok {
		return
	}
	item, err := h.reader.GetWorkloadOverview(c.Request.Context(), principal, c.Param("clusterID"), namespace)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *podResourceHandler) GetPodDetail(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.DefaultQuery("namespace", "default")
	item, err := h.reader.GetPodDetail(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("podName"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *podResourceHandler) DeletePod(c *gin.Context) {
	expectedUID, err := expectedWorkloadUID(c)
	if err != nil {
		writeError(c, err)
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.DefaultQuery("namespace", "default")
	respondWorkloadDelete(c, h.editor.DeletePodWithExpectedUID(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("podName"), expectedUID))
}

func respondWorkloadDelete(c *gin.Context, err error) {
	if err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func expectedWorkloadUID(c *gin.Context) (string, error) {
	query, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil {
		return "", fmt.Errorf("%w: invalid delete query", apperrors.ErrInvalidArgument)
	}
	values, supplied := query["expectedUid"]
	if !supplied {
		return "", nil
	}
	if len(values) != 1 || !contractresource.ValidWorkloadUID(values[0]) {
		return "", fmt.Errorf("%w: expectedUid must contain one valid workload UID", apperrors.ErrInvalidArgument)
	}
	return values[0], nil
}
func (h *podResourceHandler) GetPodLogs(c *gin.Context) {
	expectedUID, valid := podExpectedUID(c)
	if !valid {
		return
	}
	c.Header("Cache-Control", "no-store")
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.DefaultQuery("namespace", "default")
	tailLines := int64(parseLimit(c.Query("tailLines"), 200))
	sinceSeconds := int64(parseLimit(c.Query("sinceSeconds"), 0))
	previous := strings.EqualFold(c.Query("previous"), "true")
	item, err := h.reader.GetPodLogs(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("podName"), c.Query("container"), tailLines, sinceSeconds, previous, expectedUID)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *podResourceHandler) GetPodYAML(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.DefaultQuery("namespace", "default")
	item, err := h.editor.GetPodYAML(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("podName"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *podResourceHandler) ApplyPodYAML(c *gin.Context) {
	var req dto.ApplyResourceYAMLRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid pod yaml payload")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.DefaultQuery("namespace", "default")
	item, err := h.editor.ApplyPodYAML(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("podName"), req.Content)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *podResourceHandler) GetPodMetrics(c *gin.Context) {
	query, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil || !singleNonemptyPodMetricFilter(query, "expectedUid") || !singleNonemptyPodMetricFilter(query, "container") {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "Pod metrics filters must be specified once and non-empty")
		return
	}
	c.Header("Cache-Control", "no-store")
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.DefaultQuery("namespace", "default")
	rangeMinutes, stepSeconds := parseMetricsWindow(c)
	item, err := h.diagnostics.GetPodMetricsForIdentity(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("podName"), query.Get("expectedUid"), query.Get("container"), rangeMinutes, stepSeconds)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func singleNonemptyPodMetricFilter(query url.Values, key string) bool {
	values, present := query[key]
	return !present || (len(values) == 1 && strings.TrimSpace(values[0]) != "")
}
func (h *podResourceHandler) ExecPod(c *gin.Context) {
	var req dto.ExecPodRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Command == "" {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "command is required")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.DefaultQuery("namespace", "default")
	item, err := h.diagnostics.ExecPod(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("podName"), req.Container, req.Command, req.TimeoutSeconds)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *deploymentResourceHandler) ListDeployments(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace, ok := parseListNamespaces(c)
	if !ok {
		return
	}
	items, err := h.reader.ListDeployments(c.Request.Context(), principal, c.Param("clusterID"), namespace)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}
func (h *deploymentResourceHandler) GetDeploymentDetail(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.DefaultQuery("namespace", "default")
	item, err := h.reader.GetDeploymentDetail(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("deploymentName"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *deploymentResourceHandler) GetDeploymentYAML(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.DefaultQuery("namespace", "default")
	item, err := h.reader.GetDeploymentYAML(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("deploymentName"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *deploymentResourceHandler) ApplyDeploymentYAML(c *gin.Context) {
	var req dto.ApplyResourceYAMLRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid deployment yaml payload")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.DefaultQuery("namespace", "default")
	item, err := h.editor.ApplyDeploymentYAML(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("deploymentName"), req.Content)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *deploymentResourceHandler) GetDeploymentMetrics(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.DefaultQuery("namespace", "default")
	rangeMinutes, stepSeconds := parseMetricsWindow(c)
	item, err := h.reader.GetDeploymentMetrics(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("deploymentName"), rangeMinutes, stepSeconds)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *deploymentResourceHandler) GetDeploymentRolloutStatus(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.DefaultQuery("namespace", "default")
	item, err := h.reader.GetDeploymentRolloutStatus(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("deploymentName"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *deploymentResourceHandler) ListDeploymentRollouts(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.DefaultQuery("namespace", "default")
	items, err := h.editor.ListDeploymentRolloutHistory(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("deploymentName"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}
func (h *statefulSetResourceHandler) ListStatefulSets(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace, ok := parseListNamespaces(c)
	if !ok {
		return
	}
	items, err := h.reader.ListStatefulSets(c.Request.Context(), principal, c.Param("clusterID"), namespace)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}
func (h *statefulSetResourceHandler) GetStatefulSetDetail(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.Query("namespace")
	item, err := h.reader.GetStatefulSetDetail(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("statefulSetName"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *statefulSetResourceHandler) GetStatefulSetYAML(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.Query("namespace")
	item, err := h.reader.GetStatefulSetYAML(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("statefulSetName"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *statefulSetResourceHandler) ApplyStatefulSetYAML(c *gin.Context) {
	var req dto.ApplyResourceYAMLRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid statefulset yaml payload")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.Query("namespace")
	item, err := h.editor.ApplyStatefulSetYAML(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("statefulSetName"), req.Content)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *statefulSetResourceHandler) GetStatefulSetMetrics(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.DefaultQuery("namespace", "default")
	rangeMinutes, stepSeconds := parseMetricsWindow(c)
	item, err := h.reader.GetStatefulSetMetrics(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("statefulSetName"), rangeMinutes, stepSeconds)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *daemonSetResourceHandler) ListDaemonSets(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace, ok := parseListNamespaces(c)
	if !ok {
		return
	}
	items, err := h.reader.ListDaemonSets(c.Request.Context(), principal, c.Param("clusterID"), namespace)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}
func (h *daemonSetResourceHandler) GetDaemonSetDetail(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.Query("namespace")
	item, err := h.reader.GetDaemonSetDetail(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("daemonSetName"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *daemonSetResourceHandler) GetDaemonSetYAML(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.Query("namespace")
	item, err := h.reader.GetDaemonSetYAML(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("daemonSetName"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *daemonSetResourceHandler) ApplyDaemonSetYAML(c *gin.Context) {
	var req dto.ApplyResourceYAMLRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid daemonset yaml payload")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.Query("namespace")
	item, err := h.editor.ApplyDaemonSetYAML(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("daemonSetName"), req.Content)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *daemonSetResourceHandler) GetDaemonSetMetrics(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.DefaultQuery("namespace", "default")
	rangeMinutes, stepSeconds := parseMetricsWindow(c)
	item, err := h.reader.GetDaemonSetMetrics(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("daemonSetName"), rangeMinutes, stepSeconds)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *jobResourceHandler) ListJobs(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace, ok := parseListNamespaces(c)
	if !ok {
		return
	}
	items, err := h.service.ListJobs(c.Request.Context(), principal, c.Param("clusterID"), namespace)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}
func (h *jobResourceHandler) GetJobDetail(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.Query("namespace")
	item, err := h.service.GetJobDetail(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("jobName"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *jobResourceHandler) GetJobMetrics(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.DefaultQuery("namespace", "default")
	rangeMinutes, stepSeconds := parseMetricsWindow(c)
	item, err := h.service.GetJobMetrics(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("jobName"), rangeMinutes, stepSeconds)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *jobResourceHandler) GetJobYAML(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.Query("namespace")
	item, err := h.service.GetJobYAML(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("jobName"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *jobResourceHandler) ApplyJobYAML(c *gin.Context) {
	var req dto.ApplyResourceYAMLRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid job yaml payload")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.Query("namespace")
	item, err := h.service.ApplyJobYAML(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("jobName"), req.Content)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

type jobRerunService interface {
	RerunJob(context.Context, domainidentity.Principal, string, string, string, string, string) (domainresource.JobDetailView, error)
}

type cronJobTriggerService interface {
	TriggerCronJob(context.Context, domainidentity.Principal, string, string, string, string, string) (domainresource.JobDetailView, error)
}

func decodeBatchJobTriggerBody(c *gin.Context) (expectedUID, jobName string, ok bool) {
	if c.Request.Body == nil || c.Request.ContentLength == 0 {
		return "", "", true
	}
	var req struct {
		ExpectedUID string `json:"expectedUid"`
		JobName     string `json:"jobName"`
	}
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		if errors.Is(err, io.EOF) {
			return "", "", true
		}
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid batch job action payload")
		return "", "", false
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid batch job action payload")
		return "", "", false
	}
	return req.ExpectedUID, req.JobName, true
}

func (h *jobResourceHandler) RerunJob(c *gin.Context) {
	expectedUID, jobName, ok := decodeBatchJobTriggerBody(c)
	if !ok {
		return
	}
	runner, ok := h.service.(jobRerunService)
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.DefaultQuery("namespace", "default")
	item, err := runner.RerunJob(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("jobName"), expectedUID, jobName)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusCreated, item)
}
func (h *cronJobResourceHandler) ListCronJobs(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace, ok := parseListNamespaces(c)
	if !ok {
		return
	}
	items, err := h.service.ListCronJobs(c.Request.Context(), principal, c.Param("clusterID"), namespace)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}
func (h *cronJobResourceHandler) GetCronJobDetail(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.Query("namespace")
	item, err := h.service.GetCronJobDetail(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("cronJobName"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *cronJobResourceHandler) GetCronJobYAML(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.Query("namespace")
	item, err := h.service.GetCronJobYAML(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("cronJobName"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *cronJobResourceHandler) ApplyCronJobYAML(c *gin.Context) {
	var req dto.ApplyResourceYAMLRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid cronjob yaml payload")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.Query("namespace")
	item, err := h.service.ApplyCronJobYAML(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("cronJobName"), req.Content)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *cronJobResourceHandler) SetCronJobSuspend(c *gin.Context) {
	var req struct {
		Suspend bool `json:"suspend"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid cronjob suspend payload")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.DefaultQuery("namespace", "default")
	item, err := h.service.SetCronJobSuspend(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("cronJobName"), req.Suspend)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *cronJobResourceHandler) TriggerCronJob(c *gin.Context) {
	expectedUID, jobName, ok := decodeBatchJobTriggerBody(c)
	if !ok {
		return
	}
	triggerer, ok := h.service.(cronJobTriggerService)
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.DefaultQuery("namespace", "default")
	item, err := triggerer.TriggerCronJob(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("cronJobName"), expectedUID, jobName)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusCreated, item)
}
func (h *workloadInventoryResourceHandler) ListReplicaSets(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace, ok := parseListNamespaces(c)
	if !ok {
		return
	}
	items, err := h.service.ListReplicaSets(c.Request.Context(), principal, c.Param("clusterID"), namespace)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}
func (h *workloadInventoryResourceHandler) GetReplicaSetDetail(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.service.GetReplicaSetDetail(c.Request.Context(), principal, c.Param("clusterID"), c.Query("namespace"), c.Param("replicaSetName"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *workloadInventoryResourceHandler) GetReplicaSetMetrics(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.DefaultQuery("namespace", "default")
	rangeMinutes, stepSeconds := parseMetricsWindow(c)
	item, err := h.service.GetReplicaSetMetrics(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("replicaSetName"), rangeMinutes, stepSeconds)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *workloadInventoryResourceHandler) GetReplicationControllerMetrics(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.DefaultQuery("namespace", "default")
	rangeMinutes, stepSeconds := parseMetricsWindow(c)
	item, err := h.service.GetReplicationControllerMetrics(c.Request.Context(), principal, c.Param("clusterID"), namespace, c.Param("name"), rangeMinutes, stepSeconds)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *workloadInventoryResourceHandler) ListReplicationControllers(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace, ok := parseListNamespaces(c)
	if !ok {
		return
	}
	items, err := h.service.ListReplicationControllers(c.Request.Context(), principal, c.Param("clusterID"), namespace)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}
func (h *workloadInventoryResourceHandler) GetReplicationControllerDetail(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.service.GetReplicationControllerDetail(c.Request.Context(), principal, c.Param("clusterID"), c.Query("namespace"), c.Param("name"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *workloadInventoryResourceHandler) GetReplicaSetYAML(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.Query("namespace")
	item, err := h.generic.GetResourceYAML(c.Request.Context(), principal, c.Param("clusterID"), namespace, "ReplicaSet", c.Param("replicaSetName"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *workloadInventoryResourceHandler) GetReplicationControllerYAML(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.Query("namespace")
	item, err := h.generic.GetResourceYAML(c.Request.Context(), principal, c.Param("clusterID"), namespace, "ReplicationController", c.Param("name"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *workloadInventoryResourceHandler) ApplyReplicationControllerYAML(c *gin.Context) {
	var req dto.ApplyResourceYAMLRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid replicationcontroller yaml payload")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.Query("namespace")
	item, err := h.generic.ApplyResourceYAMLByKind(c.Request.Context(), principal, c.Param("clusterID"), namespace, "ReplicationController", c.Param("name"), req.Content)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *workloadInventoryResourceHandler) ApplyReplicaSetYAML(c *gin.Context) {
	var req dto.ApplyResourceYAMLRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid replicaset yaml payload")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace := c.Query("namespace")
	item, err := h.generic.ApplyResourceYAMLByKind(c.Request.Context(), principal, c.Param("clusterID"), namespace, "ReplicaSet", c.Param("replicaSetName"), req.Content)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *workloadInventoryResourceHandler) ListHorizontalPodAutoscalers(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace, ok := parseListNamespaces(c)
	if !ok {
		return
	}
	items, err := h.service.ListHorizontalPodAutoscalers(c.Request.Context(), principal, c.Param("clusterID"), namespace)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}
func (h *workloadInventoryResourceHandler) GetHorizontalPodAutoscalerDetail(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.service.GetHorizontalPodAutoscalerDetail(c.Request.Context(), principal, c.Param("clusterID"), c.Query("namespace"), c.Param("name"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
func (h *workloadInventoryResourceHandler) ListPodDisruptionBudgets(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	namespace, ok := parseListNamespaces(c)
	if !ok {
		return
	}
	items, err := h.service.ListPodDisruptionBudgets(c.Request.Context(), principal, c.Param("clusterID"), namespace)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}
func (h *workloadInventoryResourceHandler) GetPodDisruptionBudgetDetail(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.service.GetPodDisruptionBudgetDetail(c.Request.Context(), principal, c.Param("clusterID"), c.Query("namespace"), c.Param("name"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

// RegisterWorkloadDeleteRoutes wires DELETE endpoints for built-in workloads using
// the existing route param names (`:deploymentName`, etc.) to avoid route conflicts
// with other GET/PUT entries already registered in router.go.
func (h *workloadInventoryResourceHandler) RegisterWorkloadDeleteRoutes(group gin.IRoutes) {
	group.DELETE("/clusters/:clusterID/workloads/deployments/:deploymentName", h.deleteDeployment)
	entries := []struct {
		path  string
		param string
		kind  string
	}{
		{"/clusters/:clusterID/workloads/statefulsets/:statefulSetName", "statefulSetName", "StatefulSet"},
		{"/clusters/:clusterID/workloads/daemonsets/:daemonSetName", "daemonSetName", "DaemonSet"},
		{"/clusters/:clusterID/workloads/jobs/:jobName", "jobName", "Job"},
		{"/clusters/:clusterID/workloads/cronjobs/:cronJobName", "cronJobName", "CronJob"},
		{"/clusters/:clusterID/workloads/replicasets/:replicaSetName", "replicaSetName", "ReplicaSet"},
		{"/clusters/:clusterID/workloads/replicationcontrollers/:name", "name", "ReplicationController"},
	}
	for _, entry := range entries {
		kind := entry.kind
		paramName := entry.param
		group.DELETE(entry.path, func(c *gin.Context) {
			principal := apiMiddleware.PrincipalFromContext(c)
			namespace := c.Query("namespace")
			if err := h.generic.DeleteResourceByKind(c.Request.Context(), principal, c.Param("clusterID"), namespace, kind, c.Param(paramName)); err != nil {
				writeError(c, err)
				return
			}
			c.Status(http.StatusNoContent)
		})
	}
}
func (h *workloadInventoryResourceHandler) deleteDeployment(c *gin.Context) {
	expectedUID, err := expectedWorkloadUID(c)
	if err != nil {
		writeError(c, err)
		return
	}
	ctx, principal := c.Request.Context(), apiMiddleware.PrincipalFromContext(c)
	clusterID, namespace, name := c.Param("clusterID"), c.Query("namespace"), c.Param("deploymentName")
	if expectedUID == "" {
		respondWorkloadDelete(c, h.generic.DeleteResourceByKind(ctx, principal, clusterID, namespace, "Deployment", name))
		return
	}
	respondWorkloadDelete(c, h.generic.DeleteDeploymentWithExpectedUID(ctx, principal, clusterID, namespace, name, expectedUID))
}

func (h *deploymentResourceHandler) RestartDeployment(c *gin.Context) {
	var req dto.RestartDeploymentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid restart deployment payload")
		return
	}
	if req.Namespace == "" || req.Name == "" {
		writeError(c, fmt.Errorf("%w: namespace and name are required", apperrors.ErrInvalidArgument))
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	if err := h.editor.RestartDeployment(c.Request.Context(), principal, c.Param("clusterID"), req.Namespace, req.Name); err != nil {
		writeError(c, err)
		return
	}
	apiresponse.JSON(c, http.StatusOK, gin.H{"status": "ok"})
}
func (h *deploymentResourceHandler) ScaleDeployment(c *gin.Context) {
	handleScaleResource(c, "invalid scale deployment payload", h.editor.ScaleDeployment)
}
func (h *statefulSetResourceHandler) RestartStatefulSet(c *gin.Context) {
	var req dto.RestartStatefulSetRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid restart statefulset payload")
		return
	}
	if req.Namespace == "" || req.Name == "" {
		writeError(c, fmt.Errorf("%w: namespace and name are required", apperrors.ErrInvalidArgument))
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	if err := h.editor.RestartStatefulSet(c.Request.Context(), principal, c.Param("clusterID"), req.Namespace, req.Name); err != nil {
		writeError(c, err)
		return
	}
	apiresponse.JSON(c, http.StatusOK, gin.H{"status": "ok"})
}
func (h *statefulSetResourceHandler) ScaleStatefulSet(c *gin.Context) {
	handleScaleResource(c, "invalid scale statefulset payload", h.editor.ScaleStatefulSet)
}

type scaleResourceRequest struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Replicas  int32  `json:"replicas"`
}

func handleScaleResource(c *gin.Context, invalidPayload string, scale func(context.Context, domainidentity.Principal, string, string, string, int32) error) {
	var req scaleResourceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", invalidPayload)
		return
	}
	if req.Namespace == "" || req.Name == "" {
		writeError(c, fmt.Errorf("%w: namespace and name are required", apperrors.ErrInvalidArgument))
		return
	}
	if req.Replicas < 0 {
		writeError(c, fmt.Errorf("%w: replicas must be greater than or equal to zero", apperrors.ErrInvalidArgument))
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	if err := scale(c.Request.Context(), principal, c.Param("clusterID"), req.Namespace, req.Name, req.Replicas); err != nil {
		writeError(c, err)
		return
	}
	apiresponse.JSON(c, http.StatusOK, gin.H{"status": "ok"})
}
func (h *daemonSetResourceHandler) RestartDaemonSet(c *gin.Context) {
	var req dto.RestartDaemonSetRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid restart daemonset payload")
		return
	}
	if req.Namespace == "" || req.Name == "" {
		writeError(c, fmt.Errorf("%w: namespace and name are required", apperrors.ErrInvalidArgument))
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	if err := h.editor.RestartDaemonSet(c.Request.Context(), principal, c.Param("clusterID"), req.Namespace, req.Name); err != nil {
		writeError(c, err)
		return
	}
	apiresponse.JSON(c, http.StatusOK, gin.H{"status": "ok"})
}
func (h *deploymentResourceHandler) RollbackDeployment(c *gin.Context) {
	var req dto.RollbackDeploymentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid rollback deployment payload")
		return
	}
	if req.Namespace == "" || req.Name == "" || req.Revision == "" {
		writeError(c, fmt.Errorf("%w: namespace, name, and revision are required", apperrors.ErrInvalidArgument))
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.editor.RollbackDeployment(c.Request.Context(), principal, c.Param("clusterID"), req.Namespace, req.Name, req.Revision)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

// An absent UID keeps the legacy protocol; an explicitly malformed UID never downgrades it.
func podExpectedUID(c *gin.Context) (string, bool) {
	query, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "malformed session query")
		c.Abort()
		return "", false
	}
	values, present := query["expectedUid"]
	if !present {
		return "", true
	}
	if len(values) != 1 || strings.TrimSpace(values[0]) == "" {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "expectedUid must be one non-empty value")
		c.Abort()
		return "", false
	}
	return values[0], true
}
