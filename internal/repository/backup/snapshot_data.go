package backup

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	domainbackup "github.com/opensoha/soha/internal/domain/backup"
	"gorm.io/gorm"
)

type applyFunc func(*gorm.DB, []byte) error

type tableSpec struct {
	name      string
	selectSQL string
	apply     applyFunc
}

type SnapshotData struct {
	db *gorm.DB
}

func NewSnapshotData(db *gorm.DB) *SnapshotData {
	return &SnapshotData{db: db}
}

func (s *SnapshotData) SchemaMigrationVersion(ctx context.Context) (int, error) {
	rows, err := s.db.WithContext(ctx).Raw(`SELECT filename FROM public.schema_migrations`).Rows()
	if err != nil {
		return 0, fmt.Errorf("load schema migration version: %w", err)
	}
	defer func() { _ = rows.Close() }()
	version := 0
	for rows.Next() {
		var filename string
		if err := rows.Scan(&filename); err != nil {
			return 0, fmt.Errorf("scan schema migration filename: %w", err)
		}
		if current := migrationVersion(filename); current > version {
			version = current
		}
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("load schema migration version: %w", err)
	}
	return version, nil
}

func (s *SnapshotData) Snapshot(ctx context.Context) ([]domainbackup.TableSnapshot, error) {
	snapshots := make([]domainbackup.TableSnapshot, 0, len(snapshotTableSpecs))
	for _, spec := range snapshotTableSpecs {
		raw, err := s.readTable(ctx, spec.selectSQL)
		if err != nil {
			return nil, fmt.Errorf("snapshot table %s: %w", spec.name, err)
		}
		count, err := countRows(raw)
		if err != nil {
			return nil, fmt.Errorf("count snapshot table %s: %w", spec.name, err)
		}
		snapshots = append(snapshots, domainbackup.TableSnapshot{Name: spec.name, RowCount: count, Rows: raw})
	}
	return snapshots, nil
}

func (s *SnapshotData) Restore(ctx context.Context, snapshot domainbackup.Snapshot) ([]string, error) {
	restored := make([]string, 0, len(snapshot.Tables))
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, spec := range snapshotTableSpecs {
			table := findTable(snapshot, spec.name)
			if table == nil {
				continue
			}
			if err := spec.apply(tx, table.Rows); err != nil {
				return fmt.Errorf("restore table %s: %w", spec.name, err)
			}
			restored = append(restored, spec.name)
		}
		if applications := findTable(snapshot, "identity_applications"); applications != nil {
			if err := applyIdentityApplicationProviderLinks(tx, applications.Rows); err != nil {
				return fmt.Errorf("restore identity application provider links: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return restored, nil
}

func (s *SnapshotData) readTable(ctx context.Context, query string) ([]byte, error) {
	var raw []byte
	if err := s.db.WithContext(ctx).Raw(query).Row().Scan(&raw); err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return []byte("[]"), nil
	}
	return raw, nil
}

func countRows(raw []byte) (int, error) {
	var rows []json.RawMessage
	if err := json.Unmarshal(raw, &rows); err != nil {
		return 0, err
	}
	return len(rows), nil
}

func findTable(snapshot domainbackup.Snapshot, name string) *domainbackup.TableSnapshot {
	for index := range snapshot.Tables {
		if snapshot.Tables[index].Name == name {
			return &snapshot.Tables[index]
		}
	}
	return nil
}

func migrationVersion(filename string) int {
	base := strings.TrimSpace(filename)
	if slash := strings.LastIndex(base, "/"); slash >= 0 {
		base = base[slash+1:]
	}
	prefix, _, found := strings.Cut(base, "_")
	if !found {
		return 0
	}
	value, err := strconv.Atoi(prefix)
	if err != nil || value < 0 {
		return 0
	}
	return value
}

func replaceTableSpec(name, table string) tableSpec {
	return tableSpec{
		name:      name,
		selectSQL: aggregateSQL(table),
		apply: func(tx *gorm.DB, rows []byte) error {
			if err := tx.Exec(`DELETE FROM public.` + table).Error; err != nil {
				return err
			}
			return tx.Exec(`INSERT INTO public.`+table+` SELECT * FROM jsonb_populate_recordset(NULL::public.`+table+`, ?::jsonb)`, string(rows)).Error
		},
	}
}

func upsertTableSpec(name, table, conflictColumn, updateSQL string) tableSpec {
	return tableSpec{
		name:      name,
		selectSQL: aggregateSQL(table),
		apply: func(tx *gorm.DB, rows []byte) error {
			statement := `INSERT INTO public.` + table +
				` SELECT * FROM jsonb_populate_recordset(NULL::public.` + table + `, ?::jsonb)` +
				` ON CONFLICT (` + conflictColumn + `) DO UPDATE SET ` + updateSQL
			return tx.Exec(statement, string(rows)).Error
		},
	}
}

// applyIdentityApplications inserts or updates identity applications without
// their provider binding. Applications and providers reference each other
// through a composite foreign key, so provider links are applied after both
// tables have been restored.
func applyIdentityApplications(tx *gorm.DB, rows []byte) error {
	return tx.Exec(`
		INSERT INTO public.identity_applications (
			id, slug, name, description, icon_url, category, tags, launch_url,
			provider_id, provider_type, portal_visible, featured, sort_order, status,
			metadata, created_by, updated_by, created_at, updated_at
		)
		SELECT r.id, r.slug, r.name, r.description, r.icon_url, r.category, r.tags, r.launch_url,
		       NULL, r.provider_type, r.portal_visible, r.featured, r.sort_order, r.status,
		       r.metadata, r.created_by, r.updated_by, r.created_at, r.updated_at
		FROM jsonb_populate_recordset(NULL::public.identity_applications, ?::jsonb) AS r
		ON CONFLICT (id) DO UPDATE SET
			slug = EXCLUDED.slug, name = EXCLUDED.name, description = EXCLUDED.description,
			icon_url = EXCLUDED.icon_url, category = EXCLUDED.category, tags = EXCLUDED.tags,
			launch_url = EXCLUDED.launch_url, provider_type = EXCLUDED.provider_type,
			portal_visible = EXCLUDED.portal_visible, featured = EXCLUDED.featured,
			sort_order = EXCLUDED.sort_order, status = EXCLUDED.status,
			metadata = EXCLUDED.metadata, created_by = EXCLUDED.created_by,
			updated_by = EXCLUDED.updated_by, created_at = EXCLUDED.created_at,
			updated_at = EXCLUDED.updated_at
	`, string(rows)).Error
}

func applyIdentityApplicationProviderLinks(tx *gorm.DB, rows []byte) error {
	return tx.Exec(`
		UPDATE public.identity_applications AS target
		SET provider_id = source.provider_id
		FROM jsonb_populate_recordset(NULL::public.identity_applications, ?::jsonb) AS source
		WHERE target.id = source.id
	`, string(rows)).Error
}

func aggregateSQL(table string) string {
	return `SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t)::text), '[]'::jsonb) FROM public.` + table + ` t`
}

var snapshotTableSpecs = []tableSpec{
	{name: "identity_applications", selectSQL: aggregateSQL("identity_applications"), apply: applyIdentityApplications},
	upsertTableSpec("identity_providers", "identity_providers", "id", `
		application_id = EXCLUDED.application_id, name = EXCLUDED.name, type = EXCLUDED.type,
		enabled = EXCLUDED.enabled, config = EXCLUDED.config, secret_refs = EXCLUDED.secret_refs,
		status = EXCLUDED.status, created_by = EXCLUDED.created_by, updated_by = EXCLUDED.updated_by,
		created_at = EXCLUDED.created_at, updated_at = EXCLUDED.updated_at`),
	upsertTableSpec("roles", "roles", "id", `
		name = EXCLUDED.name, scope = EXCLUDED.scope, capabilities = EXCLUDED.capabilities,
		permission_keys = EXCLUDED.permission_keys, created_at = EXCLUDED.created_at,
		updated_at = EXCLUDED.updated_at`),
	{
		name: "role_permissions",
		selectSQL: `SELECT COALESCE(jsonb_agg(jsonb_build_object(
			'role_id', t.id, 'permission_keys', t.permission_keys) ORDER BY t.id), '[]'::jsonb)
			FROM public.roles t`,
		apply: func(tx *gorm.DB, rows []byte) error {
			return tx.Exec(`
				UPDATE public.roles AS target
				SET permission_keys = source.permission_keys
				FROM jsonb_to_recordset(?::jsonb) AS source(role_id text, permission_keys json)
				WHERE target.id = source.role_id
			`, string(rows)).Error
		},
	},
	replaceTableSpec("access_policies", "policies"),
	replaceTableSpec("scope_grants", "scope_grants"),
	upsertTableSpec("menus", "menus", "id", `
		parent_id = EXCLUDED.parent_id, path = EXCLUDED.path, label_zh = EXCLUDED.label_zh,
		label_en = EXCLUDED.label_en, icon_key = EXCLUDED.icon_key, section = EXCLUDED.section,
		sort_order = EXCLUDED.sort_order, enabled = EXCLUDED.enabled,
		created_at = EXCLUDED.created_at, updated_at = EXCLUDED.updated_at`),
	replaceTableSpec("settings", "app_settings"),
}
