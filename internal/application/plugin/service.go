package plugin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Masterminds/semver/v3"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	plugincontracts "github.com/opensoha/soha/contracts/plugins"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainplugin "github.com/opensoha/soha/internal/domain/plugin"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/requestctx"
)

const (
	statusInstalled     = "installed"
	statusPendingConfig = "pending_config"
	statusEnabled       = "enabled"
	statusDisabled      = "disabled"
	statusFailed        = "failed"
	statusDeprecated    = "deprecated"
)

// currentSohaVersion is injected by the build/release linker flags.
// Unversioned direct go builds retain the original compatibility baseline.
var currentSohaVersion = "0.1.0"

var supportedPluginTypes = []string{
	"skill",
	"skill-pack",
	"mcp-preset",
	"connector",
	"ai-provider-adapter",
	"agent-profile",
	"gateway-policy-pack",
	"diagnostic",
	"resource-extension",
	"metric-extension",
	"observability-provider",
	"notification-channel",
	"identity-template",
	"ui-extension",
	"companion-pack",
}

type AuditRecorder interface {
	Record(context.Context, domainaudit.Entry) error
}

type CompanionArtifactLifecycle interface {
	Install(context.Context, domainplugin.PluginManifest, domainplugin.PluginPackageDescriptor) (domainplugin.PluginArtifactRecord, error)
	Activate(context.Context, string, string) (domainplugin.PluginArtifactRecord, error)
	Rollback(context.Context, string, string) (domainplugin.PluginArtifactRecord, error)
	Remove(context.Context, string) error
	OpenAsset(context.Context, string, string) (io.ReadCloser, string, string, error)
	Records(context.Context, string) ([]domainplugin.PluginArtifactRecord, error)
	ActivePack(context.Context, string) (domainplugin.CompanionPackManifest, error)
}

type Service struct {
	repo          domainplugin.Repository
	permissions   *appaccess.PermissionResolver
	audit         AuditRecorder
	marketplaceMu sync.RWMutex
	marketplace   MarketplaceProvider
	extensions    *ExtensionRegistry
	projectionMu  sync.Mutex
	companions    CompanionArtifactLifecycle
	repositories  *repositoryDistribution
	executable    *executablePlugins
}

type Option func(*Service)

func New(repo domainplugin.Repository, permissions *appaccess.PermissionResolver, audit AuditRecorder) *Service {
	return NewWithOptions(repo, permissions, audit)
}

func NewWithOptions(repo domainplugin.Repository, permissions *appaccess.PermissionResolver, audit AuditRecorder, options ...Option) *Service {
	s := &Service{
		repo:        repo,
		permissions: permissions,
		audit:       audit,
		marketplace: NewCompositeMarketplaceProvider(),
		extensions:  NewExtensionRegistry(),
	}
	for _, option := range options {
		if option != nil {
			option(s)
		}
	}
	return s
}

func WithMarketplaceProvider(provider MarketplaceProvider) Option {
	return func(s *Service) {
		if provider != nil {
			s.marketplace = provider
		}
	}
}

func WithExtensionRegistry(registry *ExtensionRegistry) Option {
	return func(s *Service) {
		if registry != nil {
			s.extensions = registry
		}
	}
}

func WithCompanionArtifacts(lifecycle CompanionArtifactLifecycle) Option {
	return func(s *Service) {
		s.companions = lifecycle
	}
}

func (s *Service) ListMarketplace(ctx context.Context, principal domainidentity.Principal, filter domainplugin.MarketplaceFilter) ([]domainplugin.MarketplacePlugin, error) {
	result, err := s.ListMarketplaceWithSources(ctx, principal, filter)
	return result.Items, err
}

func (s *Service) ListMarketplaceWithSources(ctx context.Context, principal domainidentity.Principal, filter domainplugin.MarketplaceFilter) (sohaapi.MarketplacePluginListEnvelope, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermPluginView); err != nil {
		return sohaapi.MarketplacePluginListEnvelope{}, err
	}
	provider, err := s.providerFor(filter.MarketplaceURL)
	if err != nil {
		return sohaapi.MarketplacePluginListEnvelope{}, err
	}
	installed, err := s.repo.ListInstalled(ctx)
	if err != nil {
		return sohaapi.MarketplacePluginListEnvelope{}, err
	}
	installedIDs := map[string]bool{}
	for _, item := range installed {
		installedIDs[item.ID] = true
	}
	result, err := listMarketplaceProvider(ctx, provider, filter)
	if err != nil {
		if result.Meta != nil {
			err = apperrors.NewBusiness(err, "", "The requested plugin marketplace sources are unavailable.", "请求的插件市场来源暂时不可用。")
		}
		return sohaapi.MarketplacePluginListEnvelope{}, err
	}
	items := make([]domainplugin.MarketplacePlugin, 0, len(result.Items))
	for _, item := range result.Items {
		item.Installed = installedIDs[item.ID]
		items = append(items, item)
	}
	result.Items = items
	return result, nil
}

func (s *Service) GetMarketplace(ctx context.Context, principal domainidentity.Principal, ref domainplugin.PluginVersionRef) (domainplugin.MarketplacePlugin, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermPluginView); err != nil {
		return domainplugin.MarketplacePlugin{}, err
	}
	provider, err := s.providerFor(ref.MarketplaceURL)
	if err != nil {
		return domainplugin.MarketplacePlugin{}, err
	}
	item, err := provider.Get(ctx, ref)
	if err != nil {
		return domainplugin.MarketplacePlugin{}, err
	}
	if _, err := s.repo.GetInstalled(ctx, item.ID); err == nil {
		item.Installed = true
	}
	return item, nil
}

func (s *Service) ListInstalled(ctx context.Context, principal domainidentity.Principal) ([]domainplugin.InstalledPlugin, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermPluginView); err != nil {
		return nil, err
	}
	items, err := s.repo.ListInstalled(ctx)
	if err != nil {
		return nil, err
	}
	for index := range items {
		if err := s.hydrateCompanionArtifacts(ctx, &items[index]); err != nil {
			return nil, err
		}
		items[index], err = s.withExecutableDetails(ctx, items[index])
		if err != nil {
			return nil, err
		}
	}
	return items, nil
}

func (s *Service) GetInstalled(ctx context.Context, principal domainidentity.Principal, pluginID string) (domainplugin.InstalledPlugin, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermPluginView); err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	item, err := s.repo.GetInstalled(ctx, pluginID)
	if err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	if err := s.hydrateCompanionArtifacts(ctx, &item); err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	return s.withExecutableDetails(ctx, item)
}

func (s *Service) GetManifest(ctx context.Context, principal domainidentity.Principal, pluginID string) (domainplugin.PluginManifest, error) {
	item, err := s.GetInstalled(ctx, principal, pluginID)
	if err != nil {
		return domainplugin.PluginManifest{}, err
	}
	return item.Manifest, nil
}

func (s *Service) Install(ctx context.Context, principal domainidentity.Principal, input domainplugin.PluginInstallRequest) (domainplugin.InstalledPlugin, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermPluginInstall); err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	resolved, err := s.resolveInstallManifest(ctx, input)
	if err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	if executableManifest(resolved.Manifest) {
		return domainplugin.InstalledPlugin{}, errMarketplaceRepositoryPreviewRequired
	}

	return s.installResolved(ctx, principal, input, resolved)
}

func (s *Service) installResolved(ctx context.Context, principal domainidentity.Principal, input domainplugin.PluginInstallRequest, resolved ResolvedManifest) (domainplugin.InstalledPlugin, error) {
	manifest := resolved.Manifest
	if err := validateManifest(manifest); err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	checksum, checksumStatus, err := checksumEvidence(manifest, input.ExpectedChecksum, resolved)
	if err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	now := time.Now().UTC()
	status := statusDisabled
	var enabledAt *time.Time
	configured := manifestConfigReady(manifest, map[string]string{})
	if !configured && !executableManifest(manifest) {
		status = statusPendingConfig
	} else if input.Enable {
		status = statusEnabled
		enabledAt = &now
	}
	candidate := domainplugin.InstalledPlugin{
		ID:                   manifest.ID,
		Name:                 manifest.Name,
		Version:              manifest.Version,
		Publisher:            manifest.Publisher,
		Type:                 manifest.Type,
		Status:               status,
		Source:               firstNonEmpty(resolved.Source, input.Source, "direct-manifest"),
		SourceInfo:           resolved.SourceInfo,
		Manifest:             manifest,
		ChecksumStatus:       checksumStatus,
		SignatureStatus:      firstNonEmpty(resolved.SignatureStatus, integrityStatus(manifest)),
		RequestedPermissions: manifest.Permissions,
		ConfiguredSecretRefs: map[string]string{},
		InstalledBy:          firstNonEmpty(principal.UserID, principal.UserName, "system"),
		InstalledAt:          now,
		UpdatedAt:            now,
		EnabledAt:            enabledAt,
		Metadata: map[string]any{
			"manifestChecksum": checksum,
			"permissionModel":  "requested-only",
			"sourceId":         resolved.SourceID,
			"marketplaceUrl":   resolved.MarketplaceURL,
			"configured":       configured,
		},
	}
	var prepare func(context.Context) error
	if manifest.Type == "companion-pack" {
		prepare = func(installContext context.Context) error {
			return s.upgradeCompanionArtifact(installContext, candidate, manifest, input, resolved)
		}
	}
	item, created, err := s.repo.CreateInstalled(ctx, candidate, prepare)
	if err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	if !created && !sameInstallation(item, candidate) {
		return domainplugin.InstalledPlugin{}, repositorySourceConflict()
	}
	if err := s.hydrateCompanionArtifacts(ctx, &item); err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	if !created {
		return s.withExecutableDetails(ctx, item)
	}
	s.reconcileCurrent(ctx, item.ID)
	s.recordAudit(ctx, principal, "install", item, "installed plugin manifest snapshot")
	return s.withExecutableDetails(ctx, item)
}

func sameInstallation(current, candidate domainplugin.InstalledPlugin) bool {
	if executableManifest(current.Manifest) || executableManifest(candidate.Manifest) {
		return executableManifest(current.Manifest) && executableManifest(candidate.Manifest) &&
			samePluginSource(current.SourceInfo, candidate.SourceInfo) && current.Version == candidate.Version &&
			current.SourceInfo.CommitSha == candidate.SourceInfo.CommitSha &&
			current.SourceInfo.RawManifestChecksum == candidate.SourceInfo.RawManifestChecksum &&
			current.SourceInfo.PublisherKeyFingerprint == candidate.SourceInfo.PublisherKeyFingerprint &&
			current.SourceInfo.ReleaseAttestationDigest == candidate.SourceInfo.ReleaseAttestationDigest
	}
	if current.SourceInfo != nil && candidate.SourceInfo != nil {
		return current.Version == candidate.Version &&
			samePluginSource(current.SourceInfo, candidate.SourceInfo) &&
			metadataString(current.Metadata, "manifestChecksum") == metadataString(candidate.Metadata, "manifestChecksum")
	}
	if repositoryInstalled(current) || repositoryInstalled(candidate) {
		return false
	}
	return current.Version == candidate.Version && current.Source == candidate.Source &&
		metadataString(current.Metadata, "sourceId") == metadataString(candidate.Metadata, "sourceId") &&
		metadataString(current.Metadata, "marketplaceUrl") == metadataString(candidate.Metadata, "marketplaceUrl") &&
		metadataString(current.Metadata, "manifestChecksum") == metadataString(candidate.Metadata, "manifestChecksum")
}

func (s *Service) Enable(ctx context.Context, principal domainidentity.Principal, pluginID string) (domainplugin.InstalledPlugin, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermPluginLifecycle); err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	defer s.withExecutableMutation()()
	item, err := s.repo.GetInstalled(ctx, pluginID)
	if err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	if executableManifest(item.Manifest) && item.Status == statusEnabled && s.executable != nil && s.executable.runtime.Ready(item.ID, item.Version) {
		return s.withExecutableDetails(ctx, item)
	}
	expected := item
	now := time.Now().UTC()
	if manifestConfigReady(item.Manifest, item.ConfiguredSecretRefs, item.Metadata) {
		item.Status = statusEnabled
		item.EnabledAt = &now
		item.DisabledAt = nil
		if item.Metadata == nil {
			item.Metadata = map[string]any{}
		}
		item.Metadata["configured"] = true
		delete(item.Metadata, "reconcileError")
	} else {
		item.Status = statusPendingConfig
		item.EnabledAt = nil
		item.DisabledAt = nil
		if item.Metadata == nil {
			item.Metadata = map[string]any{}
		}
		item.Metadata["configured"] = false
		item.Metadata["reconcileError"] = "required plugin configuration is missing or invalid"
	}
	item.UpdatedAt = now
	if executableManifest(item.Manifest) {
		item, err = s.commitExecutableChange(ctx, expected, item, false)
	} else {
		item, err = s.repo.UpdateInstalled(ctx, expected, item, nil)
	}
	if err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	s.reconcileCurrent(ctx, item.ID)
	s.recordAudit(ctx, principal, "enable", item, "enabled plugin")
	return s.withExecutableDetails(ctx, item)
}

func (s *Service) Disable(ctx context.Context, principal domainidentity.Principal, pluginID string) (domainplugin.InstalledPlugin, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermPluginLifecycle); err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	defer s.withExecutableMutation()()
	item, err := s.repo.GetInstalled(ctx, pluginID)
	if err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	expected := item
	now := time.Now().UTC()
	item.Status = statusDisabled
	item.DisabledAt = &now
	item.EnabledAt = nil
	item.UpdatedAt = now
	if executableManifest(item.Manifest) {
		item, err = s.commitExecutableChange(ctx, expected, item, false)
	} else {
		item, err = s.repo.UpdateInstalled(ctx, expected, item, nil)
	}
	if err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	s.reconcileCurrent(ctx, item.ID)
	s.recordAudit(ctx, principal, "disable", item, "disabled plugin")
	return s.withExecutableDetails(ctx, item)
}

func (s *Service) Upgrade(ctx context.Context, principal domainidentity.Principal, pluginID string, input domainplugin.PluginInstallRequest) (domainplugin.InstalledPlugin, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermPluginUpgrade); err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	current, err := s.repo.GetInstalled(ctx, pluginID)
	if err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	if repositoryInstalled(current) {
		return domainplugin.InstalledPlugin{}, repositorySourceConflict()
	}
	if input.PluginID == "" {
		input.PluginID = pluginID
	}
	if err := s.constrainLegacyUpgrade(current, &input); err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	resolved, err := s.resolveInstallManifest(ctx, input)
	if err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	if current.SourceInfo != nil && !samePluginSource(current.SourceInfo, resolved.SourceInfo) {
		return domainplugin.InstalledPlugin{}, repositorySourceConflict()
	}
	if executableManifest(resolved.Manifest) {
		return domainplugin.InstalledPlugin{}, errMarketplaceRepositoryPreviewRequired
	}

	return s.upgradeResolved(ctx, principal, current, input, resolved)
}

func (s *Service) upgradeResolved(ctx context.Context, principal domainidentity.Principal, current domainplugin.InstalledPlugin, input domainplugin.PluginInstallRequest, resolved ResolvedManifest) (domainplugin.InstalledPlugin, error) {
	expected := current
	manifest := resolved.Manifest
	if strings.TrimSpace(manifest.ID) != current.ID {
		return domainplugin.InstalledPlugin{}, fmt.Errorf("%w: upgraded manifest id must match installed plugin id", apperrors.ErrInvalidArgument)
	}
	if err := validateManifest(manifest); err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	if (current.Type == "companion-pack" || manifest.Type == "companion-pack") && current.Type != manifest.Type {
		return domainplugin.InstalledPlugin{}, fmt.Errorf("%w: companion plugin type cannot change during upgrade", apperrors.ErrInvalidArgument)
	}
	checksum, checksumStatus, err := checksumEvidence(manifest, input.ExpectedChecksum, resolved)
	if err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	current.Name = manifest.Name
	current.Version = manifest.Version
	current.Publisher = manifest.Publisher
	current.Type = manifest.Type
	current.Source = firstNonEmpty(resolved.Source, input.Source, current.Source)
	current.SourceInfo = resolved.SourceInfo
	current.Manifest = manifest
	current.ChecksumStatus = checksumStatus
	current.SignatureStatus = firstNonEmpty(resolved.SignatureStatus, integrityStatus(manifest))
	current.RequestedPermissions = manifest.Permissions
	current.UpdatedAt = time.Now().UTC()
	if current.Metadata == nil {
		current.Metadata = map[string]any{}
	}
	current.Metadata["manifestChecksum"] = checksum
	current.Metadata["permissionModel"] = "requested-only"
	current.Metadata["sourceId"] = resolved.SourceID
	current.Metadata["marketplaceUrl"] = resolved.MarketplaceURL
	current.Metadata["configured"] = manifestConfigReady(manifest, current.ConfiguredSecretRefs, current.Metadata)
	if current.Status == statusEnabled && !manifestConfigReady(manifest, current.ConfiguredSecretRefs, current.Metadata) {
		current.Status = statusPendingConfig
		current.EnabledAt = nil
		current.Metadata["reconcileError"] = "required plugin configuration is missing or invalid"
	}
	var prepare func(context.Context, *domainplugin.InstalledPlugin) error
	if manifest.Type == "companion-pack" {
		prepare = func(ctx context.Context, _ *domainplugin.InstalledPlugin) error {
			return s.upgradeCompanionArtifact(ctx, expected, manifest, input, resolved)
		}
	}
	var item domainplugin.InstalledPlugin
	if executableManifest(current.Manifest) {
		item, err = s.commitExecutableChange(ctx, expected, current, true)
	} else {
		item, err = s.repo.UpdateInstalled(ctx, expected, current, prepare)
	}
	if err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	if err := s.hydrateCompanionArtifacts(ctx, &item); err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	s.reconcileCurrent(ctx, item.ID)
	s.recordAudit(ctx, principal, "upgrade", item, "upgraded plugin manifest snapshot")
	return s.withExecutableDetails(ctx, item)
}

func (s *Service) upgradeCompanionArtifact(ctx context.Context, current domainplugin.InstalledPlugin, manifest domainplugin.PluginManifest, input domainplugin.PluginInstallRequest, resolved ResolvedManifest) error {
	if manifest.Type != "companion-pack" {
		return nil
	}
	if s.companions == nil {
		return fmt.Errorf("%w: companion artifact runtime is unavailable", apperrors.ErrUnsupportedOperation)
	}
	descriptor := input.Package
	if descriptor == nil {
		descriptor = resolved.Package
	}
	if descriptor == nil {
		return fmt.Errorf("%w: companion package descriptor is required", apperrors.ErrInvalidArgument)
	}
	if _, err := s.companions.Install(ctx, manifest, *descriptor); err != nil {
		return err
	}
	if current.Status != statusEnabled {
		return nil
	}
	_, err := s.companions.Activate(ctx, manifest.ID, manifest.Version)
	return err
}

func (s *Service) Configure(ctx context.Context, principal domainidentity.Principal, pluginID string, input domainplugin.PluginConfigRequest) (domainplugin.InstalledPlugin, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermPluginConfigure); err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	if len(input.SecretRefs) > 0 {
		if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermPluginConfigureSecrets); err != nil {
			return domainplugin.InstalledPlugin{}, err
		}
	}
	defer s.withExecutableMutation()()
	item, err := s.repo.GetInstalled(ctx, pluginID)
	if err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	if executableManifest(item.Manifest) && input.Enabled != nil {
		return domainplugin.InstalledPlugin{}, apperrors.ErrUnsupportedOperation
	}
	expected := item
	if input.SecretRefs != nil {
		item.ConfiguredSecretRefs = normalizeStringMap(input.SecretRefs)
	}
	if input.Metadata != nil {
		item.Metadata = updatePluginMetadata(item.Metadata, input.Metadata)
	}
	now := time.Now().UTC()
	if input.Enabled != nil {
		if *input.Enabled {
			if manifestConfigReady(item.Manifest, item.ConfiguredSecretRefs, item.Metadata) {
				item.Status = statusEnabled
				item.EnabledAt = &now
				item.DisabledAt = nil
				if item.Metadata == nil {
					item.Metadata = map[string]any{}
				}
				item.Metadata["configured"] = true
				delete(item.Metadata, "reconcileError")
			} else {
				item.Status = statusPendingConfig
				item.EnabledAt = nil
				item.DisabledAt = nil
				if item.Metadata == nil {
					item.Metadata = map[string]any{}
				}
				item.Metadata["configured"] = false
				item.Metadata["reconcileError"] = "required plugin configuration is missing or invalid"
			}
		} else {
			item.Status = statusDisabled
			item.DisabledAt = &now
			item.EnabledAt = nil
		}
	}
	if item.Metadata != nil {
		item.Metadata["configured"] = manifestConfigReady(item.Manifest, item.ConfiguredSecretRefs, item.Metadata)
		if item.Status == statusEnabled && item.Metadata["configured"] == false {
			item.Status = statusPendingConfig
			item.EnabledAt = nil
			item.Metadata["reconcileError"] = "required plugin configuration is missing or invalid"
		}
	}
	if executableManifest(item.Manifest) && item.Status != expected.Status {
		return domainplugin.InstalledPlugin{}, apperrors.ErrConflict
	}
	item.UpdatedAt = now
	item, err = s.repo.UpdateInstalled(ctx, expected, item, nil)
	if err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	s.reconcileCurrent(ctx, item.ID)
	s.recordAudit(ctx, principal, "configure", item, "configured plugin")
	return s.withExecutableDetails(ctx, item)
}

func (s *Service) Remove(ctx context.Context, principal domainidentity.Principal, pluginID string) error {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermPluginRemove); err != nil {
		return err
	}
	defer s.withExecutableMutation()()
	current, err := s.repo.GetInstalled(ctx, pluginID)
	if err != nil {
		return err
	}
	var item domainplugin.InstalledPlugin
	commit := func() error {
		item, err = s.repo.RemoveInstalled(ctx, pluginID, func(ctx context.Context, item domainplugin.InstalledPlugin) error {
			if item.Type == "companion-pack" && s.companions != nil {
				return s.companions.Remove(ctx, item.ID)
			}
			return nil
		})
		return err
	}
	if executableManifest(current.Manifest) {
		err = s.removeExecutable(ctx, current, commit)
	} else {
		err = commit()
	}
	if err != nil {
		return err
	}
	s.reconcileCurrent(ctx, pluginID)
	summary := "removed plugin"
	if executableManifest(item.Manifest) && s.cleanRemovedExecutable(ctx, item.ID) != nil {
		summary = "removed plugin; local package cleanup needs operator attention"
	}
	s.recordAudit(context.WithoutCancel(ctx), principal, "remove", item, summary)
	return nil
}

func (s *Service) ActivateCompanion(ctx context.Context, principal domainidentity.Principal, pluginID, idempotencyKey string, input domainplugin.CompanionActivationRequest) (domainplugin.InstalledPlugin, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermPluginLifecycle); err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	if err := validateIdempotencyKey(idempotencyKey); err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	item, err := s.repo.GetInstalled(ctx, pluginID)
	if err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	if item.Type != "companion-pack" || s.companions == nil {
		return domainplugin.InstalledPlugin{}, fmt.Errorf("%w: companion artifact runtime is unavailable", apperrors.ErrUnsupportedOperation)
	}
	return s.publishActiveCompanion(ctx, principal, item, input.Version, "activate", s.companions.Activate)
}

func (s *Service) RollbackCompanion(ctx context.Context, principal domainidentity.Principal, pluginID, idempotencyKey string, input domainplugin.CompanionRollbackRequest) (domainplugin.InstalledPlugin, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermPluginLifecycle); err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	if err := validateIdempotencyKey(idempotencyKey); err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	if strings.TrimSpace(input.Version) == "" {
		return domainplugin.InstalledPlugin{}, fmt.Errorf("%w: rollback version is required", apperrors.ErrInvalidArgument)
	}
	item, err := s.repo.GetInstalled(ctx, pluginID)
	if err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	if item.Type != "companion-pack" || s.companions == nil {
		return domainplugin.InstalledPlugin{}, fmt.Errorf("%w: companion artifact runtime is unavailable", apperrors.ErrUnsupportedOperation)
	}
	return s.publishActiveCompanion(ctx, principal, item, input.Version, "rollback", s.companions.Rollback)
}

func (s *Service) OpenCompanionAsset(ctx context.Context, principal domainidentity.Principal, pluginID, assetPath string) (io.ReadCloser, string, string, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermPluginView); err != nil {
		return nil, "", "", err
	}
	item, err := s.repo.GetInstalled(ctx, pluginID)
	if err != nil {
		return nil, "", "", err
	}
	if item.Type != "companion-pack" || item.Status != statusEnabled || s.companions == nil {
		return nil, "", "", fmt.Errorf("%w: active companion pack not found", apperrors.ErrNotFound)
	}
	return s.companions.OpenAsset(ctx, pluginID, assetPath)
}

func (s *Service) publishActiveCompanion(
	ctx context.Context, principal domainidentity.Principal, item domainplugin.InstalledPlugin, version, action string,
	selectArtifact func(context.Context, string, string) (domainplugin.PluginArtifactRecord, error),
) (domainplugin.InstalledPlugin, error) {
	item, err := s.repo.UpdateInstalled(ctx, item, item, func(txCtx context.Context, next *domainplugin.InstalledPlugin) error {
		active, err := selectArtifact(txCtx, next.ID, version)
		if err != nil {
			return err
		}
		pack, err := s.companions.ActivePack(txCtx, next.ID)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		next.Version = active.Version
		next.Manifest.Version = active.Version
		next.Manifest.CompanionPack = &pack
		next.Status = statusEnabled
		next.EnabledAt = &now
		next.DisabledAt = nil
		next.ChecksumStatus = string(active.ChecksumStatus)
		next.SignatureStatus = string(active.SignatureStatus)
		next.UpdatedAt = now
		return nil
	})
	if err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	if err := s.hydrateCompanionArtifacts(ctx, &item); err != nil {
		return domainplugin.InstalledPlugin{}, err
	}
	s.reconcileCurrent(ctx, item.ID)
	summary := "activated companion pack"
	if action == "rollback" {
		summary = "rolled back companion pack"
	}
	s.recordAudit(ctx, principal, action, item, summary)
	return item, nil
}

func (s *Service) hydrateCompanionArtifacts(ctx context.Context, item *domainplugin.InstalledPlugin) error {
	if item == nil || item.Type != "companion-pack" {
		return nil
	}
	if s.companions == nil {
		return fmt.Errorf("%w: companion artifact runtime is unavailable", apperrors.ErrUnsupportedOperation)
	}
	records, err := s.companions.Records(ctx, item.ID)
	if err != nil {
		return err
	}
	item.Artifacts = records
	item.ActiveVersion = activeArtifactVersion(records)
	return nil
}

func activeArtifactVersion(records []domainplugin.PluginArtifactRecord) string {
	for _, record := range records {
		if record.Active {
			return record.Version
		}
	}
	return ""
}

func validateIdempotencyKey(value string) error {
	value = strings.TrimSpace(value)
	if len(value) < 8 || len(value) > 128 {
		return fmt.Errorf("%w: Idempotency-Key must contain 8 to 128 characters", apperrors.ErrInvalidArgument)
	}
	return nil
}

func (s *Service) ListExtensions(ctx context.Context, principal domainidentity.Principal, scope string) ([]domainplugin.ExtensionRecord, error) {
	if err := appaccess.AuthorizeAnyRuntimePermission(ctx, s.permissions, principal, appaccess.PermPlatformExtensionsView, appaccess.PermPluginView); err != nil {
		return nil, err
	}
	return s.extensions.List(scope), nil
}

func (s *Service) Reconcile(ctx context.Context) error {
	s.projectionMu.Lock()
	defer s.projectionMu.Unlock()
	items, err := s.repo.ListInstalled(ctx)
	if err != nil {
		return err
	}
	for _, item := range items {
		s.reconcileItem(item)
	}
	return nil
}

func (s *Service) reconcileCurrent(ctx context.Context, pluginID string) {
	s.projectionMu.Lock()
	defer s.projectionMu.Unlock()
	// Mutation callbacks can finish out of order after committing; project the current row.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	item, err := s.repo.GetInstalled(ctx, pluginID)
	if err != nil {
		s.extensions.UnregisterPlugin(pluginID)
		return
	}
	s.reconcileItem(item)
}

func (s *Service) reconcileItem(item domainplugin.InstalledPlugin) {
	if item.Status != statusEnabled {
		s.extensions.UnregisterPlugin(item.ID)
		return
	}
	s.extensions.RegisterPlugin(item, manifestConfigReady(item.Manifest, item.ConfiguredSecretRefs, item.Metadata))
}

func (s *Service) resolveInstallManifest(ctx context.Context, input domainplugin.PluginInstallRequest) (ResolvedManifest, error) {
	if input.Manifest != nil {
		manifest := *input.Manifest
		return ResolvedManifest{
			Manifest:        manifest,
			Integrity:       manifest.Integrity,
			ChecksumStatus:  "not_provided",
			SignatureStatus: integrityStatus(manifest),
			Source:          firstNonEmpty(input.Source, "direct-manifest"),
			SourceID:        input.SourceID,
			MarketplaceURL:  input.MarketplaceURL,
			SourceInfo:      &domainplugin.PluginSourceInfo{Kind: domainplugin.SourceKindDirectManifest, CanonicalSource: "direct-manifest"},
			Package:         input.Package,
		}, nil
	}
	pluginID := strings.TrimSpace(input.PluginID)
	if pluginID == "" {
		return ResolvedManifest{}, fmt.Errorf("%w: pluginId or manifest is required", apperrors.ErrInvalidArgument)
	}
	provider, err := s.providerFor(input.MarketplaceURL)
	if err != nil {
		return ResolvedManifest{}, err
	}
	return provider.FetchManifest(ctx, domainplugin.PluginVersionRef{
		PluginID:       pluginID,
		Version:        input.Version,
		SourceID:       input.SourceID,
		MarketplaceURL: input.MarketplaceURL,
	})
}

func (s *Service) providerFor(marketplaceURL string) (MarketplaceProvider, error) {
	marketplaceURL = strings.TrimSpace(marketplaceURL)
	s.marketplaceMu.RLock()
	marketplace := s.marketplace
	s.marketplaceMu.RUnlock()
	if marketplaceURL == "" {
		return marketplace, nil
	}
	if provider, ok := configuredMarketplaceProviderForURL(marketplace, marketplaceURL); ok {
		return provider, nil
	}
	return nil, fmt.Errorf("%w: marketplace URL is not configured on this server", apperrors.ErrInvalidArgument)
}

// ReconfigureMarketplace atomically publishes a fully constructed provider.
func (s *Service) ReconfigureMarketplace(provider MarketplaceProvider) error {
	if provider == nil {
		return fmt.Errorf("%w: marketplace provider is required", apperrors.ErrInvalidArgument)
	}
	s.marketplaceMu.Lock()
	s.marketplace = provider
	s.marketplaceMu.Unlock()
	return nil
}

func (s *Service) recordAudit(ctx context.Context, principal domainidentity.Principal, action string, item domainplugin.InstalledPlugin, summary string) {
	if s.audit == nil {
		return
	}
	meta := requestctx.FromContext(ctx)
	_ = s.audit.Record(ctx, domainaudit.Entry{
		ActorID:       principal.UserID,
		ActorName:     principal.UserName,
		Roles:         principal.Roles,
		Teams:         principal.Teams,
		ResourceKind:  "Plugin",
		ResourceName:  item.Name,
		Action:        "plugin." + action,
		Result:        "success",
		Summary:       summary,
		RequestPath:   meta.Path,
		RequestMethod: meta.Method,
		RequestID:     meta.RequestID,
		SourceIP:      meta.SourceIP,
		Metadata: map[string]any{
			"pluginId":         item.ID,
			"pluginVersion":    item.Version,
			"pluginType":       item.Type,
			"permissionModel":  "requested-only",
			"requestedPerms":   item.RequestedPermissions,
			"checksumStatus":   item.ChecksumStatus,
			"signatureStatus":  item.SignatureStatus,
			"manifestSnapshot": item.Manifest,
		},
	})
}

func validateManifest(manifest domainplugin.PluginManifest) error {
	if strings.TrimSpace(manifest.ID) == "" {
		return fmt.Errorf("%w: plugin id is required", apperrors.ErrInvalidArgument)
	}
	if strings.TrimSpace(manifest.Name) == "" {
		return fmt.Errorf("%w: plugin name is required", apperrors.ErrInvalidArgument)
	}
	if strings.TrimSpace(manifest.Version) == "" {
		return fmt.Errorf("%w: plugin version is required", apperrors.ErrInvalidArgument)
	}
	if strings.TrimSpace(manifest.Publisher) == "" {
		return fmt.Errorf("%w: plugin publisher is required", apperrors.ErrInvalidArgument)
	}
	if !slices.Contains(supportedPluginTypes, strings.TrimSpace(manifest.Type)) {
		return fmt.Errorf("%w: unsupported plugin type %q", apperrors.ErrInvalidArgument, manifest.Type)
	}
	if manifest.Type == "companion-pack" {
		if manifest.CompanionPack == nil {
			return fmt.Errorf("%w: companionPack is required for companion-pack plugins", apperrors.ErrInvalidArgument)
		}
		if manifest.Runtime != nil && manifest.Runtime.Mode != "manifest-only" {
			return fmt.Errorf("%w: companion packs must use manifest-only runtime", apperrors.ErrInvalidArgument)
		}
	} else if manifest.CompanionPack != nil {
		return fmt.Errorf("%w: companionPack is only valid for companion-pack plugins", apperrors.ErrInvalidArgument)
	}
	if err := validateCompatibility(manifest.Compatibility, currentSohaVersion); err != nil {
		return err
	}
	if err := validateRuntime(manifest.Runtime); err != nil {
		return err
	}
	if err := validateManifestSlots(manifest.Capabilities); err != nil {
		return err
	}
	if err := validateBundleMode(manifest); err != nil {
		return err
	}
	if err := validatePackageComponents(manifest.Components); err != nil {
		return err
	}
	if err := validateTestConnectionAction(manifest.ConfigSchema); err != nil {
		return err
	}
	if err := validateObservabilityProviders(manifest); err != nil {
		return err
	}
	if err := validateExtensionPointIDs(manifest); err != nil {
		return err
	}
	return nil
}

func manifestChecksum(manifest domainplugin.PluginManifest, expected string) (string, string, error) {
	raw, err := json.Marshal(manifest)
	if err != nil {
		return "", "", err
	}
	hash := sha256.Sum256(raw)
	sum := "sha256:" + hex.EncodeToString(hash[:])
	expected = strings.TrimSpace(expected)
	if expected == "" {
		return sum, "not_provided", nil
	}
	if expected != sum {
		return sum, "mismatch", fmt.Errorf("%w: manifest checksum mismatch", apperrors.ErrInvalidArgument)
	}
	return sum, "verified", nil
}

func checksumEvidence(manifest domainplugin.PluginManifest, expected string, resolved ResolvedManifest) (string, string, error) {
	if resolved.RawChecksum != "" {
		expected = strings.TrimSpace(expected)
		if expected != "" && expected != resolved.RawChecksum {
			return resolved.RawChecksum, "mismatch", fmt.Errorf("%w: manifest checksum mismatch", apperrors.ErrInvalidArgument)
		}
		if expected != "" {
			return resolved.RawChecksum, "verified", nil
		}
		return resolved.RawChecksum, resolved.ChecksumStatus, nil
	}
	if strings.TrimSpace(expected) != "" {
		return manifestChecksum(manifest, expected)
	}
	sum, status, err := manifestChecksum(manifest, "")
	if err != nil {
		return "", "", err
	}
	if resolved.Integrity != nil && strings.TrimSpace(resolved.Integrity.Checksum) != "" {
		sum = strings.TrimSpace(resolved.Integrity.Checksum)
	}
	if resolved.ChecksumStatus != "" && resolved.ChecksumStatus != "not_provided" {
		status = resolved.ChecksumStatus
	}
	return sum, status, nil
}

func integrityStatus(manifest domainplugin.PluginManifest) string {
	if manifest.Integrity == nil {
		return "not_provided"
	}
	if manifest.Integrity.Verified {
		return "verified"
	}
	return firstNonEmpty(manifest.Integrity.Status, "declared")
}

func validateCompatibility(compatibility *domainplugin.PluginCompatibility, version string) error {
	if compatibility == nil || strings.TrimSpace(compatibility.Soha) == "" {
		return nil
	}
	constraint, err := semver.NewConstraint(compatibility.Soha)
	if err != nil {
		return fmt.Errorf("%w: invalid plugin soha version constraint", apperrors.ErrInvalidArgument)
	}
	current, err := semver.NewVersion(version)
	if err != nil || !constraint.Check(current) {
		return fmt.Errorf("%w: plugin requires soha %s (running %s)", apperrors.ErrInvalidArgument, compatibility.Soha, version)
	}
	return nil
}

func validateRuntime(runtime *domainplugin.PluginRuntimeSpec) error {
	if runtime == nil {
		return nil
	}
	switch runtime.Mode {
	case "", "manifest-only", "external-http", "managed-container", "executable-package-v1":
		return nil
	default:
		return fmt.Errorf("%w: unsupported plugin runtime mode %q", apperrors.ErrInvalidArgument, runtime.Mode)
	}
}

func validateManifestSlots(capabilities *domainplugin.PluginCapabilityRequest) error {
	if capabilities == nil {
		return nil
	}
	seen := map[string]struct{}{}
	for _, kind := range capabilities.Slots {
		slot := strings.TrimSpace(string(kind))
		if !plugincontracts.IsValidPluginSlot(slot) {
			return fmt.Errorf("%w: unsupported plugin slot %q", apperrors.ErrInvalidArgument, kind)
		}
		if _, duplicate := seen[slot]; duplicate {
			return fmt.Errorf("%w: duplicate plugin slot %q", apperrors.ErrInvalidArgument, slot)
		}
		seen[slot] = struct{}{}
	}
	for _, list := range [][]string{capabilities.MCPPresets, capabilities.DshHooks} {
		seenAsset := map[string]struct{}{}
		for _, value := range list {
			value = strings.TrimSpace(value)
			if value == "" {
				return fmt.Errorf("%w: plugin capability identifiers must not be empty", apperrors.ErrInvalidArgument)
			}
			if _, duplicate := seenAsset[value]; duplicate {
				return fmt.Errorf("%w: duplicate plugin capability identifier %q", apperrors.ErrInvalidArgument, value)
			}
			seenAsset[value] = struct{}{}
		}
	}
	return nil
}

func validateBundleMode(manifest domainplugin.PluginManifest) error {
	modes := []string{string(manifest.BundleMode)}
	if manifest.Runtime != nil {
		modes = append(modes, string(manifest.Runtime.BundleMode))
	}
	if manifest.Components != nil && manifest.Components.Desktop != nil {
		modes = append(modes, string(manifest.Components.Desktop.BundleMode))
	}
	declared := ""
	for _, mode := range modes {
		mode = strings.TrimSpace(mode)
		if mode == "" {
			continue
		}
		if !plugincontracts.IsValidBundleMode(mode) {
			return fmt.Errorf("%w: unsupported plugin bundle mode %q", apperrors.ErrInvalidArgument, mode)
		}
		if declared != "" && declared != mode {
			return fmt.Errorf("%w: plugin bundle mode declarations conflict", apperrors.ErrInvalidArgument)
		}
		declared = mode
	}
	if manifest.Components != nil && manifest.Components.Desktop != nil && declared == "" {
		return fmt.Errorf("%w: desktop component requires a bundle mode", apperrors.ErrInvalidArgument)
	}
	return nil
}

func validatePackageComponents(components *domainplugin.PluginPackageComponents) error {
	if components == nil {
		return nil
	}
	if components.Backend != nil && components.Backend.Protocol != "object-storage/v1" {
		return fmt.Errorf("%w: unsupported backend package protocol %q", apperrors.ErrInvalidArgument, components.Backend.Protocol)
	}
	return nil
}

func validateTestConnectionAction(schema domainplugin.JSONSchema) error {
	if schema == nil {
		return nil
	}
	raw, ok := schema["x-soha-test-connection-action"]
	if !ok {
		return nil
	}
	action, ok := raw.(string)
	if !ok || !slices.Contains([]string{
		"storage.testConnection", "ai.testConnection", "observe.testConnection",
		"identity.testConnection", "network.testConnection",
	}, strings.TrimSpace(action)) {
		return fmt.Errorf("%w: unsupported plugin test connection action", apperrors.ErrInvalidArgument)
	}
	return nil
}

func validateObservabilityProviders(manifest domainplugin.PluginManifest) error {
	if manifest.ExtensionPoints == nil || manifest.ExtensionPoints.Observability == nil || len(manifest.ExtensionPoints.Observability.Providers) == 0 {
		return nil
	}
	if manifest.Runtime == nil || manifest.Runtime.Mode != "external-http" && manifest.Runtime.Mode != "managed-container" {
		return fmt.Errorf("%w: observability providers require an executable runtime", apperrors.ErrInvalidArgument)
	}
	if strings.TrimSpace(manifest.Runtime.Endpoint) == "" || strings.TrimSpace(manifest.Runtime.ActionPath) == "" {
		return fmt.Errorf("%w: observability provider endpoint and actionPath are required", apperrors.ErrInvalidArgument)
	}
	seen := map[string]struct{}{}
	for _, provider := range manifest.ExtensionPoints.Observability.Providers {
		key := strings.ToLower(strings.TrimSpace(provider.ProviderKey))
		if key == "" || strings.TrimSpace(provider.DisplayName) == "" || provider.ProtocolVersion != "v1" || len(provider.Signals) == 0 || len(provider.Capabilities) == 0 {
			return fmt.Errorf("%w: incomplete observability provider contribution", apperrors.ErrInvalidArgument)
		}
		if _, exists := seen[key]; exists {
			return fmt.Errorf("%w: duplicate observability provider key %q", apperrors.ErrInvalidArgument, key)
		}
		seen[key] = struct{}{}
		for _, capability := range provider.Capabilities {
			if strings.TrimSpace(provider.ActionRefs[capability]) == "" {
				return fmt.Errorf("%w: observability capability %q requires an actionRef", apperrors.ErrInvalidArgument, capability)
			}
			if capability == "logs.query" && !slices.Contains(provider.Signals, "logs") {
				return fmt.Errorf("%w: logs.query requires the logs signal", apperrors.ErrInvalidArgument)
			}
		}
	}
	return nil
}

func validateExtensionPointIDs(manifest domainplugin.PluginManifest) error {
	item := domainplugin.InstalledPlugin{
		ID:       manifest.ID,
		Name:     manifest.Name,
		Version:  manifest.Version,
		Manifest: manifest,
		Status:   statusEnabled,
	}
	for _, record := range extensionRecordsFromManifest(item, true) {
		if strings.TrimSpace(record.ID) == "" {
			return fmt.Errorf("%w: extension point %s contribution id is required", apperrors.ErrInvalidArgument, record.Point)
		}
	}
	return nil
}

func manifestConfigReady(manifest domainplugin.PluginManifest, secretRefs map[string]string, metadata ...map[string]any) bool {
	var configuration map[string]any
	if len(metadata) > 0 {
		configuration = metadata[0]
	}
	if !agentProviderEndpointsReady(manifest, configuration) {
		return false
	}
	if manifest.Secrets == nil {
		return true
	}
	for _, requirement := range manifest.Secrets.Required {
		if !requirement.Required {
			continue
		}
		name := strings.TrimSpace(requirement.Name)
		if name == "" {
			continue
		}
		if firstNonEmpty(secretRefs[name], requirement.SecretRef) == "" {
			return false
		}
	}
	return true
}

func matchesMarketplaceFilter(item domainplugin.MarketplacePlugin, filter domainplugin.MarketplaceFilter) bool {
	query := strings.ToLower(strings.TrimSpace(filter.Query))
	if query != "" {
		haystack := strings.ToLower(strings.Join([]string{item.ID, item.Name, item.Publisher, item.Type, item.Summary}, " "))
		if !strings.Contains(haystack, query) {
			return false
		}
	}
	if filter.Type != "" && item.Type != filter.Type {
		return false
	}
	if filter.Publisher != "" && item.Publisher != filter.Publisher {
		return false
	}
	if filter.SourceID != "" && item.SourceID != filter.SourceID {
		return false
	}
	if filter.Version != "" && !marketplaceVersionMatches(item, filter.Version) {
		return false
	}
	if filter.Slot != "" && !marketplaceSupportsSlot(item, filter.Slot) {
		return false
	}
	if filter.BundleMode != "" && string(marketplaceBundleMode(item.Manifest)) != string(filter.BundleMode) && string(item.BundleMode) != string(filter.BundleMode) {
		return false
	}
	return true
}

func marketplaceSupportsSlot(item domainplugin.MarketplacePlugin, slot domainplugin.PluginSlotKind) bool {
	if slices.Contains(item.Slots, slot) {
		return true
	}
	return item.Manifest.Capabilities != nil && slices.Contains(item.Manifest.Capabilities.Slots, slot)
}

func normalizeStringMap(values map[string]string) map[string]string {
	out := map[string]string{}
	for key, value := range values {
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key != "" && value != "" {
			out[key] = value
		}
	}
	return out
}

func normalizeMetadata(values map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range values {
		key = strings.TrimSpace(key)
		if key != "" {
			out[key] = value
		}
	}
	return out
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
