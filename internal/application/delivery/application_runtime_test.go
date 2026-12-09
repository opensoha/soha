package delivery

import (
	"slices"
	"strings"
	"testing"

	domainapp "github.com/opensoha/soha/internal/domain/application"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
)

func TestApplicationRuntimeSummaryForAggregatesHealthAndServiceContext(t *testing.T) {
	environments := []domaindelivery.ApplicationRuntimeEnvironment{{
		Workloads: []domaindelivery.ApplicationRuntimeWorkload{
			{WorkloadName: "api-deployment", Labels: map[string]string{"serviceKey": "api"}, DesiredReplicas: 2, ReadyReplicas: 2, UpdatedReplicas: 2, AvailableReplicas: 2},
			{WorkloadName: "worker", DesiredReplicas: 1},
		},
	}}
	services := []domainapp.Service{{ID: "service-1", Key: "api", Name: "API"}}

	summary := applicationRuntimeSummaryFor(environments, services)

	if summary.ServiceCount != 1 || summary.EnvironmentCount != 1 || summary.WorkloadCount != 2 {
		t.Fatalf("summary counts = %+v", summary)
	}
	if summary.HealthyWorkloadCount != 1 || summary.UnhealthyWorkloads != 1 || summary.HealthStatus != runtimeHealthUnhealthy {
		t.Fatalf("summary health = %+v", summary)
	}
	if got := environments[0].Workloads[0]; got.ServiceID != "service-1" || got.ServiceKey != "api" || got.HealthStatus != runtimeHealthHealthy {
		t.Fatalf("matched workload = %+v", got)
	}
}

func TestRuntimeWorkloadHealthTreatsPartialRolloutAsProgressing(t *testing.T) {
	got := runtimeWorkloadHealth(domaindelivery.ApplicationRuntimeWorkload{
		DesiredReplicas: 3, ReadyReplicas: 1, UpdatedReplicas: 2, AvailableReplicas: 1,
	})
	if got != runtimeHealthProgressing {
		t.Fatalf("runtimeWorkloadHealth = %q, want %q", got, runtimeHealthProgressing)
	}
}

func TestObserveReadyPodImageDigestsUsesRuntimeImageIDs(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	pods := []domainresource.PodView{
		{Phase: "Pending", ContainerStatuses: []domainresource.PodContainerStatusView{{Name: "app", Ready: true, ImageID: "registry/app@" + digest}}},
		{Phase: "Running", ContainerStatuses: []domainresource.PodContainerStatusView{
			{Name: "app", Ready: true, State: "running", Image: "registry/app:latest", ImageID: "docker-pullable://registry/app@" + digest},
			{Name: "init", Kind: "init", Ready: true, ImageID: digest},
			{Name: "proxy", Ready: false, ImageID: digest},
		}},
	}
	got, count := ObserveReadyPodImageDigests(pods)
	if count != 1 || len(got) != 1 || !slices.Equal(got["app"], []string{digest}) {
		t.Fatalf("observed %d pods with digests %v", count, got)
	}
}
