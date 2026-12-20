package portalinbox

import (
	"context"
	"fmt"
	"strings"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainportalinbox "github.com/opensoha/soha/internal/domain/portalinbox"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type sourceBinding struct {
	category  domainportalinbox.Category
	moduleKey string
	list      func(context.Context, domainidentity.Principal) ([]domainportalinbox.Item, error)
	decide    func(context.Context, domainidentity.Principal, string, string, domainportalinbox.DecisionInput) (domainportalinbox.DecisionResult, error)
}

func (s *Service) authorize(ctx context.Context, principal domainidentity.Principal) error {
	if principal.UserID == "" {
		return apperrors.ErrUnauthorized
	}
	return appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermIdentityPortalView)
}

func (s *Service) moduleStatus(moduleKey string) (bool, string) {
	if strings.TrimSpace(moduleKey) == "" || s.moduleEnabled == nil {
		return true, ""
	}
	return s.moduleEnabled(moduleKey)
}

func (s *Service) bindings() []sourceBinding {
	return []sourceBinding{
		{
			category:  domainportalinbox.CategoryDelivery,
			moduleKey: ModuleKeyDelivery,
			list:      s.listDelivery,
			decide:    s.decideDelivery,
		},
		{
			category:  domainportalinbox.CategoryAppHosting,
			moduleKey: ModuleKeyAppHosting,
			list:      s.listAppHosting,
			decide:    s.decideAppHosting,
		},
		{
			category:  domainportalinbox.CategoryNetworkAccess,
			moduleKey: ModuleKeyNetworkAccess,
			list:      s.listNetworkAccess,
			decide:    s.decideNetworkAccess,
		},
		{
			category:  domainportalinbox.CategoryHeya,
			moduleKey: ModuleKeyHeya,
			list:      s.listHeya,
			decide:    s.decideHeya,
		},
		{
			category:  domainportalinbox.CategoryAIGateway,
			moduleKey: ModuleKeyAIGateway,
			list:      s.listAIGateway,
			decide:    s.decideAIGateway,
		},
		{
			category:  domainportalinbox.CategoryAsset,
			moduleKey: ModuleKeyAsset,
			list:      s.listAsset,
			decide:    s.decideAsset,
		},
	}
}

func (s *Service) bindingForSubKind(subKind string) (sourceBinding, bool) {
	category, ok := domainportalinbox.CategoryForSubKind(subKind)
	if !ok {
		return sourceBinding{}, false
	}
	for _, binding := range s.bindings() {
		if binding.category == category {
			return binding, true
		}
	}
	return sourceBinding{}, false
}

func (s *Service) listDelivery(ctx context.Context, principal domainidentity.Principal) ([]domainportalinbox.Item, error) {
	if s == nil || s.delivery == nil {
		return nil, nil
	}
	return s.delivery.ListDeliveryItems(ctx, principal)
}

func (s *Service) decideDelivery(ctx context.Context, principal domainidentity.Principal, subKind, sourceID string, input domainportalinbox.DecisionInput) (domainportalinbox.DecisionResult, error) {
	if s == nil || s.delivery == nil {
		return domainportalinbox.DecisionResult{}, unavailableSource("delivery")
	}
	return s.delivery.DecideDelivery(ctx, principal, subKind, sourceID, input)
}

func (s *Service) listAppHosting(ctx context.Context, principal domainidentity.Principal) ([]domainportalinbox.Item, error) {
	if s == nil || s.appHosting == nil {
		return nil, nil
	}
	return s.appHosting.ListAppHostingItems(ctx, principal)
}

func (s *Service) decideAppHosting(ctx context.Context, principal domainidentity.Principal, subKind, sourceID string, input domainportalinbox.DecisionInput) (domainportalinbox.DecisionResult, error) {
	if s == nil || s.appHosting == nil {
		return domainportalinbox.DecisionResult{}, unavailableSource("app hosting")
	}
	return s.appHosting.DecideAppHosting(ctx, principal, subKind, sourceID, input)
}

func (s *Service) listNetworkAccess(ctx context.Context, principal domainidentity.Principal) ([]domainportalinbox.Item, error) {
	if s == nil || s.networkAccess == nil {
		return nil, nil
	}
	return s.networkAccess.ListNetworkAccessItems(ctx, principal)
}

func (s *Service) decideNetworkAccess(ctx context.Context, principal domainidentity.Principal, subKind, sourceID string, input domainportalinbox.DecisionInput) (domainportalinbox.DecisionResult, error) {
	if s == nil || s.networkAccess == nil {
		return domainportalinbox.DecisionResult{}, unavailableSource("network access")
	}
	return s.networkAccess.DecideNetworkAccess(ctx, principal, subKind, sourceID, input)
}

func (s *Service) listHeya(ctx context.Context, principal domainidentity.Principal) ([]domainportalinbox.Item, error) {
	if s == nil || s.heya == nil {
		return nil, nil
	}
	return s.heya.ListHeyaItems(ctx, principal)
}

func (s *Service) decideHeya(ctx context.Context, principal domainidentity.Principal, subKind, sourceID string, input domainportalinbox.DecisionInput) (domainportalinbox.DecisionResult, error) {
	if s == nil || s.heya == nil {
		return domainportalinbox.DecisionResult{}, unavailableSource("heya")
	}
	return s.heya.DecideHeya(ctx, principal, subKind, sourceID, input)
}

func (s *Service) listAIGateway(ctx context.Context, principal domainidentity.Principal) ([]domainportalinbox.Item, error) {
	if s == nil || s.aiGateway == nil {
		return nil, nil
	}
	return s.aiGateway.ListAIGatewayItems(ctx, principal)
}

func (s *Service) decideAIGateway(ctx context.Context, principal domainidentity.Principal, subKind, sourceID string, input domainportalinbox.DecisionInput) (domainportalinbox.DecisionResult, error) {
	if s == nil || s.aiGateway == nil {
		return domainportalinbox.DecisionResult{}, unavailableSource("ai gateway")
	}
	return s.aiGateway.DecideAIGateway(ctx, principal, subKind, sourceID, input)
}

func (s *Service) listAsset(ctx context.Context, principal domainidentity.Principal) ([]domainportalinbox.Item, error) {
	if s == nil || s.asset == nil {
		return nil, nil
	}
	return s.asset.ListAssetItems(ctx, principal)
}

func (s *Service) decideAsset(ctx context.Context, principal domainidentity.Principal, subKind, sourceID string, input domainportalinbox.DecisionInput) (domainportalinbox.DecisionResult, error) {
	if s == nil || s.asset == nil {
		return domainportalinbox.DecisionResult{}, unavailableSource("asset")
	}
	return s.asset.DecideAsset(ctx, principal, subKind, sourceID, input)
}

func unavailableSource(name string) error {
	return fmt.Errorf("%w: %s inbox source is unavailable", apperrors.ErrServiceUnavailable, name)
}
