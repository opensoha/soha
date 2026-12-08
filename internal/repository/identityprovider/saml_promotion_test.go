package identityprovider

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func TestPromoteStagedSAMLSigningKeyRejectsInvalidCertificatesBeforeRetirement(t *testing.T) {
	now := time.Now().UTC()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name                string
		notBefore, notAfter time.Time
		malformed           bool
		valid               bool
	}{
		{name: "not yet valid", notBefore: now.Add(time.Hour), notAfter: now.Add(2 * time.Hour)},
		{name: "expired", notBefore: now.Add(-time.Hour), notAfter: now.Add(-time.Minute)},
		{name: "invalid DER", malformed: true},
		{name: "valid", notBefore: now.Add(-time.Minute), notAfter: now.Add(time.Hour), valid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: tc.notBefore, NotAfter: tc.notAfter}
			der := []byte("invalid DER")
			if !tc.malformed {
				var err error
				der, err = x509.CreateCertificate(rand.Reader, template, template, public, private)
				if err != nil {
					t.Fatal(err)
				}
			}
			cert := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
			row := func(id, stage string, active bool) *sqlmock.Rows {
				return sqlmock.NewRows([]string{"id", "provider_id", "encrypted_private_key", "certificate_pem",
					"fingerprint_sha256", "active", "stage", "not_before", "not_after", "retire_after", "created_at"}).
					AddRow(id, "provider", "key", cert, "fingerprint", active, stage, now.Add(-time.Hour), now.Add(time.Hour), nil, now)
			}
			repo, mock := newOutpostSQLRepository(t)
			mock.ExpectBegin()
			mock.ExpectQuery(`FROM identity_saml_signing_keys WHERE id = .*FOR UPDATE`).WithArgs("staged").
				WillReturnRows(row("staged", domainprovider.SAMLSigningKeyStageStaged, false))
			mock.ExpectQuery(`FROM identity_saml_signing_keys WHERE provider_id = .* AND active = TRUE .*FOR UPDATE`).
				WithArgs("provider").WillReturnRows(row("old", domainprovider.SAMLSigningKeyStageActive, true))
			if tc.valid {
				mock.ExpectExec(`UPDATE identity_saml_signing_keys SET active = FALSE`).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectExec(`UPDATE identity_saml_signing_keys SET active = TRUE`).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
			} else {
				mock.ExpectRollback()
			}
			retiring, promoted, err := repo.PromoteStagedSAMLSigningKey(context.Background(), "provider", "staged", now.Add(time.Hour))
			if tc.valid {
				if err != nil || retiring.Active || retiring.ID != "old" || !promoted.Active || promoted.ID != "staged" {
					t.Fatalf("valid promotion: retiring=%q, promoted=%q, err=%v", retiring.ID, promoted.ID, err)
				}
			} else if !errors.Is(err, apperrors.ErrInvalidArgument) || retiring.ID != "" || promoted.ID != "" {
				t.Fatalf("invalid promotion: retiring=%q, promoted=%q, err=%v", retiring.ID, promoted.ID, err)
			}
		})
	}
}
