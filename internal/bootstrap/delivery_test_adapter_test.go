package bootstrap

import (
	"context"
	"strings"
	"testing"
	"time"

	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/stretchr/testify/require"
)

type fakeDeliveryTestRuntimeReader struct {
	summaries map[string]domaindelivery.ApplicationEnvironmentRuntimeSummary
	details   map[string]domaindelivery.ApplicationWorkloadRuntimeDetail
	detailErr map[string]error
	refs      map[string]domaindelivery.ServiceReference
	refErr    map[string]error
}

func (f *fakeDeliveryTestRuntimeReader) GetApplicationEnvironmentRuntimeSummary(_ context.Context, _ domainidentity.Principal, _, bindingID string) (domaindelivery.ApplicationEnvironmentRuntimeSummary, error) {
	summary, ok := f.summaries[bindingID]
	if !ok {
		return domaindelivery.ApplicationEnvironmentRuntimeSummary{}, apperrors.ErrNotFound
	}
	return summary, nil
}

func (f *fakeDeliveryTestRuntimeReader) GetApplicationWorkloadRuntimeDetail(_ context.Context, _ domainidentity.Principal, _, bindingID, workloadName string) (domaindelivery.ApplicationWorkloadRuntimeDetail, error) {
	key := bindingID + "/" + workloadName
	if err, ok := f.detailErr[key]; ok {
		return domaindelivery.ApplicationWorkloadRuntimeDetail{}, err
	}
	detail, ok := f.details[key]
	if !ok {
		return domaindelivery.ApplicationWorkloadRuntimeDetail{}, apperrors.ErrNotFound
	}
	return detail, nil
}

func (f *fakeDeliveryTestRuntimeReader) GetEnvironmentServiceReference(_ context.Context, _ domainidentity.Principal, consumerID, serviceID string) (domaindelivery.ServiceReference, error) {
	key := consumerID + "/" + serviceID
	if err := f.refErr[key]; err != nil {
		return domaindelivery.ServiceReference{}, err
	}
	ref, ok := f.refs[key]
	if !ok {
		return domaindelivery.ServiceReference{}, apperrors.ErrNotFound
	}
	return ref, nil
}

type fakeDeliveryTestGatewayReader struct {
	httpRoutes []domainresource.HTTPRouteView
	grpcRoutes []domainresource.GRPCRouteView
	httpErr    error
	grpcErr    error
}

func (f *fakeDeliveryTestGatewayReader) ListHTTPRoutes(_ context.Context, _ domainidentity.Principal, _, _ string) ([]domainresource.HTTPRouteView, error) {
	return f.httpRoutes, f.httpErr
}

func (f *fakeDeliveryTestGatewayReader) ListGRPCRoutes(_ context.Context, _ domainidentity.Principal, _, _ string) ([]domainresource.GRPCRouteView, error) {
	return f.grpcRoutes, f.grpcErr
}

func TestDeliveryTestRuntimeAdapterTargetProofAndEndpoints(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	digest := "sha256:" + strings.Repeat("a", 64)
	binding := domaincatalog.ApplicationEnvironment{ID: "env-test-a", ApplicationID: "app-1", EnvironmentKey: "TestA"}
	reader := &fakeDeliveryTestRuntimeReader{
		summaries: map[string]domaindelivery.ApplicationEnvironmentRuntimeSummary{
			"env-test-a": {
				ObservedAt: now,
				Environment: domaindelivery.ApplicationRuntimeEnvironment{
					Targets: []domaincatalog.ReleaseTarget{
						{ID: "t-orders", ServiceID: "svc-orders", ExecutorKind: "k8s_manifest", WorkloadKind: "Deployment", WorkloadName: "orders"},
						{ID: "t-cron", ServiceID: "svc-cron", ExecutorKind: "k8s_manifest", WorkloadKind: "CronJob", WorkloadName: "nightly-sync"},
					},
					Workloads: []domaindelivery.ApplicationRuntimeWorkload{
						{TargetID: "t-orders", ServiceID: "svc-orders", ServiceKey: "orders", ClusterID: "c1", Namespace: "test-a", WorkloadKind: "Deployment", WorkloadName: "orders"},
						{TargetID: "t-cron", ServiceID: "svc-cron", ServiceKey: "nightly", ClusterID: "c1", Namespace: "test-a", WorkloadKind: "CronJob", WorkloadName: "nightly-sync"},
					},
				},
			},
		},
		details: map[string]domaindelivery.ApplicationWorkloadRuntimeDetail{
			"env-test-a/orders": {
				Deployment: domainresource.DeploymentDetailView{
					Name: "orders", Namespace: "test-a", UID: "deployment-uid", ObservedGeneration: 5,
					Containers: []domainresource.WorkloadContainerView{
						{Name: "orders", Image: "registry.local/orders@sha256:v1"},
					},
				},
				Pods: []domainresource.PodView{proofPod("test-a", "orders", "docker-pullable://registry.local/orders@"+digest)},
				Services: []domainresource.ServiceView{
					{Name: "orders-svc", Namespace: "test-a", PortMappings: []domainresource.ServicePortView{{Name: "http", Port: 8080}}},
				},
				Ingresses: []domainresource.IngressView{
					{Name: "orders-ing", Namespace: "test-a", Hosts: []string{"orders.test.local"}},
				},
			},
			"env-test-a/nightly-sync": {
				Deployment: domainresource.DeploymentDetailView{Name: "nightly-sync", Namespace: "test-a"},
			},
		},
	}
	gateway := &fakeDeliveryTestGatewayReader{
		httpRoutes: []domainresource.HTTPRouteView{
			{Name: "orders-route", Namespace: "test-a", Hostnames: []string{"gw.orders.test.local"}, BackendServices: []string{"orders-svc:8080"}},
		},
	}
	adapter := newDeliveryTestRuntimeAdapter(reader, gateway)

	snapshots, err := adapter.ObserveTargetSnapshots(t.Context(), domainidentity.Principal{}, binding, "svc-orders")
	require.NoError(t, err)
	require.Len(t, snapshots, 1)
	require.Equal(t, []string{digest}, snapshots[0].ObservedDigests)
	require.Equal(t, "local", snapshots[0].SlotBindingMode)
	require.Equal(t, "svc-orders", snapshots[0].ServiceID)
	require.Equal(t, "deployment-uid", snapshots[0].ResourceUID)
	require.EqualValues(t, 5, snapshots[0].ObservedGeneration)
	require.Equal(t, 1, snapshots[0].ReadyPodCount)
	require.Equal(t, []string{digest}, snapshots[0].ContainerDigests["orders"])

	endpoints, warnings, err := adapter.ResolveServiceEndpoints(t.Context(), domainidentity.Principal{}, binding, "svc-orders")
	require.NoError(t, err)
	require.Empty(t, warnings)
	require.Len(t, endpoints, 3)
	require.Equal(t, "http://orders-svc.test-a.svc.cluster.local:8080", endpoints[0].URL)
	require.Equal(t, "https://orders.test.local", endpoints[1].URL)
	require.Equal(t, "https://gw.orders.test.local", endpoints[2].URL)

	cronEndpoints, cronWarnings, err := adapter.ResolveServiceEndpoints(t.Context(), domainidentity.Principal{}, binding, "svc-cron")
	require.NoError(t, err)
	require.Empty(t, cronWarnings)
	require.Empty(t, cronEndpoints)
}

func TestDeliveryTestRuntimeAdapterReferenceAndRBACDegradation(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	digest := "sha256:" + strings.Repeat("b", 64)
	consumer := domaincatalog.ApplicationEnvironment{ID: "env-consumer", ApplicationID: "app-1"}
	reader := &fakeDeliveryTestRuntimeReader{
		refs: map[string]domaindelivery.ServiceReference{
			"env-consumer/svc-orders": {
				ID:       "ref-1",
				Revision: 7,
				Preview: domaindelivery.ServiceReferencePreview{
					Source: domaindelivery.ServiceReferenceScope{ApplicationEnvironmentID: "env-source"},
					Targets: []domaindelivery.ServiceReferenceTarget{{
						TargetID: "t-src", Resources: []domaindelivery.ServiceReferenceResource{{SpecDigest: "expected-only"}},
					}},
					ObservedAt: now,
				},
			},
		},
		summaries: map[string]domaindelivery.ApplicationEnvironmentRuntimeSummary{
			"env-source": {
				ObservedAt: now,
				Environment: domaindelivery.ApplicationRuntimeEnvironment{
					Targets: []domaincatalog.ReleaseTarget{
						{ID: "t-src", ServiceID: "svc-orders", ClusterID: "c1", Namespace: "prod", WorkloadKind: "Deployment", WorkloadName: "orders"},
					},
					Workloads: []domaindelivery.ApplicationRuntimeWorkload{
						{ServiceID: "svc-orders", ServiceKey: "orders", ClusterID: "c1", Namespace: "prod", WorkloadKind: "Deployment", WorkloadName: "orders"},
					},
				},
			},
		},
		details: map[string]domaindelivery.ApplicationWorkloadRuntimeDetail{
			"env-source/orders": {
				Deployment: domainresource.DeploymentDetailView{
					Name: "orders", Namespace: "prod",
					Containers: []domainresource.WorkloadContainerView{{Name: "orders", Image: "registry.local/orders@sha256:source-v1"}},
				},
				Pods: []domainresource.PodView{proofPod("prod", "orders", digest)},
			},
		},
	}
	adapter := newDeliveryTestRuntimeAdapter(reader, nil)
	snapshots, err := adapter.ObserveTargetSnapshots(t.Context(), domainidentity.Principal{}, consumer, "svc-orders")
	require.NoError(t, err)
	require.Len(t, snapshots, 1)
	require.Equal(t, "reference", snapshots[0].SlotBindingMode)
	require.Equal(t, "env-source", snapshots[0].SourceEnvironmentID)
	require.Equal(t, 7, snapshots[0].ReferenceRevision)
	require.Equal(t, "ref-1", snapshots[0].ReferenceID)
	require.Equal(t, []string{digest}, snapshots[0].ObservedDigests)

	reader.detailErr = map[string]error{"env-source/orders": apperrors.ErrAccessDenied}
	endpoints, warnings, err := adapter.ResolveServiceEndpoints(t.Context(), domainidentity.Principal{}, consumer, "svc-orders")
	require.NoError(t, err)
	require.Empty(t, endpoints)
	require.NotEmpty(t, warnings)
	snapshots, err = adapter.ObserveTargetSnapshots(t.Context(), domainidentity.Principal{}, consumer, "svc-orders")
	require.NoError(t, err)
	require.Len(t, snapshots, 1)
	require.Empty(t, snapshots[0].ObservedDigests)
	require.Empty(t, snapshots[0].ContainerDigests)
	reader.refErr = map[string]error{"env-consumer/svc-orders": apperrors.ErrAccessDenied}
	snapshots, err = adapter.ObserveTargetSnapshots(t.Context(), domainidentity.Principal{}, consumer, "svc-orders")
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)
	require.Empty(t, snapshots)
}

type deliveryTestPodFixture struct {
	*fakeDeliveryTestRuntimeReader
	projection domaindelivery.ApplicationServicePods
}

func (f *deliveryTestPodFixture) GetApplicationServicePods(context.Context, domainidentity.Principal, string, string, string) (domaindelivery.ApplicationServicePods, error) {
	return f.projection, nil
}

func proofPod(namespace, name, imageID string) domainresource.PodView {
	return domainresource.PodView{Namespace: namespace, Phase: "Running", ContainerStatuses: []domainresource.PodContainerStatusView{
		{Name: name, Ready: true, State: "running", ImageID: imageID},
	}}
}

func TestDeliveryTestRuntimeAdapterUsesOnlyOwnedReadyPodImages(t *testing.T) {
	mainDigest, sidecar := "sha256:"+strings.Repeat("a", 64), "sha256:"+strings.Repeat("b", 64)
	workload := domaindelivery.ApplicationRuntimeWorkload{TargetID: "target", ServiceID: "svc", ClusterID: "cluster", Namespace: "ns", WorkloadKind: "Deployment", WorkloadName: "orders"}
	ready := proofPod("ns", "orders", "containerd://"+mainDigest)
	ready.ContainerStatuses = append(ready.ContainerStatuses, domainresource.PodContainerStatusView{Name: "proxy", Kind: "sidecar", Ready: true, ImageID: "registry/proxy@" + sidecar})
	pending := proofPod("ns", "orders", sidecar)
	pending.Phase = "Pending"
	notReady := proofPod("ns", "orders", sidecar)
	notReady.ContainerStatuses[0].Ready = false
	mainPod := domaindelivery.ApplicationServicePod{TargetID: "target", ClusterID: "cluster", WorkloadKind: "Deployment", WorkloadName: "orders", Pod: ready}
	otherPod := mainPod
	otherPod.TargetID, otherPod.Pod = "other-target", proofPod("ns", "orders", sidecar)
	pendingPod, notReadyPod := mainPod, mainPod
	pendingPod.Pod, notReadyPod.Pod = pending, notReady
	fake := &deliveryTestPodFixture{fakeDeliveryTestRuntimeReader: &fakeDeliveryTestRuntimeReader{
		summaries: map[string]domaindelivery.ApplicationEnvironmentRuntimeSummary{"env": {Environment: domaindelivery.ApplicationRuntimeEnvironment{Workloads: []domaindelivery.ApplicationRuntimeWorkload{workload}}}},
		details:   map[string]domaindelivery.ApplicationWorkloadRuntimeDetail{"env/orders": {Pods: []domainresource.PodView{proofPod("ns", "orders", sidecar)}}},
	}, projection: domaindelivery.ApplicationServicePods{Status: "available", Items: []domaindelivery.ApplicationServicePod{mainPod, pendingPod, notReadyPod, otherPod}}}
	adapter := newDeliveryTestRuntimeAdapter(fake, nil)
	binding := domaincatalog.ApplicationEnvironment{ID: "env", ApplicationID: "app"}
	snapshots, err := adapter.ObserveTargetSnapshots(t.Context(), domainidentity.Principal{}, binding, "")
	require.NoError(t, err)
	require.Len(t, snapshots, 1)
	require.Equal(t, 1, snapshots[0].ReadyPodCount)
	require.Equal(t, map[string][]string{"orders": {mainDigest}, "proxy": {sidecar}}, snapshots[0].ContainerDigests)
	fake.projection.Items[0].Pod = proofPod("ns", "orders", "registry/orders:latest")
	snapshots, err = adapter.ObserveTargetSnapshots(t.Context(), domainidentity.Principal{}, binding, "svc")
	require.NoError(t, err)
	require.Len(t, snapshots, 1)
	require.Empty(t, snapshots[0].ObservedDigests)
	require.Empty(t, snapshots[0].ContainerDigests)
}
