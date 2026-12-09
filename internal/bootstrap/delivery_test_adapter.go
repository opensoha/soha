package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	appdelivery "github.com/opensoha/soha/internal/application/delivery"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domaintest "github.com/opensoha/soha/internal/domain/deliverytest"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type deliveryTestRuntimeReader interface {
	GetApplicationEnvironmentRuntimeSummary(context.Context, domainidentity.Principal, string, string) (domaindelivery.ApplicationEnvironmentRuntimeSummary, error)
	GetApplicationWorkloadRuntimeDetail(context.Context, domainidentity.Principal, string, string, string) (domaindelivery.ApplicationWorkloadRuntimeDetail, error)
	GetEnvironmentServiceReference(context.Context, domainidentity.Principal, string, string) (domaindelivery.ServiceReference, error)
}

type deliveryTestPodReader interface {
	GetApplicationServicePods(context.Context, domainidentity.Principal, string, string, string) (domaindelivery.ApplicationServicePods, error)
}

type deliveryTestReferenceReader interface {
	ListEnvironmentServiceReferences(context.Context, domainidentity.Principal, string, string, int) (domaindelivery.ServiceReferencePage, error)
}

type deliveryTestWorkloadIdentityReader interface {
	GetDeliveryTestWorkloadSource(context.Context, domainidentity.Principal, domaindelivery.ApplicationRuntimeWorkload) (domainresource.ResourceSourceSnapshot, error)
	GetDeliveryTestHelmRevision(context.Context, domainidentity.Principal, string, string, string) (int, error)
}

type deliveryTestGatewayReader interface {
	ListHTTPRoutes(context.Context, domainidentity.Principal, string, string) ([]domainresource.HTTPRouteView, error)
	ListGRPCRoutes(context.Context, domainidentity.Principal, string, string) ([]domainresource.GRPCRouteView, error)
}

type deliveryTestRuntimeAdapter struct {
	runtime deliveryTestRuntimeReader
	gateway deliveryTestGatewayReader
}

func newDeliveryTestRuntimeAdapter(runtime deliveryTestRuntimeReader, gateway deliveryTestGatewayReader) *deliveryTestRuntimeAdapter {
	return &deliveryTestRuntimeAdapter{runtime: runtime, gateway: gateway}
}

func (a *deliveryTestRuntimeAdapter) ResolveTestRunPrincipal(ctx context.Context, actorID, tokenID string) (domainidentity.Principal, error) {
	reader, ok := a.runtime.(interface {
		ResolveTestRunPrincipal(context.Context, string, string) (domainidentity.Principal, error)
	})
	if !ok {
		return domainidentity.Principal{}, apperrors.ErrAccessDenied
	}
	return reader.ResolveTestRunPrincipal(ctx, actorID, tokenID)
}

func (a *deliveryTestRuntimeAdapter) ObserveTargetSnapshots(
	ctx context.Context,
	principal domainidentity.Principal,
	binding domaincatalog.ApplicationEnvironment,
	serviceID string,
) ([]domaintest.TargetProofSnapshot, error) {
	if a == nil || a.runtime == nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if serviceID = strings.TrimSpace(serviceID); serviceID != "" {
		return a.observeServiceSnapshots(ctx, principal, binding, serviceID)
	}
	return a.observeApplicationSnapshots(ctx, principal, binding)
}

func (a *deliveryTestRuntimeAdapter) observeServiceSnapshots(ctx context.Context, principal domainidentity.Principal, binding domaincatalog.ApplicationEnvironment, serviceID string) ([]domaintest.TargetProofSnapshot, error) {
	ref, err := a.activeReference(ctx, principal, binding.ID, serviceID)
	if err != nil {
		return nil, err
	}
	if ref.ID != "" {
		return a.observeReferencedSnapshots(ctx, principal, binding.ApplicationID, serviceID, ref)
	}
	return a.observeEnvironmentSnapshots(ctx, principal, binding, serviceID, nil)
}

func (a *deliveryTestRuntimeAdapter) observeApplicationSnapshots(ctx context.Context, principal domainidentity.Principal, binding domaincatalog.ApplicationEnvironment) ([]domaintest.TargetProofSnapshot, error) {
	refs, err := a.listReferenceServices(ctx, principal, binding.ID)
	if err != nil {
		return nil, err
	}
	local, err := a.observeEnvironmentSnapshots(ctx, principal, binding, "", refs)
	if err != nil {
		return nil, err
	}
	for _, serviceID := range slices.Sorted(maps.Keys(refs)) {
		ref, err := a.activeReference(ctx, principal, binding.ID, serviceID)
		if err != nil {
			return nil, err
		}
		if ref.ID == "" {
			return nil, fmt.Errorf("%w: service reference disappeared during observation", apperrors.ErrConflict)
		}
		snapshots, err := a.observeReferencedSnapshots(ctx, principal, binding.ApplicationID, serviceID, ref)
		if err != nil {
			return nil, err
		}
		local = append(local, snapshots...)
	}
	return local, nil
}

func (a *deliveryTestRuntimeAdapter) listReferenceServices(ctx context.Context, principal domainidentity.Principal, bindingID string) (map[string]bool, error) {
	services := map[string]bool{}
	reader, ok := a.runtime.(deliveryTestReferenceReader)
	if !ok {
		return services, nil
	}
	cursor := ""
	for {
		page, err := reader.ListEnvironmentServiceReferences(ctx, principal, bindingID, cursor, 100)
		if err != nil {
			return nil, fmt.Errorf("observe active service references: %w", err)
		}
		for _, item := range page.Items {
			services[item.ServiceID] = true
		}
		if page.NextCursor == "" {
			return services, nil
		}
		cursor = page.NextCursor
	}
}

func (a *deliveryTestRuntimeAdapter) ResolveServiceEndpoints(
	ctx context.Context,
	principal domainidentity.Principal,
	binding domaincatalog.ApplicationEnvironment,
	serviceID string,
) ([]domaintest.ResolvedEndpoint, []string, error) {
	if a == nil || a.runtime == nil {
		return nil, nil, nil
	}
	serviceID = strings.TrimSpace(serviceID)
	targetBindingID := binding.ID
	fromEnvRef := false
	ref, err := a.activeReference(ctx, principal, binding.ID, serviceID)
	if err != nil {
		return nil, []string{"active service reference could not be resolved"}, nil
	}
	if ref.ID != "" && ref.Preview.Source.ApplicationEnvironmentID != "" {
		targetBindingID = ref.Preview.Source.ApplicationEnvironmentID
		fromEnvRef = true
	}
	summary, err := a.runtime.GetApplicationEnvironmentRuntimeSummary(ctx, principal, binding.ApplicationID, targetBindingID)
	if err != nil {
		if ignorableRuntimeError(err) {
			return nil, nil, nil
		}
		if errors.Is(err, apperrors.ErrAccessDenied) {
			return nil, []string{"runtime endpoint discovery restricted by RBAC"}, nil
		}
		return nil, nil, err
	}
	workloads := matchingRuntimeWorkloads(summary.Environment.Workloads, summary.Environment.Targets, serviceID)
	endpoints := make([]domaintest.ResolvedEndpoint, 0)
	warnings := make([]string, 0)
	for _, workload := range workloads {
		detail, detailErr := a.runtime.GetApplicationWorkloadRuntimeDetail(ctx, principal, binding.ApplicationID, targetBindingID, workload.WorkloadName)
		if detailErr != nil {
			if errors.Is(detailErr, apperrors.ErrAccessDenied) {
				warnings = append(warnings, fmt.Sprintf("runtime endpoint details for %s restricted by RBAC", workload.WorkloadName))
			}
			continue
		}
		endpoints = append(endpoints, endpointsFromServices(detail.Services, workload.ServiceKey, fromEnvRef)...)
		endpoints = append(endpoints, endpointsFromIngresses(detail.Ingresses, workload.ServiceKey, fromEnvRef)...)
		gwEndpoints, gwWarnings := a.endpointsFromGateway(ctx, principal, workload, detail.Services, fromEnvRef)
		endpoints = append(endpoints, gwEndpoints...)
		warnings = append(warnings, gwWarnings...)
	}
	return endpoints, warnings, nil
}

func (a *deliveryTestRuntimeAdapter) activeReference(ctx context.Context, principal domainidentity.Principal, bindingID, serviceID string) (domaindelivery.ServiceReference, error) {
	if bindingID == "" || serviceID == "" {
		return domaindelivery.ServiceReference{}, nil
	}
	ref, err := a.runtime.GetEnvironmentServiceReference(ctx, principal, bindingID, serviceID)
	if errors.Is(err, apperrors.ErrNotFound) {
		return domaindelivery.ServiceReference{}, nil
	}
	if err != nil {
		return domaindelivery.ServiceReference{}, fmt.Errorf("observe active service reference: %w", err)
	}
	if ref.ID == "" {
		return domaindelivery.ServiceReference{}, fmt.Errorf("%w: active service reference has no identity", apperrors.ErrConflict)
	}
	return ref, nil
}

func (a *deliveryTestRuntimeAdapter) observeReferencedSnapshots(ctx context.Context, principal domainidentity.Principal, applicationID, serviceID string, ref domaindelivery.ServiceReference) ([]domaintest.TargetProofSnapshot, error) {
	sourceEnvID := strings.TrimSpace(ref.Preview.Source.ApplicationEnvironmentID)
	if sourceEnvID == "" {
		return nil, nil
	}
	source := domaincatalog.ApplicationEnvironment{ID: sourceEnvID, ApplicationID: applicationID}
	snapshots, err := a.observeEnvironmentSnapshots(ctx, principal, source, serviceID, nil)
	if err != nil {
		return nil, err
	}
	live := make(map[string][]domaintest.TargetProofSnapshot, len(snapshots))
	for i := range snapshots {
		snapshot := &snapshots[i]
		snapshot.SlotBindingMode, snapshot.SourceEnvironmentID = "reference", sourceEnvID
		snapshot.ReferenceID, snapshot.ReferenceRevision = ref.ID, int(ref.Revision)
		live[snapshot.TargetID] = append(live[snapshot.TargetID], *snapshot)
	}
	if len(ref.Preview.Targets) == 0 {
		return snapshots, nil
	}
	selected := make([]domaintest.TargetProofSnapshot, 0, len(ref.Preview.Targets))
	for _, target := range ref.Preview.Targets {
		items := live[target.TargetID]
		if len(items) == 0 {
			items = []domaintest.TargetProofSnapshot{{TargetID: target.TargetID, ServiceID: serviceID, WorkloadKind: target.WorkloadKind,
				WorkloadName: target.WorkloadName, SlotBindingMode: "reference", SourceEnvironmentID: sourceEnvID,
				ReferenceID: ref.ID, ReferenceRevision: int(ref.Revision), HelmRevision: target.HelmRevision}}
		}
		selected = append(selected, items...)
	}
	return selected, nil
}

func (a *deliveryTestRuntimeAdapter) observeEnvironmentSnapshots(ctx context.Context, principal domainidentity.Principal, binding domaincatalog.ApplicationEnvironment, serviceID string, excludedServices map[string]bool) ([]domaintest.TargetProofSnapshot, error) {
	summary, err := a.runtime.GetApplicationEnvironmentRuntimeSummary(ctx, principal, binding.ApplicationID, binding.ID)
	if err != nil {
		return nil, err
	}
	if summary.ObservationStatus != "" && summary.ObservationStatus != "available" {
		return nil, nil
	}
	workloads := matchingRuntimeWorkloads(summary.Environment.Workloads, summary.Environment.Targets, serviceID)
	podsByService := map[string]domaindelivery.ApplicationServicePods{}
	snapshots := make([]domaintest.TargetProofSnapshot, 0, len(workloads))
	for _, workload := range workloads {
		target := findReleaseTarget(summary.Environment.Targets, workload)
		if target != nil {
			if workload.TargetID == "" {
				workload.TargetID = target.ID
			}
			if workload.ServiceID == "" {
				workload.ServiceID = target.ResolvedServiceID()
			}
		}
		if excludedServices[workload.ServiceID] {
			continue
		}
		detail, detailErr := a.runtime.GetApplicationWorkloadRuntimeDetail(ctx, principal, binding.ApplicationID, binding.ID, workload.WorkloadName)
		if detailErr != nil {
			detail = domaindelivery.ApplicationWorkloadRuntimeDetail{}
		}
		pods := a.workloadPods(ctx, principal, binding, workload, detail, podsByService)
		snapshots = append(snapshots, a.workloadSnapshot(ctx, principal, workload, target, detail, pods))
	}
	return snapshots, nil
}

func (a *deliveryTestRuntimeAdapter) workloadPods(ctx context.Context, principal domainidentity.Principal, binding domaincatalog.ApplicationEnvironment, workload domaindelivery.ApplicationRuntimeWorkload, detail domaindelivery.ApplicationWorkloadRuntimeDetail, cache map[string]domaindelivery.ApplicationServicePods) []domainresource.PodView {
	reader, ok := a.runtime.(deliveryTestPodReader)
	if !ok {
		if len(detail.Pods) != 0 {
			return detail.Pods
		}
		return detail.Deployment.Pods
	}
	if workload.ServiceID == "" {
		return nil
	}
	result, cached := cache[workload.ServiceID]
	if !cached {
		var err error
		result, err = reader.GetApplicationServicePods(ctx, principal, binding.ApplicationID, binding.ID, workload.ServiceID)
		if err != nil {
			result = domaindelivery.ApplicationServicePods{}
		}
		cache[workload.ServiceID] = result
	}
	if result.Status != "available" {
		return nil
	}
	var pods []domainresource.PodView
	for _, item := range result.Items {
		if (item.TargetID == workload.TargetID || workload.TargetID == "") && item.ClusterID == workload.ClusterID &&
			item.Pod.Namespace == workload.Namespace && item.WorkloadKind == workload.WorkloadKind && item.WorkloadName == workload.WorkloadName {
			pods = append(pods, item.Pod)
		}
	}
	return pods
}

func (a *deliveryTestRuntimeAdapter) workloadSnapshot(ctx context.Context, principal domainidentity.Principal, workload domaindelivery.ApplicationRuntimeWorkload, target *domaincatalog.ReleaseTarget, detail domaindelivery.ApplicationWorkloadRuntimeDetail, pods []domainresource.PodView) domaintest.TargetProofSnapshot {
	observedAt := time.Now().UTC().Format(time.RFC3339Nano)
	snapshot := domaintest.TargetProofSnapshot{
		TargetID: snapshotTargetID(workload), ServiceID: workload.ServiceID, TargetKind: snapshotTargetKind(workload, target),
		WorkloadKind: workload.WorkloadKind, WorkloadName: workload.WorkloadName, SlotBindingMode: snapshotSlotMode("local", target),
		ResourceUID: detail.Deployment.UID, ObservedGeneration: detail.Deployment.ObservedGeneration, ObservedAt: observedAt,
	}
	if workload.Source != nil {
		snapshot.Generation = workload.Source.Generation
		if snapshot.ResourceUID == "" {
			snapshot.ResourceUID = workload.Source.Resource.UID
		}
	}
	reader, ok := a.runtime.(deliveryTestWorkloadIdentityReader)
	if ok && !readWorkloadIdentity(ctx, principal, reader, workload, target, &snapshot) {
		return snapshot
	}
	digests, readyPods := appdelivery.ObserveReadyPodImageDigests(pods)
	snapshot.ReadyPodCount = readyPods
	observed, complete := observedBusinessDigests(digests, target, detail.Deployment.Containers)
	if complete {
		snapshot.ContainerDigests, snapshot.ObservedDigests = digests, observed
	}
	return snapshot
}

func observedBusinessDigests(digests map[string][]string, target *domaincatalog.ReleaseTarget, declared []domainresource.WorkloadContainerView) ([]string, bool) {
	names := slices.Sorted(maps.Keys(digests))
	if target != nil && target.ContainerName != "" {
		names = []string{target.ContainerName}
	} else if len(declared) > 0 {
		names = make([]string, 0, len(declared))
		for _, container := range declared {
			names = append(names, container.Name)
		}
	}
	for _, values := range digests {
		if len(values) == 0 || slices.Contains(values, "") {
			return nil, false
		}
		slices.Sort(values)
	}
	var observed []string
	for _, name := range names {
		values := digests[name]
		if len(values) == 0 {
			return nil, false
		}
		for _, digest := range values {
			if !slices.Contains(observed, digest) {
				observed = append(observed, digest)
			}
		}
	}
	return observed, len(observed) > 0
}

func readWorkloadIdentity(ctx context.Context, principal domainidentity.Principal, reader deliveryTestWorkloadIdentityReader, workload domaindelivery.ApplicationRuntimeWorkload, target *domaincatalog.ReleaseTarget, snapshot *domaintest.TargetProofSnapshot) bool {
	source, err := reader.GetDeliveryTestWorkloadSource(ctx, principal, workload)
	if err != nil || source.Resource.UID == "" || snapshot.ResourceUID != "" && source.Resource.UID != snapshot.ResourceUID {
		return false
	}
	snapshot.ResourceUID, snapshot.Generation = source.Resource.UID, source.Generation
	switch workload.WorkloadKind {
	case "Deployment", "StatefulSet", "DaemonSet":
		if snapshot.Generation <= 0 || snapshot.ObservedGeneration <= 0 {
			return false
		}
	}
	if name := workloadHelmReleaseName(target); name != "" {
		snapshot.HelmRevision, err = reader.GetDeliveryTestHelmRevision(ctx, principal, workload.ClusterID, workload.Namespace, name)
		return err == nil && snapshot.HelmRevision > 0
	}
	return true
}

func workloadHelmReleaseName(target *domaincatalog.ReleaseTarget) string {
	if target == nil {
		return ""
	}
	if target.Helm != nil {
		return target.Helm.ReleaseName
	}
	if target.WorkloadKind == "HelmRelease" {
		return target.WorkloadName
	}
	return ""
}

func matchingRuntimeWorkloads(
	workloads []domaindelivery.ApplicationRuntimeWorkload,
	targets []domaincatalog.ReleaseTarget,
	serviceID string,
) []domaindelivery.ApplicationRuntimeWorkload {
	if serviceID == "" {
		return workloads
	}
	targetServices := make(map[string]string, len(targets))
	for _, target := range targets {
		if target.ID != "" && target.ServiceID != "" {
			targetServices[target.ID] = target.ServiceID
		}
	}
	matched := make([]domaindelivery.ApplicationRuntimeWorkload, 0, len(workloads))
	for _, workload := range workloads {
		if workload.ServiceID == serviceID || (workload.TargetID != "" && targetServices[workload.TargetID] == serviceID) {
			matched = append(matched, workload)
		}
	}
	return matched
}

func findReleaseTarget(targets []domaincatalog.ReleaseTarget, workload domaindelivery.ApplicationRuntimeWorkload) *domaincatalog.ReleaseTarget {
	for i := range targets {
		target := &targets[i]
		if workload.TargetID != "" && target.ID == workload.TargetID {
			return target
		}
		if workload.TargetID == "" && target.ClusterID == workload.ClusterID && target.Namespace == workload.Namespace &&
			target.WorkloadKind == workload.WorkloadKind && target.WorkloadName == workload.WorkloadName {
			return target
		}
	}
	return nil
}

func snapshotTargetID(workload domaindelivery.ApplicationRuntimeWorkload) string {
	if workload.TargetID != "" {
		return workload.TargetID
	}
	return fmt.Sprintf("%s/%s/%s/%s", workload.ClusterID, workload.Namespace, workload.WorkloadKind, workload.WorkloadName)
}

func snapshotTargetKind(workload domaindelivery.ApplicationRuntimeWorkload, target *domaincatalog.ReleaseTarget) string {
	if target != nil {
		if target.ExecutorKind != "" {
			return target.ExecutorKind
		}
		if target.TargetKind != "" {
			return target.TargetKind
		}
	}
	return strings.ToLower(workload.WorkloadKind)
}

func snapshotSlotMode(defaultMode string, target *domaincatalog.ReleaseTarget) string {
	if defaultMode == "reference" {
		return "reference"
	}
	if target != nil && (target.ExecutorKind == "observe_only" || targetMetadataString(target.Metadata, "ownershipMode") == "observe_only") {
		return "observe_only"
	}
	return defaultMode
}

func endpointsFromServices(services []domainresource.ServiceView, serviceKey string, fromEnvRef bool) []domaintest.ResolvedEndpoint {
	out := make([]domaintest.ResolvedEndpoint, 0, len(services))
	for _, svc := range services {
		if svc.Name == "" || svc.Namespace == "" {
			continue
		}
		ports := serviceEndpointPorts(svc)
		if len(ports) == 0 {
			out = append(out, domaintest.ResolvedEndpoint{
				Name:       svc.Name,
				Scope:      "internal",
				URL:        fmt.Sprintf("http://%s.%s.svc.cluster.local", svc.Name, svc.Namespace),
				Purpose:    "cluster-service",
				SourceKind: "Service",
				ServiceKey: serviceKey,
				FromEnvRef: fromEnvRef,
			})
			continue
		}
		for _, port := range ports {
			scheme := servicePortScheme(port.Name, port.Port)
			endpointName := svc.Name
			purpose := "cluster-service"
			if len(ports) > 1 && port.Name != "" {
				endpointName = svc.Name + "-" + port.Name
			} else if len(ports) > 1 {
				endpointName = fmt.Sprintf("%s-%d", svc.Name, port.Port)
			}
			if port.Name != "" {
				purpose = port.Name
			}
			out = append(out, domaintest.ResolvedEndpoint{
				Name:       endpointName,
				Scope:      "internal",
				URL:        formatClusterServiceURL(scheme, svc.Name, svc.Namespace, port.Port),
				Purpose:    purpose,
				SourceKind: "Service",
				ServiceKey: serviceKey,
				FromEnvRef: fromEnvRef,
			})
		}
	}
	return out
}

func serviceEndpointPorts(svc domainresource.ServiceView) []domainresource.ServicePortView {
	if len(svc.PortMappings) > 0 {
		return svc.PortMappings
	}
	parsed := make([]domainresource.ServicePortView, 0, len(svc.Ports))
	for _, raw := range svc.Ports {
		portPart, _, _ := strings.Cut(strings.TrimSpace(raw), "/")
		portPart, _, _ = strings.Cut(portPart, ":")
		if num, err := strconv.ParseInt(portPart, 10, 32); err == nil && num > 0 && num <= 65535 {
			parsed = append(parsed, domainresource.ServicePortView{Port: int32(num)})
		}
	}
	return parsed
}

func servicePortScheme(name string, port int32) string {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch {
	case strings.Contains(lower, "grpc"):
		return "grpc"
	case strings.Contains(lower, "https") || port == 443:
		return "https"
	default:
		return "http"
	}
}

func formatClusterServiceURL(scheme, name, namespace string, port int32) string {
	host := fmt.Sprintf("%s.%s.svc.cluster.local", name, namespace)
	if (scheme == "http" && port == 80) || (scheme == "https" && port == 443) || port <= 0 {
		return fmt.Sprintf("%s://%s", scheme, host)
	}
	return fmt.Sprintf("%s://%s:%d", scheme, host, port)
}

func endpointsFromIngresses(ingresses []domainresource.IngressView, serviceKey string, fromEnvRef bool) []domaintest.ResolvedEndpoint {
	out := make([]domaintest.ResolvedEndpoint, 0)
	for _, ing := range ingresses {
		for _, host := range ing.Hosts {
			host = strings.TrimSpace(host)
			if host == "" {
				continue
			}
			name := ing.Name
			if len(ing.Hosts) > 1 {
				name = ing.Name + "-" + host
			}
			out = append(out, domaintest.ResolvedEndpoint{
				Name:       name,
				Scope:      "external",
				URL:        "https://" + host,
				Purpose:    "ingress",
				SourceKind: "Ingress",
				ServiceKey: serviceKey,
				FromEnvRef: fromEnvRef,
			})
		}
	}
	return out
}

func (a *deliveryTestRuntimeAdapter) endpointsFromGateway(
	ctx context.Context,
	principal domainidentity.Principal,
	workload domaindelivery.ApplicationRuntimeWorkload,
	services []domainresource.ServiceView,
	fromEnvRef bool,
) ([]domaintest.ResolvedEndpoint, []string) {
	if a.gateway == nil || len(services) == 0 || workload.ClusterID == "" || workload.Namespace == "" {
		return nil, nil
	}
	serviceSet := make(map[string]struct{}, len(services))
	for _, svc := range services {
		serviceSet[svc.Name] = struct{}{}
	}
	out := make([]domaintest.ResolvedEndpoint, 0)
	warnings := make([]string, 0)

	if httpRoutes, err := a.gateway.ListHTTPRoutes(ctx, principal, workload.ClusterID, workload.Namespace); err == nil {
		for _, route := range httpRoutes {
			if !matchesAnyBackendService(route.BackendServices, serviceSet) {
				continue
			}
			out = append(out, gatewayRouteEndpoints("HTTPRoute", "https", route.Name, route.Hostnames, workload.ServiceKey, fromEnvRef)...)
		}
	} else if errors.Is(err, apperrors.ErrAccessDenied) {
		warnings = append(warnings, "Gateway HTTPRoute discovery restricted by RBAC")
	}

	if grpcRoutes, err := a.gateway.ListGRPCRoutes(ctx, principal, workload.ClusterID, workload.Namespace); err == nil {
		for _, route := range grpcRoutes {
			if !matchesAnyBackendService(route.BackendServices, serviceSet) {
				continue
			}
			out = append(out, gatewayRouteEndpoints("GRPCRoute", "grpc", route.Name, route.Hostnames, workload.ServiceKey, fromEnvRef)...)
		}
	} else if errors.Is(err, apperrors.ErrAccessDenied) {
		warnings = append(warnings, "Gateway GRPCRoute discovery restricted by RBAC")
	}
	return out, warnings
}

func matchesAnyBackendService(backends []string, serviceSet map[string]struct{}) bool {
	for _, backend := range backends {
		name, _, _ := strings.Cut(strings.TrimSpace(backend), ":")
		if _, ok := serviceSet[name]; ok {
			return true
		}
	}
	return false
}

func gatewayRouteEndpoints(kind, scheme, routeName string, hostnames []string, serviceKey string, fromEnvRef bool) []domaintest.ResolvedEndpoint {
	out := make([]domaintest.ResolvedEndpoint, 0, len(hostnames))
	for _, host := range hostnames {
		host = strings.TrimSpace(host)
		if host == "" {
			continue
		}
		name := routeName
		if len(hostnames) > 1 {
			name = routeName + "-" + host
		}
		out = append(out, domaintest.ResolvedEndpoint{
			Name:       name,
			Scope:      "external",
			URL:        scheme + "://" + host,
			Purpose:    strings.ToLower(kind),
			SourceKind: kind,
			ServiceKey: serviceKey,
			FromEnvRef: fromEnvRef,
		})
	}
	return out
}

func targetMetadataString(metadata map[string]any, key string) string {
	if metadata == nil {
		return ""
	}
	raw, _ := metadata[key].(string)
	return strings.TrimSpace(raw)
}

func ignorableRuntimeError(err error) bool {
	return errors.Is(err, apperrors.ErrNotFound) ||
		errors.Is(err, apperrors.ErrServiceUnavailable) ||
		errors.Is(err, apperrors.ErrUnsupportedOperation)
}
