package bootstrap

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	spacemaphandler "github.com/opensoha/soha/internal/api/handlers/spacemap"
	apiroutes "github.com/opensoha/soha/internal/api/routes"
	appaigateway "github.com/opensoha/soha/internal/application/aigateway"
	appapphosting "github.com/opensoha/soha/internal/application/apphosting"
	appmesh "github.com/opensoha/soha/internal/application/assistantmesh"
	appdocker "github.com/opensoha/soha/internal/application/docker"
	appnetworkaccess "github.com/opensoha/soha/internal/application/networkaccess"
	appsettings "github.com/opensoha/soha/internal/application/settings"
	appspacemap "github.com/opensoha/soha/internal/application/spacemap"
	domainmesh "github.com/opensoha/soha/internal/domain/assistantmesh"
	identity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
	spacemaprepo "github.com/opensoha/soha/internal/repository/spacemap"
	"gorm.io/gorm"
)

const (
	spaceMapDemoPageSize = 100
	spaceMapDemoMaxItems = 200
)

// wireSpaceMap binds the portal space map handler to its owned persistence and
// to the existing source modules. Sources are left nil when their module is not
// configured so the showcase reports them as unavailable instead of guessing.
func wireSpaceMap(deps *apiroutes.Dependencies, db *gorm.DB, core *coreServices, delivery *deliveryServices, gateway *gatewayServices, heya *portalHeyaSource) {
	if deps == nil || db == nil || core == nil {
		return
	}
	var knowledge appspacemap.KnowledgeSource
	var visits appspacemap.AssistantVisitSource
	if heya != nil && heya.assets != nil {
		knowledge = spaceMapKnowledgeSource{mesh: heya.assets}
	}
	if heya != nil && heya.reception != nil && heya.visitStore != nil && heya.visitModuleEnabled != nil {
		visits = heya
	}
	var auditor appspacemap.AuditRecorder
	if core.auditService != nil {
		auditor = core.auditService
	}
	var demos appspacemap.DemoSource
	if core.appHostingService != nil {
		demos = spaceMapDemoSource{hosting: core.appHostingService}
	}
	var docker *appdocker.Service
	if delivery != nil {
		docker = delivery.dockerService
	}
	service := appspacemap.New(
		spacemaprepo.New(db),
		core.permissionResolver,
		spaceMapResourceSource{docker: docker, network: core.networkAccessService},
		knowledge,
		demos,
		auditor,
		visits,
	)
	if gateway != nil && gateway.aiGatewayService != nil {
		service.SetSeatMapAIConverter(spaceMapAIConverter{
			gateway:  gateway.aiGatewayService,
			settings: core.settingsService,
		})
	}
	deps.SpaceMap = spacemaphandler.New(service, service)
}

type spaceMapAIConverter struct {
	gateway  *appaigateway.Service
	settings *appsettings.Service
}

func (c spaceMapAIConverter) ConvertSeatMap(
	ctx context.Context,
	principal identity.Principal,
	req appspacemap.SeatMapAIRequest,
) (appspacemap.SeatMapAIResponse, error) {
	if c.gateway == nil {
		return appspacemap.SeatMapAIResponse{}, apperrors.ErrServiceUnavailable
	}
	var publicModel, routeID, endpoint string
	if c.settings != nil {
		if cfg, err := c.settings.ResolveAIWorkbenchSettings(ctx); err == nil {
			publicModel = strings.TrimSpace(cfg.DefaultPublicModel)
			routeID = strings.TrimSpace(cfg.DefaultRouteID)
			endpoint = strings.TrimSpace(cfg.DefaultEndpoint)
		}
	}
	if publicModel == "" && routeID == "" {
		if options, err := c.gateway.ListWorkbenchModels(ctx, principal, endpoint); err == nil && len(options) > 0 {
			publicModel = strings.TrimSpace(options[0].PublicModel)
		}
	}
	if publicModel == "" && routeID == "" {
		return appspacemap.SeatMapAIResponse{}, apperrors.ErrServiceUnavailable
	}
	userMsg := appaigateway.WorkbenchRelayMessage{
		Role:    "user",
		Content: req.UserPrompt,
	}
	if strings.TrimSpace(req.ImageDataURL) != "" {
		userMsg.Images = []string{req.ImageDataURL}
	}
	resp, err := c.gateway.InvokeWorkbenchModel(ctx, principal, appaigateway.WorkbenchRelayRequest{
		PublicModel:     publicModel,
		RouteID:         routeID,
		Endpoint:        endpoint,
		MaxOutputTokens: 4096,
		Mode:            "space-map-ai",
		Messages: []appaigateway.WorkbenchRelayMessage{
			{Role: "system", Content: req.SystemPrompt},
			userMsg,
		},
		Metadata: map[string]any{
			"feature": "space-map",
		},
	})
	if err != nil {
		return appspacemap.SeatMapAIResponse{}, err
	}
	return appspacemap.SeatMapAIResponse{
		Content:   resp.Content,
		Model:     resp.PublicModel,
		RequestID: resp.RequestID,
	}, nil
}

type spaceMapVisitStore interface {
	ListVisitMetadata(context.Context, domainmesh.VisitQuery) (domainmesh.VisitProjection, error)
}

func (s *portalHeyaSource) AuthorizeVisitMetadata(ctx context.Context, principal identity.Principal, reviewer bool) error {
	if !s.visitModuleEnabled() {
		return apperrors.ErrServiceUnavailable
	}
	return s.reception.AuthorizeVisitMetadata(ctx, principal, reviewer)
}

func (s *portalHeyaSource) ListVisitMetadata(ctx context.Context, query domainmesh.VisitQuery) (domainmesh.VisitProjection, error) {
	return s.visitStore.ListVisitMetadata(ctx, query)
}

// spaceMapResourceSource reuses the owning module read APIs so a mapped
// resource is only reported when the caller may already read it.
type spaceMapResourceSource struct {
	docker  *appdocker.Service
	network *appnetworkaccess.Service
}

func (s spaceMapResourceSource) Status(ctx context.Context, principal identity.Principal, kind appspacemap.ResourceKind, id string) (string, bool, error) {
	switch kind {
	case appspacemap.ResourceKindDockerHost:
		if s.docker == nil {
			return "", false, nil
		}
		host, err := s.docker.GetHost(ctx, principal, id)
		if err != nil {
			return "", false, spaceMapVisibilityError(err)
		}
		return host.Status, true, nil
	case appspacemap.ResourceKindNASBinding:
		if s.network == nil {
			return "", false, nil
		}
		binding, err := s.network.GetNASBinding(ctx, principal, id)
		if err != nil {
			return "", false, spaceMapVisibilityError(err)
		}
		return binding.Status, true, nil
	default:
		return "", false, nil
	}
}

// spaceMapVisibilityError turns a hidden or missing source record into a
// non-visible result without leaking which condition applied.
func spaceMapVisibilityError(err error) error {
	if errors.Is(err, apperrors.ErrNotFound) || errors.Is(err, apperrors.ErrAccessDenied) || errors.Is(err, apperrors.ErrUnauthorized) {
		return nil
	}
	return err
}

// spaceMapKnowledgeSource projects only published assistant mesh assets for the
// seat occupant, never drafts, review items, or global listings.
type spaceMapKnowledgeSource struct {
	mesh *appmesh.Service
}

func (s spaceMapKnowledgeSource) PublishedByAuthor(ctx context.Context, principal identity.Principal, authorUserID string) ([]appspacemap.KnowledgeAsset, error) {
	assets, err := s.mesh.ListPublishedByAuthor(ctx, principal, authorUserID)
	if err != nil {
		return nil, err
	}
	items := make([]appspacemap.KnowledgeAsset, 0, len(assets))
	for _, asset := range assets {
		items = append(items, appspacemap.KnowledgeAsset{
			Kind:          asset.Kind,
			KnowledgeItem: appspacemap.KnowledgeItem{ID: asset.ID, Title: asset.Title, Summary: asset.Summary},
		})
	}
	return items, nil
}

// spaceMapDemoSource projects portal-visible hosted apps authored by the seat
// occupant. Only safe outward links are emitted.
type spaceMapDemoSource struct {
	hosting *appapphosting.Service
}

func (s spaceMapDemoSource) DemosByAuthor(ctx context.Context, principal identity.Principal, authorUserID string) ([]appspacemap.Demo, error) {
	authorUserID = strings.TrimSpace(authorUserID)
	if authorUserID == "" {
		return []appspacemap.Demo{}, nil
	}
	demos := make([]appspacemap.Demo, 0, 8)
	for offset := 0; offset < spaceMapDemoMaxItems; offset += spaceMapDemoPageSize {
		catalog, err := s.hosting.ListPortalApps(ctx, principal, sohaapi.ListPortalHostedAppsParams{
			AuthorUserID: authorUserID,
			Limit:        spaceMapDemoPageSize,
			Offset:       offset,
		})
		if err != nil {
			return nil, err
		}
		for _, item := range catalog.Items {
			accessURL, ok := safeSpaceMapDemoURL(item.URL)
			if !ok {
				continue
			}
			title := strings.TrimSpace(item.Name)
			if title == "" {
				title = strings.TrimSpace(item.DNSLabel)
			}
			if title == "" {
				title = item.ID
			}
			demos = append(demos, appspacemap.Demo{ID: item.ID, Title: title, AccessURL: accessURL})
		}
		if len(catalog.Items) < spaceMapDemoPageSize || offset+len(catalog.Items) >= catalog.Total {
			break
		}
	}
	return demos, nil
}

// safeSpaceMapDemoURL accepts absolute http(s) links or a single-leading-slash
// application path. Protocol-relative and other schemes are rejected.
func safeSpaceMapDemoURL(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	if parsed.Scheme != "" {
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			return "", false
		}
		if parsed.Host == "" {
			return "", false
		}
		return raw, true
	}
	if !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return "", false
	}
	return raw, true
}
