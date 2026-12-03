package execution

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestStopRemoteRuntimeTaskUsesBoundedHTTPClient(t *testing.T) {
	t.Parallel()

	t.Run("posts bearer token and cancel payload", func(t *testing.T) {
		t.Parallel()
		var gotAuth, gotPath string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotAuth = r.Header.Get("Authorization")
			gotPath = r.URL.Path
			w.WriteHeader(http.StatusNoContent)
		}))
		defer server.Close()

		svc := New(nil, nil, nil, nil, "", "", "", "", 0, "runner-secret", nil)
		if svc.httpClient == nil || svc.httpClient.Timeout != runtimeCancelHTTPTimeout {
			t.Fatalf("expected bounded runtime HTTP timeout %s, got %+v", runtimeCancelHTTPTimeout, svc.httpClient)
		}
		err := svc.stopRemoteRuntimeTask(context.Background(), "task-42", map[string]any{
			"runtimeEndpoint": server.URL + "/",
		}, "user requested stop")
		if err != nil {
			t.Fatalf("stopRemoteRuntimeTask failed: %v", err)
		}
		if gotAuth != "Bearer runner-secret" {
			t.Fatalf("Authorization = %q, want Bearer runner-secret", gotAuth)
		}
		if gotPath != "/api/v1/runtime/execution-tasks/task-42/cancel" {
			t.Fatalf("path = %q, want /api/v1/runtime/execution-tasks/task-42/cancel", gotPath)
		}
	})

	t.Run("enforces client timeout on stalled runtime endpoint", func(t *testing.T) {
		t.Parallel()
		unblock := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			<-unblock
			w.WriteHeader(http.StatusNoContent)
		}))
		defer func() {
			close(unblock)
			server.Close()
		}()

		svc := &Service{
			runnerToken: "runner-secret",
			httpClient:  &http.Client{Timeout: 30 * time.Millisecond},
		}
		err := svc.stopRemoteRuntimeTask(context.Background(), "task-timeout", map[string]any{
			"runtimeEndpoint": server.URL,
		}, "stalled")
		if err == nil {
			t.Fatal("expected stalled runtime cancel request to time out")
		}
	})
}
