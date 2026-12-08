package identityprovider

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/keyring"
)

type w3SAMLRuntime struct {
	validateCalls int
	validated     SAMLValidatedRequest
	lastResp      SAMLResponseInput
	lastErrResp   SAMLErrorResponseInput
}

func (r *w3SAMLRuntime) Metadata(SAMLSigningMaterial) ([]byte, error) {
	return []byte("<EntityDescriptor/>"), nil
}
func (r *w3SAMLRuntime) ValidateRequest(_ SAMLSigningMaterial, _ SAMLRequestInput) (SAMLValidatedRequest, error) {
	r.validateCalls++
	return r.validated, nil
}
func (r *w3SAMLRuntime) SignResponse(_ SAMLSigningMaterial, input SAMLResponseInput) ([]byte, error) {
	r.lastResp = input
	return []byte("<Response/>"), nil
}
func (r *w3SAMLRuntime) SignErrorResponse(_ SAMLSigningMaterial, input SAMLErrorResponseInput) ([]byte, error) {
	r.lastErrResp = input
	return []byte("<ErrorResponse/>"), nil
}

type w3SAMLLifecycleRepo struct {
	*memoryRepo
	samlKeys []domainprovider.SAMLSigningKey
}

func (r *w3SAMLLifecycleRepo) GetLatestActiveSAMLSigningKey(_ context.Context, providerID string) (domainprovider.SAMLSigningKey, error) {
	for _, k := range r.samlKeys {
		if k.ProviderID == providerID && k.Active {
			return k, nil
		}
	}
	return r.GetActiveSAMLSigningKey(context.Background(), providerID)
}

func (r *w3SAMLLifecycleRepo) GetSAMLSigningKey(_ context.Context, id string) (domainprovider.SAMLSigningKey, error) {
	for _, k := range r.samlKeys {
		if k.ID == id {
			return k, nil
		}
	}
	return r.memoryRepo.GetSAMLSigningKey(context.Background(), id)
}

func (r *w3SAMLLifecycleRepo) ListSAMLSigningKeys(_ context.Context, providerID string) ([]domainprovider.SAMLSigningKey, error) {
	out := make([]domainprovider.SAMLSigningKey, 0)
	for _, k := range r.samlKeys {
		if k.ProviderID == providerID {
			out = append(out, k)
		}
	}
	return out, nil
}

func (r *w3SAMLLifecycleRepo) ListSAMLMetadataSigningKeys(_ context.Context, providerID string, now time.Time) ([]domainprovider.SAMLSigningKey, error) {
	out := make([]domainprovider.SAMLSigningKey, 0)
	for _, k := range r.samlKeys {
		if k.ProviderID == providerID && !now.Before(k.NotBefore) && now.Before(k.NotAfter) &&
			(k.Active || k.Stage == domainprovider.SAMLSigningKeyStageStaged || (k.RetireAfter != nil && k.RetireAfter.After(now))) {
			out = append(out, k)
		}
	}
	return out, nil
}

func (r *w3SAMLLifecycleRepo) StageSAMLSigningKey(_ context.Context, key domainprovider.SAMLSigningKey) (domainprovider.SAMLSigningKey, error) {
	key.Active = false
	key.Stage = domainprovider.SAMLSigningKeyStageStaged
	r.samlKeys = append(r.samlKeys, key)
	return key, nil
}

func (r *w3SAMLLifecycleRepo) PromoteStagedSAMLSigningKey(_ context.Context, providerID, stagedID string, retireAfter time.Time) (domainprovider.SAMLSigningKey, domainprovider.SAMLSigningKey, error) {
	var retiring, promoted domainprovider.SAMLSigningKey
	for i := range r.samlKeys {
		if r.samlKeys[i].ProviderID != providerID {
			continue
		}
		if r.samlKeys[i].Active {
			r.samlKeys[i].Active = false
			r.samlKeys[i].Stage = domainprovider.SAMLSigningKeyStageRetiring
			t := retireAfter
			r.samlKeys[i].RetireAfter = &t
			retiring = r.samlKeys[i]
		} else if r.samlKeys[i].Stage == domainprovider.SAMLSigningKeyStageStaged && (stagedID == "" || r.samlKeys[i].ID == stagedID) {
			r.samlKeys[i].Active = true
			r.samlKeys[i].Stage = domainprovider.SAMLSigningKeyStageActive
			promoted = r.samlKeys[i]
			r.samlKey = promoted
		}
	}
	if promoted.ID == "" {
		return domainprovider.SAMLSigningKey{}, domainprovider.SAMLSigningKey{}, apperrors.ErrNotFound
	}
	return retiring, promoted, nil
}

func (r *w3SAMLLifecycleRepo) RotateSAMLSigningKey(_ context.Context, certID string, next domainprovider.SAMLSigningKey, retireAfter time.Time) (domainprovider.SAMLSigningKey, domainprovider.SAMLSigningKey, error) {
	for i := range r.samlKeys {
		if r.samlKeys[i].ID == certID {
			r.samlKeys[i].Active = false
			r.samlKeys[i].Stage = domainprovider.SAMLSigningKeyStageRetiring
			t := retireAfter
			r.samlKeys[i].RetireAfter = &t
			retiring := r.samlKeys[i]
			next.Active = true
			next.Stage = domainprovider.SAMLSigningKeyStageActive
			r.samlKeys = append(r.samlKeys, next)
			r.samlKey = next
			return retiring, next, nil
		}
	}
	return r.memoryRepo.RotateSAMLSigningKey(context.Background(), certID, next, retireAfter)
}

func TestW3SAMLPendingBindingForceAuthnPassiveTransientAndCertLifecycle(t *testing.T) {
	ctx := context.Background()
	baseRepo := newMemoryRepo(t)
	baseRepo.provider.Type = domainprovider.ProviderTypeSAML
	baseRepo.samlSP = domainprovider.SAMLServiceProvider{
		ProviderID: baseRepo.provider.ID, EntityID: "urn:example:sp",
		AssertionConsumerServiceURLs: []string{"https://sp.example.test/acs"},
		NameIDFormat:                 SAMLNameIDFormatTransient,
		AttributeMappings:            map[string]string{"username": "uid", "groups": "memberOf"},
	}
	repo := &w3SAMLLifecycleRepo{memoryRepo: baseRepo}
	users := &w2Users{authTime: time.Now().UTC().Add(-4 * time.Minute).Truncate(time.Second), teams: []string{"secops"}}
	rt := &w3SAMLRuntime{
		validated: SAMLValidatedRequest{ID: "req-1", Issuer: "urn:example:sp", ACSURL: "https://sp.example.test/acs", ForceAuthn: true},
	}
	key, err := keyring.NewKey("active", "test-encryption-key-32-bytes-long", time.Now(), nil)
	if err != nil {
		t.Fatal(err)
	}
	ring, err := keyring.New(key, nil)
	if err != nil {
		t.Fatal(err)
	}
	service := NewWithEncryptionKeysAndSAML(repo, users, identityProviderTestPermissions(), nil, ring, rt)
	initialKey, err := service.generateSAMLSigningKey(baseRepo.provider.ID, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	baseRepo.samlKey = initialKey
	repo.samlKeys = []domainprovider.SAMLSigningKey{initialKey}

	resumed := assertW3SAMLPendingBindingAndForceAuthn(t, ctx, service, rt, users, baseRepo.provider.ID)
	originalSP := baseRepo.samlSP
	t.Run("resume rechecks current SP entity and ACS", func(t *testing.T) {
		defer func() { baseRepo.samlSP = originalSP }()
		resumed.ReauthSatisfied = true
		baseRepo.samlSP.EntityID = "urn:example:new-sp"
		if _, err := service.SAMLSSO(ctx, "https://soha.example", baseRepo.provider.ID, "plat-1", users.principal(), resumed); !errors.Is(err, apperrors.ErrInvalidArgument) {
			t.Fatalf("resumed SSO accepted changed SP entity: %v", err)
		}
		baseRepo.samlSP = originalSP
		baseRepo.samlSP.AssertionConsumerServiceURLs = []string{"https://sp.example.test/new-acs"}
		if _, err := service.SAMLSSO(ctx, "https://soha.example", baseRepo.provider.ID, "plat-1", users.principal(), resumed); !errors.Is(err, apperrors.ErrInvalidArgument) {
			t.Fatalf("resumed SSO accepted removed ACS: %v", err)
		}
	})
	assertW3SAMLResumedAssertionAndPassive(t, ctx, service, rt, users, baseRepo.provider.ID, resumed)
	assertW3SAMLCertSerialAndTwoStageRollover(t, ctx, service, repo, users, baseRepo.provider.ID, initialKey.ID)
}

func assertW3SAMLPendingBindingAndForceAuthn(t *testing.T, ctx context.Context, service *Service, rt *w3SAMLRuntime, users *w2Users, providerID string) SAMLRequestInput {
	t.Helper()
	prepared, err := service.PrepareSAMLSSOLoginBound(ctx, "https://soha.example", providerID, "hash-browser-1", SAMLRequestInput{Method: "POST", Encoded: "req"})
	if err != nil || prepared.ResumeToken == "" || rt.validateCalls != 1 {
		t.Fatalf("PrepareSAMLSSOLoginBound = %+v, calls=%d, err=%v", prepared, rt.validateCalls, err)
	}
	if _, err := service.ResumeSAMLSSOBound(ctx, providerID, prepared.ResumeToken, "wrong-hash"); !errors.Is(err, apperrors.ErrUnauthorized) {
		t.Fatalf("wrong browser binding error = %v, want ErrUnauthorized", err)
	}
	prepared, err = service.PrepareSAMLSSOLoginBound(ctx, "https://soha.example", providerID, "hash-browser-2", SAMLRequestInput{Method: "POST", Encoded: "req"})
	if err != nil {
		t.Fatal(err)
	}
	resumed, err := service.ResumeSAMLSSOBound(ctx, providerID, prepared.ResumeToken, "hash-browser-2")
	if err != nil || resumed.ValidatedRequest == nil || resumed.ValidatedRequest.ID != "req-1" {
		t.Fatalf("ResumeSAMLSSOBound = %+v, err=%v", resumed, err)
	}
	_, err = service.SAMLSSO(ctx, "https://soha.example", providerID, "plat-1", users.principal(), resumed)
	var forceErr *domainprovider.SAMLForceAuthnError
	if !errors.As(err, &forceErr) {
		t.Fatalf("ForceAuthn error = %v, want SAMLForceAuthnError", err)
	}
	return resumed
}

func assertW3SAMLResumedAssertionAndPassive(t *testing.T, ctx context.Context, service *Service, rt *w3SAMLRuntime, users *w2Users, providerID string, resumed SAMLRequestInput) {
	t.Helper()
	resumed.ReauthSatisfied = true
	beforeCalls := rt.validateCalls
	res, err := service.SAMLSSO(ctx, "https://soha.example", providerID, "plat-1", users.principal(), resumed)
	if err != nil || rt.validateCalls != beforeCalls {
		t.Fatalf("SAMLSSO resumed err=%v validateCalls=%d->%d", err, beforeCalls, rt.validateCalls)
	}
	if !strings.HasPrefix(rt.lastResp.NameID, "_tr_") || !strings.HasPrefix(rt.lastResp.SessionIndex, "soha-") || rt.lastResp.SessionIndex == "plat-1" {
		t.Fatalf("unexpected transient NameID/SessionIndex: %+v", rt.lastResp)
	}
	if rt.lastResp.AuthnContextClassRef != samlAuthnContextMFA || !rt.lastResp.AuthnInstant.Equal(users.authTime) {
		t.Fatalf("unexpected AuthnContext/AuthnInstant: %+v", rt.lastResp)
	}
	if len(rt.lastResp.Attributes["uid"]) != 1 || rt.lastResp.Attributes["uid"][0] != "ada.lovelace" || len(rt.lastResp.Attributes["memberOf"]) != 2 {
		t.Fatalf("SAML attributes = %#v", rt.lastResp.Attributes)
	}
	htmlStr := string(res.HTML)
	if strings.Contains(htmlStr, `name="RelayState"`) || !strings.Contains(htmlStr, `<noscript>`) || res.CSPNonce == "" {
		t.Fatalf("SAML HTML form missing hardening: %q", htmlStr)
	}
	rt.validated.IsPassive, rt.validated.ForceAuthn = true, false
	passivePrep, err := service.PrepareSAMLSSOLoginBound(ctx, "https://soha.example", providerID, "hash-p", SAMLRequestInput{Method: "POST", Encoded: "req"})
	if err != nil || passivePrep.PassiveResult == nil || rt.lastErrResp.SubStatusCode != samlStatusNoPassive {
		t.Fatalf("IsPassive prepare = %+v, lastErr=%+v, err=%v", passivePrep, rt.lastErrResp, err)
	}
}

func assertW3SAMLCertSerialAndTwoStageRollover(t *testing.T, ctx context.Context, service *Service, repo *w3SAMLLifecycleRepo, users *w2Users, providerID, initialKeyID string) {
	t.Helper()
	now := time.Now().UTC()
	k1, err := service.generateSAMLSigningKey(providerID, now)
	if err != nil {
		t.Fatal(err)
	}
	k2, err := service.generateSAMLSigningKey(providerID, now)
	if err != nil {
		t.Fatal(err)
	}
	b1, _ := pem.Decode([]byte(k1.CertificatePEM))
	b2, _ := pem.Decode([]byte(k2.CertificatePEM))
	c1, _ := x509.ParseCertificate(b1.Bytes)
	c2, _ := x509.ParseCertificate(b2.Bytes)
	if c1.SerialNumber.Cmp(c2.SerialNumber) == 0 {
		t.Fatal("two SAML certs generated at same instant must not share SerialNumber")
	}
	staged, err := service.StageSAMLProviderCertificate(ctx, users.principal(), providerID)
	if err != nil || staged.Stage != domainprovider.SAMLSigningKeyStageStaged || staged.Active {
		t.Fatalf("StageSAMLProviderCertificate = %+v, err=%v", staged, err)
	}
	listed, err := service.ListSAMLProviderCertificates(ctx, users.principal(), providerID)
	if err != nil || len(listed) != 2 {
		t.Fatalf("ListSAMLProviderCertificates = %d, err=%v", len(listed), err)
	}
	promoted, err := service.PromoteSAMLProviderCertificate(ctx, users.principal(), providerID, staged.ID, sohaapi.SAMLCertificateRotateRequest{OverlapSeconds: 3600})
	if err != nil || promoted.Active.ID != staged.ID || promoted.Retiring.ID != initialKeyID {
		t.Fatalf("PromoteSAMLProviderCertificate = %+v, err=%v", promoted, err)
	}
	for i := range repo.samlKeys {
		if repo.samlKeys[i].Active {
			repo.samlKeys[i].NotAfter = time.Now().UTC().Add(-time.Hour)
		}
	}
	rotated, err := service.RotateSAMLProviderCertificate(ctx, users.principal(), providerID, sohaapi.SAMLCertificateRotateRequest{OverlapSeconds: 600})
	if err != nil || rotated.Active.ID == staged.ID {
		t.Fatalf("rotating expired active SAML cert failed: %+v, err=%v", rotated, err)
	}
}
