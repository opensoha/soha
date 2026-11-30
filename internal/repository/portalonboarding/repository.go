package portalonboarding

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	domain "github.com/opensoha/soha/internal/domain/portalonboarding"
	"gorm.io/gorm"
)

// Repository persists portal onboarding progress in PostgreSQL.
type Repository struct {
	db *gorm.DB
}

// New creates a repository backed by the supplied GORM connection.
func New(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

type progressRow struct {
	Dismissed         bool      `gorm:"column:dismissed"`
	CompletedStepsRaw []byte    `gorm:"column:completed_steps_json"`
	UpdatedAt         time.Time `gorm:"column:updated_at"`
}

// Get loads the user's progress. A missing row returns domain.ErrNotFound so
// the application can apply the default un-dismissed state.
func (r *Repository) Get(ctx context.Context, userID string) (domain.Progress, error) {
	var row progressRow
	result := r.db.WithContext(ctx).Raw(`
		SELECT dismissed, completed_steps_json, updated_at
		FROM portal_onboarding_progress
		WHERE user_id = ?
	`, userID).Scan(&row)
	if result.Error != nil {
		return domain.Progress{}, result.Error
	}
	if result.RowsAffected == 0 {
		return domain.Progress{}, domain.ErrNotFound
	}
	completed, err := decodeCompletedSteps(row.CompletedStepsRaw)
	if err != nil {
		return domain.Progress{}, fmt.Errorf("decode portal onboarding completed steps: %w", err)
	}
	return domain.Progress{
		UserID:         userID,
		Dismissed:      row.Dismissed,
		CompletedSteps: completed,
		UpdatedAt:      row.UpdatedAt,
	}, nil
}

// Save upserts the user's onboarding progress.
func (r *Repository) Save(ctx context.Context, progress domain.Progress) error {
	completed, err := json.Marshal(normalizeCompletedSteps(progress.CompletedSteps))
	if err != nil {
		return fmt.Errorf("encode portal onboarding completed steps: %w", err)
	}
	updatedAt := progress.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	return r.db.WithContext(ctx).Exec(`
		INSERT INTO portal_onboarding_progress (user_id, dismissed, completed_steps_json, updated_at)
		VALUES (?, ?, ?::jsonb, ?)
		ON CONFLICT (user_id) DO UPDATE SET
			dismissed = EXCLUDED.dismissed,
			completed_steps_json = EXCLUDED.completed_steps_json,
			updated_at = EXCLUDED.updated_at
	`, progress.UserID, progress.Dismissed, string(completed), updatedAt).Error
}

func normalizeCompletedSteps(steps map[domain.StepKey]time.Time) map[string]time.Time {
	normalized := make(map[string]time.Time, len(steps))
	for key, completedAt := range steps {
		normalized[string(key)] = completedAt.UTC()
	}
	return normalized
}

func decodeCompletedSteps(raw []byte) (map[domain.StepKey]time.Time, error) {
	if len(raw) == 0 {
		return map[domain.StepKey]time.Time{}, nil
	}
	var decoded map[string]time.Time
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil, err
	}
	result := make(map[domain.StepKey]time.Time, len(decoded))
	for key, completedAt := range decoded {
		result[domain.StepKey(key)] = completedAt.UTC()
	}
	return result, nil
}
