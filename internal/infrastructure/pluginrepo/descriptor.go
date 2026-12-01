package pluginrepo

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"

	domainplugin "github.com/opensoha/soha/internal/domain/plugin"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	distributionSchemaVersion = "soha.plugin-distribution/v1"
	maxDescriptorBytes        = 256 << 10
)

var assetNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

type descriptorSource struct {
	builder *httpBuilder
}

func newDescriptorSource(builder *httpBuilder) *descriptorSource {
	return &descriptorSource{builder: builder}
}

type distributionDescriptor struct {
	SchemaVersion      string              `json:"schemaVersion"`
	PluginID           string              `json:"pluginId"`
	Version            string              `json:"version"`
	CommitSha          string              `json:"commitSha"`
	ManifestURL        string              `json:"manifestUrl"`
	ManifestSha256     string              `json:"manifestSha256"`
	AttestationURL     string              `json:"attestationUrl,omitempty"`
	SignatureURL       string              `json:"signatureUrl,omitempty"`
	PublisherPublicKey string              `json:"publisherPublicKey,omitempty"`
	Assets             []distributionAsset `json:"assets,omitempty"`
}

type distributionAsset struct {
	Name       string `json:"name"`
	URL        string `json:"url"`
	Sha256     string `json:"sha256,omitempty"`
	ByteLength int64  `json:"byteLength,omitempty"`
}

func (source *descriptorSource) resolve(ctx context.Context, raw, explicitRef string) (string, string, string, error) {
	location, err := canonicalDescriptorURL(raw)
	if err != nil {
		return "", "", "", err
	}
	descriptor, err := source.fetch(ctx, location)
	if err != nil {
		return "", "", "", err
	}
	if explicitRef != "" && explicitRef != descriptor.CommitSha {
		return "", "", "", fmt.Errorf("%w: the distribution descriptor pins a different commit", apperrors.ErrInvalidArgument)
	}
	return location, descriptor.CommitSha, descriptor.CommitSha, nil
}

func (source *descriptorSource) fetchManifest(ctx context.Context, canonicalSource, commitSHA string) ([]byte, error) {
	location, err := canonicalDescriptorURL(canonicalSource)
	if err != nil || location != canonicalSource {
		return nil, invalidDescriptorURL()
	}
	descriptor, err := source.fetch(ctx, location)
	if err != nil {
		return nil, err
	}
	if descriptor.CommitSha != commitSHA {
		return nil, fmt.Errorf("%w: the distribution descriptor changed commit", apperrors.ErrConflict)
	}
	raw, err := getBytes(ctx, source.builder.client(descriptorHost(location), "", ""), descriptor.ManifestURL, maxManifestBytes)
	if err != nil {
		return nil, fmt.Errorf("fetch descriptor plugin manifest: %w", err)
	}
	if checksumBytes(raw) != "sha256:"+descriptor.ManifestSha256 {
		return nil, fmt.Errorf("%w: descriptor manifest checksum mismatch", apperrors.ErrConflict)
	}
	return raw, nil
}

func (source *descriptorSource) matchingReleases(
	ctx context.Context, pinned domainplugin.PluginRepositoryPreviewSource, version string,
) ([]Release, error) {
	location, err := canonicalDescriptorURL(pinned.CanonicalSource)
	if err != nil || location != pinned.CanonicalSource {
		return nil, invalidDescriptorURL()
	}
	descriptor, err := source.fetch(ctx, location)
	if err != nil {
		return nil, err
	}
	if descriptor.CommitSha != pinned.CommitSha {
		return nil, fmt.Errorf("%w: the distribution descriptor changed commit", apperrors.ErrConflict)
	}
	if strings.TrimPrefix(version, "v") != strings.TrimPrefix(descriptor.Version, "v") {
		return []Release{}, nil
	}
	return []Release{source.releaseHandle(descriptor)}, nil
}

func (source *descriptorSource) releaseHandle(descriptor distributionDescriptor) Release {
	sizes := map[string]int64{}
	locations := map[string]string{}
	inline := map[string][]byte{}
	for _, asset := range descriptor.Assets {
		if !assetNamePattern.MatchString(asset.Name) {
			continue
		}
		size := asset.ByteLength
		if size <= 0 {
			size = unknownAssetSize
		}
		sizes[asset.Name] = size
		locations[asset.Name] = asset.URL
	}
	if descriptor.AttestationURL != "" && assetNamePattern.MatchString(AssetAttestation) {
		sizes[AssetAttestation] = unknownAssetSize
		locations[AssetAttestation] = descriptor.AttestationURL
	}
	if descriptor.SignatureURL != "" {
		sizes[AssetSignature] = unknownAssetSize
		locations[AssetSignature] = descriptor.SignatureURL
	}
	if publisher, err := publisherPEM(descriptor.PublisherPublicKey); err == nil && publisher != nil {
		sizes[AssetPublisher] = int64(len(publisher))
		inline[AssetPublisher] = publisher
	}
	return newRelease(sizes, func(ctx context.Context, name string, limit int64, destination io.Writer) error {
		if content, ok := inline[name]; ok {
			if int64(len(content)) > limit {
				return ErrResponseTooLarge
			}
			_, err := io.Copy(destination, bytes.NewReader(content))
			return err
		}
		location := locations[name]
		if location == "" {
			return apperrors.ErrNotFound
		}
		return downloadAsset(ctx, source.builder.downloadClient("", "", ""), location, limit, sizes[name], destination)
	})
}

func (source *descriptorSource) fetch(ctx context.Context, location string) (distributionDescriptor, error) {
	raw, err := getBytes(ctx, source.builder.client(descriptorHost(location), "", ""), location, maxDescriptorBytes)
	if err != nil {
		return distributionDescriptor{}, fmt.Errorf("fetch plugin distribution descriptor: %w", err)
	}
	var descriptor distributionDescriptor
	if err := json.Unmarshal(raw, &descriptor); err != nil {
		return distributionDescriptor{}, fmt.Errorf("%w: invalid plugin distribution descriptor", apperrors.ErrInvalidArgument)
	}
	if err := validateDescriptor(&descriptor); err != nil {
		return distributionDescriptor{}, err
	}
	return descriptor, nil
}

func validateDescriptor(descriptor *distributionDescriptor) error {
	invalid := func(reason string) error {
		return fmt.Errorf("%w: %s", apperrors.ErrInvalidArgument, reason)
	}
	if descriptor.SchemaVersion != distributionSchemaVersion {
		return invalid("unsupported plugin distribution descriptor schema")
	}
	if strings.TrimSpace(descriptor.PluginID) == "" || strings.TrimSpace(descriptor.Version) == "" {
		return invalid("descriptor pluginId and version are required")
	}
	if !commitPattern.MatchString(descriptor.CommitSha) {
		return invalid("descriptor commitSha must be a full lowercase commit sha")
	}
	if _, err := validateHTTPSURL(descriptor.ManifestURL); err != nil {
		return invalid("descriptor manifestUrl must be an absolute https url")
	}
	digest, ok := normalizeSha256(descriptor.ManifestSha256)
	if !ok {
		return invalid("descriptor manifestSha256 must be a sha256 digest")
	}
	descriptor.ManifestSha256 = digest
	if descriptor.AttestationURL != "" {
		if _, err := validateHTTPSURL(descriptor.AttestationURL); err != nil {
			return invalid("descriptor attestationUrl must be an absolute https url")
		}
	}
	if descriptor.SignatureURL != "" {
		if _, err := validateHTTPSURL(descriptor.SignatureURL); err != nil {
			return invalid("descriptor signatureUrl must be an absolute https url")
		}
	}
	if descriptor.PublisherPublicKey != "" {
		if _, err := publisherPEM(descriptor.PublisherPublicKey); err != nil {
			return invalid("descriptor publisherPublicKey must be a base64 Ed25519 public key")
		}
	}
	seen := map[string]struct{}{}
	for _, asset := range descriptor.Assets {
		if !assetNamePattern.MatchString(asset.Name) {
			return invalid("descriptor asset name is invalid")
		}
		if _, duplicate := seen[asset.Name]; duplicate {
			return invalid("descriptor asset names must be unique")
		}
		seen[asset.Name] = struct{}{}
		if _, err := validateHTTPSURL(asset.URL); err != nil {
			return invalid("descriptor asset url must be an absolute https url")
		}
		if asset.ByteLength < 0 {
			return invalid("descriptor asset byteLength must not be negative")
		}
		if asset.Sha256 != "" {
			if _, ok := normalizeSha256(asset.Sha256); !ok {
				return invalid("descriptor asset sha256 must be a digest")
			}
		}
	}
	return nil
}

func canonicalDescriptorURL(raw string) (string, error) {
	parsed, err := validateHTTPSURL(raw)
	if err != nil {
		return "", invalidDescriptorURL()
	}
	return "https://" + strings.ToLower(parsed.Host) + strings.TrimSuffix(parsed.Path, "/"), nil
}

func descriptorHost(location string) string {
	parsed, err := url.Parse(location)
	if err != nil {
		return ""
	}
	return parsed.Hostname()
}

func normalizeSha256(value string) (string, bool) {
	value = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(value)), "sha256:")))
	if len(value) != 64 {
		return "", false
	}
	if _, err := hex.DecodeString(value); err != nil {
		return "", false
	}
	return value, true
}

func publisherPEM(encoded string) ([]byte, error) {
	encoded = strings.TrimSpace(encoded)
	if encoded == "" {
		return nil, nil
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		raw, err = base64.RawStdEncoding.Strict().DecodeString(encoded)
	}
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("invalid publisher key")
	}
	der, err := x509.MarshalPKIXPublicKey(ed25519.PublicKey(raw))
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}), nil
}

func checksumBytes(raw []byte) string {
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func invalidDescriptorURL() error {
	return fmt.Errorf("%w: expected an https plugin distribution descriptor url", apperrors.ErrInvalidArgument)
}
