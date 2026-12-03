package backup

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	domainbackup "github.com/opensoha/soha/internal/domain/backup"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	defaultIntervalHours  = 24
	defaultRetentionCount = 7
)

func (s *Service) GetConfig(ctx context.Context, principal domainidentity.Principal) (domainbackup.Config, error) {
	if err := s.authorize(ctx, principal, PermissionView); err != nil {
		return domainbackup.Config{}, err
	}
	row, err := s.repository.GetSettings(ctx)
	if err != nil {
		if errors.Is(err, apperrors.ErrNotFound) {
			return defaultConfig(s.now()), nil
		}
		return domainbackup.Config{}, err
	}
	return configFromStored(row), nil
}

func (s *Service) UpdateConfig(ctx context.Context, principal domainidentity.Principal, input domainbackup.ConfigInput) (domainbackup.Config, error) {
	if err := s.authorize(ctx, principal, PermissionManage); err != nil {
		return domainbackup.Config{}, err
	}
	existing, err := s.loadSettingsOrDefault(ctx)
	if err != nil {
		return domainbackup.Config{}, err
	}
	row, err := s.applyConfigInput(existing, input)
	if err != nil {
		return domainbackup.Config{}, err
	}
	now := s.now()
	row.UpdatedBy = principal.UserID
	row.UpdatedAt = now
	row.LastError = ""
	if row.ScheduleEnabled && row.IntervalHours > 0 {
		next := now.Add(time.Duration(row.IntervalHours) * time.Hour)
		row.NextScheduledRunAt = &next
	} else {
		row.NextScheduledRunAt = nil
	}
	if err := validateConfig(row); err != nil {
		return domainbackup.Config{}, err
	}
	if err := s.repository.SaveSettings(ctx, row); err != nil {
		return domainbackup.Config{}, err
	}
	s.recordAudit(ctx, principal, "backup.config.update", "success", "default", "Updated control-plane backup configuration")
	return configFromStored(row), nil
}

func (s *Service) TestConfig(ctx context.Context, principal domainidentity.Principal, input domainbackup.ConfigTestInput) (domainbackup.ConnectionTestResult, error) {
	if err := s.authorize(ctx, principal, PermissionManage); err != nil {
		return domainbackup.ConnectionTestResult{}, err
	}
	existing, err := s.loadSettingsOrDefault(ctx)
	if err != nil {
		return domainbackup.ConnectionTestResult{}, err
	}
	credentials, err := s.resolveCredentials(existing)
	if err != nil {
		return domainbackup.ConnectionTestResult{}, err
	}
	passphrase, err := s.resolvePassphrase(existing)
	if err != nil {
		return domainbackup.ConnectionTestResult{}, err
	}
	cfg := domainbackup.ObjectStoreConfig{
		Endpoint:        firstNonEmpty(input.Endpoint, existing.Endpoint),
		Bucket:          firstNonEmpty(input.Bucket, existing.Bucket),
		Prefix:          firstNonEmpty(input.Prefix, existing.Prefix),
		Region:          firstNonEmpty(input.Region, existing.Region),
		ForcePathStyle:  existing.ForcePathStyle || input.ForcePathStyle,
		AccessKeyID:     firstNonEmpty(input.AccessKeyID, credentials.AccessKeyID),
		SecretAccessKey: firstNonEmpty(input.SecretAccessKey, credentials.SecretAccessKey),
	}
	if err := validateObjectStoreConfig(cfg); err != nil {
		return domainbackup.ConnectionTestResult{}, err
	}
	probe, err := s.objectStore.Probe(ctx, cfg)
	if err != nil {
		return domainbackup.ConnectionTestResult{}, err
	}
	return domainbackup.ConnectionTestResult{
		Reachable:        probe.Reachable,
		BucketAccessible: probe.BucketAccessible,
		WriteVerified:    probe.WriteVerified,
		EncryptionReady:  firstNonEmpty(input.EncryptionPassphrase, passphrase) != "",
		CheckedAt:        s.now(),
		Message:          probe.Message,
	}, nil
}

func (s *Service) loadSettingsOrDefault(ctx context.Context) (domainbackup.StoredConfig, error) {
	row, err := s.repository.GetSettings(ctx)
	if err == nil {
		return row, nil
	}
	if errors.Is(err, apperrors.ErrNotFound) {
		return domainbackup.StoredConfig{IntervalHours: defaultIntervalHours, RetentionCount: defaultRetentionCount}, nil
	}
	return domainbackup.StoredConfig{}, err
}

func (s *Service) applyConfigInput(existing domainbackup.StoredConfig, input domainbackup.ConfigInput) (domainbackup.StoredConfig, error) {
	row := existing
	row.Enabled = input.Enabled
	row.ScheduleEnabled = input.ScheduleEnabled
	row.IntervalHours = input.IntervalHours
	row.RetentionCount = input.RetentionCount
	row.Endpoint = strings.TrimSpace(input.Endpoint)
	row.Bucket = strings.TrimSpace(input.Bucket)
	row.Prefix = strings.Trim(strings.TrimSpace(input.Prefix), "/")
	row.Region = strings.TrimSpace(input.Region)
	row.ForcePathStyle = input.ForcePathStyle

	credentials, err := s.resolveCredentials(existing)
	if err != nil {
		return domainbackup.StoredConfig{}, err
	}
	if input.AccessKeyID != "" || input.SecretAccessKey != "" {
		merged := storedCredentials{
			AccessKeyID:     firstNonEmpty(input.AccessKeyID, credentials.AccessKeyID),
			SecretAccessKey: firstNonEmpty(input.SecretAccessKey, credentials.SecretAccessKey),
		}
		if merged.AccessKeyID == "" || merged.SecretAccessKey == "" {
			return domainbackup.StoredConfig{}, fmt.Errorf("%w: access key id and secret access key must be provided together", apperrors.ErrInvalidArgument)
		}
		sealed, err := s.sealCredentials(merged)
		if err != nil {
			return domainbackup.StoredConfig{}, err
		}
		row.EncryptedCredentials = sealed
		row.AccessKeyPreview = maskAccessKey(merged.AccessKeyID)
	}
	if input.EncryptionPassphrase != "" {
		sealed, err := s.sealSecret(input.EncryptionPassphrase)
		if err != nil {
			return domainbackup.StoredConfig{}, err
		}
		row.EncryptedPassphrase = sealed
		row.KeyFingerprint = keyFingerprint(input.EncryptionPassphrase)
	}
	return row, nil
}

func validateConfig(row domainbackup.StoredConfig) error {
	if row.IntervalHours <= 0 {
		return fmt.Errorf("%w: intervalHours must be at least 1", apperrors.ErrInvalidArgument)
	}
	if row.RetentionCount <= 0 {
		return fmt.Errorf("%w: retentionCount must be at least 1", apperrors.ErrInvalidArgument)
	}
	if !row.Enabled {
		return nil
	}
	if row.Endpoint == "" || row.Bucket == "" {
		return fmt.Errorf("%w: endpoint and bucket are required when backups are enabled", apperrors.ErrInvalidArgument)
	}
	if row.EncryptedCredentials == "" || row.EncryptedPassphrase == "" {
		return fmt.Errorf("%w: object storage credentials and an encryption passphrase are required when backups are enabled", apperrors.ErrInvalidArgument)
	}
	return nil
}

func validateObjectStoreConfig(cfg domainbackup.ObjectStoreConfig) error {
	if cfg.Endpoint == "" || cfg.Bucket == "" {
		return fmt.Errorf("%w: endpoint and bucket are required", apperrors.ErrInvalidArgument)
	}
	if cfg.AccessKeyID == "" || cfg.SecretAccessKey == "" {
		return fmt.Errorf("%w: object storage credentials are required", apperrors.ErrInvalidArgument)
	}
	return nil
}

func defaultConfig(now time.Time) domainbackup.Config {
	return domainbackup.Config{
		IntervalHours:       defaultIntervalHours,
		RetentionCount:      defaultRetentionCount,
		EncryptionAlgorithm: domainbackup.EncryptionAlgorithmAES256GCM,
		UpdatedAt:           now,
	}
}

func configFromStored(row domainbackup.StoredConfig) domainbackup.Config {
	return domainbackup.Config{
		Enabled:             row.Enabled,
		ScheduleEnabled:     row.ScheduleEnabled,
		IntervalHours:       row.IntervalHours,
		RetentionCount:      row.RetentionCount,
		Endpoint:            row.Endpoint,
		Bucket:              row.Bucket,
		Prefix:              row.Prefix,
		Region:              row.Region,
		ForcePathStyle:      row.ForcePathStyle,
		AccessKeyPreview:    row.AccessKeyPreview,
		HasCredentials:      row.EncryptedCredentials != "",
		HasEncryptionKey:    row.EncryptedPassphrase != "",
		EncryptionAlgorithm: domainbackup.EncryptionAlgorithmAES256GCM,
		KeyFingerprint:      row.KeyFingerprint,
		LastScheduledRunAt:  row.LastScheduledRunAt,
		NextScheduledRunAt:  row.NextScheduledRunAt,
		LastError:           row.LastError,
		UpdatedBy:           row.UpdatedBy,
		UpdatedAt:           row.UpdatedAt,
	}
}

func objectStoreConfigFrom(row domainbackup.StoredConfig, credentials storedCredentials) domainbackup.ObjectStoreConfig {
	return domainbackup.ObjectStoreConfig{
		Endpoint:        row.Endpoint,
		Bucket:          row.Bucket,
		Prefix:          row.Prefix,
		Region:          row.Region,
		ForcePathStyle:  row.ForcePathStyle,
		AccessKeyID:     credentials.AccessKeyID,
		SecretAccessKey: credentials.SecretAccessKey,
	}
}
