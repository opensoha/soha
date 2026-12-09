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
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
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

const channelHTTPTimeout = 20 * time.Second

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

func (s *Service) dispatchChannelWebhook(ctx context.Context, principal domainidentity.Principal, pub *domaindelivery.ChannelPublication, cfg *sohaapi.ArtifactPublishConfiguration, releaseNotes string) error {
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
		ReleaseNotes: releaseNotes, AckCallbackPath: "/api/v1/delivery/channel-publications/" + pub.ID + "/ack", AckToken: token,
	})
	if err != nil {
		return fmt.Errorf("%w: could not encode channel webhook", apperrors.ErrInvalidArgument)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("%w: invalid webhook request", apperrors.ErrInvalidArgument)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Soha-Event", "delivery.channel.publish")
	request.Header.Set("X-Soha-Publication-Id", pub.ID)
	if secret != "" {
		request.Header.Set("X-Soha-Signature-256", channelSignature(secret, body))
	}
	status, err := channelHTTPStatus(client, request)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("%w: channel webhook returned HTTP %d", apperrors.ErrServiceUnavailable, status)
	}
	pub.ExecutionStatus, pub.TargetEffectiveStatus = domaindelivery.ChannelExecutionCompleted, domaindelivery.ChannelEffectivePendingAck
	pub.AckTokenHash, pub.AckSecretRef, pub.ProbeURL = channelTokenHash(token), secretRef, strings.TrimSpace(cfg.ProbeURL)
	return nil
}

func (s *Service) resolveChannelSigningSecret(ctx context.Context, principal domainidentity.Principal, ref string) (string, error) {
	if ref == "" {
		return "", nil
	}
	if s.channelSecrets != nil {
		secret, err := s.channelSecrets.ResolveChannelSecret(ctx, principal, ref)
		if err == nil && secret != "" {
			return secret, nil
		}
	}
	return "", fmt.Errorf("%w: channel signing secret is unavailable", apperrors.ErrServiceUnavailable)
}

func channelSignature(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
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
	defer response.Body.Close()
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
	pub, err := repo.GetChannelPublication(ctx, strings.TrimSpace(publicationID))
	if err != nil {
		return domaindelivery.ChannelPublication{}, err
	}
	if err := requirePendingChannelAck(pub); err != nil {
		return domaindelivery.ChannelPublication{}, err
	}
	actor := domainidentity.Principal{}
	if err := s.authenticateChannelAck(ctx, actor, pub, ackToken, signatureHeader, rawBody); err != nil {
		return domaindelivery.ChannelPublication{}, err
	}
	if err := applyChannelAck(&pub, input, ackToken); err != nil {
		return domaindelivery.ChannelPublication{}, err
	}
	pub, err = repo.UpdateChannelPublication(ctx, pub)
	if err == nil {
		s.recordArtifactAction(ctx, actor, "delivery.channel.ack", "ChannelPublication", pub.ID)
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
	if pub.AckSecretRef != "" {
		secret, err := s.resolveChannelSigningSecret(ctx, actor, pub.AckSecretRef)
		if err != nil || !hmac.Equal([]byte(signature), []byte(channelSignature(secret, rawBody))) {
			return apperrors.ErrUnauthorized
		}
	}
	return nil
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
	status, probeErr := s.probeChannelEndpoint(ctx, pub.ProbeURL, allowPrivate)
	now := time.Now().UTC()
	pub.LastProbeAt = &now
	switch {
	case probeErr != nil:
		pub.ErrorMessage = probeErr.Error()
	case status == expected:
		markChannelVisible(&pub, now)
	default:
		pub.ErrorMessage = fmt.Sprintf("channel probe returned HTTP %d, expected %d", status, expected)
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

func (s *Service) probeChannelEndpoint(ctx context.Context, raw string, allowPrivate bool) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, channelHTTPTimeout)
	defer cancel()
	endpoint, err := parseChannelEndpoint(raw)
	if err != nil {
		return 0, err
	}
	client, err := s.buildChannelHTTPClient(ctx, endpoint, allowPrivate)
	if err != nil {
		return 0, err
	}
	defer client.CloseIdleConnections()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return 0, fmt.Errorf("%w: invalid channel probe request", apperrors.ErrInvalidArgument)
	}
	return channelHTTPStatus(client, request)
}
