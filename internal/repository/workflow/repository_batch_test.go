package workflow

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestListLatestForApplicationsUsesOneWindowQuery(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sqlDB.Close() }()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	columns := []string{
		"id", "application_id", "workflow_name", "cluster_id", "namespace", "deployment_name", "status", "steps",
		"metadata", "created_at", "updated_at", "scope", "delivery_batch_id", "version", "lease_owner", "lease_until",
		"fencing_token", "stop_reason", "stop_summary",
	}
	mock.ExpectQuery(`(?s)SELECT id, application_id, workflow_name.*FROM \(.*ROW_NUMBER\(\) OVER \(.*PARTITION BY application_id, COALESCE.*scope = 'application' AND application_id IN \(\$1,\$2\).*WHERE rn = 1`).
		WithArgs("app-1", "app-2").
		WillReturnRows(sqlmock.NewRows(columns).AddRow(
			"run-1", "app-1", "delivery", "cluster", "ns", "api", "succeeded", []byte(`[]`),
			[]byte(`{"bindingId":"binding-1"}`), now, now, "application", "", 0, "", nil, 0, "", "",
		))
	items, err := New(db).ListLatestForApplications(context.Background(), []string{"app-1", "app-2", "app-1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != "run-1" || items[0].Metadata["bindingId"] != "binding-1" {
		t.Fatalf("batch workflows = %+v", items)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
