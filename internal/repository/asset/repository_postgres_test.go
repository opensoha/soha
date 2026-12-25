package asset

import (
	"context"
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
	appasset "github.com/opensoha/soha/internal/application/asset"
	domain "github.com/opensoha/soha/internal/domain/asset"
	domaincollab "github.com/opensoha/soha/internal/domain/collaboration"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
	dbpkg "github.com/opensoha/soha/internal/infrastructure/db"
	"github.com/opensoha/soha/internal/platform/apperrors"
	repocollab "github.com/opensoha/soha/internal/repository/collaboration"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func openTestPostgres(t *testing.T) *dbpkg.Store {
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
		Driver:          "postgres",
		Host:            u.Hostname(),
		Port:            port,
		Name:            u.Path[1:],
		User:            u.User.Username(),
		Password:        pw,
		SSLMode:         sslmode,
		MaxOpenConns:    10,
		MaxIdleConns:    4,
		ConnMaxLifetime: 5 * time.Minute,
	}, zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })

	_, file, _, _ := runtime.Caller(0)
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
	require.NoError(t, store.MigrateFromFile(t.Context(), filepath.Join(repoRoot, "migrations", "postgres", "0001_init.sql")))
	return store
}

func TestPostgresMigrationsAndAssetCollaborationFlows(t *testing.T) {
	store := openTestPostgres(t)
	ctx := t.Context()

	t.Run("migrated schema has UUID grants and evidence blobs", func(t *testing.T) {
		testAssetSchema(t, store)
	})

	repo, err := New(store.DB())
	require.NoError(t, err)
	collabRepo, err := repocollab.New(store.DB())
	require.NoError(t, err)

	// 1. UpdateCategory persists updates.
	cat, err := repo.CreateCategory(ctx, domain.Category{
		ID:                  uuid.NewString(),
		Code:                "it-" + uuid.NewString()[:8],
		Name:                "Laptop",
		DefaultTrackingMode: domain.TrackingSerialized,
		DefaultAuditTrack:   domain.TrackTerminalOnline,
		Enabled:             true,
	})
	require.NoError(t, err)
	cat.Name = "Laptop Pro"
	updatedCat, err := repo.UpdateCategory(ctx, cat)
	require.NoError(t, err)
	require.Equal(t, "Laptop Pro", updatedCat.Name)

	// 2. UpdateLocation cascades full_path to descendants.
	parentLoc, err := repo.CreateLocation(ctx, domain.Location{
		ID: uuid.NewString(), Code: "hq-" + uuid.NewString()[:6], Name: "HQ", Kind: "site", FullPath: "HQ", Enabled: true,
	})
	require.NoError(t, err)
	childLoc, err := repo.CreateLocation(ctx, domain.Location{
		ID: uuid.NewString(), ParentID: parentLoc.ID, Code: "f3-" + uuid.NewString()[:6], Name: "3F", Kind: "floor", FullPath: "HQ / 3F", Enabled: true,
	})
	require.NoError(t, err)
	parentLoc.Name = "Shanghai HQ"
	parentLoc.FullPath = "Shanghai HQ"
	_, err = repo.UpdateLocation(ctx, parentLoc)
	require.NoError(t, err)
	reloadedChild, err := repo.GetLocation(ctx, childLoc.ID)
	require.NoError(t, err)
	require.Equal(t, "Shanghai HQ / 3F", reloadedChild.FullPath)

	// 3. Create assets and verify BindIdentifier exclusivity under concurrency.
	assetA, err := repo.CreateAsset(ctx, domain.Asset{
		ID: uuid.NewString(), AssetCode: "A-" + uuid.NewString()[:8], Name: "MacBook A",
		CategoryID: cat.ID, TrackingMode: domain.TrackingSerialized, AuditTrack: domain.TrackTerminalOnline,
		OwnershipType: domain.OwnershipOwned, UsageStatus: domain.UsageInStock,
		HealthStatus: domain.HealthHealthy, LifecycleStatus: domain.LifecycleActive,
		LocationID: childLoc.ID, Currency: "CNY",
	})
	require.NoError(t, err)
	assetB, err := repo.CreateAsset(ctx, domain.Asset{
		ID: uuid.NewString(), AssetCode: "B-" + uuid.NewString()[:8], Name: "MacBook B",
		CategoryID: cat.ID, TrackingMode: domain.TrackingSerialized, AuditTrack: domain.TrackIMSelf,
		OwnershipType: domain.OwnershipOwned, UsageStatus: domain.UsageInStock,
		HealthStatus: domain.HealthHealthy, LifecycleStatus: domain.LifecycleActive,
		LocationID: childLoc.ID, Currency: "CNY",
	})
	require.NoError(t, err)

	qrVal := "QR-" + uuid.NewString()[:8]
	var wg sync.WaitGroup
	bindErrs := make([]error, 2)
	for i, assetID := range []string{assetA.ID, assetB.ID} {
		wg.Add(1)
		go func(idx int, id string) {
			defer wg.Done()
			_, bindErrs[idx] = repo.BindIdentifier(ctx, id, domain.IdentifierQRCode, qrVal, "")
		}(i, assetID)
	}
	wg.Wait()
	var okCount, conflictCount int
	for _, berr := range bindErrs {
		if berr == nil {
			okCount++
		} else if errors.Is(berr, apperrors.ErrConflict) {
			conflictCount++
		} else {
			t.Fatalf("unexpected bind error: %v", berr)
		}
	}
	require.Equal(t, 1, okCount)
	require.Equal(t, 1, conflictCount)

	t.Run("consumable stock movement", func(t *testing.T) {
		testConsumableStockMovement(t, repo, cat.ID, childLoc.ID)
	})
	t.Run("complete signoff and reject stale version", func(t *testing.T) {
		testSignoffCompletion(t, repo, assetA.ID)
	})
	t.Run("freeze audit baseline once", func(t *testing.T) {
		testFreezeAuditBaseline(t, repo, childLoc.ID, assetA.ID)
	})
	t.Run("signoff rolls back for disposed old asset", func(t *testing.T) {
		testSignoffRollback(t, repo, assetA.ID, assetB.ID)
	})
	t.Run("binding deletion resets approval rule", func(t *testing.T) {
		testDeleteApprovalBinding(t, collabRepo)
	})
}

func testAssetSchema(t *testing.T, store *dbpkg.Store) {
	t.Helper()
	var colType string
	require.NoError(t, store.DB().Raw(`
		SELECT data_type FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'identity_oidc_user_grants' AND column_name = 'user_id'
	`).Row().Scan(&colType))
	require.Equal(t, "uuid", colType)

	var blobTable string
	require.NoError(t, store.DB().Raw(`SELECT COALESCE(to_regclass('public.asset_evidence_blobs')::text, '')`).Row().Scan(&blobTable))
	require.Equal(t, "asset_evidence_blobs", blobTable)
}

func testConsumableStockMovement(t *testing.T, repo *Repository, categoryID, locationID string) {
	t.Helper()
	ctx := t.Context()
	bulkAsset, err := repo.CreateAsset(ctx, domain.Asset{
		ID: uuid.NewString(), AssetCode: "C-" + uuid.NewString()[:8], Name: "A4 Paper",
		CategoryID: categoryID, TrackingMode: domain.TrackingBulk, AuditTrack: domain.TrackWarehouseBulk,
		OwnershipType: domain.OwnershipOwned, UsageStatus: domain.UsageInStock,
		HealthStatus: domain.HealthHealthy, LifecycleStatus: domain.LifecycleActive,
		LocationID: locationID, Currency: "CNY",
	})
	require.NoError(t, err)
	stock, err := repo.CreateConsumableStock(ctx, domain.ConsumableStock{
		ID: uuid.NewString(), AssetID: bulkAsset.ID, WarehouseLocationID: locationID,
		Quantity: 10, SafetyStock: 2, Unit: "box",
	})
	require.NoError(t, err)
	moved, err := repo.MoveConsumableStockTx(ctx, appasset.ConsumableMoveInput{
		StockID: stock.ID, MovementType: "out", Delta: -4, Reason: "team issue", OperatorUserID: "admin-1",
	})
	require.NoError(t, err)
	require.Equal(t, 6, moved.Quantity)
	_, err = repo.MoveConsumableStockTx(ctx, appasset.ConsumableMoveInput{
		StockID: stock.ID, MovementType: "out", Delta: -99, Reason: "overdraw", OperatorUserID: "admin-1",
	})
	require.ErrorIs(t, err, apperrors.ErrConflict)
}

func testSignoffCompletion(t *testing.T, repo *Repository, assetID string) {
	t.Helper()
	ctx := t.Context()
	req, err := repo.CreateRequest(ctx, domain.Request{
		ID: uuid.NewString(), RequestNo: "REQ-" + uuid.NewString()[:8], RequestKind: domain.RequestClaim,
		Status: domain.RequestStatusPendingSignoff, RequesterUserID: "alice", TargetUserID: "alice",
		NewAssetID: assetID, ApprovalMode: domain.ApprovalModeSohaNative, ApprovalStatus: domain.ApprovalStatusApproved,
	})
	require.NoError(t, err)
	txIn := appasset.SignoffTxInput{
		RequestID:       req.ID,
		ExpectedVersion: req.Version,
		NewAssetID:      assetID,
		TargetUserID:    "alice",
		RequestKind:     domain.RequestClaim,
		ActorUserID:     "alice",
		Signoff: domain.Signoff{
			ID: uuid.NewString(), RequestID: req.ID, AssetID: assetID,
			SignoffKind: "receive", SignerUserID: "alice",
			SignatureBlobKey: "sig/1.png", ReceiptPDFBlobKey: "pdf/1.pdf",
			PayloadSHA256: "deadbeef", SignedAt: time.Now().UTC(),
		},
	}
	completedReq, err := repo.CompleteSignoffTx(ctx, txIn)
	require.NoError(t, err)
	require.Equal(t, domain.RequestStatusCompleted, completedReq.Status)
	reloadedA, err := repo.GetAsset(ctx, assetID)
	require.NoError(t, err)
	require.Equal(t, domain.UsageAssigned, reloadedA.UsageStatus)
	require.Equal(t, "alice", reloadedA.HolderUserID)
	events, err := repo.ListAssetEvents(ctx, assetID)
	require.NoError(t, err)
	require.NotEmpty(t, events)
	_, err = repo.CompleteSignoffTx(context.Background(), txIn)
	require.ErrorIs(t, err, apperrors.ErrConflict)
}

func testFreezeAuditBaseline(t *testing.T, repo *Repository, locationID, assetID string) {
	t.Helper()
	ctx := t.Context()
	audit, err := repo.CreateAudit(ctx, domain.Audit{
		ID: uuid.NewString(), AuditNo: "AUD-" + uuid.NewString()[:8], Title: "Q4 Audit",
		EnabledTracks: []string{domain.TrackTerminalOnline}, OnlineWindowDays: 30,
		Status: domain.AuditStatusDraft, CreatedBy: "admin-1",
	})
	require.NoError(t, err)
	count, err := repo.FreezeAuditBaselineTx(ctx, audit.ID, map[string]any{"locationId": locationID}, []string{domain.TrackTerminalOnline}, time.Now().UTC())
	require.NoError(t, err)
	require.Equal(t, 1, count)
	items, err := repo.ListAuditItems(ctx, audit.ID, "", "", "")
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, assetID, items[0].AssetID)
	_, err = repo.FreezeAuditBaselineTx(ctx, audit.ID, nil, nil, time.Now().UTC())
	require.ErrorIs(t, err, apperrors.ErrConflict)
}

func testSignoffRollback(t *testing.T, repo *Repository, oldAssetID, newAssetID string) {
	t.Helper()
	ctx := t.Context()
	disposed, err := repo.GetAsset(ctx, oldAssetID)
	require.NoError(t, err)
	disposed.LifecycleStatus = domain.LifecycleDisposed
	disposed.UsageStatus = domain.UsageIdle
	disposed.HolderUserID = ""
	disposed, err = repo.UpdateAsset(ctx, disposed, disposed.Version)
	require.NoError(t, err)
	newAsset, err := repo.GetAsset(ctx, newAssetID)
	require.NoError(t, err)
	events, err := repo.ListAssetEvents(ctx, newAssetID)
	require.NoError(t, err)
	req, err := repo.CreateRequest(ctx, domain.Request{
		ID: uuid.NewString(), RequestNo: "REQ-" + uuid.NewString()[:8], RequestKind: domain.RequestReplace,
		Status: domain.RequestStatusPendingSignoff, RequesterUserID: "alice", TargetUserID: "alice",
		OldAssetID: disposed.ID, NewAssetID: newAsset.ID, ApprovalMode: domain.ApprovalModeSohaNative,
		ApprovalStatus: domain.ApprovalStatusApproved, SignoffTokenHash: "retained-on-rollback",
	})
	require.NoError(t, err)
	_, err = repo.CompleteSignoffTx(ctx, appasset.SignoffTxInput{
		RequestID: req.ID, ExpectedVersion: req.Version, OldAssetID: disposed.ID, NewAssetID: newAsset.ID,
		TargetUserID: "alice", RequestKind: domain.RequestReplace, ActorUserID: "alice",
		Signoff: domain.Signoff{
			ID: uuid.NewString(), RequestID: req.ID, AssetID: newAsset.ID,
			SignoffKind: "replace_handover", SignerUserID: "alice", SignedAt: time.Now().UTC(),
		},
	})
	require.ErrorIs(t, err, apperrors.ErrConflict)
	require.ErrorContains(t, err, "asset is already disposed")
	reloadedReq, err := repo.GetRequest(ctx, req.ID)
	require.NoError(t, err)
	require.Equal(t, req, reloadedReq)
	reloadedAsset, err := repo.GetAsset(ctx, newAssetID)
	require.NoError(t, err)
	require.Equal(t, newAsset, reloadedAsset)
	reloadedEvents, err := repo.ListAssetEvents(ctx, newAssetID)
	require.NoError(t, err)
	require.Equal(t, events, reloadedEvents)
	signoffs, err := repo.ListSignoffsByRequest(ctx, req.ID)
	require.NoError(t, err)
	require.Empty(t, signoffs)
}

func testDeleteApprovalBinding(t *testing.T, collabRepo *repocollab.Repository) {
	t.Helper()
	ctx := t.Context()
	binding, err := collabRepo.CreateBinding(ctx, domaincollab.Binding{
		ID: uuid.NewString(), ProviderID: "feishu", DisplayName: "Feishu Test", Enabled: true,
		Capabilities: []domaincollab.Capability{domaincollab.CapApproval}, Config: map[string]string{},
	})
	require.NoError(t, err)
	_, err = collabRepo.UpsertApprovalRule(ctx, domaincollab.ApprovalRule{
		RequestKind: domain.RequestBorrow, ApprovalMode: domain.ApprovalModeExternal,
		BindingID: binding.ID, ExternalTemplateCode: "tpl-borrow", RequireSignoff: true,
	})
	require.NoError(t, err)
	dup, err := collabRepo.RecordWebhookEvent(ctx, "feishu", binding.ID, "evt-1", "approval", []byte(`{"ok":true}`))
	require.NoError(t, err)
	require.False(t, dup)
	dup, err = collabRepo.RecordWebhookEvent(ctx, "feishu", binding.ID, "evt-1", "approval", []byte(`{"ok":true}`))
	require.NoError(t, err)
	require.True(t, dup)
	require.NoError(t, collabRepo.DeleteWebhookEvent(ctx, "feishu", binding.ID, "evt-1"))
	dup, err = collabRepo.RecordWebhookEvent(ctx, "feishu", binding.ID, "evt-1", "approval", []byte(`{"ok":true}`))
	require.NoError(t, err)
	require.False(t, dup)

	require.NoError(t, collabRepo.DeleteBinding(ctx, binding.ID))
	rules, err := collabRepo.ListApprovalRules(ctx)
	require.NoError(t, err)
	var borrowRule domaincollab.ApprovalRule
	for _, r := range rules {
		if r.RequestKind == domain.RequestBorrow {
			borrowRule = r
		}
	}
	require.Equal(t, domain.ApprovalModeSohaNative, borrowRule.ApprovalMode)
	require.Empty(t, borrowRule.BindingID)
}
