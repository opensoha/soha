package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/opensoha/soha/internal/platform/dbtx"
	"github.com/opensoha/soha/internal/repository/servicereferencelock"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	domainapp "github.com/opensoha/soha/internal/domain/application"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"gorm.io/gorm"
)

var ErrNotFound = fmt.Errorf("%w: application not found", apperrors.ErrNotFound)

type Repository struct {
	db *gorm.DB
}

func New(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) List(ctx context.Context, filter domainapp.Filter) ([]domainapp.App, error) {
	var items []domainapp.App
	err := dbtx.DB(ctx, r.db).Transaction(func(tx *gorm.DB) error {
		var err error
		items, err = New(tx).list(ctx, filter)
		return err
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return items, err
}

func (r *Repository) list(ctx context.Context, filter domainapp.Filter) ([]domainapp.App, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	query := `
		SELECT id, name, app_key, app_group, business_line_id, language, description, owner_team, repository_provider,
			repository_project_id, repository_path, default_branch, default_tag, build_image, build_context_dir,
			dockerfile_path, enabled, metadata, created_at, updated_at, version,
			COALESCE((SELECT json_agg(json_build_object(
				'id', b.id, 'name', b.source_name, 'type', b.source_type, 'outputKind', b.output_kind,
				'enabled', b.enabled, 'isDefault', b.is_default,
				'buildImage', b.build_image, 'defaultTag', b.default_tag,
				'config', b.config, 'createdAt', b.created_at, 'updatedAt', b.updated_at
			) ORDER BY b.is_default DESC, b.created_at ASC)
			FROM application_build_sources b WHERE b.application_id = applications.id), '[]'::json),
			COALESCE((SELECT json_agg(ar.repository_id ORDER BY ar.repository_id)
			FROM application_repositories ar WHERE ar.application_id = applications.id), '[]'::json)
		FROM applications
	`
	args := []any{}
	conditions := []string{}
	if search := strings.TrimSpace(filter.Search); search != "" {
		conditions = append(conditions, `(LOWER(name) LIKE ? OR LOWER(app_key) LIKE ? OR LOWER(app_group) LIKE ? OR LOWER(repository_path) LIKE ?)`)
		pattern := "%" + strings.ToLower(search) + "%"
		args = append(args, pattern, pattern, pattern, pattern)
	}
	if filter.After != nil {
		conditions = append(conditions, `(app_group, name, id) > (?, ?, ?)`)
		args = append(args, filter.After.Group, filter.After.Name, filter.After.ID)
	}
	if len(conditions) > 0 {
		query += ` WHERE ` + strings.Join(conditions, ` AND `)
	}
	query += ` ORDER BY app_group ASC, name ASC, id ASC LIMIT ?`
	args = append(args, limit)
	rows, err := dbtx.DB(ctx, r.db).Raw(query, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("query applications: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]domainapp.App, 0, limit)
	for rows.Next() {
		item, err := scanApp(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	return items, nil
}

func (r *Repository) Get(ctx context.Context, applicationID string) (domainapp.App, error) {
	var item domainapp.App
	err := dbtx.DB(ctx, r.db).Transaction(func(tx *gorm.DB) error {
		var err error
		item, err = New(tx).get(ctx, applicationID)
		return err
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return item, err
}

func (r *Repository) get(ctx context.Context, applicationID string) (domainapp.App, error) {
	row := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, name, app_key, app_group, business_line_id, language, description, owner_team, repository_provider,
			repository_project_id, repository_path, default_branch, default_tag, build_image, build_context_dir,
			dockerfile_path, enabled, metadata, created_at, updated_at, version
		FROM applications
		WHERE id = ?
		LIMIT 1
	`, applicationID).Row()
	item, err := scanAppRow(row)
	if err != nil {
		return domainapp.App{}, err
	}
	item.BuildSources, err = r.listBuildSources(ctx, item.ID, item)
	if err != nil {
		return domainapp.App{}, err
	}
	item.RepositoryIDs, err = r.listApplicationRepositoryIDs(ctx, item.ID)
	return item, err
}

func (r *Repository) Create(ctx context.Context, input domainapp.UpsertInput) (domainapp.App, error) {
	id := strings.TrimSpace(input.ID)
	if id == "" {
		id = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(input.Key), "_", "-"))
	}
	item, err := normalizeInput(id, input, time.Now().UTC())
	if err != nil {
		return domainapp.App{}, err
	}
	metadata, err := json.Marshal(item.Metadata)
	if err != nil {
		return domainapp.App{}, fmt.Errorf("marshal application metadata: %w", err)
	}
	if err := dbtx.DB(ctx, r.db).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`
			INSERT INTO applications (
				id, name, app_key, app_group, language, description, owner_team, repository_provider, repository_project_id,
				business_line_id, repository_path, default_branch, default_tag, build_image, build_context_dir, dockerfile_path, enabled, metadata, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, item.ID, item.Name, item.Key, item.Group, item.Language, nullableString(item.Description), nullableString(item.OwnerTeam), nullableString(item.RepositoryProvider),
			nullableString(item.RepositoryProjectID), nullableString(item.BusinessLineID), nullableString(item.RepositoryPath), nullableString(item.DefaultBranch), nullableString(item.DefaultTag),
			nullableString(item.BuildImage), nullableString(item.BuildContextDir), nullableString(item.DockerfilePath), item.Enabled, string(metadata), item.CreatedAt, item.UpdatedAt).Error; err != nil {
			return fmt.Errorf("create application: %w", err)
		}
		if err := replaceBuildSourcesTx(tx, item.ID, item.BuildSources); err != nil {
			return err
		}
		if err := replaceApplicationRepositoriesTx(tx, item.ID, input.RepositoryIDs); err != nil {
			return err
		}
		return tx.Raw(`SELECT version, updated_at FROM applications WHERE id = ?`, item.ID).Row().Scan(&item.Version, &item.UpdatedAt)
	}); err != nil {
		return domainapp.App{}, err
	}
	return item, nil
}

func (r *Repository) Update(ctx context.Context, applicationID string, input domainapp.UpsertInput) (domainapp.App, error) {
	item, err := normalizeInput(strings.TrimSpace(applicationID), input, time.Now().UTC())
	if err != nil {
		return domainapp.App{}, err
	}
	metadata, err := json.Marshal(item.Metadata)
	if err != nil {
		return domainapp.App{}, fmt.Errorf("marshal application metadata: %w", err)
	}
	if err := dbtx.DB(ctx, r.db).Transaction(func(tx *gorm.DB) error {
		err := tx.Raw(`
			UPDATE applications
			SET name = ?, app_key = ?, app_group = ?, language = ?, description = ?, owner_team = ?, repository_provider = ?, business_line_id = ?, repository_project_id = ?,
				repository_path = ?, default_branch = ?, default_tag = ?, build_image = ?, build_context_dir = ?, dockerfile_path = ?, enabled = ?, metadata = ?, updated_at = ?, version = version + 1
			WHERE id = ? AND (?::bigint IS NULL OR version = ?)
			RETURNING created_at
		`, item.Name, item.Key, item.Group, item.Language, nullableString(item.Description), nullableString(item.OwnerTeam), nullableString(item.RepositoryProvider),
			nullableString(item.BusinessLineID),
			nullableString(item.RepositoryProjectID), nullableString(item.RepositoryPath), nullableString(item.DefaultBranch), nullableString(item.DefaultTag),
			nullableString(item.BuildImage), nullableString(item.BuildContextDir), nullableString(item.DockerfilePath), item.Enabled, string(metadata), item.UpdatedAt, item.ID, input.ExpectedVersion, input.ExpectedVersion).Row().Scan(&item.CreatedAt)
		if errors.Is(err, sql.ErrNoRows) {
			if input.ExpectedVersion != nil {
				return apperrors.NewBusiness(apperrors.ErrConflict, "application_version_conflict", "Application configuration changed; reload and merge your changes.", "应用配置已被其他人修改，请重新加载并合并修改。")
			}
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("update application: %w", err)
		}
		if err := replaceBuildSourcesTx(tx, item.ID, item.BuildSources); err != nil {
			return err
		}
		if err := replaceApplicationRepositoriesTx(tx, item.ID, input.RepositoryIDs); err != nil {
			return err
		}
		return tx.Raw(`SELECT version, updated_at FROM applications WHERE id = ?`, item.ID).Row().Scan(&item.Version, &item.UpdatedAt)
	}); err != nil {
		return domainapp.App{}, err
	}
	return item, nil
}

func (r *Repository) ListServices(ctx context.Context, applicationID string) ([]domainapp.Service, error) {
	rows, err := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, application_id, service_key, service_name, description, service_kind, owner_team, repository_provider,
			repository_id, repository_project_id, repository_path, default_branch, build_source_id, enabled, metadata, created_at, updated_at, version, deployment_template, service_role
		FROM application_services
		WHERE application_id = ?
		ORDER BY enabled DESC, service_key ASC, id ASC
	`, strings.TrimSpace(applicationID)).Rows()
	if err != nil {
		return nil, fmt.Errorf("query application services: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]domainapp.Service, 0)
	for rows.Next() {
		item, scanErr := scanService(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Container reads may share the transaction connection with this result.
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("close application services: %w", err)
	}
	if len(items) == 0 {
		return items, nil
	}
	containers, err := r.readServiceContainers(ctx, `
		WHERE service_id IN (SELECT id FROM application_services WHERE application_id = ?)
	`, applicationID)
	if err != nil {
		return nil, err
	}
	byService := make(map[string][]domainapp.ServiceContainer, len(items))
	for _, container := range containers {
		byService[container.ServiceID] = append(byService[container.ServiceID], container)
	}
	for index := range items {
		items[index].Containers = byService[items[index].ID]
		if items[index].Containers == nil {
			items[index].Containers = []domainapp.ServiceContainer{}
		}
	}
	return items, nil
}

func (r *Repository) ListServiceIdentities(ctx context.Context, applicationID string) ([]domainapp.ServiceIdentity, error) {
	rows, err := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, application_id, service_key, service_name, service_kind, enabled
		FROM application_services
		WHERE application_id = ?
		ORDER BY enabled DESC, service_key ASC, id ASC
	`, strings.TrimSpace(applicationID)).Rows()
	if err != nil {
		return nil, fmt.Errorf("query application service identities: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]domainapp.ServiceIdentity, 0)
	for rows.Next() {
		var item domainapp.ServiceIdentity
		if err := rows.Scan(&item.ID, &item.ApplicationID, &item.Key, &item.Name, &item.ServiceKind, &item.Enabled); err != nil {
			return nil, fmt.Errorf("scan application service identity: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) GetService(ctx context.Context, applicationID, serviceID string) (domainapp.Service, error) {
	row := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, application_id, service_key, service_name, description, service_kind, owner_team, repository_provider,
			repository_id, repository_project_id, repository_path, default_branch, build_source_id, enabled, metadata, created_at, updated_at, version, deployment_template, service_role
		FROM application_services
		WHERE application_id = ? AND id = ?
		LIMIT 1
	`, strings.TrimSpace(applicationID), strings.TrimSpace(serviceID)).Row()
	item, err := scanServiceRow(row)
	if err != nil {
		return domainapp.Service{}, err
	}
	item.Containers, err = r.listServiceContainers(ctx, item.ID)
	if err != nil {
		return domainapp.Service{}, err
	}
	return item, nil
}

func (r *Repository) CreateService(ctx context.Context, applicationID string, input domainapp.ServiceInput) (domainapp.Service, error) {
	if err := input.ValidateServiceRole(); err != nil {
		return domainapp.Service{}, err
	}
	now := time.Now().UTC()
	item := normalizeServiceInput(strings.TrimSpace(applicationID), input, now)
	if err := dbtx.DB(ctx, r.db).Transaction(func(tx *gorm.DB) error {
		if err := servicereferencelock.Applications(tx, item.ApplicationID); err != nil {
			return err
		}
		if err := insertServiceTx(tx, item); err != nil {
			return err
		}
		return replaceServiceContainersTx(tx, item.ID, item.Containers, now)
	}); err != nil {
		return domainapp.Service{}, err
	}
	return item, nil
}

func (r *Repository) UpdateService(ctx context.Context, applicationID, serviceID string, input domainapp.ServiceInput) (domainapp.Service, error) {
	if err := input.ValidateServiceRole(); err != nil {
		return domainapp.Service{}, err
	}
	now := time.Now().UTC()
	item := normalizeServiceInput(strings.TrimSpace(applicationID), input, now)
	item.ID = strings.TrimSpace(serviceID)
	if err := dbtx.DB(ctx, r.db).Transaction(func(tx *gorm.DB) error {
		if err := servicereferencelock.Applications(tx, item.ApplicationID); err != nil {
			return err
		}
		if err := lockServiceUpdate(tx, &item, input); err != nil {
			return err
		}
		deploymentTemplate, err := json.Marshal(item.DeploymentTemplate)
		if err != nil {
			return err
		}
		metadata, err := json.Marshal(item.Metadata)
		if err != nil {
			return fmt.Errorf("marshal application service metadata: %w", err)
		}
		result := tx.Exec(`
			UPDATE application_services
			SET service_key = ?, service_name = ?, description = ?, service_kind = ?, owner_team = ?, repository_provider = ?, repository_id = ?,
				repository_project_id = ?, repository_path = ?, default_branch = ?, build_source_id = ?, enabled = ?, metadata = ?, updated_at = ?, version = ?, deployment_template = ?::jsonb, service_role = ?
			WHERE application_id = ? AND id = ?
		`, item.Key, item.Name, nullableString(item.Description), string(item.ServiceKind), nullableString(item.OwnerTeam), nullableString(item.RepositoryProvider), nullableString(item.RepositoryID),
			nullableString(item.RepositoryProjectID), nullableString(item.RepositoryPath), nullableString(item.DefaultBranch), nullableString(item.BuildSourceID),
			item.Enabled, string(metadata), item.UpdatedAt, item.Version, string(deploymentTemplate), nullableString(item.ServiceRole), item.ApplicationID, item.ID)
		if result.Error != nil {
			return fmt.Errorf("update application service: %w", result.Error)
		}
		if result.RowsAffected == 0 {
			return ErrNotFound
		}
		return replaceServiceContainersTx(tx, item.ID, item.Containers, now)
	}); err != nil {
		return domainapp.Service{}, err
	}
	return r.GetService(ctx, item.ApplicationID, item.ID)
}

func (r *Repository) DeleteService(ctx context.Context, applicationID, serviceID string) error {
	applicationID, serviceID = strings.TrimSpace(applicationID), strings.TrimSpace(serviceID)
	err := dbtx.DB(ctx, r.db).Transaction(func(tx *gorm.DB) error {
		if err := servicereferencelock.Applications(tx, applicationID); err != nil {
			return err
		}
		result := tx.Exec(`DELETE FROM application_services WHERE application_id = ? AND id = ?`, applicationID, serviceID)
		if result.Error == nil && result.RowsAffected == 0 {
			return ErrNotFound
		}
		return result.Error
	})
	if err != nil {
		var dependency *pgconn.PgError
		if errors.As(err, &dependency) && (dependency.Code == "23001" || dependency.Code == "23503") && dependency.ConstraintName == "environment_service_references_service_id_fkey" {
			return fmt.Errorf("%w: detach active environment references before deleting this service", apperrors.ErrConflict)
		}
		return fmt.Errorf("delete application service: %w", err)
	}
	return nil
}

func scanApp(rows *sql.Rows) (domainapp.App, error) {
	var item domainapp.App
	var businessLineID sql.NullString
	var description sql.NullString
	var ownerTeam sql.NullString
	var repositoryProvider sql.NullString
	var repositoryProjectID sql.NullString
	var repositoryPath sql.NullString
	var defaultBranch sql.NullString
	var defaultTag sql.NullString
	var buildImage sql.NullString
	var buildContextDir sql.NullString
	var dockerfilePath sql.NullString
	var metadata, buildSources, repositoryIDs []byte
	if err := rows.Scan(&item.ID, &item.Name, &item.Key, &item.Group, &businessLineID, &item.Language, &description, &ownerTeam, &repositoryProvider, &repositoryProjectID,
		&repositoryPath, &defaultBranch, &defaultTag, &buildImage, &buildContextDir, &dockerfilePath, &item.Enabled, &metadata, &item.CreatedAt, &item.UpdatedAt, &item.Version,
		&buildSources, &repositoryIDs); err != nil {
		return domainapp.App{}, fmt.Errorf("scan application: %w", err)
	}
	item.BusinessLineID = businessLineID.String
	decodeStrings(&item, description, ownerTeam, repositoryProvider, repositoryProjectID, repositoryPath, defaultBranch, defaultTag, buildImage, buildContextDir, dockerfilePath)
	if len(metadata) > 0 {
		_ = json.Unmarshal(metadata, &item.Metadata)
	}
	if item.Metadata == nil {
		item.Metadata = map[string]any{}
	}
	if err := json.Unmarshal(buildSources, &item.BuildSources); err != nil {
		return domainapp.App{}, fmt.Errorf("decode application build sources: %w", err)
	}
	for i := range item.BuildSources {
		if item.BuildSources[i].Config == nil {
			item.BuildSources[i].Config = map[string]any{}
		}
	}
	if len(item.BuildSources) == 0 {
		if legacy := legacyBuildSource(item, time.Now().UTC()); legacy != nil {
			item.BuildSources = []domainapp.BuildSource{*legacy}
		}
	}
	if err := json.Unmarshal(repositoryIDs, &item.RepositoryIDs); err != nil {
		return domainapp.App{}, fmt.Errorf("decode application repositories: %w", err)
	}
	return item, nil
}

func (r *Repository) listBuildSources(ctx context.Context, applicationID string, app domainapp.App) ([]domainapp.BuildSource, error) {
	rows, err := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, source_name, source_type, enabled, is_default, build_image, default_tag, config, created_at, updated_at, output_kind
		FROM application_build_sources
		WHERE application_id = ?
		ORDER BY is_default DESC, created_at ASC
	`, applicationID).Rows()
	if err != nil {
		return nil, fmt.Errorf("query application build sources: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]domainapp.BuildSource, 0)
	for rows.Next() {
		item, scanErr := scanBuildSource(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	if len(items) > 0 {
		return items, rows.Err()
	}
	if legacy := legacyBuildSource(app, time.Now().UTC()); legacy != nil {
		return []domainapp.BuildSource{*legacy}, nil
	}
	return items, rows.Err()
}

func scanAppRow(row *sql.Row) (domainapp.App, error) {
	var item domainapp.App
	var businessLineID sql.NullString
	var description sql.NullString
	var ownerTeam sql.NullString
	var repositoryProvider sql.NullString
	var repositoryProjectID sql.NullString
	var repositoryPath sql.NullString
	var defaultBranch sql.NullString
	var defaultTag sql.NullString
	var buildImage sql.NullString
	var buildContextDir sql.NullString
	var dockerfilePath sql.NullString
	var metadata []byte
	if err := row.Scan(&item.ID, &item.Name, &item.Key, &item.Group, &businessLineID, &item.Language, &description, &ownerTeam, &repositoryProvider, &repositoryProjectID,
		&repositoryPath, &defaultBranch, &defaultTag, &buildImage, &buildContextDir, &dockerfilePath, &item.Enabled, &metadata, &item.CreatedAt, &item.UpdatedAt, &item.Version); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domainapp.App{}, ErrNotFound
		}
		return domainapp.App{}, fmt.Errorf("scan application row: %w", err)
	}
	item.BusinessLineID = businessLineID.String
	decodeStrings(&item, description, ownerTeam, repositoryProvider, repositoryProjectID, repositoryPath, defaultBranch, defaultTag, buildImage, buildContextDir, dockerfilePath)
	if len(metadata) > 0 {
		_ = json.Unmarshal(metadata, &item.Metadata)
	}
	if item.Metadata == nil {
		item.Metadata = map[string]any{}
	}
	return item, nil
}

func scanBuildSource(rows *sql.Rows) (domainapp.BuildSource, error) {
	var item domainapp.BuildSource
	var sourceType string
	var outputKind sql.NullString
	var buildImage sql.NullString
	var defaultTag sql.NullString
	var config []byte
	if err := rows.Scan(&item.ID, &item.Name, &sourceType, &item.Enabled, &item.IsDefault, &buildImage, &defaultTag, &config, &item.CreatedAt, &item.UpdatedAt, &outputKind); err != nil {
		return domainapp.BuildSource{}, fmt.Errorf("scan application build source: %w", err)
	}
	item.Type = domainapp.BuildSourceType(sourceType)
	item.OutputKind = outputKind.String
	item.BuildImage = buildImage.String
	item.DefaultTag = defaultTag.String
	_ = json.Unmarshal(config, &item.Config)
	if item.Config == nil {
		item.Config = map[string]any{}
	}
	return item, nil
}

func scanService(rows *sql.Rows) (domainapp.Service, error) {
	var item domainapp.Service
	var description sql.NullString
	var ownerTeam sql.NullString
	var repositoryProvider sql.NullString
	var repositoryID sql.NullString
	var repositoryProjectID sql.NullString
	var repositoryPath sql.NullString
	var defaultBranch sql.NullString
	var buildSourceID sql.NullString
	var serviceKind string
	var serviceRole sql.NullString
	var metadata, deploymentTemplate []byte
	if err := rows.Scan(&item.ID, &item.ApplicationID, &item.Key, &item.Name, &description, &serviceKind, &ownerTeam, &repositoryProvider, &repositoryID,
		&repositoryProjectID, &repositoryPath, &defaultBranch, &buildSourceID, &item.Enabled, &metadata, &item.CreatedAt, &item.UpdatedAt, &item.Version, &deploymentTemplate, &serviceRole); err != nil {
		return domainapp.Service{}, fmt.Errorf("scan application service: %w", err)
	}
	item.Description = description.String
	item.ServiceKind = domainapp.ServiceKind(serviceKind)
	item.ServiceRole = serviceRole.String
	item.OwnerTeam = ownerTeam.String
	item.RepositoryProvider = repositoryProvider.String
	item.RepositoryID = repositoryID.String
	item.RepositoryProjectID = repositoryProjectID.String
	item.RepositoryPath = repositoryPath.String
	item.DefaultBranch = defaultBranch.String
	item.BuildSourceID = buildSourceID.String
	if len(metadata) > 0 {
		_ = json.Unmarshal(metadata, &item.Metadata)
	}
	if item.Metadata == nil {
		item.Metadata = map[string]any{}
	}
	if len(deploymentTemplate) > 0 {
		if err := json.Unmarshal(deploymentTemplate, &item.DeploymentTemplate); err != nil {
			return item, fmt.Errorf("decode service deployment template: %w", err)
		}
	}
	return item, nil
}

func scanServiceRow(row *sql.Row) (domainapp.Service, error) {
	var item domainapp.Service
	var description sql.NullString
	var ownerTeam sql.NullString
	var repositoryProvider sql.NullString
	var repositoryID sql.NullString
	var repositoryProjectID sql.NullString
	var repositoryPath sql.NullString
	var defaultBranch sql.NullString
	var buildSourceID sql.NullString
	var serviceKind string
	var serviceRole sql.NullString
	var metadata, deploymentTemplate []byte
	if err := row.Scan(&item.ID, &item.ApplicationID, &item.Key, &item.Name, &description, &serviceKind, &ownerTeam, &repositoryProvider, &repositoryID,
		&repositoryProjectID, &repositoryPath, &defaultBranch, &buildSourceID, &item.Enabled, &metadata, &item.CreatedAt, &item.UpdatedAt, &item.Version, &deploymentTemplate, &serviceRole); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domainapp.Service{}, ErrNotFound
		}
		return domainapp.Service{}, fmt.Errorf("scan application service row: %w", err)
	}
	item.Description = description.String
	item.ServiceKind = domainapp.ServiceKind(serviceKind)
	item.ServiceRole = serviceRole.String
	item.OwnerTeam = ownerTeam.String
	item.RepositoryProvider = repositoryProvider.String
	item.RepositoryID = repositoryID.String
	item.RepositoryProjectID = repositoryProjectID.String
	item.RepositoryPath = repositoryPath.String
	item.DefaultBranch = defaultBranch.String
	item.BuildSourceID = buildSourceID.String
	if len(metadata) > 0 {
		_ = json.Unmarshal(metadata, &item.Metadata)
	}
	if item.Metadata == nil {
		item.Metadata = map[string]any{}
	}
	if len(deploymentTemplate) > 0 {
		if err := json.Unmarshal(deploymentTemplate, &item.DeploymentTemplate); err != nil {
			return item, fmt.Errorf("decode service deployment template: %w", err)
		}
	}
	return item, nil
}

func scanServiceContainer(rows *sql.Rows) (domainapp.ServiceContainer, error) {
	var item domainapp.ServiceContainer
	var imageRepository sql.NullString
	var defaultTagTemplate sql.NullString
	var dockerfilePath sql.NullString
	var buildContextDir sql.NullString
	var runtimePorts []byte
	var envSchema []byte
	var resourceProfile []byte
	var healthCheck []byte
	var metadata []byte
	if err := rows.Scan(&item.ID, &item.ServiceID, &item.Name, &imageRepository, &defaultTagTemplate, &dockerfilePath, &buildContextDir,
		&runtimePorts, &envSchema, &resourceProfile, &healthCheck, &metadata, &item.CreatedAt, &item.UpdatedAt); err != nil {
		return domainapp.ServiceContainer{}, fmt.Errorf("scan application service container: %w", err)
	}
	item.ImageRepository = imageRepository.String
	item.DefaultTagTemplate = defaultTagTemplate.String
	item.DockerfilePath = dockerfilePath.String
	item.BuildContextDir = buildContextDir.String
	_ = json.Unmarshal(runtimePorts, &item.RuntimePorts)
	_ = json.Unmarshal(envSchema, &item.EnvSchema)
	_ = json.Unmarshal(resourceProfile, &item.ResourceProfile)
	_ = json.Unmarshal(healthCheck, &item.HealthCheck)
	_ = json.Unmarshal(metadata, &item.Metadata)
	if item.RuntimePorts == nil {
		item.RuntimePorts = []int{}
	}
	if item.EnvSchema == nil {
		item.EnvSchema = map[string]any{}
	}
	if item.ResourceProfile == nil {
		item.ResourceProfile = map[string]any{}
	}
	if item.HealthCheck == nil {
		item.HealthCheck = map[string]any{}
	}
	if item.Metadata == nil {
		item.Metadata = map[string]any{}
	}
	return item, nil
}

func decodeStrings(item *domainapp.App, description, ownerTeam, repositoryProvider, repositoryProjectID, repositoryPath, defaultBranch, defaultTag, buildImage, buildContextDir, dockerfilePath sql.NullString) {
	item.Description = description.String
	item.OwnerTeam = ownerTeam.String
	item.RepositoryProvider = repositoryProvider.String
	item.RepositoryProjectID = repositoryProjectID.String
	item.RepositoryPath = repositoryPath.String
	item.DefaultBranch = defaultBranch.String
	item.DefaultTag = defaultTag.String
	item.BuildImage = buildImage.String
	item.BuildContextDir = buildContextDir.String
	item.DockerfilePath = dockerfilePath.String
}

func normalizeInput(id string, input domainapp.UpsertInput, now time.Time) (domainapp.App, error) {
	for _, source := range input.BuildSources {
		if err := source.ValidateOutputKind(); err != nil {
			return domainapp.App{}, err
		}
	}
	now = now.Truncate(time.Microsecond)
	metadata := input.Metadata
	if metadata == nil {
		metadata = map[string]any{}
	}
	item := domainapp.App{
		ID:                  id,
		Name:                strings.TrimSpace(input.Name),
		Key:                 strings.TrimSpace(input.Key),
		Group:               strings.TrimSpace(input.Group),
		BusinessLineID:      strings.TrimSpace(input.BusinessLineID),
		Language:            strings.TrimSpace(input.Language),
		Description:         strings.TrimSpace(input.Description),
		OwnerTeam:           strings.TrimSpace(input.OwnerTeam),
		RepositoryProvider:  strings.TrimSpace(input.RepositoryProvider),
		RepositoryProjectID: strings.TrimSpace(input.RepositoryProjectID),
		RepositoryPath:      strings.TrimSpace(input.RepositoryPath),
		DefaultBranch:       strings.TrimSpace(input.DefaultBranch),
		DefaultTag:          strings.TrimSpace(input.DefaultTag),
		BuildImage:          strings.TrimSpace(input.BuildImage),
		BuildContextDir:     strings.TrimSpace(input.BuildContextDir),
		DockerfilePath:      strings.TrimSpace(input.DockerfilePath),
		Enabled:             input.Enabled,
		Metadata:            metadata,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	item.BuildSources = resolveBuildSources(item, input.BuildSources)
	for _, source := range item.BuildSources {
		if source.IsDefault {
			item.BuildImage = strings.TrimSpace(source.BuildImage)
			item.DefaultTag = strings.TrimSpace(source.DefaultTag)
			if contextDir := strings.TrimSpace(fmt.Sprint(source.Config["contextDir"])); contextDir != "" {
				item.BuildContextDir = contextDir
			}
			if dockerfilePath := strings.TrimSpace(fmt.Sprint(source.Config["dockerfilePath"])); dockerfilePath != "" {
				item.DockerfilePath = dockerfilePath
			}
			break
		}
	}
	return item, nil
}

func nullableString(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return strings.TrimSpace(value)
}

func resolveBuildSources(app domainapp.App, inputs []domainapp.BuildSourceInput) []domainapp.BuildSource {
	if len(inputs) == 0 {
		if legacy := legacyBuildSource(app, app.UpdatedAt); legacy != nil {
			return []domainapp.BuildSource{*legacy}
		}
		return nil
	}

	items := make([]domainapp.BuildSource, 0, len(inputs))
	defaultSeen := false
	for index, input := range inputs {
		item := domainapp.BuildSource{
			OutputKind: input.OutputKind,
			ID:         strings.TrimSpace(input.ID),
			Name:       strings.TrimSpace(input.Name),
			Type:       input.Type,
			Enabled:    input.Enabled,
			IsDefault:  input.IsDefault,
			BuildImage: strings.TrimSpace(input.BuildImage),
			DefaultTag: strings.TrimSpace(input.DefaultTag),
			Config:     input.Config,
			CreatedAt:  app.UpdatedAt,
			UpdatedAt:  app.UpdatedAt,
		}
		if item.ID == "" {
			if index == 0 {
				item.ID = "default:" + app.ID
			} else {
				item.ID = fmt.Sprintf("%s:%d", app.ID, index)
			}
		}
		if item.Name == "" {
			item.Name = strings.ReplaceAll(string(item.Type), "_", " ")
		}
		if item.Type == "" {
			item.Type = domainapp.BuildSourceTypeRepoDockerfile
		}
		if item.Config == nil {
			item.Config = map[string]any{}
		}
		if item.IsDefault {
			defaultSeen = true
		}
		items = append(items, item)
	}
	if !defaultSeen && len(items) > 0 {
		items[0].IsDefault = true
	}
	return items
}

func legacyBuildSource(app domainapp.App, now time.Time) *domainapp.BuildSource {
	if strings.TrimSpace(app.BuildImage) == "" && strings.TrimSpace(app.DockerfilePath) == "" && strings.TrimSpace(app.BuildContextDir) == "" {
		return nil
	}
	return &domainapp.BuildSource{
		ID:         "default:" + app.ID,
		Name:       "Repository Dockerfile",
		Type:       domainapp.BuildSourceTypeRepoDockerfile,
		Enabled:    app.Enabled,
		IsDefault:  true,
		BuildImage: strings.TrimSpace(app.BuildImage),
		DefaultTag: strings.TrimSpace(app.DefaultTag),
		Config: map[string]any{
			"contextDir":     firstNonEmpty(strings.TrimSpace(app.BuildContextDir), "."),
			"dockerfilePath": firstNonEmpty(strings.TrimSpace(app.DockerfilePath), "Dockerfile"),
			"builderKind":    "docker",
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
}

func replaceBuildSourcesTx(tx *gorm.DB, applicationID string, items []domainapp.BuildSource) error {
	if err := tx.Exec(`DELETE FROM application_build_sources WHERE application_id = ?`, applicationID).Error; err != nil {
		return fmt.Errorf("delete application build sources: %w", err)
	}
	for _, item := range items {
		config, err := json.Marshal(item.Config)
		if err != nil {
			return fmt.Errorf("marshal application build source config: %w", err)
		}
		if err := tx.Exec(`
			INSERT INTO application_build_sources (id, application_id, source_name, source_type, enabled, is_default, build_image, default_tag, config, created_at, updated_at, output_kind)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, item.ID, applicationID, item.Name, string(item.Type), item.Enabled, item.IsDefault, nullableString(item.BuildImage), nullableString(item.DefaultTag), string(config), item.CreatedAt, item.UpdatedAt, nullableString(item.OutputKind)).Error; err != nil {
			return fmt.Errorf("create application build source: %w", err)
		}
	}
	return nil
}

func (r *Repository) listServiceContainers(ctx context.Context, serviceID string) ([]domainapp.ServiceContainer, error) {
	return r.readServiceContainers(ctx, "WHERE service_id = ?", serviceID)
}

func (r *Repository) readServiceContainers(ctx context.Context, filter string, id string) ([]domainapp.ServiceContainer, error) {
	rows, err := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, service_id, container_name, image_repository, default_tag_template, dockerfile_path, build_context_dir,
			runtime_ports, env_schema, resource_profile, health_check, metadata, created_at, updated_at
		FROM application_service_containers
	`+filter+` ORDER BY container_name ASC, id ASC
	`, strings.TrimSpace(id)).Rows()
	if err != nil {
		return nil, fmt.Errorf("query application service containers: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]domainapp.ServiceContainer, 0)
	for rows.Next() {
		item, scanErr := scanServiceContainer(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func normalizeServiceInput(applicationID string, input domainapp.ServiceInput, now time.Time) domainapp.Service {
	// PostgreSQL stores timestamps at microsecond precision.
	now = now.Truncate(time.Microsecond)
	metadata := input.Metadata
	if metadata == nil {
		metadata = map[string]any{}
	}
	id := strings.TrimSpace(input.ID)
	if id == "" {
		id = uuid.NewString()
	}
	serviceKind := input.ServiceKind
	if serviceKind == "" {
		serviceKind = domainapp.ServiceKindKubernetesWorkload
	}
	item := domainapp.Service{
		Version:             1,
		DeploymentTemplate:  input.DeploymentTemplate,
		ID:                  id,
		ApplicationID:       strings.TrimSpace(applicationID),
		Key:                 strings.TrimSpace(input.Key),
		Name:                strings.TrimSpace(input.Name),
		Description:         strings.TrimSpace(input.Description),
		ServiceKind:         serviceKind,
		ServiceRole:         input.ServiceRole,
		OwnerTeam:           strings.TrimSpace(input.OwnerTeam),
		RepositoryProvider:  strings.TrimSpace(input.RepositoryProvider),
		RepositoryID:        strings.TrimSpace(input.RepositoryID),
		RepositoryProjectID: strings.TrimSpace(input.RepositoryProjectID),
		RepositoryPath:      strings.TrimSpace(input.RepositoryPath),
		DefaultBranch:       strings.TrimSpace(input.DefaultBranch),
		BuildSourceID:       strings.TrimSpace(input.BuildSourceID),
		Enabled:             input.Enabled,
		Metadata:            metadata,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	item.Containers = normalizeServiceContainers(item.ID, input.Containers, now)
	return item
}

func normalizeServiceContainers(serviceID string, inputs []domainapp.ServiceContainerInput, now time.Time) []domainapp.ServiceContainer {
	items := make([]domainapp.ServiceContainer, 0, len(inputs))
	for _, input := range inputs {
		metadata := input.Metadata
		if metadata == nil {
			metadata = map[string]any{}
		}
		envSchema := input.EnvSchema
		if envSchema == nil {
			envSchema = map[string]any{}
		}
		resourceProfile := input.ResourceProfile
		if resourceProfile == nil {
			resourceProfile = map[string]any{}
		}
		healthCheck := input.HealthCheck
		if healthCheck == nil {
			healthCheck = map[string]any{}
		}
		id := strings.TrimSpace(input.ID)
		if id == "" {
			id = uuid.NewString()
		}
		items = append(items, domainapp.ServiceContainer{
			ID:                 id,
			ServiceID:          strings.TrimSpace(serviceID),
			Name:               strings.TrimSpace(input.Name),
			ImageRepository:    strings.TrimSpace(input.ImageRepository),
			DefaultTagTemplate: strings.TrimSpace(input.DefaultTagTemplate),
			DockerfilePath:     strings.TrimSpace(input.DockerfilePath),
			BuildContextDir:    strings.TrimSpace(input.BuildContextDir),
			RuntimePorts:       input.RuntimePorts,
			EnvSchema:          envSchema,
			ResourceProfile:    resourceProfile,
			HealthCheck:        healthCheck,
			Metadata:           metadata,
			CreatedAt:          now,
			UpdatedAt:          now,
		})
	}
	return items
}

func insertServiceTx(tx *gorm.DB, item domainapp.Service) error {
	metadata, err := json.Marshal(item.Metadata)
	if err != nil {
		return fmt.Errorf("marshal application service metadata: %w", err)
	}
	deploymentTemplate, err := json.Marshal(item.DeploymentTemplate)
	if err != nil {
		return fmt.Errorf("marshal service deployment template: %w", err)
	}
	if err := tx.Exec(`
		INSERT INTO application_services (
			id, application_id, service_key, service_name, description, service_kind, owner_team, repository_provider, repository_id,
			repository_project_id, repository_path, default_branch, build_source_id, enabled, metadata, created_at, updated_at, deployment_template, service_role
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?::jsonb, ?)
	`, item.ID, item.ApplicationID, item.Key, item.Name, nullableString(item.Description), string(item.ServiceKind), nullableString(item.OwnerTeam), nullableString(item.RepositoryProvider), nullableString(item.RepositoryID),
		nullableString(item.RepositoryProjectID), nullableString(item.RepositoryPath), nullableString(item.DefaultBranch), nullableString(item.BuildSourceID),
		item.Enabled, string(metadata), item.CreatedAt, item.UpdatedAt, string(deploymentTemplate), nullableString(item.ServiceRole)).Error; err != nil {
		return fmt.Errorf("create application service: %w", err)
	}
	return nil
}

func replaceServiceContainersTx(tx *gorm.DB, serviceID string, items []domainapp.ServiceContainer, now time.Time) error {
	if err := tx.Exec(`DELETE FROM application_service_containers WHERE service_id = ?`, strings.TrimSpace(serviceID)).Error; err != nil {
		return fmt.Errorf("delete application service containers: %w", err)
	}
	for _, item := range items {
		runtimePorts, err := json.Marshal(item.RuntimePorts)
		if err != nil {
			return fmt.Errorf("marshal service container runtime ports: %w", err)
		}
		envSchema, err := json.Marshal(item.EnvSchema)
		if err != nil {
			return fmt.Errorf("marshal service container env schema: %w", err)
		}
		resourceProfile, err := json.Marshal(item.ResourceProfile)
		if err != nil {
			return fmt.Errorf("marshal service container resource profile: %w", err)
		}
		healthCheck, err := json.Marshal(item.HealthCheck)
		if err != nil {
			return fmt.Errorf("marshal service container health check: %w", err)
		}
		metadata, err := json.Marshal(item.Metadata)
		if err != nil {
			return fmt.Errorf("marshal service container metadata: %w", err)
		}
		if err := tx.Exec(`
			INSERT INTO application_service_containers (
				id, service_id, container_name, image_repository, default_tag_template, dockerfile_path, build_context_dir,
				runtime_ports, env_schema, resource_profile, health_check, metadata, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?::jsonb, ?::jsonb, ?::jsonb, ?::jsonb, ?::jsonb, ?, ?)
		`, item.ID, strings.TrimSpace(serviceID), item.Name, nullableString(item.ImageRepository), nullableString(item.DefaultTagTemplate),
			nullableString(item.DockerfilePath), nullableString(item.BuildContextDir), string(runtimePorts), string(envSchema), string(resourceProfile),
			string(healthCheck), string(metadata), now, now).Error; err != nil {
			return fmt.Errorf("create application service container: %w", err)
		}
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func (r *Repository) listApplicationRepositoryIDs(ctx context.Context, applicationID string) ([]string, error) {
	rows, err := dbtx.DB(ctx, r.db).Raw(`SELECT repository_id FROM application_repositories WHERE application_id = ? ORDER BY repository_id`, strings.TrimSpace(applicationID)).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func replaceApplicationRepositoriesTx(tx *gorm.DB, applicationID string, repositoryIDs []string) error {
	if err := tx.Exec(`DELETE FROM application_repositories WHERE application_id = ?`, strings.TrimSpace(applicationID)).Error; err != nil {
		return err
	}
	seen := map[string]struct{}{}
	for _, raw := range repositoryIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		if err := tx.Exec(`INSERT INTO application_repositories (application_id, repository_id) VALUES (?, ?)`, strings.TrimSpace(applicationID), id).Error; err != nil {
			return err
		}
	}
	return nil
}
