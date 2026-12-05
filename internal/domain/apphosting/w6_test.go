package apphosting

import (
	"errors"
	"strings"
	"testing"

	"github.com/opensoha/soha/internal/platform/apperrors"
)

func TestW6LoopbackAndPublicSchemeEnforcement(t *testing.T) {
	t.Parallel()

	if IsLoopbackTestDomain("apps.local") {
		t.Fatal(".local must not be treated as a loopback dev domain")
	}
	if !IsLoopbackTestDomain("apps.localhost") || !IsLoopbackTestDomain("apps.test") {
		t.Fatal(".localhost and .test must remain allowed loopback dev domains")
	}

	if err := ValidatePublicSchemeForDomain("http", "apps.example.net"); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("http on production domain err = %v, want ErrInvalidArgument", err)
	}
	if err := ValidatePublicSchemeForDomain("http", "apps.local"); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("http on .local domain err = %v, want ErrInvalidArgument", err)
	}
	if err := ValidatePublicSchemeForDomain("http", "apps.test"); err != nil {
		t.Fatalf("http on .test err = %v, want nil", err)
	}
	if err := ValidatePublicSchemeForDomain("https", "apps.example.net"); err != nil {
		t.Fatalf("https on production domain err = %v, want nil", err)
	}
}

func TestW6RequiredGatewayStateAndFailClosedPairwiseVisitorID(t *testing.T) {
	t.Parallel()

	if _, err := ValidateRequiredGatewayState(""); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("empty gatewayState err = %v, want ErrInvalidArgument", err)
	}
	if _, err := ValidateRequiredGatewayState("   "); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("whitespace gatewayState err = %v, want ErrInvalidArgument", err)
	}
	got, err := ValidateRequiredGatewayState("valid-state-123")
	if err != nil || got != "valid-state-123" {
		t.Fatalf("ValidateRequiredGatewayState = (%q, %v)", got, err)
	}

	if _, err := DerivePairwiseVisitorIDChecked(nil, "app_1", "usr_1"); !errors.Is(err, apperrors.ErrServiceUnavailable) {
		t.Fatalf("empty secret err = %v, want ErrServiceUnavailable", err)
	}
	id1, err := DerivePairwiseVisitorIDChecked([]byte("independent-secret"), "app_1", "usr_1")
	if err != nil || !strings.HasPrefix(id1, "ahv_") {
		t.Fatalf("DerivePairwiseVisitorIDChecked = (%q, %v)", id1, err)
	}
	id2, err := DerivePairwiseVisitorIDChecked([]byte("independent-secret"), "app_2", "usr_1")
	if err != nil || id1 == id2 {
		t.Fatalf("expected distinct pairwise IDs per app: %q vs %q (%v)", id1, id2, err)
	}
}
