package resource

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaccess "github.com/opensoha/soha/internal/domain/access"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domaincluster "github.com/opensoha/soha/internal/domain/cluster"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/operationentry"
	"github.com/opensoha/soha/internal/platform/requestctx"
)

type resourceAccess struct {
	directClusters  ClusterMetadataProvider
	resolver        ConnectionResolver
	authorizer      domainaccess.Authorizer
	permissions     RuntimePermissionAuthorizer
	audit           AuditRecorder
	operations      OperationRecorder
	namespaceLabels namespaceLabelResolver
}

type namespaceLabelResolver interface {
	Resolve(context.Context, domaincluster.Connection, string) (map[string]string, error)
}

type graphNamespacePolicyKey struct{}
type graphResourceNameKey struct{}

func graphResourceName(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, graphResourceNameKey{}, name)
}

func namedResourceReadContext(ctx context.Context, name string) context.Context {
	return graphResourceName(context.WithValue(ctx, graphNamespacePolicyKey{}, true), name)
}

func resolveAgentClient[T any](factory AgentClientFactory[T], connection domaincluster.Connection) (T, error) {
	var zero T
	if factory == nil {
		return zero, fmt.Errorf("%w: agent client is not configured", apperrors.ErrClusterUnready)
	}
	client, err := factory(connection)
	if err != nil {
		return zero, wrapAgentResourceError(err)
	}
	return client, nil
}

func wrapAgentResourceError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, apperrors.ErrUnauthorized) ||
		errors.Is(err, apperrors.ErrAccessDenied) ||
		errors.Is(err, apperrors.ErrMFARequired) ||
		errors.Is(err, apperrors.ErrConflict) ||
		errors.Is(err, apperrors.ErrNotFound) ||
		errors.Is(err, apperrors.ErrClusterUnready) ||
		errors.Is(err, apperrors.ErrServiceUnavailable) ||
		errors.Is(err, apperrors.ErrInvalidArgument) ||
		errors.Is(err, apperrors.ErrUnsupportedOperation) {
		return err
	}
	return fmt.Errorf("%w: %v", apperrors.ErrClusterUnready, err)
}

func (s *Workloads) workloadAgentClient(connection domaincluster.Connection) (WorkloadAgent, error) {
	return resolveAgentClient(s.agent, connection)
}

func (s *Configuration) configurationAgentClient(connection domaincluster.Connection) (ConfigurationAgent, error) {
	return resolveAgentClient(s.agent, connection)
}

func (s *Workloads) configurationAgentClient(connection domaincluster.Connection) (ConfigurationAgent, error) {
	return resolveAgentClient(s.configuration, connection)
}

func (s *Network) configurationAgentClient(connection domaincluster.Connection) (ConfigurationAgent, error) {
	return resolveAgentClient(s.configuration, connection)
}

func (s *Network) networkAgentClient(connection domaincluster.Connection) (NetworkAgent, error) {
	return resolveAgentClient(s.agent, connection)
}

func (s *Storage) storageAgentClient(connection domaincluster.Connection) (StorageAgent, error) {
	return resolveAgentClient(s.agent, connection)
}

func (s *RBAC) rbacAgentClient(connection domaincluster.Connection) (RBACAgent, error) {
	return resolveAgentClient(s.agent, connection)
}

func (s *Helm) helmAgentClient(connection domaincluster.Connection) (HelmAgent, error) {
	return resolveAgentClient(s.agent, connection)
}

func (s *Inventory) inventoryAgentClient(connection domaincluster.Connection) (InventoryAgent, error) {
	return resolveAgentClient(s.agent, connection)
}

func (s *CustomResources) customResourceAgentClient(connection domaincluster.Connection) (CustomResourceAgent, error) {
	return resolveAgentClient(s.agent, connection)
}

func (s *GenericResources) genericResourceAgentClient(connection domaincluster.Connection) (GenericResourceAgent, error) {
	return resolveAgentClient(s.agent, connection)
}

func (s *Events) eventAgentClient(connection domaincluster.Connection) (EventAgent, error) {
	return resolveAgentClient(s.agent, connection)
}

func (s *PortForwards) portForwardAgentClient(connection domaincluster.Connection) (PortForwardAgent, error) {
	return resolveAgentClient(s.agent, connection)
}

func unsupportedAgentOperation(message string) error {
	message = strings.TrimSpace(message)
	if message == "" {
		message = "operation is not supported for agent-connected clusters yet"
	}
	return fmt.Errorf("%w: %s", apperrors.ErrUnsupportedOperation, message)
}

func (s *resourceAccess) loadConnection(ctx context.Context, clusterID string) (domaincluster.Connection, error) {
	if s.resolver != nil {
		connection, err := s.resolver.GetConnection(ctx, clusterID)
		if err == nil {
			if connection.Summary.ConnectionMode == "" {
				connection.Summary.ConnectionMode = domaincluster.ConnectionModeDirectKubeconfig
			}
			if domaincluster.VerifyExecutionConnection(ctx, connection) != nil {
				return domaincluster.Connection{}, apperrors.ErrConflict
			}
			return connection, nil
		}
		return domaincluster.Connection{}, err
	}
	if s.directClusters == nil {
		return domaincluster.Connection{}, fmt.Errorf("%w: direct cluster provider is not configured", apperrors.ErrClusterUnready)
	}
	summary, err := s.directClusters.Metadata(clusterID)
	if err != nil {
		return domaincluster.Connection{}, fmt.Errorf("%w: %v", apperrors.ErrNotFound, err)
	}
	connection := domaincluster.Connection{Summary: summary}
	if domaincluster.VerifyExecutionConnection(ctx, connection) != nil {
		return domaincluster.Connection{}, apperrors.ErrConflict
	}
	return connection, nil
}
func (s *resourceAccess) authorize(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, kind string, action domainaccess.Action) (domaincluster.Connection, domainaccess.Decision, error) {
	return s.authorizeResourceGroup(ctx, principal, clusterID, namespace, resourceGroupForKind(kind), kind, action)
}

func (s *resourceAccess) authorizeResourceGroup(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, resourceGroup, kind string, action domainaccess.Action) (domaincluster.Connection, domainaccess.Decision, error) {
	connection, decision, err := s.authorizeResourceGate(ctx, principal, clusterID, namespace, resourceGroup, kind, action)
	if err != nil {
		return domaincluster.Connection{}, domainaccess.Decision{}, err
	}
	if isResourceReadAction(action) {
		actions := s.allowedActionsForResourceGroup(ctx, principal, connection, namespace, resourceGroup, kind, action)
		decision.AllowedActions = make([]domainaccess.Action, 0, len(actions))
		for _, allowedAction := range actions {
			decision.AllowedActions = append(decision.AllowedActions, domainaccess.Action(allowedAction))
		}
	}
	return connection, decision, nil
}

func (s *resourceAccess) authorizeResourceGate(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, resourceGroup, kind string, action domainaccess.Action) (domaincluster.Connection, domainaccess.Decision, error) {
	connection, decision, err := s.decide(ctx, principal, clusterID, namespace, resourceGroup, kind, action)
	if err != nil {
		return domaincluster.Connection{}, domainaccess.Decision{}, err
	}
	if !decision.Allowed {
		_ = s.recordAudit(ctx, principal, connection.Summary.ID, namespace, kind, "", string(action), "deny", decision.Reason)
		return domaincluster.Connection{}, domainaccess.Decision{}, fmt.Errorf("%w: %s", apperrors.ErrAccessDenied, decision.Reason)
	}
	return connection, decision, nil
}

func (s *resourceAccess) decide(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, resourceGroup, kind string, action domainaccess.Action) (domaincluster.Connection, domainaccess.Decision, error) {
	return s.decideWithPermission(ctx, principal, clusterID, namespace, resourceGroup, kind, action, "")
}

func (s *resourceAccess) decideWithPermission(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, resourceGroup, kind string, action domainaccess.Action, permissionOverride string) (domaincluster.Connection, domainaccess.Decision, error) {
	connection, err := s.loadConnection(ctx, clusterID)
	if err != nil {
		return domaincluster.Connection{}, domainaccess.Decision{}, err
	}
	request := s.resourceAccessRequest(ctx, principal, connection, namespace, resourceGroup, kind, action)
	if strings.TrimSpace(resourceGroup) != "" {
		request.Resource.Group = strings.TrimSpace(resourceGroup)
	}
	if permissionOverride != "" {
		request.PermissionKey = permissionOverride
	}
	request.RequireNamespaceLabels = namespace != "" && ctx.Value(graphNamespacePolicyKey{}) != nil
	request.Resource.Name, _ = ctx.Value(graphResourceNameKey{}).(string)
	request.FailClosedOnUnknownResourceLabels = request.Resource.Name != ""
	authorizer := s.readAuthorizer(ctx)
	decision, err := authorizer.Authorize(ctx, request)
	if err != nil {
		return domaincluster.Connection{}, domainaccess.Decision{}, err
	}
	resolveLabels := shouldResolveNamespaceLabels(decision, namespace, s.namespaceLabels)
	if request.RequireNamespaceLabels {
		resolveLabels = s.namespaceLabels != nil && decision.ReasonCode == domainaccess.ReasonNamespaceLabelsRequired
	}
	if resolveLabels {
		if labels, resolveErr := s.namespaceLabels.Resolve(ctx, connection, namespace); resolveErr == nil {
			if request.RequireNamespaceLabels && labels == nil {
				labels = map[string]string{}
			}
			request.Namespace.Labels = labels
			decision, err = authorizer.Authorize(ctx, request)
			if err != nil {
				return domaincluster.Connection{}, domainaccess.Decision{}, err
			}
		}
	}
	return connection, decision, nil
}

func canViewRelatedResource(ctx context.Context, access *resourceAccess, principal domainidentity.Principal, clusterID, namespace, kind string) bool {
	if access == nil {
		return false
	}
	_, decision, err := access.decide(ctx, principal, clusterID, namespace, resourceGroupForKind(kind), kind, domainaccess.ActionView)
	return err == nil && decision.Allowed
}

func shouldResolveNamespaceLabels(decision domainaccess.Decision, namespace string, resolver namespaceLabelResolver) bool {
	if decision.Allowed || namespace == "" || resolver == nil {
		return false
	}
	reason := strings.ToLower(decision.Reason)
	return strings.Contains(reason, "namespace") || strings.Contains(reason, "scope grant")
}
func (s *resourceAccess) resourceAccessRequest(ctx context.Context, principal domainidentity.Principal, connection domaincluster.Connection, namespace, resourceGroup, kind string, action domainaccess.Action) domainaccess.Request {
	return domainaccess.Request{
		RequireWholeResourceCollection: ctx.Value(topologyCollectionPolicyKey{}) != nil,
		Principal:                      principal,
		Action:                         action,
		PermissionKey:                  resourcePermissionKey(resourceGroup, kind, action),
		Subject: domainaccess.SubjectAttributes{
			UserID:   principal.UserID,
			Roles:    principal.Roles,
			Teams:    principal.Teams,
			Projects: principal.Projects,
			Tags:     principal.Tags,
		},
		Cluster: domainaccess.ClusterAttributes{
			ClusterID:   connection.Summary.ID,
			Region:      connection.Summary.Region,
			Environment: connection.Summary.Environment,
			Labels:      connection.Summary.Labels,
		},
		Namespace: domainaccess.NamespaceAttributes{Namespace: namespace},
		Resource:  domainaccess.ResourceAttributes{Group: strings.TrimSpace(resourceGroup), Kind: kind},
		Context: domainaccess.ContextAttributes{
			Source:     requestctx.FromContext(ctx).Source,
			OccurredAt: time.Now().UTC(),
		},
	}
}
func (s *resourceAccess) allowedActionsForResource(ctx context.Context, principal domainidentity.Principal, connection domaincluster.Connection, namespace, kind string, action domainaccess.Action) []string {
	return s.allowedActionsForResourceGroup(ctx, principal, connection, namespace, resourceGroupForKind(kind), kind, action)
}

func (s *resourceAccess) allowedActionsForResourceGroup(ctx context.Context, principal domainidentity.Principal, connection domaincluster.Connection, namespace, resourceGroup, kind string, action domainaccess.Action) []string {
	if s == nil || s.authorizer == nil {
		return nil
	}
	candidates := resourceActionCandidates(resourceGroup, kind)
	authorizer := s.readAuthorizer(ctx)
	if len(candidates) > 0 {
		allowed := make([]string, 0, len(candidates))
		for _, candidate := range candidates {
			decision, err := authorizer.Authorize(ctx, s.resourceAccessRequest(ctx, principal, connection, namespace, resourceGroup, kind, candidate))
			if err == nil && decision.Allowed {
				allowed = append(allowed, string(candidate))
			}
		}
		return allowed
	}
	decision, err := authorizer.Authorize(ctx, s.resourceAccessRequest(ctx, principal, connection, namespace, resourceGroup, kind, action))
	if err != nil || !decision.Allowed {
		return nil
	}
	return stringifyActions(decision.AllowedActions)
}

func resourcePermissionKey(resourceGroup, kind string, action domainaccess.Action) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "pod":
		if key := podPermissionKey(action); key != "" {
			return key
		}
	case "deployment":
		if key := deploymentPermissionKey(action); key != "" {
			return key
		}
	case "event":
		if isResourceReadAction(action) {
			return appaccess.PermPlatformWorkloadsOverviewView
		}
	case "node":
		if action == domainaccess.ActionDrain {
			return "platform.nodes.drain"
		}
	case "networktopology":
		if isResourceReadAction(action) {
			return appaccess.PermPlatformNetworkTopologyView
		}
	}
	if isResourceReadAction(action) {
		switch strings.TrimSpace(resourceGroup) {
		case "workloads", "configuration", "network", "storage", "access-control":
			return appaccess.PlatformActionPermission(resourceGroup, kind, string(domainaccess.ActionView))
		case "extensions":
			if strings.EqualFold(kind, "HelmRelease") || strings.EqualFold(kind, "HelmChart") {
				return appaccess.PermPlatformHelmView
			}
			return appaccess.PermPlatformExtensionsView
		case "inventory":
			switch strings.ToLower(strings.TrimSpace(kind)) {
			case "namespace":
				return appaccess.PermPlatformNamespacesView
			case "node":
				return appaccess.PermPlatformNodesView
			case "cluster":
				return appaccess.PermPlatformClustersView
			}
		}
	}
	return appaccess.PlatformActionPermission(resourceGroup, kind, string(action))
}

func podPermissionKey(action domainaccess.Action) string {
	switch action {
	case domainaccess.ActionView, domainaccess.ActionList, domainaccess.ActionWatch:
		return appaccess.PermPlatformPodsView
	case domainaccess.ActionLogs:
		return appaccess.PermPlatformPodsLogs
	case domainaccess.ActionExec:
		return appaccess.PermPlatformPodsExec
	case domainaccess.ActionUpdate:
		return appaccess.PermPlatformPodsUpdate
	case domainaccess.ActionDelete:
		return appaccess.PermPlatformPodsDelete
	default:
		return ""
	}
}

func deploymentPermissionKey(action domainaccess.Action) string {
	switch action {
	case domainaccess.ActionView, domainaccess.ActionList, domainaccess.ActionWatch:
		return appaccess.PermPlatformDeploymentView
	case domainaccess.ActionCreate:
		return appaccess.PermPlatformDeploymentCreate
	case domainaccess.ActionUpdate:
		return appaccess.PermPlatformDeploymentUpdate
	case domainaccess.ActionDelete:
		return appaccess.PermPlatformDeploymentDelete
	case domainaccess.ActionRestart:
		return appaccess.PermPlatformDeploymentRestart
	case domainaccess.ActionScale:
		return appaccess.PermPlatformDeploymentScale
	case domainaccess.ActionRollback:
		return appaccess.PermPlatformDeploymentRollback
	default:
		return ""
	}
}

func isResourceReadAction(action domainaccess.Action) bool {
	return action == domainaccess.ActionView || action == domainaccess.ActionList || action == domainaccess.ActionWatch
}

func resourceActionCandidates(resourceGroup, kind string) []domainaccess.Action {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "pod":
		return []domainaccess.Action{domainaccess.ActionView, domainaccess.ActionLogs, domainaccess.ActionExec, domainaccess.ActionUpdate, domainaccess.ActionDelete}
	case "deployment":
		return []domainaccess.Action{domainaccess.ActionView, domainaccess.ActionUpdate, domainaccess.ActionDelete, domainaccess.ActionRestart, domainaccess.ActionScale, domainaccess.ActionRollback}
	case "namespace":
		return []domainaccess.Action{domainaccess.ActionView, domainaccess.ActionUpdate, domainaccess.ActionDelete}
	case "node":
		return []domainaccess.Action{domainaccess.ActionView, domainaccess.ActionUpdate, domainaccess.ActionDrain, domainaccess.ActionDelete}
	case "helmrelease":
		return []domainaccess.Action{domainaccess.ActionView, domainaccess.ActionCreate, domainaccess.ActionUpdate, domainaccess.ActionDelete}
	}
	switch strings.TrimSpace(resourceGroup) {
	case "extensions":
		return []domainaccess.Action{domainaccess.ActionView, domainaccess.ActionCreate, domainaccess.ActionUpdate, domainaccess.ActionDelete, domainaccess.ActionRestart, domainaccess.ActionScale, domainaccess.ActionSuspend}
	case "workloads", "configuration", "network", "storage", "access-control":
		return []domainaccess.Action{domainaccess.ActionView, domainaccess.ActionUpdate, domainaccess.ActionDelete, domainaccess.ActionRestart, domainaccess.ActionScale, domainaccess.ActionSuspend}
	default:
		return nil
	}
}

func narrowAllowedActions(existing, allowed []string) []string {
	if len(existing) == 0 {
		return append([]string(nil), allowed...)
	}
	result := make([]string, 0, len(existing))
	for _, action := range existing {
		if slices.Contains(allowed, action) {
			result = append(result, action)
		}
	}
	return result
}
func (s *resourceAccess) recordAudit(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, kind, name, action, result, summary string) error {
	meta := requestctx.FromContext(ctx)
	return s.audit.Record(ctx, domainaudit.Entry{
		ActorID:       principal.UserID,
		ActorName:     principal.UserName,
		Roles:         principal.Roles,
		Teams:         principal.Teams,
		ClusterID:     clusterID,
		Namespace:     namespace,
		ResourceKind:  kind,
		ResourceName:  name,
		Action:        action,
		Result:        result,
		Summary:       summary,
		RequestPath:   meta.Path,
		RequestMethod: meta.Method,
		RequestID:     meta.RequestID,
		SourceIP:      meta.SourceIP,
		Metadata: map[string]any{
			"source": meta.Source,
		},
	})
}
func (s *resourceAccess) recordOperation(ctx context.Context, principal domainidentity.Principal, operationType, clusterID, namespace, kind, name, summary string, metadata map[string]any) {
	if s.operations == nil {
		return
	}
	if metadata == nil {
		metadata = map[string]any{}
	}
	_ = s.operations.Record(ctx, operationentry.New(
		ctx,
		principal,
		operationType,
		map[string]any{
			"module":       "platform",
			"clusterId":    clusterID,
			"namespace":    namespace,
			"resourceKind": kind,
			"resourceName": name,
			"targetId":     name,
			"targetLabel":  name,
		},
		"success",
		summary,
		metadata,
	))
}
func (s *resourceAccess) authorizeRuntimePermission(ctx context.Context, principal domainidentity.Principal, permissionKey string) error {
	if s.permissions == nil {
		return fmt.Errorf("%w: runtime permission resolver unavailable for %s", apperrors.ErrAccessDenied, strings.TrimSpace(permissionKey))
	}
	return s.permissions.Authorize(ctx, principal, permissionKey)
}

func clusterWideResourceScope(decision domainaccess.Decision) bool {
	scope := decision.ResourceScope
	return decision.Allowed && (scope == nil || (len(scope.Namespaces) == 0 && len(scope.ExcludedNamespaces) == 0 && len(scope.NamespaceSelectors) == 0 && len(scope.ExcludedNamespaceSelectors) == 0 && scope.LabelSelector == ""))
}

func filterScopedNamespaceItems[T any](items []T, decision domainaccess.Decision, namespaceOf func(T) string) []T {
	if decision.ResourceScope == nil {
		return items
	}
	// Generic resource views do not carry namespace labels. Selector-only
	// scopes therefore fail closed; Namespace inventory resolves selectors to
	// concrete visible names before the user enters a namespaced resource page.
	if len(decision.ResourceScope.ExcludedNamespaceSelectors) > 0 || (len(decision.ResourceScope.Namespaces) == 0 && len(decision.ResourceScope.NamespaceSelectors) > 0) {
		return nil
	}
	allowed := make(map[string]struct{}, len(decision.ResourceScope.Namespaces))
	for _, namespace := range decision.ResourceScope.Namespaces {
		allowed[namespace] = struct{}{}
	}
	excluded := make(map[string]struct{}, len(decision.ResourceScope.ExcludedNamespaces))
	for _, namespace := range decision.ResourceScope.ExcludedNamespaces {
		excluded[namespace] = struct{}{}
	}
	filtered := make([]T, 0, len(items))
	for _, item := range items {
		namespace := namespaceOf(item)
		if _, denied := excluded[namespace]; denied {
			continue
		}
		if len(allowed) > 0 {
			if _, ok := allowed[namespace]; !ok {
				continue
			}
		}
		filtered = append(filtered, item)
	}
	return filtered
}

func needsPostListScopeFilter(namespace string, decision domainaccess.Decision) bool {
	if strings.TrimSpace(namespace) != "" || decision.ResourceScope == nil {
		return false
	}
	scope := decision.ResourceScope
	return len(scope.Namespaces) > 0 || len(scope.ExcludedNamespaces) > 0 || len(scope.NamespaceSelectors) > 0 || len(scope.ExcludedNamespaceSelectors) > 0
}

func singleScopedNamespace(namespace string, decision domainaccess.Decision) (string, bool) {
	if strings.TrimSpace(namespace) != "" || decision.ResourceScope == nil {
		return "", false
	}
	scope := decision.ResourceScope
	if len(scope.NamespaceSelectors) > 0 || len(scope.ExcludedNamespaceSelectors) > 0 {
		return "", false
	}
	excluded := make(map[string]struct{}, len(scope.ExcludedNamespaces))
	for _, name := range scope.ExcludedNamespaces {
		excluded[strings.TrimSpace(name)] = struct{}{}
	}
	selected := ""
	for _, name := range scope.Namespaces {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if _, denied := excluded[name]; denied {
			continue
		}
		if selected != "" && selected != name {
			return "", false
		}
		selected = name
	}
	return selected, selected != ""
}

func resourceGroupForKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "pod", "deployment", "statefulset", "daemonset", "job", "cronjob", "replicaset", "replicationcontroller":
		return "workloads"
	case "configmap", "secret", "horizontalpodautoscaler", "poddisruptionbudget", "priorityclass", "runtimeclass", "resourcequota", "limitrange", "lease", "mutatingwebhookconfiguration", "validatingwebhookconfiguration":
		return "configuration"
	case "service", "ingress", "endpointslice", "networkpolicy", "gatewayclass", "gateway", "httproute", "grpcroute", "backendtlspolicy", "referencegrant", "ingressclass", "portforward":
		return "network"
	case "persistentvolumeclaim", "persistentvolume", "storageclass":
		return "storage"
	case "serviceaccount", "role", "rolebinding", "clusterrole", "clusterrolebinding":
		return "access-control"
	case "customresourcedefinition", "customresource", "helmchart", "helmrelease", "workloadcronjob":
		return "extensions"
	case "namespace", "node", "cluster":
		return "inventory"
	default:
		return ""
	}
}

func resourceGroupForResolvedResource(group, resource, kind string) string {
	group = strings.ToLower(strings.TrimSpace(group))
	resource = strings.ToLower(strings.TrimSpace(resource))
	key := group + "/" + resource
	switch key {
	case "/pods", "apps/deployments", "apps/statefulsets", "apps/daemonsets", "apps/replicasets", "batch/jobs", "batch/cronjobs":
		return "workloads"
	case "/configmaps", "/secrets", "/resourcequotas", "/limitranges", "autoscaling/horizontalpodautoscalers", "policy/poddisruptionbudgets", "coordination.k8s.io/leases", "node.k8s.io/runtimeclasses", "scheduling.k8s.io/priorityclasses", "admissionregistration.k8s.io/mutatingwebhookconfigurations", "admissionregistration.k8s.io/validatingwebhookconfigurations":
		return "configuration"
	case "/services", "networking.k8s.io/ingresses", "networking.k8s.io/networkpolicies", "networking.k8s.io/ingressclasses", "discovery.k8s.io/endpointslices", "gateway.networking.k8s.io/gatewayclasses", "gateway.networking.k8s.io/gateways", "gateway.networking.k8s.io/httproutes", "gateway.networking.k8s.io/grpcroutes", "gateway.networking.k8s.io/backendtlspolicies", "gateway.networking.k8s.io/referencegrants":
		return "network"
	case "/persistentvolumeclaims", "/persistentvolumes", "storage.k8s.io/storageclasses":
		return "storage"
	case "/serviceaccounts", "rbac.authorization.k8s.io/roles", "rbac.authorization.k8s.io/rolebindings", "rbac.authorization.k8s.io/clusterroles", "rbac.authorization.k8s.io/clusterrolebindings":
		return "access-control"
	case "/namespaces", "/nodes":
		return "inventory"
	case "apiextensions.k8s.io/customresourcedefinitions":
		return "extensions"
	}
	if group == "" && resource == "" {
		return resourceGroupForKind(kind)
	}
	return "extensions"
}
func stringifyActions(actions []domainaccess.Action) []string {
	values := make([]string, 0, len(actions))
	for _, action := range actions {
		values = append(values, string(action))
	}
	return values
}
func displayNamespace(namespace string) string {
	if strings.TrimSpace(namespace) == "" {
		return "all-namespaces"
	}
	return namespace
}
