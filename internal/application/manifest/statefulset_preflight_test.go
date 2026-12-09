package manifest

import (
	"context"
	"errors"
	"strings"
	"testing"

	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainmanifest "github.com/opensoha/soha/internal/domain/manifest"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const statefulSetPreflightYAML = `apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: ledger
  namespace: payments
spec:
  serviceName: ledger-internal
  replicas: 2
  minReadySeconds: 5
  selector:
    matchLabels: {app: ledger}
    matchExpressions:
      - {key: tier, operator: In, values: [backend, database]}
  updateStrategy: {type: RollingUpdate}
  template:
    metadata:
      labels: {app: ledger, tier: backend}
    spec:
      containers:
        - name: db
          image: ledger:v1
          env:
            - {name: LOG, value: info}
  volumeClaimTemplates:
    - metadata:
        name: ledger-data
        creationTimestamp: null
      spec:
        accessModes: [ReadWriteOnce, ReadOnlyMany]
        storageClassName: fast
        volumeMode: Filesystem
        resources:
          requests: {storage: 1Gi}
`

func TestValidateStatefulSetImmutableFields(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, from, to, field string
	}{
		{name: "storage size", from: "1Gi", to: "2Gi", field: "spec.volumeClaimTemplates"},
		{name: "storage class", from: "storageClassName: fast", to: "storageClassName: slow", field: "spec.volumeClaimTemplates"},
		{name: "claim name", from: "ledger-data", to: "other-data", field: "spec.volumeClaimTemplates"},
		{name: "access mode", from: "ReadOnlyMany", to: "ReadWriteMany", field: "spec.volumeClaimTemplates"},
		{name: "volume mode", from: "volumeMode: Filesystem", to: "volumeMode: Block", field: "spec.volumeClaimTemplates"},
		{name: "service name", from: "ledger-internal", to: "ledger-other", field: "spec.serviceName"},
		{name: "pod management policy change", from: "  replicas: 2", to: "  podManagementPolicy: Parallel\n  replicas: 2", field: "spec.podManagementPolicy"},
		{name: "default pod management policy", from: "  replicas: 2", to: "  podManagementPolicy: OrderedReady\n  replicas: 2"},
		{name: "selector label", from: "matchLabels: {app: ledger}", to: "matchLabels: {app: other}", field: "spec.selector"},
		{name: "selector expression", from: "values: [backend, database]", to: "values: [backend]", field: "spec.selector"},
		{name: "replicas", from: "replicas: 2", to: "replicas: 3"},
		{name: "image", from: "ledger:v1", to: "ledger:v2"},
		{name: "environment", from: "value: info", to: "value: debug"},
		{name: "update strategy", from: "RollingUpdate", to: "OnDelete"},
		{name: "minimum ready seconds", from: "minReadySeconds: 5", to: "minReadySeconds: 10"},
		{name: "equivalent capacity", from: "1Gi", to: "1024Mi"},
		{name: "default volume mode", from: "        volumeMode: Filesystem\n", to: ""},
		{name: "explicit null claim fields", from: "requests: {storage: 1Gi}", to: "requests: {storage: 1Gi, ephemeral-storage: null}\n        dataSource: null\n        selector: null"},
		{name: "access mode order", from: "ReadWriteOnce, ReadOnlyMany", to: "ReadOnlyMany, ReadWriteOnce"},
		{name: "selector value order", from: "backend, database", to: "database, backend"},
		{name: "generated claim metadata", from: "        creationTimestamp: null\n", to: ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			desired := strings.Replace(statefulSetPreflightYAML, test.from, test.to, 1)
			err := ValidateStatefulSetImmutableFields(statefulSetPreflightYAML, desired)
			if test.field == "" {
				if err != nil {
					t.Fatalf("equivalent or mutable update rejected: %v", err)
				}
				return
			}
			var business *apperrors.BusinessError
			if !errors.Is(err, apperrors.ErrConflict) || !errors.As(err, &business) || business.Code() != "statefulset_immutable_field" || !strings.Contains(business.Message("en"), test.field) || !strings.Contains(business.Message("zh_CN"), "不可变更") {
				t.Fatalf("expected bilingual conflict for %s, got %v", test.field, err)
			}
		})
	}
}

func TestValidateStatefulSetImmutableFieldsRejectsReorderedClaims(t *testing.T) {
	before, claim, _ := strings.Cut(statefulSetPreflightYAML, "    - metadata:\n")
	claim = "    - metadata:\n" + claim
	second := strings.Replace(claim, "ledger-data", "ledger-backup", 1)
	err := ValidateStatefulSetImmutableFields(before+claim+second, before+second+claim)
	if !errors.Is(err, apperrors.ErrConflict) || !strings.Contains(err.Error(), "spec.volumeClaimTemplates") {
		t.Fatalf("reordered claims error = %v, want volumeClaimTemplates conflict", err)
	}
}

func TestValidateStatefulSetImmutableFieldsForCreateAndInvalidYAML(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, live, desired string
		want                error
	}{
		{name: "create", desired: statefulSetPreflightYAML},
		{name: "invalid rendered YAML", desired: "spec: [invalid", want: apperrors.ErrInvalidArgument},
		{name: "invalid live YAML", live: "spec: [invalid", desired: statefulSetPreflightYAML, want: apperrors.ErrInvalidArgument},
		{name: "multiple documents", desired: statefulSetPreflightYAML + "---\n" + statefulSetPreflightYAML, want: apperrors.ErrInvalidArgument},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := ValidateStatefulSetImmutableFields(test.live, test.desired); !errors.Is(err, test.want) {
				t.Fatalf("preflight error = %v, want %v", err, test.want)
			}
		})
	}
}

type statefulSetPreflightReader struct {
	RootResourceReader
	err error
}

func (r statefulSetPreflightReader) GetStatefulSetYAML(_ context.Context, _ domainidentity.Principal, cluster, namespace, name string) (domainresource.ResourceYAMLView, error) {
	if cluster != "dev-1" || namespace != "payments" || name != "ledger" {
		return domainresource.ResourceYAMLView{}, apperrors.ErrAccessDenied
	}
	return domainresource.ResourceYAMLView{Content: statefulSetPreflightYAML}, r.err
}

type statefulSetPreflightRenderer struct{}

func (statefulSetPreflightRenderer) Render(context.Context, domainmanifest.Package, domainmanifest.EnvironmentBinding, []domainmanifest.File, int) (domainmanifest.RenderResult, error) {
	return domainmanifest.RenderResult{Revision: 1, RenderedDigest: "rendered", Documents: []domainmanifest.RenderedDocument{{
		APIVersion: "apps/v1", Kind: "StatefulSet", Namespace: "payments", Name: "ledger", Content: strings.Replace(statefulSetPreflightYAML, "1Gi", "2Gi", 1),
	}}}, nil
}

func TestStatefulSetPreflightRunsBeforeManifestTasksAreQueued(t *testing.T) {
	for _, test := range []struct {
		name string
		read error
		want error
	}{
		{name: "immutable change", want: apperrors.ErrConflict},
		{name: "first create", read: apperrors.ErrNotFound},
		{name: "read denied", read: apperrors.ErrAccessDenied, want: apperrors.ErrAccessDenied},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, entry := range []string{"standalone", "delivery plan"} {
				t.Run(entry, func(t *testing.T) {
					service, repo, _, target := newSnapshotTestService()
					service.renderer = statefulSetPreflightRenderer{}
					service.rootResources = statefulSetPreflightReader{err: test.read}
					var err error
					if entry == "standalone" {
						_, err = service.Preflight(t.Context(), testPrincipal(), repo.binding.PackageID, domainmanifest.PreflightInput{BindingID: repo.binding.ID})
					} else {
						_, err = service.CreateDeliverySnapshot(t.Context(), testPrincipal(), "payments", "payments-dev", target, 0, "plan", domainmanifest.DeliveryArtifacts{})
					}
					if !errors.Is(err, test.want) || (len(repo.tasks) == 1) != (test.want == nil) {
						t.Fatalf("queued %d tasks with error %v, want %v", len(repo.tasks), err, test.want)
					}
				})
			}
		})
	}
}
