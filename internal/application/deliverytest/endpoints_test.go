package deliverytest

import (
	"maps"
	"slices"
	"strings"
	"testing"

	domaintest "github.com/opensoha/soha/internal/domain/deliverytest"
)

func TestBuildEndpointPreview(t *testing.T) {
	internal := domaintest.ResolvedEndpoint{Name: "grpc", Purpose: "api", Scope: "internal", URL: "https://grpc.svc", ServiceKey: "shop-api"}
	external := domaintest.ResolvedEndpoint{Name: "web", Purpose: "browser", Scope: "external", URL: "https://web.example", ServiceKey: "shop-api"}
	for _, tc := range []struct {
		name, selector, selected string
		endpoints, ordered       []domaintest.ResolvedEndpoint
		env                      map[string]string
	}{
		{"none", "", "", nil, nil, map[string]string{"SOHA_ENV_KEY": "test"}},
		{"one after deduplication", "", "grpc", []domaintest.ResolvedEndpoint{internal, internal}, []domaintest.ResolvedEndpoint{internal},
			map[string]string{"SOHA_ENV_KEY": "test", "SOHA_TARGET_ENDPOINT_URL": internal.URL, "SOHA_ENDPOINT_SHOP_API_INTERNAL": internal.URL}},
		{"multiple need selection", "", "", []domaintest.ResolvedEndpoint{internal, external, internal}, []domaintest.ResolvedEndpoint{external, internal},
			map[string]string{"SOHA_ENV_KEY": "test"}},
		{"unknown needs selection", "missing", "", []domaintest.ResolvedEndpoint{internal, external}, []domaintest.ResolvedEndpoint{external, internal},
			map[string]string{"SOHA_ENV_KEY": "test"}},
		{"name selection", "GRPC", "grpc", []domaintest.ResolvedEndpoint{internal, external}, []domaintest.ResolvedEndpoint{external, internal},
			map[string]string{"SOHA_ENV_KEY": "test", "SOHA_TARGET_ENDPOINT_URL": internal.URL, "SOHA_ENDPOINT_SHOP_API_INTERNAL": internal.URL}},
		{"purpose selection", "BROWSER", "web", []domaintest.ResolvedEndpoint{internal, external}, []domaintest.ResolvedEndpoint{external, internal},
			map[string]string{"SOHA_ENV_KEY": "test", "SOHA_TARGET_ENDPOINT_URL": external.URL, "SOHA_ENDPOINT_SHOP_API_EXTERNAL": external.URL}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original := slices.Clone(tc.endpoints)
			got := BuildEndpointPreview("env-id", "test", "svc-id", "shop-api", tc.selector, tc.endpoints, []string{"upstream warning"})
			needSelection := tc.selected == "" && (tc.selector != "" || len(tc.ordered) > 1)
			if got.HasExposedEndpoints != (len(tc.ordered) > 0) || got.RequiresSelection != needSelection ||
				got.SelectedEndpoint != tc.selected || !maps.Equal(got.InjectedEnv, tc.env) ||
				!slices.Equal(got.Endpoints, tc.ordered) || !slices.Equal(tc.endpoints, original) {
				t.Fatalf("preview = %+v", got)
			}
			if got.Warnings[0] != "upstream warning" || (needSelection && tc.selector == "" && !strings.Contains(strings.Join(got.Warnings, " "), "${{ envRef.test.shop-api.endpoints.web }}")) {
				t.Fatalf("warnings = %v", got.Warnings)
			}
		})
	}
}

func TestBuildEndpointPreviewRequiresExactlyOneSelectorMatch(t *testing.T) {
	a := domaintest.ResolvedEndpoint{Name: "one", Purpose: "api", URL: "https://one.test"}
	b := domaintest.ResolvedEndpoint{Name: "two", Purpose: "api", URL: "https://two.test"}
	for _, tc := range []struct {
		name, selector, warning string
		endpoints               []domaintest.ResolvedEndpoint
	}{
		{"absent among none", "wrong", "matches no endpoint", nil},
		{"absent among one", "wrong", "matches no endpoint", []domaintest.ResolvedEndpoint{a}},
		{"shared purpose", "api", "Specify a unique endpoint name", []domaintest.ResolvedEndpoint{a, b}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := BuildEndpointPreview("env", "test", "", "", tc.selector, tc.endpoints, nil)
			if !got.RequiresSelection || got.SelectedEndpoint != "" || got.InjectedEnv["SOHA_TARGET_ENDPOINT_URL"] != "" ||
				!strings.Contains(strings.Join(got.Warnings, " "), tc.warning) {
				t.Fatalf("preview = %+v", got)
			}
		})
	}
}
