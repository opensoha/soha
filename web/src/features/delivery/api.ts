import { api } from '@/services/api-client'
import type { ApiResponse } from '@/types'
import type {
  ApplicationEnvironmentNavigation,
  ApplicationServiceDirectoryItem,
  ApplicationEnvironmentRuntimeSummary,
  HelmChartInspection,
  HelmChartInspectionInput,
  BuildpacksCapability,
  BuildTriggerRequest,
  RepositoryAnalysis,
  RepositoryAnalysisInput,
  RegistryConnectionListEnvelope,
  ProgressiveRolloutStatus,
  ProgressiveRolloutControlInput,
  ResourceRelationsView,
  DeliveryPlanServiceReferenceImpact,
} from '@opensoha/contracts/gen/ts/sohaapi'
import type {
  DeliveryDocumentSourceInfo,
  DeliveryTrigger,
  DeliveryTriggerInput,
  DeliveryTriggerEvent,
  DeliveryTemplateSource,
  DeliveryTemplateSourceInput,
  DeliveryTemplateSourceAssociation,
  DeliveryTemplateSourceRemoveInput,
  DeliveryTemplateSyncInput,
  DeliveryTemplateSyncRun,
  DeliveryTemplateSyncApplyInput,
  DeliveryDocumentKind,
  DeliveryDocumentPreviewInput,
  DeliveryDocumentPreview,
  DeliveryDocumentApplyInput,
  DeliveryDocumentImport,
  DeliveryDocumentExport,
  DeliveryArtifactListParams,
  DeliveryArtifactTraceResponse,
  DeliveryChannelPublication,
  DeliveryChannelPublicationListParams,
  DeliveryChannelPublishRequest,
  DeliveryChannelWithdrawRequest,
  DeliveryComposeRuntime,
  DeliveryVMCancelRequest,
  DeliveryVMDeployRequest,
  DeliveryVMDeployment,
  DeliveryVMDeploymentListParams,
  DeliveryVMReprobeRequest,
  DeliveryVMRetryFailedRequest,
  DeliveryVMRollbackRequest,
  DeliveryVMRuntime,
  DeliveryBatch,
  WorkflowCatalogParams,
  DeliveryExecutionHistoryParams,
  DeliveryExecutionHistoryPage,
  WorkflowCatalogPage,
  DeliveryBatchInput,
  DeliveryBatchListParams,
  DeliveryBatchActionInput,
  DeliveryWorkflow,
  DeliveryWorkflowInput,
  ApplicationEnvironment,
  ApplicationRuntimeDetail,
  ApplicationRuntimeEnvironment,
  ApplicationServicePods,
  ApplicationServiceComponent,
  ApplicationWorkloadRuntimeDetail,
  ApplicationWorkflowInput,
  BuildRecord,
  BuildTemplate,
  BuildTemplateInput,
  ServiceDeploymentTemplate,
  ServiceDeploymentTemplateInput,
  DeploymentTemplatePreview,
  DeploymentTemplatePreviewInput,
  DeliveryApplication,
  DeliveryApplicationDetail,
  DeliveryApplicationEnvironmentDetail,
  DeliveryBlueprint,
  DeliveryClusterList,
  DeliveryDeploymentRef,
  DeliveryDeploymentRollbackInput,
  DeliveryEnvironment,
  DeliveryExecutionLog,
  DeliveryGatewayManifest,
  DeliveryGatewayReadinessParams,
  DeliveryListParams,
  ReleaseBoardListParams,
  ReleaseBundleListParams,
  ExecutionTaskListParams,
  RepositoryListParams,
  GitReferenceParams,
  GitCommitParams,
  DeliveryRepository,
  GitProject,
  GitReference,
  GitCommit,
  DeliveryPlan,
  DeliveryPlanConfirmResult,
  DeliveryPlanRequest,
  DeliveryRecordInput,
  DeliveryRuntimeDetail,
  DeliveryRuntimeKind,
  DeliveryReleaseBundlePromoteRequest,
  DeliveryReleaseBundleSignatureRequest,
  DeliveryRunnerIdentity,
  DeliveryRunnerIdentityInput,
  DeliverySigningKey,
  DeliverySigningKeyInput,
  DeliveryTargetCandidatePage,
  DeliveryTargetCandidateParams,
  DeliveryWorkloadMetricsRef,
  DeliveryWorkloadRef,
  DeliveryWorkloadRestartInput,
  ExecutionArtifact,
  ExecutionCallbackInput,
  ExecutionTask,
  ExecutionTaskActionInput,
  RegistryRecord,
  RegistryInput,
  ReleaseBoardEntry,
  ReleaseBundle,
  ReleaseRecord,
  RenderedDeliverySpec,
  ResourceMetrics,
  RolloutHistoryRecord,
  TemplateUsageSummary,
  WorkflowDecisionInput,
  WorkflowRun,
  WorkflowTemplate,
  KubernetesServiceImportInput,
  KubernetesServiceImportResult,
  HelmReleaseCandidate,
  HelmReleaseImportInput,
  HelmReleaseImportResult,
} from './types'

async function unwrap<T>(request: Promise<ApiResponse<T>>): Promise<T> {
  const response = await request
  return response.data
}

async function discard(request: Promise<unknown>): Promise<void> {
  await request
}

function verifiedServicePods(projection: ApplicationServicePods): ApplicationServicePods {
  if (!['available', 'partial'].includes(projection.status)) return { ...projection, items: [] }
  const observed = new Map<string, ApplicationServicePods['items'][number]>()
  const conflicts = new Set<string>()
  let incomplete = false
  for (const item of projection.items ?? []) {
    if (!item.clusterId || !item.pod.namespace || !item.pod.name || !item.pod.uid?.trim()) {
      incomplete = true
      continue
    }
    const key = JSON.stringify([item.clusterId, item.pod.namespace, item.pod.name])
    const previous = observed.get(key)
    if (previous && previous.pod.uid !== item.pod.uid) conflicts.add(key)
    observed.set(key, item)
  }
  return {
    ...projection,
    status: incomplete || conflicts.size > 0 ? 'partial' : projection.status,
    items: [...observed].filter(([key]) => !conflicts.has(key)).map(([, item]) => item),
  }
}

function segment(value: string) {
  return encodeURIComponent(value.trim())
}

function withQuery(path: string, params: object = {}) {
  const search = new URLSearchParams()
  Object.entries(params).forEach(([key, value]) => {
    if (value !== undefined && value !== null && value !== '') {
      search.set(key, String(value))
    }
  })
  const query = search.toString()
  return query ? `${path}?${query}` : path
}

function deliveryArtifactDownloadApiPath(artifactId: string) {
  return `/delivery/artifacts/${encodeURIComponent(artifactId)}/download`
}

function deliveryArtifactDownloadPath(artifactId: string) {
  return `/api/v1${deliveryArtifactDownloadApiPath(artifactId)}`
}

export function deliveryRuntimeDetailPath(kind: DeliveryRuntimeKind, id: string) {
  const encoded = segment(id)
  switch (kind) {
    case 'build':
      return `/delivery/runtime/builds/${encoded}`
    case 'workflow':
      return `/delivery/runtime/workflows/${encoded}`
    case 'release':
      return `/delivery/runtime/releases/${encoded}`
    case 'release_bundle':
      return `/delivery/runtime/release-bundles/${encoded}`
    case 'execution_task':
      return `/delivery/runtime/execution-tasks/${encoded}`
  }
}

function applicationListPath(
  base: '/builds' | '/releases' | '/workflows',
  params: DeliveryListParams,
) {
  return withQuery(base, {
    applicationId: params.applicationId?.trim(),
    ...(base === '/builds' ? { buildSourceId: params.buildSourceId?.trim() } : {}),
    ...(base === '/workflows'
      ? { applicationEnvironmentId: params.applicationEnvironmentId?.trim() }
      : {}),
    limit: params.limit,
  })
}

function workloadRuntimePath(ref: DeliveryWorkloadRef) {
  return `/applications/${segment(ref.applicationId)}/application-environments/${segment(ref.applicationEnvironmentId)}/workloads/${segment(ref.workloadName)}/runtime`
}

function workloadMetricsPath(ref: DeliveryWorkloadMetricsRef) {
  return withQuery(
    `/clusters/${segment(ref.clusterId)}/workloads/deployments/${segment(ref.workloadName)}/metrics`,
    {
      namespace: ref.namespace.trim(),
      rangeMinutes: ref.rangeMinutes ?? 60,
    },
  )
}

function deploymentRolloutsPath(ref: DeliveryDeploymentRef) {
  return withQuery(
    `/clusters/${segment(ref.clusterId)}/workloads/deployments/${segment(ref.workloadName)}/rollouts`,
    { namespace: ref.namespace.trim() },
  )
}

function gatewayReadinessPath(params: DeliveryGatewayReadinessParams) {
  return withQuery('/ai-gateway/capabilities', {
    source: params.source?.trim() || 'delivery-workbench',
    skillId: params.skillId.trim(),
  })
}

export const deliveryApi = {
  documents: {
    source: (kind: DeliveryDocumentKind, id: string, version?: number) =>
      unwrap(
        api.get<ApiResponse<DeliveryDocumentSourceInfo>>(
          withQuery(`/delivery/documents/${segment(kind)}/${segment(id)}/source`, { version }),
        ),
      ),
    preview: (input: DeliveryDocumentPreviewInput) =>
      unwrap(api.post<ApiResponse<DeliveryDocumentPreview>>('/delivery/documents/preview', input)),
    apply: (previewId: string, input: DeliveryDocumentApplyInput) =>
      unwrap(
        api.post<ApiResponse<DeliveryDocumentImport>>(
          `/delivery/documents/imports/${segment(previewId)}/apply`,
          input,
        ),
      ),
    export: (kind: DeliveryDocumentKind, id: string, format: 'yaml' | 'json', version?: number) =>
      unwrap(
        api.get<ApiResponse<DeliveryDocumentExport>>(
          withQuery(`/delivery/documents/${segment(kind)}/${segment(id)}/export`, {
            format,
            version,
          }),
        ),
      ),
  },
  triggers: {
    list: (targetKind: string, targetId: string, offset = 0) =>
      unwrap(
        api.get<ApiResponse<DeliveryTrigger[]>>(
          withQuery('/delivery/triggers', { targetKind, targetId, offset, limit: 50 }),
        ),
      ),
    create: (input: DeliveryTriggerInput) =>
      unwrap(api.post<ApiResponse<DeliveryTrigger>>('/delivery/triggers', input)),
    update: (id: string, input: DeliveryTriggerInput) =>
      unwrap(api.put<ApiResponse<DeliveryTrigger>>(`/delivery/triggers/${segment(id)}`, input)),
    events: (id: string, offset = 0) =>
      unwrap(
        api.get<ApiResponse<DeliveryTriggerEvent[]>>(
          withQuery(`/delivery/triggers/${segment(id)}/events`, { offset, limit: 50 }),
        ),
      ),
  },
  templateSources: {
    list: (offset = 0, limit = 50) =>
      unwrap(
        api.get<ApiResponse<DeliveryTemplateSource[]>>(
          withQuery('/delivery/template-sources', { offset, limit }),
        ),
      ),
    detail: (id: string) =>
      unwrap(
        api.get<ApiResponse<DeliveryTemplateSource>>(`/delivery/template-sources/${segment(id)}`),
      ),
    create: (input: DeliveryTemplateSourceInput) =>
      unwrap(api.post<ApiResponse<DeliveryTemplateSource>>('/delivery/template-sources', input)),
    update: (id: string, input: DeliveryTemplateSourceInput) =>
      unwrap(
        api.put<ApiResponse<DeliveryTemplateSource>>(
          `/delivery/template-sources/${segment(id)}`,
          input,
        ),
      ),
    remove: (id: string, input: DeliveryTemplateSourceRemoveInput) =>
      discard(api.delete(`/delivery/template-sources/${segment(id)}`, input)),
    objects: (id: string, offset = 0, limit = 50) =>
      unwrap(
        api.get<ApiResponse<DeliveryTemplateSourceAssociation[]>>(
          withQuery(`/delivery/template-sources/${segment(id)}/objects`, { offset, limit }),
        ),
      ),
    sync: (id: string, input: DeliveryTemplateSyncInput) =>
      unwrap(
        api.post<ApiResponse<DeliveryTemplateSyncRun>>(
          `/delivery/template-sources/${segment(id)}/sync`,
          input,
        ),
      ),
    runs: (id: string, offset = 0, limit = 50) =>
      unwrap(
        api.get<ApiResponse<DeliveryTemplateSyncRun[]>>(
          withQuery(`/delivery/template-sources/${segment(id)}/sync-runs`, { offset, limit }),
        ),
      ),
    run: (id: string, runId: string) =>
      unwrap(
        api.get<ApiResponse<DeliveryTemplateSyncRun>>(
          `/delivery/template-sources/${segment(id)}/sync-runs/${segment(runId)}`,
        ),
      ),
    apply: (id: string, runId: string, input: DeliveryTemplateSyncApplyInput) =>
      unwrap(
        api.post<ApiResponse<DeliveryTemplateSyncRun>>(
          `/delivery/template-sources/${segment(id)}/sync-runs/${segment(runId)}/apply`,
          input,
        ),
      ),
    detach: (
      id: string,
      kind: DeliveryDocumentKind,
      objectId: string,
      input: DeliveryTemplateSourceRemoveInput,
    ) =>
      discard(
        api.post(
          `/delivery/template-sources/${segment(id)}/objects/${segment(kind)}/${segment(objectId)}/detach`,
          input,
        ),
      ),
  },
  deliveryWorkflows: {
    list: () => unwrap(api.get<ApiResponse<DeliveryWorkflow[]>>('/delivery-workflows')),
    detail: (id: string) =>
      unwrap(api.get<ApiResponse<DeliveryWorkflow>>(`/delivery-workflows/${segment(id)}`)),
    create: (input: DeliveryWorkflowInput) =>
      unwrap(api.post<ApiResponse<DeliveryWorkflow>>('/delivery-workflows', input)),
    update: (id: string, input: DeliveryWorkflowInput) =>
      unwrap(api.put<ApiResponse<DeliveryWorkflow>>(`/delivery-workflows/${segment(id)}`, input)),
  },
  batches: {
    list: (params: DeliveryBatchListParams = {}) =>
      unwrap(
        api.get<ApiResponse<DeliveryBatch[]>>(
          withQuery('/delivery-batches', {
            applicationId: params.applicationId?.trim(),
            serviceId: params.serviceId?.trim(),
            workflowId: params.workflowId?.trim(),
            limit: params.limit,
          }),
        ),
      ),
    detail: (id: string) =>
      unwrap(api.get<ApiResponse<DeliveryBatch>>(`/delivery-batches/${segment(id)}`)),
    create: (input: DeliveryBatchInput) =>
      unwrap(api.post<ApiResponse<DeliveryBatch>>('/delivery-batches', input)),
    cancel: (id: string, input: DeliveryBatchActionInput = {}) =>
      unwrap(
        api.post<ApiResponse<DeliveryBatch>>(`/delivery-batches/${segment(id)}/cancel`, input),
      ),
  },
  repositories: {
    list: (params: RepositoryListParams = {}) =>
      unwrap(
        api.get<ApiResponse<DeliveryRepository[]>>(
          withQuery('/repositories', {
            applicationId: params.applicationId?.trim(),
            search: params.search?.trim(),
            limit: params.limit,
          }),
        ),
      ),
    create: (payload: DeliveryRecordInput) =>
      unwrap(api.post<ApiResponse<DeliveryRepository>>('/repositories', payload)),
    update: (id: string, payload: DeliveryRecordInput) =>
      unwrap(api.put<ApiResponse<DeliveryRepository>>(`/repositories/${segment(id)}`, payload)),
    delete: (id: string) => discard(api.delete(`/repositories/${segment(id)}`)),
  },
  gitlab: {
    projects: async (params: Omit<RepositoryListParams, 'applicationId'> = {}) =>
      (
        await api.get<{ items: GitProject[] }>(
          withQuery('/integrations/gitlab/projects', {
            search: params.search?.trim(),
            limit: params.limit,
          }),
        )
      ).items,
    branches: async (params: GitReferenceParams) =>
      (
        await api.get<{ items: GitReference[] }>(
          withQuery('/integrations/gitlab/branches', {
            projectId: params.projectId,
            search: params.search,
            limit: params.limit,
          }),
        )
      ).items,
    tags: async (params: GitReferenceParams) =>
      (
        await api.get<{ items: GitReference[] }>(
          withQuery('/integrations/gitlab/tags', {
            projectId: params.projectId,
            search: params.search,
            limit: params.limit,
          }),
        )
      ).items,
    commits: (params: GitCommitParams) =>
      api.get<{ items: GitCommit[]; page: number; limit: number; hasMore: boolean }>(
        withQuery('/integrations/gitlab/commits', {
          projectId: params.projectId,
          search: params.search,
          limit: params.limit,
          page: params.page,
        }),
      ),
  },
  applications: {
    inspectHelmChart: (applicationId: string, payload: HelmChartInspectionInput) =>
      unwrap(
        api.post<ApiResponse<HelmChartInspection>>(
          `/applications/${segment(applicationId)}/helm-chart`,
          payload,
        ),
      ),
    buildpacksCapability: (applicationId: string) =>
      unwrap(
        api.get<ApiResponse<BuildpacksCapability>>(
          `/applications/${segment(applicationId)}/buildpacks-capability`,
        ),
      ),
    analyzeRepository: (applicationId: string, input: RepositoryAnalysisInput) =>
      unwrap(
        api.post<ApiResponse<RepositoryAnalysis>>(
          `/applications/${segment(applicationId)}/repository-analysis`,
          input,
        ),
      ),
    list: (signal?: AbortSignal) =>
      unwrap(
        api.get<ApiResponse<DeliveryApplication[]>>(
          '/applications',
          signal ? { signal } : undefined,
        ),
      ),
    get: (id: string, signal?: AbortSignal) =>
      unwrap(
        api.get<ApiResponse<DeliveryApplication>>(
          `/applications/${segment(id)}`,
          signal ? { signal } : undefined,
        ),
      ),
    environmentNavigation: (applicationId: string, signal?: AbortSignal) =>
      unwrap(
        api.get<ApiResponse<ApplicationEnvironmentNavigation[]>>(
          `/applications/${segment(applicationId)}/application-environments`,
          { signal },
        ),
      ),
    environmentRuntimeSummary: (applicationId: string, bindingId: string, signal?: AbortSignal) =>
      unwrap(
        api.get<
          ApiResponse<
            Omit<ApplicationEnvironmentRuntimeSummary, 'environment'> & {
              environment: ApplicationRuntimeEnvironment
            }
          >
        >(
          `/applications/${segment(applicationId)}/application-environments/${segment(bindingId)}/runtime-summary`,
          signal ? { signal } : undefined,
        ),
      ),
    detail: (id: string) =>
      unwrap(
        api.get<ApiResponse<DeliveryApplicationDetail>>(`/applications/${segment(id)}/detail`),
      ),
    runtime: (id: string) =>
      unwrap(
        api.get<ApiResponse<ApplicationRuntimeDetail>>(`/applications/${segment(id)}/runtime`),
      ),
    create: (payload: DeliveryRecordInput) =>
      unwrap(api.post<ApiResponse<DeliveryApplication>>('/applications', payload)),
    update: (id: string, payload: DeliveryRecordInput) => {
      const {
        version,
        createdAt: _createdAt,
        updatedAt: _updatedAt,
        environmentCount: _environmentCount,
        ...input
      } = payload
      const expectedVersion = input.expectedVersion ?? version
      if (
        typeof expectedVersion !== 'number' ||
        !Number.isSafeInteger(expectedVersion) ||
        expectedVersion < 1
      )
        return Promise.reject(new Error('应用配置缺少有效版本，请重新加载后保存。'))
      return discard(api.put(`/applications/${segment(id)}`, { ...input, expectedVersion }))
    },
    delete: (id: string) => discard(api.delete(`/applications/${segment(id)}`)),
    serviceDirectory: (applicationId: string, signal?: AbortSignal) =>
      unwrap(
        api.get<ApiResponse<ApplicationServiceDirectoryItem[]>>(
          `/applications/${segment(applicationId)}/service-directory`,
          { signal },
        ),
      ),
    service: (applicationId: string, serviceId: string, signal?: AbortSignal) =>
      unwrap(
        api.get<ApiResponse<ApplicationServiceComponent>>(
          `/applications/${segment(applicationId)}/services/${segment(serviceId)}`,
          { signal },
        ),
      ),
    services: (applicationId: string, signal?: AbortSignal) =>
      unwrap(
        api.get<ApiResponse<ApplicationServiceComponent[]>>(
          `/applications/${segment(applicationId)}/services`,
          { signal },
        ),
      ),
    createService: (applicationId: string, payload: DeliveryRecordInput) =>
      unwrap(
        api.post<ApiResponse<ApplicationServiceComponent>>(
          `/applications/${segment(applicationId)}/services`,
          payload,
        ),
      ),
    updateService: (applicationId: string, serviceId: string, payload: DeliveryRecordInput) =>
      discard(
        api.put(`/applications/${segment(applicationId)}/services/${segment(serviceId)}`, payload),
      ),
    deleteService: (applicationId: string, serviceId: string) =>
      discard(api.delete(`/applications/${segment(applicationId)}/services/${segment(serviceId)}`)),
  },
  environmentCatalog: {
    list: () => unwrap(api.get<ApiResponse<DeliveryEnvironment[]>>('/delivery/environments')),
  },
  environments: {
    list: () => unwrap(api.get<ApiResponse<ApplicationEnvironment[]>>('/application-environments')),
    detail: (id: string) =>
      unwrap(
        api.get<ApiResponse<DeliveryApplicationEnvironmentDetail>>(
          `/application-environments/${segment(id)}/detail`,
        ),
      ),
    targetRelations: (bindingId: string, targetId: string, signal?: AbortSignal) =>
      unwrap(
        api.get<ApiResponse<ResourceRelationsView>>(
          `/application-environments/${segment(bindingId)}/targets/${segment(targetId)}/relations`,
          { signal },
        ),
      ),
    targetSource: (bindingId: string, targetId: string, signal?: AbortSignal) =>
      unwrap(
        api.get<ApiResponse<{ content: string }>>(
          `/application-environments/${segment(bindingId)}/targets/${segment(targetId)}/source`,
          { signal },
        ),
      ),
    targetCandidates: (params: DeliveryTargetCandidateParams) =>
      api.getEnvelope<DeliveryTargetCandidatePage>(
        withQuery('/application-environments/target-candidates', {
          clusterId: params.clusterId.trim(),
          namespace: params.namespace.trim(),
          workloadKind: params.workloadKind,
          crdName: params.crdName?.trim(),
          search: params.search?.trim(),
          limit: params.limit,
        }),
      ),
    importKubernetesServices: (payload: KubernetesServiceImportInput) =>
      unwrap(
        api.post<ApiResponse<KubernetesServiceImportResult>>(
          payload.workloads.some((item) => item.serviceId)
            ? '/application-environments/imports/mapped'
            : '/application-environments/imports',
          payload,
        ),
      ),
    helmReleases: (clusterId: string, namespace: string) =>
      unwrap(
        api.get<ApiResponse<HelmReleaseCandidate[]>>(
          withQuery(`/clusters/${segment(clusterId)}/helm/releases`, {
            namespaces: namespace.trim(),
          }),
        ),
      ),
    importHelmReleases: (payload: HelmReleaseImportInput) =>
      unwrap(
        api.post<ApiResponse<HelmReleaseImportResult>>(
          payload.releases.some((item) => item.serviceId)
            ? '/application-environments/helm-release-imports/mapped'
            : '/application-environments/helm-release-imports',
          payload,
        ),
      ),
    create: (payload: DeliveryRecordInput) =>
      discard(api.post('/application-environments', payload)),
    update: (id: string, payload: DeliveryRecordInput) =>
      discard(
        api.put(
          `/application-environments/${segment(id)}${payload.targets === undefined ? '/configuration' : ''}`,
          payload,
        ),
      ),
    updateTargetOwnership: (
      bindingId: string,
      targetId: string,
      payload: {
        ownershipMode: 'observe_only' | 'managed'
        executorKind?: string
        configRef?: string
        rootCRGeneration?: number
        expectedUpdatedAt?: string
        expectedUid?: string
        expectedSpecDigest?: string
      },
    ) =>
      unwrap(
        api.put<ApiResponse<ApplicationEnvironment>>(
          `/application-environments/${segment(bindingId)}/targets/${segment(targetId)}/ownership`,
          payload,
        ),
      ),
    saveWorkflow: (applicationId: string, id: string, payload: ApplicationWorkflowInput) =>
      unwrap(
        api.put<ApiResponse<ApplicationEnvironment>>(
          `/applications/${segment(applicationId)}/application-environments/${segment(id)}/workflow`,
          payload,
        ),
      ),
    delete: (id: string) => discard(api.delete(`/application-environments/${segment(id)}`)),
  },
  deploymentTemplates: {
    detail: (id: string) =>
      unwrap(
        api.get<ApiResponse<ServiceDeploymentTemplate>>(`/deployment-templates/${segment(id)}`),
      ),
    versions: (id: string) =>
      unwrap(
        api.get<ApiResponse<ServiceDeploymentTemplate[]>>(
          `/deployment-templates/${segment(id)}/versions`,
        ),
      ),
    version: (id: string, version: number) =>
      unwrap(
        api.get<ApiResponse<ServiceDeploymentTemplate>>(
          `/deployment-templates/${segment(id)}/versions/${version}`,
        ),
      ),
    publish: (id: string, expectedRevision: number) =>
      unwrap(
        api.post<ApiResponse<ServiceDeploymentTemplate>>(
          `/deployment-templates/${segment(id)}/publish`,
          {
            expectedRevision,
          },
        ),
      ),
    list: () => unwrap(api.get<ApiResponse<ServiceDeploymentTemplate[]>>('/deployment-templates')),
    create: (payload: ServiceDeploymentTemplateInput) =>
      unwrap(api.post<ApiResponse<ServiceDeploymentTemplate>>('/deployment-templates', payload)),
    update: (id: string, payload: ServiceDeploymentTemplateInput) =>
      unwrap(
        api.put<ApiResponse<ServiceDeploymentTemplate>>(
          `/deployment-templates/${segment(id)}`,
          payload,
        ),
      ),
    delete: (id: string) => discard(api.delete(`/deployment-templates/${segment(id)}`)),
    preview: (applicationId: string, payload: DeploymentTemplatePreviewInput) =>
      unwrap(
        api.post<ApiResponse<DeploymentTemplatePreview>>(
          `/applications/${segment(applicationId)}/deployment-template-preview`,
          payload,
        ),
      ),
  },
  buildTemplates: {
    detail: (id: string) =>
      unwrap(api.get<ApiResponse<BuildTemplate>>(`/build-templates/${segment(id)}`)),
    versions: (id: string) =>
      unwrap(api.get<ApiResponse<BuildTemplate[]>>(`/build-templates/${segment(id)}/versions`)),
    version: (id: string, version: number) =>
      unwrap(
        api.get<ApiResponse<BuildTemplate>>(`/build-templates/${segment(id)}/versions/${version}`),
      ),
    publish: (id: string, expectedRevision: number) =>
      unwrap(
        api.post<ApiResponse<BuildTemplate>>(`/build-templates/${segment(id)}/publish`, {
          expectedRevision,
        }),
      ),
    list: () => unwrap(api.get<ApiResponse<BuildTemplate[]>>('/build-templates')),
    usage: (id: string) =>
      unwrap(api.get<ApiResponse<TemplateUsageSummary>>(`/build-templates/${segment(id)}/usage`)),
    create: (payload: BuildTemplateInput) =>
      unwrap(api.post<ApiResponse<BuildTemplate>>('/build-templates', payload)),
    update: (id: string, payload: BuildTemplateInput) =>
      unwrap(api.put<ApiResponse<BuildTemplate>>(`/build-templates/${segment(id)}`, payload)),
    delete: (id: string) => discard(api.delete(`/build-templates/${segment(id)}`)),
  },
  workflowTemplates: {
    detail: (id: string) =>
      unwrap(api.get<ApiResponse<WorkflowTemplate>>(`/workflow-templates/${segment(id)}`)),
    versions: (id: string) =>
      unwrap(
        api.get<ApiResponse<WorkflowTemplate[]>>(`/workflow-templates/${segment(id)}/versions`),
      ),
    version: (id: string, version: number) =>
      unwrap(
        api.get<ApiResponse<WorkflowTemplate>>(
          `/workflow-templates/${segment(id)}/versions/${version}`,
        ),
      ),
    publish: (id: string, expectedRevision: number) =>
      unwrap(
        api.post<ApiResponse<WorkflowTemplate>>(`/workflow-templates/${segment(id)}/publish`, {
          expectedRevision,
        }),
      ),
    list: () => unwrap(api.get<ApiResponse<WorkflowTemplate[]>>('/workflow-templates')),
    usage: (id: string) =>
      unwrap(
        api.get<ApiResponse<TemplateUsageSummary>>(`/workflow-templates/${segment(id)}/usage`),
      ),
    create: (payload: DeliveryRecordInput) =>
      unwrap(api.post<ApiResponse<WorkflowTemplate>>('/workflow-templates', payload)),
    update: (id: string, payload: DeliveryRecordInput) =>
      unwrap(api.put<ApiResponse<WorkflowTemplate>>(`/workflow-templates/${segment(id)}`, payload)),
    delete: (id: string) => discard(api.delete(`/workflow-templates/${segment(id)}`)),
  },
  blueprints: {
    list: () => unwrap(api.get<ApiResponse<DeliveryBlueprint[]>>('/delivery/blueprints')),
    usage: (id: string) =>
      unwrap(
        api.get<ApiResponse<TemplateUsageSummary>>(`/delivery/blueprints/${segment(id)}/usage`),
      ),
    create: (payload: DeliveryRecordInput) =>
      unwrap(api.post<ApiResponse<DeliveryBlueprint>>('/delivery/blueprints', payload)),
    update: (id: string, payload: DeliveryRecordInput) =>
      unwrap(
        api.put<ApiResponse<DeliveryBlueprint>>(`/delivery/blueprints/${segment(id)}`, payload),
      ),
    renderSpec: (id: string) =>
      unwrap(
        api.post<ApiResponse<RenderedDeliverySpec>>(
          `/delivery/blueprints/${segment(id)}/render-spec`,
          {},
        ),
      ),
  },
  builds: {
    trigger: (payload: BuildTriggerRequest) =>
      unwrap(api.post<ApiResponse<BuildRecord>>('/builds/trigger', payload)),
    list: (params: DeliveryListParams = {}, signal?: AbortSignal) =>
      unwrap(
        api.get<ApiResponse<BuildRecord[]>>(
          applicationListPath('/builds', params),
          signal ? { signal } : undefined,
        ),
      ),
  },
  workflows: {
    list: (params: DeliveryListParams = {}, signal?: AbortSignal) =>
      unwrap(
        api.get<ApiResponse<WorkflowRun[]>>(
          applicationListPath('/workflows', params),
          signal ? { signal } : undefined,
        ),
      ),
    approve: ({ id, comment }: WorkflowDecisionInput) =>
      discard(api.post(`/workflows/${segment(id)}/approve`, { comment })),
    reject: ({ id, comment }: WorkflowDecisionInput) =>
      discard(api.post(`/workflows/${segment(id)}/reject`, { comment })),
  },
  releases: {
    list: (params: DeliveryListParams = {}, signal?: AbortSignal) =>
      unwrap(
        api.get<ApiResponse<ReleaseRecord[]>>(
          applicationListPath('/releases', params),
          signal ? { signal } : undefined,
        ),
      ),
  },
  registries: {
    list: async () => (await api.getEnvelope<RegistryConnectionListEnvelope>('/registries')).items,
    create: (payload: RegistryInput) => discard(api.post('/registries', payload)),
    update: (id: string, payload: RegistryInput) =>
      discard(api.put(`/registries/${segment(id)}`, payload)),
    delete: (id: string) => discard(api.delete(`/registries/${segment(id)}`)),
  },
  releaseBoard: {
    list: (params: ReleaseBoardListParams = {}, signal?: AbortSignal) =>
      unwrap(
        api.get<ApiResponse<ReleaseBoardEntry[]>>(
          withQuery('/delivery/release-board', params),
          signal ? { signal } : undefined,
        ),
      ),
  },
  executionHistory: {
    list: (params: DeliveryExecutionHistoryParams = {}, signal?: AbortSignal) =>
      unwrap(
        api.get<ApiResponse<DeliveryExecutionHistoryPage>>(
          withQuery('/delivery/execution-history', params),
          signal ? { signal } : undefined,
        ),
      ),
  },
  workflowCatalog: {
    list: (params: WorkflowCatalogParams = {}) =>
      unwrap(
        api.get<ApiResponse<WorkflowCatalogPage>>(withQuery('/delivery/workflow-catalog', params)),
      ),
  },
  releaseBundles: {
    list: (params: ReleaseBundleListParams = {}, signal?: AbortSignal) =>
      unwrap(
        api.get<ApiResponse<ReleaseBundle[]>>(
          withQuery('/delivery/release-bundles', params),
          signal ? { signal } : undefined,
        ),
      ),
    artifacts: (id: string) =>
      unwrap(
        api.get<ApiResponse<ExecutionArtifact[]>>(
          `/delivery/release-bundles/${segment(id)}/artifacts`,
        ),
      ),
    promote: (id: string, input: DeliveryReleaseBundlePromoteRequest) =>
      unwrap(
        api.post<ApiResponse<ReleaseBundle>>(
          `/delivery/release-bundles/${segment(id)}/promote`,
          input,
        ),
      ),
    attachSignature: (id: string, input: DeliveryReleaseBundleSignatureRequest) =>
      unwrap(
        api.post<ApiResponse<ReleaseBundle>>(
          `/delivery/release-bundles/${segment(id)}/signature`,
          input,
        ),
      ),
  },
  artifacts: {
    list: (params: DeliveryArtifactListParams = {}, signal?: AbortSignal) =>
      unwrap(
        api.get<ApiResponse<ExecutionArtifact[]>>(
          withQuery('/delivery/artifacts', params),
          signal ? { signal } : undefined,
        ),
      ),
    trace: (sha256: string, applicationId?: string, signal?: AbortSignal) =>
      unwrap(
        api.get<ApiResponse<DeliveryArtifactTraceResponse>>(
          withQuery('/delivery/artifact-traces', {
            sha256: sha256.trim(),
            applicationId: applicationId?.trim(),
          }),
          signal ? { signal } : undefined,
        ),
      ),
    downloadUrl: deliveryArtifactDownloadPath,
    download: (artifactId: string) => api.getBlob(deliveryArtifactDownloadApiPath(artifactId)),
  },
  signingKeys: {
    list: (applicationId?: string) =>
      unwrap(
        api.get<ApiResponse<DeliverySigningKey[]>>(
          withQuery('/delivery/signing-keys', { applicationId: applicationId?.trim() }),
        ),
      ),
    create: (input: DeliverySigningKeyInput) =>
      unwrap(api.post<ApiResponse<DeliverySigningKey>>('/delivery/signing-keys', input)),
    delete: (keyId: string) => discard(api.delete(`/delivery/signing-keys/${segment(keyId)}`)),
  },
  runnerIdentities: {
    list: () =>
      unwrap(api.get<ApiResponse<DeliveryRunnerIdentity[]>>('/delivery/runner-identities')),
    upsert: (agentId: string, input: DeliveryRunnerIdentityInput) =>
      unwrap(
        api.put<ApiResponse<DeliveryRunnerIdentity>>(
          `/delivery/runner-identities/${segment(agentId)}`,
          input,
        ),
      ),
    delete: (agentId: string) =>
      discard(api.delete(`/delivery/runner-identities/${segment(agentId)}`)),
  },
  channelPublications: {
    list: (params: DeliveryChannelPublicationListParams = {}, signal?: AbortSignal) =>
      unwrap(
        api.get<ApiResponse<DeliveryChannelPublication[]>>(
          withQuery('/delivery/channel-publications', params),
          signal ? { signal } : undefined,
        ),
      ),
    get: (id: string, signal?: AbortSignal) =>
      unwrap(
        api.get<ApiResponse<DeliveryChannelPublication>>(
          `/delivery/channel-publications/${segment(id)}`,
          signal ? { signal } : undefined,
        ),
      ),
    publish: (input: DeliveryChannelPublishRequest) =>
      unwrap(
        api.post<ApiResponse<DeliveryChannelPublication>>('/delivery/channel-publications', input),
      ),
    reprobe: (id: string) =>
      unwrap(
        api.post<ApiResponse<DeliveryChannelPublication>>(
          `/delivery/channel-publications/${segment(id)}/reprobe`,
          {},
        ),
      ),
    withdraw: (id: string, input: DeliveryChannelWithdrawRequest = {}) =>
      unwrap(
        api.post<ApiResponse<DeliveryChannelPublication>>(
          `/delivery/channel-publications/${segment(id)}/withdraw`,
          input,
        ),
      ),
  },
  vmDeployments: {
    list: (params: DeliveryVMDeploymentListParams = {}, signal?: AbortSignal) =>
      unwrap(
        api.get<ApiResponse<DeliveryVMDeployment[]>>(
          withQuery('/delivery/vm-deployments', params),
          signal ? { signal } : undefined,
        ),
      ),
    get: (id: string, signal?: AbortSignal) =>
      unwrap(
        api.get<ApiResponse<DeliveryVMDeployment>>(
          `/delivery/vm-deployments/${segment(id)}`,
          signal ? { signal } : undefined,
        ),
      ),
    create: (input: DeliveryVMDeployRequest) =>
      unwrap(api.post<ApiResponse<DeliveryVMDeployment>>('/delivery/vm-deployments', input)),
    reprobe: (id: string, input: DeliveryVMReprobeRequest = {}) =>
      unwrap(
        api.post<ApiResponse<DeliveryVMDeployment>>(
          `/delivery/vm-deployments/${segment(id)}/reprobe`,
          input,
        ),
      ),
    retryFailed: (id: string, input: DeliveryVMRetryFailedRequest = {}) =>
      unwrap(
        api.post<ApiResponse<DeliveryVMDeployment>>(
          `/delivery/vm-deployments/${segment(id)}/retry-failed`,
          input,
        ),
      ),
    rollback: (id: string, input: DeliveryVMRollbackRequest = {}) =>
      unwrap(
        api.post<ApiResponse<DeliveryVMDeployment>>(
          `/delivery/vm-deployments/${segment(id)}/rollback`,
          input,
        ),
      ),
    cancel: (id: string, input: DeliveryVMCancelRequest = {}) =>
      unwrap(
        api.post<ApiResponse<DeliveryVMDeployment>>(
          `/delivery/vm-deployments/${segment(id)}/cancel`,
          input,
        ),
      ),
  },
  executionTasks: {
    rollout: (id: string) =>
      unwrap(
        api.get<ApiResponse<ProgressiveRolloutStatus>>(
          `/delivery/execution-tasks/${segment(id)}/rollout`,
        ),
      ),
    controlRollout: (id: string, input: ProgressiveRolloutControlInput) =>
      unwrap(
        api.post<ApiResponse<ProgressiveRolloutStatus>>(
          `/delivery/execution-tasks/${segment(id)}/rollout`,
          input,
        ),
      ),
    get: (id: string) =>
      unwrap(api.get<ApiResponse<ExecutionTask>>(`/delivery/execution-tasks/${segment(id)}`)),
    list: (params: ExecutionTaskListParams = {}, signal?: AbortSignal) =>
      unwrap(
        api.get<ApiResponse<ExecutionTask[]>>(
          withQuery('/delivery/execution-tasks', params),
          signal ? { signal } : undefined,
        ),
      ),
    logs: (id: string) =>
      unwrap(
        api.get<ApiResponse<DeliveryExecutionLog[]>>(
          `/delivery/execution-tasks/${segment(id)}/logs`,
        ),
      ),
    artifacts: (id: string) =>
      unwrap(
        api.get<ApiResponse<ExecutionArtifact[]>>(
          `/delivery/execution-tasks/${segment(id)}/artifacts`,
        ),
      ),
    callback: (payload: ExecutionCallbackInput) =>
      discard(api.post('/delivery/execution-callbacks', payload)),
    cancel: ({ id, reason }: ExecutionTaskActionInput) =>
      discard(
        api.post(`/delivery/execution-tasks/${segment(id)}/control`, {
          action: 'cancel',
          ...(reason ? { reason } : {}),
        }),
      ),
    retry: ({ id, reason }: ExecutionTaskActionInput) =>
      discard(
        api.post(`/delivery/execution-tasks/${segment(id)}/control`, {
          action: 'retry',
          ...(reason ? { reason } : {}),
        }),
      ),
  },
  runtime: {
    detail: (kind: DeliveryRuntimeKind, id: string) =>
      unwrap(api.get<ApiResponse<DeliveryRuntimeDetail>>(deliveryRuntimeDetailPath(kind, id))),
  },
  workloads: {
    servicePods: async (
      applicationId: string,
      bindingId: string,
      serviceId: string,
      signal: AbortSignal,
    ) =>
      verifiedServicePods(
        await unwrap(
          api.get<ApiResponse<ApplicationServicePods>>(
            `/applications/${segment(applicationId)}/application-environments/${segment(bindingId)}/services/${segment(serviceId)}/pods`,
            { signal },
          ),
        ),
      ),
    composeRuntime: (
      applicationId: string,
      bindingId: string,
      serviceId: string,
      signal?: AbortSignal,
    ) =>
      unwrap(
        api.get<ApiResponse<DeliveryComposeRuntime>>(
          `/applications/${segment(applicationId)}/application-environments/${segment(bindingId)}/services/${segment(serviceId)}/compose-runtime`,
          signal ? { signal } : undefined,
        ),
      ),
    vmRuntime: (
      applicationId: string,
      bindingId: string,
      serviceId: string,
      signal?: AbortSignal,
    ) =>
      unwrap(
        api.get<ApiResponse<DeliveryVMRuntime>>(
          `/applications/${segment(applicationId)}/application-environments/${segment(bindingId)}/services/${segment(serviceId)}/vm-runtime`,
          signal ? { signal } : undefined,
        ),
      ),
    runtime: (ref: DeliveryWorkloadRef) =>
      unwrap(api.get<ApiResponse<ApplicationWorkloadRuntimeDetail>>(workloadRuntimePath(ref))),
    metrics: (ref: DeliveryWorkloadMetricsRef) =>
      unwrap(api.get<ApiResponse<ResourceMetrics>>(workloadMetricsPath(ref))),
    podMetricsPreview: (
      clusterId: string,
      namespace: string,
      podName: string,
      expectedUid: string,
      signal: AbortSignal,
    ) =>
      unwrap(
        api.get<ApiResponse<ResourceMetrics>>(
          withQuery(`/clusters/${segment(clusterId)}/workloads/pods/${segment(podName)}/metrics`, {
            namespace: namespace.trim(),
            rangeMinutes: 60,
            expectedUid,
          }),
          { signal },
        ),
      ),
    restart: (input: DeliveryWorkloadRestartInput) =>
      discard(
        api.post(`/clusters/${segment(input.clusterId)}/workloads/deployments/restart`, {
          namespace: input.namespace,
          name: input.workloadName,
        }),
      ),
  },
  deployments: {
    rollouts: (ref: DeliveryDeploymentRef) =>
      unwrap(api.get<ApiResponse<RolloutHistoryRecord[]>>(deploymentRolloutsPath(ref))),
    rollback: (input: DeliveryDeploymentRollbackInput) =>
      discard(
        api.post(`/clusters/${segment(input.clusterId)}/workloads/deployments/rollback`, {
          namespace: input.namespace,
          name: input.workloadName,
          revision: input.revision,
        }),
      ),
  },
  gateway: {
    readiness: (params: DeliveryGatewayReadinessParams) =>
      unwrap(api.get<ApiResponse<DeliveryGatewayManifest>>(gatewayReadinessPath(params))),
  },
  plans: {
    detail: (id: string) =>
      unwrap(api.get<ApiResponse<DeliveryPlan>>(`/delivery/plans/${segment(id)}`)),
    referenceImpact: (id: string, cursor: string) =>
      api.getEnvelope<DeliveryPlanServiceReferenceImpact>(
        withQuery(`/delivery/plans/${segment(id)}/service-reference-impact`, { cursor }),
      ),
    create: (payload: DeliveryPlanRequest) =>
      unwrap(api.post<ApiResponse<DeliveryPlan>>('/delivery/plans', payload)),
    confirm: (id: string) =>
      unwrap(
        api.post<ApiResponse<DeliveryPlanConfirmResult>>(
          `/delivery/plans/${segment(id)}/confirm`,
          {},
        ),
      ),
    approval: (id: string, payload: { action: 'approve' | 'reject'; comment?: string }) =>
      unwrap(
        api.post<ApiResponse<DeliveryPlan>>(`/delivery/plans/${segment(id)}/approval`, payload),
      ),
  },
  dependencies: {
    clusters: () => unwrap(api.get<ApiResponse<DeliveryClusterList>>('/clusters')),
  },
}

export type { RegistryRecord }
