package directorysync

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	apierrors "github.com/opensoha/soha/internal/api/errors"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	appaccess "github.com/opensoha/soha/internal/application/access"
	appdirectorysync "github.com/opensoha/soha/internal/application/directorysync"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domain "github.com/opensoha/soha/internal/domain/directorysync"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainoperation "github.com/opensoha/soha/internal/domain/operation"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/operationentry"
	"github.com/opensoha/soha/internal/platform/requestctx"
)

type Repository interface {
	GetConnection(context.Context, string) (domain.Connection, domain.Policy, error)
	ListConnections(context.Context) ([]domain.Connection, error)
	GetRun(context.Context, string) (domain.Run, error)
	ListRuns(context.Context, string, int) ([]domain.Run, error)
	ListConflicts(context.Context, string, int) ([]domain.Conflict, error)
	ResolveConflict(context.Context, string, string, string, time.Time) error
	UnlinkIdentity(context.Context, string, string, time.Time) (domain.IdentityLinkSuppression, error)
	ClearSuppression(context.Context, string, string, time.Time) error
	GetWebhookCredential(context.Context, string) (domain.WebhookCredential, error)
	EnqueueEvent(context.Context, domain.EventEnvelope) (bool, error)
	MarkEventReceived(context.Context, string, time.Time) error
	ListEvents(context.Context, string, string, int) ([]domain.EventEnvelope, error)
	RetryEvent(context.Context, string, string, time.Time) (domain.EventEnvelope, error)
	GetRuntimeStatus(context.Context, string) (domain.RuntimeStatus, error)
	ResolveSCIMConnectionForScope(context.Context, string, string) (string, error)
	UpsertSCIMOrganization(context.Context, string, domain.Organization) error
	DeleteSCIMOrganization(context.Context, string, string) error
	UpsertSCIMPerson(context.Context, string, domain.Person) error
	DeleteSCIMPerson(context.Context, string, string) error
	ReplaceSCIMMemberships(context.Context, string, string, []string) error
	SCIMSnapshot(context.Context, string) (domain.Snapshot, error)
	TransitionRun(context.Context, string, string, domain.RunStats, string, string) error
}

type Service interface {
	PullSnapshot(context.Context, string, appdirectorysync.Connector) (domain.Snapshot, string, error)
	Preview(context.Context, string, domain.Snapshot) (domain.Plan, error)
	Apply(context.Context, string, domain.Snapshot, string) (domain.Run, domain.Plan, error)
	ApplyTriggered(context.Context, string, domain.Snapshot, string, string) (domain.Run, domain.Plan, error)
}

type ConnectionService interface {
	CreateConnection(context.Context, domainidentity.Principal, appdirectorysync.ConnectionInput) (domain.Connection, domain.Policy, error)
	UpdateConnection(context.Context, domainidentity.Principal, string, appdirectorysync.ConnectionInput) (domain.Connection, domain.Policy, error)
	ValidateConnection(context.Context, domainidentity.Principal, string) (domain.Connection, error)
}

type ConnectorFactory interface {
	Connector(string) (appdirectorysync.Connector, error)
}

type Handler struct {
	permissionResolver *appaccess.PermissionResolver
	repository         Repository
	service            Service
	connections        ConnectionService
	connectors         ConnectorFactory
	webhooks           appdirectorysync.WebhookVerifier
	now                func() time.Time
	audit              interface {
		Record(context.Context, domainaudit.Entry) error
	}
	operations interface {
		Record(context.Context, domainoperation.Entry) error
	}
}

func (h *Handler) SetRecorders(audit interface {
	Record(context.Context, domainaudit.Entry) error
}, operations interface {
	Record(context.Context, domainoperation.Entry) error
}) {
	h.audit, h.operations = audit, operations
}

func (h *Handler) SetWebhookVerifier(verifier appdirectorysync.WebhookVerifier) {
	h.webhooks = verifier
}

func New(repository Repository, service Service, connectors ConnectorFactory, connections ConnectionService) *Handler {
	h := &Handler{repository: repository, service: service, connectors: connectors, connections: connections, now: time.Now}
	if verifier, ok := connectors.(appdirectorysync.WebhookVerifier); ok {
		h.webhooks = verifier
	}
	return h
}

type connectionRequest struct {
	Name                     string         `json:"name" binding:"required"`
	ProviderType             string         `json:"providerType" binding:"required"`
	LoginProviderID          string         `json:"loginProviderId"`
	CredentialRef            string         `json:"credentialRef"`
	Enabled                  *bool          `json:"enabled"`
	Metadata                 map[string]any `json:"metadata"`
	Policy                   policyRequest  `json:"policy"`
	WebhookVerificationToken string         `json:"webhookVerificationToken"`
	WebhookEncryptKey        string         `json:"webhookEncryptKey"`
	SCIMBearerToken          string         `json:"scimBearerToken"`
	LDAPBindDN               string         `json:"ldapBindDn"`
	LDAPBindPassword         string         `json:"ldapBindPassword"`
}

type policyRequest struct {
	SyncOrganizations     *bool             `json:"syncOrganizations"`
	SyncPeople            bool              `json:"syncPeople"`
	Mode                  string            `json:"mode"`
	Schedule              string            `json:"schedule"`
	FullReconcileSchedule string            `json:"fullReconcileSchedule"`
	ProvisionMode         string            `json:"provisionMode"`
	TrustedEmailDomains   []string          `json:"trustedEmailDomains"`
	VerifiedEmailAutoLink bool              `json:"verifiedEmailAutoLink"`
	UserDisablePolicy     string            `json:"userDisablePolicy"`
	MissingObjectPolicy   string            `json:"missingObjectPolicy"`
	FieldMappings         map[string]string `json:"fieldMappings"`
}

type connectionResponse struct {
	ID              string         `json:"id"`
	Name            string         `json:"name"`
	ProviderType    string         `json:"providerType"`
	LoginProviderID string         `json:"loginProviderId,omitempty"`
	Enabled         bool           `json:"enabled"`
	Capabilities    []string       `json:"capabilities"`
	Status          string         `json:"status"`
	Metadata        map[string]any `json:"metadata,omitempty"`
	LastValidatedAt *time.Time     `json:"lastValidatedAt,omitempty"`
	CreatedBy       string         `json:"createdBy"`
	UpdatedBy       string         `json:"updatedBy"`
	CreatedAt       time.Time      `json:"createdAt"`
	UpdatedAt       time.Time      `json:"updatedAt"`
	Policy          policyResponse `json:"policy"`
}

type policyResponse struct {
	SyncOrganizations     bool              `json:"syncOrganizations"`
	SyncPeople            bool              `json:"syncPeople"`
	Mode                  string            `json:"mode"`
	Schedule              string            `json:"schedule,omitempty"`
	FullReconcileSchedule string            `json:"fullReconcileSchedule,omitempty"`
	ProvisionMode         string            `json:"provisionMode"`
	TrustedEmailDomains   []string          `json:"trustedEmailDomains"`
	VerifiedEmailAutoLink bool              `json:"verifiedEmailAutoLink"`
	UserDisablePolicy     string            `json:"userDisablePolicy"`
	MissingObjectPolicy   string            `json:"missingObjectPolicy"`
	FieldMappings         map[string]string `json:"fieldMappings"`
}

type runResponse struct {
	ID              string         `json:"id"`
	ConnectionID    string         `json:"connectionId"`
	Trigger         string         `json:"trigger"`
	Status          string         `json:"status"`
	StartedAt       *time.Time     `json:"startedAt,omitempty"`
	FinishedAt      *time.Time     `json:"finishedAt,omitempty"`
	CancelRequested bool           `json:"cancelRequested,omitempty"`
	Error           string         `json:"error,omitempty"`
	Organizations   map[string]int `json:"organizations,omitempty"`
	People          map[string]int `json:"people,omitempty"`
}

func runView(run domain.Run) runResponse {
	return runResponse{ID: run.ID, ConnectionID: run.ConnectionID, Trigger: run.Trigger, Status: run.Status, StartedAt: run.StartedAt, FinishedAt: run.FinishedAt, CancelRequested: run.CancelRequested, Error: run.ErrorSummary,
		Organizations: map[string]int{"create": run.Stats.OrganizationsCreated, "update": run.Stats.OrganizationsUpdated, "move": run.Stats.OrganizationsMoved, "archive": run.Stats.OrganizationsArchived},
		People:        map[string]int{"create": run.Stats.PeopleCreated, "update": run.Stats.PeopleUpdated, "archive": run.Stats.PeopleArchived, "conflict": run.Stats.Conflicts}}
}

func connectionView(item domain.Connection, policy domain.Policy) connectionResponse {
	return connectionResponse{ID: item.ID, Name: item.Name, ProviderType: item.ProviderType, LoginProviderID: item.LoginProviderID, Enabled: item.Enabled, Capabilities: capabilityNames(item.Capabilities), Status: item.Status, Metadata: item.Metadata, LastValidatedAt: item.LastValidatedAt, CreatedBy: item.CreatedBy, UpdatedBy: item.UpdatedBy, CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt, Policy: policyResponse{SyncOrganizations: policy.SyncOrganizations, SyncPeople: policy.SyncPeople, Mode: policy.Mode, Schedule: policy.Schedule, FullReconcileSchedule: policy.FullReconcileSchedule, ProvisionMode: policy.ProvisionMode, TrustedEmailDomains: policy.TrustedEmailDomains, VerifiedEmailAutoLink: policy.VerifiedEmailAutoLink, UserDisablePolicy: policy.UserDisablePolicy, MissingObjectPolicy: policy.MissingObjectPolicy, FieldMappings: policy.FieldMappings}}
}

func capabilityNames(c domain.Capabilities) []string {
	result := []string{}
	if c.Organizations {
		result = append(result, "organizations")
	}
	if c.People {
		result = append(result, "people")
	}
	if c.Memberships {
		result = append(result, "memberships")
	}
	if c.Events {
		result = append(result, "events")
	}
	return result
}

func (h *Handler) ListConnections(c *gin.Context) {
	items, err := h.repository.ListConnections(c.Request.Context())
	if err != nil {
		writeError(c, err)
		return
	}
	result := make([]connectionResponse, 0, len(items))
	for _, item := range items {
		_, policy, err := h.repository.GetConnection(c.Request.Context(), item.ID)
		if err != nil {
			writeError(c, err)
			return
		}
		result = append(result, connectionView(item, policy))
	}
	apiresponse.Items(c, http.StatusOK, result)
}

func (h *Handler) GetConnection(c *gin.Context) {
	item, policy, err := h.repository.GetConnection(c.Request.Context(), c.Param("connectionID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, connectionView(item, policy))
}

func (h *Handler) CreateConnection(c *gin.Context) {
	if h.connections == nil {
		writeError(c, apperrors.ErrServiceUnavailable)
		return
	}
	var request connectionRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		writeError(c, fmt.Errorf("%w: invalid directory connection payload", apperrors.ErrInvalidArgument))
		return
	}
	item, policy, err := h.connections.CreateConnection(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), request.input())
	if err != nil {
		writeError(c, normalizeError(err))
		return
	}
	apiresponse.Item(c, http.StatusCreated, connectionView(item, policy))
}

func (h *Handler) UpdateConnection(c *gin.Context) {
	if h.connections == nil {
		writeError(c, apperrors.ErrServiceUnavailable)
		return
	}
	var request connectionRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		writeError(c, fmt.Errorf("%w: invalid directory connection payload", apperrors.ErrInvalidArgument))
		return
	}
	item, policy, err := h.connections.UpdateConnection(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("connectionID"), request.input())
	if err != nil {
		writeError(c, normalizeError(err))
		return
	}
	apiresponse.Item(c, http.StatusOK, connectionView(item, policy))
}

func (h *Handler) DeleteConnection(c *gin.Context) {
	writeError(c, fmt.Errorf("%w: directory connection deletion is not implemented", apperrors.ErrUnsupportedOperation))
}

func (h *Handler) ValidateConnection(c *gin.Context) {
	if h.connections == nil {
		writeError(c, apperrors.ErrServiceUnavailable)
		return
	}
	connection, err := h.connections.ValidateConnection(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("connectionID"))
	if err != nil {
		writeError(c, normalizeError(err))
		return
	}
	apiresponse.Item(c, http.StatusOK, gin.H{"valid": true, "capabilities": capabilityNames(connection.Capabilities), "status": connection.Status, "validatedAt": connection.LastValidatedAt})
}

func (h *Handler) Preview(c *gin.Context) {
	snapshot, cursor, err := h.pull(c)
	if err != nil {
		writeError(c, err)
		return
	}
	plan, err := h.service.Preview(c.Request.Context(), c.Param("connectionID"), snapshot)
	if err != nil {
		writeError(c, normalizeError(err))
		return
	}
	organizations, people := summarizeChanges(plan.Changes)
	apiresponse.Item(c, http.StatusOK, gin.H{"connectionId": c.Param("connectionID"), "organizations": organizations, "people": people, "generatedAt": h.now().UTC(), "cursor": cursor})
}

func (h *Handler) GetRun(c *gin.Context) {
	run, err := h.repository.GetRun(c.Request.Context(), c.Param("runID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, runView(run))
}

func (h *Handler) Cancel(c *gin.Context) {
	run, err := h.repository.GetRun(c.Request.Context(), c.Param("runID"))
	if err != nil {
		writeError(c, err)
		return
	}
	if run.ConnectionID != c.Param("connectionID") {
		writeError(c, apperrors.ErrNotFound)
		return
	}
	if run.RequestCredentialID != "" {
		h.cancelOriginalSync(c, run.ID)
		return
	}
	if !domain.CanTransitionRun(run.Status, domain.RunCanceled) {
		writeError(c, fmt.Errorf("%w: run cannot be canceled from status %q", apperrors.ErrConflict, run.Status))
		return
	}
	if err := h.repository.TransitionRun(c.Request.Context(), run.ID, domain.RunCanceled, run.Stats, "canceled", "canceled by user"); err != nil {
		writeError(c, err)
		return
	}
	h.record(c, apiMiddleware.PrincipalFromContext(c), "access.directory.sync.cancel", "DirectorySyncRun", run.ID, "canceled directory synchronization")
	apiresponse.Item(c, http.StatusOK, gin.H{"id": run.ID, "status": domain.RunCanceled})
}

func (h *Handler) ListRuns(c *gin.Context) {
	runs, err := h.repository.ListRuns(c.Request.Context(), c.Param("connectionID"), 50)
	if err != nil {
		writeError(c, err)
		return
	}
	result := make([]runResponse, 0, len(runs))
	for _, run := range runs {
		result = append(result, runView(run))
	}
	apiresponse.Items(c, http.StatusOK, result)
}
func (h *Handler) ListConflicts(c *gin.Context) {
	items, err := h.repository.ListConflicts(c.Request.Context(), strings.TrimSpace(c.Query("connectionId")), 100)
	if err != nil {
		writeError(c, err)
		return
	}
	result := make([]gin.H, 0, len(items))
	for _, item := range items {
		result = append(result, gin.H{"id": item.ID, "connectionId": item.ConnectionID, "objectType": item.ObjectType, "externalId": item.ExternalID, "reason": item.Reason, "status": item.Status, "createdAt": item.CreatedAt})
	}
	apiresponse.Items(c, http.StatusOK, result)
}
func (h *Handler) ResolveConflict(c *gin.Context) {
	var request struct {
		Resolution string `json:"resolution" binding:"required"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		writeError(c, fmt.Errorf("%w: invalid conflict resolution", apperrors.ErrInvalidArgument))
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	if err := h.repository.ResolveConflict(c.Request.Context(), c.Param("conflictID"), request.Resolution, principal.UserID, h.now().UTC()); err != nil {
		writeError(c, err)
		return
	}
	h.record(c, principal, "access.directory.conflict.resolve", "DirectoryConflict", c.Param("conflictID"), "resolved directory conflict")
	apiresponse.Item(c, http.StatusOK, gin.H{"id": c.Param("conflictID"), "status": "resolved"})
}

func (h *Handler) UnlinkIdentity(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.repository.UnlinkIdentity(c.Request.Context(), c.Param("identityID"), principal.UserID, h.now().UTC())
	if err != nil {
		writeError(c, err)
		return
	}
	h.record(c, principal, "access.identity.unlink", "IdentityLink", c.Param("identityID"), "unlinked external identity and created suppression")
	apiresponse.Item(c, http.StatusOK, gin.H{"id": item.ID, "userId": item.UserID, "providerType": item.ProviderType, "providerId": item.ProviderID, "providerUserId": item.ProviderUserID, "reason": item.Reason, "createdAt": item.CreatedAt})
}

func (h *Handler) ClearSuppression(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	if err := h.repository.ClearSuppression(c.Request.Context(), c.Param("suppressionID"), principal.UserID, h.now().UTC()); err != nil {
		writeError(c, err)
		return
	}
	h.record(c, principal, "access.identity.suppression.clear", "IdentityLinkSuppression", c.Param("suppressionID"), "cleared identity link suppression")
	apiresponse.Item(c, http.StatusOK, gin.H{"id": c.Param("suppressionID"), "status": "cleared"})
}

func (h *Handler) IngestEvent(c *gin.Context) {
	connection, policy, err := h.repository.GetConnection(c.Request.Context(), c.Param("connectionID"))
	if err != nil || !connection.Enabled || policy.Mode != domain.PolicyScheduledAndRealtime || (connection.ProviderType != domain.ProviderFeishu && connection.ProviderType != domain.ProviderWeCom && connection.ProviderType != domain.ProviderDingTalk) {
		apiresponse.Error(c, http.StatusNotFound, "not_found", "directory event endpoint is unavailable")
		return
	}
	credential, err := h.repository.GetWebhookCredential(c.Request.Context(), connection.ID)
	if err != nil {
		apiresponse.Error(c, http.StatusUnauthorized, "unauthorized", "directory event credential is not configured")
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
	if err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid directory event payload")
		return
	}
	if h.webhooks == nil {
		apiresponse.Error(c, http.StatusNotFound, "not_found", "directory event endpoint is unavailable")
		return
	}
	verified, err := h.webhooks.VerifyEvent(connection.ProviderType, credential, appdirectorysync.WebhookRequest{
		Headers: c.Request.Header,
		Query:   c.Request.URL.Query(),
		Body:    body,
		Now:     h.now().UTC(),
	})
	if err != nil {
		apiresponse.Error(c, http.StatusUnauthorized, "unauthorized", "invalid directory event")
		return
	}
	if verified.Challenge != "" {
		c.JSON(http.StatusOK, gin.H{"challenge": verified.Challenge})
		_ = h.repository.MarkEventReceived(c.Request.Context(), connection.ID, h.now().UTC())
		return
	}
	if verified.ProviderEventID == "" {
		_ = h.repository.MarkEventReceived(c.Request.Context(), connection.ID, h.now().UTC())
		return
	}
	now := h.now().UTC()
	queued, err := h.repository.EnqueueEvent(c.Request.Context(), domain.EventEnvelope{ID: uuid.NewString(), ConnectionID: connection.ID, ProviderEventID: verified.ProviderEventID, EventType: verified.EventType, OccurredAt: verified.OccurredAt, ReceivedAt: now, Status: "queued", Payload: verified.Payload})
	if err != nil {
		writeError(c, err)
		return
	}
	_ = h.repository.MarkEventReceived(c.Request.Context(), connection.ID, now)
	apiresponse.Item(c, http.StatusAccepted, gin.H{"accepted": true, "duplicate": !queued})
}

func (h *Handler) VerifyEventEndpoint(c *gin.Context) {
	connection, policy, err := h.repository.GetConnection(c.Request.Context(), c.Param("connectionID"))
	if err != nil || !connection.Enabled || connection.ProviderType != domain.ProviderWeCom || policy.Mode != domain.PolicyScheduledAndRealtime || h.webhooks == nil {
		apiresponse.Error(c, http.StatusNotFound, "not_found", "directory event endpoint is unavailable")
		return
	}
	credential, err := h.repository.GetWebhookCredential(c.Request.Context(), connection.ID)
	if err != nil {
		apiresponse.Error(c, http.StatusUnauthorized, "unauthorized", "directory event credential is not configured")
		return
	}
	plain, err := h.webhooks.VerifyEndpointChallenge(connection.ProviderType, credential, appdirectorysync.WebhookRequest{
		Headers: c.Request.Header,
		Query:   c.Request.URL.Query(),
		Now:     h.now().UTC(),
	})
	if err != nil {
		apiresponse.Error(c, http.StatusUnauthorized, "unauthorized", "invalid directory event")
		return
	}
	c.Data(http.StatusOK, "text/plain; charset=utf-8", plain)
}

func (h *Handler) RuntimeStatus(c *gin.Context) {
	status, err := h.repository.GetRuntimeStatus(c.Request.Context(), c.Param("connectionID"))
	if err != nil {
		writeError(c, err)
		return
	}
	callbackStatus := "not_configured"
	if status.WebhookConfigured {
		callbackStatus = "awaiting_event"
	}
	if status.WebhookVerifiedAt != nil {
		callbackStatus = "verified"
	}
	data := gin.H{"connectionId": c.Param("connectionID"), "callbackUrl": "/api/v1/integrations/directory/" + c.Param("connectionID") + "/events", "callbackConfigured": status.WebhookConfigured, "callbackStatus": callbackStatus, "queuedEvents": status.QueuedEvents, "failedEvents": status.FailedEvents, "needsFullReconcile": status.ReconcileRequired}
	if status.WebhookVerifiedAt != nil {
		data["callbackVerifiedAt"] = status.WebhookVerifiedAt
	}
	if status.LastEventAt != nil {
		data["lastEventAt"] = status.LastEventAt
	}
	if status.ReconcileReason != "" {
		data["reconcileReason"] = status.ReconcileReason
	}
	if status.LastIncrementalRun != nil {
		data["lastIncrementalRun"] = runSummary(*status.LastIncrementalRun)
	}
	if status.LastFullRun != nil {
		data["lastFullRun"] = runSummary(*status.LastFullRun)
	}
	apiresponse.Item(c, http.StatusOK, data)
}

func (h *Handler) ListEvents(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	status := strings.TrimSpace(c.Query("status"))
	if limit < 1 || limit > 200 || (status != "" && status != "queued" && status != "processing" && status != "succeeded" && status != "failed") {
		writeError(c, fmt.Errorf("%w: invalid directory event filter", apperrors.ErrInvalidArgument))
		return
	}
	items, err := h.repository.ListEvents(c.Request.Context(), c.Param("connectionID"), status, limit)
	if err != nil {
		writeError(c, err)
		return
	}
	result := make([]gin.H, 0, len(items))
	for _, item := range items {
		result = append(result, eventView(item))
	}
	apiresponse.Items(c, http.StatusOK, result)
}

func (h *Handler) RetryEvent(c *gin.Context) {
	item, err := h.repository.RetryEvent(c.Request.Context(), c.Param("connectionID"), c.Param("eventID"), h.now().UTC())
	if err != nil {
		writeError(c, err)
		return
	}
	h.record(c, apiMiddleware.PrincipalFromContext(c), "access.directory.event.retry", "DirectoryEvent", c.Param("eventID"), "queued directory event retry")
	apiresponse.Item(c, http.StatusOK, eventView(item))
}

func eventView(item domain.EventEnvelope) gin.H {
	data := gin.H{"id": item.ID, "providerEventId": item.ProviderEventID, "eventType": item.EventType, "status": item.Status, "attempts": item.Attempts, "occurredAt": item.OccurredAt, "receivedAt": item.ReceivedAt}
	if item.ErrorSummary != "" {
		data["errorSummary"] = item.ErrorSummary
	}
	if item.ProcessedAt != nil {
		data["processedAt"] = item.ProcessedAt
	}
	if item.NextAttemptAt != nil {
		data["nextAttemptAt"] = item.NextAttemptAt
	}
	return data
}

func runSummary(run domain.Run) gin.H {
	data := gin.H{"id": run.ID, "connectionId": run.ConnectionID, "trigger": run.Trigger, "mode": run.Mode, "status": run.Status}
	if run.StartedAt != nil {
		data["startedAt"] = run.StartedAt
	}
	if run.FinishedAt != nil {
		data["finishedAt"] = run.FinishedAt
	}
	if run.ErrorSummary != "" {
		data["errorSummary"] = run.ErrorSummary
	}
	return data
}

func (h *Handler) unsupported(c *gin.Context, operation string) {
	writeError(c, fmt.Errorf("%w: %s is not implemented", apperrors.ErrUnsupportedOperation, operation))
}

func summarizeChanges(changes []domain.Change) (map[string]int, map[string]int) {
	organizations := map[string]int{}
	people := map[string]int{}
	for _, change := range changes {
		target := organizations
		if change.Kind == "person" {
			target = people
		} else if change.Kind != "organization" {
			continue
		}
		action := change.Action
		if action == domain.ChangeRestore {
			action = domain.ChangeUpdate
		}
		if action == domain.ChangeNoop {
			action = "skip"
		}
		target[action]++
	}
	return organizations, people
}

func (h *Handler) pull(c *gin.Context) (domain.Snapshot, string, error) {
	connection, _, err := h.repository.GetConnection(c.Request.Context(), c.Param("connectionID"))
	if err != nil {
		return domain.Snapshot{}, "", err
	}
	connector, err := h.connectors.Connector(connection.ProviderType)
	if err != nil {
		return domain.Snapshot{}, "", normalizeError(err)
	}
	snapshot, cursor, err := h.service.PullSnapshot(c.Request.Context(), connection.ID, connector)
	if err != nil {
		return domain.Snapshot{}, "", appdirectorysync.ConnectorError("pull directory snapshot failed", err)
	}
	return snapshot, cursor, nil
}

func (r connectionRequest) input() appdirectorysync.ConnectionInput {
	return appdirectorysync.ConnectionInput{
		Name: r.Name, ProviderType: r.ProviderType, LoginProviderID: r.LoginProviderID,
		CredentialRef: r.CredentialRef, Enabled: r.Enabled, Metadata: r.Metadata,
		Policy:                   appdirectorysync.ConnectionPolicyInput(r.Policy),
		WebhookVerificationToken: r.WebhookVerificationToken, WebhookEncryptKey: r.WebhookEncryptKey,
		SCIMBearerToken: r.SCIMBearerToken, LDAPBindDN: r.LDAPBindDN, LDAPBindPassword: r.LDAPBindPassword,
	}
}

func (h *Handler) record(c *gin.Context, principal domainidentity.Principal, operationType, resourceKind, targetID, summary string) {
	meta := requestctx.FromContext(c.Request.Context())
	if h.audit != nil {
		_ = h.audit.Record(c.Request.Context(), domainaudit.Entry{ActorID: principal.UserID, ActorName: principal.UserName, Roles: principal.Roles, Teams: principal.Teams, ResourceKind: resourceKind, ResourceName: targetID, Action: strings.TrimPrefix(operationType, "access."), Result: "success", Summary: summary, RequestPath: meta.Path, RequestMethod: meta.Method, RequestID: meta.RequestID, SourceIP: meta.SourceIP, Metadata: map[string]any{"targetId": targetID, "source": meta.Source}})
	}
	if h.operations != nil {
		_ = h.operations.Record(c.Request.Context(), operationentry.New(c.Request.Context(), principal, operationType, map[string]any{"module": "access", "resourceKind": resourceKind, "targetId": targetID}, "success", summary, map[string]any{"targetId": targetID}))
	}
}

func normalizeError(err error) error {
	if errors.Is(err, domain.ErrInvalidPolicy) || errors.Is(err, domain.ErrInvalidSnapshot) || errors.Is(err, domain.ErrPeopleSyncDisabled) {
		return fmt.Errorf("%w: %v", apperrors.ErrInvalidArgument, err)
	}
	return err
}

func writeError(c *gin.Context, err error) {
	_ = c.Error(err)
	apiresponse.Error(
		c,
		apierrors.StatusCode(err),
		apierrors.Code(err),
		apierrors.Message(err, apierrors.RequestLanguage(c.Request)),
	)
}
