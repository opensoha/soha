package handlers

import (
	"context"
	jsonv2 "encoding/json/v2"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/gin-gonic/gin"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type deliverySigningKeyService interface {
	ListSigningKeys(context.Context, domainidentity.Principal, string) ([]domaindelivery.SigningKey, error)
	CreateSigningKey(context.Context, domainidentity.Principal, domaindelivery.SigningKeyInput) (domaindelivery.SigningKey, error)
	DeleteSigningKey(context.Context, domainidentity.Principal, string) error
}

type deliveryRunnerIdentityService interface {
	ListRunnerIdentities(context.Context, domainidentity.Principal) ([]domaindelivery.RunnerIdentity, error)
	UpsertRunnerIdentity(context.Context, domainidentity.Principal, string, domaindelivery.RunnerIdentityInput) (domaindelivery.RunnerIdentity, error)
	DeleteRunnerIdentity(context.Context, domainidentity.Principal, string) error
}

func (h *DeliveryHandler) PromoteReleaseBundle(c *gin.Context) {
	service, ok := h.releases.(interface {
		PromoteReleaseBundle(context.Context, domainidentity.Principal, string, domaindelivery.ReleaseBundlePromoteInput) (domaindelivery.ReleaseBundle, error)
	})
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	var request sohaapi.DeliveryReleaseBundlePromoteRequest
	if !bindDeliveryArtifactJSON(c, &request) {
		return
	}
	input := domaindelivery.ReleaseBundlePromoteInput{
		TargetApplicationEnvironmentID: request.TargetApplicationEnvironmentID,
		Version:                        request.Version,
		Reason:                         request.Reason,
	}
	item, err := service.PromoteReleaseBundle(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("bundleID"), input)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusCreated, item)
}

func (h *DeliveryHandler) AttachReleaseBundleSignature(c *gin.Context) {
	service, ok := h.releases.(interface {
		AttachReleaseBundleSignature(context.Context, domainidentity.Principal, string, domaindelivery.ReleaseBundleSignatureInput) (domaindelivery.ReleaseBundle, error)
	})
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	var request sohaapi.DeliveryReleaseBundleSignatureRequest
	if !bindDeliveryArtifactJSON(c, &request) {
		return
	}
	input := domaindelivery.ReleaseBundleSignatureInput{
		KeyID: request.KeyID, Algorithm: string(request.Algorithm), SignatureBase64: request.SignatureBase64,
	}
	item, err := service.AttachReleaseBundleSignature(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("bundleID"), input)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) TraceArtifactByDigest(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	service, ok := h.executions.(interface {
		TraceArtifactByDigest(context.Context, domainidentity.Principal, string, string) (domaindelivery.ArtifactTraceResponse, error)
	})
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	item, err := service.TraceArtifactByDigest(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Query("sha256"), c.Query("applicationId"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) DownloadArtifact(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	service, ok := h.executions.(interface {
		DownloadArtifact(context.Context, domainidentity.Principal, string) (domaindelivery.ExecutionArtifact, io.ReadCloser, error)
	})
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	artifact, body, err := service.DownloadArtifact(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("artifactID"))
	if err != nil {
		writeError(c, err)
		return
	}
	defer func() { _ = body.Close() }()
	filename := artifactDownloadFilename(firstNonEmpty(artifact.Name, artifact.Path))
	c.Header("Content-Disposition", `attachment; filename="`+filename+`"`)
	if artifact.Digest != "" {
		c.Header("ETag", strconv.Quote(artifact.Digest))
	}
	metadataContentType, _ := artifact.Metadata["contentType"].(string)
	c.Header("Content-Type", artifactDownloadContentType(metadataContentType))
	if artifact.SizeBytes > 0 {
		c.Header("Content-Length", strconv.FormatInt(artifact.SizeBytes, 10))
	}
	c.Status(http.StatusOK)
	written, err := io.Copy(c.Writer, body)
	if err == nil && artifact.SizeBytes > 0 && written != artifact.SizeBytes {
		err = io.ErrUnexpectedEOF
	}
	if err != nil {
		handleArtifactStreamError(c, artifact, written, err)
	}
}

func handleArtifactStreamError(c *gin.Context, artifact domaindelivery.ExecutionArtifact, written int64, err error) {
	slog.WarnContext(c.Request.Context(), "artifact download stream failed", "artifactId", artifact.ID,
		"bytesWritten", written, "expectedBytes", artifact.SizeBytes, "errorType", fmt.Sprintf("%T", err))
	if !c.Writer.Written() {
		for _, header := range []string{"Content-Disposition", "Content-Length", "Content-Type", "ETag"} {
			c.Writer.Header().Del(header)
		}
		writeError(c, apperrors.ErrServiceUnavailable)
		return
	}
	c.Abort()
	// Suppress the final flush so an incomplete stream cannot end with a successful chunk terminator.
	_ = http.NewResponseController(c.Writer).SetWriteDeadline(time.Now())
}

func artifactDownloadFilename(name string) string {
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '"' || r == '/' || r == '\\' || unicode.IsControl(r) {
			return -1
		}
		return r
	}, name))
	switch name {
	case "", ".", "..":
		return "artifact"
	default:
		return name
	}
}

func artifactDownloadContentType(metadataContentType string) string {
	const binary = "application/octet-stream"
	contentType := firstNonEmpty(metadataContentType, binary)
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil || !strings.ContainsRune(mediaType, '/') || strings.HasSuffix(mediaType, "+xml") {
		return binary
	}
	switch mediaType {
	case "text/html", "image/svg+xml", "text/xml", "application/xml", "text/css",
		"text/javascript", "application/javascript", "text/ecmascript", "application/ecmascript":
		return binary
	default:
		return mime.FormatMediaType(mediaType, params)
	}
}

func (h *DeliveryHandler) ListSigningKeys(c *gin.Context) {
	service, ok := h.releases.(deliverySigningKeyService)
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	items, err := service.ListSigningKeys(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Query("applicationId"))
	if err != nil {
		writeError(c, err)
		return
	}
	writeDeliveryList(c, items)
}

func (h *DeliveryHandler) CreateSigningKey(c *gin.Context) {
	service, ok := h.releases.(deliverySigningKeyService)
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	var input domaindelivery.SigningKeyInput
	if !bindDeliveryArtifactJSON(c, &input) {
		return
	}
	item, err := service.CreateSigningKey(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), input)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusCreated, item)
}

func (h *DeliveryHandler) DeleteSigningKey(c *gin.Context) {
	service, ok := h.releases.(deliverySigningKeyService)
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	if err := service.DeleteSigningKey(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("keyID")); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *DeliveryHandler) ListRunnerIdentities(c *gin.Context) {
	service, ok := h.executions.(deliveryRunnerIdentityService)
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	items, err := service.ListRunnerIdentities(c.Request.Context(), apiMiddleware.PrincipalFromContext(c))
	if err != nil {
		writeError(c, err)
		return
	}
	writeDeliveryList(c, items)
}

func (h *DeliveryHandler) UpsertRunnerIdentity(c *gin.Context) {
	service, ok := h.executions.(deliveryRunnerIdentityService)
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	var input domaindelivery.RunnerIdentityInput
	if !bindDeliveryArtifactJSON(c, &input) {
		return
	}
	item, err := service.UpsertRunnerIdentity(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("agentID"), input)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) DeleteRunnerIdentity(c *gin.Context) {
	service, ok := h.executions.(deliveryRunnerIdentityService)
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	if err := service.DeleteRunnerIdentity(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("agentID")); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func bindDeliveryArtifactJSON[T any](c *gin.Context, input *T) bool {
	var decoded *T
	body := http.MaxBytesReader(c.Writer, c.Request.Body, 256<<10)
	if err := jsonv2.UnmarshalRead(body, &decoded, jsonv2.RejectUnknownMembers(true)); err != nil || decoded == nil {
		writeError(c, fmt.Errorf("%w: invalid delivery artifact payload", apperrors.ErrInvalidArgument))
		return false
	}
	*input = *decoded
	return true
}
