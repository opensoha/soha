package feishu

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	domain "github.com/opensoha/soha/internal/domain/collaboration"
	feishudir "github.com/opensoha/soha/internal/infrastructure/directoryconnector/feishu"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	defaultBaseURL           = "https://open.feishu.cn"
	feishuWebhookReplayLimit = 5 * time.Minute
)

// TokenProvider resolves a Feishu tenant_access_token by reusing the existing
// directorysync/login-provider credentials (zero duplicate AppID/Secret setup).
type TokenProvider func(ctx context.Context, directoryConnectionID string) (string, error)

type Provider struct {
	baseURL       string
	client        *http.Client
	tokenProvider TokenProvider
	now           func() time.Time
}

type Option func(*Provider)

func WithBaseURL(raw string) Option {
	return func(p *Provider) {
		if trimmed := strings.TrimRight(strings.TrimSpace(raw), "/"); trimmed != "" {
			p.baseURL = trimmed
		}
	}
}

func WithHTTPClient(c *http.Client) Option {
	return func(p *Provider) {
		if c != nil {
			p.client = c
		}
	}
}

func NewProvider(tokenProvider TokenProvider, opts ...Option) *Provider {
	p := &Provider{
		baseURL: defaultBaseURL,
		client: &http.Client{
			Timeout: 15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		tokenProvider: tokenProvider,
		now:           func() time.Time { return time.Now().UTC() },
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

func (*Provider) Descriptor() domain.ProviderDescriptor {
	return domain.ProviderDescriptor{
		ID:           domain.ProviderFeishu,
		Name:         "飞书（内置协同与原生审批）",
		Source:       domain.SourceBuiltin,
		Capabilities: []domain.Capability{domain.CapMessaging, domain.CapApproval},
		ConfigSchema: json.RawMessage(`{"type":"object","properties":{"baseUrl":{"type":"string","title":"OpenAPI 地址"},"verificationToken":{"type":"string","title":"事件 Verification Token"}}}`),
	}
}

func (p *Provider) token(ctx context.Context, binding domain.BindingContext) (string, error) {
	if p.tokenProvider == nil {
		return "", fmt.Errorf("%w: Feishu tenant token provider is not configured", apperrors.ErrServiceUnavailable)
	}
	return p.tokenProvider(ctx, binding.DirectoryConnectionID)
}

// ValidateBaseURL enforces an HTTPS allowlist of official Feishu/Lark hosts to prevent SSRF and token exfiltration.
func ValidateBaseURL(raw string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return "", nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("%w: baseUrl must be an https URL without credentials, query, or fragment", apperrors.ErrInvalidArgument)
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "open.feishu.cn" && host != "open.larksuite.com" {
		return "", fmt.Errorf("%w: baseUrl host %q is not in Feishu/Lark allowlist", apperrors.ErrInvalidArgument, host)
	}
	return "https://" + parsed.Host + strings.TrimRight(parsed.Path, "/"), nil
}

func (p *Provider) endpoint(binding domain.BindingContext, path string) string {
	base := p.baseURL
	if override := strings.TrimRight(strings.TrimSpace(binding.Config["baseUrl"]), "/"); override != "" {
		if valid, err := ValidateBaseURL(override); err == nil && valid != "" {
			base = valid
		}
	}
	return base + path
}

func (p *Provider) CheckHealth(ctx context.Context, binding domain.BindingContext) (bool, string) {
	tok, err := p.token(ctx, binding)
	if err != nil || tok == "" {
		return false, fmt.Sprintf("飞书凭证换取失败: %v", err)
	}
	return true, "飞书凭证有效（复用现有登录与通讯录应用）"
}

func (p *Provider) SendUserMessage(ctx context.Context, binding domain.BindingContext, msg domain.UserMessage) (domain.MessageReceipt, error) {
	if strings.TrimSpace(msg.RecipientExternalID) == "" {
		return domain.MessageReceipt{}, fmt.Errorf("%w: Feishu open_id is required", apperrors.ErrInvalidArgument)
	}
	tok, err := p.token(ctx, binding)
	if err != nil {
		return domain.MessageReceipt{}, err
	}
	card := buildInteractiveCard(msg)
	cardBytes, _ := json.Marshal(card)
	payload := map[string]any{
		"receive_id": msg.RecipientExternalID,
		"msg_type":   "interactive",
		"content":    string(cardBytes),
	}
	if strings.TrimSpace(msg.DedupeKey) != "" {
		payload["uuid"] = truncate(msg.DedupeKey, 50)
	}
	var resp struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			MessageID string `json:"message_id"`
		} `json:"data"`
	}
	if err := p.doJSON(ctx, tok, http.MethodPost, p.endpoint(binding, "/open-apis/im/v1/messages?receive_id_type=open_id"), payload, &resp); err != nil {
		return domain.MessageReceipt{}, err
	}
	if resp.Code != 0 {
		return domain.MessageReceipt{}, fmt.Errorf("feishu send message failed: code=%d msg=%s", resp.Code, resp.Msg)
	}
	return domain.MessageReceipt{ExternalMessageID: resp.Data.MessageID, SentAt: p.now()}, nil
}

func (p *Provider) CreateApproval(ctx context.Context, binding domain.BindingContext, req domain.CreateApprovalInput) (domain.ExternalApprovalRef, error) {
	tok, err := p.token(ctx, binding)
	if err != nil {
		return domain.ExternalApprovalRef{}, err
	}
	formItems := make([]map[string]any, 0, len(req.FormFields))
	keys := make([]string, 0, len(req.FormFields))
	for k := range req.FormFields {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		formItems = append(formItems, map[string]any{
			"id":    k,
			"type":  "input",
			"value": req.FormFields[k],
		})
	}
	formJSON, _ := json.Marshal(formItems)
	payload := map[string]any{
		"approval_code": req.TemplateCode,
		"open_id":       req.RequesterExternalID,
		"form":          string(formJSON),
	}
	if req.DedupeKey != "" {
		payload["uuid"] = truncate(req.DedupeKey, 64)
	}
	var resp struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			InstanceCode string `json:"instance_code"`
		} `json:"data"`
	}
	if err := p.doJSON(ctx, tok, http.MethodPost, p.endpoint(binding, "/open-apis/approval/v4/instances"), payload, &resp); err != nil {
		return domain.ExternalApprovalRef{}, err
	}
	if resp.Code != 0 || resp.Data.InstanceCode == "" {
		return domain.ExternalApprovalRef{}, fmt.Errorf("feishu create approval failed: code=%d msg=%s", resp.Code, resp.Msg)
	}
	return domain.ExternalApprovalRef{ExternalInstanceID: resp.Data.InstanceCode}, nil
}

func (p *Provider) CancelApproval(ctx context.Context, binding domain.BindingContext, externalInstanceID, reason string) error {
	tok, err := p.token(ctx, binding)
	if err != nil {
		return err
	}
	payload := map[string]any{
		"instance_code": externalInstanceID,
		"reason":        reason,
	}
	var resp struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := p.doJSON(ctx, tok, http.MethodPost, p.endpoint(binding, "/open-apis/approval/v4/instances/cancel"), payload, &resp); err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("feishu cancel approval failed: code=%d msg=%s", resp.Code, resp.Msg)
	}
	return nil
}

func (p *Provider) GetApprovalStatus(ctx context.Context, binding domain.BindingContext, externalInstanceID string) (domain.ApprovalSnapshot, error) {
	tok, err := p.token(ctx, binding)
	if err != nil {
		return domain.ApprovalSnapshot{}, err
	}
	var resp struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			InstanceCode string `json:"instance_code"`
			Status       string `json:"status"`
			EndTime      string `json:"end_time"`
		} `json:"data"`
	}
	endpoint := p.endpoint(binding, "/open-apis/approval/v4/instances/"+url.PathEscape(externalInstanceID))
	if err := p.doJSON(ctx, tok, http.MethodGet, endpoint, nil, &resp); err != nil {
		return domain.ApprovalSnapshot{}, err
	}
	if resp.Code != 0 {
		return domain.ApprovalSnapshot{}, fmt.Errorf("feishu get approval failed: code=%d msg=%s", resp.Code, resp.Msg)
	}
	state := mapFeishuStatus(resp.Data.Status)
	snap := domain.ApprovalSnapshot{
		ExternalInstanceID: firstNonEmpty(resp.Data.InstanceCode, externalInstanceID),
		State:              state,
	}
	if state != domain.ApprovalPending {
		now := p.now()
		snap.DecidedAt = &now
	}
	return snap, nil
}

func (p *Provider) VerifyTemplate(ctx context.Context, binding domain.BindingContext, templateCode string, fieldMapping map[string]string) (domain.TemplateVerificationResult, error) {
	tok, err := p.token(ctx, binding)
	if err != nil {
		return domain.TemplateVerificationResult{}, err
	}
	var resp struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			ApprovalName string `json:"approval_name"`
			Form         string `json:"form"`
		} `json:"data"`
	}
	endpoint := p.endpoint(binding, "/open-apis/approval/v4/approvals/"+url.PathEscape(templateCode))
	if err := p.doJSON(ctx, tok, http.MethodGet, endpoint, nil, &resp); err != nil {
		return domain.TemplateVerificationResult{}, err
	}
	if resp.Code != 0 {
		return domain.TemplateVerificationResult{
			Valid:            false,
			MissingWidgets:   []string{},
			AvailableWidgets: []string{},
			Message:          fmt.Sprintf("飞书返回错误: code=%d msg=%s", resp.Code, resp.Msg),
		}, nil
	}
	var widgets []struct {
		ID       string `json:"id"`
		CustomID string `json:"custom_id"`
	}
	_ = json.Unmarshal([]byte(resp.Data.Form), &widgets)
	available := make([]string, 0, len(widgets))
	availSet := map[string]bool{}
	for _, w := range widgets {
		id := firstNonEmpty(w.CustomID, w.ID)
		if id != "" && !availSet[id] {
			availSet[id] = true
			available = append(available, id)
		}
	}
	slices.Sort(available)
	missing := []string{}
	for _, targetWidget := range fieldMapping {
		targetWidget = strings.TrimSpace(targetWidget)
		if targetWidget != "" && !availSet[targetWidget] && !slices.Contains(missing, targetWidget) {
			missing = append(missing, targetWidget)
		}
	}
	slices.Sort(missing)
	valid := len(missing) == 0
	msg := "模板控件匹配通过"
	if !valid {
		msg = fmt.Sprintf("缺失控件: %s", strings.Join(missing, ", "))
	}
	return domain.TemplateVerificationResult{
		Valid:            valid,
		TemplateName:     resp.Data.ApprovalName,
		MissingWidgets:   missing,
		AvailableWidgets: available,
		Message:          msg,
	}, nil
}

func (p *Provider) VerifyAndParseWebhook(_ context.Context, binding domain.BindingContext, raw domain.WebhookRawRequest) (domain.WebhookResult, error) {
	encKey := strings.TrimSpace(binding.Secrets["primary"])
	if encKey == "" {
		encKey = strings.TrimSpace(binding.Config["encryptKey"])
	}
	expectedToken := firstNonEmpty(binding.Secrets["webhookVerifyKey"], binding.Config["verificationToken"])
	if expectedToken == "" && encKey == "" {
		return domain.WebhookResult{}, fmt.Errorf("%w: Feishu webhook requires verificationToken or encryptKey", apperrors.ErrUnauthorized)
	}

	body := raw.Body
	var envelope struct {
		Encrypt string `json:"encrypt"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return domain.WebhookResult{}, fmt.Errorf("%w: invalid Feishu webhook JSON", apperrors.ErrInvalidArgument)
	}
	if encKey != "" && envelope.Encrypt == "" {
		return domain.WebhookResult{}, fmt.Errorf("%w: encrypted Feishu event required when encryptKey is configured", apperrors.ErrUnauthorized)
	}
	if envelope.Encrypt != "" {
		if encKey == "" {
			return domain.WebhookResult{}, fmt.Errorf("%w: encrypted Feishu event requires encrypt key", apperrors.ErrUnauthorized)
		}
		if err := p.verifyFeishuSignature(raw.Headers, raw.Body, encKey); err != nil {
			return domain.WebhookResult{}, err
		}
		decrypted, derr := decryptFeishuPayload(envelope.Encrypt, encKey)
		if derr != nil {
			return domain.WebhookResult{}, fmt.Errorf("%w: decrypt Feishu event: %v", apperrors.ErrUnauthorized, derr)
		}
		body = decrypted
	}

	var parsed struct {
		Type      string `json:"type"`
		Challenge string `json:"challenge"`
		Token     string `json:"token"`
		Header    struct {
			EventID   string `json:"event_id"`
			EventType string `json:"event_type"`
			Token     string `json:"token"`
		} `json:"header"`
		Event struct {
			InstanceCode string `json:"instance_code"`
			Status       string `json:"status"`
			OperateTime  string `json:"operate_time"`
			OpenID       string `json:"open_id"`
		} `json:"event"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return domain.WebhookResult{}, fmt.Errorf("%w: invalid Feishu webhook JSON", apperrors.ErrInvalidArgument)
	}

	if expectedToken != "" {
		gotToken := firstNonEmpty(parsed.Header.Token, parsed.Token)
		if subtle.ConstantTimeCompare([]byte(gotToken), []byte(expectedToken)) != 1 {
			return domain.WebhookResult{}, fmt.Errorf("%w: invalid Feishu verification token", apperrors.ErrUnauthorized)
		}
	}

	if parsed.Type == "url_verification" {
		challengeBody, _ := json.Marshal(map[string]string{"challenge": parsed.Challenge})
		return domain.WebhookResult{ChallengeStatus: http.StatusOK, ChallengeBody: challengeBody}, nil
	}

	if parsed.Header.EventType == "approval_instance" && parsed.Event.InstanceCode != "" {
		state := mapFeishuStatus(parsed.Event.Status)
		if state == domain.ApprovalPending {
			return domain.WebhookResult{}, nil
		}
		eventID := firstNonEmpty(parsed.Header.EventID, fmt.Sprintf("feishu:%s:%s", parsed.Event.InstanceCode, state))
		return domain.WebhookResult{
			Events: []domain.NormalizedWebhookEvent{{
				EventID:            eventID,
				Kind:               domain.EventKindApprovalStatusChanged,
				ExternalInstanceID: parsed.Event.InstanceCode,
				ApprovalState:      state,
				ActorExternalID:    parsed.Event.OpenID,
				OccurredAt:         p.now(),
			}},
		}, nil
	}
	return domain.WebhookResult{}, nil
}

func (p *Provider) doJSON(ctx context.Context, tok, method, endpoint string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("feishu HTTP %d", resp.StatusCode)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("decode feishu response: %w", err)
		}
	}
	return nil
}

func buildInteractiveCard(msg domain.UserMessage) map[string]any {
	elements := []map[string]any{}
	if msg.Subtitle != "" {
		elements = append(elements, map[string]any{
			"tag":  "div",
			"text": map[string]any{"tag": "lark_md", "content": msg.Subtitle},
		})
	}
	if len(msg.Fields) > 0 {
		fields := make([]map[string]any, 0, len(msg.Fields))
		for _, f := range msg.Fields {
			fields = append(fields, map[string]any{
				"is_short": true,
				"text":     map[string]any{"tag": "lark_md", "content": fmt.Sprintf("**%s**\n%s", f.Label, f.Value)},
			})
		}
		elements = append(elements, map[string]any{"tag": "div", "fields": fields})
	}
	actions := []map[string]any{}
	if msg.PrimaryAction != nil {
		actions = append(actions, map[string]any{
			"tag":  "button",
			"type": "primary",
			"text": map[string]any{"tag": "plain_text", "content": msg.PrimaryAction.Label},
			"url":  msg.PrimaryAction.URL,
		})
	}
	for i, a := range msg.SecondaryActions {
		if i >= 2 {
			break
		}
		actions = append(actions, map[string]any{
			"tag":  "button",
			"type": "default",
			"text": map[string]any{"tag": "plain_text", "content": a.Label},
			"url":  a.URL,
		})
	}
	if len(actions) > 0 {
		elements = append(elements, map[string]any{"tag": "action", "actions": actions})
	}
	templateColor := "blue"
	if msg.Urgency == "high" {
		templateColor = "orange"
	}
	return map[string]any{
		"header": map[string]any{
			"template": templateColor,
			"title":    map[string]any{"tag": "plain_text", "content": msg.Title},
		},
		"elements": elements,
	}
}

func mapFeishuStatus(status string) domain.ApprovalState {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "APPROVED":
		return domain.ApprovalApproved
	case "REJECTED":
		return domain.ApprovalRejected
	case "CANCELED", "DELETED", "REVERTED":
		return domain.ApprovalCanceled
	default:
		return domain.ApprovalPending
	}
}

func (p *Provider) verifyFeishuSignature(headers map[string][]string, rawBody []byte, encryptKey string) error {
	ts := headerValue(headers, "X-Lark-Request-Timestamp")
	nonce := headerValue(headers, "X-Lark-Request-Nonce")
	sig := headerValue(headers, "X-Lark-Signature")
	if ts == "" || nonce == "" || sig == "" {
		return fmt.Errorf("%w: missing Feishu signature headers", apperrors.ErrUnauthorized)
	}
	if err := feishudir.VerifySignature(ts, nonce, encryptKey, rawBody, strings.ToLower(sig), p.now(), feishuWebhookReplayLimit); err != nil {
		return fmt.Errorf("%w: %v", apperrors.ErrUnauthorized, err)
	}
	return nil
}

func decryptFeishuPayload(encryptedBase64, encryptKey string) ([]byte, error) {
	cipherText, err := base64.StdEncoding.DecodeString(encryptedBase64)
	if err != nil {
		return nil, err
	}
	if len(cipherText) < aes.BlockSize || len(cipherText)%aes.BlockSize != 0 {
		return nil, fmt.Errorf("invalid ciphertext length")
	}
	key := sha256.Sum256([]byte(encryptKey))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	iv := cipherText[:aes.BlockSize]
	src := cipherText[aes.BlockSize:]
	plain := make([]byte, len(src))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, src)
	if len(plain) == 0 {
		return nil, fmt.Errorf("empty decrypted payload")
	}
	pad := int(plain[len(plain)-1])
	if pad <= 0 || pad > aes.BlockSize || pad > len(plain) {
		return nil, fmt.Errorf("invalid PKCS7 padding")
	}
	for i := len(plain) - pad; i < len(plain); i++ {
		if plain[i] != byte(pad) {
			return nil, fmt.Errorf("invalid PKCS7 padding")
		}
	}
	return plain[:len(plain)-pad], nil
}

func headerValue(headers map[string][]string, name string) string {
	for k, vals := range headers {
		if strings.EqualFold(k, name) && len(vals) > 0 {
			return strings.TrimSpace(vals[0])
		}
	}
	return ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
