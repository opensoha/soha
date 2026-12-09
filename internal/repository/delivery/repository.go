package delivery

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
	domainapp "github.com/opensoha/soha/internal/domain/application"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainsecret "github.com/opensoha/soha/internal/domain/secret"
	domainworkflow "github.com/opensoha/soha/internal/domain/workflow"
	"github.com/opensoha/soha/internal/platform/apperrors"
	repoworkflow "github.com/opensoha/soha/internal/repository/workflow"
	"gorm.io/gorm"
)

var ErrNotFound = fmt.Errorf("%w: delivery record not found", apperrors.ErrNotFound)

const artifactSelectColumns = `
	SELECT id, execution_task_id, release_bundle_id, workflow_run_id, workflow_node_id, application_id, application_environment_id, artifact_kind, name, ref, digest, path, status, size_bytes, metadata, retention_until, created_at, updated_at
	FROM execution_artifacts
`

const uploadTicketColumns = `id, execution_task_id, execution_attempt, release_bundle_id, artifact_kind, relative_path,
	content_type, max_bytes, token_hash, status, storage_key, sha256, size_bytes, artifact_id,
	expires_at, completed_at, created_at`

type Repository struct {
	db *gorm.DB
}

func New(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) ResolveImportDestination(ctx context.Context, applicationKey, environmentKey string) (domaindelivery.ImportDestination, error) {
	var destination domaindelivery.ImportDestination
	err := dbtx.DB(ctx, r.db).Raw(`
		SELECT COALESCE(a.id, ''), COALESCE(e.id, ''), COALESCE(b.id, '')
		FROM (SELECT 1) AS anchor
		LEFT JOIN applications a ON a.app_key = ?
		LEFT JOIN delivery_environments e ON e.environment_key = ?
		LEFT JOIN application_environments b ON b.application_id = a.id AND b.environment_id = e.id
	`, applicationKey, environmentKey).Row().Scan(&destination.ApplicationID, &destination.EnvironmentID, &destination.BindingID)
	if err != nil {
		return destination, fmt.Errorf("resolve import destination: %w", err)
	}
	return destination, nil
}

func (r *Repository) ImportKubernetesServices(ctx context.Context, input domaindelivery.KubernetesServiceImportInput) (domaindelivery.KubernetesServiceImportResult, error) {
	for _, workload := range input.Workloads {
		if workload.Source == nil || workload.Source.Resource.UID == "" || workload.Source.SpecDigest == "" {
			return domaindelivery.KubernetesServiceImportResult{}, fmt.Errorf("%w: live source identity is required", apperrors.ErrInvalidArgument)
		}
	}
	result := domaindelivery.KubernetesServiceImportResult{OwnershipMode: input.OwnershipMode}
	err := dbtx.DB(ctx, r.db).Transaction(func(tx *gorm.DB) error {
		// ponytail: namespace-scoped serialization; narrow to per-resource locks if import throughput demands it.
		lockKey := "soha:kubernetes-import:" + input.ClusterID + ":" + input.Namespace
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtext(?))`, lockKey).Error; err != nil {
			return fmt.Errorf("lock Kubernetes service import: %w", err)
		}

		application, err := importApplication(tx, input.ApplicationKey, input.ApplicationName, "kubernetes", input.OwnershipMode)
		if err != nil {
			return err
		}
		if err := servicereferencelock.Applications(tx, application.ID); err != nil {
			return err
		}
		environment, err := importEnvironment(tx, input.EnvironmentKey, input.EnvironmentName)
		if err != nil {
			return err
		}
		bindingID, bindingCreated, err := importApplicationEnvironment(tx, application.ID, environment.ID, input.OwnershipMode)
		if err != nil {
			return err
		}
		if !matchesImportDestination(input.Destination, application, environment, bindingID, bindingCreated) {
			return fmt.Errorf("%w: import destination changed; preview and authorize again", apperrors.ErrConflict)
		}
		if err := lockImportBinding(tx, bindingID); err != nil {
			return err
		}
		result.Application = application
		result.Environment = environment
		result.ApplicationEnvironmentID = bindingID
		result.ApplicationEnvironmentCreated = bindingCreated
		result.Services = make([]domaindelivery.KubernetesImportedService, 0, len(input.Workloads))
		result.Targets = make([]domaindelivery.KubernetesImportedTarget, 0, len(input.Workloads))
		changed := false
		for _, workload := range input.Workloads {
			service, err := importApplicationService(tx, application.ID, input, workload)
			if err != nil {
				return err
			}
			target, err := importReleaseTarget(tx, bindingID, service, input, workload)
			if err != nil {
				return err
			}
			result.Services = append(result.Services, service)
			changed = changed || target.Created
			result.Targets = append(result.Targets, target)
		}
		if changed {
			return touchImportBinding(tx, bindingID)
		}
		return nil
	})
	if err != nil {
		return domaindelivery.KubernetesServiceImportResult{}, referenceConstraintError(err)
	}
	return result, nil
}

func (r *Repository) ImportHelmReleases(ctx context.Context, input domaindelivery.HelmReleaseImportInput) (domaindelivery.HelmReleaseImportResult, error) {
	result := domaindelivery.HelmReleaseImportResult{OwnershipMode: input.OwnershipMode}
	err := dbtx.DB(ctx, r.db).Transaction(func(tx *gorm.DB) error {
		// ponytail: namespace-scoped serialization; narrow to per-release locks if import throughput demands it.
		lockKey := "soha:helm-import:" + input.ClusterID + ":" + input.Namespace
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtext(?))`, lockKey).Error; err != nil {
			return fmt.Errorf("lock Helm release import: %w", err)
		}
		application, err := importApplication(tx, input.ApplicationKey, input.ApplicationName, "helm", input.OwnershipMode)
		if err != nil {
			return err
		}
		if err := servicereferencelock.Applications(tx, application.ID); err != nil {
			return err
		}
		environment, err := importEnvironment(tx, input.EnvironmentKey, input.EnvironmentName)
		if err != nil {
			return err
		}
		bindingID, bindingCreated, err := importApplicationEnvironment(tx, application.ID, environment.ID, input.OwnershipMode)
		if err != nil {
			return err
		}
		if input.Destination.ApplicationID != "" && !matchesImportDestination(input.Destination, application, environment, bindingID, bindingCreated) {
			return fmt.Errorf("%w: import destination changed; preview and authorize again", apperrors.ErrConflict)
		}
		if err := lockImportBinding(tx, bindingID); err != nil {
			return err
		}
		result.Application = application
		result.Environment = environment
		result.ApplicationEnvironmentID = bindingID
		result.ApplicationEnvironmentCreated = bindingCreated
		result.Services = make([]domaindelivery.HelmImportedService, 0, len(input.Releases))
		result.Targets = make([]domaindelivery.HelmImportedTarget, 0, len(input.Releases))
		for _, release := range input.Releases {
			service, err := importHelmApplicationService(tx, application.ID, input, release)
			if err != nil {
				return err
			}
			target, err := importHelmReleaseTarget(tx, bindingID, service, input, release)
			if err != nil {
				return err
			}
			result.Services = append(result.Services, service)
			result.Targets = append(result.Targets, target)
		}
		return touchImportBinding(tx, bindingID)
	})
	if err != nil {
		return domaindelivery.HelmReleaseImportResult{}, referenceConstraintError(err)
	}
	return result, nil
}

func importApplication(tx *gorm.DB, applicationKey, applicationName, source, ownershipMode string) (domaindelivery.KubernetesImportEntityRef, error) {
	id := uuid.NewString()
	now := time.Now().UTC()
	metadata, _ := json.Marshal(map[string]any{"importSource": source, "ownershipMode": ownershipMode})
	insert := tx.Exec(`
		INSERT INTO applications (id, name, app_key, app_group, language, enabled, metadata, created_at, updated_at)
		VALUES (?, ?, ?, 'imported', ?, true, ?, ?, ?)
		ON CONFLICT (app_key) DO NOTHING
	`, id, applicationName, applicationKey, source, string(metadata), now, now)
	if insert.Error != nil {
		return domaindelivery.KubernetesImportEntityRef{}, fmt.Errorf("import application: %w", insert.Error)
	}
	item := domaindelivery.KubernetesImportEntityRef{Created: insert.RowsAffected == 1}
	if err := tx.Raw(`SELECT id, app_key, name FROM applications WHERE app_key = ? LIMIT 1`, applicationKey).Row().Scan(&item.ID, &item.Key, &item.Name); err != nil {
		return domaindelivery.KubernetesImportEntityRef{}, fmt.Errorf("read imported application: %w", err)
	}
	return item, nil
}

func importEnvironment(tx *gorm.DB, environmentKey, environmentName string) (domaindelivery.KubernetesImportEntityRef, error) {
	id := uuid.NewString()
	now := time.Now().UTC()
	insert := tx.Exec(`
		INSERT INTO delivery_environments (id, environment_key, name, stage_level, sort_order, is_production, requires_approval, enabled, created_at, updated_at)
		VALUES (?, ?, ?, 0, 0, false, false, true, ?, ?)
		ON CONFLICT (environment_key) DO NOTHING
	`, id, environmentKey, environmentName, now, now)
	if insert.Error != nil {
		return domaindelivery.KubernetesImportEntityRef{}, fmt.Errorf("import delivery environment: %w", insert.Error)
	}
	item := domaindelivery.KubernetesImportEntityRef{Created: insert.RowsAffected == 1}
	if err := tx.Raw(`SELECT id, environment_key, name FROM delivery_environments WHERE environment_key = ? LIMIT 1`, environmentKey).Row().Scan(&item.ID, &item.Key, &item.Name); err != nil {
		return domaindelivery.KubernetesImportEntityRef{}, fmt.Errorf("read imported delivery environment: %w", err)
	}
	return item, nil
}

func importApplicationEnvironment(tx *gorm.DB, applicationID, environmentID, ownershipMode string) (string, bool, error) {
	id := uuid.NewString()
	now := time.Now().UTC()
	actionKind := "deploy"
	if ownershipMode == "observe_only" {
		actionKind = "observe_only"
	}
	releasePolicy, _ := json.Marshal(map[string]any{"actionKind": actionKind, "requiresApproval": false, "autoRollback": false})
	insert := tx.Exec(`
		INSERT INTO application_environments (id, application_id, environment_id, build_policy, release_policy, resource_selector, created_at, updated_at)
		VALUES (?, ?, ?, '{}', ?, '{}', ?, ?)
		ON CONFLICT (application_id, environment_id) DO NOTHING
	`, id, applicationID, environmentID, string(releasePolicy), now, now)
	if insert.Error != nil {
		return "", false, fmt.Errorf("import application environment: %w", insert.Error)
	}
	if err := tx.Raw(`SELECT id FROM application_environments WHERE application_id = ? AND environment_id = ? LIMIT 1`, applicationID, environmentID).Row().Scan(&id); err != nil {
		return "", false, fmt.Errorf("read imported application environment: %w", err)
	}
	return id, insert.RowsAffected == 1, nil
}

func importApplicationService(tx *gorm.DB, applicationID string, input domaindelivery.KubernetesServiceImportInput, workload domaindelivery.KubernetesWorkloadImportInput) (domaindelivery.KubernetesImportedService, error) {
	if workload.ServiceID != "" {
		service, err := existingImportService(tx, applicationID, workload.ServiceID)
		return domaindelivery.KubernetesImportedService{ID: service.ID, Key: service.Key, Name: service.Name, WorkloadKind: workload.WorkloadKind, WorkloadName: workload.WorkloadName}, err
	}
	serviceKey := domaindelivery.KubernetesImportServiceKey(input.ClusterID, input.Namespace, workload)
	expected := kubernetesImportMetadata(input, workload)
	metadata, _ := json.Marshal(expected)
	id := uuid.NewString()
	now := time.Now().UTC()
	insert := tx.Exec(`
		INSERT INTO application_services (id, application_id, service_key, service_name, service_kind, enabled, metadata, created_at, updated_at)
		VALUES (?, ?, ?, ?, 'kubernetes_workload', true, ?, ?, ?)
		ON CONFLICT (application_id, service_key) DO NOTHING
	`, id, applicationID, serviceKey, workload.WorkloadName, string(metadata), now, now)
	if insert.Error != nil {
		return domaindelivery.KubernetesImportedService{}, fmt.Errorf("import application service %s: %w", serviceKey, insert.Error)
	}
	var rawMetadata []byte
	item := domaindelivery.KubernetesImportedService{WorkloadKind: workload.WorkloadKind, WorkloadName: workload.WorkloadName, Created: insert.RowsAffected == 1}
	if err := tx.Raw(`SELECT id, service_key, service_name, metadata FROM application_services WHERE application_id = ? AND service_key = ? LIMIT 1`, applicationID, serviceKey).Row().Scan(&item.ID, &item.Key, &item.Name, &rawMetadata); err != nil {
		return domaindelivery.KubernetesImportedService{}, fmt.Errorf("read imported application service %s: %w", serviceKey, err)
	}
	if !item.Created && !matchesImportMetadata(rawMetadata, expected, "resourceSource") {
		return domaindelivery.KubernetesImportedService{}, fmt.Errorf("%w: application service %s is already owned by another source", apperrors.ErrConflict, serviceKey)
	}
	return item, nil
}

func importReleaseTarget(tx *gorm.DB, bindingID string, service domaindelivery.KubernetesImportedService, input domaindelivery.KubernetesServiceImportInput, workload domaindelivery.KubernetesWorkloadImportInput) (domaindelivery.KubernetesImportedTarget, error) {
	expected := kubernetesImportMetadata(input, workload)
	expected["serviceId"] = service.ID
	expected["serviceKey"] = service.Key
	item := domaindelivery.KubernetesImportedTarget{ServiceID: service.ID}
	var existingBindingID string
	var rawMetadata []byte
	query := `
		SELECT id, application_environment_id, workload_kind, workload_name, metadata
		FROM release_targets
		WHERE cluster_id = ? AND namespace = ? AND workload_kind = ? AND workload_name = ?
		AND COALESCE(metadata->>'crdName', '') = ?
	`
	args := []any{input.ClusterID, input.Namespace, workload.WorkloadKind, workload.WorkloadName, workload.CRDName}
	if workload.WorkloadKind == "CustomResource" {
		// A CR may be referenced by several applications; it remains owned by its operator.
		query += ` AND application_environment_id = ?`
		args = append(args, bindingID)
	}
	query += `
		ORDER BY created_at ASC
		LIMIT 1
	`
	err := tx.Raw(query, args...).Row().Scan(&item.ID, &existingBindingID, &item.WorkloadKind, &item.WorkloadName, &rawMetadata)
	if err == nil {
		if existingBindingID != bindingID || !matchesImportMetadata(rawMetadata, expected, "resourceSource") {
			return domaindelivery.KubernetesImportedTarget{}, fmt.Errorf("%w: release target %s/%s is already owned by another source", apperrors.ErrConflict, workload.WorkloadKind, workload.WorkloadName)
		}
		item.Source = workload.Source
		return item, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return domaindelivery.KubernetesImportedTarget{}, fmt.Errorf("read imported release target: %w", err)
	}
	metadata, _ := json.Marshal(expected)
	item = domaindelivery.KubernetesImportedTarget{ServiceID: service.ID, ID: uuid.NewString(), WorkloadKind: workload.WorkloadKind, WorkloadName: workload.WorkloadName, Created: true, Source: workload.Source}
	now := time.Now().UTC()
	executorKind, enabled := importTargetExecution(input.OwnershipMode, "k8s_job_runner")
	if err := tx.Exec(`
		INSERT INTO release_targets (id, application_environment_id, cluster_id, namespace, target_kind, executor_kind, workload_kind, workload_name, metadata, enabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, 'k8s_workload', ?, ?, ?, ?, ?, ?, ?)
	`, item.ID, bindingID, input.ClusterID, input.Namespace, executorKind, workload.WorkloadKind, workload.WorkloadName, string(metadata), enabled, now, now).Error; err != nil {
		return domaindelivery.KubernetesImportedTarget{}, fmt.Errorf("import release target %s/%s: %w", workload.WorkloadKind, workload.WorkloadName, err)
	}
	return item, nil
}

func kubernetesImportMetadata(input domaindelivery.KubernetesServiceImportInput, workload domaindelivery.KubernetesWorkloadImportInput) map[string]string {
	metadata := map[string]string{
		"importSource": "kubernetes", "ownershipMode": input.OwnershipMode, "clusterId": input.ClusterID,
		"namespace": input.Namespace, "workloadKind": workload.WorkloadKind, "workloadName": workload.WorkloadName,
	}
	if workload.Source != nil {
		raw, _ := json.Marshal(workload.Source)
		metadata["resourceSource"] = string(raw)
		metadata["resourceUid"] = workload.Source.Resource.UID
		metadata["resourceApiVersion"] = workload.Source.Resource.APIVersion
		metadata["resourceKind"] = workload.Source.Resource.Kind
		metadata["crdName"] = workload.CRDName
	}
	return metadata
}

func matchesImportDestination(expected domaindelivery.ImportDestination, app, env domaindelivery.KubernetesImportEntityRef, bindingID string, bindingCreated bool) bool {
	return matchesImportDestinationEntity(expected.ApplicationID, app.ID, app.Created) &&
		matchesImportDestinationEntity(expected.EnvironmentID, env.ID, env.Created) &&
		matchesImportDestinationEntity(expected.BindingID, bindingID, bindingCreated)
}

func matchesImportDestinationEntity(expected, actual string, created bool) bool {
	if created {
		return expected == ""
	}
	return expected != "" && expected == actual
}

func importHelmApplicationService(tx *gorm.DB, applicationID string, input domaindelivery.HelmReleaseImportInput, release domaindelivery.HelmReleaseImportItem) (domaindelivery.HelmImportedService, error) {
	if release.ServiceID != "" {
		service, err := existingImportService(tx, applicationID, release.ServiceID)
		return domaindelivery.HelmImportedService{ID: service.ID, Key: service.Key, Name: service.Name, ReleaseName: release.ReleaseName}, err
	}
	serviceKey := "helm-" + release.ReleaseName
	expected := helmImportMetadata(input, release)
	metadata, _ := json.Marshal(expected)
	id := uuid.NewString()
	now := time.Now().UTC()
	insert := tx.Exec(`
		INSERT INTO application_services (id, application_id, service_key, service_name, service_kind, enabled, metadata, created_at, updated_at)
		VALUES (?, ?, ?, ?, 'helm_release', true, ?, ?, ?)
		ON CONFLICT (application_id, service_key) DO NOTHING
	`, id, applicationID, serviceKey, release.ReleaseName, string(metadata), now, now)
	if insert.Error != nil {
		return domaindelivery.HelmImportedService{}, fmt.Errorf("import Helm application service %s: %w", serviceKey, insert.Error)
	}
	var rawMetadata []byte
	item := domaindelivery.HelmImportedService{ReleaseName: release.ReleaseName, Created: insert.RowsAffected == 1}
	if err := tx.Raw(`SELECT id, service_key, service_name, metadata FROM application_services WHERE application_id = ? AND service_key = ? LIMIT 1`, applicationID, serviceKey).Row().Scan(&item.ID, &item.Key, &item.Name, &rawMetadata); err != nil {
		return domaindelivery.HelmImportedService{}, fmt.Errorf("read imported Helm application service %s: %w", serviceKey, err)
	}
	if !item.Created && !matchesImportMetadata(rawMetadata, expected, "ownershipMode", "revision", "status", "chart", "appVersion", "storageDriver") {
		return domaindelivery.HelmImportedService{}, fmt.Errorf("%w: application service %s is already owned by another source", apperrors.ErrConflict, serviceKey)
	}
	if !item.Created {
		if err := tx.Exec(`UPDATE application_services SET metadata = ?, updated_at = ? WHERE id = ?`, string(metadata), now, item.ID).Error; err != nil {
			return domaindelivery.HelmImportedService{}, fmt.Errorf("update imported Helm application service %s: %w", serviceKey, err)
		}
	}
	return item, nil
}

func importHelmReleaseTarget(tx *gorm.DB, bindingID string, service domaindelivery.HelmImportedService, input domaindelivery.HelmReleaseImportInput, release domaindelivery.HelmReleaseImportItem) (domaindelivery.HelmImportedTarget, error) {
	expected := helmImportMetadata(input, release)
	expected["serviceId"] = service.ID
	expected["serviceKey"] = service.Key
	item := domaindelivery.HelmImportedTarget{ServiceID: service.ID}
	var existingBindingID string
	var rawMetadata []byte
	err := tx.Raw(`
		SELECT id, application_environment_id, workload_name, metadata
		FROM release_targets
		WHERE cluster_id = ? AND namespace = ? AND workload_kind = 'HelmRelease' AND workload_name = ?
		ORDER BY created_at ASC
		LIMIT 1
	`, input.ClusterID, input.Namespace, release.ReleaseName).Row().Scan(&item.ID, &existingBindingID, &item.ReleaseName, &rawMetadata)
	executorKind, enabled := importTargetExecution(input.OwnershipMode, "helm_sdk")
	metadata, _ := json.Marshal(expected)
	if err == nil {
		if release.ServiceID != "" {
			var existing map[string]any
			if json.Unmarshal(rawMetadata, &existing) != nil || existing["ownershipMode"] != input.OwnershipMode {
				return domaindelivery.HelmImportedTarget{}, fmt.Errorf("%w: association cannot change Helm publication control", apperrors.ErrConflict)
			}
		}
		if existingBindingID != bindingID || !matchesImportMetadata(rawMetadata, expected, "ownershipMode", "revision", "status", "chart", "appVersion", "storageDriver") {
			return domaindelivery.HelmImportedTarget{}, fmt.Errorf("%w: Helm release target %s is already owned by another source", apperrors.ErrConflict, release.ReleaseName)
		}
		if updateErr := tx.Exec(`UPDATE release_targets SET executor_kind = ?, metadata = ?, enabled = ?, updated_at = ? WHERE id = ?`, executorKind, string(metadata), enabled, time.Now().UTC(), item.ID).Error; updateErr != nil {
			return domaindelivery.HelmImportedTarget{}, fmt.Errorf("update imported Helm release target %s: %w", release.ReleaseName, updateErr)
		}
		return item, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return domaindelivery.HelmImportedTarget{}, fmt.Errorf("read imported Helm release target: %w", err)
	}
	item = domaindelivery.HelmImportedTarget{ServiceID: service.ID, ID: uuid.NewString(), ReleaseName: release.ReleaseName, Created: true}
	now := time.Now().UTC()
	if err := tx.Exec(`
		INSERT INTO release_targets (id, application_environment_id, cluster_id, namespace, target_kind, executor_kind, workload_kind, workload_name, metadata, enabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, 'helm_release', ?, 'HelmRelease', ?, ?, ?, ?, ?)
	`, item.ID, bindingID, input.ClusterID, input.Namespace, executorKind, release.ReleaseName, string(metadata), enabled, now, now).Error; err != nil {
		return domaindelivery.HelmImportedTarget{}, fmt.Errorf("import Helm release target %s: %w", release.ReleaseName, err)
	}
	return item, nil
}

func helmImportMetadata(input domaindelivery.HelmReleaseImportInput, release domaindelivery.HelmReleaseImportItem) map[string]string {
	return map[string]string{
		"importSource": "helm", "ownershipMode": input.OwnershipMode, "clusterId": input.ClusterID,
		"namespace": input.Namespace, "releaseName": release.ReleaseName, "revision": release.Revision,
		"status": release.Status, "chart": release.Chart, "appVersion": release.AppVersion, "storageDriver": release.StorageDriver,
	}
}

func matchesImportMetadata(raw []byte, expected map[string]string, ignoredKeys ...string) bool {
	var actual map[string]any
	if json.Unmarshal(raw, &actual) != nil {
		return false
	}
	ignored := make(map[string]struct{}, len(ignoredKeys))
	for _, key := range ignoredKeys {
		ignored[key] = struct{}{}
	}
	for key, value := range expected {
		if _, ok := ignored[key]; ok {
			continue
		}
		if actual[key] != value {
			return false
		}
	}
	return true
}

func importTargetExecution(ownershipMode, managedExecutor string) (string, bool) {
	if ownershipMode == "managed" {
		return managedExecutor, true
	}
	return "observe_only", false
}

func (r *Repository) ListReleaseBundles(ctx context.Context, filter domaindelivery.ReleaseBundleFilter) ([]domaindelivery.ReleaseBundle, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	offset := max(filter.Offset, 0)
	query := `
		SELECT id, application_id, application_environment_id, version, source_type, status, artifact_ref, artifact_digest, metadata, created_at, updated_at
		FROM release_bundles
	`
	args := []any{}
	clauses := make([]string, 0, 3)
	if value := strings.TrimSpace(filter.ApplicationID); value != "" {
		clauses = append(clauses, "application_id = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.ApplicationEnvironmentID); value != "" {
		clauses = append(clauses, "application_environment_id = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.Status); value != "" {
		clauses = append(clauses, "status = ?")
		args = append(args, value)
	}
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	rows, err := dbtx.DB(ctx, r.db).Raw(query, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("query release bundles: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]domaindelivery.ReleaseBundle, 0, limit)
	for rows.Next() {
		item, scanErr := scanReleaseBundle(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// ListLatestReleaseBundlesForApplications returns the newest bundle per
// application environment and the newest application-level bundle for every
// requested application in one bounded query. Callers select the value that
// matches a binding, falling back to the application row exactly like
// latestBundleForBinding.
func (r *Repository) ListLatestReleaseBundlesForApplications(ctx context.Context, applicationIDs []string) ([]domaindelivery.ReleaseBundle, error) {
	applicationIDs = uniqueApplicationIDs(applicationIDs)
	if len(applicationIDs) == 0 {
		return []domaindelivery.ReleaseBundle{}, nil
	}
	rows, err := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, application_id, application_environment_id, version, source_type, status, artifact_ref, artifact_digest, metadata, created_at, updated_at
		FROM (
			SELECT id, application_id, application_environment_id, version, source_type, status, artifact_ref, artifact_digest, metadata, created_at, updated_at,
			       ROW_NUMBER() OVER (PARTITION BY application_id, COALESCE(NULLIF(BTRIM(application_environment_id), ''), '__app__') ORDER BY created_at DESC, id DESC) AS rn_binding,
			       ROW_NUMBER() OVER (PARTITION BY application_id ORDER BY created_at DESC, id DESC) AS rn_app
			FROM release_bundles
			WHERE application_id IN ?
		) latest
		WHERE rn_binding = 1 OR rn_app = 1
		ORDER BY application_id, created_at DESC, id DESC
	`, applicationIDs).Rows()
	if err != nil {
		return nil, fmt.Errorf("query latest release bundles: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]domaindelivery.ReleaseBundle, 0, len(applicationIDs)*2)
	for rows.Next() {
		item, scanErr := scanReleaseBundle(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) GetReleaseBundle(ctx context.Context, id string) (domaindelivery.ReleaseBundle, error) {
	return r.getReleaseBundle(ctx, id, false)
}

func (r *Repository) GetReleaseBundleForUpdate(ctx context.Context, id string) (domaindelivery.ReleaseBundle, error) {
	if _, ok := dbtx.Bound(ctx, r.db); !ok {
		return domaindelivery.ReleaseBundle{}, fmt.Errorf("release bundle update requires a transaction")
	}
	return r.getReleaseBundle(ctx, id, true)
}

func (r *Repository) getReleaseBundle(ctx context.Context, id string, lock bool) (domaindelivery.ReleaseBundle, error) {
	query := `
		SELECT id, application_id, application_environment_id, version, source_type, status, artifact_ref, artifact_digest, metadata, created_at, updated_at
		FROM release_bundles
		WHERE id = ?
		LIMIT 1
	`
	if lock {
		query += " FOR UPDATE"
	}
	return scanReleaseBundleRow(dbtx.DB(ctx, r.db).Raw(query, strings.TrimSpace(id)).Row())
}

func (r *Repository) CreateReleaseBundle(ctx context.Context, item domaindelivery.ReleaseBundle) (domaindelivery.ReleaseBundle, error) {
	if _, ok := domainworkflow.NodeExecutionFrom(ctx); ok {
		return r.createDeliveryBundle(ctx, item)
	}
	return r.createReleaseBundle(ctx, item)
}

func (r *Repository) createReleaseBundle(ctx context.Context, item domaindelivery.ReleaseBundle) (domaindelivery.ReleaseBundle, error) {
	payload, err := json.Marshal(item.Metadata)
	if err != nil {
		return domaindelivery.ReleaseBundle{}, fmt.Errorf("marshal release bundle metadata: %w", err)
	}
	if err := dbtx.DB(ctx, r.db).Exec(`
		INSERT INTO release_bundles (id, application_id, application_environment_id, version, source_type, status, artifact_ref, artifact_digest, metadata, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, item.ID, item.ApplicationID, nullableString(item.ApplicationEnvironmentID), item.Version, item.SourceType, item.Status, nullableString(item.ArtifactRef), nullableString(item.ArtifactDigest), string(payload), item.CreatedAt, item.UpdatedAt).Error; err != nil {
		return domaindelivery.ReleaseBundle{}, fmt.Errorf("create release bundle: %w", err)
	}
	return item, nil
}

func (r *Repository) UpdateReleaseBundle(ctx context.Context, item domaindelivery.ReleaseBundle) (domaindelivery.ReleaseBundle, error) {
	payload, err := json.Marshal(item.Metadata)
	if err != nil {
		return domaindelivery.ReleaseBundle{}, fmt.Errorf("marshal release bundle metadata: %w", err)
	}
	result := dbtx.DB(ctx, r.db).Exec(`
		UPDATE release_bundles
		SET status = ?, artifact_ref = ?, artifact_digest = ?, metadata = ?, updated_at = ?
		WHERE id = ?
	`, item.Status, nullableString(item.ArtifactRef), nullableString(item.ArtifactDigest), string(payload), item.UpdatedAt, item.ID)
	if result.Error != nil {
		return domaindelivery.ReleaseBundle{}, fmt.Errorf("update release bundle: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return domaindelivery.ReleaseBundle{}, ErrNotFound
	}
	return item, nil
}

func (r *Repository) ListExecutionTasks(ctx context.Context, filter domaindelivery.ExecutionTaskFilter) ([]domaindelivery.ExecutionTask, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	query := `
		SELECT id, release_bundle_id, COALESCE(application_id,''), application_environment_id, task_kind, provider_kind, target_kind, status, queue_key, lock_key,
		       max_retries, attempt_count, timeout_seconds, callback_token, claimed_by_agent_id, runtime_endpoint, runtime_cluster_id, stop_transport, secret_refs, secret_principal, secret_target, payload, result, started_at, last_heartbeat_at, last_runtime_seen_at, finished_at, created_at, updated_at, required_runner_labels
		FROM execution_tasks
	`
	args := []any{}
	clauses := make([]string, 0, 5)
	if value := strings.TrimSpace(filter.QueueKey); value != "" {
		clauses = append(clauses, "queue_key = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.ApplicationID); value != "" {
		clauses = append(clauses, "application_id = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.ApplicationEnvironmentID); value != "" {
		clauses = append(clauses, "application_environment_id = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.ReleaseBundleID); value != "" {
		clauses = append(clauses, "release_bundle_id = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.Status); value != "" {
		clauses = append(clauses, "status = ?")
		args = append(args, value)
	}
	if len(filter.TaskKinds) > 0 {
		clauses = append(clauses, "task_kind IN ?")
		args = append(args, filter.TaskKinds)
	}
	if value := strings.TrimSpace(filter.ProviderKind); value != "" {
		clauses = append(clauses, "provider_kind = ?")
		args = append(args, value)
	}
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`
	args = append(args, limit, max(filter.Offset, 0))
	rows, err := dbtx.DB(ctx, r.db).Raw(query, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("query execution tasks: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]domaindelivery.ExecutionTask, 0, limit)
	for rows.Next() {
		item, scanErr := scanExecutionTaskRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// ListLatestExecutionTasksForApplications mirrors
// latestExecutionTaskForBinding with one windowed query: the newest task per
// application environment plus the newest application-level task per app.
func (r *Repository) ListLatestExecutionTasksForApplications(ctx context.Context, applicationIDs []string) ([]domaindelivery.ExecutionTask, error) {
	applicationIDs = uniqueApplicationIDs(applicationIDs)
	if len(applicationIDs) == 0 {
		return []domaindelivery.ExecutionTask{}, nil
	}
	rows, err := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, release_bundle_id, COALESCE(application_id,''), application_environment_id, task_kind, provider_kind, target_kind, status, queue_key, lock_key,
		       max_retries, attempt_count, timeout_seconds, callback_token, claimed_by_agent_id, runtime_endpoint, runtime_cluster_id, stop_transport, secret_refs, secret_principal, secret_target, payload, result, started_at, last_heartbeat_at, last_runtime_seen_at, finished_at, created_at, updated_at, required_runner_labels
		FROM (
			SELECT id, release_bundle_id, COALESCE(application_id,'') AS application_id, application_environment_id, task_kind, provider_kind, target_kind, status, queue_key, lock_key,
			       max_retries, attempt_count, timeout_seconds, callback_token, claimed_by_agent_id, runtime_endpoint, runtime_cluster_id, stop_transport, secret_refs, secret_principal, secret_target, payload, result, started_at, last_heartbeat_at, last_runtime_seen_at, finished_at, created_at, updated_at, required_runner_labels,
			       ROW_NUMBER() OVER (PARTITION BY application_id, COALESCE(NULLIF(BTRIM(application_environment_id), ''), '__app__') ORDER BY created_at DESC, id DESC) AS rn_binding,
			       ROW_NUMBER() OVER (PARTITION BY application_id ORDER BY created_at DESC, id DESC) AS rn_app
			FROM execution_tasks
			WHERE application_id IN ?
		) latest
		WHERE rn_binding = 1 OR rn_app = 1
		ORDER BY application_id, created_at DESC, id DESC
	`, applicationIDs).Rows()
	if err != nil {
		return nil, fmt.Errorf("query latest execution tasks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]domaindelivery.ExecutionTask, 0, len(applicationIDs)*2)
	for rows.Next() {
		item, scanErr := scanExecutionTaskRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func uniqueApplicationIDs(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func (r *Repository) GetExecutionTask(ctx context.Context, id string) (domaindelivery.ExecutionTask, error) {
	return r.getExecutionTask(ctx, id, false)
}

func (r *Repository) getExecutionTask(ctx context.Context, id string, lock bool) (domaindelivery.ExecutionTask, error) {
	query := `
		SELECT id, release_bundle_id, COALESCE(application_id,''), application_environment_id, task_kind, provider_kind, target_kind, status, queue_key, lock_key,
		       max_retries, attempt_count, timeout_seconds, callback_token, claimed_by_agent_id, runtime_endpoint, runtime_cluster_id, stop_transport, secret_refs, secret_principal, secret_target, payload, result, started_at, last_heartbeat_at, last_runtime_seen_at, finished_at, created_at, updated_at, required_runner_labels
		FROM execution_tasks
		WHERE id = ?
		LIMIT 1
	`
	if lock {
		query += " FOR UPDATE"
	}
	return scanExecutionTaskRow(dbtx.DB(ctx, r.db).Raw(query, strings.TrimSpace(id)).Row())
}

func (r *Repository) GetExecutionTaskByCallbackToken(ctx context.Context, token string) (domaindelivery.ExecutionTask, error) {
	return r.getExecutionTaskByCallbackToken(ctx, token, false)
}

func (r *Repository) getExecutionTaskByCallbackToken(ctx context.Context, token string, lock bool) (domaindelivery.ExecutionTask, error) {
	query := `
		SELECT id, release_bundle_id, COALESCE(application_id,''), application_environment_id, task_kind, provider_kind, target_kind, status, queue_key, lock_key,
		       max_retries, attempt_count, timeout_seconds, callback_token, claimed_by_agent_id, runtime_endpoint, runtime_cluster_id, stop_transport, secret_refs, secret_principal, secret_target, payload, result, started_at, last_heartbeat_at, last_runtime_seen_at, finished_at, created_at, updated_at, required_runner_labels
		FROM execution_tasks
		WHERE callback_token = ?
		LIMIT 1
	`
	if lock {
		query += " FOR UPDATE"
	}
	return scanExecutionTaskRow(dbtx.DB(ctx, r.db).Raw(query, strings.TrimSpace(token)).Row())
}

func (r *Repository) ClaimExecutionTask(ctx context.Context, providerKinds []string, agentID, runtimeEndpoint string) (domaindelivery.ExecutionTask, error) {
	return r.ClaimExecutionTaskWithLabels(ctx, providerKinds, agentID, runtimeEndpoint, nil)
}

func (r *Repository) ClaimExecutionTaskWithLabels(ctx context.Context, providerKinds []string, agentID, runtimeEndpoint string, runnerLabels map[string]string) (domaindelivery.ExecutionTask, error) {
	if len(providerKinds) == 0 {
		return domaindelivery.ExecutionTask{}, ErrNotFound
	}
	if err := authorizeRadiusClaimProviders(ctx, providerKinds, agentID); err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	privateExecutor, proxyExecutor, err := authorizeExecutionClaimProviders(ctx, providerKinds, agentID)
	if err != nil {
		return domaindelivery.ExecutionTask{}, err
	}

	_, labels, err := executionRunnerLabelsJSON(runnerLabels)
	if err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	var task domaindelivery.ExecutionTask
	err = dbtx.DB(ctx, r.db).Transaction(func(tx *gorm.DB) error {
		row := tx.Raw(`
			SELECT id, release_bundle_id, COALESCE(application_id,''), application_environment_id, task_kind, provider_kind, target_kind, status, queue_key, lock_key,
			       max_retries, attempt_count, timeout_seconds, callback_token, claimed_by_agent_id, runtime_endpoint, runtime_cluster_id, stop_transport, secret_refs, secret_principal, secret_target, payload, result, started_at, last_heartbeat_at, last_runtime_seen_at, finished_at, created_at, updated_at, required_runner_labels
			FROM execution_tasks
			WHERE status = 'queued' AND provider_kind IN ?
			  AND (provider_kind NOT LIKE 'outpost_runtime.%' OR provider_kind = ?)
 AND (provider_kind NOT LIKE 'proxy_deployment.%' OR provider_kind = ?)
 AND (provider_kind NOT LIKE 'radius_deployment.%' OR provider_kind = ?)
			  AND provider_kind NOT LIKE 'external_pipeline.%'
			  AND (provider_kind NOT LIKE 'vm_ssh.%' OR payload->>'executionAgentId' = ?)
			  AND (COALESCE(required_runner_labels, '{}'::jsonb) = '{}'::jsonb OR required_runner_labels <@ ?::jsonb)
			  AND (COALESCE(payload->>'workflowScope', '') <> 'delivery_batch' OR EXISTS (
				SELECT 1 FROM workflow_runs wr WHERE wr.id = execution_tasks.payload->>'workflowRunId'
				AND wr.scope = 'delivery_batch' AND wr.stop_reason = ''
				AND wr.status NOT IN ('completed', 'partially_completed', 'failed', 'canceled', 'canceling')))
			ORDER BY created_at ASC
			LIMIT 1
			FOR UPDATE SKIP LOCKED
		`, providerKinds, "outpost_runtime."+privateExecutor, "proxy_deployment."+proxyExecutor, "radius_deployment."+domaindelivery.RadiusDeploymentClaimExecutor(ctx), strings.TrimSpace(agentID), labels).Row()
		item, scanErr := scanExecutionTaskRow(row)
		if scanErr != nil {
			return fmt.Errorf("claim execution task query: %w", scanErr)
		}
		if err := repoworkflow.LockDeliveryDispatch(ctx, tx, item.Payload); err != nil {
			return err
		}
		now := time.Now().UTC()
		item.Status = "dispatching"
		item.AttemptCount++
		item.StartedAt = &now
		item.LastHeartbeatAt = &now
		item.LastRuntimeSeenAt = &now
		item.ClaimedByAgentID = strings.TrimSpace(agentID)
		item.RuntimeEndpoint = strings.TrimSpace(runtimeEndpoint)
		item.UpdatedAt = now
		item.Result = mergeMaps(item.Result, map[string]any{
			"claimedByAgent":  strings.TrimSpace(agentID),
			"claimedAt":       now.Format(time.RFC3339),
			"runtimeEndpoint": strings.TrimSpace(runtimeEndpoint),
		})
		payload, marshalErr := json.Marshal(item.Payload)
		if marshalErr != nil {
			return fmt.Errorf("marshal claimed execution task payload: %w", marshalErr)
		}
		result, marshalErr := json.Marshal(item.Result)
		if marshalErr != nil {
			return fmt.Errorf("marshal claimed execution task result: %w", marshalErr)
		}
		update := tx.Exec(`
			UPDATE execution_tasks
			SET status = ?, attempt_count = ?, claimed_by_agent_id = ?, runtime_endpoint = ?, last_runtime_seen_at = ?, payload = ?, result = ?, started_at = ?, last_heartbeat_at = ?, updated_at = ?
			WHERE id = ?
		`, item.Status, item.AttemptCount, nullableString(item.ClaimedByAgentID), nullableString(item.RuntimeEndpoint), item.LastRuntimeSeenAt, string(payload), string(result), item.StartedAt, item.LastHeartbeatAt, item.UpdatedAt, item.ID)
		if update.Error != nil {
			return fmt.Errorf("claim execution task update: %w", update.Error)
		}
		task = item
		return nil
	})
	if errors.Is(err, ErrNotFound) {
		return domaindelivery.ExecutionTask{}, ErrNotFound
	}
	if err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	return task, nil
}

// authorizeExecutionClaimProviders keeps installation-bound claims out of other
// provider namespaces before the queue transaction starts.
func authorizeExecutionClaimProviders(ctx context.Context, providerKinds []string, agentID string) (string, string, error) {
	proxyExecutor := domaindelivery.ProxyDeploymentClaimExecutor(ctx)
	if proxyExecutor != "" && (domaindelivery.OutpostRuntimeClaimExecutor(ctx) != "" || len(providerKinds) != 1 || providerKinds[0] != "proxy_deployment."+proxyExecutor || agentID != proxyExecutor) {
		return "", "", apperrors.ErrAccessDenied
	}
	for _, kind := range providerKinds {
		if strings.HasPrefix(kind, "proxy_deployment.") && proxyExecutor == "" {
			return "", "", apperrors.ErrAccessDenied
		}
	}
	privateExecutor := domaindelivery.OutpostRuntimeClaimExecutor(ctx)
	if privateExecutor != "" && (len(providerKinds) != 1 || providerKinds[0] != "outpost_runtime."+privateExecutor || agentID != privateExecutor) {
		return "", "", apperrors.ErrAccessDenied
	}
	for _, kind := range providerKinds {
		if strings.HasPrefix(kind, "outpost_runtime.") && privateExecutor == "" {
			return "", "", apperrors.ErrAccessDenied
		}
	}

	return privateExecutor, proxyExecutor, nil
}

func (r *Repository) CreateExecutionTask(ctx context.Context, item domaindelivery.ExecutionTask) (domaindelivery.ExecutionTask, error) {
	if _, ok := domainworkflow.NodeExecutionFrom(ctx); ok {
		return r.createDeliveryTask(ctx, item)
	}
	if err := r.rejectUnscopedDeliveryTask(ctx, item); err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	if item.TaskKind == "helm_apply" {
		return r.createHelmTask(ctx, item)
	}
	return r.createExecutionTask(ctx, item)
}

func (r *Repository) createExecutionTask(ctx context.Context, item domaindelivery.ExecutionTask) (domaindelivery.ExecutionTask, error) {
	if execution, ok := domainsecret.ExecutionContextFrom(ctx); ok {
		item.SecretRefs = execution.References
		item.SecretPrincipal = execution.Principal
		item.SecretTarget = execution.Target
	}
	secretRefs, err := json.Marshal(item.SecretRefs)
	if err != nil {
		return domaindelivery.ExecutionTask{}, fmt.Errorf("marshal execution task secret refs: %w", err)
	}
	secretPrincipal, err := marshalExecutionPrincipal(item)
	if err != nil {
		return domaindelivery.ExecutionTask{}, fmt.Errorf("marshal execution task secret principal: %w", err)
	}
	secretTarget, err := json.Marshal(item.SecretTarget)
	if err != nil {
		return domaindelivery.ExecutionTask{}, fmt.Errorf("marshal execution task secret target: %w", err)
	}
	payload, err := json.Marshal(item.Payload)
	if err != nil {
		return domaindelivery.ExecutionTask{}, fmt.Errorf("marshal execution task payload: %w", err)
	}
	result, err := json.Marshal(item.Result)
	if err != nil {
		return domaindelivery.ExecutionTask{}, fmt.Errorf("marshal execution task result: %w", err)
	}
	normalizedLabels, labels, err := executionRunnerLabelsJSON(item.RequiredRunnerLabels)
	if err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	item.RequiredRunnerLabels = normalizedLabels
	if err := dbtx.DB(ctx, r.db).Exec(`
		INSERT INTO execution_tasks (id, release_bundle_id, application_id, application_environment_id, task_kind, provider_kind, target_kind, status, queue_key, lock_key, max_retries, attempt_count, timeout_seconds, callback_token, claimed_by_agent_id, runtime_endpoint, runtime_cluster_id, stop_transport, secret_refs, secret_principal, secret_target, payload, result, started_at, last_heartbeat_at, last_runtime_seen_at, finished_at, created_at, updated_at, required_runner_labels)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?::jsonb)
	`, item.ID, nullableString(item.ReleaseBundleID), nullableString(item.ApplicationID), nullableString(item.ApplicationEnvironmentID), item.TaskKind, item.ProviderKind, item.TargetKind, item.Status, nullableString(item.QueueKey), nullableString(item.LockKey), item.MaxRetries, item.AttemptCount, item.TimeoutSeconds, nullableString(item.CallbackToken), nullableString(item.ClaimedByAgentID), nullableString(item.RuntimeEndpoint), nullableString(item.RuntimeClusterID), nullableString(item.StopTransport), string(secretRefs), string(secretPrincipal), string(secretTarget), string(payload), string(result), item.StartedAt, item.LastHeartbeatAt, item.LastRuntimeSeenAt, item.FinishedAt, item.CreatedAt, item.UpdatedAt, labels).Error; err != nil {
		return domaindelivery.ExecutionTask{}, fmt.Errorf("create execution task: %w", err)
	}
	return item, nil
}

func executionRunnerLabelsJSON(labels map[string]string) (map[string]string, string, error) {
	normalized := make(map[string]string, len(labels))
	for key, value := range labels {
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if key == "" || value == "" {
			continue
		}
		if other, exists := normalized[key]; exists && other != value {
			return nil, "", fmt.Errorf("%w: conflicting runner label values for %q", apperrors.ErrInvalidArgument, key)
		}
		normalized[key] = value
	}
	raw, err := json.Marshal(normalized)
	if err != nil {
		return nil, "", fmt.Errorf("marshal runner labels: %w", err)
	}
	return normalized, string(raw), nil
}

func (r *Repository) UpdateExecutionTask(ctx context.Context, item domaindelivery.ExecutionTask) (domaindelivery.ExecutionTask, error) {
	if item.TaskKind == "vm_ssh_command" {
		var updated domaindelivery.ExecutionTask
		err := dbtx.Within(ctx, r.db, func(txCtx context.Context) error {
			if err := r.lockSSHExecutionTask(txCtx, item.ID); err != nil {
				return err
			}
			current, err := r.GetExecutionTask(txCtx, item.ID)
			if err != nil {
				return err
			}
			switch current.Status {
			case "completed", "failed", "canceled", "callback_timeout":
				updated = current
				return nil
			}
			if item.Status == "failed" && item.AttemptCount == 0 && current.Status != "queued" {
				updated = current
				return nil
			}
			if item.AttemptCount < current.AttemptCount {
				item.AttemptCount = current.AttemptCount
			}
			updated, err = r.updateExecutionTask(txCtx, item, false)
			return err
		})
		return updated, err
	}
	if domaindelivery.RequiresStopConfirmation(item) {
		return r.updateDeliveryTask(ctx, item)
	}
	return r.updateExecutionTask(ctx, item, false)
}

func (r *Repository) updateExecutionTask(ctx context.Context, item domaindelivery.ExecutionTask, deliveryLocked bool) (domaindelivery.ExecutionTask, error) {
	payload, err := json.Marshal(item.Payload)
	if err != nil {
		return domaindelivery.ExecutionTask{}, fmt.Errorf("marshal execution task payload: %w", err)
	}
	result, err := json.Marshal(item.Result)
	if err != nil {
		return domaindelivery.ExecutionTask{}, fmt.Errorf("marshal execution task result: %w", err)
	}
	query := `
		UPDATE execution_tasks
		SET status = ?, max_retries = ?, attempt_count = ?, timeout_seconds = ?, callback_token = ?, claimed_by_agent_id = ?, runtime_endpoint = ?, runtime_cluster_id = ?, stop_transport = ?, payload = ?, result = ?, started_at = ?, last_heartbeat_at = ?, last_runtime_seen_at = ?, finished_at = ?, updated_at = ?
		WHERE id = ?`
	if item.TaskKind == "vm_ssh_command" && item.Status == "failed" && item.AttemptCount == 0 {
		query += " AND status='queued' AND attempt_count=0"
	}
	if !deliveryLocked {
		query += ` AND COALESCE(payload->>'workflowScope', '') <> 'delivery_batch'`
	}
	args := []any{item.Status, item.MaxRetries, item.AttemptCount, item.TimeoutSeconds, nullableString(item.CallbackToken), nullableString(item.ClaimedByAgentID), nullableString(item.RuntimeEndpoint), nullableString(item.RuntimeClusterID), nullableString(item.StopTransport), string(payload), string(result), item.StartedAt, item.LastHeartbeatAt, item.LastRuntimeSeenAt, item.FinishedAt, item.UpdatedAt, item.ID}
	if domaindelivery.IsPrivateRuntimeTask(item) {
		query += ` AND task_kind=? AND provider_kind=? AND status NOT IN ('completed','failed','canceled','callback_timeout')`
		args = append(args, item.TaskKind, item.ProviderKind)
		if item.Status == "callback_timeout" {
			query += ` AND callback_token IS NOT DISTINCT FROM ? AND last_heartbeat_at IS NOT DISTINCT FROM ?`
			args = append(args, nullableString(item.CallbackToken), item.LastHeartbeatAt)
		}
	}
	res := dbtx.DB(ctx, r.db).Exec(query, args...)
	if res.Error != nil {
		return domaindelivery.ExecutionTask{}, fmt.Errorf("update execution task: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return domaindelivery.ExecutionTask{}, ErrNotFound
	}
	return item, nil
}

func (r *Repository) CreateExecutionLog(ctx context.Context, item domaindelivery.ExecutionLog) error {
	payload, err := json.Marshal(item.Metadata)
	if err != nil {
		return fmt.Errorf("marshal execution log metadata: %w", err)
	}
	if err := dbtx.DB(ctx, r.db).Exec(`
		INSERT INTO execution_logs (id, execution_task_id, log_level, message, metadata, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, item.ID, item.ExecutionTaskID, item.LogLevel, item.Message, string(payload), item.CreatedAt).Error; err != nil {
		return fmt.Errorf("create execution log: %w", err)
	}
	return nil
}

func (r *Repository) ListExecutionLogs(ctx context.Context, taskID string, limit int) ([]domaindelivery.ExecutionLog, error) {
	if limit <= 0 {
		limit = 200
	}
	if limit > 1000 {
		limit = 1000
	}
	rows, err := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, execution_task_id, log_level, message, metadata, created_at
		FROM execution_logs
		WHERE execution_task_id = ?
		ORDER BY created_at ASC
		LIMIT ?
	`, strings.TrimSpace(taskID), limit).Rows()
	if err != nil {
		return nil, fmt.Errorf("query execution logs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]domaindelivery.ExecutionLog, 0, limit)
	for rows.Next() {
		item, scanErr := scanExecutionLog(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) CreateExecutionCallback(ctx context.Context, item domaindelivery.ExecutionCallback) error {
	payload, err := json.Marshal(item.Payload)
	if err != nil {
		return fmt.Errorf("marshal execution callback payload: %w", err)
	}
	if err := dbtx.DB(ctx, r.db).Exec(`
		INSERT INTO execution_callbacks (id, execution_task_id, provider_kind, status, payload, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, item.ID, item.ExecutionTaskID, item.ProviderKind, item.Status, string(payload), item.CreatedAt).Error; err != nil {
		return fmt.Errorf("create execution callback: %w", err)
	}
	return nil
}

func (r *Repository) CreateUploadTicket(ctx context.Context, ticket domaindelivery.ArtifactUploadTicket) (domaindelivery.ArtifactUploadTicket, error) {
	result := dbtx.DB(ctx, r.db).Exec(`
		INSERT INTO delivery_artifact_upload_tickets (`+uploadTicketColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, ticket.ID, ticket.ExecutionTaskID, ticket.ExecutionAttempt, ticket.ReleaseBundleID, ticket.ArtifactKind,
		ticket.RelativePath, ticket.ContentType, ticket.MaxBytes, ticket.TokenHash, ticket.Status, ticket.StorageKey,
		ticket.SHA256, ticket.SizeBytes, ticket.ArtifactID, ticket.ExpiresAt, ticket.CompletedAt, ticket.CreatedAt)
	if result.Error != nil {
		return domaindelivery.ArtifactUploadTicket{}, fmt.Errorf("insert artifact upload ticket: %w", result.Error)
	}
	return ticket, nil
}

func (r *Repository) GetUploadTicket(ctx context.Context, id string) (domaindelivery.ArtifactUploadTicket, error) {
	row := dbtx.DB(ctx, r.db).Raw(`SELECT `+uploadTicketColumns+` FROM delivery_artifact_upload_tickets WHERE id = ?`, id).Row()
	var ticket domaindelivery.ArtifactUploadTicket
	err := row.Scan(&ticket.ID, &ticket.ExecutionTaskID, &ticket.ExecutionAttempt, &ticket.ReleaseBundleID,
		&ticket.ArtifactKind, &ticket.RelativePath, &ticket.ContentType, &ticket.MaxBytes, &ticket.TokenHash,
		&ticket.Status, &ticket.StorageKey, &ticket.SHA256, &ticket.SizeBytes, &ticket.ArtifactID,
		&ticket.ExpiresAt, &ticket.CompletedAt, &ticket.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domaindelivery.ArtifactUploadTicket{}, ErrNotFound
	}
	if err != nil {
		return domaindelivery.ArtifactUploadTicket{}, fmt.Errorf("scan artifact upload ticket: %w", err)
	}
	return ticket, nil
}

func (r *Repository) CompleteUploadTicket(ctx context.Context, ticket domaindelivery.ArtifactUploadTicket) (domaindelivery.ArtifactUploadTicket, error) {
	if ticket.CompletedAt == nil {
		now := time.Now().UTC()
		ticket.CompletedAt = &now
	}
	result := dbtx.DB(ctx, r.db).Exec(`
		UPDATE delivery_artifact_upload_tickets SET
			status = 'completed', storage_key = ?, sha256 = ?, size_bytes = ?, artifact_id = ?, completed_at = ?
		WHERE id = ? AND status = 'issued'
	`, ticket.StorageKey, ticket.SHA256, ticket.SizeBytes, ticket.ArtifactID, ticket.CompletedAt, ticket.ID)
	if result.Error != nil {
		return domaindelivery.ArtifactUploadTicket{}, fmt.Errorf("complete artifact upload ticket: %w", result.Error)
	}
	if result.RowsAffected != 1 {
		return domaindelivery.ArtifactUploadTicket{}, fmt.Errorf("%w: artifact upload ticket is no longer issued", apperrors.ErrConflict)
	}
	ticket.Status = domaindelivery.UploadTicketStatusCompleted
	return ticket, nil
}

func (r *Repository) ListExecutionArtifacts(ctx context.Context, taskID string) ([]domaindelivery.ExecutionArtifact, error) {
	return r.ListArtifacts(ctx, domaindelivery.ArtifactFilter{ExecutionTaskID: strings.TrimSpace(taskID), Limit: 500})
}

func (r *Repository) ListExecutionArtifactsByBundle(ctx context.Context, bundleID string) ([]domaindelivery.ExecutionArtifact, error) {
	return r.ListArtifacts(ctx, domaindelivery.ArtifactFilter{ReleaseBundleID: strings.TrimSpace(bundleID), Limit: 500})
}

func (r *Repository) ListArtifacts(ctx context.Context, filter domaindelivery.ArtifactFilter) ([]domaindelivery.ExecutionArtifact, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	query := artifactSelectColumns
	args := []any{}
	clauses := make([]string, 0, 8)
	if value := strings.TrimSpace(filter.ApplicationID); value != "" {
		clauses = append(clauses, "application_id = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.ApplicationEnvironmentID); value != "" {
		clauses = append(clauses, "application_environment_id = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.WorkflowRunID); value != "" {
		clauses = append(clauses, "workflow_run_id = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.WorkflowNodeID); value != "" {
		clauses = append(clauses, "workflow_node_id = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.ReleaseBundleID); value != "" {
		clauses = append(clauses, "release_bundle_id = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.ExecutionTaskID); value != "" {
		clauses = append(clauses, "execution_task_id = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.Kind); value != "" {
		clauses = append(clauses, "artifact_kind = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.Status); value != "" {
		clauses = append(clauses, "status = ?")
		args = append(args, value)
	}
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY created_at ASC LIMIT ?"
	args = append(args, limit)
	rows, err := dbtx.DB(ctx, r.db).Raw(query, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("query execution artifacts: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]domaindelivery.ExecutionArtifact, 0)
	for rows.Next() {
		item, scanErr := scanExecutionArtifact(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) UpsertExecutionArtifact(ctx context.Context, item domaindelivery.ExecutionArtifact) (domaindelivery.ExecutionArtifact, error) {
	if strings.TrimSpace(item.ID) == "" {
		item.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	if item.CreatedAt.IsZero() {
		item.CreatedAt = now
	}
	if item.UpdatedAt.IsZero() {
		item.UpdatedAt = now
	}
	if item.ModifiedAt != nil && !item.ModifiedAt.IsZero() {
		item.UpdatedAt = item.ModifiedAt.UTC()
	}
	modifiedAt := item.UpdatedAt
	item.ModifiedAt = &modifiedAt
	payload, err := json.Marshal(item.Metadata)
	if err != nil {
		return domaindelivery.ExecutionArtifact{}, fmt.Errorf("marshal execution artifact metadata: %w", err)
	}
	result := dbtx.DB(ctx, r.db).Exec(`
		INSERT INTO execution_artifacts (id, execution_task_id, release_bundle_id, workflow_run_id, workflow_node_id, application_id, application_environment_id, artifact_kind, name, ref, digest, path, status, size_bytes, metadata, retention_until, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET
			execution_task_id = EXCLUDED.execution_task_id,
			release_bundle_id = EXCLUDED.release_bundle_id,
			workflow_run_id = EXCLUDED.workflow_run_id,
			workflow_node_id = EXCLUDED.workflow_node_id,
			application_id = EXCLUDED.application_id,
			application_environment_id = EXCLUDED.application_environment_id,
			artifact_kind = EXCLUDED.artifact_kind,
			name = EXCLUDED.name,
			ref = EXCLUDED.ref,
			digest = EXCLUDED.digest,
			path = EXCLUDED.path,
			status = EXCLUDED.status,
			size_bytes = EXCLUDED.size_bytes,
			metadata = EXCLUDED.metadata,
			retention_until = EXCLUDED.retention_until,
			updated_at = EXCLUDED.updated_at
		WHERE execution_artifacts.execution_task_id IS NOT DISTINCT FROM EXCLUDED.execution_task_id
	`, item.ID, nullableString(item.ExecutionTaskID), nullableString(item.ReleaseBundleID), nullableString(item.WorkflowRunID), nullableString(item.WorkflowNodeID), nullableString(item.ApplicationID), nullableString(item.ApplicationEnvironmentID), item.Kind, nullableString(item.Name), nullableString(item.Ref), nullableString(item.Digest), nullableString(item.Path), nullableString(item.Status), item.SizeBytes, string(payload), nullableTime(item.RetentionUntil), item.CreatedAt, item.UpdatedAt)
	if result.Error != nil {
		return domaindelivery.ExecutionArtifact{}, fmt.Errorf("upsert execution artifact: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return domaindelivery.ExecutionArtifact{}, fmt.Errorf("%w: execution artifact belongs to another task", apperrors.ErrConflict)
	}
	return item, nil
}

func (r *Repository) ListDeliveryBlueprints(ctx context.Context) ([]domaindelivery.DeliveryBlueprint, error) {
	rows, err := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, blueprint_key, name, description, application_draft, services, build_sources, environment_bindings, file_templates, execution_hints, post_create_actions, enabled, created_at, updated_at
		FROM delivery_blueprints
		ORDER BY created_at DESC
	`).Rows()
	if err != nil {
		return nil, fmt.Errorf("query delivery blueprints: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]domaindelivery.DeliveryBlueprint, 0)
	for rows.Next() {
		item, scanErr := scanDeliveryBlueprint(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) GetDeliveryBlueprint(ctx context.Context, id string) (domaindelivery.DeliveryBlueprint, error) {
	row := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, blueprint_key, name, description, application_draft, services, build_sources, environment_bindings, file_templates, execution_hints, post_create_actions, enabled, created_at, updated_at
		FROM delivery_blueprints
		WHERE id = ?
		LIMIT 1
	`, strings.TrimSpace(id)).Row()
	return scanDeliveryBlueprintRow(row)
}

func (r *Repository) CreateDeliveryBlueprint(ctx context.Context, input domaindelivery.DeliveryBlueprintInput) (domaindelivery.DeliveryBlueprint, error) {
	item := normalizeDeliveryBlueprintInput(input)
	if err := r.saveDeliveryBlueprint(ctx, item, true); err != nil {
		return domaindelivery.DeliveryBlueprint{}, err
	}
	return item, nil
}

func (r *Repository) UpdateDeliveryBlueprint(ctx context.Context, id string, input domaindelivery.DeliveryBlueprintInput) (domaindelivery.DeliveryBlueprint, error) {
	item := normalizeDeliveryBlueprintInput(input)
	item.ID = strings.TrimSpace(id)
	item.CreatedAt = fetchCreatedAt(ctx, r.db, "delivery_blueprints", item.ID)
	if item.CreatedAt.IsZero() {
		return domaindelivery.DeliveryBlueprint{}, ErrNotFound
	}
	if err := r.saveDeliveryBlueprint(ctx, item, false); err != nil {
		return domaindelivery.DeliveryBlueprint{}, err
	}
	return item, nil
}

func (r *Repository) saveDeliveryBlueprint(ctx context.Context, item domaindelivery.DeliveryBlueprint, create bool) error {
	applicationDraft, err := json.Marshal(item.ApplicationDraft)
	if err != nil {
		return fmt.Errorf("marshal delivery blueprint application draft: %w", err)
	}
	services, err := json.Marshal(item.Services)
	if err != nil {
		return fmt.Errorf("marshal delivery blueprint services: %w", err)
	}
	buildSources, err := json.Marshal(item.BuildSources)
	if err != nil {
		return fmt.Errorf("marshal delivery blueprint build sources: %w", err)
	}
	environmentBindings, err := json.Marshal(item.EnvironmentBindings)
	if err != nil {
		return fmt.Errorf("marshal delivery blueprint environment bindings: %w", err)
	}
	fileTemplates, err := json.Marshal(item.Files)
	if err != nil {
		return fmt.Errorf("marshal delivery blueprint file templates: %w", err)
	}
	executionHints, err := json.Marshal(item.ExecutionHints)
	if err != nil {
		return fmt.Errorf("marshal delivery blueprint execution hints: %w", err)
	}
	postCreateActions, err := json.Marshal(item.PostCreateActions)
	if err != nil {
		return fmt.Errorf("marshal delivery blueprint post-create actions: %w", err)
	}
	if create {
		if err := dbtx.DB(ctx, r.db).Exec(`
			INSERT INTO delivery_blueprints (id, blueprint_key, name, description, application_draft, services, build_sources, environment_bindings, file_templates, execution_hints, post_create_actions, enabled, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, item.ID, item.Key, item.Name, nullableString(item.Description), string(applicationDraft), string(services), string(buildSources), string(environmentBindings), string(fileTemplates), string(executionHints), string(postCreateActions), item.Enabled, item.CreatedAt, item.UpdatedAt).Error; err != nil {
			return fmt.Errorf("create delivery blueprint: %w", err)
		}
		return nil
	}
	result := dbtx.DB(ctx, r.db).Exec(`
		UPDATE delivery_blueprints
		SET blueprint_key = ?, name = ?, description = ?, application_draft = ?, services = ?, build_sources = ?, environment_bindings = ?, file_templates = ?, execution_hints = ?, post_create_actions = ?, enabled = ?, updated_at = ?
		WHERE id = ?
	`, item.Key, item.Name, nullableString(item.Description), string(applicationDraft), string(services), string(buildSources), string(environmentBindings), string(fileTemplates), string(executionHints), string(postCreateActions), item.Enabled, item.UpdatedAt, item.ID)
	if result.Error != nil {
		return fmt.Errorf("update delivery blueprint: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) CreateDeliveryDraft(ctx context.Context, input domaindelivery.DeliveryDraftInput, createdBy string) (domaindelivery.DeliveryDraft, error) {
	item := normalizeDeliveryDraftInput(input, createdBy)
	if err := r.saveDeliveryDraft(ctx, item, true); err != nil {
		return domaindelivery.DeliveryDraft{}, err
	}
	return item, nil
}

func (r *Repository) GetDeliveryDraft(ctx context.Context, id string) (domaindelivery.DeliveryDraft, error) {
	row := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, source, status, application_draft, services, build_sources, environment_bindings, file_templates, execution_hints, post_create_actions, created_by, confirmed_at, created_at, updated_at
		FROM delivery_drafts
		WHERE id = ?
		LIMIT 1
	`, strings.TrimSpace(id)).Row()
	return scanDeliveryDraftRow(row)
}

func (r *Repository) UpdateDeliveryDraft(ctx context.Context, item domaindelivery.DeliveryDraft) (domaindelivery.DeliveryDraft, error) {
	item.ID = strings.TrimSpace(item.ID)
	if item.ID == "" {
		return domaindelivery.DeliveryDraft{}, ErrNotFound
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = fetchCreatedAt(ctx, r.db, "delivery_drafts", item.ID)
	}
	if item.CreatedAt.IsZero() {
		return domaindelivery.DeliveryDraft{}, ErrNotFound
	}
	item.UpdatedAt = time.Now().UTC()
	if err := r.saveDeliveryDraft(ctx, item, false); err != nil {
		return domaindelivery.DeliveryDraft{}, err
	}
	return item, nil
}

func (r *Repository) saveDeliveryDraft(ctx context.Context, item domaindelivery.DeliveryDraft, create bool) error {
	applicationDraft, err := json.Marshal(item.ApplicationDraft)
	if err != nil {
		return fmt.Errorf("marshal delivery draft application draft: %w", err)
	}
	services, err := json.Marshal(item.Services)
	if err != nil {
		return fmt.Errorf("marshal delivery draft services: %w", err)
	}
	buildSources, err := json.Marshal(item.BuildSources)
	if err != nil {
		return fmt.Errorf("marshal delivery draft build sources: %w", err)
	}
	environmentBindings, err := json.Marshal(item.EnvironmentBindings)
	if err != nil {
		return fmt.Errorf("marshal delivery draft environment bindings: %w", err)
	}
	fileTemplates, err := json.Marshal(item.Files)
	if err != nil {
		return fmt.Errorf("marshal delivery draft file templates: %w", err)
	}
	executionHints, err := json.Marshal(item.ExecutionHints)
	if err != nil {
		return fmt.Errorf("marshal delivery draft execution hints: %w", err)
	}
	postCreateActions, err := json.Marshal(item.PostCreateActions)
	if err != nil {
		return fmt.Errorf("marshal delivery draft post-create actions: %w", err)
	}
	if create {
		if err := dbtx.DB(ctx, r.db).Exec(`
			INSERT INTO delivery_drafts (id, source, status, application_draft, services, build_sources, environment_bindings, file_templates, execution_hints, post_create_actions, created_by, confirmed_at, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, item.ID, item.Source, item.Status, string(applicationDraft), string(services), string(buildSources), string(environmentBindings), string(fileTemplates), string(executionHints), string(postCreateActions), nullableString(item.CreatedBy), item.ConfirmedAt, item.CreatedAt, item.UpdatedAt).Error; err != nil {
			return fmt.Errorf("create delivery draft: %w", err)
		}
		return nil
	}
	result := dbtx.DB(ctx, r.db).Exec(`
		UPDATE delivery_drafts
		SET source = ?, status = ?, application_draft = ?, services = ?, build_sources = ?, environment_bindings = ?, file_templates = ?, execution_hints = ?, post_create_actions = ?, created_by = ?, confirmed_at = ?, updated_at = ?
		WHERE id = ? AND confirmation_receipt IS NULL
	`, item.Source, item.Status, string(applicationDraft), string(services), string(buildSources), string(environmentBindings), string(fileTemplates), string(executionHints), string(postCreateActions), nullableString(item.CreatedBy), item.ConfirmedAt, item.UpdatedAt, item.ID)
	if result.Error != nil {
		return fmt.Errorf("update delivery draft: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) CreateDeliveryPlan(ctx context.Context, input domaindelivery.DeliveryPlanInput, createdBy string) (domaindelivery.DeliveryPlan, error) {
	if _, ok := domainworkflow.NodeExecutionFrom(ctx); ok {
		return r.createBatchPlan(ctx, input, createdBy)
	}
	if input.Source == domainworkflow.ScopeDeliveryBatch {
		return domaindelivery.DeliveryPlan{}, apperrors.ErrConflict
	}
	item := normalizeDeliveryPlanInput(input, createdBy)
	if err := r.saveDeliveryPlan(ctx, item, true); err != nil {
		return domaindelivery.DeliveryPlan{}, err
	}
	return item, nil
}

const deliveryPlanColumns = `id, source, status, application_id, application_name, application_environment_id, environment_key, action, target_id, target_ids, target_summary, build_source_id, release_bundle_id, ref_type, ref_name, image_tag, release_name, container_name, reason, risk_level, requires_approval, impact, rollback_strategy, variables, build_args, manifest_snapshots, helm_snapshots, helm_prepared_ciphertext, docker_snapshots, docker_prepared, created_by, confirmed_at, created_at, updated_at, template_candidate_id`

func (r *Repository) GetDeliveryPlan(ctx context.Context, id string) (domaindelivery.DeliveryPlan, error) {
	row := dbtx.DB(ctx, r.db).Raw(`
		SELECT `+deliveryPlanColumns+`
		FROM delivery_plans
		WHERE id = ?
		LIMIT 1
	`, strings.TrimSpace(id)).Row()
	item, err := scanDeliveryPlanRow(row)
	if err == nil {
		stamp := item.UpdatedAt
		item.ExpectedUpdatedAt = &stamp
	}
	return item, err
}

func (r *Repository) UpdateDeliveryPlan(ctx context.Context, item domaindelivery.DeliveryPlan) (domaindelivery.DeliveryPlan, error) {
	if item.Source == domainworkflow.ScopeDeliveryBatch {
		return r.updateBatchPlan(ctx, item)
	}
	item.ID = strings.TrimSpace(item.ID)
	if item.ID == "" {
		return domaindelivery.DeliveryPlan{}, ErrNotFound
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = fetchCreatedAt(ctx, r.db, "delivery_plans", item.ID)
	}
	if item.CreatedAt.IsZero() {
		return domaindelivery.DeliveryPlan{}, ErrNotFound
	}
	item.UpdatedAt = time.Now().UTC()
	if err := r.saveDeliveryPlan(ctx, item, false); err != nil {
		return domaindelivery.DeliveryPlan{}, err
	}
	return item, nil
}

func (r *Repository) saveDeliveryPlan(ctx context.Context, item domaindelivery.DeliveryPlan, create bool) error {
	impact, err := json.Marshal(item.Impact)
	if err != nil {
		return fmt.Errorf("marshal delivery plan impact: %w", err)
	}
	variables, err := json.Marshal(item.Variables)
	if err != nil {
		return fmt.Errorf("marshal delivery plan variables: %w", err)
	}
	buildArgs, err := json.Marshal(item.BuildArgs)
	if err != nil {
		return fmt.Errorf("marshal delivery plan build args: %w", err)
	}
	targetIDs, err := json.Marshal(item.TargetIDs)
	if err != nil {
		return fmt.Errorf("marshal delivery plan target ids: %w", err)
	}
	snapshots, err := json.Marshal(item.ManifestSnapshots)
	if err != nil {
		return fmt.Errorf("marshal delivery snapshots: %w", err)
	}
	dockerSnapshots, err := json.Marshal(item.DockerSnapshots)
	if err != nil {
		return err
	}
	dockerPrepared, err := json.Marshal(item.DockerPrepared)
	if err != nil {
		return err
	}
	helmSnapshots, err := json.Marshal(item.HelmSnapshots)
	if err != nil {
		return fmt.Errorf("marshal Helm delivery snapshots: %w", err)
	}
	if create {
		if err := dbtx.DB(ctx, r.db).Exec(`
			INSERT INTO delivery_plans (id, source, status, application_id, application_name, application_environment_id, environment_key, action, target_id, target_ids, target_summary, build_source_id, release_bundle_id, ref_type, ref_name, image_tag, release_name, container_name, reason, risk_level, requires_approval, impact, rollback_strategy, variables, build_args, manifest_snapshots, helm_snapshots, helm_prepared_ciphertext, docker_snapshots, docker_prepared, created_by, confirmed_at, created_at, updated_at, template_candidate_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?::jsonb, ?, ?::jsonb, ?::jsonb, ?, ?, ?, ?, ?)
		`, item.ID, item.Source, item.Status, item.ApplicationID, nullableString(item.ApplicationName), item.ApplicationEnvironmentID, nullableString(item.EnvironmentKey), item.Action, nullableString(item.TargetID), string(targetIDs), nullableString(item.TargetSummary), nullableString(item.BuildSourceID), nullableString(item.ReleaseBundleID), nullableString(item.RefType), nullableString(item.RefName), nullableString(item.ImageTag), nullableString(item.ReleaseName), nullableString(item.ContainerName), nullableString(item.Reason), nullableString(item.RiskLevel), item.RequiresApproval, string(impact), nullableString(item.RollbackStrategy), string(variables), string(buildArgs), string(snapshots), string(helmSnapshots), item.HelmPreparedCiphertext, string(dockerSnapshots), string(dockerPrepared), nullableString(item.CreatedBy), item.ConfirmedAt, item.CreatedAt, item.UpdatedAt, item.TemplateCandidateID).Error; err != nil {
			return fmt.Errorf("create delivery plan: %w", err)
		}
		return nil
	}
	result := dbtx.DB(ctx, r.db).Exec(`
		UPDATE delivery_plans
		SET source = ?, status = ?, application_id = ?, application_name = ?, application_environment_id = ?, environment_key = ?, action = ?, target_id = ?, target_ids = ?, target_summary = ?, build_source_id = ?, release_bundle_id = ?, ref_type = ?, ref_name = ?, image_tag = ?, release_name = ?, container_name = ?, reason = ?, risk_level = ?, requires_approval = ?, impact = ?, rollback_strategy = ?, variables = ?, build_args = ?, manifest_snapshots = ?::jsonb, helm_snapshots = ?::jsonb, helm_prepared_ciphertext = ?, docker_snapshots = ?::jsonb, docker_prepared = ?::jsonb, created_by = ?, confirmed_at = ?, updated_at = ?, template_candidate_id = ?
		WHERE id = ? AND (source <> 'delivery_batch' OR ? = 'delivery_batch')
	`, item.Source, item.Status, item.ApplicationID, nullableString(item.ApplicationName), item.ApplicationEnvironmentID, nullableString(item.EnvironmentKey), item.Action, nullableString(item.TargetID), string(targetIDs), nullableString(item.TargetSummary), nullableString(item.BuildSourceID), nullableString(item.ReleaseBundleID), nullableString(item.RefType), nullableString(item.RefName), nullableString(item.ImageTag), nullableString(item.ReleaseName), nullableString(item.ContainerName), nullableString(item.Reason), nullableString(item.RiskLevel), item.RequiresApproval, string(impact), nullableString(item.RollbackStrategy), string(variables), string(buildArgs), string(snapshots), string(helmSnapshots), item.HelmPreparedCiphertext, string(dockerSnapshots), string(dockerPrepared), nullableString(item.CreatedBy), item.ConfirmedAt, item.UpdatedAt, item.TemplateCandidateID, item.ID, item.Source)
	if result.Error != nil {
		return fmt.Errorf("update delivery plan: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func scanReleaseBundle(rows *sql.Rows) (domaindelivery.ReleaseBundle, error) {
	var item domaindelivery.ReleaseBundle
	var applicationEnvironmentID sql.NullString
	var artifactRef sql.NullString
	var artifactDigest sql.NullString
	var metadata []byte
	if err := rows.Scan(&item.ID, &item.ApplicationID, &applicationEnvironmentID, &item.Version, &item.SourceType, &item.Status, &artifactRef, &artifactDigest, &metadata, &item.CreatedAt, &item.UpdatedAt); err != nil {
		return domaindelivery.ReleaseBundle{}, fmt.Errorf("scan release bundle: %w", err)
	}
	item.ApplicationEnvironmentID = applicationEnvironmentID.String
	item.ArtifactRef = artifactRef.String
	item.ArtifactDigest = artifactDigest.String
	_ = json.Unmarshal(metadata, &item.Metadata)
	if item.Metadata == nil {
		item.Metadata = map[string]any{}
	}
	return item, nil
}

func scanReleaseBundleRow(row *sql.Row) (domaindelivery.ReleaseBundle, error) {
	var item domaindelivery.ReleaseBundle
	var applicationEnvironmentID sql.NullString
	var artifactRef sql.NullString
	var artifactDigest sql.NullString
	var metadata []byte
	if err := row.Scan(&item.ID, &item.ApplicationID, &applicationEnvironmentID, &item.Version, &item.SourceType, &item.Status, &artifactRef, &artifactDigest, &metadata, &item.CreatedAt, &item.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domaindelivery.ReleaseBundle{}, ErrNotFound
		}
		return domaindelivery.ReleaseBundle{}, fmt.Errorf("scan release bundle row: %w", err)
	}
	item.ApplicationEnvironmentID = applicationEnvironmentID.String
	item.ArtifactRef = artifactRef.String
	item.ArtifactDigest = artifactDigest.String
	_ = json.Unmarshal(metadata, &item.Metadata)
	if item.Metadata == nil {
		item.Metadata = map[string]any{}
	}
	return item, nil
}

func scanExecutionTaskRow(row interface{ Scan(...any) error }) (domaindelivery.ExecutionTask, error) {
	var item domaindelivery.ExecutionTask
	var releaseBundleID sql.NullString
	var applicationEnvironmentID sql.NullString
	var queueKey sql.NullString
	var lockKey sql.NullString
	var callbackToken sql.NullString
	var claimedByAgentID sql.NullString
	var runtimeEndpoint sql.NullString
	var runtimeClusterID sql.NullString
	var stopTransport sql.NullString
	var secretRefs, secretPrincipal, secretTarget, payload []byte
	var result, labels []byte
	var startedAt sql.NullTime
	var lastHeartbeatAt sql.NullTime
	var lastRuntimeSeenAt sql.NullTime
	var finishedAt sql.NullTime
	if err := row.Scan(&item.ID, &releaseBundleID, &item.ApplicationID, &applicationEnvironmentID, &item.TaskKind, &item.ProviderKind, &item.TargetKind, &item.Status, &queueKey, &lockKey, &item.MaxRetries, &item.AttemptCount, &item.TimeoutSeconds, &callbackToken, &claimedByAgentID, &runtimeEndpoint, &runtimeClusterID, &stopTransport, &secretRefs, &secretPrincipal, &secretTarget, &payload, &result, &startedAt, &lastHeartbeatAt, &lastRuntimeSeenAt, &finishedAt, &item.CreatedAt, &item.UpdatedAt, &labels); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domaindelivery.ExecutionTask{}, ErrNotFound
		}
		return domaindelivery.ExecutionTask{}, fmt.Errorf("scan execution task row: %w", err)
	}
	if len(labels) != 0 {
		if err := json.Unmarshal(labels, &item.RequiredRunnerLabels); err != nil {
			return domaindelivery.ExecutionTask{}, fmt.Errorf("decode required runner labels: %w", err)
		}
	}
	item.ReleaseBundleID = releaseBundleID.String
	item.ApplicationEnvironmentID = applicationEnvironmentID.String
	item.QueueKey = queueKey.String
	item.LockKey = lockKey.String
	item.CallbackToken = callbackToken.String
	item.ClaimedByAgentID = claimedByAgentID.String
	item.RuntimeEndpoint = runtimeEndpoint.String
	item.RuntimeClusterID = runtimeClusterID.String
	item.StopTransport = stopTransport.String
	_ = json.Unmarshal(secretRefs, &item.SecretRefs)
	item.SecretPrincipal = unmarshalExecutionPrincipal(secretPrincipal)
	_ = json.Unmarshal(secretTarget, &item.SecretTarget)
	_ = json.Unmarshal(payload, &item.Payload)
	_ = json.Unmarshal(result, &item.Result)
	if item.Payload == nil {
		item.Payload = map[string]any{}
	}
	if item.Result == nil {
		item.Result = map[string]any{}
	}
	item.Artifacts = buildExecutionArtifacts(item)
	if startedAt.Valid {
		value := startedAt.Time
		item.StartedAt = &value
	}
	if lastHeartbeatAt.Valid {
		value := lastHeartbeatAt.Time
		item.LastHeartbeatAt = &value
	}
	if lastRuntimeSeenAt.Valid {
		value := lastRuntimeSeenAt.Time
		item.LastRuntimeSeenAt = &value
	}
	if finishedAt.Valid {
		value := finishedAt.Time
		item.FinishedAt = &value
	}
	return item, nil
}

func scanExecutionLog(rows *sql.Rows) (domaindelivery.ExecutionLog, error) {
	var item domaindelivery.ExecutionLog
	var metadata []byte
	if err := rows.Scan(&item.ID, &item.ExecutionTaskID, &item.LogLevel, &item.Message, &metadata, &item.CreatedAt); err != nil {
		return domaindelivery.ExecutionLog{}, fmt.Errorf("scan execution log: %w", err)
	}
	_ = json.Unmarshal(metadata, &item.Metadata)
	if item.Metadata == nil {
		item.Metadata = map[string]any{}
	}
	return item, nil
}

func scanExecutionArtifact(rows interface{ Scan(...any) error }) (domaindelivery.ExecutionArtifact, error) {
	var item domaindelivery.ExecutionArtifact
	var executionTaskID sql.NullString
	var releaseBundleID sql.NullString
	var workflowRunID sql.NullString
	var workflowNodeID sql.NullString
	var applicationID sql.NullString
	var applicationEnvironmentID sql.NullString
	var name sql.NullString
	var ref sql.NullString
	var digest sql.NullString
	var path sql.NullString
	var status sql.NullString
	var metadata []byte
	var retentionUntil sql.NullTime
	if err := rows.Scan(&item.ID, &executionTaskID, &releaseBundleID, &workflowRunID, &workflowNodeID, &applicationID, &applicationEnvironmentID, &item.Kind, &name, &ref, &digest, &path, &status, &item.SizeBytes, &metadata, &retentionUntil, &item.CreatedAt, &item.UpdatedAt); err != nil {
		return domaindelivery.ExecutionArtifact{}, fmt.Errorf("scan execution artifact: %w", err)
	}
	item.ExecutionTaskID = executionTaskID.String
	item.ReleaseBundleID = releaseBundleID.String
	item.WorkflowRunID = workflowRunID.String
	item.WorkflowNodeID = workflowNodeID.String
	item.ApplicationID = applicationID.String
	item.ApplicationEnvironmentID = applicationEnvironmentID.String
	item.Name = name.String
	item.Ref = ref.String
	item.Digest = digest.String
	item.Path = path.String
	item.Status = status.String
	if retentionUntil.Valid {
		value := retentionUntil.Time
		item.RetentionUntil = &value
	}
	if !item.UpdatedAt.IsZero() {
		value := item.UpdatedAt
		item.ModifiedAt = &value
	}
	_ = json.Unmarshal(metadata, &item.Metadata)
	if item.Metadata == nil {
		item.Metadata = map[string]any{}
	}
	return item, nil
}

func scanDeliveryBlueprint(rows *sql.Rows) (domaindelivery.DeliveryBlueprint, error) {
	var item domaindelivery.DeliveryBlueprint
	var description sql.NullString
	var applicationDraft []byte
	var services []byte
	var buildSources []byte
	var environmentBindings []byte
	var fileTemplates []byte
	var executionHints []byte
	var postCreateActions []byte
	if err := rows.Scan(&item.ID, &item.Key, &item.Name, &description, &applicationDraft, &services, &buildSources, &environmentBindings, &fileTemplates, &executionHints, &postCreateActions, &item.Enabled, &item.CreatedAt, &item.UpdatedAt); err != nil {
		return domaindelivery.DeliveryBlueprint{}, fmt.Errorf("scan delivery blueprint: %w", err)
	}
	item.Description = description.String
	_ = json.Unmarshal(applicationDraft, &item.ApplicationDraft)
	_ = json.Unmarshal(services, &item.Services)
	_ = json.Unmarshal(buildSources, &item.BuildSources)
	_ = json.Unmarshal(environmentBindings, &item.EnvironmentBindings)
	_ = json.Unmarshal(fileTemplates, &item.Files)
	_ = json.Unmarshal(executionHints, &item.ExecutionHints)
	_ = json.Unmarshal(postCreateActions, &item.PostCreateActions)
	if item.ApplicationDraft.Metadata == nil {
		item.ApplicationDraft.Metadata = map[string]any{}
	}
	if item.ExecutionHints == nil {
		item.ExecutionHints = map[string]any{}
	}
	return item, nil
}

func scanDeliveryBlueprintRow(row *sql.Row) (domaindelivery.DeliveryBlueprint, error) {
	var item domaindelivery.DeliveryBlueprint
	var description sql.NullString
	var applicationDraft []byte
	var services []byte
	var buildSources []byte
	var environmentBindings []byte
	var fileTemplates []byte
	var executionHints []byte
	var postCreateActions []byte
	if err := row.Scan(&item.ID, &item.Key, &item.Name, &description, &applicationDraft, &services, &buildSources, &environmentBindings, &fileTemplates, &executionHints, &postCreateActions, &item.Enabled, &item.CreatedAt, &item.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domaindelivery.DeliveryBlueprint{}, ErrNotFound
		}
		return domaindelivery.DeliveryBlueprint{}, fmt.Errorf("scan delivery blueprint row: %w", err)
	}
	item.Description = description.String
	_ = json.Unmarshal(applicationDraft, &item.ApplicationDraft)
	_ = json.Unmarshal(services, &item.Services)
	_ = json.Unmarshal(buildSources, &item.BuildSources)
	_ = json.Unmarshal(environmentBindings, &item.EnvironmentBindings)
	_ = json.Unmarshal(fileTemplates, &item.Files)
	_ = json.Unmarshal(executionHints, &item.ExecutionHints)
	_ = json.Unmarshal(postCreateActions, &item.PostCreateActions)
	if item.ApplicationDraft.Metadata == nil {
		item.ApplicationDraft.Metadata = map[string]any{}
	}
	if item.ExecutionHints == nil {
		item.ExecutionHints = map[string]any{}
	}
	return item, nil
}

func scanDeliveryDraftRow(row *sql.Row) (domaindelivery.DeliveryDraft, error) {
	var item domaindelivery.DeliveryDraft
	var applicationDraft []byte
	var services []byte
	var buildSources []byte
	var environmentBindings []byte
	var fileTemplates []byte
	var executionHints []byte
	var postCreateActions []byte
	var createdBy sql.NullString
	var confirmedAt sql.NullTime
	if err := row.Scan(&item.ID, &item.Source, &item.Status, &applicationDraft, &services, &buildSources, &environmentBindings, &fileTemplates, &executionHints, &postCreateActions, &createdBy, &confirmedAt, &item.CreatedAt, &item.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domaindelivery.DeliveryDraft{}, ErrNotFound
		}
		return domaindelivery.DeliveryDraft{}, fmt.Errorf("scan delivery draft row: %w", err)
	}
	item.CreatedBy = createdBy.String
	if confirmedAt.Valid {
		value := confirmedAt.Time
		item.ConfirmedAt = &value
	}
	_ = json.Unmarshal(applicationDraft, &item.ApplicationDraft)
	_ = json.Unmarshal(services, &item.Services)
	_ = json.Unmarshal(buildSources, &item.BuildSources)
	_ = json.Unmarshal(environmentBindings, &item.EnvironmentBindings)
	_ = json.Unmarshal(fileTemplates, &item.Files)
	_ = json.Unmarshal(executionHints, &item.ExecutionHints)
	_ = json.Unmarshal(postCreateActions, &item.PostCreateActions)
	if item.ApplicationDraft.Metadata == nil {
		item.ApplicationDraft.Metadata = map[string]any{}
	}
	if item.ExecutionHints == nil {
		item.ExecutionHints = map[string]any{}
	}
	return item, nil
}

type deliveryPlanScanFields struct {
	applicationName  sql.NullString
	environmentKey   sql.NullString
	targetID         sql.NullString
	targetIDs        []byte
	targetSummary    sql.NullString
	buildSourceID    sql.NullString
	releaseBundleID  sql.NullString
	refType          sql.NullString
	refName          sql.NullString
	imageTag         sql.NullString
	releaseName      sql.NullString
	containerName    sql.NullString
	reason           sql.NullString
	riskLevel        sql.NullString
	rollbackStrategy sql.NullString
	impact           []byte
	variables        []byte
	buildArgs        []byte
	snapshots        []byte
	dockerSnapshots  []byte
	dockerPrepared   []byte
	helmSnapshots    []byte
	createdBy        sql.NullString
	confirmedAt      sql.NullTime
}

func scanDeliveryPlanRow(row interface{ Scan(...any) error }) (domaindelivery.DeliveryPlan, error) {
	var item domaindelivery.DeliveryPlan
	var fields deliveryPlanScanFields
	if err := row.Scan(&item.ID, &item.Source, &item.Status, &item.ApplicationID, &fields.applicationName, &item.ApplicationEnvironmentID, &fields.environmentKey, &item.Action, &fields.targetID, &fields.targetIDs, &fields.targetSummary, &fields.buildSourceID, &fields.releaseBundleID, &fields.refType, &fields.refName, &fields.imageTag, &fields.releaseName, &fields.containerName, &fields.reason, &fields.riskLevel, &item.RequiresApproval, &fields.impact, &fields.rollbackStrategy, &fields.variables, &fields.buildArgs, &fields.snapshots, &fields.helmSnapshots, &item.HelmPreparedCiphertext, &fields.dockerSnapshots, &fields.dockerPrepared, &fields.createdBy, &fields.confirmedAt, &item.CreatedAt, &item.UpdatedAt, &item.TemplateCandidateID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domaindelivery.DeliveryPlan{}, ErrNotFound
		}
		return domaindelivery.DeliveryPlan{}, fmt.Errorf("scan delivery plan row: %w", err)
	}
	applyDeliveryPlanScanFields(&item, &fields)
	decoded, err := decodeDeliveryPlanSnapshots(&item, &fields)
	if err != nil {
		return decoded, err
	}
	item = decoded
	normalizeDeliveryPlanJSONMaps(&item)
	return item, nil
}

func applyDeliveryPlanScanFields(item *domaindelivery.DeliveryPlan, fields *deliveryPlanScanFields) {
	item.ApplicationName = fields.applicationName.String
	item.EnvironmentKey = fields.environmentKey.String
	item.TargetID = fields.targetID.String
	_ = json.Unmarshal(fields.targetIDs, &item.TargetIDs)
	item.TargetSummary = fields.targetSummary.String
	item.BuildSourceID = fields.buildSourceID.String
	item.ReleaseBundleID = fields.releaseBundleID.String
	item.RefType = fields.refType.String
	item.RefName = fields.refName.String
	item.ImageTag = fields.imageTag.String
	item.ReleaseName = fields.releaseName.String
	item.ContainerName = fields.containerName.String
	item.Reason = fields.reason.String
	item.RiskLevel = fields.riskLevel.String
	item.RollbackStrategy = fields.rollbackStrategy.String
	item.CreatedBy = fields.createdBy.String
	if fields.confirmedAt.Valid {
		value := fields.confirmedAt.Time
		item.ConfirmedAt = &value
	}
	_ = json.Unmarshal(fields.impact, &item.Impact)
	_ = json.Unmarshal(fields.variables, &item.Variables)
	_ = json.Unmarshal(fields.buildArgs, &item.BuildArgs)
}

func decodeDeliveryPlanSnapshots(item *domaindelivery.DeliveryPlan, fields *deliveryPlanScanFields) (domaindelivery.DeliveryPlan, error) {
	if err := json.Unmarshal(fields.snapshots, &item.ManifestSnapshots); err != nil {
		return domaindelivery.DeliveryPlan{}, fmt.Errorf("decode delivery snapshots: %w", err)
	}
	if err := json.Unmarshal(fields.dockerSnapshots, &item.DockerSnapshots); err != nil {
		return *item, err
	}
	if err := json.Unmarshal(fields.dockerPrepared, &item.DockerPrepared); err != nil {
		return *item, err
	}
	if err := json.Unmarshal(fields.helmSnapshots, &item.HelmSnapshots); err != nil {
		return domaindelivery.DeliveryPlan{}, fmt.Errorf("decode Helm delivery snapshots: %w", err)
	}
	return *item, nil
}

func normalizeDeliveryPlanJSONMaps(item *domaindelivery.DeliveryPlan) {
	if item.Impact == nil {
		item.Impact = map[string]any{}
	}
	if item.Variables == nil {
		item.Variables = map[string]any{}
	}
	if item.BuildArgs == nil {
		item.BuildArgs = map[string]any{}
	}
}

func normalizeDeliveryBlueprintInput(input domaindelivery.DeliveryBlueprintInput) domaindelivery.DeliveryBlueprint {
	now := time.Now().UTC()
	id := strings.TrimSpace(input.ID)
	if id == "" {
		id = uuid.NewString()
	}
	draft := input.ApplicationDraft
	draft.Name = strings.TrimSpace(draft.Name)
	draft.Key = strings.TrimSpace(draft.Key)
	draft.Group = strings.TrimSpace(draft.Group)
	draft.BusinessLineID = strings.TrimSpace(draft.BusinessLineID)
	draft.Language = strings.TrimSpace(draft.Language)
	if draft.Language == "" {
		draft.Language = "node"
	}
	draft.Description = strings.TrimSpace(draft.Description)
	draft.OwnerTeam = strings.TrimSpace(draft.OwnerTeam)
	draft.RepositoryProvider = strings.TrimSpace(draft.RepositoryProvider)
	draft.RepositoryProjectID = strings.TrimSpace(draft.RepositoryProjectID)
	draft.RepositoryPath = strings.TrimSpace(draft.RepositoryPath)
	draft.DefaultBranch = strings.TrimSpace(draft.DefaultBranch)
	if draft.DefaultBranch == "" {
		draft.DefaultBranch = "main"
	}
	draft.DefaultTag = strings.TrimSpace(draft.DefaultTag)
	draft.BuildImage = strings.TrimSpace(draft.BuildImage)
	draft.BuildContextDir = strings.TrimSpace(draft.BuildContextDir)
	draft.DockerfilePath = strings.TrimSpace(draft.DockerfilePath)
	if draft.Metadata == nil {
		draft.Metadata = map[string]any{}
	}
	buildSources := make([]domainapp.BuildSourceInput, 0, len(input.BuildSources))
	for _, source := range input.BuildSources {
		buildSources = append(buildSources, domainapp.BuildSourceInput{
			ID:         strings.TrimSpace(source.ID),
			Name:       strings.TrimSpace(source.Name),
			Type:       source.Type,
			Enabled:    source.Enabled,
			IsDefault:  source.IsDefault,
			BuildImage: strings.TrimSpace(source.BuildImage),
			DefaultTag: strings.TrimSpace(source.DefaultTag),
			Config:     source.Config,
		})
	}
	environmentBindings := make([]domaindelivery.BlueprintEnvironmentBindingTemplate, 0, len(input.EnvironmentBindings))
	for _, binding := range input.EnvironmentBindings {
		environmentBindings = append(environmentBindings, domaindelivery.BlueprintEnvironmentBindingTemplate{
			EnvironmentID:      strings.TrimSpace(binding.EnvironmentID),
			EnvironmentKey:     strings.TrimSpace(binding.EnvironmentKey),
			BusinessLineID:     strings.TrimSpace(binding.BusinessLineID),
			StrategyProfileID:  strings.TrimSpace(binding.StrategyProfileID),
			PromotionPolicyID:  strings.TrimSpace(binding.PromotionPolicyID),
			ArtifactPolicyID:   strings.TrimSpace(binding.ArtifactPolicyID),
			WorkflowTemplateID: strings.TrimSpace(binding.WorkflowTemplateID),
			BuildPolicy:        binding.BuildPolicy,
			ReleasePolicy:      binding.ReleasePolicy,
			ResourceSelector:   binding.ResourceSelector,
			Targets:            binding.Targets,
		})
	}
	files := make([]domaindelivery.BlueprintFileTemplate, 0, len(input.Files))
	for _, file := range input.Files {
		files = append(files, domaindelivery.BlueprintFileTemplate{
			Path:     strings.TrimSpace(file.Path),
			Kind:     strings.TrimSpace(file.Kind),
			Content:  file.Content,
			Required: file.Required,
			Purpose:  strings.TrimSpace(file.Purpose),
		})
	}
	executionHints := input.ExecutionHints
	if executionHints == nil {
		executionHints = map[string]any{}
	}
	postCreateActions := make([]string, 0, len(input.PostCreateActions))
	for _, action := range input.PostCreateActions {
		trimmed := strings.TrimSpace(action)
		if trimmed != "" {
			postCreateActions = append(postCreateActions, trimmed)
		}
	}
	return domaindelivery.DeliveryBlueprint{
		ID:                  id,
		Key:                 strings.TrimSpace(input.Key),
		Name:                strings.TrimSpace(input.Name),
		Description:         strings.TrimSpace(input.Description),
		ApplicationDraft:    draft,
		Services:            normalizeDeliveryServices(input.Services),
		BuildSources:        buildSources,
		EnvironmentBindings: environmentBindings,
		Files:               files,
		ExecutionHints:      executionHints,
		PostCreateActions:   postCreateActions,
		Enabled:             input.Enabled,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
}

func normalizeDeliveryServices(input []domaindelivery.DeliveryDraftService) []domaindelivery.DeliveryDraftService {
	services := make([]domaindelivery.DeliveryDraftService, 0, len(input))
	for _, service := range input {
		kind := service.ServiceKind
		if kind == "" {
			kind = domainapp.ServiceKindKubernetesWorkload
		}
		metadata := service.Metadata
		if metadata == nil {
			metadata = map[string]any{}
		}
		services = append(services, domaindelivery.DeliveryDraftService{
			ExpectedVersion:     service.ExpectedVersion,
			DeploymentTemplate:  service.DeploymentTemplate,
			ID:                  strings.TrimSpace(service.ID),
			Key:                 strings.TrimSpace(service.Key),
			Name:                strings.TrimSpace(service.Name),
			Description:         strings.TrimSpace(service.Description),
			ServiceKind:         kind,
			OwnerTeam:           strings.TrimSpace(service.OwnerTeam),
			RepositoryProvider:  strings.TrimSpace(service.RepositoryProvider),
			RepositoryProjectID: strings.TrimSpace(service.RepositoryProjectID),
			RepositoryPath:      strings.TrimSpace(service.RepositoryPath),
			DefaultBranch:       strings.TrimSpace(service.DefaultBranch),
			BuildSourceID:       strings.TrimSpace(service.BuildSourceID),
			Enabled:             service.Enabled,
			Metadata:            metadata,
			Containers:          service.Containers,
		})
	}
	return services
}

func normalizeDeliveryDraftInput(input domaindelivery.DeliveryDraftInput, createdBy string) domaindelivery.DeliveryDraft {
	now := time.Now().UTC()
	id := strings.TrimSpace(input.ID)
	if id == "" {
		id = uuid.NewString()
	}
	source := strings.TrimSpace(input.Source)
	switch source {
	case domaindelivery.DeliveryDraftSourceAI, domaindelivery.DeliveryDraftSourceBlueprint:
	default:
		source = domaindelivery.DeliveryDraftSourceManual
	}
	blueprintLike := normalizeDeliveryBlueprintInput(domaindelivery.DeliveryBlueprintInput{
		ID: id, Key: strings.TrimSpace(input.ApplicationDraft.Key), Name: strings.TrimSpace(input.ApplicationDraft.Name),
		ApplicationDraft: input.ApplicationDraft, Services: input.Services, BuildSources: input.BuildSources,
		EnvironmentBindings: input.EnvironmentBindings, Files: input.Files, ExecutionHints: input.ExecutionHints,
		PostCreateActions: input.PostCreateActions, Enabled: true,
	})
	return domaindelivery.DeliveryDraft{
		ID:                  id,
		Source:              source,
		Status:              domaindelivery.DeliveryDraftStatusDraft,
		ApplicationDraft:    blueprintLike.ApplicationDraft,
		Services:            blueprintLike.Services,
		BuildSources:        blueprintLike.BuildSources,
		EnvironmentBindings: blueprintLike.EnvironmentBindings,
		Files:               blueprintLike.Files,
		ExecutionHints:      blueprintLike.ExecutionHints,
		PostCreateActions:   blueprintLike.PostCreateActions,
		CreatedBy:           strings.TrimSpace(createdBy),
		CreatedAt:           now,
		UpdatedAt:           now,
	}
}

func normalizeDeliveryPlanInput(input domaindelivery.DeliveryPlanInput, createdBy string) domaindelivery.DeliveryPlan {
	now := time.Now().UTC()
	id := strings.TrimSpace(input.ID)
	if id == "" {
		id = uuid.NewString()
	}
	source := strings.TrimSpace(input.Source)
	if source != domaindelivery.DeliveryPlanSourceAI {
		source = domaindelivery.DeliveryPlanSourceManual
	}
	action := input.Action
	if strings.TrimSpace(string(action)) == "" {
		action = domaindelivery.ApplicationDeliveryActionBuildDeploy
	}
	refType := strings.TrimSpace(input.RefType)
	if refType == "" {
		refType = "branch"
	}
	impact := input.Impact
	if impact == nil {
		impact = map[string]any{}
	}
	variables := input.Variables
	if variables == nil {
		variables = map[string]any{}
	}
	buildArgs := input.BuildArgs
	if buildArgs == nil {
		buildArgs = map[string]any{}
	}
	return domaindelivery.DeliveryPlan{
		TemplateCandidateID: input.TemplateCandidateID,
		ID:                  id,
		ManifestSnapshots:   input.ManifestSnapshots,
		HelmSnapshots:       input.HelmSnapshots,
		DockerSnapshots:     input.DockerSnapshots, DockerPrepared: input.DockerPrepared,
		HelmPreparedCiphertext:   input.HelmPreparedCiphertext,
		Source:                   source,
		Status:                   domaindelivery.DeliveryPlanStatusDraft,
		ApplicationID:            strings.TrimSpace(input.ApplicationID),
		ApplicationName:          strings.TrimSpace(input.ApplicationName),
		ApplicationEnvironmentID: strings.TrimSpace(input.ApplicationEnvironmentID),
		EnvironmentKey:           strings.TrimSpace(input.EnvironmentKey),
		Action:                   action,
		TargetID:                 strings.TrimSpace(input.TargetID),
		TargetIDs:                normalizedStrings(input.TargetIDs),
		TargetSummary:            strings.TrimSpace(input.TargetSummary),
		BuildSourceID:            strings.TrimSpace(input.BuildSourceID),
		ReleaseBundleID:          strings.TrimSpace(input.ReleaseBundleID),
		RefType:                  refType,
		RefName:                  strings.TrimSpace(input.RefName),
		ImageTag:                 strings.TrimSpace(input.ImageTag),
		ReleaseName:              strings.TrimSpace(input.ReleaseName),
		ContainerName:            strings.TrimSpace(input.ContainerName),
		Reason:                   strings.TrimSpace(input.Reason),
		RiskLevel:                strings.TrimSpace(input.RiskLevel),
		RequiresApproval:         input.RequiresApproval,
		Impact:                   impact,
		RollbackStrategy:         strings.TrimSpace(input.RollbackStrategy),
		Variables:                variables,
		BuildArgs:                buildArgs,
		CreatedBy:                strings.TrimSpace(createdBy),
		CreatedAt:                now,
		UpdatedAt:                now,
	}
}

func nullableString(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return strings.TrimSpace(value)
}

func nullableTime(value *time.Time) any {
	if value == nil || value.IsZero() {
		return nil
	}
	return value.UTC()
}

var deliveryCreatedAtQueries = map[string]string{
	"delivery_blueprints": `SELECT created_at FROM delivery_blueprints WHERE id = ?`,
	"delivery_drafts":     `SELECT created_at FROM delivery_drafts WHERE id = ?`,
	"delivery_plans":      `SELECT created_at FROM delivery_plans WHERE id = ?`,
}

func fetchCreatedAt(ctx context.Context, db *gorm.DB, tableName, id string) time.Time {
	query, ok := deliveryCreatedAtQueries[tableName]
	if !ok {
		return time.Time{}
	}
	var createdAt time.Time
	if err := dbtx.DB(ctx, db).Raw(query, id).Row().Scan(&createdAt); err != nil {
		return time.Time{}
	}
	return createdAt
}

func mergeMaps(base, overlay map[string]any) map[string]any {
	next := map[string]any{}
	for key, value := range base {
		next[key] = value
	}
	for key, value := range overlay {
		next[key] = value
	}
	return next
}

func buildExecutionArtifacts(task domaindelivery.ExecutionTask) []domaindelivery.ExecutionArtifact {
	items := make([]domaindelivery.ExecutionArtifact, 0)

	appendArtifact := func(item domaindelivery.ExecutionArtifact) {
		if strings.TrimSpace(item.Kind) == "" {
			return
		}
		items = append(items, item)
	}

	if artifactMap, ok := task.Result["artifact"].(map[string]any); ok {
		appendArtifact(executionArtifactFromMap(artifactMap))
	}
	for _, artifactMap := range valueAsMapSlice(task.Result["artifacts"]) {
		appendArtifact(executionArtifactFromMap(artifactMap))
	}
	for _, artifactMap := range valueAsMapSlice(task.Result["workspaceArtifacts"]) {
		item := executionArtifactFromMap(artifactMap)
		if strings.TrimSpace(item.Kind) == "" {
			item.Kind = "workspace_file"
		}
		appendArtifact(item)
	}
	if jobName := artifactString(task.Result["k8sJobName"]); jobName != "" {
		appendArtifact(domaindelivery.ExecutionArtifact{
			Kind:   "k8s_job",
			Name:   jobName,
			Status: artifactString(task.Result["k8sJobStatus"]),
			Metadata: map[string]any{
				"clusterId": task.Result["k8sJobClusterId"],
				"namespace": task.Result["k8sJobNamespace"],
			},
		})
	}
	if len(items) == 0 {
		if image := artifactString(task.Result["image"]); image != "" {
			appendArtifact(domaindelivery.ExecutionArtifact{
				Kind:   "image",
				Ref:    image,
				Digest: artifactString(task.Result["imageDigest"]),
				Status: task.Status,
			})
		}
	}
	return items
}

func executionArtifactFromMap(raw map[string]any) domaindelivery.ExecutionArtifact {
	item := domaindelivery.ExecutionArtifact{
		ID:              artifactString(raw["id"]),
		ExecutionTaskID: artifactString(raw["executionTaskId"]),
		ReleaseBundleID: artifactString(raw["releaseBundleId"]),
		WorkflowRunID:   artifactString(raw["workflowRunId"]),
		WorkflowNodeID:  artifactString(raw["workflowNodeId"]),
		Kind:            artifactString(raw["kind"]),
		Name:            artifactString(raw["name"]),
		Ref:             artifactString(raw["ref"]),
		Digest:          artifactString(raw["digest"]),
		Path:            artifactString(raw["path"]),
		Status:          artifactString(raw["status"]),
		SizeBytes:       toInt64(raw["sizeBytes"]),
		Metadata:        map[string]any{},
	}
	if createdAt := parseRFC3339(raw["createdAt"]); createdAt != nil {
		item.CreatedAt = *createdAt
	}
	if updatedAt := parseRFC3339(raw["updatedAt"]); updatedAt != nil {
		item.UpdatedAt = *updatedAt
	}
	if modifiedAt := parseRFC3339(raw["modifiedAt"]); modifiedAt != nil {
		item.ModifiedAt = modifiedAt
	}
	if retentionUntil := parseRFC3339(raw["retentionUntil"]); retentionUntil != nil {
		item.RetentionUntil = retentionUntil
	}
	for key, value := range raw {
		switch key {
		case "id", "executionTaskId", "releaseBundleId", "workflowRunId", "workflowNodeId", "kind", "name", "ref", "digest", "path", "status", "sizeBytes", "createdAt", "updatedAt", "modifiedAt", "retentionUntil":
		default:
			item.Metadata[key] = value
		}
	}
	if len(item.Metadata) == 0 {
		item.Metadata = nil
	}
	return item
}

func artifactString(value any) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}

func valueAsMapSlice(raw any) []map[string]any {
	switch value := raw.(type) {
	case []map[string]any:
		return value
	case []any:
		items := make([]map[string]any, 0, len(value))
		for _, item := range value {
			mapped, ok := item.(map[string]any)
			if ok {
				items = append(items, mapped)
			}
		}
		return items
	default:
		return nil
	}
}

func toInt64(raw any) int64 {
	switch value := raw.(type) {
	case int64:
		return value
	case int:
		return int64(value)
	case float64:
		return int64(value)
	default:
		return 0
	}
}

func parseRFC3339(raw any) *time.Time {
	text := strings.TrimSpace(fmt.Sprint(raw))
	if text == "" {
		return nil
	}
	value, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return nil
	}
	return &value
}

func normalizedStrings(values []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func authorizeRadiusClaimProviders(ctx context.Context, kinds []string, agentID string) error {
	id := domaindelivery.RadiusDeploymentClaimExecutor(ctx)
	if id != "" && (domaindelivery.OutpostRuntimeClaimExecutor(ctx) != "" || domaindelivery.ProxyDeploymentClaimExecutor(ctx) != "" || len(kinds) != 1 || kinds[0] != "radius_deployment."+id || agentID != id) {
		return apperrors.ErrAccessDenied
	}
	for _, kind := range kinds {
		if strings.HasPrefix(kind, "radius_deployment.") && id == "" {
			return apperrors.ErrAccessDenied
		}
	}
	return nil
}
