package informer

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/labels"
	appslisters "k8s.io/client-go/listers/apps/v1"
	corelisters "k8s.io/client-go/listers/core/v1"
	networkinglisters "k8s.io/client-go/listers/networking/v1"
	"k8s.io/client-go/tools/cache"

	domaincluster "github.com/opensoha/soha/internal/domain/cluster"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	k8sinfra "github.com/opensoha/soha/internal/infrastructure/kubernetes"
	"github.com/opensoha/soha/internal/platform/redaction"
)

var ErrCacheNotReady = errors.New("informer cache not ready")

const (
	resourceNamespaces      = "namespaces"
	resourceNodes           = "nodes"
	resourcePods            = "pods"
	resourceServices        = "services"
	resourceEvents          = "events"
	resourceDeployments     = "deployments"
	resourceStatefulSets    = "statefulsets"
	resourceIngresses       = "ingresses"
	resourceDaemonSets      = "daemonsets"
	resourceReplicaSets     = "replicasets"
	resourceJobs            = "jobs"
	resourceCronJobs        = "cronjobs"
	resourceEndpointSlices  = "endpointslices"
	resourceNetworkPolicies = "networkpolicies"
)

var informerResources = []string{
	resourceNamespaces, resourceNodes, resourcePods, resourceServices,
	resourceEvents, resourceDeployments, resourceStatefulSets, resourceIngresses,
	resourceDaemonSets, resourceReplicaSets, resourceJobs, resourceCronJobs,
	resourceEndpointSlices, resourceNetworkPolicies,
}

const resourceEventBuffer = 64

type resourceSubscription struct {
	id        uint64
	namespace string
	kinds     map[string]struct{}
	events    chan domainresource.ResourceStreamEvent
	sendMu    sync.Mutex
	closeOnce sync.Once
}

type bundleManager interface {
	ClusterIDs() []string
	Bundle(context.Context, string) (*k8sinfra.Bundle, error)
}

type resourceState struct {
	mu             sync.RWMutex
	ready          bool
	status         string
	message        string
	lastTransition time.Time
}

func newResourceState() *resourceState {
	return &resourceState{status: "warming", lastTransition: time.Now().UTC()}
}

func (s *resourceState) transition(status, message string, ready bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status != status || s.message != message || s.ready != ready {
		s.lastTransition = time.Now().UTC()
	}
	s.status = status
	s.message = message
	s.ready = ready
}

func (s *resourceState) diagnostic(resource string) domaincluster.CacheResourceDiagnostic {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return domaincluster.CacheResourceDiagnostic{
		Resource: resource, Status: s.status, Ready: s.ready,
		Message: s.message, LastTransition: s.lastTransition,
	}
}

type clusterCache struct {
	bundle    *k8sinfra.Bundle
	stopCh    chan struct{}
	stopOnce  sync.Once
	context   context.Context
	cancel    context.CancelFunc
	resources map[string]*resourceState

	mu                sync.RWMutex
	generations       map[string]*kindGeneration
	namespaceLister   corelisters.NamespaceLister
	nodeLister        corelisters.NodeLister
	podIndexer        cache.Indexer
	serviceLister     corelisters.ServiceLister
	eventLister       corelisters.EventLister
	deployLister      appslisters.DeploymentLister
	statefulSetLister appslisters.StatefulSetLister
	ingressLister     networkinglisters.IngressLister
}

func newClusterCache(bundle *k8sinfra.Bundle) *clusterCache {
	ctx, cancel := context.WithCancel(context.Background())
	return &clusterCache{
		bundle: bundle, stopCh: make(chan struct{}), context: ctx, cancel: cancel,
		resources: newResourceStates(), generations: map[string]*kindGeneration{},
	}
}

func (c *clusterCache) stop() {
	c.stopOnce.Do(func() {
		close(c.stopCh)
		if c.cancel != nil {
			c.cancel()
		}
	})
}

func (c *clusterCache) stopped() bool {
	select {
	case <-c.stopCh:
		return true
	default:
		return false
	}
}

type Service struct {
	manager            bundleManager
	caches             map[string]*clusterCache
	registrationErrors map[string]domaincluster.CacheDiagnostic
	subscribers        map[string]map[uint64]*resourceSubscription
	nextSubscriberID   uint64
	mu                 sync.RWMutex
}

func New(manager bundleManager) *Service {
	return &Service{
		manager: manager, caches: map[string]*clusterCache{},
		registrationErrors: map[string]domaincluster.CacheDiagnostic{},
		subscribers:        map[string]map[uint64]*resourceSubscription{},
	}
}

func (s *Service) Start(ctx context.Context) error {
	for _, clusterID := range s.manager.ClusterIDs() {
		if err := s.RegisterCluster(ctx, clusterID); err != nil {
			continue
		}
	}
	return nil
}

func (s *Service) RegisterCluster(ctx context.Context, clusterID string) error {
	bundle, err := s.manager.Bundle(ctx, clusterID)
	if err != nil {
		s.UnregisterCluster(clusterID)
		s.recordRegistrationError(clusterID, err)
		return err
	}
	s.mu.RLock()
	current := s.caches[clusterID]
	s.mu.RUnlock()
	if current != nil && current.bundle == bundle {
		return nil
	}
	entry := newClusterCache(bundle)

	s.mu.Lock()
	if current := s.caches[clusterID]; current != nil {
		if current.bundle == bundle {
			s.mu.Unlock()
			entry.stop()
			return nil
		}
		current.stop()
		s.closeClusterSubscriptionsLocked(clusterID)
	}
	s.caches[clusterID] = entry
	delete(s.registrationErrors, clusterID)
	s.mu.Unlock()

	for _, spec := range clusterKindSpecs() {
		spec := spec
		go s.runKind(entry, clusterID, spec)
	}
	return nil
}

func newResourceStates() map[string]*resourceState {
	states := make(map[string]*resourceState, len(informerResources))
	for _, resource := range informerResources {
		states[resource] = newResourceState()
	}
	return states
}

func (s *Service) UnregisterCluster(clusterID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if entry, ok := s.caches[clusterID]; ok {
		entry.stop()
		delete(s.caches, clusterID)
	}
	delete(s.registrationErrors, clusterID)
	s.closeClusterSubscriptionsLocked(clusterID)
}

func (s *Service) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for clusterID, entry := range s.caches {
		entry.stop()
		delete(s.caches, clusterID)
	}
	for clusterID := range s.subscribers {
		s.closeClusterSubscriptionsLocked(clusterID)
	}
}

func (s *Service) Ready(clusterID string) bool {
	entry, ok := s.entry(clusterID)
	if !ok {
		return false
	}
	for _, resource := range informerResources {
		if !entry.resources[resource].diagnostic(resource).Ready {
			return false
		}
	}
	return true
}

func (s *Service) Status(clusterID string) domaincluster.CacheDiagnostic {
	entry, ok := s.entry(clusterID)
	if !ok {
		s.mu.RLock()
		status, failed := s.registrationErrors[clusterID]
		s.mu.RUnlock()
		if failed {
			return status
		}
		return domaincluster.CacheDiagnostic{Status: "disabled", Message: "informer cache is not registered"}
	}
	return entry.status()
}

func (entry *clusterCache) status() domaincluster.CacheDiagnostic {
	resources := make([]domaincluster.CacheResourceDiagnostic, 0, len(informerResources))
	readyCount := 0
	degraded := false
	for _, resource := range informerResources {
		diagnostic := entry.resources[resource].diagnostic(resource)
		resources = append(resources, diagnostic)
		if diagnostic.Ready {
			readyCount++
		}
		if diagnostic.Status == "degraded" || diagnostic.Status == "error" {
			degraded = true
		}
	}
	status := "warming"
	if readyCount == len(resources) && !degraded {
		status = "ready"
	} else if readyCount > 0 || degraded {
		status = "partial"
	}
	return domaincluster.CacheDiagnostic{Status: status, Ready: readyCount == len(resources), Resources: resources}
}

func (s *Service) recordRegistrationError(clusterID string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.registrationErrors[clusterID] = domaincluster.CacheDiagnostic{Status: "error", Message: redaction.Text(err.Error())}
}

func (entry *clusterCache) resourceReady(resource string) bool {
	if entry.stopped() {
		return false
	}
	diagnostic := entry.resources[resource].diagnostic(resource)
	return diagnostic.Ready && diagnostic.Status != "degraded" && diagnostic.Status != "error"
}

func (s *Service) Subscribe(clusterID, namespace string, kinds []string) (<-chan domainresource.ResourceStreamEvent, func(), error) {
	filter := make(map[string]struct{}, len(kinds))
	for _, kind := range kinds {
		if normalized := strings.ToLower(strings.TrimSpace(kind)); normalized != "" {
			filter[normalized] = struct{}{}
		}
	}
	s.mu.Lock()
	entry, ok := s.caches[clusterID]
	if !ok || entry.stopped() {
		s.mu.Unlock()
		return nil, nil, ErrCacheNotReady
	}
	s.nextSubscriberID++
	subscription := &resourceSubscription{
		id: s.nextSubscriberID, namespace: strings.TrimSpace(namespace), kinds: filter,
		events: make(chan domainresource.ResourceStreamEvent, resourceEventBuffer),
	}
	if s.subscribers[clusterID] == nil {
		s.subscribers[clusterID] = map[uint64]*resourceSubscription{}
	}
	s.subscribers[clusterID][subscription.id] = subscription
	cacheStatus := entry.subscriptionCacheStatus(subscription)
	subscription.events <- domainresource.ResourceStreamEvent{
		Type: "status", ClusterID: clusterID, ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
		Source: "informer", CacheStatus: cacheStatus, ResyncRequired: cacheStatus == "degraded",
	}
	s.mu.Unlock()
	cancel := func() {
		s.mu.Lock()
		if current := s.subscribers[clusterID][subscription.id]; current == subscription {
			delete(s.subscribers[clusterID], subscription.id)
			if len(s.subscribers[clusterID]) == 0 {
				delete(s.subscribers, clusterID)
			}
		}
		subscription.close()
		s.mu.Unlock()
	}
	return subscription.events, cancel, nil
}

func (s *Service) closeClusterSubscriptionsLocked(clusterID string) {
	for _, subscription := range s.subscribers[clusterID] {
		subscription.close()
	}
	delete(s.subscribers, clusterID)
}

func (s *resourceSubscription) close() {
	s.closeOnce.Do(func() { close(s.events) })
}

func (entry *clusterCache) subscriptionCacheStatus(subscription *resourceSubscription) string {
	status := "live"
	matched := false
	for _, spec := range clusterKindSpecs() {
		if !subscription.matchesKind(spec.kind) {
			continue
		}
		matched = true
		state := entry.resources[spec.resource].diagnostic(spec.resource)
		if state.Status == "degraded" || state.Status == "error" {
			return "degraded"
		}
		if !state.Ready {
			status = "warming"
		}
	}
	if !matched {
		return resourceStreamCacheStatus(entry.status())
	}
	return status
}

func resourceStreamCacheStatus(diagnostic domaincluster.CacheDiagnostic) string {
	if diagnostic.Status == "ready" && diagnostic.Ready {
		return "live"
	}
	for _, resource := range diagnostic.Resources {
		if resource.Status == "degraded" || resource.Status == "error" {
			return "degraded"
		}
	}
	if diagnostic.Status == "error" {
		return "degraded"
	}
	return "warming"
}

func informerObjectEvent(clusterID, apiVersion, kind string, namespaced bool, eventType string, obj any) (domainresource.ResourceStreamEvent, bool) {
	accessor, err := meta.Accessor(obj)
	if err != nil {
		return domainresource.ResourceStreamEvent{}, false
	}
	scopeMode := domainresource.ResourceScopeModeCluster
	if namespaced {
		scopeMode = domainresource.ResourceScopeModeNamespace
	}
	resource := &domainresource.ResourceRef{
		ClusterID: clusterID, APIVersion: apiVersion, Kind: kind, Name: accessor.GetName(),
		Namespace: accessor.GetNamespace(), ScopeMode: scopeMode, UID: string(accessor.GetUID()),
	}
	return domainresource.ResourceStreamEvent{
		Type: eventType, ClusterID: clusterID, ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
		Source: "informer", Resource: resource, ResourceVersion: accessor.GetResourceVersion(), CacheStatus: "live",
	}, true
}

func deletedObject(obj any) any {
	if tombstone, ok := obj.(cache.DeletedFinalStateUnknown); ok {
		return tombstone.Obj
	}
	return obj
}

func (s *Service) publish(event domainresource.ResourceStreamEvent) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	s.publishLocked(event)
}

func (s *Service) publishFromEntry(entry *clusterCache, event domainresource.ResourceStreamEvent) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.caches[event.ClusterID] != entry {
		return
	}
	s.publishLocked(event)
}

func (s *Service) publishLocked(event domainresource.ResourceStreamEvent) {
	s.publishKindLocked(event, "")
}

func (s *Service) publishKindLocked(event domainresource.ResourceStreamEvent, kind string) {
	for _, subscriber := range s.subscribers[event.ClusterID] {
		if subscriber.matches(event, kind) {
			subscriber.send(event)
		}
	}
}

func (s *resourceSubscription) send(event domainresource.ResourceStreamEvent) {
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	select {
	case s.events <- event:
		return
	default:
	}
	// Drop pending increments before queuing the reset. Subsequent publishers
	// must enqueue behind it, and closing is serialized by the Service lock.
drain:
	for {
		select {
		case <-s.events:
		default:
			break drain
		}
	}
	s.events <- domainresource.ResourceStreamEvent{
		Type: "reset", ClusterID: event.ClusterID, ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
		Source: event.Source, CacheStatus: "degraded", Message: "resource event buffer overflow", ResyncRequired: true,
	}
}

func (s *resourceSubscription) matches(event domainresource.ResourceStreamEvent, kind string) bool {
	if event.Resource != nil {
		if s.namespace != "" && event.Resource.Namespace != "" && event.Resource.Namespace != s.namespace {
			return false
		}
		kind = event.Resource.Kind
	}
	return s.matchesKind(kind)
}

func (s *resourceSubscription) matchesKind(kind string) bool {
	if kind == "" || len(s.kinds) == 0 {
		return true
	}
	_, ok := s.kinds[strings.ToLower(kind)]
	return ok
}

// ListNamespaces returns shallow snapshots for read-only mapping.
func (s *Service) ListNamespaces(clusterID string) ([]corev1.Namespace, error) {
	entry, ok := s.entry(clusterID)
	if !ok {
		return nil, ErrCacheNotReady
	}
	lister, ready := kindLister(entry, resourceNamespaces, func() corelisters.NamespaceLister { return entry.namespaceLister })
	if !ready {
		return nil, ErrCacheNotReady
	}
	items, err := lister.List(labels.Everything())
	if err != nil {
		return nil, fmt.Errorf("list namespaces from cache: %w", err)
	}
	out := make([]corev1.Namespace, 0, len(items))
	for _, item := range items {
		out = append(out, *item)
	}
	return out, nil
}

func (s *Service) ListNodes(clusterID string) ([]corev1.Node, error) {
	entry, ok := s.entry(clusterID)
	if !ok {
		return nil, ErrCacheNotReady
	}
	lister, ready := kindLister(entry, resourceNodes, func() corelisters.NodeLister { return entry.nodeLister })
	if !ready {
		return nil, ErrCacheNotReady
	}
	items, err := lister.List(labels.Everything())
	if err != nil {
		return nil, fmt.Errorf("list nodes from cache: %w", err)
	}
	out := make([]corev1.Node, 0, len(items))
	for _, item := range items {
		out = append(out, *item.DeepCopy())
	}
	return out, nil
}

func (s *Service) ListServices(clusterID, namespace string) ([]corev1.Service, error) {
	entry, ok := s.entry(clusterID)
	if !ok {
		return nil, ErrCacheNotReady
	}
	lister, ready := kindLister(entry, resourceServices, func() corelisters.ServiceLister { return entry.serviceLister })
	if !ready {
		return nil, ErrCacheNotReady
	}
	var (
		items []*corev1.Service
		err   error
	)
	if namespace == "" {
		items, err = lister.List(labels.Everything())
	} else {
		items, err = lister.Services(namespace).List(labels.Everything())
	}
	if err != nil {
		return nil, fmt.Errorf("list services from cache: %w", err)
	}
	out := make([]corev1.Service, 0, len(items))
	for _, item := range items {
		out = append(out, *item)
	}
	return out, nil
}

func (s *Service) ListDeployments(clusterID, namespace string) ([]appsv1.Deployment, error) {
	entry, ok := s.entry(clusterID)
	if !ok {
		return nil, ErrCacheNotReady
	}
	lister, ready := kindLister(entry, resourceDeployments, func() appslisters.DeploymentLister { return entry.deployLister })
	if !ready {
		return nil, ErrCacheNotReady
	}
	var (
		items []*appsv1.Deployment
		err   error
	)
	if namespace == "" {
		items, err = lister.List(labels.Everything())
	} else {
		items, err = lister.Deployments(namespace).List(labels.Everything())
	}
	if err != nil {
		return nil, fmt.Errorf("list deployments from cache: %w", err)
	}
	out := make([]appsv1.Deployment, 0, len(items))
	for _, item := range items {
		out = append(out, *item)
	}
	return out, nil
}

func (s *Service) ListStatefulSets(clusterID, namespace string) ([]appsv1.StatefulSet, error) {
	entry, ok := s.entry(clusterID)
	if !ok {
		return nil, ErrCacheNotReady
	}
	lister, ready := kindLister(entry, resourceStatefulSets, func() appslisters.StatefulSetLister { return entry.statefulSetLister })
	if !ready {
		return nil, ErrCacheNotReady
	}
	var (
		items []*appsv1.StatefulSet
		err   error
	)
	if namespace == "" {
		items, err = lister.List(labels.Everything())
	} else {
		items, err = lister.StatefulSets(namespace).List(labels.Everything())
	}
	if err != nil {
		return nil, fmt.Errorf("list statefulsets from cache: %w", err)
	}
	out := make([]appsv1.StatefulSet, 0, len(items))
	for _, item := range items {
		out = append(out, *item)
	}
	return out, nil
}

func (s *Service) ListIngresses(clusterID, namespace string) ([]networkingv1.Ingress, error) {
	entry, ok := s.entry(clusterID)
	if !ok {
		return nil, ErrCacheNotReady
	}
	lister, ready := kindLister(entry, resourceIngresses, func() networkinglisters.IngressLister { return entry.ingressLister })
	if !ready {
		return nil, ErrCacheNotReady
	}
	var (
		items []*networkingv1.Ingress
		err   error
	)
	if namespace == "" {
		items, err = lister.List(labels.Everything())
	} else {
		items, err = lister.Ingresses(namespace).List(labels.Everything())
	}
	if err != nil {
		return nil, fmt.Errorf("list ingresses from cache: %w", err)
	}
	out := make([]networkingv1.Ingress, 0, len(items))
	for _, item := range items {
		out = append(out, *item)
	}
	return out, nil
}

func (s *Service) ListEvents(clusterID, namespace string) ([]corev1.Event, error) {
	entry, ok := s.entry(clusterID)
	if !ok {
		return nil, ErrCacheNotReady
	}
	lister, ready := kindLister(entry, resourceEvents, func() corelisters.EventLister { return entry.eventLister })
	if !ready {
		return nil, ErrCacheNotReady
	}
	var (
		items []*corev1.Event
		err   error
	)
	if namespace == "" {
		items, err = lister.List(labels.Everything())
	} else {
		items, err = lister.Events(namespace).List(labels.Everything())
	}
	if err != nil {
		return nil, fmt.Errorf("list events from cache: %w", err)
	}
	out := make([]corev1.Event, 0, len(items))
	for _, item := range items {
		out = append(out, *item)
	}
	return out, nil
}

func (s *Service) entry(clusterID string) (*clusterCache, bool) {
	s.mu.RLock()
	entry, ok := s.caches[clusterID]
	s.mu.RUnlock()
	if !ok {
		return nil, false
	}
	// A cache is tied to the exact client generation, including changes made on
	// another Core replica. Never serve it while the database is unavailable.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	bundle, err := s.manager.Bundle(ctx, clusterID)
	if err == nil && bundle == entry.bundle {
		return entry, true
	}
	s.mu.Lock()
	if s.caches[clusterID] == entry {
		entry.stop()
		delete(s.caches, clusterID)
		s.closeClusterSubscriptionsLocked(clusterID)
	}
	s.mu.Unlock()
	return nil, false
}

func kindLister[T any](entry *clusterCache, resource string, lister func() T) (T, bool) {
	entry.mu.RLock()
	defer entry.mu.RUnlock()
	return lister(), entry.resourceReady(resource)
}
