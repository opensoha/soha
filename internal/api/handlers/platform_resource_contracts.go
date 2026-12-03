package handlers

import (
	"context"
	"io"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	contractresource "github.com/opensoha/soha/contracts/resource"
	appresource "github.com/opensoha/soha/internal/application/resource"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainoperation "github.com/opensoha/soha/internal/domain/operation"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
)

type PodReader interface {
	ListPods(context.Context, domainidentity.Principal, string, string) ([]domainresource.PodView, error)
	GetWorkloadOverview(context.Context, domainidentity.Principal, string, string) (domainresource.WorkloadOverviewView, error)
	GetPodDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.PodDetailView, error)
	GetPodLogs(context.Context, domainidentity.Principal, string, string, string, string, int64, int64, bool, string) (domainresource.PodLogsView, error)
}

type PodResourceEditor interface {
	DeletePodWithExpectedUID(context.Context, domainidentity.Principal, string, string, string, string) error
	GetPodYAML(context.Context, domainidentity.Principal, string, string, string) (domainresource.ResourceYAMLView, error)
	ApplyPodYAML(context.Context, domainidentity.Principal, string, string, string, string) (domainresource.ResourceYAMLView, error)
}

type PodDiagnostics interface {
	GetPodMetricsForIdentity(context.Context, domainidentity.Principal, string, string, string, string, string, int, int) (domainresource.PodMetricsView, error)
	ExecPod(context.Context, domainidentity.Principal, string, string, string, string, string, int64) (domainresource.PodExecView, error)
}

type DeploymentReader interface {
	ListDeployments(context.Context, domainidentity.Principal, string, string) ([]domainresource.DeploymentView, error)
	GetDeploymentDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.DeploymentDetailView, error)
	GetDeploymentYAML(context.Context, domainidentity.Principal, string, string, string) (domainresource.ResourceYAMLView, error)
	GetDeploymentMetrics(context.Context, domainidentity.Principal, string, string, string, int, int) (domainresource.ResourceMetricsView, error)
	GetDeploymentRolloutStatus(context.Context, domainidentity.Principal, string, string, string) (domainresource.DeploymentRolloutStatusView, error)
}

type DeploymentEditor interface {
	ApplyDeploymentYAML(context.Context, domainidentity.Principal, string, string, string, string) (domainresource.ResourceYAMLView, error)
	ListDeploymentRolloutHistory(context.Context, domainidentity.Principal, string, string, string) ([]domainresource.RolloutHistoryView, error)
	RestartDeployment(context.Context, domainidentity.Principal, string, string, string) error
	RollbackDeployment(context.Context, domainidentity.Principal, string, string, string, string) (domainresource.DeploymentRollbackView, error)
	ScaleDeployment(context.Context, domainidentity.Principal, string, string, string, int32) error
}

type StatefulSetReader interface {
	ListStatefulSetRolloutHistory(context.Context, domainidentity.Principal, string, string, string) ([]domainresource.RolloutHistoryView, error)
	GetStatefulSetRevisionYAML(context.Context, domainidentity.Principal, string, string, string, string) (domainresource.ResourceYAMLView, error)
	ListStatefulSets(context.Context, domainidentity.Principal, string, string) ([]domainresource.StatefulSetView, error)
	GetStatefulSetDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.StatefulSetDetailView, error)
	GetStatefulSetYAML(context.Context, domainidentity.Principal, string, string, string) (domainresource.ResourceYAMLView, error)
	GetStatefulSetMetrics(context.Context, domainidentity.Principal, string, string, string, int, int) (domainresource.ResourceMetricsView, error)
}

type StatefulSetEditor interface {
	ApplyStatefulSetYAML(context.Context, domainidentity.Principal, string, string, string, string) (domainresource.ResourceYAMLView, error)
	RestartStatefulSet(context.Context, domainidentity.Principal, string, string, string) error
	ScaleStatefulSet(context.Context, domainidentity.Principal, string, string, string, int32) error
}

type DaemonSetReader interface {
	ListDaemonSetRolloutHistory(context.Context, domainidentity.Principal, string, string, string) ([]domainresource.RolloutHistoryView, error)
	GetDaemonSetRevisionYAML(context.Context, domainidentity.Principal, string, string, string, string) (domainresource.ResourceYAMLView, error)
	ListDaemonSets(context.Context, domainidentity.Principal, string, string) ([]domainresource.DaemonSetView, error)
	GetDaemonSetDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.DaemonSetDetailView, error)
	GetDaemonSetYAML(context.Context, domainidentity.Principal, string, string, string) (domainresource.ResourceYAMLView, error)
	GetDaemonSetMetrics(context.Context, domainidentity.Principal, string, string, string, int, int) (domainresource.ResourceMetricsView, error)
}

type DaemonSetEditor interface {
	ApplyDaemonSetYAML(context.Context, domainidentity.Principal, string, string, string, string) (domainresource.ResourceYAMLView, error)
	RestartDaemonSet(context.Context, domainidentity.Principal, string, string, string) error
}

type JobService interface {
	GetJobMetrics(context.Context, domainidentity.Principal, string, string, string, int, int) (domainresource.ResourceMetricsView, error)
	ListJobs(context.Context, domainidentity.Principal, string, string) ([]domainresource.JobView, error)
	GetJobDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.JobDetailView, error)
	GetJobYAML(context.Context, domainidentity.Principal, string, string, string) (domainresource.ResourceYAMLView, error)
	ApplyJobYAML(context.Context, domainidentity.Principal, string, string, string, string) (domainresource.ResourceYAMLView, error)
}

type CronJobService interface {
	ListCronJobs(context.Context, domainidentity.Principal, string, string) ([]domainresource.CronJobView, error)
	GetCronJobDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.CronJobDetailView, error)
	GetCronJobYAML(context.Context, domainidentity.Principal, string, string, string) (domainresource.ResourceYAMLView, error)
	ApplyCronJobYAML(context.Context, domainidentity.Principal, string, string, string, string) (domainresource.ResourceYAMLView, error)
	SetCronJobSuspend(context.Context, domainidentity.Principal, string, string, string, bool) (domainresource.CronJobDetailView, error)
}

type WorkloadFinOpsService interface {
	GetWorkloadFinOps(context.Context, domainidentity.Principal, string, string, string, string) (sohaapi.KubernetesWorkloadFinOps, error)
}

type WorkloadSnapshotService interface {
	GenerateWorkloadSnapshot(context.Context, domainidentity.Principal, string, domainresource.WorkloadSnapshotRequest) (domainresource.WorkloadSnapshot, error)
}

type WorkloadInventoryService interface {
	GetReplicaSetMetrics(context.Context, domainidentity.Principal, string, string, string, int, int) (domainresource.ResourceMetricsView, error)
	GetReplicationControllerMetrics(context.Context, domainidentity.Principal, string, string, string, int, int) (domainresource.ResourceMetricsView, error)
	ListReplicaSets(context.Context, domainidentity.Principal, string, string) ([]domainresource.ReplicaSetView, error)
	GetReplicaSetDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.ReplicaSetDetailView, error)
	GetReplicationControllerDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.ReplicationControllerDetailView, error)
	ListHorizontalPodAutoscalers(context.Context, domainidentity.Principal, string, string) ([]domainresource.HorizontalPodAutoscalerView, error)
	GetHorizontalPodAutoscalerDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.HorizontalPodAutoscalerDetailView, error)
	ListPodDisruptionBudgets(context.Context, domainidentity.Principal, string, string) ([]domainresource.PodDisruptionBudgetView, error)
	GetPodDisruptionBudgetDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.PodDisruptionBudgetDetailView, error)
	ListReplicationControllers(context.Context, domainidentity.Principal, string, string) ([]domainresource.ReplicationControllerView, error)
}

type PodStreamService interface {
	StreamPodLogs(context.Context, domainidentity.Principal, string, string, string, string, int64, int64, io.Writer, string) error
	StreamPodTerminal(context.Context, domainidentity.Principal, string, string, string, string, string, io.Reader, io.Writer, io.Writer, domainresource.TerminalSizeQueue, string) error
}

type ClusterLogService interface {
	QueryClusterLogs(context.Context, domainidentity.Principal, string, domainresource.LogQuery) (domainresource.LogPage, error)
	IssueClusterLogStreamTicket(context.Context, domainidentity.Principal, domainidentity.AccessContext, string, domainresource.LogQuery) (domainidentity.StreamTicket, error)
	StreamClusterLogsFromTicket(context.Context, domainidentity.Principal, domainidentity.AccessContext, string, func(domainresource.LogStreamEvent) error) error
}

type ResourceCreator interface {
	CreateResourceFromYAML(context.Context, domainidentity.Principal, string, string, string, string) (domainresource.ResourceYAMLView, error)
}

type ResourceCreationService interface {
	DecideCreateScope(context.Context, domainidentity.Principal, string, domainresource.ResourceCreateScopeDecisionRequest) (domainresource.ResourceCreateScopeDecision, error)
	PreflightCreate(context.Context, domainidentity.Principal, string, domainresource.ResourceCreateRequest) (domainresource.ResourceCreatePreflight, error)
	ExecuteCreate(context.Context, domainidentity.Principal, string, domainresource.ResourceCreateRequest) (domainresource.ResourceCreateExecution, error)
}

type ConfigMapService interface {
	ListConfigMaps(context.Context, domainidentity.Principal, string, string) ([]domainresource.ConfigMapView, error)
	GetConfigMapDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.ConfigMapDetailView, error)
	UpdateConfigMapData(context.Context, domainidentity.Principal, string, string, string, map[string]string, map[string]string) (domainresource.ConfigMapDetailView, error)
	ListConfigMapReferences(context.Context, domainidentity.Principal, string, string, string) ([]domainresource.ConfigReferenceView, error)
}

type SecretService interface {
	GetSecretCertificate(context.Context, domainidentity.Principal, string, string, string) (domainresource.SecretCertificateView, error)
	ListSecrets(context.Context, domainidentity.Principal, string, string) ([]domainresource.SecretView, error)
	GetSecretDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.SecretDetailView, error)
	UpdateSecretData(context.Context, domainidentity.Principal, string, string, string, map[string]string) (domainresource.SecretDetailView, error)
	ListSecretReferences(context.Context, domainidentity.Principal, string, string, string) ([]domainresource.ConfigReferenceView, error)
}

type ClusterConfigurationInventory interface {
	ListPriorityClasses(context.Context, domainidentity.Principal, string) ([]domainresource.PriorityClassView, error)
	ListRuntimeClasses(context.Context, domainidentity.Principal, string) ([]domainresource.RuntimeClassView, error)
	ListMutatingWebhookConfigurations(context.Context, domainidentity.Principal, string) ([]domainresource.MutatingWebhookConfigurationView, error)
	GetMutatingWebhookConfigurationDetail(context.Context, domainidentity.Principal, string, string) (domainresource.AdmissionWebhookConfigurationDetailView, error)
	ListValidatingWebhookConfigurations(context.Context, domainidentity.Principal, string) ([]domainresource.ValidatingWebhookConfigurationView, error)
	GetValidatingWebhookConfigurationDetail(context.Context, domainidentity.Principal, string, string) (domainresource.AdmissionWebhookConfigurationDetailView, error)
}

type NamespaceConfigurationInventory interface {
	ListResourceQuotas(context.Context, domainidentity.Principal, string, string) ([]domainresource.ResourceQuotaView, error)
	GetResourceQuotaDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.ResourceQuotaDetailView, error)
	ListLimitRanges(context.Context, domainidentity.Principal, string, string) ([]domainresource.LimitRangeView, error)
	GetLimitRangeDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.LimitRangeDetailView, error)
	ListLeases(context.Context, domainidentity.Principal, string, string) ([]domainresource.LeaseView, error)
}

type ConfigurationInventoryService interface {
	ClusterConfigurationInventory
	NamespaceConfigurationInventory
}

type NetworkOverviewService interface {
	ListTLSCertificates(context.Context, domainidentity.Principal, appresource.TLSCertificateQuery) (appresource.TLSCertificatePage, error)
	RetryTLSCertificate(context.Context, domainidentity.Principal, string, contractresource.TLSCertificateRetryRequest) (contractresource.TLSCertificateRetryResult, error)
	ListServices(context.Context, domainidentity.Principal, string, string) ([]domainresource.ServiceView, error)
	GetServiceDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.ServiceDetailView, error)
	GetNetworkTopology(context.Context, domainidentity.Principal, string, string) (domainresource.NetworkTopologyView, error)
	GetServiceMetrics(context.Context, domainidentity.Principal, string, string, string, int, int) (domainresource.ResourceMetricsView, error)
}

type NetworkInventoryService interface {
	ListIngresses(context.Context, domainidentity.Principal, string, string) ([]domainresource.IngressView, error)
	GetIngressDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.IngressDetailView, error)
	ListEndpointSlices(context.Context, domainidentity.Principal, string, string) ([]domainresource.EndpointSliceView, error)
	GetEndpointSliceDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.EndpointSliceDetailView, error)
	ListNetworkPolicies(context.Context, domainidentity.Principal, string, string) ([]domainresource.NetworkPolicyView, error)
	GetNetworkPolicyDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.NetworkPolicyDetailView, error)
	ListIngressClasses(context.Context, domainidentity.Principal, string) ([]domainresource.IngressClassView, error)
	GetIngressClassDetail(context.Context, domainidentity.Principal, string, string) (domainresource.IngressClassDetailView, error)
}

type GatewayRoutingService interface {
	ListGatewayClasses(context.Context, domainidentity.Principal, string) ([]domainresource.GatewayClassView, error)
	GetGatewayClassDetail(context.Context, domainidentity.Principal, string, string) (domainresource.GatewayClassDetailView, error)
	ListGateways(context.Context, domainidentity.Principal, string, string) ([]domainresource.GatewayView, error)
	GetGatewayDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.GatewayDetailView, error)
	ListHTTPRoutes(context.Context, domainidentity.Principal, string, string) ([]domainresource.HTTPRouteView, error)
	GetHTTPRouteDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.HTTPRouteDetailView, error)
}

type GatewayPolicyService interface {
	ListBackendTLSPolicies(context.Context, domainidentity.Principal, string, string) ([]domainresource.BackendTLSPolicyView, error)
	GetBackendTLSPolicyDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.BackendTLSPolicyDetailView, error)
	ListGRPCRoutes(context.Context, domainidentity.Principal, string, string) ([]domainresource.GRPCRouteView, error)
	GetGRPCRouteDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.GRPCRouteDetailView, error)
	ListReferenceGrants(context.Context, domainidentity.Principal, string, string) ([]domainresource.ReferenceGrantView, error)
	GetReferenceGrantDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.ReferenceGrantDetailView, error)
}

type PersistentVolumeClaimService interface {
	ListPersistentVolumeClaims(context.Context, domainidentity.Principal, string, string) ([]domainresource.PersistentVolumeClaimView, error)
	GetPersistentVolumeClaimDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.PersistentVolumeClaimDetailView, error)
}

type PersistentVolumeService interface {
	ListPersistentVolumes(context.Context, domainidentity.Principal, string) ([]domainresource.PersistentVolumeView, error)
	GetPersistentVolumeDetail(context.Context, domainidentity.Principal, string, string) (domainresource.PersistentVolumeDetailView, error)
}

type StorageClassService interface {
	ListStorageClasses(context.Context, domainidentity.Principal, string) ([]domainresource.StorageClassView, error)
	GetStorageClassDetail(context.Context, domainidentity.Principal, string, string) (domainresource.StorageClassDetailView, error)
}

type ServiceAccountService interface {
	ListServiceAccounts(context.Context, domainidentity.Principal, string, string) ([]domainresource.ServiceAccountView, error)
	GetServiceAccountDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.ServiceAccountDetailView, error)
}

type RoleService interface {
	ListRoles(context.Context, domainidentity.Principal, string, string) ([]domainresource.RoleView, error)
	GetRoleDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.RoleDetailView, error)
}

type RoleBindingService interface {
	ListRoleBindings(context.Context, domainidentity.Principal, string, string) ([]domainresource.RoleBindingView, error)
	ListRoleBindingsForServiceAccount(context.Context, domainidentity.Principal, string, string, string) ([]domainresource.RoleBindingView, error)
	GetRoleBindingDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.RoleBindingDetailView, error)
}

type NamespacedRBACService interface {
	ServiceAccountService
	RoleService
	RoleBindingService
	ReviewSubjectAccess(context.Context, domainidentity.Principal, string, domainresource.SubjectAccessReviewInput) (domainresource.SubjectAccessReviewResult, error)
}

type ClusterRBACService interface {
	ListClusterRoles(context.Context, domainidentity.Principal, string) ([]domainresource.ClusterRoleView, error)
	GetClusterRoleDetail(context.Context, domainidentity.Principal, string, string) (domainresource.ClusterRoleDetailView, error)
	ListClusterRoleBindings(context.Context, domainidentity.Principal, string) ([]domainresource.ClusterRoleBindingView, error)
	ListClusterRoleBindingsForServiceAccount(context.Context, domainidentity.Principal, string, string, string) ([]domainresource.ClusterRoleBindingView, error)
	GetClusterRoleBindingDetail(context.Context, domainidentity.Principal, string, string) (domainresource.ClusterRoleBindingDetailView, error)
}

type CRDReader interface {
	GetCRDResourceAccess(context.Context, domainidentity.Principal, string, string, string) (contractresource.CustomResourceAccess, error)
	ListCRDs(context.Context, domainidentity.Principal, string) ([]domainresource.CRDView, error)
	ListCRDResources(context.Context, domainidentity.Principal, string, string, string) ([]domainresource.CustomResourceView, error)
	GetCRDResourceYAML(context.Context, domainidentity.Principal, string, string, string, string) (domainresource.ResourceYAMLView, error)
}

type CRDEditor interface {
	DeleteCRDDefinition(context.Context, domainidentity.Principal, string, string, string) error
	CreateCRDResourceFromYAML(context.Context, domainidentity.Principal, string, string, string, string) (domainresource.ResourceYAMLView, error)
	ApplyCRDResourceYAML(context.Context, domainidentity.Principal, string, string, string, string, string) (domainresource.ResourceYAMLView, error)
	DeleteCRDResource(context.Context, domainidentity.Principal, string, string, string, string, string) error
}

type HelmCatalogService interface {
	ListHelmCharts(context.Context, domainidentity.Principal, string, string, int, int) (domainresource.HelmChartCatalogView, error)
	GetHelmChartDetail(context.Context, domainidentity.Principal, string, string, string, string) (domainresource.HelmChartDetailView, error)
	GetHelmChartValuesTemplate(context.Context, domainidentity.Principal, string, string, string, string) (domainresource.HelmChartValuesTemplateView, error)
	InstallHelmChart(context.Context, domainidentity.Principal, string, domainresource.HelmChartInstallInput) (domainresource.HelmChartInstallResult, error)
}

type HelmReleaseReader interface {
	ListHelmReleases(context.Context, domainidentity.Principal, string, string) ([]domainresource.HelmReleaseView, error)
	GetHelmReleaseDetail(context.Context, domainidentity.Principal, string, string, string) (domainresource.HelmReleaseDetailView, error)
	ListHelmReleaseHistory(context.Context, domainidentity.Principal, string, string, string) ([]domainresource.HelmReleaseHistoryView, error)
	GetHelmReleaseValues(context.Context, domainidentity.Principal, string, string, string, string) (domainresource.HelmValuesView, error)
	GetHelmReleaseManifest(context.Context, domainidentity.Principal, string, string, string, string) (domainresource.HelmReleaseManifestView, error)
}

type HelmReleaseEditor interface {
	UpdateHelmReleaseValuesWithRevision(context.Context, domainidentity.Principal, string, string, string, string, int) (domainresource.HelmValuesView, error)
	PlanHelmReleaseRollback(context.Context, domainidentity.Principal, string, string, string, domainresource.HelmReleaseRollbackInput) (domainoperation.Plan, error)
	RollbackHelmRelease(context.Context, domainidentity.Principal, string, string, string, domainresource.HelmReleaseRollbackInput) (domainresource.HelmReleaseDetailView, error)
	DeleteHelmRelease(context.Context, domainidentity.Principal, string, string, string) error
}

type NamespaceService interface {
	ListNamespaces(context.Context, domainidentity.Principal, string) ([]domainresource.NamespaceView, error)
	CreateNamespace(context.Context, domainidentity.Principal, string, domainresource.NamespaceUpsertInput) (domainresource.NamespaceView, error)
	UpdateNamespace(context.Context, domainidentity.Principal, string, string, domainresource.NamespaceUpsertInput) (domainresource.NamespaceView, error)
	DeleteNamespace(context.Context, domainidentity.Principal, string, string) error
}

type NodeReader interface {
	ListNodes(context.Context, domainidentity.Principal, string) ([]domainresource.NodeView, error)
	GetNodeDetail(context.Context, domainidentity.Principal, string, string) (domainresource.NodeDetailView, error)
	GetNodeYAML(context.Context, domainidentity.Principal, string, string) (domainresource.ResourceYAMLView, error)
}

type NodeEditor interface {
	ApplyNodeYAML(context.Context, domainidentity.Principal, string, string, string) (domainresource.ResourceYAMLView, error)
	UpdateNode(context.Context, domainidentity.Principal, string, string, domainresource.NodeUpdateInput) (domainresource.NodeDetailView, error)
	SetNodeUnschedulable(context.Context, domainidentity.Principal, string, string, bool) error
	DrainNode(context.Context, domainidentity.Principal, string, string, domainresource.NodeDrainInput) error
	DeleteNode(context.Context, domainidentity.Principal, string, string) error
}

type GenericResourceService interface {
	GetResourceYAML(context.Context, domainidentity.Principal, string, string, string, string) (domainresource.ResourceYAMLView, error)
	PlanResourceYAMLUpdate(context.Context, domainidentity.Principal, string, domainresource.ResourceUpdatePlanRequest) (domainoperation.Plan, error)
	ApplyResourceYAMLByKind(context.Context, domainidentity.Principal, string, string, string, string, string) (domainresource.ResourceYAMLView, error)
	DeleteResourceByKind(context.Context, domainidentity.Principal, string, string, string, string) error
	DeleteDeploymentWithExpectedUID(context.Context, domainidentity.Principal, string, string, string, string) error
}

type PortForwardService interface {
	ListPortForwards(context.Context, domainidentity.Principal, string) ([]domainresource.PortForwardSessionView, error)
	RegisterPortForward(context.Context, domainidentity.Principal, string, domainresource.PortForwardRegisterInput) (domainresource.PortForwardSessionView, error)
	StopPortForward(context.Context, domainidentity.Principal, string, string) error
}

type ClusterEventService interface {
	ListClusterEvents(context.Context, domainidentity.Principal, string, string, int) ([]domainresource.ClusterEventView, error)
}

type ResourceSearchService interface {
	SearchResources(context.Context, domainidentity.Principal, string, domainresource.ResourceSearchInput) (domainresource.ResourceSearchResult, error)
}

type ResourceEventStreamService interface {
	SubscribeResourceEvents(context.Context, domainidentity.Principal, string, string, []string) (<-chan domainresource.ResourceStreamEvent, func(), error)
}

type ResourceGraphService interface {
	GetResourceGraph(context.Context, domainidentity.Principal, string, string, string, string) (domainresource.ResourceGraph, error)
	GetCustomResourceGraph(context.Context, domainidentity.Principal, domainresource.ResourceRef, string) (domainresource.ResourceGraph, error)
}

type SecurityPostureService interface {
	GetSecurityPosture(context.Context, domainidentity.Principal, string, string, int) (domainresource.SecurityPosture, error)
}

// ResourceServices wires independently replaceable capability contracts.
type ResourceServices struct {
	PodTerminals           PodTerminalService
	PodReader              PodReader
	PodEditor              PodResourceEditor
	PodDiagnostics         PodDiagnostics
	PodStreams             PodStreamService
	Logs                   ClusterLogService
	DeploymentReader       DeploymentReader
	DeploymentEditor       DeploymentEditor
	StatefulSetReader      StatefulSetReader
	StatefulSetEditor      StatefulSetEditor
	DaemonSetReader        DaemonSetReader
	DaemonSetEditor        DaemonSetEditor
	Jobs                   JobService
	CronJobs               CronJobService
	WorkloadInventory      WorkloadInventoryService
	WorkloadFinOps         WorkloadFinOpsService
	Creator                ResourceCreator
	ResourceCreation       ResourceCreationService
	WorkloadSnapshots      WorkloadSnapshotService
	ConfigMaps             ConfigMapService
	Secrets                SecretService
	ConfigurationInventory ConfigurationInventoryService
	NetworkOverview        NetworkOverviewService
	NetworkInventory       NetworkInventoryService
	GatewayRouting         GatewayRoutingService
	GatewayPolicy          GatewayPolicyService
	PersistentVolumeClaims PersistentVolumeClaimService
	PersistentVolumes      PersistentVolumeService
	StorageClasses         StorageClassService
	NamespacedRBAC         NamespacedRBACService
	ClusterRBAC            ClusterRBACService
	CRDReader              CRDReader
	CRDEditor              CRDEditor
	Helm                   HelmCatalogService
	HelmReleaseReader      HelmReleaseReader
	HelmReleaseEditor      HelmReleaseEditor
	Namespaces             NamespaceService
	NodeReader             NodeReader
	NodeEditor             NodeEditor
	Generic                GenericResourceService
	Events                 ClusterEventService
	PortForwards           PortForwardService
	Search                 ResourceSearchService
	ResourceEvents         ResourceEventStreamService
	ResourceGraph          ResourceGraphService
	SecurityPosture        SecurityPostureService
}

type ResourceMonitoringService interface {
	GetResourceMonitoring(context.Context, domainidentity.Principal, string, contractresource.ResourceMonitoringQuery) (contractresource.ResourceMonitoringView, error)
}
