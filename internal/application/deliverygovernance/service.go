// Package deliverygovernance contains the release-candidate governance gate.
// It is deliberately independent from HTTP and the delivery orchestration
// service so plan confirmation and runner callbacks can share one decision.
package deliverygovernance

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domaintest "github.com/opensoha/soha/internal/domain/deliverytest"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/requestctx"
)

const (
	DecisionAllowed = "allowed"
	DecisionBlocked = "blocked"
	DecisionPending = "pending"

	SignatureVerificationUnavailable = "signature_verification_unavailable: cryptographic bundle signature verification is not enabled"
	SignatureStatusUnavailable       = "unavailable"
	SignatureStatusNotRequired       = "not_required"
)

// EvidenceReader is the small read surface needed by the governance gate.
// Keeping it narrow lets delivery, callbacks, and tests share the same policy.
type EvidenceReader interface {
	GetReleaseBundle(context.Context, string) (domaindelivery.ReleaseBundle, error)
	ListExecutionTasks(context.Context, domaindelivery.ExecutionTaskFilter) ([]domaindelivery.ExecutionTask, error)
	ListArtifacts(context.Context, domaindelivery.ArtifactFilter) ([]domaindelivery.ExecutionArtifact, error)
}

type AuditRecorder interface {
	Record(context.Context, domainaudit.Entry) error
}

type TestRunEvidenceReader interface {
	ListTestRuns(context.Context, domaintest.TestRunFilter) ([]domaintest.TestRun, error)
}

type SigningKeyReader interface {
	GetSigningKeyByKeyID(context.Context, string) (domaindelivery.SigningKey, error)
}

type testPlanReader interface {
	ListTestPlans(context.Context, domaintest.TestPlanFilter) ([]domaintest.TestPlan, error)
}

type Service struct {
	evidence    EvidenceReader
	audit       AuditRecorder
	testRuns    TestRunEvidenceReader
	testPlans   testPlanReader
	signingKeys SigningKeyReader
}

func New(evidence EvidenceReader, audit AuditRecorder) (*Service, error) {
	if isNil(evidence) {
		return nil, fmt.Errorf("%w: governance evidence reader is required", apperrors.ErrInvalidArgument)
	}
	if isNil(audit) {
		return nil, fmt.Errorf("%w: governance audit recorder is required", apperrors.ErrInvalidArgument)
	}
	return &Service{evidence: evidence, audit: audit}, nil
}

func (s *Service) SetTestRunReader(reader TestRunEvidenceReader) {
	if isNil(reader) {
		reader = nil
	}
	s.testRuns = reader
	s.testPlans, _ = reader.(testPlanReader)
}

func (s *Service) SetSigningKeyReader(reader SigningKeyReader) {
	if isNil(reader) {
		reader = nil
	}
	s.signingKeys = reader
}

func (s *Service) ResolveTestPlanIDsByKeys(ctx context.Context, appID string, keys []string) ([]string, []string, error) {
	if s.testPlans == nil {
		return nil, keys, nil
	}
	matched, err := s.enabledTestPlansByKey(ctx, appID, keys)
	if err != nil {
		return nil, nil, err
	}
	var ids, missing []string
	for _, key := range keys {
		if id := matched[key]; id != "" {
			ids = append(ids, id)
		} else {
			missing = append(missing, key)
		}
	}
	return ids, missing, nil
}

func (s *Service) enabledTestPlansByKey(ctx context.Context, appID string, keys []string) (map[string]string, error) {
	enabled := true
	filter := domaintest.TestPlanFilter{ApplicationID: appID, Enabled: &enabled, Limit: 200}
	matched := make(map[string]string, len(keys))
	for len(matched) < len(keys) {
		plans, err := s.testPlans.ListTestPlans(ctx, filter)
		if err != nil {
			return nil, fmt.Errorf("list enabled test plans for floor policy: %w", err)
		}
		for _, plan := range plans {
			if plan.ApplicationID == appID && plan.Enabled && slices.Contains(keys, plan.Key) {
				matched[plan.Key] = plan.ID
			}
		}
		if len(plans) < filter.Limit {
			break
		}
		filter.Offset += len(plans)
	}
	return matched, nil
}

// Request describes the candidate and control state at confirmation time.
// ApprovalStatus is only required when RequiresApproval is true.
type Request struct {
	PlanID                   string
	ApplicationID            string
	ApplicationEnvironmentID string
	Action                   string
	ReleaseBundleID          string
	RequiresValidation       bool
	RequiredTestPlanIDs      []string
	AllowedTestSourceEnvIDs  []string
	ApproverID               string
	ExpectedArtifactDigest   string
	RequireSignedBundle      bool
	RequiresApproval         bool
	ApprovalStatus           string
	AIStatus                 string
	// Supplied only after the owning runtime revalidates the plan's frozen resources and preflight result.
	ValidatedPreflightTaskIDs []string
}

type Decision struct {
	Status          string    `json:"status"`
	Allowed         bool      `json:"allowed"`
	PlanID          string    `json:"planId,omitempty"`
	ReleaseBundleID string    `json:"releaseBundleId,omitempty"`
	SignatureStatus string    `json:"signatureStatus"`
	Reasons         []string  `json:"reasons,omitempty"`
	Evidence        Evidence  `json:"evidence"`
	EvaluatedAt     time.Time `json:"evaluatedAt"`
}

type Evidence struct {
	ValidationTaskIDs []string `json:"validationTaskIds,omitempty"`
	FailedTaskIDs     []string `json:"failedTaskIds,omitempty"`
	ArtifactIDs       []string `json:"artifactIds,omitempty"`
	ValidationRunIDs  []string `json:"validationRunIds,omitempty"`
	CandidateDigest   string   `json:"candidateDigest,omitempty"`
	AIStatus          string   `json:"aiStatus,omitempty"`
}

func (s *Service) Evaluate(ctx context.Context, principal domainidentity.Principal, req Request) (Decision, error) {
	decision, err := s.EvaluateReadOnly(ctx, req)
	if err != nil {
		return Decision{}, err
	}
	if err := s.recordDecision(ctx, principal, req, decision); err != nil {
		return Decision{}, err
	}
	return decision, nil
}

func (s *Service) EvaluateReadOnly(ctx context.Context, req Request) (Decision, error) {
	if strings.TrimSpace(req.ApplicationID) == "" || strings.TrimSpace(req.ApplicationEnvironmentID) == "" {
		return Decision{}, fmt.Errorf("%w: applicationId and applicationEnvironmentId are required", apperrors.ErrInvalidArgument)
	}
	if strings.TrimSpace(req.PlanID) == "" {
		return Decision{}, fmt.Errorf("%w: planId is required", apperrors.ErrInvalidArgument)
	}
	if strings.TrimSpace(req.Action) == "" {
		return Decision{}, fmt.Errorf("%w: action is required", apperrors.ErrInvalidArgument)
	}
	now := time.Now().UTC()
	decision := Decision{
		Status:          DecisionAllowed,
		Allowed:         true,
		PlanID:          strings.TrimSpace(req.PlanID),
		SignatureStatus: SignatureStatusNotRequired,
		EvaluatedAt:     now,
		Evidence:        Evidence{AIStatus: strings.TrimSpace(req.AIStatus)},
	}

	if req.RequiresApproval && !strings.EqualFold(strings.TrimSpace(req.ApprovalStatus), "approved") {
		decision.block("approval is required before execution")
	}
	decision.ReleaseBundleID = strings.TrimSpace(req.ReleaseBundleID)
	if req.RequireSignedBundle {
		if s.signingKeys == nil {
			decision.SignatureStatus = SignatureStatusUnavailable
			decision.block(SignatureVerificationUnavailable)
			if decision.ReleaseBundleID == "" {
				decision.requireTestPlans(req.RequiredTestPlanIDs, nil)
			}
			return decision, nil
		}
		if decision.ReleaseBundleID == "" {
			decision.SignatureStatus = domaindelivery.SignatureStatusUnsigned
			decision.block("releaseBundleId is required for a signed release")
			decision.requireTestPlans(req.RequiredTestPlanIDs, nil)
			return decision, nil
		}
	}
	if req.RequireSignedBundle || req.RequiresValidation || len(req.RequiredTestPlanIDs) > 0 {
		if decision.ReleaseBundleID == "" {
			decision.block("releaseBundleId is required for a governed release")
			decision.requireTestPlans(req.RequiredTestPlanIDs, nil)
		} else if err := s.evaluateCandidate(ctx, &decision, req); err != nil {
			return Decision{}, err
		}
	}
	return decision, nil
}

func (s *Service) evaluateCandidate(ctx context.Context, decision *Decision, req Request) error {
	bundle, err := s.evidence.GetReleaseBundle(ctx, strings.TrimSpace(req.ReleaseBundleID))
	if err != nil {
		return fmt.Errorf("get release bundle evidence: %w", err)
	}
	if strings.TrimSpace(bundle.ApplicationID) != strings.TrimSpace(req.ApplicationID) || strings.TrimSpace(bundle.ApplicationEnvironmentID) != "" && strings.TrimSpace(bundle.ApplicationEnvironmentID) != strings.TrimSpace(req.ApplicationEnvironmentID) {
		decision.block("release bundle scope does not match delivery plan")
	}
	if !isCompletedStatus(bundle.Status) && !strings.EqualFold(strings.TrimSpace(bundle.Status), "ready") {
		decision.block(fmt.Sprintf("release bundle is not complete: %s", firstNonEmpty(bundle.Status, "unknown")))
	}
	decision.Evidence.CandidateDigest = strings.TrimSpace(bundle.ArtifactDigest)
	if decision.Evidence.CandidateDigest == "" {
		decision.block("release bundle has no immutable artifact digest")
	}

	if req.ExpectedArtifactDigest != "" && req.ExpectedArtifactDigest != bundle.ArtifactDigest {
		decision.block("candidate artifact digest has changed since the delivery plan was frozen")
	}

	if req.RequireSignedBundle {
		status, reason, err := s.evaluateBundleSignature(ctx, bundle)
		if err != nil {
			return err
		}
		decision.SignatureStatus = status
		if reason != "" {
			decision.block(reason)
		}
	}
	if err := s.evaluateTestRuns(ctx, decision, req, bundle); err != nil {
		return err
	}
	if !req.RequiresValidation {
		return nil
	}
	if err := s.evaluateValidationTasks(ctx, decision, req, bundle.ArtifactDigest); err != nil {
		return err
	}
	artifacts, err := s.evidence.ListArtifacts(ctx, domaindelivery.ArtifactFilter{ReleaseBundleID: req.ReleaseBundleID, Limit: 500})
	if err != nil {
		return fmt.Errorf("list release validation artifacts: %w", err)
	}
	evaluateCandidateArtifacts(decision, req, bundle, artifacts)
	return nil
}

func (s *Service) evaluateBundleSignature(ctx context.Context, bundle domaindelivery.ReleaseBundle) (status, reason string, err error) {
	if strings.TrimSpace(bundle.SignatureKeyID) == "" || strings.TrimSpace(bundle.SignaturePayload) == "" {
		return domaindelivery.SignatureStatusUnsigned, "bundle_signature_missing: release bundle is not cryptographically signed", nil
	}
	key, err := s.signingKeys.GetSigningKeyByKeyID(ctx, bundle.SignatureKeyID)
	if err != nil && !errors.Is(err, apperrors.ErrNotFound) {
		return "", "", fmt.Errorf("get bundle signing key: %w", err)
	}
	if err != nil || !key.Enabled || (key.ApplicationID != "" && key.ApplicationID != bundle.ApplicationID) {
		return domaindelivery.SignatureStatusInvalid, "bundle_signature_untrusted_key: signing key is missing, disabled, or out of application scope", nil
	}
	if err := domaindelivery.VerifyEd25519BundleSignature(key.PublicKeyPEM, bundle.ApplicationID, bundle.EffectiveManifestDigest(), bundle.SignaturePayload); err != nil {
		return domaindelivery.SignatureStatusInvalid, "bundle_signature_invalid: cryptographic signature verification failed", nil
	}
	return domaindelivery.SignatureStatusVerified, "", nil
}

func (s *Service) sourceBundleID(ctx context.Context, req Request, bundle domaindelivery.ReleaseBundle) (string, error) {
	id := evidenceString(bundle.Metadata, "sourceReleaseBundleId")
	if id == "" || id == bundle.ID || len(req.AllowedTestSourceEnvIDs) == 0 || bundle.ArtifactDigest == "" {
		return "", nil
	}
	source, err := s.evidence.GetReleaseBundle(ctx, id)
	if errors.Is(err, apperrors.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("get source release bundle evidence: %w", err)
	}
	if source.ID != id || source.ApplicationID != bundle.ApplicationID || source.ArtifactDigest != bundle.ArtifactDigest {
		return "", nil
	}
	return id, nil
}

func (s *Service) evaluateTestRuns(ctx context.Context, decision *Decision, req Request, bundle domaindelivery.ReleaseBundle) error {
	if s.testRuns == nil {
		decision.requireTestPlans(req.RequiredTestPlanIDs, nil)
		return nil
	}
	sourceID, err := s.sourceBundleID(ctx, req, bundle)
	if err != nil {
		return err
	}
	passed := make(map[string]bool, len(req.RequiredTestPlanIDs))
	envIDs := append([]string{req.ApplicationEnvironmentID}, req.AllowedTestSourceEnvIDs...)
	slices.Sort(envIDs)
	for _, envID := range slices.Compact(envIDs) {
		if envID == "" {
			continue
		}
		filter := domaintest.TestRunFilter{ApplicationID: req.ApplicationID, ApplicationEnvironmentID: envID, ReleaseBundleID: req.ReleaseBundleID}
		allowedSource := sourceID
		if envID == req.ApplicationEnvironmentID {
			allowedSource = ""
		}
		if err := s.evaluateEnvironmentRuns(ctx, decision, req, bundle.ArtifactDigest, allowedSource, filter, passed); err != nil {
			return err
		}
	}
	decision.requireTestPlans(req.RequiredTestPlanIDs, passed)
	slices.Sort(decision.Evidence.ValidationRunIDs)
	return nil
}

func (s *Service) evaluateEnvironmentRuns(ctx context.Context, decision *Decision, req Request, digest, sourceID string, filter domaintest.TestRunFilter, passed map[string]bool) error {
	planIDs := req.RequiredTestPlanIDs
	filter.Limit = 1
	if len(planIDs) == 0 {
		planIDs = []string{""}
		filter.Limit = 200
	}
	for _, planID := range planIDs {
		filter.TestPlanID = planID
		latest := make(map[string]domaintest.TestRun)
		if err := s.collectLatestRuns(ctx, filter, latest); err != nil {
			return err
		}
		if sourceID != "" {
			sourceFilter := filter
			sourceFilter.ReleaseBundleID = sourceID
			if err := s.collectLatestRuns(ctx, sourceFilter, latest); err != nil {
				return err
			}
		}
		for _, run := range latest {
			if reason := testRunRejection(run, req.ApproverID, digest); reason != "" {
				if planID != "" {
					decision.Reasons = appendReason(decision.Reasons, reason)
				}
				continue
			}
			passed[run.TestPlanID] = true
			decision.Evidence.ValidationRunIDs = appendReason(decision.Evidence.ValidationRunIDs, run.ID)
		}
	}
	return nil
}

func (s *Service) collectLatestRuns(ctx context.Context, filter domaintest.TestRunFilter, latest map[string]domaintest.TestRun) error {
	runs, err := s.testRuns.ListTestRuns(ctx, filter)
	if err != nil {
		return fmt.Errorf("list release test runs: %w", err)
	}
	for _, run := range runs {
		if run.ApplicationID != filter.ApplicationID || run.ApplicationEnvironmentID != filter.ApplicationEnvironmentID ||
			run.ReleaseBundleID != filter.ReleaseBundleID || run.TestPlanID == "" || (filter.TestPlanID != "" && run.TestPlanID != filter.TestPlanID) {
			continue
		}
		current, exists := latest[run.TestPlanID]
		if !exists || run.CreatedAt.After(current.CreatedAt) || (run.CreatedAt.Equal(current.CreatedAt) && run.ID < current.ID) {
			latest[run.TestPlanID] = run
		}
	}
	return nil
}

func testRunRejection(run domaintest.TestRun, approverID, digest string) string {
	prefix := fmt.Sprintf("testPlanId %q has run %s in %s", run.TestPlanID, run.ID, run.ApplicationEnvironmentID)
	switch {
	case run.VerdictScope == domaintest.VerdictScopeDiagnosticOnly:
		return fmt.Sprintf("testPlanId %q has diagnostic_only run %s (%s)", run.TestPlanID, run.ID, firstNonEmpty(run.InvalidationReason, "no promotion proof"))
	case run.Status != domaintest.RunStatusPassed:
		return fmt.Sprintf("%s with status %s", prefix, run.Status)
	case run.VerdictScope != domaintest.VerdictScopePromotionEligible || !run.ObservedTargetProof.ProofComplete:
		return prefix + " without complete promotion proof"
	case run.TotalCases <= 0 || run.PassedCases <= 0:
		return prefix + " without passing test cases"
	case digest == "" || run.BundleArtifactDigest != digest || run.ObservedTargetProof.ObservedDigest != digest:
		return prefix + " with a digest that does not match the candidate"
	case run.SubmittedBy != "" && approverID != "" && strings.EqualFold(run.SubmittedBy, approverID):
		return prefix + " submitted by the delivery approver"
	}
	return ""
}

func evaluateCandidateArtifacts(decision *Decision, req Request, bundle domaindelivery.ReleaseBundle, artifacts []domaindelivery.ExecutionArtifact) {
	for _, artifact := range artifacts {
		if !isValidationArtifact(artifact.Kind) || !matchesEvidenceScope(req, artifact.ReleaseBundleID, artifact.ApplicationID, artifact.ApplicationEnvironmentID) ||
			evidenceString(artifact.Metadata, "testPlanId") != "" {
			continue
		}
		if digest := evidenceString(artifact.Metadata, "bundleArtifactDigest"); digest != "" && digest != bundle.ArtifactDigest {
			continue
		}
		decision.Evidence.ArtifactIDs = appendReason(decision.Evidence.ArtifactIDs, artifact.ID)
		if isArtifactFailure(artifact) {
			decision.block(fmt.Sprintf("validation artifact %s reports failure", firstNonEmpty(artifact.Name, artifact.ID, artifact.Kind)))
		}
	}
}

func (s *Service) evaluateValidationTasks(ctx context.Context, decision *Decision, req Request, bundleDigest string) error {
	tasks, err := s.evidence.ListExecutionTasks(ctx, domaindelivery.ExecutionTaskFilter{ReleaseBundleID: req.ReleaseBundleID, Limit: 500})
	if err != nil {
		return fmt.Errorf("list release validation tasks: %w", err)
	}
	for _, id := range req.ValidatedPreflightTaskIDs {
		decision.Evidence.ValidationTaskIDs = appendReason(decision.Evidence.ValidationTaskIDs, id)
	}
	validationCount := len(decision.Evidence.ValidationTaskIDs) + len(decision.Evidence.ValidationRunIDs)
	for _, task := range tasks {
		if !isValidationTask(task.TaskKind) || !matchesEvidenceScope(req, task.ReleaseBundleID, task.ApplicationID, task.ApplicationEnvironmentID) ||
			task.TaskKind == "test_plan" || evidenceString(task.Payload, "testPlanId") != "" {
			continue
		}
		if evaluateValidationTask(decision, task, bundleDigest) {
			validationCount++
		}
	}
	if validationCount == 0 && len(req.RequiredTestPlanIDs) == 0 {
		decision.block("no completed validation task is attached to the release bundle")
	}
	return nil
}

func evaluateValidationTask(decision *Decision, task domaindelivery.ExecutionTask, bundleDigest string) bool {
	if isCompletedStatus(task.Status) {
		if reportedFailure(task.Result) {
			decision.block(fmt.Sprintf("validation task %s reports failure", task.ID))
			return false
		}
		if !isPromotionEligibleEvidence(task.Payload, bundleDigest) || !isPromotionEligibleEvidence(task.Result, bundleDigest) {
			return false
		}
	} else {
		decision.Evidence.FailedTaskIDs = appendReason(decision.Evidence.FailedTaskIDs, task.ID)
		if isTerminalFailure(task.Status) {
			decision.block(fmt.Sprintf("validation task %s failed: %s", task.ID, firstNonEmpty(task.Status, "failed")))
		} else {
			decision.pending(fmt.Sprintf("validation task %s is still %s", task.ID, firstNonEmpty(task.Status, "pending")))
		}
	}
	decision.Evidence.ValidationTaskIDs = appendReason(decision.Evidence.ValidationTaskIDs, task.ID)
	return true
}

func (d *Decision) requireTestPlans(ids []string, passed map[string]bool) {
	for _, id := range ids {
		if !passed[id] {
			d.block(fmt.Sprintf("missing passing evidence for testPlanId %q", id))
		}
	}
}

func matchesEvidenceScope(req Request, bundleID, applicationID, environmentID string) bool {
	return (bundleID == "" || bundleID == req.ReleaseBundleID) &&
		(applicationID == "" || applicationID == req.ApplicationID) &&
		environmentID != "" && environmentID == req.ApplicationEnvironmentID
}

func evidenceString(metadata map[string]any, key string) string {
	value, _ := metadata[key].(string)
	return strings.TrimSpace(value)
}

func isPromotionEligibleEvidence(metadata map[string]any, expectedDigest string) bool {
	if value, present := metadata["promotionEligible"]; present {
		if eligible, ok := value.(bool); !ok || !eligible {
			return false
		}
	}
	if value, present := metadata["verdictScope"]; present {
		if scope, ok := value.(string); !ok || strings.EqualFold(strings.TrimSpace(scope), "diagnostic_only") {
			return false
		}
	}
	for _, key := range []string{"bundleArtifactDigest", "observedArtifactDigest"} {
		if _, present := metadata[key]; present {
			digest := evidenceString(metadata, key)
			if digest == "" || expectedDigest != "" && digest != expectedDigest {
				return false
			}
		}
	}
	return true
}

func (d *Decision) block(reason string) {
	d.Allowed = false
	d.Status = DecisionBlocked
	d.Reasons = appendReason(d.Reasons, reason)
}

func (d *Decision) pending(reason string) {
	if d.Status != DecisionBlocked {
		d.Status = DecisionPending
		d.Allowed = false
	}
	d.Reasons = appendReason(d.Reasons, reason)
}

func appendReason(reasons []string, reason string) []string {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return reasons
	}
	for _, existing := range reasons {
		if existing == reason {
			return reasons
		}
	}
	return append(reasons, reason)
}

func (s *Service) recordDecision(ctx context.Context, principal domainidentity.Principal, req Request, decision Decision) error {
	meta := requestctx.FromContext(ctx)
	return s.audit.Record(ctx, domainaudit.Entry{
		ActorID:       principal.UserID,
		ActorName:     principal.UserName,
		Roles:         principal.Roles,
		Teams:         principal.Teams,
		ResourceKind:  "delivery_plan",
		ResourceName:  req.PlanID,
		Action:        "delivery.governance.evaluate",
		Result:        decision.Status,
		Summary:       strings.Join(decision.Reasons, "; "),
		RequestPath:   meta.Path,
		RequestMethod: meta.Method,
		RequestID:     meta.RequestID,
		SourceIP:      meta.SourceIP,
		Metadata: map[string]any{
			"planId":                   req.PlanID,
			"applicationId":            req.ApplicationID,
			"applicationEnvironmentId": req.ApplicationEnvironmentID,
			"action":                   req.Action,
			"releaseBundleId":          req.ReleaseBundleID,
			"requiresValidation":       req.RequiresValidation,
			"requiredTestPlanIds":      req.RequiredTestPlanIDs,
			"requireSignedBundle":      req.RequireSignedBundle,
			"requiresApproval":         req.RequiresApproval,
			"approvalStatus":           req.ApprovalStatus,
			"aiStatus":                 req.AIStatus,
			"evidence":                 decision.Evidence,
		},
		CreatedAt: decision.EvaluatedAt,
	})
}

func isValidationTask(kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "verify", "check", "check_http", "check_k8s_event", "smoke_test", "test", "test_plan", "validation":
		return true
	default:
		return false
	}
}

func isValidationArtifact(kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "test_report", "junit", "scan_report":
		return true
	default:
		return false
	}
}

func isCompletedStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "completed", "succeeded", "success", "passed":
		return true
	default:
		return false
	}
}

func isTerminalFailure(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "failed", "canceled", "cancelled", "callback_timeout", "timeout", "error":
		return true
	default:
		return false
	}
}

func isArtifactFailure(artifact domaindelivery.ExecutionArtifact) bool {
	return isTerminalFailure(artifact.Status) || reportedFailure(artifact.Metadata)
}

func reportedFailure(metadata map[string]any) bool {
	for _, key := range []string{"status", "conclusion", "result", "outcome"} {
		if isTerminalFailure(evidenceString(metadata, key)) {
			return true
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func isNil(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Ptr, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}
