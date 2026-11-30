package portalinbox

import (
	"context"
	"fmt"
	"strings"
	"time"

	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainportalinbox "github.com/opensoha/soha/internal/domain/portalinbox"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/requestctx"
)

// Decide validates the caller's authority over one inbox item and delegates the
// decision to its owning module adapter. Authorization and validation errors
// are returned to the caller unchanged; they are never downgraded.
func (s *Service) Decide(ctx context.Context, principal domainidentity.Principal, itemID string, input domainportalinbox.DecisionInput) (domainportalinbox.DecisionResult, error) {
	if s == nil {
		return domainportalinbox.DecisionResult{}, apperrors.ErrServiceUnavailable
	}
	if err := s.authorize(ctx, principal); err != nil {
		return domainportalinbox.DecisionResult{}, err
	}
	if !input.Decision.Valid() {
		return domainportalinbox.DecisionResult{}, invalidDecision(input.Decision)
	}
	id, err := domainportalinbox.ParseID(itemID)
	if err != nil {
		return domainportalinbox.DecisionResult{}, invalidItemID(itemID)
	}
	binding, ok := s.bindingForSubKind(id.SubKind)
	if !ok {
		return domainportalinbox.DecisionResult{}, invalidItemID(itemID)
	}
	if enabled, reason := s.moduleStatus(binding.moduleKey); !enabled {
		return domainportalinbox.DecisionResult{}, fmt.Errorf("%w: %s", apperrors.ErrServiceUnavailable, moduleDisabledReason(reason, binding.moduleKey))
	}
	items, err := s.decisionItems(ctx, principal, binding, id.SubKind)
	if err != nil {
		return domainportalinbox.DecisionResult{}, err
	}
	item, ok := findItem(items, id, principal.UserID)
	if !ok {
		return domainportalinbox.DecisionResult{}, apperrors.ErrNotFound
	}
	if err := validateDecision(item, input); err != nil {
		return domainportalinbox.DecisionResult{}, err
	}
	result, err := binding.decide(ctx, principal, id.SubKind, id.SourceID, input)
	if err != nil {
		return domainportalinbox.DecisionResult{}, err
	}
	result = normalizeResult(result, item, input, s.now())
	s.recordAudit(ctx, principal, item, input, result)
	return result, nil
}

func (s *Service) decisionItems(ctx context.Context, principal domainidentity.Principal, binding sourceBinding, subKind string) ([]domainportalinbox.Item, error) {
	if binding.category == domainportalinbox.CategoryHeya && s.heyaDecisionItems != nil {
		return s.heyaDecisionItems(ctx, principal, subKind)
	}
	return binding.list(ctx, principal)
}

func invalidDecision(decision domainportalinbox.Decision) error {
	return apperrors.NewBusiness(apperrors.ErrInvalidArgument, "invalid_decision",
		"unsupported inbox decision "+string(decision), "不支持的收件箱处理动作")
}

func invalidItemID(itemID string) error {
	return apperrors.NewBusiness(apperrors.ErrInvalidArgument, "invalid_item_id",
		"invalid inbox item id "+strings.TrimSpace(itemID), "收件箱条目编号无效")
}

func findItem(items []domainportalinbox.Item, id domainportalinbox.ID, userID string) (domainportalinbox.Item, bool) {
	for _, candidate := range items {
		normalized, ok := normalizeItem(candidate, userID)
		if ok && normalized.ID == id.String() {
			return normalized, true
		}
	}
	return domainportalinbox.Item{}, false
}

func validateDecision(item domainportalinbox.Item, input domainportalinbox.DecisionInput) error {
	switch input.Decision {
	case domainportalinbox.DecisionApprove:
		if !item.CanApprove {
			return fmt.Errorf("%w: approval is not available for this item", apperrors.ErrAccessDenied)
		}
	case domainportalinbox.DecisionReject:
		if !item.CanReject {
			return fmt.Errorf("%w: rejection is not available for this item", apperrors.ErrAccessDenied)
		}
		if item.RequiresReasonOnReject && strings.TrimSpace(input.Reason) == "" {
			return apperrors.NewBusiness(apperrors.ErrInvalidArgument, "reason_required",
				"a rejection reason is required", "拒绝时必须填写原因")
		}
	case domainportalinbox.DecisionReply:
		if !item.CanReply {
			return fmt.Errorf("%w: reply is not available for this item", apperrors.ErrAccessDenied)
		}
	}
	return nil
}

func normalizeResult(result domainportalinbox.DecisionResult, item domainportalinbox.Item, input domainportalinbox.DecisionInput, now time.Time) domainportalinbox.DecisionResult {
	result.ID = item.ID
	result.Category = item.Category
	result.Decision = input.Decision
	if result.Status == "" {
		result.Status = decisionStatus(input.Decision)
	}
	if result.DecidedAt.IsZero() {
		result.DecidedAt = now
	}
	return result
}

func decisionStatus(decision domainportalinbox.Decision) domainportalinbox.Status {
	switch decision {
	case domainportalinbox.DecisionApprove:
		return domainportalinbox.StatusApproved
	case domainportalinbox.DecisionReject:
		return domainportalinbox.StatusRejected
	default:
		return domainportalinbox.StatusReplied
	}
}

func (s *Service) recordAudit(ctx context.Context, principal domainidentity.Principal, item domainportalinbox.Item, input domainportalinbox.DecisionInput, result domainportalinbox.DecisionResult) {
	if s == nil || s.audit == nil {
		return
	}
	request := requestctx.FromContext(ctx)
	entry := domainaudit.Entry{
		ActorID:       principal.UserID,
		ActorName:     principal.UserName,
		Roles:         principal.Roles,
		Teams:         principal.Teams,
		ResourceKind:  "PortalInboxItem",
		ResourceName:  item.ID,
		Action:        "portal.inbox." + string(input.Decision),
		Result:        "success",
		Summary:       "Unified portal inbox decision applied to " + item.SubKind,
		RequestPath:   request.Path,
		RequestMethod: request.Method,
		RequestID:     request.RequestID,
		SourceIP:      request.SourceIP,
		CreatedAt:     result.DecidedAt,
		Metadata: map[string]any{
			"category":       string(item.Category),
			"subKind":        item.SubKind,
			"sourceId":       item.SourceID,
			"decision":       string(input.Decision),
			"status":         string(result.Status),
			"expectedDigest": input.ExpectedDigest,
		},
	}
	detached, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_ = s.audit.Record(detached, entry)
}
