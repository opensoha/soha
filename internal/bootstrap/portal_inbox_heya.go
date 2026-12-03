package bootstrap

import (
	"context"
	"errors"
	"net/url"

	appmesh "github.com/opensoha/soha/internal/application/assistantmesh"
	appcopilot "github.com/opensoha/soha/internal/application/copilot"
	domainmesh "github.com/opensoha/soha/internal/domain/assistantmesh"
	domaincopilot "github.com/opensoha/soha/internal/domain/copilot"
	identity "github.com/opensoha/soha/internal/domain/identity"
	inbox "github.com/opensoha/soha/internal/domain/portalinbox"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type portalHeyaSource struct {
	reception          *appmesh.Reception
	delegations        *appmesh.Delegations
	assets             *appmesh.Service
	access             *appcopilot.Service
	visitStore         spaceMapVisitStore
	visitModuleEnabled func() bool
}

func (s *portalHeyaSource) ListHeyaItems(ctx context.Context, principal identity.Principal) ([]inbox.Item, error) {
	lists := []func(context.Context, identity.Principal) ([]inbox.Item, error){
		s.listInquiries, s.listDelegations, s.listAssetReviews, s.listAccessRequests,
	}
	var items []inbox.Item
	var failure error
	for _, list := range lists {
		rows, err := list(ctx, principal)
		items = append(items, rows...)
		if err != nil && !errors.Is(err, apperrors.ErrAccessDenied) {
			failure = errors.Join(failure, err)
		}
	}
	return items, failure
}

func (s *portalHeyaSource) listDecisionItems(ctx context.Context, principal identity.Principal, kind string) ([]inbox.Item, error) {
	switch kind {
	case inbox.SubKindHeyaInquiry:
		return s.listInquiries(ctx, principal)
	case inbox.SubKindHeyaDelegation:
		return s.listDelegations(ctx, principal)
	case inbox.SubKindHeyaAssetReview:
		return s.listAssetReviews(ctx, principal)
	case inbox.SubKindHeyaAccess:
		return s.listAccessRequests(ctx, principal)
	default:
		return nil, invalidInboxSource(kind)
	}
}

func (s *portalHeyaSource) listInquiries(ctx context.Context, principal identity.Principal) ([]inbox.Item, error) {
	var items []inbox.Item
	for _, direction := range []string{"inbox", "sent"} {
		rows, err := s.reception.ListInquiries(ctx, principal, direction)
		if err != nil {
			return items, err
		}
		for _, row := range rows {
			if row.Status != domainmesh.InquiryPending {
				continue
			}
			items = append(items, inbox.Item{
				SubKind: inbox.SubKindHeyaInquiry, SourceID: row.ID, Title: "Heya 咨询",
				Summary: row.Question, RequesterUserID: row.CallerID, RequesterName: row.CallerName,
				CreatedAt: row.CreatedAt, ExpiresAt: &row.DueAt, CanReply: direction == "inbox", TargetPath: heyaInquiryTargetPath(row.ID),
			})
		}
	}
	return items, nil
}

func heyaInquiryTargetPath(inquiryID string) string {
	return "/heya?inquiry=" + url.QueryEscape(inquiryID)
}

func (s *portalHeyaSource) listDelegations(ctx context.Context, principal identity.Principal) ([]inbox.Item, error) {
	var items []inbox.Item
	for _, direction := range []string{"inbox", "sent"} {
		rows, err := s.delegations.List(ctx, principal, direction)
		if err != nil {
			return items, err
		}
		for _, row := range rows {
			if row.Status != domainmesh.DelegationAwaitingApproval {
				continue
			}
			// Approval requires proof from the registered native device.
			items = append(items, inbox.Item{
				SubKind: inbox.SubKindHeyaDelegation, SourceID: row.ID, Title: "Heya 委派",
				Summary: row.Field, RequesterUserID: row.CallerID, RequesterName: row.CallerName,
				CreatedAt: row.CreatedAt, ExpiresAt: &row.ExpiresAt, CanReject: direction == "inbox", TargetPath: "/heya",
			})
		}
	}
	return items, nil
}

func (s *portalHeyaSource) listAssetReviews(ctx context.Context, principal identity.Principal) ([]inbox.Item, error) {
	review, reviewErr := s.readAssetReviews(ctx, principal, "review")
	if reviewErr != nil && !errors.Is(reviewErr, apperrors.ErrAccessDenied) {
		return review, reviewErr
	}
	mine, mineErr := s.readAssetReviews(ctx, principal, "mine")
	if mineErr != nil && !errors.Is(mineErr, apperrors.ErrAccessDenied) {
		return append(review, mine...), mineErr
	}
	return append(review, mine...), reviewErr
}

func (s *portalHeyaSource) readAssetReviews(ctx context.Context, principal identity.Principal, view string) ([]inbox.Item, error) {
	var items []inbox.Item
	for offset := 0; offset < portalInboxSourceLimit; {
		page, err := s.assets.List(ctx, principal, view, "", offset)
		if err != nil {
			return items, err
		}
		items = appendAssetReviews(items, page.Items, view == "review")
		if page.NextOffset == nil {
			break
		}
		offset = *page.NextOffset
	}
	return items, nil
}

func appendAssetReviews(items []inbox.Item, rows []appmesh.Asset, canReview bool) []inbox.Item {
	for _, row := range rows {
		if row.Review == nil || row.Review.Status != "pending" {
			continue
		}
		candidate := row.Review.Candidate
		items = append(items, inbox.Item{
			SubKind: inbox.SubKindHeyaAssetReview, SourceID: row.ID, Title: candidate.Input.Title,
			ResourceName: row.Kind, RequesterUserID: row.OwnerUserID, CreatedAt: candidate.PublishedAt,
			ExpiresAt: candidate.ExpiresAt, ExpectedDigest: candidate.Digest, TargetPath: "/heya",
			CanApprove: canReview, CanReject: canReview, RequiresReasonOnReject: true,
		})
	}
	return items
}

func (s *portalHeyaSource) listAccessRequests(ctx context.Context, principal identity.Principal) ([]inbox.Item, error) {
	rows, err := s.access.ListPersonalAgentAccessRequests(ctx, principal)
	if errors.Is(err, apperrors.ErrAccessDenied) {
		own, ownErr := s.access.GetPersonalAgentAccess(ctx, principal)
		if ownErr != nil {
			return nil, ownErr
		}
		return personalAgentAccessItems([]domaincopilot.PersonalAgentAccess{own}, principal), err
	}
	return personalAgentAccessItems(rows, principal), err
}

func personalAgentAccessItems(rows []domaincopilot.PersonalAgentAccess, principal identity.Principal) []inbox.Item {
	var items []inbox.Item
	for _, row := range rows {
		if row.Status != "pending" || row.RequestedAt == nil {
			continue
		}
		item := inbox.Item{
			SubKind: inbox.SubKindHeyaAccess, SourceID: versionedInboxID(row.UserID, row.Version),
			Title: "Heya 开通申请", RequesterUserID: row.UserID, CreatedAt: *row.RequestedAt,
			TargetPath: "/heya/access", CanApprove: row.UserID != principal.UserID, CanReject: row.UserID != principal.UserID,
		}
		if row.UserID == principal.UserID {
			item.TargetPath = "/heya"
		}
		items = append(items, item)
	}
	return items
}

func (s *portalHeyaSource) DecideHeya(ctx context.Context, principal identity.Principal, kind, id string, input inbox.DecisionInput) (inbox.DecisionResult, error) {
	switch kind {
	case inbox.SubKindHeyaInquiry:
		_, err := s.reception.Reply(ctx, principal, id, input.ReplyContent)
		return inbox.DecisionResult{}, err
	case inbox.SubKindHeyaDelegation:
		if input.Decision != inbox.DecisionReject {
			return inbox.DecisionResult{}, apperrors.ErrUnsupportedOperation
		}
		_, err := s.delegations.Decline(ctx, principal, id)
		return inbox.DecisionResult{}, err
	case inbox.SubKindHeyaAssetReview:
		_, err := s.assets.Act(ctx, principal, id, string(input.Decision), appmesh.ActionRequest{ExpectedDigest: input.ExpectedDigest, Reason: input.Reason})
		return inbox.DecisionResult{}, err
	case inbox.SubKindHeyaAccess:
		owner, version, err := parseVersionedInboxID(id)
		if err != nil {
			return inbox.DecisionResult{}, err
		}
		status := "rejected"
		if input.Decision == inbox.DecisionApprove {
			status = "approved"
		}
		_, err = s.access.DecidePersonalAgentAccess(ctx, principal, owner, status, version)
		return inbox.DecisionResult{}, err
	default:
		return inbox.DecisionResult{}, invalidInboxSource(kind)
	}
}
