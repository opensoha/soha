package access

import (
	"slices"
	"testing"
)

func TestAssistantVisitsOrganizationPermissionRequiresExplicitGrant(t *testing.T) {
	for role, permissions := range defaultRolePermissions() {
		if slices.Contains(permissions, PermSpaceMapAssistantVisitsViewAll) {
			t.Errorf("default role %s implicitly grants organization visit reads", role)
		}
	}
	keys, err := CanonicalAssignablePermissionKeys([]string{PermSpaceMapAssistantVisitsViewAll})
	if err != nil || !slices.Equal(keys, []string{PermSpaceMapAssistantVisitsViewAll}) {
		t.Fatalf("exact grant unavailable: %v, %v", keys, err)
	}
}
