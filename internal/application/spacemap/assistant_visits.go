package spacemap

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainmesh "github.com/opensoha/soha/internal/domain/assistantmesh"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	identity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/requestctx"
)

const (
	visitScopeSelf         = "self"
	visitScopeOrganization = "organization"
	visitDefaultWindow     = 7 * 24 * time.Hour
	visitMaxWindow         = 30 * 24 * time.Hour
	visitDefaultLimit      = 50
	visitMaxLimit          = 100
	visitMaxSearchRunes    = 100
)

// AssistantVisitSource gates and projects metadata through the owning Mesh module.
type AssistantVisitSource interface {
	AuthorizeVisitMetadata(context.Context, identity.Principal, bool) error
	ListVisitMetadata(context.Context, domainmesh.VisitQuery) (domainmesh.VisitProjection, error)
}

// AssistantVisitRequest carries query values until access and window validation.
type AssistantVisitRequest struct {
	Scope           string
	VisitorUserID   string
	RecipientUserID string
	VisitorQuery    string
	From            string
	Until           string
	Limit           string
	Cursor          string
}

type AssistantVisitPage struct {
	domainmesh.VisitProjection
	ViewerUserID        uuid.UUID
	CanViewOrganization bool
	Scope               string
	From                time.Time
	Until               time.Time
	NextCursor          string
}

func (s *Service) ListAssistantVisits(ctx context.Context, principal identity.Principal, access identity.AccessContext, request AssistantVisitRequest) (AssistantVisitPage, error) {
	actor, canViewAll, err := s.authorizeVisitScope(ctx, principal, access, &request)
	if err != nil {
		return AssistantVisitPage{}, err
	}
	organization := request.Scope == visitScopeOrganization
	now := s.now().UTC()
	query, fingerprint, err := resolveVisitQuery(request, actor, now)
	if err != nil {
		return AssistantVisitPage{}, err
	}
	if s.visits == nil || organization && s.auditor == nil {
		return AssistantVisitPage{}, apperrors.ErrServiceUnavailable
	}
	if err := s.visits.AuthorizeVisitMetadata(ctx, principal, canViewAll); err != nil {
		return AssistantVisitPage{}, err
	}
	result, err := s.visits.ListVisitMetadata(ctx, query)
	if err != nil {
		return AssistantVisitPage{}, err
	}
	page := AssistantVisitPage{
		VisitProjection: result, ViewerUserID: actor, CanViewOrganization: canViewAll,
		Scope: request.Scope, From: query.From, Until: query.Until,
	}
	if result.HasMore && len(result.Records) != 0 {
		page.NextCursor, err = encodeVisitCursor(visitCursor{
			Fingerprint: fingerprint, From: query.From, Until: query.Until,
			After: result.Records[len(result.Records)-1].VisitPosition,
		})
		if err != nil {
			return AssistantVisitPage{}, err
		}
	}
	if organization {
		if err := s.recordVisitRead(ctx, principal, query, now); err != nil {
			return AssistantVisitPage{}, err
		}
	}
	return page, nil
}

func (s *Service) authorizeVisitScope(ctx context.Context, principal identity.Principal, access identity.AccessContext, request *AssistantVisitRequest) (uuid.UUID, bool, error) {
	if principal.AccessTokenID != "" || principal.GovernedAI != nil {
		return uuid.Nil, false, apperrors.ErrAccessDenied
	}
	if err := s.authorizePortal(ctx, principal, access); err != nil {
		return uuid.Nil, false, err
	}
	actor, err := parseVisitUserID(principal.UserID)
	if err != nil || actor == uuid.Nil {
		return uuid.Nil, false, apperrors.ErrUnauthorized
	}
	canViewAll := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermSpaceMapAssistantVisitsViewAll) == nil
	switch request.Scope {
	case "", visitScopeSelf:
		if request.VisitorUserID != "" && !strings.EqualFold(request.VisitorUserID, actor.String()) {
			return uuid.Nil, false, apperrors.ErrAccessDenied
		}
		if request.VisitorQuery != "" {
			return uuid.Nil, false, fmt.Errorf("%w: visitor query requires organization scope", apperrors.ErrInvalidArgument)
		}
		request.Scope = visitScopeSelf
		request.VisitorUserID = actor.String()
	case visitScopeOrganization:
		if !canViewAll {
			return uuid.Nil, false, apperrors.ErrAccessDenied
		}
	default:
		return uuid.Nil, false, fmt.Errorf("%w: unknown assistant visit scope", apperrors.ErrInvalidArgument)
	}
	return actor, canViewAll, nil
}

func resolveVisitQuery(request AssistantVisitRequest, actor uuid.UUID, now time.Time) (domainmesh.VisitQuery, string, error) {
	visitor, err := parseVisitUserID(request.VisitorUserID)
	if err != nil {
		return domainmesh.VisitQuery{}, "", err
	}
	recipient, err := parseVisitUserID(request.RecipientUserID)
	if err != nil {
		return domainmesh.VisitQuery{}, "", err
	}
	text := strings.ToLower(strings.TrimSpace(request.VisitorQuery))
	if !utf8.ValidString(request.VisitorQuery) || utf8.RuneCountInString(request.VisitorQuery) > visitMaxSearchRunes || strings.ContainsRune(text, 0) {
		return domainmesh.VisitQuery{}, "", fmt.Errorf("%w: invalid visitor query", apperrors.ErrInvalidArgument)
	}
	limit := visitDefaultLimit
	if request.Limit != "" {
		limit, err = strconv.Atoi(request.Limit)
		if err != nil || limit < 1 || limit > visitMaxLimit {
			return domainmesh.VisitQuery{}, "", fmt.Errorf("%w: visit page limit must be between 1 and %d", apperrors.ErrInvalidArgument, visitMaxLimit)
		}
	}
	cursor, err := decodeVisitCursor(request.Cursor)
	if err != nil {
		return domainmesh.VisitQuery{}, "", err
	}
	from, until, err := resolveVisitWindow(request, cursor, now)
	if err != nil {
		return domainmesh.VisitQuery{}, "", err
	}
	query := domainmesh.VisitQuery{VisitorID: visitor, RecipientID: recipient, VisitorQuery: text, From: from, Until: until, Limit: limit}
	fingerprint := visitFingerprint(actor, request.Scope, query)
	if request.Cursor != "" {
		if cursor.Fingerprint != fingerprint || cursor.After.VisitedAt.Before(from) || !cursor.After.VisitedAt.Before(until) {
			return domainmesh.VisitQuery{}, "", invalidVisitCursor()
		}
		query.After = &cursor.After
	}
	return query, fingerprint, nil
}

func parseVisitUserID(raw string) (uuid.UUID, error) {
	if raw == "" {
		return uuid.Nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil || id == uuid.Nil || !strings.EqualFold(raw, id.String()) {
		return uuid.Nil, fmt.Errorf("%w: assistant visit user id must be a UUID", apperrors.ErrInvalidArgument)
	}
	return id, nil
}

func resolveVisitWindow(request AssistantVisitRequest, cursor visitCursor, now time.Time) (time.Time, time.Time, error) {
	from, until := now.Add(-visitDefaultWindow), now
	switch {
	case request.From != "" && request.Until != "":
		var fromErr, untilErr error
		from, fromErr = time.Parse(time.RFC3339, request.From)
		until, untilErr = time.Parse(time.RFC3339, request.Until)
		if fromErr != nil || untilErr != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("%w: visit window must use RFC3339 timestamps", apperrors.ErrInvalidArgument)
		}
	case request.From != "" || request.Until != "":
		return time.Time{}, time.Time{}, fmt.Errorf("%w: from and until must be supplied together", apperrors.ErrInvalidArgument)
	case request.Cursor != "":
		from, until = cursor.From, cursor.Until
	}
	if from.IsZero() || !from.Before(until) || until.Sub(from) > visitMaxWindow {
		return time.Time{}, time.Time{}, fmt.Errorf("%w: visit window must be positive and at most 30 days", apperrors.ErrInvalidArgument)
	}
	return from.UTC(), until.UTC(), nil
}

func (s *Service) recordVisitRead(ctx context.Context, principal identity.Principal, query domainmesh.VisitQuery, now time.Time) error {
	meta := requestctx.FromContext(ctx)
	err := s.auditor.Record(ctx, domainaudit.Entry{
		ActorID: principal.UserID, ActorName: principal.UserName, Roles: principal.Roles, Teams: principal.Teams,
		ResourceKind: "SpaceMapAssistantVisits", Action: "spacemap.assistant_visits.read", Result: "success",
		Summary: "Organization assistant visit metadata read", RequestPath: meta.Path, RequestMethod: meta.Method,
		RequestID: meta.RequestID, SourceIP: meta.SourceIP, CreatedAt: now,
		Metadata: map[string]any{
			"scope": visitScopeOrganization, "from": query.From, "until": query.Until, "limit": query.Limit,
			"hasVisitorFilter": query.VisitorID != uuid.Nil, "hasRecipientFilter": query.RecipientID != uuid.Nil,
			"hasVisitorQuery": query.VisitorQuery != "", "cursorPage": query.After != nil,
		},
	})
	if err != nil {
		return fmt.Errorf("%w: organization assistant visit audit could not be recorded", apperrors.ErrServiceUnavailable)
	}
	return nil
}
