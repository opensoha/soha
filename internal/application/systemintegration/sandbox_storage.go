package systemintegration

import (
	"context"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	"github.com/opensoha/soha/contracts/plugins/storagedriver"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domain "github.com/opensoha/soha/internal/domain/systemintegration"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

// SandboxStorageConnections scopes plugin.view to connections owned by the
// active sandbox driver. The caller supplies the driver from its verified manifest.
type SandboxStorageConnections struct {
	service  *Service
	driverID string
}

func (s *Service) SandboxStorageConnections(driverID string) SandboxStorageConnections {
	return SandboxStorageConnections{service: s, driverID: driverID}
}

func (c SandboxStorageConnections) Get(ctx context.Context, actor domainidentity.Principal, id string) (sohaapi.SystemIntegration, error) {
	item, err := c.get(ctx, actor, id)
	if err != nil {
		return sohaapi.SystemIntegration{}, err
	}
	return publicIntegration(item), nil
}

func (c SandboxStorageConnections) ResolveStorageDriver(ctx context.Context, actor domainidentity.Principal, id string) (storagedriver.Driver, storagedriver.Binding, error) {
	item, err := c.get(ctx, actor, id)
	if err != nil {
		return nil, storagedriver.Binding{}, err
	}
	if !item.Enabled {
		return nil, storagedriver.Binding{}, apperrors.ErrServiceUnavailable
	}
	return c.service.resolveDriverBinding(ctx, actor, item)
}

func (c SandboxStorageConnections) get(ctx context.Context, actor domainidentity.Principal, id string) (domain.Integration, error) {
	if err := c.service.authorize(ctx, actor, appaccess.PermPluginView); err != nil {
		return domain.Integration{}, err
	}
	item, err := c.service.repo.Get(ctx, id)
	if err != nil {
		return domain.Integration{}, err
	}
	if c.driverID == "" || c.driverID == domain.ProviderS3 || item.Category != domain.CategoryStorage || item.ProviderType != c.driverID {
		return domain.Integration{}, apperrors.ErrNotFound
	}
	return item, nil
}
