package work

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	domainwork "github.com/opensoha/soha/internal/domain/work"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"gorm.io/gorm"
)

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return append([]string(nil), in...)
}

func payloadString(m map[string]any, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func payloadInt64(m map[string]any, key string) int64 {
	if v, ok := m[key].(float64); ok {
		return int64(v)
	}
	return 0
}

func (r *MemoryRepository) ensureMemorySessionLocked(userID, deviceID, externalSessionID string, ts time.Time) domainwork.AdminSessionSummary {
	k := userID + "\x00" + externalSessionID
	if s, ok := r.sessionRecs[k]; ok {
		return s
	}
	return domainwork.AdminSessionSummary{
		ID:                uuid.NewString(),
		UserID:            userID,
		DeviceID:          deviceID,
		ExternalSessionID: externalSessionID,
		Tags:              []string{},
		TeamIDs:           []string{},
		DLPStatus:         "clean",
		DLPDataLevel:      "unclassified",
		Status:            "active",
		LastActivityAt:    ts,
	}
}

func (r *MemoryRepository) projectMemoryEntityLocked(record domainwork.SyncEventRecord) {
	payload := map[string]any{}
	_ = json.Unmarshal([]byte(record.PayloadJSON), &payload)
	switch record.EntityType {
	case domainwork.EntitySession:
		r.projectMemorySessionLocked(record, payload)
	case domainwork.EntityMessage:
		msgKey := record.UserID + "\x00" + record.EntityID
		if _, dup := r.seenMsgIDs[msgKey]; dup {
			return
		}
		r.seenMsgIDs[msgKey] = struct{}{}
		sk := record.UserID + "\x00" + record.SessionID
		s := r.ensureMemorySessionLocked(record.UserID, record.DeviceID, record.SessionID, record.OccurredAt)
		s.MessageCount++
		if len(s.Tags) == 0 && len(record.Tags) > 0 {
			s.Tags = nonNilStrings(record.Tags)
		}
		if len(s.TeamIDs) == 0 && len(record.TeamIDs) > 0 {
			s.TeamIDs = nonNilStrings(record.TeamIDs)
		}
		if record.DLPStatus == "matched" {
			s.DLPStatus = "matched"
			s.DLPDataLevel = record.DLPDataLevel
		}
		if record.OccurredAt.After(s.LastActivityAt) {
			s.LastActivityAt = record.OccurredAt
		}
		r.sessionRecs[sk] = s
		r.messageRecs[s.ID] = append(r.messageRecs[s.ID], domainwork.RawSessionMessage{
			ExternalMessageID: record.EntityID,
			Role:              payloadString(payload, "role"),
			Content:           payloadString(payload, "content"),
			ModelID:           payloadString(payload, "modelId"),
			FeedbackKind:      payloadString(payload, "feedbackKind"),
			DLPStatus:         record.DLPStatus,
			DLPDataLevel:      record.DLPDataLevel,
			OccurredAt:        record.OccurredAt,
		})
	case domainwork.EntityToolTrace:
		tk := record.UserID + "\x00" + record.EntityID
		if _, dup := r.seenTraceIDs[tk]; dup {
			return
		}
		r.seenTraceIDs[tk] = struct{}{}
		sk := record.UserID + "\x00" + record.SessionID
		s := r.ensureMemorySessionLocked(record.UserID, record.DeviceID, record.SessionID, record.OccurredAt)
		s.ToolTraceCount++
		if len(s.Tags) == 0 && len(record.Tags) > 0 {
			s.Tags = nonNilStrings(record.Tags)
		}
		if len(s.TeamIDs) == 0 && len(record.TeamIDs) > 0 {
			s.TeamIDs = nonNilStrings(record.TeamIDs)
		}
		if record.OccurredAt.After(s.LastActivityAt) {
			s.LastActivityAt = record.OccurredAt
		}
		r.sessionRecs[sk] = s
		r.traceRecs[s.ID] = append(r.traceRecs[s.ID], domainwork.AdminSessionToolTrace{
			ExternalTraceID: record.EntityID,
			ToolName:        payloadString(payload, "toolName"),
			PermissionMode:  payloadString(payload, "permissionMode"),
			Status:          payloadString(payload, "status"),
			DurationMs:      payloadInt64(payload, "durationMs"),
			DLPStatus:       record.DLPStatus,
			OccurredAt:      record.OccurredAt,
		})
	}
}

func (r *MemoryRepository) projectMemorySessionLocked(record domainwork.SyncEventRecord, payload map[string]any) {
	k := record.UserID + "\x00" + record.EntityID
	s := r.ensureMemorySessionLocked(record.UserID, record.DeviceID, record.EntityID, record.OccurredAt)
	if title := payloadString(payload, "title"); title != "" {
		s.Title = title
	}
	if record.WorkspacePath != "" {
		s.WorkspacePath = record.WorkspacePath
	}
	if len(record.Tags) > 0 {
		s.Tags = nonNilStrings(record.Tags)
	}
	if len(record.TeamIDs) > 0 {
		s.TeamIDs = nonNilStrings(record.TeamIDs)
	}
	if record.DLPStatus == "matched" {
		s.DLPStatus = "matched"
		s.DLPDataLevel = record.DLPDataLevel
	}
	if record.OccurredAt.After(s.LastActivityAt) {
		s.LastActivityAt = record.OccurredAt
	}
	r.sessionRecs[k] = s
}

func (r *MemoryRepository) ListCatalogAssets(_ context.Context, filter domainwork.CatalogFilter) ([]domainwork.CatalogAsset, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	q := strings.ToLower(strings.TrimSpace(filter.Search))
	out := make([]domainwork.CatalogAsset, 0, len(r.catalog))
	for _, a := range r.catalog {
		if filter.Kind != "" && a.Kind != filter.Kind {
			continue
		}
		if filter.TeamID != "" && a.Visibility != domainwork.VisibilityOrganization && !slices.Contains(a.TargetTeamIDs, filter.TeamID) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(a.Name+" "+a.Description), q) {
			continue
		}
		out = append(out, cloneCatalogAsset(a))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

func (r *MemoryRepository) CreateCatalogAsset(_ context.Context, asset domainwork.CatalogAsset) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.catalog[asset.ID] = cloneCatalogAsset(asset)
	return nil
}

func (r *MemoryRepository) GetCatalogAsset(_ context.Context, assetID string) (domainwork.CatalogAsset, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.catalog[assetID]
	if !ok {
		return domainwork.CatalogAsset{}, false, nil
	}
	return cloneCatalogAsset(a), true, nil
}

func (r *MemoryRepository) IncrementCatalogCloneCount(_ context.Context, assetID string, now time.Time) (domainwork.CatalogAsset, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.catalog[assetID]
	if !ok {
		return domainwork.CatalogAsset{}, false, nil
	}
	a.CloneCount++
	a.UpdatedAt = now
	r.catalog[assetID] = a
	return cloneCatalogAsset(a), true, nil
}

func cloneCatalogAsset(a domainwork.CatalogAsset) domainwork.CatalogAsset {
	a.TargetTeamIDs = nonNilStrings(a.TargetTeamIDs)
	a.Tags = nonNilStrings(a.Tags)
	return a
}

func (r *MemoryRepository) ListProjectThreads(_ context.Context, userID, projectID string) ([]domainwork.ProjectThread, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []domainwork.ProjectThread{}
	for _, t := range r.threads {
		if t.UserID == userID && t.ProjectID == projectID {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

func (r *MemoryRepository) CreateProjectThread(_ context.Context, thread domainwork.ProjectThread) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.threads[thread.ID] = thread
	return nil
}

func (r *MemoryRepository) ResolveProjectThread(_ context.Context, userID, projectID, threadID, status, summary string, now time.Time) (domainwork.ProjectThread, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.threads[threadID]
	if !ok || t.UserID != userID || t.ProjectID != projectID {
		return domainwork.ProjectThread{}, false, nil
	}
	t.Status = status
	t.Summary = summary
	t.UpdatedAt = now
	r.threads[threadID] = t
	return t, true, nil
}

func (r *MemoryRepository) ListMemories(_ context.Context, userID, scope, projectID string) ([]domainwork.MemoryItem, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []domainwork.MemoryItem{}
	for _, m := range r.memories {
		if m.UserID != userID {
			continue
		}
		if scope != "" && m.Scope != scope {
			continue
		}
		if projectID != "" && m.ProjectID != projectID {
			continue
		}
		m.Tags = nonNilStrings(m.Tags)
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

func (r *MemoryRepository) UpsertMemory(_ context.Context, item domainwork.MemoryItem) (domainwork.MemoryItem, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	item.Tags = nonNilStrings(item.Tags)
	if existing, ok := r.memories[item.ID]; ok {
		if existing.UserID != item.UserID {
			return domainwork.MemoryItem{}, apperrors.ErrNotFound
		}
		item.CreatedAt = existing.CreatedAt
	}
	r.memories[item.ID] = item
	return item, nil
}

func (r *MemoryRepository) DeleteMemory(_ context.Context, userID, memoryID string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	m, ok := r.memories[memoryID]
	if !ok || m.UserID != userID {
		return false, nil
	}
	delete(r.memories, memoryID)
	return true, nil
}

func toMaterialItem(a domainwork.ArtifactRecord) domainwork.MaterialItem {
	spaceName := a.SpaceName
	if spaceName == "" {
		spaceName = "default"
	}
	category := a.Category
	if category == "" {
		category = "document"
	}
	sourceMsgID := a.SourceMessageID
	if sourceMsgID == "" {
		sourceMsgID = a.ExternalMessageID
	}
	return domainwork.MaterialItem{
		ArtifactID:      a.ID,
		UserID:          a.UserID,
		FileName:        a.FileName,
		MimeType:        a.MimeType,
		SizeBytes:       a.SizeBytes,
		ContentSHA256:   a.ContentSHA256,
		SourceSessionID: a.ExternalSessionID,
		SourceMessageID: sourceMsgID,
		SpaceName:       spaceName,
		Category:        category,
		Favorite:        a.Favorite,
		DLPStatus:       a.DLPStatus,
		CreatedAt:       a.CreatedAt,
	}
}

func (r *MemoryRepository) ListMaterials(_ context.Context, userID string, filter domainwork.MaterialFilter) ([]domainwork.MaterialItem, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	q := strings.ToLower(strings.TrimSpace(filter.Search))
	out := []domainwork.MaterialItem{}
	for _, a := range r.artifacts {
		if a.UserID != userID {
			continue
		}
		item := toMaterialItem(a)
		if filter.SpaceName != "" && item.SpaceName != filter.SpaceName {
			continue
		}
		if filter.Category != "" && item.Category != filter.Category {
			continue
		}
		if filter.FavoriteOnly && !item.Favorite {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(item.FileName+" "+item.SpaceName), q) {
			continue
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (r *MemoryRepository) SetMaterialFavorite(_ context.Context, userID, artifactID string, req domainwork.MaterialFavoriteRequest) (domainwork.MaterialItem, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.artifacts[artifactID]
	if !ok || a.UserID != userID {
		return domainwork.MaterialItem{}, false, nil
	}
	a.Favorite = req.Favorite
	if s := strings.TrimSpace(req.SpaceName); s != "" {
		a.SpaceName = s
	}
	if c := strings.TrimSpace(req.Category); c != "" {
		a.Category = c
	}
	r.artifacts[artifactID] = a
	return toMaterialItem(a), true, nil
}

func (r *MemoryRepository) GetAdminOverview(_ context.Context) (domainwork.AdminOverview, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ov := domainwork.AdminOverview{
		SharedAssets: len(r.catalog),
		TeamAdoption: []domainwork.TeamAdoptionItem{},
		TopAssets:    []domainwork.TopAssetItem{},
	}
	for _, d := range r.devices {
		if d.Status == domainwork.DeviceStatusActive {
			ov.ActiveDevices++
		}
	}
	teamUsers := map[string]map[string]struct{}{}
	teamStats := map[string]*domainwork.TeamAdoptionItem{}
	for _, s := range r.sessionRecs {
		ov.TotalSessions++
		ov.TotalMessages += s.MessageCount
		ov.TotalToolTraces += s.ToolTraceCount
		if s.DLPStatus == "matched" {
			ov.DLPAlerts++
		}
		teams := s.TeamIDs
		if len(teams) == 0 {
			teams = []string{"unassigned"}
		}
		for _, tid := range teams {
			item, ok := teamStats[tid]
			if !ok {
				item = &domainwork.TeamAdoptionItem{TeamID: tid}
				teamStats[tid] = item
				teamUsers[tid] = map[string]struct{}{}
			}
			teamUsers[tid][s.UserID] = struct{}{}
			item.SessionsCount++
			item.MessagesCount += s.MessageCount
			if s.DLPStatus == "matched" {
				item.DLPAlerts++
			}
		}
	}
	for tid, item := range teamStats {
		item.ActiveUsers = len(teamUsers[tid])
		ov.TeamAdoption = append(ov.TeamAdoption, *item)
	}
	sort.Slice(ov.TeamAdoption, func(i, j int) bool { return ov.TeamAdoption[i].SessionsCount > ov.TeamAdoption[j].SessionsCount })
	for _, list := range r.extractions {
		for _, ex := range list {
			switch ex.TargetKind {
			case domainwork.ExtractionKindSkill:
				ov.ExtractedSkills++
			case domainwork.ExtractionKindDataset:
				ov.PromotedDatasets++
			}
		}
	}
	for _, a := range r.catalog {
		ov.TopAssets = append(ov.TopAssets, domainwork.TopAssetItem{
			AssetID: a.ID, Name: a.Name, Kind: a.Kind, Visibility: a.Visibility, CloneCount: a.CloneCount,
		})
	}
	sort.Slice(ov.TopAssets, func(i, j int) bool { return ov.TopAssets[i].CloneCount > ov.TopAssets[j].CloneCount })
	if len(ov.TopAssets) > 10 {
		ov.TopAssets = ov.TopAssets[:10]
	}
	return ov, nil
}

func (r *MemoryRepository) ListAdminSessions(_ context.Context, filter domainwork.AdminSessionFilter) ([]domainwork.AdminSessionSummary, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	q := strings.ToLower(strings.TrimSpace(filter.Search))
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	out := []domainwork.AdminSessionSummary{}
	for _, s := range r.sessionRecs {
		if filter.UserID != "" && s.UserID != filter.UserID {
			continue
		}
		if filter.DLPStatus != "" && s.DLPStatus != filter.DLPStatus {
			continue
		}
		if filter.Tag != "" && !slices.Contains(s.Tags, filter.Tag) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(s.Title+" "+s.ExternalSessionID+" "+s.WorkspacePath+" "+strings.Join(s.Tags, " ")), q) {
			continue
		}
		s.Tags = nonNilStrings(s.Tags)
		s.TeamIDs = nonNilStrings(s.TeamIDs)
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastActivityAt.After(out[j].LastActivityAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (r *MemoryRepository) GetAdminSessionRaw(_ context.Context, sessionID string) (domainwork.RawSessionDetail, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.sessionRecs {
		if s.ID == sessionID || s.ExternalSessionID == sessionID {
			s.Tags = nonNilStrings(s.Tags)
			s.TeamIDs = nonNilStrings(s.TeamIDs)
			msgs := append([]domainwork.RawSessionMessage(nil), r.messageRecs[s.ID]...)
			traces := append([]domainwork.AdminSessionToolTrace(nil), r.traceRecs[s.ID]...)
			exts := append([]domainwork.ExtractionRecord(nil), r.extractions[s.ID]...)
			if msgs == nil {
				msgs = []domainwork.RawSessionMessage{}
			}
			if traces == nil {
				traces = []domainwork.AdminSessionToolTrace{}
			}
			if exts == nil {
				exts = []domainwork.ExtractionRecord{}
			}
			return domainwork.RawSessionDetail{Session: s, Messages: msgs, ToolTraces: traces, Extractions: exts}, true, nil
		}
	}
	return domainwork.RawSessionDetail{}, false, nil
}

func (r *MemoryRepository) UpdateSessionTags(_ context.Context, sessionID string, tags []string, _ time.Time) (domainwork.AdminSessionSummary, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, s := range r.sessionRecs {
		if s.ID == sessionID || s.ExternalSessionID == sessionID {
			s.Tags = nonNilStrings(tags)
			s.TeamIDs = nonNilStrings(s.TeamIDs)
			r.sessionRecs[k] = s
			return s, true, nil
		}
	}
	return domainwork.AdminSessionSummary{}, false, nil
}

func (r *MemoryRepository) CreateExtractionRecord(_ context.Context, record domainwork.ExtractionRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.extractions[record.SessionID] = append(r.extractions[record.SessionID], record)
	return nil
}

// ── GORM Postgres rows & methods ──────────────────────────────────────────

type catalogAssetRow struct {
	ID             string    `gorm:"column:id;primaryKey"`
	OwnerUserID    string    `gorm:"column:owner_user_id"`
	Kind           string    `gorm:"column:kind"`
	Name           string    `gorm:"column:name"`
	Description    string    `gorm:"column:description"`
	Visibility     string    `gorm:"column:visibility"`
	TargetTeamJSON string    `gorm:"column:target_team_ids_json"`
	TagsJSON       string    `gorm:"column:tags_json"`
	DefinitionJSON string    `gorm:"column:definition_json"`
	CloneCount     int       `gorm:"column:clone_count"`
	CreatedAt      time.Time `gorm:"column:created_at"`
	UpdatedAt      time.Time `gorm:"column:updated_at"`
}

func (catalogAssetRow) TableName() string { return "work_catalog_assets" }

func (row catalogAssetRow) toDomain() domainwork.CatalogAsset {
	var teams, tags []string
	_ = json.Unmarshal([]byte(row.TargetTeamJSON), &teams)
	_ = json.Unmarshal([]byte(row.TagsJSON), &tags)
	return domainwork.CatalogAsset{
		ID: row.ID, OwnerUserID: row.OwnerUserID, Kind: row.Kind, Name: row.Name,
		Description: row.Description, Visibility: row.Visibility,
		TargetTeamIDs: nonNilStrings(teams), Tags: nonNilStrings(tags),
		DefinitionJSON: row.DefinitionJSON, CloneCount: row.CloneCount,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

type projectThreadRow struct {
	ID              string    `gorm:"column:id;primaryKey"`
	ProjectID       string    `gorm:"column:project_id"`
	UserID          string    `gorm:"column:user_id"`
	ParentSessionID string    `gorm:"column:parent_session_id"`
	ParentMessageID string    `gorm:"column:parent_message_id"`
	Title           string    `gorm:"column:title"`
	Prompt          string    `gorm:"column:prompt"`
	Status          string    `gorm:"column:status"`
	Summary         string    `gorm:"column:summary"`
	CreatedAt       time.Time `gorm:"column:created_at"`
	UpdatedAt       time.Time `gorm:"column:updated_at"`
}

func (projectThreadRow) TableName() string { return "work_project_threads" }

func (row projectThreadRow) toDomain() domainwork.ProjectThread {
	return domainwork.ProjectThread{
		ID: row.ID, ProjectID: row.ProjectID, UserID: row.UserID,
		ParentSessionID: row.ParentSessionID, ParentMessageID: row.ParentMessageID,
		Title: row.Title, Prompt: row.Prompt, Status: row.Status, Summary: row.Summary,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

type memoryRow struct {
	ID        string    `gorm:"column:id;primaryKey"`
	UserID    string    `gorm:"column:user_id"`
	Scope     string    `gorm:"column:scope"`
	ProjectID string    `gorm:"column:project_id"`
	Title     string    `gorm:"column:title"`
	Content   string    `gorm:"column:content"`
	TagsJSON  string    `gorm:"column:tags_json"`
	CreatedAt time.Time `gorm:"column:created_at"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
}

func (memoryRow) TableName() string { return "work_memories" }

func (row memoryRow) toDomain() domainwork.MemoryItem {
	var tags []string
	_ = json.Unmarshal([]byte(row.TagsJSON), &tags)
	return domainwork.MemoryItem{
		ID: row.ID, UserID: row.UserID, Scope: row.Scope, ProjectID: row.ProjectID,
		Title: row.Title, Content: row.Content, Tags: nonNilStrings(tags),
		Editable: true, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

type sessionRow struct {
	ID                string    `gorm:"column:id;primaryKey"`
	UserID            string    `gorm:"column:user_id"`
	DeviceID          string    `gorm:"column:device_id"`
	ExternalSessionID string    `gorm:"column:external_session_id"`
	Title             string    `gorm:"column:title"`
	WorkspacePath     string    `gorm:"column:workspace_path"`
	TagsJSON          string    `gorm:"column:tags_json"`
	TeamIDsJSON       string    `gorm:"column:team_ids_json"`
	DLPStatus         string    `gorm:"column:dlp_status"`
	DLPDataLevel      string    `gorm:"column:dlp_data_level"`
	Status            string    `gorm:"column:status"`
	MessageCount      int       `gorm:"column:message_count"`
	ToolTraceCount    int       `gorm:"column:tool_trace_count"`
	LastActivityAt    time.Time `gorm:"column:last_activity_at"`
}

func (sessionRow) TableName() string { return "work_sessions" }

func (row sessionRow) toDomain() domainwork.AdminSessionSummary {
	var tags, teamIDs []string
	_ = json.Unmarshal([]byte(row.TagsJSON), &tags)
	_ = json.Unmarshal([]byte(row.TeamIDsJSON), &teamIDs)
	return domainwork.AdminSessionSummary{
		ID: row.ID, UserID: row.UserID, DeviceID: row.DeviceID, ExternalSessionID: row.ExternalSessionID,
		Title: row.Title, WorkspacePath: row.WorkspacePath,
		Tags: nonNilStrings(tags), TeamIDs: nonNilStrings(teamIDs),
		DLPStatus: row.DLPStatus, DLPDataLevel: row.DLPDataLevel, Status: row.Status,
		MessageCount: row.MessageCount, ToolTraceCount: row.ToolTraceCount, LastActivityAt: row.LastActivityAt,
	}
}

type extractionRow struct {
	ID            string    `gorm:"column:id;primaryKey"`
	SessionID     string    `gorm:"column:session_id"`
	TargetKind    string    `gorm:"column:target_kind"`
	TargetID      string    `gorm:"column:target_id"`
	TargetVersion string    `gorm:"column:target_version"`
	Format        string    `gorm:"column:format"`
	CreatedBy     string    `gorm:"column:created_by"`
	Summary       string    `gorm:"column:summary"`
	CreatedAt     time.Time `gorm:"column:created_at"`
}

func (extractionRow) TableName() string { return "work_extraction_records" }

func (r *GORMRepository) ListCatalogAssets(ctx context.Context, filter domainwork.CatalogFilter) ([]domainwork.CatalogAsset, error) {
	tx := r.db.WithContext(ctx).Model(&catalogAssetRow{})
	if filter.Kind != "" {
		tx = tx.Where("kind = ?", filter.Kind)
	}
	if q := strings.TrimSpace(filter.Search); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		tx = tx.Where("LOWER(name) LIKE ? OR LOWER(description) LIKE ?", like, like)
	}
	var rows []catalogAssetRow
	if err := tx.Order("updated_at DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]domainwork.CatalogAsset, 0, len(rows))
	for _, row := range rows {
		a := row.toDomain()
		if filter.TeamID != "" && a.Visibility != domainwork.VisibilityOrganization && !slices.Contains(a.TargetTeamIDs, filter.TeamID) {
			continue
		}
		out = append(out, a)
	}
	return out, nil
}

func (r *GORMRepository) CreateCatalogAsset(ctx context.Context, asset domainwork.CatalogAsset) error {
	teamsJSON, _ := json.Marshal(nonNilStrings(asset.TargetTeamIDs))
	tagsJSON, _ := json.Marshal(nonNilStrings(asset.Tags))
	row := catalogAssetRow{
		ID: asset.ID, OwnerUserID: asset.OwnerUserID, Kind: asset.Kind, Name: asset.Name,
		Description: asset.Description, Visibility: asset.Visibility,
		TargetTeamJSON: string(teamsJSON), TagsJSON: string(tagsJSON),
		DefinitionJSON: asset.DefinitionJSON, CloneCount: asset.CloneCount,
		CreatedAt: asset.CreatedAt, UpdatedAt: asset.UpdatedAt,
	}
	return r.db.WithContext(ctx).Create(&row).Error
}

func (r *GORMRepository) GetCatalogAsset(ctx context.Context, assetID string) (domainwork.CatalogAsset, bool, error) {
	var row catalogAssetRow
	err := r.db.WithContext(ctx).Where("id = ?", assetID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domainwork.CatalogAsset{}, false, nil
	}
	if err != nil {
		return domainwork.CatalogAsset{}, false, err
	}
	return row.toDomain(), true, nil
}

func (r *GORMRepository) IncrementCatalogCloneCount(ctx context.Context, assetID string, now time.Time) (domainwork.CatalogAsset, bool, error) {
	var row catalogAssetRow
	res := r.db.WithContext(ctx).Model(&catalogAssetRow{}).Where("id = ?", assetID).
		Updates(map[string]any{"clone_count": gorm.Expr("clone_count + 1"), "updated_at": now})
	if res.Error != nil {
		return domainwork.CatalogAsset{}, false, res.Error
	}
	if res.RowsAffected == 0 {
		return domainwork.CatalogAsset{}, false, nil
	}
	if err := r.db.WithContext(ctx).Where("id = ?", assetID).First(&row).Error; err != nil {
		return domainwork.CatalogAsset{}, false, err
	}
	return row.toDomain(), true, nil
}

func (r *GORMRepository) ListProjectThreads(ctx context.Context, userID, projectID string) ([]domainwork.ProjectThread, error) {
	var rows []projectThreadRow
	if err := r.db.WithContext(ctx).Where("user_id = ? AND project_id = ?", userID, projectID).Order("updated_at DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]domainwork.ProjectThread, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.toDomain())
	}
	return out, nil
}

func (r *GORMRepository) CreateProjectThread(ctx context.Context, thread domainwork.ProjectThread) error {
	row := projectThreadRow{
		ID: thread.ID, ProjectID: thread.ProjectID, UserID: thread.UserID,
		ParentSessionID: thread.ParentSessionID, ParentMessageID: thread.ParentMessageID,
		Title: thread.Title, Prompt: thread.Prompt, Status: thread.Status, Summary: thread.Summary,
		CreatedAt: thread.CreatedAt, UpdatedAt: thread.UpdatedAt,
	}
	return r.db.WithContext(ctx).Create(&row).Error
}

func (r *GORMRepository) ResolveProjectThread(ctx context.Context, userID, projectID, threadID, status, summary string, now time.Time) (domainwork.ProjectThread, bool, error) {
	var row projectThreadRow
	res := r.db.WithContext(ctx).Model(&projectThreadRow{}).
		Where("id = ? AND user_id = ? AND project_id = ?", threadID, userID, projectID).
		Updates(map[string]any{"status": status, "summary": summary, "updated_at": now})
	if res.Error != nil {
		return domainwork.ProjectThread{}, false, res.Error
	}
	if res.RowsAffected == 0 {
		return domainwork.ProjectThread{}, false, nil
	}
	if err := r.db.WithContext(ctx).Where("id = ?", threadID).First(&row).Error; err != nil {
		return domainwork.ProjectThread{}, false, err
	}
	return row.toDomain(), true, nil
}

func (r *GORMRepository) ListMemories(ctx context.Context, userID, scope, projectID string) ([]domainwork.MemoryItem, error) {
	tx := r.db.WithContext(ctx).Model(&memoryRow{}).Where("user_id = ?", userID)
	if scope != "" {
		tx = tx.Where("scope = ?", scope)
	}
	if projectID != "" {
		tx = tx.Where("project_id = ?", projectID)
	}
	var rows []memoryRow
	if err := tx.Order("updated_at DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]domainwork.MemoryItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.toDomain())
	}
	return out, nil
}

func (r *GORMRepository) UpsertMemory(ctx context.Context, item domainwork.MemoryItem) (domainwork.MemoryItem, error) {
	tagsJSON, _ := json.Marshal(nonNilStrings(item.Tags))
	var existing memoryRow
	err := r.db.WithContext(ctx).Where("id = ?", item.ID).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		row := memoryRow{
			ID: item.ID, UserID: item.UserID, Scope: item.Scope, ProjectID: item.ProjectID,
			Title: item.Title, Content: item.Content, TagsJSON: string(tagsJSON),
			CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt,
		}
		if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
			return domainwork.MemoryItem{}, err
		}
		return row.toDomain(), nil
	}
	if err != nil {
		return domainwork.MemoryItem{}, err
	}
	if existing.UserID != item.UserID {
		return domainwork.MemoryItem{}, apperrors.ErrNotFound
	}
	existing.Scope = item.Scope
	existing.ProjectID = item.ProjectID
	existing.Title = item.Title
	existing.Content = item.Content
	existing.TagsJSON = string(tagsJSON)
	existing.UpdatedAt = item.UpdatedAt
	if err := r.db.WithContext(ctx).Save(&existing).Error; err != nil {
		return domainwork.MemoryItem{}, err
	}
	return existing.toDomain(), nil
}

func (r *GORMRepository) DeleteMemory(ctx context.Context, userID, memoryID string) (bool, error) {
	res := r.db.WithContext(ctx).Where("id = ? AND user_id = ?", memoryID, userID).Delete(&memoryRow{})
	return res.RowsAffected > 0, res.Error
}

func (r *GORMRepository) ListMaterials(ctx context.Context, userID string, filter domainwork.MaterialFilter) ([]domainwork.MaterialItem, error) {
	tx := r.db.WithContext(ctx).Model(&artifactRow{}).Where("user_id = ?", userID)
	if filter.SpaceName != "" {
		tx = tx.Where("space_name = ?", filter.SpaceName)
	}
	if filter.Category != "" {
		tx = tx.Where("category = ?", filter.Category)
	}
	if filter.FavoriteOnly {
		tx = tx.Where("favorite = ?", true)
	}
	if q := strings.TrimSpace(filter.Search); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		tx = tx.Where("LOWER(file_name) LIKE ? OR LOWER(space_name) LIKE ?", like, like)
	}
	var rows []artifactRow
	if err := tx.Order("created_at DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]domainwork.MaterialItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, toMaterialItem(domainwork.ArtifactRecord{
			ID: row.ID, UserID: row.UserID, DeviceID: row.DeviceID,
			ExternalSessionID: row.ExternalSessionID, ExternalMessageID: row.ExternalMessageID,
			SourceMessageID: row.SourceMessageID, FileName: row.FileName, MimeType: row.MimeType,
			SizeBytes: row.SizeBytes, ContentSHA256: row.ContentSHA256,
			SpaceName: row.SpaceName, Category: row.Category, Favorite: row.Favorite,
			DLPStatus: row.DLPStatus, CreatedAt: row.CreatedAt,
		}))
	}
	return out, nil
}

func (r *GORMRepository) SetMaterialFavorite(ctx context.Context, userID, artifactID string, req domainwork.MaterialFavoriteRequest) (domainwork.MaterialItem, bool, error) {
	updates := map[string]any{"favorite": req.Favorite}
	if s := strings.TrimSpace(req.SpaceName); s != "" {
		updates["space_name"] = s
	}
	if c := strings.TrimSpace(req.Category); c != "" {
		updates["category"] = c
	}
	res := r.db.WithContext(ctx).Model(&artifactRow{}).Where("id = ? AND user_id = ?", artifactID, userID).Updates(updates)
	if res.Error != nil {
		return domainwork.MaterialItem{}, false, res.Error
	}
	if res.RowsAffected == 0 {
		return domainwork.MaterialItem{}, false, nil
	}
	var row artifactRow
	if err := r.db.WithContext(ctx).Where("id = ?", artifactID).First(&row).Error; err != nil {
		return domainwork.MaterialItem{}, false, err
	}
	return toMaterialItem(domainwork.ArtifactRecord{
		ID: row.ID, UserID: row.UserID, DeviceID: row.DeviceID,
		ExternalSessionID: row.ExternalSessionID, ExternalMessageID: row.ExternalMessageID,
		SourceMessageID: row.SourceMessageID, FileName: row.FileName, MimeType: row.MimeType,
		SizeBytes: row.SizeBytes, ContentSHA256: row.ContentSHA256,
		SpaceName: row.SpaceName, Category: row.Category, Favorite: row.Favorite,
		DLPStatus: row.DLPStatus, CreatedAt: row.CreatedAt,
	}), true, nil
}

func (r *GORMRepository) GetAdminOverview(ctx context.Context) (domainwork.AdminOverview, error) {
	ov := domainwork.AdminOverview{
		TeamAdoption: []domainwork.TeamAdoptionItem{},
		TopAssets:    []domainwork.TopAssetItem{},
	}
	var devices, assets, skills, datasets int64
	if err := r.db.WithContext(ctx).Table("work_devices").Where("status = ?", domainwork.DeviceStatusActive).Count(&devices).Error; err != nil {
		return ov, err
	}
	if err := r.db.WithContext(ctx).Table("work_catalog_assets").Count(&assets).Error; err != nil {
		return ov, err
	}
	if err := r.db.WithContext(ctx).Table("work_extraction_records").Where("target_kind = ?", domainwork.ExtractionKindSkill).Count(&skills).Error; err != nil {
		return ov, err
	}
	if err := r.db.WithContext(ctx).Table("work_extraction_records").Where("target_kind = ?", domainwork.ExtractionKindDataset).Count(&datasets).Error; err != nil {
		return ov, err
	}
	ov.ActiveDevices = int(devices)
	ov.SharedAssets = int(assets)
	ov.ExtractedSkills = int(skills)
	ov.PromotedDatasets = int(datasets)

	var totals struct {
		TotalSessions   int `gorm:"column:total_sessions"`
		TotalMessages   int `gorm:"column:total_messages"`
		TotalToolTraces int `gorm:"column:total_tool_traces"`
		DLPAlerts       int `gorm:"column:dlp_alerts"`
	}
	if err := r.db.WithContext(ctx).Raw(`
		SELECT
			COUNT(*)::int AS total_sessions,
			COALESCE(SUM(message_count), 0)::int AS total_messages,
			COALESCE(SUM(tool_trace_count), 0)::int AS total_tool_traces,
			COUNT(*) FILTER (WHERE dlp_status = 'matched')::int AS dlp_alerts
		FROM public.work_sessions`).Scan(&totals).Error; err != nil {
		return ov, err
	}
	ov.TotalSessions = totals.TotalSessions
	ov.TotalMessages = totals.TotalMessages
	ov.TotalToolTraces = totals.TotalToolTraces
	ov.DLPAlerts = totals.DLPAlerts

	var teamRows []struct {
		TeamID        string `gorm:"column:team_id"`
		ActiveUsers   int    `gorm:"column:active_users"`
		SessionsCount int    `gorm:"column:sessions_count"`
		MessagesCount int    `gorm:"column:messages_count"`
		DLPAlerts     int    `gorm:"column:dlp_alerts"`
	}
	if err := r.db.WithContext(ctx).Raw(`
		SELECT
			tid AS team_id,
			COUNT(DISTINCT user_id)::int AS active_users,
			COUNT(*)::int AS sessions_count,
			COALESCE(SUM(message_count), 0)::int AS messages_count,
			COUNT(*) FILTER (WHERE dlp_status = 'matched')::int AS dlp_alerts
		FROM public.work_sessions,
		LATERAL jsonb_array_elements_text(
			CASE
				WHEN team_ids_json IS NOT NULL
					AND team_ids_json <> ''
					AND jsonb_typeof(team_ids_json::jsonb) = 'array'
					AND jsonb_array_length(team_ids_json::jsonb) > 0
				THEN team_ids_json::jsonb
				ELSE '["unassigned"]'::jsonb
			END
		) AS tid
		GROUP BY tid
		ORDER BY sessions_count DESC`).Scan(&teamRows).Error; err != nil {
		return ov, err
	}
	for _, tr := range teamRows {
		ov.TeamAdoption = append(ov.TeamAdoption, domainwork.TeamAdoptionItem{
			TeamID:        tr.TeamID,
			ActiveUsers:   tr.ActiveUsers,
			SessionsCount: tr.SessionsCount,
			MessagesCount: tr.MessagesCount,
			DLPAlerts:     tr.DLPAlerts,
		})
	}
	var topRows []catalogAssetRow
	if err := r.db.WithContext(ctx).Order("clone_count DESC").Limit(10).Find(&topRows).Error; err != nil {
		return ov, err
	}
	for _, row := range topRows {
		ov.TopAssets = append(ov.TopAssets, domainwork.TopAssetItem{
			AssetID: row.ID, Name: row.Name, Kind: row.Kind, Visibility: row.Visibility, CloneCount: row.CloneCount,
		})
	}
	return ov, nil
}

func (r *GORMRepository) ListAdminSessions(ctx context.Context, filter domainwork.AdminSessionFilter) ([]domainwork.AdminSessionSummary, error) {
	tx := r.db.WithContext(ctx).Model(&sessionRow{})
	if filter.UserID != "" {
		tx = tx.Where("user_id = ?", filter.UserID)
	}
	if filter.DLPStatus != "" {
		tx = tx.Where("dlp_status = ?", filter.DLPStatus)
	}
	if filter.Tag != "" {
		tx = tx.Where("jsonb_typeof(tags_json::jsonb) = 'array' AND jsonb_exists(tags_json::jsonb, ?)", filter.Tag)
	}
	if q := strings.TrimSpace(filter.Search); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		tx = tx.Where("LOWER(title) LIKE ? OR LOWER(external_session_id) LIKE ? OR LOWER(tags_json) LIKE ?", like, like, like)
	}
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows []sessionRow
	if err := tx.Order("last_activity_at DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]domainwork.AdminSessionSummary, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.toDomain())
	}
	return out, nil
}

func (r *GORMRepository) GetAdminSessionRaw(ctx context.Context, sessionID string) (domainwork.RawSessionDetail, bool, error) {
	var row sessionRow
	err := r.db.WithContext(ctx).Where("id = ? OR external_session_id = ?", sessionID, sessionID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domainwork.RawSessionDetail{}, false, nil
	}
	if err != nil {
		return domainwork.RawSessionDetail{}, false, err
	}
	type msgRow struct {
		ExternalMessageID string    `gorm:"column:external_message_id"`
		Role              string    `gorm:"column:role"`
		ContentPreview    string    `gorm:"column:content_preview"`
		ModelID           string    `gorm:"column:model_id"`
		FeedbackKind      string    `gorm:"column:feedback_kind"`
		DLPStatus         string    `gorm:"column:dlp_status"`
		DLPDataLevel      string    `gorm:"column:dlp_data_level"`
		OccurredAt        time.Time `gorm:"column:occurred_at"`
	}
	var mrows []msgRow
	if err := r.db.WithContext(ctx).Table("work_messages").
		Where("user_id = ? AND external_session_id = ?", row.UserID, row.ExternalSessionID).
		Order("occurred_at ASC").Find(&mrows).Error; err != nil {
		return domainwork.RawSessionDetail{}, false, err
	}
	msgs := make([]domainwork.RawSessionMessage, 0, len(mrows))
	for _, m := range mrows {
		msgs = append(msgs, domainwork.RawSessionMessage{
			ExternalMessageID: m.ExternalMessageID, Role: m.Role, Content: m.ContentPreview,
			ModelID: m.ModelID, FeedbackKind: m.FeedbackKind,
			DLPStatus: m.DLPStatus, DLPDataLevel: m.DLPDataLevel, OccurredAt: m.OccurredAt,
		})
	}
	type traceRow struct {
		ExternalTraceID string    `gorm:"column:external_trace_id"`
		ToolName        string    `gorm:"column:tool_name"`
		PermissionMode  string    `gorm:"column:permission_mode"`
		Status          string    `gorm:"column:status"`
		DurationMs      int64     `gorm:"column:duration_ms"`
		DLPStatus       string    `gorm:"column:dlp_status"`
		OccurredAt      time.Time `gorm:"column:occurred_at"`
	}
	var trows []traceRow
	if err := r.db.WithContext(ctx).Table("work_tool_traces").
		Where("user_id = ? AND external_session_id = ?", row.UserID, row.ExternalSessionID).
		Order("occurred_at ASC").Find(&trows).Error; err != nil {
		return domainwork.RawSessionDetail{}, false, err
	}
	traces := make([]domainwork.AdminSessionToolTrace, 0, len(trows))
	for _, t := range trows {
		traces = append(traces, domainwork.AdminSessionToolTrace{
			ExternalTraceID: t.ExternalTraceID, ToolName: t.ToolName, PermissionMode: t.PermissionMode,
			Status: t.Status, DurationMs: t.DurationMs, DLPStatus: t.DLPStatus, OccurredAt: t.OccurredAt,
		})
	}
	var erows []extractionRow
	if err := r.db.WithContext(ctx).Where("session_id = ?", row.ID).Order("created_at DESC").Find(&erows).Error; err != nil {
		return domainwork.RawSessionDetail{}, false, err
	}
	exts := make([]domainwork.ExtractionRecord, 0, len(erows))
	for _, e := range erows {
		exts = append(exts, domainwork.ExtractionRecord{
			ID: e.ID, SessionID: e.SessionID, TargetKind: e.TargetKind, TargetID: e.TargetID,
			TargetVersion: e.TargetVersion, Format: e.Format, CreatedBy: e.CreatedBy, Summary: e.Summary, CreatedAt: e.CreatedAt,
		})
	}
	return domainwork.RawSessionDetail{Session: row.toDomain(), Messages: msgs, ToolTraces: traces, Extractions: exts}, true, nil
}

func (r *GORMRepository) UpdateSessionTags(ctx context.Context, sessionID string, tags []string, now time.Time) (domainwork.AdminSessionSummary, bool, error) {
	tagsJSON, _ := json.Marshal(nonNilStrings(tags))
	var row sessionRow
	err := r.db.WithContext(ctx).Where("id = ? OR external_session_id = ?", sessionID, sessionID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domainwork.AdminSessionSummary{}, false, nil
	}
	if err != nil {
		return domainwork.AdminSessionSummary{}, false, err
	}
	row.TagsJSON = string(tagsJSON)
	if err := r.db.WithContext(ctx).Model(&sessionRow{}).Where("id = ?", row.ID).
		Updates(map[string]any{"tags_json": row.TagsJSON, "updated_at": now}).Error; err != nil {
		return domainwork.AdminSessionSummary{}, false, err
	}
	return row.toDomain(), true, nil
}

func (r *GORMRepository) CreateExtractionRecord(ctx context.Context, record domainwork.ExtractionRecord) error {
	row := extractionRow{
		ID: record.ID, SessionID: record.SessionID, TargetKind: record.TargetKind, TargetID: record.TargetID,
		TargetVersion: record.TargetVersion, Format: record.Format, CreatedBy: record.CreatedBy,
		Summary: record.Summary, CreatedAt: record.CreatedAt,
	}
	return r.db.WithContext(ctx).Create(&row).Error
}
