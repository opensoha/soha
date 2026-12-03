package backup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	domainbackup "github.com/opensoha/soha/internal/domain/backup"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	defaultListLimit = 50
	maxListLimit     = 200
)

func (s *Service) ListBackups(ctx context.Context, principal domainidentity.Principal, limit int) ([]domainbackup.Record, error) {
	if err := s.authorize(ctx, principal, PermissionView); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = defaultListLimit
	}
	if limit > maxListLimit {
		limit = maxListLimit
	}
	return s.repository.ListRecords(ctx, limit)
}

func (s *Service) GetBackup(ctx context.Context, principal domainidentity.Principal, id string) (domainbackup.Record, error) {
	if err := s.authorize(ctx, principal, PermissionView); err != nil {
		return domainbackup.Record{}, err
	}
	return s.repository.GetRecord(ctx, strings.TrimSpace(id))
}

func (s *Service) CreateBackup(ctx context.Context, principal domainidentity.Principal, note string) (domainbackup.Record, error) {
	if err := s.authorize(ctx, principal, PermissionManage); err != nil {
		return domainbackup.Record{}, err
	}
	record, err := s.createBackupInternal(ctx, principal.UserID, domainbackup.TriggerManual, note)
	if err != nil {
		s.recordAudit(ctx, principal, "backup.create", "failure", "", "Control-plane backup creation failed")
		return domainbackup.Record{}, err
	}
	s.recordAudit(ctx, principal, "backup.create", "success", record.ID, "Created control-plane backup")
	return record, nil
}

func (s *Service) DeleteBackup(ctx context.Context, principal domainidentity.Principal, id string) error {
	if err := s.authorize(ctx, principal, PermissionManage); err != nil {
		return err
	}
	record, err := s.repository.GetRecord(ctx, strings.TrimSpace(id))
	if err != nil {
		return err
	}
	row, credentials, _, err := s.operationalSettings(ctx)
	if err != nil {
		return err
	}
	if record.ObjectKey != "" {
		if err := s.objectStore.Delete(ctx, objectStoreConfigFrom(row, credentials), record.ObjectKey); err != nil {
			return err
		}
	}
	if err := s.repository.DeleteRecord(ctx, record.ID); err != nil {
		return err
	}
	s.recordAudit(ctx, principal, "backup.delete", "success", record.ID, "Deleted control-plane backup")
	return nil
}

func (s *Service) createBackupInternal(ctx context.Context, createdBy string, trigger domainbackup.TriggerType, note string) (domainbackup.Record, error) {
	row, credentials, passphrase, err := s.operationalSettings(ctx)
	if err != nil {
		return domainbackup.Record{}, err
	}
	if !row.Enabled {
		return domainbackup.Record{}, fmt.Errorf("%w: control-plane backups are disabled", apperrors.ErrInvalidArgument)
	}
	cfg := objectStoreConfigFrom(row, credentials)
	if err := validateObjectStoreConfig(cfg); err != nil {
		return domainbackup.Record{}, err
	}
	snapshot, err := s.collectSnapshot(ctx, passphrase, row.KeyFingerprint)
	if err != nil {
		return domainbackup.Record{}, err
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return domainbackup.Record{}, fmt.Errorf("encode control-plane snapshot: %w", err)
	}
	compressed, err := gzipCompress(raw)
	if err != nil {
		return domainbackup.Record{}, err
	}
	envelope, err := sealEnvelope(passphrase, snapshot.Header.SchemaMigrationVersion, snapshot.Header.KeyFingerprint, compressed)
	if err != nil {
		return domainbackup.Record{}, err
	}
	sum := sha256.Sum256(envelope)
	now := s.now()
	record := domainbackup.Record{
		ID:                     s.newID(),
		TriggerType:            trigger,
		Status:                 domainbackup.StatusRunning,
		ObjectKey:              backupObjectKey(row.Prefix, ""),
		SizeBytes:              int64(len(envelope)),
		SHA256Digest:           hex.EncodeToString(sum[:]),
		EncryptionAlgorithm:    domainbackup.EncryptionAlgorithmAES256GCM,
		KeyFingerprint:         snapshot.Header.KeyFingerprint,
		SchemaMigrationVersion: snapshot.Header.SchemaMigrationVersion,
		TableCounts:            snapshot.TableCounts(),
		Note:                   strings.TrimSpace(note),
		CreatedBy:              strings.TrimSpace(createdBy),
		StartedAt:              now,
	}
	record.ObjectKey = backupObjectKey(row.Prefix, record.ID)
	if err := s.repository.CreateRecord(ctx, record); err != nil {
		return domainbackup.Record{}, err
	}
	if err := s.objectStore.Put(ctx, cfg, record.ObjectKey, envelope); err != nil {
		record.Status = domainbackup.StatusFailed
		record.ErrorMessage = "object storage upload failed"
		record.CompletedAt = &now
		_ = s.repository.UpdateRecord(ctx, record)
		return domainbackup.Record{}, err
	}
	record.Status = domainbackup.StatusSucceeded
	record.CompletedAt = &now
	if err := s.repository.UpdateRecord(ctx, record); err != nil {
		return domainbackup.Record{}, err
	}
	return record, nil
}

func (s *Service) collectSnapshot(ctx context.Context, passphrase string, fingerprint string) (domainbackup.Snapshot, error) {
	version, err := s.snapshots.SchemaMigrationVersion(ctx)
	if err != nil {
		return domainbackup.Snapshot{}, err
	}
	tables, err := s.snapshots.Snapshot(ctx)
	if err != nil {
		return domainbackup.Snapshot{}, err
	}
	if strings.TrimSpace(fingerprint) == "" {
		fingerprint = keyFingerprint(passphrase)
	}
	return domainbackup.Snapshot{
		Header: domainbackup.SnapshotHeader{
			Magic:                  domainbackup.SnapshotMagic,
			SchemaMigrationVersion: version,
			KeyFingerprint:         fingerprint,
			CreatedAt:              s.now(),
		},
		Tables: tables,
	}, nil
}

func (s *Service) operationalSettings(ctx context.Context) (domainbackup.StoredConfig, storedCredentials, string, error) {
	row, err := s.repository.GetSettings(ctx)
	if err != nil {
		return domainbackup.StoredConfig{}, storedCredentials{}, "", err
	}
	credentials, err := s.resolveCredentials(row)
	if err != nil {
		return domainbackup.StoredConfig{}, storedCredentials{}, "", err
	}
	passphrase, err := s.resolvePassphrase(row)
	if err != nil {
		return domainbackup.StoredConfig{}, storedCredentials{}, "", err
	}
	if passphrase == "" {
		return domainbackup.StoredConfig{}, storedCredentials{}, "", fmt.Errorf("%w: backup encryption passphrase is required", apperrors.ErrInvalidArgument)
	}
	return row, credentials, passphrase, nil
}

func backupObjectKey(prefix string, id string) string {
	normalized := strings.Trim(strings.TrimSpace(prefix), "/")
	name := strings.TrimSpace(id) + ".sohabkp"
	if normalized == "" {
		return name
	}
	return normalized + "/" + name
}
