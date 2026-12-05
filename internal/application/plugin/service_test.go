package plugin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainplugin "github.com/opensoha/soha/internal/domain/plugin"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type stubRolePermissions map[string][]string

func (s stubRolePermissions) ListRolePermissions(context.Context) (map[string][]string, error) {
	return s, nil
}

func TestRollbackCompanionSwitchesVersionAndAudits(t *testing.T) {
	repo := newMemoryPluginRepo()
	pack := domainplugin.CompanionPackManifest{
		Renderer: "svg", EntryAsset: "orbit.svg",
		Assets: []sohaapi.CompanionAsset{{
			Path: "orbit.svg", Kind: "entry", ContentType: "image/svg+xml", SizeBytes: 32,
			Sha256: "sha256:" + strings.Repeat("1", 64),
		}},
	}
	repo.items["opensoha.orbit"] = domainplugin.InstalledPlugin{
		ID: "opensoha.orbit", Name: "Orbit", Version: "2.0.0", Publisher: "opensoha",
		Type: "companion-pack", Status: statusEnabled,
		Manifest: domainplugin.PluginManifest{
			ID: "opensoha.orbit", Name: "Orbit", Version: "2.0.0", Publisher: "opensoha",
			Type: "companion-pack", CompanionPack: &pack,
		},
	}
	lifecycle := &companionLifecycleStub{activeVersion: "2.0.0", pack: pack}
	audit := &capturePluginAuditRecorder{}
	service := NewWithOptions(repo, appaccess.NewPermissionResolver(stubRolePermissions{
		"operator": {appaccess.PermPluginLifecycle},
	}), audit, WithCompanionArtifacts(lifecycle))

	item, err := service.RollbackCompanion(context.Background(), domainidentity.Principal{
		UserID: "operator-1", Roles: []string{"operator"},
	}, "opensoha.orbit", "rollback-0001", domainplugin.CompanionRollbackRequest{Version: "1.0.0"})
	if err != nil {
		t.Fatalf("RollbackCompanion() error = %v", err)
	}
	if item.ActiveVersion != "1.0.0" || item.Version != "1.0.0" || lifecycle.activeVersion != "1.0.0" {
		t.Fatalf("rollback result = %#v, lifecycle version = %q", item, lifecycle.activeVersion)
	}
	if len(audit.entries) != 1 || audit.entries[0].Summary != "rolled back companion pack" {
		t.Fatalf("rollback audit = %#v", audit.entries)
	}
}

func TestRemoveCompanionRetiresArtifacts(t *testing.T) {
	repo := newMemoryPluginRepo()
	repo.items["opensoha.orbit"] = domainplugin.InstalledPlugin{
		ID: "opensoha.orbit", Name: "Orbit", Version: "1.0.0", Publisher: "opensoha",
		Type: "companion-pack", Status: statusEnabled,
	}
	retirementError := errors.New("retire artifacts")
	lifecycle := &companionLifecycleStub{removeError: retirementError}
	service := NewWithOptions(repo, appaccess.NewPermissionResolver(stubRolePermissions{
		"operator": {appaccess.PermPluginRemove},
	}), nil, WithCompanionArtifacts(lifecycle))

	principal := domainidentity.Principal{
		UserID: "operator-1", Roles: []string{"operator"},
	}
	err := service.Remove(t.Context(), principal, "opensoha.orbit")
	if !errors.Is(err, retirementError) {
		t.Fatalf("Remove() with failed retirement = %v", err)
	}
	if _, ok := repo.items["opensoha.orbit"]; !ok {
		t.Fatal("failed retirement removed the installation")
	}
	lifecycle.removeError = nil
	err = service.Remove(t.Context(), principal, "opensoha.orbit")
	if err != nil {
		t.Fatalf("Remove() error = %v", err)
	}
	if lifecycle.removed != "opensoha.orbit" {
		t.Fatalf("retired plugin = %q, want opensoha.orbit", lifecycle.removed)
	}
	if _, ok := repo.items["opensoha.orbit"]; ok {
		t.Fatal("removed companion remains installed")
	}
}

type memoryPluginRepo struct {
	items map[string]domainplugin.InstalledPlugin
}

type companionLifecycleStub struct {
	activeVersion string
	removed       string
	removeError   error
	pack          domainplugin.CompanionPackManifest
}

func (s *companionLifecycleStub) Install(context.Context, domainplugin.PluginManifest, domainplugin.PluginPackageDescriptor) (domainplugin.PluginArtifactRecord, error) {
	return domainplugin.PluginArtifactRecord{}, nil
}

func (s *companionLifecycleStub) Activate(_ context.Context, _ string, version string) (domainplugin.PluginArtifactRecord, error) {
	s.activeVersion = version
	return companionArtifactRecord(version, true), nil
}

func (s *companionLifecycleStub) Rollback(_ context.Context, _ string, version string) (domainplugin.PluginArtifactRecord, error) {
	s.activeVersion = version
	return companionArtifactRecord(version, true), nil
}

func (s *companionLifecycleStub) Remove(_ context.Context, pluginID string) error {
	if s.removeError != nil {
		return s.removeError
	}
	s.removed = pluginID
	return nil
}

func (s *companionLifecycleStub) OpenAsset(context.Context, string, string) (io.ReadCloser, string, string, error) {
	return nil, "", "", apperrors.ErrNotFound
}

func (s *companionLifecycleStub) Records(context.Context, string) ([]domainplugin.PluginArtifactRecord, error) {
	return []domainplugin.PluginArtifactRecord{companionArtifactRecord(s.activeVersion, true)}, nil
}

func (s *companionLifecycleStub) ActivePack(context.Context, string) (domainplugin.CompanionPackManifest, error) {
	return s.pack, nil
}

func companionArtifactRecord(version string, active bool) domainplugin.PluginArtifactRecord {
	return domainplugin.PluginArtifactRecord{
		Version: version, Sha256: "sha256:" + strings.Repeat("1", 64), SizeBytes: 32,
		ChecksumStatus: "verified", SignatureStatus: "verified", ProvenanceStatus: "verified", Active: active,
	}
}

func newMemoryPluginRepo() *memoryPluginRepo {
	return &memoryPluginRepo{items: map[string]domainplugin.InstalledPlugin{}}
}

func (r *memoryPluginRepo) ListInstalled(context.Context) ([]domainplugin.InstalledPlugin, error) {
	items := make([]domainplugin.InstalledPlugin, 0, len(r.items))
	for _, item := range r.items {
		items = append(items, item)
	}
	return items, nil
}

func (r *memoryPluginRepo) GetInstalled(_ context.Context, pluginID string) (domainplugin.InstalledPlugin, error) {
	item, ok := r.items[pluginID]
	if !ok {
		return domainplugin.InstalledPlugin{}, apperrors.ErrNotFound
	}
	return item, nil
}

func (r *memoryPluginRepo) CreateInstalled(ctx context.Context, item domainplugin.InstalledPlugin, onCreate func(context.Context) error) (domainplugin.InstalledPlugin, bool, error) {
	if existing, found := r.items[item.ID]; found {
		return existing, false, nil
	}
	if onCreate != nil {
		if err := onCreate(ctx); err != nil {
			return domainplugin.InstalledPlugin{}, false, err
		}
	}
	stored, err := r.UpsertInstalled(ctx, item)
	return stored, err == nil, err
}

func (r *memoryPluginRepo) UpsertInstalled(_ context.Context, item domainplugin.InstalledPlugin) (domainplugin.InstalledPlugin, error) {
	if item.InstalledAt.IsZero() {
		item.InstalledAt = time.Now().UTC()
	}
	r.items[item.ID] = item
	return item, nil
}

func (r *memoryPluginRepo) UpdateInstalled(ctx context.Context, expected, item domainplugin.InstalledPlugin, beforeUpdate func(context.Context, *domainplugin.InstalledPlugin) error) (domainplugin.InstalledPlugin, error) {
	current, err := r.GetInstalled(ctx, expected.ID)
	if err != nil || !current.InstalledAt.Equal(expected.InstalledAt) || !current.UpdatedAt.Equal(expected.UpdatedAt) {
		return domainplugin.InstalledPlugin{}, apperrors.ErrConflict
	}
	if beforeUpdate != nil {
		if err := beforeUpdate(ctx, &item); err != nil {
			return domainplugin.InstalledPlugin{}, err
		}
	}
	return r.UpsertInstalled(ctx, item)
}

func (r *memoryPluginRepo) RemoveInstalled(ctx context.Context, pluginID string, retire func(context.Context, domainplugin.InstalledPlugin) error) (domainplugin.InstalledPlugin, error) {
	item, err := r.GetInstalled(ctx, pluginID)
	if err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	if err := retire(ctx, item); err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	delete(r.items, pluginID)
	return item, nil
}

func boolPtr(value bool) *bool {
	return &value
}

func containsString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

type capturePluginAuditRecorder struct {
	entries []domainaudit.Entry
}

type fixtureMarketplaceProvider struct {
	items map[string]domainplugin.MarketplacePlugin
}

func newFixtureMarketplaceProvider() *fixtureMarketplaceProvider {
	k8sManifest := domainplugin.PluginManifest{
		ID: "opensoha.k8s-sre-pack", Name: "K8s SRE Pack", Version: "0.1.0",
		Publisher: "opensoha", Type: "skill-pack",
		Permissions: &domainplugin.PluginPermissionRequest{
			Required: []string{appaccess.PermAIGatewayView, appaccess.PermAIGatewayInvoke},
		},
		Runtime:   &domainplugin.PluginRuntimeSpec{Mode: "manifest-only"},
		Integrity: &domainplugin.PluginIntegrity{Status: "catalog"},
	}
	feishuManifest := domainplugin.PluginManifest{
		ID: "opensoha.feishu", Name: "Feishu Connector", Version: "0.1.0",
		Publisher: "opensoha", Type: "connector",
		Assets: &domainplugin.PluginAssetSnapshot{
			Connectors: []string{"connectors/feishu/connector.manifest.json"},
		},
		Capabilities: &domainplugin.PluginCapabilityRequest{Tools: []string{"feishu.message.send_text"}},
		Permissions: &domainplugin.PluginPermissionRequest{
			Required: []string{appaccess.PermAIGatewayView, appaccess.PermAIGatewayInvoke},
		},
		Runtime:   &domainplugin.PluginRuntimeSpec{Mode: "external-http"},
		Integrity: &domainplugin.PluginIntegrity{Status: "catalog"},
	}
	return &fixtureMarketplaceProvider{items: map[string]domainplugin.MarketplacePlugin{
		k8sManifest.ID: {
			ID: k8sManifest.ID, Name: k8sManifest.Name, Version: k8sManifest.Version,
			Publisher: k8sManifest.Publisher, Type: k8sManifest.Type,
			Source: "marketplace:opensoha/k8s-sre-pack", SourceID: "fixture", Manifest: k8sManifest,
		},
		feishuManifest.ID: {
			ID: feishuManifest.ID, Name: feishuManifest.Name, Version: feishuManifest.Version,
			Publisher: feishuManifest.Publisher, Type: feishuManifest.Type,
			Source: "marketplace:opensoha/feishu", SourceID: "fixture", Manifest: feishuManifest,
		},
	}}
}

func (p *fixtureMarketplaceProvider) List(_ context.Context, _ domainplugin.MarketplaceFilter) ([]domainplugin.MarketplacePlugin, error) {
	items := make([]domainplugin.MarketplacePlugin, 0, len(p.items))
	for _, item := range p.items {
		items = append(items, item)
	}
	return items, nil
}

func (p *fixtureMarketplaceProvider) Get(_ context.Context, ref domainplugin.PluginVersionRef) (domainplugin.MarketplacePlugin, error) {
	item, ok := p.items[ref.PluginID]
	if !ok {
		return domainplugin.MarketplacePlugin{}, apperrors.ErrNotFound
	}
	return item, nil
}

func (p *fixtureMarketplaceProvider) FetchManifest(ctx context.Context, ref domainplugin.PluginVersionRef) (ResolvedManifest, error) {
	item, err := p.Get(ctx, ref)
	if err != nil {
		return ResolvedManifest{}, err
	}
	return ResolvedManifest{
		Plugin: item, Manifest: item.Manifest, Integrity: item.Manifest.Integrity,
		ChecksumStatus: "not_provided", SignatureStatus: "catalog",
		Source: item.Source, SourceID: item.SourceID,
	}, nil
}

func (r *capturePluginAuditRecorder) Record(_ context.Context, entry domainaudit.Entry) error {
	r.entries = append(r.entries, entry)
	return nil
}

func TestInstallRequiresPluginInstallPermission(t *testing.T) {
	service := New(newMemoryPluginRepo(), appaccess.NewPermissionResolver(stubRolePermissions{
		"viewer": {appaccess.PermPluginView},
	}), nil)

	_, err := service.Install(context.Background(), domainidentity.Principal{Roles: []string{"viewer"}}, domainplugin.PluginInstallRequest{
		PluginID: "opensoha.k8s-sre-pack",
	})
	if !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("Install error = %v, want access denied", err)
	}
}

func TestNewServiceDoesNotExposeEmbeddedMarketplacePlugins(t *testing.T) {
	service := New(newMemoryPluginRepo(), appaccess.NewPermissionResolver(stubRolePermissions{
		"viewer": {appaccess.PermPluginView},
	}), nil)

	items, err := service.ListMarketplace(
		context.Background(),
		domainidentity.Principal{Roles: []string{"viewer"}},
		domainplugin.MarketplaceFilter{},
	)
	if err != nil {
		t.Fatalf("ListMarketplace returned error: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("embedded marketplace plugins = %#v, want none", items)
	}
}

func TestInstallStoresManifestSnapshotWithoutGrantingPermissions(t *testing.T) {
	repo := newMemoryPluginRepo()
	service := NewWithOptions(repo, appaccess.NewPermissionResolver(stubRolePermissions{
		"installer": {appaccess.PermPluginView, appaccess.PermPluginInstall},
	}), nil, WithMarketplaceProvider(newFixtureMarketplaceProvider()))

	item, err := service.Install(context.Background(), domainidentity.Principal{UserID: "admin", Roles: []string{"installer"}}, domainplugin.PluginInstallRequest{
		PluginID: "opensoha.k8s-sre-pack",
		Enable:   true,
	})
	if err != nil {
		t.Fatalf("Install returned error: %v", err)
	}
	if item.Status != statusEnabled {
		t.Fatalf("status = %q, want enabled", item.Status)
	}
	if item.RequestedPermissions == nil || len(item.RequestedPermissions.Required) == 0 {
		t.Fatalf("requested permissions were not snapshotted: %#v", item.RequestedPermissions)
	}
	if item.Metadata["permissionModel"] != "requested-only" {
		t.Fatalf("permission model metadata = %#v", item.Metadata)
	}
	if item.ConfiguredSecretRefs == nil {
		t.Fatalf("configured secret refs should be initialized")
	}
}

func TestInstallConnectorMarketplaceManifestRecordsSnapshotAndAudit(t *testing.T) {
	repo := newMemoryPluginRepo()
	audit := &capturePluginAuditRecorder{}
	service := NewWithOptions(repo, appaccess.NewPermissionResolver(stubRolePermissions{
		"installer": {appaccess.PermPluginView, appaccess.PermPluginInstall},
	}), audit, WithMarketplaceProvider(newFixtureMarketplaceProvider()))

	item, err := service.Install(context.Background(), domainidentity.Principal{
		UserID:   "admin",
		UserName: "Admin",
		Roles:    []string{"installer"},
	}, domainplugin.PluginInstallRequest{
		PluginID: "opensoha.feishu",
		Enable:   true,
	})
	expectPlugin(t, err == nil, "Install returned error: %v", err)
	expectPlugin(t, item.ID == "opensoha.feishu", "plugin id = %q", item.ID)
	expectPlugin(t, item.Type == "connector", "plugin type = %q", item.Type)
	expectPlugin(t, item.Status == statusEnabled, "plugin status = %q", item.Status)
	expectPlugin(t, item.Source == "marketplace:opensoha/feishu", "source = %q", item.Source)
	expectPlugin(t, item.SignatureStatus == "catalog", "signature status = %q", item.SignatureStatus)
	expectPlugin(t, item.ChecksumStatus == "not_provided", "checksum status = %q", item.ChecksumStatus)
	expectPlugin(t, item.Manifest.Assets != nil, "connector assets are missing")
	expectPlugin(t, len(item.Manifest.Assets.Connectors) == 1, "connector assets = %#v", item.Manifest.Assets)
	expectPlugin(t, item.Manifest.Assets.Connectors[0] == "connectors/feishu/connector.manifest.json", "connector asset = %#v", item.Manifest.Assets)
	expectPlugin(t, item.Manifest.Capabilities != nil, "connector capabilities are missing")
	expectPlugin(t, len(item.Manifest.Capabilities.Tools) == 1, "connector tools = %#v", item.Manifest.Capabilities)
	expectPlugin(t, item.Manifest.Capabilities.Tools[0] == "feishu.message.send_text", "connector tools = %#v", item.Manifest.Capabilities)
	expectPlugin(t, item.RequestedPermissions != nil, "requested permissions were not snapshotted")
	expectPlugin(t, containsString(item.RequestedPermissions.Required, appaccess.PermAIGatewayView), "view permission missing: %#v", item.RequestedPermissions.Required)
	expectPlugin(t, containsString(item.RequestedPermissions.Required, appaccess.PermAIGatewayInvoke), "invoke permission missing: %#v", item.RequestedPermissions.Required)
	expectPlugin(t, item.Metadata["permissionModel"] == "requested-only", "permission model metadata = %#v", item.Metadata)
	expectPlugin(t, item.Metadata["manifestChecksum"] != "", "manifest checksum metadata missing: %#v", item.Metadata)
	expectPlugin(t, len(audit.entries) == 1, "audit entries = %d, want 1", len(audit.entries))
	entry := audit.entries[0]
	expectPlugin(t, entry.Action == "plugin.install", "audit action = %q", entry.Action)
	expectPlugin(t, entry.Result == "success", "audit result = %q", entry.Result)
	expectPlugin(t, entry.Metadata["pluginId"] == "opensoha.feishu", "audit plugin id missing: %#v", entry.Metadata)
	expectPlugin(t, entry.Metadata["pluginType"] == "connector", "audit plugin type missing: %#v", entry.Metadata)
	expectPlugin(t, entry.Metadata["checksumStatus"] == "not_provided", "audit checksum status missing: %#v", entry.Metadata)
	expectPlugin(t, entry.Metadata["signatureStatus"] == "catalog", "audit signature status missing: %#v", entry.Metadata)
	snapshot, ok := entry.Metadata["manifestSnapshot"].(domainplugin.PluginManifest)
	if !ok {
		t.Fatalf("audit manifest snapshot has unexpected type: %#v", entry.Metadata["manifestSnapshot"])
	}
	expectPlugin(t, snapshot.ID == "opensoha.feishu", "snapshot id = %q", snapshot.ID)
	expectPlugin(t, snapshot.Type == "connector", "snapshot type = %q", snapshot.Type)
	expectPlugin(t, snapshot.Assets != nil, "snapshot assets missing")
	expectPlugin(t, snapshot.Capabilities != nil, "snapshot capabilities missing")
	expectPlugin(t, snapshot.Assets.Connectors[0] == "connectors/feishu/connector.manifest.json", "snapshot connector drifted: %#v", snapshot)
	expectPlugin(t, snapshot.Capabilities.Tools[0] == "feishu.message.send_text", "snapshot tool drifted: %#v", snapshot)
}

func expectPlugin(t *testing.T, condition bool, format string, args ...any) {
	t.Helper()
	if !condition {
		t.Fatalf(format, args...)
	}
}

func TestInstallRemoteMarketplaceManifestVerifiesChecksumAndRegistersExtensions(t *testing.T) {
	manifestRaw := []byte(`{
  "id":"opensoha.remote-skill","name":"Remote Skill","version":"0.2.0","publisher":"community","type":"skill-pack",
  "integrity":{"verified":true,"signature":"sig:unverified"},"runtime":{"mode":"manifest-only"},
  "extensionPoints":{"ai":{"skillPacks":[{"id":"remote-skill","label":"Remote Skill","permissionKeys":["ai.gateway.view"]}]}}
}`)
	manifestChecksum := checksumBytes(manifestRaw)
	commit := strings.Repeat("a", 40)
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index.json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{
				"schemaVersion":"marketplace.opensoha.io/v1",
				"generatedAt":"2026-06-28T00:00:00Z",
				"sourceId":"opensoha-official",
				"sourceUrl":"https://example.com/catalog.json",
				"plugins":[{
					"id":"opensoha.remote-skill",
					"name":"Remote Skill",
					"version":"0.2.0",
					"publisher":"community",
					"type":"skill-pack",
					"source":"marketplace:community/remote-skill",
					"sourceId":"opensoha-official",
					"verified":true,
					"publisherInfo":{"id":"community","name":"Community","verified":true,"verificationLevel":"official"},
					"riskLevel":"read",
					"latestVersion":"0.2.0",
					"manifest":{"id":"opensoha.remote-skill","name":"Remote Skill","version":"0.2.0","publisher":"community","type":"skill-pack"},
					"versions":[{"version":"0.2.0","manifestUrl":%q,"checksum":%q,"signature":"sig:test","metadata":{"commitSha":%q}}]
				}]
				}`, server.URL+"/plugin.manifest.json", manifestChecksum, commit)
		case "/plugin.manifest.json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(manifestRaw)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	remoteProvider, err := NewRemoteMarketplaceProvider(MarketplaceSource{ID: "community", URL: server.URL + "/index.json"}, server.Client())
	if err != nil {
		t.Fatalf("NewRemoteMarketplaceProvider returned error: %v", err)
	}
	service := NewWithOptions(
		newMemoryPluginRepo(),
		appaccess.NewPermissionResolver(stubRolePermissions{
			"installer": {appaccess.PermPluginView, appaccess.PermPluginInstall, appaccess.PermPlatformExtensionsView},
		}),
		nil,
		WithMarketplaceProvider(NewCompositeMarketplaceProvider(remoteProvider)),
	)

	listed, err := service.ListMarketplace(t.Context(), domainidentity.Principal{Roles: []string{"installer"}}, domainplugin.MarketplaceFilter{})
	if err != nil || len(listed) != 1 {
		t.Fatalf("ListMarketplace = %#v, %v", listed, err)
	}
	if listed[0].SourceID != "community" || listed[0].SourceURL != server.URL+"/index.json" || listed[0].Verified ||
		listed[0].PublisherInfo == nil || listed[0].PublisherInfo.Verified || listed[0].PublisherInfo.VerificationLevel != "community" {
		t.Fatalf("catalog-supplied trust claims survived source normalization: %#v", listed[0])
	}
	item, err := service.Install(context.Background(), domainidentity.Principal{Roles: []string{"installer"}}, domainplugin.PluginInstallRequest{
		PluginID:         "opensoha.remote-skill",
		SourceID:         "community",
		MarketplaceURL:   server.URL + "/index.json",
		Version:          "0.2.0",
		ExpectedChecksum: manifestChecksum,
		Enable:           true,
	})
	if err != nil {
		t.Fatalf("Install returned error: %v", err)
	}
	if item.Status != statusEnabled || item.ChecksumStatus != "verified" || item.SignatureStatus != "declared" {
		t.Fatalf("unexpected remote install state: status=%q checksum=%q signature=%q", item.Status, item.ChecksumStatus, item.SignatureStatus)
	}
	if item.Manifest.Integrity == nil || item.Manifest.Integrity.Verified || item.Metadata["manifestChecksum"] != manifestChecksum {
		t.Fatalf("install must preserve the raw digest without trusting a signature claim: %#v", item)
	}
	if item.Metadata["sourceId"] != "community" || item.Metadata["marketplaceUrl"] != server.URL+"/index.json" {
		t.Fatalf("source metadata not recorded: %#v", item.Metadata)
	}
	if item.SourceInfo == nil || item.SourceInfo.CommitSha != "" {
		t.Fatalf("community release metadata was used as official provenance: %#v", item.SourceInfo)
	}
	official, err := NewRemoteMarketplaceProvider(MarketplaceSource{ID: "opensoha-official", URL: server.URL + "/index.json", Official: true}, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	release, err := official.FetchManifest(t.Context(), domainplugin.PluginVersionRef{PluginID: "opensoha.remote-skill"})
	if err != nil || release.SourceInfo.CommitSha != commit || release.SourceInfo.RawManifestChecksum != manifestChecksum {
		t.Fatalf("official commit metadata or checksum missing: %#v, %v", release.SourceInfo, err)
	}
	extensions, err := service.ListExtensions(context.Background(), domainidentity.Principal{Roles: []string{"installer"}}, "ai")
	if err != nil {
		t.Fatalf("ListExtensions returned error: %v", err)
	}
	if len(extensions) != 1 || extensions[0].Point != "ai.skillPacks" || extensions[0].PluginID != "opensoha.remote-skill" {
		t.Fatalf("remote extension not registered: %#v", extensions)
	}
}

func TestUnconfiguredMarketplaceRejectsClientSuppliedURLs(t *testing.T) {
	service := New(newMemoryPluginRepo(), appaccess.NewPermissionResolver(stubRolePermissions{
		"viewer": {appaccess.PermPluginView},
	}), nil)
	tests := []struct {
		name string
		url  string
	}{
		{name: "loopback ipv4", url: "http://127.0.0.1/marketplace/index.json"},
		{name: "loopback hostname", url: "http://localhost/marketplace/index.json"},
		{name: "metadata service", url: "http://169.254.169.254/latest/meta-data"},
		{name: "private network", url: "https://10.0.0.10/marketplace/index.json"},
		{name: "carrier grade nat", url: "http://100.64.0.10/marketplace/index.json"},
		{name: "documentation network", url: "https://192.0.2.10/marketplace/index.json"},
		{name: "ipv6 unique local", url: "https://[fc00::1]/marketplace/index.json"},
		{name: "unregistered public catalog", url: "https://example.com/marketplace/index.json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := service.ListMarketplace(context.Background(), domainidentity.Principal{Roles: []string{"viewer"}}, domainplugin.MarketplaceFilter{
				MarketplaceURL: tt.url,
			})
			if !errors.Is(err, apperrors.ErrInvalidArgument) {
				t.Fatalf("ListMarketplace error = %v, want invalid argument", err)
			}
		})
	}
}

func TestRequiredSecretsKeepPluginPendingUntilConfigured(t *testing.T) {
	repo := newMemoryPluginRepo()
	service := New(repo, appaccess.NewPermissionResolver(stubRolePermissions{
		"installer": {appaccess.PermPluginInstall, appaccess.PermPluginView},
		"manager": {
			appaccess.PermPluginConfigure,
			appaccess.PermPluginLifecycle,
			appaccess.PermPluginUpgrade,
			appaccess.PermPluginRemove,
			appaccess.PermPluginConfigureSecrets,
			appaccess.PermPlatformExtensionsView,
		},
	}), nil)
	manifest := domainplugin.PluginManifest{
		ID:        "opensoha.secured-skill",
		Name:      "Secured Skill",
		Version:   "0.1.0",
		Publisher: "community",
		Type:      "skill-pack",
		Runtime:   &domainplugin.PluginRuntimeSpec{Mode: "manifest-only"},
		Secrets: &struct {
			Required []sohaapi.PluginSecretRequirement `json:"required,omitempty"`
		}{
			Required: []sohaapi.PluginSecretRequirement{
				{Name: "apiToken", Required: true},
			},
		},
		ExtensionPoints: &domainplugin.PluginExtensionPoints{
			AI: &sohaapi.PluginAIExtensions{
				SkillPacks: []sohaapi.PluginExtensionContribution{
					{ID: "secured-skill", Label: "Secured Skill"},
				},
			},
		},
	}

	item, err := service.Install(context.Background(), domainidentity.Principal{Roles: []string{"installer"}}, domainplugin.PluginInstallRequest{
		Manifest: &manifest,
		Enable:   true,
	})
	if err != nil {
		t.Fatalf("Install returned error: %v", err)
	}
	if item.Status != statusPendingConfig {
		t.Fatalf("status = %q, want pending_config", item.Status)
	}
	extensions, err := service.ListExtensions(context.Background(), domainidentity.Principal{Roles: []string{"manager"}}, "ai")
	if err != nil {
		t.Fatalf("ListExtensions returned error: %v", err)
	}
	if len(extensions) != 0 {
		t.Fatalf("pending plugin should not register extensions: %#v", extensions)
	}

	item, err = service.Configure(context.Background(), domainidentity.Principal{Roles: []string{"manager"}}, manifest.ID, domainplugin.PluginConfigRequest{
		Enabled:    boolPtr(true),
		SecretRefs: map[string]string{"apiToken": "secret://plugins/secured-skill/api-token"},
	})
	if err != nil {
		t.Fatalf("Configure returned error: %v", err)
	}
	if item.Status != statusEnabled {
		t.Fatalf("status = %q, want enabled", item.Status)
	}
	extensions, err = service.ListExtensions(context.Background(), domainidentity.Principal{Roles: []string{"manager"}}, "ai")
	if err != nil {
		t.Fatalf("ListExtensions returned error: %v", err)
	}
	if len(extensions) != 1 || extensions[0].ID != "secured-skill" {
		t.Fatalf("configured plugin extension not registered: %#v", extensions)
	}
}

func TestObservabilityProviderManifestValidationAndRegistration(t *testing.T) {
	manifest := domainplugin.PluginManifest{
		ID: "community.logs", Name: "Community Logs", Version: "0.1.0", Publisher: "community", Type: "observability-provider",
		Runtime: &domainplugin.PluginRuntimeSpec{Mode: "external-http", Endpoint: "https://logs.example", ActionPath: "/v1/actions/{action}"},
		ExtensionPoints: &domainplugin.PluginExtensionPoints{Observability: &sohaapi.PluginObservabilityExtensions{Providers: []sohaapi.PluginObservabilityProvider{{
			ProviderKey: "community-logs", DisplayName: "Community Logs", ProtocolVersion: "v1",
			Signals: []sohaapi.PluginObservabilityProviderSignals{sohaapi.Logs}, Capabilities: []string{"logs.query"},
			ActionRefs: map[string]string{"logs.query": "logs.query"},
		}}}},
	}
	if err := validateManifest(manifest); err != nil {
		t.Fatalf("validateManifest() error = %v", err)
	}
	records := extensionRecordsFromManifest(domainplugin.InstalledPlugin{ID: manifest.ID, Name: manifest.Name, Version: manifest.Version, Manifest: manifest, Status: statusEnabled}, true)
	if len(records) != 1 || records[0].Point != "observability.providers" || records[0].ID != "community-logs" {
		t.Fatalf("observability records = %#v", records)
	}

	manifest.ExtensionPoints.Observability.Providers[0].ActionRefs = nil
	if err := validateManifest(manifest); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("validateManifest() error = %v, want invalid argument", err)
	}
	manifest.ExtensionPoints.Observability.Providers[0].ActionRefs = map[string]string{"logs.query": "logs.query"}
	manifest.ExtensionPoints.Observability.Providers[0].Signals = []sohaapi.PluginObservabilityProviderSignals{sohaapi.Metrics}
	if err := validateManifest(manifest); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("validateManifest() signal error = %v, want invalid argument", err)
	}
}

func TestConfigureSecretRefsRequiresDedicatedPermission(t *testing.T) {
	repo := newMemoryPluginRepo()
	now := time.Now().UTC()
	repo.items["opensoha.k8s-sre-pack"] = domainplugin.InstalledPlugin{
		ID:             "opensoha.k8s-sre-pack",
		Name:           "K8s SRE Pack",
		Version:        "0.1.0",
		Publisher:      "opensoha",
		Type:           "skill-pack",
		Status:         statusDisabled,
		Source:         "test",
		Manifest:       domainplugin.PluginManifest{ID: "opensoha.k8s-sre-pack", Name: "K8s SRE Pack", Version: "0.1.0", Publisher: "opensoha", Type: "skill-pack"},
		ChecksumStatus: "not_provided",
		InstalledBy:    "admin",
		InstalledAt:    now,
		UpdatedAt:      now,
	}
	service := New(repo, appaccess.NewPermissionResolver(stubRolePermissions{
		"manager": {
			appaccess.PermPluginConfigure,
			appaccess.PermPluginLifecycle,
			appaccess.PermPluginUpgrade,
			appaccess.PermPluginRemove,
		},
	}), nil)

	_, err := service.Configure(context.Background(), domainidentity.Principal{Roles: []string{"manager"}}, "opensoha.k8s-sre-pack", domainplugin.PluginConfigRequest{
		SecretRefs: map[string]string{"kubeconfig": "secret://k8s/default"},
	})
	if !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("Configure error = %v, want access denied", err)
	}
}

func TestConfigureExplicitEnabledFalseDisablesPlugin(t *testing.T) {
	repo := newMemoryPluginRepo()
	now := time.Now().UTC()
	repo.items["opensoha.k8s-sre-pack"] = domainplugin.InstalledPlugin{
		ID:             "opensoha.k8s-sre-pack",
		Name:           "K8s SRE Pack",
		Version:        "0.1.0",
		Publisher:      "opensoha",
		Type:           "skill-pack",
		Status:         statusEnabled,
		Source:         "test",
		Manifest:       domainplugin.PluginManifest{ID: "opensoha.k8s-sre-pack", Name: "K8s SRE Pack", Version: "0.1.0", Publisher: "opensoha", Type: "skill-pack"},
		ChecksumStatus: "not_provided",
		InstalledBy:    "admin",
		InstalledAt:    now,
		UpdatedAt:      now,
		EnabledAt:      &now,
	}
	service := New(repo, appaccess.NewPermissionResolver(stubRolePermissions{
		"manager": {
			appaccess.PermPluginConfigure,
			appaccess.PermPluginLifecycle,
			appaccess.PermPluginUpgrade,
			appaccess.PermPluginRemove,
		},
	}), nil)

	item, err := service.Configure(context.Background(), domainidentity.Principal{Roles: []string{"manager"}}, "opensoha.k8s-sre-pack", domainplugin.PluginConfigRequest{
		Enabled: boolPtr(false),
	})
	if err != nil {
		t.Fatalf("Configure returned error: %v", err)
	}
	if item.Status != statusDisabled {
		t.Fatalf("status = %q, want disabled", item.Status)
	}
	if item.DisabledAt == nil {
		t.Fatalf("disabledAt should be set")
	}
	if item.EnabledAt != nil {
		t.Fatalf("enabledAt should be cleared")
	}
}

func TestReconfigureMarketplacePublishesOnlyValidProvider(t *testing.T) {
	first := newFixtureMarketplaceProvider()
	second := newFixtureMarketplaceProvider()
	service := NewWithOptions(nil, nil, nil, WithMarketplaceProvider(first))

	if err := service.ReconfigureMarketplace(nil); err == nil {
		t.Fatal("nil marketplace provider should be rejected")
	}
	provider, err := service.providerFor("")
	if err != nil || provider != first {
		t.Fatalf("failed reconfiguration replaced active provider: %T, %v", provider, err)
	}
	if err := service.ReconfigureMarketplace(second); err != nil {
		t.Fatalf("ReconfigureMarketplace returned error: %v", err)
	}
	provider, err = service.providerFor("")
	if err != nil || provider != second {
		t.Fatalf("new provider was not atomically published: %T, %v", provider, err)
	}
}
