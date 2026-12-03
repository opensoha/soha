// Package spacemap exposes the organization portal space map over HTTP.
package spacemap

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	apierrors "github.com/opensoha/soha/internal/api/errors"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	appspacemap "github.com/opensoha/soha/internal/application/spacemap"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	maxSpaceMapBody           = 2 << 20
	maxSpaceMapSeatImportBody = 10 << 20
)

// Service is the space map application capability consumed by the transport.
type Service interface {
	ListFloors(context.Context, domainidentity.Principal, domainidentity.AccessContext) ([]appspacemap.FloorSummary, bool, bool, error)
	GetFloor(context.Context, domainidentity.Principal, domainidentity.AccessContext, string) (appspacemap.Floor, error)
	SaveFloor(context.Context, domainidentity.Principal, domainidentity.AccessContext, string, appspacemap.Floor) (appspacemap.Floor, error)
	ImportSeatMap(context.Context, domainidentity.Principal, domainidentity.AccessContext, appspacemap.SeatMapImportInput) (appspacemap.SeatMapImportResult, error)
	GenerateAvatar(context.Context, domainidentity.Principal, domainidentity.AccessContext, appspacemap.AvatarGenerateInput) (appspacemap.AvatarGenerateResult, error)
	Showcase(context.Context, domainidentity.Principal, domainidentity.AccessContext, string, string) (appspacemap.Showcase, error)
	SearchPeople(context.Context, domainidentity.Principal, domainidentity.AccessContext, string) ([]appspacemap.Person, error)
	RecordActivity(context.Context, domainidentity.Principal, domainidentity.AccessContext) error
	LocateResource(context.Context, domainidentity.Principal, domainidentity.AccessContext, appspacemap.ResourceKind, string) (appspacemap.ResourceLocation, error)
}

var _ Service = (*appspacemap.Service)(nil)

// Handler maps space map requests onto the application service.
type Handler struct {
	service Service
	visits  AssistantVisitService
}

// New creates the space map HTTP handler.
func New(service Service, visits AssistantVisitService) *Handler {
	return &Handler{service: service, visits: visits}
}

// ListFloors handles GET /space-map/floors.
func (h *Handler) ListFloors(c *gin.Context) {
	if h.service == nil {
		writeError(c, apperrors.ErrServiceUnavailable)
		return
	}
	floors, canManage, canViewMachineRoom, err := h.service.ListFloors(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), apiMiddleware.AccessContextFromContext(c))
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	items := make([]sohaapi.SpaceMapFloorSummary, 0, len(floors))
	for _, floor := range floors {
		items = append(items, sohaapi.SpaceMapFloorSummary{
			ID: floor.ID, Name: floor.Name, Kind: sohaapi.SpaceMapFloorKind(floor.Kind), Version: floor.Version,
		})
	}
	apiresponse.JSON(c, http.StatusOK, sohaapi.SpaceMapFloorListEnvelope{Floors: items, CanManage: canManage, CanViewMachineRoom: canViewMachineRoom})
}

// GetFloor handles GET /space-map/floors/:floorId.
func (h *Handler) GetFloor(c *gin.Context) {
	if h.service == nil {
		writeError(c, apperrors.ErrServiceUnavailable)
		return
	}
	floor, err := h.service.GetFloor(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), apiMiddleware.AccessContextFromContext(c), c.Param("floorId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	apiresponse.JSON(c, http.StatusOK, sohaapi.SpaceMapFloorEnvelope{Item: floorToAPI(floor)})
}

// SaveFloor handles PUT /space-map/floors/:floorId.
func (h *Handler) SaveFloor(c *gin.Context) {
	if h.service == nil {
		writeError(c, apperrors.ErrServiceUnavailable)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxSpaceMapBody)
	var input sohaapi.SpaceMapFloorInput
	if err := c.ShouldBindJSON(&input); err != nil {
		writeError(c, fmt.Errorf("%w: invalid floor input", apperrors.ErrInvalidArgument))
		return
	}
	floor, err := h.service.SaveFloor(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), apiMiddleware.AccessContextFromContext(c), c.Param("floorId"), floorFromInput(input))
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	apiresponse.JSON(c, http.StatusOK, sohaapi.SpaceMapFloorEnvelope{Item: floorToAPI(floor)})
}

// ImportSeatMap handles POST /space-map/floors/import-seat-map.
func (h *Handler) ImportSeatMap(c *gin.Context) {
	if h.service == nil {
		writeError(c, apperrors.ErrServiceUnavailable)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxSpaceMapSeatImportBody)
	var input sohaapi.SpaceMapSeatMapImportInput
	if err := c.ShouldBindJSON(&input); err != nil {
		writeError(c, fmt.Errorf("%w: invalid seat map import input", apperrors.ErrInvalidArgument))
		return
	}
	result, err := h.service.ImportSeatMap(
		c.Request.Context(),
		apiMiddleware.PrincipalFromContext(c),
		apiMiddleware.AccessContextFromContext(c),
		appspacemap.SeatMapImportInput{
			ImageDataURL: input.ImageDataURL,
			FloorName:    input.FloorName,
			WidthHint:    float64(input.WidthHint),
			DepthHint:    float64(input.DepthHint),
			Notes:        input.Notes,
		},
	)
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	placements := make([]sohaapi.SpaceMapPlacementInput, 0, len(result.Placements))
	for _, p := range result.Placements {
		placements = append(placements, sohaapi.SpaceMapPlacementInput{
			ID:           p.ID,
			Label:        p.Label,
			Kind:         sohaapi.SpaceMapPlacementKind(p.Kind),
			X:            float32(p.X),
			Y:            float32(p.Y),
			UserID:       p.UserID,
			RackID:       p.RackID,
			RackUnits:    p.RackUnits,
			StartUnit:    p.StartUnit,
			UnitHeight:   p.UnitHeight,
			ResourceKind: sohaapi.SpaceMapResourceKind(p.ResourceKind),
			ResourceID:   p.ResourceID,
		})
	}
	warnings := result.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	apiresponse.JSON(c, http.StatusOK, sohaapi.SpaceMapSeatMapImportEnvelope{
		Name:       result.Name,
		Width:      float32(result.Width),
		Depth:      float32(result.Depth),
		Placements: placements,
		Warnings:   warnings,
		Model:      result.Model,
		RequestID:  result.RequestID,
	})
}

// GenerateAvatar handles POST /space-map/avatar/generate.
func (h *Handler) GenerateAvatar(c *gin.Context) {
	if h.service == nil {
		writeError(c, apperrors.ErrServiceUnavailable)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxSpaceMapBody)
	var input sohaapi.SpaceMapAvatarGenerateInput
	if err := c.ShouldBindJSON(&input); err != nil {
		writeError(c, fmt.Errorf("%w: invalid avatar generate input", apperrors.ErrInvalidArgument))
		return
	}
	result, err := h.service.GenerateAvatar(
		c.Request.Context(),
		apiMiddleware.PrincipalFromContext(c),
		apiMiddleware.AccessContextFromContext(c),
		appspacemap.AvatarGenerateInput{
			Prompt:         input.Prompt,
			PreferredStyle: string(input.PreferredStyle),
		},
	)
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	apiresponse.JSON(c, http.StatusOK, sohaapi.SpaceMapAvatarGenerateEnvelope{
		Avatar: sohaapi.SpaceMapAvatarSpec{
			Style:       sohaapi.SpaceMapAvatarSpecStyle(result.Avatar.Style),
			HairStyle:   sohaapi.SpaceMapAvatarSpecHairStyle(result.Avatar.HairStyle),
			HairColor:   result.Avatar.HairColor,
			SkinColor:   result.Avatar.SkinColor,
			OutfitColor: result.Avatar.OutfitColor,
			PantsColor:  result.Avatar.PantsColor,
			AccentColor: result.Avatar.AccentColor,
			Accessory:   sohaapi.SpaceMapAvatarSpecAccessory(result.Avatar.Accessory),
			Expression:  sohaapi.SpaceMapAvatarSpecExpression(result.Avatar.Expression),
			StatusText:  result.Avatar.StatusText,
		},
		Model:     result.Model,
		RequestID: result.RequestID,
	})
}

// GetShowcase handles GET /space-map/floors/:floorId/seats/:seatId/showcase.
func (h *Handler) GetShowcase(c *gin.Context) {
	if h.service == nil {
		writeError(c, apperrors.ErrServiceUnavailable)
		return
	}
	result, err := h.service.Showcase(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), apiMiddleware.AccessContextFromContext(c), c.Param("floorId"), c.Param("seatId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	skills := make([]sohaapi.SpaceMapKnowledgeItem, 0, len(result.Skills))
	for _, item := range result.Skills {
		skills = append(skills, sohaapi.SpaceMapKnowledgeItem{ID: item.ID, Title: item.Title, Summary: item.Summary})
	}
	experienceCards := make([]sohaapi.SpaceMapKnowledgeItem, 0, len(result.ExperienceCards))
	for _, item := range result.ExperienceCards {
		experienceCards = append(experienceCards, sohaapi.SpaceMapKnowledgeItem{ID: item.ID, Title: item.Title, Summary: item.Summary})
	}
	demos := make([]sohaapi.SpaceMapDemo, 0, len(result.Demos))
	for _, demo := range result.Demos {
		demos = append(demos, sohaapi.SpaceMapDemo{ID: demo.ID, Title: demo.Title, AccessURL: demo.AccessURL})
	}
	unavailable := make([]sohaapi.SpaceMapShowcaseSource, 0, len(result.UnavailableSources))
	for _, source := range result.UnavailableSources {
		unavailable = append(unavailable, sohaapi.SpaceMapShowcaseSource(source))
	}
	apiresponse.JSON(c, http.StatusOK, sohaapi.SpaceMapSeatShowcaseEnvelope{
		Skills: skills, ExperienceCards: experienceCards, Demos: demos, UnavailableSources: unavailable,
	})
}

// SearchPeople handles GET /space-map/people.
func (h *Handler) SearchPeople(c *gin.Context) {
	if h.service == nil {
		writeError(c, apperrors.ErrServiceUnavailable)
		return
	}
	people, err := h.service.SearchPeople(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), apiMiddleware.AccessContextFromContext(c), c.Query("query"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	items := make([]sohaapi.SpaceMapPerson, 0, len(people))
	for _, person := range people {
		items = append(items, personToAPI(person))
	}
	apiresponse.JSON(c, http.StatusOK, sohaapi.SpaceMapPersonListEnvelope{Items: items})
}

// RecordActivity handles POST /space-map/activity without retaining history.
func (h *Handler) RecordActivity(c *gin.Context) {
	if h.service == nil {
		writeError(c, apperrors.ErrServiceUnavailable)
		return
	}
	if err := h.service.RecordActivity(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), apiMiddleware.AccessContextFromContext(c)); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// LocateResource handles GET /space-map/resources/:resourceKind/:resourceId.
func (h *Handler) LocateResource(c *gin.Context) {
	if h.service == nil {
		writeError(c, apperrors.ErrServiceUnavailable)
		return
	}
	location, err := h.service.LocateResource(
		c.Request.Context(), apiMiddleware.PrincipalFromContext(c), apiMiddleware.AccessContextFromContext(c),
		appspacemap.ResourceKind(strings.TrimSpace(c.Param("resourceKind"))), c.Param("resourceId"),
	)
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	apiresponse.JSON(c, http.StatusOK, sohaapi.SpaceMapResourceLocationEnvelope{FloorID: location.FloorID, PlacementID: location.PlacementID})
}

func floorFromInput(input sohaapi.SpaceMapFloorInput) appspacemap.Floor {
	placements := make([]appspacemap.Placement, 0, len(input.Placements))
	for _, placement := range input.Placements {
		placements = append(placements, appspacemap.Placement{
			ID: placement.ID, Label: placement.Label, Kind: appspacemap.PlacementKind(placement.Kind),
			X: float64(placement.X), Y: float64(placement.Y), UserID: placement.UserID,
			RackID: placement.RackID, RackUnits: placement.RackUnits, StartUnit: placement.StartUnit, UnitHeight: placement.UnitHeight,
			ResourceKind: appspacemap.ResourceKind(placement.ResourceKind), ResourceID: placement.ResourceID,
		})
	}
	return appspacemap.Floor{
		Name: input.Name, Kind: appspacemap.FloorKind(input.Kind), Version: input.Version,
		Width: float64(input.Width), Depth: float64(input.Depth), Placements: placements,
	}
}

func floorToAPI(floor appspacemap.Floor) sohaapi.SpaceMapFloor {
	placements := make([]sohaapi.SpaceMapPlacement, 0, len(floor.Placements))
	for _, placement := range floor.Placements {
		placements = append(placements, sohaapi.SpaceMapPlacement{
			ID: placement.ID, Label: placement.Label, Kind: sohaapi.SpaceMapPlacementKind(placement.Kind),
			X: float32(placement.X), Y: float32(placement.Y), UserID: placement.UserID,
			RackID: placement.RackID, RackUnits: placement.RackUnits, StartUnit: placement.StartUnit, UnitHeight: placement.UnitHeight,
			ResourceKind: sohaapi.SpaceMapResourceKind(placement.ResourceKind), ResourceID: placement.ResourceID,
			ResourceStatus: placement.ResourceStatus, ResourceHref: placement.ResourceHref,
		})
	}
	people := make([]sohaapi.SpaceMapPerson, 0, len(floor.People))
	for _, person := range floor.People {
		people = append(people, personToAPI(person))
	}
	return sohaapi.SpaceMapFloor{
		ID: floor.ID, Name: floor.Name, Kind: sohaapi.SpaceMapFloorKind(floor.Kind), Version: floor.Version,
		Width: float32(floor.Width), Depth: float32(floor.Depth), Placements: placements, People: people,
	}
}

func personToAPI(person appspacemap.Person) sohaapi.SpaceMapPerson {
	return sohaapi.SpaceMapPerson{
		UserID: person.UserID, DisplayName: person.DisplayName, AvatarURL: person.AvatarURL,
		Activity: sohaapi.SpaceMapActivityState(person.Activity),
	}
}

func writeError(c *gin.Context, err error) {
	if err == nil {
		err = errors.New("handler returned a nil error")
	}
	_ = c.Error(err)
	apiresponse.Error(c, apierrors.StatusCode(err), apierrors.Code(err), apierrors.Message(err, apierrors.RequestLanguage(c.Request)))
}
