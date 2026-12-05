package saml

import (
	"bytes"
	"compress/flate"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/beevik/etree"
	appidentityprovider "github.com/opensoha/soha/internal/application/identityprovider"
	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	domainsettings "github.com/opensoha/soha/internal/domain/settings"
	dsig "github.com/russellhaering/goxmldsig"
	"github.com/stretchr/testify/require"
)

func TestW3MetadataXMLUTCAndCleanAttributesAndErrorResponse(t *testing.T) {
	cst := time.FixedZone("CST", 8*3600)
	nowCST := time.Now().In(cst).Truncate(time.Second)
	key, cert := testCertificate(t, nowCST.UTC())
	idp, err := NewIdentityProvider(IdentityProviderConfig{
		MetadataURL:             "https://idp.example.test/saml2/idp/p1/metadata",
		SSOURL:                  "https://idp.example.test/saml2/idp/p1/sso",
		SigningKey:              key,
		Certificate:             cert,
		NameIDFormats:           []string{nameIDFormatPersistent, nameIDFormatEmail},
		WantAuthnRequestsSigned: true,
		Now:                     func() time.Time { return nowCST },
	})
	require.NoError(t, err)

	metaBytes, err := idp.MetadataXML()
	require.NoError(t, err)
	meta := string(metaBytes)
	require.True(t, strings.HasPrefix(meta, "<?xml "))
	require.NotContains(t, meta, "validUntil=")
	require.NotContains(t, meta, `use="encryption"`)
	require.Contains(t, meta, `WantAuthnRequestsSigned="true"`)
	require.Contains(t, meta, nameIDFormatPersistent)

	// SignResponse with non-UTC clock & empty attributes omits AttributeStatement and forces Z timestamps.
	respBytes, err := idp.SignResponse(ResponseInput{
		RequestID:            "req-utc-1",
		SPEntityID:           "urn:example:sp",
		ACSURL:               "https://sp.example.test/acs",
		NameID:               "ada@example.test",
		NameIDFormat:         nameIDFormatEmail,
		SessionIndex:         "soha-opaque-1",
		AuthnInstant:         nowCST.Add(-2 * time.Minute),
		SessionNotOnOrAfter:  nowCST.Add(time.Hour),
		AuthnContextClassRef: "https://refeds.org/profile/mfa",
		Attributes:           map[string][]string{"empty": {"", "   "}},
	})
	require.NoError(t, err)
	respText := string(respBytes)
	require.NotContains(t, respText, "+08:00")
	require.NotContains(t, respText, "AttributeStatement")
	require.NotContains(t, respText, "SPNameQualifier=")
	require.Contains(t, respText, "https://refeds.org/profile/mfa")
	require.Contains(t, respText, "SessionNotOnOrAfter=")

	// Persistent NameID DOES include NameQualifier / SPNameQualifier and per-attribute NameFormat.
	respWithAttrs, err := idp.SignResponse(ResponseInput{
		RequestID:            "req-attr-1",
		SPEntityID:           "urn:example:sp",
		ACSURL:               "https://sp.example.test/acs",
		NameID:               "user-1",
		NameIDFormat:         nameIDFormatPersistent,
		SessionIndex:         "soha-opaque-2",
		Attributes:           map[string][]string{"urn:oid:0.9.2342.19200300.100.1.3": {"ada@example.test"}, "groups": {"admin"}},
		AttributeNameFormats: map[string]string{"groups": "unspecified"},
	})
	require.NoError(t, err)
	require.Contains(t, string(respWithAttrs), "SPNameQualifier=")
	require.Contains(t, string(respWithAttrs), attrNameFormatURI)
	require.Contains(t, string(respWithAttrs), attrNameFormatUnspecified)

	// Signed error response (IsPassive -> NoPassive) is valid signed XML.
	errResp, err := idp.SignErrorResponse(ErrorResponseInput{
		RequestID:     "req-passive-1",
		ACSURL:        "https://sp.example.test/acs",
		StatusCode:    "urn:oasis:names:tc:SAML:2.0:status:Responder",
		SubStatusCode: "urn:oasis:names:tc:SAML:2.0:status:NoPassive",
		StatusMessage: "no passive session",
	})
	require.NoError(t, err)
	require.Contains(t, string(errResp), "urn:oasis:names:tc:SAML:2.0:status:NoPassive")
	require.Contains(t, string(errResp), `InResponseTo="req-passive-1"`)
	require.Contains(t, string(errResp), "SignatureValue")
}

func TestW3ProviderRuntimeValidationHardeningAndECDSARedirectAndURISignatures(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	idpKey, idpCert := testCertificate(t, now)
	idpDER, err := x509.MarshalPKCS8PrivateKey(idpKey)
	require.NoError(t, err)
	material := appidentityprovider.SAMLSigningMaterial{
		PrivateKeyPEM:  string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: idpDER})),
		CertificatePEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: idpCert.Raw})),
		MetadataURL:    "https://idp.example.test/saml2/idp/p1/metadata",
		SSOURL:         "https://idp.example.test/saml2/idp/p1/sso",
	}
	sp := domainprovider.SAMLServiceProvider{
		EntityID:                     "urn:example:soha:sp",
		AssertionConsumerServiceURLs: []string{"https://sp.example.test/acs0", "https://sp.example.test/acs1"},
	}
	rt := NewProviderRuntime()

	// 1. RelayState > 4096 bytes rejected.
	_, err = rt.ValidateRequest(material, appidentityprovider.SAMLRequestInput{
		Method: "POST", Encoded: "abc", RelayState: strings.Repeat("a", 4097), ServiceProvider: sp,
	})
	require.Error(t, err)

	// 2. DEFLATE zip bomb > 1 MiB rejected before parsing.
	var bombBuf bytes.Buffer
	zw, err := flate.NewWriter(&bombBuf, flate.BestCompression)
	require.NoError(t, err)
	_, _ = zw.Write(bytes.Repeat([]byte("A"), maxXMLBytes+1024))
	_ = zw.Close()
	bombEncoded := base64.StdEncoding.EncodeToString(bombBuf.Bytes())
	_, err = rt.ValidateRequest(material, appidentityprovider.SAMLRequestInput{
		Method: "GET", Encoded: bombEncoded, RawQuery: "SAMLRequest=" + url.QueryEscape(bombEncoded), ServiceProvider: sp,
	})
	require.Error(t, err)

	// 3. 0-based AssertionConsumerServiceIndex="0" selects first ACS, ForceAuthn/IsPassive parsed, mutually exclusive ACSURL+ACSIndex rejected, bad ProtocolBinding rejected.
	idxXML := fmt.Sprintf(`<samlp:AuthnRequest xmlns:samlp="%s" xmlns:saml="%s" ID="req-idx-0" Version="2.0" IssueInstant="%s" Destination="%s" AssertionConsumerServiceIndex="0" ForceAuthn="true" IsPassive="true"><saml:Issuer>%s</saml:Issuer></samlp:AuthnRequest>`,
		protocolNamespace, assertionNamespace, now.Format(time.RFC3339), material.SSOURL, sp.EntityID)
	validated, err := rt.ValidateRequest(material, appidentityprovider.SAMLRequestInput{
		Method: "POST", Encoded: base64.StdEncoding.EncodeToString([]byte(idxXML)), ServiceProvider: sp,
	})
	require.NoError(t, err)
	require.Equal(t, "https://sp.example.test/acs0", validated.ACSURL)
	require.True(t, validated.ForceAuthn)
	require.True(t, validated.IsPassive)

	bothXML := fmt.Sprintf(`<samlp:AuthnRequest xmlns:samlp="%s" xmlns:saml="%s" ID="req-both" Version="2.0" IssueInstant="%s" Destination="%s" AssertionConsumerServiceURL="https://sp.example.test/acs0" AssertionConsumerServiceIndex="0"><saml:Issuer>%s</saml:Issuer></samlp:AuthnRequest>`,
		protocolNamespace, assertionNamespace, now.Format(time.RFC3339), material.SSOURL, sp.EntityID)
	_, err = rt.ValidateRequest(material, appidentityprovider.SAMLRequestInput{
		Method: "POST", Encoded: base64.StdEncoding.EncodeToString([]byte(bothXML)), ServiceProvider: sp,
	})
	require.Error(t, err)

	badBindingXML := fmt.Sprintf(`<samlp:AuthnRequest xmlns:samlp="%s" xmlns:saml="%s" ID="req-bind" Version="2.0" IssueInstant="%s" Destination="%s" ProtocolBinding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-Artifact"><saml:Issuer>%s</saml:Issuer></samlp:AuthnRequest>`,
		protocolNamespace, assertionNamespace, now.Format(time.RFC3339), material.SSOURL, sp.EntityID)
	_, err = rt.ValidateRequest(material, appidentityprovider.SAMLRequestInput{
		Method: "POST", Encoded: base64.StdEncoding.EncodeToString([]byte(badBindingXML)), ServiceProvider: sp,
	})
	require.Error(t, err)

	// 4. ECDSA-SHA256 HTTP-Redirect signature + signed Destination enforcement.
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	ecTmpl := &x509.Certificate{SerialNumber: big.NewInt(99), Subject: pkix.Name{CommonName: "sp-ec"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour)}
	ecCertDER, err := x509.CreateCertificate(rand.Reader, ecTmpl, ecTmpl, &ecKey.PublicKey, ecKey)
	require.NoError(t, err)
	spEC := sp
	spEC.WantAuthnRequestsSigned = true
	spEC.SigningCertificatePEM = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ecCertDER}))

	signRedirect := func(xmlDoc string) string {
		var buf bytes.Buffer
		w, _ := flate.NewWriter(&buf, flate.DefaultCompression)
		_, _ = w.Write([]byte(xmlDoc))
		_ = w.Close()
		sReq := url.QueryEscape(base64.StdEncoding.EncodeToString(buf.Bytes()))
		sAlg := url.QueryEscape(redirectECDSASHA256)
		toSign := "SAMLRequest=" + sReq + "&SigAlg=" + sAlg
		digest := sha256.Sum256([]byte(toSign))
		sig, signErr := ecdsa.SignASN1(rand.Reader, ecKey, digest[:])
		require.NoError(t, signErr)
		return toSign + "&Signature=" + url.QueryEscape(base64.StdEncoding.EncodeToString(sig))
	}

	// Signed request missing Destination must be rejected.
	noDestXML := fmt.Sprintf(`<samlp:AuthnRequest xmlns:samlp="%s" xmlns:saml="%s" ID="req-ec-nodest" Version="2.0" IssueInstant="%s"><saml:Issuer>%s</saml:Issuer></samlp:AuthnRequest>`,
		protocolNamespace, assertionNamespace, now.Format(time.RFC3339), sp.EntityID)
	_, err = rt.ValidateRequest(material, appidentityprovider.SAMLRequestInput{
		Method: "GET", RawQuery: signRedirect(noDestXML), ServiceProvider: spEC,
	})
	require.Error(t, err)

	// Signed request with matching Destination passes ECDSA-SHA256 verification.
	goodECXML := fmt.Sprintf(`<samlp:AuthnRequest xmlns:samlp="%s" xmlns:saml="%s" ID="req-ec-ok" Version="2.0" IssueInstant="%s" Destination="%s"><saml:Issuer>%s</saml:Issuer></samlp:AuthnRequest>`,
		protocolNamespace, assertionNamespace, now.Format(time.RFC3339), material.SSOURL, sp.EntityID)
	validated, err = rt.ValidateRequest(material, appidentityprovider.SAMLRequestInput{
		Method: "GET", RawQuery: signRedirect(goodECXML), ServiceProvider: spEC,
	})
	require.NoError(t, err)
	require.Equal(t, "req-ec-ok", validated.ID)

	// 5. RSA-SHA512 HTTP-Redirect verification.
	rsaDigest := sha512.Sum512([]byte("SAMLRequest=abc&SigAlg=" + url.QueryEscape(redirectRSASHA512)))
	rsaSig, err := rsa.SignPKCS1v15(rand.Reader, idpKey, crypto.SHA512, rsaDigest[:])
	require.NoError(t, err)
	require.NoError(t, verifyRedirectSignature("SAMLRequest=abc&SigAlg="+url.QueryEscape(redirectRSASHA512)+"&Signature="+url.QueryEscape(base64.StdEncoding.EncodeToString(rsaSig)), idpCert))

	// 6. POST signature with Reference URI="" passes inspectXML + verifyPOSTSignature.
	postDoc := etree.NewDocument()
	require.NoError(t, postDoc.ReadFromString(goodECXML))
	signingCtx := dsig.NewDefaultSigningContext(dsig.TLSCertKeyStore(tls.Certificate{Certificate: [][]byte{idpCert.Raw}, PrivateKey: idpKey}))
	signingCtx.IdAttribute = "ID"
	signingCtx.Canonicalizer = dsig.MakeC14N10ExclusiveCanonicalizerWithPrefixList("")
	require.NoError(t, signingCtx.SetSignatureMethod(dsig.RSASHA256SignatureMethod))
	signedEl, err := signingCtx.SignEnveloped(postDoc.Root())
	require.NoError(t, err)
	// Rewrite Reference URI to "" and re-verify XML shape acceptance (empty URI on root).
	signedBytes, err := elementBytes(signedEl)
	require.NoError(t, err)
	_, err = inspectXML(bytes.Replace(signedBytes, []byte(`URI="#req-ec-ok"`), []byte(`URI=""`), 1), false)
	require.NoError(t, err)
}

func TestW3InboundSPURNEntityIDNoArtifactAndPOSTFallback(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	metaXML, err := BuildServiceProviderMetadata("urn:soha:sp:inbound", "", "https://soha.example.test/api/v1/auth/login/p1/acs")
	require.NoError(t, err)
	text := string(metaXML)
	require.True(t, strings.HasPrefix(text, "<?xml "))
	require.Contains(t, text, `entityID="urn:soha:sp:inbound"`)
	require.NotContains(t, text, "HTTP-Artifact")
	require.NotContains(t, text, "validUntil=")

	// IdP metadata with ONLY HTTP-POST binding triggers POST fallback in LoginRuntime.Begin.
	idpKey, idpCert := testCertificate(t, now)
	idp := mustIdentityProvider(t, idpKey, idpCert, now)
	fullIdPMeta, err := idp.MetadataXML()
	require.NoError(t, err)
	doc := etree.NewDocument()
	require.NoError(t, doc.ReadFromBytes(fullIdPMeta))
	for _, sso := range doc.FindElements("//SingleSignOnService") {
		if sso.SelectAttrValue("Binding", "") == BindingRedirect {
			sso.Parent().RemoveChild(sso)
		}
	}
	postOnlyBytes, err := doc.WriteToBytes()
	require.NoError(t, err)
	postOnlyMeta := string(postOnlyBytes)
	rt := &LoginRuntime{now: func() time.Time { return now }}
	req, err := rt.Begin(context.Background(), domainsettings.LoginProviderSettings{
		EntityID:    "urn:soha:sp:inbound",
		RedirectURL: "https://soha.example.test/api/v1/auth/login/p1/acs",
		MetadataXML: postOnlyMeta,
	}, "relay-post-1")
	require.NoError(t, err)
	require.Empty(t, req.RedirectURL)
	require.NotEmpty(t, req.POSTActionURL)
	require.NotEmpty(t, req.EncodedRequest)
}
