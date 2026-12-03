package informer

import (
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/tools/cache"

	domainresource "github.com/opensoha/soha/internal/domain/resource"
)

type cachedPod struct {
	*corev1.Pod
	once             sync.Once
	view             domainresource.PodView
	requests, limits ResourceTotals
}

func projectCachedPod(obj any) (any, error) {
	pod, ok := obj.(*corev1.Pod)
	if !ok {
		// client-go can pass an already transformed object during replacement.
		return obj, nil
	}
	compact := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: pod.Name, Namespace: pod.Namespace, UID: pod.UID, ResourceVersion: pod.ResourceVersion,
			CreationTimestamp: pod.CreationTimestamp, Labels: pod.Labels,
		},
		Spec: corev1.PodSpec{
			NodeName: pod.Spec.NodeName, Overhead: pod.Spec.Overhead, ImagePullSecrets: pod.Spec.ImagePullSecrets,
			Containers: projectCachedContainers(pod.Spec.Containers), InitContainers: projectCachedContainers(pod.Spec.InitContainers),
			Volumes: projectCachedVolumes(pod.Spec.Volumes),
		},
		Status: corev1.PodStatus{
			Phase: pod.Status.Phase, PodIP: pod.Status.PodIP, QOSClass: pod.Status.QOSClass,
			ContainerStatuses:     projectCachedContainerStatuses(pod.Status.ContainerStatuses),
			InitContainerStatuses: projectCachedContainerStatuses(pod.Status.InitContainerStatuses),
		},
	}
	requests, limits := PodResourceTotals(pod)
	return &cachedPod{Pod: compact, requests: requests, limits: limits}, nil
}

func projectCachedContainers(items []corev1.Container) []corev1.Container {
	if len(items) == 0 {
		return nil
	}
	compact := make([]corev1.Container, len(items))
	for i := range items {
		item := &items[i]
		compact[i] = corev1.Container{
			Name: item.Name, Resources: item.Resources, RestartPolicy: item.RestartPolicy, EnvFrom: item.EnvFrom,
		}
		for _, env := range item.Env {
			if env.ValueFrom == nil || (env.ValueFrom.ConfigMapKeyRef == nil && env.ValueFrom.SecretKeyRef == nil) {
				continue
			}
			compact[i].Env = append(compact[i].Env, corev1.EnvVar{
				Name:      env.Name,
				ValueFrom: &corev1.EnvVarSource{ConfigMapKeyRef: env.ValueFrom.ConfigMapKeyRef, SecretKeyRef: env.ValueFrom.SecretKeyRef},
			})
		}
	}
	return compact
}

func projectCachedVolumes(items []corev1.Volume) []corev1.Volume {
	var compact []corev1.Volume
	for i := range items {
		item := &items[i]
		if item.PersistentVolumeClaim != nil || item.ConfigMap != nil || item.Secret != nil || item.Projected != nil {
			compact = append(compact, corev1.Volume{Name: item.Name, VolumeSource: corev1.VolumeSource{
				PersistentVolumeClaim: item.PersistentVolumeClaim, ConfigMap: item.ConfigMap,
				Secret: item.Secret, Projected: item.Projected,
			}})
		}
	}
	return compact
}

func projectCachedContainerStatuses(items []corev1.ContainerStatus) []corev1.ContainerStatus {
	if len(items) == 0 {
		return nil
	}
	compact := make([]corev1.ContainerStatus, len(items))
	for i := range items {
		item := &items[i]
		compact[i] = corev1.ContainerStatus{
			Name: item.Name, Ready: item.Ready, RestartCount: item.RestartCount,
			State:                projectCachedContainerState(item.State),
			LastTerminationState: corev1.ContainerState{Terminated: projectCachedTermination(item.LastTerminationState.Terminated)},
		}
	}
	return compact
}

func projectCachedContainerState(state corev1.ContainerState) corev1.ContainerState {
	var compact corev1.ContainerState
	if state.Running != nil {
		compact.Running = &corev1.ContainerStateRunning{}
	}
	if state.Waiting != nil {
		compact.Waiting = &corev1.ContainerStateWaiting{Reason: state.Waiting.Reason}
	}
	compact.Terminated = projectCachedTermination(state.Terminated)
	return compact
}

func projectCachedTermination(state *corev1.ContainerStateTerminated) *corev1.ContainerStateTerminated {
	if state == nil {
		return nil
	}
	return &corev1.ContainerStateTerminated{Reason: state.Reason, ExitCode: state.ExitCode}
}

// ListPods returns owned snapshots for configuration reference discovery.
// The cached Pod spec contains list fields and configuration references.
func (s *Service) ListPods(clusterID, namespace string) ([]corev1.Pod, error) {
	objects, err := s.cachedPods(clusterID, namespace, nil)
	if err != nil {
		return nil, err
	}
	items := make([]corev1.Pod, 0, len(objects))
	for _, obj := range objects {
		pod, ok := obj.(*cachedPod)
		if !ok {
			return nil, fmt.Errorf("cached Pod has unexpected type %T", obj)
		}
		items = append(items, *pod.DeepCopy())
	}
	return items, nil
}

// MapPods runs the Pod list projector once per cached object. Callers own
// the returned collection and its mutable fields.
func (s *Service) MapPods(clusterID, namespace string, selector map[string]string, project func(*corev1.Pod) domainresource.PodView) ([]domainresource.PodView, error) {
	objects, err := s.cachedPods(clusterID, namespace, selector)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	filter := labels.SelectorFromSet(selector)
	views := make([]domainresource.PodView, 0, len(objects))
	for _, obj := range objects {
		pod, ok := obj.(*cachedPod)
		if !ok {
			return nil, fmt.Errorf("cached Pod has unexpected type %T", obj)
		}
		if !filter.Matches(labels.Set(pod.Labels)) {
			continue
		}
		pod.once.Do(func() { pod.view = project(pod.DeepCopy()) })
		view := copyPodView(pod.view)
		view.AgeSeconds = int64(now.Sub(pod.CreationTimestamp.Time).Seconds())
		views = append(views, view)
	}
	return views, nil
}

func copyPodView(view domainresource.PodView) domainresource.PodView {
	view.Labels = maps.Clone(view.Labels)
	view.AllowedActions = slices.Clone(view.AllowedActions)
	view.PersistentVolumeClaims = slices.Clone(view.PersistentVolumeClaims)
	view.ContainerStatuses = slices.Clone(view.ContainerStatuses)
	for i := range view.ContainerStatuses {
		item := &view.ContainerStatuses[i]
		if item.ExitCode != nil {
			code := *item.ExitCode
			item.ExitCode = &code
		}
		if item.LastTerminationExitCode != nil {
			code := *item.LastTerminationExitCode
			item.LastTerminationExitCode = &code
		}
	}
	return view
}

func (s *Service) cachedPods(clusterID, namespace string, selector map[string]string) ([]any, error) {
	entry, ok := s.entry(clusterID)
	if !ok {
		return nil, ErrCacheNotReady
	}
	indexer, ready := kindLister(entry, resourcePods, func() cache.Indexer { return entry.podIndexer })
	if !ready {
		return nil, ErrCacheNotReady
	}
	if namespace == "" {
		return indexer.List(), nil
	}
	index, key := cache.NamespaceIndex, namespace
	for label, value := range selector {
		index, key = podLabelIndex, podLabelKey(namespace, label, value)
		break
	}
	items, err := indexer.ByIndex(index, key)
	if err != nil {
		return nil, fmt.Errorf("list pods from cache: %w", err)
	}
	return items, nil
}
