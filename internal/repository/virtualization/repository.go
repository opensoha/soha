package virtualization

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	domainvirtualization "github.com/opensoha/soha/internal/domain/virtualization"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/dbtx"
	"gorm.io/gorm"
)

var ErrNotFound = fmt.Errorf("%w: virtualization record not found", apperrors.ErrNotFound)

var allowedTableNames = map[string]bool{
	"virtualization_connections": true,
	"virtualization_vms":         true,
	"virtualization_images":      true,
	"virtualization_flavors":     true,
	"virtualization_tasks":       true,
}

type Repository struct {
	db                     *gorm.DB
	validateWorkerPoolSpec func(sohaapi.VirtualizationWorkerPoolSpec) error
}

type Option func(*Repository)

// WithWorkerPoolValidation supplies the technical validator required for saving worker pools.
func WithWorkerPoolValidation(validate func(sohaapi.VirtualizationWorkerPoolSpec) error) Option {
	return func(r *Repository) { r.validateWorkerPoolSpec = validate }
}

func New(db *gorm.DB, opts ...Option) *Repository {
	r := &Repository{db: db}
	for _, opt := range opts {
		opt(r)
	}
	return r
}

func (r *Repository) CreateConnection(ctx context.Context, input domainvirtualization.ConnectionInput) (domainvirtualization.Connection, error) {
	item := connectionFromInput(input)
	if item.ID == "" {
		item.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	item.CreatedAt = now
	item.UpdatedAt = now
	err := dbtx.DB(ctx, r.db).Transaction(func(tx *gorm.DB) error {
		repo := &Repository{db: tx}
		if err := repo.saveConnection(ctx, item, true); err != nil {
			return err
		}
		if item.Provider == "pve" {
			return initializeCapacityPolicy(tx, item)
		}
		return nil
	})
	if err != nil {
		return domainvirtualization.Connection{}, err
	}
	return item, nil
}

func (r *Repository) UpdateConnection(ctx context.Context, id string, input domainvirtualization.ConnectionInput) (domainvirtualization.Connection, error) {
	item := connectionFromInput(input)
	item.ID = strings.TrimSpace(id)
	item.UpdatedAt = time.Now().UTC()
	err := dbtx.DB(ctx, r.db).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?,0))`, "virtualization-capacity-connection/"+item.ID).Error; err != nil {
			return err
		}
		current, err := (&Repository{db: tx}).GetConnection(ctx, item.ID)
		if err != nil {
			return err
		}
		policy, err := (&Repository{db: tx}).GetCapacityPolicy(ctx, item.ID, "")
		if err != nil {
			return err
		}
		if policy.SourceConfirmed && (item.Provider != current.Provider || !strings.EqualFold(strings.TrimRight(item.Endpoint, "/"), strings.TrimRight(current.Endpoint, "/"))) {
			return fmt.Errorf("%w: confirmed physical source endpoint is immutable; register a separately confirmed connection", apperrors.ErrConflict)
		}
		return (&Repository{db: tx}).saveConnection(ctx, item, false)
	})
	if err != nil {
		return domainvirtualization.Connection{}, err
	}
	return r.GetConnection(ctx, item.ID)
}

func (r *Repository) DeleteConnection(ctx context.Context, id string) error {
	result := dbtx.DB(ctx, r.db).Exec(`DELETE FROM virtualization_connections WHERE id = ?`, strings.TrimSpace(id))
	if result.Error != nil {
		return fmt.Errorf("delete virtualization connection: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) GetConnection(ctx context.Context, id string) (domainvirtualization.Connection, error) {
	row := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, provider, name, endpoint, kubernetes_cluster_id, default_namespace, enabled, verify_tls,
		       encrypted_credential, config, health, last_synced_at, created_at, updated_at
		FROM virtualization_connections
		WHERE id = ?
		LIMIT 1
	`, strings.TrimSpace(id)).Row()
	return scanConnectionRow(row)
}

func (r *Repository) ListConnections(ctx context.Context, filter domainvirtualization.ConnectionFilter) ([]domainvirtualization.Connection, error) {
	limit, offset := limitOffset(filter.Limit, filter.Page, filter.PageSize)
	query := `
		SELECT id, provider, name, endpoint, kubernetes_cluster_id, default_namespace, enabled, verify_tls,
		       encrypted_credential, config, health, last_synced_at, created_at, updated_at
		FROM virtualization_connections
	`
	clauses, args := connectionClauses(filter)
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY updated_at DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	rows, err := dbtx.DB(ctx, r.db).Raw(query, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("query virtualization connections: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]domainvirtualization.Connection, 0, limit)
	for rows.Next() {
		item, scanErr := scanConnection(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) CountConnections(ctx context.Context, filter domainvirtualization.ConnectionFilter) (int, error) {
	clauses, args := connectionClauses(filter)
	return r.count(ctx, "virtualization_connections", clauses, args)
}

func (r *Repository) CountDockerHostsByConnection(ctx context.Context, connectionID string) (int, error) {
	var total int
	if err := dbtx.DB(ctx, r.db).Raw(`
		SELECT COUNT(*)
		FROM docker_hosts
		WHERE virtualization_connection_id = ?
	`, strings.TrimSpace(connectionID)).Row().Scan(&total); err != nil {
		return 0, fmt.Errorf("count docker hosts by virtualization connection: %w", err)
	}
	return total, nil
}

func (r *Repository) MarkDockerHostsUnavailableByConnection(ctx context.Context, connectionID string) error {
	connectionID = strings.TrimSpace(connectionID)
	if connectionID == "" {
		return nil
	}
	now := time.Now().UTC()
	return dbtx.DB(ctx, r.db).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`
			UPDATE docker_operations
			SET status = 'canceled',
				result = COALESCE(result, '{}'::jsonb) || jsonb_build_object(
					'message', 'linked virtualization connection deleted',
					'hostProvisionStatus', 'connection_deleted',
					'hostProvisionStage', 'connection_deleted',
					'connectionDeletedAt', ?::text
				),
				last_heartbeat_at = ?,
				finished_at = ?,
				updated_at = ?
			WHERE operation_kind = 'host_provision'
				AND status IN ('queued', 'running')
				AND host_id IN (SELECT id FROM docker_hosts WHERE virtualization_connection_id = ?)
		`, now.Format(time.RFC3339), now, now, now, connectionID).Error; err != nil {
			return fmt.Errorf("mark docker host provision operations canceled by connection: %w", err)
		}
		if err := tx.Exec(`
			UPDATE docker_hosts
			SET status = 'unavailable',
				endpoint = NULL,
				agent_id = NULL,
				ip_address = NULL,
				virtualization_connection_id = NULL,
				vm_id = NULL,
				vm_name = NULL,
				config = COALESCE(config, '{}'::jsonb) || jsonb_build_object(
					'hostProvisionStatus', 'connection_deleted',
					'hostProvisionStage', 'connection_deleted',
					'connectionDeletedAt', ?::text
				),
				updated_at = ?
			WHERE virtualization_connection_id = ?
		`, now.Format(time.RFC3339), now, connectionID).Error; err != nil {
			return fmt.Errorf("mark docker hosts unavailable by connection: %w", err)
		}
		return nil
	})
}

func (r *Repository) MarkDockerHostsUnavailableByVM(ctx context.Context, vmID string) error {
	vmID = strings.TrimSpace(vmID)
	if vmID == "" {
		return nil
	}
	now := time.Now().UTC()
	return dbtx.DB(ctx, r.db).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`
			UPDATE docker_operations
			SET status = 'canceled',
				result = COALESCE(result, '{}'::jsonb) || jsonb_build_object(
					'message', 'linked virtualization VM deleted',
					'hostProvisionStatus', 'vm_deleted',
					'hostProvisionStage', 'vm_deleted',
					'vmDeletedAt', ?::text
				),
				last_heartbeat_at = ?,
				finished_at = ?,
				updated_at = ?
			WHERE operation_kind = 'host_provision'
				AND status IN ('queued', 'running')
				AND host_id IN (SELECT id FROM docker_hosts WHERE vm_id = ?)
		`, now.Format(time.RFC3339), now, now, now, vmID).Error; err != nil {
			return fmt.Errorf("mark docker host provision operations canceled by vm: %w", err)
		}
		if err := tx.Exec(`
			UPDATE docker_hosts
			SET status = 'unavailable',
				endpoint = NULL,
				agent_id = NULL,
				ip_address = NULL,
				vm_id = NULL,
				vm_name = NULL,
				config = COALESCE(config, '{}'::jsonb) || jsonb_build_object(
					'hostProvisionStatus', 'vm_deleted',
					'hostProvisionStage', 'vm_deleted',
					'vmDeletedAt', ?::text
				),
				updated_at = ?
			WHERE vm_id = ?
		`, now.Format(time.RFC3339), now, vmID).Error; err != nil {
			return fmt.Errorf("mark docker hosts unavailable by vm: %w", err)
		}
		return nil
	})
}

func (r *Repository) UpsertVM(ctx context.Context, item domainvirtualization.VM) (domainvirtualization.VM, error) {
	if item.ID == "" {
		item.ID = uuid.NewString()
	}
	if item.Status == "" {
		item.Status = "active"
	}
	now := time.Now().UTC()
	if item.CreatedAt.IsZero() {
		item.CreatedAt = now
	}
	item.UpdatedAt = now
	if item.LastSeenAt == nil {
		item.LastSeenAt = &now
	}
	ipAddresses, err := marshalJSONDefault(item.IPAddresses, []string{})
	if err != nil {
		return domainvirtualization.VM{}, fmt.Errorf("marshal virtualization vm ip addresses: %w", err)
	}
	labels, err := marshalJSON(item.Labels)
	if err != nil {
		return domainvirtualization.VM{}, fmt.Errorf("marshal virtualization vm labels: %w", err)
	}
	config, err := marshalJSON(item.Config)
	if err != nil {
		return domainvirtualization.VM{}, fmt.Errorf("marshal virtualization vm config: %w", err)
	}
	raw, err := marshalJSON(item.Raw)
	if err != nil {
		return domainvirtualization.VM{}, fmt.Errorf("marshal virtualization vm raw: %w", err)
	}
	if err := dbtx.DB(ctx, r.db).Exec(`
		INSERT INTO virtualization_vms (
			id, provider, connection_id, external_id, name, namespace, status, power_state, node_name,
			image_id, flavor_id, ip_addresses, labels, config, raw, last_seen_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (provider, connection_id, external_id) DO UPDATE SET
			name = EXCLUDED.name,
			namespace = EXCLUDED.namespace,
			status = EXCLUDED.status,
			power_state = EXCLUDED.power_state,
			node_name = EXCLUDED.node_name,
			image_id = COALESCE(EXCLUDED.image_id, virtualization_vms.image_id),
			flavor_id = COALESCE(EXCLUDED.flavor_id, virtualization_vms.flavor_id),
			ip_addresses = EXCLUDED.ip_addresses,
			labels = CASE
				WHEN jsonb_typeof(EXCLUDED.labels) <> 'object' OR EXCLUDED.labels = '{}'::jsonb THEN
					CASE WHEN jsonb_typeof(virtualization_vms.labels) = 'object' THEN virtualization_vms.labels ELSE '{}'::jsonb END
				WHEN jsonb_typeof(virtualization_vms.labels) = 'object' THEN virtualization_vms.labels || EXCLUDED.labels
				ELSE EXCLUDED.labels
			END,
			config = CASE
				WHEN jsonb_typeof(EXCLUDED.config) <> 'object' OR EXCLUDED.config = '{}'::jsonb THEN
					CASE WHEN jsonb_typeof(virtualization_vms.config) = 'object' THEN virtualization_vms.config ELSE '{}'::jsonb END
				WHEN jsonb_typeof(virtualization_vms.config) = 'object' THEN virtualization_vms.config || EXCLUDED.config
				ELSE EXCLUDED.config
			END,
			raw = CASE
				WHEN jsonb_typeof(EXCLUDED.raw) <> 'object' OR EXCLUDED.raw = '{}'::jsonb THEN
					CASE WHEN jsonb_typeof(virtualization_vms.raw) = 'object' THEN virtualization_vms.raw ELSE '{}'::jsonb END
				WHEN jsonb_typeof(virtualization_vms.raw) = 'object' THEN virtualization_vms.raw || EXCLUDED.raw
				ELSE EXCLUDED.raw
			END,
			last_seen_at = EXCLUDED.last_seen_at,
			updated_at = EXCLUDED.updated_at
	`, item.ID, item.Provider, item.ConnectionID, item.ExternalID, item.Name, nullableString(item.Namespace), item.Status, nullableString(item.PowerState), nullableString(item.NodeName), nullableString(item.ImageID), nullableString(item.FlavorID), string(ipAddresses), string(labels), string(config), string(raw), item.LastSeenAt, item.CreatedAt, item.UpdatedAt).Error; err != nil {
		return domainvirtualization.VM{}, fmt.Errorf("upsert virtualization vm: %w", err)
	}
	return r.getVMByExternalKey(ctx, item.Provider, item.ConnectionID, item.ExternalID)
}

func (r *Repository) GetVM(ctx context.Context, id string) (domainvirtualization.VM, error) {
	row := dbtx.DB(ctx, r.db).Raw(vmSelect()+` WHERE id = ? LIMIT 1`, strings.TrimSpace(id)).Row()
	return scanVMRow(row)
}

func (r *Repository) ListVMs(ctx context.Context, filter domainvirtualization.VMFilter) ([]domainvirtualization.VM, error) {
	query, args, limit, err := buildAssetListQuery(vmSelect(), "virtualization_vms", filter.Provider, filter.ConnectionID, filter.Status, "", nil, filter.SortBy, filter.SortOrder, filter.Limit, filter.Page, filter.PageSize)
	if err != nil {
		return nil, err
	}
	clauses, extraArgs := vmExtraClauses(filter)
	searchClauses, searchArgs := buildMultiTokenSearchClauses(filter.Search, vmSearchExpressions(), virtualizationSearchSynonyms)
	clauses = append(clauses, searchClauses...)
	extraArgs = append(extraArgs, searchArgs...)
	query, args = injectExtraClauses(query, args, clauses, extraArgs)
	rows, err := dbtx.DB(ctx, r.db).Raw(query, args...).Rows()
	return scanVMList(rows, err, limit)
}

func (r *Repository) CountVMs(ctx context.Context, filter domainvirtualization.VMFilter) (int, error) {
	clauses, args := assetClauses(filter.Provider, filter.ConnectionID, filter.Status, "", nil)
	extraClauses, extraArgs := vmExtraClauses(filter)
	searchClauses, searchArgs := buildMultiTokenSearchClauses(filter.Search, vmSearchExpressions(), virtualizationSearchSynonyms)
	clauses = append(clauses, extraClauses...)
	clauses = append(clauses, searchClauses...)
	args = append(args, extraArgs...)
	args = append(args, searchArgs...)
	return r.count(ctx, "virtualization_vms", clauses, args)
}

func (r *Repository) UpsertImage(ctx context.Context, item domainvirtualization.Image) (domainvirtualization.Image, error) {
	if item.ID == "" {
		item.ID = uuid.NewString()
	}
	if item.Status == "" {
		item.Status = "active"
	}
	now := time.Now().UTC()
	if item.CreatedAt.IsZero() {
		item.CreatedAt = now
	}
	item.UpdatedAt = now
	if item.LastSeenAt == nil {
		item.LastSeenAt = &now
	}
	config, err := marshalJSON(item.Config)
	if err != nil {
		return domainvirtualization.Image{}, fmt.Errorf("marshal virtualization image config: %w", err)
	}
	raw, err := marshalJSON(item.Raw)
	if err != nil {
		return domainvirtualization.Image{}, fmt.Errorf("marshal virtualization image raw: %w", err)
	}
	// Discovery refreshes provider facts without replacing the operator-owned cloud image catalog.
	if err := dbtx.DB(ctx, r.db).Exec(`
		INSERT INTO virtualization_images (id, provider, connection_id, external_id, name, status, os_type, architecture, size_bytes, config, raw, last_seen_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (provider, connection_id, external_id) DO UPDATE SET
			name = CASE WHEN virtualization_images.raw->>'managedBy' = 'soha' AND virtualization_images.config->>'sourceKind' = 'cloud_image' AND EXCLUDED.raw->>'managedBy' IS DISTINCT FROM 'soha'
				THEN virtualization_images.name ELSE EXCLUDED.name END,
			status = EXCLUDED.status,
			os_type = CASE WHEN virtualization_images.raw->>'managedBy' = 'soha' AND virtualization_images.config->>'sourceKind' = 'cloud_image' AND EXCLUDED.raw->>'managedBy' IS DISTINCT FROM 'soha'
				THEN virtualization_images.os_type ELSE EXCLUDED.os_type END,
			architecture = CASE WHEN virtualization_images.raw->>'managedBy' = 'soha' AND virtualization_images.config->>'sourceKind' = 'cloud_image' AND EXCLUDED.raw->>'managedBy' IS DISTINCT FROM 'soha'
				THEN virtualization_images.architecture ELSE EXCLUDED.architecture END,
			size_bytes = EXCLUDED.size_bytes,
			config = CASE WHEN virtualization_images.raw->>'managedBy' = 'soha' AND virtualization_images.config->>'sourceKind' = 'cloud_image' AND EXCLUDED.raw->>'managedBy' IS DISTINCT FROM 'soha'
				THEN virtualization_images.config ELSE EXCLUDED.config END,
			raw = CASE WHEN virtualization_images.raw->>'managedBy' = 'soha' AND virtualization_images.config->>'sourceKind' = 'cloud_image' AND EXCLUDED.raw->>'managedBy' IS DISTINCT FROM 'soha'
				THEN EXCLUDED.raw || '{"managedBy":"soha"}'::jsonb ELSE EXCLUDED.raw END,
			last_seen_at = EXCLUDED.last_seen_at,
			updated_at = EXCLUDED.updated_at
	`, item.ID, item.Provider, item.ConnectionID, item.ExternalID, item.Name, item.Status, nullableString(item.OSType), nullableString(item.Architecture), item.SizeBytes, string(config), string(raw), item.LastSeenAt, item.CreatedAt, item.UpdatedAt).Error; err != nil {
		return domainvirtualization.Image{}, fmt.Errorf("upsert virtualization image: %w", err)
	}
	return r.getImageByExternalKey(ctx, item.Provider, item.ConnectionID, item.ExternalID)
}

func (r *Repository) ListImages(ctx context.Context, filter domainvirtualization.ImageFilter) ([]domainvirtualization.Image, error) {
	query, args, limit, err := buildAssetListQuery(imageSelect(), "virtualization_images", filter.Provider, filter.ConnectionID, filter.Status, "", nil, filter.SortBy, filter.SortOrder, filter.Limit, filter.Page, filter.PageSize)
	if err != nil {
		return nil, err
	}
	extraClauses, extraArgs := imageExtraClauses(filter)
	searchClauses, searchArgs := buildMultiTokenSearchClauses(filter.Search, imageSearchExpressions(), virtualizationSearchSynonyms)
	extraClauses = append(extraClauses, searchClauses...)
	extraArgs = append(extraArgs, searchArgs...)
	query, args = injectExtraClauses(query, args, extraClauses, extraArgs)
	rows, err := dbtx.DB(ctx, r.db).Raw(query, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("query virtualization images: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]domainvirtualization.Image, 0, limit)
	for rows.Next() {
		item, scanErr := scanImage(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) GetImage(ctx context.Context, id string) (domainvirtualization.Image, error) {
	row := dbtx.DB(ctx, r.db).Raw(imageSelect()+` WHERE id = ? LIMIT 1`, strings.TrimSpace(id)).Row()
	return scanImageRow(row)
}

func (r *Repository) CountImages(ctx context.Context, filter domainvirtualization.ImageFilter) (int, error) {
	clauses, args := assetClauses(filter.Provider, filter.ConnectionID, filter.Status, "", nil)
	extraClauses, extraArgs := imageExtraClauses(filter)
	searchClauses, searchArgs := buildMultiTokenSearchClauses(filter.Search, imageSearchExpressions(), virtualizationSearchSynonyms)
	clauses = append(clauses, extraClauses...)
	clauses = append(clauses, searchClauses...)
	args = append(args, extraArgs...)
	args = append(args, searchArgs...)
	return r.count(ctx, "virtualization_images", clauses, args)
}

func (r *Repository) UpsertFlavor(ctx context.Context, item domainvirtualization.Flavor) (domainvirtualization.Flavor, error) {
	if item.ID == "" {
		item.ID = uuid.NewString()
	}
	if item.Status == "" {
		item.Status = "active"
	}
	now := time.Now().UTC()
	if item.CreatedAt.IsZero() {
		item.CreatedAt = now
	}
	item.UpdatedAt = now
	if item.LastSeenAt == nil {
		item.LastSeenAt = &now
	}
	config, err := marshalJSON(item.Config)
	if err != nil {
		return domainvirtualization.Flavor{}, fmt.Errorf("marshal virtualization flavor config: %w", err)
	}
	raw, err := marshalJSON(item.Raw)
	if err != nil {
		return domainvirtualization.Flavor{}, fmt.Errorf("marshal virtualization flavor raw: %w", err)
	}
	connectionID := strings.TrimSpace(item.ConnectionID)
	if connectionID == "" {
		if err := dbtx.DB(ctx, r.db).Exec(`
			INSERT INTO virtualization_flavors (id, provider, connection_id, external_id, name, status, cpu_cores, memory_mb, disk_gb, config, raw, last_seen_at, created_at, updated_at)
			VALUES (?, ?, NULL, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (provider, external_id) WHERE connection_id IS NULL DO UPDATE SET
				name = EXCLUDED.name,
				status = EXCLUDED.status,
				cpu_cores = EXCLUDED.cpu_cores,
				memory_mb = EXCLUDED.memory_mb,
				disk_gb = EXCLUDED.disk_gb,
				config = EXCLUDED.config,
				raw = EXCLUDED.raw,
				last_seen_at = EXCLUDED.last_seen_at,
				updated_at = EXCLUDED.updated_at
		`, item.ID, item.Provider, item.ExternalID, item.Name, item.Status, item.CPUCores, item.MemoryMB, item.DiskGB, string(config), string(raw), item.LastSeenAt, item.CreatedAt, item.UpdatedAt).Error; err != nil {
			return domainvirtualization.Flavor{}, fmt.Errorf("upsert global virtualization flavor: %w", err)
		}
		return r.getFlavorByExternalKey(ctx, item.Provider, "", item.ExternalID)
	}
	if err := dbtx.DB(ctx, r.db).Exec(`
		INSERT INTO virtualization_flavors (id, provider, connection_id, external_id, name, status, cpu_cores, memory_mb, disk_gb, config, raw, last_seen_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (provider, connection_id, external_id) WHERE connection_id IS NOT NULL DO UPDATE SET
			name = EXCLUDED.name,
			status = EXCLUDED.status,
			cpu_cores = EXCLUDED.cpu_cores,
			memory_mb = EXCLUDED.memory_mb,
			disk_gb = EXCLUDED.disk_gb,
			config = EXCLUDED.config,
			raw = EXCLUDED.raw,
			last_seen_at = EXCLUDED.last_seen_at,
			updated_at = EXCLUDED.updated_at
	`, item.ID, item.Provider, connectionID, item.ExternalID, item.Name, item.Status, item.CPUCores, item.MemoryMB, item.DiskGB, string(config), string(raw), item.LastSeenAt, item.CreatedAt, item.UpdatedAt).Error; err != nil {
		return domainvirtualization.Flavor{}, fmt.Errorf("upsert virtualization flavor: %w", err)
	}
	return r.getFlavorByExternalKey(ctx, item.Provider, connectionID, item.ExternalID)
}

func (r *Repository) GetFlavor(ctx context.Context, id string) (domainvirtualization.Flavor, error) {
	row := dbtx.DB(ctx, r.db).Raw(flavorSelect()+` WHERE id = ? LIMIT 1`, strings.TrimSpace(id)).Row()
	return scanFlavorRow(row)
}

func (r *Repository) ListFlavors(ctx context.Context, filter domainvirtualization.FlavorFilter) ([]domainvirtualization.Flavor, error) {
	query, args, limit, err := buildAssetListQuery(flavorSelect(), "virtualization_flavors", filter.Provider, filter.ConnectionID, filter.Status, "", nil, filter.SortBy, filter.SortOrder, filter.Limit, filter.Page, filter.PageSize)
	if err != nil {
		return nil, err
	}
	searchClauses, searchArgs := buildMultiTokenSearchClauses(filter.Search, flavorSearchExpressions(), virtualizationSearchSynonyms)
	query, args = injectExtraClauses(query, args, searchClauses, searchArgs)
	rows, err := dbtx.DB(ctx, r.db).Raw(query, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("query virtualization flavors: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]domainvirtualization.Flavor, 0, limit)
	for rows.Next() {
		item, scanErr := scanFlavor(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) CountFlavors(ctx context.Context, filter domainvirtualization.FlavorFilter) (int, error) {
	clauses, args := assetClauses(filter.Provider, filter.ConnectionID, filter.Status, "", nil)
	searchClauses, searchArgs := buildMultiTokenSearchClauses(filter.Search, flavorSearchExpressions(), virtualizationSearchSynonyms)
	clauses = append(clauses, searchClauses...)
	args = append(args, searchArgs...)
	return r.count(ctx, "virtualization_flavors", clauses, args)
}

func (r *Repository) CreateTask(ctx context.Context, item domainvirtualization.Task) (domainvirtualization.Task, error) {
	if item.ID == "" {
		item.ID = uuid.NewString()
	}
	if item.MaxRetries == 0 {
		item.MaxRetries = 1
	}
	if item.TimeoutSeconds == 0 {
		item.TimeoutSeconds = 1800
	}
	now := time.Now().UTC()
	item.CreatedAt = now
	item.UpdatedAt = now
	payload, err := marshalJSON(item.Payload)
	if err != nil {
		return domainvirtualization.Task{}, fmt.Errorf("marshal virtualization task payload: %w", err)
	}
	result, err := marshalJSON(item.Result)
	if err != nil {
		return domainvirtualization.Task{}, fmt.Errorf("marshal virtualization task result: %w", err)
	}
	if err := dbtx.DB(ctx, r.db).Exec(`
		INSERT INTO virtualization_tasks (
			id, provider, connection_id, vm_id, task_kind, status, requested_by, claimed_by_worker_id,
			attempt_count, max_retries, timeout_seconds, payload, result, started_at, last_heartbeat_at,
			finished_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, item.ID, item.Provider, nullableString(item.ConnectionID), nullableString(item.VMID), item.TaskKind, item.Status, nullableString(item.RequestedBy), nullableString(item.ClaimedByWorkerID), item.AttemptCount, item.MaxRetries, item.TimeoutSeconds, string(payload), string(result), item.StartedAt, item.LastHeartbeatAt, item.FinishedAt, item.CreatedAt, item.UpdatedAt).Error; err != nil {
		return domainvirtualization.Task{}, fmt.Errorf("create virtualization task: %w", err)
	}
	return item, nil
}

func (r *Repository) UpdateTask(ctx context.Context, item domainvirtualization.Task) (domainvirtualization.Task, error) {
	if item.TaskKind == "vm_create" && item.Status == "queued" && item.Payload["requireCapacity"] == true {
		return r.retryReservedTask(ctx, item)
	}
	return r.updateTask(ctx, item)
}

func (r *Repository) updateTask(ctx context.Context, item domainvirtualization.Task) (domainvirtualization.Task, error) {
	expectedUpdatedAt := item.UpdatedAt
	if item.MaxRetries == 0 {
		item.MaxRetries = 1
	}
	if item.TimeoutSeconds == 0 {
		item.TimeoutSeconds = 1800
	}
	item.UpdatedAt = time.Now().UTC()
	payload, err := marshalJSON(item.Payload)
	if err != nil {
		return domainvirtualization.Task{}, fmt.Errorf("marshal virtualization task payload: %w", err)
	}
	resultPayload, err := marshalJSON(item.Result)
	if err != nil {
		return domainvirtualization.Task{}, fmt.Errorf("marshal virtualization task result: %w", err)
	}
	query := `
		UPDATE virtualization_tasks
		SET vm_id = ?, status = ?, claimed_by_worker_id = ?, attempt_count = ?, max_retries = ?, timeout_seconds = ?,
		    result = ?, payload = ?, started_at = ?, last_heartbeat_at = ?, finished_at = ?, updated_at = ?
		WHERE id = ? AND updated_at = ?`
	args := []any{nullableString(item.VMID), item.Status, nullableString(item.ClaimedByWorkerID), item.AttemptCount, item.MaxRetries, item.TimeoutSeconds, string(resultPayload), string(payload), item.StartedAt, item.LastHeartbeatAt, item.FinishedAt, item.UpdatedAt, item.ID, expectedUpdatedAt}
	if strings.TrimSpace(item.ClaimedByWorkerID) != "" {
		query += ` AND claimed_by_worker_id = ? AND attempt_count = ?`
		if item.Payload["workerPoolId"] != nil && item.Result["workerBootstrapRevoked"] == true {
			// A worker's token cleanup receipt may arrive after its terminal
			// result. Keep the same status, worker, attempt and timestamp fence.
			query += ` AND (status IN ('running','canceling') OR status = ?)`
			args = append(args, strings.TrimSpace(item.ClaimedByWorkerID), item.AttemptCount, item.Status)
		} else {
			if item.Status == "running" {
				query += ` AND status = 'running'`
			} else if item.TaskKind == "vm_create" && item.Status == "canceling" {
				query += ` AND status IN ('running', 'canceling', 'failed', 'callback_timeout')`
			} else if item.TaskKind == "vm_create" && (item.Status == "completed" || item.Status == "canceled") {
				query += ` AND status IN ('running', 'canceling', 'callback_timeout')`
			} else {
				query += ` AND status IN ('running', 'canceling')`
			}
			args = append(args, strings.TrimSpace(item.ClaimedByWorkerID), item.AttemptCount)
		}
	}
	result := dbtx.DB(ctx, r.db).Exec(query, args...)
	if result.Error != nil {
		var pgError *pgconn.PgError
		if errors.As(result.Error, &pgError) && pgError.Code == "23505" && pgError.ConstraintName == "virtualization_task_provider_identity" {
			return domainvirtualization.Task{}, errors.Join(apperrors.ErrConflict, domainvirtualization.ErrProviderIdentityClaimed)
		}
		return domainvirtualization.Task{}, fmt.Errorf("update virtualization task: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return domainvirtualization.Task{}, fmt.Errorf("%w: virtualization task changed", apperrors.ErrConflict)
	}
	return r.GetTask(ctx, item.ID)
}

func (r *Repository) UpdateTaskResult(ctx context.Context, id string, taskResult map[string]any) error {
	resultPayload, err := marshalJSON(taskResult)
	if err != nil {
		return fmt.Errorf("marshal virtualization task result: %w", err)
	}
	result := dbtx.DB(ctx, r.db).Exec(`
		UPDATE virtualization_tasks
		SET result = ?, updated_at = ?
		WHERE id = ?
	`, string(resultPayload), time.Now().UTC(), strings.TrimSpace(id))
	if result.Error != nil {
		return fmt.Errorf("update virtualization task result: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) ClaimTask(ctx context.Context, workerID string, now time.Time) (domainvirtualization.Task, error) {
	task := domainvirtualization.Task{}
	err := dbtx.DB(ctx, r.db).Transaction(func(tx *gorm.DB) error {
		row := tx.Raw(taskSelect() + `
			WHERE status = 'queued'
			ORDER BY created_at ASC
			FOR UPDATE SKIP LOCKED
			LIMIT 1
		`).Row()
		item, scanErr := scanTaskRow(row)
		if scanErr != nil {
			return scanErr
		}
		item.Status = "running"
		item.ClaimedByWorkerID = strings.TrimSpace(workerID)
		item.AttemptCount++
		if item.MaxRetries == 0 {
			item.MaxRetries = 1
		}
		if item.TimeoutSeconds == 0 {
			item.TimeoutSeconds = 1800
		}
		item.StartedAt = &now
		item.LastHeartbeatAt = &now
		item.FinishedAt = nil
		item.UpdatedAt = now
		payload, marshalErr := marshalJSON(item.Payload)
		if marshalErr != nil {
			return fmt.Errorf("marshal claimed virtualization task payload: %w", marshalErr)
		}
		resultPayload, marshalErr := marshalJSON(item.Result)
		if marshalErr != nil {
			return fmt.Errorf("marshal claimed virtualization task result: %w", marshalErr)
		}
		update := tx.Exec(`
			UPDATE virtualization_tasks
			SET status = ?, claimed_by_worker_id = ?, attempt_count = ?, max_retries = ?, timeout_seconds = ?,
			    payload = ?, result = ?, started_at = ?, last_heartbeat_at = ?, finished_at = ?, updated_at = ?
			WHERE id = ? AND status = 'queued'
		`, item.Status, nullableString(item.ClaimedByWorkerID), item.AttemptCount, item.MaxRetries, item.TimeoutSeconds, string(payload), string(resultPayload), item.StartedAt, item.LastHeartbeatAt, item.FinishedAt, item.UpdatedAt, item.ID)
		if update.Error != nil {
			return fmt.Errorf("claim virtualization task update: %w", update.Error)
		}
		if update.RowsAffected == 0 {
			return ErrNotFound
		}
		task = item
		return nil
	})
	if errors.Is(err, ErrNotFound) || errors.Is(err, sql.ErrNoRows) {
		return domainvirtualization.Task{}, ErrNotFound
	}
	if err != nil {
		return domainvirtualization.Task{}, err
	}
	return task, nil
}

func (r *Repository) HeartbeatTask(ctx context.Context, taskID string, workerID string, now time.Time) error {
	result := dbtx.DB(ctx, r.db).Exec(`
		UPDATE virtualization_tasks
		SET last_heartbeat_at = ?, updated_at = ?
		WHERE id = ? AND claimed_by_worker_id = ? AND status = 'running'
	`, now, now, strings.TrimSpace(taskID), strings.TrimSpace(workerID))
	if result.Error != nil {
		return fmt.Errorf("heartbeat virtualization task: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) GetTask(ctx context.Context, id string) (domainvirtualization.Task, error) {
	row := dbtx.DB(ctx, r.db).Raw(taskSelect()+` WHERE id = ? LIMIT 1`, strings.TrimSpace(id)).Row()
	return scanTaskRow(row)
}

func (r *Repository) ListTasks(ctx context.Context, filter domainvirtualization.TaskFilter) ([]domainvirtualization.Task, error) {
	limit, offset := limitOffset(filter.Limit, filter.Page, filter.PageSize)
	query := taskSelect()
	clauses, args := taskClauses(filter)
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	if filter.ReconcileBefore != nil {
		query += " ORDER BY updated_at ASC, id ASC LIMIT ? OFFSET ?"
	} else {
		query += " ORDER BY created_at DESC LIMIT ? OFFSET ?"
	}
	args = append(args, limit, offset)
	rows, err := dbtx.DB(ctx, r.db).Raw(query, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("query virtualization tasks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]domainvirtualization.Task, 0, limit)
	for rows.Next() {
		item, scanErr := scanTask(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) CountTasks(ctx context.Context, filter domainvirtualization.TaskFilter) (int, error) {
	clauses, args := taskClauses(filter)
	return r.count(ctx, "virtualization_tasks", clauses, args)
}

func (r *Repository) ListTimedOutTasks(ctx context.Context, now time.Time, limit int) ([]domainvirtualization.Task, error) {
	limit = normalizedLimit(limit)
	rows, err := dbtx.DB(ctx, r.db).Raw(taskSelect()+`
		WHERE status = 'running'
		  AND COALESCE(last_heartbeat_at, started_at, created_at) + (timeout_seconds || ' seconds')::interval < ?
		ORDER BY COALESCE(last_heartbeat_at, started_at, created_at) ASC
		LIMIT ?
	`, now, limit).Rows()
	if err != nil {
		return nil, fmt.Errorf("query timed out virtualization tasks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]domainvirtualization.Task, 0, limit)
	for rows.Next() {
		item, scanErr := scanTask(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) CreateTaskLog(ctx context.Context, item domainvirtualization.TaskLog) error {
	if item.ID == "" {
		item.ID = uuid.NewString()
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = time.Now().UTC()
	}
	payload, err := marshalJSON(item.Payload)
	if err != nil {
		return fmt.Errorf("marshal virtualization task log payload: %w", err)
	}
	return dbtx.DB(ctx, r.db).Exec(`
		INSERT INTO virtualization_task_logs (id, task_id, log_level, message, payload, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, item.ID, item.TaskID, item.LogLevel, item.Message, string(payload), item.CreatedAt).Error
}

func (r *Repository) ListTaskLogs(ctx context.Context, taskID string, limit int) ([]domainvirtualization.TaskLog, error) {
	limit = normalizedLimit(limit)
	rows, err := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, task_id, log_level, message, payload, created_at
		FROM virtualization_task_logs
		WHERE task_id = ?
		ORDER BY created_at ASC
		LIMIT ?
	`, strings.TrimSpace(taskID), limit).Rows()
	if err != nil {
		return nil, fmt.Errorf("query virtualization task logs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]domainvirtualization.TaskLog, 0, limit)
	for rows.Next() {
		item, scanErr := scanTaskLog(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) saveConnection(ctx context.Context, item domainvirtualization.Connection, create bool) error {
	credential, err := marshalJSON(item.EncryptedCredential)
	if err != nil {
		return fmt.Errorf("marshal virtualization connection credential: %w", err)
	}
	config, err := marshalJSON(item.Config)
	if err != nil {
		return fmt.Errorf("marshal virtualization connection config: %w", err)
	}
	health, err := marshalJSON(item.Health)
	if err != nil {
		return fmt.Errorf("marshal virtualization connection health: %w", err)
	}
	if create {
		return dbtx.DB(ctx, r.db).Exec(`
			INSERT INTO virtualization_connections (
				id, provider, name, endpoint, kubernetes_cluster_id, default_namespace, enabled, verify_tls,
				encrypted_credential, config, health, last_synced_at, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, item.ID, item.Provider, item.Name, nullableString(item.Endpoint), nullableString(item.KubernetesClusterID), nullableString(item.DefaultNamespace), item.Enabled, item.VerifyTLS, string(credential), string(config), string(health), item.LastSyncedAt, item.CreatedAt, item.UpdatedAt).Error
	}
	result := dbtx.DB(ctx, r.db).Exec(`
		UPDATE virtualization_connections
		SET provider = ?, name = ?, endpoint = ?, kubernetes_cluster_id = ?, default_namespace = ?, enabled = ?,
		    verify_tls = ?, encrypted_credential = ?, config = ?, health = ?, updated_at = ?
		WHERE id = ?
	`, item.Provider, item.Name, nullableString(item.Endpoint), nullableString(item.KubernetesClusterID), nullableString(item.DefaultNamespace), item.Enabled, item.VerifyTLS, string(credential), string(config), string(health), item.UpdatedAt, item.ID)
	if result.Error != nil {
		return fmt.Errorf("update virtualization connection: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) UpdateConnectionHealth(ctx context.Context, id string, health map[string]any, lastSyncedAt *time.Time) (domainvirtualization.Connection, error) {
	payload, err := marshalJSON(health)
	if err != nil {
		return domainvirtualization.Connection{}, fmt.Errorf("marshal virtualization connection health: %w", err)
	}
	now := time.Now().UTC()
	var result *gorm.DB
	if lastSyncedAt != nil {
		result = dbtx.DB(ctx, r.db).Exec(`
			UPDATE virtualization_connections
			SET health = ?, last_synced_at = ?, updated_at = ?
			WHERE id = ?
		`, string(payload), *lastSyncedAt, now, strings.TrimSpace(id))
	} else {
		result = dbtx.DB(ctx, r.db).Exec(`
			UPDATE virtualization_connections
			SET health = ?, updated_at = ?
			WHERE id = ?
		`, string(payload), now, strings.TrimSpace(id))
	}
	if result.Error != nil {
		return domainvirtualization.Connection{}, fmt.Errorf("update virtualization connection health: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return domainvirtualization.Connection{}, ErrNotFound
	}
	return r.GetConnection(ctx, id)
}

func (r *Repository) MarkVMsStale(ctx context.Context, provider, connectionID string, seenBefore time.Time) error {
	return r.markAssetsStale(ctx, "virtualization_vms", provider, connectionID, seenBefore)
}

func (r *Repository) MarkImagesStale(ctx context.Context, provider, connectionID string, seenBefore time.Time) error {
	return r.markAssetsStale(ctx, "virtualization_images", provider, connectionID, seenBefore)
}

func (r *Repository) MarkFlavorsStale(ctx context.Context, provider, connectionID string, seenBefore time.Time) error {
	return r.markAssetsStale(ctx, "virtualization_flavors", provider, connectionID, seenBefore)
}

var (
	virtualizationMarkStaleQueries = map[string]string{
		"virtualization_vms": `
		UPDATE virtualization_vms
		SET status = 'stale', updated_at = ?
		WHERE provider = ? AND connection_id = ? AND last_seen_at < ? AND status <> 'deleted'
	`,
		"virtualization_images": `
		UPDATE virtualization_images
		SET status = 'stale', updated_at = ?
		WHERE provider = ? AND connection_id = ? AND last_seen_at < ? AND status <> 'deleted'
	`,
		"virtualization_flavors": `
		UPDATE virtualization_flavors
		SET status = 'stale', updated_at = ?
		WHERE provider = ? AND connection_id = ? AND last_seen_at < ? AND status <> 'deleted'
	`,
	}
	virtualizationCountQueries = map[string]string{
		"virtualization_connections": `SELECT COUNT(*) FROM virtualization_connections`,
		"virtualization_vms":         `SELECT COUNT(*) FROM virtualization_vms`,
		"virtualization_images":      `SELECT COUNT(*) FROM virtualization_images`,
		"virtualization_flavors":     `SELECT COUNT(*) FROM virtualization_flavors`,
		"virtualization_tasks":       `SELECT COUNT(*) FROM virtualization_tasks`,
	}
)

func (r *Repository) markAssetsStale(ctx context.Context, tableName, provider, connectionID string, seenBefore time.Time) error {
	tableName, err := safeTableName(tableName)
	if err != nil {
		return err
	}
	query, ok := virtualizationMarkStaleQueries[tableName]
	if !ok {
		return fmt.Errorf("unsupported virtualization stale table %q", tableName)
	}
	if err := dbtx.DB(ctx, r.db).Exec(query, time.Now().UTC(), strings.TrimSpace(provider), strings.TrimSpace(connectionID), seenBefore).Error; err != nil {
		return fmt.Errorf("mark %s stale: %w", tableName, err)
	}
	return nil
}

func connectionFromInput(input domainvirtualization.ConnectionInput) domainvirtualization.Connection {
	return domainvirtualization.Connection{
		ID:                   strings.TrimSpace(input.ID),
		Provider:             strings.TrimSpace(input.Provider),
		Name:                 strings.TrimSpace(input.Name),
		Endpoint:             strings.TrimSpace(input.Endpoint),
		KubernetesClusterID:  strings.TrimSpace(input.KubernetesClusterID),
		DefaultNamespace:     strings.TrimSpace(input.DefaultNamespace),
		Enabled:              input.Enabled,
		VerifyTLS:            input.VerifyTLS,
		EncryptedCredential:  input.EncryptedCredential,
		CredentialConfigured: len(input.EncryptedCredential) > 0,
		Config:               input.Config,
		Health:               input.Health,
	}
}

func scanConnection(rows *sql.Rows) (domainvirtualization.Connection, error) {
	var item domainvirtualization.Connection
	var endpoint, clusterID, namespace sql.NullString
	var credential, config, health []byte
	var lastSyncedAt sql.NullTime
	if err := rows.Scan(&item.ID, &item.Provider, &item.Name, &endpoint, &clusterID, &namespace, &item.Enabled, &item.VerifyTLS, &credential, &config, &health, &lastSyncedAt, &item.CreatedAt, &item.UpdatedAt); err != nil {
		return domainvirtualization.Connection{}, fmt.Errorf("scan virtualization connection: %w", err)
	}
	item.Endpoint = endpoint.String
	item.KubernetesClusterID = clusterID.String
	item.DefaultNamespace = namespace.String
	if lastSyncedAt.Valid {
		value := lastSyncedAt.Time
		item.LastSyncedAt = &value
	}
	unmarshalMap(credential, &item.EncryptedCredential)
	unmarshalMap(config, &item.Config)
	unmarshalMap(health, &item.Health)
	item.CredentialConfigured = len(item.EncryptedCredential) > 0
	return item, nil
}

func scanConnectionRow(row *sql.Row) (domainvirtualization.Connection, error) {
	var item domainvirtualization.Connection
	var endpoint, clusterID, namespace sql.NullString
	var credential, config, health []byte
	var lastSyncedAt sql.NullTime
	if err := row.Scan(&item.ID, &item.Provider, &item.Name, &endpoint, &clusterID, &namespace, &item.Enabled, &item.VerifyTLS, &credential, &config, &health, &lastSyncedAt, &item.CreatedAt, &item.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domainvirtualization.Connection{}, ErrNotFound
		}
		return domainvirtualization.Connection{}, fmt.Errorf("scan virtualization connection row: %w", err)
	}
	item.Endpoint = endpoint.String
	item.KubernetesClusterID = clusterID.String
	item.DefaultNamespace = namespace.String
	if lastSyncedAt.Valid {
		value := lastSyncedAt.Time
		item.LastSyncedAt = &value
	}
	unmarshalMap(credential, &item.EncryptedCredential)
	unmarshalMap(config, &item.Config)
	unmarshalMap(health, &item.Health)
	item.CredentialConfigured = len(item.EncryptedCredential) > 0
	return item, nil
}

func vmSelect() string {
	return `SELECT id, provider, connection_id, external_id, name, namespace, status, power_state, node_name, image_id, flavor_id, ip_addresses, labels, config, raw, last_seen_at, created_at, updated_at FROM virtualization_vms`
}

func imageSelect() string {
	return `SELECT id, provider, connection_id, external_id, name, status, os_type, architecture, size_bytes, config, raw, last_seen_at, created_at, updated_at FROM virtualization_images`
}

func flavorSelect() string {
	return `SELECT id, provider, connection_id, external_id, name, status, cpu_cores, memory_mb, disk_gb, config, raw, last_seen_at, created_at, updated_at FROM virtualization_flavors`
}

func taskSelect() string {
	return `SELECT id, provider, connection_id, vm_id, task_kind, status, requested_by, claimed_by_worker_id, attempt_count, max_retries, timeout_seconds, payload, result, started_at, last_heartbeat_at, finished_at, created_at, updated_at FROM virtualization_tasks`
}

func (r *Repository) getVMByExternalKey(ctx context.Context, provider, connectionID, externalID string) (domainvirtualization.VM, error) {
	row := dbtx.DB(ctx, r.db).Raw(vmSelect()+` WHERE provider = ? AND connection_id = ? AND external_id = ? LIMIT 1`, provider, connectionID, externalID).Row()
	return scanVMRow(row)
}

func (r *Repository) getImageByExternalKey(ctx context.Context, provider, connectionID, externalID string) (domainvirtualization.Image, error) {
	row := dbtx.DB(ctx, r.db).Raw(imageSelect()+` WHERE provider = ? AND connection_id = ? AND external_id = ? LIMIT 1`, provider, connectionID, externalID).Row()
	return scanImageRow(row)
}

func (r *Repository) getFlavorByExternalKey(ctx context.Context, provider, connectionID, externalID string) (domainvirtualization.Flavor, error) {
	if strings.TrimSpace(connectionID) == "" {
		row := dbtx.DB(ctx, r.db).Raw(flavorSelect()+` WHERE provider = ? AND connection_id IS NULL AND external_id = ? LIMIT 1`, provider, externalID).Row()
		return scanFlavorRow(row)
	}
	row := dbtx.DB(ctx, r.db).Raw(flavorSelect()+` WHERE provider = ? AND connection_id = ? AND external_id = ? LIMIT 1`, provider, connectionID, externalID).Row()
	return scanFlavorRow(row)
}

func scanVMList(rows *sql.Rows, err error, limit int) ([]domainvirtualization.VM, error) {
	if err != nil {
		return nil, fmt.Errorf("query virtualization vms: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]domainvirtualization.VM, 0, limit)
	for rows.Next() {
		item, scanErr := scanVM(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func scanVM(rows *sql.Rows) (domainvirtualization.VM, error) {
	var item domainvirtualization.VM
	var namespace, powerState, nodeName, imageID, flavorID sql.NullString
	var ipAddresses, labels, config, raw []byte
	var lastSeenAt sql.NullTime
	if err := rows.Scan(&item.ID, &item.Provider, &item.ConnectionID, &item.ExternalID, &item.Name, &namespace, &item.Status, &powerState, &nodeName, &imageID, &flavorID, &ipAddresses, &labels, &config, &raw, &lastSeenAt, &item.CreatedAt, &item.UpdatedAt); err != nil {
		return domainvirtualization.VM{}, fmt.Errorf("scan virtualization vm: %w", err)
	}
	item.Namespace = namespace.String
	item.PowerState = powerState.String
	item.NodeName = nodeName.String
	item.ImageID = imageID.String
	item.FlavorID = flavorID.String
	if lastSeenAt.Valid {
		value := lastSeenAt.Time
		item.LastSeenAt = &value
	}
	_ = json.Unmarshal(ipAddresses, &item.IPAddresses)
	unmarshalMap(labels, &item.Labels)
	unmarshalMap(config, &item.Config)
	unmarshalMap(raw, &item.Raw)
	return item, nil
}

func scanVMRow(row *sql.Row) (domainvirtualization.VM, error) {
	var item domainvirtualization.VM
	var namespace, powerState, nodeName, imageID, flavorID sql.NullString
	var ipAddresses, labels, config, raw []byte
	var lastSeenAt sql.NullTime
	if err := row.Scan(&item.ID, &item.Provider, &item.ConnectionID, &item.ExternalID, &item.Name, &namespace, &item.Status, &powerState, &nodeName, &imageID, &flavorID, &ipAddresses, &labels, &config, &raw, &lastSeenAt, &item.CreatedAt, &item.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domainvirtualization.VM{}, ErrNotFound
		}
		return domainvirtualization.VM{}, fmt.Errorf("scan virtualization vm row: %w", err)
	}
	item.Namespace = namespace.String
	item.PowerState = powerState.String
	item.NodeName = nodeName.String
	item.ImageID = imageID.String
	item.FlavorID = flavorID.String
	if lastSeenAt.Valid {
		value := lastSeenAt.Time
		item.LastSeenAt = &value
	}
	_ = json.Unmarshal(ipAddresses, &item.IPAddresses)
	unmarshalMap(labels, &item.Labels)
	unmarshalMap(config, &item.Config)
	unmarshalMap(raw, &item.Raw)
	return item, nil
}

func scanImage(rows *sql.Rows) (domainvirtualization.Image, error) {
	var item domainvirtualization.Image
	var osType, architecture sql.NullString
	var config, raw []byte
	var lastSeenAt sql.NullTime
	if err := rows.Scan(&item.ID, &item.Provider, &item.ConnectionID, &item.ExternalID, &item.Name, &item.Status, &osType, &architecture, &item.SizeBytes, &config, &raw, &lastSeenAt, &item.CreatedAt, &item.UpdatedAt); err != nil {
		return domainvirtualization.Image{}, fmt.Errorf("scan virtualization image: %w", err)
	}
	item.OSType = osType.String
	item.Architecture = architecture.String
	if lastSeenAt.Valid {
		value := lastSeenAt.Time
		item.LastSeenAt = &value
	}
	unmarshalMap(config, &item.Config)
	unmarshalMap(raw, &item.Raw)
	return item, nil
}

func scanImageRow(row *sql.Row) (domainvirtualization.Image, error) {
	var item domainvirtualization.Image
	var osType, architecture sql.NullString
	var config, raw []byte
	var lastSeenAt sql.NullTime
	if err := row.Scan(&item.ID, &item.Provider, &item.ConnectionID, &item.ExternalID, &item.Name, &item.Status, &osType, &architecture, &item.SizeBytes, &config, &raw, &lastSeenAt, &item.CreatedAt, &item.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domainvirtualization.Image{}, ErrNotFound
		}
		return domainvirtualization.Image{}, fmt.Errorf("scan virtualization image row: %w", err)
	}
	item.OSType = osType.String
	item.Architecture = architecture.String
	if lastSeenAt.Valid {
		value := lastSeenAt.Time
		item.LastSeenAt = &value
	}
	unmarshalMap(config, &item.Config)
	unmarshalMap(raw, &item.Raw)
	return item, nil
}

func scanFlavor(rows *sql.Rows) (domainvirtualization.Flavor, error) {
	var item domainvirtualization.Flavor
	var connectionID sql.NullString
	var config, raw []byte
	var lastSeenAt sql.NullTime
	if err := rows.Scan(&item.ID, &item.Provider, &connectionID, &item.ExternalID, &item.Name, &item.Status, &item.CPUCores, &item.MemoryMB, &item.DiskGB, &config, &raw, &lastSeenAt, &item.CreatedAt, &item.UpdatedAt); err != nil {
		return domainvirtualization.Flavor{}, fmt.Errorf("scan virtualization flavor: %w", err)
	}
	item.ConnectionID = connectionID.String
	if lastSeenAt.Valid {
		value := lastSeenAt.Time
		item.LastSeenAt = &value
	}
	unmarshalMap(config, &item.Config)
	unmarshalMap(raw, &item.Raw)
	return item, nil
}

func scanFlavorRow(row *sql.Row) (domainvirtualization.Flavor, error) {
	var item domainvirtualization.Flavor
	var connectionID sql.NullString
	var config, raw []byte
	var lastSeenAt sql.NullTime
	if err := row.Scan(&item.ID, &item.Provider, &connectionID, &item.ExternalID, &item.Name, &item.Status, &item.CPUCores, &item.MemoryMB, &item.DiskGB, &config, &raw, &lastSeenAt, &item.CreatedAt, &item.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domainvirtualization.Flavor{}, ErrNotFound
		}
		return domainvirtualization.Flavor{}, fmt.Errorf("scan virtualization flavor row: %w", err)
	}
	item.ConnectionID = connectionID.String
	if lastSeenAt.Valid {
		value := lastSeenAt.Time
		item.LastSeenAt = &value
	}
	unmarshalMap(config, &item.Config)
	unmarshalMap(raw, &item.Raw)
	return item, nil
}

func scanTask(rows *sql.Rows) (domainvirtualization.Task, error) {
	var item domainvirtualization.Task
	var connectionID, vmID, requestedBy, claimedByWorkerID sql.NullString
	var payload, result []byte
	var startedAt, lastHeartbeatAt, finishedAt sql.NullTime
	if err := rows.Scan(&item.ID, &item.Provider, &connectionID, &vmID, &item.TaskKind, &item.Status, &requestedBy, &claimedByWorkerID, &item.AttemptCount, &item.MaxRetries, &item.TimeoutSeconds, &payload, &result, &startedAt, &lastHeartbeatAt, &finishedAt, &item.CreatedAt, &item.UpdatedAt); err != nil {
		return domainvirtualization.Task{}, fmt.Errorf("scan virtualization task: %w", err)
	}
	item.ConnectionID = connectionID.String
	item.VMID = vmID.String
	item.RequestedBy = requestedBy.String
	item.ClaimedByWorkerID = claimedByWorkerID.String
	unmarshalMap(payload, &item.Payload)
	unmarshalMap(result, &item.Result)
	if startedAt.Valid {
		value := startedAt.Time
		item.StartedAt = &value
	}
	if lastHeartbeatAt.Valid {
		value := lastHeartbeatAt.Time
		item.LastHeartbeatAt = &value
	}
	if finishedAt.Valid {
		value := finishedAt.Time
		item.FinishedAt = &value
	}
	return item, nil
}

func scanTaskRow(row *sql.Row) (domainvirtualization.Task, error) {
	var item domainvirtualization.Task
	var connectionID, vmID, requestedBy, claimedByWorkerID sql.NullString
	var payload, result []byte
	var startedAt, lastHeartbeatAt, finishedAt sql.NullTime
	if err := row.Scan(&item.ID, &item.Provider, &connectionID, &vmID, &item.TaskKind, &item.Status, &requestedBy, &claimedByWorkerID, &item.AttemptCount, &item.MaxRetries, &item.TimeoutSeconds, &payload, &result, &startedAt, &lastHeartbeatAt, &finishedAt, &item.CreatedAt, &item.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domainvirtualization.Task{}, ErrNotFound
		}
		return domainvirtualization.Task{}, fmt.Errorf("scan virtualization task row: %w", err)
	}
	item.ConnectionID = connectionID.String
	item.VMID = vmID.String
	item.RequestedBy = requestedBy.String
	item.ClaimedByWorkerID = claimedByWorkerID.String
	unmarshalMap(payload, &item.Payload)
	unmarshalMap(result, &item.Result)
	if startedAt.Valid {
		value := startedAt.Time
		item.StartedAt = &value
	}
	if lastHeartbeatAt.Valid {
		value := lastHeartbeatAt.Time
		item.LastHeartbeatAt = &value
	}
	if finishedAt.Valid {
		value := finishedAt.Time
		item.FinishedAt = &value
	}
	return item, nil
}

func scanTaskLog(rows *sql.Rows) (domainvirtualization.TaskLog, error) {
	var item domainvirtualization.TaskLog
	var payload []byte
	if err := rows.Scan(&item.ID, &item.TaskID, &item.LogLevel, &item.Message, &payload, &item.CreatedAt); err != nil {
		return domainvirtualization.TaskLog{}, fmt.Errorf("scan virtualization task log: %w", err)
	}
	unmarshalMap(payload, &item.Payload)
	return item, nil
}

func normalizeSortDirection(order, defaultDir string) string {
	switch strings.ToLower(strings.TrimSpace(order)) {
	case "asc", "ascend":
		return "ASC"
	case "desc", "descend":
		return "DESC"
	default:
		if strings.EqualFold(defaultDir, "ASC") {
			return "ASC"
		}
		return "DESC"
	}
}

type virtualizationOrderSpec struct {
	primary    string
	secondary  string
	tieBreaker string
}

func formatVirtualizationOrderSpec(dir string, spec virtualizationOrderSpec) string {
	order := " DESC"
	if dir == "ASC" {
		order = " ASC"
	}
	clause := spec.primary + order
	if spec.secondary != "" {
		clause += ", " + spec.secondary + order
	}
	return clause + spec.tieBreaker
}

var (
	virtualizationVMOrderSpecs = map[string]virtualizationOrderSpec{
		"name": {primary: "LOWER(virtualization_vms.name)", tieBreaker: ", virtualization_vms.updated_at DESC"},
		"status": {primary: `CASE
				WHEN LOWER(COALESCE(virtualization_vms.status, '')) IN ('failed', 'error', 'degraded', 'stale', 'unknown')
					OR LOWER(COALESCE(virtualization_vms.power_state, '')) IN ('failed', 'error', 'degraded', 'stale', 'unknown') THEN 0
				WHEN LOWER(COALESCE(NULLIF(virtualization_vms.power_state, ''), virtualization_vms.status, '')) IN ('pending', 'creating', 'starting', 'stopping', 'restarting', 'migrating') THEN 1
				WHEN LOWER(COALESCE(NULLIF(virtualization_vms.power_state, ''), virtualization_vms.status, '')) IN ('stopped', 'shutoff', 'paused') THEN 2
				WHEN LOWER(COALESCE(NULLIF(virtualization_vms.power_state, ''), virtualization_vms.status, '')) IN ('running', 'ready', 'online') THEN 3
				ELSE 4
			END`, tieBreaker: ", LOWER(virtualization_vms.name) ASC"},
		"powerState": {primary: `CASE
				WHEN LOWER(COALESCE(virtualization_vms.status, '')) IN ('failed', 'error', 'degraded', 'stale', 'unknown')
					OR LOWER(COALESCE(virtualization_vms.power_state, '')) IN ('failed', 'error', 'degraded', 'stale', 'unknown') THEN 0
				WHEN LOWER(COALESCE(NULLIF(virtualization_vms.power_state, ''), virtualization_vms.status, '')) IN ('pending', 'creating', 'starting', 'stopping', 'restarting', 'migrating') THEN 1
				WHEN LOWER(COALESCE(NULLIF(virtualization_vms.power_state, ''), virtualization_vms.status, '')) IN ('stopped', 'shutoff', 'paused') THEN 2
				WHEN LOWER(COALESCE(NULLIF(virtualization_vms.power_state, ''), virtualization_vms.status, '')) IN ('running', 'ready', 'online') THEN 3
				ELSE 4
			END`, tieBreaker: ", LOWER(virtualization_vms.name) ASC"},
		"provider":       {primary: "LOWER(virtualization_vms.provider)", tieBreaker: ", LOWER(virtualization_vms.name) ASC"},
		"nodeName":       {primary: "LOWER(COALESCE(NULLIF(virtualization_vms.node_name, ''), virtualization_vms.namespace, ''))", tieBreaker: ", LOWER(virtualization_vms.name) ASC"},
		"connectionName": {primary: "COALESCE((SELECT LOWER(c.name) FROM virtualization_connections c WHERE c.id = virtualization_vms.connection_id), '')", tieBreaker: ", LOWER(virtualization_vms.name) ASC"},
		"resources": {
			primary:    "COALESCE((SELECT f.cpu_cores FROM virtualization_flavors f WHERE f.id = virtualization_vms.flavor_id), CASE WHEN COALESCE(virtualization_vms.config->>'cpu', '') ~ '^[0-9]{1,9}$' THEN CAST(virtualization_vms.config->>'cpu' AS INTEGER) ELSE 0 END, 0)",
			secondary:  "COALESCE((SELECT f.memory_mb FROM virtualization_flavors f WHERE f.id = virtualization_vms.flavor_id), CASE WHEN COALESCE(virtualization_vms.config->>'memoryMiB', '') ~ '^[0-9]{1,9}$' THEN CAST(virtualization_vms.config->>'memoryMiB' AS INTEGER) ELSE 0 END, 0)",
			tieBreaker: ", LOWER(virtualization_vms.name) ASC",
		},
		"ipAddresses":   {primary: "LOWER(COALESCE(CAST(virtualization_vms.ip_addresses AS TEXT), ''))", tieBreaker: ", LOWER(virtualization_vms.name) ASC"},
		"bootImageName": {primary: "COALESCE((SELECT LOWER(i.name) FROM virtualization_images i WHERE i.id = virtualization_vms.image_id), LOWER(COALESCE(virtualization_vms.image_id, '')))", tieBreaker: ", LOWER(virtualization_vms.name) ASC"},
		"createdAt":     {primary: "virtualization_vms.created_at"},
		"updatedAt":     {primary: "virtualization_vms.updated_at"},
	}
	virtualizationImageOrderSpecs = map[string]virtualizationOrderSpec{
		"name":           {primary: "LOWER(virtualization_images.name)", tieBreaker: ", virtualization_images.updated_at DESC"},
		"provider":       {primary: "LOWER(virtualization_images.provider)", tieBreaker: ", LOWER(virtualization_images.name) ASC"},
		"connectionName": {primary: "COALESCE((SELECT LOWER(c.name) FROM virtualization_connections c WHERE c.id = virtualization_images.connection_id), '')", tieBreaker: ", LOWER(virtualization_images.name) ASC"},
		"type":           {primary: "LOWER(COALESCE(NULLIF(virtualization_images.config->>'assetKind', ''), NULLIF(virtualization_images.config->>'sourceKind', ''), NULLIF(virtualization_images.config->>'source', ''), ''))", tieBreaker: ", LOWER(virtualization_images.name) ASC"},
		"sourceRef":      {primary: "LOWER(COALESCE(NULLIF(virtualization_images.config->>'sourceRef', ''), virtualization_images.external_id, ''))", tieBreaker: ", LOWER(virtualization_images.name) ASC"},
		"ready":          {primary: "CASE WHEN LOWER(COALESCE(virtualization_images.status, '')) IN ('failed', 'error', 'unavailable') OR LOWER(COALESCE(virtualization_images.config->>'active', '')) = 'false' THEN 0 ELSE 1 END", tieBreaker: ", LOWER(virtualization_images.name) ASC"},
		"sizeGiB":        {primary: "virtualization_images.size_bytes", tieBreaker: ", LOWER(virtualization_images.name) ASC"},
		"sizeBytes":      {primary: "virtualization_images.size_bytes", tieBreaker: ", LOWER(virtualization_images.name) ASC"},
		"status": {primary: `CASE
				WHEN LOWER(COALESCE(virtualization_images.status, '')) IN ('failed', 'error', 'unavailable') THEN 0
				WHEN LOWER(COALESCE(virtualization_images.status, '')) IN ('pending', 'syncing', 'downloading') THEN 1
				WHEN LOWER(COALESCE(virtualization_images.status, '')) IN ('active', 'ready', 'available') THEN 2
				ELSE 3
			END`, tieBreaker: ", LOWER(virtualization_images.name) ASC"},
		"updatedAt": {primary: "virtualization_images.updated_at"},
	}
	virtualizationFlavorOrderSpecs = map[string]virtualizationOrderSpec{
		"name":      {primary: "LOWER(virtualization_flavors.name)", tieBreaker: ", virtualization_flavors.updated_at DESC"},
		"cpu":       {primary: "virtualization_flavors.cpu_cores", tieBreaker: ", LOWER(virtualization_flavors.name) ASC"},
		"memoryMiB": {primary: "virtualization_flavors.memory_mb", tieBreaker: ", LOWER(virtualization_flavors.name) ASC"},
		"diskGiB":   {primary: "virtualization_flavors.disk_gb", tieBreaker: ", LOWER(virtualization_flavors.name) ASC"},
		"status":    {primary: "LOWER(COALESCE(virtualization_flavors.status, ''))", tieBreaker: ", LOWER(virtualization_flavors.name) ASC"},
		"updatedAt": {primary: "virtualization_flavors.updated_at"},
	}
)

func buildVirtualizationOrderBy(tableName, sortBy, sortOrder string) string {
	dir := normalizeSortDirection(sortOrder, "DESC")
	key := strings.TrimSpace(sortBy)
	var specs map[string]virtualizationOrderSpec
	switch tableName {
	case "virtualization_vms":
		specs = virtualizationVMOrderSpecs
	case "virtualization_images":
		specs = virtualizationImageOrderSpecs
	case "virtualization_flavors":
		specs = virtualizationFlavorOrderSpecs
	default:
		return tableName + ".updated_at DESC"
	}
	if spec, ok := specs[key]; ok {
		return formatVirtualizationOrderSpec(dir, spec)
	}
	return tableName + ".updated_at DESC"
}

func buildAssetListQuery(selectSQL, tableName, provider, connectionID, status, search string, searchColumns []string, sortBy, sortOrder string, rawLimit, page, pageSize int) (string, []any, int, error) {
	tableName, err := safeTableName(tableName)
	if err != nil {
		return "", nil, 0, err
	}
	limit, offset := limitOffset(rawLimit, page, pageSize)
	query := selectSQL
	clauses, args := assetClauses(provider, connectionID, status, search, searchColumns)
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY " + buildVirtualizationOrderBy(tableName, sortBy, sortOrder) + " LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	return query, args, limit, nil
}

func assetClauses(provider, connectionID, status, search string, searchColumns []string) ([]string, []any) {
	args := []any{}
	clauses := []string{}
	if value := strings.TrimSpace(provider); value != "" {
		clauses = append(clauses, "provider = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(connectionID); value != "" {
		clauses = append(clauses, "connection_id = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(status); value != "" {
		clauses = append(clauses, "status = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(search); value != "" && len(searchColumns) > 0 {
		searchClause := make([]string, 0, len(searchColumns))
		searchArg := "%" + strings.ToLower(value) + "%"
		for _, column := range searchColumns {
			searchClause = append(searchClause, fmt.Sprintf("LOWER(%s) LIKE ?", column))
			args = append(args, searchArg)
		}
		clauses = append(clauses, "("+strings.Join(searchClause, " OR ")+")")
	}
	return clauses, args
}

var virtualizationSearchSynonyms = map[string][]string{
	"运行中": {"running"},
	"运行":  {"running"},
	"已停止": {"stopped"},
	"停止":  {"stopped"},
	"异常":  {"failed", "error", "degraded", "unavailable"},
	"失败":  {"failed", "error"},
	"健康":  {"healthy"},
	"降级":  {"degraded"},
	"启用":  {"enabled", "active"},
	"禁用":  {"disabled"},
	"停用":  {"disabled"},
}

func escapeSQLLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func buildMultiTokenSearchClauses(search string, predicates []string, synonyms map[string][]string) ([]string, []any) {
	tokens := strings.Fields(strings.ToLower(strings.TrimSpace(search)))
	if len(tokens) > 6 {
		tokens = tokens[:6]
	}
	if len(tokens) == 0 || len(predicates) == 0 {
		return nil, nil
	}
	clauses := make([]string, 0, len(tokens))
	args := make([]any, 0, len(tokens)*len(predicates))
	for _, token := range tokens {
		expanded := []string{token}
		for _, alt := range synonyms[token] {
			if alt != "" && alt != token {
				expanded = append(expanded, alt)
				if len(expanded) >= 3 {
					break
				}
			}
		}
		parts := make([]string, 0, len(predicates)*len(expanded))
		for _, candidate := range expanded {
			pattern := "%" + escapeSQLLike(candidate) + "%"
			for _, predicate := range predicates {
				predicate = strings.ReplaceAll(predicate, "LIKE ?", `LIKE ? ESCAPE '\'`)
				parts = append(parts, predicate)
				args = append(args, pattern)
			}
		}
		clauses = append(clauses, "("+strings.Join(parts, " OR ")+")")
	}
	return clauses, args
}

func vmSearchExpressions() []string {
	return []string{
		"LOWER(COALESCE(name, '')) LIKE ?",
		"LOWER(COALESCE(external_id, '')) LIKE ?",
		"LOWER(COALESCE(provider, '')) LIKE ?",
		"LOWER(COALESCE(connection_id, '')) LIKE ?",
		"LOWER(COALESCE(namespace, '')) LIKE ?",
		"LOWER(COALESCE(node_name, '')) LIKE ?",
		"LOWER(COALESCE(status, '')) LIKE ?",
		"LOWER(COALESCE(power_state, '')) LIKE ?",
		"LOWER(COALESCE(CAST(ip_addresses AS TEXT), '')) LIKE ?",
		"LOWER(COALESCE(CAST(labels AS TEXT), '')) LIKE ?",
		"EXISTS (SELECT 1 FROM virtualization_connections c WHERE c.id = virtualization_vms.connection_id AND LOWER(c.name) LIKE ?)",
	}
}

func imageSearchExpressions() []string {
	return []string{
		"LOWER(COALESCE(name, '')) LIKE ?",
		"LOWER(COALESCE(external_id, '')) LIKE ?",
		"LOWER(COALESCE(provider, '')) LIKE ?",
		"LOWER(COALESCE(connection_id, '')) LIKE ?",
		"LOWER(COALESCE(status, '')) LIKE ?",
		"LOWER(COALESCE(os_type, '')) LIKE ?",
		"LOWER(COALESCE(architecture, '')) LIKE ?",
		"EXISTS (SELECT 1 FROM virtualization_connections c WHERE c.id = virtualization_images.connection_id AND LOWER(c.name) LIKE ?)",
	}
}

func flavorSearchExpressions() []string {
	return []string{
		"LOWER(COALESCE(name, '')) LIKE ?",
		"LOWER(COALESCE(external_id, '')) LIKE ?",
		"LOWER(COALESCE(provider, '')) LIKE ?",
		"LOWER(COALESCE(status, '')) LIKE ?",
		"LOWER(CAST(cpu_cores AS TEXT)) LIKE ?",
		"LOWER(CAST(memory_mb AS TEXT)) LIKE ?",
		"LOWER(CAST(disk_gb AS TEXT)) LIKE ?",
	}
}

func connectionSearchExpressions() []string {
	return []string{
		"LOWER(COALESCE(name, '')) LIKE ?",
		"LOWER(COALESCE(provider, '')) LIKE ?",
		"LOWER(COALESCE(endpoint, '')) LIKE ?",
		"LOWER(COALESCE(kubernetes_cluster_id, '')) LIKE ?",
		"LOWER(COALESCE(status, '')) LIKE ?",
	}
}

func connectionClauses(filter domainvirtualization.ConnectionFilter) ([]string, []any) {
	args := []any{}
	clauses := []string{}
	if value := strings.TrimSpace(filter.Provider); value != "" {
		clauses = append(clauses, "provider = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.KubernetesClusterID); value != "" {
		clauses = append(clauses, "kubernetes_cluster_id = ?")
		args = append(args, value)
	}
	if filter.Enabled != nil {
		clauses = append(clauses, "enabled = ?")
		args = append(args, *filter.Enabled)
	}
	searchClauses, searchArgs := buildMultiTokenSearchClauses(filter.Search, connectionSearchExpressions(), virtualizationSearchSynonyms)
	clauses = append(clauses, searchClauses...)
	args = append(args, searchArgs...)
	return clauses, args
}

func vmExtraClauses(filter domainvirtualization.VMFilter) ([]string, []any) {
	clauses := []string{}
	args := []any{}
	if value := strings.TrimSpace(filter.Namespace); value != "" {
		clauses = append(clauses, "namespace = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.Owner); value != "" {
		clauses = append(clauses, "LOWER(COALESCE(labels->>'soha.io/owner', '')) = LOWER(?)")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.Team); value != "" {
		clauses = append(clauses, "LOWER(COALESCE(labels->>'soha.io/team', '')) = LOWER(?)")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.Environment); value != "" {
		clauses = append(clauses, "LOWER(COALESCE(labels->>'soha.io/env', '')) = LOWER(?)")
		args = append(args, value)
	}
	if strings.TrimSpace(filter.Status) == "" {
		clauses = append(clauses, "status <> ?")
		args = append(args, "deleted")
	}
	return clauses, args
}

func imageExtraClauses(filter domainvirtualization.ImageFilter) ([]string, []any) {
	var sourceKinds []string
	switch strings.ToLower(strings.TrimSpace(filter.Category)) {
	case "catalog":
		sourceKinds = []string{"iso", "template", "cloud_image", "lxc_template", "datasource", "pvc"}
	case "storage":
		sourceKinds = []string{"storage", "storage_content", "image", "images", "rootdir", "datavolume", "persistentvolumeclaim"}
	default:
		return nil, nil
	}
	clause := fmt.Sprintf("LOWER(COALESCE(NULLIF(config->>'sourceKind', ''), NULLIF(config->>'assetKind', ''), NULLIF(config->>'source', ''), '')) IN (%s)", placeholders(len(sourceKinds)))
	args := make([]any, len(sourceKinds))
	for index, kind := range sourceKinds {
		args[index] = kind
	}
	return []string{clause}, args
}

func taskClauses(filter domainvirtualization.TaskFilter) ([]string, []any) {
	args := []any{}
	clauses := []string{}
	if filter.ReconcileBefore != nil {
		clauses = append(clauses, "updated_at < ?")
		args = append(args, *filter.ReconcileBefore)
	}
	if value := strings.TrimSpace(filter.Provider); value != "" {
		clauses = append(clauses, "provider = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.ConnectionID); value != "" {
		clauses = append(clauses, "connection_id = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.VMID); value != "" {
		clauses = append(clauses, "vm_id = ?")
		args = append(args, value)
	}
	if len(filter.Statuses) > 0 {
		statuses := make([]string, 0, len(filter.Statuses))
		for _, status := range filter.Statuses {
			if trimmed := strings.TrimSpace(status); trimmed != "" {
				statuses = append(statuses, trimmed)
			}
		}
		if len(statuses) > 0 {
			clauses = append(clauses, fmt.Sprintf("status IN (%s)", placeholders(len(statuses))))
			for _, status := range statuses {
				args = append(args, status)
			}
		}
	} else if value := strings.TrimSpace(filter.Status); value != "" {
		clauses = append(clauses, "status = ?")
		args = append(args, value)
	}
	if filter.Abnormal {
		clauses = append(clauses, "status IN (?, ?)")
		args = append(args, "failed", "callback_timeout")
	}
	if filter.Pending {
		clauses = append(clauses, "status IN (?, ?)")
		args = append(args, "queued", "running")
	}
	if filter.PersonalGuestOwnerID != "" {
		clauses = append(clauses, "(task_kind NOT IN (?,?) OR requested_by = ?)")
		args = append(args, "personal_guest_prepare", "personal_guest_tools", filter.PersonalGuestOwnerID)
	}
	kindClauses, kindArgs := taskKindClauses(filter)
	clauses, args = append(clauses, kindClauses...), append(args, kindArgs...)
	if value := strings.TrimSpace(filter.Search); value != "" {
		search := "%" + strings.ToLower(value) + "%"
		clauses = append(clauses, "(LOWER(task_kind) LIKE ? OR LOWER(status) LIKE ? OR LOWER(vm_id) LIKE ? OR LOWER(connection_id) LIKE ?)")
		args = append(args, search, search, search, search)
	}
	return clauses, args
}

func placeholders(count int) string {
	if count <= 0 {
		return ""
	}
	items := make([]string, count)
	for i := range items {
		items[i] = "?"
	}
	return strings.Join(items, ", ")
}

func injectExtraClauses(query string, args []any, clauses []string, extraArgs []any) (string, []any) {
	if len(clauses) == 0 {
		return query, args
	}
	clauseSQL := strings.Join(clauses, " AND ")
	if strings.Contains(query, " WHERE ") {
		query = strings.Replace(query, " ORDER BY", " AND "+clauseSQL+" ORDER BY", 1)
	} else {
		query = strings.Replace(query, " ORDER BY", " WHERE "+clauseSQL+" ORDER BY", 1)
	}
	if len(args) >= 2 {
		args = append(args[:len(args)-2], append(extraArgs, args[len(args)-2:]...)...)
	} else {
		args = append(args, extraArgs...)
	}
	return query, args
}

func (r *Repository) count(ctx context.Context, tableName string, clauses []string, args []any) (int, error) {
	tableName, err := safeTableName(tableName)
	if err != nil {
		return 0, err
	}
	query := virtualizationCountQueries[tableName]
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	var total int
	if err := dbtx.DB(ctx, r.db).Raw(query, args...).Row().Scan(&total); err != nil {
		return 0, fmt.Errorf("count %s: %w", tableName, err)
	}
	return total, nil
}

func safeTableName(tableName string) (string, error) {
	tableName = strings.TrimSpace(tableName)
	if allowedTableNames[tableName] {
		return tableName, nil
	}
	return "", fmt.Errorf("unsupported virtualization repository table %q", tableName)
}

func marshalJSON(value any) ([]byte, error) {
	if value == nil {
		return []byte("{}"), nil
	}
	return json.Marshal(value)
}

func marshalJSONDefault(value any, fallback any) ([]byte, error) {
	if value == nil {
		return json.Marshal(fallback)
	}
	return json.Marshal(value)
}

func unmarshalMap(raw []byte, target *map[string]any) {
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, target)
	}
	if *target == nil {
		*target = map[string]any{}
	}
}

func nullableString(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return strings.TrimSpace(value)
}

func normalizedLimit(limit int) int {
	if limit <= 0 || limit > 500 {
		return 50
	}
	return limit
}

func normalizedPage(page int) int {
	if page <= 0 {
		return 1
	}
	return page
}

func limitOffset(limit, page, pageSize int) (int, int) {
	size := normalizedLimit(limit)
	if pageSize > 0 {
		size = normalizedLimit(pageSize)
	}
	currentPage := normalizedPage(page)
	return size, (currentPage - 1) * size
}

func taskKindClauses(filter domainvirtualization.TaskFilter) ([]string, []any) {
	clauses := []string{}
	args := []any{}
	if len(filter.TaskKinds) > 0 {
		kinds := make([]string, 0, len(filter.TaskKinds))
		for _, kind := range filter.TaskKinds {
			if trimmed := strings.TrimSpace(kind); trimmed != "" {
				kinds = append(kinds, trimmed)
			}
		}
		if len(kinds) > 0 {
			clauses = append(clauses, fmt.Sprintf("task_kind IN (%s)", placeholders(len(kinds))))
			for _, kind := range kinds {
				args = append(args, kind)
			}
		}
	} else if value := strings.TrimSpace(filter.TaskKind); value != "" {
		clauses = append(clauses, "task_kind = ?")
		args = append(args, value)
	}
	return clauses, args
}
