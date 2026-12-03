package kubernetes

import (
	"context"
	"time"

	cr "github.com/opensoha/soha/contracts/resource"
	contractruntime "github.com/opensoha/soha/contracts/resource/runtime"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func (c *Client) ListTLSCertificateManagers(ctx context.Context, namespace string) (cr.TLSCertificateManagerList, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return contractruntime.ListTLSCertificateManagers(ctx, contractruntime.TLSCertificateResources(c.dynamic, namespace))
}

func (c *Client) RetryTLSCertificate(ctx context.Context, req cr.TLSCertificateRetryRequest) (cr.TLSCertificateRetryResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	return contractruntime.RetryTLSCertificate(ctx, contractruntime.TLSCertificateResources(c.dynamic, req.Namespace),
		func(ctx context.Context, item *unstructured.Unstructured) (*unstructured.Unstructured, error) {
			return contractruntime.UpdateTLSCertificateStatus(ctx, c.restConfig, item)
		}, req.Name, req.TLSCertificateRetryInput)
}
