package execution

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"strings"
	"testing"
	"time"

	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainsecret "github.com/opensoha/soha/internal/domain/secret"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type b3UploadRepo struct {
	*uploadTicketRepoFake
}

func (r *b3UploadRepo) ListUploadTicketsByTask(ctx context.Context, taskID string, attempt int) ([]domaindelivery.ArtifactUploadTicket, error) {
	ticket, err := r.GetUploadTicket(ctx, r.ticket.ID)
	if err != nil || ticket.ExecutionTaskID != taskID || ticket.ExecutionAttempt != attempt {
		return nil, err
	}
	return []domaindelivery.ArtifactUploadTicket{ticket}, nil
}

func (r *b3UploadRepo) RecordUploadTicketPart(ctx context.Context, id string, part domaindelivery.ArtifactUploadPart) (domaindelivery.ArtifactUploadTicket, error) {
	ticket, err := r.GetUploadTicket(ctx, id)
	if err != nil {
		return ticket, err
	}
	ticket.UploadedParts = append(ticket.UploadedParts, part)
	return r.CreateUploadTicket(ctx, ticket)
}

func newB3ArtifactService() (*Service, *b3UploadRepo) {
	s, base := newUploadTicketTestService()
	repo := &b3UploadRepo{base}
	task := base.tasks["task"]
	task.TaskKind, task.AttemptCount = "build", 2
	task.Payload = map[string]any{
		"outputKind": "app_package",
		"artifactUploadPlan": map[string]any{
			"outputPaths": []string{"dist/*.dmg"}, "storageIntegrationId": "store", "maxTotalBytes": 32,
			"requiredMetadataKeys": []string{"channel"},
		},
	}
	repo.tasks["task"] = task
	repo.bundles["bundle"] = domaindelivery.ReleaseBundle{ID: "bundle", Status: "building"}
	s.SetUploadTicketRepository(repo)
	return s, repo
}

func TestPackageBuildRejectsForgedCompletionAndPromotesVerifiedManifest(t *testing.T) {
	for _, name := range []string{"verified", "artifact fallback", "missing callback files", "traversal in secondary list", "absolute path", "out of plan", "unuploaded file", "forged digest", "forged size", "missing metadata", "previous attempt", "wrong storage", "missing ticket lister"} {
		t.Run(name, func(t *testing.T) {
			s, repo := newB3ArtifactService()
			digest := uploadTokenHash("package")
			repo.ticket = domaindelivery.ArtifactUploadTicket{
				ID: "ticket", ExecutionTaskID: "task", ExecutionAttempt: 2, ReleaseBundleID: "bundle", Status: "completed",
				ArtifactKind: "package_file", RelativePath: "dist/app.dmg", SHA256: digest, SizeBytes: 7,
				StorageKey: "actual-object", StorageIntegrationID: "store", ArtifactID: "actual-artifact", ContentType: "application/octet-stream",
				FileMetadata: map[string]string{"platform": "darwin", "arch": "arm64", "channel": "stable"},
			}
			report := map[string]any{
				"path": "dist/app.dmg", "sha256": "sha256:" + digest, "sizeBytes": 7,
				"artifactId": "fake-artifact", "storageKey": "fake-object", "arch": "fake-arch", "appVersion": "1.0.0",
			}
			payload := map[string]any{"packageFiles": []any{report}, "manifestDigest": "forged"}
			mutateB3BuildReport(name, s, repo, payload, report)
			task, err := s.RecordCallback(t.Context(), domaindelivery.ExecutionCallbackInput{CallbackToken: "callback", Status: "completed", Payload: payload})
			if err != nil {
				t.Fatal(err)
			}
			checkB3BuildCompletion(t, name, task, repo.bundles["bundle"])
		})
	}
}

func mutateB3BuildReport(name string, s *Service, repo *b3UploadRepo, payload, report map[string]any) {
	switch name {
	case "artifact fallback":
		payload["workspaceArtifacts"] = payload["packageFiles"]
		delete(payload, "packageFiles")
	case "missing callback files":
		delete(payload, "packageFiles")
	case "traversal in secondary list":
		traversal := maps.Clone(report)
		traversal["path"] = "dist/../app.dmg"
		payload["artifacts"] = []any{traversal}
	case "absolute path":
		report["path"] = "/dist/app.dmg"
	case "out of plan":
		report["path"] = "bin/app.dmg"
	case "unuploaded file":
		report["path"] = "dist/unuploaded.dmg"
	case "forged digest":
		report["sha256"] = strings.Repeat("0", 64)
	case "forged size":
		report["sizeBytes"] = 8
	case "missing metadata":
		delete(report, "appVersion")
	case "previous attempt":
		repo.ticket.ExecutionAttempt--
	case "wrong storage":
		repo.ticket.StorageIntegrationID = "other"
	case "missing ticket lister":
		s.SetUploadTicketRepository(repo.uploadTicketRepoFake)
	}
}

func checkB3BuildCompletion(t *testing.T, name string, task domaindelivery.ExecutionTask, bundle domaindelivery.ReleaseBundle) {
	t.Helper()
	if name != "verified" && name != "artifact fallback" {
		if task.Status != "failed" || task.FinishedAt == nil || task.Result["failureReason"] != "invalid_artifact" || bundle.Status != "failed" || bundle.ManifestDigest != "" {
			t.Fatalf("forged callback produced task %+v and bundle %+v", task, bundle)
		}
		return
	}
	if task.Status != "completed" || bundle.Status != "ready" || len(bundle.PackageFiles) != 1 ||
		bundle.ArtifactDigest != bundle.ManifestDigest || bundle.ManifestDigest != domaindelivery.ComputeManifestDigest(bundle.PackageFiles) {
		t.Fatalf("completion produced task %+v and bundle %+v", task, bundle)
	}
	file := bundle.PackageFiles[0]
	if file.ArtifactID != "actual-artifact" || file.StorageKey != "actual-object" || file.Arch != "arm64" || file.AppVersion != "1.0.0" {
		t.Fatalf("manifest file = %+v", file)
	}
	if err := ValidateCompletedBuildResult(task); err != nil {
		t.Fatal(err)
	}
	task.Result["manifestDigest"] = "sha256:" + strings.Repeat("0", 64)
	if err := ValidateCompletedBuildResult(task); err == nil {
		t.Fatal("mismatched manifest digest was accepted")
	}
}

func TestBuildUploadPlanPinsPathsStorageAndSize(t *testing.T) {
	s, _ := newB3ArtifactService()
	for _, opts := range []UploadTicketOptions{
		{RelativePath: "dist/../app.dmg"},
		{RelativePath: "dist/app.zip"},
		{RelativePath: "dist/app.dmg", StorageIntegrationID: "other"},
		{RelativePath: "dist/app.dmg", MaxBytes: 33},
		{RelativePath: "dist/app.dmg", UploadMode: "chunked", ExpectedPartCount: 1001},
	} {
		opts.ArtifactKind = "package_file"
		if _, err := s.IssueUploadTicketWithOptions(t.Context(), "task", "callback", opts); !errors.Is(err, apperrors.ErrInvalidArgument) {
			t.Errorf("options %+v: error = %v", opts, err)
		}
	}
	ticket, err := s.IssueUploadTicketForTask(t.Context(), "task", "callback", "package_file", "dist/app.dmg", "", 0)
	if err != nil || ticket.StorageIntegrationID != "store" || ticket.MaxBytes != 32 || ticket.UploadMode != "single" {
		t.Fatalf("issued %+v, err = %v", ticket, err)
	}
}

type b3MemoryStore struct {
	objects map[string]string
	opened  bool
	opens   int
}

func (s *b3MemoryStore) Put(_ context.Context, integration, key string, reader io.Reader) (int64, string, error) {
	var data strings.Builder
	size, err := io.Copy(&data, reader)
	if err == nil {
		s.objects[integration+"/"+key] = data.String()
	}
	return size, uploadTokenHash(data.String()), err
}

func (s *b3MemoryStore) Delete(_ context.Context, integration, key string) error {
	delete(s.objects, integration+"/"+key)
	return nil
}

func (s *b3MemoryStore) Open(_ context.Context, integration, key string) (io.ReadCloser, error) {
	if s.opened {
		return nil, errors.New("previous staging reader was still open")
	}
	object, ok := s.objects[integration+"/"+key]
	if !ok {
		return nil, fmt.Errorf("test object not found")
	}
	s.opened = true
	s.opens++
	return b3PartBody{strings.NewReader(object), s}, nil
}

type b3PartBody struct {
	io.Reader
	store *b3MemoryStore
}

func (b b3PartBody) Close() error {
	b.store.opened = false
	return nil
}

func TestChunkedUploadAssemblesVerifiedPartsAndRemovesStaging(t *testing.T) {
	s, repo := newB3ArtifactService()
	store := &b3MemoryStore{objects: map[string]string{}}
	s.SetUploadTicketStorage(store)
	ticket, err := s.IssueUploadTicketWithOptions(t.Context(), "task", "callback", UploadTicketOptions{
		ArtifactKind: "package_file", RelativePath: "dist/app.dmg", UploadMode: "chunked", ExpectedPartCount: 2, MaxBytes: 6,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CompleteUploadTicket(t.Context(), ticket.ID, ticket.UploadToken, strings.NewReader("ignored")); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("chunked ticket completed via single PUT: %v", err)
	}
	upload := func(number int, content string) error {
		_, err := s.UploadTicketPart(t.Context(), ticket.ID, ticket.UploadToken, number, strings.NewReader(content))
		return err
	}
	if err := upload(2, "def"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CompleteChunkedUploadTicket(t.Context(), ticket.ID, ticket.UploadToken); !errors.Is(err, apperrors.ErrInvalidArgument) || len(store.objects) != 1 {
		t.Fatalf("sparse upload complete = %v, objects = %v", err, store.objects)
	}
	if err := upload(2, "new"); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("part replacement error = %v", err)
	}
	if err := upload(1, "long"); !errors.Is(err, apperrors.ErrInvalidArgument) || len(store.objects) != 1 {
		t.Fatalf("oversized upload = %v, objects = %v", err, store.objects)
	}
	if err := upload(1, "abc"); err != nil {
		t.Fatal(err)
	}
	completed, artifact, err := s.CompleteChunkedUploadTicket(t.Context(), ticket.ID, ticket.UploadToken)
	if err != nil || completed.SHA256 != uploadTokenHash("abcdef") || completed.SizeBytes != 6 || artifact.ID != completed.ArtifactID ||
		artifact.Metadata["storageIntegrationId"] != "store" || len(repo.artifacts) != 1 {
		t.Fatalf("completed = %+v, artifact = %+v, err = %v", completed, artifact, err)
	}
	if store.opened || store.opens != 2 || len(store.objects) != 1 || store.objects["store/"+completed.StorageKey] != "abcdef" {
		t.Fatalf("objects = %+v, open = %v, opens = %d", store.objects, store.opened, store.opens)
	}
}

func TestSingleBuildUploadRejectsEmptyAndOverflow(t *testing.T) {
	for _, content := range []string{"", "too many"} {
		s, repo := newB3ArtifactService()
		store := &b3MemoryStore{objects: map[string]string{}}
		s.SetUploadTicketStorage(store)
		ticket, err := s.IssueUploadTicketForTask(t.Context(), "task", "callback", "package_file", "dist/app.dmg", "", 4)
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = s.CompleteUploadTicket(t.Context(), ticket.ID, ticket.UploadToken, strings.NewReader(content))
		if !errors.Is(err, apperrors.ErrInvalidArgument) || len(repo.artifacts) != 0 || len(store.objects) != 0 {
			t.Fatalf("content = %q, error = %v, objects = %v", content, err, store.objects)
		}
	}
}

type b3UnavailableStorage struct{}

func (b3UnavailableStorage) Put(_ context.Context, _, _ string, body io.Reader) (int64, string, error) {
	_, _ = io.CopyN(io.Discard, body, 2)
	return 0, "", apperrors.ErrServiceUnavailable
}

func TestTestReportFallsBackAfterStorageReadsPrefix(t *testing.T) {
	s, _ := newUploadTicketTestService()
	s.SetUploadTicketStorage(b3UnavailableStorage{})
	ticket := issueUploadTicketFixture(t, s, 4)
	completed, artifact, err := s.CompleteUploadTicket(t.Context(), ticket.ID, ticket.UploadToken, strings.NewReader("data"))
	if err != nil || completed.StorageKey != "" || completed.SHA256 != uploadTokenHash("data") || artifact.Metadata["content"] != "data" {
		t.Fatalf("completed = %+v, artifact = %+v, err = %v", completed, artifact, err)
	}
}

type b3RunnerClaimRepo struct {
	*executionRepoFake
	trusted       bool
	trustedLabels map[string]string
}

func (r *b3RunnerClaimRepo) ClaimExecutionTaskWithTrust(_ context.Context, _ []string, _, _ string, _ map[string]string, trusted bool, labels map[string]string) (domaindelivery.ExecutionTask, error) {
	r.trusted, r.trustedLabels = trusted, labels
	return r.tasks["task"], nil
}

type b3IdentityReader struct {
	identity domaindelivery.RunnerIdentity
	err      error
}

func (r b3IdentityReader) GetRunnerIdentityByAgentID(context.Context, string) (domaindelivery.RunnerIdentity, error) {
	return r.identity, r.err
}

type b3LeaseIssuer struct{ issued int }

func (s *b3LeaseIssuer) IssueLease(context.Context, domainidentity.Principal, []domainsecret.Reference, domainsecret.Target, string, string, string) (*domainsecret.LeaseGrant, error) {
	s.issued++
	return &domainsecret.LeaseGrant{ID: "lease", ExpiresAt: time.Now().Add(time.Minute)}, nil
}

func (*b3LeaseIssuer) RevokeSubjectLeases(context.Context, string, string) error { return nil }

func TestTrustedRunnerClaimDoesNotUseSelfLabelsForLeases(t *testing.T) {
	for _, tc := range []struct {
		name                                string
		required, enabled, allowed, missing bool
		registeredArch                      string
		wantLease                           bool
	}{
		{name: "unregistered spoof", required: true, missing: true},
		{name: "disabled identity", enabled: false, allowed: true},
		{name: "registered without lease permission", enabled: true},
		{name: "registered label mismatch", required: true, enabled: true, allowed: true, registeredArch: "amd64"},
		{name: "registered trusted", required: true, enabled: true, allowed: true, registeredArch: "arm64", wantLease: true},
		{name: "legacy non-trusted", missing: true, wantLease: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &b3RunnerClaimRepo{executionRepoFake: newExecutionRepoFake()}
			repo.tasks["task"] = domaindelivery.ExecutionTask{
				ID: "task", Status: "dispatching", CallbackToken: "callback", Payload: map[string]any{"requireTrustedRunner": tc.required},
				RequiredRunnerLabels: map[string]string{"arch": "arm64"}, SecretRefs: []domainsecret.Reference{{Alias: "SIGNING_KEY"}},
			}
			s := New(repo, nil, nil, nil, "", "", "", "", 0, "", nil)
			reader := b3IdentityReader{identity: domaindelivery.RunnerIdentity{
				Enabled: tc.enabled, AllowSecretLease: tc.allowed, TrustedLabels: map[string]string{"arch": tc.registeredArch},
			}}
			if tc.missing {
				reader.err = apperrors.ErrNotFound
			}
			s.SetRunnerIdentityReader(reader)
			issuer := &b3LeaseIssuer{}
			s.SetSecretLeaseService(issuer)
			task, err := s.ClaimExecutionTaskWithLabels(t.Context(), []string{"runner"}, "runner", "", map[string]string{"arch": "arm64"})
			if tc.wantLease {
				if err != nil || issuer.issued != 1 || task.SecretLease == nil {
					t.Fatalf("claim = %+v, issued = %d, err = %v", task, issuer.issued, err)
				}
			} else if !errors.Is(err, apperrors.ErrAccessDenied) || issuer.issued != 0 {
				t.Fatalf("unauthorized runner issued = %d, err = %v", issuer.issued, err)
			}
			if repo.trusted != (!tc.missing && tc.enabled && tc.allowed) || (repo.trusted && repo.trustedLabels["arch"] != tc.registeredArch) {
				t.Fatalf("claim trust = %v, labels = %v", repo.trusted, repo.trustedLabels)
			}
		})
	}
}
