package resourcebackend

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	domainresource "github.com/opensoha/soha/internal/domain/resource"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
	k8sinfra "github.com/opensoha/soha/internal/infrastructure/kubernetes"
	"github.com/opensoha/soha/internal/platform/apperrors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestDirectMissingConfigMapDetailIsNotFound(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/namespaces/demo/configmaps/missing" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"apiVersion":"v1","kind":"Status","status":"Failure","reason":"NotFound","code":404}`))
	}))
	defer server.Close()
	kubeconfig := fmt.Sprintf("apiVersion: v1\nkind: Config\ncurrent-context: test\nclusters:\n- name: test\n  cluster:\n    server: %s\ncontexts:\n- name: test\n  context:\n    cluster: test\n    user: test\nusers:\n- name: test\n  user: {}\n", server.URL)
	manager := k8sinfra.NewManager([]cfgpkg.ClusterConfig{{ID: "test", KubeconfigData: kubeconfig}})
	direct := NewDirect(NewClusters(manager), nil)
	_, err := direct.GetConfigMapDetail(context.Background(), "test", "demo", "missing")
	if !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("missing ConfigMap must map to application not found: %v", err)
	}
}

func TestDirectPodDisruptionBudgetDetailSkipsPodsForAbsentSelector(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/apis/policy/v1/namespaces/demo/poddisruptionbudgets/sample" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"apiVersion":"policy/v1","kind":"PodDisruptionBudget","metadata":{"name":"sample","namespace":"demo"}}`))
	}))
	defer server.Close()
	kubeconfig := fmt.Sprintf("apiVersion: v1\nkind: Config\ncurrent-context: test\nclusters:\n- name: test\n  cluster:\n    server: %s\ncontexts:\n- name: test\n  context:\n    cluster: test\n    user: test\nusers:\n- name: test\n  user: {}\n", server.URL)
	manager := k8sinfra.NewManager([]cfgpkg.ClusterConfig{{ID: "test", KubeconfigData: kubeconfig}})
	direct := NewDirect(NewClusters(manager), nil)
	detail, err := direct.GetPodDisruptionBudgetDetail(context.Background(), "test", "demo", "sample")
	if err != nil || len(detail.Pods) != 0 || detail.Workload != nil {
		t.Fatalf("absent selector detail = %#v, %v", detail, err)
	}
}

func TestDirectPodYAMLIncludesManifestIdentityAfterTypedDecode(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/namespaces/demo/pods/sample" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"apiVersion":"v1","kind":"Pod","metadata":{"name":"sample","namespace":"demo"}}`))
	}))
	defer server.Close()
	kubeconfig := fmt.Sprintf("apiVersion: v1\nkind: Config\ncurrent-context: test\nclusters:\n- name: test\n  cluster:\n    server: %s\ncontexts:\n- name: test\n  context:\n    cluster: test\n    user: test\nusers:\n- name: test\n  user: {}\n", server.URL)
	manager := k8sinfra.NewManager([]cfgpkg.ClusterConfig{{ID: "test", KubeconfigData: kubeconfig}})
	direct := NewDirect(NewClusters(manager), nil)
	view, err := direct.GetPodYAML(context.Background(), "test", "demo", "sample")
	if err != nil || !strings.Contains(view.Content, "apiVersion: v1\n") || !strings.Contains(view.Content, "kind: Pod\n") {
		t.Fatalf("Pod YAML cannot be reapplied: %+v %v", view, err)
	}
}

func TestDirectDeploymentYAMLIncludesManifestIdentityAfterTypedDecode(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/apis/apps/v1/namespaces/demo/deployments/sample" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"sample","namespace":"demo"}}`))
	}))
	defer server.Close()
	kubeconfig := fmt.Sprintf("apiVersion: v1\nkind: Config\ncurrent-context: test\nclusters:\n- name: test\n  cluster:\n    server: %s\ncontexts:\n- name: test\n  context:\n    cluster: test\n    user: test\nusers:\n- name: test\n  user: {}\n", server.URL)
	manager := k8sinfra.NewManager([]cfgpkg.ClusterConfig{{ID: "test", KubeconfigData: kubeconfig}})
	direct := NewDirect(NewClusters(manager), nil)
	view, err := direct.GetDeploymentYAML(t.Context(), "test", "demo", "sample")
	if err != nil || !strings.HasPrefix(view.Content, "apiVersion: apps/v1\nkind: Deployment\n") {
		t.Fatalf("Deployment YAML is missing its manifest identity: %+v %v", view, err)
	}
}

func TestDirectManifestCreationUsesTheYAMLEditManagerAndStrictValidation(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/namespaces/demo/configmaps" || r.URL.Query().Get("fieldManager") != resourceEditFieldManager {
			t.Errorf("unexpected create request: %s %s", r.Method, r.URL)
		}
		if got := r.URL.Query().Get("fieldValidation"); got != metav1.FieldValidationStrict {
			t.Errorf("field validation = %q, want Strict", got)
		}
		if calls == 0 && r.URL.Query().Get("dryRun") != "All" {
			t.Error("preflight must remain a server dry-run")
		}
		if calls == 1 && r.URL.Query().Get("dryRun") != "" {
			t.Error("persistent create still dry-run")
		}
		calls++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"sample","namespace":"demo"}}`))
	}))
	defer server.Close()
	kubeconfig := fmt.Sprintf("apiVersion: v1\nkind: Config\ncurrent-context: test\nclusters:\n- name: test\n  cluster:\n    server: %s\ncontexts:\n- name: test\n  context:\n    cluster: test\n    user: test\nusers:\n- name: test\n  user: {}\n", server.URL)
	manager := k8sinfra.NewManager([]cfgpkg.ClusterConfig{{ID: "test", KubeconfigData: kubeconfig}})
	direct := NewDirect(NewClusters(manager), nil)
	manifest := domainresource.ResolvedCreateManifest{Ref: domainresource.ResourceCreateRef{Kind: "ConfigMap", Namespaced: true}, Version: "v1", Resource: "configmaps", Content: "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: sample\n  namespace: demo\n"}
	if err := direct.DryRunCreateManifest(context.Background(), "test", manifest, "demo"); err != nil {
		t.Fatal(err)
	}
	if _, err := direct.CreateResolvedManifest(context.Background(), "test", manifest, "demo"); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("create calls=%d", calls)
	}
}

func TestDirectDeploymentReadsPreserveKubernetesPermissionError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || (r.URL.Path != "/apis/apps/v1/namespaces/demo/deployments" && r.URL.Path != "/apis/apps/v1/namespaces/demo/deployments/sample") {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"apiVersion":"v1","kind":"Status","status":"Failure","reason":"Forbidden","code":403}`))
	}))
	defer server.Close()
	kubeconfig := fmt.Sprintf("apiVersion: v1\nkind: Config\ncurrent-context: test\nclusters:\n- name: test\n  cluster:\n    server: %s\ncontexts:\n- name: test\n  context:\n    cluster: test\n    user: test\nusers:\n- name: test\n  user: {}\n", server.URL)
	direct := NewDirect(NewClusters(k8sinfra.NewManager([]cfgpkg.ClusterConfig{{ID: "test", KubeconfigData: kubeconfig}})), nil)
	items, _, err := direct.ListDeployments(t.Context(), "test", "demo")
	if len(items) != 0 || !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("deployment list = %+v, %v; want access denied", items, err)
	}
	_, err = direct.GetDeploymentYAML(t.Context(), "test", "demo", "sample")
	if !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("deployment source = %v; want access denied", err)
	}
}

func TestDeliveryKubeReadDistinguishesDialFailureFromDeadline(t *testing.T) {
	offline := deliveryKubeReadError(&net.OpError{Op: "dial", Err: errors.New("connection refused")})
	if !errors.Is(offline, apperrors.ErrClusterUnready) {
		t.Fatalf("dial failure = %v; want cluster unavailable", offline)
	}
	for _, cause := range []error{context.DeadlineExceeded, os.ErrDeadlineExceeded} {
		deadline := deliveryKubeReadError(&net.OpError{Op: "dial", Err: cause})
		if !errors.Is(deadline, context.DeadlineExceeded) || errors.Is(deadline, apperrors.ErrClusterUnready) {
			t.Fatalf("deadline = %v; want only deadline classification", deadline)
		}
	}
}
