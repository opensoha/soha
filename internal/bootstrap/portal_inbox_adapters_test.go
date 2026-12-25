package bootstrap

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	portalinboxhandler "github.com/opensoha/soha/internal/api/handlers/portalinbox"
	appaccess "github.com/opensoha/soha/internal/application/access"
	appaigateway "github.com/opensoha/soha/internal/application/aigateway"
	appinbox "github.com/opensoha/soha/internal/application/portalinbox"
	identity "github.com/opensoha/soha/internal/domain/identity"
	inbox "github.com/opensoha/soha/internal/domain/portalinbox"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
)

func TestPortalInboxEmployeeListAndDecisionAuthorization(t *testing.T) {
	resolver := appaccess.NewPermissionResolver(connectorRuntimeRoleReader{matrix: map[string][]string{
		"employee": {appaccess.PermIdentityPortalView},
	}})
	principal := identity.Principal{UserID: "employee-1", Roles: []string{"employee"}}
	gateway := appaigateway.NewWithDeps(appaigateway.ServiceDeps{Permissions: resolver})
	handler := portalinboxhandler.New(appinbox.New(resolver, appinbox.WithAIGatewaySource(portalGatewaySource{gateway})))
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("principal", principal) })
	router.GET("/portal/inbox", handler.List)
	router.POST("/portal/inbox/:itemId/decide", handler.Decide)

	listResponse := httptest.NewRecorder()
	router.ServeHTTP(listResponse, httptest.NewRequest(http.MethodGet, "/portal/inbox", nil))
	var payload sohaapi.PortalInboxListEnvelope
	if listResponse.Code != http.StatusOK || json.Unmarshal(listResponse.Body.Bytes(), &payload) != nil {
		t.Fatalf("list = %d %s", listResponse.Code, listResponse.Body)
	}
	if len(payload.Data.Items) != 0 || len(payload.Data.DegradedSources) != 0 || payload.Data.Counts.TotalActionable != 0 {
		t.Fatalf("employee list = %+v, want an empty healthy inbox", payload.Data)
	}

	decision := httptest.NewRequest(http.MethodPost, "/portal/inbox/ai_gateway_approval:request-1/decide", strings.NewReader(`{"decision":"approve"}`))
	decision.Header.Set("Content-Type", "application/json")
	decisionResponse := httptest.NewRecorder()
	router.ServeHTTP(decisionResponse, decision)
	if decisionResponse.Code != http.StatusForbidden {
		t.Fatalf("decide = %d %s, want forbidden", decisionResponse.Code, decisionResponse.Body)
	}
}

func TestPortalInboxModuleToggles(t *testing.T) {
	var modules cfgpkg.ModulesConfig
	modules.Delivery.Enabled = true
	modules.AI.Enabled = true
	check := portalInboxModules(modules, nil)
	for key, want := range map[string]bool{
		appinbox.ModuleKeyDelivery: true, appinbox.ModuleKeyAppHosting: true,
		appinbox.ModuleKeyNetworkAccess: false, appinbox.ModuleKeyHeya: true, appinbox.ModuleKeyAIGateway: false,
	} {
		if got, _ := check(key); got != want {
			t.Errorf("%s enabled = %v, want %v", key, got, want)
		}
	}
}

func TestPortalInboxHeyaInquiryTargetPath(t *testing.T) {
	if got := heyaInquiryTargetPath("019b9f0a-6b0a-7b1c-8f12-1234567890ab"); got != "/heya?inquiry=019b9f0a-6b0a-7b1c-8f12-1234567890ab" {
		t.Fatalf("inquiry target path = %q", got)
	}
	if got := heyaInquiryTargetPath("inquiry+id/with space"); got != "/heya?inquiry=inquiry%2Bid%2Fwith+space" {
		t.Fatalf("escaped inquiry target path = %q", got)
	}
}

func TestPortalInboxVisibilityApprovalDoesNotOfferSelfReview(t *testing.T) {
	const userID = "owner"
	rows := []sohaapi.HostedAppVisibilityApproval{
		{ID: "mine", RequesterUserID: userID},
		{ID: "other", RequesterUserID: "other-owner"},
	}
	items := visibilityInboxItems(rows, identity.Principal{UserID: userID}, true)
	if len(items) != 2 || !items[0].SubmittedBy(userID) || items[0].Actionable() ||
		!items[1].CanApprove || !items[1].CanReject || !items[1].RequiresReasonOnReject {
		t.Fatalf("visibility items = %+v", items)
	}
	if items[0].SubKind != inbox.SubKindAppHostingVisibility {
		t.Fatalf("visibility subKind = %s", items[0].SubKind)
	}
}
