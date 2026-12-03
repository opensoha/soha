package delivery

import (
	"context"
	"errors"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domain "github.com/opensoha/soha/internal/domain/delivery"
	identity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type PendingPlanApprovalReader interface {
	ListPendingApprovalPlans(context.Context, int) ([]domain.DeliveryPlan, error)
}

func (s *Service) ListPendingPlanApprovals(ctx context.Context, principal identity.Principal, reader PendingPlanApprovalReader, limit int) ([]domain.DeliveryPlan, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryApplicationEnvApprove); err != nil {
		return nil, err
	}
	plans, err := reader.ListPendingApprovalPlans(ctx, limit)
	if err != nil {
		return nil, err
	}
	visible := make([]domain.DeliveryPlan, 0, len(plans))
	for _, plan := range plans {
		err := s.authorizeDeliveryPlanApprover(ctx, principal, plan)
		switch {
		case err == nil:
			visible = append(visible, plan)
		case errors.Is(err, apperrors.ErrAccessDenied), errors.Is(err, apperrors.ErrNotFound):
		default:
			return nil, err
		}
	}
	return visible, nil
}
