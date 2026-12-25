package resource

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	domainaccess "github.com/opensoha/soha/internal/domain/access"
	domaincluster "github.com/opensoha/soha/internal/domain/cluster"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func TestSubscribeResourceEventsFiltersAuthorizedNamespaces(t *testing.T) {
	source := make(chan domainresource.ResourceStreamEvent, 2)
	direct := &resourceEventStreamStub{events: source}
	service := New(Dependencies{
		Connections: stubConnectionResolver{connection: domaincluster.Connection{Summary: domaincluster.Summary{
			ID: "direct-cluster", ConnectionMode: domaincluster.ConnectionModeDirectKubeconfig,
		}}},
		Authorizer: scopedResourceAuthorizer{}, Audit: discardAuditRecorder{}, DirectResourceEvents: direct,
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events, unsubscribe, err := service.GenericResources().SubscribeResourceEvents(ctx, domainidentity.Principal{UserID: "user-1"}, "direct-cluster", "", []string{"Pod"})
	if err != nil {
		t.Fatalf("SubscribeResourceEvents() error = %v", err)
	}
	defer unsubscribe()
	source <- resourceEvent("team-b", "hidden")
	source <- resourceEvent("team-a", "visible")

	select {
	case event := <-events:
		if event.Resource == nil || event.Resource.Name != "visible" {
			t.Fatalf("event = %#v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for authorized resource event")
	}
}

func TestSubscribeResourceEventsRejectsAgentWithoutRuntimeClient(t *testing.T) {
	service := New(Dependencies{
		Connections: stubConnectionResolver{connection: domaincluster.Connection{Summary: domaincluster.Summary{
			ID: "agent-cluster", ConnectionMode: domaincluster.ConnectionModeAgent,
		}}},
		Authorizer: scopedResourceAuthorizer{}, Audit: discardAuditRecorder{},
	})
	_, _, err := service.GenericResources().SubscribeResourceEvents(context.Background(), domainidentity.Principal{UserID: "user-1"}, "agent-cluster", "team-a", []string{"Pod"})
	if err == nil || errors.Is(err, apperrors.ErrUnsupportedOperation) {
		t.Fatalf("SubscribeResourceEvents() error = %v, want explicit unavailable runtime error", err)
	}
}

func resourceEvent(namespace, name string) domainresource.ResourceStreamEvent {
	return domainresource.ResourceStreamEvent{
		Type: "modified", ClusterID: "direct-cluster", ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
		Resource: &domainresource.ResourceRef{
			ClusterID: "direct-cluster", APIVersion: "v1", Kind: "Pod", Name: name,
			Namespace: namespace, ScopeMode: domainresource.ResourceScopeModeNamespace,
		},
	}
}

type resourceEventStreamStub struct {
	events <-chan domainresource.ResourceStreamEvent
}

func (s *resourceEventStreamStub) SubscribeResourceEvents(string, string, []string) (<-chan domainresource.ResourceStreamEvent, func(), error) {
	return s.events, func() {}, nil
}

type multiNamespaceResourceAuthorizer struct {
	clusterDecision domainaccess.Decision
}

func (a multiNamespaceResourceAuthorizer) Authorize(_ context.Context, req domainaccess.Request) (domainaccess.Decision, error) {
	namespace := req.Namespace.Namespace
	if namespace == "" && (req.Resource.Kind == "Node" || req.Resource.Kind == "Namespace") {
		return a.clusterDecision, nil
	}
	if namespace != "team-a" && namespace != "team-c" {
		return domainaccess.Decision{Reason: "namespace denied"}, nil
	}
	return domainaccess.Decision{
		Allowed:        true,
		AllowedActions: []domainaccess.Action{domainaccess.ActionView, domainaccess.ActionList},
		ResourceScope:  &domainaccess.ResourceScope{Namespaces: []string{namespace}},
	}, nil
}

func TestSubscribeResourceEventsUsesClusterScopeForNodeAndNamespace(t *testing.T) {
	for _, tc := range []struct {
		name            string
		namespace       string
		clusterDecision domainaccess.Decision
		wantDenied      bool
	}{
		{name: "multiple namespaces", namespace: "team-a,team-c", clusterDecision: domainaccess.Decision{Allowed: true}},
		{name: "one namespace", namespace: "team-a", clusterDecision: domainaccess.Decision{Allowed: true}},
		{name: "missing cluster permission", namespace: "team-a,team-c", wantDenied: true},
		{name: "namespace-only grant", namespace: "team-a,team-c", clusterDecision: domainaccess.Decision{Allowed: true, ResourceScope: &domainaccess.ResourceScope{Namespaces: []string{"team-a"}}}, wantDenied: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := make(chan domainresource.ResourceStreamEvent, 5)
			service := New(Dependencies{
				Connections: stubConnectionResolver{connection: domaincluster.Connection{Summary: domaincluster.Summary{
					ID: "direct-cluster", ConnectionMode: domaincluster.ConnectionModeDirectKubeconfig,
				}}},
				Authorizer: multiNamespaceResourceAuthorizer{clusterDecision: tc.clusterDecision},
				Audit:      discardAuditRecorder{}, DirectResourceEvents: &resourceEventStreamStub{events: source},
			})
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			events, unsubscribe, err := service.GenericResources().SubscribeResourceEvents(ctx, domainidentity.Principal{UserID: "user-1"}, "direct-cluster", tc.namespace, []string{"Node", "Namespace", "Pod"})
			if tc.wantDenied {
				if !errors.Is(err, apperrors.ErrAccessDenied) {
					t.Fatalf("cluster-scope watch denial = %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer unsubscribe()

			node := resourceEvent("", "node-1")
			node.Resource.Kind, node.Resource.ScopeMode = "Node", domainresource.ResourceScopeModeCluster
			namespace := resourceEvent("", "team-other")
			namespace.Resource.Kind, namespace.Resource.ScopeMode = "Namespace", domainresource.ResourceScopeModeCluster
			source <- resourceEvent("team-other", "outside")
			source <- resourceEvent("", "malformed-pod")
			source <- node
			source <- namespace
			source <- resourceEvent("team-a", "inside")
			close(source)

			var names []string
			for event := range events {
				names = append(names, event.Resource.Name)
			}
			if !slices.Equal(names, []string{"node-1", "team-other", "inside"}) {
				t.Fatalf("received resources %v", names)
			}
		})
	}
}

func TestSubscribeResourceEventsMultiNamespaceFilteringAndFailClosed(t *testing.T) {
	source := make(chan domainresource.ResourceStreamEvent, 4)
	direct := &resourceEventStreamStub{events: source}
	service := New(Dependencies{
		Connections: stubConnectionResolver{connection: domaincluster.Connection{Summary: domaincluster.Summary{
			ID: "direct-cluster", ConnectionMode: domaincluster.ConnectionModeDirectKubeconfig,
		}}},
		Authorizer: multiNamespaceResourceAuthorizer{}, Audit: discardAuditRecorder{}, DirectResourceEvents: direct,
	})

	if _, _, err := service.GenericResources().SubscribeResourceEvents(
		context.Background(),
		domainidentity.Principal{UserID: "user-1"},
		"direct-cluster",
		"team-a,team-b",
		[]string{"Pod"},
	); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("expected ErrAccessDenied when team-b is unauthorized, got %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events, unsubscribe, err := service.GenericResources().SubscribeResourceEvents(
		ctx,
		domainidentity.Principal{UserID: "user-1"},
		"direct-cluster",
		"team-a,team-c",
		[]string{"Pod"},
	)
	if err != nil {
		t.Fatalf("SubscribeResourceEvents() multi error = %v", err)
	}
	defer unsubscribe()

	source <- resourceEvent("team-b", "blocked-pod")
	source <- domainresource.ResourceStreamEvent{Type: "resync", ClusterID: "direct-cluster", Message: "ready"}
	source <- resourceEvent("team-c", "allowed-c")

	var got []domainresource.ResourceStreamEvent
	for len(got) < 2 {
		select {
		case ev := <-events:
			got = append(got, ev)
		case <-time.After(time.Second):
			t.Fatalf("timed out waiting for filtered multi-namespace events, got %#v", got)
		}
	}
	if got[0].Type != "resync" || got[0].Resource != nil {
		t.Fatalf("first event = %#v, want nil-resource status event", got[0])
	}
	if got[1].Resource == nil || got[1].Resource.Name != "allowed-c" || got[1].Resource.Namespace != "team-c" {
		t.Fatalf("second event = %#v, want team-c/allowed-c", got[1])
	}
}
