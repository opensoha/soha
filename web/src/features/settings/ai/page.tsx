import { ContextFeedback } from '@/components/context-feedback'
import { operationModalStyles, viewportModalStyle } from '@/components/modal-styles'
import {
  ManagementKeywordField,
  ManagementQueryActions,
  ManagementQueryPanel,
  ManagementState,
  ManagementTableToolbar,
} from '@/components/management-list'
import { ReadFeedback } from '@/components/request-feedback'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { useOperationMutation } from '@/components/use-operation-mutation'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import {
  BUILTIN_COMPANION_PLUGIN_ID,
  companionApi,
  companionKeys,
  createLocalLive2DPack,
  getLive2DCubismRuntime,
  LOCAL_LIVE2D_PLUGIN_ID,
  useLocalCompanionPackStore,
} from '@/features/companion'
import { pluginQueries } from '@/features/plugins'
import { useAuthStore } from '@/stores/auth-store'
import { usePreferencesStore } from '@/stores/preferences-store'
import { queryAccessDenied, readableQueryData } from '@/utils/query-feedback'
import { tableColumnPresets } from '@/utils/table-columns'
import { formatDateTime } from '@/utils/time'
import { AnimatedIcon } from '@/components/animated-icon'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import type { TableColumnsType } from 'antd'
import {
  App,
  Button,
  Col,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Row,
  Segmented,
  Select,
  Space,
  Spin,
  Switch,
  Typography,
} from 'antd'
import type { ChangeEvent } from 'react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import type {
  AISkillSetting,
  AIWorkbenchModelSettings,
  AnalysisProfile,
  DataSource,
} from '../ai-settings-model'
import {
  AI_DATA_SOURCE_BACKENDS,
  buildDataSourceFormValues,
  buildDataSourcePayload,
  buildProfileFormValues,
  buildProfilePayload,
  isRetiredAIDataSource,
  PLAYBOOK_OPTIONS,
} from '../ai-settings-model'
import { settingsMutations } from '../mutations'
import { normalizeWorkbenchModelSettings, settingsQueries } from '../queries'
import {
  DEFAULT_FORM_LAYOUT,
  fullWidthStyle,
  SectionCallout,
  SettingsAdminTable,
  SettingsCard,
  TagSelect,
  WIDE_FORM_LAYOUT,
} from '../shared/components'
import '../shared/styles.css'
import type { AISettingsPageProps } from '../types'
import './styles.css'
import { RuntimeAssetsSettings } from './runtime-assets'
import { RuntimeProfilesSettings } from './runtime-profiles'
import { AssistantMeshSettings } from './assistant-mesh-settings'
import { SkillsCatalogSection } from './skills-catalog-section'

const { Text } = Typography

export function AISettingsPage({ embedded = false, section = 'model' }: AISettingsPageProps = {}) {
  const { message, modal } = App.useApp()
  const queryClient = useQueryClient()
  const companionOwner = useAuthStore((state) => state.user?.userId ?? '')
  const companionOwnerRef = useRef(companionOwner)
  companionOwnerRef.current = companionOwner
  const navigate = useNavigate()
  const permissionSnapshotQuery = usePermissionSnapshot()
  const [dataSourceModalVisible, setDataSourceModalVisible] = useState(false)
  const [profileModalVisible, setProfileModalVisible] = useState(false)
  const [editingDataSource, setEditingDataSource] = useState<DataSource | null>(null)
  const [editingProfile, setEditingProfile] = useState<AnalysisProfile | null>(null)
  const [dataSourceFilter, setDataSourceFilter] = useState('')
  const [profileFilter, setProfileFilter] = useState('')
  const [dataSourceForm] = Form.useForm()
  const [dataSourceSourceKind, setDataSourceSourceKind] = useState('logs')
  const canViewAISettings = hasPermission(
    readableQueryData(permissionSnapshotQuery)?.data,
    'settings.ai.view',
  )
  const canManageAISettings = hasPermission(
    readableQueryData(permissionSnapshotQuery)?.data,
    'settings.ai.update',
  )
  const canViewDataSources =
    hasPermission(readableQueryData(permissionSnapshotQuery)?.data, 'ai.data-sources.view') ||
    canViewAISettings
  const canCreateDataSources =
    hasPermission(readableQueryData(permissionSnapshotQuery)?.data, 'ai.data-sources.create') ||
    canManageAISettings
  const canUpdateDataSources =
    hasPermission(readableQueryData(permissionSnapshotQuery)?.data, 'ai.data-sources.update') ||
    canManageAISettings
  const canValidateDataSources =
    hasPermission(readableQueryData(permissionSnapshotQuery)?.data, 'ai.data-sources.validate') ||
    canManageAISettings
  const canViewSkills =
    hasPermission(readableQueryData(permissionSnapshotQuery)?.data, 'ai.gateway.skills.view') ||
    canViewAISettings
  const canManageSkills =
    hasPermission(readableQueryData(permissionSnapshotQuery)?.data, 'ai.gateway.skills.update') ||
    canManageAISettings
  const canUseCompanion = hasPermission(
    readableQueryData(permissionSnapshotQuery)?.data,
    'observe.ai.chat',
  )
  const canViewPlugins = hasPermission(
    readableQueryData(permissionSnapshotQuery)?.data,
    'plugin.view',
  )
  const showModel = section === 'model'
  const showRuntimeProfiles = section === 'runtime-profiles'
  const showRuntimeAssets = section === 'runtime-assets'
  const showAssistantMesh = section === 'assistant-mesh'
  const showCompanion = section === 'companion'
  const showSkills = section === 'skills'
  const showDataSources = section === 'data-sources'
  const showProfiles = section === 'profiles'
  const canViewSection = showCompanion
    ? canUseCompanion
    : showSkills
      ? canViewSkills
      : showDataSources
        ? canViewDataSources
        : showAssistantMesh
          ? canManageAISettings
          : canViewAISettings
  const companionMode = usePreferencesStore((state) => state.companionMode)
  const companionBubbleEnabled = usePreferencesStore((state) => state.companionBubbleEnabled)
  const selectedCompanionPluginId = usePreferencesStore((state) => state.selectedCompanionPluginId)
  const localCompanionPack = useLocalCompanionPackStore((state) => state.pack)
  const clearLocalCompanionPack = useLocalCompanionPackStore((state) => state.clear)
  const setLocalCompanionPack = useLocalCompanionPackStore((state) => state.setPack)
  const localLive2DInputRef = useRef<HTMLInputElement>(null)
  const [localLive2DImporting, setLocalLive2DImporting] = useState(false)
  const setCompanionMode = usePreferencesStore((state) => state.setCompanionMode)
  const setCompanionBubbleEnabled = usePreferencesStore((state) => state.setCompanionBubbleEnabled)
  const setSelectedCompanionPluginId = usePreferencesStore(
    (state) => state.setSelectedCompanionPluginId,
  )

  const settingsQuery = useQuery(settingsQueries.ai.detail(canViewAISettings && showModel))
  const data = settingsQuery.isEnabled ? readableQueryData(settingsQuery) : undefined
  const skillsQuery = useQuery(settingsQueries.ai.skills(canViewSkills && showSkills))
  const modelRoutesQuery = useQuery(
    settingsQueries.ai.modelRoutes(canViewAISettings && (showModel || showRuntimeProfiles)),
  )
  const dataSourcesQuery = useQuery(
    settingsQueries.ai.dataSources(
      (canViewDataSources && showDataSources) || (canViewAISettings && showProfiles),
    ),
  )
  const profilesQuery = useQuery(
    settingsQueries.ai.analysisProfiles(canViewAISettings && showProfiles),
  )
  const capabilitiesQuery = useQuery(
    settingsQueries.ai.dataSourceCapabilities(canViewDataSources && showDataSources),
  )
  const companionPacksQuery = useQuery(
    pluginQueries.installed(showCompanion && canUseCompanion && canViewPlugins),
  )
  const isPageLoading =
    permissionSnapshotQuery.isLoading ||
    (showModel && settingsQuery.isLoading) ||
    (showSkills && skillsQuery.isLoading) ||
    ((showModel || showRuntimeProfiles) && modelRoutesQuery.isLoading) ||
    ((showDataSources || showProfiles) && dataSourcesQuery.isLoading) ||
    (showProfiles && profilesQuery.isLoading) ||
    (showDataSources && capabilitiesQuery.isLoading) ||
    (showCompanion && canViewPlugins && companionPacksQuery.isLoading)
  const resetCompanionMutation = useOperationMutation(
    {
      mutationFn: (input: { owner: string; pluginId: string }) =>
        companionApi.reset({ pluginId: input.pluginId }),
      onSuccess: (profile, input) => {
        if (companionOwnerRef.current !== input.owner) return
        queryClient.setQueryData(companionKeys.profile(input.owner), profile)
      },
    },
    {
      label: ['重置 Companion 成长', 'Reset Companion growth'],
      target: (input) => input.pluginId,
    },
  )

  const importLocalLive2D = async (event: ChangeEvent<HTMLInputElement>) => {
    const files = event.target.files
    event.target.value = ''
    if (!files?.length) return
    setLocalLive2DImporting(true)
    try {
      const pack = await createLocalLive2DPack(files)
      setLocalCompanionPack(pack)
      setCompanionMode('companion')
      void message.success(`本地模型已校验：${pack.manifest.entryAsset}`)
    } catch (error) {
      void message.error(error instanceof Error ? error.message : '本地 Live2D 模型导入失败')
    } finally {
      setLocalLive2DImporting(false)
    }
  }

  const saveWorkbenchModelMutation = useOperationMutation(
    settingsMutations.ai.saveWorkbenchModel(queryClient),
    {
      label: ['保存 Workbench 默认模型', 'Save Workbench model'],
      target: () => 'Workbench 默认模型',
    },
  )
  const saveSkillsMutation = useOperationMutation(settingsMutations.ai.saveSkills(queryClient), {
    label: ['保存 Skills registry', 'Save Skills registry'],
    target: () => 'Skills registry',
  })
  const dataSourceMutation = useOperationMutation(
    settingsMutations.ai.upsertDataSource(queryClient),
    {
      label: ['保存 AI 数据源', 'Save AI data source'],
      target: (input) => String(input.id || input.values.name || '新数据源'),
    },
  )
  const validateDataSourceMutation = useOperationMutation(
    settingsMutations.ai.validateDataSource(queryClient),
    { label: ['校验 AI 数据源', 'Validate AI data source'], target: (id) => id, readOnly: true },
  )
  const profileMutation = useOperationMutation(
    settingsMutations.ai.upsertAnalysisProfile(queryClient),
    {
      label: ['保存分析模板', 'Save analysis profile'],
      target: (input) => String(input.id || input.values.name || '新分析模板'),
    },
  )

  const blocked =
    saveWorkbenchModelMutation.blocked ||
    saveSkillsMutation.blocked ||
    dataSourceMutation.blocked ||
    profileMutation.blocked ||
    resetCompanionMutation.blocked ||
    validateDataSourceMutation.isPending
  const dataSourceDenied =
    queryAccessDenied(dataSourcesQuery) ||
    queryAccessDenied(dataSourceMutation) ||
    !(editingDataSource ? canUpdateDataSources : canCreateDataSources)
  const profileDenied =
    queryAccessDenied(profilesQuery) || queryAccessDenied(profileMutation) || !canManageAISettings
  const skillsDenied = queryAccessDenied(skillsQuery) || !canViewSkills
  useEffect(() => {
    if (dataSourceDenied) {
      setDataSourceModalVisible(false)
      setEditingDataSource(null)
    }
  }, [dataSourceDenied])
  useEffect(() => {
    if (profileDenied) {
      setProfileModalVisible(false)
      setEditingProfile(null)
    }
  }, [profileDenied])
  const saveWorkbenchModel = (values: AIWorkbenchModelSettings) =>
    saveWorkbenchModelMutation.mutate(values, {})
  const saveSkills = (nextSkills: AISkillSetting[]) =>
    saveSkillsMutation.mutateAsync(nextSkills)
  const saveDataSource = (input: { id?: string; values: Record<string, unknown> }) =>
    dataSourceMutation.mutate(
      { ...input, values: buildDataSourcePayload(input.values) },
      {
        onSuccess: () => {
          setDataSourceModalVisible(false)
          setEditingDataSource(null)
        },
      },
    )
  const validateDataSource = (dataSourceID: string) =>
    validateDataSourceMutation.mutate(dataSourceID)
  const saveProfile = (input: { id?: string; values: Record<string, unknown> }) =>
    profileMutation.mutate(
      { ...input, values: buildProfilePayload(input.values) },
      {
        onSuccess: () => {
          setProfileModalVisible(false)
          setEditingProfile(null)
        },
      },
    )
  const settings = data
  const modelRoutes = readableQueryData(modelRoutesQuery) ?? []
  const enabledModelRoutes = modelRoutes.filter((route) => route.enabled)
  const routeOptions = enabledModelRoutes.map((route) => ({
    value: route.id,
    label: `${route.publicModel} / ${route.id}`,
  }))
  const publicModelOptions = [
    ...new Map(
      enabledModelRoutes
        .filter((route) => route.publicModel)
        .map((route) => [
          route.publicModel,
          { value: route.publicModel, label: route.publicModel },
        ]),
    ).values(),
  ]
  const selectedRoute = enabledModelRoutes.find(
    (route) => route.id === settings?.workbenchModel?.defaultRouteId,
  )

  const loadedSkills = readableQueryData(skillsQuery)
  const normalizedSkills = useMemo<AISkillSetting[]>(
    () =>
      (loadedSkills ?? []).map((item) => ({
        id: item.id,
        name: item.name,
        category: item.category,
        ownerModule: item.ownerModule,
        description: item.description,
        enabled: item.enabled,
        source: item.source,
        scopes: item.scopes ?? [],
        capabilityRefs: item.capabilityRefs ?? [],
        blueprintRefs: item.blueprintRefs ?? [],
        scopeRules: item.scopeRules ?? [],
        inputSchema: item.inputSchema ?? {},
        outputSchema: item.outputSchema ?? {},
      })),
    [loadedSkills],
  )

  if (isPageLoading) {
    return (
      <div className="soha-section-center">
        <Spin size="large" />
      </div>
    )
  }

  if (!canViewSection) {
    return (
      <div className="soha-page">
        <ManagementState
          kind="no-permission"
          description={
            showCompanion
              ? '当前账号没有使用 Companion 的权限。'
              : showSkills
                ? '当前账号没有查看 Skills 的权限。'
                : showDataSources
                  ? '当前账号没有查看 Data Sources 的权限。'
                  : '当前账号没有查看 AI 设置的权限。'
          }
        />
      </div>
    )
  }

  const dataSources = readableQueryData(dataSourcesQuery) ?? []
  const profiles = readableQueryData(profilesQuery) ?? []
  const normalizedDataSourceFilter = dataSourceFilter.trim().toLowerCase()
  const filteredDataSources = normalizedDataSourceFilter
    ? dataSources.filter((item) =>
        [item.id, item.name, item.sourceKind, item.backendType, item.mcpAdapter]
          .filter(Boolean)
          .some((value) => String(value).toLowerCase().includes(normalizedDataSourceFilter)),
      )
    : dataSources
  const normalizedProfileFilter = profileFilter.trim().toLowerCase()
  const filteredProfiles = normalizedProfileFilter
    ? profiles.filter((item) =>
        [item.id, item.name, item.mode, item.remediationPolicy, ...(item.enabledPlaybooks ?? [])]
          .filter(Boolean)
          .some((value) => String(value).toLowerCase().includes(normalizedProfileFilter)),
      )
    : profiles
  const capabilityOptions = readableQueryData(capabilitiesQuery) ?? []
  const dataSourceBackendType = AI_DATA_SOURCE_BACKENDS.get(dataSourceSourceKind)
  const filteredCapabilityOptions = capabilityOptions.filter(
    (item) =>
      item.sourceKind === dataSourceSourceKind &&
      (!item.supportedBackends?.length ||
        (dataSourceBackendType && item.supportedBackends.includes(dataSourceBackendType))),
  )

  const dataSourceColumns: TableColumnsType<DataSource> = [
    {
      title: '名称',
      dataIndex: 'name',
      render: (_value: string, record: DataSource) =>
        canUpdateDataSources &&
        !blocked &&
        !isRetiredAIDataSource(record) &&
        AI_DATA_SOURCE_BACKENDS.get(record.sourceKind) === record.backendType ? (
          <Button
            type="link"
            style={{ padding: 0, height: 'auto', fontWeight: 600 }}
            onClick={() => {
              setEditingDataSource(record)
              setDataSourceSourceKind(record.sourceKind)
              dataSourceMutation.reset()
              setDataSourceModalVisible(true)
            }}
          >
            {record.name}
          </Button>
        ) : (
          <Text strong>{record.name}</Text>
        ),
    },
    { title: '能力层', dataIndex: 'mcpAdapter' },
    {
      title: '源类型',
      dataIndex: 'sourceKind',
      render: (value: string, record: DataSource) => `${value} / ${record.backendType}`,
    },
    {
      title: '校验状态',
      dataIndex: 'validationStatus',
      render: (value: string | undefined, record: DataSource) => {
        if (isRetiredAIDataSource(record)) {
          return <StatusTag value="unsupported" label="后端已退役" />
        }
        const isPending =
          validateDataSourceMutation.isPending && validateDataSourceMutation.variables === record.id
        if (isPending) return <StatusTag value="checking" label="校验中" />
        if (!value) return <StatusTag value="unknown" label="未校验" />
        const normalized = value.toLowerCase()
        const label = normalized === 'success' ? '已通过' : normalized === 'error' ? '失败' : value
        return (
          <div className="soha-stack-xs" style={{ maxWidth: 240 }}>
            <StatusTag value={normalized} label={label} />
            {record.validationMessage && normalized === 'error' ? (
              <div className="soha-secondary-caption">{record.validationMessage}</div>
            ) : null}
          </div>
        )
      },
    },
    {
      title: '最近校验',
      dataIndex: 'lastValidatedAt',
      render: (value: string | undefined) => (value ? formatDateTime(value) : '-'),
    },
    {
      title: '启用',
      dataIndex: 'enabled',
      render: (value: boolean) => <StatusTag value={value ? 'success' : 'default'} />,
    },
    {
      ...tableColumnPresets.action,
      title: '操作',
      dataIndex: 'id',
      render: (_: unknown, record: DataSource) => {
        if (isRetiredAIDataSource(record)) {
          return (
            <TableRowActionMenu
              ariaLabel={`更多操作 ${record.name}`}
              items={
                canUpdateDataSources && record.enabled
                  ? [
                      {
                        key: 'disable',
                        label: '停用',
                        icon: <AnimatedIcon name="power" />,
                        danger: true,
                        disabled: blocked,
                        onClick: () =>
                          modal.confirm({
                            title: `停用 AI 数据源 ${record.name}？`,
                            okText: '停用',
                            cancelText: '取消',
                            okButtonProps: { danger: true },
                            onOk: () => {
                              const { name, sourceKind, backendType } = record
                              return dataSourceMutation.mutateAsync({
                                id: record.id,
                                values: { name, sourceKind, backendType, enabled: false },
                              })
                            },
                          }),
                      },
                    ]
                  : []
              }
            />
          )
        }
        const backendMatched = AI_DATA_SOURCE_BACKENDS.get(record.sourceKind) === record.backendType
        return (
          <TableRowActionMenu
            ariaLabel={`更多操作 ${record.name}`}
            items={
              backendMatched
                ? [
                    ...(canValidateDataSources
                      ? [
                          {
                            key: 'validate',
                            label: '校验连接',
                            icon: <AnimatedIcon name="check-circle" />,
                            disabled: blocked,
                            onClick: () => validateDataSource(record.id),
                          },
                        ]
                      : []),
                    ...(canUpdateDataSources
                      ? [
                          {
                            key: 'edit',
                            label: '编辑',
                            icon: <AnimatedIcon name="pencil" />,
                            disabled: blocked,
                            onClick: () => {
                              setEditingDataSource(record)
                              setDataSourceSourceKind(record.sourceKind)
                              dataSourceMutation.reset()
                              setDataSourceModalVisible(true)
                            },
                          },
                        ]
                      : []),
                  ]
                : []
            }
          />
        )
      },
    },
  ]

  const profileColumns: TableColumnsType<AnalysisProfile> = [
    {
      title: '名称',
      dataIndex: 'name',
      render: (_value: string, record: AnalysisProfile) =>
        canManageAISettings && !blocked ? (
          <Button
            type="link"
            style={{ padding: 0, height: 'auto', fontWeight: 600 }}
            onClick={() => {
              setEditingProfile(record)
              profileMutation.reset()
              setProfileModalVisible(true)
            }}
          >
            {record.name}
          </Button>
        ) : (
          <Text strong>{record.name}</Text>
        ),
    },
    { title: '模式', dataIndex: 'mode' },
    {
      title: '数据源',
      dataIndex: 'enabledSources',
      render: (value: string[]) => (
        <div className="soha-inline-wrap soha-inline-wrap--tight">
          {(value ?? []).map((item) => (
            <MetadataTag key={item} label={item} />
          ))}
        </div>
      ),
    },
    {
      title: 'Playbooks',
      dataIndex: 'enabledPlaybooks',
      render: (value: string[]) => (
        <div className="soha-inline-wrap soha-inline-wrap--tight">
          {(value ?? []).map((item) => (
            <MetadataTag key={item} label={item} />
          ))}
        </div>
      ),
    },
    { title: '策略', dataIndex: 'remediationPolicy' },
    {
      ...tableColumnPresets.action,
      title: '操作',
      dataIndex: 'id',
      render: (_: unknown, record: AnalysisProfile) => (
        <TableRowActionMenu
          ariaLabel={`更多操作 ${record.name}`}
          items={
            canManageAISettings
              ? [
                  {
                    key: 'edit',
                    label: '编辑',
                    icon: <AnimatedIcon name="pencil" />,
                    disabled: blocked,
                    onClick: () => {
                      setEditingProfile(record)
                      profileMutation.reset()
                      setProfileModalVisible(true)
                    },
                  },
                ]
              : []
          }
        />
      ),
    },
  ]

  const workbenchModelCard = (
    <section data-testid="ai-workbench-model-section" className="soha-settings-table-section">
      <SettingsCard
        title="工作台默认模型"
        extra={
          <Space size={8} wrap>
            <Button
              size="small"
              icon={<AnimatedIcon name="link" />}
              onClick={() => navigate('/ai-gateway/relay?tab=upstreams')}
            >
              上游服务
            </Button>
            <Button
              size="small"
              icon={<AnimatedIcon name="link" />}
              onClick={() => navigate('/ai-gateway/relay?tab=model-routes')}
            >
              模型路由
            </Button>
          </Space>
        }
      >
        <div className="soha-gateway-default-summary">
          <div className="soha-gateway-default-summary__item">
            <span className="soha-gateway-default-summary__label">启用状态</span>
            <StatusTag value={settings?.workbenchModel?.enabled ? 'enabled' : 'disabled'} />
          </div>
          <div className="soha-gateway-default-summary__item">
            <span className="soha-gateway-default-summary__label">当前默认模型</span>
            <MetadataTag
              label={settings?.workbenchModel?.defaultPublicModel || '未配置'}
              tone={settings?.workbenchModel?.defaultPublicModel ? 'blue' : 'default'}
            />
          </div>
          <div className="soha-gateway-default-summary__item">
            <span className="soha-gateway-default-summary__label">绑定路由</span>
            <MetadataTag
              label={
                selectedRoute ? `${selectedRoute.publicModel} (${selectedRoute.id})` : '自动匹配'
              }
              tone={selectedRoute ? 'cyan' : 'default'}
            />
          </div>
          <div className="soha-gateway-default-summary__item">
            <span className="soha-gateway-default-summary__label">可用活跃路由</span>
            <MetadataTag label={`${enabledModelRoutes.length} 条`} tone="purple" />
          </div>
        </div>
        <Form
          disabled={blocked}
          data-testid="ai-workbench-model-form"
          {...WIDE_FORM_LAYOUT}
          initialValues={normalizeWorkbenchModelSettings(settings?.workbenchModel)}
          onFinish={(values) => {
            if (!canManageAISettings) return
            saveWorkbenchModel(normalizeWorkbenchModelSettings(values))
          }}
        >
          <Row gutter={16}>
            <Col xs={24} md={12}>
              <Form.Item name="defaultPublicModel" label="默认对外模型">
                <Select
                  allowClear
                  showSearch={{ optionFilterProp: 'label' }}
                  loading={modelRoutesQuery.isLoading}
                  options={publicModelOptions}
                  placeholder="选择 AI Gateway 已发布的对外模型"
                />
              </Form.Item>
            </Col>
            <Col xs={24} md={12}>
              <Form.Item name="defaultRouteId" label="默认绑定路由">
                <Select
                  allowClear
                  showSearch={{ optionFilterProp: 'label' }}
                  loading={modelRoutesQuery.isLoading}
                  options={routeOptions}
                  placeholder="可选，优先固定到指定路由 ID"
                />
              </Form.Item>
            </Col>
          </Row>
          <Row gutter={16}>
            <Col xs={24} md={12}>
              <Form.Item name="defaultEndpoint" label="默认接口协议">
                <Select
                  options={[
                    { value: 'chat/completions', label: 'chat/completions' },
                    { value: 'responses', label: 'responses' },
                    { value: 'messages', label: 'messages' },
                  ]}
                />
              </Form.Item>
            </Col>
            <Col xs={24} md={12}>
              <Form.Item name="enabled" label="启用工作台默认模型" valuePropName="checked">
                <Switch disabled={blocked} />
              </Form.Item>
            </Col>
          </Row>
          {canManageAISettings ? (
            <div className="soha-form-actions">
              <Button
                disabled={blocked}
                htmlType="submit"
                type="primary"
                loading={saveWorkbenchModelMutation.isPending}
              >
                保存默认模型
              </Button>
            </div>
          ) : null}
        </Form>
      </SettingsCard>
    </section>
  )

  const companionPackOptions = [
    { value: BUILTIN_COMPANION_PLUGIN_ID, label: 'Soha Orbit' },
    ...(localCompanionPack
      ? [
          {
            value: LOCAL_LIVE2D_PLUGIN_ID,
            label: `本地 · ${localCompanionPack.manifest.entryAsset.split('/').slice(-1)[0]}`,
          },
        ]
      : []),
    ...(Array.isArray(readableQueryData(companionPacksQuery))
      ? (readableQueryData(companionPacksQuery) ?? [])
      : []
    )
      .filter(
        (item) =>
          item.type === 'companion-pack' &&
          item.status === 'enabled' &&
          Boolean(item.manifest.companionPack),
      )
      .map((item) => ({
        value: item.id,
        label: `${item.name} (${item.activeVersion || item.version})`,
      })),
  ]

  const companionCard = (
    <section data-testid="ai-companion-section" className="soha-settings-table-section">
      <SettingsCard title="桌面伴侣">
        <div className="soha-companion-settings-grid">
          <label>
            <span>悬浮模式</span>
            <Segmented
              disabled={blocked}
              options={[
                { value: 'companion', label: '宠物' },
                { value: 'icon', label: '图标' },
              ]}
              value={companionMode}
              onChange={(value) => setCompanionMode(value as 'companion' | 'icon')}
            />
          </label>
          <label>
            <span>当前模型</span>
            <Select
              loading={companionPacksQuery.isLoading}
              options={companionPackOptions}
              value={localCompanionPack ? LOCAL_LIVE2D_PLUGIN_ID : selectedCompanionPluginId}
              onChange={(pluginId) => {
                clearLocalCompanionPack()
                setSelectedCompanionPluginId(pluginId)
              }}
            />
          </label>
          <div className="soha-companion-local-import">
            <span>本地 Live2D</span>
            <div className="soha-companion-local-import__actions">
              <Button
                disabled={blocked}
                icon={<AnimatedIcon name="folder" />}
                loading={localLive2DImporting}
                onClick={() => localLive2DInputRef.current?.click()}
              >
                导入模型目录
              </Button>
              {localCompanionPack ? (
                <Button disabled={blocked} onClick={clearLocalCompanionPack}>
                  清除
                </Button>
              ) : null}
            </div>
            <input
              ref={localLive2DInputRef}
              hidden
              multiple
              type="file"
              onChange={(event) => void importLocalLive2D(event)}
              {...({ webkitdirectory: '' } as { webkitdirectory: string })}
            />
          </div>
          <label>
            <span>对话气泡</span>
            <Switch
              disabled={blocked}
              checked={companionBubbleEnabled}
              onChange={setCompanionBubbleEnabled}
            />
          </label>
          <Popconfirm
            disabled={blocked}
            title="重置宠物成长数据？"
            okText="重置"
            cancelText="取消"
            onConfirm={() =>
              resetCompanionMutation.mutate({
                owner: companionOwner,
                pluginId: selectedCompanionPluginId,
              })
            }
          >
            <Button
              danger
              disabled={blocked || Boolean(localCompanionPack)}
              loading={resetCompanionMutation.isPending}
            >
              重置成长数据
            </Button>
          </Popconfirm>
          {localCompanionPack ? (
            <ContextFeedback
              className="soha-companion-local-import__status"
              description={
                getLive2DCubismRuntime()
                  ? '模型只保存在当前页面会话，不会上传到服务器。'
                  : '模型资源校验已通过，但当前宿主没有 Cubism runtime，悬浮窗会暂时显示 Soha Orbit。'
              }
              showIcon
              title="本地模型仅用于测试；模型与 Cubism Core 授权由使用者负责。"
              type={getLive2DCubismRuntime() ? 'info' : 'warning'}
            />
          ) : null}
        </div>
      </SettingsCard>
    </section>
  )

  const content = (
    <>
      <ReadFeedback label="AI 默认模型" query={settingsQuery} canRead={settingsQuery.isEnabled} />
      <ReadFeedback label="Skills registry" query={skillsQuery} canRead={skillsQuery.isEnabled} />
      <ReadFeedback
        label="模型路由选项"
        query={modelRoutesQuery}
        canRead={modelRoutesQuery.isEnabled}
      />
      <ReadFeedback
        label="AI 数据源"
        query={dataSourcesQuery}
        canRead={dataSourcesQuery.isEnabled}
      />
      <ReadFeedback label="分析模板" query={profilesQuery} canRead={profilesQuery.isEnabled} />
      <ReadFeedback
        label="数据源能力"
        query={capabilitiesQuery}
        canRead={capabilitiesQuery.isEnabled}
      />
      <ReadFeedback
        label="Companion 资源包"
        query={companionPacksQuery}
        canRead={companionPacksQuery.isEnabled}
      />
      {saveWorkbenchModelMutation.feedback}
      {saveSkillsMutation.feedback}
      {validateDataSourceMutation.feedback}
      {resetCompanionMutation.feedback}
      {!dataSourceModalVisible ? dataSourceMutation.feedback : null}
      {!profileModalVisible ? profileMutation.feedback : null}
      {showModel ? workbenchModelCard : null}
      {showAssistantMesh && canManageAISettings && companionOwner && (
        <AssistantMeshSettings key={companionOwner} owner={companionOwner} />
      )}
      {showRuntimeAssets && canViewAISettings && companionOwner && (
        <RuntimeAssetsSettings
          key={`runtime-assets:${companionOwner}`}
          owner={companionOwner}
          canManage={canManageAISettings}
        />
      )}
      {showRuntimeProfiles && canViewAISettings && (
        <RuntimeProfilesSettings
          key={`runtime-profiles:${companionOwner}`}
          owner={companionOwner}
          canManage={canManageAISettings}
          publicModels={enabledModelRoutes.map((route) => route.publicModel)}
        />
      )}
      {showCompanion ? companionCard : null}
      {showSkills ? (
        <SkillsCatalogSection
          skills={normalizedSkills}
          loading={skillsQuery.isLoading}
          fetching={skillsQuery.isFetching}
          saving={saveSkillsMutation.isPending}
          blocked={blocked}
          canManage={canManageSkills}
          denied={skillsDenied}
          onRefresh={() => void skillsQuery.refetch()}
          onSaveSkills={saveSkills}
        />
      ) : null}
      {showDataSources ? (
        <Space
          orientation="vertical"
          size={12}
          className="soha-settings-table-section"
          style={{ width: '100%' }}
        >
          <ManagementQueryPanel
            collapsible={false}
            onFinish={() => void dataSourcesQuery.refetch()}
            actions={
              <ManagementQueryActions
                disabledReset={!dataSourceFilter}
                loading={dataSourcesQuery.isFetching}
                onReset={() => setDataSourceFilter('')}
              />
            }
          >
            <ManagementKeywordField
              placeholder="搜索数据源名称 / 类型 / 后端"
              value={dataSourceFilter}
              onChange={setDataSourceFilter}
            />
          </ManagementQueryPanel>
          <SettingsAdminTable
            enableDensity
            onRefresh={() => dataSourcesQuery.refetch()}
            refreshing={dataSourcesQuery.isFetching}
            headerExtra={
              canCreateDataSources ? (
                <ManagementTableToolbar>
                  <Button
                    disabled={blocked}
                    type="primary"
                    icon={<AnimatedIcon name="plus" />}
                    onClick={() => {
                      setEditingDataSource(null)
                      setDataSourceSourceKind('logs')
                      dataSourceMutation.reset()
                      setDataSourceModalVisible(true)
                    }}
                  >
                    新增
                  </Button>
                </ManagementTableToolbar>
              ) : undefined
            }
            columns={dataSourceColumns}
            dataSource={filteredDataSources}
            rowKey="id"
            loading={dataSourcesQuery.isLoading}
          />
        </Space>
      ) : null}
      {showProfiles ? (
        <Space
          orientation="vertical"
          size={12}
          className="soha-settings-table-section"
          style={{ width: '100%' }}
        >
          <ManagementQueryPanel
            collapsible={false}
            onFinish={() => void profilesQuery.refetch()}
            actions={
              <ManagementQueryActions
                disabledReset={!profileFilter}
                loading={profilesQuery.isFetching}
                onReset={() => setProfileFilter('')}
              />
            }
          >
            <ManagementKeywordField
              placeholder="搜索分析模板名称 / ID / 模式"
              value={profileFilter}
              onChange={setProfileFilter}
            />
          </ManagementQueryPanel>
          <SettingsAdminTable
            enableDensity
            onRefresh={() => profilesQuery.refetch()}
            refreshing={profilesQuery.isFetching}
            headerExtra={
              canManageAISettings ? (
                <ManagementTableToolbar>
                  <Button
                    disabled={blocked}
                    type="primary"
                    icon={<AnimatedIcon name="plus" />}
                    onClick={() => {
                      setEditingProfile(null)
                      profileMutation.reset()
                      setProfileModalVisible(true)
                    }}
                  >
                    新增
                  </Button>
                </ManagementTableToolbar>
              ) : undefined
            }
            columns={profileColumns}
            dataSource={filteredProfiles}
            rowKey="id"
            loading={profilesQuery.isLoading}
          />
        </Space>
      ) : null}
      {showDataSources ? (
        <Modal
          title={editingDataSource ? '编辑数据源' : '新增数据源'}
          open={dataSourceModalVisible && !dataSourceDenied}
          closable={!blocked}
          keyboard={!blocked}
          mask={{ closable: !blocked }}
          footer={null}
          style={viewportModalStyle}
          styles={operationModalStyles}
          onCancel={() => {
            if (blocked) return
            setDataSourceModalVisible(false)
            setEditingDataSource(null)
            setDataSourceSourceKind('logs')
          }}
          destroyOnHidden
        >
          {dataSourceMutation.feedback}
          <Form
            clearOnDestroy
            disabled={blocked}
            form={dataSourceForm}
            {...DEFAULT_FORM_LAYOUT}
            initialValues={buildDataSourceFormValues(editingDataSource)}
            onFinish={(values) => {
              if (editingDataSource ? !canUpdateDataSources : !canCreateDataSources) return
              if (AI_DATA_SOURCE_BACKENDS.get(values.sourceKind) !== values.backendType) return
              saveDataSource({
                id: editingDataSource?.id,
                values: values as Record<string, unknown>,
              })
            }}
          >
            <Form.Item name="id" hidden>
              <Input />
            </Form.Item>
            <SectionCallout
              title="1. 基础信息"
              description="先选择数据源的能力类别和后端类型，再填写连接与查询约束。"
            />
            <Form.Item name="name" label="名称" rules={[{ required: true, message: '请输入名称' }]}>
              <Input />
            </Form.Item>
            <Form.Item name="sourceKind" label="源类型">
              <Select
                options={[...AI_DATA_SOURCE_BACKENDS.keys()].map((value) => ({
                  value,
                  label: value,
                }))}
                onChange={(value: string) => {
                  setDataSourceSourceKind(value)
                  dataSourceForm.setFieldsValue({
                    backendType: AI_DATA_SOURCE_BACKENDS.get(value),
                    mcpAdapter: `${value}.v1`,
                  })
                }}
              />
            </Form.Item>
            <Form.Item name="backendType" label="后端类型">
              <Select
                options={
                  dataSourceBackendType
                    ? [{ value: dataSourceBackendType, label: dataSourceBackendType }]
                    : []
                }
              />
            </Form.Item>
            <Form.Item name="mcpAdapter" label="能力层">
              <Select
                options={filteredCapabilityOptions.map((item) => ({
                  value: item.id,
                  label: item.name,
                }))}
              />
            </Form.Item>
            <Form.Item name="credentialRef" label="凭据引用">
              <Input />
            </Form.Item>
            <SectionCallout
              title="2. 作用范围与预算"
              description="限制这个数据源在 AI 分析中的默认作用范围、查询次数和输出规模。"
            />
            <Form.Item name="scopeClusterId" label="Scope Cluster">
              <Input />
            </Form.Item>
            <Form.Item name="scopeNamespace" label="Scope Namespace">
              <Input />
            </Form.Item>
            <Form.Item name="scopeService" label="Scope Service">
              <Input />
            </Form.Item>
            <Form.Item name="scopeWorkload" label="Scope Workload">
              <Input />
            </Form.Item>
            <Form.Item name="budgetMaxQueries" label="Max Queries">
              <InputNumber min={1} style={fullWidthStyle} />
            </Form.Item>
            <Form.Item name="budgetMaxLogBytes" label="Max Log Bytes">
              <InputNumber min={1024} style={fullWidthStyle} />
            </Form.Item>
            <Form.Item name="budgetTimeoutSeconds" label="Timeout(s)">
              <InputNumber min={1} style={fullWidthStyle} />
            </Form.Item>
            <Form.Item name="redactionMaskFields" label="Mask Fields">
              <TagSelect mode="tags" />
            </Form.Item>
            <Form.Item name="redactionMaskPatterns" label="Mask Patterns">
              <TagSelect mode="tags" />
            </Form.Item>
            <Form.Item
              name="redactionTruncateLongLines"
              label="Truncate Long Lines"
              valuePropName="checked"
            >
              <Switch disabled={blocked} />
            </Form.Item>
            <SectionCallout
              title="3. 后端连接"
              description="这里只展示当前后端类型需要的关键字段，避免无关配置干扰。"
            />
            <Form.Item
              name="configEndpoint"
              label="Endpoint"
              rules={[{ required: true, message: '请输入 Endpoint' }]}
            >
              <Input />
            </Form.Item>
            {dataSourceBackendType !== 'platform' ? (
              <Form.Item name="configBearerToken" label="Bearer Token">
                <Input.Password />
              </Form.Item>
            ) : null}
            {dataSourceBackendType === 'loki' ? (
              <Form.Item
                name="lokiLabelCluster"
                label="Loki Cluster Label"
                rules={[{ required: true, message: '请输入 Loki Cluster Label' }]}
              >
                <Input />
              </Form.Item>
            ) : null}
            {dataSourceBackendType === 'loki' ? (
              <Form.Item
                name="lokiLabelNamespace"
                label="Loki Namespace Label"
                rules={[{ required: true, message: '请输入 Loki Namespace Label' }]}
              >
                <Input />
              </Form.Item>
            ) : null}
            {dataSourceBackendType === 'loki' ? (
              <Form.Item
                name="lokiLabelService"
                label="Loki Service Label"
                rules={[{ required: true, message: '请输入 Loki Service Label' }]}
              >
                <Input />
              </Form.Item>
            ) : null}
            {dataSourceBackendType === 'loki' ? (
              <Form.Item
                name="lokiLabelWorkload"
                label="Loki Workload Label"
                rules={[{ required: true, message: '请输入 Loki Workload Label' }]}
              >
                <Input />
              </Form.Item>
            ) : null}
            {dataSourceBackendType === 'loki' ? (
              <Form.Item
                name="lokiLabelSeverity"
                label="Loki Severity Label"
                rules={[{ required: true, message: '请输入 Loki Severity Label' }]}
              >
                <Input />
              </Form.Item>
            ) : null}
            <Form.Item name="enabled" label="启用" valuePropName="checked">
              <Switch disabled={blocked} />
            </Form.Item>
            <div className="soha-form-actions">
              <Button
                disabled={blocked}
                onClick={() => {
                  setDataSourceModalVisible(false)
                  setEditingDataSource(null)
                  setDataSourceSourceKind('logs')
                }}
              >
                取消
              </Button>
              {(editingDataSource ? canUpdateDataSources : canCreateDataSources) ? (
                <Button
                  disabled={blocked}
                  htmlType="submit"
                  type="primary"
                  loading={dataSourceMutation.isPending}
                >
                  保存
                </Button>
              ) : null}
            </div>
          </Form>
        </Modal>
      ) : null}

      {showProfiles ? (
        <Modal
          title={editingProfile ? '编辑分析模板' : '新增分析模板'}
          open={profileModalVisible && !profileDenied}
          closable={!blocked}
          keyboard={!blocked}
          mask={{ closable: !blocked }}
          footer={null}
          style={viewportModalStyle}
          styles={operationModalStyles}
          onCancel={() => {
            if (blocked) return
            setProfileModalVisible(false)
            setEditingProfile(null)
          }}
          destroyOnHidden
        >
          {profileMutation.feedback}
          <Form
            disabled={blocked}
            {...DEFAULT_FORM_LAYOUT}
            initialValues={buildProfileFormValues(editingProfile)}
            onFinish={(values) => {
              if (!canManageAISettings) return
              saveProfile({
                id: editingProfile?.id,
                values: values as Record<string, unknown>,
              })
            }}
          >
            <Form.Item name="id" hidden>
              <Input />
            </Form.Item>
            <Form.Item name="name" label="名称" rules={[{ required: true, message: '请输入名称' }]}>
              <Input />
            </Form.Item>
            <Form.Item name="mode" label="模式">
              <Select
                options={[
                  { value: 'root_cause', label: 'root_cause' },
                  { value: 'inspection', label: 'inspection' },
                  { value: 'performance', label: 'performance' },
                  { value: 'trace', label: 'trace' },
                ]}
              />
            </Form.Item>
            <Form.Item name="enabledSources" label="数据源">
              <Select
                mode="multiple"
                options={dataSources.map((item) => ({
                  value: item.id,
                  label: `${item.name} (${item.sourceKind}/${item.backendType})${isRetiredAIDataSource(item) ? ' · 后端已退役' : ''}`,
                  disabled:
                    isRetiredAIDataSource(item) &&
                    !editingProfile?.enabledSources?.includes(item.id),
                }))}
              />
            </Form.Item>
            <Form.Item name="enabledPlaybooks" label="Playbooks">
              <Select mode="multiple" options={PLAYBOOK_OPTIONS} />
            </Form.Item>
            <Form.Item name="remediationPolicy" label="修复策略">
              <Input />
            </Form.Item>
            <Form.Item name="defaultTimeRangeMinutes" label="默认时间范围(分钟)">
              <InputNumber min={5} style={fullWidthStyle} />
            </Form.Item>
            <Form.Item name="timeoutSeconds" label="超时(秒)">
              <InputNumber min={10} style={fullWidthStyle} />
            </Form.Item>
            <Form.Item name="budgetMaxQueries" label="Max Queries">
              <InputNumber min={1} style={fullWidthStyle} />
            </Form.Item>
            <Form.Item name="budgetMaxLogBytes" label="Max Log Bytes">
              <InputNumber min={1024} style={fullWidthStyle} />
            </Form.Item>
            <Form.Item name="budgetMaxEvidenceItems" label="Max Evidence Items">
              <InputNumber min={1} style={fullWidthStyle} />
            </Form.Item>
            <Form.Item name="outputSummaryLevel" label="Summary Level">
              <Select
                options={[
                  { value: 'compact', label: 'compact' },
                  { value: 'standard', label: 'standard' },
                  { value: 'detailed', label: 'detailed' },
                ]}
              />
            </Form.Item>
            <Form.Item
              name="outputIncludeEvidenceDetail"
              label="Include Evidence Detail"
              valuePropName="checked"
            >
              <Switch disabled={blocked} />
            </Form.Item>
            <Form.Item
              name="outputIncludeRecommendations"
              label="Include Recommendations"
              valuePropName="checked"
            >
              <Switch disabled={blocked} />
            </Form.Item>
            <Form.Item
              name="outputIncludeTimeline"
              label="Include Timeline"
              valuePropName="checked"
            >
              <Switch disabled={blocked} />
            </Form.Item>
            <Form.Item name="enabled" label="启用" valuePropName="checked">
              <Switch disabled={blocked} />
            </Form.Item>
            <div className="soha-form-actions">
              <Button
                disabled={blocked}
                onClick={() => {
                  setProfileModalVisible(false)
                  setEditingProfile(null)
                }}
              >
                取消
              </Button>
              {canManageAISettings ? (
                <Button
                  disabled={blocked}
                  htmlType="submit"
                  type="primary"
                  loading={profileMutation.isPending}
                >
                  保存
                </Button>
              ) : null}
            </div>
          </Form>
        </Modal>
      ) : null}
    </>
  )

  if (embedded) {
    return content
  }

  return <div className="soha-page">{content}</div>
}
