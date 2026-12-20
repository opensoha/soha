package work

import (
	"context"
	"crypto/rand"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/google/uuid"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainwork "github.com/opensoha/soha/internal/domain/work"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const inviteCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func generateInviteCode() (string, error) {
	segment := func(n int) (string, error) {
		var b strings.Builder
		b.Grow(n)
		maxIdx := big.NewInt(int64(len(inviteCodeAlphabet)))
		for range n {
			idx, err := rand.Int(rand.Reader, maxIdx)
			if err != nil {
				return "", err
			}
			b.WriteByte(inviteCodeAlphabet[idx.Int64()])
		}
		return b.String(), nil
	}
	a, err := segment(4)
	if err != nil {
		return "", err
	}
	b, err := segment(4)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("SOHA-%s-%s", a, b), nil
}

func (s *Service) isWorkAdmin(ctx context.Context, principal domainidentity.Principal) bool {
	return s.authorizeAdminRead(ctx, principal) == nil
}

func (s *Service) requireSeatIfEnforced(ctx context.Context, principal domainidentity.Principal) error {
	seat, err := s.evaluateSeat(ctx, principal)
	if err != nil {
		return err
	}
	if seat.Enforced && !seat.HasSeat {
		return fmt.Errorf("%w: work_seat_required: Soha Work seat is %s", apperrors.ErrAccessDenied, seat.Status)
	}
	return nil
}

func (s *Service) evaluateSeat(ctx context.Context, principal domainidentity.Principal) (domainwork.SeatMeStatus, error) {
	settings, err := s.repo.GetSeatSettings(ctx)
	if err != nil {
		return domainwork.SeatMeStatus{}, err
	}
	isAdmin := s.isWorkAdmin(ctx, principal)
	seat, found, err := s.repo.GetSeatByUserID(ctx, strings.TrimSpace(principal.UserID))
	if err != nil {
		return domainwork.SeatMeStatus{}, err
	}
	now := s.now()
	if found {
		orgID := seat.OrgID
		if orgID == "" {
			orgID = "default"
		}
		status := seat.Status
		hasSeat := status == domainwork.SeatStatusActive
		if hasSeat && seat.ExpiresAt != nil && now.After(*seat.ExpiresAt) {
			status = domainwork.SeatStatusExpired
			hasSeat = false
		}
		if isAdmin {
			return domainwork.SeatMeStatus{
				HasSeat:   true,
				Enforced:  settings.EnforceSeatCheck,
				Status:    domainwork.SeatStatusActive,
				OrgID:     orgID,
				Role:      domainwork.SeatRoleAdmin,
				SeatID:    seat.ID,
				ExpiresAt: seat.ExpiresAt,
			}, nil
		}
		if !settings.EnforceSeatCheck {
			return domainwork.SeatMeStatus{
				HasSeat:   true,
				Enforced:  false,
				Status:    domainwork.SeatStatusActive,
				OrgID:     orgID,
				Role:      seat.Role,
				SeatID:    seat.ID,
				ExpiresAt: seat.ExpiresAt,
			}, nil
		}
		return domainwork.SeatMeStatus{
			HasSeat:   hasSeat,
			Enforced:  true,
			Status:    status,
			OrgID:     orgID,
			Role:      seat.Role,
			SeatID:    seat.ID,
			ExpiresAt: seat.ExpiresAt,
		}, nil
	}
	if isAdmin {
		return domainwork.SeatMeStatus{
			HasSeat:  true,
			Enforced: settings.EnforceSeatCheck,
			Status:   domainwork.SeatStatusActive,
			OrgID:    "default",
			Role:     domainwork.SeatRoleAdmin,
		}, nil
	}
	if !settings.EnforceSeatCheck {
		return domainwork.SeatMeStatus{
			HasSeat:  true,
			Enforced: false,
			Status:   domainwork.SeatStatusActive,
			OrgID:    "default",
			Role:     domainwork.SeatRoleMember,
		}, nil
	}
	return domainwork.SeatMeStatus{
		HasSeat:  false,
		Enforced: true,
		Status:   domainwork.SeatStatusUnassigned,
		OrgID:    "default",
		Role:     domainwork.SeatRoleMember,
	}, nil
}

func (s *Service) GetMySeatStatus(ctx context.Context, principal domainidentity.Principal) (domainwork.SeatMeStatus, error) {
	if _, err := s.authorize(ctx, principal); err != nil {
		return domainwork.SeatMeStatus{}, err
	}
	return s.evaluateSeat(ctx, principal)
}

func (s *Service) AcceptInvite(ctx context.Context, principal domainidentity.Principal, code string) (domainwork.SeatMeStatus, error) {
	userID, err := s.authorize(ctx, principal)
	if err != nil {
		return domainwork.SeatMeStatus{}, err
	}
	trimmed := strings.ToUpper(strings.TrimSpace(code))
	if len(trimmed) < 4 || len(trimmed) > 64 {
		return domainwork.SeatMeStatus{}, fmt.Errorf("%w: valid invite code is required", apperrors.ErrInvalidArgument)
	}
	settings, err := s.repo.GetSeatSettings(ctx)
	if err != nil {
		return domainwork.SeatMeStatus{}, err
	}
	now := s.now()
	displayName := strings.TrimSpace(principal.UserName)
	if displayName == "" {
		displayName = userID
	}
	seat, inv, err := s.repo.RedeemInviteAndGrantSeat(ctx, trimmed, domainwork.Seat{
		ID:          uuid.NewString(),
		UserID:      userID,
		DisplayName: displayName,
		Email:       strings.TrimSpace(principal.Email),
		CreatedAt:   now,
		UpdatedAt:   now,
	}, settings.SeatLimit, now)
	if err != nil {
		return domainwork.SeatMeStatus{}, err
	}
	s.recordAudit(ctx, principal, "invite.accept", inv.ID, map[string]any{"code": inv.Code, "orgId": seat.OrgID, "role": seat.Role})
	return domainwork.SeatMeStatus{
		HasSeat:   true,
		Enforced:  settings.EnforceSeatCheck,
		Status:    domainwork.SeatStatusActive,
		OrgID:     seat.OrgID,
		Role:      seat.Role,
		SeatID:    seat.ID,
		ExpiresAt: seat.ExpiresAt,
	}, nil
}

func (s *Service) ListAdminSeats(ctx context.Context, principal domainidentity.Principal) (domainwork.AdminSeatsOverview, error) {
	if err := s.authorizeAdminRead(ctx, principal); err != nil {
		return domainwork.AdminSeatsOverview{}, err
	}
	settings, err := s.repo.GetSeatSettings(ctx)
	if err != nil {
		return domainwork.AdminSeatsOverview{}, err
	}
	seats, err := s.repo.ListSeats(ctx)
	if err != nil {
		return domainwork.AdminSeatsOverview{}, err
	}
	active, err := s.repo.CountActiveSeats(ctx, s.now())
	if err != nil {
		return domainwork.AdminSeatsOverview{}, err
	}
	if seats == nil {
		seats = []domainwork.Seat{}
	}
	return domainwork.AdminSeatsOverview{
		Settings:    settings,
		ActiveSeats: active,
		Seats:       seats,
	}, nil
}

func (s *Service) UpsertAdminSeat(ctx context.Context, principal domainidentity.Principal, req domainwork.SeatGrantRequest) (domainwork.Seat, error) {
	if err := s.authorizeAdminRead(ctx, principal); err != nil {
		return domainwork.Seat{}, err
	}
	userID := strings.TrimSpace(req.UserID)
	if userID == "" {
		return domainwork.Seat{}, fmt.Errorf("%w: userId is required", apperrors.ErrInvalidArgument)
	}
	orgID := strings.TrimSpace(req.OrgID)
	if orgID == "" {
		orgID = "default"
	}
	role := strings.TrimSpace(req.Role)
	if role == "" {
		role = domainwork.SeatRoleMember
	}
	if role != domainwork.SeatRoleMember && role != domainwork.SeatRoleAdmin {
		return domainwork.Seat{}, fmt.Errorf("%w: role must be member or admin", apperrors.ErrInvalidArgument)
	}
	now := s.now()
	settings, err := s.repo.GetSeatSettings(ctx)
	if err != nil {
		return domainwork.Seat{}, err
	}
	existing, hasExisting, err := s.repo.GetSeatByUserID(ctx, userID)
	if err != nil {
		return domainwork.Seat{}, err
	}
	alreadyActive := hasExisting && existing.Status == domainwork.SeatStatusActive && (existing.ExpiresAt == nil || !now.After(*existing.ExpiresAt))
	if !alreadyActive && settings.SeatLimit > 0 {
		active, err := s.repo.CountActiveSeats(ctx, now)
		if err != nil {
			return domainwork.Seat{}, err
		}
		if active >= settings.SeatLimit {
			return domainwork.Seat{}, fmt.Errorf("%w: work seat limit (%d) reached", apperrors.ErrConflict, settings.SeatLimit)
		}
	}
	displayName := strings.TrimSpace(req.DisplayName)
	if displayName == "" && hasExisting {
		displayName = existing.DisplayName
	}
	if displayName == "" {
		displayName = userID
	}
	email := strings.TrimSpace(req.Email)
	if email == "" && hasExisting {
		email = existing.Email
	}
	seat, err := s.repo.UpsertSeat(ctx, domainwork.Seat{
		ID:          uuid.NewString(),
		UserID:      userID,
		DisplayName: displayName,
		Email:       email,
		OrgID:       orgID,
		Role:        role,
		Status:      domainwork.SeatStatusActive,
		Source:      domainwork.SeatSourceAdmin,
		GrantedBy:   principal.UserID,
		ExpiresAt:   req.ExpiresAt,
		CreatedAt:   now,
		UpdatedAt:   now,
	})
	if err != nil {
		return domainwork.Seat{}, err
	}
	s.recordAudit(ctx, principal, "seat.grant", userID, map[string]any{"orgId": orgID, "role": role})
	return seat, nil
}

func (s *Service) RevokeAdminSeat(ctx context.Context, principal domainidentity.Principal, userID string) (domainwork.Seat, error) {
	if err := s.authorizeAdminRead(ctx, principal); err != nil {
		return domainwork.Seat{}, err
	}
	seat, found, err := s.repo.RevokeSeat(ctx, strings.TrimSpace(userID), s.now())
	if err != nil {
		return domainwork.Seat{}, err
	}
	if !found {
		return domainwork.Seat{}, apperrors.ErrNotFound
	}
	s.recordAudit(ctx, principal, "seat.revoke", seat.UserID, map[string]any{"orgId": seat.OrgID})
	return seat, nil
}

func (s *Service) UpdateSeatSettings(ctx context.Context, principal domainidentity.Principal, req domainwork.SeatSettingsUpdateRequest) (domainwork.SeatSettings, error) {
	if err := s.authorizeAdminRead(ctx, principal); err != nil {
		return domainwork.SeatSettings{}, err
	}
	current, err := s.repo.GetSeatSettings(ctx)
	if err != nil {
		return domainwork.SeatSettings{}, err
	}
	if req.EnforceSeatCheck != nil {
		current.EnforceSeatCheck = *req.EnforceSeatCheck
	}
	if req.SeatLimit != nil {
		if *req.SeatLimit < 0 {
			return domainwork.SeatSettings{}, fmt.Errorf("%w: seatLimit must be >= 0", apperrors.ErrInvalidArgument)
		}
		current.SeatLimit = *req.SeatLimit
	}
	if req.AutoProvisionSSO != nil {
		current.AutoProvisionSSO = *req.AutoProvisionSSO
	}
	current.UpdatedBy = principal.UserID
	current.UpdatedAt = s.now()
	saved, err := s.repo.UpsertSeatSettings(ctx, current)
	if err != nil {
		return domainwork.SeatSettings{}, err
	}
	s.recordAudit(ctx, principal, "seat.settings.update", "default", map[string]any{
		"enforceSeatCheck": saved.EnforceSeatCheck,
		"seatLimit":        saved.SeatLimit,
	})
	return saved, nil
}

func (s *Service) ListAdminInvites(ctx context.Context, principal domainidentity.Principal) ([]domainwork.Invite, error) {
	if err := s.authorizeAdminRead(ctx, principal); err != nil {
		return nil, err
	}
	items, err := s.repo.ListInvites(ctx)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []domainwork.Invite{}
	}
	return items, nil
}

func (s *Service) CreateAdminInvite(ctx context.Context, principal domainidentity.Principal, req domainwork.InviteCreateRequest) (domainwork.Invite, error) {
	if err := s.authorizeAdminRead(ctx, principal); err != nil {
		return domainwork.Invite{}, err
	}
	orgID := strings.TrimSpace(req.OrgID)
	if orgID == "" {
		orgID = "default"
	}
	role := strings.TrimSpace(req.Role)
	if role == "" {
		role = domainwork.SeatRoleMember
	}
	if role != domainwork.SeatRoleMember && role != domainwork.SeatRoleAdmin {
		return domainwork.Invite{}, fmt.Errorf("%w: role must be member or admin", apperrors.ErrInvalidArgument)
	}
	maxUses := req.MaxUses
	if maxUses <= 0 {
		maxUses = 1
	}
	if maxUses > 10000 {
		return domainwork.Invite{}, fmt.Errorf("%w: maxUses must be <= 10000", apperrors.ErrInvalidArgument)
	}
	days := req.ExpiresInDays
	if days <= 0 {
		days = 7
	}
	if days > 365 {
		return domainwork.Invite{}, fmt.Errorf("%w: expiresInDays must be <= 365", apperrors.ErrInvalidArgument)
	}
	code, err := generateInviteCode()
	if err != nil {
		return domainwork.Invite{}, err
	}
	now := s.now()
	inv, err := s.repo.CreateInvite(ctx, domainwork.Invite{
		ID:        uuid.NewString(),
		Code:      code,
		OrgID:     orgID,
		Role:      role,
		Note:      strings.TrimSpace(req.Note),
		MaxUses:   maxUses,
		UsedCount: 0,
		Status:    domainwork.InviteStatusActive,
		DeepLink:  "sohawork://invite?code=" + code,
		ExpiresAt: now.Add(time.Duration(days) * 24 * time.Hour),
		CreatedBy: principal.UserID,
		CreatedAt: now,
		UpdatedAt: now,
	})
	if err != nil {
		return domainwork.Invite{}, err
	}
	s.recordAudit(ctx, principal, "invite.create", inv.ID, map[string]any{"code": inv.Code, "orgId": inv.OrgID, "maxUses": inv.MaxUses})
	return inv, nil
}

func (s *Service) RevokeAdminInvite(ctx context.Context, principal domainidentity.Principal, inviteID string) (domainwork.Invite, error) {
	if err := s.authorizeAdminRead(ctx, principal); err != nil {
		return domainwork.Invite{}, err
	}
	inv, found, err := s.repo.RevokeInvite(ctx, strings.TrimSpace(inviteID), s.now())
	if err != nil {
		return domainwork.Invite{}, err
	}
	if !found {
		return domainwork.Invite{}, apperrors.ErrNotFound
	}
	s.recordAudit(ctx, principal, "invite.revoke", inv.ID, map[string]any{"code": inv.Code})
	return inv, nil
}
