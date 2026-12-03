package networkcontrol

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	app "github.com/opensoha/soha/internal/application/networkaccess"
	"github.com/opensoha/soha/internal/networkidentity"
)

type EndpointCredentialsRuntime interface {
	RenewEndpointCredentials(context.Context, networkidentity.Identity, string, string, string) (app.EndpointCertificateBundle, error)
	ConfirmEndpointCredentials(context.Context, networkidentity.Identity) error
}

func (h *handler) dispatchSpecialAction(c *gin.Context) bool {
	switch c.Param("action") {
	case "/endpoint-credentials:renew":
		h.endpointCredentials(c, true)
	case "/endpoint-credentials:confirm":
		h.endpointCredentials(c, false)
	default:
		return h.dispatchProjectionReceipt(c)
	}
	return true
}

func (h *handler) endpointCredentials(c *gin.Context, renew bool) {
	c.Header("Cache-Control", "no-store")
	if h.options.EndpointCredentials == nil {
		apiresponse.Error(c, http.StatusServiceUnavailable, "endpoint_credentials_unavailable", "managed endpoint credentials are unavailable")
		return
	}
	identity, ok := h.identity(c)
	if !ok {
		return
	}
	if !renew {
		if c.Request.ContentLength != 0 {
			apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "credential confirmation must have an empty body")
			return
		}
		if err := h.options.EndpointCredentials.ConfirmEndpointCredentials(c.Request.Context(), identity); err != nil {
			respondError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
		return
	}
	raw, ok := h.body(c)
	if !ok {
		return
	}
	var input sohaapi.EndpointCredentialRenewInput
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid endpoint credential renewal")
		return
	}
	result, err := h.options.EndpointCredentials.RenewEndpointCredentials(c.Request.Context(), identity, input.IdempotencyKey, input.ControlCSR, input.IngestCSR)
	if err != nil {
		respondError(c, err)
		return
	}
	apiresponse.JSON(c, http.StatusOK, gin.H{"success": true, "data": result})
}
