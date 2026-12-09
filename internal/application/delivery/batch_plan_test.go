package delivery

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	"github.com/opensoha/soha/internal/application/deliverygovernance"
	domainapp "github.com/opensoha/soha/internal/domain/application"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domaintest "github.com/opensoha/soha/internal/domain/deliverytest"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainrelease "github.com/opensoha/soha/internal/domain/release"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type floorPlanRepo struct {
	planRepository
	bundle domaindelivery.ReleaseBundle
}

func (r *floorPlanRepo) GetReleaseBundle(_ context.Context, id string) (domaindelivery.ReleaseBundle, error) {
	if id != r.bundle.ID {
		return domaindelivery.ReleaseBundle{}, apperrors.ErrNotFound
	}
	return r.bundle, nil
}

func (r *floorPlanRepo) ListExecutionTasks(context.Context, domaindelivery.ExecutionTaskFilter) ([]domaindelivery.ExecutionTask, error) {
	return nil, nil
}

func (r *floorPlanRepo) ListArtifacts(context.Context, domaindelivery.ArtifactFilter) ([]domaindelivery.ExecutionArtifact, error) {
	return nil, nil
}

type floorPlanTests struct {
	plans []domaintest.TestPlan
	runs  []domaintest.TestRun
}

func (r floorPlanTests) ListTestPlans(context.Context, domaintest.TestPlanFilter) ([]domaintest.TestPlan, error) {
	return r.plans, nil
}

func (r floorPlanTests) ListTestRuns(context.Context, domaintest.TestRunFilter) ([]domaintest.TestRun, error) {
	return r.runs, nil
}

type frozenDeploymentRelease struct {
	stubReleaseReader
	auth domainrelease.InternalReleaseAuthorization
}

func (r *frozenDeploymentRelease) Trigger(ctx context.Context, p domainidentity.Principal, input domainrelease.TriggerInput) (domainrelease.Record, error) {
	r.auth, _ = domainrelease.InternalAuthorizationFrom(ctx)
	return r.stubReleaseReader.Trigger(ctx, p, input)
}

func TestConfirmDeploymentWithFrozenFloorAndBundle(t *testing.T) {
	for _, tc := range []struct {
		name, code, reason                                        string
		tighten, noEvidence, changeImage, missingKey, replacePlan bool
	}{
		{name: "dispatch using frozen digest instead of a mutable tag"},
		{name: "policy tightening has priority over missing evidence", tighten: true, noEvidence: true, code: "floor_policy_tightened", reason: "plan_key integration"},
		{name: "existing policy missing test evidence", noEvidence: true, code: "floor_policy_evidence_missing", reason: "smoke-id"},
		{name: "recreated test plan changes frozen identity", replacePlan: true, noEvidence: true, code: "floor_policy_tightened", reason: "new-smoke-id"},
		{name: "disabled key blocks plan freeze", missingKey: true, code: "floor_policy_evidence_missing", reason: "plan_key smoke"},
		{name: "changed bundle image repository", changeImage: true, reason: "disagrees with the frozen Deployment image"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, actor := t.Context(), deliveryActionPrincipal()
			digest := "sha256:" + strings.Repeat("a", 64)
			floor := &sohaapi.DeliveryFloorPolicy{RequiredTestPlanKeys: []string{" Smoke ", "smoke"}, AllowedTestSourceEnvIDs: []string{"test-a"}}
			catalog := &stubCatalogReader{
				envs: []domaincatalog.Environment{{ID: "prod", FloorPolicy: floor, Enabled: true}},
				bindings: []domaincatalog.ApplicationEnvironment{{ID: "binding", ApplicationID: "app", EnvironmentID: "prod", Targets: []domaincatalog.ReleaseTarget{
					{ID: "target", WorkloadKind: "Deployment", WorkloadName: "api", ClusterID: "cluster", Namespace: "apps", Enabled: true},
				}}},
			}
			repo := &floorPlanRepo{bundle: domaindelivery.ReleaseBundle{ID: "bundle", ApplicationID: "app", ApplicationEnvironmentID: "binding",
				Status: "ready", ArtifactRef: "registry.example/frozen:v1", ArtifactDigest: digest}}
			tests := floorPlanTests{plans: []domaintest.TestPlan{
				{ID: "other-id", ApplicationID: "other", Key: "smoke", Enabled: true},
				{ID: "smoke-id", ApplicationID: "app", Key: "smoke", Enabled: !tc.missingKey},
			}}
			if !tc.noEvidence {
				tests.runs = []domaintest.TestRun{{ID: "run", TestPlanID: "smoke-id", ApplicationID: "app", ApplicationEnvironmentID: "test-a",
					ReleaseBundleID: "bundle", Status: domaintest.RunStatusPassed, VerdictScope: domaintest.VerdictScopePromotionEligible,
					BundleArtifactDigest: digest, TotalCases: 1, PassedCases: 1, ObservedTargetProof: domaintest.ObservedTargetProof{ProofComplete: true, ObservedDigest: digest},
				}}
			}
			var releaseInput domainrelease.TriggerInput
			releases := &frozenDeploymentRelease{stubReleaseReader: stubReleaseReader{triggerInput: &releaseInput}}
			service := New(stubApplicationReader{app: domainapp.App{ID: "app", BuildImage: "registry.example/mutable", DefaultTag: "latest"}},
				catalog, stubBuildReader{}, stubWorkflowReader{}, releases, repo, nil, nil,
				deliveryActionPermissions(appaccess.PermDeliveryApplicationsView, appaccess.PermDeliveryReleasesTrigger))
			governance, err := deliverygovernance.New(repo, batchGovernanceAudit{})
			if err != nil {
				t.Fatal(err)
			}
			governance.SetTestRunReader(tests)
			service.SetGovernance(governance)
			plan, err := service.CreateDeliveryPlan(ctx, actor, domaindelivery.DeliveryPlanInput{
				ApplicationID: "app", ApplicationEnvironmentID: "binding", Action: domaindelivery.ApplicationDeliveryActionDeploy, TargetID: "target", ReleaseBundleID: "bundle",
			})
			if tc.missingKey {
				requireFloorError(t, err, tc.code, tc.reason)
				if repo.createCount != 0 {
					t.Fatal("unresolved test plan was persisted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			recorded, err := recordedDeliveryPlanFloor(plan)
			if err != nil || !slices.Equal(recorded.RequiredTestPlanIDs, []string{"smoke-id"}) || !slices.Equal(recorded.RequiredTestPlanKeys, []string{"smoke"}) {
				t.Fatalf("frozen floor = %+v, error = %v", recorded, err)
			}
			if tc.tighten {
				floor.RequiredTestPlanKeys = append(floor.RequiredTestPlanKeys, "integration")
			}
			if tc.replacePlan {
				tests.plans[1].ID = "new-smoke-id"
			}
			if tc.changeImage {
				repo.bundle.ArtifactRef = "registry.example/different:v1"
			}
			result, err := service.ConfirmDeliveryPlan(ctx, actor, plan.ID)
			if tc.reason != "" {
				requireFloorError(t, err, tc.code, tc.reason)
				if releases.auth.PlanID != "" || releaseInput.Image != "" {
					t.Fatal("invalid plan reached release trigger")
				}
				return
			}
			image := "registry.example/frozen@" + digest
			auth := releases.auth
			if err != nil || result.Plan.Status != domaindelivery.DeliveryPlanStatusConfirmed || releaseInput.Image != image ||
				auth.ImmutableImage != image || auth.ArtifactDigest != digest || auth.PlanID != plan.ID || auth.ReleaseBundleID != "bundle" ||
				auth.TargetID != "target" || auth.ApplicationID != "app" || auth.ApplicationEnvironmentID != "binding" {
				t.Fatalf("confirm status = %v, auth = %+v, image = %q, err = %v", result.Plan.Status, auth, releaseInput.Image, err)
			}
		})
	}
}

func TestDeliveryGovernanceRequestReadsApprovalActor(t *testing.T) {
	plan := domaindelivery.DeliveryPlan{ID: "plan", RequiresApproval: true, Impact: map[string]any{
		"approval": []any{map[string]any{"status": "approved", "actorId": "operator"}},
	}}
	floor := sohaapi.DeliveryFloorPolicy{RequireApproval: true, AllowedTestSourceEnvIDs: []string{"test-a"}}
	req, err := (&Service{}).deliveryGovernanceRequestForFloor(t.Context(), deliveryActionPrincipal(), plan, floor)
	if err != nil || req.ApproverID != "operator" || !slices.Equal(req.AllowedTestSourceEnvIDs, []string{"test-a"}) {
		t.Fatalf("request = %+v, error = %v", req, err)
	}
}

func requireFloorError(t *testing.T, err error, code, reason string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), reason) {
		t.Fatalf("error = %v, want %q", err, reason)
	}
	if code != "" {
		var business *apperrors.BusinessError
		if !errors.As(err, &business) || business.Code() != code {
			t.Fatalf("error = %v, want code %q", err, code)
		}
	}
}
