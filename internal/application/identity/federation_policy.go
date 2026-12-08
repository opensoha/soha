package identity

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainsettings "github.com/opensoha/soha/internal/domain/settings"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const emailUnverifiedPreferenceKey = "emailUnverified"

type linkSuppressionChecker interface {
	HasActiveLinkSuppression(ctx context.Context, userID, providerType, providerID, providerUserID string) (bool, error)
}

var builtInPrivilegedRoles = map[string]struct{}{
	"admin":        {},
	"superadmin":   {},
	"super_admin":  {},
	"system_admin": {},
	"owner":        {},
	"root":         {},
}

func verifyFederationTxBinding(ctx context.Context, payload map[string]any) error {
	expected, _ := payload["txHash"].(string)
	expected = strings.TrimSpace(expected)
	if expected == "" {
		return nil
	}
	actual := strings.TrimSpace(domainidentity.FederationTxHashFromContext(ctx))
	if actual == "" || len(actual) != len(expected) || subtle.ConstantTimeCompare([]byte(actual), []byte(expected)) != 1 {
		return fmt.Errorf("%w: login browser transaction verification failed", apperrors.ErrUnauthorized)
	}
	return nil
}

func verifyAccountLinkActor(ctx context.Context, payload map[string]any, linkUserID string) error {
	linkUserID = strings.TrimSpace(linkUserID)
	if linkUserID == "" {
		return nil
	}
	// When the flow was initiated from a browser transaction (or an actor context was provided),
	// require the currently authenticated browser session user to match linkUserID.
	txHash, _ := payload["txHash"].(string)
	actorUserID := strings.TrimSpace(domainidentity.FederationActorUserIDFromContext(ctx))
	if strings.TrimSpace(txHash) != "" || actorUserID != "" {
		if actorUserID == "" || subtle.ConstantTimeCompare([]byte(actorUserID), []byte(linkUserID)) != 1 {
			return fmt.Errorf("%w: account link must be completed by the same authenticated session", apperrors.ErrAccessDenied)
		}
	}
	return nil
}

type federatedAccountCandidate struct {
	ProviderType      string
	ProviderID        string
	Subject           string
	Email             string
	EmailVerified     bool
	DisplayName       string
	PreferredUsername string
}

func (s *Service) resolveFederatedAccount(ctx context.Context, provider domainsettings.LoginProviderSettings, cand federatedAccountCandidate) (domainidentity.User, error) {
	identity, err := s.identities.FindIdentity(ctx, cand.ProviderType, cand.ProviderID, cand.Subject)
	if err == nil {
		user, getErr := s.accounts.GetByID(ctx, identity.UserID)
		if getErr != nil {
			return domainidentity.User{}, getErr
		}
		if err := requireActiveUserAccount(user); err != nil {
			return domainidentity.User{}, err
		}
		return user, nil
	}
	if !errors.Is(err, apperrors.ErrNotFound) {
		return domainidentity.User{}, fmt.Errorf("find external identity: %w", err)
	}
	email := strings.ToLower(strings.TrimSpace(cand.Email))
	matchingMode := strings.ToLower(strings.TrimSpace(provider.UserMatchingMode))
	if matchingMode == "" {
		matchingMode = domainsettings.UserMatchingModeIdentifierOnly
	}
	if matchingMode == domainsettings.UserMatchingModeEmailVerifiedLink && canAttemptVerifiedEmailLink(email, cand.EmailVerified) {
		user, matched, linkErr := s.tryVerifiedEmailLink(ctx, cand, email)
		if linkErr != nil {
			return domainidentity.User{}, linkErr
		}
		if matched {
			return user, nil
		}
	} else if !isSyntheticFederationEmail(email) {
		// In strict identifier_only mode, refuse silent merge onto an existing local account sharing the same email.
		existing, findErr := s.accounts.FindByEmail(ctx, email)
		if findErr == nil && existing.ID != "" {
			return domainidentity.User{}, fmt.Errorf("%w: an account with this email already exists; sign in and link this provider from your profile", apperrors.ErrConflict)
		}
		if findErr != nil && !errors.Is(findErr, apperrors.ErrNotFound) {
			return domainidentity.User{}, fmt.Errorf("check existing user by email: %w", findErr)
		}
	}
	return s.createFederatedUser(ctx, cand, email)
}

func requireActiveUserAccount(user domainidentity.User) error {
	if strings.TrimSpace(user.Status) != "active" {
		return fmt.Errorf("%w: account is not active", apperrors.ErrUnauthorized)
	}
	return nil
}

func canAttemptVerifiedEmailLink(email string, emailVerified bool) bool {
	return emailVerified && email != "" && !isSyntheticFederationEmail(email)
}

func (s *Service) tryVerifiedEmailLink(ctx context.Context, cand federatedAccountCandidate, email string) (domainidentity.User, bool, error) {
	user, err := s.accounts.FindByEmail(ctx, email)
	if errors.Is(err, apperrors.ErrNotFound) {
		return domainidentity.User{}, false, nil
	}
	if err != nil {
		return domainidentity.User{}, false, fmt.Errorf("find user by email: %w", err)
	}
	if err := requireActiveUserAccount(user); err != nil {
		return domainidentity.User{}, false, err
	}
	if userEmailUnverified(user.Preferences) {
		return domainidentity.User{}, false, fmt.Errorf("%w: local account email is unverified and cannot be auto-linked", apperrors.ErrConflict)
	}
	if checker, ok := s.identities.(linkSuppressionChecker); ok {
		suppressed, checkErr := checker.HasActiveLinkSuppression(ctx, user.ID, cand.ProviderType, cand.ProviderID, cand.Subject)
		if checkErr != nil {
			return domainidentity.User{}, false, fmt.Errorf("check identity link suppression: %w", checkErr)
		}
		if suppressed {
			return domainidentity.User{}, false, fmt.Errorf("%w: identity auto-linking was suppressed for this account", apperrors.ErrAccessDenied)
		}
	}
	if privileged, privErr := s.userHasPrivilegedRole(ctx, user.ID); privErr != nil {
		return domainidentity.User{}, false, privErr
	} else if privileged {
		return domainidentity.User{}, false, fmt.Errorf("%w: privileged accounts cannot be auto-linked by email", apperrors.ErrAccessDenied)
	}
	return user, true, nil
}

func (s *Service) userHasPrivilegedRole(ctx context.Context, userID string) (bool, error) {
	roles, err := s.authorization.ListRoles(ctx, userID)
	if err != nil {
		return false, fmt.Errorf("load candidate user roles: %w", err)
	}
	for _, role := range roles {
		if isPrivilegedRoleID(role) {
			return true, nil
		}
	}
	if len(roles) == 0 {
		return false, nil
	}
	keys, err := appaccess.RuntimePermissionKeys(ctx, s.permissions, domainidentity.Principal{UserID: userID, Roles: roles})
	if err != nil {
		return false, fmt.Errorf("resolve candidate user permissions: %w", err)
	}
	for _, key := range keys {
		if isPrivilegedFederationPermission(key) {
			return true, nil
		}
	}
	return false, nil
}

func isPrivilegedFederationPermission(key string) bool {
	switch key {
	case "*", appaccess.PermAccessDirectorySync, appaccess.PermAccessUsersInheritHeyaAssets:
		return true
	}
	action := key[strings.LastIndexByte(key, '.')+1:]
	switch action {
	case "*", "admin", "manage", "write", "create", "update", "delete", "patch", "apply", "exec", "approve", "sync", "deploy", "execute":
		return true
	default:
		return false
	}
}

func isPrivilegedRoleID(roleID string) bool {
	_, privileged := builtInPrivilegedRoles[strings.ToLower(strings.TrimSpace(roleID))]
	return privileged
}

func userEmailUnverified(preferences map[string]any) bool {
	if preferences == nil {
		return false
	}
	v, _ := preferences[emailUnverifiedPreferenceKey].(bool)
	return v
}

func isSyntheticFederationEmail(email string) bool {
	lower := strings.ToLower(strings.TrimSpace(email))
	return strings.HasSuffix(lower, ".oidc.local") || strings.HasSuffix(lower, ".login.local")
}

func (s *Service) createFederatedUser(ctx context.Context, cand federatedAccountCandidate, email string) (domainidentity.User, error) {
	baseUsername := normalizeUsername(firstNonEmpty(cand.PreferredUsername, cand.Email, cand.Subject))
	username := s.disambiguateUsername(ctx, baseUsername)
	user := domainidentity.User{
		ID:          uuid.NewString(),
		Username:    username,
		Email:       email,
		DisplayName: firstNonEmpty(cand.DisplayName, username),
		Status:      "active",
		Preferences: map[string]any{},
	}
	if err := s.accounts.UpsertUser(ctx, user); err != nil {
		return domainidentity.User{}, fmt.Errorf("create federated user: %w", err)
	}
	return user, nil
}

func (s *Service) disambiguateUsername(ctx context.Context, base string) string {
	if s.passwords == nil {
		return base
	}
	if _, err := s.passwords.FindByLogin(ctx, base); errors.Is(err, apperrors.ErrNotFound) {
		return base
	}
	suffixBytes := make([]byte, 3)
	_, _ = rand.Read(suffixBytes)
	return base + "-" + hex.EncodeToString(suffixBytes)
}

func filterAllowedSyncRoleIDs(roleIDs []string, provider domainsettings.LoginProviderSettings) []string {
	if len(roleIDs) == 0 {
		return []string{}
	}
	allowedSet := make(map[string]struct{}, len(provider.AllowedSyncRoles))
	for _, r := range provider.AllowedSyncRoles {
		if trimmed := strings.TrimSpace(r); trimmed != "" {
			allowedSet[trimmed] = struct{}{}
		}
	}
	out := make([]string, 0, len(roleIDs))
	for _, roleID := range roleIDs {
		roleID = strings.TrimSpace(roleID)
		if roleID == "" {
			continue
		}
		if len(allowedSet) > 0 {
			if _, ok := allowedSet[roleID]; ok {
				out = append(out, roleID)
			}
			continue
		}
		// Without an explicit AllowedSyncRoles allowlist, never allow untrusted external claims to grant privileged roles.
		if isPrivilegedRoleID(roleID) {
			continue
		}
		out = append(out, roleID)
	}
	return out
}

func validSafeFrontendRedirect(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "/login/callback"
	}
	for _, r := range trimmed {
		if r < 0x20 || r == 0x7f || r == '\\' {
			return "/login/callback"
		}
	}
	if strings.HasPrefix(trimmed, "/") && !strings.HasPrefix(trimmed, "//") {
		return trimmed
	}
	return trimmed
}

func extractBoolClaim(raw map[string]any, key string) bool {
	if raw == nil {
		return false
	}
	val, ok := raw[key]
	if !ok {
		return false
	}
	b, ok := val.(bool)
	return ok && b
}
