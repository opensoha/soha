package portalinbox

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domain "github.com/opensoha/soha/internal/domain/portalinbox"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

var testRoleMatrix = map[string][]string{
	"portal-admin": {"identity.portal.view"},
	"portal-user":  {"identity.portal.view"},
	"no-portal":    {"workbench.home.view"},
}

type roleReader struct {
	matrix map[string][]string
}

func (r roleReader) ListRolePermissions(context.Context) (map[string][]string, error) {
	return r.matrix, nil
}

func newInboxService(t *testing.T, opts ...Option) *Service {
	t.Helper()
	return New(appaccess.NewPermissionResolver(roleReader{matrix: testRoleMatrix}), opts...)
}

func principalWithRole(role string) domainidentity.Principal {
	return domainidentity.Principal{UserID: "user-" + role, UserName: role, Roles: []string{role}}
}

type decisionCall struct {
	subKind  string
	sourceID string
	input    domain.DecisionInput
}

type sourceState struct {
	items       []domain.Item
	listErr     error
	decideErr   error
	result      domain.DecisionResult
	listCalls   int
	decideCalls []decisionCall
}

func (s *sourceState) list() ([]domain.Item, error) {
	s.listCalls++
	return s.items, s.listErr
}

func (s *sourceState) decide(subKind, sourceID string, input domain.DecisionInput) (domain.DecisionResult, error) {
	s.decideCalls = append(s.decideCalls, decisionCall{subKind: subKind, sourceID: sourceID, input: input})
	return s.result, s.decideErr
}

type deliverySource struct{ state *sourceState }

func (s deliverySource) ListDeliveryItems(context.Context, domainidentity.Principal) ([]domain.Item, error) {
	return s.state.list()
}

func (s deliverySource) DecideDelivery(_ context.Context, _ domainidentity.Principal, subKind, sourceID string, input domain.DecisionInput) (domain.DecisionResult, error) {
	return s.state.decide(subKind, sourceID, input)
}

type appHostingSource struct{ state *sourceState }

func (s appHostingSource) ListAppHostingItems(context.Context, domainidentity.Principal) ([]domain.Item, error) {
	return s.state.list()
}

func (s appHostingSource) DecideAppHosting(_ context.Context, _ domainidentity.Principal, subKind, sourceID string, input domain.DecisionInput) (domain.DecisionResult, error) {
	return s.state.decide(subKind, sourceID, input)
}

type networkAccessSource struct{ state *sourceState }

func (s networkAccessSource) ListNetworkAccessItems(context.Context, domainidentity.Principal) ([]domain.Item, error) {
	return s.state.list()
}

func (s networkAccessSource) DecideNetworkAccess(_ context.Context, _ domainidentity.Principal, subKind, sourceID string, input domain.DecisionInput) (domain.DecisionResult, error) {
	return s.state.decide(subKind, sourceID, input)
}

type heyaSource struct{ state *sourceState }

func (s heyaSource) ListHeyaItems(context.Context, domainidentity.Principal) ([]domain.Item, error) {
	return s.state.list()
}

func (s heyaSource) DecideHeya(_ context.Context, _ domainidentity.Principal, subKind, sourceID string, input domain.DecisionInput) (domain.DecisionResult, error) {
	return s.state.decide(subKind, sourceID, input)
}

type aiGatewaySource struct{ state *sourceState }

func (s aiGatewaySource) ListAIGatewayItems(context.Context, domainidentity.Principal) ([]domain.Item, error) {
	return s.state.list()
}

func (s aiGatewaySource) DecideAIGateway(_ context.Context, _ domainidentity.Principal, subKind, sourceID string, input domain.DecisionInput) (domain.DecisionResult, error) {
	return s.state.decide(subKind, sourceID, input)
}

type auditRecorder struct {
	entries []domainaudit.Entry
	err     error
}

func (a *auditRecorder) Record(_ context.Context, entry domainaudit.Entry) error {
	a.entries = append(a.entries, entry)
	return a.err
}

func item(subKind, sourceID string, mutate func(*domain.Item)) domain.Item {
	value := domain.Item{SubKind: subKind, SourceID: sourceID, Title: "Pending " + subKind, CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	if mutate != nil {
		mutate(&value)
	}
	return value
}

func TestServiceDeniesWithoutPortalView(t *testing.T) {
	service := newInboxService(t)
	principal := principalWithRole("no-portal")
	if _, err := service.List(context.Background(), principal, domain.Filter{}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("List error = %v, want access denied", err)
	}
	if _, err := service.Decide(context.Background(), principal, "heya_inquiry:inq-1", domain.DecisionInput{Decision: domain.DecisionReply}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("Decide error = %v, want access denied", err)
	}
	if _, err := New(nil).List(context.Background(), principal, domain.Filter{}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("nil resolver List error = %v, want access denied", err)
	}
}

func TestListOrdinaryUserIsolation(t *testing.T) {
	user := principalWithRole("portal-user")
	appHosting := &sourceState{items: []domain.Item{
		item(domain.SubKindAppHostingVisibility, "appr-own", func(value *domain.Item) {
			value.RequesterUserID = user.UserID
			value.RequiresReasonOnReject = true
		}),
		item(domain.SubKindAppHostingVisibility, "appr-other", func(value *domain.Item) {
			value.RequesterUserID = "someone-else"
		}),
	}}
	heya := &sourceState{items: []domain.Item{
		item(domain.SubKindHeyaInquiry, "inq-inbound", func(value *domain.Item) {
			value.RequesterUserID = "asker"
			value.CanReply = true
		}),
	}}
	delivery := &sourceState{items: []domain.Item{
		item(domain.SubKindDeliveryWorkflow, "run-hidden", func(value *domain.Item) {
			value.RequesterUserID = "someone-else"
		}),
	}}
	service := newInboxService(t,
		WithDeliverySource(deliverySource{state: delivery}),
		WithAppHostingSource(appHostingSource{state: appHosting}),
		WithHeyaSource(heyaSource{state: heya}),
	)
	result, err := service.List(context.Background(), user, domain.Filter{View: domain.ViewAll})
	if err != nil {
		t.Fatalf("List error = %v", err)
	}
	if len(result.Items) != 2 {
		t.Fatalf("items = %#v, want only own submitted approval and inbound heya item", result.Items)
	}
	for _, value := range result.Items {
		if value.ID == "delivery_workflow:run-hidden" || value.ID == "app_hosting_visibility:appr-other" {
			t.Fatalf("leaked unrelated item %q", value.ID)
		}
	}
	own := findResult(t, result.Items, "app_hosting_visibility:appr-own")
	if own.CanApprove || own.CanReject || own.TargetPath != "/portal/my-apps" {
		t.Fatalf("own approval = %#v, want non-actionable requester view", own)
	}
	if result.Counts.TotalActionable != 1 || result.Counts.SubmittedPending != 1 || result.Counts.Heya != 1 || result.Counts.AppHosting != 0 {
		t.Fatalf("counts = %#v", result.Counts)
	}
	actionable, err := service.List(context.Background(), user, domain.Filter{View: domain.ViewActionable})
	if err != nil || len(actionable.Items) != 1 || actionable.Items[0].SubKind != domain.SubKindHeyaInquiry {
		t.Fatalf("actionable view = %#v, err = %v", actionable.Items, err)
	}
	submitted, err := service.List(context.Background(), user, domain.Filter{View: domain.ViewSubmitted})
	if err != nil || len(submitted.Items) != 1 || submitted.Items[0].ID != "app_hosting_visibility:appr-own" {
		t.Fatalf("submitted view = %#v, err = %v", submitted.Items, err)
	}
}

func TestAppHostingSelfApprovalAndRejectReason(t *testing.T) {
	user := principalWithRole("portal-user")
	state := &sourceState{items: []domain.Item{
		item(domain.SubKindAppHostingVisibility, "appr-own", func(value *domain.Item) {
			value.RequesterUserID = user.UserID
			value.RequiresReasonOnReject = true
		}),
		item(domain.SubKindAppHostingVisibility, "appr-review", func(value *domain.Item) {
			value.RequesterUserID = "requester"
			value.CanApprove = true
			value.CanReject = true
			value.RequiresReasonOnReject = true
		}),
	}}
	audit := &auditRecorder{}
	service := newInboxService(t, WithAppHostingSource(appHostingSource{state: state}), WithAuditRecorder(audit))
	ctx := context.Background()

	if _, err := service.Decide(ctx, user, "app_hosting_visibility:appr-own", domain.DecisionInput{Decision: domain.DecisionApprove}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("self approve error = %v, want access denied", err)
	}
	if _, err := service.Decide(ctx, user, "app_hosting_visibility:appr-review", domain.DecisionInput{Decision: domain.DecisionReject}); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("reject without reason error = %v, want invalid argument", err)
	}
	if len(state.decideCalls) != 0 {
		t.Fatalf("delegated invalid decisions: %#v", state.decideCalls)
	}
	if _, err := service.Decide(ctx, user, "app_hosting_visibility:appr-review", domain.DecisionInput{Decision: domain.DecisionReject, Reason: "must not be org-wide"}); err != nil {
		t.Fatalf("reject with reason error = %v", err)
	}
	if len(state.decideCalls) != 1 || state.decideCalls[0].input.Reason != "must not be org-wide" {
		t.Fatalf("decide calls = %#v", state.decideCalls)
	}
	if len(audit.entries) != 1 || audit.entries[0].Action != "portal.inbox.reject" {
		t.Fatalf("audit entries = %#v", audit.entries)
	}
}

func TestListCountsIgnoreFilterAndSortDeterministically(t *testing.T) {
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	delivery := &sourceState{items: []domain.Item{
		item(domain.SubKindDeliveryWorkflow, "run-1", func(value *domain.Item) { value.CanApprove = true }),
	}}
	appHosting := &sourceState{items: []domain.Item{
		item(domain.SubKindAppHostingVisibility, "appr-1", func(value *domain.Item) {
			value.CanApprove = true
			value.Priority = domain.PriorityHigh
			value.CreatedAt = base.Add(time.Hour)
		}),
	}}
	network := &sourceState{items: []domain.Item{
		item(domain.SubKindNetworkAdmission, "dev-1", func(value *domain.Item) {
			value.CanApprove = true
			value.Priority = domain.PriorityUrgent
			value.CreatedAt = base
		}),
	}}
	heya := &sourceState{items: []domain.Item{
		item(domain.SubKindHeyaInquiry, "inq-1", func(value *domain.Item) {
			value.CanReply = true
			value.Priority = domain.PriorityUrgent
			value.CreatedAt = base.Add(2 * time.Hour)
			value.Title = "Deploy approval question"
		}),
		item(domain.SubKindHeyaDelegation, "del-1", func(value *domain.Item) { value.CanApprove = true }),
	}}
	aiGateway := &sourceState{items: []domain.Item{
		item(domain.SubKindAIGatewayApproval, "req-1", func(value *domain.Item) {
			value.CanApprove = true
			value.Priority = domain.PriorityHigh
			value.CreatedAt = base.Add(3 * time.Hour)
		}),
	}}
	service := newInboxService(t,
		WithDeliverySource(deliverySource{state: delivery}),
		WithAppHostingSource(appHostingSource{state: appHosting}),
		WithNetworkAccessSource(networkAccessSource{state: network}),
		WithHeyaSource(heyaSource{state: heya}),
		WithAIGatewaySource(aiGatewaySource{state: aiGateway}),
	)
	result, err := service.List(context.Background(), principalWithRole("portal-admin"), domain.Filter{View: domain.ViewAll, Limit: 1})
	if err != nil {
		t.Fatalf("List error = %v", err)
	}
	if len(result.Items) != 1 || result.Items[0].ID != "heya_inquiry:inq-1" {
		t.Fatalf("limited items = %#v, want newest urgent heya item", result.Items)
	}
	want := domain.Counts{TotalActionable: 6, Delivery: 1, AppHosting: 1, NetworkAccess: 1, Heya: 2, AIGateway: 1}
	if result.Counts != want {
		t.Fatalf("counts = %#v, want %#v", result.Counts, want)
	}
	filtered, err := service.List(context.Background(), principalWithRole("portal-admin"), domain.Filter{View: domain.ViewAll, Category: domain.CategoryHeya, Query: "deploy"})
	if err != nil || len(filtered.Items) != 1 || filtered.Items[0].ID != "heya_inquiry:inq-1" {
		t.Fatalf("filtered items = %#v, err = %v", filtered.Items, err)
	}
	if filtered.Counts != want {
		t.Fatalf("filtered counts = %#v, want unchanged %#v", filtered.Counts, want)
	}
	all, err := service.List(context.Background(), principalWithRole("portal-admin"), domain.Filter{View: domain.ViewAll})
	if err != nil {
		t.Fatalf("List all error = %v", err)
	}
	wantOrder := []string{
		"heya_inquiry:inq-1",
		"network_admission:dev-1",
		"ai_gateway_approval:req-1",
		"app_hosting_visibility:appr-1",
		"delivery_workflow:run-1",
		"heya_delegation:del-1",
	}
	if len(all.Items) != len(wantOrder) {
		t.Fatalf("all items = %#v", all.Items)
	}
	for index, id := range wantOrder {
		if all.Items[index].ID != id {
			t.Fatalf("items[%d] = %q, want %q", index, all.Items[index].ID, id)
		}
	}
}

func TestListClampsLimit(t *testing.T) {
	items := make([]domain.Item, 0, 205)
	for index := 0; index < 205; index++ {
		items = append(items, item(domain.SubKindHeyaInquiry, fmt.Sprintf("inq-%03d", index), func(value *domain.Item) { value.CanReply = true }))
	}
	service := newInboxService(t, WithHeyaSource(heyaSource{state: &sourceState{items: items}}))
	principal := principalWithRole("portal-admin")
	ctx := context.Background()
	if result, err := service.List(ctx, principal, domain.Filter{View: domain.ViewAll, Limit: 500}); err != nil || len(result.Items) != 200 {
		t.Fatalf("limit 500 -> %d items, err = %v, want 200", len(result.Items), err)
	}
	if result, err := service.List(ctx, principal, domain.Filter{View: domain.ViewAll}); err != nil || len(result.Items) != 50 {
		t.Fatalf("default limit -> %d items, err = %v, want 50", len(result.Items), err)
	}
	if result, err := service.List(ctx, principal, domain.Filter{View: domain.ViewAll, Limit: -3}); err != nil || len(result.Items) != 1 {
		t.Fatalf("negative limit -> %d items, err = %v, want 1", len(result.Items), err)
	}
}

type decideCategoryCase struct {
	name       string
	subKind    string
	sourceID   string
	item       domain.Item
	input      domain.DecisionInput
	wantStatus domain.Status
}

func decideCategoryCases() []decideCategoryCase {
	return []decideCategoryCase{
		{
			name: "delivery workflow approve", subKind: domain.SubKindDeliveryWorkflow, sourceID: "run-1",
			item:  item(domain.SubKindDeliveryWorkflow, "run-1", func(value *domain.Item) { value.CanApprove = true }),
			input: domain.DecisionInput{Decision: domain.DecisionApprove}, wantStatus: domain.StatusApproved,
		},
		{
			name: "delivery plan reject", subKind: domain.SubKindDeliveryPlan, sourceID: "plan-1",
			item:  item(domain.SubKindDeliveryPlan, "plan-1", func(value *domain.Item) { value.CanReject = true }),
			input: domain.DecisionInput{Decision: domain.DecisionReject, Reason: "not ready"}, wantStatus: domain.StatusRejected,
		},
		{
			name: "app hosting approve", subKind: domain.SubKindAppHostingVisibility, sourceID: "appr-1",
			item:  item(domain.SubKindAppHostingVisibility, "appr-1", func(value *domain.Item) { value.CanApprove = true }),
			input: domain.DecisionInput{Decision: domain.DecisionApprove}, wantStatus: domain.StatusApproved,
		},
		{
			name: "network access restore", subKind: domain.SubKindNetworkAdmission, sourceID: "dev-1",
			item:  item(domain.SubKindNetworkAdmission, "dev-1", func(value *domain.Item) { value.CanApprove = true }),
			input: domain.DecisionInput{Decision: domain.DecisionApprove}, wantStatus: domain.StatusApproved,
		},
		{
			name: "heya inquiry reply", subKind: domain.SubKindHeyaInquiry, sourceID: "inq-1",
			item:  item(domain.SubKindHeyaInquiry, "inq-1", func(value *domain.Item) { value.CanReply = true }),
			input: domain.DecisionInput{Decision: domain.DecisionReply, ReplyContent: "on it"}, wantStatus: domain.StatusReplied,
		},
		{
			name: "heya delegation approve", subKind: domain.SubKindHeyaDelegation, sourceID: "del-1",
			item:  item(domain.SubKindHeyaDelegation, "del-1", func(value *domain.Item) { value.CanApprove = true }),
			input: domain.DecisionInput{Decision: domain.DecisionApprove}, wantStatus: domain.StatusApproved,
		},
		{
			name: "heya asset review approve", subKind: domain.SubKindHeyaAssetReview, sourceID: "asset-1",
			item:  item(domain.SubKindHeyaAssetReview, "asset-1", func(value *domain.Item) { value.CanApprove = true }),
			input: domain.DecisionInput{Decision: domain.DecisionApprove, ExpectedDigest: "sha256:abc"}, wantStatus: domain.StatusApproved,
		},
		{
			name: "heya access reject", subKind: domain.SubKindHeyaAccess, sourceID: "user-9",
			item:  item(domain.SubKindHeyaAccess, "user-9", func(value *domain.Item) { value.CanReject = true }),
			input: domain.DecisionInput{Decision: domain.DecisionReject, Reason: "insufficient scope"}, wantStatus: domain.StatusRejected,
		},
		{
			name: "ai gateway reject", subKind: domain.SubKindAIGatewayApproval, sourceID: "req-1",
			item:  item(domain.SubKindAIGatewayApproval, "req-1", func(value *domain.Item) { value.CanReject = true }),
			input: domain.DecisionInput{Decision: domain.DecisionReject, Reason: "policy"}, wantStatus: domain.StatusRejected,
		},
	}
}

func TestDecideDelegatesAndAuditsAcrossCategories(t *testing.T) {
	for _, tc := range decideCategoryCases() {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			assertDecideCategoryDelegation(t, tc)
		})
	}
}

func assertDecideCategoryDelegation(t *testing.T, tc decideCategoryCase) {
	t.Helper()
	states := map[domain.Category]*sourceState{
		domain.CategoryDelivery:      {},
		domain.CategoryAppHosting:    {},
		domain.CategoryNetworkAccess: {},
		domain.CategoryHeya:          {},
		domain.CategoryAIGateway:     {},
	}
	category, _ := domain.CategoryForSubKind(tc.subKind)
	states[category].items = []domain.Item{tc.item}
	audit := &auditRecorder{}
	service := newInboxService(t,
		WithDeliverySource(deliverySource{state: states[domain.CategoryDelivery]}),
		WithAppHostingSource(appHostingSource{state: states[domain.CategoryAppHosting]}),
		WithNetworkAccessSource(networkAccessSource{state: states[domain.CategoryNetworkAccess]}),
		WithHeyaSource(heyaSource{state: states[domain.CategoryHeya]}),
		WithAIGatewaySource(aiGatewaySource{state: states[domain.CategoryAIGateway]}),
		WithAuditRecorder(audit),
	)
	itemID := domain.FormatID(tc.subKind, tc.sourceID)
	result, err := service.Decide(context.Background(), principalWithRole("portal-admin"), itemID, tc.input)
	if err != nil {
		t.Fatalf("Decide error = %v", err)
	}
	if result.ID != itemID || result.Category != category || result.Decision != tc.input.Decision || result.Status != tc.wantStatus {
		t.Fatalf("result = %#v", result)
	}
	calls := states[category].decideCalls
	if len(calls) != 1 {
		t.Fatalf("decide calls = %#v", calls)
	}
	if calls[0].subKind != tc.subKind || calls[0].sourceID != tc.sourceID || calls[0].input != tc.input {
		t.Fatalf("delegated call = %#v, want subKind %q source %q input %#v", calls[0], tc.subKind, tc.sourceID, tc.input)
	}
	for otherCategory, state := range states {
		if otherCategory != category && len(state.decideCalls) != 0 {
			t.Fatalf("unexpected delegation to %s: %#v", otherCategory, state.decideCalls)
		}
	}
	if len(audit.entries) != 1 {
		t.Fatalf("audit entries = %#v", audit.entries)
	}
	entry := audit.entries[0]
	if entry.Action != "portal.inbox."+string(tc.input.Decision) || entry.ResourceName != itemID || entry.Metadata["subKind"] != tc.subKind {
		t.Fatalf("audit entry = %#v", entry)
	}
}

func TestListRecordsDegradedSourcesAndContinues(t *testing.T) {
	delivery := &sourceState{items: []domain.Item{item(domain.SubKindDeliveryWorkflow, "run-1", func(value *domain.Item) { value.CanApprove = true })}}
	network := &sourceState{listErr: fmt.Errorf("%w: upstream down", apperrors.ErrServiceUnavailable)}
	heya := &sourceState{items: []domain.Item{item(domain.SubKindHeyaInquiry, "inq-1", func(value *domain.Item) { value.CanReply = true })}}
	service := newInboxService(t,
		WithDeliverySource(deliverySource{state: delivery}),
		WithNetworkAccessSource(networkAccessSource{state: network}),
		WithHeyaSource(heyaSource{state: heya}),
		WithModuleEnabledChecker(func(moduleKey string) (bool, string) {
			if moduleKey == ModuleKeyDelivery {
				return false, "delivery is disabled in configuration"
			}
			return true, ""
		}),
	)
	result, err := service.List(context.Background(), principalWithRole("portal-admin"), domain.Filter{View: domain.ViewAll})
	if err != nil {
		t.Fatalf("List error = %v", err)
	}
	if len(result.Items) != 1 || result.Items[0].ID != "heya_inquiry:inq-1" {
		t.Fatalf("items = %#v", result.Items)
	}
	if delivery.listCalls != 0 {
		t.Fatalf("disabled delivery source was queried %d times", delivery.listCalls)
	}
	if len(result.DegradedSources) != 2 {
		t.Fatalf("degraded sources = %#v", result.DegradedSources)
	}
	degradedByCategory := map[domain.Category]string{}
	for _, source := range result.DegradedSources {
		degradedByCategory[source.Category] = source.Reason
	}
	if degradedByCategory[domain.CategoryDelivery] != "delivery is disabled in configuration" {
		t.Fatalf("delivery degraded reason = %q", degradedByCategory[domain.CategoryDelivery])
	}
	if degradedByCategory[domain.CategoryNetworkAccess] == "" {
		t.Fatalf("network degraded reason missing: %#v", result.DegradedSources)
	}
	if _, err := service.Decide(context.Background(), principalWithRole("portal-admin"), "network_admission:dev-1", domain.DecisionInput{Decision: domain.DecisionApprove}); !errors.Is(err, apperrors.ErrServiceUnavailable) {
		t.Fatalf("Decide on degraded source error = %v, want service unavailable", err)
	}
}

func TestDecidePropagatesAuthorizationErrors(t *testing.T) {
	user := principalWithRole("portal-admin")
	listDenied := &sourceState{listErr: fmt.Errorf("%w: hidden", apperrors.ErrAccessDenied)}
	service := newInboxService(t, WithAppHostingSource(appHostingSource{state: listDenied}))
	if _, err := service.Decide(context.Background(), user, "app_hosting_visibility:appr-1", domain.DecisionInput{Decision: domain.DecisionApprove}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("list authorization error = %v", err)
	}
	decideDenied := &sourceState{
		items:     []domain.Item{item(domain.SubKindAppHostingVisibility, "appr-1", func(value *domain.Item) { value.CanApprove = true })},
		decideErr: fmt.Errorf("%w: denied by owner", apperrors.ErrAccessDenied),
	}
	service = newInboxService(t, WithAppHostingSource(appHostingSource{state: decideDenied}))
	if _, err := service.Decide(context.Background(), user, "app_hosting_visibility:appr-1", domain.DecisionInput{Decision: domain.DecisionApprove}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("delegated authorization error = %v", err)
	}
}

func TestDecideValidationBoundaries(t *testing.T) {
	user := principalWithRole("portal-admin")
	state := &sourceState{items: []domain.Item{item(domain.SubKindHeyaInquiry, "inq-1", func(value *domain.Item) { value.CanReply = true })}}
	service := newInboxService(t, WithHeyaSource(heyaSource{state: state}))
	ctx := context.Background()
	if _, err := service.Decide(ctx, user, "not-a-composite-id", domain.DecisionInput{Decision: domain.DecisionReply}); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("invalid id error = %v", err)
	}
	if _, err := service.Decide(ctx, user, "heya_inquiry:inq-1", domain.DecisionInput{Decision: domain.Decision("bogus")}); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("invalid decision error = %v", err)
	}
	if _, err := service.Decide(ctx, user, "heya_inquiry:missing", domain.DecisionInput{Decision: domain.DecisionReply}); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("missing item error = %v", err)
	}
	if _, err := service.Decide(ctx, user, "heya_inquiry:inq-1", domain.DecisionInput{Decision: domain.DecisionApprove}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("disallowed approve error = %v", err)
	}
	if _, err := service.List(ctx, user, domain.Filter{Category: domain.Category("bogus")}); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("invalid filter error = %v", err)
	}
}

func TestServiceNilSafety(t *testing.T) {
	var nilService *Service
	if _, err := nilService.List(context.Background(), principalWithRole("portal-admin"), domain.Filter{}); !errors.Is(err, apperrors.ErrServiceUnavailable) {
		t.Fatalf("nil service List error = %v", err)
	}
	if _, err := nilService.Decide(context.Background(), principalWithRole("portal-admin"), "heya_inquiry:inq-1", domain.DecisionInput{Decision: domain.DecisionReply}); !errors.Is(err, apperrors.ErrServiceUnavailable) {
		t.Fatalf("nil service Decide error = %v", err)
	}
	var typedNil *deliverySource
	service := newInboxService(t, WithDeliverySource(typedNil), WithAuditRecorder((*auditRecorder)(nil)))
	service.SetAppHostingSource((*appHostingSource)(nil))
	result, err := service.List(context.Background(), principalWithRole("portal-admin"), domain.Filter{View: domain.ViewAll})
	if err != nil || len(result.Items) != 0 {
		t.Fatalf("typed nil ports result = %#v, err = %v", result, err)
	}
}

func findResult(t *testing.T, items []domain.Item, id string) domain.Item {
	t.Helper()
	for _, value := range items {
		if value.ID == id {
			return value
		}
	}
	t.Fatalf("item %q not found in %#v", id, items)
	return domain.Item{}
}
