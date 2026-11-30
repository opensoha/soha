package portalonboarding

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	apierrors "github.com/opensoha/soha/internal/api/errors"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domain "github.com/opensoha/soha/internal/domain/portalonboarding"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

// Service is the application behavior required by the onboarding transport.
type Service interface {
	Checklist(context.Context, domainidentity.Principal) (domain.Checklist, error)
	UpdateState(context.Context, domainidentity.Principal, domain.StateInput) (domain.Checklist, error)
}

// Handler exposes the portal onboarding read and state endpoints.
type Handler struct {
	service Service
}

// New creates the onboarding HTTP handler.
func New(service Service) *Handler {
	return &Handler{service: service}
}

// GetPortalOnboarding handles GET /portal/onboarding.
func (h *Handler) GetPortalOnboarding(c *gin.Context) {
	if h.service == nil {
		writeError(c, fmt.Errorf("%w: portal onboarding is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	checklist, err := h.service.Checklist(c.Request.Context(), apiMiddleware.PrincipalFromContext(c))
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")
	apiresponse.Item(c, http.StatusOK, checklistView(checklist))
}

// UpdatePortalOnboardingState handles PUT /portal/onboarding/state.
func (h *Handler) UpdatePortalOnboardingState(c *gin.Context) {
	if h.service == nil {
		writeError(c, fmt.Errorf("%w: portal onboarding is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	var input sohaapi.PortalOnboardingStateInput
	if err := c.ShouldBindJSON(&input); err != nil {
		writeError(c, fmt.Errorf("%w: invalid onboarding state input", apperrors.ErrInvalidArgument))
		return
	}
	checklist, err := h.service.UpdateState(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), domain.StateInput{
		Dismissed:         input.Dismissed,
		ResetDismissed:    input.ResetDismissed,
		MarkStepCompleted: domain.StepKey(input.MarkStepCompleted),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")
	apiresponse.Item(c, http.StatusOK, checklistView(checklist))
}

func checklistView(checklist domain.Checklist) sohaapi.PortalOnboardingChecklist {
	steps := make([]sohaapi.PortalOnboardingStep, 0, len(checklist.Steps))
	for _, step := range checklist.Steps {
		item := sohaapi.PortalOnboardingStep{
			Key:                sohaapi.PortalOnboardingStepKey(step.Key),
			Title:              step.Title,
			Description:        step.Description,
			Completed:          step.Completed,
			VerificationSource: sohaapi.PortalOnboardingVerificationSource(step.VerificationSource),
			ActionLabel:        step.ActionLabel,
			ActionPath:         step.ActionPath,
			Optional:           step.Optional,
		}
		if step.CompletedAt != nil {
			completedAt := *step.CompletedAt
			item.CompletedAt = &completedAt
		}
		steps = append(steps, item)
	}
	return sohaapi.PortalOnboardingChecklist{
		Dismissed:      checklist.Dismissed,
		CompletedCount: checklist.CompletedCount,
		TotalCount:     checklist.TotalCount,
		AllCompleted:   checklist.AllCompleted,
		Steps:          steps,
		UpdatedAt:      checklist.UpdatedAt,
	}
}

func writeError(c *gin.Context, err error) {
	if err == nil {
		err = errors.New("handler returned a nil error")
	}
	_ = c.Error(err)
	apiresponse.Error(c, apierrors.StatusCode(err), apierrors.Code(err), apierrors.Message(err, apierrors.RequestLanguage(c.Request)))
}
