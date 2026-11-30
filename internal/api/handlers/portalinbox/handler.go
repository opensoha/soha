// Package portalinbox exposes the unified provider portal inbox over HTTP.
package portalinbox

import (
	"context"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	apierrors "github.com/opensoha/soha/internal/api/errors"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	appportalinbox "github.com/opensoha/soha/internal/application/portalinbox"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainportalinbox "github.com/opensoha/soha/internal/domain/portalinbox"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

// Service is the narrow application capability consumed by the handler.
type Service interface {
	List(ctx context.Context, principal domainidentity.Principal, filter domainportalinbox.Filter) (domainportalinbox.ListResult, error)
	Decide(ctx context.Context, principal domainidentity.Principal, itemID string, input domainportalinbox.DecisionInput) (domainportalinbox.DecisionResult, error)
}

var _ Service = (*appportalinbox.Service)(nil)

// Handler maps provider portal inbox HTTP requests onto the application service.
type Handler struct {
	service Service
}

// New builds a handler around the inbox service. A nil service fails closed.
func New(service Service) *Handler {
	return &Handler{service: service}
}

// List handles GET /portal/inbox.
func (h *Handler) List(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if h == nil || h.service == nil {
		fail(c, apperrors.ErrServiceUnavailable)
		return
	}
	var params sohaapi.ListPortalInboxItemsParams
	if err := c.ShouldBindQuery(&params); err != nil {
		fail(c, apperrors.ErrInvalidArgument)
		return
	}
	if params.Category != "" && !params.Category.Valid() {
		fail(c, invalidParam("category"))
		return
	}
	if params.View != "" && !params.View.Valid() {
		fail(c, invalidParam("view"))
		return
	}
	result, err := h.service.List(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), domainportalinbox.Filter{
		Category: domainportalinbox.Category(params.Category),
		View:     domainportalinbox.View(params.View),
		Query:    params.Query,
		Limit:    params.Limit,
	})
	if err != nil {
		fail(c, err)
		return
	}
	apiresponse.JSON(c, http.StatusOK, sohaapi.PortalInboxListEnvelope{Data: toAPIList(result)})
}

// Decide handles POST /portal/inbox/:itemId/decide.
func (h *Handler) Decide(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if h == nil || h.service == nil {
		fail(c, apperrors.ErrServiceUnavailable)
		return
	}
	itemID := strings.TrimSpace(c.Param("itemId"))
	if itemID == "" {
		fail(c, invalidParam("itemId"))
		return
	}
	var body sohaapi.PortalInboxDecisionInput
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, apperrors.ErrInvalidArgument)
		return
	}
	if !body.Decision.Valid() {
		fail(c, invalidDecision(string(body.Decision)))
		return
	}
	result, err := h.service.Decide(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), itemID, domainportalinbox.DecisionInput{
		Decision:       domainportalinbox.Decision(body.Decision),
		Reason:         body.Reason,
		ReplyContent:   body.ReplyContent,
		ExpectedDigest: body.ExpectedDigest,
	})
	if err != nil {
		fail(c, err)
		return
	}
	apiresponse.JSON(c, http.StatusOK, sohaapi.PortalInboxDecisionEnvelope{Data: toAPIDecision(result)})
}

func invalidParam(name string) error {
	return apperrors.NewBusiness(apperrors.ErrInvalidArgument, "invalid_"+name,
		"invalid inbox parameter "+name, "收件箱参数 "+name+" 无效")
}

func invalidDecision(decision string) error {
	return apperrors.NewBusiness(apperrors.ErrInvalidArgument, "invalid_decision",
		"unsupported inbox decision "+decision, "不支持的收件箱处理动作")
}

func fail(c *gin.Context, err error) {
	apiresponse.Error(c, apierrors.StatusCode(err), apierrors.Code(err), apierrors.Message(err, apierrors.RequestLanguage(c.Request)))
}

func toAPIList(result domainportalinbox.ListResult) sohaapi.PortalInboxList {
	items := make([]sohaapi.PortalInboxItem, 0, len(result.Items))
	for _, item := range result.Items {
		items = append(items, toAPIItem(item))
	}
	degraded := make([]sohaapi.PortalInboxDegradedSource, 0, len(result.DegradedSources))
	for _, source := range result.DegradedSources {
		degraded = append(degraded, sohaapi.PortalInboxDegradedSource{
			Category: sohaapi.PortalInboxCategory(source.Category),
			Reason:   source.Reason,
		})
	}
	return sohaapi.PortalInboxList{
		Items: items,
		Counts: sohaapi.PortalInboxCounts{
			TotalActionable:  result.Counts.TotalActionable,
			SubmittedPending: result.Counts.SubmittedPending,
			Delivery:         result.Counts.Delivery,
			AppHosting:       result.Counts.AppHosting,
			NetworkAccess:    result.Counts.NetworkAccess,
			Heya:             result.Counts.Heya,
			AIGateway:        result.Counts.AIGateway,
		},
		DegradedSources: degraded,
	}
}

func toAPIItem(item domainportalinbox.Item) sohaapi.PortalInboxItem {
	status := item.Status
	if status == "" {
		status = domainportalinbox.StatusPending
	}
	priority := item.Priority
	if priority == "" {
		priority = domainportalinbox.PriorityNormal
	}
	return sohaapi.PortalInboxItem{
		ID:                     item.ID,
		Category:               sohaapi.PortalInboxCategory(item.Category),
		SubKind:                item.SubKind,
		SourceID:               item.SourceID,
		Status:                 sohaapi.PortalInboxItemStatus(status),
		Priority:               sohaapi.PortalInboxItemPriority(priority),
		RiskLevel:              sohaapi.PortalInboxItemRiskLevel(item.RiskLevel),
		CreatedAt:              item.CreatedAt,
		ExpiresAt:              item.ExpiresAt,
		Title:                  item.Title,
		Summary:                item.Summary,
		ResourceName:           item.ResourceName,
		EnvironmentOrScope:     item.EnvironmentOrScope,
		RequesterID:            item.RequesterUserID,
		RequesterName:          item.RequesterName,
		RequesterDepartment:    item.RequesterDepartment,
		ExpectedDigest:         item.ExpectedDigest,
		TargetPath:             item.TargetPath,
		CanApprove:             item.CanApprove,
		CanReject:              item.CanReject,
		CanReply:               item.CanReply,
		RequiresReasonOnReject: item.RequiresReasonOnReject,
		Metadata:               toAPIMetadata(item.Metadata),
	}
}

func toAPIMetadata(entries []domainportalinbox.MetadataEntry) []sohaapi.PortalInboxMetadataEntry {
	if len(entries) == 0 {
		return nil
	}
	out := make([]sohaapi.PortalInboxMetadataEntry, 0, len(entries))
	for _, entry := range entries {
		out = append(out, sohaapi.PortalInboxMetadataEntry{Key: entry.Key, Label: entry.Label, Value: entry.Value})
	}
	return out
}

func toAPIDecision(result domainportalinbox.DecisionResult) sohaapi.PortalInboxDecisionResult {
	return sohaapi.PortalInboxDecisionResult{
		ID:        result.ID,
		Category:  sohaapi.PortalInboxCategory(result.Category),
		Decision:  sohaapi.PortalInboxDecisionAction(result.Decision),
		Status:    sohaapi.PortalInboxItemStatus(result.Status),
		Message:   result.Message,
		DecidedAt: result.DecidedAt,
	}
}
