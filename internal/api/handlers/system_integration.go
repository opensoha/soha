package handlers

import (
	"context"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	appsystemintegration "github.com/opensoha/soha/internal/application/systemintegration"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domain "github.com/opensoha/soha/internal/domain/systemintegration"
)

type SystemIntegrationService interface {
	ListStorageDrivers(context.Context, domainidentity.Principal) ([]sohaapi.StorageDriverDescriptor, error)
	List(context.Context, domainidentity.Principal, domain.Filter) ([]sohaapi.SystemIntegration, error)
	Get(context.Context, domainidentity.Principal, string) (sohaapi.SystemIntegration, error)
	Create(context.Context, domainidentity.Principal, sohaapi.SystemIntegrationCreateRequest) (sohaapi.SystemIntegration, error)
	Update(context.Context, domainidentity.Principal, string, domain.UpdateInput) (sohaapi.SystemIntegration, error)
	Delete(context.Context, domainidentity.Principal, string) error
	Test(context.Context, domainidentity.Principal, string) (sohaapi.SystemIntegrationTestResult, error)
}

type SystemIntegrationOAuthService interface {
	BeginOAuth(context.Context, domainidentity.Principal, string) (sohaapi.SystemIntegrationOAuthAuthorization, error)
	CompleteOAuth(context.Context, appsystemintegration.OAuthCallbackInput) (string, error)
}

type SourceConnectionService interface {
	ListSourceConnections(context.Context, domainidentity.Principal) ([]sohaapi.SourceConnection, error)
	GetSourceConnection(context.Context, domainidentity.Principal, string) (sohaapi.SourceConnection, error)
	ListSourceRepositories(context.Context, domainidentity.Principal, string, string, string, int) ([]sohaapi.SourceRepository, string, error)
	ListSourceBranches(context.Context, domainidentity.Principal, string, string, string, int) ([]sohaapi.SourceBranch, error)
	ListSourceTags(context.Context, domainidentity.Principal, string, string, string, int) ([]sohaapi.SourceTag, error)
	ListSourceCommits(context.Context, domainidentity.Principal, string, string, string, string, int, int) (sohaapi.SourceCommitListEnvelope, error)
	GetSourceFile(context.Context, domainidentity.Principal, string, string, string, string) (sohaapi.SourceFile, error)
}

type SystemIntegrationHandler struct {
	integrations SystemIntegrationService
	oauth        SystemIntegrationOAuthService
	sources      SourceConnectionService
}

func NewSystemIntegrationHandler(service interface {
	SystemIntegrationService
	SystemIntegrationOAuthService
	SourceConnectionService
}) *SystemIntegrationHandler {
	return &SystemIntegrationHandler{integrations: service, oauth: service, sources: service}
}

func (h *SystemIntegrationHandler) ListStorageDrivers(c *gin.Context) {
	items, err := h.integrations.ListStorageDrivers(c.Request.Context(), apiMiddleware.PrincipalFromContext(c))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}

func (h *SystemIntegrationHandler) List(c *gin.Context) {
	filter := domain.Filter{Category: c.Query("category"), ProviderType: c.Query("providerType")}
	if value, ok := c.GetQuery("enabled"); ok {
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "enabled must be a boolean")
			return
		}
		filter.Enabled = &parsed
	}
	items, err := h.integrations.List(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), filter)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}

func (h *SystemIntegrationHandler) Get(c *gin.Context) {
	item, err := h.integrations.Get(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("integrationID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *SystemIntegrationHandler) Create(c *gin.Context) {
	var request sohaapi.SystemIntegrationCreateRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid system integration payload")
		return
	}
	item, err := h.integrations.Create(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), request)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusCreated, item)
}

type systemIntegrationUpdateRequest struct {
	ExpectedVersion     int64                                          `json:"expectedVersion" binding:"required"`
	Name                *string                                        `json:"name"`
	Description         *string                                        `json:"description"`
	Enabled             *bool                                          `json:"enabled"`
	Configuration       *[]sohaapi.SystemIntegrationConfigurationField `json:"configuration"`
	Credentials         []sohaapi.SystemIntegrationCredentialInput     `json:"credentials"`
	ClearCredentialKeys []string                                       `json:"clearCredentialKeys"`
}

func (h *SystemIntegrationHandler) Update(c *gin.Context) {
	var request systemIntegrationUpdateRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid system integration payload")
		return
	}
	item, err := h.integrations.Update(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("integrationID"), domain.UpdateInput{
		ExpectedVersion: request.ExpectedVersion, Name: request.Name, Description: request.Description, Enabled: request.Enabled,
		Configuration: request.Configuration, Credentials: request.Credentials, ClearCredentialKeys: request.ClearCredentialKeys,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *SystemIntegrationHandler) Delete(c *gin.Context) {
	if err := h.integrations.Delete(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("integrationID")); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *SystemIntegrationHandler) Test(c *gin.Context) {
	item, err := h.integrations.Test(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("integrationID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *SystemIntegrationHandler) BeginOAuth(c *gin.Context) {
	item, err := h.oauth.BeginOAuth(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("integrationID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *SystemIntegrationHandler) CompleteGitLabOAuth(c *gin.Context) {
	redirectURL, err := h.oauth.CompleteOAuth(c.Request.Context(), appsystemintegration.OAuthCallbackInput{
		Code:              c.Query("code"),
		State:             c.Query("state"),
		ProviderError:     c.Query("error"),
		ProviderErrorText: c.Query("error_description"),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.Redirect(http.StatusFound, redirectURL)
}

func (h *SystemIntegrationHandler) ListSources(c *gin.Context) {
	items, err := h.sources.ListSourceConnections(c.Request.Context(), apiMiddleware.PrincipalFromContext(c))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}

func (h *SystemIntegrationHandler) GetSource(c *gin.Context) {
	item, err := h.sources.GetSourceConnection(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("sourceConnectionID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *SystemIntegrationHandler) ListRepositories(c *gin.Context) {
	items, cursor, err := h.sources.ListSourceRepositories(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("sourceConnectionID"), c.Query("search"), c.Query("cursor"), parseLimit(c.Query("limit"), 50))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.JSON(c, http.StatusOK, sohaapi.SourceRepositoryListEnvelope{Items: items, NextCursor: cursor})
}

func (h *SystemIntegrationHandler) ListBranches(c *gin.Context) {
	items, err := h.sources.ListSourceBranches(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("sourceConnectionID"), c.Param("repositoryID"), c.Query("search"), parseLimit(c.Query("limit"), 50))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}

func (h *SystemIntegrationHandler) ListTags(c *gin.Context) {
	items, err := h.sources.ListSourceTags(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("sourceConnectionID"), c.Param("repositoryID"), c.Query("search"), parseLimit(c.Query("limit"), 50))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}

func (h *SystemIntegrationHandler) ListCommits(c *gin.Context) {
	page := 1
	if raw := c.Query("page"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "page must be a positive integer")
			return
		}
		page = parsed
	}
	envelope, err := h.sources.ListSourceCommits(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("sourceConnectionID"), c.Param("repositoryID"), c.Query("ref"), c.Query("search"), page, parseLimit(c.Query("limit"), 50))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.JSON(c, http.StatusOK, envelope)
}

func (h *SystemIntegrationHandler) GetFile(c *gin.Context) {
	item, err := h.sources.GetSourceFile(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("sourceConnectionID"), c.Param("repositoryID"), c.Query("ref"), c.Query("path"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
