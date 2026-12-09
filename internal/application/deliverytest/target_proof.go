package deliverytest

import (
	"maps"
	"slices"
	"strings"

	domaintest "github.com/opensoha/soha/internal/domain/deliverytest"
)

func EvaluateObservedTargetProof(selectedBundleDigest string, preRun, postRun []domaintest.TargetProofSnapshot, rawPassed bool, threshold domaintest.PassThreshold, total, passed, failed int) (status, verdictScope, invalidationReason string, proof domaintest.ObservedTargetProof) {
	return EvaluateObservedTargetProofWithOptions(selectedBundleDigest, preRun, postRun, rawPassed, threshold, total, passed, failed, false)
}

func EvaluateObservedTargetProofWithOptions(selectedBundleDigest string, preRun, postRun []domaintest.TargetProofSnapshot, rawPassed bool, threshold domaintest.PassThreshold, total, passed, failed int, redeployInWindow bool) (status, verdictScope, invalidationReason string, proof domaintest.ObservedTargetProof) {
	proof, complete, matched := observeTargetProof(selectedBundleDigest, preRun, postRun, redeployInWindow)
	if total <= 0 || passed+failed <= 0 {
		return domaintest.RunStatusFailed, domaintest.VerdictScopeDiagnosticOnly, domaintest.InvalidationNoExecutedCases, proof
	}
	if !rawPassed {
		return domaintest.RunStatusFailed, domaintest.VerdictScopeDiagnosticOnly, "", proof
	}
	if !thresholdMet(threshold, passed, failed) {
		return domaintest.RunStatusFailed, domaintest.VerdictScopeDiagnosticOnly, domaintest.InvalidationThresholdNotMet, proof
	}

	switch {
	case proof.ObservedDigest == "" && legacyTargetSnapshots(preRun, postRun):
		invalidationReason = domaintest.InvalidationStandaloneNoTargetProof
	case proof.ReferenceSwitched:
		invalidationReason = domaintest.InvalidationReferenceSwitched
	case proof.CanaryMixedTraffic:
		invalidationReason = domaintest.InvalidationCanaryMixedTraffic
	case !complete || strings.TrimSpace(selectedBundleDigest) == "":
		invalidationReason = domaintest.InvalidationStandaloneNoTargetProof
	case proof.RedeployDetected:
		invalidationReason = domaintest.InvalidationTargetRedeployedDuringRun
	case !matched:
		invalidationReason = domaintest.InvalidationObservedVersionMismatch
	default:
		proof.ProofComplete = true
		return domaintest.RunStatusPassed, domaintest.VerdictScopePromotionEligible, "", proof
	}
	return domaintest.RunStatusPassed, domaintest.VerdictScopeDiagnosticOnly, invalidationReason, proof
}

func thresholdMet(threshold domaintest.PassThreshold, passed, failed int) bool {
	if threshold.MaxFailedCases == nil && threshold.MinPassRate == 0 {
		return failed == 0
	}
	return (threshold.MaxFailedCases == nil || failed <= *threshold.MaxFailedCases) &&
		float64(passed)*100/float64(passed+failed) >= threshold.MinPassRate
}

type proofTarget struct {
	serviceID, id, kind, workloadKind, workloadName string
}

type proofObservation struct {
	snapshot   domaintest.TargetProofSnapshot
	containers map[string]map[string]struct{}
}

func observeTargetProof(selectedDigest string, preRun, postRun []domaintest.TargetProofSnapshot, redeployInWindow bool) (domaintest.ObservedTargetProof, bool, bool) {
	proof := domaintest.ObservedTargetProof{SelectedBundleDigest: selectedDigest, PreRun: preRun, PostRun: postRun}
	pre, preComplete := indexTargetProof(preRun, &proof)
	post, postComplete := indexTargetProof(postRun, &proof)
	proof.RedeployDetected = proof.RedeployDetected || redeployInWindow || len(pre) != len(post)
	selected := strings.TrimSpace(selectedDigest)
	stable, matched := stableTargetDigests(&proof, pre, post, selected)
	complete := preComplete && postComplete
	if complete && !proof.CanaryMixedTraffic {
		proof.ObservedDigest = observedPrimaryDigest(pre, post, preRun, postRun, stable)
		if matched && !legacyTargetSnapshots(preRun, postRun) {
			proof.ObservedDigest = selected
		}
	}
	return proof, complete, matched
}

func stableTargetDigests(proof *domaintest.ObservedTargetProof, pre, post map[proofTarget]proofObservation, selected string) (map[string]struct{}, bool) {
	stable := make(map[string]struct{})
	matched := false
	for target, before := range pre {
		after, ok := post[target]
		if !ok {
			proof.RedeployDetected = true
			continue
		}
		recordTargetDrift(proof, before, after)
		for name, digests := range before.containers {
			if len(digests) != 1 || !maps.Equal(digests, after.containers[name]) {
				continue
			}
			for digest := range digests {
				stable[digest] = struct{}{}
			}
			_, match := digests[selected]
			matched = matched || match && businessDigestObserved(before.snapshot, selected) && businessDigestObserved(after.snapshot, selected)
		}
	}
	return stable, matched
}

func observedPrimaryDigest(pre, post map[proofTarget]proofObservation, preRun, postRun []domaintest.TargetProofSnapshot, stable map[string]struct{}) string {
	if legacyTargetSnapshots(preRun, postRun) {
		if len(stable) == 1 {
			for digest := range stable {
				if legacyDigestsMatch(pre, post, digest) {
					return digest
				}
			}
		}
		return ""
	}
	for _, snapshot := range postRun {
		if len(snapshot.ContainerDigests) > 0 {
			if first := firstObservedDigest(snapshot); first != "" {
				return first
			}
		}
	}
	return ""
}

func businessDigestObserved(snapshot domaintest.TargetProofSnapshot, digest string) bool {
	if len(snapshot.ObservedDigests) == 0 {
		return true
	}
	return slices.ContainsFunc(snapshot.ObservedDigests, func(observed string) bool {
		return strings.TrimSpace(observed) == digest
	})
}

func legacyTargetSnapshots(groups ...[]domaintest.TargetProofSnapshot) bool {
	for _, group := range groups {
		for _, snapshot := range group {
			if len(snapshot.ContainerDigests) > 0 {
				return false
			}
		}
	}
	return true
}

func legacyDigestsMatch(pre, post map[proofTarget]proofObservation, digest string) bool {
	for _, group := range []map[proofTarget]proofObservation{pre, post} {
		for _, observation := range group {
			if _, ok := observation.containers[""][digest]; !ok {
				return false
			}
		}
	}
	return true
}

func firstObservedDigest(snapshot domaintest.TargetProofSnapshot) string {
	if len(snapshot.ObservedDigests) > 0 {
		return strings.TrimSpace(snapshot.ObservedDigests[0])
	}
	for _, name := range slices.Sorted(maps.Keys(snapshot.ContainerDigests)) {
		for _, digest := range snapshot.ContainerDigests[name] {
			if digest = strings.TrimSpace(digest); digest != "" {
				return digest
			}
		}
	}
	return ""
}

func indexTargetProof(snapshots []domaintest.TargetProofSnapshot, proof *domaintest.ObservedTargetProof) (map[proofTarget]proofObservation, bool) {
	targets := make(map[proofTarget]proofObservation, len(snapshots))
	complete := len(snapshots) > 0
	for _, snapshot := range snapshots {
		containers := snapshot.ContainerDigests
		if len(containers) == 0 {
			containers = map[string][]string{"": snapshot.ObservedDigests}
		}
		observation := proofObservation{snapshot: snapshot, containers: make(map[string]map[string]struct{}, len(containers))}
		for name, values := range containers {
			digests := make(map[string]struct{}, len(values))
			for _, digest := range values {
				if digest = strings.TrimSpace(digest); digest != "" {
					digests[digest] = struct{}{}
				}
			}
			complete = complete && len(digests) > 0
			proof.CanaryMixedTraffic = proof.CanaryMixedTraffic || len(digests) > 1
			observation.containers[name] = digests
		}
		target := proofTarget{snapshot.ServiceID, snapshot.TargetID, snapshot.TargetKind, snapshot.WorkloadKind, snapshot.WorkloadName}
		if previous, duplicate := targets[target]; duplicate {
			recordTargetDrift(proof, previous, observation)
		}
		targets[target] = observation
	}
	return targets, complete
}

func recordTargetDrift(proof *domaintest.ObservedTargetProof, before, after proofObservation) {
	a, b := before.snapshot, after.snapshot
	referenceChanged := a.ReferenceID != b.ReferenceID || a.ReferenceRevision != b.ReferenceRevision || a.SourceEnvironmentID != b.SourceEnvironmentID
	if referenceChanged || a.SlotBindingMode != b.SlotBindingMode {
		proof.ReferenceSwitched = true
	}
	if referenceChanged || a.ResourceUID != b.ResourceUID || a.HelmRevision != b.HelmRevision ||
		a.Generation != b.Generation || a.ObservedGeneration != b.ObservedGeneration ||
		unconvergedGeneration(a) || unconvergedGeneration(b) ||
		!maps.EqualFunc(before.containers, after.containers, maps.Equal) {
		proof.RedeployDetected = true
	}
}

func unconvergedGeneration(snapshot domaintest.TargetProofSnapshot) bool {
	return snapshot.Generation > 0 && snapshot.ObservedGeneration > 0 && snapshot.Generation != snapshot.ObservedGeneration
}
