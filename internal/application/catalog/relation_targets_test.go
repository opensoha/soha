package catalog

import (
	"errors"
	"maps"
	"testing"
	"time"

	cr "github.com/opensoha/soha/contracts/resource"
	appaccess "github.com/opensoha/soha/internal/application/access"
	dc "github.com/opensoha/soha/internal/domain/catalog"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func TestRelationTargetsValidatePersistedDeclarativeRules(t *testing.T) {
	config := cr.RelationConfig{Version: "v1", RootUID: "root", Sources: []cr.RelationSource{}, Rules: []cr.RelationRule{}}
	target := dc.ReleaseTargetInput{Metadata: map[string]any{"importSource": "kubernetes", "resourceSource": `{"resource":{"uid":"root"}}`, "resourceRelations": config}}
	if err := validateRelationTargets([]dc.ReleaseTargetInput{target}); err != nil {
		t.Fatal(err)
	}
	config.RootUID = "replacement"
	target.Metadata["resourceRelations"] = config
	if validateRelationTargets([]dc.ReleaseTargetInput{target}) == nil {
		t.Fatal("rules reassigned to a different root")
	}
	target.Metadata["resourceRelations"] = map[string]any{"version": "v1", "rootUid": "root", "sources": []any{}, "rules": []any{}, "script": "deny"}
	if validateRelationTargets([]dc.ReleaseTargetInput{target}) == nil {
		t.Fatal("executable or unknown configuration accepted")
	}
}

func TestRelationBindingReplacementAlwaysRequiresRevision(t *testing.T) {
	target := dc.ReleaseTarget{ID: "target", Metadata: map[string]any{"resourceRelations": map[string]any{"rootUid": "root"}}}
	current := dc.ApplicationEnvironment{Targets: []dc.ReleaseTarget{target}}
	input := dc.ApplicationEnvironmentInput{Targets: []dc.ReleaseTargetInput{{ID: target.ID, Metadata: target.Metadata}}}
	if validateRelationRuleRevision(input, current) == nil {
		t.Fatal("unchanged rules allowed unfenced full replacement")
	}
	input.Targets = nil
	if validateRelationRuleRevision(input, current) == nil {
		t.Fatal("removal allowed without revision")
	}
	revision := time.Now()
	input.ExpectedUpdatedAt = &revision
	if err := validateRelationRuleRevision(input, current); err != nil {
		t.Fatal(err)
	}
	input = dc.ApplicationEnvironmentInput{}
	if err := validateRelationRuleRevision(input, dc.ApplicationEnvironment{}); err != nil {
		t.Fatal("legacy binding without rules must remain compatible", err)
	}
}

func TestImportedRootIdentityCannotBeSilentlyReplaced(t *testing.T) {
	current := dc.ApplicationEnvironment{Targets: []dc.ReleaseTarget{{ID: "root", WorkloadKind: "CustomResource", WorkloadName: "db", ClusterID: "cluster", Namespace: "team", Metadata: map[string]any{"importSource": "kubernetes", "resourceSource": "original"}}}}
	input := dc.ApplicationEnvironmentInput{Targets: []dc.ReleaseTargetInput{{ID: "root", WorkloadKind: "CustomResource", WorkloadName: "db", ClusterID: "cluster", Namespace: "team", Metadata: map[string]any{"importSource": "kubernetes", "resourceSource": "replacement"}}}}
	if err := validateImportedRootIdentity(input, current); err == nil {
		t.Fatal("root identity replaced")
	}
	input.Targets = nil
	if err := validateImportedRootIdentity(input, current); err != nil {
		t.Fatal("explicit unlink must retain its existing path", err)
	}
}

func TestUpdateApplicationEnvironmentProtectsImportedTargets(t *testing.T) {
	for _, kind := range []string{"Deployment", "StatefulSet"} {
		t.Run(kind, func(t *testing.T) {
			target := dc.ReleaseTarget{
				ID: "root", ClusterID: "cluster", Namespace: "team", WorkloadKind: kind, WorkloadName: "db", ExecutorKind: "observe_only",
				Metadata: map[string]any{"importSource": "kubernetes", "resourceSource": "original", "ownershipMode": "observe_only"},
			}
			current := dc.ApplicationEnvironment{ID: "binding", ApplicationID: "app", EnvironmentID: "dev", Targets: []dc.ReleaseTarget{target}}
			repo := &stubCatalogRepository{applicationEnvironments: map[string]dc.ApplicationEnvironment{"binding": current}}
			service := New(repo, nil, nil, catalogPermissions(appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, "update")), nil, nil)
			for _, tc := range []struct {
				name string
				edit func(*dc.ReleaseTargetInput)
			}{
				{"write executor", func(next *dc.ReleaseTargetInput) { next.ExecutorKind = "k8s_job_runner"; next.ID = " root " }},
				{"default write executor", func(next *dc.ReleaseTargetInput) { next.ExecutorKind = "" }},
				{"managed ownership", func(next *dc.ReleaseTargetInput) { next.Metadata["ownershipMode"] = "managed" }},
				{"new managed target", func(next *dc.ReleaseTargetInput) { next.ID = "new"; next.Metadata["ownershipMode"] = "managed" }},
				{"replaced source", func(next *dc.ReleaseTargetInput) { next.Metadata["resourceSource"] = "replacement" }},
				{"removed import source", func(next *dc.ReleaseTargetInput) { delete(next.Metadata, "importSource") }},
				{"changed cluster", func(next *dc.ReleaseTargetInput) { next.ClusterID = "replacement" }},
				{"changed namespace", func(next *dc.ReleaseTargetInput) { next.Namespace = "replacement" }},
				{"changed workload kind", func(next *dc.ReleaseTargetInput) { next.WorkloadKind = "Job" }},
				{"changed workload name", func(next *dc.ReleaseTargetInput) { next.WorkloadName = "replacement" }},
			} {
				t.Run(tc.name, func(t *testing.T) {
					next := target.Input()
					next.Metadata = maps.Clone(next.Metadata)
					tc.edit(&next)
					input := dc.ApplicationEnvironmentInput{ApplicationID: "app", EnvironmentID: "dev", Targets: []dc.ReleaseTargetInput{next}}
					principal := domainidentity.Principal{Roles: []string{"admin"}}
					if _, err := service.UpdateApplicationEnvironment(t.Context(), principal, current.ID, input); !errors.Is(err, apperrors.ErrConflict) {
						t.Fatalf("update error = %v, want ErrConflict", err)
					}
				})
			}
		})
	}
}
