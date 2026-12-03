package networkaccess

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"strings"
	"time"

	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domain "github.com/opensoha/soha/internal/domain/networkaccess"
	"github.com/opensoha/soha/internal/networkidentity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const endpointAuthorizationTTL = 5 * time.Minute

type EndpointTLSCredentials struct {
	URL            string `json:"url"`
	ServerName     string `json:"serverName"`
	CAPEM          string `json:"caPEM"`
	CertificatePEM string `json:"certificatePEM"`
}

type EndpointCertificateBundle struct {
	RuntimeID        string                 `json:"runtimeId"`
	Generation       int                    `json:"generation"`
	ExpiresAt        time.Time              `json:"expiresAt"`
	OverlapExpiresAt *time.Time             `json:"overlapExpiresAt,omitempty"`
	IssuerCAPEM      string                 `json:"issuerCAPEM"`
	Control          EndpointTLSCredentials `json:"control"`
	Ingest           EndpointTLSCredentials `json:"ingest"`
	EnrollmentID     string                 `json:"enrollmentId,omitempty"`
	ChallengeID      string                 `json:"challengeId,omitempty"`
	EnrollmentToken  string                 `json:"enrollmentToken,omitempty"`
}

type EndpointAuthorization struct {
	Authorization string    `json:"authorization"`
	ExpiresAt     time.Time `json:"expiresAt"`
}

type EndpointCSRPair struct {
	ControlCSR         string
	IngestCSR          string
	ControlFingerprint string
	IngestFingerprint  string
}

type EndpointCertificateMetadata struct {
	Fingerprint          string
	PublicKeyFingerprint string
	Serial               string
	AuthorityKeyID       string
}

type EndpointCredentialGeneration struct {
	Bundle    EndpointCertificateBundle
	Control   EndpointCertificateMetadata
	Ingest    EndpointCertificateMetadata
	NotBefore time.Time
}

type EndpointCertificateIssue func(context.Context, string, int, EndpointCSRPair, time.Time) (EndpointCredentialGeneration, error)

type EndpointCredentialProvisioning interface {
	AuthorizeEndpointCertificate(context.Context, string, string, string, string, string, time.Time, time.Time) (domain.EndpointOnboardingRequest, time.Time, error)
	ExchangeEndpointCertificate(context.Context, string, string, string, string, string, EndpointCSRPair, time.Time, EndpointCertificateIssue) (domain.EndpointOnboardingRequest, EndpointCertificateBundle, error)
}

type EndpointCertificateIssuer interface {
	Issue(context.Context, string, string, string, string, time.Time, time.Time) (string, string, error)
}

type EndpointCertificateSigner struct {
	Issuer  EndpointCertificateIssuer
	Control EndpointTLSCredentials
	Ingest  EndpointTLSCredentials
	TTL     time.Duration
}

func (s EndpointCertificateSigner) Sign(ctx context.Context, runtimeID string, generation int, pair EndpointCSRPair, now time.Time) (EndpointCredentialGeneration, error) {
	var result EndpointCredentialGeneration
	now = now.Truncate(time.Second)
	expires := now.Add(s.TTL)
	control, controlCA, err := s.Issuer.Issue(ctx, networkidentity.ScopeNetworkControl, runtimeID, pair.ControlCSR, pair.ControlFingerprint, now, expires)
	if err != nil {
		return result, endpointProvisioningUnavailable()
	}
	ingest, ingestCA, err := s.Issuer.Issue(ctx, networkidentity.ScopeIngest, runtimeID, pair.IngestCSR, pair.IngestFingerprint, now, expires)
	if err != nil || ingestCA != controlCA {
		return result, endpointProvisioningUnavailable()
	}
	controlLeaf, controlIdentity, err := endpointIssuedIdentity(control, networkidentity.ScopeNetworkControl, runtimeID, pair.ControlFingerprint)
	if err != nil {
		return result, err
	}
	ingestLeaf, ingestIdentity, err := endpointIssuedIdentity(ingest, networkidentity.ScopeIngest, runtimeID, pair.IngestFingerprint)
	if err != nil {
		return result, err
	}
	if !controlLeaf.NotAfter.Equal(ingestLeaf.NotAfter) || !controlLeaf.NotBefore.Equal(ingestLeaf.NotBefore) ||
		controlLeaf.SerialNumber.Cmp(ingestLeaf.SerialNumber) == 0 {
		return result, endpointProvisioningUnavailable()
	}
	controlTLS, ingestTLS := s.Control, s.Ingest
	controlTLS.CertificatePEM, ingestTLS.CertificatePEM = control, ingest
	return EndpointCredentialGeneration{
		Bundle: EndpointCertificateBundle{RuntimeID: runtimeID, Generation: generation, IssuerCAPEM: controlCA,
			ExpiresAt: controlLeaf.NotAfter, Control: controlTLS, Ingest: ingestTLS},
		Control: controlIdentity, Ingest: ingestIdentity, NotBefore: controlLeaf.NotBefore,
	}, nil
}

func endpointIssuedIdentity(encoded, scope, runtimeID, fingerprint string) (*x509.Certificate, EndpointCertificateMetadata, error) {
	block, _ := pem.Decode([]byte(encoded))
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, EndpointCertificateMetadata{}, endpointProvisioningUnavailable()
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, EndpointCertificateMetadata{}, endpointProvisioningUnavailable()
	}
	identity, err := networkidentity.ParseCertificate(leaf, scope)
	if err != nil || identity.Kind != "endpoint" || identity.ID != runtimeID || identity.PublicKeyFingerprint != fingerprint ||
		!networkidentity.IsManagedEndpointCertificate(leaf) || len(leaf.AuthorityKeyId) == 0 {
		return nil, EndpointCertificateMetadata{}, endpointProvisioningUnavailable()
	}
	return leaf, EndpointCertificateMetadata{Fingerprint: identity.CertificateFingerprint, PublicKeyFingerprint: fingerprint,
		Serial: leaf.SerialNumber.Text(16), AuthorityKeyID: fmt.Sprintf("%x", leaf.AuthorityKeyId)}, nil
}

func ParseEndpointCSRPair(control, ingest string) (EndpointCSRPair, error) {
	if len(control) == 0 || len(control) > 16384 || len(ingest) == 0 || len(ingest) > 16384 {
		return EndpointCSRPair{}, invalid("endpoint CSRs must be bounded PEM requests")
	}
	controlFingerprint, controlErr := networkidentity.EndpointCSRPublicKeyFingerprint(control)
	ingestFingerprint, ingestErr := networkidentity.EndpointCSRPublicKeyFingerprint(ingest)
	if controlErr != nil || ingestErr != nil || controlFingerprint == ingestFingerprint {
		return EndpointCSRPair{}, invalid("endpoint control and ingest require independently signed CSRs with different keys")
	}
	return EndpointCSRPair{ControlCSR: control, IngestCSR: ingest, ControlFingerprint: controlFingerprint, IngestFingerprint: ingestFingerprint}, nil
}

func (s *EndpointOnboardingService) EnableProvisioning(store EndpointCredentialProvisioning, issue EndpointCertificateIssue) error {
	if isNilDependency(store) || issue == nil {
		return fmt.Errorf("endpoint credential provisioning requires a store and an issuer")
	}
	s.provisioning, s.issue = store, issue
	return nil
}

func (s *EndpointOnboardingService) AuthorizeCertificate(ctx context.Context, p domainidentity.Principal, access domainidentity.AccessContext, origin, id string) (EndpointAuthorization, error) {
	if err := onboardingUser(p, access); err != nil {
		return EndpointAuthorization{}, err
	}
	if s.issue == nil {
		return EndpointAuthorization{}, endpointProvisioningUnavailable()
	}
	if !onboardingRequestID(id) {
		return EndpointAuthorization{}, invalid("requestID must be a UUID")
	}
	origin, err := normalizeEndpointOrigin(origin)
	if err != nil {
		return EndpointAuthorization{}, err
	}
	if !strings.HasPrefix(origin, "https://") {
		return EndpointAuthorization{}, onboardingError(apperrors.ErrAccessDenied, "endpoint_onboarding_https_required", "HTTPS is required to authorize an endpoint.", "终端授权要求 HTTPS。")
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return EndpointAuthorization{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(secret)
	now := s.now().UTC()
	item, expires, err := s.provisioning.AuthorizeEndpointCertificate(ctx, id, p.UserID, access.SessionID, origin, endpointDigest(token), now, now.Add(endpointAuthorizationTTL))
	s.audit(ctx, p, "authorize_certificate", item, err)
	if err != nil {
		return EndpointAuthorization{}, err
	}
	return EndpointAuthorization{Authorization: token, ExpiresAt: expires}, nil
}

func (s *EndpointOnboardingService) ExchangeCertificate(ctx context.Context, id, origin, token, challenge, control, ingest string) (EndpointCertificateBundle, error) {
	if s.issue == nil {
		return EndpointCertificateBundle{}, endpointProvisioningUnavailable()
	}
	if !onboardingRequestID(id) || !validOnboardingOpaqueValue(token, 32) || !validOnboardingOpaqueValue(challenge, 32) {
		return EndpointCertificateBundle{}, invalid("invalid endpoint certificate exchange request")
	}
	origin, err := normalizeEndpointOrigin(origin)
	if err != nil {
		return EndpointCertificateBundle{}, err
	}
	pair, err := ParseEndpointCSRPair(control, ingest)
	if err != nil {
		return EndpointCertificateBundle{}, err
	}
	enrollmentDigest := sha256.Sum256([]byte("soha-endpoint-enrollment-v1:" + token))
	enrollmentToken := base64.RawURLEncoding.EncodeToString(enrollmentDigest[:])
	item, result, err := s.provisioning.ExchangeEndpointCertificate(ctx, id, origin, endpointDigest(token), endpointDigest(challenge), endpointDigest(enrollmentToken), pair, s.now().UTC(), s.issue)
	var actor domainidentity.Principal
	if err == nil {
		actor.UserID = item.UserID
	}
	s.audit(ctx, actor, "exchange_certificate", item, err)
	if err != nil {
		return EndpointCertificateBundle{}, err
	}
	result.EnrollmentToken = enrollmentToken
	return result, nil
}

func endpointDigest(value string) string {
	return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(value)))
}

func endpointProvisioningUnavailable() error {
	return onboardingError(apperrors.ErrServiceUnavailable, "endpoint_onboarding_issuer_unavailable", "Endpoint credential issuance is unavailable.", "终端证书签发不可用。")
}
