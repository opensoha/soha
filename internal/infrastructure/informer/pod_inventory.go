package informer

import (
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
)

type ResourceTotals struct {
	CPUMilli, MemoryBytes, EphemeralBytes, Pods int64
}

type NodePodInventory struct {
	PodCount         int
	Requests, Limits ResourceTotals
}

func (node *NodePodInventory) AddPod(phase corev1.PodPhase, requests, limits ResourceTotals) {
	node.PodCount++
	if phase != corev1.PodSucceeded && phase != corev1.PodFailed {
		node.Requests.Add(requests)
		node.Limits.Add(limits)
	}
}

func (s *Service) NodePodInventory(clusterID string) (map[string]NodePodInventory, error) {
	objects, err := s.cachedPods(clusterID, "", nil)
	if err != nil {
		return nil, err
	}
	inventory := make(map[string]NodePodInventory)
	for _, obj := range objects {
		pod, ok := obj.(*cachedPod)
		if !ok {
			return nil, fmt.Errorf("cached Pod has unexpected type %T", obj)
		}
		name := pod.Spec.NodeName
		if strings.TrimSpace(name) == "" {
			continue
		}
		node := inventory[name]
		node.AddPod(pod.Status.Phase, pod.requests, pod.limits)
		inventory[name] = node
	}
	return inventory, nil
}

func PodResourceTotals(pod *corev1.Pod) (ResourceTotals, ResourceTotals) {
	var requests, limits ResourceTotals
	for _, container := range pod.Spec.Containers {
		requests.Add(ResourceTotalsFromList(container.Resources.Requests))
		limits.Add(ResourceTotalsFromList(container.Resources.Limits))
	}
	var initRequests, initLimits ResourceTotals
	for _, container := range pod.Spec.InitContainers {
		initRequests.max(ResourceTotalsFromList(container.Resources.Requests))
		initLimits.max(ResourceTotalsFromList(container.Resources.Limits))
	}
	requests.max(initRequests)
	limits.max(initLimits)
	requests.Add(ResourceTotalsFromList(pod.Spec.Overhead))
	limits.Add(ResourceTotalsFromList(pod.Spec.Overhead))
	return requests, limits
}

func ResourceTotalsFromList(items corev1.ResourceList) ResourceTotals {
	var totals ResourceTotals
	if q, ok := items[corev1.ResourceCPU]; ok {
		totals.CPUMilli = q.MilliValue()
	}
	if q, ok := items[corev1.ResourceMemory]; ok {
		totals.MemoryBytes = q.Value()
	}
	if q, ok := items[corev1.ResourceEphemeralStorage]; ok {
		totals.EphemeralBytes = q.Value()
	}
	if q, ok := items[corev1.ResourcePods]; ok {
		totals.Pods = q.Value()
	}
	return totals
}
func (t *ResourceTotals) Add(o ResourceTotals) {
	t.CPUMilli += o.CPUMilli
	t.MemoryBytes += o.MemoryBytes
	t.EphemeralBytes += o.EphemeralBytes
	t.Pods += o.Pods
}
func (t *ResourceTotals) max(o ResourceTotals) {
	if o.CPUMilli > t.CPUMilli {
		t.CPUMilli = o.CPUMilli
	}
	if o.MemoryBytes > t.MemoryBytes {
		t.MemoryBytes = o.MemoryBytes
	}
	if o.EphemeralBytes > t.EphemeralBytes {
		t.EphemeralBytes = o.EphemeralBytes
	}
	if o.Pods > t.Pods {
		t.Pods = o.Pods
	}
}
