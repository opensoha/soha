package routes

import (
	"cmp"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"runtime"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	appaccess "github.com/opensoha/soha/internal/application/access"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
)

var defaultRoleOrder = []string{"admin", "ops", "developer", "tester", "readonly", "auditor"}

// RouteSurfaceDescriptor captures the live Gin registration, auth/module gate,
// handler owner, and mutation RBAC contract for a single HTTP route.
type RouteSurfaceDescriptor struct {
	Method              string   `json:"method"`
	Path                string   `json:"path"`
	Domain              string   `json:"domain"`
	AuthTier            string   `json:"authTier"`
	ModuleGate          string   `json:"moduleGate,omitempty"`
	HandlerSymbol       string   `json:"handlerSymbol"`
	HandlerFile         string   `json:"handlerFile,omitempty"`
	IsMutation          bool     `json:"isMutation"`
	IsReadOnlyPOST      bool     `json:"isReadOnlyPost,omitempty"`
	ResourceKind        string   `json:"resourceKind,omitempty"`
	Action              string   `json:"action,omitempty"`
	PermissionKey       string   `json:"permissionKey,omitempty"`
	CapabilityKey       string   `json:"capabilityKey,omitempty"`
	DynamicPermission   bool     `json:"dynamicPermission,omitempty"`
	AllowedDefaultRoles []string `json:"allowedDefaultRoles,omitempty"`
}

type recordingModuleGateState struct {
	lastModule string
}

func (s *recordingModuleGateState) ModuleEnabled(moduleID string) bool {
	s.lastModule = moduleID
	return false
}

// IntrospectRegisteredRoutes builds isolated Gin routers for each auth tier with
// all optional handler groups populated and extracts exact route & RBAC metadata.
func IntrospectRegisteredRoutes() []RouteSurfaceDescriptor {
	gin.SetMode(gin.ReleaseMode)
	rolePerms := buildDefaultRolePermissionSets()
	var out []RouteSurfaceDescriptor

	out = append(out, collectTierRoutes("public", func(engine *gin.Engine, deps Dependencies) {
		engine.GET("/healthz", deps.System.Healthz)
		engine.GET("/readyz", deps.System.Readyz)
		engine.POST("/api/login/account", deps.Auth.ProLogin)
		registerPublicRoutes(engine.Group("/api/v1"), allModulesIntrospectConfig(), deps)
	}, rolePerms)...)

	out = append(out, collectTierRoutes("oidc-protocol", func(engine *gin.Engine, deps Dependencies) {
		registerStandardProviderProtocolRoutes(engine, deps)
	}, rolePerms)...)

	out = append(out, collectTierRoutes("compat", func(engine *gin.Engine, deps Dependencies) {
		apiCompat := engine.Group("/api")
		apiCompat.GET("/currentUser", deps.Auth.ProCurrentUser)
		apiCompat.GET("/currentUserDetail", deps.Auth.ProCurrentUser)
		apiCompat.GET("/accountSettingCurrentUser", deps.Auth.ProCurrentUser)
		apiCompat.POST("/login/outLogin", deps.Auth.ProLogout)
	}, rolePerms)...)

	out = append(out, collectTierRoutes("protected", func(engine *gin.Engine, deps Dependencies) {
		registerProtectedRoutes(engine.Group("/api/v1"), allModulesIntrospectConfig(), deps)
	}, rolePerms)...)

	slices.SortFunc(out, func(a, b RouteSurfaceDescriptor) int {
		if c := cmp.Compare(a.Path, b.Path); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Method, b.Method); c != 0 {
			return c
		}
		return cmp.Compare(a.AuthTier, b.AuthTier)
	})
	return out
}

func collectTierRoutes(
	authTier string,
	register func(*gin.Engine, Dependencies),
	rolePerms map[string]map[string]struct{},
) []RouteSurfaceDescriptor {
	recorder := &recordingModuleGateState{}
	deps := fullIntrospectionDependencies(recorder)
	engine := gin.New()
	engine.Use(gin.CustomRecoveryWithWriter(io.Discard, func(c *gin.Context, _ any) {
		c.AbortWithStatus(http.StatusNotImplemented)
	}))
	register(engine, deps)

	routes := engine.Routes()
	items := make([]RouteSurfaceDescriptor, 0, len(routes))
	for _, r := range routes {
		modGate := detectRouteModuleGate(engine, recorder, r.Method, r.Path)
		sym, file := resolveHandlerLocation(r)
		desc := RouteSurfaceDescriptor{
			Method:         r.Method,
			Path:           r.Path,
			Domain:         classifyRouteDomain(r.Path),
			AuthTier:       authTier,
			ModuleGate:     modGate,
			HandlerSymbol:  sym,
			HandlerFile:    file,
			IsMutation:     isMutationMethod(r.Method),
			IsReadOnlyPOST: isReadOnlyPOST(r.Method, r.Path),
		}
		if authTier == "protected" && desc.IsMutation && !desc.IsReadOnlyPOST {
			populateMutationSecurity(&desc, rolePerms)
		}
		items = append(items, desc)
	}
	return items
}

func populateMutationSecurity(desc *RouteSurfaceDescriptor, rolePerms map[string]map[string]struct{}) {
	if strings.HasPrefix(desc.Path, "/api/v1/clusters") {
		if entry, ok := platformMutationSecuritySurface(desc.Method, desc.Path); ok {
			desc.ResourceKind = entry.ResourceKind
			desc.Action = entry.Action
			desc.PermissionKey = entry.PermissionKey
			desc.CapabilityKey = entry.CapabilityKey
			desc.DynamicPermission = entry.DynamicPermission
		}
	} else if !strings.HasPrefix(desc.Path, "/api/v1/auth/") {
		if entry, ok := nonPlatformMutationSecuritySurface(desc.Method, desc.Path); ok {
			desc.ResourceKind = entry.ResourceKind
			desc.Action = entry.Action
			desc.PermissionKey = entry.PermissionKey
			desc.DynamicPermission = entry.DynamicPermission
		}
	}
	if desc.PermissionKey != "" && !desc.DynamicPermission {
		for _, role := range defaultRoleOrder {
			if _, ok := rolePerms[role][desc.PermissionKey]; ok {
				desc.AllowedDefaultRoles = append(desc.AllowedDefaultRoles, role)
			}
		}
	}
}

func detectRouteModuleGate(engine *gin.Engine, state *recordingModuleGateState, method, routePath string) string {
	state.lastModule = ""
	req := httptest.NewRequest(method, materializeSamplePath(routePath), strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	if rec.Code == http.StatusNotFound && strings.Contains(rec.Body.String(), "module_disabled") {
		return state.lastModule
	}
	return ""
}

func materializeSamplePath(routePath string) string {
	parts := strings.Split(routePath, "/")
	for i, part := range parts {
		switch {
		case strings.HasPrefix(part, ":"):
			parts[i] = "sample-id"
		case strings.HasPrefix(part, "*"):
			parts[i] = "sample-path"
		}
	}
	joined := strings.Join(parts, "/")
	if joined == "" {
		return "/"
	}
	return joined
}

func resolveHandlerLocation(route gin.RouteInfo) (string, string) {
	sym := strings.TrimSuffix(route.Handler, "-fm")
	sym = strings.TrimPrefix(sym, "github.com/opensoha/soha/")
	file := ""
	if route.HandlerFunc != nil {
		pc := reflect.ValueOf(route.HandlerFunc).Pointer()
		if fn := runtime.FuncForPC(pc); fn != nil {
			rawFile, _ := fn.FileLine(pc)
			slash := strings.ReplaceAll(rawFile, "\\", "/")
			if idx := strings.Index(slash, "internal/"); idx >= 0 {
				file = slash[idx:]
			}
		}
	}
	return sym, file
}

func classifyRouteDomain(routePath string) string {
	trimmed := strings.TrimPrefix(routePath, "/api/v1/")
	if trimmed == routePath {
		switch {
		case strings.HasPrefix(routePath, "/.well-known/"), strings.HasPrefix(routePath, "/oauth2/"):
			return "provider-oidc"
		case strings.HasPrefix(routePath, "/api/"):
			return "auth"
		default:
			return "system"
		}
	}
	seg, _, _ := strings.Cut(trimmed, "/")
	switch seg {
	case "clusters", "kubernetes", "agent-sessions":
		return "platform"
	case "delivery", "application-environments", "applications", "builds", "workflows", "releases", "registries", "catalog", "deployment-templates", "template-sources":
		return "delivery"
	case "monitoring", "observability", "alerts", "alert-events", "alert-rules", "alert-integrations", "notifications", "oncall", "healing", "logs":
		return "monitoring"
	case "ai", "copilot", "knowledge", "evaluations", "mcp":
		return "ai"
	case "ai-gateway", "connectors":
		return "ai-gateway"
	case "identity", "provider", "scim", "integrations":
		return "identity"
	case "network", "network-access", "proxy":
		return "network"
	case "audit", "operations", "events", "modules", "menus", "announcements", "healthz", "readyz", "system", "system-integrations", "source-connections":
		return "system"
	case "secrets", "runner":
		return "secrets"
	default:
		return seg
	}
}

func fullIntrospectionDependencies(moduleState *recordingModuleGateState) Dependencies {
	var deps Dependencies
	rv := reflect.ValueOf(&deps).Elem()
	rt := rv.Type()
	for i := 0; i < rv.NumField(); i++ {
		field := rv.Field(i)
		ft := rt.Field(i).Type
		if field.CanSet() && ft.Kind() == reflect.Pointer && ft.Elem().Kind() == reflect.Struct {
			field.Set(reflect.New(ft.Elem()))
		}
	}
	deps.ModuleState = moduleState
	return deps
}

func allModulesIntrospectConfig() cfgpkg.Config {
	cfg := allModulesToggleConfig()
	cfg.HTTP.BasePath = "/api/v1"
	return cfg
}

func allModulesToggleConfig() cfgpkg.Config {
	var cfg cfgpkg.Config
	rv := reflect.ValueOf(&cfg.Modules).Elem()
	for i := 0; i < rv.NumField(); i++ {
		field := rv.Field(i)
		if enabled := field.FieldByName("Enabled"); enabled.IsValid() && enabled.CanSet() && enabled.Kind() == reflect.Bool {
			enabled.SetBool(true)
		}
	}
	return cfg
}

func buildDefaultRolePermissionSets() map[string]map[string]struct{} {
	out := make(map[string]map[string]struct{}, len(defaultRoleOrder))
	for _, role := range defaultRoleOrder {
		keys := appaccess.PermissionKeysForRoles([]string{role})
		set := make(map[string]struct{}, len(keys))
		for _, k := range keys {
			set[k] = struct{}{}
		}
		out[role] = set
	}
	return out
}
