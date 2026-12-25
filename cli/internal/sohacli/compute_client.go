package sohacli

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
)

func (c APIClient) GetComputeCapabilities(ctx context.Context) (sohaapi.ComputeCapabilityManifest, error) {
	var out sohaapi.ComputeCapabilityManifestEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/compute/capabilities", c.Token, nil, nil, &out); err != nil {
		return sohaapi.ComputeCapabilityManifest{}, err
	}
	return out.Data, nil
}

func (c APIClient) GetComputeOverview(ctx context.Context) (sohaapi.ComputeOverview, error) {
	var out sohaapi.ComputeOverviewEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/compute/overview", c.Token, nil, nil, &out); err != nil {
		return sohaapi.ComputeOverview{}, err
	}
	return out.Data, nil
}

func (c APIClient) ListComputeAccessSources(ctx context.Context, params sohaapi.ListComputeAccessSourcesParams) (sohaapi.ComputeAccessSourceListEnvelope, error) {
	var out sohaapi.ComputeAccessSourceListEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/compute/access-sources"+computeAccessSourceQuery(params), c.Token, nil, nil, &out); err != nil {
		return sohaapi.ComputeAccessSourceListEnvelope{}, err
	}
	return out, nil
}

func (c APIClient) ListComputeProviders(ctx context.Context, params sohaapi.ListComputeProvidersParams) (sohaapi.ComputeProviderListEnvelope, error) {
	var out sohaapi.ComputeProviderListEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/compute/providers"+computeProviderQuery(params), c.Token, nil, nil, &out); err != nil {
		return sohaapi.ComputeProviderListEnvelope{}, err
	}
	return out, nil
}

func (c APIClient) ListComputeProviderInstances(ctx context.Context, params sohaapi.ListComputeProviderInstancesParams) (sohaapi.ComputeProviderInstanceListEnvelope, error) {
	var out sohaapi.ComputeProviderInstanceListEnvelope
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/compute/provider-instances"+computeProviderInstanceQuery(params), c.Token, nil, nil, &out); err != nil {
		return sohaapi.ComputeProviderInstanceListEnvelope{}, err
	}
	return out, nil
}

func (c APIClient) GetComputeProviderInstance(ctx context.Context, domain sohaapi.ComputeProviderDomain, providerKey, instanceRef string) (sohaapi.ComputeProviderInstance, error) {
	var out sohaapi.ComputeProviderInstanceEnvelope
	if err := c.doJSON(ctx, http.MethodGet, computeProviderInstancePath(domain, providerKey, instanceRef), c.Token, nil, nil, &out); err != nil {
		return sohaapi.ComputeProviderInstance{}, err
	}
	return out.Data, nil
}

func (c APIClient) CheckComputeProviderInstanceHealth(ctx context.Context, domain sohaapi.ComputeProviderDomain, providerKey, instanceRef, idempotencyKey string, input sohaapi.ComputeProviderReadRequest) (sohaapi.ConnectionCheckResult, error) {
	var out sohaapi.ConnectionCheckResultEnvelope
	path := computeProviderInstancePath(domain, providerKey, instanceRef) + "/health-checks"
	if err := c.doJSON(ctx, http.MethodPost, path, c.Token, idempotencyHeaders(idempotencyKey), input, &out); err != nil {
		return sohaapi.ConnectionCheckResult{}, err
	}
	if out.Data.CheckedAt.IsZero() || strings.TrimSpace(out.Data.Status) == "" {
		return sohaapi.ConnectionCheckResult{}, fmt.Errorf("connection checks require a server upgrade to return synchronous results")
	}
	return out.Data, nil
}

func (c APIClient) DiscoverComputeProviderInstance(ctx context.Context, domain sohaapi.ComputeProviderDomain, providerKey, instanceRef, idempotencyKey string, input sohaapi.ComputeProviderDiscoverRequest) (sohaapi.ComputeActionReceipt, error) {
	return c.mutateComputeProviderInstance(ctx, domain, providerKey, instanceRef, "discoveries", idempotencyKey, input)
}

func (c APIClient) mutateComputeProviderInstance(ctx context.Context, domain sohaapi.ComputeProviderDomain, providerKey, instanceRef, action, idempotencyKey string, input any) (sohaapi.ComputeActionReceipt, error) {
	var out itemResponse[sohaapi.ComputeActionReceipt]
	path := computeProviderInstancePath(domain, providerKey, instanceRef) + "/" + action
	if err := c.doJSON(ctx, http.MethodPost, path, c.Token, idempotencyHeaders(idempotencyKey), input, &out); err != nil {
		return sohaapi.ComputeActionReceipt{}, err
	}
	return out.Data, nil
}

func (c APIClient) GetComputeResource(ctx context.Context, domain sohaapi.ComputeDomain, kind sohaapi.ComputeResourceKind, id string) (any, error) {
	var out sohaapi.GenericDataEnvelope
	if err := c.doJSON(ctx, http.MethodGet, computeResourcePath(domain, kind, id), c.Token, nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

func (c APIClient) ListComputeResourceRelations(ctx context.Context, domain sohaapi.ComputeDomain, kind sohaapi.ComputeResourceKind, id string, params sohaapi.ListComputeResourceRelationsParams) (sohaapi.ComputeResourceRelations, error) {
	var out sohaapi.ComputeResourceRelationListEnvelope
	path := computeResourcePath(domain, kind, id) + "/relations" + computeRelationQuery(params)
	if err := c.doJSON(ctx, http.MethodGet, path, c.Token, nil, nil, &out); err != nil {
		return sohaapi.ComputeResourceRelations{}, err
	}
	return out.Data, nil
}

func (c APIClient) ExecuteComputeResourceAction(ctx context.Context, domain sohaapi.ComputeDomain, kind sohaapi.ComputeResourceKind, id, action, idempotencyKey string, input sohaapi.ComputeResourceActionRequest) (sohaapi.ComputeActionReceipt, error) {
	var out itemResponse[sohaapi.ComputeActionReceipt]
	path := computeResourcePath(domain, kind, id) + "/actions/" + url.PathEscape(strings.TrimSpace(action))
	if err := c.doJSON(ctx, http.MethodPost, path, c.Token, idempotencyHeaders(idempotencyKey), input, &out); err != nil {
		return sohaapi.ComputeActionReceipt{}, err
	}
	return out.Data, nil
}

type OperationDomain string

const (
	OperationDomainVirtualization   OperationDomain = "virtualization"
	OperationDomainContainerRuntime OperationDomain = "container_runtime"
)

func (d OperationDomain) Valid() bool {
	return d == OperationDomainVirtualization || d == OperationDomainContainerRuntime
}

type DomainOperation struct {
	ID               string `json:"id"`
	Domain           string `json:"domain"`
	Kind             string `json:"kind"`
	Status           string `json:"status,omitempty"`
	NormalizedStatus string `json:"normalizedStatus"`
	Summary          string `json:"summary,omitempty"`
}

func domainOperationBasePath(domain OperationDomain, id string) (string, error) {
	id = url.PathEscape(strings.TrimSpace(id))
	switch domain {
	case OperationDomainVirtualization:
		return "/api/v1/virtualization/operations/" + id, nil
	case OperationDomainContainerRuntime:
		return "/api/v1/docker/operations/" + id, nil
	default:
		return "", fmt.Errorf("invalid operation domain %q", domain)
	}
}

func (c APIClient) GetDomainOperation(ctx context.Context, domain OperationDomain, id string) (DomainOperation, error) {
	path, err := domainOperationBasePath(domain, id)
	if err != nil {
		return DomainOperation{}, err
	}
	var out itemResponse[map[string]any]
	if err := c.doJSON(ctx, http.MethodGet, path, c.Token, nil, nil, &out); err != nil {
		return DomainOperation{}, err
	}
	return decodeDomainOperation(domain, id, out.Data), nil
}

func (c APIClient) CancelDomainOperation(ctx context.Context, domain OperationDomain, id, idempotencyKey, reason string) (DomainOperation, error) {
	base, err := domainOperationBasePath(domain, id)
	if err != nil {
		return DomainOperation{}, err
	}
	var body any
	if strings.TrimSpace(reason) != "" {
		body = map[string]string{"reason": strings.TrimSpace(reason)}
	}
	var out itemResponse[map[string]any]
	if err := c.doJSON(ctx, http.MethodPost, base+"/cancel", c.Token, idempotencyHeaders(idempotencyKey), body, &out); err != nil {
		return DomainOperation{}, err
	}
	return decodeDomainOperation(domain, id, out.Data), nil
}

func (c APIClient) ListDomainOperationLogs(ctx context.Context, domain OperationDomain, id string) (any, error) {
	base, err := domainOperationBasePath(domain, id)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := c.doJSON(ctx, http.MethodGet, base+"/logs", c.Token, nil, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func decodeDomainOperation(domain OperationDomain, fallbackID string, data map[string]any) DomainOperation {
	str := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := data[k]; ok && v != nil {
				if s := strings.TrimSpace(fmt.Sprint(v)); s != "" && s != "<nil>" {
					return s
				}
			}
		}
		return ""
	}
	rawStatus := str("status", "normalizedStatus")
	normalized := normalizeOperationStatus(str("normalizedStatus", "status"))
	idVal := str("id")
	if idVal == "" {
		idVal = fallbackID
	}
	domainVal := str("domain")
	if domainVal == "" {
		domainVal = string(domain)
	}
	return DomainOperation{
		ID:               idVal,
		Domain:           domainVal,
		Kind:             str("kind", "taskKind", "operationKind"),
		Status:           rawStatus,
		NormalizedStatus: normalized,
		Summary:          str("summary", "message", "error"),
	}
}

func normalizeOperationStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "queued", "pending":
		return "queued"
	case "running", "in_progress":
		return "running"
	case "completed", "succeeded", "success":
		return "succeeded"
	case "failed", "error":
		return "failed"
	case "canceled", "cancelled":
		return "canceled"
	case "callback_timeout", "timeout", "timed_out":
		return "timeout"
	default:
		return strings.ToLower(strings.TrimSpace(status))
	}
}

func computeProviderInstancePath(domain sohaapi.ComputeProviderDomain, providerKey, instanceRef string) string {
	return "/api/v1/compute/provider-instances/" + url.PathEscape(string(domain)) + "/" + url.PathEscape(strings.TrimSpace(providerKey)) + "/" + url.PathEscape(strings.TrimSpace(instanceRef))
}

func computeResourcePath(domain sohaapi.ComputeDomain, kind sohaapi.ComputeResourceKind, id string) string {
	return "/api/v1/compute/resources/" + url.PathEscape(string(domain)) + "/" + url.PathEscape(string(kind)) + "/" + url.PathEscape(strings.TrimSpace(id))
}

func computeAccessSourceQuery(params sohaapi.ListComputeAccessSourcesParams) string {
	values := url.Values{}
	setComputeQuery(values, "sourceType", string(params.SourceType))
	setComputeQuery(values, "providerKey", params.ProviderKey)
	setComputeQuery(values, "cursor", string(params.Cursor))
	setComputeInt(values, "limit", int(params.Limit))
	return encodeComputeQuery(values)
}

func computeProviderQuery(params sohaapi.ListComputeProvidersParams) string {
	values := url.Values{}
	setComputeQuery(values, "domain", string(params.Domain))
	setComputeQuery(values, "source", string(params.Source))
	setComputeQuery(values, "cursor", string(params.Cursor))
	setComputeInt(values, "limit", int(params.Limit))
	return encodeComputeQuery(values)
}

func computeProviderInstanceQuery(params sohaapi.ListComputeProviderInstancesParams) string {
	values := url.Values{}
	setComputeQuery(values, "domain", string(params.Domain))
	setComputeQuery(values, "providerKey", params.ProviderKey)
	setComputeQuery(values, "cursor", string(params.Cursor))
	setComputeInt(values, "limit", int(params.Limit))
	return encodeComputeQuery(values)
}

func computeRelationQuery(params sohaapi.ListComputeResourceRelationsParams) string {
	values := url.Values{}
	setComputeQuery(values, "cursor", string(params.Cursor))
	setComputeInt(values, "limit", int(params.Limit))
	return encodeComputeQuery(values)
}

func idempotencyHeaders(key string) map[string]string {
	return map[string]string{"Idempotency-Key": strings.TrimSpace(key)}
}

func computeIdempotencyKey(domain, id, action string, input any) string {
	raw, _ := json.Marshal(input)
	sum := sha256.Sum256([]byte(strings.TrimSpace(domain) + "\x00" + strings.TrimSpace(id) + "\x00" + strings.TrimSpace(action) + "\x00" + string(raw)))
	return fmt.Sprintf("compute-%x", sum)
}

func setComputeQuery(values url.Values, key, value string) {
	if strings.TrimSpace(value) != "" {
		values.Set(key, strings.TrimSpace(value))
	}
}

func setComputeInt(values url.Values, key string, value int) {
	if value != 0 {
		values.Set(key, strconv.Itoa(value))
	}
}

func encodeComputeQuery(values url.Values) string {
	if len(values) == 0 {
		return ""
	}
	return "?" + values.Encode()
}
