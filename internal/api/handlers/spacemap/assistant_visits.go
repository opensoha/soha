package spacemap

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/gin-gonic/gin"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	appspacemap "github.com/opensoha/soha/internal/application/spacemap"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

// AssistantVisitService is the metadata-only visit capability used by the transport.
type AssistantVisitService interface {
	ListAssistantVisits(context.Context, domainidentity.Principal, domainidentity.AccessContext, appspacemap.AssistantVisitRequest) (appspacemap.AssistantVisitPage, error)
}

// ListAssistantVisits handles GET /space-map/assistant-visits.
func (h *Handler) ListAssistantVisits(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if h.visits == nil {
		writeError(c, apperrors.ErrServiceUnavailable)
		return
	}
	input, err := assistantVisitRequest(c.Request.URL.RawQuery)
	if err != nil {
		writeError(c, err)
		return
	}
	page, err := h.visits.ListAssistantVisits(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), apiMiddleware.AccessContextFromContext(c), input)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.JSON(c, http.StatusOK, sohaapi.SpaceMapAssistantVisitEnvelope{Data: assistantVisitPageToAPI(page)})
}

func assistantVisitRequest(raw string) (appspacemap.AssistantVisitRequest, error) {
	params, err := url.ParseQuery(raw)
	if err != nil {
		return appspacemap.AssistantVisitRequest{}, fmt.Errorf("%w: invalid assistant visit query", apperrors.ErrInvalidArgument)
	}
	for _, values := range params {
		if len(values) > 1 {
			return appspacemap.AssistantVisitRequest{}, fmt.Errorf("%w: duplicate assistant visit query parameter", apperrors.ErrInvalidArgument)
		}
	}
	return appspacemap.AssistantVisitRequest{
		Scope: params.Get("scope"), VisitorUserID: params.Get("visitorUserId"), RecipientUserID: params.Get("recipientUserId"),
		VisitorQuery: params.Get("visitorQuery"), From: params.Get("from"), Until: params.Get("until"),
		Limit: params.Get("limit"), Cursor: params.Get("cursor"),
	}, nil
}

func assistantVisitPageToAPI(page appspacemap.AssistantVisitPage) sohaapi.SpaceMapAssistantVisitPage {
	result := sohaapi.SpaceMapAssistantVisitPage{
		ViewerUserID: page.ViewerUserID, CanViewOrganization: page.CanViewOrganization, Scope: sohaapi.SpaceMapAssistantVisitScope(page.Scope),
		From: page.From, Until: page.Until, NextCursor: page.NextCursor, GraphTruncated: page.GraphTruncated,
		People:     make([]sohaapi.SpaceMapAssistantVisitPerson, 0, len(page.People)),
		Directions: make([]sohaapi.SpaceMapAssistantVisitDirection, 0, len(page.Directions)),
		Records:    make([]sohaapi.SpaceMapAssistantVisitRecord, 0, len(page.Records)),
	}
	for _, person := range page.People {
		result.People = append(result.People, sohaapi.SpaceMapAssistantVisitPerson{UserID: person.UserID, DisplayName: person.DisplayName})
	}
	for _, direction := range page.Directions {
		result.Directions = append(result.Directions, sohaapi.SpaceMapAssistantVisitDirection{
			VisitorUserID: direction.VisitorID, RecipientUserID: direction.RecipientID, Count: direction.Count,
		})
	}
	for _, record := range page.Records {
		result.Records = append(result.Records, sohaapi.SpaceMapAssistantVisitRecord{
			ID: record.ID.String(), Kind: sohaapi.SpaceMapAssistantVisitKind(record.Kind), VisitedAt: record.VisitedAt.UTC(),
			VisitorUserID: record.VisitorID, RecipientUserID: record.RecipientID,
		})
	}
	return result
}
