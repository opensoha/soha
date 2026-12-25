package asset

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	appasset "github.com/opensoha/soha/internal/application/asset"
	domain "github.com/opensoha/soha/internal/domain/asset"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"gorm.io/gorm"
)

type Repository struct {
	db *gorm.DB
}

func New(db *gorm.DB) (*Repository, error) {
	if db == nil {
		return nil, fmt.Errorf("asset repository requires db")
	}
	return &Repository{db: db}, nil
}

// --- Categories ---

func (r *Repository) ListCategories(ctx context.Context) ([]domain.Category, error) {
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT id, COALESCE(parent_id::text, ''), code, name, default_tracking_mode, default_audit_track,
		       attribute_schema, sort_order, enabled, created_at, updated_at
		FROM asset_categories ORDER BY sort_order ASC, code ASC
	`).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.Category, 0)
	for rows.Next() {
		var c domain.Category
		var schemaRaw []byte
		if err := rows.Scan(&c.ID, &c.ParentID, &c.Code, &c.Name, &c.DefaultTrackingMode, &c.DefaultAuditTrack,
			&schemaRaw, &c.SortOrder, &c.Enabled, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(schemaRaw, &c.AttributeSchema)
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *Repository) CreateCategory(ctx context.Context, c domain.Category) (domain.Category, error) {
	now := time.Now().UTC()
	c.CreatedAt, c.UpdatedAt = now, now
	schemaJSON := mustJSON(c.AttributeSchema, "{}")
	if err := r.db.WithContext(ctx).Exec(`
		INSERT INTO asset_categories (id, parent_id, code, name, default_tracking_mode, default_audit_track, attribute_schema, sort_order, enabled, created_at, updated_at)
		VALUES (?, NULLIF(?, '')::uuid, ?, ?, ?, ?, ?::jsonb, ?, ?, ?, ?)
	`, c.ID, c.ParentID, c.Code, c.Name, c.DefaultTrackingMode, c.DefaultAuditTrack, schemaJSON, c.SortOrder, c.Enabled, c.CreatedAt, c.UpdatedAt).Error; err != nil {
		return domain.Category{}, mapPGErr(err)
	}
	return c, nil
}

func (r *Repository) UpdateCategory(ctx context.Context, c domain.Category) (domain.Category, error) {
	c.UpdatedAt = time.Now().UTC()
	schemaJSON := mustJSON(c.AttributeSchema, "{}")
	res := r.db.WithContext(ctx).Exec(`
		UPDATE asset_categories
		SET name = ?, default_tracking_mode = ?, default_audit_track = ?, attribute_schema = ?::jsonb, sort_order = ?, enabled = ?, updated_at = ?
		WHERE id = ?
	`, c.Name, c.DefaultTrackingMode, c.DefaultAuditTrack, schemaJSON, c.SortOrder, c.Enabled, c.UpdatedAt, c.ID)
	if res.Error != nil {
		return domain.Category{}, mapPGErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.Category{}, apperrors.ErrNotFound
	}
	return c, nil
}

func (r *Repository) DeleteCategory(ctx context.Context, id string) error {
	res := r.db.WithContext(ctx).Exec(`DELETE FROM asset_categories WHERE id = ?`, id)
	if res.Error != nil {
		return mapPGErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return apperrors.ErrNotFound
	}
	return nil
}

// --- Locations ---

func (r *Repository) ListLocations(ctx context.Context) ([]domain.Location, error) {
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT id, COALESCE(parent_id::text, ''), code, name, kind, full_path,
		       COALESCE(location_qr_code, ''), COALESCE(network_site_id, ''),
		       COALESCE(spacemap_floor_id, ''), COALESCE(spacemap_placement_id, ''),
		       COALESCE(custodian_user_id, ''), enabled, created_at, updated_at
		FROM asset_locations ORDER BY full_path ASC, code ASC
	`).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.Location, 0)
	for rows.Next() {
		l, err := scanLocation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (r *Repository) GetLocation(ctx context.Context, id string) (domain.Location, error) {
	row := r.db.WithContext(ctx).Raw(`
		SELECT id, COALESCE(parent_id::text, ''), code, name, kind, full_path,
		       COALESCE(location_qr_code, ''), COALESCE(network_site_id, ''),
		       COALESCE(spacemap_floor_id, ''), COALESCE(spacemap_placement_id, ''),
		       COALESCE(custodian_user_id, ''), enabled, created_at, updated_at
		FROM asset_locations WHERE id = ?
	`, id).Row()
	return scanLocation(row)
}

func (r *Repository) GetLocationByQR(ctx context.Context, qr string) (domain.Location, error) {
	row := r.db.WithContext(ctx).Raw(`
		SELECT id, COALESCE(parent_id::text, ''), code, name, kind, full_path,
		       COALESCE(location_qr_code, ''), COALESCE(network_site_id, ''),
		       COALESCE(spacemap_floor_id, ''), COALESCE(spacemap_placement_id, ''),
		       COALESCE(custodian_user_id, ''), enabled, created_at, updated_at
		FROM asset_locations WHERE location_qr_code = ?
	`, qr).Row()
	return scanLocation(row)
}

func (r *Repository) CreateLocation(ctx context.Context, l domain.Location) (domain.Location, error) {
	now := time.Now().UTC()
	l.CreatedAt, l.UpdatedAt = now, now
	if err := r.db.WithContext(ctx).Exec(`
		INSERT INTO asset_locations (id, parent_id, code, name, kind, full_path, location_qr_code, network_site_id, spacemap_floor_id, spacemap_placement_id, custodian_user_id, enabled, created_at, updated_at)
		VALUES (?, NULLIF(?, '')::uuid, ?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), ?, ?, ?)
	`, l.ID, l.ParentID, l.Code, l.Name, l.Kind, l.FullPath, l.LocationQRCode, l.NetworkSiteID, l.SpacemapFloorID, l.SpacemapPlacementID, l.CustodianUserID, l.Enabled, l.CreatedAt, l.UpdatedAt).Error; err != nil {
		return domain.Location{}, mapPGErr(err)
	}
	return l, nil
}

func (r *Repository) UpdateLocation(ctx context.Context, l domain.Location) (domain.Location, error) {
	l.UpdatedAt = time.Now().UTC()
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var oldPath, parentPath string
		var parentID string
		if err := tx.Raw(`SELECT full_path, COALESCE(parent_id::text, '') FROM asset_locations WHERE id = ? FOR UPDATE`, l.ID).
			Row().Scan(&oldPath, &parentID); err != nil {
			return mapNoRows(err)
		}
		if parentID != "" {
			_ = tx.Raw(`SELECT full_path FROM asset_locations WHERE id = ?::uuid`, parentID).Row().Scan(&parentPath)
		}
		newPath := l.Name
		if parentPath != "" {
			newPath = parentPath + " / " + l.Name
		}
		l.FullPath = newPath
		res := tx.Exec(`
			UPDATE asset_locations
			SET name = ?, kind = ?, full_path = ?, location_qr_code = NULLIF(?, ''), network_site_id = NULLIF(?, ''),
			    spacemap_floor_id = NULLIF(?, ''), spacemap_placement_id = NULLIF(?, ''),
			    custodian_user_id = NULLIF(?, ''), enabled = ?, updated_at = ?
			WHERE id = ?
		`, l.Name, l.Kind, l.FullPath, l.LocationQRCode, l.NetworkSiteID, l.SpacemapFloorID, l.SpacemapPlacementID, l.CustodianUserID, l.Enabled, l.UpdatedAt, l.ID)
		if res.Error != nil {
			return mapPGErr(res.Error)
		}
		if res.RowsAffected == 0 {
			return apperrors.ErrNotFound
		}
		if oldPath != "" && oldPath != newPath {
			prefix := oldPath + " / "
			likePrefix := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(prefix) + "%"
			if err := tx.Exec(`
				UPDATE asset_locations
				SET full_path = ? || substring(full_path from char_length(?) + 1), updated_at = ?
				WHERE full_path LIKE ? ESCAPE '\'
			`, newPath+" / ", prefix, l.UpdatedAt, likePrefix).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return domain.Location{}, err
	}
	return l, nil
}

func (r *Repository) DeleteLocation(ctx context.Context, id string) error {
	res := r.db.WithContext(ctx).Exec(`DELETE FROM asset_locations WHERE id = ?`, id)
	if res.Error != nil {
		return mapPGErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return apperrors.ErrNotFound
	}
	return nil
}

// --- Assets ---

func (r *Repository) ListAssets(ctx context.Context, f domain.AssetFilter) ([]domain.Asset, int, error) {
	clauses := []string{"a.archived_at IS NULL"}
	args := []any{}
	if s := strings.TrimSpace(f.Search); s != "" {
		like := "%" + strings.ToLower(s) + "%"
		clauses = append(clauses, "(lower(a.asset_code) LIKE ? OR lower(a.name) LIKE ? OR lower(a.brand) LIKE ? OR lower(a.model) LIKE ?)")
		args = append(args, like, like, like, like)
	}
	addEq := func(col, val string) {
		if strings.TrimSpace(val) != "" {
			clauses = append(clauses, col+" = ?")
			args = append(args, strings.TrimSpace(val))
		}
	}
	addEq("a.category_id::text", f.CategoryID)
	addEq("a.location_id::text", f.LocationID)
	addEq("a.holder_user_id", f.HolderUserID)
	addEq("a.tracking_mode", f.TrackingMode)
	addEq("a.ownership_type", f.OwnershipType)
	addEq("a.usage_status", f.UsageStatus)
	addEq("a.health_status", f.HealthStatus)
	addEq("a.lifecycle_status", f.LifecycleStatus)

	where := strings.Join(clauses, " AND ")
	var total int
	if err := r.db.WithContext(ctx).Raw("SELECT COUNT(*) FROM assets a WHERE "+where, args...).Row().Scan(&total); err != nil {
		return nil, 0, err
	}
	page, size := f.Page, f.PageSize
	if page <= 0 {
		page = 1
	}
	if size <= 0 || size > 5000 {
		size = 25
	}
	offset := (page - 1) * size
	queryArgs := append(append([]any(nil), args...), size, offset)
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT a.id, a.asset_code, a.name, a.category_id::text, COALESCE(c.name, ''),
		       a.tracking_mode, a.audit_track, a.ownership_type, a.usage_status, a.health_status, a.lifecycle_status,
		       COALESCE(a.parent_asset_id::text, ''), COALESCE(a.holder_user_id, ''), COALESCE(a.custodian_user_id, ''),
		       COALESCE(a.department_team_id, ''), COALESCE(a.location_id::text, ''), COALESCE(l.full_path, ''),
		       a.brand, a.model, a.spec_summary, a.purchase_price_cents, a.salvage_value_cents, a.useful_life_months,
		       a.lease_monthly_cents, a.currency, COALESCE(to_char(a.purchase_date, 'YYYY-MM-DD'), ''),
		       COALESCE(to_char(a.warranty_expires_at, 'YYYY-MM-DD'), ''), a.last_audited_at, a.photo_blob_keys,
		       a.attributes, a.notes, a.version, a.created_by, a.created_at, a.updated_at
		FROM assets a
		LEFT JOIN asset_categories c ON c.id = a.category_id
		LEFT JOIN asset_locations l ON l.id = a.location_id
		WHERE `+where+`
		ORDER BY a.created_at DESC
		LIMIT ? OFFSET ?
	`, queryArgs...).Rows()
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.Asset, 0)
	for rows.Next() {
		item, err := scanAsset(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, item)
	}
	return out, total, rows.Err()
}

func (r *Repository) GetAsset(ctx context.Context, id string) (domain.Asset, error) {
	return r.getAssetByClause(ctx, "a.id = ? AND a.archived_at IS NULL", id)
}

func (r *Repository) GetAssetByCode(ctx context.Context, code string) (domain.Asset, error) {
	return r.getAssetByClause(ctx, "a.asset_code = ? AND a.archived_at IS NULL", code)
}

func (r *Repository) getAssetByClause(ctx context.Context, clause string, val string) (domain.Asset, error) {
	row := r.db.WithContext(ctx).Raw(`
		SELECT a.id, a.asset_code, a.name, a.category_id::text, COALESCE(c.name, ''),
		       a.tracking_mode, a.audit_track, a.ownership_type, a.usage_status, a.health_status, a.lifecycle_status,
		       COALESCE(a.parent_asset_id::text, ''), COALESCE(a.holder_user_id, ''), COALESCE(a.custodian_user_id, ''),
		       COALESCE(a.department_team_id, ''), COALESCE(a.location_id::text, ''), COALESCE(l.full_path, ''),
		       a.brand, a.model, a.spec_summary, a.purchase_price_cents, a.salvage_value_cents, a.useful_life_months,
		       a.lease_monthly_cents, a.currency, COALESCE(to_char(a.purchase_date, 'YYYY-MM-DD'), ''),
		       COALESCE(to_char(a.warranty_expires_at, 'YYYY-MM-DD'), ''), a.last_audited_at, a.photo_blob_keys,
		       a.attributes, a.notes, a.version, a.created_by, a.created_at, a.updated_at
		FROM assets a
		LEFT JOIN asset_categories c ON c.id = a.category_id
		LEFT JOIN asset_locations l ON l.id = a.location_id
		WHERE `+clause, val).Row()
	return scanAsset(row)
}

func (r *Repository) CreateAsset(ctx context.Context, a domain.Asset) (domain.Asset, error) {
	now := time.Now().UTC()
	a.CreatedAt, a.UpdatedAt = now, now
	if a.Version <= 0 {
		a.Version = 1
	}
	err := r.db.WithContext(ctx).Exec(`
		INSERT INTO assets (
			id, asset_code, name, category_id, tracking_mode, audit_track, ownership_type, usage_status,
			health_status, lifecycle_status, parent_asset_id, holder_user_id, custodian_user_id, department_team_id,
			location_id, brand, model, spec_summary, purchase_price_cents, salvage_value_cents, useful_life_months,
			lease_monthly_cents, currency, purchase_date, warranty_expires_at, photo_blob_keys, attributes, notes,
			version, created_by, created_at, updated_at
		) VALUES (
			?, ?, ?, ?::uuid, ?, ?, ?, ?, ?, ?, NULLIF(?, '')::uuid, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''),
			NULLIF(?, '')::uuid, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, '')::date, NULLIF(?, '')::date, ?::jsonb, ?::jsonb, ?,
			?, ?, ?, ?
		)
	`, a.ID, a.AssetCode, a.Name, a.CategoryID, a.TrackingMode, a.AuditTrack, a.OwnershipType, a.UsageStatus,
		a.HealthStatus, a.LifecycleStatus, a.ParentAssetID, a.HolderUserID, a.CustodianUserID, a.DepartmentTeamID,
		a.LocationID, a.Brand, a.Model, a.SpecSummary, a.PurchasePriceCents, a.SalvageValueCents, a.UsefulLifeMonths,
		a.LeaseMonthlyCents, a.Currency, a.PurchaseDate, a.WarrantyExpiresAt,
		mustJSON(a.PhotoBlobKeys, "[]"), mustJSON(a.Attributes, "{}"), a.Notes, a.Version, a.CreatedBy, a.CreatedAt, a.UpdatedAt).Error
	if err != nil {
		return domain.Asset{}, mapPGErr(err)
	}
	return r.GetAsset(ctx, a.ID)
}

func (r *Repository) UpdateAsset(ctx context.Context, a domain.Asset, expectedVersion int) (domain.Asset, error) {
	a.UpdatedAt = time.Now().UTC()
	res := r.db.WithContext(ctx).Exec(`
		UPDATE assets
		SET name = ?, category_id = ?::uuid, ownership_type = ?, usage_status = ?, health_status = ?, lifecycle_status = ?,
		    holder_user_id = NULLIF(?, ''), custodian_user_id = NULLIF(?, ''), department_team_id = NULLIF(?, ''),
		    location_id = NULLIF(?, '')::uuid, brand = ?, model = ?, spec_summary = ?,
		    purchase_price_cents = ?, salvage_value_cents = ?, useful_life_months = ?, lease_monthly_cents = ?,
		    purchase_date = NULLIF(?, '')::date, warranty_expires_at = NULLIF(?, '')::date,
		    last_audited_at = ?, notes = ?, version = version + 1, updated_at = ?
		WHERE id = ? AND version = ? AND archived_at IS NULL
	`, a.Name, a.CategoryID, a.OwnershipType, a.UsageStatus, a.HealthStatus, a.LifecycleStatus,
		a.HolderUserID, a.CustodianUserID, a.DepartmentTeamID, a.LocationID, a.Brand, a.Model, a.SpecSummary,
		a.PurchasePriceCents, a.SalvageValueCents, a.UsefulLifeMonths, a.LeaseMonthlyCents,
		a.PurchaseDate, a.WarrantyExpiresAt, a.LastAuditedAt, a.Notes, a.UpdatedAt, a.ID, expectedVersion)
	if res.Error != nil {
		return domain.Asset{}, mapPGErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.Asset{}, apperrors.ErrConflict
	}
	return r.GetAsset(ctx, a.ID)
}

func (r *Repository) ArchiveAsset(ctx context.Context, id string) error {
	res := r.db.WithContext(ctx).Exec(`UPDATE assets SET archived_at = now(), updated_at = now() WHERE id = ? AND archived_at IS NULL`, id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return apperrors.ErrNotFound
	}
	return nil
}

func (r *Repository) ListAssetEvents(ctx context.Context, assetID string) ([]domain.Event, error) {
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT id, asset_id::text, event_type, actor_user_id, source, COALESCE(request_id::text, ''),
		       summary, before_snapshot, after_snapshot, created_at
		FROM asset_events WHERE asset_id = ? ORDER BY created_at DESC
	`, assetID).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.Event, 0)
	for rows.Next() {
		var e domain.Event
		var bRaw, aRaw []byte
		if err := rows.Scan(&e.ID, &e.AssetID, &e.EventType, &e.ActorUserID, &e.Source, &e.RequestID,
			&e.Summary, &bRaw, &aRaw, &e.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(bRaw, &e.BeforeSnapshot)
		_ = json.Unmarshal(aRaw, &e.AfterSnapshot)
		out = append(out, e)
	}
	return out, rows.Err()
}

func (r *Repository) AppendAssetEvent(ctx context.Context, e domain.Event) error {
	if e.ID == "" {
		e.ID = uuid.NewString()
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now().UTC()
	}
	return r.db.WithContext(ctx).Exec(`
		INSERT INTO asset_events (id, asset_id, event_type, actor_user_id, source, request_id, summary, before_snapshot, after_snapshot, created_at)
		VALUES (?, ?::uuid, ?, ?, ?, NULLIF(?, '')::uuid, ?, ?::jsonb, ?::jsonb, ?)
	`, e.ID, e.AssetID, e.EventType, e.ActorUserID, e.Source, e.RequestID, e.Summary,
		mustJSON(e.BeforeSnapshot, "null"), mustJSON(e.AfterSnapshot, "null"), e.CreatedAt).Error
}

// --- Identifiers ---

func (r *Repository) ListIdentifiers(ctx context.Context, assetID, kind, batchID, status string) ([]domain.Identifier, error) {
	clauses := []string{"1=1"}
	args := []any{}
	if assetID != "" {
		clauses = append(clauses, "asset_id = ?::uuid")
		args = append(args, assetID)
	}
	if kind != "" {
		clauses = append(clauses, "kind = ?")
		args = append(args, kind)
	}
	if batchID != "" {
		clauses = append(clauses, "batch_id = ?")
		args = append(args, batchID)
	}
	if status != "" {
		clauses = append(clauses, "status = ?")
		args = append(args, status)
	}
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT id, COALESCE(asset_id::text, ''), kind, value, status, batch_id, printed_code, bound_at, voided_at, void_reason, created_at
		FROM asset_identifiers WHERE `+strings.Join(clauses, " AND ")+` ORDER BY created_at DESC
	`, args...).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.Identifier, 0)
	for rows.Next() {
		item, err := scanIdentifier(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *Repository) FindActiveIdentifier(ctx context.Context, kind, value string) (domain.Identifier, error) {
	row := r.db.WithContext(ctx).Raw(`
		SELECT id, COALESCE(asset_id::text, ''), kind, value, status, batch_id, printed_code, bound_at, voided_at, void_reason, created_at
		FROM asset_identifiers WHERE kind = ? AND lower(value) = lower(?) AND status <> 'voided'
	`, kind, value).Row()
	return scanIdentifier(row)
}

func (r *Repository) ImportIdentifierStock(ctx context.Context, batchID string, items []domain.Identifier) (domain.BatchImportResult, error) {
	res := domain.BatchImportResult{}
	for _, it := range items {
		err := r.db.WithContext(ctx).Exec(`
			INSERT INTO asset_identifiers (id, asset_id, kind, value, status, batch_id, printed_code, created_at)
			VALUES (?, NULL, ?, ?, 'stock', ?, ?, now())
		`, it.ID, it.Kind, it.Value, batchID, it.PrintedCode).Error
		if err != nil {
			if isUniqueErr(err) {
				res.Skipped++
			} else {
				res.Failed++
				res.Errors = append(res.Errors, err.Error())
			}
			continue
		}
		res.Created++
	}
	return res, nil
}

func (r *Repository) BindIdentifier(ctx context.Context, assetID, kind, value, printedCode string) (domain.Identifier, error) {
	now := time.Now().UTC()
	var out domain.Identifier
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing domain.Identifier
		err := tx.Raw(`
			SELECT id, COALESCE(asset_id::text, ''), kind, value, status, batch_id, printed_code, bound_at, voided_at, void_reason, created_at
			FROM asset_identifiers WHERE kind = ? AND lower(value) = lower(?) AND status <> 'voided' FOR UPDATE
		`, kind, value).Row().Scan(&existing.ID, &existing.AssetID, &existing.Kind, &existing.Value, &existing.Status, &existing.BatchID, &existing.PrintedCode, &existing.BoundAt, &existing.VoidedAt, &existing.VoidReason, &existing.CreatedAt)
		if err == nil {
			if existing.Status == domain.IdentifierStatusBound && existing.AssetID != assetID {
				return apperrors.ErrConflict
			}
			if uerr := tx.Exec(`
				UPDATE asset_identifiers SET asset_id = ?::uuid, status = 'bound', bound_at = ?, printed_code = COALESCE(NULLIF(?, ''), printed_code)
				WHERE id = ?
			`, assetID, now, printedCode, existing.ID).Error; uerr != nil {
				return mapPGErr(uerr)
			}
			existing.AssetID = assetID
			existing.Status = domain.IdentifierStatusBound
			existing.BoundAt = &now
			if printedCode != "" {
				existing.PrintedCode = printedCode
			}
			out = existing
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) && !strings.Contains(err.Error(), "no rows") {
			return err
		}
		id := uuid.NewString()
		if ierr := tx.Exec(`
			INSERT INTO asset_identifiers (id, asset_id, kind, value, status, printed_code, bound_at, created_at)
			VALUES (?, ?::uuid, ?, ?, 'bound', ?, ?, ?)
		`, id, assetID, kind, value, printedCode, now, now).Error; ierr != nil {
			return mapPGErr(ierr)
		}
		out = domain.Identifier{ID: id, AssetID: assetID, Kind: kind, Value: value, Status: domain.IdentifierStatusBound, PrintedCode: printedCode, BoundAt: &now, CreatedAt: now}
		return nil
	})
	return out, err
}

func (r *Repository) VoidIdentifier(ctx context.Context, id, reason string) (domain.Identifier, error) {
	now := time.Now().UTC()
	res := r.db.WithContext(ctx).Exec(`UPDATE asset_identifiers SET status = 'voided', voided_at = ?, void_reason = ? WHERE id = ?`, now, reason, id)
	if res.Error != nil {
		return domain.Identifier{}, res.Error
	}
	if res.RowsAffected == 0 {
		return domain.Identifier{}, apperrors.ErrNotFound
	}
	row := r.db.WithContext(ctx).Raw(`
		SELECT id, COALESCE(asset_id::text, ''), kind, value, status, batch_id, printed_code, bound_at, voided_at, void_reason, created_at
		FROM asset_identifiers WHERE id = ?
	`, id).Row()
	return scanIdentifier(row)
}

// --- Consumables ---

func (r *Repository) ListConsumableStocks(ctx context.Context) ([]domain.ConsumableStock, error) {
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT s.id, s.asset_id::text, COALESCE(a.name, ''), s.warehouse_location_id::text, COALESCE(l.name, ''),
		       s.quantity, s.safety_stock, s.unit, s.updated_at
		FROM asset_consumable_stocks s
		LEFT JOIN assets a ON a.id = s.asset_id
		LEFT JOIN asset_locations l ON l.id = s.warehouse_location_id
		ORDER BY s.updated_at DESC
	`).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.ConsumableStock, 0)
	for rows.Next() {
		var s domain.ConsumableStock
		if err := rows.Scan(&s.ID, &s.AssetID, &s.AssetName, &s.WarehouseLocationID, &s.WarehouseName,
			&s.Quantity, &s.SafetyStock, &s.Unit, &s.UpdatedAt); err != nil {
			return nil, err
		}
		s.LowStock = s.Quantity <= s.SafetyStock
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *Repository) CreateConsumableStock(ctx context.Context, item domain.ConsumableStock) (domain.ConsumableStock, error) {
	now := time.Now().UTC()
	item.UpdatedAt = now
	if err := r.db.WithContext(ctx).Exec(`
		INSERT INTO asset_consumable_stocks (id, asset_id, warehouse_location_id, quantity, safety_stock, unit, updated_at)
		VALUES (?, ?::uuid, ?::uuid, ?, ?, ?, ?)
	`, item.ID, item.AssetID, item.WarehouseLocationID, item.Quantity, item.SafetyStock, item.Unit, now).Error; err != nil {
		return domain.ConsumableStock{}, mapPGErr(err)
	}
	item.LowStock = item.Quantity <= item.SafetyStock
	return item, nil
}

func (r *Repository) MoveConsumableStockTx(ctx context.Context, input appasset.ConsumableMoveInput) (domain.ConsumableStock, error) {
	var updated domain.ConsumableStock
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var qty int
		if err := tx.Raw(`SELECT id, asset_id::text, warehouse_location_id::text, quantity, safety_stock, unit FROM asset_consumable_stocks WHERE id = ? FOR UPDATE`, input.StockID).
			Row().Scan(&updated.ID, &updated.AssetID, &updated.WarehouseLocationID, &qty, &updated.SafetyStock, &updated.Unit); err != nil {
			return mapNoRows(err)
		}
		next := qty + input.Delta
		if next < 0 {
			return fmt.Errorf("%w: insufficient stock balance", apperrors.ErrConflict)
		}
		now := time.Now().UTC()
		if err := tx.Exec(`UPDATE asset_consumable_stocks SET quantity = ?, updated_at = ? WHERE id = ?`, next, now, updated.ID).Error; err != nil {
			return err
		}
		if err := tx.Exec(`
			INSERT INTO asset_consumable_ledger (id, stock_id, movement_type, delta, balance_after, recipient_user_id, department_team_id, reference_request_id, reason, operator_user_id, created_at)
			VALUES (?, ?::uuid, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, '')::uuid, ?, ?, ?)
		`, uuid.NewString(), updated.ID, input.MovementType, input.Delta, next, input.RecipientUserID, input.DepartmentTeamID, input.ReferenceRequestID, input.Reason, input.OperatorUserID, now).Error; err != nil {
			return err
		}
		updated.Quantity = next
		updated.LowStock = next <= updated.SafetyStock
		updated.UpdatedAt = now
		return nil
	})
	return updated, err
}

func (r *Repository) ListConsumableLedger(ctx context.Context, stockID string) ([]domain.ConsumableLedger, error) {
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT id, stock_id::text, movement_type, delta, balance_after,
		       COALESCE(recipient_user_id, ''), COALESCE(department_team_id, ''),
		       COALESCE(reference_request_id::text, ''), reason, operator_user_id, created_at
		FROM asset_consumable_ledger WHERE stock_id = ?::uuid ORDER BY created_at DESC
	`, stockID).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.ConsumableLedger, 0)
	for rows.Next() {
		var l domain.ConsumableLedger
		if err := rows.Scan(&l.ID, &l.StockID, &l.MovementType, &l.Delta, &l.BalanceAfter,
			&l.RecipientUserID, &l.DepartmentTeamID, &l.ReferenceRequestID, &l.Reason, &l.OperatorUserID, &l.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// --- Requests & Atomic Signoff ---

func (r *Repository) ListRequests(ctx context.Context, status, kind, requester, target string) ([]domain.Request, error) {
	clauses := []string{"1=1"}
	args := []any{}
	add := func(col, val string) {
		if val != "" {
			clauses = append(clauses, col+" = ?")
			args = append(args, val)
		}
	}
	add("r.status", status)
	add("r.request_kind", kind)
	add("r.requester_user_id", requester)
	add("r.target_user_id", target)
	rows, err := r.db.WithContext(ctx).Raw(requestSelectSQL+` WHERE `+strings.Join(clauses, " AND ")+` ORDER BY r.created_at DESC`, args...).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.Request, 0)
	for rows.Next() {
		req, err := scanRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, req)
	}
	return out, rows.Err()
}

func (r *Repository) GetRequest(ctx context.Context, id string) (domain.Request, error) {
	return scanRequest(r.db.WithContext(ctx).Raw(requestSelectSQL+` WHERE r.id = ?::uuid`, id).Row())
}

func (r *Repository) GetRequestByExternalApproval(ctx context.Context, bindingID, externalInstanceID string) (domain.Request, error) {
	return scanRequest(r.db.WithContext(ctx).Raw(requestSelectSQL+` WHERE r.approval_binding_id = ?::uuid AND r.external_approval_id = ?`, bindingID, externalInstanceID).Row())
}

func (r *Repository) ListPendingExternalApprovals(ctx context.Context, olderThan time.Duration) ([]domain.Request, error) {
	cutoff := time.Now().UTC().Add(-olderThan)
	rows, err := r.db.WithContext(ctx).Raw(requestSelectSQL+`
		WHERE r.approval_mode = 'external' AND r.status = 'pending_approval' AND r.external_approval_id <> ''
		  AND COALESCE(r.approval_synced_at, r.updated_at) < ?
		ORDER BY COALESCE(r.approval_synced_at, r.updated_at) ASC LIMIT 100
	`, cutoff).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.Request, 0)
	for rows.Next() {
		req, err := scanRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, req)
	}
	return out, rows.Err()
}

func (r *Repository) CreateRequest(ctx context.Context, req domain.Request) (domain.Request, error) {
	now := time.Now().UTC()
	req.CreatedAt, req.UpdatedAt = now, now
	if err := r.db.WithContext(ctx).Exec(`
		INSERT INTO asset_requests (
			id, request_no, request_kind, status, requester_user_id, target_user_id, target_location_id,
			old_asset_id, new_asset_id, requested_category_id, expected_return_at, reason, accessories_spec,
			approval_mode, approval_binding_id, external_approval_id, approval_status, signoff_token_hash,
			signoff_expires_at, repair_cost_cents, vendor_name, metadata, version, created_at, updated_at
		) VALUES (
			?, ?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, '')::uuid,
			NULLIF(?, '')::uuid, NULLIF(?, '')::uuid, NULLIF(?, '')::uuid, ?, ?, ?::jsonb,
			?, NULLIF(?, '')::uuid, ?, ?, ?, ?, ?, ?, ?::jsonb, ?, ?, ?
		)
	`, req.ID, req.RequestNo, req.RequestKind, req.Status, req.RequesterUserID, req.TargetUserID, req.TargetLocationID,
		req.OldAssetID, req.NewAssetID, req.RequestedCategoryID, req.ExpectedReturnAt, req.Reason, mustJSON(req.AccessoriesSpec, "[]"),
		req.ApprovalMode, req.ApprovalBindingID, req.ExternalApprovalID, req.ApprovalStatus, req.SignoffTokenHash,
		req.SignoffExpiresAt, req.RepairCostCents, req.VendorName, mustJSON(req.Metadata, "{}"), req.Version, req.CreatedAt, req.UpdatedAt).Error; err != nil {
		return domain.Request{}, mapPGErr(err)
	}
	return r.GetRequest(ctx, req.ID)
}

func (r *Repository) UpdateRequest(ctx context.Context, req domain.Request, expectedVersion int) (domain.Request, error) {
	req.UpdatedAt = time.Now().UTC()
	res := r.db.WithContext(ctx).Exec(`
		UPDATE asset_requests
		SET status = ?, target_user_id = NULLIF(?, ''), target_location_id = NULLIF(?, '')::uuid,
		    old_asset_id = NULLIF(?, '')::uuid, new_asset_id = NULLIF(?, '')::uuid,
		    accessories_spec = ?::jsonb, approval_mode = ?, approval_binding_id = NULLIF(?, '')::uuid,
		    external_approval_id = ?, approval_status = ?, approver_user_id = NULLIF(?, ''),
		    approval_comment = ?, approved_at = ?, approval_synced_at = ?,
		    signoff_token_hash = ?, signoff_expires_at = ?, metadata = ?::jsonb,
		    version = version + 1, updated_at = ?
		WHERE id = ?::uuid AND version = ?
	`, req.Status, req.TargetUserID, req.TargetLocationID, req.OldAssetID, req.NewAssetID,
		mustJSON(req.AccessoriesSpec, "[]"), req.ApprovalMode, req.ApprovalBindingID,
		req.ExternalApprovalID, req.ApprovalStatus, req.ApproverUserID,
		req.ApprovalComment, req.ApprovedAt, req.ApprovalSyncedAt,
		req.SignoffTokenHash, req.SignoffExpiresAt, mustJSON(req.Metadata, "{}"),
		req.UpdatedAt, req.ID, expectedVersion)
	if res.Error != nil {
		return domain.Request{}, mapPGErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.Request{}, apperrors.ErrConflict
	}
	return r.GetRequest(ctx, req.ID)
}

func (r *Repository) CompleteSignoffTx(ctx context.Context, in appasset.SignoffTxInput) (domain.Request, error) {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		res := tx.Exec(`
			UPDATE asset_requests SET status = 'completed', signoff_token_hash = '', version = version + 1, updated_at = ?
			WHERE id = ?::uuid AND version = ? AND status = 'pending_signoff'
		`, now, in.RequestID, in.ExpectedVersion)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return apperrors.ErrConflict
		}
		if err := tx.Exec(`
			INSERT INTO asset_signoffs (
				id, request_id, asset_id, signoff_kind, signer_user_id, external_provider_id, external_actor_id,
				accessories_checked, condition_note, photo_blob_keys, signature_blob_key, receipt_pdf_blob_key,
				payload_sha256, signed_ip, signed_user_agent, signed_at
			) VALUES (?, ?::uuid, NULLIF(?, '')::uuid, ?, ?, ?, ?, ?::jsonb, ?, ?::jsonb, ?, ?, ?, ?, ?, ?)
		`, in.Signoff.ID, in.Signoff.RequestID, in.Signoff.AssetID, in.Signoff.SignoffKind, in.Signoff.SignerUserID,
			in.Signoff.ExternalProviderID, in.Signoff.ExternalActorID, mustJSON(in.Signoff.AccessoriesChecked, "[]"),
			in.Signoff.ConditionNote, mustJSON(in.Signoff.PhotoBlobKeys, "[]"), in.Signoff.SignatureBlobKey,
			in.Signoff.ReceiptPDFBlobKey, in.Signoff.PayloadSHA256, in.Signoff.SignedIP, in.Signoff.SignedUserAgent, in.Signoff.SignedAt).Error; err != nil {
			return err
		}
		// Atomically transfer new asset to recipient
		if in.NewAssetID != "" {
			var curUsage, curLifecycle string
			if err := tx.Raw(`SELECT usage_status, lifecycle_status FROM assets WHERE id = ?::uuid AND archived_at IS NULL FOR UPDATE`, in.NewAssetID).
				Row().Scan(&curUsage, &curLifecycle); err != nil {
				return mapNoRows(err)
			}
			if curLifecycle != domain.LifecycleActive || (curUsage != domain.UsageInTransit && curUsage != domain.UsageInStock && curUsage != domain.UsageIdle) {
				return fmt.Errorf("%w: asset is not available for handover (lifecycle=%s usage=%s)", apperrors.ErrConflict, curLifecycle, curUsage)
			}
			nextUsage := domain.UsageAssigned
			if in.RequestKind == domain.RequestBorrow {
				nextUsage = domain.UsageBorrowed
			}
			res := tx.Exec(`
				UPDATE assets SET usage_status = ?, holder_user_id = NULLIF(?, ''), location_id = COALESCE(NULLIF(?, '')::uuid, location_id), version = version + 1, updated_at = ?
				WHERE id = ?::uuid AND archived_at IS NULL AND lifecycle_status = 'active'
			`, nextUsage, in.TargetUserID, in.TargetLocationID, now, in.NewAssetID)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				return apperrors.ErrConflict
			}
			if err := tx.Exec(`
				INSERT INTO asset_events (id, asset_id, event_type, actor_user_id, source, request_id, summary, created_at)
				VALUES (?, ?::uuid, 'handover_signed', ?, 'request', ?::uuid, '完成电子签收交付', ?)
			`, uuid.NewString(), in.NewAssetID, in.ActorUserID, in.RequestID, now).Error; err != nil {
				return err
			}
			if err := tx.Exec(`
				UPDATE asset_audit_items SET result_status = 'moved_during_audit'
				WHERE asset_id = ?::uuid AND result_status = 'pending' AND audit_id IN (SELECT id FROM asset_audits WHERE status = 'running')
			`, in.NewAssetID).Error; err != nil {
				return err
			}
		}
		return applySignedOldAssetTransitionTx(tx, in, now)
	})
	if err != nil {
		return domain.Request{}, err
	}
	req, err := r.GetRequest(ctx, in.RequestID)
	if err != nil {
		return domain.Request{}, err
	}
	req.Signoffs, _ = r.ListSignoffsByRequest(ctx, req.ID)
	return req, nil
}

func applySignedOldAssetTransitionTx(tx *gorm.DB, in appasset.SignoffTxInput, now time.Time) error {
	if in.OldAssetID == "" {
		return nil
	}
	var curLifecycle string
	if err := tx.Raw(`SELECT lifecycle_status FROM assets WHERE id = ?::uuid AND archived_at IS NULL FOR UPDATE`, in.OldAssetID).
		Row().Scan(&curLifecycle); err != nil {
		return mapNoRows(err)
	}
	if curLifecycle == domain.LifecycleDisposed {
		return fmt.Errorf("%w: asset is already disposed", apperrors.ErrConflict)
	}
	switch in.RequestKind {
	case domain.RequestReplace, domain.RequestReturn, domain.RequestOffboardingReturn:
		nextUsage := domain.UsageInStock
		nextHealth := domain.HealthHealthy
		nextLifecycle := domain.LifecycleActive
		switch in.OldAssetNextStatus {
		case "in_repair":
			nextHealth = domain.HealthInRepair
		case "disposed":
			nextLifecycle = domain.LifecycleDisposed
			nextUsage = domain.UsageIdle
		}
		if err := tx.Exec(`
			UPDATE assets SET usage_status = ?, health_status = ?, lifecycle_status = ?, holder_user_id = NULL, version = version + 1, updated_at = ?
			WHERE id = ?::uuid AND archived_at IS NULL
		`, nextUsage, nextHealth, nextLifecycle, now, in.OldAssetID).Error; err != nil {
			return err
		}
	case domain.RequestTransfer:
		if err := tx.Exec(`
			UPDATE assets SET usage_status = 'assigned', holder_user_id = NULLIF(?, ''), location_id = COALESCE(NULLIF(?, '')::uuid, location_id), version = version + 1, updated_at = ?
			WHERE id = ?::uuid AND archived_at IS NULL
		`, in.TargetUserID, in.TargetLocationID, now, in.OldAssetID).Error; err != nil {
			return err
		}
	case domain.RequestRepair:
		if err := tx.Exec(`
			UPDATE assets SET health_status = 'in_repair', version = version + 1, updated_at = ?
			WHERE id = ?::uuid AND archived_at IS NULL
		`, now, in.OldAssetID).Error; err != nil {
			return err
		}
	case domain.RequestScrap:
		if err := tx.Exec(`
			UPDATE assets SET lifecycle_status = 'disposed', usage_status = 'idle', holder_user_id = NULL, version = version + 1, updated_at = ?
			WHERE id = ?::uuid AND archived_at IS NULL
		`, now, in.OldAssetID).Error; err != nil {
			return err
		}
	}
	if in.RequestKind != domain.RequestClaim && in.RequestKind != domain.RequestBorrow {
		if err := tx.Exec(`
			INSERT INTO asset_events (id, asset_id, event_type, actor_user_id, source, request_id, summary, created_at)
			VALUES (?, ?::uuid, 'reclaimed_signed', ?, 'request', ?::uuid, '完成旧设备流转/签收', ?)
		`, uuid.NewString(), in.OldAssetID, in.ActorUserID, in.RequestID, now).Error; err != nil {
			return err
		}
		if err := tx.Exec(`
			UPDATE asset_audit_items SET result_status = 'moved_during_audit'
			WHERE asset_id = ?::uuid AND result_status = 'pending' AND audit_id IN (SELECT id FROM asset_audits WHERE status = 'running')
		`, in.OldAssetID).Error; err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) ListSignoffsByRequest(ctx context.Context, requestID string) ([]domain.Signoff, error) {
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT id, request_id::text, COALESCE(asset_id::text, ''), signoff_kind, signer_user_id,
		       external_provider_id, external_actor_id, accessories_checked, condition_note, photo_blob_keys,
		       signature_blob_key, receipt_pdf_blob_key, payload_sha256, signed_ip, signed_user_agent, signed_at
		FROM asset_signoffs WHERE request_id = ?::uuid ORDER BY signed_at DESC
	`, requestID).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.Signoff, 0)
	for rows.Next() {
		var s domain.Signoff
		var accRaw, phRaw []byte
		if err := rows.Scan(&s.ID, &s.RequestID, &s.AssetID, &s.SignoffKind, &s.SignerUserID,
			&s.ExternalProviderID, &s.ExternalActorID, &accRaw, &s.ConditionNote, &phRaw,
			&s.SignatureBlobKey, &s.ReceiptPDFBlobKey, &s.PayloadSHA256, &s.SignedIP, &s.SignedUserAgent, &s.SignedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(accRaw, &s.AccessoriesChecked)
		_ = json.Unmarshal(phRaw, &s.PhotoBlobKeys)
		out = append(out, s)
	}
	return out, rows.Err()
}

// --- Contracts ---

func (r *Repository) ListContracts(ctx context.Context, kind string) ([]domain.Contract, error) {
	q := `SELECT id, contract_no, contract_kind, title, vendor_name, vendor_contact, vendor_phone,
	             COALESCE(to_char(start_date, 'YYYY-MM-DD'), ''), COALESCE(to_char(end_date, 'YYYY-MM-DD'), ''),
	             billing_cycle, total_amount_cents, monthly_amount_cents, deposit_cents, currency,
	             auto_renew, remind_days_before, status, attachment_blob_keys, notes, created_by, created_at, updated_at
	      FROM asset_contracts`
	args := []any{}
	if kind != "" {
		q += ` WHERE contract_kind = ?`
		args = append(args, kind)
	}
	q += ` ORDER BY created_at DESC`
	rows, err := r.db.WithContext(ctx).Raw(q, args...).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.Contract, 0)
	for rows.Next() {
		c, err := scanContract(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *Repository) GetContract(ctx context.Context, id string) (domain.Contract, error) {
	c, err := scanContract(r.db.WithContext(ctx).Raw(`
		SELECT id, contract_no, contract_kind, title, vendor_name, vendor_contact, vendor_phone,
		       COALESCE(to_char(start_date, 'YYYY-MM-DD'), ''), COALESCE(to_char(end_date, 'YYYY-MM-DD'), ''),
		       billing_cycle, total_amount_cents, monthly_amount_cents, deposit_cents, currency,
		       auto_renew, remind_days_before, status, attachment_blob_keys, notes, created_by, created_at, updated_at
		FROM asset_contracts WHERE id = ?::uuid
	`, id).Row())
	if err != nil {
		return domain.Contract{}, err
	}
	rows, err := r.db.WithContext(ctx).Raw(`SELECT asset_id::text FROM asset_contract_assets WHERE contract_id = ?::uuid`, id).Rows()
	if err == nil {
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var aid string
			if rows.Scan(&aid) == nil {
				c.AssetIDs = append(c.AssetIDs, aid)
			}
		}
	}
	return c, nil
}

func (r *Repository) CreateContract(ctx context.Context, c domain.Contract) (domain.Contract, error) {
	now := time.Now().UTC()
	c.CreatedAt, c.UpdatedAt = now, now
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`
			INSERT INTO asset_contracts (
				id, contract_no, contract_kind, title, vendor_name, vendor_contact, vendor_phone,
				start_date, end_date, billing_cycle, total_amount_cents, monthly_amount_cents, deposit_cents,
				currency, auto_renew, remind_days_before, status, attachment_blob_keys, notes, created_by, created_at, updated_at
			) VALUES (
				?, ?, ?, ?, ?, ?, ?, NULLIF(?, '')::date, NULLIF(?, '')::date, ?, ?, ?, ?,
				?, ?, ?, ?, ?::jsonb, ?, ?, ?, ?
			)
		`, c.ID, c.ContractNo, c.ContractKind, c.Title, c.VendorName, c.VendorContact, c.VendorPhone,
			c.StartDate, c.EndDate, c.BillingCycle, c.TotalAmountCents, c.MonthlyAmountCents, c.DepositCents,
			c.Currency, c.AutoRenew, c.RemindDaysBefore, c.Status, mustJSON(c.AttachmentBlobKeys, "[]"), c.Notes, c.CreatedBy, c.CreatedAt, c.UpdatedAt).Error; err != nil {
			return mapPGErr(err)
		}
		for _, aid := range c.AssetIDs {
			if err := tx.Exec(`INSERT INTO asset_contract_assets (contract_id, asset_id) VALUES (?::uuid, ?::uuid) ON CONFLICT DO NOTHING`, c.ID, aid).Error; err != nil {
				return mapPGErr(err)
			}
		}
		return nil
	})
	if err != nil {
		return domain.Contract{}, err
	}
	return r.GetContract(ctx, c.ID)
}

func (r *Repository) UpdateContract(ctx context.Context, c domain.Contract) (domain.Contract, error) {
	c.UpdatedAt = time.Now().UTC()
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Exec(`
			UPDATE asset_contracts
			SET title = ?, vendor_name = ?, vendor_contact = ?, vendor_phone = ?,
			    start_date = NULLIF(?, '')::date, end_date = NULLIF(?, '')::date,
			    total_amount_cents = ?, monthly_amount_cents = ?, status = ?, auto_renew = ?, notes = ?, updated_at = ?
			WHERE id = ?::uuid
		`, c.Title, c.VendorName, c.VendorContact, c.VendorPhone, c.StartDate, c.EndDate,
			c.TotalAmountCents, c.MonthlyAmountCents, c.Status, c.AutoRenew, c.Notes, c.UpdatedAt, c.ID)
		if res.Error != nil {
			return mapPGErr(res.Error)
		}
		if res.RowsAffected == 0 {
			return apperrors.ErrNotFound
		}
		if c.AssetIDs != nil {
			if err := tx.Exec(`DELETE FROM asset_contract_assets WHERE contract_id = ?::uuid`, c.ID).Error; err != nil {
				return err
			}
			for _, aid := range c.AssetIDs {
				if err := tx.Exec(`INSERT INTO asset_contract_assets (contract_id, asset_id) VALUES (?::uuid, ?::uuid) ON CONFLICT DO NOTHING`, c.ID, aid).Error; err != nil {
					return mapPGErr(err)
				}
			}
		}
		return nil
	})
	if err != nil {
		return domain.Contract{}, err
	}
	return r.GetContract(ctx, c.ID)
}

// --- Runtime Links (Federated CMDB) ---

func (r *Repository) ListRuntimeLinks(ctx context.Context, assetID string) ([]domain.RuntimeLink, error) {
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT id, asset_id::text, target_domain, target_id, link_source, link_status, confidence, observed_facts, last_observed_at, created_at, updated_at
		FROM asset_runtime_links WHERE asset_id = ?::uuid ORDER BY updated_at DESC
	`, assetID).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.RuntimeLink, 0)
	for rows.Next() {
		var l domain.RuntimeLink
		var factsRaw []byte
		if err := rows.Scan(&l.ID, &l.AssetID, &l.TargetDomain, &l.TargetID, &l.LinkSource, &l.LinkStatus, &l.Confidence, &factsRaw, &l.LastObservedAt, &l.CreatedAt, &l.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(factsRaw, &l.ObservedFacts)
		out = append(out, l)
	}
	return out, rows.Err()
}

func (r *Repository) UpsertRuntimeLink(ctx context.Context, l domain.RuntimeLink) (domain.RuntimeLink, error) {
	now := time.Now().UTC()
	l.UpdatedAt = now
	if l.CreatedAt.IsZero() {
		l.CreatedAt = now
	}
	row := r.db.WithContext(ctx).Raw(`
		INSERT INTO asset_runtime_links (id, asset_id, target_domain, target_id, link_source, link_status, confidence, observed_facts, last_observed_at, created_at, updated_at)
		VALUES (?, ?::uuid, ?, ?, ?, ?, ?, ?::jsonb, ?, ?, ?)
		ON CONFLICT (target_domain, target_id, asset_id) DO UPDATE SET
			link_status = EXCLUDED.link_status,
			confidence = EXCLUDED.confidence,
			observed_facts = EXCLUDED.observed_facts,
			last_observed_at = EXCLUDED.last_observed_at,
			updated_at = EXCLUDED.updated_at
		RETURNING id
	`, l.ID, l.AssetID, l.TargetDomain, l.TargetID, l.LinkSource, l.LinkStatus, l.Confidence, mustJSON(l.ObservedFacts, "{}"), l.LastObservedAt, l.CreatedAt, l.UpdatedAt).Row()
	if err := row.Scan(&l.ID); err != nil {
		return domain.RuntimeLink{}, mapPGErr(err)
	}
	return l, nil
}

// --- Audits ---

func (r *Repository) ListAudits(ctx context.Context) ([]domain.Audit, error) {
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT id, audit_no, title, scope_filter, enabled_tracks, online_window_days, status,
		       baseline_frozen_at, due_at, summary_stats, created_by, completed_at, created_at, updated_at
		FROM asset_audits ORDER BY created_at DESC
	`).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.Audit, 0)
	for rows.Next() {
		a, err := scanAudit(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (r *Repository) GetAudit(ctx context.Context, id string) (domain.Audit, error) {
	return scanAudit(r.db.WithContext(ctx).Raw(`
		SELECT id, audit_no, title, scope_filter, enabled_tracks, online_window_days, status,
		       baseline_frozen_at, due_at, summary_stats, created_by, completed_at, created_at, updated_at
		FROM asset_audits WHERE id = ?::uuid
	`, id).Row())
}

func (r *Repository) CreateAudit(ctx context.Context, a domain.Audit) (domain.Audit, error) {
	now := time.Now().UTC()
	a.CreatedAt, a.UpdatedAt = now, now
	if err := r.db.WithContext(ctx).Exec(`
		INSERT INTO asset_audits (id, audit_no, title, scope_filter, enabled_tracks, online_window_days, status, due_at, summary_stats, created_by, created_at, updated_at)
		VALUES (?, ?, ?, ?::jsonb, ?::jsonb, ?, ?, ?, ?::jsonb, ?, ?, ?)
	`, a.ID, a.AuditNo, a.Title, mustJSON(a.ScopeFilter, "{}"), mustJSON(a.EnabledTracks, "[]"), a.OnlineWindowDays, a.Status, a.DueAt, mustJSON(a.SummaryStats, "{}"), a.CreatedBy, a.CreatedAt, a.UpdatedAt).Error; err != nil {
		return domain.Audit{}, mapPGErr(err)
	}
	return a, nil
}

func (r *Repository) UpdateAudit(ctx context.Context, a domain.Audit) (domain.Audit, error) {
	a.UpdatedAt = time.Now().UTC()
	res := r.db.WithContext(ctx).Exec(`
		UPDATE asset_audits SET status = ?, baseline_frozen_at = ?, summary_stats = ?::jsonb, completed_at = ?, updated_at = ?
		WHERE id = ?::uuid
	`, a.Status, a.BaselineFrozenAt, mustJSON(a.SummaryStats, "{}"), a.CompletedAt, a.UpdatedAt, a.ID)
	if res.Error != nil {
		return domain.Audit{}, res.Error
	}
	if res.RowsAffected == 0 {
		return domain.Audit{}, apperrors.ErrNotFound
	}
	return a, nil
}

func (r *Repository) FreezeAuditBaselineTx(ctx context.Context, auditID string, scope map[string]any, enabledTracks []string, now time.Time) (int, error) {
	var inserted int64
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		lockRes := tx.Exec(`
			UPDATE asset_audits SET status = 'running', baseline_frozen_at = ?, updated_at = ?
			WHERE id = ?::uuid AND status = 'draft'
		`, now, now, auditID)
		if lockRes.Error != nil {
			return lockRes.Error
		}
		if lockRes.RowsAffected == 0 {
			return fmt.Errorf("%w: audit is not in draft status", apperrors.ErrConflict)
		}
		clauses := []string{"archived_at IS NULL", "lifecycle_status <> 'disposed'", "tracking_mode <> 'bulk'"}
		args := []any{auditID}
		if len(enabledTracks) > 0 {
			clauses = append(clauses, "audit_track IN ?")
			args = append(args, enabledTracks)
		}
		if scope != nil {
			if locID, ok := scope["locationId"].(string); ok && strings.TrimSpace(locID) != "" {
				clauses = append(clauses, "location_id = ?::uuid")
				args = append(args, strings.TrimSpace(locID))
			}
			if deptID, ok := scope["departmentTeamId"].(string); ok && strings.TrimSpace(deptID) != "" {
				clauses = append(clauses, "department_team_id = ?")
				args = append(args, strings.TrimSpace(deptID))
			}
			if catID, ok := scope["categoryId"].(string); ok && strings.TrimSpace(catID) != "" {
				clauses = append(clauses, "category_id = ?::uuid")
				args = append(args, strings.TrimSpace(catID))
			}
		}
		res := tx.Exec(`
			INSERT INTO asset_audit_items (id, audit_id, asset_id, audit_track, expected_holder_user_id, expected_location_id, expected_snapshot, result_status)
			SELECT gen_random_uuid(), ?::uuid, id, audit_track, holder_user_id, location_id,
			       jsonb_build_object('assetCode', asset_code, 'name', name, 'usageStatus', usage_status), 'pending'
			FROM assets
			WHERE `+strings.Join(clauses, " AND ")+`
			ON CONFLICT (audit_id, asset_id) DO NOTHING
		`, args...)
		inserted = res.RowsAffected
		return res.Error
	})
	return int(inserted), err
}

func (r *Repository) ListAuditItems(ctx context.Context, auditID, track, resultStatus, holderUserID string) ([]domain.AuditItem, error) {
	clauses := []string{"i.audit_id = ?::uuid"}
	args := []any{auditID}
	if track != "" {
		clauses = append(clauses, "i.audit_track = ?")
		args = append(args, track)
	}
	if resultStatus != "" {
		clauses = append(clauses, "i.result_status = ?")
		args = append(args, resultStatus)
	}
	if holderUserID != "" {
		clauses = append(clauses, "i.expected_holder_user_id = ?")
		args = append(args, holderUserID)
	}
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT i.id, i.audit_id::text, COALESCE(i.asset_id::text, ''), COALESCE(a.asset_code, ''), COALESCE(a.name, ''),
		       i.audit_track, COALESCE(i.expected_holder_user_id, ''), COALESCE(i.expected_location_id::text, ''),
		       i.expected_snapshot, COALESCE(i.verify_method, ''), i.result_status,
		       COALESCE(i.observed_location_id::text, ''), i.observed_identifier, i.photo_blob_keys,
		       COALESCE(i.verified_by_user_id, ''), i.verified_at, i.resolution_note, i.resolved_at
		FROM asset_audit_items i
		LEFT JOIN assets a ON a.id = i.asset_id
		WHERE `+strings.Join(clauses, " AND ")+`
		ORDER BY i.audit_track ASC, i.result_status ASC
	`, args...).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.AuditItem, 0)
	for rows.Next() {
		var it domain.AuditItem
		var snapRaw, phRaw []byte
		if err := rows.Scan(&it.ID, &it.AuditID, &it.AssetID, &it.AssetCode, &it.AssetName,
			&it.AuditTrack, &it.ExpectedHolderUserID, &it.ExpectedLocationID,
			&snapRaw, &it.VerifyMethod, &it.ResultStatus, &it.ObservedLocationID, &it.ObservedIdentifier, &phRaw,
			&it.VerifiedByUserID, &it.VerifiedAt, &it.ResolutionNote, &it.ResolvedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(snapRaw, &it.ExpectedSnapshot)
		_ = json.Unmarshal(phRaw, &it.PhotoBlobKeys)
		out = append(out, it)
	}
	return out, rows.Err()
}

func (r *Repository) UpdateAuditItem(ctx context.Context, it domain.AuditItem) (domain.AuditItem, error) {
	res := r.db.WithContext(ctx).Exec(`
		UPDATE asset_audit_items
		SET verify_method = NULLIF(?, ''), result_status = ?, observed_location_id = NULLIF(?, '')::uuid,
		    observed_identifier = ?, photo_blob_keys = ?::jsonb, verified_by_user_id = NULLIF(?, ''),
		    verified_at = ?, resolution_note = ?, resolved_at = ?
		WHERE id = ?::uuid
	`, it.VerifyMethod, it.ResultStatus, it.ObservedLocationID, it.ObservedIdentifier,
		mustJSON(it.PhotoBlobKeys, "[]"), it.VerifiedByUserID, it.VerifiedAt, it.ResolutionNote, it.ResolvedAt, it.ID)
	if res.Error != nil {
		return domain.AuditItem{}, res.Error
	}
	if res.RowsAffected == 0 {
		return domain.AuditItem{}, apperrors.ErrNotFound
	}
	return it, nil
}

func (r *Repository) CreateSurplusAuditItem(ctx context.Context, it domain.AuditItem) (domain.AuditItem, error) {
	if err := r.db.WithContext(ctx).Exec(`
		INSERT INTO asset_audit_items (id, audit_id, asset_id, audit_track, verify_method, result_status, observed_location_id, observed_identifier, verified_by_user_id, verified_at)
		VALUES (?, ?::uuid, NULLIF(?, '')::uuid, ?, NULLIF(?, ''), ?, NULLIF(?, '')::uuid, ?, NULLIF(?, ''), ?)
	`, it.ID, it.AuditID, it.AssetID, it.AuditTrack, it.VerifyMethod, it.ResultStatus, it.ObservedLocationID, it.ObservedIdentifier, it.VerifiedByUserID, it.VerifiedAt).Error; err != nil {
		return domain.AuditItem{}, err
	}
	return it, nil
}

// --- Helpers ---

const requestSelectSQL = `
	SELECT r.id, r.request_no, r.request_kind, r.status, r.requester_user_id,
	       COALESCE(r.target_user_id, ''), COALESCE(r.target_location_id::text, ''),
	       COALESCE(r.old_asset_id::text, ''), COALESCE(r.new_asset_id::text, ''),
	       COALESCE(r.requested_category_id::text, ''), COALESCE(c.name, ''), r.expected_return_at, r.reason, r.accessories_spec,
	       r.approval_mode, COALESCE(r.approval_binding_id::text, ''), r.external_approval_id, r.approval_status,
	       COALESCE(r.approver_user_id, ''), r.approval_comment, r.approved_at, r.approval_synced_at,
	       r.signoff_token_hash, r.signoff_expires_at, r.repair_cost_cents, r.vendor_name, r.metadata,
	       r.version, r.created_at, r.updated_at
	FROM asset_requests r
	LEFT JOIN asset_categories c ON c.id = r.requested_category_id`

type sc interface{ Scan(dest ...any) error }

func scanLocation(row sc) (domain.Location, error) {
	var l domain.Location
	if err := row.Scan(&l.ID, &l.ParentID, &l.Code, &l.Name, &l.Kind, &l.FullPath, &l.LocationQRCode,
		&l.NetworkSiteID, &l.SpacemapFloorID, &l.SpacemapPlacementID, &l.CustodianUserID, &l.Enabled, &l.CreatedAt, &l.UpdatedAt); err != nil {
		return domain.Location{}, mapNoRows(err)
	}
	return l, nil
}

func scanAsset(row sc) (domain.Asset, error) {
	var a domain.Asset
	var phRaw, attrRaw []byte
	if err := row.Scan(&a.ID, &a.AssetCode, &a.Name, &a.CategoryID, &a.CategoryName,
		&a.TrackingMode, &a.AuditTrack, &a.OwnershipType, &a.UsageStatus, &a.HealthStatus, &a.LifecycleStatus,
		&a.ParentAssetID, &a.HolderUserID, &a.CustodianUserID, &a.DepartmentTeamID, &a.LocationID, &a.LocationPath,
		&a.Brand, &a.Model, &a.SpecSummary, &a.PurchasePriceCents, &a.SalvageValueCents, &a.UsefulLifeMonths,
		&a.LeaseMonthlyCents, &a.Currency, &a.PurchaseDate, &a.WarrantyExpiresAt, &a.LastAuditedAt, &phRaw,
		&attrRaw, &a.Notes, &a.Version, &a.CreatedBy, &a.CreatedAt, &a.UpdatedAt); err != nil {
		return domain.Asset{}, mapNoRows(err)
	}
	_ = json.Unmarshal(phRaw, &a.PhotoBlobKeys)
	_ = json.Unmarshal(attrRaw, &a.Attributes)
	return a, nil
}

func scanIdentifier(row sc) (domain.Identifier, error) {
	var i domain.Identifier
	if err := row.Scan(&i.ID, &i.AssetID, &i.Kind, &i.Value, &i.Status, &i.BatchID, &i.PrintedCode, &i.BoundAt, &i.VoidedAt, &i.VoidReason, &i.CreatedAt); err != nil {
		return domain.Identifier{}, mapNoRows(err)
	}
	return i, nil
}

func scanRequest(row sc) (domain.Request, error) {
	var r domain.Request
	var accRaw, metaRaw []byte
	if err := row.Scan(&r.ID, &r.RequestNo, &r.RequestKind, &r.Status, &r.RequesterUserID,
		&r.TargetUserID, &r.TargetLocationID, &r.OldAssetID, &r.NewAssetID,
		&r.RequestedCategoryID, &r.RequestedCategoryName, &r.ExpectedReturnAt, &r.Reason, &accRaw,
		&r.ApprovalMode, &r.ApprovalBindingID, &r.ExternalApprovalID, &r.ApprovalStatus,
		&r.ApproverUserID, &r.ApprovalComment, &r.ApprovedAt, &r.ApprovalSyncedAt,
		&r.SignoffTokenHash, &r.SignoffExpiresAt, &r.RepairCostCents, &r.VendorName, &metaRaw,
		&r.Version, &r.CreatedAt, &r.UpdatedAt); err != nil {
		return domain.Request{}, mapNoRows(err)
	}
	_ = json.Unmarshal(accRaw, &r.AccessoriesSpec)
	_ = json.Unmarshal(metaRaw, &r.Metadata)
	return r, nil
}

func scanContract(row sc) (domain.Contract, error) {
	var c domain.Contract
	var attRaw []byte
	if err := row.Scan(&c.ID, &c.ContractNo, &c.ContractKind, &c.Title, &c.VendorName, &c.VendorContact, &c.VendorPhone,
		&c.StartDate, &c.EndDate, &c.BillingCycle, &c.TotalAmountCents, &c.MonthlyAmountCents, &c.DepositCents, &c.Currency,
		&c.AutoRenew, &c.RemindDaysBefore, &c.Status, &attRaw, &c.Notes, &c.CreatedBy, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return domain.Contract{}, mapNoRows(err)
	}
	_ = json.Unmarshal(attRaw, &c.AttachmentBlobKeys)
	return c, nil
}

func scanAudit(row sc) (domain.Audit, error) {
	var a domain.Audit
	var scopeRaw, tracksRaw, statsRaw []byte
	if err := row.Scan(&a.ID, &a.AuditNo, &a.Title, &scopeRaw, &tracksRaw, &a.OnlineWindowDays, &a.Status,
		&a.BaselineFrozenAt, &a.DueAt, &statsRaw, &a.CreatedBy, &a.CompletedAt, &a.CreatedAt, &a.UpdatedAt); err != nil {
		return domain.Audit{}, mapNoRows(err)
	}
	_ = json.Unmarshal(scopeRaw, &a.ScopeFilter)
	_ = json.Unmarshal(tracksRaw, &a.EnabledTracks)
	_ = json.Unmarshal(statsRaw, &a.SummaryStats)
	return a, nil
}

func mustJSON(v any, fallback string) string {
	if v == nil {
		return fallback
	}
	b, err := json.Marshal(v)
	if err != nil || string(b) == "null" {
		return fallback
	}
	return string(b)
}

func mapNoRows(err error) error {
	if strings.Contains(err.Error(), "no rows") {
		return apperrors.ErrNotFound
	}
	return err
}

func isUniqueErr(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func mapPGErr(err error) error {
	if isUniqueErr(err) {
		return fmt.Errorf("%w: %v", apperrors.ErrConflict, err)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return fmt.Errorf("%w: referenced record exists or is missing", apperrors.ErrConflict)
	}
	return err
}
