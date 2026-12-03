package runtime

import (
	"math"
	"net/http"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	kruntime "k8s.io/apimachinery/pkg/runtime"
)

// NonNegativeResourceQuantity parses a Kubernetes quantity in its base unit.
func NonNegativeResourceQuantity(value string) (float64, bool) {
	quantity, err := resource.ParseQuantity(value)
	if err != nil || quantity.Sign() < 0 {
		return 0, false
	}
	amount := quantity.AsApproximateFloat64()
	return amount, !math.IsInf(amount, 0) && !math.IsNaN(amount)
}

// PodDisruptionBudgetSelectorScope reports whether a PDB can select a workload's
// Pods. A mismatch is definitive only when a workload selector fixes that label.
func PodDisruptionBudgetSelectorScope(raw map[string]any, template, required map[string]string) (matches, known bool) {
	if raw == nil {
		return false, true
	}
	var selector metav1.LabelSelector
	if kruntime.DefaultUnstructuredConverter.FromUnstructured(raw, &selector) != nil {
		return false, false
	}
	matcher, err := metav1.LabelSelectorAsSelector(&selector)
	if err != nil {
		return false, false
	}
	requirements, selectable := matcher.Requirements()
	if !selectable {
		return false, true
	}
	for _, rule := range requirements {
		if _, fixed := required[rule.Key()]; fixed && !rule.Matches(labels.Set(required)) {
			return false, true
		}
	}
	if matcher.Matches(labels.Set(template)) {
		return true, true
	}
	return false, false
}

// KubernetesReadStatus identifies API failures that should retain their scope semantics.
func KubernetesReadStatus(err error) int {
	switch {
	case apierrors.IsUnauthorized(err), apierrors.IsForbidden(err):
		return http.StatusForbidden
	case apierrors.IsNotFound(err):
		return http.StatusNotFound
	default:
		return 0
	}
}
