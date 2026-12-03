package kubernetes

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/cache"
)

const (
	agentInformerRetryMin    = 100 * time.Millisecond
	agentInformerRetryMax    = 5 * time.Second
	agentWatchConnectTimeout = 15 * time.Second
	agentWatchRenewalMargin  = 5 * time.Second
	agentInformerListTimeout = 30 * time.Second
)

type agentEventInformer struct {
	apiVersion string
	kind       string
	namespaced bool
	object     runtime.Object
	list       cache.ListWithContextFunc
	watch      cache.WatchFuncWithContext
	current    atomic.Pointer[agentInformerGeneration]
}

type agentInformerGeneration struct {
	informer   cache.SharedIndexInformer
	ctx        context.Context
	cancel     context.CancelFunc
	ready      chan struct{}
	recovering bool
}

func newResourceEventStream(clusterID string, client kubernetes.Interface) *resourceEventStream {
	// Foreground LIST fallback has its own capacity while informers warm up or rebuild.
	lists := &agentLiveLists{}
	stream := &resourceEventStream{
		clusterID: clusterID, subscribers: map[uint64]*agentResourceSubscription{},
		informers: map[string]*agentEventInformer{},
	}
	core := client.CoreV1()
	apps := client.AppsV1()
	batch := client.BatchV1()
	networking := client.NetworkingV1()
	discovery := client.DiscoveryV1()
	all := metav1.NamespaceAll
	registerAgentInformer(stream, lists, "v1", "Namespace", false, &corev1.Namespace{}, core.Namespaces().List, core.Namespaces().Watch)
	registerAgentInformer(stream, lists, "v1", "Node", false, &corev1.Node{}, core.Nodes().List, core.Nodes().Watch)
	registerAgentInformer(stream, lists, "v1", "Pod", true, &corev1.Pod{}, core.Pods(all).List, core.Pods(all).Watch)
	registerAgentInformer(stream, lists, "v1", "Service", true, &corev1.Service{}, core.Services(all).List, core.Services(all).Watch)
	registerAgentInformer(stream, lists, "v1", "Event", true, &corev1.Event{}, core.Events(all).List, core.Events(all).Watch)
	registerAgentInformer(stream, lists, "apps/v1", "Deployment", true, &appsv1.Deployment{}, apps.Deployments(all).List, apps.Deployments(all).Watch)
	registerAgentInformer(stream, lists, "apps/v1", "StatefulSet", true, &appsv1.StatefulSet{}, apps.StatefulSets(all).List, apps.StatefulSets(all).Watch)
	registerAgentInformer(stream, lists, "apps/v1", "DaemonSet", true, &appsv1.DaemonSet{}, apps.DaemonSets(all).List, apps.DaemonSets(all).Watch)
	registerAgentInformer(stream, lists, "apps/v1", "ReplicaSet", true, &appsv1.ReplicaSet{}, apps.ReplicaSets(all).List, apps.ReplicaSets(all).Watch)
	registerAgentInformer(stream, lists, "batch/v1", "Job", true, &batchv1.Job{}, batch.Jobs(all).List, batch.Jobs(all).Watch)
	registerAgentInformer(stream, lists, "batch/v1", "CronJob", true, &batchv1.CronJob{}, batch.CronJobs(all).List, batch.CronJobs(all).Watch)
	registerAgentInformer(stream, lists, "networking.k8s.io/v1", "Ingress", true, &networkingv1.Ingress{}, networking.Ingresses(all).List, networking.Ingresses(all).Watch)
	registerAgentInformer(stream, lists, "discovery.k8s.io/v1", "EndpointSlice", true, &discoveryv1.EndpointSlice{}, discovery.EndpointSlices(all).List, discovery.EndpointSlices(all).Watch)
	registerAgentInformer(stream, lists, "networking.k8s.io/v1", "NetworkPolicy", true, &networkingv1.NetworkPolicy{}, networking.NetworkPolicies(all).List, networking.NetworkPolicies(all).Watch)
	registerAgentInformer(stream, lists, "v1", "ConfigMap", true, &corev1.ConfigMap{}, core.ConfigMaps(all).List, core.ConfigMaps(all).Watch)
	registerAgentInformer(stream, lists, "v1", "Secret", true, &corev1.Secret{}, core.Secrets(all).List, core.Secrets(all).Watch)
	return stream
}

func registerAgentInformer[L runtime.Object](s *resourceEventStream, lists *agentLiveLists, apiVersion, kind string, namespaced bool, object runtime.Object, list func(context.Context, metav1.ListOptions) (L, error), watchFn cache.WatchFuncWithContext) {
	s.informers[kind] = &agentEventInformer{
		apiVersion: apiVersion, kind: kind, namespaced: namespaced, object: object, watch: watchFn,
		list: func(ctx context.Context, options metav1.ListOptions) (runtime.Object, error) {
			return withAgentListSlot(ctx, lists, func(ctx context.Context) (L, error) {
				listCtx, cancel := context.WithTimeout(ctx, agentInformerListTimeout)
				defer cancel()
				return list(listCtx, options)
			})
		},
	}
}

func (spec *agentEventInformer) readyGeneration() *agentInformerGeneration {
	generation := spec.current.Load()
	if generation == nil || generation.ctx.Err() != nil {
		return nil
	}
	select {
	case <-generation.ready:
		return generation
	default:
		return nil
	}
}

// This informer uses a separate LIST and WATCH. Readiness requires both the
// completed store sync and an open watch from that list's resource version.
type agentListWatch struct{ *cache.ListWatch }

func (agentListWatch) IsWatchListSemanticsUnSupported() bool { return true }

func (s *resourceEventStream) runInformer(ctx context.Context, spec *agentEventInformer) {
	backoff := agentInformerRetryMin
	recovering := false
	for ctx.Err() == nil {
		liveSince := s.runInformerGeneration(ctx, spec, recovering)
		recovering = true
		if !liveSince.IsZero() && time.Since(liveSince) >= 2*agentInformerRetryMax {
			backoff = agentInformerRetryMin
		}
		timer := time.NewTimer(min(wait.Jitter(backoff, 0.2), agentInformerRetryMax))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		backoff = min(2*backoff, agentInformerRetryMax)
	}
}

func (s *resourceEventStream) runInformerGeneration(ctx context.Context, spec *agentEventInformer, recovering bool) time.Time {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	generation := &agentInformerGeneration{ctx: ctx, cancel: cancel, ready: make(chan struct{}), recovering: recovering}
	watching := make(chan struct{})
	var firstWatch sync.Once
	fail := func() { s.failGeneration(spec, generation) }
	lw := agentListWatch{&cache.ListWatch{
		ListWithContextFunc: spec.list,
		WatchFuncWithContext: func(ctx context.Context, options metav1.ListOptions) (watch.Interface, error) {
			select {
			case <-watching:
				if !agentWatchCanResume(options.ResourceVersion) {
					fail()
					return nil, errors.New("kubernetes watch renewal has no resource version")
				}
			default:
			}
			watcher, err := openAgentInformerWatch(ctx, spec.watch, options, fail)
			if err != nil {
				fail()
				return nil, err
			}
			firstWatch.Do(func() { close(watching) })
			return watcher, nil
		},
	}}
	generation.informer = cache.NewSharedIndexInformer(lw, spec.object, 0, cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc})
	_ = generation.informer.SetTransform(agentInformerProjection)
	_ = generation.informer.SetWatchErrorHandlerWithContext(func(context.Context, *cache.Reflector, error) { fail() })
	if !configurationCacheKind(spec.kind) {
		_, _ = generation.informer.AddEventHandler(s.generationHandler(spec, generation))
	}
	spec.current.Store(generation)
	done := make(chan struct{})
	go func() {
		defer close(done)
		generation.informer.RunWithContext(ctx)
	}()

	liveSince := s.awaitInformerReady(spec, generation, watching)
	<-done
	spec.current.CompareAndSwap(generation, nil)
	return liveSince
}

func (s *resourceEventStream) generationHandler(spec *agentEventInformer, generation *agentInformerGeneration) cache.ResourceEventHandler {
	return cache.ResourceEventHandlerDetailedFuncs{
		AddFunc: func(obj any, initial bool) {
			if !initial {
				s.publishObject(spec, generation, "added", obj)
			}
		},
		UpdateFunc: func(oldObj, newObj any) {
			oldAccessor, oldErr := meta.Accessor(oldObj)
			newAccessor, newErr := meta.Accessor(newObj)
			if oldErr == nil && newErr == nil && oldAccessor.GetResourceVersion() != "" && oldAccessor.GetResourceVersion() == newAccessor.GetResourceVersion() {
				return
			}
			s.publishObject(spec, generation, "modified", newObj)
		},
		DeleteFunc: func(obj any) { s.publishObject(spec, generation, "deleted", agentDeletedObject(obj)) },
	}
}

func (s *resourceEventStream) awaitInformerReady(spec *agentEventInformer, generation *agentInformerGeneration, watching <-chan struct{}) time.Time {
	select {
	case <-generation.ctx.Done():
		return time.Time{}
	case <-watching:
	}
	select {
	case <-generation.ctx.Done():
		return time.Time{}
	case <-generation.informer.HasSyncedChecker().Done():
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if generation.ctx.Err() != nil {
		return time.Time{}
	}
	close(generation.ready)
	if !configurationCacheKind(spec.kind) {
		message := "agent informer synchronized"
		if generation.recovering {
			message = "agent informer recovered"
		}
		s.publishLocked(spec.kind, s.resourceEvent("reset", "live", message, true))
	}
	return time.Now()
}

func (s *resourceEventStream) failGeneration(spec *agentEventInformer, generation *agentInformerGeneration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if spec.current.Load() != generation || generation.ctx.Err() != nil {
		return
	}
	report := !generation.recovering || spec.readyGeneration() == generation
	generation.cancel()
	if report && !configurationCacheKind(spec.kind) {
		s.publishLocked(spec.kind, s.resourceEvent("error", "degraded", "agent informer watch or list failed", true))
	}
}

// A scheduled watch timeout can resume from the watcher's known resource
// version. Invalidate the store on premature closure, errors, or a local
// deadline so those cases get a fresh LIST and WATCH.
type agentInformerWatch struct {
	cancel context.CancelFunc
	done   chan struct{}
	events chan watch.Event
}

func openAgentInformerWatch(ctx context.Context, watchFn cache.WatchFuncWithContext, options metav1.ListOptions, fail func()) (watch.Interface, error) {
	// The server also receives TimeoutSeconds. This deadline bounds a stream
	// whose server stops honoring it, independently of the header deadline.
	timeout := 10 * time.Minute
	var renewAfter time.Time
	if options.TimeoutSeconds != nil && *options.TimeoutSeconds > 0 {
		timeout = time.Duration(*options.TimeoutSeconds) * time.Second
		renewAfter = time.Now().Add(timeout - min(timeout/10, agentWatchRenewalMargin))
	}
	watchCtx, cancel := context.WithTimeout(ctx, timeout+agentWatchConnectTimeout)
	connectTimer := time.AfterFunc(agentWatchConnectTimeout, cancel)
	upstream, err := watchFn(watchCtx, options)
	connected := connectTimer.Stop()
	if err == nil && upstream == nil {
		err = errors.New("kubernetes watch returned no stream")
	}
	if err == nil && !connected {
		err = context.DeadlineExceeded
	}
	if err != nil {
		cancel()
		if upstream != nil {
			upstream.Stop()
		}
		return nil, err
	}
	proxy := &agentInformerWatch{cancel: cancel, done: make(chan struct{}), events: make(chan watch.Event)}
	go proxy.run(watchCtx, upstream, renewAfter, options.ResourceVersion, fail)
	return proxy, nil
}

func (w *agentInformerWatch) Stop() {
	w.cancel()
	<-w.done
}

func (w *agentInformerWatch) ResultChan() <-chan watch.Event { return w.events }

func agentWatchCanResume(version string) bool { return version != "" && version != "0" }

func (w *agentInformerWatch) run(ctx context.Context, upstream watch.Interface, renewAfter time.Time, version string, fail func()) {
	defer close(w.done)
	defer close(w.events)
	defer w.cancel()
	defer upstream.Stop()
	for {
		select {
		case <-ctx.Done():
			fail()
			return
		case event, ok := <-upstream.ResultChan():
			if !ok {
				// client-go does not expose the underlying EOF error on this
				// channel. Use the negotiated server timeout and known RV to
				// tell expected renewal apart from an unexpected close.
				if !agentWatchCanResume(version) || renewAfter.IsZero() || time.Now().Before(renewAfter) || ctx.Err() != nil {
					fail()
				}
				return
			}
			if event.Type == watch.Error {
				fail()
				return
			}
			if event.Type == watch.Bookmark {
				if object, err := meta.Accessor(event.Object); err == nil {
					version = object.GetResourceVersion()
				}
			}
			select {
			case <-ctx.Done():
				fail()
				return
			case w.events <- event:
			}
		}
	}
}
