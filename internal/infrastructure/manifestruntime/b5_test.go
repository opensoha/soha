package manifestruntime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/opensoha/soha/contracts/helmrelease"
	domainmanifest "github.com/opensoha/soha/internal/domain/manifest"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
)

type noMatchMapper struct{}

func (noMatchMapper) RESTMapping(gk schema.GroupKind, versions ...string) (*meta.RESTMapping, error) {
	return nil, &meta.NoResourceMatchError{PartialResource: schema.GroupVersionResource{Group: gk.Group, Resource: gk.Kind}}
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestB5PruneDeleteAdoptAndRedaction(t *testing.T) {
	cmContent := `{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"keep","namespace":"payments"},"data":{"token":"desired-secret"}}`
	cmLive := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1", "kind": "ConfigMap",
		"metadata": map[string]any{"name": "keep", "namespace": "payments", "uid": "uid-keep"},
		"data":     map[string]any{"token": "live-secret"},
	}}
	orphan := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1", "kind": "ConfigMap",
		"metadata": map[string]any{"name": "old", "namespace": "payments", "uid": "uid-old"},
	}}
	mismatch := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1", "kind": "ConfigMap",
		"metadata": map[string]any{"name": "replaced", "namespace": "payments", "uid": "uid-new"},
	}}
	client := dynamicfake.NewSimpleDynamicClient(runtime.NewScheme(), cmLive, orphan, mismatch)
	mapper := staticRESTMapper{mapping: &meta.RESTMapping{
		Resource:         schema.GroupVersionResource{Version: "v1", Resource: "configmaps"},
		GroupVersionKind: schema.GroupVersionKind{Version: "v1", Kind: "ConfigMap"},
		Scope:            meta.RESTScopeNamespace,
	}}
	payload := domainmanifest.TaskPayload{
		Action: domainmanifest.TaskActionApply, DeletionPolicy: domainmanifest.DeletionPolicyDeleteManaged,
		ClusterID: "c1", Namespace: "payments", FieldManager: "opensoha-delivery/v1",
		Documents: []domainmanifest.RenderedDocument{{
			Path: "app.yaml", APIVersion: "v1", Kind: "ConfigMap", Namespace: "payments", Name: "keep",
			Content: cmContent, ContentDigest: sha256Hex(cmContent),
		}},
		Inventory: []domainmanifest.ResourceInventory{
			{APIVersion: "v1", Kind: "ConfigMap", Namespace: "payments", Name: "old", UID: "uid-old"},
			{APIVersion: "v1", Kind: "ConfigMap", Namespace: "payments", Name: "replaced", UID: "uid-old"},
			{APIVersion: "v1", Kind: "Namespace", Namespace: "", Name: "payments", UID: "ns-uid"},
			{APIVersion: "v1", Kind: "ConfigMap", Namespace: "other", Name: "foreign", UID: "f-uid"},
		},
	}
	// Test prune directly via pruneOrphanedManagedResources (SSA patch not emulated by simple dynamic fake).
	pruned, diags := pruneOrphanedManagedResources(context.Background(), client, mapper, payload)
	if len(pruned) != 4 {
		t.Fatalf("expected 4 prune entries, got %#v", pruned)
	}
	statusByName := map[string]string{}
	for _, p := range pruned {
		statusByName[p.Name] = p.Status
	}
	if statusByName["old"] != "deleted" || statusByName["replaced"] != "skipped" || statusByName["payments"] != "skipped" || statusByName["foreign"] != "skipped" {
		t.Fatalf("unexpected prune statuses: %#v (diags=%#v)", statusByName, diags)
	}
	if _, err := client.Resource(schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}).Namespace("payments").Get(context.Background(), "old", metav1.GetOptions{}); err == nil {
		t.Fatal("expected orphaned ConfigMap to be deleted")
	}

	// Test deleteDocuments action.
	delPayload := payload
	delPayload.Action = domainmanifest.TaskActionDelete
	delPayload.Inventory = []domainmanifest.ResourceInventory{{APIVersion: "v1", Kind: "ConfigMap", Namespace: "payments", Name: "keep", UID: "uid-keep"}}
	delRes, err := deleteDocuments(context.Background(), client, mapper, delPayload)
	if err != nil || len(delRes.PrunedResources) != 1 || delRes.PrunedResources[0].Status != "deleted" {
		t.Fatalf("deleteDocuments failed: res=%#v err=%v", delRes, err)
	}

	// Re-add keep to test adopt grouped YAML and drift redaction.
	_, _ = client.Resource(schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}).Namespace("payments").Create(context.Background(), cmLive, metav1.CreateOptions{})
	adoptContent := `{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"keep","namespace":"payments"},"data":{"token":"desired-secret"}}`
	adoptPayload := domainmanifest.TaskPayload{
		Action: domainmanifest.TaskActionAdopt, ClusterID: "c1", Namespace: "payments",
		Documents: []domainmanifest.RenderedDocument{
			{Path: "bundle.yaml", APIVersion: "v1", Kind: "ConfigMap", Namespace: "payments", Name: "keep", Content: adoptContent, ContentDigest: sha256Hex(adoptContent)},
			{Path: "bundle.yaml", APIVersion: "v1", Kind: "ConfigMap", Namespace: "payments", Name: "keep", Content: adoptContent, ContentDigest: sha256Hex(adoptContent)},
		},
	}
	adoptRes, err := observeDocuments(context.Background(), client, mapper, adoptPayload)
	if err != nil {
		t.Fatalf("observeDocuments adopt failed: %v", err)
	}
	if len(adoptRes.AdoptedFiles) != 1 || !strings.Contains(adoptRes.AdoptedFiles[0].Content, "---") || !strings.Contains(adoptRes.AdoptedFiles[0].Content, "[redacted]") {
		t.Fatalf("unexpected AdoptedFiles: %#v", adoptRes.AdoptedFiles)
	}
	if adoptRes.Drift == nil || len(adoptRes.Drift.Resources) != 2 || adoptRes.Drift.Resources[0].Fields[0].ObservedValue != "[redacted]" || adoptRes.Drift.Resources[1].Fields[0].ObservedValue != "[redacted]" {
		t.Fatalf("expected redacted drift field, got %#v", adoptRes.Drift)
	}

	// Missing CRD diagnostic reports crd_not_installed.
	diag := runtimeDiagnostic("dry_run", domainmanifest.RenderedDocument{APIVersion: "foo.example/v1", Kind: "Widget"}, &meta.NoResourceMatchError{})
	if diag.Code != "crd_not_installed" {
		t.Fatalf("expected crd_not_installed, got %q", diag.Code)
	}

	// HelmGitChartFetcher rejects nil fetcher and path traversal chartPath.
	var nilFetcher *HelmGitChartFetcher
	if _, err := nilFetcher.FetchChartArchive(context.Background(), "", "https://git.example.test/repo.git", "branch", "main", "charts/app"); err == nil {
		t.Fatal("expected nil HelmGitChartFetcher to fail")
	}
	fetcher := NewHelmGitChartFetcher(NewDeliveryGit(nil), nil)
	if _, err := fetcher.FetchChartArchive(context.Background(), "", "https://git.example.test/repo.git", "branch", "main", "../escape"); err == nil {
		t.Fatal("expected path traversal chartPath to fail")
	}
	_ = helmrelease.MaxChartFiles
}
