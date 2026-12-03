package resourcebackend

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	k8sinfra "github.com/opensoha/soha/internal/infrastructure/kubernetes"
)

func TestLiveListCoalescingKeepsAnotherCallerAfterCancellation(t *testing.T) {
	direct := &Direct{}
	bundle := &k8sinfra.Bundle{}
	key := liveListKey{resource: "pods", namespace: "team-a", selector: "app=api"}
	started, release := make(chan struct{}), make(chan struct{})
	firstCtx, cancelFirst := context.WithCancel(t.Context())
	defer cancelFirst()
	var calls atomic.Int32
	query := func(ctx context.Context) ([]string, error) {
		if calls.Add(1) == 1 {
			close(started)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-release:
			return []string{"api"}, nil
		}
	}
	first := make(chan error, 1)
	go func() {
		_, err := shareLiveList(firstCtx, direct, "cluster", bundle, key, query)
		first <- err
	}()
	waitLiveTestValue(t, started)
	second := make(chan error, 1)
	go func() {
		items, err := shareLiveList(t.Context(), direct, "cluster", bundle, key, query)
		if err == nil && (len(items) != 1 || items[0] != "api") {
			err = fmt.Errorf("unexpected shared result: %v", items)
		}
		second <- err
	}()
	waitForLiveCondition(t, func() bool {
		direct.liveLists.mu.Lock()
		defer direct.liveLists.mu.Unlock()
		generation := direct.liveLists.active["cluster"].generations[bundle]
		return generation != nil && generation.flights[key].waiters == 2
	})
	cancelFirst()
	if err := waitLiveTestValue(t, first); !errors.Is(err, context.Canceled) {
		t.Fatalf("first call = %v", err)
	}
	close(release)
	if err := waitLiveTestValue(t, second); err != nil || calls.Load() != 1 {
		t.Fatalf("joined call = %v with %d Kubernetes LISTs", err, calls.Load())
	}
}

func TestLiveListCapsConcurrentQueriesAcrossConnectionRotation(t *testing.T) {
	direct := &Direct{}
	first, replacement := &k8sinfra.Bundle{}, &k8sinfra.Bundle{}
	start := make(chan string, 8)
	release := make(chan struct{})
	results := make(chan error, 7)
	run := func(clusterID, identity string, bundle *k8sinfra.Bundle, resource, namespace string) {
		go func() {
			items, err := shareLiveList(t.Context(), direct, clusterID, bundle, liveListKey{resource: resource, namespace: namespace}, func(ctx context.Context) ([]string, error) {
				start <- identity
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-release:
					return []string{identity}, nil
				}
			})
			if err == nil && (len(items) != 1 || items[0] != identity) {
				err = fmt.Errorf("query for %s returned a different connection result: %v", identity, items)
			}
			results <- err
		}()
	}
	run("cluster", "old/team-a", first, "pods", "team-a")
	run("cluster", "old/team-b", first, "pods", "team-b")
	run("cluster", "old/events", first, "events", "")
	run("cluster", "old/deployments", first, "deployments", "")
	for range liveListConcurrency {
		waitLiveTestValue(t, start)
	}
	run("cluster", "old/ingresses", first, "ingresses", "")
	run("cluster", "replacement/team-a", replacement, "pods", "team-a")
	waitForLiveCondition(t, func() bool {
		direct.liveLists.mu.Lock()
		defer direct.liveLists.mu.Unlock()
		cluster := direct.liveLists.active["cluster"]
		return len(cluster.generations[first].flights) == 5 && cluster.generations[replacement] != nil
	})
	run("other", "independent/team-a", first, "pods", "team-a")
	if got := waitLiveTestValue(t, start); got != "independent/team-a" {
		t.Fatalf("same cluster started a fifth query while four slots were occupied: %s", got)
	}
	select {
	case got := <-start:
		t.Fatalf("same cluster oversubscribed before release: %s", got)
	default:
	}
	close(release)
	resumed := map[string]bool{}
	for range 2 {
		resumed[waitLiveTestValue(t, start)] = true
	}
	if !resumed["old/ingresses"] || !resumed["replacement/team-a"] {
		t.Fatalf("queued queries did not resume separately: %v", resumed)
	}
	for range 7 {
		if err := waitLiveTestValue(t, results); err != nil {
			t.Fatal(err)
		}
	}
	waitForLiveCondition(t, func() bool {
		direct.liveLists.mu.Lock()
		defer direct.liveLists.mu.Unlock()
		return len(direct.liveLists.active) == 0
	})
}

func TestLiveListCancelsUpstreamAfterLastCallerLeaves(t *testing.T) {
	direct := &Direct{}
	bundle := &k8sinfra.Bundle{}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	key := liveListKey{resource: "pods", namespace: "team-a"}
	started, upstreamCanceled, caller := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		_, err := shareLiveList(ctx, direct, "cluster", bundle, key, func(ctx context.Context) ([]string, error) {
			close(started)
			<-ctx.Done()
			close(upstreamCanceled)
			return nil, ctx.Err()
		})
		caller <- err
	}()
	waitLiveTestValue(t, started)
	cancel()
	if err := waitLiveTestValue(t, caller); !errors.Is(err, context.Canceled) {
		t.Fatalf("caller = %v", err)
	}
	waitLiveTestValue(t, upstreamCanceled)
}

func waitForLiveCondition(t *testing.T, condition func() bool) {
	t.Helper()
	timeout := time.NewTimer(3 * time.Second)
	defer timeout.Stop()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for !condition() {
		select {
		case <-timeout.C:
			t.Fatal("timed out waiting for LIST state")
		case <-ticker.C:
		}
	}
}

func waitLiveTestValue[T any](t *testing.T, source <-chan T) T {
	t.Helper()
	select {
	case value := <-source:
		return value
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for LIST test")
		var zero T
		return zero
	}
}
