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

const (
	ModuleKeyDelivery      = "delivery"
	ModuleKeyAppHosting    = "appHosting"
	ModuleKeyNetworkAccess = "security"
	ModuleKeyHeya          = "ai"
	ModuleKeyAIGateway     = "aiGateway"
	ModuleKeyAsset         = "asset"
)

type DeliverySourcePort interface {
	ListDeliveryItems(ctx context.Context, principal domainidentity.Principal) ([]domainportalinbox.Item, error)
	DecideDelivery(ctx context.Context, principal domainidentity.Principal, subKind, sourceID string, input domainportalinbox.DecisionInput) (domainportalinbox.DecisionResult, error)
}

// Adapters must not expose approve/reject on the requester's own item.
type AppHostingSourcePort interface {
	ListAppHostingItems(ctx context.Context, principal domainidentity.Principal) ([]domainportalinbox.Item, error)
	DecideAppHosting(ctx context.Context, principal domainidentity.Principal, subKind, sourceID string, input domainportalinbox.DecisionInput) (domainportalinbox.DecisionResult, error)
}

type NetworkAccessSourcePort interface {
	ListNetworkAccessItems(ctx context.Context, principal domainidentity.Principal) ([]domainportalinbox.Item, error)
	DecideNetworkAccess(ctx context.Context, principal domainidentity.Principal, subKind, sourceID string, input domainportalinbox.DecisionInput) (domainportalinbox.DecisionResult, error)
}

type HeyaSourcePort interface {
	ListHeyaItems(ctx context.Context, principal domainidentity.Principal) ([]domainportalinbox.Item, error)
	DecideHeya(ctx context.Context, principal domainidentity.Principal, subKind, sourceID string, input domainportalinbox.DecisionInput) (domainportalinbox.DecisionResult, error)
}

type AIGatewaySourcePort interface {
	ListAIGatewayItems(ctx context.Context, principal domainidentity.Principal) ([]domainportalinbox.Item, error)
	DecideAIGateway(ctx context.Context, principal domainidentity.Principal, subKind, sourceID string, input domainportalinbox.DecisionInput) (domainportalinbox.DecisionResult, error)
}

type AssetSourcePort interface {
	ListAssetItems(ctx context.Context, principal domainidentity.Principal) ([]domainportalinbox.Item, error)
	DecideAsset(ctx context.Context, principal domainidentity.Principal, subKind, sourceID string, input domainportalinbox.DecisionInput) (domainportalinbox.DecisionResult, error)
}

type AuditRecorder interface {
	Record(ctx context.Context, entry domainaudit.Entry) error
}

// A nil checker treats every module as enabled.
type ModuleEnabledChecker func(moduleKey string) (bool, string)

type Service struct {
	delivery          DeliverySourcePort
	appHosting        AppHostingSourcePort
	networkAccess     NetworkAccessSourcePort
	heya              HeyaSourcePort
	heyaDecisionItems func(context.Context, domainidentity.Principal, string) ([]domainportalinbox.Item, error)
	aiGateway         AIGatewaySourcePort
	asset             AssetSourcePort
	permissions       *appaccess.PermissionResolver
	audit             AuditRecorder
	moduleEnabled     ModuleEnabledChecker
	clock             func() time.Time
}

type Option func(*Service)

// A nil permission resolver fails closed on every request.
func New(resolver *appaccess.PermissionResolver, opts ...Option) *Service {
	service := &Service{permissions: resolver}
	for _, opt := range opts {
		if opt != nil {
			opt(service)
		}
	}
	return service
}

func WithDeliverySource(port DeliverySourcePort) Option {
	return func(service *Service) { service.SetDeliverySource(port) }
}

func WithAppHostingSource(port AppHostingSourcePort) Option {
	return func(service *Service) { service.SetAppHostingSource(port) }
}

func WithNetworkAccessSource(port NetworkAccessSourcePort) Option {
	return func(service *Service) { service.SetNetworkAccessSource(port) }
}

func WithHeyaSource(port HeyaSourcePort) Option {
	return func(service *Service) { service.SetHeyaSource(port) }
}

func WithHeyaDecisionItems(list func(context.Context, domainidentity.Principal, string) ([]domainportalinbox.Item, error)) Option {
	return func(service *Service) { service.heyaDecisionItems = list }
}

func WithAIGatewaySource(port AIGatewaySourcePort) Option {
	return func(service *Service) { service.SetAIGatewaySource(port) }
}

func WithAssetSource(port AssetSourcePort) Option {
	return func(service *Service) { service.SetAssetSource(port) }
}

func WithAuditRecorder(recorder AuditRecorder) Option {
	return func(service *Service) { service.SetAuditRecorder(recorder) }
}

func WithModuleEnabledChecker(checker ModuleEnabledChecker) Option {
	return func(service *Service) { service.SetModuleEnabledChecker(checker) }
}

func WithClock(clock func() time.Time) Option {
	return func(service *Service) {
		if clock != nil {
			service.clock = clock
		}
	}
}

func (s *Service) SetDeliverySource(port DeliverySourcePort) {
	if s == nil {
		return
	}
	s.delivery = cleanPort(port)
}

func (s *Service) SetAppHostingSource(port AppHostingSourcePort) {
	if s == nil {
		return
	}
	s.appHosting = cleanPort(port)
}

func (s *Service) SetNetworkAccessSource(port NetworkAccessSourcePort) {
	if s == nil {
		return
	}
	s.networkAccess = cleanPort(port)
}

func (s *Service) SetHeyaSource(port HeyaSourcePort) {
	if s == nil {
		return
	}
	s.heya = cleanPort(port)
}

func (s *Service) SetAIGatewaySource(port AIGatewaySourcePort) {
	if s == nil {
		return
	}
	s.aiGateway = cleanPort(port)
}

func (s *Service) SetAssetSource(port AssetSourcePort) {
	if s == nil {
		return
	}
	s.asset = cleanPort(port)
}

func (s *Service) SetAuditRecorder(recorder AuditRecorder) {
	if s == nil {
		return
	}
	s.audit = cleanPort(recorder)
}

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
