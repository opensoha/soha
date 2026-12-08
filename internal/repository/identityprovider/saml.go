package identityprovider

import (
	"context"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
	"time"

	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"gorm.io/gorm"
)

func (r *Repository) CreateSAMLProvider(ctx context.Context, provider domainprovider.Provider, serviceProvider domainprovider.SAMLServiceProvider, key domainprovider.SAMLSigningKey) (domainprovider.Provider, error) {
	var created domainprovider.Provider
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		repository := &Repository{db: tx}
		var err error
		created, err = repository.CreateProvider(ctx, provider)
		if err != nil {
			return err
		}
		if err := repository.UpsertSAMLServiceProvider(ctx, serviceProvider); err != nil {
			return err
		}
		return repository.CreateSAMLSigningKey(ctx, key)
	})
	if err != nil {
		return domainprovider.Provider{}, err
	}
	return created, nil
}

func (r *Repository) UpdateSAMLProvider(ctx context.Context, provider domainprovider.Provider, serviceProvider domainprovider.SAMLServiceProvider) (domainprovider.Provider, error) {
	var updated domainprovider.Provider
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		repository := &Repository{db: tx}
		var err error
		updated, err = repository.UpdateProvider(ctx, provider)
		if err != nil {
			return err
		}
		return repository.UpsertSAMLServiceProvider(ctx, serviceProvider)
	})
	if err != nil {
		return domainprovider.Provider{}, err
	}
	return updated, nil
}

func (r *Repository) UpsertSAMLServiceProvider(ctx context.Context, item domainprovider.SAMLServiceProvider) error {
	acs, err := json.Marshal(item.AssertionConsumerServiceURLs)
	if err != nil {
		return fmt.Errorf("marshal SAML ACS URLs: %w", err)
	}
	mappings, err := json.Marshal(item.AttributeMappings)
	if err != nil {
		return fmt.Errorf("marshal SAML attribute mappings: %w", err)
	}
	return r.db.WithContext(ctx).Exec(`
		INSERT INTO identity_saml_service_providers (
			provider_id, entity_id, assertion_consumer_service_urls, name_id_format,
			want_authn_requests_signed, want_assertions_signed, signing_certificate_pem,
			attribute_mappings, created_at, updated_at
		) VALUES (?, ?, ?::jsonb, ?, ?, ?, ?, ?::jsonb, ?, ?)
		ON CONFLICT (provider_id) DO UPDATE SET
			entity_id = EXCLUDED.entity_id,
			assertion_consumer_service_urls = EXCLUDED.assertion_consumer_service_urls,
			name_id_format = EXCLUDED.name_id_format,
			want_authn_requests_signed = EXCLUDED.want_authn_requests_signed,
			want_assertions_signed = EXCLUDED.want_assertions_signed,
			signing_certificate_pem = EXCLUDED.signing_certificate_pem,
			attribute_mappings = EXCLUDED.attribute_mappings,
			updated_at = EXCLUDED.updated_at
	`, item.ProviderID, item.EntityID, string(acs), item.NameIDFormat, item.WantAuthnRequestsSigned,
		item.WantAssertionsSigned, item.SigningCertificatePEM, string(mappings), item.CreatedAt, item.UpdatedAt).Error
}

func (r *Repository) GetSAMLServiceProvider(ctx context.Context, providerID string) (domainprovider.SAMLServiceProvider, error) {
	var item domainprovider.SAMLServiceProvider
	var acs, mappings []byte
	err := r.db.WithContext(ctx).Raw(`
		SELECT provider_id, entity_id, assertion_consumer_service_urls, name_id_format,
		       want_authn_requests_signed, want_assertions_signed, signing_certificate_pem,
		       attribute_mappings, created_at, updated_at
		FROM identity_saml_service_providers WHERE provider_id = ? LIMIT 1
	`, strings.TrimSpace(providerID)).Row().Scan(&item.ProviderID, &item.EntityID, &acs, &item.NameIDFormat,
		&item.WantAuthnRequestsSigned, &item.WantAssertionsSigned, &item.SigningCertificatePEM,
		&mappings, &item.CreatedAt, &item.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return item, fmt.Errorf("%w: SAML service provider not found", apperrors.ErrNotFound)
	}
	if err != nil {
		return item, err
	}
	if err := json.Unmarshal(acs, &item.AssertionConsumerServiceURLs); err != nil {
		return item, err
	}
	if err := json.Unmarshal(mappings, &item.AttributeMappings); err != nil {
		return item, err
	}
	return item, nil
}

func (r *Repository) CreateSAMLSigningKey(ctx context.Context, item domainprovider.SAMLSigningKey) error {
	stage := strings.TrimSpace(item.Stage)
	if stage == "" {
		if item.Active {
			stage = domainprovider.SAMLSigningKeyStageActive
		} else {
			stage = domainprovider.SAMLSigningKeyStageStaged
		}
	}
	return r.db.WithContext(ctx).Exec(`
		INSERT INTO identity_saml_signing_keys (
			id, provider_id, encrypted_private_key, certificate_pem, fingerprint_sha256,
			active, stage, not_before, not_after, retire_after, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, item.ID, item.ProviderID, item.EncryptedPrivateKey, item.CertificatePEM, item.FingerprintSHA256,
		item.Active, stage, item.NotBefore.UTC(), item.NotAfter.UTC(), item.RetireAfter, item.CreatedAt.UTC()).Error
}

func (r *Repository) GetActiveSAMLSigningKey(ctx context.Context, providerID string) (domainprovider.SAMLSigningKey, error) {
	now := time.Now().UTC()
	item, err := scanSAMLSigningKey(r.db.WithContext(ctx).Raw(`
		SELECT id, provider_id, encrypted_private_key, certificate_pem, fingerprint_sha256,
		       active, stage, not_before, not_after, retire_after, created_at
		FROM identity_saml_signing_keys
		WHERE provider_id = ? AND active = TRUE AND not_before <= ? AND not_after > ?
		ORDER BY created_at DESC LIMIT 1
	`, strings.TrimSpace(providerID), now, now).Row())
	if errors.Is(err, sql.ErrNoRows) {
		return item, fmt.Errorf("%w: active SAML signing key not found", apperrors.ErrNotFound)
	}
	return item, err
}

// GetLatestActiveSAMLSigningKey returns the active SAML signing key without
// filtering out expired certificates so operators can always rotate out of an
// expired key without deadlocking.
func (r *Repository) GetLatestActiveSAMLSigningKey(ctx context.Context, providerID string) (domainprovider.SAMLSigningKey, error) {
	item, err := scanSAMLSigningKey(r.db.WithContext(ctx).Raw(`
		SELECT id, provider_id, encrypted_private_key, certificate_pem, fingerprint_sha256,
		       active, stage, not_before, not_after, retire_after, created_at
		FROM identity_saml_signing_keys
		WHERE provider_id = ? AND active = TRUE
		ORDER BY created_at DESC LIMIT 1
	`, strings.TrimSpace(providerID)).Row())
	if errors.Is(err, sql.ErrNoRows) {
		return item, fmt.Errorf("%w: active SAML signing key not found", apperrors.ErrNotFound)
	}
	return item, err
}

func (r *Repository) GetSAMLSigningKey(ctx context.Context, certificateID string) (domainprovider.SAMLSigningKey, error) {
	return r.getSAMLSigningKey(ctx, r.db, certificateID, false)
}

func (r *Repository) ListSAMLSigningKeys(ctx context.Context, providerID string) ([]domainprovider.SAMLSigningKey, error) {
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT id, provider_id, encrypted_private_key, certificate_pem, fingerprint_sha256,
		       active, stage, not_before, not_after, retire_after, created_at
		FROM identity_saml_signing_keys
		WHERE provider_id = ?
		ORDER BY active DESC, created_at DESC
	`, strings.TrimSpace(providerID)).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	items := make([]domainprovider.SAMLSigningKey, 0)
	for rows.Next() {
		item, scanErr := scanSAMLSigningKey(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) ListSAMLMetadataSigningKeys(ctx context.Context, providerID string, now time.Time) ([]domainprovider.SAMLSigningKey, error) {
	now = now.UTC()
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT id, provider_id, encrypted_private_key, certificate_pem, fingerprint_sha256,
		       active, stage, not_before, not_after, retire_after, created_at
		FROM identity_saml_signing_keys
		WHERE provider_id = ? AND not_before <= ? AND not_after > ?
		  AND (active = TRUE OR stage = ? OR retire_after > ?)
		ORDER BY active DESC, created_at DESC
	`, strings.TrimSpace(providerID), now, now, domainprovider.SAMLSigningKeyStageStaged, now).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	items := make([]domainprovider.SAMLSigningKey, 0)
	for rows.Next() {
		item, scanErr := scanSAMLSigningKey(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) StageSAMLSigningKey(ctx context.Context, key domainprovider.SAMLSigningKey) (domainprovider.SAMLSigningKey, error) {
	key.Active = false
	key.Stage = domainprovider.SAMLSigningKeyStageStaged
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Replace any previous staged key so metadata stays clean.
		if err := tx.Exec(`DELETE FROM identity_saml_signing_keys WHERE provider_id = ? AND active = FALSE AND stage = ?`,
			strings.TrimSpace(key.ProviderID), domainprovider.SAMLSigningKeyStageStaged).Error; err != nil {
			return err
		}
		return (&Repository{db: tx}).CreateSAMLSigningKey(ctx, key)
	})
	if err != nil {
		return domainprovider.SAMLSigningKey{}, err
	}
	return key, nil
}

func (r *Repository) PromoteStagedSAMLSigningKey(ctx context.Context, providerID, stagedID string, retireAfter time.Time) (domainprovider.SAMLSigningKey, domainprovider.SAMLSigningKey, error) {
	var retiring, promoted domainprovider.SAMLSigningKey
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		if strings.TrimSpace(stagedID) != "" {
			promoted, err = r.getSAMLSigningKey(ctx, tx, stagedID, true)
		} else {
			promoted, err = scanSAMLSigningKey(tx.WithContext(ctx).Raw(`
				SELECT id, provider_id, encrypted_private_key, certificate_pem, fingerprint_sha256,
				       active, stage, not_before, not_after, retire_after, created_at
				FROM identity_saml_signing_keys
				WHERE provider_id = ? AND active = FALSE AND stage = ?
				ORDER BY created_at DESC LIMIT 1 FOR UPDATE
			`, strings.TrimSpace(providerID), domainprovider.SAMLSigningKeyStageStaged).Row())
			if errors.Is(err, sql.ErrNoRows) {
				err = fmt.Errorf("%w: no staged SAML certificate to promote", apperrors.ErrNotFound)
			}
		}
		if err != nil {
			return err
		}
		if promoted.ProviderID != strings.TrimSpace(providerID) || promoted.Stage != domainprovider.SAMLSigningKeyStageStaged || promoted.Active {
			return fmt.Errorf("%w: SAML certificate is not staged for this provider", apperrors.ErrConflict)
		}
		retiring, err = scanSAMLSigningKey(tx.WithContext(ctx).Raw(`
			SELECT id, provider_id, encrypted_private_key, certificate_pem, fingerprint_sha256,
			       active, stage, not_before, not_after, retire_after, created_at
			FROM identity_saml_signing_keys
			WHERE provider_id = ? AND active = TRUE
			ORDER BY created_at DESC LIMIT 1 FOR UPDATE
		`, strings.TrimSpace(providerID)).Row())
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err := validateStagedSAMLCertificate(promoted, time.Now().UTC()); err != nil {
			return err
		}
		if retiring.ID != "" {
			if err := tx.Exec(`UPDATE identity_saml_signing_keys SET active = FALSE, stage = ?, retire_after = ? WHERE id = ?`,
				domainprovider.SAMLSigningKeyStageRetiring, retireAfter.UTC(), retiring.ID).Error; err != nil {
				return err
			}
			retiring.Active = false
			retiring.Stage = domainprovider.SAMLSigningKeyStageRetiring
			when := retireAfter.UTC()
			retiring.RetireAfter = &when
		}
		res := tx.Exec(`UPDATE identity_saml_signing_keys SET active = TRUE, stage = ? WHERE id = ? AND active = FALSE`,
			domainprovider.SAMLSigningKeyStageActive, promoted.ID)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return fmt.Errorf("%w: staged SAML certificate could not be promoted", apperrors.ErrConflict)
		}
		promoted.Active = true
		promoted.Stage = domainprovider.SAMLSigningKeyStageActive
		return nil
	})
	if err != nil {
		return domainprovider.SAMLSigningKey{}, domainprovider.SAMLSigningKey{}, err
	}
	return retiring, promoted, nil
}

func validateStagedSAMLCertificate(key domainprovider.SAMLSigningKey, now time.Time) error {
	block, _ := pem.Decode([]byte(key.CertificatePEM))
	if block == nil || block.Type != "CERTIFICATE" {
		return fmt.Errorf("%w: staged SAML certificate has invalid PEM", apperrors.ErrInvalidArgument)
	}
	certificate, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return fmt.Errorf("%w: staged SAML certificate could not be parsed", apperrors.ErrInvalidArgument)
	}
	if now.Before(key.NotBefore) || !now.Before(key.NotAfter) ||
		now.Before(certificate.NotBefore) || !now.Before(certificate.NotAfter) {
		return fmt.Errorf("%w: staged SAML certificate is outside its validity period", apperrors.ErrInvalidArgument)
	}
	return nil
}

func (r *Repository) RotateSAMLSigningKey(ctx context.Context, certificateID string, next domainprovider.SAMLSigningKey, retireAfter time.Time) (domainprovider.SAMLSigningKey, domainprovider.SAMLSigningKey, error) {
	var retiring domainprovider.SAMLSigningKey
	next.Active = true
	next.Stage = domainprovider.SAMLSigningKeyStageActive
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		retiring, err = r.getSAMLSigningKey(ctx, tx, certificateID, true)
		if err != nil {
			return err
		}
		if !retiring.Active || retiring.ProviderID != next.ProviderID {
			return fmt.Errorf("%w: SAML certificate is not the active provider certificate", apperrors.ErrConflict)
		}
		result := tx.Exec(`UPDATE identity_saml_signing_keys SET active = FALSE, stage = ?, retire_after = ? WHERE id = ? AND active = TRUE`,
			domainprovider.SAMLSigningKeyStageRetiring, retireAfter.UTC(), retiring.ID)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return fmt.Errorf("%w: SAML certificate was already rotated", apperrors.ErrConflict)
		}
		return (&Repository{db: tx}).CreateSAMLSigningKey(ctx, next)
	})
	if err != nil {
		return domainprovider.SAMLSigningKey{}, domainprovider.SAMLSigningKey{}, err
	}
	when := retireAfter.UTC()
	retiring.Active, retiring.Stage, retiring.RetireAfter = false, domainprovider.SAMLSigningKeyStageRetiring, &when
	return retiring, next, nil
}

func (r *Repository) getSAMLSigningKey(ctx context.Context, db *gorm.DB, certificateID string, forUpdate bool) (domainprovider.SAMLSigningKey, error) {
	query := `SELECT id, provider_id, encrypted_private_key, certificate_pem, fingerprint_sha256, active, stage, not_before, not_after, retire_after, created_at FROM identity_saml_signing_keys WHERE id = ? LIMIT 1`
	if forUpdate {
		query += ` FOR UPDATE`
	}
	item, err := scanSAMLSigningKey(db.WithContext(ctx).Raw(query, strings.TrimSpace(certificateID)).Row())
	if errors.Is(err, sql.ErrNoRows) {
		return item, fmt.Errorf("%w: SAML certificate not found", apperrors.ErrNotFound)
	}
	return item, err
}

func scanSAMLSigningKey(row interface{ Scan(...any) error }) (domainprovider.SAMLSigningKey, error) {
	var item domainprovider.SAMLSigningKey
	err := row.Scan(&item.ID, &item.ProviderID, &item.EncryptedPrivateKey, &item.CertificatePEM, &item.FingerprintSHA256, &item.Active, &item.Stage, &item.NotBefore, &item.NotAfter, &item.RetireAfter, &item.CreatedAt)
	return item, err
}

func (r *Repository) ConsumeSAMLReplayKey(ctx context.Context, providerID, kind, replayKey string, expiresAt time.Time) error {
	result := r.db.WithContext(ctx).Exec(`
		INSERT INTO identity_saml_replay_keys (replay_key, provider_id, kind, expires_at)
		VALUES (?, ?, ?, ?) ON CONFLICT (provider_id, kind, replay_key) DO NOTHING
	`, strings.TrimSpace(replayKey), strings.TrimSpace(providerID), strings.TrimSpace(kind), expiresAt)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("%w: SAML %s was already consumed", apperrors.ErrConflict, kind)
	}
	return nil
}

func (r *Repository) CreateSAMLPendingRequest(ctx context.Context, item domainprovider.SAMLPendingRequest) error {
	if err := r.db.WithContext(ctx).Exec(`DELETE FROM identity_saml_pending_requests WHERE expires_at <= ?`, item.CreatedAt.UTC()).Error; err != nil {
		return err
	}
	return r.db.WithContext(ctx).Exec(`
		INSERT INTO identity_saml_pending_requests (
			token, provider_id, method, encoded_request, relay_state, raw_query,
			browser_binding_hash, request_id, sp_entity_id, acs_url, force_authn, is_passive, name_id_policy, validated_at,
			expires_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, item.Token, item.ProviderID, item.Method, item.Encoded, item.RelayState, item.RawQuery,
		item.BrowserBindingHash, item.RequestID, item.SPEntityID, item.ACSURL, item.ForceAuthn, item.IsPassive, item.NameIDPolicy, item.ValidatedAt,
		item.ExpiresAt.UTC(), item.CreatedAt.UTC()).Error
}

func (r *Repository) ConsumeSAMLPendingRequest(ctx context.Context, token, providerID string, now time.Time) (domainprovider.SAMLPendingRequest, error) {
	var item domainprovider.SAMLPendingRequest
	err := r.db.WithContext(ctx).Raw(`
		DELETE FROM identity_saml_pending_requests
		WHERE token = ? AND provider_id = ? AND expires_at > ?
		RETURNING token, provider_id, method, encoded_request, relay_state, raw_query,
		          browser_binding_hash, request_id, sp_entity_id, acs_url, force_authn, is_passive, name_id_policy, validated_at,
		          expires_at, created_at
	`, token, providerID, now.UTC()).Row().Scan(
		&item.Token, &item.ProviderID, &item.Method, &item.Encoded, &item.RelayState,
		&item.RawQuery, &item.BrowserBindingHash, &item.RequestID, &item.SPEntityID, &item.ACSURL,
		&item.ForceAuthn, &item.IsPassive, &item.NameIDPolicy, &item.ValidatedAt,
		&item.ExpiresAt, &item.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return item, fmt.Errorf("%w: SAML login request is missing or expired", apperrors.ErrUnauthorized)
	}
	return item, err
}
