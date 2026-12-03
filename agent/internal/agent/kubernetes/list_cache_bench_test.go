package kubernetes

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	domainresource "github.com/opensoha/soha/agent/internal/domain/resource"
	corev1 "k8s.io/api/core/v1"
	apiresource "k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/tools/cache"
)

// BenchmarkAgentPodCache compares the previous typed-object DeepCopy and
// the projection for the same namespace. Both paths use an in-process
// indexer, excluding Kubernetes I/O, informer startup and HTTP encoding.
func BenchmarkAgentPodCache(b *testing.B) {
	for _, size := range []int{1000, 10000, 50000} {
		b.Run(fmt.Sprintf("Pods=%d", size), func(b *testing.B) {
			items := benchmarkAgentPods(size)
			b.Run("Baseline", func(b *testing.B) {
				indexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc})
				for _, item := range items {
					if err := indexer.Add(item); err != nil {
						b.Fatal(err)
					}
				}
				benchmarkAgentPodRead(b, size, func() ([]domainresource.PodView, error) {
					return benchmarkAgentPodBaseline(indexer)
				})
			})
			b.Run("Projection", func(b *testing.B) {
				client := benchmarkAgentPodClient(b, items)
				benchmarkAgentPodRead(b, size, func() ([]domainresource.PodView, error) {
					return client.ListPods(context.Background(), "team-a")
				})
			})
			b.Run("ProjectionBuild", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					_ = benchmarkAgentPodClient(b, items)
				}
			})
		})
	}
}

func benchmarkAgentPodRead(b *testing.B, count int, run func() ([]domainresource.PodView, error)) {
	b.Helper()
	b.ReportAllocs()
	var samples []time.Duration
	for b.Loop() {
		started := time.Now()
		views, err := run()
		samples = append(samples, time.Since(started))
		if err != nil || len(views) != count {
			b.Fatalf("LIST got %d pods: %v", len(views), err)
		}
	}
	slices.Sort(samples)
	b.ReportMetric(float64(samples[(95*len(samples)+99)/100-1].Nanoseconds()), "p95-ns")
	b.ReportMetric(float64(samples[(99*len(samples)+99)/100-1].Nanoseconds()), "p99-ns")
}

func benchmarkAgentPodClient(b *testing.B, items []*corev1.Pod) *Client {
	b.Helper()
	indexer := cache.NewSharedIndexInformer(&cache.ListWatch{}, &corev1.Pod{}, 0, cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc})
	for _, item := range items {
		if err := indexer.GetIndexer().Add(projectAgentPod(item)); err != nil {
			b.Fatal(err)
		}
	}
	generation := &agentInformerGeneration{ctx: context.Background(), informer: indexer, ready: make(chan struct{})}
	close(generation.ready)
	pod := &agentEventInformer{kind: "Pod", namespaced: true}
	pod.current.Store(generation)
	return &Client{resourceEvents: &resourceEventStream{informers: map[string]*agentEventInformer{"Pod": pod}}}
}

func benchmarkAgentPodBaseline(indexer cache.Indexer) ([]domainresource.PodView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	items := []corev1.Pod{}
	var itemErr error
	if err := cache.ListAllByNamespace(indexer, "team-a", labels.Everything(), func(obj any) {
		pod, ok := obj.(*corev1.Pod)
		if !ok {
			itemErr = fmt.Errorf("unexpected Pod informer object type %T", obj)
			return
		}
		items = append(items, *pod.DeepCopy())
	}); err != nil {
		return nil, err
	}
	if itemErr != nil {
		return nil, itemErr
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].Namespace+"/"+items[i].Name < items[j].Namespace+"/"+items[j].Name
	})
	views := make([]domainresource.PodView, 0, len(items))
	for _, item := range items {
		views = append(views, mapPod(item))
	}
	return views, nil
}

func benchmarkAgentPods(size int) []*corev1.Pod {
	items := make([]*corev1.Pod, 0, size)
	for i := 0; i < size; i++ {
		items = append(items, &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name: fmt.Sprintf("pod-%05d", i), Namespace: "team-a", UID: "fixture-uid",
				Labels:      map[string]string{"app": "api", "team": "team-a"},
				Annotations: map[string]string{"configuration": strings.Repeat("data", 256)},
			},
			Spec: corev1.PodSpec{
				NodeName: "fixture-node",
				Containers: []corev1.Container{{
					Name: "api", Image: "example.invalid/api:fixture",
					Env: []corev1.EnvVar{{Name: "SETTINGS", Value: strings.Repeat("cfg", 64)}},
					Resources: corev1.ResourceRequirements{
						Requests: corev1.ResourceList{corev1.ResourceCPU: apiresource.MustParse("100m"), corev1.ResourceMemory: apiresource.MustParse("64Mi")},
					},
				}},
			},
			Status: corev1.PodStatus{
				Phase: corev1.PodRunning,
				ContainerStatuses: []corev1.ContainerStatus{{
					Name: "api", Ready: true, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}},
				}},
			},
		})
	}
	return items
}
