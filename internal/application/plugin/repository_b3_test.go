package plugin

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainplugin "github.com/opensoha/soha/internal/domain/plugin"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/stretchr/testify/require"
)

const b3GiteaRepository = "https://gitea.corp/acme/demo"
const b3GitLabRepository = "https://gitlab.corp/acme/demo"
const b3DescriptorRepository = "https://plugins.corp/demo/soha-plugin-distribution.json"

func newB3Service(t *testing.T, upstream *fixtureRepository) (*Service, *memoryPluginRepo, domainidentity.Principal) {
	t.Helper()
	repo := newMemoryPluginRepo()
	permissions := appaccess.NewPermissionResolver(stubRolePermissions{
		"installer": {appaccess.PermPluginView, appaccess.PermPluginInstall, appaccess.PermPluginUpgrade, appaccess.PermPluginLifecycle},
	})
	service := NewWithOptions(repo, permissions, nil, WithRepositoryDistribution(upstream, bytes.Repeat([]byte{3}, 32)))
	return service, repo, domainidentity.Principal{UserID: "installer", Roles: []string{"installer"}}
}

func TestRepositoryPreviewPropagatesEverySourceKind(t *testing.T) {
	for _, tc := range []struct {
		name       string
		sourceType domainplugin.PluginRepositorySourceType
		kind       string
		source     string
	}{
		{"gitea", "gitea", string(domainplugin.SourceKindGiteaRepo), b3GiteaRepository},
		{"gitlab", "gitlab", string(domainplugin.SourceKindGitLabRepo), b3GitLabRepository},
		{"descriptor", "https-descriptor", string(domainplugin.SourceKindHTTPSDescriptor), b3DescriptorRepository},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := &fixtureRepository{
				source: tc.source, commit: strings.Repeat("a", 40), kind: tc.kind, manifest: distributionTestManifest(t),
			}
			service, repo, actor := newB3Service(t, upstream)
			preview, err := service.PreviewRepository(t.Context(), actor, domainplugin.PluginRepositoryPreviewRequest{
				RepositoryURL: tc.source, SourceType: tc.sourceType,
			})
			require.NoError(t, err)
			require.Equal(t, []string{string(tc.sourceType)}, upstream.sourceTypes)
			require.Equal(t, tc.kind, preview.SourceInfo.Kind)
			require.Equal(t, tc.source, preview.SourceInfo.CanonicalSource)
			require.Equal(t, upstream.commit, preview.SourceInfo.CommitSha)

			item, err := service.InstallRepository(t.Context(), actor, domainplugin.PluginRepositoryInstallRequest{PreviewToken: preview.PreviewToken})
			require.NoError(t, err)
			require.Equal(t, domainplugin.PluginSourceInfoKind(tc.kind), item.SourceInfo.Kind)
			require.Equal(t, tc.source, repo.items[item.ID].SourceInfo.CanonicalSource)
		})
	}
}

func TestRepositoryPreviewSourceUsesClaimsKind(t *testing.T) {
	for _, tc := range []struct {
		claimed string
		want    string
	}{
		{"", string(domainplugin.SourceKindGitHubRepo)},
		{string(domainplugin.SourceKindGitHubRepo), string(domainplugin.SourceKindGitHubRepo)},
		{string(domainplugin.SourceKindGiteaRepo), string(domainplugin.SourceKindGiteaRepo)},
		{string(domainplugin.SourceKindGitLabRepo), string(domainplugin.SourceKindGitLabRepo)},
		{string(domainplugin.SourceKindHTTPSDescriptor), string(domainplugin.SourceKindHTTPSDescriptor)},
	} {
		claims := repositoryPreviewClaims{SourceKind: tc.claimed, Repository: b3GiteaRepository}
		require.Equal(t, tc.want, claims.previewSource().Kind)
		require.Equal(t, domainplugin.PluginSourceInfoKind(tc.want), claims.sourceInfo("sha256:"+strings.Repeat("1", 64)).Kind)
	}
}

func TestRepositoryInstalledRecognizesEveryRepositorySource(t *testing.T) {
	for _, kind := range []domainplugin.PluginSourceInfoKind{
		domainplugin.SourceKindGitHubRepo, domainplugin.SourceKindGiteaRepo,
		domainplugin.SourceKindGitLabRepo, domainplugin.SourceKindHTTPSDescriptor,
	} {
		if !repositoryInstalled(domainplugin.InstalledPlugin{SourceInfo: &domainplugin.PluginSourceInfo{Kind: kind}}) {
			t.Fatalf("repositoryInstalled(%s) = false", kind)
		}
	}
	if !repositoryInstalled(domainplugin.InstalledPlugin{SourceInfo: &domainplugin.PluginSourceInfo{
		Kind: domainplugin.SourceKindMarketplace, RepositoryURL: b3GiteaRepository,
	}}) {
		t.Fatal("marketplace repository installation was not recognized")
	}
	if repositoryInstalled(domainplugin.InstalledPlugin{SourceInfo: &domainplugin.PluginSourceInfo{Kind: domainplugin.SourceKindMarketplace}}) {
		t.Fatal("marketplace plugin without a repository was treated as a repository installation")
	}
	if repositoryInstalled(domainplugin.InstalledPlugin{SourceInfo: &domainplugin.PluginSourceInfo{Kind: domainplugin.SourceKindDirectManifest}}) {
		t.Fatal("direct manifest installation was treated as a repository installation")
	}
}

func TestRepositoryCrossSourceInstallAndUpgradeConflict(t *testing.T) {
	raw := distributionTestManifest(t)
	manifest, err := decodeRepositoryManifest(raw)
	require.NoError(t, err)
	const pluginID = "example.distribution-smoke"
	now := time.Now().UTC()
	current := domainplugin.InstalledPlugin{
		ID: pluginID, Name: manifest.Name, Version: manifest.Version, Publisher: manifest.Publisher,
		Type: manifest.Type, Status: statusEnabled, Manifest: manifest,
		SourceInfo: &domainplugin.PluginSourceInfo{
			Kind: domainplugin.SourceKindGitHubRepo, CanonicalSource: "https://github.com/other/demo",
			CommitSha: strings.Repeat("b", 40), RawManifestChecksum: checksumBytes(raw),
		},
		InstalledAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Minute),
	}
	upstream := &fixtureRepository{
		source: b3GiteaRepository, commit: strings.Repeat("a", 40), kind: string(domainplugin.SourceKindGiteaRepo), manifest: raw,
	}
	service, repo, actor := newB3Service(t, upstream)
	repo.items[pluginID] = current

	preview, err := service.PreviewRepository(t.Context(), actor, domainplugin.PluginRepositoryPreviewRequest{
		RepositoryURL: b3GiteaRepository, SourceType: "gitea",
	})
	require.NoError(t, err)
	_, err = service.InstallRepository(t.Context(), actor, domainplugin.PluginRepositoryInstallRequest{PreviewToken: preview.PreviewToken})
	require.ErrorIs(t, err, apperrors.ErrConflict)
	require.Equal(t, domainplugin.SourceKindGitHubRepo, repo.items[pluginID].SourceInfo.Kind)
	require.Equal(t, "https://github.com/other/demo", repo.items[pluginID].SourceInfo.CanonicalSource)

	_, err = service.UpgradeRepository(t.Context(), actor, pluginID, domainplugin.PluginRepositoryUpgradeRequest{PreviewToken: preview.PreviewToken})
	require.ErrorIs(t, err, apperrors.ErrConflict)
	require.Equal(t, "0.1.0", repo.items[pluginID].Version)
}

func TestMarketplaceSlotAndBundleModeFiltering(t *testing.T) {
	storage := domainplugin.MarketplacePlugin{
		ID: "storage.plugin", BundleMode: domainplugin.PluginBundleMode("dynamic"),
		Slots:    []domainplugin.PluginSlotKind{"storage.driver"},
		Manifest: domainplugin.PluginManifest{ID: "storage.plugin", Type: "skill-pack"},
	}
	ai := domainplugin.MarketplacePlugin{
		ID: "ai.plugin",
		Manifest: domainplugin.PluginManifest{
			ID: "ai.plugin", Type: "skill-pack", BundleMode: "packaged",
			Capabilities: &domainplugin.PluginCapabilityRequest{Slots: []domainplugin.PluginSlotKind{"ai.auth-provider"}},
		},
	}
	if !matchesMarketplaceFilter(storage, domainplugin.MarketplaceFilter{Slot: "storage.driver", BundleMode: "dynamic"}) {
		t.Fatal("matching slot and bundle mode were filtered out")
	}
	if matchesMarketplaceFilter(storage, domainplugin.MarketplaceFilter{Slot: "ai.auth-provider"}) {
		t.Fatal("unrelated slot matched")
	}
	if matchesMarketplaceFilter(storage, domainplugin.MarketplaceFilter{BundleMode: "packaged"}) {
		t.Fatal("unrelated bundle mode matched")
	}
	if !matchesMarketplaceFilter(ai, domainplugin.MarketplaceFilter{Slot: "ai.auth-provider", BundleMode: "packaged"}) {
		t.Fatal("manifest-declared slot and bundle mode were filtered out")
	}
	normalized := normalizeMarketplaceItems("source", "https://marketplace.example/catalog.json", []domainplugin.MarketplacePlugin{ai})
	require.Len(t, normalized, 1)
	require.Equal(t, []domainplugin.PluginSlotKind{"ai.auth-provider"}, normalized[0].Slots)
	require.Equal(t, domainplugin.PluginBundleMode("packaged"), normalized[0].BundleMode)
}

func TestMarketplaceRepositoryRegistrationCarriesSlotMetadata(t *testing.T) {
	provider := &RemoteMarketplaceProvider{official: true, sourceID: "official", catalogURL: "https://marketplace.example/repositories.json"}
	raw := []byte(`{
		"schemaVersion":"marketplace.opensoha.io/repositories/v1",
		"sourceId":"official",
		"repositories":[{
			"id":"example.distribution-smoke","name":"Demo","publisher":"example","type":"skill-pack",
			"repositoryUrl":"https://gitea.corp/acme/demo","sourceType":"gitea",
			"slots":["storage.driver"],"bundleMode":"packaged","compatibility":{"soha":">=1.0.0"},
			"publisherKeys":["` + strings.Repeat("A", 43) + `="]
		}]
	}`)
	items, err := provider.decodeMarketplaceRepositories(raw)
	require.NoError(t, err)
	require.Len(t, items, 1)
	item := items[0]
	require.Equal(t, domainplugin.PluginRepositorySourceType("gitea"), item.SourceType)
	require.Equal(t, []domainplugin.PluginSlotKind{"storage.driver"}, item.Slots)
	require.Equal(t, domainplugin.PluginBundleMode("packaged"), item.BundleMode)
	require.NotNil(t, item.Compatibility)
	require.Equal(t, ">=1.0.0", item.Compatibility.Soha)
	require.Len(t, item.PublisherKeys, 1)
	require.True(t, item.SourceInfo.Official)
}

func TestRepositoryManifestRejectsInvalidSlotsAndBundleModes(t *testing.T) {
	for _, raw := range []string{
		`{"id":"demo","name":"Demo","version":"0.1.0","publisher":"example","type":"skill-pack","capabilities":{"slots":["unknown.slot"]}}`,
		`{"id":"demo","name":"Demo","version":"0.1.0","publisher":"example","type":"skill-pack","bundleMode":"sideways"}`,
		`{"id":"demo","name":"Demo","version":"0.1.0","publisher":"example","type":"skill-pack","bundleMode":"dynamic","runtime":{"mode":"manifest-only","bundleMode":"packaged"}}`,
		`{"id":"demo","name":"Demo","version":"0.1.0","publisher":"example","type":"skill-pack","components":{"desktop":{"bundleMode":"dynamic"}}}`,
	} {
		if _, err := decodeRepositoryManifest([]byte(raw)); !errors.Is(err, apperrors.ErrInvalidArgument) {
			t.Fatalf("decodeRepositoryManifest(%s) = %v", raw, err)
		}
	}
}
