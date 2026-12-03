package resource

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	domainsettings "github.com/opensoha/soha/internal/domain/settings"
	"golang.org/x/sync/errgroup"
)

const finOpsSignalLabel = "soha_finops_signal"

func finOpsClusterLabelUsable(label string) bool {
	switch label {
	case "", "owner_kind", "owner_name", "owner_uid", "owner_is_controller", "replicaset", "replicaset_uid", "workload_uid", "deployment", finOpsSignalLabel:
		return false
	default:
		return true
	}
}

func (w *Workloads) queryFinOpsHistory(ctx context.Context, settings domainsettings.PrometheusSettings, clusterID string, workload finOpsWorkload, first time.Time) (finOpsHistory, string) {
	query := finOpsPromQL(settings, clusterID, workload)
	containers := workload.Spec.Template.Spec.Containers
	required := map[string]struct{}{}
	for _, container := range containers {
		required[container.Name] = struct{}{}
	}
	ctx = context.WithValue(ctx, prometheusClusterKey{}, clusterID)
	group, queryCtx := errgroup.WithContext(ctx)
	group.SetLimit(4)
	var segments [finOpsDays]finOpsHistory
	for index, window := range finOpsWindows(first) {
		group.Go(func() error {
			result := w.queryMonitoringRange(queryCtx, settings, query, window)
			if result.warnings {
				return fmt.Errorf("prometheus returned partial query warnings")
			}
			if result.quality == "not_collected" {
				return nil
			}
			if result.quality != "valid" {
				return fmt.Errorf("%s", result.reason)
			}
			replicas := int32(0)
			if workload.Spec.Replicas != nil && workload.Kind == "Deployment" {
				replicas = *workload.Spec.Replicas
			}
			segments[index] = finOpsSegment(result.series, required, workload.Metadata.UID, workload.Metadata.Namespace, window, workload.Metadata.CreationTimestamp, replicas)
			return nil
		})
	}
	if group.Wait() != nil || ctx.Err() != nil {
		return finOpsHistory{}, "prometheus_query_failed"
	}
	history := finOpsHistory{containers: make(map[string]finOpsSamples, len(required))}
	for _, segment := range segments {
		history.merge(segment)
	}
	if history.ownerPoints == 0 {
		return finOpsHistory{}, "historical_ownership_unverified"
	}
	return history, ""
}

func finOpsWindows(first time.Time) [finOpsDays]monitoringWindow {
	var windows [finOpsDays]monitoringWindow
	for index := range windows {
		start := first.Add(time.Duration(index) * 24 * time.Hour)
		windows[index] = monitoringWindow{from: start, to: start.Add(24*time.Hour - finOpsStep), step: int(finOpsStep / time.Second)}
	}
	return windows
}

func finOpsPromQL(settings domainsettings.PrometheusSettings, clusterID string, workload finOpsWorkload) string {
	clusterLabel := settings.ClusterLabel
	matcher := monitoringClusterMatcher(clusterLabel, prometheusClusterValue(settings, clusterID))
	selector := func(metric, additional string) string {
		return monitoringSelector(metric, matcher, "namespace="+strconv.Quote(workload.Metadata.Namespace)+","+additional)
	}
	identity := clusterLabel + ",namespace,pod,uid"
	owner := finOpsOwnerQuery(selector, workload, clusterLabel)
	ownedUsage := func(usage string) string {
		return "((" + usage + ") and on (" + identity + ") (" + owner + "))"
	}
	containerIdentity := identity + ",container"
	memory := finOpsContainerSample(selector, "container_memory_working_set_bytes", "")
	memory = "max by (" + containerIdentity + ") (" + memory + ")"
	tag := func(expression, signal string) string {
		return `label_replace(label_replace((` + expression + `), "workload_uid", ` + strconv.Quote(workload.Metadata.UID) + `, "namespace", ".+"), "` + finOpsSignalLabel + `", "` + signal + `", "namespace", ".+")`
	}
	signals := []string{tag(owner, "owner"), tag(ownedUsage(finOpsContainerCPUQuery(selector, containerIdentity)), "cpu"), tag(ownedUsage(memory), "memory")}
	if workload.Kind == "Deployment" {
		replicas := selector("kube_deployment_status_replicas", "deployment="+strconv.Quote(workload.Metadata.Name)+",uid="+strconv.Quote(workload.Metadata.UID))
		replicas = "max by (" + clusterLabel + ",namespace) (" + replicas + " and (time() - timestamp(" + replicas + ") < 300))"
		signals = append(signals, tag(replicas, "replicas"))
	}
	return strings.Join(signals, " or ")
}

func finOpsContainerCPUQuery(selector func(string, string) string, identity string) string {
	const metric = "container_cpu_usage_seconds_total"
	total := finOpsContainerSample(selector, metric, `,cpu=~"total|"`)
	cores := finOpsContainerSample(selector, metric, `,cpu!="total",cpu!=""`)
	// Duplicate scrapes share a CPU dimension. Use the aggregate when cAdvisor publishes one.
	return "max by (" + identity + ") (" + total + ") or on (" + identity + ") " +
		"sum by (" + identity + ") (max by (" + identity + ",cpu) (" + cores + "))"
}

func finOpsContainerSample(selector func(string, string) string, metric, cpuFilter string) string {
	sample := selector(metric, `pod!="",container!="",container!="POD",image!=""`+cpuFilter)
	usage := sample
	if cpuFilter != "" {
		usage = "(1000 * rate(" + sample + "[5m]))"
	}
	fresh := usage + " and (time() - timestamp(" + sample + ") < 300)"
	// cAdvisor may carry the Pod UID directly or in its UUID-shaped cgroup path.
	return `label_replace((` + fresh + `), "uid", "$1-$2-$3-$4-$5", "id", ".*[/_-]pod([0-9a-f]{8})[-_]([0-9a-f]{4})[-_]([0-9a-f]{4})[-_]([0-9a-f]{4})[-_]([0-9a-f]{12})([/.].*|$)")`
}

func finOpsOwnerQuery(selector func(string, string) string, workload finOpsWorkload, clusterLabel string) string {
	ownerMatcher := func(kind, name, uid string) string {
		return `owner_is_controller="true",owner_kind=` + strconv.Quote(kind) + "," + name + "," + uid
	}
	name := "owner_name=" + strconv.Quote(workload.Metadata.Name)
	uid := "owner_uid=" + strconv.Quote(workload.Metadata.UID)
	podMatcher := `pod!="",uid!="",`
	fresh := func(series string) string {
		return "((" + series + " == 1) and (time() - timestamp(" + series + ") < 300))"
	}
	owner := fresh(selector("kube_pod_owner", podMatcher+ownerMatcher(workload.Kind, name, uid)))
	if workload.Kind == "Deployment" {
		pod := fresh(selector("kube_pod_owner", podMatcher+ownerMatcher("ReplicaSet", `owner_name!=""`, `owner_uid!=""`)))
		replicaSet := fresh(selector("kube_replicaset_owner", `replicaset!="",uid!="",`+ownerMatcher(workload.Kind, name, uid)))
		owner = `label_replace(` + pod + `, "replicaset_uid", "$1", "owner_uid", "(.+)") and on (` + clusterLabel + `,namespace,owner_name,replicaset_uid) ` +
			`label_replace(label_replace(` + replicaSet + `, "replicaset_uid", "$1", "uid", "(.+)"), "owner_name", "$1", "replicaset", "(.+)")`
	}
	return "max by (" + clusterLabel + ",namespace,pod,uid) (" + owner + ")"
}
