package saml

import (
	"crypto"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/beevik/etree"
	crewjam "github.com/openctemio/saml"
	dsig "github.com/russellhaering/goxmldsig"
)

const (
	nameIDFormatPersistent  = "urn:oasis:names:tc:SAML:2.0:nameid-format:persistent"
	nameIDFormatTransient   = "urn:oasis:names:tc:SAML:2.0:nameid-format:transient"
	nameIDFormatEmail       = "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress"
	nameIDFormatUnspecified = "urn:oasis:names:tc:SAML:1.1:nameid-format:unspecified"

	attrNameFormatBasic       = "urn:oasis:names:tc:SAML:2.0:attrname-format:basic"
	attrNameFormatURI         = "urn:oasis:names:tc:SAML:2.0:attrname-format:uri"
	attrNameFormatUnspecified = "urn:oasis:names:tc:SAML:2.0:attrname-format:unspecified"
)

type IdentityProviderConfig struct {
	MetadataURL                   string
	SSOURL                        string
	SigningKey                    crypto.Signer
	Certificate                   *x509.Certificate
	AdditionalSigningCertificates []*x509.Certificate
	NameIDFormats                 []string
	WantAuthnRequestsSigned       bool
	Now                           func() time.Time
}

type IdentityProvider struct {
	provider                      *crewjam.IdentityProvider
	now                           func() time.Time
	additionalSigningCertificates []*x509.Certificate
	nameIDFormats                 []string
	wantAuthnRequestsSigned       bool
}

func NewIdentityProvider(config IdentityProviderConfig) (*IdentityProvider, error) {
	metadataURL, err := absoluteURL(config.MetadataURL)
	if err != nil {
		return nil, fmt.Errorf("metadata URL: %w", err)
	}
	ssoURL, err := absoluteURL(config.SSOURL)
	if err != nil {
		return nil, fmt.Errorf("SSO URL: %w", err)
	}
	if config.SigningKey == nil || config.Certificate == nil {
		return nil, errors.New("SAML IdP signing key and certificate are required")
	}
	if err := validateKeyPair(config.SigningKey, config.Certificate); err != nil {
		return nil, err
	}
	rawNow := config.Now
	if rawNow == nil {
		rawNow = time.Now
	}
	now := func() time.Time { return rawNow().UTC() }
	if err := validCertificates([]*x509.Certificate{config.Certificate}, now()); err != nil {
		return nil, err
	}
	formats := append([]string(nil), config.NameIDFormats...)
	if len(formats) == 0 {
		formats = []string{nameIDFormatEmail, nameIDFormatPersistent, nameIDFormatTransient, nameIDFormatUnspecified}
	}
	return &IdentityProvider{
		provider: &crewjam.IdentityProvider{
			Signer: config.SigningKey, Certificate: config.Certificate,
			MetadataURL: *metadataURL, SSOURL: *ssoURL,
			SignatureMethod: signatureMethod(config.SigningKey),
		},
		now:                           now,
		additionalSigningCertificates: append([]*x509.Certificate(nil), config.AdditionalSigningCertificates...),
		nameIDFormats:                 formats,
		wantAuthnRequestsSigned:       config.WantAuthnRequestsSigned,
	}, nil
}

func (idp *IdentityProvider) MetadataXML() ([]byte, error) {
	metadata := idp.provider.Metadata()
	// Omit hardcoded 48h validUntil so SPs without background metadata refresh do not expire.
	metadata.ValidUntil = time.Time{}
	if len(metadata.IDPSSODescriptors) > 0 {
		idpDesc := &metadata.IDPSSODescriptors[0]
		wantSigned := idp.wantAuthnRequestsSigned
		idpDesc.WantAuthnRequestsSigned = &wantSigned
		// Keep only signing descriptors; strip crewjam's synthetic encryption descriptor.
		signingOnly := make([]crewjam.KeyDescriptor, 0, len(idpDesc.KeyDescriptors)+len(idp.additionalSigningCertificates))
		for _, kd := range idpDesc.KeyDescriptors {
			if kd.Use == "" || kd.Use == "signing" {
				kd.Use = "signing"
				signingOnly = append(signingOnly, kd)
			}
		}
		for _, certificate := range idp.additionalSigningCertificates {
			if certificate == nil {
				continue
			}
			signingOnly = append(signingOnly, crewjam.KeyDescriptor{
				Use: "signing",
				KeyInfo: crewjam.KeyInfo{
					X509Data: crewjam.X509Data{
						X509Certificates: []crewjam.X509Certificate{{Data: base64.StdEncoding.EncodeToString(certificate.Raw)}},
					},
				},
			})
		}
		idpDesc.KeyDescriptors = signingOnly
		formats := make([]crewjam.NameIDFormat, 0, len(idp.nameIDFormats))
		for _, format := range idp.nameIDFormats {
			if trimmed := strings.TrimSpace(format); trimmed != "" {
				formats = append(formats, crewjam.NameIDFormat(trimmed))
			}
		}
		idpDesc.NameIDFormats = formats
	}
	return stripMetadataValidUntil(metadata)
}

func stripMetadataValidUntil(metadata *crewjam.EntityDescriptor) ([]byte, error) {
	marshaled, err := xml.MarshalIndent(metadata, "", "  ")
	if err != nil {
		return nil, err
	}
	doc := etree.NewDocument()
	if err := doc.ReadFromBytes(marshaled); err != nil {
		return nil, err
	}
	if root := doc.Root(); root != nil {
		root.RemoveAttr("validUntil")
		for _, child := range root.ChildElements() {
			if child.Tag == "IDPSSODescriptor" || child.Tag == "SPSSODescriptor" {
				child.RemoveAttr("validUntil")
			}
		}
	}
	doc.Indent(2)
	cleaned, err := doc.WriteToBytes()
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), cleaned...), nil
}

type ResponseInput struct {
	RequestID            string
	SPEntityID           string
	ACSURL               string
	NameID               string
	NameIDFormat         string
	SessionIndex         string
	AuthnInstant         time.Time
	SessionNotOnOrAfter  time.Time
	AuthnContextClassRef string
	ValidFor             time.Duration
	Attributes           map[string][]string
	AttributeNameFormats map[string]string
}

type ErrorResponseInput struct {
	RequestID     string
	ACSURL        string
	StatusCode    string
	SubStatusCode string
	StatusMessage string
}

func (idp *IdentityProvider) SignResponse(input ResponseInput) ([]byte, error) {
	if strings.TrimSpace(input.RequestID) == "" || strings.TrimSpace(input.SPEntityID) == "" || strings.TrimSpace(input.NameID) == "" {
		return nil, errors.New("request ID, SP entity ID and NameID are required")
	}
	acsURL, err := absoluteURL(input.ACSURL)
	if err != nil {
		return nil, fmt.Errorf("ACS URL: %w", err)
	}
	now := idp.now().UTC()
	validFor := input.ValidFor
	if validFor <= 0 || validFor > 10*time.Minute {
		validFor = 5 * time.Minute
	}
	authnInstant := input.AuthnInstant.UTC()
	if authnInstant.IsZero() {
		authnInstant = now
	}
	nameIDFormat := canonicalNameIDFormat(input.NameIDFormat)
	nameID := &crewjam.NameID{Format: nameIDFormat, Value: input.NameID}
	if nameIDFormat == nameIDFormatPersistent || nameIDFormat == nameIDFormatTransient {
		nameID.NameQualifier = idp.provider.MetadataURL.String()
		nameID.SPNameQualifier = input.SPEntityID
	}
	authnContextRef := strings.TrimSpace(input.AuthnContextClassRef)
	if authnContextRef == "" {
		authnContextRef = "urn:oasis:names:tc:SAML:2.0:ac:classes:PasswordProtectedTransport"
	}
	authnStmt := crewjam.AuthnStatement{
		AuthnInstant: authnInstant,
		SessionIndex: input.SessionIndex,
		AuthnContext: crewjam.AuthnContext{AuthnContextClassRef: &crewjam.AuthnContextClassRef{Value: authnContextRef}},
	}
	if !input.SessionNotOnOrAfter.IsZero() {
		sessionExpiry := input.SessionNotOnOrAfter.UTC()
		authnStmt.SessionNotOnOrAfter = &sessionExpiry
	}
	var attrStatements []crewjam.AttributeStatement
	if attrs := responseAttributes(input.Attributes, input.AttributeNameFormats); len(attrs) > 0 {
		attrStatements = []crewjam.AttributeStatement{{Attributes: attrs}}
	}
	spMetadata := &crewjam.EntityDescriptor{EntityID: input.SPEntityID}
	spDescriptor := &crewjam.SPSSODescriptor{}
	endpoint := &crewjam.IndexedEndpoint{Binding: BindingPOST, Location: acsURL.String(), Index: 0}
	request := &crewjam.IdpAuthnRequest{
		IDP: idp.provider, Request: crewjam.AuthnRequest{ID: input.RequestID}, Now: now,
		ServiceProviderMetadata: spMetadata, SPSSODescriptor: spDescriptor, ACSEndpoint: endpoint,
	}
	assertionID, err := randomID()
	if err != nil {
		return nil, err
	}
	request.Assertion = &crewjam.Assertion{
		ID: "id-" + assertionID, IssueInstant: now, Version: "2.0",
		Issuer: crewjam.Issuer{Format: "urn:oasis:names:tc:SAML:2.0:nameid-format:entity", Value: idp.provider.MetadataURL.String()},
		Subject: &crewjam.Subject{
			NameID:               nameID,
			SubjectConfirmations: []crewjam.SubjectConfirmation{{Method: samlBrowserConfirmationMethod, SubjectConfirmationData: &crewjam.SubjectConfirmationData{InResponseTo: input.RequestID, NotOnOrAfter: now.Add(validFor), Recipient: acsURL.String()}}},
		},
		Conditions:          &crewjam.Conditions{NotBefore: now.Add(-time.Minute), NotOnOrAfter: now.Add(validFor), AudienceRestrictions: []crewjam.AudienceRestriction{{Audience: crewjam.Audience{Value: input.SPEntityID}}}},
		AuthnStatements:     []crewjam.AuthnStatement{authnStmt},
		AttributeStatements: attrStatements,
	}
	if err := request.MakeResponse(); err != nil {
		return nil, fmt.Errorf("sign SAML response: %w", err)
	}
	serialized, err := elementBytes(request.ResponseEl)
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), serialized...), nil
}

func (idp *IdentityProvider) SignErrorResponse(input ErrorResponseInput) ([]byte, error) {
	if strings.TrimSpace(input.RequestID) == "" {
		return nil, errors.New("request ID is required for SAML error response")
	}
	acsURL, err := absoluteURL(input.ACSURL)
	if err != nil {
		return nil, fmt.Errorf("ACS URL: %w", err)
	}
	responseID, err := randomID()
	if err != nil {
		return nil, err
	}
	now := idp.now().UTC()
	statusCode := strings.TrimSpace(input.StatusCode)
	if statusCode == "" {
		statusCode = "urn:oasis:names:tc:SAML:2.0:status:Responder"
	}
	status := crewjam.Status{
		StatusCode: crewjam.StatusCode{Value: statusCode},
	}
	if sub := strings.TrimSpace(input.SubStatusCode); sub != "" {
		status.StatusCode.StatusCode = &crewjam.StatusCode{Value: sub}
	}
	if msg := strings.TrimSpace(input.StatusMessage); msg != "" {
		status.StatusMessage = &crewjam.StatusMessage{Value: msg}
	}
	response := crewjam.Response{
		ID:           "id-" + responseID,
		InResponseTo: input.RequestID,
		Version:      "2.0",
		IssueInstant: now,
		Destination:  acsURL.String(),
		Issuer:       &crewjam.Issuer{Format: "urn:oasis:names:tc:SAML:2.0:nameid-format:entity", Value: idp.provider.MetadataURL.String()},
		Status:       status,
	}
	el := response.Element()
	signingCtx := dsig.NewDefaultSigningContext(dsig.TLSCertKeyStore(tls.Certificate{
		Certificate: [][]byte{idp.provider.Certificate.Raw},
		PrivateKey:  idp.provider.Signer,
	}))
	signingCtx.Canonicalizer = dsig.MakeC14N10ExclusiveCanonicalizerWithPrefixList("")
	if err := signingCtx.SetSignatureMethod(idp.provider.SignatureMethod); err != nil {
		return nil, fmt.Errorf("configure error response signature method: %w", err)
	}
	signedEl, err := signingCtx.SignEnveloped(el)
	if err != nil {
		return nil, fmt.Errorf("sign SAML error response: %w", err)
	}
	serialized, err := elementBytes(signedEl)
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), serialized...), nil
}

func canonicalNameIDFormat(raw string) string {
	switch strings.TrimSpace(raw) {
	case "", "unspecified", nameIDFormatUnspecified:
		return nameIDFormatUnspecified
	case "emailAddress", nameIDFormatEmail:
		return nameIDFormatEmail
	case "persistent", nameIDFormatPersistent:
		return nameIDFormatPersistent
	case "transient", nameIDFormatTransient:
		return nameIDFormatTransient
	default:
		return strings.TrimSpace(raw)
	}
}

func resolveAttributeNameFormat(name string, configured map[string]string) string {
	switch strings.TrimSpace(configured[name]) {
	case "uri", attrNameFormatURI:
		return attrNameFormatURI
	case "unspecified", attrNameFormatUnspecified:
		return attrNameFormatUnspecified
	case "basic", attrNameFormatBasic:
		return attrNameFormatBasic
	}
	if strings.HasPrefix(name, "urn:") || strings.HasPrefix(name, "http://") || strings.HasPrefix(name, "https://") {
		return attrNameFormatURI
	}
	return attrNameFormatBasic
}

func responseAttributes(values map[string][]string, nameFormats map[string]string) []crewjam.Attribute {
	names := make([]string, 0, len(values))
	for name := range values {
		if strings.TrimSpace(name) != "" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	attributes := make([]crewjam.Attribute, 0, len(names))
	for _, name := range names {
		attribute := crewjam.Attribute{Name: name, NameFormat: resolveAttributeNameFormat(name, nameFormats)}
		for _, value := range values[name] {
			if strings.TrimSpace(value) == "" {
				continue
			}
			attribute.Values = append(attribute.Values, crewjam.AttributeValue{Type: "xs:string", Value: value})
		}
		if len(attribute.Values) > 0 {
			attributes = append(attributes, attribute)
		}
	}
	return attributes
}

func elementBytes(element *etree.Element) ([]byte, error) {
	document := etree.NewDocument()
	document.SetRoot(element)
	return document.WriteToBytes()
}

func randomID() (string, error) {
	buffer := make([]byte, 20)
	if _, err := rand.Read(buffer); err != nil {
		return "", fmt.Errorf("generate SAML ID: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buffer), nil
}
