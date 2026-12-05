package siteisolation

import (
	"errors"
	"testing"

	"github.com/opensoha/soha/internal/platform/apperrors"
)

func TestValidateAppsDomainIsolatedFromCore(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		appsDomain string
		coreURL    string
		wantErr    bool
	}{
		{"same eTLD+1 rejected", "apps.example.com", "https://soha.example.com", true},
		{"same multi-label public suffix rejected", "apps.corp.co.uk", "https://soha.corp.co.uk", true},
		{"exact same host rejected", "soha.example.com", "https://soha.example.com", true},
		{"distinct eTLD+1 allowed", "apps.example.net", "https://soha.example.com", false},
		{"distinct multi-label eTLD+1 allowed", "soha-apps.co.uk", "https://soha.corp.co.uk", false},
		{"loopback test domain exempted", "apps.test", "http://core.test:8080", false},
		{"loopback localhost exempted", "apps.localhost", "http://localhost:8080", false},
		{"empty core URL allowed", "apps.example.net", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := ValidateAppsDomainIsolatedFromCore(tc.appsDomain, tc.coreURL)
			if tc.wantErr && !errors.Is(err, apperrors.ErrInvalidArgument) {
				t.Fatalf("ValidateAppsDomainIsolatedFromCore(%q, %q) = %v, want ErrInvalidArgument", tc.appsDomain, tc.coreURL, err)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("ValidateAppsDomainIsolatedFromCore(%q, %q) = %v, want nil", tc.appsDomain, tc.coreURL, err)
			}
		})
	}
}
