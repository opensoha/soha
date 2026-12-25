package pipelinewebhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	domainbuild "github.com/opensoha/soha/internal/domain/build"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

var (
	_            domainbuild.PipelineProvider = (*Client)(nil)
	runIDPattern                              = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)
)

type Client struct {
	baseURL       string
	token         string
	signingSecret string
	dispatchPath  string
	statusPath    string
	cancelPath    string
	lookupPath    string
	http          *http.Client
	enabled       bool
	now           func() time.Time
}

type Options struct {
	HTTPClient    *http.Client
	BaseURL       string
	Token         string
	SigningSecret string
	DispatchPath  string
	StatusPath    string
	CancelPath    string
	LookupPath    string
	Timeout       time.Duration
	Enabled       bool
}

func NewWithOptions(options Options) *Client {
	timeout := options.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	client := options.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	return &Client{
		baseURL:       strings.TrimRight(strings.TrimSpace(options.BaseURL), "/"),
		token:         strings.TrimSpace(options.Token),
		signingSecret: strings.TrimSpace(options.SigningSecret),
		dispatchPath:  defaultPath(options.DispatchPath, "/pipelines"),
		statusPath:    defaultPath(options.StatusPath, "/pipelines/{runId}"),
		cancelPath:    defaultPath(options.CancelPath, "/pipelines/{runId}/cancel"),
		lookupPath:    defaultPath(options.LookupPath, "/pipelines/lookup"),
		http:          client,
		enabled:       options.Enabled,
		now:           time.Now,
	}
}

func defaultPath(value, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	return value
}

func (c *Client) validateConfigured() error {
	if !c.enabled {
		return fmt.Errorf("%w: webhook pipeline integration is disabled", apperrors.ErrAccessDenied)
	}
	if c.baseURL == "" {
		return fmt.Errorf("%w: webhook pipeline base_url is required", apperrors.ErrInvalidArgument)
	}
	if c.token == "" && c.signingSecret == "" {
		return fmt.Errorf("%w: webhook pipeline requires token or signing_secret", apperrors.ErrInvalidArgument)
	}
	return nil
}

func (c *Client) noRedirectClient() *http.Client {
	client := *c.http
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &client
}

func (c *Client) doRequest(ctx context.Context, method, path string, query url.Values, body []byte) ([]byte, int, error) {
	if err := c.validateConfigured(); err != nil {
		return nil, 0, err
	}
	target := c.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: invalid webhook pipeline endpoint", apperrors.ErrInvalidArgument)
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.ContentLength = int64(len(body))
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if c.signingSecret != "" {
		ts := strconv.FormatInt(c.now().UTC().Unix(), 10)
		mac := hmac.New(sha256.New, []byte(c.signingSecret))
		_, _ = mac.Write([]byte(ts + "."))
		_, _ = mac.Write(body)
		req.Header.Set("X-Soha-Timestamp", ts)
		req.Header.Set("X-Soha-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	resp, err := c.noRedirectClient().Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: webhook pipeline request failed", apperrors.ErrClusterUnready)
	}
	defer func() { _ = resp.Body.Close() }()
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if readErr != nil || len(data) > 1<<20 {
		return nil, resp.StatusCode, fmt.Errorf("%w: incomplete or oversized webhook pipeline response", apperrors.ErrClusterUnready)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return data, resp.StatusCode, fmt.Errorf("%w: webhook pipeline status %d", apperrors.ErrClusterUnready, resp.StatusCode)
	}
	return data, resp.StatusCode, nil
}

func (c *Client) TestConnection(ctx context.Context) error {
	_, _, err := c.doRequest(ctx, http.MethodGet, "/health", nil, nil)
	return err
}

func (c *Client) ResolvePipelineTag(_ context.Context, _ string, tag string) (string, error) {
	if tag == "" || len(tag) > 255 || strings.ContainsFunc(tag, unicode.IsControl) {
		return "", fmt.Errorf("%w: invalid pipeline tag", apperrors.ErrInvalidArgument)
	}
	return tag, nil
}

type dispatchPayload struct {
	TaskID            string            `json:"taskId"`
	RepositoryID      string            `json:"repositoryId"`
	RepositoryURL     string            `json:"repositoryUrl"`
	ProviderProjectID string            `json:"providerProjectId"`
	PipelineTag       string            `json:"pipelineTag"`
	ArtifactJob       string            `json:"artifactJob"`
	RegistryID        string            `json:"registryId"`
	SourceCommit      string            `json:"sourceCommit"`
	PipelineCommit    string            `json:"pipelineCommit"`
	Image             string            `json:"image"`
	Variables         map[string]string `json:"variables,omitempty"`
}

type runPayload struct {
	Found         bool                                    `json:"found"`
	RunID         string                                  `json:"runId"`
	URL           string                                  `json:"url"`
	Status        string                                  `json:"status"`
	StopConfirmed bool                                    `json:"stopConfirmed"`
	ArtifactJobID string                                  `json:"artifactJobId"`
	Artifact      *sohaapi.ExternalPipelineArtifactReport `json:"artifact,omitempty"`
}

func (c *Client) StartPipeline(ctx context.Context, request domainbuild.PipelineRequest) (sohaapi.ExternalPipelineRun, error) {
	body, err := json.Marshal(dispatchPayload{
		TaskID:            request.TaskID,
		RepositoryID:      request.Spec.RepositoryID,
		RepositoryURL:     request.Spec.RepositoryURL,
		ProviderProjectID: request.Spec.ProviderProjectID,
		PipelineTag:       request.Spec.Configuration.PipelineTag,
		ArtifactJob:       request.Spec.Configuration.ArtifactJob,
		RegistryID:        request.Spec.Configuration.RegistryID,
		SourceCommit:      request.Spec.SourceCommit,
		PipelineCommit:    request.Spec.PipelineCommit,
		Image:             request.Image,
		Variables:         request.Variables,
	})
	if err != nil {
		return sohaapi.ExternalPipelineRun{Status: "invalid_request", StopConfirmed: true}, err
	}
	data, status, err := c.doRequest(ctx, http.MethodPost, c.dispatchPath, nil, body)
	if err != nil {
		return sohaapi.ExternalPipelineRun{
			Status:        "dispatch_unknown",
			StopConfirmed: status == 400 || status == 401 || status == 403 || status == 404 || status == 405 || status == 422,
		}, err
	}
	var resp runPayload
	if json.Unmarshal(data, &resp) != nil || !runIDPattern.MatchString(resp.RunID) {
		return sohaapi.ExternalPipelineRun{Status: "dispatch_unknown"}, fmt.Errorf("%w: invalid webhook pipeline dispatch response", apperrors.ErrClusterUnready)
	}
	runStatus := strings.TrimSpace(resp.Status)
	if runStatus == "" {
		runStatus = "queued"
	}
	return sohaapi.ExternalPipelineRun{
		RunID:          resp.RunID,
		URL:            resp.URL,
		Status:         runStatus,
		PipelineCommit: request.Spec.PipelineCommit,
		StopConfirmed:  resp.StopConfirmed,
	}, nil
}

func (c *Client) FindPipeline(ctx context.Context, request domainbuild.PipelineRequest) (sohaapi.ExternalPipelineRun, error) {
	data, status, err := c.doRequest(ctx, http.MethodGet, c.lookupPath, url.Values{"taskId": {request.TaskID}}, nil)
	if err != nil {
		if status == http.StatusNotFound {
			return sohaapi.ExternalPipelineRun{Status: "dispatch_unknown"}, nil
		}
		return sohaapi.ExternalPipelineRun{}, err
	}
	var resp runPayload
	if err := json.Unmarshal(data, &resp); err != nil {
		return sohaapi.ExternalPipelineRun{}, fmt.Errorf("%w: invalid webhook pipeline lookup response", apperrors.ErrClusterUnready)
	}
	if !resp.Found || resp.RunID == "" {
		return sohaapi.ExternalPipelineRun{Status: "dispatch_unknown"}, nil
	}
	if !runIDPattern.MatchString(resp.RunID) {
		return sohaapi.ExternalPipelineRun{}, fmt.Errorf("%w: invalid webhook pipeline runId", apperrors.ErrConflict)
	}
	runStatus := strings.TrimSpace(resp.Status)
	if runStatus == "" {
		runStatus = "running"
	}
	return sohaapi.ExternalPipelineRun{
		RunID:          resp.RunID,
		URL:            resp.URL,
		Status:         runStatus,
		PipelineCommit: request.Spec.PipelineCommit,
		StopConfirmed:  resp.StopConfirmed,
	}, nil
}

func formatRunPath(template, runID string) string {
	return strings.ReplaceAll(template, "{runId}", url.PathEscape(runID))
}

func (c *Client) InspectPipeline(ctx context.Context, request domainbuild.PipelineRequest, runID string, stop bool) (domainbuild.PipelineInspection, error) {
	result := domainbuild.PipelineInspection{Run: sohaapi.ExternalPipelineRun{RunID: runID, Status: "unknown"}}
	if !runIDPattern.MatchString(runID) {
		return result, apperrors.ErrInvalidArgument
	}
	data, _, err := c.doRequest(ctx, http.MethodGet, formatRunPath(c.statusPath, runID), nil, nil)
	if err != nil {
		return result, err
	}
	var resp runPayload
	if err := json.Unmarshal(data, &resp); err != nil {
		return result, fmt.Errorf("%w: invalid webhook pipeline status response", apperrors.ErrClusterUnready)
	}
	if resp.RunID != runID {
		result.Run.Status = "identity_mismatch"
		return result, fmt.Errorf("%w: webhook pipeline runId mismatch", apperrors.ErrConflict)
	}
	runStatus := strings.TrimSpace(resp.Status)
	if runStatus == "" {
		runStatus = "unknown"
	}
	result.Run = sohaapi.ExternalPipelineRun{
		RunID:          resp.RunID,
		URL:            resp.URL,
		Status:         runStatus,
		PipelineCommit: request.Spec.PipelineCommit,
		StopConfirmed:  resp.StopConfirmed,
	}
	if stop && !result.Run.StopConfirmed {
		_, _, cancelErr := c.doRequest(ctx, http.MethodPost, formatRunPath(c.cancelPath, runID), nil, []byte("{}"))
		return result, cancelErr
	}
	if stop || !result.Run.StopConfirmed || result.Run.Status != "success" {
		return result, nil
	}
	return attachPipelineArtifact(result, request, resp)
}

func attachPipelineArtifact(result domainbuild.PipelineInspection, request domainbuild.PipelineRequest, resp runPayload) (domainbuild.PipelineInspection, error) {
	if resp.Artifact == nil {
		return result, fmt.Errorf("%w: webhook pipeline artifact report is missing", apperrors.ErrConflict)
	}
	report := *resp.Artifact
	if report.Version != 1 || report.TaskID != request.TaskID || report.PipelineID != result.Run.RunID || report.SourceCommit != request.Spec.SourceCommit || report.PipelineCommit != request.Spec.PipelineCommit || report.Image != request.Image {
		return result, fmt.Errorf("%w: webhook pipeline artifact does not match the frozen task", apperrors.ErrConflict)
	}
	if resp.ArtifactJobID != "" && report.JobID != resp.ArtifactJobID {
		return result, fmt.Errorf("%w: webhook pipeline artifact jobId mismatch", apperrors.ErrConflict)
	}
	if len(report.ImageDigest) != 71 || report.ImageDigest[:7] != "sha256:" {
		return result, fmt.Errorf("%w: webhook pipeline image requires a SHA-256 digest", apperrors.ErrConflict)
	}
	if _, err := hex.DecodeString(report.ImageDigest[7:]); err != nil {
		return result, fmt.Errorf("%w: invalid webhook pipeline image digest", apperrors.ErrConflict)
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		return result, err
	}
	sum := sha256.Sum256(encoded)
	result.Run.ArtifactDigest = "sha256:" + hex.EncodeToString(sum[:])
	result.Run.ArtifactJobID = report.JobID
	result.Artifact = encoded
	result.ImageDigest = report.ImageDigest
	return result, nil
}
