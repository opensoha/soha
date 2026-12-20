package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	domainwork "github.com/opensoha/soha/internal/domain/work"
)

func (h *WorkHandler) GetMySeatStatus(c *gin.Context) {
	status, err := h.service.GetMySeatStatus(c.Request.Context(), apiMiddleware.PrincipalFromContext(c))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, status)
}

func (h *WorkHandler) AcceptInvite(c *gin.Context) {
	status, err := h.service.AcceptInvite(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("code"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, status)
}

func (h *WorkHandler) ListAdminSeats(c *gin.Context) {
	overview, err := h.service.ListAdminSeats(c.Request.Context(), apiMiddleware.PrincipalFromContext(c))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, overview)
}

func (h *WorkHandler) UpsertAdminSeat(c *gin.Context) {
	var req domainwork.SeatGrantRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid work seat grant payload")
		return
	}
	seat, err := h.service.UpsertAdminSeat(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, seat)
}

func (h *WorkHandler) RevokeAdminSeat(c *gin.Context) {
	seat, err := h.service.RevokeAdminSeat(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("userID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, seat)
}

func (h *WorkHandler) UpdateSeatSettings(c *gin.Context) {
	var req domainwork.SeatSettingsUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid work seat settings payload")
		return
	}
	settings, err := h.service.UpdateSeatSettings(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, settings)
}

func (h *WorkHandler) ListAdminInvites(c *gin.Context) {
	items, err := h.service.ListAdminInvites(c.Request.Context(), apiMiddleware.PrincipalFromContext(c))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, items)
}

func (h *WorkHandler) CreateAdminInvite(c *gin.Context) {
	var req domainwork.InviteCreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid work invite payload")
		return
	}
	invite, err := h.service.CreateAdminInvite(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusCreated, invite)
}

func (h *WorkHandler) RevokeAdminInvite(c *gin.Context) {
	invite, err := h.service.RevokeAdminInvite(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("inviteID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, invite)
}
