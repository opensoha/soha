package identity

import (
	"strings"
	"testing"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
)

func TestSohaWorkDeviceFlowAcceptedAndExchanged(t *testing.T) {
	service, _, browserPrincipal, browserAccess := newGovernedCLIDeviceTestService(
		t,
		[]string{appaccess.PermAIGatewayInvoke, appaccess.PermObserveAIChatUse},
		"codex",
		"soha",
	)
	verifier := strings.Repeat("w", 64)
	authz, err := service.CreateCLIDeviceAuthorization(t.Context(), domainidentity.CLIDeviceCreate{
		ClientID:            "soha-work",
		ClientVersion:       "2.2.2",
		DeviceName:          "soha-work-desktop",
		CodeChallenge:       pkceChallengeForTest(verifier),
		CodeChallengeMethod: "S256",
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("CreateCLIDeviceAuthorization(soha-work) failed: %v", err)
	}
	if !strings.Contains(authz.VerificationURI, "&client=soha-work") {
		t.Fatalf("expected VerificationURI to include &client=soha-work, got %q", authz.VerificationURI)
	}
	handle := extractHandleFromVerificationURI(t, authz.VerificationURI)
	confirmation, err := service.InspectCLIDeviceAuthorization(t.Context(), browserPrincipal, browserAccess, "https://soha.example", "127.0.0.1", domainidentity.CLIDeviceInspect{
		VerificationHandle: handle,
		UserCode:           authz.UserCode,
	})
	if err != nil {
		t.Fatalf("InspectCLIDeviceAuthorization failed: %v", err)
	}
	if confirmation.ClientID != "soha-work" {
		t.Fatalf("expected confirmation.ClientID=soha-work, got %q", confirmation.ClientID)
	}
	status, err := service.DecideCLIDeviceAuthorization(t.Context(), browserPrincipal, browserAccess, "https://soha.example", "127.0.0.1", domainidentity.CLIDeviceDecision{
		VerificationHandle: handle,
		UserCode:           authz.UserCode,
		ConfirmationID:     confirmation.ConfirmationID,
		Decision:           "approve",
	})
	if err != nil || status.Status != "approved" {
		t.Fatalf("DecideCLIDeviceAuthorization = (%+v, %v)", status, err)
	}
	result, err := service.ExchangeCLIDeviceToken(t.Context(), domainidentity.CLIDeviceTokenRequest{
		DeviceCode:     authz.DeviceCode,
		CodeVerifier:   verifier,
		ClaimRequestID: "22222222-2222-4222-8222-222222222222",
	})
	if err != nil {
		t.Fatalf("ExchangeCLIDeviceToken failed: %v", err)
	}
	if result.Tokens.AccessToken == "" {
		t.Fatalf("expected non-empty access token")
	}
}
