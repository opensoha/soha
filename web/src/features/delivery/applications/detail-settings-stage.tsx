import { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import {
  App,
  Button,
  Card,
  Descriptions,
  Form,
  Modal,
  Popconfirm,
  Space,
  Tabs,
  Typography,
} from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { SplitInspector } from '@/components/split-card-drawer'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { ContextFeedback } from '@/components/context-feedback'
import {
  ManagementIconButton,
  ManagementRefreshButton,
  ManagementState,
} from '@/components/management-list'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { tableColumnPresets } from '@/utils/table-columns'
import { OverviewMetricCard } from '@/components/overview-visuals'
import { MutationFeedback, ReadFeedback } from '@/components/request-feedback'
import { operationModalStyles, viewportModalStyle } from '@/components/modal-styles'
import { queryAccessDenied, readableQueryData, writeOutcomeUnknown } from '@/utils/query-feedback'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { hasPermission } from '@/features/auth'
import { isApiError } from '@/services/api-error'
import { localeText, useI18n } from '@/i18n'
import { formatDateTime } from '@/utils/time'
import { TemplateUpdateEntry } from '../template-updates/entry'
import { DeliveryTable } from '../delivery-table'
import {
  ApplicationCenterModals,
  summarizeBuildSource,
  useApplicationCenterState,
} from '../application-center-model'
import { deliveryMutations } from '../mutations'
import { deliveryApi } from '../api'
import { deliveryQueries } from '../queries'
import { buildSourceRepositoryBindings as buildRepositoryBindings } from '../service-setup'
import type {
  ApplicationEnvironment,
  ApplicationRuntimeEnvironment,
  ApplicationServiceComponent,
  BuildSource,
  DeliveryApplication,
  DeliveryApplicationBindingSummary,
  DeliveryRepository,
  WorkflowTemplate,
} from '../types'
import { applicationWorkspacePath, APPLICATION_SETTINGS_NAV_ITEMS } from './workspace-navigation'
import { BuildSourceFields } from './build-source-fields'
import { RepositoryFields } from './repository-fields'
import { environmentRuntimeStatus } from './runtime-status'
import { serviceKindLabel } from './service-workspace-model'
import { renderWorkflowTemplateAnalysisTags } from './detail-workflow-presentation'
import type { ApplicationWorkspaceDetailProps } from './workspace-shell'

const ServiceEditor = lazy(() =>
  import('./service-editor').then((module) => ({ default: module.ServiceEditor })),
)
const ManifestLibraryWorkspace = lazy(() =>
  import('../manifests').then((module) => ({ default: module.ManifestLibraryWorkspace })),
)
const ScopeGrantManager = lazy(() =>
  import('@/features/access').then((module) => ({ default: module.ScopeGrantManager })),
)
const { Text } = Typography
type RepositoryFormValues = {
  id?: string
  name: string
  provider: 'gitlab' | 'git'
  protocol: 'https' | 'ssh'
  url: string
  path: string
  gitlabProjectId?: string
  credentialRef?: string
  defaultBranch: string
}

type BuildSourceFormValues = Omit<BuildSource, 'id'> & { id?: string }

function summarizeBindingStatus(binding?: DeliveryApplicationBindingSummary | null) {
  return (
    binding?.latestRelease?.status ||
    binding?.latestWorkflow?.status ||
    binding?.latestBuild?.status ||
    binding?.latestExecutionTask?.status ||
    binding?.latestBundle?.status ||
    'unknown'
  )
}

function renderEnvironmentBindingWorkflowHealth(
  record: ApplicationEnvironment,
  summary: DeliveryApplicationBindingSummary | undefined,
  workflowTemplateMap: Record<string, WorkflowTemplate>,
) {
  const workflowTemplateId = summary?.workflowTemplateId || record.workflowTemplateId || ''
  const template = summary?.workflowTemplate ?? workflowTemplateMap[workflowTemplateId]
  const requiresApproval = summary?.requiresApproval ?? record.releasePolicy?.requiresApproval
  return renderWorkflowTemplateAnalysisTags(template, requiresApproval, Boolean(workflowTemplateId))
}

function renderBindingTargets(targets?: ApplicationEnvironment['targets']) {
  if (!targets?.length) return '-'
  return (
    <Space orientation="vertical" size={2}>
      {targets.slice(0, 2).map((target, index) => (
        <Text key={`${target.clusterId}-${target.namespace}-${target.workloadName}-${index}`}>
          {`${target.clusterId} / ${target.namespace} / ${target.workloadName}`}
        </Text>
      ))}
      {targets.length > 2 ? <Text type="secondary">{`+${targets.length - 2}`}</Text> : null}
    </Space>
  )
}

function renderSelectorLabels(selector?: ApplicationEnvironment['resourceSelector']) {
  const labels = Object.entries(selector?.matchLabels ?? {})
  if (!labels.length) return '-'
  return labels.map(([key, value]) => `${key}=${value}`).join(', ')
}

export type SettingsRequest =
  | { kind: 'service'; service?: ApplicationServiceComponent }
  | { kind: 'environment'; binding?: ApplicationEnvironment }

export function ApplicationSettingsStage({
  applicationId,
  application,
  workspace,
  settingsKey,
  request,
  consumeRequest,
  setActiveTab,
}: Pick<ApplicationWorkspaceDetailProps, 'applicationId' | 'application' | 'workspace'> & {
  settingsKey: string
  request?: SettingsRequest
  consumeRequest: (request: SettingsRequest) => void
  setActiveTab: (tab: string, environmentId?: string) => void
}) {
  const {
    permissionSnapshotQuery,
    environments,
    services,
    servicesQuery,
    environmentQuery,
    setFocusedService,
  } = workspace
  const { localeCode } = useI18n()
  const settingsLabel = localeText(localeCode, '应用设置', 'Application settings')
  const navigate = useNavigate()
  const [searchParams, setSearchParams] = useSearchParams()
  const { message, modal } = App.useApp()
  const [buildTemplateUpdateTargetId, setBuildTemplateUpdateTargetId] = useState('')
  const queryClient = useQueryClient()
  const permissionSnapshot = readableQueryData(permissionSnapshotQuery)?.data
  const canTriggerBuild = hasPermission(permissionSnapshot, 'delivery.builds.trigger')
  const canTriggerWorkflow = hasPermission(permissionSnapshot, 'delivery.workflows.trigger')
  const canTriggerRelease = hasPermission(permissionSnapshot, 'delivery.releases.trigger')
  const canApproveDelivery = hasPermission(
    permissionSnapshot,
    'delivery.application-environments.approve',
  )
  const canViewScopeGrants = hasPermission(permissionSnapshot, 'access.scope-grants.view')
  const canCreateService = hasPermission(permissionSnapshot, 'delivery.application-services.create')
  const canUpdateService = hasPermission(permissionSnapshot, 'delivery.application-services.update')
  const canDeleteService = hasPermission(permissionSnapshot, 'delivery.application-services.delete')
  const [serviceModalVisible, setServiceModalVisible] = useState(
    () => canCreateService && searchParams.get('serviceEditor') === 'open',
  )
  const [overviewApplicationId, setOverviewApplicationId] = useState<string>()
  const [serviceSettingsTab, setServiceSettingsTab] = useState('services')
  const serviceEditorReturnToSettings = useRef(false)
  const settingsContentRef = useRef<HTMLElement>(null)
  const settingsScrollTop = useRef(0)
  useEffect(() => {
    if (!serviceModalVisible && settingsContentRef.current)
      settingsContentRef.current.scrollTop = settingsScrollTop.current
  }, [serviceModalVisible])
  const serviceEditorCloseGuard = useRef<((proceed: () => void) => void) | null>(null)
  const restoringEditorHistory = useRef(false)
  const editorHistoryReady = useRef(false)
  useEffect(() => {
    if (!serviceModalVisible) {
      restoringEditorHistory.current = false
      editorHistoryReady.current = false
      return
    }
    if ((settingsKey && settingsKey !== 'application') || !searchParams.has('serviceEditor')) {
      if (!editorHistoryReady.current) return
      restoringEditorHistory.current = true
      navigate(1)
      return
    }
    editorHistoryReady.current = true
    if (restoringEditorHistory.current) {
      restoringEditorHistory.current = false
      serviceEditorCloseGuard.current?.(() => {
        setServiceModalVisible(false)
        setEditingService(null)
        navigate(-1)
      })
    }
  }, [serviceModalVisible, settingsKey, searchParams, navigate])

  const requestSettingsChange = (proceed: () => void) => {
    if (serviceModalVisible && serviceEditorCloseGuard.current) {
      if (document.querySelector('.ant-modal-confirm')) return
      serviceEditorCloseGuard.current(proceed)
    } else proceed()
  }
  const leaveServiceEditor = () => {
    setServiceModalVisible(false)
    setEditingService(null)
    if (!serviceEditorReturnToSettings.current) setActiveTab('services')
    else {
      const next = new URLSearchParams(searchParams)
      next.delete('serviceEditor')
      setSearchParams(next, { replace: true })
    }
  }
  const [editingService, setEditingService] = useState<ApplicationServiceComponent | null>(null)
  const [repositoryModalVisible, setRepositoryModalVisible] = useState(false)
  const [editingRepositoryId, setEditingRepositoryId] = useState('')
  const [repositoryBindingTarget, setRepositoryBindingTarget] = useState<number | null>(null)
  const [buildSourceModalVisible, setBuildSourceModalVisible] = useState(false)
  const [editingBuildSourceId, setEditingBuildSourceId] = useState('')
  const [buildSourceDraft, setBuildSourceDraft] = useState<BuildSourceFormValues | null>(null)
  const [buildSourceApplication, setBuildSourceApplication] = useState<DeliveryApplication | null>(
    null,
  )
  const [repositoryForm] = Form.useForm<RepositoryFormValues>()
  const [buildSourceForm] = Form.useForm<BuildSourceFormValues>()
  const bindingSettings = settingsKey === 'environment-bindings'
  const showOverview = Boolean(
    application && overviewApplicationId === applicationId && bindingSettings,
  )
  useEffect(() => {
    if (!bindingSettings) setOverviewApplicationId(undefined)
  }, [bindingSettings])
  const overviewQuery = useQuery(
    deliveryQueries.applications.runtime(applicationId ?? '', showOverview),
  )

  const applicationSettings = settingsKey === 'application'
  const detailQuery = useQuery(
    deliveryQueries.applications.detail(applicationId, bindingSettings || applicationSettings),
  )
  const serviceSettingsQuery = useQuery(
    deliveryQueries.applications.services(
      applicationId,
      serviceModalVisible || (applicationSettings && serviceSettingsTab === 'services'),
    ),
  )
  const serviceSettingsData = readableQueryData(serviceSettingsQuery)
  const serviceSettings = serviceSettingsData ?? []
  const repositoriesQuery = useQuery(
    deliveryQueries.repositories.list(
      { applicationId },

      applicationSettings || serviceModalVisible || buildSourceModalVisible,
    ),
  )
  const detail = detailQuery.isEnabled ? readableQueryData(detailQuery) : undefined
  const managementState = useApplicationCenterState({
    currentApplication: application,
    loadApplications: false,
    loadBindings: Boolean(application) && bindingSettings,

    loadWorkflowTemplates: bindingSettings,
    loadClusters: false,
  })
  const canManageRepositories = managementState.canUpdateApplication
  const productionIds = environments
    .filter((item) => item.isProduction)
    .map((item) => item.environmentId)
  const repositories = readableQueryData(repositoriesQuery) ?? []
  const bindings = detail?.bindings ?? []
  const fixedScopeGrantApplication = useMemo(
    () =>
      application
        ? {
            businessLineId: application.businessLineId || application.group || 'default',
            id: application.id,
            name: application.name,
          }
        : undefined,
    [application?.businessLineId, application?.group, application?.id, application?.name],
  )
  useEffect(() => {
    if (!applicationId || managementState.selectedApplicationId === applicationId) return
    managementState.setSelectedApplicationId(applicationId)
  }, [applicationId, managementState])

  const appConfigSubmitting = useRef(false)
  const createRepositoryOptions = deliveryMutations.repositories.create(queryClient)
  const closeRepositoryModal = () => {
    setRepositoryModalVisible(false)
    setEditingRepositoryId('')
    setRepositoryBindingTarget(null)
    repositoryForm.resetFields()
  }
  const createRepositoryMutation = useMutation({
    ...createRepositoryOptions,
    onSuccess: (result, variables, onMutateResult, context) => {
      void createRepositoryOptions.onSuccess?.(result, variables, onMutateResult, context)
      if (repositoryBindingTarget !== null) {
        buildSourceForm.setFieldValue(
          ['config', 'repositoryBindings', repositoryBindingTarget, 'repositoryId'],
          result.id,
        )
        buildSourceForm.setFieldValue(
          ['config', 'repositoryBindings', repositoryBindingTarget, 'defaultBranch'],
          result.defaultBranch,
        )
      }
      message.success('代码仓库已创建')
      closeRepositoryModal()
    },
    onError: (err: Error) => message.error(err.message),
  })
  const updateRepositoryOptions = deliveryMutations.repositories.update(queryClient)
  const updateRepositoryMutation = useMutation({
    ...updateRepositoryOptions,
    onSuccess: (result, variables, onMutateResult, context) => {
      void updateRepositoryOptions.onSuccess?.(result, variables, onMutateResult, context)
      message.success('代码仓库已更新')
      closeRepositoryModal()
    },
    onError: (err: Error) => message.error(err.message),
  })
  const deleteRepositoryOptions = deliveryMutations.repositories.delete(queryClient)
  const deleteRepositoryMutation = useMutation({
    ...deleteRepositoryOptions,
    onSuccess: (result, variables, onMutateResult, context) => {
      void deleteRepositoryOptions.onSuccess?.(result, variables, onMutateResult, context)
      message.success('代码仓库已删除')
    },
    onError: (err: Error) => message.error(err.message),
  })

  const openServiceModal = (service?: ApplicationServiceComponent) => {
    serviceEditorReturnToSettings.current = settingsKey === 'application'
    settingsScrollTop.current = settingsContentRef.current?.scrollTop ?? 0
    const nextService = service ?? null
    setEditingService(nextService)
    setServiceModalVisible(true)
    const next = new URLSearchParams(searchParams)
    next.set('tab', 'services')
    next.set('settings', 'application')
    next.set('serviceEditor', 'open')
    setSearchParams(next)
  }

  const openRepositoryModal = (repositoryId = '', bindingTarget: number | null = null) => {
    const repository = repositories.find((item) => item.id === repositoryId)
    setEditingRepositoryId(repositoryId)
    setRepositoryBindingTarget(bindingTarget)
    setRepositoryModalVisible(true)
    repositoryForm.setFieldsValue(
      repository
        ? { ...repository }
        : { provider: 'gitlab', protocol: 'https', defaultBranch: 'main' },
    )
  }

  const openBuildSourceModal = (source?: BuildSource, snapshot = application) => {
    if (!canManageRepositories) return
    const repositoryBindings = source
      ? buildRepositoryBindings(source)
      : repositories[0]
        ? [
            {
              repositoryId: repositories[0].id,
              checkoutPath: '.',
              defaultBranch: repositories[0].defaultBranch,
              allowCommitSelection: false,
              submodules: false,
            },
          ]
        : [
            {
              repositoryId: '',
              checkoutPath: '.',
              defaultBranch: 'main',
              allowCommitSelection: false,
              submodules: false,
            },
          ]
    setEditingBuildSourceId(source?.id ?? '')
    setBuildSourceApplication(snapshot ?? null)
    const draft: BuildSourceFormValues = source
      ? {
          ...source,
          config: { ...source.config, repositoryBindings },
        }
      : {
          name: '',
          type: 'repo_dockerfile',
          enabled: true,
          isDefault: !snapshot?.buildSources?.length,
          config: {
            repositoryId: repositories[0]?.id,
            repositoryBindings,
            contextDir: '.',
            dockerfilePath: 'Dockerfile',
            builderKind: 'docker',
          },
        }
    setBuildSourceDraft(draft)
    if (buildSourceModalVisible) {
      buildSourceForm.resetFields()
      buildSourceForm.setFieldsValue(draft)
    }
    setBuildSourceModalVisible(true)
  }

  const reloadBuildSource = useMutation({
    mutationFn: () => deliveryApi.applications.get(applicationId!),
    onSuccess: (latest) => {
      const source = latest.buildSources?.find((item) => item.id === editingBuildSourceId)
      if (editingBuildSourceId && !source) {
        message.error('该共享构建已被删除，请关闭编辑器后重新选择')
        return
      }
      openBuildSourceModal(source, latest)
      managementState.updateAppMutation.reset()
    },
    onError: (error: Error) => message.error(error.message),
  })
  const bindingSummaryById = useMemo(
    () =>
      Object.fromEntries(bindings.map((binding) => [binding.applicationEnvironmentId, binding])),
    [bindings],
  )
  const openBindingCreate = () => {
    managementState.setEditingBinding(null)
    managementState.bindingForm.resetFields()
    managementState.setBindingModalVisible(true)
  }
  const openBindingEdit = (binding: ApplicationEnvironment) => {
    managementState.setEditingBinding(binding)
    managementState.setBindingModalVisible(true)
  }
  const permissionRows = [
    { key: 'delivery.builds.trigger', label: '构建', enabled: canTriggerBuild },
    { key: 'delivery.workflows.trigger', label: '工作流', enabled: canTriggerWorkflow },
    { key: 'delivery.releases.trigger', label: '发布', enabled: canTriggerRelease },
    {
      key: 'delivery.application-environments.approve',
      label: '审批',
      enabled: canApproveDelivery,
    },
    { key: 'delivery.application-services.create', label: '新建服务', enabled: canCreateService },
    { key: 'delivery.application-services.update', label: '修改服务', enabled: canUpdateService },
    { key: 'delivery.application-services.delete', label: '删除服务', enabled: canDeleteService },
  ]
  const overviewRuntime = showOverview ? readableQueryData(overviewQuery) : undefined
  const overviewEnvironments = overviewRuntime?.environments ?? []
  const attentionEnvironments = overviewEnvironments.filter((environment) =>
    ['danger', 'warning'].includes(environmentRuntimeStatus(environment).tone),
  )
  const environmentOverviewContents = (
    <div className="soha-application-overview">
      <div className="soha-overview-metric-grid">
        <OverviewMetricCard
          label="服务"
          value={servicesQuery.isError ? '不可用' : services.length}
          loading={servicesQuery.isLoading}
          helper="应用中的服务定义"
        />
        <OverviewMetricCard
          label="环境"
          value={environmentQuery.isError ? '不可用' : environments.length}
          loading={environmentQuery.isPending}
          helper="可访问的应用环境"
        />
        <OverviewMetricCard
          label="运行需关注"
          value={overviewQuery.isError ? '不可用' : attentionEnvironments.length}
          loading={overviewQuery.isPending}
          tone={attentionEnvironments.length ? 'warning' : 'default'}
          helper="异常或部分就绪的环境"
        />
        <OverviewMetricCard
          label="最新版本包"
          value={detailQuery.isError ? '不可用' : detail?.latestBundle?.version || '—'}
          loading={detailQuery.isLoading}
          helper={
            detail?.latestBundle ? formatDateTime(detail.latestBundle.createdAt) : '尚无版本包记录'
          }
        />
      </div>
      <Card
        title="环境与版本"
        extra={
          <Button type="link" onClick={() => setActiveTab('services')}>
            查看环境
          </Button>
        }
      >
        {overviewQuery.isPending ? (
          <ManagementState bordered={false} compact kind="loading" title="正在加载运行态" />
        ) : !overviewRuntime && overviewQuery.isError ? (
          <ManagementState
            bordered={false}
            compact
            kind={queryAccessDenied(overviewQuery) ? 'no-permission' : 'error'}
            title="运行态加载失败"
            description="应用基础信息仍可使用，可重试获取环境与服务状态。"
            actions={
              queryAccessDenied(overviewQuery) ? undefined : (
                <Button onClick={() => void overviewQuery.refetch()}>重试运行态</Button>
              )
            }
          />
        ) : (
          <DeliveryTable
            rowKey="applicationEnvironmentId"
            pagination={false}
            enableDensity={false}
            showColumnSettings={false}
            dataSource={overviewEnvironments}
            empty={
              <ManagementState
                compact
                bordered={false}
                kind="not-configured"
                title="暂无应用环境"
                description="在环境配置中接入测试、预发或生产环境。"
              />
            }
            columns={[
              {
                title: '环境',
                key: 'name',
                render: (_: unknown, environment: ApplicationRuntimeEnvironment) => (
                  <Link
                    to={applicationWorkspacePath(
                      application.id,
                      'services',
                      environment.applicationEnvironmentId,
                    )}
                  >
                    {environment.environmentName ||
                      environment.environmentKey ||
                      environment.environmentId}
                  </Link>
                ),
              },
              {
                title: '运行状态',
                key: 'health',
                render: (_: unknown, environment: ApplicationRuntimeEnvironment) => {
                  const status = environmentRuntimeStatus(environment)
                  return <StatusTag value={status.value} label={status.label} />
                },
              },
              {
                title: '运行实例',
                key: 'count',
                render: (_: unknown, environment: ApplicationRuntimeEnvironment) =>
                  environment.status === 'unavailable'
                    ? '不可用'
                    : (environment.workloads ?? []).length,
              },
              {
                title: '最近版本包',
                key: 'version',
                render: (_: unknown, environment: ApplicationRuntimeEnvironment) =>
                  bindingSummaryById[environment.applicationEnvironmentId]?.latestBundle?.version ||
                  '—',
              },
              {
                title: '最近交付',
                key: 'delivery',
                render: (_: unknown, environment: ApplicationRuntimeEnvironment) => {
                  const binding = bindingSummaryById[environment.applicationEnvironmentId]
                  const status = summarizeBindingStatus(binding)
                  return (
                    <StatusTag
                      value={status}
                      label={status === 'unknown' ? '尚无记录' : undefined}
                    />
                  )
                },
              },
              {
                ...tableColumnPresets.action,
                title: '操作',
                key: 'actions',
                render: (_: unknown, environment: ApplicationRuntimeEnvironment) => (
                  <TableRowActionMenu
                    targetLabel={
                      environment.environmentName ||
                      environment.environmentKey ||
                      environment.applicationEnvironmentId
                    }
                    items={[
                      {
                        key: 'verify',
                        label: '测试验证',
                        icon: <AnimatedIcon name="arrow-right" />,
                        onClick: () =>
                          setActiveTab('verification', environment.applicationEnvironmentId),
                      },
                    ]}
                  />
                ),
              },
            ]}
          />
        )}
      </Card>
    </div>
  )
  const applicationEnvironmentOverview = (
    <details
      className="soha-application-inline-disclosure"
      onToggle={(event) =>
        setOverviewApplicationId(event.currentTarget.open ? application.id : undefined)
      }
    >
      <summary>查看环境运行概览</summary>
      {showOverview ? environmentOverviewContents : null}
    </details>
  )

  const handledRequest = useRef<SettingsRequest>()
  useEffect(() => {
    if (!request || handledRequest.current === request) return
    handledRequest.current = request
    if (request.kind === 'service') {
      if (request.service ? canUpdateService : canCreateService) openServiceModal(request.service)
    } else if (
      request.binding ? managementState.canUpdateBinding : managementState.canCreateBinding
    ) {
      if (request.binding) openBindingEdit(request.binding)
      else openBindingCreate()
    }
    consumeRequest(request)
  }, [request, consumeRequest])

  function renderSettingsSection() {
    switch (settingsKey || 'application') {
      case 'application':
        return (
          <Tabs
            className="soha-application-service-settings-tabs"
            activeKey={serviceSettingsTab}
            onChange={setServiceSettingsTab}
            items={[
              {
                key: 'services',
                label: '服务组件',
                children: (
                  <section className="soha-application-settings-summary soha-application-service-config-section">
                    <div className="soha-service-settings-toolbar">
                      {canCreateService ? (
                        <Button
                          type="primary"
                          icon={<AnimatedIcon name="plus" />}
                          onClick={() => openServiceModal()}
                        >
                          新建服务
                        </Button>
                      ) : null}
                    </div>
                    <ReadFeedback query={serviceSettingsQuery} label="服务档案" />
                    {serviceSettings.length > 0 ? (
                      <ul className="soha-service-settings-list" aria-label="服务配置列表">
                        {serviceSettings.map((service) => {
                          const repository = repositories.find(
                            (item) => item.id === service.repositoryId,
                          )
                          const buildSource = application.buildSources?.find(
                            (item) => item.id === service.buildSourceId,
                          )
                          const targets = bindings
                            .flatMap((binding) => binding.targets ?? [])
                            .filter((target) => target.metadata?.serviceId === service.id)
                          const helm = targets.find((target) => target.helm)
                          const source = targets.find(
                            (target) => target.metadata?.importSource === 'kubernetes',
                          )
                          const summary = helm
                            ? `Helm · ${helm.helm?.source.chart || helm.workloadName}`
                            : source
                              ? `${source.workloadKind} / ${source.workloadName} · ${source.namespace || '集群范围'}`
                              : [
                                  repository?.name || service.repositoryPath,
                                  buildSource?.name,
                                  service.containers?.[0]?.imageRepository,
                                ]
                                  .filter(Boolean)
                                  .join(' · ') || '尚未配置来源'
                          return (
                            <li key={service.id}>
                              <div className="soha-service-settings-list__identity">
                                <div>
                                  <Text strong>{service.name}</Text>
                                  <MetadataTag label={serviceKindLabel(service.serviceKind)} />
                                  <StatusTag value={service.enabled ? 'enabled' : 'disabled'} />
                                </div>
                                <Text type="secondary" title={summary}>
                                  {summary}
                                </Text>
                              </div>
                              <Space size={2}>
                                {canUpdateService ? (
                                  <ManagementIconButton
                                    aria-label={`编辑服务 ${service.name}`}
                                    icon={<AnimatedIcon name="pencil" />}
                                    size="small"
                                    tooltip="编辑服务"
                                    onClick={() => openServiceModal(service)}
                                  />
                                ) : null}
                                <ManagementIconButton
                                  aria-label={`查看服务 ${service.name}`}
                                  icon={<AnimatedIcon name="arrow-right" />}
                                  size="small"
                                  tooltip="查看服务"
                                  onClick={() => setFocusedService(service.id)}
                                />
                              </Space>
                            </li>
                          )
                        })}
                      </ul>
                    ) : serviceSettingsQuery.isSuccess ? (
                      <ManagementState
                        bordered={false}
                        compact
                        kind="not-configured"
                        description="尚未配置服务。"
                      />
                    ) : null}
                  </section>
                ),
              },
              {
                key: 'repositories',
                label: '代码仓库',
                children: (
                  <DeliveryTable
                    title="共享代码仓库"
                    actions={
                      canManageRepositories ? (
                        <Button
                          type="primary"
                          icon={<AnimatedIcon name="plus" />}
                          onClick={() => openRepositoryModal()}
                        >
                          添加仓库
                        </Button>
                      ) : null
                    }
                    rowKey="id"
                    pagination={false}
                    dataSource={repositories}
                    loading={repositoriesQuery.isLoading}
                    columns={[
                      {
                        title: '名称',
                        dataIndex: 'name',
                        render: (name: string, record: DeliveryRepository) =>
                          canManageRepositories ? (
                            <Button
                              type="link"
                              style={{ padding: 0, height: 'auto', fontWeight: 600 }}
                              onClick={() => openRepositoryModal(record.id)}
                            >
                              {name}
                            </Button>
                          ) : (
                            <strong>{name}</strong>
                          ),
                      },
                      {
                        title: '提供方',
                        dataIndex: 'provider',
                        render: (value: string) => <MetadataTag label={value} />,
                      },
                      { title: '路径', dataIndex: 'path' },
                      { title: '默认分支', dataIndex: 'defaultBranch' },
                      { title: '协议', dataIndex: 'protocol' },
                      ...(canManageRepositories
                        ? [
                            {
                              ...tableColumnPresets.action,
                              title: '操作',
                              key: 'actions',
                              dataIndex: 'id',
                              render: (id: string, record: DeliveryRepository) => (
                                <TableRowActionMenu
                                  targetLabel={record.name}
                                  items={[
                                    {
                                      key: 'edit',
                                      label: '编辑代码仓库',
                                      icon: <AnimatedIcon name="pencil" />,
                                      onClick: () => openRepositoryModal(id),
                                    },
                                    { type: 'divider' },
                                    {
                                      key: 'delete',
                                      label: '删除代码仓库',
                                      icon: <AnimatedIcon name="trash-2" />,
                                      danger: true,
                                      onClick: () => {
                                        modal.confirm({
                                          title: '确认删除该代码仓库？',
                                          content: `代码仓库：${record.name}`,
                                          okText: '确认删除',
                                          okButtonProps: { danger: true },
                                          onOk: () => deleteRepositoryMutation.mutate(id),
                                        })
                                      },
                                    },
                                  ]}
                                />
                              ),
                            },
                          ]
                        : []),
                    ]}
                  />
                ),
              },
              {
                key: 'builds',
                label: '构建定义',
                children: (
                  <>
                    <DeliveryTable
                      title="共享构建定义"
                      actions={
                        managementState.canUpdateApplication ? (
                          <Button
                            type="primary"
                            icon={<AnimatedIcon name="plus" />}
                            onClick={() => openBuildSourceModal()}
                          >
                            添加构建
                          </Button>
                        ) : null
                      }
                      rowKey="id"
                      pagination={false}
                      dataSource={application.buildSources ?? []}
                      columns={[
                        {
                          title: '名称',
                          dataIndex: 'name',
                          render: (name: string, record: BuildSource) =>
                            managementState.canUpdateApplication ? (
                              <Button
                                type="link"
                                style={{ padding: 0, height: 'auto', fontWeight: 600 }}
                                onClick={() => openBuildSourceModal(record)}
                              >
                                {name}
                              </Button>
                            ) : (
                              <strong>{name}</strong>
                            ),
                        },
                        {
                          title: '类型',
                          dataIndex: 'type',
                          render: (_: unknown, record: BuildSource) => (
                            <MetadataTag label={summarizeBuildSource(record)} />
                          ),
                        },
                        {
                          title: '镜像',
                          dataIndex: 'buildImage',
                          render: (value: string) => value || '-',
                        },
                        {
                          title: '默认 Tag',
                          dataIndex: 'defaultTag',
                          render: (value: string) => value || '-',
                        },
                        {
                          title: '默认',
                          dataIndex: 'isDefault',
                          render: (value: boolean) => (
                            <StatusTag value={value ? 'enabled' : 'disabled'} />
                          ),
                        },
                        {
                          title: '启用',
                          dataIndex: 'enabled',
                          render: (value: boolean) => (
                            <StatusTag value={value ? 'enabled' : 'disabled'} />
                          ),
                        },
                        ...(managementState.canUpdateApplication
                          ? [
                              {
                                ...tableColumnPresets.action,
                                title: '操作',
                                key: 'actions',
                                dataIndex: 'id',
                                render: (id: string, record: BuildSource) => {
                                  const buildLocked =
                                    managementState.updateAppMutation.isPending ||
                                    writeOutcomeUnknown(managementState.updateAppMutation.error)
                                  const templateId =
                                    record.type === 'platform_build_template' &&
                                    typeof record.config?.buildTemplateId === 'string'
                                      ? record.config.buildTemplateId
                                      : ''
                                  return (
                                    <TableRowActionMenu
                                      targetLabel={record.name}
                                      items={[
                                        templateId
                                          ? {
                                              key: 'adopt-template',
                                              label: '采用构建模板版本',
                                              icon: <AnimatedIcon name="diff" />,
                                              onClick: () =>
                                                setBuildTemplateUpdateTargetId(templateId),
                                            }
                                          : null,
                                        {
                                          key: 'edit',
                                          label: '编辑构建源',
                                          icon: <AnimatedIcon name="pencil" />,
                                          onClick: () => openBuildSourceModal(record),
                                        },
                                        { type: 'divider' },
                                        {
                                          key: 'delete',
                                          label: '删除构建源',
                                          icon: <AnimatedIcon name="trash-2" />,
                                          danger: true,
                                          disabled: buildLocked,
                                          onClick: () => {
                                            modal.confirm({
                                              title: '确认删除该构建源？',
                                              content: `构建源：${record.name}`,
                                              okText: '确认删除',
                                              okButtonProps: { danger: true },
                                              onOk: () => {
                                                if (
                                                  managementState.updateAppMutation.isPending ||
                                                  writeOutcomeUnknown(
                                                    managementState.updateAppMutation.error,
                                                  )
                                                )
                                                  return
                                                managementState.updateAppMutation.mutate({
                                                  id: application.id,
                                                  payload: {
                                                    ...application,
                                                    buildSources: (
                                                      application.buildSources ?? []
                                                    ).filter((item) => item.id !== id),
                                                  },
                                                })
                                              },
                                            })
                                          },
                                        },
                                      ]}
                                    />
                                  )
                                },
                              },
                            ]
                          : []),
                      ]}
                    />
                    <TemplateUpdateEntry
                      kind="build"
                      templateId={buildTemplateUpdateTargetId}
                      applicationId={application.id}
                      hideTrigger
                      open={Boolean(buildTemplateUpdateTargetId)}
                      onOpenChange={(next) => {
                        if (!next) setBuildTemplateUpdateTargetId('')
                      }}
                      label="采用构建模板版本"
                    />
                  </>
                ),
              },
            ]}
          />
        )
      case 'environment-bindings':
        return (
          <div className="soha-application-pane">
            <Card
              className="soha-management-panel-card"
              title="环境绑定"
              loading={managementState.bindingsQuery.isLoading}
              extra={
                <Space>
                  <ManagementRefreshButton
                    aria-label="刷新环境绑定"
                    tooltip="刷新"
                    loading={managementState.bindingsQuery.isFetching}
                    onClick={() => void managementState.bindingsQuery.refetch()}
                  />
                  {managementState.canCreateBinding ? (
                    <Button type="primary" icon={<AnimatedIcon name="plus" />} onClick={openBindingCreate}>
                      新增环境
                    </Button>
                  ) : null}
                </Space>
              }
            >
              {managementState.filteredBindings.length > 0 ? (
                <div
                  className="soha-application-long-card-list soha-application-environment-binding-list"
                  role="list"
                >
                  {managementState.filteredBindings.map((record) => (
                    <Card
                      key={record.id}
                      size="small"
                      role="listitem"
                      className="soha-application-long-card"
                      title={
                        <Space size={6} wrap>
                          <strong>{record.environmentKey || record.environmentId}</strong>
                          <StatusTag
                            value={summarizeBindingStatus(bindingSummaryById[record.id])}
                          />
                        </Space>
                      }
                      extra={
                        <Space size={4}>
                          <ManagementIconButton
                            aria-label="查看运行态"
                            icon={<AnimatedIcon name="arrow-right" />}
                            size="small"
                            tooltip="运行态"
                            onClick={() => setActiveTab('services', record.id)}
                          />
                          {managementState.canUpdateBinding ? (
                            <ManagementIconButton
                              aria-label="编辑绑定"
                              icon={<AnimatedIcon name="pencil" />}
                              size="small"
                              tooltip="编辑"
                              onClick={() => openBindingEdit(record)}
                            />
                          ) : null}
                          {managementState.canDeleteBinding ? (
                            <Popconfirm
                              title={
                                productionIds.includes(record.environmentId)
                                  ? '确认删除生产环境绑定？'
                                  : '确认删除绑定？'
                              }
                              description={`环境：${record.alias || record.environmentKey || record.environmentId} · 目标：${(record.targets ?? []).map((target) => `${target.clusterId}/${target.namespace}`).join('、') || '-'}`}
                              okText={
                                productionIds.includes(record.environmentId)
                                  ? '删除生产绑定'
                                  : '删除绑定'
                              }
                              onConfirm={() =>
                                managementState.deleteBindingMutation.mutate(record.id)
                              }
                              placement="topRight"
                            >
                              <ManagementIconButton
                                aria-label="删除绑定"
                                danger
                                icon={<AnimatedIcon name="trash-2" />}
                                size="small"
                                tooltip="删除"
                              />
                            </Popconfirm>
                          ) : null}
                        </Space>
                      }
                    >
                      <Descriptions
                        size="small"
                        column={{ xs: 1, sm: 2, lg: 4 }}
                        items={[
                          {
                            key: 'buildSource',
                            label: '构建来源',
                            children: record.buildPolicy?.sourceId || '-',
                          },
                          {
                            key: 'workflow',
                            label: '发布流程模板',
                            children: (
                              <Space orientation="vertical">
                                <span>
                                  {managementState.workflowTemplateMap[
                                    record.workflowTemplateId || ''
                                  ]?.name ||
                                    record.workflowTemplateId ||
                                    '-'}
                                </span>
                                {record.workflowTemplateId &&
                                !managementState.workflowTemplateMap[
                                  record.workflowTemplateId
                                ]?.category?.startsWith('application:') ? (
                                  <TemplateUpdateEntry
                                    kind="workflow"
                                    templateId={record.workflowTemplateId}
                                    applicationId={application.id}
                                    environmentId={record.id}
                                    label="采用流程模板版本"
                                  />
                                ) : null}
                              </Space>
                            ),
                          },
                          {
                            key: 'targets',
                            label: '发布目标',
                            children: renderBindingTargets(record.targets),
                          },
                          {
                            key: 'selector',
                            label: '资源选择器',
                            children: renderSelectorLabels(record.resourceSelector),
                          },
                          {
                            key: 'workflowHealth',
                            label: '模板健康',
                            children: renderEnvironmentBindingWorkflowHealth(
                              record,
                              bindingSummaryById[record.id],
                              managementState.workflowTemplateMap,
                            ),
                          },
                        ]}
                      />
                    </Card>
                  ))}
                </div>
              ) : (
                <ManagementState
                  bordered={false}
                  compact
                  kind="not-configured"
                  description="尚未绑定交付环境"
                />
              )}
            </Card>
            <DeliveryTable
              title="部署与审批"
              rowKey="applicationEnvironmentId"
              pagination={false}
              dataSource={bindings}
              columns={[
                {
                  title: '环境',
                  dataIndex: 'environmentId',
                  render: (_: string, record: DeliveryApplicationBindingSummary) =>
                    record.environmentName || record.environmentKey || record.environmentId,
                },

                {
                  title: '动作',
                  dataIndex: 'actionKind',
                  render: (value?: string) => value || 'deploy',
                },
                {
                  title: '审批',
                  dataIndex: 'requiresApproval',
                  render: (value: boolean) => (
                    <StatusTag
                      value={value ? 'warning' : 'default'}
                      label={value ? '需要' : '无需'}
                    />
                  ),
                },
                {
                  title: '发布目标',
                  dataIndex: 'targetCount',
                  render: (_: number, record: DeliveryApplicationBindingSummary) =>
                    record.targetCount || record.targets?.length || 0,
                },
                {
                  title: '工作流',
                  dataIndex: 'workflowTemplateName',
                  render: (_: string, record: DeliveryApplicationBindingSummary) =>
                    record.workflowTemplate?.name || record.workflowTemplateName || '-',
                },
              ]}
            />
            {applicationEnvironmentOverview}
          </div>
        )
      case 'permissions':
        return (
          <div className="soha-application-runtime-settings-grid">
            {canViewScopeGrants ? (
              <ScopeGrantManager
                fixedApplication={fixedScopeGrantApplication}
                inline
                visible={settingsKey === 'permissions'}
                title="应用环境授权记录"
              />
            ) : (
              <Card
                className="soha-management-panel-card soha-application-settings-summary"
                title="应用环境授权"
              >
                <ManagementState
                  bordered={false}
                  compact
                  kind="no-permission"
                  description="当前账号没有查看应用额外授权的权限。"
                />
              </Card>
            )}
            <details className="soha-application-inline-disclosure">
              <summary>查看我的权限</summary>
              <Descriptions
                column={1}
                items={[
                  {
                    key: 'app',
                    label: '应用',
                    children: `${application.name} / ${application.key}`,
                  },
                  {
                    key: 'scope',
                    label: '范围',
                    children:
                      environments
                        .map((binding) => binding.environmentKey || binding.environmentId)
                        .filter(Boolean)
                        .join(', ') || 'default',
                  },
                  {
                    key: 'permissions',
                    label: '可执行操作',
                    children: (
                      <Space wrap>
                        {permissionRows.map((item) => (
                          <StatusTag
                            key={item.key}
                            value={item.enabled ? 'success' : 'error'}
                            label={`${item.label}: ${item.enabled ? '允许' : '无权限'}`}
                          />
                        ))}
                      </Space>
                    ),
                  },
                ]}
              />
            </details>
          </div>
        )
      case 'resources':
        return <ManifestLibraryWorkspace applicationId={applicationId} services={services} />
      default:
        return null
    }
  }
  return (
    <>
      {!buildSourceModalVisible && !managementState.appModalVisible ? (
        <MutationFeedback
          operations={[
            {
              mutation: managementState.updateAppMutation,
              label: '更新构建配置',
              target: managementState.updateAppMutation.variables?.id,
            },
          ]}
        />
      ) : null}
      <ReadFeedback query={detailQuery} label="应用配置" />

      <SplitInspector
        width={440}
        defaultWide
        destroyOnHidden
        title={
          <div className="soha-settings-drawer-title">
            {serviceModalVisible ? (
              <Button
                type="text"
                icon={<AnimatedIcon name="arrow-left" />}
                aria-label="返回服务与构建"
                onClick={() =>
                  requestSettingsChange(() => {
                    setServiceModalVisible(false)
                    setEditingService(null)
                    const next = new URLSearchParams(searchParams)
                    next.delete('serviceEditor')
                    setSearchParams(next, { replace: true })
                  })
                }
              />
            ) : null}
            <strong>
              {serviceModalVisible ? (editingService ? '编辑服务' : '添加服务') : settingsLabel}
            </strong>
            <Text type="secondary" ellipsis title={application.name}>
              {application.name}
            </Text>
          </div>
        }
        open={Boolean(settingsKey) || serviceModalVisible}
        dataTestId="delivery-app-settings-inspector"
        onClose={() =>
          requestSettingsChange(() => {
            setServiceModalVisible(false)
            setEditingService(null)
            setActiveTab('services')
          })
        }
      >
        <div
          className={
            serviceModalVisible
              ? 'soha-application-settings is-editing-service'
              : 'soha-application-settings'
          }
        >
          <nav
            className="soha-application-settings__navigation"
            hidden={serviceModalVisible}
            aria-label={localeText(localeCode, '设置分区', 'Settings sections')}
          >
            {APPLICATION_SETTINGS_NAV_ITEMS.map((item) => (
              <button
                key={item.key}
                id={`application-settings-${item.key}`}
                type="button"
                aria-current={settingsKey === item.key ? 'page' : undefined}
                aria-controls="application-settings-content"
                onClick={() =>
                  requestSettingsChange(() => {
                    setServiceModalVisible(false)
                    setEditingService(null)
                    const next = new URLSearchParams(searchParams)
                    next.set('settings', item.key)
                    setSearchParams(next, { replace: true })
                  })
                }
              >
                {localeText(localeCode, item.label, item.labelEn)}
              </button>
            ))}
          </nav>
          <section
            ref={settingsContentRef}
            key={serviceModalVisible ? 'application' : settingsKey}
            id="application-settings-content"
            className="soha-application-settings__content"
            aria-label={
              serviceModalVisible ? (editingService ? '编辑服务' : '添加服务') : undefined
            }
            aria-labelledby={
              serviceModalVisible ? undefined : `application-settings-${settingsKey}`
            }
          >
            <Suspense fallback={<ManagementState kind="loading" title="正在加载设置" />}>
              {serviceModalVisible && !serviceSettingsData ? (
                serviceSettingsQuery.isPending ? (
                  <ManagementState kind="loading" title="正在加载服务档案" />
                ) : (
                  <ReadFeedback query={serviceSettingsQuery} label="服务档案" />
                )
              ) : serviceModalVisible ? (
                <ServiceEditor
                  application={application}
                  service={editingService}
                  services={serviceSettings}
                  repositories={repositories}
                  canManageBuild={canManageRepositories}
                  closeGuardRef={serviceEditorCloseGuard}
                  onCancel={leaveServiceEditor}
                  onSaved={(id) => {
                    setServiceModalVisible(false)
                    setEditingService(null)
                    setFocusedService(id, 'pods')
                  }}
                />
              ) : (
                renderSettingsSection()
              )}
            </Suspense>
          </section>
        </div>
      </SplitInspector>
      <Modal
        title={
          editingRepositoryId
            ? '编辑代码仓库'
            : repositoryBindingTarget !== null
              ? '从代码源接入仓库'
              : '添加代码仓库'
        }
        open={repositoryModalVisible}
        footer={null}
        destroyOnHidden
        width={720}
        onCancel={() => {
          closeRepositoryModal()
        }}
        style={viewportModalStyle}
        styles={operationModalStyles}
      >
        <Form
          form={repositoryForm}
          layout="vertical"
          onFinish={(values) => {
            const payload = {
              ...values,
              applicationIds: [applicationId],
              gitlabProjectId: values.provider === 'gitlab' ? values.gitlabProjectId : undefined,
            }
            if (editingRepositoryId)
              updateRepositoryMutation.mutate({ id: editingRepositoryId, payload })
            else createRepositoryMutation.mutate(payload)
          }}
        >
          <RepositoryFields form={repositoryForm} active={repositoryModalVisible} />
          <div className="soha-form-actions">
            <Button onClick={closeRepositoryModal}>取消</Button>
            <Button
              htmlType="submit"
              type="primary"
              loading={createRepositoryMutation.isPending || updateRepositoryMutation.isPending}
            >
              保存
            </Button>
          </div>
        </Form>
      </Modal>
      <Modal
        title={editingBuildSourceId ? '编辑构建' : '添加构建'}
        open={buildSourceModalVisible}
        footer={
          <Space size={8}>
            <Button onClick={() => setBuildSourceModalVisible(false)}>取消</Button>
            <Button
              onClick={() => buildSourceForm.submit()}
              type="primary"
              disabled={writeOutcomeUnknown(managementState.updateAppMutation.error)}
              loading={managementState.updateAppMutation.isPending}
            >
              保存
            </Button>
          </Space>
        }
        centered
        className="soha-build-config-modal"
        classNames={{
          container: 'soha-build-config-modal__container',
          body: 'soha-build-config-modal__body',
          header: 'soha-build-config-modal__header',
          footer: 'soha-build-config-modal__footer',
        }}
        destroyOnHidden
        width={920}
        onCancel={() => {
          setBuildSourceModalVisible(false)
          setEditingBuildSourceId('')
          setBuildSourceDraft(null)
          buildSourceForm.resetFields()
        }}
        style={viewportModalStyle}
        styles={operationModalStyles}
      >
        <MutationFeedback
          operations={[
            {
              mutation: managementState.updateAppMutation,
              label: '保存构建配置',
              target: managementState.updateAppMutation.variables?.id,
            },
          ]}
        />
        <Form
          form={buildSourceForm}
          layout="vertical"
          initialValues={buildSourceDraft ?? undefined}
          onFinish={() => {
            if (
              appConfigSubmitting.current ||
              managementState.updateAppMutation.isPending ||
              writeOutcomeUnknown(managementState.updateAppMutation.error)
            )
              return
            appConfigSubmitting.current = true
            const values = buildSourceForm.getFieldsValue(true) as BuildSourceFormValues
            const snapshot = buildSourceApplication ?? application
            const sources = [...(snapshot.buildSources ?? [])]
            const repositoryBindings = buildRepositoryBindings(values)
            const source = {
              ...values,
              id: editingBuildSourceId || `source-${Date.now()}`,
              config: {
                ...values.config,
                repositoryId: repositoryBindings[0]?.repositoryId,
                repositoryBindings,
              },
            }
            const normalized = (
              source.isDefault ? sources.map((item) => ({ ...item, isDefault: false })) : sources
            )
              .filter((item) => item.id !== source.id)
              .concat(source as BuildSource)
            managementState.updateAppMutation.mutate(
              {
                id: application.id,
                payload: {
                  ...snapshot,
                  expectedVersion: snapshot.version,
                  buildSources: normalized,
                },
              },
              {
                onSettled: () => {
                  appConfigSubmitting.current = false
                },
                onSuccess: () => {
                  setBuildSourceModalVisible(false)
                  setEditingBuildSourceId('')
                  setBuildSourceDraft(null)
                  buildSourceForm.resetFields()
                },
              },
            )
          }}
        >
          {isApiError(managementState.updateAppMutation.error) &&
          (managementState.updateAppMutation.error.status === 409 ||
            writeOutcomeUnknown(managementState.updateAppMutation.error)) ? (
            <ContextFeedback
              type="warning"
              title={
                writeOutcomeUnknown(managementState.updateAppMutation.error)
                  ? '保存结果待核对'
                  : '应用配置已被其他人更新'
              }
              description="当前草稿已保留。重新加载会放弃本次修改并载入最新配置。"
              action={
                <Button
                  loading={reloadBuildSource.isPending}
                  onClick={() => reloadBuildSource.mutate()}
                >
                  重新加载构建
                </Button>
              }
            />
          ) : null}
          <BuildSourceFields
            applicationId={applicationId}
            form={buildSourceForm}
            repositories={repositories}
            repositoriesLoading={repositoriesQuery.isFetching}
            onConnectRepository={(index) => openRepositoryModal('', index)}
          />
        </Form>
      </Modal>
      <ApplicationCenterModals state={managementState} />
    </>
  )
}
