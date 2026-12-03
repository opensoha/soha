package resourcebackend

import (
	"context"
	"time"

	cr "github.com/opensoha/soha/contracts/resource"
	contractruntime "github.com/opensoha/soha/contracts/resource/runtime"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func (d *Direct) ListTLSCertificateManagers(ctx context.Context, clusterID, namespace string) (cr.TLSCertificateManagerList, error) {
	bundle, queryCtx, cancel, err := d.configurationQuery(ctx, clusterID)
	if err != nil {
		return cr.TLSCertificateManagerList{}, err
	}
	defer cancel()
	return contractruntime.ListTLSCertificateManagers(queryCtx, contractruntime.TLSCertificateResources(bundle.Dynamic, namespace))
}

func (d *Direct) RetryTLSCertificate(ctx context.Context, clusterID string, req cr.TLSCertificateRetryRequest) (cr.TLSCertificateRetryResult, error) {
	bundle, err := d.directClients(ctx, clusterID)
	if err != nil {
		return cr.TLSCertificateRetryResult{}, err
	}
	queryCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	result, err := contractruntime.RetryTLSCertificate(queryCtx, contractruntime.TLSCertificateResources(bundle.Dynamic, req.Namespace),
		func(ctx context.Context, item *unstructured.Unstructured) (*unstructured.Unstructured, error) {
			return contractruntime.UpdateTLSCertificateStatus(ctx, bundle.RESTConfig, item)
		}, req.Name, req.TLSCertificateRetryInput)
	return result, conditionalResourceError(err)
}
