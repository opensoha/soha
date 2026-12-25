package bootstrap

import (
	"context"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appdelivery "github.com/opensoha/soha/internal/application/delivery"
	appsecret "github.com/opensoha/soha/internal/application/secret"
	appsoftware "github.com/opensoha/soha/internal/application/software"
	domainapphosting "github.com/opensoha/soha/internal/domain/apphosting"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainsecret "github.com/opensoha/soha/internal/domain/secret"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/keyring"
	"github.com/opensoha/soha/internal/platform/secretcrypto"
)

type deliveryChannelSoftwareAdapter struct {
	service interface {
		Upload(context.Context, domainidentity.Principal, appsoftware.UploadInput, io.Reader) (appsoftware.Package, error)
		Delete(context.Context, domainidentity.Principal, string) error
	}
}

func (a deliveryChannelSoftwareAdapter) PublishFile(ctx context.Context, principal domainidentity.Principal, req appdelivery.ChannelSoftwareUploadRequest, content io.Reader) (appdelivery.ChannelSoftwareUploadReceipt, error) {
	pkg, err := a.service.Upload(ctx, principal, appsoftware.UploadInput{
		StorageIntegrationID: req.StorageIntegrationID, SoftwareID: req.SoftwareID, Name: req.Name, Description: req.Description,
		Publisher: req.Publisher, Category: req.Category, Visibility: req.Visibility, Version: req.Version,
		Platform: req.Platform, Arch: req.Arch, FileName: req.FileName,
	}, content)
	if err != nil {
		return appdelivery.ChannelSoftwareUploadReceipt{}, err
	}
	return appdelivery.ChannelSoftwareUploadReceipt{PackageID: pkg.ID, DownloadPath: pkg.DownloadPath, SHA256: pkg.SHA256}, nil
}

func (a deliveryChannelSoftwareAdapter) DeletePackage(ctx context.Context, principal domainidentity.Principal, packageID string) error {
	return a.service.Delete(ctx, principal, packageID)
}

type deliveryChannelAppHostingAdapter struct {
	service interface {
		GetApp(context.Context, domainidentity.Principal, string) (sohaapi.HostedApp, error)
		UploadRevision(context.Context, domainidentity.Principal, string, domainapphosting.UploadRevisionInput, io.Reader) (sohaapi.HostedAppDeploymentReceipt, error)
		ListRevisions(context.Context, domainidentity.Principal, string, int, int) (sohaapi.HostedAppRevisionList, error)
		Rollback(context.Context, domainidentity.Principal, string, sohaapi.HostedAppRollbackRequest) (sohaapi.HostedAppDeploymentReceipt, error)
	}
}

func (a deliveryChannelAppHostingAdapter) PublishStaticBundle(ctx context.Context, principal domainidentity.Principal, appID, _, _, releaseNotes string, content io.Reader) (appdelivery.ChannelAppHostingPublishReceipt, error) {
	app, err := a.service.GetApp(ctx, principal, appID)
	if err != nil {
		return appdelivery.ChannelAppHostingPublishReceipt{}, err
	}
	if app.Kind != sohaapi.HostedAppKindStatic {
		return appdelivery.ChannelAppHostingPublishReceipt{}, apperrors.ErrUnsupportedOperation
	}
	receipt, err := a.service.UploadRevision(ctx, principal, appID, domainapphosting.UploadRevisionInput{Description: releaseNotes}, content)
	if err != nil {
		return appdelivery.ChannelAppHostingPublishReceipt{}, err
	}
	return appdelivery.ChannelAppHostingPublishReceipt{RevisionID: receipt.Revision.ID, PreviewURL: receipt.App.URL}, nil
}

func (a deliveryChannelAppHostingAdapter) RevertStaticRevision(ctx context.Context, principal domainidentity.Principal, appID, withdrawnRevisionID, reason string) (string, error) {
	app, err := a.service.GetApp(ctx, principal, appID)
	if err != nil {
		return "", err
	}
	if app.ActiveRevisionID != withdrawnRevisionID {
		return "", nil
	}
	revisions, err := a.service.ListRevisions(ctx, principal, appID, 50, 0)
	if err != nil {
		return "", err
	}
	for _, rev := range revisions.Items {
		if rev.ID != withdrawnRevisionID && rev.Status == sohaapi.HostedAppRevisionStatusReady {
			_, err := a.service.Rollback(ctx, principal, appID, sohaapi.HostedAppRollbackRequest{
				TargetRevisionID: rev.ID,
				Reason:           reason,
			})
			if err != nil {
				return "", err
			}
			return rev.ID, nil
		}
	}
	return "", nil
}

const deliveryChannelSecretCapability = "delivery.channel.publish"

var deliveryChannelSecretURI = regexp.MustCompile(`^soha://secrets/([A-Za-z0-9._-]+)(?:/versions/([1-9][0-9]*))?$`)

type deliveryChannelSecretAdapter struct {
	service *appsecret.Service
	repo    interface {
		Get(context.Context, string) (domainsecret.Secret, error)
		GetVersion(context.Context, string, int) (domainsecret.Version, error)
	}
	keys  keyring.Ring
	vault appsecret.VaultKV2Reader
}

func (a deliveryChannelSecretAdapter) ResolveChannelSecret(ctx context.Context, principal domainidentity.Principal, secretRef string) (string, error) {
	uri := strings.TrimSpace(secretRef)
	if !strings.Contains(uri, "://") {
		uri = "soha://secrets/" + uri
	}
	parts := deliveryChannelSecretURI.FindStringSubmatch(uri)
	if parts == nil {
		return "", apperrors.ErrInvalidArgument
	}
	number := 0
	if parts[2] != "" {
		var err error
		number, err = strconv.Atoi(parts[2])
		if err != nil {
			return "", apperrors.ErrInvalidArgument
		}
	}
	if principal.UserID == "" {
		// Delivery uses this path after checking the callback token against the stored publication.
		return a.resolveStoredSigningSecret(ctx, parts[1], number)
	}
	const alias = "CHANNEL_SIGNING_SECRET"
	target := domainsecret.Target{Type: "capability", Ref: deliveryChannelSecretCapability}
	pinned, err := a.service.PinReferences(ctx, principal, map[string]string{alias: uri}, target)
	if err != nil {
		return "", err
	}
	values, err := a.service.ResolvePinnedReferences(ctx, principal, pinned, target)
	return values[alias], err
}

func (a deliveryChannelSecretAdapter) resolveStoredSigningSecret(ctx context.Context, id string, number int) (string, error) {
	item, err := a.repo.Get(ctx, id)
	binding := domainsecret.Binding{TargetType: "capability", TargetRef: deliveryChannelSecretCapability}
	if err != nil || item.Status != domainsecret.StatusActive || !slices.Contains(item.Bindings, binding) {
		return "", apperrors.ErrNotFound
	}
	if number == 0 {
		number = item.CurrentVersion
	}
	version, err := a.repo.GetVersion(ctx, item.ID, number)
	if err != nil || version.Status != domainsecret.VersionActive || (version.Kind != "" && version.Kind != domainsecret.KindOpaque) {
		return "", apperrors.ErrNotFound
	}
	return a.readStoredSigningSecret(ctx, version)
}

func (a deliveryChannelSecretAdapter) readStoredSigningSecret(ctx context.Context, version domainsecret.Version) (string, error) {
	var value string
	var err error
	switch version.SourceType {
	case "", domainsecret.SourceLocal:
		value, err = secretcrypto.DecryptStringWithKeyring(a.keys, version.Ciphertext)
	case domainsecret.SourceVaultKV2:
		if a.vault == nil || version.VaultKV2 == nil {
			return "", apperrors.ErrNotFound
		}
		value, err = a.vault.Read(ctx, *version.VaultKV2)
	default:
		return "", apperrors.ErrNotFound
	}
	if err != nil || value == "" || len(value) > 1<<20 {
		return "", apperrors.ErrNotFound
	}
	return value, nil
}

func wireDeliveryObjectStorage(delivery *appdelivery.Service, core *coreServices) {
	if core.softwareObjectStore == nil {
		return
	}
	core.executionService.SetUploadTicketStorage(core.softwareObjectStore)
	core.executionService.SetDefaultArtifactStorageResolver(func(ctx context.Context) (string, error) {
		backend, err := core.softwareObjectStore.Active(ctx, "")
		if err != nil {
			return "", err
		}
		return backend.IntegrationID, nil
	})
	delivery.SetArtifactObjectStorage(core.softwareObjectStore)
	core.executionService.SetClaimPayloadEnricher(enrichDeliveryVMClaim(core.softwareObjectStore))
	delivery.SetChannelObjectWriter(core.softwareObjectStore)
}

func wireDeliveryChannelPublishers(delivery *appdelivery.Service, core *coreServices) {
	if core.softwareService != nil {
		delivery.SetChannelSoftwarePublisher(deliveryChannelSoftwareAdapter{service: core.softwareService})
	}
	if core.appHostingService != nil {
		delivery.SetChannelAppHostingPublisher(deliveryChannelAppHostingAdapter{service: core.appHostingService})
	}
	if core.deliveryChannelSecrets != nil {
		delivery.SetChannelSecretResolver(core.deliveryChannelSecrets)
	}
}
