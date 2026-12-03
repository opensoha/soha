// Package pluginrepo resolves controlled plugin repository sources: public
// GitHub, self-hosted Gitea, self-hosted GitLab, and immutable HTTPS
// single-plugin distribution descriptors. Every non-GitHub request passes an
// SSRF-guarded client, and repository tokens stay on their origin host.
package pluginrepo

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"

	domainplugin "github.com/opensoha/soha/internal/domain/plugin"
	"github.com/opensoha/soha/internal/infrastructure/githubplugin"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	KindGitHub          = string(domainplugin.SourceKindGitHubRepo)
	KindGitea           = string(domainplugin.SourceKindGiteaRepo)
	KindGitLab          = string(domainplugin.SourceKindGitLabRepo)
	KindHTTPSDescriptor = string(domainplugin.SourceKindHTTPSDescriptor)

	SourceTypeGitHub          = "github"
	SourceTypeGitea           = "gitea"
	SourceTypeGitLab          = "gitlab"
	SourceTypeHTTPSDescriptor = "https-descriptor"

	descriptorSuffix      = "/soha-plugin-distribution.json"
	descriptorShortSuffix = ".soha-plugin.json"
)

var commitPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Options configures the multi-source resolver.
type Options struct {
	GitHubToken  string
	GiteaToken   string
	GitLabToken  string
	AllowedHosts []string

	// HTTPTransport and the resolver/dial hooks are injectable for deterministic
	// unit tests. Production callers leave them empty.
	HTTPTransport http.RoundTripper
	Lookup        LookupFunc
	Dial          DialFunc
}

// MultiSource routes a repository URL to exactly one controlled adapter.
type MultiSource struct {
	github     *githubplugin.Client
	gitea      *giteaSource
	gitlab     *gitlabSource
	descriptor *descriptorSource
}

// NewMultiSource builds the adapter set. GitHub keeps the existing hardened
// client unchanged; the other sources share the SSRF-guarded transport.
func NewMultiSource(options Options) (*MultiSource, error) {
	policy, err := newHostPolicy(options.AllowedHosts)
	if err != nil {
		return nil, err
	}
	builder := newHTTPBuilder(policy, options.HTTPTransport, options.Lookup, options.Dial)
	return &MultiSource{
		github:     githubplugin.New(options.GitHubToken),
		gitea:      newGiteaSource(builder, options.GiteaToken),
		gitlab:     newGitLabSource(builder, options.GitLabToken),
		descriptor: newDescriptorSource(builder),
	}, nil
}

// Resolve returns the canonical source, pinned ref, full lowercase commit and
// source kind for a request.
func (m *MultiSource) Resolve(
	ctx context.Context, sourceType, repositoryURL, ref string,
) (kind, canonicalSource, pinnedRef, commitSHA string, err error) {
	kind, err = resolveKind(sourceType, repositoryURL)
	if err != nil {
		return "", "", "", "", err
	}
	switch kind {
	case KindGitHub:
		canonicalSource, pinnedRef, commitSHA, err = m.github.Resolve(ctx, repositoryURL, ref)
	case KindGitea:
		canonicalSource, pinnedRef, commitSHA, err = m.gitea.resolve(ctx, repositoryURL, ref)
	case KindGitLab:
		canonicalSource, pinnedRef, commitSHA, err = m.gitlab.resolve(ctx, repositoryURL, ref)
	case KindHTTPSDescriptor:
		canonicalSource, pinnedRef, commitSHA, err = m.descriptor.resolve(ctx, repositoryURL, ref)
	}
	if err != nil {
		return "", "", "", "", err
	}
	return kind, canonicalSource, pinnedRef, commitSHA, nil
}

// FetchManifest reads the root plugin manifest at an exact 40-character commit.
func (m *MultiSource) FetchManifest(ctx context.Context, kind, canonicalSource, commitSHA string) ([]byte, error) {
	if !commitPattern.MatchString(commitSHA) {
		return nil, fmt.Errorf("%w: expected a full lowercase commit sha", apperrors.ErrInvalidArgument)
	}
	switch kind {
	case KindGitHub, "":
		return m.github.FetchManifest(ctx, canonicalSource, commitSHA)
	case KindGitea:
		return m.gitea.fetchManifest(ctx, canonicalSource, commitSHA)
	case KindGitLab:
		return m.gitlab.fetchManifest(ctx, canonicalSource, commitSHA)
	case KindHTTPSDescriptor:
		return m.descriptor.fetchManifest(ctx, canonicalSource, commitSHA)
	default:
		return nil, fmt.Errorf("%w: unsupported plugin repository source", apperrors.ErrInvalidArgument)
	}
}

// ListReleases returns one page of published releases for a source.
func (m *MultiSource) ListReleases(ctx context.Context, sourceType, repositoryURL string, page int) (domainplugin.PluginRepositoryRefList, error) {
	kind, err := resolveKind(sourceType, repositoryURL)
	if err != nil {
		return domainplugin.PluginRepositoryRefList{}, err
	}
	switch kind {
	case KindGitHub:
		return m.github.ListReleases(ctx, repositoryURL, page)
	case KindGitea:
		return m.gitea.listReleases(ctx, repositoryURL, page)
	case KindGitLab:
		return m.gitlab.listReleases(ctx, repositoryURL, page)
	default:
		return domainplugin.PluginRepositoryRefList{}, apperrors.ErrUnsupportedOperation
	}
}

// ListBranches returns one page of branches for a source.
func (m *MultiSource) ListBranches(ctx context.Context, sourceType, repositoryURL string, page int) (domainplugin.PluginRepositoryRefList, error) {
	kind, err := resolveKind(sourceType, repositoryURL)
	if err != nil {
		return domainplugin.PluginRepositoryRefList{}, err
	}
	switch kind {
	case KindGitHub:
		return m.github.ListBranches(ctx, repositoryURL, page)
	case KindGitea:
		return m.gitea.listBranches(ctx, repositoryURL, page)
	case KindGitLab:
		return m.gitlab.listBranches(ctx, repositoryURL, page)
	default:
		return domainplugin.PluginRepositoryRefList{}, apperrors.ErrUnsupportedOperation
	}
}

// MatchingReleases finds published releases whose tag resolves to the pinned
// commit. Only GitHub supports a delegated inventory; other adapters expose
// their own release asset metadata.
func (m *MultiSource) MatchingReleases(
	ctx context.Context, source domainplugin.PluginRepositoryPreviewSource, version string,
) ([]Release, error) {
	switch source.Kind {
	case "", KindGitHub:
		releases, err := m.github.MatchingReleases(ctx, source, version)
		if err != nil {
			return nil, err
		}
		matches := make([]Release, 0, len(releases))
		for _, release := range releases {
			matches = append(matches, newGitHubRelease(release, m.github))
		}
		return matches, nil
	case KindGitea:
		return m.gitea.matchingReleases(ctx, source, version)
	case KindGitLab:
		return m.gitlab.matchingReleases(ctx, source, version)
	case KindHTTPSDescriptor:
		return m.descriptor.matchingReleases(ctx, source, version)
	default:
		return nil, fmt.Errorf("%w: unsupported plugin repository source", apperrors.ErrInvalidArgument)
	}
}

// CopyReleaseAsset downloads one exact asset from a previously matched release.
func (m *MultiSource) CopyReleaseAsset(
	ctx context.Context, release Release, name string, limit int64, destination io.Writer,
) error {
	if !release.Valid() {
		return fmt.Errorf("%w: invalid plugin release", apperrors.ErrInvalidArgument)
	}
	if !release.HasAsset(name) {
		return apperrors.ErrNotFound
	}
	if release.copy == nil {
		return fmt.Errorf("%w: plugin release asset is unavailable", apperrors.ErrServiceUnavailable)
	}
	return release.copy(ctx, name, limit, destination)
}

func resolveKind(sourceType, repositoryURL string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(sourceType)) {
	case SourceTypeGitHub:
		return KindGitHub, nil
	case SourceTypeGitea:
		return KindGitea, nil
	case SourceTypeGitLab:
		return KindGitLab, nil
	case SourceTypeHTTPSDescriptor:
		return KindHTTPSDescriptor, nil
	case "":
		if isDescriptorURL(repositoryURL) {
			return KindHTTPSDescriptor, nil
		}
		return KindGitHub, nil
	default:
		return "", fmt.Errorf("%w: unsupported plugin repository source type", apperrors.ErrInvalidArgument)
	}
}

func isDescriptorURL(raw string) bool {
	parsed, err := validateHTTPSURL(raw)
	if err != nil {
		return false
	}
	path := strings.TrimSuffix(parsed.Path, "/")
	return strings.HasSuffix(path, descriptorSuffix) || strings.HasSuffix(path, descriptorShortSuffix)
}

func releaseVersion(tag string) string {
	version := strings.TrimPrefix(tag, "v")
	if !validVersion(version) {
		return ""
	}
	return version
}
