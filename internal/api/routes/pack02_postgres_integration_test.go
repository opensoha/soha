package routes

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	backuphandler "github.com/opensoha/soha/internal/api/handlers/backup"
	portalinboxhandler "github.com/opensoha/soha/internal/api/handlers/portalinbox"
	portalonboardinghandler "github.com/opensoha/soha/internal/api/handlers/portalonboarding"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	appaccess "github.com/opensoha/soha/internal/application/access"
	appbackup "github.com/opensoha/soha/internal/application/backup"
	appinbox "github.com/opensoha/soha/internal/application/portalinbox"
	apponboarding "github.com/opensoha/soha/internal/application/portalonboarding"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domaininbox "github.com/opensoha/soha/internal/domain/portalinbox"
	"github.com/opensoha/soha/internal/infrastructure/backupobjectstore"
	dbstore "github.com/opensoha/soha/internal/infrastructure/db"
	"github.com/opensoha/soha/internal/platform/apperrors"
	backuprepo "github.com/opensoha/soha/internal/repository/backup"
	onboardingrepo "github.com/opensoha/soha/internal/repository/portalonboarding"
	"github.com/stretchr/testify/require"
)

const (
	pack02BackupAccessKey     = "pack02-access-key"
	pack02TestS3Material      = "pack02-secret-access-key"
	pack02TestSealPhrase      = "pack02-encryption-passphrase"
	pack02BackupSealKey       = "pack02-control-plane-seal-key"
	pack02BackupBucket        = "pack02-backups"
	pack02BackupPrefix        = "pack02"
	pack02SeedRoleID          = "p02-role-sentinel"
	pack02SeedRoleName        = "pack02 sentinel role"
	pack02SeedRoleMutatedName = "pack02 mutated role"
	pack02SeedSettingKey      = "pack02.backup.sentinel"
	pack02SeedSettingValue    = `{"label":"original","n":1}`
	pack02SeedSettingMutated  = `{"label":"mutated","n":2}`
	pack02SeedMenuID          = "p02-menu-sentinel"
	pack02SeedMenuPath        = "/__pack02_sentinel__"
	pack02EmployeeUserID      = "pack02-employee"
	pack02AdminUserID         = "pack02-admin"
	pack02EmployeeHeyaItemID  = "heya_inquiry:inquiry-employee"
	pack02AdminHeyaItemID     = "heya_access:access-admin"
	pack02AdminHeyaSourceID   = "access-admin"
	pack02EmployeeHeyaSource  = "inquiry-employee"
)

// TestPack02PostgresIntegration is the opt-in real PostgreSQL acceptance suite
// for Pack 02. It expects a dedicated, disposable database and skips unless
// SOHA_TEST_POSTGRES_DSN is set.
func TestPack02PostgresIntegration(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SOHA_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("SOHA_TEST_POSTGRES_DSN not set")
	}
	store, _ := pack01OpenStore(t, dsn)
	t.Cleanup(func() { appaccess.SetRolePermissionMatrix(nil) })

	t.Run("Migrations0178And0179Idempotency", func(t *testing.T) {
		pack02AssertPack02MigrationsIdempotent(t, store)
	})
	t.Run("EncryptedControlPlaneBackupAndAtomicRestore", func(t *testing.T) {
		pack02RunEncryptedBackupRestore(t, store)
	})
	t.Run("PortalOnboardingRealPostgresLifecycle", func(t *testing.T) {
		pack02RunPortalOnboardingLifecycle(t, store)
	})
	t.Run("UnifiedPortalInboxHTTPAuthorizationAndDecision", func(t *testing.T) {
		pack02RunPortalInboxAuthorization(t, store)
	})
}

func pack02AssertPack02MigrationsIdempotent(t *testing.T, store *dbstore.Store) {
	t.Helper()
	pack01RunMigrations(t, store)
	pack01RunMigrations(t, store)
	for _, table := range []string{
		"control_plane_backup_settings",
		"control_plane_backup_records",
		"portal_onboarding_progress",
	} {
		var exists bool
		require.NoError(t, store.SQLDB().QueryRowContext(t.Context(), `
			SELECT EXISTS (
				SELECT 1 FROM information_schema.tables
				WHERE table_schema = 'public' AND table_name = $1
			)
		`, table).Scan(&exists), "table %s must exist after migrations", table)
		require.True(t, exists, "table %s must exist after migrations", table)
	}
	for _, file := range []string{
		"0178_control_plane_backups.sql",
		"0179_portal_onboarding_progress.sql",
	} {
		require.Equal(t, int64(1), pack01Scalar(t, store,
			`SELECT COUNT(*) FROM public.schema_migrations WHERE filename LIKE $1`, "%/"+file),
			"migration %s must be recorded exactly once", file)
	}
}

func pack02Permissions() *appaccess.PermissionResolver {
	return appaccess.NewPermissionResolver(pack02RoleReader{})
}

type pack02RoleReader struct{}

func (pack02RoleReader) ListRolePermissions(context.Context) (map[string][]string, error) {
	return map[string][]string{
		"admin": {
			appaccess.PermSettingsBackupView,
			appaccess.PermSettingsBackupManage,
			appaccess.PermIdentityPortalView,
		},
		"employee": {
			appaccess.PermIdentityPortalView,
		},
	}, nil
}

func pack02RunEncryptedBackupRestore(t *testing.T, store *dbstore.Store) {
	t.Helper()
	bucket := newPack02S3Bucket(pack02BackupBucket)
	objectServer := httptest.NewServer(bucket)
	t.Cleanup(objectServer.Close)
	router := pack02BackupTestRouter(t, store)
	pack02ConfigureBackup(t, router, objectServer.URL)
	backupID := pack02CreateEncryptedBackup(t, store, router, bucket)
	pack02VerifyBackupRestore(t, store, router, backupID)
}

func pack02BackupTestRouter(t *testing.T, store *dbstore.Store) *gin.Engine {
	t.Helper()
	client := &http.Client{
		Timeout:   30 * time.Second,
		Transport: &http.Transport{Proxy: nil},
	}
	service := appbackup.New(appbackup.Options{
		Permissions: pack02Permissions(),
		Repository:  backuprepo.New(store.DB()),
		Snapshots:   backuprepo.NewSnapshotData(store.DB()),
		ObjectStore: backupobjectstore.New(client),
		Audit:       &pack02AuditSink{},
		SealKey:     pack02BackupSealKey,
	})
	return pack02NewRouter(t, func(group *gin.RouterGroup) {
		pack02RegisterBackupRoutes(group, backuphandler.New(service))
	})
}

func pack02ConfigureBackup(t *testing.T, router *gin.Engine, endpoint string) {
	t.Helper()
	config := map[string]any{
		"enabled":              true,
		"scheduleEnabled":      false,
		"intervalHours":        24,
		"retentionCount":       7,
		"endpoint":             endpoint,
		"bucket":               pack02BackupBucket,
		"prefix":               pack02BackupPrefix,
		"region":               "us-east-1",
		"forcePathStyle":       true,
		"accessKeyId":          pack02BackupAccessKey,
		"secretAccessKey":      pack02TestS3Material,
		"encryptionPassphrase": pack02TestSealPhrase,
	}
	rec := pack02Request(t, router, http.MethodPut, "/api/v1/settings/backups/config", "admin", pack02AdminUserID, config)
	rawConfigResponse := rec.Body.String()
	require.NotContains(t, rawConfigResponse, pack02BackupAccessKey, "raw access key must not be echoed")
	require.NotContains(t, rawConfigResponse, pack02TestS3Material, "raw secret key must not be echoed")
	require.NotContains(t, rawConfigResponse, pack02TestSealPhrase, "raw encryption passphrase must not be echoed")
	storedConfig := pack02Decode[sohaapi.ControlPlaneBackupConfigEnvelope](t, rec, http.StatusOK)
	require.Equal(t, sohaapi.ControlPlaneBackupEncryptionAlgorithmAES256GCM, storedConfig.Data.EncryptionAlgorithm)
	require.True(t, storedConfig.Data.HasCredentials)
	require.True(t, storedConfig.Data.HasEncryptionKey)
	require.NotEmpty(t, storedConfig.Data.AccessKeyPreview)
	require.NotContains(t, storedConfig.Data.AccessKeyPreview, pack02BackupAccessKey)

	rec = pack02Request(t, router, http.MethodPost, "/api/v1/settings/backups/config/test", "admin", pack02AdminUserID, nil)
	probe := pack02Decode[sohaapi.ControlPlaneBackupConnectionTestEnvelope](t, rec, http.StatusOK)
	require.True(t, probe.Data.Reachable)
	require.True(t, probe.Data.BucketAccessible)
	require.True(t, probe.Data.WriteVerified)
	require.True(t, probe.Data.EncryptionReady)
}

func pack02CreateEncryptedBackup(t *testing.T, store *dbstore.Store, router *gin.Engine, bucket *pack02S3Bucket) string {
	t.Helper()
	pack02SeedBackupData(t, store)

	rec := pack02Request(t, router, http.MethodPost, "/api/v1/settings/backups", "admin", pack02AdminUserID,
		map[string]any{"note": "pack02 acceptance"})
	created := pack02Decode[sohaapi.ControlPlaneBackupEnvelope](t, rec, http.StatusCreated)
	require.Equal(t, sohaapi.ControlPlaneBackupStatusSucceeded, created.Data.Status)
	require.NotEmpty(t, created.Data.ID)
	require.NotEmpty(t, created.Data.Sha256Digest)
	require.NotEmpty(t, created.Data.ObjectKey)

	object, ok := bucket.object(created.Data.ObjectKey)
	require.True(t, ok, "backup object %s must be uploaded", created.Data.ObjectKey)
	require.NotEmpty(t, object)
	require.False(t, bytes.Contains(object, []byte(pack02SeedRoleName)),
		"backup object must be encrypted at rest, not plaintext JSON")
	return created.Data.ID
}

func pack02VerifyBackupRestore(t *testing.T, store *dbstore.Store, router *gin.Engine, backupID string) {
	t.Helper()
	pack02MutateBackupData(t, store)

	restorePath := "/api/v1/settings/backups/" + backupID + "/restore"
	rec := pack02Request(t, router, http.MethodPost, restorePath, "admin", pack02AdminUserID,
		map[string]any{"dryRun": true, "confirmBackupId": backupID})
	dryRun := pack02Decode[sohaapi.ControlPlaneBackupRestoreEnvelope](t, rec, http.StatusOK)
	require.True(t, dryRun.Data.DryRun)
	require.True(t, dryRun.Data.VerifiedIntegrity)
	require.Equal(t, backupID, dryRun.Data.BackupID)
	require.Equal(t, pack02SeedRoleMutatedName, pack02RoleName(t, store), "dry-run must not write role changes")
	require.Equal(t, int64(0), pack02MenuCount(t, store), "dry-run must not restore the deleted menu")
	require.JSONEq(t, pack02SeedSettingMutated, pack02SettingValue(t, store), "dry-run must not write setting changes")

	rec = pack02Request(t, router, http.MethodPost, restorePath, "admin", pack02AdminUserID,
		map[string]any{"dryRun": false, "confirmBackupId": "bk-does-not-match"})
	require.Equal(t, http.StatusBadRequest, rec.Code, "confirmation mismatch must be rejected: %s", rec.Body.String())
	require.Equal(t, pack02SeedRoleMutatedName, pack02RoleName(t, store), "rejected restore must not write")

	rec = pack02Request(t, router, http.MethodPost, restorePath, "admin", pack02AdminUserID,
		map[string]any{"dryRun": false, "confirmBackupId": backupID})
	restored := pack02Decode[sohaapi.ControlPlaneBackupRestoreEnvelope](t, rec, http.StatusOK)
	require.True(t, restored.Data.VerifiedIntegrity)
	require.False(t, restored.Data.DryRun)
	require.Equal(t, backupID, restored.Data.BackupID)
	require.NotEmpty(t, restored.Data.PreRestoreBackupID)
	require.Equal(t, pack02SeedRoleName, pack02RoleName(t, store), "role row must be atomically restored")
	require.Equal(t, int64(1), pack02MenuCount(t, store), "deleted menu row must be restored")
	require.JSONEq(t, pack02SeedSettingValue, pack02SettingValue(t, store), "setting row must be restored")
}

func pack02MutateBackupData(t *testing.T, store *dbstore.Store) {
	t.Helper()
	_, err := store.SQLDB().ExecContext(t.Context(),
		`UPDATE public.roles SET name = $1 WHERE id = $2`, pack02SeedRoleMutatedName, pack02SeedRoleID)
	require.NoError(t, err)
	_, err = store.SQLDB().ExecContext(t.Context(),
		`DELETE FROM public.menus WHERE id = $1`, pack02SeedMenuID)
	require.NoError(t, err)
	_, err = store.SQLDB().ExecContext(t.Context(),
		`UPDATE public.app_settings SET value = $1::json WHERE setting_key = $2`, pack02SeedSettingMutated, pack02SeedSettingKey)
	require.NoError(t, err)
	require.Equal(t, pack02SeedRoleMutatedName, pack02RoleName(t, store))
	require.Equal(t, int64(0), pack02MenuCount(t, store))
	require.JSONEq(t, pack02SeedSettingMutated, pack02SettingValue(t, store))
}

func pack02RegisterBackupRoutes(group *gin.RouterGroup, handler *backuphandler.Handler) {
	group.GET("/settings/backups/config", handler.GetConfig)
	group.PUT("/settings/backups/config", handler.UpdateConfig)
	group.POST("/settings/backups/config/test", handler.TestConfig)
	group.GET("/settings/backups", handler.ListBackups)
	group.POST("/settings/backups", handler.CreateBackup)
	group.GET("/settings/backups/:backupId", handler.GetBackup)
	group.POST("/settings/backups/:backupId/restore", handler.RestoreBackup)
	group.DELETE("/settings/backups/:backupId", handler.DeleteBackup)
}

func pack02SeedBackupData(t *testing.T, store *dbstore.Store) {
	t.Helper()
	ctx := t.Context()
	_, err := store.SQLDB().ExecContext(ctx,
		`DELETE FROM public.menus WHERE id = $1 OR path = $2`, pack02SeedMenuID, pack02SeedMenuPath)
	require.NoError(t, err)
	_, err = store.SQLDB().ExecContext(ctx,
		`DELETE FROM public.roles WHERE id = $1 OR name IN ($2, $3)`,
		pack02SeedRoleID, pack02SeedRoleName, pack02SeedRoleMutatedName)
	require.NoError(t, err)
	_, err = store.SQLDB().ExecContext(ctx,
		`DELETE FROM public.app_settings WHERE setting_key = $1`, pack02SeedSettingKey)
	require.NoError(t, err)

	_, err = store.SQLDB().ExecContext(ctx, `
		INSERT INTO public.roles (id, name, scope, capabilities, permission_keys)
		VALUES ($1, $2, 'system', '[]'::json, '[]'::json)
	`, pack02SeedRoleID, pack02SeedRoleName)
	require.NoError(t, err)
	_, err = store.SQLDB().ExecContext(ctx, `
		INSERT INTO public.menus (id, parent_id, path, label_zh, label_en, icon_key, section, sort_order, enabled)
		VALUES ($1, NULL, $2, 'Pack02 哨兵', 'Pack02 Sentinel', 'setting', 'platform', 999, TRUE)
	`, pack02SeedMenuID, pack02SeedMenuPath)
	require.NoError(t, err)
	_, err = store.SQLDB().ExecContext(ctx, `
		INSERT INTO public.app_settings (setting_key, category, value, updated_by)
		VALUES ($1, 'pack02', $2::json, 'pack02-test')
	`, pack02SeedSettingKey, pack02SeedSettingValue)
	require.NoError(t, err)
}

func pack02RoleName(t *testing.T, store *dbstore.Store) string {
	t.Helper()
	var name string
	require.NoError(t, store.SQLDB().QueryRowContext(t.Context(),
		`SELECT name FROM public.roles WHERE id = $1`, pack02SeedRoleID).Scan(&name))
	return name
}

func pack02MenuCount(t *testing.T, store *dbstore.Store) int64 {
	t.Helper()
	return pack01Scalar(t, store, `SELECT COUNT(*) FROM public.menus WHERE id = $1`, pack02SeedMenuID)
}

func pack02SettingValue(t *testing.T, store *dbstore.Store) string {
	t.Helper()
	var value string
	require.NoError(t, store.SQLDB().QueryRowContext(t.Context(),
		`SELECT value::text FROM public.app_settings WHERE setting_key = $1`, pack02SeedSettingKey).Scan(&value))
	return value
}

func pack02RunPortalOnboardingLifecycle(t *testing.T, store *dbstore.Store) {
	t.Helper()
	service := apponboarding.New(onboardingrepo.New(store.DB()), pack02Permissions(), pack02OnboardingSignals{})
	handler := portalonboardinghandler.New(service)
	router := pack02NewRouter(t, func(group *gin.RouterGroup) {
		group.GET("/portal/onboarding", handler.GetPortalOnboarding)
		group.PUT("/portal/onboarding/state", handler.UpdatePortalOnboardingState)
	})

	rec := pack02Request(t, router, http.MethodGet, "/api/v1/portal/onboarding", "employee", pack02EmployeeUserID, nil)
	checklist := pack02Decode[sohaapi.PortalOnboardingEnvelope](t, rec, http.StatusOK)
	require.Len(t, checklist.Data.Steps, 5)
	require.Equal(t, 5, checklist.Data.TotalCount)
	require.False(t, checklist.Data.Dismissed)

	rec = pack02Request(t, router, http.MethodPut, "/api/v1/portal/onboarding/state", "employee", pack02EmployeeUserID,
		map[string]any{"markStepCompleted": "account_mfa"})
	require.Equal(t, http.StatusBadRequest, rec.Code, "manual MFA without a system signal must be rejected: %s", rec.Body.String())

	rec = pack02Request(t, router, http.MethodPut, "/api/v1/portal/onboarding/state", "employee", pack02EmployeeUserID,
		map[string]any{"markStepCompleted": "desktop_client", "dismissed": true})
	updated := pack02Decode[sohaapi.PortalOnboardingEnvelope](t, rec, http.StatusOK)
	require.True(t, updated.Data.Dismissed)
	desktop := pack02OnboardingStep(t, updated.Data, sohaapi.PortalOnboardingStepKeyDesktopClient)
	require.True(t, desktop.Completed)
	require.Equal(t, sohaapi.PortalOnboardingVerificationSourceManual, desktop.VerificationSource)
	require.NotNil(t, desktop.CompletedAt)

	rec = pack02Request(t, router, http.MethodGet, "/api/v1/portal/onboarding", "employee", pack02EmployeeUserID, nil)
	reread := pack02Decode[sohaapi.PortalOnboardingEnvelope](t, rec, http.StatusOK)
	require.True(t, reread.Data.Dismissed, "dismissal must persist across requests")
	require.True(t, pack02OnboardingStep(t, reread.Data, sohaapi.PortalOnboardingStepKeyDesktopClient).Completed,
		"manual desktop_client completion must persist across requests")

	var dismissed bool
	var completedRaw string
	require.NoError(t, store.SQLDB().QueryRowContext(t.Context(), `
		SELECT dismissed, completed_steps_json::text
		FROM portal_onboarding_progress
		WHERE user_id = $1
	`, pack02EmployeeUserID).Scan(&dismissed, &completedRaw))
	require.True(t, dismissed)
	require.Contains(t, completedRaw, "desktop_client", "PostgreSQL progress must record desktop_client")
}

func pack02OnboardingStep(t *testing.T, checklist sohaapi.PortalOnboardingChecklist, key sohaapi.PortalOnboardingStepKey) sohaapi.PortalOnboardingStep {
	t.Helper()
	for _, step := range checklist.Steps {
		if step.Key == key {
			return step
		}
	}
	t.Fatalf("onboarding step %q not found", key)
	return sohaapi.PortalOnboardingStep{}
}

func pack02RunPortalInboxAuthorization(t *testing.T, _ *dbstore.Store) {
	t.Helper()
	sink := &pack02AuditSink{}
	source := pack02HeyaSource{}
	service := appinbox.New(pack02Permissions(),
		appinbox.WithHeyaSource(source),
		appinbox.WithHeyaDecisionItems(source.listDecisionItems),
		appinbox.WithAuditRecorder(sink),
	)
	handler := portalinboxhandler.New(service)
	router := pack02NewRouter(t, func(group *gin.RouterGroup) {
		group.GET("/portal/inbox", handler.List)
		group.POST("/portal/inbox/:itemId/decide", handler.Decide)
	})

	rec := pack02Request(t, router, http.MethodGet, "/api/v1/portal/inbox", "employee", pack02EmployeeUserID, nil)
	employeeInbox := pack02Decode[sohaapi.PortalInboxListEnvelope](t, rec, http.StatusOK)
	require.Empty(t, employeeInbox.Data.DegradedSources, "access-denied Heya sublists must not degrade the inbox")
	require.Len(t, employeeInbox.Data.Items, 1)
	employeeItem := employeeInbox.Data.Items[0]
	require.Equal(t, pack02EmployeeHeyaItemID, employeeItem.ID)
	require.Equal(t, sohaapi.PortalInboxCategoryHeya, employeeItem.Category)
	require.True(t, employeeItem.CanReply, "employee item must be actionable")
	require.Equal(t, 1, employeeInbox.Data.Counts.TotalActionable)
	require.Equal(t, 1, employeeInbox.Data.Counts.Heya)
	for _, item := range employeeInbox.Data.Items {
		require.NotEqual(t, pack02AdminHeyaItemID, item.ID, "admin-source Heya item must not leak to employees")
		require.NotEqual(t, "heya_access", item.SubKind, "admin-source subkind must not leak to employees")
	}

	rec = pack02Request(t, router, http.MethodGet, "/api/v1/portal/inbox", "admin", pack02AdminUserID, nil)
	adminInbox := pack02Decode[sohaapi.PortalInboxListEnvelope](t, rec, http.StatusOK)
	require.Empty(t, adminInbox.Data.DegradedSources)
	require.True(t, pack02ContainsInboxItem(adminInbox.Data.Items, pack02AdminHeyaItemID))

	rec = pack02Request(t, router, http.MethodPost,
		"/api/v1/portal/inbox/"+pack02AdminHeyaItemID+"/decide", "admin", pack02AdminUserID,
		map[string]any{"decision": "approve"})
	decision := pack02Decode[sohaapi.PortalInboxDecisionEnvelope](t, rec, http.StatusOK)
	require.Equal(t, pack02AdminHeyaItemID, decision.Data.ID)
	require.Equal(t, sohaapi.PortalInboxDecisionActionApprove, decision.Data.Decision)
	require.Equal(t, sohaapi.PortalInboxItemStatusApproved, decision.Data.Status)

	entries := sink.snapshot()
	require.True(t, pack02HasDecisionAudit(entries), "admin approval must record an audit entry: %#v", entries)
}

func pack02ContainsInboxItem(items []sohaapi.PortalInboxItem, id string) bool {
	for _, item := range items {
		if item.ID == id {
			return true
		}
	}
	return false
}

func pack02HasDecisionAudit(entries []domainaudit.Entry) bool {
	for _, entry := range entries {
		if entry.Action == "portal.inbox.approve" &&
			entry.Result == "success" &&
			entry.ActorID == pack02AdminUserID &&
			entry.ResourceName == pack02AdminHeyaItemID {
			return true
		}
	}
	return false
}

type pack02OnboardingSignals struct{}

func (pack02OnboardingSignals) HasMFAEnabled(context.Context, domainidentity.Principal) bool {
	return false
}
func (pack02OnboardingSignals) HasEnrolledDevice(context.Context, domainidentity.Principal) bool {
	return false
}
func (pack02OnboardingSignals) HasRecentAppLaunch(context.Context, domainidentity.Principal) bool {
	return false
}
func (pack02OnboardingSignals) HasHeyaActivity(context.Context, domainidentity.Principal) bool {
	return false
}
func (pack02OnboardingSignals) HasHostedAppActivity(context.Context, domainidentity.Principal) bool {
	return false
}

type pack02HeyaSource struct{}

func (pack02HeyaSource) ListHeyaItems(_ context.Context, principal domainidentity.Principal) ([]domaininbox.Item, error) {
	if pack02IsAdmin(principal) {
		return []domaininbox.Item{pack02AdminHeyaItem()}, nil
	}
	// Real Heya adapters return access-denied for admin-only sublists while
	// still returning the caller's own items. The inbox must not degrade.
	return []domaininbox.Item{pack02EmployeeHeyaItem()}, apperrors.ErrAccessDenied
}

func (pack02HeyaSource) listDecisionItems(_ context.Context, principal domainidentity.Principal, kind string) ([]domaininbox.Item, error) {
	switch kind {
	case domaininbox.SubKindHeyaAccess:
		if !pack02IsAdmin(principal) {
			return nil, apperrors.ErrAccessDenied
		}
		return []domaininbox.Item{pack02AdminHeyaItem()}, nil
	case domaininbox.SubKindHeyaInquiry:
		return []domaininbox.Item{pack02EmployeeHeyaItem()}, nil
	default:
		return nil, apperrors.ErrNotFound
	}
}

func (pack02HeyaSource) DecideHeya(_ context.Context, _ domainidentity.Principal, kind, sourceID string, _ domaininbox.DecisionInput) (domaininbox.DecisionResult, error) {
	if kind != domaininbox.SubKindHeyaAccess || sourceID != pack02AdminHeyaSourceID {
		return domaininbox.DecisionResult{}, apperrors.ErrNotFound
	}
	return domaininbox.DecisionResult{Message: "approved"}, nil
}

func pack02AdminHeyaItem() domaininbox.Item {
	return domaininbox.Item{
		SubKind:         domaininbox.SubKindHeyaAccess,
		SourceID:        pack02AdminHeyaSourceID,
		Title:           "Heya 开通申请",
		Summary:         "admin-source access request",
		RequesterUserID: pack02EmployeeUserID,
		CreatedAt:       time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC),
		CanApprove:      true,
		CanReject:       true,
		TargetPath:      "/heya/access",
	}
}

func pack02EmployeeHeyaItem() domaininbox.Item {
	return domaininbox.Item{
		SubKind:         domaininbox.SubKindHeyaInquiry,
		SourceID:        pack02EmployeeHeyaSource,
		Title:           "Heya 咨询",
		Summary:         "employee actionable inquiry",
		RequesterUserID: "pack02-colleague",
		CreatedAt:       time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC),
		CanReply:        true,
		TargetPath:      "/heya",
	}
}

func pack02IsAdmin(principal domainidentity.Principal) bool {
	for _, role := range principal.Roles {
		if strings.TrimSpace(role) == "admin" {
			return true
		}
	}
	return false
}

type pack02AuditSink struct {
	mu      sync.Mutex
	entries []domainaudit.Entry
}

func (s *pack02AuditSink) Record(_ context.Context, entry domainaudit.Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries = append(s.entries, entry)
	return nil
}

func (s *pack02AuditSink) snapshot() []domainaudit.Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]domainaudit.Entry(nil), s.entries...)
}

func pack02NewRouter(t *testing.T, register func(*gin.RouterGroup)) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(gin.Recovery(), pack02PrincipalMiddleware())
	group := router.Group("/api/v1", apiMiddleware.RequireAuth())
	register(group)
	return router
}

func pack02PrincipalMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		role := strings.TrimSpace(c.GetHeader("X-Pack02-Role"))
		if role == "" {
			role = "admin"
		}
		userID := strings.TrimSpace(c.GetHeader("X-Pack02-User"))
		if userID == "" {
			userID = role + "-user"
		}
		c.Set("principal", domainidentity.Principal{UserID: userID, UserName: userID, Roles: []string{role}})
		c.Next()
	}
}

func pack02Request(t *testing.T, router http.Handler, method, target, role, userID string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	switch value := body.(type) {
	case nil:
	case string:
		reader = strings.NewReader(value)
	default:
		raw, err := json.Marshal(value)
		require.NoError(t, err)
		reader = bytes.NewReader(raw)
	}
	request := httptest.NewRequest(method, target, reader)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("X-Pack02-Role", role)
	request.Header.Set("X-Pack02-User", userID)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func pack02Decode[T any](t *testing.T, recorder *httptest.ResponseRecorder, wantStatus int) T {
	t.Helper()
	require.Equal(t, wantStatus, recorder.Code, "unexpected status, body=%s", recorder.Body.String())
	var decoded T
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &decoded), "body=%s", recorder.Body.String())
	return decoded
}

// pack02S3Bucket is a minimal path-style S3 endpoint used to exercise the real
// backup object-store client in-process while the database runs in PostgreSQL.
type pack02S3Bucket struct {
	bucket  string
	mu      sync.Mutex
	objects map[string][]byte
}

func newPack02S3Bucket(bucket string) *pack02S3Bucket {
	return &pack02S3Bucket{bucket: bucket, objects: map[string][]byte{}}
}

func (b *pack02S3Bucket) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.TrimPrefix(r.URL.Path, "/")
	if trimmed == b.bucket {
		switch r.Method {
		case http.MethodHead, http.MethodGet:
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
		return
	}
	prefix := b.bucket + "/"
	if !strings.HasPrefix(trimmed, prefix) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	key := strings.TrimPrefix(trimmed, prefix)
	switch r.Method {
	case http.MethodPut:
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		b.mu.Lock()
		b.objects[key] = body
		b.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	case http.MethodGet, http.MethodHead:
		b.mu.Lock()
		data, ok := b.objects[key]
		b.mu.Unlock()
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		_, _ = w.Write(data)
	case http.MethodDelete:
		b.mu.Lock()
		delete(b.objects, key)
		b.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (b *pack02S3Bucket) object(key string) ([]byte, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	data, ok := b.objects[key]
	return data, ok
}
