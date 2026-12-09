package delivery

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"strings"
	"testing"
)

func TestComputeManifestDigestOrderIndependent(t *testing.T) {
	a := BundlePackageFile{Path: "dist/app-android-arm64.apk", Platform: "android", Arch: "arm64", AppVersion: "1.2.0", SHA256: strings.Repeat("a", 64), SizeBytes: 1024}
	b := BundlePackageFile{Path: "dist/app-ios-arm64.ipa", Platform: "ios", Arch: "arm64", AppVersion: "1.2.0", SHA256: strings.Repeat("b", 64), SizeBytes: 2048}
	d1 := ComputeManifestDigest([]BundlePackageFile{a, b})
	d2 := ComputeManifestDigest([]BundlePackageFile{b, a})
	if d1 != d2 || !strings.HasPrefix(d1, "sha256:") || len(d1) != 71 {
		t.Fatalf("expected deterministic manifest digest, got d1=%q d2=%q", d1, d2)
	}
}

func TestVerifyEd25519BundleSignature(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatalf("marshal pub: %v", err)
	}
	pemText := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	digest := "sha256:" + strings.Repeat("c", 64)
	sig := ed25519.Sign(priv, CanonicalBundleSigningPayload("app-1", digest))
	sigB64 := base64.StdEncoding.EncodeToString(sig)

	if err := VerifyEd25519BundleSignature(pemText, "app-1", digest, sigB64); err != nil {
		t.Fatalf("expected valid signature, got %v", err)
	}
	if err := VerifyEd25519BundleSignature(pemText, "app-2", digest, sigB64); err == nil {
		t.Fatalf("expected cross-application signature rejection")
	}
	if err := VerifyEd25519BundleSignature(pemText, "app-1", "sha256:"+strings.Repeat("d", 64), sigB64); err == nil {
		t.Fatalf("expected tampered digest rejection")
	}
}
