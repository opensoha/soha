package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/hashicorp/yamux"
	"github.com/opensoha/soha/contracts/helmrelease"
	contractresource "github.com/opensoha/soha/contracts/resource"
	domaincluster "github.com/opensoha/soha/internal/domain/cluster"
	domainrelease "github.com/opensoha/soha/internal/domain/release"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type Registry struct {
	defaultTimeout atomic.Int64
	sessionsMu     sync.RWMutex
	closed         bool
	sessions       map[string]*yamux.Session
	transports     map[string]*http.Transport
}

func NewRegistry(defaultTimeout time.Duration) *Registry {
	if defaultTimeout <= 0 {
		defaultTimeout = 10 * time.Second
	}
	registry := &Registry{sessions: make(map[string]*yamux.Session), transports: make(map[string]*http.Transport)}
	registry.SetDefaultTimeout(defaultTimeout)
	return registry
}

func (r *Registry) Attach(ctx context.Context, clusterID string, connection net.Conn) error {
	clusterID = strings.TrimSpace(clusterID)
	if clusterID == "" || connection == nil {
		return fmt.Errorf("cluster id and reverse connection are required")
	}
	config := yamux.DefaultConfig()
	config.KeepAliveInterval = 15 * time.Second
	config.StreamOpenTimeout = 10 * time.Second
	config.LogOutput = io.Discard
	session, err := yamux.Server(connection, config)
	if err != nil {
		return fmt.Errorf("create agent reverse session: %w", err)
	}

	r.sessionsMu.Lock()
	if r.closed {
		r.sessionsMu.Unlock()
		_ = session.Close()
		return fmt.Errorf("agent reverse registry is closed")
	}
	previous := r.sessions[clusterID]
	r.closeReverseTransportLocked(clusterID)
	r.sessions[clusterID] = session
	r.sessionsMu.Unlock()
	if previous != nil {
		_ = previous.Close()
	}

	defer func() {
		r.sessionsMu.Lock()
		if r.sessions[clusterID] == session {
			delete(r.sessions, clusterID)
			r.closeReverseTransportLocked(clusterID)
		}
		r.sessionsMu.Unlock()
		_ = session.Close()
	}()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-session.CloseChan():
		return nil
	}
}

func (r *Registry) Connected(clusterID string) bool {
	r.sessionsMu.RLock()
	session := r.sessions[strings.TrimSpace(clusterID)]
	r.sessionsMu.RUnlock()
	return session != nil && !session.IsClosed()
}

func (r *Registry) Open(ctx context.Context, clusterID string) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.sessionsMu.RLock()
	session := r.sessions[strings.TrimSpace(clusterID)]
	r.sessionsMu.RUnlock()
	if session == nil || session.IsClosed() {
		return nil, fmt.Errorf("agent reverse session is not connected for cluster %s", clusterID)
	}
	stream, err := session.OpenStream()
	if err != nil {
		return nil, fmt.Errorf("open agent reverse stream: %w", err)
	}
	return stream, nil
}

func (r *Registry) Close() error {
	r.sessionsMu.Lock()
	r.closed = true
	sessions := r.sessions
	r.sessions = make(map[string]*yamux.Session)
	for clusterID := range r.transports {
		r.closeReverseTransportLocked(clusterID)
	}
	r.sessionsMu.Unlock()
	var combined error
	for _, session := range sessions {
		combined = errors.Join(combined, session.Close())
	}
	return combined
}

func (r *Registry) SetDefaultTimeout(timeout time.Duration) {
	if timeout > 0 {
		r.sessionsMu.Lock()
		r.defaultTimeout.Store(int64(timeout))
		for clusterID := range r.transports {
			r.closeReverseTransportLocked(clusterID)
		}
		r.sessionsMu.Unlock()
	}
}

type Client struct {
	baseURL    string
	token      string
	httpClient *http.Client
	wsDialer   *websocket.Dialer
}

const maxAgentJSONResponseBytes = 16 << 20

type RuntimeExecutionTask struct {
	TaskID                   string    `json:"taskId"`
	ApplicationID            string    `json:"applicationId"`
	ApplicationEnvironmentID string    `json:"applicationEnvironmentId,omitempty"`
	TaskKind                 string    `json:"taskKind"`
	ProviderKind             string    `json:"providerKind"`
	Status                   string    `json:"status"`
	CurrentCommand           string    `json:"currentCommand,omitempty"`
	CommandIndex             int       `json:"commandIndex,omitempty"`
	CommandCount             int       `json:"commandCount,omitempty"`
	WorkspacePath            string    `json:"workspacePath,omitempty"`
	StartedAt                time.Time `json:"startedAt"`
	UpdatedAt                time.Time `json:"updatedAt"`
	StopSource               string    `json:"stopSource,omitempty"`
	StopReason               string    `json:"stopReason,omitempty"`
}

type scaleDeploymentRequest struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Replicas  int32  `json:"replicas"`
}

type restartDeploymentRequest struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

type restartStatefulSetRequest struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

type scaleStatefulSetRequest struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Replicas  int32  `json:"replicas"`
}

type restartDaemonSetRequest struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

type updateDeploymentImageRequest struct {
	Namespace           string `json:"namespace"`
	Name                string `json:"name"`
	ContainerName       string `json:"containerName,omitempty"`
	Image               string `json:"image"`
	ExpectedResourceUID string `json:"expectedResourceUid,omitempty"`
}

type execPodRequest struct {
	Command        string `json:"command"`
	Container      string `json:"container,omitempty"`
	TimeoutSeconds int64  `json:"timeoutSeconds,omitempty"`
}

type rollbackDeploymentRequest struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Revision  string `json:"revision"`
}

type resourceYAMLRequest struct {
	Namespace string `json:"namespace"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Content   string `json:"content"`
}

type deleteResourceRequest struct {
	Namespace string `json:"namespace"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
}

type customResourceListRequest struct {
	Definition domainresource.CRDResourceDefinition `json:"definition"`
	Namespace  string                               `json:"namespace"`
}

type customResourceYAMLRequest = domainresource.CustomResourceYAMLRequest

type terminalMessage struct {
	Type    string `json:"type"`
	Data    string `json:"data,omitempty"`
	Message string `json:"message,omitempty"`
	Cols    int    `json:"cols,omitempty"`
	Rows    int    `json:"rows,omitempty"`
}

type cancelRuntimeTaskRequest struct {
	Reason string `json:"reason"`
}

func (r *Registry) ClientFor(connection domaincluster.Connection) (*Client, error) {
	endpoint, _ := connection.Metadata["endpoint"].(string)
	token, _ := connection.Metadata["token"].(string)
	transportMode, _ := connection.Metadata["transport"].(string)
	if strings.TrimSpace(transportMode) == "reverse_session" {
		dialContext := func(ctx context.Context, _, _ string) (net.Conn, error) {
			return r.Open(ctx, connection.Summary.ID)
		}
		transport := r.reverseTransport(connection.Summary.ID)
		wsDialer := *websocket.DefaultDialer
		wsDialer.NetDialContext = dialContext
		return &Client{
			baseURL:    "http://soha-agent.internal",
			token:      token,
			httpClient: &http.Client{Transport: transport, Timeout: time.Duration(r.defaultTimeout.Load())},
			wsDialer:   &wsDialer,
		}, nil
	}
	if strings.TrimSpace(endpoint) == "" {
		return nil, fmt.Errorf("agent endpoint is missing for cluster %s", connection.Summary.ID)
	}
	wsDialer := *websocket.DefaultDialer
	return &Client{
		baseURL: strings.TrimRight(endpoint, "/"),
		token:   token,
		httpClient: &http.Client{
			Timeout: time.Duration(r.defaultTimeout.Load()),
		},
		wsDialer: &wsDialer,
	}, nil
}

func (c *Client) GetSummary(ctx context.Context) (domaincluster.Summary, error) {
	var payload struct {
		Data domaincluster.Summary `json:"data"`
	}
	if err := c.request(ctx, http.MethodGet, "/api/v1/platform/summary", nil, &payload); err != nil {
		return domaincluster.Summary{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListNamespaces(ctx context.Context) ([]domainresource.NamespaceView, error) {
	var payload struct {
		Items []domainresource.NamespaceView `json:"items"`
	}
	if err := c.request(ctx, http.MethodGet, "/api/v1/platform/namespaces", nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) ListNodes(ctx context.Context) ([]domainresource.NodeView, error) {
	var payload struct {
		Items []domainresource.NodeView `json:"items"`
	}
	if err := c.request(ctx, http.MethodGet, "/api/v1/platform/infrastructure/nodes", nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetNodeDetail(ctx context.Context, name string) (domainresource.NodeDetailView, error) {
	var payload struct {
		Data domainresource.NodeDetailView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/infrastructure/nodes/%s/detail", url.PathEscape(name))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.NodeDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListPods(ctx context.Context, namespace string) ([]domainresource.PodView, error) {
	var payload struct {
		Items []domainresource.PodView `json:"items"`
	}
	path := fmt.Sprintf("/api/v1/platform/workloads/pods?namespace=%s", url.QueryEscape(namespace))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetPodDetail(ctx context.Context, namespace, name string) (domainresource.PodDetailView, error) {
	var payload struct {
		Data domainresource.PodDetailView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/workloads/pods/%s/detail?namespace=%s", url.PathEscape(name), url.QueryEscape(namespace))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.PodDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) GetPodLogs(ctx context.Context, namespace, name, container string, tailLines, sinceSeconds int64, previous bool, expectedUID string) (domainresource.PodLogsView, error) {
	var payload struct {
		Data domainresource.PodLogsView `json:"data"`
	}
	values := url.Values{}
	values.Set("namespace", namespace)
	if container != "" {
		values.Set("container", container)
	}
	if tailLines > 0 {
		values.Set("tailLines", fmt.Sprintf("%d", tailLines))
	}
	if sinceSeconds > 0 {
		values.Set("sinceSeconds", fmt.Sprintf("%d", sinceSeconds))
	}
	if previous {
		values.Set("previous", "true")
	}
	path := podSessionPath(name, "logs", expectedUID, values)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.PodLogsView{}, err
	}
	return payload.Data, nil
}

func (c *Client) QueryPodLogs(ctx context.Context, query domainresource.LogQuery) (domainresource.LogPage, error) {
	var payload struct {
		Data domainresource.LogPage `json:"data"`
	}
	if err := c.request(ctx, http.MethodPost, "/api/v1/platform/logs/query", query, &payload); err != nil {
		return domainresource.LogPage{}, err
	}
	return payload.Data, nil
}

func (c *Client) GetPodYAML(ctx context.Context, namespace, name string) (domainresource.ResourceYAMLView, error) {
	var payload struct {
		Data domainresource.ResourceYAMLView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/workloads/pods/%s/yaml?namespace=%s", url.PathEscape(name), url.QueryEscape(namespace))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.ResourceYAMLView{}, err
	}
	return payload.Data, nil
}

func (c *Client) StreamPodLogs(ctx context.Context, namespace, name, container string, tailLines, sinceSeconds int64, stdout io.Writer, expectedUID string) error {
	values := url.Values{}
	values.Set("namespace", namespace)
	if container != "" {
		values.Set("container", container)
	}
	if tailLines > 0 {
		values.Set("tailLines", fmt.Sprintf("%d", tailLines))
	}
	if sinceSeconds > 0 {
		values.Set("sinceSeconds", fmt.Sprintf("%d", sinceSeconds))
	}
	path := podSessionPath(name, "logs/stream", expectedUID, values)
	stream, err := c.openStream(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	defer func() { _ = stream.Close() }()
	if _, err := io.Copy(stdout, stream); err != nil {
		return fmt.Errorf("copy agent stream response: %w", err)
	}
	return nil
}

func (c *Client) StreamPodLogEvents(ctx context.Context, query domainresource.LogQuery, emit func(domainresource.LogStreamEvent) error) error {
	if emit == nil {
		return fmt.Errorf("event writer is required")
	}
	stream, err := c.openStream(ctx, http.MethodPost, "/api/v1/platform/logs/stream", query)
	if err != nil {
		return err
	}
	defer func() { _ = stream.Close() }()

	scanner := bufio.NewScanner(stream)
	scanner.Buffer(make([]byte, 64*1024), 512*1024)
	for scanner.Scan() {
		var event domainresource.LogStreamEvent
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
			return fmt.Errorf("decode agent log stream event: %w", err)
		}
		if err := emit(event); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read agent log stream: %w", err)
	}
	return nil
}

func (c *Client) ExecPod(ctx context.Context, namespace, name, container, command string, timeoutSeconds int64) (domainresource.PodExecView, error) {
	var payload struct {
		Data domainresource.PodExecView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/workloads/pods/%s/exec?namespace=%s", url.PathEscape(name), url.QueryEscape(namespace))
	err := c.request(ctx, http.MethodPost, path, execPodRequest{
		Command:        command,
		Container:      container,
		TimeoutSeconds: timeoutSeconds,
	}, &payload)
	if err != nil {
		return domainresource.PodExecView{}, err
	}
	return payload.Data, nil
}

func (c *Client) StreamPodTerminal(ctx context.Context, namespace, name, container, shell string, stdin io.Reader, stdout, stderr io.Writer, sizeQueue domainresource.TerminalSizeQueue, expectedUID string) error {
	values := url.Values{}
	values.Set("namespace", namespace)
	if container != "" {
		values.Set("container", container)
	}
	if shell != "" {
		values.Set("shell", shell)
	}
	path := podSessionPath(name, "terminal", expectedUID, values)
	endpoint, err := c.websocketEndpoint(path)
	if err != nil {
		return err
	}
	headers := http.Header{}
	if c.token != "" {
		headers.Set("Authorization", "Bearer "+c.token)
	}
	conn, resp, err := c.wsDialer.DialContext(ctx, endpoint, headers)
	if err != nil {
		if resp != nil {
			if resp.Body != nil {
				_ = resp.Body.Close()
			}
			if expectedUID != "" {
				if responseErr := agentResponseError(path, resp); responseErr != nil {
					return responseErr
				}
			}
			return fmt.Errorf("agent terminal websocket failed with status %d", resp.StatusCode)
		}
		return fmt.Errorf("connect agent terminal websocket: %w", err)
	}
	defer func() { _ = conn.Close() }()

	var writeMu sync.Mutex
	errCh := make(chan error, 1)
	go c.readAgentTerminalMessages(ctx, conn, stdout, stderr, errCh)
	go c.copyAgentTerminalInput(ctx, conn, &writeMu, stdin)
	if sizeQueue != nil {
		go c.forwardAgentTerminalResizes(ctx, conn, &writeMu, sizeQueue)
	}

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		_ = writeAgentTerminalMessage(conn, &writeMu, terminalMessage{Type: "close"})
		return ctx.Err()
	}
}

const podSessionPathPrefix = "/api/v1/platform/workloads/pods/"

func podSessionPath(name, session, expectedUID string, values url.Values) string {
	if expectedUID != "" {
		values.Set("expectedUid", expectedUID)
		session = "uid-bound/" + session
	}
	return podSessionPathPrefix + url.PathEscape(name) + "/" + session + "?" + values.Encode()
}

func isUIDBoundPodSessionPath(path string) bool {
	return strings.HasPrefix(path, podSessionPathPrefix) && strings.Contains(path, "/uid-bound/")
}

func uidBoundPodSessionResponseError(resp *http.Response) error {
	if resp.StatusCode >= http.StatusMultipleChoices && resp.StatusCode < http.StatusBadRequest {
		return fmt.Errorf("%w: Agent redirected a UID-bound Pod session", apperrors.ErrUnsupportedOperation)
	}
	if resp.StatusCode == http.StatusMethodNotAllowed || (resp.StatusCode == http.StatusNotFound && !strings.Contains(resp.Header.Get("Content-Type"), "application/json")) {
		return fmt.Errorf("%w: upgrade the Agent to support UID-bound Pod sessions", apperrors.ErrUnsupportedOperation)
	}
	return nil
}

func (c *Client) readAgentTerminalMessages(ctx context.Context, conn *websocket.Conn, stdout, stderr io.Writer, errCh chan<- error) {
	for {
		var message terminalMessage
		if err := conn.ReadJSON(&message); err != nil {
			if ctx.Err() != nil {
				errCh <- ctx.Err()
				return
			}
			errCh <- err
			return
		}
		switch message.Type {
		case "stdout":
			if _, err := io.WriteString(stdout, message.Data); err != nil {
				errCh <- err
				return
			}
		case "stderr":
			if _, err := io.WriteString(stderr, message.Data); err != nil {
				errCh <- err
				return
			}
		case "error":
			errCh <- fmt.Errorf("agent terminal error: %s", strings.TrimSpace(message.Message))
			return
		case "exit":
			errCh <- nil
			return
		}
	}
}

func (c *Client) copyAgentTerminalInput(ctx context.Context, conn *websocket.Conn, writeMu *sync.Mutex, stdin io.Reader) {
	buffer := make([]byte, 4096)
	for {
		n, err := stdin.Read(buffer)
		if n > 0 {
			if writeAgentTerminalMessage(conn, writeMu, terminalMessage{Type: "input", Data: string(buffer[:n])}) != nil {
				return
			}
		}
		if err != nil {
			_ = writeAgentTerminalMessage(conn, writeMu, terminalMessage{Type: "close"})
			return
		}
		if ctx.Err() != nil {
			return
		}
	}
}

func (c *Client) forwardAgentTerminalResizes(ctx context.Context, conn *websocket.Conn, writeMu *sync.Mutex, sizeQueue domainresource.TerminalSizeQueue) {
	for {
		size := sizeQueue.Next()
		if size == nil || ctx.Err() != nil {
			return
		}
		if writeAgentTerminalMessage(conn, writeMu, terminalMessage{
			Type: "resize",
			Cols: int(size.Width),
			Rows: int(size.Height),
		}) != nil {
			return
		}
	}
}

func writeAgentTerminalMessage(conn *websocket.Conn, writeMu *sync.Mutex, message terminalMessage) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	if err := conn.SetWriteDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return err
	}
	return conn.WriteJSON(message)
}

func (c *Client) ListDeployments(ctx context.Context, namespace string) ([]domainresource.DeploymentView, error) {
	var payload struct {
		Items []domainresource.DeploymentView `json:"items"`
	}
	path := fmt.Sprintf("/api/v1/platform/workloads/deployments?namespace=%s", url.QueryEscape(namespace))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetDeploymentDetail(ctx context.Context, namespace, name string) (domainresource.DeploymentDetailView, error) {
	var payload struct {
		Data domainresource.DeploymentDetailView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/workloads/deployments/%s/detail?namespace=%s", url.PathEscape(name), url.QueryEscape(namespace))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.DeploymentDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) GetDeploymentYAML(ctx context.Context, namespace, name string) (domainresource.ResourceYAMLView, error) {
	var payload struct {
		Data domainresource.ResourceYAMLView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/workloads/deployments/%s/yaml?namespace=%s", url.PathEscape(name), url.QueryEscape(namespace))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.ResourceYAMLView{}, err
	}
	return payload.Data, nil
}

func (c *Client) GetDeploymentRolloutStatus(ctx context.Context, namespace, name string) (domainresource.DeploymentRolloutStatusView, error) {
	var payload struct {
		Data domainresource.DeploymentRolloutStatusView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/workloads/deployments/%s/rollout-status?namespace=%s", url.PathEscape(name), url.QueryEscape(namespace))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.DeploymentRolloutStatusView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListDeploymentRolloutHistory(ctx context.Context, namespace, name string) ([]domainresource.RolloutHistoryView, error) {
	var payload struct {
		Items []domainresource.RolloutHistoryView `json:"items"`
	}
	path := fmt.Sprintf("/api/v1/platform/workloads/deployments/%s/rollouts?namespace=%s", url.PathEscape(name), url.QueryEscape(namespace))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) RollbackDeployment(ctx context.Context, namespace, name, revision string) error {
	return c.request(ctx, http.MethodPost, "/api/v1/platform/ownership-v2/actions/deployments/rollback", rollbackDeploymentRequest{
		Namespace: namespace,
		Name:      name,
		Revision:  revision,
	}, nil)
}

func (c *Client) ListStatefulSets(ctx context.Context, namespace string) ([]domainresource.StatefulSetView, error) {
	var payload struct {
		Items []domainresource.StatefulSetView `json:"items"`
	}
	path := withNamespace("/api/v1/platform/workloads/statefulsets", namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetStatefulSetDetail(ctx context.Context, namespace, name string) (domainresource.StatefulSetDetailView, error) {
	var payload struct {
		Data domainresource.StatefulSetDetailView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/workloads/statefulsets/%s/detail?namespace=%s", url.PathEscape(name), url.QueryEscape(namespace))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.StatefulSetDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) GetStatefulSetYAML(ctx context.Context, namespace, name string) (domainresource.ResourceYAMLView, error) {
	var payload struct {
		Data domainresource.ResourceYAMLView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/workloads/statefulsets/%s/yaml?namespace=%s", url.PathEscape(name), url.QueryEscape(namespace))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.ResourceYAMLView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListDaemonSets(ctx context.Context, namespace string) ([]domainresource.DaemonSetView, error) {
	var payload struct {
		Items []domainresource.DaemonSetView `json:"items"`
	}
	path := withNamespace("/api/v1/platform/workloads/daemonsets", namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetDaemonSetDetail(ctx context.Context, namespace, name string) (domainresource.DaemonSetDetailView, error) {
	var payload struct {
		Data domainresource.DaemonSetDetailView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/workloads/daemonsets/%s/detail?namespace=%s", url.PathEscape(name), url.QueryEscape(namespace))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.DaemonSetDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) GetDaemonSetYAML(ctx context.Context, namespace, name string) (domainresource.ResourceYAMLView, error) {
	var payload struct {
		Data domainresource.ResourceYAMLView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/workloads/daemonsets/%s/yaml?namespace=%s", url.PathEscape(name), url.QueryEscape(namespace))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.ResourceYAMLView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListJobs(ctx context.Context, namespace string) ([]domainresource.JobView, error) {
	var payload struct {
		Items []domainresource.JobView `json:"items"`
	}
	path := withNamespace("/api/v1/platform/workloads/jobs", namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetJobDetail(ctx context.Context, namespace, name string) (domainresource.JobDetailView, error) {
	var payload struct {
		Data domainresource.JobDetailView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/workloads/jobs/%s/detail?namespace=%s", url.PathEscape(name), url.QueryEscape(namespace))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.JobDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) GetJobYAML(ctx context.Context, namespace, name string) (domainresource.ResourceYAMLView, error) {
	var payload struct {
		Data domainresource.ResourceYAMLView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/workloads/jobs/%s/yaml?namespace=%s", url.PathEscape(name), url.QueryEscape(namespace))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.ResourceYAMLView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListCronJobs(ctx context.Context, namespace string) ([]domainresource.CronJobView, error) {
	var payload struct {
		Items []domainresource.CronJobView `json:"items"`
	}
	path := withNamespace("/api/v1/platform/workloads/cronjobs", namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) ListReplicaSets(ctx context.Context, namespace string) ([]domainresource.ReplicaSetView, error) {
	var payload struct {
		Items []domainresource.ReplicaSetView `json:"items"`
	}
	path := withNamespace("/api/v1/platform/workloads/replicasets", namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetReplicaSetDetail(ctx context.Context, namespace, name string) (domainresource.ReplicaSetDetailView, error) {
	var payload struct {
		Data domainresource.ReplicaSetDetailView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/workloads/replicasets/%s/detail?namespace=%s", url.PathEscape(name), url.QueryEscape(namespace))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.ReplicaSetDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListConfigMaps(ctx context.Context, namespace string) ([]domainresource.ConfigMapView, error) {
	var payload struct {
		Items []domainresource.ConfigMapView `json:"items"`
	}
	path := withNamespace("/api/v1/platform/configuration/configmaps", namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) ListSecrets(ctx context.Context, namespace string) ([]domainresource.SecretView, error) {
	var payload struct {
		Items []domainresource.SecretView `json:"items"`
	}
	path := withNamespace("/api/v1/platform/configuration/secrets", namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) ListServiceAccounts(ctx context.Context, namespace string) ([]domainresource.ServiceAccountView, error) {
	var payload struct {
		Items []domainresource.ServiceAccountView `json:"items"`
	}
	path := withNamespace("/api/v1/platform/access-control/serviceaccounts", namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetServiceAccountDetail(ctx context.Context, namespace, name string) (domainresource.ServiceAccountDetailView, error) {
	var payload struct {
		Data domainresource.ServiceAccountDetailView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/access-control/serviceaccounts/%s/detail?namespace=%s", url.PathEscape(name), url.QueryEscape(namespace))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.ServiceAccountDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ReviewSubjectAccess(ctx context.Context, input domainresource.SubjectAccessReviewInput) (domainresource.SubjectAccessReviewResult, error) {
	var payload struct {
		Data domainresource.SubjectAccessReviewResult `json:"data"`
	}
	if err := c.request(ctx, http.MethodPost, "/api/v1/platform/access-control/access-reviews", input, &payload); err != nil {
		return domainresource.SubjectAccessReviewResult{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListRoles(ctx context.Context, namespace string) ([]domainresource.RoleView, error) {
	var payload struct {
		Items []domainresource.RoleView `json:"items"`
	}
	path := withNamespace("/api/v1/platform/access-control/roles", namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetRoleDetail(ctx context.Context, namespace, name string) (domainresource.RoleDetailView, error) {
	var payload struct {
		Data domainresource.RoleDetailView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/access-control/roles/%s/detail?namespace=%s", url.PathEscape(name), url.QueryEscape(namespace))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.RoleDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListRoleBindings(ctx context.Context, namespace string) ([]domainresource.RoleBindingView, error) {
	var payload struct {
		Items []domainresource.RoleBindingView `json:"items"`
	}
	path := withNamespace("/api/v1/platform/access-control/rolebindings", namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) ListRoleBindingsForServiceAccount(ctx context.Context, namespace, name string) ([]domainresource.RoleBindingView, error) {
	var payload struct {
		Items []domainresource.RoleBindingView `json:"items"`
	}
	values := url.Values{}
	values.Set("namespace", namespace)
	values.Set("subjectKind", "ServiceAccount")
	values.Set("subjectName", name)
	values.Set("subjectNamespace", namespace)
	path := "/api/v1/platform/access-control/rolebindings?" + values.Encode()
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetRoleBindingDetail(ctx context.Context, namespace, name string) (domainresource.RoleBindingDetailView, error) {
	var payload struct {
		Data domainresource.RoleBindingDetailView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/access-control/rolebindings/%s/detail?namespace=%s", url.PathEscape(name), url.QueryEscape(namespace))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.RoleBindingDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListHorizontalPodAutoscalers(ctx context.Context, namespace string) ([]domainresource.HorizontalPodAutoscalerView, error) {
	var payload struct {
		Items []domainresource.HorizontalPodAutoscalerView `json:"items"`
	}
	path := withNamespace("/api/v1/platform/configuration/hpas", namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetHorizontalPodAutoscalerDetail(ctx context.Context, namespace, name string) (domainresource.HorizontalPodAutoscalerDetailView, error) {
	var payload struct {
		Data domainresource.HorizontalPodAutoscalerDetailView `json:"data"`
	}
	path := withNamespace(fmt.Sprintf("/api/v1/platform/configuration/hpas/%s/detail", url.PathEscape(name)), namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.HorizontalPodAutoscalerDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListPodDisruptionBudgets(ctx context.Context, namespace string) ([]domainresource.PodDisruptionBudgetView, error) {
	var payload struct {
		Items []domainresource.PodDisruptionBudgetView `json:"items"`
	}
	path := withNamespace("/api/v1/platform/configuration/poddisruptionbudgets", namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetPodDisruptionBudgetDetail(ctx context.Context, namespace, name string) (domainresource.PodDisruptionBudgetDetailView, error) {
	var payload struct {
		Data domainresource.PodDisruptionBudgetDetailView `json:"data"`
	}
	path := withNamespace(fmt.Sprintf("/api/v1/platform/configuration/poddisruptionbudgets/%s/detail", url.PathEscape(name)), namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.PodDisruptionBudgetDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) GetCronJobDetail(ctx context.Context, namespace, name string) (domainresource.CronJobDetailView, error) {
	var payload struct {
		Data domainresource.CronJobDetailView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/workloads/cronjobs/%s/detail?namespace=%s", url.PathEscape(name), url.QueryEscape(namespace))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.CronJobDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) GetCronJobYAML(ctx context.Context, namespace, name string) (domainresource.ResourceYAMLView, error) {
	var payload struct {
		Data domainresource.ResourceYAMLView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/workloads/cronjobs/%s/yaml?namespace=%s", url.PathEscape(name), url.QueryEscape(namespace))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.ResourceYAMLView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListCRDs(ctx context.Context) ([]domainresource.CRDView, error) {
	var payload struct {
		Items []domainresource.CRDView `json:"items"`
	}
	if err := c.request(ctx, http.MethodGet, "/api/v1/platform/extensions/crds", nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) DeleteCRDDefinition(ctx context.Context, name, expectedUID string) error {
	path := fmt.Sprintf("/api/v1/platform/extensions/crds/%s?expectedUid=%s", url.PathEscape(name), url.QueryEscape(expectedUID))
	return c.request(ctx, http.MethodDelete, path, nil, nil)
}

func (c *Client) ListHelmReleases(ctx context.Context, namespace string) ([]domainresource.HelmReleaseView, error) {
	var payload struct {
		Items []domainresource.HelmReleaseView `json:"items"`
	}
	path := withNamespace("/api/v1/platform/helm/releases", namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetHelmReleaseDetail(ctx context.Context, namespace, name string) (domainresource.HelmReleaseDetailView, error) {
	var payload struct {
		Data domainresource.HelmReleaseDetailView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/helm/releases/%s/detail?namespace=%s", url.PathEscape(name), url.QueryEscape(namespace))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.HelmReleaseDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListHelmReleaseHistory(ctx context.Context, namespace, name string) ([]domainresource.HelmReleaseHistoryView, error) {
	var payload struct {
		Items []domainresource.HelmReleaseHistoryView `json:"items"`
	}
	path := fmt.Sprintf("/api/v1/platform/helm/releases/%s/history?namespace=%s", url.PathEscape(name), url.QueryEscape(namespace))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetHelmReleaseValues(ctx context.Context, namespace, name, revision string) (domainresource.HelmValuesView, error) {
	var payload struct {
		Data domainresource.HelmValuesView `json:"data"`
	}
	values := url.Values{}
	values.Set("namespace", namespace)
	if strings.TrimSpace(revision) != "" {
		values.Set("revision", revision)
	}
	path := fmt.Sprintf("/api/v1/platform/helm/releases/%s/values?%s", url.PathEscape(name), values.Encode())
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.HelmValuesView{}, err
	}
	return payload.Data, nil
}

func (c *Client) GetHelmReleaseManifest(ctx context.Context, namespace, name, revision string) (domainresource.HelmReleaseManifestView, error) {
	var payload struct {
		Data domainresource.HelmReleaseManifestView `json:"data"`
	}
	values := url.Values{}
	values.Set("namespace", namespace)
	if strings.TrimSpace(revision) != "" {
		values.Set("revision", revision)
	}
	path := fmt.Sprintf("/api/v1/platform/helm/releases/%s/manifest?%s", url.PathEscape(name), values.Encode())
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.HelmReleaseManifestView{}, err
	}
	return payload.Data, nil
}

func (c *Client) InstallHelmChart(ctx context.Context, input domainresource.HelmChartInstallInput) (domainresource.HelmChartInstallResult, error) {
	var payload struct {
		Data domainresource.HelmChartInstallResult `json:"data"`
	}
	if err := c.request(ctx, http.MethodPost, "/api/v1/platform/helm/charts/install", input, &payload); err != nil {
		return domainresource.HelmChartInstallResult{}, err
	}
	return payload.Data, nil
}

func (c *Client) UpdateHelmReleaseValues(ctx context.Context, namespace, name, content string, expectedRevision int) (domainresource.HelmValuesView, error) {
	var payload struct {
		Data domainresource.HelmValuesView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/helm/releases/%s/values", url.PathEscape(name))
	if expectedRevision != 0 {
		path += "/conditional"
	}
	path += "?namespace=" + url.QueryEscape(namespace)
	input := helmrelease.ValuesUpdateRequest{Content: content, ExpectedRevision: helmrelease.ValuesExpectedRevision(expectedRevision)}
	if err := c.request(ctx, http.MethodPut, path, input, &payload); err != nil {
		return domainresource.HelmValuesView{}, err
	}
	return payload.Data, nil
}

func helmValuesConditionalPath(path string) bool {
	route, _, _ := strings.Cut(path, "?")
	return strings.HasPrefix(route, "/api/v1/platform/helm/releases/") && strings.HasSuffix(route, "/values/conditional")
}

func (c *Client) DryRunHelmReleaseRollback(ctx context.Context, namespace, name string, input domainresource.HelmReleaseRollbackInput) error {
	var payload struct {
		Data struct {
			Valid bool `json:"valid"`
		} `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/helm/releases/%s/rollback/preflight?namespace=%s", url.PathEscape(name), url.QueryEscape(namespace))
	if err := c.request(ctx, http.MethodPost, path, input, &payload); err != nil {
		if strings.Contains(err.Error(), "status 404") || strings.Contains(err.Error(), "status 405") {
			return fmt.Errorf("%w: agent helm rollback preflight is not published", apperrors.ErrUnsupportedOperation)
		}
		return err
	}
	if !payload.Data.Valid {
		return fmt.Errorf("%w: agent helm rollback preflight did not pass", apperrors.ErrInvalidArgument)
	}
	return nil
}

func (c *Client) RollbackHelmRelease(ctx context.Context, namespace, name string, input domainresource.HelmReleaseRollbackInput) (domainresource.HelmReleaseDetailView, error) {
	var payload struct {
		Data domainresource.HelmReleaseDetailView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/helm/releases/%s/rollback?namespace=%s", url.PathEscape(name), url.QueryEscape(namespace))
	if err := c.request(ctx, http.MethodPost, path, input, &payload); err != nil {
		return domainresource.HelmReleaseDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) DeleteHelmRelease(ctx context.Context, namespace, name string) error {
	path := fmt.Sprintf("/api/v1/platform/helm/releases/%s?namespace=%s", url.PathEscape(name), url.QueryEscape(namespace))
	return c.request(ctx, http.MethodDelete, path, nil, nil)
}

func (c *Client) ListServices(ctx context.Context, namespace string) ([]domainresource.ServiceView, error) {
	var payload struct {
		Items []domainresource.ServiceView `json:"items"`
	}
	path := withNamespace("/api/v1/platform/network/services", namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetServiceDetail(ctx context.Context, namespace, name string) (domainresource.ServiceDetailView, error) {
	var payload struct {
		Data domainresource.ServiceDetailView `json:"data"`
	}
	path := withNamespace(fmt.Sprintf("/api/v1/platform/network/services/%s/detail", url.PathEscape(name)), namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.ServiceDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListIngresses(ctx context.Context, namespace string) ([]domainresource.IngressView, error) {
	var payload struct {
		Items []domainresource.IngressView `json:"items"`
	}
	path := withNamespace("/api/v1/platform/network/ingresses", namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetIngressDetail(ctx context.Context, namespace, name string) (domainresource.IngressDetailView, error) {
	var payload struct {
		Data domainresource.IngressDetailView `json:"data"`
	}
	path := withNamespace(fmt.Sprintf("/api/v1/platform/network/ingresses/%s/detail", url.PathEscape(name)), namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.IngressDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListEndpointSlices(ctx context.Context, namespace string) ([]domainresource.EndpointSliceView, error) {
	var payload struct {
		Items []domainresource.EndpointSliceView `json:"items"`
	}
	path := withNamespace("/api/v1/platform/network/endpointslices", namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetEndpointSliceDetail(ctx context.Context, namespace, name string) (domainresource.EndpointSliceDetailView, error) {
	var payload struct {
		Data domainresource.EndpointSliceDetailView `json:"data"`
	}
	path := withNamespace(fmt.Sprintf("/api/v1/platform/network/endpointslices/%s/detail", url.PathEscape(name)), namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.EndpointSliceDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListNetworkPolicies(ctx context.Context, namespace string) ([]domainresource.NetworkPolicyView, error) {
	var payload struct {
		Items []domainresource.NetworkPolicyView `json:"items"`
	}
	path := withNamespace("/api/v1/platform/network/networkpolicies", namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetNetworkPolicyDetail(ctx context.Context, namespace, name string) (domainresource.NetworkPolicyDetailView, error) {
	var payload struct {
		Data domainresource.NetworkPolicyDetailView `json:"data"`
	}
	path := withNamespace(fmt.Sprintf("/api/v1/platform/network/networkpolicies/%s/detail", url.PathEscape(name)), namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.NetworkPolicyDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListGatewayClasses(ctx context.Context) ([]domainresource.GatewayClassView, error) {
	var payload struct {
		Items []domainresource.GatewayClassView `json:"items"`
	}
	if err := c.request(ctx, http.MethodGet, "/api/v1/platform/network/gatewayclasses", nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetGatewayClassDetail(ctx context.Context, name string) (domainresource.GatewayClassDetailView, error) {
	var payload struct {
		Data domainresource.GatewayClassDetailView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/network/gatewayclasses/%s/detail", url.PathEscape(name))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.GatewayClassDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListGateways(ctx context.Context, namespace string) ([]domainresource.GatewayView, error) {
	var payload struct {
		Items []domainresource.GatewayView `json:"items"`
	}
	path := withNamespace("/api/v1/platform/network/gateways", namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetGatewayDetail(ctx context.Context, namespace, name string) (domainresource.GatewayDetailView, error) {
	var payload struct {
		Data domainresource.GatewayDetailView `json:"data"`
	}
	path := withNamespace(fmt.Sprintf("/api/v1/platform/network/gateways/%s/detail", url.PathEscape(name)), namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.GatewayDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListHTTPRoutes(ctx context.Context, namespace string) ([]domainresource.HTTPRouteView, error) {
	var payload struct {
		Items []domainresource.HTTPRouteView `json:"items"`
	}
	path := withNamespace("/api/v1/platform/network/httproutes", namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetHTTPRouteDetail(ctx context.Context, namespace, name string) (domainresource.HTTPRouteDetailView, error) {
	var payload struct {
		Data domainresource.HTTPRouteDetailView `json:"data"`
	}
	path := withNamespace(fmt.Sprintf("/api/v1/platform/network/httproutes/%s/detail", url.PathEscape(name)), namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.HTTPRouteDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListBackendTLSPolicies(ctx context.Context, namespace string) ([]domainresource.BackendTLSPolicyView, error) {
	var payload struct {
		Items []domainresource.BackendTLSPolicyView `json:"items"`
	}
	path := withNamespace("/api/v1/platform/network/backendtlspolicies", namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetBackendTLSPolicyDetail(ctx context.Context, namespace, name string) (domainresource.BackendTLSPolicyDetailView, error) {
	var payload struct {
		Data domainresource.BackendTLSPolicyDetailView `json:"data"`
	}
	path := withNamespace(fmt.Sprintf("/api/v1/platform/network/backendtlspolicies/%s/detail", url.PathEscape(name)), namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.BackendTLSPolicyDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListGRPCRoutes(ctx context.Context, namespace string) ([]domainresource.GRPCRouteView, error) {
	var payload struct {
		Items []domainresource.GRPCRouteView `json:"items"`
	}
	path := withNamespace("/api/v1/platform/network/grpcroutes", namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetGRPCRouteDetail(ctx context.Context, namespace, name string) (domainresource.GRPCRouteDetailView, error) {
	var payload struct {
		Data domainresource.GRPCRouteDetailView `json:"data"`
	}
	path := withNamespace(fmt.Sprintf("/api/v1/platform/network/grpcroutes/%s/detail", url.PathEscape(name)), namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.GRPCRouteDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListReferenceGrants(ctx context.Context, namespace string) ([]domainresource.ReferenceGrantView, error) {
	var payload struct {
		Items []domainresource.ReferenceGrantView `json:"items"`
	}
	path := withNamespace("/api/v1/platform/network/referencegrants", namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetReferenceGrantDetail(ctx context.Context, namespace, name string) (domainresource.ReferenceGrantDetailView, error) {
	var payload struct {
		Data domainresource.ReferenceGrantDetailView `json:"data"`
	}
	path := withNamespace(fmt.Sprintf("/api/v1/platform/network/referencegrants/%s/detail", url.PathEscape(name)), namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.ReferenceGrantDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListPersistentVolumeClaims(ctx context.Context, namespace string) ([]domainresource.PersistentVolumeClaimView, error) {
	var payload struct {
		Items []domainresource.PersistentVolumeClaimView `json:"items"`
	}
	path := withNamespace("/api/v1/platform/storage/persistentvolumeclaims", namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetPersistentVolumeClaimDetail(ctx context.Context, namespace, name string) (domainresource.PersistentVolumeClaimDetailView, error) {
	var payload struct {
		Data domainresource.PersistentVolumeClaimDetailView `json:"data"`
	}
	path := withNamespace(fmt.Sprintf("/api/v1/platform/storage/persistentvolumeclaims/%s/detail", url.PathEscape(name)), namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.PersistentVolumeClaimDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListPersistentVolumes(ctx context.Context) ([]domainresource.PersistentVolumeView, error) {
	var payload struct {
		Items []domainresource.PersistentVolumeView `json:"items"`
	}
	if err := c.request(ctx, http.MethodGet, "/api/v1/platform/storage/persistentvolumes", nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetPersistentVolumeDetail(ctx context.Context, name string) (domainresource.PersistentVolumeDetailView, error) {
	var payload struct {
		Data domainresource.PersistentVolumeDetailView `json:"data"`
	}
	if err := c.request(ctx, http.MethodGet, fmt.Sprintf("/api/v1/platform/storage/persistentvolumes/%s/detail", url.PathEscape(name)), nil, &payload); err != nil {
		return domainresource.PersistentVolumeDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListStorageClasses(ctx context.Context) ([]domainresource.StorageClassView, error) {
	var payload struct {
		Items []domainresource.StorageClassView `json:"items"`
	}
	if err := c.request(ctx, http.MethodGet, "/api/v1/platform/storage/storageclasses", nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetStorageClassDetail(ctx context.Context, name string) (domainresource.StorageClassDetailView, error) {
	var payload struct {
		Data domainresource.StorageClassDetailView `json:"data"`
	}
	if err := c.request(ctx, http.MethodGet, fmt.Sprintf("/api/v1/platform/storage/storageclasses/%s/detail", url.PathEscape(name)), nil, &payload); err != nil {
		return domainresource.StorageClassDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListIngressClasses(ctx context.Context) ([]domainresource.IngressClassView, error) {
	var payload struct {
		Items []domainresource.IngressClassView `json:"items"`
	}
	if err := c.request(ctx, http.MethodGet, "/api/v1/platform/network/ingressclasses", nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetIngressClassDetail(ctx context.Context, name string) (domainresource.IngressClassDetailView, error) {
	var payload struct {
		Data domainresource.IngressClassDetailView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/network/ingressclasses/%s/detail", url.PathEscape(name))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.IngressClassDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListPriorityClasses(ctx context.Context) ([]domainresource.PriorityClassView, error) {
	var payload struct {
		Items []domainresource.PriorityClassView `json:"items"`
	}
	if err := c.request(ctx, http.MethodGet, "/api/v1/platform/configuration/priorityclasses", nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) ListRuntimeClasses(ctx context.Context) ([]domainresource.RuntimeClassView, error) {
	var payload struct {
		Items []domainresource.RuntimeClassView `json:"items"`
	}
	if err := c.request(ctx, http.MethodGet, "/api/v1/platform/configuration/runtimeclasses", nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) ListClusterRoles(ctx context.Context) ([]domainresource.ClusterRoleView, error) {
	var payload struct {
		Items []domainresource.ClusterRoleView `json:"items"`
	}
	if err := c.request(ctx, http.MethodGet, "/api/v1/platform/access-control/clusterroles", nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetClusterRoleDetail(ctx context.Context, name string) (domainresource.ClusterRoleDetailView, error) {
	var payload struct {
		Data domainresource.ClusterRoleDetailView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/access-control/clusterroles/%s/detail", url.PathEscape(name))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.ClusterRoleDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListClusterRoleBindings(ctx context.Context) ([]domainresource.ClusterRoleBindingView, error) {
	var payload struct {
		Items []domainresource.ClusterRoleBindingView `json:"items"`
	}
	if err := c.request(ctx, http.MethodGet, "/api/v1/platform/access-control/clusterrolebindings", nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) ListClusterRoleBindingsForServiceAccount(ctx context.Context, namespace, name string) ([]domainresource.ClusterRoleBindingView, error) {
	var payload struct {
		Items []domainresource.ClusterRoleBindingView `json:"items"`
	}
	values := url.Values{}
	values.Set("subjectKind", "ServiceAccount")
	values.Set("subjectName", name)
	values.Set("subjectNamespace", namespace)
	path := "/api/v1/platform/access-control/clusterrolebindings?" + values.Encode()
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetClusterRoleBindingDetail(ctx context.Context, name string) (domainresource.ClusterRoleBindingDetailView, error) {
	var payload struct {
		Data domainresource.ClusterRoleBindingDetailView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/access-control/clusterrolebindings/%s/detail", url.PathEscape(name))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.ClusterRoleBindingDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListMutatingWebhookConfigurations(ctx context.Context) ([]domainresource.MutatingWebhookConfigurationView, error) {
	var payload struct {
		Items []domainresource.MutatingWebhookConfigurationView `json:"items"`
	}
	if err := c.request(ctx, http.MethodGet, "/api/v1/platform/configuration/mutatingwebhookconfigurations", nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetMutatingWebhookConfigurationDetail(ctx context.Context, name string) (domainresource.AdmissionWebhookConfigurationDetailView, error) {
	var payload struct {
		Data domainresource.AdmissionWebhookConfigurationDetailView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/configuration/mutatingwebhookconfigurations/%s/detail", url.PathEscape(name))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.AdmissionWebhookConfigurationDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListValidatingWebhookConfigurations(ctx context.Context) ([]domainresource.ValidatingWebhookConfigurationView, error) {
	var payload struct {
		Items []domainresource.ValidatingWebhookConfigurationView `json:"items"`
	}
	if err := c.request(ctx, http.MethodGet, "/api/v1/platform/configuration/validatingwebhookconfigurations", nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetValidatingWebhookConfigurationDetail(ctx context.Context, name string) (domainresource.AdmissionWebhookConfigurationDetailView, error) {
	var payload struct {
		Data domainresource.AdmissionWebhookConfigurationDetailView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/configuration/validatingwebhookconfigurations/%s/detail", url.PathEscape(name))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.AdmissionWebhookConfigurationDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListResourceQuotas(ctx context.Context, namespace string) ([]domainresource.ResourceQuotaView, error) {
	var payload struct {
		Items []domainresource.ResourceQuotaView `json:"items"`
	}
	values := url.Values{}
	if strings.TrimSpace(namespace) != "" {
		values.Set("namespace", namespace)
	}
	path := "/api/v1/platform/configuration/resourcequotas"
	if encoded := values.Encode(); encoded != "" {
		path = path + "?" + encoded
	}
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetResourceQuotaDetail(ctx context.Context, namespace, name string) (domainresource.ResourceQuotaDetailView, error) {
	var payload struct {
		Data domainresource.ResourceQuotaDetailView `json:"data"`
	}
	path := withNamespace(fmt.Sprintf("/api/v1/platform/configuration/resourcequotas/%s/detail", url.PathEscape(name)), namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.ResourceQuotaDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListLimitRanges(ctx context.Context, namespace string) ([]domainresource.LimitRangeView, error) {
	var payload struct {
		Items []domainresource.LimitRangeView `json:"items"`
	}
	values := url.Values{}
	if strings.TrimSpace(namespace) != "" {
		values.Set("namespace", namespace)
	}
	path := "/api/v1/platform/configuration/limitranges"
	if encoded := values.Encode(); encoded != "" {
		path = path + "?" + encoded
	}
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetLimitRangeDetail(ctx context.Context, namespace, name string) (domainresource.LimitRangeDetailView, error) {
	var payload struct {
		Data domainresource.LimitRangeDetailView `json:"data"`
	}
	path := withNamespace(fmt.Sprintf("/api/v1/platform/configuration/limitranges/%s/detail", url.PathEscape(name)), namespace)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.LimitRangeDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListLeases(ctx context.Context, namespace string) ([]domainresource.LeaseView, error) {
	var payload struct {
		Items []domainresource.LeaseView `json:"items"`
	}
	values := url.Values{}
	if strings.TrimSpace(namespace) != "" {
		values.Set("namespace", namespace)
	}
	path := "/api/v1/platform/configuration/leases"
	if encoded := values.Encode(); encoded != "" {
		path = path + "?" + encoded
	}
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) ListReplicationControllers(ctx context.Context, namespace string) ([]domainresource.ReplicationControllerView, error) {
	var payload struct {
		Items []domainresource.ReplicationControllerView `json:"items"`
	}
	values := url.Values{}
	if strings.TrimSpace(namespace) != "" {
		values.Set("namespace", namespace)
	}
	path := "/api/v1/platform/workloads/replicationcontrollers"
	if encoded := values.Encode(); encoded != "" {
		path = path + "?" + encoded
	}
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetReplicationControllerDetail(ctx context.Context, namespace, name string) (domainresource.ReplicationControllerDetailView, error) {
	var payload struct {
		Data domainresource.ReplicationControllerDetailView `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/workloads/replicationcontrollers/%s/detail?namespace=%s", url.PathEscape(name), url.QueryEscape(namespace))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.ReplicationControllerDetailView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ListClusterEvents(ctx context.Context, namespace string, limit int) ([]domainresource.ClusterEventView, error) {
	var payload struct {
		Items []domainresource.ClusterEventView `json:"items"`
	}
	values := url.Values{}
	if namespace != "" {
		values.Set("namespace", namespace)
	}
	if limit > 0 {
		values.Set("limit", fmt.Sprintf("%d", limit))
	}
	path := "/api/v1/platform/events"
	if encoded := values.Encode(); encoded != "" {
		path = path + "?" + encoded
	}
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) GetResourceYAML(ctx context.Context, namespace, kind, name string) (domainresource.ResourceYAMLView, error) {
	var payload struct {
		Data domainresource.ResourceYAMLView `json:"data"`
	}
	values := url.Values{}
	values.Set("kind", kind)
	values.Set("name", name)
	if strings.TrimSpace(namespace) != "" {
		values.Set("namespace", namespace)
	}
	path := "/api/v1/platform/resources/yaml"
	if encoded := values.Encode(); encoded != "" {
		path += "?" + encoded
	}
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.ResourceYAMLView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ApplyResourceYAML(ctx context.Context, namespace, kind, name, content string) (domainresource.ResourceYAMLView, error) {
	var payload struct {
		Data domainresource.ResourceYAMLView `json:"data"`
	}
	err := c.request(ctx, http.MethodPut, "/api/v1/platform/ownership-v2/resources/yaml", resourceYAMLRequest{
		Namespace: namespace,
		Kind:      kind,
		Name:      name,
		Content:   content,
	}, &payload)
	if err != nil {
		return domainresource.ResourceYAMLView{}, err
	}
	return payload.Data, nil
}

func (c *Client) DryRunResourceYAML(ctx context.Context, namespace, kind, name, content string) (domainresource.ResourceUpdateAnalysis, error) {
	var payload struct {
		Data struct {
			Valid    bool                                  `json:"valid"`
			Analysis domainresource.ResourceUpdateAnalysis `json:"analysis"`
		} `json:"data"`
	}
	err := c.request(ctx, http.MethodPost, "/api/v1/platform/ownership-v2/resources/yaml/preflight", resourceYAMLRequest{
		Namespace: namespace,
		Kind:      kind,
		Name:      name,
		Content:   content,
	}, &payload)
	if err != nil {
		if strings.Contains(err.Error(), "status 404") || strings.Contains(err.Error(), "status 405") {
			return domainresource.ResourceUpdateAnalysis{}, fmt.Errorf("%w: agent resource update preflight is not published", apperrors.ErrUnsupportedOperation)
		}
		return domainresource.ResourceUpdateAnalysis{}, err
	}
	if !payload.Data.Valid {
		return domainresource.ResourceUpdateAnalysis{}, fmt.Errorf("%w: agent resource update preflight did not pass", apperrors.ErrInvalidArgument)
	}
	return payload.Data.Analysis, nil
}

func (c *Client) GetResourceGraph(ctx context.Context, namespace, kind, name string) (domainresource.ResourceGraph, error) {
	if probe := resourceGraphCapabilityPath(kind); probe != "" {
		if err := c.request(ctx, http.MethodHead, probe, nil, nil); err != nil {
			return domainresource.ResourceGraph{}, err
		}
	}
	var payload struct {
		Data domainresource.ResourceGraph `json:"data"`
	}
	path := fmt.Sprintf("%s?namespace=%s&kind=%s&name=%s", resourceGraphPath, url.QueryEscape(namespace), url.QueryEscape(kind), url.QueryEscape(name))
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.ResourceGraph{}, err
	}
	return payload.Data, nil
}

func (c *Client) GetSecurityPosture(ctx context.Context, namespace string, limit int) (domainresource.SecurityPosture, error) {
	var payload struct {
		Data domainresource.SecurityPosture `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/platform/security/posture?namespace=%s&limit=%d", url.QueryEscape(namespace), limit)
	if err := c.request(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return domainresource.SecurityPosture{}, err
	}
	return payload.Data, nil
}

func (c *Client) SubscribeResourceEvents(ctx context.Context, namespace string, kinds []string) (<-chan domainresource.ResourceStreamEvent, func(), error) {
	path := fmt.Sprintf("/api/v1/platform/resources/stream?namespace=%s&kinds=%s", url.QueryEscape(namespace), url.QueryEscape(strings.Join(kinds, ",")))
	streamCtx, cancel := context.WithCancel(ctx)
	stream, err := c.openStream(streamCtx, http.MethodGet, path, nil)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	events := make(chan domainresource.ResourceStreamEvent, 64)
	go func() {
		defer close(events)
		defer func() { _ = stream.Close() }()
		decoder := json.NewDecoder(stream)
		for {
			var event domainresource.ResourceStreamEvent
			if err := decoder.Decode(&event); err != nil {
				return
			}
			select {
			case events <- event:
			case <-streamCtx.Done():
				return
			}
		}
	}()
	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			cancel()
			_ = stream.Close()
		})
	}
	return events, unsubscribe, nil
}

func (c *Client) DeleteResource(ctx context.Context, namespace, kind, name string) error {
	return c.request(ctx, http.MethodDelete, "/api/v1/platform/ownership-v2/resources", deleteResourceRequest{
		Namespace: namespace,
		Kind:      kind,
		Name:      name,
	}, nil)
}

func (c *Client) ListCustomResources(ctx context.Context, definition domainresource.CRDResourceDefinition, namespace string) ([]domainresource.CustomResourceView, error) {
	var payload struct {
		Items []domainresource.CustomResourceView `json:"items"`
	}
	err := c.request(ctx, http.MethodPost, "/api/v1/platform/extensions/custom-resources/list", customResourceListRequest{
		Definition: definition,
		Namespace:  namespace,
	}, &payload)
	if err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) CreateCustomResourceYAML(ctx context.Context, definition domainresource.CRDResourceDefinition, namespace, content string) (domainresource.ResourceYAMLView, error) {
	var payload struct {
		Data domainresource.ResourceYAMLView `json:"data"`
	}
	err := c.request(ctx, http.MethodPost, "/api/v1/platform/ownership-v2/extensions/custom-resources", customResourceYAMLRequest{
		Definition: definition,
		Namespace:  namespace,
		Content:    content,
	}, &payload)
	if err != nil {
		return domainresource.ResourceYAMLView{}, err
	}
	return payload.Data, nil
}

func (c *Client) GetCustomResourceYAML(ctx context.Context, definition domainresource.CRDResourceDefinition, namespace, name string) (domainresource.ResourceYAMLView, error) {
	var payload struct {
		Data domainresource.ResourceYAMLView `json:"data"`
	}
	err := c.request(ctx, http.MethodPost, "/api/v1/platform/extensions/custom-resources/yaml", customResourceYAMLRequest{
		Definition: definition,
		Namespace:  namespace,
		Name:       name,
	}, &payload)
	if err != nil {
		return domainresource.ResourceYAMLView{}, err
	}
	return payload.Data, nil
}

func (c *Client) ApplyCustomResourceYAML(ctx context.Context, definition domainresource.CRDResourceDefinition, namespace, name, content string) (domainresource.ResourceYAMLView, error) {
	var payload struct {
		Data domainresource.ResourceYAMLView `json:"data"`
	}
	err := c.request(ctx, http.MethodPut, "/api/v1/platform/ownership-v2/extensions/custom-resources/yaml", customResourceYAMLRequest{
		Definition: definition,
		Namespace:  namespace,
		Name:       name,
		Content:    content,
	}, &payload)
	if err != nil {
		return domainresource.ResourceYAMLView{}, err
	}
	return payload.Data, nil
}

func (c *Client) DeleteCustomResource(ctx context.Context, definition domainresource.CRDResourceDefinition, namespace, name, expectedUID string) error {
	return c.request(ctx, http.MethodPost, "/api/v1/platform/ownership-v2/extensions/custom-resources/delete-observed", customResourceYAMLRequest{
		ExpectedUID: expectedUID,
		Definition:  definition,
		Namespace:   namespace,
		Name:        name,
	}, nil)
}

func (c *Client) ListPortForwards(ctx context.Context) ([]domainresource.PortForwardSessionView, error) {
	var payload struct {
		Items []domainresource.PortForwardSessionView `json:"items"`
	}
	if err := c.request(ctx, http.MethodGet, "/api/v1/platform/network/port-forwards", nil, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *Client) RegisterPortForward(ctx context.Context, input domainresource.PortForwardRegisterInput) (domainresource.PortForwardSessionView, error) {
	var payload struct {
		Data domainresource.PortForwardSessionView `json:"data"`
	}
	if err := c.request(ctx, http.MethodPost, "/api/v1/platform/network/port-forwards", input, &payload); err != nil {
		return domainresource.PortForwardSessionView{}, err
	}
	return payload.Data, nil
}

func (c *Client) StopPortForward(ctx context.Context, sessionID string) error {
	path := fmt.Sprintf("/api/v1/platform/network/port-forwards/%s", url.PathEscape(strings.TrimSpace(sessionID)))
	return c.request(ctx, http.MethodDelete, path, nil, nil)
}

func (c *Client) StreamPortForward(ctx context.Context, sessionID string, local net.Conn) error {
	path := fmt.Sprintf("/api/v1/platform/network/port-forwards/%s/tunnel", url.PathEscape(strings.TrimSpace(sessionID)))
	endpoint, err := c.websocketEndpoint(path)
	if err != nil {
		return err
	}
	headers := http.Header{}
	if c.token != "" {
		headers.Set("Authorization", "Bearer "+c.token)
	}
	conn, resp, err := c.wsDialer.DialContext(ctx, endpoint, headers)
	if resp != nil {
		defer func() { _ = resp.Body.Close() }()
	}
	if err != nil {
		if resp != nil {
			return fmt.Errorf("agent port-forward tunnel failed with status %d", resp.StatusCode)
		}
		return fmt.Errorf("connect agent port-forward tunnel: %w", err)
	}
	defer func() { _ = conn.Close() }()
	return bridgeAgentPortForwardTunnel(ctx, conn, local)
}

func bridgeAgentPortForwardTunnel(ctx context.Context, ws *websocket.Conn, local net.Conn) error {
	errCh := make(chan error, 2)
	go func() {
		errCh <- copyAgentPortForwardWebSocketToTCP(ctx, ws, local)
	}()
	go func() {
		errCh <- copyAgentPortForwardTCPToWebSocket(ctx, ws, local)
	}()

	select {
	case err := <-errCh:
		_ = local.Close()
		_ = ws.Close()
		if agentPortForwardTunnelClosed(err) {
			return nil
		}
		return err
	case <-ctx.Done():
		_ = local.Close()
		_ = ws.Close()
		return ctx.Err()
	}
}

func copyAgentPortForwardWebSocketToTCP(ctx context.Context, ws *websocket.Conn, local net.Conn) error {
	for {
		messageType, payload, err := ws.ReadMessage()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		if messageType != websocket.BinaryMessage && messageType != websocket.TextMessage {
			continue
		}
		if len(payload) == 0 {
			continue
		}
		if _, err := local.Write(payload); err != nil {
			return err
		}
	}
}

func copyAgentPortForwardTCPToWebSocket(ctx context.Context, ws *websocket.Conn, local net.Conn) error {
	buffer := make([]byte, 32*1024)
	for {
		n, err := local.Read(buffer)
		if n > 0 {
			if writeErr := ws.WriteMessage(websocket.BinaryMessage, buffer[:n]); writeErr != nil {
				return writeErr
			}
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
	}
}

func agentPortForwardTunnelClosed(err error) bool {
	if err == nil {
		return true
	}
	if errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) {
		return true
	}
	return websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) ||
		errors.Is(err, websocket.ErrCloseSent)
}

func (c *Client) RestartDeployment(ctx context.Context, namespace, name string) error {
	return c.request(ctx, http.MethodPost, "/api/v1/platform/ownership-v2/actions/deployments/restart", restartDeploymentRequest{Namespace: namespace, Name: name}, nil)
}

func (c *Client) ScaleDeployment(ctx context.Context, namespace, name string, replicas int32) error {
	return c.request(ctx, http.MethodPost, "/api/v1/platform/ownership-v2/actions/deployments/scale", scaleDeploymentRequest{Namespace: namespace, Name: name, Replicas: replicas}, nil)
}

func (c *Client) RestartStatefulSet(ctx context.Context, namespace, name string) error {
	return c.request(ctx, http.MethodPost, "/api/v1/platform/ownership-v2/actions/statefulsets/restart", restartStatefulSetRequest{Namespace: namespace, Name: name}, nil)
}

func (c *Client) ScaleStatefulSet(ctx context.Context, namespace, name string, replicas int32) error {
	return c.request(ctx, http.MethodPost, "/api/v1/platform/ownership-v2/actions/statefulsets/scale", scaleStatefulSetRequest{Namespace: namespace, Name: name, Replicas: replicas}, nil)
}

func (c *Client) RestartDaemonSet(ctx context.Context, namespace, name string) error {
	return c.request(ctx, http.MethodPost, "/api/v1/platform/ownership-v2/actions/daemonsets/restart", restartDaemonSetRequest{Namespace: namespace, Name: name}, nil)
}

func (c *Client) UpdateDeploymentImage(ctx context.Context, namespace, name, containerName, image string) (string, string, error) {
	var payload struct {
		Data struct {
			ContainerName string `json:"containerName"`
			PreviousImage string `json:"previousImage"`
		} `json:"data"`
	}
	err := c.request(ctx, http.MethodPost, "/api/v1/platform/ownership-v2/actions/deployments/image", updateDeploymentImageRequest{
		Namespace:           namespace,
		Name:                name,
		ContainerName:       containerName,
		Image:               image,
		ExpectedResourceUID: domainrelease.ExpectedResourceUID(ctx),
	}, &payload)
	if err != nil {
		return "", "", err
	}
	return payload.Data.ContainerName, payload.Data.PreviousImage, nil
}

func (c *Client) CancelRuntimeExecutionTask(ctx context.Context, taskID, reason string) error {
	return c.request(ctx, http.MethodPost, fmt.Sprintf("/api/v1/runtime/execution-tasks/%s/cancel", url.PathEscape(strings.TrimSpace(taskID))), cancelRuntimeTaskRequest{
		Reason: strings.TrimSpace(reason),
	}, nil)
}

func (c *Client) request(ctx context.Context, method, path string, body any, out any) error {
	var payload []byte
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("marshal agent request: %w", err)
		}
		payload = encoded
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("build agent request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	httpClient := c.httpClient
	observedMutation := path == observedWorkloadDeletePath || strings.HasPrefix(path, observedResourceYAMLPath) || helmValuesConditionalPath(path) || path == contractresource.TLSCertificateRetryAgentPath
	if resourceGraphNoRedirect(method, path) || observedMutation || isUIDBoundPodSessionPath(path) || strings.HasPrefix(path, tlsLifecyclePath+"/") {
		probeClient := *httpClient
		probeClient.CheckRedirect = func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
		httpClient = &probeClient
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("execute agent request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if err := agentRequestError(path, resp, observedMutation); err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	responseLimit := maxAgentJSONResponseBytes
	if path == customGraphObjectPath {
		responseLimit = customGraphObjectEnvelopeLimit
	}
	response, err := io.ReadAll(io.LimitReader(resp.Body, int64(responseLimit)+1))
	if err != nil {
		return fmt.Errorf("read agent response: %w", err)
	}
	if len(response) > responseLimit {
		return fmt.Errorf("agent response exceeds %d byte limit", responseLimit)
	}
	if err := json.Unmarshal(response, out); err != nil {
		return fmt.Errorf("decode agent response: %w", err)
	}
	return nil
}

func agentRequestError(path string, resp *http.Response, observedMutation bool) error {
	if path == contractresource.TLSCertificateRetryAgentPath && resp.StatusCode >= http.StatusInternalServerError && resp.Header.Get("X-Soha-TLS-Retry-Outcome") == "failed" {
		return fmt.Errorf("%w: Agent Certificate status request failed", apperrors.ErrClusterUnready)
	}
	if observedMutation && resp.StatusCode >= http.StatusMultipleChoices && resp.StatusCode < http.StatusBadRequest {
		return fmt.Errorf("%w: Agent redirected a guarded mutation request", apperrors.ErrUnsupportedOperation)
	}
	if path == observedWorkloadDeletePath {
		if err := observedWorkloadDeleteResponseError(resp); err != nil {
			return err
		}
	}
	if err := resourceGraphRequestError(path, resp); err != nil {
		return err
	}
	return agentResponseError(path, resp)
}

func agentResponseError(path string, resp *http.Response) error {
	if isUIDBoundPodSessionPath(path) {
		if err := uidBoundPodSessionResponseError(resp); err != nil {
			return err
		}
	}
	if helmValuesConditionalPath(path) && (resp.StatusCode == http.StatusMethodNotAllowed ||
		(resp.StatusCode == http.StatusNotFound && !strings.Contains(resp.Header.Get("Content-Type"), "application/json"))) {
		return fmt.Errorf("%w: upgrade the Agent to support conditional Helm values updates", apperrors.ErrUnsupportedOperation)
	}
	if controllerHistoryRouteUnavailable(path, resp) {
		return fmt.Errorf("%w: upgrade the Agent to support ControllerRevision history", apperrors.ErrUnsupportedOperation)
	}
	if err := unsupportedAgentProtocol(path, resp); err != nil {
		return err
	}
	if err := nodeDrainResponseError(path, resp); err != nil {
		return err
	}

	switch resp.StatusCode {
	case http.StatusBadRequest:
		return fmt.Errorf("%w: Agent rejected invalid input or an immutable resource", apperrors.ErrInvalidArgument)
	case http.StatusUnauthorized:
		return fmt.Errorf("%w: Agent authentication failed", apperrors.ErrUnauthorized)
	case http.StatusForbidden:
		return fmt.Errorf("%w: Agent action policy or Kubernetes RBAC denied this operation", apperrors.ErrAccessDenied)
	case http.StatusNotFound:
		return fmt.Errorf("%w: Agent resource not found", apperrors.ErrNotFound)
	}
	if resp.StatusCode == http.StatusConflict {
		return fmt.Errorf("%w: agent resource state conflicts with this operation", apperrors.ErrConflict)
	}
	if resp.StatusCode >= http.StatusBadRequest {
		return fmt.Errorf("agent request failed with status %d", resp.StatusCode)
	}
	return nil
}

func unsupportedAgentProtocol(path string, resp *http.Response) error {
	if resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusMethodNotAllowed {
		return nil
	}
	if strings.HasPrefix(path, resourcePresencePath+"?") {
		return fmt.Errorf("%w: Agent versioned resource presence is unavailable", apperrors.ErrUnsupportedOperation)
	}
	if strings.Contains(resp.Header.Get("Content-Type"), "application/json") {
		return nil
	}
	var feature string
	switch {
	case strings.HasPrefix(path, podExecutionPath+"/"):
		feature = "the bounded Pod argv protocol"
	case strings.HasPrefix(path, "/api/v1/platform/preconditions-v1/"):
		feature = "UID/resourceVersion preconditions"
	case strings.HasPrefix(path, "/api/v1/platform/ownership-v2/"), strings.HasSuffix(path, "/custom-resources/access"), strings.HasSuffix(path, "/metrics/prometheus/query"):
		feature = "ownership-protected resource mutations"
	default:
		return nil
	}
	return fmt.Errorf("%w: upgrade the Agent to support %s", apperrors.ErrUnsupportedOperation, feature)
}

func nodeDrainResponseError(path string, resp *http.Response) error {
	if !strings.HasPrefix(path, basicMutationPath+"/infrastructure/nodes/") || !strings.HasSuffix(path, "/drain") || resp.StatusCode != http.StatusConflict {
		return nil
	}
	var envelope struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8193))
	if err == nil && len(body) <= 8192 && json.Unmarshal(body, &envelope) == nil && contractresource.IsNodeDrainErrorCode(envelope.Error.Code) {
		return &contractresource.NodeDrainError{Code: envelope.Error.Code}
	}
	return nil
}

func (c *Client) openStream(ctx context.Context, method, path string, body any) (io.ReadCloser, error) {
	var payload []byte
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("marshal agent stream request: %w", err)
		}
		payload = encoded
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("build agent stream request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	streamClient := *c.httpClient
	streamClient.Timeout = 0
	guardedSession := isUIDBoundPodSessionPath(path)
	if guardedSession {
		streamClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	resp, err := streamClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("execute agent stream request: %w", err)
	}
	if guardedSession {
		if err := agentResponseError(path, resp); err != nil {
			_ = resp.Body.Close()
			return nil, err
		}
	}
	if resp.StatusCode >= http.StatusBadRequest {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("agent stream request failed with status %d", resp.StatusCode)
	}
	return resp.Body, nil
}

func (c *Client) websocketEndpoint(path string) (string, error) {
	endpoint, err := url.Parse(c.baseURL + path)
	if err != nil {
		return "", fmt.Errorf("build agent websocket endpoint: %w", err)
	}
	switch endpoint.Scheme {
	case "http":
		endpoint.Scheme = "ws"
	case "https":
		endpoint.Scheme = "wss"
	default:
		return "", fmt.Errorf("unsupported agent websocket scheme %q", endpoint.Scheme)
	}
	return endpoint.String(), nil
}

func withNamespace(path, namespace string) string {
	if strings.TrimSpace(namespace) == "" {
		return path
	}
	return fmt.Sprintf("%s?namespace=%s", path, url.QueryEscape(namespace))
}

func (c *Client) CustomResourceActions(ctx context.Context, definition domainresource.CRDResourceDefinition, namespace, name string) ([]string, error) {
	var payload struct {
		Data contractresource.CustomResourceAccess `json:"data"`
	}
	err := c.request(ctx, http.MethodPost, "/api/v1/platform/extensions/custom-resources/access", contractresource.CustomResourceAccessRequest{Definition: definition, Namespace: namespace, Name: name}, &payload)
	return payload.Data.AllowedActions, err
}
func (c *Client) QueryPrometheus(ctx context.Context, query contractresource.PrometheusQuery) (json.RawMessage, error) {
	var payload struct {
		Data json.RawMessage `json:"data"`
	}
	err := c.request(ctx, http.MethodPost, "/api/v1/platform/metrics/prometheus/query", query, &payload)
	return payload.Data, err
}
