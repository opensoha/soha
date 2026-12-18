package resource

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	contractresource "github.com/opensoha/soha/contracts/resource"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaccess "github.com/opensoha/soha/internal/domain/access"
	domaincluster "github.com/opensoha/soha/internal/domain/cluster"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type topologyCollectionPolicyKey struct{}

func (n *Network) GetNetworkTopology(ctx context.Context, principal domainidentity.Principal, clusterID, namespace string) (domainresource.NetworkTopologyView, error) {
	queryCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ctx = context.WithValue(queryCtx, graphNamespacePolicyKey{}, true)
	scope, err := parseNamespaceScope(namespace)
	if err != nil {
		return domainresource.NetworkTopologyView{}, err
	}
	planner := *n
	planningAccess := *n.resourceAccess
	planningAccess.authorizer = appaccess.SnapshotForRead(ctx, n.readAuthorizer(ctx))
	planner.resourceAccess = &planningAccess

	namespaces := scope.items
	if len(namespaces) == 0 {
		namespaces = []string{""}
	}
	var connection domaincluster.Connection
	for _, ns := range namespaces {
		conn, _, authErr := planner.authorizeTopologyRead(ctx, principal, clusterID, ns, "network", "NetworkTopology", domainaccess.ActionView)
		if authErr != nil {
			return domainresource.NetworkTopologyView{}, authErr
		}
		connection = conn
	}
	if (connection.Summary.ConnectionMode == domaincluster.ConnectionModeAgent && n.topologyAgent == nil) || (connection.Summary.ConnectionMode != domaincluster.ConnectionModeAgent && n.topologyDirect == nil) {
		return domainresource.NetworkTopologyView{}, fmt.Errorf("%w: topology snapshot reader is not configured", apperrors.ErrUnsupportedOperation)
	}
	// Keep a slow optional source's policy lookup from consuming the entire
	// request before any already-authorized Kubernetes resources can be read.
	deadline, _ := ctx.Deadline()
	authorizationCtx, finishAuthorization := context.WithTimeout(ctx, time.Until(deadline)/2)
	request, coverage := planner.topologySourceQueries(authorizationCtx, principal, connection, scope)
	finishAuthorization()
	snapshot := n.readTopologyBatches(ctx, connection, clusterID, request)
	for _, item := range coverage {
		snapshot.Sources = append(snapshot.Sources, contractresource.NetworkTopologySourceResult{Coverage: item})
	}
	view := domainresource.BuildNetworkTopology(clusterID, namespace, snapshot)
	return view, nil
}

func (n *Network) readTopologyBatches(ctx context.Context, connection domaincluster.Connection, clusterID string, request contractresource.NetworkTopologySnapshotRequest) contractresource.NetworkTopologySnapshot {
	snapshot := contractresource.NetworkTopologySnapshot{Version: contractresource.NetworkTopologySnapshotFeature}
	remainingBytes := contractresource.NetworkTopologyMaxTotalBytes
	for queries := range slices.Chunk(request.Queries, contractresource.NetworkTopologyMaxQueries) {
		var batch contractresource.NetworkTopologySnapshot
		err := ctx.Err()
		if err == nil {
			batch, err = n.readTopologySnapshot(ctx, connection, contractresource.NetworkTopologySnapshotRequest{Queries: queries})
		}
		if err == nil {
			snapshot.Sources = append(snapshot.Sources, validateTopologySources(batch.Sources, queries, clusterID, &remainingBytes)...)
			continue
		}
		reason := "source_unavailable"
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			reason = "timeout"
		}
		for _, query := range queries {
			definition, _ := contractresource.LookupNetworkTopologySource(query.SourceID)
			coverage := topologyCoverage(definition, query.Namespace, "error", reason)
			coverage.SupportedKinds = []string{definition.Kind}
			snapshot.Sources = append(snapshot.Sources, contractresource.NetworkTopologySourceResult{Coverage: coverage})
		}
	}
	return snapshot
}

func (n *Network) readTopologySnapshot(ctx context.Context, connection domaincluster.Connection, request contractresource.NetworkTopologySnapshotRequest) (contractresource.NetworkTopologySnapshot, error) {
	if connection.Summary.ConnectionMode == domaincluster.ConnectionModeAgent {
		client, err := resolveAgentClient(n.topologyAgent, connection)
		if err != nil {
			return contractresource.NetworkTopologySnapshot{}, err
		}
		return client.NetworkTopologySnapshot(ctx, request)
	}
	return n.topologyDirect.NetworkTopologySnapshot(ctx, connection.Summary.ID, request)
}

func (n *Network) topologySourceQueries(ctx context.Context, principal domainidentity.Principal, connection domaincluster.Connection, scope namespaceScope) (contractresource.NetworkTopologySnapshotRequest, []contractresource.NetworkTopologyCoverage) {
	request := contractresource.NetworkTopologySnapshotRequest{}
	coverage := []contractresource.NetworkTopologyCoverage{}
	seenQueries := make(map[string]struct{})
	maxQueries := contractresource.NetworkTopologyMaxQueries
	definitions := contractresource.NetworkTopologySources()
	if scope.isMulti() {
		// Reserve one of the graph builder's 128 coverage entries for an omitted source.
		maxQueries = 2*maxQueries - 1
		slices.SortStableFunc(definitions, func(a, b contractresource.NetworkTopologySourceDefinition) int {
			return topologySourcePriority(a.Kind) - topologySourcePriority(b.Kind)
		})
	}
	for _, definition := range definitions {
		requestedNamespaces := []string{""}
		if definition.Namespaced {
			if scope.isMulti() {
				requestedNamespaces = scope.items
			} else {
				requestedNamespaces = []string{scope.single()}
			}
		}
		group := resourceGroupForKind(definition.Kind)
		vendor := definition.RequiresCustomResourceAccess()
		if vendor {
			group = "extensions"
		}
		for _, ns := range requestedNamespaces {
			if len(request.Queries) == maxQueries {
				item := topologyCoverage(definition, ns, "partial", "query_budget")
				item.Truncated = true
				return request, append([]contractresource.NetworkTopologyCoverage{item}, coverage...)
			}
			n.appendTopologySourceQueriesForScope(ctx, principal, connection, definition, group, vendor, ns, &request, &coverage, seenQueries, maxQueries)
		}
	}
	return request, coverage
}

func topologySourcePriority(kind string) int {
	switch kind {
	case "Service", "Ingress":
		return 0
	case "Pod", "EndpointSlice":
		return 1
	case "Gateway", "HTTPRoute", "GRPCRoute", "GatewayClass", "IngressClass":
		return 2
	default:
		return 3
	}
}

func (n *Network) appendTopologySourceQueriesForScope(
	ctx context.Context,
	principal domainidentity.Principal,
	connection domaincluster.Connection,
	definition contractresource.NetworkTopologySourceDefinition,
	group string,
	vendor bool,
	ns string,
	request *contractresource.NetworkTopologySnapshotRequest,
	coverage *[]contractresource.NetworkTopologyCoverage,
	seenQueries map[string]struct{},
	maxQueries int,
) {
	sourceCtx := topologySourcePolicyContext(ctx, ns, definition.Namespaced)
	_, decision, err := n.authorizeTopologyRead(sourceCtx, principal, connection.Summary.ID, ns, group, definition.Kind, domainaccess.ActionView)
	if err != nil {
		*coverage = append(*coverage, topologyAuthorizationCoverage(definition, ns, err, "soha_permission"))
		return
	}
	namespaces := topologyQueryNamespaces(ns, definition.Namespaced, decision)
	if vendor {
		namespaces = topologyVendorNamespaces(connection, definition, namespaces)
	}
	if len(namespaces) == 0 {
		reason := "select_authorized_namespace"
		if !definition.Namespaced {
			reason = "soha_permission"
		}
		*coverage = append(*coverage, topologyCoverage(definition, ns, "denied", reason))
		return
	}
	for _, targetNamespace := range namespaces {
		queryKey := definition.ID + "\x00" + targetNamespace
		if _, exists := seenQueries[queryKey]; exists {
			continue
		}
		if err := n.authorizeTopologySourceScope(ctx, principal, connection, definition, group, ns, targetNamespace); err != nil {
			*coverage = append(*coverage, topologyAuthorizationCoverage(definition, targetNamespace, err, "soha_permission"))
			continue
		}
		if vendor {
			allowed, err := n.canReadTopologyVendor(ctx, principal, connection, definition, targetNamespace)
			if err != nil {
				*coverage = append(*coverage, topologyAuthorizationCoverage(definition, targetNamespace, err, "custom_resource_grant"))
				continue
			}
			if !allowed {
				*coverage = append(*coverage, topologyCoverage(definition, targetNamespace, "denied", "custom_resource_grant"))
				continue
			}
		}
		if len(request.Queries) >= maxQueries {
			item := topologyCoverage(definition, ns, "partial", "query_budget")
			item.Truncated = true
			*coverage = append(*coverage, item)
			break
		}
		seenQueries[queryKey] = struct{}{}
		request.Queries = append(request.Queries, contractresource.NetworkTopologySourceQuery{SourceID: definition.ID, Namespace: targetNamespace})
	}
}

func topologySourcePolicyContext(ctx context.Context, namespace string, namespaced bool) context.Context {
	// The unscoped planning decision may project a bounded set of namespaces.
	// The planner checks the actual collection after it selects those targets.
	if namespace == "" && namespaced {
		return ctx
	}
	return context.WithValue(ctx, topologyCollectionPolicyKey{}, true)
}

func (n *Network) authorizeTopologySourceScope(ctx context.Context, principal domainidentity.Principal, connection domaincluster.Connection, definition contractresource.NetworkTopologySourceDefinition, group, requestedNamespace, targetNamespace string) error {
	if definition.Namespaced && targetNamespace == "" {
		return n.requireTopologyWideRead(ctx, principal, connection, group, definition.Kind, domainaccess.ActionView)
	}
	if targetNamespace == requestedNamespace {
		return nil
	}
	collectionCtx := context.WithValue(ctx, topologyCollectionPolicyKey{}, true)
	_, decision, err := n.authorizeTopologyRead(collectionCtx, principal, connection.Summary.ID, targetNamespace, group, definition.Kind, domainaccess.ActionView)
	if err != nil {
		return err
	}
	if !graphNamedReferenceScopeAllowed(targetNamespace, decision) {
		return apperrors.ErrAccessDenied
	}
	return nil
}

func topologyQueryNamespaces(namespace string, namespaced bool, decision domainaccess.Decision) []string {
	if !namespaced {
		if !clusterWideResourceScope(decision) {
			return nil
		}
		return []string{""}
	}
	if namespace != "" {
		if !graphNamedReferenceScopeAllowed(namespace, decision) {
			return nil
		}
		return []string{namespace}
	}
	scope := decision.ResourceScope
	if scope != nil && scope.LabelSelector != "" {
		return nil
	}
	if scope == nil {
		return []string{namespace}
	}
	if len(scope.NamespaceSelectors) > 0 || len(scope.ExcludedNamespaceSelectors) > 0 {
		return nil
	}
	if len(scope.Namespaces) == 0 {
		if len(scope.ExcludedNamespaces) > 0 {
			return nil
		}
		return []string{""}
	}
	result := filterScopedNamespaceItems(slices.Clone(scope.Namespaces), decision, func(value string) string { return value })
	slices.Sort(result)
	return slices.Compact(result)
}

func (n *Network) canReadTopologyVendor(ctx context.Context, principal domainidentity.Principal, connection domaincluster.Connection, source contractresource.NetworkTopologySourceDefinition, namespace string) (bool, error) {
	if n.customResources == nil {
		return false, nil
	}
	if _, _, err := n.customResources.authorizeTopologyRead(ctx, principal, connection.Summary.ID, "", "extensions", "CustomResourceDefinition", domainaccess.ActionView); err != nil {
		return false, err
	}
	if namespace == "" && source.Namespaced {
		if err := n.customResources.requireTopologyWideRead(ctx, principal, connection, "extensions", source.Kind, domainaccess.ActionList); err != nil {
			return false, err
		}
	} else {
		collectionCtx := context.WithValue(ctx, topologyCollectionPolicyKey{}, true)
		_, decision, err := n.customResources.authorizeTopologyRead(collectionCtx, principal, connection.Summary.ID, namespace, "extensions", source.Kind, domainaccess.ActionList)
		if err != nil {
			return false, err
		}
		if !graphNamedReferenceScopeAllowed(namespace, decision) {
			return false, nil
		}
	}
	definition := crdResourceDefinition{Kind: source.Kind, Group: source.Group, Version: source.Version, Resource: source.Resource, Namespaced: source.Namespaced}
	// The snapshot's actual LIST enforces Kubernetes RBAC without reviewing unrelated mutation verbs.
	return slices.Contains(configuredCustomResourceActions(connection, definition, namespace, []string{string(domainaccess.ActionList)}), string(domainaccess.ActionList)), nil
}

func (s *resourceAccess) requireTopologyWideRead(ctx context.Context, principal domainidentity.Principal, connection domaincluster.Connection, group, kind string, action domainaccess.Action) error {
	request := s.resourceAccessRequest(ctx, principal, connection, "", group, kind, action)
	request.RequireClusterWideNamespace = true
	decision, err := s.authorizer.Authorize(ctx, request)
	if err != nil {
		return err
	}
	if clusterWideResourceScope(decision) {
		return nil
	}
	const reason = "topology source requires access across all namespaces"
	_ = s.recordAudit(ctx, principal, connection.Summary.ID, "", kind, "", string(action), "deny", reason)
	return fmt.Errorf("%w: %s", apperrors.ErrAccessDenied, reason)
}

// Topology consumes read decisions and resource scope, not resource action menus.
// Keep the normal policy/namespace-label checks and denial audit, but do not fan
// out into update/delete/restart/scale checks for every graph source.
func (s *resourceAccess) authorizeTopologyRead(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, group, kind string, action domainaccess.Action) (domaincluster.Connection, domainaccess.Decision, error) {
	connection, decision, err := s.decide(ctx, principal, clusterID, namespace, group, kind, action)
	if err != nil {
		return domaincluster.Connection{}, domainaccess.Decision{}, err
	}
	if !decision.Allowed {
		_ = s.recordAudit(ctx, principal, connection.Summary.ID, namespace, kind, "", string(action), "deny", decision.Reason)
		return domaincluster.Connection{}, domainaccess.Decision{}, fmt.Errorf("%w: %s", apperrors.ErrAccessDenied, decision.Reason)
	}
	return connection, decision, nil
}

func topologyAuthorizationCoverage(source contractresource.NetworkTopologySourceDefinition, namespace string, err error, deniedReason string) contractresource.NetworkTopologyCoverage {
	if errors.Is(err, apperrors.ErrAccessDenied) {
		return topologyCoverage(source, namespace, "denied", deniedReason)
	}
	reason := "source_unavailable"
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		reason = "timeout"
	}
	return topologyCoverage(source, namespace, "error", reason)
}

func topologyCoverage(source contractresource.NetworkTopologySourceDefinition, namespace, state, reason string) contractresource.NetworkTopologyCoverage {
	return contractresource.NetworkTopologyCoverage{Provider: source.Provider, SourceID: source.ID, Namespace: namespace, State: state, ReasonCode: reason, CheckedAt: time.Now().UTC().Format(time.RFC3339)}
}

func validateTopologySnapshot(snapshot contractresource.NetworkTopologySnapshot, request contractresource.NetworkTopologySnapshotRequest, clusterID string) contractresource.NetworkTopologySnapshot {
	remainingBytes := contractresource.NetworkTopologyMaxTotalBytes
	return contractresource.NetworkTopologySnapshot{
		Version: contractresource.NetworkTopologySnapshotFeature,
		Sources: validateTopologySources(snapshot.Sources, request.Queries, clusterID, &remainingBytes),
	}
}

func validateTopologySources(sources []contractresource.NetworkTopologySourceResult, queries []contractresource.NetworkTopologySourceQuery, clusterID string, remainingBytes *int) []contractresource.NetworkTopologySourceResult {
	result := make([]contractresource.NetworkTopologySourceResult, 0, len(queries))
	for _, query := range queries {
		definition, _ := contractresource.LookupNetworkTopologySource(query.SourceID)
		source := contractresource.NetworkTopologySourceResult{Coverage: topologyCoverage(definition, query.Namespace, "error", "invalid_snapshot"), Objects: []contractresource.NetworkTopologySourceObject{}}
		for _, candidate := range sources {
			if candidate.Coverage.SourceID == query.SourceID && candidate.Coverage.Namespace == query.Namespace && candidate.Coverage.Name == query.Name {
				source = candidate
				break
			}
		}
		source.Coverage.Provider = definition.Provider
		source.Coverage.SupportedKinds = []string{definition.Kind}
		if !slices.Contains([]string{"available", "partial", "denied", "error", "not_installed", "unsupported"}, source.Coverage.State) {
			source.Coverage.State = "error"
		}
		source.Coverage.ReasonCode = cleanTopologyReason(source.Coverage.ReasonCode)
		if source.Coverage.State != "available" && source.Coverage.State != "partial" {
			source.Objects = nil
		}
		objects := []contractresource.NetworkTopologySourceObject{}
		for index, item := range source.Objects {
			if index >= contractresource.NetworkTopologyMaxSourceItems || len(item.Content) > *remainingBytes {
				source.Coverage.Truncated = true
				source.Coverage.State = "partial"
				break
			}
			sanitized, ok := sanitizeTopologyObject(item, definition, query, clusterID)
			if !ok {
				source.Coverage.State = "partial"
				continue
			}
			item = sanitized
			*remainingBytes -= len(item.Content)
			objects = append(objects, item)
		}
		if source.Coverage.State != "available" && source.Coverage.State != "partial" {
			objects = nil
		}
		source.Objects = objects
		result = append(result, source)
	}
	return result
}

func cleanTopologyReason(reason string) string {
	if slices.Contains([]string{"", "kubernetes_rbac", "source_not_served", "invalid_response", "item_budget", "object_budget", "invalid_identity", "total_budget", "byte_budget", "source_unavailable", "action_not_allowed", "timeout", "invalid_snapshot", "named_get", "named_not_found"}, reason) {
		return reason
	}
	return "source_unavailable"
}

func sanitizeTopologyObject(item contractresource.NetworkTopologySourceObject, definition contractresource.NetworkTopologySourceDefinition, query contractresource.NetworkTopologySourceQuery, clusterID string) (contractresource.NetworkTopologySourceObject, bool) {
	ref := item.Resource
	knownVersion := false
	for _, version := range contractresource.NetworkTopologySourceVersions(definition) {
		if ref.APIVersion == strings.TrimPrefix(definition.Group+"/"+version, "/") {
			knownVersion = true
			break
		}
	}
	if ref.ClusterID != clusterID || ref.Kind != definition.Kind || !knownVersion || (query.Namespace != "" && ref.Namespace != query.Namespace) || (!definition.Namespaced && ref.Namespace != "") || len(item.Content) > contractresource.NetworkTopologyMaxObjectBytes {
		return item, false
	}
	var raw map[string]any
	if json.Unmarshal([]byte(item.Content), &raw) != nil {
		return item, false
	}
	projected, err := contractresource.ProjectNetworkTopologyObject(query.SourceID, raw)
	if err != nil {
		return item, false
	}
	metadata, _ := projected["metadata"].(map[string]any)
	if ref.UID == "" || metadata["uid"] != ref.UID || metadata["name"] != ref.Name || (definition.Namespaced && metadata["namespace"] != ref.Namespace) {
		return item, false
	}
	if ref.ResourceVersion != "" && metadata["resourceVersion"] != ref.ResourceVersion {
		return item, false
	}
	data, _ := json.Marshal(projected)
	item.Content = string(data)
	return item, true
}

func topologyVendorNamespaces(connection domaincluster.Connection, source contractresource.NetworkTopologySourceDefinition, namespaces []string) []string {
	if connection.Summary.ConnectionMode != domaincluster.ConnectionModeAgent || len(namespaces) != 1 || namespaces[0] != "" {
		return namespaces
	}
	var rules []domaincluster.AgentCustomResourceRule
	data, _ := json.Marshal(connection.Metadata["agent_custom_resource_rules"])
	if json.Unmarshal(data, &rules) != nil {
		return nil
	}
	result := []string{}
	for _, rule := range rules {
		if rule.APIGroup != source.Group || !slices.Contains(rule.Resources, source.Resource) || !slices.Contains(rule.Verbs, "list") {
			continue
		}
		if len(rule.Namespaces) == 0 {
			return namespaces
		}
		result = append(result, rule.Namespaces...)
	}
	slices.Sort(result)
	return slices.Compact(result)
}
