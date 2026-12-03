package networkaccess_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	access "github.com/opensoha/soha/internal/application/access"
	app "github.com/opensoha/soha/internal/application/networkaccess"
	identity "github.com/opensoha/soha/internal/domain/identity"
	domain "github.com/opensoha/soha/internal/domain/networkaccess"
	runtime "github.com/opensoha/soha/internal/domain/networkruntime"
	dbstore "github.com/opensoha/soha/internal/infrastructure/db"
	"github.com/opensoha/soha/internal/networkidentity"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/keyring"
	repository "github.com/opensoha/soha/internal/repository/networkaccess"
	runtimeRepository "github.com/opensoha/soha/internal/repository/networkruntime"
	"github.com/stretchr/testify/require"
)

func TestManagedEndpointCredentialsWithPostgres(t *testing.T) {
	scenario := newManagedEndpointCredentialScenario(t)
	scenario.authorizationAndExchange(t)
	scenario.renewalLifetime(t)
	scenario.confirmationAndRevocation(t)
}

type managedEndpointCredentialScenario struct {
	ctx        context.Context
	store      *dbstore.Store
	runtimes   *runtimeRepository.Repository
	svc        *app.EndpointOnboardingService
	user       identity.Principal
	session    identity.AccessContext
	input      domain.EndpointOnboardingInput
	firstPair  app.EndpointCSRPair
	request    domain.EndpointOnboardingRequest
	control    networkidentity.Identity
	ingest     networkidentity.Identity
	credential runtime.Credential
	enrollment runtime.EnrollmentConsumption
	snapshot   runtime.PolicySnapshot
	now        time.Time
	signer     app.EndpointCertificateSigner
	renewKey   string
	nextPair   app.EndpointCSRPair
	next       app.EndpointCertificateBundle
}

func newManagedEndpointCredentialScenario(t *testing.T) *managedEndpointCredentialScenario {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	t.Cleanup(cancel)
	store := endpointOnboardingDatabase(ctx, t)
	repo := repository.New(store.DB())
	runtimes := runtimeRepository.New(store.DB(), app.VPNGovernancePolicy{})
	now := time.Now().UTC().Truncate(time.Second)
	signer := onboardingTestSigner(t, now, now.Add(time.Hour))

	// Backdate only the initial cert so the real database clock can test both
	// sides of the renewal boundary without sleeping through a cert lifetime.
	issue := func(ctx context.Context, runtimeID string, generation int, pair app.EndpointCSRPair, now time.Time) (app.EndpointCredentialGeneration, error) {
		return signer.Sign(ctx, runtimeID, generation, pair, now.Add(-121*time.Second))
	}
	svc, _ := credentialOnboardingService(ctx, t, store, repo, issue, 1)
	user := identity.Principal{UserID: seedOnboardingAccount(ctx, t, store)}
	session := seedOnboardingSession(ctx, t, store, user.UserID)
	input := seedOnboardingDevice(ctx, t, store, user.UserID)
	firstPair := onboardingTestCSRPair(t)
	input.ControlKeyFingerprint, input.IngestKeyFingerprint = firstPair.ControlFingerprint, firstPair.IngestFingerprint
	request := requestOnboarding(ctx, t, svc, user, session, input, domain.OnboardingApproved)
	return &managedEndpointCredentialScenario{
		ctx: ctx, store: store, runtimes: runtimes, svc: svc, user: user, session: session, input: input,
		firstPair: firstPair, request: request, now: now, signer: signer,
	}
}

func (s *managedEndpointCredentialScenario) authorizationAndExchange(t *testing.T) {
	t.Helper()
	differentSession := seedOnboardingSession(s.ctx, t, s.store, s.user.UserID)
	_, err := s.svc.AuthorizeCertificate(s.ctx, s.user, differentSession, s.input.ServerOrigin, s.request.ID)
	require.ErrorIs(t, err, apperrors.ErrUnauthorized)
	token, err := s.svc.AuthorizeCertificate(s.ctx, s.user, s.session, s.input.ServerOrigin, s.request.ID)
	require.NoError(t, err)
	_, err = s.svc.ExchangeCertificate(s.ctx, s.request.ID, s.input.ServerOrigin, token.Authorization, s.input.Challenge, s.firstPair.IngestCSR, s.firstPair.ControlCSR)
	require.ErrorIs(t, err, apperrors.ErrUnauthorized)
	pair, err := s.svc.ExchangeCertificate(s.ctx, s.request.ID, s.input.ServerOrigin, token.Authorization, s.input.Challenge, s.firstPair.ControlCSR, s.firstPair.IngestCSR)
	require.NoError(t, err)
	replayed, err := s.svc.ExchangeCertificate(s.ctx, s.request.ID, s.input.ServerOrigin, token.Authorization, s.input.Challenge, s.firstPair.ControlCSR, s.firstPair.IngestCSR)
	require.NoError(t, err)
	require.Equal(t, pair, replayed)

	s.control = onboardingCertIdentity(t, pair.Control.CertificatePEM, networkidentity.ScopeNetworkControl)
	s.ingest = onboardingCertIdentity(t, pair.Ingest.CertificatePEM, networkidentity.ScopeIngest)
	s.checkIngest(t, s.ingest, false)
	enrollment := managedEnrollmentProof(pair, s.input.DeviceID, s.control, s.now)
	enrollment.ManagedEndpoint = false
	s.snapshot = runtime.PolicySnapshot{PolicyVersion: 1, ContentHash: fmt.Sprintf("sha256:%x", sha256.Sum256(nil))}
	_, _, err = s.runtimes.ConsumeEnrollment(s.ctx, enrollment, s.snapshot, s.now.Add(time.Minute))
	require.ErrorIs(t, err, apperrors.ErrUnauthorized)
	enrollment.ManagedEndpoint = true
	credential, _, err := s.runtimes.ConsumeEnrollment(s.ctx, enrollment, s.snapshot, s.now.Add(time.Minute))
	require.NoError(t, err)
	s.credential = credential
	s.enrollment = enrollment
	resumed, _, err := s.runtimes.ConsumeEnrollment(s.ctx, enrollment, s.snapshot, s.now.Add(time.Minute))
	require.NoError(t, err)
	require.Equal(t, credential.ID, resumed.ID)
	s.checkIngest(t, s.ingest, true)
	current, err := s.svc.OwnRequest(s.ctx, s.user, s.session, s.request.ID)
	require.NoError(t, err)
	require.Equal(t, domain.OnboardingEnrolled, current.Status)
}

func (s *managedEndpointCredentialScenario) renewalLifetime(t *testing.T) {
	t.Helper()
	s.nextPair = onboardingTestCSRPair(t)
	s.renewKey = uuid.NewString()
	for _, expiry := range []time.Time{s.credential.ExpiresAt, s.credential.ExpiresAt.Add(-time.Second)} {
		limited := onboardingTestSigner(t, s.now, expiry)
		_, err := s.runtimes.RenewManagedEndpoint(s.ctx, s.request.RuntimeID, s.control.CertificateFingerprint, s.renewKey, s.nextPair, s.now, limited.Sign)
		require.ErrorIs(t, err, apperrors.ErrServiceUnavailable)
		var business *apperrors.BusinessError
		require.ErrorAs(t, err, &business)
		require.Equal(t, "endpoint_credential_renewal_lifetime_not_extended", business.Code())
		var generations int
		require.NoError(t, s.store.DB().Raw(`SELECT count(*) FROM network_endpoint_credential_generations WHERE runtime_id = ?`, s.request.RuntimeID).Row().Scan(&generations))
		require.Equal(t, 1, generations)
		active, err := s.runtimes.ActiveCredential(s.ctx, s.control.CertificateFingerprint, s.now)
		require.NoError(t, err)
		require.True(t, active.ExpiresAt.Equal(s.credential.ExpiresAt))
	}
	next, err := s.runtimes.RenewManagedEndpoint(s.ctx, s.request.RuntimeID, s.control.CertificateFingerprint, s.renewKey, s.nextPair, s.now, s.signer.Sign)
	require.NoError(t, err)
	s.next = next
	resumed, _, err := s.runtimes.ConsumeEnrollment(s.ctx, s.enrollment, s.snapshot, s.now.Add(time.Minute))
	require.NoError(t, err)
	require.Equal(t, s.credential.ID, resumed.ID)
	require.True(t, s.credential.ExpiresAt.Equal(resumed.ExpiresAt))
	renewReplay, err := s.runtimes.RenewManagedEndpoint(s.ctx, s.request.RuntimeID, s.control.CertificateFingerprint, s.renewKey, s.nextPair, s.now, s.signer.Sign)
	require.NoError(t, err)
	require.Equal(t, next, renewReplay)
}

func (s *managedEndpointCredentialScenario) confirmationAndRevocation(t *testing.T) {
	t.Helper()
	newControl := onboardingCertIdentity(t, s.next.Control.CertificatePEM, networkidentity.ScopeNetworkControl)
	newIngest := onboardingCertIdentity(t, s.next.Ingest.CertificatePEM, networkidentity.ScopeIngest)
	require.ErrorIs(t, s.runtimes.ConfirmManagedEndpoint(s.ctx, s.request.RuntimeID, s.control.CertificateFingerprint), apperrors.ErrUnauthorized)
	require.NoError(t, s.runtimes.ConfirmManagedEndpoint(s.ctx, s.request.RuntimeID, newControl.CertificateFingerprint))
	s.checkIngest(t, s.ingest, true)
	var confirmed bool
	require.NoError(t, s.store.DB().Raw(`SELECT public.soha_endpoint_ingest_confirm(?, ?)`, s.request.RuntimeID, newIngest.CertificateFingerprint).Row().Scan(&confirmed))
	require.True(t, confirmed)
	s.checkIngest(t, s.ingest, false)
	s.checkIngest(t, newIngest, true)
	_, err := s.runtimes.ActiveCredential(s.ctx, s.control.CertificateFingerprint, s.now)
	require.ErrorIs(t, err, apperrors.ErrUnauthorized)
	_, _, err = s.runtimes.ConsumeEnrollment(s.ctx, s.enrollment, s.snapshot, s.now.Add(time.Minute))
	require.ErrorIs(t, err, apperrors.ErrUnauthorized)
	rotated, err := s.runtimes.ActiveCredential(s.ctx, newControl.CertificateFingerprint, s.now)
	require.NoError(t, err)
	require.Equal(t, s.credential.ID, rotated.ID)

	_, err = s.svc.Change(s.ctx, s.user, s.session, s.request.ID, "remove")
	require.NoError(t, err)
	s.checkIngest(t, newIngest, false)
	_, err = s.runtimes.ActiveCredential(s.ctx, newControl.CertificateFingerprint, s.now)
	require.ErrorIs(t, err, apperrors.ErrUnauthorized)
	s.input.IdempotencyKey = uuid.NewString()
	newRequest := requestOnboarding(s.ctx, t, s.svc, s.user, s.session, s.input, domain.OnboardingApproved)
	require.NotEqual(t, s.request.RuntimeID, newRequest.RuntimeID)
}

func (s *managedEndpointCredentialScenario) checkIngest(t *testing.T, current networkidentity.Identity, want bool) {
	t.Helper()
	var accepted bool
	require.NoError(t, s.store.DB().Raw(`SELECT public.soha_endpoint_ingest_check(?, ?)`, current.ID, current.CertificateFingerprint).Row().Scan(&accepted))
	require.Equal(t, want, accepted)
}

func TestManagedEndpointEnrollmentReadbackWithPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	store := endpointOnboardingDatabase(ctx, t)
	repo := repository.New(store.DB())
	runtimes := runtimeRepository.New(store.DB(), app.VPNGovernancePolicy{})
	now := time.Now().UTC().Truncate(time.Second)
	signer := onboardingTestSigner(t, now, now.Add(time.Hour))
	signer.TTL = 15 * time.Minute
	svc, admin := credentialOnboardingService(ctx, t, store, repo, signer.Sign, 2)
	user := identity.Principal{UserID: seedOnboardingAccount(ctx, t, store)}
	session := seedOnboardingSession(ctx, t, store, user.UserID)
	issue := func() (string, runtime.EnrollmentConsumption, time.Time) {
		t.Helper()
		input := seedOnboardingDevice(ctx, t, store, user.UserID)
		keys := onboardingTestCSRPair(t)
		input.ControlKeyFingerprint, input.IngestKeyFingerprint = keys.ControlFingerprint, keys.IngestFingerprint
		item := requestOnboarding(ctx, t, svc, user, session, input, domain.OnboardingApproved)
		token, err := svc.AuthorizeCertificate(ctx, user, session, input.ServerOrigin, item.ID)
		require.NoError(t, err)
		bundle, err := svc.ExchangeCertificate(ctx, item.ID, input.ServerOrigin, token.Authorization, input.Challenge, keys.ControlCSR, keys.IngestCSR)
		require.NoError(t, err)
		control := onboardingCertIdentity(t, bundle.Control.CertificatePEM, networkidentity.ScopeNetworkControl)
		return item.ID, managedEnrollmentProof(bundle, input.DeviceID, control, time.Now().UTC().Truncate(time.Microsecond)), token.ExpiresAt
	}
	requestID, committed, deadline := issue()
	_, pending, pendingDeadline := issue()
	snapshot := runtime.PolicySnapshot{PolicyVersion: 1, ContentHash: fmt.Sprintf("sha256:%x", sha256.Sum256(nil))}
	enroll := func(proof runtime.EnrollmentConsumption) (runtime.Credential, runtime.Configuration, error) {
		return runtimes.ConsumeEnrollment(ctx, proof, snapshot, proof.ConsumedAt.Add(time.Minute))
	}
	receipt, _, err := enroll(committed)
	require.NoError(t, err)
	assertReadback := func(t *testing.T, at time.Time) {
		t.Helper()
		proof := committed
		proof.ConsumedAt = at
		got, configuration, err := enroll(proof)
		require.NoError(t, err)
		require.Equal(t, receipt.ID, got.ID)
		require.True(t, receipt.ExpiresAt.Equal(got.ExpiresAt))
		require.Zero(t, configuration.ConfigurationVersion)
	}
	t.Run("after_deadline", func(t *testing.T) {
		late := pending
		late.ConsumedAt = pendingDeadline.Add(time.Second)
		_, _, err := enroll(late)
		require.ErrorIs(t, err, apperrors.ErrUnauthorized)
		assertReadback(t, deadline.Add(time.Second))
	})
	t.Run("after_policy_change", func(t *testing.T) {
		policy, err := svc.Policy(ctx, admin)
		require.NoError(t, err)
		disabled := policy
		disabled.Mode = domain.OnboardingDisabled
		_, err = svc.PutPolicy(ctx, admin, disabled)
		require.NoError(t, err)
		t.Cleanup(func() {
			_, err := svc.PutPolicy(ctx, admin, policy)
			require.NoError(t, err)
		})
		_, _, err = enroll(pending)
		require.ErrorIs(t, err, apperrors.ErrAccessDenied)
		assertReadback(t, committed.ConsumedAt)
	})
	t.Run("after_session_expiry", func(t *testing.T) {
		require.NoError(t, store.Exec(ctx, `UPDATE sessions SET expires_at = expires_at - interval '2 hours' WHERE id = $1`, session.SessionID))
		_, _, err := enroll(pending)
		require.ErrorIs(t, err, apperrors.ErrAccessDenied)
		assertReadback(t, deadline.Add(time.Second))
	})
	t.Run("proof_mismatch", func(t *testing.T) {
		for _, change := range []func(*runtime.EnrollmentConsumption){
			func(p *runtime.EnrollmentConsumption) { p.EnrollmentID = uuid.NewString() },
			func(p *runtime.EnrollmentConsumption) { p.ChallengeID = uuid.NewString() },
			func(p *runtime.EnrollmentConsumption) { p.DeviceID = pending.DeviceID },
			func(p *runtime.EnrollmentConsumption) { p.TokenHash = pending.TokenHash },
			func(p *runtime.EnrollmentConsumption) { p.CertificateFingerprint = pending.CertificateFingerprint },
			func(p *runtime.EnrollmentConsumption) { p.WireGuardPublicKey = "different-public-key" },
		} {
			proof := committed
			proof.ConsumedAt = deadline.Add(time.Second)
			change(&proof)
			_, _, err := enroll(proof)
			require.ErrorIs(t, err, apperrors.ErrUnauthorized)
		}
	})

	assertEnrollmentReadbackState(t, store, committed, pending)

	t.Run("expired_or_revoked_generation", func(t *testing.T) {
		proof := committed
		proof.ConsumedAt = committed.ExpiresAt
		_, _, err := enroll(proof)
		require.ErrorIs(t, err, apperrors.ErrUnauthorized)
		_, err = svc.Change(ctx, admin, identity.AccessContext{}, requestID, "revoke")
		require.NoError(t, err)
		proof.ConsumedAt = deadline.Add(time.Second)
		_, _, err = enroll(proof)
		require.ErrorIs(t, err, apperrors.ErrUnauthorized)
	})
}

func assertEnrollmentReadbackState(t *testing.T, store *dbstore.Store, committed, pending runtime.EnrollmentConsumption) {
	t.Helper()
	var credentials, pendingCredentials int
	var consumedAt time.Time
	require.NoError(t, store.DB().Raw(`SELECT consumed_at,
		(SELECT count(*) FROM network_runtime_credentials WHERE runtime_id = ?),
		(SELECT count(*) FROM network_runtime_credentials WHERE runtime_id = ?)
		FROM network_runtime_enrollments WHERE id = ? AND status = 'consumed'`,
		committed.RuntimeID, pending.RuntimeID, committed.EnrollmentID).Row().Scan(&consumedAt, &credentials, &pendingCredentials))
	require.True(t, committed.ConsumedAt.Equal(consumedAt))
	require.Equal(t, 1, credentials)
	require.Zero(t, pendingCredentials)
}

func credentialOnboardingService(ctx context.Context, t *testing.T, store *dbstore.Store, repo *repository.Repository, issue app.EndpointCertificateIssue, deviceLimit int) (*app.EndpointOnboardingService, identity.Principal) {
	t.Helper()
	key, err := keyring.NewKey("onboarding-test", "isolated-test-key", time.Now(), nil)
	require.NoError(t, err)
	keys, err := keyring.New(key, nil)
	require.NoError(t, err)
	base, err := app.New(repo, access.NewPermissionResolver(onboardingRoles{}), onboardingScope{}, onboardingAudit{}, onboardingOperations{}, keys)
	require.NoError(t, err)
	svc, err := app.NewEndpointOnboardingService(base, repo)
	require.NoError(t, err)
	require.NoError(t, svc.EnableProvisioning(repo, issue))
	admin := identity.Principal{UserID: seedOnboardingAccount(ctx, t, store), Roles: []string{"endpoint-operator"}}
	baselinePolicy, err := svc.Policy(ctx, admin)
	require.NoError(t, err)
	t.Cleanup(func() {
		cleanupCtx, release := context.WithTimeout(context.Background(), 5*time.Second)
		defer release()
		_, err := svc.PutPolicy(cleanupCtx, admin, baselinePolicy)
		require.NoError(t, err)
	})
	_, err = svc.PutPolicy(ctx, admin, domain.EndpointOnboardingPolicy{Mode: domain.OnboardingAutomatic, MaxDevicesPerUser: deviceLimit, AutoApproveTeamIDs: []string{}})
	require.NoError(t, err)
	return svc, admin
}

func managedEnrollmentProof(pair app.EndpointCertificateBundle, deviceID string, control networkidentity.Identity, now time.Time) runtime.EnrollmentConsumption {
	return runtime.EnrollmentConsumption{
		ManagedEndpoint: true, EnrollmentID: pair.EnrollmentID, ChallengeID: pair.ChallengeID,
		TokenHash: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(pair.EnrollmentToken))),
		RuntimeID: pair.RuntimeID, RuntimeKind: "endpoint", DeviceID: deviceID,
		CertificateFingerprint: control.CertificateFingerprint, PublicKeyFingerprint: control.PublicKeyFingerprint,
		CertificateSerial: control.Certificate.SerialNumber.Text(16), CertificateAuthorityKeyID: fmt.Sprintf("%x", control.Certificate.AuthorityKeyId),
		Capabilities: []string{"wireguard-v1"}, NotBefore: control.Certificate.NotBefore, ExpiresAt: control.Certificate.NotAfter, ConsumedAt: now,
	}
}

func onboardingTestSigner(t *testing.T, now, caExpiry time.Time) app.EndpointCertificateSigner {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	ca := &x509.Certificate{SerialNumber: big.NewInt(42), Subject: pkix.Name{CommonName: "onboarding-test"},
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign, SubjectKeyId: []byte("explicit-onboarding-ca"),
		NotBefore: now.Add(-time.Hour), NotAfter: caExpiry}
	rawCA, err := x509.CreateCertificate(rand.Reader, ca, ca, key.Public(), key)
	require.NoError(t, err)
	rawKey, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: rawCA})
	dir := t.TempDir()
	caPath, keyPath := filepath.Join(dir, "ca.pem"), filepath.Join(dir, "ca-key.pem")
	require.NoError(t, os.WriteFile(caPath, caPEM, 0o600))
	require.NoError(t, os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: rawKey}), 0o600))
	issuer, err := networkidentity.LoadEndpointIssuer(caPath, keyPath)
	require.NoError(t, err)
	return app.EndpointCertificateSigner{Issuer: issuer, TTL: 3 * time.Minute,
		Control: app.EndpointTLSCredentials{URL: "https://control.example.test", ServerName: "control.example.test", CAPEM: string(caPEM)},
		Ingest:  app.EndpointTLSCredentials{URL: "https://ingest.example.test", ServerName: "ingest.example.test", CAPEM: string(caPEM)}}
}

func onboardingTestCSRPair(t *testing.T) app.EndpointCSRPair {
	t.Helper()
	csr := func() string {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		require.NoError(t, err)
		raw, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, key)
		require.NoError(t, err)
		return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: raw}))
	}
	pair, err := app.ParseEndpointCSRPair(csr(), csr())
	require.NoError(t, err)
	return pair
}

func onboardingCertIdentity(t *testing.T, encoded, scope string) networkidentity.Identity {
	t.Helper()
	block, _ := pem.Decode([]byte(encoded))
	require.NotNil(t, block)
	certificate, err := x509.ParseCertificate(block.Bytes)
	require.NoError(t, err)
	actual, err := networkidentity.ParseCertificate(certificate, scope)
	require.NoError(t, err)
	return actual
}
