package runtime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	cr "github.com/opensoha/soha/contracts/resource"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
)

type tlsCertificateStore struct {
	dynamic.ResourceInterface
	mu            sync.Mutex
	item          *unstructured.Unstructured
	writes, reads int
	writeError    error
	commitOnError bool
}

func (s *tlsCertificateStore) Get(context.Context, string, metav1.GetOptions, ...string) (*unstructured.Unstructured, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reads++
	return s.item.DeepCopy(), nil
}

func (s *tlsCertificateStore) update(_ context.Context, next *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writes++
	if s.item.GetUID() != next.GetUID() || s.item.GetResourceVersion() != next.GetResourceVersion() {
		return nil, tlsRetryConflict(next.GetName(), "changed")
	}
	if s.writeError == nil || s.commitOnError {
		s.item = next.DeepCopy()
		s.item.SetResourceVersion("2")
	}
	return s.item.DeepCopy(), s.writeError
}

func tlsRetryFixture() (*tlsCertificateStore, cr.TLSCertificateRetryInput) {
	item := &unstructured.Unstructured{Object: map[string]any{
		"metadata": map[string]any{"name": "web", "namespace": "team", "uid": "uid", "resourceVersion": "1", "generation": int64(3)},
		"spec":     map[string]any{"secretName": "web-secret", "issuerRef": map[string]any{"name": "original-issuer"}},
		"status": map[string]any{"revision": int64(4), "renewalTime": "2025-01-02T00:00:00Z", "lastFailureTime": "2025-01-01T02:00:00Z", "conditions": []any{
			map[string]any{"type": "Ready", "status": "False", "reason": "untrusted detail"},
			map[string]any{"type": "Issuing", "status": "False", "reason": "Failed", "message": "private provider configuration"},
		}},
	}}
	return &tlsCertificateStore{item: item}, cr.TLSCertificateRetryInput{UID: "uid", ResourceVersion: "1", SecretName: "web-secret"}
}

func TestTLSRetryConcurrentStatusUpdateUsesVersionFence(t *testing.T) {
	store, input := tlsRetryFixture()
	var wg sync.WaitGroup
	results := make([]cr.TLSCertificateRetryResult, 2)
	errors := make([]error, len(results))
	for i := range results {
		wg.Go(func() { results[i], errors[i] = RetryTLSCertificate(t.Context(), store, store.update, "web", input) })
	}
	wg.Wait()
	accepted, conflicts := 0, 0
	for i, result := range results {
		if result.Outcome == "accepted" && result.Certificate.Revision == 4 && result.Certificate.UID == input.UID {
			accepted++
		}
		if apierrors.IsConflict(errors[i]) {
			conflicts++
		}
	}
	issuer, _, _ := unstructured.NestedString(store.item.Object, "spec", "issuerRef", "name")
	manager := tlsManager(store.item)
	if accepted != 1 || conflicts != 1 || issuer != "original-issuer" || manager.Ready != "False" || manager.Issuing != "True" || manager.Reason != "ManuallyTriggered" || manager.RenewalTime == nil || manager.LastFailureTime == nil {
		t.Fatalf("unexpected outcomes=%+v errors=%v issuer=%s manager=%+v", results, errors, issuer, manager)
	}
	input.ResourceVersion = "2"
	writes := store.writes
	result, err := RetryTLSCertificate(t.Context(), store, store.update, "web", input)
	if err != nil || result.Outcome != "already_issuing" || store.writes != writes {
		t.Fatalf("issuing certificate updated again: result=%+v error=%v writes=%d", result, err, store.writes)
	}
}

func TestTLSRetryRequiresCurrentFailureEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, ready        string
		observedGeneration int64
		failed, accepted   bool
	}{
		{"failure without Issuing condition", "False", 3, true, true},
		{"first issuance pending", "False", 3, false, false},
		{"unknown readiness without failure", "Unknown", 3, false, false},
		{"old failure from the previous generation", "False", 2, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, input := tlsRetryFixture()
			conditions := []any{map[string]any{"type": "Ready", "status": tc.ready, "observedGeneration": tc.observedGeneration}}
			if err := unstructured.SetNestedSlice(store.item.Object, conditions, "status", "conditions"); err != nil {
				t.Fatal(err)
			}
			if !tc.failed {
				unstructured.RemoveNestedField(store.item.Object, "status", "lastFailureTime")
			}
			result, err := RetryTLSCertificate(t.Context(), store, store.update, "web", input)
			if tc.accepted {
				if err != nil || result.Outcome != "accepted" || store.writes != 1 {
					t.Fatalf("result=%+v error=%v writes=%d", result, err, store.writes)
				}
			} else if !apierrors.IsConflict(err) || store.writes != 0 {
				t.Fatalf("unsupported retry reached Kubernetes: error=%v writes=%d", err, store.writes)
			}
		})
	}
}

func TestTLSRetryTimeoutOnlyReadsBack(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		commit     bool
	}{
		{"applied", "accepted", true}, {"unobserved", "unknown", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, input := tlsRetryFixture()
			store.writeError = context.DeadlineExceeded
			store.commitOnError = tc.commit
			result, err := RetryTLSCertificate(t.Context(), store, store.update, "web", input)
			if err != nil || result.Outcome != tc.want || store.writes != 1 || store.reads != 2 {
				t.Fatalf("outcome=%+v error=%v reads=%d writes=%d", result, err, store.reads, store.writes)
			}
		})
	}
}

func TestTLSRetryStatusTransportReadsBackWithoutResendingPut(t *testing.T) {
	const certificatePath = "/apis/cert-manager.io/v1/namespaces/team/certificates/web"
	for _, tc := range []struct {
		name, outcome string
		status        int
		commit        bool
		reads         int32
	}{
		{"gateway failure after commit", "accepted", http.StatusBadGateway, true, 2},
		{"gateway failure without proof", "unknown", http.StatusBadGateway, false, 2},
		{"definite Kubernetes conflict", "", http.StatusConflict, false, 1},
		{"temporary redirect after commit", "accepted", http.StatusTemporaryRedirect, true, 2},
		{"permanent redirect without proof", "unknown", http.StatusPermanentRedirect, false, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, input := tlsRetryFixture()
			store.item.SetAPIVersion("cert-manager.io/v1")
			store.item.SetKind("Certificate")
			var reads, writes, redirects atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.Method == http.MethodGet && r.URL.Path == certificatePath:
					reads.Add(1)
					item, _ := store.Get(r.Context(), "web", metav1.GetOptions{})
					if err := json.NewEncoder(w).Encode(item); err != nil {
						t.Error(err)
					}
				case r.Method == http.MethodPut && r.URL.Path == certificatePath+"/status":
					writes.Add(1)
					var body unstructured.Unstructured
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil || string(body.GetUID()) != input.UID || body.GetResourceVersion() != input.ResourceVersion {
						t.Errorf("status write lost the UID or resource version: err=%v", err)
						http.Error(w, "invalid test request", http.StatusBadRequest)
						return
					}
					if tc.commit {
						if _, err := store.update(r.Context(), &body); err != nil {
							t.Error(err)
						}
					}
					if tc.status == http.StatusConflict {
						w.WriteHeader(tc.status)
						_, _ = w.Write([]byte(`{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Conflict","code":409}`))
						return
					}
					if tc.status == http.StatusTemporaryRedirect || tc.status == http.StatusPermanentRedirect {
						w.Header().Set("Location", "/redirected")
						w.WriteHeader(tc.status)
						return
					}
					w.Header().Set("Retry-After", "1")
					http.Error(w, "upstream write response lost", tc.status)
				case r.URL.Path == "/redirected":
					redirects.Add(1)
					http.NotFound(w, r)
				default:
					t.Errorf("unexpected Certificate request: %s %s", r.Method, r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()

			config := &rest.Config{Host: server.URL}
			dynamicClient, err := dynamic.NewForConfig(config)
			if err != nil {
				t.Fatal(err)
			}
			var writeErr error
			result, err := RetryTLSCertificate(t.Context(), TLSCertificateResources(dynamicClient, "team"),
				func(ctx context.Context, updated *unstructured.Unstructured) (*unstructured.Unstructured, error) {
					result, err := UpdateTLSCertificateStatus(ctx, config, updated)
					writeErr = err
					return result, err
				}, "web", input)
			switch tc.status {
			case http.StatusConflict:
				if !apierrors.IsConflict(err) {
					t.Fatalf("expected conflict, got %v", err)
				}
			case http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
				if writeErr == nil || err != nil {
					t.Fatalf("expected redirect refusal and readback outcome, got write error %v, retry error %v", writeErr, err)
				}
			default:
				if err != nil {
					t.Fatalf("unexpected status write error: %v", err)
				}
			}
			if result.Outcome != tc.outcome || reads.Load() != tc.reads || writes.Load() != 1 || redirects.Load() != 0 {
				t.Fatalf("outcome=%+v certificate reads=%d status writes=%d redirect requests=%d", result, reads.Load(), writes.Load(), redirects.Load())
			}
		})
	}
}
