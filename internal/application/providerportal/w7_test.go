package providerportal

import (
	"context"
	"errors"
	"testing"
	"time"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainportal "github.com/opensoha/soha/internal/domain/providerportal"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type providerCheckedPortalRepo struct {
	*memoryPortalRepo
	enabledProviders map[string]bool
}

func (r *providerCheckedPortalRepo) IsProviderEnabled(_ context.Context, providerID string) (bool, error) {
	return r.enabledProviders[providerID], nil
}

type capturePortalAudit struct {
	entries []domainaudit.Entry
}

func (a *capturePortalAudit) Record(_ context.Context, entry domainaudit.Entry) error {
	a.entries = append(a.entries, entry)
	return nil
}

func TestW7PortalRequiresStepUpDisabledProviderAuditAndRecentFiltering(t *testing.T) {
	now := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	baseRepo := &memoryPortalRepo{
		applications: map[string]domainportal.Application{
			"app-mfa": {
				ID:            "app-mfa",
				Slug:          "vault",
				Name:          "Vault",
				ProviderType:  domainportal.ProviderTypeOIDC,
				ProviderID:    "prov-enabled",
				LaunchURL:     "https://vault.example.org/login",
				PortalVisible: true,
				Status:        domainportal.ApplicationStatusEnabled,
				Metadata: map[string]any{
					"accessPolicy": map[string]any{"requireMfa": true},
				},
			},
			"app-disabled-provider": {
				ID:            "app-disabled-provider",
				Slug:          "legacy",
				Name:          "Legacy",
				ProviderType:  domainportal.ProviderTypeOIDC,
				ProviderID:    "prov-disabled",
				LaunchURL:     "https://legacy.example.org/login",
				PortalVisible: true,
				Status:        domainportal.ApplicationStatusEnabled,
			},
			"app-open": {
				ID:            "app-open",
				Slug:          "docs",
				Name:          "Docs",
				ProviderType:  domainportal.ProviderTypeLink,
				LaunchURL:     "https://docs.example.org",
				PortalVisible: true,
				Status:        domainportal.ApplicationStatusEnabled,
			},
		},
		launches: []domainportal.ApplicationLaunch{
			{ID: "l-1", ApplicationID: "app-disabled-provider", UserID: "usr-1", Result: "allow", CreatedAt: now},
			{ID: "l-2", ApplicationID: "app-open", UserID: "usr-1", Result: "allow", CreatedAt: now},
		},
	}
	repo := &providerCheckedPortalRepo{
		memoryPortalRepo: baseRepo,
		enabledProviders: map[string]bool{
			"prov-enabled":  true,
			"prov-disabled": false,
		},
	}
	audit := &capturePortalAudit{}
	svc := New(repo, nil, audit)
	principal := domainidentity.Principal{UserID: "usr-1", UserName: "alice"}

	// Without MFA: app-mfa stays visible with RequiresStepUp=true; app-disabled-provider is excluded!
	noMFACtx := WithAccessPolicyContext(context.Background(), domainportal.AccessPolicyContext{
		SourceIP: "10.0.0.1", MFAAuthenticated: false, Now: now,
	})
	items, err := svc.ListPortalApplications(noMFACtx, principal)
	if err != nil {
		t.Fatalf("ListPortalApplications err = %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("ListPortalApplications len = %d, want 2 (%#v)", len(items), items)
	}
	byID := map[string]domainportal.Application{}
	for _, item := range items {
		byID[item.ID] = item
	}
	if !byID["app-mfa"].RequiresStepUp {
		t.Fatal("expected app-mfa to have RequiresStepUp=true when MFA not completed")
	}
	if byID["app-open"].RequiresStepUp {
		t.Fatal("expected app-open to have RequiresStepUp=false")
	}
	if _, found := byID["app-disabled-provider"]; found {
		t.Fatal("app bound to disabled provider must not appear in portal")
	}

	// Launching app-mfa without MFA returns ErrMFARequired and records a denied audit entry!
	if _, err := svc.Launch(noMFACtx, principal, "app-mfa"); !errors.Is(err, apperrors.ErrMFARequired) {
		t.Fatalf("Launch app-mfa without MFA err = %v, want ErrMFARequired", err)
	}
	if len(audit.entries) == 0 || audit.entries[len(audit.entries)-1].Result != "deny" || audit.entries[len(audit.entries)-1].Action != "portal.launch" {
		t.Fatalf("expected denied portal.launch audit entry, got %#v", audit.entries)
	}

	// With MFA: app-mfa has RequiresStepUp=false and Launch succeeds.
	mfaCtx := WithAccessPolicyContext(context.Background(), domainportal.AccessPolicyContext{
		SourceIP: "10.0.0.1", MFAAuthenticated: true, Now: now,
	})
	decision, err := svc.Launch(mfaCtx, principal, "app-mfa")
	if err != nil || decision.Decision != "allow" || decision.Application.RequiresStepUp {
		t.Fatalf("Launch app-mfa with MFA = (%#v, %v)", decision, err)
	}

	// Disabled provider denies GetPortalApplication and Launch.
	if _, err := svc.GetPortalApplication(mfaCtx, principal, "app-disabled-provider"); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("GetPortalApplication disabled provider err = %v, want ErrAccessDenied", err)
	}

	// ListRecent filters out app-disabled-provider by live permissions.
	recent, err := svc.ListRecent(noMFACtx, principal, 10)
	if err != nil {
		t.Fatalf("ListRecent err = %v", err)
	}
	for _, r := range recent {
		if r.ApplicationID == "app-disabled-provider" {
			t.Fatal("ListRecent leaked launch for app whose bound provider is disabled")
		}
	}
}

func TestW7SafeLaunchAndIconURLValidation(t *testing.T) {
	badURLs := []string{
		`https://evil.example\path`,
		`https:opaque.example`,
		`https://user:pass@evil.example/app`,
		`https:///empty-host`,
		`//protocol-relative.example`,
		`/\backslash-relative`,
		"https://evil.example/\r\ninjected",
		`javascript:alert(1)`,
		`data:text/html,<script>alert(1)</script>`,
	}
	for _, raw := range badURLs {
		if isSafeLaunchURL(raw) {
			t.Errorf("isSafeLaunchURL(%q) = true, want false", raw)
		}
		if isSafeIconURL(raw) {
			t.Errorf("isSafeIconURL(%q) = true, want false", raw)
		}
	}
	goodURLs := []string{
		"https://app.example.org/login?next=%2Fhome",
		"http://app.test:8080/",
		"/portal/apps/demo",
	}
	for _, raw := range goodURLs {
		if !isSafeLaunchURL(raw) || !isSafeIconURL(raw) {
			t.Errorf("expected %q to be allowed", raw)
		}
	}

	// CreateApplication rejects unsafe iconUrl server-side.
	repo := &memoryPortalRepo{applications: map[string]domainportal.Application{}}
	svc := New(repo, appaccess.NewPermissionResolver(staticRolePermissions{
		matrix: map[string][]string{
			"admin": {appaccess.ManagedActionPermission(appaccess.PermIdentityApplicationsManage, "create")},
		},
	}), nil)
	_, err := svc.CreateApplication(context.Background(), domainidentity.Principal{UserID: "u-admin", Roles: []string{"admin"}}, domainportal.ApplicationInput{
		Name:          "Icon Test",
		ProviderType:  domainportal.ProviderTypeLink,
		LaunchURL:     "https://app.example.org",
		IconURL:       "javascript:alert(1)",
		Status:        domainportal.ApplicationStatusEnabled,
		PortalVisible: true,
	})
	if !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("CreateApplication with javascript iconUrl err = %v, want ErrInvalidArgument", err)
	}
}
