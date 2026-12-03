package networkruntime

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	app "github.com/opensoha/soha/internal/application/networkaccess"
	domain "github.com/opensoha/soha/internal/domain/networkruntime"
	"github.com/opensoha/soha/internal/platform/apperrors"
	accessrepo "github.com/opensoha/soha/internal/repository/networkaccess"
	"gorm.io/gorm"
)

type managedEndpointEnrollment struct {
	Status       string
	CredentialID string
	ExpiresAt    time.Time
}

func lockManagedEndpointEnrollment(tx *gorm.DB, consumption domain.EnrollmentConsumption) (managedEndpointEnrollment, error) {
	var state managedEndpointEnrollment
	if consumption.RuntimeKind != "endpoint" {
		return state, nil
	}
	var requestID string
	err := tx.Raw(`SELECT id::text, status FROM network_endpoint_onboarding_requests WHERE runtime_id = ? FOR UPDATE`,
		consumption.RuntimeID).Row().Scan(&requestID, &state.Status)
	if errors.Is(err, sql.ErrNoRows) && !consumption.ManagedEndpoint {
		return managedEndpointEnrollment{}, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return managedEndpointEnrollment{}, inactiveEndpointCredential()
	}
	if err != nil {
		return managedEndpointEnrollment{}, err
	}
	if !consumption.ManagedEndpoint || (state.Status != "issued" && state.Status != "enrolled") {
		return managedEndpointEnrollment{}, inactiveEndpointCredential()
	}
	// Only consumption creates a binding under the original onboarding policy
	// and session. An enrolled request can only read back the committed binding.
	if state.Status == "issued" {
		if err := accessrepo.VerifyEndpointEnrollmentEligibility(tx, requestID, consumption.ConsumedAt); err != nil {
			return managedEndpointEnrollment{}, err
		}
	}
	return matchManagedEndpointEnrollment(tx, consumption, state)
}

func matchManagedEndpointEnrollment(tx *gorm.DB, consumption domain.EnrollmentConsumption, state managedEndpointEnrollment) (managedEndpointEnrollment, error) {
	var tokenHash string
	err := tx.Raw(`SELECT e.challenge_hash, COALESCE(g.credential_id, ''), g.expires_at FROM network_endpoint_credential_generations AS g
		JOIN network_runtime_enrollments AS e ON e.id = g.enrollment_id AND e.runtime_id = g.runtime_id
		JOIN network_endpoint_onboarding_requests AS r ON r.runtime_id = g.runtime_id AND r.device_id = e.device_id
		JOIN network_access_devices AS d ON d.id = r.device_id AND d.owner_user_id = r.user_id
		JOIN users AS u ON u.id = r.user_id AND u.id::text = e.subject_id
		WHERE g.runtime_id = ? AND g.generation = 1 AND g.enrollment_id = ? AND e.challenge_id = ?
		  AND e.tenant_id = 'default' AND e.workspace_id = 'default' AND e.runtime_kind = 'endpoint' AND e.device_id = ?
		  AND d.tenant_id = 'default' AND d.workspace_id = 'default' AND d.status IN ('pending', 'active') AND u.status = 'active'
		  AND NOT r.blocked AND e.revoked_at IS NULL AND g.not_before <= ? AND g.expires_at > ?
		  AND g.control_fingerprint = ? AND g.control_key_fingerprint = ? AND g.control_serial = ? AND g.control_authority_key_id = ?
		  AND ((r.status = 'issued' AND g.status = 'issued' AND e.status = 'pending' AND e.expires_at > ?) OR
		       (r.status = 'enrolled' AND g.status = 'active' AND e.status = 'consumed' AND
		        public.soha_endpoint_generation_current(g.runtime_id, g.control_fingerprint, 'control', ?) = g.generation))
		FOR SHARE OF d, u`,
		consumption.RuntimeID, consumption.EnrollmentID, consumption.ChallengeID, consumption.DeviceID,
		consumption.ConsumedAt, consumption.ConsumedAt, consumption.CertificateFingerprint, consumption.PublicKeyFingerprint,
		consumption.CertificateSerial, consumption.CertificateAuthorityKeyID, consumption.ConsumedAt, consumption.ConsumedAt).
		Row().Scan(&tokenHash, &state.CredentialID, &state.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) || err == nil && subtle.ConstantTimeCompare([]byte(tokenHash), []byte(consumption.TokenHash)) != 1 {
		return managedEndpointEnrollment{}, inactiveEndpointCredential()
	}
	return state, err
}

func finishManagedEndpointEnrollment(tx *gorm.DB, row credentialRow, now time.Time) error {
	if err := tx.Exec(`UPDATE network_endpoint_credential_generations SET status = 'active', credential_id = ?
		WHERE runtime_id = ? AND generation = 1 AND status = 'issued'`, row.ID, row.RuntimeID).Error; err != nil {
		return err
	}
	return tx.Exec(`UPDATE network_endpoint_onboarding_requests SET status = 'enrolled', updated_at = ?
		WHERE runtime_id = ? AND status = 'issued'`, now, row.RuntimeID).Error
}

func managedEnrollmentReplay(tx *gorm.DB, state managedEndpointEnrollment, consumption domain.EnrollmentConsumption) (credentialRow, error) {
	var row credentialRow
	err := tx.Where("id = ? AND enrollment_id = ? AND status = 'active' AND COALESCE(wireguard_public_key, '') = ?",
		state.CredentialID, consumption.EnrollmentID, consumption.WireGuardPublicKey).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return credentialRow{}, inactiveEndpointCredential()
	}
	// The shared credential row can have a different cutoff during renewal.
	// Enroll returns the expiry of the originally enrolled generation.
	row.ExpiresAt = state.ExpiresAt
	return row, err
}

func (r *Repository) renewManagedEndpoint(ctx context.Context, tx *gorm.DB, runtime, fingerprint, key string, pair app.EndpointCSRPair, now time.Time, issue app.EndpointCertificateIssue) (app.EndpointCertificateBundle, error) {
	if _, err := currentEndpointGeneration(tx, runtime, fingerprint, now); err != nil {
		return app.EndpointCertificateBundle{}, err
	}
	prior, found, err := priorEndpointRenewal(tx, runtime, key, pair)
	if err != nil || found {
		return prior, err
	}
	current, err := endpointRenewalCandidate(tx, runtime, fingerprint, pair, now)
	if err != nil {
		return app.EndpointCertificateBundle{}, err
	}
	issued, err := issue(ctx, runtime, current.Generation+1, pair, now)
	if err != nil {
		return app.EndpointCertificateBundle{}, err
	}
	if !issued.Bundle.ExpiresAt.After(current.ExpiresAt) {
		return app.EndpointCertificateBundle{}, apperrors.NewBusiness(apperrors.ErrServiceUnavailable, "endpoint_credential_renewal_lifetime_not_extended",
			"The endpoint issuer cannot extend the credential lifetime. Ask your administrator to check the issuer CA expiry and configured credential lifetime.",
			"终端签发者无法延长凭据有效期，请联系管理员检查签发 CA 的到期时间和凭据有效期配置。")
	}
	overlap := minTime(now.Add(time.Hour), minTime(now.Add(issued.Bundle.ExpiresAt.Sub(issued.NotBefore)/6), issued.Bundle.ExpiresAt))
	issued.Bundle.OverlapExpiresAt = &overlap
	if err := accessrepo.InsertEndpointCredentialGeneration(tx, issued, "overlap", key, nil, current.CredentialID); err != nil {
		return app.EndpointCertificateBundle{}, err
	}
	// Both client certificates remain individually bounded by their own validity.
	// Keep the shared binding available long enough for the new pair to confirm.
	err = tx.Model(&credentialRow{}).Where("id = ? AND status = 'active'", current.CredentialID).
		Update("expires_at", overlap).Error
	return issued.Bundle, err
}

func (r *Repository) RenewManagedEndpoint(ctx context.Context, runtime, fingerprint, key string, pair app.EndpointCSRPair, now time.Time, issue app.EndpointCertificateIssue) (app.EndpointCertificateBundle, error) {
	var bundle app.EndpointCertificateBundle
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockWireGuardMutations(tx); err != nil {
			return err
		}
		if err := tx.Exec(`SELECT 1 FROM network_endpoint_onboarding_requests WHERE runtime_id = ? FOR UPDATE`, runtime).Error; err != nil {
			return err
		}
		var err error
		bundle, err = r.renewManagedEndpoint(ctx, tx, runtime, fingerprint, key, pair, now, issue)
		return err
	})
	return bundle, err
}

func currentEndpointGeneration(tx *gorm.DB, runtime, fingerprint string, now time.Time) (int, error) {
	var generation sql.NullInt64
	err := tx.Raw(`SELECT public.soha_endpoint_generation_current(?, ?, 'control', ?)`, runtime, fingerprint, now).Row().Scan(&generation)
	if err != nil {
		return 0, err
	}
	if !generation.Valid {
		return 0, inactiveEndpointCredential()
	}
	return int(generation.Int64), nil
}

func priorEndpointRenewal(tx *gorm.DB, runtime, key string, pair app.EndpointCSRPair) (app.EndpointCertificateBundle, bool, error) {
	var bundle app.EndpointCertificateBundle
	var status, control, ingest string
	var raw []byte
	err := tx.Raw(`SELECT status, control_key_fingerprint, ingest_key_fingerprint, bundle
		FROM network_endpoint_credential_generations WHERE runtime_id = ? AND request_key = ?`, runtime, key).
		Row().Scan(&status, &control, &ingest, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return bundle, false, nil
	}
	if err != nil {
		return bundle, false, err
	}
	if (status != "overlap" && status != "active") || control != pair.ControlFingerprint || ingest != pair.IngestFingerprint {
		return bundle, false, endpointRenewalConflict()
	}
	err = json.Unmarshal(raw, &bundle)
	return bundle, true, err
}

type endpointRenewalState struct {
	Generation   int
	CredentialID string
	NotBefore    time.Time
	ExpiresAt    time.Time
}

func endpointRenewalCandidate(tx *gorm.DB, runtime, fingerprint string, pair app.EndpointCSRPair, now time.Time) (endpointRenewalState, error) {
	var state endpointRenewalState
	err := tx.Raw(`SELECT g.generation, g.credential_id, g.not_before, g.expires_at FROM network_endpoint_credential_generations AS g
		WHERE g.runtime_id = ? AND g.status = 'active' AND g.control_fingerprint = ?
		  AND NOT EXISTS (SELECT FROM network_endpoint_credential_generations previous WHERE previous.runtime_id = g.runtime_id
		    AND (previous.status = 'overlap' OR previous.control_key_fingerprint IN (?, ?) OR previous.ingest_key_fingerprint IN (?, ?)))`,
		runtime, fingerprint, pair.ControlFingerprint, pair.IngestFingerprint, pair.ControlFingerprint, pair.IngestFingerprint).
		Row().Scan(&state.Generation, &state.CredentialID, &state.NotBefore, &state.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return state, endpointRenewalConflict()
	}
	if err != nil {
		return state, err
	}
	if state.ExpiresAt.Sub(now) > state.ExpiresAt.Sub(state.NotBefore)/3 {
		return state, apperrors.NewBusiness(apperrors.ErrConflict, "endpoint_credential_renewal_too_early", "The endpoint credential is not ready for renewal.", "终端证书尚未进入续期窗口。")
	}
	return state, nil
}

func (r *Repository) ConfirmManagedEndpoint(ctx context.Context, runtime, fingerprint string) error {
	var accepted bool
	err := r.db.WithContext(ctx).Raw(`SELECT public.soha_endpoint_generation_confirm(?, ?, 'control')`, runtime, fingerprint).Row().Scan(&accepted)
	if err == nil && !accepted {
		return inactiveEndpointCredential()
	}
	return err
}

func inactiveEndpointCredential() error {
	return apperrors.NewBusiness(apperrors.ErrUnauthorized, "runtime_credential_inactive", "The runtime credential is not active.", "运行时凭据未激活。")
}

func endpointRenewalConflict() error {
	return apperrors.NewBusiness(apperrors.ErrConflict, "endpoint_credential_renewal_conflict", "The endpoint credential renewal conflicts with an existing generation or uses an existing key.", "终端证书续期与现有证书代冲突或重复使用了现有密钥。")
}

func revokeManagedEndpointEnrollment(tx *gorm.DB, enrollmentID string, now time.Time) error {
	var runtimeID string
	err := tx.Raw(`UPDATE network_endpoint_onboarding_requests r
		SET status = 'revoked', blocked = true, updated_at = ?
		WHERE r.status = 'issued' AND r.runtime_id IN (
			SELECT g.runtime_id FROM network_endpoint_credential_generations g WHERE g.enrollment_id = ?
		) RETURNING r.runtime_id`, now, enrollmentID).Row().Scan(&runtimeID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return tx.Exec(`SELECT public.soha_revoke_endpoint_runtime(?, ?, 'endpoint_runtime_enrollment_revoked')`, runtimeID, now).Error
}
