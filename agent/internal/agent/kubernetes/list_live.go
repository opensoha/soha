package kubernetes

import (
	"context"
	"fmt"
	"sync"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

const agentMaxConcurrentLists = 4

type agentListQuery struct {
	resource  string
	namespace string
	selector  string
	table     bool
}

// One pool per Client (one immutable Kubernetes connection). Entries exist
// only while a matching LIST is in flight and has active waiters.
type agentLiveLists struct {
	initOnce sync.Once
	slots    chan struct{}
	mu       sync.Mutex
	pending  map[agentListQuery]*agentListCall
}

type agentListCall struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	shared  bool
	result  any
	err     error
}

func withAgentListSlot[T any](ctx context.Context, lists *agentLiveLists, run func(context.Context) (T, error)) (T, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	lists.initOnce.Do(func() { lists.slots = make(chan struct{}, agentMaxConcurrentLists) })
	select {
	case <-ctx.Done():
		return zero, ctx.Err()
	case lists.slots <- struct{}{}:
	}
	defer func() { <-lists.slots }()
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	return run(ctx)
}

func coalesceAgentList[T any](ctx context.Context, lists *agentLiveLists, key agentListQuery, timeout time.Duration, run func(context.Context) (T, error)) (T, bool, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, false, err
	}
	lists.mu.Lock()
	call := lists.pending[key]
	if call == nil {
		if lists.pending == nil {
			lists.pending = make(map[agentListQuery]*agentListCall)
		}
		// The first client's deadline must not cancel other waiters.
		queryCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		call = &agentListCall{done: make(chan struct{}), cancel: cancel}
		lists.pending[key] = call
		go executeAgentList(queryCtx, lists, key, call, run)
	} else {
		call.shared = true
	}
	call.waiters++
	lists.mu.Unlock()

	select {
	case <-ctx.Done():
		lists.leave(key, call)
		return zero, false, ctx.Err()
	case <-call.done:
		if err := ctx.Err(); err != nil {
			return zero, false, err
		}
		if call.err != nil {
			return zero, call.shared, call.err
		}
		result, ok := call.result.(T)
		if !ok {
			return zero, call.shared, fmt.Errorf("unexpected %s list result type %T", key.resource, call.result)
		}
		return result, call.shared, nil
	}
}

func (lists *agentLiveLists) leave(key agentListQuery, call *agentListCall) {
	lists.mu.Lock()
	defer lists.mu.Unlock()
	if lists.pending[key] != call {
		return
	}
	call.waiters--
	if call.waiters == 0 {
		delete(lists.pending, key)
		call.cancel()
	}
}

func executeAgentList[T any](ctx context.Context, lists *agentLiveLists, key agentListQuery, call *agentListCall, run func(context.Context) (T, error)) {
	defer call.cancel()
	result, err := withAgentListSlot(ctx, lists, run)
	lists.mu.Lock()
	defer lists.mu.Unlock()
	if lists.pending[key] == call {
		delete(lists.pending, key)
	}
	call.result, call.err = result, err
	close(call.done)
}

func liveAgentResourceList[L runtime.Object](ctx context.Context, c *Client, resource, namespace string, list func(context.Context, metav1.ListOptions) (L, error)) (L, error) {
	var zero L
	key := agentListQuery{resource: resource, namespace: namespace}
	items, shared, err := coalesceAgentList(ctx, &c.liveLists, key, 5*time.Second, func(ctx context.Context) (L, error) {
		return list(ctx, metav1.ListOptions{})
	})
	if err == nil && shared {
		// List mappers can expose map or slice fields to their callers.
		copied := items.DeepCopyObject()
		if copied == nil {
			return zero, fmt.Errorf("unexpected %s list deep copy result %T", resource, items)
		}
		copiedItems, ok := copied.(L)
		if !ok {
			return zero, fmt.Errorf("unexpected %s list deep copy type %T", resource, copied)
		}
		items = copiedItems
	}
	return items, err
}

func (c *Client) liveAgentTable(ctx context.Context, resource, namespace, selector string, list func(context.Context) (metav1.Table, error)) (metav1.Table, error) {
	key := agentListQuery{resource: resource, namespace: namespace, selector: selector, table: true}
	table, _, err := coalesceAgentList(ctx, &c.liveLists, key, 8*time.Second, list)
	return table, err
}
