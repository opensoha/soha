package spacemap

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	appspacemap "github.com/opensoha/soha/internal/application/spacemap"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// TestTask143PostgresPersistenceAcceptance runs only when pointed at this run's
// disposable local PostgreSQL instance. It covers migration, floor revisions,
// transaction rollback, and cross-floor seat uniqueness against real PG.
func TestTask143PostgresPersistenceAcceptance(t *testing.T) {
	db := openTask143AcceptancePostgres(t)
	prefix := fmt.Sprintf("accept_%d", time.Now().UnixNano())
	repo := New(db)

	t.Run("floor-version-and-stale-write-rollback", func(t *testing.T) {
		assertFloorVersionAndRollback(t, repo, prefix)
	})
	t.Run("cross-floor-seat-uniqueness", func(t *testing.T) {
		assertCrossFloorSeatUniqueness(t, repo, prefix)
	})
	t.Run("concurrent-cross-floor-seat-uniqueness", func(t *testing.T) {
		assertConcurrentCrossFloorSeatUniqueness(t, repo, prefix)
	})

	t.Cleanup(func() {
		if err := db.Exec(`DELETE FROM public.space_map_floors WHERE id LIKE ?`, prefix+`\_%`).Error; err != nil {
			t.Errorf("clean synthetic floors: %v", err)
		}
	})
}

func openTask143AcceptancePostgres(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("SOHA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("SOHA_TEST_POSTGRES_DSN must point to this run's disposable local PostgreSQL instance")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open disposable PostgreSQL: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	var version string
	var socket bool
	var socketDirs string
	if err := db.Raw(`SELECT current_setting('server_version'), inet_server_addr() IS NULL, current_setting('unix_socket_directories')`).Row().Scan(&version, &socket, &socketDirs); err != nil {
		t.Fatal(err)
	}
	expectedSocketDir := os.Getenv("SOHA_TEST_POSTGRES_SOCKET_DIR")
	if !strings.HasPrefix(version, "18.7") || !socket || expectedSocketDir == "" || !strings.Contains(socketDirs, expectedSocketDir) {
		t.Fatalf("expected this run's local-socket PostgreSQL 18.7, got version=%q local_socket=%t", version, socket)
	}
	socketRoot, err := os.OpenRoot(expectedSocketDir)
	if err != nil {
		t.Fatalf("open PostgreSQL socket dir: %v", err)
	}
	defer func() { _ = socketRoot.Close() }()
	if _, err := socketRoot.Stat(".s.PGSQL.55430"); err != nil {
		t.Fatalf("expected this run's PostgreSQL socket: %v", err)
	}

	migration, err := os.ReadFile("../../../migrations/postgres/0180_space_map.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(migration)).Error; err != nil {
		t.Fatalf("apply space-map migration: %v", err)
	}
	return db
}

func syntheticAcceptanceFloor(id, userID string) appspacemap.Floor {
	placements := []appspacemap.Placement{}
	if userID != "" {
		placements = append(placements, appspacemap.Placement{ID: "seat", Label: "Synthetic seat", Kind: appspacemap.PlacementKindSeat, UserID: userID})
	}
	return appspacemap.Floor{ID: id, Name: "Synthetic floor", Kind: appspacemap.FloorKindOffice, Width: 20, Depth: 15, Placements: placements}
}

func assertFloorVersionAndRollback(t *testing.T, repo *Repository, prefix string) {
	t.Helper()
	ctx := context.Background()
	id := prefix + "_revision"
	created, err := repo.SaveFloor(ctx, syntheticAcceptanceFloor(id, ""), true, 0)
	if err != nil {
		t.Fatalf("create floor: %v", err)
	}
	if created.Version != 1 {
		t.Fatalf("created version = %d, want 1 (version=0 request creates the first persisted revision)", created.Version)
	}
	updatedInput := syntheticAcceptanceFloor(id, "")
	updatedInput.Name = "Updated synthetic floor"
	updated, err := repo.SaveFloor(ctx, updatedInput, false, 1)
	if err != nil {
		t.Fatalf("update floor at version 0: %v", err)
	}
	if updated.Version != 2 {
		t.Fatalf("updated version = %d, want 2", updated.Version)
	}
	stale := syntheticAcceptanceFloor(id, "")
	stale.Name = "Must not persist"
	if _, err := repo.SaveFloor(ctx, stale, false, 1); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("stale update error = %v, want conflict", err)
	}
	stored, err := repo.GetFloor(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Name != "Updated synthetic floor" || stored.Version != 2 {
		t.Fatalf("stale write changed persisted floor: name=%q version=%d", stored.Name, stored.Version)
	}
}

func assertCrossFloorSeatUniqueness(t *testing.T, repo *Repository, prefix string) {
	t.Helper()
	ctx := context.Background()
	userID := prefix + "_employee"
	firstID := prefix + "_first"
	secondID := prefix + "_second"
	if _, err := repo.SaveFloor(ctx, syntheticAcceptanceFloor(firstID, userID), true, 0); err != nil {
		t.Fatalf("create first occupied floor: %v", err)
	}
	if _, err := repo.SaveFloor(ctx, syntheticAcceptanceFloor(secondID, userID), true, 0); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("duplicate cross-floor seat error = %v, want conflict", err)
	}
	if _, err := repo.GetFloor(ctx, secondID); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("rejected second floor lookup error = %v, want not found", err)
	}
	first, err := repo.GetFloor(ctx, firstID)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Placements) != 1 || first.Placements[0].UserID != userID {
		t.Fatalf("original assignment changed: %#v", first.Placements)
	}
}

func assertConcurrentCrossFloorSeatUniqueness(t *testing.T, repo *Repository, prefix string) {
	t.Helper()
	ctx := context.Background()
	userID := prefix + "_concurrent_employee"
	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for _, suffix := range []string{"_left", "_right"} {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			<-start
			_, err := repo.SaveFloor(ctx, syntheticAcceptanceFloor(prefix+id, userID), true, 0)
			errs <- err
		}(suffix)
	}
	close(start)
	wg.Wait()
	close(errs)
	created, conflicted := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			created++
		case errors.Is(err, apperrors.ErrConflict):
			conflicted++
		default:
			t.Fatalf("concurrent SaveFloor error = %v", err)
		}
	}
	if created != 1 || conflicted != 1 {
		t.Fatalf("concurrent results: created=%d conflicts=%d, want one each", created, conflicted)
	}
}
