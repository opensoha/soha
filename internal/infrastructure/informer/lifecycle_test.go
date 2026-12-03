package informer

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	typedcore "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/tools/cache"

	domainresource "github.com/opensoha/soha/internal/domain/resource"
	k8sinfra "github.com/opensoha/soha/internal/infrastructure/kubernetes"
)

type watchPodClient struct {
	kubernetes.Interface
	pods typedcore.PodInterface
}

func (client watchPodClient) CoreV1() typedcore.CoreV1Interface {
	return watchCoreClient{CoreV1Interface: client.Interface.CoreV1(), pods: client.pods}
}

type watchCoreClient struct {
	typedcore.CoreV1Interface
	pods typedcore.PodInterface
}

func (client watchCoreClient) Pods(string) typedcore.PodInterface { return client.pods }

type watchPodAPI struct {
	typedcore.PodInterface
	watchFn func(context.Context) (watch.Interface, error)
	listFn  func(context.Context, metav1.ListOptions) (*corev1.PodList, error)
	lists   atomic.Int32
}

func (api *watchPodAPI) Watch(ctx context.Context, _ metav1.ListOptions) (watch.Interface, error) {
	return api.watchFn(ctx)
}

func (api *watchPodAPI) List(ctx context.Context, options metav1.ListOptions) (*corev1.PodList, error) {
	api.lists.Add(1)
	if api.listFn != nil {
		return api.listFn(ctx, options)
	}
	return api.PodInterface.List(ctx, options)
}

func TestKindWatchRequiredAndRebuildsAnEmptyPodStore(t *testing.T) {
	const clusterID = "cluster-1"
	client := fake.NewSimpleClientset()
	first, second := watch.NewRaceFreeFake(), watch.NewRaceFreeFake()
	attempts := make(chan int, 3)
	allowFirst, allowSecond := make(chan struct{}), make(chan struct{})
	var watches int
	api := &watchPodAPI{
		PodInterface: client.CoreV1().Pods(metav1.NamespaceAll),
		watchFn: func(ctx context.Context) (watch.Interface, error) {
			watches++
			attempts <- watches
			switch watches {
			case 1:
				return openTestWatch(ctx, allowFirst, first)
			case 2:
				return openTestWatch(ctx, allowSecond, second)
			default:
				return nil, errors.New("unexpected test watch")
			}
		},
	}
	bundle := &k8sinfra.Bundle{Typed: watchPodClient{Interface: client, pods: api}}
	service := New(fakeBundleManager{bundle: bundle})
	t.Cleanup(service.Stop)
	if err := service.RegisterCluster(t.Context(), clusterID); err != nil {
		t.Fatal(err)
	}
	if received := receiveTestValue(t, attempts); received != 1 {
		t.Fatalf("initial watch attempt = %d", received)
	}
	if _, err := service.ListPods(clusterID, "ns"); !errors.Is(err, ErrCacheNotReady) {
		t.Fatalf("LIST before watch established = %v", err)
	}
	waitFor(t, 3*time.Second, func() bool { _, err := service.ListNodes(clusterID); return err == nil })
	events, cancel, err := service.Subscribe(clusterID, "ns", []string{"Pod"})
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	if event := receiveTestValue(t, events); event.CacheStatus != "warming" {
		t.Fatalf("initial event = %#v", event)
	}
	close(allowFirst)
	if event := receiveTestValue(t, events); event.Type != "reset" || !event.ResyncRequired {
		t.Fatalf("initial sync event = %#v", event)
	}
	pods, err := service.ListPods(clusterID, "ns")
	if err != nil || pods == nil || len(pods) > 0 {
		t.Fatalf("synchronized empty list = %#v, %v", pods, err)
	}
	cached, _ := service.entry(clusterID)
	cached.mu.RLock()
	oldGeneration := cached.generations[resourcePods]
	cached.mu.RUnlock()

	first.Stop()
	if event := receiveTestValue(t, events); event.Type != "error" || !event.ResyncRequired {
		t.Fatalf("watch failure event = %#v", event)
	}
	if _, err := service.ListPods(clusterID, "ns"); !errors.Is(err, ErrCacheNotReady) {
		t.Fatalf("LIST while watch is degraded = %v", err)
	}
	if _, err := service.ListNodes(clusterID); err != nil {
		t.Fatalf("Pod failure affected Node cache: %v", err)
	}
	if received := receiveTestValue(t, attempts); received != 2 {
		t.Fatalf("replacement watch attempt = %d", received)
	}
	close(allowSecond)
	if event := receiveTestValue(t, events); event.Type != "reset" || event.CacheStatus != "live" || !event.ResyncRequired {
		t.Fatalf("recovery event = %#v", event)
	}
	service.failKind(cached, clusterID, oldGeneration, errors.New("late previous failure"))
	if pods, err := service.ListPods(clusterID, "ns"); len(pods) != 0 || err != nil {
		t.Fatalf("late failure affected current empty cache: %v, %v", pods, err)
	}
	for _, spec := range clusterKindSpecs() {
		if spec.resource == resourcePods {
			service.publishGeneration(cached, oldGeneration, clusterID, spec, "added", &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "late", Namespace: "ns"}})
		}
	}
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "new", Namespace: "ns", ResourceVersion: "2"}}
	second.Add(pod)
	if event := receiveTestValue(t, events); event.Type != "added" || event.Resource == nil || event.Resource.Name != pod.Name {
		t.Fatalf("new event after replacement = %#v", event)
	}
	pods, err = service.ListPods(clusterID, "ns")
	if err != nil || len(pods) != 1 || pods[0].Name != pod.Name || api.lists.Load() != 2 {
		t.Fatalf("replacement pods = %#v, %v, Kubernetes LISTs = %d", pods, err, api.lists.Load())
	}
	service.UnregisterCluster(clusterID)
	waitFor(t, 3*time.Second, second.IsStopped)
}

func TestKindWaitsForSuccessfulReplacementList(t *testing.T) {
	const clusterID = "cluster-1"
	client := fake.NewSimpleClientset()
	initialFailure := make(chan struct{})
	replacementStarted, allowReplacement := make(chan struct{}), make(chan struct{})
	stream := watch.NewRaceFreeFake()
	var attempt, watches atomic.Int32
	api := &watchPodAPI{
		listFn: func(ctx context.Context, _ metav1.ListOptions) (*corev1.PodList, error) {
			current := attempt.Add(1)
			if current == 1 {
				close(initialFailure)
				return &corev1.PodList{Items: []corev1.Pod{{ObjectMeta: metav1.ObjectMeta{Name: "partial", Namespace: "ns"}}}}, errors.New("incomplete LIST")
			}
			if current == 2 {
				close(replacementStarted)
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-allowReplacement:
				return &corev1.PodList{Items: []corev1.Pod{{ObjectMeta: metav1.ObjectMeta{Name: "complete", Namespace: "ns"}}}}, nil
			}
		},
		watchFn: func(context.Context) (watch.Interface, error) {
			watches.Add(1)
			return stream, nil
		},
	}
	bundle := &k8sinfra.Bundle{Typed: watchPodClient{Interface: client, pods: api}}
	service := New(fakeBundleManager{bundle: bundle})
	t.Cleanup(service.Stop)
	if err := service.RegisterCluster(t.Context(), clusterID); err != nil {
		t.Fatal(err)
	}
	waitForTestSignal(t, initialFailure)
	waitForTestSignal(t, replacementStarted)
	if _, err := service.ListPods(clusterID, "ns"); !errors.Is(err, ErrCacheNotReady) || watches.Load() != 0 {
		t.Fatalf("partial LIST was accepted: cache error %v, watches %d", err, watches.Load())
	}
	close(allowReplacement)
	waitFor(t, 3*time.Second, func() bool { _, err := service.ListPods(clusterID, "ns"); return err == nil })
	pods, err := service.ListPods(clusterID, "ns")
	if err != nil || len(pods) != 1 || pods[0].Name != "complete" || watches.Load() != 1 {
		t.Fatalf("complete replacement: %v, %v, watches %d", pods, err, watches.Load())
	}
}

func TestKindListAndWatchSetupHaveDeadlines(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		api := &watchPodAPI{
			listFn: func(ctx context.Context, _ metav1.ListOptions) (*corev1.PodList, error) {
				<-ctx.Done()
				return nil, ctx.Err()
			},
			watchFn: func(ctx context.Context) (watch.Interface, error) {
				<-ctx.Done()
				return nil, ctx.Err()
			},
		}
		lw := listWatchFor(api)
		spec := kindSpec{
			listWatch: func(kubernetes.Interface) *cache.ListWatch { return lw },
			object:    func() runtime.Object { return &corev1.Pod{} },
			indexers:  allNamespaceIndexers,
		}
		var failure error
		_, established := spec.build(nil, func(err error) { failure = err })
		if _, err := lw.ListWithContext(t.Context(), metav1.ListOptions{}); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("LIST error = %v", err)
		}
		if _, err := lw.WatchWithContext(t.Context(), metav1.ListOptions{}); !errors.Is(err, context.DeadlineExceeded) || !errors.Is(failure, context.DeadlineExceeded) {
			t.Fatalf("watch error = %v, generation failure = %v", err, failure)
		}
		select {
		case <-established:
			t.Fatal("watch became established after setup timed out")
		default:
		}

		var streamContext context.Context
		api.watchFn = func(ctx context.Context) (watch.Interface, error) {
			streamContext = ctx
			return watch.NewRaceFreeFake(), nil
		}
		stream, err := lw.WatchWithContext(t.Context(), metav1.ListOptions{})
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(kindRequestTimeout + time.Second)
		if err := streamContext.Err(); err != nil {
			t.Errorf("established watch was canceled by setup timer: %v", err)
		}
		stream.Stop()
		if err := streamContext.Err(); !errors.Is(err, context.Canceled) {
			t.Errorf("watch request context after Stop = %v", err)
		}
	})
}

func TestKindResetReportsReadinessOfTheSubscribedKinds(t *testing.T) {
	const clusterID = "cluster-1"
	specs := map[string]kindSpec{}
	for _, spec := range clusterKindSpecs() {
		specs[spec.resource] = spec
	}
	for _, secondStatus := range []string{"warming", "degraded"} {
		t.Run(secondStatus, func(t *testing.T) {
			service := readySubscriptionService()
			t.Cleanup(service.Stop)
			entry, _ := service.entry(clusterID)
			entry.resources[resourceJobs].transition("warming", "", false)
			entry.resources[resourceReplicaSets].transition(secondStatus, "", false)
			job := &kindGeneration{resource: resourceJobs}
			replicaSet := &kindGeneration{resource: resourceReplicaSets}
			entry.generations = map[string]*kindGeneration{resourceJobs: job, resourceReplicaSets: replicaSet}

			subscribe := func(kinds []string, initialStatus string) <-chan domainresource.ResourceStreamEvent {
				t.Helper()
				events, cancel, err := service.Subscribe(clusterID, "ns", kinds)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(cancel)
				if event := receiveTestValue(t, events); event.Type != "status" || event.CacheStatus != initialStatus {
					t.Fatalf("initial event for %v = %#v", kinds, event)
				}
				return events
			}
			jobs := subscribe([]string{"Job"}, "warming")
			both := subscribe([]string{"job", "ReplicaSet"}, secondStatus)
			service.activateKind(entry, clusterID, specs[resourceJobs], job)
			if event := receiveTestValue(t, jobs); event.Type != "reset" || event.CacheStatus != "live" {
				t.Fatalf("Job-only reset = %#v", event)
			}
			if event := receiveTestValue(t, both); event.Type != "reset" || event.CacheStatus != secondStatus {
				t.Fatalf("multi-kind reset = %#v", event)
			}
			service.activateKind(entry, clusterID, specs[resourceReplicaSets], replicaSet)
			if event := receiveTestValue(t, both); event.Type != "reset" || event.CacheStatus != "live" {
				t.Fatalf("recovered multi-kind reset = %#v", event)
			}
		})
	}
}

func TestKindWatchErrorEventStopsTheStream(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stream := watch.NewRaceFreeFake()
	failure := make(chan error, 1)
	timeout := int64(300)
	tracked := trackWatch(ctx, cancel, stream, time.Now(), &timeout, func(err error) { failure <- err })
	defer tracked.Stop()
	stream.Error(&metav1.Status{Status: metav1.StatusFailure, Reason: metav1.StatusReasonExpired, Message: "too old"})
	if err := receiveTestValue(t, failure); err.Error() != "too old" {
		t.Fatalf("watch error = %v", err)
	}
	if _, open := <-tracked.ResultChan(); open {
		t.Fatal("failed watcher channel is still open")
	}
}

func TestConcurrentSlowInformerSubscriptionReceivesResetFirst(t *testing.T) {
	service := readySubscriptionService()
	t.Cleanup(service.Stop)
	events, cancel, err := service.Subscribe("cluster-1", "ns", []string{"Pod"})
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	publish := func() {
		service.publish(domainresource.ResourceStreamEvent{Type: "added", ClusterID: "cluster-1", Source: "informer"})
	}
	for range resourceEventBuffer {
		publish()
	}
	var publishers sync.WaitGroup
	for range 12 {
		publishers.Go(func() {
			for range resourceEventBuffer {
				publish()
			}
		})
	}
	publishers.Wait()
	publish()
	if event := receiveTestValue(t, events); event.Type != "reset" || !event.ResyncRequired || event.Message == "" {
		t.Fatalf("first event after overflow = %#v", event)
	}
	if event := receiveTestValue(t, events); event.Type != "added" {
		t.Fatalf("queued increment after reset = %#v", event)
	}
}

func waitForTestSignal(t *testing.T, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for signal")
	}
}

func openTestWatch(ctx context.Context, allow <-chan struct{}, stream watch.Interface) (watch.Interface, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-allow:
		return stream, nil
	}
}

func receiveTestValue[T any](t *testing.T, values <-chan T) T {
	t.Helper()
	select {
	case item, open := <-values:
		if !open {
			t.Fatal("channel closed before expected value")
		}
		return item
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for value")
		var zero T
		return zero
	}
}
