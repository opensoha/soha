package settings

import (
	"testing"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	domainsettings "github.com/opensoha/soha/internal/domain/settings"
)

func TestW3SAMLProviderFromContractUsesLoginCallbackAndPreservesNonContractFields(t *testing.T) {
	created := samlProviderFromContract("saml-1", sohaapi.SAMLLoginSourceInput{
		Name:           "Corp SAML",
		Status:         sohaapi.IdentityResourceStatusActive,
		EntityID:       "urn:soha:sp:corp",
		AcsURL:         "https://soha.example/api/v1/auth/login/saml-1/acs",
		IdpMetadataURL: "https://idp.example/metadata",
	})
	if created.FrontendRedirectURL != "/login/callback" {
		t.Fatalf("FrontendRedirectURL = %q, want /login/callback", created.FrontendRedirectURL)
	}

	existing := domainsettings.LoginProviderSettings{
		ID:                  "saml-1",
		Type:                "saml",
		IconURL:             "/icons/corp.svg",
		FrontendRedirectURL: "/custom/callback",
		DefaultRoles:        []string{"member"},
		PhoneField:          "phone",
		AvatarField:         "avatar",
		SyncRolesOnLogin:    true,
		SyncOrgsOnLogin:     true,
		RoleSyncMode:        "replace_external",
		OrgSyncMode:         "append",
	}
	preserveSAMLNonContractFields(&created, existing)
	if created.IconURL != "/icons/corp.svg" || created.FrontendRedirectURL != "/custom/callback" ||
		len(created.DefaultRoles) != 1 || !created.SyncRolesOnLogin || created.RoleSyncMode != "replace_external" {
		t.Fatalf("non-contract fields were not preserved: %+v", created)
	}
}
