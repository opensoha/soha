package bootstrap

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	apiHandlers "github.com/opensoha/soha/internal/api/handlers"
	apiroutes "github.com/opensoha/soha/internal/api/routes"
	appasset "github.com/opensoha/soha/internal/application/asset"
	appcollab "github.com/opensoha/soha/internal/application/collaboration"
	domainnetwork "github.com/opensoha/soha/internal/domain/networkaccess"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
	"github.com/opensoha/soha/internal/platform/apperrors"
	assetrepo "github.com/opensoha/soha/internal/repository/asset"
	"gorm.io/gorm"
)

func wireAsset(deps *apiroutes.Dependencies, cfg cfgpkg.Config, db *gorm.DB, repos *repositories, core *coreServices, collab *appcollab.Service) (*appasset.Service, error) {
	if deps == nil || db == nil || core == nil {
		return nil, nil
	}
	opts := []appasset.Option{
		appasset.WithAuditRecorder(core.auditService),
		appasset.WithPublicBaseURL(core.runtimeConfigService.AccessURL()),
		appasset.WithBlobStore(newLocalAssetBlobStore(filepath.Join(os.TempDir(), "soha-asset-evidence"))),
	}
	if collab != nil {
		opts = append(opts, appasset.WithCollaboration(collab))
	}
	if cfg.Modules.Security.Enabled && repos != nil && repos.networkAccessRepository != nil {
		opts = append(opts, appasset.WithTerminals(assetTerminalAdapter{repo: repos.networkAccessRepository}))
	}
	repo, err := assetrepo.New(db)
	if err != nil {
		return nil, fmt.Errorf("wire asset repository: %w", err)
	}
	service, err := appasset.NewService(repo, core.permissionResolver, opts...)
	if err != nil {
		return nil, fmt.Errorf("wire asset service: %w", err)
	}
	if collab != nil {
		collab.SetEventSink(service, service)
	}
	deps.Asset = apiHandlers.NewAssetHandler(service)
	return service, nil
}

type networkDeviceLister interface {
	ListDevices(context.Context, domainnetwork.DeviceFilter) ([]domainnetwork.Device, error)
	GetDevice(context.Context, string) (domainnetwork.Device, error)
	UpdateDevice(context.Context, string, string, domainnetwork.DeviceInput, time.Time) (domainnetwork.Device, error)
}

type assetTerminalAdapter struct {
	repo networkDeviceLister
}

func (a assetTerminalAdapter) ListDevices(ctx context.Context) ([]domainnetwork.Device, error) {
	if a.repo == nil {
		return nil, nil
	}
	const (
		pageSize   = 200
		maxDevices = 10000
	)
	out := make([]domainnetwork.Device, 0)
	for offset := 0; offset < maxDevices; offset += pageSize {
		batch, err := a.repo.ListDevices(ctx, domainnetwork.DeviceFilter{
			Limit:  pageSize,
			Offset: offset,
		})
		if err != nil {
			return nil, err
		}
		out = append(out, batch...)
		if len(batch) < pageSize {
			break
		}
	}
	return out, nil
}

func (a assetTerminalAdapter) RevokeOrIsolateDevice(ctx context.Context, deviceID, _ string) error {
	if a.repo == nil {
		return fmt.Errorf("%w: network access repository unavailable", apperrors.ErrServiceUnavailable)
	}
	existing, err := a.repo.GetDevice(ctx, strings.TrimSpace(deviceID))
	if err != nil {
		return err
	}
	_, err = a.repo.UpdateDevice(ctx, existing.ID, existing.OwnerUserID, domainnetwork.DeviceInput{
		ManagementState: existing.ManagementState,
		Name:            existing.Name,
		SiteID:          existing.SiteID,
		Status:          domainnetwork.DeviceStatusQuarantined,
		PostureStatus:   existing.PostureStatus,
		DeviceType:      existing.DeviceType,
		OwnershipType:   existing.OwnershipType,
	}, time.Now().UTC())
	return err
}

type localAssetBlobStore struct {
	root string
}

func newLocalAssetBlobStore(root string) localAssetBlobStore {
	return localAssetBlobStore{root: filepath.Clean(root)}
}

func (s localAssetBlobStore) resolve(key string) (string, error) {
	cleaned := filepath.Clean("/" + strings.TrimSpace(key))
	target := filepath.Join(s.root, strings.TrimPrefix(cleaned, "/"))
	if !strings.HasPrefix(target, s.root+string(filepath.Separator)) && target != s.root {
		return "", fmt.Errorf("%w: invalid blob key", apperrors.ErrInvalidArgument)
	}
	return target, nil
}

func (s localAssetBlobStore) PutObject(_ context.Context, key, _ string, data []byte) error {
	target, err := s.resolve(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	return os.WriteFile(target, data, 0o600)
}

func (s localAssetBlobStore) GetObject(_ context.Context, key string) ([]byte, error) {
	target, err := s.resolve(key)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(target)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%w: evidence object %q", apperrors.ErrNotFound, key)
		}
		return nil, err
	}
	return data, nil
}
