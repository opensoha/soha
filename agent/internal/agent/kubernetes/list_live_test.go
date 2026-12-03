package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
)

func TestAgentLiveListJoinsSameQueryWithIndependentCancellation(t *testing.T) {
	lists := &agentLiveLists{}
	key := agentListQuery{resource: "Pod", namespace: "team-a", selector: "app=api"}
	started, release := make(chan struct{}, 2), make(chan struct{})
	var calls atomic.Int32
	denied := errors.New("Kubernetes denied LIST")
	list := func(ctx context.Context) (int, error) {
		calls.Add(1)
		started <- struct{}{}
		select {
		case <-release:
			return 0, denied
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	first, cancelFirst := context.WithCancel(ctx)
	defer cancelFirst()
	firstResult, secondResult := make(chan error, 1), make(chan error, 1)
	go func() {
		_, _, err := coalesceAgentList(first, lists, key, time.Second, list)
		firstResult <- err
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("first live LIST did not start")
	}
	go func() {
		_, shared, err := coalesceAgentList(ctx, lists, key, time.Second, list)
		if !shared {
			err = fmt.Errorf("second request did not join the in-flight LIST: %w", err)
		}
		secondResult <- err
	}()
	waitForAgentResourceEvents(t, time.Second, func() bool {
		lists.mu.Lock()
		defer lists.mu.Unlock()
		call := lists.pending[key]
		return call != nil && call.waiters == 2
	})
	cancelFirst()
	if err := <-firstResult; !errors.Is(err, context.Canceled) {
		t.Fatalf("first waiter = %v", err)
	}
	close(release)
	if err := <-secondResult; err != denied {
		t.Fatalf("second waiter = %v, want original Kubernetes error", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("matching requests ran %d LISTs", calls.Load())
	}
	if _, shared, err := coalesceAgentList(ctx, lists, key, time.Second, list); err != denied || shared || calls.Load() != 2 {
		t.Fatalf("later request = %v, shared=%v, LISTs=%d", err, shared, calls.Load())
	}
}

func TestAgentLiveListReleasesAbandonedRequest(t *testing.T) {
	lists := &agentLiveLists{}
	key := agentListQuery{resource: "Pod", namespace: "team-a"}
	started, stopped := make(chan struct{}), make(chan struct{})
	result := make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		_, _, err := coalesceAgentList(ctx, lists, key, time.Second, func(ctx context.Context) (int, error) {
			close(started)
			<-ctx.Done()
			close(stopped)
			return 0, ctx.Err()
		})
		result <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("abandoned LIST never started")
	}
	cancel()
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled request = %v", err)
	}
	select {
	case <-stopped:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("Kubernetes LIST stayed active without a waiter")
	}
	if result, shared, err := coalesceAgentList(context.Background(), lists, key, time.Second, func(context.Context) (int, error) {
		return 42, nil
	}); err != nil || shared || result != 42 {
		t.Fatalf("replacement LIST = %v, shared=%v, err=%v", result, shared, err)
	}
}

func TestAgentLiveListPoolCapsConcurrentListQueries(t *testing.T) {
	lists := &agentLiveLists{}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	started, release := make(chan struct{}, 10), make(chan struct{})
	var active, peak atomic.Int32
	list := func(ctx context.Context) (int, error) {
		current := active.Add(1)
		defer active.Add(-1)
		for previous := peak.Load(); previous < current && !peak.CompareAndSwap(previous, current); previous = peak.Load() {
		}
		started <- struct{}{}
		select {
		case <-release:
			return 1, nil
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
	results := make(chan error, 8)
	var workers sync.WaitGroup
	for i := 0; i < cap(results); i++ {
		workers.Go(func() {
			key := agentListQuery{resource: "Pod", namespace: fmt.Sprintf("team-%d", i/2), selector: fmt.Sprintf("x=%d", i%2)}
			_, _, err := coalesceAgentList(ctx, lists, key, 3*time.Second, list)
			results <- err
		})
	}
	waitForAgentResourceEvents(t, time.Second, func() bool {
		lists.mu.Lock()
		defer lists.mu.Unlock()
		return len(lists.pending) == cap(results) && len(started) == agentMaxConcurrentLists && active.Load() == agentMaxConcurrentLists
	})
	if len(started) != agentMaxConcurrentLists {
		t.Fatalf("started LISTs while blocked = %d", len(started))
	}
	close(release)
	workers.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatal(err)
		}
	}
	if peak.Load() != agentMaxConcurrentLists || len(started) != 8 {
		t.Fatalf("peak LIST concurrency = %d, total LISTs = %d", peak.Load(), len(started))
	}
}

func TestAgentLiveListFallbackWhileInformerListPoolIsFull(t *testing.T) {
	started := make(chan struct{}, agentMaxConcurrentLists+1)
	informerClient, err := kubernetes.NewForConfig(&rest.Config{
		Host: "https://kubernetes.invalid",
		QPS:  -1,
		Transport: discoveryTestRoundTripper(func(req *http.Request) (*http.Response, error) {
			ctx := req.Context()
			select {
			case started <- struct{}{}:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			<-ctx.Done()
			return nil, ctx.Err()
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "api", Namespace: "team-a"}}
	client := &Client{typed: fake.NewClientset(pod), resourceEvents: newResourceEventStream("cluster-a", informerClient)}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer func() {
		cancel()
		waitForAgentResourceEvents(t, 3*time.Second, client.resourceEvents.stopped.Load)
	}()
	client.StartResourceEvents(ctx)
	for range agentMaxConcurrentLists {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("informer LIST pool did not fill")
		}
	}
	queryCtx, cancelQuery := context.WithTimeout(ctx, time.Second)
	defer cancelQuery()
	if items, err := client.ListPods(queryCtx, "team-a"); err != nil || len(items) != 1 || items[0].Name != "api" {
		t.Fatalf("foreground fallback = %#v, %v", items, err)
	}
	select {
	case <-started:
		t.Fatal("informer LIST started after its pool was full")
	case <-time.After(25 * time.Millisecond):
	}
}
