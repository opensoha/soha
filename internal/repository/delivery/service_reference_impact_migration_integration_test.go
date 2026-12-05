package delivery_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	dd "github.com/opensoha/soha/internal/domain/delivery"
	repo "github.com/opensoha/soha/internal/repository/delivery"
	"gorm.io/gorm"
)

func TestServiceReferenceImpactMigrationPreservesV1Postgres(t *testing.T) {
	store := openDraftReceiptTestStore(t)
	if err := store.MigrateFromFile(t.Context(), "../../../migrations/postgres/0001_init.sql"); err != nil {
		t.Fatal(err)
	}
	tx := store.DB().WithContext(t.Context()).Begin()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(tx.Error)
	defer func() { must(tx.Rollback().Error) }()

	legacyID := "legacy-" + uuid.NewString()
	newID := "new-" + uuid.NewString()
	for _, planID := range []string{legacyID, newID} {
		must(tx.Exec(`INSERT INTO delivery_plans(id, application_id, application_environment_id, action)
			VALUES (?, 'app-impact', 'env-impact', 'deploy')`, planID).Error)
	}
	snapshot := func(id string, version int) string {
		t.Helper()
		raw, err := json.Marshal(dd.ServiceReferencePlanImpact{
			Version: version, PlanID: id, ApplicationID: "application", SourceBindingID: "source",
			Revision: strings.Repeat("a", 64), DatabaseRevision: strings.Repeat("b", 64),
			Consumers: []dd.ServiceReferenceRecord{}, SourceRevisions: map[string]string{"service": strings.Repeat("c", 64)},
		})
		must(err)
		return string(raw)
	}
	insert := func(db *gorm.DB, id, raw string) error {
		return db.Exec(`INSERT INTO delivery_plan_service_reference_impacts(plan_id,snapshot) VALUES (?,?::jsonb)`, id, raw).Error
	}
	rejected := func(raw string) {
		t.Helper()
		err := tx.Transaction(func(db *gorm.DB) error { return insert(db, newID, raw) })
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
			t.Fatalf("expected snapshot check rejection, got %v", err)
		}
	}
	must(insert(tx, legacyID, snapshot(legacyID, 1)))
	rejected(snapshot(newID, 3))
	rejected(snapshot("wrong-id", 2))
	must(insert(tx, newID, snapshot(newID, 2)))
	legacy, err := repo.New(tx).GetDeliveryPlanServiceReferenceSnapshot(t.Context(), legacyID)
	must(err)
	if legacy.Version != 1 || legacy.Revision != strings.Repeat("a", 64) || legacy.DatabaseRevision != strings.Repeat("b", 64) {
		t.Fatal("v1 digest did not survive readback")
	}
}
