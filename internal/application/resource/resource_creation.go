package resource

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaccess "github.com/opensoha/soha/internal/domain/access"
	domaincluster "github.com/opensoha/soha/internal/domain/cluster"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/operationentry"
	"github.com/opensoha/soha/internal/platform/redaction"
)

type resourceCreateRiskPolicy interface {
	Check(context.Context, domainidentity.Principal, HighRiskResourceRequest) error
}

// ResourceCreation owns manifest decoding, final scope resolution,
// authorization, dry-run and create ordering for every YAML creation entry.
type ResourceCreation struct {
	*resourceAccess
	direct     DirectResourceCreator
	agent      AgentClientFactory[AgentResourceCreator]
	risk       resourceCreateRiskPolicy
	operations CreationOperationStore
	batches    ResourceCreationBatchRepository
	yaml       *GenericResources
}

func (s *ResourceCreation) PreflightCreate(ctx context.Context, principal domainidentity.Principal, clusterID string, request domainresource.ResourceCreateRequest) (domainresource.ResourceCreatePreflight, error) {
	request, err := normalizeResourceCreateRequest(request)
	if err != nil {
		return domainresource.ResourceCreatePreflight{}, err
	}
	if s == nil {
		return domainresource.ResourceCreatePreflight{}, fmt.Errorf("%w: resource creation service is not configured", apperrors.ErrClusterUnready)
	}
	if err := s.authorizeResourceCreationEntry(ctx, principal, request.Source); err != nil {
		return domainresource.ResourceCreatePreflight{}, err
	}
	preflight, _, _, err := s.preflightCreate(ctx, principal, clusterID, request)
	return preflight, err
}

func (s *ResourceCreation) preflightCreate(ctx context.Context, principal domainidentity.Principal, clusterID string, request domainresource.ResourceCreateRequest) (domainresource.ResourceCreatePreflight, domaincluster.Connection, []domainresource.ResolvedCreateManifest, error) {
	connection, manifests, err := s.resolveCreateManifests(ctx, principal, clusterID, request)
	if err != nil {
		return domainresource.ResourceCreatePreflight{}, connection, nil, err
	}
	if isScopedResourceCreateSource(request.Source) && len(manifests) != 1 {
		return domainresource.ResourceCreatePreflight{}, connection, nil, fmt.Errorf("%w: multi_document_not_allowed: list creation accepts exactly one document", apperrors.ErrInvalidArgument)
	}
	result := domainresource.ResourceCreatePreflight{
		Ready:       true,
		ContentHash: hashResourceCreateRequest(request),
		Documents:   make([]domainresource.ResourceCreateDocument, 0, len(manifests)),
	}
	identities := make(map[string]struct{}, len(manifests))
	for _, manifest := range manifests {
		document := s.preflightDocument(ctx, principal, clusterID, request, manifest)
		if document.Status == "ready" {
			identity := resourceCreateIdentity(document.Resource)
			if _, exists := identities[identity]; exists {
				document = failCreateDocument(document, "resource_kind_mismatch", fmt.Errorf("%w: duplicate resource identity %s", apperrors.ErrInvalidArgument, identity))
			} else {
				identities[identity] = struct{}{}
			}
		}
		if document.Status != "ready" {
			result.Ready = false
		}
		result.Documents = append(result.Documents, document)
	}
	return result, connection, manifests, nil
}

func resourceCreateIdentity(ref domainresource.ResourceCreateRef) string {
	return strings.Join([]string{ref.APIVersion, strings.ToLower(ref.Kind), ref.Namespace, ref.Name}, "|")
}

func (s *ResourceCreation) preflightDocument(ctx context.Context, principal domainidentity.Principal, clusterID string, request domainresource.ResourceCreateRequest, manifest domainresource.ResolvedCreateManifest) domainresource.ResourceCreateDocument {
	document := domainresource.ResourceCreateDocument{
		Index: manifest.Index, Resource: manifest.Ref, Status: "invalid",
		OriginalNamespace: manifest.Ref.Namespace, DocumentHash: manifest.ContentHash,
		Authorization: domainresource.ResourceCreateCheck{Reason: "not evaluated"},
		Capability:    domainresource.ResourceCreateCapability{Key: "resource.create", Status: "unsupported", Reason: "not evaluated"},
		DryRun:        domainresource.ResourceDryRunCheck{Message: "not evaluated"},
	}
	warnings, err := resolveManifestTarget(&manifest, request)
	document.Resource = manifest.Ref
	document.Warnings = warnings
	if err != nil {
		return failCreateDocument(document, createErrorCode(err), err)
	}
	resourceGroup := resourceGroupForResolvedResource(manifest.Group, manifest.Resource, manifest.Ref.Kind)
	connection, decision, err := s.authorizeResolvedResourceCreate(ctx, principal, clusterID, resourceGroup, manifest)
	if connection.Summary.ID != "" {
		document.Capability = resourceCreateCapability(connection)
	}
	if err != nil {
		document.Authorization = domainresource.ResourceCreateCheck{Reason: publicCreateError(err)}
		return failCreateDocument(document, "resource_create_denied", err)
	}
	document.Authorization = domainresource.ResourceCreateCheck{
		Allowed: decision.Allowed, Reason: decision.Reason, AllowedActions: stringifyActions(decision.AllowedActions),
		ClusterIDs: []string{connection.Summary.ID}, Namespaces: []string{}, ResourceGroups: []string{resourceGroup}, ResourceKinds: []string{manifest.Ref.Kind},
	}
	if decision.ResourceScope != nil {
		document.Authorization.ClusterIDs = append([]string(nil), decision.ResourceScope.Clusters...)
		document.Authorization.Namespaces = append([]string(nil), decision.ResourceScope.Namespaces...)
		if len(decision.ResourceScope.ResourceGroups) > 0 {
			document.Authorization.ResourceGroups = append([]string(nil), decision.ResourceScope.ResourceGroups...)
		}
		if len(decision.ResourceScope.ResourceKinds) > 0 {
			document.Authorization.ResourceKinds = append([]string(nil), decision.ResourceScope.ResourceKinds...)
		}
	}
	if namespace := createAuthorizationNamespace(manifest); namespace != "" && len(document.Authorization.Namespaces) == 0 {
		document.Authorization.Namespaces = []string{namespace}
	}
	if s.risk != nil {
		err = s.risk.Check(ctx, principal, HighRiskResourceRequest{
			APIVersion: manifest.Ref.APIVersion, Group: manifest.Group, Resource: manifest.Resource, Kind: manifest.Ref.Kind,
			ClusterID: clusterID, Namespace: manifest.Ref.Namespace, Object: manifest.Object,
		})
		if err != nil {
			_ = s.recordAudit(ctx, principal, clusterID, manifest.Ref.Namespace, manifest.Ref.Kind, manifest.Ref.Name, string(domainaccess.ActionCreate), "deny", publicCreateError(err))
			return failCreateDocument(document, createErrorCode(err), err)
		}
	}
	if err = s.dryRunCreateManifest(ctx, connection, clusterID, manifest); err != nil {
		if errors.Is(err, apperrors.ErrUnsupportedOperation) {
			document.Capability.Status = "unsupported"
			document.Capability.Reason = publicCreateError(err)
			return failCreateDocument(document, "resource_capability_unsupported", err)
		}
		document.DryRun = domainresource.ResourceDryRunCheck{Message: publicCreateResourceError(manifest.Ref.Kind, err)}
		document.Status = "invalid"
		document.ErrorCode = "resource_dry_run_failed"
		document.Error = publicCreateResourceError(manifest.Ref.Kind, err)
		return document
	}
	document.DryRun = domainresource.ResourceDryRunCheck{Valid: true}
	document.Status = "ready"
	document.ErrorCode = ""
	document.Error = ""
	return document
}

func (s *ResourceCreation) ExecuteCreate(ctx context.Context, principal domainidentity.Principal, clusterID string, request domainresource.ResourceCreateRequest) (domainresource.ResourceCreateExecution, error) {
	request, err := normalizeResourceCreateRequest(request)
	if err != nil {
		return domainresource.ResourceCreateExecution{}, err
	}
	if err := s.authorizeResourceCreationEntry(ctx, principal, request.Source); err != nil {
		return domainresource.ResourceCreateExecution{}, err
	}
	if existing, found, err := s.findExistingCreateBatch(ctx, principal, clusterID, request); err != nil {
		return domainresource.ResourceCreateExecution{}, err
	} else if found {
		return existing, nil
	}
	preflight, connection, manifests, err := s.preflightCreate(ctx, principal, clusterID, request)
	if err != nil {
		return domainresource.ResourceCreateExecution{}, err
	}
	if !preflight.Ready {
		return executionFromRejectedPreflight(preflight), preflightRejectionError(preflight)
	}
	if err := resolveCreateManifestTargets(manifests, request); err != nil {
		return domainresource.ResourceCreateExecution{}, err
	}
	operationID := uuid.NewString()
	result := domainresource.ResourceCreateExecution{
		OperationID: operationID, ClusterID: clusterID, ContentHash: preflight.ContentHash, Status: "running",
		Documents: make([]domainresource.ResourceCreateExecutionDocument, len(manifests)),
	}
	for index, manifest := range manifests {
		result.Documents[index] = domainresource.ResourceCreateExecutionDocument{Index: manifest.Index, Resource: manifest.Ref, Status: "not_started", DocumentHash: manifest.ContentHash}
	}
	if s.batches != nil {
		key := request.RequestID
		if key == "" {
			// Legacy list creates still need a durable receipt before the Kubernetes write.
			key = operationID
		}
		claim, claimErr := s.batches.Claim(ctx, principal.UserID, clusterID, key, result.ContentHash, result.Documents)
		if claimErr != nil {
			return domainresource.ResourceCreateExecution{}, claimErr
		}
		if !claim.Created {
			return executionFromResourceCreateBatch(claim.Batch), nil
		}
		operationID = claim.Batch.ID
		result.OperationID = operationID
	}
	_ = s.recordCreateBatch(ctx, principal, clusterID, request.RequestID, result, "running")
	result.Status = "succeeded"
	for index, manifest := range manifests {
		created, createErr := s.createResolvedManifest(ctx, connection, operationID, clusterID, manifest)
		if createErr != nil {
			result.Status = "failed"
			if index > 0 {
				result.Status = "partial"
			}
			result.Documents[index].Status = "failed"
			result.Documents[index].ErrorCode = createErrorCode(createErr)
			result.Documents[index].Error = publicCreateResourceError(manifest.Ref.Kind, createErr)
			_ = s.recordAudit(ctx, principal, clusterID, manifest.Ref.Namespace, manifest.Ref.Kind, manifest.Ref.Name, string(domainaccess.ActionCreate), "failure", publicCreateResourceError(manifest.Ref.Kind, createErr))
			if persistErr := s.updateCreateBatchDocument(ctx, result.OperationID, result.Documents[index]); persistErr != nil {
				closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				_ = s.completeCreateBatch(closeCtx, result.OperationID, result.Status)
				cancel()
				return result, fmt.Errorf("persist failed resource creation result: %w", persistErr)
			}
			break
		}
		result.Documents[index].Status = "succeeded"
		result.Documents[index].Resource.Name = created.Name
		result.Documents[index].Resource.Namespace = created.Namespace
		result.Documents[index].Resource.UID = resourceCreateResponseUID(created.Content)
		_ = s.recordAudit(ctx, principal, clusterID, created.Namespace, created.Kind, created.Name, string(domainaccess.ActionCreate), "success", "created resource from manifest")
		s.recordCreateChild(ctx, principal, clusterID, request.RequestID, operationID, result.Documents[index])
		if persistErr := s.updateCreateBatchDocument(ctx, result.OperationID, result.Documents[index]); persistErr != nil {
			closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			_ = s.completeCreateBatch(closeCtx, result.OperationID, "partial")
			cancel()
			return result, fmt.Errorf("persist resource creation result: %w", persistErr)
		}
	}
	if persistErr := s.completeCreateBatch(ctx, result.OperationID, result.Status); persistErr != nil {
		return result, fmt.Errorf("complete resource creation batch: %w", persistErr)
	}
	_ = s.recordCreateBatch(ctx, principal, clusterID, request.RequestID, result, result.Status)
	return result, nil
}

func resolveCreateManifestTargets(manifests []domainresource.ResolvedCreateManifest, request domainresource.ResourceCreateRequest) error {
	for index := range manifests {
		if _, err := resolveManifestTarget(&manifests[index], request); err != nil {
			return err
		}
	}
	return nil
}

func (s *ResourceCreation) authorizeResourceCreationEntry(ctx context.Context, principal domainidentity.Principal, source domainresource.ResourceCreateSource) error {
	if source != domainresource.ResourceCreateSourceGlobal {
		return nil
	}
	if s == nil || s.permissions == nil {
		return fmt.Errorf("%w: global resource creation permission resolver is unavailable", apperrors.ErrAccessDenied)
	}
	if err := s.permissions.Authorize(ctx, principal, appaccess.PermPlatformResourceCreationUse); err != nil {
		return fmt.Errorf("%w: global resource creation permission is required", apperrors.ErrAccessDenied)
	}
	return nil
}

func (s *ResourceCreation) findExistingCreateBatch(ctx context.Context, principal domainidentity.Principal, clusterID string, request domainresource.ResourceCreateRequest) (domainresource.ResourceCreateExecution, bool, error) {
	if request.RequestID == "" || s.batches == nil {
		return domainresource.ResourceCreateExecution{}, false, nil
	}
	batch, err := s.batches.GetByIdentity(ctx, principal.UserID, clusterID, request.RequestID)
	if err != nil {
		if errors.Is(err, apperrors.ErrNotFound) {
			return domainresource.ResourceCreateExecution{}, false, nil
		}
		return domainresource.ResourceCreateExecution{}, false, fmt.Errorf("find resource creation batch: %w", err)
	}
	contentHash := hashResourceCreateRequest(request)
	if batch.ContentHash != contentHash {
		return domainresource.ResourceCreateExecution{}, false, fmt.Errorf("%w: idempotency key is already bound to different content", apperrors.ErrConflict)
	}
	if err := s.authorizeCreateBatch(ctx, principal, clusterID, batch); err != nil {
		return domainresource.ResourceCreateExecution{}, false, err
	}
	return executionFromResourceCreateBatch(batch), true, nil
}

func (s *ResourceCreation) resolveCreateManifests(ctx context.Context, principal domainidentity.Principal, clusterID string, request domainresource.ResourceCreateRequest) (domaincluster.Connection, []domainresource.ResolvedCreateManifest, error) {
	connection, err := s.loadConnection(ctx, clusterID)
	if err != nil {
		return domaincluster.Connection{}, nil, err
	}
	if connection.Summary.ConnectionMode == domaincluster.ConnectionModeAgent {
		capability := resourceCreateCapability(connection)
		if capability.Status != "available" {
			return connection, nil, unsupportedAgentOperation(capability.Reason)
		}
		if s.agent == nil {
			return connection, nil, unsupportedAgentOperation("resource create capability is not published by the control plane")
		}
		client, err := s.agent(connection)
		if err != nil {
			return connection, nil, err
		}
		manifests, err := client.ResolveCreateManifests(ctx, request.Content, domainresource.ResourceCreateMaxDocuments, func(ctx context.Context, apiVersion, kind, namespace string) error {
			return s.authorizeCustomCreateDiscovery(ctx, principal, clusterID, request, apiVersion, kind, namespace)
		})
		return connection, manifests, err
	}
	if s.direct == nil {
		return connection, nil, fmt.Errorf("%w: direct resource creation adapter is not configured", apperrors.ErrClusterUnready)
	}
	manifests, err := s.direct.ResolveCreateManifests(ctx, clusterID, request.Content, domainresource.ResourceCreateMaxDocuments)
	return connection, manifests, err
}

const customResourceCreatePermission = "platform.extensions.custom-resources.create"

func (s *ResourceCreation) authorizeResolvedResourceCreate(ctx context.Context, principal domainidentity.Principal, clusterID, resourceGroup string, manifest domainresource.ResolvedCreateManifest) (domaincluster.Connection, domainaccess.Decision, error) {
	if resourceGroup != "extensions" || (manifest.Group == "apiextensions.k8s.io" && manifest.Resource == "customresourcedefinitions") {
		return s.authorizeResourceGroup(ctx, principal, clusterID, createAuthorizationNamespace(manifest), resourceGroup, manifest.Ref.Kind, domainaccess.ActionCreate)
	}
	connection, decision, err := s.decideWithPermission(ctx, principal, clusterID, manifest.Ref.Namespace, resourceGroup, manifest.Ref.Kind, domainaccess.ActionCreate, customResourceCreatePermission)
	if err == nil && (!decision.Allowed || (!manifest.Ref.Namespaced && !clusterWideResourceScope(decision))) {
		_ = s.recordAudit(ctx, principal, connection.Summary.ID, manifest.Ref.Namespace, manifest.Ref.Kind, manifest.Ref.Name, string(domainaccess.ActionCreate), "deny", decision.Reason)
		err = apperrors.ErrAccessDenied
	}
	return connection, decision, err
}

func createAuthorizationNamespace(manifest domainresource.ResolvedCreateManifest) string {
	if manifest.Group == "" && manifest.Resource == "namespaces" {
		return manifest.Ref.Name
	}
	return manifest.Ref.Namespace
}

// The Agent's discovery list is privileged. Check the concrete manifest kind
// before any remote discovery, then check its resolved GVR and scope again.
func (s *ResourceCreation) authorizeCustomCreateDiscovery(ctx context.Context, principal domainidentity.Principal, clusterID string, request domainresource.ResourceCreateRequest, apiVersion, kind, namespace string) error {
	ref := domainresource.ResourceCreateRef{APIVersion: apiVersion, Kind: kind, Namespace: namespace}
	if err := validateCreateTarget(ref, request, "extensions"); err != nil {
		return err
	}
	// An explicit target denial must not fall through to an unrestricted lookup.
	// With no named target, only a cluster-wide grant can authorize discovery.
	if strings.TrimSpace(namespace) != "" || request.DefaultNamespace != "" {
		ref.Namespaced = true
		if _, err := resolveCreateTargetNamespace(&ref, request); err != nil {
			return err
		}
		connection, decision, err := s.decideWithPermission(ctx, principal, clusterID, ref.Namespace, "extensions", kind, domainaccess.ActionCreate, customResourceCreatePermission)
		if err != nil {
			return err
		}
		if !decision.Allowed {
			_ = s.recordAudit(ctx, principal, connection.Summary.ID, ref.Namespace, kind, "", string(domainaccess.ActionCreate), "deny", decision.Reason)
			return apperrors.ErrAccessDenied
		}
		return nil
	}
	connection, decision, err := s.decideWithPermission(ctx, principal, clusterID, "", "extensions", kind, domainaccess.ActionCreate, customResourceCreatePermission)
	if err != nil {
		return err
	}
	if !clusterWideResourceScope(decision) {
		_ = s.recordAudit(ctx, principal, connection.Summary.ID, namespace, kind, "", string(domainaccess.ActionCreate), "deny", decision.Reason)
		return apperrors.ErrAccessDenied
	}
	return nil
}

func (s *ResourceCreation) dryRunCreateManifest(ctx context.Context, connection domaincluster.Connection, clusterID string, manifest domainresource.ResolvedCreateManifest) error {
	if connection.Summary.ConnectionMode != domaincluster.ConnectionModeAgent {
		return s.direct.DryRunCreateManifest(ctx, clusterID, manifest, manifest.Ref.Namespace)
	}
	client, err := s.agent(connection)
	if err != nil {
		return err
	}
	return client.DryRunCreateManifest(ctx, "preflight-"+uuid.NewString(), agentResourceClusterID(connection, clusterID), manifest)
}

func (s *ResourceCreation) createResolvedManifest(ctx context.Context, connection domaincluster.Connection, operationID, clusterID string, manifest domainresource.ResolvedCreateManifest) (domainresource.ResourceYAMLView, error) {
	if connection.Summary.ConnectionMode != domaincluster.ConnectionModeAgent {
		return s.direct.CreateResolvedManifest(ctx, clusterID, manifest, manifest.Ref.Namespace)
	}
	client, err := s.agent(connection)
	if err != nil {
		return domainresource.ResourceYAMLView{}, err
	}
	return client.CreateResolvedManifest(ctx, operationID, agentResourceClusterID(connection, clusterID), manifest)
}

func agentResourceClusterID(connection domaincluster.Connection, fallback string) string {
	if clusterID, _ := connection.Metadata[domaincluster.MetadataAgentClusterID].(string); strings.TrimSpace(clusterID) != "" {
		return strings.TrimSpace(clusterID)
	}
	return fallback
}

func preflightRejectionError(preflight domainresource.ResourceCreatePreflight) error {
	for _, document := range preflight.Documents {
		if document.ErrorCode == "" {
			continue
		}
		sentinel := apperrors.ErrInvalidArgument
		if document.ErrorCode == "resource_create_denied" || document.ErrorCode == "high_risk_permission_required" || document.ErrorCode == "namespace_mismatch" {
			sentinel = apperrors.ErrAccessDenied
		}
		if document.ErrorCode == "resource_capability_unsupported" {
			sentinel = apperrors.ErrUnsupportedOperation
		}
		englishMessage, chineseMessage := resourcePreflightBusinessMessage(document.ErrorCode)
		return apperrors.NewBusiness(
			sentinel,
			document.ErrorCode,
			englishMessage,
			chineseMessage,
		)
	}
	return apperrors.NewBusiness(
		apperrors.ErrInvalidArgument,
		"resource_preflight_failed",
		"Resource creation preflight did not pass",
		"资源创建预检未通过，请检查清单和目标集群后重试",
	)
}

func resourcePreflightBusinessMessage(code string) (string, string) {
	switch code {
	case "resource_dry_run_failed":
		return "Kubernetes rejected the resource configuration; review the failed resource and field in the preflight result", "Kubernetes 拒绝了资源配置，请在预检结果中查看失败资源和字段原因"
	case "resource_create_denied", "high_risk_permission_required":
		return "You do not have permission to create one or more resources", "没有创建一个或多个资源的权限"
	case "resource_capability_unsupported":
		return "The target cluster connection does not support creating this resource", "目标集群当前的连接方式不支持创建此资源"
	case "namespace_mismatch", "namespace_required", "resource_kind_mismatch", "multi_document_not_allowed":
		return "The resource manifest does not match the selected target; review the preflight result", "资源清单与所选目标不匹配，请查看预检结果"
	default:
		return "The resource manifest did not pass preflight; review the preflight result", "资源清单未通过预检，请查看预检结果"
	}
}

func normalizeResourceCreateRequest(request domainresource.ResourceCreateRequest) (domainresource.ResourceCreateRequest, error) {
	request.DefaultNamespace = strings.TrimSpace(request.DefaultNamespace)
	request.ResourceGroup = strings.TrimSpace(request.ResourceGroup)
	request.ExpectedAPIVersion = strings.TrimSpace(request.ExpectedAPIVersion)
	request.ExpectedKind = strings.TrimSpace(request.ExpectedKind)
	request.RequestID = strings.TrimSpace(request.RequestID)
	if request.Source != domainresource.ResourceCreateSourceList && request.Source != domainresource.ResourceCreateSourceGlobal && request.Source != domainresource.ResourceCreateSourceForm {
		return request, fmt.Errorf("%w: create source must be list or global", apperrors.ErrInvalidArgument)
	}
	if strings.TrimSpace(request.Content) == "" {
		return request, fmt.Errorf("%w: yaml content is required", apperrors.ErrInvalidArgument)
	}
	if len(request.Content) > domainresource.ResourceCreateMaxBodyBytes {
		return request, fmt.Errorf("%w: yaml content exceeds %d bytes", apperrors.ErrInvalidArgument, domainresource.ResourceCreateMaxBodyBytes)
	}
	if isScopedResourceCreateSource(request.Source) && request.ExpectedKind == "" {
		return request, fmt.Errorf("%w: expectedKind is required for list creation", apperrors.ErrInvalidArgument)
	}
	return request, nil
}

func validateCreateTarget(ref domainresource.ResourceCreateRef, request domainresource.ResourceCreateRequest, resolvedGroup string) error {
	if request.ExpectedKind != "" && !strings.EqualFold(request.ExpectedKind, ref.Kind) {
		return fmt.Errorf("%w: resource_kind_mismatch: manifest kind %s does not match %s", apperrors.ErrInvalidArgument, ref.Kind, request.ExpectedKind)
	}
	if request.ExpectedAPIVersion != "" && request.ExpectedAPIVersion != ref.APIVersion {
		return fmt.Errorf("%w: resource_kind_mismatch: manifest apiVersion %s does not match %s", apperrors.ErrInvalidArgument, ref.APIVersion, request.ExpectedAPIVersion)
	}
	if request.ResourceGroup != "" && !strings.EqualFold(request.ResourceGroup, resolvedGroup) {
		return fmt.Errorf("%w: resource_kind_mismatch: manifest resource group %s does not match %s", apperrors.ErrInvalidArgument, resolvedGroup, request.ResourceGroup)
	}
	return nil
}

func resolveManifestTarget(manifest *domainresource.ResolvedCreateManifest, request domainresource.ResourceCreateRequest) ([]domainresource.ResourceCreateWarning, error) {
	if err := validateCreateTarget(manifest.Ref, request, resourceGroupForResolvedResource(manifest.Group, manifest.Resource, manifest.Ref.Kind)); err != nil {
		return nil, err
	}
	if manifest.Group == "" && manifest.Resource == "namespaces" {
		metadata, _ := manifest.Object["metadata"].(map[string]any)
		if generated, _ := metadata["generateName"].(string); generated != "" {
			return nil, fmt.Errorf("%w: Namespace creation requires metadata.name", apperrors.ErrInvalidArgument)
		}
	}
	return resolveCreateTargetNamespace(&manifest.Ref, request)
}

func resolveCreateTargetNamespace(ref *domainresource.ResourceCreateRef, request domainresource.ResourceCreateRequest) ([]domainresource.ResourceCreateWarning, error) {
	explicitNamespace := strings.TrimSpace(ref.Namespace)
	if !ref.Namespaced {
		ref.Namespace = ""
		if explicitNamespace == "" {
			return nil, nil
		}
		return []domainresource.ResourceCreateWarning{{
			Code: "cluster_scoped_namespace_ignored", Message: "metadata.namespace is ignored for cluster-scoped resources",
		}}, nil
	}
	if isScopedResourceCreateSource(request.Source) {
		if request.DefaultNamespace == "" {
			return nil, fmt.Errorf("%w: namespace_required: list creation requires a namespace", apperrors.ErrInvalidArgument)
		}
		if explicitNamespace != "" && explicitNamespace != request.DefaultNamespace {
			return nil, fmt.Errorf("%w: namespace_mismatch: manifest namespace %s does not match list namespace %s", apperrors.ErrAccessDenied, explicitNamespace, request.DefaultNamespace)
		}
		ref.Namespace = request.DefaultNamespace
		return nil, nil
	}
	if explicitNamespace != "" {
		ref.Namespace = explicitNamespace
		return nil, nil
	}
	if request.DefaultNamespace == "" {
		return nil, fmt.Errorf("%w: namespace_required: manifest or default namespace is required", apperrors.ErrInvalidArgument)
	}
	ref.Namespace = request.DefaultNamespace
	return nil, nil
}

func isScopedResourceCreateSource(source domainresource.ResourceCreateSource) bool {
	return source == domainresource.ResourceCreateSourceList || source == domainresource.ResourceCreateSourceForm
}

func failCreateDocument(document domainresource.ResourceCreateDocument, code string, err error) domainresource.ResourceCreateDocument {
	document.Status = "invalid"
	document.ErrorCode = code
	document.Error = publicCreateError(err)
	return document
}

func executionFromRejectedPreflight(preflight domainresource.ResourceCreatePreflight) domainresource.ResourceCreateExecution {
	result := domainresource.ResourceCreateExecution{ContentHash: preflight.ContentHash, Status: "rejected", Documents: make([]domainresource.ResourceCreateExecutionDocument, len(preflight.Documents))}
	for index, document := range preflight.Documents {
		result.Documents[index] = domainresource.ResourceCreateExecutionDocument{Index: document.Index, Resource: document.Resource, Status: "not_started", ErrorCode: document.ErrorCode, Error: document.Error, DocumentHash: document.DocumentHash}
	}
	return result
}

func executionFromResourceCreateBatch(batch domainresource.ResourceCreateBatch) domainresource.ResourceCreateExecution {
	status := string(batch.Status)
	if batch.Status == domainresource.ResourceCreateBatchFailed {
		for _, document := range batch.Documents {
			if document.Status == "succeeded" {
				status = "partial"
				break
			}
		}
	}
	return domainresource.ResourceCreateExecution{OperationID: batch.ID, ClusterID: batch.ClusterID, ContentHash: batch.ContentHash, Status: status, Documents: batch.Documents}
}

func (s *ResourceCreation) updateCreateBatchDocument(ctx context.Context, batchID string, document domainresource.ResourceCreateExecutionDocument) error {
	if s.batches != nil && batchID != "" {
		return s.batches.UpdateDocument(ctx, batchID, document)
	}
	return nil
}

func (s *ResourceCreation) completeCreateBatch(ctx context.Context, batchID, status string) error {
	if s.batches == nil || batchID == "" {
		return nil
	}
	batchStatus := domainresource.ResourceCreateBatchSucceeded
	if status != "succeeded" {
		batchStatus = domainresource.ResourceCreateBatchFailed
	}
	_, err := s.batches.Complete(ctx, batchID, batchStatus)
	return err
}

func (s *ResourceCreation) recordCreateBatch(ctx context.Context, principal domainidentity.Principal, clusterID, requestID string, result domainresource.ResourceCreateExecution, status string) error {
	if s.operations == nil {
		return nil
	}
	documents := make([]map[string]any, 0, len(result.Documents))
	for _, document := range result.Documents {
		documents = append(documents, map[string]any{
			"index": document.Index, "apiVersion": document.Resource.APIVersion, "kind": document.Resource.Kind,
			"name": document.Resource.Name, "namespace": document.Resource.Namespace, "status": document.Status,
			"errorCode": document.ErrorCode,
		})
	}
	entry := operationentry.New(ctx, principal, "platform.resource_creation.batch", map[string]any{
		"module": "platform", "clusterId": clusterID, "targetId": result.OperationID,
		"targetLabel": result.OperationID,
	}, status, "resource creation batch "+status, map[string]any{
		"operationId": result.OperationID, "contentHash": result.ContentHash, "documents": documents,
	})
	if requestID != "" {
		entry.RequestID = requestID
	}
	return s.operations.Record(ctx, entry)
}

func (s *ResourceCreation) recordCreateChild(ctx context.Context, principal domainidentity.Principal, clusterID, requestID, operationID string, document domainresource.ResourceCreateExecutionDocument) {
	if s.operations == nil {
		return
	}
	entry := operationentry.New(ctx, principal, "platform.resource_creation.resource", map[string]any{
		"module": "platform", "clusterId": clusterID, "namespace": document.Resource.Namespace,
		"resourceKind": document.Resource.Kind, "resourceName": document.Resource.Name,
		"targetId": document.Resource.Name, "targetLabel": document.Resource.Name,
	}, "success", "created resource from manifest", map[string]any{
		"operationId": operationID, "documentIndex": document.Index, "apiVersion": document.Resource.APIVersion,
	})
	if requestID != "" {
		entry.RequestID = requestID
	}
	_ = s.operations.Record(ctx, entry)
}

func hashResourceCreateRequest(request domainresource.ResourceCreateRequest) string {
	payload, _ := json.Marshal(struct {
		Source             domainresource.ResourceCreateSource `json:"source"`
		DefaultNamespace   string                              `json:"defaultNamespace,omitempty"`
		ResourceGroup      string                              `json:"resourceGroup,omitempty"`
		ExpectedAPIVersion string                              `json:"expectedApiVersion,omitempty"`
		ExpectedKind       string                              `json:"expectedKind,omitempty"`
		Content            string                              `json:"content"`
	}{
		Source: request.Source, DefaultNamespace: request.DefaultNamespace, ResourceGroup: request.ResourceGroup,
		ExpectedAPIVersion: request.ExpectedAPIVersion, ExpectedKind: request.ExpectedKind, Content: request.Content,
	})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func createErrorCode(err error) string {
	message := err.Error()
	for _, code := range []string{"resource_kind_mismatch", "namespace_mismatch", "namespace_required", "multi_document_not_allowed", "high_risk_permission_required"} {
		if strings.Contains(message, code) {
			return code
		}
	}
	switch {
	case errors.Is(err, apperrors.ErrAccessDenied):
		return "resource_create_denied"
	case errors.Is(err, apperrors.ErrUnsupportedOperation):
		return "resource_capability_unsupported"
	case errors.Is(err, apperrors.ErrConflict):
		return "resource_already_exists"
	default:
		return "resource_create_failed"
	}
}

func publicCreateError(err error) string {
	if err == nil {
		return ""
	}
	return redaction.Text(strings.TrimSpace(err.Error()))
}

func publicCreateResourceError(kind string, err error) string {
	if strings.EqualFold(strings.TrimSpace(kind), "Secret") {
		return "Kubernetes rejected the Secret resource; sensitive provider details were omitted"
	}
	var business *apperrors.BusinessError
	if errors.As(err, &business) {
		return business.Message("")
	}
	if strings.TrimSpace(kind) == "" {
		kind = "resource"
	}
	return fmt.Sprintf("Kubernetes could not validate the %s resource; try again or contact an administrator", strings.TrimSpace(kind))
}
