package resource

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	domainaccess "github.com/opensoha/soha/internal/domain/access"
	domaincluster "github.com/opensoha/soha/internal/domain/cluster"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	domainsettings "github.com/opensoha/soha/internal/domain/settings"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type prometheusRangeResponse struct {
	Status string `json:"status"`
	Data   struct {
		ResultType string `json:"resultType"`
		Result     []struct {
			Values [][]any `json:"values"`
		} `json:"result"`
	} `json:"data"`
	Error string `json:"error"`
}

type prometheusInstantResponse struct {
	Status string `json:"status"`
	Data   struct {
		ResultType string `json:"resultType"`
		Result     []struct {
			Metric map[string]string `json:"metric"`
			Value  []any             `json:"value"`
		} `json:"result"`
	} `json:"data"`
	Error string `json:"error"`
}

type metricDefinition struct {
	Key   string
	Label string
	Unit  string
	Query string
}

type podUsageSummary struct {
	CPU    string
	Memory string
}

type podUsageValue struct {
	CPUCores    float64
	MemoryBytes float64
	CPUKnown    bool
	MemoryKnown bool
}

type podIdentity struct {
	Name      string
	Namespace string
}

type metricsSupport struct {
	*resourceAccess
	resolver   ConnectionResolver
	agent      AgentClientFactory[PrometheusAgent]
	httpClient *http.Client
}

type workloadMetricsRequest struct {
	principal    domainidentity.Principal
	clusterID    string
	namespace    string
	kind         string
	name         string
	rangeMinutes int
	stepSeconds  int
}

func (w *Workloads) GetPodMetrics(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, podName string, rangeMinutes, stepSeconds int) (domainresource.PodMetricsView, error) {
	return w.GetPodMetricsForIdentity(ctx, principal, clusterID, namespace, podName, "", "", rangeMinutes, stepSeconds)
}

func (w *Workloads) GetPodMetricsForIdentity(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, podName, expectedUID, container string, rangeMinutes, stepSeconds int) (domainresource.PodMetricsView, error) {
	if !validPodMetricSelection(expectedUID, container) {
		return domainresource.PodMetricsView{}, fmt.Errorf("%w: invalid Pod metrics identity or container", apperrors.ErrInvalidArgument)
	}
	s := w
	connection, _, err := s.authorize(ctx, principal, clusterID, namespace, "Pod", domainaccess.ActionList)
	if err != nil {
		return domainresource.PodMetricsView{}, err
	}
	if expectedUID != "" {
		if err := w.checkPodMetricIdentity(ctx, principal, clusterID, namespace, podName, expectedUID, container); err != nil {
			return domainresource.PodMetricsView{}, err
		}
	}
	view := domainresource.PodMetricsView{
		PodName:      podName,
		Namespace:    namespace,
		Source:       "prometheus",
		GeneratedAt:  time.Now().UTC().Format(time.RFC3339),
		RangeMinutes: rangeMinutes,
		StepSeconds:  stepSeconds,
	}
	ctx = context.WithValue(ctx, prometheusClusterKey{}, connection.Summary.ID)
	settings := s.resolveClusterPrometheusSettings(ctx, connection.Summary.ID)
	if rangeMinutes <= 0 {
		rangeMinutes = settings.DefaultRangeMinutes
	}
	if rangeMinutes <= 0 {
		rangeMinutes = 60
	}
	if stepSeconds <= 0 {
		stepSeconds = settings.StepSeconds
	}
	if stepSeconds <= 0 {
		stepSeconds = 60
	}
	view.RangeMinutes = rangeMinutes
	view.StepSeconds = stepSeconds
	view.GrafanaBaseURL = settings.GrafanaBaseURL
	if !settings.Enabled || strings.TrimSpace(settings.BaseURL) == "" {
		view.Message = "prometheus is not configured"
		_ = s.recordAudit(ctx, principal, connection.Summary.ID, namespace, "Pod", podName, "metrics", "success", view.Message)
		return view, nil
	}

	view.Configured = true
	queryRange := time.Duration(rangeMinutes) * time.Minute
	clusterLabelValue := prometheusClusterValue(settings, clusterID)
	definitions := buildPodMetricDefinitions(namespace, podName, clusterLabelValue, settings.ClusterLabel)
	if expectedUID != "" {
		definitions = buildIdentityPodMetrics(namespace, podName, expectedUID, container, clusterLabelValue, settings.ClusterLabel)
	}
	series, firstError := s.queryMetricSeries(ctx, settings.BaseURL, settings.BearerToken, definitions, queryRange, time.Duration(stepSeconds)*time.Second)
	if expectedUID != "" {
		if err := w.checkPodMetricIdentity(ctx, principal, clusterID, namespace, podName, expectedUID, container); err != nil {
			return domainresource.PodMetricsView{}, err
		}
	}
	if err := setPodMetricResults(&view, expectedUID != "", series, firstError); err != nil {
		return domainresource.PodMetricsView{}, err
	}
	_ = s.recordAudit(ctx, principal, connection.Summary.ID, namespace, "Pod", podName, "metrics", "success", fmt.Sprintf("read pod metrics via prometheus with %d series", len(series)))
	return view, nil
}

func setPodMetricResults(view *domainresource.PodMetricsView, scoped bool, series []domainresource.MetricSeriesView, firstError string) error {
	view.Series = series
	if len(series) != 0 {
		if scoped && firstError != "" {
			view.Message = "partial Pod metrics: some Prometheus queries were unavailable"
		}
		return nil
	}
	if firstError != "" {
		if scoped {
			return fmt.Errorf("%w: Prometheus could not read Pod metrics", apperrors.ErrClusterUnready)
		}
		view.Message = firstError
	} else if scoped {
		view.Message = "prometheus returned no UID-confirmed samples for the selected Pod and range"
	} else {
		view.Message = "prometheus returned no pod metrics for the selected range"
	}
	return nil
}

func (w *Workloads) GetDeploymentMetrics(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, deploymentName string, rangeMinutes, stepSeconds int) (domainresource.ResourceMetricsView, error) {
	request := newWorkloadMetricsRequest(principal, clusterID, namespace, "Deployment", deploymentName, rangeMinutes, stepSeconds)
	return getWorkloadMetrics(ctx, w, request, bindWorkloadDetail(w, ctx, request, (*Workloads).GetDeploymentDetail), deploymentSelector)
}

func (w *Workloads) GetStatefulSetMetrics(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, statefulSetName string, rangeMinutes, stepSeconds int) (domainresource.ResourceMetricsView, error) {
	request := newWorkloadMetricsRequest(principal, clusterID, namespace, "StatefulSet", statefulSetName, rangeMinutes, stepSeconds)
	return getWorkloadMetrics(ctx, w, request, bindWorkloadDetail(w, ctx, request, (*Workloads).GetStatefulSetDetail), statefulSetSelector)
}

func (w *Workloads) GetDaemonSetMetrics(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, daemonSetName string, rangeMinutes, stepSeconds int) (domainresource.ResourceMetricsView, error) {
	request := newWorkloadMetricsRequest(principal, clusterID, namespace, "DaemonSet", daemonSetName, rangeMinutes, stepSeconds)
	return getWorkloadMetrics(ctx, w, request, bindWorkloadDetail(w, ctx, request, (*Workloads).GetDaemonSetDetail), daemonSetSelector)
}

// GetJobMetrics uses the current Job's owned Pods, not a reusable name selector.
func (w *Workloads) GetJobMetrics(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, name string, rangeMinutes, stepSeconds int) (domainresource.ResourceMetricsView, error) {
	detail, err := w.GetJobDetail(ctx, principal, clusterID, namespace, name)
	if err != nil {
		return domainresource.ResourceMetricsView{}, err
	}
	return w.queryResourceMetrics(ctx, principal, clusterID, namespace, "Job", name, ownedPodNames(detail.Pods, namespace), rangeMinutes, stepSeconds)
}

// GetReplicaSetMetrics reuses the provider's current-UID Pod membership, never a label-only selector.
func (w *Workloads) GetReplicaSetMetrics(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, name string, rangeMinutes, stepSeconds int) (domainresource.ResourceMetricsView, error) {
	namespace = strings.TrimSpace(namespace)
	if namespace == "" {
		namespace = "default"
	}
	detail, err := w.GetReplicaSetDetail(ctx, principal, clusterID, namespace, name)
	if err != nil {
		return domainresource.ResourceMetricsView{}, err
	}
	return w.queryResourceMetrics(ctx, principal, clusterID, namespace, "ReplicaSet", name, ownedPodNames(detail.Pods, namespace), rangeMinutes, stepSeconds)
}

// GetReplicationControllerMetrics reuses the provider's current-UID Pod membership, never a label-only selector.
func (w *Workloads) GetReplicationControllerMetrics(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, name string, rangeMinutes, stepSeconds int) (domainresource.ResourceMetricsView, error) {
	namespace = strings.TrimSpace(namespace)
	if namespace == "" {
		namespace = "default"
	}
	detail, err := w.GetReplicationControllerDetail(ctx, principal, clusterID, namespace, name)
	if err != nil {
		return domainresource.ResourceMetricsView{}, err
	}
	return w.queryResourceMetrics(ctx, principal, clusterID, namespace, "ReplicationController", name, ownedPodNames(detail.Pods, namespace), rangeMinutes, stepSeconds)
}

func ownedPodNames(pods []domainresource.PodView, namespace string) []string {
	names := make([]string, 0, len(pods))
	for _, pod := range pods {
		if pod.Namespace == namespace && strings.TrimSpace(pod.Name) != "" {
			names = append(names, pod.Name)
		}
	}
	return names
}

func newWorkloadMetricsRequest(principal domainidentity.Principal, clusterID, namespace, kind, name string, rangeMinutes, stepSeconds int) workloadMetricsRequest {
	return workloadMetricsRequest{
		principal: principal, clusterID: clusterID, namespace: namespace,
		kind: kind, name: name, rangeMinutes: rangeMinutes, stepSeconds: stepSeconds,
	}
}

func bindWorkloadDetail[T any](w *Workloads, ctx context.Context, request workloadMetricsRequest, get func(*Workloads, context.Context, domainidentity.Principal, string, string, string) (T, error)) func() (T, error) {
	return func() (T, error) {
		return get(w, ctx, request.principal, request.clusterID, request.namespace, request.name)
	}
}

func getWorkloadMetrics[T any](ctx context.Context, w *Workloads, request workloadMetricsRequest, loadDetail func() (T, error), selectorOf func(T) map[string]string) (domainresource.ResourceMetricsView, error) {
	view := domainresource.ResourceMetricsView{
		ResourceKind: request.kind,
		ResourceName: request.name,
		Namespace:    request.namespace,
		Source:       "prometheus",
		GeneratedAt:  time.Now().UTC().Format(time.RFC3339),
		RangeMinutes: request.rangeMinutes,
		StepSeconds:  request.stepSeconds,
	}
	connection, _, err := w.authorize(ctx, request.principal, request.clusterID, request.namespace, request.kind, domainaccess.ActionList)
	if err != nil {
		return view, err
	}
	detail, err := loadDetail()
	if err != nil {
		return view, err
	}
	selector := selectorOf(detail)
	pods, err := w.listPodsBySelector(ctx, connection, request.clusterID, request.namespace, selector)
	if err != nil {
		return view, err
	}
	names := selectPodsBySelector(pods, selector)
	return w.queryResourceMetrics(
		ctx, request.principal, connection.Summary.ID, request.namespace,
		request.kind, request.name, names, request.rangeMinutes, request.stepSeconds,
	)
}

func deploymentSelector(detail domainresource.DeploymentDetailView) map[string]string {
	return detail.Selector
}
func statefulSetSelector(detail domainresource.StatefulSetDetailView) map[string]string {
	return detail.Selector
}
func daemonSetSelector(detail domainresource.DaemonSetDetailView) map[string]string {
	return detail.Selector
}

func (n *Network) GetServiceMetrics(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, serviceName string, rangeMinutes, stepSeconds int) (domainresource.ResourceMetricsView, error) {
	s := n
	view := domainresource.ResourceMetricsView{
		ResourceKind: "Service",
		ResourceName: serviceName,
		Namespace:    namespace,
		Source:       "prometheus",
		GeneratedAt:  time.Now().UTC().Format(time.RFC3339),
		RangeMinutes: rangeMinutes,
		StepSeconds:  stepSeconds,
	}
	connection, _, err := s.authorize(ctx, principal, clusterID, namespace, "Service", domainaccess.ActionList)
	if err != nil {
		return view, err
	}
	selector, err := n.serviceSelector(ctx, connection, principal, clusterID, namespace, serviceName)
	if err != nil {
		return view, err
	}
	pods, err := n.listPodsBySelector(ctx, connection, principal, clusterID, namespace, selector)
	if err != nil {
		return view, err
	}
	names := selectPodsBySelector(pods, selector)
	return s.queryResourceMetrics(ctx, principal, connection.Summary.ID, namespace, "Service", serviceName, names, rangeMinutes, stepSeconds)
}

func (n *Network) serviceSelector(ctx context.Context, connection domaincluster.Connection, principal domainidentity.Principal, clusterID, namespace, name string) (map[string]string, error) {
	if connection.Summary.ConnectionMode != domaincluster.ConnectionModeAgent {
		if getter, ok := n.directReader.(interface {
			GetService(context.Context, string, string, string) (domainresource.ServiceView, error)
		}); ok {
			item, err := getter.GetService(ctx, clusterID, namespace, name)
			return item.Selector, err
		}
	}
	items, err := n.ListServices(ctx, principal, clusterID, namespace)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if item.Name == name {
			return item.Selector, nil
		}
	}
	return nil, nil
}

func (w *Workloads) listPodsBySelector(ctx context.Context, connection domaincluster.Connection, clusterID, namespace string, selector map[string]string) ([]domainresource.PodView, error) {
	route, err := w.routePods(connection, clusterID)
	if err != nil {
		return nil, err
	}
	items, err := route.ListPodsBySelector(ctx, namespace, selector)
	if err != nil {
		return nil, route.RuntimeError(err)
	}
	return items, nil
}

func (n *Network) listPodsBySelector(ctx context.Context, connection domaincluster.Connection, principal domainidentity.Principal, clusterID, namespace string, selector map[string]string) ([]domainresource.PodView, error) {
	if workloads, ok := n.pods.(*Workloads); ok {
		return workloads.listPodsBySelector(ctx, connection, clusterID, namespace, selector)
	}
	items, err := n.pods.ListPods(ctx, principal, clusterID, namespace)
	if err != nil {
		return nil, err
	}
	return filterPodsBySelector(items, selector), nil
}

func (s *metricsSupport) queryResourceMetrics(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, kind, name string, podNames []string, rangeMinutes, stepSeconds int) (domainresource.ResourceMetricsView, error) {
	ctx = context.WithValue(ctx, prometheusClusterKey{}, clusterID)
	view := domainresource.ResourceMetricsView{
		ResourceKind: kind,
		ResourceName: name,
		Namespace:    namespace,
		Source:       "prometheus",
		GeneratedAt:  time.Now().UTC().Format(time.RFC3339),
		RangeMinutes: rangeMinutes,
		StepSeconds:  stepSeconds,
	}
	settings := s.resolveClusterPrometheusSettings(ctx, clusterID)
	if rangeMinutes <= 0 {
		rangeMinutes = settings.DefaultRangeMinutes
	}
	if rangeMinutes <= 0 {
		rangeMinutes = 60
	}
	if stepSeconds <= 0 {
		stepSeconds = settings.StepSeconds
	}
	if stepSeconds <= 0 {
		stepSeconds = 60
	}
	view.RangeMinutes = rangeMinutes
	view.StepSeconds = stepSeconds
	view.GrafanaBaseURL = settings.GrafanaBaseURL
	if !settings.Enabled || strings.TrimSpace(settings.BaseURL) == "" {
		view.Message = "prometheus is not configured"
		return view, nil
	}
	view.Configured = true
	if len(podNames) == 0 {
		view.Message = "no matching pods were resolved for the selected resource"
		return view, nil
	}
	queryRange := time.Duration(rangeMinutes) * time.Minute
	definitions := buildPodSetMetricDefinitions(namespace, podNames, prometheusClusterValue(settings, clusterID), settings.ClusterLabel)
	series, firstError := s.queryMetricSeries(ctx, settings.BaseURL, settings.BearerToken, definitions, queryRange, time.Duration(stepSeconds)*time.Second)
	view.Series = series
	if firstError != "" && len(series) == 0 {
		view.Message = firstError
	}
	if firstError == "" && len(series) == 0 {
		view.Message = "prometheus returned no metrics for the selected resource"
	}
	_ = s.recordAudit(ctx, principal, clusterID, namespace, kind, name, "metrics", "success", fmt.Sprintf("read %s metrics via prometheus with %d series", strings.ToLower(kind), len(series)))
	return view, nil
}

func buildPodMetricDefinitions(namespace, podName, clusterID, clusterLabel string) []metricDefinition {
	matchers := []string{
		fmt.Sprintf(`namespace=%q`, namespace),
		fmt.Sprintf(`pod=%q`, podName),
	}
	if strings.TrimSpace(clusterLabel) != "" && strings.TrimSpace(clusterID) != "" {
		matchers = append(matchers, fmt.Sprintf(`%s=%q`, clusterLabel, clusterID))
	}
	podFilter := strings.Join(matchers, ",")
	containerFilter := strings.Join(append(append([]string{}, matchers...), `container!=""`, `container!="POD"`), ",")
	return []metricDefinition{
		{
			Key:   "cpu",
			Label: "CPU Usage",
			Unit:  "cores",
			Query: fmt.Sprintf(`sum(rate(container_cpu_usage_seconds_total{%s}[5m]))`, containerFilter),
		},
		{
			Key:   "memory",
			Label: "Memory Working Set",
			Unit:  "bytes",
			Query: fmt.Sprintf(`sum(container_memory_working_set_bytes{%s})`, containerFilter),
		},
		{
			Key:   "network_rx",
			Label: "Network Receive",
			Unit:  "bytes/s",
			Query: fmt.Sprintf(`sum(rate(container_network_receive_bytes_total{%s}[5m]))`, podFilter),
		},
		{
			Key:   "network_tx",
			Label: "Network Transmit",
			Unit:  "bytes/s",
			Query: fmt.Sprintf(`sum(rate(container_network_transmit_bytes_total{%s}[5m]))`, podFilter),
		},
		{
			Key:   "disk_read",
			Label: "Disk Read",
			Unit:  "bytes/s",
			Query: fmt.Sprintf(`sum(rate(container_fs_reads_bytes_total{%s}[5m]))`, containerFilter),
		},
		{
			Key:   "disk_write",
			Label: "Disk Write",
			Unit:  "bytes/s",
			Query: fmt.Sprintf(`sum(rate(container_fs_writes_bytes_total{%s}[5m]))`, containerFilter),
		},
		{
			Key:   "connections",
			Label: "Open Connections",
			Unit:  "count",
			Query: fmt.Sprintf(`sum(container_sockets{%s})`, containerFilter),
		},
		{
			Key:   "filesystem",
			Label: "Container Filesystem Usage",
			Unit:  "bytes",
			Query: fmt.Sprintf(`sum(container_fs_usage_bytes{%s})`, containerFilter),
		},
		{
			Key:   "restarts",
			Label: "Cumulative Container Restarts",
			Unit:  "count",
			Query: fmt.Sprintf(`sum(kube_pod_container_status_restarts_total{%s})`, podFilter),
		},
		{
			Key:   "cpu_throttled",
			Label: "CPU Throttled Periods",
			Unit:  "%",
			Query: fmt.Sprintf(`100 * sum(rate(container_cpu_cfs_throttled_periods_total{%s}[5m])) / (sum(rate(container_cpu_cfs_periods_total{%s}[5m])) > 0)`, containerFilter, containerFilter),
		},
		{
			Key:   "oom_events",
			Label: "Cumulative OOM Events",
			Unit:  "count",
			Query: fmt.Sprintf(`sum(container_oom_events_total{%s})`, containerFilter),
		},
	}
}

func buildPodSetMetricDefinitions(namespace string, podNames []string, clusterID, clusterLabel string) []metricDefinition {
	escapedPods := make([]string, 0, len(podNames))
	for _, podName := range podNames {
		podName = strings.TrimSpace(podName)
		if podName == "" {
			continue
		}
		escapedPods = append(escapedPods, regexp.QuoteMeta(podName))
	}
	if len(escapedPods) == 0 {
		return nil
	}
	matchers := []string{
		fmt.Sprintf(`namespace=%q`, namespace),
		fmt.Sprintf(`pod=~%q`, strings.Join(escapedPods, "|")),
	}
	if strings.TrimSpace(clusterLabel) != "" && strings.TrimSpace(clusterID) != "" {
		matchers = append(matchers, fmt.Sprintf(`%s=%q`, clusterLabel, clusterID))
	}
	podFilter := strings.Join(matchers, ",")
	containerFilter := strings.Join(append(append([]string{}, matchers...), `container!=""`, `container!="POD"`), ",")
	return []metricDefinition{
		{Key: "cpu", Label: "CPU Usage", Unit: "cores", Query: fmt.Sprintf(`sum(rate(container_cpu_usage_seconds_total{%s}[5m]))`, containerFilter)},
		{Key: "memory", Label: "Memory Working Set", Unit: "bytes", Query: fmt.Sprintf(`sum(container_memory_working_set_bytes{%s})`, containerFilter)},
		{Key: "network_rx", Label: "Network Receive", Unit: "bytes/s", Query: fmt.Sprintf(`sum(rate(container_network_receive_bytes_total{%s}[5m]))`, podFilter)},
		{Key: "network_tx", Label: "Network Transmit", Unit: "bytes/s", Query: fmt.Sprintf(`sum(rate(container_network_transmit_bytes_total{%s}[5m]))`, podFilter)},
		{Key: "disk_read", Label: "Disk Read", Unit: "bytes/s", Query: fmt.Sprintf(`sum(rate(container_fs_reads_bytes_total{%s}[5m]))`, containerFilter)},
		{Key: "disk_write", Label: "Disk Write", Unit: "bytes/s", Query: fmt.Sprintf(`sum(rate(container_fs_writes_bytes_total{%s}[5m]))`, containerFilter)},
		{Key: "connections", Label: "Open Connections", Unit: "count", Query: fmt.Sprintf(`sum(container_sockets{%s})`, containerFilter)},
	}
}

func buildPodSetMetricMatcher(namespace string, podNames []string, clusterID, clusterLabel string) string {
	escapedPods := make([]string, 0, len(podNames))
	for _, podName := range podNames {
		podName = strings.TrimSpace(podName)
		if podName == "" {
			continue
		}
		escapedPods = append(escapedPods, regexp.QuoteMeta(podName))
	}
	if len(escapedPods) == 0 {
		return ""
	}
	matchers := []string{
		fmt.Sprintf(`namespace=%q`, namespace),
		fmt.Sprintf(`pod=~%q`, strings.Join(escapedPods, "|")),
		`container!=""`,
		`container!="POD"`,
	}
	if strings.TrimSpace(clusterLabel) != "" && strings.TrimSpace(clusterID) != "" {
		matchers = append(matchers, fmt.Sprintf(`%s=%q`, clusterLabel, clusterID))
	}
	return strings.Join(matchers, ",")
}

func (s *metricsSupport) listPodUsageSummaries(ctx context.Context, clusterID string, pods []domainresource.PodView) map[string]podUsageSummary {
	if len(pods) == 0 {
		return nil
	}

	settings := s.resolveClusterPrometheusSettings(ctx, clusterID)
	if !settings.Enabled || strings.TrimSpace(settings.BaseURL) == "" {
		return nil
	}

	rawPods := make([]podIdentity, 0, len(pods))
	for _, pod := range pods {
		rawPods = append(rawPods, podIdentity{Name: pod.Name, Namespace: pod.Namespace})
	}

	values, err := s.listScopedPodUsageValues(ctx, settings, clusterID, rawPods)
	if err != nil {
		return nil
	}

	out := make(map[string]podUsageSummary, len(pods))
	for _, pod := range pods {
		if value, ok := values[podMetricsKey(pod.Namespace, pod.Name)]; ok {
			summary := podUsageSummary{}
			if value.CPUKnown {
				summary.CPU = formatCPUUsage(value.CPUCores)
			}
			if value.MemoryKnown {
				summary.Memory = formatMemoryBytes(value.MemoryBytes)
			}
			if summary.CPU != "" || summary.Memory != "" {
				out[podMetricsKey(pod.Namespace, pod.Name)] = summary
			}
		}
	}
	return out
}

func (s *metricsSupport) resolveClusterPrometheusSettings(ctx context.Context, clusterID string) domainsettings.PrometheusSettings {
	settings := domainsettings.PrometheusSettings{
		DefaultRangeMinutes: 60,
		StepSeconds:         60,
	}
	applyPrometheusMetadataOverride(&settings, s.clusterPrometheusMetadata(ctx, clusterID))
	if !domaincluster.ValidPrometheusMetricIdentity(settings.ClusterLabel, settings.ClusterLabelValue) {
		settings.Enabled = false
		return settings
	}
	if strings.TrimSpace(settings.BaseURL) != "" {
		settings.Enabled = true
	}
	return settings
}

type prometheusSourceValidator interface {
	HasPrometheusSourceConflict(context.Context, domaincluster.Connection) (bool, error)
}

func (s *metricsSupport) clusterPrometheusMetadata(ctx context.Context, clusterID string) map[string]any {
	if s.resolver == nil || strings.TrimSpace(clusterID) == "" {
		return nil
	}
	connection, err := s.resolver.GetConnection(ctx, clusterID)
	if err != nil || domaincluster.VerifyExecutionConnection(ctx, connection) != nil {
		return nil
	}
	if validator, ok := s.resolver.(prometheusSourceValidator); ok && strings.TrimSpace(metadataValue(connection.Metadata, "prometheus_url")) != "" {
		if conflict, err := validator.HasPrometheusSourceConflict(ctx, connection); err != nil || conflict {
			return nil
		}
	}
	return connection.Metadata
}

func applyPrometheusMetadataOverride(settings *domainsettings.PrometheusSettings, metadata map[string]any) {
	if settings == nil || metadata == nil {
		return
	}
	if value := strings.TrimSpace(metadataValue(metadata, "prometheus_url")); value != "" {
		settings.BaseURL = value
		settings.Enabled = true
	}
	if value := strings.TrimSpace(metadataValue(metadata, "prometheus_bearer_token")); value != "" {
		settings.BearerToken = value
	}
	if value := strings.TrimSpace(metadataValue(metadata, "prometheus_cluster_label")); value != "" {
		settings.ClusterLabel = value
	}
	settings.ClusterLabelValue = strings.TrimSpace(metadataValue(metadata, "prometheus_cluster_label_value"))
	if value := strings.TrimSpace(metadataValue(metadata, "grafana_base_url")); value != "" {
		settings.GrafanaBaseURL = value
	}
}

func metadataValue(metadata map[string]any, key string) string {
	value, _ := metadata[key].(string)
	return value
}

func podMetricsKey(namespace, name string) string {
	return strings.TrimSpace(namespace) + "/" + strings.TrimSpace(name)
}

func (s *metricsSupport) listPodUsageValues(ctx context.Context, settings domainsettings.PrometheusSettings, clusterID string, pods []podIdentity) (map[string]podUsageValue, error) {
	ctx = context.WithValue(ctx, prometheusClusterKey{}, clusterID)
	if len(pods) == 0 || !settings.Enabled || strings.TrimSpace(settings.BaseURL) == "" {
		return nil, nil
	}
	podsByNamespace := groupPodNamesByNamespace(pods)
	if len(podsByNamespace) == 0 {
		return nil, nil
	}
	out := make(map[string]podUsageValue, len(pods))
	var firstErr error
	for namespace, names := range podsByNamespace {
		usage := s.queryNamespacePodUsage(ctx, settings, clusterID, namespace, names)
		if usage.cpuErr != nil && usage.memoryErr != nil {
			if firstErr == nil {
				firstErr = firstNonNilError(usage.cpuErr, usage.memoryErr)
			}
			continue
		}
		mergeNamespacePodUsage(out, namespace, names, usage)
	}
	if len(out) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

func groupPodNamesByNamespace(pods []podIdentity) map[string][]string {
	grouped := make(map[string][]string)
	seen := make(map[string]struct{}, len(pods))
	for _, pod := range pods {
		namespace := strings.TrimSpace(pod.Namespace)
		name := strings.TrimSpace(pod.Name)
		key := podMetricsKey(namespace, name)
		if namespace == "" || name == "" {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		grouped[namespace] = append(grouped[namespace], name)
	}
	return grouped
}

type namespacePodUsage struct {
	cpu       map[string]float64
	memory    map[string]float64
	cpuErr    error
	memoryErr error
}

func (s *metricsSupport) queryNamespacePodUsage(ctx context.Context, settings domainsettings.PrometheusSettings, clusterID, namespace string, names []string) namespacePodUsage {
	filter := buildPodSetMetricMatcher(namespace, names, prometheusClusterValue(settings, clusterID), settings.ClusterLabel)
	if filter == "" {
		return namespacePodUsage{}
	}
	return s.queryPodUsageWithFilter(ctx, settings, filter)
}

func (s *metricsSupport) queryPodUsageWithFilter(ctx context.Context, settings domainsettings.PrometheusSettings, filter string) namespacePodUsage {
	cpu, cpuErr := s.queryPrometheusInstantByPod(ctx, settings.BaseURL, settings.BearerToken, fmt.Sprintf(`sum by (pod) (rate(container_cpu_usage_seconds_total{%s}[5m]))`, filter))
	memory, memoryErr := s.queryPrometheusInstantByPod(ctx, settings.BaseURL, settings.BearerToken, fmt.Sprintf(`sum by (pod) (container_memory_working_set_bytes{%s})`, filter))
	return namespacePodUsage{cpu: cpu, memory: memory, cpuErr: cpuErr, memoryErr: memoryErr}
}

func mergeNamespacePodUsage(out map[string]podUsageValue, namespace string, names []string, values namespacePodUsage) {
	for _, name := range names {
		key := podMetricsKey(namespace, name)
		usage := out[key]
		if value, ok := values.cpu[name]; ok && validPodUsageValue(value) {
			usage.CPUCores = value
			usage.CPUKnown = true
		}
		if value, ok := values.memory[name]; ok && validPodUsageValue(value) {
			usage.MemoryBytes = value
			usage.MemoryKnown = true
		}
		if usage.CPUKnown || usage.MemoryKnown {
			out[key] = usage
		}
	}
}

// CPU and memory usage must be finite and nonnegative; zero is a real sample.
// Keep this restriction local to usage, since other metric families may be signed.
func validPodUsageValue(value float64) bool {
	return value >= 0 && !math.IsInf(value, 0)
}

func firstNonNilError(errors ...error) error {
	for _, err := range errors {
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *metricsSupport) queryMetricSeries(ctx context.Context, baseURL, bearerToken string, definitions []metricDefinition, queryRange, step time.Duration) ([]domainresource.MetricSeriesView, string) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	series := make([]domainresource.MetricSeriesView, 0, len(definitions))
	var firstError string
	for _, definition := range definitions {
		points, latest, queryErr := s.queryPrometheusRange(ctx, baseURL, bearerToken, definition.Query, queryRange, step)
		if queryErr != nil {
			if firstError == "" {
				firstError = queryErr.Error()
			}
			continue
		}
		if len(points) == 0 {
			continue
		}
		series = append(series, domainresource.MetricSeriesView{
			Key:    definition.Key,
			Label:  definition.Label,
			Unit:   definition.Unit,
			Latest: latest,
			Points: points,
		})
	}
	return series, firstError
}

func selectPodsBySelector(pods []domainresource.PodView, selector map[string]string) []string {
	if len(selector) == 0 {
		return nil
	}
	items := make([]string, 0)
	for _, pod := range pods {
		if labelsMatchSelector(pod.Labels, selector) {
			items = append(items, pod.Name)
		}
	}
	return items
}

func labelsMatchSelector(labels map[string]string, selector map[string]string) bool {
	if len(selector) == 0 {
		return false
	}
	for key, value := range selector {
		if strings.TrimSpace(labels[key]) != strings.TrimSpace(value) {
			return false
		}
	}
	return true
}

func (s *metricsSupport) queryPrometheusRange(ctx context.Context, baseURL, bearerToken, promQuery string, queryRange, step time.Duration) ([]domainresource.MetricPointView, float64, error) {
	end := time.Now().UTC()
	start := end.Add(-queryRange)
	requestURL, err := url.Parse(strings.TrimRight(baseURL, "/") + "/api/v1/query_range")
	if err != nil {
		return nil, 0, fmt.Errorf("%w: invalid prometheus url", apperrors.ErrInvalidArgument)
	}
	params := requestURL.Query()
	params.Set("query", promQuery)
	params.Set("start", strconv.FormatInt(start.Unix(), 10))
	params.Set("end", strconv.FormatInt(end.Unix(), 10))
	params.Set("step", strconv.FormatInt(int64(step.Seconds()), 10))
	requestURL.RawQuery = params.Encode()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL.String(), nil)
	if err != nil {
		return nil, 0, err
	}
	if strings.TrimSpace(bearerToken) != "" {
		request.Header.Set("Authorization", "Bearer "+strings.TrimSpace(bearerToken))
	}
	response, err := s.doPrometheusRequest(ctx, request)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %v", apperrors.ErrClusterUnready, err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode >= http.StatusBadRequest {
		return nil, 0, fmt.Errorf("%w: prometheus returned %s", apperrors.ErrClusterUnready, response.Status)
	}
	var payload prometheusRangeResponse
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		return nil, 0, err
	}
	if payload.Status != "success" {
		return nil, 0, fmt.Errorf("%w: %s", apperrors.ErrClusterUnready, strings.TrimSpace(payload.Error))
	}
	pointMap := map[int64]float64{}
	for _, result := range payload.Data.Result {
		for _, value := range result.Values {
			if len(value) < 2 {
				continue
			}
			timestamp, ok := asUnixTimestamp(value[0])
			if !ok {
				continue
			}
			floatValue, ok := asPrometheusFloat(value[1])
			if !ok {
				continue
			}
			pointMap[timestamp] += floatValue
		}
	}
	if len(pointMap) == 0 {
		return nil, 0, nil
	}
	timestamps := make([]int64, 0, len(pointMap))
	for timestamp := range pointMap {
		timestamps = append(timestamps, timestamp)
	}
	sort.Slice(timestamps, func(i, j int) bool { return timestamps[i] < timestamps[j] })
	points := make([]domainresource.MetricPointView, 0, len(timestamps))
	latest := 0.0
	for _, timestamp := range timestamps {
		value := pointMap[timestamp]
		latest = value
		points = append(points, domainresource.MetricPointView{
			Timestamp: time.Unix(timestamp, 0).UTC().Format(time.RFC3339),
			Value:     value,
		})
	}
	return points, latest, nil
}

func (s *metricsSupport) queryPrometheusInstantByPod(ctx context.Context, baseURL, bearerToken, promQuery string) (map[string]float64, error) {
	requestURL, err := url.Parse(strings.TrimRight(baseURL, "/") + "/api/v1/query")
	if err != nil {
		return nil, fmt.Errorf("%w: invalid prometheus url", apperrors.ErrInvalidArgument)
	}
	params := requestURL.Query()
	params.Set("query", promQuery)
	params.Set("time", strconv.FormatInt(time.Now().UTC().Unix(), 10))
	requestURL.RawQuery = params.Encode()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL.String(), nil)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(bearerToken) != "" {
		request.Header.Set("Authorization", "Bearer "+strings.TrimSpace(bearerToken))
	}

	response, err := s.doPrometheusRequest(ctx, request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode >= 400 {
		return nil, fmt.Errorf("prometheus request failed with status %d", response.StatusCode)
	}

	var payload prometheusInstantResponse
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		return nil, err
	}
	if payload.Status != "success" {
		if strings.TrimSpace(payload.Error) != "" {
			return nil, errors.New(payload.Error)
		}
		return nil, fmt.Errorf("prometheus instant query failed")
	}

	results := make(map[string]float64, len(payload.Data.Result))
	for _, item := range payload.Data.Result {
		podName := strings.TrimSpace(item.Metric["pod"])
		if podName == "" || len(item.Value) < 2 {
			continue
		}
		floatValue, ok := asPrometheusFloat(item.Value[1])
		if !ok {
			continue
		}
		results[podName] = floatValue
	}
	return results, nil
}

func asUnixTimestamp(value any) (int64, bool) {
	switch typed := value.(type) {
	case float64:
		return int64(typed), true
	case int64:
		return typed, true
	case int:
		return int64(typed), true
	default:
		return 0, false
	}
}

func asPrometheusFloat(value any) (float64, bool) {
	switch typed := value.(type) {
	case string:
		floatValue, err := strconv.ParseFloat(typed, 64)
		if err != nil {
			return 0, false
		}
		return floatValue, true
	case float64:
		return typed, true
	default:
		return 0, false
	}
}

func formatCPUUsage(value float64) string {
	if value == 0 {
		return "0"
	}
	if value < 1 {
		return fmt.Sprintf("%.0fm", value*1000)
	}
	return fmt.Sprintf("%.2f", value)
}

func formatMemoryBytes(value float64) string {
	if value == 0 {
		return "0 B"
	}
	const (
		kib = 1024
		mib = 1024 * kib
		gib = 1024 * mib
	)
	switch {
	case value >= gib:
		return fmt.Sprintf("%.1f Gi", value/gib)
	case value >= mib:
		return fmt.Sprintf("%.1f Mi", value/mib)
	case value >= kib:
		return fmt.Sprintf("%.1f Ki", value/kib)
	default:
		return fmt.Sprintf("%.0f B", value)
	}
}
