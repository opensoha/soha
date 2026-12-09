package deliverytest

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	domaintest "github.com/opensoha/soha/internal/domain/deliverytest"
)

func BuildEndpointPreview(envID, envKey, serviceID, serviceKey, selector string, endpoints []domaintest.ResolvedEndpoint, warnings []string) domaintest.EndpointPreview {
	preview := domaintest.EndpointPreview{
		ApplicationEnvironmentID: envID,
		EnvironmentKey:           envKey,
		ServiceID:                serviceID,
		ServiceKey:               serviceKey,
		Endpoints:                uniqueEndpoints(endpoints),
		InjectedEnv:              map[string]string{},
		Warnings:                 slices.Clone(warnings),
	}
	if envKey != "" {
		preview.InjectedEnv["SOHA_ENV_KEY"] = envKey
	}
	preview.HasExposedEndpoints = len(preview.Endpoints) > 0
	selector = strings.TrimSpace(selector)
	if !preview.HasExposedEndpoints && selector == "" {
		return preview
	}
	var matches []domaintest.ResolvedEndpoint
	for _, endpoint := range preview.Endpoints {
		if selector == "" || strings.EqualFold(selector, endpoint.Name) || strings.EqualFold(selector, endpoint.Purpose) {
			matches = append(matches, endpoint)
		}
	}
	if len(matches) == 1 {
		endpoint := matches[0]
		preview.SelectedEndpoint = endpoint.Name
		preview.InjectedEnv["SOHA_TARGET_ENDPOINT_URL"] = endpoint.URL
		if key := endpointEnvironmentKey(serviceKey, endpoint); key != "" {
			preview.InjectedEnv[key] = endpoint.URL
		}
		return preview
	}
	preview.RequiresSelection = true
	switch {
	case len(matches) == 0:
		preview.Warnings = append(preview.Warnings, fmt.Sprintf("Endpoint selector %q matches no endpoint.", selector))
	case selector != "":
		preview.Warnings = append(preview.Warnings, fmt.Sprintf("Endpoint selector %q matches multiple endpoints. Specify a unique endpoint name.", selector))
	default:
		preview.Warnings = append(preview.Warnings, fmt.Sprintf("Specify an endpoint name or purpose, for example ${{ envRef.%s.%s.endpoints.%s }}.", envKey, serviceKey, preview.Endpoints[0].Name))
	}
	return preview
}

func uniqueEndpoints(endpoints []domaintest.ResolvedEndpoint) []domaintest.ResolvedEndpoint {
	sorted := slices.Clone(endpoints)
	slices.SortStableFunc(sorted, func(a, b domaintest.ResolvedEndpoint) int {
		return cmp.Or(cmp.Compare(a.ServiceKey, b.ServiceKey), cmp.Compare(a.Scope, b.Scope), cmp.Compare(a.Name, b.Name), cmp.Compare(a.URL, b.URL))
	})
	type endpointKey struct{ name, url string }
	seen := make(map[endpointKey]struct{}, len(sorted))
	unique := make([]domaintest.ResolvedEndpoint, 0, len(sorted))
	for _, endpoint := range sorted {
		key := endpointKey{endpoint.Name, endpoint.URL}
		if _, exists := seen[key]; !exists {
			unique = append(unique, endpoint)
			seen[key] = struct{}{}
		}
	}
	return unique
}

func endpointEnvironmentKey(serviceKey string, endpoint domaintest.ResolvedEndpoint) string {
	scope := strings.ToUpper(endpoint.Scope)
	if scope != "INTERNAL" && scope != "EXTERNAL" {
		return ""
	}
	if endpoint.ServiceKey != "" {
		serviceKey = endpoint.ServiceKey
	}
	key := strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '_'
	}, strings.ToUpper(serviceKey))
	if key == "" {
		return ""
	}
	return "SOHA_ENDPOINT_" + key + "_" + scope
}
