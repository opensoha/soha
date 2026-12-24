package virtualization

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	domainvirtualization "github.com/opensoha/soha/internal/domain/virtualization"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestVMExtraClausesExcludeDeletedByDefault(t *testing.T) {
	clauses, args := vmExtraClauses(domainvirtualization.VMFilter{Namespace: "apps"})
	if !slices.Contains(clauses, "namespace = ?") {
		t.Fatalf("clauses = %#v, want namespace clause", clauses)
	}
	if !slices.Contains(clauses, "status <> ?") {
		t.Fatalf("clauses = %#v, want deleted exclusion", clauses)
	}
	if len(args) != 2 || args[0] != "apps" || args[1] != "deleted" {
		t.Fatalf("args = %#v", args)
	}
}

func TestVMExtraClausesAllowsExplicitDeletedStatus(t *testing.T) {
	clauses, args := vmExtraClauses(domainvirtualization.VMFilter{Status: "deleted"})
	if slices.Contains(clauses, "status <> ?") {
		t.Fatalf("clauses = %#v, should not add deleted exclusion", clauses)
	}
	if len(args) != 0 {
		t.Fatalf("args = %#v, want none", args)
	}
}

func TestVMExtraClausesFiltersSohaAssetLabels(t *testing.T) {
	clauses, args := vmExtraClauses(domainvirtualization.VMFilter{Owner: "alice", Team: "infra", Environment: "prod"})
	if len(clauses) != 4 || len(args) != 4 {
		t.Fatalf("clauses=%#v args=%#v", clauses, args)
	}
	if !strings.Contains(clauses[0], "soha.io/owner") || !strings.Contains(clauses[1], "soha.io/team") || !strings.Contains(clauses[2], "soha.io/env") {
		t.Fatalf("clauses = %#v", clauses)
	}
}

func TestImageExtraClausesGroupsCatalogAndStorageKinds(t *testing.T) {
	tests := []struct {
		name     string
		category string
		wantArgs []any
	}{
		{name: "catalog", category: "catalog", wantArgs: []any{"iso", "template", "cloud_image", "lxc_template", "datasource", "pvc"}},
		{name: "storage", category: "storage", wantArgs: []any{"storage", "storage_content", "image", "images", "rootdir", "datavolume", "persistentvolumeclaim"}},
		{name: "all", category: "", wantArgs: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clauses, args := imageExtraClauses(domainvirtualization.ImageFilter{Category: tt.category})
			if !slices.Equal(args, tt.wantArgs) {
				t.Fatalf("args = %#v, want %#v", args, tt.wantArgs)
			}
			if tt.category == "" {
				if len(clauses) != 0 {
					t.Fatalf("clauses = %#v, want none", clauses)
				}
				return
			}
			if len(clauses) != 1 || !strings.Contains(clauses[0], "config->>'sourceKind'") {
				t.Fatalf("clauses = %#v, want sourceKind JSON filter", clauses)
			}
		})
	}
}

func TestSafeTableNameAllowsKnownVirtualizationTables(t *testing.T) {
	for _, tableName := range []string{
		"virtualization_connections",
		"virtualization_vms",
		"virtualization_images",
		"virtualization_flavors",
		"virtualization_tasks",
	} {
		got, err := safeTableName(tableName)
		if err != nil {
			t.Fatalf("safeTableName(%q) error = %v", tableName, err)
		}
		if got != tableName {
			t.Fatalf("safeTableName(%q) = %q", tableName, got)
		}
	}
}

func TestBuildAssetListQueryRejectsUnknownTable(t *testing.T) {
	if _, _, _, err := buildAssetListQuery(vmSelect(), "virtualization_vms; DROP TABLE virtualization_vms", "", "", "", "", nil, "", "", 0, 0, 0); err == nil {
		t.Fatal("buildAssetListQuery accepted unsafe table name")
	}
}

func TestErrNotFoundWrapsAppErrorSentinel(t *testing.T) {
	if !errors.Is(ErrNotFound, apperrors.ErrNotFound) {
		t.Fatalf("ErrNotFound should wrap apperrors.ErrNotFound")
	}
}

func TestRepositoryGetConnectionNormalizesMissingRow(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatalf("gorm.Open() error = %v", err)
	}
	repo := New(db)
	mock.ExpectQuery(`(?s)SELECT id, provider, name, endpoint.*FROM virtualization_connections.*WHERE id = \$1`).
		WithArgs("missing").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "provider", "name", "endpoint", "kubernetes_cluster_id", "default_namespace", "enabled", "verify_tls",
			"encrypted_credential", "config", "health", "last_synced_at", "created_at", "updated_at",
		}))

	_, err = repo.GetConnection(context.Background(), "missing")
	if !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("GetConnection() error = %v, want ErrNotFound", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestUpdateTaskFencesClaimedWorkerAttempt(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatalf("gorm.Open() error = %v", err)
	}
	repo := New(db)
	mock.ExpectExec(`(?s)UPDATE virtualization_tasks.*SET vm_id = \$1.*WHERE id = \$13 AND updated_at = \$14 AND claimed_by_worker_id = \$15 AND attempt_count = \$16 AND status IN \('running', 'canceling'\)`).
		WillReturnResult(sqlmock.NewResult(0, 0))

	_, err = repo.UpdateTask(context.Background(), domainvirtualization.Task{
		ID: "task-1", Status: "completed", ClaimedByWorkerID: "worker-1", AttemptCount: 2,
	})
	if !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("UpdateTask() error = %v, want conflict for stale attempt", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestUpdateTaskResultPreservesTaskState(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatalf("gorm.Open() error = %v", err)
	}
	repo := New(db)
	mock.ExpectExec(`(?s)UPDATE virtualization_tasks\s+SET result = \$1, updated_at = \$2\s+WHERE id = \$3`).
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), "task-1").
		WillReturnResult(sqlmock.NewResult(0, 1))

	err = repo.UpdateTaskResult(context.Background(), "task-1", map[string]any{"connectionDeletedAt": "now"})
	if err != nil {
		t.Fatalf("UpdateTaskResult() error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestTaskClausesSupportsAllowedTaskKinds(t *testing.T) {
	clauses, args := taskClauses(domainvirtualization.TaskFilter{TaskKinds: []string{"asset_sync", "vm_action"}})
	if len(clauses) != 1 || clauses[0] != "task_kind IN (?, ?)" {
		t.Fatalf("clauses = %#v, want task kind allowlist", clauses)
	}
	if !reflect.DeepEqual(args, []any{"asset_sync", "vm_action"}) {
		t.Fatalf("args = %#v", args)
	}
}

func TestBuildMultiTokenSearchClausesCoversVMsAndImages(t *testing.T) {
	vmClauses, vmArgs := buildMultiTokenSearchClauses("运行中 10.20.0.1 alice", vmSearchExpressions(), virtualizationSearchSynonyms)
	if len(vmClauses) != 3 {
		t.Fatalf("expected 3 token clauses, got %d: %#v", len(vmClauses), vmClauses)
	}
	if !strings.Contains(vmClauses[0], "ip_addresses") || !strings.Contains(vmClauses[0], "labels") || !strings.Contains(vmClauses[0], "virtualization_connections") {
		t.Fatalf("expected vm clause to include ip_addresses, labels and connection name EXISTS, got %s", vmClauses[0])
	}
	if !slices.Contains(vmArgs, any("%running%")) || !slices.Contains(vmArgs, any("%10.20.0.1%")) || !slices.Contains(vmArgs, any("%alice%")) {
		t.Fatalf("expected synonym and token patterns in vmArgs, got %#v", vmArgs)
	}

	imgClauses, imgArgs := buildMultiTokenSearchClauses("ubuntu pve-prod", imageSearchExpressions(), virtualizationSearchSynonyms)
	if len(imgClauses) != 2 || strings.Contains(imgClauses[0], "CAST(config AS TEXT)") || !strings.Contains(imgClauses[0], "virtualization_connections") || !strings.Contains(imgClauses[0], `ESCAPE '\'`) {
		t.Fatalf("unexpected image clauses: %#v", imgClauses)
	}
	if !slices.Contains(imgArgs, any("%ubuntu%")) || !slices.Contains(imgArgs, any("%pve-prod%")) {
		t.Fatalf("unexpected image args: %#v", imgArgs)
	}
}

func TestBuildVirtualizationOrderByWhitelistsColumnsAndSeverity(t *testing.T) {
	statusOrder := buildVirtualizationOrderBy("virtualization_vms", "powerState", "asc")
	if !strings.Contains(statusOrder, "CASE") || !strings.Contains(statusOrder, "END ASC") {
		t.Fatalf("expected semantic CASE ASC for vm powerState, got %s", statusOrder)
	}
	if !strings.Contains(statusOrder, "'failed'") || !strings.Contains(statusOrder, "'stale'") {
		t.Fatalf("expected failed/stale severity rank 0, got %s", statusOrder)
	}
	connOrder := buildVirtualizationOrderBy("virtualization_vms", "connectionName", "descend")
	if !strings.Contains(connOrder, "virtualization_connections") || !strings.Contains(connOrder, "DESC") {
		t.Fatalf("unexpected connectionName order: %s", connOrder)
	}
	fallback := buildVirtualizationOrderBy("virtualization_vms", "name; DROP TABLE virtualization_vms", "asc")
	if fallback != "virtualization_vms.updated_at DESC" {
		t.Fatalf("expected safe fallback on unknown sortBy, got %s", fallback)
	}
	imgSize := buildVirtualizationOrderBy("virtualization_images", "sizeGiB", "asc")
	if !strings.Contains(imgSize, "virtualization_images.size_bytes ASC") {
		t.Fatalf("unexpected image size order: %s", imgSize)
	}
	flavorCPU := buildVirtualizationOrderBy("virtualization_flavors", "cpu", "desc")
	if !strings.Contains(flavorCPU, "virtualization_flavors.cpu_cores DESC") {
		t.Fatalf("unexpected flavor cpu order: %s", flavorCPU)
	}
	vmRes := buildVirtualizationOrderBy("virtualization_vms", "resources", "desc")
	if !strings.Contains(vmRes, "virtualization_flavors") || !strings.Contains(vmRes, "cpu_cores") {
		t.Fatalf("unexpected vm resources order: %s", vmRes)
	}
	vmIP := buildVirtualizationOrderBy("virtualization_vms", "ipAddresses", "asc")
	if !strings.Contains(vmIP, "ip_addresses") {
		t.Fatalf("unexpected vm ipAddresses order: %s", vmIP)
	}
	vmImg := buildVirtualizationOrderBy("virtualization_vms", "bootImageName", "asc")
	if !strings.Contains(vmImg, "virtualization_images") {
		t.Fatalf("unexpected vm bootImageName order: %s", vmImg)
	}
	imgType := buildVirtualizationOrderBy("virtualization_images", "type", "asc")
	imgRef := buildVirtualizationOrderBy("virtualization_images", "sourceRef", "asc")
	imgReady := buildVirtualizationOrderBy("virtualization_images", "ready", "desc")
	if !strings.Contains(imgType, "assetKind") || !strings.Contains(imgRef, "sourceRef") || !strings.Contains(imgReady, "CASE WHEN") {
		t.Fatalf("unexpected image extra orders: type=%s ref=%s ready=%s", imgType, imgRef, imgReady)
	}
}
