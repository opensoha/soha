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

func latestDeliveryPlanApproval(plan domain.DeliveryPlan) map[string]any {
	history, _ := plan.Impact["approval"].([]any)
	if len(history) == 0 {
		return nil
	}
	decision, _ := history[len(history)-1].(map[string]any)
	return decision
}

func approvalStatus(plan domain.DeliveryPlan) string {
	status := metadataString(latestDeliveryPlanApproval(plan), "status")
	if status == "approved" || status == "rejected" {
		return status
	}
	return "pending"
}

func deliveryPlanApproverID(plan domain.DeliveryPlan) string {
	if approvalStatus(plan) != "approved" {
		return ""
	}
	approval := latestDeliveryPlanApproval(plan)
	return firstNonEmpty(metadataString(approval, "approvedBy"), metadataString(approval, "actorId"))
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
