import { queryOptions } from '@tanstack/react-query'
import { takeWorkbenchEntryRead } from '@/features/auth'
import { deliveryApi } from './api'
import { deliveryTestQueries } from './testing/api'
import {
  deliveryKeys,
  normalizeBatchListParams,
  normalizeDeliveryId,
  normalizeDeliveryListParams,
  normalizeDeploymentRef,
  normalizeGatewayReadinessParams,
  normalizeTargetCandidateParams,
  normalizeWorkloadMetricsRef,
  normalizeWorkloadRef,
  normalizeRepositoryListParams,
  normalizeGitReferenceParams,
  normalizeGitCommitParams,
  normalizeReleaseBoardListParams,
  normalizeReleaseBundleListParams,
  normalizeExecutionTaskListParams,
} from './keys'
import type {
  DeliveryArtifactListParams,
  DeliveryChannelPublicationListParams,
  DeliveryDocumentKind,
  DeliveryVMDeploymentListParams,
  WorkflowCatalogParams,
  DeliveryExecutionHistoryParams,
  DeliveryDeploymentRef,
  DeliveryGatewayReadinessParams,
  DeliveryListParams,
  ReleaseBoardListParams,
  ReleaseBundleListParams,
  ExecutionTaskListParams,
  DeliveryBatchListParams,
  DeliveryRuntimeKind,
  DeliveryTargetCandidateParams,
  DeliveryWorkloadMetricsRef,
  DeliveryWorkloadRef,
  RepositoryListParams,
  GitReferenceParams,
  GitCommitParams,
} from './types'

const DELIVERY_ARTIFACTS = [...deliveryKeys.all, 'artifacts'] as const
const DELIVERY_SIGNING_KEYS = [...deliveryKeys.all, 'signing-keys'] as const
const DELIVERY_RUNNER_IDENTITIES = [...deliveryKeys.all, 'runner-identities'] as const
const DELIVERY_CHANNEL_PUBLICATIONS = [...deliveryKeys.all, 'channel-publications'] as const
const DELIVERY_VM_DEPLOYMENTS = [...deliveryKeys.all, 'vm-deployments'] as const

function normalizeVMDeploymentListParams(
  params: DeliveryVMDeploymentListParams = {},
): DeliveryVMDeploymentListParams {
  const applicationId = params.applicationId?.trim()
  const applicationEnvironmentId = params.applicationEnvironmentId?.trim()
  const serviceId = params.serviceId?.trim()
  const limit =
    typeof params.limit === 'number' && Number.isFinite(params.limit) && params.limit > 0
      ? Math.floor(params.limit)
      : undefined
  const offset =
    typeof params.offset === 'number' && Number.isFinite(params.offset) && params.offset >= 0
      ? Math.floor(params.offset)
      : undefined
  return {
    ...(applicationId ? { applicationId } : {}),
    ...(applicationEnvironmentId ? { applicationEnvironmentId } : {}),
    ...(serviceId ? { serviceId } : {}),
    ...(params.status ? { status: params.status } : {}),
    ...(limit ? { limit } : {}),
    ...(offset !== undefined ? { offset } : {}),
  }
}

function normalizeChannelPublicationListParams(
  params: DeliveryChannelPublicationListParams = {},
): DeliveryChannelPublicationListParams {
  const applicationId = params.applicationId?.trim()
  const applicationEnvironmentId = params.applicationEnvironmentId?.trim()
  const serviceId = params.serviceId?.trim()
  const releaseBundleId = params.releaseBundleId?.trim()
  const channelKey = params.channelKey?.trim()
  const limit =
    typeof params.limit === 'number' && Number.isFinite(params.limit) && params.limit > 0
      ? Math.floor(params.limit)
      : undefined
  const offset =
    typeof params.offset === 'number' && Number.isFinite(params.offset) && params.offset >= 0
      ? Math.floor(params.offset)
      : undefined
  return {
    ...(applicationId ? { applicationId } : {}),
    ...(applicationEnvironmentId ? { applicationEnvironmentId } : {}),
    ...(serviceId ? { serviceId } : {}),
    ...(releaseBundleId ? { releaseBundleId } : {}),
    ...(params.channelKind ? { channelKind: params.channelKind } : {}),
    ...(channelKey ? { channelKey } : {}),
    ...(params.targetEffectiveStatus
      ? { targetEffectiveStatus: params.targetEffectiveStatus }
      : {}),
    ...(limit ? { limit } : {}),
    ...(offset !== undefined ? { offset } : {}),
  }
}

function normalizeArtifactListParams(params: DeliveryArtifactListParams = {}) {
  const applicationId = params.applicationId?.trim()
  const applicationEnvironmentId = params.applicationEnvironmentId?.trim()
  const releaseBundleId = params.releaseBundleId?.trim()
  const kind = params.kind?.trim()
  const digest = params.digest?.trim()
  const limit =
    typeof params.limit === 'number' && Number.isFinite(params.limit) && params.limit > 0
      ? Math.floor(params.limit)
      : undefined
  return {
    ...(applicationId ? { applicationId } : {}),
    ...(applicationEnvironmentId ? { applicationEnvironmentId } : {}),
    ...(releaseBundleId ? { releaseBundleId } : {}),
    ...(kind ? { kind } : {}),
    ...(digest ? { digest } : {}),
    ...(limit ? { limit } : {}),
  }
}

export const deliveryArtifactKeys = {
  all: DELIVERY_ARTIFACTS,
  list: (params: DeliveryArtifactListParams = {}) =>
    [...DELIVERY_ARTIFACTS, 'list', normalizeArtifactListParams(params)] as const,
  trace: (sha256: string, applicationId?: string) =>
    [
      ...DELIVERY_ARTIFACTS,
      'trace',
      sha256.trim(),
      normalizeDeliveryId(applicationId ?? ''),
    ] as const,
}

export const deliveryAuthorityKeys = {
  signingKeys: {
    all: DELIVERY_SIGNING_KEYS,
    list: (applicationId?: string) =>
      [...DELIVERY_SIGNING_KEYS, 'list', normalizeDeliveryId(applicationId ?? '')] as const,
  },
  runnerIdentities: {
    all: DELIVERY_RUNNER_IDENTITIES,
    list: () => [...DELIVERY_RUNNER_IDENTITIES, 'list'] as const,
  },
}

export const deliveryChannelPublicationKeys = {
  all: DELIVERY_CHANNEL_PUBLICATIONS,
  list: (params: DeliveryChannelPublicationListParams = {}) =>
    [...DELIVERY_CHANNEL_PUBLICATIONS, 'list', normalizeChannelPublicationListParams(params)] as const,
  detail: (id: string) => [...DELIVERY_CHANNEL_PUBLICATIONS, 'detail', normalizeDeliveryId(id)] as const,
}

export const deliveryVMDeploymentKeys = {
  all: DELIVERY_VM_DEPLOYMENTS,
  list: (params: DeliveryVMDeploymentListParams = {}) =>
    [...DELIVERY_VM_DEPLOYMENTS, 'list', normalizeVMDeploymentListParams(params)] as const,
  detail: (id: string) => [...DELIVERY_VM_DEPLOYMENTS, 'detail', normalizeDeliveryId(id)] as const,
}

export interface DeliveryQueryOptions {
  enabled?: boolean
  refetchInterval?: number | false
}

function hasValue(value: string) {
  return Boolean(value.trim())
}

function pollingOptions(options: DeliveryQueryOptions) {
  const refetchInterval = options.refetchInterval
  return {
    enabled: options.enabled ?? true,
    ...(refetchInterval !== undefined
      ? {
          refetchInterval: stopOnError(refetchInterval),
          refetchIntervalInBackground: false,
        }
      : {}),
  }
}

function stopOnError(refetchInterval: number | false) {
  return (query: { state: { status: string } }) =>
    query.state.status === 'error' ? false : refetchInterval
}

export const deliveryQueries = {
  documents: {
    source: (kind: DeliveryDocumentKind, id: string, version?: number) =>
      queryOptions({
        queryKey: deliveryKeys.documents.source(kind, id, version),
        queryFn: () => deliveryApi.documents.source(kind, id, version),
        enabled: Boolean(id),
      }),
  },
  triggers: {
    list: (kind: string, id: string, offset = 0, enabled = true) =>
      queryOptions({
        queryKey: deliveryKeys.triggers.list(kind, id, offset),
        queryFn: () => deliveryApi.triggers.list(kind, id, offset),
        enabled: enabled && hasValue(id),
        refetchInterval: stopOnError(10000),
        refetchIntervalInBackground: false,
      }),
    events: (id: string, offset = 0, enabled = true) =>
      queryOptions({
        queryKey: deliveryKeys.triggers.events(id, offset),
        queryFn: () => deliveryApi.triggers.events(id, offset),
        enabled: enabled && hasValue(id),
        refetchInterval: stopOnError(5000),
        refetchIntervalInBackground: false,
      }),
  },
  templateSources: {
    list: (offset = 0, enabled = true) =>
      queryOptions({
        queryKey: deliveryKeys.templateSources.list(offset),
        queryFn: () => deliveryApi.templateSources.list(offset),
        enabled,
      }),
    detail: (id: string, enabled = true) =>
      queryOptions({
        queryKey: deliveryKeys.templateSources.detail(id),
        queryFn: () => deliveryApi.templateSources.detail(id),
        enabled: enabled && Boolean(id),
      }),
    objects: (id: string, offset = 0) =>
      queryOptions({
        queryKey: deliveryKeys.templateSources.objects(id, offset),
        queryFn: () => deliveryApi.templateSources.objects(id, offset),
        enabled: Boolean(id),
      }),
    runs: (id: string, offset = 0) =>
      queryOptions({
        queryKey: deliveryKeys.templateSources.runs(id, offset),
        queryFn: () => deliveryApi.templateSources.runs(id, offset),
        enabled: Boolean(id),
      }),
    run: (id: string, runId: string) =>
      queryOptions({
        queryKey: deliveryKeys.templateSources.run(id, runId),
        queryFn: () => deliveryApi.templateSources.run(id, runId),
        enabled: Boolean(id && runId),
        refetchInterval: (query) =>
          query.state.status === 'error' || query.state.data?.status !== 'running' ? false : 3000,
        refetchIntervalInBackground: false,
      }),
  },
  executionHistory: (params: DeliveryExecutionHistoryParams = {}, enabled = true) =>
    queryOptions({
      queryKey: deliveryKeys.executionHistory(params),
      queryFn: ({ signal }) => deliveryApi.executionHistory.list(params, signal),
      enabled,
      refetchInterval: (query) => (query.state.status === 'error' ? false : 5000),
      refetchIntervalInBackground: false,
    }),
  workflowCatalog: (params: WorkflowCatalogParams = {}, enabled = true) =>
    queryOptions({
      queryKey: deliveryKeys.workflowCatalog(params),
      queryFn: () => deliveryApi.workflowCatalog.list(params),
      enabled,
    }),
  plans: {
    detail: (id: string, enabled = true) =>
      queryOptions({
        queryKey: deliveryKeys.plans.detail(id),
        queryFn: () => deliveryApi.plans.detail(id),
        enabled: enabled && hasValue(id),
        refetchInterval: (query) =>
          query.state.status === 'error' || query.state.data?.status === 'confirmed' ? false : 2000,
        refetchIntervalInBackground: false,
      }),
    referenceImpact: (id: string, cursor: string) =>
      queryOptions({
        queryKey: deliveryKeys.plans.referenceImpact(id, cursor),
        queryFn: () => deliveryApi.plans.referenceImpact(id, cursor),
        enabled: hasValue(id),
        staleTime: 0,
        gcTime: 0,
        retry: false,
        refetchOnMount: 'always',
      }),
  },
  deliveryWorkflows: {
    list: (enabled = true) =>
      queryOptions({
        queryKey: deliveryKeys.deliveryWorkflows.list(),
        queryFn: deliveryApi.deliveryWorkflows.list,
        enabled,
      }),
    detail: (id: string, enabled = true) =>
      queryOptions({
        queryKey: deliveryKeys.deliveryWorkflows.detail(id),
        queryFn: () => deliveryApi.deliveryWorkflows.detail(id),
        enabled: enabled && hasValue(id),
      }),
  },
  batches: {
    list: (params: DeliveryBatchListParams = {}, options: DeliveryQueryOptions = {}) => {
      const normalized = normalizeBatchListParams(params)
      return queryOptions({
        queryKey: deliveryKeys.batches.list(normalized),
        queryFn: () => deliveryApi.batches.list(normalized),
        ...pollingOptions(options),
      })
    },
    detail: (id: string, enabled = true) =>
      queryOptions({
        queryKey: deliveryKeys.batches.detail(id),
        queryFn: () => deliveryApi.batches.detail(id),
        enabled: enabled && hasValue(id),
        refetchInterval: (query) =>
          query.state.status === 'error' ||
          ['completed', 'partially_completed', 'failed', 'canceled'].includes(
            query.state.data?.status ?? '',
          )
            ? false
            : 2000,
        refetchIntervalInBackground: false,
      }),
  },
  repositories: {
    list: (params: RepositoryListParams = {}, enabled = true) => {
      const normalized = normalizeRepositoryListParams(params)
      return queryOptions({
        queryKey: deliveryKeys.repositories.list(normalized),
        queryFn: () => deliveryApi.repositories.list(normalized),
        enabled,
      })
    },
    gitProjects: (params: RepositoryListParams = {}, enabled = true) => {
      const normalized = normalizeRepositoryListParams(params)
      return queryOptions({
        queryKey: deliveryKeys.repositories.gitProjects(normalized),
        queryFn: () => deliveryApi.gitlab.projects(normalized),
        enabled,
      })
    },
    gitBranches: (params: GitReferenceParams, enabled = true) => {
      const normalized = normalizeGitReferenceParams(params)
      return queryOptions({
        queryKey: deliveryKeys.repositories.gitBranches(normalized),
        queryFn: () => deliveryApi.gitlab.branches(normalized),
        enabled: enabled && hasValue(normalized.projectId),
      })
    },
    gitTags: (params: GitReferenceParams, enabled = true) => {
      const normalized = normalizeGitReferenceParams(params)
      return queryOptions({
        queryKey: deliveryKeys.repositories.gitTags(normalized),
        queryFn: () => deliveryApi.gitlab.tags(normalized),
        enabled: enabled && hasValue(normalized.projectId),
      })
    },
    gitCommits: (params: GitCommitParams, enabled = true) => {
      const normalized = normalizeGitCommitParams(params)
      return queryOptions({
        queryKey: deliveryKeys.repositories.gitCommits(normalized),
        queryFn: () => deliveryApi.gitlab.commits(normalized),
        enabled: enabled && hasValue(normalized.projectId),
      })
    },
  },
  applications: {
    buildpacksCapability: (id: string) => {
      const applicationId = normalizeDeliveryId(id)
      return queryOptions({
        queryKey: deliveryKeys.applications.buildpacksCapability(applicationId),
        queryFn: () => deliveryApi.applications.buildpacksCapability(applicationId),
        enabled: hasValue(applicationId),
      })
    },
    list: (enabled = true) =>
      queryOptions({
        queryKey: deliveryKeys.applications.list(),
        queryFn: ({ signal }) => deliveryApi.applications.list(signal),
        enabled,
      }),
    detail: (id: string, enabled = true, refetchInterval: number | false = false) => {
      const applicationId = normalizeDeliveryId(id)
      return queryOptions({
        queryKey: deliveryKeys.applications.detail(applicationId),
        queryFn: () => deliveryApi.applications.detail(applicationId),
        refetchInterval: stopOnError(refetchInterval),
        refetchIntervalInBackground: false,
        enabled: enabled && hasValue(applicationId),
      })
    },
    record: (id: string) => {
      const applicationId = normalizeDeliveryId(id)
      return queryOptions({
        queryKey: deliveryKeys.applications.record(applicationId),
        queryFn: ({ signal }) =>
          takeWorkbenchEntryRead(applicationId, 'application', signal) ??
          deliveryApi.applications.get(applicationId, signal),
        enabled: hasValue(applicationId),
      })
    },
    environmentNavigation: (id: string, enabled = true) => {
      const applicationId = normalizeDeliveryId(id)
      return queryOptions({
        queryKey: deliveryKeys.applications.environmentNavigation(applicationId),
        queryFn: ({ signal }) =>
          takeWorkbenchEntryRead(applicationId, 'environments', signal) ??
          deliveryApi.applications.environmentNavigation(applicationId, signal),
        enabled: enabled && hasValue(applicationId),
      })
    },
    environmentRuntimeSummary: (id: string, bindingId: string, enabled = true) => {
      const applicationId = normalizeDeliveryId(id)
      const environmentId = normalizeDeliveryId(bindingId)
      return queryOptions({
        queryKey: deliveryKeys.applications.environmentRuntimeSummary(applicationId, environmentId),
        queryFn: ({ signal }) =>
          deliveryApi.applications.environmentRuntimeSummary(applicationId, environmentId, signal),
        enabled: enabled && hasValue(applicationId) && hasValue(environmentId),
        retry: false,
        retryOnMount: false,
      })
    },
    runtime: (id: string, enabled = true, refetchInterval: number | false = false) => {
      const applicationId = normalizeDeliveryId(id)
      return queryOptions({
        queryKey: deliveryKeys.applications.runtime(applicationId),
        queryFn: () => deliveryApi.applications.runtime(applicationId),
        refetchInterval: stopOnError(refetchInterval),
        refetchIntervalInBackground: false,
        enabled: enabled && hasValue(applicationId),
      })
    },
    serviceDirectory: (id: string, enabled = true) => {
      const applicationId = normalizeDeliveryId(id)
      return queryOptions({
        queryKey: deliveryKeys.applications.serviceDirectory(applicationId),
        queryFn: ({ signal }) =>
          takeWorkbenchEntryRead(applicationId, 'services', signal) ??
          deliveryApi.applications.serviceDirectory(applicationId, signal),
        enabled: enabled && hasValue(applicationId),
        retryOnMount: false,
      })
    },
    service: (id: string, serviceId: string, enabled = true) => {
      const applicationId = normalizeDeliveryId(id)
      const selectedId = normalizeDeliveryId(serviceId)
      return queryOptions({
        queryKey: deliveryKeys.applications.service(applicationId, selectedId),
        queryFn: ({ signal }) =>
          deliveryApi.applications.service(applicationId, selectedId, signal),
        enabled: enabled && hasValue(applicationId) && hasValue(selectedId),
      })
    },
    services: (id: string, enabled = true) => {
      const applicationId = normalizeDeliveryId(id)
      return queryOptions({
        queryKey: deliveryKeys.applications.services(applicationId),
        queryFn: ({ signal }) => deliveryApi.applications.services(applicationId, signal),
        enabled: enabled && hasValue(applicationId),
      })
    },
  },
  environmentCatalog: {
    list: (enabled = true) =>
      queryOptions({
        queryKey: deliveryKeys.environmentCatalog.list(),
        queryFn: deliveryApi.environmentCatalog.list,
        enabled,
      }),
  },
  environments: {
    list: (enabled = true) =>
      queryOptions({
        queryKey: deliveryKeys.environments.list(),
        queryFn: deliveryApi.environments.list,
        enabled,
      }),
    detail: (id: string, enabled = true) => {
      const environmentId = normalizeDeliveryId(id)
      return queryOptions({
        queryKey: deliveryKeys.environments.detail(environmentId),
        queryFn: () => deliveryApi.environments.detail(environmentId),
        enabled: enabled && hasValue(environmentId),
      })
    },
    targetRelations: (bindingId: string, targetId: string, uid: string, enabled: boolean) =>
      queryOptions({
        queryKey: deliveryKeys.environments.targetRelations(bindingId, targetId, uid),
        queryFn: ({ signal }) =>
          deliveryApi.environments.targetRelations(bindingId, targetId, signal),
        enabled: enabled && Boolean(bindingId && targetId && uid),
        gcTime: 0,
        staleTime: 0,
        retry: false,
        refetchOnWindowFocus: false,
      }),
    targetSource: (bindingId: string, targetId: string, uid: string, enabled: boolean) =>
      queryOptions({
        queryKey: deliveryKeys.environments.targetSource(bindingId, targetId, uid),
        queryFn: ({ signal }) => deliveryApi.environments.targetSource(bindingId, targetId, signal),
        enabled: enabled && Boolean(bindingId && targetId && uid),
        gcTime: 0,
        staleTime: 0,
        retry: false,
        refetchOnWindowFocus: false,
      }),
    targetCandidates: (params: DeliveryTargetCandidateParams, enabled = true) => {
      const normalized = normalizeTargetCandidateParams(params)
      return queryOptions({
        queryKey: deliveryKeys.environments.targetCandidates(normalized),
        queryFn: () => deliveryApi.environments.targetCandidates(normalized),
        enabled: enabled && hasValue(normalized.clusterId) && hasValue(normalized.namespace),
      })
    },
    helmReleases: (clusterId: string, namespace: string, enabled = true) => {
      const normalizedClusterId = clusterId.trim()
      const normalizedNamespace = namespace.trim()
      return queryOptions({
        queryKey: deliveryKeys.environments.helmReleases(normalizedClusterId, normalizedNamespace),
        queryFn: () =>
          deliveryApi.environments.helmReleases(normalizedClusterId, normalizedNamespace),
        enabled: enabled && hasValue(normalizedClusterId) && hasValue(normalizedNamespace),
      })
    },
  },
  deploymentTemplates: {
    versions: (id: string, enabled = true) =>
      queryOptions({
        queryKey: deliveryKeys.deploymentTemplates.versions(id),
        queryFn: () => deliveryApi.deploymentTemplates.versions(id),
        enabled: enabled && hasValue(id),
      }),
    version: (id: string, version: number, enabled = true) =>
      queryOptions({
        queryKey: deliveryKeys.deploymentTemplates.version(id, version),
        queryFn: () => deliveryApi.deploymentTemplates.version(id, version),
        enabled: enabled && hasValue(id) && version > 0,
      }),
    list: (enabled = true) =>
      queryOptions({
        queryKey: deliveryKeys.deploymentTemplates.list(),
        queryFn: deliveryApi.deploymentTemplates.list,
        enabled,
      }),
    detail: (id: string, enabled = true) =>
      queryOptions({
        queryKey: deliveryKeys.deploymentTemplates.detail(id),
        queryFn: () => deliveryApi.deploymentTemplates.detail(id),
        enabled: enabled && hasValue(id),
      }),
  },
  buildTemplates: {
    versions: (id: string, enabled = true) =>
      queryOptions({
        queryKey: deliveryKeys.buildTemplates.versions(id),
        queryFn: () => deliveryApi.buildTemplates.versions(id),
        enabled: enabled && hasValue(id),
      }),
    version: (id: string, version: number, enabled = true) =>
      queryOptions({
        queryKey: deliveryKeys.buildTemplates.version(id, version),
        queryFn: () => deliveryApi.buildTemplates.version(id, version),
        enabled: enabled && hasValue(id) && version > 0,
      }),
    list: (enabled = true) =>
      queryOptions({
        queryKey: deliveryKeys.buildTemplates.list(),
        queryFn: deliveryApi.buildTemplates.list,
        enabled,
      }),
    usage: (id: string, enabled = true) => {
      const templateId = normalizeDeliveryId(id)
      return queryOptions({
        queryKey: deliveryKeys.buildTemplates.usage(templateId),
        queryFn: () => deliveryApi.buildTemplates.usage(templateId),
        enabled: enabled && hasValue(templateId),
      })
    },
  },
  workflowTemplates: {
    detail: (id: string, enabled = true) =>
      queryOptions({
        queryKey: deliveryKeys.workflowTemplates.detail(id),
        queryFn: () => deliveryApi.workflowTemplates.detail(id),
        enabled: enabled && hasValue(id),
      }),
    versions: (id: string, enabled = true) =>
      queryOptions({
        queryKey: deliveryKeys.workflowTemplates.versions(id),
        queryFn: () => deliveryApi.workflowTemplates.versions(id),
        enabled: enabled && hasValue(id),
      }),
    version: (id: string, version: number, enabled = true) =>
      queryOptions({
        queryKey: deliveryKeys.workflowTemplates.version(id, version),
        queryFn: () => deliveryApi.workflowTemplates.version(id, version),
        enabled: enabled && hasValue(id) && version > 0,
      }),
    list: (enabled = true) =>
      queryOptions({
        queryKey: deliveryKeys.workflowTemplates.list(),
        queryFn: deliveryApi.workflowTemplates.list,
        enabled,
      }),
    usage: (id: string, enabled = true) => {
      const templateId = normalizeDeliveryId(id)
      return queryOptions({
        queryKey: deliveryKeys.workflowTemplates.usage(templateId),
        queryFn: () => deliveryApi.workflowTemplates.usage(templateId),
        enabled: enabled && hasValue(templateId),
      })
    },
  },
  blueprints: {
    list: (enabled = true) =>
      queryOptions({
        queryKey: deliveryKeys.blueprints.list(),
        queryFn: deliveryApi.blueprints.list,
        enabled,
      }),
    usage: (id: string, enabled = true) => {
      const blueprintId = normalizeDeliveryId(id)
      return queryOptions({
        queryKey: deliveryKeys.blueprints.usage(blueprintId),
        queryFn: () => deliveryApi.blueprints.usage(blueprintId),
        enabled: enabled && hasValue(blueprintId),
      })
    },
  },
  builds: {
    list: (params: DeliveryListParams = {}, enabled = true) => {
      const normalized = normalizeDeliveryListParams(params)
      return queryOptions({
        queryKey: deliveryKeys.builds.list(normalized),
        queryFn: ({ signal }) => deliveryApi.builds.list(normalized, signal),
        enabled,
      })
    },
  },
  workflows: {
    list: (params: DeliveryListParams = {}, options: DeliveryQueryOptions = {}) => {
      const normalized = normalizeDeliveryListParams(params)
      return queryOptions({
        queryKey: deliveryKeys.workflows.list(normalized),
        queryFn: ({ signal }) => deliveryApi.workflows.list(normalized, signal),
        ...pollingOptions(options),
      })
    },
  },
  releases: {
    list: (params: DeliveryListParams = {}, options: DeliveryQueryOptions = {}) => {
      const normalized = normalizeDeliveryListParams(params)
      return queryOptions({
        queryKey: deliveryKeys.releases.list(normalized),
        queryFn: ({ signal }) => deliveryApi.releases.list(normalized, signal),
        ...pollingOptions(options),
      })
    },
  },
  registries: {
    list: (enabled = true) =>
      queryOptions({
        queryKey: deliveryKeys.registries.list(),
        queryFn: deliveryApi.registries.list,
        enabled,
      }),
  },
  releaseBoard: {
    list: (options: DeliveryQueryOptions & ReleaseBoardListParams = {}) => {
      const { enabled, refetchInterval, ...params } = options
      const normalized = normalizeReleaseBoardListParams(params)
      return queryOptions({
        queryKey: deliveryKeys.releaseBoard.list(normalized),
        queryFn: ({ signal }) => deliveryApi.releaseBoard.list(normalized, signal),
        ...pollingOptions({ enabled, refetchInterval }),
      })
    },
  },
  releaseBundles: {
    list: (options: DeliveryQueryOptions & ReleaseBundleListParams = {}) => {
      const { enabled, refetchInterval, ...params } = options
      const normalized = normalizeReleaseBundleListParams(params)
      return queryOptions({
        queryKey: deliveryKeys.releaseBundles.list(normalized),
        queryFn: ({ signal }) => deliveryApi.releaseBundles.list(normalized, signal),
        ...pollingOptions({ enabled, refetchInterval }),
      })
    },
    artifacts: (id: string, enabled = true) => {
      const bundleId = normalizeDeliveryId(id)
      return queryOptions({
        queryKey: deliveryKeys.releaseBundles.artifacts(bundleId),
        queryFn: () => deliveryApi.releaseBundles.artifacts(bundleId),
        enabled: enabled && hasValue(bundleId),
      })
    },
  },
  artifacts: {
    list: (params: DeliveryArtifactListParams = {}, enabled = true) => {
      const normalized = normalizeArtifactListParams(params)
      return queryOptions({
        queryKey: deliveryArtifactKeys.list(normalized),
        queryFn: ({ signal }) => deliveryApi.artifacts.list(normalized, signal),
        enabled,
      })
    },
    trace: (sha256: string, applicationId?: string, enabled = true) =>
      queryOptions({
        queryKey: deliveryArtifactKeys.trace(sha256, applicationId),
        queryFn: ({ signal }) => deliveryApi.artifacts.trace(sha256, applicationId, signal),
        enabled: enabled && hasValue(sha256),
      }),
  },
  signingKeys: {
    list: (applicationId?: string, enabled = true) =>
      queryOptions({
        queryKey: deliveryAuthorityKeys.signingKeys.list(applicationId),
        queryFn: () => deliveryApi.signingKeys.list(applicationId),
        enabled,
      }),
  },
  runnerIdentities: {
    list: (enabled = true) =>
      queryOptions({
        queryKey: deliveryAuthorityKeys.runnerIdentities.list(),
        queryFn: deliveryApi.runnerIdentities.list,
        enabled,
      }),
  },
  channelPublications: {
    list: (params: DeliveryChannelPublicationListParams = {}, enabled = true) => {
      const normalized = normalizeChannelPublicationListParams(params)
      return queryOptions({
        queryKey: deliveryChannelPublicationKeys.list(normalized),
        queryFn: ({ signal }) => deliveryApi.channelPublications.list(normalized, signal),
        enabled,
      })
    },
    detail: (id: string, enabled = true) => {
      const publicationId = normalizeDeliveryId(id)
      return queryOptions({
        queryKey: deliveryChannelPublicationKeys.detail(publicationId),
        queryFn: ({ signal }) => deliveryApi.channelPublications.get(publicationId, signal),
        enabled: enabled && hasValue(publicationId),
      })
    },
  },
  vmDeployments: {
    list: (params: DeliveryVMDeploymentListParams = {}, enabled = true) => {
      const normalized = normalizeVMDeploymentListParams(params)
      return queryOptions({
        queryKey: deliveryVMDeploymentKeys.list(normalized),
        queryFn: ({ signal }) => deliveryApi.vmDeployments.list(normalized, signal),
        enabled,
      })
    },
    detail: (id: string, enabled = true) => {
      const deploymentId = normalizeDeliveryId(id)
      return queryOptions({
        queryKey: deliveryVMDeploymentKeys.detail(deploymentId),
        queryFn: ({ signal }) => deliveryApi.vmDeployments.get(deploymentId, signal),
        enabled: enabled && hasValue(deploymentId),
      })
    },
  },
  testing: {
    governanceMatrix: deliveryTestQueries.governance,
  },
  executionTasks: {
    rollout: (id: string, enabled: boolean) =>
      queryOptions({
        queryKey: deliveryKeys.executionTasks.rollout(id),
        queryFn: () => deliveryApi.executionTasks.rollout(id),
        enabled: enabled && hasValue(id),
        refetchInterval: (query) => (enabled && query.state.status !== 'error' ? 3000 : false),
        refetchIntervalInBackground: false,
        retry: false,
      }),
    detail: (id: string, enabled = true) =>
      queryOptions({
        queryKey: deliveryKeys.executionTasks.detail(id),
        queryFn: () => deliveryApi.executionTasks.get(id),
        enabled: enabled && hasValue(id),
        refetchInterval: (query) =>
          query.state.status === 'error' ||
          ['completed', 'failed', 'canceled', 'cancelled'].includes(query.state.data?.status ?? '')
            ? false
            : 3000,
        refetchIntervalInBackground: false,
      }),
    list: (options: DeliveryQueryOptions & ExecutionTaskListParams = {}) => {
      const { enabled, refetchInterval, ...params } = options
      const normalized = normalizeExecutionTaskListParams(params)
      return queryOptions({
        queryKey: deliveryKeys.executionTasks.list(normalized),
        queryFn: ({ signal }) => deliveryApi.executionTasks.list(normalized, signal),
        ...pollingOptions({ enabled, refetchInterval }),
      })
    },
    logs: (id: string, options: DeliveryQueryOptions = {}) => {
      const taskId = normalizeDeliveryId(id)
      return queryOptions({
        queryKey: deliveryKeys.executionTasks.logs(taskId),
        queryFn: () => deliveryApi.executionTasks.logs(taskId),
        ...pollingOptions({
          ...options,
          enabled: (options.enabled ?? true) && hasValue(taskId),
        }),
      })
    },
    artifacts: (id: string, enabled = true) => {
      const taskId = normalizeDeliveryId(id)
      return queryOptions({
        queryKey: deliveryKeys.executionTasks.artifacts(taskId),
        queryFn: () => deliveryApi.executionTasks.artifacts(taskId),
        enabled: enabled && hasValue(taskId),
      })
    },
  },
  runtime: {
    detail: (kind: DeliveryRuntimeKind, id: string, enabled = true) => {
      const recordId = normalizeDeliveryId(id)
      return queryOptions({
        queryKey: deliveryKeys.runtime.detail(kind, recordId),
        queryFn: () => deliveryApi.runtime.detail(kind, recordId),
        enabled: enabled && hasValue(recordId),
        refetchInterval: (query) =>
          query.state.status !== 'error' &&
          kind === 'execution_task' &&
          ['queued', 'dispatching', 'running'].includes(query.state.data?.object?.status ?? '')
            ? 3000
            : false,
        refetchIntervalInBackground: false,
      })
    },
  },
  workloads: {
    servicePods: (app: string, binding: string, service: string, enabled: boolean) => {
      const applicationId = normalizeDeliveryId(app)
      const bindingId = normalizeDeliveryId(binding)
      const serviceId = normalizeDeliveryId(service)
      return queryOptions({
        queryKey: deliveryKeys.workloads.servicePods(applicationId, bindingId, serviceId),
        queryFn: ({ signal }) =>
          deliveryApi.workloads.servicePods(applicationId, bindingId, serviceId, signal),
        enabled: enabled && hasValue(applicationId) && hasValue(bindingId) && hasValue(serviceId),
        retry: false,
        retryOnMount: false,
        refetchInterval: ({ state }) =>
          state.status === 'success' &&
          (state.data?.status === 'available' || state.data?.status === 'partial')
            ? 15_000
            : false,
        refetchIntervalInBackground: false,
      })
    },
    composeRuntime: (app: string, binding: string, service: string, enabled = true) => {
      const applicationId = normalizeDeliveryId(app)
      const bindingId = normalizeDeliveryId(binding)
      const serviceId = normalizeDeliveryId(service)
      return queryOptions({
        queryKey: deliveryKeys.workloads.composeRuntime(applicationId, bindingId, serviceId),
        queryFn: ({ signal }) =>
          deliveryApi.workloads.composeRuntime(applicationId, bindingId, serviceId, signal),
        enabled: enabled && hasValue(applicationId) && hasValue(bindingId) && hasValue(serviceId),
        retry: false,
        retryOnMount: false,
      })
    },
    vmRuntime: (app: string, binding: string, service: string, enabled = true) => {
      const applicationId = normalizeDeliveryId(app)
      const bindingId = normalizeDeliveryId(binding)
      const serviceId = normalizeDeliveryId(service)
      return queryOptions({
        queryKey: deliveryKeys.workloads.vmRuntime(applicationId, bindingId, serviceId),
        queryFn: ({ signal }) =>
          deliveryApi.workloads.vmRuntime(applicationId, bindingId, serviceId, signal),
        enabled: enabled && hasValue(applicationId) && hasValue(bindingId) && hasValue(serviceId),
        retry: false,
        retryOnMount: false,
      })
    },
    runtime: (
      ref: DeliveryWorkloadRef,
      enabled = true,
      refetchInterval: number | false = false,
    ) => {
      const normalized = normalizeWorkloadRef(ref)
      return queryOptions({
        queryKey: deliveryKeys.workloads.runtime(normalized),
        queryFn: () => deliveryApi.workloads.runtime(normalized),
        refetchInterval: stopOnError(refetchInterval),
        refetchIntervalInBackground: false,
        enabled:
          enabled &&
          hasValue(normalized.applicationId) &&
          hasValue(normalized.applicationEnvironmentId) &&
          hasValue(normalized.workloadName),
      })
    },
    metrics: (ref: DeliveryWorkloadMetricsRef, enabled = true) => {
      const normalized = normalizeWorkloadMetricsRef(ref)
      return queryOptions({
        queryKey: deliveryKeys.workloads.metrics(normalized),
        queryFn: () => deliveryApi.workloads.metrics(normalized),
        enabled:
          enabled &&
          hasValue(normalized.clusterId) &&
          hasValue(normalized.namespace) &&
          hasValue(normalized.workloadName),
      })
    },
  },
  deployments: {
    rollouts: (ref: DeliveryDeploymentRef, enabled = true) => {
      const normalized = normalizeDeploymentRef(ref)
      return queryOptions({
        queryKey: deliveryKeys.deployments.rollouts(normalized),
        queryFn: () => deliveryApi.deployments.rollouts(normalized),
        enabled:
          enabled &&
          hasValue(normalized.clusterId) &&
          hasValue(normalized.namespace) &&
          hasValue(normalized.workloadName),
      })
    },
  },
  gateway: {
    readiness: (params: DeliveryGatewayReadinessParams, enabled = true) => {
      const normalized = normalizeGatewayReadinessParams(params)
      return queryOptions({
        queryKey: deliveryKeys.gateway.readiness(normalized),
        queryFn: () => deliveryApi.gateway.readiness(normalized),
        enabled,
        retry: false,
        staleTime: 30_000,
      })
    },
  },
  dependencies: {
    clusters: (enabled = true) =>
      queryOptions({
        queryKey: deliveryKeys.dependencies.clusters(),
        queryFn: deliveryApi.dependencies.clusters,
        enabled,
      }),
  },
}

export const runtimeDetailQueries = {
  detail: (kind: DeliveryRuntimeKind, id: string, enabled = true) =>
    deliveryQueries.runtime.detail(kind, id, enabled),
}
