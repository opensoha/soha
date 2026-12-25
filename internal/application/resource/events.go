package resource

import (
	"context"
	"fmt"
	"sort"

	domainaccess "github.com/opensoha/soha/internal/domain/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const clusterEventMaxItems = 1_000

func (e *Events) ListClusterEvents(ctx context.Context, principal domainidentity.Principal, clusterID, namespaces string, limit int) ([]domainresource.ClusterEventView, error) {
	limit = min(limit, clusterEventMaxItems)
	items, err := listInNamespaces(ctx, namespaces, func(namespace string) ([]domainresource.ClusterEventView, error) {
		return e.listNamespaceEvents(ctx, principal, clusterID, namespace, limit)
	})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].LastTimestamp > items[j].LastTimestamp
	})
	if limit > 0 && len(items) > limit {
		items = items[:limit]
	}
	return items, nil
}

func (e *Events) listNamespaceEvents(ctx context.Context, principal domainidentity.Principal, clusterID, namespace string, limit int) ([]domainresource.ClusterEventView, error) {
	connection, decision, err := e.authorizeResourceGate(ctx, principal, clusterID, namespace, resourceGroupForKind("Event"), "Event", domainaccess.ActionList)
	if err != nil {
		return nil, err
	}
	backendNamespace := namespace
	backendLimit := limit
	if scopedNamespace, ok := singleScopedNamespace(namespace, decision); ok {
		backendNamespace = scopedNamespace
	} else if needsPostListScopeFilter(namespace, decision) {
		backendLimit = 0
	}
	items, source, err := routeModeSourcedItems(connection, e.eventAgentClient, e.directEventReader,
		func(client EventAgent) ([]domainresource.ClusterEventView, error) {
			return client.ListClusterEvents(ctx, backendNamespace, backendLimit)
		},
		func(direct DirectEventReader) ([]domainresource.ClusterEventView, string, error) {
			return direct.ListClusterEvents(ctx, clusterID, backendNamespace, backendLimit)
		},
	)
	if err != nil {
		return nil, err
	}
	items = filterScopedNamespaceItems(items, decision, func(item domainresource.ClusterEventView) string { return item.Namespace })
	_ = e.recordAudit(ctx, principal, connection.Summary.ID, namespace, "Event", "", string(domainaccess.ActionList), "success", fmt.Sprintf("listed cluster events via %s in namespace %s", source, displayNamespace(namespace)))
	return items, nil
}

func (e *Events) directEventReader() (DirectEventReader, error) {
	if e.direct == nil {
		return nil, fmt.Errorf("%w: direct event reader is not configured", apperrors.ErrClusterUnready)
	}
	return e.direct, nil
}
