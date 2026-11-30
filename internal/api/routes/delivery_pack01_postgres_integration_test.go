package routes

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	contractsresource "github.com/opensoha/soha/contracts/resource"
	apiHandlers "github.com/opensoha/soha/internal/api/handlers"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	appaccess "github.com/opensoha/soha/internal/application/access"
	appannouncement "github.com/opensoha/soha/internal/application/announcement"
	appapp "github.com/opensoha/soha/internal/application/app"
	appbuild "github.com/opensoha/soha/internal/application/build"
	appcatalog "github.com/opensoha/soha/internal/application/catalog"
	appdelivery "github.com/opensoha/soha/internal/application/delivery"
	appmenu "github.com/opensoha/soha/internal/application/menu"
	appplugin "github.com/opensoha/soha/internal/application/plugin"
	apprelease "github.com/opensoha/soha/internal/application/release"
	appworkflow "github.com/opensoha/soha/internal/application/workflow"
	domainapp "github.com/opensoha/soha/internal/domain/application"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/infrastructure/config"
	dbstore "github.com/opensoha/soha/internal/infrastructure/db"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/keyring"
	repoannouncement "github.com/opensoha/soha/internal/repository/announcement"
	repoapp "github.com/opensoha/soha/internal/repository/application"
	repobuild "github.com/opensoha/soha/internal/repository/build"
	repocatalog "github.com/opensoha/soha/internal/repository/catalog"
	repodelivery "github.com/opensoha/soha/internal/repository/delivery"
	repomenu "github.com/opensoha/soha/internal/repository/menu"
	repoplugin "github.com/opensoha/soha/internal/repository/plugin"
	reporelease "github.com/opensoha/soha/internal/repository/release"
	repoworkflow "github.com/opensoha/soha/internal/repository/workflow"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

const (
	pack01MigrationPath = "../../../migrations/postgres"
	pack01Samples       = 50
	pack01Concurrency   = 20
)

var pack01EnvKeys = []string{"dev", "test", "staging", "prod", "perf-a", "perf-b", "perf-c", "perf-d", "perf-e", "perf-f"}

var pack01ServiceKinds = []string{"stateless", "stateful", "helm", "daemon", "job"}

// TestPack01DeliveryPostgresIntegration is an opt-in real PostgreSQL acceptance
// and performance baseline. It expects a dedicated, disposable database.
func TestPack01DeliveryPostgresIntegration(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SOHA_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("SOHA_TEST_POSTGRES_DSN not set")
	}
	store, counter := pack01OpenStore(t, dsn)
	var seed *pack01Seed
	t.Run("MigrationsAndLegacyAliasIdempotency", func(t *testing.T) {
		pack01RunMigrations(t, store)
	})
	t.Run("CapacitySeedAndExplainAnalyze", func(t *testing.T) {
		seed = pack01SeedAll(t, store)
		require.NotNil(t, seed)
		pack01ExplainQueries(t, store, seed)
	})
	t.Run("FiftySampleDeliveryLatencyAndIsolationBaseline", func(t *testing.T) {
		require.NotNil(t, seed, "capacity seed subtest must run first")
		pack01RunLatencyBaseline(t, store, counter, seed)
	})
	t.Run("Task140RealBackendApiBaseline", func(t *testing.T) {
		require.NotNil(t, seed, "capacity seed subtest must run first")
		pack01RunTask140Baseline(t, store, seed)
	})
}

func pack01OpenStore(t *testing.T, dsn string) (*dbstore.Store, *atomic.Int64) {
	t.Helper()
	cfg, err := pgx.ParseConfig(dsn)
	require.NoError(t, err)
	port := int(cfg.Port)
	if port == 0 {
		port = 5432
	}
	store, err := dbstore.New(config.DatabaseConfig{
		Driver: "postgres", Host: cfg.Host, Port: port, Name: cfg.Database,
		User: cfg.User, Password: cfg.Password, SSLMode: pack01SSLMode(dsn),
		MaxOpenConns: 24, MaxIdleConns: 12,
	}, zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	require.NoError(t, store.Ping(t.Context()))
	counter := &atomic.Int64{}
	// GORM routes Find/Scan through the Query processor but Raw(...).Rows()
	// through the Row processor. Count both so the SQL budgets observe every
	// read statement emitted by the repositories.
	countQuery := func(*gorm.DB) { counter.Add(1) }
	require.NoError(t, store.DB().Callback().Query().Register("pack01_query_counter", countQuery))
	require.NoError(t, store.DB().Callback().Row().Register("pack01_row_counter", countQuery))
	return store, counter
}

// pack01SSLMode preserves the caller's sslmode instead of forcing a plaintext
// connection. Carbon may hand over a TLS-required DSN.
func pack01SSLMode(dsn string) string {
	if parsed, err := url.Parse(dsn); err == nil && parsed.Scheme != "" {
		if mode := strings.TrimSpace(parsed.Query().Get("sslmode")); mode != "" {
			return mode
		}
		return "disable"
	}
	for _, field := range strings.Fields(dsn) {
		if strings.HasPrefix(field, "sslmode=") {
			if mode := strings.TrimSpace(strings.TrimPrefix(field, "sslmode=")); mode != "" {
				return mode
			}
		}
	}
	return "disable"
}

func pack01RunMigrations(t *testing.T, store *dbstore.Store) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(pack01MigrationPath, "*.sql"))
	require.NoError(t, err)
	require.NotEmpty(t, files)
	require.FileExists(t, filepath.Join(pack01MigrationPath, "0001_init.sql"))
	require.FileExists(t, filepath.Join(pack01MigrationPath, "0177_assistant_mesh_profile_defaults.sql"))
	require.NoError(t, store.MigrateFromFile(t.Context(), pack01MigrationPath))
	t.Logf("PACK01_MIGRATIONS path=%s files=%d", pack01MigrationPath, len(files))
	pack01AssertAppliedMigrations(t, store, len(files))
	pack01AssertLegacyAliasIdempotency(t, store, len(files))
}

func pack01AssertAppliedMigrations(t *testing.T, store *dbstore.Store, fileCount int) {
	t.Helper()
	for _, basename := range []string{
		"0001_init.sql", "0079_application_config_version.sql",
		"0114_vm_admission_credentials.sql", "0177_assistant_mesh_profile_defaults.sql",
	} {
		got := pack01Scalar(t, store, `SELECT COUNT(*) FROM public.schema_migrations WHERE filename LIKE $1`, "%/"+basename)
		require.GreaterOrEqual(t, got, int64(1), "migration %s was not recorded", basename)
	}
	total := pack01Scalar(t, store, `SELECT COUNT(*) FROM public.schema_migrations`)
	require.GreaterOrEqual(t, total, int64(fileCount))
	var version int
	require.NoError(t, store.SQLDB().QueryRowContext(t.Context(), `SHOW server_version_num`).Scan(&version))
	t.Logf("PACK01_MIGRATIONS recorded=%d expected_at_least=%d server_version_num=%d", total, fileCount, version)
}

func pack01AssertLegacyAliasIdempotency(t *testing.T, store *dbstore.Store, fileCount int) {
	t.Helper()
	const newBasename = "0172_assistant_mesh_delegations.sql"
	const legacyName = "migrations/postgres/0157_assistant_mesh_delegations.sql"
	ctx := t.Context()
	before := pack01Scalar(t, store, `SELECT COUNT(*) FROM public.schema_migrations`)
	_, err := store.SQLDB().ExecContext(ctx, `DELETE FROM public.schema_migrations WHERE filename LIKE $1`, "%/"+newBasename)
	require.NoError(t, err)
	_, err = store.SQLDB().ExecContext(ctx, `INSERT INTO public.schema_migrations (filename, executed_at)
		VALUES ($1, TIMESTAMP '2000-01-01 00:00:00')
		ON CONFLICT (filename) DO UPDATE SET executed_at = EXCLUDED.executed_at`, legacyName)
	require.NoError(t, err)
	require.NoError(t, store.MigrateFromFile(ctx, pack01MigrationPath))
	after := pack01Scalar(t, store, `SELECT COUNT(*) FROM public.schema_migrations`)
	require.Equal(t, before, after, "legacy alias must not duplicate migration records")
	require.Equal(t, int64(0), pack01Scalar(t, store, `SELECT COUNT(*) FROM public.schema_migrations WHERE filename LIKE $1`, "%/"+newBasename))
	require.Equal(t, int64(1), pack01Scalar(t, store, `SELECT COUNT(*) FROM public.schema_migrations WHERE filename = $1`, legacyName))
	var executedAt time.Time
	require.NoError(t, store.SQLDB().QueryRowContext(ctx,
		`SELECT executed_at FROM public.schema_migrations WHERE filename = $1`, legacyName).Scan(&executedAt))
	require.Equal(t, 2000, executedAt.Year(), "legacy alias migration was re-executed")
	require.GreaterOrEqual(t, after, int64(fileCount))
	t.Logf("PACK01_ALIAS_IDEMPOTENCY legacy=%s executed_at=%s total=%d", legacyName, executedAt.UTC().Format(time.RFC3339), after)
}

func pack01Scalar(t *testing.T, store *dbstore.Store, query string, args ...any) int64 {
	t.Helper()
	var value int64
	require.NoError(t, store.SQLDB().QueryRowContext(t.Context(), query, args...).Scan(&value))
	return value
}

// pack01Seed holds stable identities used by the HTTP baseline subtests.
type pack01Seed struct {
	appIDs           []string
	envIDs           map[string]string
	bindings         map[string]map[string]string
	services         map[string][]string
	specialTargetIDs map[string]string
}

func (s *pack01Seed) binding(appID, envKey string) string {
	return s.bindings[appID][envKey]
}

func pack01SeedAll(t *testing.T, store *dbstore.Store) *pack01Seed {
	t.Helper()
	pack01Cleanup(t, store)
	seed := &pack01Seed{
		envIDs:           map[string]string{},
		bindings:         map[string]map[string]string{},
		services:         map[string][]string{},
		specialTargetIDs: map[string]string{},
	}
	pack01SeedClusters(t, store)
	pack01SeedEnvironments(t, store, seed)
	pack01SeedApplications(t, store, seed)
	pack01SeedBindings(t, store, seed)
	require.Len(t, seed.specialTargetIDs, 7, "special dev targets must cover every workload kind")
	pack01SeedHistory(t, store, seed)
	pack01AssertSeedCounts(t, store)
	return seed
}

func pack01Cleanup(t *testing.T, store *dbstore.Store) {
	t.Helper()
	for _, query := range []string{
		`DELETE FROM release_targets WHERE application_environment_id LIKE 'p01-%'`,
		`DELETE FROM execution_tasks WHERE application_id LIKE 'p01-%' OR id LIKE 'p01-%'`,
		`DELETE FROM release_bundles WHERE application_id LIKE 'p01-%' OR id LIKE 'p01-%'`,
		`DELETE FROM build_records WHERE project_id LIKE 'p01-%' OR id LIKE 'p01-%'`,
		`DELETE FROM workflow_runs WHERE application_id LIKE 'p01-%' OR id LIKE 'p01-%'`,
		`DELETE FROM deploy_records WHERE project_id LIKE 'p01-%' OR id LIKE 'p01-%'`,
		`DELETE FROM application_environments WHERE id LIKE 'p01-%'`,
		`DELETE FROM application_services WHERE id LIKE 'p01-%'`,
		`DELETE FROM applications WHERE id LIKE 'p01-%'`,
		`DELETE FROM delivery_environments WHERE id LIKE 'p01-%'`,
		`DELETE FROM clusters WHERE id LIKE 'p01-%'`,
	} {
		require.NoError(t, store.DB().Exec(query).Error)
	}
}

func pack01SeedClusters(t *testing.T, store *dbstore.Store) {
	t.Helper()
	rows := make([][]any, 0, len(pack01EnvKeys))
	for _, envKey := range []string{"dev", "test", "staging", "prod"} {
		rows = append(rows, []any{pack01ClusterForEnv(envKey), envKey + " baseline cluster", envKey})
	}
	pack01ExecRows(t, store, `INSERT INTO clusters (id, name, region, environment) VALUES (?, ?, 'local', ?)`, rows)
}

func pack01SeedEnvironments(t *testing.T, store *dbstore.Store, seed *pack01Seed) {
	t.Helper()
	rows := make([][]any, 0, len(pack01EnvKeys))
	for index, envKey := range pack01EnvKeys {
		id := "p01-env-" + envKey
		seed.envIDs[envKey] = id
		rows = append(rows, []any{id, envKey, strings.ToUpper(envKey[:1]) + envKey[1:], envKey, index, index, envKey == "prod", envKey == "prod"})
	}
	pack01ExecRows(t, store, `INSERT INTO delivery_environments
		(id, environment_key, name, tier, stage_level, sort_order, is_production, requires_approval, enabled)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, TRUE)`, rows)
	t.Logf("PACK01_ENVIRONMENTS canonical=dev,test,staging,prod extra_perf=%d total=%d reason=UNIQUE(application_id,environment_id)_caps_1000_bindings", len(pack01EnvKeys)-4, len(pack01EnvKeys))
}

func pack01SeedApplications(t *testing.T, store *dbstore.Store, seed *pack01Seed) {
	t.Helper()
	apps := make([][]any, 0, 100)
	services := make([][]any, 0, 500)
	for i := 0; i < 100; i++ {
		appID := fmt.Sprintf("p01-app-%d", i)
		seed.appIDs = append(seed.appIDs, appID)
		apps = append(apps, []any{appID, fmt.Sprintf("Pack01 App %d", i), fmt.Sprintf("pack01-app-%d", i), "baseline", "go"})
		for j := 0; j < len(pack01ServiceKinds); j++ {
			serviceID := fmt.Sprintf("p01-svc-%d-%d", i, j)
			seed.services[appID] = append(seed.services[appID], serviceID)
			services = append(services, []any{serviceID, appID, fmt.Sprintf("svc-%d", j), fmt.Sprintf("App %d Service %d", i, j), pack01ServiceKinds[j]})
		}
	}
	pack01ExecRows(t, store, `INSERT INTO applications (id, name, app_key, app_group, language, enabled, metadata)
		VALUES (?, ?, ?, ?, ?, TRUE, '{}'::json)`, apps)
	pack01ExecRows(t, store, `INSERT INTO application_services (id, application_id, service_key, service_name, service_kind, enabled, metadata)
		VALUES (?, ?, ?, ?, ?, TRUE, '{}'::jsonb)`, services)
}

func pack01SeedBindings(t *testing.T, store *dbstore.Store, seed *pack01Seed) {
	t.Helper()
	for appIndex, appID := range seed.appIDs {
		seed.bindings[appID] = map[string]string{}
		for _, envKey := range pack01EnvKeys {
			bindingID := fmt.Sprintf("p01-bind-%d-%s", appIndex, envKey)
			seed.bindings[appID][envKey] = bindingID
			pack01InsertBinding(t, store, bindingID, appID, seed.envIDs[envKey], pack01ClusterForEnv(envKey), fmt.Sprintf("app-%d", appIndex))
			if appIndex == 0 && envKey == "dev" {
				pack01SeedSpecialTargets(t, store, seed, bindingID)
				continue
			}
			pack01InsertTarget(t, store, pack01TargetSpec{
				id: fmt.Sprintf("p01-tgt-%d-%s", appIndex, envKey), bindingID: bindingID,
				clusterID: pack01ClusterForEnv(envKey), namespace: fmt.Sprintf("app-%d", appIndex),
				kind: "Deployment", name: fmt.Sprintf("dep-%d", appIndex), serviceID: seed.services[appID][0],
			})
		}
	}
}

func pack01InsertBinding(t *testing.T, store *dbstore.Store, id, appID, envID, clusterID, namespace string) {
	t.Helper()
	err := store.DB().Exec(`INSERT INTO application_environments
		(id, application_id, environment_id, cluster_id, namespace, build_policy, release_policy, resource_selector)
		VALUES (?, ?, ?, ?, ?, '{}'::json, '{}'::json, '{}'::jsonb)`, id, appID, envID, clusterID, namespace).Error
	require.NoError(t, err)
}

type pack01TargetSpec struct {
	id, bindingID, clusterID, namespace, kind, name, serviceID, crdName, targetKind string
	helm, imported                                                                  bool
}

func pack01InsertTarget(t *testing.T, store *dbstore.Store, spec pack01TargetSpec) {
	t.Helper()
	metadata := map[string]any{"serviceId": spec.serviceID}
	helmJSON := "null"
	if spec.helm {
		helmJSON = `{"releaseName":"` + spec.name + `","source":{"chart":"app","repositoryUrl":"https://charts.example","values":{},"version":"1.0.0"}}`
	}
	if spec.imported || spec.crdName != "" {
		pack01AttachImportedSource(t, metadata, spec, "example.soha.io/v1")
	}
	encoded, err := json.Marshal(metadata)
	require.NoError(t, err)
	targetKind := spec.targetKind
	if targetKind == "" {
		targetKind = "k8s_workload"
	}
	err = store.DB().Exec(`INSERT INTO release_targets
		(id, application_environment_id, cluster_id, namespace, workload_kind, workload_name, container_name,
		 metadata, target_kind, executor_kind, helm_configuration, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, 'main', ?::jsonb, ?, 'k8s_job_runner', ?::jsonb, NOW(), NOW())`,
		spec.id, spec.bindingID, spec.clusterID, spec.namespace, spec.kind, spec.name, string(encoded), targetKind, helmJSON).Error
	require.NoError(t, err)
}

func pack01AttachImportedSource(t *testing.T, metadata map[string]any, spec pack01TargetSpec, apiVersion string) {
	t.Helper()
	uid := "uid-" + spec.name
	metadata["importSource"] = "kubernetes"
	source := map[string]any{
		"resource": map[string]any{
			"clusterId": spec.clusterID, "apiVersion": apiVersion, "kind": spec.kind,
			"name": spec.name, "namespace": spec.namespace, "uid": uid,
		},
		"specDigest": "digest-" + spec.name, "observedAt": "2026-01-01T00:00:00Z", "crdName": spec.crdName,
	}
	raw, err := json.Marshal(source)
	require.NoError(t, err)
	metadata["resourceSource"] = string(raw)
	metadata["resourceRelations"] = map[string]any{"version": "v1", "rootUid": uid, "sources": []any{}, "rules": []any{}}
}

func pack01SeedSpecialTargets(t *testing.T, store *dbstore.Store, seed *pack01Seed, bindingID string) {
	t.Helper()
	svc0, svc1 := seed.services["p01-app-0"][0], seed.services["p01-app-0"][1]
	specs := []pack01TargetSpec{
		{kind: "Deployment", name: "dep-0", serviceID: svc0},
		// StatefulSet/DaemonSet/Job are linked imports so the scoped runtime
		// observer can verify each identity instead of treating them as
		// unmatched Deployment candidates.
		{kind: "StatefulSet", name: "sts-0", serviceID: svc0, imported: true},
		{kind: "DaemonSet", name: "ds-0", serviceID: svc0, imported: true},
		{kind: "Job", name: "job-0", serviceID: svc0, imported: true},
		{kind: "HelmRelease", name: "helm-0", serviceID: svc0, helm: true},
		{kind: "CustomResource", name: "cr-0", serviceID: svc0, crdName: "roots.example.soha.io"},
		{kind: "CustomResource", name: "cr-shared-0", serviceID: svc1, crdName: "shared.example.soha.io"},
	}
	for index, spec := range specs {
		spec.id = fmt.Sprintf("p01-tgt-0-dev-%d", index)
		spec.bindingID, spec.clusterID, spec.namespace = bindingID, "p01-cluster-dev", "app-0"
		pack01InsertTarget(t, store, spec)
		seed.specialTargetIDs[spec.kind+":"+spec.name] = spec.id
	}
}

func pack01SeedHistory(t *testing.T, store *dbstore.Store, seed *pack01Seed) {
	t.Helper()
	pack01SeedBundles(t, store, seed)
	pack01SeedTasks(t, store, seed)
	pack01SeedBuilds(t, store, seed)
	pack01SeedWorkflows(t, store, seed)
	pack01SeedDeploys(t, store, seed)
}

func pack01HistoryBinding(seed *pack01Seed, index int) (string, string, string, string) {
	appIndex, envKey := index%100, pack01EnvKeys[index%len(pack01EnvKeys)]
	appID := seed.appIDs[appIndex]
	return appID, seed.binding(appID, envKey), pack01ClusterForEnv(envKey), fmt.Sprintf("app-%d", appIndex)
}

func pack01SeedBundles(t *testing.T, store *dbstore.Store, seed *pack01Seed) {
	t.Helper()
	rows := make([][]any, 0, 400)
	for i := 0; i < 400; i++ {
		appID, bindingID, _, _ := pack01HistoryBinding(seed, i)
		rows = append(rows, []any{fmt.Sprintf("p01-bundle-%d", i), appID, bindingID, fmt.Sprintf("v1.%d", i), "build", "ready"})
	}
	pack01ExecRows(t, store, `INSERT INTO release_bundles (id, application_id, application_environment_id, version, source_type, status, metadata)
		VALUES (?, ?, ?, ?, ?, ?, '{}'::jsonb)`, rows)
}

func pack01SeedTasks(t *testing.T, store *dbstore.Store, seed *pack01Seed) {
	t.Helper()
	rows := make([][]any, 0, 400)
	for i := 0; i < 400; i++ {
		appID, bindingID, _, _ := pack01HistoryBinding(seed, i)
		rows = append(rows, []any{fmt.Sprintf("p01-task-%d", i), fmt.Sprintf("p01-bundle-%d", i), appID, bindingID, "succeeded"})
	}
	pack01ExecRows(t, store, `INSERT INTO execution_tasks (id, release_bundle_id, application_id, application_environment_id, task_kind, provider_kind, target_kind, status, payload, result)
		VALUES (?, ?, ?, ?, 'deploy', 'soha', 'k8s_workload', ?, '{}'::jsonb, '{}'::jsonb)`, rows)
}

func pack01SeedBuilds(t *testing.T, store *dbstore.Store, seed *pack01Seed) {
	t.Helper()
	rows := make([][]any, 0, 300)
	for i := 0; i < 300; i++ {
		appID, bindingID, _, _ := pack01HistoryBinding(seed, i)
		metadata, err := json.Marshal(map[string]any{"applicationEnvironmentId": bindingID})
		require.NoError(t, err)
		rows = append(rows, []any{fmt.Sprintf("p01-build-%d", i), appID, "gitlab", "succeeded", string(metadata)})
	}
	pack01ExecRows(t, store, `INSERT INTO build_records (id, project_id, source_system, status, metadata)
		VALUES (?, ?, ?, ?, ?::json)`, rows)
}

func pack01SeedWorkflows(t *testing.T, store *dbstore.Store, seed *pack01Seed) {
	t.Helper()
	rows := make([][]any, 0, 300)
	for i := 0; i < 300; i++ {
		appID, bindingID, clusterID, namespace := pack01HistoryBinding(seed, i)
		metadata, err := json.Marshal(map[string]any{"bindingId": bindingID})
		require.NoError(t, err)
		rows = append(rows, []any{fmt.Sprintf("p01-wf-%d", i), appID, clusterID, namespace, "completed", string(metadata)})
	}
	pack01ExecRows(t, store, `INSERT INTO workflow_runs (id, application_id, workflow_name, cluster_id, namespace, deployment_name, status, steps, metadata)
		VALUES (?, ?, 'deploy', ?, ?, 'dep', ?, '[]'::json, ?::json)`, rows)
}

func pack01SeedDeploys(t *testing.T, store *dbstore.Store, seed *pack01Seed) {
	t.Helper()
	rows := make([][]any, 0, 300)
	for i := 0; i < 300; i++ {
		appID, _, clusterID, namespace := pack01HistoryBinding(seed, i)
		rows = append(rows, []any{fmt.Sprintf("p01-deploy-%d", i), appID, clusterID, namespace, "deployed"})
	}
	pack01ExecRows(t, store, `INSERT INTO deploy_records (id, project_id, cluster_id, namespace, release_name, status, metadata, deployed_at)
		VALUES (?, ?, ?, ?, 'dep', ?, '{}'::json, NOW())`, rows)
}

func pack01ExecRows(t *testing.T, store *dbstore.Store, query string, rows [][]any) {
	t.Helper()
	for _, args := range rows {
		require.NoError(t, store.DB().Exec(query, args...).Error)
	}
}

func pack01AssertSeedCounts(t *testing.T, store *dbstore.Store) {
	t.Helper()
	checks := []struct {
		name  string
		query string
		want  int64
	}{
		{"applications", `SELECT COUNT(*) FROM applications WHERE id LIKE 'p01-%'`, 100},
		{"application_services", `SELECT COUNT(*) FROM application_services WHERE id LIKE 'p01-%'`, 500},
		{"delivery_environments", `SELECT COUNT(*) FROM delivery_environments WHERE id LIKE 'p01-%'`, 10},
		{"application_environments", `SELECT COUNT(*) FROM application_environments WHERE id LIKE 'p01-%'`, 1000},
		{"release_targets", `SELECT COUNT(*) FROM release_targets WHERE application_environment_id LIKE 'p01-%'`, 1006},
		{"release_bundles", `SELECT COUNT(*) FROM release_bundles WHERE id LIKE 'p01-%'`, 400},
		{"execution_tasks", `SELECT COUNT(*) FROM execution_tasks WHERE id LIKE 'p01-%'`, 400},
		{"build_records", `SELECT COUNT(*) FROM build_records WHERE id LIKE 'p01-%'`, 300},
		{"workflow_runs", `SELECT COUNT(*) FROM workflow_runs WHERE id LIKE 'p01-%'`, 300},
		{"deploy_records", `SELECT COUNT(*) FROM deploy_records WHERE id LIKE 'p01-%'`, 300},
	}
	for _, check := range checks {
		got := pack01Scalar(t, store, check.query)
		require.Equal(t, check.want, got, "seed count for %s", check.name)
		t.Logf("PACK01_SEED table=%s rows=%d", check.name, got)
	}
}

func pack01ClusterForEnv(envKey string) string {
	switch envKey {
	case "prod":
		return "p01-cluster-prod"
	case "staging":
		return "p01-cluster-staging"
	case "test":
		return "p01-cluster-test"
	default:
		return "p01-cluster-dev"
	}
}

const (
	pack01AppListQueryBudget = 4
	pack01BoardQueryBudget   = 12
	pack01ColdP95            = 500 * time.Millisecond
	pack01CombinedP95        = time.Second
	pack01HeavyP95           = time.Second
)

// pack01ExplainQueries runs ANALYZE/BUFFERS for the exact batch shapes used by
// the release board and service summaries.
func pack01ExplainQueries(t *testing.T, store *dbstore.Store, seed *pack01Seed) {
	t.Helper()
	ids := seed.appIDs
	queries := []struct {
		name  string
		query string
	}{
		{"service-summary", `EXPLAIN (ANALYZE, BUFFERS)
			SELECT application_id, service_kind, COUNT(*)
			FROM application_services WHERE application_id IN ?
			GROUP BY application_id, service_kind`},
		{"release-bundles", `EXPLAIN (ANALYZE, BUFFERS)
			SELECT id, application_id, created_at FROM (
				SELECT id, application_id, created_at,
				       ROW_NUMBER() OVER (PARTITION BY application_id, COALESCE(NULLIF(BTRIM(application_environment_id), ''), '__app__') ORDER BY created_at DESC, id DESC) AS rn_binding,
				       ROW_NUMBER() OVER (PARTITION BY application_id ORDER BY created_at DESC, id DESC) AS rn_app
				FROM release_bundles WHERE application_id IN ?
			) latest WHERE rn_binding = 1 OR rn_app = 1 ORDER BY application_id, created_at DESC, id DESC`},
		{"execution-tasks", `EXPLAIN (ANALYZE, BUFFERS)
			SELECT id, application_id, created_at FROM (
				SELECT id, application_id, created_at,
				       ROW_NUMBER() OVER (PARTITION BY application_id, COALESCE(NULLIF(BTRIM(application_environment_id), ''), '__app__') ORDER BY created_at DESC, id DESC) AS rn_binding,
				       ROW_NUMBER() OVER (PARTITION BY application_id ORDER BY created_at DESC, id DESC) AS rn_app
				FROM execution_tasks WHERE application_id IN ?
			) latest WHERE rn_binding = 1 OR rn_app = 1 ORDER BY application_id, created_at DESC, id DESC`},
		{"build-records", `EXPLAIN (ANALYZE, BUFFERS)
			SELECT id, project_id, created_at FROM (
				SELECT id, project_id, created_at,
				       ROW_NUMBER() OVER (PARTITION BY project_id, COALESCE(NULLIF(BTRIM(metadata->>'applicationEnvironmentId'), ''), '__app__') ORDER BY created_at DESC, id DESC) AS rn_binding,
				       ROW_NUMBER() OVER (PARTITION BY project_id ORDER BY created_at DESC, id DESC) AS rn_app
				FROM build_records WHERE project_id IN ?
			) latest WHERE rn_binding = 1 OR rn_app = 1 ORDER BY project_id, created_at DESC, id DESC`},
		{"workflow-runs", `EXPLAIN (ANALYZE, BUFFERS)
			SELECT id, application_id, created_at FROM (
				SELECT id, application_id, created_at,
				       ROW_NUMBER() OVER (PARTITION BY application_id, COALESCE(NULLIF(BTRIM(metadata->>'bindingId'), ''), COALESCE(cluster_id, '') || '/' || COALESCE(namespace, '') || '/' || COALESCE(deployment_name, '')) ORDER BY created_at DESC, id DESC) AS rn
				FROM workflow_runs WHERE scope = 'application' AND application_id IN ?
			) latest WHERE rn = 1 ORDER BY application_id, created_at DESC, id DESC`},
		{"deploy-records", `EXPLAIN (ANALYZE, BUFFERS)
			SELECT id, project_id, created_at FROM (
				SELECT id, project_id, created_at,
				       ROW_NUMBER() OVER (PARTITION BY project_id, cluster_id, namespace, release_name ORDER BY created_at DESC, id DESC) AS rn
				FROM deploy_records WHERE project_id IN ?
			) latest WHERE rn = 1 ORDER BY project_id, created_at DESC, id DESC`},
	}
	for _, item := range queries {
		pack01LogExplain(t, store, item.name, item.query, ids)
	}
}

func pack01LogExplain(t *testing.T, store *dbstore.Store, name, query string, ids []string) {
	t.Helper()
	rows, err := store.DB().Raw(query, ids).Rows()
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var line string
		require.NoError(t, rows.Scan(&line))
		t.Logf("PACK01_EXPLAIN query=%s plan=%s", name, line)
	}
	require.NoError(t, rows.Err())
}

// pack01HTTPResult captures one uncached request plus its database cost.
type pack01HTTPResult struct {
	body     []byte
	duration time.Duration
	queries  int64
	status   int
}

type pack01Summary struct {
	name       string
	p50        time.Duration
	p95        time.Duration
	rawBytes   int
	gzipBytes  int
	maxQueries int64
}

func pack01Measure(t *testing.T, client *http.Client, base, path, role string, counter *atomic.Int64, samples int) ([]pack01HTTPResult, pack01Summary) {
	t.Helper()
	results := make([]pack01HTTPResult, 0, samples)
	for i := 0; i < samples; i++ {
		results = append(results, pack01MeasureOnce(t, client, base+path, role, counter))
	}
	summary := pack01Summarize(path, results)
	_, gzipBody := pack01Fetch(t, client, base+path, role, "gzip")
	summary.gzipBytes = len(gzipBody)
	pack01LogMetric(t, summary, samples)
	return results, summary
}

func pack01MeasureOnce(t *testing.T, client *http.Client, url, role string, counter *atomic.Int64) pack01HTTPResult {
	t.Helper()
	if counter != nil {
		counter.Store(0)
	}
	start := time.Now()
	status, body := pack01Fetch(t, client, url, role, "")
	result := pack01HTTPResult{body: body, duration: time.Since(start), status: status}
	if counter != nil {
		result.queries = counter.Load()
	}
	return result
}

func pack01LogMetric(t *testing.T, summary pack01Summary, samples int) {
	t.Helper()
	t.Logf("BASELINE_METRIC path=%s samples=%d p50_ms=%.2f p95_ms=%.2f rawBytes=%d gzipBytes=%d sqlQueries=%d",
		summary.name, samples, pack01Millis(summary.p50), pack01Millis(summary.p95), summary.rawBytes, summary.gzipBytes, summary.maxQueries)
}

func pack01Summarize(name string, results []pack01HTTPResult) pack01Summary {
	summary := pack01Summary{name: name}
	durations := make([]time.Duration, 0, len(results))
	for _, result := range results {
		durations = append(durations, result.duration)
		summary.rawBytes = len(result.body)
		if result.queries > summary.maxQueries {
			summary.maxQueries = result.queries
		}
	}
	summary.p50 = pack01Percentile(durations, 0.50)
	summary.p95 = pack01Percentile(durations, 0.95)
	return summary
}

func pack01Percentile(values []time.Duration, percentile float64) time.Duration {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]time.Duration(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	index := int(math.Ceil(percentile*float64(len(sorted)))) - 1
	if index < 0 {
		index = 0
	}
	if index >= len(sorted) {
		index = len(sorted) - 1
	}
	return sorted[index]
}

func pack01Millis(value time.Duration) float64 {
	return float64(value.Microseconds()) / 1000.0
}

func pack01HTTPClient() *http.Client {
	return &http.Client{
		Timeout: 45 * time.Second,
		Transport: &http.Transport{
			DisableCompression:  true,
			MaxIdleConns:        pack01Concurrency * 4,
			MaxIdleConnsPerHost: pack01Concurrency * 2,
		},
	}
}

func pack01Fetch(t *testing.T, client *http.Client, url, role, acceptEncoding string) (int, []byte) {
	t.Helper()
	status, body, err := pack01Do(client, url, role, acceptEncoding)
	require.NoError(t, err)
	return status, body
}

func pack01Do(client *http.Client, url, role, acceptEncoding string) (int, []byte, error) {
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		return 0, nil, err
	}
	request.Header.Set("X-Baseline-Role", role)
	if acceptEncoding != "" {
		request.Header.Set("Accept-Encoding", acceptEncoding)
	}
	response, err := client.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return 0, nil, err
	}
	return response.StatusCode, body, nil
}

func pack01RequireStatus(t *testing.T, results []pack01HTTPResult, want int) {
	t.Helper()
	for index, result := range results {
		require.Equal(t, want, result.status, "sample %d", index)
	}
}

func pack01RequireP95AtMost(t *testing.T, summary pack01Summary, limit time.Duration) {
	t.Helper()
	require.LessOrEqual(t, summary.p95, limit, "%s p95 = %s", summary.name, summary.p95)
}

// pack01Targets is a deterministic K8s reader: prod denies, staging times out,
// and other environments return one healthy object per native workload kind.
type pack01Targets struct {
	k8sCalls *atomic.Int64
}

func (p *pack01Targets) guard(ctx context.Context, clusterID string) error {
	p.k8sCalls.Add(1)
	switch clusterID {
	case "p01-cluster-prod":
		return apperrors.ErrAccessDenied
	case "p01-cluster-staging":
		select {
		case <-time.After(40 * time.Millisecond):
			return context.DeadlineExceeded
		case <-ctx.Done():
			return ctx.Err()
		}
	default:
		return ctx.Err()
	}
}

func (p *pack01Targets) ListPods(context.Context, domainidentity.Principal, string, string) ([]domainresource.PodView, error) {
	return nil, nil
}

func (p *pack01Targets) ListDeployments(ctx context.Context, _ domainidentity.Principal, clusterID, namespace string) ([]domainresource.DeploymentView, error) {
	if err := p.guard(ctx, clusterID); err != nil {
		return nil, err
	}
	name := "dep-" + strings.TrimPrefix(namespace, "app-")
	return []domainresource.DeploymentView{pack01Deployment(name, namespace)}, nil
}

func (p *pack01Targets) GetDeploymentDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.DeploymentDetailView, error) {
	return domainresource.DeploymentDetailView{}, nil
}

func (p *pack01Targets) ListServices(context.Context, domainidentity.Principal, string, string) ([]domainresource.ServiceView, error) {
	return nil, nil
}

func (p *pack01Targets) ListIngresses(context.Context, domainidentity.Principal, string, string) ([]domainresource.IngressView, error) {
	return nil, nil
}

func (p *pack01Targets) GetHelmReleaseWorkloadSources(ctx context.Context, _ domainidentity.Principal, clusterID, namespace, release string) ([]domainresource.ResourceSourceSnapshot, error) {
	if err := p.guard(ctx, clusterID); err != nil {
		return nil, err
	}
	return []domainresource.ResourceSourceSnapshot{{
		Resource: domainresource.ResourceRef{ClusterID: clusterID, APIVersion: "apps/v1", Kind: "Deployment", Name: release, Namespace: namespace, UID: "uid-" + release},
		Replicas: &domainresource.SourceReplicaObservation{Desired: 2, Ready: 2, Updated: 2, Available: 2},
	}}, nil
}

func (p *pack01Targets) GetImportSource(ctx context.Context, _ domainidentity.Principal, clusterID, namespace, kind, name, crdName string) (domainresource.ResourceSourceSnapshot, error) {
	if err := p.guard(ctx, clusterID); err != nil {
		return domainresource.ResourceSourceSnapshot{}, err
	}
	return domainresource.ResourceSourceSnapshot{
		Resource:   domainresource.ResourceRef{ClusterID: clusterID, APIVersion: "example.soha.io/v1", Kind: kind, Name: name, Namespace: namespace, UID: "uid-" + name},
		SpecDigest: "digest-" + name, CRDName: crdName,
		Replicas: &domainresource.SourceReplicaObservation{Desired: 1, Ready: 1, Updated: 1, Available: 1},
	}, nil
}

func (p *pack01Targets) AuthorizeImportManagement(context.Context, domainidentity.Principal, string, string, string) error {
	return nil
}

func (p *pack01Targets) GetDeliveryWorkloadPods(ctx context.Context, _ domainidentity.Principal, source domainresource.ResourceSourceSnapshot, _ contractsresource.RelationConfig) ([]domainresource.PodView, error) {
	if err := p.guard(ctx, source.Resource.ClusterID); err != nil {
		return nil, err
	}
	if source.CRDName != "" && source.CRDName != "roots.example.soha.io" {
		return nil, domainresource.ErrDeliveryPodOwnershipUnverified
	}
	return []domainresource.PodView{pack01Pod(source)}, nil
}

func pack01Deployment(name, namespace string) domainresource.DeploymentView {
	return domainresource.DeploymentView{
		Name: name, Namespace: namespace, UID: "uid-" + name,
		DesiredReplicas: 2, ReadyReplicas: 2, UpdatedReplicas: 2, Available: 2,
	}
}

func pack01Pod(source domainresource.ResourceSourceSnapshot) domainresource.PodView {
	return domainresource.PodView{
		UID:  "pod-" + strings.ToLower(source.Resource.Kind) + "-" + source.Resource.Name,
		Name: "pod-" + source.Resource.Name, Namespace: source.Resource.Namespace,
		Phase: "Running", ReadyContainers: "1/1",
	}
}

func pack01RolePermissions() *appaccess.PermissionResolver {
	return appaccess.NewPermissionResolver(pack01RoleReader{})
}

type pack01RoleReader struct{}

func (pack01RoleReader) ListRolePermissions(context.Context) (map[string][]string, error) {
	admin := []string{
		appaccess.PermDeliveryApplicationsView, appaccess.PermDeliveryApplicationServicesView,
		appaccess.PermDeliveryApplicationEnvView, appaccess.PermDeliveryReleaseBoardView,
		appaccess.PermDeliveryReleaseBundlesView, appaccess.PermDeliveryExecutionTasksView,
		appaccess.PermDeliveryWorkflowsView, appaccess.PermDeliveryReleasesView,
		appaccess.PermPluginView, appaccess.PermSystemAnnouncementsView, appaccess.PermSystemMenusView,
	}
	viewer := make([]string, 0, len(admin)-1)
	for _, permission := range admin {
		if permission != appaccess.PermDeliveryApplicationServicesView {
			viewer = append(viewer, permission)
		}
	}
	return map[string][]string{"admin": admin, "viewer": viewer}, nil
}

// pack01AppReader adapts the application repository to the principal-free
// readers consumed by build, workflow, and release services.
type pack01AppReader struct {
	repo *repoapp.Repository
}

func (r pack01AppReader) Get(ctx context.Context, id string) (domainapp.App, error) {
	return r.repo.Get(ctx, id)
}

func (r pack01AppReader) GetRepository(ctx context.Context, id string) (domainapp.SourceRepository, error) {
	return r.repo.GetRepository(ctx, id)
}

func (r pack01AppReader) ListServices(ctx context.Context, id string) ([]domainapp.Service, error) {
	return r.repo.ListServices(ctx, id)
}

type pack01Identity struct{}

func (pack01Identity) ListProviders(context.Context) []domainidentity.Provider { return nil }
func (pack01Identity) LoginWithPassword(context.Context, string, string) (domainidentity.AuthResult, error) {
	return domainidentity.AuthResult{}, apperrors.ErrUnsupportedOperation
}
func (pack01Identity) RefreshSession(context.Context, string) (domainidentity.AuthResult, error) {
	return domainidentity.AuthResult{}, apperrors.ErrUnsupportedOperation
}
func (pack01Identity) Logout(context.Context, string, string) error {
	return apperrors.ErrUnsupportedOperation
}
func (pack01Identity) CurrentPrincipal(_ context.Context, userID string) (domainidentity.Principal, error) {
	return domainidentity.Principal{UserID: userID, UserName: userID, Roles: []string{userID}}, nil
}

type pack01Handlers struct {
	announcements *apiHandlers.AnnouncementHandler
	applications  *apiHandlers.ApplicationHandler
	auth          *apiHandlers.AuthHandler
	catalog       *apiHandlers.CatalogHandler
	delivery      *apiHandlers.DeliveryHandler
	menu          *apiHandlers.MenuHandler
	plugins       *apiHandlers.PluginHandler
	system        *apiHandlers.SystemHandler
}

func pack01BuildHandlers(t *testing.T, store *dbstore.Store, seed *pack01Seed, targets *pack01Targets) *pack01Handlers {
	t.Helper()
	permissions := pack01RolePermissions()
	repoApp := repoapp.New(store.DB())
	appService := appapp.New(repoApp, nil, nil, nil, nil)
	appService.SetPermissionResolver(permissions)
	catalogService := appcatalog.New(repocatalog.New(store.DB()), nil, nil, permissions, nil, nil)
	appReader := pack01AppReader{repo: repoApp}
	buildService := appbuild.New(repobuild.New(store.DB()), appReader, nil, nil, nil, nil, nil, nil)
	workflowService := appworkflow.New(repoworkflow.New(store.DB(), keyring.Ring{}), appReader, nil, permissions, nil, nil, nil, nil)
	releaseService := apprelease.New(reporelease.New(store.DB()), appReader, nil, nil, nil, nil, permissions, nil, nil, nil, nil, nil, nil)
	deliveryService := appdelivery.New(appService, catalogService, buildService, workflowService, releaseService,
		repodelivery.New(store.DB()), nil, targets, permissions)
	return &pack01Handlers{
		announcements: apiHandlers.NewAnnouncementHandler(appannouncement.New(repoannouncement.New(store.DB()), permissions, nil, nil)),
		applications:  apiHandlers.NewApplicationHandlerWithServices(appService, appService, appService),
		auth: apiHandlers.NewAuthHandlerWithServices(pack01Identity{}, nil, nil, nil, nil, nil, nil,
			config.AuthConfig{}),
		catalog:  apiHandlers.NewCatalogHandler(catalogService),
		delivery: apiHandlers.NewDeliveryHandlerWithServices(pack01DeliveryServices(deliveryService), keyring.Ring{}),
		menu:     apiHandlers.NewMenuHandler(appmenu.New(repomenu.New(store.DB()), permissions, nil, nil)),
		plugins:  apiHandlers.NewPluginHandler(appplugin.New(repoplugin.New(store.DB()), permissions, nil)),
		system:   apiHandlers.NewSystemHandler(store, nil),
	}
}

func pack01DeliveryServices(service *appdelivery.Service) apiHandlers.DeliveryServices {
	return apiHandlers.DeliveryServices{
		Applications: service, Pods: service, Releases: service,
		Executions: service, Runtime: service,
	}
}

func pack01StartServer(t *testing.T, store *dbstore.Store, seed *pack01Seed, targets *pack01Targets) *httptest.Server {
	t.Helper()
	handlers := pack01BuildHandlers(t, store, seed, targets)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(gin.Recovery(), pack01PrincipalMiddleware(), pack01GzipMiddleware())
	router.GET("/api/v1/healthz", handlers.system.Healthz)
	group := router.Group("/api/v1", apiMiddleware.RequireAuth())
	pack01RegisterWorkbench(group, handlers)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return server
}

func pack01PrincipalMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		role := strings.TrimSpace(c.GetHeader("X-Baseline-Role"))
		if role == "" {
			role = "admin"
		}
		c.Set("principal", domainidentity.Principal{UserID: role, UserName: role, Roles: []string{role}})
		c.Next()
	}
}

func pack01RegisterWorkbench(group *gin.RouterGroup, handlers *pack01Handlers) {
	group.GET("/auth/me", handlers.auth.Me)
	group.GET("/applications", handlers.applications.ListApplications)
	group.GET("/applications/:applicationID", handlers.applications.GetApplication)
	group.GET("/applications/:applicationID/services", handlers.applications.ListApplicationServices)
	group.GET("/applications/:applicationID/application-environments", handlers.delivery.ListApplicationEnvironmentNavigation)
	group.GET("/applications/:applicationID/runtime", handlers.delivery.GetApplicationRuntimeDetail)
	group.GET("/applications/:applicationID/application-environments/:applicationEnvironmentID/runtime-summary", handlers.delivery.GetApplicationEnvironmentRuntimeSummary)
	group.GET("/applications/:applicationID/application-environments/:applicationEnvironmentID/services/:serviceID/pods", handlers.delivery.GetApplicationServicePods)
	group.GET("/delivery/release-board", handlers.delivery.ListReleaseBoard)
	group.GET("/delivery/release-bundles", handlers.delivery.ListReleaseBundles)
	group.GET("/delivery/execution-tasks", handlers.delivery.ListExecutionTasks)
	group.GET("/delivery/environments", handlers.catalog.ListEnvironments)
	group.GET("/menus", handlers.menu.ListAll)
	group.GET("/announcements", handlers.announcements.List)
	group.GET("/plugins/installed", handlers.plugins.ListInstalled)
}

// pack01GzipWriter buffers successful JSON so the baseline can report both
// identity and compressed byte sizes without changing handler semantics.
type pack01GzipWriter struct {
	gin.ResponseWriter
	buffer bytes.Buffer
	status int
}

func (w *pack01GzipWriter) WriteHeader(code int) { w.status = code }

func (w *pack01GzipWriter) WriteHeaderNow() {
	if w.status == 0 {
		w.status = http.StatusOK
	}
}

func (w *pack01GzipWriter) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.buffer.Write(body)
}

func (w *pack01GzipWriter) WriteString(value string) (int, error) {
	return w.Write([]byte(value))
}

func (w *pack01GzipWriter) Status() int { return w.status }

func (w *pack01GzipWriter) Size() int { return w.buffer.Len() }

func (w *pack01GzipWriter) Written() bool { return w.status != 0 }

func (w *pack01GzipWriter) flush() {
	status := w.status
	if status == 0 {
		status = http.StatusOK
	}
	body := w.buffer.Bytes()
	if len(body) >= 1024 && w.Header().Get("Content-Encoding") == "" {
		if compressed, ok := pack01GzipBytes(body); ok {
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Add("Vary", "Accept-Encoding")
			body = compressed
		}
	}
	w.ResponseWriter.WriteHeader(status)
	_, _ = w.ResponseWriter.Write(body)
}

func pack01GzipBytes(body []byte) ([]byte, bool) {
	var encoded bytes.Buffer
	writer := gzip.NewWriter(&encoded)
	if _, err := writer.Write(body); err != nil {
		return nil, false
	}
	if err := writer.Close(); err != nil || encoded.Len() >= len(body) {
		return nil, false
	}
	return encoded.Bytes(), true
}

func pack01GzipMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !strings.Contains(c.Request.Header.Get("Accept-Encoding"), "gzip") {
			c.Next()
			return
		}
		writer := &pack01GzipWriter{ResponseWriter: c.Writer}
		c.Writer = writer
		c.Next()
		writer.flush()
	}
}

// pack01Baseline bundles the shared HTTP fixture so each check stays small.
type pack01Baseline struct {
	t       *testing.T
	client  *http.Client
	base    string
	counter *atomic.Int64
	seed    *pack01Seed
	targets *pack01Targets
}

func pack01RunLatencyBaseline(t *testing.T, store *dbstore.Store, counter *atomic.Int64, seed *pack01Seed) {
	t.Helper()
	targets := &pack01Targets{k8sCalls: &atomic.Int64{}}
	server := pack01StartServer(t, store, seed, targets)
	baseline := &pack01Baseline{t: t, client: pack01HTTPClient(), base: server.URL, counter: counter, seed: seed, targets: targets}
	baseline.checkColdReads()
	baseline.checkRuntimeSummaries()
	baseline.checkServicePods()
	baseline.checkHeavyReads()
	baseline.checkConcurrentLoad()
}

func (b *pack01Baseline) checkColdReads() {
	b.t.Helper()
	b.targets.k8sCalls.Store(0)
	paths := []string{
		"/api/v1/applications/p01-app-0",
		"/api/v1/applications/p01-app-0/services",
		"/api/v1/applications/p01-app-0/application-environments",
	}
	batches, combined := pack01MeasureSequence(b.t, b.client, b.base, "admin", b.counter, paths, pack01Samples)
	for index, path := range paths {
		pack01RequireStatus(b.t, batches[index], http.StatusOK)
		pack01RequireP95AtMost(b.t, pack01Summarize(path, batches[index]), pack01ColdP95)
	}
	require.Equal(b.t, int64(0), b.targets.k8sCalls.Load(), "cold reads must not call Kubernetes")
	pack01RequireP95AtMost(b.t, combined, pack01CombinedP95)
}

// pack01MeasureSequence records one cold three-read navigation per sample so the
// combined P95 measures a real entry sequence rather than pooled endpoints.
func pack01MeasureSequence(t *testing.T, client *http.Client, base, role string, counter *atomic.Int64, paths []string, samples int) ([][]pack01HTTPResult, pack01Summary) {
	t.Helper()
	batches := make([][]pack01HTTPResult, len(paths))
	for index := range batches {
		batches[index] = make([]pack01HTTPResult, 0, samples)
	}
	sequence := make([]time.Duration, 0, samples)
	for sample := 0; sample < samples; sample++ {
		start := time.Now()
		for index, path := range paths {
			batches[index] = append(batches[index], pack01MeasureOnce(t, client, base+path, role, counter))
		}
		sequence = append(sequence, time.Since(start))
	}
	combined := pack01Summary{
		name:     "cold-3-read",
		p50:      pack01Percentile(sequence, 0.50),
		p95:      pack01Percentile(sequence, 0.95),
		rawBytes: 0,
	}
	for index, path := range paths {
		summary := pack01Summarize(path, batches[index])
		_, gzipBody := pack01Fetch(t, client, base+path, role, "gzip")
		summary.gzipBytes = len(gzipBody)
		combined.rawBytes += summary.rawBytes
		combined.gzipBytes += summary.gzipBytes
		if summary.maxQueries > combined.maxQueries {
			combined.maxQueries = summary.maxQueries
		}
		pack01LogMetric(t, summary, samples)
	}
	pack01LogMetric(t, combined, samples)
	return batches, combined
}

func (b *pack01Baseline) checkRuntimeSummaries() {
	b.t.Helper()
	cases := []struct {
		envKey string
		want   string
	}{
		{"dev", "available"}, {"prod", "forbidden"}, {"staging", "timeout"},
	}
	for _, item := range cases {
		path := pack01RuntimeSummaryPath(b.seed, item.envKey)
		results, summary := pack01Measure(b.t, b.client, b.base, path, "admin", b.counter, pack01Samples)
		pack01RequireStatus(b.t, results, http.StatusOK)
		pack01RequireP95AtMost(b.t, summary, pack01HeavyP95)
		for _, result := range results {
			require.Equal(b.t, item.want, pack01ObservationStatus(b.t, result.body), "env %s", item.envKey)
		}
	}
}

func pack01RuntimeSummaryPath(seed *pack01Seed, envKey string) string {
	return fmt.Sprintf("/api/v1/applications/p01-app-0/application-environments/%s/runtime-summary", seed.binding("p01-app-0", envKey))
}

func pack01ObservationStatus(t *testing.T, body []byte) string {
	t.Helper()
	var payload struct {
		Data struct {
			ObservationStatus string `json:"observationStatus"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(body, &payload))
	return payload.Data.ObservationStatus
}

func (b *pack01Baseline) checkServicePods() {
	b.t.Helper()
	path := pack01PodsPath(b.seed, "dev", b.seed.services["p01-app-0"][0])
	results, summary := pack01Measure(b.t, b.client, b.base, path, "admin", b.counter, pack01Samples)
	pack01RequireStatus(b.t, results, http.StatusOK)
	pack01RequireP95AtMost(b.t, summary, pack01HeavyP95)
	pods := pack01DecodePods(b.t, results[len(results)-1].body)
	require.Equal(b.t, "available", pods.Status)
	require.ElementsMatch(b.t, []string{"pod-dep-0", "pod-sts-0", "pod-ds-0", "pod-job-0", "pod-helm-0", "pod-cr-0"}, pods.names())
	shared := pack01PodsPath(b.seed, "dev", b.seed.services["p01-app-0"][1])
	status, body := pack01Fetch(b.t, b.client, b.base+shared, "admin", "")
	require.Equal(b.t, http.StatusOK, status)
	payload := pack01DecodePods(b.t, body)
	require.Equal(b.t, "relation_only", payload.Status)
	require.Empty(b.t, payload.Items)
}

func pack01PodsPath(seed *pack01Seed, envKey, serviceID string) string {
	return fmt.Sprintf("/api/v1/applications/p01-app-0/application-environments/%s/services/%s/pods",
		seed.binding("p01-app-0", envKey), serviceID)
}

type pack01PodsView struct {
	Status string `json:"status"`
	Items  []struct {
		Pod struct {
			Name string `json:"name"`
		} `json:"pod"`
	} `json:"items"`
}

func (p pack01PodsView) names() []string {
	names := make([]string, 0, len(p.Items))
	for _, item := range p.Items {
		names = append(names, item.Pod.Name)
	}
	return names
}

func pack01DecodePods(t *testing.T, body []byte) pack01PodsView {
	t.Helper()
	var payload struct {
		Data pack01PodsView `json:"data"`
	}
	require.NoError(t, json.Unmarshal(body, &payload))
	return payload.Data
}

func (b *pack01Baseline) checkHeavyReads() {
	b.t.Helper()
	b.checkApplicationList()
	b.checkReleaseBoard()
	b.checkHistoryLists()
	b.checkRuntimeDetail()
}

func (b *pack01Baseline) checkApplicationList() {
	b.t.Helper()
	authorized, summary := pack01Measure(b.t, b.client, b.base, "/api/v1/applications?limit=100", "admin", b.counter, pack01Samples)
	pack01RequireStatus(b.t, authorized, http.StatusOK)
	pack01RequireP95AtMost(b.t, summary, pack01HeavyP95)
	require.LessOrEqual(b.t, summary.maxQueries, int64(pack01AppListQueryBudget), "application list query budget")
	rows := pack01ApplicationRows(b.t, authorized[len(authorized)-1].body)
	app := rows["p01-app-0"]
	require.NotNil(b.t, app.ServiceCount)
	require.Equal(b.t, 5, *app.ServiceCount)
	require.Equal(b.t, []string{"daemon", "helm", "job", "stateful", "stateless"}, app.ServiceKinds)
	viewer, _ := pack01Measure(b.t, b.client, b.base, "/api/v1/applications?limit=100", "viewer", b.counter, pack01Samples)
	pack01RequireStatus(b.t, viewer, http.StatusOK)
	viewerApp := pack01ApplicationRows(b.t, viewer[len(viewer)-1].body)["p01-app-0"]
	require.Nil(b.t, viewerApp.ServiceCount)
	require.Nil(b.t, viewerApp.ServiceKinds)
}

type pack01ApplicationRow struct {
	ID           string   `json:"id"`
	ServiceCount *int     `json:"serviceCount"`
	ServiceKinds []string `json:"serviceKinds"`
}

func pack01ApplicationRows(t *testing.T, body []byte) map[string]pack01ApplicationRow {
	t.Helper()
	var payload struct {
		Data []pack01ApplicationRow `json:"data"`
	}
	require.NoError(t, json.Unmarshal(body, &payload))
	rows := make(map[string]pack01ApplicationRow, len(payload.Data))
	for _, item := range payload.Data {
		rows[item.ID] = item
	}
	return rows
}

func (b *pack01Baseline) checkReleaseBoard() {
	b.t.Helper()
	results, summary := pack01Measure(b.t, b.client, b.base, "/api/v1/delivery/release-board", "admin", b.counter, pack01Samples)
	pack01RequireStatus(b.t, results, http.StatusOK)
	pack01RequireP95AtMost(b.t, summary, pack01HeavyP95)
	require.LessOrEqual(b.t, summary.maxQueries, int64(pack01BoardQueryBudget), "release board query budget")
	require.Len(b.t, pack01ReleaseBoardItems(b.t, results[len(results)-1].body), 1000)
}

func pack01ReleaseBoardItems(t *testing.T, body []byte) []domaindelivery.ReleaseBoardEntry {
	t.Helper()
	var payload struct {
		Items []domaindelivery.ReleaseBoardEntry `json:"items"`
	}
	require.NoError(t, json.Unmarshal(body, &payload))
	return payload.Items
}

func (b *pack01Baseline) checkHistoryLists() {
	b.t.Helper()
	for _, path := range []string{
		"/api/v1/delivery/release-bundles?limit=50&offset=0",
		"/api/v1/delivery/execution-tasks?limit=100&offset=0",
	} {
		results, summary := pack01Measure(b.t, b.client, b.base, path, "admin", b.counter, pack01Samples)
		pack01RequireStatus(b.t, results, http.StatusOK)
		pack01RequireP95AtMost(b.t, summary, pack01HeavyP95)
	}
}

func (b *pack01Baseline) checkRuntimeDetail() {
	b.t.Helper()
	path := "/api/v1/applications/p01-app-0/runtime"
	results, summary := pack01Measure(b.t, b.client, b.base, path, "admin", b.counter, pack01Samples)
	pack01RequireStatus(b.t, results, http.StatusOK)
	pack01RequireP95AtMost(b.t, summary, pack01HeavyP95)
	var payload struct {
		Data domaindelivery.ApplicationRuntimeDetail `json:"data"`
	}
	require.NoError(b.t, json.Unmarshal(results[len(results)-1].body, &payload))
	statuses := make(map[string]string, len(payload.Data.Environments))
	for _, environment := range payload.Data.Environments {
		statuses[environment.EnvironmentKey] = environment.Status
	}
	require.Equal(b.t, "unavailable", statuses["prod"])
	require.Equal(b.t, "available", statuses["dev"])
	require.Equal(b.t, "available", statuses["test"])
}

func (b *pack01Baseline) checkConcurrentLoad() {
	b.t.Helper()
	paths := []string{
		"/api/v1/applications?limit=100",
		"/api/v1/delivery/release-board",
		"/api/v1/delivery/release-bundles?limit=50&offset=0",
		"/api/v1/delivery/execution-tasks?limit=100&offset=0",
		"/api/v1/applications/p01-app-0/runtime",
	}
	errs := make(chan error, pack01Concurrency)
	var group sync.WaitGroup
	for index := 0; index < pack01Concurrency; index++ {
		path := paths[index%len(paths)]
		group.Add(1)
		go func() {
			defer group.Done()
			status, _, err := pack01Do(b.client, b.base+path, "admin", "")
			if err != nil {
				errs <- fmt.Errorf("%s: %w", path, err)
				return
			}
			if status != http.StatusOK {
				errs <- fmt.Errorf("%s: status %d", path, status)
			}
		}()
	}
	group.Wait()
	close(errs)
	for err := range errs {
		require.NoError(b.t, err)
	}
}

func pack01RunTask140Baseline(t *testing.T, store *dbstore.Store, seed *pack01Seed) {
	t.Helper()
	targets := &pack01Targets{k8sCalls: &atomic.Int64{}}
	server := pack01StartServer(t, store, seed, targets)
	client := pack01HTTPClient()
	paths := []string{
		"/api/v1/healthz", "/api/v1/auth/me", "/api/v1/applications",
		"/api/v1/delivery/release-board", "/api/v1/delivery/environments",
		"/api/v1/plugins/installed", "/api/v1/announcements", "/api/v1/menus",
	}
	for _, path := range paths {
		status, body := pack01Fetch(t, client, server.URL+path, "admin", "")
		require.Equal(t, http.StatusOK, status, "real backend %s", path)
		require.True(t, json.Valid(body), "real backend %s returned invalid JSON", path)
		t.Logf("TASK140_REAL_BACKEND_BASELINE path=%s status=%d bytes=%d", path, status, len(body))
	}
}
