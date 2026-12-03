package resource

import (
	"context"
	"errors"
	"testing"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaccess "github.com/opensoha/soha/internal/domain/access"
	domaincluster "github.com/opensoha/soha/internal/domain/cluster"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/policy"
)

func TestComparisonYAMLNamedReadsHonorHigherPriorityPolicy(t *testing.T) {
	t.Cleanup(func() { appaccess.SetRolePermissionMatrix(nil) })
	for _, kind := range []string{"Deployment", "Pod", "ConfigMap", "ReplicaSet", "ReplicationController"} {
		t.Run(kind, func(t *testing.T) {
			for _, test := range []struct {
				name      string
				denyScope domainaccess.NamespaceMatcher
				denyNamed domainaccess.ResourceMatcher
				labels    *namespaceLabelResolverStub
				allowed   bool
			}{
				{name: "broad allow", allowed: true},
				{name: "higher priority name deny", denyNamed: domainaccess.ResourceMatcher{Kinds: []string{kind}, Names: []string{"private"}}},
				{name: "higher priority namespace label deny", denyScope: comparisonYAMLNamespaceDeny(), labels: &namespaceLabelResolverStub{labels: map[string]string{"restricted": "true"}}},
				{name: "unknown namespace labels", denyScope: comparisonYAMLNamespaceDeny()},
				{name: "observed labels outside the deny", denyScope: comparisonYAMLNamespaceDeny(), labels: &namespaceLabelResolverStub{labels: map[string]string{"restricted": "false"}}, allowed: true},
			} {
				t.Run(test.name, func(t *testing.T) {
					permissions := resourcePermissionKey(resourceGroupForKind(kind), kind, domainaccess.ActionView)
					policies := comparisonYAMLPolicyRepo{
						permission:            permissions,
						graphPolicyRepository: graphPolicyRepository{{Effect: domainaccess.EffectAllow, Priority: 10, Actions: []domainaccess.Action{domainaccess.ActionView}}},
					}
					if len(test.denyScope.Labels) > 0 || len(test.denyNamed.Names) > 0 {
						policies.graphPolicyRepository = append(policies.graphPolicyRepository, domainaccess.Policy{
							Effect: domainaccess.EffectDeny, Priority: 20, Actions: []domainaccess.Action{domainaccess.ActionView},
							Namespaces: test.denyScope, Resources: test.denyNamed,
						})
					}
					authorizer := appaccess.New(policy.NewEngine(), policies, nil, nil)
					authorizer.SetPermissionResolver(appaccess.NewPermissionResolver(policies))
					backend := &comparisonYAMLDirect{}
					service := New(Dependencies{
						Connections: stubConnectionResolver{connection: domaincluster.Connection{Summary: domaincluster.Summary{ID: "c"}}},
						Authorizer:  authorizer, Audit: noopResourceAuditRecorder{},
						DirectWorkloads: backend, DirectPods: backend, DirectGeneric: backend,
					})
					if test.labels != nil {
						service.Workloads().namespaceLabels = test.labels
						service.GenericResources().namespaceLabels = test.labels
					}
					view, err := readComparisonYAML(t.Context(), service, kind)
					if test.allowed {
						if err != nil || backend.reads != 1 || view.Kind != kind || view.Name != "private" || view.Namespace != "team-a" || view.Content != "synthetic fixture" {
							t.Fatalf("allowed %s read changed: %+v, reads=%d, err=%v", kind, view, backend.reads, err)
						}
					} else if !errors.Is(err, apperrors.ErrAccessDenied) || backend.reads != 0 || view.Content != "" {
						t.Fatalf("denied %s reached the provider: %+v, reads=%d, err=%v", kind, view, backend.reads, err)
					}
					if test.labels != nil && test.labels.calls == 0 {
						t.Fatal("namespace policy was evaluated without resolving the labels")
					}
				})
			}
		})
	}
}

func TestComparisonYAMLDirectReadsRejectConnectionChange(t *testing.T) {
	for _, kind := range []string{"Pod", "ConfigMap", "Deployment"} {
		t.Run(kind, func(t *testing.T) {
			connections := &comparisonYAMLChangingConnection{}
			backend := &comparisonYAMLDirect{connection: connections}
			permissions := resourcePermissionKey(resourceGroupForKind(kind), kind, domainaccess.ActionView)
			policies := comparisonYAMLPolicyRepo{
				permission:            permissions,
				graphPolicyRepository: graphPolicyRepository{{Effect: domainaccess.EffectAllow, Priority: 10, Actions: []domainaccess.Action{domainaccess.ActionView}}},
			}
			authorizer := appaccess.New(policy.NewEngine(), policies, nil, nil)
			authorizer.SetPermissionResolver(appaccess.NewPermissionResolver(policies))
			service := New(Dependencies{
				Connections: connections, Authorizer: authorizer, Audit: noopResourceAuditRecorder{},
				DirectWorkloads: backend, DirectPods: backend, DirectGeneric: backend,
			})

			view, err := readComparisonYAML(t.Context(), service, kind)
			if !errors.Is(err, apperrors.ErrConflict) || backend.reads != 0 || view.Content != "" {
				t.Fatalf("changed direct connection exposed %s data: %+v, reads=%d, err=%v", kind, view, backend.reads, err)
			}
		})
	}
}

func comparisonYAMLNamespaceDeny() domainaccess.NamespaceMatcher {
	return domainaccess.NamespaceMatcher{Names: []string{"team-a"}, Labels: map[string][]string{"restricted": {"true"}}}
}

func readComparisonYAML(ctx context.Context, service *Service, kind string) (domainresource.ResourceYAMLView, error) {
	principal := domainidentity.Principal{Roles: []string{"reader"}}
	switch kind {
	case "Deployment":
		return service.Workloads().GetDeploymentYAML(ctx, principal, "c", "team-a", "private")
	case "Pod":
		return service.Workloads().GetPodYAML(ctx, principal, "c", "team-a", "private")
	default:
		return service.GenericResources().GetResourceYAML(ctx, principal, "c", "team-a", kind, "private")
	}
}

type comparisonYAMLPolicyRepo struct {
	graphPolicyRepository
	permission string
}

func (r comparisonYAMLPolicyRepo) ListRolePermissions(context.Context) (map[string][]string, error) {
	return map[string][]string{"reader": {r.permission}}, nil
}

type comparisonYAMLDirect struct {
	DirectWorkloads
	DirectPods
	DirectGenericResource
	connection *comparisonYAMLChangingConnection
	reads      int
}

type comparisonYAMLChangingConnection struct {
	changed bool
}

func (c *comparisonYAMLChangingConnection) GetConnection(_ context.Context, id string) (domaincluster.Connection, error) {
	revision := 0
	if c.changed {
		revision = 1
	}
	return domaincluster.Connection{
		Summary:  domaincluster.Summary{ID: id, ConnectionMode: domaincluster.ConnectionModeDirectKubeconfig},
		Metadata: map[string]any{"fixtureEndpointRevision": revision},
	}, nil
}

func (d *comparisonYAMLDirect) GetDeploymentYAML(ctx context.Context, cluster, namespace, name string) (domainresource.ResourceYAMLView, error) {
	return d.GetResourceYAML(ctx, cluster, namespace, "Deployment", name)
}

func (d *comparisonYAMLDirect) GetPodYAML(ctx context.Context, cluster, namespace, name string) (domainresource.ResourceYAMLView, error) {
	return d.GetResourceYAML(ctx, cluster, namespace, "Pod", name)
}

func (d *comparisonYAMLDirect) GetResourceYAML(ctx context.Context, cluster, namespace, kind, name string) (domainresource.ResourceYAMLView, error) {
	if d.connection != nil {
		d.connection.changed = true
		current, err := d.connection.GetConnection(ctx, cluster)
		if err != nil {
			return domainresource.ResourceYAMLView{}, err
		}
		if domaincluster.VerifyExecutionConnection(ctx, current) != nil {
			return domainresource.ResourceYAMLView{}, apperrors.ErrConflict
		}
	}
	d.reads++
	return domainresource.ResourceYAMLView{Kind: kind, Namespace: namespace, Name: name, Content: "synthetic fixture"}, nil
}
