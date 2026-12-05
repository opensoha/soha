package identity

import (
	"context"
	"strings"
	"testing"
	"time"

	domainsettings "github.com/opensoha/soha/internal/domain/settings"
)

type samlMetadataRuntimeStub struct {
	samlRuntimeStub
	metadata []byte
}

func (s samlMetadataRuntimeStub) Metadata(context.Context, domainsettings.LoginProviderSettings) ([]byte, error) {
	return s.metadata, nil
}

func TestW3InboundSAMLDisabledMetadataUserIDFieldAndPostBinding(t *testing.T) {
	store := newLoginMappingUserRepo()
	disabledProvider := domainsettings.LoginProviderSettings{
		ID:          "saml-disabled",
		Type:        "saml",
		Enabled:     false,
		EntityID:    "urn:soha:sp:disabled",
		RedirectURL: "https://soha.example/api/v1/auth/login/saml-disabled/acs",
		UserIDField: "employeeNumber",
		EmailField:  "mail",
	}
	postProvider := domainsettings.LoginProviderSettings{
		ID:          "saml-post-only",
		Type:        "saml",
		Enabled:     true,
		EntityID:    "urn:soha:sp:post",
		RedirectURL: "https://soha.example/api/v1/auth/login/saml-post-only/acs",
	}
	deps := testDependenciesWithUserStore(store)
	deps.Settings = loginProviderSettingsStub{providers: map[string]domainsettings.LoginProviderSettings{
		disabledProvider.ID: disabledProvider,
		postProvider.ID:     postProvider,
	}}
	deps.SAML = samlMetadataRuntimeStub{
		samlRuntimeStub: samlRuntimeStub{
			request: SAMLAuthnRequest{
				ID:             "req-post-1",
				POSTActionURL:  "https://idp.example.test/sso/post",
				EncodedRequest: "PHNhbWxwOkF1dGhuUmVxdWVzdC8+",
				RelayState:     "custom-relay",
			},
		},
		metadata: []byte("<EntityDescriptor/>"),
	}
	service, err := New(deps)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Disabled SAML login source allows SP metadata download (no config deadlock).
	meta, err := service.SAMLMetadata(context.Background(), disabledProvider.ID)
	if err != nil || string(meta) != "<EntityDescriptor/>" {
		t.Fatalf("SAMLMetadata(disabled) = %q, %v", string(meta), err)
	}

	// 2. samlProfile honors configured UserIDField over NameID Subject.
	profile := samlProfile(disabledProvider, SAMLAssertion{
		ID:      "a-1",
		Subject: "transient-sub",
		Attributes: map[string][]string{
			"employeeNumber": {"emp-42"},
			"mail":           {"emp42@example.com"},
		},
	})
	if profile.ID != "emp-42" || profile.Email != "emp42@example.com" {
		t.Fatalf("samlProfile = %+v", profile)
	}

	// 3. HTTP-POST IdP binding returns post_token URL and single-use ConsumeSAMLPostLoginForm.
	startURL, err := service.BeginProviderLogin(context.Background(), postProvider.ID, "/portal")
	if err != nil || !strings.Contains(startURL, "/api/v1/auth/login/saml-post-only/start?post_token=") {
		t.Fatalf("POST-only BeginProviderLogin = %q, %v", startURL, err)
	}
	_, postToken, _ := strings.Cut(startURL, "post_token=")
	form, err := service.ConsumeSAMLPostLoginForm(context.Background(), postProvider.ID, postToken)
	if err != nil || form.ActionURL != "https://idp.example.test/sso/post" || form.EncodedRequest == "" {
		t.Fatalf("ConsumeSAMLPostLoginForm = %+v, %v", form, err)
	}
	if _, err := service.ConsumeSAMLPostLoginForm(context.Background(), postProvider.ID, postToken); err == nil {
		t.Fatal("replayed post_token must fail")
	}

	// 4. samlAssertionReplayExpiry clamps NotOnOrAfter to [10m, 24h].
	now := time.Now().UTC()
	if exp := samlAssertionReplayExpiry(now.Add(2*time.Minute), now); exp.Sub(now) < 10*time.Minute {
		t.Fatalf("too-short replay expiry: %v", exp.Sub(now))
	}
	if exp := samlAssertionReplayExpiry(now.Add(72*time.Hour), now); exp.Sub(now) > 24*time.Hour {
		t.Fatalf("too-long replay expiry: %v", exp.Sub(now))
	}
}
