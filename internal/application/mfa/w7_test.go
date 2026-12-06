package mfa

import (
	"context"
	"errors"
	"testing"
	"time"

	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainmfa "github.com/opensoha/soha/internal/domain/identitymfa"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/keyring"
	"github.com/opensoha/soha/internal/platform/secretcrypto"
	"golang.org/x/crypto/bcrypt"
)

func TestW7StepUpTOTPAndRecoveryCode(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	key, err := keyring.NewKey("mfa-v1", "w7-mfa-step-up-secret-key-32bytes", now, nil)
	if err != nil {
		t.Fatal(err)
	}
	ring, err := keyring.New(key, nil)
	if err != nil {
		t.Fatal(err)
	}
	repo := newMemoryRepository()
	// #nosec G101 -- RFC 6238 sample Base32 seed used strictly for unit testing.
	totpSeed := "JBSWY3DPEHPK3PXP"
	encSecret, err := secretcrypto.EncryptStringWithKeyring(ring, totpSeed)
	if err != nil {
		t.Fatal(err)
	}
	repo.credentials = append(repo.credentials, domainmfa.Credential{
		ID:               "cred-totp-1",
		UserID:           "usr-1",
		Type:             domainmfa.CredentialTypeTOTP,
		DisplayName:      "Authenticator",
		SecretCiphertext: encSecret,
		CreatedAt:        now.Add(-time.Hour),
	})
	recoveryHash, err := bcrypt.GenerateFromPassword([]byte(normalizeRecoveryCode("ABCD1234-EFGH5678")), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	repo.recoveryCodes = append(repo.recoveryCodes, domainmfa.RecoveryCode{
		ID:        "rec-1",
		UserID:    "usr-1",
		CodeHash:  string(recoveryHash),
		CreatedAt: now.Add(-time.Hour),
	})

	svc, err := New(repo, userStoreStub{}, webAuthnStub{}, ring, nil)
	if err != nil {
		t.Fatal(err)
	}
	svc.now = func() time.Time { return now }
	principal := domainidentity.Principal{UserID: "usr-1", UserName: "alice"}

	// Invalid TOTP code fails closed with ErrUnauthorized and does NOT mark step-up.
	if _, err := svc.StepUp(ctx, principal, "sess-1", StepUpRequest{Method: "totp", Code: "000000"}); !errors.Is(err, apperrors.ErrUnauthorized) {
		t.Fatalf("invalid TOTP StepUp err = %v, want ErrUnauthorized", err)
	}
	if ok, _ := repo.HasRecentStepUp(ctx, "sess-1", "usr-1", now.Add(-time.Minute)); ok {
		t.Fatal("failed TOTP step-up must not mark session step-up")
	}

	// Valid TOTP code marks session step-up with method "totp".
	validCode, err := totpCode(totpSeed, now.Unix()/totpPeriod)
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.StepUp(ctx, principal, "sess-1", StepUpRequest{Method: "totp", Code: validCode})
	if err != nil || !res.Verified {
		t.Fatalf("valid TOTP StepUp = (%#v, %v)", res, err)
	}
	if ok, _ := repo.HasRecentStepUp(ctx, "sess-1", "usr-1", now.Add(-time.Minute)); !ok {
		t.Fatal("expected session sess-1 to have recent step-up after TOTP StepUp")
	}

	// Recovery code step-up consumes recovery code and marks step-up on sess-2.
	repo.recentStepUp = false
	recRes, err := svc.StepUp(ctx, principal, "sess-2", StepUpRequest{Method: "recovery_code", Code: "ABCD1234-EFGH5678"})
	if err != nil || !recRes.Verified {
		t.Fatalf("recovery_code StepUp = (%#v, %v)", recRes, err)
	}
	if ok, _ := repo.HasRecentStepUp(ctx, "sess-2", "usr-1", now.Add(-time.Minute)); !ok {
		t.Fatal("expected session sess-2 to have recent step-up after recovery_code StepUp")
	}

	// Unsupported method rejected.
	if _, err := svc.StepUp(ctx, principal, "sess-1", StepUpRequest{Method: "sms", Code: "123456"}); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("unsupported method err = %v, want ErrInvalidArgument", err)
	}
}
