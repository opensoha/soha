package apphosting

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainapphosting "github.com/opensoha/soha/internal/domain/apphosting"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/secretcrypto"
	"github.com/opensoha/soha/internal/platform/siteisolation"
)

const gatewayTokenOverlapWindow = 24 * time.Hour

func (s *Service) GetSettings(ctx context.Context, principal domainidentity.Principal) (sohaapi.AppHostingSettings, error) {
	if err := s.authorizeAny(ctx, principal, appaccess.PermAppHostingAdminView, appaccess.PermAppHostingAdminManage); err != nil {
		return sohaapi.AppHostingSettings{}, err
	}
	settings, err := s.repo.GetSettings(ctx)
	if err != nil {
		return sohaapi.AppHostingSettings{}, err
	}
	return settings.ToAPI(s.fallbackGatewayTokenSHA256 != ""), nil
}

func (s *Service) UpdateSettings(ctx context.Context, principal domainidentity.Principal, req sohaapi.AppHostingSettingsUpdateRequest) (sohaapi.AppHostingSettings, error) {
	if err := s.authorize(ctx, principal, appaccess.PermAppHostingAdminManage); err != nil {
		return sohaapi.AppHostingSettings{}, err
	}
	now := s.now()
	actor := firstNonEmpty(principal.UserID, principal.UserName)

	updated, err := s.repo.SaveSettings(ctx, func(current domainapphosting.Settings) (domainapphosting.Settings, error) {
		base := current.WithDefaults()
		next, err := mergeSettingsUpdate(base, req)
		if err != nil {
			return domainapphosting.Settings{}, err
		}
		if next.OrganizationVisibilityPolicy != base.OrganizationVisibilityPolicy {
			next.PolicyVersion = base.PolicyVersion + 1
		}
		next.UpdatedBy = actor
		next.UpdatedAt = &now
		if err := next.Validate(); err != nil {
			return domainapphosting.Settings{}, err
		}
		if s.coreAccessURL != nil {
			if err := siteisolation.ValidateAppsDomainIsolatedFromCore(next.AppsDomain, s.coreAccessURL()); err != nil {
				return domainapphosting.Settings{}, err
			}
		}
		return next, nil
	})
	if err != nil {
		return sohaapi.AppHostingSettings{}, err
	}
	s.recordAudit(ctx, principal, "settings.update", "success", "default", "Updated workspace App Hosting settings", map[string]any{
		"enabled":                      updated.Enabled,
		"appsDomain":                   updated.AppsDomain,
		"storageIntegrationId":         updated.StorageIntegrationID,
		"allowOrganizationVisibility":  updated.AllowOrganizationVisibility,
		"organizationVisibilityPolicy": updated.OrganizationVisibilityPolicy,
		"policyVersion":                updated.PolicyVersion,
		"maxStaticAppsPerOwner":        updated.MaxAppsPerOwner,
		"governance":                   updated.EffectiveGovernance(),
	})
	return updated.ToAPI(s.fallbackGatewayTokenSHA256 != ""), nil
}

func (s *Service) RotateGatewayToken(ctx context.Context, principal domainidentity.Principal, reason string) (sohaapi.AppHostingGatewayTokenSecret, error) {
	if err := s.authorize(ctx, principal, appaccess.PermAppHostingAdminManage); err != nil {
		return sohaapi.AppHostingGatewayTokenSecret{}, err
	}
	trimmedReason := strings.TrimSpace(reason)
	if len(trimmedReason) > 512 {
		return sohaapi.AppHostingGatewayTokenSecret{}, apperrors.NewBusiness(apperrors.ErrInvalidArgument, "invalid_reason", "reason must not exceed 512 characters", "轮换原因长度不能超过 512 个字符")
	}
	rawToken, err := generateOpaqueToken("soha_ahgw_", 32)
	if err != nil {
		return sohaapi.AppHostingGatewayTokenSecret{}, err
	}
	tokenHash := sha256HexString(rawToken)
	now := s.now()
	actor := firstNonEmpty(principal.UserID, principal.UserName)

	_, err = s.repo.SaveSettings(ctx, func(current domainapphosting.Settings) (domainapphosting.Settings, error) {
		next := current.WithDefaults()
		if current.GatewayTokenSHA256 != "" && current.GatewayTokenSHA256 != tokenHash {
			overlapEnd := now.Add(gatewayTokenOverlapWindow).UTC()
			next.PreviousGatewayTokenSHA256 = current.GatewayTokenSHA256
			next.PreviousGatewayTokenExpiresAt = &overlapEnd
		}
		next.GatewayTokenSHA256 = tokenHash
		next.GatewayTokenRotatedAt = &now
		next.UpdatedBy = actor
		next.UpdatedAt = &now
		return next, nil
	})
	if err != nil {
		return sohaapi.AppHostingGatewayTokenSecret{}, err
	}
	s.recordAudit(ctx, principal, "settings.gateway_token.rotate", "success", "default", "Rotated App Hosting gateway bearer token", map[string]any{
		"reason": trimmedReason,
	})
	return sohaapi.AppHostingGatewayTokenSecret{
		Token:     rawToken,
		RotatedAt: now,
	}, nil
}

func (s *Service) verifyGatewayToken(ctx context.Context, rawBearerToken string) (domainapphosting.Settings, error) {
	trimmed := strings.TrimSpace(rawBearerToken)
	if trimmed == "" {
		return domainapphosting.Settings{}, apperrors.ErrUnauthorized
	}
	settings, err := s.repo.GetSettings(ctx)
	if err != nil {
		return domainapphosting.Settings{}, err
	}
	settings = settings.WithDefaults()
	candidateHash := sha256HexString(trimmed)
	if constantTimeHexEqual(candidateHash, settings.GatewayTokenSHA256) {
		return settings, nil
	}
	if settings.PreviousGatewayTokenSHA256 != "" &&
		settings.PreviousGatewayTokenExpiresAt != nil &&
		s.now().Before(*settings.PreviousGatewayTokenExpiresAt) &&
		constantTimeHexEqual(candidateHash, settings.PreviousGatewayTokenSHA256) {
		return settings, nil
	}
	if settings.GatewayTokenSHA256 == "" && constantTimeHexEqual(candidateHash, s.fallbackGatewayTokenSHA256) {
		return settings, nil
	}
	return domainapphosting.Settings{}, apperrors.ErrUnauthorized
}

func (s *Service) resolveVisitorIDSecret(ctx context.Context) ([]byte, error) {
	s.visitorSecretMu.Lock()
	if len(s.visitorIDSecret) > 0 {
		out := append([]byte(nil), s.visitorIDSecret...)
		s.visitorSecretMu.Unlock()
		return out, nil
	}
	s.visitorSecretMu.Unlock()

	settings, err := s.repo.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	if raw, ok, decErr := s.decryptVisitorIDSecret(settings.VisitorIDSecretEncrypted); decErr != nil {
		return nil, decErr
	} else if ok {
		s.cacheVisitorIDSecret(raw)
		return raw, nil
	}

	generated, err := generateOpaqueToken("ahvs_", 32)
	if err != nil {
		return nil, err
	}
	storedValue := generated
	if s.credentialKeys.Active().ID() != "" {
		encrypted, encErr := secretcrypto.EncryptStringWithKeyring(s.credentialKeys, generated)
		if encErr != nil {
			return nil, fmt.Errorf("encrypt visitor ID secret: %w", encErr)
		}
		storedValue = encrypted
	}
	saved, saveErr := s.repo.SaveSettings(ctx, func(current domainapphosting.Settings) (domainapphosting.Settings, error) {
		next := current.WithDefaults()
		if strings.TrimSpace(next.VisitorIDSecretEncrypted) == "" {
			next.VisitorIDSecretEncrypted = storedValue
		}
		return next, nil
	})
	if saveErr != nil {
		return nil, fmt.Errorf("persist visitor ID secret: %w", saveErr)
	}
	finalSecret, ok, decErr := s.decryptVisitorIDSecret(saved.VisitorIDSecretEncrypted)
	if decErr != nil || !ok {
		return nil, apperrors.NewBusiness(apperrors.ErrServiceUnavailable, "visitor_id_secret_unconfigured", "pairwise visitor ID secret is unavailable", "访客标识密钥不可用")
	}
	s.cacheVisitorIDSecret(finalSecret)
	return finalSecret, nil
}

func (s *Service) decryptVisitorIDSecret(stored string) ([]byte, bool, error) {
	stored = strings.TrimSpace(stored)
	if stored == "" {
		return nil, false, nil
	}
	if secretcrypto.Encrypted(stored) {
		if s.credentialKeys.Active().ID() == "" {
			return nil, false, apperrors.NewBusiness(apperrors.ErrServiceUnavailable, "visitor_id_secret_locked", "credential encryption keys required to decrypt visitor ID secret", "缺少凭据加密密钥，无法解密访客标识密钥")
		}
		plain, err := secretcrypto.DecryptStringWithKeyring(s.credentialKeys, stored)
		if err != nil || strings.TrimSpace(plain) == "" {
			return nil, false, fmt.Errorf("decrypt visitor ID secret: %w", err)
		}
		return []byte(strings.TrimSpace(plain)), true, nil
	}
	return []byte(stored), true, nil
}

func (s *Service) cacheVisitorIDSecret(secret []byte) {
	s.visitorSecretMu.Lock()
	s.visitorIDSecret = append([]byte(nil), secret...)
	s.visitorSecretMu.Unlock()
}

func mergeSettingsUpdate(base domainapphosting.Settings, req sohaapi.AppHostingSettingsUpdateRequest) (domainapphosting.Settings, error) {
	next := base
	next.Enabled = req.Enabled
	if trimmed := strings.TrimSpace(req.AppsDomain); trimmed != "" {
		next.AppsDomain = domainapphosting.NormalizeAppsDomain(trimmed)
	}
	if trimmed := strings.TrimSpace(req.PublicScheme); trimmed != "" {
		next.PublicScheme = strings.ToLower(trimmed)
	}
	if trimmed := strings.TrimSpace(req.StorageIntegrationID); trimmed != "" {
		next.StorageIntegrationID = trimmed
	}
	if trimmed := strings.TrimSpace(req.StoragePrefix); trimmed != "" {
		next.StoragePrefix = strings.Trim(trimmed, "/")
	}
	if err := applyOrganizationPolicyUpdate(&next, req); err != nil {
		return domainapphosting.Settings{}, err
	}
	applyQuotaLimitsUpdate(&next, req)
	if req.Governance != nil {
		next.Governance = req.Governance
	}
	return next.WithDefaults(), nil
}

func applyOrganizationPolicyUpdate(next *domainapphosting.Settings, req sohaapi.AppHostingSettingsUpdateRequest) error {
	if req.OrganizationVisibilityPolicy != "" {
		if !req.OrganizationVisibilityPolicy.Valid() {
			return apperrors.NewBusiness(apperrors.ErrInvalidArgument, "invalid_organization_visibility_policy", "organizationVisibilityPolicy must be allow_direct, require_approval, or disabled", "全公司公开策略必须为 allow_direct、require_approval 或 disabled")
		}
		next.OrganizationVisibilityPolicy = req.OrganizationVisibilityPolicy
		next.AllowOrganizationVisibility = req.OrganizationVisibilityPolicy != sohaapi.AppHostingOrganizationVisibilityPolicyDisabled
		return nil
	}
	if req.AllowOrganizationVisibility != nil {
		next.AllowOrganizationVisibility = *req.AllowOrganizationVisibility
		if *req.AllowOrganizationVisibility {
			next.OrganizationVisibilityPolicy = sohaapi.AppHostingOrganizationVisibilityPolicyAllowDirect
		} else {
			next.OrganizationVisibilityPolicy = sohaapi.AppHostingOrganizationVisibilityPolicyDisabled
		}
	}
	return nil
}

func applyQuotaLimitsUpdate(next *domainapphosting.Settings, req sohaapi.AppHostingSettingsUpdateRequest) {
	if req.MaxBundleCompressedBytes > 0 {
		next.MaxBundleCompressedBytes = req.MaxBundleCompressedBytes
	}
	if req.MaxBundleUncompressedBytes > 0 {
		next.MaxBundleUncompressedBytes = req.MaxBundleUncompressedBytes
	}
	if req.MaxBundleFileCount > 0 {
		next.MaxBundleFileCount = req.MaxBundleFileCount
	}
	if req.MaxAppsPerOwner > 0 {
		next.MaxAppsPerOwner = req.MaxAppsPerOwner
	}
	if req.RetainedRevisionsPerApp > 0 {
		next.RetainedRevisionsPerApp = req.RetainedRevisionsPerApp
	}
}

func generateOpaqueToken(prefix string, numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate random token: %w", err)
	}
	return prefix + hex.EncodeToString(buf), nil
}

func sha256HexString(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func constantTimeHexEqual(a, b string) bool {
	if len(a) == 0 || len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
