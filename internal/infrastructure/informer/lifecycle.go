package informer

import (
	"context"
	"errors"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes"
	appslisters "k8s.io/client-go/listers/apps/v1"
	corelisters "k8s.io/client-go/listers/core/v1"
	networkinglisters "k8s.io/client-go/listers/networking/v1"
	"k8s.io/client-go/tools/cache"

	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/redaction"
)

const (
	kindResyncPeriod   = 2 * time.Minute
	kindRequestTimeout = 30 * time.Second
)

const podLabelIndex = "soha.pod.labels"

func allNamespaceIndexers() cache.Indexers {
	return cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc}
}

func podIndexers() cache.Indexers {
	return cache.Indexers{
		cache.NamespaceIndex: cache.MetaNamespaceIndexFunc,
		podLabelIndex:        podLabelIndexFunc,
	}
}

func podLabelIndexFunc(obj any) ([]string, error) {
	pod, ok := obj.(*cachedPod)
	if !ok {
		return nil, nil
	}
	keys := make([]string, 0, len(pod.Labels))
	for key, value := range pod.Labels {
		keys = append(keys, podLabelKey(pod.Namespace, key, value))
	}
	return keys, nil
}

func podLabelKey(namespace, key, value string) string {
	return namespace + "\x00" + key + "=" + value
}

func listWatchFor[T runtime.Object](api interface {
	List(context.Context, metav1.ListOptions) (T, error)
	Watch(context.Context, metav1.ListOptions) (watch.Interface, error)
}) *cache.ListWatch {
	return &cache.ListWatch{
		ListWithContextFunc: func(ctx context.Context, options metav1.ListOptions) (runtime.Object, error) {
			ctx, cancel := context.WithTimeout(ctx, kindRequestTimeout)
			defer cancel()
			return api.List(ctx, options)
		},
		WatchFuncWithContext: api.Watch,
	}
}

type kindSpec struct {
	resource   string
	apiVersion string
	kind       string
	namespaced bool
	object     func() runtime.Object
	indexers   func() cache.Indexers
	listWatch  func(kubernetes.Interface) *cache.ListWatch
	install    func(*clusterCache, cache.Indexer)
}

func clusterKindSpecs() []kindSpec {
	specs := coreClusterKindSpecs()
	specs = append(specs, workloadClusterKindSpecs()...)
	return append(specs, networkClusterKindSpecs()...)
}

func coreClusterKindSpecs() []kindSpec {
	return []kindSpec{
		{
			resource: resourceNamespaces, apiVersion: "v1", kind: "Namespace",
			object: func() runtime.Object { return &corev1.Namespace{} }, indexers: allNamespaceIndexers,
			listWatch: func(client kubernetes.Interface) *cache.ListWatch {
				return listWatchFor(client.CoreV1().Namespaces())
			},
			install: func(entry *clusterCache, indexer cache.Indexer) {
				entry.namespaceLister = corelisters.NewNamespaceLister(indexer)
			},
		},
		{
			resource: resourceNodes, apiVersion: "v1", kind: "Node",
			object: func() runtime.Object { return &corev1.Node{} }, indexers: allNamespaceIndexers,
			listWatch: func(client kubernetes.Interface) *cache.ListWatch {
				return listWatchFor(client.CoreV1().Nodes())
			},
			install: func(entry *clusterCache, indexer cache.Indexer) {
				entry.nodeLister = corelisters.NewNodeLister(indexer)
			},
		},
		{
			resource: resourcePods, apiVersion: "v1", kind: "Pod", namespaced: true,
			object: func() runtime.Object { return &corev1.Pod{} }, indexers: podIndexers,
			listWatch: func(client kubernetes.Interface) *cache.ListWatch {
				return listWatchFor(client.CoreV1().Pods(metav1.NamespaceAll))
			},
			install: func(entry *clusterCache, indexer cache.Indexer) {
				entry.podIndexer = indexer
			},
		},
		{
			resource: resourceServices, apiVersion: "v1", kind: "Service", namespaced: true,
			object: func() runtime.Object { return &corev1.Service{} }, indexers: allNamespaceIndexers,
			listWatch: func(client kubernetes.Interface) *cache.ListWatch {
				return listWatchFor(client.CoreV1().Services(metav1.NamespaceAll))
			},
			install: func(entry *clusterCache, indexer cache.Indexer) {
				entry.serviceLister = corelisters.NewServiceLister(indexer)
			},
		},
		{
			resource: resourceEvents, apiVersion: "v1", kind: "Event", namespaced: true,
			object: func() runtime.Object { return &corev1.Event{} }, indexers: allNamespaceIndexers,
			listWatch: func(client kubernetes.Interface) *cache.ListWatch {
				return listWatchFor(client.CoreV1().Events(metav1.NamespaceAll))
			},
			install: func(entry *clusterCache, indexer cache.Indexer) {
				entry.eventLister = corelisters.NewEventLister(indexer)
			},
		},
	}
}

func workloadClusterKindSpecs() []kindSpec {
	return []kindSpec{
		{
			resource: resourceDeployments, apiVersion: "apps/v1", kind: "Deployment", namespaced: true,
			object: func() runtime.Object { return &appsv1.Deployment{} }, indexers: allNamespaceIndexers,
			listWatch: func(client kubernetes.Interface) *cache.ListWatch {
				return listWatchFor(client.AppsV1().Deployments(metav1.NamespaceAll))
			},
			install: func(entry *clusterCache, indexer cache.Indexer) {
				entry.deployLister = appslisters.NewDeploymentLister(indexer)
			},
		},
		{
			resource: resourceStatefulSets, apiVersion: "apps/v1", kind: "StatefulSet", namespaced: true,
			object: func() runtime.Object { return &appsv1.StatefulSet{} }, indexers: allNamespaceIndexers,
			listWatch: func(client kubernetes.Interface) *cache.ListWatch {
				return listWatchFor(client.AppsV1().StatefulSets(metav1.NamespaceAll))
			},
			install: func(entry *clusterCache, indexer cache.Indexer) {
				entry.statefulSetLister = appslisters.NewStatefulSetLister(indexer)
			},
		},
		{
			resource: resourceIngresses, apiVersion: "networking.k8s.io/v1", kind: "Ingress", namespaced: true,
			object: func() runtime.Object { return &networkingv1.Ingress{} }, indexers: allNamespaceIndexers,
			listWatch: func(client kubernetes.Interface) *cache.ListWatch {
				return listWatchFor(client.NetworkingV1().Ingresses(metav1.NamespaceAll))
			},
			install: func(entry *clusterCache, indexer cache.Indexer) {
				entry.ingressLister = networkinglisters.NewIngressLister(indexer)
			},
		},
		{
			resource: resourceDaemonSets, apiVersion: "apps/v1", kind: "DaemonSet", namespaced: true,
			object: func() runtime.Object { return &appsv1.DaemonSet{} }, indexers: allNamespaceIndexers,
			listWatch: func(client kubernetes.Interface) *cache.ListWatch {
				return listWatchFor(client.AppsV1().DaemonSets(metav1.NamespaceAll))
			},
		},
		{
			resource: resourceReplicaSets, apiVersion: "apps/v1", kind: "ReplicaSet", namespaced: true,
			object: func() runtime.Object { return &appsv1.ReplicaSet{} }, indexers: allNamespaceIndexers,
			listWatch: func(client kubernetes.Interface) *cache.ListWatch {
				return listWatchFor(client.AppsV1().ReplicaSets(metav1.NamespaceAll))
			},
		},
		{
			resource: resourceJobs, apiVersion: "batch/v1", kind: "Job", namespaced: true,
			object: func() runtime.Object { return &batchv1.Job{} }, indexers: allNamespaceIndexers,
			listWatch: func(client kubernetes.Interface) *cache.ListWatch {
				return listWatchFor(client.BatchV1().Jobs(metav1.NamespaceAll))
			},
		},
		{
			resource: resourceCronJobs, apiVersion: "batch/v1", kind: "CronJob", namespaced: true,
			object: func() runtime.Object { return &batchv1.CronJob{} }, indexers: allNamespaceIndexers,
			listWatch: func(client kubernetes.Interface) *cache.ListWatch {
				return listWatchFor(client.BatchV1().CronJobs(metav1.NamespaceAll))
			},
		},
	}
}

func networkClusterKindSpecs() []kindSpec {
	return []kindSpec{
		{
			resource: resourceEndpointSlices, apiVersion: "discovery.k8s.io/v1", kind: "EndpointSlice", namespaced: true,
			object: func() runtime.Object { return &discoveryv1.EndpointSlice{} }, indexers: allNamespaceIndexers,
			listWatch: func(client kubernetes.Interface) *cache.ListWatch {
				return listWatchFor(client.DiscoveryV1().EndpointSlices(metav1.NamespaceAll))
			},
		},
		{
			resource: resourceNetworkPolicies, apiVersion: "networking.k8s.io/v1", kind: "NetworkPolicy", namespaced: true,
			object: func() runtime.Object { return &networkingv1.NetworkPolicy{} }, indexers: allNamespaceIndexers,
			listWatch: func(client kubernetes.Interface) *cache.ListWatch {
				return listWatchFor(client.NetworkingV1().NetworkPolicies(metav1.NamespaceAll))
			},
		},
	}
}

type kindGeneration struct {
	resource string
	kind     string
	informer cache.SharedIndexInformer
	cancel   context.CancelFunc
}

type explicitListWatch struct{ *cache.ListWatch }

// Each generation needs a confirmed complete LIST and a separate live watch.
func (explicitListWatch) IsWatchListSemanticsUnSupported() bool { return true }

func (spec kindSpec) build(client kubernetes.Interface, fail func(error)) (cache.SharedIndexInformer, <-chan struct{}) {
	lw := spec.listWatch(client)
	established := make(chan struct{})
	watchFn := lw.WatchFuncWithContext
	lw.WatchFuncWithContext = func(ctx context.Context, options metav1.ListOptions) (watch.Interface, error) {
		started := time.Now()
		watchCtx, cancel := context.WithCancel(ctx)
		// Limit header setup while leaving the established stream on the server timeout.
		setup := time.AfterFunc(kindRequestTimeout, cancel)
		stream, err := watchFn(watchCtx, options)
		if !setup.Stop() {
			err = context.DeadlineExceeded
		}
		if err == nil && stream == nil {
			err = errors.New("kubernetes watch returned no stream")
		}
		if err != nil {
			cancel()
			if stream != nil {
				stream.Stop()
			}
			fail(err)
			return nil, err
		}
		select {
		case <-established:
		default:
			close(established)
		}
		return trackWatch(watchCtx, cancel, stream, started, options.TimeoutSeconds, fail), nil
	}
	informer := cache.NewSharedIndexInformer(explicitListWatch{lw}, spec.object(), kindResyncPeriod, spec.indexers())
	if spec.resource == resourcePods {
		// SetTransform can only fail after Run has been invoked.
		_ = informer.SetTransform(projectCachedPod)
	}
	return informer, established
}

type trackedWatch struct {
	watch.Interface
	events <-chan watch.Event
	cancel context.CancelFunc
}

func (w trackedWatch) ResultChan() <-chan watch.Event { return w.events }
func (w trackedWatch) Stop() {
	w.cancel()
	w.Interface.Stop()
}

func trackWatch(ctx context.Context, cancel context.CancelFunc, stream watch.Interface, started time.Time, timeoutSeconds *int64, fail func(error)) watch.Interface {
	events := make(chan watch.Event)
	var expectedEnd time.Time
	if timeoutSeconds != nil && *timeoutSeconds > 0 {
		expectedEnd = started.Add(time.Duration(*timeoutSeconds) * time.Second)
	}
	go func() {
		defer close(events)
		defer cancel()
		for {
			select {
			case <-ctx.Done():
				return
			case event, open := <-stream.ResultChan():
				if !open {
					// Let client-go renew a watch after the server's requested timeout.
					if ctx.Err() == nil && (expectedEnd.IsZero() || time.Now().Before(expectedEnd.Add(-time.Second))) {
						fail(errors.New("kubernetes watch closed before its timeout"))
					}
					return
				}
				if event.Type == watch.Error {
					if ctx.Err() == nil {
						fail(apierrors.FromObject(event.Object))
					}
					return
				}
				select {
				case events <- event:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return trackedWatch{Interface: stream, events: events, cancel: cancel}
}

func (s *Service) runKind(entry *clusterCache, clusterID string, spec kindSpec) {
	const initialBackoff = 100 * time.Millisecond
	backoff := initialBackoff
	for !entry.stopped() {
		ready := s.runKindGeneration(entry, clusterID, spec)
		if ready {
			backoff = initialBackoff
		}
		timer := time.NewTimer(backoff)
		select {
		case <-entry.stopCh:
			timer.Stop()
			return
		case <-timer.C:
		}
		backoff = min(backoff*2, 5*time.Second)
	}
}

func (s *Service) runKindGeneration(entry *clusterCache, clusterID string, spec kindSpec) bool {
	ctx, cancel := context.WithCancel(entry.context)
	defer cancel()
	generation := &kindGeneration{resource: spec.resource, kind: spec.kind, cancel: cancel}
	fail := func(err error) { s.failKind(entry, clusterID, generation, err) }
	informer, established := spec.build(entry.bundle.Typed, fail)
	generation.informer = informer
	// These registrations happen before Run and can't fail.
	_, _ = informer.AddEventHandler(cache.ResourceEventHandlerDetailedFuncs{
		AddFunc: func(obj any, initial bool) {
			if !initial {
				s.publishGeneration(entry, generation, clusterID, spec, "added", obj)
			}
		},
		UpdateFunc: func(oldObj, newObj any) {
			oldAccessor, oldErr := meta.Accessor(oldObj)
			newAccessor, newErr := meta.Accessor(newObj)
			if oldErr == nil && newErr == nil && oldAccessor.GetResourceVersion() != "" && oldAccessor.GetResourceVersion() == newAccessor.GetResourceVersion() {
				return
			}
			s.publishGeneration(entry, generation, clusterID, spec, "modified", newObj)
		},
		DeleteFunc: func(obj any) {
			s.publishGeneration(entry, generation, clusterID, spec, "deleted", deletedObject(obj))
		},
	})
	_ = informer.SetWatchErrorHandlerWithContext(func(_ context.Context, _ *cache.Reflector, err error) { fail(err) })
	entry.mu.Lock()
	entry.generations[spec.resource] = generation
	entry.mu.Unlock()

	done := make(chan struct{})
	go func() {
		defer close(done)
		informer.RunWithContext(ctx)
	}()
	ready := awaitKindReady(ctx, informer, established) && s.activateKind(entry, clusterID, spec, generation)
	<-done
	return ready
}

func awaitKindReady(ctx context.Context, informer cache.SharedIndexInformer, established <-chan struct{}) bool {
	select {
	case <-ctx.Done():
		return false
	case <-established:
	}
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for !informer.HasSynced() {
		select {
		case <-ctx.Done():
			return false
		case <-ticker.C:
		}
	}
	return ctx.Err() == nil
}

func (s *Service) activateKind(entry *clusterCache, clusterID string, spec kindSpec, generation *kindGeneration) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if !s.currentKindLocked(entry, clusterID, generation) {
		return false
	}
	if spec.install != nil {
		spec.install(entry, generation.informer.GetIndexer())
	}
	entry.resources[spec.resource].transition("ready", "", true)
	event := domainresource.ResourceStreamEvent{
		Type: "reset", ClusterID: clusterID, ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
		Source: "informer", Message: "resource cache synchronized", ResyncRequired: true,
	}
	for _, subscriber := range s.subscribers[clusterID] {
		if subscriber.matches(event, spec.kind) {
			event.CacheStatus = entry.subscriptionCacheStatus(subscriber)
			subscriber.send(event)
		}
	}
	return true
}

func (s *Service) failKind(entry *clusterCache, clusterID string, generation *kindGeneration, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if !s.currentKindLocked(entry, clusterID, generation) {
		return
	}
	message := redaction.Text(err.Error())
	entry.resources[generation.resource].transition("degraded", message, false)
	delete(entry.generations, generation.resource)
	// Release the stale indexer/lister while the replacement is syncing.
	entry.clearLister(generation.resource)
	generation.cancel()
	s.publishKindLocked(domainresource.ResourceStreamEvent{
		Type: "error", ClusterID: clusterID, ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
		Source: "informer", CacheStatus: "degraded",
		Message: message, ResyncRequired: true,
	}, generation.kind)
}

func (s *Service) currentKindLocked(entry *clusterCache, clusterID string, generation *kindGeneration) bool {
	return s.caches[clusterID] == entry && !entry.stopped() && entry.generations[generation.resource] == generation
}

func (s *Service) publishGeneration(entry *clusterCache, generation *kindGeneration, clusterID string, spec kindSpec, eventType string, obj any) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	entry.mu.RLock()
	defer entry.mu.RUnlock()
	if !s.currentKindLocked(entry, clusterID, generation) || !entry.resourceReady(spec.resource) {
		return
	}
	if event, ok := informerObjectEvent(clusterID, spec.apiVersion, spec.kind, spec.namespaced, eventType, obj); ok {
		s.publishLocked(event)
	}
}

func (entry *clusterCache) clearLister(resource string) {
	switch resource {
	case resourceNamespaces:
		entry.namespaceLister = nil
	case resourceNodes:
		entry.nodeLister = nil
	case resourcePods:
		entry.podIndexer = nil
	case resourceServices:
		entry.serviceLister = nil
	case resourceEvents:
		entry.eventLister = nil
	case resourceDeployments:
		entry.deployLister = nil
	case resourceStatefulSets:
		entry.statefulSetLister = nil
	case resourceIngresses:
		entry.ingressLister = nil
	}
}
