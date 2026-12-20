package collaboration

import (
	"context"
	"errors"
	"testing"
	"time"

	domain "github.com/opensoha/soha/internal/domain/collaboration"
)

type fakeCollabRepo struct {
	bindings map[string]domain.Binding
	seen     map[string]bool
	rules    []domain.ApprovalRule
}

func newFakeCollabRepo() *fakeCollabRepo {
	return &fakeCollabRepo{bindings: map[string]domain.Binding{}, seen: map[string]bool{}}
}

func (r *fakeCollabRepo) ListBindings(context.Context) ([]domain.Binding, error) {
	out := []domain.Binding{}
	for _, b := range r.bindings {
		out = append(out, b)
	}
	return out, nil
}
func (r *fakeCollabRepo) GetBinding(_ context.Context, id string) (domain.Binding, error) {
	b, ok := r.bindings[id]
	if !ok {
		return domain.Binding{}, errors.New("not found")
	}
	return b, nil
}
func (r *fakeCollabRepo) CreateBinding(_ context.Context, b domain.Binding) (domain.Binding, error) {
	r.bindings[b.ID] = b
	return b, nil
}
func (r *fakeCollabRepo) UpdateBinding(_ context.Context, b domain.Binding) (domain.Binding, error) {
	r.bindings[b.ID] = b
	return b, nil
}
func (r *fakeCollabRepo) UpdateBindingHealth(_ context.Context, id, status string, at time.Time) error {
	b := r.bindings[id]
	b.LastHealthStatus = status
	b.LastHealthCheckedAt = &at
	r.bindings[id] = b
	return nil
}
func (r *fakeCollabRepo) DeleteBinding(_ context.Context, id string) error {
	delete(r.bindings, id)
	return nil
}
func (r *fakeCollabRepo) RecordWebhookEvent(_ context.Context, providerID, bindingID, eventID, _ string, _ []byte) (bool, error) {
	k := providerID + ":" + bindingID + ":" + eventID
	if r.seen[k] {
		return true, nil
	}
	r.seen[k] = true
	return false, nil
}
func (r *fakeCollabRepo) ListApprovalRules(context.Context) ([]domain.ApprovalRule, error) {
	return r.rules, nil
}
func (r *fakeCollabRepo) UpsertApprovalRule(_ context.Context, rule domain.ApprovalRule) (domain.ApprovalRule, error) {
	r.rules = append(r.rules, rule)
	return rule, nil
}

type fakeProvider struct {
	id         string
	snap       domain.ApprovalSnapshot
	webhookRes domain.WebhookResult
}

func (p *fakeProvider) Descriptor() domain.ProviderDescriptor {
	return domain.ProviderDescriptor{ID: p.id, Name: p.id, Source: domain.SourcePlugin, Capabilities: []domain.Capability{domain.CapApproval, domain.CapMessaging}}
}
func (p *fakeProvider) SendUserMessage(context.Context, domain.BindingContext, domain.UserMessage) (domain.MessageReceipt, error) {
	return domain.MessageReceipt{ExternalMessageID: "m1"}, nil
}
func (p *fakeProvider) CreateApproval(context.Context, domain.BindingContext, domain.CreateApprovalInput) (domain.ExternalApprovalRef, error) {
	return domain.ExternalApprovalRef{ExternalInstanceID: "inst-1"}, nil
}
func (p *fakeProvider) CancelApproval(context.Context, domain.BindingContext, string, string) error {
	return nil
}
func (p *fakeProvider) GetApprovalStatus(context.Context, domain.BindingContext, string) (domain.ApprovalSnapshot, error) {
	return p.snap, nil
}
func (p *fakeProvider) VerifyAndParseWebhook(context.Context, domain.BindingContext, domain.WebhookRawRequest) (domain.WebhookResult, error) {
	return p.webhookRes, nil
}
func (p *fakeProvider) VerifyTemplate(context.Context, domain.BindingContext, string, map[string]string) (domain.TemplateVerificationResult, error) {
	return domain.TemplateVerificationResult{Valid: true}, nil
}

type fakeSink struct{ events []domain.NormalizedWebhookEvent }

func (s *fakeSink) OnApprovalStatusChanged(_ context.Context, _ string, ev domain.NormalizedWebhookEvent) error {
	s.events = append(s.events, ev)
	return nil
}

type fakePendingLister struct{ recs []PendingApprovalRecord }

func (l *fakePendingLister) ListPendingExternalApprovals(context.Context, time.Duration) ([]PendingApprovalRecord, error) {
	return l.recs, nil
}

func TestRegistryHotSwapAndWebhookDedupeAndReconciler(t *testing.T) {
	native := NewSohaNativeProvider()
	reg := NewRegistry(native)
	ext := &fakeProvider{
		id: "plugin:wecom",
		snap: domain.ApprovalSnapshot{
			ExternalInstanceID: "inst-99",
			State:              domain.ApprovalApproved,
		},
		webhookRes: domain.WebhookResult{
			Events: []domain.NormalizedWebhookEvent{
				{EventID: "ev-1", Kind: domain.EventKindApprovalStatusChanged, ExternalInstanceID: "inst-1", ApprovalState: domain.ApprovalApproved},
			},
		},
	}
	managed := reg.Managed()
	if err := managed.Switch("1.0.0", ext, nil); err != nil {
		t.Fatal(err)
	}
	if len(reg.List()) != 2 {
		t.Fatalf("expected 2 providers, got %d", len(reg.List()))
	}

	repo := newFakeCollabRepo()
	repo.bindings["b-1"] = domain.Binding{ID: "b-1", ProviderID: "plugin:wecom", Enabled: true, Config: map[string]string{}}
	sink := &fakeSink{}
	lister := &fakePendingLister{recs: []PendingApprovalRecord{{RequestID: "r-1", BindingID: "b-1", ExternalInstanceID: "inst-99"}}}

	svc := NewService(repo, reg, nil, nil)
	svc.SetEventSink(sink, lister)

	// Reject webhook > 1 MiB
	if _, err := svc.HandleWebhook(context.Background(), "plugin:wecom", "b-1", domain.WebhookRawRequest{Body: make([]byte, MaxWebhookBodyBytes+1)}); err == nil {
		t.Fatal("expected error for oversized webhook payload")
	}

	// Idempotent webhook dedupe: 2 deliveries => 1 sink call
	for range 2 {
		if _, err := svc.HandleWebhook(context.Background(), "plugin:wecom", "b-1", domain.WebhookRawRequest{Body: []byte(`{}`)}); err != nil {
			t.Fatal(err)
		}
	}
	if len(sink.events) != 1 {
		t.Fatalf("expected 1 deduplicated webhook event, got %d", len(sink.events))
	}

	// Reconciler picks up missed approval
	updated, err := svc.ReconcilePendingApprovals(context.Background(), 2*time.Minute)
	if err != nil || updated != 1 || len(sink.events) != 2 {
		t.Fatalf("expected reconciler to update 1 record (total 2 events), got updated=%d total=%d err=%v", updated, len(sink.events), err)
	}

	// Hot unregister removes plugin provider
	managed.Remove("plugin:wecom")
	if len(reg.List()) != 1 {
		t.Fatalf("expected 1 provider after unregister, got %d", len(reg.List()))
	}
}
