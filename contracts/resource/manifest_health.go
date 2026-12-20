package resource

import (
	"encoding/json"
	"strings"
)

// ManifestHealth gives Direct and Agent execution the same conservative health
// interpretation. Successful persistence alone is health evidence only for
// built-in configuration objects, never for an unknown custom resource.
func ManifestHealth(object map[string]any) string {
	if object == nil {
		return "unknown"
	}
	encoded, err := json.Marshal(object)
	if err != nil {
		return "unknown"
	}
	var item manifestHealthObject
	if err := json.Unmarshal(encoded, &item); err != nil {
		return "unknown"
	}
	if item.Metadata.DeletionTimestamp != "" {
		return "degraded"
	}
	kind := item.APIVersion + "/" + item.Kind
	switch kind {
	case "workloads.soha.io/v1alpha1/WorkloadCronJob":
		// Ready describes configuration synchronization. Its source and owned
		// CronJob must also be observed by the runtime before declaring health.
		if item.conditionHealth(true) == "degraded" {
			return "degraded"
		}
		return "unknown"
	case "v1/ConfigMap", "v1/Secret", "v1/ServiceAccount", "rbac.authorization.k8s.io/v1/Role", "rbac.authorization.k8s.io/v1/RoleBinding", "networking.k8s.io/v1/NetworkPolicy":
		return "healthy"
	case "apps/v1/Deployment", "apps/v1/StatefulSet", "apps/v1/DaemonSet":
		return item.workloadHealth()
	case "v1/PersistentVolumeClaim":
		if item.Status.Phase == "Bound" {
			return "healthy"
		}
		if item.Status.Phase == "Lost" {
			return "degraded"
		}
		return "progressing"
	case "v1/Service":
		if item.Spec.Type != "LoadBalancer" || len(item.Status.LoadBalancer.Ingress) > 0 {
			return "healthy"
		}
		return "progressing"
	case "v1/Pod":
		if item.Status.Phase == "Succeeded" {
			return "healthy"
		}
		if item.Status.Phase == "Failed" {
			return "degraded"
		}
		return item.conditionHealth(false)
	case "batch/v1/Job":
		return item.jobHealth()
	default:
		health := item.conditionHealth(true)
		if health != "unknown" {
			return health
		}
		return item.phaseHealth()
	}
}

type manifestHealthObject struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	Metadata   struct {
		Generation        int64  `json:"generation"`
		DeletionTimestamp string `json:"deletionTimestamp"`
	} `json:"metadata"`
	Spec struct {
		Replicas       *int64 `json:"replicas"`
		Type           string `json:"type"`
		UpdateStrategy struct {
			Type          string `json:"type"`
			RollingUpdate struct {
				Partition int64 `json:"partition"`
			} `json:"rollingUpdate"`
		} `json:"updateStrategy"`
	} `json:"spec"`
	Status struct {
		ObservedGeneration     int64  `json:"observedGeneration"`
		Replicas               int64  `json:"replicas"`
		ReadyReplicas          int64  `json:"readyReplicas"`
		UpdatedReplicas        int64  `json:"updatedReplicas"`
		AvailableReplicas      int64  `json:"availableReplicas"`
		DesiredNumberScheduled int64  `json:"desiredNumberScheduled"`
		UpdatedNumberScheduled int64  `json:"updatedNumberScheduled"`
		NumberAvailable        int64  `json:"numberAvailable"`
		CurrentRevision        string `json:"currentRevision"`
		UpdateRevision         string `json:"updateRevision"`
		Phase                  string `json:"phase"`
		State                  string `json:"state"`
		LoadBalancer           struct {
			Ingress []json.RawMessage `json:"ingress"`
		} `json:"loadBalancer"`
		Conditions []struct {
			Type               string `json:"type"`
			Status             string `json:"status"`
			Reason             string `json:"reason"`
			ObservedGeneration int64  `json:"observedGeneration"`
		} `json:"conditions"`
	} `json:"status"`
}

func (item manifestHealthObject) workloadHealth() string {
	if item.Metadata.Generation < 1 || item.Status.ObservedGeneration < item.Metadata.Generation {
		return "progressing"
	}
	if item.conditionHealth(false) == "degraded" {
		return "degraded"
	}
	desired := int64(1)
	if item.Spec.Replicas != nil {
		desired = *item.Spec.Replicas
	}
	healthy := false
	switch item.Kind {
	case "Deployment":
		healthy = item.Status.UpdatedReplicas == desired && item.Status.Replicas == desired && item.Status.AvailableReplicas >= desired
	case "StatefulSet":
		// The controller indexes the ordered replica slice from zero even
		// when the workload's first Pod has a nonzero start ordinal.
		partition := max(int64(0), item.Spec.UpdateStrategy.RollingUpdate.Partition)
		onDelete := item.Spec.UpdateStrategy.Type == "OnDelete"
		if onDelete {
			partition = 0
		}
		updated := max(int64(0), max(desired, int64(0))-partition)
		healthy = item.Status.Replicas == desired && item.Status.ReadyReplicas == desired &&
			item.Status.UpdatedReplicas >= updated && item.Status.UpdatedReplicas <= desired
		if healthy && desired > 0 && !onDelete && partition == 0 {
			healthy = item.Status.CurrentRevision != "" && item.Status.UpdateRevision != "" && item.Status.CurrentRevision == item.Status.UpdateRevision
		}
	case "DaemonSet":
		healthy = item.Status.UpdatedNumberScheduled == item.Status.DesiredNumberScheduled && item.Status.NumberAvailable == item.Status.DesiredNumberScheduled
	}
	if healthy {
		return "healthy"
	}
	return "progressing"
}

func (item manifestHealthObject) jobHealth() string {
	complete, failed := false, false
	for _, condition := range item.Status.Conditions {
		if condition.Status != "True" {
			continue
		}
		switch condition.Type {
		case "Failed":
			failed = true
		case "Complete":
			complete = true
		}
	}
	if failed {
		return "degraded"
	}
	if complete {
		return "healthy"
	}
	return "progressing"
}

func (item manifestHealthObject) conditionHealth(requireCurrentGeneration bool) string {
	result := "progressing"
	notReady := false
	if requireCurrentGeneration {
		result = "unknown"
	}
	for _, condition := range item.Status.Conditions {
		if requireCurrentGeneration && (item.Metadata.Generation < 1 || max(condition.ObservedGeneration, item.Status.ObservedGeneration) < item.Metadata.Generation) {
			continue
		}
		if condition.Status == "True" && (condition.Type == "Failed" || condition.Type == "Degraded" || condition.Type == "ReplicaFailure" || condition.Type == "Error") {
			return "degraded"
		}
		if condition.Type == "Progressing" && condition.Status == "False" && condition.Reason == "ProgressDeadlineExceeded" {
			return "degraded"
		}
		if condition.Type == "Ready" || condition.Type == "Available" || condition.Type == "Complete" || condition.Type == "Established" || condition.Type == "Synced" {
			if condition.Status == "True" {
				result = "healthy"
			} else {
				notReady = true
			}
		}
	}
	if notReady {
		return "progressing"
	}
	return result
}

func (item manifestHealthObject) phaseHealth() string {
	if item.Metadata.Generation >= 1 && item.Status.ObservedGeneration > 0 && item.Status.ObservedGeneration < item.Metadata.Generation {
		return "progressing"
	}
	candidate := strings.ToLower(strings.TrimSpace(item.Status.Phase))
	if candidate == "" {
		candidate = strings.ToLower(strings.TrimSpace(item.Status.State))
	}
	switch candidate {
	case "ready", "running", "active", "bound", "available", "healthy", "succeeded", "completed", "synced":
		return "healthy"
	case "failed", "error", "degraded", "unhealthy":
		return "degraded"
	case "pending", "creating", "initializing", "updating", "reconciling", "provisioning", "upgrading":
		return "progressing"
	default:
		return "unknown"
	}
}
