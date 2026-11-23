package routes

import (
	"slices"
	"testing"
)

func TestIntrospectRegisteredRoutesCapturesTiersModulesAndPermissions(t *testing.T) {
	routes := IntrospectRegisteredRoutes()
	if len(routes) < 500 {
		t.Fatalf("expected >= 500 registered routes across all modules, got %d", len(routes))
	}

	var sawPublicHealth, sawProtectedDeliveryMod, sawProtectedMutationPerm bool
	for _, r := range routes {
		if r.Method == "GET" && r.Path == "/healthz" && r.AuthTier == "public" {
			sawPublicHealth = true
		}
		if r.Method == "GET" && r.Path == "/api/v1/delivery/manifest-packages" && r.AuthTier == "protected" && r.ModuleGate == "delivery" {
			sawProtectedDeliveryMod = true
		}
		if r.Method == "POST" && r.Path == "/api/v1/access/roles" && r.PermissionKey != "" && slices.Contains(r.AllowedDefaultRoles, "admin") {
			sawProtectedMutationPerm = true
		}
	}
	if !sawPublicHealth || !sawProtectedDeliveryMod || !sawProtectedMutationPerm {
		t.Fatalf("missing expected introspected landmarks: publicHealth=%v deliveryModule=%v roleMutationPerm=%v",
			sawPublicHealth, sawProtectedDeliveryMod, sawProtectedMutationPerm)
	}
}

func TestRunRouteSecurityProbePassesAllMiddlewareAndRBACChecks(t *testing.T) {
	report, err := RunRouteSecurityProbe()
	if err != nil {
		t.Fatalf("RunRouteSecurityProbe returned error: %v", err)
	}
	if !report.OK || report.PassedSteps != report.TotalSteps {
		for _, step := range report.Steps {
			if !step.Passed {
				t.Errorf("failed step %s (%s %s): got %d, want %d", step.ID, step.Method, step.Path, step.ActualStatus, step.ExpectedStatus)
			}
		}
		t.Fatalf("probe failed: %d/%d passed", report.PassedSteps, report.TotalSteps)
	}
}
