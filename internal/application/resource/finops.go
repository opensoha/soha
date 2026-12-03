package resource

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	contractresource "github.com/opensoha/soha/contracts/resource"
	resourceruntime "github.com/opensoha/soha/contracts/resource/runtime"
	domaincluster "github.com/opensoha/soha/internal/domain/cluster"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"go.yaml.in/yaml/v3"
)

const (
	finOpsDays            = 14
	finOpsStep            = 5 * time.Minute
	finOpsStepsPerDay     = 24 * time.Hour / finOpsStep
	finOpsSampleCount     = int(finOpsDays * finOpsStepsPerDay)
	finOpsMinimumCoverage = 0.90
	finOpsHeadroom        = 1.30
	finOpsReductionFloor  = 0.20
)

var finOpsNamePattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`)

type finOpsResourceYAMLReader interface {
	GetResourceYAML(context.Context, domainidentity.Principal, string, string, string, string) (domainresource.ResourceYAMLView, error)
}

type finOpsWorkload struct {
	Kind     string `yaml:"kind"`
	Metadata struct {
		Name              string     `yaml:"name"`
		Namespace         string     `yaml:"namespace"`
		UID               string     `yaml:"uid"`
		Generation        int64      `yaml:"generation"`
		CreationTimestamp time.Time  `yaml:"creationTimestamp"`
		DeletionTimestamp *time.Time `yaml:"deletionTimestamp"`
	} `yaml:"metadata"`
	Spec struct {
		Replicas *int32 `yaml:"replicas"`
		Paused   bool   `yaml:"paused"`
		Selector struct {
			MatchLabels map[string]string `yaml:"matchLabels"`
		} `yaml:"selector"`
		Template struct {
			Metadata struct {
				Labels map[string]string `yaml:"labels"`
			} `yaml:"metadata"`
			Spec struct {
				Containers     []finOpsWorkloadContainer `yaml:"containers"`
				InitContainers []finOpsWorkloadContainer `yaml:"initContainers"`
			} `yaml:"spec"`
		} `yaml:"template"`
	} `yaml:"spec"`
	Status struct {
		ObservedGeneration int64 `yaml:"observedGeneration"`
		Replicas           int32 `yaml:"replicas"`
		UpdatedReplicas    int32 `yaml:"updatedReplicas"`
		ReadyReplicas      int32 `yaml:"readyReplicas"`
		AvailableReplicas  int32 `yaml:"availableReplicas"`
		Conditions         []struct {
			Type   string `yaml:"type"`
			Status string `yaml:"status"`
			Reason string `yaml:"reason"`
		} `yaml:"conditions"`
	} `yaml:"status"`
}

type finOpsWorkloadContainer struct {
	Name      string `yaml:"name"`
	Resources struct {
		Requests map[string]string `yaml:"requests"`
		Limits   map[string]string `yaml:"limits"`
	} `yaml:"resources"`
}

func finOpsKubernetesKind(kind string) string {
	switch kind {
	case "deployments":
		return "Deployment"
	case "statefulsets":
		return "StatefulSet"
	case "daemonsets":
		return "DaemonSet"
	default:
		return ""
	}
}

func (w *Workloads) GetWorkloadFinOps(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, kind, name string) (sohaapi.KubernetesWorkloadFinOps, error) {
	resourceKind := finOpsKubernetesKind(kind)
	if resourceKind == "" || clusterID == "" || strings.TrimSpace(clusterID) != clusterID ||
		len(namespace) > 63 || strings.Contains(namespace, ".") || !finOpsNamePattern.MatchString(namespace) ||
		len(name) > 253 || !finOpsNamePattern.MatchString(name) {
		return sohaapi.KubernetesWorkloadFinOps{}, fmt.Errorf("%w: cluster, namespace and a supported workload are required", apperrors.ErrInvalidArgument)
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	connection, err := w.loadConnection(ctx, clusterID)
	if err != nil {
		return sohaapi.KubernetesWorkloadFinOps{}, err
	}
	fingerprint, err := domaincluster.RuntimeConnectionFingerprint(connection)
	if err != nil || connection.Summary.ID != clusterID {
		return sohaapi.KubernetesWorkloadFinOps{}, apperrors.ErrClusterUnready
	}
	ctx = domaincluster.WithExpectedExecutionConnection(ctx, clusterID, fingerprint)
	ctx = context.WithValue(ctx, graphNamespacePolicyKey{}, true)
	source, err := w.finOpsYAML.GetResourceYAML(namedResourceReadContext(ctx, name), principal, clusterID, namespace, resourceKind, name)
	if err != nil {
		return sohaapi.KubernetesWorkloadFinOps{}, finOpsWorkloadReadError(err)
	}
	workload, err := readFinOpsWorkload(source, resourceKind, namespace, name)
	if err != nil {
		return sohaapi.KubernetesWorkloadFinOps{}, err
	}
	view := buildFinOpsView(time.Now(), kind, namespace, name, workload)
	w.populateFinOps(ctx, principal, clusterID, workload, &view)
	if w.audit != nil {
		_ = w.recordAudit(ctx, principal, clusterID, namespace, resourceKind, name, "view", "success",
			fmt.Sprintf("viewed 14-day FinOps recommendations for %d containers; replica trial %s", len(view.Containers), view.Replicas.Confidence))
	}
	return view, nil
}

func finOpsWorkloadReadError(err error) error {
	switch resourceruntime.KubernetesReadStatus(err) {
	case http.StatusForbidden:
		return apperrors.ErrAccessDenied
	case http.StatusNotFound:
		return apperrors.ErrNotFound
	default:
		return err
	}
}

func readFinOpsWorkload(source domainresource.ResourceYAMLView, kind, namespace, name string) (finOpsWorkload, error) {
	var item finOpsWorkload
	if source.Kind != kind || source.Namespace != namespace || source.Name != name || len(source.Content) > 2<<20 ||
		yaml.Unmarshal([]byte(source.Content), &item) != nil || item.Kind != kind || item.Metadata.Namespace != namespace || item.Metadata.Name != name {
		return finOpsWorkload{}, fmt.Errorf("%w: current workload identity could not be confirmed", apperrors.ErrClusterUnready)
	}
	return item, nil
}

func buildFinOpsView(now time.Time, kind, namespace, name string, workload finOpsWorkload) sohaapi.KubernetesWorkloadFinOps {
	end := now.UTC().Truncate(finOpsStep)
	view := sohaapi.KubernetesWorkloadFinOps{
		Kind: sohaapi.KubernetesWorkloadFinOpsKind(kind), Name: name, Namespace: namespace,
		WindowStart: end.Add(-finOpsDays * 24 * time.Hour), WindowEnd: end,
		StepSeconds: int(finOpsStep / time.Second), MinimumCoverage: finOpsMinimumCoverage,
		Containers: make([]sohaapi.KubernetesFinOpsContainer, 0, len(workload.Spec.Template.Spec.Containers)), Reasons: []string{},
		Replicas: sohaapi.KubernetesFinOpsReplicaTrial{Confidence: "none"},
	}
	if workload.Kind == "Deployment" && workload.Spec.Replicas != nil && *workload.Spec.Replicas >= 0 {
		view.Replicas.Current = workload.Spec.Replicas
	}
	for _, c := range workload.Spec.Template.Spec.Containers {
		view.Containers = append(view.Containers, sohaapi.KubernetesFinOpsContainer{
			Name: c.Name,
			CPU: sohaapi.KubernetesFinOpsResourceSignal{
				Request: finOpsQuantity(c.Resources.Requests["cpu"], 1000), Limit: finOpsQuantity(c.Resources.Limits["cpu"], 1000),
			},
			Memory: sohaapi.KubernetesFinOpsResourceSignal{
				Request: finOpsQuantity(c.Resources.Requests["memory"], 1), Limit: finOpsQuantity(c.Resources.Limits["memory"], 1),
			},
		})
	}
	return view
}

func finOpsQuantity(value string, factor float64) *float64 {
	amount, ok := resourceruntime.NonNegativeResourceQuantity(value)
	if !ok {
		return nil
	}
	result := amount * factor
	if math.IsInf(result, 0) {
		return nil
	}
	return &result
}

func (w *Workloads) populateFinOps(ctx context.Context, principal domainidentity.Principal, clusterID string, workload finOpsWorkload, view *sohaapi.KubernetesWorkloadFinOps) {
	if !contractresource.ValidWorkloadUID(workload.Metadata.UID) || workload.Metadata.CreationTimestamp.IsZero() {
		finOpsUnavailable(view, "historical_ownership_unverified")
		return
	}
	oldestPoint := view.WindowStart.Add(finOpsStep)
	if workload.Metadata.CreationTimestamp.After(oldestPoint) {
		view.Reasons = append(view.Reasons, "window_too_short")
	}
	settings := w.resolveClusterPrometheusSettings(ctx, clusterID)
	if !settings.Enabled {
		finOpsUnavailable(view, "prometheus_unconfigured")
		return
	}
	if !finOpsClusterLabelUsable(settings.ClusterLabel) {
		finOpsUnavailable(view, "cluster_metric_identity_unverified")
		return
	}
	history, reason := w.queryFinOpsHistory(ctx, settings, clusterID, workload, oldestPoint)
	if reason != "" {
		finOpsUnavailable(view, reason)
		return
	}
	populateFinOpsSignals(view, history)
	w.populateFinOpsReplicas(ctx, principal, clusterID, workload, history, view)
}

func finOpsUnavailable(view *sohaapi.KubernetesWorkloadFinOps, reason string) {
	view.Reasons = append(view.Reasons, reason)
	for index := range view.Containers {
		view.Containers[index].CPU.Reason = &reason
		view.Containers[index].Memory.Reason = &reason
	}
	replicaReason := reason
	if view.Kind != "deployments" {
		replicaReason = "replicas_not_supported"
	}
	view.Replicas.Reason = &replicaReason
}
