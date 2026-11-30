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

func (s *Service) RestoreBackup(ctx context.Context, principal domainidentity.Principal, id string, input domainbackup.RestoreInput) (domainbackup.RestoreResult, error) {
	if err := s.authorize(ctx, principal, PermissionManage); err != nil {
		return domainbackup.RestoreResult{}, err
	}
	backupID := strings.TrimSpace(id)
	if backupID == "" {
		return domainbackup.RestoreResult{}, fmt.Errorf("%w: backup id is required", apperrors.ErrInvalidArgument)
	}
	if strings.TrimSpace(input.ConfirmBackupID) != backupID {
		return domainbackup.RestoreResult{}, fmt.Errorf("%w: confirmation id must match the backup id", apperrors.ErrInvalidArgument)
	}
	record, err := s.repository.GetRecord(ctx, backupID)
	if err != nil {
		return domainbackup.RestoreResult{}, err
	}
	snapshot, err := s.loadVerifiedSnapshot(ctx, record)
	if err != nil {
		s.recordAudit(ctx, principal, "backup.restore", "failure", backupID, "Control-plane restore verification failed")
		return domainbackup.RestoreResult{}, err
	}
	result := domainbackup.RestoreResult{
		BackupID:               record.ID,
		DryRun:                 input.DryRun,
		VerifiedIntegrity:      true,
		SchemaMigrationVersion: snapshot.Header.SchemaMigrationVersion,
		RestoredTables:         snapshot.TableNames(),
		CompletedAt:            s.now(),
	}
	if input.DryRun {
		result.Message = fmt.Sprintf("backup integrity verified (%s; %d rows total); no changes applied", snapshotTableCounts(snapshot), snapshotRowCount(snapshot))
		s.recordAudit(ctx, principal, "backup.restore", "success", backupID, "Verified control-plane backup without restoring")
		return result, nil
	}
	row, err := s.repository.GetSettings(ctx)
	if err != nil {
		return domainbackup.RestoreResult{}, err
	}
	if row.Enabled {
		pre, preErr := s.createBackupInternal(ctx, principal.UserID, domainbackup.TriggerPreRestore, "pre-restore snapshot before "+backupID)
		if preErr != nil {
			s.recordAudit(ctx, principal, "backup.restore", "failure", backupID, "Control-plane pre-restore backup failed")
			return domainbackup.RestoreResult{}, preErr
		}
		result.PreRestoreBackupID = pre.ID
	}
	restored, err := s.snapshots.Restore(ctx, snapshot)
	if err != nil {
		s.recordAudit(ctx, principal, "backup.restore", "failure", backupID, "Control-plane restore failed")
		return domainbackup.RestoreResult{}, err
	}
	result.RestoredTables = restored
	result.Message = "control-plane restore completed"
	now := s.now()
	record.Status = domainbackup.StatusRestored
	record.RestoredAt = &now
	record.CompletedAt = &now
	if err := s.repository.UpdateRecord(ctx, record); err != nil {
		s.recordAudit(ctx, principal, "backup.restore", "failure", backupID, "Control-plane restore record update failed")
		return domainbackup.RestoreResult{}, err
	}
	result.CompletedAt = now
	s.recordAudit(ctx, principal, "backup.restore", "success", backupID, "Restored control-plane snapshot")
	return result, nil
}

func (s *Service) loadVerifiedSnapshot(ctx context.Context, record domainbackup.Record) (domainbackup.Snapshot, error) {
	row, credentials, passphrase, err := s.operationalSettings(ctx)
	if err != nil {
		return domainbackup.Snapshot{}, err
	}
	cfg := objectStoreConfigFrom(row, credentials)
	if err := validateObjectStoreConfig(cfg); err != nil {
		return domainbackup.Snapshot{}, err
	}
	data, err := s.objectStore.Get(ctx, cfg, record.ObjectKey)
	if err != nil {
		return domainbackup.Snapshot{}, err
	}
	sum := sha256.Sum256(data)
	if digest := hex.EncodeToString(sum[:]); !strings.EqualFold(digest, record.SHA256Digest) {
		return domainbackup.Snapshot{}, fmt.Errorf("%w: backup object checksum does not match the stored digest", apperrors.ErrInvalidArgument)
	}
	header, plaintext, err := openEnvelope(passphrase, record.KeyFingerprint, data)
	if err != nil {
		return domainbackup.Snapshot{}, err
	}
	raw, err := gzipDecompress(plaintext)
	if err != nil {
		return domainbackup.Snapshot{}, err
	}
	var snapshot domainbackup.Snapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return domainbackup.Snapshot{}, fmt.Errorf("%w: backup snapshot payload is invalid", apperrors.ErrInvalidArgument)
	}
	if snapshot.Header.Magic != domainbackup.SnapshotMagic {
		return domainbackup.Snapshot{}, fmt.Errorf("%w: backup snapshot magic is invalid", apperrors.ErrInvalidArgument)
	}
	if header.SchemaMigrationVersion != snapshot.Header.SchemaMigrationVersion {
		return domainbackup.Snapshot{}, fmt.Errorf("%w: backup envelope and snapshot schema versions disagree", apperrors.ErrInvalidArgument)
	}
	return snapshot, nil
}

func snapshotRowCount(snapshot domainbackup.Snapshot) int {
	total := 0
	for _, table := range snapshot.Tables {
		total += table.RowCount
	}
	return total
}

func snapshotTableCounts(snapshot domainbackup.Snapshot) string {
	counts := make([]string, 0, len(snapshot.Tables))
	for _, table := range snapshot.Tables {
		counts = append(counts, fmt.Sprintf("%s=%d", table.Name, table.RowCount))
	}
	return strings.Join(counts, ", ")
}
