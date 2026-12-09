package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	contractresource "github.com/opensoha/soha/contracts/resource"
	domainapp "github.com/opensoha/soha/internal/domain/application"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type extendedRuntimeTargetsStub struct {
	stubTargetReader
	podList                                                  []domainresource.PodView
	serviceList                                              []domainresource.ServiceView
	ingressList                                              []domainresource.IngressView
	statefulSet                                              domainresource.StatefulSetDetailView
	daemonSet                                                domainresource.DaemonSetDetailView
	cronJob                                                  domainresource.CronJobDetailView
	job                                                      domainresource.JobDetailView
	source                                                   domainresource.ResourceSourceSnapshot
	relations                                                contractresource.ResourceRelationsView
	podErr, serviceErr, ingressErr, relationErr, statefulErr error
}

func (s *extendedRuntimeTargetsStub) ListPods(_ context.Context, _ domainidentity.Principal, _, _ string) ([]domainresource.PodView, error) {
	return s.podList, s.podErr
}
func (s *extendedRuntimeTargetsStub) ListServices(_ context.Context, _ domainidentity.Principal, _, _ string) ([]domainresource.ServiceView, error) {
	return s.serviceList, s.serviceErr
}
func (s *extendedRuntimeTargetsStub) ListIngresses(_ context.Context, _ domainidentity.Principal, _, _ string) ([]domainresource.IngressView, error) {
	return s.ingressList, s.ingressErr
}
func (s *extendedRuntimeTargetsStub) GetStatefulSetDetail(_ context.Context, _ domainidentity.Principal, _, _, _ string) (domainresource.StatefulSetDetailView, error) {
	return s.statefulSet, s.statefulErr
}
func (s *extendedRuntimeTargetsStub) GetDaemonSetDetail(_ context.Context, _ domainidentity.Principal, _, _, _ string) (domainresource.DaemonSetDetailView, error) {
	return s.daemonSet, nil
}
func (s *extendedRuntimeTargetsStub) GetCronJobDetail(_ context.Context, _ domainidentity.Principal, _, _, _ string) (domainresource.CronJobDetailView, error) {
	return s.cronJob, nil
}
func (s *extendedRuntimeTargetsStub) GetJobDetail(_ context.Context, _ domainidentity.Principal, _, _, _ string) (domainresource.JobDetailView, error) {
	return s.job, nil
}
func (s *extendedRuntimeTargetsStub) GetImportSource(_ context.Context, _ domainidentity.Principal, _, _, _, _, _ string) (domainresource.ResourceSourceSnapshot, error) {
	return s.source, nil
}
func (s *extendedRuntimeTargetsStub) AuthorizeImportManagement(_ context.Context, _ domainidentity.Principal, _, _, _, _ string) error {
	return nil
}
func (s *extendedRuntimeTargetsStub) GetApplicationResourceRelations(_ context.Context, _ domainidentity.Principal, _ domainresource.ResourceSourceSnapshot, _ contractresource.RelationConfig) (contractresource.ResourceRelationsView, error) {
	return s.relations, s.relationErr
}

func workloadRuntimeTestSource(now time.Time, kind, name, uid, crd string) domainresource.ResourceSourceSnapshot {
	return domainresource.ResourceSourceSnapshot{
		Resource:   domainresource.ResourceRef{ClusterID: "c1", Namespace: "team", APIVersion: "apps/v1", Kind: kind, Name: name, UID: uid},
		SpecDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		CRDName:    crd,
		ObservedAt: now.Format(time.RFC3339),
	}
}

func mustMarshalRuntimeJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestGetApplicationWorkloadRuntimeDetailSupportsAllWorkloadKindsAndEndpoints(t *testing.T) {
	now := time.Now().UTC()
	t.Run("statefulset projects headless service, ingress, http route and restart+scale", func(t *testing.T) {
		assertStatefulSetRuntimeDetail(t, now)
	})
	t.Run("daemonset allows only restart and never scale; observe_only clears actions", func(t *testing.T) {
		assertDaemonSetRuntimeDetail(t, now)
	})
	t.Run("cronjob and job expose honest actions and retain pods without selector", func(t *testing.T) {
		assertBatchWorkloadRuntimeDetail(t, now)
	})
}

func assertStatefulSetRuntimeDetail(t *testing.T, now time.Time) {
	t.Helper()
	src := workloadRuntimeTestSource(now, "StatefulSet", "db", "uid-sts", "")
	targets := &extendedRuntimeTargetsStub{
		serviceList: []domainresource.ServiceView{
			{Name: "db-headless", Namespace: "team", ClusterIP: "None", Ports: []string{"5432/TCP"}},
			{Name: "db-svc", Namespace: "team", ClusterIP: "10.43.0.12", Selector: map[string]string{"app": "db"}, Ports: []string{"5432/TCP"}},
		},
		ingressList: []domainresource.IngressView{
			{Name: "db-ing", Namespace: "team", Hosts: []string{"db.example.test"}, Address: "192.0.2.5", BackendServices: []string{"db-svc"}},
		},
		statefulSet: domainresource.StatefulSetDetailView{
			Name: "db", Namespace: "team", ServiceName: "db-headless", DesiredReplicas: 3, ReadyReplicas: 3,
			AllowedActions: []string{"view", "restart", "scale", "update"},
			Selector:       map[string]string{"app": "db"},
			Pods:           []domainresource.PodView{{Name: "db-0", Namespace: "team", Labels: map[string]string{"app": "db"}}},
		},
		source: src,
		relations: contractresource.ResourceRelationsView{
			Nodes: []contractresource.RelationNode{
				{Resource: contractresource.ResourceRef{ClusterID: "c1", Namespace: "team", Kind: "HTTPRoute", Name: "db-route"}},
			},
		},
	}
	binding := domaincatalog.ApplicationEnvironment{
		ID: "env-1", ApplicationID: "app-1", EnvironmentID: "dev",
		Targets: []domaincatalog.ReleaseTarget{{
			ID: "t-sts", ApplicationEnvironmentID: "env-1", ClusterID: "c1", Namespace: "team",
			WorkloadKind: "StatefulSet", WorkloadName: "db", Enabled: true, ExecutorKind: "k8s_job_runner",
			Metadata: map[string]any{"importSource": "kubernetes", "ownershipMode": "managed", "resourceSource": mustMarshalRuntimeJSON(t, src)},
		}},
	}
	svc := New(stubApplicationReader{app: domainapp.App{ID: "app-1"}}, stubCatalogReader{bindings: []domaincatalog.ApplicationEnvironment{binding}}, stubBuildReader{}, stubWorkflowReader{}, stubReleaseReader{}, stubRepository{}, nil, targets, nil)
	detail, err := svc.GetApplicationWorkloadRuntimeDetail(t.Context(), domainidentity.Principal{}, "app-1", "env-1", "db")
	if err != nil {
		t.Fatalf("GetApplicationWorkloadRuntimeDetail error: %v", err)
	}
	if len(detail.Services) != 2 || len(detail.Ingresses) != 1 || detail.Ingresses[0].Address != "192.0.2.5" {
		t.Fatalf("unexpected endpoints: services=%+v ingresses=%+v", detail.Services, detail.Ingresses)
	}
	if !slices.ContainsFunc(detail.Deployment.RelatedResources, func(r domainresource.WorkloadRelationView) bool { return r.Kind == "HTTPRoute" && r.Name == "db-route" }) {
		t.Fatalf("expected HTTPRoute in relatedResources: %+v", detail.Deployment.RelatedResources)
	}
	if !slices.Equal(detail.Deployment.AllowedActions, []string{"restart", "scale"}) {
		t.Fatalf("statefulset allowedActions = %v", detail.Deployment.AllowedActions)
	}
}

func assertDaemonSetRuntimeDetail(t *testing.T, now time.Time) {
	t.Helper()
	for _, tc := range []struct {
		name        string
		mode        string
		enabled     bool
		wantActions []string
	}{
		{name: "managed daemonset", mode: "managed", enabled: true, wantActions: []string{"restart"}},
		{name: "observe_only daemonset", mode: "observe_only", enabled: false, wantActions: nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := workloadRuntimeTestSource(now, "DaemonSet", "agent", "uid-ds", "")
			targets := &extendedRuntimeTargetsStub{
				daemonSet: domainresource.DaemonSetDetailView{
					Name: "agent", Namespace: "team", DesiredNumber: 2, ReadyNumber: 2,
					AllowedActions: []string{"view", "restart", "scale"},
					Selector:       map[string]string{"app": "agent"},
					Pods:           []domainresource.PodView{{Name: "agent-a", Namespace: "team", Labels: map[string]string{"app": "agent"}}},
				},
				source: src,
			}
			binding := domaincatalog.ApplicationEnvironment{
				ID: "env-1", ApplicationID: "app-1", EnvironmentID: "dev",
				Targets: []domaincatalog.ReleaseTarget{{
					ID: "t-ds", ApplicationEnvironmentID: "env-1", ClusterID: "c1", Namespace: "team",
					WorkloadKind: "DaemonSet", WorkloadName: "agent", Enabled: tc.enabled, ExecutorKind: tc.mode,
					Metadata: map[string]any{"importSource": "kubernetes", "ownershipMode": tc.mode, "resourceSource": mustMarshalRuntimeJSON(t, src)},
				}},
			}
			svc := New(stubApplicationReader{app: domainapp.App{ID: "app-1"}}, stubCatalogReader{bindings: []domaincatalog.ApplicationEnvironment{binding}}, stubBuildReader{}, stubWorkflowReader{}, stubReleaseReader{}, stubRepository{}, nil, targets, nil)
			detail, err := svc.GetApplicationWorkloadRuntimeDetail(t.Context(), domainidentity.Principal{}, "app-1", "env-1", "agent")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !slices.Equal(detail.Deployment.AllowedActions, tc.wantActions) {
				t.Fatalf("allowedActions = %v, want %v", detail.Deployment.AllowedActions, tc.wantActions)
			}
		})
	}
}

func assertBatchWorkloadRuntimeDetail(t *testing.T, now time.Time) {
	t.Helper()
	cronSrc := workloadRuntimeTestSource(now, "CronJob", "nightly", "uid-cj", "")
	jobSrc := workloadRuntimeTestSource(now, "Job", "migrate", "uid-job", "")
	targets := &extendedRuntimeTargetsStub{
		podList: []domainresource.PodView{
			{Name: "nightly-1-abc", Namespace: "team", Labels: map[string]string{"job-name": "nightly-1"}},
		},
		cronJob: domainresource.CronJobDetailView{
			Name: "nightly", Namespace: "team", Suspend: true,
			AllowedActions: []string{"view", "suspend", "create", "update"},
			Jobs:           []domainresource.JobView{{Name: "nightly-1"}},
		},
		job: domainresource.JobDetailView{
			Name: "migrate", Namespace: "team",
			AllowedActions: []string{"view", "create", "update"},
			Pods:           []domainresource.PodView{{Name: "migrate-xyz", Namespace: "team"}},
		},
		source: cronSrc,
	}
	binding := domaincatalog.ApplicationEnvironment{
		ID: "env-1", ApplicationID: "app-1", EnvironmentID: "dev",
		Targets: []domaincatalog.ReleaseTarget{
			{
				ID: "t-cj", ApplicationEnvironmentID: "env-1", ClusterID: "c1", Namespace: "team",
				WorkloadKind: "CronJob", WorkloadName: "nightly", Enabled: true, ExecutorKind: "k8s_job_runner",
				Metadata: map[string]any{"importSource": "kubernetes", "ownershipMode": "managed", "resourceSource": mustMarshalRuntimeJSON(t, cronSrc)},
			},
			{
				ID: "t-job", ApplicationEnvironmentID: "env-1", ClusterID: "c1", Namespace: "team",
				WorkloadKind: "Job", WorkloadName: "migrate", Enabled: true, ExecutorKind: "k8s_job_runner",
				Metadata: map[string]any{"importSource": "kubernetes", "ownershipMode": "managed", "resourceSource": mustMarshalRuntimeJSON(t, jobSrc)},
			},
		},
	}
	svc := New(stubApplicationReader{app: domainapp.App{ID: "app-1"}}, stubCatalogReader{bindings: []domaincatalog.ApplicationEnvironment{binding}}, stubBuildReader{}, stubWorkflowReader{}, stubReleaseReader{}, stubRepository{}, nil, targets, nil)
	cjDetail, err := svc.GetApplicationWorkloadRuntimeDetail(t.Context(), domainidentity.Principal{}, "app-1", "env-1", "nightly")
	if err != nil {
		t.Fatalf("cronjob error: %v", err)
	}
	if cjDetail.Deployment.Strategy != "Suspended" || len(cjDetail.Pods) != 1 || !slices.Equal(cjDetail.Deployment.AllowedActions, []string{"suspend", "trigger"}) {
		t.Fatalf("cronjob detail = strategy %q pods=%d actions=%v", cjDetail.Deployment.Strategy, len(cjDetail.Pods), cjDetail.Deployment.AllowedActions)
	}
	targets.source = jobSrc
	jobDetail, err := svc.GetApplicationWorkloadRuntimeDetail(t.Context(), domainidentity.Principal{}, "app-1", "env-1", "migrate")
	if err != nil {
		t.Fatalf("job error: %v", err)
	}
	if len(jobDetail.Pods) != 1 || !slices.Equal(jobDetail.Deployment.AllowedActions, []string{"rerun"}) {
		t.Fatalf("job detail = pods=%d actions=%v", len(jobDetail.Pods), jobDetail.Deployment.AllowedActions)
	}
}

func TestGetApplicationWorkloadRuntimeDetailDegradesOptionalReadsAndRespectsActions(t *testing.T) {
	for _, tc := range []struct {
		kind, executor string
		primaryErr     error
	}{
		{kind: "StatefulSet", executor: "k8s_job_runner"},
		{kind: "StatefulSet", executor: "k8s_job_runner", primaryErr: apperrors.ErrAccessDenied},
		{kind: "CronJob", executor: "k8s_job_runner"},
		{kind: "Deployment", executor: "observe_only"},
	} {
		name := tc.kind
		if tc.primaryErr != nil {
			name += "/primary read denied"
		}
		t.Run(name, func(t *testing.T) {
			source := domainresource.ResourceSourceSnapshot{
				Resource:   domainresource.ResourceRef{ClusterID: "c1", Namespace: "team", APIVersion: "apps/v1", Kind: tc.kind, Name: "db", UID: "uid-db"},
				SpecDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			}
			encoded, err := json.Marshal(source)
			if err != nil {
				t.Fatal(err)
			}
			target := domaincatalog.ReleaseTarget{
				ID: "target", ClusterID: "c1", Namespace: "team", WorkloadKind: tc.kind, WorkloadName: "db", ExecutorKind: tc.executor, Enabled: true,
				Metadata: map[string]any{"importSource": "kubernetes", "resourceSource": string(encoded)},
			}
			binding := domaincatalog.ApplicationEnvironment{ID: "env", ApplicationID: "app", Targets: []domaincatalog.ReleaseTarget{target}}
			targets := &extendedRuntimeTargetsStub{
				stubTargetReader: stubTargetReader{deploymentDetails: map[string]domainresource.DeploymentDetailView{
					"c1/team/db": {Name: "db", AllowedActions: []string{"view", "restart", "scale"}},
				}},
				statefulSet: domainresource.StatefulSetDetailView{Name: "db", AllowedActions: []string{"view"}},
				cronJob:     domainresource.CronJobDetailView{Name: "db", AllowedActions: []string{"view"}},
				source:      source,
				statefulErr: tc.primaryErr,
				serviceErr:  apperrors.ErrAccessDenied, ingressErr: apperrors.ErrAccessDenied, relationErr: apperrors.ErrUnsupportedOperation,
			}
			if tc.kind == "CronJob" {
				targets.podErr = apperrors.ErrAccessDenied
			}
			svc := New(stubApplicationReader{app: domainapp.App{ID: "app"}}, stubCatalogReader{bindings: []domaincatalog.ApplicationEnvironment{binding}}, stubBuildReader{}, stubWorkflowReader{}, stubReleaseReader{}, stubRepository{}, nil, targets, nil)
			detail, err := svc.GetApplicationWorkloadRuntimeDetail(t.Context(), domainidentity.Principal{}, "app", "env", "db")
			if !errors.Is(err, tc.primaryErr) {
				t.Fatalf("read error = %v, want %v", err, tc.primaryErr)
			}
			if tc.primaryErr == nil && (detail.Deployment.Name != "db" || len(detail.Services)+len(detail.Ingresses)+len(detail.Deployment.AllowedActions) != 0) {
				t.Fatalf("unexpected workload detail: %+v", detail)
			}
		})
	}
}
