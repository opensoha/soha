package networkaccess_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	app "github.com/opensoha/soha/internal/application/networkaccess"
	identity "github.com/opensoha/soha/internal/domain/identity"
	domain "github.com/opensoha/soha/internal/domain/networkaccess"
	dbstore "github.com/opensoha/soha/internal/infrastructure/db"
	"github.com/opensoha/soha/internal/platform/apperrors"
	repository "github.com/opensoha/soha/internal/repository/networkaccess"
)

func TestEndpointOnboardingHandoffWithPostgres(t *testing.T) {
	scenario := newOnboardingHandoffScenario(t)
	t.Run("owner releases an old session and proof transfers once", func(t *testing.T) {
		prepareOnboardingHandoff(t, scenario)
		assertOnboardingHandoffRejectsUnboundProofs(t, scenario)
		assertOnboardingHandoffCompetingEnrollment(t, scenario)
		assertOnboardingHandoffTransfersOnce(t, scenario)
	})
	t.Run("administrative release preserves block and fresh approval", func(t *testing.T) {
		assertAdministrativeOnboardingHandoff(t, scenario)
	})
}

type onboardingHandoffScenario struct {
	ctx                                          context.Context
	store                                        *dbstore.Store
	repo                                         *repository.Repository
	svc                                          *app.EndpointOnboardingService
	base                                         *app.Service
	admin, owner, recipient, third               identity.Principal
	ownerSession, recipientSession, thirdSession identity.AccessContext
	input                                        domain.EndpointOnboardingInput
	prior                                        domain.EndpointOnboardingRequest
	name                                         domain.DeviceRegistrationInput
}

func newOnboardingHandoffScenario(t *testing.T) *onboardingHandoffScenario {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	t.Cleanup(cancel)
	store := endpointOnboardingDatabase(ctx, t)
	repo := repository.New(store.DB())
	svc, base := newOnboardingTestService(t, repo)
	admin := identity.Principal{UserID: seedOnboardingAccount(ctx, t, store), Roles: []string{"endpoint-operator"}}
	owner := identity.Principal{UserID: seedOnboardingAccount(ctx, t, store)}
	recipient := identity.Principal{UserID: seedOnboardingAccount(ctx, t, store)}
	third := identity.Principal{UserID: seedOnboardingAccount(ctx, t, store)}
	ownerSession := seedOnboardingSession(ctx, t, store, owner.UserID)
	recipientSession := seedOnboardingSession(ctx, t, store, recipient.UserID)
	thirdSession := seedOnboardingSession(ctx, t, store, third.UserID)
	return &onboardingHandoffScenario{
		ctx: ctx, store: store, repo: repo, svc: svc, base: base,
		admin: admin, owner: owner, recipient: recipient, third: third,
		ownerSession: ownerSession, recipientSession: recipientSession, thirdSession: thirdSession,
	}
}

func prepareOnboardingHandoff(t *testing.T, s *onboardingHandoffScenario) {
	t.Helper()
	s.input = seedOnboardingDevice(s.ctx, t, s.store, s.owner.UserID)
	s.input.Challenge = uuid.NewString()
	if err := s.store.Exec(s.ctx, `UPDATE network_access_devices SET status = 'active', posture_status = 'compliant' WHERE id = $1`, s.input.DeviceID); err != nil {
		t.Fatal(err)
	}
	oldSession := seedOnboardingSession(s.ctx, t, s.store, s.owner.UserID)
	policy, err := s.svc.Policy(s.ctx, s.admin)
	if err != nil {
		t.Fatal(err)
	}
	policy.Mode = domain.OnboardingApprovalRequired
	if _, err := s.svc.PutPolicy(s.ctx, s.admin, policy); err != nil {
		t.Fatal(err)
	}
	s.prior = requestOnboarding(s.ctx, t, s.svc, s.owner, oldSession, s.input, domain.OnboardingPending)
	s.name = domain.DeviceRegistrationInput{Name: "Desktop", Platform: "windows"}
	if _, err := s.base.RegisterDevice(s.ctx, s.recipient, s.input.DeviceID, s.name); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("ordinary registration transferred ownership: %v", err)
	}
	if err := s.svc.Handoff(s.ctx, s.recipient, s.recipientSession, s.input.ServerOrigin, s.prior.ID, s.input.DeviceID, s.input.Challenge); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("live request transferred: %v", err)
	}
	if err := s.store.Exec(s.ctx, `UPDATE sessions SET status = 'revoked' WHERE id = $1`, oldSession.SessionID); err != nil {
		t.Fatal(err)
	}
}

func assertOnboardingHandoffRejectsUnboundProofs(t *testing.T, s *onboardingHandoffScenario) {
	t.Helper()
	if item, err := s.svc.OwnRequest(s.ctx, s.owner, s.ownerSession, s.prior.ID); err != nil || item.Status != domain.OnboardingPending {
		t.Fatalf("owner in a new session could not read the prior pending attempt: %v, %v", item, err)
	}
	if item, err := s.svc.Change(s.ctx, s.owner, s.ownerSession, s.prior.ID, "remove"); err != nil || item.Status != domain.OnboardingRemoved {
		t.Fatalf("owner in a new session could not release the prior pending attempt: %v, %v", item, err)
	}
	for _, test := range []struct{ name, origin, request, device, challenge string }{
		{"wrong origin", "https://other.example.test", s.prior.ID, s.input.DeviceID, s.input.Challenge},
		{"wrong device", s.input.ServerOrigin, s.prior.ID, "another-device", s.input.Challenge},
		{"wrong request", s.input.ServerOrigin, uuid.NewString(), s.input.DeviceID, s.input.Challenge},
		{"wrong challenge", s.input.ServerOrigin, s.prior.ID, s.input.DeviceID, uuid.NewString()},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := s.svc.Handoff(s.ctx, s.recipient, s.recipientSession, test.origin, test.request, test.device, test.challenge); !errors.Is(err, apperrors.ErrAccessDenied) {
				t.Fatalf("unbound challenge accepted: %v", err)
			}
		})
	}
	if err := s.svc.Handoff(s.ctx, s.owner, s.ownerSession, s.input.ServerOrigin, s.prior.ID, s.input.DeviceID, s.input.Challenge); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("handoff to same account was accepted: %v", err)
	}
}

func assertOnboardingHandoffCompetingEnrollment(t *testing.T, s *onboardingHandoffScenario) {
	t.Helper()
	competingEnrollment := uuid.NewString()
	if err := s.store.Exec(s.ctx, `INSERT INTO network_runtime_enrollments (id, challenge_id, challenge_hash, runtime_id, runtime_kind, device_id, subject_id, expires_at, created_by)
		VALUES ($1, $1, $2, $1, 'endpoint', $3, $4, $5, $4)`, competingEnrollment, "sha256:"+strings.Repeat("a", 64), s.input.DeviceID, s.owner.UserID, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := s.svc.Handoff(s.ctx, s.recipient, s.recipientSession, s.input.ServerOrigin, s.prior.ID, s.input.DeviceID, s.input.Challenge); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("device with a competing runtime enrollment transferred: %v", err)
	}
	if err := s.store.Exec(s.ctx, `UPDATE network_runtime_enrollments SET status = 'revoked', revoked_at = now() WHERE id = $1`, competingEnrollment); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.svc.Handoff(s.ctx, s.recipient, s.recipientSession, s.input.ServerOrigin, s.prior.ID, s.input.DeviceID, s.input.Challenge); err != nil {
			t.Fatalf("released device could not hand off or retry: %v", err)
		}
	}
}

func assertOnboardingHandoffTransfersOnce(t *testing.T, s *onboardingHandoffScenario) {
	t.Helper()
	if item, err := s.base.RegisterDevice(s.ctx, s.recipient, s.input.DeviceID, s.name); err != nil || item.Status != domain.DeviceStatusPending || item.PostureStatus != domain.PostureUnknown {
		t.Fatalf("recipient could not register independently of the prior admission and posture: %v, %v", item, err)
	}
	if _, err := s.base.RegisterDevice(s.ctx, s.owner, s.input.DeviceID, s.name); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("old owner could register after transfer: %v", err)
	}
	if _, err := s.svc.OwnRequest(s.ctx, s.recipient, s.recipientSession, s.prior.ID); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("transfer changed old onboarding ownership: %v", err)
	}
	fresh := s.input
	fresh.Challenge, fresh.IdempotencyKey = uuid.NewString(), uuid.NewString()
	next := requestOnboarding(s.ctx, t, s.svc, s.recipient, s.recipientSession, fresh, domain.OnboardingPending)
	if s.prior.RuntimeID == next.RuntimeID {
		t.Fatal("new owner reused the old runtime")
	}
	if _, err := s.repo.UpdateDevice(s.ctx, s.input.DeviceID, s.owner.UserID, domain.DeviceInput{Name: "Stale registry update", Status: domain.DeviceStatusRevoked}, time.Now()); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("old owner's registry update was not fenced after handoff: %v", err)
	}
	if item, err := s.svc.OwnRequest(s.ctx, s.recipient, s.recipientSession, next.ID); err != nil || item.Status != domain.OnboardingPending {
		t.Fatalf("stale registry update affected the recipient's enrollment: %v, %v", item, err)
	}
	if item, err := s.repo.UpdateDevice(s.ctx, s.input.DeviceID, s.recipient.UserID, domain.DeviceInput{Name: "Transferred desktop", Status: domain.DeviceStatusPending}, time.Now()); err != nil || item.OwnerUserID != s.recipient.UserID {
		t.Fatalf("current owner's registry update failed after handoff: %v", err)
	}
	if _, err := s.svc.Change(s.ctx, s.recipient, s.recipientSession, next.ID, "remove"); err != nil {
		t.Fatal(err)
	}
	if err := s.svc.Handoff(s.ctx, s.owner, s.ownerSession, fresh.ServerOrigin, next.ID, fresh.DeviceID, fresh.Challenge); err != nil {
		t.Fatalf("fresh proof could not transfer device back: %v", err)
	}
	if err := s.svc.Handoff(s.ctx, s.third, s.thirdSession, s.input.ServerOrigin, s.prior.ID, s.input.DeviceID, s.input.Challenge); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("spent proof transferred after the original owner returned: %v", err)
	}
}

func assertAdministrativeOnboardingHandoff(t *testing.T, s *onboardingHandoffScenario) {
	t.Helper()
	policy, err := s.svc.Policy(s.ctx, s.admin)
	if err != nil {
		t.Fatal(err)
	}
	policy.Mode = domain.OnboardingAutomatic
	if _, err := s.svc.PutPolicy(s.ctx, s.admin, policy); err != nil {
		t.Fatal(err)
	}
	input := seedOnboardingDevice(s.ctx, t, s.store, s.owner.UserID)
	input.Challenge = uuid.NewString()
	prior := requestOnboarding(s.ctx, t, s.svc, s.owner, s.ownerSession, input, domain.OnboardingApproved)
	if _, err := s.svc.Change(s.ctx, s.admin, identity.AccessContext{}, prior.ID, "revoke"); err != nil {
		t.Fatal(err)
	}
	if err := s.svc.Handoff(s.ctx, s.recipient, s.recipientSession, input.ServerOrigin, prior.ID, input.DeviceID, input.Challenge); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("admin blocked proof transferred: %v", err)
	}
	if _, err := s.svc.Change(s.ctx, s.admin, identity.AccessContext{}, prior.ID, "unblock"); err != nil {
		t.Fatal(err)
	}
	if err := s.store.Exec(s.ctx, `UPDATE network_access_devices SET status = 'revoked' WHERE id = $1`, input.DeviceID); err != nil {
		t.Fatal(err)
	}
	if err := s.svc.Handoff(s.ctx, s.recipient, s.recipientSession, input.ServerOrigin, prior.ID, input.DeviceID, input.Challenge); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("independently revoked registry was transferred: %v", err)
	}
	if err := s.store.Exec(s.ctx, `UPDATE network_access_devices SET status = 'pending' WHERE id = $1`, input.DeviceID); err != nil {
		t.Fatal(err)
	}
	if err := s.svc.Handoff(s.ctx, s.recipient, s.recipientSession, input.ServerOrigin, prior.ID, input.DeviceID, input.Challenge); err != nil {
		t.Fatalf("administrator released registry could not hand off: %v", err)
	}
	if _, err := s.svc.Change(s.ctx, s.admin, identity.AccessContext{}, prior.ID, "revoke"); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("historical administrative request could block the recipient: %v", err)
	}
	input.Challenge, input.IdempotencyKey = uuid.NewString(), uuid.NewString()
	requestOnboarding(s.ctx, t, s.svc, s.recipient, s.recipientSession, input, domain.OnboardingPending)
}
