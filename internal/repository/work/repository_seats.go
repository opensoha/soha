package work

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	domainwork "github.com/opensoha/soha/internal/domain/work"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const defaultSeatSettingsID = "default"

func defaultSeatSettings() domainwork.SeatSettings {
	return domainwork.SeatSettings{
		EnforceSeatCheck: false,
		SeatLimit:        0,
		AutoProvisionSSO: true,
		UpdatedBy:        "",
		UpdatedAt:        time.Time{},
	}
}

func isSeatActiveAt(seat domainwork.Seat, now time.Time) bool {
	if seat.Status != domainwork.SeatStatusActive {
		return false
	}
	if seat.ExpiresAt != nil && !now.IsZero() && now.After(*seat.ExpiresAt) {
		return false
	}
	return true
}

func inviteDeepLink(code string) string {
	return "sohawork://invite?code=" + code
}

func computeInviteStatus(inv domainwork.Invite, now time.Time) string {
	if inv.Status == domainwork.InviteStatusRevoked {
		return domainwork.InviteStatusRevoked
	}
	if inv.UsedCount >= inv.MaxUses {
		return domainwork.InviteStatusExhausted
	}
	if !inv.ExpiresAt.IsZero() && now.After(inv.ExpiresAt) {
		return domainwork.InviteStatusExpired
	}
	return domainwork.InviteStatusActive
}

// --- MemoryRepository ---

func (r *MemoryRepository) GetSeatSettings(_ context.Context) (domainwork.SeatSettings, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.seatSettings == nil {
		return defaultSeatSettings(), nil
	}
	return *r.seatSettings, nil
}

func (r *MemoryRepository) UpsertSeatSettings(_ context.Context, settings domainwork.SeatSettings) (domainwork.SeatSettings, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	copyVal := settings
	r.seatSettings = &copyVal
	return copyVal, nil
}

func (r *MemoryRepository) GetSeatByUserID(_ context.Context, userID string) (domainwork.Seat, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	seat, ok := r.seats[userID]
	return seat, ok, nil
}

func (r *MemoryRepository) ListSeats(_ context.Context) ([]domainwork.Seat, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]domainwork.Seat, 0, len(r.seats))
	for _, s := range r.seats {
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b domainwork.Seat) int {
		return b.UpdatedAt.Compare(a.UpdatedAt)
	})
	return out, nil
}

func (r *MemoryRepository) CountActiveSeats(_ context.Context, now time.Time) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	count := 0
	for _, s := range r.seats {
		if isSeatActiveAt(s, now) {
			count++
		}
	}
	return count, nil
}

func (r *MemoryRepository) UpsertSeat(_ context.Context, seat domainwork.Seat) (domainwork.Seat, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if existing, ok := r.seats[seat.UserID]; ok {
		seat.ID = existing.ID
		seat.CreatedAt = existing.CreatedAt
	}
	r.seats[seat.UserID] = seat
	return seat, nil
}

func (r *MemoryRepository) UpsertSeatWithLimit(_ context.Context, seat domainwork.Seat, now time.Time) (domainwork.Seat, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	limit := 0
	if r.seatSettings != nil {
		limit = r.seatSettings.SeatLimit
	}
	existing, hasExisting := r.seats[seat.UserID]
	alreadyActive := hasExisting && isSeatActiveAt(existing, now)
	if !alreadyActive && isSeatActiveAt(seat, now) && limit > 0 {
		active := 0
		for _, s := range r.seats {
			if isSeatActiveAt(s, now) {
				active++
			}
		}
		if active >= limit {
			return domainwork.Seat{}, fmt.Errorf("%w: work seat limit (%d) reached", apperrors.ErrConflict, limit)
		}
	}
	if hasExisting {
		seat.ID = existing.ID
		seat.CreatedAt = existing.CreatedAt
	}
	r.seats[seat.UserID] = seat
	return seat, nil
}

func (r *MemoryRepository) RevokeSeat(_ context.Context, userID string, now time.Time) (domainwork.Seat, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	existing, ok := r.seats[userID]
	if !ok {
		return domainwork.Seat{}, false, nil
	}
	existing.Status = domainwork.SeatStatusRevoked
	existing.UpdatedAt = now
	r.seats[userID] = existing
	return existing, true, nil
}

func (r *MemoryRepository) ListInvites(_ context.Context) ([]domainwork.Invite, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now().UTC()
	out := make([]domainwork.Invite, 0, len(r.invites))
	for _, inv := range r.invites {
		inv.Status = computeInviteStatus(inv, now)
		inv.DeepLink = inviteDeepLink(inv.Code)
		out = append(out, inv)
	}
	slices.SortFunc(out, func(a, b domainwork.Invite) int {
		return b.CreatedAt.Compare(a.CreatedAt)
	})
	return out, nil
}

func (r *MemoryRepository) CreateInvite(_ context.Context, invite domainwork.Invite) (domainwork.Invite, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	invite.Code = strings.ToUpper(strings.TrimSpace(invite.Code))
	invite.DeepLink = inviteDeepLink(invite.Code)
	r.invites[invite.ID] = invite
	return invite, nil
}

func (r *MemoryRepository) RevokeInvite(_ context.Context, inviteID string, now time.Time) (domainwork.Invite, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	inv, ok := r.invites[inviteID]
	if !ok {
		return domainwork.Invite{}, false, nil
	}
	inv.Status = domainwork.InviteStatusRevoked
	inv.UpdatedAt = now
	inv.DeepLink = inviteDeepLink(inv.Code)
	r.invites[inviteID] = inv
	return inv, true, nil
}

func (r *MemoryRepository) RedeemInviteAndGrantSeat(_ context.Context, code string, seat domainwork.Seat, seatLimit int, now time.Time) (domainwork.Seat, domainwork.Invite, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	normalized := strings.ToUpper(strings.TrimSpace(code))
	var foundID string
	var inv domainwork.Invite
	for id, candidate := range r.invites {
		if strings.ToUpper(candidate.Code) == normalized {
			foundID = id
			inv = candidate
			break
		}
	}
	if foundID == "" {
		return domainwork.Seat{}, domainwork.Invite{}, apperrors.ErrNotFound
	}
	if inv.Status == domainwork.InviteStatusRevoked {
		return domainwork.Seat{}, domainwork.Invite{}, fmt.Errorf("%w: invite has been revoked", apperrors.ErrConflict)
	}
	if !inv.ExpiresAt.IsZero() && now.After(inv.ExpiresAt) {
		inv.Status = domainwork.InviteStatusExpired
		r.invites[foundID] = inv
		return domainwork.Seat{}, domainwork.Invite{}, fmt.Errorf("%w: invite has expired", apperrors.ErrConflict)
	}

	existing, hasExisting := r.seats[seat.UserID]
	if hasExisting && (existing.Status == domainwork.SeatStatusRevoked || existing.Status == domainwork.SeatStatusSuspended) {
		return domainwork.Seat{}, domainwork.Invite{}, fmt.Errorf("%w: seat is %s and cannot self-reinstate via invite", apperrors.ErrAccessDenied, existing.Status)
	}
	if hasExisting && isSeatActiveAt(existing, now) {
		inv.DeepLink = inviteDeepLink(inv.Code)
		return existing, inv, nil
	}
	if inv.UsedCount >= inv.MaxUses {
		inv.Status = domainwork.InviteStatusExhausted
		r.invites[foundID] = inv
		return domainwork.Seat{}, domainwork.Invite{}, fmt.Errorf("%w: invite has reached max uses", apperrors.ErrConflict)
	}
	if seatLimit > 0 {
		active := 0
		for _, s := range r.seats {
			if isSeatActiveAt(s, now) {
				active++
			}
		}
		if active >= seatLimit {
			return domainwork.Seat{}, domainwork.Invite{}, fmt.Errorf("%w: work seat limit (%d) reached", apperrors.ErrConflict, seatLimit)
		}
	}

	inv.UsedCount++
	inv.UpdatedAt = now
	if inv.UsedCount >= inv.MaxUses {
		inv.Status = domainwork.InviteStatusExhausted
	}
	inv.DeepLink = inviteDeepLink(inv.Code)
	r.invites[foundID] = inv

	if hasExisting {
		seat.ID = existing.ID
		seat.CreatedAt = existing.CreatedAt
	}
	seat.OrgID = inv.OrgID
	seat.Role = inv.Role
	seat.Status = domainwork.SeatStatusActive
	seat.Source = domainwork.SeatSourceInvite
	seat.InviteID = inv.ID
	seat.GrantedBy = inv.CreatedBy
	seat.UpdatedAt = now
	r.seats[seat.UserID] = seat
	return seat, inv, nil
}

// --- GORMRepository ---

type workSeatRow struct {
	ID          string     `gorm:"column:id;primaryKey"`
	UserID      string     `gorm:"column:user_id"`
	DisplayName string     `gorm:"column:display_name"`
	Email       string     `gorm:"column:email"`
	OrgID       string     `gorm:"column:org_id"`
	Role        string     `gorm:"column:role"`
	Status      string     `gorm:"column:status"`
	Source      string     `gorm:"column:source"`
	InviteID    string     `gorm:"column:invite_id"`
	GrantedBy   string     `gorm:"column:granted_by"`
	ExpiresAt   *time.Time `gorm:"column:expires_at"`
	CreatedAt   time.Time  `gorm:"column:created_at"`
	UpdatedAt   time.Time  `gorm:"column:updated_at"`
}

func (workSeatRow) TableName() string { return "work_seats" }

func (row workSeatRow) toDomain() domainwork.Seat {
	return domainwork.Seat{
		ID: row.ID, UserID: row.UserID, DisplayName: row.DisplayName, Email: row.Email,
		OrgID: row.OrgID, Role: row.Role, Status: row.Status, Source: row.Source,
		InviteID: row.InviteID, GrantedBy: row.GrantedBy, ExpiresAt: row.ExpiresAt,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

type workInviteRow struct {
	ID        string    `gorm:"column:id;primaryKey"`
	Code      string    `gorm:"column:code"`
	OrgID     string    `gorm:"column:org_id"`
	Role      string    `gorm:"column:role"`
	Note      string    `gorm:"column:note"`
	MaxUses   int       `gorm:"column:max_uses"`
	UsedCount int       `gorm:"column:used_count"`
	Status    string    `gorm:"column:status"`
	ExpiresAt time.Time `gorm:"column:expires_at"`
	CreatedBy string    `gorm:"column:created_by"`
	CreatedAt time.Time `gorm:"column:created_at"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
}

func (workInviteRow) TableName() string { return "work_invites" }

func (row workInviteRow) toDomain(now time.Time) domainwork.Invite {
	inv := domainwork.Invite{
		ID: row.ID, Code: row.Code, OrgID: row.OrgID, Role: row.Role, Note: row.Note,
		MaxUses: row.MaxUses, UsedCount: row.UsedCount, Status: row.Status,
		DeepLink: inviteDeepLink(row.Code), ExpiresAt: row.ExpiresAt,
		CreatedBy: row.CreatedBy, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
	if !now.IsZero() {
		inv.Status = computeInviteStatus(inv, now)
	}
	return inv
}

type workSeatSettingsRow struct {
	ID               string    `gorm:"column:id;primaryKey"`
	EnforceSeatCheck bool      `gorm:"column:enforce_seat_check"`
	SeatLimit        int       `gorm:"column:seat_limit"`
	AutoProvisionSSO bool      `gorm:"column:auto_provision_sso"`
	UpdatedBy        string    `gorm:"column:updated_by"`
	UpdatedAt        time.Time `gorm:"column:updated_at"`
}

func (workSeatSettingsRow) TableName() string { return "work_seat_settings" }

func (r *GORMRepository) GetSeatSettings(ctx context.Context) (domainwork.SeatSettings, error) {
	var row workSeatSettingsRow
	err := r.db.WithContext(ctx).Where("id = ?", defaultSeatSettingsID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return defaultSeatSettings(), nil
	}
	if err != nil {
		return domainwork.SeatSettings{}, err
	}
	return domainwork.SeatSettings{
		EnforceSeatCheck: row.EnforceSeatCheck,
		SeatLimit:        row.SeatLimit,
		AutoProvisionSSO: row.AutoProvisionSSO,
		UpdatedBy:        row.UpdatedBy,
		UpdatedAt:        row.UpdatedAt,
	}, nil
}

func (r *GORMRepository) UpsertSeatSettings(ctx context.Context, settings domainwork.SeatSettings) (domainwork.SeatSettings, error) {
	row := workSeatSettingsRow{
		ID:               defaultSeatSettingsID,
		EnforceSeatCheck: settings.EnforceSeatCheck,
		SeatLimit:        settings.SeatLimit,
		AutoProvisionSSO: settings.AutoProvisionSSO,
		UpdatedBy:        settings.UpdatedBy,
		UpdatedAt:        settings.UpdatedAt,
	}
	err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"enforce_seat_check", "seat_limit", "auto_provision_sso", "updated_by", "updated_at"}),
	}).Create(&row).Error
	if err != nil {
		return domainwork.SeatSettings{}, err
	}
	return settings, nil
}

func (r *GORMRepository) GetSeatByUserID(ctx context.Context, userID string) (domainwork.Seat, bool, error) {
	var row workSeatRow
	err := r.db.WithContext(ctx).Where("user_id = ?", userID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domainwork.Seat{}, false, nil
	}
	if err != nil {
		return domainwork.Seat{}, false, err
	}
	return row.toDomain(), true, nil
}

func (r *GORMRepository) ListSeats(ctx context.Context) ([]domainwork.Seat, error) {
	var rows []workSeatRow
	if err := r.db.WithContext(ctx).Order("updated_at DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]domainwork.Seat, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.toDomain())
	}
	return out, nil
}

func (r *GORMRepository) CountActiveSeats(ctx context.Context, now time.Time) (int, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&workSeatRow{}).
		Where("status = ? AND (expires_at IS NULL OR expires_at > ?)", domainwork.SeatStatusActive, now).
		Count(&count).Error
	return int(count), err
}

func (r *GORMRepository) UpsertSeat(ctx context.Context, seat domainwork.Seat) (domainwork.Seat, error) {
	row := workSeatRow{
		ID: seat.ID, UserID: seat.UserID, DisplayName: seat.DisplayName, Email: seat.Email,
		OrgID: seat.OrgID, Role: seat.Role, Status: seat.Status, Source: seat.Source,
		InviteID: seat.InviteID, GrantedBy: seat.GrantedBy, ExpiresAt: seat.ExpiresAt,
		CreatedAt: seat.CreatedAt, UpdatedAt: seat.UpdatedAt,
	}
	err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"display_name", "email", "org_id", "role", "status", "source", "invite_id", "granted_by", "expires_at", "updated_at",
		}),
	}).Create(&row).Error
	if err != nil {
		return domainwork.Seat{}, err
	}
	saved, _, err := r.GetSeatByUserID(ctx, seat.UserID)
	return saved, err
}

func (r *GORMRepository) RevokeSeat(ctx context.Context, userID string, now time.Time) (domainwork.Seat, bool, error) {
	var row workSeatRow
	err := r.db.WithContext(ctx).Where("user_id = ?", userID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domainwork.Seat{}, false, nil
	}
	if err != nil {
		return domainwork.Seat{}, false, err
	}
	row.Status = domainwork.SeatStatusRevoked
	row.UpdatedAt = now
	if err := r.db.WithContext(ctx).Model(&workSeatRow{}).Where("id = ?", row.ID).
		Updates(map[string]any{"status": row.Status, "updated_at": row.UpdatedAt}).Error; err != nil {
		return domainwork.Seat{}, false, err
	}
	return row.toDomain(), true, nil
}

func (r *GORMRepository) ListInvites(ctx context.Context) ([]domainwork.Invite, error) {
	var rows []workInviteRow
	if err := r.db.WithContext(ctx).Order("created_at DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	out := make([]domainwork.Invite, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.toDomain(now))
	}
	return out, nil
}

func (r *GORMRepository) CreateInvite(ctx context.Context, invite domainwork.Invite) (domainwork.Invite, error) {
	code := strings.ToUpper(strings.TrimSpace(invite.Code))
	row := workInviteRow{
		ID: invite.ID, Code: code, OrgID: invite.OrgID, Role: invite.Role, Note: invite.Note,
		MaxUses: invite.MaxUses, UsedCount: invite.UsedCount, Status: invite.Status,
		ExpiresAt: invite.ExpiresAt, CreatedBy: invite.CreatedBy,
		CreatedAt: invite.CreatedAt, UpdatedAt: invite.UpdatedAt,
	}
	if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
		return domainwork.Invite{}, err
	}
	return row.toDomain(time.Time{}), nil
}

func (r *GORMRepository) RevokeInvite(ctx context.Context, inviteID string, now time.Time) (domainwork.Invite, bool, error) {
	var row workInviteRow
	err := r.db.WithContext(ctx).Where("id = ?", inviteID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domainwork.Invite{}, false, nil
	}
	if err != nil {
		return domainwork.Invite{}, false, err
	}
	row.Status = domainwork.InviteStatusRevoked
	row.UpdatedAt = now
	if err := r.db.WithContext(ctx).Model(&workInviteRow{}).Where("id = ?", row.ID).
		Updates(map[string]any{"status": row.Status, "updated_at": row.UpdatedAt}).Error; err != nil {
		return domainwork.Invite{}, false, err
	}
	return row.toDomain(time.Time{}), true, nil
}

func (r *GORMRepository) UpsertSeatWithLimit(ctx context.Context, seat domainwork.Seat, now time.Time) (domainwork.Seat, error) {
	var out domainwork.Seat
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		settings, err := lockSeatSettingsTx(tx, now)
		if err != nil {
			return err
		}
		var existing workSeatRow
		hasExisting := false
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ?", seat.UserID).First(&existing).Error; e == nil {
			hasExisting = true
		} else if !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		alreadyActive := hasExisting && isSeatActiveAt(existing.toDomain(), now)
		if !alreadyActive && isSeatActiveAt(seat, now) && settings.SeatLimit > 0 {
			var active int64
			if e := tx.Model(&workSeatRow{}).
				Where("status = ? AND (expires_at IS NULL OR expires_at > ?)", domainwork.SeatStatusActive, now).
				Count(&active).Error; e != nil {
				return e
			}
			if int(active) >= settings.SeatLimit {
				return fmt.Errorf("%w: work seat limit (%d) reached", apperrors.ErrConflict, settings.SeatLimit)
			}
		}
		row := workSeatRow{
			ID: seat.ID, UserID: seat.UserID, DisplayName: seat.DisplayName, Email: seat.Email,
			OrgID: seat.OrgID, Role: seat.Role, Status: seat.Status, Source: seat.Source,
			InviteID: seat.InviteID, GrantedBy: seat.GrantedBy, ExpiresAt: seat.ExpiresAt,
			CreatedAt: seat.CreatedAt, UpdatedAt: seat.UpdatedAt,
		}
		if hasExisting {
			row.ID = existing.ID
			row.CreatedAt = existing.CreatedAt
		}
		if e := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "user_id"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"display_name", "email", "org_id", "role", "status", "source", "invite_id", "granted_by", "expires_at", "updated_at",
			}),
		}).Create(&row).Error; e != nil {
			return e
		}
		out = row.toDomain()
		return nil
	})
	return out, err
}

func lockSeatSettingsTx(tx *gorm.DB, now time.Time) (workSeatSettingsRow, error) {
	def := workSeatSettingsRow{
		ID:               defaultSeatSettingsID,
		EnforceSeatCheck: false,
		SeatLimit:        0,
		AutoProvisionSSO: true,
		UpdatedBy:        "",
		UpdatedAt:        now,
	}
	if err := tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoNothing: true,
	}).Create(&def).Error; err != nil {
		return workSeatSettingsRow{}, err
	}
	var locked workSeatSettingsRow
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", defaultSeatSettingsID).First(&locked).Error; err != nil {
		return workSeatSettingsRow{}, err
	}
	return locked, nil
}

func (r *GORMRepository) RedeemInviteAndGrantSeat(ctx context.Context, code string, seat domainwork.Seat, _ int, now time.Time) (domainwork.Seat, domainwork.Invite, error) {
	normalized := strings.ToUpper(strings.TrimSpace(code))
	var outSeat domainwork.Seat
	var outInvite domainwork.Invite
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		settings, err := lockSeatSettingsTx(tx, now)
		if err != nil {
			return err
		}
		inv, err := lockInviteForRedemptionTx(tx, normalized, now)
		if err != nil {
			return err
		}

		var existing workSeatRow
		hasExisting := false
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ?", seat.UserID).First(&existing).Error; e == nil {
			hasExisting = true
		} else if !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		if hasExisting && (existing.Status == domainwork.SeatStatusRevoked || existing.Status == domainwork.SeatStatusSuspended) {
			return fmt.Errorf("%w: seat is %s and cannot self-reinstate via invite", apperrors.ErrAccessDenied, existing.Status)
		}
		if hasExisting && isSeatActiveAt(existing.toDomain(), now) {
			outSeat = existing.toDomain()
			outInvite = inv.toDomain(now)
			return nil
		}
		if inv.UsedCount >= inv.MaxUses {
			if e := tx.Model(&workInviteRow{}).Where("id = ?", inv.ID).Updates(map[string]any{"status": domainwork.InviteStatusExhausted, "updated_at": now}).Error; e != nil {
				return e
			}
			return fmt.Errorf("%w: invite has reached max uses", apperrors.ErrConflict)
		}
		if settings.SeatLimit > 0 {
			var active int64
			if e := tx.Model(&workSeatRow{}).
				Where("status = ? AND (expires_at IS NULL OR expires_at > ?)", domainwork.SeatStatusActive, now).
				Count(&active).Error; e != nil {
				return e
			}
			if int(active) >= settings.SeatLimit {
				return fmt.Errorf("%w: work seat limit (%d) reached", apperrors.ErrConflict, settings.SeatLimit)
			}
		}

		inv.UsedCount++
		inv.UpdatedAt = now
		if inv.UsedCount >= inv.MaxUses {
			inv.Status = domainwork.InviteStatusExhausted
		}
		if e := tx.Model(&workInviteRow{}).Where("id = ?", inv.ID).
			Updates(map[string]any{"used_count": inv.UsedCount, "status": inv.Status, "updated_at": now}).Error; e != nil {
			return e
		}

		seatRow := workSeatRow{
			ID: seat.ID, UserID: seat.UserID, DisplayName: seat.DisplayName, Email: seat.Email,
			OrgID: inv.OrgID, Role: inv.Role, Status: domainwork.SeatStatusActive,
			Source: domainwork.SeatSourceInvite, InviteID: inv.ID, GrantedBy: inv.CreatedBy,
			CreatedAt: now, UpdatedAt: now,
		}
		if hasExisting {
			seatRow.ID = existing.ID
			seatRow.CreatedAt = existing.CreatedAt
		}
		if e := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "user_id"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"display_name", "email", "org_id", "role", "status", "source", "invite_id", "granted_by", "expires_at", "updated_at",
			}),
		}).Create(&seatRow).Error; e != nil {
			return e
		}
		outSeat = seatRow.toDomain()
		outInvite = inv.toDomain(now)
		return nil
	})
	if err != nil {
		return domainwork.Seat{}, domainwork.Invite{}, err
	}
	return outSeat, outInvite, nil
}

func lockInviteForRedemptionTx(tx *gorm.DB, normalized string, now time.Time) (workInviteRow, error) {
	var invite workInviteRow
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("UPPER(code) = ?", normalized).First(&invite).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return workInviteRow{}, apperrors.ErrNotFound
	}
	if err != nil {
		return workInviteRow{}, err
	}
	if invite.Status == domainwork.InviteStatusRevoked {
		return workInviteRow{}, fmt.Errorf("%w: invite has been revoked", apperrors.ErrConflict)
	}
	if now.After(invite.ExpiresAt) {
		if err := tx.Model(&workInviteRow{}).Where("id = ?", invite.ID).Updates(map[string]any{"status": domainwork.InviteStatusExpired, "updated_at": now}).Error; err != nil {
			return workInviteRow{}, err
		}
		return workInviteRow{}, fmt.Errorf("%w: invite has expired", apperrors.ErrConflict)
	}
	return invite, nil
}
