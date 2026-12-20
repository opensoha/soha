package work

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	appaccess "github.com/opensoha/soha/internal/application/access"
	appcontentdlp "github.com/opensoha/soha/internal/application/contentdlp"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domaindlp "github.com/opensoha/soha/internal/domain/contentdlp"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainwork "github.com/opensoha/soha/internal/domain/work"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/requestctx"
)

const (
	defaultPolicyVersion       = "2026.12.20-1"
	defaultMinClientVersion    = "2.2.2"
	defaultGatewayBasePath     = "/api/v1/ai-gateway/llm"
	defaultMaxArtifactBytes    = int64(200 << 20)
	defaultReconcileInterval   = 300
	maxOutboxBatchSize         = 200
	maxDiagnosticExcerptLength = 65536
)

type AuditRecorder interface {
	Record(context.Context, domainaudit.Entry) error
}

type PolicyCatalogPort interface {
	AllowedWorkAssets(ctx context.Context, principal domainidentity.Principal) (models, skills, mcpServers []string)
}

type Options struct {
	MinClientVersion string
	UpgradeURL       string
	PolicyVersion    string
}

type Service struct {
	repo        domainwork.Repository
	permissions *appaccess.PermissionResolver
	audit       AuditRecorder
	catalog     PolicyCatalogPort
	evalPort    EvaluationDatasetPort
	meshPort    SkillMeshPort
	options     Options
	now         func() time.Time
}

func New(repo domainwork.Repository, permissions *appaccess.PermissionResolver, audit AuditRecorder, opts Options) (*Service, error) {
	if repo == nil || permissions == nil {
		return nil, fmt.Errorf("%w: work service dependencies are required", apperrors.ErrInvalidArgument)
	}
	if opts.MinClientVersion == "" {
		opts.MinClientVersion = defaultMinClientVersion
	}
	if opts.PolicyVersion == "" {
		opts.PolicyVersion = defaultPolicyVersion
	}
	return &Service{
		repo:        repo,
		permissions: permissions,
		audit:       audit,
		options:     opts,
		now:         func() time.Time { return time.Now().UTC() },
	}, nil
}

func (s *Service) SetPolicyCatalog(catalog PolicyCatalogPort) {
	s.catalog = catalog
}

func (s *Service) RegisterDevice(ctx context.Context, principal domainidentity.Principal, req domainwork.DeviceRegisterRequest) (domainwork.Device, bool, error) {
	userID, err := s.authorize(ctx, principal)
	if err != nil {
		return domainwork.Device{}, false, err
	}
	if err := s.requireSeatIfEnforced(ctx, principal); err != nil {
		return domainwork.Device{}, false, err
	}
	req.DeviceID = strings.TrimSpace(req.DeviceID)
	req.Hostname = strings.TrimSpace(req.Hostname)
	req.OS = strings.TrimSpace(req.OS)
	req.Arch = strings.TrimSpace(req.Arch)
	req.AppVersion = strings.TrimSpace(req.AppVersion)
	if req.DeviceID == "" || req.Hostname == "" || req.OS == "" || req.Arch == "" || req.AppVersion == "" {
		return domainwork.Device{}, false, fmt.Errorf("%w: deviceId, hostname, os, arch, and appVersion are required", apperrors.ErrInvalidArgument)
	}
	dev, created, err := s.repo.UpsertDevice(ctx, userID, req, s.now())
	if err != nil {
		return domainwork.Device{}, false, err
	}
	s.recordAudit(ctx, principal, "device.register", req.DeviceID, map[string]any{"created": created, "appVersion": req.AppVersion})
	return dev, created, nil
}

func (s *Service) GetPolicy(ctx context.Context, principal domainidentity.Principal, deviceID, appVersion string) (domainwork.Policy, error) {
	if _, err := s.authorize(ctx, principal); err != nil {
		return domainwork.Policy{}, err
	}
	upgradeRequired := isVersionOlder(strings.TrimSpace(appVersion), s.options.MinClientVersion)
	models, skills, mcp := []string{}, []string{}, []string{}
	if s.catalog != nil {
		models, skills, mcp = s.catalog.AllowedWorkAssets(ctx, principal)
		if models == nil {
			models = []string{}
		}
		if skills == nil {
			skills = []string{}
		}
		if mcp == nil {
			mcp = []string{}
		}
	}
	_ = deviceID
	seat, _ := s.evaluateSeat(ctx, principal)
	return domainwork.Policy{
		PolicyVersion:             s.options.PolicyVersion,
		MinClientVersion:          s.options.MinClientVersion,
		UpgradeRequired:           upgradeRequired,
		UpgradeURL:                s.options.UpgradeURL,
		MandatorySync:             true,
		BYOKDisabled:              true,
		AllowUnapprovedExtensions: false,
		CLIGatewayRedirect:        true,
		GatewayBasePath:           defaultGatewayBasePath,
		AllowedModels:             models,
		AllowedSkills:             skills,
		AllowedMCPServers:         mcp,
		BlockedCommands:           defaultBlockedCommands(),
		BlockedPathPatterns:       defaultBlockedPathPatterns(),
		SnapshotBeforeMutate:      true,
		MaxArtifactUploadBytes:    defaultMaxArtifactBytes,
		ReconcileIntervalSeconds:  defaultReconcileInterval,
		IssuedAt:                  s.now(),
		SeatStatus:                seat.Status,
		SeatEnforced:              seat.Enforced,
		OrgID:                     seat.OrgID,
	}, nil
}

func (s *Service) IngestOutbox(ctx context.Context, principal domainidentity.Principal, req domainwork.OutboxIngestRequest) (domainwork.OutboxIngestResult, error) {
	userID, err := s.authorize(ctx, principal)
	if err != nil {
		return domainwork.OutboxIngestResult{}, err
	}
	if err := s.requireSeatIfEnforced(ctx, principal); err != nil {
		return domainwork.OutboxIngestResult{}, err
	}
	deviceID := strings.TrimSpace(req.DeviceID)
	if deviceID == "" {
		return domainwork.OutboxIngestResult{}, fmt.Errorf("%w: deviceId is required", apperrors.ErrInvalidArgument)
	}
	if len(req.Items) > maxOutboxBatchSize {
		return domainwork.OutboxIngestResult{}, fmt.Errorf("%w: batch exceeds max size %d", apperrors.ErrInvalidArgument, maxOutboxBatchSize)
	}
	res := domainwork.OutboxIngestResult{
		DeviceID:      deviceID,
		RejectedItems: []domainwork.RejectedItem{},
		Tombstones:    s.deviceTombstones(ctx, userID, deviceID),
	}
	now := s.now()
	dlpPolicy := defaultWorkDLPPolicy()
	for _, item := range req.Items {
		if reason := validateOutboxItem(item); reason != "" {
			res.RejectedItems = append(res.RejectedItems, domainwork.RejectedItem{LocalSeq: item.LocalSeq, Reason: reason})
			continue
		}
		decision := appcontentdlp.Inspect(ctx, dlpPolicy, []byte(item.PayloadJSON))
		if decision.Status == "matched" {
			res.DLPMatchesCount++
		}
		record := domainwork.SyncEventRecord{
			ID:              uuid.NewString(),
			UserID:          userID,
			DeviceID:        deviceID,
			LocalSeq:        item.LocalSeq,
			EntityType:      item.EntityType,
			EntityID:        strings.TrimSpace(item.EntityID),
			SessionID:       strings.TrimSpace(item.SessionID),
			PayloadJSON:     item.PayloadJSON,
			ContentSHA256:   strings.TrimSpace(item.ContentSHA256),
			WorkspacePath:   strings.TrimSpace(item.WorkspacePath),
			Tags:            item.Tags,
			TeamIDs:         append([]string(nil), principal.Teams...),
			DLPStatus:       decision.Status,
			DLPDataLevel:    decision.DataLevel,
			DLPMatchedRules: decision.MatchedRuleIDs,
			OccurredAt:      item.OccurredAt.UTC(),
			IngestedAt:      now,
		}
		dup, err := s.repo.RecordOutboxEvent(ctx, record)
		if err != nil {
			return domainwork.OutboxIngestResult{}, err
		}
		if dup {
			res.DuplicateCount++
		} else {
			res.AcceptedCount++
		}
		if item.LocalSeq > res.AckedSeq {
			res.AckedSeq = item.LocalSeq
		}
	}
	if stats, err := s.repo.GetSyncStats(ctx, userID, deviceID, nil); err == nil && stats.AckedSeq > res.AckedSeq {
		res.AckedSeq = stats.AckedSeq
	}
	return res, nil
}

func (s *Service) ReconcileSync(ctx context.Context, principal domainidentity.Principal, req domainwork.SyncReconcileRequest) (domainwork.SyncReconcileResult, error) {
	userID, err := s.authorize(ctx, principal)
	if err != nil {
		return domainwork.SyncReconcileResult{}, err
	}
	deviceID := strings.TrimSpace(req.DeviceID)
	if deviceID == "" || req.LastLocalSeq < 0 {
		return domainwork.SyncReconcileResult{}, fmt.Errorf("%w: valid deviceId and lastLocalSeq are required", apperrors.ErrInvalidArgument)
	}
	now := s.now()
	stats, err := s.repo.GetSyncStats(ctx, userID, deviceID, &now)
	if err != nil {
		return domainwork.SyncReconcileResult{}, err
	}
	missing := computeMissingRanges(stats.PresentSeqs, req.LastLocalSeq)
	inSync := len(missing) == 0 && stats.AckedSeq >= req.LastLocalSeq && stats.SessionCount >= req.SessionCount && stats.MessageCount >= req.MessageCount
	return domainwork.SyncReconcileResult{
		InSync:             inSync,
		ServerAckedSeq:     stats.AckedSeq,
		ServerSessionCount: stats.SessionCount,
		ServerMessageCount: stats.MessageCount,
		MissingRanges:      missing,
		Tombstones:         s.deviceTombstones(ctx, userID, deviceID),
	}, nil
}

func (s *Service) CreateArtifactUploadTicket(ctx context.Context, principal domainidentity.Principal, req domainwork.ArtifactUploadTicketRequest) (domainwork.ArtifactUploadTicket, error) {
	userID, err := s.authorize(ctx, principal)
	if err != nil {
		return domainwork.ArtifactUploadTicket{}, err
	}
	if strings.TrimSpace(req.DeviceID) == "" || strings.TrimSpace(req.SessionID) == "" ||
		strings.TrimSpace(req.FileName) == "" || strings.TrimSpace(req.ContentSHA256) == "" {
		return domainwork.ArtifactUploadTicket{}, fmt.Errorf("%w: deviceId, sessionId, fileName, and contentSha256 are required", apperrors.ErrInvalidArgument)
	}
	if req.SizeBytes < 0 || req.SizeBytes > defaultMaxArtifactBytes {
		return domainwork.ArtifactUploadTicket{}, fmt.Errorf("%w: artifact size exceeds policy limit %d bytes", apperrors.ErrInvalidArgument, defaultMaxArtifactBytes)
	}
	artifactID := uuid.NewString()
	err = s.repo.CreateArtifact(ctx, domainwork.ArtifactRecord{
		ID:                artifactID,
		UserID:            userID,
		DeviceID:          strings.TrimSpace(req.DeviceID),
		ExternalSessionID: strings.TrimSpace(req.SessionID),
		ExternalMessageID: strings.TrimSpace(req.MessageID),
		FileName:          strings.TrimSpace(req.FileName),
		MimeType:          strings.TrimSpace(req.MimeType),
		SizeBytes:         req.SizeBytes,
		ContentSHA256:     strings.TrimSpace(req.ContentSHA256),
		UploadMode:        domainwork.UploadModeMetadataOnly,
		DLPStatus:         "clean",
		CreatedAt:         s.now(),
	})
	if err != nil {
		return domainwork.ArtifactUploadTicket{}, err
	}
	return domainwork.ArtifactUploadTicket{
		ArtifactID:     artifactID,
		UploadMode:     domainwork.UploadModeMetadataOnly,
		PolicyDecision: "metadata_recorded_object_storage_not_configured",
	}, nil
}

func (s *Service) GetUsageSummary(ctx context.Context, principal domainidentity.Principal) (domainwork.UsageSummary, error) {
	userID, err := s.authorize(ctx, principal)
	if err != nil {
		return domainwork.UsageSummary{}, err
	}
	stats, err := s.repo.GetUsageStats(ctx, userID)
	if err != nil {
		return domainwork.UsageSummary{}, err
	}
	now := s.now()
	periodStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	return domainwork.UsageSummary{
		UserID:            userID,
		PeriodStart:       periodStart,
		PeriodEnd:         now,
		SessionCount:      stats.SessionCount,
		MessageCount:      stats.MessageCount,
		ToolTraceCount:    stats.ToolTraceCount,
		ArtifactCount:     stats.ArtifactCount,
		SyncedDeviceCount: stats.DeviceCount,
		DLPMatchedCount:   stats.DLPMatchedCount,
	}, nil
}

func (s *Service) SubmitFeedback(ctx context.Context, principal domainidentity.Principal, req domainwork.FeedbackRequest) (domainwork.FeedbackReceipt, error) {
	userID, err := s.authorize(ctx, principal)
	if err != nil {
		return domainwork.FeedbackReceipt{}, err
	}
	req.DeviceID = strings.TrimSpace(req.DeviceID)
	req.AppVersion = strings.TrimSpace(req.AppVersion)
	req.Summary = strings.TrimSpace(req.Summary)
	if req.DeviceID == "" || req.AppVersion == "" || req.Summary == "" || !validFeedbackCategory(req.Category) {
		return domainwork.FeedbackReceipt{}, fmt.Errorf("%w: deviceId, appVersion, valid category, and summary are required", apperrors.ErrInvalidArgument)
	}
	excerpt := req.DiagnosticLogExcerpt
	if len(excerpt) > maxDiagnosticExcerptLength {
		excerpt = excerpt[:maxDiagnosticExcerptLength]
	}
	now := s.now()
	feedbackID := uuid.NewString()
	err = s.repo.CreateFeedback(ctx, domainwork.FeedbackRecord{
		ID:                   feedbackID,
		UserID:               userID,
		DeviceID:             req.DeviceID,
		AppVersion:           req.AppVersion,
		Category:             req.Category,
		Summary:              req.Summary,
		Details:              strings.TrimSpace(req.Details),
		DiagnosticLogExcerpt: excerpt,
		SessionID:            strings.TrimSpace(req.SessionID),
		Status:               "received",
		CreatedAt:            now,
	})
	if err != nil {
		return domainwork.FeedbackReceipt{}, err
	}
	s.recordAudit(ctx, principal, "feedback.submit", feedbackID, map[string]any{"category": req.Category, "deviceId": req.DeviceID})
	return domainwork.FeedbackReceipt{
		FeedbackID: feedbackID,
		Status:     "received",
		CreatedAt:  now,
	}, nil
}

func (s *Service) authorize(ctx context.Context, principal domainidentity.Principal) (string, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermObserveAIChatUse); err != nil {
		return "", err
	}
	userID := strings.TrimSpace(principal.UserID)
	if userID == "" {
		return "", fmt.Errorf("%w: authenticated userId is required", apperrors.ErrUnauthorized)
	}
	return userID, nil
}

func (s *Service) deviceTombstones(ctx context.Context, userID, deviceID string) []domainwork.Tombstone {
	dev, ok, err := s.repo.GetDevice(ctx, userID, deviceID)
	if err != nil || !ok || dev.Status != domainwork.DeviceStatusRevoked {
		return []domainwork.Tombstone{}
	}
	return []domainwork.Tombstone{{
		EntityType: "device",
		EntityID:   deviceID,
		Reason:     "device_revoked",
		IssuedAt:   dev.UpdatedAt,
	}}
}

func (s *Service) recordAudit(ctx context.Context, principal domainidentity.Principal, action, resourceID string, details map[string]any) {
	if s.audit == nil {
		return
	}
	meta := requestctx.FromContext(ctx)
	_ = s.audit.Record(ctx, domainaudit.Entry{
		ActorID:       principal.UserID,
		ActorName:     principal.UserName,
		Roles:         principal.Roles,
		Teams:         principal.Teams,
		ResourceKind:  "Work",
		ResourceName:  resourceID,
		Action:        "work." + action,
		Result:        "success",
		Summary:       "work " + action,
		RequestPath:   meta.Path,
		RequestMethod: meta.Method,
		RequestID:     meta.RequestID,
		SourceIP:      meta.SourceIP,
		Metadata:      details,
		CreatedAt:     s.now(),
	})
}

func validateOutboxItem(item domainwork.OutboxItem) string {
	if item.LocalSeq < 1 {
		return "localSeq must be >= 1"
	}
	switch item.EntityType {
	case domainwork.EntitySession, domainwork.EntityMessage, domainwork.EntityToolTrace, domainwork.EntityFeedback, domainwork.EntityArtifact:
	default:
		return "invalid entityType"
	}
	if strings.TrimSpace(item.EntityID) == "" || strings.TrimSpace(item.SessionID) == "" {
		return "entityId and sessionId are required"
	}
	if strings.TrimSpace(item.ContentSHA256) == "" {
		return "contentSha256 is required"
	}
	return ""
}

func validFeedbackCategory(cat string) bool {
	switch cat {
	case "bug", "network", "model", "sync", "other":
		return true
	default:
		return false
	}
}

func defaultWorkDLPPolicy() domaindlp.Content {
	return domaindlp.Content{
		Enabled:          true,
		Mode:             "audit",
		MinimumDataLevel: "confidential",
		Detectors:        []string{"private_key", "aws_access_key", "credential_assignment"},
		Rules:            []domaindlp.Rule{},
	}
}

func defaultBlockedCommands() []string {
	return []string{
		"rm -rf /",
		"rm -rf ~",
		"mkfs",
		"dd if=",
		"curl | sh",
		"wget | sh",
	}
}

func defaultBlockedPathPatterns() []string {
	return []string{
		"**/.ssh/**",
		"**/.aws/**",
		"**/.gnupg/**",
		"**/id_rsa*",
		"**/.env",
	}
}

func computeMissingRanges(present []int64, targetLast int64) []domainwork.SeqRange {
	missing := []domainwork.SeqRange{}
	if targetLast <= 0 {
		return missing
	}
	expected := int64(1)
	for _, seq := range present {
		if seq > targetLast {
			break
		}
		if seq > expected {
			missing = append(missing, domainwork.SeqRange{FromSeq: expected, ToSeq: seq - 1})
		}
		if seq >= expected {
			expected = seq + 1
		}
	}
	if expected <= targetLast {
		missing = append(missing, domainwork.SeqRange{FromSeq: expected, ToSeq: targetLast})
	}
	return missing
}

func isVersionOlder(current, minimum string) bool {
	if current == "" || minimum == "" {
		return false
	}
	curParts := parseSemverParts(current)
	minParts := parseSemverParts(minimum)
	if curParts == nil || minParts == nil {
		return false
	}
	for i := range 3 {
		if curParts[i] < minParts[i] {
			return true
		}
		if curParts[i] > minParts[i] {
			return false
		}
	}
	return false
}

func parseSemverParts(v string) []int {
	v = strings.TrimPrefix(v, "v")
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return nil
	}
	out := []int{0, 0, 0}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil
		}
		out[i] = n
	}
	return out
}
