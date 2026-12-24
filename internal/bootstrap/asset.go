package bootstrap

import (
	"context"
	"fmt"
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
		appasset.WithBlobStore(newPGAssetBlobStore(db)),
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

type pgAssetBlobStore struct {
	db *gorm.DB
}

func newPGAssetBlobStore(db *gorm.DB) pgAssetBlobStore {
	return pgAssetBlobStore{db: db}
}

func (s pgAssetBlobStore) PutObject(ctx context.Context, key, contentType string, data []byte) error {
	cleanKey := strings.TrimPrefix(strings.TrimSpace(key), "/")
	if cleanKey == "" || strings.Contains(cleanKey, "..") {
		return fmt.Errorf("%w: invalid blob key", apperrors.ErrInvalidArgument)
	}
	if s.db == nil {
		return fmt.Errorf("%w: evidence store unavailable", apperrors.ErrServiceUnavailable)
	}
	return s.db.WithContext(ctx).Exec(`
		INSERT INTO public.asset_evidence_blobs (object_key, content_type, data, created_at)
		VALUES (?, ?, ?, now())
		ON CONFLICT (object_key) DO UPDATE SET
			content_type = EXCLUDED.content_type,
			data = EXCLUDED.data,
			created_at = now()
	`, cleanKey, contentType, data).Error
}

func (s pgAssetBlobStore) GetObject(ctx context.Context, key string) ([]byte, error) {
	cleanKey := strings.TrimPrefix(strings.TrimSpace(key), "/")
	if cleanKey == "" || strings.Contains(cleanKey, "..") {
		return nil, fmt.Errorf("%w: invalid blob key", apperrors.ErrInvalidArgument)
	}
	if s.db == nil {
		return nil, fmt.Errorf("%w: evidence store unavailable", apperrors.ErrServiceUnavailable)
	}
	var data []byte
	res := s.db.WithContext(ctx).Raw(`SELECT data FROM public.asset_evidence_blobs WHERE object_key = ?`, cleanKey).Scan(&data)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, fmt.Errorf("%w: evidence object %q", apperrors.ErrNotFound, key)
	}
	return data, nil
}
