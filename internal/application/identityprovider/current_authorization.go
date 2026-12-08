package identityprovider

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	domainportal "github.com/opensoha/soha/internal/domain/providerportal"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/requestctx"
)

const oidcAuthorizationSourceKey = "authorizationSourceIp"
const oidcOfflineMFAKind = "oidc_offline_mfa"

type oidcOfflineMFAStore interface {
	CreateEphemeralToken(context.Context, domainidentity.EphemeralToken) error
	GetEphemeralToken(context.Context, string, string) (domainidentity.EphemeralToken, error)
}

func canonicalAuthorizationSource(raw string) string {
	addr, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil || addr.Zone() != "" {
		return ""
	}
	return addr.Unmap().String()
}

func (s *Service) currentApplicationAccess(ctx context.Context, userID string, application domainportal.Application, sessionID string) (domainidentity.Principal, error) {
	return s.currentApplicationAccessFrom(ctx, userID, application, sessionID, requestctx.FromContext(ctx).SourceIP)
}

func (s *Service) currentApplicationAccessFrom(ctx context.Context, userID string, application domainportal.Application, sessionID, sourceIP string) (domainidentity.Principal, error) {
	return s.currentApplicationAccessWithMFA(ctx, userID, application, sessionID, sourceIP, false)
}

func (s *Service) currentApplicationAccessWithMFA(ctx context.Context, userID string, application domainportal.Application, sessionID, sourceIP string, offlineMFA bool) (domainidentity.Principal, error) {
	principal, err := s.loadPrincipal(ctx, userID)
	if err != nil {
		return domainidentity.Principal{}, err
	}
	if application.Status != domainportal.ApplicationStatusEnabled {
		return domainidentity.Principal{}, fmt.Errorf("%w: application is disabled", apperrors.ErrAccessDenied)
	}
	access := domainportal.AccessPolicyContext{SourceIP: sourceIP, Now: time.Now().UTC(), MFAAuthenticated: offlineMFA}
	if strings.TrimSpace(sessionID) != "" {
		session, err := s.users.GetAuthSessionByID(ctx, sessionID)
		if err != nil {
			return domainidentity.Principal{}, fmt.Errorf("%w: platform session is invalid", apperrors.ErrUnauthorized)
		}
		if session.UserID != principal.UserID || session.Status != "active" || !session.ExpiresAt.After(access.Now) {
			return domainidentity.Principal{}, fmt.Errorf("%w: platform session is invalid", apperrors.ErrUnauthorized)
		}
		access.MFAAuthenticated = metadataMFA(session.Metadata)
	}
	if err := applicationPolicyAccessError(principal, application, access); err != nil {
		return domainidentity.Principal{}, err
	}
	return principal, nil
}

func (s *Service) currentOIDCAccess(ctx context.Context, clientID, providerID, userID, platformSessionID, authorizationSourceIP string) (domainidentity.Principal, error) {
	return s.currentOIDCAccessWithMFA(ctx, clientID, providerID, userID, platformSessionID, authorizationSourceIP, false)
}

func (s *Service) currentOIDCAccessWithMFA(ctx context.Context, clientID, providerID, userID, platformSessionID, authorizationSourceIP string, offlineMFA bool) (domainidentity.Principal, error) {
	client, err := s.repo.GetOIDCClientByClientID(ctx, clientID)
	if err != nil {
		return domainidentity.Principal{}, err
	}
	if !clientEnabled(client) || client.ProviderID != providerID {
		return domainidentity.Principal{}, fmt.Errorf("%w: oidc client is disabled or changed", apperrors.ErrUnauthorized)
	}
	provider, err := s.requireOIDCProvider(ctx, providerID)
	if err != nil {
		return domainidentity.Principal{}, err
	}
	if !providerEnabled(provider) {
		return domainidentity.Principal{}, fmt.Errorf("%w: oidc provider is disabled", apperrors.ErrUnauthorized)
	}
	application, err := s.repo.GetProviderApplication(ctx, provider.ID)
	if err != nil {
		return domainidentity.Principal{}, err
	}
	return s.currentApplicationAccessWithMFA(ctx, userID, application, platformSessionID, authorizationSourceIP, offlineMFA)
}

func (s *Service) validateCurrentOIDCSession(ctx context.Context, sessionID, clientID, userID string) error {
	session, err := s.repo.GetOIDCSession(ctx, sessionID, time.Now().UTC())
	if err != nil {
		return err
	}
	if session.ClientID != clientID || session.UserID != userID {
		return fmt.Errorf("%w: oidc session is invalid", apperrors.ErrUnauthorized)
	}
	_, _, err = s.currentOIDCSessionAccess(ctx, session)
	return err
}

func (s *Service) currentOIDCSessionAccess(ctx context.Context, session domainprovider.OIDCSession) (domainidentity.Principal, []string, error) {
	platformSessionID := session.PlatformSessionID
	if session.PlatformSessionBound && strings.TrimSpace(platformSessionID) == "" {
		return domainidentity.Principal{}, nil, fmt.Errorf("%w: platform session is invalid", apperrors.ErrUnauthorized)
	}
	amr := []string{"pwd"}
	if session.OfflineAccess && !session.PlatformSessionBound {
		platformSessionID = ""
		var err error
		amr, err = s.offlineOIDCAMR(ctx, session.ID)
		if err != nil {
			return domainidentity.Principal{}, nil, err
		}
	}
	principal, err := s.currentOIDCAccessWithMFA(ctx, session.ClientID, session.ProviderID, session.UserID, platformSessionID, session.AuthorizationSourceIP, containsString(amr, "mfa"))
	return principal, amr, err
}

func (s *Service) createOIDCSession(ctx context.Context, session domainprovider.OIDCSession, refreshToken *domainprovider.OIDCRefreshToken, amr []string) error {
	if session.OfflineAccess && session.PlatformSessionID != "" && containsString(amr, "mfa") {
		store, ok := s.users.(oidcOfflineMFAStore)
		if !ok {
			return fmt.Errorf("%w: offline OIDC MFA storage is unavailable", apperrors.ErrUnsupportedOperation)
		}
		// A proof written before session creation can only authorize an active session with the same ID.
		if err := store.CreateEphemeralToken(ctx, domainidentity.EphemeralToken{
			Token: session.ID, Kind: oidcOfflineMFAKind, Payload: map[string]any{"amr": amr}, ExpiresAt: session.ExpiresAt,
		}); err != nil {
			return fmt.Errorf("store offline OIDC MFA proof: %w", err)
		}
	}
	if err := s.repo.CreateOIDCSession(ctx, session, refreshToken); err != nil {
		return fmt.Errorf("create oidc session: %w", err)
	}
	return nil
}

func (s *Service) offlineOIDCAMR(ctx context.Context, sessionID string) ([]string, error) {
	store, ok := s.users.(oidcOfflineMFAStore)
	if !ok {
		return []string{"pwd"}, nil
	}
	proof, err := store.GetEphemeralToken(ctx, sessionID, oidcOfflineMFAKind)
	if errors.Is(err, apperrors.ErrNotFound) {
		return []string{"pwd"}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load offline OIDC MFA proof: %w", err)
	}
	return authorizationCodeAMR(proof.Payload), nil
}

// A refresh/code exchange cannot perform interactive step-up authentication.
func nonInteractiveAuthorizationError(err error) error {
	if errors.Is(err, apperrors.ErrMFARequired) {
		return fmt.Errorf("%w: %w", apperrors.ErrUnauthorized, err)
	}
	return err
}
