package networkidentity

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/url"
	"slices"
	"time"

	"github.com/opensoha/soha/internal/platform/securefile"
)

const (
	endpointCertificateMaxLifetime = 30 * 24 * time.Hour
	managedEndpointOU              = "OpenSoha Managed Endpoint v1"
)

// IsManagedEndpointCertificate separates endpoint certificates issued online
// from legacy, manually enrolled endpoint certificates. Callers must verify
// the chain and parse the expected scoped identity before authorizing access.
func IsManagedEndpointCertificate(leaf *x509.Certificate) bool {
	return leaf != nil && slices.Contains(leaf.Subject.OrganizationalUnit, managedEndpointOU)
}

type EndpointIssuer struct {
	certificate *x509.Certificate
	key         crypto.Signer
	caPEM       string
}

func LoadEndpointIssuer(caFile, keyFile string) (*EndpointIssuer, error) {
	ca, err := securefile.Read(caFile, 16384, false)
	if err != nil {
		return nil, fmt.Errorf("read endpoint issuer CA: %w", err)
	}
	block, rest := pem.Decode(ca)
	if block == nil || block.Type != "CERTIFICATE" || len(bytes.TrimSpace(rest)) != 0 {
		return nil, fmt.Errorf("endpoint issuer CA must contain one certificate")
	}
	certificate, err := x509.ParseCertificate(block.Bytes)
	if err != nil || !certificate.IsCA || !certificate.BasicConstraintsValid || certificate.KeyUsage&x509.KeyUsageCertSign == 0 || len(certificate.SubjectKeyId) < 8 {
		return nil, fmt.Errorf("endpoint issuer CA is invalid for signing")
	}
	keyPEM, err := securefile.Read(keyFile, 16384, true)
	if err != nil {
		return nil, fmt.Errorf("read endpoint issuer key: %w", err)
	}
	defer clear(keyPEM)
	pair, err := tls.X509KeyPair(ca, keyPEM)
	if err != nil {
		return nil, fmt.Errorf("endpoint issuer certificate and key do not match")
	}
	key, ok := pair.PrivateKey.(crypto.Signer)
	if !ok {
		return nil, fmt.Errorf("endpoint issuer key cannot sign")
	}
	return &EndpointIssuer{certificate: certificate, key: key, caPEM: string(ca)}, nil
}

func EndpointCSRPublicKeyFingerprint(encodedCSR string) (string, error) {
	publicKey, err := eapCSRPublicKey(encodedCSR)
	if err != nil {
		return "", err
	}
	return endpointPublicKeyFingerprint(publicKey)
}

func (i *EndpointIssuer) Issue(ctx context.Context, scope, runtimeID, encodedCSR, fingerprint string, now, expiresAt time.Time) (string, string, error) {
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	if (scope != ScopeNetworkControl && scope != ScopeIngest) || !identityIDPattern.MatchString(runtimeID) ||
		now.Before(i.certificate.NotBefore) || !now.Before(i.certificate.NotAfter) {
		return "", "", fmt.Errorf("endpoint certificate identity or issuer validity is invalid")
	}
	publicKey, err := eapCSRPublicKey(encodedCSR)
	if err != nil {
		return "", "", err
	}
	actualFingerprint, err := endpointPublicKeyFingerprint(publicKey)
	if err != nil {
		return "", "", err
	}
	if subtle.ConstantTimeCompare([]byte(fingerprint), []byte(actualFingerprint)) != 1 {
		return "", "", fmt.Errorf("endpoint CSR fingerprint does not match")
	}
	expiresAt = minEAPExpiry(expiresAt, now.Add(endpointCertificateMaxLifetime), i.certificate.NotAfter)
	if !expiresAt.After(now) {
		return "", "", fmt.Errorf("endpoint certificate validity is empty")
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return "", "", fmt.Errorf("generate endpoint serial: %w", err)
	}
	serial.Add(serial, big.NewInt(1))
	identity := &url.URL{Scheme: "spiffe", Host: trustDomain, Path: "/" + scope + "/endpoint/" + runtimeID}
	// CSR names and extensions never become authorization identities.
	leaf := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: runtimeID, OrganizationalUnit: []string{managedEndpointOU}},
		URIs:      []*url.URL{identity},
		NotBefore: now, NotAfter: expiresAt, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, leaf, i.certificate, publicKey, i.key)
	if err != nil {
		return "", "", fmt.Errorf("sign endpoint certificate: %w", err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), i.caPEM, nil
}

func endpointPublicKeyFingerprint(publicKey any) (string, error) {
	encoded, err := x509.MarshalPKIXPublicKey(publicKey)
	if err != nil {
		return "", fmt.Errorf("marshal endpoint CSR public key: %w", err)
	}
	digest := sha256.Sum256(encoded)
	return fmt.Sprintf("sha256:%x", digest), nil
}
