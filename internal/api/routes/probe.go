package routes

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	apiHandlers "github.com/opensoha/soha/internal/api/handlers"
	accesshandler "github.com/opensoha/soha/internal/api/handlers/access"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaccess "github.com/opensoha/soha/internal/domain/access"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainmenu "github.com/opensoha/soha/internal/domain/menu"
	domainoperation "github.com/opensoha/soha/internal/domain/operation"
	domainscopegrant "github.com/opensoha/soha/internal/domain/scopegrant"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"go.uber.org/zap"
)

// RouteProbeStepResult records a single in-memory HTTP security probe execution.
type RouteProbeStepResult struct {
	ID             string `json:"id"`
	Category       string `json:"category"`
	Method         string `json:"method"`
	Path           string `json:"path"`
	Principal      string `json:"principal"`
	ExpectedStatus int    `json:"expectedStatus"`
	ActualStatus   int    `json:"actualStatus"`
	Passed         bool   `json:"passed"`
	Detail         string `json:"detail"`
}

// RouteProbeReport summarizes a zero-external-DB Gin router + RBAC smoke run.
type RouteProbeReport struct {
	OK          bool                   `json:"ok"`
	DurationMs  int64                  `json:"durationMs"`
	TotalSteps  int                    `json:"totalSteps"`
	PassedSteps int                    `json:"passedSteps"`
	Steps       []RouteProbeStepResult `json:"steps"`
}

// RunRouteSecurityProbe exercises the production routes.New Gin middleware chain
// and real RBAC PermissionResolver in memory without requiring PostgreSQL.
func RunRouteSecurityProbe() (RouteProbeReport, error) {
	started := time.Now()
	fixture := newRouteProbeFixture()
	specs := routeProbeSpecs()
	results := make([]RouteProbeStepResult, 0, len(specs))
	passedCount := 0

	for _, spec := range specs {
		fixture.moduleState.disabled = spec.disableModules
		req := httptest.NewRequest(spec.method, spec.path, strings.NewReader(spec.body))
		if spec.body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		for _, auth := range spec.authHeaders {
			req.Header.Add("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		fixture.server.Handler.ServeHTTP(rec, req)
		passed := spec.match(rec.Code)
		if passed {
			passedCount++
		}
		results = append(results, RouteProbeStepResult{
			ID:             spec.id,
			Category:       spec.category,
			Method:         spec.method,
			Path:           spec.path,
			Principal:      spec.principalLabel,
			ExpectedStatus: spec.expectedStatus,
			ActualStatus:   rec.Code,
			Passed:         passed,
			Detail:         spec.detail,
		})
	}

	duration := time.Since(started).Milliseconds()
	if duration == 0 {
		duration = 1
	}
	return RouteProbeReport{
		OK:          passedCount == len(results),
		DurationMs:  duration,
		TotalSteps:  len(results),
		PassedSteps: passedCount,
		Steps:       results,
	}, nil
}

type probeStepSpec struct {
	id             string
	category       string
	method         string
	path           string
	body           string
	principalLabel string
	authHeaders    []string
	disableModules map[string]bool
	expectedStatus int
	match          func(int) bool
	detail         string
}

func exactStatus(code int) func(int) bool {
	return func(got int) bool { return got == code }
}

func routeProbeSpecs() []probeStepSpec {
	disabledDelivery := map[string]bool{"delivery": true}
	return []probeStepSpec{
		{
			id: "public-healthz", category: "public-liveness", method: http.MethodGet, path: "/healthz",
			principalLabel: "anonymous", expectedStatus: http.StatusOK, match: exactStatus(http.StatusOK),
			detail: "Public health endpoint responds 200 without credentials",
		},
		{
			id: "unauth-protected-clusters", category: "authn-fail-closed", method: http.MethodGet, path: "/api/v1/clusters",
			principalLabel: "anonymous", expectedStatus: http.StatusUnauthorized, match: exactStatus(http.StatusUnauthorized),
			detail: "Protected platform route rejects unauthenticated caller with 401",
		},
		{
			id: "unauth-invalid-bearer", category: "authn-fail-closed", method: http.MethodGet, path: "/api/v1/access/roles",
			principalLabel: "invalid-bearer", authHeaders: []string{"Bearer invalid-token"},
			expectedStatus: http.StatusUnauthorized, match: exactStatus(http.StatusUnauthorized),
			detail: "Invalid Bearer token aborts in PrincipalMiddleware with 401 + WWW-Authenticate",
		},
		{
			id: "unauth-duplicate-auth-header", category: "authn-fail-closed", method: http.MethodGet, path: "/api/v1/access/roles",
			principalLabel: "ambiguous-headers", authHeaders: []string{"Bearer token-admin", "Bearer token-readonly"},
			expectedStatus: http.StatusUnauthorized, match: exactStatus(http.StatusUnauthorized),
			detail: "Ambiguous duplicate Authorization headers fail closed with 401",
		},
		{
			id: "unauth-compat-current-user", category: "authn-fail-closed", method: http.MethodGet, path: "/api/currentUser",
			principalLabel: "anonymous", expectedStatus: http.StatusUnauthorized, match: exactStatus(http.StatusUnauthorized),
			detail: "Legacy /api/currentUser compatibility surface still enforces RequireAuth 401",
		},
		{
			id: "module-disabled-protected", category: "module-gate", method: http.MethodGet, path: "/api/v1/delivery/manifest-packages",
			principalLabel: "role:admin", authHeaders: []string{"Bearer token-admin"}, disableModules: disabledDelivery,
			expectedStatus: http.StatusNotFound, match: exactStatus(http.StatusNotFound),
			detail: "Disabled delivery module returns 404 module_disabled even for authenticated admin",
		},
		{
			id: "module-disabled-runner-claim", category: "module-gate", method: http.MethodPost, path: "/api/v1/delivery/execution-tasks/claim",
			body: "{}", principalLabel: "runner", disableModules: disabledDelivery,
			expectedStatus: http.StatusNotFound, match: exactStatus(http.StatusNotFound),
			detail: "Disabled delivery module blocks new runner task claims with 404",
		},
		{
			id: "rbac-readonly-snapshot-allowed", category: "rbac-least-privilege", method: http.MethodGet, path: "/api/v1/access/permission-snapshot",
			principalLabel: "role:readonly", authHeaders: []string{"Bearer token-readonly"},
			expectedStatus: http.StatusOK, match: exactStatus(http.StatusOK),
			detail: "Authenticated readonly principal retrieves own permission snapshot (200)",
		},
		{
			id: "rbac-readonly-list-roles-denied", category: "rbac-least-privilege", method: http.MethodGet, path: "/api/v1/access/roles",
			principalLabel: "role:readonly", authHeaders: []string{"Bearer token-readonly"},
			expectedStatus: http.StatusForbidden, match: exactStatus(http.StatusForbidden),
			detail: "Readonly principal lacking access.roles.view is denied with 403",
		},
		{
			id: "rbac-readonly-create-role-denied", category: "rbac-least-privilege", method: http.MethodPost, path: "/api/v1/access/roles",
			body:           `{"id":"custom-ops","name":"Custom Ops","permissionKeys":["overview.view"]}`,
			principalLabel: "role:readonly", authHeaders: []string{"Bearer token-readonly"},
			expectedStatus: http.StatusForbidden, match: exactStatus(http.StatusForbidden),
			detail: "Readonly principal attempting role mutation is denied by PermissionResolver with 403",
		},
		{
			id: "rbac-admin-permission-catalog", category: "rbac-authorized", method: http.MethodGet, path: "/api/v1/access/permissions",
			principalLabel: "role:admin", authHeaders: []string{"Bearer token-admin"},
			expectedStatus: http.StatusOK, match: exactStatus(http.StatusOK),
			detail: "Admin principal reads canonical permission catalog (200)",
		},
		{
			id: "rbac-admin-create-role", category: "rbac-authorized", method: http.MethodPost, path: "/api/v1/access/roles",
			body:           `{"id":"custom-ops","name":"Custom Ops","permissionKeys":["overview.view"]}`,
			principalLabel: "role:admin", authHeaders: []string{"Bearer token-admin"},
			expectedStatus: http.StatusCreated, match: exactStatus(http.StatusCreated),
			detail: "Admin principal with access.roles.manage creates validated custom role (201)",
		},
	}
}

type routeProbeFixture struct {
	server      *http.Server
	moduleState *toggleableModuleState
}

func newRouteProbeFixture() routeProbeFixture {
	modState := &toggleableModuleState{}
	store := &inMemoryProbeAccessStore{}
	resolver := appaccess.NewPermissionResolver(store)
	authz := appaccess.New(probeAllowPolicyEngine{}, store, store, store)
	authz.SetPermissionResolver(resolver)
	catalogSvc := appaccess.NewCatalog(store, store, authz, store, resolver)
	mgmtSvc := appaccess.NewManagement(store, store, resolver, probeAuditSink{}, probeOperationSink{})
	consoleSvc := appaccess.NewConsole(catalogSvc, mgmtSvc)

	deps := fullIntrospectionDependencies(nil)
	deps.ModuleState = modState
	deps.Authn = probeTokenParser{}
	deps.System = apiHandlers.NewSystemHandler(probeHealthyPostgres{}, nil)
	deps.Access = accesshandler.New(accesshandler.Services{
		Users:    consoleSvc,
		Catalog:  consoleSvc,
		Roles:    consoleSvc,
		Teams:    consoleSvc,
		Policies: consoleSvc,
	})

	cfg := allModulesIntrospectConfig()
	cfg.Assets.Docs.Mode = assetModeDisabled
	cfg.Assets.Web.Mode = assetModeDisabled
	server := New(cfg, zap.NewNop(), deps)
	return routeProbeFixture{server: server, moduleState: modState}
}

type toggleableModuleState struct {
	disabled map[string]bool
}

func (s *toggleableModuleState) ModuleEnabled(moduleID string) bool {
	if s == nil || s.disabled == nil {
		return true
	}
	return !s.disabled[moduleID]
}

type probeTokenParser struct{}

func (probeTokenParser) ParseAccessToken(_ context.Context, token string) (domainidentity.Principal, domainidentity.AccessContext, error) {
	switch token {
	case "token-admin":
		return domainidentity.Principal{UserID: "u-admin", UserName: "Admin", Roles: []string{"admin"}}, domainidentity.AccessContext{}, nil
	case "token-readonly":
		return domainidentity.Principal{UserID: "u-readonly", UserName: "Viewer", Roles: []string{"readonly"}}, domainidentity.AccessContext{}, nil
	default:
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: invalid token", apperrors.ErrUnauthorized)
	}
}

type probeHealthyPostgres struct{}

func (probeHealthyPostgres) Ping(context.Context) error { return nil }

type probeAllowPolicyEngine struct{}

func (probeAllowPolicyEngine) Evaluate(context.Context, domainaccess.Request, []domainaccess.Policy) (domainaccess.Decision, error) {
	return domainaccess.Decision{Allowed: true, Reason: "probe allow"}, nil
}

type inMemoryProbeAccessStore struct{}

func (*inMemoryProbeAccessStore) ListRolePermissions(context.Context) (map[string][]string, error) {
	return map[string][]string{
		"admin":    appaccess.PermissionKeysForRoles([]string{"admin"}),
		"readonly": appaccess.PermissionKeysForRoles([]string{"readonly"}),
	}, nil
}

func (*inMemoryProbeAccessStore) ListPolicies(context.Context) ([]domainaccess.Policy, error) {
	return []domainaccess.Policy{}, nil
}

func (*inMemoryProbeAccessStore) ListRoleCapabilities(context.Context) (map[string][]domainaccess.Action, error) {
	return map[string][]domainaccess.Action{}, nil
}

func (*inMemoryProbeAccessStore) List(context.Context) ([]domainscopegrant.Record, error) {
	return []domainscopegrant.Record{}, nil
}

func (*inMemoryProbeAccessStore) ListEnvironments(context.Context) ([]domaincatalog.Environment, error) {
	return []domaincatalog.Environment{}, nil
}

func (*inMemoryProbeAccessStore) ListApplicationEnvironments(context.Context) ([]domaincatalog.ApplicationEnvironment, error) {
	return []domaincatalog.ApplicationEnvironment{}, nil
}

func (*inMemoryProbeAccessStore) ListUsers(context.Context) ([]domainaccess.UserRecord, error) {
	return []domainaccess.UserRecord{}, nil
}

func (*inMemoryProbeAccessStore) ListTeamsDetailed(context.Context) ([]domainaccess.TeamRecord, error) {
	return []domainaccess.TeamRecord{}, nil
}

func (*inMemoryProbeAccessStore) ListRoles(context.Context) ([]domainaccess.RoleRecord, error) {
	return []domainaccess.RoleRecord{{ID: "admin", Name: "Admin"}}, nil
}

func (*inMemoryProbeAccessStore) ListVisible(context.Context, domainidentity.Principal) ([]domainmenu.Record, error) {
	return []domainmenu.Record{}, nil
}

func (*inMemoryProbeAccessStore) GetByID(context.Context, string) (domainidentity.User, error) {
	return domainidentity.User{}, errors.New("not found")
}

func (*inMemoryProbeAccessStore) CreateUser(_ context.Context, input domainaccess.UserInput) (domainaccess.UserRecord, error) {
	return domainaccess.UserRecord{ID: "u-created", Email: input.Email}, nil
}

func (*inMemoryProbeAccessStore) UpdateUser(_ context.Context, id string, input domainaccess.UserInput) (domainaccess.UserRecord, error) {
	return domainaccess.UserRecord{ID: id, Email: input.Email}, nil
}

func (*inMemoryProbeAccessStore) DeleteUser(context.Context, string) error             { return nil }
func (*inMemoryProbeAccessStore) RevokeSessionsByUserID(context.Context, string) error { return nil }
func (*inMemoryProbeAccessStore) ReplaceRoleBindings(context.Context, string, []string) error {
	return nil
}
func (*inMemoryProbeAccessStore) ReplaceTeamBindings(context.Context, string, []string) error {
	return nil
}
func (*inMemoryProbeAccessStore) CreateTeam(_ context.Context, input domainaccess.TeamInput) (domainaccess.TeamRecord, error) {
	return domainaccess.TeamRecord{ID: input.ID, Name: input.Name}, nil
}
func (*inMemoryProbeAccessStore) UpdateTeam(_ context.Context, id string, input domainaccess.TeamInput) (domainaccess.TeamRecord, error) {
	return domainaccess.TeamRecord{ID: id, Name: input.Name}, nil
}
func (*inMemoryProbeAccessStore) DeleteTeam(context.Context, string) error { return nil }
func (*inMemoryProbeAccessStore) CreateRole(_ context.Context, input domainaccess.RoleInput) (domainaccess.RoleRecord, error) {
	return domainaccess.RoleRecord{ID: input.ID, Name: input.Name, PermissionKeys: input.PermissionKeys}, nil
}
func (*inMemoryProbeAccessStore) UpdateRole(_ context.Context, id string, input domainaccess.RoleInput) (domainaccess.RoleRecord, error) {
	return domainaccess.RoleRecord{ID: id, Name: input.Name, PermissionKeys: input.PermissionKeys}, nil
}
func (*inMemoryProbeAccessStore) DeleteRole(context.Context, string) error { return nil }
func (*inMemoryProbeAccessStore) CreatePolicy(_ context.Context, input domainaccess.PolicyInput) (domainaccess.Policy, error) {
	return domainaccess.Policy{ID: "p-1", Name: input.Name}, nil
}
func (*inMemoryProbeAccessStore) UpdatePolicy(_ context.Context, id string, input domainaccess.PolicyInput) (domainaccess.Policy, error) {
	return domainaccess.Policy{ID: id, Name: input.Name}, nil
}
func (*inMemoryProbeAccessStore) DeletePolicy(context.Context, string) error { return nil }

type probeAuditSink struct{}

func (probeAuditSink) Record(context.Context, domainaudit.Entry) error { return nil }

type probeOperationSink struct{}

func (probeOperationSink) Record(context.Context, domainoperation.Entry) error { return nil }
