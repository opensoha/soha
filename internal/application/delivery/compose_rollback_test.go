package delivery

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domaindocker "github.com/opensoha/soha/internal/domain/docker"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/stretchr/testify/require"
)

type composeRollbackRepo struct {
	artifactB3Repository
	plans map[string][]domaindelivery.DeliveryPlan
}

func (r *composeRollbackRepo) ListReleaseBundles(_ context.Context, _ domaindelivery.ReleaseBundleFilter) ([]domaindelivery.ReleaseBundle, error) {
	items := make([]domaindelivery.ReleaseBundle, 0, len(r.bundles))
	for _, b := range r.bundles {
		items = append(items, b)
	}
	return items, nil
}

func (r *composeRollbackRepo) ListDeliveryPlansByBundle(_ context.Context, bundleID string) ([]domaindelivery.DeliveryPlan, error) {
	return r.plans[bundleID], nil
}

type composeRollbackDocker struct {
	batchDockerFixture
	gotPlanID string
	gotReason string
	gotKey    string
}

func (d *composeRollbackDocker) QueueDeliveryRollback(_ context.Context, _ domainidentity.Principal, snapshot sohaapi.DockerDeliverySnapshot, _ string, reason, idempotencyKey string) (domaindocker.Operation, error) {
	d.gotPlanID, d.gotReason, d.gotKey = snapshot.DeliveryPlanID, reason, idempotencyKey
	now := time.Now().UTC()
	return domaindocker.Operation{ID: "op-rb-1", Status: "queued", CreatedAt: now}, nil
}

func TestComposeRevisionsAndRollback(t *testing.T) {
	now := time.Now().UTC()
	older := now.Add(-10 * time.Minute)
	target := domaincatalog.ReleaseTarget{
		ID: "t-compose", ServiceID: "svc", Enabled: true, ExecutorKind: "docker_compose",
		Docker: &sohaapi.DockerDeliveryConfiguration{HostID: "host", ProjectID: "proj", ImageMappings: map[string]string{"web": "main"}},
	}
	repo := &composeRollbackRepo{
		artifactB3Repository: artifactB3Repository{
			bundles: map[string]domaindelivery.ReleaseBundle{
				"b1": {ID: "b1", ApplicationID: "app", Version: "1.0.0"},
				"b2": {ID: "b2", ApplicationID: "app", Version: "2.0.0"},
			},
		},
		plans: map[string][]domaindelivery.DeliveryPlan{
			"b1": {{
				ID: "p1", ApplicationID: "app", ApplicationEnvironmentID: "env",
				Status: domaindelivery.DeliveryPlanStatusConfirmed, ConfirmedAt: &older, CreatedBy: "u1",
				DockerSnapshots: []sohaapi.DockerDeliverySnapshot{{
					DeliveryPlanID: "p1", TargetID: "t-compose", HostID: "host", ProjectID: "proj",
					ReleaseBundleID: "b1", ProjectDigest: "sha256:" + strings.Repeat("1", 64),
					RenderedDigest: "sha256:" + strings.Repeat("2", 64), DeployOperationID: "op-1",
				}},
				DockerPrepared: map[string]string{"t-compose": "cipher-1"},
			}},
			"b2": {{
				ID: "p2", ApplicationID: "app", ApplicationEnvironmentID: "env",
				Status: domaindelivery.DeliveryPlanStatusConfirmed, ConfirmedAt: &now, CreatedBy: "u2",
				DockerSnapshots: []sohaapi.DockerDeliverySnapshot{{
					DeliveryPlanID: "p2", TargetID: "t-compose", HostID: "host", ProjectID: "proj",
					ReleaseBundleID: "b2", ProjectDigest: "sha256:" + strings.Repeat("3", 64),
					RenderedDigest: "sha256:" + strings.Repeat("4", 64), DeployOperationID: "op-2",
				}},
				DockerPrepared: map[string]string{"t-compose": "cipher-2"},
			}},
		},
	}
	docker := &composeRollbackDocker{}
	svc := &Service{
		catalog:     stubCatalogReader{bindings: []domaincatalog.ApplicationEnvironment{{ID: "env", ApplicationID: "app", EnvironmentID: "env-cat", Targets: []domaincatalog.ReleaseTarget{target}}}},
		repository:  repo,
		docker:      docker,
		permissions: deliveryActionPermissions(appaccess.PermDeliveryApplicationEnvView, appaccess.PermDeliveryReleasesTrigger),
	}
	principal := deliveryActionPrincipal()

	revs, err := svc.ListServiceComposeRevisions(t.Context(), principal, "app", "env", "svc")
	require.NoError(t, err)
	require.Len(t, revs, 2)
	require.Equal(t, "p2", revs[0].DeliveryPlanID)
	require.True(t, revs[0].Current)
	require.Equal(t, "p1", revs[1].DeliveryPlanID)
	require.False(t, revs[1].Current)

	// Default rollback picks the second-newest confirmed revision (p1).
	res, err := svc.RollbackServiceCompose(t.Context(), principal, "app", "env", "svc", sohaapi.ComposeRollbackInput{Reason: "regression", IdempotencyKey: "rb-key"})
	require.NoError(t, err)
	require.Equal(t, "op-rb-1", res.OperationID)
	require.Equal(t, "p1", res.SourceDeliveryPlanID)
	require.Equal(t, "p1", docker.gotPlanID)
	require.Equal(t, "regression", docker.gotReason)

	// Explicit missing plan returns ErrNotFound.
	_, err = svc.RollbackServiceCompose(t.Context(), principal, "app", "env", "svc", sohaapi.ComposeRollbackInput{TargetDeliveryPlanID: "missing"})
	require.ErrorIs(t, err, apperrors.ErrNotFound)
}
