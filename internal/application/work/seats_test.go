package work

import (
	"context"
	"errors"
	"testing"
	"time"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainwork "github.com/opensoha/soha/internal/domain/work"
	"github.com/opensoha/soha/internal/platform/apperrors"
	workrepo "github.com/opensoha/soha/internal/repository/work"
)

func newSeatTestService(t *testing.T) *Service {
	t.Helper()
	repo := workrepo.NewMemoryRepository()
	resolver := appaccess.NewPermissionResolver(testRolePermissions{
		"member":    {appaccess.PermObserveAIChatUse},
		"developer": {appaccess.PermObserveAIChatUse, appaccess.PermAIGatewayView},
		"admin": {
			appaccess.PermObserveAIChatUse,
			appaccess.PermAIOperationsView,
			appaccess.ManagedActionPermission(appaccess.PermAIGatewayPoliciesManage, "create"),
			appaccess.ManagedActionPermission(appaccess.PermAIGatewayPoliciesManage, "update"),
			appaccess.ManagedActionPermission(appaccess.PermAIGatewayPoliciesManage, "delete"),
		},
	})
	svc, err := New(repo, resolver, nil, Options{MinClientVersion: "2.2.2", PolicyVersion: "seat-test"})
	if err != nil {
		t.Fatalf("new work service: %v", err)
	}
	return svc
}

func adminPrincipal() domainidentity.Principal {
	return domainidentity.Principal{
		UserID:   "admin-1",
		UserName: "ops-admin",
		Email:    "admin@example.com",
		Roles:    []string{"admin"},
		PermissionKeys: []string{
			appaccess.PermObserveAIChatUse,
			appaccess.PermAIOperationsView,
			appaccess.ManagedActionPermission(appaccess.PermAIGatewayPoliciesManage, "create"),
			appaccess.ManagedActionPermission(appaccess.PermAIGatewayPoliciesManage, "update"),
			appaccess.ManagedActionPermission(appaccess.PermAIGatewayPoliciesManage, "delete"),
		},
	}
}

func memberPrincipal(id string) domainidentity.Principal {
	return domainidentity.Principal{
		UserID:         id,
		UserName:       id,
		Email:          id + "@example.com",
		Roles:          []string{"member"},
		PermissionKeys: []string{appaccess.PermObserveAIChatUse},
	}
}

func TestWorkSeatsDefaultDisabledEnforcement(t *testing.T) {
	svc := newSeatTestService(t)
	ctx := context.Background()
	member := memberPrincipal("u-1")

	status, err := svc.GetMySeatStatus(ctx, member)
	if err != nil {
		t.Fatalf("GetMySeatStatus: %v", err)
	}
	if !status.HasSeat || status.Enforced || status.Status != domainwork.SeatStatusActive {
		t.Fatalf("expected active non-enforced seat by default, got %+v", status)
	}
	if _, _, err := svc.RegisterDevice(ctx, member, domainwork.DeviceRegisterRequest{
		DeviceID: "d1", Hostname: "mac", OS: "darwin", Arch: "arm64", AppVersion: "2.2.2",
	}); err != nil {
		t.Fatalf("expected RegisterDevice allowed when enforcement disabled, got %v", err)
	}
}

func TestWorkSeatsEnforcementAdminBypassAndExpiry(t *testing.T) {
	svc := newSeatTestService(t)
	ctx := context.Background()
	admin := adminPrincipal()
	member := memberPrincipal("u-2")

	enforce := true
	limit := 2
	if _, err := svc.UpdateSeatSettings(ctx, admin, domainwork.SeatSettingsUpdateRequest{
		EnforceSeatCheck: &enforce,
		SeatLimit:        &limit,
	}); err != nil {
		t.Fatalf("UpdateSeatSettings: %v", err)
	}

	// Admin always bypasses seat check.
	adminStatus, err := svc.GetMySeatStatus(ctx, admin)
	if err != nil || !adminStatus.HasSeat || !adminStatus.Enforced {
		t.Fatalf("expected admin bypass, got %+v err=%v", adminStatus, err)
	}

	// Unassigned member blocked on RegisterDevice and IngestOutbox, policy exposes seatStatus.
	pol, err := svc.GetPolicy(ctx, member, "d2", "2.2.2")
	if err != nil {
		t.Fatalf("GetPolicy: %v", err)
	}
	if !pol.SeatEnforced || pol.SeatStatus != domainwork.SeatStatusUnassigned {
		t.Fatalf("expected policy seatEnforced=true unassigned, got %+v", pol)
	}
	if _, _, err := svc.RegisterDevice(ctx, member, domainwork.DeviceRegisterRequest{
		DeviceID: "d2", Hostname: "mac", OS: "darwin", Arch: "arm64", AppVersion: "2.2.2",
	}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("expected access denied for unassigned member, got %v", err)
	}
	if _, err := svc.IngestOutbox(ctx, member, domainwork.OutboxIngestRequest{DeviceID: "d2"}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("expected access denied on outbox ingest, got %v", err)
	}

	// Grant expired seat.
	past := time.Now().UTC().Add(-time.Hour)
	if _, err := svc.UpsertAdminSeat(ctx, admin, domainwork.SeatGrantRequest{
		UserID: "u-2", OrgID: "finance", Role: "member", ExpiresAt: &past,
	}); err != nil {
		t.Fatalf("UpsertAdminSeat expired: %v", err)
	}
	expStatus, err := svc.GetMySeatStatus(ctx, member)
	if err != nil || expStatus.HasSeat || expStatus.Status != domainwork.SeatStatusExpired {
		t.Fatalf("expected expired status, got %+v err=%v", expStatus, err)
	}

	// Grant active seat, then revoke it.
	if _, err := svc.UpsertAdminSeat(ctx, admin, domainwork.SeatGrantRequest{
		UserID: "u-2", OrgID: "finance", Role: "member",
	}); err != nil {
		t.Fatalf("UpsertAdminSeat active: %v", err)
	}
	if _, _, err := svc.RegisterDevice(ctx, member, domainwork.DeviceRegisterRequest{
		DeviceID: "d2", Hostname: "mac", OS: "darwin", Arch: "arm64", AppVersion: "2.2.2",
	}); err != nil {
		t.Fatalf("expected active member allowed, got %v", err)
	}
	if _, err := svc.RevokeAdminSeat(ctx, admin, "u-2"); err != nil {
		t.Fatalf("RevokeAdminSeat: %v", err)
	}
	revStatus, err := svc.GetMySeatStatus(ctx, member)
	if err != nil || revStatus.HasSeat || revStatus.Status != domainwork.SeatStatusRevoked {
		t.Fatalf("expected revoked status, got %+v err=%v", revStatus, err)
	}
}

func TestWorkInvitesRedemptionQuotaAndRevoke(t *testing.T) {
	svc := newSeatTestService(t)
	ctx := context.Background()
	admin := adminPrincipal()
	m1 := memberPrincipal("u-m1")
	m2 := memberPrincipal("u-m2")

	enforce := true
	limit := 1
	if _, err := svc.UpdateSeatSettings(ctx, admin, domainwork.SeatSettingsUpdateRequest{
		EnforceSeatCheck: &enforce,
		SeatLimit:        &limit,
	}); err != nil {
		t.Fatalf("UpdateSeatSettings: %v", err)
	}

	inv, err := svc.CreateAdminInvite(ctx, admin, domainwork.InviteCreateRequest{
		OrgID: "sales", Role: "member", Note: "Q4 batch", MaxUses: 2, ExpiresInDays: 7,
	})
	if err != nil {
		t.Fatalf("CreateAdminInvite: %v", err)
	}
	if inv.DeepLink != "sohawork://invite?code="+inv.Code {
		t.Fatalf("unexpected deepLink: %s", inv.DeepLink)
	}

	// First member redeems successfully.
	seat, err := svc.AcceptInvite(ctx, m1, inv.Code)
	if err != nil {
		t.Fatalf("AcceptInvite m1: %v", err)
	}
	if !seat.HasSeat || seat.OrgID != "sales" || seat.Status != domainwork.SeatStatusActive {
		t.Fatalf("unexpected m1 seat: %+v", seat)
	}

	// Second member hits seatLimit = 1.
	if _, err := svc.AcceptInvite(ctx, m2, inv.Code); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("expected conflict on seatLimit=1, got %v", err)
	}

	// Raise limit and revoke invite before m2 tries again.
	newLimit := 5
	if _, err := svc.UpdateSeatSettings(ctx, admin, domainwork.SeatSettingsUpdateRequest{SeatLimit: &newLimit}); err != nil {
		t.Fatalf("UpdateSeatSettings raise limit: %v", err)
	}
	if _, err := svc.RevokeAdminInvite(ctx, admin, inv.ID); err != nil {
		t.Fatalf("RevokeAdminInvite: %v", err)
	}
	if _, err := svc.AcceptInvite(ctx, m2, inv.Code); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("expected conflict on revoked invite, got %v", err)
	}

	// Create 1-use invite and exhaust it.
	single, err := svc.CreateAdminInvite(ctx, admin, domainwork.InviteCreateRequest{
		OrgID: "legal", MaxUses: 1, ExpiresInDays: 3,
	})
	if err != nil {
		t.Fatalf("CreateAdminInvite single: %v", err)
	}
	if _, err := svc.AcceptInvite(ctx, m2, single.Code); err != nil {
		t.Fatalf("AcceptInvite m2: %v", err)
	}
	if _, err := svc.AcceptInvite(ctx, memberPrincipal("u-m3"), single.Code); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("expected conflict on exhausted invite, got %v", err)
	}
}

func TestWorkSeatsNegativeRBACRevokedSelfReinstateAndIdempotency(t *testing.T) {
	svc := newSeatTestService(t)
	ctx := context.Background()
	admin := adminPrincipal()
	dev := domainidentity.Principal{
		UserID:         "dev-readonly",
		UserName:       "dev-readonly",
		Roles:          []string{"developer"},
		PermissionKeys: []string{appaccess.PermObserveAIChatUse, appaccess.PermAIGatewayView},
	}

	enforce := true
	limit := 5
	if _, err := svc.UpdateSeatSettings(ctx, admin, domainwork.SeatSettingsUpdateRequest{
		EnforceSeatCheck: &enforce,
		SeatLimit:        &limit,
	}); err != nil {
		t.Fatalf("UpdateSeatSettings: %v", err)
	}

	checkWorkSeatAccessWithoutSeat(t, ctx, svc, dev)
	checkWorkSeatInviteRedemption(t, ctx, svc, admin, dev)
}

func checkWorkSeatAccessWithoutSeat(t *testing.T, ctx context.Context, svc *Service, dev domainidentity.Principal) {
	t.Helper()

	// Developer with ai.gateway.view must NOT bypass seat enforcement or call admin seat/invite APIs.
	devStatus, err := svc.GetMySeatStatus(ctx, dev)
	if err != nil || devStatus.HasSeat || devStatus.Status != domainwork.SeatStatusUnassigned {
		t.Fatalf("expected developer to be unassigned under seat enforcement, got %+v err=%v", devStatus, err)
	}
	if _, err := svc.ListAdminSeats(ctx, dev); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("expected developer denied ListAdminSeats, got %v", err)
	}
	if _, err := svc.UpdateSeatSettings(ctx, dev, domainwork.SeatSettingsUpdateRequest{EnforceSeatCheck: new(bool)}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("expected developer denied UpdateSeatSettings, got %v", err)
	}
	if _, err := svc.UpsertAdminSeat(ctx, dev, domainwork.SeatGrantRequest{UserID: "dev-readonly"}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("expected developer denied UpsertAdminSeat, got %v", err)
	}
	if _, err := svc.CreateAdminInvite(ctx, dev, domainwork.InviteCreateRequest{MaxUses: 10}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("expected developer denied CreateAdminInvite, got %v", err)
	}

	// Operational endpoints must be blocked when enforced without seat.
	if _, err := svc.ReconcileSync(ctx, dev, domainwork.SyncReconcileRequest{DeviceID: "d1", LastLocalSeq: 0}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("expected ReconcileSync blocked without seat, got %v", err)
	}
	if _, err := svc.ListCatalogAssets(ctx, dev, domainwork.CatalogFilter{}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("expected ListCatalogAssets blocked without seat, got %v", err)
	}
	if _, err := svc.UpsertMemory(ctx, dev, domainwork.MemoryUpsertRequest{Scope: domainwork.MemoryScopeGlobal, Title: "t", Content: "c"}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("expected UpsertMemory blocked without seat, got %v", err)
	}
	if _, err := svc.ListMaterials(ctx, dev, domainwork.MaterialFilter{}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("expected ListMaterials blocked without seat, got %v", err)
	}

}

func checkWorkSeatInviteRedemption(t *testing.T, ctx context.Context, svc *Service, admin, dev domainidentity.Principal) {
	t.Helper()

	// Create invite; redeeming twice by same active user must be idempotent without burning usedCount.
	inv, err := svc.CreateAdminInvite(ctx, admin, domainwork.InviteCreateRequest{OrgID: "eng", Role: "member", MaxUses: 1, ExpiresInDays: 7})
	if err != nil {
		t.Fatalf("CreateAdminInvite: %v", err)
	}
	if _, err := svc.AcceptInvite(ctx, dev, inv.Code); err != nil {
		t.Fatalf("first AcceptInvite: %v", err)
	}
	if _, err := svc.AcceptInvite(ctx, dev, inv.Code); err != nil {
		t.Fatalf("idempotent second AcceptInvite failed: %v", err)
	}
	invites, err := svc.ListAdminInvites(ctx, admin)
	if err != nil || len(invites) != 1 || invites[0].UsedCount != 1 {
		t.Fatalf("expected usedCount=1 after idempotent accept, got %+v err=%v", invites, err)
	}

	// Revoked user cannot self-reinstate via a fresh invite.
	if _, err := svc.RevokeAdminSeat(ctx, admin, dev.UserID); err != nil {
		t.Fatalf("RevokeAdminSeat: %v", err)
	}
	inv2, err := svc.CreateAdminInvite(ctx, admin, domainwork.InviteCreateRequest{OrgID: "eng", Role: "member", MaxUses: 5, ExpiresInDays: 7})
	if err != nil {
		t.Fatalf("CreateAdminInvite 2: %v", err)
	}
	if _, err := svc.AcceptInvite(ctx, dev, inv2.Code); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("expected revoked seat denied self-reinstate, got %v", err)
	}
	invites, err = svc.ListAdminInvites(ctx, admin)
	if err != nil {
		t.Fatalf("ListAdminInvites after rejected self-reinstate: %v", err)
	}
	for _, item := range invites {
		if item.ID == inv2.ID {
			if item.UsedCount != 0 {
				t.Fatalf("expected inv2 usedCount=0 after rejected self-reinstate, got %d", item.UsedCount)
			}
			return
		}
	}
	t.Fatal("fresh invite missing after rejected self-reinstate")
}
