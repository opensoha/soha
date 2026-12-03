package networkaccess_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	identity "github.com/opensoha/soha/internal/domain/identity"
	domain "github.com/opensoha/soha/internal/domain/networkaccess"
	"github.com/opensoha/soha/internal/platform/apperrors"
	repository "github.com/opensoha/soha/internal/repository/networkaccess"
)

func TestEndpointOnboardingHandoffWithPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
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

	t.Run("owner releases an old session and proof transfers once", func(t *testing.T) {
		input := seedOnboardingDevice(ctx, t, store, owner.UserID)
		input.Challenge = uuid.NewString()
		if err := store.Exec(ctx, `UPDATE network_access_devices SET status = 'active', posture_status = 'compliant' WHERE id = $1`, input.DeviceID); err != nil {
			t.Fatal(err)
		}
		oldSession := seedOnboardingSession(ctx, t, store, owner.UserID)
		policy, err := svc.Policy(ctx, admin)
		if err != nil {
			t.Fatal(err)
		}
		policy.Mode = domain.OnboardingApprovalRequired
		if _, err := svc.PutPolicy(ctx, admin, policy); err != nil {
			t.Fatal(err)
		}
		prior := requestOnboarding(ctx, t, svc, owner, oldSession, input, domain.OnboardingPending)
		name := domain.DeviceRegistrationInput{Name: "Desktop", Platform: "windows"}
		if _, err := base.RegisterDevice(ctx, recipient, input.DeviceID, name); !errors.Is(err, apperrors.ErrConflict) {
			t.Fatalf("ordinary registration transferred ownership: %v", err)
		}
		if err := svc.Handoff(ctx, recipient, recipientSession, input.ServerOrigin, prior.ID, input.DeviceID, input.Challenge); !errors.Is(err, apperrors.ErrConflict) {
			t.Fatalf("live request transferred: %v", err)
		}
		if err := store.Exec(ctx, `UPDATE sessions SET status = 'revoked' WHERE id = $1`, oldSession.SessionID); err != nil {
			t.Fatal(err)
		}
		if item, err := svc.OwnRequest(ctx, owner, ownerSession, prior.ID); err != nil || item.Status != domain.OnboardingPending {
			t.Fatalf("owner in a new session could not read the prior pending attempt: %v, %v", item, err)
		}
		if item, err := svc.Change(ctx, owner, ownerSession, prior.ID, "remove"); err != nil || item.Status != domain.OnboardingRemoved {
			t.Fatalf("owner in a new session could not release the prior pending attempt: %v, %v", item, err)
		}
		for _, test := range []struct{ name, origin, request, device, challenge string }{
			{"wrong origin", "https://other.example.test", prior.ID, input.DeviceID, input.Challenge},
			{"wrong device", input.ServerOrigin, prior.ID, "another-device", input.Challenge},
			{"wrong request", input.ServerOrigin, uuid.NewString(), input.DeviceID, input.Challenge},
			{"wrong challenge", input.ServerOrigin, prior.ID, input.DeviceID, uuid.NewString()},
		} {
			t.Run(test.name, func(t *testing.T) {
				if err := svc.Handoff(ctx, recipient, recipientSession, test.origin, test.request, test.device, test.challenge); !errors.Is(err, apperrors.ErrAccessDenied) {
					t.Fatalf("unbound challenge accepted: %v", err)
				}
			})
		}
		if err := svc.Handoff(ctx, owner, ownerSession, input.ServerOrigin, prior.ID, input.DeviceID, input.Challenge); !errors.Is(err, apperrors.ErrAccessDenied) {
			t.Fatalf("handoff to same account was accepted: %v", err)
		}
		competingEnrollment := uuid.NewString()
		if err := store.Exec(ctx, `INSERT INTO network_runtime_enrollments (id, challenge_id, challenge_hash, runtime_id, runtime_kind, device_id, subject_id, expires_at, created_by)
			VALUES ($1, $1, $2, $1, 'endpoint', $3, $4, $5, $4)`, competingEnrollment, "sha256:"+strings.Repeat("a", 64), input.DeviceID, owner.UserID, time.Now().Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		if err := svc.Handoff(ctx, recipient, recipientSession, input.ServerOrigin, prior.ID, input.DeviceID, input.Challenge); !errors.Is(err, apperrors.ErrConflict) {
			t.Fatalf("device with a competing runtime enrollment transferred: %v", err)
		}
		if err := store.Exec(ctx, `UPDATE network_runtime_enrollments SET status = 'revoked', revoked_at = now() WHERE id = $1`, competingEnrollment); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := svc.Handoff(ctx, recipient, recipientSession, input.ServerOrigin, prior.ID, input.DeviceID, input.Challenge); err != nil {
				t.Fatalf("released device could not hand off or retry: %v", err)
			}
		}
		if item, err := base.RegisterDevice(ctx, recipient, input.DeviceID, name); err != nil || item.Status != domain.DeviceStatusPending || item.PostureStatus != domain.PostureUnknown {
			t.Fatalf("recipient could not register independently of the prior admission and posture: %v, %v", item, err)
		}
		if _, err := base.RegisterDevice(ctx, owner, input.DeviceID, name); !errors.Is(err, apperrors.ErrConflict) {
			t.Fatalf("old owner could register after transfer: %v", err)
		}
		if _, err := svc.OwnRequest(ctx, recipient, recipientSession, prior.ID); !errors.Is(err, apperrors.ErrNotFound) {
			t.Fatalf("transfer changed old onboarding ownership: %v", err)
		}
		fresh := input
		fresh.Challenge, fresh.IdempotencyKey = uuid.NewString(), uuid.NewString()
		next := requestOnboarding(ctx, t, svc, recipient, recipientSession, fresh, domain.OnboardingPending)
		if prior.RuntimeID == next.RuntimeID {
			t.Fatal("new owner reused the old runtime")
		}
		if _, err := repo.UpdateDevice(ctx, input.DeviceID, owner.UserID, domain.DeviceInput{Name: "Stale registry update", Status: domain.DeviceStatusRevoked}, time.Now()); !errors.Is(err, apperrors.ErrNotFound) {
			t.Fatalf("old owner's registry update was not fenced after handoff: %v", err)
		}
		if item, err := svc.OwnRequest(ctx, recipient, recipientSession, next.ID); err != nil || item.Status != domain.OnboardingPending {
			t.Fatalf("stale registry update affected the recipient's enrollment: %v, %v", item, err)
		}
		if item, err := repo.UpdateDevice(ctx, input.DeviceID, recipient.UserID, domain.DeviceInput{Name: "Transferred desktop", Status: domain.DeviceStatusPending}, time.Now()); err != nil || item.OwnerUserID != recipient.UserID {
			t.Fatalf("current owner's registry update failed after handoff: %v", err)
		}
		if _, err := svc.Change(ctx, recipient, recipientSession, next.ID, "remove"); err != nil {
			t.Fatal(err)
		}
		if err := svc.Handoff(ctx, owner, ownerSession, fresh.ServerOrigin, next.ID, fresh.DeviceID, fresh.Challenge); err != nil {
			t.Fatalf("fresh proof could not transfer device back: %v", err)
		}
		if err := svc.Handoff(ctx, third, thirdSession, input.ServerOrigin, prior.ID, input.DeviceID, input.Challenge); !errors.Is(err, apperrors.ErrConflict) {
			t.Fatalf("spent proof transferred after the original owner returned: %v", err)
		}
	})

	t.Run("administrative release preserves block and fresh approval", func(t *testing.T) {
		policy, err := svc.Policy(ctx, admin)
		if err != nil {
			t.Fatal(err)
		}
		policy.Mode = domain.OnboardingAutomatic
		if _, err := svc.PutPolicy(ctx, admin, policy); err != nil {
			t.Fatal(err)
		}
		input := seedOnboardingDevice(ctx, t, store, owner.UserID)
		input.Challenge = uuid.NewString()
		prior := requestOnboarding(ctx, t, svc, owner, ownerSession, input, domain.OnboardingApproved)
		if _, err := svc.Change(ctx, admin, identity.AccessContext{}, prior.ID, "revoke"); err != nil {
			t.Fatal(err)
		}
		if err := svc.Handoff(ctx, recipient, recipientSession, input.ServerOrigin, prior.ID, input.DeviceID, input.Challenge); !errors.Is(err, apperrors.ErrConflict) {
			t.Fatalf("admin blocked proof transferred: %v", err)
		}
		if _, err := svc.Change(ctx, admin, identity.AccessContext{}, prior.ID, "unblock"); err != nil {
			t.Fatal(err)
		}
		if err := store.Exec(ctx, `UPDATE network_access_devices SET status = 'revoked' WHERE id = $1`, input.DeviceID); err != nil {
			t.Fatal(err)
		}
		if err := svc.Handoff(ctx, recipient, recipientSession, input.ServerOrigin, prior.ID, input.DeviceID, input.Challenge); !errors.Is(err, apperrors.ErrConflict) {
			t.Fatalf("independently revoked registry was transferred: %v", err)
		}
		if err := store.Exec(ctx, `UPDATE network_access_devices SET status = 'pending' WHERE id = $1`, input.DeviceID); err != nil {
			t.Fatal(err)
		}
		if err := svc.Handoff(ctx, recipient, recipientSession, input.ServerOrigin, prior.ID, input.DeviceID, input.Challenge); err != nil {
			t.Fatalf("administrator released registry could not hand off: %v", err)
		}
		if _, err := svc.Change(ctx, admin, identity.AccessContext{}, prior.ID, "revoke"); !errors.Is(err, apperrors.ErrConflict) {
			t.Fatalf("historical administrative request could block the recipient: %v", err)
		}
		input.Challenge, input.IdempotencyKey = uuid.NewString(), uuid.NewString()
		requestOnboarding(ctx, t, svc, recipient, recipientSession, input, domain.OnboardingPending)
	})
}
