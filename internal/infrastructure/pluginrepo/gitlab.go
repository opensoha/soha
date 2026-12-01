package pluginrepo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	domainplugin "github.com/opensoha/soha/internal/domain/plugin"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"golang.org/x/mod/semver"
)

var gitlabSegmentPattern = regexp.MustCompile(`^[A-Za-z0-9_.~+-]+$`)

type gitlabSource struct {
	builder *httpBuilder
	token   string
}

func newGitLabSource(builder *httpBuilder, token string) *gitlabSource {
	return &gitlabSource{builder: builder, token: strings.TrimSpace(token)}
}

type gitlabRepository struct {
	host           string
	projectPath    string
	canonical      string
	ref            string
	release        bool
	embeddedCommit bool
}

func (repository gitlabRepository) apiBase() string {
	return "https://" + repository.host + "/api/v4/projects/" + url.PathEscape(repository.projectPath)
}

func (repository gitlabRepository) webBase() string {
	return "https://" + repository.host + "/" + repository.projectPath
}

func parseGitLabRepository(raw, explicitRef string) (gitlabRepository, error) {
	parsed, err := validateHTTPSURL(raw)
	if err != nil {
		return gitlabRepository{}, invalidGitLabURL()
	}
	path := strings.Trim(strings.TrimSuffix(parsed.Path, "/"), "/")
	if path == "" || strings.HasSuffix(path, ".git") {
		return gitlabRepository{}, invalidGitLabURL()
	}
	projectPath, suffix := path, ""
	if before, after, found := strings.Cut(path, "/-/"); found {
		projectPath, suffix = before, after
	}
	if projectPath == "" || strings.Contains(projectPath, "//") {
		return gitlabRepository{}, invalidGitLabURL()
	}
	segments := strings.Split(projectPath, "/")
	if len(segments) < 2 {
		return gitlabRepository{}, invalidGitLabURL()
	}
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." || !gitlabSegmentPattern.MatchString(segment) {
			return gitlabRepository{}, invalidGitLabURL()
		}
	}
	embedded, embeddedRelease, embeddedCommit, err := gitlabSuffix(suffix)
	if err != nil {
		return gitlabRepository{}, err
	}
	ref, release, err := selectRef(embedded, explicitRef, embeddedRelease)
	if err != nil {
		return gitlabRepository{}, err
	}
	return gitlabRepository{
		host:           strings.ToLower(parsed.Host),
		projectPath:    projectPath,
		canonical:      "https://" + strings.ToLower(parsed.Host) + "/" + projectPath,
		ref:            ref,
		release:        release,
		embeddedCommit: embeddedCommit,
	}, nil
}

func gitlabSuffix(suffix string) (ref string, release, commit bool, err error) {
	if suffix == "" {
		return "", false, false, nil
	}
	if tag, ok := strings.CutPrefix(suffix, "releases/"); ok {
		if tag == "" {
			return "", false, false, invalidGitLabURL()
		}
		return tag, true, false, nil
	}
	if ref, ok := strings.CutPrefix(suffix, "tree/"); ok {
		if ref == "" {
			return "", false, false, invalidGitLabURL()
		}
		return ref, false, false, nil
	}
	if sha, ok := strings.CutPrefix(suffix, "commit/"); ok {
		if !commitPattern.MatchString(sha) {
			return "", false, false, invalidGitLabURL()
		}
		return sha, false, true, nil
	}
	return "", false, false, invalidGitLabURL()
}

func invalidGitLabURL() error {
	return fmt.Errorf("%w: expected a gitlab https repository, branch, tag, or commit url", apperrors.ErrInvalidArgument)
}

func (source *gitlabSource) client(host string) *http.Client {
	return source.builder.client(host, "PRIVATE-TOKEN", source.token)
}

func (source *gitlabSource) downloadClient(host string) *http.Client {
	return source.builder.downloadClient(host, "PRIVATE-TOKEN", source.token)
}

func (source *gitlabSource) resolve(ctx context.Context, raw, explicitRef string) (string, string, string, error) {
	repository, err := parseGitLabRepository(raw, explicitRef)
	if err != nil {
		return "", "", "", err
	}
	client := source.client(repository.host)
	ref, release := repository.ref, repository.release
	if ref == "" {
		ref, err = source.latestStableTag(ctx, client, repository)
		if err != nil {
			return "", "", "", err
		}
		release = true
	}
	pinnedRef := ref
	if release {
		pinnedRef = "refs/tags/" + ref
	}
	commit, err := source.commit(ctx, client, repository, ref)
	if err != nil {
		return "", "", "", fmt.Errorf("resolve gitlab revision: %w", err)
	}
	return repository.canonical, pinnedRef, commit, nil
}

func (source *gitlabSource) latestStableTag(ctx context.Context, client *http.Client, repository gitlabRepository) (string, error) {
	releases, err := source.releases(ctx, client, repository, 1)
	if err != nil {
		return "", err
	}
	for _, release := range releases {
		version := releaseVersion(release.TagName)
		if !validRef(release.TagName) || version == "" || release.prerelease(version) {
			continue
		}
		return release.TagName, nil
	}
	return "", domainplugin.ErrRepositoryStableReleaseMissing
}

func (source *gitlabSource) commit(ctx context.Context, client *http.Client, repository gitlabRepository, ref string) (string, error) {
	var response struct {
		ID string `json:"id"`
	}
	location := repository.apiBase() + "/repository/commits/" + url.PathEscape(ref)
	if err := getJSON(ctx, client, location, maxMetadataBytes, &response); err != nil {
		return "", err
	}
	return validCommitResponse(ref, response.ID)
}

type gitlabRelease struct {
	TagName         string     `json:"tag_name"`
	Name            string     `json:"name"`
	UpcomingRelease bool       `json:"upcoming_release"`
	ReleasedAt      *time.Time `json:"released_at"`
	Assets          struct {
		Links []gitlabLink `json:"links"`
	} `json:"assets"`
}

func (release gitlabRelease) prerelease(version string) bool {
	return release.UpcomingRelease || semver.Prerelease("v"+version) != ""
}

type gitlabLink struct {
	Name           string `json:"name"`
	URL            string `json:"url"`
	DirectAssetURL string `json:"direct_asset_url"`
	LinkType       string `json:"link_type"`
}

func (source *gitlabSource) listReleases(ctx context.Context, repositoryURL string, page int) (domainplugin.PluginRepositoryRefList, error) {
	if err := validPage(page); err != nil {
		return domainplugin.PluginRepositoryRefList{}, err
	}
	repository, err := parseGitLabRepository(repositoryURL, "")
	if err != nil {
		return domainplugin.PluginRepositoryRefList{}, err
	}
	releases, err := source.releases(ctx, source.client(repository.host), repository, page)
	if err != nil {
		return domainplugin.PluginRepositoryRefList{}, err
	}
	refs := make([]domainplugin.PluginRepositoryRef, 0, len(releases))
	for _, release := range releases {
		if !validRef(release.TagName) {
			continue
		}
		version := releaseVersion(release.TagName)
		refs = append(refs, domainplugin.PluginRepositoryRef{
			Name: release.TagName, Version: version, PublishedAt: release.ReleasedAt,
			Prerelease: release.prerelease(version),
			ReleaseURL: repository.webBase() + "/-/releases/" + url.PathEscape(release.TagName),
		})
	}
	return domainplugin.PluginRepositoryRefList{Refs: refs, HasMore: pageHasMore(len(releases), page)}, nil
}

func (source *gitlabSource) releases(ctx context.Context, client *http.Client, repository gitlabRepository, page int) ([]gitlabRelease, error) {
	location := fmt.Sprintf("%s/releases?per_page=%d&page=%d", repository.apiBase(), refPageSize, page)
	var releases []gitlabRelease
	if err := getJSON(ctx, client, location, maxMetadataBytes, &releases); err != nil {
		return nil, fmt.Errorf("list gitlab releases: %w", err)
	}
	if releases == nil || len(releases) > refPageSize {
		return nil, fmt.Errorf("%w: invalid gitlab releases response", apperrors.ErrServiceUnavailable)
	}
	return releases, nil
}

func (source *gitlabSource) releaseByTag(ctx context.Context, client *http.Client, repository gitlabRepository, tag string) (*gitlabRelease, error) {
	var release gitlabRelease
	location := repository.apiBase() + "/releases/" + url.PathEscape(tag)
	if err := getJSON(ctx, client, location, maxMetadataBytes, &release); err != nil {
		return nil, err
	}
	if release.TagName != tag {
		return nil, fmt.Errorf("%w: invalid gitlab release response", apperrors.ErrServiceUnavailable)
	}
	return &release, nil
}

func (source *gitlabSource) listBranches(ctx context.Context, repositoryURL string, page int) (domainplugin.PluginRepositoryRefList, error) {
	if err := validPage(page); err != nil {
		return domainplugin.PluginRepositoryRefList{}, err
	}
	repository, err := parseGitLabRepository(repositoryURL, "")
	if err != nil {
		return domainplugin.PluginRepositoryRefList{}, err
	}
	location := fmt.Sprintf("%s/repository/branches?per_page=%d&page=%d", repository.apiBase(), refPageSize, page)
	var branches []struct {
		Name string `json:"name"`
	}
	if err := getJSON(ctx, source.client(repository.host), location, maxMetadataBytes, &branches); err != nil {
		return domainplugin.PluginRepositoryRefList{}, fmt.Errorf("list gitlab branches: %w", err)
	}
	refs := make([]domainplugin.PluginRepositoryRef, 0, len(branches))
	for _, branch := range branches {
		if !validRef(branch.Name) {
			return domainplugin.PluginRepositoryRefList{}, fmt.Errorf("%w: invalid gitlab branch response", apperrors.ErrServiceUnavailable)
		}
		refs = append(refs, domainplugin.PluginRepositoryRef{Name: branch.Name})
	}
	return domainplugin.PluginRepositoryRefList{Refs: refs, HasMore: pageHasMore(len(branches), page)}, nil
}

func (source *gitlabSource) fetchManifest(ctx context.Context, canonicalSource, commitSHA string) ([]byte, error) {
	repository, err := parseGitLabRepository(canonicalSource, "")
	if err != nil || repository.canonical != canonicalSource || repository.ref != "" {
		return nil, invalidGitLabURL()
	}
	location := repository.apiBase() + "/repository/files/" + url.PathEscape(AssetManifest) + "/raw?ref=" + commitSHA
	raw, err := getBytes(ctx, source.client(repository.host), location, maxManifestBytes)
	if err != nil {
		return nil, fmt.Errorf("fetch gitlab plugin manifest: %w", err)
	}
	return raw, nil
}

func (source *gitlabSource) matchingReleases(ctx context.Context, pinned domainplugin.PluginRepositoryPreviewSource, version string) ([]Release, error) {
	repository, err := parseGitLabRepository(pinned.CanonicalSource, "")
	if err != nil || repository.canonical != pinned.CanonicalSource {
		return nil, invalidGitLabURL()
	}
	if !commitPattern.MatchString(pinned.CommitSha) || !validRef(pinned.PinnedRef) {
		return nil, fmt.Errorf("%w: invalid pinned gitlab release identity", apperrors.ErrInvalidArgument)
	}
	client := source.client(repository.host)
	matches := []Release{}
	for _, tag := range candidateTags(pinned.PinnedRef, version) {
		release, err := source.releaseByTag(ctx, client, repository, tag)
		if errors.Is(err, apperrors.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read matching gitlab release: %w", err)
		}
		commit, err := source.commit(ctx, client, repository, tag)
		if err != nil {
			return nil, fmt.Errorf("resolve matching gitlab release tag: %w", err)
		}
		if commit != pinned.CommitSha {
			continue
		}
		handle, err := source.releaseHandle(repository, *release)
		if err != nil {
			return nil, err
		}
		matches = append(matches, handle)
	}
	return matches, nil
}

func (source *gitlabSource) releaseHandle(repository gitlabRepository, release gitlabRelease) (Release, error) {
	sizes := make(map[string]int64, len(release.Assets.Links))
	locations := make(map[string]string, len(release.Assets.Links))
	for _, link := range release.Assets.Links {
		if link.Name == "" {
			return Release{}, fmt.Errorf("%w: invalid gitlab release asset", apperrors.ErrServiceUnavailable)
		}
		if _, duplicate := sizes[link.Name]; duplicate {
			return Release{}, fmt.Errorf("%w: duplicate gitlab release asset", apperrors.ErrServiceUnavailable)
		}
		location := firstNonEmpty(link.DirectAssetURL, link.URL)
		if location == "" {
			return Release{}, fmt.Errorf("%w: invalid gitlab release asset", apperrors.ErrServiceUnavailable)
		}
		validated, err := validateHTTPSURL(location)
		if err != nil {
			return Release{}, fmt.Errorf("%w: unsafe gitlab release asset url", apperrors.ErrServiceUnavailable)
		}
		// GitLab release links do not publish byte lengths. Staging still
		// enforces the declared limit and the signed attestation SHA-256.
		sizes[link.Name] = unknownAssetSize
		locations[link.Name] = validated.String()
	}
	return newRelease(sizes, func(ctx context.Context, name string, limit int64, destination io.Writer) error {
		size := sizes[name]
		return downloadAsset(ctx, source.downloadClient(repository.host), locations[name], limit, size, destination)
	}), nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
