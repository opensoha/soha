package pluginrepo

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Masterminds/semver/v3"

	domainplugin "github.com/opensoha/soha/internal/domain/plugin"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	refPageSize = 20
	maxRefPage  = 1000
	maxRefLen   = 512
)

func validRef(ref string) bool {
	if ref == "" || len(ref) > maxRefLen || !utf8.ValidString(ref) {
		return false
	}
	if ref == "@" || strings.HasPrefix(ref, "-") || strings.HasSuffix(ref, ".") {
		return false
	}
	if strings.Contains(ref, "..") || strings.Contains(ref, "@{") || strings.ContainsAny(ref, "~^:?*[\\%#") {
		return false
	}
	if strings.ContainsFunc(ref, func(char rune) bool { return unicode.IsSpace(char) || unicode.IsControl(char) }) {
		return false
	}
	for component := range strings.SplitSeq(ref, "/") {
		if component == "" || strings.HasPrefix(component, ".") || strings.HasSuffix(component, ".lock") {
			return false
		}
	}
	return true
}

func validVersion(version string) bool {
	_, err := semver.StrictNewVersion(version)
	return err == nil
}

func normalizeCommitRef(ref string) string {
	lower := strings.ToLower(ref)
	if commitPattern.MatchString(lower) {
		return lower
	}
	return ref
}

// selectRef applies an explicit ref to a URL-embedded ref, rejecting conflicts.
func selectRef(embedded, explicit string, embeddedRelease bool) (ref string, release bool, err error) {
	if explicit != "" && !validRef(explicit) {
		return "", false, invalidRef()
	}
	if embedded == "" {
		return normalizeCommitRef(explicit), false, nil
	}
	if !validRef(embedded) {
		return "", false, invalidRef()
	}
	if !embeddedRelease {
		embedded, explicit = normalizeCommitRef(embedded), normalizeCommitRef(explicit)
	}
	if explicit != "" && explicit != embedded {
		return "", false, fmt.Errorf("%w: conflicting plugin repository revisions", apperrors.ErrInvalidArgument)
	}
	return embedded, embeddedRelease, nil
}

func invalidRef() error {
	return fmt.Errorf("%w: invalid plugin repository revision", apperrors.ErrInvalidArgument)
}

func validPage(page int) error {
	if page < 1 || page > maxRefPage {
		return fmt.Errorf("%w: plugin repository page must be between 1 and %d", apperrors.ErrInvalidArgument, maxRefPage)
	}
	return nil
}

func pageHasMore(count, page int) bool {
	return count >= refPageSize && page < maxRefPage
}

type repositoryBranch struct {
	Name string `json:"name"`
}

func listRepositoryBranches(ctx context.Context, client *http.Client, page int, location, provider string) (domainplugin.PluginRepositoryRefList, error) {
	var branches []repositoryBranch
	if err := getJSON(ctx, client, location, maxMetadataBytes, &branches); err != nil {
		return domainplugin.PluginRepositoryRefList{}, fmt.Errorf("list %s branches: %w", provider, err)
	}
	refs := make([]domainplugin.PluginRepositoryRef, 0, len(branches))
	for _, branch := range branches {
		if !validRef(branch.Name) {
			return domainplugin.PluginRepositoryRefList{}, fmt.Errorf("%w: invalid %s branch response", apperrors.ErrServiceUnavailable, provider)
		}
		refs = append(refs, domainplugin.PluginRepositoryRef{Name: branch.Name})
	}
	return domainplugin.PluginRepositoryRefList{Refs: refs, HasMore: pageHasMore(len(branches), page)}, nil
}

func matchPinnedReleases[T any](
	ctx context.Context,
	pinned domainplugin.PluginRepositoryPreviewSource,
	version, provider string,
	releaseByTag func(context.Context, string) (*T, error),
	resolveCommit func(context.Context, string) (string, error),
	releaseHandle func(*T) (Release, error),
) ([]Release, error) {
	if !commitPattern.MatchString(pinned.CommitSha) || !validRef(pinned.PinnedRef) {
		return nil, fmt.Errorf("%w: invalid pinned %s release identity", apperrors.ErrInvalidArgument, provider)
	}
	matches := []Release{}
	for _, tag := range candidateTags(pinned.PinnedRef, version) {
		release, err := releaseByTag(ctx, tag)
		if errors.Is(err, apperrors.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read matching %s release: %w", provider, err)
		}
		commit, err := resolveCommit(ctx, tag)
		if err != nil {
			return nil, fmt.Errorf("resolve matching %s release tag: %w", provider, err)
		}
		if commit != pinned.CommitSha {
			continue
		}
		handle, err := releaseHandle(release)
		if err != nil {
			return nil, err
		}
		matches = append(matches, handle)
	}
	return matches, nil
}
