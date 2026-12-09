package delivery

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func TestClaimExecutionTaskWithTrustUsesRegisteredLabels(t *testing.T) {
	for _, trusted := range []bool{false, true} {
		db, mock := newDeliverySQLMock(t)
		mock.ExpectBegin()
		mock.ExpectQuery(`(?s)COALESCE\(payload->>'requireTrustedRunner', 'false'\) <> 'true'.*required_runner_labels <@ \$6::jsonb.*OR \(COALESCE\(payload->>'requireTrustedRunner', 'false'\) = 'true' AND \$7::boolean.*required_runner_labels <@ \$8::jsonb.*FOR UPDATE SKIP LOCKED`).
			WithArgs("build_runner", "outpost_runtime.", "proxy_deployment.", "radius_deployment.", "runner", `{"arch":"amd64"}`, trusted, `{"arch":"arm64"}`).
			WillReturnRows(sqlmock.NewRows([]string{"id"}))
		mock.ExpectRollback()
		_, err := New(db).ClaimExecutionTaskWithTrust(t.Context(), []string{"build_runner"}, "runner", "", map[string]string{"arch": "amd64"}, trusted, map[string]string{"arch": "arm64"})
		if !errors.Is(err, ErrNotFound) {
			t.Fatal(err)
		}
		checkB3Mock(t, mock)
	}
}

func TestReleaseBundlePackageManifestPersistenceAndTrace(t *testing.T) {
	db, mock := newDeliverySQLMock(t)
	repo := New(db)
	ctx := t.Context()
	now := time.Now().UTC()
	digest := "sha256:" + strings.Repeat("a", 64)
	files := `[{"artifactId":"artifact","path":"app.zip","sha256":"` + digest + `","sizeBytes":5,"storageKey":"object"}]`
	bundle := domaindelivery.ReleaseBundle{
		ID: "bundle", ApplicationID: "app", Version: "v1", SourceType: "build", Status: "ready",
		ArtifactKind: "file_artifact", ArtifactDigest: digest, ManifestDigest: digest, SignatureStatus: "verified",
		SignatureKeyID: "key", SignaturePayload: "signature", Metadata: map[string]any{},
		PackageFiles: []domaindelivery.BundlePackageFile{{ArtifactID: "artifact", Path: "app.zip", SHA256: digest, SizeBytes: 5, StorageKey: "object"}},
		CreatedAt:    now, UpdatedAt: now,
	}
	mock.ExpectExec(`INSERT INTO release_bundles.*artifact_kind, manifest_digest, package_files, signature_status, signature_key_id, signature_payload`).
		WithArgs("bundle", "app", nil, "v1", "build", "ready", nil, digest, "{}", now, now,
			"file_artifact", digest, files, "verified", "key", "signature").
		WillReturnResult(sqlmock.NewResult(0, 1))
	if _, err := repo.CreateReleaseBundle(ctx, bundle); err != nil {
		t.Fatal(err)
	}
	mock.ExpectExec(`(?s)UPDATE release_bundles.*artifact_kind = \$6, manifest_digest = \$7, package_files = \$8::jsonb.*WHERE id = \$12`).
		WithArgs("ready", nil, digest, "{}", now, "file_artifact", digest, files, "verified", "key", "signature", "bundle").
		WillReturnResult(sqlmock.NewResult(0, 1))
	if _, err := repo.UpdateReleaseBundle(ctx, bundle); err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`(?s)FROM release_bundles.*WHERE artifact_kind = \$1 AND manifest_digest = \$2`).
		WithArgs("file_artifact", digest, 50, 0).
		WillReturnRows(sqlmock.NewRows(b3ColumnNames(releaseBundleColumns)))
	if _, err := repo.ListReleaseBundles(ctx, domaindelivery.ReleaseBundleFilter{ArtifactKind: "file_artifact", ManifestDigest: digest}); err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`(?s)FROM release_bundles\s+WHERE \(manifest_digest = \$1 OR artifact_digest = \$2 OR package_files @> \$3::jsonb\) AND application_id = \$4`).
		WithArgs(digest, digest, `[{"sha256":"`+digest+`"}]`, "app", 8).
		WillReturnRows(sqlmock.NewRows(b3ColumnNames(releaseBundleColumns)).AddRow("bundle", "app", nil, "v1", "build", "ready", nil, digest,
			`{}`, now, now, "file_artifact", digest, files, "verified", "key", "signature"))
	matches, err := repo.ListReleaseBundlesByFileDigest(ctx, digest, "app", 8)
	if err != nil || len(matches) != 1 || matches[0].SignaturePayload != "signature" ||
		len(matches[0].PackageFiles) != 1 || matches[0].PackageFiles[0].StorageKey != "object" {
		t.Fatalf("bundle trace = %+v, err = %v", matches, err)
	}
	checkB3Mock(t, mock)
}

func TestArtifactAndDeliveryPlanLookups(t *testing.T) {
	db, mock := newDeliverySQLMock(t)
	repo := New(db)
	mock.ExpectQuery(`FROM execution_artifacts WHERE digest = \$1`).WithArgs("sha256:example", 100).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	if _, err := repo.ListArtifacts(t.Context(), domaindelivery.ArtifactFilter{Digest: "sha256:example"}); err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`FROM execution_artifacts WHERE id = \$1`).WithArgs("missing").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	if _, err := repo.GetExecutionArtifact(t.Context(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing artifact error = %v", err)
	}
	mock.ExpectQuery(`FROM delivery_plans WHERE release_bundle_id = \$1`).WithArgs("bundle").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	if _, err := repo.ListDeliveryPlansByBundle(t.Context(), "bundle"); err != nil {
		t.Fatal(err)
	}
	checkB3Mock(t, mock)
}

func TestUpdateReleaseBundleSignatureGuardsReadyDigestAndPreservesConcurrentFields(t *testing.T) {
	db, mock := newDeliverySQLMock(t)
	repo := New(db)
	now := time.Now().UTC()
	digest := "sha256:" + strings.Repeat("a", 64)
	bundle := domaindelivery.ReleaseBundle{
		ID: "bundle", ManifestDigest: digest, SignatureStatus: "verified", SignatureKeyID: "key", SignaturePayload: "signature",
		Metadata: map[string]any{"old": true},
	}
	query := regexp.QuoteMeta("UPDATE release_bundles SET signature_status = $1, signature_key_id = $2, signature_payload = $3, updated_at = clock_timestamp() WHERE id = $4 AND status = 'ready' AND COALESCE(NULLIF(btrim(manifest_digest), ''), btrim(artifact_digest)) = $5 RETURNING")
	expect := func() *sqlmock.ExpectedQuery {
		return mock.ExpectQuery(query).WithArgs("verified", "key", "signature", "bundle", digest)
	}
	rows := func() *sqlmock.Rows { return sqlmock.NewRows(b3ColumnNames(releaseBundleColumns)) }
	expect().WillReturnRows(rows().AddRow("bundle", "app", nil, "v2", "build", "ready", nil, digest,
		`{"concurrent":true}`, now, now, "file_artifact", digest, "[]", "verified", "key", "signature"))
	updated, err := repo.UpdateReleaseBundleSignature(t.Context(), bundle)
	if err != nil || updated.Version != "v2" || updated.Metadata["concurrent"] != true {
		t.Fatalf("updated bundle = %+v, err = %v", updated, err)
	}
	expect().WillReturnRows(rows())
	if _, err := repo.UpdateReleaseBundleSignature(t.Context(), bundle); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("stale signature update error = %v", err)
	}
	checkB3Mock(t, mock)
}

func TestRecordAndListUploadTicketParts(t *testing.T) {
	db, mock := newDeliverySQLMock(t)
	repo := New(db)
	ctx := t.Context()
	now := time.Now().UTC()
	parts := []domaindelivery.ArtifactUploadPart{{PartNumber: 2, SHA256: strings.Repeat("a", 64), SizeBytes: 5, StorageKey: "part", UploadedAt: now}}
	encoded, err := json.Marshal(parts)
	if err != nil {
		t.Fatal(err)
	}
	rows := func(recorded string) *sqlmock.Rows {
		return sqlmock.NewRows(b3ColumnNames(uploadTicketColumns)).AddRow("ticket", "task", 2, "bundle", "package_file", "app.zip",
			"application/zip", 8, "hash", "issued", "", "", 0, "", now.Add(time.Minute), nil, now,
			"object-store", "chunked", 2, recorded, `{"platform":"darwin"}`)
	}
	mock.ExpectBegin()
	mock.ExpectQuery(`FROM delivery_artifact_upload_tickets WHERE id = \$1 FOR UPDATE`).WithArgs("ticket").WillReturnRows(rows("[]"))
	mock.ExpectExec(`UPDATE delivery_artifact_upload_tickets SET uploaded_parts = \$1::jsonb WHERE id = \$2`).
		WithArgs(string(encoded), "ticket").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	got, err := repo.RecordUploadTicketPart(ctx, "ticket", parts[0])
	if err != nil || len(got.UploadedParts) != 1 || got.UploadedParts[0].PartNumber != 2 {
		t.Fatalf("recorded = %+v, err = %v", got, err)
	}
	mock.ExpectQuery(`FROM delivery_artifact_upload_tickets WHERE execution_task_id = \$1 AND execution_attempt = \$2`).
		WithArgs("task", 2).WillReturnRows(rows(string(encoded)))
	list, err := repo.ListUploadTicketsByTask(ctx, "task", 2)
	if err != nil || len(list) != 1 || list[0].StorageIntegrationID != "object-store" || list[0].FileMetadata["platform"] != "darwin" ||
		len(list[0].UploadedParts) != 1 || list[0].UploadedParts[0].SHA256 != parts[0].SHA256 {
		t.Fatalf("tickets = %+v, err = %v", list, err)
	}
	checkB3Mock(t, mock)
}

func TestDeliverySigningKeyRepository(t *testing.T) {
	db, mock := newDeliverySQLMock(t)
	repo := New(db)
	now := time.Now().UTC()
	key := domaindelivery.SigningKey{ID: "id", KeyID: "key", Name: "Key", Algorithm: "ed25519", PublicKeyPEM: "PEM", ApplicationID: "app", Enabled: true, CreatedBy: "user", CreatedAt: now, UpdatedAt: now}
	rows := func() *sqlmock.Rows {
		return sqlmock.NewRows(b3ColumnNames(signingKeyColumns)).AddRow("id", "key", "Key", "ed25519", "PEM", "app", true, "user", now, now)
	}
	mock.ExpectExec(`INSERT INTO delivery_signing_keys.*ON CONFLICT \(key_id\) DO NOTHING`).
		WithArgs("id", "key", "Key", "ed25519", "PEM", "app", true, "user", now, now).
		WillReturnResult(sqlmock.NewResult(0, 1))
	if created, err := repo.CreateSigningKey(t.Context(), key); err != nil || created != key {
		t.Fatalf("create = %+v, err = %v", created, err)
	}
	mock.ExpectQuery(`FROM delivery_signing_keys WHERE application_id IN \('', \$1\) ORDER BY key_id`).
		WithArgs("app").WillReturnRows(rows())
	if got, err := repo.ListSigningKeys(t.Context(), "app"); err != nil || len(got) != 1 || got[0] != key {
		t.Fatalf("list = %+v, err = %v", got, err)
	}
	mock.ExpectQuery(`FROM delivery_signing_keys WHERE key_id = \$1`).WithArgs("key").WillReturnRows(rows())
	if got, err := repo.GetSigningKeyByKeyID(t.Context(), "key"); err != nil || got != key {
		t.Fatalf("get = %+v, err = %v", got, err)
	}
	mock.ExpectExec(`DELETE FROM delivery_signing_keys WHERE key_id = \$1`).WithArgs("key").WillReturnResult(sqlmock.NewResult(0, 0))
	if err := repo.DeleteSigningKey(t.Context(), "key"); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("delete error = %v", err)
	}
	checkB3Mock(t, mock)
}

func TestDeliveryRunnerIdentityUpsertPreservesCreation(t *testing.T) {
	db, mock := newDeliverySQLMock(t)
	repo := New(db)
	now := time.Now().UTC()
	old := now.Add(-time.Hour)
	labels, purposes := `{"arch":"arm64"}`, `["build"]`
	item := domaindelivery.RunnerIdentity{
		ID: "new-id", AgentID: "runner", DisplayName: "Runner", TrustedLabels: map[string]string{"arch": "arm64"},
		AllowSecretLease: true, AllowedSecretPurposes: []string{"build"}, Enabled: true, CreatedBy: "editor", UpdatedBy: "editor",
		CreatedAt: now, UpdatedAt: now,
	}
	rows := func() *sqlmock.Rows {
		return sqlmock.NewRows(b3ColumnNames(runnerIdentityColumns)).
			AddRow("old-id", "runner", "Runner", labels, true, purposes, true, "", "author", "editor", old, now)
	}
	mock.ExpectQuery(`(?s)INSERT INTO delivery_runner_identities.*ON CONFLICT \(agent_id\) DO UPDATE.*RETURNING `+regexp.QuoteMeta(runnerIdentityColumns)).
		WithArgs("new-id", "runner", "Runner", labels, true, purposes, true, "", "editor", "editor", now, now).
		WillReturnRows(rows())
	got, err := repo.UpsertRunnerIdentity(t.Context(), item)
	if err != nil || got.ID != "old-id" || got.CreatedBy != "author" || got.UpdatedBy != "editor" || got.TrustedLabels["arch"] != "arm64" {
		t.Fatalf("upsert = %+v, err = %v", got, err)
	}
	mock.ExpectQuery(`FROM delivery_runner_identities WHERE agent_id = \$1`).WithArgs("runner").WillReturnRows(rows())
	if got, err := repo.GetRunnerIdentityByAgentID(t.Context(), "runner"); err != nil || !got.AllowSecretLease {
		t.Fatalf("get = %+v, err = %v", got, err)
	}
	mock.ExpectQuery(`FROM delivery_runner_identities ORDER BY agent_id`).WillReturnRows(rows())
	if got, err := repo.ListRunnerIdentities(t.Context()); err != nil || len(got) != 1 || got[0].AgentID != "runner" {
		t.Fatalf("list = %+v, err = %v", got, err)
	}
	mock.ExpectExec(`DELETE FROM delivery_runner_identities WHERE agent_id = \$1`).WithArgs("runner").WillReturnResult(sqlmock.NewResult(0, 1))
	if err := repo.DeleteRunnerIdentity(t.Context(), "runner"); err != nil {
		t.Fatal(err)
	}
	checkB3Mock(t, mock)
}

func b3ColumnNames(columns string) []string {
	return strings.Fields(strings.ReplaceAll(columns, ",", ""))
}

func checkB3Mock(t *testing.T, mock sqlmock.Sqlmock) {
	t.Helper()
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
