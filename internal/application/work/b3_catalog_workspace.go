package work

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	appcontentdlp "github.com/opensoha/soha/internal/application/contentdlp"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainwork "github.com/opensoha/soha/internal/domain/work"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func (s *Service) ListCatalogAssets(ctx context.Context, principal domainidentity.Principal, filter domainwork.CatalogFilter) ([]domainwork.CatalogAsset, error) {
	if _, err := s.authorize(ctx, principal); err != nil {
		return nil, err
	}
	if filter.Kind != "" && !validCatalogKind(filter.Kind) {
		return nil, fmt.Errorf("%w: invalid catalog asset kind", apperrors.ErrInvalidArgument)
	}
	items, err := s.repo.ListCatalogAssets(ctx, filter)
	if err != nil {
		return nil, err
	}
	visible := make([]domainwork.CatalogAsset, 0, len(items))
	for _, item := range items {
		if canViewCatalogAsset(principal, item) {
			visible = append(visible, item)
		}
	}
	return visible, nil
}

func (s *Service) PublishCatalogAsset(ctx context.Context, principal domainidentity.Principal, req domainwork.CatalogAssetPublishRequest) (domainwork.CatalogAsset, error) {
	userID, err := s.authorize(ctx, principal)
	if err != nil {
		return domainwork.CatalogAsset{}, err
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Description = strings.TrimSpace(req.Description)
	req.DefinitionJSON = strings.TrimSpace(req.DefinitionJSON)
	if !validCatalogKind(req.Kind) || !validVisibility(req.Visibility) || req.Name == "" || req.DefinitionJSON == "" {
		return domainwork.CatalogAsset{}, fmt.Errorf("%w: valid kind, visibility, name, and definitionJson are required", apperrors.ErrInvalidArgument)
	}
	if !json.Valid([]byte(req.DefinitionJSON)) {
		return domainwork.CatalogAsset{}, fmt.Errorf("%w: definitionJson must be valid JSON", apperrors.ErrInvalidArgument)
	}
	if req.Visibility == domainwork.VisibilityDepartment && len(req.TargetTeamIDs) == 0 {
		req.TargetTeamIDs = append([]string(nil), principal.Teams...)
		if len(req.TargetTeamIDs) == 0 {
			return domainwork.CatalogAsset{}, fmt.Errorf("%w: targetTeamIds required for department visibility", apperrors.ErrInvalidArgument)
		}
	}
	scanText := req.Name + "\n" + req.Description + "\n" + req.DefinitionJSON
	decision := appcontentdlp.Inspect(ctx, defaultWorkDLPPolicy(), []byte(scanText))
	if decision.Status == "matched" || containsSecretPattern(scanText) {
		return domainwork.CatalogAsset{}, fmt.Errorf("%w: remove secrets or credentials before publishing shared asset", apperrors.ErrInvalidArgument)
	}
	now := s.now()
	asset := domainwork.CatalogAsset{
		ID:             uuid.NewString(),
		OwnerUserID:    userID,
		Kind:           req.Kind,
		Name:           req.Name,
		Description:    req.Description,
		Visibility:     req.Visibility,
		TargetTeamIDs:  dedupeTrim(req.TargetTeamIDs),
		Tags:           dedupeTrim(req.Tags),
		DefinitionJSON: req.DefinitionJSON,
		CloneCount:     0,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := s.repo.CreateCatalogAsset(ctx, asset); err != nil {
		return domainwork.CatalogAsset{}, err
	}
	s.recordAudit(ctx, principal, "catalog.publish", asset.ID, map[string]any{"kind": asset.Kind, "visibility": asset.Visibility})
	return asset, nil
}

func (s *Service) CloneCatalogAsset(ctx context.Context, principal domainidentity.Principal, assetID string) (domainwork.CatalogAssetCloneResult, error) {
	if _, err := s.authorize(ctx, principal); err != nil {
		return domainwork.CatalogAssetCloneResult{}, err
	}
	assetID = strings.TrimSpace(assetID)
	if assetID == "" {
		return domainwork.CatalogAssetCloneResult{}, fmt.Errorf("%w: assetID is required", apperrors.ErrInvalidArgument)
	}
	existing, found, err := s.repo.GetCatalogAsset(ctx, assetID)
	if err != nil {
		return domainwork.CatalogAssetCloneResult{}, err
	}
	if !found || !canViewCatalogAsset(principal, existing) {
		return domainwork.CatalogAssetCloneResult{}, apperrors.ErrNotFound
	}
	now := s.now()
	updated, ok, err := s.repo.IncrementCatalogCloneCount(ctx, assetID, now)
	if err != nil {
		return domainwork.CatalogAssetCloneResult{}, err
	}
	if !ok {
		return domainwork.CatalogAssetCloneResult{}, apperrors.ErrNotFound
	}
	s.recordAudit(ctx, principal, "catalog.clone", assetID, map[string]any{"kind": updated.Kind})
	return domainwork.CatalogAssetCloneResult{
		Asset:        updated,
		IsolatedCopy: true,
		ClonedAt:     now,
	}, nil
}

func (s *Service) ListProjectThreads(ctx context.Context, principal domainidentity.Principal, projectID string) ([]domainwork.ProjectThread, error) {
	userID, err := s.authorize(ctx, principal)
	if err != nil {
		return nil, err
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("%w: projectID is required", apperrors.ErrInvalidArgument)
	}
	return s.repo.ListProjectThreads(ctx, userID, projectID)
}

func (s *Service) CreateProjectThread(ctx context.Context, principal domainidentity.Principal, projectID string, req domainwork.ProjectThreadCreateRequest) (domainwork.ProjectThread, error) {
	userID, err := s.authorize(ctx, principal)
	if err != nil {
		return domainwork.ProjectThread{}, err
	}
	projectID = strings.TrimSpace(projectID)
	req.Title = strings.TrimSpace(req.Title)
	req.Prompt = strings.TrimSpace(req.Prompt)
	if projectID == "" || req.Title == "" || req.Prompt == "" {
		return domainwork.ProjectThread{}, fmt.Errorf("%w: projectID, title, and prompt are required", apperrors.ErrInvalidArgument)
	}
	now := s.now()
	thread := domainwork.ProjectThread{
		ID:              uuid.NewString(),
		ProjectID:       projectID,
		UserID:          userID,
		ParentSessionID: strings.TrimSpace(req.ParentSessionID),
		ParentMessageID: strings.TrimSpace(req.ParentMessageID),
		Title:           req.Title,
		Prompt:          req.Prompt,
		Status:          domainwork.ThreadStatusOpen,
		Summary:         "",
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := s.repo.CreateProjectThread(ctx, thread); err != nil {
		return domainwork.ProjectThread{}, err
	}
	return thread, nil
}

func (s *Service) ResolveProjectThread(ctx context.Context, principal domainidentity.Principal, projectID, threadID string, req domainwork.ProjectThreadResolveRequest) (domainwork.ProjectThread, error) {
	userID, err := s.authorize(ctx, principal)
	if err != nil {
		return domainwork.ProjectThread{}, err
	}
	projectID = strings.TrimSpace(projectID)
	threadID = strings.TrimSpace(threadID)
	req.Summary = strings.TrimSpace(req.Summary)
	status := strings.TrimSpace(req.Status)
	if status == "" {
		status = domainwork.ThreadStatusResolved
	}
	if status != domainwork.ThreadStatusResolved && status != domainwork.ThreadStatusArchived {
		return domainwork.ProjectThread{}, fmt.Errorf("%w: status must be resolved or archived", apperrors.ErrInvalidArgument)
	}
	if projectID == "" || threadID == "" || req.Summary == "" {
		return domainwork.ProjectThread{}, fmt.Errorf("%w: projectID, threadID, and summary are required", apperrors.ErrInvalidArgument)
	}
	thread, found, err := s.repo.ResolveProjectThread(ctx, userID, projectID, threadID, status, req.Summary, s.now())
	if err != nil {
		return domainwork.ProjectThread{}, err
	}
	if !found {
		return domainwork.ProjectThread{}, apperrors.ErrNotFound
	}
	return thread, nil
}

func (s *Service) ListMemories(ctx context.Context, principal domainidentity.Principal, scope, projectID string) ([]domainwork.MemoryItem, error) {
	userID, err := s.authorize(ctx, principal)
	if err != nil {
		return nil, err
	}
	scope = strings.TrimSpace(scope)
	if scope != "" && scope != domainwork.MemoryScopeGlobal && scope != domainwork.MemoryScopeProject {
		return nil, fmt.Errorf("%w: invalid memory scope", apperrors.ErrInvalidArgument)
	}
	return s.repo.ListMemories(ctx, userID, scope, strings.TrimSpace(projectID))
}

func (s *Service) UpsertMemory(ctx context.Context, principal domainidentity.Principal, req domainwork.MemoryUpsertRequest) (domainwork.MemoryItem, error) {
	userID, err := s.authorize(ctx, principal)
	if err != nil {
		return domainwork.MemoryItem{}, err
	}
	req.Title = strings.TrimSpace(req.Title)
	req.Content = strings.TrimSpace(req.Content)
	req.ProjectID = strings.TrimSpace(req.ProjectID)
	if req.Scope != domainwork.MemoryScopeGlobal && req.Scope != domainwork.MemoryScopeProject {
		return domainwork.MemoryItem{}, fmt.Errorf("%w: scope must be global or project", apperrors.ErrInvalidArgument)
	}
	if req.Scope == domainwork.MemoryScopeProject && req.ProjectID == "" {
		return domainwork.MemoryItem{}, fmt.Errorf("%w: projectId is required for project scope memory", apperrors.ErrInvalidArgument)
	}
	if req.Title == "" || req.Content == "" {
		return domainwork.MemoryItem{}, fmt.Errorf("%w: title and content are required", apperrors.ErrInvalidArgument)
	}
	if decision := appcontentdlp.Inspect(ctx, defaultWorkDLPPolicy(), []byte(req.Content)); decision.Status == "matched" || containsSecretPattern(req.Content) {
		return domainwork.MemoryItem{}, fmt.Errorf("%w: remove secrets or credentials before saving memory", apperrors.ErrInvalidArgument)
	}
	id := strings.TrimSpace(req.ID)
	if id == "" {
		id = uuid.NewString()
	}
	now := s.now()
	return s.repo.UpsertMemory(ctx, domainwork.MemoryItem{
		ID:        id,
		UserID:    userID,
		Scope:     req.Scope,
		ProjectID: req.ProjectID,
		Title:     req.Title,
		Content:   req.Content,
		Tags:      dedupeTrim(req.Tags),
		Editable:  true,
		CreatedAt: now,
		UpdatedAt: now,
	})
}

func (s *Service) DeleteMemory(ctx context.Context, principal domainidentity.Principal, memoryID string) (domainwork.DeleteAck, error) {
	userID, err := s.authorize(ctx, principal)
	if err != nil {
		return domainwork.DeleteAck{}, err
	}
	memoryID = strings.TrimSpace(memoryID)
	if memoryID == "" {
		return domainwork.DeleteAck{}, fmt.Errorf("%w: memoryID is required", apperrors.ErrInvalidArgument)
	}
	deleted, err := s.repo.DeleteMemory(ctx, userID, memoryID)
	if err != nil {
		return domainwork.DeleteAck{}, err
	}
	if !deleted {
		return domainwork.DeleteAck{}, apperrors.ErrNotFound
	}
	return domainwork.DeleteAck{ID: memoryID, Deleted: true}, nil
}

func (s *Service) ListMaterials(ctx context.Context, principal domainidentity.Principal, filter domainwork.MaterialFilter) ([]domainwork.MaterialItem, error) {
	userID, err := s.authorize(ctx, principal)
	if err != nil {
		return nil, err
	}
	return s.repo.ListMaterials(ctx, userID, filter)
}

func (s *Service) SetMaterialFavorite(ctx context.Context, principal domainidentity.Principal, artifactID string, req domainwork.MaterialFavoriteRequest) (domainwork.MaterialItem, error) {
	userID, err := s.authorize(ctx, principal)
	if err != nil {
		return domainwork.MaterialItem{}, err
	}
	artifactID = strings.TrimSpace(artifactID)
	if artifactID == "" {
		return domainwork.MaterialItem{}, fmt.Errorf("%w: artifactID is required", apperrors.ErrInvalidArgument)
	}
	item, found, err := s.repo.SetMaterialFavorite(ctx, userID, artifactID, req)
	if err != nil {
		return domainwork.MaterialItem{}, err
	}
	if !found {
		return domainwork.MaterialItem{}, apperrors.ErrNotFound
	}
	return item, nil
}

func validCatalogKind(kind string) bool {
	switch kind {
	case domainwork.CatalogKindAssistant, domainwork.CatalogKindTeam, domainwork.CatalogKindSkill, domainwork.CatalogKindHTTPTool:
		return true
	default:
		return false
	}
}

func validVisibility(v string) bool {
	switch v {
	case domainwork.VisibilityPrivate, domainwork.VisibilityDepartment, domainwork.VisibilityOrganization:
		return true
	default:
		return false
	}
}

func canViewCatalogAsset(principal domainidentity.Principal, asset domainwork.CatalogAsset) bool {
	if asset.Visibility == domainwork.VisibilityOrganization || asset.OwnerUserID == principal.UserID {
		return true
	}
	if asset.Visibility != domainwork.VisibilityDepartment {
		return false
	}
	for _, team := range principal.Teams {
		if slices.Contains(asset.TargetTeamIDs, team) {
			return true
		}
	}
	return false
}

func dedupeTrim(items []string) []string {
	out := make([]string, 0, len(items))
	seen := map[string]struct{}{}
	for _, raw := range items {
		val := strings.TrimSpace(raw)
		if val == "" {
			continue
		}
		if _, exists := seen[val]; exists {
			continue
		}
		seen[val] = struct{}{}
		out = append(out, val)
	}
	return out
}
