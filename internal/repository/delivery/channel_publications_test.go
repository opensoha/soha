package delivery

import (
	"database/sql/driver"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/stretchr/testify/require"
)

func TestChannelPublicationRepositoryPersistence(t *testing.T) {
	db, mock := newDeliverySQLMock(t)
	repo := New(db)
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	digest := "sha256:" + strings.Repeat("a", 64)
	encodedFiles := `[{"artifactId":"artifact","path":"app.dmg","platform":"darwin","arch":"arm64","sha256":"` + digest + `","sizeBytes":64}]`
	insertArgs := []driver.Value{
		"pub", "app", "binding", "service", "target", "bundle", "plan", "build", "controlled_webhook", "stable", "Stable", "v1",
		digest, encodedFiles, "running", "pending", "pending", "", "", "", "", "", "", "", nil, nil, nil, "", "{}", "user", now, now,
	}
	pub := domaindelivery.ChannelPublication{
		ID: "pub", ApplicationID: "app", ApplicationEnvironmentID: "binding", ServiceID: "service", TargetID: "target",
		ReleaseBundleID: "bundle", DeliveryPlanID: "plan", ExecutionTaskID: "build", ChannelKind: "controlled_webhook",
		ChannelKey: "stable", ChannelName: "Stable", Version: "v1", ManifestDigest: digest,
		SelectedFileDigests: []domaindelivery.ChannelSelectedFile{
			{ArtifactID: "artifact", Path: "app.dmg", Platform: "darwin", Arch: "arm64", SHA256: digest, SizeBytes: 64},
		},
		ExecutionStatus: "running", TargetEffectiveStatus: "pending", VerificationStatus: "pending", CreatedBy: "user",
		CreatedAt: now, UpdatedAt: now,
	}
	mock.ExpectQuery(`(?s)INSERT INTO public.delivery_channel_publications.*\$14::jsonb.*\$29::jsonb.*RETURNING id,`).
		WithArgs(insertArgs...).WillReturnRows(sqlmock.NewRows(b3ColumnNames(channelPublicationColumns)).AddRow(insertArgs...))
	created, err := repo.CreateChannelPublication(t.Context(), pub)
	require.NoError(t, err)
	require.Equal(t, pub.SelectedFileDigests, created.SelectedFileDigests)
	require.Nil(t, created.PublishedAt)

	next := now.Add(time.Second)
	updatedArgs := append([]driver.Value(nil), insertArgs...)
	updatedArgs[14], updatedArgs[15], updatedArgs[16] = "completed", "withdrawn", "passed"
	updatedArgs[24], updatedArgs[25], updatedArgs[26] = now, now, next
	updatedArgs[28], updatedArgs[31] = `{"withdrawReason":"replaced"}`, next
	expectUpdate := func() *sqlmock.ExpectedQuery {
		return mock.ExpectQuery(`(?s)UPDATE public.delivery_channel_publications SET.*selected_file_digests = \$1::jsonb.*ack_token_hash = \$10.*WHERE id = \$17 AND updated_at = \$18 RETURNING id,`).
			WithArgs(encodedFiles, "completed", "withdrawn", "passed", "", "", "", "", "", "", "", now, now, next, "", `{"withdrawReason":"replaced"}`, "pub", now)
	}
	expectUpdate().WillReturnRows(sqlmock.NewRows(b3ColumnNames(channelPublicationColumns)).AddRow(updatedArgs...))
	pub.ExecutionStatus, pub.TargetEffectiveStatus, pub.VerificationStatus = "completed", "withdrawn", "passed"
	pub.LastProbeAt, pub.PublishedAt, pub.WithdrawnAt = &now, &now, &next
	pub.Metadata = map[string]any{"withdrawReason": "replaced"}
	updated, err := repo.UpdateChannelPublication(t.Context(), pub)
	require.NoError(t, err)
	pub.UpdatedAt = next
	require.Equal(t, pub, updated)

	expectUpdate().WillReturnRows(sqlmock.NewRows(b3ColumnNames(channelPublicationColumns)))
	mock.ExpectQuery(`FROM public.delivery_channel_publications WHERE id = \$1`).
		WithArgs("pub").WillReturnRows(sqlmock.NewRows(b3ColumnNames(channelPublicationColumns)).AddRow(updatedArgs...))
	pub.UpdatedAt = now
	_, err = repo.UpdateChannelPublication(t.Context(), pub)
	require.ErrorIs(t, err, apperrors.ErrConflict)

	mock.ExpectQuery(`FROM public.delivery_channel_publications WHERE id = \$1`).
		WithArgs("missing").WillReturnRows(sqlmock.NewRows(b3ColumnNames(channelPublicationColumns)))
	_, err = repo.GetChannelPublication(t.Context(), " missing ")
	require.ErrorIs(t, err, apperrors.ErrNotFound)
	checkB3Mock(t, mock)
}

func TestChannelPublicationRepositoryFiltersAndDigestContainment(t *testing.T) {
	db, mock := newDeliverySQLMock(t)
	repo := New(db)
	rows := func() *sqlmock.Rows { return sqlmock.NewRows(b3ColumnNames(channelPublicationColumns)) }
	mock.ExpectQuery(`FROM public.delivery_channel_publications WHERE application_id = \$1 AND application_environment_id = \$2 AND service_id = \$3 AND target_id = \$4 AND release_bundle_id = \$5 AND channel_kind = \$6 AND channel_key = \$7 AND target_effective_status = \$8 ORDER BY created_at DESC, id DESC LIMIT \$9 OFFSET \$10`).
		WithArgs("app", "binding", "service", "target", "bundle", "webhook", "stable", "published_visible", 200, 3).
		WillReturnRows(rows())
	_, err := repo.ListChannelPublications(t.Context(), domaindelivery.ChannelPublicationFilter{
		ApplicationID: " app ", ApplicationEnvironmentID: "binding", ServiceID: "service", TargetID: "target",
		ReleaseBundleID: "bundle", ChannelKind: "webhook", ChannelKey: "stable", TargetEffectiveStatus: "published_visible",
		Limit: 300, Offset: 3,
	})
	require.NoError(t, err)
	mock.ExpectQuery(`FROM public.delivery_channel_publications ORDER BY created_at DESC, id DESC LIMIT \$1 OFFSET \$2`).
		WithArgs(50, 0).WillReturnRows(rows())
	_, err = repo.ListChannelPublications(t.Context(), domaindelivery.ChannelPublicationFilter{Offset: -1})
	require.NoError(t, err)

	digest := "sha256:" + strings.Repeat("a", 64)
	digestJSON := `[{"sha256":"` + digest + `"}]`
	mock.ExpectQuery(`FROM public.delivery_channel_publications WHERE \(manifest_digest = \$1 OR selected_file_digests @> \$2::jsonb\) AND application_id = \$3 ORDER BY created_at DESC, id DESC LIMIT \$4`).
		WithArgs(digest, digestJSON, "app", 50).WillReturnRows(rows())
	_, err = repo.ListChannelPublicationsByFileDigest(t.Context(), strings.Repeat("A", 64), " app ", 0)
	require.NoError(t, err)

	mock.ExpectQuery(`selected_file_digests @> \$2::jsonb\) ORDER BY created_at DESC, id DESC LIMIT \$3`).
		WithArgs(digest, digestJSON, 5).WillReturnRows(rows())
	_, err = repo.ListChannelPublicationsByFileDigest(t.Context(), digest, "", 5)
	require.NoError(t, err)
	_, err = repo.ListChannelPublicationsByFileDigest(t.Context(), "bad-digest", "app", 5)
	require.ErrorIs(t, err, apperrors.ErrInvalidArgument)
	checkB3Mock(t, mock)
}

func TestChannelPublicationRepositoryRejectsMalformedJSON(t *testing.T) {
	db, mock := newDeliverySQLMock(t)
	repo := New(db)
	now := time.Now().UTC()
	for _, tc := range []struct{ field, files, metadata string }{
		{"files", "{}", "{}"},
		{"metadata", "[]", "[]"},
	} {
		t.Run(tc.field, func(t *testing.T) {
			mock.ExpectQuery(`FROM public.delivery_channel_publications WHERE id = \$1`).WithArgs("pub").
				WillReturnRows(sqlmock.NewRows(b3ColumnNames(channelPublicationColumns)).AddRow(
					"pub", "app", "binding", "", "", "bundle", "", "", "kind", "", "", "", "", tc.files,
					"running", "pending", "pending", "", "", "", "", "", "", "", nil, nil, nil, "", tc.metadata, "", now, now,
				))
			_, err := repo.GetChannelPublication(t.Context(), "pub")
			require.ErrorContains(t, err, "decode publication "+tc.field)
		})
	}
	_, err := repo.CreateChannelPublication(t.Context(), domaindelivery.ChannelPublication{Metadata: map[string]any{"invalid": make(chan int)}})
	require.ErrorContains(t, err, "encode publication metadata")
	checkB3Mock(t, mock)
}
