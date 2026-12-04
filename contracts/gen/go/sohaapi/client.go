// Code generated from OpenSoha contracts. DO NOT EDIT.
package sohaapi

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const defaultUserAgent = "opensoha-contracts/0.2.5"

const (
	maxJSONResponseBytes = 10 << 20
	maxStreamErrorBytes  = 1 << 20
)

// ResponseTooLargeError reports a response body that exceeded the SDK's read limit.
type ResponseTooLargeError struct {
	StatusCode int
	Limit      int64
	RequestID  string
}

func (e *ResponseTooLargeError) Error() string {
	return fmt.Sprintf("HTTP %d response exceeds %d-byte limit", e.StatusCode, e.Limit)
}

type Client struct {
	BaseURL    string
	Token      string
	HTTPClient *http.Client
	UserAgent  string
}

type ClientOption func(*Client)

func WithBearerToken(token string) ClientOption {
	return func(c *Client) {
		c.Token = strings.TrimSpace(token)
	}
}

func WithHTTPClient(client *http.Client) ClientOption {
	return func(c *Client) {
		c.HTTPClient = client
	}
}

func WithUserAgent(userAgent string) ClientOption {
	return func(c *Client) {
		c.UserAgent = strings.TrimSpace(userAgent)
	}
}

func NewClient(baseURL string, opts ...ClientOption) *Client {
	c := &Client{
		BaseURL:   strings.TrimSpace(baseURL),
		UserAgent: defaultUserAgent,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c
}

func (c *Client) GetHealthz(ctx context.Context) (GenericObject, error) {
	var out GenericObject
	if err := c.doJSON(ctx, http.MethodGet, "/healthz", false, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) GetReadyz(ctx context.Context) (GenericObject, error) {
	var out GenericObject
	if err := c.doJSON(ctx, http.MethodGet, "/readyz", false, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) GetControlPlaneBackupConfig(ctx context.Context) (ControlPlaneBackupConfig, error) {
	var out ControlPlaneBackupConfigEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/settings/backups/config", true, nil, &out); err != nil {
		return ControlPlaneBackupConfig{}, err
	}
	return out.Data, nil
}

func (c *Client) UpdateControlPlaneBackupConfig(ctx context.Context, req ControlPlaneBackupConfigInput) (ControlPlaneBackupConfig, error) {
	var out ControlPlaneBackupConfigEnvelope
	if err := c.doJSON(ctx, http.MethodPut, "/settings/backups/config", true, req, &out); err != nil {
		return ControlPlaneBackupConfig{}, err
	}
	return out.Data, nil
}

func (c *Client) TestControlPlaneBackupConfig(ctx context.Context, req ControlPlaneBackupConfigTestInput) (ControlPlaneBackupConnectionTestResult, error) {
	var out ControlPlaneBackupConnectionTestEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/settings/backups/config/test", true, req, &out); err != nil {
		return ControlPlaneBackupConnectionTestResult{}, err
	}
	return out.Data, nil
}

func (c *Client) ListControlPlaneBackups(ctx context.Context, limit int) ([]ControlPlaneBackupRecord, error) {
	var out ControlPlaneBackupListEnvelope
	path := "/settings/backups"
	if limit > 0 {
		path += "?limit=" + strconv.Itoa(limit)
	}
	if err := c.doJSON(ctx, http.MethodGet, path, true, nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *Client) CreateControlPlaneBackup(ctx context.Context, req ControlPlaneBackupCreateInput) (ControlPlaneBackupRecord, error) {
	var out ControlPlaneBackupEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/settings/backups", true, req, &out); err != nil {
		return ControlPlaneBackupRecord{}, err
	}
	return out.Data, nil
}

func (c *Client) GetControlPlaneBackup(ctx context.Context, backupID string) (ControlPlaneBackupRecord, error) {
	var out ControlPlaneBackupEnvelope
	path := "/settings/backups/" + url.PathEscape(strings.TrimSpace(backupID))
	if err := c.doJSON(ctx, http.MethodGet, path, true, nil, &out); err != nil {
		return ControlPlaneBackupRecord{}, err
	}
	return out.Data, nil
}

func (c *Client) RestoreControlPlaneBackup(ctx context.Context, backupID string, req ControlPlaneBackupRestoreInput) (ControlPlaneBackupRestoreResult, error) {
	var out ControlPlaneBackupRestoreEnvelope
	path := "/settings/backups/" + url.PathEscape(strings.TrimSpace(backupID)) + "/restore"
	if err := c.doJSON(ctx, http.MethodPost, path, true, req, &out); err != nil {
		return ControlPlaneBackupRestoreResult{}, err
	}
	return out.Data, nil
}

func (c *Client) DeleteControlPlaneBackup(ctx context.Context, backupID string) error {
	path := "/settings/backups/" + url.PathEscape(strings.TrimSpace(backupID))
	return c.doJSON(ctx, http.MethodDelete, path, true, nil, nil)
}

func (c *Client) GetAgentProviderCatalog(ctx context.Context) (AgentProviderCatalog, error) {
	var out AgentProviderCatalogEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/ai/agent-providers/catalog", true, nil, &out); err != nil {
		return AgentProviderCatalog{}, err
	}
	return out.Data, nil
}

func (c *Client) GetAgentProviderRuntimeStatus(ctx context.Context) (AgentProviderRuntimeStatus, error) {
	var out AgentProviderRuntimeStatusEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/ai/agent-providers/runtime-status", true, nil, &out); err != nil {
		return AgentProviderRuntimeStatus{}, err
	}
	return out.Data, nil
}

func (c *Client) GetAgentProviderRegistrySnapshot(ctx context.Context, runnerID string) (AgentProviderRegistrySnapshot, error) {
	var out AgentProviderRegistrySnapshotEnvelope
	query := url.Values{"runnerId": []string{strings.TrimSpace(runnerID)}}
	path := "/ai/agent-providers/registry-snapshot?" + query.Encode()
	if err := c.doJSON(ctx, http.MethodGet, path, true, nil, &out); err != nil {
		return AgentProviderRegistrySnapshot{}, err
	}
	return out.Data, nil
}

func (c *Client) AcknowledgeAgentProviderRegistry(ctx context.Context, req AgentProviderRegistryAcknowledgement) (AgentProviderRegistryAcknowledgement, error) {
	var out AgentProviderRegistryAcknowledgementEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/ai/agent-providers/registry-acks", true, req, &out); err != nil {
		return AgentProviderRegistryAcknowledgement{}, err
	}
	return out.Data, nil
}

func (c *Client) ListKnowledgeBases(ctx context.Context) ([]KnowledgeBase, error) {
	var out KnowledgeBaseListEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/ai/knowledge-bases", true, nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *Client) GetKnowledgeBase(ctx context.Context, baseID string) (KnowledgeBase, error) {
	var out KnowledgeBaseEnvelope
	path := "/ai/knowledge-bases/" + url.PathEscape(strings.TrimSpace(baseID))
	if err := c.doJSON(ctx, http.MethodGet, path, true, nil, &out); err != nil {
		return KnowledgeBase{}, err
	}
	return out.Data, nil
}

func (c *Client) CreateKnowledgeBase(ctx context.Context, req KnowledgeBaseInput) (KnowledgeBase, error) {
	var out KnowledgeBaseEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/ai/knowledge-bases", true, req, &out); err != nil {
		return KnowledgeBase{}, err
	}
	return out.Data, nil
}

func (c *Client) UpdateKnowledgeBase(ctx context.Context, baseID string, req KnowledgeBaseInput) (KnowledgeBase, error) {
	var out KnowledgeBaseEnvelope
	path := "/ai/knowledge-bases/" + url.PathEscape(strings.TrimSpace(baseID))
	if err := c.doJSON(ctx, http.MethodPatch, path, true, req, &out); err != nil {
		return KnowledgeBase{}, err
	}
	return out.Data, nil
}

func (c *Client) DeleteKnowledgeBase(ctx context.Context, baseID string) error {
	path := "/ai/knowledge-bases/" + url.PathEscape(strings.TrimSpace(baseID))
	return c.doJSON(ctx, http.MethodDelete, path, true, nil, nil)
}

func (c *Client) ListKnowledgeSources(ctx context.Context, baseID string) ([]KnowledgeSource, error) {
	var out KnowledgeSourceListEnvelope
	path := "/ai/knowledge-bases/" + url.PathEscape(strings.TrimSpace(baseID)) + "/sources"
	if err := c.doJSON(ctx, http.MethodGet, path, true, nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *Client) CreateKnowledgeSource(ctx context.Context, baseID string, req KnowledgeSourceInput) (KnowledgeSource, error) {
	var out KnowledgeSourceEnvelope
	path := "/ai/knowledge-bases/" + url.PathEscape(strings.TrimSpace(baseID)) + "/sources"
	if err := c.doJSON(ctx, http.MethodPost, path, true, req, &out); err != nil {
		return KnowledgeSource{}, err
	}
	return out.Data, nil
}

func (c *Client) SyncKnowledgeSource(ctx context.Context, baseID, sourceID string) (KnowledgeSyncRun, error) {
	var out KnowledgeSyncRunEnvelope
	path := "/ai/knowledge-bases/" + url.PathEscape(strings.TrimSpace(baseID)) + "/sources/" + url.PathEscape(strings.TrimSpace(sourceID)) + "/sync"
	if err := c.doJSON(ctx, http.MethodPost, path, true, nil, &out); err != nil {
		return KnowledgeSyncRun{}, err
	}
	return out.Data, nil
}

func (c *Client) ListKnowledgeDocuments(ctx context.Context, baseID string, limit int) ([]KnowledgeDocument, error) {
	var out KnowledgeDocumentListEnvelope
	path := knowledgeListPath(baseID, "documents", limit)
	if err := c.doJSON(ctx, http.MethodGet, path, true, nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *Client) ListKnowledgeSyncRuns(ctx context.Context, baseID string, limit int) ([]KnowledgeSyncRun, error) {
	var out KnowledgeSyncRunListEnvelope
	path := knowledgeListPath(baseID, "sync-runs", limit)
	if err := c.doJSON(ctx, http.MethodGet, path, true, nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *Client) ListKnowledgeIndexRevisions(ctx context.Context, baseID string, limit int) ([]KnowledgeIndexRevision, error) {
	var out KnowledgeIndexRevisionListEnvelope
	path := knowledgeListPath(baseID, "index-revisions", limit)
	if err := c.doJSON(ctx, http.MethodGet, path, true, nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *Client) SearchKnowledge(ctx context.Context, req KnowledgeSearchRequest) (KnowledgeSearchResult, error) {
	var out KnowledgeSearchResultEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/ai/knowledge/search", true, req, &out); err != nil {
		return KnowledgeSearchResult{}, err
	}
	return out.Data, nil
}

func (c *Client) InspectAIContext(ctx context.Context, req AIContextBuildInput) (AIContextInspection, error) {
	var out AIContextInspectionEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/ai/context/inspect", true, req, &out); err != nil {
		return AIContextInspection{}, err
	}
	return out.Data, nil
}

func (c *Client) ListEvaluationDatasets(ctx context.Context) ([]EvaluationDataset, error) {
	var out EvaluationDatasetListEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/ai/evaluations/datasets", true, nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *Client) CreateEvaluationDataset(ctx context.Context, req EvaluationDataset) (EvaluationDataset, error) {
	var out EvaluationDatasetEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/ai/evaluations/datasets", true, req, &out); err != nil {
		return EvaluationDataset{}, err
	}
	return out.Data, nil
}

func (c *Client) ListEvaluationRuns(ctx context.Context) ([]EvaluationRun, error) {
	var out EvaluationRunListEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/ai/evaluations/runs", true, nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *Client) StartEvaluationRun(ctx context.Context, req EvaluationRun) (EvaluationRun, error) {
	var out EvaluationRunEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/ai/evaluations/runs", true, req, &out); err != nil {
		return EvaluationRun{}, err
	}
	return out.Data, nil
}

func (c *Client) GetEvaluationRun(ctx context.Context, runID string) (EvaluationRun, error) {
	var out EvaluationRunEnvelope
	path := "/ai/evaluations/runs/" + url.PathEscape(strings.TrimSpace(runID))
	if err := c.doJSON(ctx, http.MethodGet, path, true, nil, &out); err != nil {
		return EvaluationRun{}, err
	}
	return out.Data, nil
}

func (c *Client) ListEvaluationRunResults(ctx context.Context, runID string) ([]EvaluationResult, error) {
	var out EvaluationResultListEnvelope
	path := "/ai/evaluations/runs/" + url.PathEscape(strings.TrimSpace(runID)) + "/results"
	if err := c.doJSON(ctx, http.MethodGet, path, true, nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *Client) CompleteEvaluationRun(ctx context.Context, runID string, req EvaluationCompleteRunInput) (EvaluationRun, error) {
	var out EvaluationRunEnvelope
	path := "/ai/evaluations/runs/" + url.PathEscape(strings.TrimSpace(runID)) + "/complete"
	if err := c.doJSON(ctx, http.MethodPost, path, true, req, &out); err != nil {
		return EvaluationRun{}, err
	}
	return out.Data, nil
}

func knowledgeListPath(baseID, collection string, limit int) string {
	path := "/ai/knowledge-bases/" + url.PathEscape(strings.TrimSpace(baseID)) + "/" + collection
	if limit > 0 {
		path += "?limit=" + strconv.Itoa(limit)
	}
	return path
}

func (c *Client) ListAuthProviders(ctx context.Context) ([]AuthProvider, error) {
	var out AuthProviderListEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/auth/providers", false, nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *Client) GetAuthLoginOptions(ctx context.Context) (LoginOptions, error) {
	var out LoginOptionsEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/auth/login-options", false, nil, &out); err != nil {
		return LoginOptions{}, err
	}
	return out.Data, nil
}

func (c *Client) GetCLIAuthOptions(ctx context.Context) (CLIAuthOptions, error) {
	var out CLIAuthOptionsEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/auth/cli/options", false, nil, &out); err != nil {
		return CLIAuthOptions{}, err
	}
	return out.Data, nil
}

func (c *Client) CreateCLIDeviceAuthorization(ctx context.Context, req CLIDeviceAuthorizationCreateRequest) (CLIDeviceAuthorization, error) {
	var out CLIDeviceAuthorizationEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/auth/cli/device-authorizations", false, req, &out); err != nil {
		return CLIDeviceAuthorization{}, err
	}
	return out.Data, nil
}

func (c *Client) InspectCLIDeviceAuthorization(ctx context.Context, req CLIDeviceInspectRequest) (CLIDeviceConfirmation, error) {
	var out CLIDeviceConfirmationEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/auth/cli/device-authorizations/inspect", true, req, &out); err != nil {
		return CLIDeviceConfirmation{}, err
	}
	return out.Data, nil
}

func (c *Client) DecideCLIDeviceAuthorization(ctx context.Context, req CLIDeviceDecisionRequest) (CLIDeviceAuthorizationStatus, error) {
	var out CLIDeviceAuthorizationStatusEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/auth/cli/device-authorizations/decision", true, req, &out); err != nil {
		return CLIDeviceAuthorizationStatus{}, err
	}
	return out.Data, nil
}

func (c *Client) ExchangeCLIDeviceToken(ctx context.Context, req CLIDeviceTokenRequest) (AuthResult, error) {
	var out AuthResultEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/auth/cli/device-token", false, req, &out); err != nil {
		return AuthResult{}, err
	}
	return out.Data, nil
}

func (c *Client) CancelCLIDeviceAuthorization(ctx context.Context, req CLIDeviceCancelRequest) (CLIDeviceAuthorizationStatus, error) {
	var out CLIDeviceAuthorizationStatusEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/auth/cli/device-authorizations/cancel", false, req, &out); err != nil {
		return CLIDeviceAuthorizationStatus{}, err
	}
	return out.Data, nil
}

func (c *Client) CLIPasswordLogin(ctx context.Context, req PasswordLoginRequest) (AuthResult, error) {
	var out AuthResultEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/auth/cli/password", false, req, &out); err != nil {
		return AuthResult{}, err
	}
	return out.Data, nil
}

func (c *Client) RefreshCLISession(ctx context.Context, req CLIRefreshRequest) (AuthResult, error) {
	var out AuthResultEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/auth/cli/refresh", false, req, &out); err != nil {
		return AuthResult{}, err
	}
	return out.Data, nil
}

func (c *Client) GetAuthContext(ctx context.Context) (CLIAuthContext, error) {
	var out CLIAuthContextEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/auth/context", true, nil, &out); err != nil {
		return CLIAuthContext{}, err
	}
	return out.Data, nil
}

func (c *Client) LogoutCLISession(ctx context.Context, req CLILogoutRequest) error {
	return c.doJSON(ctx, http.MethodPost, "/auth/cli/logout", false, req, nil)
}

func (c *Client) ListCLISessions(ctx context.Context, params ListCLISessionsParams) (CLISessionPage, error) {
	var out CLISessionPageEnvelope
	query := url.Values{}
	if params.Limit > 0 {
		query.Set("limit", strconv.Itoa(params.Limit))
	}
	if params.Cursor != "" {
		query.Set("cursor", params.Cursor)
	}
	path := "/auth/cli/sessions"
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	if err := c.doJSON(ctx, http.MethodGet, path, true, nil, &out); err != nil {
		return CLISessionPage{}, err
	}
	return out.Data, nil
}

func (c *Client) RevokeCLISession(ctx context.Context, sessionID string) error {
	return c.doJSON(ctx, http.MethodPost, "/auth/cli/sessions/"+url.PathEscape(strings.TrimSpace(sessionID))+"/revoke", true, nil, nil)
}

func (c *Client) GetTokenRotation(ctx context.Context, requestID string) (TokenRotationRecord, error) {
	var out TokenRotationRecordEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/ai-gateway/token-rotations/"+url.PathEscape(strings.TrimSpace(requestID)), true, nil, &out); err != nil {
		return TokenRotationRecord{}, err
	}
	return out.Data, nil
}

func (c *Client) PasswordLogin(ctx context.Context, req PasswordLoginRequest) (AuthResult, error) {
	var out AuthResultEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/auth/login", false, req, &out); err != nil {
		return AuthResult{}, err
	}
	return out.Data, nil
}

func (c *Client) RefreshAuthSession(ctx context.Context, req *RefreshRequest) (AuthResult, error) {
	var out AuthResultEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/auth/refresh", false, req, &out); err != nil {
		return AuthResult{}, err
	}
	return out.Data, nil
}

func (c *Client) ExchangeOIDCCode(ctx context.Context, req OIDCExchangeRequest) (AuthResult, error) {
	var out AuthResultEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/auth/oidc/exchange", false, req, &out); err != nil {
		return AuthResult{}, err
	}
	return out.Data, nil
}

func (c *Client) GetCurrentPrincipal(ctx context.Context) (Principal, error) {
	var out PrincipalEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/auth/me", true, nil, &out); err != nil {
		return Principal{}, err
	}
	return out.Data, nil
}

func (c *Client) GetCurrentUserProfile(ctx context.Context) (UserProfile, error) {
	var out UserProfileEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/auth/profile", true, nil, &out); err != nil {
		return UserProfile{}, err
	}
	return out.Data, nil
}

func (c *Client) GetAuthBootstrap(ctx context.Context) (AuthBootstrapEnvelope_Data, error) {
	var out AuthBootstrapEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/auth/bootstrap", true, nil, &out); err != nil {
		return AuthBootstrapEnvelope_Data{}, err
	}
	return out.Data, nil
}

func (c *Client) LogoutAuthSession(ctx context.Context, req *RefreshRequest) error {
	return c.doJSON(ctx, http.MethodPost, "/auth/logout", true, req, nil)
}

func (c *Client) IssueStreamTicket(ctx context.Context, req StreamTicketRequest) (StreamTicket, error) {
	var out StreamTicketEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/auth/stream-ticket", true, req, &out); err != nil {
		return StreamTicket{}, err
	}
	return out.Data, nil
}

func (c *Client) ClaimExecutionTask(ctx context.Context, req ExecutionTaskClaimRequest) (ExecutionTask, error) {
	var out ExecutionTaskEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/delivery/execution-tasks/claim", true, req, &out); err != nil {
		return ExecutionTask{}, err
	}
	return out.Data, nil
}

func (c *Client) GetExecutionTaskRunnerStatus(ctx context.Context, taskID string) (ExecutionTask, error) {
	var out ExecutionTaskEnvelope
	path := "/delivery/execution-tasks/" + url.PathEscape(strings.TrimSpace(taskID)) + "/runner-status"
	if err := c.doJSON(ctx, http.MethodGet, path, true, nil, &out); err != nil {
		return ExecutionTask{}, err
	}
	return out.Data, nil
}

func (c *Client) RecordExecutionCallback(ctx context.Context, req ExecutionCallbackRequest) (ExecutionTask, error) {
	var out ExecutionTaskEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/delivery/execution-callbacks", false, req, &out); err != nil {
		return ExecutionTask{}, err
	}
	return out.Data, nil
}

func (c *Client) RedeemSecretLease(ctx context.Context, leaseID string, params RedeemSecretLeaseParams) (SecretLeaseRedemption, error) {
	var out SecretLeaseRedemptionEnvelope
	path := "/runner/secret-leases/" + url.PathEscape(strings.TrimSpace(leaseID)) + "/redeem"
	headers := http.Header{
		"X-Soha-Secret-Lease-Token": []string{string(params.XSohaSecretLeaseToken)},
		"X-Soha-Agent-ID":           []string{string(params.XSohaAgentID)},
	}
	if err := c.doJSONWithHeaders(ctx, http.MethodPost, path, true, nil, &out, headers); err != nil {
		return SecretLeaseRedemption{}, err
	}
	return out.Data, nil
}

func (c *Client) ClaimDockerOperation(ctx context.Context, req DockerOperationClaimRequest) (DockerOperation, error) {
	var out DockerOperationEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/docker/operations/claim", true, req, &out); err != nil {
		return DockerOperation{}, err
	}
	return out.Data, nil
}

func (c *Client) ExchangeDockerHostAgentEnrollment(ctx context.Context, operationID string, req DockerHostAgentEnrollmentRequest) (DockerHostAgentCredentials, error) {
	var out DockerHostAgentCredentialsEnvelope
	path := "/docker/agent-installations/" + url.PathEscape(strings.TrimSpace(operationID)) + "/enroll"
	if err := c.doJSON(ctx, http.MethodPost, path, false, req, &out); err != nil {
		return DockerHostAgentCredentials{}, err
	}
	return out.Data, nil
}

func (c *Client) GetDockerOperationRunnerStatus(ctx context.Context, operationID string) (DockerOperation, error) {
	var out DockerOperationEnvelope
	path := "/docker/operations/" + url.PathEscape(strings.TrimSpace(operationID)) + "/runner-status"
	if err := c.doJSON(ctx, http.MethodGet, path, true, nil, &out); err != nil {
		return DockerOperation{}, err
	}
	return out.Data, nil
}

func (c *Client) RecordDockerOperationCallback(ctx context.Context, req DockerOperationCallbackRequest) (DockerOperation, error) {
	var out DockerOperationEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/docker/operation-callbacks", true, req, &out); err != nil {
		return DockerOperation{}, err
	}
	return out.Data, nil
}

func (c *Client) ClaimAgentRun(ctx context.Context, req AgentRunClaimRequest) (AgentRun, error) {
	var out AgentRunEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/copilot/agent-runs/claim", true, req, &out); err != nil {
		return AgentRun{}, err
	}
	return out.Data, nil
}

func (c *Client) RecordAgentRunCallback(ctx context.Context, req AgentRunCallbackRequest) (AgentRun, error) {
	var out AgentRunEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/copilot/agent-runs/callback", true, req, &out); err != nil {
		return AgentRun{}, err
	}
	return out.Data, nil
}

func (c *Client) RecordAgentRunToolCall(ctx context.Context, req AgentRunToolCallRequest) (AgentToolCallResult, error) {
	var out AgentToolCallResultEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/copilot/agent-runs/tool-call", true, req, &out); err != nil {
		return AgentToolCallResult{}, err
	}
	return out.Data, nil
}

func (c *Client) ClaimIdentityOutpostConfig(ctx context.Context, req IdentityOutpostClaimRequest) (*IdentityOutpostRuntimeConfig, error) {
	var out IdentityOutpostRuntimeConfigEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/identity/outposts/runtime/claim", true, req, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

func (c *Client) HeartbeatIdentityOutpost(ctx context.Context, outpostID string, req IdentityOutpostHeartbeatRequest) (IdentityOutpostHeartbeat, error) {
	var out IdentityOutpostHeartbeatEnvelope
	path := identityOutpostRuntimePath(outpostID, "heartbeat")
	if err := c.doJSON(ctx, http.MethodPost, path, true, req, &out); err != nil {
		return IdentityOutpostHeartbeat{}, err
	}
	return out.Data, nil
}

func (c *Client) CheckIdentityOutpostAccess(ctx context.Context, outpostID string, req IdentityOutpostAccessCheckRequest) (IdentityOutpostAccessCheck, error) {
	var out IdentityOutpostAccessCheckEnvelope
	if err := c.doJSON(ctx, http.MethodPost, identityOutpostRuntimePath(outpostID, "check"), true, req, &out); err != nil {
		return IdentityOutpostAccessCheck{}, err
	}
	return out.Data, nil
}

func (c *Client) AppendIdentityOutpostEvents(ctx context.Context, outpostID string, req IdentityOutpostEventBatchRequest) (OperationStatus, error) {
	var out OperationStatus
	if err := c.doJSON(ctx, http.MethodPost, identityOutpostRuntimePath(outpostID, "events"), true, req, &out); err != nil {
		return OperationStatus{}, err
	}
	return out, nil
}

func identityOutpostRuntimePath(outpostID, action string) string {
	return "/identity/outposts/" + url.PathEscape(strings.TrimSpace(outpostID)) + "/" + action
}

func (c *Client) BeginWebAuthnAuthentication(ctx context.Context, req MFAWebAuthnAuthenticationRequest) (MFAWebAuthnRequestOptions, error) {
	var out MFAWebAuthnRequestOptionsEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/identity/mfa/webauthn/authenticate", true, req, &out); err != nil {
		return MFAWebAuthnRequestOptions{}, err
	}
	return out.Data, nil
}

func (c *Client) AdminRevokeUserMFACredential(ctx context.Context, userID, credentialID string) (OperationStatus, error) {
	var out OperationStatus
	path := identityUserMFAPath(userID, "credentials/"+url.PathEscape(strings.TrimSpace(credentialID))+"/revoke")
	if err := c.doJSON(ctx, http.MethodPost, path, true, nil, &out); err != nil {
		return OperationStatus{}, err
	}
	return out, nil
}

func (c *Client) AdminResetUserMFA(ctx context.Context, userID string, req MFAAdminResetRequest) (MFAAdminResetResult, error) {
	var out MFAAdminResetResultEnvelope
	if err := c.doJSON(ctx, http.MethodPost, identityUserMFAPath(userID, "reset"), true, req, &out); err != nil {
		return MFAAdminResetResult{}, err
	}
	return out.Data, nil
}

func identityUserMFAPath(userID, suffix string) string {
	return "/identity/users/" + url.PathEscape(strings.TrimSpace(userID)) + "/mfa/" + suffix
}

func (c *Client) QueryClusterLogs(ctx context.Context, clusterID string, query LogQuery) (LogPage, error) {
	path := "/clusters/" + url.PathEscape(strings.TrimSpace(clusterID)) + "/logs/query"
	return c.queryLogs(ctx, path, query)
}

func (c *Client) QueryDockerProjectLogs(ctx context.Context, projectID string, query LogQuery) (LogPage, error) {
	path := "/docker/projects/" + url.PathEscape(strings.TrimSpace(projectID)) + "/logs/query"
	return c.queryLogs(ctx, path, query)
}

func (c *Client) QueryDeliveryEnvironmentLogs(ctx context.Context, applicationID, environmentID string, query LogQuery) (LogPage, error) {
	path := "/delivery/applications/" + url.PathEscape(strings.TrimSpace(applicationID)) +
		"/environments/" + url.PathEscape(strings.TrimSpace(environmentID)) + "/logs/query"
	return c.queryLogs(ctx, path, query)
}

func (c *Client) queryLogs(ctx context.Context, path string, query LogQuery) (LogPage, error) {
	var out LogPageEnvelope
	if err := c.doJSON(ctx, http.MethodPost, path, true, query, &out); err != nil {
		return LogPage{}, err
	}
	return out.Data, nil
}

func (c *Client) GetComputeCapabilities(ctx context.Context) (ComputeCapabilityManifest, error) {
	var out ComputeCapabilityManifestEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/compute/capabilities", true, nil, &out); err != nil {
		return ComputeCapabilityManifest{}, err
	}
	return out.Data, nil
}

func (c *Client) GetComputeOverview(ctx context.Context) (ComputeOverview, error) {
	var out ComputeOverviewEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/compute/overview", true, nil, &out); err != nil {
		return ComputeOverview{}, err
	}
	return out.Data, nil
}

func (c *Client) ListComputeAccessSources(ctx context.Context, params ListComputeAccessSourcesParams) (ComputeAccessSourceListEnvelope, error) {
	var out ComputeAccessSourceListEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/compute/access-sources"+computeAccessSourceQuery(params), true, nil, &out); err != nil {
		return ComputeAccessSourceListEnvelope{}, err
	}
	return out, nil
}

func (c *Client) ListComputeProviders(ctx context.Context, params ListComputeProvidersParams) (ComputeProviderListEnvelope, error) {
	var out ComputeProviderListEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/compute/providers"+computeProviderQuery(params), true, nil, &out); err != nil {
		return ComputeProviderListEnvelope{}, err
	}
	return out, nil
}

func (c *Client) ListComputeProviderInstances(ctx context.Context, params ListComputeProviderInstancesParams) (ComputeProviderInstanceListEnvelope, error) {
	var out ComputeProviderInstanceListEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/compute/provider-instances"+computeProviderInstanceQuery(params), true, nil, &out); err != nil {
		return ComputeProviderInstanceListEnvelope{}, err
	}
	return out, nil
}

func (c *Client) GetComputeProviderInstance(ctx context.Context, domain ComputeProviderDomain, providerKey, instanceRef string) (ComputeProviderInstance, error) {
	var out ComputeProviderInstanceEnvelope
	if err := c.doJSON(ctx, http.MethodGet, computeProviderInstancePath(domain, providerKey, instanceRef), true, nil, &out); err != nil {
		return ComputeProviderInstance{}, err
	}
	return out.Data, nil
}

func (c *Client) CheckComputeProviderInstanceHealth(ctx context.Context, domain ComputeProviderDomain, providerKey, instanceRef, idempotencyKey string, req ComputeProviderReadRequest) (ConnectionCheckResult, error) {
	var out ConnectionCheckResultEnvelope
	path := computeProviderInstancePath(domain, providerKey, instanceRef) + "/health-checks"
	if err := c.doJSONWithHeaders(ctx, http.MethodPost, path, true, req, &out, idempotencyHeader(idempotencyKey)); err != nil {
		return ConnectionCheckResult{}, err
	}
	if out.Data.CheckedAt.IsZero() || strings.TrimSpace(out.Data.Status) == "" {
		return ConnectionCheckResult{}, fmt.Errorf("connection health check returned no synchronous result; upgrade the server before using this client")
	}
	return out.Data, nil
}

func (c *Client) DiscoverComputeProviderInstance(ctx context.Context, domain ComputeProviderDomain, providerKey, instanceRef, idempotencyKey string, req ComputeProviderDiscoverRequest) (ComputeTaskView, error) {
	return c.mutateComputeProviderInstance(ctx, domain, providerKey, instanceRef, "discoveries", idempotencyKey, req)
}

func (c *Client) mutateComputeProviderInstance(ctx context.Context, domain ComputeProviderDomain, providerKey, instanceRef, action, idempotencyKey string, req any) (ComputeTaskView, error) {
	var out ComputeTaskEnvelope
	path := computeProviderInstancePath(domain, providerKey, instanceRef) + "/" + action
	if err := c.doJSONWithHeaders(ctx, http.MethodPost, path, true, req, &out, idempotencyHeader(idempotencyKey)); err != nil {
		return ComputeTaskView{}, err
	}
	return out.Data, nil
}

func (c *Client) GetComputeResource(ctx context.Context, domain ComputeDomain, kind ComputeResourceKind, resourceID string) (AnyValue, error) {
	var out GenericDataEnvelope
	if err := c.doJSON(ctx, http.MethodGet, computeResourcePath(domain, kind, resourceID), true, nil, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

func (c *Client) ListComputeResourceRelations(ctx context.Context, domain ComputeDomain, kind ComputeResourceKind, resourceID string, params ListComputeResourceRelationsParams) (ComputeResourceRelations, error) {
	var out ComputeResourceRelationListEnvelope
	path := computeResourcePath(domain, kind, resourceID) + "/relations" + computeRelationQuery(params)
	if err := c.doJSON(ctx, http.MethodGet, path, true, nil, &out); err != nil {
		return ComputeResourceRelations{}, err
	}
	return out.Data, nil
}

func (c *Client) ExecuteComputeResourceAction(ctx context.Context, domain ComputeDomain, kind ComputeResourceKind, resourceID, action, idempotencyKey string, req ComputeResourceActionRequest) (ComputeTaskView, error) {
	var out ComputeTaskEnvelope
	path := computeResourcePath(domain, kind, resourceID) + "/actions/" + url.PathEscape(strings.TrimSpace(action))
	if err := c.doJSONWithHeaders(ctx, http.MethodPost, path, true, req, &out, idempotencyHeader(idempotencyKey)); err != nil {
		return ComputeTaskView{}, err
	}
	return out.Data, nil
}

func (c *Client) ListComputeTasks(ctx context.Context, params ListComputeTasksParams) (ComputeTaskListEnvelope, error) {
	var out ComputeTaskListEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/compute/tasks"+computeTaskQuery(params), true, nil, &out); err != nil {
		return ComputeTaskListEnvelope{}, err
	}
	return out, nil
}

func (c *Client) GetComputeTask(ctx context.Context, domain ComputeTaskDomain, taskID string) (ComputeTaskView, error) {
	var out ComputeTaskEnvelope
	if err := c.doJSON(ctx, http.MethodGet, computeTaskPath(domain, taskID), true, nil, &out); err != nil {
		return ComputeTaskView{}, err
	}
	return out.Data, nil
}

func (c *Client) ListComputeTaskLogs(ctx context.Context, domain ComputeTaskDomain, taskID string) ([]ComputeTaskLog, error) {
	var out ComputeTaskLogListEnvelope
	if err := c.doJSON(ctx, http.MethodGet, computeTaskPath(domain, taskID)+"/logs", true, nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *Client) CancelComputeTask(ctx context.Context, domain ComputeTaskDomain, taskID string, req ComputeTaskMutationRequest) (ComputeTaskView, error) {
	return c.CancelComputeTaskWithKey(ctx, domain, taskID, computeMutationKey(domain, taskID, "cancel", req), req)
}

func (c *Client) RetryComputeTask(ctx context.Context, domain ComputeTaskDomain, taskID string, req ComputeTaskMutationRequest) (ComputeTaskView, error) {
	return c.RetryComputeTaskWithKey(ctx, domain, taskID, computeMutationKey(domain, taskID, "retry", req), req)
}

func (c *Client) CancelComputeTaskWithKey(ctx context.Context, domain ComputeTaskDomain, taskID, idempotencyKey string, req ComputeTaskMutationRequest) (ComputeTaskView, error) {
	return c.mutateComputeTask(ctx, domain, taskID, "cancel", idempotencyKey, req)
}

func (c *Client) RetryComputeTaskWithKey(ctx context.Context, domain ComputeTaskDomain, taskID, idempotencyKey string, req ComputeTaskMutationRequest) (ComputeTaskView, error) {
	return c.mutateComputeTask(ctx, domain, taskID, "retry", idempotencyKey, req)
}

func (c *Client) mutateComputeTask(ctx context.Context, domain ComputeTaskDomain, taskID, action, idempotencyKey string, req ComputeTaskMutationRequest) (ComputeTaskView, error) {
	var out ComputeTaskEnvelope
	path := computeTaskPath(domain, taskID) + "/" + action
	if err := c.doJSONWithHeaders(ctx, http.MethodPost, path, true, req, &out, idempotencyHeader(idempotencyKey)); err != nil {
		return ComputeTaskView{}, err
	}
	return out.Data, nil
}

func (c *Client) StreamComputeTask(ctx context.Context, domain ComputeTaskDomain, taskID string, handle func(ComputeTaskStreamEvent) error) error {
	if handle == nil {
		return fmt.Errorf("compute task stream handler is required")
	}
	endpoint, err := c.endpoint(computeTaskPath(domain, taskID) + "/stream")
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	if strings.TrimSpace(c.Token) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(c.Token))
	}
	client := c.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		path := computeTaskPath(domain, taskID) + "/stream"
		raw, err := readResponseBody(resp, maxStreamErrorBytes)
		if err != nil {
			return fmt.Errorf("GET %s failed: %w", path, err)
		}
		return fmt.Errorf("GET %s failed: %s: %s", path, resp.Status, responseErrorMessage(raw))
	}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	var dataLines []string
	flushFrame := func() error {
		if len(dataLines) == 0 {
			return nil
		}
		payload := strings.TrimSpace(strings.Join(dataLines, "\n"))
		dataLines = dataLines[:0]
		if payload == "" {
			return nil
		}
		var event ComputeTaskStreamEvent
		if err := json.Unmarshal([]byte(payload), &event); err != nil {
			return fmt.Errorf("decode compute task stream event: %w", err)
		}
		return handle(event)
	}
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" {
			if err := flushFrame(); err != nil {
				return err
			}
			continue
		}
		if strings.HasPrefix(line, "data:") {
			value := strings.TrimPrefix(line, "data:")
			value = strings.TrimPrefix(value, " ")
			dataLines = append(dataLines, value)
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return flushFrame()
}

func (c *Client) ListAIGatewayAuditLogs(ctx context.Context, params ListAIGatewayAuditLogsParams) ([]AuditLog, error) {
	var out AuditLogListEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/ai-gateway/audit-logs"+auditLogQuery(params), true, nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *Client) ListAIGatewayApprovalRequests(ctx context.Context, params ListAIGatewayApprovalRequestsParams) ([]ApprovalRequest, error) {
	var out ApprovalRequestListEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/ai-gateway/approval-requests"+approvalRequestQuery(params), true, nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *Client) GetAIGatewayApprovalTimeline(ctx context.Context, requestID string) (ApprovalTimeline, error) {
	var out ApprovalTimelineEnvelope
	path := "/ai-gateway/approval-requests/" + url.PathEscape(strings.TrimSpace(requestID)) + "/timeline"
	if err := c.doJSON(ctx, http.MethodGet, path, true, nil, &out); err != nil {
		return ApprovalTimeline{}, err
	}
	return out.Data, nil
}

func (c *Client) DecideAIGatewayApprovalRequest(ctx context.Context, requestID string, action DecideAIGatewayApprovalRequestParamsAction, input *ApprovalDecisionInput) (ApprovalDecisionResult, error) {
	var out ApprovalDecisionResultEnvelope
	path := "/ai-gateway/approval-requests/" + url.PathEscape(strings.TrimSpace(requestID)) + "/" + url.PathEscape(string(action))
	if err := c.doJSON(ctx, http.MethodPost, path, true, input, &out); err != nil {
		return ApprovalDecisionResult{}, err
	}
	return out.Data, nil
}

func (c *Client) GetAIGatewayGovernanceStatus(ctx context.Context, params GetAIGatewayGovernanceStatusParams) (GovernanceStatus, error) {
	var out GovernanceStatusEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/ai-gateway/governance/status"+governanceStatusQuery(params), true, nil, &out); err != nil {
		return GovernanceStatus{}, err
	}
	return out.Data, nil
}

func (c *Client) ListPersonalAccessTokens(ctx context.Context, params ListPersonalAccessTokensParams) ([]PersonalAccessToken, error) {
	var out PersonalAccessTokenListEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/ai-gateway/personal-access-tokens"+personalAccessTokenQuery(params), true, nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *Client) CreatePersonalAccessToken(ctx context.Context, input PersonalAccessTokenInput) (CreatedPersonalAccessToken, error) {
	var out CreatedPersonalAccessTokenEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/ai-gateway/personal-access-tokens", true, input, &out); err != nil {
		return CreatedPersonalAccessToken{}, err
	}
	return out.Data, nil
}

func (c *Client) RevokePersonalAccessToken(ctx context.Context, tokenID string) (OperationStatus, error) {
	var out OperationStatus
	path := "/ai-gateway/personal-access-tokens/" + url.PathEscape(strings.TrimSpace(tokenID)) + "/revoke"
	if err := c.doJSON(ctx, http.MethodPost, path, true, nil, &out); err != nil {
		return OperationStatus{}, err
	}
	return out, nil
}

func (c *Client) RotatePersonalAccessToken(ctx context.Context, tokenID string, input *TokenRotationInput) (CreatedPersonalAccessToken, error) {
	var out CreatedPersonalAccessTokenEnvelope
	path := "/ai-gateway/personal-access-tokens/" + url.PathEscape(strings.TrimSpace(tokenID)) + "/rotate"
	if err := c.doJSON(ctx, http.MethodPost, path, true, input, &out); err != nil {
		return CreatedPersonalAccessToken{}, err
	}
	return out.Data, nil
}

func (c *Client) ListServiceAccounts(ctx context.Context) ([]ServiceAccount, error) {
	var out ServiceAccountListEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/ai-gateway/service-accounts", true, nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *Client) CreateServiceAccount(ctx context.Context, input ServiceAccountInput) (ServiceAccount, error) {
	var out ServiceAccountEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/ai-gateway/service-accounts", true, input, &out); err != nil {
		return ServiceAccount{}, err
	}
	return out.Data, nil
}

func (c *Client) ListServiceAccountTokens(ctx context.Context) ([]ServiceAccountToken, error) {
	var out ServiceAccountTokenListEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/ai-gateway/service-account-tokens", true, nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *Client) CreateServiceAccountToken(ctx context.Context, serviceAccountID string, input ServiceAccountTokenInput) (CreatedServiceAccountToken, error) {
	var out CreatedServiceAccountTokenEnvelope
	path := "/ai-gateway/service-accounts/" + url.PathEscape(strings.TrimSpace(serviceAccountID)) + "/tokens"
	if err := c.doJSON(ctx, http.MethodPost, path, true, input, &out); err != nil {
		return CreatedServiceAccountToken{}, err
	}
	return out.Data, nil
}

func (c *Client) RevokeServiceAccountToken(ctx context.Context, tokenID string) (OperationStatus, error) {
	var out OperationStatus
	path := "/ai-gateway/service-account-tokens/" + url.PathEscape(strings.TrimSpace(tokenID)) + "/revoke"
	if err := c.doJSON(ctx, http.MethodPost, path, true, nil, &out); err != nil {
		return OperationStatus{}, err
	}
	return out, nil
}

func (c *Client) RotateServiceAccountToken(ctx context.Context, tokenID string, input *TokenRotationInput) (CreatedServiceAccountToken, error) {
	var out CreatedServiceAccountTokenEnvelope
	path := "/ai-gateway/service-account-tokens/" + url.PathEscape(strings.TrimSpace(tokenID)) + "/rotate"
	if err := c.doJSON(ctx, http.MethodPost, path, true, input, &out); err != nil {
		return CreatedServiceAccountToken{}, err
	}
	return out.Data, nil
}

// Deprecated: GET /api/v1/mcp/capabilities was removed from Soha Core runtime in Task148 B3.
// Use AI Gateway capability discovery (GET /api/v1/ai-gateway/capabilities) instead.
func (c *Client) ListMCPCapabilities(ctx context.Context) ([]MCPCapability, error) {
	var out MCPCapabilityListEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/mcp/capabilities", true, nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *Client) ListMarketplacePlugins(ctx context.Context, params ListMarketplacePluginsParams) ([]MarketplacePlugin, error) {
	var out MarketplacePluginListEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/plugins/marketplace"+marketplacePluginQuery(params), true, nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *Client) GetMarketplacePlugin(ctx context.Context, pluginID string) (MarketplacePlugin, error) {
	var out MarketplacePluginEnvelope
	path := "/plugins/marketplace/" + url.PathEscape(strings.TrimSpace(pluginID))
	if err := c.doJSON(ctx, http.MethodGet, path, true, nil, &out); err != nil {
		return MarketplacePlugin{}, err
	}
	return out.Data, nil
}

func (c *Client) ListInstalledPlugins(ctx context.Context) ([]InstalledPlugin, error) {
	var out InstalledPluginListEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/plugins/installed", true, nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *Client) InstallPlugin(ctx context.Context, input PluginInstallRequest) (InstalledPlugin, error) {
	var out InstalledPluginEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/plugins/install", true, input, &out); err != nil {
		return InstalledPlugin{}, err
	}
	return out.Data, nil
}

func (c *Client) GetInstalledPlugin(ctx context.Context, pluginID string) (InstalledPlugin, error) {
	var out InstalledPluginEnvelope
	path := "/plugins/" + url.PathEscape(strings.TrimSpace(pluginID))
	if err := c.doJSON(ctx, http.MethodGet, path, true, nil, &out); err != nil {
		return InstalledPlugin{}, err
	}
	return out.Data, nil
}

func (c *Client) RemoveInstalledPlugin(ctx context.Context, pluginID string) (OperationStatus, error) {
	var out OperationStatus
	path := "/plugins/" + url.PathEscape(strings.TrimSpace(pluginID))
	if err := c.doJSON(ctx, http.MethodDelete, path, true, nil, &out); err != nil {
		return OperationStatus{}, err
	}
	return out, nil
}

func (c *Client) GetInstalledPluginManifest(ctx context.Context, pluginID string) (PluginManifest, error) {
	var out PluginManifestEnvelope
	path := "/plugins/" + url.PathEscape(strings.TrimSpace(pluginID)) + "/manifest"
	if err := c.doJSON(ctx, http.MethodGet, path, true, nil, &out); err != nil {
		return PluginManifest{}, err
	}
	return out.Data, nil
}

func (c *Client) EnableInstalledPlugin(ctx context.Context, pluginID string) (InstalledPlugin, error) {
	var out InstalledPluginEnvelope
	path := "/plugins/" + url.PathEscape(strings.TrimSpace(pluginID)) + "/enable"
	if err := c.doJSON(ctx, http.MethodPost, path, true, nil, &out); err != nil {
		return InstalledPlugin{}, err
	}
	return out.Data, nil
}

func (c *Client) DisableInstalledPlugin(ctx context.Context, pluginID string) (InstalledPlugin, error) {
	var out InstalledPluginEnvelope
	path := "/plugins/" + url.PathEscape(strings.TrimSpace(pluginID)) + "/disable"
	if err := c.doJSON(ctx, http.MethodPost, path, true, nil, &out); err != nil {
		return InstalledPlugin{}, err
	}
	return out.Data, nil
}

func (c *Client) UpgradeInstalledPlugin(ctx context.Context, pluginID string, input *PluginInstallRequest) (InstalledPlugin, error) {
	var out InstalledPluginEnvelope
	path := "/plugins/" + url.PathEscape(strings.TrimSpace(pluginID)) + "/upgrade"
	if err := c.doJSON(ctx, http.MethodPost, path, true, input, &out); err != nil {
		return InstalledPlugin{}, err
	}
	return out.Data, nil
}

func (c *Client) ConfigureInstalledPlugin(ctx context.Context, pluginID string, input PluginConfigRequest) (InstalledPlugin, error) {
	var out InstalledPluginEnvelope
	path := "/plugins/" + url.PathEscape(strings.TrimSpace(pluginID)) + "/config"
	if err := c.doJSON(ctx, http.MethodPut, path, true, input, &out); err != nil {
		return InstalledPlugin{}, err
	}
	return out.Data, nil
}

func (c *Client) InvokeInstalledPluginAction(ctx context.Context, pluginID string, input PluginActionInvokeRequest) (PluginActionInvokeResult, error) {
	var out PluginActionInvokeEnvelope
	path := "/plugins/" + url.PathEscape(strings.TrimSpace(pluginID)) + "/actions"
	if err := c.doJSON(ctx, http.MethodPost, path, true, input, &out); err != nil {
		return PluginActionInvokeResult{}, err
	}
	return out.Data, nil
}

func (c *Client) GetAppHostingSettings(ctx context.Context) (AppHostingSettings, error) {
	var out AppHostingSettingsResponse
	if err := c.doJSON(ctx, http.MethodGet, "/app-hosting/settings", true, nil, &out); err != nil {
		return AppHostingSettings{}, err
	}
	return out.Data, nil
}

func (c *Client) UpdateAppHostingSettings(ctx context.Context, req AppHostingSettingsUpdateRequest) (AppHostingSettings, error) {
	var out AppHostingSettingsResponse
	if err := c.doJSON(ctx, http.MethodPut, "/app-hosting/settings", true, req, &out); err != nil {
		return AppHostingSettings{}, err
	}
	return out.Data, nil
}

func (c *Client) RotateAppHostingGatewayToken(ctx context.Context, req *AppHostingGatewayTokenRotateRequest) (AppHostingGatewayTokenSecret, error) {
	var out AppHostingGatewayTokenRotateResponse
	var body any
	if req != nil {
		body = req
	}
	if err := c.doJSON(ctx, http.MethodPost, "/app-hosting/settings/gateway-token/rotate", true, body, &out); err != nil {
		return AppHostingGatewayTokenSecret{}, err
	}
	return out.Data, nil
}

func (c *Client) ListAppHostingAudienceCandidates(ctx context.Context, params ListAppHostingAudienceCandidatesParams) (AppHostingAudienceCandidates, error) {
	var out AppHostingAudienceCandidatesResponse
	values := url.Values{}
	addQueryString(values, "query", params.Query)
	addQueryInt(values, "limit", params.Limit)
	if err := c.doJSON(ctx, http.MethodGet, "/app-hosting/audience-candidates"+encodeQuery(values), true, nil, &out); err != nil {
		return AppHostingAudienceCandidates{}, err
	}
	return out.Data, nil
}

func (c *Client) ListPortalHostedApps(ctx context.Context, params ListPortalHostedAppsParams) (PortalHostedAppCatalog, error) {
	var out PortalHostedAppCatalogResponse
	values := url.Values{}
	addQueryString(values, "query", params.Query)
	addQueryString(values, "kind", string(params.Kind))
	addQueryString(values, "authorUserId", params.AuthorUserID)
	addQueryInt(values, "limit", params.Limit)
	addQueryInt(values, "offset", params.Offset)
	if err := c.doJSON(ctx, http.MethodGet, "/app-hosting/portal/apps"+encodeQuery(values), true, nil, &out); err != nil {
		return PortalHostedAppCatalog{}, err
	}
	return out.Data, nil
}

func (c *Client) ListHostedApps(ctx context.Context, params ListHostedAppsParams) (HostedAppList, error) {
	var out HostedAppListResponse
	values := url.Values{}
	addQueryString(values, "scope", string(params.Scope))
	addQueryString(values, "query", params.Query)
	addQueryString(values, "status", string(params.Status))
	addQueryString(values, "ownerUserId", params.OwnerUserID)
	addQueryString(values, "teamId", params.TeamID)
	addQueryInt(values, "limit", params.Limit)
	addQueryInt(values, "offset", params.Offset)
	if err := c.doJSON(ctx, http.MethodGet, "/app-hosting/apps"+encodeQuery(values), true, nil, &out); err != nil {
		return HostedAppList{}, err
	}
	return out.Data, nil
}

func (c *Client) CreateHostedApp(ctx context.Context, req CreateHostedAppRequest) (HostedApp, error) {
	var out HostedAppResponse
	if err := c.doJSON(ctx, http.MethodPost, "/app-hosting/apps", true, req, &out); err != nil {
		return HostedApp{}, err
	}
	return out.Data, nil
}

func (c *Client) GetHostedApp(ctx context.Context, appID string) (HostedApp, error) {
	path, err := hostedAppPath(appID, "")
	if err != nil {
		return HostedApp{}, err
	}
	var out HostedAppResponse
	if err := c.doJSON(ctx, http.MethodGet, path, true, nil, &out); err != nil {
		return HostedApp{}, err
	}
	return out.Data, nil
}

func (c *Client) GetHostedAppRuntimeConfig(ctx context.Context, appID string) (HostedAppRuntimeConfig, error) {
	path, err := hostedAppPath(appID, "runtime-config")
	if err != nil {
		return HostedAppRuntimeConfig{}, err
	}
	var out HostedAppRuntimeConfigResponse
	if err := c.doJSON(ctx, http.MethodGet, path, true, nil, &out); err != nil {
		return HostedAppRuntimeConfig{}, err
	}
	return out.Data, nil
}

func (c *Client) UpdateHostedAppRuntimeConfig(ctx context.Context, appID string, req UpdateHostedAppRuntimeConfigRequest) (HostedAppRuntimeConfig, error) {
	path, err := hostedAppPath(appID, "runtime-config")
	if err != nil {
		return HostedAppRuntimeConfig{}, err
	}
	var out HostedAppRuntimeConfigResponse
	if err := c.doJSON(ctx, http.MethodPut, path, true, req, &out); err != nil {
		return HostedAppRuntimeConfig{}, err
	}
	return out.Data, nil
}

func (c *Client) UpdateHostedApp(ctx context.Context, appID string, req UpdateHostedAppRequest) (HostedApp, error) {
	path, err := hostedAppPath(appID, "")
	if err != nil {
		return HostedApp{}, err
	}
	var out HostedAppResponse
	if err := c.doJSON(ctx, http.MethodPatch, path, true, req, &out); err != nil {
		return HostedApp{}, err
	}
	return out.Data, nil
}

func (c *Client) UpdateHostedAppVisibility(ctx context.Context, appID string, req UpdateHostedAppVisibilityRequest) (HostedApp, error) {
	path, err := hostedAppPath(appID, "visibility")
	if err != nil {
		return HostedApp{}, err
	}
	var out HostedAppResponse
	if err := c.doJSON(ctx, http.MethodPut, path, true, req, &out); err != nil {
		return HostedApp{}, err
	}
	return out.Data, nil
}

func (c *Client) TakeHostedAppOffline(ctx context.Context, appID string, req *HostedAppLifecycleActionRequest) (HostedApp, error) {
	return c.mutateHostedAppLifecycle(ctx, appID, "offline", req)
}

func (c *Client) BringHostedAppOnline(ctx context.Context, appID string, req *HostedAppLifecycleActionRequest) (HostedApp, error) {
	return c.mutateHostedAppLifecycle(ctx, appID, "online", req)
}

func (c *Client) SuspendHostedApp(ctx context.Context, appID string, req HostedAppSuspendRequest) (HostedApp, error) {
	path, err := hostedAppPath(appID, "suspend")
	if err != nil {
		return HostedApp{}, err
	}
	var out HostedAppResponse
	if err := c.doJSON(ctx, http.MethodPost, path, true, req, &out); err != nil {
		return HostedApp{}, err
	}
	return out.Data, nil
}

func (c *Client) UnsuspendHostedApp(ctx context.Context, appID string, req *HostedAppLifecycleActionRequest) (HostedApp, error) {
	return c.mutateHostedAppLifecycle(ctx, appID, "unsuspend", req)
}

func (c *Client) UpdateHostedAppMaintainers(ctx context.Context, appID string, req UpdateHostedAppMaintainersRequest) (HostedApp, error) {
	path, err := hostedAppPath(appID, "maintainers")
	if err != nil {
		return HostedApp{}, err
	}
	var out HostedAppResponse
	if err := c.doJSON(ctx, http.MethodPut, path, true, req, &out); err != nil {
		return HostedApp{}, err
	}
	return out.Data, nil
}

func (c *Client) TransferHostedAppOwnership(ctx context.Context, appID string, req TransferHostedAppOwnershipRequest) (HostedApp, error) {
	path, err := hostedAppPath(appID, "transfer")
	if err != nil {
		return HostedApp{}, err
	}
	var out HostedAppResponse
	if err := c.doJSON(ctx, http.MethodPost, path, true, req, &out); err != nil {
		return HostedApp{}, err
	}
	return out.Data, nil
}

func (c *Client) DeleteHostedApp(ctx context.Context, appID string, req DeleteHostedAppRequest) (DeleteHostedAppResult, error) {
	path, err := hostedAppPath(appID, "delete")
	if err != nil {
		return DeleteHostedAppResult{}, err
	}
	var out DeleteHostedAppResponse
	if err := c.doJSON(ctx, http.MethodPost, path, true, req, &out); err != nil {
		return DeleteHostedAppResult{}, err
	}
	return out.Data, nil
}

func (c *Client) ListHostedAppVisibilityApprovals(ctx context.Context, params ListHostedAppVisibilityApprovalsParams) (HostedAppVisibilityApprovalList, error) {
	var out HostedAppVisibilityApprovalListResponse
	values := url.Values{}
	addQueryString(values, "scope", string(params.Scope))
	addQueryString(values, "status", string(params.Status))
	addQueryString(values, "appId", params.AppID)
	addQueryInt(values, "limit", params.Limit)
	addQueryInt(values, "offset", params.Offset)
	if err := c.doJSON(ctx, http.MethodGet, "/app-hosting/approvals"+encodeQuery(values), true, nil, &out); err != nil {
		return HostedAppVisibilityApprovalList{}, err
	}
	return out.Data, nil
}

func (c *Client) WithdrawHostedAppVisibilityApproval(ctx context.Context, appID string, req *HostedAppLifecycleActionRequest) (HostedApp, error) {
	return c.mutateHostedAppLifecycle(ctx, appID, "visibility-approval/withdraw", req)
}

func (c *Client) ApproveHostedAppVisibility(ctx context.Context, approvalID string, req *ApproveHostedAppVisibilityRequest) (HostedAppVisibilityApprovalDecisionResult, error) {
	path, err := hostedAppApprovalPath(approvalID, "approve")
	if err != nil {
		return HostedAppVisibilityApprovalDecisionResult{}, err
	}
	payload := ApproveHostedAppVisibilityRequest{}
	if req != nil {
		payload = *req
	}
	var out HostedAppVisibilityApprovalDecisionResponse
	if err := c.doJSON(ctx, http.MethodPost, path, true, payload, &out); err != nil {
		return HostedAppVisibilityApprovalDecisionResult{}, err
	}
	return out.Data, nil
}

func (c *Client) RejectHostedAppVisibility(ctx context.Context, approvalID string, req RejectHostedAppVisibilityRequest) (HostedAppVisibilityApprovalDecisionResult, error) {
	path, err := hostedAppApprovalPath(approvalID, "reject")
	if err != nil {
		return HostedAppVisibilityApprovalDecisionResult{}, err
	}
	var out HostedAppVisibilityApprovalDecisionResponse
	if err := c.doJSON(ctx, http.MethodPost, path, true, req, &out); err != nil {
		return HostedAppVisibilityApprovalDecisionResult{}, err
	}
	return out.Data, nil
}

func (c *Client) DeployHostedAppFromWorkspace(ctx context.Context, req WorkspaceHostedAppDeploymentRequest) (WorkspaceHostedAppDeploymentResult, error) {
	var out WorkspaceHostedAppDeploymentResponse
	if err := c.doJSON(ctx, http.MethodPost, "/app-hosting/workspace-deployments", true, req, &out); err != nil {
		return WorkspaceHostedAppDeploymentResult{}, err
	}
	return out.Data, nil
}

func (c *Client) mutateHostedAppLifecycle(ctx context.Context, appID, action string, req *HostedAppLifecycleActionRequest) (HostedApp, error) {
	path, err := hostedAppPath(appID, action)
	if err != nil {
		return HostedApp{}, err
	}
	var body any
	if req != nil {
		body = req
	}
	var out HostedAppResponse
	if err := c.doJSON(ctx, http.MethodPost, path, true, body, &out); err != nil {
		return HostedApp{}, err
	}
	return out.Data, nil
}

func (c *Client) PreflightHostedAppDeployment(ctx context.Context, appID string, req HostedAppPreflightRequest) (HostedAppPreflightResult, error) {
	path, err := hostedAppPath(appID, "deployments/preflight")
	if err != nil {
		return HostedAppPreflightResult{}, err
	}
	var out HostedAppPreflightResponse
	if err := c.doJSON(ctx, http.MethodPost, path, true, req, &out); err != nil {
		return HostedAppPreflightResult{}, err
	}
	return out.Data, nil
}

func (c *Client) UploadHostedAppRevision(ctx context.Context, appID string, bundle io.Reader, params UploadHostedAppRevisionParams) (HostedAppDeploymentReceipt, error) {
	return c.uploadHostedAppRevision(ctx, appID, bundle, params, "application/gzip")
}

// UploadHostedAppRevisionWithVisibility sends an audience change as part of a single publication.
func (c *Client) UploadHostedAppRevisionWithVisibility(ctx context.Context, appID string, bundle io.Reader, params UploadHostedAppRevisionParams, visibility UpdateHostedAppVisibilityRequest) (HostedAppDeploymentReceipt, error) {
	if bundle == nil {
		return HostedAppDeploymentReceipt{}, fmt.Errorf("revision bundle reader is required")
	}
	if strings.TrimSpace(params.IdempotencyKey) == "" {
		return HostedAppDeploymentReceipt{}, fmt.Errorf("publishing with a visibility change requires an idempotency key")
	}
	body, contentType, err := publicationBody(bundle, visibility)
	if err != nil {
		return HostedAppDeploymentReceipt{}, err
	}
	return c.uploadHostedAppRevision(ctx, appID, body, params, contentType)
}

type publicationUploadBody struct {
	io.Reader
	bundleCloser io.Closer
	length       int64
	replay       func() (io.ReadCloser, error)
}

func (b *publicationUploadBody) Close() error {
	if b.bundleCloser != nil {
		return b.bundleCloser.Close()
	}
	return nil
}

func publicationBody(bundle io.Reader, visibility UpdateHostedAppVisibilityRequest) (*publicationUploadBody, string, error) {
	var framing bytes.Buffer
	writer := multipart.NewWriter(&framing)
	meta, err := writer.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="publishVisibility"`},
		"Content-Type":        {"application/json"},
	})
	if err != nil {
		return nil, "", err
	}
	if err := json.NewEncoder(meta).Encode(visibility); err != nil {
		return nil, "", err
	}
	if _, err := writer.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="bundle"; filename="bundle.tar.gz"`},
		"Content-Type":        {"application/gzip"},
	}); err != nil {
		return nil, "", err
	}
	bundleOffset := framing.Len()
	if err := writer.Close(); err != nil {
		return nil, "", err
	}
	raw := framing.Bytes()
	// Add multipart framing without copying the uploaded archive or spawning a pipe goroutine.
	frame := func(source io.Reader) io.Reader {
		return io.MultiReader(bytes.NewReader(raw[:bundleOffset]), source, bytes.NewReader(raw[bundleOffset:]))
	}
	body := &publicationUploadBody{Reader: frame(bundle)}
	body.bundleCloser, _ = bundle.(io.Closer)
	if fresh, size := replayableBundle(bundle); fresh != nil {
		body.length = int64(len(raw)) + int64(size)
		body.replay = func() (io.ReadCloser, error) { return io.NopCloser(frame(fresh())), nil }
	}
	return body, writer.FormDataContentType(), nil
}

// Preserve the same body replay support net/http gives to the raw upload.
func replayableBundle(bundle io.Reader) (func() io.Reader, int) {
	switch reader := bundle.(type) {
	case *bytes.Reader:
		initial := *reader
		return func() io.Reader {
			replayed := initial
			return &replayed
		}, initial.Len()
	case *bytes.Buffer:
		initial := reader.Bytes()
		return func() io.Reader { return bytes.NewReader(initial) }, len(initial)
	case *strings.Reader:
		initial := *reader
		return func() io.Reader {
			replayed := initial
			return &replayed
		}, initial.Len()
	default:
		return nil, 0
	}
}

func (c *Client) uploadHostedAppRevision(ctx context.Context, appID string, bundle io.Reader, params UploadHostedAppRevisionParams, contentType string) (HostedAppDeploymentReceipt, error) {
	if bundle == nil {
		return HostedAppDeploymentReceipt{}, fmt.Errorf("revision bundle reader is required")
	}
	basePath, err := hostedAppPath(appID, "revisions")
	if err != nil {
		return HostedAppDeploymentReceipt{}, err
	}
	values := url.Values{}
	addQueryString(values, "idempotencyKey", strings.TrimSpace(params.IdempotencyKey))
	if params.SpaFallback != nil {
		values.Set("spaFallback", strconv.FormatBool(*params.SpaFallback))
	}
	addQueryString(values, "description", params.Description)
	path := basePath + encodeQuery(values)

	endpoint, err := c.endpoint(path)
	if err != nil {
		return HostedAppDeploymentReceipt{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bundle)
	if err != nil {
		return HostedAppDeploymentReceipt{}, err
	}
	if framed, ok := bundle.(*publicationUploadBody); ok && framed.replay != nil {
		req.GetBody = framed.replay
		req.ContentLength = framed.length
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", contentType)
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	if strings.TrimSpace(c.Token) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(c.Token))
	}
	client := c.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return HostedAppDeploymentReceipt{}, err
	}
	defer resp.Body.Close()
	raw, err := readResponseBody(resp, maxJSONResponseBytes)
	if err != nil {
		return HostedAppDeploymentReceipt{}, fmt.Errorf("POST %s failed: %w", basePath, err)
	}
	if resp.StatusCode >= http.StatusBadRequest {
		return HostedAppDeploymentReceipt{}, fmt.Errorf("POST %s failed: %s: %s", basePath, resp.Status, responseErrorMessage(raw))
	}
	var out HostedAppDeploymentResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return HostedAppDeploymentReceipt{}, fmt.Errorf("decode response: %w", err)
	}
	return out.Data, nil
}

func (c *Client) ListHostedAppRevisions(ctx context.Context, appID string, params ListHostedAppRevisionsParams) (HostedAppRevisionList, error) {
	basePath, err := hostedAppPath(appID, "revisions")
	if err != nil {
		return HostedAppRevisionList{}, err
	}
	values := url.Values{}
	addQueryInt(values, "limit", params.Limit)
	addQueryInt(values, "offset", params.Offset)
	var out HostedAppRevisionListResponse
	if err := c.doJSON(ctx, http.MethodGet, basePath+encodeQuery(values), true, nil, &out); err != nil {
		return HostedAppRevisionList{}, err
	}
	return out.Data, nil
}

func (c *Client) GetHostedAppRevision(ctx context.Context, appID, revisionID string) (HostedAppRevision, error) {
	revTrimmed := strings.TrimSpace(revisionID)
	if revTrimmed == "" {
		return HostedAppRevision{}, fmt.Errorf("revision ID is required")
	}
	path, err := hostedAppPath(appID, "revisions/"+url.PathEscape(revTrimmed))
	if err != nil {
		return HostedAppRevision{}, err
	}
	var out HostedAppRevisionResponse
	if err := c.doJSON(ctx, http.MethodGet, path, true, nil, &out); err != nil {
		return HostedAppRevision{}, err
	}
	return out.Data, nil
}

func (c *Client) RollbackHostedApp(ctx context.Context, appID string, req HostedAppRollbackRequest) (HostedAppDeploymentReceipt, error) {
	path, err := hostedAppPath(appID, "rollback")
	if err != nil {
		return HostedAppDeploymentReceipt{}, err
	}
	var out HostedAppDeploymentResponse
	if err := c.doJSON(ctx, http.MethodPost, path, true, req, &out); err != nil {
		return HostedAppDeploymentReceipt{}, err
	}
	return out.Data, nil
}

func (c *Client) ExchangeHostedAppGatewayTicket(ctx context.Context, req HostedAppTicketExchangeRequest, gatewayToken ...string) (HostedAppTicketExchangeResult, error) {
	var out HostedAppTicketExchangeResponse
	useClientToken, headers := gatewayAuthHeaders(gatewayToken...)
	if err := c.doJSONWithHeaders(ctx, http.MethodPost, "/app-hosting/gateway/tickets/exchange", useClientToken, req, &out, headers); err != nil {
		return HostedAppTicketExchangeResult{}, err
	}
	return out.Data, nil
}

func (c *Client) CheckHostedAppGatewayAccess(ctx context.Context, req HostedAppGatewayAccessCheckRequest, gatewayToken ...string) (HostedAppGatewayAccessDecision, error) {
	var out HostedAppGatewayAccessCheckResponse
	useClientToken, headers := gatewayAuthHeaders(gatewayToken...)
	if err := c.doJSONWithHeaders(ctx, http.MethodPost, "/app-hosting/gateway/access-check", useClientToken, req, &out, headers); err != nil {
		return HostedAppGatewayAccessDecision{}, err
	}
	return out.Data, nil
}

func hostedAppPath(appID, suffix string) (string, error) {
	trimmed := strings.TrimSpace(appID)
	if trimmed == "" {
		return "", fmt.Errorf("app ID is required")
	}
	base := "/app-hosting/apps/" + url.PathEscape(trimmed)
	if suffix == "" {
		return base, nil
	}
	return base + "/" + suffix, nil
}

func hostedAppApprovalPath(approvalID, suffix string) (string, error) {
	trimmed := strings.TrimSpace(approvalID)
	if trimmed == "" {
		return "", fmt.Errorf("approval ID is required")
	}
	base := "/app-hosting/approvals/" + url.PathEscape(trimmed)
	if suffix == "" {
		return base, nil
	}
	return base + "/" + suffix, nil
}

func gatewayAuthHeaders(gatewayToken ...string) (bool, http.Header) {
	for _, candidate := range gatewayToken {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return false, http.Header{"Authorization": []string{"Bearer " + trimmed}}
		}
	}
	return true, nil
}

func (c *Client) doJSON(ctx context.Context, method, path string, useToken bool, body any, out any) error {
	return c.doJSONWithHeaders(ctx, method, path, useToken, body, out, nil)
}

func (c *Client) doJSONWithHeaders(ctx context.Context, method, path string, useToken bool, body any, out any, headers http.Header) error {
	endpoint, err := c.endpoint(path)
	if err != nil {
		return err
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if useToken && strings.TrimSpace(c.Token) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(c.Token))
	}
	for name, values := range headers {
		for _, value := range values {
			req.Header.Add(name, value)
		}
	}
	client := c.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := readResponseBody(resp, maxJSONResponseBytes)
	if err != nil {
		return fmt.Errorf("%s %s failed: %w", method, path, err)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("%s %s failed: %s: %s", method, path, resp.Status, responseErrorMessage(raw))
	}
	if out == nil || len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

func readResponseBody(resp *http.Response, limit int64) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > limit {
		return nil, &ResponseTooLargeError{
			StatusCode: resp.StatusCode,
			Limit:      limit,
			RequestID:  resp.Header.Get("X-Request-ID"),
		}
	}
	return raw, nil
}

func (c *Client) endpoint(path string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if base == "" {
		return "", fmt.Errorf("base URL is required")
	}
	if strings.HasSuffix(base, "/api/v1") {
		base = strings.TrimSuffix(base, "/api/v1")
	}
	path = "/" + strings.TrimLeft(path, "/")
	return base + "/api/v1" + path, nil
}

func responseErrorMessage(raw []byte) string {
	var wrapped ErrorEnvelope
	if json.Unmarshal(raw, &wrapped) == nil && wrapped.Error.Message != "" {
		if wrapped.Error.Code != "" {
			return wrapped.Error.Code + ": " + wrapped.Error.Message
		}
		return wrapped.Error.Message
	}
	return strings.TrimSpace(string(raw))
}

func auditLogQuery(params ListAIGatewayAuditLogsParams) string {
	values := url.Values{}
	addQueryString(values, "actorType", params.ActorType)
	addQueryString(values, "actorId", params.ActorID)
	addQueryString(values, "aiClientId", params.AIClientID)
	addQueryString(values, "skillId", params.SkillID)
	addQueryString(values, "toolName", params.ToolName)
	addQueryString(values, "approvalRequestId", params.ApprovalRequestID)
	addQueryString(values, "riskLevel", string(params.RiskLevel))
	addQueryString(values, "result", params.Result)
	addQueryString(values, "action", params.Action)
	addQueryTime(values, "from", params.From)
	addQueryTime(values, "to", params.To)
	addQueryInt(values, "limit", params.Limit)
	return encodeQuery(values)
}

func approvalRequestQuery(params ListAIGatewayApprovalRequestsParams) string {
	values := url.Values{}
	addQueryString(values, "id", params.ID)
	addQueryString(values, "status", params.Status)
	addQueryString(values, "actorType", params.ActorType)
	addQueryString(values, "actorId", params.ActorID)
	addQueryString(values, "aiClientId", params.AIClientID)
	addQueryString(values, "skillId", params.SkillID)
	addQueryString(values, "toolName", params.ToolName)
	addQueryString(values, "riskLevel", string(params.RiskLevel))
	addQueryString(values, "strategy", params.Strategy)
	addQueryTime(values, "from", params.From)
	addQueryTime(values, "to", params.To)
	addQueryInt(values, "limit", params.Limit)
	return encodeQuery(values)
}

func governanceStatusQuery(params GetAIGatewayGovernanceStatusParams) string {
	values := url.Values{}
	addQueryInt(values, "windowHours", params.WindowHours)
	return encodeQuery(values)
}

func personalAccessTokenQuery(params ListPersonalAccessTokensParams) string {
	values := url.Values{}
	addQueryString(values, "scope", params.Scope)
	addQueryString(values, "userId", params.UserID)
	return encodeQuery(values)
}

func marketplacePluginQuery(params ListMarketplacePluginsParams) string {
	values := url.Values{}
	addQueryString(values, "q", params.Q)
	addQueryString(values, "type", params.Type)
	addQueryString(values, "publisher", params.Publisher)
	addQueryString(values, "slot", string(params.Slot))
	addQueryString(values, "bundleMode", string(params.BundleMode))
	return encodeQuery(values)
}

func computeTaskPath(domain ComputeTaskDomain, taskID string) string {
	return "/compute/tasks/" + url.PathEscape(string(domain)) + "/" + url.PathEscape(strings.TrimSpace(taskID))
}

func computeProviderInstancePath(domain ComputeProviderDomain, providerKey, instanceRef string) string {
	return "/compute/provider-instances/" + url.PathEscape(string(domain)) + "/" + url.PathEscape(strings.TrimSpace(providerKey)) + "/" + url.PathEscape(strings.TrimSpace(instanceRef))
}

func computeResourcePath(domain ComputeDomain, kind ComputeResourceKind, resourceID string) string {
	return "/compute/resources/" + url.PathEscape(string(domain)) + "/" + url.PathEscape(string(kind)) + "/" + url.PathEscape(strings.TrimSpace(resourceID))
}

func computeAccessSourceQuery(params ListComputeAccessSourcesParams) string {
	values := url.Values{}
	addQueryString(values, "sourceType", string(params.SourceType))
	addQueryString(values, "providerKey", params.ProviderKey)
	addQueryString(values, "cursor", string(params.Cursor))
	addQueryInt(values, "limit", int(params.Limit))
	return encodeQuery(values)
}

func computeProviderQuery(params ListComputeProvidersParams) string {
	values := url.Values{}
	addQueryString(values, "domain", string(params.Domain))
	addQueryString(values, "source", string(params.Source))
	addQueryString(values, "cursor", string(params.Cursor))
	addQueryInt(values, "limit", int(params.Limit))
	return encodeQuery(values)
}

func computeProviderInstanceQuery(params ListComputeProviderInstancesParams) string {
	values := url.Values{}
	addQueryString(values, "domain", string(params.Domain))
	addQueryString(values, "providerKey", params.ProviderKey)
	addQueryString(values, "cursor", string(params.Cursor))
	addQueryInt(values, "limit", int(params.Limit))
	return encodeQuery(values)
}

func computeRelationQuery(params ListComputeResourceRelationsParams) string {
	values := url.Values{}
	addQueryString(values, "cursor", string(params.Cursor))
	addQueryInt(values, "limit", int(params.Limit))
	return encodeQuery(values)
}

func computeTaskQuery(params ListComputeTasksParams) string {
	values := url.Values{}
	addQueryString(values, "domain", string(params.Domain))
	addQueryString(values, "providerKey", params.ProviderKey)
	addQueryString(values, "status", string(params.Status))
	addQueryString(values, "category", string(params.Category))
	addQueryString(values, "resourceKind", params.ResourceKind)
	addQueryString(values, "resourceId", params.ResourceID)
	addQueryString(values, "sortBy", params.SortBy)
	addQueryString(values, "sortOrder", string(params.SortOrder))
	addQueryString(values, "cursor", string(params.Cursor))
	addQueryInt(values, "limit", int(params.Limit))
	return encodeQuery(values)
}

func idempotencyHeader(key string) http.Header {
	return http.Header{"Idempotency-Key": []string{strings.TrimSpace(key)}}
}

func computeMutationKey(domain ComputeTaskDomain, taskID, action string, req ComputeTaskMutationRequest) string {
	payload, _ := json.Marshal(req)
	sum := sha256.Sum256([]byte(string(domain) + "\x00" + strings.TrimSpace(taskID) + "\x00" + action + "\x00" + string(payload)))
	return fmt.Sprintf("compute-%x", sum)
}

func addQueryString(values url.Values, key, value string) {
	if value != "" {
		values.Set(key, value)
	}
}

func addQueryInt(values url.Values, key string, value int) {
	if value != 0 {
		values.Set(key, strconv.Itoa(value))
	}
}

func addQueryTime(values url.Values, key string, value time.Time) {
	if !value.IsZero() {
		values.Set(key, value.Format(time.RFC3339Nano))
	}
}

func encodeQuery(values url.Values) string {
	if len(values) == 0 {
		return ""
	}
	return "?" + values.Encode()
}
