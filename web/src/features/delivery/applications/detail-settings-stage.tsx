import { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { App, Button, Card, Descriptions, Form, Popconfirm, Space, Typography } from 'antd'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { AnimatedIcon } from '@/components/animated-icon'
import {
  ManagementIconButton,
  ManagementRefreshButton,
  ManagementState,
} from '@/components/management-list'
import { MutationFeedback, ReadFeedback } from '@/components/request-feedback'
import { SplitInspector } from '@/components/split-card-drawer'
import { StatusTag } from '@/components/status-tag'
import { hasPermission } from '@/features/auth'
import { localeText, useI18n } from '@/i18n'
import { readableQueryData } from '@/utils/query-feedback'
import { useApplicationCenterState } from '../application-center-model'
import { deliveryApi } from '../api'
import { DeliveryTable } from '../delivery-table'
import { deliveryMutations } from '../mutations'
import { deliveryQueries } from '../queries'
import { buildSourceRepositoryBindings as buildRepositoryBindings } from '../service-setup'
import { TemplateUpdateEntry } from '../template-updates/entry'
import type {
  ApplicationEnvironment,
  ApplicationServiceComponent,
  BuildSource,
  DeliveryApplication,
  DeliveryApplicationBindingSummary,
} from '../types'
import { APPLICATION_SETTINGS_NAV_ITEMS } from './workspace-navigation'
import type { ApplicationWorkspaceDetailProps } from './workspace-shell'
import {
  renderBindingTargets,
  renderEnvironmentBindingWorkflowHealth,
  renderSelectorLabels,
  summarizeBindingStatus,
  type BuildSourceFormValues,
  type RepositoryFormValues,
} from './settings-stage/settings-helpers'
import { ApplicationOverviewPanel } from './settings-stage/application-overview-panel'
import { ApplicationServicesConfigPanel } from './settings-stage/application-services-config-panel'
import { SettingsModals } from './settings-stage/settings-modals'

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
    setEditingService(service ?? null)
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

  const closeBuildSourceModal = () => {
    setBuildSourceModalVisible(false)
    setEditingBuildSourceId('')
    setBuildSourceDraft(null)
    buildSourceForm.resetFields()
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
          <ApplicationServicesConfigPanel
            application={application}
            serviceSettingsTab={serviceSettingsTab}
            onChangeServiceSettingsTab={setServiceSettingsTab}
            serviceSettings={serviceSettings}
            serviceSettingsQuery={serviceSettingsQuery}
            repositories={repositories}
            repositoriesQuery={repositoriesQuery}
            bindings={bindings}
            canCreateService={canCreateService}
            canUpdateService={canUpdateService}
            canManageRepositories={canManageRepositories}
            canUpdateApplication={managementState.canUpdateApplication}
            updateAppMutation={managementState.updateAppMutation}
            deleteRepositoryMutation={deleteRepositoryMutation}
            modal={modal}
            buildTemplateUpdateTargetId={buildTemplateUpdateTargetId}
            onChangeBuildTemplateUpdateTargetId={setBuildTemplateUpdateTargetId}
            onOpenServiceModal={openServiceModal}
            onFocusService={setFocusedService}
            onOpenRepositoryModal={openRepositoryModal}
            onOpenBuildSourceModal={(source) => openBuildSourceModal(source)}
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
                    <Button
                      type="primary"
                      icon={<AnimatedIcon name="plus" />}
                      onClick={openBindingCreate}
                    >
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
            <ApplicationOverviewPanel
              application={application}
              showOverview={showOverview}
              onToggleOverview={(open) => setOverviewApplicationId(open ? application.id : undefined)}
              services={services}
              servicesQuery={servicesQuery}
              environments={environments}
              environmentQuery={environmentQuery}
              overviewQuery={overviewQuery}
              detail={detail}
              detailQuery={detailQuery}
              bindingSummaryById={bindingSummaryById}
              onSetActiveTab={setActiveTab}
            />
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
      <SettingsModals
        applicationId={applicationId}
        application={application}
        repositories={repositories}
        repositoriesLoading={repositoriesQuery.isFetching}
        managementState={managementState}
        repositoryModalVisible={repositoryModalVisible}
        editingRepositoryId={editingRepositoryId}
        repositoryBindingTarget={repositoryBindingTarget}
        repositoryForm={repositoryForm}
        createRepositoryMutation={createRepositoryMutation}
        updateRepositoryMutation={updateRepositoryMutation}
        onCloseRepositoryModal={closeRepositoryModal}
        onOpenRepositoryModal={openRepositoryModal}
        buildSourceModalVisible={buildSourceModalVisible}
        editingBuildSourceId={editingBuildSourceId}
        buildSourceDraft={buildSourceDraft}
        buildSourceApplication={buildSourceApplication}
        buildSourceForm={buildSourceForm}
        appConfigSubmitting={appConfigSubmitting}
        reloadBuildSource={reloadBuildSource}
        onCloseBuildSourceModal={closeBuildSourceModal}
      />
    </>
  )
}
