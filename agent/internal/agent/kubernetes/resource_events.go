package kubernetes

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	domainresource "github.com/opensoha/soha/agent/internal/domain/resource"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/client-go/tools/cache"
)

const agentResourceEventBuffer = 64

type agentResourceSubscription struct {
	id        uint64
	namespace string
	kinds     map[string]struct{}
	events    chan domainresource.ResourceStreamEvent
}

type resourceEventStream struct {
	clusterID   string
	informers   map[string]*agentEventInformer
	subscribers map[uint64]*agentResourceSubscription
	nextID      uint64
	mu          sync.Mutex
	startOnce   sync.Once
	stopped     atomic.Bool
}

func (s *resourceEventStream) Start(ctx context.Context) {
	s.startOnce.Do(func() {
		go func() {
			var workers sync.WaitGroup
			for _, spec := range s.informers {
				workers.Go(func() { s.runInformer(ctx, spec) })
			}
			workers.Wait()
			s.mu.Lock()
			defer s.mu.Unlock()
			s.stopped.Store(true)
			for _, subscription := range s.subscribers {
				close(subscription.events)
			}
			clear(s.subscribers)
		}()
	})
}

func (s *resourceEventStream) Ready() bool { return s.readyFor(nil) }

func (s *resourceEventStream) readyFor(kinds map[string]struct{}) bool {
	if s == nil || s.stopped.Load() {
		return false
	}
	for _, spec := range s.informers {
		if !configurationCacheKind(spec.kind) && agentResourceKindMatches(kinds, spec.kind) && spec.readyGeneration() == nil {
			return false
		}
	}
	return true
}

func agentResourceEventKindFilter(kinds []string) map[string]struct{} {
	filter := make(map[string]struct{}, len(kinds))
	for _, kind := range kinds {
		if normalized := strings.ToLower(strings.TrimSpace(kind)); normalized != "" {
			filter[normalized] = struct{}{}
		}
	}
	return filter
}

func (s *resourceEventStream) Subscribe(namespace string, kinds []string) (<-chan domainresource.ResourceStreamEvent, func()) {
	filter := agentResourceEventKindFilter(kinds)
	s.mu.Lock()
	s.nextID++
	subscription := &agentResourceSubscription{id: s.nextID, namespace: strings.TrimSpace(namespace), kinds: filter, events: make(chan domainresource.ResourceStreamEvent, agentResourceEventBuffer)}
	if s.stopped.Load() {
		close(subscription.events)
	} else {
		s.subscribers[subscription.id] = subscription
	}
	s.mu.Unlock()
	var once sync.Once
	return subscription.events, func() {
		once.Do(func() {
			s.mu.Lock()
			if _, exists := s.subscribers[subscription.id]; exists {
				delete(s.subscribers, subscription.id)
				close(subscription.events)
			}
			s.mu.Unlock()
		})
	}
}

func (s *resourceEventStream) publishObject(spec *agentEventInformer, generation *agentInformerGeneration, eventType string, obj any) {
	accessor, err := meta.Accessor(obj)
	if err != nil {
		return
	}
	// Non-initial events that arrived during startup belong after the reset.
	select {
	case <-generation.ctx.Done():
		return
	case <-generation.ready:
	}
	scope := domainresource.ResourceScopeModeCluster
	if spec.namespaced {
		scope = domainresource.ResourceScopeModeNamespace
	}
	resource := &domainresource.ResourceRef{ClusterID: s.clusterID, APIVersion: spec.apiVersion, Kind: spec.kind, Name: accessor.GetName(), Namespace: accessor.GetNamespace(), ScopeMode: scope, UID: string(accessor.GetUID())}
	s.mu.Lock()
	defer s.mu.Unlock()
	if spec.readyGeneration() != generation {
		return
	}
	event := s.resourceEvent(eventType, "live", "", false)
	event.Resource, event.ResourceVersion = resource, accessor.GetResourceVersion()
	s.publishLocked(spec.kind, event)
}

func (s *resourceEventStream) resourceEvent(eventType, status, message string, resync bool) domainresource.ResourceStreamEvent {
	return domainresource.ResourceStreamEvent{
		Type: eventType, ClusterID: s.clusterID, ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
		Source: "agent-informer", CacheStatus: status, Message: message, ResyncRequired: resync,
	}
}

// Called under mu so reset/recovery and data events are ordered for each subscriber.
func (s *resourceEventStream) publishLocked(kind string, event domainresource.ResourceStreamEvent) {
	for _, subscription := range s.subscribers {
		if !subscription.matches(kind, event) || (event.CacheStatus == "live" && !s.readyFor(subscription.kinds)) {
			continue
		}
		s.sendLocked(subscription, event)
	}
}

func (s *resourceEventStream) sendLocked(subscription *agentResourceSubscription, event domainresource.ResourceStreamEvent) {
	select {
	case subscription.events <- event:
	default:
		subscription.reset(s.resourceEvent("reset", "degraded", "resource event buffer overflow", true))
	}
}

func (s *agentResourceSubscription) reset(event domainresource.ResourceStreamEvent) {
	for {
		select {
		case <-s.events:
		default:
			s.events <- event
			return
		}
	}
}

func (s *agentResourceSubscription) matches(kind string, event domainresource.ResourceStreamEvent) bool {
	if event.Resource != nil && s.namespace != "" && event.Resource.Namespace != "" && event.Resource.Namespace != s.namespace {
		return false
	}
	return agentResourceKindMatches(s.kinds, kind)
}

func agentResourceKindMatches(kinds map[string]struct{}, kind string) bool {
	if len(kinds) == 0 {
		return true
	}
	_, ok := kinds[strings.ToLower(kind)]
	return ok
}

func agentDeletedObject(obj any) any {
	switch tombstone := obj.(type) {
	case cache.DeletedFinalStateUnknown:
		return tombstone.Obj
	case *cache.DeletedFinalStateUnknown:
		return tombstone.Obj
	default:
		return obj
	}
}

func (c *Client) StartResourceEvents(ctx context.Context) {
	if c != nil && c.resourceEvents != nil {
		c.resourceEvents.Start(ctx)
	}
}

func (c *Client) SubscribeResourceEvents(namespace string, kinds []string) (<-chan domainresource.ResourceStreamEvent, func(), error) {
	if c == nil || c.resourceEvents == nil {
		return nil, nil, fmt.Errorf("resource event stream is unavailable")
	}
	events, cancel := c.resourceEvents.Subscribe(namespace, kinds)
	return events, cancel, nil
}

func (c *Client) ResourceEventsReady() bool {
	return c != nil && c.resourceEvents != nil && c.resourceEvents.Ready()
}

func (c *Client) ResourceEventsReadyFor(kinds []string) bool {
	return c != nil && c.resourceEvents.readyFor(agentResourceEventKindFilter(kinds))
}
