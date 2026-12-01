package pluginrelease

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"mime"
	"os"
	"path"
	"reflect"
	"strings"
	"sync"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	domainplugin "github.com/opensoha/soha/internal/domain/plugin"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type webAssetDigest struct {
	size int64
	sum  [sha256.Size]byte
}

type webReleaseIdentity struct {
	source      domainplugin.PluginRepositoryPreviewSource
	version     string
	mode        string
	fingerprint string
	attestation string
}

type verifiedWebRelease struct {
	mu         sync.Mutex
	identity   webReleaseIdentity
	directory  fs.FileInfo
	components sohaapi.PluginPackageComponents
	assets     map[string]webAssetDigest
}

// OpenWebAsset validates the signed release on a cache miss. On each request it
// opens and verifies the requested file relative to the same version directory.
func (store *Store) OpenWebAsset(ctx context.Context, source domainplugin.PluginRepositoryPreviewSource,
	manifest domainplugin.PluginManifest, fingerprint, attestation, assetPath string,
) (io.ReadCloser, string, int64, error) {
	if assetPath == "" || assetPath == "/" {
		assetPath = "index.html"
	}
	if !validWebPath(assetPath) {
		return nil, "", 0, apperrors.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, "", 0, err
	}
	version, err := store.openWebAssetVersion(manifest.ID, manifest.Version)
	if err != nil {
		return nil, "", 0, errPackageRoot
	}
	defer func() { _ = version.Close() }()
	identity := webReleaseIdentity{source: source, version: manifest.Version, mode: runtimeMode(manifest), fingerprint: fingerprint, attestation: attestation}
	assets, err := store.verifiedWebAssets(ctx, version, manifest, identity)
	if err != nil {
		return nil, "", 0, err
	}
	expected, ok := assets[assetPath]
	if !ok {
		return nil, "", 0, apperrors.ErrNotFound
	}
	file, err := openWebAssetFile(version, assetPath)
	if err != nil {
		return nil, "", 0, err
	}
	digest, err := fileDigest(ctx, file, expected.size)
	if err != nil || !bytes.Equal(digest, expected.sum[:]) {
		_ = file.Close()
		if err != nil {
			return nil, "", 0, err
		}
		return nil, "", 0, errArtifact
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		_ = file.Close()
		return nil, "", 0, errPackageRoot
	}
	return file, webAssetContentType(assetPath), expected.size, nil
}

func (store *Store) openWebAssetVersion(pluginID, version string) (*os.Root, error) {
	root, err := openPackageRoot(store.root, false)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	pluginRoot, err := privateChild(root, pluginID, false)
	if err != nil {
		return nil, err
	}
	defer func() { _ = pluginRoot.Close() }()
	return privateChild(pluginRoot, version, false)
}

func (store *Store) verifiedWebAssets(ctx context.Context, version *os.Root, manifest domainplugin.PluginManifest,
	identity webReleaseIdentity,
) (map[string]webAssetDigest, error) {
	value, ok := store.web.Load(manifest.ID)
	if !ok {
		value, _ = store.web.LoadOrStore(manifest.ID, &verifiedWebRelease{})
	}
	cached, ok := value.(*verifiedWebRelease)
	if !ok {
		return nil, errors.New("invalid verified web release cache entry")
	}
	cached.mu.Lock()
	defer cached.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := version.Stat(".")
	if err != nil {
		return nil, errPackageRoot
	}
	if cached.identity == identity && os.SameFile(cached.directory, info) &&
		cached.directory.ModTime().Equal(info.ModTime()) && reflect.DeepEqual(&cached.components, manifest.Components) {
		return cached.assets, nil
	}
	assets := make(map[string]webAssetDigest)
	attestation, err := verifyLocalPackage(ctx, version, identity.source, manifest, identity.fingerprint, identity.attestation, assets)
	if err != nil {
		return nil, err
	}
	cached.identity, cached.directory = identity, info
	cached.components, cached.assets = attestation.Components, assets
	return assets, nil
}

func openWebAssetFile(version *os.Root, assetPath string) (*os.File, error) {
	segments := strings.Split(assetPath, "/")
	directories := append([]string{webDirectory}, segments[:len(segments)-1]...)
	directory := version
	for _, name := range directories {
		child, err := privateChild(directory, name, false)
		if err != nil {
			return nil, webAssetOpenError(err)
		}
		defer func() { _ = child.Close() }()
		directory = child
	}
	file, err := openPrivateFile(directory, segments[len(segments)-1])
	if err != nil {
		return nil, webAssetOpenError(err)
	}
	return file, nil
}

func webAssetOpenError(err error) error {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, errPackageRoot) {
		return apperrors.ErrNotFound
	}
	return errPackageRoot
}

func webAssetContentType(name string) string {
	extension := strings.ToLower(path.Ext(name))
	switch extension {
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json", ".map":
		return "application/json"
	case ".svg":
		return "image/svg+xml"
	case ".wasm":
		return "application/wasm"
	}
	if contentType := mime.TypeByExtension(extension); contentType != "" {
		return contentType
	}
	return "application/octet-stream"
}
