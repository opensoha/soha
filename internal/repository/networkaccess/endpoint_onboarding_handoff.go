package networkaccess

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	app "github.com/opensoha/soha/internal/application/networkaccess"
	domain "github.com/opensoha/soha/internal/domain/networkaccess"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"gorm.io/gorm"
)

func (r *Repository) HandoffEndpointOnboardingDevice(ctx context.Context, input app.EndpointOnboardingHandoff) (domain.EndpointOnboardingRequest, error) {
	var prior domain.EndpointOnboardingRequest
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockEndpointRuntimeMutations(tx); err != nil {
			return err
		}
		item, err := getEndpointOnboardingRequest(tx, "", input.RequestID, " FOR UPDATE")
		if errors.Is(err, apperrors.ErrNotFound) {
			return endpointHandoffDenied()
		}
		if err != nil {
			return err
		}
		if !constantEndpointProof(item.ChallengeDigest, input.ChallengeDigest) || item.DeviceID != input.DeviceID ||
			item.ServerOrigin != input.ServerOrigin || item.UserID == input.UserID || strings.HasPrefix(item.DeviceID, "nas-station:") {
			return endpointHandoffDenied()
		}
		prior = item
		return handoffEndpointOnboardingDevice(tx, prior, input)
	})
	return prior, normalizeDatabaseError(err)
}

func handoffEndpointOnboardingDevice(tx *gorm.DB, prior domain.EndpointOnboardingRequest, input app.EndpointOnboardingHandoff) error {
	if prior.Blocked || (prior.Status != domain.OnboardingRemoved && prior.Status != domain.OnboardingRevoked) {
		return endpointHandoffUnavailable()
	}
	var owner, status string
	err := tx.Raw(`SELECT owner_user_id::text, status FROM network_access_devices
		WHERE id = ? AND tenant_id = 'default' AND workspace_id = 'default' FOR UPDATE`, prior.DeviceID).Row().Scan(&owner, &status)
	if errors.Is(err, sql.ErrNoRows) || status == domain.DeviceStatusRevoked {
		return endpointHandoffUnavailable()
	}
	if err != nil {
		return err
	}
	if err := verifyEndpointOnboardingSession(tx, domain.EndpointOnboardingRequest{UserID: input.UserID, SessionID: input.SessionID}, input.Now); err != nil {
		return err
	}
	var destination sql.NullString
	if err := tx.Raw(`SELECT handoff_user_id::text FROM network_endpoint_onboarding_requests WHERE id = ?`, prior.ID).Row().Scan(&destination); err != nil {
		return err
	}
	if destination.Valid && destination.String == input.UserID && owner == input.UserID {
		return nil
	}
	if destination.Valid || owner != prior.UserID {
		return endpointHandoffUnavailable()
	}
	if err := checkEndpointHandoffAvailable(tx, prior, input); err != nil {
		return err
	}
	if err := mutationError(tx.Exec(`UPDATE network_access_devices SET owner_user_id = ?, updated_at = ?,
		status = CASE WHEN status = 'active' THEN 'pending' ELSE status END,
		posture_status = CASE WHEN posture_status = 'compliant' THEN 'unknown' ELSE posture_status END
		WHERE id = ? AND owner_user_id = ?`, input.UserID, input.Now, prior.DeviceID, prior.UserID), "endpoint device"); err != nil {
		return err
	}
	return mutationError(tx.Exec(`UPDATE network_endpoint_onboarding_requests SET handoff_user_id = ?
		WHERE id = ? AND handoff_user_id IS NULL`, input.UserID, prior.ID), "endpoint onboarding request")
}

func checkEndpointHandoffAvailable(tx *gorm.DB, prior domain.EndpointOnboardingRequest, input app.EndpointOnboardingHandoff) error {
	var unavailable bool
	err := tx.Raw(`SELECT EXISTS (
		SELECT FROM network_endpoint_onboarding_requests r WHERE r.device_id = ? AND r.id <> ?
			AND ((r.created_at, r.id) > (?, ?::uuid) OR r.status IN ('pending','approved','issued','enrolled') OR r.blocked)
	) OR EXISTS (
		SELECT FROM network_endpoint_credential_generations g
		JOIN network_endpoint_onboarding_requests r USING (runtime_id)
		WHERE r.device_id = ? AND g.status IN ('issued','active','overlap') AND g.expires_at > ?
	) OR EXISTS (
		SELECT FROM network_runtime_enrollments e WHERE e.device_id = ? AND e.tenant_id = 'default'
			AND e.workspace_id = 'default' AND e.runtime_kind = 'endpoint' AND e.status = 'pending' AND e.expires_at > ?
	) OR EXISTS (
		SELECT FROM network_runtime_credentials c WHERE c.device_id = ? AND c.tenant_id = 'default'
			AND c.workspace_id = 'default' AND c.runtime_kind = 'endpoint' AND c.status = 'active' AND c.expires_at > ?
	) OR EXISTS (
		SELECT FROM network_eap_credentials c WHERE c.device_id = ? AND c.tenant_id = 'default'
			AND c.workspace_id = 'default' AND c.status IN ('pending','active') AND c.expires_at > ?
	)`, prior.DeviceID, prior.ID, prior.CreatedAt, prior.ID, prior.DeviceID, input.Now,
		prior.DeviceID, input.Now, prior.DeviceID, input.Now, prior.DeviceID, input.Now).Row().Scan(&unavailable)
	if err != nil {
		return err
	}
	if unavailable {
		return endpointHandoffUnavailable()
	}
	return nil
}

func endpointHandoffDenied() error {
	return onboardingRepositoryError(apperrors.ErrAccessDenied, "endpoint_onboarding_handoff_denied", "The endpoint handoff proof or its binding is invalid.", "终端交接证明或其绑定无效。")
}

func endpointHandoffUnavailable() error {
	return onboardingRepositoryError(apperrors.ErrConflict, "endpoint_onboarding_handoff_unavailable", "The endpoint must be released before it can transfer to this account.", "终端须先解除原有绑定，才能交接给此账号。")
}
