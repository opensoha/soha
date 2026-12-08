package delivery

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"

	contractresource "github.com/opensoha/soha/contracts/resource"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type runtimeStatefulSetDetailReader interface {
	GetStatefulSetDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.StatefulSetDetailView, error)
}

type runtimeDaemonSetDetailReader interface {
	GetDaemonSetDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.DaemonSetDetailView, error)
}

type runtimeCronJobDetailReader interface {
	GetCronJobDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.CronJobDetailView, error)
}

type runtimeJobDetailReader interface {
	GetJobDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.JobDetailView, error)
}

type runtimeHelmReleaseDetailReader interface {
	GetHelmReleaseDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.HelmReleaseDetailView, error)
}

type extendedRuntimeRead struct {
	deployment  domainresource.DeploymentDetailView
	pods        []domainresource.PodView
	services    []domainresource.ServiceView
	ingresses   []domainresource.IngressView
	selector    map[string]string
	serviceName string
}

func (read extendedRuntimeRead) relationList() []domainresource.WorkloadRelationView {
	return read.deployment.RelatedResources
}

func (read extendedRuntimeRead) serviceNames() map[string]struct{} {
	names := make(map[string]struct{})
	if read.serviceName != "" {
		names[read.serviceName] = struct{}{}
	}
	for _, relation := range read.relationList() {
		if relation.Kind == "Service" && relation.Namespace == read.deployment.Namespace {
			names[relation.Name] = struct{}{}
		}
	}
	for _, service := range filterServicesBySelector(read.services, read.selector) {
		names[service.Name] = struct{}{}
	}
	return names
}

func (s *Service) GetApplicationWorkloadRuntimeDetail(ctx context.Context, principal domainidentity.Principal, applicationID, bindingID, workloadName string) (domaindelivery.ApplicationWorkloadRuntimeDetail, error) {
	app, err := s.applications.Get(ctx, principal, strings.TrimSpace(applicationID))
	if err != nil {
		return domaindelivery.ApplicationWorkloadRuntimeDetail{}, err
	}
	binding, err := s.catalog.GetApplicationEnvironment(ctx, principal, strings.TrimSpace(bindingID))
	if err != nil {
		return domaindelivery.ApplicationWorkloadRuntimeDetail{}, err
	}
	if binding.ApplicationID != app.ID {
		return domaindelivery.ApplicationWorkloadRuntimeDetail{}, fmt.Errorf("application environment does not belong to application")
	}
	_, environments, bundles, tasks, builds, workflows, releases, err := s.loadDeliveryContext(ctx, principal, app.ID)
	if err != nil {
		return domaindelivery.ApplicationWorkloadRuntimeDetail{}, err
	}
	var environment *domaincatalog.Environment
	for _, item := range environments {
		if item.ID == binding.EnvironmentID {
			copyItem := item
			environment = &copyItem
			break
		}
	}
	runtimeBinding, _, err := s.manifestRuntimeBinding(ctx, principal, binding)
	if err != nil {
		return domaindelivery.ApplicationWorkloadRuntimeDetail{}, err
	}
	workloads, err := s.listRuntimeWorkloadsForBinding(ctx, principal, app, runtimeBinding, bundles, tasks, builds, workflows, releases)
	if err != nil {
		return domaindelivery.ApplicationWorkloadRuntimeDetail{}, err
	}
	selected, err := selectRuntimeWorkload(workloads, strings.TrimSpace(workloadName))
	if err != nil {
		return domaindelivery.ApplicationWorkloadRuntimeDetail{}, err
	}
	if selected.SourceStatus != "" {
		if selected.SourceStatus != "linked" && selected.SourceStatus != "changed" {
			return domaindelivery.ApplicationWorkloadRuntimeDetail{}, fmt.Errorf("%w: linked workload identity is unavailable", apperrors.ErrConflict)
		}
	}
	if selected.WorkloadKind == "Deployment" {
		detail, pods, services, ingresses, err := s.readDeploymentRuntimeDetail(ctx, principal, *selected)
		if err != nil {
			return domaindelivery.ApplicationWorkloadRuntimeDetail{}, err
		}
		if err := s.verifyImportedRuntimeIdentity(ctx, principal, *selected); err != nil {
			return domaindelivery.ApplicationWorkloadRuntimeDetail{}, err
		}
		if isObserveOnlyRuntimeTarget(binding, *selected) {
			detail.AllowedActions = nil
		}
		return domaindelivery.ApplicationWorkloadRuntimeDetail{
			Application: app, Binding: binding, Environment: environment, Workload: *selected,
			Deployment: detail, Pods: filterPodsBySelector(pods, detail.Selector), Services: filterServicesBySelector(services, detail.Selector),
			Ingresses: filterIngressesByServices(ingresses, filterServicesBySelector(services, detail.Selector)),
		}, nil
	}
	read, err := s.readExtendedRuntimeDetail(ctx, principal, binding, *selected)
	if err != nil {
		return domaindelivery.ApplicationWorkloadRuntimeDetail{}, err
	}
	if err := s.verifyImportedRuntimeIdentity(ctx, principal, *selected); err != nil {
		return domaindelivery.ApplicationWorkloadRuntimeDetail{}, err
	}
	return domaindelivery.ApplicationWorkloadRuntimeDetail{
		Application: app, Binding: binding, Environment: environment, Workload: *selected,
		Deployment: read.deployment, Pods: read.pods, Services: read.services, Ingresses: read.ingresses,
	}, nil
}

func (s *Service) readDeploymentRuntimeDetail(ctx context.Context, principal domainidentity.Principal, selected domaindelivery.ApplicationRuntimeWorkload) (domainresource.DeploymentDetailView, []domainresource.PodView, []domainresource.ServiceView, []domainresource.IngressView, error) {
	var (
		deployment domainresource.DeploymentDetailView
		pods       []domainresource.PodView
		services   []domainresource.ServiceView
		ingresses  []domainresource.IngressView
		errs       [4]error
		group      sync.WaitGroup
	)
	group.Go(func() {
		deployment, errs[0] = s.targets.GetDeploymentDetail(ctx, principal, selected.ClusterID, selected.Namespace, selected.WorkloadName)
	})
	group.Go(func() {
		pods, errs[1] = s.targets.ListPods(ctx, principal, selected.ClusterID, selected.Namespace)
	})
	group.Go(func() {
		services, errs[2] = optionalRuntimeRead(s.targets.ListServices(ctx, principal, selected.ClusterID, selected.Namespace))
	})
	group.Go(func() {
		ingresses, errs[3] = optionalRuntimeRead(s.targets.ListIngresses(ctx, principal, selected.ClusterID, selected.Namespace))
	})
	group.Wait()
	for _, err := range errs {
		if err != nil {
			return domainresource.DeploymentDetailView{}, nil, nil, nil, err
		}
	}
	return deployment, pods, services, ingresses, nil
}

func (s *Service) readExtendedRuntimeDetail(ctx context.Context, principal domainidentity.Principal, binding domaincatalog.ApplicationEnvironment, selected domaindelivery.ApplicationRuntimeWorkload) (extendedRuntimeRead, error) {
	read := extendedRuntimeRead{}
	var err error
	switch selected.WorkloadKind {
	case "StatefulSet":
		read, err = s.readStatefulSetRuntime(ctx, principal, selected)
	case "DaemonSet":
		read, err = s.readDaemonSetRuntime(ctx, principal, selected)
	case "CronJob":
		read, err = s.readCronJobRuntime(ctx, principal, selected)
	case "Job":
		read, err = s.readJobRuntime(ctx, principal, selected)
	case "HelmRelease":
		read, err = s.readHelmReleaseRuntime(ctx, principal, selected)
	case "CustomResource":
		read, err = s.readCustomResourceRuntime(ctx, principal, selected)
	default:
		return read, fmt.Errorf("%w: unsupported workload kind %s", apperrors.ErrUnsupportedOperation, selected.WorkloadKind)
	}
	if err != nil {
		return read, err
	}
	importRelations, relationErr := optionalRuntimeRead(s.readImportedRuntimeRelations(ctx, principal, binding, selected))
	if relationErr != nil {
		return read, relationErr
	}
	return s.projectExtendedRuntime(binding, selected, read, importRelations), nil
}

func optionalRuntimeRead[T any](value T, err error) (T, error) {
	if errors.Is(err, apperrors.ErrAccessDenied) || errors.Is(err, apperrors.ErrUnsupportedOperation) {
		var empty T
		return empty, nil
	}
	return value, err
}

func (s *Service) readStatefulSetRuntime(ctx context.Context, principal domainidentity.Principal, selected domaindelivery.ApplicationRuntimeWorkload) (extendedRuntimeRead, error) {
	reader, ok := s.targets.(runtimeStatefulSetDetailReader)
	if !ok {
		return extendedRuntimeRead{}, fmt.Errorf("%w: statefulset detail reader unavailable", apperrors.ErrUnsupportedOperation)
	}
	detail, err := reader.GetStatefulSetDetail(ctx, principal, selected.ClusterID, selected.Namespace, selected.WorkloadName)
	if err != nil {
		return extendedRuntimeRead{}, err
	}
	services, servicesErr := optionalRuntimeRead(s.targets.ListServices(ctx, principal, selected.ClusterID, selected.Namespace))
	ingresses, ingressErr := optionalRuntimeRead(s.targets.ListIngresses(ctx, principal, selected.ClusterID, selected.Namespace))
	if err := errors.Join(servicesErr, ingressErr); err != nil {
		return extendedRuntimeRead{}, err
	}
	deployment := domainresource.DeploymentDetailView{Name: detail.Name, Namespace: detail.Namespace, DesiredReplicas: detail.DesiredReplicas, ReadyReplicas: detail.ReadyReplicas, Labels: detail.Labels, Selector: detail.Selector, Pods: detail.Pods, RelatedResources: detail.RelatedResources, AllowedActions: detail.AllowedActions}
	return extendedRuntimeRead{deployment: deployment, pods: detail.Pods, services: services, ingresses: ingresses, selector: detail.Selector, serviceName: detail.ServiceName}, nil
}

func (s *Service) readDaemonSetRuntime(ctx context.Context, principal domainidentity.Principal, selected domaindelivery.ApplicationRuntimeWorkload) (extendedRuntimeRead, error) {
	reader, ok := s.targets.(runtimeDaemonSetDetailReader)
	if !ok {
		return extendedRuntimeRead{}, fmt.Errorf("%w: daemonset detail reader unavailable", apperrors.ErrUnsupportedOperation)
	}
	detail, err := reader.GetDaemonSetDetail(ctx, principal, selected.ClusterID, selected.Namespace, selected.WorkloadName)
	if err != nil {
		return extendedRuntimeRead{}, err
	}
	services, servicesErr := optionalRuntimeRead(s.targets.ListServices(ctx, principal, selected.ClusterID, selected.Namespace))
	ingresses, ingressErr := optionalRuntimeRead(s.targets.ListIngresses(ctx, principal, selected.ClusterID, selected.Namespace))
	if err := errors.Join(servicesErr, ingressErr); err != nil {
		return extendedRuntimeRead{}, err
	}
	deployment := domainresource.DeploymentDetailView{Name: detail.Name, Namespace: detail.Namespace, DesiredReplicas: detail.DesiredNumber, ReadyReplicas: detail.ReadyNumber, Labels: detail.Labels, Selector: detail.Selector, Pods: detail.Pods, RelatedResources: detail.RelatedResources, AllowedActions: detail.AllowedActions}
	return extendedRuntimeRead{deployment: deployment, pods: detail.Pods, services: services, ingresses: ingresses, selector: detail.Selector}, nil
}

func (s *Service) readCronJobRuntime(ctx context.Context, principal domainidentity.Principal, selected domaindelivery.ApplicationRuntimeWorkload) (extendedRuntimeRead, error) {
	reader, ok := s.targets.(runtimeCronJobDetailReader)
	if !ok {
		return extendedRuntimeRead{}, fmt.Errorf("%w: cronjob detail reader unavailable", apperrors.ErrUnsupportedOperation)
	}
	detail, err := reader.GetCronJobDetail(ctx, principal, selected.ClusterID, selected.Namespace, selected.WorkloadName)
	if err != nil {
		return extendedRuntimeRead{}, err
	}
	pods, podErr := optionalRuntimeRead(s.targets.ListPods(ctx, principal, selected.ClusterID, selected.Namespace))
	services, serviceErr := optionalRuntimeRead(s.targets.ListServices(ctx, principal, selected.ClusterID, selected.Namespace))
	ingresses, ingressErr := optionalRuntimeRead(s.targets.ListIngresses(ctx, principal, selected.ClusterID, selected.Namespace))
	if err := errors.Join(podErr, serviceErr, ingressErr); err != nil {
		return extendedRuntimeRead{}, err
	}
	childJobs := make(map[string]struct{}, len(detail.Jobs))
	for _, job := range detail.Jobs {
		childJobs[job.Name] = struct{}{}
	}
	strategy := "Active"
	if detail.Suspend {
		strategy = "Suspended"
	}
	deployment := domainresource.DeploymentDetailView{Name: detail.Name, Namespace: detail.Namespace, Strategy: strategy, Labels: detail.Labels, RelatedResources: detail.RelatedResources, AllowedActions: detail.AllowedActions}
	filtered := make([]domainresource.PodView, 0)
	for _, pod := range pods {
		if labelsMatchAnyJob(pod.Labels, childJobs) {
			filtered = append(filtered, pod)
		}
	}
	return extendedRuntimeRead{deployment: deployment, pods: filtered, services: services, ingresses: ingresses}, nil
}

func (s *Service) readJobRuntime(ctx context.Context, principal domainidentity.Principal, selected domaindelivery.ApplicationRuntimeWorkload) (extendedRuntimeRead, error) {
	reader, ok := s.targets.(runtimeJobDetailReader)
	if !ok {
		return extendedRuntimeRead{}, fmt.Errorf("%w: job detail reader unavailable", apperrors.ErrUnsupportedOperation)
	}
	detail, err := reader.GetJobDetail(ctx, principal, selected.ClusterID, selected.Namespace, selected.WorkloadName)
	if err != nil {
		return extendedRuntimeRead{}, err
	}
	services, servicesErr := optionalRuntimeRead(s.targets.ListServices(ctx, principal, selected.ClusterID, selected.Namespace))
	ingresses, ingressErr := optionalRuntimeRead(s.targets.ListIngresses(ctx, principal, selected.ClusterID, selected.Namespace))
	if err := errors.Join(servicesErr, ingressErr); err != nil {
		return extendedRuntimeRead{}, err
	}
	deployment := domainresource.DeploymentDetailView{Name: detail.Name, Namespace: detail.Namespace, Labels: detail.Labels, RelatedResources: detail.RelatedResources, AllowedActions: detail.AllowedActions}
	return extendedRuntimeRead{deployment: deployment, pods: detail.Pods, services: services, ingresses: ingresses}, nil
}

func (s *Service) readHelmReleaseRuntime(ctx context.Context, principal domainidentity.Principal, selected domaindelivery.ApplicationRuntimeWorkload) (extendedRuntimeRead, error) {
	detail := domainresource.DeploymentDetailView{Name: selected.WorkloadName, Namespace: selected.Namespace}
	if reader, ok := s.targets.(runtimeHelmReleaseDetailReader); ok {
		release, err := reader.GetHelmReleaseDetail(ctx, principal, selected.ClusterID, selected.Namespace, selected.WorkloadName)
		if err != nil {
			return extendedRuntimeRead{}, err
		}
		detail.Name, detail.Namespace, detail.Labels = release.Name, release.Namespace, release.Labels
	}
	pods, podErr := optionalRuntimeRead(s.targets.ListPods(ctx, principal, selected.ClusterID, selected.Namespace))
	services, serviceErr := optionalRuntimeRead(s.targets.ListServices(ctx, principal, selected.ClusterID, selected.Namespace))
	ingresses, ingressErr := optionalRuntimeRead(s.targets.ListIngresses(ctx, principal, selected.ClusterID, selected.Namespace))
	if err := errors.Join(podErr, serviceErr, ingressErr); err != nil {
		return extendedRuntimeRead{}, err
	}
	return extendedRuntimeRead{deployment: detail, pods: pods, services: services, ingresses: ingresses}, nil
}

func (s *Service) readCustomResourceRuntime(ctx context.Context, principal domainidentity.Principal, selected domaindelivery.ApplicationRuntimeWorkload) (extendedRuntimeRead, error) {
	detail := domainresource.DeploymentDetailView{Name: selected.WorkloadName, Namespace: selected.Namespace, Labels: selected.Labels}
	pods, podErr := optionalRuntimeRead(s.targets.ListPods(ctx, principal, selected.ClusterID, selected.Namespace))
	services, serviceErr := optionalRuntimeRead(s.targets.ListServices(ctx, principal, selected.ClusterID, selected.Namespace))
	ingresses, ingressErr := optionalRuntimeRead(s.targets.ListIngresses(ctx, principal, selected.ClusterID, selected.Namespace))
	if err := errors.Join(podErr, serviceErr, ingressErr); err != nil {
		return extendedRuntimeRead{}, err
	}
	return extendedRuntimeRead{deployment: detail, pods: pods, services: services, ingresses: ingresses, selector: selected.Selector}, nil
}

func (s *Service) readImportedRuntimeRelations(ctx context.Context, principal domainidentity.Principal, binding domaincatalog.ApplicationEnvironment, selected domaindelivery.ApplicationRuntimeWorkload) (contractresource.ResourceRelationsView, error) {
	reader, ok := s.targets.(importRelationsReader)
	if !ok {
		return contractresource.ResourceRelationsView{}, fmt.Errorf("%w: resource relationships unavailable", apperrors.ErrUnsupportedOperation)
	}
	if selected.Source == nil {
		return contractresource.ResourceRelationsView{}, nil
	}
	config := contractresource.RelationConfig{Version: "v1", RootUID: selected.Source.Resource.UID, Sources: []contractresource.RelationSource{}, Rules: []contractresource.RelationRule{}}
	if selected.TargetID != "" {
		for _, target := range binding.Targets {
			if target.ID != selected.TargetID {
				continue
			}
			parsed, err := importedTargetRelationConfig(target)
			if err != nil {
				return contractresource.ResourceRelationsView{}, err
			}
			if parsed.Version != "" {
				config = parsed
			}
			break
		}
	}
	return reader.GetApplicationResourceRelations(ctx, principal, *selected.Source, config)
}

func (s *Service) projectExtendedRuntime(binding domaincatalog.ApplicationEnvironment, selected domaindelivery.ApplicationRuntimeWorkload, read extendedRuntimeRead, graph contractresource.ResourceRelationsView) extendedRuntimeRead {
	graphServices, graphIngressNames, graphPodNames, graphRoutes := runtimeGraphRelations(graph, selected.Namespace)
	serviceNames := read.serviceNames()
	for _, name := range graphServices {
		serviceNames[name] = struct{}{}
	}
	services := filterServicesByNames(read.services, serviceNames, selected.Namespace)
	read.services = services
	read.pods = selectRuntimePods(read.pods, read.selector, graphPodNames, selected)
	read.ingresses = selectRuntimeIngresses(read.ingresses, services, graphIngressNames, selected.Namespace)
	related := append([]domainresource.WorkloadRelationView(nil), read.deployment.RelatedResources...)
	for _, service := range services {
		related = append(related, domainresource.WorkloadRelationView{Kind: "Service", Name: service.Name, Namespace: service.Namespace, Relation: "selected-by-service"})
	}
	for _, ingress := range read.ingresses {
		related = append(related, domainresource.WorkloadRelationView{Kind: "Ingress", Name: ingress.Name, Namespace: ingress.Namespace, Relation: "routes-service"})
	}
	for _, route := range graphRoutes {
		related = append(related, route)
	}
	read.deployment.RelatedResources = dedupeWorkloadRelations(related)
	var allowed []string
	for _, action := range runtimeAllowedActions(binding, selected) {
		if slices.Contains(read.deployment.AllowedActions, action) ||
			(action == "trigger" || action == "rerun") && slices.Contains(read.deployment.AllowedActions, "create") {
			allowed = append(allowed, action)
		}
	}
	read.deployment.AllowedActions = allowed
	return read
}

func runtimeAllowedActions(binding domaincatalog.ApplicationEnvironment, selected domaindelivery.ApplicationRuntimeWorkload) []string {
	if isObserveOnlyRuntimeTarget(binding, selected) {
		return nil
	}
	switch selected.WorkloadKind {
	case "StatefulSet":
		return []string{"restart", "scale"}
	case "DaemonSet":
		return []string{"restart"}
	case "CronJob":
		return []string{"suspend", "trigger"}
	case "Job":
		return []string{"rerun"}
	default:
		return nil
	}
}

func isObserveOnlyRuntimeTarget(binding domaincatalog.ApplicationEnvironment, selected domaindelivery.ApplicationRuntimeWorkload) bool {
	for _, target := range binding.Targets {
		matched := selected.TargetID != "" && target.ID == selected.TargetID ||
			selected.TargetID == "" && target.ClusterID == selected.ClusterID && target.Namespace == selected.Namespace && target.WorkloadKind == selected.WorkloadKind && target.WorkloadName == selected.WorkloadName
		if !matched {
			continue
		}
		return !target.Enabled || target.ExecutorKind == observeOnlyOwnershipMode || metadataString(target.Metadata, "ownershipMode") == observeOnlyOwnershipMode
	}
	return selected.SourceStatus != ""
}

func runtimeGraphRelations(graph contractresource.ResourceRelationsView, namespace string) ([]string, []string, map[string]struct{}, []domainresource.WorkloadRelationView) {
	services := make([]string, 0)
	ingresses := make([]string, 0)
	pods := make(map[string]struct{})
	routes := make([]domainresource.WorkloadRelationView, 0)
	for _, node := range graph.Nodes {
		resource := node.Resource
		if resource.Namespace != namespace {
			continue
		}
		switch resource.Kind {
		case "Service":
			services = append(services, resource.Name)
		case "Ingress":
			ingresses = append(ingresses, resource.Name)
		case "Pod":
			pods[resource.Name] = struct{}{}
		case "HTTPRoute", "GRPCRoute":
			routes = append(routes, domainresource.WorkloadRelationView{Kind: resource.Kind, Name: resource.Name, Namespace: resource.Namespace, Relation: "routes-service"})
		}
	}
	return uniqueTrimmedStrings(services), uniqueTrimmedStrings(ingresses), pods, routes
}

func filterServicesByNames(items []domainresource.ServiceView, names map[string]struct{}, namespace string) []domainresource.ServiceView {
	filtered := make([]domainresource.ServiceView, 0)
	for _, item := range items {
		if item.Namespace != namespace {
			continue
		}
		if _, ok := names[item.Name]; ok {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func selectRuntimePods(pods []domainresource.PodView, selector map[string]string, graphPods map[string]struct{}, workload domaindelivery.ApplicationRuntimeWorkload) []domainresource.PodView {
	if len(selector) > 0 {
		return dedupePods(filterPodsBySelector(pods, selector))
	}
	if workload.WorkloadKind == "HelmRelease" || workload.WorkloadKind == "CustomResource" {
		if len(graphPods) == 0 {
			return nil
		}
		filtered := make([]domainresource.PodView, 0, len(graphPods))
		for _, pod := range pods {
			if _, ok := graphPods[pod.Name]; ok {
				filtered = append(filtered, pod)
			}
		}
		return dedupePods(filtered)
	}
	return dedupePods(pods)
}

func selectRuntimeIngresses(all []domainresource.IngressView, services []domainresource.ServiceView, graphNames []string, namespace string) []domainresource.IngressView {
	selected := filterIngressesByServices(all, services)
	nameSet := make(map[string]struct{}, len(graphNames))
	for _, name := range graphNames {
		nameSet[name] = struct{}{}
	}
	byName := make(map[string]domainresource.IngressView, len(all))
	for _, item := range all {
		if item.Namespace == namespace {
			byName[item.Name] = item
		}
	}
	for name := range nameSet {
		if full, ok := byName[name]; ok {
			selected = append(selected, full)
		} else {
			selected = append(selected, domainresource.IngressView{Name: name, Namespace: namespace})
		}
	}
	return dedupeIngresses(selected)
}

func dedupePods(items []domainresource.PodView) []domainresource.PodView {
	seen := make(map[string]struct{}, len(items))
	result := make([]domainresource.PodView, 0, len(items))
	for _, item := range items {
		key := item.Namespace + "/" + item.Name
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, item)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result
}

func dedupeIngresses(items []domainresource.IngressView) []domainresource.IngressView {
	seen := make(map[string]struct{}, len(items))
	result := make([]domainresource.IngressView, 0, len(items))
	for _, item := range items {
		key := item.Namespace + "/" + item.Name
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, item)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result
}

func dedupeWorkloadRelations(items []domainresource.WorkloadRelationView) []domainresource.WorkloadRelationView {
	seen := make(map[string]struct{}, len(items))
	result := make([]domainresource.WorkloadRelationView, 0, len(items))
	for _, item := range items {
		key := item.Kind + "/" + item.Namespace + "/" + item.Name + "/" + item.Relation
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, item)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Kind != result[j].Kind {
			return result[i].Kind < result[j].Kind
		}
		if result[i].Name != result[j].Name {
			return result[i].Name < result[j].Name
		}
		return result[i].Relation < result[j].Relation
	})
	return result
}

func uniqueTrimmedStrings(items []string) []string {
	seen := make(map[string]struct{}, len(items))
	result := make([]string, 0, len(items))
	for _, item := range items {
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		result = append(result, item)
	}
	sort.Strings(result)
	return result
}

func labelsMatchAnyJob(labels map[string]string, jobs map[string]struct{}) bool {
	for _, key := range []string{"job-name", "batch.kubernetes.io/job-name"} {
		if _, ok := jobs[labels[key]]; ok {
			return true
		}
	}
	return false
}
