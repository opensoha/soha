package portalonboarding

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	domain "github.com/opensoha/soha/internal/domain/portalonboarding"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestGetReturnsNotFoundForMissingRow(t *testing.T) {
	repo, mock := newRepository(t)
	mock.ExpectQuery(`(?s)FROM portal_onboarding_progress`).
		WithArgs("user-1").
		WillReturnRows(sqlmock.NewRows([]string{"dismissed", "completed_steps_json", "updated_at"}))

	_, err := repo.Get(context.Background(), "user-1")
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("Get error = %v, want domain.ErrNotFound", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sql expectations: %v", err)
	}
}

func TestGetDecodesDismissedAndManualSteps(t *testing.T) {
	repo, mock := newRepository(t)
	completedAt := time.Date(2026, 11, 30, 9, 30, 0, 0, time.UTC)
	updatedAt := completedAt.Add(time.Hour)
	mock.ExpectQuery(`(?s)FROM portal_onboarding_progress`).
		WithArgs("user-1").
		WillReturnRows(sqlmock.NewRows([]string{"dismissed", "completed_steps_json", "updated_at"}).
			AddRow(true, []byte(`{"desktop_client":"2026-11-30T09:30:00Z"}`), updatedAt))

	progress, err := repo.Get(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("Get returned error: %v", err)
	}
	if !progress.Dismissed {
		t.Fatal("Dismissed = false, want true")
	}
	if !progress.UpdatedAt.Equal(updatedAt) {
		t.Fatalf("UpdatedAt = %s, want %s", progress.UpdatedAt, updatedAt)
	}
	if got := progress.CompletedSteps[domain.StepDesktopClient]; !got.Equal(completedAt) {
		t.Fatalf("desktop_client completedAt = %s, want %s", got, completedAt)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sql expectations: %v", err)
	}
}

func TestSaveUpsertsSerializedState(t *testing.T) {
	repo, mock := newRepository(t)
	completedAt := time.Date(2026, 11, 30, 9, 30, 0, 0, time.UTC)
	mock.ExpectExec(`(?s)INSERT INTO portal_onboarding_progress`).
		WithArgs("user-1", true, `{"desktop_client":"2026-11-30T09:30:00Z"}`, completedAt).
		WillReturnResult(sqlmock.NewResult(0, 1))

	err := repo.Save(context.Background(), domain.Progress{
		UserID:         "user-1",
		Dismissed:      true,
		CompletedSteps: map[domain.StepKey]time.Time{domain.StepDesktopClient: completedAt},
		UpdatedAt:      completedAt,
	})
	if err != nil {
		t.Fatalf("Save returned error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sql expectations: %v", err)
	}
}

func TestOnboardingMigrationIsPresentAndUnique(t *testing.T) {
	files, err := filepath.Glob("../../../migrations/postgres/0179_*.sql")
	if err != nil {
		t.Fatalf("glob migrations: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("0179 migration count = %d, want 1: %v", len(files), files)
	}
	raw, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	migration := string(raw)
	for _, expected := range []string{
		"CREATE TABLE IF NOT EXISTS portal_onboarding_progress",
		"user_id VARCHAR(128) PRIMARY KEY",
		"dismissed BOOLEAN NOT NULL DEFAULT FALSE",
		"completed_steps_json JSONB NOT NULL DEFAULT '{}'::jsonb",
		"updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()",
	} {
		if !strings.Contains(migration, expected) {
			t.Fatalf("migration missing %q", expected)
		}
	}
}

func newRepository(t *testing.T) (*Repository, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("new sqlmock: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm postgres mock: %v", err)
	}
	return New(db), mock
}
