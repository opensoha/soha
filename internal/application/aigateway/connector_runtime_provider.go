package aigateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"time"

	appaccess "github.com/opensoha/soha/internal/application/access"
	"github.com/opensoha/soha/internal/application/aigateway/connectorport"
	domainaigateway "github.com/opensoha/soha/internal/domain/aigateway"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	connectorRuntimeRequestTimeout = 10 * time.Second
	connectorActionMaxBytes        = 1 << 20
	connectorManifestMaxBytes      = 1 << 20
	connectorErrorSnippetMaxBytes  = 4096
)

type ConnectorRuntimeOption func(*connectorRuntimeProvider)

type connectorRuntimeProvider struct {
	endpoint     string
	transport    connectorport.Transport
	runtimeToken string
	pluginID     string
	connectorID  string
	actions      []connectorRuntimeAction
}

type connectorRuntimeManifest struct {
	ID          string                   `json:"id"`
	Name        string                   `json:"name"`
	Description string                   `json:"description"`
	Actions     []connectorRuntimeAction `json:"actions"`
}

type connectorRuntimeAction struct {
	Name               string         `json:"name"`
	Description        string         `json:"description"`
	InputSchema        map[string]any `json:"inputSchema"`
	CredentialProtocol string         `json:"credentialProtocol"`
	CredentialAliases  []string       `json:"credentialAliases"`
}

type connectorRuntimeActionResponse struct {
	OK     bool `json:"ok"`
	Output any  `json:"output"`
	Error  any  `json:"error"`
}

func WithConnectorRuntimeToken(token string) ConnectorRuntimeOption {
	return func(provider *connectorRuntimeProvider) {
		provider.runtimeToken = strings.TrimSpace(token)
	}
}

func WithConnectorRuntimePluginID(pluginID string) ConnectorRuntimeOption {
	return func(provider *connectorRuntimeProvider) {
		provider.pluginID = strings.TrimSpace(pluginID)
	}
}

func WithConnectorRuntimeConnectorID(connectorID string) ConnectorRuntimeOption {
	return func(provider *connectorRuntimeProvider) {
		provider.connectorID = strings.TrimSpace(connectorID)
	}
}

func DiscoverConnectorRuntime(ctx context.Context, endpoint string, transport connectorport.Transport, options ...ConnectorRuntimeOption) (CapabilityProvider, error) {
	if isNilConnectorTransport(transport) {
		return nil, fmt.Errorf("%w: connector runtime transport is required", apperrors.ErrInvalidArgument)
	}
	provider := &connectorRuntimeProvider{
		endpoint:  strings.TrimRight(strings.TrimSpace(endpoint), "/"),
		transport: transport,
	}
	for _, option := range options {
		if option != nil {
			option(provider)
		}
	}
	if provider.endpoint == "" {
		return nil, fmt.Errorf("%w: connector runtime endpoint is required", apperrors.ErrInvalidArgument)
	}
	if _, err := url.ParseRequestURI(provider.endpoint); err != nil {
		return nil, fmt.Errorf("%w: connector runtime endpoint is invalid", apperrors.ErrInvalidArgument)
	}

	requestContext, cancel := context.WithTimeout(ctx, connectorRuntimeRequestTimeout)
	defer cancel()
	headers := http.Header{}
	if provider.runtimeToken != "" {
		headers.Set("Authorization", "Bearer "+provider.runtimeToken)
	}
	resp, err := provider.transport.Execute(requestContext, connectorport.Request{
		Method:           http.MethodGet,
		URL:              provider.endpoint + "/manifest",
		Headers:          headers,
		MaxResponseBytes: connectorManifestMaxBytes,
	})
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := resp.Body
		if len(snippet) > connectorErrorSnippetMaxBytes {
			snippet = snippet[:connectorErrorSnippetMaxBytes]
		}
		return nil, fmt.Errorf("%w: connector runtime manifest returned %d: %s", apperrors.ErrInvalidArgument, resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	if resp.Truncated {
		return nil, fmt.Errorf("%w: connector runtime manifest exceeds 1 MiB", apperrors.ErrInvalidArgument)
	}
	var manifest connectorRuntimeManifest
	if err := json.Unmarshal(resp.Body, &manifest); err != nil {
		return nil, fmt.Errorf("%w: invalid connector runtime manifest: %v", apperrors.ErrInvalidArgument, err)
	}
	provider.connectorID = firstNonEmpty(provider.connectorID, manifest.ID)
	if provider.pluginID == "" && provider.connectorID != "" {
		provider.pluginID = "opensoha." + provider.connectorID
	}
	for _, action := range manifest.Actions {
		action.Name = strings.TrimSpace(action.Name)
		if action.Name == "" {
			continue
		}
		provider.actions = append(provider.actions, action)
	}
	if len(provider.actions) == 0 {
		return nil, fmt.Errorf("%w: connector runtime manifest has no actions", apperrors.ErrInvalidArgument)
	}
	return provider, nil
}

func (p *connectorRuntimeProvider) Tools() []domainaigateway.ToolCapability {
	out := make([]domainaigateway.ToolCapability, 0, len(p.actions))
	for _, action := range p.actions {
		out = append(out, domainaigateway.ToolCapability{
			Name:           action.Name,
			Title:          action.Name,
			Description:    action.Description,
			Domain:         "connector",
			Action:         action.Name,
			RiskLevel:      domainaigateway.RiskLevelMutate,
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke},
			InputSchema:    cloneMap(action.InputSchema),
		})
	}
	return out
}

func (p *connectorRuntimeProvider) Resources() []domainaigateway.ResourceCapability {
	return nil
}

func (p *connectorRuntimeProvider) Prompts() []domainaigateway.PromptCapability {
	return nil
}

func (p *connectorRuntimeProvider) Skills() []domainaigateway.SkillCapability {
	return nil
}

func (p *connectorRuntimeProvider) InvokeTool(ctx context.Context, principal domainidentity.Principal, tool domainaigateway.ToolCapability, input map[string]any) (any, map[string]any, error) {
	if !providerHasTool(p, tool.Name) {
		return nil, nil, fmt.Errorf("%w: connector tool %s is not available", apperrors.ErrInvalidArgument, tool.Name)
	}
	requestContext, cancel := context.WithTimeout(ctx, connectorRuntimeRequestTimeout)
	defer cancel()
	envelope, needles, err := p.actionBody(requestContext, principal, tool, input)
	if err != nil {
		return nil, nil, err
	}
	body, err := json.Marshal(envelope)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: invalid connector action input", apperrors.ErrInvalidArgument)
	}
	if len(needles) > 0 && len(body) > connectorActionMaxBytes {
		return nil, nil, fmt.Errorf("%w: credential connector envelope exceeds 1 MiB", apperrors.ErrInvalidArgument)
	}
	headers := http.Header{"Content-Type": []string{"application/json"}}
	if p.runtimeToken != "" {
		headers.Set("Authorization", "Bearer "+p.runtimeToken)
	}
	related := p.relatedIDs(tool.Name)
	disableRedirects := len(needles) > 0
	if disableRedirects {
		masked, ok := redactConnectorCredentialOutput(related, needles).(map[string]any)
		if !ok {
			return nil, nil, fmt.Errorf("%w: invalid protected connector metadata", apperrors.ErrInvalidArgument)
		}
		related = masked
	}
	resp, err := p.transport.Execute(requestContext, connectorport.Request{
		Method:           http.MethodPost,
		URL:              p.endpoint + "/actions/" + url.PathEscape(tool.Name),
		Headers:          headers,
		Body:             body,
		DisableRedirects: disableRedirects,
		MaxResponseBytes: connectorActionMaxBytes,
	})
	if err != nil {
		return nil, related, connectorActionTransportError(requestContext, err, needles)
	}
	output, err := connectorRuntimeActionOutput(requestContext, resp, needles)
	return output, related, err
}

func connectorRuntimeActionOutput(ctx context.Context, resp connectorport.Response, needles []string) (any, error) {
	if resp.Truncated {
		return nil, fmt.Errorf("%w: connector action response exceeds 1 MiB", apperrors.ErrInvalidArgument)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if len(needles) > 0 {
			return nil, fmt.Errorf("%w: credential connector action returned %d", apperrors.ErrInvalidArgument, resp.StatusCode)
		}
		return nil, fmt.Errorf("%w: connector action returned %d: %s", apperrors.ErrInvalidArgument, resp.StatusCode, strings.TrimSpace(string(resp.Body)))
	}
	var actionResponse connectorRuntimeActionResponse
	if err := json.Unmarshal(resp.Body, &actionResponse); err != nil {
		return nil, connectorActionTransportError(ctx, fmt.Errorf("%w: invalid connector action response: %v", apperrors.ErrInvalidArgument, err), needles)
	}
	if !actionResponse.OK {
		if len(needles) > 0 {
			return nil, fmt.Errorf("%w: credential connector action failed", apperrors.ErrInvalidArgument)
		}
		return nil, fmt.Errorf("%w: connector action failed: %s", apperrors.ErrInvalidArgument, connectorRuntimeErrorText(actionResponse.Error))
	}
	if len(needles) > 0 {
		actionResponse.Output = redactConnectorCredentialOutput(actionResponse.Output, needles)
	}
	return actionResponse.Output, nil
}

func (p *connectorRuntimeProvider) relatedIDs(actionName string) map[string]any {
	related := map[string]any{
		"actionName": strings.TrimSpace(actionName),
	}
	if p.pluginID != "" {
		related["pluginId"] = p.pluginID
	}
	if p.connectorID != "" {
		related["connectorId"] = p.connectorID
	}
	return related
}

func connectorRuntimeErrorText(value any) string {
	if value == nil {
		return "unknown connector error"
	}
	switch typed := value.(type) {
	case string:
		return typed
	default:
		raw, err := json.Marshal(typed)
		if err != nil {
			return fmt.Sprint(typed)
		}
		return string(raw)
	}
}

func isNilConnectorTransport(transport connectorport.Transport) bool {
	if transport == nil {
		return true
	}
	rv := reflect.ValueOf(transport)
	switch rv.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return rv.IsNil()
	default:
		return false
	}
}

func cloneMap(values map[string]any) map[string]any {
	if values == nil {
		return nil
	}
	out := make(map[string]any, len(values))
	for key, value := range values {
		out[key] = value
	}
	return out
}
