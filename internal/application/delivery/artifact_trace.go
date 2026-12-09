package delivery

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domaintest "github.com/opensoha/soha/internal/domain/deliverytest"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const artifactTraceLimit = 100

type artifactTraceRepository interface {
	ListReleaseBundlesByFileDigest(ctx context.Context, sha256Digest string, applicationID string, limit int) ([]domaindelivery.ReleaseBundle, error)
	ListDeliveryPlansByBundle(ctx context.Context, bundleID string) ([]domaindelivery.DeliveryPlan, error)
}

type channelPublicationTraceRepository interface {
	ListChannelPublicationsByFileDigest(context.Context, string, string, int) ([]domaindelivery.ChannelPublication, error)
}

type traceArtifacts struct {
	byID     map[string]domaindelivery.ExecutionArtifact
	byBundle map[string][]domaindelivery.ExecutionArtifact
}

func (s *Service) TraceArtifactByDigest(ctx context.Context, principal domainidentity.Principal, rawSHA256, applicationID string) (domaindelivery.ArtifactTraceResponse, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryReleaseBundlesView); err != nil {
		return domaindelivery.ArtifactTraceResponse{}, err
	}
	applicationID = strings.TrimSpace(applicationID)
	if applicationID != "" {
		if err := s.authorizeRuntimeScope(ctx, principal, applicationID, ""); err != nil {
			return domaindelivery.ArtifactTraceResponse{}, err
		}
	}
	digest, err := domaindelivery.NormalizeSHA256Digest(rawSHA256)
	if err != nil {
		return domaindelivery.ArtifactTraceResponse{}, err
	}
	repo, ok := s.repository.(artifactTraceRepository)
	if !ok {
		return domaindelivery.ArtifactTraceResponse{}, fmt.Errorf("%w: artifact trace is unavailable", apperrors.ErrServiceUnavailable)
	}
	artifacts, err := s.loadTraceArtifacts(ctx, principal, digest, applicationID)
	if err != nil {
		return domaindelivery.ArtifactTraceResponse{}, err
	}
	publications, err := s.loadTraceChannelPublications(ctx, principal, digest, applicationID)
	if err != nil {
		return domaindelivery.ArtifactTraceResponse{}, err
	}
	bundles, err := s.loadTraceBundles(ctx, repo, artifacts, publications, digest, applicationID)
	if err != nil {
		return domaindelivery.ArtifactTraceResponse{}, err
	}
	response := domaindelivery.ArtifactTraceResponse{SHA256: digest, Matches: []domaindelivery.ArtifactTraceMatch{}}
	for _, bundle := range bundles {
		visible, err := s.traceScopeVisible(ctx, principal, applicationID, bundle.ApplicationID, bundle.ApplicationEnvironmentID)
		if err != nil {
			return domaindelivery.ArtifactTraceResponse{}, err
		}
		if !visible {
			continue
		}
		matches, err := s.traceBundle(ctx, principal, repo, bundle, artifacts, publications[bundle.ID], digest)
		if err != nil {
			return domaindelivery.ArtifactTraceResponse{}, err
		}
		response.Matches = append(response.Matches, matches...)
	}
	return response, nil
}

func (s *Service) traceScopeVisible(ctx context.Context, principal domainidentity.Principal, applicationFilter, applicationID, environmentID string) (bool, error) {
	if strings.TrimSpace(applicationID) == "" || (applicationFilter != "" && applicationID != applicationFilter) {
		return false, nil
	}
	err := s.authorizeRuntimeScope(ctx, principal, applicationID, environmentID)
	if isHiddenRuntimeScopeError(err) {
		return false, nil
	}
	return err == nil, err
}

func (s *Service) loadTraceArtifacts(ctx context.Context, principal domainidentity.Principal, digest, applicationID string) (traceArtifacts, error) {
	rows, err := s.repository.ListArtifacts(ctx, domaindelivery.ArtifactFilter{Digest: digest, ApplicationID: applicationID, Limit: artifactTraceLimit})
	if err != nil {
		return traceArtifacts{}, err
	}
	index := traceArtifacts{
		byID:     make(map[string]domaindelivery.ExecutionArtifact, len(rows)),
		byBundle: make(map[string][]domaindelivery.ExecutionArtifact),
	}
	for _, artifact := range rows {
		if !traceDigestMatches(artifact.Digest, digest) {
			continue
		}
		visible, err := s.traceScopeVisible(ctx, principal, applicationID, artifact.ApplicationID, artifact.ApplicationEnvironmentID)
		if err != nil {
			return traceArtifacts{}, err
		}
		if visible {
			index.byID[artifact.ID] = artifact
			index.byBundle[artifact.ReleaseBundleID] = append(index.byBundle[artifact.ReleaseBundleID], artifact)
		}
	}
	return index, nil
}

func (s *Service) loadTraceChannelPublications(ctx context.Context, principal domainidentity.Principal, digest, applicationID string) (map[string][]domaindelivery.ChannelPublication, error) {
	repo, ok := s.repository.(channelPublicationTraceRepository)
	if !ok {
		return nil, nil
	}
	rows, err := repo.ListChannelPublicationsByFileDigest(ctx, digest, applicationID, artifactTraceLimit)
	if err != nil {
		return nil, err
	}
	byBundle := make(map[string][]domaindelivery.ChannelPublication)
	for _, pub := range rows {
		if pub.ReleaseBundleID == "" || !channelPublicationDigestMatches(pub, digest) {
			continue
		}
		visible, err := s.traceScopeVisible(ctx, principal, applicationID, pub.ApplicationID, pub.ApplicationEnvironmentID)
		if err != nil {
			return nil, err
		}
		if visible {
			pub.AckTokenHash, pub.AckSecretRef = "", ""
			byBundle[pub.ReleaseBundleID] = append(byBundle[pub.ReleaseBundleID], pub)
		}
	}
	return byBundle, nil
}

func channelPublicationDigestMatches(pub domaindelivery.ChannelPublication, digest string) bool {
	if traceDigestMatches(pub.ManifestDigest, digest) {
		return true
	}
	for _, file := range pub.SelectedFileDigests {
		if traceDigestMatches(file.SHA256, digest) {
			return true
		}
	}
	return false
}

func (s *Service) loadTraceBundles(ctx context.Context, repo artifactTraceRepository, artifacts traceArtifacts, publications map[string][]domaindelivery.ChannelPublication, digest, applicationID string) ([]domaindelivery.ReleaseBundle, error) {
	bundles, err := repo.ListReleaseBundlesByFileDigest(ctx, digest, applicationID, artifactTraceLimit)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(bundles))
	for _, bundle := range bundles {
		seen[bundle.ID] = true
	}
	candidateIDs := make(map[string]bool, len(artifacts.byBundle)+len(publications))
	for id := range artifacts.byBundle {
		candidateIDs[id] = true
	}
	for id := range publications {
		candidateIDs[id] = true
	}
	for id := range candidateIDs {
		if id == "" || seen[id] {
			continue
		}
		bundle, err := s.repository.GetReleaseBundle(ctx, id)
		if errors.Is(err, apperrors.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		bundles = append(bundles, bundle)
	}
	return bundles, nil
}

func (s *Service) traceBundle(ctx context.Context, principal domainidentity.Principal, repo artifactTraceRepository, bundle domaindelivery.ReleaseBundle, artifacts traceArtifacts, publications []domaindelivery.ChannelPublication, digest string) ([]domaindelivery.ArtifactTraceMatch, error) {
	var scoped []domaindelivery.ChannelPublication
	for _, pub := range publications {
		if pub.ApplicationID == bundle.ApplicationID {
			scoped = append(scoped, pub)
		}
	}
	matches := bundleDigestMatches(bundle, artifacts, digest)
	if len(matches) == 0 {
		if len(scoped) == 0 {
			return nil, nil
		}
		bundle.Artifacts = nil
		matches = append(matches, domaindelivery.ArtifactTraceMatch{ReleaseBundle: bundle})
	}
	build, err := s.traceBuild(ctx, principal, bundle)
	if err != nil {
		return nil, err
	}
	testRuns, err := s.traceTestRuns(ctx, principal, bundle)
	if err != nil {
		return nil, err
	}
	approvals, err := s.traceApprovals(ctx, principal, repo, bundle)
	if err != nil {
		return nil, err
	}
	for i := range matches {
		matches[i].Build, matches[i].TestRuns, matches[i].Approvals = build, testRuns, approvals
		matches[i].ChannelPublications = scoped
	}
	return matches, nil
}

func bundleDigestMatches(bundle domaindelivery.ReleaseBundle, artifacts traceArtifacts, digest string) []domaindelivery.ArtifactTraceMatch {
	bundle.Artifacts = nil
	sourceBundleID := bundle.ID
	if bundle.SourceType == "promotion" {
		sourceBundleID = metadataString(bundle.Metadata, "sourceReleaseBundleId")
	}
	var matches []domaindelivery.ArtifactTraceMatch
	matchedArtifacts := make(map[string]bool)
	for _, file := range bundle.PackageFiles {
		if !traceDigestMatches(file.SHA256, digest) {
			continue
		}
		match := domaindelivery.ArtifactTraceMatch{ReleaseBundle: bundle, PackageFile: &file}
		if artifact, ok := artifacts.byID[file.ArtifactID]; ok && artifact.ApplicationID == bundle.ApplicationID &&
			(artifact.ReleaseBundleID == bundle.ID || artifact.ReleaseBundleID == sourceBundleID) {
			match.Artifact = &artifact
			matchedArtifacts[artifact.ID] = true
		}
		matches = append(matches, match)
	}
	for _, artifact := range artifacts.byBundle[bundle.ID] {
		if artifact.ApplicationID == bundle.ApplicationID && !matchedArtifacts[artifact.ID] {
			matches = append(matches, domaindelivery.ArtifactTraceMatch{ReleaseBundle: bundle, Artifact: &artifact})
		}
	}
	if len(matches) == 0 && (traceDigestMatches(bundle.EffectiveManifestDigest(), digest) || traceDigestMatches(bundle.ArtifactDigest, digest)) {
		matches = append(matches, domaindelivery.ArtifactTraceMatch{ReleaseBundle: bundle})
	}
	return matches
}

func traceDigestMatches(raw, normalized string) bool {
	digest, err := domaindelivery.NormalizeSHA256Digest(raw)
	return err == nil && digest == normalized
}

func (s *Service) traceBuild(ctx context.Context, principal domainidentity.Principal, bundle domaindelivery.ReleaseBundle) (*domaindelivery.ArtifactTraceBuildSummary, error) {
	task, err := s.bundleBuildTask(ctx, principal, bundle)
	if isHiddenRuntimeScopeError(err) || errors.Is(err, apperrors.ErrInvalidArgument) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	visible, err := s.traceScopeVisible(ctx, principal, bundle.ApplicationID, task.ApplicationID, task.ApplicationEnvironmentID)
	if err != nil || !visible {
		return nil, err
	}
	return &domaindelivery.ArtifactTraceBuildSummary{
		ExecutionTaskID: task.ID, Status: task.Status, FinishedAt: task.FinishedAt,
		BuildID:        firstNonEmpty(metadataString(task.Result, "buildRecordId"), metadataString(task.Payload, "buildRecordId")),
		ResolvedCommit: firstNonEmpty(metadataString(task.Result, "resolvedCommit"), metadataString(task.Payload, "resolvedCommit")),
		RefName:        firstNonEmpty(metadataString(task.Result, "refName"), metadataString(task.Payload, "refName")),
	}, nil
}

func (s *Service) traceTestRuns(ctx context.Context, principal domainidentity.Principal, bundle domaindelivery.ReleaseBundle) ([]any, error) {
	if s.testRunTraceReader == nil {
		return nil, nil
	}
	runs, err := s.testRunTraceReader.ListTestRuns(ctx, domaintest.TestRunFilter{
		ApplicationID: bundle.ApplicationID, ApplicationEnvironmentID: bundle.ApplicationEnvironmentID,
		ReleaseBundleID: bundle.ID, Limit: artifactTraceLimit,
	})
	if err != nil {
		return nil, err
	}
	var visibleRuns []any
	for _, run := range runs {
		if run.ReleaseBundleID != bundle.ID {
			continue
		}
		visible, err := s.traceScopeVisible(ctx, principal, bundle.ApplicationID, run.ApplicationID, run.ApplicationEnvironmentID)
		if err != nil {
			return nil, err
		}
		if visible {
			visibleRuns = append(visibleRuns, run)
		}
	}
	return visibleRuns, nil
}

func (s *Service) traceApprovals(ctx context.Context, principal domainidentity.Principal, repo artifactTraceRepository, bundle domaindelivery.ReleaseBundle) ([]domaindelivery.ArtifactTraceApprovalSummary, error) {
	plans, err := repo.ListDeliveryPlansByBundle(ctx, bundle.ID)
	if err != nil {
		return nil, err
	}
	var approvals []domaindelivery.ArtifactTraceApprovalSummary
	for _, plan := range plans {
		if plan.ReleaseBundleID != bundle.ID || (!plan.RequiresApproval && latestDeliveryPlanApproval(plan) == nil) {
			continue
		}
		visible, err := s.traceScopeVisible(ctx, principal, bundle.ApplicationID, plan.ApplicationID, plan.ApplicationEnvironmentID)
		if err != nil {
			return nil, err
		}
		if visible {
			approvals = append(approvals, traceApprovalSummary(plan))
		}
	}
	return approvals, nil
}

func traceApprovalSummary(plan domaindelivery.DeliveryPlan) domaindelivery.ArtifactTraceApprovalSummary {
	summary := domaindelivery.ArtifactTraceApprovalSummary{
		PlanID: plan.ID, ApplicationEnvironmentID: plan.ApplicationEnvironmentID,
		Status: approvalStatus(plan), ApproverID: deliveryPlanApproverID(plan),
	}
	if summary.Status == "approved" {
		approvedAt, err := time.Parse(time.RFC3339, metadataString(latestDeliveryPlanApproval(plan), "at"))
		if err == nil {
			summary.ApprovedAt = &approvedAt
		}
	}
	return summary
}
