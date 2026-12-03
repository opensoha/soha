package networkaccess

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	app "github.com/opensoha/soha/internal/application/networkaccess"
	domain "github.com/opensoha/soha/internal/domain/networkaccess"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"gorm.io/gorm"
)

const endpointOnboardingColumns = `id::text, device_id, user_id::text, server_origin, runtime_id, status, blocked,
	expires_at, created_at, updated_at, session_id, binding_digest, idempotency_key, control_key_fingerprint, ingest_key_fingerprint, COALESCE(challenge_digest, '')`

func (r *Repository) EndpointOnboardingPolicy(ctx context.Context) (domain.EndpointOnboardingPolicy, error) {
	return readEndpointOnboardingPolicy(r.db.WithContext(ctx), "")
}

func (r *Repository) PutEndpointOnboardingPolicy(ctx context.Context, policy domain.EndpointOnboardingPolicy) error {
	teams, err := json.Marshal(policy.AutoApproveTeamIDs)
	if err != nil {
		return err
	}
	return mutationError(r.db.WithContext(ctx).Exec(`UPDATE network_endpoint_onboarding_policy
		SET mode = ?, max_devices_per_user = ?, auto_approve_team_ids = ?::jsonb WHERE singleton`,
		policy.Mode, policy.MaxDevicesPerUser, string(teams)), "endpoint onboarding policy")
}

func readEndpointOnboardingPolicy(tx *gorm.DB, lock string) (domain.EndpointOnboardingPolicy, error) {
	var policy domain.EndpointOnboardingPolicy
	var teams []byte
	err := tx.Raw(`SELECT mode, max_devices_per_user, auto_approve_team_ids FROM network_endpoint_onboarding_policy WHERE singleton`+lock).
		Row().Scan(&policy.Mode, &policy.MaxDevicesPerUser, &teams)
	if err != nil {
		return policy, err
	}
	err = json.Unmarshal(teams, &policy.AutoApproveTeamIDs)
	return policy, err
}

func (r *Repository) GetEndpointOnboardingRequest(ctx context.Context, owner, id string, now time.Time) (domain.EndpointOnboardingRequest, error) {
	item, err := getEndpointOnboardingRequest(r.db.WithContext(ctx), owner, id, "")
	return endpointOnboardingStatusAt(item, now), err
}

func (r *Repository) ListEndpointOnboardingRequests(ctx context.Context, owner string, limit, offset int, now time.Time) ([]domain.EndpointOnboardingRequest, error) {
	query := `SELECT ` + endpointOnboardingColumns + ` FROM network_endpoint_onboarding_requests WHERE TRUE`
	query, args := addFilter(query, nil, "user_id", owner)
	return queryMany(ctx, r.db, query+` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`, append(args, limit, offset), func(row scanner) (domain.EndpointOnboardingRequest, error) {
		item, err := scanEndpointOnboardingRequest(row)
		return endpointOnboardingStatusAt(item, now), err
	})
}

func (r *Repository) CreateEndpointOnboardingRequest(ctx context.Context, input domain.EndpointOnboardingRequest, decide app.EndpointOnboardingDecision) (domain.EndpointOnboardingRequest, error) {
	item := input
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockEndpointRuntimeMutations(tx); err != nil {
			return err
		}
		if err := lockEndpointOnboardingAccount(tx, input.UserID); err != nil {
			return err
		}
		replay, exists, err := priorEndpointOnboardingRequest(tx, input)
		if exists || err != nil {
			item = replay
			return err
		}
		if err := prepareEndpointOnboardingDevice(tx, input); err != nil {
			return err
		}
		facts, err := endpointOnboardingFacts(ctx, tx, input, input.CreatedAt)
		if err != nil {
			return err
		}
		if err := decide(&item, facts); err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO network_endpoint_onboarding_requests (id, device_id, user_id, server_origin, runtime_id,
			status, expires_at, created_at, updated_at, session_id, binding_digest, idempotency_key, control_key_fingerprint, ingest_key_fingerprint, challenge_digest)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''))`,
			item.ID, item.DeviceID, item.UserID, item.ServerOrigin, item.RuntimeID, item.Status, item.ExpiresAt, item.CreatedAt,
			item.UpdatedAt, item.SessionID, item.BindingDigest, item.IdempotencyKey, item.ControlKeyFingerprint, item.IngestKeyFingerprint, item.ChallengeDigest).Error
	})
	return item, normalizeDatabaseError(err)
}

func (r *Repository) ChangeEndpointOnboardingRequest(ctx context.Context, owner, id, action string, now time.Time, change app.EndpointOnboardingDecision) (domain.EndpointOnboardingRequest, error) {
	item, err := getEndpointOnboardingRequest(r.db.WithContext(ctx), owner, id, "")
	if err != nil {
		return item, err
	}
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockEndpointRuntimeMutations(tx); err != nil {
			return err
		}
		if err := lockEndpointOnboardingAccount(tx, item.UserID); err != nil {
			return err
		}
		var err error
		item, err = getEndpointOnboardingRequest(tx, owner, id, " FOR UPDATE")
		if err != nil {
			return err
		}
		item = endpointOnboardingStatusAt(item, now)
		before := item
		var facts domain.EndpointOnboardingFacts
		if action == "approve" && item.Status == domain.OnboardingPending {
			facts, err = endpointOnboardingFacts(ctx, tx, item, now)
			if err != nil {
				return err
			}
		}
		if err := change(&item, facts); err != nil {
			return err
		}
		if item.Status == before.Status && item.Blocked == before.Blocked {
			return nil
		}
		if action == "revoke" || action == "remove" {
			if err := revokeEndpointRuntime(tx, before.RuntimeID, "endpoint_onboarding_"+action, now); err != nil {
				return err
			}
		}
		item.UpdatedAt = now
		result := tx.Exec(`UPDATE network_endpoint_onboarding_requests r SET status = ?, blocked = ?,
			expires_at = ?, updated_at = ? WHERE r.id = ? AND r.handoff_user_id IS NULL AND EXISTS (
				SELECT FROM network_access_devices d WHERE d.id = r.device_id AND d.owner_user_id = r.user_id
					AND d.tenant_id = 'default' AND d.workspace_id = 'default'
			)`, item.Status, item.Blocked, item.ExpiresAt, now, item.ID)
		if result.Error == nil && result.RowsAffected == 0 {
			return onboardingRepositoryError(apperrors.ErrConflict, "endpoint_onboarding_owner_changed", "The endpoint request no longer belongs to the registered owner.", "此终端申请已不属于当前设备所有者。")
		}
		return result.Error
	})
	return item, normalizeDatabaseError(err)
}

func getEndpointOnboardingRequest(tx *gorm.DB, owner, id, suffix string) (domain.EndpointOnboardingRequest, error) {
	query := `SELECT ` + endpointOnboardingColumns + ` FROM network_endpoint_onboarding_requests WHERE id = ?`
	query, args := addFilter(query, []any{id}, "user_id", owner)
	return scanOne(tx.Raw(query+suffix, args...).Row(), scanEndpointOnboardingRequest, "endpoint onboarding request")
}

func scanEndpointOnboardingRequest(row scanner) (domain.EndpointOnboardingRequest, error) {
	var item domain.EndpointOnboardingRequest
	err := row.Scan(&item.ID, &item.DeviceID, &item.UserID, &item.ServerOrigin, &item.RuntimeID, &item.Status, &item.Blocked,
		&item.ExpiresAt, &item.CreatedAt, &item.UpdatedAt, &item.SessionID, &item.BindingDigest, &item.IdempotencyKey,
		&item.ControlKeyFingerprint, &item.IngestKeyFingerprint, &item.ChallengeDigest)
	return item, err
}

func lockEndpointOnboardingAccount(tx *gorm.DB, userID string) error {
	return tx.Exec(`SELECT pg_advisory_xact_lock(hashtext('network-endpoint-onboarding-user'), hashtext(?))`, userID).Error
}

func priorEndpointOnboardingRequest(tx *gorm.DB, input domain.EndpointOnboardingRequest) (domain.EndpointOnboardingRequest, bool, error) {
	item, err := scanEndpointOnboardingRequest(tx.Raw(`SELECT `+endpointOnboardingColumns+` FROM network_endpoint_onboarding_requests
		WHERE user_id = ? AND idempotency_key = ?`, input.UserID, input.IdempotencyKey).Row())
	if errors.Is(err, sql.ErrNoRows) {
		return input, false, nil
	}
	if err != nil {
		return input, false, err
	}
	if item.BindingDigest != input.BindingDigest || item.SessionID != input.SessionID {
		return input, false, onboardingRepositoryError(apperrors.ErrConflict, "endpoint_onboarding_idempotency_conflict", "The onboarding retry does not match the original request.", "重试与原始入网申请不一致。")
	}
	return endpointOnboardingStatusAt(item, input.CreatedAt), true, nil
}

func prepareEndpointOnboardingDevice(tx *gorm.DB, input domain.EndpointOnboardingRequest) error {
	if err := expireEndpointOnboardingBinding(tx, input.DeviceID, input.CreatedAt); err != nil {
		return err
	}
	if err := verifyEndpointOnboardingDevice(tx, input); err != nil {
		return err
	}
	err := tx.Exec(`UPDATE network_endpoint_onboarding_requests SET status = 'expired', updated_at = ?
		WHERE device_id = ? AND status IN ('pending', 'approved', 'issued') AND expires_at <= ?`, input.CreatedAt, input.DeviceID, input.CreatedAt).Error
	if err != nil {
		return err
	}
	var blocked bool
	err = tx.Raw(`SELECT blocked FROM network_endpoint_onboarding_requests
		WHERE device_id = ? AND (status IN ('pending','approved','issued','enrolled') OR blocked)`, input.DeviceID).Row().Scan(&blocked)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil
	case err != nil:
		return err
	case blocked:
		return onboardingRepositoryError(apperrors.ErrAccessDenied, "endpoint_onboarding_device_blocked", "An administrator has blocked this endpoint.", "管理员已封禁此终端。")
	default:
		return onboardingRepositoryError(apperrors.ErrConflict, "endpoint_onboarding_device_in_use", "This device already has an active onboarding request.", "此终端已有生效的入网申请。")
	}
}

func expireEndpointOnboardingBinding(tx *gorm.DB, deviceID string, now time.Time) error {
	var runtimeID string
	err := tx.Raw(`UPDATE network_endpoint_onboarding_requests r SET status = 'expired', updated_at = ?
		WHERE r.device_id = ? AND r.status = 'enrolled' AND NOT EXISTS (
			SELECT FROM network_endpoint_credential_generations g WHERE g.runtime_id = r.runtime_id
			  AND g.status IN ('active','overlap')
			  AND public.soha_endpoint_generation_current(r.runtime_id, g.control_fingerprint, 'control', ?) IS NOT NULL
		) RETURNING runtime_id`, now, deviceID, now).Row().Scan(&runtimeID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return revokeEndpointRuntime(tx, runtimeID, "endpoint_onboarding_expired", now)
}

func verifyEndpointOnboardingDevice(tx *gorm.DB, input domain.EndpointOnboardingRequest) error {
	var status string
	err := tx.Raw(`SELECT status FROM network_access_devices WHERE id = ? AND owner_user_id = ?
		AND tenant_id = 'default' AND workspace_id = 'default' FOR UPDATE`, input.DeviceID, input.UserID).Row().Scan(&status)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && status != domain.DeviceStatusPending && status != domain.DeviceStatusActive) {
		return onboardingRepositoryError(apperrors.ErrAccessDenied, "endpoint_onboarding_device_ineligible", "A registered and eligible device owned by this user is required.", "需要当前用户拥有的合格登记设备。")
	}
	return err
}

func endpointOnboardingFacts(ctx context.Context, tx *gorm.DB, item domain.EndpointOnboardingRequest, now time.Time) (domain.EndpointOnboardingFacts, error) {
	var facts domain.EndpointOnboardingFacts
	if err := verifyEndpointOnboardingDevice(tx, item); err != nil {
		return facts, err
	}
	if err := verifyEndpointOnboardingSession(tx, item, now); err != nil {
		return facts, err
	}
	policy, err := readEndpointOnboardingPolicy(tx, " FOR SHARE")
	if err != nil {
		return facts, err
	}
	facts.Policy = policy
	subject, err := (&Repository{db: tx}).GetSubject(ctx, item.UserID)
	if err != nil {
		return facts, err
	}
	facts.Teams = subject.Teams
	err = tx.Raw(`SELECT count(*) FROM network_endpoint_onboarding_requests WHERE user_id = ?
		AND ((status = 'enrolled' AND EXISTS (
			SELECT FROM network_endpoint_credential_generations g
			WHERE g.runtime_id = network_endpoint_onboarding_requests.runtime_id AND g.status IN ('active','overlap')
			  AND public.soha_endpoint_generation_current(g.runtime_id, g.control_fingerprint, 'control', ?) IS NOT NULL
		)) OR (status IN ('approved','issued') AND expires_at > ?))`, item.UserID, now, now).Row().Scan(&facts.ReservedDevices)
	if err != nil {
		return facts, err
	}
	err = tx.Raw(`SELECT EXISTS (SELECT 1 FROM network_endpoint_onboarding_requests WHERE device_id = ? AND status = 'revoked'
		AND NOT EXISTS (SELECT 1 FROM network_endpoint_onboarding_requests newer WHERE newer.device_id = ? AND newer.status = 'enrolled'
			AND newer.created_at > network_endpoint_onboarding_requests.created_at))`, item.DeviceID, item.DeviceID).Row().Scan(&facts.RequiresApproval)
	return facts, err
}

func verifyEndpointOnboardingSession(tx *gorm.DB, item domain.EndpointOnboardingRequest, now time.Time) error {
	var status string
	err := tx.Raw(`SELECT s.status FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.id = ? AND s.user_id = ? AND s.status = 'active' AND u.status = 'active'
		  AND s.expires_at > (?::timestamptz AT TIME ZONE 'UTC') AND s.authz_version = u.authz_version
		FOR SHARE OF s, u`, item.SessionID, item.UserID, now).Row().Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return onboardingRepositoryError(apperrors.ErrAccessDenied, "endpoint_onboarding_session_expired", "The device owner must submit the request with a current user session.", "设备所有者必须使用当前有效的用户会话提交申请。")
	}
	return err
}

func endpointOnboardingStatusAt(item domain.EndpointOnboardingRequest, now time.Time) domain.EndpointOnboardingRequest {
	if (item.Status == domain.OnboardingPending || item.Status == domain.OnboardingApproved || item.Status == domain.OnboardingIssued) && !item.ExpiresAt.After(now) {
		item.Status = domain.OnboardingExpired
	}
	return item
}

func lockEndpointRuntimeMutations(tx *gorm.DB) error {
	return tx.Exec(`SELECT pg_advisory_xact_lock(hashtext('network-wireguard-mutations'))`).Error
}

func revokeEndpointRuntime(tx *gorm.DB, runtimeID, reason string, now time.Time) error {
	return tx.Exec(`SELECT public.soha_revoke_endpoint_runtime(?, ?, ?)`, runtimeID, now, reason).Error
}

func onboardingRepositoryError(kind error, code, en, zh string) error {
	return apperrors.NewBusiness(kind, code, en, zh)
}

func revokeEndpointDeviceBinding(tx *gorm.DB, deviceID string, now time.Time) error {
	var runtimeID string
	err := tx.Raw(`UPDATE network_endpoint_onboarding_requests
		SET status = 'revoked', blocked = true, updated_at = ?
		WHERE device_id = ? AND status IN ('pending','approved','issued','enrolled')
		RETURNING runtime_id`, now, deviceID).Row().Scan(&runtimeID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return revokeEndpointRuntime(tx, runtimeID, "endpoint_device_revoked", now)
}
