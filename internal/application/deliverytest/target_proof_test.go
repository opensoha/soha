package deliverytest

import (
	"testing"

	domaintest "github.com/opensoha/soha/internal/domain/deliverytest"
)

func TestEvaluateObservedTargetProof(t *testing.T) {
	v1 := domaintest.TargetProofSnapshot{TargetID: "TestA", ObservedDigests: []string{"v1"}, HelmRevision: 4}
	v2 := domaintest.TargetProofSnapshot{TargetID: "TestA", ObservedDigests: []string{"v2"}, HelmRevision: 4}
	redeployed, referenced, mixed, missing := v2, v2, v2, v2
	redeployed.HelmRevision++
	referenced.SlotBindingMode, referenced.SourceEnvironmentID, referenced.ReferenceRevision = "reference", "TestB", 2
	mixed.ObservedDigests = []string{"v2", "v1", "v2", ""}
	missing.ObservedDigests = nil
	for _, tc := range []struct {
		name               string
		pre, post          domaintest.TargetProofSnapshot
		scope, reason      string
		digest             string
		redeploy, ref, mix bool
	}{
		{"all green against v1 with v2 selected", v1, v1, "diagnostic_only", "observed_version_mismatch", "v1", false, false, false},
		{"redeployed", v2, redeployed, "diagnostic_only", "target_redeployed_during_run", "v2", true, false, false},
		{"digest changed", v2, v1, "diagnostic_only", "standalone_without_target_proof", "", true, false, false},
		{"cross environment reference switched", v2, referenced, "diagnostic_only", "reference_switched_during_run", "v2", true, true, false},
		{"canary mixed traffic", mixed, mixed, "diagnostic_only", "standalone_without_target_proof", "", false, false, true},
		{"missing snapshot digest", missing, v2, "diagnostic_only", "standalone_without_target_proof", "", true, false, false},
		{"stable v2", v2, v2, "promotion_eligible", "", "v2", false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, scope, reason, proof := EvaluateObservedTargetProof("v2", []domaintest.TargetProofSnapshot{tc.pre}, []domaintest.TargetProofSnapshot{tc.post}, true, domaintest.PassThreshold{}, 10, 10, 0)
			if status != "passed" || scope != tc.scope || reason != tc.reason {
				t.Fatalf("status, scope, reason = %q, %q, %q", status, scope, reason)
			}
			if proof.SelectedBundleDigest != "v2" || proof.ObservedDigest != tc.digest || len(proof.PreRun) != 1 || len(proof.PostRun) != 1 ||
				proof.ProofComplete != (scope == "promotion_eligible") || proof.CanaryMixedTraffic != tc.mix ||
				proof.ReferenceSwitched != tc.ref || proof.RedeployDetected != tc.redeploy {
				t.Fatalf("proof = %+v", proof)
			}
		})
	}
}

func TestEvaluateObservedTargetProofUsesSetsAndPreservesFailedRunProof(t *testing.T) {
	pre := []domaintest.TargetProofSnapshot{
		{TargetID: "TestA", ObservedDigests: []string{"v2", "", "v2"}},
		{TargetID: "TestB", ObservedDigests: []string{"v2"}},
	}
	post := []domaintest.TargetProofSnapshot{pre[1], {TargetID: "TestA", ObservedDigests: []string{"v2"}}}
	zero := 0
	for _, tc := range []struct {
		name, status, scope, reason string
		rawPassed                   bool
		threshold                   domaintest.PassThreshold
	}{
		{"same sets", "passed", "promotion_eligible", "", true, domaintest.PassThreshold{MinPassRate: 80}},
		{"failed tests", "failed", "diagnostic_only", "", false, domaintest.PassThreshold{MinPassRate: 90}},
		{"too many failures", "failed", "diagnostic_only", "threshold_not_met", true, domaintest.PassThreshold{MaxFailedCases: &zero}},
		{"pass rate too low", "failed", "diagnostic_only", "threshold_not_met", true, domaintest.PassThreshold{MinPassRate: 80.01}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, scope, reason, proof := EvaluateObservedTargetProof(" v2 ", pre, post, tc.rawPassed, tc.threshold, 10, 8, 2)
			if status != tc.status || scope != tc.scope || reason != tc.reason || proof.ObservedDigest != "v2" ||
				proof.RedeployDetected || proof.ProofComplete != (tc.scope == "promotion_eligible") {
				t.Fatalf("status = %q, scope = %q, reason = %q, proof = %+v", status, scope, reason, proof)
			}
		})
	}
}

func TestEvaluateObservedTargetProofDetectsTargetSetChange(t *testing.T) {
	a := domaintest.TargetProofSnapshot{TargetID: "a", ObservedDigests: []string{"v2"}}
	b := domaintest.TargetProofSnapshot{TargetID: "b", ObservedDigests: []string{"v2"}}
	pre := []domaintest.TargetProofSnapshot{a, a}
	for _, tc := range []struct {
		name          string
		post          []domaintest.TargetProofSnapshot
		scope, reason string
	}{
		{"duplicate identical snapshot", []domaintest.TargetProofSnapshot{a}, "promotion_eligible", ""},
		{"new target", []domaintest.TargetProofSnapshot{a, b}, "diagnostic_only", "target_redeployed_during_run"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, scope, reason, proof := EvaluateObservedTargetProof("v2", pre, tc.post, true, domaintest.PassThreshold{}, 1, 1, 0)
			if scope != tc.scope || reason != tc.reason || proof.ObservedDigest != "v2" {
				t.Fatalf("scope = %q, reason = %q, proof = %+v", scope, reason, proof)
			}
		})
	}
}

func TestEvaluateObservedTargetProofByServiceAndContainer(t *testing.T) {
	a := domaintest.TargetProofSnapshot{TargetID: "target", ServiceID: "orders", ResourceUID: "uid", Generation: 2, ObservedGeneration: 2,
		ContainerDigests: map[string][]string{"orders": {"candidate"}, "proxy": {"sidecar"}}, ObservedDigests: []string{"candidate"}}
	b := domaintest.TargetProofSnapshot{TargetID: "target", ServiceID: "payments",
		ContainerDigests: map[string][]string{"orders": {"another-service"}, "proxy": {"sidecar"}}, ObservedDigests: []string{"another-service"}}
	for _, tc := range []struct {
		name, selected, scope, reason, observed string
		change                                  func(*domaintest.TargetProofSnapshot)
		window                                  bool
	}{
		{"stable different services and sidecars", "candidate", "promotion_eligible", "", "candidate", nil, false},
		{"mismatch records observed primary", "other", "diagnostic_only", "observed_version_mismatch", "candidate", nil, false},
		{"sidecar digest cannot attest to the candidate", "sidecar", "diagnostic_only", "observed_version_mismatch", "candidate", nil, false},
		{"mixed versions of one container", "candidate", "diagnostic_only", "canary_mixed_traffic", "", func(p *domaintest.TargetProofSnapshot) { p.ContainerDigests["orders"] = []string{"candidate", "other"} }, false},
		{"missing container observation", "candidate", "diagnostic_only", "standalone_without_target_proof", "", func(p *domaintest.TargetProofSnapshot) { p.ContainerDigests["proxy"] = nil }, false},
		{"UID changed", "candidate", "diagnostic_only", "target_redeployed_during_run", "candidate", func(p *domaintest.TargetProofSnapshot) { p.ResourceUID = "new" }, false},
		{"generation not converged", "candidate", "diagnostic_only", "target_redeployed_during_run", "candidate", func(p *domaintest.TargetProofSnapshot) { p.Generation++ }, false},
		{"new observed generation", "candidate", "diagnostic_only", "target_redeployed_during_run", "candidate", func(p *domaintest.TargetProofSnapshot) { p.Generation++; p.ObservedGeneration++ }, false},
		{"reference identity changed", "candidate", "diagnostic_only", "reference_switched_during_run", "candidate", func(p *domaintest.TargetProofSnapshot) { p.ReferenceID = "new" }, false},
		{"platform event despite equal snapshots", "candidate", "diagnostic_only", "target_redeployed_during_run", "candidate", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			post := a
			post.ContainerDigests = map[string][]string{"orders": {"candidate"}, "proxy": {"sidecar"}}
			if tc.change != nil {
				tc.change(&post)
			}
			_, scope, reason, proof := EvaluateObservedTargetProofWithOptions(tc.selected, []domaintest.TargetProofSnapshot{a, b}, []domaintest.TargetProofSnapshot{post, b}, true, domaintest.PassThreshold{}, 1, 1, 0, tc.window)
			if scope != tc.scope || reason != tc.reason || proof.ObservedDigest != tc.observed {
				t.Fatalf("scope = %q, reason = %q, proof = %+v", scope, reason, proof)
			}
		})
	}
}

func TestEvaluateObservedTargetProofRequiresExecutedCases(t *testing.T) {
	target := []domaintest.TargetProofSnapshot{{ObservedDigests: []string{"candidate"}}}
	one := 1
	for _, tc := range []struct {
		name, scope, reason   string
		total, passed, failed int
		threshold             domaintest.PassThreshold
	}{
		{"empty", "diagnostic_only", "no_executed_cases", 0, 0, 0, domaintest.PassThreshold{}},
		{"skipped only", "diagnostic_only", "no_executed_cases", 5, 0, 0, domaintest.PassThreshold{}},
		{"default rejects failures", "diagnostic_only", "threshold_not_met", 10, 4, 1, domaintest.PassThreshold{}},
		{"executed cases only", "promotion_eligible", "", 10, 4, 1, domaintest.PassThreshold{MinPassRate: 80, MaxFailedCases: &one}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, scope, reason, _ := EvaluateObservedTargetProof("candidate", target, target, true, tc.threshold, tc.total, tc.passed, tc.failed)
			if scope != tc.scope || reason != tc.reason {
				t.Fatalf("scope = %q, reason = %q", scope, reason)
			}
		})
	}
}
