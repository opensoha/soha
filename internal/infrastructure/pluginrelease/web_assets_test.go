package pluginrelease

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/stretchr/testify/require"
)

func TestOpenWebAssetFromVerifiedPackage(t *testing.T) {
	web := siteArchive(t, []webTarEntry{
		{name: "index.html", data: "<html></html>"},
		{name: "sdk/index.js", data: "export {}"},
		{name: "styles.css", data: "body {}"},
		{name: "icons/logo.svg", data: "<svg/>"},
	})
	fixture := signedFixture(t, web, true)
	store := &Store{client: releaseBytes(fixture.assets), root: testPackageRoot(t)}
	pluginRoot := testPluginDirectory(t, store, fixture)
	verify := func() error {
		return store.VerifyLocal(t.Context(), fixture.source, fixture.manifest, fixture.fingerprint, fixture.digest)
	}
	require.NoError(t, store.publish(t.Context(), pluginRoot, fixture.manifest.Version, fixture.release, verify))
	require.NoError(t, verify())

	for _, tc := range []struct{ name, contentType, body string }{
		{"", "text/html; charset=utf-8", "<html></html>"},
		{"/", "text/html; charset=utf-8", "<html></html>"},
		{"sdk/index.js", "text/javascript; charset=utf-8", "export {}"},
		{"styles.css", "text/css; charset=utf-8", "body {}"},
		{"icons/logo.svg", "image/svg+xml", "<svg/>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader, contentType, size, err := store.OpenWebAsset(t.Context(), fixture.source, fixture.manifest, fixture.fingerprint, fixture.digest, tc.name)
			require.NoError(t, err)
			defer func() { require.NoError(t, reader.Close()) }()
			raw, err := io.ReadAll(reader)
			require.NoError(t, err)
			require.Equal(t, tc.contentType, contentType)
			require.Equal(t, tc.body, string(raw))
			require.EqualValues(t, len(raw), size)
		})
	}

	for _, name := range []string{"/index.html", "sdk/../index.html", "sdk//index.js", "sdk\\index.js", "./index.html", "sdk/"} {
		t.Run(name, func(t *testing.T) {
			_, _, _, err := store.OpenWebAsset(t.Context(), fixture.source, fixture.manifest, fixture.fingerprint, fixture.digest, name)
			require.ErrorIs(t, err, apperrors.ErrInvalidArgument)
		})
	}

	webRoot := filepath.Join(store.root, fixture.manifest.ID, fixture.manifest.Version, webDirectory)
	require.NoError(t, os.Symlink("index.html", filepath.Join(webRoot, "page.html")))
	require.NoError(t, os.Symlink("sdk", filepath.Join(webRoot, "redirect")))
	for _, name := range []string{"sdk", "page.html", "redirect/index.js", "missing.css"} {
		t.Run(name, func(t *testing.T) {
			_, _, _, err := store.OpenWebAsset(t.Context(), fixture.source, fixture.manifest, fixture.fingerprint, fixture.digest, name)
			require.ErrorIs(t, err, apperrors.ErrNotFound)
		})
	}
	require.Error(t, verify())
}

func TestOpenWebAssetCachesReleaseAndVerifiesRequestedFile(t *testing.T) {
	fixture := signedFixture(t, siteArchive(t, []webTarEntry{
		{name: "index.html", data: "<html></html>"},
		{name: "styles.css", data: "body {}"},
	}), true)
	store := &Store{client: releaseBytes(fixture.assets), root: testPackageRoot(t)}
	pluginRoot := testPluginDirectory(t, store, fixture)
	publish := func() {
		t.Helper()
		require.NoError(t, store.publish(t.Context(), pluginRoot, fixture.manifest.Version, fixture.release, func() error {
			return store.VerifyLocal(t.Context(), fixture.source, fixture.manifest, fixture.fingerprint, fixture.digest)
		}))
	}
	publish()
	versionDir := filepath.Join(store.root, fixture.manifest.ID, fixture.manifest.Version)
	read := func(name string) error {
		reader, _, _, err := store.OpenWebAsset(t.Context(), fixture.source, fixture.manifest, fixture.fingerprint, fixture.digest, name)
		if err != nil {
			return err
		}
		return reader.Close()
	}
	require.NoError(t, read("index.html"))

	overwrite := func(name string, content []byte) {
		t.Helper()
		path := filepath.Join(versionDir, name)
		require.NoError(t, os.Chmod(path, 0o600))
		require.NoError(t, os.WriteFile(path, content, 0o600))
		require.NoError(t, os.Chmod(path, 0o400))
	}
	overwrite("driver", []byte("corrupted backend"))
	overwrite("site.tar.gz", []byte("corrupted archive"))
	require.NoError(t, read("styles.css"))

	overwrite(filepath.Join(webDirectory, "styles.css"), []byte("bad! {}"))
	require.ErrorIs(t, read("styles.css"), errArtifact)
	require.NoError(t, read("index.html"))

	// A changed directory must go through cold verification even if the
	// database still points at the same plugin, version and signed release.
	require.NoError(t, os.Rename(versionDir, versionDir+"-previous"))
	publish()
	overwrite("driver", []byte("corrupted backend"))
	require.ErrorIs(t, read("index.html"), errArtifact)
	overwrite("driver", fixture.assets["driver"])
	require.NoError(t, read("index.html"))

	require.NoError(t, store.RemovePlugin(t.Context(), fixture.manifest.ID))
	_, cached := store.web.Load(fixture.manifest.ID)
	require.False(t, cached)
	require.ErrorIs(t, read("index.html"), errPackageRoot)
}
