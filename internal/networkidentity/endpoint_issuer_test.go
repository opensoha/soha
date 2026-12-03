package networkidentity

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func endpointTestCA(t *testing.T, now, notAfter time.Time) (string, string, string, *x509.Certificate) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "endpoint-ca"}, IsCA: true,
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign, NotBefore: now.Add(-time.Hour), NotAfter: notAfter,
		SubjectKeyId: []byte("0123456789abcdef-endpoint")}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	certFile, keyFile := filepath.Join(folder, "ca.crt"), filepath.Join(folder, "ca.key")
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	return certFile, keyFile, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), certificate
}

func endpointTestCSR(t *testing.T) (string, *ecdsa.PrivateKey, *ecdsa.PublicKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	forged, err := url.Parse("spiffe://opensoha.local/network-control/endpoint/forged")
	if err != nil {
		t.Fatal(err)
	}
	request, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject:         pkix.Name{CommonName: "forged", Organization: []string{"forged-org"}},
		DNSNames:        []string{"forged.example"},
		EmailAddresses:  []string{"forged@example.com"},
		IPAddresses:     []net.IP{net.ParseIP("192.0.2.1")},
		URIs:            []*url.URL{forged},
		ExtraExtensions: []pkix.Extension{{Id: asn1.ObjectIdentifier{1, 2, 3, 4, 5, 6, 7, 8, 9}, Value: []byte{0x05, 0x00}}},
	}, key)
	if err != nil {
		t.Fatal(err)
	}
	encoded := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: request}))
	return encoded, key, &key.PublicKey
}

func TestEndpointIssuerBindsScopeAndPublicKeyWithoutCSRIdentity(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	caFile, keyFile, caPEM, root := endpointTestCA(t, now, now.Add(45*24*time.Hour))
	issuer, err := LoadEndpointIssuer(caFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	encoded, private, public := endpointTestCSR(t)
	fingerprint, err := EndpointCSRPublicKeyFingerprint(encoded)
	if err != nil {
		t.Fatal(err)
	}
	spki, err := x509.MarshalPKIXPublicKey(public)
	if err != nil {
		t.Fatal(err)
	}
	if wanted := fmt.Sprintf("sha256:%x", sha256.Sum256(spki)); fingerprint != wanted {
		t.Fatalf("fingerprint = %q, want %q", fingerprint, wanted)
	}
	roots := x509.NewCertPool()
	roots.AddCert(root)
	for _, scope := range []string{ScopeNetworkControl, ScopeIngest} {
		t.Run(scope, func(t *testing.T) {
			assertEndpointCertificate(t, issuer, roots, caPEM, scope, encoded, fingerprint, private, now)
		})
	}
	for _, wrong := range []string{"sha256:" + strings.Repeat("0", 64), strings.ToUpper(fingerprint)} {
		if _, _, err := issuer.Issue(context.Background(), ScopeNetworkControl, "runtime-1", encoded, wrong, now, now.Add(time.Hour)); err == nil {
			t.Fatalf("wrong fingerprint %q accepted", wrong)
		}
	}
	if _, _, err := issuer.Issue(context.Background(), ScopeNetworkControl, "runtime-1", encoded, fingerprint, now, now.Add(-time.Second)); err == nil {
		t.Fatal("empty certificate validity accepted")
	}
}

func assertEndpointCertificate(t *testing.T, issuer *EndpointIssuer, roots *x509.CertPool, caPEM, scope, encoded, fingerprint string, private *ecdsa.PrivateKey, now time.Time) {
	t.Helper()
	leafPEM, gotCA, err := issuer.Issue(context.Background(), scope, "runtime-1", encoded, fingerprint, now, now.Add(31*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if gotCA != caPEM {
		t.Fatal("returned CA does not match issuer certificate")
	}
	block, _ := pem.Decode([]byte(leafPEM))
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	leafKey, ok := leaf.PublicKey.(*ecdsa.PublicKey)
	if !ok || !leafKey.Equal(&private.PublicKey) {
		t.Fatal("leaf public key does not match CSR")
	}
	assertManagedEndpointCertificateIdentity(t, leaf, scope)
	if !leaf.NotBefore.Equal(now) || !leaf.NotAfter.Equal(now.Add(endpointCertificateMaxLifetime)) {
		t.Fatalf("certificate validity = %s to %s", leaf.NotBefore, leaf.NotAfter)
	}
	for _, extension := range leaf.Extensions {
		if extension.Id.Equal(asn1.ObjectIdentifier{1, 2, 3, 4, 5, 6, 7, 8, 9}) {
			t.Fatal("CSR extension entered the endpoint certificate")
		}
	}
	if identity, err := ParseCertificate(leaf, scope); err != nil || identity.ID != "runtime-1" {
		t.Fatalf("ParseCertificate() = %#v, %v", identity, err)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, CurrentTime: now, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		t.Fatal(err)
	}
}

func assertManagedEndpointCertificateIdentity(t *testing.T, leaf *x509.Certificate, scope string) {
	t.Helper()
	if !IsManagedEndpointCertificate(leaf) || len(leaf.URIs) != 1 || leaf.URIs[0].String() != "spiffe://opensoha.local/"+scope+"/endpoint/runtime-1" ||
		leaf.Subject.CommonName != "runtime-1" || len(leaf.Subject.Organization) != 0 || len(leaf.DNSNames) != 0 ||
		len(leaf.EmailAddresses) != 0 || len(leaf.IPAddresses) != 0 ||
		len(leaf.ExtKeyUsage) != 1 || leaf.ExtKeyUsage[0] != x509.ExtKeyUsageClientAuth ||
		leaf.KeyUsage != x509.KeyUsageDigitalSignature || leaf.IsCA || leaf.SerialNumber.Sign() <= 0 {
		t.Fatalf("untrusted CSR identity or privilege entered the endpoint certificate: %+v", leaf)
	}
}

func TestEndpointIssuerCapsLifetimeToIssuer(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	caExpiry := now.Add(10 * 24 * time.Hour)
	caFile, keyFile, _, _ := endpointTestCA(t, now, caExpiry)
	issuer, err := LoadEndpointIssuer(caFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	encoded, _, _ := endpointTestCSR(t)
	fingerprint, err := EndpointCSRPublicKeyFingerprint(encoded)
	if err != nil {
		t.Fatal(err)
	}
	leafPEM, _, err := issuer.Issue(context.Background(), ScopeIngest, "runtime-2", encoded, fingerprint, now, now.Add(30*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode([]byte(leafPEM))
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if !leaf.NotAfter.Equal(caExpiry) {
		t.Fatalf("certificate expires at %s, want issuer expiry %s", leaf.NotAfter, caExpiry)
	}
}
