package access

import (
	"context"
	"slices"
	"testing"

	domainaccess "github.com/opensoha/soha/internal/domain/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainmenu "github.com/opensoha/soha/internal/domain/menu"
)

type stubPolicyCatalogReader struct {
	roles []domainaccess.RoleRecord
}

func (s stubPolicyCatalogReader) ListPolicies(context.Context) ([]domainaccess.Policy, error) {
	return nil, nil
}

func (s stubPolicyCatalogReader) ListRoles(context.Context) ([]domainaccess.RoleRecord, error) {
	return s.roles, nil
}

type stubRolePermissionReader struct {
	matrix map[string][]string
}

func (s stubRolePermissionReader) ListRolePermissions(context.Context) (map[string][]string, error) {
	return s.matrix, nil
}

type stubVisibleMenuReader struct{}

func (stubVisibleMenuReader) ListVisible(context.Context, domainidentity.Principal) ([]domainmenu.Record, error) {
	return []domainmenu.Record{
		{ID: "dashboard", Path: "/"},
		{ID: "access", Path: "/access"},
	}, nil
}

func TestPermissionSnapshotUsesPersistedRolePermissionKeys(t *testing.T) {
	SetRolePermissionMatrix(nil)
	catalog := NewCatalog(nil, stubPolicyCatalogReader{}, nil, stubVisibleMenuReader{}, NewPermissionResolver(stubRolePermissionReader{
		matrix: map[string][]string{
			"custom-role": {
				PermAccessUsersView,
				"access.scope-grants.create",
				"access.scope-grants.update",
				"access.scope-grants.delete",
			},
		},
	}))

	snapshot, err := catalog.PermissionSnapshot(context.Background(), domainidentity.Principal{
		Roles: []string{"custom-role"},
	})
	if err != nil {
		t.Fatalf("PermissionSnapshot returned error: %v", err)
	}
	for _, permissionKey := range []string{
		PermAccessUsersView,
		"access.scope-grants.create",
		"access.scope-grants.update",
		"access.scope-grants.delete",
	} {
		if !slices.Contains(snapshot.PermissionKeys, permissionKey) {
			t.Fatalf("PermissionKeys = %v, want effective permission %q", snapshot.PermissionKeys, permissionKey)
		}
	}
	if !HasPermission([]string{"custom-role"}, "access.scope-grants.create") {
		t.Fatalf("HasPermission should use runtime role permission matrix for custom roles")
	}
	if len(snapshot.VisibleMenuIDs) != 2 {
		t.Fatalf("VisibleMenuIDs = %v, want 2 entries", snapshot.VisibleMenuIDs)
	}
}

func TestCatalogListUsersRequiresAccessUsersViewPermission(t *testing.T) {
	SetRolePermissionMatrix(nil)
	catalog := NewCatalog(nil, stubPolicyCatalogReader{}, nil, nil, NewPermissionResolver(stubRolePermissionReader{
		matrix: map[string][]string{
			"custom-role": {PermAccessRolesView},
		},
	}))

	_, err := catalog.ListUsers(context.Background(), domainidentity.Principal{Roles: []string{"custom-role"}})
	if err == nil {
		t.Fatalf("ListUsers error = nil, want access denied")
	}
}

func TestCatalogReturnsPermissionCatalogAndRoleDetail(t *testing.T) {
	catalog := NewCatalog(nil, stubPolicyCatalogReader{roles: []domainaccess.RoleRecord{{ID: "role-1", Name: "Role 1"}}}, nil, nil, NewPermissionResolver(stubRolePermissionReader{
		matrix: map[string][]string{"reader": {PermAccessRolesView}},
	}))
	principal := domainidentity.Principal{Roles: []string{"reader"}}

	permissions, err := catalog.PermissionCatalog(context.Background(), principal)
	if err != nil || len(permissions.Permissions) == 0 {
		t.Fatalf("PermissionCatalog = %#v, err=%v", permissions, err)
	}
	role, err := catalog.GetRole(context.Background(), principal, "role-1")
	if err != nil || role.ID != "role-1" {
		t.Fatalf("GetRole = %#v, err=%v", role, err)
	}
}

func TestPermissionSnapshotFailsClosedWithoutRuntimeResolver(t *testing.T) {
	SetRolePermissionMatrix(nil)
	catalog := NewCatalog(nil, stubPolicyCatalogReader{}, nil, nil, nil)

	_, err := catalog.PermissionSnapshot(context.Background(), domainidentity.Principal{
		Roles: []string{"admin"},
	})
	if err == nil {
		t.Fatalf("PermissionSnapshot error = nil, want runtime resolver failure")
	}
}

func TestCatalogListUsersFailsClosedWithoutRuntimeResolver(t *testing.T) {
	SetRolePermissionMatrix(nil)
	catalog := NewCatalog(nil, stubPolicyCatalogReader{}, nil, nil, nil)

	_, err := catalog.ListUsers(context.Background(), domainidentity.Principal{Roles: []string{"admin"}})
	if err == nil {
		t.Fatalf("ListUsers error = nil, want runtime resolver failure")
	}
}

func TestDefaultRolePermissionsIncludeIndependentWorkbenchEntries(t *testing.T) {
	SetRolePermissionMatrix(nil)

	allEntries := []string{
		PermWorkbenchAIView,
		PermWorkbenchComputeView,
		PermWorkbenchDeliveryView,
		PermWorkbenchHomeView,
		PermWorkbenchMonitoringView,
		PermWorkbenchPlatformView,
		PermWorkbenchSecurityView,
		PermWorkbenchSettingsView,
	}
	for _, role := range []string{"admin", "ops", "developer", "readonly"} {
		for _, permission := range allEntries {
			if !HasPermission([]string{role}, permission) {
				t.Fatalf("%s role should include %s", role, permission)
			}
			if !IsActiveAssignablePermission(permission) {
				t.Fatalf("%s should be active and assignable", permission)
			}
		}
	}
	for _, permission := range []string{PermWorkbenchHomeView, PermWorkbenchDeliveryView} {
		if !HasPermission([]string{"tester"}, permission) {
			t.Fatalf("tester role should include %s", permission)
		}
	}
	for _, permission := range []string{PermWorkbenchPlatformView, PermWorkbenchComputeView, PermWorkbenchAIView} {
		if HasPermission([]string{"tester"}, permission) {
			t.Fatalf("tester role should not include %s", permission)
		}
	}
	for _, permission := range []string{
		PermWorkbenchHomeView,
		PermWorkbenchMonitoringView,
		PermWorkbenchPlatformView,
		PermWorkbenchSecurityView,
		PermWorkbenchSettingsView,
	} {
		if !HasPermission([]string{"auditor"}, permission) {
			t.Fatalf("auditor role should include %s", permission)
		}
	}
	for _, permission := range []string{PermWorkbenchComputeView, PermWorkbenchDeliveryView, PermWorkbenchAIView} {
		if HasPermission([]string{"auditor"}, permission) {
			t.Fatalf("auditor role should not include %s", permission)
		}
	}
}

func TestDefaultRolePermissionsDeliveryWorkbenchRoles(t *testing.T) {
	SetRolePermissionMatrix(nil)

	for _, permission := range []string{
		PermWorkbenchDeliveryView,
		PermWorkspaceApplicationView,
		PermDeliveryApplicationsView,
		PermDeliveryApplicationServicesView,
		PermDeliveryApplicationEnvView,
		PermDeliveryReleaseBundlesView,
		PermDeliveryExecutionTasksView,
	} {
		if !HasPermission([]string{"tester"}, permission) {
			t.Fatalf("tester role should include %s", permission)
		}
	}

	for _, permission := range []string{
		PermWorkbenchDeliveryView,
		PermWorkspaceApplicationView,
		PermDeliveryApplicationsView,
		PermDeliveryApplicationServicesView,
		PermDeliveryApplicationEnvView,
		PermDeliveryReleaseBundlesView,
		PermDeliveryExecutionTasksView,
		PermDeliveryReleaseBoardView,
		PermDeliveryWorkflowsView,
		PermDeliveryReleasesView,
	} {
		if !HasPermission([]string{"readonly"}, permission) {
			t.Fatalf("readonly role should include %s", permission)
		}
	}

	for _, role := range []string{"tester", "readonly"} {
		for _, permission := range []string{
			PermDeliveryApplicationsCreate,
			PermDeliveryApplicationsUpdate,
			PermDeliveryApplicationsDelete,
			PermDeliveryApplicationServicesManage,
			PermDeliveryApplicationEnvManage,
			PermDeliveryBuildTemplatesManage,
			PermDeliveryWorkflowTemplatesManage,
			PermDeliveryRegistriesManage,
			PermDeliveryBuildsTrigger,
			PermDeliveryWorkflowsTrigger,
			PermDeliveryReleasesTrigger,
			PermPlatformDeploymentRollback,
		} {
			if HasPermission([]string{role}, permission) {
				t.Fatalf("%s role should not include %s", role, permission)
			}
		}
	}
}

func TestDefaultRolePermissionsAIGateway(t *testing.T) {
	assertDefaultGatewayRolePermissions(t, PermAIGatewayView, PermAIGatewayInvoke, ManagedActionPermission(PermAIGatewayPoliciesManage, "create"))
}

func TestDefaultRolePermissionsAIGatewayRelay(t *testing.T) {
	assertDefaultGatewayRolePermissions(t, PermAIGatewayRelayView, PermAIGatewayRelayInvoke, ManagedActionPermission(PermAIGatewayRelayManage, "create"))
}

func assertDefaultGatewayRolePermissions(t *testing.T, view, invoke, manage string) {
	t.Helper()
	SetRolePermissionMatrix(nil)

	for _, permission := range []string{view, invoke, manage} {
		for _, role := range []string{"admin", "ops"} {
			if !HasPermission([]string{role}, permission) {
				t.Fatalf("%s role should include %s", role, permission)
			}
		}
	}
	for _, permission := range []string{view, invoke} {
		if !HasPermission([]string{"developer"}, permission) {
			t.Fatalf("developer role should include %s", permission)
		}
	}
	if HasPermission([]string{"developer"}, manage) {
		t.Fatalf("developer role should not include %s", manage)
	}
	if !HasPermission([]string{"readonly"}, view) {
		t.Fatalf("readonly role should include %s", view)
	}
	for _, permission := range []string{invoke, manage} {
		if HasPermission([]string{"readonly"}, permission) {
			t.Fatalf("readonly role should not include %s", permission)
		}
	}
	for _, permission := range []string{view, invoke, manage} {
		if HasPermission([]string{"auditor"}, permission) {
			t.Fatalf("auditor role should not include %s", permission)
		}
	}
}

func TestDefaultRolePermissionsPlugins(t *testing.T) {
	SetRolePermissionMatrix(nil)

	for _, permission := range []string{PermPluginView, PermPluginInstall, PermPluginConfigure, PermPluginLifecycle, PermPluginUpgrade, PermPluginRemove, PermPluginConfigureSecrets} {
		if !HasPermission([]string{"admin"}, permission) {
			t.Fatalf("admin role should include %s", permission)
		}
	}
	for _, permission := range []string{PermPluginView, PermPluginInstall, PermPluginConfigure, PermPluginLifecycle, PermPluginUpgrade, PermPluginRemove, PermPluginConfigureSecrets} {
		if !HasPermission([]string{"ops"}, permission) {
			t.Fatalf("ops role should include %s", permission)
		}
	}
	for _, role := range []string{"developer", "readonly", "auditor"} {
		if !HasPermission([]string{role}, PermPluginView) {
			t.Fatalf("%s role should include %s", role, PermPluginView)
		}
		for _, permission := range []string{PermPluginInstall, PermPluginConfigure, PermPluginLifecycle, PermPluginUpgrade, PermPluginRemove, PermPluginConfigureSecrets} {
			if HasPermission([]string{role}, permission) {
				t.Fatalf("%s role should not include %s", role, permission)
			}
		}
	}
}

func TestDefaultRolePermissionsSecrets(t *testing.T) {
	SetRolePermissionMatrix(nil)
	for _, permission := range []string{PermSecretView, PermSecretCreate, PermSecretUpdate, PermSecretRotate, PermSecretRevoke, PermSecretUse} {
		for _, role := range []string{"admin", "ops"} {
			if !HasPermission([]string{role}, permission) {
				t.Fatalf("%s role should include %s", role, permission)
			}
		}
	}
	for _, permission := range []string{PermSecretView, PermSecretUse} {
		if !HasPermission([]string{"developer"}, permission) {
			t.Fatalf("developer role should include %s", permission)
		}
	}
	for _, permission := range []string{PermSecretCreate, PermSecretUpdate, PermSecretRotate, PermSecretRevoke} {
		if HasPermission([]string{"developer"}, permission) {
			t.Fatalf("developer role should not include %s", permission)
		}
	}
	if !HasPermission([]string{"readonly"}, PermSecretView) || HasPermission([]string{"readonly"}, PermSecretUse) {
		t.Fatalf("readonly secret permissions are invalid")
	}
}

func TestDefaultRolePermissionsSensitivePlatformReads(t *testing.T) {
	SetRolePermissionMatrix(nil)
	for _, permission := range []string{
		PermPlatformConfigurationSecretDataView,
		PermPlatformHelmValuesView,
	} {
		for _, role := range []string{"admin", "ops"} {
			if !HasPermission([]string{role}, permission) {
				t.Fatalf("%s role should include %s", role, permission)
			}
		}
		for _, role := range []string{"developer", "tester", "readonly", "auditor"} {
			if HasPermission([]string{role}, permission) {
				t.Fatalf("%s role should not include %s", role, permission)
			}
		}
	}
}

func TestDefaultRolePermissionsVirtualizationViewGrants(t *testing.T) {
	SetRolePermissionMatrix(nil)

	virtualizationPermissions := []string{
		PermVirtualizationOverviewView,
		PermVirtualizationVMsView,
		PermVirtualizationClustersView,
		PermVirtualizationImagesView,
		PermVirtualizationFlavorsView,
		PermVirtualizationOperationsView,
		PermVirtualizationSyncView,
	}
	for _, permission := range virtualizationPermissions {
		if !HasPermission([]string{"admin"}, permission) {
			t.Fatalf("admin role should include %s", permission)
		}
		if !HasPermission([]string{"ops"}, permission) {
			t.Fatalf("ops role should include %s", permission)
		}
		for _, role := range []string{"developer", "readonly", "auditor"} {
			if HasPermission([]string{role}, permission) {
				t.Fatalf("%s role should not include %s", role, permission)
			}
		}
	}
}

func TestDefaultRolePermissionsVirtualizationManageGrants(t *testing.T) {
	SetRolePermissionMatrix(nil)

	adminOnlyPermissions := []string{
		ManagedActionPermission(PermVirtualizationClustersManage, "create"),
		ManagedActionPermission(PermVirtualizationFlavorsManage, "create"),
		ManagedActionPermission(PermVirtualizationOperationsManage, "cancel"),
	}
	for _, permission := range adminOnlyPermissions {
		if !HasPermission([]string{"admin"}, permission) {
			t.Fatalf("admin role should include %s", permission)
		}
		for _, role := range []string{"ops", "developer", "readonly", "auditor"} {
			if HasPermission([]string{role}, permission) {
				t.Fatalf("%s role should not include %s", role, permission)
			}
		}
	}

	for _, permission := range []string{PermVirtualizationVMsCreate, PermVirtualizationVMsPower, ManagedActionPermission(PermVirtualizationSyncManage, "sync")} {
		if !HasPermission([]string{"admin"}, permission) {
			t.Fatalf("admin role should include %s", permission)
		}
		if !HasPermission([]string{"ops"}, permission) {
			t.Fatalf("ops role should include %s", permission)
		}
		for _, role := range []string{"developer", "readonly", "auditor"} {
			if HasPermission([]string{role}, permission) {
				t.Fatalf("%s role should not include %s", role, permission)
			}
		}
	}
}
