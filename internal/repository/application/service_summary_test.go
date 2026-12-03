package application

import (
	"slices"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestSummarizeApplicationServicesUsesOneBatchQuery(t *testing.T) {
	repo, mock := newApplicationRepository(t)
	rows := sqlmock.NewRows([]string{"application_id", "service_kind", "count"}).
		AddRow("app-1", "kubernetes_workload", int64(2)).
		AddRow("app-1", "helm_release", int64(1)).
		AddRow("app-1", "helm_release", int64(1)).
		AddRow("app-1", "", int64(1))
	mock.ExpectQuery(`(?s)^SELECT application_id, service_kind, COUNT\(\*\) FROM application_services WHERE application_id IN \(\$1,\$2\) GROUP BY application_id, service_kind$`).
		WithArgs("app-1", "app-2").
		WillReturnRows(rows).
		RowsWillBeClosed()

	got, err := repo.SummarizeServicesByApplicationIDs(t.Context(), []string{" app-1 ", "app-2", "app-1", ""})
	if err != nil {
		t.Fatal(err)
	}
	if got["app-1"].Count != 5 || !slices.Equal(got["app-1"].Kinds, []string{"helm_release", "kubernetes_workload"}) {
		t.Fatalf("app-1 summary = %#v", got["app-1"])
	}
	if got["app-2"].Count != 0 || got["app-2"].Kinds == nil || len(got["app-2"].Kinds) != 0 {
		t.Fatalf("app-2 summary = %#v", got["app-2"])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSummarizeApplicationServicesWithoutIDsSkipsQuery(t *testing.T) {
	repo, mock := newApplicationRepository(t)
	got, err := repo.SummarizeServicesByApplicationIDs(t.Context(), []string{"", "  "})
	if err != nil || len(got) != 0 {
		t.Fatalf("empty summary = %#v, %v", got, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
