package identityprovider

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/secretcrypto"
)

const (
	oidcAccessTokenHeaderTyp = "at+jwt"
	oidcIDTokenHeaderTyp     = "JWT"
	oidcLogoutTokenHeaderTyp = "logout+jwt" // #nosec G101 -- JWT type label.
	oidcJWKSCacheTTL         = 30 * time.Second
	oidcJWKSForceReloadDelay = 2 * time.Second
)

type jwksCacheState struct {
	mu               sync.RWMutex
	cachedAt         time.Time
	lastForcedReload time.Time
	keys             []cachedPublicKey
}

type cachedPublicKey struct {
	kid       string
	alg       string
	publicKey crypto.PublicKey
	jwk       map[string]any
}

func oidcSigningAlgorithm(provider domainprovider.Provider) string {
	switch strings.ToUpper(strings.TrimSpace(configString(provider.Config, "signingAlgorithm", "signing_algorithm"))) {
	case domainprovider.OIDCSigningAlgES256:
		return domainprovider.OIDCSigningAlgES256
	default:
		return domainprovider.OIDCSigningAlgRS256
	}
}

func (s *Service) invalidateJWKSCache() {
	if s.jwksCache == nil {
		return
	}
	s.jwksCache.mu.Lock()
	s.jwksCache.cachedAt = time.Time{}
	s.jwksCache.keys = nil
	s.jwksCache.mu.Unlock()
}

func (s *Service) cachedPublicKeys(ctx context.Context) ([]cachedPublicKey, error) {
	now := time.Now().UTC()
	if s.jwksCache != nil {
		s.jwksCache.mu.RLock()
		if !s.jwksCache.cachedAt.IsZero() && now.Sub(s.jwksCache.cachedAt) < oidcJWKSCacheTTL {
			out := append([]cachedPublicKey(nil), s.jwksCache.keys...)
			s.jwksCache.mu.RUnlock()
			return out, nil
		}
		s.jwksCache.mu.RUnlock()
	}

	keys, err := s.repo.ListActivePublicKeys(ctx)
	if err != nil {
		return nil, err
	}
	parsed := make([]cachedPublicKey, 0, len(keys))
	for _, key := range keys {
		pub, alg, parseErr := publicKeyFromJWK(key.PublicJWK)
		if parseErr != nil {
			continue
		}
		if key.Algorithm != "" && !strings.EqualFold(key.Algorithm, alg) {
			continue
		}
		parsed = append(parsed, cachedPublicKey{
			kid:       key.KeyID,
			alg:       alg,
			publicKey: pub,
			jwk:       cloneMap(key.PublicJWK),
		})
	}
	if s.jwksCache != nil {
		s.jwksCache.mu.Lock()
		s.jwksCache.keys = parsed
		s.jwksCache.cachedAt = now
		s.jwksCache.mu.Unlock()
	}
	return append([]cachedPublicKey(nil), parsed...), nil
}

func (s *Service) forceReloadOIDCPublicKeyMap(ctx context.Context) (map[string]cachedPublicKey, error) {
	now := time.Now().UTC()
	if s.jwksCache != nil {
		s.jwksCache.mu.Lock()
		if !s.jwksCache.lastForcedReload.IsZero() && now.Sub(s.jwksCache.lastForcedReload) < oidcJWKSForceReloadDelay {
			s.jwksCache.mu.Unlock()
			return nil, nil
		}
		s.jwksCache.lastForcedReload = now
		s.jwksCache.cachedAt = time.Time{}
		s.jwksCache.mu.Unlock()
	}
	return s.oidcPublicKeyMap(ctx)
}

func (s *Service) ensureSigningKey(ctx context.Context, provider domainprovider.Provider) (domainprovider.SigningKey, crypto.Signer, error) {
	key, err := s.repo.GetActiveSigningKey(ctx, provider.ID)
	if err == nil {
		privateKey, parseErr := s.decryptSigningPrivateKey(key.EncryptedPrivateKey)
		if parseErr != nil {
			return domainprovider.SigningKey{}, nil, parseErr
		}
		return key, privateKey, nil
	}
	if !errors.Is(err, apperrors.ErrNotFound) {
		return domainprovider.SigningKey{}, nil, err
	}
	item, privateKey, err := s.generateSigningKeyForAlg(provider.ID, oidcSigningAlgorithm(provider), time.Now().UTC())
	if err != nil {
		return domainprovider.SigningKey{}, nil, err
	}
	created, err := s.repo.CreateSigningKey(ctx, item)
	if err != nil {
		return domainprovider.SigningKey{}, nil, err
	}
	s.invalidateJWKSCache()
	if created.KeyID != item.KeyID {
		// Another goroutine won the concurrent active-key insert; decrypt the stored key.
		storedKey, parseErr := s.decryptSigningPrivateKey(created.EncryptedPrivateKey)
		if parseErr != nil {
			return domainprovider.SigningKey{}, nil, parseErr
		}
		return created, storedKey, nil
	}
	return created, privateKey, nil
}

func (s *Service) generateSigningKeyForAlg(providerID, alg string, now time.Time) (domainprovider.SigningKey, crypto.Signer, error) {
	kid, err := randomToken(16)
	if err != nil {
		return domainprovider.SigningKey{}, nil, err
	}
	switch strings.ToUpper(strings.TrimSpace(alg)) {
	case domainprovider.OIDCSigningAlgES256:
		privateKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return domainprovider.SigningKey{}, nil, fmt.Errorf("generate ES256 oidc signing key: %w", err)
		}
		encrypted, err := s.encryptSigningPrivateKey(privateKey)
		if err != nil {
			return domainprovider.SigningKey{}, nil, err
		}
		return domainprovider.SigningKey{
			ID:                  uuid.NewString(),
			ProviderID:          providerID,
			KeyID:               kid,
			Algorithm:           domainprovider.OIDCSigningAlgES256,
			EncryptedPrivateKey: encrypted,
			PublicJWK:           ecPublicJWK(privateKey.PublicKey, kid),
			Active:              true,
			CreatedAt:           now,
		}, privateKey, nil
	default:
		privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			return domainprovider.SigningKey{}, nil, fmt.Errorf("generate RS256 oidc signing key: %w", err)
		}
		encrypted, err := s.encryptSigningPrivateKey(privateKey)
		if err != nil {
			return domainprovider.SigningKey{}, nil, err
		}
		return domainprovider.SigningKey{
			ID:                  uuid.NewString(),
			ProviderID:          providerID,
			KeyID:               kid,
			Algorithm:           domainprovider.OIDCSigningAlgRS256,
			EncryptedPrivateKey: encrypted,
			PublicJWK:           rsaPublicJWK(&privateKey.PublicKey, kid),
			Active:              true,
			CreatedAt:           now,
		}, privateKey, nil
	}
}

func (s *Service) encryptSigningPrivateKey(privateKey crypto.Signer) (string, error) {
	der, err := x509.MarshalPKCS8PrivateKey(privateKey)
	if err != nil {
		return "", fmt.Errorf("marshal oidc signing key: %w", err)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	var encrypted string
	if s.encryptionKeys.Active().ID() != "" {
		encrypted, err = secretcrypto.EncryptStringWithKeyring(s.encryptionKeys, string(pemBytes))
	} else {
		encrypted, err = secretcrypto.EncryptString(s.encryptionKey, string(pemBytes))
	}
	if err != nil {
		return "", fmt.Errorf("encrypt oidc signing key: %w", err)
	}
	return encrypted, nil
}

func (s *Service) decryptSigningPrivateKey(ciphertext string) (crypto.Signer, error) {
	var plaintext string
	var err error
	if s.encryptionKeys.Active().ID() != "" {
		plaintext, err = secretcrypto.DecryptStringWithKeyring(s.encryptionKeys, ciphertext)
	} else {
		plaintext, err = secretcrypto.DecryptString(s.encryptionKey, ciphertext)
	}
	if err != nil {
		return nil, fmt.Errorf("decrypt oidc signing key: %w", err)
	}
	block, _ := pem.Decode([]byte(plaintext))
	if block == nil {
		return nil, fmt.Errorf("%w: oidc signing key payload is invalid", apperrors.ErrUnauthorized)
	}
	if parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		if signer, ok := parsed.(crypto.Signer); ok {
			return signer, nil
		}
	}
	if ecKey, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
		return ecKey, nil
	}
	if rsaKey, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return rsaKey, nil
	}
	return nil, fmt.Errorf("%w: unsupported oidc signing key format", apperrors.ErrUnauthorized)
}

func signOIDCToken(alg string, privateKey crypto.Signer, kid, headerTyp string, claims oidcTokenClaims) (string, error) {
	var method jwt.SigningMethod = jwt.SigningMethodRS256
	if strings.EqualFold(alg, domainprovider.OIDCSigningAlgES256) {
		method = jwt.SigningMethodES256
	}
	token := jwt.NewWithClaims(method, claims)
	token.Header["kid"] = kid
	token.Header["typ"] = headerTyp
	value, err := token.SignedString(privateKey)
	if err != nil {
		return "", fmt.Errorf("sign oidc token: %w", err)
	}
	return value, nil
}

func signOIDCLogoutToken(alg string, privateKey crypto.Signer, kid string, claims oidcLogoutTokenClaims) (string, error) {
	var method jwt.SigningMethod = jwt.SigningMethodRS256
	if strings.EqualFold(alg, domainprovider.OIDCSigningAlgES256) {
		method = jwt.SigningMethodES256
	}
	token := jwt.NewWithClaims(method, claims)
	token.Header["kid"] = kid
	token.Header["typ"] = oidcLogoutTokenHeaderTyp
	value, err := token.SignedString(privateKey)
	if err != nil {
		return "", fmt.Errorf("sign oidc logout token: %w", err)
	}
	return value, nil
}

func computeOIDCATHash(accessToken string) string {
	sum := sha256.Sum256([]byte(accessToken))
	return base64.RawURLEncoding.EncodeToString(sum[:len(sum)/2])
}

func ecPublicJWK(publicKey ecdsa.PublicKey, kid string) map[string]any {
	raw, err := publicKey.Bytes()
	var xPart, yPart []byte
	if err == nil && len(raw) == 65 && raw[0] == 0x04 {
		xPart = raw[1:33]
		yPart = raw[33:65]
	}
	return map[string]any{
		"kty": "EC",
		"use": "sig",
		"kid": kid,
		"alg": domainprovider.OIDCSigningAlgES256,
		"crv": "P-256",
		"x":   base64.RawURLEncoding.EncodeToString(xPart),
		"y":   base64.RawURLEncoding.EncodeToString(yPart),
	}
}

func rsaPublicJWK(publicKey *rsa.PublicKey, kid string) map[string]any {
	trimmedE := big.NewInt(int64(publicKey.E)).Bytes()
	if len(trimmedE) == 0 {
		trimmedE = []byte{0}
	}
	return map[string]any{
		"kty": "RSA",
		"use": "sig",
		"kid": kid,
		"alg": domainprovider.OIDCSigningAlgRS256,
		"n":   base64.RawURLEncoding.EncodeToString(publicKey.N.Bytes()),
		"e":   base64.RawURLEncoding.EncodeToString(trimmedE),
	}
}

func publicKeyFromJWK(jwk map[string]any) (crypto.PublicKey, string, error) {
	if jwk == nil {
		return nil, "", errors.New("empty jwk")
	}
	kty, _ := jwk["kty"].(string)
	switch strings.ToUpper(strings.TrimSpace(kty)) {
	case "RSA":
		nVal, _ := jwk["n"].(string)
		eVal, _ := jwk["e"].(string)
		nBytes, err := base64.RawURLEncoding.DecodeString(nVal)
		if err != nil || len(nBytes) == 0 {
			return nil, "", errors.New("invalid rsa jwk modulus")
		}
		eBytes, err := base64.RawURLEncoding.DecodeString(eVal)
		if err != nil || len(eBytes) == 0 || len(eBytes) > 8 {
			return nil, "", errors.New("invalid rsa jwk exponent")
		}
		e := 0
		for _, b := range eBytes {
			e = (e << 8) | int(b)
		}
		if e < 3 {
			return nil, "", errors.New("invalid rsa jwk exponent value")
		}
		return &rsa.PublicKey{N: new(big.Int).SetBytes(nBytes), E: e}, domainprovider.OIDCSigningAlgRS256, nil
	case "EC":
		xValue, _ := jwk["x"].(string)
		yValue, _ := jwk["y"].(string)
		xBytes, err := base64.RawURLEncoding.DecodeString(xValue)
		if err != nil || len(xBytes) == 0 || len(xBytes) > 32 {
			return nil, "", errors.New("invalid ec jwk x")
		}
		yBytes, err := base64.RawURLEncoding.DecodeString(yValue)
		if err != nil || len(yBytes) == 0 || len(yBytes) > 32 {
			return nil, "", errors.New("invalid ec jwk y")
		}
		uncompressed := make([]byte, 65)
		uncompressed[0] = 0x04
		copy(uncompressed[1+32-len(xBytes):33], xBytes)
		copy(uncompressed[33+32-len(yBytes):65], yBytes)
		pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), uncompressed)
		if err != nil {
			return nil, "", fmt.Errorf("invalid ec jwk public key: %w", err)
		}
		return pub, domainprovider.OIDCSigningAlgES256, nil
	default:
		return nil, "", fmt.Errorf("unsupported jwk key type: %s", kty)
	}
}
