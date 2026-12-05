package providers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	appdirectorysync "github.com/opensoha/soha/internal/application/directorysync"
	domain "github.com/opensoha/soha/internal/domain/directorysync"
	domainsettings "github.com/opensoha/soha/internal/domain/settings"
	dingtalkconnector "github.com/opensoha/soha/internal/infrastructure/directoryconnector/dingtalk"
	feishuconnector "github.com/opensoha/soha/internal/infrastructure/directoryconnector/feishu"
	ldapconnector "github.com/opensoha/soha/internal/infrastructure/directoryconnector/ldap"
	wecomconnector "github.com/opensoha/soha/internal/infrastructure/directoryconnector/wecom"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type TokenResolver func(context.Context, domain.Connection) (string, error)

type LoginProviderResolver interface {
	ResolveLoginProvider(context.Context, string) (domainsettings.LoginProviderSettings, error)
}

type Registry struct {
	mu        sync.RWMutex
	factories map[string]func() (appdirectorysync.Connector, error)
}

func NewRegistry(resolveFeishuToken TokenResolver, providerResolver LoginProviderResolver, credentialResolver ldapconnector.CredentialResolver) *Registry {
	r := &Registry{factories: make(map[string]func() (appdirectorysync.Connector, error))}
	if resolveFeishuToken != nil {
		r.factories[domain.ProviderFeishu] = func() (appdirectorysync.Connector, error) {
			return feishuconnector.NewAdapter(feishuconnector.TokenResolver(resolveFeishuToken))
		}
	}
	if providerResolver != nil {
		resolver := providerResolver
		r.factories[domain.ProviderWeCom] = func() (appdirectorysync.Connector, error) { return wecomconnector.NewAdapter(resolver, nil, "") }
		r.factories[domain.ProviderDingTalk] = func() (appdirectorysync.Connector, error) { return dingtalkconnector.NewAdapter(resolver, nil, "") }
	}
	if credentialResolver != nil {
		r.factories[domain.ProviderLDAP] = func() (appdirectorysync.Connector, error) { return ldapconnector.NewAdapter(credentialResolver) }
	}
	return r
}

func NewWebhookVerifier() appdirectorysync.WebhookVerifier {
	return &Registry{}
}

func (r *Registry) Connector(provider string) (appdirectorysync.Connector, error) {
	r.mu.RLock()
	factory := r.factories[provider]
	r.mu.RUnlock()
	if factory == nil {
		return nil, fmt.Errorf("%w: directory provider %q is unavailable", apperrors.ErrUnsupportedOperation, provider)
	}
	connector, err := factory()
	if err != nil {
		return nil, fmt.Errorf("build directory connector: %w", err)
	}
	return connector, nil
}

func (r *Registry) VerifyEndpointChallenge(providerType string, credential domain.WebhookCredential, req appdirectorysync.WebhookRequest) ([]byte, error) {
	if providerType != domain.ProviderWeCom {
		return nil, fmt.Errorf("unsupported event challenge provider")
	}
	encrypted := req.Query.Get("echostr")
	if err := wecomconnector.VerifyEventSignature(credential.VerificationToken, req.Query.Get("timestamp"), req.Query.Get("nonce"), encrypted, req.Query.Get("msg_signature")); err != nil {
		return nil, err
	}
	return wecomconnector.DecryptEvent(credential.EncryptKey, encrypted)
}

func (r *Registry) VerifyEvent(providerType string, credential domain.WebhookCredential, req appdirectorysync.WebhookRequest) (appdirectorysync.VerifiedWebhookEvent, error) {
	now := req.Now.UTC()
	switch providerType {
	case domain.ProviderFeishu:
		return verifyFeishuEvent(credential, req, now)
	case domain.ProviderWeCom:
		return verifyWeComEvent(credential, req)
	case domain.ProviderDingTalk:
		return verifyDingTalkEvent(credential, req, now)
	default:
		return appdirectorysync.VerifiedWebhookEvent{}, fmt.Errorf("unsupported event provider")
	}
}

func verifyFeishuEvent(credential domain.WebhookCredential, req appdirectorysync.WebhookRequest, now time.Time) (appdirectorysync.VerifiedWebhookEvent, error) {
	if credential.EncryptKey != "" {
		if err := feishuconnector.VerifySignature(req.Headers.Get("X-Lark-Request-Timestamp"), req.Headers.Get("X-Lark-Request-Nonce"), credential.EncryptKey, req.Body, req.Headers.Get("X-Lark-Signature"), now, 5*time.Minute); err != nil {
			return appdirectorysync.VerifiedWebhookEvent{}, err
		}
	}
	event, challenge, err := feishuconnector.ParseEvent(req.Body, credential.VerificationToken)
	if err != nil {
		return appdirectorysync.VerifiedWebhookEvent{}, err
	}
	if challenge != nil {
		return appdirectorysync.VerifiedWebhookEvent{Challenge: challenge.Challenge, OccurredAt: now}, nil
	}
	return appdirectorysync.VerifiedWebhookEvent{
		ProviderEventID: event.ID,
		EventType:       event.Type,
		OccurredAt:      event.OccurredAt,
		Payload:         event.Object,
	}, nil
}

func verifyWeComEvent(credential domain.WebhookCredential, req appdirectorysync.WebhookRequest) (appdirectorysync.VerifiedWebhookEvent, error) {
	encrypted, err := wecomconnector.ParseEncryptedXML(req.Body)
	if err != nil {
		return appdirectorysync.VerifiedWebhookEvent{}, err
	}
	signature := firstNonEmptyString(req.Query.Get("msg_signature"), req.Headers.Get("X-WeCom-Signature"))
	timestamp := firstNonEmptyString(req.Query.Get("timestamp"), req.Headers.Get("X-WeCom-Timestamp"))
	nonce := firstNonEmptyString(req.Query.Get("nonce"), req.Headers.Get("X-WeCom-Nonce"))
	if err := wecomconnector.VerifyEventSignature(credential.VerificationToken, timestamp, nonce, encrypted, signature); err != nil {
		return appdirectorysync.VerifiedWebhookEvent{}, err
	}
	plain, err := wecomconnector.DecryptEvent(credential.EncryptKey, encrypted)
	if err != nil {
		return appdirectorysync.VerifiedWebhookEvent{}, err
	}
	event, err := wecomconnector.ParseEvent(plain)
	if err != nil {
		return appdirectorysync.VerifiedWebhookEvent{}, err
	}
	eventType := strings.Trim(strings.Join([]string{event.Event, event.ChangeType}, ":"), ":")
	return appdirectorysync.VerifiedWebhookEvent{
		ProviderEventID: digestEventID(encrypted),
		EventType:       eventType,
		OccurredAt:      time.Unix(event.CreateTime, 0),
		Payload:         json.RawMessage(`{}`),
	}, nil
}

func verifyDingTalkEvent(credential domain.WebhookCredential, req appdirectorysync.WebhookRequest, now time.Time) (appdirectorysync.VerifiedWebhookEvent, error) {
	timestamp := req.Headers.Get("X-DingTalk-Timestamp")
	if err := dingtalkconnector.VerifyEventSignature(timestamp, credential.VerificationToken, req.Headers.Get("X-DingTalk-Signature"), now, 5*time.Minute); err != nil {
		return appdirectorysync.VerifiedWebhookEvent{}, err
	}
	var envelope struct {
		EventID   string `json:"eventId"`
		EventType string `json:"eventType"`
		Timestamp int64  `json:"timestamp"`
	}
	if err := json.Unmarshal(req.Body, &envelope); err != nil {
		return appdirectorysync.VerifiedWebhookEvent{}, err
	}
	if envelope.EventID == "" {
		envelope.EventID = digestEventID(string(req.Body))
	}
	occurred := now
	if envelope.Timestamp > 0 {
		occurred = time.UnixMilli(envelope.Timestamp)
	}
	return appdirectorysync.VerifiedWebhookEvent{
		ProviderEventID: envelope.EventID,
		EventType:       envelope.EventType,
		OccurredAt:      occurred,
		Payload:         json.RawMessage(`{}`),
	}, nil
}

func digestEventID(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
