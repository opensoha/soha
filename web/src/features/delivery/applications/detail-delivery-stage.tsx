import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { App, Form } from 'antd'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { ReadFeedback } from '@/components/request-feedback'
import { readableQueryData, writeOutcomeUnknown } from '@/utils/query-feedback'
import { hasPermission } from '@/features/auth'
import { useClusterCapabilityForCluster } from '@/features/platform'
import { DELIVERY_ACTIVE_STATUSES, workflowTemplateValidationNodeCount } from '../delivery-status'
import { summarizeBuildSource } from '../application-center-model'
import { deliveryMutations } from '../mutations'
import { deliveryQueries } from '../queries'
import { buildSourceRepositoryBindings as buildRepositoryBindings } from '../service-setup'
import type {
  ApplicationDeliveryActionKind,
  DeliveryApplicationBindingSummary,
  DeliveryPlan,
} from '../types'
import { environmentReferenceQuery } from './service-reference-api'
import { computeServiceSlots } from './service-slot-projection'
import { DeliveryPlanDialog } from './detail-action-modals'
import type { ApplicationWorkspaceDetailProps } from './workspace-shell'
import {
  applicationWorkflowDesignPath,
  buildDeliveryPlanPayload,
  buildRepositoryRefs,
  disabledReason,
  isWritableLocalTarget,
  type DeliveryActionFormValues,
  type WorkflowCreateFormValues,
} from './delivery-stage/delivery-helpers'
import { DeliveryActionModals } from './delivery-stage/delivery-action-modals'
import { DeliveryPipelineInspector } from './delivery-stage/delivery-pipeline-inspector'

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
  const deliveryUnknown = writeOutcomeUnknown(createDeliveryPlanMutation.error)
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
      if (!values.applicationEnvironmentId) {
        deliveryForm.setFields([{ name: 'applicationEnvironmentId', errors: ['请先绑定环境'] }])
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
  const deliveryActionPending = createDeliveryPlanMutation.isPending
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
            !selectedDeliveryBinding && '无环境绑定',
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
      <DeliveryActionModals
        applicationId={applicationId}
        application={application}
        activeEnvironmentId={activeEnvironmentId}
        bindings={bindings}
        configuredWorkflowBindings={configuredWorkflowBindings}
        services={services}
        runtimeWorkloads={runtimeWorkloads}
        repositories={repositories}
        workflowTemplatesFetching={workflowTemplatesQuery.isFetching}
        reusableWorkflowTemplates={reusableWorkflowTemplates}
        workflowCreateModalVisible={workflowCreateModalVisible}
        workflowCreateForm={workflowCreateForm}
        workflowCreateSource={workflowCreateSource}
        selectedWorkflowCreateBinding={selectedWorkflowCreateBinding}
        onCloseWorkflowCreate={() => setWorkflowCreateModalVisible(false)}
        onNavigate={(path) => navigate(path)}
        deliveryActionModalVisible={deliveryActionModalVisible}
        deliveryActionLabel={deliveryActionLabel}
        deliveryActionKind={deliveryActionKind}
        deliveryForm={deliveryForm}
        deliveryActionPending={deliveryActionPending}
        manifestLaunch={manifestLaunch}
        detailQuery={detailQuery}
        createDeliveryPlanMutation={createDeliveryPlanMutation}
        deliveryUnknown={deliveryUnknown}
        manifestDelivery={manifestDelivery}
        deliveryTargets={deliveryTargets}
        selectedDeliveryBinding={selectedDeliveryBinding}
        selectedDeliveryTarget={selectedDeliveryTarget}
        selectedBuildSource={selectedBuildSource}
        selectedBuildRepositoryBindings={selectedBuildRepositoryBindings}
        serviceBuildSourceOptions={serviceBuildSourceOptions}
        skippedReferences={skippedReferences}
        effectiveImageTag={effectiveImageTag}
        validationNodeCount={validationNodeCount}
        deliveryTargetCapabilityReason={deliveryTargetCapabilityReason}
        buildDeployDisabledReason={buildDeployDisabledReason}
        populateDeliveryBinding={populateDeliveryBinding}
        onCloseDeliveryAction={() => {
          setDeliveryActionModalVisible(false)
          setManifestLaunch(undefined)
        }}
        onTriggerDeliveryAction={triggerDeliveryAction}
      />
      <DeliveryPipelineInspector
        open={activeTab === 'delivery' && !deliveryActionModalVisible && !pendingDeliveryPlan}
        applicationId={applicationId}
        application={application}
        focusedService={focusedService}
        configuredService={configuredService}
        configuredServiceQuery={configuredServiceQuery}
        activeEnvironmentId={activeEnvironmentId}
        runtimeForbidden={runtimeForbidden}
        environmentWorkflowExpanded={environmentWorkflowExpanded}
        onToggleEnvironmentWorkflow={setEnvironmentWorkflowExpanded}
        environmentQuery={environmentQuery}
        detailLoaded={Boolean(detail)}
        detailQuery={detailQuery}
        workflowBindings={workflowBindings}
        configuredWorkflowBindings={configuredWorkflowBindings}
        selectedWorkloads={selectedWorkloads}
        canUpdateApplicationEnvironment={canUpdateApplicationEnvironment}
        canViewWorkflows={canViewWorkflows}
        canTriggerBuild={canTriggerBuild}
        canTriggerWorkflow={canTriggerWorkflow}
        onClose={() => setActiveTab('services')}
        onOpenWorkflowCreate={openWorkflowCreate}
        onOpenWorkflowDesigner={openWorkflowDesigner}
        onRunWorkflowBinding={(binding, targetId) => {
          setDeliveryActionKind('build_deploy')
          populateDeliveryBinding(
            binding.applicationEnvironmentId,
            configuredService?.buildSourceId,
          )
          if (targetId) deliveryForm.setFieldValue('targetId', targetId)
          setDeliveryActionModalVisible(true)
        }}
        onNavigate={(path) => navigate(path)}
      />
    </>
  )
}
