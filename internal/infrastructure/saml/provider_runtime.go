package saml

import (
	"bytes"
	"compress/flate"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/beevik/etree"
	crewjam "github.com/openctemio/saml"
	appidentityprovider "github.com/opensoha/soha/internal/application/identityprovider"
	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	dsig "github.com/russellhaering/goxmldsig"
)

const (
	redirectRSASHA256   = "http://www.w3.org/2001/04/xmldsig-more#rsa-sha256"
	redirectRSASHA384   = "http://www.w3.org/2001/04/xmldsig-more#rsa-sha384"
	redirectRSASHA512   = "http://www.w3.org/2001/04/xmldsig-more#rsa-sha512"
	redirectECDSASHA256 = "http://www.w3.org/2001/04/xmldsig-more#ecdsa-sha256"
	redirectECDSASHA384 = "http://www.w3.org/2001/04/xmldsig-more#ecdsa-sha384"
	redirectECDSASHA512 = "http://www.w3.org/2001/04/xmldsig-more#ecdsa-sha512"

	maxRelayStateBytes = 4096
)

// ProviderRuntime adapts the hardened XML and signing implementation to the
// identity-provider application boundary.
type ProviderRuntime struct{}

func NewProviderRuntime() *ProviderRuntime { return &ProviderRuntime{} }

func (r *ProviderRuntime) Metadata(material appidentityprovider.SAMLSigningMaterial) ([]byte, error) {
	idp, err := providerFromMaterial(material)
	if err != nil {
		return nil, err
	}
	return idp.MetadataXML()
}

func (r *ProviderRuntime) ValidateRequest(material appidentityprovider.SAMLSigningMaterial, input appidentityprovider.SAMLRequestInput) (appidentityprovider.SAMLValidatedRequest, error) {
	if len(input.RelayState) > maxRelayStateBytes {
		return appidentityprovider.SAMLValidatedRequest{}, errors.New("RelayState exceeds 4096 bytes")
	}
	idp, err := providerFromMaterial(material)
	if err != nil {
		return appidentityprovider.SAMLValidatedRequest{}, err
	}
	metadata, err := serviceProviderMetadata(input.ServiceProvider)
	if err != nil {
		return appidentityprovider.SAMLValidatedRequest{}, err
	}
	idp.provider.ServiceProviderProvider = staticServiceProvider{metadata: metadata}
	httpRequest, err := authnHTTPRequest(material.SSOURL, input)
	if err != nil {
		return appidentityprovider.SAMLValidatedRequest{}, err
	}
	if err := checkAuthnRequestSizeBounds(httpRequest, input.Encoded); err != nil {
		return appidentityprovider.SAMLValidatedRequest{}, err
	}
	request, err := crewjam.NewIdpAuthnRequest(idp.provider, httpRequest)
	if err != nil {
		return appidentityprovider.SAMLValidatedRequest{}, fmt.Errorf("decode AuthnRequest: %w", err)
	}
	request.Now = idp.now().UTC()
	shape, err := inspectXML(request.RequestBuffer, false)
	if err != nil {
		return appidentityprovider.SAMLValidatedRequest{}, err
	}
	if shape.root.Space != protocolNamespace || shape.root.Local != "AuthnRequest" || shape.rootID == "" {
		return appidentityprovider.SAMLValidatedRequest{}, fmt.Errorf("%w: expected a SAML AuthnRequest with an ID", ErrInvalidXML)
	}
	hasSignature, validatedDoc, err := validateAuthnRequestSignature(httpRequest, request.RequestBuffer, shape.signatures, input.ServiceProvider)
	if err != nil {
		return appidentityprovider.SAMLValidatedRequest{}, err
	}
	if err := request.Validate(); err != nil {
		return appidentityprovider.SAMLValidatedRequest{}, fmt.Errorf("validate AuthnRequest: %w", err)
	}
	if err := validateAuthnRequestProtocolRules(request, validatedDoc, material.SSOURL, hasSignature); err != nil {
		return appidentityprovider.SAMLValidatedRequest{}, err
	}
	if request.Request.IssueInstant.After(request.Now.Add(2 * time.Minute)) {
		return appidentityprovider.SAMLValidatedRequest{}, errors.New("AuthnRequest issue instant is in the future")
	}
	if request.Request.Issuer == nil || request.Request.Issuer.Value != input.ServiceProvider.EntityID || request.ACSEndpoint == nil {
		return appidentityprovider.SAMLValidatedRequest{}, errors.New("AuthnRequest issuer or ACS is not registered")
	}
	return buildValidatedSAMLRequest(request), nil
}

func buildValidatedSAMLRequest(request *crewjam.IdpAuthnRequest) appidentityprovider.SAMLValidatedRequest {
	forceAuthn := request.Request.ForceAuthn != nil && *request.Request.ForceAuthn
	isPassive := request.Request.IsPassive != nil && *request.Request.IsPassive
	nameIDPolicy := ""
	if request.Request.NameIDPolicy != nil && request.Request.NameIDPolicy.Format != nil {
		nameIDPolicy = strings.TrimSpace(*request.Request.NameIDPolicy.Format)
	}
	return appidentityprovider.SAMLValidatedRequest{
		ID:           request.Request.ID,
		Issuer:       request.Request.Issuer.Value,
		ACSURL:       request.ACSEndpoint.Location,
		RelayState:   request.RelayState,
		ForceAuthn:   forceAuthn,
		IsPassive:    isPassive,
		NameIDPolicy: nameIDPolicy,
	}
}

func checkAuthnRequestSizeBounds(httpRequest *http.Request, encoded string) error {
	raw := encoded
	if httpRequest.Method == http.MethodGet {
		if q := httpRequest.URL.Query().Get("SAMLRequest"); q != "" {
			raw = q
		}
	}
	if len(raw) > base64.StdEncoding.EncodedLen(maxXMLBytes) {
		return fmt.Errorf("%w: encoded AuthnRequest too large", ErrInvalidXML)
	}
	if httpRequest.Method != http.MethodGet || raw == "" {
		return nil
	}
	compressed, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return fmt.Errorf("%w: invalid base64 AuthnRequest", ErrInvalidXML)
	}
	fr := flate.NewReader(bytes.NewReader(compressed))
	defer func() { _ = fr.Close() }()
	inflated, err := io.ReadAll(io.LimitReader(fr, maxXMLBytes+1))
	if err != nil {
		return fmt.Errorf("%w: deflate AuthnRequest failed", ErrInvalidXML)
	}
	if len(inflated) == 0 || len(inflated) > maxXMLBytes {
		return fmt.Errorf("%w: decompressed AuthnRequest exceeds 1 MiB limit", ErrInvalidXML)
	}
	return nil
}

func validateAuthnRequestProtocolRules(request *crewjam.IdpAuthnRequest, validatedDoc []byte, ssoURL string, hasSignature bool) error {
	if request.Request.AssertionConsumerServiceURL != "" && request.Request.AssertionConsumerServiceIndex != "" {
		return errors.New("AuthnRequest cannot specify both AssertionConsumerServiceURL and AssertionConsumerServiceIndex")
	}
	if binding := strings.TrimSpace(request.Request.ProtocolBinding); binding != "" && binding != BindingPOST {
		return fmt.Errorf("unsupported SAML ProtocolBinding %q", binding)
	}
	destination := strings.TrimSpace(request.Request.Destination)
	if hasSignature && destination == "" {
		return errors.New("signed AuthnRequest must include Destination")
	}
	if destination != "" && destination != strings.TrimSpace(ssoURL) {
		return errors.New("AuthnRequest Destination does not match IdP SSO URL")
	}
	if len(validatedDoc) == 0 {
		return nil
	}
	return validateSignedAuthnRequestAttributes(&request.Request, validatedDoc)
}

func validateSignedAuthnRequestAttributes(request *crewjam.AuthnRequest, validatedDoc []byte) error {
	doc := etree.NewDocument()
	if err := doc.ReadFromBytes(validatedDoc); err != nil || doc.Root() == nil {
		return errors.New("validated AuthnRequest XML is malformed")
	}
	root := doc.Root()
	if root.SelectAttrValue("ID", "") != request.ID {
		return errors.New("signed AuthnRequest ID mismatch")
	}
	if root.SelectAttrValue("Destination", "") != request.Destination {
		return errors.New("signed AuthnRequest Destination mismatch")
	}
	if root.SelectAttrValue("AssertionConsumerServiceURL", "") != request.AssertionConsumerServiceURL {
		return errors.New("signed AuthnRequest ACS URL mismatch")
	}
	expectedForce := ""
	if request.ForceAuthn != nil {
		expectedForce = fmt.Sprintf("%t", *request.ForceAuthn)
	}
	if signedForce := strings.ToLower(strings.TrimSpace(root.SelectAttrValue("ForceAuthn", ""))); signedForce != "" && signedForce != expectedForce {
		return errors.New("signed AuthnRequest ForceAuthn mismatch")
	}
	expectedPassive := ""
	if request.IsPassive != nil {
		expectedPassive = fmt.Sprintf("%t", *request.IsPassive)
	}
	if signedPassive := strings.ToLower(strings.TrimSpace(root.SelectAttrValue("IsPassive", ""))); signedPassive != "" && signedPassive != expectedPassive {
		return errors.New("signed AuthnRequest IsPassive mismatch")
	}
	if issuerEl := root.FindElement("./Issuer"); issuerEl != nil && request.Issuer != nil {
		if strings.TrimSpace(issuerEl.Text()) != strings.TrimSpace(request.Issuer.Value) {
			return errors.New("signed AuthnRequest Issuer mismatch")
		}
	}
	return nil
}

func (r *ProviderRuntime) SignResponse(material appidentityprovider.SAMLSigningMaterial, input appidentityprovider.SAMLResponseInput) ([]byte, error) {
	idp, err := providerFromMaterial(material)
	if err != nil {
		return nil, err
	}
	return idp.SignResponse(ResponseInput{
		RequestID:            input.RequestID,
		SPEntityID:           input.SPEntityID,
		ACSURL:               input.ACSURL,
		NameID:               input.NameID,
		NameIDFormat:         input.NameIDFormat,
		SessionIndex:         input.SessionIndex,
		AuthnInstant:         input.AuthnInstant,
		SessionNotOnOrAfter:  input.SessionNotOnOrAfter,
		AuthnContextClassRef: input.AuthnContextClassRef,
		Attributes:           input.Attributes,
		AttributeNameFormats: input.AttributeNameFormats,
	})
}

func (r *ProviderRuntime) SignErrorResponse(material appidentityprovider.SAMLSigningMaterial, input appidentityprovider.SAMLErrorResponseInput) ([]byte, error) {
	idp, err := providerFromMaterial(material)
	if err != nil {
		return nil, err
	}
	return idp.SignErrorResponse(ErrorResponseInput{
		RequestID:     input.RequestID,
		ACSURL:        input.ACSURL,
		StatusCode:    input.StatusCode,
		SubStatusCode: input.SubStatusCode,
		StatusMessage: input.StatusMessage,
	})
}

func providerFromMaterial(material appidentityprovider.SAMLSigningMaterial) (*IdentityProvider, error) {
	key, err := parsePrivateKey(material.PrivateKeyPEM)
	if err != nil {
		return nil, err
	}
	certificate, err := parsePEMCertificate(material.CertificatePEM)
	if err != nil {
		return nil, err
	}
	additional := make([]*x509.Certificate, 0, len(material.AdditionalCertificatesPEM))
	for _, encoded := range material.AdditionalCertificatesPEM {
		candidate, parseErr := parsePEMCertificate(encoded)
		if parseErr != nil {
			return nil, parseErr
		}
		additional = append(additional, candidate)
	}
	return NewIdentityProvider(IdentityProviderConfig{
		MetadataURL:                   material.MetadataURL,
		SSOURL:                        material.SSOURL,
		SigningKey:                    key,
		Certificate:                   certificate,
		AdditionalSigningCertificates: additional,
		NameIDFormats:                 material.NameIDFormats,
		WantAuthnRequestsSigned:       material.WantAuthnRequestsSigned,
	})
}

func parsePrivateKey(value string) (crypto.Signer, error) {
	block, _ := pem.Decode([]byte(value))
	if block == nil {
		return nil, errors.New("SAML private key is not valid PEM")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse SAML private key: %w", err)
	}
	signer, ok := key.(crypto.Signer)
	if !ok {
		return nil, fmt.Errorf("unsupported SAML private key type %T", key)
	}
	return signer, nil
}

func parsePEMCertificate(value string) (*x509.Certificate, error) {
	block, _ := pem.Decode([]byte(value))
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, errors.New("SAML certificate is not valid PEM")
	}
	certificate, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse SAML certificate: %w", err)
	}
	return certificate, nil
}

func serviceProviderMetadata(item domainprovider.SAMLServiceProvider) (*crewjam.EntityDescriptor, error) {
	if strings.TrimSpace(item.EntityID) == "" || len(item.AssertionConsumerServiceURLs) == 0 {
		return nil, errors.New("SAML service provider entity ID and ACS are required")
	}
	endpoints := make([]crewjam.IndexedEndpoint, 0, len(item.AssertionConsumerServiceURLs))
	for index, value := range item.AssertionConsumerServiceURLs {
		if _, err := absoluteURL(value); err != nil {
			return nil, fmt.Errorf("SAML ACS URL: %w", err)
		}
		isDefault := index == 0
		endpoints = append(endpoints, crewjam.IndexedEndpoint{
			Binding: BindingPOST, Location: value, Index: index, IsDefault: &isDefault,
		})
	}
	wantAssertionsSigned := item.WantAssertionsSigned
	return &crewjam.EntityDescriptor{
		EntityID: item.EntityID,
		SPSSODescriptors: []crewjam.SPSSODescriptor{{
			SSODescriptor: crewjam.SSODescriptor{RoleDescriptor: crewjam.RoleDescriptor{
				ProtocolSupportEnumeration: protocolNamespace,
			}},
			WantAssertionsSigned:      &wantAssertionsSigned,
			AssertionConsumerServices: endpoints,
		}},
	}, nil
}

type staticServiceProvider struct{ metadata *crewjam.EntityDescriptor }

func (p staticServiceProvider) GetServiceProvider(_ *http.Request, entityID string) (*crewjam.EntityDescriptor, error) {
	if p.metadata == nil || entityID != p.metadata.EntityID {
		return nil, os.ErrNotExist
	}
	return p.metadata, nil
}

func authnHTTPRequest(ssoURL string, input appidentityprovider.SAMLRequestInput) (*http.Request, error) {
	method := strings.ToUpper(strings.TrimSpace(input.Method))
	values := url.Values{"SAMLRequest": {input.Encoded}}
	if input.RelayState != "" {
		values.Set("RelayState", input.RelayState)
	}
	if method == http.MethodGet {
		rawQuery := input.RawQuery
		if rawQuery == "" {
			rawQuery = values.Encode()
		}
		return http.NewRequestWithContext(context.Background(), method, strings.TrimRight(ssoURL, "?")+"?"+rawQuery, nil)
	}
	if method != http.MethodPost {
		return nil, errors.New("SAML binding must use GET or POST")
	}
	request, err := http.NewRequestWithContext(context.Background(), method, ssoURL, strings.NewReader(values.Encode()))
	if err == nil {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	return request, err
}

func validateAuthnRequestSignature(request *http.Request, document []byte, signatures int, provider domainprovider.SAMLServiceProvider) (bool, []byte, error) {
	hasRedirectSignature := request.Method == http.MethodGet && request.URL.Query().Get("Signature") != ""
	hasSignature := signatures > 0 || hasRedirectSignature
	if !provider.WantAuthnRequestsSigned && !hasSignature {
		return false, nil, nil
	}
	if strings.TrimSpace(provider.SigningCertificatePEM) == "" {
		return false, nil, errors.New("signed AuthnRequest requires a registered SP certificate")
	}
	certificate, err := parsePEMCertificate(provider.SigningCertificatePEM)
	if err != nil {
		return false, nil, fmt.Errorf("parse SP signing certificate: %w", err)
	}
	if err := validCertificates([]*x509.Certificate{certificate}, time.Now().UTC()); err != nil {
		return false, nil, err
	}
	if request.Method == http.MethodGet {
		if !hasRedirectSignature {
			return false, nil, errors.New("AuthnRequest signature is required")
		}
		return true, nil, verifyRedirectSignature(request.URL.RawQuery, certificate)
	}
	if signatures == 0 {
		return false, nil, errors.New("AuthnRequest signature is required")
	}
	validatedDoc, err := verifyPOSTSignature(document, certificate)
	return true, validatedDoc, err
}

func verifyPOSTSignature(document []byte, certificate *x509.Certificate) ([]byte, error) {
	doc := etree.NewDocument()
	if err := doc.ReadFromBytes(document); err != nil {
		return nil, err
	}
	validationCtx := dsig.NewDefaultValidationContext(&dsig.MemoryX509CertificateStore{Roots: []*x509.Certificate{certificate}})
	validationCtx.IdAttribute = "ID"
	validated, err := validationCtx.Validate(doc.Root())
	if err != nil {
		return nil, fmt.Errorf("validate AuthnRequest signature: %w", err)
	}
	if validated.Tag != "AuthnRequest" {
		return nil, errors.New("signed XML root is not AuthnRequest")
	}
	return elementBytes(validated)
}

func verifyRedirectSignature(rawQuery string, certificate *x509.Certificate) error {
	requestValue, ok := rawQueryValue(rawQuery, "SAMLRequest")
	if !ok {
		return errors.New("signed redirect is missing SAMLRequest")
	}
	sigAlgValue, ok := rawQueryValue(rawQuery, "SigAlg")
	if !ok {
		return errors.New("signed redirect is missing SigAlg")
	}
	sigAlg, err := url.QueryUnescape(sigAlgValue)
	if err != nil {
		return ErrUnsupportedAlg
	}
	signatureValue, ok := rawQueryValue(rawQuery, "Signature")
	if !ok {
		return errors.New("signed redirect is missing Signature")
	}
	signed := "SAMLRequest=" + requestValue
	if relayState, exists := rawQueryValue(rawQuery, "RelayState"); exists {
		signed += "&RelayState=" + relayState
	}
	signed += "&SigAlg=" + sigAlgValue
	decodedSignature, err := url.QueryUnescape(signatureValue)
	if err != nil {
		return err
	}
	signature, err := base64.StdEncoding.DecodeString(decodedSignature)
	if err != nil {
		return err
	}
	return verifyRedirectSignatureBytes(sigAlg, []byte(signed), signature, certificate.PublicKey)
}

func verifyRedirectSignatureBytes(sigAlg string, payload, signature []byte, publicKey any) error {
	switch sigAlg {
	case redirectRSASHA256, redirectRSASHA384, redirectRSASHA512:
		return verifyRedirectRSASignature(sigAlg, payload, signature, publicKey)
	case redirectECDSASHA256, redirectECDSASHA384, redirectECDSASHA512:
		return verifyRedirectECDSASignature(sigAlg, payload, signature, publicKey)
	default:
		return ErrUnsupportedAlg
	}
}

func verifyRedirectRSASignature(sigAlg string, payload, signature []byte, publicKey any) error {
	rsaKey, ok := publicKey.(*rsa.PublicKey)
	if !ok {
		return errors.New("RSA redirect signature requires an RSA certificate")
	}
	hashAlg, digest := digestForRedirectAlg(sigAlg, payload)
	if err := rsa.VerifyPKCS1v15(rsaKey, hashAlg, digest, signature); err != nil {
		return fmt.Errorf("validate redirect signature: %w", err)
	}
	return nil
}

func verifyRedirectECDSASignature(sigAlg string, payload, signature []byte, publicKey any) error {
	ecKey, ok := publicKey.(*ecdsa.PublicKey)
	if !ok {
		return errors.New("ECDSA redirect signature requires an ECDSA certificate")
	}
	_, digest := digestForRedirectAlg(sigAlg, payload)
	if ecdsa.VerifyASN1(ecKey, digest, signature) {
		return nil
	}
	// Support IEEE P1363 raw (r || s) ECDSA signatures per XMLDSIG §6.4.1 / RFC 4050.
	byteLen := (ecKey.Curve.Params().BitSize + 7) / 8
	if len(signature) == 2*byteLen {
		r := new(big.Int).SetBytes(signature[:byteLen])
		s := new(big.Int).SetBytes(signature[byteLen:])
		if ecdsa.Verify(ecKey, digest, r, s) {
			return nil
		}
	}
	return errors.New("validate redirect ECDSA signature failed")
}

func digestForRedirectAlg(sigAlg string, payload []byte) (crypto.Hash, []byte) {
	switch sigAlg {
	case redirectRSASHA384, redirectECDSASHA384:
		sum := sha512.Sum384(payload)
		return crypto.SHA384, sum[:]
	case redirectRSASHA512, redirectECDSASHA512:
		sum := sha512.Sum512(payload)
		return crypto.SHA512, sum[:]
	default:
		sum := sha256.Sum256(payload)
		return crypto.SHA256, sum[:]
	}
}

func rawQueryValue(rawQuery, name string) (string, bool) {
	for _, part := range strings.Split(rawQuery, "&") {
		key, value, found := strings.Cut(part, "=")
		if found && key == name {
			return value, true
		}
	}
	return "", false
}
