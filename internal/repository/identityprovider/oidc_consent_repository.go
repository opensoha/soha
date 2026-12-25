package identityprovider

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"gorm.io/gorm"
)

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func (r *Repository) GetActiveOIDCUserGrant(ctx context.Context, userID, clientID string) (domainprovider.OIDCUserGrant, error) {
	row := r.db.WithContext(ctx).Raw(`
		SELECT id, provider_id, client_id, user_id, granted_scopes, created_at, updated_at, revoked_at
		FROM identity_oidc_user_grants
		WHERE user_id = ? AND client_id = ? AND revoked_at IS NULL
		LIMIT 1
	`, strings.TrimSpace(userID), strings.TrimSpace(clientID)).Row()
	item, err := scanOIDCUserGrant(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domainprovider.OIDCUserGrant{}, fmt.Errorf("%w: oidc user grant not found", apperrors.ErrNotFound)
		}
		return domainprovider.OIDCUserGrant{}, err
	}
	return item, nil
}

func (r *Repository) UpsertOIDCUserGrant(ctx context.Context, item domainprovider.OIDCUserGrant) (domainprovider.OIDCUserGrant, error) {
	scopes, err := marshalJSON(item.GrantedScopes)
	if err != nil {
		return domainprovider.OIDCUserGrant{}, fmt.Errorf("marshal oidc user grant scopes: %w", err)
	}
	if err := r.db.WithContext(ctx).Exec(`
		INSERT INTO identity_oidc_user_grants (
			id, provider_id, client_id, user_id, granted_scopes, created_at, updated_at, revoked_at
		)
		VALUES (?, ?, ?, ?, ?::jsonb, ?, ?, NULL)
		ON CONFLICT (user_id, client_id) DO UPDATE
		SET provider_id = EXCLUDED.provider_id,
		    granted_scopes = EXCLUDED.granted_scopes,
		    updated_at = EXCLUDED.updated_at,
		    revoked_at = NULL
	`, item.ID, item.ProviderID, item.ClientID, item.UserID, scopes, item.CreatedAt, item.UpdatedAt).Error; err != nil {
		return domainprovider.OIDCUserGrant{}, err
	}
	return r.GetActiveOIDCUserGrant(ctx, item.UserID, item.ClientID)
}

func (r *Repository) ListActiveOIDCUserGrants(ctx context.Context, userID string, now time.Time) ([]domainprovider.OIDCAuthorizedAppView, error) {
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT g.id, g.client_id, g.provider_id,
		       COALESCE(p.application_id, ''),
		       COALESCE(a.name, p.name, g.client_id),
		       COALESCE(a.icon_url, ''),
		       COALESCE(a.description, ''),
		       g.granted_scopes,
		       (
		           SELECT COUNT(*)
		           FROM identity_oidc_sessions s
		           WHERE s.user_id = g.user_id
		             AND s.client_id = g.client_id
		             AND s.revoked_at IS NULL
		             AND s.expires_at > ?
		       ) AS active_session_count,
		       g.created_at,
		       g.updated_at
		FROM identity_oidc_user_grants g
		LEFT JOIN identity_providers p ON p.id = g.provider_id
		LEFT JOIN identity_applications a ON a.id = p.application_id
		WHERE g.user_id = ? AND g.revoked_at IS NULL
		ORDER BY g.updated_at DESC, g.client_id ASC
	`, now.UTC(), strings.TrimSpace(userID)).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	items := make([]domainprovider.OIDCAuthorizedAppView, 0)
	for rows.Next() {
		var item domainprovider.OIDCAuthorizedAppView
		var scopesRaw []byte
		if err := rows.Scan(
			&item.ID,
			&item.ClientID,
			&item.ProviderID,
			&item.ApplicationID,
			&item.ApplicationName,
			&item.ApplicationIconURL,
			&item.ApplicationDescription,
			&scopesRaw,
			&item.ActiveSessionCount,
			&item.GrantedAt,
			&item.UpdatedAt,
		); err != nil {
			return nil, err
		}
		if err := unmarshalJSON(scopesRaw, &item.GrantedScopes, false); err != nil {
			return nil, fmt.Errorf("decode authorized app scopes: %w", err)
		}
		if item.GrantedScopes == nil {
			item.GrantedScopes = []string{}
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) RevokeOIDCUserGrant(ctx context.Context, userID, clientID string, now time.Time) error {
	result := r.db.WithContext(ctx).Exec(`
		UPDATE identity_oidc_user_grants
		SET revoked_at = COALESCE(revoked_at, ?), updated_at = ?
		WHERE user_id = ? AND client_id = ? AND revoked_at IS NULL
	`, now.UTC(), now.UTC(), strings.TrimSpace(userID), strings.TrimSpace(clientID))
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("%w: oidc user grant not found", apperrors.ErrNotFound)
	}
	return nil
}

func (r *Repository) RevokeOIDCUserGrantAndSessions(ctx context.Context, userID, clientID string, now time.Time) ([]domainprovider.OIDCSession, error) {
	userID = strings.TrimSpace(userID)
	clientID = strings.TrimSpace(clientID)
	if userID == "" || clientID == "" {
		return nil, fmt.Errorf("%w: oidc user grant not found", apperrors.ErrNotFound)
	}
	var sessions []domainprovider.OIDCSession
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Exec(`
			UPDATE identity_oidc_user_grants
			SET revoked_at = COALESCE(revoked_at, ?), updated_at = ?
			WHERE user_id = ? AND client_id = ? AND revoked_at IS NULL
		`, now.UTC(), now.UTC(), userID, clientID)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return fmt.Errorf("%w: oidc user grant not found", apperrors.ErrNotFound)
		}
		var err error
		sessions, err = revokeOIDCSessionsQuery(tx, `
			UPDATE identity_oidc_sessions
			SET revoked_at = ?
			WHERE user_id = ? AND client_id = ? AND revoked_at IS NULL AND expires_at > ?
			RETURNING id, provider_id, client_id, user_id, platform_session_id, authorization_code_id,
			          platform_session_bound, offline_access, COALESCE(host(authorization_source_ip), ''), scopes,
			          auth_time, expires_at, last_seen_at, revoked_at, created_at
		`, now.UTC(), now.UTC(), userID, clientID, now.UTC())
		return err
	})
	if err != nil {
		return nil, err
	}
	return sessions, nil
}

func (r *Repository) ListActiveOIDCSessionsByUser(ctx context.Context, userID string, now time.Time) ([]domainprovider.OIDCSession, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, nil
	}
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT id, provider_id, client_id, user_id, platform_session_id, authorization_code_id,
		       platform_session_bound, offline_access, COALESCE(host(authorization_source_ip), ''), scopes,
		       auth_time, expires_at, last_seen_at, revoked_at, created_at
		FROM identity_oidc_sessions
		WHERE user_id = ? AND revoked_at IS NULL AND expires_at > ?
	`, userID, now.UTC()).Rows()
	if err != nil {
		return nil, err
	}
	return scanOIDCSessionRows(rows)
}

func (r *Repository) CreateOIDCConsentRequest(ctx context.Context, item domainprovider.OIDCConsentRequest) error {
	scopes, err := marshalJSON(item.Scopes)
	if err != nil {
		return fmt.Errorf("marshal consent request scopes: %w", err)
	}
	amr, err := marshalJSON(item.AMR)
	if err != nil {
		return fmt.Errorf("marshal consent request amr: %w", err)
	}
	return r.db.WithContext(ctx).Exec(`
		INSERT INTO identity_oidc_consent_requests (
			id, token_hash, provider_id, client_id, user_id, platform_session_id,
			issuer, redirect_uri, response_mode, scopes, state, nonce,
			code_challenge, code_challenge_method, auth_time, amr,
			authorization_source_ip, expires_at, consumed_at, created_at
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?::jsonb, ?, ?, ?, ?, ?, ?::jsonb, ?, ?, ?, ?)
	`, item.ID, item.TokenHash, item.ProviderID, item.ClientID, item.UserID, strings.TrimSpace(item.PlatformSessionID),
		item.Issuer, item.RedirectURI, item.ResponseMode, scopes, item.State, item.Nonce,
		item.CodeChallenge, item.CodeChallengeMethod, item.AuthTime.UTC(), amr,
		strings.TrimSpace(item.AuthorizationSourceIP), item.ExpiresAt.UTC(), item.ConsumedAt, item.CreatedAt.UTC()).Error
}

func (r *Repository) GetOIDCConsentRequest(ctx context.Context, tokenHash string, now time.Time) (domainprovider.OIDCConsentRequest, error) {
	row := r.db.WithContext(ctx).Raw(`
		SELECT id, token_hash, provider_id, client_id, user_id, platform_session_id,
		       issuer, redirect_uri, response_mode, scopes, state, nonce,
		       code_challenge, code_challenge_method, auth_time, amr,
		       authorization_source_ip, expires_at, consumed_at, created_at
		FROM identity_oidc_consent_requests
		WHERE token_hash = ? AND consumed_at IS NULL AND expires_at > ?
		LIMIT 1
	`, strings.TrimSpace(tokenHash), now.UTC()).Row()
	item, err := scanOIDCConsentRequest(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domainprovider.OIDCConsentRequest{}, fmt.Errorf("%w: consent request is invalid or expired", apperrors.ErrUnauthorized)
		}
		return domainprovider.OIDCConsentRequest{}, err
	}
	return item, nil
}

func (r *Repository) ConsumeOIDCConsentRequest(ctx context.Context, tokenHash, userID string, now time.Time) (domainprovider.OIDCConsentRequest, error) {
	var item domainprovider.OIDCConsentRequest
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		row := tx.Raw(`
			SELECT id, token_hash, provider_id, client_id, user_id, platform_session_id,
			       issuer, redirect_uri, response_mode, scopes, state, nonce,
			       code_challenge, code_challenge_method, auth_time, amr,
			       authorization_source_ip, expires_at, consumed_at, created_at
			FROM identity_oidc_consent_requests
			WHERE token_hash = ?
			LIMIT 1
			FOR UPDATE
		`, strings.TrimSpace(tokenHash)).Row()
		current, err := scanOIDCConsentRequest(row)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("%w: consent request is invalid or expired", apperrors.ErrUnauthorized)
			}
			return err
		}
		if current.UserID != strings.TrimSpace(userID) {
			return fmt.Errorf("%w: consent request does not belong to current user", apperrors.ErrAccessDenied)
		}
		if current.ConsumedAt != nil {
			return fmt.Errorf("%w: consent request was already processed", apperrors.ErrConflict)
		}
		if !current.ExpiresAt.After(now.UTC()) {
			return fmt.Errorf("%w: consent request has expired", apperrors.ErrUnauthorized)
		}
		res := tx.Exec(`
			UPDATE identity_oidc_consent_requests
			SET consumed_at = ?
			WHERE id = ? AND consumed_at IS NULL
		`, now.UTC(), current.ID)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return fmt.Errorf("%w: consent request was already processed", apperrors.ErrConflict)
		}
		consumedAt := now.UTC()
		current.ConsumedAt = &consumedAt
		item = current
		return nil
	})
	if err != nil {
		return domainprovider.OIDCConsentRequest{}, err
	}
	return item, nil
}

func revokeOIDCSessionsQuery(tx *gorm.DB, updateSQL string, now time.Time, args ...any) ([]domainprovider.OIDCSession, error) {
	rows, err := tx.Raw(updateSQL, args...).Rows()
	if err != nil {
		return nil, err
	}
	sessions, err := scanOIDCSessionRows(rows)
	if err != nil {
		return nil, err
	}
	if len(sessions) == 0 {
		return nil, nil
	}
	sessionIDs := make([]string, 0, len(sessions))
	for _, s := range sessions {
		sessionIDs = append(sessionIDs, s.ID)
	}
	if err := tx.Exec(`
		UPDATE identity_oidc_refresh_tokens
		SET revoked_at = COALESCE(revoked_at, ?)
		WHERE session_id IN ? AND revoked_at IS NULL
	`, now, sessionIDs).Error; err != nil {
		return nil, err
	}
	return sessions, nil
}

func (r *Repository) RevokeOIDCSessionsByPlatformSession(ctx context.Context, platformSessionID string, now time.Time) ([]domainprovider.OIDCSession, error) {
	platformSessionID = strings.TrimSpace(platformSessionID)
	if platformSessionID == "" {
		return nil, nil
	}
	var sessions []domainprovider.OIDCSession
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		sessions, err = revokeOIDCSessionsQuery(tx, `
			UPDATE identity_oidc_sessions
			SET revoked_at = ?
			WHERE platform_session_id = ? AND offline_access = FALSE AND revoked_at IS NULL AND expires_at > ?
			RETURNING id, provider_id, client_id, user_id, platform_session_id, authorization_code_id,
			          platform_session_bound, offline_access, COALESCE(host(authorization_source_ip), ''), scopes,
			          auth_time, expires_at, last_seen_at, revoked_at, created_at
		`, now.UTC(), now.UTC(), platformSessionID, now.UTC())
		return err
	})
	if err != nil {
		return nil, err
	}
	return sessions, nil
}

func (r *Repository) RevokeOIDCSessionsByUserAndClient(ctx context.Context, userID, clientID string, now time.Time) ([]domainprovider.OIDCSession, error) {
	userID = strings.TrimSpace(userID)
	clientID = strings.TrimSpace(clientID)
	if userID == "" || clientID == "" {
		return nil, nil
	}
	var sessions []domainprovider.OIDCSession
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		sessions, err = revokeOIDCSessionsQuery(tx, `
			UPDATE identity_oidc_sessions
			SET revoked_at = ?
			WHERE user_id = ? AND client_id = ? AND revoked_at IS NULL AND expires_at > ?
			RETURNING id, provider_id, client_id, user_id, platform_session_id, authorization_code_id,
			          platform_session_bound, offline_access, COALESCE(host(authorization_source_ip), ''), scopes,
			          auth_time, expires_at, last_seen_at, revoked_at, created_at
		`, now.UTC(), now.UTC(), userID, clientID, now.UTC())
		return err
	})
	if err != nil {
		return nil, err
	}
	return sessions, nil
}

func (r *Repository) RevokeOIDCSessionsByUser(ctx context.Context, userID string, now time.Time) ([]domainprovider.OIDCSession, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, nil
	}
	var sessions []domainprovider.OIDCSession
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		sessions, err = revokeOIDCSessionsQuery(tx, `
			UPDATE identity_oidc_sessions
			SET revoked_at = ?
			WHERE user_id = ? AND revoked_at IS NULL AND expires_at > ?
			RETURNING id, provider_id, client_id, user_id, platform_session_id, authorization_code_id,
			          platform_session_bound, offline_access, COALESCE(host(authorization_source_ip), ''), scopes,
			          auth_time, expires_at, last_seen_at, revoked_at, created_at
		`, now.UTC(), now.UTC(), userID, now.UTC())
		return err
	})
	if err != nil {
		return nil, err
	}
	return sessions, nil
}

func scanOIDCUserGrant(row scanner) (domainprovider.OIDCUserGrant, error) {
	var item domainprovider.OIDCUserGrant
	var scopesRaw []byte
	var revokedAt sql.NullTime
	if err := row.Scan(
		&item.ID,
		&item.ProviderID,
		&item.ClientID,
		&item.UserID,
		&scopesRaw,
		&item.CreatedAt,
		&item.UpdatedAt,
		&revokedAt,
	); err != nil {
		return domainprovider.OIDCUserGrant{}, err
	}
	if revokedAt.Valid {
		item.RevokedAt = &revokedAt.Time
	}
	if err := unmarshalJSON(scopesRaw, &item.GrantedScopes, false); err != nil {
		return domainprovider.OIDCUserGrant{}, fmt.Errorf("decode oidc user grant scopes: %w", err)
	}
	if item.GrantedScopes == nil {
		item.GrantedScopes = []string{}
	}
	return item, nil
}

func scanOIDCConsentRequest(row scanner) (domainprovider.OIDCConsentRequest, error) {
	var item domainprovider.OIDCConsentRequest
	var scopesRaw, amrRaw []byte
	var consumedAt sql.NullTime
	if err := row.Scan(
		&item.ID,
		&item.TokenHash,
		&item.ProviderID,
		&item.ClientID,
		&item.UserID,
		&item.PlatformSessionID,
		&item.Issuer,
		&item.RedirectURI,
		&item.ResponseMode,
		&scopesRaw,
		&item.State,
		&item.Nonce,
		&item.CodeChallenge,
		&item.CodeChallengeMethod,
		&item.AuthTime,
		&amrRaw,
		&item.AuthorizationSourceIP,
		&item.ExpiresAt,
		&consumedAt,
		&item.CreatedAt,
	); err != nil {
		return domainprovider.OIDCConsentRequest{}, err
	}
	if consumedAt.Valid {
		item.ConsumedAt = &consumedAt.Time
	}
	if err := unmarshalJSON(scopesRaw, &item.Scopes, false); err != nil {
		return domainprovider.OIDCConsentRequest{}, fmt.Errorf("decode consent request scopes: %w", err)
	}
	if err := unmarshalJSON(amrRaw, &item.AMR, false); err != nil {
		return domainprovider.OIDCConsentRequest{}, fmt.Errorf("decode consent request amr: %w", err)
	}
	if item.Scopes == nil {
		item.Scopes = []string{}
	}
	if item.AMR == nil {
		item.AMR = []string{}
	}
	return item, nil
}

func scanOIDCSessionRows(rows *sql.Rows) ([]domainprovider.OIDCSession, error) {
	defer func() { _ = rows.Close() }()
	items := make([]domainprovider.OIDCSession, 0)
	for rows.Next() {
		item, err := scanOIDCSession(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
