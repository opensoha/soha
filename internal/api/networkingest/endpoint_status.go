package networkingest

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	"github.com/opensoha/soha/internal/networkidentity"
)

const (
	endpointStatusTimeout = 2 * time.Second
	endpointConfirmPath   = "/api/ingest/v1/endpoint-credentials:confirm"
)

// EndpointStatus is the authoritative source for managed endpoint credentials.
// Implementations must bind the full certificate-derived identity, never header
// supplied identity.
type EndpointStatus interface {
	CheckEndpoint(context.Context, networkidentity.Identity) (bool, error)
	ConfirmEndpoint(context.Context, networkidentity.Identity) (bool, error)
}

func isManagedEndpointIdentity(identity networkidentity.Identity) bool {
	return identity.Kind == "endpoint" && networkidentity.IsManagedEndpointCertificate(identity.Certificate)
}

// checkManagedEndpoint gates a verified ingest request before application
// processing. It intentionally performs a fresh lookup for every request so a
// certificate that remains valid on an existing TLS connection cannot outlive
// its revoked or expired managed credential.
func (h *handler) checkManagedEndpoint(c *gin.Context, identity networkidentity.Identity) bool {
	if !isManagedEndpointIdentity(identity) {
		return true
	}
	if h.options.EndpointStatus == nil {
		endpointStatusUnavailable(c)
		return false
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), endpointStatusTimeout)
	defer cancel()
	active, err := h.options.EndpointStatus.CheckEndpoint(ctx, identity)
	if err != nil {
		endpointStatusUnavailable(c)
		return false
	}
	if !active {
		apiresponse.Error(c, http.StatusUnauthorized, "endpoint_not_active", "managed endpoint credentials are not active")
		return false
	}
	return true
}

// confirmEndpoint proves the current managed endpoint certificate to the
// authoritative status transaction. The transaction checks and confirms in one
// call; this layer must not cache or split that decision.
func (h *handler) confirmEndpoint(c *gin.Context) {
	// Gin treats a colon as a path parameter start. Bind the action literally.
	if c.Request.URL.Path != endpointConfirmPath {
		c.Status(http.StatusNotFound)
		return
	}
	c.Header("Cache-Control", "no-store")
	identity, err := authenticatedIdentity(c.Request)
	if err != nil || !isManagedEndpointIdentity(identity) {
		apiresponse.Error(c, http.StatusUnauthorized, "managed_endpoint_certificate_required", "a verified managed ingest endpoint certificate is required")
		return
	}
	allowed, retryAfter := h.limiter.Allow("endpoint-confirm|"+identity.Kind+"|"+identity.ID, h.options.RequestsPerMinute, time.Minute)
	if !allowed {
		c.Header("Retry-After", fmt.Sprint(retryAfter))
		apiresponse.Error(c, http.StatusTooManyRequests, "rate_limited", "too many endpoint confirmations")
		return
	}
	if h.options.EndpointStatus == nil {
		endpointStatusUnavailable(c)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), endpointStatusTimeout)
	defer cancel()
	active, err := h.options.EndpointStatus.ConfirmEndpoint(ctx, identity)
	if err != nil {
		endpointStatusUnavailable(c)
		return
	}
	if !active {
		apiresponse.Error(c, http.StatusUnauthorized, "endpoint_not_active", "managed endpoint credentials are not active")
		return
	}
	c.Status(http.StatusNoContent)
}

func endpointStatusUnavailable(c *gin.Context) {
	apiresponse.Error(c, http.StatusServiceUnavailable, "endpoint_status_unavailable", "managed endpoint status is unavailable")
}
