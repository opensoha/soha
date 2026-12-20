package delivery

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/netguard"
)

const (
	channelHTTPTimeout   = 20 * time.Second
	channelAckTTL        = 7 * 24 * time.Hour
	channelAckTimeWindow = 15 * time.Minute
	channelPublishEvent  = "delivery.channel.publish"
	channelAckEvent      = "delivery.channel.ack"
	channelWithdrawEvent = "delivery.channel.withdraw"
	channelAckExpiryKey  = "ackExpiresAt"
	maxChannelProbeBody  = 64 << 10
)

type channelWithdrawWebhookPayload struct {
	PublicationID            string    `json:"publicationId"`
	ApplicationID            string    `json:"applicationId"`
	ApplicationEnvironmentID string    `json:"applicationEnvironmentId"`
	ChannelKey               string    `json:"channelKey"`
	Version                  string    `json:"version"`
	ManifestDigest           string    `json:"manifestDigest"`
	ExternalReferenceID      string    `json:"externalReferenceId,omitempty"`
	Reason                   string    `json:"reason,omitempty"`
	WithdrawnAt              time.Time `json:"withdrawnAt"`
}

type channelWebhookPayload struct {
	PublicationID            string                               `json:"publicationId"`
	ApplicationID            string                               `json:"applicationId"`
	ApplicationEnvironmentID string                               `json:"applicationEnvironmentId"`
	ChannelKey               string                               `json:"channelKey"`
	Version                  string                               `json:"version"`
	ManifestDigest           string                               `json:"manifestDigest"`
	SelectedFileDigests      []domaindelivery.ChannelSelectedFile `json:"selectedFileDigests"`
	ReleaseNotes             string                               `json:"releaseNotes"`
	AckCallbackPath          string                               `json:"ackCallbackPath"`
	AckToken                 string                               `json:"ackToken"`
}

func (s *Service) dispatchChannelWebhook(ctx context.Context, principal domainidentity.Principal, repo channelPublicationRepository, pub *domaindelivery.ChannelPublication, cfg *sohaapi.ArtifactPublishConfiguration, releaseNotes string) error {
	ctx, cancel := context.WithTimeout(ctx, channelHTTPTimeout)
	defer cancel()
	endpoint, err := parseChannelEndpoint(cfg.WebhookURL)
	if err != nil {
		return err
	}
	if len(cfg.AllowedWebhookHosts) > 0 && !slices.ContainsFunc(cfg.AllowedWebhookHosts, func(host string) bool {
		return strings.EqualFold(strings.TrimSpace(host), endpoint.Hostname())
	}) {
		return fmt.Errorf("%w: webhook hostname is outside the channel allowlist", apperrors.ErrAccessDenied)
	}
	client, err := s.buildChannelHTTPClient(ctx, endpoint, cfg.AllowPrivateNetwork)
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()
	secretRef := strings.TrimSpace(cfg.WebhookSecretRef)
	secret, err := s.resolveChannelSigningSecret(ctx, principal, secretRef)
	if err != nil {
		return err
	}
	var tokenBytes [32]byte
	if _, err := rand.Read(tokenBytes[:]); err != nil {
		return fmt.Errorf("%w: could not generate channel acknowledgement token", apperrors.ErrServiceUnavailable)
	}
	token := hex.EncodeToString(tokenBytes[:])
	body, err := json.Marshal(channelWebhookPayload{
		PublicationID: pub.ID, ApplicationID: pub.ApplicationID, ApplicationEnvironmentID: pub.ApplicationEnvironmentID,
		ChannelKey: pub.ChannelKey, Version: pub.Version, ManifestDigest: pub.ManifestDigest, SelectedFileDigests: pub.SelectedFileDigests,
		ReleaseNotes: releaseNotes, AckCallbackPath: s.channelAPIBasePath(ctx) + "/delivery/channel-publications/" + pub.ID + "/ack", AckToken: token,
	})
	if err != nil {
		return fmt.Errorf("%w: could not encode channel webhook", apperrors.ErrInvalidArgument)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("%w: invalid webhook request", apperrors.ErrInvalidArgument)
	}
	now := time.Now().UTC()
	timestamp := strconv.FormatInt(now.Unix(), 10)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Soha-Event", channelPublishEvent)
	request.Header.Set("X-Soha-Publication-Id", pub.ID)
	request.Header.Set("X-Soha-Timestamp", timestamp)
	request.Header.Set("X-Soha-Signature-256", channelSignature(secret, timestamp, channelPublishEvent, pub.ID, body))
	pending := *pub
	pending.TargetEffectiveStatus = domaindelivery.ChannelEffectivePendingAck
	pending.AckTokenHash, pending.AckSecretRef, pending.ProbeURL = channelTokenHash(token), secretRef, strings.TrimSpace(cfg.ProbeURL)
	pending.Metadata = make(map[string]any, len(pub.Metadata)+1)
	maps.Copy(pending.Metadata, pub.Metadata)
	pending.Metadata[channelAckExpiryKey] = now.Add(channelAckTTL).Format(time.RFC3339Nano)
	pending.Metadata["webhookUrl"] = strings.TrimSpace(cfg.WebhookURL)
	if withdrawURL := strings.TrimSpace(cfg.WithdrawWebhookURL); withdrawURL != "" {
		pending.Metadata["withdrawWebhookUrl"] = withdrawURL
	}
	if len(cfg.AllowedWebhookHosts) > 0 {
		pending.Metadata["allowedWebhookHosts"] = slices.Clone(cfg.AllowedWebhookHosts)
	}
	pending, err = repo.UpdateChannelPublication(ctx, pending)
	if err != nil {
		return err
	}
	*pub = pending
	status, err := channelHTTPStatus(client, request)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("%w: channel webhook returned HTTP %d", apperrors.ErrServiceUnavailable, status)
	}
	return nil
}

func finishChannelWebhook(ctx context.Context, repo channelPublicationRepository, pub domaindelivery.ChannelPublication, dispatchErr error) (domaindelivery.ChannelPublication, error) {
	for range 3 {
		pub.ExecutionStatus = domaindelivery.ChannelExecutionCompleted
		if dispatchErr != nil {
			pub.ExecutionStatus = domaindelivery.ChannelExecutionFailed
			if pub.TargetEffectiveStatus == domaindelivery.ChannelEffectivePendingAck {
				failChannelPublication(&pub, dispatchErr)
			}
		}
		updated, err := repo.UpdateChannelPublication(ctx, pub)
		if !errors.Is(err, apperrors.ErrConflict) {
			return updated, err
		}
		// A signed acknowledgement or probe may finish before the webhook request returns.
		pub, err = repo.GetChannelPublication(ctx, pub.ID)
		if err != nil {
			return pub, err
		}
	}
	return pub, fmt.Errorf("%w: channel publication changed while finishing webhook dispatch", apperrors.ErrConflict)
}

func (s *Service) resolveChannelSigningSecret(ctx context.Context, principal domainidentity.Principal, ref string) (string, error) {
	if ref != "" && s.channelSecrets != nil {
		secret, err := s.channelSecrets.ResolveChannelSecret(ctx, principal, ref)
		if err == nil && secret != "" {
			return secret, nil
		}
	}
	return "", fmt.Errorf("%w: channel signing secret is unavailable", apperrors.ErrServiceUnavailable)
}

func channelSignature(secret, timestamp, event, publicationID string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = io.WriteString(mac, timestamp+"\n"+event+"\n"+publicationID+"\n")
	_, _ = mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func channelTokenHash(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

func parseChannelEndpoint(raw string) (*url.URL, error) {
	endpoint, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || endpoint.Scheme != "https" || endpoint.Hostname() == "" || endpoint.User != nil {
		return nil, fmt.Errorf("%w: channel endpoint must be HTTPS with a valid host and no credentials", apperrors.ErrInvalidArgument)
	}
	return endpoint, nil
}

func (s *Service) buildChannelHTTPClient(ctx context.Context, endpoint *url.URL, allowPrivate bool) (*http.Client, error) {
	host, port := endpoint.Hostname(), firstNonEmpty(endpoint.Port(), "443")
	if address, err := netip.ParseAddr(host); err == nil && !netguard.AllowedSourceAddress(address, nil) {
		return nil, fmt.Errorf("%w: channel endpoint address is blocked", apperrors.ErrInvalidArgument)
	}
	var client *http.Client
	var err error
	if s.channelHTTPClient != nil {
		client, err = s.channelHTTPClient(ctx, endpoint.Scheme, host, port, allowPrivate)
	} else {
		// Resolve every DNS answer and pin the approved address at the transport boundary.
		if _, err := netguard.ResolveAllowedAddress(ctx, host, nil); err != nil {
			return nil, fmt.Errorf("%w: channel endpoint could not be resolved to an allowed address", apperrors.ErrInvalidArgument)
		}
		client, err = netguard.PinnedHTTPSClient(ctx, host, port, nil, "")
	}
	if err != nil || client == nil {
		return nil, fmt.Errorf("%w: channel endpoint could not be pinned to an allowed address", apperrors.ErrInvalidArgument)
	}
	bounded := *client
	bounded.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &bounded, nil
}

func channelHTTPStatus(client *http.Client, request *http.Request) (int, error) {
	response, err := client.Do(request)
	if err != nil {
		return 0, fmt.Errorf("%w: channel HTTP request failed", apperrors.ErrServiceUnavailable)
	}
	defer func() { _ = response.Body.Close() }()
	return response.StatusCode, nil
}

func (s *Service) AcknowledgeChannelPublication(ctx context.Context, publicationID, ackToken, signatureHeader string, rawBody []byte, input domaindelivery.ChannelAckInput) (domaindelivery.ChannelPublication, error) {
	if err := domaindelivery.ValidateChannelAckInput(input); err != nil {
		return domaindelivery.ChannelPublication{}, err
	}
	repo, err := s.channelPublicationRepo()
	if err != nil {
		return domaindelivery.ChannelPublication{}, err
	}
	actor := domainidentity.Principal{}
	for range 3 {
		pub, err := s.acknowledgeChannelPublicationOnce(ctx, actor, repo, strings.TrimSpace(publicationID), ackToken, signatureHeader, rawBody, input)
		if err == nil {
			s.recordArtifactAction(ctx, actor, "delivery.channel.ack", "ChannelPublication", pub.ID)
			return pub, nil
		}
		if !errors.Is(err, errChannelAckConcurrentUpdate) {
			return pub, err
		}
	}
	return domaindelivery.ChannelPublication{}, fmt.Errorf("%w: channel publication changed while acknowledging webhook", apperrors.ErrConflict)
}

var errChannelAckConcurrentUpdate = errors.New("channel acknowledgement concurrent update")

func (s *Service) acknowledgeChannelPublicationOnce(ctx context.Context, actor domainidentity.Principal, repo channelPublicationRepository, publicationID, ackToken, signatureHeader string, rawBody []byte, input domaindelivery.ChannelAckInput) (domaindelivery.ChannelPublication, error) {
	pub, err := repo.GetChannelPublication(ctx, publicationID)
	if err != nil {
		return domaindelivery.ChannelPublication{}, err
	}
	if err := requirePendingChannelAck(pub); err != nil {
		return domaindelivery.ChannelPublication{}, err
	}
	if err := s.authenticateChannelAck(ctx, actor, pub, ackToken, signatureHeader, rawBody); err != nil {
		return domaindelivery.ChannelPublication{}, err
	}
	if err := applyChannelAck(&pub, input, ackToken); err != nil {
		return domaindelivery.ChannelPublication{}, err
	}
	pub, err = repo.UpdateChannelPublication(ctx, pub)
	if errors.Is(err, apperrors.ErrConflict) {
		return pub, errChannelAckConcurrentUpdate
	}
	return pub, err
}

func requirePendingChannelAck(pub domaindelivery.ChannelPublication) error {
	if pub.TargetEffectiveStatus != domaindelivery.ChannelEffectivePendingAck {
		return fmt.Errorf("%w: channel publication is not pending acknowledgement", apperrors.ErrConflict)
	}
	return nil
}

func (s *Service) authenticateChannelAck(ctx context.Context, actor domainidentity.Principal, pub domaindelivery.ChannelPublication, token, signature string, rawBody []byte) error {
	if pub.AckTokenHash == "" || token == "" || subtle.ConstantTimeCompare([]byte(channelTokenHash(token)), []byte(pub.AckTokenHash)) != 1 {
		return apperrors.ErrUnauthorized
	}
	now := time.Now().UTC()
	expiresAt, err := time.Parse(time.RFC3339Nano, metadataString(pub.Metadata, channelAckExpiryKey))
	if pub.AckSecretRef == "" || err != nil || !now.Before(expiresAt) {
		return apperrors.ErrUnauthorized
	}
	timestamp, signature, valid := parseChannelAckSignature(signature, now)
	if !valid {
		return apperrors.ErrUnauthorized
	}
	secret, err := s.resolveChannelSigningSecret(ctx, actor, pub.AckSecretRef)
	if err != nil || !hmac.Equal([]byte(signature), []byte(channelSignature(secret, timestamp, channelAckEvent, pub.ID, rawBody))) {
		return apperrors.ErrUnauthorized
	}
	return nil
}

func parseChannelAckSignature(header string, now time.Time) (string, string, bool) {
	// The callback transport forwards one signature header; carry the signed timestamp in that header.
	timestampField, signature, _ := strings.Cut(header, ",")
	timestamp, ok := strings.CutPrefix(timestampField, "t=")
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	if !ok || err != nil || strconv.FormatInt(seconds, 10) != timestamp {
		return "", "", false
	}
	window := int64(channelAckTimeWindow / time.Second)
	return timestamp, signature, seconds >= now.Unix()-window && seconds <= now.Unix()+window
}

func applyChannelAck(pub *domaindelivery.ChannelPublication, input domaindelivery.ChannelAckInput, token string) error {
	for _, value := range []string{input.ExternalReferenceID, input.ExternalURL, input.DownloadURL, input.PreviewURL} {
		if strings.Contains(value, token) {
			return fmt.Errorf("%w: acknowledgement receipt contains its authentication token", apperrors.ErrInvalidArgument)
		}
	}
	pub.TargetEffectiveStatus = strings.TrimSpace(input.Status)
	if pub.TargetEffectiveStatus == domaindelivery.ChannelEffectivePublishedVisible {
		markChannelVisible(pub, time.Now().UTC())
	}
	if status := strings.TrimSpace(input.VerificationStatus); status != "" {
		pub.VerificationStatus = status
	}
	pub.ExternalReferenceID = strings.TrimSpace(input.ExternalReferenceID)
	pub.ExternalURL = strings.TrimSpace(input.ExternalURL)
	pub.DownloadURL = strings.TrimSpace(input.DownloadURL)
	pub.PreviewURL = strings.TrimSpace(input.PreviewURL)
	pub.ErrorMessage = strings.ReplaceAll(strings.TrimSpace(input.ErrorMessage), token, "[redacted]")
	pub.AckTokenHash = ""
	return nil
}

func (s *Service) ReprobeChannelPublication(ctx context.Context, principal domainidentity.Principal, publicationID string) (domaindelivery.ChannelPublication, error) {
	repo, pub, err := s.scopedChannelPublication(ctx, principal, publicationID, appaccess.PermDeliveryReleasesTrigger)
	if err != nil {
		return pub, err
	}
	if strings.TrimSpace(pub.ProbeURL) == "" {
		return domaindelivery.ChannelPublication{}, fmt.Errorf("%w: publication has no probeUrl configured", apperrors.ErrInvalidArgument)
	}
	if err := requirePendingChannelAck(pub); err != nil {
		return domaindelivery.ChannelPublication{}, err
	}
	binding, err := s.catalog.GetApplicationEnvironment(ctx, principal, pub.ApplicationEnvironmentID)
	if err != nil {
		return domaindelivery.ChannelPublication{}, err
	}
	expected, allowPrivate := channelProbePolicy(binding.Targets, pub.TargetID)
	status, verified, probeErr := s.probeChannelEndpoint(ctx, pub, expected, allowPrivate)
	now := time.Now().UTC()
	pub.LastProbeAt = &now
	switch {
	case probeErr != nil:
		pub.ErrorMessage = probeErr.Error()
	case status != expected || status < 200 || status > 299:
		pub.ErrorMessage = fmt.Sprintf("channel probe returned HTTP %d, expected %d", status, expected)
	case !verified:
		pub.ErrorMessage = "channel probe did not provide matching publication evidence"
	default:
		markChannelVisible(&pub, now)
	}
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	pub, err = repo.UpdateChannelPublication(saveCtx, pub)
	if err != nil {
		return domaindelivery.ChannelPublication{}, err
	}
	s.recordArtifactAction(saveCtx, principal, "delivery.channel.reprobe", "ChannelPublication", pub.ID)
	return pub, probeErr
}

func channelProbePolicy(targets []domaincatalog.ReleaseTarget, targetID string) (int, bool) {
	for _, target := range targets {
		cfg := target.ArtifactPublish
		if target.ID == targetID && cfg != nil {
			if cfg.ProbeExpectedStatus != 0 {
				return cfg.ProbeExpectedStatus, cfg.AllowPrivateNetwork
			}
			return http.StatusOK, cfg.AllowPrivateNetwork
		}
	}
	return http.StatusOK, false
}

func (s *Service) probeChannelEndpoint(ctx context.Context, pub domaindelivery.ChannelPublication, expected int, allowPrivate bool) (int, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, channelHTTPTimeout)
	defer cancel()
	endpoint, err := parseChannelEndpoint(pub.ProbeURL)
	if err != nil {
		return 0, false, err
	}
	client, err := s.buildChannelHTTPClient(ctx, endpoint, allowPrivate)
	if err != nil {
		return 0, false, err
	}
	defer client.CloseIdleConnections()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return 0, false, fmt.Errorf("%w: invalid channel probe request", apperrors.ErrInvalidArgument)
	}
	response, err := client.Do(request)
	if err != nil {
		return 0, false, fmt.Errorf("%w: channel HTTP request failed", apperrors.ErrServiceUnavailable)
	}
	defer func() { _ = response.Body.Close() }()
	status := response.StatusCode
	if status != expected || status < 200 || status > 299 {
		return status, false, nil
	}
	return status, channelProbeMatches(response, pub), nil
}

type channelProbeEvidence struct {
	PublicationID  string `json:"publicationId"`
	Version        string `json:"version"`
	ManifestDigest string `json:"manifestDigest"`
	SHA256         string `json:"sha256"`
}

func channelProbeMatches(response *http.Response, pub domaindelivery.ChannelPublication) bool {
	evidence := channelProbeEvidence{
		PublicationID:  response.Header.Get("X-Soha-Publication-Id"),
		Version:        response.Header.Get("X-Soha-Version"),
		ManifestDigest: response.Header.Get("X-Soha-Manifest-Digest"),
	}
	if evidence == (channelProbeEvidence{}) {
		body, err := io.ReadAll(io.LimitReader(response.Body, maxChannelProbeBody+1))
		if err != nil || len(body) > maxChannelProbeBody || json.Unmarshal(body, &evidence) != nil {
			return false
		}
	}
	return evidence != (channelProbeEvidence{}) &&
		(evidence.PublicationID == "" || evidence.PublicationID == pub.ID) &&
		(evidence.Version == "" || evidence.Version == pub.Version) &&
		(evidence.ManifestDigest == "" || traceDigestMatches(evidence.ManifestDigest, pub.ManifestDigest)) &&
		(evidence.SHA256 == "" || traceDigestMatches(evidence.SHA256, pub.ManifestDigest))
}

func (s *Service) dispatchChannelWithdrawWebhook(ctx context.Context, principal domainidentity.Principal, pub domaindelivery.ChannelPublication, cfg *sohaapi.ArtifactPublishConfiguration, reason string, withdrawnAt time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, channelHTTPTimeout)
	defer cancel()
	var cfgWithdrawURL, cfgWebhookURL, cfgSecretRef string
	var cfgAllowHosts []string
	var allowPrivate bool
	if cfg != nil {
		cfgWithdrawURL = strings.TrimSpace(cfg.WithdrawWebhookURL)
		cfgWebhookURL = strings.TrimSpace(cfg.WebhookURL)
		cfgSecretRef = strings.TrimSpace(cfg.WebhookSecretRef)
		cfgAllowHosts = cfg.AllowedWebhookHosts
		allowPrivate = cfg.AllowPrivateNetwork
	}
	rawEndpoint := firstNonEmpty(
		cfgWithdrawURL,
		metadataString(pub.Metadata, "withdrawWebhookUrl"),
		cfgWebhookURL,
		metadataString(pub.Metadata, "webhookUrl"),
	)
	endpoint, err := parseChannelEndpoint(rawEndpoint)
	if err != nil {
		return err
	}
	allowHosts := cfgAllowHosts
	if len(allowHosts) == 0 {
		allowHosts = metadataStringSlice(pub.Metadata, "allowedWebhookHosts")
	}
	if len(allowHosts) > 0 && !slices.ContainsFunc(allowHosts, func(host string) bool {
		return strings.EqualFold(strings.TrimSpace(host), endpoint.Hostname())
	}) {
		return fmt.Errorf("%w: withdraw webhook hostname is outside the channel allowlist", apperrors.ErrAccessDenied)
	}
	client, err := s.buildChannelHTTPClient(ctx, endpoint, allowPrivate)
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()
	secretRef := firstNonEmpty(cfgSecretRef, pub.AckSecretRef)
	secret, err := s.resolveChannelSigningSecret(ctx, principal, secretRef)
	if err != nil {
		return err
	}
	body, err := json.Marshal(channelWithdrawWebhookPayload{
		PublicationID:            pub.ID,
		ApplicationID:            pub.ApplicationID,
		ApplicationEnvironmentID: pub.ApplicationEnvironmentID,
		ChannelKey:               pub.ChannelKey,
		Version:                  pub.Version,
		ManifestDigest:           pub.ManifestDigest,
		ExternalReferenceID:      pub.ExternalReferenceID,
		Reason:                   reason,
		WithdrawnAt:              withdrawnAt,
	})
	if err != nil {
		return fmt.Errorf("%w: could not encode channel withdraw webhook", apperrors.ErrInvalidArgument)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("%w: invalid withdraw webhook request", apperrors.ErrInvalidArgument)
	}
	timestamp := strconv.FormatInt(withdrawnAt.Unix(), 10)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Soha-Event", channelWithdrawEvent)
	request.Header.Set("X-Soha-Publication-Id", pub.ID)
	request.Header.Set("X-Soha-Timestamp", timestamp)
	request.Header.Set("X-Soha-Signature-256", channelSignature(secret, timestamp, channelWithdrawEvent, pub.ID, body))
	status, err := channelHTTPStatus(client, request)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("%w: channel withdraw webhook returned HTTP %d", apperrors.ErrServiceUnavailable, status)
	}
	return nil
}

func metadataStringSlice(meta map[string]any, key string) []string {
	if meta == nil {
		return nil
	}
	switch value := meta[key].(type) {
	case []string:
		return slices.Clone(value)
	case []any:
		out := make([]string, 0, len(value))
		for _, item := range value {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	default:
		return nil
	}
}
