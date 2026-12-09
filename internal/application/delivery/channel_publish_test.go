package delivery

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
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

func (r *channelRepoFake) ListChannelPublications(context.Context, domaindelivery.ChannelPublicationFilter) ([]domaindelivery.ChannelPublication, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var pubs []domaindelivery.ChannelPublication
	for _, pub := range r.rows {
		pubs = append(pubs, pub)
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
		require.Equal(t, "source", integration)
		require.Equal(t, "objects/package", key)
		return io.NopCloser(strings.NewReader(channelFixtureContent)), nil
	}))
	return s, repo, domaindelivery.ChannelPublishInput{
		ApplicationID: "app", ApplicationEnvironmentID: "binding", ServiceID: "service", ReleaseBundleID: "bundle", ReleaseNotes: "notes",
	}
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
			repo.plans = []domaindelivery.DeliveryPlan{{
				ID: "approved", ApplicationID: "app", ApplicationEnvironmentID: "binding", ReleaseBundleID: "bundle",
				RequiresApproval: true, Impact: map[string]any{"approval": []any{map[string]any{"status": "approved"}}},
			}}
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
			cfg := sohaapi.ArtifactPublishConfiguration{ChannelKind: "controlled_webhook", WebhookURL: "https://" + host, AllowPrivateNetwork: true}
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
		require.Equal(t, testChannelSignature(secret, data), req.Header.Get("X-Soha-Signature-256"))
		require.Equal(t, "pending", repo.rows[sent.PublicationID].TargetEffectiveStatus)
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

	ack := domaindelivery.ChannelAckInput{Status: " published_visible ", ExternalReferenceID: "receipt"}
	rawBody, err := json.Marshal(ack)
	require.NoError(t, err)
	signature := testChannelSignature(secret, rawBody)
	for _, attempt := range []struct{ token, sig string }{
		{"bad", signature}, {sent.AckToken, ""}, {sent.AckToken, testChannelSignature(secret, []byte("other"))},
	} {
		_, err := s.AcknowledgeChannelPublication(t.Context(), pub.ID, attempt.token, attempt.sig, rawBody, ack)
		require.ErrorIs(t, err, apperrors.ErrUnauthorized)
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

func testChannelSignature(secret string, data []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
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
	for _, ref := range []string{"", "missing"} {
		t.Run("secret "+ref, func(t *testing.T) {
			s, _, input := channelFixture(t, sohaapi.ArtifactPublishConfiguration{
				ChannelKind: "controlled_webhook", WebhookURL: "https://hooks.example.com", WebhookSecretRef: ref,
			}, nil)
			var calls int
			s.SetChannelHTTPClientFactory(channelHTTPFixture(func(req *http.Request) (*http.Response, error) {
				calls++
				require.Equal(t, "hooks.example.com", req.URL.Hostname())
				res := channelHTTPResponse(http.StatusTemporaryRedirect)
				res.Header = http.Header{"Location": []string{"https://127.0.0.1/"}}
				return res, nil
			}))
			pub, err := s.PublishChannelArtifact(t.Context(), deliveryActionPrincipal(), input)
			require.ErrorIs(t, err, apperrors.ErrServiceUnavailable)
			require.Equal(t, "failed", pub.ExecutionStatus)
			require.NotContains(t, pub.ErrorMessage, "private upstream response")
			if ref == "" {
				require.Equal(t, 1, calls)
				require.ErrorContains(t, err, "307")
			} else {
				require.Zero(t, calls)
				require.ErrorContains(t, err, "signing secret is unavailable")
			}
		})
	}
}

func TestChannelReprobeUpdatesOnlyPendingPublication(t *testing.T) {
	s, repo, input := channelFixture(t, sohaapi.ArtifactPublishConfiguration{
		ChannelKind: "controlled_webhook", WebhookURL: "https://hooks.example.com/publish", ProbeURL: "https://hooks.example.com/probe",
	}, nil)
	probeCode := http.StatusNotFound
	s.SetChannelHTTPClientFactory(channelHTTPFixture(func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodPost {
			return channelHTTPResponse(http.StatusAccepted), nil
		}
		require.Equal(t, http.MethodGet, req.Method)
		require.Equal(t, "/probe", req.URL.Path)
		return channelHTTPResponse(probeCode), nil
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
	probe, err = s.ReprobeChannelPublication(t.Context(), principal, pub.ID)
	require.NoError(t, err)
	requireVisibleChannel(t, probe)
	require.Empty(t, probe.ErrorMessage)
	require.Empty(t, probe.AckTokenHash)
}

func TestChannelWithdrawFencesAnInFlightReprobe(t *testing.T) {
	s, repo, input := channelFixture(t, sohaapi.ArtifactPublishConfiguration{
		ChannelKind: "controlled_webhook", WebhookURL: "https://hooks.example.com", ProbeURL: "https://hooks.example.com/probe",
	}, nil)
	started := make(chan struct{})
	done := make(chan struct{})
	var cleanup sync.Once
	releaseProbe := func() { cleanup.Do(func() { close(done) }) }
	t.Cleanup(releaseProbe)
	s.SetChannelHTTPClientFactory(channelHTTPFixture(func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodGet {
			close(started)
			<-done
		}
		return channelHTTPResponse(http.StatusOK), nil
	}))
	principal := deliveryActionPrincipal()
	pub, err := s.PublishChannelArtifact(t.Context(), principal, input)
	require.NoError(t, err)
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
