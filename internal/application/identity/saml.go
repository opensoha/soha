package identity

import (
	"context"
	"crypto/sha256"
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
	deferLink := linkUserID != "" && domainidentity.FederationActorUserIDFromContext(ctx) == ""
	if deferLink {
		if expected, _ := state.Payload["txHash"].(string); strings.TrimSpace(expected) == "" {
			return "", fmt.Errorf("%w: SAML account link is not bound to a browser transaction", apperrors.ErrUnauthorized)
		}
	} else if err := verifyAccountLinkActor(ctx, state.Payload, linkUserID); err != nil {
		return "", err
	}
	provider, err := s.resolveLoginProvider(ctx, providerID)
	if err != nil || !provider.Enabled || provider.Type != "saml" {
		return "", fmt.Errorf("%w: saml login provider is unavailable", apperrors.ErrNotFound)
	}
	assertion, err := s.consumeSAMLAssertion(ctx, provider, encodedResponse, state.Payload)
	if err != nil {
		return "", err
	}
	completion, err := desktopCompletionFromState(state.Payload)
	if err != nil {
		return "", err
	}
	profile := samlProfile(provider, assertion)
	if deferLink {
		return s.stageSAMLAccountLink(ctx, provider.ID, linkUserID, completion.ReturnTo, profile)
	}
	if linkUserID != "" {
		return s.finishSAMLAccountLink(ctx, provider, linkUserID, completion.ReturnTo, profile)
	}
	var principal domainidentity.Principal
	err = s.withSAMLIdentityTransaction(ctx, provider.ID, profile.ID, func(ctx context.Context) error {
		var err error
		principal, err = s.reconcileExternalUser(ctx, provider, profile)
		return err
	})
	if err != nil {
		return "", err
	}
	redirectURL, _, err := s.completeFederatedLogin(ctx, principal, provider, completion)
	return redirectURL, err
}

func (s *Service) consumeSAMLAssertion(ctx context.Context, provider domainsettings.LoginProviderSettings, encodedResponse string, payload map[string]any) (SAMLAssertion, error) {
	requestID, _ := payload["requestId"].(string)
	assertion, err := s.saml.Validate(ctx, provider, encodedResponse, requestID)
	if err != nil {
		return SAMLAssertion{}, fmt.Errorf("%w: invalid saml response", apperrors.ErrUnauthorized)
	}
	if strings.TrimSpace(assertion.ID) == "" || strings.TrimSpace(assertion.Subject) == "" {
		return SAMLAssertion{}, fmt.Errorf("%w: saml assertion subject is missing", apperrors.ErrUnauthorized)
	}
	replayTTL := samlAssertionReplayExpiry(assertion.NotOnOrAfter, time.Now().UTC())
	scopedReplayKey := "saml_assertion:" + provider.ID + ":" + assertion.ID
	if err := s.ephemeralTokens.CreateEphemeralToken(ctx, domainidentity.EphemeralToken{
		Token:     scopedReplayKey,
		Kind:      samlAssertionKind,
		Payload:   map[string]any{"providerId": provider.ID},
		ExpiresAt: replayTTL,
	}); err != nil {
		return SAMLAssertion{}, fmt.Errorf("%w: saml assertion was already consumed", apperrors.ErrUnauthorized)
	}
	return assertion, nil
}

func (s *Service) stageSAMLAccountLink(ctx context.Context, providerID, userID, returnTo string, profile genericProfile) (string, error) {
	ticket := uuid.NewString()
	err := s.ephemeralTokens.CreateEphemeralToken(ctx, domainidentity.EphemeralToken{
		Token: ticket, Kind: samlLinkTicketKind, ExpiresAt: time.Now().UTC().Add(2 * time.Minute),
		Payload: map[string]any{
			"providerId": providerID, "userId": userID, "returnTo": returnTo,
			"subject": profile.ID, "profile": profile.Raw,
		},
	})
	if err != nil {
		return "", fmt.Errorf("store SAML link ticket: %w", err)
	}
	return "/api/v1/auth/login/" + url.PathEscape(providerID) + "/callback?saml_link_ticket=" + url.QueryEscape(ticket), nil
}

func (s *Service) CompleteSAMLAccountLink(ctx context.Context, providerID, ticket string, principal domainidentity.Principal) (string, error) {
	if principal.UserID == "" {
		return "", fmt.Errorf("%w: sign in to complete SAML account linking", apperrors.ErrUnauthorized)
	}
	pending, err := s.ephemeralTokens.GetEphemeralToken(ctx, ticket, samlLinkTicketKind)
	if err != nil {
		return "", fmt.Errorf("%w: SAML link ticket is missing or expired", apperrors.ErrUnauthorized)
	}
	if pending.Payload["providerId"] != providerID || pending.Payload["userId"] != principal.UserID {
		return "", fmt.Errorf("%w: SAML account link must be completed by the initiating user", apperrors.ErrAccessDenied)
	}
	provider, err := s.resolveLoginProvider(ctx, providerID)
	if err != nil || !provider.Enabled || provider.Type != "saml" {
		return "", fmt.Errorf("%w: saml login provider is unavailable", apperrors.ErrNotFound)
	}
	subject, _ := pending.Payload["subject"].(string)
	returnTo, _ := pending.Payload["returnTo"].(string)
	profile, _ := pending.Payload["profile"].(map[string]any)
	redirect, err := linkedIdentityRedirect(returnTo, providerID)
	if err != nil {
		return "", err
	}
	err = s.withSAMLIdentityTransaction(ctx, providerID, subject, func(ctx context.Context) error {
		if _, err := s.ephemeralTokens.ConsumeEphemeralToken(ctx, ticket, samlLinkTicketKind); err != nil {
			return fmt.Errorf("%w: SAML link ticket is missing or expired", apperrors.ErrUnauthorized)
		}
		return s.linkSAMLIdentity(ctx, principal.UserID, provider, genericProfile{ID: subject, Raw: profile})
	})
	return redirect, err
}

func (s *Service) finishSAMLAccountLink(ctx context.Context, provider domainsettings.LoginProviderSettings, userID, returnTo string, profile genericProfile) (string, error) {
	redirect, err := linkedIdentityRedirect(returnTo, provider.ID)
	if err != nil {
		return "", err
	}
	err = s.withSAMLIdentityTransaction(ctx, provider.ID, profile.ID, func(ctx context.Context) error {
		return s.linkSAMLIdentity(ctx, userID, provider, profile)
	})
	return redirect, err
}

func (s *Service) linkSAMLIdentity(ctx context.Context, userID string, provider domainsettings.LoginProviderSettings, profile genericProfile) error {
	if _, err := s.requireActiveAuthzState(ctx, userID); err != nil {
		return err
	}
	return s.linkExternalIdentity(ctx, userID, provider, profile)
}

func (s *Service) withSAMLIdentityTransaction(ctx context.Context, providerID, subject string, apply func(context.Context) error) error {
	store, ok := s.ephemeralTokens.(interface {
		WithinCLITransaction(context.Context, func(context.Context) error) error
	})
	if !ok {
		return fmt.Errorf("%w: SAML identity transactions are unavailable", apperrors.ErrUnsupportedOperation)
	}
	// The unique token row serializes ownership changes across SAML logins and links.
	lockID := fmt.Sprintf("saml_identity:%x", sha256.Sum256([]byte(url.QueryEscape(providerID)+":"+subject)))
	return store.WithinCLITransaction(ctx, func(ctx context.Context) error {
		if err := s.ephemeralTokens.CreateEphemeralToken(ctx, domainidentity.EphemeralToken{
			Token: lockID, Kind: samlIdentityLockKind, ExpiresAt: time.Now().UTC().Add(24 * time.Hour),
		}); err != nil {
			return err
		}
		if err := apply(ctx); err != nil {
			return err
		}
		_, err := s.ephemeralTokens.ConsumeEphemeralToken(ctx, lockID, samlIdentityLockKind)
		return err
	})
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
	samlStateKind        = "saml_state"
	samlAssertionKind    = "saml_assertion"
	samlPostFormKind     = "saml_post_form"
	samlLinkTicketKind   = "saml_link_ticket"
	samlIdentityLockKind = "saml_identity_lock"
)
