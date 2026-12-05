package identity

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainsettings "github.com/opensoha/soha/internal/domain/settings"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type SAMLAuthnRequest struct {
	ID             string
	RedirectURL    string
	POSTActionURL  string
	EncodedRequest string
	RelayState     string
}

type SAMLAssertion struct {
	ID           string
	Subject      string
	NotOnOrAfter time.Time
	Attributes   map[string][]string
}

type SAMLLoginRuntime interface {
	Begin(context.Context, domainsettings.LoginProviderSettings, string) (SAMLAuthnRequest, error)
	Validate(context.Context, domainsettings.LoginProviderSettings, string, string) (SAMLAssertion, error)
	Metadata(context.Context, domainsettings.LoginProviderSettings) ([]byte, error)
}

func (s *Service) beginSAMLLogin(ctx context.Context, provider domainsettings.LoginProviderSettings, returnTo, linkUserID string, desktop *desktopAuthCompletion) (string, error) {
	if s.saml == nil {
		return "", fmt.Errorf("%w: saml login runtime is not enabled", apperrors.ErrUnsupportedOperation)
	}
	state := uuid.NewString()
	request, err := s.saml.Begin(ctx, provider, state)
	if err != nil {
		return "", fmt.Errorf("build saml authn request: %w", err)
	}
	hasRedirect := strings.TrimSpace(request.RedirectURL) != ""
	hasPost := strings.TrimSpace(request.POSTActionURL) != "" && strings.TrimSpace(request.EncodedRequest) != ""
	if strings.TrimSpace(request.ID) == "" || (!hasRedirect && !hasPost) {
		return "", fmt.Errorf("%w: saml runtime returned an invalid authn request", apperrors.ErrInvalidArgument)
	}
	if err := s.ephemeralTokens.CreateEphemeralToken(ctx, domainidentity.EphemeralToken{
		Token: state,
		Kind:  samlStateKind,
		Payload: loginStatePayload(map[string]any{
			"txHash":     strings.TrimSpace(domainidentity.FederationTxHashFromContext(ctx)),
			"providerId": provider.ID,
			"type":       provider.Type,
			"linkUserId": linkUserID,
			"requestId":  request.ID,
		}, returnTo, desktop),
		ExpiresAt: time.Now().UTC().Add(10 * time.Minute),
	}); err != nil {
		return "", fmt.Errorf("store saml state: %w", err)
	}
	if hasRedirect {
		return request.RedirectURL, nil
	}
	postToken := uuid.NewString()
	relay := request.RelayState
	if relay == "" {
		relay = state
	}
	if err := s.ephemeralTokens.CreateEphemeralToken(ctx, domainidentity.EphemeralToken{
		Token: postToken,
		Kind:  samlPostFormKind,
		Payload: map[string]any{
			"providerId":     provider.ID,
			"actionUrl":      request.POSTActionURL,
			"encodedRequest": request.EncodedRequest,
			"relayState":     relay,
		},
		ExpiresAt: time.Now().UTC().Add(2 * time.Minute),
	}); err != nil {
		return "", fmt.Errorf("store saml post form: %w", err)
	}
	return "/api/v1/auth/login/" + url.PathEscape(provider.ID) + "/start?post_token=" + url.QueryEscape(postToken), nil
}

func (s *Service) ConsumeSAMLPostLoginForm(ctx context.Context, providerID, postToken string) (domainidentity.SAMLPostLoginForm, error) {
	tok, err := s.ephemeralTokens.ConsumeEphemeralToken(ctx, strings.TrimSpace(postToken), samlPostFormKind)
	if err != nil {
		return domainidentity.SAMLPostLoginForm{}, fmt.Errorf("%w: saml post login form is missing or expired", apperrors.ErrUnauthorized)
	}
	storedProvider, _ := tok.Payload["providerId"].(string)
	if storedProvider != strings.TrimSpace(providerID) {
		return domainidentity.SAMLPostLoginForm{}, fmt.Errorf("%w: saml post login provider mismatch", apperrors.ErrUnauthorized)
	}
	actionURL, _ := tok.Payload["actionUrl"].(string)
	encoded, _ := tok.Payload["encodedRequest"].(string)
	relay, _ := tok.Payload["relayState"].(string)
	if actionURL == "" || encoded == "" {
		return domainidentity.SAMLPostLoginForm{}, fmt.Errorf("%w: saml post login payload is incomplete", apperrors.ErrUnauthorized)
	}
	return domainidentity.SAMLPostLoginForm{ActionURL: actionURL, EncodedRequest: encoded, RelayState: relay}, nil
}

func (s *Service) HandleSAMLResponse(ctx context.Context, providerID, encodedResponse, relayState string) (string, error) {
	if s.saml == nil {
		return "", fmt.Errorf("%w: saml login runtime is not enabled", apperrors.ErrUnsupportedOperation)
	}
	if strings.TrimSpace(encodedResponse) == "" || strings.TrimSpace(relayState) == "" {
		return "", fmt.Errorf("%w: SAMLResponse and RelayState are required", apperrors.ErrInvalidArgument)
	}
	state, err := s.ephemeralTokens.ConsumeEphemeralToken(ctx, relayState, samlStateKind)
	if err != nil {
		return "", fmt.Errorf("%w: saml request is unknown or expired", apperrors.ErrUnauthorized)
	}
	if err := verifyFederationTxBinding(ctx, state.Payload); err != nil {
		return "", err
	}
	if stateProviderID, _ := state.Payload["providerId"].(string); stateProviderID != providerID {
		return "", fmt.Errorf("%w: saml provider mismatch", apperrors.ErrUnauthorized)
	}
	linkUserID, _ := state.Payload["linkUserId"].(string)
	if err := verifyAccountLinkActor(ctx, state.Payload, linkUserID); err != nil {
		return "", err
	}
	provider, err := s.resolveLoginProvider(ctx, providerID)
	if err != nil || !provider.Enabled || provider.Type != "saml" {
		return "", fmt.Errorf("%w: saml login provider is unavailable", apperrors.ErrNotFound)
	}
	requestID, _ := state.Payload["requestId"].(string)
	assertion, err := s.saml.Validate(ctx, provider, encodedResponse, requestID)
	if err != nil {
		return "", fmt.Errorf("%w: invalid saml response", apperrors.ErrUnauthorized)
	}
	if strings.TrimSpace(assertion.ID) == "" || strings.TrimSpace(assertion.Subject) == "" {
		return "", fmt.Errorf("%w: saml assertion subject is missing", apperrors.ErrUnauthorized)
	}
	replayTTL := samlAssertionReplayExpiry(assertion.NotOnOrAfter, time.Now().UTC())
	scopedReplayKey := "saml_assertion:" + provider.ID + ":" + assertion.ID
	if err := s.ephemeralTokens.CreateEphemeralToken(ctx, domainidentity.EphemeralToken{
		Token:     scopedReplayKey,
		Kind:      samlAssertionKind,
		Payload:   map[string]any{"providerId": provider.ID},
		ExpiresAt: replayTTL,
	}); err != nil {
		return "", fmt.Errorf("%w: saml assertion was already consumed", apperrors.ErrUnauthorized)
	}
	completion, err := desktopCompletionFromState(state.Payload)
	if err != nil {
		return "", err
	}
	profile := samlProfile(provider, assertion)
	if linkUserID, _ := state.Payload["linkUserId"].(string); strings.TrimSpace(linkUserID) != "" {
		if err := s.linkExternalIdentity(ctx, linkUserID, provider, profile); err != nil {
			return "", err
		}
		return linkedIdentityRedirect(completion.ReturnTo, provider.ID)
	}
	principal, err := s.reconcileExternalUser(ctx, provider, profile)
	if err != nil {
		return "", err
	}
	redirectURL, _, err := s.completeFederatedLogin(ctx, principal, provider, completion)
	return redirectURL, err
}

func samlAssertionReplayExpiry(notOnOrAfter, now time.Time) time.Time {
	minExpiry := now.Add(10 * time.Minute)
	maxExpiry := now.Add(24 * time.Hour)
	if notOnOrAfter.IsZero() {
		return now.Add(12 * time.Hour)
	}
	target := notOnOrAfter.UTC().Add(5 * time.Minute)
	if target.Before(minExpiry) {
		return minExpiry
	}
	if target.After(maxExpiry) {
		return maxExpiry
	}
	return target
}

func (s *Service) SAMLMetadata(ctx context.Context, providerID string) ([]byte, error) {
	if s.saml == nil {
		return nil, fmt.Errorf("%w: saml login runtime is not enabled", apperrors.ErrUnsupportedOperation)
	}
	// Allow downloading SP metadata even while the SAML login source is disabled
	// so administrators can register Soha on the IdP before activating the source.
	provider, err := s.resolveLoginProvider(ctx, providerID)
	if err != nil || provider.Type != "saml" {
		return nil, fmt.Errorf("%w: saml login provider is unavailable", apperrors.ErrNotFound)
	}
	return s.saml.Metadata(ctx, provider)
}

func samlProfile(provider domainsettings.LoginProviderSettings, assertion SAMLAssertion) genericProfile {
	first := func(name string) string {
		if strings.TrimSpace(name) == "" {
			return ""
		}
		values := assertion.Attributes[name]
		if len(values) == 0 {
			return ""
		}
		return strings.TrimSpace(values[0])
	}
	emailField := firstNonEmpty(provider.EmailField, "email")
	nameField := firstNonEmpty(provider.UserNameField, "displayName", "name")
	userID := assertion.Subject
	if customID := first(provider.UserIDField); customID != "" {
		userID = customID
	}
	raw := make(map[string]any, len(assertion.Attributes)+1)
	raw["subject"] = assertion.Subject
	for name, values := range assertion.Attributes {
		raw[name] = append([]string(nil), values...)
	}
	return genericProfile{ID: userID, Email: first(emailField), Name: first(nameField), Raw: raw, Provider: provider.ID}
}

const (
	samlStateKind     = "saml_state"
	samlAssertionKind = "saml_assertion"
	samlPostFormKind  = "saml_post_form"
)
