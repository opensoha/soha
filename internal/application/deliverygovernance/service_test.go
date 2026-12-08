package deliverygovernance

import (
	"context"
	"errors"
	"strings"
	"testing"

	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
)

type evidenceFake struct {
	bundle    domaindelivery.ReleaseBundle
	tasks     []domaindelivery.ExecutionTask
	artifacts []domaindelivery.ExecutionArtifact
	err       error
}

func (f *evidenceFake) GetReleaseBundle(context.Context, string) (domaindelivery.ReleaseBundle, error) {
	return f.bundle, f.err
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
		tasks:     []domaindelivery.ExecutionTask{{ID: "task-verify", TaskKind: "verify", Status: "completed"}},
		artifacts: []domaindelivery.ExecutionArtifact{{ID: "report-1", Kind: "test_report", Status: "passed"}},
	}
}

func TestEvaluateRequiresTestPlanEvidenceAndSignature(t *testing.T) {
	request := governanceRequest()
	request.RequiredTestPlanIDs = []string{"integration", "smoke"}
	request.RequireSignedBundle = true
	evidence := governanceEvidence()
	evidence.artifacts[0].Metadata = map[string]any{"testPlanId": "integration"}
	evidence.tasks[0].Payload = map[string]any{"testPlanId": "smoke"}
	evidence.tasks[0].ApplicationEnvironmentID = "other-environment"
	service, err := New(evidence, &auditFake{})
	if err != nil {
		t.Fatal(err)
	}
	decision, err := service.Evaluate(t.Context(), domainidentity.Principal{}, request)
	reasons := strings.Join(decision.Reasons, " ")
	if err != nil || decision.Allowed || !strings.Contains(reasons, `testPlanId "smoke"`) || strings.Contains(reasons, `testPlanId "integration"`) || !strings.Contains(reasons, "signature") {
		t.Fatalf("missing evidence decision = %+v, error = %v", decision, err)
	}
	evidence.tasks[0].ApplicationEnvironmentID = "binding-1"
	evidence.artifacts = append(evidence.artifacts, domaindelivery.ExecutionArtifact{ID: "sig", Kind: "bundle_signature", Status: "ready", Ref: "signature-ref"})
	decision, err = service.Evaluate(t.Context(), domainidentity.Principal{}, request)
	if err != nil || !decision.Allowed {
		t.Fatalf("complete evidence decision = %+v, error = %v", decision, err)
	}
	evidence.artifacts[1].Metadata = map[string]any{"bundleArtifactDigest": "sha256:other"}
	decision, err = service.Evaluate(t.Context(), domainidentity.Principal{}, request)
	if err != nil || decision.Allowed || !strings.Contains(strings.Join(decision.Reasons, " "), "signature") {
		t.Fatalf("mismatched signature decision = %+v, error = %v", decision, err)
	}
	evidence.bundle.Metadata = map[string]any{"signatureRef": "verified-signature-ref"}
	evidence.artifacts[0].Metadata["result"] = "failed"
	decision, err = service.Evaluate(t.Context(), domainidentity.Principal{}, request)
	if err != nil || decision.Allowed || !strings.Contains(strings.Join(decision.Reasons, " "), `testPlanId "integration"`) {
		t.Fatalf("failed test plan decision = %+v, error = %v", decision, err)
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
				evidence.tasks = []domaindelivery.ExecutionTask{{ID: "test", TaskKind: "test", Status: "failed"}}
			case "failed-report":
				evidence.artifacts = []domaindelivery.ExecutionArtifact{{ID: "report", Kind: "test_report", Status: "failed"}}
			case "ready-test":
				request.ValidatedPreflightTaskIDs = nil
				evidence.tasks = []domaindelivery.ExecutionTask{{ID: "test", TaskKind: "test", Status: "ready"}}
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

func TestEvaluateRejectsDiagnosticOrMismatchedObservedDigestTestPlanEvidence(t *testing.T) {
	for _, tc := range []struct {
		name        string
		resultMeta  map[string]any
		wantAllowed bool
	}{
		{
			name:        "diagnostic_only test run cannot promote",
			resultMeta:  map[string]any{"verdictScope": "diagnostic_only", "observedArtifactDigest": "sha256:v2"},
			wantAllowed: false,
		},
		{
			name:        "promotionEligible false cannot promote",
			resultMeta:  map[string]any{"promotionEligible": false, "observedArtifactDigest": "sha256:v2"},
			wantAllowed: false,
		},
		{
			name:       "explicit empty observed digest cannot promote",
			resultMeta: map[string]any{"observedArtifactDigest": ""},
		},
		{
			name:       "string promotion eligibility cannot promote",
			resultMeta: map[string]any{"promotionEligible": "true"},
		},
		{
			name:        "selected v2 but live target observed v1 cannot promote",
			resultMeta:  map[string]any{"verdictScope": "promotion_eligible", "observedArtifactDigest": "sha256:v1"},
			wantAllowed: false,
		},
		{
			name:        "matching observed digest and promotion eligible allows promotion",
			resultMeta:  map[string]any{"verdictScope": "promotion_eligible", "observedArtifactDigest": "sha256:v2"},
			wantAllowed: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			evidence := governanceEvidence()
			evidence.bundle.ArtifactDigest = "sha256:v2"
			evidence.tasks = []domaindelivery.ExecutionTask{{
				ID:                       "test-run-1",
				TaskKind:                 "test_plan",
				Status:                   "completed",
				ReleaseBundleID:          evidence.bundle.ID,
				ApplicationID:            evidence.bundle.ApplicationID,
				ApplicationEnvironmentID: evidence.bundle.ApplicationEnvironmentID,
				Payload:                  map[string]any{"testPlanId": "smoke-v2"},
				Result:                   tc.resultMeta,
			}}
			evidence.artifacts = nil
			req := governanceRequest()
			req.RequiredTestPlanIDs = []string{"smoke-v2"}
			service, err := New(evidence, &auditFake{})
			if err != nil {
				t.Fatal(err)
			}
			decision, err := service.Evaluate(t.Context(), domainidentity.Principal{}, req)
			if err != nil {
				t.Fatalf("Evaluate error: %v", err)
			}
			if decision.Allowed != tc.wantAllowed {
				t.Fatalf("Allowed = %v, want %v (reasons=%v)", decision.Allowed, tc.wantAllowed, decision.Reasons)
			}
			if counted := len(decision.Evidence.ValidationTaskIDs) > 0; counted != tc.wantAllowed {
				t.Fatalf("validation task IDs = %v (allowed=%v)", decision.Evidence.ValidationTaskIDs, tc.wantAllowed)
			}
		})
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
				Payload: tc.payload, Result: tc.result,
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
