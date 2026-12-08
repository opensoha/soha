package application

import (
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	domainapp "github.com/opensoha/soha/internal/domain/application"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func TestApplicationWritesReturnPersistedBuildSourceKinds(t *testing.T) {
	for _, operation := range []string{"create", "update"} {
		t.Run(operation, func(t *testing.T) {
			repo, mock := newApplicationRepository(t)
			input := domainapp.UpsertInput{
				Key: "different-key",
				BuildSources: []domainapp.BuildSourceInput{
					{Name: "Package", Type: domainapp.BuildSourceTypeExternalPipeline, OutputKind: "app_package"},
					{Name: "Legacy", Type: domainapp.BuildSourceTypeRepoDockerfile},
				},
			}
			now := time.Now().UTC()
			mock.ExpectBegin()
			if operation == "create" {
				input.ID = "app"
				mock.ExpectExec("INSERT INTO applications").WillReturnResult(sqlmock.NewResult(0, 1))
			} else {
				mock.ExpectQuery("UPDATE applications").WillReturnRows(sqlmock.NewRows([]string{"created_at"}).AddRow(now))
			}
			mock.ExpectExec("DELETE FROM application_build_sources").WithArgs("app").WillReturnResult(sqlmock.NewResult(0, 0))
			insert := `INSERT INTO application_build_sources .*updated_at, output_kind\) VALUES`
			mock.ExpectExec(insert).WithArgs("default:app", "app", "Package", "external_pipeline", false, true, nil, nil, "{}", sqlmock.AnyArg(), sqlmock.AnyArg(), "app_package").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(insert).WithArgs("app:1", "app", "Legacy", "repo_dockerfile", false, false, nil, nil, "{}", sqlmock.AnyArg(), sqlmock.AnyArg(), nil).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec("DELETE FROM application_repositories").WithArgs("app").WillReturnResult(sqlmock.NewResult(0, 0))
			mock.ExpectQuery("SELECT version, updated_at FROM applications").WithArgs("app").WillReturnRows(sqlmock.NewRows([]string{"version", "updated_at"}).AddRow(1, now))
			mock.ExpectCommit()

			var got domainapp.App
			var err error
			if operation == "create" {
				got, err = repo.Create(t.Context(), input)
			} else {
				got, err = repo.Update(t.Context(), "app", input)
			}
			if err != nil || len(got.BuildSources) != 2 {
				t.Fatalf("application write = %+v, %v", got, err)
			}
			if got.BuildSources[0].ID != "default:app" || got.BuildSources[0].OutputKind != "app_package" || got.BuildSources[1].OutputKind != "" || got.BuildSources[1].EffectiveOutputKind() != "oci_image" {
				t.Fatalf("returned build sources = %+v", got.BuildSources)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestServiceWritesAndReadsNullableRole(t *testing.T) {
	repo, mock := newApplicationRepository(t)
	input := domainapp.ServiceInput{ID: "svc", Name: "Worker", Key: "worker", ServiceKind: domainapp.ServiceKindJob, ServiceRole: "artifact_package"}
	anyTime := sqlmock.AnyArg()
	now := time.Now().UTC()
	begin := func() {
		mock.ExpectBegin()
		mock.ExpectExec("SELECT pg_advisory_xact_lock").WithArgs("service-references:app").WillReturnResult(sqlmock.NewResult(0, 1))
	}
	commit := func() {
		mock.ExpectExec("DELETE FROM application_service_containers").WithArgs("svc").WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
	}
	begin()
	mock.ExpectExec(`INSERT INTO application_services .*deployment_template, service_role\s*\) VALUES`).
		WithArgs("svc", "app", "worker", "Worker", nil, "job", nil, nil, nil, nil, nil, nil, nil, false, "{}", anyTime, anyTime, "null", "artifact_package").
		WillReturnResult(sqlmock.NewResult(0, 1))
	commit()
	got, err := repo.CreateService(t.Context(), "app", input)
	if err != nil || got.ServiceRole != "artifact_package" {
		t.Fatalf("create service = %+v, %v", got, err)
	}

	input.ServiceRole = ""
	begin()
	mock.ExpectQuery("SELECT version, created_at, deployment_template FROM application_services").WithArgs("app", "svc").
		WillReturnRows(sqlmock.NewRows([]string{"version", "created_at", "deployment_template"}).AddRow(1, now, nil))
	mock.ExpectExec(`UPDATE application_services .*service_role = \$17 WHERE`).
		WithArgs("worker", "Worker", nil, "job", nil, nil, nil, nil, nil, nil, nil, false, "{}", anyTime, 2, "null", nil, "app", "svc").
		WillReturnResult(sqlmock.NewResult(0, 1))
	commit()
	rows := sqlmock.NewRows([]string{"id", "application_id", "service_key", "service_name", "description", "service_kind", "owner_team", "repository_provider", "repository_id", "repository_project_id", "repository_path", "default_branch", "build_source_id", "enabled", "metadata", "created_at", "updated_at", "version", "deployment_template", "service_role"}).
		AddRow("svc", "app", "worker", "Worker", nil, "job", nil, nil, nil, nil, nil, nil, nil, false, "{}", now, now, 2, nil, nil)
	mock.ExpectQuery(`SELECT .*service_role FROM application_services WHERE application_id = \$1 AND id = \$2`).WithArgs("app", "svc").WillReturnRows(rows)
	mock.ExpectQuery("SELECT .* FROM application_service_containers").WithArgs("svc").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	got, err = repo.UpdateService(t.Context(), "app", "svc", input)
	if err != nil || got.ServiceRole != "" || got.EffectiveServiceRole() != "job" {
		t.Fatalf("update service = %+v, %v", got, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRepositoryRejectsUnknownServiceRoleAndOutputKind(t *testing.T) {
	repo, _ := newApplicationRepository(t)
	ctx := t.Context()
	badRole := domainapp.ServiceInput{ServiceRole: "helm_release"}
	badOutput := domainapp.UpsertInput{BuildSources: []domainapp.BuildSourceInput{{}, {OutputKind: "repo_dockerfile"}}}
	_, createServiceErr := repo.CreateService(ctx, "app", badRole)
	_, updateServiceErr := repo.UpdateService(ctx, "app", "svc", badRole)
	_, createErr := repo.Create(ctx, badOutput)
	_, updateErr := repo.Update(ctx, "app", badOutput)
	for operation, err := range map[string]error{"CreateService": createServiceErr, "UpdateService": updateServiceErr, "Create": createErr, "Update": updateErr} {
		if !errors.Is(err, apperrors.ErrInvalidArgument) {
			t.Errorf("%s error = %v, want ErrInvalidArgument", operation, err)
		}
	}
}
