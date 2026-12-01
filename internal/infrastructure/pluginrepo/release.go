package pluginrepo

import (
	"bytes"
	"context"
	"io"

	"github.com/opensoha/soha/internal/infrastructure/githubplugin"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

// Signed release document names shared by every supported source. The
// verification package looks these up by exact filename.
const (
	AssetManifest    = "plugin.manifest.json"
	AssetAttestation = "soha-plugin-attestation.json"
	AssetSignature   = "soha-plugin-attestation.sig"
	AssetPublisher   = "soha-plugin-publisher.pem"
)

// ErrAssetLengthMismatch means downloaded bytes disagree with published metadata.
var ErrAssetLengthMismatch = githubplugin.ErrAssetLengthMismatch

// ErrResponseTooLarge means a source response exceeded its byte limit.
var ErrResponseTooLarge = githubplugin.ErrResponseTooLarge

const unknownAssetSize int64 = -1

// Release is one published release handle. Its asset inventory is either fixed
// inline bytes, a name-to-size map, or a delegated GitHub release.
type Release struct {
	assets map[string]int64
	size   func(string) (int64, bool)
	copy   func(context.Context, string, int64, io.Writer) error
}

// AssetSize returns a published byte length when the source exposes one.
func (release Release) AssetSize(name string) (int64, bool) {
	if release.size != nil {
		return release.size(name)
	}
	size, ok := release.assets[name]
	if !ok || size == unknownAssetSize {
		return 0, false
	}
	return size, true
}

// HasAsset reports whether the release attaches an asset with this exact name.
func (release Release) HasAsset(name string) bool {
	if release.size != nil {
		_, ok := release.size(name)
		return ok
	}
	_, ok := release.assets[name]
	return ok
}

// Valid reports whether the release handle carries a usable inventory.
func (release Release) Valid() bool {
	return release.size != nil || release.assets != nil
}

func newRelease(assets map[string]int64, copyAsset func(context.Context, string, int64, io.Writer) error) Release {
	return Release{assets: assets, copy: copyAsset}
}

func newGitHubRelease(release githubplugin.Release, client *githubplugin.Client) Release {
	return Release{
		size: release.AssetSize,
		copy: func(ctx context.Context, name string, limit int64, destination io.Writer) error {
			return client.CopyReleaseAsset(ctx, release, name, limit, destination)
		},
	}
}

// ReleaseFromBytes builds a deterministic in-memory release for tests and
// source adapters that expose inline documents.
func ReleaseFromBytes(assets map[string][]byte) Release {
	inventory := make(map[string]int64, len(assets))
	for name, content := range assets {
		inventory[name] = int64(len(content))
	}
	return newRelease(inventory, func(_ context.Context, name string, limit int64, destination io.Writer) error {
		content, ok := assets[name]
		if !ok {
			return apperrors.ErrNotFound
		}
		if int64(len(content)) > limit {
			return ErrResponseTooLarge
		}
		_, err := io.Copy(destination, bytes.NewReader(content))
		return err
	})
}
