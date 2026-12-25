package access

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	domainaccess "github.com/opensoha/soha/internal/domain/access"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainscopegrant "github.com/opensoha/soha/internal/domain/scopegrant"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/policy"
)

type stubScopeGrantReader struct {
	items []domainscopegrant.Record
}

func TestAdminRoleContainsDirectoryPermissions(t *testing.T) {
	permissions := defaultRolePermissions()["admin"]
	for _, key := range []string{
		PermAccessDirectoryView,
		ManagedActionPermission(PermAccessDirectoryManage, "create"),
		PermAccessDirectorySync,
		ManagedActionPermission(PermAccessDirectoryPeopleManage, "resolve"),
		ManagedActionPermission(PermAccessIdentityLinkManage, "unlink"),
	} {
		if !slices.Contains(permissions, key) {
			t.Fatalf("admin permissions missing %q", key)
		}
	}
}

func TestDefaultHeyaAssetDispositionIsLimitedToAdmin(t *testing.T) {
	for role, permissions := range defaultRolePermissions() {
		hasPermission := slices.Contains(permissions, PermAccessUsersInheritHeyaAssets)
		if hasPermission != (role == "admin") {
			t.Errorf("role %s has disposition permission = %t", role, hasPermission)
		}
	}
}

func TestPermissionCatalogDropsGlobalMonitoringSettingsPermissions(t *testing.T) {
	permissions := allPermissionKeys()
	for _, stale := range []string{"settings.monitoring.view", "settings.monitoring.manage"} {
		if slices.Contains(permissions, stale) {
			t.Fatalf("permission catalog still contains removed global settings permission %q", stale)
		}
	}
	if !slices.Contains(permissions, PermObserveMonitoringView) {
		t.Fatalf("permission catalog must retain monitoring workbench permission %q", PermObserveMonitoringView)
	}
}

func TestPermissionCatalogDropsBrandingSettingsPermissions(t *testing.T) {
	permissions := allPermissionKeys()
	for _, stale := range []string{
		"settings.branding.view",
		"settings.branding.create",
		"settings.branding.update",
		"settings.branding.manage",
	} {
		if slices.Contains(permissions, stale) {
			t.Fatalf("permission catalog still contains removed branding permission %q", stale)
		}
	}
}

func TestNodeMetricsPermissionReplacesResourceMonitoring(t *testing.T) {
	keys := allPermissionKeys()
	if !slices.Contains(keys, PermPlatformNodesMetricsView) ||
		slices.ContainsFunc(keys, func(key string) bool { return strings.HasPrefix(key, "platform.resource-monitoring.") }) {
		t.Fatalf("unexpected node metrics or retired permission definitions: %v", keys)
	}
	for _, role := range BuiltinRoleIDs() {
		want := role == "admin" || role == "ops" || role == "readonly"
		if got := slices.Contains(DefaultPermissionKeysForRole(role), PermPlatformNodesMetricsView); got != want {
			t.Errorf("role %s metrics permission = %t, want %t", role, got, want)
		}
	}
}

func TestCanonicalPermissionCatalogMatchesBackendKeys(t *testing.T) {
	catalog, err := loadPermissionCatalog()
	if err != nil {
		t.Fatalf("loadPermissionCatalog returned error: %v", err)
	}
	keys := allPermissionKeys()
	if len(catalog.Permissions) != len(keys) {
		t.Fatalf("catalog permissions = %d, backend keys = %d", len(catalog.Permissions), len(keys))
	}
	for _, definition := range catalog.Permissions {
		if !slices.Contains(keys, definition.Key) {
			t.Fatalf("canonical permission %q missing from backend keys", definition.Key)
		}
	}
}

func TestExactPermissionAllowsVMCreateAndResizeButDeniesDelete(t *testing.T) {
	service := New(policy.NewEngine(), nil, nil, nil)
	service.SetPermissionResolver(NewPermissionResolver(stubRolePermissionReader{matrix: map[string][]string{
		"admin": {PermVirtualizationVMsCreate, PermVirtualizationVMsResize},
	}}))
	principal := domainidentity.Principal{UserID: "user-1", Roles: []string{"admin"}}
	request := domainaccess.Request{
		Principal: principal,
		Subject:   domainaccess.SubjectAttributes{UserID: principal.UserID, Roles: principal.Roles},
		Resource:  domainaccess.ResourceAttributes{Kind: "VirtualMachine", Name: "vm-1"},
	}

	for _, permissionKey := range []string{PermVirtualizationVMsCreate, PermVirtualizationVMsResize} {
		request.PermissionKey = permissionKey
		decision, err := service.Authorize(context.Background(), request)
		if err != nil {
			t.Fatalf("Authorize(%s) returned error: %v", permissionKey, err)
		}
		if !decision.Allowed || decision.Status != domainaccess.DecisionAllow {
			t.Fatalf("Authorize(%s) = %#v, want allow", permissionKey, decision)
		}
	}

	request.PermissionKey = PermVirtualizationVMsDelete
	decision, err := service.Authorize(context.Background(), request)
	if err != nil {
		t.Fatalf("Authorize(delete) returned error: %v", err)
	}
	if decision.Allowed || decision.Status != domainaccess.DecisionDeny || decision.ReasonCode != "missing_permission" {
		t.Fatalf("Authorize(delete) = %#v, want missing-permission deny", decision)
	}
}

func TestAuthorizeFailsClosedWithoutPermissionKeyOrPermission(t *testing.T) {
	service := New(policy.NewEngine(), nil, nil, nil)
	service.SetPermissionResolver(NewPermissionResolver(stubRolePermissionReader{matrix: map[string][]string{"empty": {}}}))
	decision, err := service.Authorize(context.Background(), domainaccess.Request{
		Principal: domainidentity.Principal{Roles: []string{"admin"}},
		Action:    domainaccess.ActionUpdate,
	})
	if err != nil || decision.Allowed || decision.ReasonCode != "missing_permission_key" {
		t.Fatalf("empty permission key decision = %+v, err=%v, want missing_permission_key", decision, err)
	}
	decision, err = service.Authorize(context.Background(), domainaccess.Request{
		PermissionKey: PermPlatformPodsUpdate,
		Action:        domainaccess.ActionUpdate,
		Principal:     domainidentity.Principal{Roles: []string{"empty"}},
	})
	if err != nil || decision.Allowed || decision.ReasonCode != "missing_permission" {
		t.Fatalf("missing permission decision = %+v, err=%v, want missing_permission", decision, err)
	}
}

func TestRetiredLegacyManagePermissionIsRejected(t *testing.T) {
	if _, err := CanonicalAssignablePermissionKeys([]string{PermVirtualizationVMsManage}); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("CanonicalAssignablePermissionKeys(%q) error=%v, want invalid argument", PermVirtualizationVMsManage, err)
	}
	resolver := NewPermissionResolver(stubRolePermissionReader{matrix: map[string][]string{
		"custom": {PermVirtualizationVMsResize},
	}})
	principal := domainidentity.Principal{Roles: []string{"custom"}}
	allowed, err := resolver.HasPermission(context.Background(), principal, PermVirtualizationVMsResize)
	if err != nil || !allowed {
		t.Fatalf("exact active grant denied: allowed=%v err=%v", allowed, err)
	}
	allowed, err = resolver.HasPermission(context.Background(), principal, PermVirtualizationVMsDelete)
	if err != nil || allowed {
		t.Fatalf("ungranted action allowed: allowed=%v err=%v", allowed, err)
	}
}

func TestIndependentResourceCreationEntryPermissionDefaultsToAdminAndOps(t *testing.T) {
	SetRolePermissionMatrix(nil)
	if !IsActiveAssignablePermission(PermPlatformResourceCreationUse) {
		t.Fatalf("%s must remain independently assignable", PermPlatformResourceCreationUse)
	}
	for _, role := range []string{"admin", "ops"} {
		if !HasPermission([]string{role}, PermPlatformResourceCreationUse) {
			t.Fatalf("%s should include %s", role, PermPlatformResourceCreationUse)
		}
	}
	for _, role := range []string{"developer", "tester", "readonly", "auditor"} {
		if HasPermission([]string{role}, PermPlatformResourceCreationUse) {
			t.Fatalf("%s must not include %s", role, PermPlatformResourceCreationUse)
		}
	}
	if HasPermission([]string{"ops"}, "platform.configuration.config-maps.create") {
		t.Fatal("ops must not retain resource-specific create grants expanded from the retired permission")
	}
}

func TestRetiredResourceCreatePermissionIsUnknown(t *testing.T) {
	const retired = "platform.resource.create"
	if _, found, err := permissionDefinition(retired); err != nil || found {
		t.Fatalf("permissionDefinition(%q) found=%v err=%v, want unknown", retired, found, err)
	}
	if _, err := CanonicalAssignablePermissionKeys([]string{retired}); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("CanonicalAssignablePermissionKeys(%q) error=%v, want invalid argument", retired, err)
	}
}

func (s stubScopeGrantReader) List(context.Context) ([]domainscopegrant.Record, error) {
	return s.items, nil
}

type stubCatalogReader struct {
	environments []domaincatalog.Environment
}

func (s stubCatalogReader) ListEnvironments(context.Context) ([]domaincatalog.Environment, error) {
	return s.environments, nil
}

func TestBuiltinRolesIncludeTesterAsViewOnlyRole(t *testing.T) {
	if !slices.Contains(BuiltinRoleIDs(), "tester") {
		t.Fatal("BuiltinRoleIDs missing tester role")
	}
	SetRolePermissionMatrix(nil)
	perms := PermissionKeysForRoles([]string{"tester"})
	if len(perms) == 0 {
		t.Fatal("tester role has no permissions")
	}
	if !slices.Contains(perms, PermDeliveryApplicationsView) || !slices.Contains(perms, PermDeliveryReleaseBundlesView) {
		t.Fatalf("tester permissions missing expected view keys: %v", perms)
	}
	for _, forbidden := range []string{
		PermDeliveryApplicationsCreate,
		PermDeliveryApplicationsUpdate,
		PermDeliveryApplicationsDelete,
		PermDeliveryWorkflowsTrigger,
		PermDeliveryReleasesTrigger,
	} {
		if slices.Contains(perms, forbidden) {
			t.Fatalf("tester role should not include %s", forbidden)
		}
	}
}

func TestDefaultPoliciesIncludeTesterViewPolicy(t *testing.T) {
	for _, policy := range DefaultPolicies() {
		if policy.ID != "tester-view" {
			continue
		}
		if !slices.Contains(policy.Subjects.Roles, "tester") {
			t.Fatalf("tester-view subjects = %v, want tester role", policy.Subjects.Roles)
		}
		if slices.Contains(policy.Actions, domainaccess.ActionTrigger) || slices.Contains(policy.Actions, domainaccess.ActionUpdate) {
			t.Fatalf("tester-view actions should stay view-only: %v", policy.Actions)
		}
		return
	}
	t.Fatal("DefaultPolicies missing tester-view")
}

func TestAuthorizeDeliveryScopeGrantDoesNotLeakToPlatformNamespaces(t *testing.T) {
	service := New(
		policy.NewEngine(),
		nil,
		stubScopeGrantReader{items: []domainscopegrant.Record{
			{
				ID:             "grant-1",
				SubjectType:    "team",
				SubjectID:      "team-a",
				ScopeType:      domainscopegrant.ScopeTypeDelivery,
				BusinessLineID: "bl-retail",
				EnvironmentIDs: []string{"env-dev"},
				Role:           "developer",
				Effect:         "allow",
				Enabled:        true,
			},
		}},
		stubCatalogReader{
			environments: []domaincatalog.Environment{{ID: "env-dev", Key: "dev"}},
		},
	)
	service.SetPermissionResolver(NewPermissionResolver(stubRolePermissionReader{matrix: defaultRolePermissions()}))

	decision, err := service.Authorize(context.Background(), domainaccess.Request{
		PermissionKey: PermPlatformNamespacesView,
		Principal: domainidentity.Principal{
			UserID: "user-1",
			Roles:  []string{"admin"},
			Teams:  []string{"team-a"},
		},
		Action: domainaccess.ActionList,
		Subject: domainaccess.SubjectAttributes{
			UserID: "user-1",
			Roles:  []string{"admin"},
			Teams:  []string{"team-a"},
		},
		Cluster: domainaccess.ClusterAttributes{
			ClusterID:   "cluster-a",
			Environment: "production",
		},
		Resource: domainaccess.ResourceAttributes{Kind: "Namespace"},
	})
	if err != nil {
		t.Fatalf("Authorize returned error: %v", err)
	}
	if decision.Allowed {
		t.Fatalf("delivery scope grant leaked platform cluster access: %+v", decision)
	}
}

func TestAuthorizeDeniesPlatformClusterOutsideScopeGrant(t *testing.T) {
	service := New(
		policy.NewEngine(),
		nil,
		stubScopeGrantReader{items: []domainscopegrant.Record{
			{
				ID:          "grant-1",
				SubjectType: "user",
				SubjectID:   "user-1",
				ScopeType:   domainscopegrant.ScopeTypePlatform,
				ClusterIDs:  []string{"cluster-a"},
				Namespaces:  []string{"erp-front"},
				Role:        "readonly",
				Effect:      "allow",
				Enabled:     true,
			},
		}},
		nil,
	)
	service.SetPermissionResolver(NewPermissionResolver(stubRolePermissionReader{matrix: defaultRolePermissions()}))

	decision, err := service.Authorize(context.Background(), domainaccess.Request{
		PermissionKey: PermPlatformClustersView,
		Principal: domainidentity.Principal{
			UserID: "user-1",
			Roles:  []string{"admin"},
		},
		Action: domainaccess.ActionView,
		Subject: domainaccess.SubjectAttributes{
			UserID: "user-1",
			Roles:  []string{"admin"},
		},
		Cluster: domainaccess.ClusterAttributes{
			ClusterID: "cluster-b",
		},
		Resource: domainaccess.ResourceAttributes{Kind: "Cluster", Name: "cluster-b"},
	})
	if err != nil {
		t.Fatalf("Authorize returned error: %v", err)
	}
	if decision.Allowed {
		t.Fatalf("decision.Allowed = true, want false")
	}
}

func TestAuthorizeFiltersPlatformActionsByScopeGrantRole(t *testing.T) {
	service := New(
		policy.NewEngine(),
		nil,
		stubScopeGrantReader{items: []domainscopegrant.Record{
			{
				ID:          "grant-1",
				SubjectType: "user",
				SubjectID:   "user-1",
				ScopeType:   domainscopegrant.ScopeTypePlatform,
				ClusterIDs:  []string{"cluster-a"},
				Namespaces:  []string{"erp-front"},
				Role:        "readonly",
				Effect:      "allow",
				Enabled:     true,
			},
		}},
		nil,
	)
	service.SetPermissionResolver(NewPermissionResolver(stubRolePermissionReader{matrix: defaultRolePermissions()}))

	decision, err := service.Authorize(context.Background(), domainaccess.Request{
		PermissionKey: ManagedActionPermission(PermPlatformNamespacesManage, "delete"),
		Principal: domainidentity.Principal{
			UserID: "user-1",
			Roles:  []string{"admin"},
		},
		Action: domainaccess.ActionDelete,
		Subject: domainaccess.SubjectAttributes{
			UserID: "user-1",
			Roles:  []string{"admin"},
		},
		Cluster: domainaccess.ClusterAttributes{
			ClusterID:   "cluster-a",
			Environment: "development",
		},
		Namespace: domainaccess.NamespaceAttributes{Namespace: "erp-front"},
		Resource:  domainaccess.ResourceAttributes{Kind: "Namespace"},
	})
	if err != nil {
		t.Fatalf("Authorize returned error: %v", err)
	}
	if decision.Allowed {
		t.Fatalf("decision.Allowed = true, want false for readonly platform scope")
	}
}

func TestAuthorizeAllowsDeveloperTriggerActionWithinScopedGrant(t *testing.T) {
	assertDeveloperTriggerAllowed(t, "bl-retail", domainaccess.DeliveryAttributes{
		BusinessLineID: "bl-retail", EnvironmentKey: "dev", ApplicationID: "app-1",
	})
}

func TestAuthorizeAllowsApplicationUpdateWithinApplicationGroupScopeGrant(t *testing.T) {
	service := New(
		policy.NewEngine(),
		nil,
		stubScopeGrantReader{items: []domainscopegrant.Record{
			{
				ID:             "grant-1",
				SubjectType:    "user",
				SubjectID:      "user-1",
				ScopeType:      domainscopegrant.ScopeTypeDelivery,
				BusinessLineID: "retail",
				Role:           "ops",
				Effect:         "allow",
				Enabled:        true,
			},
		}},
		nil,
	)
	service.SetPermissionResolver(NewPermissionResolver(stubRolePermissionReader{matrix: defaultRolePermissions()}))

	decision, err := service.Authorize(context.Background(), domainaccess.Request{
		PermissionKey: PermDeliveryApplicationsUpdate,
		Principal: domainidentity.Principal{
			UserID: "user-1",
			Roles:  []string{"ops"},
		},
		Action: domainaccess.ActionUpdate,
		Subject: domainaccess.SubjectAttributes{
			UserID: "user-1",
			Roles:  []string{"ops"},
		},
		Resource: domainaccess.ResourceAttributes{Kind: "Application", Name: "new-app"},
		Delivery: domainaccess.DeliveryAttributes{
			ApplicationGroup: "core, retail",
		},
	})
	if err != nil {
		t.Fatalf("Authorize returned error: %v", err)
	}
	if !decision.Allowed {
		t.Fatalf("decision.Allowed = false, reason=%q", decision.Reason)
	}
}

func TestAuthorizeAllowsDeveloperTriggerActionWithinApplicationGroupScopeGrant(t *testing.T) {
	assertDeveloperTriggerAllowed(t, "retail", domainaccess.DeliveryAttributes{
		ApplicationGroup: "core, retail", EnvironmentKey: "dev", ApplicationID: "app-1",
	})
}

func TestAuthorizeUsesMostSpecificDeliveryScopeGrant(t *testing.T) {
	tests := []struct {
		name   string
		grants []domainscopegrant.Record
		want   bool
	}{
		{
			name: "environment role replaces application default role",
			grants: []domainscopegrant.Record{
				{ID: "app", SubjectType: "user", SubjectID: "user-1", BusinessLineID: "bl-retail", ApplicationIDs: []string{"app-1"}, Role: "ops", Effect: "allow", Enabled: true},
				{ID: "environment", SubjectType: "user", SubjectID: "user-1", BusinessLineID: "bl-retail", ApplicationIDs: []string{"app-1"}, EnvironmentIDs: []string{"env-prod"}, Role: "readonly", Effect: "allow", Enabled: true},
			},
			want: false,
		},
		{
			name: "environment allow overrides application deny",
			grants: []domainscopegrant.Record{
				{ID: "app", SubjectType: "user", SubjectID: "user-1", BusinessLineID: "bl-retail", ApplicationIDs: []string{"app-1"}, Role: "readonly", Effect: "deny", Enabled: true},
				{ID: "environment", SubjectType: "user", SubjectID: "user-1", BusinessLineID: "bl-retail", ApplicationIDs: []string{"app-1"}, EnvironmentIDs: []string{"env-prod"}, Role: "ops", Effect: "allow", Enabled: true},
			},
			want: true,
		},
		{
			name: "deny wins within the same scope",
			grants: []domainscopegrant.Record{
				{ID: "allow", SubjectType: "user", SubjectID: "user-1", BusinessLineID: "bl-retail", ApplicationIDs: []string{"app-1"}, EnvironmentIDs: []string{"env-prod"}, Role: "ops", Effect: "allow", Enabled: true},
				{ID: "deny", SubjectType: "team", SubjectID: "team-1", BusinessLineID: "bl-retail", ApplicationIDs: []string{"app-1"}, EnvironmentIDs: []string{"env-prod"}, Role: "readonly", Effect: "deny", Enabled: true},
			},
			want: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := New(policy.NewEngine(), nil, stubScopeGrantReader{items: tt.grants}, stubCatalogReader{
				environments: []domaincatalog.Environment{{ID: "env-prod", Key: "prod"}},
			})
			service.SetPermissionResolver(NewPermissionResolver(stubRolePermissionReader{matrix: defaultRolePermissions()}))
			decision, err := service.Authorize(context.Background(), domainaccess.Request{
				PermissionKey: "delivery.application-environments.update",
				Principal:     domainidentity.Principal{UserID: "user-1", Roles: []string{"admin"}, Teams: []string{"team-1"}},
				Action:        domainaccess.ActionUpdate,
				Subject:       domainaccess.SubjectAttributes{UserID: "user-1", Roles: []string{"admin"}, Teams: []string{"team-1"}},
				Resource:      domainaccess.ResourceAttributes{Kind: "ApplicationEnvironment", Name: "binding-prod"},
				Delivery:      domainaccess.DeliveryAttributes{BusinessLineID: "bl-retail", EnvironmentKey: "prod", ApplicationID: "app-1"},
			})
			if err != nil {
				t.Fatalf("Authorize returned error: %v", err)
			}
			if decision.Allowed != tt.want {
				t.Fatalf("decision.Allowed = %v, reason=%q, want %v", decision.Allowed, decision.Reason, tt.want)
			}
		})
	}
}

func assertDeveloperTriggerAllowed(t *testing.T, grantBusinessLine string, delivery domainaccess.DeliveryAttributes) {
	t.Helper()
	service := New(
		policy.NewEngine(),
		nil,
		stubScopeGrantReader{items: []domainscopegrant.Record{
			{
				ID:             "grant-1",
				SubjectType:    "user",
				SubjectID:      "user-1",
				BusinessLineID: grantBusinessLine,
				EnvironmentIDs: []string{"env-dev"},
				ApplicationIDs: []string{"app-1"},
				Role:           "developer",
				Effect:         "allow",
				Enabled:        true,
			},
		}},
		stubCatalogReader{
			environments: []domaincatalog.Environment{
				{ID: "env-dev", Key: "dev"},
			},
		},
	)
	service.SetPermissionResolver(NewPermissionResolver(stubRolePermissionReader{matrix: defaultRolePermissions()}))

	decision, err := service.Authorize(context.Background(), domainaccess.Request{
		PermissionKey: PermDeliveryWorkflowsTrigger,
		Principal: domainidentity.Principal{
			UserID: "user-1",
			Roles:  []string{"developer"},
		},
		Action: domainaccess.ActionTrigger,
		Subject: domainaccess.SubjectAttributes{
			UserID: "user-1",
			Roles:  []string{"developer"},
		},
		Resource: domainaccess.ResourceAttributes{Kind: "Workflow", Name: "app-1"},
		Delivery: delivery,
	})
	if err != nil {
		t.Fatalf("Authorize returned error: %v", err)
	}
	if !decision.Allowed {
		t.Fatalf("decision.Allowed = false, reason=%q", decision.Reason)
	}
}

func TestAuthorizeAllowsDeveloperRollbackWithinPlatformScopeGrant(t *testing.T) {
	service := New(
		policy.NewEngine(),
		nil,
		stubScopeGrantReader{items: []domainscopegrant.Record{
			{
				ID:          "grant-1",
				SubjectType: "user",
				SubjectID:   "user-1",
				ScopeType:   domainscopegrant.ScopeTypePlatform,
				ClusterIDs:  []string{"cluster-a"},
				Namespaces:  []string{"erp-front"},
				Role:        "developer",
				Effect:      "allow",
				Enabled:     true,
			},
		}},
		nil,
	)
	service.SetPermissionResolver(NewPermissionResolver(stubRolePermissionReader{matrix: map[string][]string{
		"developer": {PermPlatformDeploymentRollback},
	}}))

	decision, err := service.Authorize(context.Background(), domainaccess.Request{
		PermissionKey: PermPlatformDeploymentRollback,
		Principal: domainidentity.Principal{
			UserID: "user-1",
			Roles:  []string{"developer"},
		},
		Action: domainaccess.ActionRollback,
		Subject: domainaccess.SubjectAttributes{
			UserID: "user-1",
			Roles:  []string{"developer"},
		},
		Cluster: domainaccess.ClusterAttributes{
			ClusterID:   "cluster-a",
			Environment: "development",
		},
		Namespace: domainaccess.NamespaceAttributes{Namespace: "erp-front"},
		Resource:  domainaccess.ResourceAttributes{Kind: "Deployment", Name: "erp-front-web"},
	})
	if err != nil {
		t.Fatalf("Authorize returned error: %v", err)
	}
	if !decision.Allowed {
		t.Fatalf("decision.Allowed = false, reason=%q", decision.Reason)
	}
}

func TestAuthorizeAllowsUnknownPlatformKindWhenPermissionAndABACMatch(t *testing.T) {
	service := New(policy.NewEngine(), nil, nil, nil)
	service.SetPermissionResolver(NewPermissionResolver(stubRolePermissionReader{matrix: defaultRolePermissions()}))

	decision, err := service.Authorize(context.Background(), domainaccess.Request{
		PermissionKey: PermPlatformResourceCreationUse,
		Principal: domainidentity.Principal{
			UserID: "user-1",
			Roles:  []string{"ops"},
		},
		Action: domainaccess.ActionCreate,
		Subject: domainaccess.SubjectAttributes{
			UserID: "user-1",
			Roles:  []string{"ops"},
		},
		Cluster: domainaccess.ClusterAttributes{
			ClusterID:   "cluster-a",
			Environment: "development",
		},
		Namespace: domainaccess.NamespaceAttributes{Namespace: "team-a"},
		Resource:  domainaccess.ResourceAttributes{Kind: "Widget"},
	})
	if err != nil {
		t.Fatalf("Authorize returned error: %v", err)
	}
	if !decision.Allowed {
		t.Fatalf("decision.Allowed = false, reason=%q", decision.Reason)
	}
	if len(decision.AllowedActions) == 0 {
		t.Fatal("decision.AllowedActions is empty, want effective actions for custom resource kind")
	}
}

func TestAuthorizeDirectPlatformGrantsUnionUserAndTeamNamespaces(t *testing.T) {
	service := New(policy.NewEngine(), nil, stubScopeGrantReader{items: []domainscopegrant.Record{
		{
			ID: "user-grant", SubjectType: "user", SubjectID: "user-1", ScopeType: domainscopegrant.ScopeTypePlatform,
			ClusterIDs: []string{"cluster-a"}, Namespaces: []string{"minio"}, ResourceGroups: []string{"configuration"},
			Role: "ops", Effect: "allow", Enabled: true,
		},
		{
			ID: "team-grant", SubjectType: "team", SubjectID: "team-a", ScopeType: domainscopegrant.ScopeTypePlatform,
			ClusterIDs: []string{"cluster-a"}, Namespaces: []string{"ops"}, ResourceKinds: []string{"ConfigMap"},
			Role: "ops", Effect: "allow", Enabled: true,
		},
	}}, nil)
	service.SetPermissionResolver(NewPermissionResolver(stubRolePermissionReader{matrix: defaultRolePermissions()}))

	req := platformRequest(
		domainidentity.Principal{UserID: "user-1", Roles: []string{"admin"}, Teams: []string{"team-a"}},
		domainaccess.ActionList, "", "configuration", "ConfigMap",
	)
	req.PermissionKey = "platform.configuration.config-maps.view"
	decision, err := service.Authorize(context.Background(), req)
	if err != nil {
		t.Fatalf("Authorize returned error: %v", err)
	}
	if !decision.Allowed {
		t.Fatalf("decision.Allowed = false, reason=%q", decision.Reason)
	}
	if decision.ResourceScope == nil || !slices.Equal(decision.ResourceScope.Namespaces, []string{"minio", "ops"}) {
		t.Fatalf("decision.ResourceScope.Namespaces = %#v, want [minio ops]", decision.ResourceScope)
	}
}

func TestAuthorizeDirectPlatformKindDenyTakesPriority(t *testing.T) {
	service := New(policy.NewEngine(), nil, stubScopeGrantReader{items: []domainscopegrant.Record{
		{
			ID: "allow", SubjectType: "user", SubjectID: "user-1", ScopeType: domainscopegrant.ScopeTypePlatform,
			ClusterIDs: []string{"cluster-a"}, Namespaces: []string{"minio", "ops"}, ResourceGroups: []string{"configuration"},
			Role: "ops", Effect: "allow", Enabled: true,
		},
		{
			ID: "deny", SubjectType: "team", SubjectID: "team-a", ScopeType: domainscopegrant.ScopeTypePlatform,
			ClusterIDs: []string{"cluster-a"}, Namespaces: []string{"ops"}, ResourceKinds: []string{"ConfigMap"},
			Role: "ops", Effect: "deny", Enabled: true,
		},
	}}, nil)
	service.SetPermissionResolver(NewPermissionResolver(stubRolePermissionReader{matrix: map[string][]string{
		"admin": {"platform.configuration.config-maps.create"},
		"ops":   {"platform.configuration.config-maps.create"},
	}}))

	req := platformRequest(
		domainidentity.Principal{UserID: "user-1", Roles: []string{"admin"}, Teams: []string{"team-a"}},
		domainaccess.ActionCreate, "ops", "configuration", "ConfigMap",
	)
	req.PermissionKey = "platform.configuration.config-maps.create"
	decision, err := service.Authorize(context.Background(), req)
	if err != nil {
		t.Fatalf("Authorize returned error: %v", err)
	}
	if decision.Allowed || !strings.Contains(decision.Reason, "explicitly denies") {
		t.Fatalf("decision = %#v, want explicit deny", decision)
	}
}

func TestAuthorizeDirectPlatformCreateActionUsesGrantRoleIntersection(t *testing.T) {
	tests := []struct {
		name string
		role string
		want bool
	}{
		{name: "ops can create", role: "ops", want: true},
		{name: "readonly cannot create", role: "readonly", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := New(policy.NewEngine(), nil, stubScopeGrantReader{items: []domainscopegrant.Record{{
				ID: "grant", SubjectType: "user", SubjectID: "user-1", ScopeType: domainscopegrant.ScopeTypePlatform,
				ClusterIDs: []string{"cluster-a"}, Namespaces: []string{"minio"}, ResourceKinds: []string{"ConfigMap"},
				Role: tt.role, Effect: "allow", Enabled: true,
			}}}, nil)
			service.SetPermissionResolver(NewPermissionResolver(stubRolePermissionReader{matrix: map[string][]string{
				"admin":    {"platform.configuration.config-maps.create"},
				"ops":      {"platform.configuration.config-maps.create"},
				"readonly": {"platform.configuration.config-maps.view"},
			}}))
			req := platformRequest(
				domainidentity.Principal{UserID: "user-1", Roles: []string{"admin"}},
				domainaccess.ActionCreate, "minio", "configuration", "ConfigMap",
			)
			req.PermissionKey = "platform.configuration.config-maps.create"
			decision, err := service.Authorize(context.Background(), req)
			if err != nil {
				t.Fatalf("Authorize returned error: %v", err)
			}
			if decision.Allowed != tt.want {
				t.Fatalf("decision.Allowed = %v, reason=%q, want %v", decision.Allowed, decision.Reason, tt.want)
			}
		})
	}
}

func TestNamespaceDiscoveryDoesNotGrantNamespaceMutationFromOtherResourceGroup(t *testing.T) {
	service := New(policy.NewEngine(), nil, stubScopeGrantReader{items: []domainscopegrant.Record{{
		ID: "grant", SubjectType: "user", SubjectID: "user-1", ScopeType: domainscopegrant.ScopeTypePlatform,
		ClusterIDs: []string{"cluster-a"}, Namespaces: []string{"minio"}, ResourceGroups: []string{"configuration"},
		Role: "ops", Effect: "allow", Enabled: true,
	}}}, nil)
	service.SetPermissionResolver(NewPermissionResolver(stubRolePermissionReader{matrix: defaultRolePermissions()}))
	request := platformRequest(domainidentity.Principal{UserID: "user-1", Roles: []string{"admin"}}, domainaccess.ActionList, "", "inventory", "Namespace")
	request.PermissionKey = PermPlatformNamespacesView
	decision, err := service.Authorize(context.Background(), request)
	if err != nil {
		t.Fatalf("Authorize returned error: %v", err)
	}
	if !decision.Allowed || !slices.Contains(decision.AllowedActions, domainaccess.ActionList) {
		t.Fatalf("decision = %#v, want namespace list", decision)
	}
	if slices.Contains(decision.AllowedActions, domainaccess.ActionCreate) || slices.Contains(decision.AllowedActions, domainaccess.ActionDelete) {
		t.Fatalf("namespace discovery leaked mutation actions: %v", decision.AllowedActions)
	}
}

func platformRequest(principal domainidentity.Principal, action domainaccess.Action, namespace, group, kind string) domainaccess.Request {
	return domainaccess.Request{
		Principal: principal,
		Action:    action,
		Subject: domainaccess.SubjectAttributes{
			UserID: principal.UserID, Roles: principal.Roles, Teams: principal.Teams,
		},
		Cluster:   domainaccess.ClusterAttributes{ClusterID: "cluster-a", Environment: "development"},
		Namespace: domainaccess.NamespaceAttributes{Namespace: namespace},
		Resource:  domainaccess.ResourceAttributes{Group: group, Kind: kind},
	}
}

func TestAuthorizeUnscopedPlatformRejectsActiveSubjectScopeGrant(t *testing.T) {
	grants := stubScopeGrantReader{items: []domainscopegrant.Record{
		{SubjectType: "user", SubjectID: "user-1", Role: "admin", ScopeType: domainscopegrant.ScopeTypePlatform, Enabled: true},
	}}
	service := New(policy.NewEngine(), nil, grants, nil)
	const permission = "platform.clusters.update"
	service.SetPermissionResolver(NewPermissionResolver(stubRolePermissionReader{matrix: map[string][]string{
		"admin": {permission},
	}}))
	request := domainaccess.Request{
		PermissionKey:           permission,
		RequireUnscopedPlatform: true,
		Principal:               domainidentity.Principal{UserID: "user-1", Roles: []string{"admin"}},
		Subject:                 domainaccess.SubjectAttributes{UserID: "user-1", Roles: []string{"admin"}},
		Action:                  domainaccess.ActionUpdate,
		Resource:                domainaccess.ResourceAttributes{Kind: "Cluster"},
	}
	decision, err := service.Authorize(t.Context(), request)
	if err != nil || decision.Allowed {
		t.Fatalf("scoped user authorized for unscoped platform action: %+v, %v", decision, err)
	}
	request.RequireUnscopedPlatform = false
	decision, err = service.Authorize(t.Context(), request)
	if err != nil || !decision.Allowed {
		t.Fatalf("ordinary authorization changed: %+v, %v", decision, err)
	}
}
