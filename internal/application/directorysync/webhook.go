package directorysync

import (
	"encoding/json"
	"net/http"
	"net/url"
	"time"

	domain "github.com/opensoha/soha/internal/domain/directorysync"
)

type WebhookRequest struct {
	Headers http.Header
	Query   url.Values
	Body    []byte
	Now     time.Time
}

type VerifiedWebhookEvent struct {
	Challenge       string
	ProviderEventID string
	EventType       string
	OccurredAt      time.Time
	Payload         json.RawMessage
}

type WebhookVerifier interface {
	VerifyEndpointChallenge(providerType string, credential domain.WebhookCredential, req WebhookRequest) ([]byte, error)
	VerifyEvent(providerType string, credential domain.WebhookCredential, req WebhookRequest) (VerifiedWebhookEvent, error)
}
