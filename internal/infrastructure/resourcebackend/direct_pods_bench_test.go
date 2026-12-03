package resourcebackend

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apiresource "k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	corelisters "k8s.io/client-go/listers/core/v1"
	"k8s.io/client-go/tools/cache"

	domainresource "github.com/opensoha/soha/internal/domain/resource"
	informerinfra "github.com/opensoha/soha/internal/infrastructure/informer"
	k8sinfra "github.com/opensoha/soha/internal/infrastructure/kubernetes"
)

const benchmarkCoreNamespace = "team-a"

type podFixtureBundle struct{ bundle *k8sinfra.Bundle }

func (fixture podFixtureBundle) ClusterIDs() []string { return []string{"fixture"} }
func (fixture podFixtureBundle) Bundle(context.Context, string) (*k8sinfra.Bundle, error) {
	return fixture.bundle, nil
}

// BenchmarkCorePodCache compares the old lister, value-snapshot and mapping
// path with the ready informer projection. These in-process hot reads
// exclude Kubernetes I/O, informer startup and HTTP encoding.
func BenchmarkCorePodCache(b *testing.B) {
	for _, size := range []int{1000, 10000, 50000} {
		b.Run(fmt.Sprintf("Pods=%d", size), func(b *testing.B) {
			items := benchmarkCorePods(size)
			b.Run("Baseline", func(b *testing.B) {
				indexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc})
				for _, item := range items {
					if err := indexer.Add(item); err != nil {
						b.Fatal(err)
					}
				}
				podLister := corelisters.NewPodLister(indexer).Pods(benchmarkCoreNamespace)
				benchmarkCorePodRead(b, size, func() ([]domainresource.PodView, error) {
					pods, err := podLister.List(labels.Everything())
					if err != nil {
						return nil, err
					}
					raw := make([]corev1.Pod, 0, len(pods))
					for _, pod := range pods {
						raw = append(raw, *pod)
					}
					return mapResourceItems(raw, mapPodView), nil
				})
			})
			b.Run("Projection", func(b *testing.B) {
				client := fake.NewSimpleClientset(items...)
				service := informerinfra.New(podFixtureBundle{bundle: &k8sinfra.Bundle{Typed: client}})
				if err := service.RegisterCluster(b.Context(), "fixture"); err != nil {
					b.Fatal(err)
				}
				defer service.Stop()
				direct := NewDirect(nil, NewCache(service, false))
				read := func() ([]domainresource.PodView, error) {
					views, _, err := direct.ListPods(b.Context(), "fixture", benchmarkCoreNamespace)
					return views, err
				}
				deadline := time.Now().Add(10 * time.Second)
				for {
					if views, err := read(); err == nil && len(views) == size {
						break
					}
					if time.Now().After(deadline) {
						b.Fatal("fixture did not synchronize")
					}
					time.Sleep(10 * time.Millisecond)
				}
				client.ClearActions()
				benchmarkCorePodRead(b, size, read)
				for _, action := range client.Actions() {
					if action.Matches("list", "pods") {
						b.Fatal("hot Pod read triggered an upstream Kubernetes LIST")
					}
				}
			})
		})
	}
}

func benchmarkCorePodRead(b *testing.B, count int, read func() ([]domainresource.PodView, error)) {
	b.Helper()
	b.ReportAllocs()
	samples := make([]time.Duration, 0, 512)
	for b.Loop() {
		start := time.Now()
		views, err := read()
		if len(samples) < cap(samples) {
			samples = append(samples, time.Since(start))
		}
		if err != nil || len(views) != count {
			b.Fatalf("LIST got %d pods: %v", len(views), err)
		}
	}
	slices.Sort(samples)
	b.ReportMetric(float64(samples[(95*len(samples)+99)/100-1].Nanoseconds()), "p95-ns")
	b.ReportMetric(float64(samples[(99*len(samples)+99)/100-1].Nanoseconds()), "p99-ns")
}

func benchmarkCorePods(size int) []runtime.Object {
	items := make([]runtime.Object, 0, size)
	for i := 0; i < size; i++ {
		items = append(items, &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name: fmt.Sprintf("pod-%05d", i), Namespace: benchmarkCoreNamespace, UID: "fixture-uid",
				Labels:            map[string]string{"app": "api", "team": benchmarkCoreNamespace},
				Annotations:       map[string]string{"configuration": strings.Repeat("data", 256)},
				CreationTimestamp: metav1.NewTime(time.Unix(1_750_000_000, 0)),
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
