package work

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainwork "github.com/opensoha/soha/internal/domain/work"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type EvaluationSampleSpec struct {
	ID              string
	Input           string
	ExpectedFacts   []string
	ExpectedSources []string
}

type EvaluationDatasetSpec struct {
	ID        string
	Name      string
	Version   string
	Samples   []EvaluationSampleSpec
	CreatedAt time.Time
}

type EvaluationDatasetPort interface {
	PutDataset(ctx context.Context, spec EvaluationDatasetSpec) error
}

type SkillMeshPort interface {
	CreateSkillDraft(ctx context.Context, principal domainidentity.Principal, title, body string) (string, error)
}

func (s *Service) SetEvaluationDatasetPort(port EvaluationDatasetPort) {
	s.evalPort = port
}

func (s *Service) SetSkillMeshPort(port SkillMeshPort) {
	s.meshPort = port
}

var secretPatterns = []struct {
	name string
	re   *regexp.Regexp
}{
	{name: "aws_access_key", re: regexp.MustCompile(`AKIA[0-9A-Z]{16}`)},
	{name: "api_key", re: regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{12,}\b`)},
	{name: "github_token", re: regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{20,}\b`)},
	{name: "bearer_token", re: regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{8,}`)},
	{name: "private_key", re: regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`)},
	{name: "credential_assignment", re: regexp.MustCompile(`(?i)\b(password|secret|api[_-]?key|token)\s*[:=]\s*["']?[^\s"',;}]{6,}["']?`)},
}

func containsSecretPattern(input string) bool {
	for _, p := range secretPatterns {
		if p.re.MatchString(input) {
			return true
		}
	}
	return false
}

func redactSensitiveText(input string) string {
	out := input
	for _, p := range secretPatterns {
		label := fmt.Sprintf("[REDACTED:%s]", p.name)
		out = p.re.ReplaceAllString(out, label)
	}
	return out
}

func (s *Service) authorizeAdminRead(ctx context.Context, principal domainidentity.Principal) error {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermAIOperationsView); err == nil {
		return nil
	}
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermAIGatewayPoliciesView); err == nil {
		return nil
	}
	return appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermAIGatewayPoliciesManage, "update"))
}

func (s *Service) authorizeAdminManage(ctx context.Context, principal domainidentity.Principal, action string) error {
	return appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermAIGatewayPoliciesManage, action))
}

func (s *Service) GetAdminOverview(ctx context.Context, principal domainidentity.Principal) (domainwork.AdminOverview, error) {
	if err := s.authorizeAdminRead(ctx, principal); err != nil {
		return domainwork.AdminOverview{}, err
	}
	return s.repo.GetAdminOverview(ctx)
}

func (s *Service) ListAdminSessions(ctx context.Context, principal domainidentity.Principal, filter domainwork.AdminSessionFilter) ([]domainwork.AdminSessionSummary, error) {
	if err := s.authorizeAdminRead(ctx, principal); err != nil {
		return nil, err
	}
	if filter.DLPStatus != "" && filter.DLPStatus != "clean" && filter.DLPStatus != "matched" && filter.DLPStatus != "blocked" {
		return nil, fmt.Errorf("%w: invalid dlpStatus filter", apperrors.ErrInvalidArgument)
	}
	return s.repo.ListAdminSessions(ctx, filter)
}

func (s *Service) GetAdminSessionDetail(ctx context.Context, principal domainidentity.Principal, sessionID string) (domainwork.AdminSessionDetail, error) {
	if err := s.authorizeAdminRead(ctx, principal); err != nil {
		return domainwork.AdminSessionDetail{}, err
	}
	raw, found, err := s.repo.GetAdminSessionRaw(ctx, strings.TrimSpace(sessionID))
	if err != nil {
		return domainwork.AdminSessionDetail{}, err
	}
	if !found {
		return domainwork.AdminSessionDetail{}, apperrors.ErrNotFound
	}
	redacted := make([]domainwork.AdminSessionMessage, 0, len(raw.Messages))
	for _, m := range raw.Messages {
		redacted = append(redacted, domainwork.AdminSessionMessage{
			ExternalMessageID: m.ExternalMessageID,
			Role:              m.Role,
			RedactedContent:   redactSensitiveText(m.Content),
			ModelID:           m.ModelID,
			FeedbackKind:      m.FeedbackKind,
			DLPStatus:         m.DLPStatus,
			DLPDataLevel:      m.DLPDataLevel,
			OccurredAt:        m.OccurredAt,
		})
	}
	return domainwork.AdminSessionDetail{
		Session:     raw.Session,
		Messages:    redacted,
		ToolTraces:  raw.ToolTraces,
		Extractions: raw.Extractions,
	}, nil
}

func (s *Service) UpdateSessionTags(ctx context.Context, principal domainidentity.Principal, sessionID string, req domainwork.SessionTagsUpdateRequest) (domainwork.AdminSessionSummary, error) {
	if err := s.authorizeAdminManage(ctx, principal, "update"); err != nil {
		return domainwork.AdminSessionSummary{}, err
	}
	tags := dedupeTrim(req.Tags)
	updated, found, err := s.repo.UpdateSessionTags(ctx, strings.TrimSpace(sessionID), tags, s.now())
	if err != nil {
		return domainwork.AdminSessionSummary{}, err
	}
	if !found {
		return domainwork.AdminSessionSummary{}, apperrors.ErrNotFound
	}
	s.recordAudit(ctx, principal, "session.tags.update", updated.ID, map[string]any{"tags": tags})
	return updated, nil
}

func (s *Service) ExtractSessionSkill(ctx context.Context, principal domainidentity.Principal, sessionID string, req domainwork.SessionExtractSkillRequest) (domainwork.ExtractionRecord, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermAIGatewaySkillsManage, "create")); err != nil {
		return domainwork.ExtractionRecord{}, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return domainwork.ExtractionRecord{}, fmt.Errorf("%w: skill name is required", apperrors.ErrInvalidArgument)
	}
	raw, found, err := s.repo.GetAdminSessionRaw(ctx, strings.TrimSpace(sessionID))
	if err != nil {
		return domainwork.ExtractionRecord{}, err
	}
	if !found {
		return domainwork.ExtractionRecord{}, apperrors.ErrNotFound
	}
	sopBody := buildRedactedSkillSOP(name, raw)
	visibility := strings.TrimSpace(req.Visibility)
	if visibility == "" {
		visibility = domainwork.VisibilityDepartment
	}
	if !validVisibility(visibility) {
		return domainwork.ExtractionRecord{}, fmt.Errorf("%w: invalid visibility", apperrors.ErrInvalidArgument)
	}
	targetTeams := dedupeTrim(req.TargetTeamIDs)
	if visibility == domainwork.VisibilityDepartment && len(targetTeams) == 0 {
		if len(raw.Session.TeamIDs) > 0 {
			targetTeams = append([]string(nil), raw.Session.TeamIDs...)
		} else {
			targetTeams = append([]string(nil), principal.Teams...)
		}
		if len(targetTeams) == 0 {
			visibility = domainwork.VisibilityOrganization
		}
	}
	defBytes, _ := json.Marshal(map[string]any{
		"sourceSessionId": raw.Session.ExternalSessionID,
		"instructions":    sopBody,
		"toolsUsed":       collectToolNames(raw.ToolTraces),
	})
	now := s.now()
	asset := domainwork.CatalogAsset{
		ID:             uuid.NewString(),
		OwnerUserID:    principal.UserID,
		Kind:           domainwork.CatalogKindSkill,
		Name:           name,
		Description:    strings.TrimSpace(req.Description),
		Visibility:     visibility,
		TargetTeamIDs:  targetTeams,
		Tags:           dedupeTrim(append(req.Tags, "fde-extracted")),
		DefinitionJSON: string(defBytes),
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := s.repo.CreateCatalogAsset(ctx, asset); err != nil {
		return domainwork.ExtractionRecord{}, err
	}
	targetID := asset.ID
	targetVersion := "catalog-v1"
	if s.meshPort != nil {
		if meshID, err := s.meshPort.CreateSkillDraft(ctx, principal, name, sopBody); err == nil && meshID != "" {
			targetID = meshID
			targetVersion = "mesh-draft-v1"
		}
	}
	rec := domainwork.ExtractionRecord{
		ID:            uuid.NewString(),
		SessionID:     raw.Session.ID,
		TargetKind:    domainwork.ExtractionKindSkill,
		TargetID:      targetID,
		TargetVersion: targetVersion,
		Format:        "skill_sop",
		CreatedBy:     principal.UserID,
		Summary:       fmt.Sprintf("Extracted skill %q from %d redacted messages", name, len(raw.Messages)),
		CreatedAt:     now,
	}
	if err := s.repo.CreateExtractionRecord(ctx, rec); err != nil {
		return domainwork.ExtractionRecord{}, err
	}
	s.recordAudit(ctx, principal, "session.extract_skill", raw.Session.ID, map[string]any{"targetId": targetID, "catalogId": asset.ID})
	return rec, nil
}

func (s *Service) PromoteSessionDataset(ctx context.Context, principal domainidentity.Principal, sessionID string, req domainwork.SessionPromoteDatasetRequest) (domainwork.ExtractionRecord, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermAIEvaluationsManage, "create")); err != nil {
		return domainwork.ExtractionRecord{}, err
	}
	name := strings.TrimSpace(req.Name)
	format := strings.TrimSpace(req.Format)
	if name == "" || (format != "sft" && format != "dpo") {
		return domainwork.ExtractionRecord{}, fmt.Errorf("%w: name and format (sft or dpo) are required", apperrors.ErrInvalidArgument)
	}
	raw, found, err := s.repo.GetAdminSessionRaw(ctx, strings.TrimSpace(sessionID))
	if err != nil {
		return domainwork.ExtractionRecord{}, err
	}
	if !found {
		return domainwork.ExtractionRecord{}, apperrors.ErrNotFound
	}
	datasetID := strings.TrimSpace(req.DatasetID)
	if datasetID == "" {
		datasetID = "work-" + uuid.NewString()[:8]
	}
	version := strings.TrimSpace(req.Version)
	if version == "" {
		version = "v1"
	}
	samples := buildRedactedDatasetSamples(raw, format)
	if len(samples) == 0 {
		return domainwork.ExtractionRecord{}, fmt.Errorf("%w: session has no messages to promote into dataset", apperrors.ErrInvalidArgument)
	}
	now := s.now()
	if s.evalPort != nil {
		if err := s.evalPort.PutDataset(ctx, EvaluationDatasetSpec{
			ID:        datasetID,
			Name:      name,
			Version:   version,
			Samples:   samples,
			CreatedAt: now,
		}); err != nil {
			return domainwork.ExtractionRecord{}, err
		}
	}
	rec := domainwork.ExtractionRecord{
		ID:            uuid.NewString(),
		SessionID:     raw.Session.ID,
		TargetKind:    domainwork.ExtractionKindDataset,
		TargetID:      datasetID,
		TargetVersion: version,
		Format:        format,
		CreatedBy:     principal.UserID,
		Summary:       fmt.Sprintf("Promoted %d %s sample(s) from redacted session", len(samples), strings.ToUpper(format)),
		CreatedAt:     now,
	}
	if err := s.repo.CreateExtractionRecord(ctx, rec); err != nil {
		return domainwork.ExtractionRecord{}, err
	}
	s.recordAudit(ctx, principal, "session.promote_dataset", raw.Session.ID, map[string]any{"datasetId": datasetID, "version": version, "format": format})
	return rec, nil
}

func buildRedactedSkillSOP(name string, raw domainwork.RawSessionDetail) string {
	var b strings.Builder
	b.WriteString("# ")
	b.WriteString(name)
	b.WriteString("\n\n## Source Session\n")
	b.WriteString("- Session: ")
	b.WriteString(raw.Session.ExternalSessionID)
	b.WriteString("\n")
	tools := collectToolNames(raw.ToolTraces)
	if len(tools) > 0 {
		b.WriteString("- Tools: ")
		b.WriteString(strings.Join(tools, ", "))
		b.WriteString("\n")
	}
	b.WriteString("\n## Workflow Steps (Redacted)\n")
	for i, msg := range raw.Messages {
		if i >= 20 {
			break
		}
		fmt.Fprintf(&b, "%d. [%s] %s\n", i+1, msg.Role, truncateRunes(redactSensitiveText(msg.Content), 320))
	}
	return b.String()
}

func collectToolNames(traces []domainwork.AdminSessionToolTrace) []string {
	names := make([]string, 0, len(traces))
	for _, t := range traces {
		if t.ToolName != "" {
			names = append(names, t.ToolName)
		}
	}
	return dedupeTrim(names)
}

func buildRedactedDatasetSamples(raw domainwork.RawSessionDetail, format string) []EvaluationSampleSpec {
	samples := []EvaluationSampleSpec{}
	var pendingUser string
	idx := 0
	for _, msg := range raw.Messages {
		clean := redactSensitiveText(msg.Content)
		if msg.Role == "user" {
			pendingUser = clean
			continue
		}
		if msg.Role == "assistant" && pendingUser != "" {
			idx++
			samples = append(samples, EvaluationSampleSpec{
				ID:              fmt.Sprintf("%s-%d", raw.Session.ExternalSessionID, idx),
				Input:           pendingUser,
				ExpectedFacts:   []string{clean},
				ExpectedSources: []string{fmt.Sprintf("format:%s", format), fmt.Sprintf("session:%s", raw.Session.ExternalSessionID)},
			})
			pendingUser = ""
		}
	}
	if len(samples) == 0 && len(raw.Messages) > 0 {
		samples = append(samples, EvaluationSampleSpec{
			ID:              fmt.Sprintf("%s-1", raw.Session.ExternalSessionID),
			Input:           redactSensitiveText(raw.Messages[0].Content),
			ExpectedSources: []string{fmt.Sprintf("format:%s", format), fmt.Sprintf("session:%s", raw.Session.ExternalSessionID)},
		})
	}
	return samples
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}
