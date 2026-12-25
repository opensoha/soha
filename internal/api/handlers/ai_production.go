package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	appaccess "github.com/opensoha/soha/internal/application/access"
	appaiproduction "github.com/opensoha/soha/internal/application/aiproduction"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type AIProductionHandler struct {
	service        *appaiproduction.Service
	auth           EvaluationAuthorizer
	features       map[string]bool
	strictFeatures bool
	featureCheck   func(string) bool
}

func NewAIProductionHandler(service *appaiproduction.Service, auth EvaluationAuthorizer, featureSets ...map[string]bool) *AIProductionHandler {
	h := &AIProductionHandler{service: service, auth: auth}
	if len(featureSets) > 0 {
		h.features = maps.Clone(featureSets[0])
		h.strictFeatures = true
	}
	return h
}

func (h *AIProductionHandler) WithFeatureChecker(checker func(string) bool) *AIProductionHandler {
	h.featureCheck = checker
	return h
}

func (h *AIProductionHandler) featureEnabled(key string) bool {
	if h == nil {
		return false
	}
	if h.featureCheck != nil {
		return h.featureCheck(key)
	}
	return !h.strictFeatures || h.features[key]
}

func (h *AIProductionHandler) requireFeature(key string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !h.featureEnabled(key) {
			apiresponse.Error(c, http.StatusNotFound, "not_found", "feature is disabled")
			c.Abort()
			return
		}
		c.Next()
	}
}

func registerProductionFeatureRoutes(group gin.IRoutes, h *AIProductionHandler, feature string, register func(gin.IRoutes)) {
	if h != nil && h.featureCheck != nil {
		if router, ok := group.(gin.IRouter); ok {
			register(router.Group("", h.requireFeature(feature)))
			return
		}
	}
	if h.featureEnabled(feature) {
		register(group)
	}
}

func RegisterAIProductionRoutes(group gin.IRoutes, h *AIProductionHandler) {
	registerProductionFeatureRoutes(group, h, "agent.fleet_rollout", func(r gin.IRoutes) {
		r.GET("/ai/agent-providers/rollouts", h.listRollouts)
		r.POST("/ai/agent-providers/rollouts", h.createRollout)
		r.POST("/ai/agent-providers/rollouts/:rolloutID/:action", h.transitionRollout)
	})
	registerProductionFeatureRoutes(group, h, "agent.conformance_suite", func(r gin.IRoutes) {
		r.GET("/ai/agent-providers/conformance-runs", h.listConformance)
		r.POST("/ai/agent-providers/conformance-runs", h.createConformance)
	})
	registerProductionFeatureRoutes(group, h, "agent.environment_management", func(r gin.IRoutes) {
		r.GET("/ai/environments/templates", h.listEnvironmentTemplates)
		r.POST("/ai/environments/templates", h.putEnvironmentTemplate)
		r.GET("/ai/environments/leases", h.listEnvironmentLeases)
		r.POST("/ai/environments/leases/:leaseID/release", h.releaseEnvironmentLease)
		r.POST("/ai/environments/gc", h.gcEnvironments)
	})
	registerProductionFeatureRoutes(group, h, "ai.production_operations", func(r gin.IRoutes) {
		r.GET("/ai/operations", h.listOperations)
		r.POST("/ai/operations", h.startOperation)
		r.GET("/ai/operations/runbook-evidence", h.listRunbookEvidence)
		r.POST("/ai/knowledge-bases/:baseID/rebuild", h.rebuildKnowledgeBase)
	})
}
func (h *AIProductionHandler) allowed(c *gin.Context, permissions ...string) bool {
	if h == nil || h.service == nil || h.auth == nil {
		apiresponse.Error(c, http.StatusServiceUnavailable, "service_unavailable", "AI production control plane unavailable")
		return false
	}
	err := h.auth.AuthorizeAny(c, apiMiddleware.PrincipalFromContext(c), permissions...)
	if err == nil {
		return true
	}
	if errors.Is(err, apperrors.ErrAccessDenied) {
		apiresponse.Error(c, http.StatusForbidden, "forbidden", "AI production access denied")
	} else {
		apiresponse.Error(c, http.StatusServiceUnavailable, "service_unavailable", "AI production authorization unavailable")
	}
	return false
}
func (h *AIProductionHandler) listRollouts(c *gin.Context) {
	if !h.allowed(c, appaccess.PermAIAgentFleetView) {
		return
	}
	items, err := h.service.ListRollouts(c)
	writeProductionItems(c, items, err)
}
func (h *AIProductionHandler) createRollout(c *gin.Context) {
	if !h.allowed(c, appaccess.ManagedActionPermission(appaccess.PermAIAgentFleetManage, "create")) {
		return
	}
	var input struct {
		ID               string            `json:"id"`
		Name             string            `json:"name"`
		DesiredRevision  uint64            `json:"desiredRevision"`
		PreviousRevision uint64            `json:"previousRevision"`
		Environments     []string          `json:"environments"`
		Platforms        []string          `json:"platforms"`
		Architectures    []string          `json:"architectures"`
		Labels           map[string]string `json:"labels"`
		CanaryPercent    int               `json:"canaryPercent"`
	}
	if c.ShouldBindJSON(&input) != nil {
		writeError(c, fmt.Errorf("%w: invalid provider rollout", apperrors.ErrInvalidArgument))
		return
	}
	item, err := h.service.CreateRollout(c, appaiproduction.ProviderRollout{ID: input.ID, Name: input.Name, DesiredRevision: input.DesiredRevision, PreviousRevision: input.PreviousRevision, CanaryPercent: input.CanaryPercent, Target: appaiproduction.FleetTarget{Environments: input.Environments, Platforms: input.Platforms, Architectures: input.Architectures, Labels: input.Labels}})
	writeProductionItem(c, http.StatusAccepted, item, err)
}
func (h *AIProductionHandler) transitionRollout(c *gin.Context) {
	if !h.allowed(c, appaccess.ManagedActionPermission(appaccess.PermAIAgentFleetManage, "update")) {
		return
	}
	action := c.Param("action")
	if action != "pause" && action != "resume" && action != "rollback" {
		writeError(c, fmt.Errorf("%w: invalid rollout action", apperrors.ErrInvalidArgument))
		return
	}
	item, err := h.service.TransitionRollout(c, c.Param("rolloutID"), action)
	writeProductionItem(c, http.StatusOK, item, err)
}
func (h *AIProductionHandler) listConformance(c *gin.Context) {
	if !h.allowed(c, appaccess.PermAIAgentFleetView) {
		return
	}
	items, err := h.service.ListConformanceRuns(c)
	writeProductionItems(c, items, err)
}
func (h *AIProductionHandler) createConformance(c *gin.Context) {
	if !h.allowed(c, appaccess.ManagedActionPermission(appaccess.PermAIAgentFleetManage, "create")) {
		return
	}
	var input appaiproduction.ConformanceRun
	if c.ShouldBindJSON(&input) != nil {
		writeError(c, fmt.Errorf("%w: invalid conformance run", apperrors.ErrInvalidArgument))
		return
	}
	item, err := h.service.CreateConformanceRun(c, input)
	writeProductionItem(c, http.StatusAccepted, item, err)
}
func (h *AIProductionHandler) listEnvironmentTemplates(c *gin.Context) {
	if !h.allowed(c, appaccess.PermAIEnvironmentsView) {
		return
	}
	items, err := h.service.ListEnvironmentTemplates(c)
	writeProductionItems(c, items, err)
}
func (h *AIProductionHandler) putEnvironmentTemplate(c *gin.Context) {
	if !h.allowed(c, appaccess.ManagedActionPermission(appaccess.PermAIEnvironmentsManage, "create")) {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	var body sohaapi.AIEnvironmentTemplateInput
	if decoder.Decode(&body) != nil {
		writeError(c, fmt.Errorf("%w: invalid environment template", apperrors.ErrInvalidArgument))
		return
	}
	if decoder.Decode(new(any)) != io.EOF {
		writeError(c, fmt.Errorf("%w: invalid environment template", apperrors.ErrInvalidArgument))
		return
	}
	input := appaiproduction.EnvironmentTemplate{ID: body.ID, Name: body.Name, Backend: string(body.Backend), IsolationMode: string(body.IsolationMode), PersonalDocker: body.PersonalDocker, PersonalVM: body.PersonalVM, ResourcePolicy: body.ResourcePolicy, NetworkPolicy: body.NetworkPolicy}
	item, err := h.service.PutEnvironmentTemplateForPrincipal(c, apiMiddleware.PrincipalFromContext(c), input)
	writeProductionItem(c, http.StatusCreated, item, err)
}
func (h *AIProductionHandler) listEnvironmentLeases(c *gin.Context) {
	if !h.allowed(c, appaccess.PermAIEnvironmentsView) {
		return
	}
	items, err := h.service.ListEnvironmentLeases(c)
	writeProductionItems(c, items, err)
}
func (h *AIProductionHandler) releaseEnvironmentLease(c *gin.Context) {
	if !h.allowed(c, appaccess.ManagedActionPermission(appaccess.PermAIEnvironmentsManage, "delete")) {
		return
	}
	item, err := h.service.ReleaseEnvironmentLease(c, c.Param("leaseID"))
	writeProductionItem(c, http.StatusOK, item, err)
}
func (h *AIProductionHandler) gcEnvironments(c *gin.Context) {
	if !h.allowed(c, appaccess.ManagedActionPermission(appaccess.PermAIEnvironmentsManage, "delete")) {
		return
	}
	item, err := h.service.GCEnvironmentLeases(c)
	writeProductionItem(c, http.StatusAccepted, item, err)
}
func (h *AIProductionHandler) listOperations(c *gin.Context) {
	if !h.allowed(c, appaccess.PermAIOperationsView) {
		return
	}
	items, err := h.service.ListOperations(c)
	writeProductionItems(c, items, err)
}
func (h *AIProductionHandler) startOperation(c *gin.Context) {
	if !h.allowed(c, appaccess.ManagedActionPermission(appaccess.PermAIOperationsManage, "create")) {
		return
	}
	var input appaiproduction.Operation
	if c.ShouldBindJSON(&input) != nil {
		writeError(c, fmt.Errorf("%w: invalid AI production operation", apperrors.ErrInvalidArgument))
		return
	}
	item, err := h.service.StartOperation(c, input)
	writeProductionItem(c, http.StatusAccepted, item, err)
}
func (h *AIProductionHandler) listRunbookEvidence(c *gin.Context) {
	if !h.allowed(c, appaccess.PermAIOperationsView) {
		return
	}
	items, err := h.service.ListRunbookEvidence(c)
	writeProductionItems(c, items, err)
}

func (h *AIProductionHandler) rebuildKnowledgeBase(c *gin.Context) {
	if !h.allowed(c, appaccess.PermAIKnowledgeRebuild) {
		return
	}
	baseID := strings.TrimSpace(c.Param("baseID"))
	if baseID == "" {
		writeError(c, fmt.Errorf("%w: knowledge base id is required", apperrors.ErrInvalidArgument))
		return
	}
	item, err := h.service.StartOperation(c, appaiproduction.Operation{
		Kind: "index_rebuild", TargetRef: "knowledge-base:" + baseID, RunbookID: "rag-index-rebuild",
	})
	writeProductionItem(c, http.StatusAccepted, item, err)
}
func writeProductionItem(c *gin.Context, status int, item any, err error) {
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, status, item)
}
func writeProductionItems(c *gin.Context, items any, err error) {
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}
