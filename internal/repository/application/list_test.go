package application

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	domainapp "github.com/opensoha/soha/internal/domain/application"
)

func TestListAppliesKeysetInStableOrderAndKeepsSearchGrouped(t *testing.T) {
	for _, test := range []struct {
		name   string
		search string
	}{
		{name: "cursor"},
		{name: "search and cursor", search: " Payment "},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo, mock := newApplicationRepository(t)
			cursor := &domainapp.ListCursor{Group: "group", Name: "same name", ID: "app-0100"}
			where := "WHERE (app_group, name, id) > ($1, $2, $3) ORDER BY app_group ASC, name ASC, id ASC LIMIT $4"
			mock.ExpectBegin()
			if test.search == "" {
				mock.ExpectQuery(`(?s)^SELECT .*FROM applications\s+`+regexp.QuoteMeta(where)).
					WithArgs(cursor.Group, cursor.Name, cursor.ID, 100).
					WillReturnRows(sqlmock.NewRows([]string{"id"})).RowsWillBeClosed()
			} else {
				where = "WHERE (LOWER(name) LIKE $1 OR LOWER(app_key) LIKE $2 OR LOWER(app_group) LIKE $3 OR LOWER(repository_path) LIKE $4) AND (app_group, name, id) > ($5, $6, $7) ORDER BY app_group ASC, name ASC, id ASC LIMIT $8"
				mock.ExpectQuery(`(?s)^SELECT .*FROM applications\s+`+regexp.QuoteMeta(where)).
					WithArgs("%payment%", "%payment%", "%payment%", "%payment%", cursor.Group, cursor.Name, cursor.ID, 100).
					WillReturnRows(sqlmock.NewRows([]string{"id"})).RowsWillBeClosed()
			}
			mock.ExpectCommit()
			items, err := repo.List(t.Context(), domainapp.Filter{Search: test.search, Limit: 100, After: cursor})
			if err != nil || len(items) != 0 {
				t.Fatalf("keyset list = %+v, %v", items, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestListKeysetPropagatesQueryError(t *testing.T) {
	repo, mock := newApplicationRepository(t)
	want := errors.New("read failed")
	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)^SELECT .*FROM applications`).WithArgs("group", "name", "app", 100).WillReturnError(want)
	mock.ExpectRollback()
	items, err := repo.List(t.Context(), domainapp.Filter{Limit: 100, After: &domainapp.ListCursor{Group: "group", Name: "name", ID: "app"}})
	if items != nil || !errors.Is(err, want) {
		t.Fatalf("query error = %+v, %v", items, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestListLoadsApplicationRelationsWithoutPerItemQueries(t *testing.T) {
	repo, mock := newApplicationRepository(t)
	rows := sqlmock.NewRows([]string{
		"id", "name", "app_key", "app_group", "business_line_id", "language", "description", "owner_team", "repository_provider",
		"repository_project_id", "repository_path", "default_branch", "default_tag", "build_image", "build_context_dir",
		"dockerfile_path", "enabled", "metadata", "created_at", "updated_at", "version", "build_sources", "repository_ids",
	})
	now := time.Date(2026, 9, 16, 1, 2, 3, 0, time.UTC)
	for _, fixture := range []struct{ id, image, sources, repositories string }{
		{"configured", "", `[{"id":"source-1","name":"Build","type":"repo_buildpacks","outputKind":"file_artifact","enabled":false,"isDefault":true,"config":{"flag":false,"count":0}}]`, `["repo-1","repo-2"]`},
		{"legacy", "registry.local/legacy", `[]`, `[]`},
		{"empty", "", `[]`, `[]`},
	} {
		rows.AddRow(fixture.id, fixture.id, fixture.id, "group", nil, "go", nil, nil, nil, nil, nil, nil, nil,
			fixture.image, nil, nil, true, `{}`, now, now, 3, fixture.sources, fixture.repositories)
	}
	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)^SELECT .*'outputKind', b\.output_kind.*FROM applications`).WithArgs(100).WillReturnRows(rows).RowsWillBeClosed()
	mock.ExpectCommit()
	items, err := repo.List(context.Background(), domainapp.Filter{})
	if err != nil || len(items) != 3 {
		t.Fatalf("list returned %#v, %v", items, err)
	}
	configured := items[0]
	if len(configured.BuildSources) != 1 || configured.BuildSources[0].Enabled || !configured.BuildSources[0].IsDefault || configured.BuildSources[0].Config["flag"] != false || configured.BuildSources[0].Config["count"] != float64(0) {
		t.Fatalf("build source values lost: %#v", configured.BuildSources)
	}
	if configured.BuildSources[0].OutputKind != "file_artifact" {
		t.Fatalf("list output kind = %q", configured.BuildSources[0].OutputKind)
	}
	if !slices.Equal(configured.RepositoryIDs, []string{"repo-1", "repo-2"}) || configured.Version != 3 {
		t.Fatalf("repository links or version lost: %#v", configured)
	}
	if len(items[1].BuildSources) != 1 || items[1].BuildSources[0].ID != "default:legacy" || items[1].BuildSources[0].BuildImage != "registry.local/legacy" {
		t.Fatalf("legacy fallback lost: %#v", items[1])
	}
	if items[2].BuildSources == nil || len(items[2].BuildSources) != 0 || items[2].RepositoryIDs == nil || len(items[2].RepositoryIDs) != 0 {
		t.Fatalf("empty relations changed: %#v", items[2])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestListServicesBatchesContainersAndPreservesOrder(t *testing.T) {
	repo, mock := newApplicationRepository(t)
	now := time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC)
	services := sqlmock.NewRows([]string{
		"id", "application_id", "service_key", "service_name", "description", "service_kind", "owner_team",
		"repository_provider", "repository_id", "repository_project_id", "repository_path", "default_branch",
		"build_source_id", "enabled", "metadata", "created_at", "updated_at", "version", "deployment_template", "service_role",
	})
	for _, svc := range []struct {
		id, kind string
		role     any
	}{
		{"api", "kubernetes_workload", "artifact_package"},
		{"cache", "external_service", nil},
		{"worker", "job", nil},
	} {
		services.AddRow(svc.id, "app", svc.id, svc.id, nil, svc.kind, nil, nil, nil, nil, nil, nil, nil, true, "{}", now, now, 1, nil, svc.role)
	}
	mock.ExpectQuery(`(?s)^SELECT .*service_role FROM application_services\s+WHERE application_id = \$1`).
		WithArgs("app").WillReturnRows(services).RowsWillBeClosed()

	containers := sqlmock.NewRows([]string{
		"id", "service_id", "container_name", "image_repository", "default_tag_template", "dockerfile_path", "build_context_dir",
		"runtime_ports", "env_schema", "resource_profile", "health_check", "metadata", "created_at", "updated_at",
	})
	for _, fixture := range []struct{ id, service, name string }{
		{"1", "api", "http"}, {"2", "worker", "main"}, {"3", "api", "sidecar"},
	} {
		containers.AddRow(fixture.id, fixture.service, fixture.name, nil, nil, nil, nil, "[]", "{}", "{}", "{}", "{}", now, now)
	}
	mock.ExpectQuery(`(?s)^SELECT .*FROM application_service_containers\s+WHERE service_id IN \(SELECT id FROM application_services WHERE application_id = \$1\)`).
		WithArgs("app").WillReturnRows(containers).RowsWillBeClosed()

	got, err := repo.ListServices(t.Context(), "app")
	if err != nil || len(got) != 3 {
		t.Fatalf("list services = %+v, %v", got, err)
	}
	if got[0].ServiceRole != "artifact_package" || got[1].ServiceRole != "" || got[1].EffectiveServiceRole() != "external" || got[2].EffectiveServiceRole() != "job" {
		t.Fatalf("incorrect service roles: %+v", got)
	}
	if len(got[0].Containers) != 2 || got[0].Containers[0].Name != "http" || got[0].Containers[1].Name != "sidecar" ||
		got[1].Containers == nil || len(got[1].Containers) != 0 ||
		len(got[2].Containers) != 1 || got[2].Containers[0].Name != "main" {
		t.Fatalf("incorrect container grouping or ordering: %+v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestListServiceIdentitiesReadsOnlyApplicationDirectory(t *testing.T) {
	repo, mock := newApplicationRepository(t)
	rows := sqlmock.NewRows([]string{"id", "application_id", "service_key", "service_name", "service_kind", "enabled"}).
		AddRow("service-1", "app", "web", "Web", "helm_release", true).
		AddRow("service-2", "app", "api", "API", "kubernetes_workload", false)
	mock.ExpectQuery(`^SELECT id, application_id, service_key, service_name, service_kind, enabled FROM application_services WHERE application_id = \$1 ORDER BY enabled DESC, service_key ASC, id ASC$`).
		WithArgs("app").WillReturnRows(rows).RowsWillBeClosed()

	got, err := repo.ListServiceIdentities(t.Context(), " app ")
	if err != nil || len(got) != 2 {
		t.Fatalf("list service identities = %+v, %v", got, err)
	}
	if got[0].ID != "service-1" || got[0].ApplicationID != "app" || got[0].Key != "web" || got[0].Name != "Web" ||
		got[0].ServiceKind != "helm_release" || !got[0].Enabled || got[1].Enabled {
		t.Fatalf("incorrect service identity projection: %+v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
