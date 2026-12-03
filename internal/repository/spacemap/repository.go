package spacemap

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	appspacemap "github.com/opensoha/soha/internal/application/spacemap"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"gorm.io/gorm"
)

// Repository persists space map floors and the latest activity signal.
type Repository struct {
	db *gorm.DB
}

// New creates a PostgreSQL-backed space map repository.
func New(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

// ListFloors returns all floors in deterministic office-first order.
func (r *Repository) ListFloors(ctx context.Context) ([]appspacemap.Floor, error) {
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT id, name, kind, width, depth, version, placements
		FROM public.space_map_floors
		ORDER BY CASE kind WHEN 'office' THEN 0 ELSE 1 END, name ASC, id ASC
	`).Rows()
	if err != nil {
		return nil, fmt.Errorf("list space map floors: %w", err)
	}
	defer func() { _ = rows.Close() }()
	floors := make([]appspacemap.Floor, 0)
	for rows.Next() {
		floor, err := scanFloor(rows)
		if err != nil {
			return nil, err
		}
		floors = append(floors, floor)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return floors, nil
}

// GetFloor loads one floor or returns ErrNotFound.
func (r *Repository) GetFloor(ctx context.Context, id string) (appspacemap.Floor, error) {
	row := r.db.WithContext(ctx).Raw(`
		SELECT id, name, kind, width, depth, version, placements
		FROM public.space_map_floors
		WHERE id = ?
	`, id).Row()
	floor, err := scanFloor(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return appspacemap.Floor{}, apperrors.ErrNotFound
		}
		return appspacemap.Floor{}, err
	}
	return floor, nil
}

// SaveFloor writes one floor with revision checking and cross-floor
// person-seat/resource uniqueness. Only shared seats or resources serialize
// different floors; disjoint floors remain concurrent.
func (r *Repository) SaveFloor(ctx context.Context, floor appspacemap.Floor, create bool, expectedVersion int) (appspacemap.Floor, error) {
	saved := floor
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := advisoryLock(tx, "space-map-floor:"+floor.ID); err != nil {
			return err
		}
		if create {
			var count int64
			if err := tx.Raw(`SELECT COUNT(*) FROM public.space_map_floors WHERE id = ?`, floor.ID).Scan(&count).Error; err != nil {
				return fmt.Errorf("check space map floor existence: %w", err)
			}
			if count > 0 {
				return fmt.Errorf("%w: floor already exists", apperrors.ErrConflict)
			}
		} else {
			var version int
			err := tx.Raw(`SELECT version FROM public.space_map_floors WHERE id = ? FOR UPDATE`, floor.ID).Row().Scan(&version)
			if errors.Is(err, sql.ErrNoRows) {
				return apperrors.ErrNotFound
			}
			if err != nil {
				return fmt.Errorf("load space map floor revision: %w", err)
			}
			if version != expectedVersion {
				return fmt.Errorf("%w: floor revision is stale", apperrors.ErrConflict)
			}
		}
		for _, key := range placementLockKeys(floor.Placements) {
			if err := advisoryLock(tx, key); err != nil {
				return err
			}
		}
		if err := checkCrossFloorUniqueness(tx, floor.ID, floor.Placements); err != nil {
			return err
		}
		raw, err := json.Marshal(floor.Placements)
		if err != nil {
			return fmt.Errorf("encode space map placements: %w", err)
		}
		nextVersion := expectedVersion + 1
		if create {
			err = tx.Exec(`
				INSERT INTO public.space_map_floors (id, name, kind, width, depth, version, placements)
				VALUES (?, ?, ?, ?, ?, ?, ?::jsonb)
			`, floor.ID, floor.Name, floor.Kind, floor.Width, floor.Depth, nextVersion, string(raw)).Error
			if err != nil {
				if isUniqueViolation(err) {
					return fmt.Errorf("%w: floor already exists", apperrors.ErrConflict)
				}
				return fmt.Errorf("create space map floor: %w", err)
			}
		} else {
			result := tx.Exec(`
				UPDATE public.space_map_floors
				SET name = ?, kind = ?, width = ?, depth = ?, version = version + 1, placements = ?::jsonb, updated_at = now()
				WHERE id = ? AND version = ?
			`, floor.Name, floor.Kind, floor.Width, floor.Depth, string(raw), floor.ID, expectedVersion)
			if result.Error != nil {
				return fmt.Errorf("update space map floor: %w", result.Error)
			}
			if result.RowsAffected == 0 {
				return fmt.Errorf("%w: floor revision is stale", apperrors.ErrConflict)
			}
		}
		saved.Version = nextVersion
		saved.Placements = floor.Placements
		return nil
	})
	if err != nil {
		return appspacemap.Floor{}, err
	}
	return saved, nil
}

// SearchPeople returns at most limit active employees without email or raw metadata.
func (r *Repository) SearchPeople(ctx context.Context, query string, limit int) ([]appspacemap.Person, error) {
	if limit < 1 || limit > 100 {
		return nil, fmt.Errorf("%w: people limit must be between 1 and 100", apperrors.ErrInvalidArgument)
	}
	query = strings.TrimSpace(query)
	sql := `
		SELECT id, COALESCE(NULLIF(btrim(display_name), ''), username), preferences
		FROM public.users
		WHERE status = 'active'`
	args := []any{}
	if query != "" {
		pattern := "%" + escapeLike(query) + "%"
		sql += ` AND (display_name ILIKE ? ESCAPE '\' OR username ILIKE ? ESCAPE '\')`
		args = append(args, pattern, pattern)
	}
	sql += ` ORDER BY COALESCE(NULLIF(btrim(display_name), ''), username) ASC, id ASC LIMIT ?`
	args = append(args, limit)
	rows, err := r.db.WithContext(ctx).Raw(sql, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("search space map people: %w", err)
	}
	defer func() { _ = rows.Close() }()
	people := make([]appspacemap.Person, 0, limit)
	for rows.Next() {
		person, err := scanPerson(rows)
		if err != nil {
			return nil, err
		}
		people = append(people, person)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return people, nil
}

// ActivePeople resolves only active employees.
func (r *Repository) ActivePeople(ctx context.Context, ids []string) (map[string]appspacemap.Person, error) {
	people := make(map[string]appspacemap.Person, len(ids))
	unique := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return people, nil
	}
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT id, COALESCE(NULLIF(btrim(display_name), ''), username), preferences
		FROM public.users
		WHERE status = 'active' AND id IN ?
	`, unique).Rows()
	if err != nil {
		return nil, fmt.Errorf("load space map people: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		person, err := scanPerson(rows)
		if err != nil {
			return nil, err
		}
		people[person.UserID] = person
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return people, nil
}

// ActivityAt returns the latest foreground signal per principal.
func (r *Repository) ActivityAt(ctx context.Context, ids []string) (map[string]time.Time, error) {
	result := make(map[string]time.Time, len(ids))
	unique := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return result, nil
	}
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT user_id, last_foreground_at
		FROM public.space_map_activity
		WHERE user_id IN ?
	`, unique).Rows()
	if err != nil {
		return nil, fmt.Errorf("load space map activity: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var userID string
		var at time.Time
		if err := rows.Scan(&userID, &at); err != nil {
			return nil, err
		}
		result[userID] = at.UTC()
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

// TouchActivity throttles the latest foreground signal for one principal.
func (r *Repository) TouchActivity(ctx context.Context, userID string, now time.Time, gap time.Duration) error {
	if strings.TrimSpace(userID) == "" {
		return apperrors.ErrUnauthorized
	}
	threshold := now.Add(-gap)
	return r.db.WithContext(ctx).Exec(`
		INSERT INTO public.space_map_activity (user_id, last_foreground_at, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT (user_id) DO UPDATE SET
			last_foreground_at = EXCLUDED.last_foreground_at,
			updated_at = EXCLUDED.updated_at
		WHERE space_map_activity.last_foreground_at <= ?
	`, userID, now, now, threshold).Error
}

// LocateResource finds a mapped resource across floors in deterministic order.
func (r *Repository) LocateResource(ctx context.Context, kind appspacemap.ResourceKind, resourceID string) (appspacemap.ResourceLocation, bool, error) {
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT id, placements
		FROM public.space_map_floors
		ORDER BY id ASC
	`).Rows()
	if err != nil {
		return appspacemap.ResourceLocation{}, false, fmt.Errorf("locate space map resource: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var floorID string
		var raw []byte
		if err := rows.Scan(&floorID, &raw); err != nil {
			return appspacemap.ResourceLocation{}, false, err
		}
		placements, err := decodePlacements(raw)
		if err != nil {
			return appspacemap.ResourceLocation{}, false, err
		}
		for _, placement := range placements {
			if placement.ResourceKind == kind && placement.ResourceID == resourceID {
				return appspacemap.ResourceLocation{FloorID: floorID, PlacementID: placement.ID}, true, nil
			}
		}
	}
	if err := rows.Err(); err != nil {
		return appspacemap.ResourceLocation{}, false, err
	}
	return appspacemap.ResourceLocation{}, false, nil
}

func scanFloor(scanner interface{ Scan(...any) error }) (appspacemap.Floor, error) {
	var floor appspacemap.Floor
	var raw []byte
	if err := scanner.Scan(&floor.ID, &floor.Name, &floor.Kind, &floor.Width, &floor.Depth, &floor.Version, &raw); err != nil {
		return appspacemap.Floor{}, err
	}
	placements, err := decodePlacements(raw)
	if err != nil {
		return appspacemap.Floor{}, err
	}
	floor.Placements = placements
	return floor, nil
}

func scanPerson(scanner interface{ Scan(...any) error }) (appspacemap.Person, error) {
	var person appspacemap.Person
	var preferences []byte
	if err := scanner.Scan(&person.UserID, &person.DisplayName, &preferences); err != nil {
		return appspacemap.Person{}, err
	}
	person.AvatarURL = avatarURL(preferences)
	return person, nil
}

func decodePlacements(raw []byte) ([]appspacemap.Placement, error) {
	if len(raw) == 0 {
		return []appspacemap.Placement{}, nil
	}
	var placements []appspacemap.Placement
	if err := json.Unmarshal(raw, &placements); err != nil {
		return nil, fmt.Errorf("decode space map placements: %w", err)
	}
	if placements == nil {
		placements = []appspacemap.Placement{}
	}
	return placements, nil
}

func avatarURL(preferences []byte) string {
	if len(preferences) == 0 {
		return ""
	}
	var values map[string]any
	if json.Unmarshal(preferences, &values) != nil {
		return ""
	}
	value, _ := values["avatarUrl"].(string)
	return value
}

func escapeLike(value string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(value)
}

func advisoryLock(tx *gorm.DB, key string) error {
	if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtext(?))`, key).Error; err != nil {
		return fmt.Errorf("lock space map mutation: %w", err)
	}
	return nil
}

func placementLockKeys(placements []appspacemap.Placement) []string {
	seen := make(map[string]struct{}, len(placements)*2)
	keys := make([]string, 0, len(placements)*2)
	add := func(key string) {
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		keys = append(keys, key)
	}
	for _, placement := range placements {
		if placement.UserID != "" {
			add("space-map-seat:" + placement.UserID)
		}
		if placement.ResourceKind != "" && placement.ResourceID != "" {
			add("space-map-resource:" + string(placement.ResourceKind) + ":" + placement.ResourceID)
		}
	}
	sort.Strings(keys)
	return keys
}

func checkCrossFloorUniqueness(tx *gorm.DB, floorID string, placements []appspacemap.Placement) error {
	rows, err := tx.Raw(`
		SELECT id, placements
		FROM public.space_map_floors
		WHERE id <> ?
	`, floorID).Rows()
	if err != nil {
		return fmt.Errorf("load other space map floors: %w", err)
	}
	defer func() { _ = rows.Close() }()
	seatOwners := make(map[string]string, 8)
	resourceOwners := make(map[string]string, 8)
	for rows.Next() {
		var otherID string
		var raw []byte
		if err := rows.Scan(&otherID, &raw); err != nil {
			return err
		}
		other, err := decodePlacements(raw)
		if err != nil {
			return err
		}
		for _, placement := range other {
			if placement.UserID != "" {
				seatOwners[placement.UserID] = otherID
			}
			if placement.ResourceKind != "" && placement.ResourceID != "" {
				resourceOwners[string(placement.ResourceKind)+":"+placement.ResourceID] = otherID
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, placement := range placements {
		if placement.UserID != "" && seatOwners[placement.UserID] != "" {
			return fmt.Errorf("%w: the person already occupies a seat on another floor", apperrors.ErrConflict)
		}
		if placement.ResourceKind != "" && placement.ResourceID != "" {
			key := string(placement.ResourceKind) + ":" + placement.ResourceID
			if resourceOwners[key] != "" {
				return fmt.Errorf("%w: the resource is already mapped on another floor", apperrors.ErrConflict)
			}
		}
	}
	return nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
