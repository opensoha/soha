package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	domainapp "github.com/opensoha/soha/internal/domain/application"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainmanifest "github.com/opensoha/soha/internal/domain/manifest"
	domainrelease "github.com/opensoha/soha/internal/domain/release"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func handoffTarget(t *testing.T, source domainresource.ResourceSourceSnapshot, mode string) domaincatalog.ReleaseTarget {
	t.Helper()
	encoded, err := json.Marshal(source)
	if err != nil {
		t.Fatal(err)
	}
	ref := source.Resource
	return domaincatalog.ReleaseTarget{
		ID: "target", ApplicationEnvironmentID: "environment", Enabled: true, ExecutorKind: "k8s_job_runner",
		ClusterID: ref.ClusterID, Namespace: ref.Namespace, WorkloadKind: ref.Kind, WorkloadName: ref.Name,
		Metadata: map[string]any{"importSource": "kubernetes", "ownershipMode": mode, "resourceSource": string(encoded)},
	}
}

type targetReaderWithoutImportSource struct{ TargetReader }

func TestManagedImportHandoffChecksLiveSourceAndPermission(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name             string
		mutateLive       func(*domainresource.ResourceSourceSnapshot)
		mutateTarget     func(*domaincatalog.ReleaseTarget)
		mutatePreview    func(*string, *string)
		readErr, authErr error
		want             error
	}{
		{name: "matching preview and permission"},
		{name: "missing preview UID", mutatePreview: func(uid, _ *string) { *uid = "" }, want: apperrors.ErrConflict},
		{name: "missing preview digest", mutatePreview: func(_, digest *string) { *digest = "" }, want: apperrors.ErrConflict},
		{name: "spec drift", mutateLive: func(live *domainresource.ResourceSourceSnapshot) { live.SpecDigest = "new" }, want: apperrors.ErrConflict},
		{name: "replacement even with fresh preview", mutateLive: func(live *domainresource.ResourceSourceSnapshot) { live.Resource.UID = "replacement" }, mutatePreview: func(uid, _ *string) { *uid = "replacement" }, want: apperrors.ErrConflict},
		{name: "missing live", readErr: apperrors.ErrNotFound, want: apperrors.ErrConflict},
		{name: "managed target", mutateTarget: func(target *domaincatalog.ReleaseTarget) { target.Metadata["ownershipMode"] = managedOwnershipMode }, want: apperrors.ErrConflict},
		{name: "legacy target without source", mutateTarget: func(target *domaincatalog.ReleaseTarget) { delete(target.Metadata, "resourceSource") }, want: apperrors.ErrConflict},
		{name: "external manager", mutateLive: func(live *domainresource.ResourceSourceSnapshot) { live.ExternallyManaged = true }, want: apperrors.ErrConflict},
		{name: "operator child", mutateLive: func(live *domainresource.ResourceSourceSnapshot) {
			live.Owners = []domainresource.ResourceOwnerReference{{Kind: "Database", UID: "owner"}}
		}, want: apperrors.ErrConflict},
		{name: "management denied", authErr: apperrors.ErrAccessDenied, want: apperrors.ErrAccessDenied},
	} {
		t.Run(test.name, func(t *testing.T) {
			live := identityImportSource("StatefulSet")
			target := handoffTarget(t, live, observeOnlyOwnershipMode)
			expectedUID, expectedDigest := live.Resource.UID, live.SpecDigest
			if test.mutateLive != nil {
				test.mutateLive(&live)
			}
			if test.mutateTarget != nil {
				test.mutateTarget(&target)
			}
			if test.mutatePreview != nil {
				test.mutatePreview(&expectedUID, &expectedDigest)
			}
			service := &Service{targets: stubTargetReader{importSources: map[string]domainresource.ResourceSourceSnapshot{"StatefulSet/api": live}, importSourceErr: test.readErr, importManagementErr: test.authErr}}
			if err := service.ValidateManagedImportHandoff(t.Context(), deliveryActionPrincipal(), target, expectedUID, expectedDigest); !errors.Is(err, test.want) {
				t.Fatalf("handoff error = %v, want %v", err, test.want)
			}
		})
	}
}

type uidReleaseReader struct {
	stubReleaseReader
	uid   string
	calls int
}

func (r *uidReleaseReader) Trigger(ctx context.Context, _ domainidentity.Principal, _ domainrelease.TriggerInput) (domainrelease.Record, error) {
	r.uid = ExpectedReleaseResourceUID(ctx)
	r.calls++
	return domainrelease.Record{ID: "release"}, nil
}

func TestManagedImportReleaseGuardsLiveIdentity(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		edit func(*domainresource.ResourceSourceSnapshot)
		want error
	}{
		{name: "matching UID", edit: func(live *domainresource.ResourceSourceSnapshot) { live.SpecDigest = "post-handoff drift" }},
		{name: "replacement", edit: func(live *domainresource.ResourceSourceSnapshot) { live.Resource.UID = "new" }, want: apperrors.ErrConflict},
		{name: "different API version", edit: func(live *domainresource.ResourceSourceSnapshot) { live.Resource.APIVersion = "apps/v2" }, want: apperrors.ErrConflict},
		{name: "wrong kind", edit: func(live *domainresource.ResourceSourceSnapshot) { live.Resource.Kind = "StatefulSet" }, want: apperrors.ErrConflict},
		{name: "external controller", edit: func(live *domainresource.ResourceSourceSnapshot) { live.ExternallyManaged = true }, want: apperrors.ErrConflict},
		{name: "owner reference", edit: func(live *domainresource.ResourceSourceSnapshot) {
			live.Owners = []domainresource.ResourceOwnerReference{{Kind: "OperatorRoot"}}
		}, want: apperrors.ErrConflict},
		{name: "stable reader unavailable", want: apperrors.ErrUnsupportedOperation},
	} {
		t.Run(test.name, func(t *testing.T) {
			live := identityImportSource("Deployment")
			target := handoffTarget(t, live, managedOwnershipMode)
			var reader TargetReader = targetReaderWithoutImportSource{}
			if test.edit != nil {
				test.edit(&live)
				reader = stubTargetReader{importSources: map[string]domainresource.ResourceSourceSnapshot{"Deployment/api": live}}
			}
			releases := &uidReleaseReader{}
			service := &Service{targets: reader, releases: releases}
			input := domaindelivery.ApplicationDeliveryActionInput{ImageTag: "v2", Variables: map[string]any{"expectedResourceUid": "client-supplied"}}
			_, err := service.triggerApplicationRelease(t.Context(), deliveryActionPrincipal(), domainapp.App{}, domaincatalog.ApplicationEnvironment{}, target, input)
			if !errors.Is(err, test.want) {
				t.Fatalf("release error = %v, want %v", err, test.want)
			}
			if test.want == nil && (releases.calls != 1 || releases.uid != "uid-1") {
				t.Fatalf("release calls = %d, expected UID = %q", releases.calls, releases.uid)
			}
			if test.want != nil && releases.calls != 0 {
				t.Fatal("release triggered with an unverified target")
			}
		})
	}
}

func TestManagedImportDeployRechecksManifestTarget(t *testing.T) {
	stored := identityImportSource("StatefulSet")
	target := handoffTarget(t, stored, managedOwnershipMode)
	target.ExecutorKind = "manifest_ssa"
	stored.Resource.UID = "replacement"
	runtime := &manifestDeliveryStub{}
	service := &Service{targets: stubTargetReader{importSources: map[string]domainresource.ResourceSourceSnapshot{"StatefulSet/api": stored}}, manifestDelivery: runtime}
	input := domaindelivery.ApplicationDeliveryActionInput{ManifestSnapshots: []domainmanifest.DeliverySnapshot{{TargetID: target.ID}}}
	_, err := service.executeApplicationDeploy(t.Context(), deliveryActionPrincipal(), domainapp.App{}, domaincatalog.ApplicationEnvironment{}, []domaincatalog.ReleaseTarget{target}, input, domaindelivery.ApplicationDeliveryActionResult{})
	if !errors.Is(err, apperrors.ErrConflict) || len(runtime.applied) != 0 {
		t.Fatalf("replaced Manifest target reached apply: %v", err)
	}
}
