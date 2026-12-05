package access

import "testing"

func TestDefaultRolePermissionsForHighRiskKubernetesResources(t *testing.T) {
	SetRolePermissionMatrix(nil)
	permissions := []string{
		PlatformActionPermission("", "Node", "create"),
		PlatformActionPermission("access-control", "ClusterRole", "create"),
		PermPlatformRBACEscalate,
		PermPlatformRBACBind,
		ManagedActionPermission(PermPlatformNamespacesManage, "create"),
		PlatformActionPermission("extensions", "CRD", "create"),
		PlatformActionPermission("configuration", "MutatingWebhookConfiguration", "create"),
		PlatformActionPermission("storage", "StorageClass", "create"),
	}
	for _, permission := range permissions {
		if !HasPermission([]string{"admin"}, permission) {
			t.Errorf("admin should include %s", permission)
		}
		for _, role := range []string{"ops", "developer", "tester", "readonly", "auditor"} {
			if HasPermission([]string{role}, permission) {
				t.Errorf("%s must not receive high-risk permission %s by default", role, permission)
			}
		}
	}
}
