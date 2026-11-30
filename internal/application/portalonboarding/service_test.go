package portalonboarding

import (
	"context"
	"errors"
	"testing"
	"time"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domain "github.com/opensoha/soha/internal/domain/portalonboarding"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type stubRolePermissions struct {
	matrix map[string][]string
}

func (s stubRolePermissions) ListRolePermissions(context.Context) (map[string][]string, error) {
	return s.matrix, nil
}

type stubRepository struct {
	progress domain.Progress
	getErr   error
	saved    []domain.Progress
}

func (s *stubRepository) Get(context.Context, string) (domain.Progress, error) {
	return s.progress, s.getErr
}

func (s *stubRepository) Save(_ context.Context, progress domain.Progress) error {
	s.saved = append(s.saved, progress)
	s.progress = progress
	return nil
}

type stubSignals struct {
	mfa       bool
	device    bool
	appLaunch bool
	heya      bool
	hosting   bool
}

func (s stubSignals) HasMFAEnabled(context.Context, domainidentity.Principal) bool { return s.mfa }
func (s stubSignals) HasEnrolledDevice(context.Context, domainidentity.Principal) bool {
	return s.device
}
func (s stubSignals) HasRecentAppLaunch(context.Context, domainidentity.Principal) bool {
	return s.appLaunch
}
func (s stubSignals) HasHeyaActivity(context.Context, domainidentity.Principal) bool { return s.heya }
func (s stubSignals) HasHostedAppActivity(context.Context, domainidentity.Principal) bool {
	return s.hosting
}

func testPrincipal() domainidentity.Principal {
	return domainidentity.Principal{UserID: "user-1", UserName: "Ada", Roles: []string{"member"}}
}

func testPermissions() *appaccess.PermissionResolver {
	return appaccess.NewPermissionResolver(stubRolePermissions{matrix: map[string][]string{
		"member": {appaccess.PermIdentityPortalView},
	}})
}

func TestChecklistRequiresPortalViewPermission(t *testing.T) {
	service := New(&stubRepository{}, appaccess.NewPermissionResolver(stubRolePermissions{matrix: map[string][]string{
		"guest": {"observe.view"},
	}}), nil)
	principal := testPrincipal()
	principal.Roles = []string{"guest"}
	_, err := service.Checklist(context.Background(), principal)
	if !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("Checklist error = %v, want access denied", err)
	}
}

func TestChecklistMergesSystemSignalsAndManualMarks(t *testing.T) {
	manualAt := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	repo := &stubRepository{progress: domain.Progress{
		UserID:         "user-1",
		CompletedSteps: map[domain.StepKey]time.Time{domain.StepDesktopClient: manualAt},
		UpdatedAt:      manualAt,
	}}
	service := New(repo, testPermissions(), stubSignals{mfa: true, heya: true})

	checklist, err := service.Checklist(context.Background(), testPrincipal())
	if err != nil {
		t.Fatalf("Checklist returned error: %v", err)
	}
	if checklist.TotalCount != 5 || checklist.CompletedCount != 3 || checklist.AllCompleted {
		t.Fatalf("unexpected progress: %#v", checklist)
	}
	byKey := map[domain.StepKey]domain.Step{}
	for i, step := range checklist.Steps {
		byKey[step.Key] = step
		if step.Key != domain.CanonicalStepDefinitions()[i].Key {
			t.Fatalf("step order changed at %d: %q", i, step.Key)
		}
	}
	if byKey[domain.StepAccountMFA].VerificationSource != domain.VerificationSystem {
		t.Fatalf("MFA source = %q, want system", byKey[domain.StepAccountMFA].VerificationSource)
	}
	if byKey[domain.StepDesktopClient].VerificationSource != domain.VerificationManual || byKey[domain.StepDesktopClient].CompletedAt == nil {
		t.Fatalf("desktop client = %#v, want manual completion", byKey[domain.StepDesktopClient])
	}
}

func TestUpdateStateRejectsManualMFAWithoutSignal(t *testing.T) {
	repo := &stubRepository{getErr: domain.ErrNotFound}
	service := New(repo, testPermissions(), stubSignals{mfa: false})

	_, err := service.UpdateState(context.Background(), testPrincipal(), domain.StateInput{
		MarkStepCompleted: domain.StepAccountMFA,
	})
	if !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("UpdateState error = %v, want invalid argument", err)
	}
	if len(repo.saved) != 0 {
		t.Fatalf("saved %d times, want 0", len(repo.saved))
	}
}

func TestChecklistIgnoresStoredManualMFAWithoutSignal(t *testing.T) {
	manualAt := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	repo := &stubRepository{progress: domain.Progress{
		UserID:         "user-1",
		CompletedSteps: map[domain.StepKey]time.Time{domain.StepAccountMFA: manualAt},
		UpdatedAt:      manualAt,
	}}
	service := New(repo, testPermissions(), stubSignals{mfa: false})

	checklist, err := service.Checklist(context.Background(), testPrincipal())
	if err != nil {
		t.Fatalf("Checklist returned error: %v", err)
	}
	if checklist.CompletedCount != 0 {
		t.Fatalf("completed count = %d, want 0", checklist.CompletedCount)
	}
	if checklist.Steps[0].Completed {
		t.Fatal("manual MFA state must not complete a system-only step")
	}
}

func TestUpdateStateManualMarkDismissResetAndMFA(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	repo := &stubRepository{progress: domain.Progress{
		UserID:         "user-1",
		Dismissed:      true,
		CompletedSteps: map[domain.StepKey]time.Time{},
		UpdatedAt:      now.Add(-time.Hour),
	}}
	service := New(repo, testPermissions(), stubSignals{mfa: true})
	service.now = func() time.Time { return now }

	checklist, err := service.UpdateState(context.Background(), testPrincipal(), domain.StateInput{
		MarkStepCompleted: domain.StepMeetHeya,
		ResetDismissed:    true,
		Dismissed:         true,
	})
	if err != nil {
		t.Fatalf("UpdateState returned error: %v", err)
	}
	if checklist.Dismissed {
		t.Fatal("ResetDismissed should clear the dismissed flag")
	}
	if len(repo.saved) != 1 {
		t.Fatalf("saved %d times, want 1", len(repo.saved))
	}
	if got := repo.saved[0].CompletedSteps[domain.StepMeetHeya]; !got.Equal(now) {
		t.Fatalf("meet_heya completedAt = %s, want %s", got, now)
	}
	if _, ok := repo.saved[0].CompletedSteps[domain.StepAccountMFA]; ok {
		t.Fatal("MFA should be verified through the system signal, not a manual mark")
	}
}

func TestUpdateStateDismissAndAllCompleted(t *testing.T) {
	repo := &stubRepository{
		getErr: domain.ErrNotFound,
	}
	service := New(repo, testPermissions(), stubSignals{
		mfa: true, device: true, appLaunch: true, heya: true, hosting: true,
	})
	checklist, err := service.UpdateState(context.Background(), testPrincipal(), domain.StateInput{Dismissed: true})
	if err != nil {
		t.Fatalf("UpdateState returned error: %v", err)
	}
	if !checklist.Dismissed || !checklist.AllCompleted || checklist.CompletedCount != 5 {
		t.Fatalf("unexpected checklist: %#v", checklist)
	}
}
