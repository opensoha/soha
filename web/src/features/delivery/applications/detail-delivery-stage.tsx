import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  App,
  Button,
  Card,
  Form,
  Input,
  InputNumber,
  Modal,
  Radio,
  Select,
  Space,
  Tooltip,
  Typography,
  type FormInstance,
} from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { SplitInspector } from '@/components/split-card-drawer'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { ContextFeedback } from '@/components/context-feedback'
import { ManagementState } from '@/components/management-list'
import { visuallyHiddenModalTitleStyle, operationModalStyles, viewportModalStyle } from '@/components/modal-styles'
import { OverviewSectionBar } from '@/components/overview-visuals'
import { MutationFeedback, ReadFeedback } from '@/components/request-feedback'
import { queryAccessDenied, readableQueryData, writeOutcomeUnknown } from '@/utils/query-feedback'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { hasPermission } from '@/features/auth'
import { useClusterCapabilityForCluster } from '@/features/platform'
import { formatDateTime } from '@/utils/time'
import { DELIVERY_ACTIVE_STATUSES, workflowTemplateValidationNodeCount } from '../delivery-status'
import { DeliveryTable } from '../delivery-table'
import { summarizeBuildSource } from '../application-center-model'
import { deliveryMutations } from '../mutations'
import { deliveryApi } from '../api'
import { deliveryQueries } from '../queries'
import { deliveryKeys } from '../keys'
import { buildSourceRepositoryBindings as buildRepositoryBindings } from '../service-setup'
import type {
  ApplicationDeliveryActionKind,
  BuildRepositoryBinding,
  BuildRepositoryRefInput,
  BuildSource,
  DeliveryApplicationBindingSummary,
  DeliveryRepository,
  DeliveryPlan,
  DeliveryPlanRequest,
  ReleaseTarget,
} from '../types'
import { environmentReferenceQuery } from './service-reference-api'
import { computeServiceSlots } from './service-slot-projection'
import { WorkflowProgress } from './delivery-progress'
import { renderWorkflowTemplateAnalysisTags } from './detail-workflow-presentation'
import { DELIVERY_ACTION_LABELS } from './detail-workflow-presentation'
import { DeliveryPlanDialog } from './detail-action-modals'
import type { ApplicationWorkspaceDetailProps } from './workspace-shell'

const ServiceDeliveryForm = lazy(() =>
  import('./service-delivery-form').then((module) => ({ default: module.ServiceDeliveryForm })),
)
const { Text } = Typography
type DeliveryActionFormValues = {
  manifestRevision?: number
  applicationEnvironmentId?: string
  targetId?: string
  buildSourceId?: string
  refType?: 'branch' | 'tag' | 'commit'
  refName?: string
  repositoryRefs?: BuildRepositoryRefInput[]
  imageTag?: string
  releaseName?: string
  containerName?: string
}

type WorkflowCreateFormValues = {
  name: string
  applicationEnvironmentId: string
  source: 'blank' | 'template'
  templateId?: string
}

const REF_TYPE_OPTIONS = [
  { value: 'branch', label: 'Branch' },
  { value: 'tag', label: 'Tag' },
  { value: 'commit', label: 'Commit' },
]

function buildRepositoryRefs(
  source: BuildSource | undefined,
  repositories: DeliveryRepository[],
): BuildRepositoryRefInput[] {
  return buildRepositoryBindings(source).map((binding) => {
    const repository = repositories.find((item) => item.id === binding.repositoryId)
    return {
      repositoryId: binding.repositoryId,
      refType: 'branch',
      refName: binding.defaultBranch || repository?.defaultBranch || 'main',
    }
  })
}

function applicationWorkflowDesignPath(
  applicationId: string,
  values: {
    applicationEnvironmentId: string
    name?: string
    source?: WorkflowCreateFormValues['source']
    templateId?: string
    templateVersion?: number
  },
) {
  const search = new URLSearchParams({ bindingId: values.applicationEnvironmentId })
  if (values.name) search.set('name', values.name)
  if (values.source) search.set('source', values.source)
  if (values.templateId) search.set('templateId', values.templateId)
  if (values.templateVersion) search.set('templateVersion', String(values.templateVersion))
  return `/applications/${encodeURIComponent(applicationId)}/workflows/design?${search}`
}

function renderWorkflowTemplateHealth(binding: DeliveryApplicationBindingSummary) {
  return renderWorkflowTemplateAnalysisTags(
    binding.workflowTemplate,
    binding.requiresApproval,
    Boolean(binding.workflowTemplateId),
  )
}

function deliveryTargetSummary(
  target?: {
    clusterId: string
    namespace: string
    workloadKind: string
    workloadName: string
    containerName?: string
    targetKind?: string
    executorKind?: string
    groupKey?: string
    waveKey?: string
    regionKey?: string
    configRef?: string
  },
  serviceName?: string,
) {
  if (!target) return '-'
  const parts = [target.clusterId, target.namespace, target.workloadName]
  return [serviceName, target.workloadKind, parts.join(' / '), target.containerName]
    .filter(Boolean)
    .join(' · ')
}

function RepositoryRefField({
  form,
  index,
  binding,
  repository,
}: {
  form: FormInstance<DeliveryActionFormValues>
  index: number
  binding: BuildRepositoryBinding
  repository?: DeliveryRepository
}) {
  const refType = Form.useWatch(['repositoryRefs', index, 'refType'], form) ?? 'branch'
  const gitProjectId = repository?.gitlabProjectId ?? ''
  const branchesQuery = useQuery(
    deliveryQueries.repositories.gitBranches(
      { projectId: gitProjectId },
      Boolean(gitProjectId && refType === 'branch'),
    ),
  )
  const tagsQuery = useQuery(
    deliveryQueries.repositories.gitTags(
      { projectId: gitProjectId },
      Boolean(gitProjectId && refType === 'tag'),
    ),
  )
  const commitsQuery = useQuery(
    deliveryQueries.repositories.gitCommits(
      { projectId: gitProjectId, page: 1, limit: 50 },
      Boolean(gitProjectId && refType === 'commit'),
    ),
  )
  const referenceOptions =
    refType === 'branch'
      ? (branchesQuery.data ?? []).map((item) => ({ value: item.name, label: item.name }))
      : refType === 'tag'
        ? (tagsQuery.data ?? []).map((item) => ({ value: item.name, label: item.name }))
        : (commitsQuery.data?.items ?? []).map((item) => ({
            value: item.id,
            label: `${item.shortId} ${item.title}`,
          }))
  const loading =
    refType === 'branch'
      ? branchesQuery.isFetching
      : refType === 'tag'
        ? tagsQuery.isFetching
        : commitsQuery.isFetching

  return (
    <div className="soha-application-delivery-repository-ref">
      <Form.Item name={['repositoryRefs', index, 'repositoryId']} hidden>
        <Input />
      </Form.Item>
      <div className="soha-application-delivery-repository-ref__identity">
        <Text strong>{repository?.name || binding.repositoryId}</Text>
        <Text type="secondary">
          {binding.checkoutPath || (index === 0 ? '.' : `repository-${index + 1}`)}
        </Text>
      </div>
      <Form.Item
        name={['repositoryRefs', index, 'refType']}
        label="版本类型"
        rules={[{ required: true, message: '请选择版本类型' }]}
      >
        <Select
          options={REF_TYPE_OPTIONS.filter(
            (item) => item.value !== 'commit' || binding.allowCommitSelection,
          )}
        />
      </Form.Item>
      <Form.Item
        name={['repositoryRefs', index, 'refName']}
        label="分支 / Tag / Commit"
        rules={[{ required: true, message: '请选择或输入版本' }]}
      >
        {gitProjectId ? (
          <Select
            allowClear
            showSearch={{ optionFilterProp: 'label' }}
            loading={loading}
            options={referenceOptions}
          />
        ) : (
          <Input placeholder={binding.defaultBranch || repository?.defaultBranch || 'main'} />
        )}
      </Form.Item>
    </div>
  )
}

function buildDeliveryActionPayload(
  action: ApplicationDeliveryActionKind,
  values: DeliveryActionFormValues,
) {
  const repositoryRefs = values.repositoryRefs?.filter(
    (item) => item.repositoryId && item.refType && item.refName,
  )
  const primaryRepositoryRef = repositoryRefs?.[0]
  return {
    action,
    applicationEnvironmentId: values.applicationEnvironmentId ?? '',
    targetId: values.targetId,
    buildSourceId: values.buildSourceId,
    refType: primaryRepositoryRef?.refType ?? values.refType,
    refName: primaryRepositoryRef?.refName ?? values.refName,
    repositoryRefs: repositoryRefs?.length ? repositoryRefs : undefined,
    imageTag: values.imageTag,
    releaseName: values.releaseName,
    containerName: values.containerName,
  }
}

function buildDeliveryPlanPayload(
  applicationId: string,
  action: ApplicationDeliveryActionKind,
  values: DeliveryActionFormValues,
): DeliveryPlanRequest {
  if (action === 'deploy') {
    return {
      applicationId,
      action,
      applicationEnvironmentId: values.applicationEnvironmentId ?? '',
      targetId: values.targetId,
      manifestRevision: values.manifestRevision,
      source: 'manual',
    }
  }
  return {
    ...buildDeliveryActionPayload(action, values),
    applicationId,
    source: 'manual',
    reason: `${DELIVERY_ACTION_LABELS[action]} from application runtime page`,
  }
}

function disabledReason(reasons: Array<string | false | undefined>) {
  return reasons.find(Boolean) || ''
}

function isWritableLocalTarget(target: ReleaseTarget) {
  return (
    target.enabled &&
    target.executorKind !== 'observe_only' &&
    target.metadata?.ownershipMode !== 'observe_only'
  )
}

export type ManifestLaunch = { bindingId: string; targetId: string; revision?: number }

export function ApplicationDeliveryStage({
  applicationId,
  application,
  workspace,
  environmentReferences,
  activeTab,
  manifestRequest,
  consumeManifestRequest,
  setActiveTab,
}: Pick<
  ApplicationWorkspaceDetailProps,
  'applicationId' | 'application' | 'workspace' | 'environmentReferences'
> & {
  activeTab: 'services' | 'delivery'
  manifestRequest?: ManifestLaunch
  consumeManifestRequest: (request: ManifestLaunch) => void
  setActiveTab: (tab: string, environmentId?: string) => void
}) {
  const {
    permissionSnapshotQuery,
    environmentQuery,
    services,
    environments,
    activeEnvironmentId,
    focusedService,
    requestedEnvironmentId,
    selectedWorkloads,
    runtimeWorkloads,
    invalidEnvironment,
    observationStatus,
  } = workspace
  const navigate = useNavigate()
  const [searchParams, setSearchParams] = useSearchParams()
  const requestedLaunch = searchParams.get('launch')
  const requestedBuildSourceId = searchParams.get('buildSourceId') || ''
  const { message } = App.useApp()
  const queryClient = useQueryClient()
  const [workflowCreateModalVisible, setWorkflowCreateModalVisible] = useState(false)
  const [environmentWorkflowExpanded, setEnvironmentWorkflowExpanded] = useState(false)
  const [deliveryActionModalVisible, setDeliveryActionModalVisible] = useState(false)
  const [manifestLaunch, setManifestLaunch] = useState<{
    applicationId: string
    bindingId: string
    targetId: string
    revision?: number
  }>()
  const [deliveryActionKind, setDeliveryActionKind] = useState<'build' | 'build_deploy' | 'deploy'>(
    'build_deploy',
  )
  const [pendingDeliveryPlan, setPendingDeliveryPlan] = useState<DeliveryPlan | null>(null)
  const [workflowCreateForm] = Form.useForm<WorkflowCreateFormValues>()
  const [deliveryForm] = Form.useForm<DeliveryActionFormValues>()
  const workflowCreateSource = Form.useWatch('source', workflowCreateForm)
  const workflowCreateEnvironmentId = Form.useWatch('applicationEnvironmentId', workflowCreateForm)
  const deliveryLaunch = activeTab === 'delivery' && Boolean(requestedLaunch)
  const permissionSnapshot = readableQueryData(permissionSnapshotQuery)?.data
  const canViewWorkflows = hasPermission(permissionSnapshot, 'delivery.workflows.view')

  const runtimeForbidden = observationStatus === 'forbidden'
  const detailQuery = useQuery({
    ...deliveryQueries.applications.detail(
      applicationId,
      activeTab === 'delivery' || deliveryActionModalVisible,
    ),
    refetchInterval: ({ state }) =>
      activeTab === 'delivery' &&
      environmentWorkflowExpanded &&
      canViewWorkflows &&
      state.status === 'success' &&
      state.data?.bindings?.some(
        (binding) =>
          binding.applicationEnvironmentId === activeEnvironmentId &&
          DELIVERY_ACTIVE_STATUSES.has(binding.latestWorkflow?.status ?? ''),
      )
        ? 5_000
        : false,
    retry: false,
    refetchIntervalInBackground: false,
  })
  const configuredServiceQuery = useQuery(
    deliveryQueries.applications.service(
      applicationId,
      focusedService?.id ?? '',
      activeTab === 'delivery' || deliveryActionModalVisible,
    ),
  )
  const configuredService = configuredServiceQuery.isEnabled
    ? readableQueryData(configuredServiceQuery)
    : undefined

  const repositoriesQuery = useQuery(
    deliveryQueries.repositories.list(
      { applicationId },
      deliveryLaunch || deliveryActionModalVisible,
    ),
  )
  const workflowTemplatesQuery = useQuery(
    deliveryQueries.workflowTemplates.list(
      workflowCreateModalVisible && workflowCreateSource === 'template',
    ),
  )
  const detail = detailQuery.isEnabled ? readableQueryData(detailQuery) : undefined
  const canUpdateApplicationEnvironment = hasPermission(
    permissionSnapshot,
    'delivery.application-environments.update',
  )
  const canViewBuilds = hasPermission(permissionSnapshot, 'delivery.applications.view')
  const canTriggerBuild = hasPermission(permissionSnapshot, 'delivery.builds.trigger')
  const canTriggerWorkflow = hasPermission(permissionSnapshot, 'delivery.workflows.trigger')
  const canTriggerRelease = hasPermission(permissionSnapshot, 'delivery.releases.trigger')
  const canApproveDelivery = hasPermission(
    permissionSnapshot,
    'delivery.application-environments.approve',
  )
  const repositories = readableQueryData(repositoriesQuery) ?? []
  const bindings = detail?.bindings ?? []
  const selectedDeliveryBindingId = Form.useWatch('applicationEnvironmentId', deliveryForm)
  const selectedTargetId = Form.useWatch('targetId', deliveryForm)
  const selectedBuildSourceId = Form.useWatch('buildSourceId', deliveryForm)
  const selectedImageTag = Form.useWatch('imageTag', deliveryForm)
  const serviceBuildSourceOptions = useMemo(
    () =>
      (application?.buildSources ?? []).map((item) => ({
        value: item.id,
        label: `${item.name} · ${summarizeBuildSource(item)}`,
      })),
    [application?.buildSources],
  )
  const populateDeliveryBinding = useCallback(
    (bindingId?: string, sourceId?: string) => {
      const binding = bindingId
        ? bindings.find((item) => item.applicationEnvironmentId === bindingId)
        : bindings[0]
      const target = binding?.targets?.find(isWritableLocalTarget)
      const source =
        application?.buildSources?.find((item) => item.id === sourceId) ??
        binding?.buildSource ??
        application?.buildSources?.find((item) => item.isDefault) ??
        application?.buildSources?.[0]
      const repositoryRefs = buildRepositoryRefs(source, repositories)
      const primaryRepositoryRef = repositoryRefs[0]
      deliveryForm.setFieldsValue({
        applicationEnvironmentId: binding?.applicationEnvironmentId,
        targetId: target?.id,
        buildSourceId: sourceId || binding?.buildSourceId || source?.id,
        refType:
          primaryRepositoryRef?.refType ||
          (binding?.buildPolicy?.refType as DeliveryActionFormValues['refType']) ||
          'branch',
        refName: primaryRepositoryRef?.refName || binding?.buildPolicy?.refValue || 'main',
        repositoryRefs,
        imageTag: source?.defaultTag || application?.defaultTag,
        containerName: target?.containerName,
        manifestRevision: undefined,
      })
    },
    [bindings, deliveryForm, repositories, application?.buildSources, application?.defaultTag],
  )
  const createDeliveryPlanOptions = deliveryMutations.plans.create(queryClient)
  const directBuildMutation = useMutation({
    mutationFn: deliveryApi.builds.trigger,
    onSuccess: (build) => {
      setDeliveryActionModalVisible(false)
      void queryClient.invalidateQueries({ queryKey: deliveryKeys.builds.all })
      navigate('/builds/' + encodeURIComponent(build.id))
    },
  })
  const createDeliveryPlanMutation = useMutation({
    ...createDeliveryPlanOptions,
    onSuccess: (plan, variables, onMutateResult, context) => {
      void createDeliveryPlanOptions.onSuccess?.(plan, variables, onMutateResult, context)
      setDeliveryActionModalVisible(false)
      setPendingDeliveryPlan(plan)
      message.success('交付计划已生成')
    },
  })

  const deliverySubmitting = useRef(false)
  const deliveryUnknown =
    writeOutcomeUnknown(directBuildMutation.error) ||
    writeOutcomeUnknown(createDeliveryPlanMutation.error)
  useEffect(() => {
    if (!deliveryActionModalVisible)
      populateDeliveryBinding(activeEnvironmentId || requestedEnvironmentId)
  }, [
    activeEnvironmentId,
    requestedEnvironmentId,
    deliveryActionModalVisible,
    populateDeliveryBinding,
  ])

  useEffect(() => {
    if (
      !deliveryActionModalVisible ||
      !manifestLaunch ||
      manifestLaunch.applicationId !== applicationId ||
      manifestLaunch.bindingId !== activeEnvironmentId ||
      !detail ||
      repositoriesQuery.isPending
    )
      return
    populateDeliveryBinding(manifestLaunch.bindingId)
    deliveryForm.setFieldsValue({
      targetId: manifestLaunch.targetId,
      manifestRevision: manifestLaunch.revision,
    })
    setManifestLaunch(undefined)
  }, [
    applicationId,
    activeEnvironmentId,
    deliveryActionModalVisible,
    manifestLaunch,
    detail,
    repositoriesQuery.isPending,
    populateDeliveryBinding,
    deliveryForm,
  ])

  useEffect(() => {
    if (
      !['build', 'workflow'].includes(requestedLaunch || '') ||
      activeTab !== 'delivery' ||
      (!activeEnvironmentId && requestedLaunch !== 'build') ||
      !detail ||
      repositoriesQuery.isPending ||
      invalidEnvironment ||
      (requestedLaunch === 'workflow' && runtimeForbidden)
    )
      return
    const build = requestedLaunch === 'build'
    if (
      build
        ? !canViewBuilds ||
          !canTriggerBuild ||
          !application?.buildSources?.some(
            (source) => source.id === requestedBuildSourceId && source.enabled !== false,
          )
        : !canViewWorkflows || !canTriggerWorkflow || !canTriggerBuild
    )
      return
    populateDeliveryBinding(activeEnvironmentId, build ? requestedBuildSourceId : undefined)
    setDeliveryActionKind(build ? 'build' : 'build_deploy')
    setDeliveryActionModalVisible(true)
    const next = new URLSearchParams(searchParams)
    next.delete('launch')
    setSearchParams(next, { replace: true })
  }, [
    requestedLaunch,
    activeTab,
    activeEnvironmentId,
    detail,
    repositoriesQuery.isPending,
    invalidEnvironment,
    runtimeForbidden,
    canViewBuilds,
    canTriggerBuild,
    canViewWorkflows,
    canTriggerWorkflow,
    application?.buildSources,
    requestedBuildSourceId,
    populateDeliveryBinding,
    searchParams,
    setSearchParams,
  ])

  const selectedBindingId = deliveryActionModalVisible
    ? selectedDeliveryBindingId
    : activeEnvironmentId || requestedEnvironmentId
  const selectedDeliveryBinding = selectedBindingId
    ? bindings.find((item) => item.applicationEnvironmentId === selectedBindingId)
    : invalidEnvironment
      ? undefined
      : bindings[0]
  const alternateReleaseReferenceQuery = useQuery(
    environmentReferenceQuery(
      selectedBindingId ?? '',
      canUpdateApplicationEnvironment &&
        deliveryActionModalVisible &&
        selectedBindingId !== activeEnvironmentId,
    ),
  )
  const skippedReferences = computeServiceSlots(
    services.map(({ id }) => id),
    selectedDeliveryBinding ? (selectedDeliveryBinding.targets ?? []) : undefined,
    selectedBindingId === activeEnvironmentId
      ? environmentReferences
      : alternateReleaseReferenceQuery.isEnabled
        ? readableQueryData(alternateReleaseReferenceQuery)
        : undefined,
  ).counts.reference
  const manifestDelivery = deliveryActionKind === 'deploy'
  const deliveryTargets = (selectedDeliveryBinding?.targets ?? []).filter(
    (target) =>
      isWritableLocalTarget(target) &&
      (!manifestDelivery || target.executorKind === 'manifest_ssa'),
  )
  const selectedDeliveryTarget = selectedTargetId
    ? deliveryTargets.find((item) => item.id === selectedTargetId)
    : manifestDelivery
      ? undefined
      : deliveryTargets[0]
  const deliveryActionLabel = manifestDelivery
    ? '发布清单'
    : deliveryActionKind === 'build'
      ? '运行构建'
      : '运行工作流'
  const deliveryActionsCapability = useClusterCapabilityForCluster(
    'delivery.actions',
    'zh_CN',
    activeTab === 'delivery' || deliveryActionModalVisible
      ? selectedDeliveryTarget?.clusterId
      : undefined,
  )
  const selectedBuildSource =
    application?.buildSources?.find((item) => item.id === selectedBuildSourceId) ??
    selectedDeliveryBinding?.buildSource ??
    application?.buildSources?.find((item) => item.isDefault) ??
    application?.buildSources?.[0]
  const selectedBuildRepositoryBindings = buildRepositoryBindings(selectedBuildSource)
  const effectiveImageTag =
    selectedImageTag || selectedBuildSource?.defaultTag || application?.defaultTag || ''
  const validationNodeCount = workflowTemplateValidationNodeCount(
    selectedDeliveryBinding?.workflowTemplate,
  )
  const openWorkflowCreate = () => {
    if (!canUpdateApplicationEnvironment) return
    workflowCreateForm.setFieldsValue({
      name: `${application?.name || '应用'}工作流`,
      applicationEnvironmentId: activeEnvironmentId || bindings[0]?.applicationEnvironmentId,
      source: 'blank',
      templateId: undefined,
    })
    setWorkflowCreateModalVisible(true)
  }
  const openWorkflowDesigner = (binding: DeliveryApplicationBindingSummary) => {
    if (!applicationId || !canUpdateApplicationEnvironment) return
    navigate(
      applicationWorkflowDesignPath(applicationId, {
        applicationEnvironmentId: binding.applicationEnvironmentId,
        templateId: binding.workflowTemplateId,
      }),
    )
  }
  const deliveryTargetActionsDisabled =
    deliveryActionsCapability.status !== 'unknown' &&
    deliveryActionsCapability.status !== 'available' &&
    !(
      deliveryActionsCapability.status === 'partial' &&
      deliveryActionKind === 'deploy' &&
      ['manifest_ssa', 'helm_sdk'].includes(selectedDeliveryTarget?.executorKind ?? '')
    )
  const deliveryTargetCapabilityReason = deliveryTargetActionsDisabled
    ? deliveryActionsCapability.reason
    : ''
  const triggerDeliveryAction = async (action: ApplicationDeliveryActionKind) => {
    if (
      (action !== 'build' && runtimeForbidden) ||
      manifestLaunch ||
      deliverySubmitting.current ||
      deliveryUnknown ||
      directBuildMutation.isPending ||
      createDeliveryPlanMutation.isPending
    )
      return
    if (
      action === 'deploy'
        ? !canTriggerRelease
        : action === 'build'
          ? !canViewBuilds || !canTriggerBuild
          : !canViewWorkflows || !canTriggerBuild || !canTriggerWorkflow
    )
      return
    try {
      deliverySubmitting.current = true
      const values = await deliveryForm.validateFields()
      if (!applicationId) return
      if (
        action !== 'build' &&
        (action === 'deploy' || values.targetId) &&
        !deliveryTargets.some((target) => target.id === values.targetId)
      ) {
        deliveryForm.setFields([{ name: 'targetId', errors: ['请选择当前环境可发布的本地目标'] }])
        return
      }
      if (action === 'build' && !values.applicationEnvironmentId) {
        const payload = buildDeliveryActionPayload(action, values)
        await directBuildMutation.mutateAsync({
          applicationId,
          buildSourceId: payload.buildSourceId,
          refType: payload.refType || 'branch',
          refName: payload.refName || '',
          repositoryRefs: payload.repositoryRefs,
          imageTag: payload.imageTag,
        })
        return
      }
      await createDeliveryPlanMutation.mutateAsync(
        buildDeliveryPlanPayload(applicationId, action, values),
      )
    } catch {
      // Field validation and operation feedback retain the submitted form.
    } finally {
      deliverySubmitting.current = false
    }
  }
  const deliveryActionPending =
    directBuildMutation.isPending || createDeliveryPlanMutation.isPending
  const buildDeployDisabledReason = disabledReason(
    runtimeForbidden && deliveryActionKind !== 'build'
      ? ['无运行态查看权限']
      : manifestDelivery
        ? [
            !selectedDeliveryBinding && '无环境绑定',
            selectedDeliveryTarget?.executorKind !== 'manifest_ssa' && '请选择资源包目标',
            !canTriggerRelease && '缺少发布权限',
            deliveryTargetCapabilityReason,
          ]
        : [
            deliveryActionKind !== 'build' && !selectedDeliveryBinding && '无环境绑定',
            deliveryActionKind !== 'build' && !selectedDeliveryTarget && '无服务 / Workload',
            deliveryActionKind !== 'build' &&
              !selectedDeliveryBinding?.workflowTemplate &&
              '无工作流模板',
            !selectedBuildSource && '无构建定义',
            selectedBuildSource?.enabled === false && '构建定义已停用',
            deliveryActionKind !== 'build' && deliveryTargetCapabilityReason,
            !effectiveImageTag && '缺少镜像 Tag / 默认 Tag',
            !canTriggerBuild && '缺少构建权限',
            deliveryActionKind !== 'build' && !canTriggerWorkflow && '缺少工作流权限',
            deliveryActionKind !== 'build' &&
              selectedDeliveryTarget?.executorKind === 'manifest_ssa' &&
              '资源包请使用发布清单',
          ],
  )

  const workflowBindings = bindings
    .filter((binding) => binding.workflowTemplateId)
    .map((binding) => (canViewWorkflows ? binding : { ...binding, latestWorkflow: undefined }))
  const configuredWorkflowBindings = workflowBindings.filter(
    (binding) => binding.applicationEnvironmentId === activeEnvironmentId,
  )
  const selectedWorkflowCreateBinding = bindings.find(
    (binding) => binding.applicationEnvironmentId === workflowCreateEnvironmentId,
  )
  const reusableWorkflowTemplates = (workflowTemplatesQuery.data ?? []).filter(
    (template) =>
      !template.category?.startsWith('application:') &&
      template.enabled &&
      (template.publishedVersion ?? 0) > 0 &&
      template.publicationState !== 'deprecated',
  )
  const applicationWorkflowOverview = (
    <Card title="最近工作流">
      <DeliveryTable
        rowKey="applicationEnvironmentId"
        pagination={false}
        enableDensity={false}
        showColumnSettings={false}
        loading={detailQuery.isLoading}
        isError={detailQuery.isError}
        error={detailQuery.error}
        hasReadData={detailQuery.data !== undefined}
        onRetry={() => detailQuery.refetch()}
        dataSource={workflowBindings}
        empty={
          <ManagementState
            compact
            bordered={false}
            kind="not-configured"
            title="尚未配置工作流"
            description="应用仍可查看运行状态；需要自动交付时，在工作流中配置构建、部署和验证。"
          />
        }
        columns={[
          {
            title: '工作流',
            key: 'workflow',
            render: (_: unknown, binding: DeliveryApplicationBindingSummary) =>
              binding.workflowTemplate?.name || binding.workflowTemplateName || '未命名工作流',
          },
          {
            title: '环境',
            key: 'environment',
            render: (_: unknown, binding: DeliveryApplicationBindingSummary) =>
              binding.environmentName || binding.environmentKey || binding.environmentId,
          },
          {
            title: '最近结果',
            key: 'status',
            render: (_: unknown, binding: DeliveryApplicationBindingSummary) => (
              <StatusTag
                value={binding.latestWorkflow?.status || 'default'}
                label={binding.latestWorkflow ? undefined : '未运行'}
              />
            ),
          },
          {
            title: '运行时间',
            key: 'time',
            render: (_: unknown, binding: DeliveryApplicationBindingSummary) =>
              formatDateTime(binding.latestWorkflow?.createdAt),
          },
        ]}
      />
    </Card>
  )

  useEffect(() => {
    if (!manifestRequest) return
    if (
      manifestRequest.bindingId === activeEnvironmentId &&
      canTriggerRelease &&
      !runtimeForbidden
    ) {
      deliveryForm.resetFields()
      setManifestLaunch({ applicationId, ...manifestRequest })
      setDeliveryActionKind('deploy')
      setDeliveryActionModalVisible(true)
    }
    consumeManifestRequest(manifestRequest)
  }, [
    manifestRequest,
    consumeManifestRequest,
    activeEnvironmentId,
    applicationId,
    canTriggerRelease,
    deliveryForm,
    runtimeForbidden,
  ])

  return (
    <>
      <ReadFeedback query={detailQuery} label="应用配置" />
      {pendingDeliveryPlan ? (
        <DeliveryPlanDialog
          key={pendingDeliveryPlan.id}
          plan={pendingDeliveryPlan}
          onPlanChange={(plan) =>
            setPendingDeliveryPlan((current) => (current?.id === plan.id ? plan : current))
          }
          onClose={() => setPendingDeliveryPlan(null)}
          canApproveDelivery={canApproveDelivery}
          planProduction={
            environments.find(
              (item) =>
                item.applicationEnvironmentId === pendingDeliveryPlan.applicationEnvironmentId,
            )?.isProduction
          }
        />
      ) : null}
      <Modal
        forceRender
        title="创建工作流"
        style={viewportModalStyle}
        styles={{
          ...operationModalStyles,
          header: { minHeight: 32 },
          title: visuallyHiddenModalTitleStyle,
        }}
        okText="创建工作流"
        open={workflowCreateModalVisible}
        width={600}
        onCancel={() => setWorkflowCreateModalVisible(false)}
        onOk={() => workflowCreateForm.submit()}
      >
        <Form
          form={workflowCreateForm}
          layout="vertical"
          onFinish={(values) => {
            if (!applicationId) return
            setWorkflowCreateModalVisible(false)
            navigate(
              applicationWorkflowDesignPath(applicationId, {
                applicationEnvironmentId: values.applicationEnvironmentId,
                name: values.name.trim(),
                source: values.source,
                templateId: values.source === 'template' ? values.templateId : undefined,
                templateVersion:
                  values.source === 'template'
                    ? reusableWorkflowTemplates.find((item) => item.id === values.templateId)
                        ?.publishedVersion
                    : undefined,
              }),
            )
          }}
        >
          <Form.Item
            name="name"
            label="工作流名称"
            rules={[{ required: true, whitespace: true, message: '请输入工作流名称' }]}
          >
            <Input maxLength={80} placeholder="例如：测试环境发布" />
          </Form.Item>
          <Form.Item
            name="applicationEnvironmentId"
            label="运行环境"
            rules={[{ required: true, message: '请选择运行环境' }]}
          >
            <Select
              options={bindings.map((binding) => ({
                value: binding.applicationEnvironmentId,
                label: `${binding.environmentName || binding.environmentKey || binding.environmentId}${binding.workflowTemplateId ? ' · 已有工作流' : ''}`,
              }))}
              placeholder="选择工作流所属环境"
            />
          </Form.Item>
          {selectedWorkflowCreateBinding?.workflowTemplateId ? (
            <ContextFeedback
              showIcon
              type="warning"
              title="该环境已有工作流"
              description="保存新设计后会替换该环境当前绑定的工作流；原全局模板不会被修改。"
            />
          ) : null}
          <Form.Item name="source" label="创建方式" rules={[{ required: true }]}>
            <Radio.Group className="soha-application-workflow-source-options">
              <Radio value="blank">
                <span className="soha-application-workflow-source-option__copy">
                  <Text strong>空白画布</Text>
                  <Text type="secondary">自行添加构建、部署、测试与审批节点。</Text>
                </span>
              </Radio>
              <Radio value="template">
                <span className="soha-application-workflow-source-option__copy">
                  <Text strong>从模板开始</Text>
                  <Text type="secondary">复制平台模板作为起点，创建后可独立编辑。</Text>
                </span>
              </Radio>
            </Radio.Group>
          </Form.Item>
          {workflowCreateSource === 'template' ? (
            <Form.Item
              name="templateId"
              label="起始模板"
              rules={[{ required: true, message: '请选择起始模板' }]}
            >
              <Select
                loading={workflowTemplatesQuery.isFetching}
                options={reusableWorkflowTemplates.map((template) => ({
                  value: template.id,
                  label: `${template.name} · v${template.publishedVersion}`,
                }))}
                placeholder="选择模板创建工作流"
              />
            </Form.Item>
          ) : (
            <Text type="secondary">创建后在空白画布中自行添加构建、部署、测试与审批流程。</Text>
          )}
        </Form>
      </Modal>
      <Modal
        title={deliveryActionLabel}
        open={deliveryActionModalVisible}
        width={960}
        forceRender
        footer={null}
        onCancel={() => {
          setDeliveryActionModalVisible(false)
          setManifestLaunch(undefined)
        }}
        style={viewportModalStyle}
        styles={operationModalStyles}
      >
        <MutationFeedback
          operations={[
            {
              mutation: directBuildMutation,
              label: '触发构建',
              target: directBuildMutation.variables?.applicationId,
            },
            {
              mutation: createDeliveryPlanMutation,
              label: '生成交付计划',
              target: createDeliveryPlanMutation.variables?.applicationId,
            },
          ]}
        />
        {deliveryActionModalVisible && manifestLaunch ? (
          <ManagementState
            compact
            bordered={false}
            kind={
              queryAccessDenied(detailQuery)
                ? 'no-permission'
                : detailQuery.isError
                  ? 'error'
                  : 'loading'
            }
            title={
              queryAccessDenied(detailQuery)
                ? '无发布配置查看权限'
                : detailQuery.isError
                  ? '发布配置加载失败'
                  : '正在加载发布配置'
            }
            actions={
              detailQuery.isError && !queryAccessDenied(detailQuery) ? (
                <Button onClick={() => void detailQuery.refetch()}>重试读取发布配置</Button>
              ) : undefined
            }
          />
        ) : null}
        {writeOutcomeUnknown(directBuildMutation.error) ? (
          <Button
            onClick={() =>
              navigate(
                `/execution-history?${new URLSearchParams({ applicationId: directBuildMutation.variables?.applicationId || createDeliveryPlanMutation.variables?.applicationId || applicationId || '', ...(directBuildMutation.variables?.buildSourceId ? { buildSourceId: directBuildMutation.variables.buildSourceId } : {}) })}`,
              )
            }
          >
            核对执行记录
          </Button>
        ) : null}
        {writeOutcomeUnknown(createDeliveryPlanMutation.error) ? (
          <ContextFeedback
            type="warning"
            showIcon
            title="未收到计划标识，当前无法直接重读该计划"
            description="请先核对审计记录中的请求 ID；确认结果前暂停再次生成计划。生成计划本身不会启动交付。"
          />
        ) : null}
        <Form
          form={deliveryForm}
          layout="vertical"
          size="middle"
          className="soha-application-delivery-actions__form"
          disabled={deliveryActionPending || Boolean(manifestLaunch)}
        >
          <div className="soha-application-delivery-actions__grid">
            <Form.Item
              name="applicationEnvironmentId"
              label="环境"
              hidden={deliveryActionKind === 'build' && !bindings.length}
              rules={
                deliveryActionKind === 'build' ? [] : [{ required: true, message: '请选择环境' }]
              }
            >
              <Select
                options={(manifestDelivery
                  ? bindings.filter((binding) =>
                      binding.targets?.some(
                        (target) =>
                          isWritableLocalTarget(target) && target.executorKind === 'manifest_ssa',
                      ),
                    )
                  : deliveryActionKind === 'build'
                    ? bindings.filter(
                        (binding) => binding.applicationEnvironmentId === activeEnvironmentId,
                      )
                    : configuredWorkflowBindings
                ).map((binding) => ({
                  value: binding.applicationEnvironmentId,
                  label: binding.environmentName || binding.environmentKey || binding.environmentId,
                }))}
                onChange={(id) => {
                  populateDeliveryBinding(id)
                  if (manifestDelivery)
                    deliveryForm.setFieldValue(
                      'targetId',
                      bindings
                        .find((binding) => binding.applicationEnvironmentId === id)
                        ?.targets?.find(
                          (target) =>
                            isWritableLocalTarget(target) && target.executorKind === 'manifest_ssa',
                        )?.id,
                    )
                }}
              />
            </Form.Item>
            <Form.Item
              name="targetId"
              label={manifestDelivery ? '资源包目标' : '服务 / Workload'}
              extra={
                skippedReferences
                  ? `已跳过 ${skippedReferences} 个跨环境引用服务。请前往源环境发布。`
                  : '这里只列出当前环境可发布的本地目标。'
              }
              hidden={deliveryActionKind === 'build'}
              rules={manifestDelivery ? [{ required: true, message: '请选择资源包目标' }] : []}
            >
              <Select
                allowClear
                placeholder="选择服务或 Workload"
                onChange={() => deliveryForm.setFieldValue('manifestRevision', undefined)}
                options={deliveryTargets.map((target) => {
                  const workload =
                    selectedDeliveryBinding?.applicationEnvironmentId === activeEnvironmentId
                      ? runtimeWorkloads.find(
                          (item) =>
                            item.workloadName === target.workloadName &&
                            item.namespace === target.namespace &&
                            item.clusterId === target.clusterId,
                        )
                      : undefined
                  const service = services.find(
                    (item) =>
                      item.id ===
                        (target.serviceId || target.metadata?.serviceId || workload?.serviceId) ||
                      item.key === workload?.serviceKey,
                  )
                  return {
                    value: target.id,
                    label:
                      target.executorKind === 'manifest_ssa'
                        ? String(target.metadata?.manifestPackageName || target.workloadName)
                        : deliveryTargetSummary(target, service?.name),
                  }
                })}
              />
            </Form.Item>
            {manifestDelivery ? (
              <Form.Item
                name="manifestRevision"
                label="资源包版本"
                tooltip="留空使用最新已发布版本；选择旧版本将重新预检并创建新的交付计划。"
              >
                <InputNumber
                  min={1}
                  precision={0}
                  placeholder="最新已发布版本"
                  style={{ width: '100%' }}
                />
              </Form.Item>
            ) : (
              <>
                <Form.Item name="buildSourceId" label="构建定义">
                  <Select
                    allowClear
                    options={serviceBuildSourceOptions}
                    onChange={(sourceId) => {
                      const source = application.buildSources?.find((item) => item.id === sourceId)
                      const repositoryRefs = buildRepositoryRefs(source, repositories)
                      const primaryRepositoryRef = repositoryRefs[0]
                      deliveryForm.setFieldsValue({
                        repositoryRefs,
                        refType: primaryRepositoryRef?.refType ?? 'branch',
                        refName: primaryRepositoryRef?.refName ?? 'main',
                        imageTag: source?.defaultTag || application.defaultTag,
                      })
                    }}
                  />
                </Form.Item>
                {selectedBuildRepositoryBindings.length > 0 ? (
                  <div className="soha-application-delivery-repository-refs">
                    <div className="soha-application-delivery-repository-refs__head">
                      <Text strong>运行版本</Text>
                      <Text type="secondary">
                        {`${selectedBuildRepositoryBindings.length} 个源码仓库`}
                      </Text>
                    </div>
                    {selectedBuildRepositoryBindings.map((binding, index) => (
                      <RepositoryRefField
                        key={binding.repositoryId}
                        form={deliveryForm}
                        index={index}
                        binding={binding}
                        repository={repositories.find((item) => item.id === binding.repositoryId)}
                      />
                    ))}
                  </div>
                ) : (
                  <>
                    <Form.Item name="refType" label="版本类型">
                      <Select options={REF_TYPE_OPTIONS} />
                    </Form.Item>
                    <Form.Item name="refName" label="分支 / Tag / Commit">
                      <Input placeholder="main" />
                    </Form.Item>
                  </>
                )}
                <Form.Item name="imageTag" label="镜像 Tag">
                  <Input
                    placeholder={
                      selectedBuildSource?.defaultTag || application.defaultTag || '必填'
                    }
                  />
                </Form.Item>
                <Form.Item
                  name="releaseName"
                  label="发布名称"
                  hidden={deliveryActionKind === 'build'}
                >
                  <Input
                    placeholder={
                      effectiveImageTag ||
                      selectedDeliveryBinding?.applicationEnvironmentId ||
                      'release'
                    }
                  />
                </Form.Item>
                <Form.Item
                  name="containerName"
                  label="容器"
                  hidden={deliveryActionKind === 'build'}
                >
                  <Input placeholder={selectedDeliveryTarget?.containerName || '默认容器'} />
                </Form.Item>
              </>
            )}
          </div>
          <div className="soha-application-delivery-actions__footer">
            <div className="soha-application-delivery-actions__summary">
              {deliveryActionKind !== 'build' && deliveryTargetCapabilityReason ? (
                <ContextFeedback
                  showIcon
                  type="warning"
                  title="当前目标集群限制交付写入"
                  description={deliveryTargetCapabilityReason}
                />
              ) : null}
              {deliveryActionKind === 'build' ? (
                <Text type="secondary">只构建产物，镜像 Tag：{effectiveImageTag || '未设置'}</Text>
              ) : manifestDelivery ? (
                <Text type="secondary">使用资源包中已固定的镜像与环境配置。</Text>
              ) : (
                <Space wrap>
                  <MetadataTag
                    label={
                      selectedDeliveryBinding?.workflowTemplateName ||
                      selectedDeliveryBinding?.workflowTemplate?.name ||
                      '未绑定工作流'
                    }
                  />
                  <MetadataTag
                    label={`${selectedDeliveryBinding?.targetCount ?? 0} 个 Workload 目标`}
                  />
                  <MetadataTag label={`${validationNodeCount} 个测试节点`} />
                  {effectiveImageTag ? (
                    <MetadataTag label={`镜像 Tag ${effectiveImageTag}`} />
                  ) : (
                    <StatusTag value="warning" label="缺少镜像 Tag" />
                  )}
                </Space>
              )}
            </div>
            <Space>
              <Button
                onClick={() => {
                  setDeliveryActionModalVisible(false)
                  setManifestLaunch(undefined)
                }}
              >
                取消
              </Button>
              <Tooltip title={buildDeployDisabledReason || '按工作流模板执行'}>
                <Button
                  type="primary"
                  icon={<AnimatedIcon name="play-circle" />}
                  disabled={
                    Boolean(manifestLaunch) || deliveryUnknown || !!buildDeployDisabledReason
                  }
                  loading={deliveryActionPending}
                  onClick={() => void triggerDeliveryAction(deliveryActionKind)}
                >
                  {deliveryActionLabel}
                </Button>
              </Tooltip>
            </Space>
          </div>
        </Form>
      </Modal>

      <SplitInspector
        width={440}
        defaultWide
        destroyOnHidden
        title={
          <div className="soha-settings-drawer-title">
            <strong>构建与更新</strong>
            <Text type="secondary" ellipsis title={focusedService?.name || application.name}>
              {focusedService?.name || application.name}
            </Text>
          </div>
        }
        open={activeTab === 'delivery' && !deliveryActionModalVisible && !pendingDeliveryPlan}
        onClose={() => setActiveTab('services')}
        dataTestId="delivery-service-delivery-inspector"
      >
        <div className="soha-application-workflow-workspace">
          <ReadFeedback query={configuredServiceQuery} label="服务档案" />
          {configuredService && runtimeForbidden ? (
            <ManagementState compact kind="no-permission" title="无运行态查看权限" />
          ) : configuredService ? (
            <Suspense fallback={<ManagementState compact kind="loading" />}>
              <ServiceDeliveryForm
                key={JSON.stringify([activeEnvironmentId, configuredService.id])}
                service={configuredService}
                applicationEnvironmentId={activeEnvironmentId}
                onClose={() => setActiveTab('services')}
              />
            </Suspense>
          ) : null}
          {!focusedService ? (
            <details
              className="soha-application-inline-disclosure"
              open={environmentWorkflowExpanded}
              onToggle={(event) => setEnvironmentWorkflowExpanded(event.currentTarget.open)}
            >
              <summary>环境工作流</summary>
              <div className="soha-application-runtime-pipeline-grid">
                <div className="soha-application-workflow-list">
                  <OverviewSectionBar
                    title="构建与发布工作流"
                    description="编排构建、部署、测试与审批，执行结果按当前环境展示"
                    extra={
                      canUpdateApplicationEnvironment ? (
                        <Button type="primary" icon={<AnimatedIcon name="plus" />} onClick={openWorkflowCreate}>
                          创建工作流
                        </Button>
                      ) : null
                    }
                  />
                  {environmentQuery.isPending || (!detail && detailQuery.isPending) ? (
                    <ManagementState compact kind="loading" title="正在读取环境工作流" />
                  ) : environmentQuery.isError || (!detail && detailQuery.isError) ? (
                    <ManagementState
                      compact
                      kind="error"
                      title="环境工作流读取失败"
                      actions={
                        <Button
                          onClick={() => {
                            if (environmentQuery.isError) void environmentQuery.refetch()
                            if (detailQuery.isEnabled && detailQuery.isError)
                              void detailQuery.refetch()
                          }}
                        >
                          重试
                        </Button>
                      }
                    />
                  ) : configuredWorkflowBindings.length > 0 ? (
                    <div className="soha-application-long-card-list" role="list">
                      {configuredWorkflowBindings.map((binding) => (
                        <Card
                          className="soha-application-workflow-card"
                          key={binding.applicationEnvironmentId}
                          role="listitem"
                        >
                          <div className="soha-application-runtime-binding-row__head">
                            <div className="soha-application-runtime-binding-row__main">
                              <strong>
                                {binding.workflowTemplate?.name ||
                                  binding.workflowTemplateName ||
                                  binding.workflowTemplateId}
                              </strong>
                              <Text type="secondary">
                                {`${binding.environmentName || binding.environmentKey || binding.environmentId} · ${binding.workflowTemplate?.key || binding.workflowTemplateId}`}
                              </Text>
                            </div>
                            <Space wrap>
                              <StatusTag
                                value={binding.latestWorkflow?.status || 'default'}
                                label={binding.latestWorkflow ? undefined : '未运行'}
                              />
                              <Button
                                type="primary"
                                icon={<AnimatedIcon name="play-circle" />}
                                disabled={
                                  runtimeForbidden ||
                                  !binding.workflowTemplate ||
                                  !canViewWorkflows ||
                                  !canTriggerBuild ||
                                  !canTriggerWorkflow
                                }
                                onClick={() => {
                                  setDeliveryActionKind('build_deploy')
                                  populateDeliveryBinding(
                                    binding.applicationEnvironmentId,
                                    configuredService?.buildSourceId,
                                  )
                                  const target = binding.targets
                                    ?.filter(isWritableLocalTarget)
                                    .find((item) =>
                                      selectedWorkloads.some(
                                        (workload) =>
                                          workload.workloadName === item.workloadName &&
                                          workload.namespace === item.namespace &&
                                          workload.clusterId === item.clusterId,
                                      ),
                                    )
                                  if (target) deliveryForm.setFieldValue('targetId', target.id)
                                  setDeliveryActionModalVisible(true)
                                }}
                              >
                                运行
                              </Button>
                              {canUpdateApplicationEnvironment ? (
                                <Button
                                  icon={<AnimatedIcon name="link" />}
                                  onClick={() => openWorkflowDesigner(binding)}
                                >
                                  设计
                                </Button>
                              ) : null}
                            </Space>
                          </div>
                          <Text type="secondary">
                            最近运行：{formatDateTime(binding.latestWorkflow?.createdAt)}
                          </Text>
                          <WorkflowProgress
                            binding={binding}
                            onSelectStage={
                              canViewWorkflows
                                ? (runId, stageKey) =>
                                    navigate(
                                      `/workflows/${encodeURIComponent(runId)}?${new URLSearchParams({ stage: stageKey })}`,
                                    )
                                : undefined
                            }
                          />
                          <details className="soha-application-inline-disclosure">
                            <summary>配置检查</summary>
                            {renderWorkflowTemplateHealth(binding)}
                          </details>
                        </Card>
                      ))}
                    </div>
                  ) : (
                    <ManagementState
                      bordered={false}
                      kind="not-configured"
                      title="还没有工作流"
                      description="创建工作流以连接构建、部署与测试；可从预设模板开始。"
                    />
                  )}
                </div>
              </div>

              {applicationWorkflowOverview}
            </details>
          ) : null}
        </div>
      </SplitInspector>
    </>
  )
}
