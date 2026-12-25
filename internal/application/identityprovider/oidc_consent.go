package identityprovider

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"golang.org/x/crypto/bcrypt"
)

const oidcConsentRequestTTL = 10 * time.Minute

func normalizeOIDCClientStatus(raw string) (string, error) {
	status := strings.ToLower(strings.TrimSpace(raw))
	if status == "" {
		return domainprovider.OIDCClientStatusEnabled, nil
	}
	if status != domainprovider.OIDCClientStatusEnabled && status != domainprovider.OIDCClientStatusDisabled {
		return "", fmt.Errorf("%w: unsupported oidc client status", apperrors.ErrInvalidArgument)
	}
	return status, nil
}

func hashOIDCClientSecret(plainSecret string) (string, error) {
	if strings.TrimSpace(plainSecret) == "" {
		return "", nil
	}
	if err := validateOIDCClientSecretLength(plainSecret); err != nil {
		return "", err
	}
	raw, err := bcrypt.GenerateFromPassword([]byte(plainSecret), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("hash oidc client secret: %w", err)
	}
	return string(raw), nil
}

func normalizeOIDCConsentPolicy(raw string) (string, error) {
	policy := strings.ToLower(strings.TrimSpace(raw))
	if policy == "" {
		return domainprovider.OIDCConsentPolicySkip, nil
	}
	switch policy {
	case domainprovider.OIDCConsentPolicySkip,
		domainprovider.OIDCConsentPolicyFirstTime,
		domainprovider.OIDCConsentPolicyAlways:
		return policy, nil
	default:
		return "", fmt.Errorf("%w: unsupported oidc consent policy", apperrors.ErrInvalidArgument)
	}
}

func normalizeBackchannelLogoutURI(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if !validRedirectURI(trimmed) {
		return "", fmt.Errorf("%w: backchannel_logout_uri must be a valid http(s) URL without fragment or userinfo", apperrors.ErrInvalidArgument)
	}
	return trimmed, nil
}

func scopesCovered(granted, requested []string) bool {
	if len(requested) == 0 {
		return true
	}
	set := make(map[string]struct{}, len(granted))
	for _, scope := range granted {
		set[scope] = struct{}{}
	}
	for _, scope := range requested {
		if _, ok := set[scope]; !ok {
			return false
		}
	}
	return true
}

func unionStrings(a, b []string) []string {
	merged := make([]string, 0, len(a)+len(b))
	merged = append(merged, a...)
	merged = append(merged, b...)
	return compactStrings(merged)
}

func redirectOriginLabel(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return raw
	}
	return parsed.Scheme + "://" + parsed.Host
}

func (s *Service) shouldRequireConsent(ctx context.Context, client domainprovider.OIDCClient, userID string, scopes []string, prompts map[string]bool) (bool, error) {
	if prompts["consent"] {
		return true, nil
	}
	policy := firstNonEmpty(client.ConsentPolicy, domainprovider.OIDCConsentPolicySkip)
	switch policy {
	case domainprovider.OIDCConsentPolicyAlways:
		return true, nil
	case domainprovider.OIDCConsentPolicyFirstTime:
		grant, err := s.repo.GetActiveOIDCUserGrant(ctx, userID, client.ClientID)
		if errors.Is(err, apperrors.ErrNotFound) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		return !scopesCovered(grant.GrantedScopes, scopes), nil
	default:
		return false, nil
	}
}

func (s *Service) createConsentChallenge(
	ctx context.Context,
	issuer string,
	provider domainprovider.Provider,
	client domainprovider.OIDCClient,
	principal domainidentity.Principal,
	redirectURI, responseMode string,
	scopes []string,
	input domainprovider.AuthorizeInput,
	codeChallengeMethod string,
	authTime time.Time,
	amr []string,
	authorizationSourceIP string,
	now time.Time,
) (string, error) {
	rawToken, err := randomToken(32)
	if err != nil {
		return "", err
	}
	req := domainprovider.OIDCConsentRequest{
		ID:                    uuid.NewString(),
		TokenHash:             hashToken(rawToken),
		ProviderID:            provider.ID,
		ClientID:              client.ClientID,
		UserID:                principal.UserID,
		PlatformSessionID:     strings.TrimSpace(input.PlatformSessionID),
		Issuer:                normalizeIssuer(issuer),
		RedirectURI:           redirectURI,
		ResponseMode:          responseMode,
		Scopes:                scopes,
		State:                 input.State,
		Nonce:                 input.Nonce,
		CodeChallenge:         strings.TrimSpace(input.CodeChallenge),
		CodeChallengeMethod:   codeChallengeMethod,
		AuthTime:              authTime.UTC(),
		AMR:                   amr,
		AuthorizationSourceIP: authorizationSourceIP,
		ExpiresAt:             now.Add(oidcConsentRequestTTL),
		CreatedAt:             now,
	}
	if err := s.repo.CreateOIDCConsentRequest(ctx, req); err != nil {
		return "", fmt.Errorf("create oidc consent request: %w", err)
	}
	return rawToken, nil
}

func (s *Service) InspectOIDCConsent(ctx context.Context, principal domainidentity.Principal, consentToken string) (domainprovider.OIDCConsentView, error) {
	if strings.TrimSpace(principal.UserID) == "" {
		return domainprovider.OIDCConsentView{}, fmt.Errorf("%w: authentication required", apperrors.ErrUnauthorized)
	}
	token := strings.TrimSpace(consentToken)
	if token == "" {
		return domainprovider.OIDCConsentView{}, fmt.Errorf("%w: consent token is required", apperrors.ErrInvalidArgument)
	}
	req, err := s.repo.GetOIDCConsentRequest(ctx, hashToken(token), time.Now().UTC())
	if err != nil {
		return domainprovider.OIDCConsentView{}, err
	}
	if req.UserID != principal.UserID {
		return domainprovider.OIDCConsentView{}, fmt.Errorf("%w: consent request does not belong to current user", apperrors.ErrAccessDenied)
	}
	client, provider, application, err := s.resolveAuthorizeClient(ctx, req.ClientID)
	if err != nil {
		return domainprovider.OIDCConsentView{}, err
	}
	previouslyGranted := []string{}
	if grant, grantErr := s.repo.GetActiveOIDCUserGrant(ctx, principal.UserID, client.ClientID); grantErr == nil {
		previouslyGranted = append([]string(nil), grant.GrantedScopes...)
	}
	userView := domainprovider.OIDCConsentUserView{
		UserID:   principal.UserID,
		UserName: principal.UserName,
		Email:    principal.Email,
	}
	if s.users != nil {
		if user, userErr := s.users.GetByID(ctx, principal.UserID); userErr == nil {
			userView.UserName = firstNonEmpty(user.Username, userView.UserName)
			userView.DisplayName = strings.TrimSpace(user.DisplayName)
			userView.Email = firstNonEmpty(user.Email, userView.Email)
		}
	}
	return domainprovider.OIDCConsentView{
		ClientID:                client.ClientID,
		ApplicationName:         firstNonEmpty(application.Name, provider.Name, client.ClientID),
		ApplicationDescription:  strings.TrimSpace(application.Description),
		ApplicationIconURL:      strings.TrimSpace(application.IconURL),
		RedirectHost:            redirectOriginLabel(req.RedirectURI),
		RequestedScopes:         append([]string(nil), req.Scopes...),
		PreviouslyGrantedScopes: previouslyGranted,
		ConsentPolicy:           firstNonEmpty(client.ConsentPolicy, domainprovider.OIDCConsentPolicySkip),
		ExpiresAt:               req.ExpiresAt,
		User:                    userView,
	}, nil
}

func (s *Service) DecideOIDCConsent(ctx context.Context, principal domainidentity.Principal, input domainprovider.OIDCConsentDecisionInput) (domainprovider.OIDCConsentDecisionResult, error) {
	if strings.TrimSpace(principal.UserID) == "" {
		return domainprovider.OIDCConsentDecisionResult{}, fmt.Errorf("%w: authentication required", apperrors.ErrUnauthorized)
	}
	token := strings.TrimSpace(input.ConsentToken)
	decision := strings.ToLower(strings.TrimSpace(input.Decision))
	if token == "" {
		return domainprovider.OIDCConsentDecisionResult{}, fmt.Errorf("%w: consent token is required", apperrors.ErrInvalidArgument)
	}
	if decision != "approve" && decision != "deny" {
		return domainprovider.OIDCConsentDecisionResult{}, fmt.Errorf("%w: decision must be approve or deny", apperrors.ErrInvalidArgument)
	}
	now := time.Now().UTC()
	req, err := s.consumeOIDCConsentRequest(ctx, hashToken(token), principal.UserID, strings.TrimSpace(input.PlatformSessionID), now)
	if err != nil {
		return domainprovider.OIDCConsentDecisionResult{}, err
	}
	client, provider, application, resolveErr := s.resolveAuthorizeClient(ctx, req.ClientID)
	if decision == "deny" {
		if resolveErr == nil {
			s.recordAudit(ctx, principal, "oidc.consent.deny", "success", provider, client, map[string]any{"scopes": req.Scopes})
		}
		return buildConsentErrorDecision(req, "access_denied", "user denied authorization request"), nil
	}
	if resolveErr != nil {
		return domainprovider.OIDCConsentDecisionResult{}, resolveErr
	}
	if !redirectURIAllowed(client, req.RedirectURI) {
		return buildConsentErrorDecision(req, "invalid_request", "redirect_uri is no longer allowed"), nil
	}
	validatedScopes, scopeErr := normalizeRequestedScopes(strings.Join(req.Scopes, " "), client.AllowedScopes)
	if scopeErr != nil || len(validatedScopes) == 0 {
		return buildConsentErrorDecision(req, "invalid_scope", "requested scopes are no longer allowed"), nil
	}
	req.Scopes = validatedScopes
	if err := s.validateProviderAccess(ctx, principal, provider, application, req.PlatformSessionID); err != nil {
		s.recordAudit(ctx, principal, "oidc.consent.approve", "deny", provider, client, map[string]any{"reason": err.Error()})
		return buildConsentErrorDecision(req, authorizeRedirectErrorCode(err), err.Error()), nil
	}
	if _, err := s.currentOIDCAccess(ctx, client.ClientID, provider.ID, principal.UserID, req.PlatformSessionID, req.AuthorizationSourceIP); err != nil {
		return buildConsentErrorDecision(req, authorizeRedirectErrorCode(err), err.Error()), nil
	}
	return s.approveConsentedAuthorization(ctx, principal, provider, client, req, now)
}

func (s *Service) consumeOIDCConsentRequest(ctx context.Context, tokenHash, userID, callerSessionID string, now time.Time) (domainprovider.OIDCConsentRequest, error) {
	if callerSessionID != "" {
		storedReq, err := s.repo.GetOIDCConsentRequest(ctx, tokenHash, now)
		if err != nil {
			return domainprovider.OIDCConsentRequest{}, err
		}
		if storedReq.UserID != userID {
			return domainprovider.OIDCConsentRequest{}, fmt.Errorf("%w: consent request does not belong to current user", apperrors.ErrAccessDenied)
		}
		if storedReq.PlatformSessionID != "" && storedReq.PlatformSessionID != callerSessionID {
			return domainprovider.OIDCConsentRequest{}, fmt.Errorf("%w: consent session mismatch", apperrors.ErrAccessDenied)
		}
	}
	req, err := s.repo.ConsumeOIDCConsentRequest(ctx, tokenHash, userID, now)
	if err != nil {
		return domainprovider.OIDCConsentRequest{}, err
	}
	if callerSessionID != "" && req.PlatformSessionID != "" && req.PlatformSessionID != callerSessionID {
		return domainprovider.OIDCConsentRequest{}, fmt.Errorf("%w: consent session mismatch", apperrors.ErrAccessDenied)
	}
	return req, nil
}

func (s *Service) approveConsentedAuthorization(
	ctx context.Context,
	principal domainidentity.Principal,
	provider domainprovider.Provider,
	client domainprovider.OIDCClient,
	req domainprovider.OIDCConsentRequest,
	now time.Time,
) (domainprovider.OIDCConsentDecisionResult, error) {
	mergedScopes := req.Scopes
	if existing, err := s.repo.GetActiveOIDCUserGrant(ctx, principal.UserID, client.ClientID); err == nil {
		mergedScopes = unionStrings(existing.GrantedScopes, req.Scopes)
	}
	if _, err := s.repo.UpsertOIDCUserGrant(ctx, domainprovider.OIDCUserGrant{
		ID:            uuid.NewString(),
		ProviderID:    provider.ID,
		ClientID:      client.ClientID,
		UserID:        principal.UserID,
		GrantedScopes: mergedScopes,
		CreatedAt:     now,
		UpdatedAt:     now,
	}); err != nil {
		return domainprovider.OIDCConsentDecisionResult{}, fmt.Errorf("persist oidc user grant: %w", err)
	}
	rawCode, err := randomToken(32)
	if err != nil {
		return domainprovider.OIDCConsentDecisionResult{}, err
	}
	if err := s.repo.CreateAuthorizationCode(ctx, domainprovider.AuthorizationCode{
		ID:                  uuid.NewString(),
		ProviderID:          provider.ID,
		ClientID:            client.ClientID,
		UserID:              principal.UserID,
		CodeHash:            hashToken(rawCode),
		RedirectURI:         req.RedirectURI,
		Scopes:              req.Scopes,
		Nonce:               req.Nonce,
		CodeChallenge:       req.CodeChallenge,
		CodeChallengeMethod: req.CodeChallengeMethod,
		ExpiresAt:           now.Add(authorizationCodeTTL),
		CreatedAt:           now,
		Metadata: map[string]any{
			"issuer":                   req.Issuer,
			"state":                    req.State,
			"platformSessionId":        req.PlatformSessionID,
			"authTime":                 req.AuthTime.UTC().Unix(),
			"amr":                      req.AMR,
			oidcAuthorizationSourceKey: req.AuthorizationSourceIP,
		},
	}); err != nil {
		return domainprovider.OIDCConsentDecisionResult{}, fmt.Errorf("create authorization code: %w", err)
	}
	s.recordAudit(ctx, principal, "oidc.consent.approve", "success", provider, client, map[string]any{
		"redirectUri":       req.RedirectURI,
		"scopes":            req.Scopes,
		"platformSessionId": req.PlatformSessionID,
	})
	return buildConsentSuccessDecision(req, rawCode), nil
}

func buildConsentSuccessDecision(req domainprovider.OIDCConsentRequest, code string) domainprovider.OIDCConsentDecisionResult {
	if req.ResponseMode == "form_post" {
		fields := map[string]string{"code": code}
		if req.State != "" {
			fields["state"] = req.State
		}
		return domainprovider.OIDCConsentDecisionResult{
			Status:       "approved",
			ResponseMode: "form_post",
			ActionURI:    req.RedirectURI,
			FormFields:   fields,
		}
	}
	target, _ := url.Parse(req.RedirectURI)
	if target != nil {
		values := target.Query()
		values.Set("code", code)
		if req.State != "" {
			values.Set("state", req.State)
		}
		target.RawQuery = values.Encode()
		return domainprovider.OIDCConsentDecisionResult{
			Status:       "approved",
			ResponseMode: "query",
			RedirectURL:  target.String(),
		}
	}
	return domainprovider.OIDCConsentDecisionResult{Status: "approved", ResponseMode: "query"}
}

func buildConsentErrorDecision(req domainprovider.OIDCConsentRequest, errCode, errDesc string) domainprovider.OIDCConsentDecisionResult {
	if req.ResponseMode == "form_post" {
		fields := map[string]string{"error": errCode}
		if errDesc != "" {
			fields["error_description"] = errDesc
		}
		if req.State != "" {
			fields["state"] = req.State
		}
		return domainprovider.OIDCConsentDecisionResult{
			Status:       "denied",
			ResponseMode: "form_post",
			ActionURI:    req.RedirectURI,
			FormFields:   fields,
		}
	}
	target, _ := url.Parse(req.RedirectURI)
	if target != nil {
		values := target.Query()
		values.Set("error", errCode)
		if errDesc != "" {
			values.Set("error_description", errDesc)
		}
		if req.State != "" {
			values.Set("state", req.State)
		}
		target.RawQuery = values.Encode()
		return domainprovider.OIDCConsentDecisionResult{
			Status:       "denied",
			ResponseMode: "query",
			RedirectURL:  target.String(),
		}
	}
	return domainprovider.OIDCConsentDecisionResult{Status: "denied", ResponseMode: "query"}
}

func (s *Service) ListUserOIDCGrants(ctx context.Context, principal domainidentity.Principal) ([]domainprovider.OIDCAuthorizedAppView, error) {
	if strings.TrimSpace(principal.UserID) == "" {
		return nil, fmt.Errorf("%w: authentication required", apperrors.ErrUnauthorized)
	}
	return s.repo.ListActiveOIDCUserGrants(ctx, principal.UserID, time.Now().UTC())
}

func (s *Service) RevokeUserOIDCGrant(ctx context.Context, issuer string, principal domainidentity.Principal, clientID string) error {
	if strings.TrimSpace(principal.UserID) == "" {
		return fmt.Errorf("%w: authentication required", apperrors.ErrUnauthorized)
	}
	clientID = strings.TrimSpace(clientID)
	if clientID == "" {
		return fmt.Errorf("%w: client_id is required", apperrors.ErrInvalidArgument)
	}
	now := time.Now().UTC()
	var sessions []domainprovider.OIDCSession
	if atomicRepo, ok := s.repo.(interface {
		RevokeOIDCUserGrantAndSessions(context.Context, string, string, time.Time) ([]domainprovider.OIDCSession, error)
	}); ok {
		var err error
		sessions, err = atomicRepo.RevokeOIDCUserGrantAndSessions(ctx, principal.UserID, clientID, now)
		if err != nil {
			return err
		}
	} else {
		if err := s.repo.RevokeOIDCUserGrant(ctx, principal.UserID, clientID, now); err != nil {
			return err
		}
		var err error
		sessions, err = s.repo.RevokeOIDCSessionsByUserAndClient(ctx, principal.UserID, clientID, now)
		if err != nil {
			return err
		}
	}
	client, _ := s.repo.GetOIDCClientByClientID(ctx, clientID)
	s.recordAudit(ctx, principal, "oidc.grant.revoke", "success", domainprovider.Provider{ID: client.ProviderID, Type: domainprovider.ProviderTypeOIDC}, client, map[string]any{
		"revokedSessionCount": len(sessions),
	})
	s.dispatchBackchannelLogouts(ctx, issuer, sessions)
	return nil
}
