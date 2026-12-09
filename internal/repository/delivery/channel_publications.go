package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/dbtx"
)

const channelPublicationColumns = `id, application_id, application_environment_id, service_id, target_id,
	release_bundle_id, delivery_plan_id, execution_task_id, channel_kind, channel_key, channel_name, version,
	manifest_digest, selected_file_digests, execution_status, target_effective_status, verification_status,
	external_reference_id, external_url, download_url, preview_url, probe_url, ack_token_hash, ack_secret_ref,
	last_probe_at, published_at, withdrawn_at, error_message, metadata, created_by, created_at, updated_at`

const selectChannelPublications = `SELECT ` + channelPublicationColumns + ` FROM public.delivery_channel_publications`

func (r *Repository) CreateChannelPublication(ctx context.Context, pub domaindelivery.ChannelPublication) (domaindelivery.ChannelPublication, error) {
	files, metadata, err := channelPublicationJSON(pub)
	if err != nil {
		return domaindelivery.ChannelPublication{}, err
	}
	row := dbtx.DB(ctx, r.db).Raw(`INSERT INTO public.delivery_channel_publications (`+channelPublicationColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?::jsonb, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?::jsonb, ?, ?, ?)
		RETURNING `+channelPublicationColumns,
		pub.ID, pub.ApplicationID, pub.ApplicationEnvironmentID, pub.ServiceID, pub.TargetID,
		pub.ReleaseBundleID, pub.DeliveryPlanID, pub.ExecutionTaskID, pub.ChannelKind, pub.ChannelKey, pub.ChannelName, pub.Version,
		pub.ManifestDigest, files, pub.ExecutionStatus, pub.TargetEffectiveStatus, pub.VerificationStatus,
		pub.ExternalReferenceID, pub.ExternalURL, pub.DownloadURL, pub.PreviewURL, pub.ProbeURL, pub.AckTokenHash, pub.AckSecretRef,
		nullableTime(pub.LastProbeAt), nullableTime(pub.PublishedAt), nullableTime(pub.WithdrawnAt), pub.ErrorMessage, metadata,
		pub.CreatedBy, pub.CreatedAt, pub.UpdatedAt).Row()
	return scanChannelPublication(row)
}

func (r *Repository) GetChannelPublication(ctx context.Context, id string) (domaindelivery.ChannelPublication, error) {
	return scanChannelPublication(dbtx.DB(ctx, r.db).Raw(selectChannelPublications+` WHERE id = ?`, strings.TrimSpace(id)).Row())
}

func (r *Repository) UpdateChannelPublication(ctx context.Context, pub domaindelivery.ChannelPublication) (domaindelivery.ChannelPublication, error) {
	files, metadata, err := channelPublicationJSON(pub)
	if err != nil {
		return domaindelivery.ChannelPublication{}, err
	}
	// Compare the row version so callbacks, probes, and withdrawals cannot overwrite each other.
	row := dbtx.DB(ctx, r.db).Raw(`UPDATE public.delivery_channel_publications SET
		selected_file_digests = ?::jsonb, execution_status = ?, target_effective_status = ?, verification_status = ?,
		external_reference_id = ?, external_url = ?, download_url = ?, preview_url = ?, probe_url = ?,
		ack_token_hash = ?, ack_secret_ref = ?, last_probe_at = ?, published_at = ?, withdrawn_at = ?,
		error_message = ?, metadata = ?::jsonb, updated_at = GREATEST(clock_timestamp(), updated_at + interval '1 microsecond')
		WHERE id = ? AND updated_at = ? RETURNING `+channelPublicationColumns,
		files, pub.ExecutionStatus, pub.TargetEffectiveStatus, pub.VerificationStatus,
		pub.ExternalReferenceID, pub.ExternalURL, pub.DownloadURL, pub.PreviewURL, pub.ProbeURL,
		pub.AckTokenHash, pub.AckSecretRef, nullableTime(pub.LastProbeAt), nullableTime(pub.PublishedAt),
		nullableTime(pub.WithdrawnAt), pub.ErrorMessage, metadata, pub.ID, pub.UpdatedAt).Row()
	updated, err := scanChannelPublication(row)
	if errors.Is(err, apperrors.ErrNotFound) {
		if _, err := r.GetChannelPublication(ctx, pub.ID); err != nil {
			return domaindelivery.ChannelPublication{}, err
		}
		return domaindelivery.ChannelPublication{}, fmt.Errorf("%w: channel publication changed", apperrors.ErrConflict)
	}
	return updated, err
}

func (r *Repository) ListChannelPublications(ctx context.Context, filter domaindelivery.ChannelPublicationFilter) ([]domaindelivery.ChannelPublication, error) {
	fields := []struct{ predicate, value string }{
		{"application_id = ?", filter.ApplicationID},
		{"application_environment_id = ?", filter.ApplicationEnvironmentID},
		{"service_id = ?", filter.ServiceID},
		{"target_id = ?", filter.TargetID},
		{"release_bundle_id = ?", filter.ReleaseBundleID},
		{"channel_kind = ?", filter.ChannelKind},
		{"channel_key = ?", filter.ChannelKey},
		{"target_effective_status = ?", filter.TargetEffectiveStatus},
	}
	query := selectChannelPublications
	clauses := make([]string, 0, len(fields))
	args := make([]any, 0, len(fields)+2)
	for _, field := range fields {
		if value := strings.TrimSpace(field.value); value != "" {
			clauses = append(clauses, field.predicate)
			args = append(args, value)
		}
	}
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	return r.queryChannelPublications(ctx, query+` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`,
		append(args, channelPublicationLimit(filter.Limit), max(filter.Offset, 0))...)
}

func (r *Repository) ListChannelPublicationsByFileDigest(ctx context.Context, sha256Digest, applicationID string, limit int) ([]domaindelivery.ChannelPublication, error) {
	digest, err := domaindelivery.NormalizeSHA256Digest(sha256Digest)
	if err != nil {
		return nil, err
	}
	files, err := marshalJSONArray([]map[string]string{{"sha256": digest}})
	if err != nil {
		return nil, fmt.Errorf("encode digest filter: %w", err)
	}
	query := selectChannelPublications + ` WHERE (manifest_digest = ? OR selected_file_digests @> ?::jsonb)`
	args := []any{digest, files}
	if applicationID = strings.TrimSpace(applicationID); applicationID != "" {
		query += " AND application_id = ?"
		args = append(args, applicationID)
	}
	return r.queryChannelPublications(ctx, query+` ORDER BY created_at DESC, id DESC LIMIT ?`, append(args, channelPublicationLimit(limit))...)
}

func channelPublicationLimit(limit int) int {
	if limit <= 0 {
		return 50
	}
	return min(limit, 200)
}

func (r *Repository) queryChannelPublications(ctx context.Context, query string, args ...any) ([]domaindelivery.ChannelPublication, error) {
	rows, err := dbtx.DB(ctx, r.db).Raw(query, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("query channel publications: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := []domaindelivery.ChannelPublication{}
	for rows.Next() {
		item, err := scanChannelPublication(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func channelPublicationJSON(pub domaindelivery.ChannelPublication) (string, string, error) {
	files, err := marshalJSONArray(pub.SelectedFileDigests)
	if err != nil {
		return "", "", fmt.Errorf("encode publication files: %w", err)
	}
	if len(pub.Metadata) == 0 {
		return files, "{}", nil
	}
	metadata, err := json.Marshal(pub.Metadata)
	if err != nil {
		return "", "", fmt.Errorf("encode publication metadata: %w", err)
	}
	return files, string(metadata), nil
}

func scanChannelPublication(row deliveryRowScanner) (domaindelivery.ChannelPublication, error) {
	var pub domaindelivery.ChannelPublication
	var files, metadata []byte
	err := row.Scan(&pub.ID, &pub.ApplicationID, &pub.ApplicationEnvironmentID, &pub.ServiceID, &pub.TargetID,
		&pub.ReleaseBundleID, &pub.DeliveryPlanID, &pub.ExecutionTaskID, &pub.ChannelKind, &pub.ChannelKey, &pub.ChannelName,
		&pub.Version, &pub.ManifestDigest, &files, &pub.ExecutionStatus, &pub.TargetEffectiveStatus, &pub.VerificationStatus,
		&pub.ExternalReferenceID, &pub.ExternalURL, &pub.DownloadURL, &pub.PreviewURL, &pub.ProbeURL, &pub.AckTokenHash, &pub.AckSecretRef,
		&pub.LastProbeAt, &pub.PublishedAt, &pub.WithdrawnAt, &pub.ErrorMessage, &metadata, &pub.CreatedBy, &pub.CreatedAt, &pub.UpdatedAt)
	if err != nil {
		return domaindelivery.ChannelPublication{}, deliveryScanError("scan channel publication", err)
	}
	if err := json.Unmarshal(files, &pub.SelectedFileDigests); err != nil {
		return domaindelivery.ChannelPublication{}, fmt.Errorf("decode publication files: %w", err)
	}
	if err := json.Unmarshal(metadata, &pub.Metadata); err != nil {
		return domaindelivery.ChannelPublication{}, fmt.Errorf("decode publication metadata: %w", err)
	}
	return pub, nil
}
