package agent

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	cr "github.com/opensoha/soha/contracts/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const tlsLifecyclePath = "/api/v1/platform/network/tls-certificates"

func (c *Client) TLSLifecycleCapabilities(ctx context.Context) (bool, bool, error) {
	var payload struct {
		Data *struct {
			Retry bool `json:"retry"`
		} `json:"data"`
	}
	err := c.request(ctx, http.MethodGet, tlsLifecyclePath+"/capabilities", nil, &payload)
	if errors.Is(err, apperrors.ErrNotFound) || errors.Is(err, apperrors.ErrUnsupportedOperation) {
		return false, false, nil
	}
	return payload.Data != nil, payload.Data != nil && payload.Data.Retry, err
}

func (c *Client) ListTLSCertificateManagers(ctx context.Context, namespace string) (cr.TLSCertificateManagerList, error) {
	var payload struct {
		Data cr.TLSCertificateManagerList `json:"data"`
	}
	err := c.request(ctx, http.MethodGet, tlsLifecyclePath+"/managers?namespace="+url.QueryEscape(namespace), nil, &payload)
	return payload.Data, err
}

func (c *Client) RetryTLSCertificate(ctx context.Context, req cr.TLSCertificateRetryRequest) (cr.TLSCertificateRetryResult, error) {
	var payload struct {
		Data cr.TLSCertificateRetryResult `json:"data"`
	}
	started := time.Now().UTC()
	err := c.request(ctx, http.MethodPost, cr.TLSCertificateRetryAgentPath, req, &payload)
	if err == nil && payload.Data.Certificate.UID == req.UID && payload.Data.Certificate.Namespace == req.Namespace && payload.Data.Certificate.Name == req.Name && (payload.Data.Outcome == "accepted" || payload.Data.Outcome == "already_issuing" || payload.Data.Outcome == "unknown") {
		return payload.Data, nil
	}
	for _, definite := range []error{apperrors.ErrAccessDenied, apperrors.ErrUnauthorized, apperrors.ErrInvalidArgument, apperrors.ErrNotFound, apperrors.ErrConflict, apperrors.ErrUnsupportedOperation, apperrors.ErrClusterUnready} {
		if errors.Is(err, definite) {
			return cr.TLSCertificateRetryResult{}, err
		}
	}
	// Losing the Agent response leaves the update uncertain. Look up the
	// Certificate once for current evidence and never resend the POST.
	result := cr.TLSCertificateRetryResult{Outcome: "unknown", AcceptedAt: started, Certificate: cr.TLSCertificateManager{
		Namespace: req.Namespace, Name: req.Name, UID: req.UID, ResourceVersion: req.ResourceVersion,
	}}
	readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	managers, readErr := c.ListTLSCertificateManagers(readCtx, req.Namespace)
	if readErr == nil {
		for _, entry := range managers.Items {
			if entry.SecretName == req.SecretName && entry.Manager.Namespace == req.Namespace && entry.Manager.Name == req.Name && entry.Manager.UID == req.UID {
				result.Certificate = entry.Manager
				break
			}
		}
	}
	return result, nil
}
