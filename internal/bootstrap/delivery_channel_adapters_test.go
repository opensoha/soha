package bootstrap

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	appdelivery "github.com/opensoha/soha/internal/application/delivery"
	appsecret "github.com/opensoha/soha/internal/application/secret"
	appsoftware "github.com/opensoha/soha/internal/application/software"
	domainapphosting "github.com/opensoha/soha/internal/domain/apphosting"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainoperation "github.com/opensoha/soha/internal/domain/operation"
	domainsecret "github.com/opensoha/soha/internal/domain/secret"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/keyring"
	"github.com/opensoha/soha/internal/platform/secretcrypto"
	"github.com/stretchr/testify/require"
)

type channelSoftwareUploadFunc func(context.Context, domainidentity.Principal, appsoftware.UploadInput, io.Reader) (appsoftware.Package, error)

func (f channelSoftwareUploadFunc) Upload(ctx context.Context, p domainidentity.Principal, input appsoftware.UploadInput, content io.Reader) (appsoftware.Package, error) {
	return f(ctx, p, input, content)
}

func (f channelSoftwareUploadFunc) Delete(context.Context, domainidentity.Principal, string) error {
	return nil
}

type channelSoftwareServiceStub struct {
	upload func(context.Context, domainidentity.Principal, appsoftware.UploadInput, io.Reader) (appsoftware.Package, error)
	del    func(context.Context, domainidentity.Principal, string) error
}

func (s channelSoftwareServiceStub) Upload(ctx context.Context, p domainidentity.Principal, input appsoftware.UploadInput, content io.Reader) (appsoftware.Package, error) {
	return s.upload(ctx, p, input, content)
}

func (s channelSoftwareServiceStub) Delete(ctx context.Context, p domainidentity.Principal, id string) error {
	return s.del(ctx, p, id)
}

func TestDeliveryChannelSoftwareAdapterDelete(t *testing.T) {
	var deletedID string
	adapter := deliveryChannelSoftwareAdapter{service: channelSoftwareServiceStub{
		del: func(_ context.Context, _ domainidentity.Principal, id string) error {
			deletedID = id
			return nil
		},
	}}
	require.NoError(t, adapter.DeletePackage(t.Context(), domainidentity.Principal{UserID: "ops"}, "pkg-123"))
	require.Equal(t, "pkg-123", deletedID)
}

func TestDeliveryChannelSoftwareAdapter(t *testing.T) {
	request := appdelivery.ChannelSoftwareUploadRequest{
		StorageIntegrationID: "storage", SoftwareID: "desktop", Name: "Desktop", Description: "release notes",
		Publisher: "Publisher", Category: "tools", Visibility: "workspace", Version: "1.0.0", Platform: "linux", Arch: "amd64", FileName: "app.deb",
	}
	principal := domainidentity.Principal{UserID: "publisher"}
	for _, tc := range []struct {
		name string
		err  error
	}{{"maps upload receipt", nil}, {"preserves upload authorization error", apperrors.ErrAccessDenied}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			called := false
			adapter := deliveryChannelSoftwareAdapter{service: channelSoftwareUploadFunc(func(gotCtx context.Context, p domainidentity.Principal, input appsoftware.UploadInput, content io.Reader) (appsoftware.Package, error) {
				called = true
				require.Equal(t, ctx, gotCtx)
				require.Equal(t, principal, p)
				require.Equal(t, appsoftware.UploadInput{
					StorageIntegrationID: "storage", SoftwareID: "desktop", Name: "Desktop", Description: "release notes",
					Publisher: "Publisher", Category: "tools", Visibility: "workspace", Version: "1.0.0", Platform: "linux", Arch: "amd64", FileName: "app.deb",
				}, input)
				payload, err := io.ReadAll(content)
				require.NoError(t, err)
				require.Equal(t, "package bytes", string(payload))
				return appsoftware.Package{ID: "pkg", DownloadPath: "/software/packages/pkg/download", SHA256: "digest"}, tc.err
			})}
			receipt, err := adapter.PublishFile(ctx, principal, request, strings.NewReader("package bytes"))
			require.True(t, called)
			require.ErrorIs(t, err, tc.err)
			if tc.err != nil {
				require.Empty(t, receipt)
				return
			}
			require.Equal(t, appdelivery.ChannelSoftwareUploadReceipt{PackageID: "pkg", DownloadPath: "/software/packages/pkg/download", SHA256: "digest"}, receipt)
		})
	}
}

type channelHostedAppServiceStub struct {
	get      func(context.Context, domainidentity.Principal, string) (sohaapi.HostedApp, error)
	upload   func(context.Context, domainidentity.Principal, string, domainapphosting.UploadRevisionInput, io.Reader) (sohaapi.HostedAppDeploymentReceipt, error)
	listRevs func(context.Context, domainidentity.Principal, string, int, int) (sohaapi.HostedAppRevisionList, error)
	rollback func(context.Context, domainidentity.Principal, string, sohaapi.HostedAppRollbackRequest) (sohaapi.HostedAppDeploymentReceipt, error)
}

func (s channelHostedAppServiceStub) GetApp(ctx context.Context, p domainidentity.Principal, appID string) (sohaapi.HostedApp, error) {
	return s.get(ctx, p, appID)
}

func (s channelHostedAppServiceStub) UploadRevision(ctx context.Context, p domainidentity.Principal, appID string, input domainapphosting.UploadRevisionInput, content io.Reader) (sohaapi.HostedAppDeploymentReceipt, error) {
	return s.upload(ctx, p, appID, input, content)
}

func (s channelHostedAppServiceStub) ListRevisions(ctx context.Context, p domainidentity.Principal, appID string, limit, offset int) (sohaapi.HostedAppRevisionList, error) {
	if s.listRevs != nil {
		return s.listRevs(ctx, p, appID, limit, offset)
	}
	return sohaapi.HostedAppRevisionList{}, nil
}

func (s channelHostedAppServiceStub) Rollback(ctx context.Context, p domainidentity.Principal, appID string, req sohaapi.HostedAppRollbackRequest) (sohaapi.HostedAppDeploymentReceipt, error) {
	if s.rollback != nil {
		return s.rollback(ctx, p, appID, req)
	}
	return sohaapi.HostedAppDeploymentReceipt{}, nil
}

func TestDeliveryChannelAppHostingAdapterRevert(t *testing.T) {
	var rolledBackTo string
	adapter := deliveryChannelAppHostingAdapter{service: channelHostedAppServiceStub{
		get: func(context.Context, domainidentity.Principal, string) (sohaapi.HostedApp, error) {
			return sohaapi.HostedApp{ID: "hosted-app", ActiveRevisionID: "rev-2", Kind: sohaapi.HostedAppKindStatic}, nil
		},
		listRevs: func(context.Context, domainidentity.Principal, string, int, int) (sohaapi.HostedAppRevisionList, error) {
			return sohaapi.HostedAppRevisionList{Items: []sohaapi.HostedAppRevision{
				{ID: "rev-2", Status: sohaapi.HostedAppRevisionStatusReady},
				{ID: "rev-1", Status: sohaapi.HostedAppRevisionStatusReady},
			}}, nil
		},
		rollback: func(_ context.Context, _ domainidentity.Principal, _ string, req sohaapi.HostedAppRollbackRequest) (sohaapi.HostedAppDeploymentReceipt, error) {
			rolledBackTo = req.TargetRevisionID
			return sohaapi.HostedAppDeploymentReceipt{}, nil
		},
	}}
	reverted, err := adapter.RevertStaticRevision(t.Context(), domainidentity.Principal{UserID: "ops"}, "hosted-app", "rev-2", "withdraw")
	require.NoError(t, err)
	require.Equal(t, "rev-1", reverted)
	require.Equal(t, "rev-1", rolledBackTo)

	// Already superseded revision is a no-op.
	rolledBackTo = ""
	reverted, err = adapter.RevertStaticRevision(t.Context(), domainidentity.Principal{UserID: "ops"}, "hosted-app", "rev-0", "withdraw")
	require.NoError(t, err)
	require.Empty(t, reverted)
	require.Empty(t, rolledBackTo)
}

func TestDeliveryChannelAppHostingAdapter(t *testing.T) {
	principal := domainidentity.Principal{UserID: "publisher"}
	for _, tc := range []struct {
		name                       string
		kind                       sohaapi.HostedAppKind
		getErr, uploadErr, wantErr error
		wantUpload                 bool
	}{
		{"publishes static bundle", sohaapi.HostedAppKindStatic, nil, nil, nil, true},
		{"rejects dynamic destination", sohaapi.HostedAppKindDynamic, nil, nil, apperrors.ErrUnsupportedOperation, false},
		{"propagates app authorization", "", apperrors.ErrAccessDenied, nil, apperrors.ErrAccessDenied, false},
		{"propagates revision error", sohaapi.HostedAppKindStatic, nil, apperrors.ErrConflict, apperrors.ErrConflict, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			var read, uploaded bool
			adapter := deliveryChannelAppHostingAdapter{service: channelHostedAppServiceStub{
				get: func(gotCtx context.Context, p domainidentity.Principal, appID string) (sohaapi.HostedApp, error) {
					read = true
					require.Equal(t, ctx, gotCtx)
					require.Equal(t, principal, p)
					require.Equal(t, "hosted-app", appID)
					return sohaapi.HostedApp{Kind: tc.kind}, tc.getErr
				},
				upload: func(gotCtx context.Context, p domainidentity.Principal, appID string, input domainapphosting.UploadRevisionInput, content io.Reader) (sohaapi.HostedAppDeploymentReceipt, error) {
					uploaded = true
					require.True(t, read)
					require.Equal(t, ctx, gotCtx)
					require.Equal(t, principal, p)
					require.Equal(t, "hosted-app", appID)
					require.Equal(t, domainapphosting.UploadRevisionInput{Description: "release notes"}, input)
					body, err := io.ReadAll(content)
					require.NoError(t, err)
					require.Equal(t, "static zip bytes", string(body))
					return sohaapi.HostedAppDeploymentReceipt{
						App: sohaapi.HostedApp{URL: "https://preview.example.test/"}, Revision: sohaapi.HostedAppRevision{ID: "revision"},
					}, tc.uploadErr
				},
			}}
			receipt, err := adapter.PublishStaticBundle(ctx, principal, "hosted-app", "bundle.zip", "v1", "release notes", strings.NewReader("static zip bytes"))
			require.True(t, read)
			require.Equal(t, tc.wantUpload, uploaded)
			require.ErrorIs(t, err, tc.wantErr)
			if tc.wantErr != nil {
				require.Empty(t, receipt)
				return
			}
			require.Equal(t, appdelivery.ChannelAppHostingPublishReceipt{RevisionID: "revision", PreviewURL: "https://preview.example.test/"}, receipt)
		})
	}
}

type deliveryChannelSecretRepoStub struct {
	appsecret.Repository
	item     domainsecret.Secret
	versions map[int]domainsecret.Version
}

func (r *deliveryChannelSecretRepoStub) Get(_ context.Context, id string) (domainsecret.Secret, error) {
	if id != r.item.ID {
		return domainsecret.Secret{}, apperrors.ErrNotFound
	}
	return r.item, nil
}

func (r *deliveryChannelSecretRepoStub) GetVersion(_ context.Context, id string, version int) (domainsecret.Version, error) {
	item, ok := r.versions[version]
	if id != r.item.ID || !ok {
		return domainsecret.Version{}, apperrors.ErrNotFound
	}
	return item, nil
}

type channelSecretAuditStub struct{}

func (channelSecretAuditStub) Record(context.Context, domainaudit.Entry) error { return nil }

type channelSecretOperationStub struct{}

func (channelSecretOperationStub) Record(context.Context, domainoperation.Entry) error { return nil }

type channelVaultReadFunc func(context.Context, domainsecret.VaultKV2Reference) (string, error)

func (f channelVaultReadFunc) Read(ctx context.Context, ref domainsecret.VaultKV2Reference) (string, error) {
	return f(ctx, ref)
}

func newDeliveryChannelSecretFixture(t *testing.T, vault appsecret.VaultKV2Reader) (deliveryChannelSecretAdapter, *deliveryChannelSecretRepoStub) {
	t.Helper()
	key, err := keyring.NewKey("channel-test", "delivery-channel-test-encryption-key", time.Now(), nil)
	require.NoError(t, err)
	keys, err := keyring.New(key, nil)
	require.NoError(t, err)
	makeVersion := func(number int, value string) domainsecret.Version {
		ciphertext, err := secretcrypto.EncryptStringWithKeyring(keys, value)
		require.NoError(t, err)
		return domainsecret.Version{SecretID: "webhook", Version: number, Kind: domainsecret.KindOpaque, SourceType: domainsecret.SourceLocal, Ciphertext: ciphertext, Status: domainsecret.VersionActive}
	}
	repo := &deliveryChannelSecretRepoStub{
		item: domainsecret.Secret{
			ID: "webhook", ScopeType: domainsecret.ScopeProject, ScopeID: "desktop", Status: domainsecret.StatusActive, CurrentVersion: 2,
			Bindings: []domainsecret.Binding{{TargetType: "capability", TargetRef: deliveryChannelSecretCapability}},
		},
		versions: map[int]domainsecret.Version{1: makeVersion(1, "older signing secret"), 2: makeVersion(2, "current signing secret")},
	}
	permissions := appaccess.NewPermissionResolver(connectorRuntimeRoleReader{matrix: map[string][]string{"publisher": {appaccess.PermSecretUse}}})
	service, err := appsecret.New(repo, permissions, channelSecretAuditStub{}, channelSecretOperationStub{}, keys, vault)
	require.NoError(t, err)
	return deliveryChannelSecretAdapter{service: service, repo: repo, keys: keys, vault: vault}, repo
}

func TestDeliveryChannelSecretAdapterResolvesAuthorizedCallerAndStoredReference(t *testing.T) {
	adapter, _ := newDeliveryChannelSecretFixture(t, nil)
	allowed := domainidentity.Principal{UserID: "operator", Roles: []string{"publisher"}, Projects: []string{"desktop"}}
	for _, tc := range []struct {
		name, ref, expected string
		principal           domainidentity.Principal
		wantErr             error
	}{
		{"authorized actor with bare ID", "webhook", "current signing secret", allowed, nil},
		{"authorized actor with pinned URI", "soha://secrets/webhook/versions/1", "older signing secret", allowed, nil},
		{"signed callback uses current version", "soha://secrets/webhook", "current signing secret", domainidentity.Principal{}, nil},
		{"signed callback uses pinned version", "soha://secrets/webhook/versions/1", "older signing secret", domainidentity.Principal{}, nil},
		{"wrong project scope", "webhook", "", domainidentity.Principal{UserID: "other", Roles: []string{"publisher"}}, apperrors.ErrNotFound},
		{"missing use permission", "webhook", "", domainidentity.Principal{UserID: "other", Projects: []string{"desktop"}}, apperrors.ErrAccessDenied},
		{"malformed URI", "http://secrets/webhook", "", allowed, apperrors.ErrInvalidArgument},
		{"out of range version", "soha://secrets/webhook/versions/99999999999999999999999999", "", domainidentity.Principal{}, apperrors.ErrInvalidArgument},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value, err := adapter.ResolveChannelSecret(t.Context(), tc.principal, tc.ref)
			require.ErrorIs(t, err, tc.wantErr)
			require.Equal(t, tc.expected, value)
		})
	}
}

func TestDeliveryChannelSecretAdapterRejectsUnavailableStoredSecrets(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*deliveryChannelSecretRepoStub)
	}{
		{"wrong capability", func(repo *deliveryChannelSecretRepoStub) { repo.item.Bindings[0].TargetRef = "other-capability" }},
		{"disabled secret", func(repo *deliveryChannelSecretRepoStub) { repo.item.Status = domainsecret.StatusDisabled }},
		{"revoked version", func(repo *deliveryChannelSecretRepoStub) {
			version := repo.versions[2]
			version.Status = domainsecret.VersionRevoked
			repo.versions[2] = version
		}},
		{"unencrypted version", func(repo *deliveryChannelSecretRepoStub) {
			version := repo.versions[2]
			version.Ciphertext = "unexpected-plaintext"
			repo.versions[2] = version
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			adapter, repo := newDeliveryChannelSecretFixture(t, nil)
			tc.mutate(repo)
			value, err := adapter.ResolveChannelSecret(t.Context(), domainidentity.Principal{}, "webhook")
			require.ErrorIs(t, err, apperrors.ErrNotFound)
			require.Empty(t, value)
			require.NotContains(t, err.Error(), "unexpected-plaintext")
		})
	}
}

func TestDeliveryChannelSecretAdapterStoredVault(t *testing.T) {
	ref := domainsecret.VaultKV2Reference{Mount: "secrets", Path: "delivery/webhook", Key: "value", Version: 5}
	vaultErr := errors.New("internal Vault failure")
	adapter, repo := newDeliveryChannelSecretFixture(t, channelVaultReadFunc(func(_ context.Context, got domainsecret.VaultKV2Reference) (string, error) {
		require.Equal(t, ref, got)
		return "vault signing secret", nil
	}))
	repo.versions[2] = domainsecret.Version{Status: domainsecret.VersionActive, SourceType: domainsecret.SourceVaultKV2, VaultKV2: &ref}
	value, err := adapter.ResolveChannelSecret(t.Context(), domainidentity.Principal{}, "webhook")
	require.NoError(t, err)
	require.Equal(t, "vault signing secret", value)
	adapter.vault = channelVaultReadFunc(func(context.Context, domainsecret.VaultKV2Reference) (string, error) { return "", vaultErr })
	value, err = adapter.ResolveChannelSecret(t.Context(), domainidentity.Principal{}, "webhook")
	require.ErrorIs(t, err, apperrors.ErrNotFound)
	require.Empty(t, value)
	require.NotContains(t, err.Error(), vaultErr.Error())
}
