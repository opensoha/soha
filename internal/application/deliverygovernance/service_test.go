package deliverygovernance

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domaintest "github.com/opensoha/soha/internal/domain/deliverytest"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type evidenceFake struct {
	bundle    domaindelivery.ReleaseBundle
	sources   map[string]domaindelivery.ReleaseBundle
	tasks     []domaindelivery.ExecutionTask
	artifacts []domaindelivery.ExecutionArtifact
	err       error
}

func (f *evidenceFake) GetReleaseBundle(_ context.Context, id string) (domaindelivery.ReleaseBundle, error) {
	if f.err != nil || id == f.bundle.ID {
		return f.bundle, f.err
	}
	if source, ok := f.sources[id]; ok {
		return source, nil
	}
	return domaindelivery.ReleaseBundle{}, apperrors.ErrNotFound
}
func (f *evidenceFake) ListExecutionTasks(context.Context, domaindelivery.ExecutionTaskFilter) ([]domaindelivery.ExecutionTask, error) {
	return f.tasks, f.err
}
func (f *evidenceFake) ListArtifacts(context.Context, domaindelivery.ArtifactFilter) ([]domaindelivery.ExecutionArtifact, error) {
	return f.artifacts, f.err
}

type auditFake struct {
	entries []domainaudit.Entry
	err     error
}

func (f *auditFake) Record(_ context.Context, entry domainaudit.Entry) error {
	f.entries = append(f.entries, entry)
	return f.err
}

func governanceRequest() Request {
	return Request{
		PlanID:                   "plan-1",
		ApplicationID:            "app-1",
		ApplicationEnvironmentID: "binding-1",
		Action:                   "deploy",
		ReleaseBundleID:          "bundle-1",
		RequiresValidation:       true,
		RequiresApproval:         true,
		ApprovalStatus:           "approved",
		AIStatus:                 "available",
	}
}

func governanceEvidence() *evidenceFake {
	return &evidenceFake{
		bundle: domaindelivery.ReleaseBundle{
			ID:                       "bundle-1",
			ApplicationID:            "app-1",
			ApplicationEnvironmentID: "binding-1",
			Status:                   "completed",
			ArtifactDigest:           "sha256:abc",
		},
		tasks:     []domaindelivery.ExecutionTask{{ID: "task-verify", TaskKind: "verify", Status: "completed", ApplicationEnvironmentID: "binding-1"}},
		artifacts: []domaindelivery.ExecutionArtifact{{ID: "report-1", Kind: "test_report", Status: "passed", ApplicationEnvironmentID: "binding-1"}},
	}
}

func TestEvaluateRejectsLegacyNamedTestEvidence(t *testing.T) {
	req := governanceRequest()
	req.RequiredTestPlanIDs = []string{"integration", "smoke"}
	evidence := governanceEvidence()
	evidence.artifacts[0].Metadata = map[string]any{"testPlanId": "integration", "promotionEligible": true, "observedArtifactDigest": evidence.bundle.ArtifactDigest}
	evidence.tasks[0].Payload = map[string]any{"testPlanId": "smoke"}
	evidence.tasks[0].Result = map[string]any{"verdictScope": "promotion_eligible", "observedArtifactDigest": evidence.bundle.ArtifactDigest}
	service, _ := New(evidence, &auditFake{})
	decision, err := service.EvaluateReadOnly(t.Context(), req)
	reasons := strings.Join(decision.Reasons, " ")
	if err != nil || decision.Allowed || !strings.Contains(reasons, `testPlanId "smoke"`) || !strings.Contains(reasons, `testPlanId "integration"`) {
		t.Fatalf("legacy evidence decision = %+v, error = %v", decision, err)
	}
}

func TestEvaluateBlocksUnverifiableSignature(t *testing.T) {
	request := governanceRequest()
	request.RequireSignedBundle = true
	evidence := governanceEvidence()
	evidence.bundle.Metadata = map[string]any{"signatureRef": "claimed-signature"}
	evidence.artifacts = append(evidence.artifacts, domaindelivery.ExecutionArtifact{
		ID: "sig", Kind: "bundle_signature", Status: "ready", Ref: "signature-ref", ApplicationEnvironmentID: request.ApplicationEnvironmentID,
	})
	service, _ := New(evidence, &auditFake{})
	decision, err := service.EvaluateReadOnly(t.Context(), request)
	if err != nil || decision.Allowed || len(decision.Reasons) != 1 || decision.Reasons[0] != SignatureVerificationUnavailable {
		t.Fatalf("signature decision = %+v, error = %v", decision, err)
	}
}

func TestEvaluateReadOnlyUsesSameDecisionWithoutAudit(t *testing.T) {
	evidence := governanceEvidence()
	audit := &auditFake{}
	service, _ := New(evidence, audit)
	req := governanceRequest()
	read, err := service.EvaluateReadOnly(t.Context(), req)
	if err != nil || !read.Allowed || len(audit.entries) != 0 {
		t.Fatalf("read-only decision = %+v, audit = %v, err = %v", read, audit.entries, err)
	}
	execution, err := service.Evaluate(t.Context(), domainidentity.Principal{}, req)
	if err != nil || execution.Allowed != read.Allowed || execution.Status != read.Status || len(audit.entries) != 1 {
		t.Fatalf("execution decision = %+v, audit = %v, err = %v", execution, audit.entries, err)
	}
}

func TestEvaluateRejectsUnscopedValidation(t *testing.T) {
	evidence := governanceEvidence()
	evidence.tasks[0].ApplicationEnvironmentID = ""
	evidence.artifacts[0].ApplicationEnvironmentID = ""
	service, _ := New(evidence, &auditFake{})
	decision, err := service.EvaluateReadOnly(t.Context(), governanceRequest())
	if err != nil || decision.Allowed || len(decision.Evidence.ValidationTaskIDs)+len(decision.Evidence.ArtifactIDs) != 0 {
		t.Fatalf("unscoped evidence decision = %+v, error = %v", decision, err)
	}
}

func TestEvaluateAllowsCompleteCandidateAndAuditsEvidence(t *testing.T) {
	audit := &auditFake{}
	service, err := New(governanceEvidence(), audit)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	decision, err := service.Evaluate(context.Background(), domainidentity.Principal{UserID: "u-1", UserName: "tester"}, governanceRequest())
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if !decision.Allowed || decision.Status != DecisionAllowed {
		t.Fatalf("decision = %+v, want allowed", decision)
	}
	if decision.Evidence.CandidateDigest != "sha256:abc" || len(decision.Evidence.ValidationTaskIDs) != 1 || len(decision.Evidence.ArtifactIDs) != 1 {
		t.Fatalf("evidence = %+v, want bundle/task/report evidence", decision.Evidence)
	}
	if len(audit.entries) != 1 || audit.entries[0].Result != DecisionAllowed {
		t.Fatalf("audit entries = %+v, want one allowed entry", audit.entries)
	}
}

func TestEvaluateBlocksFailedValidationAndArtifact(t *testing.T) {
	evidence := governanceEvidence()
	evidence.tasks[0].Status = "failed"
	evidence.artifacts[0].Metadata = map[string]any{"conclusion": "failed"}
	audit := &auditFake{}
	service, _ := New(evidence, audit)
	decision, err := service.Evaluate(context.Background(), domainidentity.Principal{UserID: "u-1"}, governanceRequest())
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if decision.Allowed || decision.Status != DecisionBlocked || len(decision.Reasons) < 2 {
		t.Fatalf("decision = %+v, want blocked with task and artifact reasons", decision)
	}
	if audit.entries[0].Result != DecisionBlocked {
		t.Fatalf("audit result = %q, want blocked", audit.entries[0].Result)
	}
}

func TestEvaluateReportsPendingValidation(t *testing.T) {
	evidence := governanceEvidence()
	evidence.tasks[0].Status = "running"
	service, _ := New(evidence, &auditFake{})
	decision, err := service.Evaluate(context.Background(), domainidentity.Principal{}, governanceRequest())
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if decision.Allowed || decision.Status != DecisionPending {
		t.Fatalf("decision = %+v, want pending", decision)
	}
}

func TestEvaluateReadySharedCandidateRequiresValidatedEvidence(t *testing.T) {
	for _, scenario := range []string{"preflight", "missing", "other-environment", "other-application", "failed-test", "failed-report", "ready-test"} {
		t.Run(scenario, func(t *testing.T) {
			evidence := governanceEvidence()
			evidence.bundle.Status, evidence.bundle.ApplicationEnvironmentID = "ready", ""
			evidence.tasks, evidence.artifacts = nil, nil
			request := governanceRequest()
			request.ValidatedPreflightTaskIDs = []string{"preflight-task"}
			switch scenario {
			case "missing":
				request.ValidatedPreflightTaskIDs = []string{" "}
			case "other-environment":
				evidence.bundle.ApplicationEnvironmentID = "other"
			case "other-application":
				evidence.bundle.ApplicationID = "other"
			case "failed-test":
				evidence.tasks = []domaindelivery.ExecutionTask{{ID: "test", TaskKind: "test", Status: "failed", ApplicationEnvironmentID: request.ApplicationEnvironmentID}}
			case "failed-report":
				evidence.artifacts = []domaindelivery.ExecutionArtifact{{ID: "report", Kind: "test_report", Status: "failed", ApplicationEnvironmentID: request.ApplicationEnvironmentID}}
			case "ready-test":
				request.ValidatedPreflightTaskIDs = nil
				evidence.tasks = []domaindelivery.ExecutionTask{{ID: "test", TaskKind: "test", Status: "ready", ApplicationEnvironmentID: request.ApplicationEnvironmentID}}
			}
			audit := &auditFake{}
			service, _ := New(evidence, audit)
			decision, err := service.Evaluate(context.Background(), domainidentity.Principal{}, request)
			if err != nil || decision.Allowed != (scenario == "preflight") || len(audit.entries) != 1 {
				t.Fatalf("decision = %+v, err = %v", decision, err)
			}
			if scenario == "preflight" && (len(decision.Evidence.ValidationTaskIDs) != 1 || decision.Evidence.ValidationTaskIDs[0] != "preflight-task") {
				t.Fatalf("validated preflight was not audited: %+v", decision)
			}
		})
	}
}

func TestEvaluateFailsClosedWhenAuditFails(t *testing.T) {
	audit := &auditFake{err: errors.New("audit unavailable")}
	service, _ := New(governanceEvidence(), audit)
	if _, err := service.Evaluate(context.Background(), domainidentity.Principal{}, governanceRequest()); err == nil {
		t.Fatal("Evaluate() returned nil error when audit failed")
	}
}

func TestNewRejectsMissingDependencies(t *testing.T) {
	if _, err := New(nil, &auditFake{}); err == nil {
		t.Fatal("New(nil, audit) returned nil error")
	}
	if _, err := New(governanceEvidence(), nil); err == nil {
		t.Fatal("New(evidence, nil) returned nil error")
	}
}

func TestEvaluateRejectsIneligibleCompletedValidationWithoutTestPlan(t *testing.T) {
	for _, tc := range []struct {
		name, reason    string
		payload, result map[string]any
	}{
		{name: "diagnostic scope", payload: map[string]any{"verdictScope": "Diagnostic_Only"}},
		{name: "non-string scope", payload: map[string]any{"verdictScope": true}},
		{name: "mismatched observed digest", result: map[string]any{"observedArtifactDigest": "sha256:other"}},
		{name: "malformed bundle digest", payload: map[string]any{"bundleArtifactDigest": 1}},
		{name: "non-bool eligibility", result: map[string]any{"promotionEligible": 1}},
		{name: "failed conclusion takes priority", result: map[string]any{"conclusion": "failed", "verdictScope": "diagnostic_only"}, reason: "reports failure"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			evidence := governanceEvidence()
			evidence.tasks = []domaindelivery.ExecutionTask{{
				ID: "check", TaskKind: "verify", Status: "completed", ReleaseBundleID: evidence.bundle.ID,
				ApplicationEnvironmentID: evidence.bundle.ApplicationEnvironmentID,
				Payload:                  tc.payload, Result: tc.result,
			}}
			service, err := New(evidence, &auditFake{})
			if err != nil {
				t.Fatal(err)
			}
			decision, err := service.Evaluate(t.Context(), domainidentity.Principal{}, governanceRequest())
			if err != nil || decision.Status != DecisionBlocked || len(decision.Evidence.ValidationTaskIDs) != 0 {
				t.Fatalf("decision = %+v, err = %v", decision, err)
			}
			if tc.reason != "" && !strings.Contains(strings.Join(decision.Reasons, " "), tc.reason) {
				t.Fatalf("expected failure reason, got %v", decision.Reasons)
			}
		})
	}
}

type testRunEvidenceFake struct {
	filter domaintest.TestRunFilter
	runs   []domaintest.TestRun
}

func (f *testRunEvidenceFake) ListTestRuns(_ context.Context, filter domaintest.TestRunFilter) ([]domaintest.TestRun, error) {
	f.filter = filter
	return f.runs, nil
}

func TestEvaluateRequiresPromotionEligibleTestAProof(t *testing.T) {
	for _, tc := range []struct {
		name, scope, reason, observed, candidate string
		complete, allowed                        bool
	}{
		{"selected v2 tested v1 all green", "diagnostic_only", "observed_version_mismatch", "v1", "v2", false, false},
		{"observed v2 proof complete", "promotion_eligible", "", "v2", "v2", true, true},
		{"proof incomplete", "promotion_eligible", "", "v2", "v2", false, false},
		{"observed digest differs", "promotion_eligible", "", "v1", "v2", true, false},
		{"candidate digest differs", "promotion_eligible", "", "v2", "v1", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := governanceRequest()
			req.RequiredTestPlanIDs = []string{"integration"}
			evidence := governanceEvidence()
			evidence.bundle.ArtifactDigest = "v2"
			// A completed task and its uploaded report share the same proof as their test run.
			evidence.tasks[0].Payload = map[string]any{"testPlanId": "integration"}
			evidence.artifacts[0].Metadata = map[string]any{"testPlanId": "integration"}
			reader := &testRunEvidenceFake{runs: []domaintest.TestRun{{
				ID: "run-test-a", TestPlanID: "integration", ApplicationID: req.ApplicationID,
				ApplicationEnvironmentID: req.ApplicationEnvironmentID, ReleaseBundleID: req.ReleaseBundleID, ExecutionTaskID: evidence.tasks[0].ID,
				ReportArtifactID: evidence.artifacts[0].ID, BundleArtifactDigest: tc.candidate, Status: "passed",
				VerdictScope: tc.scope, InvalidationReason: tc.reason, TotalCases: 10, PassedCases: 10,
				ObservedTargetProof: domaintest.ObservedTargetProof{SelectedBundleDigest: tc.candidate, ObservedDigest: tc.observed, ProofComplete: tc.complete},
			}}}
			service, err := New(evidence, &auditFake{})
			if err != nil {
				t.Fatal(err)
			}
			service.SetTestRunReader(reader)
			got, err := service.Evaluate(t.Context(), domainidentity.Principal{}, req)
			expected := DecisionBlocked
			if tc.allowed {
				expected = DecisionAllowed
			}
			if err != nil || got.Allowed != tc.allowed || got.Status != expected {
				t.Fatalf("decision = %+v, error = %v", got, err)
			}
			if tc.reason != "" && !strings.Contains(strings.Join(got.Reasons, " "), `testPlanId "integration" has diagnostic_only run run-test-a (observed_version_mismatch)`) {
				t.Fatalf("missing explanation: %v", got.Reasons)
			}
			if reader.filter.ApplicationID != req.ApplicationID || reader.filter.ReleaseBundleID != req.ReleaseBundleID {
				t.Fatalf("wrong evidence scope: %+v", reader.filter)
			}
		})
	}
}

func TestEvaluateCountsPassingTestRunWithoutLegacyTasks(t *testing.T) {
	evidence := governanceEvidence()
	evidence.tasks, evidence.artifacts = nil, nil
	digest := evidence.bundle.ArtifactDigest
	service, err := New(evidence, &auditFake{})
	if err != nil {
		t.Fatal(err)
	}
	service.SetTestRunReader(&testRunEvidenceFake{runs: []domaintest.TestRun{{
		ID: "run-with-proof", TestPlanID: "integration", Status: "passed", VerdictScope: "promotion_eligible", BundleArtifactDigest: digest,
		ApplicationID: evidence.bundle.ApplicationID, ApplicationEnvironmentID: evidence.bundle.ApplicationEnvironmentID,
		ReleaseBundleID: evidence.bundle.ID, TotalCases: 1, PassedCases: 1,
		ObservedTargetProof: domaintest.ObservedTargetProof{ObservedDigest: digest, ProofComplete: true},
	}}})
	got, err := service.Evaluate(t.Context(), domainidentity.Principal{}, governanceRequest())
	if err != nil || !got.Allowed || len(got.Evidence.ValidationRunIDs) != 1 || got.Evidence.ValidationRunIDs[0] != "run-with-proof" {
		t.Fatalf("decision = %+v, error = %v", got, err)
	}
}

func TestEvaluateTestRunScopeAndLatestPromotionProof(t *testing.T) {
	for _, tc := range []struct {
		name, env, sourceApp, sourceDigest, latestStatus, latestScope, submitter, reason string
		allowedEnvs                                                                      []string
		useSource, allowed, zeroCases                                                    bool
	}{
		{name: "same candidate and environment", env: "binding-1", allowed: true},
		{name: "empty environment", reason: "missing passing evidence"},
		{name: "dev not allowed in production", env: "dev", reason: "missing passing evidence"},
		{name: "explicit source environment on candidate", env: "TestA", allowedEnvs: []string{"TestA"}, allowed: true},
		{name: "S3 verified source bundle", env: "TestA", allowedEnvs: []string{"TestA"}, useSource: true, allowed: true},
		{name: "wrong application lineage", env: "TestA", allowedEnvs: []string{"TestA"}, useSource: true, sourceApp: "app-2", reason: "missing passing evidence"},
		{name: "different source digest", env: "TestA", allowedEnvs: []string{"TestA"}, useSource: true, sourceDigest: "v1", reason: "missing passing evidence"},
		{name: "source bundle is insufficient without environment allowance", env: "dev", useSource: true, reason: "missing passing evidence"},
		{name: "source bundle cannot satisfy the destination environment", env: "binding-1", useSource: true, allowedEnvs: []string{"TestA"}, reason: "missing passing evidence"},
		{name: "latest failed supersedes older pass", env: "binding-1", latestStatus: "failed", reason: "with status failed"},
		{name: "latest diagnostic on candidate supersedes pass on source", env: "TestA", allowedEnvs: []string{"TestA"}, useSource: true, latestStatus: "passed", latestScope: "diagnostic_only", reason: "has diagnostic_only run"},
		{name: "manual submitter approved the delivery", env: "binding-1", submitter: "APPROVER", reason: "submitted by the delivery approver"},
		{name: "manual submitter distinct from approver", env: "binding-1", submitter: "tester", allowed: true},
		{name: "zero passing cases", env: "binding-1", zeroCases: true, reason: "without passing test cases"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := governanceRequest()
			req.RequiredTestPlanIDs, req.AllowedTestSourceEnvIDs, req.ApproverID = []string{"integration"}, tc.allowedEnvs, "approver"
			evidence := governanceEvidence()
			evidence.tasks, evidence.artifacts = nil, nil
			run := domaintest.TestRun{
				ID: "earlier", TestPlanID: "integration", ApplicationID: req.ApplicationID, ApplicationEnvironmentID: tc.env,
				ReleaseBundleID: req.ReleaseBundleID, Status: domaintest.RunStatusPassed, VerdictScope: domaintest.VerdictScopePromotionEligible,
				BundleArtifactDigest: evidence.bundle.ArtifactDigest, TotalCases: 1, PassedCases: 1, SubmittedBy: tc.submitter,
				ObservedTargetProof: domaintest.ObservedTargetProof{ObservedDigest: evidence.bundle.ArtifactDigest, ProofComplete: true},
				CreatedAt:           time.Unix(100, 0),
			}
			if tc.useSource {
				run.ReleaseBundleID = "source"
				evidence.bundle.Metadata = map[string]any{"sourceReleaseBundleId": "source"}
				evidence.sources = map[string]domaindelivery.ReleaseBundle{"source": {
					ID: "source", ApplicationID: firstNonEmpty(tc.sourceApp, req.ApplicationID),
					ArtifactDigest: firstNonEmpty(tc.sourceDigest, evidence.bundle.ArtifactDigest),
				}}
			}
			if tc.zeroCases {
				run.PassedCases = 0
			}
			reader := &testRunEvidenceFake{runs: []domaintest.TestRun{run}}
			if tc.latestStatus != "" {
				run.ID, run.Status = "latest", tc.latestStatus
				run.CreatedAt = run.CreatedAt.Add(time.Minute)
				run.ReleaseBundleID = req.ReleaseBundleID
				run.VerdictScope = firstNonEmpty(tc.latestScope, run.VerdictScope)
				reader.runs = append(reader.runs, run)
			}
			service, _ := New(evidence, &auditFake{})
			service.SetTestRunReader(reader)
			decision, err := service.EvaluateReadOnly(t.Context(), req)
			if err != nil || decision.Allowed != tc.allowed || !strings.Contains(strings.Join(decision.Reasons, " "), tc.reason) {
				t.Fatalf("decision = %+v, error = %v", decision, err)
			}
		})
	}
}
