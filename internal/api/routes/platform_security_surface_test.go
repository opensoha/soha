package routes

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	contractsopenapi "github.com/opensoha/soha/contracts/openapi"
	apiHandlers "github.com/opensoha/soha/internal/api/handlers"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	appaccess "github.com/opensoha/soha/internal/application/access"
	appplugin "github.com/opensoha/soha/internal/application/plugin"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
)

type platformMutationSecuritySurfaceEntry struct {
	ResourceKind      string
	Action            string
	PermissionKey     string
	CapabilityKey     string
	DynamicPermission bool
	AuditRequired     bool
	OperationRequired bool
}

func platformMutationSecuritySurface(method, path string) (platformMutationSecuritySurfaceEntry, bool) {
	method = strings.ToUpper(strings.TrimSpace(method))
	path = strings.TrimSpace(path)
	if !isMutationMethod(method) || isReadOnlyPOST(method, path) || !strings.HasPrefix(path, "/api/v1/clusters") {
		return platformMutationSecuritySurfaceEntry{}, false
	}

	resourceKind := platformMutationResourceKind(path)
	if resourceKind == "" {
		return platformMutationSecuritySurfaceEntry{}, false
	}

	action := platformMutationAction(method, path)
	dynamicPermission := strings.Contains(path, "/resource-creation/") || strings.Contains(path, "/resources/:kind/:name/conditional")
	permissionKey := appaccess.PermPlatformResourceCreationUse
	if strings.Contains(path, "/resources/:kind/:name/conditional") {
		permissionKey = "platform.<group>.<kind>." + action
	}
	if !dynamicPermission {
		permissionKey = appaccess.PlatformActionPermission(platformMutationResourceGroup(path), resourceKind, action)
	}
	return platformMutationSecuritySurfaceEntry{
		ResourceKind:      resourceKind,
		Action:            action,
		PermissionKey:     permissionKey,
		CapabilityKey:     platformMutationCapabilityKey(path),
		DynamicPermission: dynamicPermission,
		AuditRequired:     true,
		OperationRequired: true,
	}, true
}

func isReadOnlyPOST(method, path string) bool {
	return method == "POST" && (strings.HasSuffix(path, "/resource-creation/scope-decision") ||
		strings.HasSuffix(path, "/resource-creation/workload-snapshot") ||
		strings.HasSuffix(path, "/resource-creation/preflight") ||
		strings.HasSuffix(path, "/resources/update-plan") ||
		strings.HasSuffix(path, "/conditional/yaml/preflight") ||
		strings.HasSuffix(path, "/rollback/plan") ||
		strings.HasSuffix(path, "/access-control/access-reviews") ||
		isNetworkSecurityReadOnlyPOST(path) ||
		strings.HasSuffix(path, "/deployments/preflight") ||
		strings.HasSuffix(path, "/observability/logging/preflight") ||
		path == "/api/v1/ai-gateway/plans/validate" ||
		path == "/api/v1/space-map/activity" ||
		path == "/api/v1/plugins/repository/preview" ||
		path == "/api/v1/plugins/repository/refs" ||
		path == "/api/v1/plugins/:pluginID/sandbox/sessions" ||
		strings.HasSuffix(path, "/logs/query") ||
		strings.HasSuffix(path, "/logs/stream-ticket") ||
		(strings.Contains(path, "/observability/dashboards/") && strings.HasSuffix(path, "/query")))
}

func isPlatformReadOnlyPOST(method, path string) bool {
	return isReadOnlyPOST(method, path)
}

func isMutationMethod(method string) bool {
	switch method {
	case "POST", "PUT", "PATCH", "DELETE":
		return true
	default:
		return false
	}
}

type nonPlatformMutationSecuritySurfaceEntry struct {
	ResourceKind      string
	Action            string
	PermissionKey     string
	DynamicPermission bool
	ScopeRequired     bool
	AuditRequired     bool
	OperationRequired bool
}

func nonPlatformMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	method = strings.ToUpper(strings.TrimSpace(method))
	path = strings.TrimSpace(path)
	if !isMutationMethod(method) || isReadOnlyPOST(method, path) || strings.HasPrefix(path, "/api/v1/clusters") || strings.HasPrefix(path, "/api/v1/auth/") {
		return nonPlatformMutationSecuritySurfaceEntry{}, false
	}

	for _, classifier := range nonPlatformMutationSecurityClassifiers {
		if entry, ok := classifier(method, path); ok {
			entry.AuditRequired = true
			entry.OperationRequired = true
			return entry, true
		}
	}
	return nonPlatformMutationSecuritySurfaceEntry{}, false
}

var nonPlatformMutationSecurityClassifiers = []func(string, string) (nonPlatformMutationSecuritySurfaceEntry, bool){
	networkSecurityMutationSurface,
	deliveryArtifactMutationSecuritySurface,
	deliveryMutationSecuritySurface,
	monitoringMutationSecuritySurface,
	runtimeMutationSecuritySurface,
	copilotMutationSecuritySurface,
	companionMutationSecuritySurface,
	systemMutationSecuritySurface,
	accessMutationSecuritySurface,
	aiGatewayMutationSecuritySurface,
	pluginMutationSecuritySurface,
	secretMutationSecuritySurface,
	identityMutationSecuritySurface,
	settingsMutationSecuritySurface,
	softwareMutationSecuritySurface,
	appHostingMutationSecuritySurface,
	networkAccessMutationSecuritySurface,
	spaceMapMutationSecuritySurface,
	assetMutationSecuritySurface,
}

func networkAccessMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	if !strings.HasPrefix(path, "/api/v1/network-access/") {
		return nonPlatformMutationSecuritySurfaceEntry{}, false
	}
	if entry, ok := admissionRuntimeMutationSurface(method, path); ok {
		return entry, true
	}

	action := nonPlatformMutationAction(method, path)
	switch {
	case strings.HasPrefix(path, "/api/v1/network-access/devices/"):
		return nonPlatformMutationEntry("EndpointDevice", action, appaccess.PermNetworkAccessEndpointDevicesUpdate, false), true
	case path == "/api/v1/network-access/enrollments":
		return nonPlatformMutationEntry("NetworkRuntimeEnrollment", "create", appaccess.PermNetworkAccessEnrollmentsCreate, false), true
	case strings.HasPrefix(path, "/api/v1/network-access/enrollments/") && strings.HasSuffix(path, "/revoke"):
		return nonPlatformMutationEntry("NetworkRuntimeEnrollment", "revoke", appaccess.PermNetworkAccessEnrollmentsRevoke, false), true
	case path == "/api/v1/network-access/access-grants":
		return nonPlatformMutationEntry("NetworkAccessGrant", "create", appaccess.PermNetworkAccessAccessGrantsCreate, false), true
	case strings.HasPrefix(path, "/api/v1/network-access/access-grants/") && strings.HasSuffix(path, "/revoke"):
		return nonPlatformMutationEntry("NetworkAccessGrant", "revoke", appaccess.PermNetworkAccessAccessGrantsRevoke, false), true
	case path == "/api/v1/network-access/access-networks" || strings.HasPrefix(path, "/api/v1/network-access/access-networks/"):
		return nonPlatformMutationEntry("NetworkAccessNetwork", action, appaccess.PermNetworkAccessSitesUpdate, true), true
	case strings.HasPrefix(path, "/api/v1/network-access/nas-bindings"):
		return nonPlatformMutationEntry("NetworkNASBinding", action, appaccess.PermNetworkAccessSitesUpdate, false), true
	case strings.HasPrefix(path, "/api/v1/network-access/site-profile-bindings"):
		return nonPlatformMutationEntry("NetworkSiteProfileBinding", action, appaccess.PermNetworkAccessSitesUpdate, false), true
	case strings.HasPrefix(path, "/api/v1/network-access/sessions/") && strings.HasSuffix(path, "/actions/execute"):
		return nonPlatformMutationEntry("NetworkSessionCommand", "execute", appaccess.PermNetworkAccessSitesUpdate, false), true
	case strings.HasPrefix(path, "/api/v1/network-access/gateways"):
		return nonPlatformMutationEntry("NetworkGateway", action, networkAccessPermission(method, appaccess.PermNetworkAccessGatewaysCreate, appaccess.PermNetworkAccessGatewaysUpdate, ""), false), true
	case strings.HasPrefix(path, "/api/v1/network-access/mihomo-profiles"):
		return nonPlatformMutationEntry("NetworkMihomoProfile", action, networkAccessPermission(method, appaccess.PermNetworkAccessMihomoProfilesCreate, appaccess.PermNetworkAccessMihomoProfilesUpdate, appaccess.PermNetworkAccessMihomoProfilesDelete), false), true
	default:
		return networkAccessTopologyMutationSecuritySurface(method, path, action)
	}
}

func networkAccessTopologyMutationSecuritySurface(method, path, action string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	switch {
	case strings.HasPrefix(path, "/api/v1/network-access/sites"):
		return nonPlatformMutationEntry("NetworkSite", action, networkAccessPermission(method, appaccess.PermNetworkAccessSitesCreate, appaccess.PermNetworkAccessSitesUpdate, appaccess.PermNetworkAccessSitesDelete), false), true
	case strings.HasPrefix(path, "/api/v1/network-access/spaces"):
		return nonPlatformMutationEntry("NetworkSpace", action, networkAccessPermission(method, appaccess.PermNetworkAccessSpacesCreate, appaccess.PermNetworkAccessSpacesUpdate, appaccess.PermNetworkAccessSpacesDelete), false), true
	case strings.HasPrefix(path, "/api/v1/network-access/resources"):
		return nonPlatformMutationEntry("NetworkResource", action, networkAccessPermission(method, appaccess.PermNetworkAccessResourcesCreate, appaccess.PermNetworkAccessResourcesUpdate, appaccess.PermNetworkAccessResourcesDelete), false), true
	default:
		return networkAccessPolicyMutationSecuritySurface(method, path)
	}
}

func proxyMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	if strings.HasPrefix(path, "/api/v1/network-access/proxy-instances/") && strings.HasSuffix(path, "/close") {
		return nonPlatformMutationEntry("NetworkProxyConnection", "close", appaccess.PermNetworkAccessProxyConnectionsClose, false), true
	}
	if method == "POST" && strings.HasPrefix(path, "/api/v1/network-access/proxy-instances/") && strings.HasSuffix(path, "/commands") {
		entry := nonPlatformMutationEntry("NetworkProxyCommand", "execute", "network_access.proxy_instances.<command>", true)
		entry.DynamicPermission = true
		return entry, true
	}
	if strings.HasPrefix(path, "/api/v1/network-access/proxy-instances/") {
		return nonPlatformMutationEntry("NetworkProxyInstance", "update", appaccess.PermNetworkAccessProxyInstancesUpdate, true), true
	}
	if strings.HasPrefix(path, "/api/v1/network-access/proxy-instances") {
		return nonPlatformMutationEntry("NetworkProxyInstance", nonPlatformMutationAction(method, path), networkAccessPermission(method, appaccess.PermNetworkAccessProxyInstancesCreate, appaccess.PermNetworkAccessProxyInstancesUpdate, ""), false), true
	}
	return nonPlatformMutationSecuritySurfaceEntry{}, false
}

func networkAccessPolicyMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	action := nonPlatformMutationAction(method, path)
	switch {
	case path == "/api/v1/network-access/policies/compile":
		return nonPlatformMutationEntry("NetworkPolicySnapshot", "compile", appaccess.PermNetworkAccessPolicyUpdate, false), true
	case strings.HasPrefix(path, "/api/v1/network-access/policies"):
		return nonPlatformMutationEntry("NetworkAccessPolicy", action, networkAccessPermission(method, appaccess.PermNetworkAccessPolicyCreate, appaccess.PermNetworkAccessPolicyUpdate, appaccess.PermNetworkAccessPolicyDelete), false), true
	default:
		return nonPlatformMutationSecuritySurfaceEntry{}, false
	}
}

func networkAccessPermission(method, create, update, delete string) string {
	switch method {
	case "POST":
		return create
	case "DELETE":
		return delete
	default:
		return update
	}
}

func softwareMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	if !strings.HasPrefix(path, "/api/v1/software/packages") {
		return nonPlatformMutationSecuritySurfaceEntry{}, false
	}
	permission := appaccess.PermSoftwarePackageCreate
	if method == "DELETE" {
		permission = appaccess.PermSoftwarePackageDelete
	}
	return nonPlatformMutationEntry("SoftwarePackage", nonPlatformMutationAction(method, path), permission, false), true
}

func appHostingMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	if !strings.HasPrefix(path, "/api/v1/app-hosting/") {
		return nonPlatformMutationSecuritySurfaceEntry{}, false
	}
	if approval, ok := appHostingApprovalSecuritySurface(path); ok {
		return approval, true
	}
	switch {
	case path == "/api/v1/app-hosting/settings":
		return nonPlatformMutationEntry("AppHostingSettings", "update", appaccess.PermAppHostingAdminManage, false), true
	case path == "/api/v1/app-hosting/settings/gateway-token/rotate":
		return nonPlatformMutationEntry("AppHostingGatewayToken", "rotate", appaccess.PermAppHostingAdminManage, false), true
	case path == "/api/v1/app-hosting/workspace-deployments":
		return nonPlatformMutationEntry("HostedAppRevision", "workspace-deploy", appaccess.PermAppHostingAppsPublish, false), true
	case strings.HasSuffix(path, "/visitor-attributes") && method == "PUT":
		return nonPlatformMutationEntry("HostedAppVisitorAttributes", "review", appaccess.PermAppHostingAdminManage, true), true
	case strings.HasSuffix(path, "/visitor-attributes"):
		return nonPlatformMutationEntry("HostedAppVisitorAttributes", "request", appaccess.PermAppHostingAppsPublish, true), true
	case strings.HasSuffix(path, "/runtime-config"):
		return nonPlatformMutationSecuritySurfaceEntry{
			ResourceKind: "HostedAppRuntimeConfig", Action: "update",
			PermissionKey:     "apphosting.apps.publish|apphosting.admin.manage",
			DynamicPermission: true, ScopeRequired: true, AuditRequired: true,
		}, true
	case strings.HasSuffix(path, "/maintainers"):
		return nonPlatformMutationEntry("HostedApp", "maintainers", appaccess.PermAppHostingAppsPublish, true), true
	case strings.HasSuffix(path, "/transfer"):
		return nonPlatformMutationEntry("HostedApp", "transfer", appaccess.PermAppHostingAdminManage, true), true
	case strings.HasSuffix(path, "/delete"):
		return nonPlatformMutationSecuritySurfaceEntry{
			ResourceKind:      "HostedApp",
			Action:            "delete",
			PermissionKey:     "apphosting.apps.publish|apphosting.admin.manage",
			DynamicPermission: true,
			ScopeRequired:     true,
			AuditRequired:     true,
		}, true
	case strings.HasSuffix(path, "/suspend"):
		return nonPlatformMutationEntry("HostedApp", "suspend", appaccess.PermAppHostingAdminManage, true), true
	case strings.HasSuffix(path, "/unsuspend"):
		return nonPlatformMutationEntry("HostedApp", "unsuspend", appaccess.PermAppHostingAdminManage, true), true
	case strings.HasSuffix(path, "/revisions"):
		return nonPlatformMutationEntry("HostedAppRevision", "upload", appaccess.PermAppHostingAppsPublish, true), true
	default:
		return nonPlatformMutationEntry("HostedApp", nonPlatformMutationAction(method, path), appaccess.PermAppHostingAppsPublish, path != "/api/v1/app-hosting/apps"), true
	}
}

func appHostingApprovalSecuritySurface(path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	switch {
	case strings.HasPrefix(path, "/api/v1/app-hosting/approvals/") && strings.HasSuffix(path, "/approve"):
		return nonPlatformMutationEntry("HostedAppVisibilityApproval", "approve", appaccess.PermAppHostingAdminManage, true), true
	case strings.HasPrefix(path, "/api/v1/app-hosting/approvals/") && strings.HasSuffix(path, "/reject"):
		return nonPlatformMutationEntry("HostedAppVisibilityApproval", "reject", appaccess.PermAppHostingAdminManage, true), true
	case strings.HasSuffix(path, "/visibility-approval/withdraw"):
		return nonPlatformMutationEntry("HostedAppVisibilityApproval", "withdraw", appaccess.PermAppHostingAppsPublish, true), true
	default:
		return nonPlatformMutationSecuritySurfaceEntry{}, false
	}
}

func companionMutationSecuritySurface(_ string, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	if strings.HasPrefix(path, "/api/v1/companion/interactions") {
		return nonPlatformMutationEntry("CompanionProfile", "interact", appaccess.PermObserveAIChatUse, false), true
	}
	if strings.HasPrefix(path, "/api/v1/companion/profile/reset") {
		return nonPlatformMutationEntry("CompanionProfile", "reset", appaccess.PermObserveAIChatUse, false), true
	}
	return nonPlatformMutationSecuritySurfaceEntry{}, false
}

func deliveryArtifactMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	action := nonPlatformMutationAction(method, path)
	switch method + " " + path {
	case "POST /api/v1/delivery/release-bundles/:bundleID/promote":
		return nonPlatformMutationEntry("ReleaseBundle", "promote", appaccess.PermDeliveryReleasesTrigger, true), true
	case "POST /api/v1/delivery/channel-publications":
		return nonPlatformMutationEntry("DeliveryChannelPublication", "publish", appaccess.PermDeliveryReleasesTrigger, true), true
	case "POST /api/v1/delivery/channel-publications/:publicationID/reprobe":
		return nonPlatformMutationEntry("DeliveryChannelPublication", "reprobe", appaccess.PermDeliveryReleasesTrigger, true), true
	case "POST /api/v1/delivery/channel-publications/:publicationID/withdraw":
		return nonPlatformMutationEntry("DeliveryChannelPublication", "withdraw", appaccess.PermDeliveryReleasesTrigger, true), true
	case "POST /api/v1/delivery/vm-deployments":
		return nonPlatformMutationEntry("DeliveryVMDeployment", "deploy", appaccess.PermDeliveryReleasesTrigger, true), true
	case "POST /api/v1/delivery/vm-deployments/:deploymentID/reprobe":
		return nonPlatformMutationEntry("DeliveryVMDeployment", "reprobe", appaccess.PermDeliveryReleasesTrigger, true), true
	case "POST /api/v1/delivery/vm-deployments/:deploymentID/retry-failed":
		return nonPlatformMutationEntry("DeliveryVMDeployment", "retry-failed", appaccess.PermDeliveryReleasesTrigger, true), true
	case "POST /api/v1/delivery/vm-deployments/:deploymentID/rollback":
		return nonPlatformMutationEntry("DeliveryVMDeployment", "rollback", appaccess.PermDeliveryReleasesTrigger, true), true
	case "POST /api/v1/delivery/vm-deployments/:deploymentID/cancel":
		return nonPlatformMutationEntry("DeliveryVMDeployment", "cancel", appaccess.PermDeliveryReleasesTrigger, true), true
	case "POST /api/v1/delivery/release-bundles/:bundleID/signature":
		return nonPlatformMutationSecuritySurfaceEntry{
			ResourceKind: "ReleaseBundle", Action: "attach-signature",
			PermissionKey:     appaccess.PermDeliveryBuildsTrigger + "|" + appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, "update"),
			DynamicPermission: true, ScopeRequired: true,
		}, true
	case "POST /api/v1/delivery/signing-keys", "DELETE /api/v1/delivery/signing-keys/:keyID":
		return nonPlatformMutationSecuritySurfaceEntry{
			ResourceKind: "DeliverySigningKey", Action: action,
			PermissionKey:     appaccess.ManagedActionPermission(appaccess.PermSettingsSystemIntegrationsManage, action) + "|" + appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, action),
			DynamicPermission: true, ScopeRequired: true,
		}, true
	case "PUT /api/v1/delivery/runner-identities/:agentID", "DELETE /api/v1/delivery/runner-identities/:agentID":
		return nonPlatformMutationSecuritySurfaceEntry{
			ResourceKind: "DeliveryRunnerIdentity", Action: action, PermissionKey: appaccess.ManagedActionPermission(appaccess.PermSettingsSystemIntegrationsManage, action),
		}, true
	default:
		return nonPlatformMutationSecuritySurfaceEntry{}, false
	}
}

func TestDeliveryB4bProtectedVMRoutes(t *testing.T) {
	const deployments = "/delivery/vm-deployments"
	const detail = deployments + "/{deploymentID}"
	const runtime = "/applications/{applicationID}/application-environments/{applicationEnvironmentID}/services/{serviceID}/vm-runtime"
	trigger := []string{appaccess.PermDeliveryReleasesTrigger, appaccess.PermVirtualizationVMsConnect}
	view := []string{appaccess.PermDeliveryReleasesView}
	document := decodeOpenAPIDocument(t)
	cfg := allRoutesEnabledConfig()
	cfg.HTTP.BasePath = document.Servers[0].URL
	deps := routeTestDependencies()
	deps.Authn = sshAgentUserParser{}
	router := New(cfg, nil, deps).Handler
	params := strings.NewReplacer("{", ":", "}", "")
	for _, tc := range []struct {
		method, path, action string
		permissions          []string
	}{
		{http.MethodGet, runtime, "", []string{appaccess.PermDeliveryApplicationEnvView, appaccess.PermVirtualizationVMsView}},
		{http.MethodGet, deployments, "", view},
		{http.MethodPost, deployments, "deploy", trigger},
		{http.MethodGet, detail, "", view},
		{http.MethodPost, detail + "/reprobe", "reprobe", trigger},
		{http.MethodPost, detail + "/retry-failed", "retry-failed", trigger},
		{http.MethodPost, detail + "/rollback", "rollback", trigger},
		{http.MethodPost, detail + "/cancel", "cancel", []string{appaccess.PermDeliveryReleasesTrigger}},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			operation := pathItemOperations(document.Paths[tc.path])[tc.method]
			if operation == nil || isExplicitEmptySecurity(operation.Security) || operation.Permissions == nil ||
				operation.Permissions.Mode != "all" || !slices.Equal(operation.Permissions.Keys, tc.permissions) {
				t.Fatalf("unexpected OpenAPI security for %s %s: %#v", tc.method, tc.path, operation)
			}
			path := cfg.HTTP.BasePath + tc.path
			out := httptest.NewRecorder()
			replacer := strings.NewReplacer("{applicationID}", "app", "{applicationEnvironmentID}", "env", "{serviceID}", "svc", "{deploymentID}", "dep")
			router.ServeHTTP(out, httptest.NewRequest(tc.method, replacer.Replace(path), nil))
			if out.Code != http.StatusUnauthorized {
				t.Fatalf("unauthenticated request status = %d, body = %s", out.Code, out.Body)
			}
			if tc.action == "" {
				return
			}
			entry, ok := nonPlatformMutationSecuritySurface(tc.method, params.Replace(path))
			want := nonPlatformMutationEntry("DeliveryVMDeployment", tc.action, appaccess.PermDeliveryReleasesTrigger, true)
			want.AuditRequired, want.OperationRequired = true, true
			if !ok || entry != want {
				t.Fatalf("mutation security surface = %#v, want %#v", entry, want)
			}
		})
	}
}

func TestDeliveryChannelAckRouteSecurity(t *testing.T) {
	const path = "/delivery/channel-publications/"
	contract := decodeOpenAPIDocument(t).Paths[path+"{publicationID}/ack"].Post
	if contract == nil || string(contract.Security) != "[]" || contract.Permissions != nil {
		t.Fatalf("callback must have public OpenAPI security: %#v", contract)
	}
	cfg := allRoutesEnabledConfig()
	cfg.HTTP.BasePath = "/api/v1"
	deps := routeTestDependencies()
	deps.Authn = sshAgentUserParser{}
	router := New(cfg, nil, deps).Handler
	for i := 0; i < 120; i++ {
		out := serveChannelAckRouteRequest(router, http.MethodPost, cfg.HTTP.BasePath+path+"pub/ack")
		if out.Code != http.StatusNotImplemented || out.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("callback did not reach handler with an external Bearer token: %d %s", out.Code, out.Body)
		}
	}
	if out := serveChannelAckRouteRequest(router, http.MethodPost, cfg.HTTP.BasePath+path+"pub/ack"); out.Code != http.StatusTooManyRequests {
		t.Fatalf("callback rate limit status = %d; body=%s", out.Code, out.Body)
	}
	if out := serveChannelAckRouteRequest(router, http.MethodPost, cfg.HTTP.BasePath+path+"another/ack"); out.Code != http.StatusNotImplemented {
		t.Fatalf("separate publication status = %d; body=%s", out.Code, out.Body)
	}
	if out := serveChannelAckRouteRequest(router, http.MethodGet, cfg.HTTP.BasePath+path+"pub"); out.Code != http.StatusUnauthorized {
		t.Fatalf("protected publication status = %d; body=%s", out.Code, out.Body)
	}
	deps.ModuleState = disabledModuleState{}
	if out := serveChannelAckRouteRequest(New(cfg, nil, deps).Handler, http.MethodPost, cfg.HTTP.BasePath+path+"pub/ack"); out.Code != http.StatusNotFound || !strings.Contains(out.Body.String(), "module_disabled") {
		t.Fatalf("disabled module status = %d; body=%s", out.Code, out.Body)
	}
}

func serveChannelAckRouteRequest(router http.Handler, method, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(`{"status":"failed"}`))
	req.Header.Set("Authorization", "Bearer external-ack-token")
	out := httptest.NewRecorder()
	router.ServeHTTP(out, req)
	return out
}

func deliveryMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	if method == "POST" && strings.HasPrefix(path, "/api/v1/delivery/execution-tasks/") && strings.HasSuffix(path, "/control") {
		// The application resolves the allowlisted action and checks that exact
		// permission against the original task's application/environment scope.
		return nonPlatformMutationSecuritySurfaceEntry{ResourceKind: "ExecutionTask", Action: "control", PermissionKey: "delivery.execution-tasks.<action>", DynamicPermission: true, ScopeRequired: true}, true
	}
	if strings.HasPrefix(path, "/api/v1/delivery/template-updates/") {
		permission, action := appaccess.PermDeliveryApplicationsView, "preview"
		if strings.HasSuffix(path, "/batches") {
			permission, action = appaccess.PermDeliveryWorkflowsTrigger, "adopt"
		}
		if strings.HasSuffix(path, "/policies") {
			permission, action = appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, "update"), "update"
		}
		return nonPlatformMutationSecuritySurfaceEntry{ResourceKind: "TemplateAdoption", Action: action, PermissionKey: permission, DynamicPermission: true, ScopeRequired: true}, true
	}
	if strings.HasPrefix(path, "/api/v1/delivery/triggers") && !strings.HasSuffix(path, "/webhook") {
		permission := appaccess.PermDeliveryTriggersCreate
		if method == "PUT" {
			permission = appaccess.PermDeliveryTriggersUpdate
		}
		return nonPlatformMutationEntry("DeliveryTrigger", nonPlatformMutationAction(method, path), permission, true), true
	}
	if strings.HasPrefix(path, "/api/v1/delivery/template-sources") {
		return templateSourceMutationSecuritySurface(method, path)
	}
	if method == "POST" && (path == "/api/v1/delivery/documents/preview" || path == "/api/v1/delivery/documents/imports/:previewID/apply") {
		// The application service resolves create/update permission for each kind
		// and checks every Workflow target; this representative key is not a gate.
		return nonPlatformMutationSecuritySurfaceEntry{ResourceKind: "DeliveryDocumentImport", Action: "import", PermissionKey: appaccess.PermDeliveryWorkflowsTrigger, DynamicPermission: true, ScopeRequired: true}, true
	}
	for _, rule := range deliveryMutationRules {
		if !rule.matches(method, path) {
			continue
		}
		action := rule.action
		if action == "" {
			action = nonPlatformMutationAction(method, path)
		}
		permission := rule.permission
		if rule.applicationPermission {
			permission = deliveryApplicationPermission(method)
		}
		return nonPlatformMutationEntry(rule.resourceKind, action, permission, rule.scopeRequired), true
	}
	return nonPlatformMutationSecuritySurfaceEntry{}, false
}

func templateSourceMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	permission := map[string]string{"POST": appaccess.PermDeliveryTemplateSourcesCreate, "PUT": appaccess.PermDeliveryTemplateSourcesUpdate, "DELETE": appaccess.PermDeliveryTemplateSourcesDelete}[method]
	action := nonPlatformMutationAction(method, path)
	if method == "POST" && (strings.HasSuffix(path, "/sync") || strings.HasSuffix(path, "/apply")) {
		permission, action = appaccess.PermDeliveryTemplateSourcesSync, "sync"
	}
	if method == "POST" && strings.HasSuffix(path, "/detach") {
		permission, action = appaccess.PermDeliveryTemplateSourcesUpdate, "detach"
	}
	if permission == "" {
		return nonPlatformMutationSecuritySurfaceEntry{}, false
	}
	return nonPlatformMutationEntry("DeliveryTemplateSource", action, permission, true), true
}

type deliveryMutationRule struct {
	method                string
	prefix                string
	contains              string
	suffix                string
	resourceKind          string
	action                string
	permission            string
	scopeRequired         bool
	applicationPermission bool
}

func (r deliveryMutationRule) matches(method, path string) bool {
	return (r.method == "" || r.method == method) && strings.HasPrefix(path, r.prefix) &&
		(r.contains == "" || strings.Contains(path, r.contains)) &&
		(r.suffix == "" || strings.HasSuffix(path, r.suffix))
}

var deliveryMutationRules = []deliveryMutationRule{
	{method: "PUT", prefix: "/api/v1/application-environments/", contains: "/service-references/", resourceKind: "ApplicationEnvironment", action: "update", permission: appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, "update"), scopeRequired: true},
	{method: "DELETE", prefix: "/api/v1/application-environments/", contains: "/service-references/", resourceKind: "ApplicationEnvironment", action: "update", permission: appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, "update"), scopeRequired: true},

	{method: "PUT", prefix: "/api/v1/application-environments/", contains: "/service-reference-candidates/", resourceKind: "ApplicationEnvironment", action: "update", permission: appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, "update"), scopeRequired: true},
	{method: "DELETE", prefix: "/api/v1/application-environments/", contains: "/service-reference-candidates/", resourceKind: "ApplicationEnvironment", action: "update", permission: appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, "update"), scopeRequired: true},
	{method: "POST", prefix: "/api/v1/application-environments/", suffix: "/service-reference-previews", resourceKind: "ApplicationEnvironment", action: "view", permission: appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, "update"), scopeRequired: true},
	{method: "POST", prefix: "/api/v1/applications/", suffix: "/deployment-template-preview", resourceKind: "Application", action: "view", permission: appaccess.PermDeliveryApplicationsView, scopeRequired: true},
	{method: "POST", prefix: "/api/v1/deployment-templates/", suffix: "/publish", resourceKind: "DeploymentTemplate", action: "publish", permission: appaccess.PermDeliveryDeploymentTemplatesUpdate},
	{method: "POST", prefix: "/api/v1/deployment-templates", resourceKind: "DeploymentTemplate", action: "create", permission: appaccess.PermDeliveryDeploymentTemplatesCreate},
	{method: "PUT", prefix: "/api/v1/deployment-templates/", resourceKind: "DeploymentTemplate", action: "update", permission: appaccess.PermDeliveryDeploymentTemplatesUpdate},
	{method: "DELETE", prefix: "/api/v1/deployment-templates/", resourceKind: "DeploymentTemplate", action: "delete", permission: appaccess.PermDeliveryDeploymentTemplatesDelete},
	{method: "POST", prefix: "/api/v1/delivery/manifest-deployments/", suffix: "/repair", resourceKind: "ManifestDeployment", action: "repair", permission: appaccess.PermDeliveryManifestDriftRepair, scopeRequired: true},
	{method: "POST", prefix: "/api/v1/delivery/manifest-deployments/", suffix: "/adopt", resourceKind: "ManifestDeployment", action: "adopt", permission: appaccess.PermDeliveryManifestDriftAdopt, scopeRequired: true},
	{method: "POST", prefix: "/api/v1/delivery/manifest-deployments/", resourceKind: "ManifestDeployment", action: "trigger", permission: appaccess.PermDeliveryManifestDeploymentsManage, scopeRequired: true},
	{method: "POST", prefix: "/api/v1/delivery/manifest-delivery-intents/", resourceKind: "ManifestDeliveryIntent", action: "update", permission: appaccess.PermDeliveryApplicationsUpdate, scopeRequired: true},
	{method: "PUT", prefix: "/api/v1/delivery/manifest-packages/", suffix: "/source", resourceKind: "ManifestSource", permission: appaccess.PermDeliveryManifestSourcesManage, scopeRequired: true},
	{method: "POST", prefix: "/api/v1/delivery/manifest-packages/", suffix: "/sync", resourceKind: "ManifestSource", action: "sync", permission: appaccess.PermDeliveryManifestSourcesManage, scopeRequired: true},
	{method: "POST", prefix: "/api/v1/delivery/manifest-sources/", suffix: "/webhook", resourceKind: "ManifestSource", action: "sync", permission: appaccess.PermDeliveryManifestSourcesManage, scopeRequired: true},
	{method: "POST", prefix: "/api/v1/delivery/manifest-packages/", suffix: "/preflight", resourceKind: "ManifestDeployment", action: "preflight", permission: appaccess.PermDeliveryManifestDeploymentsManage, scopeRequired: true},
	{method: "POST", prefix: "/api/v1/delivery/manifest-packages/", suffix: "/render", resourceKind: "ManifestPackage", action: "view", permission: appaccess.PermDeliveryApplicationsView, scopeRequired: true},
	{method: "POST", prefix: "/api/v1/delivery/manifest-packages/", suffix: "/delivery-intents", resourceKind: "ManifestDeliveryIntent", action: "create", permission: appaccess.PermDeliveryApplicationsUpdate, scopeRequired: true},
	{prefix: "/api/v1/delivery/manifest-bindings", resourceKind: "ManifestBinding", permission: appaccess.PermDeliveryManifestDeploymentsManage, scopeRequired: true},
	{method: "POST", prefix: "/api/v1/delivery/manifest-packages/", suffix: "/bindings", resourceKind: "ManifestBinding", permission: appaccess.PermDeliveryManifestDeploymentsManage, scopeRequired: true},
	{method: "POST", prefix: "/api/v1/delivery/manifest-packages/", suffix: "/publish", resourceKind: "ManifestPackage", action: "publish", permission: appaccess.PermDeliveryReleasesTrigger, scopeRequired: true},
	{method: "DELETE", prefix: "/api/v1/delivery/manifest-packages/", resourceKind: "ManifestPackage", permission: appaccess.PermDeliveryApplicationsDelete, scopeRequired: true},
	{prefix: "/api/v1/delivery/manifest-packages", resourceKind: "ManifestPackage", permission: appaccess.PermDeliveryApplicationsUpdate, scopeRequired: true},
	{prefix: "/api/v1/repositories", resourceKind: "Repository", permission: appaccess.PermDeliveryRegistriesManage},
	{method: "POST", prefix: "/api/v1/applications/", suffix: "/helm-chart", resourceKind: "Application", action: "view", permission: appaccess.PermDeliveryApplicationsView, scopeRequired: true},
	{method: "GET", prefix: "/api/v1/applications/", suffix: "/buildpacks-capability", resourceKind: "Application", action: "view", permission: appaccess.PermDeliveryApplicationsView, scopeRequired: true},
	{prefix: "/api/v1/applications/", contains: "/services", resourceKind: "ApplicationService", permission: appaccess.PermDeliveryApplicationServicesManage, scopeRequired: true},
	{prefix: "/api/v1/applications", resourceKind: "Application", scopeRequired: true, applicationPermission: true},
	{prefix: "/api/v1/application-environments", resourceKind: "ApplicationEnvironment", permission: appaccess.PermDeliveryApplicationEnvManage, scopeRequired: true},
	{method: "POST", prefix: "/api/v1/build-templates/", suffix: "/publish", resourceKind: "BuildTemplate", action: "publish", permission: appaccess.ManagedActionPermission(appaccess.PermDeliveryBuildTemplatesManage, "update"), scopeRequired: true},
	{prefix: "/api/v1/build-templates", resourceKind: "BuildTemplate", permission: appaccess.PermDeliveryBuildTemplatesManage, scopeRequired: true},
	{method: "POST", prefix: "/api/v1/workflow-templates/", suffix: "/publish", resourceKind: "WorkflowTemplate", action: "publish", permission: appaccess.ManagedActionPermission(appaccess.PermDeliveryWorkflowTemplatesManage, "update"), scopeRequired: true},
	{prefix: "/api/v1/workflow-templates", resourceKind: "WorkflowTemplate", permission: appaccess.PermDeliveryWorkflowTemplatesManage, scopeRequired: true},
	{prefix: "/api/v1/builds/trigger", resourceKind: "Build", action: "trigger", permission: appaccess.PermDeliveryBuildsTrigger, scopeRequired: true},
	{method: "POST", prefix: "/api/v1/delivery-batches/", suffix: "/cancel", resourceKind: "DeliveryBatch", action: "cancel", permission: appaccess.PermDeliveryWorkflowsTrigger, scopeRequired: true},
	{method: "POST", prefix: "/api/v1/delivery-batches", resourceKind: "DeliveryBatch", action: "trigger", permission: appaccess.PermDeliveryWorkflowsTrigger, scopeRequired: true},
	{prefix: "/api/v1/delivery-workflows", resourceKind: "DeliveryWorkflow", permission: appaccess.PermDeliveryWorkflowsTrigger, scopeRequired: true},
	{method: "POST", prefix: "/api/v1/workflow-requests", resourceKind: "WorkflowRequest", action: "trigger", permission: appaccess.PermDeliveryWorkflowsTrigger, scopeRequired: true},
	{prefix: "/api/v1/workflows/", suffix: "/approve", resourceKind: "WorkflowApproval", action: "approve", permission: appaccess.PermDeliveryWorkflowsTrigger, scopeRequired: true},
	{prefix: "/api/v1/workflows/", suffix: "/reject", resourceKind: "WorkflowApproval", action: "reject", permission: appaccess.PermDeliveryWorkflowsTrigger, scopeRequired: true},
	{prefix: "/api/v1/registries", resourceKind: "RegistryConnection", permission: appaccess.PermDeliveryRegistriesManage},
	{prefix: "/api/v1/releases/trigger", resourceKind: "Release", action: "trigger", permission: appaccess.PermDeliveryReleasesTrigger, scopeRequired: true},
	{method: "POST", prefix: "/api/v1/delivery/execution-tasks/", suffix: "/rollout", resourceKind: "ManifestDeployment", action: "trigger", permission: appaccess.PermDeliveryManifestDeploymentsManage, scopeRequired: true},
	{prefix: "/api/v1/delivery/blueprints", contains: "/render-spec", resourceKind: "DeliveryBlueprint", action: "render", permission: appaccess.PermDeliveryApplicationsCreate, scopeRequired: true},
	{prefix: "/api/v1/delivery/blueprints", contains: "/bootstrap-application", resourceKind: "DeliveryBlueprint", action: "bootstrap", permission: appaccess.PermDeliveryApplicationsCreate, scopeRequired: true},
	{prefix: "/api/v1/delivery/blueprints", resourceKind: "DeliveryBlueprint", permission: appaccess.PermDeliveryApplicationsCreate, scopeRequired: true},
	{prefix: "/api/v1/delivery/drafts", suffix: "/confirm", resourceKind: "DeliveryDraft", action: "confirm", permission: appaccess.PermDeliveryApplicationsUpdate, scopeRequired: true},
	{prefix: "/api/v1/delivery/drafts", resourceKind: "DeliveryDraft", permission: appaccess.PermDeliveryApplicationsUpdate, scopeRequired: true},
	{prefix: "/api/v1/delivery/plans", suffix: "/confirm", resourceKind: "DeliveryPlan", action: "confirm", permission: appaccess.PermDeliveryWorkflowsTrigger, scopeRequired: true},
	{prefix: "/api/v1/delivery/plans", resourceKind: "DeliveryPlan", permission: appaccess.PermDeliveryApplicationsView, scopeRequired: true},
}

func monitoringMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	switch {
	case path == "/api/v1/observability/metrics/query" || path == "/api/v1/observability/traces/query":
		return nonPlatformMutationEntry("ObservabilitySignal", "query", appaccess.PermObserveMonitoringView, false), true
	case strings.HasPrefix(path, "/api/v1/observability/dashboards"):
		action := "create"
		if method == "DELETE" {
			action = "delete"
		}
		return nonPlatformMutationEntry("ObservabilityDashboard", action, appaccess.ManagedActionPermission(appaccess.PermObserveDashboardsManage, action), false), true
	case strings.HasPrefix(path, "/api/v1/observability/data-sources"):
		return nonPlatformMutationEntry("ObservabilityDataSource", nonPlatformMutationAction(method, path), appaccess.PermObserveLogDataSourcesManage, false), true
	case strings.HasPrefix(path, "/api/v1/alerts/"):
		return nonPlatformMutationEntry("Alert", monitoringAlertAction(path), monitoringAlertPermission(path), false), true
	case strings.HasPrefix(path, "/api/v1/alert-events/"):
		return nonPlatformMutationEntry("AlertEvent", monitoringAlertAction(path), appaccess.PermObserveAlertsAcknowledge, false), true
	case strings.HasPrefix(path, "/api/v1/healing-runs/"):
		return nonPlatformMutationEntry("HealingRun", nonPlatformMutationAction(method, path), appaccess.PermObserveHealingManage, false), true
	case strings.HasPrefix(path, "/api/v1/alert-integrations"):
		return nonPlatformMutationEntry("AlertIntegration", nonPlatformMutationAction(method, path), appaccess.PermObserveAlertIntegrationsManage, false), true
	case strings.HasPrefix(path, "/api/v1/alert-rules"):
		return nonPlatformMutationEntry("AlertRule", nonPlatformMutationAction(method, path), appaccess.PermObserveAlertRulesManage, false), true
	case strings.HasPrefix(path, "/api/v1/notification-policies"):
		return nonPlatformMutationEntry("NotificationPolicy", nonPlatformMutationAction(method, path), appaccess.PermObserveNotificationsManage, false), true
	case strings.HasPrefix(path, "/api/v1/notification-templates"):
		return nonPlatformMutationEntry("NotificationTemplate", nonPlatformMutationAction(method, path), appaccess.PermObserveNotificationsManage, false), true
	case strings.HasPrefix(path, "/api/v1/healing-policies"):
		return nonPlatformMutationEntry("HealingPolicy", nonPlatformMutationAction(method, path), appaccess.PermObserveHealingManage, false), true
	case strings.HasPrefix(path, "/api/v1/oncall/"):
		return nonPlatformMutationEntry("OnCallConfig", nonPlatformMutationAction(method, path), appaccess.PermObserveOncallManage, false), true
	case strings.HasPrefix(path, "/api/v1/alert-silences"):
		return nonPlatformMutationEntry("AlertSilence", nonPlatformMutationAction(method, path), appaccess.PermObserveAlertsManage, false), true
	case strings.HasPrefix(path, "/api/v1/notification-channels"):
		return nonPlatformMutationEntry("NotificationChannel", nonPlatformMutationAction(method, path), appaccess.PermObserveNotificationsManage, false), true
	}
	return nonPlatformMutationSecuritySurfaceEntry{}, false
}

func runtimeMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	if strings.HasPrefix(path, "/api/v1/docker/") {
		return dockerRuntimeMutationSecuritySurface(method, path)
	}
	if entry, ok := vmSSHMutationSecuritySurface(method, path); ok {
		return entry, true
	}
	switch {
	case strings.HasPrefix(path, "/api/v1/compute/provider-instances/"):
		entry := nonPlatformMutationEntry("ComputeProviderInstance", nonPlatformMutationAction(method, path), appaccess.PermWorkspaceResourceView, false)
		entry.DynamicPermission = true
		return entry, true
	case strings.HasPrefix(path, "/api/v1/compute/resources/"):
		entry := nonPlatformMutationEntry("ComputeResource", nonPlatformMutationAction(method, path), appaccess.PermWorkspaceResourceView, false)
		entry.DynamicPermission = true
		return entry, true
	case strings.HasPrefix(path, "/api/v1/virtualization/clusters"):
		action := nonPlatformMutationAction(method, path)
		permissionKey := appaccess.ManagedActionPermission(appaccess.PermVirtualizationClustersManage, action)
		if action == "sync" {
			permissionKey = appaccess.ManagedActionPermission(appaccess.PermVirtualizationSyncManage, action)
		}
		return nonPlatformMutationEntry("VirtualizationCluster", action, permissionKey, false), true
	case path == "/api/v1/virtualization/capacity/check":
		return nonPlatformMutationEntry("VirtualizationCapacity", "check", appaccess.PermVirtualizationVMsView, false), true
	case strings.HasPrefix(path, "/api/v1/virtualization/worker-pools"):
		entry := nonPlatformMutationEntry("VirtualizationWorkerPool", nonPlatformMutationAction(method, path), appaccess.PermVirtualizationClustersManage, false)
		entry.DynamicPermission = true
		return entry, true
	case path == "/api/v1/virtualization/vms/plan":
		return nonPlatformMutationEntry("VirtualMachinePlan", "plan", appaccess.PermVirtualizationVMsView, false), true
	case path == "/api/v1/virtualization/vms":
		return nonPlatformMutationEntry("VirtualMachine", "create", appaccess.PermVirtualizationVMsCreate, false), true
	case strings.HasPrefix(path, "/api/v1/virtualization/vms"):
		entry := nonPlatformMutationEntry("VirtualMachine", nonPlatformMutationAction(method, path), appaccess.PermVirtualizationVMsManage, false)
		entry.DynamicPermission = true
		return entry, true
	case strings.HasPrefix(path, "/api/v1/virtualization/images"):
		return nonPlatformMutationEntry("VirtualizationImage", nonPlatformMutationAction(method, path), appaccess.PermVirtualizationImagesManage, false), true
	case strings.HasPrefix(path, "/api/v1/virtualization/flavors"):
		return nonPlatformMutationEntry("VirtualizationFlavor", nonPlatformMutationAction(method, path), appaccess.PermVirtualizationFlavorsManage, false), true
	case strings.HasPrefix(path, "/api/v1/virtualization/operations/"):
		return nonPlatformMutationEntry("VirtualizationOperation", nonPlatformMutationAction(method, path), appaccess.PermVirtualizationOperationsManage, false), true
	case path == "/api/v1/virtualization/sync":
		return nonPlatformMutationEntry("VirtualizationSync", "sync", appaccess.PermVirtualizationSyncManage, false), true
	}
	return nonPlatformMutationSecuritySurfaceEntry{}, false
}

func dockerRuntimeMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	if entry, ok := dockerNativeTerminalSecuritySurface(path); ok {
		return entry, true
	}
	switch {
	case strings.HasPrefix(path, "/api/v1/docker/hosts/") && strings.HasSuffix(path, "/configuration-deletion"):
		return nonPlatformMutationEntry("DockerHost", "delete", appaccess.PermDockerHostsManage, false), true
	case strings.HasPrefix(path, "/api/v1/docker/projects/") && strings.HasSuffix(path, "/configuration-deletion"):
		return nonPlatformMutationEntry("DockerProject", "delete", appaccess.PermDockerProjectsManage, false), true
	case path == "/api/v1/docker/hosts/quick-create/plan":
		return nonPlatformMutationEntry("DockerHostPlan", "plan", appaccess.PermDockerHostsView, false), true
	case strings.HasPrefix(path, "/api/v1/docker/hosts/") && strings.HasSuffix(path, "/agent-installation"):
		return nonPlatformMutationEntry("DockerHost", "update", appaccess.PermDockerHostsManage, false), true
	case strings.HasPrefix(path, "/api/v1/docker/hosts"):
		return nonPlatformMutationEntry("DockerHost", nonPlatformMutationAction(method, path), appaccess.PermDockerHostsManage, false), true
	case strings.HasPrefix(path, "/api/v1/docker/projects") && strings.HasSuffix(path, "/deploy/plan"):
		return nonPlatformMutationEntry("DockerProjectPlan", "plan", appaccess.PermDockerProjectsView, false), true
	case strings.HasPrefix(path, "/api/v1/docker/projects") && strings.HasSuffix(path, "/deploy"):
		return nonPlatformMutationEntry("DockerProject", "deploy", appaccess.PermDockerProjectsDeploy, false), true
	case strings.HasPrefix(path, "/api/v1/docker/projects"):
		return nonPlatformMutationEntry("DockerProject", nonPlatformMutationAction(method, path), appaccess.PermDockerProjectsManage, false), true
	case strings.HasPrefix(path, "/api/v1/docker/containers/start"):
		return nonPlatformMutationEntry("DockerContainer", "start", appaccess.PermDockerServicesManage, false), true
	case strings.HasPrefix(path, "/api/v1/docker/services/"):
		entry := nonPlatformMutationEntry("DockerService", nonPlatformMutationAction(method, path), appaccess.PermDockerServicesManage, false)
		entry.DynamicPermission = strings.HasSuffix(path, "/actions")
		return entry, true
	case strings.HasPrefix(path, "/api/v1/docker/ports"):
		return nonPlatformMutationEntry("DockerPortMapping", nonPlatformMutationAction(method, path), appaccess.PermDockerPortsManage, false), true
	case strings.HasPrefix(path, "/api/v1/docker/operations/"):
		return nonPlatformMutationEntry("DockerOperation", nonPlatformMutationAction(method, path), appaccess.PermDockerOperationsManage, false), true
	}
	return nonPlatformMutationSecuritySurfaceEntry{}, false
}

func dockerNativeTerminalSecuritySurface(path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	if strings.HasPrefix(path, "/api/v1/docker/projects/") && (strings.HasSuffix(path, "/terminal-sessions") || strings.HasSuffix(path, "/terminal-sessions/:sessionID")) {
		return nonPlatformMutationEntry("DockerNativeTerminal", "terminal", appaccess.PermDockerServicesManage, false), true
	}
	return nonPlatformMutationSecuritySurfaceEntry{}, false
}

func copilotMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	if entry, ok := copilotConfigurationMutationSecuritySurface(method, path); ok {
		return entry, true
	}
	return copilotSessionMutationSecuritySurface(method, path)
}

func copilotConfigurationMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	switch {
	case strings.HasPrefix(path, "/api/v1/copilot/agent-runs/"):
		return nonPlatformMutationEntry("AgentRun", "cancel", appaccess.PermObserveAIInspectionManage, false), true
	case strings.HasPrefix(path, "/api/v1/copilot/data-sources"):
		action := nonPlatformMutationAction(method, path)
		permission := appaccess.PermAIDataSourcesUpdate
		switch action {
		case "create":
			permission = appaccess.PermAIDataSourcesCreate
		case "validate":
			permission = appaccess.PermAIDataSourcesValidate
		}
		return nonPlatformMutationEntry("CopilotDataSource", action, permission, false), true
	case strings.HasPrefix(path, "/api/v1/copilot/analysis-profiles"):
		return nonPlatformMutationEntry("CopilotAnalysisProfile", nonPlatformMutationAction(method, path), appaccess.PermObserveAIInspectionManage, false), true
	case strings.HasPrefix(path, "/api/v1/copilot/automation-policies"):
		return nonPlatformMutationEntry("CopilotAutomationPolicy", nonPlatformMutationAction(method, path), appaccess.PermObserveAIInspectionManage, false), true
	case strings.HasPrefix(path, "/api/v1/copilot/root-cause/runs"):
		return nonPlatformMutationEntry("RootCauseRun", "run", appaccess.PermObserveAIRootCauseRun, false), true
	case strings.HasPrefix(path, "/api/v1/copilot/global-assistant/events"):
		return nonPlatformMutationEntry("AIWorkbenchGlobalAssistant", "record-event", appaccess.PermObserveAIChatUse, false), true
	default:
		return nonPlatformMutationSecuritySurfaceEntry{}, false
	}
}

func copilotSessionMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	if entry, ok := personalGuestMutationSecuritySurface(path); ok {
		return entry, true
	}
	switch {
	case strings.HasPrefix(path, "/api/v1/copilot/assistant/access/requests/"):
		return nonPlatformMutationEntry("PersonalAgentAccess", "decide", appaccess.PermAIEnvironmentsUpdate, true), true
	case path == "/api/v1/copilot/assistant/access":
		return nonPlatformMutationEntry("PersonalAgentAccess", "request", appaccess.PermObserveAIChatUse, false), true
	case path == "/api/v1/copilot/assistant/sessions":
		return nonPlatformMutationEntry("CopilotSession", "create", appaccess.PermObserveAIChatUse, false), true
	case strings.HasPrefix(path, "/api/v1/copilot/assistant/feed/"):
		return nonPlatformMutationEntry("PersonalFeed", nonPlatformMutationAction(method, path), appaccess.PermObserveAIChatUse, false), true
	case path == "/api/v1/copilot/assistant/environment/export":
		return nonPlatformMutationEntry("PersonalEnvironment", "export", appaccess.PermObserveAIChatUse, true), true
	case path == "/api/v1/copilot/assistant/environment":
		return nonPlatformMutationEntry("PersonalEnvironment", "change", appaccess.PermObserveAIChatUse, true), true
	case path == "/api/v1/copilot/assistant" || path == "/api/v1/copilot/assistant/avatar":
		return nonPlatformMutationEntry("PersonalAssistant", nonPlatformMutationAction(method, path), appaccess.PermObserveAIChatUse, false), true
	case strings.HasPrefix(path, "/api/v1/copilot/sessions") && strings.Contains(path, "/inspection-task"):
		return nonPlatformMutationEntry("InspectionTask", "create", appaccess.PermObserveAIInspectionManage, false), true
	case strings.HasPrefix(path, "/api/v1/copilot/sessions") && strings.Contains(path, "/analyze"):
		return nonPlatformMutationEntry("CopilotSession", "analyze", appaccess.PermObserveAIChatUse, false), true
	case strings.HasPrefix(path, "/api/v1/copilot/sessions") && strings.Contains(path, "/messages"):
		return nonPlatformMutationEntry("CopilotMessage", "create", appaccess.PermObserveAIChatUse, false), true
	case method == "PUT" && path == "/api/v1/copilot/sessions/:sessionID/runtime-profile":
		return nonPlatformMutationEntry("WorkbenchRuntimeProfile", "select", appaccess.PermObserveAIChatUse, false), true
	case strings.HasPrefix(path, "/api/v1/copilot/sessions"):
		return nonPlatformMutationEntry("CopilotSession", nonPlatformMutationAction(method, path), appaccess.PermObserveAIChatUse, false), true
	}
	return copilotInspectionMutationSecuritySurface(method, path)
}

func copilotInspectionMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	switch {
	case strings.HasPrefix(path, "/api/v1/copilot/inspection-tasks") && strings.Contains(path, "/execute"):
		return nonPlatformMutationEntry("InspectionTask", "execute", appaccess.PermObserveAIInspectionRun, false), true
	case strings.HasPrefix(path, "/api/v1/copilot/inspection-runs/") && strings.Contains(path, "/session"):
		return nonPlatformMutationEntry("InspectionRun", "create-session", appaccess.PermObserveAIChatUse, false), true
	case strings.HasPrefix(path, "/api/v1/copilot/inspection-tasks"):
		return nonPlatformMutationEntry("InspectionTask", nonPlatformMutationAction(method, path), appaccess.PermObserveAIInspectionManage, false), true
	}
	return nonPlatformMutationSecuritySurfaceEntry{}, false
}

func systemMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	switch {
	case strings.HasPrefix(path, "/api/v1/menus"):
		return nonPlatformMutationEntry("Menu", nonPlatformMutationAction(method, path), appaccess.PermSystemMenusManage, false), true
	case strings.HasPrefix(path, "/api/v1/announcements/") && strings.HasSuffix(path, "/read"):
		return nonPlatformMutationEntry("Announcement", "read", appaccess.PermSystemAnnouncementsView, false), true
	case strings.HasPrefix(path, "/api/v1/announcements"):
		return nonPlatformMutationEntry("Announcement", nonPlatformMutationAction(method, path), appaccess.PermSystemAnnouncementsManage, false), true
	}
	return nonPlatformMutationSecuritySurfaceEntry{}, false
}

func accessMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	switch {
	case strings.HasPrefix(path, "/api/v1/access/identity-links") || strings.HasPrefix(path, "/api/v1/access/identity-link-suppressions"):
		return nonPlatformMutationEntry("IdentityLink", "unlink", appaccess.ManagedActionPermission(appaccess.PermAccessIdentityLinkManage, "unlink"), false), true
	case strings.HasPrefix(path, "/api/v1/access/directory-conflicts"):
		return nonPlatformMutationEntry("DirectoryConflict", "resolve", appaccess.ManagedActionPermission(appaccess.PermAccessDirectoryPeopleManage, "resolve"), false), true
	case strings.HasPrefix(path, "/api/v1/access/directory-connections") && (strings.Contains(path, "/sync") || strings.HasSuffix(path, "/validate") || strings.Contains(path, "/runs/")):
		return nonPlatformMutationEntry("DirectorySyncRun", nonPlatformMutationAction(method, path), appaccess.PermAccessDirectorySync, false), true
	case strings.HasPrefix(path, "/api/v1/access/directory-connections"):
		return nonPlatformMutationEntry("DirectoryConnection", nonPlatformMutationAction(method, path), appaccess.PermAccessDirectoryManage, false), true
	case (strings.HasPrefix(path, "/api/v1/access/users/") || strings.HasPrefix(path, "/api/v1/access/teams/")) && strings.Contains(path, "/scope-grants"):
		return nonPlatformMutationEntry("ScopeGrant", nonPlatformMutationAction(method, path), appaccess.PermAccessScopeGrantsManage, false), true
	case strings.HasPrefix(path, "/api/v1/access/users"):
		return nonPlatformMutationEntry("AccessUser", accessRouteAction(method, path), appaccess.PermAccessUsersManage, false), true
	case strings.HasPrefix(path, "/api/v1/access/roles"):
		return nonPlatformMutationEntry("AccessRole", nonPlatformMutationAction(method, path), appaccess.PermAccessRolesManage, false), true
	case strings.HasPrefix(path, "/api/v1/access/teams"):
		return nonPlatformMutationEntry("AccessTeam", nonPlatformMutationAction(method, path), appaccess.PermAccessGroupsManage, false), true
	case strings.HasPrefix(path, "/api/v1/access/policies"):
		return nonPlatformMutationEntry("AccessPolicy", nonPlatformMutationAction(method, path), appaccess.PermAccessPoliciesManage, false), true
	}
	return nonPlatformMutationSecuritySurfaceEntry{}, false
}

func aiGatewayMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	switch {
	case strings.HasPrefix(path, "/api/v1/ai-gateway/llm/"):
		return nonPlatformMutationEntry("AIGatewayLLMRelayInvocation", "invoke", appaccess.PermAIGatewayRelayInvoke, true), true
	case strings.HasPrefix(path, "/api/v1/ai-gateway/relay/"):
		return nonPlatformMutationEntry("AIGatewayLLMRelay", nonPlatformMutationAction(method, path), appaccess.PermAIGatewayRelayManage, false), true
	case path == "/api/v1/ai-gateway/tasks" || strings.HasPrefix(path, "/api/v1/ai-gateway/tasks/"):
		return nonPlatformMutationEntry("AIGatewayCapabilityTask", nonPlatformMutationAction(method, path), appaccess.PermAIGatewayInvoke, true), true
	case strings.HasPrefix(path, "/api/v1/ai-gateway/tools/"):
		return nonPlatformMutationEntry("AIGatewayToolInvocation", "invoke", appaccess.PermAIGatewayInvoke, true), true
	case strings.HasPrefix(path, "/api/v1/ai-gateway/resources/read"):
		return nonPlatformMutationEntry("AIGatewayResourceRead", "read", appaccess.PermAIGatewayInvoke, true), true
	case strings.HasPrefix(path, "/api/v1/ai-gateway/prompts/get"):
		return nonPlatformMutationEntry("AIGatewayPrompt", "get", appaccess.PermAIGatewayInvoke, true), true
	case strings.HasPrefix(path, "/api/v1/ai-gateway/approval-requests/"):
		return nonPlatformMutationEntry("AIGatewayApprovalRequest", nonPlatformMutationAction(method, path), appaccess.PermAIGatewayApprovalsManage, true), true
	case strings.HasPrefix(path, "/api/v1/ai-gateway/personal-access-tokens"):
		return nonPlatformMutationEntry("AIGatewayPersonalAccessToken", nonPlatformMutationAction(method, path), appaccess.PermAIGatewayTokensManage, false), true
	case strings.HasPrefix(path, "/api/v1/ai-gateway/service-accounts"):
		return nonPlatformMutationEntry("AIGatewayServiceAccount", nonPlatformMutationAction(method, path), appaccess.PermAIGatewayTokensManage, false), true
	case strings.HasPrefix(path, "/api/v1/ai-gateway/service-account-tokens"):
		return nonPlatformMutationEntry("AIGatewayServiceAccountToken", nonPlatformMutationAction(method, path), appaccess.PermAIGatewayTokensManage, false), true
	case strings.HasPrefix(path, "/api/v1/ai-gateway/ai-clients"):
		return nonPlatformMutationEntry("AIGatewayAIClient", nonPlatformMutationAction(method, path), appaccess.PermAIGatewayClientsManage, false), true
	case strings.HasPrefix(path, "/api/v1/ai-gateway/tool-grants"):
		return nonPlatformMutationEntry("AIGatewayToolGrant", nonPlatformMutationAction(method, path), appaccess.PermAIGatewayGrantsManage, false), true
	case strings.HasPrefix(path, "/api/v1/ai-gateway/access-policies"):
		return nonPlatformMutationEntry("AIGatewayAccessPolicy", nonPlatformMutationAction(method, path), appaccess.PermAIGatewayPoliciesManage, false), true
	case strings.HasPrefix(path, "/api/v1/ai-gateway/skill-bindings"):
		return nonPlatformMutationEntry("AIGatewaySkillBinding", nonPlatformMutationAction(method, path), appaccess.PermAIGatewaySkillsManage, false), true
	}
	return nonPlatformMutationSecuritySurfaceEntry{}, false
}

func pluginMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	switch {
	case method == http.MethodPost && path == "/api/v1/plugins/:pluginID/actions":
		entry := nonPlatformMutationEntry("Plugin", "invoke", appaccess.PermPluginConfigure, false)
		// The active actions use plugin.configure, diagnostic reads use plugin.view,
		// and both check the installed manifest's required permissions.
		entry.DynamicPermission = true
		return entry, true
	case path == "/api/v1/plugins/repository/install" || strings.HasPrefix(path, "/api/v1/plugins/install"):
		return nonPlatformMutationEntry("Plugin", "install", appaccess.PermPluginInstall, false), true
	case strings.HasPrefix(path, "/api/v1/plugins/") && strings.HasSuffix(path, "/config"):
		return nonPlatformMutationEntry("PluginConfig", "update", appaccess.PermPluginConfigure, false), true
	case strings.HasPrefix(path, "/api/v1/plugins/") && (strings.HasSuffix(path, "/enable") || strings.HasSuffix(path, "/disable")):
		return nonPlatformMutationEntry("Plugin", "lifecycle", appaccess.PermPluginLifecycle, false), true
	case strings.HasPrefix(path, "/api/v1/plugins/") && (strings.HasSuffix(path, "/activate") || strings.HasSuffix(path, "/rollback")):
		return nonPlatformMutationEntry("Plugin", "lifecycle", appaccess.PermPluginLifecycle, false), true
	case strings.HasPrefix(path, "/api/v1/plugins/") && strings.HasSuffix(path, "/upgrade"):
		return nonPlatformMutationEntry("Plugin", "upgrade", appaccess.PermPluginUpgrade, false), true
	case method == "DELETE" && strings.HasPrefix(path, "/api/v1/plugins/"):
		return nonPlatformMutationEntry("Plugin", "remove", appaccess.PermPluginRemove, false), true
	case strings.HasPrefix(path, "/api/v1/plugins/"):
		return nonPlatformMutationEntry("Plugin", nonPlatformMutationAction(method, path), appaccess.PermPluginConfigure, false), true
	}
	return nonPlatformMutationSecuritySurfaceEntry{}, false
}

func secretMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	switch {
	case method == "POST" && strings.HasSuffix(path, "/revoke"):
		return nonPlatformMutationEntry("SecretVersion", "revoke", appaccess.PermSecretRevoke, true), true
	case method == "POST" && strings.Contains(path, "/versions"):
		return nonPlatformMutationEntry("SecretVersion", "rotate", appaccess.PermSecretRotate, true), true
	case method == "POST" && (path == "/api/v1/secrets" || path == "/api/v1/secrets/generate-ssh-key"):
		return nonPlatformMutationEntry("Secret", "create", appaccess.PermSecretCreate, true), true
	case (method == "PATCH" || method == "DELETE") && strings.HasPrefix(path, "/api/v1/secrets/"):
		return nonPlatformMutationEntry("Secret", "update", appaccess.PermSecretUpdate, true), true
	}
	return nonPlatformMutationSecuritySurfaceEntry{}, false
}

func identityMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	switch {
	case method == "POST" && path == "/api/v1/portal/inbox/:itemId/decide":
		return nonPlatformMutationEntry("PortalInboxItem", "decide", appaccess.PermIdentityPortalView, true), true
	case method == "PUT" && path == "/api/v1/portal/onboarding/state":
		return nonPlatformMutationEntry("PortalOnboardingState", "update", appaccess.PermIdentityPortalView, false), true
	case strings.HasPrefix(path, "/api/v1/portal/applications/") && strings.HasSuffix(path, "/launch"):
		return nonPlatformMutationEntry("IdentityApplicationLaunch", "launch", appaccess.PermIdentityPortalView, false), true
	case strings.HasPrefix(path, "/api/v1/portal/applications/") && strings.HasSuffix(path, "/favorite"):
		return nonPlatformMutationEntry("IdentityApplicationFavorite", nonPlatformMutationAction(method, path), appaccess.PermIdentityPortalView, false), true
	case strings.HasPrefix(path, "/api/v1/identity/applications"):
		return nonPlatformMutationEntry("IdentityApplication", nonPlatformMutationAction(method, path), appaccess.PermIdentityApplicationsManage, false), true
	case strings.HasPrefix(path, "/api/v1/identity/policies"):
		return nonPlatformMutationEntry("IdentityPolicy", nonPlatformMutationAction(method, path), appaccess.PermIdentityPoliciesManage, false), true
	case strings.HasPrefix(path, "/api/v1/identity/saml"):
		permission := appaccess.PermSettingsIdentityManage
		if strings.Contains(path, "/certificates/") {
			permission = appaccess.PermIdentityProvidersManage
		}
		return nonPlatformMutationEntry("SAMLIdentity", nonPlatformMutationAction(method, path), permission, false), true
	case strings.HasPrefix(path, "/api/v1/identity/users/") && strings.Contains(path, "/mfa/"):
		return nonPlatformMutationEntry("MFACredential", nonPlatformMutationAction(method, path), appaccess.PermAccessUsersManage, false), true
	case strings.HasPrefix(path, "/api/v1/identity/outposts"):
		return nonPlatformMutationEntry("IdentityOutpost", identityOutpostMutationAction(method, path), appaccess.PermIdentityOutpostsManage, false), true
	case strings.HasPrefix(path, "/api/v1/identity/providers") && strings.Contains(path, "/oidc-clients"):
		return nonPlatformMutationEntry("IdentityOIDCClient", nonPlatformMutationAction(method, path), appaccess.PermIdentityProvidersManage, false), true
	case strings.HasPrefix(path, "/api/v1/identity/providers"):
		return nonPlatformMutationEntry("IdentityProvider", nonPlatformMutationAction(method, path), appaccess.PermIdentityProvidersManage, false), true
	case strings.HasPrefix(path, "/api/v1/identity/oidc-clients"):
		return nonPlatformMutationEntry("IdentityOIDCClient", nonPlatformMutationAction(method, path), appaccess.PermIdentityProvidersManage, false), true
	}
	return nonPlatformMutationSecuritySurfaceEntry{}, false
}

func settingsMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	switch {
	case strings.HasPrefix(path, "/api/v1/system-integrations"):
		return nonPlatformMutationEntry("SystemIntegration", nonPlatformMutationAction(method, path), appaccess.PermSettingsSystemIntegrationsManage, false), true
	case method == "PUT" && path == "/api/v1/settings/backups/config":
		return nonPlatformMutationEntry("ControlPlaneBackupConfig", "update", appaccess.PermSettingsBackupManage, false), true
	case method == "POST" && path == "/api/v1/settings/backups/config/test":
		return nonPlatformMutationEntry("ControlPlaneBackupConfig", "test", appaccess.PermSettingsBackupManage, false), true
	case method == "POST" && path == "/api/v1/settings/backups":
		return nonPlatformMutationEntry("ControlPlaneBackup", "create", appaccess.PermSettingsBackupManage, false), true
	case method == "POST" && path == "/api/v1/settings/backups/:backupId/restore":
		return nonPlatformMutationEntry("ControlPlaneBackup", "restore", appaccess.PermSettingsBackupManage, false), true
	case method == "DELETE" && path == "/api/v1/settings/backups/:backupId":
		return nonPlatformMutationEntry("ControlPlaneBackup", "delete", appaccess.PermSettingsBackupManage, false), true
	case strings.HasPrefix(path, "/api/v1/settings/runtime-config"):
		return nonPlatformMutationEntry("RuntimeConfigRevision", nonPlatformMutationAction(method, path), appaccess.PermSettingsRuntimeConfigManage, false), true
	case strings.HasPrefix(path, "/api/v1/settings/identity"):
		return nonPlatformMutationEntry("IdentitySettings", "update", appaccess.PermSettingsIdentityManage, false), true
	case strings.HasPrefix(path, "/api/v1/settings/ai/skills"):
		return nonPlatformMutationEntry("AISkillSettings", nonPlatformMutationAction(method, path), appaccess.PermAIGatewaySkillsManage, false), true
	case method == "PUT" && path == "/api/v1/settings/ai/workbench-runtime-profiles/:profileId":
		return nonPlatformMutationEntry("WorkbenchRuntimeProfile", "publish", appaccess.ManagedActionPermission(appaccess.PermSettingsAIManage, "update"), false), true
	case method == "PUT" && path == "/api/v1/settings/ai/workbench-runtime-assets/:kind/:assetId/:version":
		return nonPlatformMutationEntry("WorkbenchRuntimeAsset", "update", appaccess.ManagedActionPermission(appaccess.PermSettingsAIManage, "update"), false), true
	case method == "POST" && path == "/api/v1/settings/ai/workbench-runtime-assets/mcp/:assetId/:version/probe":
		return nonPlatformMutationEntry("WorkbenchRuntimeAsset", "probe", appaccess.ManagedActionPermission(appaccess.PermSettingsAIManage, "update"), false), true
	case strings.HasPrefix(path, "/api/v1/settings/ai"):
		return nonPlatformMutationEntry("AISettings", nonPlatformMutationAction(method, path), appaccess.PermSettingsAIManage, false), true
	case strings.HasPrefix(path, "/api/v1/settings/branding"):
		return nonPlatformMutationEntry("BrandingSettings", nonPlatformMutationAction(method, path), appaccess.PermSettingsBrandingManage, false), true
	}
	return nonPlatformMutationSecuritySurfaceEntry{}, false
}

func nonPlatformMutationEntry(resourceKind, action, permissionKey string, scopeRequired bool) nonPlatformMutationSecuritySurfaceEntry {
	if strings.HasSuffix(permissionKey, ".manage") {
		if exact := appaccess.ManagedActionPermission(permissionKey, action); appaccess.IsActiveAssignablePermission(exact) {
			permissionKey = exact
		}
	}
	return nonPlatformMutationSecuritySurfaceEntry{
		ResourceKind:  resourceKind,
		Action:        action,
		PermissionKey: permissionKey,
		ScopeRequired: scopeRequired,
	}
}

func deliveryApplicationPermission(method string) string {
	switch method {
	case "POST":
		return appaccess.PermDeliveryApplicationsCreate
	case "DELETE":
		return appaccess.PermDeliveryApplicationsDelete
	default:
		return appaccess.PermDeliveryApplicationsUpdate
	}
}

func monitoringAlertAction(path string) string {
	switch {
	case strings.HasSuffix(path, "/ownership"):
		return "assign"
	case strings.HasSuffix(path, "/acknowledge"):
		return "acknowledge"
	default:
		return "update"
	}
}

func monitoringAlertPermission(path string) string {
	switch {
	case strings.HasSuffix(path, "/ownership"):
		return appaccess.PermObserveAlertsAssign
	case strings.HasSuffix(path, "/acknowledge"):
		return appaccess.PermObserveAlertsAcknowledge
	default:
		return appaccess.PermObserveAlertsManage
	}
}

func accessRouteAction(method, path string) string {
	switch {
	case strings.HasSuffix(path, "/revoke-sessions"):
		return "revoke-sessions"
	case strings.HasSuffix(path, "/roles"):
		return "replace-roles"
	case strings.HasSuffix(path, "/teams"):
		return "replace-teams"
	default:
		return nonPlatformMutationAction(method, path)
	}
}

func identityOutpostMutationAction(method, path string) string {
	if method == "PUT" && strings.HasSuffix(path, "/runtime") ||
		method == "POST" && strings.HasSuffix(path, "/runtime/control") {
		return "update"
	}
	return nonPlatformMutationAction(method, path)
}

func nonPlatformMutationAction(method, path string) string {
	for _, marker := range []string{
		"approve",
		"reject",
		"cancel",
		"retry",
		"test",
		"sync",
		"validate",
		"publish",
		"withdraw",
		"enable",
		"disable",
		"upgrade",
		"rotate",
		"revoke",
		"power",
		"actions",
	} {
		if strings.HasSuffix(path, "/"+marker) {
			return marker
		}
	}
	return mutationActionForMethod(method, true)
}

func mutationActionForMethod(method string, patchAsUpdate bool) string {
	switch method {
	case "POST":
		return "create"
	case "PUT":
		return "update"
	case "PATCH":
		if patchAsUpdate {
			return "update"
		}
		return "patch"
	case "DELETE":
		return "delete"
	default:
		return strings.ToLower(method)
	}
}

func platformMutationAction(method, path string) string {
	if strings.Contains(path, "/port-forwards") {
		return mutationActionForMethod(method, false)
	}
	if action := platformPathMutationAction(path); action != "" {
		return action
	}
	return mutationActionForMethod(method, false)
}

func platformPathMutationAction(path string) string {
	switch {
	case strings.HasSuffix(path, "/conditional/actions/:action"):
		return "<action>"
	case strings.HasSuffix(path, "/agent-installation"), strings.HasSuffix(path, "/agent-upgrade"):
		return "update"
	case strings.Contains(path, "/exec"):
		return "exec"
	case strings.Contains(path, "/restart"):
		return "restart"
	case strings.Contains(path, "/rollback"):
		return "rollback"
	case strings.Contains(path, "/scale"):
		return "scale"
	case strings.Contains(path, "/network/tls-certificates/") && strings.HasSuffix(path, "/retry"):
		return "retry"
	case strings.HasSuffix(path, "/drain"):
		return "drain"
	case strings.HasSuffix(path, "/suspend"):
		return "suspend"
	case strings.Contains(path, "/yaml"):
		return "update"
	case strings.Contains(path, "/helm/charts/install"):
		return "create"
	case strings.HasSuffix(path, "/observability/logging/enable"):
		return "enable"
	case strings.HasSuffix(path, "/observability/logging/disable"):
		return "disable"
	case strings.Contains(path, "/helm/releases") && strings.Contains(path, "/values"):
		return "update"
	default:
		return ""
	}
}

func platformMutationResourceGroup(path string) string {
	for _, group := range []string{"workloads", "configuration", "network", "storage", "access-control", "extensions", "helm", "observability"} {
		if strings.Contains(path, "/"+group+"/") {
			return group
		}
	}
	return "inventory"
}

func platformMutationCapabilityKey(path string) string {
	switch {
	case strings.HasSuffix(path, "/conditional/actions/:action"):
		return "workload.mutations"
	case strings.Contains(path, "/resources/:kind/:name/conditional"):
		return "resource.yaml.apply"
	case strings.Contains(path, "/namespaces"):
		return "namespace.lifecycle"
	case strings.Contains(path, "/resource-creation/"):
		return "resource.creation"
	case strings.Contains(path, "/workloads/pods") && strings.Contains(path, "/exec"):
		return "pod.exec"
	case strings.Contains(path, "/workloads/deployments/restart"),
		strings.Contains(path, "/workloads/deployments/rollback"),
		strings.Contains(path, "/workloads/deployments/scale"),
		strings.Contains(path, "/workloads/statefulsets/restart"),
		strings.Contains(path, "/workloads/statefulsets/scale"),
		strings.Contains(path, "/workloads/daemonsets/restart"):
		return "workload.mutations"
	case strings.Contains(path, "/workloads/") && strings.Contains(path, "/yaml"):
		return "resource.yaml.apply"
	case strings.Contains(path, "/workloads/"):
		return "workload.mutations"
	case strings.Contains(path, "/configuration/"):
		return "resource.yaml.apply"
	case strings.Contains(path, "/access-control/"):
		return "rbac.inventory"
	case strings.Contains(path, "/network/tls-certificates/"):
		return "network.tls-lifecycle.v1"
	case strings.Contains(path, "/network/port-forwards"):
		return "port.forward"
	case strings.Contains(path, "/network/"):
		return "resource.yaml.apply"
	case strings.Contains(path, "/storage/"):
		return "storage.inventory"
	case strings.Contains(path, "/extensions/crds/"):
		return "custom.resources"
	case strings.Contains(path, "/helm/"):
		return "helm.releases"
	case strings.Contains(path, "/observability/logging"):
		return "helm.releases"
	default:
		return "cluster.inventory"
	}
}

func platformMutationResourceKind(path string) string {
	if strings.Contains(path, "/resources/:kind/:name/conditional") {
		return "Resource"
	}
	if strings.HasSuffix(path, "/agent-installation") || strings.HasSuffix(path, "/agent-upgrade") {
		return "Cluster"
	}
	if path == "/api/v1/clusters" || strings.Contains(path, "/clusters/:clusterID") && !strings.Contains(path, "/clusters/:clusterID/") {
		return "Cluster"
	}
	if strings.Contains(path, "/extensions/crds/") && !strings.Contains(path, "/resources/") {
		return "CRD"
	}
	for _, resource := range platformMutationResourceKinds {
		if strings.Contains(path, resource.pathSegment) {
			return resource.kind
		}
	}
	return ""
}

var platformMutationResourceKinds = []struct {
	pathSegment string
	kind        string
}{
	{pathSegment: "/resource-creation/", kind: "Resource"},
	{pathSegment: "/namespaces", kind: "Namespace"},
	{pathSegment: "/infrastructure/nodes", kind: "Node"},
	{pathSegment: "/workloads/pods", kind: "Pod"},
	{pathSegment: "/workloads/deployments", kind: "Deployment"},
	{pathSegment: "/workloads/statefulsets", kind: "StatefulSet"},
	{pathSegment: "/workloads/daemonsets", kind: "DaemonSet"},
	{pathSegment: "/workloads/replicasets", kind: "ReplicaSet"},
	{pathSegment: "/workloads/jobs", kind: "Job"},
	{pathSegment: "/workloads/cronjobs", kind: "CronJob"},
	{pathSegment: "/workloads/replicationcontrollers", kind: "ReplicationController"},
	{pathSegment: "/configuration/configmaps", kind: "ConfigMap"},
	{pathSegment: "/configuration/secrets", kind: "Secret"},
	{pathSegment: "/configuration/hpas", kind: "HorizontalPodAutoscaler"},
	{pathSegment: "/configuration/poddisruptionbudgets", kind: "PodDisruptionBudget"},
	{pathSegment: "/configuration/priorityclasses", kind: "PriorityClass"},
	{pathSegment: "/configuration/runtimeclasses", kind: "RuntimeClass"},
	{pathSegment: "/configuration/mutatingwebhookconfigurations", kind: "MutatingWebhookConfiguration"},
	{pathSegment: "/configuration/validatingwebhookconfigurations", kind: "ValidatingWebhookConfiguration"},
	{pathSegment: "/configuration/resourcequotas", kind: "ResourceQuota"},
	{pathSegment: "/configuration/limitranges", kind: "LimitRange"},
	{pathSegment: "/configuration/leases", kind: "Lease"},
	{pathSegment: "/access-control/serviceaccounts", kind: "ServiceAccount"},
	{pathSegment: "/access-control/roles", kind: "Role"},
	{pathSegment: "/access-control/rolebindings", kind: "RoleBinding"},
	{pathSegment: "/access-control/clusterroles", kind: "ClusterRole"},
	{pathSegment: "/access-control/clusterrolebindings", kind: "ClusterRoleBinding"},
	{pathSegment: "/network/services", kind: "Service"},
	{pathSegment: "/network/tls-certificates/", kind: "Certificate"},
	{pathSegment: "/network/ingresses", kind: "Ingress"},
	{pathSegment: "/network/endpointslices", kind: "EndpointSlice"},
	{pathSegment: "/network/networkpolicies", kind: "NetworkPolicy"},
	{pathSegment: "/network/ingressclasses", kind: "IngressClass"},
	{pathSegment: "/network/gatewayclasses", kind: "GatewayClass"},
	{pathSegment: "/network/gateways", kind: "Gateway"},
	{pathSegment: "/network/httproutes", kind: "HTTPRoute"},
	{pathSegment: "/network/grpcroutes", kind: "GRPCRoute"},
	{pathSegment: "/network/backendtlspolicies", kind: "BackendTLSPolicy"},
	{pathSegment: "/network/referencegrants", kind: "ReferenceGrant"},
	{pathSegment: "/network/port-forwards", kind: "PortForward"},
	{pathSegment: "/storage/persistentvolumeclaims", kind: "PersistentVolumeClaim"},
	{pathSegment: "/storage/persistentvolumes", kind: "PersistentVolume"},
	{pathSegment: "/storage/storageclasses", kind: "StorageClass"},
	{pathSegment: "/extensions/crds/", kind: "CustomResource"},
	{pathSegment: "/helm/", kind: "HelmRelease"},
	{pathSegment: "/observability/logging", kind: "LogCollection"},
}

func vmSSHMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	switch {
	case strings.HasPrefix(path, "/api/v1/virtualization/vms/") && strings.HasSuffix(path, "/access-binding"):
		return nonPlatformMutationEntry("VirtualMachineAccess", "update", "virtualization.vm_access.update", false), true
	case strings.HasPrefix(path, "/api/v1/virtualization/ssh-sessions/") && (strings.HasSuffix(path, "/credentials") || strings.HasSuffix(path, "/execution-status")):
		entry := nonPlatformMutationEntry("VirtualMachineSSHLease", "redeem", appaccess.PermSecretUse, false)
		entry.DynamicPermission = true
		return entry, true
	case strings.HasPrefix(path, "/api/v1/virtualization/ssh-commands/") || strings.HasPrefix(path, "/api/v1/virtualization/vms/") && strings.HasSuffix(path, "/ssh-commands"):
		entry := nonPlatformMutationEntry("VirtualMachineSSHCommand", "execute", "virtualization.vms.connect", false)
		entry.DynamicPermission = true
		return entry, true
	case strings.HasPrefix(path, "/api/v1/virtualization/ssh-sessions/") || strings.HasPrefix(path, "/api/v1/virtualization/vms/") && strings.HasSuffix(path, "/ssh-sessions"):
		return nonPlatformMutationEntry("VirtualMachineSSHSession", "connect", "virtualization.vms.connect", false), true
	}
	return nonPlatformMutationSecuritySurfaceEntry{}, false
}

func personalGuestMutationSecuritySurface(path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	switch {
	case path == "/api/v1/copilot/assistant/environment/runtime":
		return nonPlatformMutationEntry("PersonalEnvironment", "execute", appaccess.PermObserveAIChatUse, true), true
	case path == "/api/v1/copilot/assistant/environment/guest-enrollment":
		return nonPlatformMutationEntry("PersonalGuest", "prepare", appaccess.PermObserveAIChatUse, true), true
	case path == "/api/v1/copilot/assistant/environment/guest-provisioning" || path == "/api/v1/copilot/assistant/environment/guest-tools":
		return nonPlatformMutationEntry("PersonalGuest", "provision", appaccess.PermObserveAIChatUse, true), true
	case strings.HasPrefix(path, "/api/v1/copilot/assistant/environment/guest-provisioning/") && strings.HasSuffix(path, "/reconcile"):
		return nonPlatformMutationEntry("PersonalGuest", "reconcile", appaccess.PermObserveAIChatUse, true), true
	}
	return nonPlatformMutationSecuritySurfaceEntry{}, false
}

func admissionRuntimeMutationSurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	if strings.HasPrefix(path, "/api/v1/network-access/radius-pools") {
		action := "update"
		if method == "POST" && path == "/api/v1/network-access/radius-pools" {
			action = "create"
		}
		return nonPlatformMutationEntry("NetworkRADIUSPool", action, "network_access.nas_bindings."+action, true), true
	}
	return proxyMutationSecuritySurface(method, path)
}

type pluginSandboxSurfaceEntry struct {
	platformRouteSurfaceEntry
	Permission        string              `json:"permission"`
	ActionPermissions map[string][]string `json:"actionPermissions"`
	SessionToken      bool                `json:"sessionToken"`
}

type pluginSandboxSurfaceSnapshot struct {
	PluginSandboxRoutes []pluginSandboxSurfaceEntry `json:"pluginSandboxRoutes"`
}

type pluginSandboxOperation struct {
	ID          string          `json:"operationId"`
	Description string          `json:"description"`
	Security    json.RawMessage `json:"security"`
	Permissions struct {
		Mode string   `json:"mode"`
		Keys []string `json:"keys"`
	} `json:"x-soha-permissions"`
}

type pluginSandboxSpec struct {
	Paths map[string]struct {
		Get  pluginSandboxOperation `json:"get"`
		Post pluginSandboxOperation `json:"post"`
	} `json:"paths"`
}

func TestPluginSandboxSecuritySurface(t *testing.T) {
	snapshot := loadPluginSandboxSurfaceSnapshot(t)
	spec := loadPluginSandboxSpec(t)
	if len(snapshot.PluginSandboxRoutes) != 4 {
		t.Fatal("expected the four reviewed plugin sandbox routes")
	}
	router := newPluginSandboxSecurityRouter()
	for _, entry := range snapshot.PluginSandboxRoutes {
		t.Run(entry.Method+" "+entry.Path, func(t *testing.T) {
			assertPluginSandboxRoute(t, router, spec, entry)
		})
	}
}

func loadPluginSandboxSurfaceSnapshot(t *testing.T) pluginSandboxSurfaceSnapshot {
	t.Helper()
	var snapshot pluginSandboxSurfaceSnapshot
	payload, err := os.ReadFile(platformRouteSurfacePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(payload, &snapshot); err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func loadPluginSandboxSpec(t *testing.T) pluginSandboxSpec {
	t.Helper()
	var spec pluginSandboxSpec
	if err := json.Unmarshal(contractsopenapi.JSON(), &spec); err != nil {
		t.Fatal(err)
	}
	return spec
}

func newPluginSandboxSecurityRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	deps := routeTestDependencies()
	registerPublicRoutes(router.Group("/api/v1"), allRoutesEnabledConfig(), deps)
	registerPluginRoutes(router.Group("/api/v1", apiMiddleware.RequireAuth()), deps)
	return router
}

func assertPluginSandboxRoute(t *testing.T, router *gin.Engine, spec pluginSandboxSpec, entry pluginSandboxSurfaceEntry) {
	t.Helper()
	if !pluginSandboxRouteRegistered(router, entry) {
		t.Fatal("reviewed sandbox route is missing")
	}
	op := pluginSandboxOperationFor(spec, entry)
	if entry.Classification != "public" || op.ID == "" {
		t.Fatal("reviewed route missing from the public OpenAPI contract")
	}
	recorder := servePluginSandboxRequest(router, entry)
	if entry.SessionToken {
		assertPluginSandboxSessionAsset(t, op, recorder)
		return
	}
	assertPluginSandboxPermissionSurface(t, entry, op, recorder)
	if entry.Method == http.MethodPost && !isReadOnlyPOST(entry.Method, entry.Path) {
		assertPluginSandboxMutationSurface(t, entry, op)
	}
}

func pluginSandboxRouteRegistered(router *gin.Engine, entry pluginSandboxSurfaceEntry) bool {
	for _, route := range router.Routes() {
		if route.Method == entry.Method && route.Path == entry.Path {
			return true
		}
	}
	return false
}

func pluginSandboxContractPath(entry pluginSandboxSurfaceEntry) string {
	return strings.NewReplacer(
		":pluginID", "{pluginID}",
		":sessionToken", "{sessionToken}",
		"*assetPath", "{assetPath}",
	).Replace(strings.TrimPrefix(entry.Path, "/api/v1"))
}

func pluginSandboxOperationFor(spec pluginSandboxSpec, entry pluginSandboxSurfaceEntry) pluginSandboxOperation {
	path := pluginSandboxContractPath(entry)
	if entry.Method == http.MethodPost {
		return spec.Paths[path].Post
	}
	return spec.Paths[path].Get
}

func servePluginSandboxRequest(router *gin.Engine, entry pluginSandboxSurfaceEntry) *httptest.ResponseRecorder {
	concrete := strings.NewReplacer(
		":pluginID", "example.sandbox",
		":sessionToken", "invalid-session-token",
		"*assetPath", "sdk/index.js",
	).Replace(entry.Path)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(entry.Method, concrete, nil))
	return recorder
}

func assertPluginSandboxSessionAsset(t *testing.T, op pluginSandboxOperation, recorder *httptest.ResponseRecorder) {
	t.Helper()
	if op.ID != "getPluginSandboxSessionAsset" || string(op.Security) != "[]" || len(op.Permissions.Keys) != 0 {
		t.Fatalf("unexpected session asset security: %#v", op)
	}
	// The request reaches the handler without a principal and its service is unavailable in this fixture.
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("session asset response = %d, want 503", recorder.Code)
	}
}

func assertPluginSandboxPermissionSurface(t *testing.T, entry pluginSandboxSurfaceEntry, op pluginSandboxOperation, recorder *httptest.ResponseRecorder) {
	t.Helper()
	perms := op.Permissions
	if len(op.Security) != 0 || perms.Mode != "all" || len(perms.Keys) != 1 || perms.Keys[0] != entry.Permission {
		t.Fatalf("reviewed permission %s does not match OpenAPI: %#v", entry.Permission, op)
	}
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated response = %d, want 401", recorder.Code)
	}
	if isReadOnlyPOST(entry.Method, entry.Path) && op.ID != "createInstalledPluginSandboxSession" {
		t.Fatalf("unexpected session mint operation: %s", op.ID)
	}
}

func assertPluginSandboxMutationSurface(t *testing.T, entry pluginSandboxSurfaceEntry, op pluginSandboxOperation) {
	t.Helper()
	mutation, ok := nonPlatformMutationSecuritySurface(entry.Method, entry.Path)
	if !ok || mutation.PermissionKey != entry.Permission || mutation.Action != "invoke" || !mutation.DynamicPermission || !mutation.AuditRequired {
		t.Fatalf("unexpected mutation security entry: %#v", mutation)
	}
	if len(entry.ActionPermissions[appaccess.PermPluginView]) != 3 || len(entry.ActionPermissions[appaccess.PermPluginConfigure]) != 2 {
		t.Fatalf("unexpected sandbox action permissions: %#v", entry.ActionPermissions)
	}
	for permission, actions := range entry.ActionPermissions {
		clause := "(" + strings.Join(actions, ", ") + ") require " + permission
		if !strings.Contains(strings.Join(strings.Fields(op.Description), " "), clause) {
			t.Fatalf("action authorization missing from OpenAPI description: %s", clause)
		}
	}
}

func TestPluginSandboxViewerReceivesForbiddenForActiveActions(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("principal", domainidentity.Principal{UserID: "viewer", Roles: []string{"viewer"}})
	})
	resolver := appaccess.NewPermissionResolver(distributionRoutePermissions{})
	service := appplugin.New(nil, resolver, nil)
	registerPluginRoutes(router.Group("/api/v1", apiMiddleware.RequireAuth()), Dependencies{Plugins: apiHandlers.NewPluginHandler(service)})
	for _, action := range []string{"storage.testConnection", "storage.probe"} {
		t.Run(action, func(t *testing.T) {
			body := strings.NewReader(`{"actionId":"` + action + `","version":"2.0.0","connectionId":"example"}`)
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/plugins/example.sandbox/actions", body))
			if recorder.Code != http.StatusForbidden {
				t.Fatalf("response = %d, want 403: %s", recorder.Code, recorder.Body.String())
			}
		})
	}
}

func assetMutationSecuritySurface(method, path string) (nonPlatformMutationSecuritySurfaceEntry, bool) {
	action := nonPlatformMutationAction(method, path)
	switch {
	case strings.HasPrefix(path, "/api/v1/assets/") && strings.HasSuffix(path, "/isolate"):
		return nonPlatformMutationEntry("AssetEndpoint", "isolate", appaccess.PermAssetEndpointIsolate, false), true
	case path == "/api/v1/assets" || strings.HasPrefix(path, "/api/v1/assets/") ||
		path == "/api/v1/asset-categories" || strings.HasPrefix(path, "/api/v1/asset-categories/") ||
		path == "/api/v1/asset-locations" || strings.HasPrefix(path, "/api/v1/asset-locations/") ||
		strings.HasPrefix(path, "/api/v1/asset-identifiers/") ||
		path == "/api/v1/asset-consumables/stocks" || strings.HasPrefix(path, "/api/v1/asset-consumables/stocks/"):
		return nonPlatformMutationEntry("Asset", action, appaccess.PermAssetAssetsManage, false), true
	case path == "/api/v1/asset-requests" || strings.HasPrefix(path, "/api/v1/asset-requests/"):
		switch {
		case strings.HasSuffix(path, "/approve"):
			return nonPlatformMutationEntry("AssetRequest", "approve", appaccess.PermAssetRequestsApprove, false), true
		case strings.HasSuffix(path, "/fulfill"), strings.HasSuffix(path, "/sync-approval"), strings.HasSuffix(path, "/resend-signoff"):
			return nonPlatformMutationEntry("AssetRequest", action, appaccess.PermAssetRequestsFulfill, false), true
		default:
			return nonPlatformMutationEntry("AssetRequest", action, appaccess.PermIdentityPortalView, false), true
		}
	case path == "/api/v1/asset-audits" || strings.HasPrefix(path, "/api/v1/asset-audits/"):
		return nonPlatformMutationEntry("AssetAudit", action, appaccess.PermAssetAuditsManage, false), true
	case path == "/api/v1/asset-contracts" || strings.HasPrefix(path, "/api/v1/asset-contracts/"):
		return nonPlatformMutationEntry("AssetContract", action, appaccess.PermAssetContractsManage, false), true
	case strings.HasPrefix(path, "/api/v1/collaboration/"):
		return nonPlatformMutationEntry("CollaborationBinding", action, appaccess.PermAssetCollaborationManage, false), true
	case strings.HasPrefix(path, "/api/v1/portal/my-assets/"):
		return nonPlatformMutationEntry("PortalAsset", action, appaccess.PermIdentityPortalView, false), true
	default:
		return nonPlatformMutationSecuritySurfaceEntry{}, false
	}
}
