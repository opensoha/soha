package networkaccess

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	app "github.com/opensoha/soha/internal/application/networkaccess"
	domain "github.com/opensoha/soha/internal/domain/networkaccess"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"gorm.io/gorm"
)

func (r *Repository) AuthorizeEndpointCertificate(ctx context.Context, id, userID, sessionID, origin, digest string, now, expiration time.Time) (domain.EndpointOnboardingRequest, time.Time, error) {
	var item domain.EndpointOnboardingRequest
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		item, err = getEndpointOnboardingRequest(tx, userID, id, " FOR UPDATE")
		if err != nil {
			return err
		}
		if item.SessionID != sessionID || item.ServerOrigin != origin || item.ChallengeDigest == "" {
			return endpointExchangeDenied()
		}
		if item.Status != domain.OnboardingApproved || item.Blocked || !item.ExpiresAt.After(now) {
			return endpointExchangeUnavailable()
		}
		if err := verifyEndpointCertificateEligibility(tx, item, now); err != nil {
			return err
		}
		expiration = minEndpointTime(expiration, item.ExpiresAt)
		return tx.Exec(`UPDATE network_endpoint_onboarding_requests
			SET authorization_digest = ?, authorization_expires_at = ? WHERE id = ?`, digest, expiration, id).Error
	})
	return item, expiration, normalizeDatabaseError(err)
}

func (r *Repository) ExchangeEndpointCertificate(ctx context.Context, id, origin, authDigest, challengeDigest, enrollmentDigest string, pair app.EndpointCSRPair, now time.Time, issue app.EndpointCertificateIssue) (domain.EndpointOnboardingRequest, app.EndpointCertificateBundle, error) {
	var item domain.EndpointOnboardingRequest
	var bundle app.EndpointCertificateBundle
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		item, err = getEndpointOnboardingRequest(tx, "", id, " FOR UPDATE")
		if errors.Is(err, apperrors.ErrNotFound) {
			return endpointExchangeDenied()
		}
		if err != nil {
			return err
		}
		expires, err := requireEndpointExchangeProof(tx, item, origin, authDigest, challengeDigest, pair, now)
		if err != nil {
			return err
		}
		if item.Status != domain.OnboardingApproved {
			bundle, err = readIssuedEndpointCertificate(tx, item, now)
			return err
		}
		bundle, err = issueEndpointCertificate(ctx, tx, item, pair, enrollmentDigest, now, expires, issue)
		if err == nil {
			item.Status = domain.OnboardingIssued
		}
		return err
	})
	return item, bundle, normalizeDatabaseError(err)
}

func requireEndpointExchangeProof(tx *gorm.DB, item domain.EndpointOnboardingRequest, origin, authDigest, challengeDigest string, pair app.EndpointCSRPair, now time.Time) (time.Time, error) {
	if item.ServerOrigin != origin || !constantEndpointProof(item.ChallengeDigest, challengeDigest) ||
		!constantEndpointProof(item.ControlKeyFingerprint, pair.ControlFingerprint) ||
		!constantEndpointProof(item.IngestKeyFingerprint, pair.IngestFingerprint) {
		return time.Time{}, endpointExchangeDenied()
	}
	var digest string
	var expires sql.NullTime
	err := tx.Raw(`SELECT COALESCE(authorization_digest, ''), authorization_expires_at
		FROM network_endpoint_onboarding_requests WHERE id = ?`, item.ID).Row().Scan(&digest, &expires)
	if err != nil {
		return time.Time{}, err
	}
	if !constantEndpointProof(digest, authDigest) || !expires.Valid {
		return time.Time{}, endpointExchangeDenied()
	}
	if !expires.Time.After(now) || item.Blocked || (item.Status != domain.OnboardingApproved && item.Status != domain.OnboardingIssued && item.Status != domain.OnboardingEnrolled) {
		return time.Time{}, endpointExchangeUnavailable()
	}
	return expires.Time, verifyEndpointCertificateEligibility(tx, item, now)
}

func VerifyEndpointEnrollmentEligibility(tx *gorm.DB, id string, now time.Time) error {
	item, err := getEndpointOnboardingRequest(tx, "", id, "")
	if err != nil {
		return err
	}
	return verifyEndpointCertificateEligibility(tx, item, now)
}

func verifyEndpointCertificateEligibility(tx *gorm.DB, item domain.EndpointOnboardingRequest, now time.Time) error {
	if err := verifyEndpointOnboardingDevice(tx, item); err != nil {
		return err
	}
	if err := verifyEndpointOnboardingSession(tx, item, now); err != nil {
		return err
	}
	policy, err := readEndpointOnboardingPolicy(tx, " FOR SHARE")
	if err != nil {
		return err
	}
	if policy.Mode == domain.OnboardingDisabled {
		return onboardingRepositoryError(apperrors.ErrAccessDenied, "endpoint_onboarding_disabled", "Endpoint onboarding is disabled.", "终端入网已关闭。")
	}
	return nil
}

func issueEndpointCertificate(ctx context.Context, tx *gorm.DB, item domain.EndpointOnboardingRequest, pair app.EndpointCSRPair, enrollmentDigest string, now, expires time.Time, issue app.EndpointCertificateIssue) (app.EndpointCertificateBundle, error) {
	material, err := issue(ctx, item.RuntimeID, 1, pair, now)
	if err != nil {
		return app.EndpointCertificateBundle{}, err
	}
	material.Bundle.EnrollmentID, material.Bundle.ChallengeID = uuid.NewString(), uuid.NewString()
	expires = minEndpointTime(expires, material.Bundle.ExpiresAt)
	err = tx.Exec(`INSERT INTO network_runtime_enrollments (id, challenge_id, challenge_hash, runtime_id, runtime_kind,
		device_id, subject_id, expires_at, created_by, created_at) VALUES (?, ?, ?, ?, 'endpoint', ?, ?, ?, ?, ?)`,
		material.Bundle.EnrollmentID, material.Bundle.ChallengeID, enrollmentDigest, item.RuntimeID, item.DeviceID, item.UserID, expires, item.UserID, now).Error
	if err != nil {
		return app.EndpointCertificateBundle{}, err
	}
	if err := InsertEndpointCredentialGeneration(tx, material, "issued", "initial", material.Bundle.EnrollmentID, nil); err != nil {
		return app.EndpointCertificateBundle{}, err
	}
	err = tx.Exec(`UPDATE network_endpoint_onboarding_requests SET status = 'issued', expires_at = ?, updated_at = ? WHERE id = ?`,
		expires, now, item.ID).Error
	return material.Bundle, err
}

func readIssuedEndpointCertificate(tx *gorm.DB, item domain.EndpointOnboardingRequest, now time.Time) (app.EndpointCertificateBundle, error) {
	var bundle app.EndpointCertificateBundle
	var raw []byte
	err := tx.Raw(`SELECT g.bundle FROM network_endpoint_credential_generations g
		JOIN network_runtime_enrollments e ON e.id = g.enrollment_id
		WHERE g.runtime_id = ? AND g.generation = 1 AND g.status IN ('issued', 'active')
		AND e.status IN ('pending', 'consumed') AND e.expires_at > ? AND g.expires_at > ?`, item.RuntimeID, now, now).Row().Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return bundle, endpointExchangeUnavailable()
	}
	if err != nil {
		return bundle, err
	}
	err = json.Unmarshal(raw, &bundle)
	return bundle, err
}

func InsertEndpointCredentialGeneration(tx *gorm.DB, material app.EndpointCredentialGeneration, status, key string, enrollmentID, credentialID any) error {
	raw, err := json.Marshal(material.Bundle)
	if err != nil {
		return err
	}
	return tx.Exec(`INSERT INTO network_endpoint_credential_generations
		(runtime_id, generation, status, request_key, enrollment_id, credential_id, control_fingerprint, ingest_fingerprint,
		 control_key_fingerprint, ingest_key_fingerprint, control_serial, ingest_serial,
		 control_authority_key_id, ingest_authority_key_id, not_before, expires_at, overlap_expires_at, bundle)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?::jsonb)`,
		material.Bundle.RuntimeID, material.Bundle.Generation, status, key, enrollmentID, credentialID,
		material.Control.Fingerprint, material.Ingest.Fingerprint, material.Control.PublicKeyFingerprint, material.Ingest.PublicKeyFingerprint,
		material.Control.Serial, material.Ingest.Serial, material.Control.AuthorityKeyID, material.Ingest.AuthorityKeyID,
		material.NotBefore, material.Bundle.ExpiresAt, material.Bundle.OverlapExpiresAt, string(raw)).Error
}

func endpointExchangeDenied() error {
	return onboardingRepositoryError(apperrors.ErrUnauthorized, "endpoint_onboarding_proof_invalid", "The endpoint authorization or its binding is invalid.", "终端授权或其绑定无效。")
}

func endpointExchangeUnavailable() error {
	return onboardingRepositoryError(apperrors.ErrConflict, "endpoint_onboarding_authorization_unavailable", "The endpoint request cannot be issued with this authorization.", "当前授权无法签发此终端申请。")
}

func constantEndpointProof(want, got string) bool {
	return subtle.ConstantTimeCompare([]byte(want), []byte(got)) == 1
}

func minEndpointTime(left, right time.Time) time.Time {
	if left.Before(right) {
		return left
	}
	return right
}
