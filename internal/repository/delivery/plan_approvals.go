package delivery

import (
	"context"

	domain "github.com/opensoha/soha/internal/domain/delivery"
	"github.com/opensoha/soha/internal/platform/dbtx"
)

func (r *Repository) ListPendingApprovalPlans(ctx context.Context, limit int) ([]domain.DeliveryPlan, error) {
	rows, err := dbtx.DB(ctx, r.db).Raw(`SELECT `+deliveryPlanColumns+` FROM delivery_plans
		WHERE status = ? AND requires_approval
		ORDER BY updated_at DESC, id DESC LIMIT ?`, domain.DeliveryPlanStatusWaitingApproval, limit).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	plans := make([]domain.DeliveryPlan, 0, limit)
	for rows.Next() {
		plan, err := scanDeliveryPlanRow(rows)
		if err != nil {
			return nil, err
		}
		plans = append(plans, plan)
	}
	return plans, rows.Err()
}
