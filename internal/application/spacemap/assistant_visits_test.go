package spacemap

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainmesh "github.com/opensoha/soha/internal/domain/assistantmesh"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	identity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type fakeVisitSource struct {
	authCalls int
	reviewer  bool
	authErr   error
	queries   []domainmesh.VisitQuery
	result    domainmesh.VisitProjection
}

func (s *fakeVisitSource) AuthorizeVisitMetadata(_ context.Context, _ identity.Principal, reviewer bool) error {
	s.authCalls++
	s.reviewer = reviewer
	return s.authErr
}

func (s *fakeVisitSource) ListVisitMetadata(_ context.Context, query domainmesh.VisitQuery) (domainmesh.VisitProjection, error) {
	s.queries = append(s.queries, query)
	return s.result, nil
}

type fakeVisitAudit struct {
	entries []domainaudit.Entry
	err     error
}

func (a *fakeVisitAudit) Record(_ context.Context, entry domainaudit.Entry) error {
	a.entries = append(a.entries, entry)
	return a.err
}

func newVisitTestService(source *fakeVisitSource, audit AuditRecorder) (*Service, staticRoles) {
	roles := staticRoles{matrix: map[string][]string{
		"employee": {appaccess.PermIdentityPortalView},
		"reviewer": {appaccess.PermIdentityPortalView, appaccess.PermSpaceMapAssistantVisitsViewAll},
		"auditor":  {appaccess.PermIdentityPortalView, appaccess.PermSystemAuditView},
	}}
	svc := New(nil, appaccess.NewPermissionResolver(roles), nil, nil, nil, audit, source)
	svc.now = func() time.Time { return time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC) }
	return svc, roles
}

func TestAssistantVisitsScopeBeforeSourceAccess(t *testing.T) {
	source := &fakeVisitSource{}
	audit := &fakeVisitAudit{}
	svc, roles := newVisitTestService(source, audit)
	self, other := uuid.NewString(), uuid.NewString()
	employee := identity.Principal{UserID: self, Roles: []string{"employee"}}
	reviewer := identity.Principal{UserID: self, Roles: []string{"reviewer"}}
	ordinaryAudit := identity.Principal{UserID: self, Roles: []string{"auditor"}}
	governed := reviewer
	governed.GovernedAI = &identity.GovernedAIBinding{}
	personal := reviewer
	personal.AccessTokenID = "pat"
	for _, entry := range []struct {
		name    string
		actor   identity.Principal
		access  identity.AccessContext
		request AssistantVisitRequest
		want    error
	}{
		{"foreign self", employee, testAccess(), AssistantVisitRequest{VisitorUserID: other}, apperrors.ErrAccessDenied},
		{"malformed foreign self", employee, testAccess(), AssistantVisitRequest{VisitorUserID: "other"}, apperrors.ErrAccessDenied},
		{"reviewer cannot broaden self", reviewer, testAccess(), AssistantVisitRequest{VisitorUserID: other}, apperrors.ErrAccessDenied},
		{"organization needs exact permission", employee, testAccess(), AssistantVisitRequest{Scope: visitScopeOrganization, VisitorUserID: other}, apperrors.ErrAccessDenied},
		{"system audit grants no visit access", ordinaryAudit, testAccess(), AssistantVisitRequest{Scope: visitScopeOrganization}, apperrors.ErrAccessDenied},
		{"service account", reviewer, identity.AccessContext{SubjectType: "service_account"}, AssistantVisitRequest{}, apperrors.ErrAccessDenied},
		{"personal access context", reviewer, identity.AccessContext{TokenKind: "personal_access_token"}, AssistantVisitRequest{}, apperrors.ErrAccessDenied},
		{"personal principal", personal, testAccess(), AssistantVisitRequest{}, apperrors.ErrAccessDenied},
		{"governed principal", governed, testAccess(), AssistantVisitRequest{}, apperrors.ErrAccessDenied},
		{"self name filter", employee, testAccess(), AssistantVisitRequest{VisitorQuery: "Alice"}, apperrors.ErrInvalidArgument},
	} {
		t.Run(entry.name, func(t *testing.T) {
			_, err := svc.ListAssistantVisits(t.Context(), entry.actor, entry.access, entry.request)
			if !errors.Is(err, entry.want) || source.authCalls != 0 || len(source.queries) != 0 || len(audit.entries) != 0 {
				t.Fatalf("error=%v authCalls=%d queries=%d audit=%d", err, source.authCalls, len(source.queries), len(audit.entries))
			}
		})
	}
	source.authErr = apperrors.ErrAccessDenied
	if _, err := svc.ListAssistantVisits(t.Context(), employee, testAccess(), AssistantVisitRequest{}); !errors.Is(err, apperrors.ErrAccessDenied) || source.reviewer || len(source.queries) != 0 {
		t.Fatalf("ordinary self ignored Heya eligibility: %v", err)
	}
	source.authErr = nil
	page, err := svc.ListAssistantVisits(t.Context(), reviewer, testAccess(), AssistantVisitRequest{})
	if err != nil || !page.CanViewOrganization || !source.reviewer || source.queries[0].VisitorID.String() != self || len(audit.entries) != 0 {
		t.Fatalf("reviewer's self page = %+v, queries=%+v audit=%+v err=%v", page, source.queries, audit.entries, err)
	}
	roles.matrix["reviewer"] = []string{appaccess.PermIdentityPortalView}
	if _, err := svc.ListAssistantVisits(t.Context(), reviewer, testAccess(), AssistantVisitRequest{Scope: visitScopeOrganization}); !errors.Is(err, apperrors.ErrAccessDenied) || len(source.queries) != 1 {
		t.Fatalf("revoked reviewer still authorized: %v", err)
	}
}

func TestAssistantVisitsCursorBindsActorFiltersAndWindow(t *testing.T) {
	audit := &fakeVisitAudit{}
	source := &fakeVisitSource{}
	svc, roles := newVisitTestService(source, audit)
	actor := identity.Principal{UserID: uuid.NewString(), Roles: []string{"reviewer"}}
	other := identity.Principal{UserID: uuid.NewString(), Roles: []string{"reviewer"}}
	marker := domainmesh.VisitPosition{ID: uuid.New(), Kind: domainmesh.VisitInquiry, VisitedAt: svc.now().Add(-time.Hour)}
	source.result = domainmesh.VisitProjection{HasMore: true, Records: []domainmesh.VisitRecord{{VisitPosition: marker}}}
	input := AssistantVisitRequest{Scope: visitScopeOrganization, VisitorQuery: "A Raw Query", Limit: "1"}
	first, err := svc.ListAssistantVisits(t.Context(), actor, testAccess(), input)
	if err != nil || first.NextCursor == "" || first.Until.Sub(first.From) != visitDefaultWindow || first.Until != svc.now() {
		t.Fatalf("first = %+v, err=%v", first, err)
	}
	svc.now = func() time.Time { return first.Until.Add(time.Minute) }
	input.Cursor = first.NextCursor
	second, err := svc.ListAssistantVisits(t.Context(), actor, testAccess(), input)
	if err != nil || second.From != first.From || second.Until != first.Until || len(source.queries) != 2 ||
		source.queries[1].After == nil || *source.queries[1].After != marker || source.queries[1].VisitorQuery != "a raw query" {
		t.Fatalf("second = %+v, queries=%+v, err=%v", second, source.queries, err)
	}
	assertRejectedVisitCursors(t, svc, actor, other, input, first)
	roles.matrix["reviewer"] = []string{appaccess.PermIdentityPortalView}
	if _, err := svc.ListAssistantVisits(t.Context(), actor, testAccess(), input); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("cursor survived permission revocation: %v", err)
	}
	if len(source.queries) != 2 || len(audit.entries) != 2 {
		t.Fatalf("queries=%d audits=%d after rejected cursors", len(source.queries), len(audit.entries))
	}
	assertVisitAuditEntries(t, audit.entries, first.NextCursor)
}

func assertRejectedVisitCursors(
	t *testing.T,
	svc *Service,
	actor, other identity.Principal,
	input AssistantVisitRequest,
	first AssistantVisitPage,
) {
	t.Helper()
	for _, attempt := range []struct {
		actor  identity.Principal
		change func(*AssistantVisitRequest)
	}{
		{other, func(*AssistantVisitRequest) {}},
		{actor, func(r *AssistantVisitRequest) { r.VisitorQuery = "new filter" }},
		{actor, func(r *AssistantVisitRequest) { r.RecipientUserID = uuid.NewString() }},
		{actor, func(r *AssistantVisitRequest) { r.VisitorUserID = uuid.NewString() }},
		{actor, func(r *AssistantVisitRequest) { r.Scope, r.VisitorQuery = visitScopeSelf, "" }},
		{actor, func(r *AssistantVisitRequest) {
			r.From, r.Until = first.From.Format(time.RFC3339), svc.now().Format(time.RFC3339)
		}},
		{actor, func(r *AssistantVisitRequest) { r.Cursor = strings.Repeat("X", 1501) }},
	} {
		changed := input
		attempt.change(&changed)
		if _, err := svc.ListAssistantVisits(t.Context(), attempt.actor, testAccess(), changed); !errors.Is(err, apperrors.ErrInvalidArgument) {
			t.Fatalf("changed cursor query %+v error=%v", changed, err)
		}
	}
}

func assertVisitAuditEntries(t *testing.T, entries []domainaudit.Entry, cursor string) {
	t.Helper()
	for i, entry := range entries {
		data, err := json.Marshal(entry)
		if err != nil || strings.Contains(strings.ToLower(string(data)), "a raw query") || strings.Contains(string(data), cursor) ||
			entry.Metadata["scope"] != visitScopeOrganization || entry.Metadata["hasVisitorQuery"] != true || entry.Metadata["cursorPage"] != (i == 1) {
			t.Fatalf("audit %d has incorrect metadata %s, err=%v", i, data, err)
		}
	}
}

func TestAssistantVisitsOrganizationAuditFailsClosed(t *testing.T) {
	source := &fakeVisitSource{result: domainmesh.VisitProjection{People: []domainmesh.VisitPerson{{UserID: uuid.New()}}}}
	reviewer := identity.Principal{UserID: uuid.NewString(), Roles: []string{"reviewer"}}
	request := AssistantVisitRequest{Scope: visitScopeOrganization}
	withoutAudit, _ := newVisitTestService(source, nil)
	if page, err := withoutAudit.ListAssistantVisits(t.Context(), reviewer, testAccess(), request); !errors.Is(err, apperrors.ErrServiceUnavailable) || len(page.People) != 0 || len(source.queries) != 0 {
		t.Fatalf("missing audit disclosed %+v, queries=%d, err=%v", page, len(source.queries), err)
	}
	audit := &fakeVisitAudit{err: errors.New("backend failed")}
	withAudit, _ := newVisitTestService(source, audit)
	if page, err := withAudit.ListAssistantVisits(t.Context(), reviewer, testAccess(), request); !errors.Is(err, apperrors.ErrServiceUnavailable) || len(page.People) != 0 || len(audit.entries) != 1 {
		t.Fatalf("failed audit disclosed %+v, entries=%d, err=%v", page, len(audit.entries), err)
	}
}
