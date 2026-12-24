package handlers

import (
	"context"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	domain "github.com/opensoha/soha/internal/domain/deliverytrigger"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
)

type DeliveryTriggerService interface {
	List(context.Context, domainidentity.Principal, string, string, int, int) ([]domain.Trigger, error)
	Get(context.Context, domainidentity.Principal, string) (domain.Trigger, error)
	Save(context.Context, domainidentity.Principal, string, domain.Input) (domain.Trigger, error)
	Events(context.Context, domainidentity.Principal, string, int, int) ([]domain.Event, error)
	ReceiveWebhook(context.Context, string, string, string, string, []byte) (domain.Event, error)
}

type DeliveryProviderWebhookService interface {
	ReceiveProviderWebhook(context.Context, string, domain.WebhookHeaders, []byte) (domain.Event, error)
}

type DeliveryTriggerHandler struct{ service DeliveryTriggerService }

// Strip generated union unmarshallers so DisallowUnknownFields also covers
// configuration credentials and nested schedules at the HTTP boundary.
type deliveryTriggerInputFields domain.Input
type deliveryTriggerScheduleFields domain.Schedule

func NewDeliveryTriggerHandler(service DeliveryTriggerService) *DeliveryTriggerHandler {
	return &DeliveryTriggerHandler{service: service}
}

func (h *DeliveryTriggerHandler) List(c *gin.Context) {
	offset, limit, ok := templateSourcePagination(c)
	if !ok {
		return
	}
	items, err := h.service.List(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Query("targetKind"), c.Query("targetId"), offset, limit)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, items)
}

func (h *DeliveryTriggerHandler) Get(c *gin.Context) {
	item, err := h.service.Get(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("triggerID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryTriggerHandler) Save(c *gin.Context) {
	var request struct {
		deliveryTriggerInputFields
		Schedule *deliveryTriggerScheduleFields `json:"schedule,omitempty"`
	}
	if !decodeDeliveryDocumentRequest(c, &request, 64<<10) {
		return
	}
	input := domain.Input(request.deliveryTriggerInputFields)
	if request.Schedule != nil {
		schedule := domain.Schedule(*request.Schedule)
		input.Schedule = &schedule
	}
	item, err := h.service.Save(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("triggerID"), input)
	if err != nil {
		writeError(c, err)
		return
	}
	status := http.StatusOK
	if c.Param("triggerID") == "" {
		status = http.StatusCreated
	}
	apiresponse.Item(c, status, item)
}

func (h *DeliveryTriggerHandler) Events(c *gin.Context) {
	offset, limit, ok := templateSourcePagination(c)
	if !ok {
		return
	}
	items, err := h.service.Events(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("triggerID"), offset, limit)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, items)
}

func extractWebhookHeaders(c *gin.Context, expectedProvider string) (domain.WebhookHeaders, string, bool) {
	standardKeys := []string{"webhook-id", "webhook-timestamp", "webhook-signature"}
	githubKeys := []string{"X-Hub-Signature-256", "X-GitHub-Event", "X-GitHub-Delivery"}
	giteaKeys := []string{"X-Gitea-Signature", "X-Gitea-Event", "X-Gitea-Delivery"}

	hasAny := func(keys []string) bool {
		for _, k := range keys {
			if len(c.Request.Header.Values(k)) > 0 {
				return true
			}
		}
		return false
	}
	hasSingleAll := func(keys []string) bool {
		for _, k := range keys {
			if len(c.Request.Header.Values(k)) != 1 {
				return false
			}
		}
		return true
	}

	stdPresent := hasAny(standardKeys)
	gtPresent := hasAny(giteaKeys)
	// Gitea includes X-Hub-Signature-256 alongside X-Gitea-* headers; only
	// classify a request as GitHub when no Gitea header is present or when
	// GitHub-specific event/delivery headers are also sent.
	ghPresent := hasAny(githubKeys[1:]) || (!gtPresent && hasAny(githubKeys[:1]))
	activeCount := 0
	family := ""
	if stdPresent {
		activeCount++
		family = "standard"
	}
	if ghPresent {
		activeCount++
		family = "github"
	}
	if gtPresent {
		activeCount++
		family = "gitea"
	}
	if activeCount != 1 {
		return domain.WebhookHeaders{}, "", false
	}

	if expectedProvider != "" {
		switch expectedProvider {
		case "gitlab_standard", "standard_webhook":
			if family != "standard" {
				return domain.WebhookHeaders{}, "", false
			}
		case "github":
			if family != "github" {
				return domain.WebhookHeaders{}, "", false
			}
		case "gitea":
			if family != "gitea" {
				return domain.WebhookHeaders{}, "", false
			}
		default:
			return domain.WebhookHeaders{}, "", false
		}
	}

	switch family {
	case "standard":
		if !hasSingleAll(standardKeys) {
			return domain.WebhookHeaders{}, "", false
		}
		return domain.WebhookHeaders{
			Provider:         expectedProvider,
			WebhookID:        c.GetHeader("webhook-id"),
			WebhookTimestamp: c.GetHeader("webhook-timestamp"),
			WebhookSignature: c.GetHeader("webhook-signature"),
		}, family, true
	case "github":
		if !hasSingleAll(githubKeys) {
			return domain.WebhookHeaders{}, "", false
		}
		return domain.WebhookHeaders{
			Provider:        expectedProvider,
			GitHubSignature: c.GetHeader("X-Hub-Signature-256"),
			GitHubEvent:     c.GetHeader("X-GitHub-Event"),
			GitHubDelivery:  c.GetHeader("X-GitHub-Delivery"),
		}, family, true
	case "gitea":
		if !hasSingleAll(giteaKeys) {
			return domain.WebhookHeaders{}, "", false
		}
		return domain.WebhookHeaders{
			Provider:       expectedProvider,
			GiteaSignature: c.GetHeader("X-Gitea-Signature"),
			GiteaEvent:     c.GetHeader("X-Gitea-Event"),
			GiteaDelivery:  c.GetHeader("X-Gitea-Delivery"),
		}, family, true
	default:
		return domain.WebhookHeaders{}, "", false
	}
}

func (h *DeliveryTriggerHandler) dispatchWebhook(c *gin.Context, expectedProvider string) {
	c.Header("Cache-Control", "no-store")
	headers, family, ok := extractWebhookHeaders(c, expectedProvider)
	if !ok {
		apiresponse.Error(c, http.StatusUnauthorized, "unauthorized", "a single signed webhook credential is required")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20))
	if err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "webhook body must be at most 1 MiB")
		return
	}
	var item domain.Event
	if providerSvc, ok := h.service.(DeliveryProviderWebhookService); ok {
		item, err = providerSvc.ReceiveProviderWebhook(c.Request.Context(), c.Param("triggerID"), headers, body)
	} else if family == "standard" {
		item, err = h.service.ReceiveWebhook(c.Request.Context(), c.Param("triggerID"), headers.WebhookID, headers.WebhookTimestamp, headers.WebhookSignature, body)
	} else {
		apiresponse.Error(c, http.StatusUnauthorized, "unauthorized", "provider webhook handler is unavailable")
		return
	}
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusAccepted, item)
}

func (h *DeliveryTriggerHandler) Webhook(c *gin.Context) {
	h.dispatchWebhook(c, "")
}

func (h *DeliveryTriggerHandler) ProviderWebhook(c *gin.Context) {
	h.dispatchWebhook(c, c.Param("provider"))
}
