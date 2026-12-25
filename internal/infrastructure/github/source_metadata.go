package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	domainapp "github.com/opensoha/soha/internal/domain/application"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

var _ domainapp.SourceMetadataReader = (*Client)(nil)

func (c *Client) RepositoryCloneURLs(ctx context.Context, repositoryID string) ([]string, error) {
	owner, repo, _, err := c.resolveRepoFullName(ctx, repositoryID, false)
	if err != nil {
		return nil, err
	}
	data, _, err := c.readBounded(ctx, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo), nil, "", 64<<10)
	if err != nil {
		return nil, err
	}
	var detail repositoryResponse
	if err := json.Unmarshal(data, &detail); err != nil {
		return nil, fmt.Errorf("%w: invalid github repository metadata", apperrors.ErrClusterUnready)
	}
	return []string{detail.CloneURL, detail.SSHURL}, nil
}

func (c *Client) ResolveRepositoryRef(ctx context.Context, repositoryID, refType, ref string) (string, error) {
	owner, repo, _, err := c.resolveRepoFullName(ctx, repositoryID, false)
	if err != nil {
		return "", err
	}
	ref = strings.TrimSpace(ref)
	base := "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo)
	switch refType {
	case "branch":
		data, _, err := c.readBounded(ctx, base+"/branches/"+url.PathEscape(ref), nil, "", 256<<10)
		if err != nil {
			return "", err
		}
		var result branchResponse
		if err := json.Unmarshal(data, &result); err != nil {
			return "", fmt.Errorf("%w: invalid github branch metadata", apperrors.ErrClusterUnready)
		}
		return result.Commit.SHA, nil
	case "tag":
		data, _, err := c.readBounded(ctx, base+"/git/ref/tags/"+escapePathSegments(ref), nil, "", 256<<10)
		if err != nil {
			return "", err
		}
		var gitRef struct {
			Object struct {
				Type string `json:"type"`
				SHA  string `json:"sha"`
			} `json:"object"`
		}
		if err := json.Unmarshal(data, &gitRef); err != nil {
			return "", fmt.Errorf("%w: invalid github tag metadata", apperrors.ErrClusterUnready)
		}
		if gitRef.Object.Type == "tag" && gitRef.Object.SHA != "" {
			tagData, _, err := c.readBounded(ctx, base+"/git/tags/"+url.PathEscape(gitRef.Object.SHA), nil, "", 256<<10)
			if err != nil {
				return "", err
			}
			var annotated struct {
				Object struct {
					SHA string `json:"sha"`
				} `json:"object"`
			}
			if err := json.Unmarshal(tagData, &annotated); err != nil {
				return "", fmt.Errorf("%w: invalid github annotated tag", apperrors.ErrClusterUnready)
			}
			return annotated.Object.SHA, nil
		}
		return gitRef.Object.SHA, nil
	case "commit":
		data, _, err := c.readBounded(ctx, base+"/commits/"+url.PathEscape(ref), nil, "", 256<<10)
		if err != nil {
			return "", err
		}
		var commit struct {
			SHA string `json:"sha"`
		}
		if err := json.Unmarshal(data, &commit); err != nil {
			return "", fmt.Errorf("%w: invalid github commit metadata", apperrors.ErrClusterUnready)
		}
		return commit.SHA, nil
	default:
		return "", fmt.Errorf("%w: unsupported reference type", apperrors.ErrInvalidArgument)
	}
}

func (c *Client) ReadRepositoryFile(ctx context.Context, repositoryID, commit, filePath string, limit int64) ([]byte, error) {
	owner, repo, _, err := c.resolveRepoFullName(ctx, repositoryID, false)
	if err != nil {
		return nil, err
	}
	filePath = strings.TrimLeft(strings.TrimSpace(filePath), "/")
	data, _, err := c.readBounded(ctx, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo)+"/contents/"+escapePathSegments(filePath), url.Values{"ref": {commit}}, "application/vnd.github.raw+json", limit)
	return data, err
}
