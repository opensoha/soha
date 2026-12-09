package deliverygovernance

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type governanceSigningKeyReader map[string]domaindelivery.SigningKey

func (r governanceSigningKeyReader) GetSigningKeyByKeyID(_ context.Context, id string) (domaindelivery.SigningKey, error) {
	if key, ok := r[id]; ok {
		return key, nil
	}
	return domaindelivery.SigningKey{}, apperrors.ErrNotFound
}

func TestEvaluateRealBundleSignatureAndRemainingGates(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	der, err := x509.MarshalPKIXPublicKey(pub)
	require.NoError(t, err)
	key := domaindelivery.SigningKey{Enabled: true, ApplicationID: "app-1", PublicKeyPEM: string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))}
	evidence := governanceEvidence()
	bundle := &evidence.bundle
	bundle.ArtifactKind = domaindelivery.ArtifactKindAppPackage
	bundle.ManifestDigest = "sha256:" + strings.Repeat("a", 64)
	bundle.ArtifactDigest = bundle.ManifestDigest
	bundle.SignatureKeyID = "trusted"
	bundle.SignaturePayload = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, domaindelivery.CanonicalBundleSigningPayload(bundle.ApplicationID, bundle.ManifestDigest)))

	service, err := New(evidence, &auditFake{})
	require.NoError(t, err)
	keys := governanceSigningKeyReader{"trusted": key}
	service.SetSigningKeyReader(keys)
	req := governanceRequest()
	req.RequireSignedBundle = true
	decision, err := service.EvaluateReadOnly(t.Context(), req)
	require.NoError(t, err)
	require.True(t, decision.Allowed, "%v", decision.Reasons)
	require.Equal(t, domaindelivery.SignatureStatusVerified, decision.SignatureStatus)
	require.Contains(t, decision.Evidence.ValidationTaskIDs, "task-verify")

	req.RequiredTestPlanIDs = []string{"smoke"}
	req.ApprovalStatus = "pending"
	decision, err = service.EvaluateReadOnly(t.Context(), req)
	require.NoError(t, err)
	require.False(t, decision.Allowed)
	require.Contains(t, decision.Reasons, "approval is required before execution")
	require.Contains(t, strings.Join(decision.Reasons, " "), `testPlanId "smoke"`)
	req.RequireSignedBundle = false
	decision, err = service.EvaluateReadOnly(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, SignatureStatusNotRequired, decision.SignatureStatus)
}

func TestEvaluateSignatureRejectsMissingRevokedAndTamperedEvidence(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	der, err := x509.MarshalPKIXPublicKey(pub)
	require.NoError(t, err)
	for _, tc := range []struct {
		name, reason, status string
	}{
		{"no bundle ID", "releaseBundleId is required for a signed release", "unsigned"},
		{"status without signature", "bundle_signature_missing: release bundle is not cryptographically signed", "unsigned"},
		{"deleted key", "bundle_signature_untrusted_key: signing key is missing, disabled, or out of application scope", "invalid"},
		{"disabled key", "bundle_signature_untrusted_key: signing key is missing, disabled, or out of application scope", "invalid"},
		{"foreign key", "bundle_signature_untrusted_key: signing key is missing, disabled, or out of application scope", "invalid"},
		{"changed digest", "bundle_signature_invalid: cryptographic signature verification failed", "invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			evidence, req := governanceEvidence(), governanceRequest()
			bundle := &evidence.bundle
			req.RequireSignedBundle = true
			bundle.SignatureStatus, bundle.SignatureKeyID = domaindelivery.SignatureStatusVerified, "trusted"
			bundle.SignaturePayload = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, domaindelivery.CanonicalBundleSigningPayload(bundle.ApplicationID, bundle.ArtifactDigest)))
			key := domaindelivery.SigningKey{Enabled: true, PublicKeyPEM: string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))}
			switch tc.name {
			case "no bundle ID":
				req.ReleaseBundleID = ""
			case "status without signature":
				bundle.SignaturePayload = ""
			case "deleted key":
				bundle.SignatureKeyID = "revoked"
			case "disabled key":
				key.Enabled = false
			case "foreign key":
				key.ApplicationID = "other-app"
			case "changed digest":
				bundle.ArtifactDigest += "changed"
			}
			service, err := New(evidence, &auditFake{})
			require.NoError(t, err)
			service.SetSigningKeyReader(governanceSigningKeyReader{"trusted": key})
			decision, err := service.EvaluateReadOnly(t.Context(), req)
			require.NoError(t, err)
			require.False(t, decision.Allowed)
			require.Contains(t, decision.Reasons, tc.reason)
			require.Equal(t, tc.status, decision.SignatureStatus)
		})
	}
}
