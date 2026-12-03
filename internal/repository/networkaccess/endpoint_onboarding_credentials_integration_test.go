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
	"errors"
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
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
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
	differentSession := seedOnboardingSession(ctx, t, store, user.UserID)
	input := seedOnboardingDevice(ctx, t, store, user.UserID)
	firstPair := onboardingTestCSRPair(t)
	input.ControlKeyFingerprint, input.IngestKeyFingerprint = firstPair.ControlFingerprint, firstPair.IngestFingerprint
	request := requestOnboarding(ctx, t, svc, user, session, input, domain.OnboardingApproved)
	_, err := svc.AuthorizeCertificate(ctx, user, differentSession, input.ServerOrigin, request.ID)
	require.ErrorIs(t, err, apperrors.ErrUnauthorized)
	token, err := svc.AuthorizeCertificate(ctx, user, session, input.ServerOrigin, request.ID)
	require.NoError(t, err)
	_, err = svc.ExchangeCertificate(ctx, request.ID, input.ServerOrigin, token.Authorization, input.Challenge, firstPair.IngestCSR, firstPair.ControlCSR)
	require.ErrorIs(t, err, apperrors.ErrUnauthorized)
	pair, err := svc.ExchangeCertificate(ctx, request.ID, input.ServerOrigin, token.Authorization, input.Challenge, firstPair.ControlCSR, firstPair.IngestCSR)
	require.NoError(t, err)
	replayed, err := svc.ExchangeCertificate(ctx, request.ID, input.ServerOrigin, token.Authorization, input.Challenge, firstPair.ControlCSR, firstPair.IngestCSR)
	require.NoError(t, err)
	require.Equal(t, pair, replayed)

	control := onboardingCertIdentity(t, pair.Control.CertificatePEM, networkidentity.ScopeNetworkControl)
	ingest := onboardingCertIdentity(t, pair.Ingest.CertificatePEM, networkidentity.ScopeIngest)
	checkIngest := func(current networkidentity.Identity, want bool) {
		t.Helper()
		var accepted bool
		require.NoError(t, store.DB().Raw(`SELECT public.soha_endpoint_ingest_check(?, ?)`, current.ID, current.CertificateFingerprint).Row().Scan(&accepted))
		require.Equal(t, want, accepted)
	}
	checkIngest(ingest, false)
	enrollment := managedEnrollmentProof(pair, input.DeviceID, control, now)
	enrollment.ManagedEndpoint = false
	snapshot := runtime.PolicySnapshot{PolicyVersion: 1, ContentHash: fmt.Sprintf("sha256:%x", sha256.Sum256(nil))}
	_, _, err = runtimes.ConsumeEnrollment(ctx, enrollment, snapshot, now.Add(time.Minute))
	require.ErrorIs(t, err, apperrors.ErrUnauthorized)
	enrollment.ManagedEndpoint = true
	credential, _, err := runtimes.ConsumeEnrollment(ctx, enrollment, snapshot, now.Add(time.Minute))
	require.NoError(t, err)
	resumed, _, err := runtimes.ConsumeEnrollment(ctx, enrollment, snapshot, now.Add(time.Minute))
	require.NoError(t, err)
	require.Equal(t, credential.ID, resumed.ID)
	checkIngest(ingest, true)
	current, err := svc.OwnRequest(ctx, user, session, request.ID)
	require.NoError(t, err)
	require.Equal(t, domain.OnboardingEnrolled, current.Status)

	nextPair := onboardingTestCSRPair(t)
	renewKey := uuid.NewString()
	for _, expiry := range []time.Time{credential.ExpiresAt, credential.ExpiresAt.Add(-time.Second)} {
		limited := onboardingTestSigner(t, now, expiry)
		_, err := runtimes.RenewManagedEndpoint(ctx, request.RuntimeID, control.CertificateFingerprint, renewKey, nextPair, now, limited.Sign)
		require.ErrorIs(t, err, apperrors.ErrServiceUnavailable)
		var business *apperrors.BusinessError
		require.True(t, errors.As(err, &business))
		require.Equal(t, "endpoint_credential_renewal_lifetime_not_extended", business.Code())
		var generations int
		require.NoError(t, store.DB().Raw(`SELECT count(*) FROM network_endpoint_credential_generations WHERE runtime_id = ?`, request.RuntimeID).Row().Scan(&generations))
		require.Equal(t, 1, generations)
		active, err := runtimes.ActiveCredential(ctx, control.CertificateFingerprint, now)
		require.NoError(t, err)
		require.True(t, active.ExpiresAt.Equal(credential.ExpiresAt))
	}
	next, err := runtimes.RenewManagedEndpoint(ctx, request.RuntimeID, control.CertificateFingerprint, renewKey, nextPair, now, signer.Sign)
	require.NoError(t, err)
	resumed, _, err = runtimes.ConsumeEnrollment(ctx, enrollment, snapshot, now.Add(time.Minute))
	require.NoError(t, err)
	require.Equal(t, credential.ID, resumed.ID)
	require.True(t, credential.ExpiresAt.Equal(resumed.ExpiresAt))
	renewReplay, err := runtimes.RenewManagedEndpoint(ctx, request.RuntimeID, control.CertificateFingerprint, renewKey, nextPair, now, signer.Sign)
	require.NoError(t, err)
	require.Equal(t, next, renewReplay)
	newControl := onboardingCertIdentity(t, next.Control.CertificatePEM, networkidentity.ScopeNetworkControl)
	newIngest := onboardingCertIdentity(t, next.Ingest.CertificatePEM, networkidentity.ScopeIngest)
	require.ErrorIs(t, runtimes.ConfirmManagedEndpoint(ctx, request.RuntimeID, control.CertificateFingerprint), apperrors.ErrUnauthorized)
	require.NoError(t, runtimes.ConfirmManagedEndpoint(ctx, request.RuntimeID, newControl.CertificateFingerprint))
	checkIngest(ingest, true)
	var confirmed bool
	require.NoError(t, store.DB().Raw(`SELECT public.soha_endpoint_ingest_confirm(?, ?)`, request.RuntimeID, newIngest.CertificateFingerprint).Row().Scan(&confirmed))
	require.True(t, confirmed)
	checkIngest(ingest, false)
	checkIngest(newIngest, true)
	_, err = runtimes.ActiveCredential(ctx, control.CertificateFingerprint, now)
	require.ErrorIs(t, err, apperrors.ErrUnauthorized)
	_, _, err = runtimes.ConsumeEnrollment(ctx, enrollment, snapshot, now.Add(time.Minute))
	require.ErrorIs(t, err, apperrors.ErrUnauthorized)
	rotated, err := runtimes.ActiveCredential(ctx, newControl.CertificateFingerprint, now)
	require.NoError(t, err)
	require.Equal(t, credential.ID, rotated.ID)

	_, err = svc.Change(ctx, user, session, request.ID, "remove")
	require.NoError(t, err)
	checkIngest(newIngest, false)
	_, err = runtimes.ActiveCredential(ctx, newControl.CertificateFingerprint, now)
	require.ErrorIs(t, err, apperrors.ErrUnauthorized)
	input.IdempotencyKey = uuid.NewString()
	newRequest := requestOnboarding(ctx, t, svc, user, session, input, domain.OnboardingApproved)
	require.NotEqual(t, request.RuntimeID, newRequest.RuntimeID)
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
