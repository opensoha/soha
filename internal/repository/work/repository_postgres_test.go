package work

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	domainwork "github.com/opensoha/soha/internal/domain/work"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
	dbpkg "github.com/opensoha/soha/internal/infrastructure/db"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func openWorkTestPostgres(t *testing.T) *dbpkg.Store {
	t.Helper()
	dsn := os.Getenv("SOHA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("SOHA_TEST_POSTGRES_DSN not set")
	}
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	pw, _ := u.User.Password()
	port, _ := strconv.Atoi(u.Port())
	if port == 0 {
		port = 5432
	}
	sslmode := u.Query().Get("sslmode")
	if sslmode == "" {
		sslmode = "disable"
	}
	store, err := dbpkg.New(cfgpkg.DatabaseConfig{
		Driver: "postgres", Host: u.Hostname(), Port: port, Name: u.Path[1:],
		User: u.User.Username(), Password: pw, SSLMode: sslmode,
		MaxOpenConns: 10, MaxIdleConns: 4, ConnMaxLifetime: 5 * time.Minute,
	}, zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	_, file, _, _ := runtime.Caller(0)
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
	require.NoError(t, store.MigrateFromFile(t.Context(), filepath.Join(repoRoot, "migrations", "postgres", "0001_init.sql")))
	return store
}

func TestPostgresWorkOutboxProjectionOverviewAndSeats(t *testing.T) {
	store := openWorkTestPostgres(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Second)
	repo := New(store.DB())

	userA := "wk-a-" + uuid.NewString()[:8]
	userB := "wk-b-" + uuid.NewString()[:8]
	devA := "dev-a-" + uuid.NewString()[:8]
	_, _, err := repo.UpsertDevice(ctx, userA, domainwork.DeviceRegisterRequest{DeviceID: devA, Hostname: "mac-a", OS: "darwin", AppVersion: "1.0.0"}, now)
	require.NoError(t, err)

	// 1. Out-of-order message/trace event before session event auto-upserts session, propagates DLP/team, and dedupes duplicates.
	sessID := "ext-s-" + uuid.NewString()[:8]
	msgEv := domainwork.SyncEventRecord{
		ID: uuid.NewString(), UserID: userA, DeviceID: devA, LocalSeq: 1,
		EntityType: domainwork.EntityMessage, EntityID: "msg-1", SessionID: sessID,
		PayloadJSON: `{"role":"user","content":"secret token"}`, ContentSHA256: "h1",
		Tags: []string{"needle"}, TeamIDs: []string{"team-sec"},
		DLPStatus: "matched", DLPDataLevel: "confidential",
		OccurredAt: now.Add(-10 * time.Minute), IngestedAt: now,
	}
	traceEv := domainwork.SyncEventRecord{
		ID: uuid.NewString(), UserID: userA, DeviceID: devA, LocalSeq: 2,
		EntityType: domainwork.EntityToolTrace, EntityID: "tr-1", SessionID: sessID,
		PayloadJSON: `{"toolName":"shell","status":"ok","tokens":120}`, ContentSHA256: "h2",
		OccurredAt: now.Add(-9 * time.Minute), IngestedAt: now,
	}
	acc, dup, _, err := repo.RecordOutboxBatch(ctx, []domainwork.SyncEventRecord{msgEv, traceEv})
	require.NoError(t, err)
	require.Equal(t, 2, acc)
	require.Equal(t, 0, dup)

	// Duplicate replay must not double-count.
	acc2, dup2, _, err := repo.RecordOutboxBatch(ctx, []domainwork.SyncEventRecord{msgEv, traceEv})
	require.NoError(t, err)
	require.Equal(t, 0, acc2)
	require.Equal(t, 2, dup2)

	// 2. Seed newer non-matching sessions to prove ListAdminSessions filters tag BEFORE LIMIT.
	for i := 0; i < 3; i++ {
		newerSess := "newer-" + strconv.Itoa(i) + "-" + uuid.NewString()[:6]
		_, _, _, err = repo.RecordOutboxBatch(ctx, []domainwork.SyncEventRecord{{
			ID: uuid.NewString(), UserID: userA, DeviceID: devA, LocalSeq: int64(10 + i),
			EntityType: domainwork.EntitySession, EntityID: newerSess, SessionID: newerSess,
			PayloadJSON: `{"title":"newer noise"}`, ContentSHA256: "n-" + strconv.Itoa(i),
			Tags: []string{"other"}, OccurredAt: now.Add(time.Duration(i+1) * time.Minute), IngestedAt: now,
		}})
		require.NoError(t, err)
	}
	filtered, err := repo.ListAdminSessions(ctx, domainwork.AdminSessionFilter{Tag: "needle", Limit: 1})
	require.NoError(t, err)
	require.Len(t, filtered, 1)
	require.Equal(t, sessID, filtered[0].ExternalSessionID)
	require.Equal(t, "matched", filtered[0].DLPStatus)
	require.Equal(t, "confidential", filtered[0].DLPDataLevel)
	require.Contains(t, filtered[0].TeamIDs, "team-sec")
	require.Equal(t, 1, filtered[0].MessageCount)
	require.Equal(t, 1, filtered[0].ToolTraceCount)

	// 3. GetAdminOverview SQL aggregation reflects DLP & session counts.
	ov, err := repo.GetAdminOverview(ctx)
	require.NoError(t, err)
	require.GreaterOrEqual(t, ov.ActiveDevices, 1)
	require.GreaterOrEqual(t, ov.TotalSessions, 4)
	require.GreaterOrEqual(t, ov.DLPAlerts, 1)

	// 4. Cross-user UpsertMemory collision returns ErrNotFound without overwriting userA's memory.
	memID := uuid.NewString()
	_, err = repo.UpsertMemory(ctx, domainwork.MemoryItem{
		ID: memID, UserID: userA, Scope: "global", Title: "A secret", Content: "keep", CreatedAt: now, UpdatedAt: now,
	})
	require.NoError(t, err)
	_, err = repo.UpsertMemory(ctx, domainwork.MemoryItem{
		ID: memID, UserID: userB, Scope: "global", Title: "B overwrite", Content: "evil", CreatedAt: now, UpdatedAt: now,
	})
	require.ErrorIs(t, err, apperrors.ErrNotFound)
	memsA, err := repo.ListMemories(ctx, userA, "global", "")
	require.NoError(t, err)
	require.Len(t, memsA, 1)
	require.Equal(t, "A secret", memsA[0].Title)

	t.Run("concurrent invite redemption respects seat limit", func(t *testing.T) {
		testConcurrentSeatRedemption(t, repo, now)
	})
}

func testConcurrentSeatRedemption(t *testing.T, repo *GORMRepository, now time.Time) {
	t.Helper()
	ctx := t.Context()
	_, err := repo.UpsertSeatSettings(ctx, domainwork.SeatSettings{
		EnforceSeatCheck: true, SeatLimit: 2, AutoProvisionSSO: false, UpdatedBy: "admin", UpdatedAt: now,
	})
	require.NoError(t, err)
	code := "INV" + uuid.NewString()[:8]
	_, err = repo.CreateInvite(ctx, domainwork.Invite{
		ID: uuid.NewString(), Code: code, Role: "member", MaxUses: 10,
		Status: domainwork.InviteStatusActive, ExpiresAt: now.Add(time.Hour), CreatedBy: "admin", CreatedAt: now, UpdatedAt: now,
	})
	require.NoError(t, err)

	var wg sync.WaitGroup
	errs := make([]error, 5)
	for i := range errs {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			uid := "seat-u-" + strconv.Itoa(idx) + "-" + uuid.NewString()[:6]
			_, _, errs[idx] = repo.RedeemInviteAndGrantSeat(ctx, code, domainwork.Seat{
				ID: uuid.NewString(), UserID: uid, DisplayName: uid, Email: uid + "@example.com",
			}, 2, now)
		}(i)
	}
	wg.Wait()
	var granted, rejected int
	for _, rerr := range errs {
		if rerr == nil {
			granted++
		} else if errors.Is(rerr, apperrors.ErrConflict) {
			rejected++
		} else {
			t.Fatalf("unexpected seat redeem error: %v", rerr)
		}
	}
	require.Equal(t, 2, granted)
	require.Equal(t, 3, rejected)
}
