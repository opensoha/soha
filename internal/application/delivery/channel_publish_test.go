package delivery

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	"github.com/opensoha/soha/internal/application/deliverygovernance"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/stretchr/testify/require"
)

const channelFixtureContent = "checked package"

type channelRepoFake struct {
	stubRepository
	mu          sync.Mutex
	rows        map[string]domaindelivery.ChannelPublication
	bundle      domaindelivery.ReleaseBundle
	plans       []domaindelivery.DeliveryPlan
	traceBundle bool
}

func (r *channelRepoFake) GetReleaseBundle(_ context.Context, id string) (domaindelivery.ReleaseBundle, error) {
	if r.bundle.ID != id {
		return domaindelivery.ReleaseBundle{}, apperrors.ErrNotFound
	}
	return r.bundle, nil
}

func (r *channelRepoFake) ListDeliveryPlansByBundle(context.Context, string) ([]domaindelivery.DeliveryPlan, error) {
	return r.plans, nil
}

func (r *channelRepoFake) ListReleaseBundlesByFileDigest(context.Context, string, string, int) ([]domaindelivery.ReleaseBundle, error) {
	if r.traceBundle {
		return []domaindelivery.ReleaseBundle{r.bundle}, nil
	}
	return nil, nil
}

func (r *channelRepoFake) CreateChannelPublication(_ context.Context, pub domaindelivery.ChannelPublication) (domaindelivery.ChannelPublication, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rows[pub.ID] = pub
	return pub, nil
}

func (r *channelRepoFake) GetChannelPublication(_ context.Context, id string) (domaindelivery.ChannelPublication, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	pub, ok := r.rows[id]
	if !ok {
		return pub, apperrors.ErrNotFound
	}
	return pub, nil
}

func (r *channelRepoFake) UpdateChannelPublication(_ context.Context, pub domaindelivery.ChannelPublication) (domaindelivery.ChannelPublication, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !pub.UpdatedAt.Equal(r.rows[pub.ID].UpdatedAt) {
		return domaindelivery.ChannelPublication{}, apperrors.ErrConflict
	}
	pub.UpdatedAt = pub.UpdatedAt.Add(time.Microsecond)
	r.rows[pub.ID] = pub
	return pub, nil
}

func (r *channelRepoFake) ListChannelPublications(_ context.Context, filter domaindelivery.ChannelPublicationFilter) ([]domaindelivery.ChannelPublication, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var pubs []domaindelivery.ChannelPublication
	for _, pub := range r.rows {
		pubs = append(pubs, pub)
	}
	slices.SortFunc(pubs, func(a, b domaindelivery.ChannelPublication) int { return strings.Compare(b.ID, a.ID) })
	start := min(filter.Offset, len(pubs))
	pubs = pubs[start:]
	if filter.Limit > 0 {
		pubs = pubs[:min(filter.Limit, len(pubs))]
	}
	return pubs, nil
}

func (r *channelRepoFake) ListChannelPublicationsByFileDigest(ctx context.Context, _ string, _ string, _ int) ([]domaindelivery.ChannelPublication, error) {
	return r.ListChannelPublications(ctx, domaindelivery.ChannelPublicationFilter{})
}

type channelObjectOpenFunc func(context.Context, string, string) (io.ReadCloser, error)

func (f channelObjectOpenFunc) Open(ctx context.Context, integration, key string) (io.ReadCloser, error) {
	return f(ctx, integration, key)
}

type channelSoftwareFunc func(context.Context, domainidentity.Principal, ChannelSoftwareUploadRequest, io.Reader) (ChannelSoftwareUploadReceipt, error)

func (f channelSoftwareFunc) PublishFile(ctx context.Context, principal domainidentity.Principal, req ChannelSoftwareUploadRequest, reader io.Reader) (ChannelSoftwareUploadReceipt, error) {
	return f(ctx, principal, req, reader)
}

type channelObjectPutFunc func(context.Context, string, string, io.Reader) (int64, string, error)

func (f channelObjectPutFunc) Put(ctx context.Context, integration, key string, r io.Reader) (int64, string, error) {
	return f(ctx, integration, key, r)
}

type channelHostingFunc func(context.Context, domainidentity.Principal, string, string, string, string, io.Reader) (ChannelAppHostingPublishReceipt, error)

func (f channelHostingFunc) PublishStaticBundle(ctx context.Context, principal domainidentity.Principal, app, file, version, notes string, reader io.Reader) (ChannelAppHostingPublishReceipt, error) {
	return f(ctx, principal, app, file, version, notes, reader)
}

type channelSecretFunc func(context.Context, domainidentity.Principal, string) (string, error)

func (f channelSecretFunc) ResolveChannelSecret(ctx context.Context, principal domainidentity.Principal, ref string) (string, error) {
	return f(ctx, principal, ref)
}

type channelRoundTripFunc func(*http.Request) (*http.Response, error)

func (f channelRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func channelFixture(t *testing.T, cfg sohaapi.ArtifactPublishConfiguration, floor *sohaapi.DeliveryFloorPolicy) (*Service, *channelRepoFake, domaindelivery.ChannelPublishInput) {
	t.Helper()
	files := []domaindelivery.BundlePackageFile{{
		ArtifactID: "artifact", Path: "dist/app.tar.gz", SHA256: channelTokenHash(channelFixtureContent),
		SizeBytes: int64(len(channelFixtureContent)), StorageKey: "objects/package", Platform: "darwin", Arch: "arm64",
		AppVersion: "2.0", Metadata: map[string]any{"storageIntegrationId": "source"},
	}}
	digest := domaindelivery.ComputeManifestDigest(files)
	repo := &channelRepoFake{
		rows: make(map[string]domaindelivery.ChannelPublication),
		bundle: domaindelivery.ReleaseBundle{
			ID: "bundle", ApplicationID: "app", Version: "v2", SourceType: "upload", Status: "ready",
			ArtifactKind: domaindelivery.ArtifactKindAppPackage, ManifestDigest: digest, ArtifactDigest: digest, PackageFiles: files,
		},
	}
	binding := domaincatalog.ApplicationEnvironment{
		ID: "binding", ApplicationID: "app", EnvironmentID: "env",
		Targets: []domaincatalog.ReleaseTarget{{
			ID: "target", Enabled: true, ServiceID: "service", ExecutorKind: "artifact_publish", ArtifactPublish: &cfg,
		}},
	}
	catalog := stubCatalogReader{
		bindings: []domaincatalog.ApplicationEnvironment{binding},
		envs:     []domaincatalog.Environment{{ID: "env", FloorPolicy: floor}},
		getErrByBindingID: map[string]error{
			"restricted": apperrors.ErrAccessDenied,
		},
	}
	s := New(stubApplicationReader{}, catalog, nil, nil, nil, repo, nil, nil,
		deliveryActionPermissions(appaccess.PermDeliveryReleaseBundlesView, appaccess.PermDeliveryReleasesTrigger))
	s.SetArtifactObjectStorage(channelObjectOpenFunc(func(_ context.Context, integration, key string) (io.ReadCloser, error) {
		if key != "objects/package" {
			return nil, apperrors.ErrNotFound
		}
		require.Equal(t, "source", integration)
		require.Equal(t, "objects/package", key)
		return io.NopCloser(strings.NewReader(channelFixtureContent)), nil
	}))
	return s, repo, domaindelivery.ChannelPublishInput{
		ApplicationID: "app", ApplicationEnvironmentID: "binding", ServiceID: "service", ReleaseBundleID: "bundle", ReleaseNotes: "notes",
	}
}

type channelViewOnlyCatalog struct {
	CatalogReader
}

func (c channelViewOnlyCatalog) AuthorizeApplicationEnvironmentPermission(_ context.Context, _ domainidentity.Principal, binding, permission string) (domaincatalog.ApplicationEnvironment, error) {
	if binding != "binding" || permission != appaccess.PermDeliveryReleasesTrigger {
		panic("unexpected channel permission check")
	}
	return domaincatalog.ApplicationEnvironment{}, apperrors.ErrAccessDenied
}

func TestChannelWritesRequireEnvironmentReleasePermission(t *testing.T) {
	s, repo, input := channelFixture(t, sohaapi.ArtifactPublishConfiguration{ChannelKind: "object_storage_or_apphosting", StoragePrefix: "apps"}, nil)
	s.catalog = channelViewOnlyCatalog{CatalogReader: s.catalog}
	principal := deliveryActionPrincipal()
	_, err := s.PublishChannelArtifact(t.Context(), principal, input)
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)
	require.Empty(t, repo.rows)

	pub := domaindelivery.ChannelPublication{
		ID: "publication", ApplicationID: "app", ApplicationEnvironmentID: "binding",
		TargetEffectiveStatus: domaindelivery.ChannelEffectivePendingAck, ProbeURL: "https://hooks.example.com/probe",
	}
	repo.rows[pub.ID] = pub
	_, err = s.GetChannelPublication(t.Context(), principal, pub.ID)
	require.NoError(t, err)
	_, err = s.ReprobeChannelPublication(t.Context(), principal, pub.ID)
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)
	_, err = s.WithdrawChannelPublication(t.Context(), principal, pub.ID, domaindelivery.ChannelWithdrawInput{})
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)
	require.Equal(t, pub, repo.rows[pub.ID])
}

func requireVisibleChannel(t *testing.T, pub domaindelivery.ChannelPublication) {
	t.Helper()
	require.Equal(t, "completed", pub.ExecutionStatus)
	require.Equal(t, "published_visible", pub.TargetEffectiveStatus)
	require.Equal(t, "passed", pub.VerificationStatus)
	require.NotNil(t, pub.PublishedAt)
}

func TestChannelPublishGovernanceFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		name     string
		floor    sohaapi.DeliveryFloorPolicy
		evidence string
	}{
		{"approval", sohaapi.DeliveryFloorPolicy{RequireApproval: true}, "approved delivery plan"},
		{"test run", sohaapi.DeliveryFloorPolicy{RequiredTestPlanIDs: []string{"smoke"}}, "smoke"},
		{"test plan key", sohaapi.DeliveryFloorPolicy{RequiredTestPlanKeys: []string{"smoke"}}, "smoke"},
		{"signature", sohaapi.DeliveryFloorPolicy{RequireSignedBundle: true}, "verified bundle signature"},
		{"preflight", sohaapi.DeliveryFloorPolicy{RequirePreflight: true}, "preflight"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, repo, input := channelFixture(t, sohaapi.ArtifactPublishConfiguration{
				ChannelKind: "object_storage_or_apphosting", StoragePrefix: "apps",
			}, &tc.floor)
			gate, err := deliverygovernance.New(repo, batchGovernanceAudit{})
			require.NoError(t, err)
			s.governance = gate
			var externalCalls int
			s.SetChannelObjectWriter(channelObjectPutFunc(func(context.Context, string, string, io.Reader) (int64, string, error) {
				externalCalls++
				return 0, "", nil
			}))
			_, err = s.PublishChannelArtifact(t.Context(), deliveryActionPrincipal(), input)
			sentinel := apperrors.ErrConflict
			if tc.name == "test plan key" {
				sentinel = apperrors.ErrInvalidArgument
			}
			require.ErrorIs(t, err, sentinel)
			require.ErrorContains(t, err, tc.evidence)
			require.Zero(t, externalCalls)
			require.Empty(t, repo.rows)
		})
	}
}

func approvedChannelPlan(t *testing.T, s *Service) domaindelivery.DeliveryPlan {
	t.Helper()
	binding, err := s.catalog.GetApplicationEnvironment(t.Context(), deliveryActionPrincipal(), "binding")
	require.NoError(t, err)
	revision, err := binding.Targets[0].ConfigurationRevision()
	require.NoError(t, err)
	return domaindelivery.DeliveryPlan{
		ID: "approved", ApplicationID: "app", ApplicationEnvironmentID: "binding", ReleaseBundleID: "bundle",
		Action: artifactPublishExecutor, TargetID: "target", RequiresApproval: true, Status: domaindelivery.DeliveryPlanStatusWaitingApproval,
		Impact: map[string]any{"configurationDigest": revision, "approval": []any{map[string]any{"status": "approved"}}},
	}
}

func TestChannelApprovalBindsActionTargetAndConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*domaindelivery.DeliveryPlan)
	}{
		{"other target", func(p *domaindelivery.DeliveryPlan) { p.TargetID = "other" }},
		{"other action", func(p *domaindelivery.DeliveryPlan) { p.Action = domaindelivery.ApplicationDeliveryActionDeploy }},
		{"stale configuration", func(p *domaindelivery.DeliveryPlan) { p.Impact["configurationDigest"] = "stale" }},
		{"missing configuration", func(p *domaindelivery.DeliveryPlan) { delete(p.Impact, "configurationDigest") }},
		{"canceled", func(p *domaindelivery.DeliveryPlan) { p.Status = "canceled" }},
		{"failed", func(p *domaindelivery.DeliveryPlan) { p.Status = "failed" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, repo, input := channelFixture(t, sohaapi.ArtifactPublishConfiguration{
				ChannelKind: "soha_software_library", SoftwareID: "software",
			}, &sohaapi.DeliveryFloorPolicy{RequireApproval: true})
			plan := approvedChannelPlan(t, s)
			tc.change(&plan)
			repo.plans = []domaindelivery.DeliveryPlan{plan}
			_, err := s.PublishChannelArtifact(t.Context(), deliveryActionPrincipal(), input)
			require.ErrorIs(t, err, apperrors.ErrConflict)
			require.Empty(t, repo.rows)
		})
	}
}

func TestChannelPublishSoftwareLibraryVerifiesReceipt(t *testing.T) {
	for _, mismatch := range []bool{false, true} {
		name := "verified receipt"
		if mismatch {
			name = "digest mismatch"
		}
		t.Run(name, func(t *testing.T) {
			s, repo, input := channelFixture(t, sohaapi.ArtifactPublishConfiguration{
				ChannelKind: "soha_software_library", SoftwareID: "software", StorageIntegrationID: "destination",
			}, &sohaapi.DeliveryFloorPolicy{RequireApproval: true})
			plan := approvedChannelPlan(t, s)
			plan.TargetID, plan.TargetIDs = "first-target", []string{"first-target", "target"}
			repo.plans = []domaindelivery.DeliveryPlan{plan}
			gate, err := deliverygovernance.New(repo, batchGovernanceAudit{})
			require.NoError(t, err)
			s.governance = gate
			s.SetChannelSoftwarePublisher(channelSoftwareFunc(func(_ context.Context, _ domainidentity.Principal, req ChannelSoftwareUploadRequest, r io.Reader) (ChannelSoftwareUploadReceipt, error) {
				require.Equal(t, "software", req.SoftwareID)
				require.Equal(t, "destination", req.StorageIntegrationID)
				require.Equal(t, "v2", req.Version)
				require.Equal(t, "notes", req.Description)
				require.Equal(t, "app.tar.gz", req.FileName)
				require.Equal(t, "arm64", req.Arch)
				data, err := io.ReadAll(r)
				require.NoError(t, err)
				require.Equal(t, channelFixtureContent, string(data))
				if mismatch {
					data = []byte("different")
				}
				return ChannelSoftwareUploadReceipt{PackageID: "package", DownloadPath: "/software/package/download", SHA256: channelTokenHash(string(data))}, nil
			}))
			pub, err := s.PublishChannelArtifact(t.Context(), deliveryActionPrincipal(), input)
			if mismatch {
				require.ErrorIs(t, err, apperrors.ErrConflict)
				require.Equal(t, "failed", pub.TargetEffectiveStatus)
				require.Equal(t, "failed", pub.ExecutionStatus)
				require.Equal(t, "failed", pub.VerificationStatus)
				return
			}
			require.NoError(t, err)
			requireVisibleChannel(t, pub)
			require.Equal(t, "approved", pub.DeliveryPlanID)
			require.Equal(t, "package", pub.ExternalReferenceID)
			require.Equal(t, pub.DownloadURL, pub.SelectedFileDigests[0].DownloadURL)
			require.Equal(t, "sha256:"+repo.bundle.PackageFiles[0].SHA256, pub.SelectedFileDigests[0].SHA256)
		})
	}
}

func TestListChannelPublicationsContinuesPastHiddenRows(t *testing.T) {
	s, repo, _ := channelFixture(t, sohaapi.ArtifactPublishConfiguration{}, nil)
	for i := range 52 {
		id := "restricted-" + strconv.Itoa(i)
		repo.rows[id] = domaindelivery.ChannelPublication{ID: id, ApplicationID: "app", ApplicationEnvironmentID: "restricted"}
	}
	repo.rows["allowed"] = domaindelivery.ChannelPublication{ID: "allowed", ApplicationID: "app", ApplicationEnvironmentID: "binding"}
	items, err := s.ListChannelPublications(t.Context(), deliveryActionPrincipal(), domaindelivery.ChannelPublicationFilter{Limit: 1, Offset: 1})
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, "allowed", items[0].ID)
}

func TestChannelSoftwarePreflightRejectsDuplicatesAndPreservesBusinessErrors(t *testing.T) {
	s, repo, _ := channelFixture(t, sohaapi.ArtifactPublishConfiguration{}, nil)
	files := repo.bundle.PackageFiles
	pub := domaindelivery.ChannelPublication{SelectedFileDigests: freezeChannelFiles(files, "/api/v1")}
	cfg := &sohaapi.ArtifactPublishConfiguration{}
	denied := apperrors.NewBusiness(apperrors.ErrAccessDenied, "software_denied", "No access", "")
	calls := 0
	s.SetChannelSoftwarePublisher(channelSoftwareFunc(func(context.Context, domainidentity.Principal, ChannelSoftwareUploadRequest, io.Reader) (ChannelSoftwareUploadReceipt, error) {
		calls++
		return ChannelSoftwareUploadReceipt{}, denied
	}))
	for _, duplicatePath := range []string{files[0].Path, "other.dmg"} {
		duplicate := files[0]
		duplicate.Path = duplicatePath
		err := s.publishChannelSoftware(t.Context(), deliveryActionPrincipal(), &pub, cfg, []domaindelivery.BundlePackageFile{files[0], duplicate}, "")
		require.ErrorIs(t, err, apperrors.ErrConflict)
		require.Zero(t, calls)
	}
	err := s.publishChannelSoftware(t.Context(), deliveryActionPrincipal(), &pub, cfg, files, "")
	require.Equal(t, denied, err)
	require.Equal(t, 1, calls)
}

func TestChannelPublishObjectStorageManifestAndLatest(t *testing.T) {
	s, repo, input := channelFixture(t, sohaapi.ArtifactPublishConfiguration{
		ChannelKind: "object_storage_or_apphosting", StorageIntegrationID: "store",
		StoragePrefix: "apps/demo", PublicBaseURL: "https://cdn.example.com/releases/", ChannelKey: "stable",
	}, nil)
	var keys []string
	var documents [][]byte
	s.SetChannelObjectWriter(channelObjectPutFunc(func(_ context.Context, integration, key string, reader io.Reader) (int64, string, error) {
		require.Equal(t, "store", integration)
		data, err := io.ReadAll(reader)
		require.NoError(t, err)
		keys = append(keys, key)
		documents = append(documents, data)
		return int64(len(data)), channelTokenHash(string(data)), nil
	}))
	pub, err := s.PublishChannelArtifact(t.Context(), deliveryActionPrincipal(), input)
	require.NoError(t, err)
	requireVisibleChannel(t, pub)
	require.Equal(t, []string{"apps/demo/versions/v2/manifest.json", "apps/demo/latest.json"}, keys)
	require.Equal(t, documents[0], documents[1])
	require.Equal(t, "https://cdn.example.com/releases/apps/demo/versions/v2/manifest.json", pub.DownloadURL)
	require.Equal(t, "https://cdn.example.com/releases/apps/demo/latest.json", pub.PreviewURL)
	var manifest map[string]any
	require.NoError(t, json.Unmarshal(documents[0], &manifest))
	require.Equal(t, "app", manifest["applicationId"])
	require.Equal(t, "binding", manifest["applicationEnvironmentId"])
	require.Equal(t, "stable", manifest["channelKey"])
	require.Equal(t, "v2", manifest["version"])
	require.Equal(t, "bundle", manifest["releaseBundleId"])
	require.Equal(t, repo.bundle.ManifestDigest, manifest["manifestDigest"])
	require.Equal(t, pub.CreatedAt.Format(time.RFC3339Nano), manifest["publishedAt"])
	require.Equal(t, []any{map[string]any{
		"arch": "arm64", "artifactId": "artifact", "appVersion": "2.0", "downloadUrl": "/api/v1/delivery/artifacts/artifact/download",
		"path": "dist/app.tar.gz", "platform": "darwin", "sha256": pub.SelectedFileDigests[0].SHA256, "sizeBytes": float64(len(channelFixtureContent)),
	}}, manifest["files"])
}

func TestChannelVersionManifestIsImmutable(t *testing.T) {
	const manifestKey = "apps/versions/v2/manifest.json"
	for _, tc := range []struct {
		name    string
		body    func(string) string
		openErr error
		want    error
	}{
		{"same", func(digest string) string { return `{"manifestDigest":"` + digest + `","releaseBundleId":"original"}` }, nil, nil},
		{"different", func(string) string { return `{"manifestDigest":"sha256:` + strings.Repeat("b", 64) + `"}` }, nil, apperrors.ErrConflict},
		{"malformed", func(string) string { return `invalid` }, nil, apperrors.ErrConflict},
		{"inaccessible", nil, apperrors.ErrAccessDenied, apperrors.ErrServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, repo, input := channelFixture(t, sohaapi.ArtifactPublishConfiguration{
				ChannelKind: "object_storage_or_apphosting", StoragePrefix: "apps", StorageIntegrationID: "store",
			}, nil)
			var existing string
			if tc.body != nil {
				existing = tc.body(repo.bundle.ManifestDigest)
			}
			s.SetArtifactObjectStorage(channelObjectOpenFunc(func(_ context.Context, integration, key string) (io.ReadCloser, error) {
				require.Equal(t, "store", integration)
				require.Equal(t, manifestKey, key)
				if tc.openErr != nil {
					return nil, tc.openErr
				}
				return io.NopCloser(strings.NewReader(existing)), nil
			}))
			var writes []string
			s.SetChannelObjectWriter(channelObjectPutFunc(func(_ context.Context, _ string, key string, content io.Reader) (int64, string, error) {
				writes = append(writes, key)
				body, err := io.ReadAll(content)
				require.NoError(t, err)
				require.Equal(t, existing, string(body))
				return int64(len(body)), "", nil
			}))
			pub, err := s.PublishChannelArtifact(t.Context(), deliveryActionPrincipal(), input)
			if tc.want == nil {
				require.NoError(t, err)
				requireVisibleChannel(t, pub)
				require.Equal(t, []string{"apps/latest.json"}, writes)
			} else {
				require.ErrorIs(t, err, tc.want)
				require.Equal(t, domaindelivery.ChannelEffectiveFailed, pub.TargetEffectiveStatus)
				require.Empty(t, writes)
			}
		})
	}
}

func TestChannelPublishAppHostingSelectsArchive(t *testing.T) {
	s, repo, input := channelFixture(t, sohaapi.ArtifactPublishConfiguration{
		ChannelKind: "object_storage_or_apphosting", AppHostingAppID: "hosted",
	}, nil)
	extra := repo.bundle.PackageFiles[0]
	extra.Path, extra.ArtifactID = "README.txt", "readme"
	repo.bundle.PackageFiles = append([]domaindelivery.BundlePackageFile{extra}, repo.bundle.PackageFiles...)
	repo.bundle.ManifestDigest = domaindelivery.ComputeManifestDigest(repo.bundle.PackageFiles)
	s.SetChannelAppHostingPublisher(channelHostingFunc(func(_ context.Context, _ domainidentity.Principal, app, file, version, notes string, r io.Reader) (ChannelAppHostingPublishReceipt, error) {
		require.Equal(t, "hosted", app)
		require.Equal(t, "app.tar.gz", file)
		require.Equal(t, "v2", version)
		require.Equal(t, "notes", notes)
		data, err := io.ReadAll(r)
		require.NoError(t, err)
		require.Equal(t, channelFixtureContent, string(data))
		return ChannelAppHostingPublishReceipt{RevisionID: "revision", PreviewURL: "https://preview.example.com/"}, nil
	}))
	pub, err := s.PublishChannelArtifact(t.Context(), deliveryActionPrincipal(), input)
	require.NoError(t, err)
	requireVisibleChannel(t, pub)
	require.Equal(t, "revision", pub.ExternalReferenceID)
	require.Equal(t, "https://preview.example.com/", pub.PreviewURL)
	require.Equal(t, pub.PreviewURL, pub.ExternalURL)
	require.Len(t, pub.SelectedFileDigests, 1)
	require.Equal(t, "artifact", pub.SelectedFileDigests[0].ArtifactID)
}

func TestChannelWebhookBlocksUnsafeEndpointsBeforeClient(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "10.0.0.1", "169.254.169.254", "[::1]", "[::ffff:127.0.0.1]", "not-allowed.example"} {
		t.Run(host, func(t *testing.T) {
			cfg := sohaapi.ArtifactPublishConfiguration{ChannelKind: "controlled_webhook", WebhookURL: "https://" + host, WebhookSecretRef: "key", AllowPrivateNetwork: true}
			if host == "not-allowed.example" {
				cfg.AllowedWebhookHosts = []string{"allowed.example"}
			}
			s, repo, input := channelFixture(t, cfg, nil)
			s.SetChannelHTTPClientFactory(func(context.Context, string, string, string, bool) (*http.Client, error) {
				t.Fatal("unsafe endpoint reached the client factory")
				return nil, nil
			})
			pub, err := s.PublishChannelArtifact(t.Context(), deliveryActionPrincipal(), input)
			if host == "not-allowed.example" {
				require.ErrorIs(t, err, apperrors.ErrAccessDenied)
			} else {
				require.ErrorIs(t, err, apperrors.ErrInvalidArgument)
			}
			require.Equal(t, "failed", pub.ExecutionStatus)
			require.Equal(t, "failed", pub.TargetEffectiveStatus)
			require.Equal(t, "failed", pub.VerificationStatus)
			require.Empty(t, pub.AckTokenHash)
			require.NotEmpty(t, repo.rows[pub.ID].ErrorMessage)
		})
	}
}

func TestChannelWebhookSignedDispatchAndAcknowledgement(t *testing.T) {
	const secret = "fixture-secret"
	s, repo, input := channelFixture(t, sohaapi.ArtifactPublishConfiguration{
		ChannelKind: "controlled_webhook", WebhookURL: "https://hooks.example.com/publish",
		WebhookSecretRef: "key-ref", AllowedWebhookHosts: []string{"HOOKS.EXAMPLE.COM"},
	}, nil)
	var resolvedActors []string
	s.SetChannelSecretResolver(channelSecretFunc(func(_ context.Context, principal domainidentity.Principal, ref string) (string, error) {
		require.Equal(t, "key-ref", ref)
		resolvedActors = append(resolvedActors, principal.UserID)
		return secret, nil
	}))
	var sent channelWebhookPayload
	s.SetChannelHTTPClientFactory(channelHTTPFixture(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, http.MethodPost, req.Method)
		require.Equal(t, "https://hooks.example.com/publish", req.URL.String())
		data, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(data, &sent))
		require.Equal(t, "delivery.channel.publish", req.Header.Get("X-Soha-Event"))
		require.Equal(t, sent.PublicationID, req.Header.Get("X-Soha-Publication-Id"))
		timestamp := req.Header.Get("X-Soha-Timestamp")
		seconds, err := strconv.ParseInt(timestamp, 10, 64)
		require.NoError(t, err)
		require.WithinDuration(t, time.Now(), time.Unix(seconds, 0), 5*time.Second)
		require.Equal(t, testChannelSignature(secret, timestamp, "delivery.channel.publish", sent.PublicationID, data), req.Header.Get("X-Soha-Signature-256"))
		require.Equal(t, "pending_channel_ack", repo.rows[sent.PublicationID].TargetEffectiveStatus)
		return channelHTTPResponse(http.StatusAccepted), nil
	}))
	pub, err := s.PublishChannelArtifact(t.Context(), deliveryActionPrincipal(), input)
	require.NoError(t, err)
	require.Equal(t, "completed", pub.ExecutionStatus)
	require.Equal(t, "pending_channel_ack", pub.TargetEffectiveStatus)
	require.Equal(t, "pending", pub.VerificationStatus)
	require.Nil(t, pub.PublishedAt)
	require.Equal(t, pub.ManifestDigest, sent.ManifestDigest)
	require.Equal(t, "/api/v1/delivery/channel-publications/"+pub.ID+"/ack", sent.AckCallbackPath)
	require.Len(t, sent.AckToken, 64)
	decoded, err := hex.DecodeString(sent.AckToken)
	require.NoError(t, err)
	require.Len(t, decoded, 32)
	require.Equal(t, channelTokenHash(sent.AckToken), repo.rows[pub.ID].AckTokenHash)
	require.NotEqual(t, sent.AckToken, repo.rows[pub.ID].AckTokenHash)
	ackExpiresAt, ok := repo.rows[pub.ID].Metadata["ackExpiresAt"].(string)
	require.True(t, ok)
	expires, err := time.Parse(time.RFC3339Nano, ackExpiresAt)
	require.NoError(t, err)
	require.WithinDuration(t, time.Now().Add(7*24*time.Hour), expires, 5*time.Second)

	ack := domaindelivery.ChannelAckInput{Status: " published_visible ", ExternalReferenceID: "receipt"}
	rawBody, err := json.Marshal(ack)
	require.NoError(t, err)
	sign := func(at time.Time, id string, data []byte) string {
		timestamp := strconv.FormatInt(at.Unix(), 10)
		return "t=" + timestamp + "," + testChannelSignature(secret, timestamp, "delivery.channel.ack", id, data)
	}
	now := time.Now()
	signature := sign(now, pub.ID, rawBody)
	for _, attempt := range []struct{ token, sig string }{
		{"bad", signature}, {sent.AckToken, ""}, {sent.AckToken, sign(now, pub.ID, []byte("other"))},
		{sent.AckToken, sign(now, "other-publication", rawBody)},
		{sent.AckToken, sign(now.Add(-16*time.Minute), pub.ID, rawBody)},
		{sent.AckToken, sign(now.Add(16*time.Minute), pub.ID, rawBody)},
		{sent.AckToken, strings.SplitN(signature, ",", 2)[1]},
	} {
		_, err := s.AcknowledgeChannelPublication(t.Context(), pub.ID, attempt.token, attempt.sig, rawBody, ack)
		require.ErrorIs(t, err, apperrors.ErrUnauthorized)
	}
	for _, tc := range []struct {
		name   string
		change func(*domaindelivery.ChannelPublication)
	}{
		{"expired", func(p *domaindelivery.ChannelPublication) {
			p.Metadata = map[string]any{"ackExpiresAt": now.Add(-time.Second).Format(time.RFC3339Nano)}
		}},
		{"no expiry", func(p *domaindelivery.ChannelPublication) { p.Metadata = nil }},
		{"no secret", func(p *domaindelivery.ChannelPublication) { p.AckSecretRef = "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pending := pub
			tc.change(&pending)
			repo.rows[pub.ID] = pending
			t.Cleanup(func() { repo.rows[pub.ID] = pub })
			_, err := s.AcknowledgeChannelPublication(t.Context(), pub.ID, sent.AckToken, signature, rawBody, ack)
			require.ErrorIs(t, err, apperrors.ErrUnauthorized)
		})
	}
	require.Equal(t, "pending_channel_ack", repo.rows[pub.ID].TargetEffectiveStatus)
	result, err := s.AcknowledgeChannelPublication(t.Context(), pub.ID, sent.AckToken, signature, rawBody, ack)
	require.NoError(t, err)
	requireVisibleChannel(t, result)
	require.Equal(t, "receipt", result.ExternalReferenceID)
	require.Empty(t, repo.rows[pub.ID].AckTokenHash)
	require.Equal(t, []string{"dev-1", "", "", ""}, resolvedActors)
	_, err = s.AcknowledgeChannelPublication(t.Context(), pub.ID, sent.AckToken, signature, rawBody, ack)
	require.ErrorIs(t, err, apperrors.ErrConflict)
}

func TestChannelWebhookAcceptsImmediateAckAndFencesWithdrawal(t *testing.T) {
	s, repo, input := channelFixture(t, sohaapi.ArtifactPublishConfiguration{
		ChannelKind: "controlled_webhook", WebhookURL: "https://hooks.example.com/publish",
		WebhookSecretRef: "key", ProbeURL: "https://hooks.example.com/probe",
	}, nil)
	s.SetAPIBasePath("/control/api/")
	setChannelTestSecret(s)
	principal := deliveryActionPrincipal()
	s.SetChannelHTTPClientFactory(channelHTTPFixture(func(req *http.Request) (*http.Response, error) {
		var payload channelWebhookPayload
		require.NoError(t, json.NewDecoder(req.Body).Decode(&payload))
		current, err := repo.GetChannelPublication(req.Context(), payload.PublicationID)
		require.NoError(t, err)
		require.Equal(t, "running", current.ExecutionStatus)
		require.Equal(t, "pending_channel_ack", current.TargetEffectiveStatus)
		require.Equal(t, "key", current.AckSecretRef)
		require.Equal(t, "https://hooks.example.com/probe", current.ProbeURL)
		require.Equal(t, channelTokenHash(payload.AckToken), current.AckTokenHash)
		require.Equal(t, "/control/api/delivery/channel-publications/"+current.ID+"/ack", payload.AckCallbackPath)
		require.Equal(t, "/control/api/delivery/artifacts/artifact/download", payload.SelectedFileDigests[0].DownloadURL)
		_, err = s.WithdrawChannelPublication(req.Context(), principal, current.ID, domaindelivery.ChannelWithdrawInput{})
		require.ErrorIs(t, err, apperrors.ErrConflict)
		ack := domaindelivery.ChannelAckInput{Status: "published_visible", ExternalReferenceID: "immediate"}
		body, err := json.Marshal(ack)
		require.NoError(t, err)
		timestamp := strconv.FormatInt(time.Now().Unix(), 10)
		header := "t=" + timestamp + "," + testChannelSignature("fixture-secret", timestamp, "delivery.channel.ack", current.ID, body)
		_, err = s.AcknowledgeChannelPublication(req.Context(), current.ID, payload.AckToken, header, body, ack)
		require.NoError(t, err)
		return channelHTTPResponse(http.StatusAccepted), nil
	}))
	pub, err := s.PublishChannelArtifact(t.Context(), principal, input)
	require.NoError(t, err)
	requireVisibleChannel(t, pub)
	require.Equal(t, "immediate", pub.ExternalReferenceID)
	require.Empty(t, pub.AckTokenHash)
}

func testChannelSignature(secret, timestamp, event, publicationID string, data []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = io.WriteString(mac, strings.Join([]string{timestamp, event, publicationID, ""}, "\n"))
	_, _ = mac.Write(data)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func channelHTTPFixture(transport channelRoundTripFunc) ChannelHTTPClientFactory {
	return func(context.Context, string, string, string, bool) (*http.Client, error) {
		return &http.Client{Transport: transport, Timeout: time.Second}, nil
	}
}

func channelHTTPResponse(status int) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("private upstream response"))}
}

func TestChannelWebhookRedirectAndMissingSecretFailClosed(t *testing.T) {
	for _, ref := range []string{"", "missing", "configured"} {
		t.Run("secret "+ref, func(t *testing.T) {
			s, _, input := channelFixture(t, sohaapi.ArtifactPublishConfiguration{
				ChannelKind: "controlled_webhook", WebhookURL: "https://hooks.example.com", WebhookSecretRef: ref,
			}, nil)
			if ref == "configured" {
				setChannelTestSecret(s)
			}
			var calls int
			s.SetChannelHTTPClientFactory(channelHTTPFixture(func(req *http.Request) (*http.Response, error) {
				calls++
				require.Equal(t, "hooks.example.com", req.URL.Hostname())
				res := channelHTTPResponse(http.StatusTemporaryRedirect)
				res.Header = http.Header{"Location": []string{"https://127.0.0.1/"}}
				return res, nil
			}))
			pub, err := s.PublishChannelArtifact(t.Context(), deliveryActionPrincipal(), input)
			if ref == "" {
				require.ErrorIs(t, err, apperrors.ErrInvalidArgument)
				require.ErrorContains(t, err, "webhookSecretRef")
				require.Zero(t, calls)
				return
			}
			require.ErrorIs(t, err, apperrors.ErrServiceUnavailable)
			require.Equal(t, "failed", pub.ExecutionStatus)
			require.Empty(t, pub.AckTokenHash)
			require.NotContains(t, pub.ErrorMessage, "private upstream response")
			if ref == "configured" {
				require.Equal(t, 1, calls)
				require.ErrorContains(t, err, "307")
			} else {
				require.Zero(t, calls)
				require.ErrorContains(t, err, "signing secret is unavailable")
			}
		})
	}
}

func TestChannelWebhookProbeRequiresSuccessStatus(t *testing.T) {
	cfg := sohaapi.ArtifactPublishConfiguration{
		ChannelKind: "controlled_webhook", WebhookURL: "https://hooks.example.com/publish", WebhookSecretRef: "key",
	}
	for _, status := range []int{0, 199, 200, 299, 300, 307} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			cfg.ProbeExpectedStatus = status
			err := domaindelivery.ValidateArtifactPublishConfiguration(&cfg)
			if status == 0 || status >= 200 && status < 300 {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, apperrors.ErrInvalidArgument)
				require.ErrorContains(t, err, "probeExpectedStatus")
			}
		})
	}
}

func setChannelTestSecret(s *Service) {
	s.SetChannelSecretResolver(channelSecretFunc(func(context.Context, domainidentity.Principal, string) (string, error) {
		return "fixture-secret", nil
	}))
}

func TestChannelReprobeUpdatesOnlyPendingPublication(t *testing.T) {
	s, repo, input := channelFixture(t, sohaapi.ArtifactPublishConfiguration{
		ChannelKind: "controlled_webhook", WebhookURL: "https://hooks.example.com/publish", ProbeURL: "https://hooks.example.com/probe", WebhookSecretRef: "key",
	}, nil)
	setChannelTestSecret(s)
	probeCode := http.StatusNotFound
	var probeHeader http.Header
	var probeBody string
	s.SetChannelHTTPClientFactory(channelHTTPFixture(func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodPost {
			return channelHTTPResponse(http.StatusAccepted), nil
		}
		require.Equal(t, http.MethodGet, req.Method)
		require.Equal(t, "/probe", req.URL.Path)
		return &http.Response{StatusCode: probeCode, Header: probeHeader, Body: io.NopCloser(strings.NewReader(probeBody))}, nil
	}))
	principal := deliveryActionPrincipal()
	pub, err := s.PublishChannelArtifact(t.Context(), principal, input)
	require.NoError(t, err)
	probe, err := s.ReprobeChannelPublication(t.Context(), principal, pub.ID)
	require.NoError(t, err)
	require.Equal(t, "pending_channel_ack", probe.TargetEffectiveStatus)
	require.Equal(t, "pending", probe.VerificationStatus)
	require.Equal(t, pub.AckTokenHash, probe.AckTokenHash)
	require.NotNil(t, probe.LastProbeAt)
	require.Contains(t, probe.ErrorMessage, "HTTP 404")
	require.NotContains(t, probe.ErrorMessage, "private upstream response")

	blocked := probe
	blocked.ProbeURL = "https://169.254.169.254/latest/"
	_, err = repo.UpdateChannelPublication(t.Context(), blocked)
	require.NoError(t, err)
	probe, err = s.ReprobeChannelPublication(t.Context(), principal, pub.ID)
	require.ErrorIs(t, err, apperrors.ErrInvalidArgument)
	require.Equal(t, "pending_channel_ack", probe.TargetEffectiveStatus)
	require.Contains(t, probe.ErrorMessage, "blocked")

	probe.ProbeURL = pub.ProbeURL
	_, err = repo.UpdateChannelPublication(t.Context(), probe)
	require.NoError(t, err)
	probeCode = http.StatusOK
	for _, tc := range []struct {
		name   string
		body   string
		header http.Header
	}{
		{"generic success", "up", nil},
		{"unrelated release", `{"version":"old"}`, nil},
		{"conflicting claims", `{"version":"v2","manifestDigest":"wrong"}`, nil},
		{"oversized body", `{"publicationId":"` + pub.ID + `"}` + strings.Repeat(" ", maxChannelProbeBody), nil},
		{"different publication header", "", http.Header{"X-Soha-Publication-Id": []string{"other"}}},
		{"version only without strong identity", `{"version":"` + pub.Version + `"}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probeBody, probeHeader = tc.body, tc.header
			probe, err := s.ReprobeChannelPublication(t.Context(), principal, pub.ID)
			require.NoError(t, err)
			require.Equal(t, domaindelivery.ChannelEffectivePendingAck, probe.TargetEffectiveStatus)
			require.Equal(t, pub.AckTokenHash, probe.AckTokenHash)
			require.Contains(t, probe.ErrorMessage, "did not provide matching publication evidence")
		})
	}
	for _, tc := range []struct {
		name   string
		body   string
		header http.Header
	}{
		{"same digest", `{"sha256":"` + strings.TrimPrefix(pub.ManifestDigest, "sha256:") + `"}`, nil},
		{"same publication header", "", http.Header{"X-Soha-Publication-Id": []string{pub.ID}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pub.UpdatedAt = repo.rows[pub.ID].UpdatedAt
			repo.rows[pub.ID] = pub
			probeBody, probeHeader = tc.body, tc.header
			probe, err := s.ReprobeChannelPublication(t.Context(), principal, pub.ID)
			require.NoError(t, err)
			requireVisibleChannel(t, probe)
			require.Empty(t, probe.ErrorMessage)
			require.Empty(t, probe.AckTokenHash)
		})
	}
}

func TestChannelWithdrawFencesAnInFlightReprobe(t *testing.T) {
	s, repo, input := channelFixture(t, sohaapi.ArtifactPublishConfiguration{
		ChannelKind: "controlled_webhook", WebhookURL: "https://hooks.example.com", ProbeURL: "https://hooks.example.com/probe", WebhookSecretRef: "key",
	}, nil)
	setChannelTestSecret(s)
	started := make(chan struct{})
	done := make(chan struct{})
	var cleanup sync.Once
	releaseProbe := func() { cleanup.Do(func() { close(done) }) }
	t.Cleanup(releaseProbe)
	var publicationID string
	s.SetChannelHTTPClientFactory(channelHTTPFixture(func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodGet {
			close(started)
			<-done
			res := channelHTTPResponse(http.StatusOK)
			res.Header = http.Header{"X-Soha-Publication-Id": []string{publicationID}}
			return res, nil
		}
		return channelHTTPResponse(http.StatusOK), nil
	}))
	principal := deliveryActionPrincipal()
	pub, err := s.PublishChannelArtifact(t.Context(), principal, input)
	require.NoError(t, err)
	publicationID = pub.ID
	probeResult := make(chan error, 1)
	go func() {
		_, err := s.ReprobeChannelPublication(t.Context(), principal, pub.ID)
		probeResult <- err
	}()
	select {
	case <-started:
	case err := <-probeResult:
		t.Fatalf("probe returned before dispatch: %v", err)
	case <-time.After(time.Second):
		t.Fatal("probe did not start")
	}
	withdrawn, err := s.WithdrawChannelPublication(t.Context(), principal, pub.ID, domaindelivery.ChannelWithdrawInput{Reason: " superseded "})
	require.NoError(t, err)
	require.Equal(t, "withdrawn", withdrawn.TargetEffectiveStatus)
	require.Equal(t, "completed", withdrawn.ExecutionStatus)
	require.NotNil(t, withdrawn.WithdrawnAt)
	require.Empty(t, withdrawn.AckTokenHash)
	require.Equal(t, "superseded", withdrawn.Metadata["withdrawReason"])
	releaseProbe()
	require.ErrorIs(t, <-probeResult, apperrors.ErrConflict)
	stored, err := repo.GetChannelPublication(t.Context(), pub.ID)
	require.NoError(t, err)
	require.Equal(t, withdrawn, stored)
	_, err = s.WithdrawChannelPublication(t.Context(), principal, pub.ID, domaindelivery.ChannelWithdrawInput{})
	require.ErrorIs(t, err, apperrors.ErrConflict)
}

func TestChannelTraceEnrichesVisibleBundleWithMatchingPublications(t *testing.T) {
	s, repo, input := channelFixture(t, sohaapi.ArtifactPublishConfiguration{
		ChannelKind: "object_storage_or_apphosting", StoragePrefix: "apps",
	}, nil)
	s.SetChannelObjectWriter(channelObjectPutFunc(func(context.Context, string, string, io.Reader) (int64, string, error) {
		return 0, "", nil
	}))
	principal := deliveryActionPrincipal()
	pub, err := s.PublishChannelArtifact(t.Context(), principal, input)
	require.NoError(t, err)
	pub.AckTokenHash, pub.AckSecretRef = "hash", "secret-ref"
	repo.rows[pub.ID] = pub
	hidden := pub
	hidden.ID, hidden.ApplicationEnvironmentID = "hidden", "restricted"
	repo.rows[hidden.ID] = hidden
	foreign := pub
	foreign.ID, foreign.ApplicationID = "foreign", "other"
	repo.rows[foreign.ID] = foreign
	unrelated := pub
	unrelated.ID, unrelated.SelectedFileDigests = "other-digest", nil
	repo.rows[unrelated.ID] = unrelated

	pubs, err := s.ListChannelPublications(t.Context(), principal, domaindelivery.ChannelPublicationFilter{ApplicationID: "app", ApplicationEnvironmentID: "binding"})
	require.NoError(t, err)
	require.Len(t, pubs, 2)
	_, err = s.GetChannelPublication(t.Context(), principal, hidden.ID)
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)

	digest := pub.SelectedFileDigests[0].SHA256
	for _, bundleMatches := range []bool{true, false} {
		repo.traceBundle = bundleMatches
		result, err := s.TraceArtifactByDigest(t.Context(), principal, digest, "app")
		require.NoError(t, err)
		require.Len(t, result.Matches, 1)
		match := result.Matches[0]
		require.Equal(t, "bundle", match.ReleaseBundle.ID)
		require.Len(t, match.ChannelPublications, 1)
		require.Equal(t, pub.ID, match.ChannelPublications[0].ID)
		require.Empty(t, match.ChannelPublications[0].AckTokenHash)
		require.Empty(t, match.ChannelPublications[0].AckSecretRef)
		if bundleMatches {
			repo.bundle.PackageFiles = nil
		}
	}
}

type channelSoftwarePublishDeleteStub struct {
	publish func(context.Context, domainidentity.Principal, ChannelSoftwareUploadRequest, io.Reader) (ChannelSoftwareUploadReceipt, error)
	del     func(context.Context, domainidentity.Principal, string) error
}

func (s channelSoftwarePublishDeleteStub) PublishFile(ctx context.Context, p domainidentity.Principal, req ChannelSoftwareUploadRequest, r io.Reader) (ChannelSoftwareUploadReceipt, error) {
	return s.publish(ctx, p, req, r)
}

func (s channelSoftwarePublishDeleteStub) DeletePackage(ctx context.Context, p domainidentity.Principal, id string) error {
	return s.del(ctx, p, id)
}

type channelObjectStoreMapStub struct {
	mu      sync.Mutex
	objects map[string][]byte
	deleted []string
}

func (s *channelObjectStoreMapStub) Put(_ context.Context, _, key string, content io.Reader) (int64, string, error) {
	data, err := io.ReadAll(content)
	if err != nil {
		return 0, "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.objects == nil {
		s.objects = map[string][]byte{}
	}
	s.objects[key] = data
	return int64(len(data)), "", nil
}

func (s *channelObjectStoreMapStub) Open(_ context.Context, _, key string) (io.ReadCloser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, ok := s.objects[key]
	if !ok {
		return nil, apperrors.ErrNotFound
	}
	return io.NopCloser(strings.NewReader(string(data))), nil
}

func (s *channelObjectStoreMapStub) Delete(_ context.Context, _, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deleted = append(s.deleted, key)
	delete(s.objects, key)
	return nil
}

type channelAppHostingRevertStub struct {
	publish  func(context.Context, domainidentity.Principal, string, string, string, string, io.Reader) (ChannelAppHostingPublishReceipt, error)
	reverted []string
}

func (s *channelAppHostingRevertStub) PublishStaticBundle(ctx context.Context, p domainidentity.Principal, appID, fileName, version, notes string, content io.Reader) (ChannelAppHostingPublishReceipt, error) {
	return s.publish(ctx, p, appID, fileName, version, notes, content)
}

func (s *channelAppHostingRevertStub) RevertStaticRevision(_ context.Context, _ domainidentity.Principal, appID, revID, _ string) (string, error) {
	s.reverted = append(s.reverted, appID+":"+revID)
	return "rev-prev", nil
}

func TestWithdrawChannelPublicationSoftwareLibraryDeletesPackages(t *testing.T) {
	s, _, input := channelFixture(t, sohaapi.ArtifactPublishConfiguration{
		ChannelKind: "soha_software_library", SoftwareID: "desktop",
	}, nil)
	var deleted []string
	seq := 0
	s.SetChannelSoftwarePublisher(channelSoftwarePublishDeleteStub{
		publish: func(_ context.Context, _ domainidentity.Principal, req ChannelSoftwareUploadRequest, _ io.Reader) (ChannelSoftwareUploadReceipt, error) {
			seq++
			id := "pkg-" + strconv.Itoa(seq)
			return ChannelSoftwareUploadReceipt{PackageID: id, DownloadPath: "/dl/" + id, SHA256: channelDigest()}, nil
		},
		del: func(_ context.Context, _ domainidentity.Principal, id string) error {
			deleted = append(deleted, id)
			return nil
		},
	})
	principal := deliveryActionPrincipal()
	pub, err := s.PublishChannelArtifact(t.Context(), principal, input)
	require.NoError(t, err)
	withdrawn, err := s.WithdrawChannelPublication(t.Context(), principal, pub.ID, domaindelivery.ChannelWithdrawInput{Reason: "bad build"})
	require.NoError(t, err)
	require.Equal(t, "withdrawn", withdrawn.TargetEffectiveStatus)
	require.Equal(t, []string{"pkg-1"}, deleted)
	require.Equal(t, []string{"pkg-1"}, withdrawn.Metadata["withdrawnSoftwarePackageIds"])
}

func TestWithdrawChannelPublicationObjectStorageRollsBackOrDeletesLatest(t *testing.T) {
	s, repo, input := channelFixture(t, sohaapi.ArtifactPublishConfiguration{
		ChannelKind: "object_storage_or_apphosting", StoragePrefix: "apps/demo",
	}, nil)
	store := &channelObjectStoreMapStub{objects: map[string][]byte{}}
	s.SetArtifactObjectStorage(channelObjectOpenFunc(func(ctx context.Context, integration, key string) (io.ReadCloser, error) {
		if strings.HasPrefix(key, "apps/demo/") {
			return store.Open(ctx, integration, key)
		}
		return io.NopCloser(strings.NewReader(channelFixtureContent)), nil
	}))
	s.SetChannelObjectWriter(store)
	principal := deliveryActionPrincipal()

	v1Input := input
	v1Input.Version = "1.0.0"
	v1, err := s.PublishChannelArtifact(t.Context(), principal, v1Input)
	require.NoError(t, err)

	v2Input := input
	v2Input.Version = "2.0.0"
	v2, err := s.PublishChannelArtifact(t.Context(), principal, v2Input)
	require.NoError(t, err)

	// Withdrawing v2 deletes v2 manifest and rolls latest.json back to v1.
	withdrawnV2, err := s.WithdrawChannelPublication(t.Context(), principal, v2.ID, domaindelivery.ChannelWithdrawInput{})
	require.NoError(t, err)
	require.Equal(t, "withdrawn", withdrawnV2.TargetEffectiveStatus)
	require.Equal(t, "1.0.0", withdrawnV2.Metadata["latestRolledBackToVersion"])
	_, v2Exists := store.objects["apps/demo/versions/2.0.0/manifest.json"]
	require.False(t, v2Exists)
	require.Contains(t, string(store.objects["apps/demo/latest.json"]), `"version":"1.0.0"`)

	// Withdrawing v1 when no prior publication remains deletes latest.json too.
	withdrawnV1, err := s.WithdrawChannelPublication(t.Context(), principal, v1.ID, domaindelivery.ChannelWithdrawInput{})
	require.NoError(t, err)
	require.Equal(t, true, withdrawnV1.Metadata["latestObjectDeleted"])
	_, latestExists := store.objects["apps/demo/latest.json"]
	require.False(t, latestExists)
	require.Equal(t, "withdrawn", repo.rows[v1.ID].TargetEffectiveStatus)
}

func TestWithdrawChannelPublicationAppHostingRevertsRevision(t *testing.T) {
	s, repo, input := channelFixture(t, sohaapi.ArtifactPublishConfiguration{
		ChannelKind: "object_storage_or_apphosting", AppHostingAppID: "hosted-1",
	}, nil)
	repo.bundle.PackageFiles[0].Path = "dist/app.zip"
	repo.bundle.ManifestDigest = domaindelivery.ComputeManifestDigest(repo.bundle.PackageFiles)
	reverter := &channelAppHostingRevertStub{
		publish: func(context.Context, domainidentity.Principal, string, string, string, string, io.Reader) (ChannelAppHostingPublishReceipt, error) {
			return ChannelAppHostingPublishReceipt{RevisionID: "rev-2", PreviewURL: "https://app.example.test"}, nil
		},
	}
	s.SetChannelAppHostingPublisher(reverter)
	principal := deliveryActionPrincipal()
	pub, err := s.PublishChannelArtifact(t.Context(), principal, input)
	require.NoError(t, err)
	withdrawn, err := s.WithdrawChannelPublication(t.Context(), principal, pub.ID, domaindelivery.ChannelWithdrawInput{Reason: "rollback"})
	require.NoError(t, err)
	require.Equal(t, []string{"hosted-1:rev-2"}, reverter.reverted)
	require.Equal(t, "rev-prev", withdrawn.Metadata["revertedToRevisionId"])
}

func TestWithdrawChannelPublicationWebhookSendsSignedWithdrawEvent(t *testing.T) {
	s, _, input := channelFixture(t, sohaapi.ArtifactPublishConfiguration{
		ChannelKind: "controlled_webhook", WebhookURL: "https://hooks.example.com/publish",
		WithdrawWebhookURL: "https://hooks.example.com/withdraw", WebhookSecretRef: "key",
		AllowedWebhookHosts: []string{"hooks.example.com"},
	}, nil)
	setChannelTestSecret(s)
	var withdrawEvent, withdrawURL, withdrawSig string
	var withdrawBody []byte
	s.SetChannelHTTPClientFactory(channelHTTPFixture(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("X-Soha-Event") == "delivery.channel.withdraw" {
			withdrawEvent = req.Header.Get("X-Soha-Event")
			withdrawURL = req.URL.String()
			withdrawSig = req.Header.Get("X-Soha-Signature-256")
			withdrawBody, _ = io.ReadAll(req.Body)
			require.Equal(t, testChannelSignature("fixture-secret", req.Header.Get("X-Soha-Timestamp"), withdrawEvent, req.Header.Get("X-Soha-Publication-Id"), withdrawBody), withdrawSig)
		}
		return channelHTTPResponse(http.StatusOK), nil
	}))
	principal := deliveryActionPrincipal()
	pub, err := s.PublishChannelArtifact(t.Context(), principal, input)
	require.NoError(t, err)
	withdrawn, err := s.WithdrawChannelPublication(t.Context(), principal, pub.ID, domaindelivery.ChannelWithdrawInput{Reason: "superseded"})
	require.NoError(t, err)
	require.Equal(t, "delivery.channel.withdraw", withdrawEvent)
	require.Equal(t, "https://hooks.example.com/withdraw", withdrawURL)
	require.NotEmpty(t, withdrawSig)
	require.Contains(t, string(withdrawBody), `"reason":"superseded"`)
	require.Equal(t, true, withdrawn.Metadata["withdrawWebhookDispatched"])
}

func channelDigest() string {
	sum := sha256.Sum256([]byte(channelFixtureContent))
	return "sha256:" + hex.EncodeToString(sum[:])
}
