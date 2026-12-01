package plugin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	"github.com/opensoha/soha/contracts/plugins/storagedriver"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainplugin "github.com/opensoha/soha/internal/domain/plugin"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/stretchr/testify/require"
)

type sandboxTestAssets struct {
	testExecutableStore
	verifyError error
	openError   error
	opened      []string
	verifyCalls atomic.Int32
	openHook    func(string)
}

func (assets *sandboxTestAssets) VerifyLocal(context.Context, domainplugin.PluginRepositoryPreviewSource, domainplugin.PluginManifest, string, string) error {
	assets.verifyCalls.Add(1)
	return assets.verifyError
}
func (assets *sandboxTestAssets) OpenWebAsset(_ context.Context, _ domainplugin.PluginRepositoryPreviewSource, manifest domainplugin.PluginManifest, _, _, path string) (io.ReadCloser, string, int64, error) {
	if assets.verifyError != nil {
		return nil, "", 0, assets.verifyError
	}
	if assets.openHook != nil {
		assets.openHook(path)
	} else {
		assets.opened = []string{manifest.ID, manifest.Version, path}
	}
	if assets.openError != nil {
		return nil, "", 0, assets.openError
	}
	return io.NopCloser(strings.NewReader("html")), "text/html; charset=utf-8", 4, nil
}

type sandboxTestConnections struct {
	testDriverReferences
	item   sohaapi.SystemIntegration
	tests  int
	driver storagedriver.Driver
}

func (connections *sandboxTestConnections) ResolveStorageDriver(_ context.Context, _ domainidentity.Principal, id string) (storagedriver.Driver, storagedriver.Binding, error) {
	return connections.driver, storagedriver.Binding{ID: id, Container: "sandbox", Prefix: "scope/"}, nil
}

type sandboxListDriver struct {
	storagedriver.Driver
	requests []storagedriver.ListPrefixRequest
	page     storagedriver.ListPrefixResult
}

func (driver *sandboxListDriver) ListPrefix(_ context.Context, request storagedriver.ListPrefixRequest) (storagedriver.ListPrefixResult, error) {
	driver.requests = append(driver.requests, request)
	return driver.page, nil
}

func (connections *sandboxTestConnections) Get(_ context.Context, _ domainidentity.Principal, id string) (sohaapi.SystemIntegration, error) {
	if connections.item.ID != id {
		return sohaapi.SystemIntegration{}, apperrors.ErrNotFound
	}
	return connections.item, nil
}

func (connections *sandboxTestConnections) Test(_ context.Context, _ domainidentity.Principal, _ string) (sohaapi.SystemIntegrationTestResult, error) {
	connections.tests++
	return sohaapi.SystemIntegrationTestResult{
		Status: sohaapi.SystemIntegrationTestStatusFailed, Message: "private-provider-output", LatencyMs: 24,
	}, nil
}

func sandboxServiceFixture(t *testing.T) (*Service, domainplugin.InstalledPlugin, domainidentity.Principal, *capturePluginAuditRecorder) {
	t.Helper()
	repo := newMemoryPluginRepo()
	item := domainplugin.InstalledPlugin{
		ID: "example.storage-demo", Version: "2.0.0", Status: statusEnabled, SignatureStatus: "verified",
		SourceInfo: &domainplugin.PluginSourceInfo{
			Kind: domainplugin.SourceKindGitHubRepo, PublisherKeyFingerprint: strings.Repeat("a", 64),
			ReleaseAttestationDigest: strings.Repeat("b", 64), RawManifestChecksum: "sha256:" + strings.Repeat("c", 64),
		},
	}
	require.NoError(t, json.Unmarshal(executableTestManifest(t, item.Version, true), &item.Manifest))
	item.Manifest.Components.Web = &sohaapi.PluginReleaseArtifact{}
	item.Manifest.Capabilities = &sohaapi.PluginCapabilityRequest{Slots: []sohaapi.PluginSlotKind{"storage.driver"}}
	repo.items[item.ID] = item
	audit := &capturePluginAuditRecorder{}
	svc := New(repo, appaccess.NewPermissionResolver(stubRolePermissions{
		"maintainer": {appaccess.PermPluginManage},
		"viewer":     {appaccess.PermPluginView},
		"migrated":   {appaccess.PermPluginConfigure, appaccess.PermPluginLifecycle, appaccess.PermPluginRemove, appaccess.PermPluginUpgrade},
		"partial":    {appaccess.PermPluginView, appaccess.PermPluginConfigure, appaccess.PermPluginLifecycle, appaccess.PermPluginUpgrade},
	}), audit)
	actor := domainidentity.Principal{UserID: "operator", Roles: []string{"maintainer", "viewer"}}
	return svc, item, actor, audit
}

func TestPluginSandboxAssetRequiresEnabledVerifiedWebRelease(t *testing.T) {
	service, item, actor, _ := sandboxServiceFixture(t)
	assets := &sandboxTestAssets{}
	service.SetExecutablePlugins(assets, &testExecutableRuntime{}, &testDriverReferences{}, nil)

	_, _, _, err := service.OpenSandboxAsset(t.Context(), domainidentity.Principal{UserID: "other"}, item.ID, "index.html")
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)
	assets.verifyError = apperrors.ErrConflict
	_, _, _, err = service.OpenSandboxAsset(t.Context(), actor, item.ID, "index.html")
	require.ErrorIs(t, err, apperrors.ErrConflict)
	require.Empty(t, assets.opened)

	assets.verifyError = nil
	reader, contentType, size, err := service.OpenSandboxAsset(t.Context(), actor, item.ID, "index.html")
	require.NoError(t, err)
	require.NoError(t, reader.Close())
	require.Equal(t, []string{item.ID, item.Version, "index.html"}, assets.opened)
	require.Equal(t, "text/html; charset=utf-8", contentType)
	require.EqualValues(t, 4, size)

	item.Status = statusDisabled
	repo, ok := service.repo.(*memoryPluginRepo)
	require.True(t, ok)
	repo.items[item.ID] = item
	_, _, _, err = service.OpenSandboxAsset(t.Context(), actor, item.ID, "index.html")
	require.ErrorIs(t, err, apperrors.ErrNotFound)
}

func TestPluginSandboxSessionRequiresViewPermissionAndVerifiedEntry(t *testing.T) {
	service, item, _, _ := sandboxServiceFixture(t)
	viewer := domainidentity.Principal{UserID: "viewer", Roles: []string{"viewer"}}
	_, err := service.CreateSandboxSession(t.Context(), viewer, item.ID)
	require.ErrorIs(t, err, apperrors.ErrServiceUnavailable)

	assets := &sandboxTestAssets{}
	service.SetExecutablePlugins(assets, &testExecutableRuntime{}, &testDriverReferences{}, nil)

	_, err = service.CreateSandboxSession(t.Context(), domainidentity.Principal{UserID: "other"}, item.ID)
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)
	require.Empty(t, assets.opened)

	assets.verifyError = apperrors.ErrConflict
	_, err = service.CreateSandboxSession(t.Context(), viewer, item.ID)
	require.ErrorIs(t, err, apperrors.ErrConflict)
	require.Empty(t, assets.opened)

	assets.verifyError, assets.openError = nil, apperrors.ErrNotFound
	_, err = service.CreateSandboxSession(t.Context(), viewer, item.ID)
	require.ErrorIs(t, err, apperrors.ErrNotFound)
	require.Equal(t, []string{item.ID, item.Version, "index.html"}, assets.opened)

	assets.openError = nil
	session, err := service.CreateSandboxSession(t.Context(), viewer, item.ID)
	require.NoError(t, err)
	require.Equal(t, item.ID, session.PluginID)
	require.Equal(t, item.Version, session.Version)
	require.WithinDuration(t, time.Now().Add(5*time.Minute), session.ExpiresAt, 2*time.Second)
	require.Regexp(t, `^/api/v1/plugins/example\.storage-demo/sandbox/sessions/[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+/assets/index\.html$`, session.EntryPath)
}

func TestPluginSandboxSessionRejectsInvalidAndStaleAssets(t *testing.T) {
	service, item, actor, _ := sandboxServiceFixture(t)
	assets := &sandboxTestAssets{}
	service.SetExecutablePlugins(assets, &testExecutableRuntime{}, &testDriverReferences{}, nil)
	session, err := service.CreateSandboxSession(t.Context(), actor, item.ID)
	require.NoError(t, err)
	token := strings.Split(session.EntryPath, "/")[7]
	reader, _, _, err := service.OpenSandboxSessionAsset(t.Context(), item.ID, token, "sdk/index.js")
	require.NoError(t, err)
	require.NoError(t, reader.Close())
	require.Equal(t, []string{item.ID, item.Version, "sdk/index.js"}, assets.opened)

	sign := func(purpose string, expiry time.Time) string {
		raw, err := json.Marshal(sandboxSessionClaims{
			Purpose: purpose, PluginID: item.ID, Version: item.Version,
			Checksum: item.SourceInfo.RawManifestChecksum, Expires: expiry.Unix(),
		})
		require.NoError(t, err)
		return base64.RawURLEncoding.EncodeToString(raw) + "." + base64.RawURLEncoding.EncodeToString(service.sandboxSessionMAC(raw))
	}
	assets.opened = nil
	for _, tc := range []struct{ name, pluginID, token string }{
		{"malformed", item.ID, "invalid"},
		{"tampered", item.ID, "A" + token[1:]},
		{"oversize", item.ID, strings.Repeat("x", 1024) + ".x"},
		{"different plugin", "example.other", token},
		{"different purpose", item.ID, sign(repositoryPreviewPurpose, session.ExpiresAt)},
		{"expired", item.ID, sign(sandboxSessionPurpose, time.Now().Add(-time.Second))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, _, err := service.OpenSandboxSessionAsset(t.Context(), tc.pluginID, tc.token, "index.html")
			require.ErrorIs(t, err, apperrors.ErrUnauthorized)
			require.Empty(t, assets.opened)
		})
	}

	assets.verifyError = apperrors.ErrServiceUnavailable
	_, _, _, err = service.OpenSandboxSessionAsset(t.Context(), item.ID, token, "sdk/index.js")
	require.ErrorIs(t, err, apperrors.ErrServiceUnavailable)
	assets.verifyError = nil

	repo, ok := service.repo.(*memoryPluginRepo)
	require.True(t, ok)
	for _, tc := range []struct {
		name   string
		update func(*domainplugin.InstalledPlugin)
	}{
		{"disabled", func(item *domainplugin.InstalledPlugin) { item.Status = statusDisabled }},
		{"upgraded", func(item *domainplugin.InstalledPlugin) { item.Version = "3.0.0" }},
		{"checksum changed", func(item *domainplugin.InstalledPlugin) {
			info := *item.SourceInfo
			info.RawManifestChecksum = "sha256:" + strings.Repeat("d", 64)
			item.SourceInfo = &info
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := item
			tc.update(&changed)
			repo.items[item.ID] = changed
			_, _, _, err := service.OpenSandboxSessionAsset(t.Context(), item.ID, token, "index.html")
			require.ErrorIs(t, err, apperrors.ErrConflict)
			require.Empty(t, assets.opened)
		})
	}
}

func TestPluginSandboxActionsRequireActiveVersionPermissionsAndDriverOwnership(t *testing.T) {
	service, item, actor, audit := sandboxServiceFixture(t)
	assets := &sandboxTestAssets{}
	connections := &sandboxTestConnections{
		testDriverReferences: testDriverReferences{count: 2},
		item: sohaapi.SystemIntegration{
			ID: "connection-1", Category: "storage", ProviderType: "other", Enabled: true, HealthStatus: "healthy",
		},
	}
	service.SetExecutablePlugins(assets, &testExecutableRuntime{active: item.Version}, connections, nil)
	req := sohaapi.PluginActionInvokeRequest{
		ActionID: "storage.testConnection", Version: item.Version, ConnectionID: connections.item.ID,
		Payload: map[string]any{"credential": "client-supplied-secret"},
	}

	for _, role := range []string{"viewer", "maintainer", "partial"} {
		_, err := service.InvokeAction(t.Context(), domainidentity.Principal{UserID: "other", Roles: []string{role}}, item.ID, req)
		require.ErrorIs(t, err, apperrors.ErrAccessDenied)
	}
	stale := req
	stale.Version = "1.0.0"
	_, err := service.InvokeAction(t.Context(), actor, item.ID, stale)
	var business *apperrors.BusinessError
	require.ErrorAs(t, err, &business)
	require.ErrorIs(t, err, apperrors.ErrConflict)
	require.Equal(t, "stale_version", business.Code())
	require.Zero(t, connections.tests)

	_, err = service.InvokeAction(t.Context(), actor, item.ID, req)
	require.ErrorIs(t, err, apperrors.ErrNotFound)
	require.Zero(t, connections.tests)

	connections.item.ProviderType = "storage-demo"
	assets.verifyError = apperrors.ErrConflict
	_, err = service.InvokeAction(t.Context(), actor, item.ID, req)
	require.ErrorIs(t, err, apperrors.ErrConflict)
	require.Zero(t, connections.tests)

	assets.verifyError = nil
	actor.Roles = []string{"migrated", "viewer"}
	result, err := service.InvokeAction(t.Context(), actor, item.ID, req)
	require.NoError(t, err)
	require.Equal(t, 1, connections.tests)
	require.Equal(t, item.Version, result.Result["activeVersion"])
	require.Equal(t, true, result.Result["runtimeReady"])
	require.Equal(t, []string{"storage.driver"}, result.Result["slots"])
	require.Equal(t, "storage-demo", result.Result["driverId"])
	require.Equal(t, 2, result.Result["referenceCount"])
	require.Equal(t, "failed", result.Result["status"])
	require.Equal(t, "unhealthy", result.Result["healthStatus"])
	require.Equal(t, req.ConnectionID, result.Result["connectionId"])
	require.Equal(t, "failed", audit.entries[len(audit.entries)-1].Result)

	raw, err := json.Marshal([]any{result, audit.entries})
	require.NoError(t, err)
	require.NotContains(t, string(raw), "private-provider-output")
	require.NotContains(t, string(raw), "client-supplied-secret")
}

func TestPluginSandboxAssetReadsDoNotWaitForExecutableMutation(t *testing.T) {
	service, item, actor, _ := sandboxServiceFixture(t)
	assets := &sandboxTestAssets{}
	service.SetExecutablePlugins(assets, &testExecutableRuntime{}, &testDriverReferences{}, nil)
	session, err := service.CreateSandboxSession(t.Context(), actor, item.ID)
	require.NoError(t, err)
	token := strings.Split(session.EntryPath, "/")[7]

	entered := make(chan string, 2)
	release := make(chan struct{})
	assets.openHook = func(path string) {
		entered <- path
		<-release
	}
	unlock := service.withExecutableMutation()
	var readers sync.WaitGroup
	defer func() {
		close(release)
		unlock()
		readers.Wait()
	}()
	for _, path := range []string{"styles.css", "sdk/index.js"} {
		readers.Go(func() {
			var reader io.ReadCloser
			var err error
			if path == "styles.css" {
				reader, _, _, err = service.OpenSandboxAsset(t.Context(), actor, item.ID, path)
			} else {
				reader, _, _, err = service.OpenSandboxSessionAsset(t.Context(), item.ID, token, path)
			}
			if err != nil {
				t.Error(err)
			} else if err := reader.Close(); err != nil {
				t.Error(err)
			}
		})
	}
	timeout := time.NewTimer(3 * time.Second)
	defer timeout.Stop()
	for range 2 {
		select {
		case <-entered:
		case <-timeout.C:
			t.Fatal("parallel asset opens waited for the executable mutation lock")
		}
	}
	require.Zero(t, assets.verifyCalls.Load())
}

func TestPluginSandboxReadOnlyActionPermissions(t *testing.T) {
	service, item, _, _ := sandboxServiceFixture(t)
	viewer := domainidentity.Principal{UserID: "viewer", Roles: []string{"viewer"}}
	driver := &sandboxListDriver{}
	connections := &sandboxTestConnections{
		item:   sohaapi.SystemIntegration{ID: "connection-1", Category: "storage", ProviderType: "storage-demo", Enabled: true},
		driver: driver,
	}
	service.SetExecutablePlugins(&sandboxTestAssets{}, &testExecutableRuntime{active: item.Version}, connections, nil)

	for _, tc := range []struct {
		action string
		err    error
	}{
		{"plugin.ping", nil},
		{"storage.diagnostics", nil},
		{"storage.listPrefix", nil},
		{"storage.testConnection", apperrors.ErrAccessDenied},
		{"storage.probe", apperrors.ErrAccessDenied},
	} {
		t.Run(tc.action, func(t *testing.T) {
			req := sohaapi.PluginActionInvokeRequest{ActionID: tc.action, Version: item.Version, ConnectionID: connections.item.ID}
			result, err := service.InvokeAction(t.Context(), viewer, item.ID, req)
			if tc.err == nil {
				require.NoError(t, err)
				require.Equal(t, tc.action, result.ActionID)
			} else {
				require.ErrorIs(t, err, tc.err)
			}
		})
	}
	require.Zero(t, connections.tests)
	require.Len(t, driver.requests, 1)

	item.Manifest.Permissions = &domainplugin.PluginPermissionRequest{Required: []string{appaccess.PermPluginConfigure}}
	repo, ok := service.repo.(*memoryPluginRepo)
	require.True(t, ok)
	repo.items[item.ID] = item
	for _, action := range []string{"plugin.ping", "storage.diagnostics", "storage.listPrefix", "storage.testConnection", "storage.probe"} {
		_, err := service.InvokeAction(t.Context(), viewer, item.ID, sohaapi.PluginActionInvokeRequest{ActionID: action, Version: item.Version})
		require.ErrorIs(t, err, apperrors.ErrAccessDenied, action)
	}
}

func TestPluginSandboxListPrefix(t *testing.T) {
	service, item, viewer, _ := sandboxServiceFixture(t)
	viewer.Roles = []string{"viewer"}
	for _, tc := range []struct {
		name, connectionID, provider string
		disabled                     bool
		payload                      map[string]any
		prefix                       string
		limit                        int
		nextCursor                   string
		err                          error
	}{
		{name: "defaults", connectionID: "conn", provider: "storage-demo", limit: 20},
		{name: "page with cursor", connectionID: "conn", provider: "storage-demo", payload: map[string]any{"prefix": "logs/2026/", "limit": float64(2)}, prefix: "logs/2026/", limit: 2, nextCursor: "cursor-1"},
		{name: "json number", connectionID: "conn", provider: "storage-demo", payload: map[string]any{"limit": json.Number("100")}, limit: 100},
		{name: "int", connectionID: "conn", provider: "storage-demo", payload: map[string]any{"limit": 1}, limit: 1},
		{name: "wrong driver", connectionID: "conn", provider: "other", err: apperrors.ErrNotFound},
		{name: "disabled connection", connectionID: "conn", provider: "storage-demo", disabled: true, err: apperrors.ErrServiceUnavailable},
		{name: "missing connection id", provider: "storage-demo", err: apperrors.ErrInvalidArgument},
		{name: "wrong id", connectionID: "different", provider: "storage-demo", err: apperrors.ErrNotFound},
		{name: "parent segment", connectionID: "conn", provider: "storage-demo", payload: map[string]any{"prefix": "logs/../other"}, err: apperrors.ErrInvalidArgument},
		{name: "control character", connectionID: "conn", provider: "storage-demo", payload: map[string]any{"prefix": "logs\n"}, err: apperrors.ErrInvalidArgument},
		{name: "overlong prefix", connectionID: "conn", provider: "storage-demo", payload: map[string]any{"prefix": strings.Repeat("é", 257)}, err: apperrors.ErrInvalidArgument},
		{name: "non-string prefix", connectionID: "conn", provider: "storage-demo", payload: map[string]any{"prefix": 22}, err: apperrors.ErrInvalidArgument},
		{name: "non-integer limit", connectionID: "conn", provider: "storage-demo", payload: map[string]any{"limit": 2.5}, err: apperrors.ErrInvalidArgument},
		{name: "limit below range", connectionID: "conn", provider: "storage-demo", payload: map[string]any{"limit": 0}, err: apperrors.ErrInvalidArgument},
		{name: "limit above range", connectionID: "conn", provider: "storage-demo", payload: map[string]any{"limit": 101}, err: apperrors.ErrInvalidArgument},
	} {
		t.Run(tc.name, func(t *testing.T) {
			driver := &sandboxListDriver{page: storagedriver.ListPrefixResult{Keys: []string{tc.prefix + "example"}, NextCursor: tc.nextCursor}}
			connections := &sandboxTestConnections{
				item:   sohaapi.SystemIntegration{ID: "conn", Enabled: !tc.disabled, Category: "storage", ProviderType: tc.provider},
				driver: driver,
			}
			service.SetExecutablePlugins(&sandboxTestAssets{}, &testExecutableRuntime{active: item.Version}, connections, nil)
			result, err := service.InvokeAction(t.Context(), viewer, item.ID, sohaapi.PluginActionInvokeRequest{
				ActionID: "storage.listPrefix", Version: item.Version, ConnectionID: tc.connectionID, Payload: tc.payload,
			})
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err)
				require.Empty(t, driver.requests)
				return
			}
			require.NoError(t, err)
			require.Equal(t, []storagedriver.ListPrefixRequest{{
				Binding: storagedriver.Binding{ID: "conn", Container: "sandbox", Prefix: "scope/"},
				Prefix:  tc.prefix, Limit: tc.limit,
			}}, driver.requests)
			require.Equal(t, 1, result.Result["count"])
			require.Equal(t, tc.nextCursor != "", result.Result["hasMore"])
			require.NotContains(t, result.Result, "keys")
			require.NotContains(t, result.Result, "nextCursor")
		})
	}
}
