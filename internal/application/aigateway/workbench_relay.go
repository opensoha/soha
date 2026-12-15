package aigateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/google/uuid"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaigateway "github.com/opensoha/soha/internal/domain/aigateway"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	workbenchRelaySource    = "ai-workbench"
	workbenchRelayTokenKind = "internal_workbench"
)

var ErrWorkbenchRelayStreamStopped = errors.New("workbench relay stream stopped")

type WorkbenchRelayMessage struct {
	Role       string
	Content    string
	Images     []string
	ToolCallID string
	ToolCalls  []WorkbenchToolCall
}

type WorkbenchRelayRequest struct {
	MaxOutputTokens int
	SingleAttempt   bool
	Tools           []WorkbenchTool
	ReasoningEffort string
	PublicModel     string
	RouteID         string
	Endpoint        string
	Messages        []WorkbenchRelayMessage
	SessionID       string
	AgentRunID      string
	AnalysisID      string
	Mode            string
	Metadata        map[string]any
}

type WorkbenchRelayResponse struct {
	ContextWindowTokens int64
	ToolCalls           []WorkbenchToolCall
	Usage               map[string]float64
	UsageEstimated      bool
	Content             string
	PublicModel         string
	RouteID             string
	UpstreamID          string
	ProviderKind        string
	Endpoint            string
	Status              int
	RequestID           string
}

type WorkbenchRelayStreamDelta struct {
	ContentDelta string
}

func (s *Service) InvokeWorkbenchModel(ctx context.Context, principal domainidentity.Principal, input WorkbenchRelayRequest) (WorkbenchRelayResponse, error) {
	if s == nil {
		return WorkbenchRelayResponse{}, fmt.Errorf("%w: AI Gateway service is not configured", apperrors.ErrInvalidArgument)
	}
	if !s.currentRelayConfig().Enabled {
		return WorkbenchRelayResponse{}, fmt.Errorf("%w: AI Gateway LLM relay is disabled", apperrors.ErrNotFound)
	}
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermObserveAIChatUse); err != nil {
		return WorkbenchRelayResponse{}, err
	}
	publicModel, routeID, err := s.resolveWorkbenchRelayModel(ctx, input)
	if err != nil {
		return WorkbenchRelayResponse{}, err
	}
	endpoint := normalizeWorkbenchRelayEndpoint(input.Endpoint)
	providerKind, selections, err := s.workbenchRelaySelections(ctx, principal, publicModel, routeID, endpoint)
	if err != nil {
		return WorkbenchRelayResponse{}, err
	}
	efforts := workbenchReasoningEfforts(endpoint, selections)
	if input.ReasoningEffort != "" && input.ReasoningEffort != "auto" && !slices.Contains(efforts, input.ReasoningEffort) {
		return WorkbenchRelayResponse{}, fmt.Errorf("%w: reasoning effort is not supported by this model route", apperrors.ErrInvalidArgument)
	}
	body, err := workbenchRelayModelBody(endpoint, publicModel, input, false, len(efforts) > 0)
	if err != nil {
		return WorkbenchRelayResponse{}, err
	}
	accessCtx := workbenchRelayAccessContext(principal, input)
	req := LLMRelayHTTPRequest{
		ProviderKind: providerKind,
		Endpoint:     endpoint,
		Method:       http.MethodPost,
		Headers:      http.Header{"Content-Type": []string{"application/json"}, relayHeaderRouteTrace: []string{"true"}},
		Body:         body,
		RequestID:    workbenchRelayRequestID(accessCtx.Metadata),
		UserAgent:    "opensoha-ai-workbench",
	}
	writer := &workbenchRelayResponseWriter{header: http.Header{}}
	receipt, err := s.proxyRelayRequestWithFallback(ctx, principal, accessCtx, req, selections, publicModel, false, writer)
	if err != nil {
		return WorkbenchRelayResponse{}, err
	}
	if err := receipt.requireSuccess(ctx); err != nil {
		return WorkbenchRelayResponse{}, err
	}
	status := writer.status
	if status == 0 {
		status = http.StatusOK
	}
	if status >= http.StatusBadRequest {
		return WorkbenchRelayResponse{}, fmt.Errorf("%w: workbench relay returned status %d", apperrors.ErrClusterUnready, status)
	}
	content, calls, err := workbenchRelayModelOutput(endpoint, writer.body.Bytes())
	if err != nil {
		return WorkbenchRelayResponse{}, err
	}
	usage, estimated := workbenchAccountedUsage(req, writer.body.Bytes(), workbenchReportedUsage(writer.body.Bytes()))
	resolved := receipt.Selection
	return WorkbenchRelayResponse{
		ContextWindowTokens: workbenchContextWindow(resolved.route.Metadata),
		ToolCalls:           calls,
		Content:             content,
		Usage:               usage,
		UsageEstimated:      estimated,
		PublicModel:         publicModel,
		RouteID:             resolved.route.ID,
		UpstreamID:          resolved.upstream.ID,
		ProviderKind:        resolved.upstreamProviderKind(),
		Endpoint:            endpoint,
		Status:              status,
		RequestID:           req.RequestID,
	}, nil
}

func (s *Service) InvokeWorkbenchModelStream(ctx context.Context, principal domainidentity.Principal, input WorkbenchRelayRequest, onDelta func(WorkbenchRelayStreamDelta) bool) (WorkbenchRelayResponse, error) {
	if s == nil {
		return WorkbenchRelayResponse{}, fmt.Errorf("%w: AI Gateway service is not configured", apperrors.ErrInvalidArgument)
	}
	if !s.currentRelayConfig().Enabled {
		return WorkbenchRelayResponse{}, fmt.Errorf("%w: AI Gateway LLM relay is disabled", apperrors.ErrNotFound)
	}
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermObserveAIChatUse); err != nil {
		return WorkbenchRelayResponse{}, err
	}
	publicModel, routeID, err := s.resolveWorkbenchRelayModel(ctx, input)
	if err != nil {
		return WorkbenchRelayResponse{}, err
	}
	endpoint := normalizeWorkbenchRelayEndpoint(input.Endpoint)
	providerKind, selections, err := s.workbenchRelaySelections(ctx, principal, publicModel, routeID, endpoint)
	if err != nil {
		return WorkbenchRelayResponse{}, err
	}
	if input.SingleAttempt && len(selections) > 1 {
		selections = selections[:1]
	}
	efforts := workbenchReasoningEfforts(endpoint, selections)
	if input.ReasoningEffort != "" && input.ReasoningEffort != "auto" && !slices.Contains(efforts, input.ReasoningEffort) {
		return WorkbenchRelayResponse{}, fmt.Errorf("%w: reasoning effort is not supported by this model route", apperrors.ErrInvalidArgument)
	}
	body, err := workbenchRelayModelBody(endpoint, publicModel, input, true, len(efforts) > 0)
	if err != nil {
		return WorkbenchRelayResponse{}, err
	}
	accessCtx := workbenchRelayAccessContext(principal, input)
	req := LLMRelayHTTPRequest{
		ProviderKind: providerKind,
		Endpoint:     endpoint,
		Method:       http.MethodPost,
		Headers:      http.Header{"Accept": []string{"text/event-stream"}, "Content-Type": []string{"application/json"}, relayHeaderRouteTrace: []string{"true"}},
		Body:         body,
		RequestID:    workbenchRelayRequestID(accessCtx.Metadata),
		UserAgent:    "opensoha-ai-workbench",
	}
	writer := newWorkbenchRelayStreamWriter(onDelta)
	receipt, err := s.proxyRelayRequestWithFallback(ctx, principal, accessCtx, req, selections, publicModel, true, writer)
	if err != nil {
		return WorkbenchRelayResponse{}, err
	}
	if writer.stopped {
		return WorkbenchRelayResponse{}, ErrWorkbenchRelayStreamStopped
	}
	if err := receipt.requireSuccess(ctx); err != nil {
		return WorkbenchRelayResponse{}, err
	}
	status := writer.status
	if status == 0 {
		status = http.StatusOK
	}
	if status >= http.StatusBadRequest {
		return WorkbenchRelayResponse{}, fmt.Errorf("%w: workbench relay returned status %d", apperrors.ErrClusterUnready, status)
	}
	usage, estimated := workbenchAccountedUsage(req, writer.body.Bytes(), writer.usage)
	resolved := receipt.Selection
	return WorkbenchRelayResponse{
		ContextWindowTokens: workbenchContextWindow(resolved.route.Metadata),
		ToolCalls:           writer.calls,
		Usage:               usage,
		UsageEstimated:      estimated,
		Content:             strings.TrimSpace(writer.content.String()),
		PublicModel:         publicModel,
		RouteID:             resolved.route.ID,
		UpstreamID:          resolved.upstream.ID,
		ProviderKind:        resolved.upstreamProviderKind(),
		Endpoint:            endpoint,
		Status:              status,
		RequestID:           req.RequestID,
	}, nil
}

func (s *Service) resolveWorkbenchRelayModel(ctx context.Context, input WorkbenchRelayRequest) (string, string, error) {
	publicModel := strings.TrimSpace(input.PublicModel)
	routeID := strings.TrimSpace(input.RouteID)
	if publicModel != "" {
		return publicModel, routeID, nil
	}
	if routeID == "" {
		return "", "", fmt.Errorf("%w: workbench relay public model or route ID is required", apperrors.ErrInvalidArgument)
	}
	repo := s.llmRelayRepository()
	if repo == nil {
		return "", "", fmt.Errorf("%w: AI Gateway relay repository is not configured", apperrors.ErrInvalidArgument)
	}
	route, err := repo.GetLLMModelRoute(ctx, routeID)
	if err != nil {
		return "", "", err
	}
	publicModel = strings.TrimSpace(route.PublicModel)
	if publicModel == "" {
		return "", "", fmt.Errorf("%w: workbench relay route public model is required", apperrors.ErrInvalidArgument)
	}
	return publicModel, routeID, nil
}

func (s *Service) workbenchRelaySelections(ctx context.Context, principal domainidentity.Principal, publicModel, routeID, endpoint string) (string, []relaySelection, error) {
	providerKind := workbenchRelayProviderForEndpoint(endpoint)
	if routeID != "" {
		return s.workbenchRelaySelectionsForRoute(ctx, principal, providerKind, publicModel, routeID)
	}
	selections, err := s.selectRelayUpstreamCandidatesForPrincipal(ctx, principal, providerKind, publicModel)
	if err != nil {
		return "", nil, err
	}
	if len(selections) == 0 {
		return "", nil, fmt.Errorf("%w: no active relay route for model %s", apperrors.ErrNotFound, publicModel)
	}
	return providerKind, selections, nil
}

func (s *Service) workbenchRelaySelectionsForRoute(ctx context.Context, principal domainidentity.Principal, fallbackProviderKind, publicModel, routeID string) (string, []relaySelection, error) {
	route, err := s.workbenchRelayRoute(ctx, routeID)
	if err != nil {
		return "", nil, err
	}
	providerKind := workbenchRelayProviderForRoute(route, fallbackProviderKind)
	selections, err := s.selectRelayUpstreamCandidatesForPrincipal(ctx, principal, providerKind, publicModel)
	if err != nil {
		return "", nil, err
	}
	selections = filterRelaySelectionsByRoute(selections, routeID)
	if len(selections) == 0 {
		return "", nil, fmt.Errorf("%w: route %s is not available for model %s", apperrors.ErrNotFound, routeID, publicModel)
	}
	return providerKind, selections, nil
}

func (s *Service) workbenchRelayRoute(ctx context.Context, routeID string) (domainaigateway.LLMModelRoute, error) {
	repo := s.llmRelayRepository()
	if repo == nil {
		return domainaigateway.LLMModelRoute{}, fmt.Errorf("%w: AI Gateway relay repository is not configured", apperrors.ErrInvalidArgument)
	}
	return repo.GetLLMModelRoute(ctx, strings.TrimSpace(routeID))
}

func workbenchRelayProviderForRoute(route domainaigateway.LLMModelRoute, fallbackProviderKind string) string {
	routeProvider := normalizeRelayProviderKind(route.ProviderKind)
	if routeProvider != "" &&
		!relayTransformPlanForRoute(route, fallbackProviderKind).enabled &&
		relayProviderUsesOpenAIWireProtocol(routeProvider) &&
		relayProviderUsesOpenAIWireProtocol(fallbackProviderKind) {
		return routeProvider
	}
	return fallbackProviderKind
}

func workbenchRelayProviderForEndpoint(endpoint string) string {
	switch strings.TrimSpace(endpoint) {
	case "messages":
		return "anthropic"
	case "chat/completions", "responses":
		return "openai"
	default:
		return "openai"
	}
}

func filterRelaySelectionsByRoute(selections []relaySelection, routeID string) []relaySelection {
	routeID = strings.TrimSpace(routeID)
	if routeID == "" {
		return selections
	}
	out := make([]relaySelection, 0, len(selections))
	for _, selection := range selections {
		if selection.route.ID == routeID {
			out = append(out, selection)
		}
	}
	return out
}

func normalizeWorkbenchRelayEndpoint(endpoint string) string {
	endpoint = strings.Trim(strings.TrimSpace(endpoint), "/")
	if endpoint == "" {
		return "chat/completions"
	}
	return endpoint
}

func workbenchRelayRequestID(metadata map[string]any) string {
	if requestID, ok := metadata["requestId"].(string); ok && strings.TrimSpace(requestID) != "" {
		return strings.TrimSpace(requestID)
	}
	return uuid.NewString()
}

func workbenchRelayAccessContext(principal domainidentity.Principal, input WorkbenchRelayRequest) domainidentity.AccessContext {
	metadata := copyMap(input.Metadata)
	if metadata == nil {
		metadata = map[string]any{}
	}
	metadata["source"] = workbenchRelaySource
	if sessionID := strings.TrimSpace(input.SessionID); sessionID != "" {
		metadata["sessionId"] = sessionID
	}
	if agentRunID := strings.TrimSpace(input.AgentRunID); agentRunID != "" {
		metadata["agentRunId"] = agentRunID
	}
	if analysisID := strings.TrimSpace(input.AnalysisID); analysisID != "" {
		metadata["analysisRunId"] = analysisID
	}
	if mode := strings.TrimSpace(input.Mode); mode != "" {
		metadata["workbenchMode"] = mode
	}
	metadata["internal"] = true
	return domainidentity.AccessContext{
		TokenID:     "internal:ai-workbench",
		TokenKind:   workbenchRelayTokenKind,
		TokenPrefix: "internal",
		SessionID:   strings.TrimSpace(input.SessionID),
		SubjectType: "user",
		SubjectID:   principal.UserID,
		Scopes:      []string{"relay", "workbench"},
		Metadata:    metadata,
	}
}

func workbenchRelayRequestBody(endpoint, publicModel string, messages []WorkbenchRelayMessage, stream bool, effort string, reasoning bool) ([]byte, error) {
	payload := map[string]any{"model": publicModel, "stream": stream}
	if !reasoning {
		payload["temperature"] = 0.2
	}
	switch endpoint {
	case "chat/completions":
		payload["messages"] = workbenchOpenAIMessages(messages)
		if effort != "" && effort != "auto" {
			payload["reasoning_effort"] = effort
		}
	case "responses":
		payload["input"] = workbenchResponsesInput(messages)
		if effort != "" && effort != "auto" {
			payload["reasoning"] = map[string]string{"effort": effort}
		}
	case "messages":
		system, chatMessages := workbenchAnthropicMessages(messages)
		payload["messages"] = chatMessages
		payload["max_tokens"] = 1024
		if system != "" {
			payload["system"] = system
		}
	default:
		return nil, fmt.Errorf("%w: workbench relay endpoint %s is not supported", apperrors.ErrInvalidArgument, endpoint)
	}
	return json.Marshal(payload)
}

type WorkbenchModelOption struct {
	PublicModel         string
	ReasoningEfforts    []string
	ContextWindowTokens int64
}

// ResolveWorkbenchModelOption resolves the same route and fallback capabilities
// used by execution, without sending a provider request.
func (s *Service) ResolveWorkbenchModelOption(ctx context.Context, principal domainidentity.Principal, input WorkbenchRelayRequest) (WorkbenchModelOption, error) {
	if err := appaccess.AuthorizeAnyRuntimePermission(ctx, s.permissions, principal, appaccess.PermObserveAIChatUse, appaccess.PermSettingsAIView, appaccess.ManagedActionPermission(appaccess.PermSettingsAIManage, "update")); err != nil {
		return WorkbenchModelOption{}, err
	}
	if !s.currentRelayConfig().Enabled || s.llmRelayRepository() == nil {
		return WorkbenchModelOption{}, apperrors.ErrServiceUnavailable
	}
	model, route, err := s.resolveWorkbenchRelayModel(ctx, input)
	if err != nil {
		return WorkbenchModelOption{}, err
	}
	endpoint := normalizeWorkbenchRelayEndpoint(input.Endpoint)
	_, selections, err := s.workbenchRelaySelections(ctx, principal, model, route, endpoint)
	if err != nil {
		return WorkbenchModelOption{}, err
	}
	return WorkbenchModelOption{PublicModel: model, ReasoningEfforts: workbenchReasoningEfforts(endpoint, selections), ContextWindowTokens: workbenchCatalogContextWindow(selections)}, nil
}

func (s *Service) ListWorkbenchModels(ctx context.Context, principal domainidentity.Principal, endpoint string) ([]WorkbenchModelOption, error) {
	if err := appaccess.AuthorizeAnyRuntimePermission(ctx, s.permissions, principal, appaccess.PermObserveAIChatUse, appaccess.PermSettingsAIView); err != nil {
		return nil, err
	}
	if !s.currentRelayConfig().Enabled || s.llmRelayRepository() == nil {
		return nil, fmt.Errorf("%w: relay is unavailable", apperrors.ErrNotFound)
	}
	routes, err := s.llmRelayRepository().ListLLMModelRoutes(ctx, domainaigateway.LLMModelRouteFilter{})
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	options := []WorkbenchModelOption{}
	endpoint = normalizeWorkbenchRelayEndpoint(endpoint)
	for _, route := range routes {
		if !route.Enabled || route.PublicModel == "" || seen[route.PublicModel] {
			continue
		}
		seen[route.PublicModel] = true
		_, selections, selectionErr := s.workbenchRelaySelections(ctx, principal, route.PublicModel, "", endpoint)
		if selectionErr != nil {
			continue
		}
		options = append(options, WorkbenchModelOption{PublicModel: route.PublicModel, ReasoningEfforts: workbenchReasoningEfforts(endpoint, selections), ContextWindowTokens: workbenchCatalogContextWindow(selections)})
	}
	sort.Slice(options, func(i, j int) bool { return options[i].PublicModel < options[j].PublicModel })
	return options, nil
}

// Only capabilities shared by every fallback can be promised to the caller.
func workbenchReasoningEfforts(endpoint string, selections []relaySelection) []string {
	efforts := []string{"low", "medium", "high"}
	if endpoint == "messages" || len(selections) == 0 {
		return []string{}
	}
	for _, selection := range selections {
		if !relayProviderUsesOpenAIWireProtocol(selection.upstream.ProviderKind) || relayTransformPlanForRoute(selection.route, workbenchRelayProviderForEndpoint(endpoint)).enabled {
			return []string{}
		}
		declared := gatewayConditionStringList(selection.route.Metadata, "reasoningEfforts")
		efforts = slices.DeleteFunc(efforts, func(effort string) bool { return !slices.Contains(declared, effort) })
	}
	return efforts
}

func workbenchOpenAIMessages(messages []WorkbenchRelayMessage) []map[string]any {
	out := make([]map[string]any, 0, len(messages))
	for _, message := range messages {
		role := normalizeWorkbenchMessageRole(message.Role)
		if role == "" {
			continue
		}
		out = append(out, map[string]any{"role": role, "content": workbenchImageContent(message, "chat/completions")})
	}
	if len(out) == 0 {
		out = append(out, map[string]any{"role": "user", "content": ""})
	}
	return out
}

func workbenchResponsesInput(messages []WorkbenchRelayMessage) []map[string]any {
	out := make([]map[string]any, 0, len(messages))
	for _, message := range messages {
		role := normalizeWorkbenchMessageRole(message.Role)
		if role == "" {
			continue
		}
		out = append(out, map[string]any{
			"role":    role,
			"content": workbenchImageContent(message, "responses"),
		})
	}
	if len(out) == 0 {
		out = append(out, map[string]any{
			"role":    "user",
			"content": []map[string]string{{"type": "input_text", "text": ""}},
		})
	}
	return out
}

func workbenchAnthropicMessages(messages []WorkbenchRelayMessage) (string, []map[string]any) {
	var system []string
	out := make([]map[string]any, 0, len(messages))
	for _, message := range messages {
		role := normalizeWorkbenchMessageRole(message.Role)
		content := strings.TrimSpace(message.Content)
		switch role {
		case "system":
			if content != "" {
				system = append(system, content)
			}
		case "user", "assistant":
			out = append(out, map[string]any{"role": role, "content": workbenchImageContent(message, "messages")})
		}
	}
	if len(out) == 0 {
		out = append(out, map[string]any{"role": "user", "content": ""})
	}
	return strings.Join(system, "\n\n"), out
}

func normalizeWorkbenchMessageRole(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "system", "assistant", "user":
		return strings.ToLower(strings.TrimSpace(role))
	default:
		return ""
	}
}

type workbenchRelayResponseWriter struct {
	header http.Header
	status int
	body   bytes.Buffer
}

type workbenchRelayStreamWriter struct {
	header  http.Header
	status  int
	body    bytes.Buffer
	rest    string
	content strings.Builder
	calls   []WorkbenchToolCall
	usage   map[string]float64
	stopped bool
	onDelta func(WorkbenchRelayStreamDelta) bool
}

func newWorkbenchRelayStreamWriter(onDelta func(WorkbenchRelayStreamDelta) bool) *workbenchRelayStreamWriter {
	return &workbenchRelayStreamWriter{header: http.Header{}, onDelta: onDelta}
}

func (w *workbenchRelayStreamWriter) Header() http.Header {
	return w.header
}

func (w *workbenchRelayStreamWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}

func (w *workbenchRelayStreamWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if len(data) == 0 {
		return 0, nil
	}
	if w.body.Len()+len(data) > 1<<20 {
		return 0, fmt.Errorf("%w: model stream exceeds output budget", apperrors.ErrInvalidArgument)
	}
	w.body.Write(data)
	if !w.consume(string(data)) {
		return 0, ErrWorkbenchRelayStreamStopped
	}
	return len(data), nil
}

func (w *workbenchRelayStreamWriter) complete(ctx context.Context, endpoint string) error {
	if strings.TrimSpace(w.rest) != "" && !w.consume("\n\n") {
		return ErrWorkbenchRelayStreamStopped
	}
	calls, usage, err := workbenchRelayStreamOutput(endpoint, w.body.Bytes())
	if err != nil {
		return err
	}
	if strings.TrimSpace(w.content.String()) == "" && len(calls) == 0 {
		return fmt.Errorf("%w: workbench relay stream content is empty", apperrors.ErrClusterUnready)
	}
	w.calls, w.usage = calls, usage
	return ctx.Err()
}

func (w *workbenchRelayStreamWriter) consume(chunk string) bool {
	if w.stopped {
		return false
	}
	buffer := strings.ReplaceAll(w.rest+chunk, "\r\n", "\n")
	frames := strings.Split(buffer, "\n\n")
	w.rest = frames[len(frames)-1]
	for _, frame := range frames[:len(frames)-1] {
		delta := workbenchRelayStreamFrameDelta(frame)
		if delta == "" {
			continue
		}
		w.content.WriteString(delta)
		if w.onDelta != nil && !w.onDelta(WorkbenchRelayStreamDelta{ContentDelta: delta}) {
			w.stopped = true
			return false
		}
	}
	return true
}

func workbenchRelayStreamFrameDelta(frame string) string {
	lines := strings.Split(frame, "\n")
	data := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		value := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if value == "" || value == "[DONE]" {
			continue
		}
		data = append(data, value)
	}
	if len(data) == 0 {
		return ""
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(strings.Join(data, "\n")), &payload); err != nil {
		return ""
	}
	return workbenchRelayStreamPayloadDelta(payload)
}

func workbenchRelayStreamPayloadDelta(payload map[string]any) string {
	if delta, ok := payload["delta"].(string); ok {
		return delta
	}
	if delta, ok := payload["delta"].(map[string]any); ok {
		if text, ok := delta["text"].(string); ok {
			return text
		}
		if text, ok := delta["content"].(string); ok {
			return text
		}
	}
	choices, _ := payload["choices"].([]any)
	for _, raw := range choices {
		choice, _ := raw.(map[string]any)
		if delta, ok := choice["delta"].(map[string]any); ok {
			if text, ok := relayTextFromContent(delta["content"]); ok {
				return text
			}
		}
		if text, ok := relayTextFromContent(choice["text"]); ok {
			return text
		}
	}
	if strings.Contains(strings.TrimSpace(fmt.Sprint(payload["type"])), "content_block_delta") {
		if delta, ok := payload["delta"].(map[string]any); ok {
			if text, ok := delta["text"].(string); ok {
				return text
			}
		}
	}
	return ""
}

func (w *workbenchRelayResponseWriter) Header() http.Header {
	return w.header
}

func (w *workbenchRelayResponseWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}

func (w *workbenchRelayResponseWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if w.body.Len()+len(data) > 1<<20 {
		return 0, fmt.Errorf("%w: model response exceeds output budget", apperrors.ErrInvalidArgument)
	}
	return w.body.Write(data)
}

func workbenchRelayResponseText(endpoint string, body []byte) (string, error) {
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", fmt.Errorf("%w: invalid workbench relay response JSON", apperrors.ErrClusterUnready)
	}
	var text string
	switch endpoint {
	case "chat/completions":
		text = workbenchOpenAIResponseText(payload)
	case "responses":
		text = workbenchResponsesResponseText(payload)
	case "messages":
		if value, ok := relayTextFromContent(payload["content"]); ok {
			text = value
		}
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", fmt.Errorf("%w: workbench relay response content is empty", apperrors.ErrClusterUnready)
	}
	return text, nil
}

func workbenchOpenAIResponseText(payload map[string]any) string {
	choices, _ := payload["choices"].([]any)
	if len(choices) == 0 {
		return ""
	}
	choice, _ := choices[0].(map[string]any)
	if message, ok := choice["message"].(map[string]any); ok {
		if text, ok := relayTextFromContent(message["content"]); ok {
			return text
		}
	}
	if text, ok := choice["text"].(string); ok {
		return text
	}
	return ""
}

func workbenchResponsesResponseText(payload map[string]any) string {
	if text, ok := payload["output_text"].(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	output, _ := payload["output"].([]any)
	var builder strings.Builder
	for _, raw := range output {
		item, _ := raw.(map[string]any)
		content, _ := item["content"].([]any)
		for _, rawBlock := range content {
			block, _ := rawBlock.(map[string]any)
			if text, ok := block["text"].(string); ok {
				builder.WriteString(text)
			}
		}
	}
	return builder.String()
}

func workbenchAccountedUsage(request LLMRelayHTTPRequest, output []byte, reported map[string]float64) (map[string]float64, bool) {
	if reported != nil {
		return reported, false
	}
	usage, estimated := (relayUsageAnalyzer{}).analyze(request, output, http.StatusOK, "success")
	if !estimated {
		return nil, true
	}
	return map[string]float64{"inputTokens": float64(usage.promptTokens), "outputTokens": float64(usage.completionTokens), "totalTokens": float64(usage.totalTokens)}, true
}

func workbenchReportedUsage(body []byte) map[string]float64 {
	usage := relayUsageFromBody(body)
	if !relayUsageHasTokens(usage) {
		return nil
	}
	return map[string]float64{"inputTokens": float64(usage.promptTokens), "outputTokens": float64(usage.completionTokens), "totalTokens": float64(usage.totalTokens), "cachedInputTokens": float64(usage.cachedReadTokens), "reasoningTokens": float64(usage.reasoningTokens)}
}
