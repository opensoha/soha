package registry

import (
	"context"
	"testing"
	"time"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainregistry "github.com/opensoha/soha/internal/domain/registry"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/keyring"
	"github.com/opensoha/soha/internal/platform/secretcrypto"
	"github.com/stretchr/testify/require"
)

type helmConnStubRepo struct {
	items []domainregistry.Connection
}

func (r helmConnStubRepo) List(context.Context, int) ([]domainregistry.Connection, error) {
	return r.items, nil
}
func (r helmConnStubRepo) GetByID(_ context.Context, id string) (domainregistry.Connection, error) {
	for _, item := range r.items {
		if item.ID == id {
			return item, nil
		}
	}
	return domainregistry.Connection{}, apperrors.ErrNotFound
}
func (r helmConnStubRepo) Create(context.Context, domainregistry.Connection) (domainregistry.Connection, error) {
	return domainregistry.Connection{}, nil
}
func (r helmConnStubRepo) Update(context.Context, string, domainregistry.Connection) (domainregistry.Connection, error) {
	return domainregistry.Connection{}, nil
}
func (r helmConnStubRepo) Delete(context.Context, string) error { return nil }

func TestResolveHelmCredentialsHostCheck(t *testing.T) {
	key, err := keyring.NewKey("k1", "helm-connection-test-key", time.Now().Add(-time.Hour), nil)
	require.NoError(t, err)
	ring, err := keyring.New(key, nil)
	require.NoError(t, err)
	enc, err := secretcrypto.EncryptStringWithKeyring(ring, "top-secret")
	require.NoError(t, err)
	svc := New(helmConnStubRepo{items: []domainregistry.Connection{{
		ID: "harbor", Endpoint: "https://registry.example.test", Username: "robot", Secret: enc,
		Metadata: map[string]any{"caCertificate": "PEM-CA"},
	}}}, appaccess.NewPermissionResolver(registryRoleReader{"reader": {appaccess.PermDeliveryRegistriesView}}), WithCredentialEncryptionKeys(ring))
	principal := domainidentity.Principal{UserID: "u1", Roles: []string{"reader"}}

	creds, err := svc.ResolveHelmCredentials(t.Context(), principal, "harbor", "oci://registry.example.test/team")
	require.NoError(t, err)
	require.Equal(t, "robot", creds["CHART_USERNAME"])
	require.Equal(t, "top-secret", creds["CHART_PASSWORD"])
	require.Equal(t, "PEM-CA", creds["CHART_CA_CERT"])

	// Cross-host reuse is denied.
	_, err = svc.ResolveHelmCredentials(t.Context(), principal, "harbor", "https://evil.example.test/charts")
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)

	// Port mismatch is denied.
	_, err = svc.ResolveHelmCredentials(t.Context(), principal, "harbor", "https://registry.example.test:8443/charts")
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)

	// Explicit matching default port passes.
	_, err = svc.ResolveHelmCredentials(t.Context(), principal, "harbor", "oci://registry.example.test:443/team")
	require.NoError(t, err)

	// Plaintext HTTP against TLS connection is denied.
	_, err = svc.ResolveHelmCredentials(t.Context(), principal, "harbor", "http://registry.example.test/charts")
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)

	// Missing connection ID returns ErrNotFound.
	_, err = svc.ResolveHelmCredentials(t.Context(), principal, "missing", "https://registry.example.test/charts")
	require.ErrorIs(t, err, apperrors.ErrNotFound)

	// Userinfo in repo URL is rejected.
	_, err = svc.ResolveHelmCredentials(t.Context(), principal, "harbor", "https://user@registry.example.test/charts")
	require.ErrorIs(t, err, apperrors.ErrInvalidArgument)
}
