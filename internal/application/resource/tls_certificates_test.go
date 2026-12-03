package resource

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	cr "github.com/opensoha/soha/contracts/resource"
	da "github.com/opensoha/soha/internal/domain/access"
	dc "github.com/opensoha/soha/internal/domain/cluster"
	di "github.com/opensoha/soha/internal/domain/identity"
	dr "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type tlsDirectTest struct {
	DirectConfiguration
	mu        sync.Mutex
	reads     map[string]int
	mutations int
}

const tlsCertificateFixtureKind = "kubernetes.io/tls"

func (d *tlsDirectTest) GetSecretCertificate(_ context.Context, _, namespace, name string) (dr.SecretCertificateView, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.reads[namespace+"/"+name]++
	return dr.SecretCertificateView{Name: name, Namespace: namespace, SecretType: tlsCertificateFixtureKind, Status: "available", Fingerprint: strings.Repeat("0", 64), NotAfter: time.Now().AddDate(0, 0, 9).Format(time.RFC3339)}, nil
}

func (d *tlsDirectTest) ListTLSCertificateManagers(context.Context, string, string) (cr.TLSCertificateManagerList, error) {
	failedAt := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	return cr.TLSCertificateManagerList{Available: true, Items: []cr.TLSCertificateBinding{{SecretName: "shared", Manager: cr.TLSCertificateManager{
		Namespace: "team", Name: "managed", UID: "uid", ResourceVersion: "rv", Ready: "False", LastFailureTime: &failedAt,
	}}}}, nil
}

func (d *tlsDirectTest) RetryTLSCertificate(_ context.Context, _ string, req cr.TLSCertificateRetryRequest) (cr.TLSCertificateRetryResult, error) {
	d.mutations++
	return cr.TLSCertificateRetryResult{Outcome: "accepted", Certificate: cr.TLSCertificateManager{Name: req.Name, Namespace: req.Namespace, UID: req.UID, ResourceVersion: "rv2"}}, nil
}

type tlsTopologyTest struct{}

func (tlsTopologyTest) NetworkTopologySnapshot(_ context.Context, cluster string, req cr.NetworkTopologySnapshotRequest) (cr.NetworkTopologySnapshot, error) {
	result := cr.NetworkTopologySnapshot{}
	for _, q := range req.Queries {
		entry := cr.NetworkTopologySourceResult{Coverage: cr.NetworkTopologyCoverage{SourceID: q.SourceID, Namespace: q.Namespace, Name: q.Name, State: "available"}}
		if q.SourceID != "kubernetes.ingresses" {
			result.Sources = append(result.Sources, entry)
			continue
		}
		for _, item := range []struct{ source, secret string }{{"visible", "shared"}, {"visible-two", "shared"}, {"visible-three", "blocked"}, {"hidden", "hidden-target"}} {
			if q.Name != "" && q.Name != item.source {
				continue
			}
			body, _ := json.Marshal(map[string]any{
				"metadata": map[string]any{"namespace": "team", "name": item.source, "uid": item.source},
				"spec":     map[string]any{"tls": []any{map[string]any{"secretName": item.secret, "hosts": []string{"web.example.test"}}}},
			})
			entry.Objects = append(entry.Objects, cr.NetworkTopologySourceObject{Resource: cr.ResourceRef{ClusterID: cluster, Namespace: "team", Name: item.source, UID: item.source, Kind: "Ingress", APIVersion: "networking.k8s.io/v1"}, Content: string(body)})
		}
		result.Sources = append(result.Sources, entry)
	}
	return result, nil
}

func tlsTestNetwork(direct *tlsDirectTest, retry bool) *Network {
	return &Network{resourceAccess: &resourceAccess{
		resolver: stubConnectionResolver{connection: dc.Connection{Summary: dc.Summary{ID: "c", ConnectionMode: dc.ConnectionModeDirectKubeconfig}}},
		audit:    discardAuditRecorder{},
		authorizer: rbacGraphTestAuthorizer(func(req da.Request) da.Decision {
			allowed := false
			switch req.Resource.Kind {
			case "Ingress":
				allowed = req.Resource.Name != "hidden"
			case "Secret":
				allowed = req.Resource.Name == "shared" && req.Namespace.Namespace == "team"
			case "Certificate":
				switch req.Action {
				case da.ActionView:
					allowed = req.PermissionKey == resourcePermissionKey("configuration", "Secret", da.ActionView) &&
						req.Resource.Group == "extensions" && req.Resource.Name == "managed"
				case da.ActionRetry:
					allowed = retry && req.PermissionKey == cr.TLSCertificateRetryAction && req.Resource.Name == "managed"
				}
			}
			return da.Decision{Allowed: allowed}
		}),
	}, directConfig: direct, topologyDirect: tlsTopologyTest{}}
}

func TestTLSCertificatePermissionsAndDeduplicatedPagination(t *testing.T) {
	direct := &tlsDirectTest{reads: map[string]int{}}
	network := tlsTestNetwork(direct, false)
	query := TLSCertificateQuery{ClusterID: "c", Namespace: "team", WindowDays: 30, Limit: 1}
	page := assertTLSFirstPage(t, network, query)
	if len(direct.reads) != 1 || direct.reads["team/shared"] != 1 {
		t.Fatalf("projected sources expanded target reads: %+v", direct.reads)
	}
	query.Cursor = page.NextCursor
	assertTLSSecondPage(t, network, query)
	query.State = "failed"
	if _, err := network.ListTLSCertificates(t.Context(), di.Principal{}, query); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("cursor reused for different scope: %v", err)
	}
	query.Cursor, query.State, query.SourceKind, query.SourceName = "", "", "Ingress", "hidden"
	if _, err := network.ListTLSCertificates(t.Context(), di.Principal{}, query); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("hidden source projected references: %v", err)
	}
}

func assertTLSFirstPage(t *testing.T, network *Network, query TLSCertificateQuery) TLSCertificatePage {
	t.Helper()
	page, err := network.ListTLSCertificates(t.Context(), di.Principal{}, query)
	if err != nil || page.Total != 2 || page.TotalReferences != 3 || page.Failed != 1 || page.Expiring30 != 1 || page.Expiring7 != 0 || len(page.Items) != 1 || page.Items[0].SecretName != "blocked" || page.Items[0].SecretReadable || page.Items[0].Manager != nil || page.NextCursor == "" {
		t.Fatalf("unexpected visible page: %+v %v", page, err)
	}
	return page
}

func assertTLSSecondPage(t *testing.T, network *Network, query TLSCertificateQuery) {
	t.Helper()
	page, err := network.ListTLSCertificates(t.Context(), di.Principal{}, query)
	if err != nil || len(page.Items) != 1 || page.Items[0].SecretName != "shared" || !page.Items[0].SecretReadable || page.Items[0].CanRetry || page.NextCursor != "" {
		t.Fatalf("unexpected second page: %+v %v", page, err)
	}
}

func TestTLSRetryRequiresExactScopedPermissionAndObservedManager(t *testing.T) {
	direct := &tlsDirectTest{reads: map[string]int{}}
	input := cr.TLSCertificateRetryRequest{Namespace: "team", Name: "managed", TLSCertificateRetryInput: cr.TLSCertificateRetryInput{UID: "uid", ResourceVersion: "rv", SecretName: "shared"}}
	if _, err := tlsTestNetwork(direct, false).RetryTLSCertificate(t.Context(), di.Principal{}, "c", input); !errors.Is(err, apperrors.ErrAccessDenied) || direct.mutations != 0 {
		t.Fatalf("missing named retry permission was bypassed: %v %d", err, direct.mutations)
	}
	network := tlsTestNetwork(direct, true)
	page, err := network.ListTLSCertificates(t.Context(), di.Principal{}, TLSCertificateQuery{ClusterID: "c", Namespace: "team", State: "failed", Limit: 25, WindowDays: 30})
	if err != nil || len(page.Items) != 1 || page.Items[0].State != "failed" || !page.Items[0].CanRetry {
		t.Fatalf("a failure reported through Ready and lastFailureTime must permit retry: %+v, %v", page, err)
	}
	stale := input
	stale.ResourceVersion = "stale"
	if _, err := network.RetryTLSCertificate(t.Context(), di.Principal{}, "c", stale); !errors.Is(err, apperrors.ErrConflict) || direct.mutations != 0 {
		t.Fatalf("stale retry was sent: %v %d", err, direct.mutations)
	}
	if got, err := network.RetryTLSCertificate(t.Context(), di.Principal{}, "c", input); err != nil || got.Outcome != "accepted" || direct.mutations != 1 {
		t.Fatalf("authorized retry result=%+v error=%v writes=%d", got, err, direct.mutations)
	}
}

type tlsOldAgent struct {
	NetworkAgent
	ConfigurationAgent
	reads int
}

func (agent *tlsOldAgent) GetSecretCertificate(_ context.Context, namespace, name string) (dr.SecretCertificateView, error) {
	agent.reads++
	return dr.SecretCertificateView{Name: name, Namespace: namespace, Status: "available", NotAfter: "2030-01-01T00:00:00Z"}, nil
}

func (agent *tlsOldAgent) NetworkTopologySnapshot(ctx context.Context, input cr.NetworkTopologySnapshotRequest) (cr.NetworkTopologySnapshot, error) {
	return (tlsTopologyTest{}).NetworkTopologySnapshot(ctx, "c", input)
}

func TestTLSCertificateOlderAgentKeepsAuthorizedSecretSummary(t *testing.T) {
	network := tlsTestNetwork(nil, true)
	old := &tlsOldAgent{}
	network.resourceAccess.resolver = stubConnectionResolver{connection: dc.Connection{Summary: dc.Summary{ID: "c", ConnectionMode: dc.ConnectionModeAgent}}}
	network.agent = func(dc.Connection) (NetworkAgent, error) { return old, nil }
	network.configuration = func(dc.Connection) (ConfigurationAgent, error) { return old, nil }
	network.topologyAgent = func(dc.Connection) (TopologySourceAgent, error) { return old, nil }
	page, err := network.ListTLSCertificates(t.Context(), di.Principal{}, TLSCertificateQuery{ClusterID: "c", Namespace: "team", SourceKind: "Ingress", SourceName: "visible", WindowDays: 30, Limit: 25})
	if err != nil || page.CertificateLifecycle || page.DegradedReason != "agent_unsupported" || len(page.Items) != 1 || page.Items[0].Certificate == nil || page.Items[0].CanRetry || page.Items[0].Manager != nil || old.reads != 1 {
		t.Fatalf("existing Secret summary lost during downgrade: page=%+v error=%v reads=%d", page, err, old.reads)
	}
}

func TestTLSCertificateSecretSummarySurvivesDeniedNamedCertificateView(t *testing.T) {
	direct := &tlsDirectTest{reads: map[string]int{}}
	network, view := tlsDeniedNamedCertificateViewNetwork(direct)
	page, err := network.ListTLSCertificates(t.Context(), di.Principal{}, TLSCertificateQuery{ClusterID: "c", Namespace: "team", WindowDays: 30, Limit: 25})
	if err != nil {
		t.Fatalf("unexpected page: %+v %v", page, err)
	}
	item := findTLSCertificateItem(t, page, "shared")
	secretKey := resourcePermissionKey("configuration", "Secret", da.ActionView)
	if view.Resource.Group != "extensions" || view.Resource.Kind != "Certificate" || view.Resource.Name != "managed" ||
		view.PermissionKey != secretKey || view.Namespace.Namespace != "team" || !view.RequireNamespaceLabels || !view.FailClosedOnUnknownResourceLabels {
		t.Fatalf("Certificate view did not use the named extensions policy with the Secret key: %+v", view)
	}
	if !item.SecretReadable || item.Certificate == nil || item.Certificate.Name != "shared" ||
		item.Manager != nil || item.ManagerStatus != "unavailable" || item.CanRetry || direct.reads["team/shared"] != 1 {
		t.Fatalf("denied Certificate view suppressed the authorized Secret summary: %+v reads=%v", *item, direct.reads)
	}
}

func tlsDeniedNamedCertificateViewNetwork(direct *tlsDirectTest) (*Network, *da.Request) {
	network := tlsTestNetwork(direct, true)
	var view da.Request
	network.authorizer = rbacGraphTestAuthorizer(func(req da.Request) da.Decision {
		allowed := false
		switch req.Resource.Kind {
		case "Ingress":
			allowed = req.Resource.Name != "hidden"
		case "Secret":
			allowed = req.Resource.Name == "shared" && req.Namespace.Namespace == "team"
		case "Certificate":
			if req.Action == da.ActionView {
				view = req
			}
		}
		return da.Decision{Allowed: allowed}
	})
	return network, &view
}

func findTLSCertificateItem(t *testing.T, page TLSCertificatePage, secretName string) *TLSCertificateItem {
	t.Helper()
	for i := range page.Items {
		if page.Items[i].SecretName == secretName {
			return &page.Items[i]
		}
	}
	t.Fatalf("authorized Secret summary %q missing from page: %+v", secretName, page)
	return nil
}

func TestTLSCertificateGatewayGrantMustMatchSourceAndTarget(t *testing.T) {
	source := TLSCertificateSource{Kind: "Gateway", Namespace: "apps", Name: "public"}
	target := tlsTarget{"certificates", "web"}
	grant := dr.ReferenceGrantDetailView{
		FromRefs: []dr.ReferenceGrantFromView{{Group: tlsGatewayAPIGroup, Kind: "Gateway", Namespace: "apps"}},
		ToRefs:   []dr.ReferenceGrantToView{{Group: "", Kind: "Secret", Name: "web"}},
	}
	if !tlsGrantMatches(grant, source, target) || tlsGrantMatches(grant, source, tlsTarget{"certificates", "other"}) {
		t.Fatal("grant matched the wrong target")
	}
	grant.FromRefs[0].Namespace = "other"
	if tlsGrantMatches(grant, source, target) {
		t.Fatal("grant matched the wrong source namespace")
	}
}

type tlsReferenceGrantReader struct {
	DirectGatewayReader
	detailReads []string
}

func (*tlsReferenceGrantReader) ListReferenceGrants(_ context.Context, _, namespace string) ([]dr.ReferenceGrantView, error) {
	return []dr.ReferenceGrantView{{Namespace: namespace, Name: "quoted-grant"}, {Namespace: namespace, Name: "hidden-grant"}}, nil
}

func (r *tlsReferenceGrantReader) GetReferenceGrantDetail(_ context.Context, _, namespace, name string) (dr.ReferenceGrantDetailView, error) {
	r.detailReads = append(r.detailReads, name)
	return dr.ReferenceGrantDetailView{
		ReferenceGrantView: dr.ReferenceGrantView{Namespace: namespace, Name: name},
		FromRefs:           []dr.ReferenceGrantFromView{{Group: tlsGatewayAPIGroup, Kind: "Gateway", Namespace: "apps"}},
		ToRefs:             []dr.ReferenceGrantToView{{Kind: "Secret", Name: "web"}},
	}, nil
}

func TestTLSCertificateReferenceGrantKeepsStrictNamedAccess(t *testing.T) {
	network := tlsTestNetwork(nil, false)
	reader := &tlsReferenceGrantReader{}
	network.gatewayReader = reader
	network.authorizer = rbacGraphTestAuthorizer(func(req da.Request) da.Decision {
		allowed := req.RequireNamespaceLabels && req.Namespace.Namespace == "certificates" && req.Resource.Kind == "ReferenceGrant" &&
			(req.Action == da.ActionList && req.Resource.Name == "" || req.Action == da.ActionView && req.Resource.Name == "quoted-grant" && req.FailClosedOnUnknownResourceLabels)
		return da.Decision{Allowed: allowed}
	})
	result := network.tlsReferenceGrants(t.Context(), di.Principal{}, "c", map[string]bool{"certificates": true})["certificates"]
	if len(reader.detailReads) != 1 || reader.detailReads[0] != "quoted-grant" || len(result.items) != 1 || result.complete {
		t.Fatalf("named grant lost or hidden grant read: %+v reads=%v", result, reader.detailReads)
	}
	if !tlsGrantMatches(result.items[0], TLSCertificateSource{Kind: "Gateway", Namespace: "apps"}, tlsTarget{"certificates", "web"}) {
		t.Fatal("the authorized cross-namespace grant did not match")
	}
}
