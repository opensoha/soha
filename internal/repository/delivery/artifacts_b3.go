package delivery

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/dbtx"
	"gorm.io/gorm"
)

type deliveryRowScanner interface{ Scan(...any) error }

func bundlePersistenceFields(bundle domaindelivery.ReleaseBundle) (domaindelivery.ReleaseBundle, string, string, error) {
	metadata, err := json.Marshal(bundle.Metadata)
	if err != nil {
		return bundle, "", "", fmt.Errorf("marshal release bundle metadata: %w", err)
	}
	files, err := marshalJSONArray(bundle.PackageFiles)
	if err != nil {
		return bundle, "", "", fmt.Errorf("marshal release bundle package files: %w", err)
	}
	bundle.ArtifactKind = bundle.EffectiveArtifactKind()
	if bundle.SignatureStatus == "" {
		bundle.SignatureStatus = domaindelivery.SignatureStatusUnsigned
	}
	return bundle, string(metadata), files, nil
}

func scanReleaseBundle(row deliveryRowScanner) (domaindelivery.ReleaseBundle, error) {
	var item domaindelivery.ReleaseBundle
	var environmentID, artifactRef, artifactDigest sql.NullString
	var metadata, files []byte
	err := row.Scan(&item.ID, &item.ApplicationID, &environmentID, &item.Version, &item.SourceType,
		&item.Status, &artifactRef, &artifactDigest, &metadata, &item.CreatedAt, &item.UpdatedAt,
		&item.ArtifactKind, &item.ManifestDigest, &files, &item.SignatureStatus, &item.SignatureKeyID, &item.SignaturePayload)
	if err != nil {
		return item, deliveryScanError("scan release bundle", err)
	}
	item.ApplicationEnvironmentID, item.ArtifactRef, item.ArtifactDigest = environmentID.String, artifactRef.String, artifactDigest.String
	_ = json.Unmarshal(metadata, &item.Metadata)
	if item.Metadata == nil {
		item.Metadata = map[string]any{}
	}
	if err := json.Unmarshal(files, &item.PackageFiles); err != nil {
		return item, fmt.Errorf("decode release bundle package files: %w", err)
	}
	return item, nil
}

func (r *Repository) UpdateReleaseBundleSignature(ctx context.Context, bundle domaindelivery.ReleaseBundle) (domaindelivery.ReleaseBundle, error) {
	row := dbtx.DB(ctx, r.db).Raw(`UPDATE release_bundles
		SET signature_status = ?, signature_key_id = ?, signature_payload = ?, updated_at = clock_timestamp()
		WHERE id = ? AND status = 'ready' AND COALESCE(NULLIF(btrim(manifest_digest), ''), btrim(artifact_digest)) = ?
		RETURNING `+releaseBundleColumns,
		bundle.SignatureStatus, bundle.SignatureKeyID, bundle.SignaturePayload, bundle.ID, bundle.EffectiveManifestDigest()).Row()
	updated, err := scanReleaseBundle(row)
	if errors.Is(err, apperrors.ErrNotFound) {
		return updated, fmt.Errorf("%w: release bundle is no longer ready with the signed digest", apperrors.ErrConflict)
	}
	return updated, err
}

func (r *Repository) queryReleaseBundles(ctx context.Context, query string, args ...any) ([]domaindelivery.ReleaseBundle, error) {
	rows, err := dbtx.DB(ctx, r.db).Raw(query, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("query release bundles: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := []domaindelivery.ReleaseBundle{}
	for rows.Next() {
		item, err := scanReleaseBundle(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) ListReleaseBundlesByFileDigest(ctx context.Context, sha256Digest, applicationID string, limit int) ([]domaindelivery.ReleaseBundle, error) {
	digest, err := domaindelivery.NormalizeSHA256Digest(sha256Digest)
	if err != nil {
		return nil, err
	}
	files, err := marshalJSONArray([]map[string]string{{"sha256": digest}})
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 50
	}
	query := `SELECT ` + releaseBundleColumns + ` FROM release_bundles
		WHERE (manifest_digest = ? OR artifact_digest = ? OR package_files @> ?::jsonb)`
	args := []any{digest, digest, files}
	if applicationID = strings.TrimSpace(applicationID); applicationID != "" {
		query += " AND application_id = ?"
		args = append(args, applicationID)
	}
	return r.queryReleaseBundles(ctx, query+` ORDER BY created_at DESC, id DESC LIMIT ?`, append(args, limit)...)
}

func (r *Repository) ListDeliveryPlansByBundle(ctx context.Context, bundleID string) ([]domaindelivery.DeliveryPlan, error) {
	rows, err := dbtx.DB(ctx, r.db).Raw(`SELECT `+deliveryPlanColumns+` FROM delivery_plans
		WHERE release_bundle_id = ? ORDER BY created_at DESC, id DESC`, strings.TrimSpace(bundleID)).Rows()
	if err != nil {
		return nil, fmt.Errorf("query delivery plans by bundle: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := []domaindelivery.DeliveryPlan{}
	for rows.Next() {
		item, err := scanDeliveryPlanRow(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) GetExecutionArtifact(ctx context.Context, artifactID string) (domaindelivery.ExecutionArtifact, error) {
	item, err := scanExecutionArtifact(dbtx.DB(ctx, r.db).Raw(artifactSelectColumns+` WHERE id = ?`, strings.TrimSpace(artifactID)).Row())
	if errors.Is(err, sql.ErrNoRows) {
		return item, ErrNotFound
	}
	return item, err
}

const uploadTicketSelect = `SELECT ` + uploadTicketColumns + ` FROM delivery_artifact_upload_tickets`

func scanUploadTicket(row deliveryRowScanner) (domaindelivery.ArtifactUploadTicket, error) {
	var ticket domaindelivery.ArtifactUploadTicket
	var parts, metadata []byte
	err := row.Scan(&ticket.ID, &ticket.ExecutionTaskID, &ticket.ExecutionAttempt, &ticket.ReleaseBundleID,
		&ticket.ArtifactKind, &ticket.RelativePath, &ticket.ContentType, &ticket.MaxBytes, &ticket.TokenHash,
		&ticket.Status, &ticket.StorageKey, &ticket.SHA256, &ticket.SizeBytes, &ticket.ArtifactID,
		&ticket.ExpiresAt, &ticket.CompletedAt, &ticket.CreatedAt, &ticket.StorageIntegrationID,
		&ticket.UploadMode, &ticket.ExpectedPartCount, &parts, &metadata)
	if err != nil {
		return ticket, deliveryScanError("scan artifact upload ticket", err)
	}
	if err := json.Unmarshal(parts, &ticket.UploadedParts); err != nil {
		return ticket, fmt.Errorf("decode artifact upload parts: %w", err)
	}
	if err := json.Unmarshal(metadata, &ticket.FileMetadata); err != nil {
		return ticket, fmt.Errorf("decode artifact upload file metadata: %w", err)
	}
	return ticket, nil
}

func uploadTicketJSON(ticket domaindelivery.ArtifactUploadTicket) (string, string, error) {
	parts, err := marshalJSONArray(ticket.UploadedParts)
	if err != nil {
		return "", "", fmt.Errorf("marshal artifact upload parts: %w", err)
	}
	metadata, err := marshalStringMap(ticket.FileMetadata)
	if err != nil {
		return "", "", fmt.Errorf("marshal artifact upload file metadata: %w", err)
	}
	return parts, metadata, nil
}

func (r *Repository) ListUploadTicketsByTask(ctx context.Context, taskID string, attempt int) ([]domaindelivery.ArtifactUploadTicket, error) {
	rows, err := dbtx.DB(ctx, r.db).Raw(uploadTicketSelect+` WHERE execution_task_id = ? AND execution_attempt = ?
		ORDER BY created_at DESC, id DESC`, taskID, attempt).Rows()
	if err != nil {
		return nil, fmt.Errorf("list artifact upload tickets: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := []domaindelivery.ArtifactUploadTicket{}
	for rows.Next() {
		item, err := scanUploadTicket(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) RecordUploadTicketPart(ctx context.Context, ticketID string, part domaindelivery.ArtifactUploadPart) (domaindelivery.ArtifactUploadTicket, error) {
	var ticket domaindelivery.ArtifactUploadTicket
	record := func(ctx context.Context) error {
		tx := dbtx.DB(ctx, r.db)
		current, err := scanUploadTicket(tx.Raw(uploadTicketSelect+` WHERE id = ? FOR UPDATE`, ticketID).Row())
		if err != nil {
			return err
		}
		if err := appendUploadPart(&current, part); err != nil {
			return err
		}
		parts, err := marshalJSONArray(current.UploadedParts)
		if err != nil {
			return fmt.Errorf("marshal artifact upload parts: %w", err)
		}
		if err := tx.Exec(`UPDATE delivery_artifact_upload_tickets SET uploaded_parts = ?::jsonb WHERE id = ?`, parts, ticketID).Error; err != nil {
			return fmt.Errorf("record artifact upload part: %w", err)
		}
		ticket = current
		return nil
	}
	if _, ok := dbtx.Bound(ctx, r.db); ok {
		err := record(ctx)
		return ticket, err
	}
	err := dbtx.Within(ctx, r.db, record)
	return ticket, err
}

func appendUploadPart(ticket *domaindelivery.ArtifactUploadTicket, part domaindelivery.ArtifactUploadPart) error {
	if ticket.Status != domaindelivery.UploadTicketStatusIssued || ticket.UploadMode != domaindelivery.UploadModeChunked || !time.Now().Before(ticket.ExpiresAt) {
		return fmt.Errorf("%w: chunked artifact upload ticket is no longer issued", apperrors.ErrConflict)
	}
	if part.PartNumber < 1 || part.PartNumber > 1000 || (ticket.ExpectedPartCount > 0 && part.PartNumber > ticket.ExpectedPartCount) ||
		part.SizeBytes < 1 || part.SizeBytes > 64<<20 || part.StorageKey == "" || part.SHA256 == "" {
		return fmt.Errorf("%w: invalid artifact upload part", apperrors.ErrInvalidArgument)
	}
	remaining := ticket.MaxBytes
	for _, existing := range ticket.UploadedParts {
		if existing.PartNumber == part.PartNumber {
			return fmt.Errorf("%w: artifact upload part already exists", apperrors.ErrConflict)
		}
		remaining -= existing.SizeBytes
	}
	if part.SizeBytes > remaining {
		return fmt.Errorf("%w: artifact parts exceed ticket maxBytes", apperrors.ErrInvalidArgument)
	}
	ticket.UploadedParts = append(ticket.UploadedParts, part)
	slices.SortFunc(ticket.UploadedParts, func(a, b domaindelivery.ArtifactUploadPart) int {
		return a.PartNumber - b.PartNumber
	})
	return nil
}

const signingKeyColumns = `id, key_id, name, algorithm, public_key_pem, application_id, enabled, created_by, created_at, updated_at`

func scanSigningKey(row deliveryRowScanner) (domaindelivery.SigningKey, error) {
	var item domaindelivery.SigningKey
	err := row.Scan(&item.ID, &item.KeyID, &item.Name, &item.Algorithm, &item.PublicKeyPEM, &item.ApplicationID,
		&item.Enabled, &item.CreatedBy, &item.CreatedAt, &item.UpdatedAt)
	return item, deliveryScanError("scan delivery signing key", err)
}

func (r *Repository) ListSigningKeys(ctx context.Context, applicationID string) ([]domaindelivery.SigningKey, error) {
	query := `SELECT ` + signingKeyColumns + ` FROM delivery_signing_keys`
	var args []any
	if applicationID = strings.TrimSpace(applicationID); applicationID != "" {
		query += ` WHERE application_id IN ('', ?)`
		args = append(args, applicationID)
	}
	rows, err := dbtx.DB(ctx, r.db).Raw(query+` ORDER BY key_id`, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("list delivery signing keys: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := []domaindelivery.SigningKey{}
	for rows.Next() {
		item, err := scanSigningKey(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) GetSigningKeyByKeyID(ctx context.Context, keyID string) (domaindelivery.SigningKey, error) {
	return scanSigningKey(dbtx.DB(ctx, r.db).Raw(`SELECT `+signingKeyColumns+` FROM delivery_signing_keys WHERE key_id = ?`, strings.TrimSpace(keyID)).Row())
}

func (r *Repository) CreateSigningKey(ctx context.Context, item domaindelivery.SigningKey) (domaindelivery.SigningKey, error) {
	setIdentityPersistenceDefaults(&item.ID, &item.CreatedAt, &item.UpdatedAt)
	if item.Algorithm == "" {
		item.Algorithm = domaindelivery.SigningAlgorithmEd25519
	}
	result := dbtx.DB(ctx, r.db).Exec(`INSERT INTO delivery_signing_keys (`+signingKeyColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (key_id) DO NOTHING`, item.ID, item.KeyID, item.Name,
		item.Algorithm, item.PublicKeyPEM, item.ApplicationID, item.Enabled, item.CreatedBy, item.CreatedAt, item.UpdatedAt)
	if result.Error != nil {
		return domaindelivery.SigningKey{}, fmt.Errorf("create delivery signing key: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return domaindelivery.SigningKey{}, fmt.Errorf("%w: signing key ID already exists", apperrors.ErrConflict)
	}
	return item, nil
}

func (r *Repository) DeleteSigningKey(ctx context.Context, keyID string) error {
	return deliveryDeleteResult("delete delivery signing key", dbtx.DB(ctx, r.db).Exec(
		`DELETE FROM delivery_signing_keys WHERE key_id = ?`, strings.TrimSpace(keyID)))
}

const runnerIdentityColumns = `id, agent_id, display_name, trusted_labels, allow_secret_lease, allowed_secret_purposes,
	enabled, notes, created_by, updated_by, created_at, updated_at`

func scanRunnerIdentity(row deliveryRowScanner) (domaindelivery.RunnerIdentity, error) {
	var item domaindelivery.RunnerIdentity
	var labels, purposes []byte
	err := row.Scan(&item.ID, &item.AgentID, &item.DisplayName, &labels, &item.AllowSecretLease, &purposes,
		&item.Enabled, &item.Notes, &item.CreatedBy, &item.UpdatedBy, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		return item, deliveryScanError("scan delivery runner identity", err)
	}
	if err := json.Unmarshal(labels, &item.TrustedLabels); err != nil {
		return item, fmt.Errorf("decode trusted runner labels: %w", err)
	}
	if err := json.Unmarshal(purposes, &item.AllowedSecretPurposes); err != nil {
		return item, fmt.Errorf("decode runner secret purposes: %w", err)
	}
	return item, nil
}

func (r *Repository) ListRunnerIdentities(ctx context.Context) ([]domaindelivery.RunnerIdentity, error) {
	rows, err := dbtx.DB(ctx, r.db).Raw(`SELECT ` + runnerIdentityColumns + ` FROM delivery_runner_identities ORDER BY agent_id`).Rows()
	if err != nil {
		return nil, fmt.Errorf("list delivery runner identities: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := []domaindelivery.RunnerIdentity{}
	for rows.Next() {
		item, err := scanRunnerIdentity(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) GetRunnerIdentityByAgentID(ctx context.Context, agentID string) (domaindelivery.RunnerIdentity, error) {
	return scanRunnerIdentity(dbtx.DB(ctx, r.db).Raw(`SELECT `+runnerIdentityColumns+` FROM delivery_runner_identities WHERE agent_id = ?`, strings.TrimSpace(agentID)).Row())
}

func (r *Repository) UpsertRunnerIdentity(ctx context.Context, item domaindelivery.RunnerIdentity) (domaindelivery.RunnerIdentity, error) {
	setIdentityPersistenceDefaults(&item.ID, &item.CreatedAt, &item.UpdatedAt)
	labels, err := marshalStringMap(item.TrustedLabels)
	if err != nil {
		return item, fmt.Errorf("marshal trusted runner labels: %w", err)
	}
	purposes, err := marshalJSONArray(item.AllowedSecretPurposes)
	if err != nil {
		return item, fmt.Errorf("marshal runner secret purposes: %w", err)
	}
	return scanRunnerIdentity(dbtx.DB(ctx, r.db).Raw(`INSERT INTO delivery_runner_identities (`+runnerIdentityColumns+`)
		VALUES (?, ?, ?, ?::jsonb, ?, ?::jsonb, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (agent_id) DO UPDATE SET display_name = EXCLUDED.display_name, trusted_labels = EXCLUDED.trusted_labels,
			allow_secret_lease = EXCLUDED.allow_secret_lease, allowed_secret_purposes = EXCLUDED.allowed_secret_purposes,
			enabled = EXCLUDED.enabled, notes = EXCLUDED.notes, updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at
		RETURNING `+runnerIdentityColumns, item.ID, item.AgentID, item.DisplayName, labels, item.AllowSecretLease, purposes, item.Enabled,
		item.Notes, item.CreatedBy, item.UpdatedBy, item.CreatedAt, item.UpdatedAt).Row())
}

func (r *Repository) DeleteRunnerIdentity(ctx context.Context, agentID string) error {
	return deliveryDeleteResult("delete delivery runner identity", dbtx.DB(ctx, r.db).Exec(
		`DELETE FROM delivery_runner_identities WHERE agent_id = ?`, strings.TrimSpace(agentID)))
}

func marshalJSONArray[T any](items []T) (string, error) {
	if len(items) == 0 {
		return "[]", nil
	}
	encoded, err := json.Marshal(items)
	return string(encoded), err
}

func marshalStringMap(items map[string]string) (string, error) {
	if len(items) == 0 {
		return "{}", nil
	}
	encoded, err := json.Marshal(items)
	return string(encoded), err
}

func deliveryScanError(operation string, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("%s: %w", operation, err)
	}
	return nil
}

func deliveryDeleteResult(operation string, result *gorm.DB) error {
	if result.Error != nil {
		return fmt.Errorf("%s: %w", operation, result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func setIdentityPersistenceDefaults(id *string, createdAt, updatedAt *time.Time) {
	now := time.Now().UTC()
	if *id == "" {
		*id = uuid.NewString()
	}
	if createdAt.IsZero() {
		*createdAt = now
	}
	if updatedAt.IsZero() {
		*updatedAt = now
	}
}
