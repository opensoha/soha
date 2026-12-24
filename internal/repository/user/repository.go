package user

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	domainaccess "github.com/opensoha/soha/internal/domain/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/dbtx"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

var ErrNotFound = fmt.Errorf("%w: user not found", apperrors.ErrNotFound)

type User = domainidentity.User

type Session = domainidentity.Session

type AuthzState = domainidentity.AuthzState

type EphemeralToken = domainidentity.EphemeralToken

type OIDCIdentity = domainidentity.OIDCIdentity

type Repository struct {
	db *gorm.DB
}

func New(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) FindByLogin(ctx context.Context, login string) (User, error) {
	row := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, username, email, display_name, status, tags, preferences, authz_version, created_at
		FROM users
		WHERE username = ? OR email = ?
		LIMIT 1
	`, login, strings.ToLower(login)).Row()
	return scanUser(row)
}

func (r *Repository) FindByEmail(ctx context.Context, email string) (User, error) {
	row := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, username, email, display_name, status, tags, preferences, authz_version, created_at
		FROM users
		WHERE email = ?
		LIMIT 1
	`, strings.ToLower(email)).Row()
	return scanUser(row)
}

func (r *Repository) GetByID(ctx context.Context, userID string) (User, error) {
	row := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, username, email, display_name, status, tags, preferences, authz_version, created_at
		FROM users
		WHERE id = ?
		LIMIT 1
	`, userID).Row()
	return scanUser(row)
}

func (r *Repository) GetAuthzState(ctx context.Context, userID string) (AuthzState, error) {
	row := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, status, authz_version
		FROM users
		WHERE id = ?
		LIMIT 1
	`, strings.TrimSpace(userID)).Row()
	var item AuthzState
	if err := row.Scan(&item.UserID, &item.Status, &item.AuthzVersion); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return AuthzState{}, ErrNotFound
		}
		return AuthzState{}, err
	}
	if item.AuthzVersion < 1 {
		item.AuthzVersion = 1
	}
	return item, nil
}

func (r *Repository) BumpUserAuthzVersion(ctx context.Context, userID string) error {
	result := dbtx.DB(ctx, r.db).Exec(`
		UPDATE users
		SET authz_version = GREATEST(authz_version, 1) + 1, updated_at = ?
		WHERE id = ?
	`, time.Now().UTC(), strings.TrimSpace(userID))
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) UpsertUser(ctx context.Context, user User) error {
	tags, err := json.Marshal(user.Tags)
	if err != nil {
		return fmt.Errorf("marshal user tags: %w", err)
	}
	prefsMap := user.Preferences
	if prefsMap == nil {
		prefsMap = map[string]any{}
	}
	preferences, err := json.Marshal(prefsMap)
	if err != nil {
		return fmt.Errorf("marshal user preferences: %w", err)
	}
	now := time.Now().UTC()
	authzVersion := user.AuthzVersion
	if authzVersion < 1 {
		authzVersion = 1
	}
	err = dbtx.DB(ctx, r.db).Exec(`
		INSERT INTO users (id, username, email, display_name, status, tags, preferences, authz_version, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET
			username = EXCLUDED.username,
			email = EXCLUDED.email,
			display_name = EXCLUDED.display_name,
			status = EXCLUDED.status,
			tags = EXCLUDED.tags,
			preferences = EXCLUDED.preferences,
			updated_at = EXCLUDED.updated_at
	`, user.ID, user.Username, strings.ToLower(user.Email), user.DisplayName, user.Status, string(tags), string(preferences), authzVersion, now, now).Error
	if err != nil {
		if isUniqueViolation(err) {
			return fmt.Errorf("%w: user email or username already exists", apperrors.ErrConflict)
		}
		return err
	}
	return nil
}

func (r *Repository) UpdateUserUIPreferences(ctx context.Context, userID string, uiJSON []byte) error {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return ErrNotFound
	}
	now := time.Now().UTC()
	var result *gorm.DB
	if len(uiJSON) == 0 {
		result = dbtx.DB(ctx, r.db).Exec(`
			UPDATE users
			SET preferences = ((CASE WHEN preferences IS NOT NULL AND jsonb_typeof(preferences::jsonb) = 'object' THEN preferences::jsonb ELSE '{}'::jsonb END) - 'ui')::json,
				updated_at = ?
			WHERE id = ?
		`, now, userID)
	} else {
		result = dbtx.DB(ctx, r.db).Exec(`
			UPDATE users
			SET preferences = ((CASE WHEN preferences IS NOT NULL AND jsonb_typeof(preferences::jsonb) = 'object' THEN preferences::jsonb ELSE '{}'::jsonb END) || jsonb_build_object('ui', ?::jsonb))::json,
				updated_at = ?
			WHERE id = ?
		`, string(uiJSON), now, userID)
	}
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) SetPasswordHash(ctx context.Context, userID, passwordHash string) error {
	now := time.Now().UTC()
	return dbtx.DB(ctx, r.db).Exec(`
		INSERT INTO user_password_credentials (user_id, password_hash, password_updated_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (user_id) DO UPDATE SET
			password_hash = EXCLUDED.password_hash,
			password_updated_at = EXCLUDED.password_updated_at,
			updated_at = EXCLUDED.updated_at
	`, userID, passwordHash, now, now, now).Error
}

func (r *Repository) GetPasswordHash(ctx context.Context, userID string) (string, error) {
	row := dbtx.DB(ctx, r.db).Raw(`
		SELECT password_hash
		FROM user_password_credentials
		WHERE user_id = ?
		LIMIT 1
	`, userID).Row()
	var passwordHash string
	if err := row.Scan(&passwordHash); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", err
	}
	return passwordHash, nil
}

type sqlStateError interface {
	SQLState() string
}

func isUniqueViolation(err error) bool {
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	var stateErr sqlStateError
	return errors.As(err, &stateErr) && stateErr.SQLState() == "23505"
}

func (r *Repository) ListRoles(ctx context.Context, userID string) ([]string, error) {
	rows, err := dbtx.DB(ctx, r.db).Raw(`
		SELECT role_id
		FROM user_role_bindings
		WHERE user_id = ?
		ORDER BY role_id ASC
	`, userID).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	roles := make([]string, 0)
	for rows.Next() {
		var roleID string
		if err := rows.Scan(&roleID); err != nil {
			return nil, err
		}
		roles = append(roles, roleID)
	}
	return roles, rows.Err()
}

func (r *Repository) ReplaceRoleBindings(ctx context.Context, userID string, roleIDs []string) error {
	tx := dbtx.DB(ctx, r.db).Begin()
	if tx.Error != nil {
		return tx.Error
	}
	if err := tx.Exec(`DELETE FROM user_role_bindings WHERE user_id = ?`, userID).Error; err != nil {
		tx.Rollback()
		return err
	}
	if len(roleIDs) > 0 {
		now := time.Now().UTC()
		if err := insertUserRoleBindings(tx, userID, roleIDs, now); err != nil {
			tx.Rollback()
			return err
		}
	}
	if err := bumpUserAuthzVersionTx(tx, userID, time.Now().UTC()); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit().Error
}

func (r *Repository) ReplaceTeamBindings(ctx context.Context, userID string, teamIDs []string) error {
	tx := dbtx.DB(ctx, r.db).Begin()
	if tx.Error != nil {
		return tx.Error
	}
	if err := tx.Exec(`DELETE FROM user_team_bindings WHERE user_id = ?`, userID).Error; err != nil {
		tx.Rollback()
		return err
	}
	if len(teamIDs) > 0 {
		now := time.Now().UTC()
		if err := insertUserTeamBindings(tx, userID, teamIDs, now); err != nil {
			tx.Rollback()
			return err
		}
	}
	if err := bumpUserAuthzVersionTx(tx, userID, time.Now().UTC()); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit().Error
}

func (r *Repository) ResolveRoleIDs(ctx context.Context, refs []string) ([]string, error) {
	refs = compactBindingRefs(refs)
	if len(refs) == 0 {
		return []string{}, nil
	}
	// Match by immutable role.id only (never mutable display names).
	rows, err := dbtx.DB(ctx, r.db).Raw(`
		SELECT id
		FROM roles
		WHERE id IN ?
		ORDER BY id ASC
	`, refs).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	roleIDs := make([]string, 0)
	for rows.Next() {
		var roleID string
		if err := rows.Scan(&roleID); err != nil {
			return nil, err
		}
		roleIDs = append(roleIDs, roleID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return compactBindingRefs(roleIDs), nil
}

func (r *Repository) HasActiveLinkSuppression(ctx context.Context, userID, providerType, providerID, providerUserID string) (bool, error) {
	var id string
	err := dbtx.DB(ctx, r.db).Raw(`
		SELECT id
		FROM identity_link_suppressions
		WHERE user_id = ? AND provider_type = ? AND provider_id = ? AND provider_user_id = ? AND cleared_at IS NULL
		LIMIT 1
	`, strings.TrimSpace(userID), strings.TrimSpace(providerType), strings.TrimSpace(providerID), strings.TrimSpace(providerUserID)).Row().Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return id != "", nil
}

func (r *Repository) ResolveTeamIDsForExternalRefs(ctx context.Context, providerType, providerID string, refs []string) ([]string, error) {
	refs = compactBindingRefs(refs)
	if len(refs) == 0 {
		return []string{}, nil
	}
	sources := compactBindingRefs([]string{providerType, providerID})
	if len(sources) == 0 {
		sources = []string{"__none__"}
	}
	rows, err := dbtx.DB(ctx, r.db).Raw(`
		SELECT id
		FROM teams
		WHERE id IN ?
			OR slug IN ?
			OR org_path IN ?
			OR (
				external_id IN ?
				AND (
					source IN ?
					OR source IN (
						SELECT 'directory:' || id
						FROM directory_connections
						WHERE provider_type = ? AND login_provider_id = ? AND enabled = TRUE
					)
				)
			)
			OR id IN (
				SELECT DISTINCT organization.local_team_id
				FROM directory_organizations AS organization
				JOIN directory_connections AS connection ON connection.id = organization.connection_id
				WHERE organization.external_id IN ?
					AND organization.status = 'active'
					AND COALESCE(organization.local_team_id, '') <> ''
					AND connection.provider_type = ?
					AND connection.login_provider_id = ?
					AND connection.enabled = TRUE
			)
		ORDER BY COALESCE(org_path, '/' || slug) ASC, id ASC
	`, refs, refs, refs, refs, sources, providerType, providerID, refs, providerType, providerID).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	teamIDs := make([]string, 0)
	for rows.Next() {
		var teamID string
		if err := rows.Scan(&teamID); err != nil {
			return nil, err
		}
		teamIDs = append(teamIDs, teamID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return compactBindingRefs(teamIDs), nil
}

func (r *Repository) SyncExternalRoleBindings(ctx context.Context, userID, source, providerID string, roleIDs []string, replace bool) error {
	return r.syncExternalBindings(ctx, userID, source, providerID, roleIDs, replace, "role")
}

func (r *Repository) SyncExternalTeamBindings(ctx context.Context, userID, source, providerID string, teamIDs []string, replace bool) error {
	return r.syncExternalBindings(ctx, userID, source, providerID, teamIDs, replace, "team")
}

func (r *Repository) syncExternalBindings(ctx context.Context, userID, source, providerID string, bindingIDs []string, replace bool, kind string) error {
	bindingIDs = compactBindingRefs(bindingIDs)
	source = externalBindingSource(source)
	providerID = strings.TrimSpace(providerID)
	tx := dbtx.DB(ctx, r.db).Begin()
	if tx.Error != nil {
		return tx.Error
	}
	before, err := listUserBindingIDsTx(tx, userID, kind)
	if err != nil {
		tx.Rollback()
		return err
	}
	if replace {
		var result *gorm.DB
		switch kind {
		case "role":
			result = tx.Exec(`DELETE FROM user_role_bindings WHERE user_id = ? AND source = ? AND COALESCE(provider_id, '') = ?`, userID, source, providerID)
		case "team":
			result = tx.Exec(`DELETE FROM user_team_bindings WHERE user_id = ? AND source = ? AND COALESCE(provider_id, '') = ?`, userID, source, providerID)
		default:
			tx.Rollback()
			return fmt.Errorf("unsupported external binding kind %q", kind)
		}
		if err := result.Error; err != nil {
			tx.Rollback()
			return err
		}
	}
	if len(bindingIDs) > 0 {
		now := time.Now().UTC()
		var insertErr error
		if kind == "role" {
			insertErr = insertExternalUserRoleBindings(tx, userID, source, providerID, bindingIDs, now)
		} else {
			insertErr = insertExternalUserTeamBindings(tx, userID, source, providerID, bindingIDs, now)
		}
		if insertErr != nil {
			tx.Rollback()
			return insertErr
		}
	}
	after, err := listUserBindingIDsTx(tx, userID, kind)
	if err != nil {
		tx.Rollback()
		return err
	}
	// Only bump authz_version when effective bindings actually changed so repeat logins do not revoke other sessions.
	if !equalStringSlices(before, after) {
		if err := bumpUserAuthzVersionTx(tx, userID, time.Now().UTC()); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit().Error
}

func listUserBindingIDsTx(tx *gorm.DB, userID, kind string) ([]string, error) {
	var query string
	switch kind {
	case "role":
		query = `SELECT role_id FROM user_role_bindings WHERE user_id = ? ORDER BY role_id ASC`
	case "team":
		query = `SELECT team_id FROM user_team_bindings WHERE user_id = ? ORDER BY team_id ASC`
	default:
		return nil, fmt.Errorf("unsupported external binding kind %q", kind)
	}
	rows, err := tx.Raw(query, userID).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (r *Repository) ListTeams(ctx context.Context, userID string) ([]string, error) {
	rows, err := dbtx.DB(ctx, r.db).Raw(`
		SELECT team_id
		FROM user_team_bindings
		WHERE user_id = ?
		ORDER BY team_id ASC
	`, userID).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	teams := make([]string, 0)
	for rows.Next() {
		var teamID string
		if err := rows.Scan(&teamID); err != nil {
			return nil, err
		}
		teams = append(teams, teamID)
	}
	return teams, rows.Err()
}

func (r *Repository) ListProjects(ctx context.Context, userID string) ([]string, error) {
	rows, err := dbtx.DB(ctx, r.db).Raw(`
		SELECT project_id
		FROM user_project_bindings
		WHERE user_id = ?
		ORDER BY project_id ASC
	`, userID).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	projects := make([]string, 0)
	for rows.Next() {
		var projectID string
		if err := rows.Scan(&projectID); err != nil {
			return nil, err
		}
		projects = append(projects, projectID)
	}
	return projects, rows.Err()
}

func (r *Repository) FindIdentity(ctx context.Context, providerType, providerID, providerUserID string) (OIDCIdentity, error) {
	row := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, user_id, provider_type, provider_id, provider_user_id, profile, last_login_at
		FROM user_identities
		WHERE provider_type = ? AND provider_id = ? AND provider_user_id = ?
		LIMIT 1
	`, providerType, providerID, providerUserID).Row()
	return scanIdentity(row)
}

func (r *Repository) ListIdentitiesByUserID(ctx context.Context, userID string) ([]OIDCIdentity, error) {
	rows, err := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, user_id, provider_type, provider_id, provider_user_id, profile, last_login_at
		FROM user_identities
		WHERE user_id = ?
		ORDER BY provider_type ASC, provider_id ASC, provider_user_id ASC
	`, userID).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]OIDCIdentity, 0)
	for rows.Next() {
		item, err := scanIdentityRows(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) UpsertOIDCIdentity(ctx context.Context, identity OIDCIdentity) error {
	profile, err := json.Marshal(identity.Profile)
	if err != nil {
		return fmt.Errorf("marshal oidc profile: %w", err)
	}
	now := time.Now().UTC()
	return dbtx.DB(ctx, r.db).Exec(`
		INSERT INTO user_identities (id, user_id, provider_type, provider_id, provider_user_id, profile, last_login_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (provider_type, provider_id, provider_user_id) DO UPDATE SET
			user_id = EXCLUDED.user_id,
			profile = EXCLUDED.profile,
			last_login_at = EXCLUDED.last_login_at,
			updated_at = EXCLUDED.updated_at
	`, identity.ID, identity.UserID, identity.ProviderType, identity.ProviderID, identity.ProviderUserID, string(profile), identity.LastLoginAt, now, now).Error
}

func (r *Repository) CreateSession(ctx context.Context, session Session) error {
	metadata, err := json.Marshal(session.Metadata)
	if err != nil {
		return fmt.Errorf("marshal session metadata: %w", err)
	}
	now := time.Now().UTC()
	authenticatedAt := session.AuthenticatedAt.UTC()
	if authenticatedAt.IsZero() {
		authenticatedAt = now
	}
	authzVersion := session.AuthzVersion
	if authzVersion < 1 {
		authzVersion = 1
	}
	accessMode, governedClientID, governedSkillID, err := domainidentity.CredentialAccessColumns(session.AccessMode, session.GovernedAI)
	if err != nil {
		return err
	}
	return dbtx.DB(ctx, r.db).Exec(`
		INSERT INTO sessions (id, user_id, refresh_token_id, provider_type, status, expires_at, authenticated_at, last_seen_at, access_mode, governed_ai_client_id, governed_skill_id, metadata, authz_version, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, session.ID, session.UserID, session.RefreshTokenID, session.ProviderType, session.Status, session.ExpiresAt, authenticatedAt, session.LastSeenAt, accessMode, governedClientID, governedSkillID, string(metadata), authzVersion, now, now).Error
}

func (r *Repository) GetSessionByRefreshID(ctx context.Context, refreshID string) (Session, error) {
	row := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, user_id, refresh_token_id, provider_type, status, expires_at, authenticated_at, last_seen_at, access_mode, governed_ai_client_id, governed_skill_id, metadata, authz_version
		FROM sessions
		WHERE refresh_token_id = ?
		LIMIT 1
	`, refreshID).Row()
	return scanSession(row)
}

func (r *Repository) GetAuthSessionByID(ctx context.Context, sessionID string) (Session, error) {
	row := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, user_id, refresh_token_id, provider_type, status, expires_at, authenticated_at, last_seen_at, access_mode, governed_ai_client_id, governed_skill_id, metadata, authz_version
		FROM sessions
		WHERE id = ?
		LIMIT 1
	`, sessionID).Row()
	return scanSession(row)
}

func (r *Repository) TouchSession(ctx context.Context, refreshID string, lastSeenAt time.Time, authzVersion int64) error {
	if authzVersion < 1 {
		authzVersion = 1
	}
	return dbtx.DB(ctx, r.db).Exec(`
		UPDATE sessions
		SET last_seen_at = ?, authz_version = ?, updated_at = ?
		WHERE refresh_token_id = ?
	`, lastSeenAt, authzVersion, time.Now().UTC(), refreshID).Error
}

func (r *Repository) RevokeSession(ctx context.Context, refreshID string) error {
	return dbtx.DB(ctx, r.db).Exec(`
		UPDATE sessions
		SET status = 'revoked', updated_at = ?
		WHERE refresh_token_id = ?
	`, time.Now().UTC(), refreshID).Error
}

func (r *Repository) GetSessionByID(ctx context.Context, sessionID string) (domainidentity.SessionRecord, error) {
	row := dbtx.DB(ctx, r.db).Raw(`
		SELECT
			s.id,
			s.user_id,
			u.display_name,
			u.email,
			s.provider_type,
			s.status,
			s.expires_at,
			s.last_seen_at,
			s.created_at,
			s.refresh_token_id,
			s.access_mode,
			s.governed_ai_client_id,
			s.governed_skill_id,
			s.metadata
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.id = ?
		LIMIT 1
	`, sessionID).Row()
	return scanSessionRecord(row)
}

func (r *Repository) ListSessionRecords(ctx context.Context, limit int) ([]domainidentity.SessionRecord, error) {
	rows, err := dbtx.DB(ctx, r.db).Raw(`
		SELECT
			s.id,
			s.user_id,
			u.display_name,
			u.email,
			s.provider_type,
			s.status,
			s.expires_at,
			s.last_seen_at,
			s.created_at,
			s.refresh_token_id,
			s.access_mode,
			s.governed_ai_client_id,
			s.governed_skill_id,
			s.metadata
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		ORDER BY CASE WHEN s.last_seen_at IS NULL THEN 1 ELSE 0 END ASC, s.last_seen_at DESC, s.created_at DESC
		LIMIT ?
	`, limit).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]domainidentity.SessionRecord, 0, limit)
	for rows.Next() {
		item, err := scanSessionRecordRows(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) ListSessionRecordsByUserID(ctx context.Context, userID string, limit int) ([]domainidentity.SessionRecord, error) {
	rows, err := dbtx.DB(ctx, r.db).Raw(`
		SELECT
			s.id,
			s.user_id,
			u.display_name,
			u.email,
			s.provider_type,
			s.status,
			s.expires_at,
			s.last_seen_at,
			s.created_at,
			s.refresh_token_id,
			s.access_mode,
			s.governed_ai_client_id,
			s.governed_skill_id,
			s.metadata
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.user_id = ?
		ORDER BY CASE WHEN s.last_seen_at IS NULL THEN 1 ELSE 0 END ASC, s.last_seen_at DESC, s.created_at DESC
		LIMIT ?
	`, userID, limit).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]domainidentity.SessionRecord, 0, limit)
	for rows.Next() {
		item, err := scanSessionRecordRows(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) RevokeSessionByID(ctx context.Context, sessionID string) error {
	result := dbtx.DB(ctx, r.db).Exec(`
		UPDATE sessions
		SET status = 'revoked', updated_at = ?
		WHERE id = ?
	`, time.Now().UTC(), sessionID)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) RevokeSessionsByUserID(ctx context.Context, userID string) error {
	return dbtx.DB(ctx, r.db).Exec(`
		UPDATE sessions
		SET status = 'revoked', updated_at = ?
		WHERE user_id = ? AND status = 'active'
	`, time.Now().UTC(), userID).Error
}

func (r *Repository) RevokeOtherSessionsByUserID(ctx context.Context, userID, keepSessionID string) error {
	_, err := r.RevokeOtherSessionsByUserIDReturning(ctx, userID, keepSessionID)
	return err
}

func (r *Repository) RevokeOtherSessionsByUserIDReturning(ctx context.Context, userID, keepSessionID string) ([]string, error) {
	keepSessionID = strings.TrimSpace(keepSessionID)
	var rows []struct {
		ID string `gorm:"column:id"`
	}
	var err error
	if keepSessionID == "" {
		err = dbtx.DB(ctx, r.db).Raw(`
			UPDATE sessions
			SET status = 'revoked', updated_at = ?
			WHERE user_id = ? AND status = 'active'
			RETURNING id
		`, time.Now().UTC(), userID).Scan(&rows).Error
	} else {
		err = dbtx.DB(ctx, r.db).Raw(`
			UPDATE sessions
			SET status = 'revoked', updated_at = ?
			WHERE user_id = ? AND status = 'active' AND id <> ?
			RETURNING id
		`, time.Now().UTC(), userID, keepSessionID).Scan(&rows).Error
	}
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids, nil
}

func (r *Repository) CreateEphemeralToken(ctx context.Context, token EphemeralToken) error {
	payload, err := json.Marshal(token.Payload)
	if err != nil {
		return fmt.Errorf("marshal ephemeral token payload: %w", err)
	}
	createdAt := token.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	return dbtx.DB(ctx, r.db).Exec(`
		INSERT INTO auth_ephemeral_tokens (token, kind, payload, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?)
	`, token.Token, token.Kind, string(payload), token.ExpiresAt, createdAt).Error
}

func (r *Repository) GetEphemeralToken(ctx context.Context, tokenID, kind string) (EphemeralToken, error) {
	row := dbtx.DB(ctx, r.db).Raw(`
		SELECT token, kind, payload, expires_at, created_at
		FROM auth_ephemeral_tokens
		WHERE token = ? AND kind = ? AND expires_at > ?
		LIMIT 1
	`, tokenID, kind, time.Now().UTC()).Row()
	return scanEphemeralToken(row)
}

func (r *Repository) ConsumeEphemeralToken(ctx context.Context, tokenID, kind string) (EphemeralToken, error) {
	row := dbtx.DB(ctx, r.db).Raw(`
		DELETE FROM auth_ephemeral_tokens
		WHERE token = ? AND kind = ? AND expires_at > ?
		RETURNING token, kind, payload, expires_at, created_at
	`, tokenID, kind, time.Now().UTC()).Row()
	return scanEphemeralToken(row)
}

func (r *Repository) DeleteUser(ctx context.Context, userID string) error {
	tx := dbtx.DB(ctx, r.db).Begin()
	if tx.Error != nil {
		return tx.Error
	}
	for _, query := range []string{
		`DELETE FROM sessions WHERE user_id = ?`,
		`DELETE FROM user_identities WHERE user_id = ?`,
		`DELETE FROM user_password_credentials WHERE user_id = ?`,
		`DELETE FROM user_project_bindings WHERE user_id = ?`,
		`DELETE FROM user_team_bindings WHERE user_id = ?`,
		`DELETE FROM user_role_bindings WHERE user_id = ?`,
	} {
		if err := tx.Exec(query, userID).Error; err != nil {
			tx.Rollback()
			return err
		}
	}
	result := tx.Exec(`DELETE FROM users WHERE id = ?`, userID)
	if result.Error != nil {
		tx.Rollback()
		var stateErr sqlStateError
		if errors.As(result.Error, &stateErr) && stateErr.SQLState() == "AM001" {
			return apperrors.NewBusiness(apperrors.ErrConflict, "assistant_mesh_inheritance_required",
				"Reassign published Heya assets before deleting this user.", "请先处理该用户已发布的 Heya 资产继承，再删除账号。")
		}
		return result.Error
	}
	if result.RowsAffected == 0 {
		tx.Rollback()
		return ErrNotFound
	}
	return tx.Commit().Error
}

func (r *Repository) ListUsers(ctx context.Context) ([]domainaccess.UserRecord, error) {
	rows, err := dbtx.DB(ctx, r.db).Raw(`
		SELECT
			u.id,
			u.username,
			u.email,
			u.display_name,
			u.status,
			u.tags,
			u.preferences
		FROM users u
		ORDER BY u.username ASC, u.id ASC
	`).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]domainaccess.UserRecord, 0)
	userIDs := make([]string, 0)
	for rows.Next() {
		var item domainaccess.UserRecord
		var tags []byte
		var preferences []byte
		if err := rows.Scan(&item.ID, &item.Username, &item.Email, &item.DisplayName, &item.Status, &tags, &preferences); err != nil {
			return nil, err
		}
		if len(tags) > 0 {
			_ = json.Unmarshal(tags, &item.Tags)
		}
		if len(preferences) > 0 {
			item.AvatarURL, item.AvatarFit = avatarPreferences(preferences)
		}
		items = append(items, item)
		userIDs = append(userIDs, item.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	roleMap, err := r.loadStringBindings(ctx, `
		SELECT user_id, role_id
		FROM user_role_bindings
		WHERE user_id IN ?
		ORDER BY user_id ASC, role_id ASC
	`, userIDs)
	if err != nil {
		return nil, err
	}
	teamMap, err := r.loadStringBindings(ctx, `
		SELECT user_id, team_id
		FROM user_team_bindings
		WHERE user_id IN ?
		ORDER BY user_id ASC, team_id ASC
	`, userIDs)
	if err != nil {
		return nil, err
	}
	projectMap, err := r.loadStringBindings(ctx, `
		SELECT user_id, project_id
		FROM user_project_bindings
		WHERE user_id IN ?
		ORDER BY user_id ASC, project_id ASC
	`, userIDs)
	if err != nil {
		return nil, err
	}
	loginSourceMap, err := r.loadUserLoginSources(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	identityLogins, err := r.loadLatestTimes(ctx, `
		SELECT user_id, MAX(last_login_at) AS latest_at
		FROM user_identities
		WHERE user_id IN ?
		GROUP BY user_id
	`, userIDs)
	if err != nil {
		return nil, err
	}
	sessionLogins, err := r.loadLatestTimes(ctx, `
		SELECT user_id, MAX(created_at) AS latest_at
		FROM sessions
		WHERE user_id IN ?
		GROUP BY user_id
	`, userIDs)
	if err != nil {
		return nil, err
	}

	for index := range items {
		item := &items[index]
		item.Roles = roleMap[item.ID]
		item.Teams = teamMap[item.ID]
		item.Projects = projectMap[item.ID]
		item.LoginSources = loginSourceMap[item.ID]
		item.LastLoginAt = maxTimePointer(identityLogins[item.ID], sessionLogins[item.ID])
	}
	return items, nil
}

func (r *Repository) loadUserLoginSources(ctx context.Context, userIDs []string) (map[string][]domainaccess.UserLoginSource, error) {
	items := make(map[string][]domainaccess.UserLoginSource, len(userIDs))
	for _, userID := range userIDs {
		items[userID] = []domainaccess.UserLoginSource{}
	}
	if len(userIDs) == 0 {
		return items, nil
	}
	rows, err := dbtx.DB(ctx, r.db).Raw(`
		SELECT user_id, provider_type, provider_id
		FROM user_identities
		WHERE user_id IN ?
		UNION ALL
		SELECT user_id, 'password' AS provider_type, '' AS provider_id
		FROM user_password_credentials
		WHERE user_id IN ?
		ORDER BY user_id ASC, provider_type ASC, provider_id ASC
	`, userIDs, userIDs).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var userID string
		var source domainaccess.UserLoginSource
		if err := rows.Scan(&userID, &source.Type, &source.ProviderID); err != nil {
			return nil, err
		}
		items[userID] = append(items[userID], source)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func avatarPreferences(data []byte) (string, string) {
	var values map[string]any
	if json.Unmarshal(data, &values) != nil {
		return "", ""
	}
	avatarURL, _ := values["avatarUrl"].(string)
	avatarFit, _ := values["avatarFit"].(string)
	return avatarURL, avatarFit
}

func (r *Repository) CreateUser(ctx context.Context, input domainaccess.UserInput) (domainaccess.UserRecord, error) {
	tags, err := json.Marshal(input.Tags)
	if err != nil {
		return domainaccess.UserRecord{}, fmt.Errorf("marshal user tags: %w", err)
	}
	prefsMap := input.Preferences
	if prefsMap == nil {
		prefsMap = map[string]any{}
	}
	preferences, err := json.Marshal(prefsMap)
	if err != nil {
		return domainaccess.UserRecord{}, fmt.Errorf("marshal user preferences: %w", err)
	}
	now := time.Now().UTC()
	tx := dbtx.DB(ctx, r.db).Begin()
	if tx.Error != nil {
		return domainaccess.UserRecord{}, tx.Error
	}
	if err := tx.Exec(`
		INSERT INTO users (id, username, email, display_name, status, tags, preferences, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, input.ID, input.Username, strings.ToLower(input.Email), input.DisplayName, input.Status, string(tags), string(preferences), now, now).Error; err != nil {
		tx.Rollback()
		return domainaccess.UserRecord{}, err
	}
	if strings.TrimSpace(input.Password) != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
		if err != nil {
			tx.Rollback()
			return domainaccess.UserRecord{}, fmt.Errorf("hash password: %w", err)
		}
		if err := tx.Exec(`
			INSERT INTO user_password_credentials (user_id, password_hash, password_updated_at, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (user_id) DO UPDATE SET
				password_hash = EXCLUDED.password_hash,
				password_updated_at = EXCLUDED.password_updated_at,
				updated_at = EXCLUDED.updated_at
		`, input.ID, string(hash), now, now, now).Error; err != nil {
			tx.Rollback()
			return domainaccess.UserRecord{}, err
		}
	}
	if len(input.RoleIDs) > 0 {
		if err := insertUserRoleBindings(tx, input.ID, input.RoleIDs, now); err != nil {
			tx.Rollback()
			return domainaccess.UserRecord{}, err
		}
	}
	if len(input.TeamIDs) > 0 {
		if err := insertUserTeamBindings(tx, input.ID, input.TeamIDs, now); err != nil {
			tx.Rollback()
			return domainaccess.UserRecord{}, err
		}
	}
	if err := tx.Commit().Error; err != nil {
		return domainaccess.UserRecord{}, err
	}
	return domainaccess.UserRecord{
		ID:          input.ID,
		Username:    input.Username,
		Email:       strings.ToLower(input.Email),
		DisplayName: input.DisplayName,
		Status:      input.Status,
		Tags:        append([]string(nil), input.Tags...),
		Roles:       append([]string(nil), input.RoleIDs...),
		Teams:       append([]string(nil), input.TeamIDs...),
		Projects:    []string{},
	}, nil
}

func (r *Repository) UpdateUser(ctx context.Context, userID string, input domainaccess.UserInput) (domainaccess.UserRecord, error) {
	tags, err := json.Marshal(input.Tags)
	if err != nil {
		return domainaccess.UserRecord{}, fmt.Errorf("marshal user tags: %w", err)
	}
	prefsMap := input.Preferences
	if prefsMap == nil {
		prefsMap = map[string]any{}
	}
	preferences, err := json.Marshal(prefsMap)
	if err != nil {
		return domainaccess.UserRecord{}, fmt.Errorf("marshal user preferences: %w", err)
	}
	now := time.Now().UTC()
	tx := dbtx.DB(ctx, r.db).Begin()
	if tx.Error != nil {
		return domainaccess.UserRecord{}, tx.Error
	}
	result := tx.Exec(`
		UPDATE users
		SET username = ?, email = ?, display_name = ?, status = ?, tags = ?, preferences = ?, updated_at = ?
		WHERE id = ?
	`, input.Username, strings.ToLower(input.Email), input.DisplayName, input.Status, string(tags), string(preferences), now, userID)
	if result.Error != nil {
		tx.Rollback()
		return domainaccess.UserRecord{}, result.Error
	}
	if result.RowsAffected == 0 {
		tx.Rollback()
		return domainaccess.UserRecord{}, ErrNotFound
	}
	if strings.TrimSpace(input.Password) != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
		if err != nil {
			tx.Rollback()
			return domainaccess.UserRecord{}, fmt.Errorf("hash password: %w", err)
		}
		if err := tx.Exec(`
			INSERT INTO user_password_credentials (user_id, password_hash, password_updated_at, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (user_id) DO UPDATE SET
				password_hash = EXCLUDED.password_hash,
				password_updated_at = EXCLUDED.password_updated_at,
				updated_at = EXCLUDED.updated_at
		`, userID, string(hash), now, now, now).Error; err != nil {
			tx.Rollback()
			return domainaccess.UserRecord{}, err
		}
	}
	if input.RoleIDs != nil {
		if err := replaceUserRoleBindingsTx(tx, userID, input.RoleIDs, now); err != nil {
			tx.Rollback()
			return domainaccess.UserRecord{}, err
		}
	}
	if input.TeamIDs != nil {
		if err := replaceUserTeamBindingsTx(tx, userID, input.TeamIDs, now); err != nil {
			tx.Rollback()
			return domainaccess.UserRecord{}, err
		}
	}
	if err := bumpUserAuthzVersionTx(tx, userID, now); err != nil {
		tx.Rollback()
		return domainaccess.UserRecord{}, err
	}
	if err := tx.Commit().Error; err != nil {
		return domainaccess.UserRecord{}, err
	}
	user, err := r.GetByID(ctx, userID)
	if err != nil {
		return domainaccess.UserRecord{}, err
	}
	roles, _ := r.ListRoles(ctx, userID)
	teams, _ := r.ListTeams(ctx, userID)
	projects, _ := r.ListProjects(ctx, userID)
	return domainaccess.UserRecord{
		ID:          user.ID,
		Username:    user.Username,
		Email:       user.Email,
		DisplayName: user.DisplayName,
		Status:      user.Status,
		Tags:        user.Tags,
		Roles:       roles,
		Teams:       teams,
		Projects:    projects,
	}, nil
}

func (r *Repository) ListTeamsDetailed(ctx context.Context) ([]domainaccess.TeamRecord, error) {
	rows, err := dbtx.DB(ctx, r.db).Raw(`
		SELECT
			t.id,
			COALESCE(t.parent_id, '') AS parent_id,
			t.name,
			t.slug,
			COALESCE(t.org_path, '') AS org_path,
			COALESCE(t.source, 'local') AS source,
			COALESCE(t.external_id, '') AS external_id,
			t.metadata,
			COALESCE(user_counts.user_count, 0) AS user_count
		FROM teams t
		LEFT JOIN (
			SELECT team_id, COUNT(DISTINCT user_id) AS user_count
			FROM user_team_bindings
			GROUP BY team_id
		) user_counts ON user_counts.team_id = t.id
		ORDER BY COALESCE(t.org_path, '/' || t.slug) ASC, t.name ASC, t.id ASC
	`).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]domainaccess.TeamRecord, 0)
	for rows.Next() {
		var item domainaccess.TeamRecord
		var metadata []byte
		if err := rows.Scan(&item.ID, &item.ParentID, &item.Name, &item.Slug, &item.Path, &item.Source, &item.ExternalID, &metadata, &item.UserCount); err != nil {
			return nil, err
		}
		if len(metadata) > 0 {
			_ = json.Unmarshal(metadata, &item.Metadata)
		}
		if item.Metadata == nil {
			item.Metadata = map[string]any{}
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) CreateTeam(ctx context.Context, input domainaccess.TeamInput) (domainaccess.TeamRecord, error) {
	metadata, err := json.Marshal(input.Metadata)
	if err != nil {
		return domainaccess.TeamRecord{}, fmt.Errorf("marshal team metadata: %w", err)
	}
	now := time.Now().UTC()
	path, err := r.resolveTeamPath(ctx, input.ParentID, input.Slug, input.Path)
	if err != nil {
		return domainaccess.TeamRecord{}, err
	}
	if err := dbtx.DB(ctx, r.db).Exec(`
		INSERT INTO teams (id, parent_id, name, slug, org_path, source, external_id, metadata, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, strings.TrimSpace(input.ID), nullableString(input.ParentID), strings.TrimSpace(input.Name), strings.TrimSpace(input.Slug), path, teamSource(input.Source), nullableString(input.ExternalID), string(metadata), now, now).Error; err != nil {
		return domainaccess.TeamRecord{}, err
	}
	return domainaccess.TeamRecord{
		ID:         strings.TrimSpace(input.ID),
		ParentID:   strings.TrimSpace(input.ParentID),
		Name:       strings.TrimSpace(input.Name),
		Slug:       strings.TrimSpace(input.Slug),
		Path:       path,
		Source:     teamSource(input.Source),
		ExternalID: strings.TrimSpace(input.ExternalID),
		Metadata:   input.Metadata,
		UserCount:  0,
	}, nil
}

func (r *Repository) UpdateTeam(ctx context.Context, teamID string, input domainaccess.TeamInput) (domainaccess.TeamRecord, error) {
	metadata, err := json.Marshal(input.Metadata)
	if err != nil {
		return domainaccess.TeamRecord{}, fmt.Errorf("marshal team metadata: %w", err)
	}
	path, err := r.resolveTeamPath(ctx, input.ParentID, input.Slug, input.Path)
	if err != nil {
		return domainaccess.TeamRecord{}, err
	}
	if err := r.ensureValidTeamParent(ctx, strings.TrimSpace(teamID), input.ParentID); err != nil {
		return domainaccess.TeamRecord{}, err
	}
	result := dbtx.DB(ctx, r.db).Exec(`
		UPDATE teams
		SET parent_id = ?, name = ?, slug = ?, org_path = ?, source = ?, external_id = ?, metadata = ?, updated_at = ?
		WHERE id = ?
	`, nullableString(input.ParentID), strings.TrimSpace(input.Name), strings.TrimSpace(input.Slug), path, teamSource(input.Source), nullableString(input.ExternalID), string(metadata), time.Now().UTC(), strings.TrimSpace(teamID))
	if result.Error != nil {
		return domainaccess.TeamRecord{}, result.Error
	}
	if result.RowsAffected == 0 {
		return domainaccess.TeamRecord{}, gorm.ErrRecordNotFound
	}
	if err := r.refreshTeamSubtreePaths(ctx, strings.TrimSpace(teamID), path); err != nil {
		return domainaccess.TeamRecord{}, err
	}
	items, err := r.ListTeamsDetailed(ctx)
	if err != nil {
		return domainaccess.TeamRecord{}, err
	}
	for _, item := range items {
		if item.ID == strings.TrimSpace(teamID) {
			return item, nil
		}
	}
	return domainaccess.TeamRecord{}, gorm.ErrRecordNotFound
}

func (r *Repository) ensureValidTeamParent(ctx context.Context, teamID, parentID string) error {
	teamID = strings.TrimSpace(teamID)
	parentID = strings.TrimSpace(parentID)
	if teamID == "" || parentID == "" {
		return nil
	}
	var count int
	if err := dbtx.DB(ctx, r.db).Raw(`
		WITH RECURSIVE descendants AS (
			SELECT id
			FROM teams
			WHERE parent_id = ?
			UNION ALL
			SELECT child.id
			FROM teams child
			JOIN descendants ON child.parent_id = descendants.id
		)
		SELECT COUNT(1)
		FROM descendants
		WHERE id = ?
	`, teamID, parentID).Row().Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("team parent cannot be one of its descendants")
	}
	return nil
}

func (r *Repository) resolveTeamPath(ctx context.Context, parentID, slug, explicitPath string) (string, error) {
	path := strings.TrimSpace(explicitPath)
	if path != "" {
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		return strings.TrimRight(path, "/"), nil
	}
	slug = strings.Trim(strings.TrimSpace(slug), "/")
	if slug == "" {
		return "", nil
	}
	parentID = strings.TrimSpace(parentID)
	if parentID == "" {
		return "/" + slug, nil
	}
	var parentPath string
	if err := dbtx.DB(ctx, r.db).Raw(`
		SELECT COALESCE(org_path, '/' || slug)
		FROM teams
		WHERE id = ?
		LIMIT 1
	`, parentID).Row().Scan(&parentPath); err != nil {
		return "", err
	}
	parentPath = strings.TrimRight(strings.TrimSpace(parentPath), "/")
	if parentPath == "" {
		parentPath = "/" + parentID
	}
	return parentPath + "/" + slug, nil
}

func (r *Repository) refreshTeamSubtreePaths(ctx context.Context, rootID, rootPath string) error {
	rootID = strings.TrimSpace(rootID)
	rootPath = strings.TrimRight(strings.TrimSpace(rootPath), "/")
	if rootID == "" || rootPath == "" {
		return nil
	}
	return dbtx.DB(ctx, r.db).Exec(`
		WITH RECURSIVE team_tree AS (
			SELECT id, parent_id, slug, CAST(? AS TEXT) AS org_path
			FROM teams
			WHERE id = ?
			UNION ALL
			SELECT child.id, child.parent_id, child.slug, team_tree.org_path || '/' || child.slug
			FROM teams child
			JOIN team_tree ON child.parent_id = team_tree.id
		)
		UPDATE teams AS target
		SET org_path = team_tree.org_path
		FROM team_tree
		WHERE target.id = team_tree.id
	`, rootPath, rootID).Error
}

func nullableString(value string) any {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return value
}

func teamSource(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "local"
	}
	return value
}

func (r *Repository) DeleteTeam(ctx context.Context, teamID string) error {
	result := dbtx.DB(ctx, r.db).Exec(`DELETE FROM teams WHERE id = ?`, strings.TrimSpace(teamID))
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func scanUser(row *sql.Row) (User, error) {
	var user User
	var tags []byte
	var preferences []byte
	var createdAt sql.NullTime
	if err := row.Scan(&user.ID, &user.Username, &user.Email, &user.DisplayName, &user.Status, &tags, &preferences, &user.AuthzVersion, &createdAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, ErrNotFound
		}
		return User{}, err
	}
	if len(tags) > 0 {
		_ = json.Unmarshal(tags, &user.Tags)
	}
	if len(preferences) > 0 {
		_ = json.Unmarshal(preferences, &user.Preferences)
	}
	if user.AuthzVersion < 1 {
		user.AuthzVersion = 1
	}
	if createdAt.Valid {
		user.CreatedAt = createdAt.Time.UTC()
	}
	return user, nil
}

func scanIdentity(row *sql.Row) (OIDCIdentity, error) {
	var identity OIDCIdentity
	var profile []byte
	var lastLoginAt sql.NullTime
	if err := row.Scan(&identity.ID, &identity.UserID, &identity.ProviderType, &identity.ProviderID, &identity.ProviderUserID, &profile, &lastLoginAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return OIDCIdentity{}, ErrNotFound
		}
		return OIDCIdentity{}, err
	}
	if len(profile) > 0 {
		_ = json.Unmarshal(profile, &identity.Profile)
	}
	if lastLoginAt.Valid {
		identity.LastLoginAt = lastLoginAt.Time
	}
	return identity, nil
}

func scanIdentityRows(rows *sql.Rows) (OIDCIdentity, error) {
	var identity OIDCIdentity
	var profile []byte
	var lastLoginAt sql.NullTime
	if err := rows.Scan(&identity.ID, &identity.UserID, &identity.ProviderType, &identity.ProviderID, &identity.ProviderUserID, &profile, &lastLoginAt); err != nil {
		return OIDCIdentity{}, err
	}
	if len(profile) > 0 {
		_ = json.Unmarshal(profile, &identity.Profile)
	}
	if lastLoginAt.Valid {
		identity.LastLoginAt = lastLoginAt.Time
	}
	return identity, nil
}

func scanSession(row *sql.Row) (Session, error) {
	var session Session
	var metadata []byte
	var accessMode, governedClientID, governedSkillID string
	var authenticatedAt, lastSeenAt sql.NullTime
	if err := row.Scan(&session.ID, &session.UserID, &session.RefreshTokenID, &session.ProviderType, &session.Status, &session.ExpiresAt, &authenticatedAt, &lastSeenAt, &accessMode, &governedClientID, &governedSkillID, &metadata, &session.AuthzVersion); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Session{}, ErrNotFound
		}
		return Session{}, err
	}
	mode, binding, err := domainidentity.StoredCredentialAccessBinding(accessMode, governedClientID, governedSkillID)
	if err != nil {
		return Session{}, err
	}
	session.AccessMode = mode
	session.GovernedAI = binding
	if authenticatedAt.Valid {
		session.AuthenticatedAt = authenticatedAt.Time.UTC()
	}
	if lastSeenAt.Valid {
		session.LastSeenAt = lastSeenAt.Time
	}
	if len(metadata) > 0 {
		_ = json.Unmarshal(metadata, &session.Metadata)
	}
	if session.AuthzVersion < 1 {
		session.AuthzVersion = 1
	}
	return session, nil
}

func scanSessionRecord(row *sql.Row) (domainidentity.SessionRecord, error) {
	var item domainidentity.SessionRecord
	var metadata []byte
	var accessMode, governedClientID, governedSkillID string
	var lastSeenAt sql.NullTime
	if err := row.Scan(&item.ID, &item.UserID, &item.UserName, &item.Email, &item.ProviderType, &item.Status, &item.ExpiresAt, &lastSeenAt, &item.CreatedAt, &item.RefreshTokenID, &accessMode, &governedClientID, &governedSkillID, &metadata); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domainidentity.SessionRecord{}, ErrNotFound
		}
		return domainidentity.SessionRecord{}, err
	}
	mode, binding, err := domainidentity.StoredCredentialAccessBinding(accessMode, governedClientID, governedSkillID)
	if err != nil {
		return domainidentity.SessionRecord{}, err
	}
	item.AccessMode = mode
	item.GovernedAI = binding
	if lastSeenAt.Valid {
		item.LastSeenAt = lastSeenAt.Time
	}
	if len(metadata) > 0 {
		_ = json.Unmarshal(metadata, &item.Metadata)
	}
	return item, nil
}

func scanSessionRecordRows(rows *sql.Rows) (domainidentity.SessionRecord, error) {
	var item domainidentity.SessionRecord
	var metadata []byte
	var accessMode, governedClientID, governedSkillID string
	var lastSeenAt sql.NullTime
	if err := rows.Scan(&item.ID, &item.UserID, &item.UserName, &item.Email, &item.ProviderType, &item.Status, &item.ExpiresAt, &lastSeenAt, &item.CreatedAt, &item.RefreshTokenID, &accessMode, &governedClientID, &governedSkillID, &metadata); err != nil {
		return domainidentity.SessionRecord{}, err
	}
	mode, binding, err := domainidentity.StoredCredentialAccessBinding(accessMode, governedClientID, governedSkillID)
	if err != nil {
		return domainidentity.SessionRecord{}, err
	}
	item.AccessMode = mode
	item.GovernedAI = binding
	if lastSeenAt.Valid {
		item.LastSeenAt = lastSeenAt.Time
	}
	if len(metadata) > 0 {
		_ = json.Unmarshal(metadata, &item.Metadata)
	}
	return item, nil
}

func scanEphemeralToken(row *sql.Row) (EphemeralToken, error) {
	var item EphemeralToken
	var payload []byte
	if err := row.Scan(&item.Token, &item.Kind, &payload, &item.ExpiresAt, &item.CreatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return EphemeralToken{}, ErrNotFound
		}
		return EphemeralToken{}, err
	}
	if len(payload) > 0 {
		_ = json.Unmarshal(payload, &item.Payload)
	}
	return item, nil
}

func (r *Repository) loadStringBindings(ctx context.Context, query string, ownerIDs []string) (map[string][]string, error) {
	items := make(map[string][]string, len(ownerIDs))
	for _, ownerID := range ownerIDs {
		items[ownerID] = []string{}
	}
	if len(ownerIDs) == 0 {
		return items, nil
	}
	rows, err := dbtx.DB(ctx, r.db).Raw(query, ownerIDs).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var ownerID string
		var value string
		if err := rows.Scan(&ownerID, &value); err != nil {
			return nil, err
		}
		items[ownerID] = append(items[ownerID], value)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for ownerID := range items {
		items[ownerID] = compactSortedStrings(items[ownerID])
	}
	return items, nil
}

func (r *Repository) loadLatestTimes(ctx context.Context, query string, ownerIDs []string) (map[string]time.Time, error) {
	items := make(map[string]time.Time, len(ownerIDs))
	if len(ownerIDs) == 0 {
		return items, nil
	}
	rows, err := dbtx.DB(ctx, r.db).Raw(query, ownerIDs).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var ownerID string
		var latestAt sql.NullTime
		if err := rows.Scan(&ownerID, &latestAt); err != nil {
			return nil, err
		}
		if latestAt.Valid {
			items[ownerID] = latestAt.Time
		}
	}
	return items, rows.Err()
}

func insertUserRoleBindings(tx *gorm.DB, userID string, roleIDs []string, now time.Time) error {
	var builder strings.Builder
	args := make([]any, 0, len(roleIDs)*6)
	builder.WriteString(`
		INSERT INTO user_role_bindings (id, user_id, role_id, scope, created_at, updated_at)
		VALUES
	`)
	for i, roleID := range roleIDs {
		if i > 0 {
			builder.WriteString(",")
		}
		builder.WriteString(" (?, ?, ?, '{}', ?, ?)")
		args = append(args, fmt.Sprintf("%s:%s", userID, roleID), userID, roleID, now, now)
	}
	return tx.Exec(builder.String(), args...).Error
}

func insertUserTeamBindings(tx *gorm.DB, userID string, teamIDs []string, now time.Time) error {
	var builder strings.Builder
	args := make([]any, 0, len(teamIDs)*5)
	builder.WriteString(`
		INSERT INTO user_team_bindings (id, user_id, team_id, created_at, updated_at)
		VALUES
	`)
	for i, teamID := range teamIDs {
		if i > 0 {
			builder.WriteString(",")
		}
		builder.WriteString(" (?, ?, ?, ?, ?)")
		args = append(args, fmt.Sprintf("%s:%s", userID, teamID), userID, teamID, now, now)
	}
	return tx.Exec(builder.String(), args...).Error
}

func insertExternalUserRoleBindings(tx *gorm.DB, userID, source, providerID string, roleIDs []string, now time.Time) error {
	var builder strings.Builder
	args := make([]any, 0, len(roleIDs)*8)
	builder.WriteString(`
		INSERT INTO user_role_bindings (id, user_id, role_id, scope, source, provider_id, created_at, updated_at)
		VALUES
	`)
	for i, roleID := range roleIDs {
		if i > 0 {
			builder.WriteString(",")
		}
		builder.WriteString(" (?, ?, ?, '{}', ?, ?, ?, ?)")
		args = append(args, fmt.Sprintf("%s:%s:%s:%s", userID, source, providerID, roleID), userID, roleID, source, nullableString(providerID), now, now)
	}
	builder.WriteString(" ON CONFLICT (user_id, role_id) DO NOTHING")
	return tx.Exec(builder.String(), args...).Error
}

func insertExternalUserTeamBindings(tx *gorm.DB, userID, source, providerID string, teamIDs []string, now time.Time) error {
	var builder strings.Builder
	args := make([]any, 0, len(teamIDs)*7)
	builder.WriteString(`
		INSERT INTO user_team_bindings (id, user_id, team_id, source, provider_id, created_at, updated_at)
		VALUES
	`)
	for i, teamID := range teamIDs {
		if i > 0 {
			builder.WriteString(",")
		}
		builder.WriteString(" (?, ?, ?, ?, ?, ?, ?)")
		args = append(args, fmt.Sprintf("%s:%s:%s:%s", userID, source, providerID, teamID), userID, teamID, source, nullableString(providerID), now, now)
	}
	builder.WriteString(" ON CONFLICT (user_id, team_id) DO NOTHING")
	return tx.Exec(builder.String(), args...).Error
}

func replaceUserRoleBindingsTx(tx *gorm.DB, userID string, roleIDs []string, now time.Time) error {
	if err := tx.Exec(`DELETE FROM user_role_bindings WHERE user_id = ?`, userID).Error; err != nil {
		return err
	}
	if len(roleIDs) == 0 {
		return nil
	}
	return insertUserRoleBindings(tx, userID, roleIDs, now)
}

func replaceUserTeamBindingsTx(tx *gorm.DB, userID string, teamIDs []string, now time.Time) error {
	if err := tx.Exec(`DELETE FROM user_team_bindings WHERE user_id = ?`, userID).Error; err != nil {
		return err
	}
	if len(teamIDs) == 0 {
		return nil
	}
	return insertUserTeamBindings(tx, userID, teamIDs, now)
}

func bumpUserAuthzVersionTx(tx *gorm.DB, userID string, now time.Time) error {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil
	}
	return tx.Exec(`
		UPDATE users
		SET authz_version = GREATEST(authz_version, 1) + 1, updated_at = ?
		WHERE id = ?
	`, now, userID).Error
}

func compactBindingRefs(items []string) []string {
	if len(items) == 0 {
		return []string{}
	}
	normalized := make([]string, 0, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" || item == "<nil>" {
			continue
		}
		normalized = append(normalized, item)
	}
	return compactSortedStrings(normalized)
}

func externalBindingSource(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "external"
	}
	return value
}

func compactSortedStrings(items []string) []string {
	if len(items) == 0 {
		return []string{}
	}
	sort.Strings(items)
	result := items[:0]
	var last string
	for index, item := range items {
		if index == 0 || item != last {
			result = append(result, item)
			last = item
		}
	}
	return append([]string(nil), result...)
}

func maxTimePointer(left, right time.Time) *time.Time {
	switch {
	case left.IsZero() && right.IsZero():
		return nil
	case right.After(left):
		value := right
		return &value
	default:
		value := left
		return &value
	}
}
