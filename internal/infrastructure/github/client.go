package github

import (
	"bytes"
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
	"github.com/opensoha/soha/internal/platform/netguard"
)

const defaultBaseURL = "https://api.github.com"

var numericIDPattern = regexp.MustCompile(`^[1-9][0-9]*$`)

type Client struct {
	baseURL            string
	token              string
	org                string
	perPage            int
	http               *http.Client
	artifactRedirect   *http.Client
	enabled            bool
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
	if baseURL == "" {
		baseURL = defaultBaseURL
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
		return fmt.Errorf("%w: github integration is disabled", apperrors.ErrAccessDenied)
	}
	if c.baseURL == "" || c.token == "" {
		return fmt.Errorf("%w: github integration is not configured", apperrors.ErrInvalidArgument)
	}
	return nil
}

func (c *Client) noRedirectClient() *http.Client {
	client := *c.http
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &client
}

func (c *Client) request(ctx context.Context, method, path string, params url.Values, body io.Reader, accept string) (*http.Request, error) {
	target := c.baseURL + path
	if encoded := params.Encode(); encoded != "" {
		target += "?" + encoded
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid github endpoint", apperrors.ErrInvalidArgument)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if accept == "" {
		accept = "application/vnd.github+json"
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "OpenSoha")
	return req, nil
}

func (c *Client) getWithHeaders(ctx context.Context, path string, params url.Values, out any) (http.Header, error) {
	if err := c.validateConfigured(); err != nil {
		return nil, err
	}
	req, err := c.request(ctx, http.MethodGet, path, params, nil, "")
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
	if out != nil {
		if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out); err != nil {
			return nil, fmt.Errorf("decode github response: %w", err)
		}
	}
	return resp.Header.Clone(), nil
}

func (c *Client) readBounded(ctx context.Context, path string, params url.Values, accept string, limit int64) ([]byte, http.Header, error) {
	if err := c.validateConfigured(); err != nil {
		return nil, nil, err
	}
	if limit < 1 || limit > 4<<20 {
		return nil, nil, fmt.Errorf("%w: invalid read limit", apperrors.ErrInvalidArgument)
	}
	req, err := c.request(ctx, http.MethodGet, path, params, nil, accept)
	if err != nil {
		return nil, nil, err
	}
	resp, err := c.noRedirectClient().Do(req)
	if err != nil {
		return nil, nil, wrapTransportError(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if err := statusError(resp.StatusCode); err != nil {
		return nil, resp.Header.Clone(), err
	}
	if resp.ContentLength > limit {
		return nil, resp.Header.Clone(), fmt.Errorf("%w: github response exceeds limit", apperrors.ErrConflict)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, resp.Header.Clone(), fmt.Errorf("%w: github response interrupted", apperrors.ErrClusterUnready)
	}
	if int64(len(data)) > limit {
		return nil, resp.Header.Clone(), fmt.Errorf("%w: github response exceeds limit", apperrors.ErrConflict)
	}
	return data, resp.Header.Clone(), nil
}

func (c *Client) readBoundedRedirect(ctx context.Context, path string, params url.Values, accept string, limit int64) ([]byte, http.Header, error) {
	if err := c.validateConfigured(); err != nil {
		return nil, nil, err
	}
	if limit < 1 || limit > 4<<20 {
		return nil, nil, fmt.Errorf("%w: invalid read limit", apperrors.ErrInvalidArgument)
	}
	req, err := c.request(ctx, http.MethodGet, path, params, nil, accept)
	if err != nil {
		return nil, nil, err
	}
	resp, err := c.noRedirectClient().Do(req)
	if err != nil {
		return nil, nil, wrapTransportError(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusFound || resp.StatusCode == http.StatusTemporaryRedirect {
		location := strings.TrimSpace(resp.Header.Get("Location"))
		target, err := validateArtifactRedirectURL(location)
		if err != nil {
			return nil, resp.Header.Clone(), err
		}
		return c.fetchArtifactBlob(ctx, target, limit)
	}
	if err := statusError(resp.StatusCode); err != nil {
		return nil, resp.Header.Clone(), err
	}
	return readLimitedBody(resp, limit)
}

func validateArtifactRedirectURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" {
		return nil, fmt.Errorf("%w: unsafe github artifact redirect target", apperrors.ErrClusterUnready)
	}
	if ip := net.ParseIP(parsed.Hostname()); ip != nil && netguard.BlockedOutboundIP(ip) {
		return nil, fmt.Errorf("%w: github artifact redirect resolved to blocked address", apperrors.ErrClusterUnready)
	}
	return parsed, nil
}

func (c *Client) fetchArtifactBlob(ctx context.Context, target *url.URL, limit int64) ([]byte, http.Header, error) {
	client := c.artifactRedirect
	if client == nil {
		timeout := c.http.Timeout
		if timeout <= 0 {
			timeout = 10 * time.Second
		}
		client = &http.Client{
			Timeout: timeout,
			Transport: &http.Transport{
				Proxy:                 nil,
				TLSHandshakeTimeout:   10 * time.Second,
				ResponseHeaderTimeout: 30 * time.Second,
				IdleConnTimeout:       90 * time.Second,
				DialContext:           dialPublicAddress,
			},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	}
	// Never forward GitHub Authorization or API headers to the signed blob origin.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: invalid github artifact redirect target", apperrors.ErrClusterUnready)
	}
	req.Header.Set("User-Agent", "OpenSoha")
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, wrapTransportError(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if err := statusError(resp.StatusCode); err != nil {
		return nil, resp.Header.Clone(), err
	}
	return readLimitedBody(resp, limit)
}

func readLimitedBody(resp *http.Response, limit int64) ([]byte, http.Header, error) {
	if resp.ContentLength > limit {
		return nil, resp.Header.Clone(), fmt.Errorf("%w: github response exceeds limit", apperrors.ErrConflict)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, resp.Header.Clone(), fmt.Errorf("%w: github response interrupted", apperrors.ErrClusterUnready)
	}
	if int64(len(data)) > limit {
		return nil, resp.Header.Clone(), fmt.Errorf("%w: github response exceeds limit", apperrors.ErrConflict)
	}
	return data, resp.Header.Clone(), nil
}

func dialPublicAddress(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	addresses, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(addresses) == 0 {
		return nil, fmt.Errorf("github artifact host did not resolve")
	}
	for _, addr := range addresses {
		if netguard.BlockedOutboundIP(addr.IP) {
			return nil, fmt.Errorf("github artifact host resolved to a private or reserved address")
		}
	}
	var dialer net.Dialer
	return dialer.DialContext(ctx, network, net.JoinHostPort(addresses[0].IP.String(), port))
}

func (c *Client) writeJSON(ctx context.Context, method, path string, payload any) ([]byte, int, error) {
	if err := c.validateConfigured(); err != nil {
		return nil, 0, err
	}
	var encoded []byte
	var err error
	if payload != nil {
		encoded, err = json.Marshal(payload)
		if err != nil {
			return nil, 0, err
		}
	}
	req, err := c.request(ctx, method, path, nil, bytes.NewReader(encoded), "")
	if err != nil {
		return nil, 0, err
	}
	if payload != nil {
		req.ContentLength = int64(len(encoded))
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.noRedirectClient().Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: github request outcome is unknown", apperrors.ErrClusterUnready)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, resp.StatusCode, fmt.Errorf("%w: github status %d", apperrors.ErrClusterUnready, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil || len(data) > 1<<20 {
		return nil, resp.StatusCode, fmt.Errorf("%w: incomplete or oversized github response", apperrors.ErrClusterUnready)
	}
	return data, resp.StatusCode, nil
}

func wrapTransportError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var networkError net.Error
	if errors.As(err, &networkError) && networkError.Timeout() {
		return context.DeadlineExceeded
	}
	return fmt.Errorf("%w: github provider request failed", apperrors.ErrClusterUnready)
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
		return fmt.Errorf("%w: github provider status %d", apperrors.ErrClusterUnready, code)
	}
}

func splitOwnerRepo(fullName string) (string, string, error) {
	owner, repo, ok := strings.Cut(strings.Trim(strings.TrimSpace(fullName), "/"), "/")
	if !ok || owner == "" || repo == "" || strings.Contains(repo, "/") || owner == "." || owner == ".." || repo == "." || repo == ".." {
		return "", "", fmt.Errorf("%w: invalid github repository identifier", apperrors.ErrInvalidArgument)
	}
	if strings.ContainsAny(owner+repo, "\\\x00\r\n") {
		return "", "", fmt.Errorf("%w: invalid github repository identifier", apperrors.ErrInvalidArgument)
	}
	return owner, repo, nil
}

func (c *Client) resolveRepoFullName(ctx context.Context, repositoryID string, needDefaultBranch bool) (string, string, string, error) {
	repositoryID = strings.TrimSpace(repositoryID)
	if repositoryID == "" {
		return "", "", "", fmt.Errorf("%w: github repository id is required", apperrors.ErrInvalidArgument)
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
		if _, err := c.getWithHeaders(ctx, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo), nil, &detail); err != nil {
			return "", "", "", err
		}
		return owner, repo, detail.DefaultBranch, nil
	}
	if !numericIDPattern.MatchString(repositoryID) {
		return "", "", "", fmt.Errorf("%w: invalid github repository id", apperrors.ErrInvalidArgument)
	}
	var detail repositoryResponse
	if _, err := c.getWithHeaders(ctx, "/repositories/"+repositoryID, nil, &detail); err != nil {
		return "", "", "", err
	}
	owner, repo, err := splitOwnerRepo(detail.FullName)
	if err != nil {
		return "", "", "", err
	}
	return owner, repo, detail.DefaultBranch, nil
}

func parseNextPage(linkHeader string) string {
	for _, part := range strings.Split(linkHeader, ",") {
		section := strings.TrimSpace(part)
		if !strings.Contains(section, `rel="next"`) {
			continue
		}
		rawURL, _, ok := strings.Cut(section, ";")
		if !ok {
			continue
		}
		rawURL = strings.Trim(strings.TrimSpace(rawURL), "<>")
		parsed, err := url.Parse(rawURL)
		if err != nil {
			continue
		}
		if page := strings.TrimSpace(parsed.Query().Get("page")); page != "" {
			if n, err := strconv.Atoi(page); err == nil && n > 0 {
				return page
			}
		}
	}
	return ""
}

func parseCursor(cursor string) (int, error) {
	cursor = strings.TrimSpace(cursor)
	if cursor == "" {
		return 1, nil
	}
	page, err := strconv.Atoi(cursor)
	if err != nil || page < 1 {
		return 0, fmt.Errorf("%w: github cursor must be a positive page number", apperrors.ErrInvalidArgument)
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
	Name      string `json:"name"`
	Protected bool   `json:"protected"`
	Commit    struct {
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
	Type     string `json:"type"`
	Encoding string `json:"encoding"`
	Size     int64  `json:"size"`
	Path     string `json:"path"`
	SHA      string `json:"sha"`
	Content  string `json:"content"`
}
