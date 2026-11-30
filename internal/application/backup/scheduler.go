package backup

import (
	"context"
	"errors"
	"time"

	domainbackup "github.com/opensoha/soha/internal/domain/backup"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const defaultSchedulerPollInterval = time.Minute

const schedulerActorID = "system:backup-scheduler"

// RunScheduler runs the scheduled backup loop until ctx is cancelled. It is
// single-flight: a second concurrent call returns immediately without starting
// another loop.
func (s *Service) RunScheduler(ctx context.Context, pollInterval time.Duration) error {
	if pollInterval <= 0 {
		pollInterval = defaultSchedulerPollInterval
	}
	if !s.scheduleGuard.CompareAndSwap(false, true) {
		return nil
	}
	defer s.scheduleGuard.Store(false)
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		_ = s.runScheduledCycle(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func (s *Service) runScheduledCycle(ctx context.Context) error {
	row, err := s.repository.GetSettings(ctx)
	if err != nil {
		if errors.Is(err, apperrors.ErrNotFound) {
			return nil
		}
		return err
	}
	if !row.Enabled || !row.ScheduleEnabled {
		return nil
	}
	now := s.now()
	if row.NextScheduledRunAt != nil && now.Before(*row.NextScheduledRunAt) {
		return nil
	}
	if _, err := s.createBackupInternal(ctx, schedulerActorID, domainbackup.TriggerScheduled, "Scheduled control-plane backup"); err != nil {
		row.LastError = "scheduled control-plane backup failed"
		row.UpdatedAt = now
		row.NextScheduledRunAt = s.nextScheduledRun(now, row.IntervalHours)
		_ = s.repository.SaveSettings(ctx, row)
		return err
	}
	row.LastError = ""
	row.LastScheduledRunAt = &now
	row.UpdatedAt = now
	row.NextScheduledRunAt = s.nextScheduledRun(now, row.IntervalHours)
	if err := s.repository.SaveSettings(ctx, row); err != nil {
		return err
	}
	return s.pruneScheduledBackups(ctx, row)
}

func (s *Service) nextScheduledRun(now time.Time, intervalHours int) *time.Time {
	if intervalHours <= 0 {
		return nil
	}
	next := now.Add(time.Duration(intervalHours) * time.Hour)
	return &next
}

func (s *Service) pruneScheduledBackups(ctx context.Context, row domainbackup.StoredConfig) error {
	if row.RetentionCount <= 0 {
		return nil
	}
	records, err := s.repository.ListScheduledRecords(ctx)
	if err != nil {
		return err
	}
	if len(records) <= row.RetentionCount {
		return nil
	}
	credentials, err := s.resolveCredentials(row)
	if err != nil {
		return err
	}
	cfg := objectStoreConfigFrom(row, credentials)
	excess := records[:len(records)-row.RetentionCount]
	for _, record := range excess {
		if record.ObjectKey != "" {
			if err := s.objectStore.Delete(ctx, cfg, record.ObjectKey); err != nil {
				return err
			}
		}
		if err := s.repository.DeleteRecord(ctx, record.ID); err != nil {
			return err
		}
	}
	return nil
}
