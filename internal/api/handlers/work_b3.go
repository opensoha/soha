package handlers

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	domainwork "github.com/opensoha/soha/internal/domain/work"
)

func (h *WorkHandler) ListCatalogAssets(c *gin.Context) {
	items, err := h.service.ListCatalogAssets(
		c.Request.Context(),
		apiMiddleware.PrincipalFromContext(c),
		domainwork.CatalogFilter{
			Kind:   c.Query("kind"),
			TeamID: c.Query("teamId"),
			Search: c.Query("search"),
		},
	)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, items)
}

func (h *WorkHandler) PublishCatalogAsset(c *gin.Context) {
	var req domainwork.CatalogAssetPublishRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid work catalog asset payload")
		return
	}
	item, err := h.service.PublishCatalogAsset(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusCreated, item)
}

func (h *WorkHandler) CloneCatalogAsset(c *gin.Context) {
	res, err := h.service.CloneCatalogAsset(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("assetID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, res)
}

func (h *WorkHandler) ListProjectThreads(c *gin.Context) {
	items, err := h.service.ListProjectThreads(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("projectID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, items)
}

func (h *WorkHandler) CreateProjectThread(c *gin.Context) {
	var req domainwork.ProjectThreadCreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid work project thread payload")
		return
	}
	item, err := h.service.CreateProjectThread(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("projectID"), req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusCreated, item)
}

func (h *WorkHandler) ResolveProjectThread(c *gin.Context) {
	var req domainwork.ProjectThreadResolveRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid work thread resolve payload")
		return
	}
	item, err := h.service.ResolveProjectThread(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("projectID"), c.Param("threadID"), req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *WorkHandler) ListMemories(c *gin.Context) {
	items, err := h.service.ListMemories(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Query("scope"), c.Query("projectId"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, items)
}

func (h *WorkHandler) UpsertMemory(c *gin.Context) {
	var req domainwork.MemoryUpsertRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid work memory payload")
		return
	}
	item, err := h.service.UpsertMemory(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *WorkHandler) DeleteMemory(c *gin.Context) {
	ack, err := h.service.DeleteMemory(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("memoryID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, ack)
}

func (h *WorkHandler) ListMaterials(c *gin.Context) {
	favOnly := c.Query("favoriteOnly") == "true" || c.Query("favoriteOnly") == "1"
	items, err := h.service.ListMaterials(
		c.Request.Context(),
		apiMiddleware.PrincipalFromContext(c),
		domainwork.MaterialFilter{
			SpaceName:    c.Query("spaceName"),
			Category:     c.Query("category"),
			FavoriteOnly: favOnly,
			Search:       c.Query("search"),
		},
	)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, items)
}

func (h *WorkHandler) SetMaterialFavorite(c *gin.Context) {
	var req domainwork.MaterialFavoriteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid work material favorite payload")
		return
	}
	item, err := h.service.SetMaterialFavorite(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("artifactID"), req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *WorkHandler) GetAdminOverview(c *gin.Context) {
	ov, err := h.service.GetAdminOverview(c.Request.Context(), apiMiddleware.PrincipalFromContext(c))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, ov)
}

func (h *WorkHandler) ListAdminSessions(c *gin.Context) {
	limit := 0
	if raw := c.Query("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 200 {
			apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "limit must be between 1 and 200")
			return
		}
		limit = parsed
	}
	items, err := h.service.ListAdminSessions(
		c.Request.Context(),
		apiMiddleware.PrincipalFromContext(c),
		domainwork.AdminSessionFilter{
			Search:    c.Query("search"),
			Tag:       c.Query("tag"),
			DLPStatus: c.Query("dlpStatus"),
			UserID:    c.Query("userId"),
			Limit:     limit,
		},
	)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, items)
}

func (h *WorkHandler) GetAdminSessionDetail(c *gin.Context) {
	detail, err := h.service.GetAdminSessionDetail(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("sessionID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, detail)
}

func (h *WorkHandler) UpdateSessionTags(c *gin.Context) {
	var req domainwork.SessionTagsUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid work session tags payload")
		return
	}
	summary, err := h.service.UpdateSessionTags(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("sessionID"), req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, summary)
}

func (h *WorkHandler) ExtractSessionSkill(c *gin.Context) {
	var req domainwork.SessionExtractSkillRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid work skill extraction payload")
		return
	}
	rec, err := h.service.ExtractSessionSkill(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("sessionID"), req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusCreated, rec)
}

func (h *WorkHandler) PromoteSessionDataset(c *gin.Context) {
	var req domainwork.SessionPromoteDatasetRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid work dataset promotion payload")
		return
	}
	rec, err := h.service.PromoteSessionDataset(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("sessionID"), req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusCreated, rec)
}
