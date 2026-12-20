package github

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	openapi_types "github.com/oapi-codegen/runtime/types"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func (c *Client) TestConnection(ctx context.Context) error {
	var user struct {
		ID int64 `json:"id"`
	}
	_, err := c.getWithHeaders(ctx, "/user", nil, &user)
	return err
}

func (c *Client) ListRepositories(ctx context.Context, search, cursor string, limit int) ([]sohaapi.SourceRepository, string, error) {
	page, err := parseCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	if limit < 1 || limit > 100 {
		limit = c.perPage
		if limit > 100 {
			limit = 100
		}
	}
	endpoint := "/user/repos"
	if c.org != "" {
		endpoint = "/orgs/" + url.PathEscape(c.org) + "/repos"
	}
	params := url.Values{
		"page":     {strconv.Itoa(page)},
		"per_page": {strconv.Itoa(limit)},
		"sort":     {"updated"},
	}
	var response []repositoryResponse
	headers, err := c.getWithHeaders(ctx, endpoint, params, &response)
	if err != nil {
		return nil, "", err
	}
	needle := strings.ToLower(strings.TrimSpace(search))
	items := make([]sohaapi.SourceRepository, 0, len(response))
	for _, repo := range response {
		if needle != "" && !strings.Contains(strings.ToLower(repo.Name), needle) && !strings.Contains(strings.ToLower(repo.FullName), needle) {
			continue
		}
		items = append(items, sohaapi.SourceRepository{
			ID:            strconv.FormatInt(repo.ID, 10),
			Name:          repo.Name,
			FullName:      repo.FullName,
			Namespace:     repo.Owner.Login,
			WebURL:        repo.HTMLURL,
			DefaultBranch: repo.DefaultBranch,
			Archived:      repo.Archived,
		})
	}
	return items, parseNextPage(headers.Get("Link")), nil
}

func (c *Client) ListRepositoryBranches(ctx context.Context, repositoryID, search string, limit int) ([]sohaapi.SourceBranch, error) {
	owner, repo, defaultBranch, err := c.resolveRepoFullName(ctx, repositoryID, true)
	if err != nil {
		return nil, err
	}
	if limit < 1 || limit > 100 {
		limit = 50
	}
	params := url.Values{"per_page": {strconv.Itoa(limit)}}
	var response []branchResponse
	if _, err := c.getWithHeaders(ctx, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo)+"/branches", params, &response); err != nil {
		return nil, err
	}
	needle := strings.ToLower(strings.TrimSpace(search))
	items := make([]sohaapi.SourceBranch, 0, len(response))
	for _, branch := range response {
		if needle != "" && !strings.Contains(strings.ToLower(branch.Name), needle) {
			continue
		}
		items = append(items, sohaapi.SourceBranch{
			Name:          branch.Name,
			CommitID:      branch.Commit.SHA,
			DefaultBranch: defaultBranch != "" && branch.Name == defaultBranch,
		})
	}
	return items, nil
}

func (c *Client) ListRepositoryTags(ctx context.Context, repositoryID, search string, limit int) ([]sohaapi.SourceTag, error) {
	owner, repo, _, err := c.resolveRepoFullName(ctx, repositoryID, false)
	if err != nil {
		return nil, err
	}
	if limit < 1 || limit > 100 {
		limit = 50
	}
	params := url.Values{"per_page": {strconv.Itoa(limit)}}
	var response []branchResponse
	if _, err := c.getWithHeaders(ctx, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo)+"/tags", params, &response); err != nil {
		return nil, err
	}
	needle := strings.ToLower(strings.TrimSpace(search))
	items := make([]sohaapi.SourceTag, 0, len(response))
	for _, tag := range response {
		if needle != "" && !strings.Contains(strings.ToLower(tag.Name), needle) {
			continue
		}
		items = append(items, sohaapi.SourceTag{Name: tag.Name, CommitID: tag.Commit.SHA})
	}
	return items, nil
}

func (c *Client) ListRepositoryCommits(ctx context.Context, repositoryID, ref, search string, page, limit int) (sohaapi.SourceCommitListEnvelope, error) {
	owner, repo, _, err := c.resolveRepoFullName(ctx, repositoryID, false)
	if err != nil {
		return sohaapi.SourceCommitListEnvelope{}, err
	}
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 50
	}
	params := url.Values{
		"page":     {strconv.Itoa(page)},
		"per_page": {strconv.Itoa(limit + 1)},
	}
	if value := strings.TrimSpace(ref); value != "" {
		params.Set("sha", value)
	}
	var response []commitItemResponse
	if _, err := c.getWithHeaders(ctx, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo)+"/commits", params, &response); err != nil {
		return sohaapi.SourceCommitListEnvelope{}, err
	}
	hasMore := len(response) > limit
	if hasMore {
		response = response[:limit]
	}
	needle := strings.ToLower(strings.TrimSpace(search))
	items := make([]sohaapi.SourceCommit, 0, len(response))
	for _, item := range response {
		message := item.Commit.Message
		title, _, _ := strings.Cut(message, "\n")
		title = strings.TrimSpace(title)
		if needle != "" && !strings.Contains(strings.ToLower(message), needle) && !strings.Contains(strings.ToLower(item.SHA), needle) && !strings.Contains(strings.ToLower(item.Commit.Author.Name), needle) {
			continue
		}
		shortID := item.SHA
		if len(shortID) > 8 {
			shortID = shortID[:8]
		}
		committedAt := item.Commit.Committer.Date
		if committedAt.IsZero() {
			committedAt = item.Commit.Author.Date
		}
		items = append(items, sohaapi.SourceCommit{
			ID: item.SHA, ShortID: shortID, Title: title, Message: message,
			AuthorName: item.Commit.Author.Name, AuthorEmail: openapi_types.Email(item.Commit.Author.Email),
			CommittedAt: committedAt, WebURL: item.HTMLURL,
		})
	}
	return sohaapi.SourceCommitListEnvelope{Items: items, Page: page, Limit: limit, HasMore: hasMore}, nil
}

func (c *Client) GetRepositoryFile(ctx context.Context, repositoryID, ref, filePath string) (sohaapi.SourceFile, error) {
	owner, repo, _, err := c.resolveRepoFullName(ctx, repositoryID, false)
	if err != nil {
		return sohaapi.SourceFile{}, err
	}
	ref = strings.TrimSpace(ref)
	filePath = strings.TrimLeft(strings.TrimSpace(filePath), "/")
	if ref == "" || filePath == "" {
		return sohaapi.SourceFile{}, fmt.Errorf("%w: github ref and path are required", apperrors.ErrInvalidArgument)
	}
	params := url.Values{"ref": {ref}}
	var response contentResponse
	if _, err := c.getWithHeaders(ctx, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo)+"/contents/"+escapePathSegments(filePath), params, &response); err != nil {
		return sohaapi.SourceFile{}, err
	}
	if response.Encoding != "base64" {
		return sohaapi.SourceFile{}, fmt.Errorf("unsupported github file encoding %q", response.Encoding)
	}
	cleaned := strings.NewReplacer("\n", "", "\r", "").Replace(response.Content)
	return sohaapi.SourceFile{
		RepositoryID: repositoryID,
		Path:         response.Path,
		Ref:          ref,
		BlobID:       response.SHA,
		Encoding:     sohaapi.SourceFileEncodingBase64,
		Content:      cleaned,
		SizeBytes:    response.Size,
	}, nil
}

func escapePathSegments(filePath string) string {
	parts := strings.Split(filePath, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}
