package resource

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	contractresource "github.com/opensoha/soha/contracts/resource"
	domainaccess "github.com/opensoha/soha/internal/domain/access"
	domaincluster "github.com/opensoha/soha/internal/domain/cluster"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const finOpsDeploymentFixture = `
kind: Deployment
metadata:
  name: api
  namespace: team-a
  uid: deployment-uid
  generation: 2
  creationTimestamp: 2020-01-01T00:00:00Z
spec:
  replicas: 3
  selector:
    matchLabels: {app: api}
  template:
    metadata:
      labels: {app: api}
    spec:
      containers:
      - name: api
        resources:
          requests: {cpu: 1500m, memory: 256Mi}
          limits: {cpu: 2, memory: 512Mi}
status:
  observedGeneration: 2
  replicas: 3
  updatedReplicas: 3
  readyReplicas: 3
  availableReplicas: 3
  conditions:
  - type: Available
    status: 'True'
  - type: Progressing
    status: 'True'
    reason: NewReplicaSetAvailable
`

type finOpsGuardCase struct {
	name, replicaReason                                    string
	hpa, stock, wrongCluster, noReplicaEvidence, memoryGap bool
	pdbMin, pdbMax                                         string
	wantCPU, wantMemory, wantReplicas                      bool
}

var finOpsGuardCases = []finOpsGuardCase{
	{name: "enriched 14 days and healthy deployment", wantCPU: true, wantMemory: true, wantReplicas: true, replicaReason: "workload_traffic_slo_unverified"},
	{name: "PDB allows one reduction", pdbMax: "1", wantCPU: true, wantMemory: true, wantReplicas: true, replicaReason: "workload_traffic_slo_unverified"},
	{name: "PDB keeps all three", pdbMin: "100%", wantCPU: true, wantMemory: true, replicaReason: "pdb_blocks_reduction"},
	{name: "HPA excludes scale advice only", hpa: true, wantCPU: true, wantMemory: true, replicaReason: "hpa_present"},
	{name: "replica sample completeness requires replica count evidence", noReplicaEvidence: true, wantCPU: true, wantMemory: true, replicaReason: "insufficient_coverage"},
	{name: "partial memory signal independently excludes memory and replica advice", memoryGap: true, wantCPU: true, replicaReason: "insufficient_coverage"},
	{name: "stock owner metrics cannot establish same UID", stock: true, replicaReason: "historical_ownership_unverified"},
	{name: "prometheus cannot overrule cluster alias", wrongCluster: true, replicaReason: "prometheus_query_failed"},
}

func TestFinOpsAgentHistoryAndReplicaGuards(t *testing.T) {
	for _, test := range finOpsGuardCases {
		t.Run(test.name, func(t *testing.T) { assertFinOpsGuardCase(t, test) })
	}
}

func assertFinOpsGuardCase(t *testing.T, test finOpsGuardCase) {
	t.Helper()
	fixture := &finOpsAgentFixture{t: t, stock: test.stock, wrongCluster: test.wrongCluster, noReplicaEvidence: test.noReplicaEvidence, memoryGap: test.memoryGap, hpa: test.hpa, pdbMin: test.pdbMin, pdbMax: test.pdbMax}
	access := &finOpsAuthorizer{t: t}
	audit := &workloadAuditRecorder{}
	workloads := newFinOpsAgentService(t, fixture, access, audit)
	view, err := workloads.GetWorkloadFinOps(t.Context(), domainidentity.Principal{UserID: "viewer"}, "cluster-a", "team-a", "deployments", "api")
	if err != nil {
		t.Fatal(err)
	}
	if access.exactViews == 0 || len(view.Containers) != 1 || string(view.Kind) != "deployments" || view.WindowEnd.Sub(view.WindowStart) != 14*24*time.Hour || view.StepSeconds != 300 || view.MinimumCoverage != .9 {
		t.Fatalf("unexpected view: %+v", view)
	}
	if (view.Containers[0].CPU.SuggestedRequest != nil) != test.wantCPU || (view.Containers[0].Memory.SuggestedRequest != nil) != test.wantMemory || (view.Replicas.Suggested != nil) != test.wantReplicas || view.Replicas.Reason == nil || *view.Replicas.Reason != test.replicaReason {
		t.Fatalf("unexpected advice or reason: %+v", view)
	}
	assertFinOpsGuardSizing(t, view, test)
	if !test.wrongCluster {
		assertFinOpsDailyRanges(t, fixture.ranges, view.WindowStart)
	}
	last := audit.entries[len(audit.entries)-1]
	if last.ClusterID != "cluster-a" || last.ResourceName != "api" || last.Namespace != "team-a" || strings.Contains(last.Summary, "deployment-uid") {
		t.Fatalf("unexpected FinOps audit: %+v", last)
	}
}

func assertFinOpsDailyRanges(t *testing.T, ranges map[int64]int64, start time.Time) {
	t.Helper()
	if len(ranges) != finOpsDays {
		t.Fatalf("used %d matching transport windows", len(ranges))
	}
	for _, window := range finOpsWindows(start.Add(finOpsStep)) {
		if ranges[window.from.Unix()] != window.to.Unix() {
			t.Errorf("missing day range %v", window)
		}
	}
}

func assertFinOpsGuardSizing(t *testing.T, view sohaapi.KubernetesWorkloadFinOps, test finOpsGuardCase) {
	t.Helper()
	cpu, memory := view.Containers[0].CPU, view.Containers[0].Memory
	if test.wantCPU && (*cpu.Percentile != 600 || *cpu.SuggestedRequest != 780 || *cpu.EstimatedRelease != 720 || *cpu.Coverage != 1.0) {
		t.Fatalf("incorrect CPU sizing: %+v", cpu)
	}
	if test.wantMemory && (*memory.Percentile != 20 || *memory.SuggestedRequest != 26 || *memory.Coverage != 1.0) {
		t.Fatalf("incorrect memory sizing: %+v", memory)
	}
	if test.wantReplicas && (*view.Replicas.Suggested != 2 || view.Replicas.Confidence != "low" || *view.Replicas.CPUP99Millicores != 1800 || *view.Replicas.MemoryP99Bytes != 60) {
		t.Fatalf("incorrect replica trial: %+v", view.Replicas)
	}
	if test.memoryGap && (memory.Coverage == nil || *memory.Coverage != 0.5 || memory.Reason == nil || *memory.Reason != "insufficient_coverage") {
		t.Fatalf("expected measured memory coverage gap: %+v", memory)
	}
}

func TestFinOpsCPUQueryAggregatesDistinctCoresAndPrefersTotals(t *testing.T) {
	identity := "cluster,namespace,pod,uid,container"
	query := finOpsContainerCPUQuery(func(metric, labels string) string {
		return monitoringSelector(metric, `cluster="cluster-alias",namespace="team-a"`, labels)
	}, identity)
	for _, clause := range []string{
		"max by (" + identity + ")",
		`cpu=~"total|"`,
		"or on (" + identity + ") sum by (" + identity + ") (max by (" + identity + ",cpu)",
		`cpu!="total",cpu!=""`,
		`"uid", "$1-$2-$3-$4-$5", "id"`,
	} {
		if !strings.Contains(query, clause) {
			t.Errorf("missing CPU aggregation clause %q in %s", clause, query)
		}
	}
	if strings.Count(query, `cluster="cluster-alias",namespace="team-a"`) != 4 {
		t.Fatalf("rate and sample age selectors must use matching cluster and namespace constraints: %s", query)
	}
}

func TestFinOpsUnavailableKeepsResourceReasonForStatefulSet(t *testing.T) {
	view := buildFinOpsView(time.Now(), "statefulsets", "team-a", "db", finOpsWorkload{})
	view.Containers = append(view.Containers, sohaapi.KubernetesFinOpsContainer{Name: "db"})
	finOpsUnavailable(&view, "historical_ownership_unverified")
	if *view.Containers[0].CPU.Reason != "historical_ownership_unverified" ||
		*view.Containers[0].Memory.Reason != "historical_ownership_unverified" || *view.Replicas.Reason != "replicas_not_supported" {
		t.Fatalf("resource/replica reasons are not independent: %+v", view)
	}
}

func TestFinOpsScopeAndUnknownProtectionFailClosed(t *testing.T) {
	for _, test := range []struct{ blockedKind, expectedReason string }{
		{blockedKind: "Deployment"},
		{blockedKind: "HorizontalPodAutoscaler", expectedReason: "hpa_unverified"},
		{blockedKind: "PodDisruptionBudget", expectedReason: "pdb_unverified"},
	} {
		t.Run(test.blockedKind, func(t *testing.T) {
			fixture := &finOpsAgentFixture{t: t}
			audit := &workloadAuditRecorder{}
			workloads := newFinOpsAgentService(t, fixture, &finOpsAuthorizer{t: t, blockedKind: test.blockedKind}, audit)
			view, err := workloads.GetWorkloadFinOps(t.Context(), domainidentity.Principal{}, "cluster-a", "team-a", "deployments", "api")
			if test.blockedKind == "Deployment" {
				if !errors.Is(err, apperrors.ErrAccessDenied) || fixture.yamlReads != 0 || len(fixture.ranges) != 0 {
					t.Fatalf("unauthorized workload was read: %v, YAML=%d, Prometheus=%d", err, fixture.yamlReads, len(fixture.ranges))
				}
				return
			}
			if err != nil || view.Replicas.Suggested != nil || view.Replicas.Reason == nil || *view.Replicas.Reason != test.expectedReason {
				t.Fatalf("unreadable protection allowed advice: %+v, error %v", view.Replicas, err)
			}
		})
	}
}

func TestFinOpsSampleIdentityAndRollout(t *testing.T) {
	start := time.Unix(1800, 0)
	window := finOpsWindows(start)[0]
	rows := finOpsFixtureSeries(start.Unix(), start.Add(finOpsStep).Unix(), "cluster-alias", false, false)
	rows[1].Metric["uid"] = "recreated-pod-uid"
	rows[2].Values[0][0] = float64(start.Unix() + 1)
	rows[4].Metric["namespace"] = "other-team"
	history := finOpsSegment(rows, map[string]struct{}{"api": {}}, "deployment-uid", "team-a", window, start, 3)
	if history.ownerPoints != 2 || len(history.containers["api"].cpu) != 0 || len(history.containers["api"].memory) != 1 || len(history.replicas.cpu) != 0 {
		t.Fatalf("incorrectly accepted unmatched, shifted or cross-namespace samples: %+v", history)
	}
	workload, err := readFinOpsWorkload(domainresource.ResourceYAMLView{Kind: "Deployment", Namespace: "team-a", Name: "api", Content: finOpsDeploymentFixture}, "Deployment", "team-a", "api")
	if err != nil || finOpsDeploymentGuard(workload) != "" {
		t.Fatalf("healthy fixture is not accepted: %v", err)
	}
	workload.Status.UpdatedReplicas--
	if reason := finOpsDeploymentGuard(workload); reason != "deployment_not_stable" {
		t.Fatalf("rollout accepted: %q", reason)
	}
}

type finOpsAuthorizer struct {
	t           *testing.T
	blockedKind string
	exactViews  int
}

func (a *finOpsAuthorizer) Authorize(_ context.Context, request domainaccess.Request) (domainaccess.Decision, error) {
	if request.Cluster.ClusterID != "cluster-a" || request.Namespace.Namespace != "team-a" {
		a.t.Errorf("unexpected scope %q/%q", request.Cluster.ClusterID, request.Namespace.Namespace)
	}
	if request.Resource.Kind == "Deployment" && request.Action == domainaccess.ActionView && request.Resource.Name != "" {
		a.exactViews++
		if request.Resource.Name != "api" || !request.FailClosedOnUnknownResourceLabels {
			a.t.Errorf("unexpected exact authorization %+v", request.Resource)
		}
	}
	if (request.Resource.Kind == "HorizontalPodAutoscaler" || request.Resource.Kind == "PodDisruptionBudget") && request.Action == domainaccess.ActionList && !request.RequireWholeResourceCollection {
		a.t.Errorf("collection authorization not requested %+v", request.Resource)
	}
	return domainaccess.Decision{Allowed: request.Resource.Kind != a.blockedKind}, nil
}

type finOpsAgentFixture struct {
	WorkloadAgent
	GenericResourceAgent
	t                                                      *testing.T
	stock, hpa, wrongCluster, noReplicaEvidence, memoryGap bool
	pdbMin, pdbMax                                         string
	mu                                                     sync.Mutex
	ranges                                                 map[int64]int64
	yamlReads                                              int
}

func (f *finOpsAgentFixture) GetResourceYAML(_ context.Context, namespace, kind, name string) (domainresource.ResourceYAMLView, error) {
	f.yamlReads++
	if namespace == "team-a" && kind == "Deployment" && name == "api" {
		return domainresource.ResourceYAMLView{Kind: kind, Namespace: namespace, Name: name, Content: finOpsDeploymentFixture}, nil
	}
	if namespace == "team-a" && kind == "PodDisruptionBudget" && name == "keep-api" {
		budget := "minAvailable: " + strconv.Quote(f.pdbMin)
		if f.pdbMax != "" {
			budget = "maxUnavailable: " + strconv.Quote(f.pdbMax)
		}
		content := `kind: PodDisruptionBudget
metadata: {name: keep-api, namespace: team-a, generation: 4}
spec:
  selector:
    matchLabels: {app: api}
  ` + budget + `
status: {observedGeneration: 4, currentHealthy: 3, desiredHealthy: 2, expectedPods: 3, disruptionsAllowed: 1}
`
		return domainresource.ResourceYAMLView{Kind: kind, Namespace: namespace, Name: name, Content: content}, nil
	}
	return domainresource.ResourceYAMLView{}, fmt.Errorf("unexpected fixture read %s/%s/%s", namespace, kind, name)
}

func (f *finOpsAgentFixture) ListHorizontalPodAutoscalers(_ context.Context, namespace string) ([]domainresource.HorizontalPodAutoscalerView, error) {
	if f.hpa {
		return []domainresource.HorizontalPodAutoscalerView{{Namespace: namespace, TargetRef: "Deployment/api"}}, nil
	}
	return nil, nil
}

func (f *finOpsAgentFixture) ListPodDisruptionBudgets(_ context.Context, namespace string) ([]domainresource.PodDisruptionBudgetView, error) {
	if f.pdbMin != "" || f.pdbMax != "" {
		return []domainresource.PodDisruptionBudgetView{{Namespace: namespace, Name: "keep-api"}}, nil
	}
	return nil, nil
}

func (f *finOpsAgentFixture) QueryPrometheus(_ context.Context, query contractresource.PrometheusQuery) (json.RawMessage, error) {
	if query.Endpoint != "http://fixture-prometheus.invalid" || query.Kind != "range" || query.Step != 300 || (query.End-query.Start)/query.Step != 287 ||
		!strings.Contains(query.Query, `cluster="cluster-alias"`) || !strings.Contains(query.Query, `namespace="team-a"`) ||
		!strings.Contains(query.Query, `owner_uid="deployment-uid"`) || !strings.Contains(query.Query, `kube_replicaset_owner`) || len(query.Query) > 16384 {
		return nil, fmt.Errorf("unexpected Prometheus query: %+v", query)
	}
	f.mu.Lock()
	if f.ranges == nil {
		f.ranges = map[int64]int64{}
	}
	if _, duplicate := f.ranges[query.Start]; duplicate {
		f.t.Errorf("duplicate window %d", query.Start)
	}
	f.ranges[query.Start] = query.End
	f.mu.Unlock()
	var result []monitoringRawSeries
	if !f.stock {
		cluster := "cluster-alias"
		if f.wrongCluster {
			cluster = "other-cluster"
		}
		result = finOpsFixtureSeries(query.Start, query.End, cluster, f.noReplicaEvidence, f.memoryGap)
	}
	return json.Marshal(map[string]any{"status": "success", "data": map[string]any{"resultType": "matrix", "result": result}})
}

func finOpsFixtureSeries(start, end int64, cluster string, noReplicaEvidence, memoryGap bool) []monitoringRawSeries {
	var output []monitoringRawSeries
	for _, pod := range []string{"api-a", "api-b", "api-c"} {
		for _, signal := range []struct{ key, value string }{{"owner", "1"}, {"cpu", strconv.Itoa(300 + 300)}, {"memory", "20"}} {
			item := monitoringRawSeries{Metric: map[string]string{"cluster": cluster, "namespace": "team-a", "pod": pod, "uid": "uid-" + pod, "workload_uid": "deployment-uid", finOpsSignalLabel: signal.key}}
			if signal.key != "owner" {
				item.Metric["container"] = "api"
			}
			for timestamp := start; timestamp <= end; timestamp += 300 {
				if signal.key == "memory" && memoryGap && (timestamp-start)%600 != 0 {
					continue
				}
				item.Values = append(item.Values, []any{float64(timestamp), signal.value})
			}
			output = append(output, item)
		}
	}
	if !noReplicaEvidence {
		item := monitoringRawSeries{Metric: map[string]string{"cluster": cluster, "namespace": "team-a", "workload_uid": "deployment-uid", finOpsSignalLabel: "replicas"}}
		for timestamp := start; timestamp <= end; timestamp += 300 {
			item.Values = append(item.Values, []any{float64(timestamp), "3"})
		}
		output = append(output, item)
	}
	return output
}

func newFinOpsAgentService(t *testing.T, fixture *finOpsAgentFixture, access *finOpsAuthorizer, audit *workloadAuditRecorder) *Workloads {
	t.Helper()
	connection := domaincluster.Connection{Summary: domaincluster.Summary{ID: "cluster-a", ConnectionMode: domaincluster.ConnectionModeAgent}, Metadata: map[string]any{"prometheus_transport": "agent", "prometheus_url": "http://fixture-prometheus.invalid", "prometheus_cluster_label": "cluster", "prometheus_cluster_label_value": "cluster-alias"}}
	return New(Dependencies{
		Connections: stubConnectionResolver{connection: connection},
		Authorizer:  access, Audit: audit,
		Agents: AgentClients{
			Generic:    func(domaincluster.Connection) (GenericResourceAgent, error) { return fixture, nil },
			Workloads:  func(domaincluster.Connection) (WorkloadAgent, error) { return fixture, nil },
			Prometheus: func(domaincluster.Connection) (PrometheusAgent, error) { return fixture, nil },
		},
	}).Workloads()
}
