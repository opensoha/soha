package access

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	contractauth "github.com/opensoha/soha/contracts/auth"
	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

var (
	permissionCatalogOnce sync.Once
	permissionCatalog     sohaapi.PermissionCatalog
	permissionCatalogErr  error
)

func loadPermissionCatalog() (sohaapi.PermissionCatalog, error) {
	permissionCatalogOnce.Do(func() {
		permissionCatalogErr = json.Unmarshal(contractauth.PermissionCatalogJSON(), &permissionCatalog)
		if permissionCatalogErr != nil {
			permissionCatalogErr = fmt.Errorf("decode embedded permission catalog: %w", permissionCatalogErr)
		}
	})
	return permissionCatalog, permissionCatalogErr
}

func permissionDefinition(permissionKey string) (sohaapi.PermissionDefinition, bool, error) {
	catalog, err := loadPermissionCatalog()
	if err != nil {
		return sohaapi.PermissionDefinition{}, false, err
	}
	permissionKey = strings.TrimSpace(permissionKey)
	for _, definition := range catalog.Permissions {
		if definition.Key == permissionKey {
			return definition, true, nil
		}
	}
	return sohaapi.PermissionDefinition{}, false, nil
}

func IsActiveAssignablePermission(permissionKey string) bool {
	definition, found, err := permissionDefinition(permissionKey)
	return err == nil && found && definition.Status == sohaapi.PermissionStatusActive && definition.Assignable
}

func CanonicalAssignablePermissionKeys(permissionKeys []string) ([]string, error) {
	catalog, err := loadPermissionCatalog()
	if err != nil {
		return nil, err
	}
	normalized := normalizePermissionKeys(permissionKeys)
	for _, key := range normalized {
		known := false
		for _, definition := range catalog.Permissions {
			if definition.Key == key {
				known = true
				if definition.Status != sohaapi.PermissionStatusActive || !definition.Assignable {
					return nil, fmt.Errorf("%w: permission key %q is not assignable", apperrors.ErrInvalidArgument, key)
				}
				break
			}
		}
		if !known {
			return nil, fmt.Errorf("%w: unknown permission key %q", apperrors.ErrInvalidArgument, key)
		}
	}
	return normalized, nil
}
