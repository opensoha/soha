package kubernetes

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	domainresource "github.com/opensoha/soha/agent/internal/domain/resource"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"
)

func TestResourceEventStreamPublishesFilteredPodEvents(t *testing.T) {
	client := fake.NewClientset()
	stream := newResourceEventStream("cluster-a", client)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stream.Start(ctx)
	waitForAgentResourceEvents(t, 3*time.Second, stream.Ready)
	events, unsubscribe := stream.Subscribe("team-a", []string{"Pod"})
	defer unsubscribe()
	if _, err := client.CoreV1().Pods("team-a").Create(ctx, &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "api", Namespace: "team-a"}}, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create pod: %v", err)
	}
	select {
	case event := <-events:
		if event.Type != "added" || event.Resource == nil || event.Resource.Name != "api" || event.Resource.Kind != "Pod" {
			t.Fatalf("event = %#v", event)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for pod event")
	}
}

func TestResourceEventStreamReportsFirstEmptySyncToInterestedSubscriber(t *testing.T) {
	typed := fake.NewClientset()
	var allowServiceLists atomic.Bool
	typed.PrependReactor("list", "services", func(clienttesting.Action) (bool, runtime.Object, error) {
		if allowServiceLists.Load() {
			return false, nil, nil
		}
		return true, nil, errors.New("Service list not available")
	})
	watches := make(chan *watch.RaceFreeFakeWatcher, 2)
	typed.PrependWatchReactor("pods", func(clienttesting.Action) (bool, watch.Interface, error) {
		watcher := watch.NewRaceFreeFake()
		watches <- watcher
		return true, watcher, nil
	})
	client := newAgentCacheTestClient(typed)
	stream := client.resourceEvents
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	podEvents, unsubscribePods := stream.Subscribe("team-a", []string{"Pod"})
	defer unsubscribePods()
	bothEvents, unsubscribeBoth := stream.Subscribe("team-a", []string{"Pod", "Service"})
	defer unsubscribeBoth()

	if client.ResourceEventsReadyFor([]string{"Pod"}) {
		t.Fatal("Pod subscriber started live before LIST and WATCH")
	}
	client.StartResourceEvents(ctx)
	readAgentStreamEvent(t, podEvents, "reset", "live")
	readAgentStreamEvent(t, bothEvents, "error", "degraded")
	if !client.ResourceEventsReadyFor([]string{"pod"}) || client.ResourceEventsReadyFor([]string{"Pod", "Service"}) {
		t.Fatal("subscriber readiness did not reflect its requested kinds")
	}
	firstWatch := readAgentWatch(t, watches)
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "api", Namespace: "team-a"}}
	firstWatch.Add(pod)
	readAgentStreamEvent(t, podEvents, "added", "live")
	firstWatch.Stop()
	readAgentStreamEvent(t, podEvents, "error", "degraded")
	readAgentStreamEvent(t, bothEvents, "error", "degraded")
	replacement := readAgentWatch(t, watches)
	readAgentStreamEvent(t, podEvents, "reset", "live")
	stream.mu.Lock()
	pending := len(bothEvents)
	stream.mu.Unlock()
	if pending != 0 {
		t.Fatalf("combined subscription received an event while Service was unavailable: %#v", <-bothEvents)
	}

	allowServiceLists.Store(true)
	readAgentStreamEvent(t, bothEvents, "reset", "live")
	replacement.Add(pod)
	readAgentStreamEvent(t, bothEvents, "added", "live")
}

func waitForAgentResourceEvents(t *testing.T, timeout time.Duration, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition was not met before timeout")
}

func TestResourceEventBufferSendsResetBeforeNewEvents(t *testing.T) {
	stream := newAgentCacheTestClient(fake.NewClientset()).resourceEvents
	stream.Start(t.Context())
	waitForAgentResourceEvents(t, 3*time.Second, stream.Ready)
	events, unsubscribe := stream.Subscribe("team-a", []string{"Pod"})
	defer unsubscribe()
	stream.mu.Lock()
	for i := 0; i <= agentResourceEventBuffer; i++ {
		stream.publishLocked("Pod", stream.resourceEvent("added", "live", "", false))
	}
	stream.publishLocked("Pod", stream.resourceEvent("modified", "live", "", false))
	stream.mu.Unlock()
	readAgentStreamEvent(t, events, "reset", "degraded")
	readAgentStreamEvent(t, events, "modified", "live")
}

func readAgentStreamEvent(t *testing.T, events <-chan domainresource.ResourceStreamEvent, eventType, status string) domainresource.ResourceStreamEvent {
	t.Helper()
	select {
	case got := <-events:
		requiresResync := eventType == "error" || eventType == "reset"
		if got.Type != eventType || got.CacheStatus != status || got.ResyncRequired != requiresResync || (requiresResync && got.Message == "") {
			t.Fatalf("event = %#v, want %s (%s), resync=%v", got, eventType, status, requiresResync)
		}
		return got
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for %s (%s) event", eventType, status)
		return domainresource.ResourceStreamEvent{}
	}
}
