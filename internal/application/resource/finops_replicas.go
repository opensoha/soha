package resource

import (
	"context"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	resourceruntime "github.com/opensoha/soha/contracts/resource/runtime"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"go.yaml.in/yaml/v3"
)

func (w *Workloads) populateFinOpsReplicas(ctx context.Context, principal domainidentity.Principal, clusterID string, workload finOpsWorkload, history finOpsHistory, view *sohaapi.KubernetesWorkloadFinOps) {
	trial := &view.Replicas
	if workload.Kind != "Deployment" {
		setFinOpsReplicaReason(trial, "replicas_not_supported")
		return
	}
	trial.Current = workload.Spec.Replicas
	if reason := finOpsDeploymentGuard(workload); reason != "" {
		setFinOpsReplicaReason(trial, reason)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if reason := w.finOpsHPAGuard(ctx, principal, clusterID, workload); reason != "" {
		setFinOpsReplicaReason(trial, reason)
		return
	}
	if reason := finOpsReplicaCapacity(history, view.Containers, workload, trial); reason != "" {
		setFinOpsReplicaReason(trial, reason)
		return
	}
	next := *trial.Current - 1
	minimum, reason := w.finOpsPDBMinimum(ctx, principal, clusterID, workload)
	trial.PdbMinimum = minimum
	if reason != "" {
		setFinOpsReplicaReason(trial, reason)
		return
	}
	if next < *minimum {
		setFinOpsReplicaReason(trial, "pdb_blocks_reduction")
		return
	}
	source, err := w.finOpsYAML.GetResourceYAML(graphResourceName(ctx, view.Name), principal, clusterID, view.Namespace, "Deployment", view.Name)
	current, identityErr := readFinOpsWorkload(source, "Deployment", view.Namespace, view.Name)
	if err != nil || identityErr != nil || current.Metadata.UID != workload.Metadata.UID ||
		current.Metadata.Generation != workload.Metadata.Generation || finOpsDeploymentGuard(current) != "" {
		setFinOpsReplicaReason(trial, "deployment_not_stable")
		return
	}
	trial.Suggested, trial.Confidence = &next, "low"
	setFinOpsReplicaReason(trial, "workload_traffic_slo_unverified")
}

func setFinOpsReplicaReason(trial *sohaapi.KubernetesFinOpsReplicaTrial, reason string) {
	trial.Reason = &reason
}

func finOpsDeploymentGuard(workload finOpsWorkload) string {
	if workload.Spec.Replicas == nil || *workload.Spec.Replicas < 0 {
		return "deployment_not_stable"
	}
	desired := *workload.Spec.Replicas
	if desired <= 2 {
		return "minimum_replicas"
	}
	status := workload.Status
	if workload.Spec.Paused || workload.Metadata.DeletionTimestamp != nil || workload.Metadata.Generation <= 0 ||
		status.ObservedGeneration != workload.Metadata.Generation || status.Replicas != desired ||
		status.UpdatedReplicas != desired || status.ReadyReplicas != desired || status.AvailableReplicas != desired {
		return "deployment_not_stable"
	}
	available, progressed := false, false
	for _, condition := range status.Conditions {
		switch condition.Type {
		case "Available":
			available = condition.Status == "True"
		case "Progressing":
			progressed = condition.Status == "True" && condition.Reason == "NewReplicaSetAvailable"
		case "ReplicaFailure":
			if condition.Status != "False" {
				return "deployment_not_stable"
			}
		}
	}
	if !available || !progressed {
		return "deployment_not_stable"
	}
	return ""
}

func (w *Workloads) finOpsHPAGuard(ctx context.Context, principal domainidentity.Principal, clusterID string, workload finOpsWorkload) string {
	items, err := w.ListHorizontalPodAutoscalers(topologySourcePolicyContext(ctx, workload.Metadata.Namespace, true), principal, clusterID, workload.Metadata.Namespace)
	if err != nil {
		return "hpa_unverified"
	}
	for _, item := range items {
		kind, name, found := strings.Cut(item.TargetRef, "/")
		if !found || kind == "" || name == "" || item.Namespace != workload.Metadata.Namespace {
			return "hpa_unverified"
		}
		if strings.EqualFold(kind, "Deployment") && name == workload.Metadata.Name {
			return "hpa_present"
		}
	}
	return ""
}

func finOpsReplicaCapacity(history finOpsHistory, containers []sohaapi.KubernetesFinOpsContainer, workload finOpsWorkload, trial *sohaapi.KubernetesFinOpsReplicaTrial) string {
	coverage := min(finOpsCoverage(history.replicas.cpu), finOpsCoverage(history.replicas.memory))
	trial.Coverage = &coverage
	if coverage < finOpsMinimumCoverage {
		return "insufficient_coverage"
	}
	cpu, memory := finOpsPercentile(history.replicas.cpu, 0.99), finOpsPercentile(history.replicas.memory, 0.99)
	trial.CPUP99Millicores, trial.MemoryP99Bytes = &cpu, &memory
	if len(containers) == 0 || len(workload.Spec.Template.Spec.InitContainers) > 0 {
		return "replica_request_unverified"
	}
	var perReplicaCPU, perReplicaMemory float64
	for _, container := range containers {
		if container.CPU.Request == nil || *container.CPU.Request <= 0 || container.Memory.Request == nil || *container.Memory.Request <= 0 {
			return "replica_request_unverified"
		}
		perReplicaCPU += *container.CPU.Request
		perReplicaMemory += *container.Memory.Request
	}
	trial.CPURequestMillicores, trial.MemoryRequestBytes = &perReplicaCPU, &perReplicaMemory
	next := float64(*trial.Current - 1)
	if cpu*finOpsHeadroom > next*perReplicaCPU || memory*finOpsHeadroom > next*perReplicaMemory {
		return "replica_capacity_insufficient"
	}
	return ""
}

type finOpsPDB struct {
	Kind     string `yaml:"kind"`
	Metadata struct {
		Name       string `yaml:"name"`
		Namespace  string `yaml:"namespace"`
		Generation int64  `yaml:"generation"`
	} `yaml:"metadata"`
	Spec struct {
		MinAvailable   string         `yaml:"minAvailable"`
		MaxUnavailable string         `yaml:"maxUnavailable"`
		Selector       map[string]any `yaml:"selector"`
	} `yaml:"spec"`
	Status struct {
		ObservedGeneration int64  `yaml:"observedGeneration"`
		CurrentHealthy     *int32 `yaml:"currentHealthy"`
		DesiredHealthy     *int32 `yaml:"desiredHealthy"`
		ExpectedPods       *int32 `yaml:"expectedPods"`
		DisruptionsAllowed *int32 `yaml:"disruptionsAllowed"`
	} `yaml:"status"`
}

func (w *Workloads) finOpsPDBMinimum(ctx context.Context, principal domainidentity.Principal, clusterID string, workload finOpsWorkload) (*int32, string) {
	namespace := workload.Metadata.Namespace
	items, err := w.ListPodDisruptionBudgets(topologySourcePolicyContext(ctx, namespace, true), principal, clusterID, namespace)
	if err != nil || len(items) > 20 {
		return nil, "pdb_unverified"
	}
	var minimum int32
	for _, item := range items {
		if item.Namespace != namespace || !finOpsNamePattern.MatchString(item.Name) {
			return nil, "pdb_unverified"
		}
		source, err := w.finOpsYAML.GetResourceYAML(graphResourceName(ctx, item.Name), principal, clusterID, namespace, "PodDisruptionBudget", item.Name)
		var pdb finOpsPDB
		if err != nil || source.Kind != "PodDisruptionBudget" || source.Namespace != namespace || source.Name != item.Name || len(source.Content) > 256<<10 ||
			yaml.Unmarshal([]byte(source.Content), &pdb) != nil || pdb.Kind != source.Kind || pdb.Metadata.Namespace != namespace || pdb.Metadata.Name != item.Name {
			return nil, "pdb_unverified"
		}
		applies, known := resourceruntime.PodDisruptionBudgetSelectorScope(pdb.Spec.Selector, workload.Spec.Template.Metadata.Labels, workload.Spec.Selector.MatchLabels)
		if !known {
			return nil, "pdb_unverified"
		}
		if !applies {
			continue
		}
		floor, reason := finOpsPDBFloor(pdb, *workload.Spec.Replicas)
		if reason != "" {
			return nil, reason
		}
		minimum = max(minimum, floor)
	}
	return &minimum, ""
}

func finOpsPDBFloor(pdb finOpsPDB, desired int32) (int32, string) {
	status := pdb.Status
	if pdb.Metadata.Generation <= 0 || status.ObservedGeneration != pdb.Metadata.Generation ||
		status.CurrentHealthy == nil || status.DesiredHealthy == nil || status.ExpectedPods == nil ||
		*status.CurrentHealthy < 0 || *status.DesiredHealthy < 0 || *status.ExpectedPods <= 0 || status.DisruptionsAllowed == nil {
		return 0, "pdb_unverified"
	}
	if *status.DisruptionsAllowed <= 0 || *status.CurrentHealthy < *status.DesiredHealthy {
		return 0, "pdb_blocks_reduction"
	}
	limit, minimum := pdb.Spec.MinAvailable, true
	if limit == "" {
		limit, minimum = pdb.Spec.MaxUnavailable, false
	} else if pdb.Spec.MaxUnavailable != "" {
		return 0, "pdb_unverified"
	}
	value, ok := finOpsBudgetValue(limit, desired)
	if !ok {
		return 0, "pdb_unverified"
	}
	if !minimum {
		value = max(0, desired-value)
	}
	return max(value, *status.DesiredHealthy), ""
}

func finOpsBudgetValue(value string, desired int32) (int32, bool) {
	raw, percent := strings.CutSuffix(value, "%")
	amount, err := strconv.ParseUint(raw, 10, 31)
	if err != nil || (percent && amount > 100) {
		return 0, false
	}
	if percent {
		return int32(math.Ceil(float64(desired) * float64(amount) / 100)), true
	}
	return int32(amount), true
}
