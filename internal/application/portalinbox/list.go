package portalinbox

import (
	"context"
	"errors"
	"strings"

	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainportalinbox "github.com/opensoha/soha/internal/domain/portalinbox"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	defaultLimit = 50
	maxLimit     = 200
)

// List aggregates every enabled, authorized source and computes tab counts over
// the full authorized set before applying the caller's filter.
func (s *Service) List(ctx context.Context, principal domainidentity.Principal, filter domainportalinbox.Filter) (domainportalinbox.ListResult, error) {
	if s == nil {
		return domainportalinbox.ListResult{}, apperrors.ErrServiceUnavailable
	}
	if err := s.authorize(ctx, principal); err != nil {
		return domainportalinbox.ListResult{}, err
	}
	if err := validateFilter(filter); err != nil {
		return domainportalinbox.ListResult{}, err
	}
	raw, degraded := s.gather(ctx, principal)
	authorized := authorizedItems(raw, principal)
	counts := computeCounts(authorized, principal.UserID)
	items := applyView(authorized, normalizeView(filter.View), principal.UserID)
	items = applyCategory(items, filter.Category)
	items = applyQuery(items, filter.Query)
	domainportalinbox.SortItems(items)
	items = applyLimit(items, filter.Limit)
	return domainportalinbox.ListResult{Items: items, Counts: counts, DegradedSources: degraded}, nil
}

func validateFilter(filter domainportalinbox.Filter) error {
	if filter.Category != "" && !filter.Category.Valid() {
		return invalidFilter("category", string(filter.Category))
	}
	if filter.View != "" && !filter.View.Valid() {
		return invalidFilter("view", string(filter.View))
	}
	return nil
}

func invalidFilter(field, value string) error {
	return apperrors.NewBusiness(apperrors.ErrInvalidArgument, "invalid_"+field,
		"unknown inbox "+field+" "+value, "未知的收件箱筛选条件 "+field+" "+value)
}

func (s *Service) gather(ctx context.Context, principal domainidentity.Principal) ([]domainportalinbox.Item, []domainportalinbox.DegradedSource) {
	items := make([]domainportalinbox.Item, 0)
	degraded := make([]domainportalinbox.DegradedSource, 0)
	for _, binding := range s.bindings() {
		if enabled, reason := s.moduleStatus(binding.moduleKey); !enabled {
			degraded = append(degraded, domainportalinbox.DegradedSource{Category: binding.category, Reason: moduleDisabledReason(reason, binding.moduleKey)})
			continue
		}
		got, err := binding.list(ctx, principal)
		items = append(items, got...)
		if err != nil && !errors.Is(err, apperrors.ErrAccessDenied) {
			degraded = append(degraded, domainportalinbox.DegradedSource{Category: binding.category, Reason: err.Error()})
		}
	}
	return items, degraded
}

func moduleDisabledReason(reason, moduleKey string) string {
	if strings.TrimSpace(reason) != "" {
		return reason
	}
	return "module disabled: " + moduleKey
}

func authorizedItems(items []domainportalinbox.Item, principal domainidentity.Principal) []domainportalinbox.Item {
	out := make([]domainportalinbox.Item, 0, len(items))
	for _, item := range items {
		normalized, ok := normalizeItem(item, principal.UserID)
		if !ok {
			continue
		}
		if normalized.Actionable() || normalized.RequesterUserID == principal.UserID || normalized.SubKind == domainportalinbox.SubKindAssetRequestSignoff {
			out = append(out, normalized)
		}
	}
	return out
}

func normalizeItem(item domainportalinbox.Item, userID string) (domainportalinbox.Item, bool) {
	id, ok := resolveItemID(item)
	if !ok {
		return domainportalinbox.Item{}, false
	}
	category, ok := domainportalinbox.CategoryForSubKind(id.SubKind)
	if !ok || (item.Category != "" && item.Category != category) {
		return domainportalinbox.Item{}, false
	}
	item.ID, item.SubKind, item.SourceID, item.Category = id.String(), id.SubKind, id.SourceID, category
	if item.Priority == "" || !item.Priority.Valid() {
		item.Priority = domainportalinbox.PriorityNormal
	}
	if item.Status == "" {
		item.Status = domainportalinbox.StatusPending
	}
	if item.TargetPath == "" {
		item.TargetPath = targetPath(id.SubKind, item.RequesterUserID, userID)
	}
	return item, true
}

func resolveItemID(item domainportalinbox.Item) (domainportalinbox.ID, bool) {
	if strings.TrimSpace(item.ID) != "" {
		id, err := domainportalinbox.ParseID(item.ID)
		if err != nil {
			return domainportalinbox.ID{}, false
		}
		if item.SubKind != "" && item.SubKind != id.SubKind || item.SourceID != "" && item.SourceID != id.SourceID {
			return domainportalinbox.ID{}, false
		}
		return id, true
	}
	if !domainportalinbox.IsSupportedSubKind(item.SubKind) || strings.TrimSpace(item.SourceID) == "" {
		return domainportalinbox.ID{}, false
	}
	return domainportalinbox.ID{SubKind: item.SubKind, SourceID: strings.TrimSpace(item.SourceID)}, true
}

func targetPath(subKind, requesterID, userID string) string {
	if subKind == domainportalinbox.SubKindAppHostingVisibility && requesterID != "" && requesterID == userID {
		return "/portal/my-apps"
	}
	return domainportalinbox.DefaultTargetPath(subKind)
}

func computeCounts(items []domainportalinbox.Item, userID string) domainportalinbox.Counts {
	counts := domainportalinbox.Counts{}
	for _, item := range items {
		if item.SubmittedBy(userID) {
			counts.SubmittedPending++
		}
		if !item.Actionable() {
			continue
		}
		counts.TotalActionable++
		switch item.Category {
		case domainportalinbox.CategoryDelivery:
			counts.Delivery++
		case domainportalinbox.CategoryAppHosting:
			counts.AppHosting++
		case domainportalinbox.CategoryNetworkAccess:
			counts.NetworkAccess++
		case domainportalinbox.CategoryHeya:
			counts.Heya++
		case domainportalinbox.CategoryAIGateway:
			counts.AIGateway++
		case domainportalinbox.CategoryAsset:
			counts.Asset++
		}
	}
	return counts
}

func normalizeView(view domainportalinbox.View) domainportalinbox.View {
	if view == "" {
		return domainportalinbox.ViewActionable
	}
	return view
}

func applyView(items []domainportalinbox.Item, view domainportalinbox.View, userID string) []domainportalinbox.Item {
	out := make([]domainportalinbox.Item, 0, len(items))
	for _, item := range items {
		switch view {
		case domainportalinbox.ViewActionable:
			if item.Actionable() {
				out = append(out, item)
			}
		case domainportalinbox.ViewSubmitted:
			if item.SubmittedBy(userID) {
				out = append(out, item)
			}
		default:
			out = append(out, item)
		}
	}
	return out
}

func applyCategory(items []domainportalinbox.Item, category domainportalinbox.Category) []domainportalinbox.Item {
	if category == "" {
		return items
	}
	out := make([]domainportalinbox.Item, 0, len(items))
	for _, item := range items {
		if item.Category == category {
			out = append(out, item)
		}
	}
	return out
}

func applyQuery(items []domainportalinbox.Item, query string) []domainportalinbox.Item {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return items
	}
	out := make([]domainportalinbox.Item, 0, len(items))
	for _, item := range items {
		if itemMatchesQuery(item, query) {
			out = append(out, item)
		}
	}
	return out
}

func itemMatchesQuery(item domainportalinbox.Item, query string) bool {
	fields := []string{
		item.ID,
		item.Title,
		item.Summary,
		item.ResourceName,
		item.RequesterName,
		item.RequesterDepartment,
		item.EnvironmentOrScope,
	}
	for _, field := range fields {
		if strings.Contains(strings.ToLower(field), query) {
			return true
		}
	}
	return false
}

func applyLimit(items []domainportalinbox.Item, limit int) []domainportalinbox.Item {
	limit = normalizeLimit(limit)
	if len(items) <= limit {
		return items
	}
	return items[:limit]
}

func normalizeLimit(limit int) int {
	switch {
	case limit == 0:
		return defaultLimit
	case limit < 0:
		return 1
	case limit > maxLimit:
		return maxLimit
	default:
		return limit
	}
}
