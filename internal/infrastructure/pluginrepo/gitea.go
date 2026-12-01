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
)

var (
	giteaOwnerPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,99}$`)
	giteaRepoPattern  = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}$`)
)

type giteaSource struct {
	builder *httpBuilder
	token   string
}

func newGiteaSource(builder *httpBuilder, token string) *giteaSource {
	return &giteaSource{builder: builder, token: strings.TrimSpace(token)}
}

type giteaRepository struct {
	host           string
	owner          string
	repo           string
	canonical      string
	ref            string
	release        bool
	embeddedCommit bool
}

func (repository giteaRepository) apiBase() string {
	return "https://" + repository.host + "/api/v1/repos/" + url.PathEscape(repository.owner) + "/" + url.PathEscape(repository.repo)
}

func (repository giteaRepository) webBase() string {
	return "https://" + repository.host + "/" + url.PathEscape(repository.owner) + "/" + url.PathEscape(repository.repo)
}

func parseGiteaRepository(raw, explicitRef string) (giteaRepository, error) {
	parsed, err := validateHTTPSURL(raw)
	if err != nil {
		return giteaRepository{}, invalidGiteaURL()
	}
	path := strings.Trim(strings.TrimSuffix(parsed.Path, "/"), "/")
	if path == "" || strings.HasSuffix(path, ".git") || strings.Contains(path, "/raw/") || strings.HasPrefix(path, "raw/") {
		return giteaRepository{}, invalidGiteaURL()
	}
	segments := strings.Split(path, "/")
	if len(segments) < 2 {
		return giteaRepository{}, invalidGiteaURL()
	}
	owner, repository := segments[0], segments[1]
	if !giteaOwnerPattern.MatchString(owner) || strings.Contains(owner, "..") ||
		!giteaRepoPattern.MatchString(repository) || repository == "." || repository == ".." {
		return giteaRepository{}, invalidGiteaURL()
	}
	rest := strings.Join(segments[2:], "/")
	embedded, embeddedRelease, embeddedCommit, err := giteaSuffix(rest)
	if err != nil {
		return giteaRepository{}, err
	}
	ref, release, err := selectRef(embedded, explicitRef, embeddedRelease)
	if err != nil {
		return giteaRepository{}, err
	}
	return giteaRepository{
		host:           strings.ToLower(parsed.Host),
		owner:          owner,
		repo:           repository,
		canonical:      "https://" + strings.ToLower(parsed.Host) + "/" + owner + "/" + repository,
		ref:            ref,
		release:        release,
		embeddedCommit: embeddedCommit,
	}, nil
}

func giteaSuffix(rest string) (ref string, release, commit bool, err error) {
	if rest == "" {
		return "", false, false, nil
	}
	if tag, ok := strings.CutPrefix(rest, "releases/tag/"); ok {
		if tag == "" || strings.Contains(tag, "/releases/") {
			return "", false, false, invalidGiteaURL()
		}
		return tag, true, false, nil
	}
	if ref, ok := strings.CutPrefix(rest, "src/branch/"); ok {
		if ref == "" {
			return "", false, false, invalidGiteaURL()
		}
		return ref, false, false, nil
	}
	if tag, ok := strings.CutPrefix(rest, "src/tag/"); ok {
		if tag == "" {
			return "", false, false, invalidGiteaURL()
		}
		return tag, true, false, nil
	}
	if sha, ok := strings.CutPrefix(rest, "src/commit/"); ok {
		if !commitPattern.MatchString(sha) {
			return "", false, false, invalidGiteaURL()
		}
		return sha, false, true, nil
	}
	return "", false, false, invalidGiteaURL()
}

func invalidGiteaURL() error {
	return fmt.Errorf("%w: expected a gitea https repository, branch, tag, or commit url", apperrors.ErrInvalidArgument)
}

func (source *giteaSource) client(host string) *http.Client {
	return source.builder.client(host, "Authorization", giteaToken(source.token))
}

func (source *giteaSource) downloadClient(host string) *http.Client {
	return source.builder.downloadClient(host, "Authorization", giteaToken(source.token))
}

func giteaToken(token string) string {
	if token == "" {
		return ""
	}
	return "token " + token
}

func (source *giteaSource) resolve(ctx context.Context, raw, explicitRef string) (string, string, string, error) {
	repository, err := parseGiteaRepository(raw, explicitRef)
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
		return "", "", "", fmt.Errorf("resolve gitea revision: %w", err)
	}
	return repository.canonical, pinnedRef, commit, nil
}

func (source *giteaSource) latestStableTag(ctx context.Context, client *http.Client, repository giteaRepository) (string, error) {
	releases, err := source.releases(ctx, client, repository, 1)
	if err != nil {
		return "", err
	}
	for _, release := range releases {
		if release.Draft || release.Prerelease || !validRef(release.TagName) || releaseVersion(release.TagName) == "" {
			continue
		}
		return release.TagName, nil
	}
	return "", domainplugin.ErrRepositoryStableReleaseMissing
}

func (source *giteaSource) commit(ctx context.Context, client *http.Client, repository giteaRepository, ref string) (string, error) {
	var response struct {
		SHA string `json:"sha"`
	}
	location := repository.apiBase() + "/git/commits/" + url.PathEscape(ref)
	if err := getJSON(ctx, client, location, maxMetadataBytes, &response); err != nil {
		if !errors.Is(err, apperrors.ErrNotFound) || commitPattern.MatchString(ref) {
			return "", err
		}
		return source.fallbackCommit(ctx, client, repository, ref)
	}
	return validCommitResponse(ref, response.SHA)
}

func (source *giteaSource) fallbackCommit(ctx context.Context, client *http.Client, repository giteaRepository, ref string) (string, error) {
	var branch struct {
		Commit struct {
			ID string `json:"id"`
		} `json:"commit"`
	}
	location := repository.apiBase() + "/branches/" + url.PathEscape(ref)
	if err := getJSON(ctx, client, location, maxMetadataBytes, &branch); err == nil && branch.Commit.ID != "" {
		return validCommitResponse(ref, branch.Commit.ID)
	}
	var tag struct {
		Commit struct {
			SHA string `json:"sha"`
		} `json:"commit"`
	}
	location = repository.apiBase() + "/tags/" + url.PathEscape(ref)
	if err := getJSON(ctx, client, location, maxMetadataBytes, &tag); err != nil {
		return "", err
	}
	return validCommitResponse(ref, tag.Commit.SHA)
}

func validCommitResponse(ref, sha string) (string, error) {
	sha = strings.ToLower(strings.TrimSpace(sha))
	if !commitPattern.MatchString(sha) || (commitPattern.MatchString(ref) && sha != ref) {
		return "", fmt.Errorf("%w: invalid plugin repository commit response", apperrors.ErrServiceUnavailable)
	}
	return sha, nil
}

type giteaRelease struct {
	TagName     string       `json:"tag_name"`
	Name        string       `json:"name"`
	Draft       bool         `json:"draft"`
	Prerelease  bool         `json:"prerelease"`
	PublishedAt *time.Time   `json:"published_at"`
	Assets      []giteaAsset `json:"assets"`
}

type giteaAsset struct {
	ID                 int64  `json:"id"`
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

func (source *giteaSource) listReleases(ctx context.Context, repositoryURL string, page int) (domainplugin.PluginRepositoryRefList, error) {
	if err := validPage(page); err != nil {
		return domainplugin.PluginRepositoryRefList{}, err
	}
	repository, err := parseGiteaRepository(repositoryURL, "")
	if err != nil {
		return domainplugin.PluginRepositoryRefList{}, err
	}
	releases, err := source.releases(ctx, source.client(repository.host), repository, page)
	if err != nil {
		return domainplugin.PluginRepositoryRefList{}, err
	}
	refs := make([]domainplugin.PluginRepositoryRef, 0, len(releases))
	for _, release := range releases {
		if release.Draft || !validRef(release.TagName) {
			continue
		}
		refs = append(refs, domainplugin.PluginRepositoryRef{
			Name: release.TagName, Version: releaseVersion(release.TagName), PublishedAt: release.PublishedAt,
			Prerelease: release.Prerelease,
			ReleaseURL: repository.webBase() + "/releases/tag/" + url.PathEscape(release.TagName),
		})
	}
	return domainplugin.PluginRepositoryRefList{Refs: refs, HasMore: pageHasMore(len(releases), page)}, nil
}

func (source *giteaSource) releases(ctx context.Context, client *http.Client, repository giteaRepository, page int) ([]giteaRelease, error) {
	location := fmt.Sprintf("%s/releases?limit=%d&page=%d", repository.apiBase(), refPageSize, page)
	var releases []giteaRelease
	if err := getJSON(ctx, client, location, maxMetadataBytes, &releases); err != nil {
		return nil, fmt.Errorf("list gitea releases: %w", err)
	}
	if releases == nil || len(releases) > refPageSize {
		return nil, fmt.Errorf("%w: invalid gitea releases response", apperrors.ErrServiceUnavailable)
	}
	return releases, nil
}

func (source *giteaSource) releaseByTag(ctx context.Context, client *http.Client, repository giteaRepository, tag string) (*giteaRelease, error) {
	var release giteaRelease
	location := repository.apiBase() + "/releases/tags/" + url.PathEscape(tag)
	if err := getJSON(ctx, client, location, maxMetadataBytes, &release); err != nil {
		return nil, err
	}
	if release.TagName != tag {
		return nil, fmt.Errorf("%w: invalid gitea release response", apperrors.ErrServiceUnavailable)
	}
	return &release, nil
}

func (source *giteaSource) listBranches(ctx context.Context, repositoryURL string, page int) (domainplugin.PluginRepositoryRefList, error) {
	if err := validPage(page); err != nil {
		return domainplugin.PluginRepositoryRefList{}, err
	}
	repository, err := parseGiteaRepository(repositoryURL, "")
	if err != nil {
		return domainplugin.PluginRepositoryRefList{}, err
	}
	location := fmt.Sprintf("%s/branches?limit=%d&page=%d", repository.apiBase(), refPageSize, page)
	var branches []struct {
		Name string `json:"name"`
	}
	if err := getJSON(ctx, source.client(repository.host), location, maxMetadataBytes, &branches); err != nil {
		return domainplugin.PluginRepositoryRefList{}, fmt.Errorf("list gitea branches: %w", err)
	}
	refs := make([]domainplugin.PluginRepositoryRef, 0, len(branches))
	for _, branch := range branches {
		if !validRef(branch.Name) {
			return domainplugin.PluginRepositoryRefList{}, fmt.Errorf("%w: invalid gitea branch response", apperrors.ErrServiceUnavailable)
		}
		refs = append(refs, domainplugin.PluginRepositoryRef{Name: branch.Name})
	}
	return domainplugin.PluginRepositoryRefList{Refs: refs, HasMore: pageHasMore(len(branches), page)}, nil
}

func (source *giteaSource) fetchManifest(ctx context.Context, canonicalSource, commitSHA string) ([]byte, error) {
	repository, err := parseGiteaRepository(canonicalSource, "")
	if err != nil || repository.canonical != canonicalSource || repository.ref != "" {
		return nil, invalidGiteaURL()
	}
	location := repository.webBase() + "/raw/commit/" + commitSHA + "/" + AssetManifest
	raw, err := getBytes(ctx, source.client(repository.host), location, maxManifestBytes)
	if err != nil {
		return nil, fmt.Errorf("fetch gitea plugin manifest: %w", err)
	}
	return raw, nil
}

func (source *giteaSource) matchingReleases(ctx context.Context, pinned domainplugin.PluginRepositoryPreviewSource, version string) ([]Release, error) {
	repository, err := parseGiteaRepository(pinned.CanonicalSource, "")
	if err != nil || repository.canonical != pinned.CanonicalSource {
		return nil, invalidGiteaURL()
	}
	if !commitPattern.MatchString(pinned.CommitSha) || !validRef(pinned.PinnedRef) {
		return nil, fmt.Errorf("%w: invalid pinned gitea release identity", apperrors.ErrInvalidArgument)
	}
	client := source.client(repository.host)
	matches := []Release{}
	for _, tag := range candidateTags(pinned.PinnedRef, version) {
		release, err := source.releaseByTag(ctx, client, repository, tag)
		if errors.Is(err, apperrors.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read matching gitea release: %w", err)
		}
		commit, err := source.commit(ctx, client, repository, tag)
		if err != nil {
			return nil, fmt.Errorf("resolve matching gitea release tag: %w", err)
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

func (source *giteaSource) releaseHandle(repository giteaRepository, release giteaRelease) (Release, error) {
	if release.Assets == nil {
		return Release{}, fmt.Errorf("%w: invalid gitea release assets", apperrors.ErrServiceUnavailable)
	}
	sizes := make(map[string]int64, len(release.Assets))
	locations := make(map[string]string, len(release.Assets))
	for _, asset := range release.Assets {
		if asset.Name == "" || asset.Size < 0 || asset.BrowserDownloadURL == "" {
			return Release{}, fmt.Errorf("%w: invalid gitea release asset", apperrors.ErrServiceUnavailable)
		}
		if _, duplicate := sizes[asset.Name]; duplicate {
			return Release{}, fmt.Errorf("%w: duplicate gitea release asset", apperrors.ErrServiceUnavailable)
		}
		if _, err := validateHTTPSURL(asset.BrowserDownloadURL); err != nil {
			return Release{}, fmt.Errorf("%w: unsafe gitea release asset url", apperrors.ErrServiceUnavailable)
		}
		sizes[asset.Name] = asset.Size
		locations[asset.Name] = asset.BrowserDownloadURL
	}
	return newRelease(sizes, func(ctx context.Context, name string, limit int64, destination io.Writer) error {
		size := sizes[name]
		if size > limit {
			return ErrResponseTooLarge
		}
		return downloadAsset(ctx, source.downloadClient(repository.host), locations[name], limit, size, destination)
	}), nil
}

func candidateTags(pinnedRef, version string) []string {
	if tag, ok := strings.CutPrefix(pinnedRef, "refs/tags/"); ok && validRef(tag) {
		return []string{tag}
	}
	tags := make([]string, 0, 2)
	for _, tag := range []string{"v" + version, version} {
		if validRef(tag) {
			tags = append(tags, tag)
		}
	}
	return tags
}
