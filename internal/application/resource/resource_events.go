package resource

import (
	"context"
	"fmt"
	"strings"

	domainaccess "github.com/opensoha/soha/internal/domain/access"
	domaincluster "github.com/opensoha/soha/internal/domain/cluster"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

var defaultResourceEventKinds = []string{
	"Namespace", "Node", "Pod", "Service", "Event", "Deployment", "StatefulSet",
	"DaemonSet", "ReplicaSet", "Job", "CronJob", "Ingress", "EndpointSlice", "NetworkPolicy",
}

type resourceWatchScope struct {
	kind      string
	namespace string
}

func (g *GenericResources) SubscribeResourceEvents(ctx context.Context, principal domainidentity.Principal, clusterID, namespace string, kinds []string) (<-chan domainresource.ResourceStreamEvent, func(), error) {
	normalizedKinds, err := normalizeResourceEventKinds(kinds)
	if err != nil {
		return nil, nil, err
	}
	scope, err := parseNamespaceScope(namespace)
	if err != nil {
		return nil, nil, err
	}
	connection, decisions, err := g.authorizeResourceEventScopes(ctx, principal, clusterID, scope, normalizedKinds)
	if err != nil {
		return nil, nil, err
	}
	return g.openResourceEventStream(ctx, principal, connection, namespace, normalizedKinds, scope, decisions)
}

func (g *GenericResources) authorizeResourceEventScopes(ctx context.Context, principal domainidentity.Principal, clusterID string, scope namespaceScope, kinds []string) (domaincluster.Connection, map[resourceWatchScope]domainaccess.Decision, error) {
	decisions := make(map[resourceWatchScope]domainaccess.Decision)
	var connection domaincluster.Connection
	for _, kind := range kinds {
		key := strings.ToLower(kind)
		clusterScoped := isClusterScopedEventKind(key)
		namespaces := scope.items
		if clusterScoped || len(namespaces) == 0 {
			namespaces = []string{""}
		}
		for _, namespace := range namespaces {
			watchCtx := topologySourcePolicyContext(ctx, namespace, !clusterScoped)
			resolved, decision, err := g.authorizeResourceGate(watchCtx, principal, clusterID, namespace, resourceGroupForKind(kind), kind, domainaccess.ActionWatch)
			if err != nil {
				return domaincluster.Connection{}, nil, err
			}
			if clusterScoped && !clusterWideResourceScope(decision) {
				const reason = "watching this resource kind requires cluster-wide access"
				_ = g.recordAudit(ctx, principal, resolved.Summary.ID, "", kind, "", string(domainaccess.ActionWatch), "deny", reason)
				return domaincluster.Connection{}, nil, fmt.Errorf("%w: %s", apperrors.ErrAccessDenied, reason)
			}
			connection = resolved
			decisions[resourceWatchScope{kind: key, namespace: namespace}] = decision
		}
	}
	return connection, decisions, nil
}

func (g *GenericResources) openResourceEventStream(
	ctx context.Context,
	principal domainidentity.Principal,
	connection domaincluster.Connection,
	auditNamespace string,
	normalizedKinds []string,
	scope namespaceScope,
	decisions map[resourceWatchScope]domainaccess.Decision,
) (<-chan domainresource.ResourceStreamEvent, func(), error) {
	var (
		source      <-chan domainresource.ResourceStreamEvent
		unsubscribe func()
		err         error
	)
	if connection.Summary.ConnectionMode == domaincluster.ConnectionModeAgent {
		client, clientErr := g.genericResourceAgentClient(connection)
		if clientErr != nil {
			return nil, nil, clientErr
		}
		source, unsubscribe, err = client.SubscribeResourceEvents(ctx, scope.single(), normalizedKinds)
	} else if g.resourceEvents == nil {
		return nil, nil, fmt.Errorf("%w: direct resource event stream is not configured", apperrors.ErrClusterUnready)
	} else {
		source, unsubscribe, err = g.resourceEvents.SubscribeResourceEvents(connection.Summary.ID, scope.single(), normalizedKinds)
	}
	if err != nil {
		return nil, nil, err
	}
	out := make(chan domainresource.ResourceStreamEvent, 64)
	go func() {
		defer close(out)
		for {
			select {
			case <-ctx.Done():
				return
			case event, ok := <-source:
				if !ok {
					return
				}
				if !resourceEventAllowed(event, scope, decisions) {
					continue
				}
				select {
				case out <- event:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	_ = g.recordAudit(ctx, principal, connection.Summary.ID, auditNamespace, "ResourceStream", "", string(domainaccess.ActionWatch), "success", "subscribed to Kubernetes resource events")
	return out, unsubscribe, nil
}

func resourceEventAllowed(event domainresource.ResourceStreamEvent, scope namespaceScope, decisions map[resourceWatchScope]domainaccess.Decision) bool {
	if event.Resource == nil {
		return true
	}
	kind := strings.ToLower(event.Resource.Kind)
	namespace := event.Resource.Namespace
	if isClusterScopedEventKind(kind) != (namespace == "") {
		return false
	}
	key := resourceWatchScope{kind: kind, namespace: namespace}
	if len(scope.items) == 0 {
		key.namespace = ""
	}
	decision, ok := decisions[key]
	if !ok {
		return false
	}
	items := filterScopedNamespaceItems([]domainresource.ResourceStreamEvent{event}, decision, func(item domainresource.ResourceStreamEvent) string {
		return item.Resource.Namespace
	})
	return len(items) == 1
}

func isClusterScopedEventKind(kind string) bool {
	return kind == "node" || kind == "namespace"
}

func normalizeResourceEventKinds(kinds []string) ([]string, error) {
	if len(kinds) == 0 {
		return append([]string(nil), defaultResourceEventKinds...), nil
	}
	if len(kinds) > 16 {
		return nil, fmt.Errorf("%w: at most 16 resource kinds can be watched", apperrors.ErrInvalidArgument)
	}
	allowed := make(map[string]string, len(defaultResourceEventKinds))
	for _, kind := range defaultResourceEventKinds {
		allowed[strings.ToLower(kind)] = kind
	}
	seen := map[string]struct{}{}
	normalized := make([]string, 0, len(kinds))
	for _, kind := range kinds {
		key := strings.ToLower(strings.TrimSpace(kind))
		canonical, ok := allowed[key]
		if !ok {
			return nil, fmt.Errorf("%w: resource watch does not support kind %s", apperrors.ErrInvalidArgument, strings.TrimSpace(kind))
		}
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		normalized = append(normalized, canonical)
	}
	return normalized, nil
}
