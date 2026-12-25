package work

import "time"

const (
	CatalogKindAssistant = "assistant"
	CatalogKindTeam      = "team"
	CatalogKindSkill     = "skill"
	CatalogKindHTTPTool  = "http_tool"

	VisibilityPrivate      = "private"
	VisibilityDepartment   = "department"
	VisibilityOrganization = "organization"

	ThreadStatusOpen     = "open"
	ThreadStatusResolved = "resolved"
	ThreadStatusArchived = "archived"

	MemoryScopeGlobal  = "global"
	MemoryScopeProject = "project"

	ExtractionKindSkill   = "skill"
	ExtractionKindDataset = "dataset"
)

type CatalogAsset struct {
	ID             string    `json:"id"`
	OwnerUserID    string    `json:"ownerUserId"`
	Kind           string    `json:"kind"`
	Name           string    `json:"name"`
	Description    string    `json:"description"`
	Visibility     string    `json:"visibility"`
	TargetTeamIDs  []string  `json:"targetTeamIds"`
	Tags           []string  `json:"tags"`
	DefinitionJSON string    `json:"definitionJson"`
	CloneCount     int       `json:"cloneCount"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

type CatalogAssetPublishRequest struct {
	Kind           string   `json:"kind"`
	Name           string   `json:"name"`
	Description    string   `json:"description,omitempty"`
	Visibility     string   `json:"visibility"`
	TargetTeamIDs  []string `json:"targetTeamIds,omitempty"`
	Tags           []string `json:"tags,omitempty"`
	DefinitionJSON string   `json:"definitionJson"`
}

type CatalogAssetCloneResult struct {
	Asset        CatalogAsset `json:"asset"`
	IsolatedCopy bool         `json:"isolatedCopy"`
	ClonedAt     time.Time    `json:"clonedAt"`
}

type ProjectThread struct {
	ID              string    `json:"id"`
	ProjectID       string    `json:"projectId"`
	UserID          string    `json:"userId"`
	ParentSessionID string    `json:"parentSessionId"`
	ParentMessageID string    `json:"parentMessageId"`
	Title           string    `json:"title"`
	Prompt          string    `json:"prompt"`
	Status          string    `json:"status"`
	Summary         string    `json:"summary"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

type ProjectThreadCreateRequest struct {
	ParentSessionID string `json:"parentSessionId,omitempty"`
	ParentMessageID string `json:"parentMessageId,omitempty"`
	Title           string `json:"title"`
	Prompt          string `json:"prompt"`
}

type ProjectThreadResolveRequest struct {
	Status  string `json:"status,omitempty"`
	Summary string `json:"summary"`
}

type MemoryItem struct {
	ID        string    `json:"id"`
	UserID    string    `json:"userId"`
	Scope     string    `json:"scope"`
	ProjectID string    `json:"projectId"`
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	Tags      []string  `json:"tags"`
	Editable  bool      `json:"editable"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type MemoryUpsertRequest struct {
	ID        string   `json:"id,omitempty"`
	Scope     string   `json:"scope"`
	ProjectID string   `json:"projectId,omitempty"`
	Title     string   `json:"title"`
	Content   string   `json:"content"`
	Tags      []string `json:"tags,omitempty"`
}

type DeleteAck struct {
	ID      string `json:"id"`
	Deleted bool   `json:"deleted"`
}

type MaterialItem struct {
	ArtifactID      string    `json:"artifactId"`
	UserID          string    `json:"userId"`
	FileName        string    `json:"fileName"`
	MimeType        string    `json:"mimeType"`
	SizeBytes       int64     `json:"sizeBytes"`
	ContentSHA256   string    `json:"contentSha256"`
	SourceSessionID string    `json:"sourceSessionId"`
	SourceMessageID string    `json:"sourceMessageId"`
	SpaceName       string    `json:"spaceName"`
	Category        string    `json:"category"`
	Favorite        bool      `json:"favorite"`
	DLPStatus       string    `json:"dlpStatus"`
	CreatedAt       time.Time `json:"createdAt"`
}

type MaterialFavoriteRequest struct {
	Favorite  bool   `json:"favorite"`
	SpaceName string `json:"spaceName,omitempty"`
	Category  string `json:"category,omitempty"`
}

type MaterialFilter struct {
	SpaceName    string
	Category     string
	FavoriteOnly bool
	Search       string
}

type CatalogFilter struct {
	Kind   string
	TeamID string
	Search string
}

type TeamAdoptionItem struct {
	TeamID        string `json:"teamId"`
	ActiveUsers   int    `json:"activeUsers"`
	SessionsCount int    `json:"sessionsCount"`
	MessagesCount int    `json:"messagesCount"`
	DLPAlerts     int    `json:"dlpAlerts"`
}

type TopAssetItem struct {
	AssetID    string `json:"assetId"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Visibility string `json:"visibility"`
	CloneCount int    `json:"cloneCount"`
}

type AdminOverview struct {
	ActiveDevices    int                `json:"activeDevices"`
	TotalSessions    int                `json:"totalSessions"`
	TotalMessages    int                `json:"totalMessages"`
	TotalToolTraces  int                `json:"totalToolTraces"`
	DLPAlerts        int                `json:"dlpAlerts"`
	SharedAssets     int                `json:"sharedAssets"`
	ExtractedSkills  int                `json:"extractedSkills"`
	PromotedDatasets int                `json:"promotedDatasets"`
	TeamAdoption     []TeamAdoptionItem `json:"teamAdoption"`
	TopAssets        []TopAssetItem     `json:"topAssets"`
}

type AdminSessionSummary struct {
	ID                string    `json:"id"`
	UserID            string    `json:"userId"`
	DeviceID          string    `json:"deviceId"`
	ExternalSessionID string    `json:"externalSessionId"`
	Title             string    `json:"title"`
	WorkspacePath     string    `json:"workspacePath"`
	Tags              []string  `json:"tags"`
	TeamIDs           []string  `json:"teamIds"`
	DLPStatus         string    `json:"dlpStatus"`
	DLPDataLevel      string    `json:"dlpDataLevel"`
	Status            string    `json:"status"`
	MessageCount      int       `json:"messageCount"`
	ToolTraceCount    int       `json:"toolTraceCount"`
	LastActivityAt    time.Time `json:"lastActivityAt"`
}

type AdminSessionMessage struct {
	ExternalMessageID string    `json:"externalMessageId"`
	Role              string    `json:"role"`
	RedactedContent   string    `json:"redactedContent"`
	ModelID           string    `json:"modelId"`
	FeedbackKind      string    `json:"feedbackKind"`
	DLPStatus         string    `json:"dlpStatus"`
	DLPDataLevel      string    `json:"dlpDataLevel"`
	OccurredAt        time.Time `json:"occurredAt"`
}

type AdminSessionToolTrace struct {
	ExternalTraceID string    `json:"externalTraceId"`
	ToolName        string    `json:"toolName"`
	PermissionMode  string    `json:"permissionMode"`
	Status          string    `json:"status"`
	DurationMs      int64     `json:"durationMs"`
	DLPStatus       string    `json:"dlpStatus"`
	OccurredAt      time.Time `json:"occurredAt"`
}

type ExtractionRecord struct {
	ID            string    `json:"id"`
	SessionID     string    `json:"sessionId"`
	TargetKind    string    `json:"targetKind"`
	TargetID      string    `json:"targetId"`
	TargetVersion string    `json:"targetVersion"`
	Format        string    `json:"format"`
	CreatedBy     string    `json:"createdBy"`
	Summary       string    `json:"summary"`
	CreatedAt     time.Time `json:"createdAt"`
}

type AdminSessionDetail struct {
	Session     AdminSessionSummary     `json:"session"`
	Messages    []AdminSessionMessage   `json:"messages"`
	ToolTraces  []AdminSessionToolTrace `json:"toolTraces"`
	Extractions []ExtractionRecord      `json:"extractions"`
}

type AdminSessionFilter struct {
	Search    string
	Tag       string
	DLPStatus string
	UserID    string
	Limit     int
}

type SessionTagsUpdateRequest struct {
	Tags []string `json:"tags"`
}

type SessionExtractSkillRequest struct {
	Name          string   `json:"name"`
	Description   string   `json:"description,omitempty"`
	Visibility    string   `json:"visibility,omitempty"`
	TargetTeamIDs []string `json:"targetTeamIds,omitempty"`
	Tags          []string `json:"tags,omitempty"`
}

type SessionPromoteDatasetRequest struct {
	DatasetID string `json:"datasetId,omitempty"`
	Name      string `json:"name"`
	Version   string `json:"version,omitempty"`
	Format    string `json:"format"`
}

type RawSessionMessage struct {
	ExternalMessageID string
	Role              string
	Content           string
	ModelID           string
	FeedbackKind      string
	DLPStatus         string
	DLPDataLevel      string
	OccurredAt        time.Time
}

type RawSessionDetail struct {
	Session     AdminSessionSummary
	Messages    []RawSessionMessage
	ToolTraces  []AdminSessionToolTrace
	Extractions []ExtractionRecord
}
