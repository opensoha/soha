package networkcontrol

import (
	"context"
	"regexp"
	"time"

	access "github.com/opensoha/soha/internal/application/networkaccess"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	"github.com/opensoha/soha/internal/networkidentity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

var endpointRenewalKeyPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)

type EndpointCredentialStore interface {
	RenewManagedEndpoint(context.Context, string, string, string, access.EndpointCSRPair, time.Time, access.EndpointCertificateIssue) (access.EndpointCertificateBundle, error)
	ConfirmManagedEndpoint(context.Context, string, string) error
}

func (s *Service) RenewEndpointCredentials(ctx context.Context, identity networkidentity.Identity, key, controlCSR, ingestCSR string) (result access.EndpointCertificateBundle, err error) {
	defer func() { s.auditEndpointCredential(ctx, identity, "renew", result.Generation, err) }()
	if !managedEndpointControl(identity) {
		return access.EndpointCertificateBundle{}, unauthorizedRuntime()
	}
	if s.options.EndpointCredentialStore == nil || s.options.EndpointCertificateIssuer == nil {
		return access.EndpointCertificateBundle{}, apperrors.ErrServiceUnavailable
	}
	if !endpointRenewalKeyPattern.MatchString(key) {
		return access.EndpointCertificateBundle{}, apperrors.ErrInvalidArgument
	}
	pair, err := access.ParseEndpointCSRPair(controlCSR, ingestCSR)
	if err != nil {
		return access.EndpointCertificateBundle{}, err
	}
	return s.options.EndpointCredentialStore.RenewManagedEndpoint(ctx, identity.ID, identity.CertificateFingerprint, key, pair, s.now().UTC(), s.options.EndpointCertificateIssuer)
}

func (s *Service) ConfirmEndpointCredentials(ctx context.Context, identity networkidentity.Identity) (err error) {
	defer func() { s.auditEndpointCredential(ctx, identity, "confirm_control", 0, err) }()
	if !managedEndpointControl(identity) {
		return unauthorizedRuntime()
	}
	if s.options.EndpointCredentialStore == nil {
		return apperrors.ErrServiceUnavailable
	}
	return s.options.EndpointCredentialStore.ConfirmManagedEndpoint(ctx, identity.ID, identity.CertificateFingerprint)
}

func managedEndpointControl(identity networkidentity.Identity) bool {
	return identity.Scope == networkidentity.ScopeNetworkControl && identity.Kind == "endpoint" &&
		networkidentity.IsManagedEndpointCertificate(identity.Certificate)
}

func (s *Service) auditEndpointCredential(ctx context.Context, identity networkidentity.Identity, action string, generation int, err error) {
	if s.options.EndpointCredentialAudit == nil {
		return
	}
	result := "success"
	if err != nil {
		result = "failure"
	}
	metadata := map[string]any{"runtimeId": identity.ID, "certificateFingerprint": identity.CertificateFingerprint}
	if generation > 0 {
		metadata["generation"] = generation
	}
	name := "network_access.endpoint_onboarding." + action
	_ = s.options.EndpointCredentialAudit.Record(ctx, domainaudit.Entry{
		ActorID: identity.ID, ResourceKind: "EndpointOnboardingRequest", ResourceName: identity.ID,
		Action: name, Result: result, Summary: name, Metadata: metadata,
	})
}
