package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/hashicorp/yamux"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	"github.com/opensoha/soha/contracts/helmrelease"
	domaincluster "github.com/opensoha/soha/internal/domain/cluster"
	domainrelease "github.com/opensoha/soha/internal/domain/release"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type deploymentImageTransport func(*http.Request) (*http.Response, error)

func (f deploymentImageTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestUpdateDeploymentImageSendsExpectedResourceUID(t *testing.T) {
	for _, tc := range []struct {
		name, uid string
		wantErr   error
	}{
		{name: "matching UID", uid: "live-uid"},
		{name: "replaced deployment", uid: "old-uid", wantErr: apperrors.ErrConflict},
		{name: "legacy request without UID"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			transport := deploymentImageTransport(func(r *http.Request) (*http.Response, error) {
				defer func() { _ = r.Body.Close() }()
				if r.Method != http.MethodPost || r.URL.Path != "/api/v1/platform/ownership-v2/actions/deployments/image" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				var body map[string]string
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode request: %v", err)
				}
				uid, present := body["expectedResourceUid"]
				if uid != tc.uid || present != (tc.uid != "") {
					t.Errorf("expectedResourceUid = %q, present = %t; want %q", uid, present, tc.uid)
				}
				if uid == "old-uid" {
					return &http.Response{StatusCode: http.StatusConflict, Body: http.NoBody}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`{"data":{"containerName":"web","previousImage":"app:v1"}}`)),
				}, nil
			})
			client := &Client{baseURL: "http://agent.test", httpClient: &http.Client{Transport: transport}}
			ctx := domainrelease.WithExpectedResourceUID(t.Context(), tc.uid)
			name, previous, err := client.UpdateDeploymentImage(ctx, "test", "app", "web", "app:v2")
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr == nil && (name != "web" || previous != "app:v1") {
				t.Fatalf("update result = %q/%q", name, previous)
			}
		})
	}
}

func TestHelmMutationPreservesAgentConflict(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte("private provider details"))
	}))
	defer server.Close()
	client := &Client{baseURL: server.URL, httpClient: server.Client()}
	err := client.DeleteHelmRelease(context.Background(), "test", "app")
	if !errors.Is(err, apperrors.ErrConflict) || strings.Contains(err.Error(), "private provider details") {
		t.Fatalf("conflict = %v", err)
	}
	_, err = client.PrepareHelmDelivery(context.Background(), sohaapi.HelmExecutionTaskPayload{})
	if !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("prepare conflict = %v", err)
	}
	_, err = client.ExecuteHelmDelivery(context.Background(), sohaapi.HelmExecutionTaskPayload{Action: sohaapi.Observe})
	if !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("observe conflict = %v", err)
	}
}

func TestHelmValuesConditionalAgentNeverFallsBack(t *testing.T) {
	const legacyPath = "/api/v1/platform/helm/releases/app/values"
	for _, tc := range []struct {
		name   string
		status int
		want   error
	}{
		{name: "old Agent", status: http.StatusNotFound, want: apperrors.ErrUnsupportedOperation},
		{name: "legacy redirect", status: http.StatusTemporaryRedirect, want: apperrors.ErrUnsupportedOperation},
		{name: "stale revision", status: http.StatusConflict, want: apperrors.ErrConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPut || r.URL.Path != legacyPath+"/conditional" || r.URL.Query().Get("namespace") != "test" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				var body helmrelease.ValuesUpdateRequest
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.ExpectedRevision != 3 || body.Content != "replicaCount: 2\n" {
					t.Errorf("guarded payload = %+v, error = %v", body, err)
				}
				if tc.status == http.StatusTemporaryRedirect {
					w.Header().Set("Location", legacyPath)
				}
				w.WriteHeader(tc.status)
			}))
			defer server.Close()
			client := &Client{baseURL: server.URL, httpClient: server.Client()}
			_, err := client.UpdateHelmReleaseValues(context.Background(), "test", "app", "replicaCount: 2\n", 3)
			if !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestHelmDeliveryRejectsOlderAgentWithoutEndpoints(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		http.NotFound(w, r)
	}))
	defer server.Close()
	client := &Client{baseURL: server.URL, httpClient: server.Client()}
	_, err := client.PrepareHelmDelivery(context.Background(), sohaapi.HelmExecutionTaskPayload{})
	if !errors.Is(err, apperrors.ErrClusterUnready) {
		t.Fatalf("old Agent prepare = %v, want unavailable", err)
	}
	for _, action := range []sohaapi.HelmExecutionTaskPayloadAction{sohaapi.Preflight, sohaapi.Observe} {
		_, err = client.ExecuteHelmDelivery(context.Background(), sohaapi.HelmExecutionTaskPayload{Action: action})
		if !errors.Is(err, apperrors.ErrClusterUnready) {
			t.Fatalf("old Agent %s = %v, want unavailable", action, err)
		}
	}
	if strings.Join(paths, ",") != "/api/v1/platform/helm/delivery/prepare,/api/v1/platform/helm/delivery/preflight,/api/v1/platform/helm/delivery/observe" {
		t.Fatalf("unexpected fallback requests: %v", paths)
	}
}

type yamuxListener struct{ session *yamux.Session }

func (l yamuxListener) Accept() (net.Conn, error) { return l.session.Accept() }
func (l yamuxListener) Close() error              { return l.session.Close() }
func (l yamuxListener) Addr() net.Addr            { return testAddr("yamux") }

type testAddr string

func (a testAddr) Network() string { return string(a) }
func (a testAddr) String() string  { return string(a) }

func TestReverseSessionCarriesAgentHTTPRequests(t *testing.T) {
	registry := NewRegistry(time.Second)
	coreConn, agentConn := net.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	attachErr := make(chan error, 1)
	go func() { attachErr <- registry.Attach(ctx, "cluster-a", coreConn) }()

	config := yamux.DefaultConfig()
	config.LogOutput = io.Discard
	agentSession, err := yamux.Client(agentConn, config)
	if err != nil {
		t.Fatalf("yamux.Client() error = %v", err)
	}
	defer func() { _ = agentSession.Close() }()
	server := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/platform/summary" || r.Header.Get("Authorization") != "Bearer agent-token" {
			t.Errorf("unexpected tunneled request %s auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": domaincluster.Summary{ID: "cluster-a", Name: "Reverse Agent"}})
	})}
	go func() { _ = server.Serve(yamuxListener{session: agentSession}) }()

	deadline := time.Now().Add(time.Second)
	for !registry.Connected("cluster-a") && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !registry.Connected("cluster-a") {
		t.Fatal("reverse session did not connect")
	}

	client, err := registry.ClientFor(domaincluster.Connection{
		Summary:  domaincluster.Summary{ID: "cluster-a"},
		Metadata: map[string]any{"transport": "reverse_session", "token": "agent-token"},
	})
	if err != nil {
		t.Fatalf("ClientFor() error = %v", err)
	}
	summary, err := client.GetSummary(context.Background())
	if err != nil {
		t.Fatalf("GetSummary() error = %v", err)
	}
	if summary.Name != "Reverse Agent" {
		t.Fatalf("summary name = %q", summary.Name)
	}
	cancel()
	select {
	case <-attachErr:
	case <-time.After(time.Second):
		t.Fatal("reverse session did not close")
	}
}

func TestClientResourceYAMLMethodsUseAgentPlatformEndpoints(t *testing.T) {
	var seen []string
	server := httptest.NewServer(resourceYAMLTestHandler(t, &seen))
	defer server.Close()

	client, err := NewRegistry(time.Second).ClientFor(domaincluster.Connection{
		Summary: domaincluster.Summary{ID: "cluster-a"},
		Metadata: map[string]any{
			"endpoint": server.URL,
			"token":    "agent-token",
		},
	})
	if err != nil {
		t.Fatalf("ClientFor() error = %v", err)
	}

	if _, err := client.GetResourceYAML(context.Background(), "platform", "ConfigMap", "app-config"); err != nil {
		t.Fatalf("GetResourceYAML() error = %v", err)
	}
	if _, err := client.ApplyResourceYAML(context.Background(), "platform", "ConfigMap", "app-config", "apiVersion: v1\nkind: ConfigMap\n"); err != nil {
		t.Fatalf("ApplyResourceYAML() error = %v", err)
	}
	if _, err := client.DryRunResourceYAML(context.Background(), "platform", "ConfigMap", "app-config", "apiVersion: v1\nkind: ConfigMap\n"); err != nil {
		t.Fatalf("DryRunResourceYAML() error = %v", err)
	}
	if err := client.DeleteResource(context.Background(), "platform", "ConfigMap", "app-config"); err != nil {
		t.Fatalf("DeleteResource() error = %v", err)
	}
	if len(seen) != 4 {
		t.Fatalf("request count = %d, want 4: %#v", len(seen), seen)
	}
}

func TestClientRejectsOversizedJSONResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[],"padding":"`)
		_, _ = io.WriteString(w, strings.Repeat("x", maxAgentJSONResponseBytes))
		_, _ = io.WriteString(w, `"}`)
	}))
	defer server.Close()

	client, err := NewRegistry(time.Second).ClientFor(domaincluster.Connection{
		Summary:  domaincluster.Summary{ID: "cluster-a"},
		Metadata: map[string]any{"endpoint": server.URL},
	})
	if err != nil {
		t.Fatalf("ClientFor() error = %v", err)
	}
	_, err = client.ListNamespaces(context.Background())
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("ListNamespaces() error = %v, want response limit error", err)
	}
}

func TestClientStreamPodLogsCopiesAgentStream(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer agent-token" {
			t.Fatalf("Authorization = %q, want bearer token", r.Header.Get("Authorization"))
		}
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/platform/workloads/pods/api-0/uid-bound/logs/stream" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.String())
		}
		query := r.URL.Query()
		if query.Get("expectedUid") != "uid-a" {
			t.Error("expected UID was not forwarded")
		}
		if query.Get("namespace") != "platform" || query.Get("container") != "app" || query.Get("tailLines") != "10" || query.Get("sinceSeconds") != "5" {
			t.Fatalf("query = %s, want namespace/container/tail/since", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte("line 1\nline 2\n"))
	}))
	defer server.Close()

	client, err := NewRegistry(time.Second).ClientFor(domaincluster.Connection{
		Summary: domaincluster.Summary{ID: "cluster-a"},
		Metadata: map[string]any{
			"endpoint": server.URL,
			"token":    "agent-token",
		},
	})
	if err != nil {
		t.Fatalf("ClientFor() error = %v", err)
	}

	var out bytes.Buffer
	if err := client.StreamPodLogs(context.Background(), "platform", "api-0", "app", 10, 5, &out, "uid-a"); err != nil {
		t.Fatalf("StreamPodLogs() error = %v", err)
	}
	if out.String() != "line 1\nline 2\n" {
		t.Fatalf("output = %q, want streamed logs", out.String())
	}
}

func TestClientQueriesAndStreamsAggregatePodLogs(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("method = %s, want POST", r.Method)
		}
		var query domainresource.LogQuery
		if err := json.NewDecoder(r.Body).Decode(&query); err != nil || query.Selector == nil || query.Selector.Namespace != "platform" {
			t.Fatalf("query = %#v error=%v", query, err)
		}
		switch r.URL.Path {
		case "/api/v1/platform/logs/query":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": domainresource.LogPage{Entries: []domainresource.LogEntry{{Message: "snapshot"}}}})
		case "/api/v1/platform/logs/stream":
			time.Sleep(25 * time.Millisecond)
			encoder := json.NewEncoder(w)
			_ = encoder.Encode(domainresource.LogStreamEvent{Type: "status", Status: &domainresource.LogStreamStatus{State: "live"}})
			_ = encoder.Encode(domainresource.LogStreamEvent{Type: "end", Status: &domainresource.LogStreamStatus{State: "ended"}})
		default:
			t.Fatalf("path = %s", r.URL.Path)
		}
	}))
	defer server.Close()

	client, err := NewRegistry(time.Second).ClientFor(domaincluster.Connection{
		Summary: domaincluster.Summary{ID: "cluster-a"}, Metadata: map[string]any{"endpoint": server.URL},
	})
	if err != nil {
		t.Fatalf("ClientFor() error = %v", err)
	}
	query := domainresource.LogQuery{Selector: &domainresource.LogSourceSelector{Namespace: "platform"}}
	page, err := client.QueryPodLogs(context.Background(), query)
	if err != nil || len(page.Entries) != 1 || page.Entries[0].Message != "snapshot" {
		t.Fatalf("QueryPodLogs() page=%#v error=%v", page, err)
	}
	// Only the stream must outlive the ordinary HTTP request timeout.
	client.httpClient.Timeout = 10 * time.Millisecond
	var events []domainresource.LogStreamEvent
	if err := client.StreamPodLogEvents(context.Background(), query, func(event domainresource.LogStreamEvent) error {
		events = append(events, event)
		return nil
	}); err != nil {
		t.Fatalf("StreamPodLogEvents() error = %v", err)
	}
	if len(events) != 2 || events[0].Type != "status" || events[1].Type != "end" {
		t.Fatalf("events = %#v", events)
	}
}

func TestClientStreamPodTerminalBridgesWebSocketMessages(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("expectedUid") != "uid-a" {
			t.Error("expected UID was not forwarded")
		}
		terminalTestHandler(t, upgrader).ServeHTTP(w, r)
	}))
	defer server.Close()

	client, err := NewRegistry(time.Second).ClientFor(domaincluster.Connection{
		Summary: domaincluster.Summary{ID: "cluster-a"},
		Metadata: map[string]any{
			"endpoint": server.URL,
			"token":    "agent-token",
		},
	})
	if err != nil {
		t.Fatalf("ClientFor() error = %v", err)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err = client.StreamPodTerminal(context.Background(), "platform", "api-0", "app", "/bin/sh", strings.NewReader("whoami\n"), &stdout, &stderr, &oneShotTerminalSizeQueue{}, "uid-a")
	if err != nil {
		t.Fatalf("StreamPodTerminal() error = %v", err)
	}
	if stdout.String() != "root\n" || stderr.String() != "warn\n" {
		t.Fatalf("stdout=%q stderr=%q, want bridged terminal output", stdout.String(), stderr.String())
	}
}

func TestClientUIDBoundPodSessionsNeverUseLegacyRoutes(t *testing.T) {
	const podPath = "/api/v1/platform/workloads/pods/api-0/"
	for _, session := range []struct {
		path string
		run  func(context.Context, *Client) error
	}{
		{"logs", func(ctx context.Context, client *Client) error {
			_, err := client.GetPodLogs(ctx, "platform", "api-0", "app", 10, 5, true, "uid-a")
			return err
		}},
		{"logs/stream", func(ctx context.Context, client *Client) error {
			return client.StreamPodLogs(ctx, "platform", "api-0", "app", 10, 5, io.Discard, "uid-a")
		}},
		{"terminal", func(ctx context.Context, client *Client) error {
			return client.StreamPodTerminal(ctx, "platform", "api-0", "app", "/bin/sh", strings.NewReader(""), io.Discard, io.Discard, nil, "uid-a")
		}},
	} {
		for _, tc := range []struct {
			name, contentType string
			status            int
			want              error
		}{
			{"older Agent", "text/plain", http.StatusNotFound, apperrors.ErrUnsupportedOperation},
			{"redirect to legacy", "text/html", http.StatusTemporaryRedirect, apperrors.ErrUnsupportedOperation},
			{"pod gone", "application/json", http.StatusNotFound, apperrors.ErrNotFound},
			{"pod replaced", "application/json", http.StatusConflict, apperrors.ErrConflict},
		} {
			t.Run(session.path+"/"+tc.name, func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method != http.MethodGet || r.URL.Path != podPath+"uid-bound/"+session.path || r.URL.Query().Get("expectedUid") != "uid-a" {
						t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
						http.NotFound(w, r)
						return
					}
					w.Header().Set("Content-Type", tc.contentType)
					if tc.status == http.StatusTemporaryRedirect {
						w.Header().Set("Location", podPath+session.path)
					}
					w.WriteHeader(tc.status)
				}))
				t.Cleanup(server.Close)
				client, err := NewRegistry(time.Second).ClientFor(domaincluster.Connection{
					Summary: domaincluster.Summary{ID: "cluster-a"}, Metadata: map[string]any{"endpoint": server.URL},
				})
				if err != nil {
					t.Fatal(err)
				}
				if err := session.run(t.Context(), client); !errors.Is(err, tc.want) {
					t.Fatalf("error = %v, want %v", err, tc.want)
				}
			})
		}
	}
}

type oneShotTerminalSizeQueue struct {
	sent bool
}

func resourceYAMLTestHandler(t *testing.T, seen *[]string) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer agent-token" {
			t.Fatalf("Authorization = %q, want bearer token", r.Header.Get("Authorization"))
		}
		*seen = append(*seen, r.Method+" "+r.URL.String())
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/platform/resources/yaml":
			handleResourceYAMLGet(t, w, r)
		case "PUT /api/v1/platform/ownership-v2/resources/yaml":
			handleResourceYAMLApply(t, w, r)
		case "POST /api/v1/platform/ownership-v2/resources/yaml/preflight":
			handleResourceYAMLPreflight(t, w, r)
		case "DELETE /api/v1/platform/ownership-v2/resources":
			handleResourceDelete(t, w, r)
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.String())
		}
	}
}

func handleResourceYAMLPreflight(t *testing.T, w http.ResponseWriter, r *http.Request) {
	var req resourceYAMLRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Namespace != "platform" || req.Kind != "ConfigMap" || req.Name != "app-config" || req.Content == "" {
		t.Fatalf("unexpected preflight request: %#v error=%v", req, err)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"valid": true}})
}

func handleResourceYAMLGet(t *testing.T, w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("namespace") != "platform" || r.URL.Query().Get("kind") != "ConfigMap" || r.URL.Query().Get("name") != "app-config" {
		t.Fatalf("unexpected get query: %s", r.URL.RawQuery)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"kind": "ConfigMap", "name": "app-config", "namespace": "platform", "content": "apiVersion: v1\nkind: ConfigMap\n"}})
}

func handleResourceYAMLApply(t *testing.T, w http.ResponseWriter, r *http.Request) {
	var req resourceYAMLRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Namespace != "platform" || req.Kind != "ConfigMap" || req.Name != "app-config" || req.Content == "" {
		t.Fatalf("unexpected apply request: %#v error=%v", req, err)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"kind": req.Kind, "name": req.Name, "namespace": req.Namespace, "content": req.Content}})
}

func handleResourceDelete(t *testing.T, w http.ResponseWriter, r *http.Request) {
	var req deleteResourceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Namespace != "platform" || req.Kind != "ConfigMap" || req.Name != "app-config" {
		t.Fatalf("unexpected delete request: %#v error=%v", req, err)
	}
	w.WriteHeader(http.StatusOK)
}

func terminalTestHandler(t *testing.T, upgrader websocket.Upgrader) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer agent-token" || r.URL.Path != "/api/v1/platform/workloads/pods/api-0/uid-bound/terminal" {
			t.Fatalf("unexpected terminal request %s authorization=%q", r.URL.String(), r.Header.Get("Authorization"))
		}
		query := r.URL.Query()
		if query.Get("namespace") != "platform" || query.Get("container") != "app" || query.Get("shell") != "/bin/sh" {
			t.Fatalf("query = %s, want namespace/container/shell", r.URL.RawQuery)
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Fatalf("upgrade websocket: %v", err)
		}
		defer func() { _ = conn.Close() }()
		readTerminalClientMessages(t, conn)
		_ = conn.WriteJSON(terminalMessage{Type: "stdout", Data: "root\n"})
		_ = conn.WriteJSON(terminalMessage{Type: "stderr", Data: "warn\n"})
		_ = conn.WriteJSON(terminalMessage{Type: "exit", Message: "terminal session closed"})
	}
}

func readTerminalClientMessages(t *testing.T, conn *websocket.Conn) {
	t.Helper()
	gotInput, gotResize := false, false
	for !gotInput || !gotResize {
		var message terminalMessage
		if err := conn.ReadJSON(&message); err != nil {
			t.Fatalf("read terminal message: %v", err)
		}
		switch message.Type {
		case "input":
			gotInput = message.Data == "whoami\n" || gotInput
		case "resize":
			gotResize = message.Cols == 120 && message.Rows == 40 || gotResize
		case "close":
		default:
			t.Fatalf("unexpected terminal message: %#v", message)
		}
	}
}

func portForwardTestHandler(t *testing.T, seen *[]string) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		*seen = append(*seen, r.Method+" "+r.URL.String())
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/platform/network/port-forwards":
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{{"sessionId": "session-1", "clusterId": "agent-cluster", "namespace": "platform", "targetKind": "Pod", "targetName": "api-0", "localPort": 18080, "remotePort": 8080, "status": "registered", "createdAt": "2026-06-12T00:00:00Z"}}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/platform/network/port-forwards":
			var req domainresource.PortForwardRegisterInput
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("decode register request: %v", err)
			}
			if req.Namespace != "platform" || req.TargetName != "api-0" || req.LocalPort != 18080 || req.RemotePort != 8080 {
				t.Fatalf("unexpected register request: %#v", req)
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"sessionId": "session-2", "clusterId": "agent-cluster", "namespace": req.Namespace, "targetKind": req.TargetKind, "targetName": req.TargetName, "localPort": req.LocalPort, "remotePort": req.RemotePort, "status": "registered", "createdAt": "2026-06-12T00:00:00Z"}})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/platform/network/port-forwards/session-2":
			w.WriteHeader(http.StatusOK)
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.String())
		}
	}
}

func helmMutationTestHandler(t *testing.T, seen *[]string) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		*seen = append(*seen, r.Method+" "+r.URL.String())
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/platform/helm/charts/install":
			var req domainresource.HelmChartInstallInput
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("decode install request: %v", err)
			}
			if req.ReleaseName != "edge" || req.Namespace != "platform" || req.ChartName != "nginx" {
				t.Fatalf("unexpected install request: %#v", req)
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"name": "edge", "namespace": "platform", "revision": "1", "status": "deployed"}})
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/platform/helm/releases/edge/values":
			var req helmrelease.ValuesUpdateRequest
			if r.URL.Query().Get("namespace") != "platform" || json.NewDecoder(r.Body).Decode(&req) != nil || req.Content != "replicaCount: 2\n" {
				t.Fatalf("unexpected values request: query=%s body=%#v", r.URL.RawQuery, req)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"name": "edge", "namespace": "platform", "revision": "2", "content": req.Content, "editable": true, "diffEnabled": true}})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/platform/helm/releases/edge":
			if r.URL.Query().Get("namespace") != "platform" {
				t.Fatalf("unexpected delete query: %s", r.URL.RawQuery)
			}
			w.WriteHeader(http.StatusOK)
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.String())
		}
	}
}

func customResourceTestHandler(t *testing.T, seen *[]string) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		*seen = append(*seen, r.Method+" "+r.URL.Path)
		switch r.Method + " " + r.URL.Path {
		case "POST /api/v1/platform/extensions/custom-resources/list":
			handleCustomResourceList(t, w, r)
		case "POST /api/v1/platform/ownership-v2/extensions/custom-resources":
			handleCustomResourceCreate(t, w, r)
		case "POST /api/v1/platform/extensions/custom-resources/yaml":
			handleCustomResourceYAML(t, w, r, false)
		case "PUT /api/v1/platform/ownership-v2/extensions/custom-resources/yaml":
			handleCustomResourceYAML(t, w, r, true)
		case "POST /api/v1/platform/ownership-v2/extensions/custom-resources/delete-observed":
			handleCustomResourceDelete(t, w, r)
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.String())
		}
	}
}

func handleCustomResourceList(t *testing.T, w http.ResponseWriter, r *http.Request) {
	var req customResourceListRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Definition.Kind != "Widget" || req.Namespace != "platform" {
		t.Fatalf("unexpected list request: %#v error=%v", req, err)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{{"apiVersion": "example.com/v1", "kind": "Widget", "name": "sample", "namespace": "platform"}}})
}

func handleCustomResourceCreate(t *testing.T, w http.ResponseWriter, r *http.Request) {
	var req customResourceYAMLRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Definition.Resource != "widgets" || req.Content == "" {
		t.Fatalf("unexpected create request: %#v error=%v", req, err)
	}
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"kind": "Widget", "name": "created", "namespace": "platform", "content": req.Content}})
}

func handleCustomResourceYAML(t *testing.T, w http.ResponseWriter, r *http.Request, apply bool) {
	var req customResourceYAMLRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Name != "sample" || req.Namespace != "platform" || apply && req.Content == "" {
		t.Fatalf("unexpected yaml request: %#v error=%v", req, err)
	}
	content := "kind: Widget\n"
	if apply {
		content = req.Content
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"kind": "Widget", "name": "sample", "namespace": "platform", "content": content}})
}

func handleCustomResourceDelete(t *testing.T, w http.ResponseWriter, r *http.Request) {
	var req customResourceYAMLRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Name != "sample" || req.Definition.Kind != "Widget" || req.ExpectedUID != "observed-uid" {
		t.Fatalf("unexpected delete request: %#v error=%v", req, err)
	}
	w.WriteHeader(http.StatusOK)
}

func (q *oneShotTerminalSizeQueue) Next() *domainresource.TerminalSize {
	if q.sent {
		return nil
	}
	q.sent = true
	return &domainresource.TerminalSize{Width: 120, Height: 40}
}

func TestClientPortForwardMethodsUseAgentPlatformEndpoints(t *testing.T) {
	var seen []string
	server := httptest.NewServer(portForwardTestHandler(t, &seen))
	defer server.Close()

	client, err := NewRegistry(time.Second).ClientFor(domaincluster.Connection{
		Summary: domaincluster.Summary{ID: "cluster-a"},
		Metadata: map[string]any{
			"endpoint": server.URL,
		},
	})
	if err != nil {
		t.Fatalf("ClientFor() error = %v", err)
	}

	items, err := client.ListPortForwards(context.Background())
	if err != nil {
		t.Fatalf("ListPortForwards() error = %v", err)
	}
	if len(items) != 1 || items[0].SessionID != "session-1" {
		t.Fatalf("items = %#v, want session-1", items)
	}
	created, err := client.RegisterPortForward(context.Background(), domainresource.PortForwardRegisterInput{
		Namespace:  "platform",
		TargetKind: "Pod",
		TargetName: "api-0",
		LocalPort:  18080,
		RemotePort: 8080,
	})
	if err != nil {
		t.Fatalf("RegisterPortForward() error = %v", err)
	}
	if created.SessionID != "session-2" || created.Status != "registered" {
		t.Fatalf("created = %#v, want registered session-2", created)
	}
	if err := client.StopPortForward(context.Background(), "session-2"); err != nil {
		t.Fatalf("StopPortForward() error = %v", err)
	}
	if len(seen) != 3 {
		t.Fatalf("request count = %d, want 3: %#v", len(seen), seen)
	}
}

func TestClientStreamPortForwardBridgesWebSocketBytes(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer agent-token" {
			t.Fatalf("Authorization = %q, want bearer token", r.Header.Get("Authorization"))
		}
		if r.URL.Path != "/api/v1/platform/network/port-forwards/session-2/tunnel" {
			t.Fatalf("path = %s, want port-forward tunnel path", r.URL.Path)
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Fatalf("upgrade websocket: %v", err)
		}
		defer func() { _ = conn.Close() }()
		messageType, payload, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("read tunnel message: %v", err)
		}
		if messageType != websocket.BinaryMessage || string(payload) != "ping" {
			t.Fatalf("message type=%d payload=%q, want binary ping", messageType, string(payload))
		}
		if err := conn.WriteMessage(websocket.BinaryMessage, []byte("pong")); err != nil {
			t.Fatalf("write tunnel message: %v", err)
		}
	}))
	defer server.Close()

	client, err := NewRegistry(time.Second).ClientFor(domaincluster.Connection{
		Summary: domaincluster.Summary{ID: "cluster-a"},
		Metadata: map[string]any{
			"endpoint": server.URL,
			"token":    "agent-token",
		},
	})
	if err != nil {
		t.Fatalf("ClientFor() error = %v", err)
	}

	local, peer := net.Pipe()
	defer func() { _ = local.Close() }()
	defer func() { _ = peer.Close() }()
	if err := peer.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatalf("set pipe deadline: %v", err)
	}
	errCh := make(chan error, 1)
	go func() {
		errCh <- client.StreamPortForward(context.Background(), "session-2", local)
	}()
	if _, err := peer.Write([]byte("ping")); err != nil {
		t.Fatalf("write local pipe: %v", err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(peer, buf); err != nil {
		t.Fatalf("read local pipe: %v", err)
	}
	if string(buf) != "pong" {
		t.Fatalf("pipe payload = %q, want pong", string(buf))
	}
	if err := <-errCh; err != nil {
		t.Fatalf("StreamPortForward() error = %v", err)
	}
}

func TestClientCustomResourceMethodsUseAgentPlatformEndpoints(t *testing.T) {
	definition := domainresource.CRDResourceDefinition{
		CRDName:    "widgets.example.com",
		Group:      "example.com",
		Version:    "v1",
		Resource:   "widgets",
		Kind:       "Widget",
		Namespaced: true,
	}
	var seen []string
	server := httptest.NewServer(customResourceTestHandler(t, &seen))
	defer server.Close()

	client, err := NewRegistry(time.Second).ClientFor(domaincluster.Connection{
		Summary: domaincluster.Summary{ID: "cluster-a"},
		Metadata: map[string]any{
			"endpoint": server.URL,
		},
	})
	if err != nil {
		t.Fatalf("ClientFor() error = %v", err)
	}

	if _, err := client.ListCustomResources(context.Background(), definition, "platform"); err != nil {
		t.Fatalf("ListCustomResources() error = %v", err)
	}
	if _, err := client.CreateCustomResourceYAML(context.Background(), definition, "platform", "kind: Widget\nmetadata:\n  name: created\n"); err != nil {
		t.Fatalf("CreateCustomResourceYAML() error = %v", err)
	}
	if _, err := client.GetCustomResourceYAML(context.Background(), definition, "platform", "sample"); err != nil {
		t.Fatalf("GetCustomResourceYAML() error = %v", err)
	}
	if _, err := client.ApplyCustomResourceYAML(context.Background(), definition, "platform", "sample", "kind: Widget\nmetadata:\n  name: sample\n"); err != nil {
		t.Fatalf("ApplyCustomResourceYAML() error = %v", err)
	}
	if err := client.DeleteCustomResource(context.Background(), definition, "platform", "sample", "observed-uid"); err != nil {
		t.Fatalf("DeleteCustomResource() error = %v", err)
	}
	if len(seen) != 5 {
		t.Fatalf("request count = %d, want 5: %#v", len(seen), seen)
	}
}

func TestCustomResourceDeleteRejectsOldAgentWithoutFallback(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/platform/ownership-v2/extensions/custom-resources/delete-observed" {
			t.Errorf("unsafe fallback request: %s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	client, err := NewRegistry(time.Second).ClientFor(domaincluster.Connection{
		Summary: domaincluster.Summary{ID: "old-agent"}, Metadata: map[string]any{"endpoint": server.URL},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.DeleteCustomResource(t.Context(), domainresource.CRDResourceDefinition{}, "test", "periodic", "observed-uid"); err == nil || requests != 1 {
		t.Fatalf("old Agent deletion must fail closed: requests=%d, err=%v", requests, err)
	}
}

func TestClientHelmMutationMethodsUseAgentPlatformEndpoints(t *testing.T) {
	var seen []string
	server := httptest.NewServer(helmMutationTestHandler(t, &seen))
	defer server.Close()

	client, err := NewRegistry(time.Second).ClientFor(domaincluster.Connection{
		Summary: domaincluster.Summary{ID: "cluster-a"},
		Metadata: map[string]any{
			"endpoint": server.URL,
		},
	})
	if err != nil {
		t.Fatalf("ClientFor() error = %v", err)
	}

	installed, err := client.InstallHelmChart(context.Background(), domainresource.HelmChartInstallInput{
		RepositoryURL: "https://charts.example",
		ChartName:     "nginx",
		Version:       "1.2.3",
		ReleaseName:   "edge",
		Namespace:     "platform",
	})
	if err != nil {
		t.Fatalf("InstallHelmChart() error = %v", err)
	}
	if installed.Name != "edge" || installed.Revision != "1" {
		t.Fatalf("installed = %#v, want edge revision 1", installed)
	}
	values, err := client.UpdateHelmReleaseValues(context.Background(), "platform", "edge", "replicaCount: 2\n", 0)
	if err != nil {
		t.Fatalf("UpdateHelmReleaseValues() error = %v", err)
	}
	if values.Revision != "2" || !values.Editable {
		t.Fatalf("values = %#v, want revision 2 editable", values)
	}
	if err := client.DeleteHelmRelease(context.Background(), "platform", "edge"); err != nil {
		t.Fatalf("DeleteHelmRelease() error = %v", err)
	}
	if len(seen) != 3 {
		t.Fatalf("request count = %d, want 3: %#v", len(seen), seen)
	}
}

func TestNativeMutationsRejectOldAgentWithoutFallback(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if !strings.HasPrefix(r.URL.Path, "/api/v1/platform/ownership-v2/") {
			t.Errorf("unprotected request: %s", r.URL.Path)
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	client := &Client{baseURL: server.URL, httpClient: server.Client()}
	actions := []func() error{
		func() error { return client.RestartDeployment(t.Context(), "test", "app") },
		func() error { return client.ScaleStatefulSet(t.Context(), "test", "app", 2) },
		func() error { return client.RollbackDeployment(t.Context(), "test", "app", "1") },
		func() error {
			_, _, err := client.UpdateDeploymentImage(t.Context(), "test", "app", "web", "image")
			return err
		},
		func() error {
			_, err := client.ApplyResourceYAML(t.Context(), "test", "Service", "app", "{}")
			return err
		},
		func() error { return client.DeleteResource(t.Context(), "test", "Service", "app") },
	}
	for _, action := range actions {
		if err := action(); !errors.Is(err, apperrors.ErrUnsupportedOperation) {
			t.Fatalf("old Agent result: %v", err)
		}
	}
	if requests != len(actions) {
		t.Fatalf("unexpected fallback requests: %d", requests)
	}
}

func TestBasicResourceErrorsDistinguishOldAgentFromMissingResource(t *testing.T) {
	for _, test := range []struct {
		name, contentType string
		status            int
		want              error
	}{
		{"older Agent", "text/plain", 404, apperrors.ErrUnsupportedOperation},
		{"resource missing", "application/json", 404, apperrors.ErrNotFound},
		{"Kubernetes RBAC", "application/json", 403, apperrors.ErrAccessDenied},
		{"invalid data", "application/json", 400, apperrors.ErrInvalidArgument},
		{"ownership conflict", "application/json", 409, apperrors.ErrConflict},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/platform/ownership-v2/configuration/secrets/auth/detail" || r.URL.Query().Get("namespace") != "team + one" {
					t.Errorf("wrong request %s", r.URL)
				}
				w.Header().Set("Content-Type", test.contentType)
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(`{"error":"private-secret-value"}`))
			}))
			defer server.Close()
			client := &Client{baseURL: server.URL, httpClient: server.Client()}
			_, err := client.GetSecretDetail(context.Background(), "team + one", "auth")
			if !errors.Is(err, test.want) || strings.Contains(err.Error(), "private-secret-value") {
				t.Fatalf("classification: %v", err)
			}
		})
	}
}

func TestDrainUsesLongRequestTimeoutWithoutChangingSharedClient(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/platform/ownership-v2/infrastructure/nodes/node/drain" {
			t.Errorf("wrong path %s", r.URL.Path)
		}
		time.Sleep(25 * time.Millisecond)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	httpClient := server.Client()
	httpClient.Timeout = time.Millisecond
	transport, ok := httpClient.Transport.(*http.Transport)
	if !ok {
		t.Fatal("test server must provide an HTTP transport")
	}
	transport.ResponseHeaderTimeout = time.Millisecond
	client := &Client{baseURL: server.URL, httpClient: httpClient}
	if err := client.DrainNode(context.Background(), "node", domainresource.NodeDrainInput{TimeoutSeconds: 30}); err != nil {
		t.Fatal(err)
	}
	if httpClient.Timeout != time.Millisecond {
		t.Fatal("drain mutated the shared client timeout")
	}
	if transport.ResponseHeaderTimeout != time.Millisecond {
		t.Fatal("drain mutated the shared transport header timeout")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := client.DrainNode(ctx, "node", domainresource.NodeDrainInput{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled drain: %v", err)
	}
}

func TestAgentTerminalCancellationClosesUpstreamSocket(t *testing.T) {
	opened := make(chan struct{})
	released := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		defer close(released)
		close(opened)
		for {
			var message terminalMessage
			if err := conn.ReadJSON(&message); err != nil || message.Type == "close" {
				return
			}
		}
	}))
	defer server.Close()
	client, err := NewRegistry(time.Second).ClientFor(domaincluster.Connection{Summary: domaincluster.Summary{ID: "cluster-a"}, Metadata: map[string]any{"endpoint": server.URL}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stdin, writer := io.Pipe()
	defer func() { _ = stdin.Close() }()
	defer func() { _ = writer.Close() }()
	done := make(chan error, 1)
	go func() {
		done <- client.StreamPodTerminal(ctx, "test", "api", "main", "/bin/sh", stdin, io.Discard, io.Discard, nil, "uid-a")
	}()
	select {
	case <-opened:
	case <-time.After(2 * time.Second):
		t.Fatal("not opened")
	}
	cancel()
	select {
	case <-released:
	case <-time.After(2 * time.Second):
		t.Fatal("Agent socket not released")
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Core caller not released")
	}
}
