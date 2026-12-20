package gitea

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
	data, err := c.readBounded(ctx, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo), nil, 64<<10)
	if err != nil {
		return nil, err
	}
	var detail repositoryResponse
	if err := json.Unmarshal(data, &detail); err != nil {
		return nil, fmt.Errorf("%w: invalid gitea repository metadata", apperrors.ErrClusterUnready)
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
		data, err := c.readBounded(ctx, base+"/branches/"+url.PathEscape(ref), nil, 256<<10)
		if err != nil {
			return "", err
		}
		var result branchResponse
		if err := json.Unmarshal(data, &result); err != nil {
			return "", fmt.Errorf("%w: invalid gitea branch metadata", apperrors.ErrClusterUnready)
		}
		return result.Commit.ID, nil
	case "tag":
		data, err := c.readBounded(ctx, base+"/tags/"+url.PathEscape(ref), nil, 256<<10)
		if err != nil {
			return "", err
		}
		var result tagResponse
		if err := json.Unmarshal(data, &result); err != nil {
			return "", fmt.Errorf("%w: invalid gitea tag metadata", apperrors.ErrClusterUnready)
		}
		return result.Commit.SHA, nil
	case "commit":
		data, err := c.readBounded(ctx, base+"/git/commits/"+url.PathEscape(ref), nil, 256<<10)
		if err != nil {
			return "", err
		}
		var result struct {
			SHA string `json:"sha"`
		}
		if err := json.Unmarshal(data, &result); err != nil {
			return "", fmt.Errorf("%w: invalid gitea commit metadata", apperrors.ErrClusterUnready)
		}
		return result.SHA, nil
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
	return c.readBounded(ctx, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo)+"/raw/"+url.PathEscape(commit)+"/"+escapePathSegments(filePath), nil, limit)
}
