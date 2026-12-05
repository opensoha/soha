package identityprovider

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/secretcrypto"
)

type samlProviderRepository interface {
	CreateSAMLProvider(context.Context, domainprovider.Provider, domainprovider.SAMLServiceProvider, domainprovider.SAMLSigningKey) (domainprovider.Provider, error)
	UpdateSAMLProvider(context.Context, domainprovider.Provider, domainprovider.SAMLServiceProvider) (domainprovider.Provider, error)
	UpsertSAMLServiceProvider(context.Context, domainprovider.SAMLServiceProvider) error
	GetSAMLServiceProvider(context.Context, string) (domainprovider.SAMLServiceProvider, error)
	GetActiveSAMLSigningKey(context.Context, string) (domainprovider.SAMLSigningKey, error)
	GetSAMLSigningKey(context.Context, string) (domainprovider.SAMLSigningKey, error)
	ListSAMLMetadataSigningKeys(context.Context, string, time.Time) ([]domainprovider.SAMLSigningKey, error)
	RotateSAMLSigningKey(context.Context, string, domainprovider.SAMLSigningKey, time.Time) (domainprovider.SAMLSigningKey, domainprovider.SAMLSigningKey, error)
	ConsumeSAMLReplayKey(context.Context, string, string, string, time.Time) error
}

type samlCertificateLifecycleRepository interface {
	GetLatestActiveSAMLSigningKey(context.Context, string) (domainprovider.SAMLSigningKey, error)
	ListSAMLSigningKeys(context.Context, string) ([]domainprovider.SAMLSigningKey, error)
	StageSAMLSigningKey(context.Context, domainprovider.SAMLSigningKey) (domainprovider.SAMLSigningKey, error)
	PromoteStagedSAMLSigningKey(context.Context, string, string, time.Time) (domainprovider.SAMLSigningKey, domainprovider.SAMLSigningKey, error)
}

func (s *Service) ListSAMLProviderCertificates(ctx context.Context, principal domainidentity.Principal, providerID string) ([]domainprovider.SAMLCertificateInfo, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermIdentityProvidersView); err != nil {
		return nil, err
	}
	provider, err := s.repo.GetProvider(ctx, strings.TrimSpace(providerID))
	if err != nil {
		return nil, err
	}
	if provider.Type != domainprovider.ProviderTypeSAML {
		return nil, fmt.Errorf("%w: provider must use SAML", apperrors.ErrInvalidArgument)
	}
	if lifecycle, ok := s.repo.(samlCertificateLifecycleRepository); ok {
		keys, err := lifecycle.ListSAMLSigningKeys(ctx, provider.ID)
		if err != nil {
			return nil, err
		}
		return samlCertificateInfoList(keys), nil
	}
	repository, ok := s.repo.(samlProviderRepository)
	if !ok {
		return nil, fmt.Errorf("%w: SAML provider repository is not configured", apperrors.ErrUnsupportedOperation)
	}
	keys, err := repository.ListSAMLMetadataSigningKeys(ctx, provider.ID, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	return samlCertificateInfoList(keys), nil
}

func (s *Service) StageSAMLProviderCertificate(ctx context.Context, principal domainidentity.Principal, providerID string) (domainprovider.SAMLCertificateInfo, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermIdentityProvidersManage, "rotate")); err != nil {
		return domainprovider.SAMLCertificateInfo{}, err
	}
	provider, err := s.repo.GetProvider(ctx, strings.TrimSpace(providerID))
	if err != nil {
		return domainprovider.SAMLCertificateInfo{}, err
	}
	if provider.Type != domainprovider.ProviderTypeSAML {
		return domainprovider.SAMLCertificateInfo{}, fmt.Errorf("%w: provider must use SAML", apperrors.ErrInvalidArgument)
	}
	lifecycle, ok := s.repo.(samlCertificateLifecycleRepository)
	if !ok {
		return domainprovider.SAMLCertificateInfo{}, fmt.Errorf("%w: SAML certificate staging is not supported by repository", apperrors.ErrUnsupportedOperation)
	}
	now := time.Now().UTC()
	generated, err := s.generateSAMLSigningKey(provider.ID, now)
	if err != nil {
		return domainprovider.SAMLCertificateInfo{}, err
	}
	generated.Active = false
	generated.Stage = domainprovider.SAMLSigningKeyStageStaged
	staged, err := lifecycle.StageSAMLSigningKey(ctx, generated)
	if err != nil {
		return domainprovider.SAMLCertificateInfo{}, err
	}
	s.recordAudit(ctx, principal, "identity.saml.certificate.stage", "success", provider, domainprovider.OIDCClient{}, map[string]any{
		"stagedCertificateId": staged.ID,
		"fingerprintSha256":   staged.FingerprintSHA256,
	})
	return samlCertificateInfo(staged), nil
}

func (s *Service) PromoteSAMLProviderCertificate(ctx context.Context, principal domainidentity.Principal, providerID, stagedCertificateID string, request sohaapi.SAMLCertificateRotateRequest) (sohaapi.SAMLCertificateRotation, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermIdentityProvidersManage, "rotate")); err != nil {
		return sohaapi.SAMLCertificateRotation{}, err
	}
	if _, err := s.samlProviderRepository(request); err != nil {
		return sohaapi.SAMLCertificateRotation{}, err
	}
	provider, err := s.repo.GetProvider(ctx, strings.TrimSpace(providerID))
	if err != nil {
		return sohaapi.SAMLCertificateRotation{}, err
	}
	if provider.Type != domainprovider.ProviderTypeSAML {
		return sohaapi.SAMLCertificateRotation{}, fmt.Errorf("%w: provider must use SAML", apperrors.ErrInvalidArgument)
	}
	lifecycle, ok := s.repo.(samlCertificateLifecycleRepository)
	if !ok {
		return sohaapi.SAMLCertificateRotation{}, fmt.Errorf("%w: SAML certificate promotion is not supported by repository", apperrors.ErrUnsupportedOperation)
	}
	now := time.Now().UTC()
	overlapEnds := now.Add(time.Duration(request.OverlapSeconds) * time.Second)
	retiring, active, err := lifecycle.PromoteStagedSAMLSigningKey(ctx, provider.ID, strings.TrimSpace(stagedCertificateID), overlapEnds)
	if err != nil {
		return sohaapi.SAMLCertificateRotation{}, err
	}
	s.recordAudit(ctx, principal, "identity.saml.certificate.promote", "success", provider, domainprovider.OIDCClient{}, map[string]any{
		"retiringCertificateId": retiring.ID,
		"activeCertificateId":   active.ID,
		"overlapSeconds":        request.OverlapSeconds,
	})
	return sohaapi.SAMLCertificateRotation{
		Active:        samlCertificateSummary(active, sohaapi.CertificateSummaryStatusActive),
		Retiring:      samlCertificateSummary(retiring, sohaapi.CertificateSummaryStatusRetiring),
		OverlapEndsAt: overlapEnds,
	}, nil
}

func (s *Service) RotateSAMLCertificate(ctx context.Context, principal domainidentity.Principal, certificateID string, request sohaapi.SAMLCertificateRotateRequest) (sohaapi.SAMLCertificateRotation, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermIdentityProvidersManage, "rotate")); err != nil {
		return sohaapi.SAMLCertificateRotation{}, err
	}
	repository, err := s.samlProviderRepository(request)
	if err != nil {
		return sohaapi.SAMLCertificateRotation{}, err
	}
	return s.rotateSAMLCertificate(ctx, principal, repository, strings.TrimSpace(certificateID), request)
}

func (s *Service) RotateSAMLProviderCertificate(ctx context.Context, principal domainidentity.Principal, providerID string, request sohaapi.SAMLCertificateRotateRequest) (sohaapi.SAMLCertificateRotation, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermIdentityProvidersManage, "rotate")); err != nil {
		return sohaapi.SAMLCertificateRotation{}, err
	}
	provider, err := s.repo.GetProvider(ctx, strings.TrimSpace(providerID))
	if err != nil {
		return sohaapi.SAMLCertificateRotation{}, err
	}
	if provider.Type != domainprovider.ProviderTypeSAML {
		return sohaapi.SAMLCertificateRotation{}, fmt.Errorf("%w: provider must use SAML", apperrors.ErrInvalidArgument)
	}
	repository, err := s.samlProviderRepository(request)
	if err != nil {
		return sohaapi.SAMLCertificateRotation{}, err
	}
	// Allow rotating even an expired active key so operators are never locked out.
	var current domainprovider.SAMLSigningKey
	if lifecycle, ok := s.repo.(samlCertificateLifecycleRepository); ok {
		current, err = lifecycle.GetLatestActiveSAMLSigningKey(ctx, provider.ID)
	} else {
		current, err = repository.GetActiveSAMLSigningKey(ctx, provider.ID)
	}
	if err != nil {
		return sohaapi.SAMLCertificateRotation{}, err
	}
	return s.rotateSAMLCertificate(ctx, principal, repository, current.ID, request)
}

func (s *Service) samlProviderRepository(request sohaapi.SAMLCertificateRotateRequest) (samlProviderRepository, error) {
	if request.OverlapSeconds < 0 || request.OverlapSeconds > int((30*24*time.Hour)/time.Second) {
		return nil, fmt.Errorf("%w: SAML certificate overlap must be between 0 and 2592000 seconds", apperrors.ErrInvalidArgument)
	}
	repository, ok := s.repo.(samlProviderRepository)
	if !ok {
		return nil, fmt.Errorf("%w: SAML provider repository is not configured", apperrors.ErrUnsupportedOperation)
	}
	return repository, nil
}

func (s *Service) rotateSAMLCertificate(ctx context.Context, principal domainidentity.Principal, repository samlProviderRepository, certificateID string, request sohaapi.SAMLCertificateRotateRequest) (sohaapi.SAMLCertificateRotation, error) {
	now := time.Now().UTC()
	current, err := repository.GetSAMLSigningKey(ctx, certificateID)
	if err != nil {
		return sohaapi.SAMLCertificateRotation{}, err
	}
	generated, err := s.generateSAMLSigningKey(current.ProviderID, now)
	if err != nil {
		return sohaapi.SAMLCertificateRotation{}, err
	}
	retiring, active, err := repository.RotateSAMLSigningKey(ctx, certificateID, generated, now.Add(time.Duration(request.OverlapSeconds)*time.Second))
	if err != nil {
		return sohaapi.SAMLCertificateRotation{}, err
	}
	s.recordAudit(ctx, principal, "identity.saml.certificate.rotate", "success", domainprovider.Provider{ID: retiring.ProviderID, Type: domainprovider.ProviderTypeSAML}, domainprovider.OIDCClient{}, map[string]any{"retiringCertificateId": retiring.ID, "activeCertificateId": active.ID, "overlapSeconds": request.OverlapSeconds})
	return sohaapi.SAMLCertificateRotation{Active: samlCertificateSummary(active, sohaapi.CertificateSummaryStatusActive), Retiring: samlCertificateSummary(retiring, sohaapi.CertificateSummaryStatusRetiring), OverlapEndsAt: *retiring.RetireAfter}, nil
}

func samlCertificateInfoList(keys []domainprovider.SAMLSigningKey) []domainprovider.SAMLCertificateInfo {
	items := make([]domainprovider.SAMLCertificateInfo, 0, len(keys))
	for _, key := range keys {
		items = append(items, samlCertificateInfo(key))
	}
	return items
}

func samlCertificateInfo(key domainprovider.SAMLSigningKey) domainprovider.SAMLCertificateInfo {
	stage := strings.TrimSpace(key.Stage)
	if stage == "" {
		if key.Active {
			stage = domainprovider.SAMLSigningKeyStageActive
		} else {
			stage = domainprovider.SAMLSigningKeyStageRetiring
		}
	}
	info := domainprovider.SAMLCertificateInfo{
		ID:                key.ID,
		ProviderID:        key.ProviderID,
		CertificatePEM:    key.CertificatePEM,
		FingerprintSHA256: key.FingerprintSHA256,
		Stage:             stage,
		Active:            key.Active,
		NotBefore:         key.NotBefore.UTC(),
		NotAfter:          key.NotAfter.UTC(),
		RetireAfter:       key.RetireAfter,
		CreatedAt:         key.CreatedAt.UTC(),
	}
	if block, _ := pem.Decode([]byte(key.CertificatePEM)); block != nil {
		if certificate, err := x509.ParseCertificate(block.Bytes); err == nil {
			info.Subject, info.Issuer = certificate.Subject.String(), certificate.Issuer.String()
		}
	}
	return info
}

func samlCertificateSummary(key domainprovider.SAMLSigningKey, status sohaapi.CertificateSummaryStatus) sohaapi.CertificateSummary {
	summary := sohaapi.CertificateSummary{ID: key.ID, FingerprintSHA256: key.FingerprintSHA256, NotBefore: key.NotBefore, NotAfter: key.NotAfter, Status: status}
	if block, _ := pem.Decode([]byte(key.CertificatePEM)); block != nil {
		if certificate, err := x509.ParseCertificate(block.Bytes); err == nil {
			summary.Subject, summary.Issuer = certificate.Subject.String(), certificate.Issuer.String()
		}
	}
	return summary
}

func (s *Service) createSAMLProvider(ctx context.Context, item domainprovider.Provider, now time.Time) (domainprovider.Provider, error) {
	repository, ok := s.repo.(samlProviderRepository)
	if !ok {
		return domainprovider.Provider{}, fmt.Errorf("%w: SAML provider repository is not configured", apperrors.ErrUnsupportedOperation)
	}
	serviceProvider, err := samlServiceProviderFromConfig(item, now)
	if err != nil {
		return domainprovider.Provider{}, err
	}
	key, err := s.generateSAMLSigningKey(item.ID, now)
	if err != nil {
		return domainprovider.Provider{}, err
	}
	return repository.CreateSAMLProvider(ctx, item, serviceProvider, key)
}

func (s *Service) updateSAMLProvider(ctx context.Context, item domainprovider.Provider, now time.Time) (domainprovider.Provider, error) {
	repository, ok := s.repo.(samlProviderRepository)
	if !ok {
		return domainprovider.Provider{}, fmt.Errorf("%w: SAML provider repository is not configured", apperrors.ErrUnsupportedOperation)
	}
	serviceProvider, err := samlServiceProviderFromConfig(item, now)
	if err != nil {
		return domainprovider.Provider{}, err
	}
	return repository.UpdateSAMLProvider(ctx, item, serviceProvider)
}

func samlServiceProviderFromConfig(provider domainprovider.Provider, now time.Time) (domainprovider.SAMLServiceProvider, error) {
	acs := configStringSlice(provider.Config, "assertionConsumerServiceUrls", "acsUrls", "acs_urls")
	mappings := samlAttributeMappings(provider.Config["attributeMappings"])
	formats := samlAttributeNameFormats(provider.Config["attributeMappings"])
	rawNameIDFormat := configString(provider.Config, "nameIdFormat", "name_id_format")
	nameIDFormat, err := NormalizeSAMLNameIDFormat(rawNameIDFormat)
	if err != nil {
		return domainprovider.SAMLServiceProvider{}, err
	}
	return domainprovider.SAMLServiceProvider{
		ProviderID:                   provider.ID,
		EntityID:                     configString(provider.Config, "entityId", "entityID", "entity_id"),
		AssertionConsumerServiceURLs: acs,
		NameIDFormat:                 nameIDFormat,
		WantAuthnRequestsSigned:      configBoolean(provider.Config, "wantAuthnRequestsSigned", "want_authn_requests_signed"),
		WantAssertionsSigned:         true,
		SigningCertificatePEM:        configString(provider.Config, "spCertificatePem", "signingCertificatePem", "signing_certificate_pem"),
		AttributeMappings:            mappings,
		AttributeNameFormats:         formats,
		CreatedAt:                    now.UTC(),
		UpdatedAt:                    now.UTC(),
	}, nil
}

func samlAttributeMappings(raw any) map[string]string {
	mappings := map[string]string{}
	switch value := raw.(type) {
	case map[string]any:
		for claim, attribute := range value {
			addSAMLAttributeMapping(mappings, claim, attribute)
		}
	case []any:
		for _, item := range value {
			mapping, ok := item.(map[string]any)
			if !ok {
				continue
			}
			addSAMLAttributeMapping(mappings, fmt.Sprint(mapping["source"]), mapping["target"])
		}
	}
	return mappings
}

func samlAttributeNameFormats(raw any) map[string]string {
	formats := map[string]string{}
	items, ok := raw.([]any)
	if !ok {
		return formats
	}
	for _, item := range items {
		mapping, ok := item.(map[string]any)
		if !ok {
			continue
		}
		target := strings.TrimSpace(fmt.Sprint(mapping["target"]))
		format := strings.TrimSpace(fmt.Sprint(mapping["nameFormat"]))
		if target != "" && target != "<nil>" && format != "" && format != "<nil>" {
			formats[target] = format
		}
	}
	return formats
}

func addSAMLAttributeMapping(mappings map[string]string, claim string, attribute any) {
	claim = strings.TrimSpace(claim)
	name := strings.TrimSpace(fmt.Sprint(attribute))
	if claim != "" && name != "" && name != "<nil>" {
		mappings[claim] = name
	}
}

func (s *Service) generateSAMLSigningKey(providerID string, now time.Time) (domainprovider.SAMLSigningKey, error) {
	now = now.UTC()
	privateKey, err := rsa.GenerateKey(rand.Reader, 3072)
	if err != nil {
		return domainprovider.SAMLSigningKey{}, fmt.Errorf("generate SAML signing key: %w", err)
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serialNumber, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return domainprovider.SAMLSigningKey{}, fmt.Errorf("generate SAML certificate serial: %w", err)
	}
	if serialNumber.Sign() <= 0 {
		serialNumber = big.NewInt(1)
	}
	template := &x509.Certificate{
		SerialNumber: serialNumber, Subject: pkix.Name{CommonName: "Soha SAML " + providerID},
		NotBefore: now.Add(-5 * time.Minute), NotAfter: now.AddDate(2, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature, BasicConstraintsValid: true,
	}
	rawCertificate, err := x509.CreateCertificate(rand.Reader, template, template, &privateKey.PublicKey, privateKey)
	if err != nil {
		return domainprovider.SAMLSigningKey{}, fmt.Errorf("create SAML signing certificate: %w", err)
	}
	privateDER, err := x509.MarshalPKCS8PrivateKey(privateKey)
	if err != nil {
		return domainprovider.SAMLSigningKey{}, fmt.Errorf("marshal SAML signing key: %w", err)
	}
	privatePEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privateDER})
	encrypted, err := secretcrypto.EncryptStringWithKeyring(s.encryptionKeys, string(privatePEM))
	if err != nil {
		return domainprovider.SAMLSigningKey{}, fmt.Errorf("encrypt SAML signing key: %w", err)
	}
	fingerprint := sha256.Sum256(rawCertificate)
	return domainprovider.SAMLSigningKey{
		ID: uuid.NewString(), ProviderID: providerID, EncryptedPrivateKey: encrypted,
		CertificatePEM:    string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: rawCertificate})),
		FingerprintSHA256: hex.EncodeToString(fingerprint[:]), Active: true,
		Stage:     domainprovider.SAMLSigningKeyStageActive,
		NotBefore: template.NotBefore, NotAfter: template.NotAfter, CreatedAt: now,
	}, nil
}
