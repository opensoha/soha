package manifestruntime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	contractresource "github.com/opensoha/soha/contracts/resource"
	resourceruntime "github.com/opensoha/soha/contracts/resource/runtime"

	domainmanifest "github.com/opensoha/soha/internal/domain/manifest"
	k8sinfra "github.com/opensoha/soha/internal/infrastructure/kubernetes"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/restmapper"
	sigyaml "sigs.k8s.io/yaml"
)

const manifestRuntimeTimeout = 30 * time.Second

type Direct struct{ clusters *k8sinfra.Manager }

func NewDirect(clusters *k8sinfra.Manager) *Direct { return &Direct{clusters: clusters} }

func (d *Direct) Execute(ctx context.Context, payload domainmanifest.TaskPayload) (domainmanifest.TaskResult, error) {
	if d == nil || d.clusters == nil {
		return domainmanifest.TaskResult{}, fmt.Errorf("manifest direct runtime is unavailable")
	}
	bundle, err := d.clusters.Bundle(ctx, payload.ClusterID)
	if err != nil {
		return domainmanifest.TaskResult{}, fmt.Errorf("resolve manifest cluster: %w", err)
	}
	mapper, err := directMapper(bundle)
	if err != nil {
		return domainmanifest.TaskResult{}, err
	}
	if err := validateRootRuntimePayload(payload); err != nil {
		return domainmanifest.TaskResult{}, err
	}
	switch payload.Action {
	case domainmanifest.TaskActionPreflight:
		return preflightDocuments(ctx, bundle.Dynamic, mapper, payload)
	case domainmanifest.TaskActionApply, domainmanifest.TaskActionRepair, domainmanifest.TaskActionRollback:
		return applyDocuments(ctx, bundle.Dynamic, mapper, payload)
	case domainmanifest.TaskActionObserve, domainmanifest.TaskActionAdopt:
		return observeDocuments(ctx, bundle.Dynamic, mapper, payload)
	case domainmanifest.TaskActionDelete:
		return deleteDocuments(ctx, bundle.Dynamic, mapper, payload)
	case domainmanifest.TaskActionRolloutControl:
		return executeRolloutDocuments(ctx, bundle.Dynamic, payload)
	default:
		return domainmanifest.TaskResult{}, fmt.Errorf("unsupported manifest action %q", payload.Action)
	}
}

type restMapper interface {
	RESTMapping(schema.GroupKind, ...string) (*meta.RESTMapping, error)
}

func directMapper(bundle *k8sinfra.Bundle) (restMapper, error) {
	resources, err := restmapper.GetAPIGroupResources(bundle.Discovery)
	if err != nil {
		return nil, fmt.Errorf("discover Kubernetes resources: %w", err)
	}
	return restmapper.NewDiscoveryRESTMapper(resources), nil
}

func preflightDocuments(ctx context.Context, client dynamic.Interface, mapper restMapper, payload domainmanifest.TaskPayload) (domainmanifest.TaskResult, error) {
	if isRolloutTask(payload) {
		return executeRolloutDocuments(ctx, client, payload)
	}
	if isGitOpsTask(payload) {
		return executeGitOpsDocuments(ctx, client, mapper, payload)
	}
	diagnostics := make([]domainmanifest.Diagnostic, 0)
	for _, document := range payload.Documents {
		if payload.RootResource == nil && domainmanifest.SensitiveKind(document.APIVersion, document.Kind) {
			if err := validateDeclarativeCRFields(document); err != nil {
				diagnostics = append(diagnostics, runtimeDiagnostic("dry_run", document, err))
				continue
			}
		}
		_, _, err := patchDocument(ctx, client, mapper, payload, document, true)
		if err != nil {
			diagnostics = append(diagnostics, runtimeDiagnostic("dry_run", document, err))
		}
	}
	ready := len(diagnostics) == 0
	return domainmanifest.TaskResult{
		InitializationPlanID: payload.InitializationPlanID, Action: payload.Action, DeploymentID: payload.DeploymentID, Generation: payload.Generation,
		RenderedDigest: payload.RenderedDigest, Diagnostics: diagnostics, Inventory: []domainmanifest.ResourceInventory{},
		Preflight: &domainmanifest.PreflightResult{InitializationPlanID: payload.InitializationPlanID, Ready: ready, Capability: "available", RenderedDigest: payload.RenderedDigest, ResourceCount: len(payload.Documents), Diagnostics: diagnostics},
	}, nil
}

func applyDocuments(ctx context.Context, client dynamic.Interface, mapper restMapper, payload domainmanifest.TaskPayload) (domainmanifest.TaskResult, error) {
	if isRolloutTask(payload) {
		return executeRolloutDocuments(ctx, client, payload)
	}
	if isGitOpsTask(payload) {
		return executeGitOpsDocuments(ctx, client, mapper, payload)
	}
	diagnostics := make([]domainmanifest.Diagnostic, 0)
	inventory := make([]domainmanifest.ResourceInventory, 0, len(payload.Documents))
	for _, document := range payload.Documents {
		applied, desired, err := patchDocument(ctx, client, mapper, payload, document, false)
		if err != nil {
			diagnostics = append(diagnostics, runtimeDiagnostic("apply", document, err))
			continue
		}
		inventory = append(inventory, inventoryItem(payload, document, desired, applied))
	}
	result := domainmanifest.TaskResult{InitializationPlanID: payload.InitializationPlanID, Action: payload.Action, DeploymentID: payload.DeploymentID, Generation: payload.Generation, RenderedDigest: payload.RenderedDigest, Diagnostics: diagnostics, Inventory: inventory}
	if len(diagnostics) > 0 {
		return result, fmt.Errorf("manifest apply failed for %d resource(s)", len(diagnostics))
	}
	if payload.DeletionPolicy == domainmanifest.DeletionPolicyDeleteManaged && payload.RootResource == nil && payload.InitializationPlanID == "" {
		pruned, pruneDiags := pruneOrphanedManagedResources(ctx, client, mapper, payload)
		result.PrunedResources = pruned
		result.Diagnostics = append(result.Diagnostics, pruneDiags...)
	}
	return result, nil
}

func deleteDocuments(ctx context.Context, client dynamic.Interface, mapper restMapper, payload domainmanifest.TaskPayload) (domainmanifest.TaskResult, error) {
	if isRolloutTask(payload) || isGitOpsTask(payload) || payload.RootResource != nil || payload.InitializationPlanID != "" {
		return domainmanifest.TaskResult{}, fmt.Errorf("delete action is unsupported for this manifest target")
	}
	targets := make([]domainmanifest.ResourceInventory, 0, len(payload.Inventory)+len(payload.Documents))
	if len(payload.Inventory) > 0 {
		targets = append(targets, payload.Inventory...)
	} else {
		for _, doc := range payload.Documents {
			targets = append(targets, domainmanifest.ResourceInventory{
				APIVersion: doc.APIVersion, Kind: doc.Kind, Namespace: doc.Namespace, Name: doc.Name,
			})
		}
	}
	pruned, diagnostics := deleteManagedTargets(ctx, client, mapper, payload, targets)
	result := domainmanifest.TaskResult{
		Action: payload.Action, DeploymentID: payload.DeploymentID, Generation: payload.Generation,
		RenderedDigest: payload.RenderedDigest, Diagnostics: diagnostics,
		Inventory: []domainmanifest.ResourceInventory{}, PrunedResources: pruned,
	}
	if len(diagnostics) > 0 {
		return result, fmt.Errorf("manifest delete failed for %d resource(s)", len(diagnostics))
	}
	return result, nil
}

func pruneOrphanedManagedResources(ctx context.Context, client dynamic.Interface, mapper restMapper, payload domainmanifest.TaskPayload) ([]domainmanifest.PrunedResource, []domainmanifest.Diagnostic) {
	desired := make(map[string]struct{}, len(payload.Documents))
	for _, doc := range payload.Documents {
		desired[resourceIdentityKey(doc.APIVersion, doc.Kind, doc.Namespace, doc.Name)] = struct{}{}
	}
	orphans := make([]domainmanifest.ResourceInventory, 0)
	for _, item := range payload.Inventory {
		if _, keep := desired[resourceIdentityKey(item.APIVersion, item.Kind, item.Namespace, item.Name)]; !keep {
			orphans = append(orphans, item)
		}
	}
	if len(orphans) == 0 {
		return nil, nil
	}
	return deleteManagedTargets(ctx, client, mapper, payload, orphans)
}

func deleteManagedTargets(ctx context.Context, client dynamic.Interface, mapper restMapper, payload domainmanifest.TaskPayload, targets []domainmanifest.ResourceInventory) ([]domainmanifest.PrunedResource, []domainmanifest.Diagnostic) {
	pruned := make([]domainmanifest.PrunedResource, 0, len(targets))
	diagnostics := make([]domainmanifest.Diagnostic, 0)
	fieldManager := firstString(payload.FieldManager, "opensoha-delivery/v1")
	bg := metav1.DeletePropagationBackground
	for _, item := range targets {
		if restriction := managedTargetPruneRestriction(item, payload.Namespace); restriction != "" {
			pruned = append(pruned, domainmanifest.PrunedResource{APIVersion: item.APIVersion, Kind: item.Kind, Namespace: item.Namespace, Name: item.Name, UID: item.UID, Status: "skipped", Message: restriction})
			continue
		}
		gv, err := schema.ParseGroupVersion(item.APIVersion)
		if err != nil {
			diagnostics = append(diagnostics, domainmanifest.Diagnostic{Stage: "delete", Severity: "error", Code: "invalid_api_version", Message: err.Error(), APIVersion: item.APIVersion, Kind: item.Kind, Namespace: item.Namespace, Name: item.Name})
			continue
		}
		mapping, err := mapper.RESTMapping(schema.GroupKind{Group: gv.Group, Kind: item.Kind}, gv.Version)
		if err != nil {
			if meta.IsNoMatchError(err) {
				pruned = append(pruned, domainmanifest.PrunedResource{APIVersion: item.APIVersion, Kind: item.Kind, Namespace: item.Namespace, Name: item.Name, UID: item.UID, Status: "not_found", Message: "CRD or resource type is no longer registered"})
				continue
			}
			diagnostics = append(diagnostics, domainmanifest.Diagnostic{Stage: "delete", Severity: "error", Code: "runtime_error", Message: err.Error(), APIVersion: item.APIVersion, Kind: item.Kind, Namespace: item.Namespace, Name: item.Name})
			continue
		}
		if mapping.Scope.Name() != meta.RESTScopeNameNamespace {
			pruned = append(pruned, domainmanifest.PrunedResource{APIVersion: item.APIVersion, Kind: item.Kind, Namespace: item.Namespace, Name: item.Name, UID: item.UID, Status: "skipped", Message: "cluster-scoped resource cannot be pruned automatically"})
			continue
		}
		res := resourceInterface(client, mapping, item.Namespace)
		queryCtx, cancel := context.WithTimeout(ctx, manifestRuntimeTimeout)
		live, getErr := res.Get(queryCtx, item.Name, metav1.GetOptions{})
		cancel()
		if apierrors.IsNotFound(getErr) {
			pruned = append(pruned, domainmanifest.PrunedResource{APIVersion: item.APIVersion, Kind: item.Kind, Namespace: item.Namespace, Name: item.Name, UID: item.UID, Status: "not_found"})
			continue
		}
		if getErr != nil {
			diagnostics = append(diagnostics, domainmanifest.Diagnostic{Stage: "delete", Severity: "error", Code: "runtime_error", Message: getErr.Error(), APIVersion: item.APIVersion, Kind: item.Kind, Namespace: item.Namespace, Name: item.Name})
			continue
		}
		if item.UID != "" && string(live.GetUID()) != item.UID {
			pruned = append(pruned, domainmanifest.PrunedResource{APIVersion: item.APIVersion, Kind: item.Kind, Namespace: item.Namespace, Name: item.Name, UID: string(live.GetUID()), Status: "skipped", Message: "live resource UID differs from tracked inventory"})
			diagnostics = append(diagnostics, domainmanifest.Diagnostic{Stage: "delete", Severity: "warning", Code: "uid_mismatch", Message: "skipped pruning because live resource UID changed", APIVersion: item.APIVersion, Kind: item.Kind, Namespace: item.Namespace, Name: item.Name})
			continue
		}
		if item.UID == "" && !managedByFieldManager(live, fieldManager) && len(live.GetManagedFields()) > 0 {
			pruned = append(pruned, domainmanifest.PrunedResource{APIVersion: item.APIVersion, Kind: item.Kind, Namespace: item.Namespace, Name: item.Name, UID: string(live.GetUID()), Status: "skipped", Message: "live resource is not managed by this deployment field manager"})
			continue
		}
		liveUID := live.GetUID()
		delOpts := metav1.DeleteOptions{PropagationPolicy: &bg}
		if liveUID != "" {
			delOpts.Preconditions = &metav1.Preconditions{UID: &liveUID}
		}
		delCtx, delCancel := context.WithTimeout(ctx, manifestRuntimeTimeout)
		delErr := res.Delete(delCtx, item.Name, delOpts)
		delCancel()
		if apierrors.IsNotFound(delErr) {
			pruned = append(pruned, domainmanifest.PrunedResource{APIVersion: item.APIVersion, Kind: item.Kind, Namespace: item.Namespace, Name: item.Name, UID: string(liveUID), Status: "not_found"})
			continue
		}
		if delErr != nil {
			diagnostics = append(diagnostics, domainmanifest.Diagnostic{Stage: "delete", Severity: "error", Code: "runtime_error", Message: delErr.Error(), APIVersion: item.APIVersion, Kind: item.Kind, Namespace: item.Namespace, Name: item.Name})
			continue
		}
		pruned = append(pruned, domainmanifest.PrunedResource{APIVersion: item.APIVersion, Kind: item.Kind, Namespace: item.Namespace, Name: item.Name, UID: string(liveUID), Status: "deleted"})
	}
	return pruned, diagnostics
}

func managedTargetPruneRestriction(item domainmanifest.ResourceInventory, deploymentNamespace string) string {
	switch item.Kind {
	case "Namespace", "CustomResourceDefinition", "PersistentVolume":
		return "protected kind cannot be pruned automatically"
	}
	if item.Namespace == "" || item.Namespace != deploymentNamespace {
		return "resource is outside the deployment namespace"
	}
	return ""
}

func managedByFieldManager(obj *unstructured.Unstructured, manager string) bool {
	for _, entry := range obj.GetManagedFields() {
		if entry.Manager == manager {
			return true
		}
	}
	return false
}

func resourceIdentityKey(apiVersion, kind, namespace, name string) string {
	return apiVersion + "/" + kind + "/" + namespace + "/" + name
}

func validateDeclarativeCRFields(document domainmanifest.RenderedDocument) error {
	var object map[string]any
	if err := json.Unmarshal([]byte(document.Content), &object); err != nil {
		return err
	}
	if _, hasStatus := object["status"]; hasStatus {
		return fmt.Errorf("declarative custom resource must not specify top-level status")
	}
	if metaObj, ok := object["metadata"].(map[string]any); ok {
		for _, volatile := range []string{"uid", "resourceVersion", "managedFields"} {
			if _, exists := metaObj[volatile]; exists {
				return fmt.Errorf("declarative custom resource must not specify metadata.%s", volatile)
			}
		}
	}
	return nil
}

func observeDocuments(ctx context.Context, client dynamic.Interface, mapper restMapper, payload domainmanifest.TaskPayload) (domainmanifest.TaskResult, error) {
	if isRolloutTask(payload) {
		return executeRolloutDocuments(ctx, client, payload)
	}
	if isGitOpsTask(payload) {
		return executeGitOpsDocuments(ctx, client, mapper, payload)
	}
	diagnostics := make([]domainmanifest.Diagnostic, 0)
	inventory := make([]domainmanifest.ResourceInventory, 0, len(payload.Documents))
	driftResources := make([]domainmanifest.DriftResource, 0)
	adoptedByPath := make(map[string][]string)
	adoptedOrder := make([]string, 0)
	for _, document := range payload.Documents {
		desired, mapping, err := prepareRuntimeDocument(mapper, payload, document)
		if err != nil {
			diagnostics = append(diagnostics, runtimeDiagnostic("observe", document, err))
			continue
		}
		resource := resourceInterface(client, mapping, document.Namespace)
		queryCtx, cancel := context.WithTimeout(ctx, manifestRuntimeTimeout)
		live, getErr := resource.Get(queryCtx, document.Name, metav1.GetOptions{})
		if getErr == nil && payload.RootResource != nil && string(live.GetUID()) != payload.RootResource.UID {
			getErr = fmt.Errorf("root CR identity changed")
		}
		if getErr == nil {
			getErr = validateInitialObservation(payload, document, live)
		}
		cancel()
		if getErr != nil {
			diagnostics = append(diagnostics, runtimeDiagnostic("observe", document, getErr))
			continue
		}
		item := inventoryItem(payload, document, desired, live)
		item.Health, getErr = resourceruntime.ManifestHealth(ctx, client, live)
		if getErr != nil {
			diagnostics = append(diagnostics, runtimeDiagnostic("observe", document, getErr))
		}
		if payload.RootResource != nil {
			item.Health = "unknown"
		}
		inventory = append(inventory, item)
		fields := diffDesiredFields(desired.Object, live.Object, "")
		if len(fields) > 0 {
			fields = redactObservedDriftFields(document, fields, payload.RootResource != nil)
			driftResources = append(driftResources, domainmanifest.DriftResource{APIVersion: document.APIVersion, Kind: document.Kind, Namespace: document.Namespace, Name: document.Name, Fields: fields})
		}
		if payload.Action == domainmanifest.TaskActionAdopt && payload.RootResource == nil {
			projected := projectDesired(desired.Object, live.Object)
			projected = contractresource.RedactSensitiveMap(document.APIVersion, document.Kind, projected)
			if renderedYAML, yErr := sigyaml.Marshal(projected); yErr == nil {
				docPath := firstString(document.Path, document.Name+".yaml")
				if _, seen := adoptedByPath[docPath]; !seen {
					adoptedOrder = append(adoptedOrder, docPath)
				}
				adoptedByPath[docPath] = append(adoptedByPath[docPath], strings.TrimSpace(string(renderedYAML)))
			}
		}
	}
	var adoptedFiles []domainmanifest.File
	if len(adoptedOrder) > 0 {
		adoptedFiles = make([]domainmanifest.File, 0, len(adoptedOrder))
		for _, docPath := range adoptedOrder {
			adoptedFiles = append(adoptedFiles, domainmanifest.File{
				Path:    docPath,
				Content: strings.Join(adoptedByPath[docPath], "\n---\n") + "\n",
			})
		}
	}
	now := time.Now().UTC()
	drift := &domainmanifest.DriftReport{Drifted: len(driftResources) > 0, ObservedAt: now, Resources: driftResources, EvidenceRefs: []string{}}
	result := domainmanifest.TaskResult{InitializationPlanID: payload.InitializationPlanID, Action: payload.Action, DeploymentID: payload.DeploymentID, Generation: payload.Generation, RenderedDigest: payload.RenderedDigest, Diagnostics: diagnostics, Inventory: inventory, Drift: drift, AdoptedFiles: adoptedFiles}
	if len(diagnostics) > 0 {
		return result, fmt.Errorf("manifest observe failed for %d resource(s)", len(diagnostics))
	}
	return result, nil
}

func redactObservedDriftFields(document domainmanifest.RenderedDocument, fields []domainmanifest.DriftField, restricted bool) []domainmanifest.DriftField {
	if restricted {
		return []domainmanifest.DriftField{{Path: "/spec", DesiredValue: "[restricted]", ObservedValue: "[restricted]"}}
	}
	for i := range fields {
		if contractresource.IsSensitiveFieldPath(document.APIVersion, document.Kind, fields[i].Path) {
			fields[i].DesiredValue = "[redacted]"
			fields[i].ObservedValue = "[redacted]"
		}
	}
	return fields
}

func patchDocument(ctx context.Context, client dynamic.Interface, mapper restMapper, payload domainmanifest.TaskPayload, document domainmanifest.RenderedDocument, dryRun bool) (*unstructured.Unstructured, *unstructured.Unstructured, error) {
	desired, mapping, err := prepareRuntimeDocument(mapper, payload, document)
	if err != nil {
		return nil, nil, err
	}
	force := payload.ForceConflicts
	options := metav1.PatchOptions{FieldManager: firstString(payload.FieldManager, "opensoha-delivery/v1"), Force: &force}
	if dryRun {
		options.DryRun = []string{metav1.DryRunAll}
	}
	queryCtx, cancel := context.WithTimeout(ctx, manifestRuntimeTimeout)
	defer cancel()
	var applied *unstructured.Unstructured
	if payload.InitializationPlanID != "" {
		applied, err = createInitializedManifest(queryCtx, resourceInterface(client, mapping, document.Namespace), desired, options)
	} else if payload.RootResource != nil {
		applied, err = resourceruntime.ApplyRootCR(queryCtx, resourceInterface(client, mapping, document.Namespace), desired, *payload.RootResource, options)
	} else {
		applied, err = resourceruntime.ApplyManifest(queryCtx, resourceInterface(client, mapping, document.Namespace), desired, options)
	}
	return applied, desired, err
}

func prepareRuntimeDocument(mapper restMapper, payload domainmanifest.TaskPayload, document domainmanifest.RenderedDocument) (*unstructured.Unstructured, *meta.RESTMapping, error) {
	var object map[string]any
	if err := json.Unmarshal([]byte(document.Content), &object); err != nil {
		return nil, nil, fmt.Errorf("decode rendered document: %w", err)
	}
	desired := &unstructured.Unstructured{Object: object}
	digest := sha256.Sum256([]byte(document.Content))
	if desired.GetAPIVersion() != document.APIVersion || desired.GetKind() != document.Kind || desired.GetNamespace() != document.Namespace || desired.GetName() != document.Name || !strings.EqualFold(document.ContentDigest, hex.EncodeToString(digest[:])) {
		return nil, nil, fmt.Errorf("rendered document identity or digest does not match content")
	}
	gvk := desired.GroupVersionKind()
	mapping, err := mapper.RESTMapping(gvk.GroupKind(), gvk.Version)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve %s %s: %w", document.APIVersion, document.Kind, err)
	}
	if mapping.Scope.Name() == meta.RESTScopeNameNamespace {
		if strings.TrimSpace(document.Namespace) == "" || document.Namespace != payload.Namespace {
			return nil, nil, fmt.Errorf("resource namespace %q does not match binding namespace %q", document.Namespace, payload.Namespace)
		}
	} else if strings.TrimSpace(document.Namespace) != "" {
		return nil, nil, fmt.Errorf("cluster-scoped resource must not declare namespace")
	}
	return desired, mapping, nil
}

func resourceInterface(client dynamic.Interface, mapping *meta.RESTMapping, namespace string) dynamic.ResourceInterface {
	if mapping.Scope.Name() == meta.RESTScopeNameNamespace {
		return client.Resource(mapping.Resource).Namespace(namespace)
	}
	return client.Resource(mapping.Resource)
}

func inventoryItem(payload domainmanifest.TaskPayload, document domainmanifest.RenderedDocument, desired, live *unstructured.Unstructured) domainmanifest.ResourceInventory {
	projected := projectDesired(desired.Object, live.Object)
	observedDigest := digestObject(projected)
	item := domainmanifest.ResourceInventory{
		DeploymentID: payload.DeploymentID, Generation: payload.Generation, APIVersion: document.APIVersion,
		Kind: document.Kind, Namespace: live.GetNamespace(), Name: live.GetName(), UID: string(live.GetUID()),
		ResourceVersion: live.GetResourceVersion(), DesiredObjectDigest: document.ContentDigest,
		ObservedObjectDigest: observedDigest, Health: resourceHealth(live), LastObservedAt: time.Now().UTC(),
		ResourceGeneration: live.GetGeneration(), Finalizers: live.GetFinalizers(),
	}
	if payload.RootResource != nil {
		item.Health = "unknown"
	}
	if generation, found, err := unstructured.NestedInt64(live.Object, "status", "observedGeneration"); err == nil && found && generation >= 0 {
		item.ObservedResourceGeneration = &generation
	}
	if deletingAt := live.GetDeletionTimestamp(); deletingAt != nil {
		item.DeletingAt = &deletingAt.Time
	}
	return item
}

func projectDesired(desired, observed map[string]any) map[string]any {
	result := make(map[string]any, len(desired))
	for key, desiredValue := range desired {
		if key == "status" {
			continue
		}
		observedValue := observed[key]
		if key == "metadata" {
			desiredMetadata, _ := desiredValue.(map[string]any)
			observedMetadata, _ := observedValue.(map[string]any)
			result[key] = projectMetadata(desiredMetadata, observedMetadata)
			continue
		}
		result[key] = projectValue(desiredValue, observedValue)
	}
	return result
}

func projectMetadata(desired, observed map[string]any) map[string]any {
	result := make(map[string]any, len(desired))
	for key, value := range desired {
		switch key {
		case "resourceVersion", "uid", "managedFields", "creationTimestamp", "generation":
			continue
		default:
			result[key] = projectValue(value, observed[key])
		}
	}
	return result
}

func projectValue(desired, observed any) any {
	switch desiredValue := desired.(type) {
	case map[string]any:
		observedMap, _ := observed.(map[string]any)
		return projectDesired(desiredValue, observedMap)
	case []any:
		observedList, _ := observed.([]any)
		result := make([]any, len(desiredValue))
		for index := range desiredValue {
			if index < len(observedList) {
				result[index] = projectValue(desiredValue[index], observedList[index])
			} else {
				result[index] = nil
			}
		}
		return result
	default:
		return observed
	}
}

func diffDesiredFields(desired, observed map[string]any, prefix string) []domainmanifest.DriftField {
	projected := projectDesired(desired, observed)
	fields := make([]domainmanifest.DriftField, 0)
	collectDiff(desired, projected, prefix, &fields)
	return fields
}

func collectDiff(desired, observed any, path string, fields *[]domainmanifest.DriftField) {
	desiredJSON, _ := json.Marshal(desired)
	observedJSON, _ := json.Marshal(observed)
	if string(desiredJSON) == string(observedJSON) {
		return
	}
	desiredMap, desiredOK := desired.(map[string]any)
	observedMap, observedOK := observed.(map[string]any)
	if desiredOK && observedOK {
		for key, value := range desiredMap {
			if key == "status" || (path == "/metadata" && (key == "resourceVersion" || key == "uid" || key == "managedFields" || key == "creationTimestamp" || key == "generation")) {
				continue
			}
			collectDiff(value, observedMap[key], path+"/"+key, fields)
		}
		return
	}
	*fields = append(*fields, domainmanifest.DriftField{Path: path, DesiredValue: desired, ObservedValue: observed})
}

func digestObject(value any) string {
	encoded, _ := json.Marshal(value)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func runtimeDiagnostic(stage string, document domainmanifest.RenderedDocument, err error) domainmanifest.Diagnostic {
	code := "runtime_error"
	message := err.Error()
	if meta.IsNoMatchError(err) {
		code = "crd_not_installed"
		message = fmt.Sprintf("resource type %s %s is not installed in the cluster; install the CRD first", document.APIVersion, document.Kind)
	} else if apierrors.IsConflict(err) {
		code = "field_conflict"
	} else if apierrors.IsForbidden(err) || apierrors.IsUnauthorized(err) {
		code = "access_denied"
	} else if apierrors.IsNotFound(err) {
		code = "resource_not_found"
	}
	return domainmanifest.Diagnostic{Stage: stage, Severity: "error", Code: code, Message: message, Path: document.Path, APIVersion: document.APIVersion, Kind: document.Kind, Namespace: document.Namespace, Name: document.Name}
}

func resourceHealth(item *unstructured.Unstructured) string {
	if item == nil {
		return "unknown"
	}
	return contractresource.ManifestHealth(item.Object)
}

func firstString(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func validateRootRuntimePayload(payload domainmanifest.TaskPayload) error {
	encoded, _ := json.Marshal(payload)
	var wire sohaapi.ManifestExecutionTaskPayload
	if err := json.Unmarshal(encoded, &wire); err != nil {
		return err
	}
	if err := resourceruntime.ValidateManifestInitialization(wire); err != nil {
		return err
	}
	if payload.RootResource == nil {
		return nil
	}
	if len(payload.Documents) != 1 || len(payload.GitOpsDocuments) > 0 || payload.RolloutControl != nil || payload.ForceConflicts {
		return fmt.Errorf("invalid root CR task boundary")
	}
	if payload.Action != "apply" && payload.Action != "preflight" && payload.Action != "observe" {
		return fmt.Errorf("unsupported root CR task action")
	}
	var object map[string]any
	if err := json.Unmarshal([]byte(payload.Documents[0].Content), &object); err != nil {
		return err
	}
	return contractresource.ValidateRootCRDocument(object, *payload.RootResource)
}

func validateInitialObservation(payload domainmanifest.TaskPayload, document domainmanifest.RenderedDocument, live *unstructured.Unstructured) error {
	if payload.InitializationPlanID != "" {
		expected := ""
		for _, original := range payload.Inventory {
			if original.APIVersion == document.APIVersion && original.Kind == document.Kind && original.Namespace == document.Namespace && original.Name == document.Name {
				expected = original.UID
			}
		}
		return resourceruntime.ValidateInitializedUID(live, expected)
	}
	return nil
}
