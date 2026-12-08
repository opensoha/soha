package identityprovider

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	domainportal "github.com/opensoha/soha/internal/domain/providerportal"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/keyring"
	"github.com/opensoha/soha/internal/platform/secretcrypto"
)

const (
	SAMLNameIDFormatEmail       = "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress"
	SAMLNameIDFormatPersistent  = "urn:oasis:names:tc:SAML:2.0:nameid-format:persistent"
	SAMLNameIDFormatTransient   = "urn:oasis:names:tc:SAML:2.0:nameid-format:transient"
	SAMLNameIDFormatUnspecified = "urn:oasis:names:tc:SAML:1.1:nameid-format:unspecified"

	// #nosec G101 -- SAML 2.0 standard AuthnContext / Status URN constants, not credentials.
	samlAuthnContextPassword = "urn:oasis:names:tc:SAML:2.0:ac:classes:PasswordProtectedTransport"
	samlAuthnContextMFA      = "https://refeds.org/profile/mfa"
	samlStatusResponder      = "urn:oasis:names:tc:SAML:2.0:status:Responder"
	// #nosec G101 -- SAML 2.0 standard status URN constant, not a credential.
	samlStatusNoPassive     = "urn:oasis:names:tc:SAML:2.0:status:NoPassive"
	samlStatusAuthnFailed   = "urn:oasis:names:tc:SAML:2.0:status:AuthnFailed"
	samlStatusRequestDenied = "urn:oasis:names:tc:SAML:2.0:status:RequestDenied"
)

type SAMLRequestInput struct {
	Method           string
	Encoded          string
	RelayState       string
	RawQuery         string
	MetadataURL      string
	SSOURL           string
	ServiceProvider  domainprovider.SAMLServiceProvider
	ValidatedRequest *SAMLValidatedRequest
	ReauthSatisfied  bool
}

type SAMLValidatedRequest struct {
	ID           string
	Issuer       string
	ACSURL       string
	RelayState   string
	ForceAuthn   bool
	IsPassive    bool
	NameIDPolicy string
}

type SAMLSigningMaterial struct {
	PrivateKeyPEM             string
	CertificatePEM            string
	AdditionalCertificatesPEM []string
	MetadataURL               string
	SSOURL                    string
	NameIDFormats             []string
	WantAuthnRequestsSigned   bool
}

type SAMLResponseInput struct {
	RequestID            string
	SPEntityID           string
	ACSURL               string
	NameID               string
	NameIDFormat         string
	SessionIndex         string
	AuthnInstant         time.Time
	SessionNotOnOrAfter  time.Time
	AuthnContextClassRef string
	Attributes           map[string][]string
	AttributeNameFormats map[string]string
}

type SAMLErrorResponseInput struct {
	RequestID     string
	ACSURL        string
	StatusCode    string
	SubStatusCode string
	StatusMessage string
}

type SAMLIdentityProviderRuntime interface {
	Metadata(SAMLSigningMaterial) ([]byte, error)
	ValidateRequest(SAMLSigningMaterial, SAMLRequestInput) (SAMLValidatedRequest, error)
	SignResponse(SAMLSigningMaterial, SAMLResponseInput) ([]byte, error)
}

type samlErrorResponseSigner interface {
	SignErrorResponse(SAMLSigningMaterial, SAMLErrorResponseInput) ([]byte, error)
}

type samlPendingRequestRepository interface {
	CreateSAMLPendingRequest(context.Context, domainprovider.SAMLPendingRequest) error
	ConsumeSAMLPendingRequest(context.Context, string, string, time.Time) (domainprovider.SAMLPendingRequest, error)
}

type SAMLSSOResult struct {
	ACSURL    string
	ACSOrigin string
	CSPNonce  string
	HTML      []byte
}

type SAMLPrepareResult struct {
	ResumeToken   string
	PassiveResult *SAMLSSOResult
}

func NewWithEncryptionKeysAndSAML(repo domainprovider.Repository, users UserRepository, permissions *appaccess.PermissionResolver, audit AuditRecorder, encryptionKeys keyring.Ring, runtime SAMLIdentityProviderRuntime) *Service {
	service := NewWithEncryptionKeys(repo, users, permissions, audit, encryptionKeys)
	service.saml = runtime
	return service
}

func NormalizeSAMLNameIDFormat(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	switch trimmed {
	case "", "emailAddress", SAMLNameIDFormatEmail:
		return SAMLNameIDFormatEmail, nil
	case "persistent", SAMLNameIDFormatPersistent:
		return SAMLNameIDFormatPersistent, nil
	case "transient", SAMLNameIDFormatTransient:
		return SAMLNameIDFormatTransient, nil
	case "unspecified", SAMLNameIDFormatUnspecified:
		return SAMLNameIDFormatUnspecified, nil
	default:
		return "", fmt.Errorf("%w: unsupported SAML NameIDFormat %q", apperrors.ErrInvalidArgument, trimmed)
	}
}

func (s *Service) SAMLProviderMetadata(ctx context.Context, issuer, providerID string) ([]byte, error) {
	provider, material, _, err := s.samlRuntime(ctx, issuer, providerID)
	if err != nil {
		return nil, err
	}
	if !providerEnabled(provider) {
		return nil, fmt.Errorf("%w: SAML provider is disabled", apperrors.ErrNotFound)
	}
	return s.saml.Metadata(material)
}

func (s *Service) PrepareSAMLSSOLogin(ctx context.Context, issuer, providerID string, input SAMLRequestInput) (string, error) {
	prepared, err := s.PrepareSAMLSSOLoginBound(ctx, issuer, providerID, "", input)
	if err != nil {
		return "", err
	}
	if prepared.PassiveResult != nil {
		return "", fmt.Errorf("%w: passive SAML authentication requires an existing session", apperrors.ErrUnauthorized)
	}
	return prepared.ResumeToken, nil
}

func (s *Service) PrepareSAMLSSOLoginBound(ctx context.Context, issuer, providerID, browserBindingHash string, input SAMLRequestInput) (SAMLPrepareResult, error) {
	provider, material, serviceProvider, err := s.samlRuntime(ctx, issuer, providerID)
	if err != nil {
		return SAMLPrepareResult{}, err
	}
	if !providerEnabled(provider) {
		return SAMLPrepareResult{}, fmt.Errorf("%w: SAML provider is disabled", apperrors.ErrUnauthorized)
	}
	input.MetadataURL, input.SSOURL, input.ServiceProvider = material.MetadataURL, material.SSOURL, serviceProvider
	validated, err := s.saml.ValidateRequest(material, input)
	if err != nil {
		return SAMLPrepareResult{}, fmt.Errorf("%w: invalid SAML AuthnRequest", apperrors.ErrInvalidArgument)
	}
	if validated.IsPassive {
		passiveResult, passiveErr := s.buildSAMLErrorResult(material, validated, samlStatusResponder, samlStatusNoPassive, "passive authentication requires an existing session")
		if passiveErr == nil {
			return SAMLPrepareResult{PassiveResult: &passiveResult}, nil
		}
		return SAMLPrepareResult{}, fmt.Errorf("%w: passive SAML authentication failed", apperrors.ErrUnauthorized)
	}
	repository, ok := s.repo.(samlPendingRequestRepository)
	if !ok {
		return SAMLPrepareResult{}, fmt.Errorf("%w: SAML pending request repository is not configured", apperrors.ErrUnsupportedOperation)
	}
	now := time.Now().UTC()
	token := uuid.NewString()
	validatedAt := now
	err = repository.CreateSAMLPendingRequest(ctx, domainprovider.SAMLPendingRequest{
		Token: token, ProviderID: provider.ID, Method: input.Method, Encoded: input.Encoded,
		RelayState: validated.RelayState, RawQuery: input.RawQuery,
		BrowserBindingHash: strings.TrimSpace(browserBindingHash),
		RequestID:          validated.ID,
		SPEntityID:         validated.Issuer,
		ACSURL:             validated.ACSURL,
		ForceAuthn:         validated.ForceAuthn,
		IsPassive:          validated.IsPassive,
		NameIDPolicy:       validated.NameIDPolicy,
		ValidatedAt:        &validatedAt,
		ExpiresAt:          now.Add(10 * time.Minute),
		CreatedAt:          now,
	})
	return SAMLPrepareResult{ResumeToken: token}, err
}

func (s *Service) ResumeSAMLSSO(ctx context.Context, providerID, token string) (SAMLRequestInput, error) {
	return s.ResumeSAMLSSOBound(ctx, providerID, token, "")
}

func (s *Service) ResumeSAMLSSOBound(ctx context.Context, providerID, token, browserBindingHash string) (SAMLRequestInput, error) {
	repository, ok := s.repo.(samlPendingRequestRepository)
	if !ok {
		return SAMLRequestInput{}, fmt.Errorf("%w: SAML pending request repository is not configured", apperrors.ErrUnsupportedOperation)
	}
	item, err := repository.ConsumeSAMLPendingRequest(ctx, strings.TrimSpace(token), strings.TrimSpace(providerID), time.Now().UTC())
	if err != nil {
		return SAMLRequestInput{}, err
	}
	expectedHash := strings.TrimSpace(item.BrowserBindingHash)
	if expectedHash != "" && expectedHash != strings.TrimSpace(browserBindingHash) {
		return SAMLRequestInput{}, fmt.Errorf("%w: SAML login browser session mismatch", apperrors.ErrUnauthorized)
	}
	out := SAMLRequestInput{
		Method:     item.Method,
		Encoded:    item.Encoded,
		RelayState: item.RelayState,
		RawQuery:   item.RawQuery,
	}
	if item.ValidatedAt != nil && item.RequestID != "" && item.SPEntityID != "" && item.ACSURL != "" {
		out.ValidatedRequest = &SAMLValidatedRequest{
			ID:           item.RequestID,
			Issuer:       item.SPEntityID,
			ACSURL:       item.ACSURL,
			RelayState:   item.RelayState,
			ForceAuthn:   item.ForceAuthn,
			IsPassive:    item.IsPassive,
			NameIDPolicy: item.NameIDPolicy,
		}
	}
	return out, nil
}

func (s *Service) SAMLSSO(ctx context.Context, issuer, providerID, sessionID string, principal domainidentity.Principal, input SAMLRequestInput) (SAMLSSOResult, error) {
	provider, material, serviceProvider, err := s.samlRuntime(ctx, issuer, providerID)
	if err != nil {
		return SAMLSSOResult{}, err
	}
	if !providerEnabled(provider) {
		return SAMLSSOResult{}, fmt.Errorf("%w: SAML provider is disabled", apperrors.ErrUnauthorized)
	}
	application, err := s.repo.GetProviderApplication(ctx, provider.ID)
	if err != nil {
		return SAMLSSOResult{}, err
	}
	request, err := s.resolveSAMLRequest(material, serviceProvider, input)
	if err != nil {
		return SAMLSSOResult{}, err
	}
	if request.ForceAuthn && !input.ReauthSatisfied {
		return SAMLSSOResult{}, &domainprovider.SAMLForceAuthnError{
			Reason: "SAML ForceAuthn requires fresh authentication",
			Err:    fmt.Errorf("%w: reauthentication required", apperrors.ErrUnauthorized),
		}
	}
	if err := s.validateSAMLProviderAccess(ctx, principal, application, sessionID); err != nil {
		return s.handleSAMLAccessFailure(material, request, err)
	}
	repository, ok := s.repo.(samlProviderRepository)
	if !ok {
		return SAMLSSOResult{}, fmt.Errorf("%w: SAML provider repository is not configured", apperrors.ErrUnsupportedOperation)
	}
	if err := repository.ConsumeSAMLReplayKey(ctx, provider.ID, "request", request.ID, time.Now().UTC().Add(10*time.Minute)); err != nil {
		return SAMLSSOResult{}, fmt.Errorf("%w: SAML AuthnRequest was already consumed", apperrors.ErrUnauthorized)
	}
	principal, err = s.currentApplicationAccess(ctx, principal.UserID, application, sessionID)
	if err != nil {
		return s.handleSAMLAccessFailure(material, request, err)
	}
	responseInput, err := s.buildSAMLResponseInput(ctx, provider, serviceProvider, principal, sessionID, request)
	if err != nil {
		return SAMLSSOResult{}, err
	}
	response, err := s.saml.SignResponse(material, responseInput)
	if err != nil {
		return SAMLSSOResult{}, err
	}
	if err := s.validateCurrentSAMLAccess(ctx, provider.ID, principal.UserID, sessionID); err != nil {
		return SAMLSSOResult{}, err
	}
	result, err := renderSAMLPostForm(request.ACSURL, base64.StdEncoding.EncodeToString(response), request.RelayState)
	if err != nil {
		return SAMLSSOResult{}, err
	}
	s.recordAudit(ctx, principal, "identity.saml.sso", "success", provider, domainprovider.OIDCClient{}, map[string]any{
		"applicationId":     application.ID,
		"spEntityId":        request.Issuer,
		"sessionId":         responseInput.SessionIndex,
		"platformSessionId": sessionID,
	})
	return result, nil
}

func (s *Service) resolveSAMLRequest(material SAMLSigningMaterial, serviceProvider domainprovider.SAMLServiceProvider, input SAMLRequestInput) (SAMLValidatedRequest, error) {
	if request := input.ValidatedRequest; request != nil {
		if request.ID == "" || request.Issuer == "" || request.Issuer != serviceProvider.EntityID ||
			request.ACSURL == "" || !containsString(serviceProvider.AssertionConsumerServiceURLs, request.ACSURL) {
			return SAMLValidatedRequest{}, fmt.Errorf("%w: resumed SAML request no longer matches the service provider", apperrors.ErrInvalidArgument)
		}
		return *request, nil
	}
	input.MetadataURL, input.SSOURL, input.ServiceProvider = material.MetadataURL, material.SSOURL, serviceProvider
	request, err := s.saml.ValidateRequest(material, input)
	if err != nil {
		return SAMLValidatedRequest{}, fmt.Errorf("%w: invalid SAML AuthnRequest", apperrors.ErrInvalidArgument)
	}
	return request, nil
}

func (s *Service) handleSAMLAccessFailure(material SAMLSigningMaterial, request SAMLValidatedRequest, accessErr error) (SAMLSSOResult, error) {
	if request.IsPassive {
		sub := samlStatusRequestDenied
		if errors.Is(accessErr, apperrors.ErrUnauthorized) || errors.Is(accessErr, apperrors.ErrMFARequired) {
			sub = samlStatusNoPassive
		}
		if res, err := s.buildSAMLErrorResult(material, request, samlStatusResponder, sub, "passive authentication failed"); err == nil {
			return res, nil
		}
	}
	return SAMLSSOResult{}, accessErr
}

func (s *Service) buildSAMLErrorResult(material SAMLSigningMaterial, request SAMLValidatedRequest, statusCode, subStatusCode, message string) (SAMLSSOResult, error) {
	signer, ok := s.saml.(samlErrorResponseSigner)
	if !ok {
		return SAMLSSOResult{}, apperrors.ErrUnsupportedOperation
	}
	raw, err := signer.SignErrorResponse(material, SAMLErrorResponseInput{
		RequestID:     request.ID,
		ACSURL:        request.ACSURL,
		StatusCode:    statusCode,
		SubStatusCode: subStatusCode,
		StatusMessage: message,
	})
	if err != nil {
		return SAMLSSOResult{}, err
	}
	return renderSAMLPostForm(request.ACSURL, base64.StdEncoding.EncodeToString(raw), request.RelayState)
}

func (s *Service) buildSAMLResponseInput(ctx context.Context, provider domainprovider.Provider, serviceProvider domainprovider.SAMLServiceProvider, principal domainidentity.Principal, sessionID string, request SAMLValidatedRequest) (SAMLResponseInput, error) {
	now := time.Now().UTC()
	authnInstant := now
	var sessionNotOnOrAfter time.Time
	authnContext := samlAuthnContextPassword
	if s.users != nil && strings.TrimSpace(sessionID) != "" {
		if sess, err := s.users.GetAuthSessionByID(ctx, sessionID); err == nil && sess.Status == "active" {
			if !sess.AuthenticatedAt.IsZero() {
				authnInstant = sess.AuthenticatedAt.UTC()
			} else if !sess.LastSeenAt.IsZero() {
				authnInstant = sess.LastSeenAt.UTC()
			}
			if !sess.ExpiresAt.IsZero() {
				sessionNotOnOrAfter = sess.ExpiresAt.UTC()
			}
			if metadataMFA(sess.Metadata) {
				authnContext = samlAuthnContextMFA
			}
		}
	}
	var user domainidentity.User
	if s.users != nil {
		user, _ = s.users.GetByID(ctx, principal.UserID)
	}
	nameIDFormat, err := NormalizeSAMLNameIDFormat(serviceProvider.NameIDFormat)
	if err != nil {
		nameIDFormat = SAMLNameIDFormatEmail
	}
	nameID, err := samlNameIDForSession(principal, nameIDFormat)
	if err != nil {
		return SAMLResponseInput{}, err
	}
	return SAMLResponseInput{
		RequestID:            request.ID,
		SPEntityID:           request.Issuer,
		ACSURL:               request.ACSURL,
		NameID:               nameID,
		NameIDFormat:         nameIDFormat,
		SessionIndex:         opaqueSAMLSessionIndex(provider.ID, sessionID),
		AuthnInstant:         authnInstant,
		SessionNotOnOrAfter:  sessionNotOnOrAfter,
		AuthnContextClassRef: authnContext,
		Attributes:           samlAttributesWithUser(principal, user, serviceProvider.AttributeMappings),
		AttributeNameFormats: serviceProvider.AttributeNameFormats,
	}, nil
}

func opaqueSAMLSessionIndex(providerID, sessionID string) string {
	seed := strings.TrimSpace(sessionID)
	if seed == "" {
		seed = uuid.NewString()
	}
	sum := sha256.Sum256([]byte("soha-saml-session:" + strings.TrimSpace(providerID) + ":" + seed))
	return "soha-" + hex.EncodeToString(sum[:16])
}

func renderSAMLPostForm(acsURL, encodedResponse, relayState string) (SAMLSSOResult, error) {
	nonceBytes := make([]byte, 16)
	if _, err := rand.Read(nonceBytes); err != nil {
		return SAMLSSOResult{}, fmt.Errorf("generate SAML CSP nonce: %w", err)
	}
	nonce := base64.RawURLEncoding.EncodeToString(nonceBytes)
	acsOrigin := ""
	if parsed, err := url.Parse(acsURL); err == nil && parsed.Scheme != "" && parsed.Host != "" {
		acsOrigin = parsed.Scheme + "://" + parsed.Host
	}
	var b strings.Builder
	b.WriteString(`<!doctype html><html><head><meta charset="utf-8"><title>Signing in...</title></head><body><form method="post" action="`)
	b.WriteString(html.EscapeString(acsURL))
	b.WriteString(`"><input type="hidden" name="SAMLResponse" value="`)
	b.WriteString(html.EscapeString(encodedResponse))
	b.WriteString(`">`)
	if relayState != "" {
		b.WriteString(`<input type="hidden" name="RelayState" value="`)
		b.WriteString(html.EscapeString(relayState))
		b.WriteString(`">`)
	}
	b.WriteString(`<noscript><p>JavaScript is disabled. Click Continue to complete sign-in.</p><button type="submit">Continue</button></noscript></form><script nonce="`)
	b.WriteString(html.EscapeString(nonce))
	b.WriteString(`">document.forms[0].submit();</script></body></html>`)
	return SAMLSSOResult{
		ACSURL:    acsURL,
		ACSOrigin: acsOrigin,
		CSPNonce:  nonce,
		HTML:      []byte(b.String()),
	}, nil
}

func (s *Service) samlRuntime(ctx context.Context, issuer, providerID string) (domainprovider.Provider, SAMLSigningMaterial, domainprovider.SAMLServiceProvider, error) {
	if s.saml == nil {
		return domainprovider.Provider{}, SAMLSigningMaterial{}, domainprovider.SAMLServiceProvider{}, fmt.Errorf("%w: SAML IdP runtime is not configured", apperrors.ErrUnsupportedOperation)
	}
	repository, ok := s.repo.(samlProviderRepository)
	if !ok {
		return domainprovider.Provider{}, SAMLSigningMaterial{}, domainprovider.SAMLServiceProvider{}, fmt.Errorf("%w: SAML provider repository is not configured", apperrors.ErrUnsupportedOperation)
	}
	provider, err := s.repo.GetProvider(ctx, providerID)
	if err != nil || provider.Type != domainprovider.ProviderTypeSAML {
		return domainprovider.Provider{}, SAMLSigningMaterial{}, domainprovider.SAMLServiceProvider{}, fmt.Errorf("%w: SAML provider not found", apperrors.ErrNotFound)
	}
	serviceProvider, err := repository.GetSAMLServiceProvider(ctx, provider.ID)
	if err != nil {
		return provider, SAMLSigningMaterial{}, serviceProvider, err
	}
	serviceProvider.AttributeNameFormats = samlAttributeNameFormats(provider.Config["attributeMappings"])
	key, err := repository.GetActiveSAMLSigningKey(ctx, provider.ID)
	if err != nil {
		return provider, SAMLSigningMaterial{}, serviceProvider, err
	}
	metadataKeys, err := repository.ListSAMLMetadataSigningKeys(ctx, provider.ID, time.Now().UTC())
	if err != nil {
		return provider, SAMLSigningMaterial{}, serviceProvider, err
	}
	additional := make([]string, 0, len(metadataKeys))
	for _, candidate := range metadataKeys {
		if candidate.ID != key.ID {
			additional = append(additional, candidate.CertificatePEM)
		}
	}
	privateKey, err := secretcrypto.DecryptStringWithKeyring(s.encryptionKeys, key.EncryptedPrivateKey)
	if err != nil {
		return provider, SAMLSigningMaterial{}, serviceProvider, fmt.Errorf("decrypt SAML signing key: %w", err)
	}
	nameIDFormat, _ := NormalizeSAMLNameIDFormat(serviceProvider.NameIDFormat)
	nameIDFormats := []string{nameIDFormat}
	for _, fallback := range []string{SAMLNameIDFormatEmail, SAMLNameIDFormatPersistent, SAMLNameIDFormatTransient, SAMLNameIDFormatUnspecified} {
		if !containsString(nameIDFormats, fallback) {
			nameIDFormats = append(nameIDFormats, fallback)
		}
	}
	issuer = strings.TrimRight(strings.TrimSpace(issuer), "/")
	return provider, SAMLSigningMaterial{
		PrivateKeyPEM:             privateKey,
		CertificatePEM:            key.CertificatePEM,
		AdditionalCertificatesPEM: additional,
		MetadataURL:               issuer + "/saml2/idp/" + provider.ID + "/metadata",
		SSOURL:                    issuer + "/saml2/idp/" + provider.ID + "/sso",
		NameIDFormats:             nameIDFormats,
		WantAuthnRequestsSigned:   serviceProvider.WantAuthnRequestsSigned,
	}, serviceProvider, nil
}

func (s *Service) validateCurrentSAMLAccess(ctx context.Context, providerID, userID, sessionID string) error {
	provider, err := s.repo.GetProvider(ctx, providerID)
	if err != nil {
		return err
	}
	if !providerEnabled(provider) || provider.Type != domainprovider.ProviderTypeSAML {
		return fmt.Errorf("%w: SAML provider is disabled", apperrors.ErrUnauthorized)
	}
	application, err := s.repo.GetProviderApplication(ctx, provider.ID)
	if err != nil {
		return err
	}
	_, err = s.currentApplicationAccess(ctx, userID, application, sessionID)
	return err
}

func (s *Service) validateSAMLProviderAccess(ctx context.Context, principal domainidentity.Principal, application domainportal.Application, sessionID string) error {
	_, err := s.currentApplicationAccess(ctx, principal.UserID, application, sessionID)
	return err
}

func samlNameID(principal domainidentity.Principal, format string) string {
	normalized, _ := NormalizeSAMLNameIDFormat(format)
	switch normalized {
	case SAMLNameIDFormatEmail:
		if strings.TrimSpace(principal.Email) != "" {
			return strings.TrimSpace(principal.Email)
		}
		return principal.UserID
	case SAMLNameIDFormatTransient:
		return "transient:" + principal.UserID
	default:
		return principal.UserID
	}
}

func samlNameIDForSession(principal domainidentity.Principal, format string) (string, error) {
	normalized, _ := NormalizeSAMLNameIDFormat(format)
	switch normalized {
	case SAMLNameIDFormatEmail:
		if strings.TrimSpace(principal.Email) != "" {
			return strings.TrimSpace(principal.Email), nil
		}
		return principal.UserID, nil
	case SAMLNameIDFormatTransient:
		tok, err := randomToken(18)
		if err != nil {
			return "", fmt.Errorf("generate transient NameID: %w", err)
		}
		return "_tr_" + tok, nil
	default:
		return principal.UserID, nil
	}
}

func samlAttributes(principal domainidentity.Principal, mappings map[string]string) map[string][]string {
	return samlAttributesWithUser(principal, domainidentity.User{}, mappings)
}

func samlAttributesWithUser(principal domainidentity.Principal, user domainidentity.User, mappings map[string]string) map[string][]string {
	username := firstNonEmpty(strings.TrimSpace(user.Username), strings.TrimSpace(principal.UserName), principal.UserID)
	displayName := firstNonEmpty(strings.TrimSpace(user.DisplayName), strings.TrimSpace(principal.UserName))
	groups := compactStrings(append(append([]string(nil), principal.Roles...), principal.Teams...))
	claims := map[string][]string{
		"email":       nonEmptySlice(principal.Email),
		"name":        nonEmptySlice(displayName),
		"displayName": nonEmptySlice(displayName),
		"username":    nonEmptySlice(username),
		"userId":      nonEmptySlice(principal.UserID),
		"roles":       compactStrings(principal.Roles),
		"teams":       compactStrings(principal.Teams),
		"groups":      groups,
		"projects":    compactStrings(principal.Projects),
		"tags":        compactStrings(principal.Tags),
	}
	if len(mappings) == 0 {
		mappings = map[string]string{"email": "email", "name": "name", "username": "username", "roles": "roles"}
	}
	keys := make([]string, 0, len(mappings))
	for claim := range mappings {
		keys = append(keys, claim)
	}
	sort.Strings(keys)
	result := map[string][]string{}
	for _, claim := range keys {
		attribute := strings.TrimSpace(mappings[claim])
		if values, ok := claims[claim]; ok && attribute != "" && len(values) > 0 {
			result[attribute] = append([]string(nil), values...)
		}
	}
	return result
}

func nonEmptySlice(value string) []string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}
	return []string{trimmed}
}
