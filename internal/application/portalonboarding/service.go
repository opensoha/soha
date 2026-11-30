package portalonboarding

import (
	"context"
	"errors"
	"fmt"
	"time"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domain "github.com/opensoha/soha/internal/domain/portalonboarding"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

// Repository persists onboarding progress.
type Repository interface {
	Get(context.Context, string) (domain.Progress, error)
	Save(context.Context, domain.Progress) error
}

// SignalPort exposes read-only product activity used to verify onboarding
// steps without trusting client-supplied state.
type SignalPort interface {
	HasMFAEnabled(context.Context, domainidentity.Principal) bool
	HasEnrolledDevice(context.Context, domainidentity.Principal) bool
	HasRecentAppLaunch(context.Context, domainidentity.Principal) bool
	HasHeyaActivity(context.Context, domainidentity.Principal) bool
	HasHostedAppActivity(context.Context, domainidentity.Principal) bool
}

// Service computes the onboarding checklist and applies dismissal and manual
// completion state.
type Service struct {
	repo        Repository
	permissions *appaccess.PermissionResolver
	signals     SignalPort
	now         func() time.Time
}

// New creates the onboarding application service.
func New(repo Repository, permissions *appaccess.PermissionResolver, signals SignalPort) *Service {
	return &Service{
		repo:        repo,
		permissions: permissions,
		signals:     signals,
		now:         func() time.Time { return time.Now().UTC() },
	}
}

// Checklist returns the current five-step onboarding checklist for the
// authenticated portal user.
func (s *Service) Checklist(ctx context.Context, principal domainidentity.Principal) (domain.Checklist, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermIdentityPortalView); err != nil {
		return domain.Checklist{}, err
	}
	progress, err := s.loadProgress(ctx, principal)
	if err != nil {
		return domain.Checklist{}, err
	}
	return s.buildChecklist(ctx, principal, progress), nil
}

// UpdateState applies a partial onboarding state update and returns the
// recomputed checklist.
func (s *Service) UpdateState(ctx context.Context, principal domainidentity.Principal, input domain.StateInput) (domain.Checklist, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermIdentityPortalView); err != nil {
		return domain.Checklist{}, err
	}
	if !input.MarkStepCompleted.Valid() && input.MarkStepCompleted != "" {
		return domain.Checklist{}, fmt.Errorf("%w: unknown onboarding step", apperrors.ErrInvalidArgument)
	}
	if input.MarkStepCompleted == domain.StepAccountMFA && !s.hasSignal(ctx, principal, domain.StepAccountMFA) {
		return domain.Checklist{}, fmt.Errorf("%w: account_mfa must be verified by the identity system", apperrors.ErrInvalidArgument)
	}
	progress, err := s.loadProgress(ctx, principal)
	if err != nil {
		return domain.Checklist{}, err
	}
	now := s.now()
	if input.MarkStepCompleted != "" && input.MarkStepCompleted.ManualEligible() {
		if progress.CompletedSteps == nil {
			progress.CompletedSteps = map[domain.StepKey]time.Time{}
		}
		if _, exists := progress.CompletedSteps[input.MarkStepCompleted]; !exists {
			progress.CompletedSteps[input.MarkStepCompleted] = now
		}
	}
	if input.ResetDismissed {
		progress.Dismissed = false
	} else if input.Dismissed {
		progress.Dismissed = true
	}
	progress.UserID = principal.UserID
	progress.UpdatedAt = now
	if err := s.repo.Save(ctx, progress); err != nil {
		return domain.Checklist{}, err
	}
	return s.buildChecklist(ctx, principal, progress), nil
}

func (s *Service) loadProgress(ctx context.Context, principal domainidentity.Principal) (domain.Progress, error) {
	progress, err := s.repo.Get(ctx, principal.UserID)
	if err == nil {
		if progress.CompletedSteps == nil {
			progress.CompletedSteps = map[domain.StepKey]time.Time{}
		}
		return progress, nil
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return domain.Progress{}, err
	}
	return domain.Progress{
		UserID:         principal.UserID,
		CompletedSteps: map[domain.StepKey]time.Time{},
		UpdatedAt:      s.now(),
	}, nil
}

func (s *Service) buildChecklist(ctx context.Context, principal domainidentity.Principal, progress domain.Progress) domain.Checklist {
	definitions := domain.CanonicalStepDefinitions()
	steps := make([]domain.Step, 0, len(definitions))
	completedCount := 0
	for _, definition := range definitions {
		step := domain.Step{
			Key:                definition.Key,
			Title:              definition.Title,
			Description:        definition.Description,
			ActionLabel:        definition.ActionLabel,
			ActionPath:         definition.ActionPath,
			Optional:           definition.Optional,
			VerificationSource: domain.VerificationManual,
		}
		if s.hasSignal(ctx, principal, definition.Key) {
			step.Completed = true
			step.VerificationSource = domain.VerificationSystem
		} else if completedAt, ok := progress.CompletedSteps[definition.Key]; ok && definition.Key.ManualEligible() {
			step.Completed = true
			completed := completedAt
			step.CompletedAt = &completed
		}
		if step.Completed {
			completedCount++
		}
		steps = append(steps, step)
	}
	updatedAt := progress.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = s.now()
	}
	return domain.Checklist{
		Dismissed:      progress.Dismissed,
		CompletedCount: completedCount,
		TotalCount:     len(steps),
		AllCompleted:   completedCount == len(steps),
		Steps:          steps,
		UpdatedAt:      updatedAt,
	}
}

func (s *Service) hasSignal(ctx context.Context, principal domainidentity.Principal, key domain.StepKey) bool {
	if s.signals == nil {
		return false
	}
	switch key {
	case domain.StepAccountMFA:
		return s.signals.HasMFAEnabled(ctx, principal)
	case domain.StepDesktopClient:
		return s.signals.HasEnrolledDevice(ctx, principal)
	case domain.StepLaunchFirstApp:
		return s.signals.HasRecentAppLaunch(ctx, principal)
	case domain.StepMeetHeya:
		return s.signals.HasHeyaActivity(ctx, principal)
	case domain.StepWorkspaceHosting:
		return s.signals.HasHostedAppActivity(ctx, principal)
	default:
		return false
	}
}
