package delivery

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainapp "github.com/opensoha/soha/internal/domain/application"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domaintest "github.com/opensoha/soha/internal/domain/deliverytest"
	domainworkflow "github.com/opensoha/soha/internal/domain/workflow"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type artifactB3Repository struct {
	stubRepository
	bundles      map[string]domaindelivery.ReleaseBundle
	build        domaindelivery.ExecutionTask
	artifacts    []domaindelivery.ExecutionArtifact
	tickets      map[string]domaindelivery.ArtifactUploadTicket
	fileBundles  []domaindelivery.ReleaseBundle
	plans        []domaindelivery.DeliveryPlan
	key          domaindelivery.SigningKey
	runner       domaindelivery.RunnerIdentity
	digestFilter domaindelivery.ArtifactFilter
	bundleDigest string
}

func (r *artifactB3Repository) GetReleaseBundle(_ context.Context, id string) (domaindelivery.ReleaseBundle, error) {
	if bundle, ok := r.bundles[id]; ok {
		return bundle, nil
	}
	return domaindelivery.ReleaseBundle{}, apperrors.ErrNotFound
}

func (r *artifactB3Repository) CreateReleaseBundle(_ context.Context, bundle domaindelivery.ReleaseBundle) (domaindelivery.ReleaseBundle, error) {
	r.bundles[bundle.ID] = bundle
	return bundle, nil
}

func (r *artifactB3Repository) UpdateReleaseBundle(ctx context.Context, bundle domaindelivery.ReleaseBundle) (domaindelivery.ReleaseBundle, error) {
	return r.CreateReleaseBundle(ctx, bundle)
}

func (r *artifactB3Repository) ListExecutionTasks(_ context.Context, filter domaindelivery.ExecutionTaskFilter) ([]domaindelivery.ExecutionTask, error) {
	if filter.ReleaseBundleID == r.build.ReleaseBundleID {
		return []domaindelivery.ExecutionTask{r.build}, nil
	}
	return nil, nil
}

func (r *artifactB3Repository) ListArtifacts(_ context.Context, filter domaindelivery.ArtifactFilter) ([]domaindelivery.ExecutionArtifact, error) {
	r.digestFilter = filter
	return r.artifacts, nil
}

func (r *artifactB3Repository) GetExecutionArtifact(_ context.Context, id string) (domaindelivery.ExecutionArtifact, error) {
	for _, artifact := range r.artifacts {
		if artifact.ID == id {
			return artifact, nil
		}
	}
	return domaindelivery.ExecutionArtifact{}, apperrors.ErrNotFound
}

func (r *artifactB3Repository) GetUploadTicket(_ context.Context, id string) (domaindelivery.ArtifactUploadTicket, error) {
	ticket, ok := r.tickets[id]
	if !ok {
		return ticket, apperrors.ErrNotFound
	}
	return ticket, nil
}

func (r *artifactB3Repository) ListReleaseBundlesByFileDigest(_ context.Context, digest, _ string, _ int) ([]domaindelivery.ReleaseBundle, error) {
	r.bundleDigest = digest
	return r.fileBundles, nil
}

func (r *artifactB3Repository) ListDeliveryPlansByBundle(context.Context, string) ([]domaindelivery.DeliveryPlan, error) {
	return r.plans, nil
}

func (r *artifactB3Repository) GetSigningKeyByKeyID(_ context.Context, id string) (domaindelivery.SigningKey, error) {
	if r.key.KeyID == id {
		return r.key, nil
	}
	return domaindelivery.SigningKey{}, apperrors.ErrNotFound
}

func (r *artifactB3Repository) ListSigningKeys(context.Context, string) ([]domaindelivery.SigningKey, error) {
	return []domaindelivery.SigningKey{r.key}, nil
}

func (r *artifactB3Repository) CreateSigningKey(_ context.Context, key domaindelivery.SigningKey) (domaindelivery.SigningKey, error) {
	r.key = key
	return key, nil
}

func (r *artifactB3Repository) DeleteSigningKey(context.Context, string) error {
	r.key = domaindelivery.SigningKey{}
	return nil
}

func (r *artifactB3Repository) ListRunnerIdentities(context.Context) ([]domaindelivery.RunnerIdentity, error) {
	return []domaindelivery.RunnerIdentity{r.runner}, nil
}

func (r *artifactB3Repository) GetRunnerIdentityByAgentID(_ context.Context, id string) (domaindelivery.RunnerIdentity, error) {
	if r.runner.AgentID == id {
		return r.runner, nil
	}
	return domaindelivery.RunnerIdentity{}, apperrors.ErrNotFound
}

func (r *artifactB3Repository) UpsertRunnerIdentity(_ context.Context, identity domaindelivery.RunnerIdentity) (domaindelivery.RunnerIdentity, error) {
	r.runner = identity
	return identity, nil
}

func (r *artifactB3Repository) DeleteRunnerIdentity(context.Context, string) error {
	r.runner = domaindelivery.RunnerIdentity{}
	return nil
}

func artifactB3Fixture(permissions ...string) (*Service, *artifactB3Repository, domaindelivery.ReleaseBundle) {
	bundle := domaindelivery.ReleaseBundle{
		ID: "source", ApplicationID: "app", ApplicationEnvironmentID: "dev", Version: "v1", Status: "ready", SourceType: "repo_dockerfile",
		ArtifactKind: domaindelivery.ArtifactKindAppPackage, ArtifactRef: "app_package://app/v1",
		PackageFiles: []domaindelivery.BundlePackageFile{
			{ArtifactID: "arm", Path: "dist/arm.dmg", SHA256: "sha256:" + strings.Repeat("a", 64), SizeBytes: 10, Platform: "darwin", Arch: "arm64", AppVersion: "v1"},
			{ArtifactID: "x64", Path: "dist/x64.dmg", SHA256: "sha256:" + strings.Repeat("b", 64), SizeBytes: 20, Platform: "darwin", Arch: "amd64", AppVersion: "v1"},
		},
	}
	bundle.ManifestDigest = domaindelivery.ComputeManifestDigest(bundle.PackageFiles)
	bundle.ArtifactDigest = bundle.ManifestDigest
	repo := &artifactB3Repository{
		bundles: map[string]domaindelivery.ReleaseBundle{bundle.ID: bundle},
		build: domaindelivery.ExecutionTask{
			ID: "build-task", ApplicationID: "app", ApplicationEnvironmentID: "dev", ReleaseBundleID: bundle.ID, TaskKind: "build", Status: "completed",
			Payload: map[string]any{"outputKind": bundle.ArtifactKind, "buildSourceId": "build-source", "buildRecordId": "build", "resolvedCommit": "commit", "refName": "main"},
			Result:  map[string]any{"manifestDigest": bundle.ManifestDigest, "packageFiles": bundle.PackageFiles},
		},
	}
	apps := stubApplicationReader{app: domainapp.App{ID: "app"}, getErrByID: map[string]error{"foreign": apperrors.ErrAccessDenied}}
	catalog := stubCatalogReader{
		bindings: []domaincatalog.ApplicationEnvironment{
			{ID: "dev", ApplicationID: "app"}, {ID: "qa", ApplicationID: "app"}, {ID: "prod", ApplicationID: "app"}, {ID: "foreign", ApplicationID: "foreign"},
		},
		getErrByBindingID: map[string]error{"restricted": apperrors.ErrAccessDenied},
	}
	return New(apps, catalog, nil, nil, nil, repo, nil, nil, deliveryActionPermissions(permissions...)), repo, bundle
}

func TestNonOCIBundlePromotionPreservesManifestSignatureAndFlattensProvenance(t *testing.T) {
	s, repo, source := artifactB3Fixture(appaccess.PermDeliveryReleasesTrigger)
	principal := deliveryActionPrincipal()
	source.SignatureStatus, source.SignatureKeyID, source.SignaturePayload = "verified", "release-key", "signature"
	repo.bundles[source.ID] = source
	qa, err := s.PromoteReleaseBundle(t.Context(), principal, source.ID, domaindelivery.ReleaseBundlePromoteInput{TargetApplicationEnvironmentID: "qa"})
	require.NoError(t, err)
	prod, err := s.PromoteReleaseBundle(t.Context(), principal, qa.ID, domaindelivery.ReleaseBundlePromoteInput{TargetApplicationEnvironmentID: "prod", Version: "v1-stable"})
	require.NoError(t, err)
	require.Equal(t, source.ArtifactKind, prod.ArtifactKind)
	require.Equal(t, source.ArtifactRef, prod.ArtifactRef)
	require.Equal(t, source.ArtifactDigest, prod.ArtifactDigest)
	require.Equal(t, source.ManifestDigest, prod.ManifestDigest)
	require.Equal(t, source.PackageFiles, prod.PackageFiles)
	require.Equal(t, source.SignatureStatus, prod.SignatureStatus)
	require.Equal(t, source.SignatureKeyID, prod.SignatureKeyID)
	require.Equal(t, source.SignaturePayload, prod.SignaturePayload)
	require.Equal(t, "v1-stable", prod.Version)
	require.Equal(t, source.ID, prod.Metadata["sourceReleaseBundleId"])
	require.Equal(t, repo.build.ID, prod.Metadata["sourceBuildTaskId"])
}

func TestNonOCIBundlePromotionRejectsInvalidScopeAndManifest(t *testing.T) {
	for _, tc := range []struct {
		name, target string
		want         error
	}{
		{"same environment", "dev", apperrors.ErrInvalidArgument},
		{"foreign app", "foreign", apperrors.ErrAccessDenied},
		{"restricted target", "restricted", apperrors.ErrAccessDenied},
		{"restricted source", "qa", apperrors.ErrAccessDenied},
		{"tampered manifest", "qa", apperrors.ErrInvalidArgument},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, repo, source := artifactB3Fixture(appaccess.PermDeliveryReleasesTrigger)
			switch tc.name {
			case "restricted source":
				source.ApplicationEnvironmentID = "restricted"
			case "tampered manifest":
				source.PackageFiles[0].SizeBytes++
			}
			repo.bundles[source.ID] = source
			_, err := s.PromoteReleaseBundle(t.Context(), deliveryActionPrincipal(), source.ID, domaindelivery.ReleaseBundlePromoteInput{TargetApplicationEnvironmentID: tc.target})
			require.ErrorIs(t, err, tc.want)
			require.Len(t, repo.bundles, 1)
		})
	}
}

func TestNonOCIBatchProjectionUsesVerifiedPackageManifest(t *testing.T) {
	_, repo, _ := artifactB3Fixture()
	require.Equal(t, "completed", projectBatchTask(domainworkflow.NodeRun{}, repo.build).Status)

	repo.build.Result["manifestDigest"] = "sha256:" + strings.Repeat("c", 64)
	require.Equal(t, "failed", projectBatchTask(domainworkflow.NodeRun{}, repo.build).Status)
}

type artifactTraceTestRuns []domaintest.TestRun

func (r artifactTraceTestRuns) ListTestRuns(context.Context, domaintest.TestRunFilter) ([]domaintest.TestRun, error) {
	return r, nil
}

func TestTraceArtifactFiltersScopeAndEnrichesEachBundle(t *testing.T) {
	s, repo, source := artifactB3Fixture(appaccess.PermDeliveryReleaseBundlesView)
	principal := deliveryActionPrincipal()
	digest := source.PackageFiles[0].SHA256
	file := domaindelivery.ExecutionArtifact{ID: "arm", ReleaseBundleID: source.ID, ApplicationID: "app", ApplicationEnvironmentID: "dev", Digest: digest}
	hidden := domaindelivery.ExecutionArtifact{ID: "hidden", ReleaseBundleID: source.ID, ApplicationID: "app", ApplicationEnvironmentID: "restricted", Digest: digest}
	repo.artifacts = []domaindelivery.ExecutionArtifact{file, hidden, {ID: "foreign", ReleaseBundleID: source.ID, ApplicationID: "foreign", Digest: digest}}
	source.Artifacts = []domaindelivery.ExecutionArtifact{hidden}
	promoted := promotedBuildBundle(source, repo.build, "promoted", "prod")
	foreign := domaindelivery.ReleaseBundle{ID: "foreign", ApplicationID: "foreign", ArtifactDigest: digest}
	repo.fileBundles = []domaindelivery.ReleaseBundle{source, foreign, promoted}
	repo.plans = []domaindelivery.DeliveryPlan{
		{ID: "allowed", ReleaseBundleID: promoted.ID, ApplicationID: "app", ApplicationEnvironmentID: "prod", RequiresApproval: true,
			Impact: map[string]any{"approval": []any{map[string]any{"status": "approved", "actorId": "reviewer", "at": "2026-12-09T00:00:00Z"}}}},
		{ID: "hidden", ReleaseBundleID: promoted.ID, ApplicationID: "app", ApplicationEnvironmentID: "restricted", RequiresApproval: true},
	}
	s.SetTestRunTraceReader(artifactTraceTestRuns{
		{ID: "passed", ReleaseBundleID: promoted.ID, ApplicationID: "app", ApplicationEnvironmentID: "prod"},
		{ID: "hidden", ReleaseBundleID: promoted.ID, ApplicationID: "app", ApplicationEnvironmentID: "restricted"},
	})
	response, err := s.TraceArtifactByDigest(t.Context(), principal, strings.ToUpper(strings.TrimPrefix(digest, "sha256:")), "")
	require.NoError(t, err)
	require.Equal(t, digest, response.SHA256)
	require.Equal(t, digest, repo.digestFilter.Digest)
	require.Equal(t, digest, repo.bundleDigest)
	require.Len(t, response.Matches, 2)
	for _, match := range response.Matches {
		require.Equal(t, "app", match.ReleaseBundle.ApplicationID)
		require.Empty(t, match.ReleaseBundle.Artifacts)
		require.Equal(t, &file, match.Artifact)
		require.Equal(t, &source.PackageFiles[0], match.PackageFile)
		require.NotNil(t, match.Build)
		require.Equal(t, "commit", match.Build.ResolvedCommit)
	}
	match := response.Matches[1]
	require.Len(t, match.TestRuns, 1)
	testRun, ok := match.TestRuns[0].(domaintest.TestRun)
	require.True(t, ok)
	require.Equal(t, "passed", testRun.ID)
	require.Len(t, match.Approvals, 1)
	require.Equal(t, "reviewer", match.Approvals[0].ApproverID)
	require.NotNil(t, match.Approvals[0].ApprovedAt)

	_, err = s.TraceArtifactByDigest(t.Context(), principal, digest, "foreign")
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)
}

type artifactObjectFake struct {
	key, integrationID string
	calls              int
}

func (f *artifactObjectFake) Open(_ context.Context, integrationID, key string) (io.ReadCloser, error) {
	f.key, f.integrationID = key, integrationID
	f.calls++
	return io.NopCloser(strings.NewReader("artifact content")), nil
}

func TestDownloadArtifactEnforcesScopeAndStreamsValidatedKey(t *testing.T) {
	s, repo, _ := artifactB3Fixture(appaccess.PermDeliveryReleaseBundlesView)
	principal := deliveryActionPrincipal()
	store := &artifactObjectFake{}
	s.SetArtifactObjectStorage(store)
	repo.artifacts = []domaindelivery.ExecutionArtifact{
		{ID: "private", ExecutionTaskID: "task", ApplicationID: "app", ApplicationEnvironmentID: "restricted"},
		{ID: "visible", ExecutionTaskID: "task", ApplicationID: "app", ApplicationEnvironmentID: "dev", Ref: "objects/forged",
			Metadata: map[string]any{"storageKey": "objects/forged", "storageIntegrationId": "other-storage"}},
	}
	_, _, err := s.DownloadArtifact(t.Context(), principal, "private")
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)
	_, _, err = s.DownloadArtifact(t.Context(), principal, "visible")
	require.ErrorIs(t, err, apperrors.ErrNotFound)
	valid := domaindelivery.ArtifactUploadTicket{
		ID: "visible", ExecutionTaskID: "task", ArtifactID: "visible", Status: domaindelivery.UploadTicketStatusCompleted,
		StorageKey: "objects/download", StorageIntegrationID: "storage",
	}
	for _, mutate := range []func(*domaindelivery.ArtifactUploadTicket){
		func(ticket *domaindelivery.ArtifactUploadTicket) { ticket.StorageKey = "objects/%2e%2e/private" },
		func(ticket *domaindelivery.ArtifactUploadTicket) { ticket.StorageKey = "" },
		func(ticket *domaindelivery.ArtifactUploadTicket) {
			ticket.Status = domaindelivery.UploadTicketStatusIssued
		},
		func(ticket *domaindelivery.ArtifactUploadTicket) { ticket.ArtifactID = "other-artifact" },
		func(ticket *domaindelivery.ArtifactUploadTicket) { ticket.ExecutionTaskID = "other-task" },
	} {
		ticket := valid
		mutate(&ticket)
		repo.tickets = map[string]domaindelivery.ArtifactUploadTicket{"visible": ticket}
		_, _, err = s.DownloadArtifact(t.Context(), principal, "visible")
		require.ErrorIs(t, err, apperrors.ErrInvalidArgument)
	}
	require.Zero(t, store.calls)

	repo.tickets["visible"] = valid
	artifact, body, err := s.DownloadArtifact(t.Context(), principal, "visible")
	require.NoError(t, err)
	data, err := io.ReadAll(body)
	require.NoError(t, err)
	require.NoError(t, body.Close())
	require.Equal(t, "visible", artifact.ID)
	require.Equal(t, "artifact content", string(data))
	require.Equal(t, "objects/download", store.key)
	require.Equal(t, "storage", store.integrationID)
}

func TestAttachBundleSignaturePersistsOnlyVerifiedInScopeEd25519(t *testing.T) {
	s, repo, bundle := artifactB3Fixture(appaccess.PermDeliveryBuildsTrigger)
	principal := deliveryActionPrincipal()
	public, private, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	der, err := x509.MarshalPKIXPublicKey(public)
	require.NoError(t, err)
	repo.key = domaindelivery.SigningKey{KeyID: "key", Enabled: true, ApplicationID: "foreign", PublicKeyPEM: string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))}
	sig := ed25519.Sign(private, domaindelivery.CanonicalBundleSigningPayload(bundle.ApplicationID, bundle.ManifestDigest))
	input := domaindelivery.ReleaseBundleSignatureInput{KeyID: "key", SignatureBase64: base64.StdEncoding.EncodeToString(sig)}
	_, err = s.AttachReleaseBundleSignature(t.Context(), principal, bundle.ID, input)
	require.ErrorIs(t, err, apperrors.ErrInvalidArgument)
	repo.key.ApplicationID = bundle.ApplicationID
	bad := input
	sig[0] ^= 1
	bad.SignatureBase64 = base64.StdEncoding.EncodeToString(sig)
	_, err = s.AttachReleaseBundleSignature(t.Context(), principal, bundle.ID, bad)
	require.ErrorIs(t, err, apperrors.ErrInvalidArgument)
	require.Empty(t, repo.bundles[bundle.ID].SignaturePayload)

	out, err := s.AttachReleaseBundleSignature(t.Context(), principal, bundle.ID, input)
	require.NoError(t, err)
	require.Equal(t, domaindelivery.SignatureStatusVerified, out.SignatureStatus)
	require.Equal(t, input.KeyID, repo.bundles[bundle.ID].SignatureKeyID)
	require.Equal(t, input.SignatureBase64, repo.bundles[bundle.ID].SignaturePayload)
}

func TestSigningKeyCRUDRequiresManagementAndValidPEM(t *testing.T) {
	s, repo, _ := artifactB3Fixture(appaccess.PermDeliveryRegistriesView)
	apps := &taskActionApplication{stubApplicationReader: stubApplicationReader{app: domainapp.App{ID: "app"}}}
	s.applications = apps
	principal := deliveryActionPrincipal()
	input := domaindelivery.SigningKeyInput{KeyID: "key", Name: "release", PublicKeyPEM: "invalid", ApplicationID: "app"}
	_, err := s.CreateSigningKey(t.Context(), principal, input)
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)
	create := appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, "create")
	remove := appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, "delete")
	s.permissions = deliveryActionPermissions(create, remove, appaccess.PermDeliveryReleaseBundlesView)
	_, err = s.CreateSigningKey(t.Context(), principal, input)
	require.ErrorIs(t, err, apperrors.ErrInvalidArgument)
	public, _, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	der, err := x509.MarshalPKIXPublicKey(public)
	require.NoError(t, err)
	input.PublicKeyPEM = string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	apps.err = apperrors.ErrAccessDenied
	_, err = s.CreateSigningKey(t.Context(), principal, input)
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)
	require.Equal(t, "app", apps.application)
	require.Equal(t, create, apps.permission)
	apps.err = nil
	key, err := s.CreateSigningKey(t.Context(), principal, input)
	require.NoError(t, err)
	require.True(t, key.Enabled)
	require.Equal(t, "ed25519", key.Algorithm)
	keys, err := s.ListSigningKeys(t.Context(), principal, "app")
	require.NoError(t, err)
	require.Equal(t, []domaindelivery.SigningKey{key}, keys)
	apps.err = apperrors.ErrAccessDenied
	require.ErrorIs(t, s.DeleteSigningKey(t.Context(), principal, key.KeyID), apperrors.ErrAccessDenied)
	require.Equal(t, remove, apps.permission)
	apps.err = nil
	require.NoError(t, s.DeleteSigningKey(t.Context(), principal, key.KeyID))
	require.Empty(t, repo.key.ID)

	input.ApplicationID = ""
	_, err = s.CreateSigningKey(t.Context(), principal, input)
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)
	repo.key = domaindelivery.SigningKey{ID: "global", KeyID: "key"}
	require.ErrorIs(t, s.DeleteSigningKey(t.Context(), principal, "key"), apperrors.ErrAccessDenied)
	s.permissions = deliveryActionPermissions(
		appaccess.ManagedActionPermission(appaccess.PermSettingsSystemIntegrationsManage, "create"),
		appaccess.ManagedActionPermission(appaccess.PermSettingsSystemIntegrationsManage, "delete"),
	)
	key, err = s.CreateSigningKey(t.Context(), principal, input)
	require.NoError(t, err)
	require.Empty(t, key.ApplicationID)
	require.NoError(t, s.DeleteSigningKey(t.Context(), principal, key.KeyID))
}

func TestRunnerIdentityCRUDValidatesLabelsAndPreservesDisabledState(t *testing.T) {
	s, repo, _ := artifactB3Fixture(
		appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, "create"),
		appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, "update"),
		appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, "delete"),
		appaccess.PermDeliveryRegistriesView,
	)
	principal := deliveryActionPrincipal()
	_, err := s.UpsertRunnerIdentity(t.Context(), principal, "runner", domaindelivery.RunnerIdentityInput{})
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)
	require.ErrorIs(t, s.DeleteRunnerIdentity(t.Context(), principal, "runner"), apperrors.ErrAccessDenied)
	s.permissions = deliveryActionPermissions(
		appaccess.ManagedActionPermission(appaccess.PermSettingsSystemIntegrationsManage, "update"),
		appaccess.ManagedActionPermission(appaccess.PermSettingsSystemIntegrationsManage, "delete"),
		appaccess.PermDeliveryRegistriesView,
	)
	input := domaindelivery.RunnerIdentityInput{TrustedLabels: map[string]string{"os": ""}}
	_, err = s.UpsertRunnerIdentity(t.Context(), principal, "runner", input)
	require.ErrorIs(t, err, apperrors.ErrInvalidArgument)
	disabled := false
	input.Enabled, input.TrustedLabels = &disabled, map[string]string{" os ": " darwin "}
	initial, err := s.UpsertRunnerIdentity(t.Context(), principal, "runner", input)
	require.NoError(t, err)
	require.Equal(t, map[string]string{"os": "darwin"}, initial.TrustedLabels)
	input.Enabled = nil
	updated, err := s.UpsertRunnerIdentity(t.Context(), principal, "runner", input)
	require.NoError(t, err)
	require.Equal(t, initial.ID, updated.ID)
	require.False(t, updated.Enabled)
	identities, err := s.ListRunnerIdentities(t.Context(), principal)
	require.NoError(t, err)
	require.Equal(t, []domaindelivery.RunnerIdentity{updated}, identities)
	require.NoError(t, s.DeleteRunnerIdentity(t.Context(), principal, "runner"))
	require.Empty(t, repo.runner.ID)
}
