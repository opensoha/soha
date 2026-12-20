package gitea

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/opensoha/soha/internal/platform/apperrors"
)

var numericIDPattern = regexp.MustCompile(`^[1-9][0-9]*$`)

type Client struct {
	baseURL string
	token   string
	org     string
	perPage int
	http    *http.Client
	enabled bool
}

type Options struct {
	HTTPClient *http.Client
	BaseURL    string
	Token      string
	Org        string
	PerPage    int
	Timeout    time.Duration
	Enabled    bool
}

func NewWithOptions(options Options) *Client {
	timeout := options.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	perPage := options.PerPage
	if perPage <= 0 {
		perPage = 50
	}
	baseURL := strings.TrimRight(strings.TrimSpace(options.BaseURL), "/")
	if baseURL != "" && !strings.HasSuffix(baseURL, "/api/v1") {
		baseURL += "/api/v1"
	}
	client := options.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	return &Client{
		baseURL: baseURL,
		token:   strings.TrimSpace(options.Token),
		org:     strings.TrimSpace(options.Org),
		perPage: perPage,
		http:    client,
		enabled: options.Enabled,
	}
}

func (c *Client) validateConfigured() error {
	if !c.enabled {
		return fmt.Errorf("%w: gitea integration is disabled", apperrors.ErrAccessDenied)
	}
	if c.baseURL == "" || c.token == "" {
		return fmt.Errorf("%w: gitea integration is not configured", apperrors.ErrInvalidArgument)
	}
	return nil
}

func (c *Client) noRedirectClient() *http.Client {
	client := *c.http
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &client
}

func (c *Client) request(ctx context.Context, path string, params url.Values) (*http.Request, error) {
	target := c.baseURL + path
	if encoded := params.Encode(); encoded != "" {
		target += "?" + encoded
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid gitea endpoint", apperrors.ErrInvalidArgument)
	}
	req.Header.Set("Authorization", "token "+c.token)
	req.Header.Set("Accept", "application/json")
	return req, nil
}

func (c *Client) get(ctx context.Context, path string, params url.Values, out any) error {
	if err := c.validateConfigured(); err != nil {
		return err
	}
	req, err := c.request(ctx, path, params)
	if err != nil {
		return err
	}
	resp, err := c.noRedirectClient().Do(req)
	if err != nil {
		return wrapTransportError(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if err := statusError(resp.StatusCode); err != nil {
		return err
	}
	if out != nil {
		if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out); err != nil {
			return fmt.Errorf("decode gitea response: %w", err)
		}
	}
	return nil
}

func (c *Client) readBounded(ctx context.Context, path string, params url.Values, limit int64) ([]byte, error) {
	if err := c.validateConfigured(); err != nil {
		return nil, err
	}
	if limit < 1 || limit > 4<<20 {
		return nil, fmt.Errorf("%w: invalid read limit", apperrors.ErrInvalidArgument)
	}
	req, err := c.request(ctx, path, params)
	if err != nil {
		return nil, err
	}
	resp, err := c.noRedirectClient().Do(req)
	if err != nil {
		return nil, wrapTransportError(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if err := statusError(resp.StatusCode); err != nil {
		return nil, err
	}
	if resp.ContentLength > limit {
		return nil, fmt.Errorf("%w: gitea response exceeds limit", apperrors.ErrConflict)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("%w: gitea response interrupted", apperrors.ErrClusterUnready)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%w: gitea response exceeds limit", apperrors.ErrConflict)
	}
	return data, nil
}

func wrapTransportError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var networkError net.Error
	if errors.As(err, &networkError) && networkError.Timeout() {
		return context.DeadlineExceeded
	}
	return fmt.Errorf("%w: gitea provider request failed", apperrors.ErrClusterUnready)
}

func statusError(code int) error {
	switch {
	case code >= 200 && code < 300:
		return nil
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return apperrors.ErrAccessDenied
	case code == http.StatusNotFound:
		return apperrors.ErrNotFound
	default:
		return fmt.Errorf("%w: gitea provider status %d", apperrors.ErrClusterUnready, code)
	}
}

func splitOwnerRepo(fullName string) (string, string, error) {
	owner, repo, ok := strings.Cut(strings.Trim(strings.TrimSpace(fullName), "/"), "/")
	if !ok || owner == "" || repo == "" || strings.Contains(repo, "/") || owner == "." || owner == ".." || repo == "." || repo == ".." {
		return "", "", fmt.Errorf("%w: invalid gitea repository identifier", apperrors.ErrInvalidArgument)
	}
	if strings.ContainsAny(owner+repo, "\\\x00\r\n") {
		return "", "", fmt.Errorf("%w: invalid gitea repository identifier", apperrors.ErrInvalidArgument)
	}
	return owner, repo, nil
}

func (c *Client) resolveRepoFullName(ctx context.Context, repositoryID string, needDefaultBranch bool) (string, string, string, error) {
	repositoryID = strings.TrimSpace(repositoryID)
	if repositoryID == "" {
		return "", "", "", fmt.Errorf("%w: gitea repository id is required", apperrors.ErrInvalidArgument)
	}
	if strings.Contains(repositoryID, "/") {
		owner, repo, err := splitOwnerRepo(repositoryID)
		if err != nil {
			return "", "", "", err
		}
		if !needDefaultBranch {
			return owner, repo, "", nil
		}
		var detail repositoryResponse
		if err := c.get(ctx, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo), nil, &detail); err != nil {
			return "", "", "", err
		}
		return owner, repo, detail.DefaultBranch, nil
	}
	if !numericIDPattern.MatchString(repositoryID) {
		return "", "", "", fmt.Errorf("%w: invalid gitea repository id", apperrors.ErrInvalidArgument)
	}
	var detail repositoryResponse
	if err := c.get(ctx, "/repositories/"+repositoryID, nil, &detail); err != nil {
		return "", "", "", err
	}
	owner, repo, err := splitOwnerRepo(detail.FullName)
	if err != nil {
		return "", "", "", err
	}
	return owner, repo, detail.DefaultBranch, nil
}

func parseCursor(cursor string) (int, error) {
	cursor = strings.TrimSpace(cursor)
	if cursor == "" {
		return 1, nil
	}
	page, err := strconv.Atoi(cursor)
	if err != nil || page < 1 {
		return 0, fmt.Errorf("%w: gitea cursor must be a positive page number", apperrors.ErrInvalidArgument)
	}
	return page, nil
}

type repositoryResponse struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	FullName      string `json:"full_name"`
	DefaultBranch string `json:"default_branch"`
	HTMLURL       string `json:"html_url"`
	CloneURL      string `json:"clone_url"`
	SSHURL        string `json:"ssh_url"`
	Archived      bool   `json:"archived"`
	Owner         struct {
		Login string `json:"login"`
	} `json:"owner"`
}

type branchResponse struct {
	Name   string `json:"name"`
	Commit struct {
		ID string `json:"id"`
	} `json:"commit"`
}

type tagResponse struct {
	Name   string `json:"name"`
	Commit struct {
		SHA string `json:"sha"`
	} `json:"commit"`
}

type commitItemResponse struct {
	SHA     string `json:"sha"`
	HTMLURL string `json:"html_url"`
	Commit  struct {
		Message string `json:"message"`
		Author  struct {
			Name  string    `json:"name"`
			Email string    `json:"email"`
			Date  time.Time `json:"date"`
		} `json:"author"`
		Committer struct {
			Date time.Time `json:"date"`
		} `json:"committer"`
	} `json:"commit"`
}

type contentResponse struct {
	Encoding string `json:"encoding"`
	Size     int64  `json:"size"`
	Path     string `json:"path"`
	SHA      string `json:"sha"`
	Content  string `json:"content"`
}
