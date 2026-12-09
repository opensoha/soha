package delivery

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type signingKeyReader interface {
	GetSigningKeyByKeyID(ctx context.Context, keyID string) (domaindelivery.SigningKey, error)
}

type bundleSignatureWriter interface {
	UpdateReleaseBundleSignature(context.Context, domaindelivery.ReleaseBundle) (domaindelivery.ReleaseBundle, error)
}

type signingKeyRepository interface {
	signingKeyReader
	ListSigningKeys(ctx context.Context, applicationID string) ([]domaindelivery.SigningKey, error)
	CreateSigningKey(ctx context.Context, key domaindelivery.SigningKey) (domaindelivery.SigningKey, error)
	DeleteSigningKey(ctx context.Context, keyID string) error
}

type runnerIdentityRepository interface {
	ListRunnerIdentities(ctx context.Context) ([]domaindelivery.RunnerIdentity, error)
	GetRunnerIdentityByAgentID(ctx context.Context, agentID string) (domaindelivery.RunnerIdentity, error)
	UpsertRunnerIdentity(ctx context.Context, identity domaindelivery.RunnerIdentity) (domaindelivery.RunnerIdentity, error)
	DeleteRunnerIdentity(ctx context.Context, agentID string) error
}

func (s *Service) AttachReleaseBundleSignature(ctx context.Context, principal domainidentity.Principal, bundleID string, input domaindelivery.ReleaseBundleSignatureInput) (domaindelivery.ReleaseBundle, error) {
	if err := appaccess.AuthorizeAnyRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryBuildsTrigger, appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, "update")); err != nil {
		return domaindelivery.ReleaseBundle{}, err
	}
	bundle, err := s.scopedReleaseBundle(ctx, principal, bundleID)
	if err != nil {
		return domaindelivery.ReleaseBundle{}, err
	}
	if bundle.Status != "ready" || bundle.EffectiveManifestDigest() == "" {
		return domaindelivery.ReleaseBundle{}, fmt.Errorf("%w: release bundle must be ready with an immutable digest", apperrors.ErrInvalidArgument)
	}
	if err := s.verifySubmittedSignature(ctx, bundle, input); err != nil {
		return domaindelivery.ReleaseBundle{}, err
	}
	bundle.SignatureStatus = domaindelivery.SignatureStatusVerified
	bundle.SignatureKeyID = strings.TrimSpace(input.KeyID)
	bundle.SignaturePayload = strings.TrimSpace(input.SignatureBase64)
	bundle.UpdatedAt = time.Now().UTC()
	if writer, ok := s.repository.(bundleSignatureWriter); ok {
		bundle, err = writer.UpdateReleaseBundleSignature(ctx, bundle)
	} else {
		bundle, err = s.repository.UpdateReleaseBundle(ctx, bundle)
	}
	if err == nil {
		s.recordArtifactAction(ctx, principal, "delivery.bundle.signature.attach", "ReleaseBundle", bundle.ID)
	}
	return bundle, err
}

func (s *Service) verifySubmittedSignature(ctx context.Context, bundle domaindelivery.ReleaseBundle, input domaindelivery.ReleaseBundleSignatureInput) error {
	keyID := strings.TrimSpace(input.KeyID)
	if !validEd25519Algorithm(input.Algorithm) || keyID == "" || len(keyID) > 128 || len(input.SignatureBase64) > 512 {
		return fmt.Errorf("%w: an Ed25519 signature and signing key ID are required", apperrors.ErrInvalidArgument)
	}
	repo, ok := s.repository.(signingKeyReader)
	if !ok {
		return fmt.Errorf("%w: bundle signature verification is unavailable", apperrors.ErrServiceUnavailable)
	}
	key, err := repo.GetSigningKeyByKeyID(ctx, keyID)
	if err != nil && !errors.Is(err, apperrors.ErrNotFound) {
		return err
	}
	if err != nil || !key.Enabled || (key.ApplicationID != "" && key.ApplicationID != bundle.ApplicationID) {
		return fmt.Errorf("%w: signing key is missing, disabled, or out of application scope", apperrors.ErrInvalidArgument)
	}
	return domaindelivery.VerifyEd25519BundleSignature(key.PublicKeyPEM, bundle.ApplicationID, bundle.EffectiveManifestDigest(), input.SignatureBase64)
}

func validEd25519Algorithm(value string) bool {
	return firstNonEmpty(value, domaindelivery.SigningAlgorithmEd25519) == domaindelivery.SigningAlgorithmEd25519
}

func (s *Service) ListSigningKeys(ctx context.Context, principal domainidentity.Principal, applicationID string) ([]domaindelivery.SigningKey, error) {
	if err := appaccess.AuthorizeAnyRuntimePermission(ctx, s.permissions, principal,
		appaccess.PermSettingsSystemIntegrationsView, appaccess.PermDeliveryApplicationEnvView, appaccess.PermDeliveryRegistriesView, appaccess.PermDeliveryReleaseBundlesView); err != nil {
		return nil, err
	}
	applicationID = strings.TrimSpace(applicationID)
	if applicationID != "" {
		if err := s.authorizeRuntimeScope(ctx, principal, applicationID, ""); err != nil {
			return nil, err
		}
	}
	repo, ok := s.repository.(signingKeyRepository)
	if !ok {
		return nil, fmt.Errorf("%w: signing keys are unavailable", apperrors.ErrServiceUnavailable)
	}
	keys, err := repo.ListSigningKeys(ctx, applicationID)
	if err != nil {
		return nil, err
	}
	visible := make([]domaindelivery.SigningKey, 0, len(keys))
	for _, key := range keys {
		if key.ApplicationID == "" {
			visible = append(visible, key)
			continue
		}
		ok, err := s.traceScopeVisible(ctx, principal, applicationID, key.ApplicationID, "")
		if err != nil {
			return nil, err
		}
		if ok {
			visible = append(visible, key)
		}
	}
	return visible, nil
}

func (s *Service) CreateSigningKey(ctx context.Context, principal domainidentity.Principal, input domaindelivery.SigningKeyInput) (domaindelivery.SigningKey, error) {
	if err := s.authorizeSigningKeyWrite(ctx, principal, strings.TrimSpace(input.ApplicationID), "create"); err != nil {
		return domaindelivery.SigningKey{}, err
	}
	key, err := newSigningKey(input, principal.UserID)
	if err != nil {
		return domaindelivery.SigningKey{}, err
	}
	repo, ok := s.repository.(signingKeyRepository)
	if !ok {
		return domaindelivery.SigningKey{}, fmt.Errorf("%w: signing keys are unavailable", apperrors.ErrServiceUnavailable)
	}
	key, err = repo.CreateSigningKey(ctx, key)
	if err == nil {
		s.recordArtifactAction(ctx, principal, "delivery.signing-key.create", "DeliverySigningKey", key.KeyID)
	}
	return key, err
}

func newSigningKey(input domaindelivery.SigningKeyInput, actorID string) (domaindelivery.SigningKey, error) {
	now := time.Now().UTC()
	key := domaindelivery.SigningKey{
		ID: uuid.NewString(), KeyID: strings.TrimSpace(input.KeyID), Name: strings.TrimSpace(input.Name),
		ApplicationID: strings.TrimSpace(input.ApplicationID), PublicKeyPEM: strings.TrimSpace(input.PublicKeyPEM),
		Algorithm: domaindelivery.SigningAlgorithmEd25519, Enabled: input.Enabled == nil || *input.Enabled,
		CreatedBy: actorID, CreatedAt: now, UpdatedAt: now,
	}
	if key.KeyID == "" || len(key.KeyID) > 128 || key.Name == "" || len(key.Name) > 128 ||
		len(key.ApplicationID) > 128 || len(key.PublicKeyPEM) > 4096 || !validEd25519Algorithm(input.Algorithm) {
		return domaindelivery.SigningKey{}, fmt.Errorf("%w: invalid signing key configuration", apperrors.ErrInvalidArgument)
	}
	if _, err := domaindelivery.ValidateEd25519PublicKeyPEM(key.PublicKeyPEM); err != nil {
		return domaindelivery.SigningKey{}, err
	}
	return key, nil
}

func (s *Service) DeleteSigningKey(ctx context.Context, principal domainidentity.Principal, keyID string) error {
	if err := appaccess.AuthorizeAnyRuntimePermission(ctx, s.permissions, principal,
		appaccess.ManagedActionPermission(appaccess.PermSettingsSystemIntegrationsManage, "delete"),
		appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, "delete"),
	); err != nil {
		return err
	}
	keyID = strings.TrimSpace(keyID)
	if keyID == "" {
		return fmt.Errorf("%w: keyId is required", apperrors.ErrInvalidArgument)
	}
	repo, ok := s.repository.(signingKeyRepository)
	if !ok {
		return fmt.Errorf("%w: signing keys are unavailable", apperrors.ErrServiceUnavailable)
	}
	key, err := repo.GetSigningKeyByKeyID(ctx, keyID)
	if err != nil {
		return err
	}
	if err := s.authorizeSigningKeyWrite(ctx, principal, key.ApplicationID, "delete"); err != nil {
		return err
	}
	if err := repo.DeleteSigningKey(ctx, keyID); err != nil {
		return err
	}
	s.recordArtifactAction(ctx, principal, "delivery.signing-key.delete", "DeliverySigningKey", keyID)
	return nil
}

func (s *Service) authorizeSigningKeyWrite(ctx context.Context, principal domainidentity.Principal, applicationID, action string) error {
	if applicationID == "" {
		return appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermSettingsSystemIntegrationsManage, action))
	}
	permission := appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, action)
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, permission); err != nil {
		return err
	}
	authorizer, ok := s.applications.(ApplicationPermissionAuthorizer)
	if !ok {
		return apperrors.ErrAccessDenied
	}
	return authorizer.AuthorizeApplicationPermission(ctx, principal, applicationID, permission)
}

func (s *Service) ListRunnerIdentities(ctx context.Context, principal domainidentity.Principal) ([]domaindelivery.RunnerIdentity, error) {
	if err := appaccess.AuthorizeAnyRuntimePermission(ctx, s.permissions, principal,
		appaccess.PermSettingsSystemIntegrationsView, appaccess.PermDeliveryApplicationEnvView, appaccess.PermDeliveryRegistriesView); err != nil {
		return nil, err
	}
	repo, ok := s.repository.(runnerIdentityRepository)
	if !ok {
		return nil, fmt.Errorf("%w: runner identities are unavailable", apperrors.ErrServiceUnavailable)
	}
	return repo.ListRunnerIdentities(ctx)
}

func (s *Service) UpsertRunnerIdentity(ctx context.Context, principal domainidentity.Principal, agentID string, input domaindelivery.RunnerIdentityInput) (domaindelivery.RunnerIdentity, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermSettingsSystemIntegrationsManage, "update")); err != nil {
		return domaindelivery.RunnerIdentity{}, err
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" || len(agentID) > 128 {
		return domaindelivery.RunnerIdentity{}, fmt.Errorf("%w: invalid agentId", apperrors.ErrInvalidArgument)
	}
	labels, err := domaindelivery.ValidateRunnerLabelsMap(input.TrustedLabels)
	if err != nil {
		return domaindelivery.RunnerIdentity{}, err
	}
	repo, ok := s.repository.(runnerIdentityRepository)
	if !ok {
		return domaindelivery.RunnerIdentity{}, fmt.Errorf("%w: runner identities are unavailable", apperrors.ErrServiceUnavailable)
	}
	now := time.Now().UTC()
	identity, err := repo.GetRunnerIdentityByAgentID(ctx, agentID)
	if errors.Is(err, apperrors.ErrNotFound) {
		identity = domaindelivery.RunnerIdentity{ID: uuid.NewString(), AgentID: agentID, Enabled: true, CreatedBy: principal.UserID, CreatedAt: now}
	} else if err != nil {
		return domaindelivery.RunnerIdentity{}, err
	}
	identity.UpdatedBy, identity.UpdatedAt = principal.UserID, now
	identity.DisplayName, identity.Notes = strings.TrimSpace(input.DisplayName), strings.TrimSpace(input.Notes)
	identity.TrustedLabels, identity.AllowSecretLease = labels, input.AllowSecretLease
	identity.AllowedSecretPurposes = input.AllowedSecretPurposes
	if input.Enabled != nil {
		identity.Enabled = *input.Enabled
	}
	identity, err = repo.UpsertRunnerIdentity(ctx, identity)
	if err == nil {
		s.recordArtifactAction(ctx, principal, "delivery.runner-identity.upsert", "DeliveryRunnerIdentity", agentID)
	}
	return identity, err
}

func (s *Service) DeleteRunnerIdentity(ctx context.Context, principal domainidentity.Principal, agentID string) error {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermSettingsSystemIntegrationsManage, "delete")); err != nil {
		return err
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" || len(agentID) > 128 {
		return fmt.Errorf("%w: invalid agentId", apperrors.ErrInvalidArgument)
	}
	repo, ok := s.repository.(runnerIdentityRepository)
	if !ok {
		return fmt.Errorf("%w: runner identities are unavailable", apperrors.ErrServiceUnavailable)
	}
	if err := repo.DeleteRunnerIdentity(ctx, agentID); err != nil {
		return err
	}
	s.recordArtifactAction(ctx, principal, "delivery.runner-identity.delete", "DeliveryRunnerIdentity", agentID)
	return nil
}
