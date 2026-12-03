package resourcebackend

import (
	"context"
	"fmt"
	"sync"
	"time"

	k8sinfra "github.com/opensoha/soha/internal/infrastructure/kubernetes"
)

const liveListConcurrency = 4
const liveListTimeout = 4 * time.Second

type liveListKey struct {
	resource  string
	namespace string
	selector  string
}

type liveListCluster struct {
	slots       chan struct{}
	generations map[*k8sinfra.Bundle]*liveListGeneration
}

type liveListGeneration struct {
	flights map[liveListKey]*liveListFlight
	workers int
}

type liveListFlight struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	items   any
	err     error
}

type liveLists struct {
	mu     sync.Mutex
	active map[string]*liveListCluster
}

// shareLiveList shares only an identical upstream query with the same exact
// client generation. Application authorization and response filtering still
// run per caller. Consumers map the immutable provider objects into their views.
func shareLiveList[T any](ctx context.Context, direct *Direct, clusterID string, bundle *k8sinfra.Bundle, key liveListKey, query func(context.Context) ([]T, error)) ([]T, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	group := &direct.liveLists
	group.mu.Lock()
	if group.active == nil {
		group.active = make(map[string]*liveListCluster)
	}
	cluster := group.active[clusterID]
	if cluster == nil {
		cluster = &liveListCluster{slots: make(chan struct{}, liveListConcurrency), generations: make(map[*k8sinfra.Bundle]*liveListGeneration)}
		group.active[clusterID] = cluster
	}
	generation := cluster.generations[bundle]
	if generation == nil {
		generation = &liveListGeneration{flights: make(map[liveListKey]*liveListFlight)}
		cluster.generations[bundle] = generation
	}
	flight := generation.flights[key]
	if flight == nil {
		// The first caller must not impose its own values, deadline, or
		// cancellation on other authorized callers of the same provider query.
		queryCtx, cancel := context.WithTimeout(context.Background(), liveListTimeout)
		flight = &liveListFlight{done: make(chan struct{}), cancel: cancel}
		generation.flights[key] = flight
		generation.workers++
		go group.run(queryCtx, clusterID, bundle, cluster, generation, key, flight, func(ctx context.Context) (any, error) { return query(ctx) })
	}
	flight.waiters++
	group.mu.Unlock()

	select {
	case <-ctx.Done():
		group.leave(generation, key, flight)
		return nil, ctx.Err()
	case <-flight.done:
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if flight.err != nil {
			return nil, flight.err
		}
		items, ok := flight.items.([]T)
		if !ok {
			return nil, fmt.Errorf("live list %s/%s returned unexpected type %T", key.resource, key.namespace, flight.items)
		}
		return items, nil
	}
}

func (group *liveLists) leave(generation *liveListGeneration, key liveListKey, flight *liveListFlight) {
	group.mu.Lock()
	defer group.mu.Unlock()
	flight.waiters--
	if flight.waiters == 0 && generation.flights[key] == flight {
		delete(generation.flights, key)
		flight.cancel()
	}
}

func (group *liveLists) run(ctx context.Context, clusterID string, bundle *k8sinfra.Bundle, cluster *liveListCluster, generation *liveListGeneration, key liveListKey, flight *liveListFlight, query func(context.Context) (any, error)) {
	select {
	case cluster.slots <- struct{}{}:
		if ctx.Err() == nil {
			flight.items, flight.err = query(ctx)
		} else {
			flight.err = ctx.Err()
		}
		<-cluster.slots
	case <-ctx.Done():
		flight.err = ctx.Err()
	}
	flight.cancel()

	group.mu.Lock()
	defer group.mu.Unlock()
	if generation.flights[key] == flight {
		delete(generation.flights, key)
	}
	generation.workers--
	if generation.workers == 0 {
		delete(cluster.generations, bundle)
		if len(cluster.generations) == 0 {
			delete(group.active, clusterID)
		}
	}
	close(flight.done)
}
