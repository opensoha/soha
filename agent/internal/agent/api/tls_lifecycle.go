package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	apiresponse "github.com/opensoha/soha/agent/internal/api/response"
	cr "github.com/opensoha/soha/contracts/resource"
	"k8s.io/apimachinery/pkg/util/validation"
)

type tlsLifecycleClient interface {
	ListTLSCertificateManagers(context.Context, string) (cr.TLSCertificateManagerList, error)
	RetryTLSCertificate(context.Context, cr.TLSCertificateRetryRequest) (cr.TLSCertificateRetryResult, error)
}

func registerTLSLifecycleRoutes(platform *gin.RouterGroup, client tlsLifecycleClient, actions actionPolicy) {
	group := platform.Group("/network/tls-certificates")
	group.GET("/capabilities", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		apiresponse.Item(c, http.StatusOK, gin.H{"retry": actions.allows(cr.TLSCertificateRetryAction)})
	})
	group.GET("/managers", func(c *gin.Context) {
		namespace := c.Query("namespace")
		if len(validation.IsDNS1123Label(namespace)) != 0 {
			apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "a valid namespace is required")
			return
		}
		item, err := client.ListTLSCertificateManagers(c.Request.Context(), namespace)
		if err != nil {
			writeError(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		apiresponse.Item(c, http.StatusOK, item)
	})
	group.POST("/retry", actions.Require(cr.TLSCertificateRetryAction), func(c *gin.Context) {
		var req cr.TLSCertificateRetryRequest
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2048)
		decoder := json.NewDecoder(c.Request.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&req); err != nil || decoder.Decode(new(any)) != io.EOF {
			apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid TLS Certificate retry payload")
			return
		}
		if len(validation.IsDNS1123Label(req.Namespace)) != 0 || len(validation.IsDNS1123Subdomain(req.Name)) != 0 || req.Validate() != nil || len(validation.IsDNS1123Subdomain(req.SecretName)) != 0 {
			apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "valid Certificate identity and Secret name are required")
			return
		}
		item, err := client.RetryTLSCertificate(c.Request.Context(), req)
		if err != nil {
			c.Header("X-Soha-TLS-Retry-Outcome", "failed")
			writeError(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		apiresponse.Item(c, http.StatusOK, item)
	})
}
