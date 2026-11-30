package bootstrap

import (
	"context"
	"errors"
	"testing"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appmesh "github.com/opensoha/soha/internal/application/assistantmesh"
	appportal "github.com/opensoha/soha/internal/application/providerportal"
	domainapphosting "github.com/opensoha/soha/internal/domain/apphosting"
	domaincopilot "github.com/opensoha/soha/internal/domain/copilot"
	identity "github.com/opensoha/soha/internal/domain/identity"
	domainportal "github.com/opensoha/soha/internal/domain/providerportal"
)

type onboardingSignalFixture struct {
	t        *testing.T
	wantUser string
	launches []domainportal.ApplicationLaunch
	err      error
}

func (f onboardingSignalFixture) check(principal identity.Principal) {
	f.t.Helper()
	if principal.UserID != f.wantUser {
		f.t.Fatalf("signal principal = %q, want %q", principal.UserID, f.wantUser)
	}
}

func (f onboardingSignalFixture) ListCredentials(_ context.Context, p identity.Principal) ([]sohaapi.MFACredential, error) {
	f.check(p)
	return []sohaapi.MFACredential{{ID: "passkey-1"}}, f.err
}

func (f onboardingSignalFixture) SecuritySummary(ctx context.Context, p identity.Principal) domainportal.PortalSecuritySummary {
	portal := appportal.New(nil, nil, nil)
	portal.SetMFACredentialReader(f)
	return portal.SecuritySummary(ctx, p)
}

func (f onboardingSignalFixture) ListRecent(_ context.Context, p identity.Principal, _ int) ([]domainportal.ApplicationLaunch, error) {
	f.check(p)
	return f.launches, f.err
}

func (f onboardingSignalFixture) HasEnrolledDevice(_ context.Context, p identity.Principal) (bool, error) {
	f.check(p)
	return true, f.err
}

func (f onboardingSignalFixture) ListPersonalSessions(_ context.Context, p identity.Principal) ([]domaincopilot.Session, error) {
	f.check(p)
	return nil, f.err
}

func (f onboardingSignalFixture) ListInquiries(_ context.Context, p identity.Principal, direction string) ([]appmesh.InquiryView, error) {
	f.check(p)
	if direction != "sent" {
		f.t.Fatalf("inquiry direction = %q, want sent", direction)
	}
	return []appmesh.InquiryView{{}}, f.err
}

func (f onboardingSignalFixture) ListApps(_ context.Context, p identity.Principal, filter domainapphosting.AppListFilter) (sohaapi.HostedAppList, error) {
	f.check(p)
	if filter.OwnerUserID != p.UserID || filter.Scope != sohaapi.HostedAppListScopeMine || filter.Limit != 1 {
		f.t.Fatalf("hosted app filter = %+v", filter)
	}
	return sohaapi.HostedAppList{Items: []sohaapi.HostedApp{{ID: "app-1"}}}, f.err
}

func TestPortalOnboardingSystemSignals(t *testing.T) {
	principal := identity.Principal{UserID: "employee-1"}
	for _, tc := range []struct {
		name     string
		launches []domainportal.ApplicationLaunch
		err      error
		verified bool
		launched bool
	}{
		{name: "verified", launches: []domainportal.ApplicationLaunch{{Result: "denied"}, {Result: "allow"}}, verified: true, launched: true},
		{name: "denied launch", launches: []domainportal.ApplicationLaunch{{Result: "denied"}}, verified: true},
		{name: "owner services unavailable", launches: []domainportal.ApplicationLaunch{{Result: "allow"}}, err: errors.New("unavailable")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := onboardingSignalFixture{t: t, wantUser: principal.UserID, launches: tc.launches, err: tc.err}
			signals := portalOnboardingSignals{portal: f, devices: f, hosting: f, sessions: f, mesh: f}
			ctx := context.Background()
			for name, got := range map[string]bool{
				"MFA": signals.HasMFAEnabled(ctx, principal), "device": signals.HasEnrolledDevice(ctx, principal),
				"Heya": signals.HasHeyaActivity(ctx, principal), "hosting": signals.HasHostedAppActivity(ctx, principal),
			} {
				if got != tc.verified {
					t.Errorf("%s verified = %v, want %v", name, got, tc.verified)
				}
			}
			if got := signals.HasRecentAppLaunch(ctx, principal); got != tc.launched {
				t.Errorf("launch verified = %v, want %v", got, tc.launched)
			}
		})
	}
}
