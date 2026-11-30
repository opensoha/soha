// Package portalinbox aggregates the provider portal's cross-module pending
// approvals into one authorized, resilient inbox. It owns orchestration and
// policy; concrete module adapters are injected through narrow ports.
package portalinbox

import (
	"context"
	"reflect"
	"time"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainportalinbox "github.com/opensoha/soha/internal/domain/portalinbox"
)

// Module keys used to ask the runtime whether a source is enabled. Adapters
// map these to the configured module toggles.
const (
	ModuleKeyDelivery      = "delivery"
	ModuleKeyAppHosting    = "appHosting"
	ModuleKeyNetworkAccess = "security"
	ModuleKeyHeya          = "ai"
	ModuleKeyAIGateway     = "aiGateway"
)

// DeliverySourcePort exposes delivery workflow run and plan approvals.
// Adapters should map delivery_workflow items to workflow-run approve/reject and
// delivery_plan items to delivery-plan approve/reject, forwarding the reason as
// the owning module's review comment.
type DeliverySourcePort interface {
	ListDeliveryItems(ctx context.Context, principal domainidentity.Principal) ([]domainportalinbox.Item, error)
	DecideDelivery(ctx context.Context, principal domainidentity.Principal, subKind, sourceID string, input domainportalinbox.DecisionInput) (domainportalinbox.DecisionResult, error)
}

// AppHostingSourcePort exposes hosted application visibility approvals.
// Adapters delegate approve/reject to ApproveVisibilityApproval and
// RejectVisibilityApproval, and must not expose approve/reject on the requester's
// own item.
type AppHostingSourcePort interface {
	ListAppHostingItems(ctx context.Context, principal domainidentity.Principal) ([]domainportalinbox.Item, error)
	DecideAppHosting(ctx context.Context, principal domainidentity.Principal, subKind, sourceID string, input domainportalinbox.DecisionInput) (domainportalinbox.DecisionResult, error)
}

// NetworkAccessSourcePort exposes admission, quarantine and device restore
// decisions. Approve restores or grants access; reject denies or dismisses the
// event with a reason.
type NetworkAccessSourcePort interface {
	ListNetworkAccessItems(ctx context.Context, principal domainidentity.Principal) ([]domainportalinbox.Item, error)
	DecideNetworkAccess(ctx context.Context, principal domainidentity.Principal, subKind, sourceID string, input domainportalinbox.DecisionInput) (domainportalinbox.DecisionResult, error)
}

// HeyaSourcePort exposes Heya inquiries, delegations, asset reviews and
// personal agent access requests. Adapters dispatch replies to inquiries,
// approve/reject to delegations, digest-bound reviews to asset review, and
// approve/reject to personal agent access.
type HeyaSourcePort interface {
	ListHeyaItems(ctx context.Context, principal domainidentity.Principal) ([]domainportalinbox.Item, error)
	DecideHeya(ctx context.Context, principal domainidentity.Principal, subKind, sourceID string, input domainportalinbox.DecisionInput) (domainportalinbox.DecisionResult, error)
}

// AIGatewaySourcePort exposes AI Gateway approval requests. Adapters delegate
// approve/reject to the gateway approval decision handler.
type AIGatewaySourcePort interface {
	ListAIGatewayItems(ctx context.Context, principal domainidentity.Principal) ([]domainportalinbox.Item, error)
	DecideAIGateway(ctx context.Context, principal domainidentity.Principal, subKind, sourceID string, input domainportalinbox.DecisionInput) (domainportalinbox.DecisionResult, error)
}

// AuditRecorder persists a successful decision audit entry. It is deliberately
// narrow so adapters can bind the existing audit service directly.
type AuditRecorder interface {
	Record(ctx context.Context, entry domainaudit.Entry) error
}

// ModuleEnabledChecker reports whether a module is enabled and, when disabled,
// an operator-facing reason. A nil checker treats every module as enabled.
type ModuleEnabledChecker func(moduleKey string) (bool, string)

// Service aggregates inbox sources for the provider portal.
type Service struct {
	delivery          DeliverySourcePort
	appHosting        AppHostingSourcePort
	networkAccess     NetworkAccessSourcePort
	heya              HeyaSourcePort
	heyaDecisionItems func(context.Context, domainidentity.Principal, string) ([]domainportalinbox.Item, error)
	aiGateway         AIGatewaySourcePort
	permissions       *appaccess.PermissionResolver
	audit             AuditRecorder
	moduleEnabled     ModuleEnabledChecker
	clock             func() time.Time
}

// Option applies an optional service dependency.
type Option func(*Service)

// New builds an inbox service. The permission resolver is mandatory; a nil
// resolver fails closed on every request.
func New(resolver *appaccess.PermissionResolver, opts ...Option) *Service {
	service := &Service{permissions: resolver}
	for _, opt := range opts {
		if opt != nil {
			opt(service)
		}
	}
	return service
}

// WithDeliverySource binds the delivery source adapter.
func WithDeliverySource(port DeliverySourcePort) Option {
	return func(service *Service) { service.SetDeliverySource(port) }
}

// WithAppHostingSource binds the app hosting source adapter.
func WithAppHostingSource(port AppHostingSourcePort) Option {
	return func(service *Service) { service.SetAppHostingSource(port) }
}

// WithNetworkAccessSource binds the network access source adapter.
func WithNetworkAccessSource(port NetworkAccessSourcePort) Option {
	return func(service *Service) { service.SetNetworkAccessSource(port) }
}

// WithHeyaSource binds the Heya source adapter.
func WithHeyaSource(port HeyaSourcePort) Option {
	return func(service *Service) { service.SetHeyaSource(port) }
}

// WithHeyaDecisionItems scopes decision lookup to the requested Heya capability.
func WithHeyaDecisionItems(list func(context.Context, domainidentity.Principal, string) ([]domainportalinbox.Item, error)) Option {
	return func(service *Service) { service.heyaDecisionItems = list }
}

// WithAIGatewaySource binds the AI Gateway source adapter.
func WithAIGatewaySource(port AIGatewaySourcePort) Option {
	return func(service *Service) { service.SetAIGatewaySource(port) }
}

// WithAuditRecorder binds the decision audit adapter.
func WithAuditRecorder(recorder AuditRecorder) Option {
	return func(service *Service) { service.SetAuditRecorder(recorder) }
}

// WithModuleEnabledChecker binds the module availability probe.
func WithModuleEnabledChecker(checker ModuleEnabledChecker) Option {
	return func(service *Service) { service.SetModuleEnabledChecker(checker) }
}

// WithClock overrides time for deterministic tests.
func WithClock(clock func() time.Time) Option {
	return func(service *Service) {
		if clock != nil {
			service.clock = clock
		}
	}
}

// SetDeliverySource assigns the delivery adapter, ignoring typed nils.
func (s *Service) SetDeliverySource(port DeliverySourcePort) {
	if s == nil {
		return
	}
	s.delivery = cleanPort(port)
}

// SetAppHostingSource assigns the app hosting adapter, ignoring typed nils.
func (s *Service) SetAppHostingSource(port AppHostingSourcePort) {
	if s == nil {
		return
	}
	s.appHosting = cleanPort(port)
}

// SetNetworkAccessSource assigns the network access adapter, ignoring typed nils.
func (s *Service) SetNetworkAccessSource(port NetworkAccessSourcePort) {
	if s == nil {
		return
	}
	s.networkAccess = cleanPort(port)
}

// SetHeyaSource assigns the Heya adapter, ignoring typed nils.
func (s *Service) SetHeyaSource(port HeyaSourcePort) {
	if s == nil {
		return
	}
	s.heya = cleanPort(port)
}

// SetAIGatewaySource assigns the AI Gateway adapter, ignoring typed nils.
func (s *Service) SetAIGatewaySource(port AIGatewaySourcePort) {
	if s == nil {
		return
	}
	s.aiGateway = cleanPort(port)
}

// SetAuditRecorder assigns the audit adapter, ignoring typed nils.
func (s *Service) SetAuditRecorder(recorder AuditRecorder) {
	if s == nil {
		return
	}
	s.audit = cleanPort(recorder)
}

// SetModuleEnabledChecker assigns the module availability probe.
func (s *Service) SetModuleEnabledChecker(checker ModuleEnabledChecker) {
	if s == nil {
		return
	}
	s.moduleEnabled = checker
}

func cleanPort[T any](port T) T {
	if isNilPort(port) {
		var zero T
		return zero
	}
	return port
}

func isNilPort(value any) bool {
	if value == nil {
		return true
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Slice, reflect.Map, reflect.Func, reflect.Chan:
		return rv.IsNil()
	default:
		return false
	}
}

func (s *Service) now() time.Time {
	if s != nil && s.clock != nil {
		return s.clock()
	}
	return time.Now().UTC()
}
