package identityprovider

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	domainportal "github.com/opensoha/soha/internal/domain/providerportal"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"gorm.io/gorm"
)

type Repository struct {
	db *gorm.DB
}

func New(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) ResolveOutpostRuntimeVersion(ctx context.Context, outpostID, digest string) (int64, error) {
	outpostID, digest = strings.TrimSpace(outpostID), strings.TrimSpace(digest)
	if outpostID == "" || digest == "" {
		return 0, fmt.Errorf("%w: outpost ID and configuration digest are required", apperrors.ErrInvalidArgument)
	}
	var version int64
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtext(?))`, "identity-outpost-runtime:"+outpostID).Error; err != nil {
			return err
		}
		var currentDigest string
		err := tx.Raw(`SELECT configuration_digest, configuration_version FROM identity_outpost_runtime_versions WHERE outpost_id = ? FOR UPDATE`, outpostID).Row().Scan(&currentDigest, &version)
		if errors.Is(err, sql.ErrNoRows) {
			version = 1
			return tx.Exec(`INSERT INTO identity_outpost_runtime_versions (outpost_id, configuration_digest, configuration_version, updated_at) VALUES (?, ?, ?, ?)`, outpostID, digest, version, time.Now().UTC()).Error
		}
		if err != nil {
			return err
		}
		if currentDigest == digest {
			return nil
		}
		version++
		return tx.Exec(`UPDATE identity_outpost_runtime_versions SET configuration_digest = ?, configuration_version = ?, updated_at = ? WHERE outpost_id = ?`, digest, version, time.Now().UTC(), outpostID).Error
	})
	return version, err
}

func (r *Repository) ListProviders(ctx context.Context, filter domainprovider.ProviderFilter) ([]domainprovider.Provider, error) {
	var builder strings.Builder
	args := make([]any, 0)
	builder.WriteString(`
		SELECT id, application_id, name, type, enabled, config, secret_refs, status,
		       created_by, updated_by, created_at, updated_at
		FROM identity_providers
		WHERE 1 = 1
	`)
	if strings.TrimSpace(filter.ApplicationID) != "" {
		builder.WriteString(` AND application_id = ?`)
		args = append(args, strings.TrimSpace(filter.ApplicationID))
	}
	if strings.TrimSpace(filter.Type) != "" {
		builder.WriteString(` AND type = ?`)
		args = append(args, strings.TrimSpace(filter.Type))
	}
	if strings.TrimSpace(filter.Status) != "" {
		builder.WriteString(` AND status = ?`)
		args = append(args, strings.TrimSpace(filter.Status))
	}
	builder.WriteString(` ORDER BY name ASC, id ASC`)
	if filter.Limit > 0 {
		builder.WriteString(` LIMIT ?`)
		args = append(args, filter.Limit)
	}
	if filter.Offset > 0 {
		builder.WriteString(` OFFSET ?`)
		args = append(args, filter.Offset)
	}
	rows, err := r.db.WithContext(ctx).Raw(builder.String(), args...).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	items := make([]domainprovider.Provider, 0)
	for rows.Next() {
		item, err := scanProvider(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) GetProvider(ctx context.Context, providerID string) (domainprovider.Provider, error) {
	row := r.db.WithContext(ctx).Raw(`
		SELECT id, application_id, name, type, enabled, config, secret_refs, status,
		       created_by, updated_by, created_at, updated_at
		FROM identity_providers
		WHERE id = ?
		LIMIT 1
	`, strings.TrimSpace(providerID)).Row()
	item, err := scanProvider(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domainprovider.Provider{}, fmt.Errorf("%w: identity provider not found", apperrors.ErrNotFound)
		}
		return domainprovider.Provider{}, err
	}
	return item, nil
}

func (r *Repository) CreateProvider(ctx context.Context, item domainprovider.Provider) (domainprovider.Provider, error) {
	config, err := marshalJSON(item.Config)
	if err != nil {
		return domainprovider.Provider{}, fmt.Errorf("marshal provider config: %w", err)
	}
	secretRefs, err := marshalJSON(item.SecretRefs)
	if err != nil {
		return domainprovider.Provider{}, fmt.Errorf("marshal provider secret refs: %w", err)
	}
	if err := r.db.WithContext(ctx).Exec(`
		INSERT INTO identity_providers (
			id, application_id, name, type, enabled, config, secret_refs, status,
			created_by, updated_by, created_at, updated_at
		)
		VALUES (?, ?, ?, ?, ?, ?::jsonb, ?::jsonb, ?, ?, ?, ?, ?)
	`, item.ID, item.ApplicationID, item.Name, item.Type, item.Enabled, config, secretRefs,
		item.Status, item.CreatedBy, item.UpdatedBy, item.CreatedAt, item.UpdatedAt).Error; err != nil {
		return domainprovider.Provider{}, err
	}
	return r.GetProvider(ctx, item.ID)
}

func (r *Repository) UpdateProvider(ctx context.Context, item domainprovider.Provider) (domainprovider.Provider, error) {
	config, err := marshalJSON(item.Config)
	if err != nil {
		return domainprovider.Provider{}, fmt.Errorf("marshal provider config: %w", err)
	}
	secretRefs, err := marshalJSON(item.SecretRefs)
	if err != nil {
		return domainprovider.Provider{}, fmt.Errorf("marshal provider secret refs: %w", err)
	}
	result := r.db.WithContext(ctx).Exec(`
		UPDATE identity_providers
		SET application_id = ?, name = ?, type = ?, enabled = ?, config = ?::jsonb,
		    secret_refs = ?::jsonb, status = ?, updated_by = ?, updated_at = ?
		WHERE id = ?
	`, item.ApplicationID, item.Name, item.Type, item.Enabled, config, secretRefs,
		item.Status, item.UpdatedBy, item.UpdatedAt, item.ID)
	if result.Error != nil {
		return domainprovider.Provider{}, result.Error
	}
	if result.RowsAffected == 0 {
		return domainprovider.Provider{}, fmt.Errorf("%w: identity provider not found", apperrors.ErrNotFound)
	}
	return r.GetProvider(ctx, item.ID)
}

func (r *Repository) DeleteProvider(ctx context.Context, providerID string) error {
	result := r.db.WithContext(ctx).Exec(`DELETE FROM identity_providers WHERE id = ?`, strings.TrimSpace(providerID))
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("%w: identity provider not found", apperrors.ErrNotFound)
	}
	return nil
}

func (r *Repository) GetProviderApplication(ctx context.Context, providerID string) (domainportal.Application, error) {
	row := r.db.WithContext(ctx).Raw(`
		SELECT a.id, a.slug, a.name, a.description, a.icon_url, a.category, a.tags, a.launch_url, a.provider_id,
		       a.provider_type, a.portal_visible, a.featured, a.sort_order, a.status, a.metadata,
		       a.created_by, a.updated_by, a.created_at, a.updated_at
		FROM identity_providers p
		INNER JOIN identity_applications a ON a.id = p.application_id
		WHERE p.id = ?
		LIMIT 1
	`, strings.TrimSpace(providerID)).Row()
	item, err := scanApplication(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domainportal.Application{}, fmt.Errorf("%w: identity provider application not found", apperrors.ErrNotFound)
		}
		return domainportal.Application{}, err
	}
	assignments, err := r.listAssignments(ctx, []string{item.ID})
	if err != nil {
		return domainportal.Application{}, err
	}
	item.Assignments = assignments[item.ID]
	return item, nil
}

func (r *Repository) ListOutposts(ctx context.Context, filter domainprovider.OutpostFilter) ([]domainprovider.Outpost, error) {
	var builder strings.Builder
	args := make([]any, 0)
	builder.WriteString(`
		SELECT o.id, o.name, o.mode, o.endpoint, o.token_hash, o.metadata,
		       o.created_by, o.updated_by, o.created_at, o.updated_at,
		       o.forward_auth_url, o.claimed_agent_id, o.protocol_version, o.runtime_version,
		       COALESCE(v.configuration_version, 0), o.applied_configuration_version,
		       o.configuration_expires_at, o.last_heartbeat_at, o.runtime_status, o.runtime_reason
		FROM identity_outposts o
		LEFT JOIN identity_outpost_runtime_versions v ON v.outpost_id = o.id
		WHERE 1 = 1
	`)
	if strings.TrimSpace(filter.Mode) != "" {
		builder.WriteString(` AND o.mode = ?`)
		args = append(args, strings.TrimSpace(filter.Mode))
	}
	builder.WriteString(` ORDER BY o.name ASC, o.id ASC`)
	if filter.Limit > 0 {
		builder.WriteString(` LIMIT ?`)
		args = append(args, filter.Limit)
	}
	if filter.Offset > 0 {
		builder.WriteString(` OFFSET ?`)
		args = append(args, filter.Offset)
	}
	rows, err := r.db.WithContext(ctx).Raw(builder.String(), args...).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	items := make([]domainprovider.Outpost, 0)
	for rows.Next() {
		item, err := scanOutpost(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) GetOutpost(ctx context.Context, outpostID string) (domainprovider.Outpost, error) {
	row := r.db.WithContext(ctx).Raw(`
		SELECT o.id, o.name, o.mode, o.endpoint, o.token_hash, o.metadata,
		       o.created_by, o.updated_by, o.created_at, o.updated_at,
		       o.forward_auth_url, o.claimed_agent_id, o.protocol_version, o.runtime_version,
		       COALESCE(v.configuration_version, 0), o.applied_configuration_version,
		       o.configuration_expires_at, o.last_heartbeat_at, o.runtime_status, o.runtime_reason
		FROM identity_outposts o
		LEFT JOIN identity_outpost_runtime_versions v ON v.outpost_id = o.id
		WHERE o.id = ?
		LIMIT 1
	`, strings.TrimSpace(outpostID)).Row()
	item, err := scanOutpost(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domainprovider.Outpost{}, fmt.Errorf("%w: identity outpost not found", apperrors.ErrNotFound)
		}
		return domainprovider.Outpost{}, err
	}
	return item, nil
}

func (r *Repository) CreateOutpost(ctx context.Context, item domainprovider.Outpost) (domainprovider.Outpost, error) {
	metadata, err := marshalJSON(item.Metadata)
	if err != nil {
		return domainprovider.Outpost{}, fmt.Errorf("marshal outpost metadata: %w", err)
	}
	if err := r.db.WithContext(ctx).Exec(`
		INSERT INTO identity_outposts (
			id, name, mode, endpoint, token_hash, metadata,
			created_by, updated_by, created_at, updated_at, forward_auth_url
		)
		VALUES (?, ?, ?, ?, ?, ?::jsonb, ?, ?, ?, ?, ?)
	`, item.ID, item.Name, item.Mode, nullableString(item.Endpoint), nullableString(item.TokenHash),
		metadata,
		item.CreatedBy, item.UpdatedBy, item.CreatedAt, item.UpdatedAt, nullableString(item.ForwardAuthURL)).Error; err != nil {
		return domainprovider.Outpost{}, err
	}
	return r.GetOutpost(ctx, item.ID)
}

func (r *Repository) UpdateOutpost(ctx context.Context, item domainprovider.Outpost) (domainprovider.Outpost, error) {
	metadata, err := marshalJSON(item.Metadata)
	if err != nil {
		return domainprovider.Outpost{}, fmt.Errorf("marshal outpost metadata: %w", err)
	}
	result := r.db.WithContext(ctx).Exec(`
		UPDATE identity_outposts
		SET name = ?, mode = ?, endpoint = ?, forward_auth_url = ?,
		    metadata = ?::jsonb, updated_by = ?, updated_at = ?
		WHERE id = ?
	`, item.Name, item.Mode, nullableString(item.Endpoint), nullableString(item.ForwardAuthURL),
		metadata, item.UpdatedBy, item.UpdatedAt, item.ID)
	if result.Error != nil {
		return domainprovider.Outpost{}, result.Error
	}
	if result.RowsAffected == 0 {
		return domainprovider.Outpost{}, fmt.Errorf("%w: identity outpost not found", apperrors.ErrNotFound)
	}
	return r.GetOutpost(ctx, item.ID)
}

func (r *Repository) DeleteOutpost(ctx context.Context, outpostID string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Runtime binding and control take the same parent lock.
		var id string
		err := tx.Raw(`SELECT id FROM identity_outposts WHERE id = ? FOR UPDATE`, strings.TrimSpace(outpostID)).Row().Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: identity outpost not found", apperrors.ErrNotFound)
		}
		if err != nil {
			return err
		}
		var bound bool
		if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM identity_outpost_runtime_deployments WHERE outpost_id = ?)`, id).Row().Scan(&bound); err != nil {
			return err
		}
		if bound {
			return fmt.Errorf("%w: outpost has a reserved runtime slot", apperrors.ErrConflict)
		}
		return tx.Exec(`DELETE FROM identity_outposts WHERE id = ?`, id).Error
	})
}

func (r *Repository) ListOIDCClients(ctx context.Context, providerID string) ([]domainprovider.OIDCClient, error) {
	query := `
		SELECT id, provider_id, client_id, client_type, client_secret_hash,
		       COALESCE(client_secret_ciphertext, ''), COALESCE(client_secret_hash_at_encryption, ''),
		       redirect_uris, redirect_uri_regexes, post_logout_redirect_uris, allowed_scopes,
		       allowed_grant_types, require_pkce, access_token_ttl_seconds, id_token_ttl_seconds,
		       refresh_token_ttl_seconds, consent_policy, backchannel_logout_uri,
		       backchannel_logout_session_required, status, created_at, updated_at
		FROM identity_oidc_clients`
	args := make([]any, 0, 1)
	if providerID = strings.TrimSpace(providerID); providerID != "" {
		query += " WHERE provider_id = ?"
		args = append(args, providerID)
	}
	query += " ORDER BY client_id ASC, id ASC"
	rows, err := r.db.WithContext(ctx).Raw(query, args...).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	items := make([]domainprovider.OIDCClient, 0)
	for rows.Next() {
		item, err := scanOIDCClient(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) GetOIDCClient(ctx context.Context, id string) (domainprovider.OIDCClient, error) {
	row := r.db.WithContext(ctx).Raw(`
		SELECT id, provider_id, client_id, client_type, client_secret_hash,
		       COALESCE(client_secret_ciphertext, ''), COALESCE(client_secret_hash_at_encryption, ''),
		       redirect_uris, redirect_uri_regexes, post_logout_redirect_uris, allowed_scopes,
		       allowed_grant_types, require_pkce, access_token_ttl_seconds, id_token_ttl_seconds,
		       refresh_token_ttl_seconds, consent_policy, backchannel_logout_uri,
		       backchannel_logout_session_required, status, created_at, updated_at
		FROM identity_oidc_clients
		WHERE id = ?
		LIMIT 1
	`, strings.TrimSpace(id)).Row()
	item, err := scanOIDCClient(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domainprovider.OIDCClient{}, fmt.Errorf("%w: oidc client not found", apperrors.ErrNotFound)
		}
		return domainprovider.OIDCClient{}, err
	}
	return item, nil
}

func (r *Repository) GetOIDCClientByClientID(ctx context.Context, clientID string) (domainprovider.OIDCClient, error) {
	row := r.db.WithContext(ctx).Raw(`
		SELECT id, provider_id, client_id, client_type, client_secret_hash,
		       COALESCE(client_secret_ciphertext, ''), COALESCE(client_secret_hash_at_encryption, ''),
		       redirect_uris, redirect_uri_regexes, post_logout_redirect_uris, allowed_scopes,
		       allowed_grant_types, require_pkce, access_token_ttl_seconds, id_token_ttl_seconds,
		       refresh_token_ttl_seconds, consent_policy, backchannel_logout_uri,
		       backchannel_logout_session_required, status, created_at, updated_at
		FROM identity_oidc_clients
		WHERE client_id = ?
		LIMIT 1
	`, strings.TrimSpace(clientID)).Row()
	item, err := scanOIDCClient(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domainprovider.OIDCClient{}, fmt.Errorf("%w: oidc client not found", apperrors.ErrNotFound)
		}
		return domainprovider.OIDCClient{}, err
	}
	return item, nil
}

func (r *Repository) CreateOIDCClient(ctx context.Context, item domainprovider.OIDCClient) (domainprovider.OIDCClient, error) {
	redirectURIs, err := marshalJSON(item.RedirectURIs)
	if err != nil {
		return domainprovider.OIDCClient{}, fmt.Errorf("marshal redirect uris: %w", err)
	}
	redirectURIRegexes, err := marshalJSON(item.RedirectURIRegexes)
	if err != nil {
		return domainprovider.OIDCClient{}, fmt.Errorf("marshal redirect uri regexes: %w", err)
	}
	postLogoutRedirectURIs, err := marshalJSON(item.PostLogoutRedirectURIs)
	if err != nil {
		return domainprovider.OIDCClient{}, fmt.Errorf("marshal post logout redirect uris: %w", err)
	}
	scopes, err := marshalJSON(item.AllowedScopes)
	if err != nil {
		return domainprovider.OIDCClient{}, fmt.Errorf("marshal allowed scopes: %w", err)
	}
	grantTypes, err := marshalJSON(item.AllowedGrantTypes)
	if err != nil {
		return domainprovider.OIDCClient{}, fmt.Errorf("marshal allowed grant types: %w", err)
	}
	if err := r.db.WithContext(ctx).Exec(`
		INSERT INTO identity_oidc_clients (
			id, provider_id, client_id, client_type, client_secret_hash, client_secret_ciphertext, client_secret_hash_at_encryption,
			redirect_uris, redirect_uri_regexes, post_logout_redirect_uris, allowed_scopes,
			allowed_grant_types, require_pkce, access_token_ttl_seconds, id_token_ttl_seconds,
			refresh_token_ttl_seconds, consent_policy, backchannel_logout_uri, backchannel_logout_session_required,
			status, created_at, updated_at
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?::jsonb, ?::jsonb, ?::jsonb, ?::jsonb, ?::jsonb, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, item.ID, item.ProviderID, item.ClientID, item.ClientType, item.ClientSecretHash,
		nullableString(item.ClientSecretCiphertext), nullableString(item.ClientSecretHashAtEncryption), redirectURIs, redirectURIRegexes, postLogoutRedirectURIs, scopes, grantTypes,
		item.RequirePKCE, item.AccessTokenTTLSeconds, item.IDTokenTTLSeconds, item.RefreshTokenTTLSeconds,
		firstNonEmpty(item.ConsentPolicy, domainprovider.OIDCConsentPolicySkip), strings.TrimSpace(item.BackchannelLogoutURI), item.BackchannelLogoutSessionRequired,
		item.Status, item.CreatedAt, item.UpdatedAt).Error; err != nil {
		return domainprovider.OIDCClient{}, err
	}
	return r.GetOIDCClient(ctx, item.ID)
}

func (r *Repository) UpdateOIDCClient(ctx context.Context, item domainprovider.OIDCClient) (domainprovider.OIDCClient, error) {
	redirectURIs, err := marshalJSON(item.RedirectURIs)
	if err != nil {
		return domainprovider.OIDCClient{}, fmt.Errorf("marshal redirect uris: %w", err)
	}
	redirectURIRegexes, err := marshalJSON(item.RedirectURIRegexes)
	if err != nil {
		return domainprovider.OIDCClient{}, fmt.Errorf("marshal redirect uri regexes: %w", err)
	}
	postLogoutRedirectURIs, err := marshalJSON(item.PostLogoutRedirectURIs)
	if err != nil {
		return domainprovider.OIDCClient{}, fmt.Errorf("marshal post logout redirect uris: %w", err)
	}
	scopes, err := marshalJSON(item.AllowedScopes)
	if err != nil {
		return domainprovider.OIDCClient{}, fmt.Errorf("marshal allowed scopes: %w", err)
	}
	grantTypes, err := marshalJSON(item.AllowedGrantTypes)
	if err != nil {
		return domainprovider.OIDCClient{}, fmt.Errorf("marshal allowed grant types: %w", err)
	}
	result := r.db.WithContext(ctx).Exec(`
		UPDATE identity_oidc_clients
		SET provider_id = ?, client_id = ?, client_type = ?, client_secret_hash = ?,
		    client_secret_ciphertext = ?, client_secret_hash_at_encryption = ?, redirect_uris = ?::jsonb,
		    redirect_uri_regexes = ?::jsonb, post_logout_redirect_uris = ?::jsonb, allowed_scopes = ?::jsonb, allowed_grant_types = ?::jsonb, require_pkce = ?,
		    access_token_ttl_seconds = ?, id_token_ttl_seconds = ?, refresh_token_ttl_seconds = ?,
		    consent_policy = ?, backchannel_logout_uri = ?, backchannel_logout_session_required = ?,
		    status = ?, updated_at = ?
		WHERE id = ?
	`, item.ProviderID, item.ClientID, item.ClientType, item.ClientSecretHash,
		nullableString(item.ClientSecretCiphertext), nullableString(item.ClientSecretHashAtEncryption), redirectURIs, redirectURIRegexes, postLogoutRedirectURIs, scopes, grantTypes,
		item.RequirePKCE, item.AccessTokenTTLSeconds, item.IDTokenTTLSeconds, item.RefreshTokenTTLSeconds,
		firstNonEmpty(item.ConsentPolicy, domainprovider.OIDCConsentPolicySkip), strings.TrimSpace(item.BackchannelLogoutURI), item.BackchannelLogoutSessionRequired,
		item.Status, item.UpdatedAt, item.ID)
	if result.Error != nil {
		return domainprovider.OIDCClient{}, result.Error
	}
	if result.RowsAffected == 0 {
		return domainprovider.OIDCClient{}, fmt.Errorf("%w: oidc client not found", apperrors.ErrNotFound)
	}
	return r.GetOIDCClient(ctx, item.ID)
}

func (r *Repository) DeleteOIDCClient(ctx context.Context, id string) error {
	result := r.db.WithContext(ctx).Exec(`DELETE FROM identity_oidc_clients WHERE id = ?`, strings.TrimSpace(id))
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("%w: oidc client not found", apperrors.ErrNotFound)
	}
	return nil
}

func (r *Repository) GetActiveSigningKey(ctx context.Context, providerID string) (domainprovider.SigningKey, error) {
	row := r.db.WithContext(ctx).Raw(`
		SELECT id, provider_id, key_id, algorithm, encrypted_private_key, public_jwk, active, created_at, rotated_at
		FROM identity_provider_signing_keys
		WHERE provider_id = ? AND active = TRUE
		ORDER BY created_at DESC
		LIMIT 1
	`, strings.TrimSpace(providerID)).Row()
	item, err := scanSigningKey(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domainprovider.SigningKey{}, fmt.Errorf("%w: oidc signing key not found", apperrors.ErrNotFound)
		}
		return domainprovider.SigningKey{}, err
	}
	return item, nil
}

func (r *Repository) CreateSigningKey(ctx context.Context, item domainprovider.SigningKey) (domainprovider.SigningKey, error) {
	publicJWK, err := marshalJSON(item.PublicJWK)
	if err != nil {
		return domainprovider.SigningKey{}, fmt.Errorf("marshal public jwk: %w", err)
	}
	if err := r.db.WithContext(ctx).Exec(`
		INSERT INTO identity_provider_signing_keys (
			id, provider_id, key_id, algorithm, encrypted_private_key, public_jwk, active, created_at, rotated_at
		)
		VALUES (?, ?, ?, ?, ?, ?::jsonb, ?, ?, ?)
		ON CONFLICT (provider_id) WHERE (active = true) DO NOTHING
	`, item.ID, item.ProviderID, item.KeyID, item.Algorithm, item.EncryptedPrivateKey, publicJWK,
		item.Active, item.CreatedAt, item.RotatedAt).Error; err != nil {
		return domainprovider.SigningKey{}, err
	}
	return r.GetActiveSigningKey(ctx, item.ProviderID)
}

func (r *Repository) RotateSigningKey(ctx context.Context, providerID string, item domainprovider.SigningKey, now time.Time) (domainprovider.SigningKey, error) {
	publicJWK, err := marshalJSON(item.PublicJWK)
	if err != nil {
		return domainprovider.SigningKey{}, fmt.Errorf("marshal public jwk: %w", err)
	}
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`
			UPDATE identity_provider_signing_keys
			SET active = FALSE, rotated_at = COALESCE(rotated_at, ?)
			WHERE provider_id = ? AND active = TRUE
		`, now, strings.TrimSpace(providerID)).Error; err != nil {
			return err
		}
		return tx.Exec(`
			INSERT INTO identity_provider_signing_keys (
				id, provider_id, key_id, algorithm, encrypted_private_key, public_jwk, active, created_at, rotated_at
			) VALUES (?, ?, ?, ?, ?, ?::jsonb, TRUE, ?, NULL)
		`, item.ID, item.ProviderID, item.KeyID, item.Algorithm, item.EncryptedPrivateKey, publicJWK, item.CreatedAt).Error
	})
	if err != nil {
		return domainprovider.SigningKey{}, err
	}
	return r.GetActiveSigningKey(ctx, providerID)
}

func (r *Repository) ListActivePublicKeys(ctx context.Context) ([]domainprovider.SigningKey, error) {
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT id, provider_id, key_id, algorithm, '' AS encrypted_private_key, public_jwk, active, created_at, rotated_at
		FROM identity_provider_signing_keys
		WHERE active = TRUE OR rotated_at > now() - interval '24 hours'
		ORDER BY created_at DESC
	`).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	items := make([]domainprovider.SigningKey, 0)
	for rows.Next() {
		item, err := scanSigningKey(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) CreateAuthorizationCode(ctx context.Context, item domainprovider.AuthorizationCode) error {
	scopes, err := marshalJSON(item.Scopes)
	if err != nil {
		return fmt.Errorf("marshal authorization code scopes: %w", err)
	}
	metadata, err := marshalJSON(item.Metadata)
	if err != nil {
		return fmt.Errorf("marshal authorization code metadata: %w", err)
	}
	return r.db.WithContext(ctx).Exec(`
		INSERT INTO identity_authorization_codes (
			id, provider_id, client_id, user_id, code_hash, redirect_uri, scopes, nonce,
			code_challenge, code_challenge_method, expires_at, consumed_at, created_at, metadata
		)
		VALUES (?, ?, ?, ?, ?, ?, ?::jsonb, ?, ?, ?, ?, ?, ?, ?::jsonb)
	`, item.ID, item.ProviderID, item.ClientID, item.UserID, item.CodeHash, item.RedirectURI, scopes,
		nullableString(item.Nonce), nullableString(item.CodeChallenge), nullableString(item.CodeChallengeMethod),
		item.ExpiresAt, item.ConsumedAt, item.CreatedAt, metadata).Error
}

func (r *Repository) GetAuthorizationCode(ctx context.Context, codeHash string, now time.Time) (domainprovider.AuthorizationCode, error) {
	row := r.db.WithContext(ctx).Raw(`
		SELECT id, provider_id, client_id, user_id, code_hash, redirect_uri, scopes, nonce,
		       code_challenge, code_challenge_method, expires_at, consumed_at, created_at, metadata
		FROM identity_authorization_codes
		WHERE code_hash = ? AND (expires_at > ? OR consumed_at IS NOT NULL)
		LIMIT 1
	`, strings.TrimSpace(codeHash), now).Row()
	item, err := scanAuthorizationCode(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domainprovider.AuthorizationCode{}, fmt.Errorf("%w: authorization code is invalid or expired", apperrors.ErrUnauthorized)
		}
		return domainprovider.AuthorizationCode{}, err
	}
	return item, nil
}

func (r *Repository) ConsumeAuthorizationCode(ctx context.Context, codeHash string, now time.Time) (domainprovider.AuthorizationCode, error) {
	var item domainprovider.AuthorizationCode
	replayed := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		row := tx.Raw(`
			SELECT id, provider_id, client_id, user_id, code_hash, redirect_uri, scopes, nonce,
			       code_challenge, code_challenge_method, expires_at, consumed_at, created_at, metadata
			FROM identity_authorization_codes
			WHERE code_hash = ?
			LIMIT 1
			FOR UPDATE
		`, strings.TrimSpace(codeHash)).Row()
		current, err := scanAuthorizationCode(row)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("%w: authorization code is invalid or expired", apperrors.ErrUnauthorized)
			}
			return err
		}
		if current.ConsumedAt != nil {
			replayed = true
			item = current
			return revokeOIDCSessionsByAuthorizationCode(tx, current.ID, now)
		}
		if !current.ExpiresAt.After(now) {
			return fmt.Errorf("%w: authorization code is invalid or expired", apperrors.ErrUnauthorized)
		}
		res := tx.Exec(`
			UPDATE identity_authorization_codes
			SET consumed_at = ?
			WHERE id = ? AND consumed_at IS NULL
		`, now, current.ID)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return fmt.Errorf("%w: authorization code is invalid or expired", apperrors.ErrUnauthorized)
		}
		current.ConsumedAt = &now
		item = current
		return nil
	})
	if err != nil {
		return domainprovider.AuthorizationCode{}, err
	}
	if replayed {
		return item, fmt.Errorf("%w: authorization code was already consumed", apperrors.ErrConflict)
	}
	return item, nil
}

func (r *Repository) RevokeOIDCSessionsByAuthorizationCode(ctx context.Context, codeID string, now time.Time) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return revokeOIDCSessionsByAuthorizationCode(tx, strings.TrimSpace(codeID), now)
	})
}

func (r *Repository) ConsumeProxyTicketValidated(ctx context.Context, ticketHash string, now time.Time, validate func(providerID, host, stateHash string) error) (domainprovider.ProxyTicket, error) {
	var ticket domainprovider.ProxyTicket
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var providerID, host, stateHash string
		err := tx.Raw(`
			SELECT provider_id, host, state_hash FROM identity_proxy_tickets
			WHERE ticket_hash = ? AND consumed_at IS NULL AND expires_at > ?
			FOR UPDATE
		`, strings.TrimSpace(ticketHash), now.UTC()).Row().Scan(&providerID, &host, &stateHash)
		if errors.Is(err, sql.ErrNoRows) {
			return apperrors.ErrUnauthorized
		}
		if err != nil {
			return err
		}
		if err := validate(providerID, host, stateHash); err != nil {
			return err
		}
		ticket, err = (&Repository{db: tx}).ConsumeProxyTicket(ctx, ticketHash, now)
		return err
	})
	return ticket, err
}

func (r *Repository) CreateOIDCSession(ctx context.Context, session domainprovider.OIDCSession, refreshToken *domainprovider.OIDCRefreshToken) error {
	scopes, err := marshalJSON(session.Scopes)
	if err != nil {
		return fmt.Errorf("marshal oidc session scopes: %w", err)
	}
	replayed := false
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if session.AuthorizationCodeID != "" {
			wasReplayed, err := consumeOIDCSessionCode(tx, session)
			replayed = wasReplayed
			if err != nil || replayed {
				return err
			}
		}
		if err := tx.Exec(`
			INSERT INTO identity_oidc_sessions (
				id, provider_id, client_id, user_id, platform_session_id, authorization_code_id,
				platform_session_bound, offline_access, authorization_source_ip, scopes,
				auth_time, expires_at, last_seen_at, revoked_at, created_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?::inet, ?::jsonb, ?, ?, ?, ?, ?)
		`, session.ID, session.ProviderID, session.ClientID, session.UserID, nullableString(session.PlatformSessionID),
			strings.TrimSpace(session.AuthorizationCodeID), session.PlatformSessionBound, session.OfflineAccess,
			nullableString(session.AuthorizationSourceIP), scopes,
			session.AuthTime, session.ExpiresAt, session.LastSeenAt, session.RevokedAt, session.CreatedAt).Error; err != nil {
			return err
		}
		if refreshToken == nil {
			return nil
		}
		return insertOIDCRefreshToken(tx, *refreshToken)
	})
	if err == nil && replayed {
		return fmt.Errorf("%w: authorization code was already consumed", apperrors.ErrConflict)
	}
	return err
}

func consumeOIDCSessionCode(tx *gorm.DB, session domainprovider.OIDCSession) (bool, error) {
	var consumedAt sql.NullTime
	var expiresAt time.Time
	err := tx.Raw(`
		SELECT consumed_at, expires_at FROM identity_authorization_codes
		WHERE id = ? AND provider_id = ? AND client_id = ? AND user_id = ?
		FOR UPDATE
	`, session.AuthorizationCodeID, session.ProviderID, session.ClientID, session.UserID).Row().Scan(&consumedAt, &expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("%w: authorization code is invalid or expired", apperrors.ErrUnauthorized)
	}
	if err != nil {
		return false, err
	}
	now := time.Now().UTC()
	if consumedAt.Valid {
		return true, revokeOIDCSessionsByAuthorizationCode(tx, session.AuthorizationCodeID, now)
	}
	if !expiresAt.After(now) {
		return false, fmt.Errorf("%w: authorization code is invalid or expired", apperrors.ErrUnauthorized)
	}
	return false, tx.Exec(`UPDATE identity_authorization_codes SET consumed_at = ? WHERE id = ?`, now, session.AuthorizationCodeID).Error
}

func (r *Repository) GetOIDCSession(ctx context.Context, sessionID string, now time.Time) (domainprovider.OIDCSession, error) {
	return getActiveOIDCSession(r.db.WithContext(ctx), sessionID, now)
}

func (r *Repository) GetOIDCRefreshTokenByHash(ctx context.Context, tokenHash string, now time.Time) (domainprovider.OIDCRefreshToken, domainprovider.OIDCSession, error) {
	row := r.db.WithContext(ctx).Raw(`
		SELECT id, session_id, family_id, token_hash, parent_id, expires_at, consumed_at, revoked_at, created_at
		FROM identity_oidc_refresh_tokens
		WHERE token_hash = ? AND consumed_at IS NULL AND revoked_at IS NULL AND expires_at > ?
		LIMIT 1
	`, strings.TrimSpace(tokenHash), now).Row()
	token, err := scanOIDCRefreshToken(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domainprovider.OIDCRefreshToken{}, domainprovider.OIDCSession{}, fmt.Errorf("%w: refresh token not found", apperrors.ErrNotFound)
		}
		return domainprovider.OIDCRefreshToken{}, domainprovider.OIDCSession{}, err
	}
	session, err := getActiveOIDCSession(r.db.WithContext(ctx), token.SessionID, now)
	if err != nil {
		return domainprovider.OIDCRefreshToken{}, domainprovider.OIDCSession{}, err
	}
	return token, session, nil
}

func (r *Repository) RotateOIDCRefreshToken(ctx context.Context, tokenHash, expectedClientID string, next domainprovider.OIDCRefreshToken, now time.Time) (domainprovider.OIDCSession, error) {
	expectedClientID = strings.TrimSpace(expectedClientID)
	return r.RotateOIDCRefreshTokenValidated(ctx, tokenHash, next, now, func(session domainprovider.OIDCSession) error {
		if expectedClientID != "" && session.ClientID != expectedClientID {
			return fmt.Errorf("%w: refresh token client mismatch", apperrors.ErrUnauthorized)
		}
		return nil
	})
}

func (r *Repository) RotateOIDCRefreshTokenValidated(ctx context.Context, tokenHash string, next domainprovider.OIDCRefreshToken, now time.Time, validate func(domainprovider.OIDCSession) error) (domainprovider.OIDCSession, error) {
	var session domainprovider.OIDCSession
	reused := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		sessionID, err := lockOIDCSessionForRefresh(tx, tokenHash)
		if err != nil {
			return err
		}
		current, err := getOIDCRefreshTokenForUpdate(tx, tokenHash)
		if err != nil {
			return err
		}
		if current.ConsumedAt == nil && (current.RevokedAt != nil || !current.ExpiresAt.After(now)) {
			return fmt.Errorf("%w: refresh token is invalid or expired", apperrors.ErrUnauthorized)
		}
		session, err = getActiveOIDCSession(tx, sessionID, now)
		if err != nil {
			return err
		}
		if err := validate(session); err != nil {
			return err
		}
		if current.ConsumedAt != nil {
			reused = true
			return revokeOIDCRefreshFamily(tx, current.SessionID, current.FamilyID, now)
		}
		result := tx.Exec(`
			UPDATE identity_oidc_refresh_tokens
			SET consumed_at = ?
			WHERE id = ? AND consumed_at IS NULL AND revoked_at IS NULL
		`, now, current.ID)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return fmt.Errorf("%w: refresh token was already consumed", apperrors.ErrUnauthorized)
		}
		next.SessionID = current.SessionID
		next.FamilyID = current.FamilyID
		next.ParentID = current.ID
		next.ExpiresAt = current.ExpiresAt
		if err := insertOIDCRefreshToken(tx, next); err != nil {
			return err
		}
		return tx.Exec(`UPDATE identity_oidc_sessions SET last_seen_at = ? WHERE id = ?`, now, current.SessionID).Error
	})
	if err != nil {
		return domainprovider.OIDCSession{}, err
	}
	if reused {
		return domainprovider.OIDCSession{}, fmt.Errorf("%w: refresh token reuse detected", apperrors.ErrUnauthorized)
	}
	return session, nil
}

func lockOIDCSessionForRefresh(tx *gorm.DB, tokenHash string) (string, error) {
	// Revocation and rotation take the session lock before modifying its refresh tokens.
	var sessionID string
	err := tx.Raw(`
		SELECT s.id
		FROM identity_oidc_refresh_tokens t JOIN identity_oidc_sessions s ON s.id = t.session_id
		WHERE t.token_hash = ?
		FOR UPDATE OF s
	`, strings.TrimSpace(tokenHash)).Row().Scan(&sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("%w: refresh token is invalid", apperrors.ErrUnauthorized)
	}
	return sessionID, err
}

func (r *Repository) RevokeOIDCSession(ctx context.Context, sessionID, clientID string, now time.Time) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return revokeOIDCSession(tx, strings.TrimSpace(sessionID), strings.TrimSpace(clientID), now)
	})
}

func (r *Repository) RevokeOIDCSessionByRefreshToken(ctx context.Context, tokenHash, clientID string, now time.Time) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var sessionID string
		err := tx.Raw(`
			SELECT t.session_id
			FROM identity_oidc_refresh_tokens t
			JOIN identity_oidc_sessions s ON s.id = t.session_id
			WHERE t.token_hash = ? AND s.client_id = ?
			LIMIT 1
		`, strings.TrimSpace(tokenHash), strings.TrimSpace(clientID)).Row().Scan(&sessionID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return revokeOIDCSession(tx, sessionID, clientID, now)
	})
}

func insertOIDCRefreshToken(tx *gorm.DB, item domainprovider.OIDCRefreshToken) error {
	return tx.Exec(`
		INSERT INTO identity_oidc_refresh_tokens (
			id, session_id, family_id, token_hash, parent_id, expires_at, consumed_at, revoked_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, item.ID, item.SessionID, item.FamilyID, item.TokenHash, nullableString(item.ParentID), item.ExpiresAt,
		item.ConsumedAt, item.RevokedAt, item.CreatedAt).Error
}

func getOIDCRefreshTokenForUpdate(tx *gorm.DB, tokenHash string) (domainprovider.OIDCRefreshToken, error) {
	row := tx.Raw(`
		SELECT id, session_id, family_id, token_hash, parent_id, expires_at, consumed_at, revoked_at, created_at
		FROM identity_oidc_refresh_tokens
		WHERE token_hash = ?
		LIMIT 1
		FOR UPDATE
	`, strings.TrimSpace(tokenHash)).Row()
	item, err := scanOIDCRefreshToken(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domainprovider.OIDCRefreshToken{}, fmt.Errorf("%w: refresh token is invalid", apperrors.ErrUnauthorized)
	}
	return item, err
}

func getActiveOIDCSession(db *gorm.DB, sessionID string, now time.Time) (domainprovider.OIDCSession, error) {
	row := db.Raw(`
		SELECT s.id, s.provider_id, s.client_id, s.user_id, s.platform_session_id, s.authorization_code_id,
		       s.platform_session_bound, s.offline_access, COALESCE(host(s.authorization_source_ip), ''), s.scopes,
		       s.auth_time, s.expires_at, s.last_seen_at, s.revoked_at, s.created_at
		FROM identity_oidc_sessions s
		LEFT JOIN sessions ps ON ps.id = s.platform_session_id
		WHERE s.id = ? AND s.revoked_at IS NULL AND s.expires_at > ?
		  AND (
		    NOT s.platform_session_bound
		    OR (s.platform_session_id IS NOT NULL AND ps.status = 'active' AND ps.expires_at > ?)
		  )
		LIMIT 1
	`, strings.TrimSpace(sessionID), now, now).Row()
	item, err := scanOIDCSession(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domainprovider.OIDCSession{}, fmt.Errorf("%w: oidc session is invalid or expired", apperrors.ErrUnauthorized)
	}
	return item, err
}

func revokeOIDCSessionsByAuthorizationCode(tx *gorm.DB, codeID string, now time.Time) error {
	if strings.TrimSpace(codeID) == "" {
		return nil
	}
	if err := tx.Exec(`
		UPDATE identity_oidc_sessions SET revoked_at = COALESCE(revoked_at, ?)
		WHERE authorization_code_id = ?
	`, now, codeID).Error; err != nil {
		return err
	}
	return tx.Exec(`
		UPDATE identity_oidc_refresh_tokens SET revoked_at = COALESCE(revoked_at, ?)
		WHERE session_id IN (SELECT id FROM identity_oidc_sessions WHERE authorization_code_id = ?)
	`, now, codeID).Error
}

func revokeOIDCSession(tx *gorm.DB, sessionID, clientID string, now time.Time) error {
	if sessionID == "" || clientID == "" {
		return nil
	}
	if err := tx.Exec(`
		UPDATE identity_oidc_sessions SET revoked_at = COALESCE(revoked_at, ?)
		WHERE id = ? AND client_id = ?
	`, now, sessionID, clientID).Error; err != nil {
		return err
	}
	return tx.Exec(`
		UPDATE identity_oidc_refresh_tokens SET revoked_at = COALESCE(revoked_at, ?)
		WHERE session_id = ?
	`, now, sessionID).Error
}

func revokeOIDCRefreshFamily(tx *gorm.DB, sessionID, familyID string, now time.Time) error {
	if err := tx.Exec(`UPDATE identity_oidc_sessions SET revoked_at = COALESCE(revoked_at, ?) WHERE id = ?`, now, sessionID).Error; err != nil {
		return err
	}
	return tx.Exec(`
		UPDATE identity_oidc_refresh_tokens SET revoked_at = COALESCE(revoked_at, ?)
		WHERE family_id = ?
	`, now, familyID).Error
}

type scanner interface {
	Scan(dest ...any) error
}

func scanProvider(row scanner) (domainprovider.Provider, error) {
	var item domainprovider.Provider
	var configRaw, secretRefsRaw []byte
	if err := row.Scan(
		&item.ID,
		&item.ApplicationID,
		&item.Name,
		&item.Type,
		&item.Enabled,
		&configRaw,
		&secretRefsRaw,
		&item.Status,
		&item.CreatedBy,
		&item.UpdatedBy,
		&item.CreatedAt,
		&item.UpdatedAt,
	); err != nil {
		return domainprovider.Provider{}, err
	}
	if err := unmarshalJSON(configRaw, &item.Config, true); err != nil {
		return domainprovider.Provider{}, fmt.Errorf("decode provider config: %w", err)
	}
	if err := unmarshalJSON(secretRefsRaw, &item.SecretRefs, true); err != nil {
		return domainprovider.Provider{}, fmt.Errorf("decode provider secret refs: %w", err)
	}
	return item, nil
}

func scanOutpost(row scanner) (domainprovider.Outpost, error) {
	var item domainprovider.Outpost
	var endpoint, tokenHash sql.NullString
	var forwardAuthURL, claimedAgentID, protocolVersion, runtimeVersion sql.NullString
	var configurationExpiresAt, lastHeartbeatAt sql.NullTime
	var metadataRaw []byte
	if err := row.Scan(
		&item.ID,
		&item.Name,
		&item.Mode,
		&endpoint,
		&tokenHash,
		&metadataRaw,
		&item.CreatedBy,
		&item.UpdatedBy,
		&item.CreatedAt,
		&item.UpdatedAt,
		&forwardAuthURL,
		&claimedAgentID,
		&protocolVersion,
		&runtimeVersion,
		&item.ConfigurationVersion,
		&item.AppliedConfigurationVersion,
		&configurationExpiresAt,
		&lastHeartbeatAt,
		&item.RuntimeStatus,
		&item.RuntimeReason,
	); err != nil {
		return domainprovider.Outpost{}, err
	}
	if endpoint.Valid {
		item.Endpoint = endpoint.String
	}
	if tokenHash.Valid {
		item.TokenHash = tokenHash.String
	}
	item.ForwardAuthURL = forwardAuthURL.String
	item.ClaimedAgentID = claimedAgentID.String
	item.ProtocolVersion = protocolVersion.String
	item.RuntimeVersion = runtimeVersion.String
	if configurationExpiresAt.Valid {
		item.ConfigurationExpiresAt = &configurationExpiresAt.Time
	}
	if lastHeartbeatAt.Valid {
		item.LastHeartbeatAt = &lastHeartbeatAt.Time
	}
	if err := unmarshalJSON(metadataRaw, &item.Metadata, true); err != nil {
		return domainprovider.Outpost{}, fmt.Errorf("decode outpost metadata: %w", err)
	}
	if item.Metadata == nil {
		item.Metadata = map[string]any{}
	}
	return item, nil
}

func scanOIDCClient(row scanner) (domainprovider.OIDCClient, error) {
	var item domainprovider.OIDCClient
	var redirectURIsRaw, redirectURIRegexesRaw, postLogoutRedirectURIsRaw, scopesRaw, grantTypesRaw []byte
	if err := row.Scan(
		&item.ID,
		&item.ProviderID,
		&item.ClientID,
		&item.ClientType,
		&item.ClientSecretHash,
		&item.ClientSecretCiphertext,
		&item.ClientSecretHashAtEncryption,
		&redirectURIsRaw,
		&redirectURIRegexesRaw,
		&postLogoutRedirectURIsRaw,
		&scopesRaw,
		&grantTypesRaw,
		&item.RequirePKCE,
		&item.AccessTokenTTLSeconds,
		&item.IDTokenTTLSeconds,
		&item.RefreshTokenTTLSeconds,
		&item.ConsentPolicy,
		&item.BackchannelLogoutURI,
		&item.BackchannelLogoutSessionRequired,
		&item.Status,
		&item.CreatedAt,
		&item.UpdatedAt,
	); err != nil {
		return domainprovider.OIDCClient{}, err
	}
	if err := unmarshalJSON(redirectURIsRaw, &item.RedirectURIs, false); err != nil {
		return domainprovider.OIDCClient{}, fmt.Errorf("decode redirect uris: %w", err)
	}
	if err := unmarshalJSON(redirectURIRegexesRaw, &item.RedirectURIRegexes, false); err != nil {
		return domainprovider.OIDCClient{}, fmt.Errorf("decode redirect uri regexes: %w", err)
	}
	if err := unmarshalJSON(postLogoutRedirectURIsRaw, &item.PostLogoutRedirectURIs, false); err != nil {
		return domainprovider.OIDCClient{}, fmt.Errorf("decode post logout redirect uris: %w", err)
	}
	if err := unmarshalJSON(scopesRaw, &item.AllowedScopes, false); err != nil {
		return domainprovider.OIDCClient{}, fmt.Errorf("decode allowed scopes: %w", err)
	}
	if err := unmarshalJSON(grantTypesRaw, &item.AllowedGrantTypes, false); err != nil {
		return domainprovider.OIDCClient{}, fmt.Errorf("decode allowed grant types: %w", err)
	}
	if item.RedirectURIs == nil {
		item.RedirectURIs = []string{}
	}
	if item.RedirectURIRegexes == nil {
		item.RedirectURIRegexes = []string{}
	}
	if item.PostLogoutRedirectURIs == nil {
		item.PostLogoutRedirectURIs = []string{}
	}
	if item.AllowedScopes == nil {
		item.AllowedScopes = []string{}
	}
	if item.AllowedGrantTypes == nil {
		item.AllowedGrantTypes = []string{}
	}
	if strings.TrimSpace(item.ConsentPolicy) == "" {
		item.ConsentPolicy = domainprovider.OIDCConsentPolicySkip
	}
	return item, nil
}

func scanSigningKey(row scanner) (domainprovider.SigningKey, error) {
	var item domainprovider.SigningKey
	var publicJWKRaw []byte
	var rotatedAt sql.NullTime
	if err := row.Scan(
		&item.ID,
		&item.ProviderID,
		&item.KeyID,
		&item.Algorithm,
		&item.EncryptedPrivateKey,
		&publicJWKRaw,
		&item.Active,
		&item.CreatedAt,
		&rotatedAt,
	); err != nil {
		return domainprovider.SigningKey{}, err
	}
	if rotatedAt.Valid {
		item.RotatedAt = &rotatedAt.Time
	}
	if err := unmarshalJSON(publicJWKRaw, &item.PublicJWK, true); err != nil {
		return domainprovider.SigningKey{}, fmt.Errorf("decode public jwk: %w", err)
	}
	return item, nil
}

func scanOIDCSession(row scanner) (domainprovider.OIDCSession, error) {
	var item domainprovider.OIDCSession
	var platformSessionID sql.NullString
	var scopesRaw []byte
	var revokedAt sql.NullTime
	if err := row.Scan(
		&item.ID, &item.ProviderID, &item.ClientID, &item.UserID, &platformSessionID, &item.AuthorizationCodeID,
		&item.PlatformSessionBound, &item.OfflineAccess, &item.AuthorizationSourceIP, &scopesRaw,
		&item.AuthTime, &item.ExpiresAt, &item.LastSeenAt, &revokedAt, &item.CreatedAt,
	); err != nil {
		return domainprovider.OIDCSession{}, err
	}
	if platformSessionID.Valid {
		item.PlatformSessionID = platformSessionID.String
	}
	if revokedAt.Valid {
		item.RevokedAt = &revokedAt.Time
	}
	if err := unmarshalJSON(scopesRaw, &item.Scopes, false); err != nil {
		return domainprovider.OIDCSession{}, fmt.Errorf("decode oidc session scopes: %w", err)
	}
	return item, nil
}

func scanOIDCRefreshToken(row scanner) (domainprovider.OIDCRefreshToken, error) {
	var item domainprovider.OIDCRefreshToken
	var parentID sql.NullString
	var consumedAt, revokedAt sql.NullTime
	if err := row.Scan(
		&item.ID, &item.SessionID, &item.FamilyID, &item.TokenHash, &parentID,
		&item.ExpiresAt, &consumedAt, &revokedAt, &item.CreatedAt,
	); err != nil {
		return domainprovider.OIDCRefreshToken{}, err
	}
	if parentID.Valid {
		item.ParentID = parentID.String
	}
	if consumedAt.Valid {
		item.ConsumedAt = &consumedAt.Time
	}
	if revokedAt.Valid {
		item.RevokedAt = &revokedAt.Time
	}
	return item, nil
}

func scanAuthorizationCode(row scanner) (domainprovider.AuthorizationCode, error) {
	var item domainprovider.AuthorizationCode
	var scopesRaw, metadataRaw []byte
	var nonce, codeChallenge, codeChallengeMethod sql.NullString
	var consumedAt sql.NullTime
	if err := row.Scan(
		&item.ID,
		&item.ProviderID,
		&item.ClientID,
		&item.UserID,
		&item.CodeHash,
		&item.RedirectURI,
		&scopesRaw,
		&nonce,
		&codeChallenge,
		&codeChallengeMethod,
		&item.ExpiresAt,
		&consumedAt,
		&item.CreatedAt,
		&metadataRaw,
	); err != nil {
		return domainprovider.AuthorizationCode{}, err
	}
	if nonce.Valid {
		item.Nonce = nonce.String
	}
	if codeChallenge.Valid {
		item.CodeChallenge = codeChallenge.String
	}
	if codeChallengeMethod.Valid {
		item.CodeChallengeMethod = codeChallengeMethod.String
	}
	if consumedAt.Valid {
		item.ConsumedAt = &consumedAt.Time
	}
	if err := unmarshalJSON(scopesRaw, &item.Scopes, false); err != nil {
		return domainprovider.AuthorizationCode{}, fmt.Errorf("decode authorization code scopes: %w", err)
	}
	if err := unmarshalJSON(metadataRaw, &item.Metadata, true); err != nil {
		return domainprovider.AuthorizationCode{}, fmt.Errorf("decode authorization code metadata: %w", err)
	}
	if item.Scopes == nil {
		item.Scopes = []string{}
	}
	return item, nil
}

func scanApplication(row scanner) (domainportal.Application, error) {
	var item domainportal.Application
	var tagsRaw, metadataRaw []byte
	var iconURL, providerID sql.NullString
	if err := row.Scan(
		&item.ID,
		&item.Slug,
		&item.Name,
		&item.Description,
		&iconURL,
		&item.Category,
		&tagsRaw,
		&item.LaunchURL,
		&providerID,
		&item.ProviderType,
		&item.PortalVisible,
		&item.Featured,
		&item.SortOrder,
		&item.Status,
		&metadataRaw,
		&item.CreatedBy,
		&item.UpdatedBy,
		&item.CreatedAt,
		&item.UpdatedAt,
	); err != nil {
		return domainportal.Application{}, err
	}
	if iconURL.Valid {
		item.IconURL = iconURL.String
	}
	if providerID.Valid {
		item.ProviderID = providerID.String
	}
	if err := unmarshalJSON(tagsRaw, &item.Tags, false); err != nil {
		return domainportal.Application{}, fmt.Errorf("decode application tags: %w", err)
	}
	if err := unmarshalJSON(metadataRaw, &item.Metadata, true); err != nil {
		return domainportal.Application{}, fmt.Errorf("decode application metadata: %w", err)
	}
	if item.Tags == nil {
		item.Tags = []string{}
	}
	if item.Metadata == nil {
		item.Metadata = map[string]any{}
	}
	return item, nil
}

func (r *Repository) listAssignments(ctx context.Context, applicationIDs []string) (map[string][]domainportal.ApplicationAssignment, error) {
	out := map[string][]domainportal.ApplicationAssignment{}
	ids := compactStrings(applicationIDs)
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT id, application_id, subject_type, subject_id, effect, created_by, created_at
		FROM identity_application_assignments
		WHERE application_id IN ?
		ORDER BY subject_type ASC, subject_id ASC, effect ASC, id ASC
	`, ids).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var item domainportal.ApplicationAssignment
		if err := rows.Scan(&item.ID, &item.ApplicationID, &item.SubjectType, &item.SubjectID, &item.Effect, &item.CreatedBy, &item.CreatedAt); err != nil {
			return nil, err
		}
		out[item.ApplicationID] = append(out[item.ApplicationID], item)
	}
	return out, rows.Err()
}

func marshalJSON(value any) (string, error) {
	if value == nil {
		value = map[string]any{}
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func unmarshalJSON(raw []byte, out any, objectDefault bool) error {
	if len(raw) == 0 {
		if objectDefault {
			raw = []byte("{}")
		} else {
			raw = []byte("[]")
		}
	}
	return json.Unmarshal(raw, out)
}

func nullableString(value string) any {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return value
}

func compactStrings(values []string) []string {
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}
