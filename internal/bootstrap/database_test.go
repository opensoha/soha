package bootstrap

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"slices"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	appdocker "github.com/opensoha/soha/internal/application/docker"
	appvirtualization "github.com/opensoha/soha/internal/application/virtualization"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainvirtualization "github.com/opensoha/soha/internal/domain/virtualization"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestDefaultMenusIncludeDirectorySync(t *testing.T) {
	if !slices.ContainsFunc(defaultMenuSeeds(), func(item menuSeed) bool {
		return item.ID == "access-directory-sync" && item.Path == "/access/directory-sync"
	}) {
		t.Fatal("default menus missing directory sync entry")
	}
}

func TestDefaultMenuSeedsValidate(t *testing.T) {
	if err := validateMenuSeeds(defaultMenuSeeds()); err != nil {
		t.Fatalf("default menu seeds must stay internally consistent: %v", err)
	}
}

func TestMenuSeedValidationRejectsMissingPermissionRule(t *testing.T) {
	err := validateMenuSeeds([]menuSeed{{ID: "unmapped-builtin", Path: "/unmapped", Enabled: true}})
	if err == nil || !strings.Contains(err.Error(), "no permission visibility rule") {
		t.Fatalf("validateMenuSeeds error = %v, want missing permission rule", err)
	}
}

func TestDefaultMenuSeedsPlaceApplicationManifestsAfterClusters(t *testing.T) {
	items := defaultMenuSeeds()
	byID := make(map[string]menuSeed, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}

	clusters, hasClusters := byID["clusters"]
	manifests, hasManifests := byID["platform-manifests"]
	if !hasClusters || !hasManifests {
		t.Fatalf("platform menu seeds missing clusters or platform-manifests")
	}
	if manifests.SortOrder != clusters.SortOrder+1 {
		t.Fatalf("platform-manifests sort order = %d, want directly after clusters at %d", manifests.SortOrder, clusters.SortOrder)
	}
}

func appdockerHostProvisionInput(connectionID string) appdocker.HostProvisionInput {
	return appdocker.HostProvisionInput{
		ConnectionID:     connectionID,
		Name:             "docker-dev",
		CPU:              2,
		MemoryMiB:        4096,
		DiskGiB:          40,
		ImageID:          "image-1",
		CloudInit:        "#cloud-config\npackages:\n  - docker.io",
		StartAfterCreate: true,
	}
}

type captureDockerProvisionVirtualization struct {
	createPrincipal domainidentity.Principal
	createInput     appvirtualization.CreateVMInput
	cancelPrincipal domainidentity.Principal
	retryPrincipal  domainidentity.Principal
}

func (c *captureDockerProvisionVirtualization) CreateVM(_ context.Context, principal domainidentity.Principal, input appvirtualization.CreateVMInput) (domainvirtualization.Task, error) {
	c.createPrincipal = principal
	c.createInput = input
	return domainvirtualization.Task{
		ID:           "task-1",
		Provider:     appvirtualization.ProviderPVE,
		ConnectionID: input.ConnectionID,
		Status:       appvirtualization.TaskStatusQueued,
	}, nil
}

func (c *captureDockerProvisionVirtualization) GetOperation(_ context.Context, _ domainidentity.Principal, taskID string) (domainvirtualization.Task, error) {
	return domainvirtualization.Task{ID: taskID, Provider: appvirtualization.ProviderPVE, ConnectionID: "conn-pve", Status: appvirtualization.TaskStatusQueued}, nil
}

func (c *captureDockerProvisionVirtualization) GetVM(_ context.Context, _ domainidentity.Principal, vmID string) (domainvirtualization.VM, error) {
	return domainvirtualization.VM{ID: vmID, Name: "docker-dev"}, nil
}

func (c *captureDockerProvisionVirtualization) CancelOperation(_ context.Context, principal domainidentity.Principal, taskID string) (domainvirtualization.Task, error) {
	c.cancelPrincipal = principal
	return domainvirtualization.Task{ID: taskID, Provider: appvirtualization.ProviderPVE, ConnectionID: "conn-pve", Status: appvirtualization.TaskStatusCanceled}, nil
}

func (c *captureDockerProvisionVirtualization) RetryOperation(_ context.Context, principal domainidentity.Principal, taskID string) (domainvirtualization.Task, error) {
	c.retryPrincipal = principal
	return domainvirtualization.Task{ID: taskID, Provider: appvirtualization.ProviderPVE, ConnectionID: "conn-pve", Status: appvirtualization.TaskStatusQueued}, nil
}

func TestDefaultMenuSeedsExcludeDeprecatedIDs(t *testing.T) {
	deprecated := make(map[string]struct{}, len(obsoleteMenuIDsForCleanup()))
	for _, id := range obsoleteMenuIDsForCleanup() {
		deprecated[id] = struct{}{}
	}

	for _, item := range defaultMenuSeeds() {
		if _, exists := deprecated[item.ID]; exists {
			t.Fatalf("default menu seed %q is marked deprecated and must not be reintroduced", item.ID)
		}
	}
}

func TestObsoleteMenuCleanupIncludesPersistedLegacyIDs(t *testing.T) {
	cleanupIDs := obsoleteMenuIDsForCleanup()
	for _, id := range []string{
		"identity-software-storage",
		"plugins-marketplace",
		"extensions-marketplace",
		"ai-gateway-overview",
		"compute-workbench-tasks-all",
		"compute-workbench-access",
		"identity-sessions",
		"access",
		"account-profile",
		"settings-about",
		"monitoring-workbench-explore",
	} {
		if !slices.Contains(cleanupIDs, id) {
			t.Fatalf("obsolete menu cleanup is missing persisted id %q", id)
		}
	}
}

func TestSyncDisabledModuleMenusCleansDeprecatedMenus(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("new sqlmock: %v", err)
	}
	t.Cleanup(func() {
		_ = sqlDB.Close()
	})

	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm postgres mock: %v", err)
	}

	deprecatedIDs := obsoleteMenuIDsForCleanup()
	deprecatedArgs := make([]driver.Value, 0, len(deprecatedIDs))
	for _, id := range deprecatedIDs {
		deprecatedArgs = append(deprecatedArgs, id)
	}

	mock.ExpectExec(`DELETE FROM menu_role_bindings WHERE menu_id IN`).WithArgs(deprecatedArgs...).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`DELETE FROM menus WHERE id IN`).WithArgs(deprecatedArgs...).WillReturnResult(sqlmock.NewResult(0, 0))

	modules := cfgpkg.ModulesConfig{
		Security:       cfgpkg.ModuleToggleConfig{Enabled: true},
		Delivery:       cfgpkg.ModuleToggleConfig{Enabled: true},
		Monitoring:     cfgpkg.ModuleToggleConfig{Enabled: true},
		AI:             cfgpkg.ModuleToggleConfig{Enabled: true},
		AIGateway:      cfgpkg.ModuleToggleConfig{Enabled: true},
		Virtualization: cfgpkg.ModuleToggleConfig{Enabled: true},
		Docker:         cfgpkg.ModuleToggleConfig{Enabled: true},
	}

	if err := syncDisabledModuleMenus(context.Background(), db, modules); err != nil {
		t.Fatalf("syncDisabledModuleMenus returned error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sql expectations: %v", err)
	}
}

func TestSeedUserUsesConfiguredUserID(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("new sqlmock: %v", err)
	}
	t.Cleanup(func() {
		_ = sqlDB.Close()
	})

	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm postgres mock: %v", err)
	}

	cfg := cfgpkg.Config{
		Auth: cfgpkg.AuthConfig{
			DevPrincipal: cfgpkg.DevPrincipalConfig{
				UserID: "67d90df8-9de4-4a7b-b3f8-86cd36f899e2",
				Name:   "OpenSoha",
				Email:  "opensoha@soha.local",
			},
		},
	}

	mock.ExpectExec(`(?s)INSERT INTO users .*ON CONFLICT \(id\) DO UPDATE SET`).
		WithArgs(cfg.Auth.DevPrincipal.UserID, "opensoha", "opensoha@soha.local", "OpenSoha", `[]`, `{"avatarUrl":"/logo.svg"}`, sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))

	if err := seedUser(context.Background(), db, cfg); err != nil {
		t.Fatalf("seedUser returned error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sql expectations: %v", err)
	}
}

func TestSeedUserDoesNotOverwriteExistingPassword(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("new sqlmock: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm postgres mock: %v", err)
	}
	cfg := cfgpkg.Config{Auth: cfgpkg.AuthConfig{DevPrincipal: cfgpkg.DevPrincipalConfig{
		UserID: "67d90df8-9de4-4a7b-b3f8-86cd36f899e2",
		Name:   "OpenSoha", Email: "opensoha@soha.local", Password: "strong-bootstrap-password",
	}}}
	existingHash, err := bcrypt.GenerateFromPassword([]byte("user-changed-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("hash existing password: %v", err)
	}

	mock.ExpectExec(`(?s)INSERT INTO users .*ON CONFLICT \(id\) DO UPDATE SET`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`(?s)SELECT password_hash FROM user_password_credentials WHERE user_id = \$1 LIMIT 1`).
		WithArgs(cfg.Auth.DevPrincipal.UserID).
		WillReturnRows(sqlmock.NewRows([]string{"password_hash"}).AddRow(string(existingHash)))

	if err := seedUser(context.Background(), db, cfg); err != nil {
		t.Fatalf("seedUser() error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sql expectations: %v", err)
	}
}

func TestSeedUserCreatesStandardInitialPassword(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("new sqlmock: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm postgres mock: %v", err)
	}
	const userID = "67d90df8-9de4-4a7b-b3f8-86cd36f899e2"
	cfg := cfgpkg.Config{Auth: cfgpkg.AuthConfig{
		DevPrincipal: cfgpkg.DevPrincipalConfig{
			UserID: userID, Name: "OpenSoha", Email: "opensoha@soha.local", Password: "opensoha",
		},
	}}

	mock.ExpectExec(`(?s)INSERT INTO users .*ON CONFLICT \(id\) DO UPDATE SET`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`(?s)SELECT password_hash FROM user_password_credentials WHERE user_id = \$1 LIMIT 1`).
		WithArgs(userID).
		WillReturnError(sql.ErrNoRows)
	mock.ExpectExec(`(?s)INSERT INTO user_password_credentials`).
		WithArgs(userID, sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))

	if err := seedUser(context.Background(), db, cfg); err != nil {
		t.Fatalf("seedUser() error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sql expectations: %v", err)
	}
}

func TestSeedUserKeepsExistingStandardPassword(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("new sqlmock: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm postgres mock: %v", err)
	}
	const userID = "67d90df8-9de4-4a7b-b3f8-86cd36f899e2"
	cfg := cfgpkg.Config{Auth: cfgpkg.AuthConfig{
		DevPrincipal: cfgpkg.DevPrincipalConfig{
			UserID: userID, Name: "OpenSoha", Email: "opensoha@soha.local", Password: "opensoha",
		},
	}}
	existingHash, err := bcrypt.GenerateFromPassword([]byte("opensoha"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("hash standard initial password: %v", err)
	}

	mock.ExpectExec(`(?s)INSERT INTO users .*ON CONFLICT \(id\) DO UPDATE SET`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`(?s)SELECT password_hash FROM user_password_credentials WHERE user_id = \$1 LIMIT 1`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"password_hash"}).AddRow(string(existingHash)))

	if err := seedUser(context.Background(), db, cfg); err != nil {
		t.Fatalf("seedUser() error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sql expectations: %v", err)
	}
}

func TestDefaultMenuSeedsIncludeVirtualizationWorkbench(t *testing.T) {
	items := defaultMenuSeeds()
	for _, id := range []string{
		"virtualization-workbench",
		"virtualization-workbench-vms",
		"virtualization-workbench-clusters",
		"virtualization-workbench-images",
		"virtualization-workbench-storage",
		"virtualization-workbench-flavors",
	} {
		if !slices.ContainsFunc(items, func(item menuSeed) bool { return item.ID == id }) {
			t.Fatalf("default menu seeds missing %s", id)
		}
	}
}

func TestDefaultMenuSeedsIncludeDockerWorkbench(t *testing.T) {
	items := defaultMenuSeeds()
	for _, id := range []string{
		"docker-workbench",
		"docker-workbench-hosts",
		"docker-workbench-projects",
		"docker-workbench-templates",
	} {
		if !slices.ContainsFunc(items, func(item menuSeed) bool { return item.ID == id }) {
			t.Fatalf("default menu seeds missing %s", id)
		}
	}
}

func TestComputeWorkbenchSeedsUseCanonicalPathsAndDisableAsOneShell(t *testing.T) {
	items := defaultMenuSeeds()
	expected := map[string]string{
		"compute-workbench":                  "/compute",
		"compute-workbench-overview":         "/compute/overview",
		"virtualization-workbench-clusters":  "/compute/virtualization/clusters",
		"virtualization-workbench-storage":   "/compute/virtualization/storage",
		"docker-workbench-hosts":             "/compute/runtimes/hosts",
		"compute-workbench-tasks-operations": "/compute/tasks/operations",
	}
	for _, id := range []string{
		"compute-workbench-tasks",
		"compute-workbench-tasks-all",
		"compute-workbench-access",
		"virtualization-workbench-operations",
		"virtualization-workbench-sync",
		"docker-workbench-operations",
		"compute-workbench-tasks-sync",
		"compute-workbench-tasks-build",
	} {
		if !slices.Contains(obsoleteMenuIDsForCleanup(), id) {
			t.Fatalf("obsolete compute menu id %s must remain in database cleanup", id)
		}
		if slices.ContainsFunc(items, func(item menuSeed) bool { return item.ID == id }) {
			t.Fatalf("obsolete compute menu id %s must not remain in seeds", id)
		}
	}
	for id, path := range expected {
		if !slices.ContainsFunc(items, func(item menuSeed) bool { return item.ID == id && item.Path == path }) {
			t.Fatalf("missing compute menu %s at %s", id, path)
		}
	}
	for _, id := range []string{"compute-workbench", "compute-workbench-overview", "compute-workbench-tasks-operations"} {
		if !slices.ContainsFunc(items, func(item menuSeed) bool { return item.ID == id && item.Section == "" }) {
			t.Fatalf("compute root menu %s must not inherit the observability section", id)
		}
	}
	if !slices.ContainsFunc(items, func(item menuSeed) bool {
		return item.ID == "compute-workbench-tasks-operations" && item.Enabled && item.LabelZH == "任务中心" && item.LabelEN == "Task Center" && item.ParentID == "compute-workbench" && item.Section == "" && item.SortOrder == 82
	}) {
		t.Fatal("canonical compute task menu must be enabled directly after Overview")
	}
	filtered := filterSeedMenusByModules(items, cfgpkg.ModulesConfig{})
	for _, item := range filtered {
		if isComputeMenuSeed(item) || isVirtualizationMenuSeed(item) || isDockerMenuSeed(item) {
			t.Fatalf("disabled modules retained compute menu %s", item.ID)
		}
	}
}

func TestDefaultMenuSeedsCoverCanonicalRouteMenus(t *testing.T) {
	items := defaultMenuSeeds()
	for _, id := range []string{
		"cluster-resources-namespaces",
		"monitoring-workbench-metrics",
		"monitoring-workbench-traces",
		"monitoring-workbench-logs",
		"ai-workbench-knowledge-pipelines",
		"ai-workbench-evaluation-lifecycle",
		"ai-workbench-memory",
		"ai-workbench-provider-fleet",
		"ai-workbench-environments",
		"ai-workbench-production-operations",
	} {
		if !slices.ContainsFunc(items, func(item menuSeed) bool { return item.ID == id && item.Enabled }) {
			t.Fatalf("default menu seeds missing canonical route menu %s", id)
		}
	}
	if slices.ContainsFunc(items, func(item menuSeed) bool {
		return item.ID == "monitoring-workbench-explore"
	}) {
		t.Fatal("removed Explore route must not remain in default menu seeds")
	}
}

func TestMonitoringWorkbenchLogMenuSeeds(t *testing.T) {
	want := map[string]struct {
		path    string
		section string
	}{
		"monitoring-workbench-overview":         {path: "/monitoring-workbench/overview"},
		"monitoring-workbench-services":         {path: "/monitoring-workbench/services", section: "observe-signals"},
		"monitoring-workbench-metrics":          {path: "/monitoring-workbench/metrics", section: "observe-signals"},
		"monitoring-workbench-traces":           {path: "/monitoring-workbench/traces", section: "observe-signals"},
		"monitoring-workbench-logs":             {path: "/monitoring-workbench/logs", section: "observe-signals"},
		"monitoring-workbench-dashboards":       {path: "/monitoring-workbench/dashboards", section: "dashboards"},
		"monitoring-workbench-providers":        {path: "/monitoring-workbench/providers", section: "observe-data"},
		"monitoring-workbench-log-data-sources": {path: "/monitoring-workbench/log-data-sources", section: "observe-data"},
		"monitoring-workbench-integrations":     {path: "/monitoring-workbench/integrations", section: "observe-data"},
		"monitoring-workbench-rules":            {path: "/monitoring-workbench/rules", section: "alerting"},
		"monitoring-workbench-alerts":           {path: "/monitoring-workbench/alerts", section: "alerting"},
		"monitoring-workbench-notifications":    {path: "/monitoring-workbench/notifications", section: "alerting"},
		"monitoring-workbench-healing":          {path: "/monitoring-workbench/healing", section: "alerting"},
		"monitoring-workbench-oncall":           {path: "/monitoring-workbench/oncall", section: "alerting"},
		"monitoring-workbench-oncall-settings":  {path: "/monitoring-workbench/oncall/settings", section: "alerting"},
		"monitoring-workbench-events":           {path: "/monitoring-workbench/events", section: "alerting"},
	}
	for _, item := range defaultMenuSeeds() {
		if expected, ok := want[item.ID]; ok && item.ParentID == "monitoring-workbench" && item.Path == expected.path && item.Section == expected.section && item.Enabled {
			delete(want, item.ID)
		}
	}
	if len(want) != 0 {
		t.Fatalf("monitoring log menu seeds are missing: %v", want)
	}
	if !slices.ContainsFunc(defaultMenuSeeds(), func(item menuSeed) bool {
		return item.ID == "monitoring-workbench" && item.LabelZH == "可观测性工作台" && item.LabelEN == "Observability Workbench"
	}) {
		t.Fatal("observability workbench seed label is missing")
	}
	for _, id := range []string{"monitoring-workbench-alerting", "monitoring-workbench-explore"} {
		if !slices.Contains(obsoleteMenuIDsForCleanup(), id) {
			t.Fatalf("legacy observability menu %s must remain in database cleanup", id)
		}
		if slices.ContainsFunc(defaultMenuSeeds(), func(item menuSeed) bool { return item.ID == id }) {
			t.Fatalf("legacy observability menu %s must not remain in seeds", id)
		}
	}
}

func TestDockerHostProvisionerPreservesCallerPermissions(t *testing.T) {
	virtualization := &captureDockerProvisionVirtualization{}
	provisioner := dockerHostProvisioner{virtualization: virtualization}
	input := appdockerHostProvisionInput("conn-pve")
	input.RequireCapacity = true
	input.IdempotencyKey = "docker-host/stable-host"
	input.ProviderParams = map[string]any{"node": "pve-a", "sourceMode": "vm_clone"}
	principal := domainidentity.Principal{
		UserID:         "docker-operator",
		UserName:       "Docker Operator",
		Roles:          []string{"docker-host-admin"},
		PermissionKeys: []string{"docker.hosts.manage"},
	}

	if _, err := provisioner.ProvisionDockerHost(context.Background(), principal, input); err != nil {
		t.Fatalf("ProvisionDockerHost() error = %v", err)
	}
	if virtualization.createPrincipal.UserID != "docker-operator" {
		t.Fatalf("create principal user = %q, want docker-operator", virtualization.createPrincipal.UserID)
	}
	if !slices.Equal(virtualization.createPrincipal.Roles, principal.Roles) {
		t.Fatalf("create principal roles = %#v, want %#v", virtualization.createPrincipal.Roles, principal.Roles)
	}
	if !slices.Equal(virtualization.createPrincipal.PermissionKeys, principal.PermissionKeys) {
		t.Fatalf("create principal permission keys = %#v, want %#v", virtualization.createPrincipal.PermissionKeys, principal.PermissionKeys)
	}
	if virtualization.createInput.CloudInit == "" || virtualization.createInput.ImageID != "image-1" || virtualization.createInput.MemoryMiB != 4096 {
		t.Fatalf("create vm input = %#v", virtualization.createInput)
	}
	if virtualization.createInput.Node != "pve-a" || virtualization.createInput.SourceMode != "vm_clone" {
		t.Fatalf("clone source routing = %#v", virtualization.createInput)
	}
	if !virtualization.createInput.RequireCapacity || virtualization.createInput.IdempotencyKey != input.IdempotencyKey {
		t.Fatalf("capacity or idempotency lost: %+v", virtualization.createInput)
	}

	if _, err := provisioner.CancelProvisionTask(context.Background(), principal, "task-1"); err != nil {
		t.Fatalf("CancelProvisionTask() error = %v", err)
	}
	if virtualization.cancelPrincipal.UserID != "docker-operator" || !slices.Equal(virtualization.cancelPrincipal.Roles, principal.Roles) {
		t.Fatalf("cancel principal = %#v", virtualization.cancelPrincipal)
	}
}

func TestDefaultMenuSeedsIncludeUnifiedAIWorkbench(t *testing.T) {
	items := defaultMenuSeeds()
	var workbench *menuSeed
	children := map[string]struct {
		path    string
		section string
	}{
		"ai-workbench-overview":        {path: "/ai-workbench/overview"},
		"ai-workbench-chat":            {path: "/ai-workbench/chat", section: "ai-interaction"},
		"ai-workbench-companion":       {path: "/ai-workbench/companion", section: "ai-interaction"},
		"ai-workbench-knowledge":       {path: "/ai-workbench/knowledge", section: "ai-interaction"},
		"ai-workbench-inspection":      {path: "/ai-workbench/inspection", section: "ai-interaction"},
		"ai-workbench-tasks":           {path: "/ai-workbench/tasks", section: "ai-interaction"},
		"ai-workbench-agent-runs":      {path: "/ai-workbench/agent-runs", section: "ai-interaction"},
		"ai-workbench-evaluations":     {path: "/ai-workbench/evaluations", section: "ai-interaction"},
		"ai-workbench-context":         {path: "/ai-workbench/context", section: "ai-engineering"},
		"ai-workbench-mcp":             {path: "/ai-workbench/mcp", section: "ai-engineering"},
		"ai-workbench-data-sources":    {path: "/ai-workbench/data-sources", section: "ai-engineering"},
		"ai-workbench-skills":          {path: "/ai-workbench/skills", section: "ai-engineering"},
		"ai-workbench-tool-settings":   {path: "/ai-workbench/tool-settings", section: "ai-engineering"},
		"ai-workbench-agent-providers": {path: "/ai-workbench/agent-providers", section: "ai-engineering"},
		"ai-workbench-model-settings":  {path: "/ai-workbench/model-settings", section: "ai-model-access"},
		"ai-gateway-relay":             {path: "/ai-gateway/relay", section: "ai-model-access"},
		"ai-gateway-manifest":          {path: "/ai-gateway/manifest", section: "ai-governance"},
		"ai-gateway-clients":           {path: "/ai-gateway/clients", section: "ai-model-access"},
		"ai-gateway-tokens":            {path: "/ai-gateway/tokens", section: "ai-model-access"},
		"ai-gateway-governance":        {path: "/ai-gateway/governance", section: "ai-governance"},
		"ai-gateway-call-logs":         {path: "/ai-gateway/call-logs", section: "ai-governance"},
	}
	for i := range items {
		if items[i].ID == "ai-workbench" {
			workbench = &items[i]
			continue
		}
		if want, ok := children[items[i].ID]; ok {
			if items[i].ParentID != "ai-workbench" {
				t.Fatalf("%s parent = %q, want ai-workbench", items[i].ID, items[i].ParentID)
			}
			if items[i].Path != want.path || items[i].Section != want.section {
				t.Fatalf("%s = path %q section %q, want path %q section %q", items[i].ID, items[i].Path, items[i].Section, want.path, want.section)
			}
			delete(children, items[i].ID)
		}
	}
	if workbench == nil {
		t.Fatal("default menu seeds missing ai-workbench")
	}
	if workbench.ParentID != "" || workbench.Path != "/ai-workbench" || workbench.Section != "ops" {
		t.Fatalf("AI workbench root = %#v", workbench)
	}
	if len(children) > 0 {
		t.Fatalf("default menu seeds missing AI Gateway child menus: %v", children)
	}
}

func TestDefaultMenuSeedsIncludeExtensionCenter(t *testing.T) {
	items := defaultMenuSeeds()
	var center *menuSeed
	children := map[string]string{
		"settings-extensions-marketplace": "/plugins/marketplace",
	}
	for i := range items {
		if items[i].ID == "settings-extensions" {
			center = &items[i]
			continue
		}
		wantPath, ok := children[items[i].ID]
		if !ok {
			continue
		}
		if items[i].ParentID != "settings-extensions" {
			t.Fatalf("%s parent = %q, want settings-extensions", items[i].ID, items[i].ParentID)
		}
		if items[i].Path != wantPath {
			t.Fatalf("%s path = %q, want %s", items[i].ID, items[i].Path, wantPath)
		}
		delete(children, items[i].ID)
	}
	if center == nil {
		t.Fatal("default menu seeds missing settings-extensions")
	}
	if center.ParentID != "" || center.Path != "/settings/extensions" || center.Section != "admin" {
		t.Fatalf("extension center = %#v, want settings workbench root /settings/extensions", center)
	}
	if len(children) > 0 {
		t.Fatalf("default menu seeds missing extension center child menus: %v", children)
	}
}

func TestDefaultMenuSeedsExposeAccessPagesAsDirectMenus(t *testing.T) {
	items := defaultMenuSeeds()
	expected := map[string]int{
		"access-users":    10,
		"access-roles":    20,
		"access-teams":    30,
		"access-policies": 40,
	}

	for _, item := range items {
		sortOrder, ok := expected[item.ID]
		if !ok {
			continue
		}
		if item.ParentID != "" {
			t.Fatalf("access seed menu %q parent = %q, want direct menu", item.ID, item.ParentID)
		}
		if item.Section != "users" {
			t.Fatalf("access seed menu %q section = %q, want users", item.ID, item.Section)
		}
		if item.SortOrder != sortOrder {
			t.Fatalf("access seed menu %q sort order = %d, want %d", item.ID, item.SortOrder, sortOrder)
		}
		delete(expected, item.ID)
	}
	if len(expected) > 0 {
		t.Fatalf("default menu seeds missing direct access menus: %v", expected)
	}
}

func TestDefaultMenuSeedsGroupSettingsCenterMenus(t *testing.T) {
	items := defaultMenuSeeds()
	expected := map[string]struct {
		section   string
		sortOrder int
	}{
		"identity-overview":              {section: "", sortOrder: 1},
		"identity-software":              {section: "software", sortOrder: 5},
		"settings-overview":              {section: "", sortOrder: 1},
		"identity-applications":          {section: "provider", sortOrder: 10},
		"identity-app-hosting":           {section: "provider", sortOrder: 15},
		"identity-providers":             {section: "provider", sortOrder: 20},
		"identity-outposts":              {section: "provider", sortOrder: 30},
		"identity-login-records":         {section: "provider", sortOrder: 40},
		"settings-source-control":        {section: "integrations", sortOrder: 10},
		"settings-secrets":               {section: "integrations", sortOrder: 20},
		"menus":                          {section: "users", sortOrder: 50},
		"settings-login":                 {section: "users", sortOrder: 60},
		"announcements":                  {section: "operations", sortOrder: 30},
		"system-online-users":            {section: "operations", sortOrder: 40},
		"operations":                     {section: "operations", sortOrder: 50},
		"audit":                          {section: "operations", sortOrder: 60},
		"settings-branding":              {section: "extensions", sortOrder: 10},
		"settings-runtime-configuration": {section: "operations", sortOrder: 80},
		"settings-backup":                {section: "operations", sortOrder: 90},
	}

	for _, item := range items {
		want, ok := expected[item.ID]
		if !ok {
			continue
		}
		if item.Section != want.section || item.SortOrder != want.sortOrder {
			t.Fatalf("settings menu %q section/sort = %q/%d, want %q/%d", item.ID, item.Section, item.SortOrder, want.section, want.sortOrder)
		}
		delete(expected, item.ID)
	}
	if len(expected) > 0 {
		t.Fatalf("default menu seeds missing grouped settings menus: %v", expected)
	}
}

func TestRuntimeConfigurationMenuSeedMatchesFrontendRoute(t *testing.T) {
	for _, item := range defaultMenuSeeds() {
		if item.ID != "settings-runtime-configuration" {
			continue
		}
		if item.ParentID != "settings" || item.Path != "/settings/runtime-configuration" {
			t.Fatalf("runtime configuration menu = %#v", item)
		}
		return
	}
	t.Fatal("default menu seeds missing settings-runtime-configuration")
}

func TestBackupMenuSeedMatchesFrontendRoute(t *testing.T) {
	for _, item := range defaultMenuSeeds() {
		if item.ID == "settings-backup" {
			if item.ParentID != "settings" || item.Path != "/settings/backup" || item.LabelZH != "备份与恢复" {
				t.Fatalf("backup menu = %#v", item)
			}
			return
		}
	}
	t.Fatal("default menu seeds missing settings-backup")
}

func TestSourceControlMenuSeedMatchesFrontendRoute(t *testing.T) {
	for _, item := range defaultMenuSeeds() {
		if item.ID != "settings-source-control" {
			continue
		}
		if item.ParentID != "settings" || item.Path != "/settings/source-control" {
			t.Fatalf("source control menu = %#v", item)
		}
		return
	}
	t.Fatal("default menu seeds missing settings-source-control")
}

func TestHomeWorkbenchMenuSeedMatchesPortalRoute(t *testing.T) {
	for _, item := range defaultMenuSeeds() {
		if item.ID != "home-workbench" {
			continue
		}
		if item.ParentID != "" || item.Path != "/portal" || item.LabelZH != "首页" {
			t.Fatalf("home workbench menu = %#v", item)
		}
		return
	}
	t.Fatal("default menu seeds missing home-workbench")
}

func TestObsoleteMenusCleanLegacyRuntimeConfigurationID(t *testing.T) {
	if !slices.Contains(obsoleteMenuIDsForCleanup(), "settings-runtime-config") {
		t.Fatal("legacy runtime configuration menu id must be cleaned during seed replay")
	}
}

func TestObsoleteMenusCleanRemovedSystemIntegrationsCatalog(t *testing.T) {
	if !slices.Contains(obsoleteMenuIDsForCleanup(), "settings-system-integrations") {
		t.Fatal("removed system integrations catalog menu must be cleaned during seed replay")
	}
}

func TestDefaultMenuSeedsUseFullSystemLogLabels(t *testing.T) {
	items := defaultMenuSeeds()
	expected := map[string]struct {
		labelZH string
		labelEN string
	}{
		"operations": {labelZH: "操作日志", labelEN: "Operation Logs"},
		"audit":      {labelZH: "审计日志", labelEN: "Audit Logs"},
	}

	for _, item := range items {
		labels, ok := expected[item.ID]
		if !ok {
			continue
		}
		if item.LabelZH != labels.labelZH || item.LabelEN != labels.labelEN {
			t.Fatalf("system log menu %q labels = %q/%q, want %q/%q", item.ID, item.LabelZH, item.LabelEN, labels.labelZH, labels.labelEN)
		}
		delete(expected, item.ID)
	}
	if len(expected) > 0 {
		t.Fatalf("default menu seeds missing system log menus: %v", expected)
	}
}

func TestDefaultMenuSeedsKeepAccountUtilitiesOutOfSettings(t *testing.T) {
	items := defaultMenuSeeds()
	removed := map[string]bool{"account-profile": false, "settings-about": false}
	for _, item := range items {
		if _, ok := removed[item.ID]; ok {
			removed[item.ID] = true
		}
	}
	for id, found := range removed {
		if found {
			t.Fatalf("account utility %q must not be a settings menu seed", id)
		}
	}
}

func TestDefaultMenuSeedsPlaceApplicationCenterFirstInDelivery(t *testing.T) {
	items := defaultMenuSeeds()
	var applicationCenter *menuSeed
	for i := range items {
		if items[i].ID == "builds" {
			applicationCenter = &items[i]
			break
		}
	}
	if applicationCenter == nil {
		t.Fatal("default menu seeds missing builds")
	}

	for _, item := range items {
		if item.Section != "delivery" || item.ID == applicationCenter.ID {
			continue
		}
		if item.SortOrder <= applicationCenter.SortOrder {
			t.Fatalf("application center sort order = %d, delivery menu %q sort order = %d", applicationCenter.SortOrder, item.ID, item.SortOrder)
		}
	}
}

func TestDefaultMenuSeedsGroupDeliveryWorkbenchByUserTask(t *testing.T) {
	items := defaultMenuSeeds()
	expected := map[string]string{
		"builds":                         "delivery",
		"delivery-overview":              "delivery",
		"delivery-manifest-library":      "delivery",
		"delivery-onboarding":            "delivery",
		"release-board":                  "delivery",
		"delivery-testing":               "delivery",
		"delivery-analysis":              "delivery",
		"release-bundles":                "delivery-records",
		"releases":                       "delivery-records",
		"delivery-blueprints":            "delivery-platform",
		"build-templates":                "delivery-platform",
		"workflow-templates":             "delivery-platform",
		"delivery-environment-directory": "delivery-platform",
		"registries":                     "delivery-platform",
	}
	for _, item := range items {
		section, ok := expected[item.ID]
		if !ok {
			continue
		}
		if item.Section != section {
			t.Fatalf("menu seed %q section = %q, want %q", item.ID, item.Section, section)
		}
		delete(expected, item.ID)
	}
	if len(expected) > 0 {
		t.Fatalf("default menu seeds missing delivery menus: %v", expected)
	}
}

func TestFilterSeedMenusByModulesRemovesVirtualizationWhenDisabled(t *testing.T) {
	items := filterSeedMenusByModules(defaultMenuSeeds(), cfgpkg.ModulesConfig{
		Delivery:       cfgpkg.ModuleToggleConfig{Enabled: true},
		Monitoring:     cfgpkg.ModuleToggleConfig{Enabled: true},
		AI:             cfgpkg.ModuleToggleConfig{Enabled: true},
		Virtualization: cfgpkg.ModuleToggleConfig{Enabled: false},
	})

	for _, item := range items {
		if isVirtualizationMenuSeed(item) {
			t.Fatalf("virtualization seed menu %q should be filtered when module is disabled", item.ID)
		}
	}
}

func TestFilterSeedMenusByModulesRemovesDockerWhenDisabled(t *testing.T) {
	items := filterSeedMenusByModules(defaultMenuSeeds(), cfgpkg.ModulesConfig{
		Delivery:       cfgpkg.ModuleToggleConfig{Enabled: true},
		Monitoring:     cfgpkg.ModuleToggleConfig{Enabled: true},
		AI:             cfgpkg.ModuleToggleConfig{Enabled: true},
		Virtualization: cfgpkg.ModuleToggleConfig{Enabled: true},
		Docker:         cfgpkg.ModuleToggleConfig{Enabled: false},
	})

	for _, item := range items {
		if isDockerMenuSeed(item) {
			t.Fatalf("docker seed menu %q should be filtered when module is disabled", item.ID)
		}
	}
}

func TestFilterSeedMenusByModulesRemovesAIGatewayWhenDisabled(t *testing.T) {
	items := filterSeedMenusByModules(defaultMenuSeeds(), cfgpkg.ModulesConfig{
		Delivery:       cfgpkg.ModuleToggleConfig{Enabled: true},
		Monitoring:     cfgpkg.ModuleToggleConfig{Enabled: true},
		AI:             cfgpkg.ModuleToggleConfig{Enabled: true},
		AIGateway:      cfgpkg.ModuleToggleConfig{Enabled: false},
		Virtualization: cfgpkg.ModuleToggleConfig{Enabled: true},
		Docker:         cfgpkg.ModuleToggleConfig{Enabled: true},
	})

	foundAIWorkbench := false
	foundExtensionCenter := false
	for _, item := range items {
		if isAIGatewayMenuSeed(item) {
			t.Fatalf("AI Gateway seed menu %q should be filtered when module is disabled", item.ID)
		}
		if item.ID == "ai-workbench" {
			foundAIWorkbench = true
		}
		if item.ID == "settings-extensions" {
			foundExtensionCenter = true
		}
	}
	if !foundAIWorkbench {
		t.Fatal("AI workbench root should remain when only AI Gateway is disabled")
	}
	if !foundExtensionCenter {
		t.Fatal("extension center should remain when AI Gateway is disabled")
	}
}

func TestDisabledModuleMenuIDsIncludesAIGatewayWhenSeedVersionIsCurrent(t *testing.T) {
	menuIDs := disabledModuleMenuIDs(defaultMenuSeeds(), cfgpkg.ModulesConfig{
		Delivery:       cfgpkg.ModuleToggleConfig{Enabled: true},
		Monitoring:     cfgpkg.ModuleToggleConfig{Enabled: true},
		AI:             cfgpkg.ModuleToggleConfig{Enabled: true},
		AIGateway:      cfgpkg.ModuleToggleConfig{Enabled: false},
		Virtualization: cfgpkg.ModuleToggleConfig{Enabled: true},
		Docker:         cfgpkg.ModuleToggleConfig{Enabled: true},
	})

	for _, id := range []string{
		"ai-gateway-relay",
		"ai-gateway-manifest",
		"ai-gateway-clients",
		"ai-gateway-tokens",
		"ai-gateway-governance",
		"ai-gateway-call-logs",
	} {
		if !slices.Contains(menuIDs, id) {
			t.Fatalf("disabled module menu IDs = %v, missing %s", menuIDs, id)
		}
	}
	if slices.Contains(menuIDs, "ai-workbench") {
		t.Fatalf("disabled module menu IDs should keep AI workbench when only AI Gateway is disabled: %v", menuIDs)
	}
	if slices.Contains(menuIDs, "settings-extensions") || slices.Contains(menuIDs, "settings-extensions-marketplace") {
		t.Fatalf("disabled AI Gateway module should keep extension center menus: %v", menuIDs)
	}
}

func TestFilterSeedMenusByModulesKeepsAIGatewayWhenAIModuleDisabled(t *testing.T) {
	items := filterSeedMenusByModules(defaultMenuSeeds(), cfgpkg.ModulesConfig{
		Delivery:       cfgpkg.ModuleToggleConfig{Enabled: true},
		Monitoring:     cfgpkg.ModuleToggleConfig{Enabled: true},
		AI:             cfgpkg.ModuleToggleConfig{Enabled: false},
		AIGateway:      cfgpkg.ModuleToggleConfig{Enabled: true},
		Virtualization: cfgpkg.ModuleToggleConfig{Enabled: true},
		Docker:         cfgpkg.ModuleToggleConfig{Enabled: true},
	})

	foundGatewayIDs := map[string]bool{
		"ai-gateway-relay":      false,
		"ai-gateway-manifest":   false,
		"ai-gateway-clients":    false,
		"ai-gateway-tokens":     false,
		"ai-gateway-governance": false,
		"ai-gateway-call-logs":  false,
	}
	foundUnifiedRoot := false
	for _, item := range items {
		if isAIFeatureMenuSeed(item) {
			t.Fatalf("AI feature seed menu %q should be filtered when AI module is disabled", item.ID)
		}
		if item.ID == "ai-workbench" {
			foundUnifiedRoot = true
		}
		if _, ok := foundGatewayIDs[item.ID]; ok {
			foundGatewayIDs[item.ID] = true
		}
	}
	if !foundUnifiedRoot {
		t.Fatal("unified AI workbench root should remain for Gateway-only deployments")
	}
	for id, found := range foundGatewayIDs {
		if !found {
			t.Fatalf("AI Gateway menu %s should remain when AI module is disabled but AI Gateway is enabled", id)
		}
	}
}
