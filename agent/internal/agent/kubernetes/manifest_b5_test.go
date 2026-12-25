package kubernetes

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	fakediscovery "k8s.io/client-go/discovery/fake"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	ktesting "k8s.io/client-go/testing"
)

func b5SHA256(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestAgentManifestB5DeleteAdoptAndRedaction(t *testing.T) {
	live := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1", "kind": "ConfigMap",
		"metadata": map[string]any{"name": "app-cfg", "namespace": "payments", "uid": "uid-1"},
		"data":     map[string]any{"apiToken": "live-tok"},
	}}
	orphan := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1", "kind": "ConfigMap",
		"metadata": map[string]any{"name": "orphan-cfg", "namespace": "payments", "uid": "uid-orphan"},
	}}
	dynamicClient := dynamicfake.NewSimpleDynamicClient(runtime.NewScheme(), live, orphan)
	discoveryClient := &fakediscovery.FakeDiscovery{Fake: &ktesting.Fake{}}
	discoveryClient.Resources = []*metav1.APIResourceList{{
		GroupVersion: "v1",
		APIResources: []metav1.APIResource{{Name: "configmaps", SingularName: "configmap", Namespaced: true, Kind: "ConfigMap"}},
	}}
	client := &Client{dynamic: dynamicClient, discovery: discoveryClient}
	docContent := `{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"app-cfg","namespace":"payments"},"data":{"apiToken":"desired-tok"}}`
	adoptRes, err := client.ExecuteManifestTask(context.Background(), sohaapi.ManifestExecutionTaskPayload{
		Action: "adopt", Namespace: "payments", PackageID: "p1", Generation: 1, IdempotencyKey: "k-adopt",
		Documents: []sohaapi.ManifestRenderedDocument{
			{Path: "cfg.yaml", APIVersion: "v1", Kind: "ConfigMap", Namespace: "payments", Name: "app-cfg", Content: docContent, ContentDigest: b5SHA256(docContent)},
			{Path: "cfg.yaml", APIVersion: "v1", Kind: "ConfigMap", Namespace: "payments", Name: "app-cfg", Content: docContent, ContentDigest: b5SHA256(docContent)},
		},
	})
	if err != nil {
		t.Fatalf("adopt failed: %v", err)
	}
	if len(adoptRes.AdoptedFiles) != 1 || !strings.Contains(adoptRes.AdoptedFiles[0].Content, "---") || !strings.Contains(adoptRes.AdoptedFiles[0].Content, "[redacted]") {
		t.Fatalf("unexpected AdoptedFiles: %#v", adoptRes.AdoptedFiles)
	}

	delRes, err := client.ExecuteManifestTask(context.Background(), sohaapi.ManifestExecutionTaskPayload{
		Action: "delete", Namespace: "payments", PackageID: "p1", Generation: 1, IdempotencyKey: "k-delete",
		Inventory: []sohaapi.ManifestResourceInventory{
			{APIVersion: "v1", Kind: "ConfigMap", Namespace: "payments", Name: "orphan-cfg", UID: "uid-orphan"},
			{APIVersion: "v1", Kind: "Namespace", Namespace: "", Name: "payments", UID: "ns-uid"},
		},
	})
	if err != nil {
		t.Fatalf("delete failed: %v", err)
	}
	if len(delRes.PrunedResources) != 2 || delRes.PrunedResources[0].Status != sohaapi.ManifestPrunedResourceStatusDeleted || delRes.PrunedResources[1].Status != sohaapi.ManifestPrunedResourceStatusSkipped {
		t.Fatalf("unexpected prunedResources: %#v", delRes.PrunedResources)
	}

	diag := manifestDiagnostic("dry_run", sohaapi.ManifestRenderedDocument{APIVersion: "foo.example/v1", Kind: "Widget"}, &meta.NoResourceMatchError{PartialResource: schema.GroupVersionResource{}})
	if diag.Code != "crd_not_installed" {
		t.Fatalf("expected crd_not_installed, got %q", diag.Code)
	}
}
