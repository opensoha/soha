package handlers

import (
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	appaccess "github.com/opensoha/soha/internal/application/access"
	appcollab "github.com/opensoha/soha/internal/application/collaboration"
	domaincollab "github.com/opensoha/soha/internal/domain/collaboration"
)

type CollaborationHandler struct {
	service     *appcollab.Service
	permissions *appaccess.PermissionResolver
}

func NewCollaborationHandler(service *appcollab.Service, permissions *appaccess.PermissionResolver) *CollaborationHandler {
	return &CollaborationHandler{service: service, permissions: permissions}
}

func (h *CollaborationHandler) requireManage(c *gin.Context) bool {
	if err := appaccess.AuthorizeRuntimePermission(c.Request.Context(), h.permissions, principal(c), appaccess.PermAssetCollaborationManage); err != nil {
		writeError(c, err)
		return false
	}
	return true
}

func (h *CollaborationHandler) ListProviders(c *gin.Context) {
	if !h.requireManage(c) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": h.service.ListProviders()})
}

func (h *CollaborationHandler) ListFeishuTemplates(c *gin.Context) {
	if !h.requireManage(c) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": h.service.ListFeishuTemplates()})
}

func (h *CollaborationHandler) ListBindings(c *gin.Context) {
	if !h.requireManage(c) {
		return
	}
	items, err := h.service.ListBindings(c.Request.Context())
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]gin.H, 0, len(items))
	for _, b := range items {
		out = append(out, gin.H{
			"id": b.ID, "providerId": b.ProviderID, "displayName": b.DisplayName,
			"enabled": b.Enabled, "capabilities": b.Capabilities,
			"directoryConnectionId": b.DirectoryConnectionID, "config": b.Config,
			"secretRefId": b.SecretRefID, "webhookVerifyKeyRef": b.WebhookVerifyKeyRef,
			"webhookPath": b.WebhookPath(), "lastHealthStatus": b.LastHealthStatus,
			"lastHealthCheckedAt": b.LastHealthCheckedAt,
		})
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *CollaborationHandler) GetBinding(c *gin.Context) {
	if !h.requireManage(c) {
		return
	}
	b, err := h.service.GetBinding(c.Request.Context(), c.Param("bindingId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"id": b.ID, "providerId": b.ProviderID, "displayName": b.DisplayName,
		"enabled": b.Enabled, "capabilities": b.Capabilities,
		"directoryConnectionId": b.DirectoryConnectionID, "config": b.Config,
		"secretRefId": b.SecretRefID, "webhookVerifyKeyRef": b.WebhookVerifyKeyRef,
		"webhookPath": b.WebhookPath(), "lastHealthStatus": b.LastHealthStatus,
		"lastHealthCheckedAt": b.LastHealthCheckedAt,
	}})
}

func (h *CollaborationHandler) CreateBinding(c *gin.Context) {
	if !h.requireManage(c) {
		return
	}
	var body domaincollab.BindingInput
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid collaboration payload")
		return
	}
	b, err := h.service.CreateBinding(c.Request.Context(), body)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": gin.H{
		"id": b.ID, "providerId": b.ProviderID, "displayName": b.DisplayName,
		"enabled": b.Enabled, "capabilities": b.Capabilities,
		"directoryConnectionId": b.DirectoryConnectionID, "config": b.Config,
		"secretRefId": b.SecretRefID, "webhookVerifyKeyRef": b.WebhookVerifyKeyRef,
		"webhookPath": b.WebhookPath(), "lastHealthStatus": b.LastHealthStatus,
	}})
}

func (h *CollaborationHandler) UpdateBinding(c *gin.Context) {
	if !h.requireManage(c) {
		return
	}
	var body domaincollab.BindingInput
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid collaboration payload")
		return
	}
	b, err := h.service.UpdateBinding(c.Request.Context(), c.Param("bindingId"), body)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"id": b.ID, "providerId": b.ProviderID, "displayName": b.DisplayName,
		"enabled": b.Enabled, "capabilities": b.Capabilities,
		"directoryConnectionId": b.DirectoryConnectionID, "config": b.Config,
		"webhookPath": b.WebhookPath(), "lastHealthStatus": b.LastHealthStatus,
	}})
}

func (h *CollaborationHandler) DeleteBinding(c *gin.Context) {
	if !h.requireManage(c) {
		return
	}
	if err := h.service.DeleteBinding(c.Request.Context(), c.Param("bindingId")); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *CollaborationHandler) CheckHealth(c *gin.Context) {
	if !h.requireManage(c) {
		return
	}
	res, err := h.service.CheckHealth(c.Request.Context(), c.Param("bindingId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func (h *CollaborationHandler) VerifyTemplate(c *gin.Context) {
	if !h.requireManage(c) {
		return
	}
	var body struct {
		TemplateCode string            `json:"templateCode"`
		FieldMapping map[string]string `json:"fieldMapping"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid collaboration payload")
		return
	}
	res, err := h.service.VerifyTemplate(c.Request.Context(), c.Param("bindingId"), body.TemplateCode, body.FieldMapping)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func (h *CollaborationHandler) ListApprovalRules(c *gin.Context) {
	if !h.requireManage(c) {
		return
	}
	items, err := h.service.ListApprovalRules(c.Request.Context())
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *CollaborationHandler) UpsertApprovalRule(c *gin.Context) {
	if !h.requireManage(c) {
		return
	}
	var body domaincollab.ApprovalRule
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid collaboration payload")
		return
	}
	body.UpdatedBy = principal(c).UserID
	item, err := h.service.UpsertApprovalRule(c.Request.Context(), body)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

// ReceiveWebhook handles public callbacks for both built-in Feishu and
// Marketplace collaboration.provider plugins (proxied over private RPC).
func (h *CollaborationHandler) ReceiveWebhook(c *gin.Context) {
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, appcollab.MaxWebhookBodyBytes+1))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "failed to read webhook body"})
		return
	}
	res, err := h.service.HandleWebhook(c.Request.Context(), c.Param("providerId"), c.Param("bindingId"), domaincollab.WebhookRawRequest{
		Method:  c.Request.Method,
		Headers: c.Request.Header,
		Query:   c.Request.URL.Query(),
		Body:    body,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	if res.ChallengeStatus > 0 {
		contentType := "application/json"
		if c.Request.Method == http.MethodGet {
			contentType = "text/plain; charset=utf-8"
		}
		c.Data(res.ChallengeStatus, contentType, res.ChallengeBody)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "events": len(res.Events)})
}
