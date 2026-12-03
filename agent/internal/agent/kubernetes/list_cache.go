package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	cfgpkg "github.com/opensoha/soha/agent/internal/agent/config"
	domainresource "github.com/opensoha/soha/agent/internal/domain/resource"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/tools/cache"
)

const cacheEntryCountAnnotation = "cache.soha.internal/data-entries"

var errAgentCacheUnavailable = errors.New("agent informer cache unavailable")

// cacheObjects snapshots store entries. Callers must treat the objects as
// immutable and validate the generation before returning a mapped result.
func (c *Client) cacheObjects(ctx context.Context, kind, namespace string) ([]any, *agentEventInformer, *agentInformerGeneration, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, nil, err
	}
	if c.cfg.ReadCacheMode == cfgpkg.KubernetesReadCacheLive || c.resourceEvents == nil {
		return nil, nil, nil, errAgentCacheUnavailable
	}
	spec := c.resourceEvents.informers[kind]
	if spec == nil {
		return nil, nil, nil, errAgentCacheUnavailable
	}
	generation := spec.readyGeneration()
	if generation == nil {
		return nil, nil, nil, errAgentCacheUnavailable
	}
	indexer := generation.informer.GetIndexer()
	if namespace == metav1.NamespaceAll {
		return indexer.List(), spec, generation, nil
	}
	objects, err := indexer.ByIndex(cache.NamespaceIndex, namespace)
	return objects, spec, generation, err
}

func validateAgentListSnapshot(ctx context.Context, spec *agentEventInformer, generation *agentInformerGeneration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if spec.readyGeneration() != generation {
		return errAgentCacheUnavailable
	}
	return nil
}

// Details and mutations read live objects. An unavailable informer must never
// be mistaken for a complete empty list.
func cachedResourceItems[T any](ctx context.Context, c *Client, kind, namespace string) ([]T, error) {
	objects, spec, generation, err := c.cacheObjects(ctx, kind, namespace)
	if err != nil {
		return nil, err
	}
	items := make([]T, 0, len(objects))
	for _, obj := range objects {
		object, ok := obj.(runtime.Object)
		if !ok {
			return nil, fmt.Errorf("unexpected %s informer object type %T", kind, obj)
		}
		copied, ok := any(object.DeepCopyObject()).(*T)
		if !ok {
			return nil, fmt.Errorf("unexpected %s informer object type %T", kind, obj)
		}
		items = append(items, *copied)
	}
	sort.Slice(items, func(i, j int) bool {
		l, _ := meta.Accessor(&items[i])
		r, _ := meta.Accessor(&items[j])
		return compareResourceNames(l.GetNamespace(), l.GetName(), r.GetNamespace(), r.GetName()) < 0
	})
	if err := validateAgentListSnapshot(ctx, spec, generation); err != nil {
		return nil, err
	}
	return items, nil
}

func compareResourceNames(leftNamespace, leftName, rightNamespace, rightName string) int {
	if leftNamespace == rightNamespace {
		return strings.Compare(leftName, rightName)
	}
	return strings.Compare(leftNamespace+"/"+leftName, rightNamespace+"/"+rightName)
}

// Pod list projection is computed on writes. The Node list needs the same
// Pod resource totals, so retain their numeric values for aggregation.
type agentPodProjection struct {
	metav1.ObjectMeta
	view     domainresource.PodView
	requests nodeResourceTotals
	limits   nodeResourceTotals
}

func projectAgentPod(pod *corev1.Pod) *agentPodProjection {
	requests, limits := podResourceTotals(*pod)
	view := mapPodWithResources(*pod, requests, limits)
	view.Labels = maps.Clone(view.Labels)
	return &agentPodProjection{
		ObjectMeta: summaryCacheMetadata(pod),
		view:       view, requests: requests, limits: limits,
	}
}

func (c *Client) cachedPodViews(ctx context.Context, namespace string) ([]domainresource.PodView, error) {
	objects, spec, generation, err := c.cacheObjects(ctx, "Pod", namespace)
	if err != nil {
		return nil, err
	}
	items, err := agentPodProjections(objects)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(items, func(left, right *agentPodProjection) int {
		return compareResourceNames(left.Namespace, left.Name, right.Namespace, right.Name)
	})
	views := make([]domainresource.PodView, len(items))
	now := time.Now()
	for i, item := range items {
		view := item.view
		view.AgeSeconds = int64(now.Sub(item.CreationTimestamp.Time).Seconds())
		view.Labels = maps.Clone(view.Labels)
		view.AllowedActions = slices.Clone(view.AllowedActions)
		view.PersistentVolumeClaims = slices.Clone(view.PersistentVolumeClaims)
		view.ContainerStatuses = slices.Clone(view.ContainerStatuses)
		for j := range view.ContainerStatuses {
			status := &view.ContainerStatuses[j]
			if status.ExitCode != nil {
				exitCode := *status.ExitCode
				status.ExitCode = &exitCode
			}
			if status.LastTerminationExitCode != nil {
				exitCode := *status.LastTerminationExitCode
				status.LastTerminationExitCode = &exitCode
			}
		}
		views[i] = view
	}
	if err := validateAgentListSnapshot(ctx, spec, generation); err != nil {
		return nil, err
	}
	return views, nil
}

func (c *Client) cachedPodNodeAggregates(ctx context.Context) (map[string]nodeAggregate, error) {
	objects, spec, generation, err := c.cacheObjects(ctx, "Pod", metav1.NamespaceAll)
	if err != nil {
		return nil, err
	}
	items, err := agentPodProjections(objects)
	if err != nil {
		return nil, err
	}
	out := make(map[string]nodeAggregate)
	for _, item := range items {
		nodeName := strings.TrimSpace(item.view.NodeName)
		if nodeName == "" {
			continue
		}
		aggregate := out[nodeName]
		aggregate.podCount++
		if item.view.Phase != string(corev1.PodSucceeded) && item.view.Phase != string(corev1.PodFailed) {
			aggregate.requests.add(item.requests)
			aggregate.limits.add(item.limits)
		}
		out[nodeName] = aggregate
	}
	if err := validateAgentListSnapshot(ctx, spec, generation); err != nil {
		return nil, err
	}
	return out, nil
}

func agentPodProjections(objects []any) ([]*agentPodProjection, error) {
	items := make([]*agentPodProjection, 0, len(objects))
	for _, obj := range objects {
		item, ok := obj.(*agentPodProjection)
		if !ok {
			return nil, fmt.Errorf("unexpected Pod informer object type %T", obj)
		}
		items = append(items, item)
	}
	return items, nil
}

func configurationCacheKind(kind string) bool { return kind == "ConfigMap" || kind == "Secret" }

func summaryCacheMetadata(item metav1.Object) metav1.ObjectMeta {
	return metav1.ObjectMeta{
		Name: item.GetName(), Namespace: item.GetNamespace(), UID: item.GetUID(),
		ResourceVersion: item.GetResourceVersion(), CreationTimestamp: item.GetCreationTimestamp(),
	}
}

func agentInformerProjection(obj any) (any, error) {
	switch item := obj.(type) {
	case *corev1.Pod:
		return projectAgentPod(item), nil
	case *corev1.ConfigMap:
		metadata := summaryCacheMetadata(item)
		metadata.Annotations = map[string]string{cacheEntryCountAnnotation: strconv.Itoa(len(item.Data) + len(item.BinaryData))}
		return &corev1.ConfigMap{ObjectMeta: metadata}, nil
	case *corev1.Secret:
		metadata := summaryCacheMetadata(item)
		metadata.Annotations = map[string]string{cacheEntryCountAnnotation: strconv.Itoa(len(item.Data))}
		return &corev1.Secret{ObjectMeta: metadata, Type: item.Type}, nil
	default:
		return obj, nil
	}
}
