package collaboration

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"time"

	domain "github.com/opensoha/soha/internal/domain/collaboration"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const MaxWebhookBodyBytes = 1 << 20 // 1 MiB

type Repository interface {
	ListBindings(context.Context) ([]domain.Binding, error)
	GetBinding(context.Context, string) (domain.Binding, error)
	CreateBinding(context.Context, domain.Binding) (domain.Binding, error)
	UpdateBinding(context.Context, domain.Binding) (domain.Binding, error)
	UpdateBindingHealth(context.Context, string, string, time.Time) error
	DeleteBinding(context.Context, string) error
	RecordWebhookEvent(ctx context.Context, providerID, bindingID, eventID, kind string, payload []byte) (alreadyProcessed bool, err error)
	DeleteWebhookEvent(ctx context.Context, providerID, bindingID, eventID string) error
	ListApprovalRules(context.Context) ([]domain.ApprovalRule, error)
	UpsertApprovalRule(context.Context, domain.ApprovalRule) (domain.ApprovalRule, error)
}

// ExternalUserResolver maps Soha local user IDs to external IM user IDs (e.g. Feishu open_id)
// by reusing user_identities / directorysync instead of maintaining duplicate tables.
type ExternalUserResolver interface {
	ResolveExternalUserID(ctx context.Context, connectionID, providerID, localUserID string) (string, error)
}

// SecretResolver resolves secretRef IDs in memory immediately before calling a provider.
type SecretResolver interface {
	ResolveSecretValue(ctx context.Context, secretRefID string) (string, error)
}

// WebhookEventSink receives normalized approval/card events from HandleWebhook
// and the 15-minute reconciliation worker.
type WebhookEventSink interface {
	OnApprovalStatusChanged(ctx context.Context, bindingID string, event domain.NormalizedWebhookEvent) error
}

// PendingApprovalRecord is returned by the domain sink for reconciliation.
type PendingApprovalRecord struct {
	RequestID          string
	BindingID          string
	ExternalInstanceID string
}

type PendingApprovalLister interface {
	ListPendingExternalApprovals(ctx context.Context, olderThan time.Duration) ([]PendingApprovalRecord, error)
}

type Service struct {
	repo           Repository
	registry       *Registry
	users          ExternalUserResolver
	secrets        SecretResolver
	mu             sync.RWMutex
	sink           WebhookEventSink
	pendingLister  PendingApprovalLister
	now            func() time.Time
}

func NewService(repo Repository, registry *Registry, users ExternalUserResolver, secrets SecretResolver) *Service {
	if registry == nil {
		registry = NewRegistry(NewSohaNativeProvider())
	}
	return &Service{
		repo:     repo,
		registry: registry,
		users:    users,
		secrets:  secrets,
		now:      func() time.Time { return time.Now().UTC() },
	}
}

func (s *Service) SetEventSink(sink WebhookEventSink, lister PendingApprovalLister) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sink = sink
	s.pendingLister = lister
}

func (s *Service) ListProviders() []domain.ProviderDescriptor {
	return s.registry.List()
}

func (s *Service) ListFeishuTemplates() []domain.FeishuTemplateSpec {
	return domain.RecommendedFeishuTemplates()
}

func (s *Service) ListBindings(ctx context.Context) ([]domain.Binding, error) {
	return s.repo.ListBindings(ctx)
}

func (s *Service) GetBinding(ctx context.Context, id string) (domain.Binding, error) {
	return s.repo.GetBinding(ctx, strings.TrimSpace(id))
}

func validateFeishuBaseURL(raw string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return "", nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("%w: baseUrl must be an https URL without credentials, query, or fragment", apperrors.ErrInvalidArgument)
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "open.feishu.cn" && host != "open.larksuite.com" {
		return "", fmt.Errorf("%w: baseUrl host %q is not in Feishu/Lark allowlist", apperrors.ErrInvalidArgument, host)
	}
	return "https://" + parsed.Host + strings.TrimRight(parsed.Path, "/"), nil
}

func validateBindingConfig(providerID string, cfg map[string]string) error {
	if providerID == domain.ProviderFeishu && cfg != nil {
		if raw := strings.TrimSpace(cfg["baseUrl"]); raw != "" {
			normalized, err := validateFeishuBaseURL(raw)
			if err != nil {
				return err
			}
			cfg["baseUrl"] = normalized
		}
	}
	return nil
}

func (s *Service) CreateBinding(ctx context.Context, input domain.BindingInput) (domain.Binding, error) {
	providerID := strings.TrimSpace(input.ProviderID)
	provider, ok := s.registry.Get(providerID)
	if !ok {
		return domain.Binding{}, fmt.Errorf("%w: unknown collaboration provider %q", apperrors.ErrInvalidArgument, providerID)
	}
	name := strings.TrimSpace(input.DisplayName)
	if name == "" {
		return domain.Binding{}, fmt.Errorf("%w: display name is required", apperrors.ErrInvalidArgument)
	}
	if err := validateBindingConfig(providerID, input.Config); err != nil {
		return domain.Binding{}, err
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	return s.repo.CreateBinding(ctx, domain.Binding{
		ProviderID:            providerID,
		DisplayName:           name,
		Enabled:               enabled,
		Capabilities:          NormalizeCapabilities(provider.Descriptor().Capabilities),
		DirectoryConnectionID: strings.TrimSpace(input.DirectoryConnectionID),
		Config:                input.Config,
		SecretRefID:           strings.TrimSpace(input.SecretRefID),
		WebhookVerifyKeyRef:   strings.TrimSpace(input.WebhookVerifyKeyRef),
	})
}

func (s *Service) UpdateBinding(ctx context.Context, id string, input domain.BindingInput) (domain.Binding, error) {
	current, err := s.repo.GetBinding(ctx, strings.TrimSpace(id))
	if err != nil {
		return domain.Binding{}, err
	}
	if name := strings.TrimSpace(input.DisplayName); name != "" {
		current.DisplayName = name
	}
	if input.Enabled != nil {
		current.Enabled = *input.Enabled
	}
	if input.DirectoryConnectionID != "" {
		current.DirectoryConnectionID = strings.TrimSpace(input.DirectoryConnectionID)
	}
	if input.Config != nil {
		if err := validateBindingConfig(current.ProviderID, input.Config); err != nil {
			return domain.Binding{}, err
		}
		current.Config = input.Config
	}
	if input.SecretRefID != "" {
		current.SecretRefID = strings.TrimSpace(input.SecretRefID)
	}
	if input.WebhookVerifyKeyRef != "" {
		current.WebhookVerifyKeyRef = strings.TrimSpace(input.WebhookVerifyKeyRef)
	}
	return s.repo.UpdateBinding(ctx, current)
}

func (s *Service) DeleteBinding(ctx context.Context, id string) error {
	return s.repo.DeleteBinding(ctx, strings.TrimSpace(id))
}

func (s *Service) CheckHealth(ctx context.Context, bindingID string) (domain.HealthResult, error) {
	binding, provider, bctx, err := s.resolveBinding(ctx, bindingID)
	if err != nil {
		return domain.HealthResult{}, err
	}
	healthy, message := true, "provider reachable"
	if checker, ok := provider.(domain.HealthChecker); ok {
		healthy, message = checker.CheckHealth(ctx, bctx)
	}
	status := "healthy"
	if !healthy {
		status = "degraded"
	}
	_ = s.repo.UpdateBindingHealth(ctx, binding.ID, status, s.now())
	return domain.HealthResult{BindingID: binding.ID, Healthy: healthy, Message: message}, nil
}

func (s *Service) VerifyTemplate(ctx context.Context, bindingID, templateCode string, fieldMapping map[string]string) (domain.TemplateVerificationResult, error) {
	_, provider, bctx, err := s.resolveBinding(ctx, bindingID)
	if err != nil {
		return domain.TemplateVerificationResult{}, err
	}
	verifier, ok := provider.(domain.TemplateVerifier)
	if !ok {
		return domain.TemplateVerificationResult{
			Valid:            false,
			MissingWidgets:   []string{},
			AvailableWidgets: []string{},
			Message:          "当前协同通道不支持在线模板自检，请人工核对控件 ID",
		}, nil
	}
	return verifier.VerifyTemplate(ctx, bctx, strings.TrimSpace(templateCode), fieldMapping)
}

func (s *Service) ListApprovalRules(ctx context.Context) ([]domain.ApprovalRule, error) {
	return s.repo.ListApprovalRules(ctx)
}

func (s *Service) UpsertApprovalRule(ctx context.Context, rule domain.ApprovalRule) (domain.ApprovalRule, error) {
	rule.RequestKind = strings.TrimSpace(rule.RequestKind)
	rule.ApprovalMode = strings.TrimSpace(rule.ApprovalMode)
	if rule.ApprovalMode == "external" {
		if strings.TrimSpace(rule.BindingID) == "" || strings.TrimSpace(rule.ExternalTemplateCode) == "" {
			return domain.ApprovalRule{}, fmt.Errorf("%w: external approval requires bindingId and externalTemplateCode", apperrors.ErrInvalidArgument)
		}
		binding, provider, _, err := s.resolveBinding(ctx, rule.BindingID)
		if err != nil {
			return domain.ApprovalRule{}, err
		}
		if !binding.Enabled || !provider.Descriptor().Supports(domain.CapApproval) {
			return domain.ApprovalRule{}, fmt.Errorf("%w: binding %q does not support external approval; fall back to soha_native", apperrors.ErrInvalidArgument, binding.DisplayName)
		}
	}
	return s.repo.UpsertApprovalRule(ctx, rule)
}

// SendToLocalUser degrades gracefully on unmapped users or IM outages so core
// asset lifecycle workflows are never blocked by external collaboration failures.
func (s *Service) SendToLocalUser(ctx context.Context, localUserID string, msg domain.UserMessage) (domain.MessageReceipt, error) {
	binding, provider, bctx, err := s.firstEnabledMessagingBinding(ctx)
	if err != nil || binding.ID == "" {
		return domain.MessageReceipt{}, err
	}
	extID := strings.TrimSpace(localUserID)
	if binding.ProviderID != domain.ProviderSohaNative && s.users != nil {
		resolved, rerr := s.users.ResolveExternalUserID(ctx, binding.DirectoryConnectionID, binding.ProviderID, localUserID)
		if rerr != nil || strings.TrimSpace(resolved) == "" {
			return domain.MessageReceipt{}, fmt.Errorf("user %s has no active %s identity binding", localUserID, binding.ProviderID)
		}
		extID = resolved
	}
	msg.RecipientExternalID = extID
	return provider.SendUserMessage(ctx, bctx, msg)
}

func (s *Service) CreateApproval(ctx context.Context, bindingID, requesterLocalUserID string, req domain.CreateApprovalInput) (domain.ExternalApprovalRef, error) {
	binding, provider, bctx, err := s.resolveBinding(ctx, bindingID)
	if err != nil {
		return domain.ExternalApprovalRef{}, err
	}
	if !binding.Enabled || !provider.Descriptor().Supports(domain.CapApproval) {
		return domain.ExternalApprovalRef{}, fmt.Errorf("%w: binding does not support approval", apperrors.ErrInvalidArgument)
	}
	extID := strings.TrimSpace(requesterLocalUserID)
	if binding.ProviderID != domain.ProviderSohaNative && s.users != nil {
		resolved, rerr := s.users.ResolveExternalUserID(ctx, binding.DirectoryConnectionID, binding.ProviderID, requesterLocalUserID)
		if rerr != nil || strings.TrimSpace(resolved) == "" {
			return domain.ExternalApprovalRef{}, fmt.Errorf("%w: requester has no active %s identity binding", apperrors.ErrInvalidArgument, binding.ProviderID)
		}
		extID = resolved
	}
	req.RequesterExternalID = extID
	return provider.CreateApproval(ctx, bctx, req)
}

func (s *Service) CancelApproval(ctx context.Context, bindingID, externalInstanceID, reason string) error {
	_, provider, bctx, err := s.resolveBinding(ctx, bindingID)
	if err != nil {
		return err
	}
	return provider.CancelApproval(ctx, bctx, externalInstanceID, reason)
}

func (s *Service) GetApprovalStatus(ctx context.Context, bindingID, externalInstanceID string) (domain.ApprovalSnapshot, error) {
	_, provider, bctx, err := s.resolveBinding(ctx, bindingID)
	if err != nil {
		return domain.ApprovalSnapshot{}, err
	}
	return provider.GetApprovalStatus(ctx, bctx, externalInstanceID)
}

// HandleWebhook serves the unified public webhook endpoint for both built-in
// Feishu and Marketplace collaboration.provider plugins (proxied over private RPC).
func (s *Service) HandleWebhook(ctx context.Context, providerID, bindingID string, raw domain.WebhookRawRequest) (domain.WebhookResult, error) {
	if len(raw.Body) > MaxWebhookBodyBytes {
		return domain.WebhookResult{}, fmt.Errorf("%w: webhook body exceeds 1 MiB", apperrors.ErrInvalidArgument)
	}
	binding, provider, bctx, err := s.resolveBinding(ctx, bindingID)
	if err != nil {
		return domain.WebhookResult{}, err
	}
	if binding.ProviderID != strings.TrimSpace(providerID) || !binding.Enabled {
		return domain.WebhookResult{}, apperrors.ErrNotFound
	}
	result, err := provider.VerifyAndParseWebhook(ctx, bctx, raw)
	if err != nil {
		return domain.WebhookResult{}, err
	}
	if result.ChallengeStatus > 0 {
		return result, nil
	}
	s.mu.RLock()
	sink := s.sink
	s.mu.RUnlock()
	for _, ev := range result.Events {
		if strings.TrimSpace(ev.EventID) == "" {
			continue
		}
		if ev.Kind != domain.EventKindApprovalStatusChanged && ev.Kind != domain.EventKindCardAction {
			continue
		}
		normalizedPayload, _ := json.Marshal(ev)
		dup, recErr := s.repo.RecordWebhookEvent(ctx, binding.ProviderID, binding.ID, ev.EventID, ev.Kind, normalizedPayload)
		if recErr != nil {
			return domain.WebhookResult{}, recErr
		}
		if dup {
			continue
		}
		if ev.Kind == domain.EventKindApprovalStatusChanged && sink != nil {
			if err := sink.OnApprovalStatusChanged(ctx, binding.ID, ev); err != nil {
				_ = s.repo.DeleteWebhookEvent(ctx, binding.ProviderID, binding.ID, ev.EventID)
				return domain.WebhookResult{}, err
			}
		}
	}
	return result, nil
}

// ReconcilePendingApprovals polls external approval instances that may have
// missed a webhook delivery and dispatches idempotent state updates.
func (s *Service) ReconcilePendingApprovals(ctx context.Context, olderThan time.Duration) (int, error) {
	s.mu.RLock()
	sink, lister := s.sink, s.pendingLister
	s.mu.RUnlock()
	if sink == nil || lister == nil {
		return 0, nil
	}
	pending, err := lister.ListPendingExternalApprovals(ctx, olderThan)
	if err != nil {
		return 0, err
	}
	updated := 0
	for _, rec := range pending {
		snap, err := s.GetApprovalStatus(ctx, rec.BindingID, rec.ExternalInstanceID)
		if err != nil {
			slog.Warn("collaboration approval reconcile query failed", "bindingId", rec.BindingID, "instanceId", rec.ExternalInstanceID, "err", err)
			continue
		}
		if snap.State == "" {
			continue
		}
		if snap.State == domain.ApprovalPending {
			_ = sink.OnApprovalStatusChanged(ctx, rec.BindingID, domain.NormalizedWebhookEvent{
				EventID:            fmt.Sprintf("reconcile-poll:%s:%d", snap.ExternalInstanceID, s.now().Unix()),
				Kind:               domain.EventKindApprovalStatusChanged,
				ExternalInstanceID: snap.ExternalInstanceID,
				ApprovalState:      domain.ApprovalPending,
				OccurredAt:         s.now(),
			})
			continue
		}
		decidedAt := s.now()
		if snap.DecidedAt != nil {
			decidedAt = *snap.DecidedAt
		}
		if err := sink.OnApprovalStatusChanged(ctx, rec.BindingID, domain.NormalizedWebhookEvent{
			EventID:            fmt.Sprintf("reconcile:%s:%s", snap.ExternalInstanceID, snap.State),
			Kind:               domain.EventKindApprovalStatusChanged,
			ExternalInstanceID: snap.ExternalInstanceID,
			ApprovalState:      snap.State,
			ActorExternalID:    snap.ApproverExternalID,
			Comment:            snap.Comment,
			OccurredAt:         decidedAt,
		}); err != nil {
			slog.Warn("collaboration approval reconcile apply failed", "requestId", rec.RequestID, "err", err)
			continue
		}
		updated++
	}
	return updated, nil
}

func (s *Service) StartReconciler(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 15 * time.Minute
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_, _ = s.ReconcilePendingApprovals(ctx, 2*time.Minute)
			}
		}
	}()
}

func (s *Service) resolveBinding(ctx context.Context, id string) (domain.Binding, domain.Provider, domain.BindingContext, error) {
	binding, err := s.repo.GetBinding(ctx, strings.TrimSpace(id))
	if err != nil {
		return domain.Binding{}, nil, domain.BindingContext{}, err
	}
	provider, ok := s.registry.Get(binding.ProviderID)
	if !ok {
		return domain.Binding{}, nil, domain.BindingContext{}, fmt.Errorf("%w: provider %q is not loaded", apperrors.ErrServiceUnavailable, binding.ProviderID)
	}
	bctx := domain.BindingContext{
		BindingID:             binding.ID,
		ProviderID:            binding.ProviderID,
		DirectoryConnectionID: binding.DirectoryConnectionID,
		Config:                binding.Config,
		Secrets:               map[string]string{},
	}
	if s.secrets != nil {
		if binding.SecretRefID != "" {
			val, serr := s.secrets.ResolveSecretValue(ctx, binding.SecretRefID)
			if serr != nil {
				return domain.Binding{}, nil, domain.BindingContext{}, fmt.Errorf("resolve binding secret: %w", serr)
			}
			bctx.Secrets["primary"] = val
		}
		if binding.WebhookVerifyKeyRef != "" {
			val, serr := s.secrets.ResolveSecretValue(ctx, binding.WebhookVerifyKeyRef)
			if serr != nil {
				return domain.Binding{}, nil, domain.BindingContext{}, fmt.Errorf("resolve binding webhook verify key: %w", serr)
			}
			bctx.Secrets["webhookVerifyKey"] = val
		}
	}
	return binding, provider, bctx, nil
}

func (s *Service) firstEnabledMessagingBinding(ctx context.Context) (domain.Binding, domain.Provider, domain.BindingContext, error) {
	bindings, err := s.repo.ListBindings(ctx)
	if err != nil {
		return domain.Binding{}, nil, domain.BindingContext{}, err
	}
	// Prefer non-native IM bindings first so notifications reach Feishu / plugins.
	var fallback *domain.Binding
	for i := range bindings {
		b := &bindings[i]
		if !b.Enabled {
			continue
		}
		if b.ProviderID == domain.ProviderSohaNative {
			fallback = b
			continue
		}
		if _, ok := s.registry.Get(b.ProviderID); ok {
			return s.resolveBinding(ctx, b.ID)
		}
	}
	if fallback != nil {
		return s.resolveBinding(ctx, fallback.ID)
	}
	return domain.Binding{}, nil, domain.BindingContext{}, nil
}
