package bootstrap

import (
	"context"
	"slices"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	portalonboardinghandler "github.com/opensoha/soha/internal/api/handlers/portalonboarding"
	apiroutes "github.com/opensoha/soha/internal/api/routes"
	appmesh "github.com/opensoha/soha/internal/application/assistantmesh"
	apponboarding "github.com/opensoha/soha/internal/application/portalonboarding"
	domainapphosting "github.com/opensoha/soha/internal/domain/apphosting"
	domaincopilot "github.com/opensoha/soha/internal/domain/copilot"
	identity "github.com/opensoha/soha/internal/domain/identity"
	domainportal "github.com/opensoha/soha/internal/domain/providerportal"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
	onboardingrepo "github.com/opensoha/soha/internal/repository/portalonboarding"
	"gorm.io/gorm"
)

type portalOnboardingIdentity interface {
	SecuritySummary(context.Context, identity.Principal) domainportal.PortalSecuritySummary
	ListRecent(context.Context, identity.Principal, int) ([]domainportal.ApplicationLaunch, error)
}

type portalOnboardingDevices interface {
	HasEnrolledDevice(context.Context, identity.Principal) (bool, error)
}

type portalOnboardingHosting interface {
	ListApps(context.Context, identity.Principal, domainapphosting.AppListFilter) (sohaapi.HostedAppList, error)
}

type portalOnboardingSessions interface {
	ListPersonalSessions(context.Context, identity.Principal) ([]domaincopilot.Session, error)
}

type portalOnboardingInquiries interface {
	ListInquiries(context.Context, identity.Principal, string) ([]appmesh.InquiryView, error)
}

type portalOnboardingSignals struct {
	portal   portalOnboardingIdentity
	devices  portalOnboardingDevices
	hosting  portalOnboardingHosting
	sessions portalOnboardingSessions
	mesh     portalOnboardingInquiries
}

func wirePortalOnboarding(deps *apiroutes.Dependencies, db *gorm.DB, modules cfgpkg.ModulesConfig, core *coreServices, heya *portalHeyaSource) {
	signals := portalOnboardingSignals{portal: core.providerPortalService, hosting: core.appHostingService}
	if modules.Security.Enabled {
		signals.devices = core.networkAccessService
	}
	if heya != nil {
		signals.sessions = heya.access
		signals.mesh = heya.reception
	}
	deps.PortalOnboarding = portalonboardinghandler.New(apponboarding.New(onboardingrepo.New(db), core.permissionResolver, signals))
}

func (s portalOnboardingSignals) HasMFAEnabled(ctx context.Context, principal identity.Principal) bool {
	return s.portal.SecuritySummary(ctx, principal).MFAEnabled
}

func (s portalOnboardingSignals) HasEnrolledDevice(ctx context.Context, principal identity.Principal) bool {
	if s.devices == nil {
		return false
	}
	enrolled, err := s.devices.HasEnrolledDevice(ctx, principal)
	return err == nil && enrolled
}

func (s portalOnboardingSignals) HasRecentAppLaunch(ctx context.Context, principal identity.Principal) bool {
	rows, err := s.portal.ListRecent(ctx, principal, 10)
	return err == nil && slices.ContainsFunc(rows, func(launch domainportal.ApplicationLaunch) bool {
		return launch.Result == "allow"
	})
}

func (s portalOnboardingSignals) HasHeyaActivity(ctx context.Context, principal identity.Principal) bool {
	if s.sessions != nil {
		sessions, err := s.sessions.ListPersonalSessions(ctx, principal)
		if err == nil && len(sessions) > 0 {
			return true
		}
	}
	if s.mesh == nil {
		return false
	}
	inquiries, err := s.mesh.ListInquiries(ctx, principal, "sent")
	return err == nil && len(inquiries) > 0
}

func (s portalOnboardingSignals) HasHostedAppActivity(ctx context.Context, principal identity.Principal) bool {
	apps, err := s.hosting.ListApps(ctx, principal, domainapphosting.AppListFilter{
		Scope: sohaapi.HostedAppListScopeMine, OwnerUserID: principal.UserID, Limit: 1,
	})
	return err == nil && len(apps.Items) > 0
}
