package bootstrap

import (
	"context"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	repocatalog "github.com/opensoha/soha/internal/repository/catalog"
)

type manifestFloorPolicyAdapter struct {
	catalog *repocatalog.Repository
}

func (a manifestFloorPolicyAdapter) EffectiveFloorPolicyForBinding(ctx context.Context, applicationEnvironmentID string) (sohaapi.DeliveryFloorPolicy, error) {
	binding, err := a.catalog.GetApplicationEnvironment(ctx, applicationEnvironmentID)
	if err != nil {
		return sohaapi.DeliveryFloorPolicy{}, err
	}
	env, err := a.catalog.GetEnvironment(ctx, binding.EnvironmentID)
	if err != nil {
		return sohaapi.DeliveryFloorPolicy{}, err
	}
	return domaincatalog.EffectiveFloorPolicy(env, binding), nil
}
