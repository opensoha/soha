package handlers

import (
	"context"
	jsonv2 "encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type deliveryChannelPublicationService interface {
	ListChannelPublications(context.Context, domainidentity.Principal, domaindelivery.ChannelPublicationFilter) ([]domaindelivery.ChannelPublication, error)
	GetChannelPublication(context.Context, domainidentity.Principal, string) (domaindelivery.ChannelPublication, error)
	PublishChannelArtifact(context.Context, domainidentity.Principal, domaindelivery.ChannelPublishInput) (domaindelivery.ChannelPublication, error)
	ReprobeChannelPublication(context.Context, domainidentity.Principal, string) (domaindelivery.ChannelPublication, error)
	WithdrawChannelPublication(context.Context, domainidentity.Principal, string, domaindelivery.ChannelWithdrawInput) (domaindelivery.ChannelPublication, error)
	AcknowledgeChannelPublication(context.Context, string, string, string, []byte, domaindelivery.ChannelAckInput) (domaindelivery.ChannelPublication, error)
}

func (h *DeliveryHandler) GetApplicationServiceComposeRuntime(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	service, ok := h.pods.(interface {
		GetServiceComposeRuntime(context.Context, domainidentity.Principal, string, string, string) (domaindelivery.ComposeRuntime, error)
	})
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	item, err := service.GetServiceComposeRuntime(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("applicationID"), c.Param("applicationEnvironmentID"), c.Param("serviceID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) ListChannelPublications(c *gin.Context) {
	service, ok := h.releases.(deliveryChannelPublicationService)
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	limit, ok := parseNonNegativeDeliveryQuery(c, "limit", 0)
	if !ok {
		return
	}
	if _, supplied := c.GetQueryArray("limit"); supplied && (limit < 1 || limit > 200) {
		writeError(c, fmt.Errorf("%w: limit must be between 1 and 200", apperrors.ErrInvalidArgument))
		return
	}
	offset, ok := parseNonNegativeDeliveryQuery(c, "offset", 0)
	if !ok {
		return
	}
	items, err := service.ListChannelPublications(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), domaindelivery.ChannelPublicationFilter{
		ApplicationID: c.Query("applicationId"), ApplicationEnvironmentID: c.Query("applicationEnvironmentId"),
		ServiceID: c.Query("serviceId"), TargetID: c.Query("targetId"), ReleaseBundleID: c.Query("releaseBundleId"),
		ChannelKind: c.Query("channelKind"), ChannelKey: c.Query("channelKey"), TargetEffectiveStatus: c.Query("targetEffectiveStatus"),
		Limit: limit, Offset: offset,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	writeDeliveryList(c, items)
}

func (h *DeliveryHandler) PublishChannelArtifact(c *gin.Context) {
	service, ok := h.releases.(deliveryChannelPublicationService)
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	var request sohaapi.DeliveryChannelPublishRequest
	if !bindDeliveryArtifactJSON(c, &request) {
		return
	}
	ctx := c.Request.Context()
	if scoped, ok := service.(interface {
		WithChannelAPIBasePath(context.Context, string) context.Context
	}); ok {
		if basePath, ok := strings.CutSuffix(c.FullPath(), "/delivery/channel-publications"); ok {
			ctx = scoped.WithChannelAPIBasePath(ctx, basePath)
		}
	}
	item, err := service.PublishChannelArtifact(ctx, apiMiddleware.PrincipalFromContext(c), domaindelivery.ChannelPublishInput{
		ApplicationID: request.ApplicationID, ApplicationEnvironmentID: request.ApplicationEnvironmentID,
		ServiceID: request.ServiceID, TargetID: request.TargetID, ReleaseBundleID: request.ReleaseBundleID,
		Version: request.Version, ReleaseNotes: request.ReleaseNotes, SelectedFilePaths: request.SelectedFilePaths,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusCreated, item)
}

func (h *DeliveryHandler) GetChannelPublication(c *gin.Context) {
	service, ok := h.releases.(deliveryChannelPublicationService)
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	item, err := service.GetChannelPublication(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("publicationID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) ReprobeChannelPublication(c *gin.Context) {
	service, ok := h.releases.(deliveryChannelPublicationService)
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	item, err := service.ReprobeChannelPublication(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("publicationID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) WithdrawChannelPublication(c *gin.Context) {
	service, ok := h.releases.(deliveryChannelPublicationService)
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	var request sohaapi.DeliveryChannelWithdrawRequest
	if _, ok := readChannelPublicationJSON(c, &request, true); !ok {
		return
	}
	item, err := service.WithdrawChannelPublication(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("publicationID"), domaindelivery.ChannelWithdrawInput(request))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) AcknowledgeChannelPublication(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	service, ok := h.releases.(deliveryChannelPublicationService)
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	ackToken, signature, err := channelAckCredentials(c.Request)
	if err != nil || ackToken == "" || signature == "" {
		writeError(c, apperrors.ErrUnauthorized)
		return
	}
	var request sohaapi.DeliveryChannelAckRequest
	rawBody, ok := readChannelPublicationJSON(c, &request, false)
	if !ok {
		return
	}
	item, err := service.AcknowledgeChannelPublication(c.Request.Context(), c.Param("publicationID"), ackToken, signature, rawBody, domaindelivery.ChannelAckInput{
		Status: string(request.Status), VerificationStatus: string(request.VerificationStatus),
		ExternalReferenceID: request.ExternalReferenceID, ExternalURL: request.ExternalURL,
		DownloadURL: request.DownloadURL, PreviewURL: request.PreviewURL, ErrorMessage: request.ErrorMessage,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

const maxChannelPublicationBody = 256 << 10

func readChannelPublicationJSON[T any](c *gin.Context, input *T, allowEmpty bool) ([]byte, bool) {
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, maxChannelPublicationBody+1))
	if err != nil || len(raw) > maxChannelPublicationBody {
		writeError(c, fmt.Errorf("%w: invalid channel publication body", apperrors.ErrInvalidArgument))
		return nil, false
	}
	if allowEmpty && len(raw) == 0 {
		return raw, true
	}
	var decoded *T
	if err := jsonv2.Unmarshal(raw, &decoded, jsonv2.RejectUnknownMembers(true)); err != nil || decoded == nil {
		writeError(c, fmt.Errorf("%w: invalid channel publication payload", apperrors.ErrInvalidArgument))
		return nil, false
	}
	*input = *decoded
	return raw, true
}

func channelAckCredentials(request *http.Request) (string, string, error) {
	const ackHeaderName = "X-Soha-Channel-Ack-Token" // #nosec G101 -- HTTP header name, not a credential.
	const signatureHeader = "X-Soha-Signature-256"
	const timestampHeader = "X-Soha-Timestamp"
	authorization, singleAuthorization := apiMiddleware.SingleAuthorizationHeader(request)
	if !singleAuthorization || len(request.Header.Values(ackHeaderName)) > 1 ||
		len(request.Header.Values(signatureHeader)) > 1 || len(request.Header.Values(timestampHeader)) > 1 {
		return "", "", apperrors.ErrUnauthorized
	}
	token := strings.TrimSpace(request.Header.Get(ackHeaderName))
	if token == "" {
		if fields := strings.Fields(authorization); len(fields) == 2 && strings.EqualFold(fields[0], "Bearer") {
			token = fields[1]
		}
	}
	signature := strings.TrimSpace(request.Header.Get(signatureHeader))
	timestamp := strings.TrimSpace(request.Header.Get(timestampHeader))
	if timestamp != "" {
		if strings.HasPrefix(signature, "t=") {
			prefix, _, _ := strings.Cut(signature, ",")
			if prefix != "t="+timestamp {
				return "", "", apperrors.ErrUnauthorized
			}
		} else if signature != "" {
			signature = "t=" + timestamp + "," + signature
		}
	}
	return token, signature, nil
}
