package resource

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	cr "github.com/opensoha/soha/contracts/resource"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaccess "github.com/opensoha/soha/internal/domain/access"
	domaincluster "github.com/opensoha/soha/internal/domain/cluster"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainsettings "github.com/opensoha/soha/internal/domain/settings"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func TestNodeMetricsRequiresBothPermissionsAndClusterScope(t *testing.T) {
	connection := domaincluster.Connection{Summary: domaincluster.Summary{ID: "c"}}
	for _, test := range []struct {
		name, missing, scoped string
	}{
		{name: "both"},
		{name: "node permission only", missing: appaccess.PermPlatformNodesMetricsView},
		{name: "metrics permission only", missing: appaccess.PermPlatformNodesView},
		{name: "restricted node permission", scoped: appaccess.PermPlatformNodesView},
		{name: "restricted metrics permission", scoped: appaccess.PermPlatformNodesMetricsView},
	} {
		t.Run(test.name, func(t *testing.T) {
			authorizer := rbacGraphTestAuthorizer(func(req domainaccess.Request) domainaccess.Decision {
				switch req.PermissionKey {
				case appaccess.PermPlatformNodesView:
					if req.Resource.Group != "inventory" || req.Resource.Kind != "Node" {
						t.Fatalf("node authorization resource = %+v", req.Resource)
					}
				case appaccess.PermPlatformNodesMetricsView:
					if req.Resource.Group != "resource-monitoring" || req.Resource.Kind != "overview" {
						t.Fatalf("metrics authorization resource = %+v", req.Resource)
					}
				default:
					t.Fatalf("unexpected permission %q", req.PermissionKey)
				}
				decision := domainaccess.Decision{Allowed: req.PermissionKey != test.missing}
				if req.PermissionKey == test.scoped {
					decision.ResourceScope = &domainaccess.ResourceScope{LabelSelector: "team=a"}
				}
				return decision
			})
			inventory := &Inventory{resourceAccess: &resourceAccess{
				resolver: stubConnectionResolver{connection: connection}, authorizer: authorizer, audit: discardAuditRecorder{},
			}}
			_, err := inventory.authorizeNodeMetrics(t.Context(), domainidentity.Principal{}, "c")
			var want error
			if test.missing != "" || test.scoped != "" {
				want = apperrors.ErrAccessDenied
			}
			if !errors.Is(err, want) {
				t.Fatalf("authorizeNodeMetrics error = %v, want %v", err, want)
			}
		})
	}
}

func TestNodeMetricsWindowAndBudgetAreBoundedAndFair(t *testing.T) {
	now := time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC)
	window, err := normalizeNodeMetricsWindow(cr.NodeMetricsQuery{}, now)
	if err != nil {
		t.Fatal(err)
	}
	panels := len(nodeMetricsDefinitions("", ""))
	adjusted, count, truncated := fitMonitoringBudget(window, 500, panels)
	if truncated || count != 500 || adjusted.step <= 60 {
		t.Fatalf("default scope was not adapted fairly: %+v %d %v", adjusted, count, truncated)
	}
	points := int(adjusted.to.Sub(adjusted.from).Seconds())/adjusted.step + 1
	if points*count*panels > cr.ResourceMonitoringMaxTotalPoints {
		t.Fatal("total point budget exceeded")
	}
	window.from = now.Add(-24 * time.Hour)
	adjusted, count, truncated = fitMonitoringBudget(window, 500, panels)
	if !truncated || count >= 500 || adjusted.step > 3600 {
		t.Fatalf("hard budget not explicit: %+v %d %v", adjusted, count, truncated)
	}
	for _, input := range []cr.NodeMetricsQuery{{Node: "../node"}, {RangeMinutes: 1441}, {From: now.Format(time.RFC3339), To: now.Add(-time.Hour).Format(time.RFC3339)}} {
		if _, err := normalizeNodeMetricsWindow(input, now); err == nil {
			t.Fatalf("invalid query accepted: %+v", input)
		}
	}
}
func TestMonitoringMissingAndDuplicateSamplesNeverBecomeZeroOrDouble(t *testing.T) {
	window := monitoringWindow{from: time.Unix(1000, 0), to: time.Unix(1120, 0), step: 60}
	node := cr.ResourceMonitoringNode{NodeRef: cr.ResourceRef{Name: "n", UID: "uid"}, InternalIP: "10.0.0.1", OS: "linux"}
	cores := 1.0
	node.Capacity.CPUCores = &cores
	aliases := monitoringNodeAliases([]cr.ResourceMonitoringNode{node}, nil)
	definition := monitoringDefinition{key: "host.cpu.used", unit: "cores", perCPU: true}
	sample := func(job, value string) monitoringRawSeries {
		return monitoringRawSeries{Metric: map[string]string{"instance": "10.0.0.1:9100", "job": job, "cpu": "0"}, Values: [][]any{{float64(1000), value}, {float64(1120), "0"}}}
	}
	result := monitoringResult{quality: "valid", series: []monitoringRawSeries{sample("a", "0.5"), sample("b", "0.5")}}
	budget := 100
	panel := buildMonitoringPanel(definition, result, []cr.ResourceMonitoringNode{node}, aliases, window, &budget)
	series := panel.Series[0]
	if series.Points[0].Value == nil || *series.Points[0].Value != 0.5 || series.Points[1].Value != nil || series.Latest == nil || *series.Latest != 0 || series.Quality != "partial" {
		t.Fatalf("missing/zero/duplicate changed meaning: %+v", series)
	}
	cores = 2
	budget = 100
	panel = buildMonitoringPanel(definition, result, []cr.ResourceMonitoringNode{node}, aliases, window, &budget)
	if panel.Series[0].Latest != nil || panel.Series[0].ReasonCode != "cpu_coverage_incomplete" {
		t.Fatal("a CPU missing for the whole window became valid usage")
	}
	duplicate := node
	duplicate.NodeRef.Name = "other"
	aliases = monitoringNodeAliases([]cr.ResourceMonitoringNode{node, duplicate}, nil)
	if monitoringSeriesNode(map[string]string{"instance": "10.0.0.1:9100"}, aliases) != "" {
		t.Fatal("ambiguous host selected first node")
	}
}
func TestNodeMetricsIncludesEstablishedTCPGaugeInFixedPanels(t *testing.T) {
	want := []string{"host.cpu.used", "host.memory.used", "host.memory.total", "conntrack.entries", "conntrack.limit", "tcp.established", "pods.bound"}
	var keys []string
	for _, definition := range nodeMetricsDefinitions("cluster-a", "cluster") {
		keys = append(keys, definition.key)
		if !strings.Contains(definition.query, `cluster="cluster-a"`) {
			t.Fatal("cluster matcher missing")
		}
		if definition.key == "tcp.established" &&
			(definition.unit != "count" || definition.query != `node_netstat_Tcp_CurrEstab{cluster="cluster-a"}` || definition.ageQuery != "time()-timestamp("+definition.query+")") {
			t.Fatalf("TCP panel does not use a freshness-checked gauge: %+v", definition)
		}
	}
	if !slices.Equal(keys, want) {
		t.Fatalf("panel keys = %v, want %v", keys, want)
	}
	quality, _ := monitoringPrerequisites(true, "http://metrics", "cluster", 0, "error")
	if quality != "error" {
		t.Fatal("inventory error masked as empty")
	}
	quality, _ = monitoringPrerequisites(true, "http://metrics", "", 1, "valid")
	if quality != "" {
		t.Fatalf("dedicated source was blocked: %s", quality)
	}
}

func TestDedicatedMonitoringQueriesAndAcceptsUnlabeledSeries(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query().Get("query")
		for _, invalid := range []string{`"cluster-a"`, "{=", "{,", ",)"} {
			if strings.Contains(query, invalid) {
				t.Errorf("invalid dedicated source query: %s", query)
			}
		}
		_, _ = fmt.Fprint(w, `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"instance":"10.0.0.70:9100"},"values":[[1000,"1"]]}]}}`)
	}))
	defer server.Close()
	inventory := &Inventory{metricsSupport: &metricsSupport{httpClient: server.Client()}}
	ctx := context.WithValue(t.Context(), prometheusClusterKey{}, "cluster-a")
	settings := domainsettings.PrometheusSettings{BaseURL: server.URL}
	window := monitoringWindow{from: time.Unix(1000, 0), to: time.Unix(1060, 0), step: 60}
	results := inventory.queryMonitoringDefinitions(ctx, "cluster-a", settings, nodeMetricsDefinitions("cluster-a", ""), window)
	for key, result := range results {
		if result.quality != "valid" || len(result.series) != 1 {
			t.Errorf("%s rejected unlabeled series: %+v", key, result)
		}
	}
}

func TestNodeMetricsDropsPointsBeforeCurrentNodeWasCreated(t *testing.T) {
	window := monitoringWindow{from: time.Unix(1000, 0), to: time.Unix(1120, 0), step: 60}
	node := cr.ResourceMonitoringNode{
		NodeRef: cr.ResourceRef{Name: "n", UID: "current-uid"}, OS: "linux",
		CreatedAt: time.Unix(1090, 0).UTC().Format(time.RFC3339),
	}
	nodes := []cr.ResourceMonitoringNode{node}
	labels := map[string]string{"node": "n"}
	raw := monitoringRawSeries{Metric: labels, Values: [][]any{{float64(1000), "9"}, {float64(1060), "7"}, {float64(1120), "3"}}}
	ages := monitoringRawSeries{Metric: labels, Values: [][]any{{float64(1000), "0"}, {float64(1060), "0"}, {float64(1120), "0"}}}
	budget := 100
	definition := monitoringDefinition{key: "tcp.established", unit: "count", ageQuery: "age", linuxOnly: true}
	result := monitoringResult{quality: "valid", series: []monitoringRawSeries{raw}, age: []monitoringRawSeries{ages}}
	panel := buildMonitoringPanel(definition, result, nodes, monitoringNodeAliases(nodes, nil), window, &budget)
	series := panel.Series[0]
	if series.NodeRef.UID != "current-uid" || series.Points[0].Value != nil || series.Points[1].Value != nil || series.Latest == nil || *series.Latest != 3 {
		t.Fatalf("series included an earlier node incarnation or lost current data: %+v", series)
	}
}

func TestMonitoringRejectsWrongClusterPayloadEvenWithSameNodeName(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Query().Get("query"), `cluster="cluster-a"`) {
			t.Error("query removed cluster scope")
		}
		_, _ = fmt.Fprint(w, `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"cluster":"cluster-b","node":"same-name"},"values":[[1000,"99"]]}]}}`)
	}))
	defer server.Close()
	inventory := &Inventory{metricsSupport: &metricsSupport{httpClient: server.Client()}}
	ctx := context.WithValue(context.Background(), prometheusClusterKey{}, "cluster-a")
	result := inventory.queryMonitoringRange(ctx, domainsettings.PrometheusSettings{BaseURL: server.URL, ClusterLabel: "cluster"}, `node_nf_conntrack_entries{cluster="cluster-a"}`, monitoringWindow{from: time.Unix(1000, 0), to: time.Unix(1060, 0), step: 60})
	if result.quality != "partial" || result.reason != "cluster_identity_mismatch" || len(result.series) != 0 {
		t.Fatalf("cross-cluster values escaped: %+v", result)
	}
}
