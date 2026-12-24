package user

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/opensoha/soha/internal/platform/apperrors"
)

func TestRepositoryListTeamsDetailedAggregatesUserCountsWithoutGroupingJSON(t *testing.T) {
	repo, mock := newUserRepository(t)
	rows := sqlmock.NewRows([]string{
		"id",
		"parent_id",
		"name",
		"slug",
		"org_path",
		"source",
		"external_id",
		"metadata",
		"user_count",
	}).AddRow(
		"platform",
		"",
		"Platform",
		"platform",
		"/platform",
		"local",
		"",
		[]byte(`{"costCenter":"eng"}`),
		2,
	)
	mock.ExpectQuery(`(?s)SELECT\s+t\.id,.*COALESCE\(user_counts\.user_count, 0\) AS user_count\s+FROM teams t\s+LEFT JOIN \(\s+SELECT team_id, COUNT\(DISTINCT user_id\) AS user_count\s+FROM user_team_bindings\s+GROUP BY team_id\s+\) user_counts ON user_counts\.team_id = t\.id\s+ORDER BY`).
		WillReturnRows(rows)

	items, err := repo.ListTeamsDetailed(context.Background())
	if err != nil {
		t.Fatalf("ListTeamsDetailed returned error: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("items length = %d, want 1", len(items))
	}
	item := items[0]
	if item.ID != "platform" || item.UserCount != 2 || item.Metadata["costCenter"] != "eng" {
		t.Fatalf("unexpected team item: %#v", item)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sql expectations: %v", err)
	}
}

func TestRepositoryResolveTeamIDsForExternalRefsIncludesLinkedDirectoryConnection(t *testing.T) {
	repo, mock := newUserRepository(t)
	mock.ExpectQuery(`(?s)SELECT id\s+FROM teams.*SELECT DISTINCT organization\.local_team_id.*organization\.status = 'active'.*connection\.login_provider_id = \$11`).
		WithArgs(
			sqlmock.AnyArg(),
			sqlmock.AnyArg(),
			sqlmock.AnyArg(),
			sqlmock.AnyArg(),
			"feishu",
			"feishu-main",
			"feishu",
			"feishu-main",
			sqlmock.AnyArg(),
			"feishu",
			"feishu-main",
		).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("team-1"))

	teamIDs, err := repo.ResolveTeamIDsForExternalRefs(context.Background(), "feishu", "feishu-main", []string{"od-1"})
	if err != nil {
		t.Fatalf("ResolveTeamIDsForExternalRefs() error = %v", err)
	}
	if len(teamIDs) != 1 || teamIDs[0] != "team-1" {
		t.Fatalf("team IDs = %#v", teamIDs)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sql expectations: %v", err)
	}
}

func TestAvatarPreferences(t *testing.T) {
	tests := []struct {
		name    string
		data    string
		wantURL string
		wantFit string
	}{
		{
			name:    "stored avatar preferences",
			data:    `{"avatarUrl":"https://example.com/avatar.png","avatarFit":"contain"}`,
			wantURL: "https://example.com/avatar.png",
			wantFit: "contain",
		},
		{name: "invalid json", data: `{`, wantURL: "", wantFit: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotURL, gotFit := avatarPreferences([]byte(tt.data))
			if gotURL != tt.wantURL || gotFit != tt.wantFit {
				t.Fatalf("avatarPreferences() = %q/%q, want %q/%q", gotURL, gotFit, tt.wantURL, tt.wantFit)
			}
		})
	}
}

func newUserRepository(t *testing.T) (*Repository, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("new sqlmock: %v", err)
	}
	t.Cleanup(func() {
		_ = sqlDB.Close()
	})
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm postgres mock: %v", err)
	}
	return New(db), mock
}

func TestErrNotFoundWrapsAppErrorSentinel(t *testing.T) {
	if !errors.Is(ErrNotFound, apperrors.ErrNotFound) {
		t.Fatalf("ErrNotFound should wrap apperrors.ErrNotFound")
	}
}

func TestRepositoryUpsertUserMapsUniqueViolationToConflict(t *testing.T) {
	repo, mock := newUserRepository(t)
	mock.ExpectExec(`(?s)INSERT INTO users`).
		WithArgs(
			"u-1",
			"opensoha",
			"taken@example.com",
			"OpenSoha",
			"active",
			"null",
			"{}",
			int64(1),
			sqlmock.AnyArg(),
			sqlmock.AnyArg(),
		).
		WillReturnError(&pgconn.PgError{Code: "23505", ConstraintName: "users_email_key"})

	err := repo.UpsertUser(context.Background(), User{
		ID:          "u-1",
		Username:    "opensoha",
		Email:       "Taken@Example.com",
		DisplayName: "OpenSoha",
		Status:      "active",
	})
	if !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("UpsertUser error = %v, want conflict", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sql expectations: %v", err)
	}
}

func TestRepositoryUpdateUserUIPreferences(t *testing.T) {
	t.Run("merges ui key atomically", func(t *testing.T) {
		repo, mock := newUserRepository(t)
		mock.ExpectExec(`(?s)UPDATE users\s+SET preferences = \(\(CASE WHEN preferences IS NOT NULL AND jsonb_typeof\(preferences::jsonb\) = 'object' THEN preferences::jsonb ELSE '\{\}'::jsonb END\) \|\| jsonb_build_object\('ui', \$1::jsonb\)\)::json,\s+updated_at = \$2\s+WHERE id = \$3`).
			WithArgs(`{"themeMode":"dark"}`, sqlmock.AnyArg(), "u-1").
			WillReturnResult(sqlmock.NewResult(0, 1))

		if err := repo.UpdateUserUIPreferences(context.Background(), "u-1", []byte(`{"themeMode":"dark"}`)); err != nil {
			t.Fatalf("UpdateUserUIPreferences merge err = %v", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet sql expectations: %v", err)
		}
	})

	t.Run("deletes ui key when empty", func(t *testing.T) {
		repo, mock := newUserRepository(t)
		mock.ExpectExec(`(?s)UPDATE users\s+SET preferences = \(\(CASE WHEN preferences IS NOT NULL AND jsonb_typeof\(preferences::jsonb\) = 'object' THEN preferences::jsonb ELSE '\{\}'::jsonb END\) - 'ui'\)::json,\s+updated_at = \$1\s+WHERE id = \$2`).
			WithArgs(sqlmock.AnyArg(), "u-1").
			WillReturnResult(sqlmock.NewResult(0, 1))

		if err := repo.UpdateUserUIPreferences(context.Background(), "u-1", nil); err != nil {
			t.Fatalf("UpdateUserUIPreferences delete err = %v", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet sql expectations: %v", err)
		}
	})

	t.Run("returns ErrNotFound when user missing", func(t *testing.T) {
		repo, mock := newUserRepository(t)
		mock.ExpectExec(`(?s)UPDATE users`).
			WithArgs(`{"themeMode":"light"}`, sqlmock.AnyArg(), "missing").
			WillReturnResult(sqlmock.NewResult(0, 0))

		if err := repo.UpdateUserUIPreferences(context.Background(), "missing", []byte(`{"themeMode":"light"}`)); !errors.Is(err, ErrNotFound) {
			t.Fatalf("expected ErrNotFound, got %v", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet sql expectations: %v", err)
		}
	})
}
