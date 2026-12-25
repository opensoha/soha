import { ContextFeedback } from '@/components/context-feedback'
import { operationModalStyles, viewportModalStyle } from '@/components/modal-styles'
import { ReadFeedback } from '@/components/request-feedback'
import { MetadataTag, StatusTag, type MetadataTagTone } from '@/components/status-tag'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { useOperationMutation } from '@/components/use-operation-mutation'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { isApiError } from '@/services/api-error'
import { queryAccessDenied, readableQueryData } from '@/utils/query-feedback'
import { tableColumnPresets } from '@/utils/table-columns'
import { formatDateTime } from '@/utils/time'
import { AnimatedIcon } from '@/components/animated-icon'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import type { TableColumnsType } from 'antd'
import {
  Button,
  Empty,
  Input,
  InputNumber,
  Modal,
  Segmented,
  Select,
  Space,
  Switch,
  Tag,
  Typography,
} from 'antd'
import { useEffect, useMemo, useState } from 'react'
import { SettingsAdminTable } from '../shared/components'
import {
  AI_WORKBENCH_CONFIG_KEY,
  aiWorkbenchDraft,
  aiWorkbenchEnabled,
  isAIWorkbenchChildConfig,
} from './ai-module-model'
import { RuntimeConfigurationHistoryDrawer } from './components/history-detail-drawer'
import { RuntimeResourceOverview } from './components/resource-overview'
import {
  computeModuleDraft,
  computeModuleState,
  isComputeChildConfig,
} from './compute-module-model'
import { runtimeConfigurationMutations } from './mutations'
import { runtimeConfigurationQueries } from './queries'
import {
  buildRuntimeConfigChanges,
  CATEGORY_META,
  ENUM_OPTIONS_BY_KEY,
  HIGH_RISK_CONFIG_KEYS,
  isHighRiskChange,
  orderCategories,
  summarizeRuntimeConfigChanges,
  summarizeRuntimeConfigOverview,
} from './runtime-config-model'
import './styles.css'
import type {
  RuntimeConfigApplyMode,
  RuntimeConfigApplyResult,
  RuntimeConfigChange,
  RuntimeConfigChangeRequest,
  RuntimeConfigRevision,
  RuntimeConfigSnapshot,
  RuntimeConfigSource,
  RuntimeConfigValue,
} from './types'

type QuickFilterMode = 'all' | 'overridden' | 'changed' | 'pending_restart' | 'locked'
type ViewMode = 'config' | 'history'

const APPLY_MODE_LABEL: Record<RuntimeConfigApplyMode, string> = {
  hot: '立即热生效',
  reconfigure: '服务重配',
  lifecycle: '模块启停',
  restart: '需重启生效',
}

const APPLY_MODE_TONE: Record<RuntimeConfigApplyMode, MetadataTagTone> = {
  hot: 'cyan',
  reconfigure: 'blue',
  lifecycle: 'purple',
  restart: 'gold',
}

const SOURCE_LABEL: Record<RuntimeConfigSource, string> = {
  default: '默认值',
  config_file: '配置文件',
  runtime_override: '运行时覆盖',
  environment: '环境变量锁定',
  secret: '敏感脱敏',
}

function formatConfigValue(value: RuntimeConfigValue | undefined, sensitive = false): string {
  if (sensitive) return '••••••'
  if (value === undefined || value === null || value === '') return '未设置'
  if (typeof value === 'boolean') return value ? '已开启' : '已关闭'
  if (Array.isArray(value)) return value.length > 0 ? value.join(', ') : '空列表'
  return String(value)
}

function normalizeStringList(value: RuntimeConfigValue | undefined): string[] {
  if (!Array.isArray(value)) return []
  return value.map((entry) => String(entry).trim()).filter(Boolean)
}

export function RuntimeConfigurationPage() {
  const queryClient = useQueryClient()
  const permissionQuery = usePermissionSnapshot()
  const permissionSnapshot = readableQueryData(permissionQuery)?.data
  const permissionsLoading = permissionQuery.isLoading
  const canView = hasPermission(permissionSnapshot, 'settings.runtime-config.view')
  const canApply = hasPermission(permissionSnapshot, 'settings.runtime-config.apply')
  const canValidate = hasPermission(permissionSnapshot, 'settings.runtime-config.validate')
  const canRollback = hasPermission(permissionSnapshot, 'settings.runtime-config.rollback')

  const snapshotQuery = useQuery(runtimeConfigurationQueries.snapshot(canView))
  const resourceQuery = useQuery(runtimeConfigurationQueries.resources(canView))
  const historyQuery = useQuery(runtimeConfigurationQueries.history(canView))

  const observedSnapshot = readableQueryData(snapshotQuery)
  const denied = !permissionsLoading && (!canView || queryAccessDenied(snapshotQuery))
  const historyRevisions = useMemo(() => readableQueryData(historyQuery) ?? [], [historyQuery])

  const [viewMode, setViewMode] = useState<ViewMode>('config')
  const [selectedCategory, setSelectedCategory] = useState<string>('all')
  const [quickFilter, setQuickFilter] = useState<QuickFilterMode>('all')
  const [keyword, setKeyword] = useState('')
  const [applyModeFilter, setApplyModeFilter] = useState<string>('all')
  const [resourceExpanded, setResourceExpanded] = useState(false)

  const [draft, setDraft] = useState<Record<string, RuntimeConfigValue>>({})
  const [resetKeys, setResetKeys] = useState<Set<string>>(() => new Set())
  const [editingSnapshot, setEditingSnapshot] = useState<RuntimeConfigSnapshot>()
  const runtimeSnapshot = denied ? undefined : (editingSnapshot ?? observedSnapshot)

  const reportConflict = (error: Error) => {
    if (isApiError(error) && error.status === 409) void snapshotQuery.refetch()
  }
  const resultError = (result: RuntimeConfigApplyResult) =>
    ['failed', 'partially_applied'].includes(result.application.status)
      ? new Error(`配置应用状态：${result.application.status}，请核对变更历史。`)
      : undefined
  const receipt = (result: RuntimeConfigApplyResult) => ({
    message: `已返回配置版本 v${result.revision.version}`,
    evidence: `应用记录 ${result.application.id} · ${result.application.status}；运行状态以变更历史和服务观察结果为准。`,
  })

  const validateMutation = useOperationMutation(
    { ...runtimeConfigurationMutations.validate(), onError: reportConflict },
    {
      label: ['校验运行时配置', 'Validate runtime configuration'],
      target: (v) => `版本 v${v.expectedVersion} · ${v.changes.length} 项`,
      readOnly: true,
      resultError: (r) => (r.valid ? undefined : new Error('配置校验未通过，请处理校验问题。')),
    },
  )
  const applyMutation = useOperationMutation(
    { ...runtimeConfigurationMutations.apply(queryClient), onError: reportConflict },
    {
      label: ['应用运行时配置', 'Apply runtime configuration'],
      target: (v) => `版本 v${v.expectedVersion} · ${v.changes.length} 项`,
      receipt,
      resultError,
    },
  )
  const rollbackMutation = useOperationMutation(
    { ...runtimeConfigurationMutations.rollback(queryClient), onError: reportConflict },
    {
      label: ['回滚运行时配置', 'Rollback runtime configuration'],
      target: (v) => `版本 v${v.targetVersion}`,
      receipt,
      resultError,
    },
  )

  const [applyReview, setApplyReview] = useState<RuntimeConfigChangeRequest | null>(null)
  const [applyReason, setApplyReason] = useState('')
  const [rollbackReview, setRollbackReview] = useState<{
    revision: RuntimeConfigRevision
    expectedVersion: number
  } | null>(null)
  const [rollbackReason, setRollbackReason] = useState('')
  const [activeRevision, setActiveRevision] = useState<RuntimeConfigRevision | null>(null)
  const [checkingHistory, setCheckingHistory] = useState(false)

  useEffect(() => {
    if (!denied) return
    setDraft((current) => (Object.keys(current).length ? {} : current))
    setResetKeys((current) => (current.size ? new Set<string>() : current))
    setEditingSnapshot(undefined)
    setApplyReason('')
    setRollbackReason('')
    setApplyReview(null)
    setRollbackReview(null)
    setActiveRevision(null)
    setCheckingHistory(false)
  }, [denied])

  useEffect(() => {
    if (!Object.keys(draft).length && !resetKeys.size && !applyReview && !rollbackReview) {
      setEditingSnapshot(undefined)
    }
  }, [draft, resetKeys, applyReview, rollbackReview])

  const allItems = useMemo(() => runtimeSnapshot?.items ?? [], [runtimeSnapshot?.items])
  const itemByKey = useMemo(() => new Map(allItems.map((item) => [item.key, item])), [allItems])
  const pendingRestartKeys = useMemo(
    () => new Set(allItems.filter((item) => item.pendingRestart).map((item) => item.key)),
    [allItems],
  )
  const changes = useMemo(
    () => buildRuntimeConfigChanges(draft, resetKeys, allItems),
    [draft, resetKeys, allItems],
  )
  const changedKeySet = useMemo(() => new Set(changes.map((change) => change.key)), [changes])
  const changeSummary = useMemo(
    () => summarizeRuntimeConfigChanges(changes, allItems),
    [changes, allItems],
  )
  const overview = useMemo(
    () => summarizeRuntimeConfigOverview(allItems, changes, pendingRestartKeys),
    [allItems, changes, pendingRestartKeys],
  )
  const orderedCategories = useMemo(
    () => orderCategories(allItems.map((item) => item.category || '未分类')),
    [allItems],
  )

  const aiItems = useMemo(
    () => allItems.filter((item) => item.key === AI_WORKBENCH_CONFIG_KEY),
    [allItems],
  )
  const aiWorkbenchDraftEnabled = aiWorkbenchEnabled(aiItems, draft)

  const computeItems = useMemo(
    () => allItems.filter((item) => isComputeChildConfig(item.key)),
    [allItems],
  )
  const computeGroupState = computeModuleState(computeItems, draft)

  const writeBlocked = validateMutation.blocked || applyMutation.blocked || rollbackMutation.blocked
  const blocked = denied || snapshotQuery.isError || !runtimeSnapshot || writeBlocked
  const editingBlocked = blocked || Boolean(applyReview || rollbackReview)

  useEffect(() => {
    if (changes.length === 0) return
    const handleBeforeUnload = (event: BeforeUnloadEvent) => {
      event.preventDefault()
      event.returnValue = ''
    }
    window.addEventListener('beforeunload', handleBeforeUnload)
    return () => window.removeEventListener('beforeunload', handleBeforeUnload)
  }, [changes.length])

  const filteredItems = useMemo(() => {
    const query = keyword.trim().toLowerCase()
    return allItems.filter((item) => {
      const category = item.category || '未分类'
      if (selectedCategory !== 'all' && category !== selectedCategory) return false
      if (applyModeFilter !== 'all' && item.applyMode !== applyModeFilter) return false
      if (quickFilter === 'overridden' && item.source !== 'runtime_override') return false
      if (quickFilter === 'changed' && !changedKeySet.has(item.key)) return false
      if (quickFilter === 'pending_restart' && !item.pendingRestart) return false
      if (quickFilter === 'locked' && item.editable && item.source !== 'environment') return false
      if (!query) return true
      const haystack =
        `${item.key} ${item.label ?? ''} ${item.description ?? ''} ${category}`.toLowerCase()
      return haystack.includes(query)
    })
  }, [allItems, selectedCategory, applyModeFilter, quickFilter, changedKeySet, keyword])

  const updateDraftValue = (key: string, value: RuntimeConfigValue | undefined) => {
    setEditingSnapshot((current) => current ?? observedSnapshot)
    setResetKeys((prev) => {
      if (!prev.has(key)) return prev
      const next = new Set(prev)
      next.delete(key)
      return next
    })
    setDraft((prev) => {
      const next = { ...prev }
      if (value === undefined) {
        delete next[key]
      } else {
        next[key] = value
      }
      return next
    })
  }

  const updateDraftValues = (patch: Record<string, RuntimeConfigValue>) => {
    setEditingSnapshot((current) => current ?? observedSnapshot)
    setResetKeys((prev) => {
      const next = new Set(prev)
      Object.keys(patch).forEach((key) => next.delete(key))
      return next
    })
    setDraft((prev) => ({ ...prev, ...patch }))
  }

  const revertItemDraft = (key: string) => {
    setDraft((prev) => {
      if (!(key in prev)) return prev
      const next = { ...prev }
      delete next[key]
      return next
    })
    setResetKeys((prev) => {
      if (!prev.has(key)) return prev
      const next = new Set(prev)
      next.delete(key)
      return next
    })
  }

  const markReset = (key: string) => {
    setEditingSnapshot((current) => current ?? observedSnapshot)
    setDraft((prev) => {
      if (!(key in prev)) return prev
      const next = { ...prev }
      delete next[key]
      return next
    })
    setResetKeys((prev) => new Set(prev).add(key))
  }

  const discardAllDrafts = () => {
    setDraft({})
    setResetKeys(new Set())
    setEditingSnapshot(undefined)
    validateMutation.reset()
  }

  const buildRequest = (reason?: string): RuntimeConfigChangeRequest => ({
    expectedVersion: runtimeSnapshot?.version ?? 0,
    changes,
    reason: reason?.trim() || undefined,
  })

  const handleValidate = () => {
    if (!canValidate || editingBlocked || changes.length === 0) return
    validateMutation.mutate(buildRequest())
  }

  const handleOpenApplyReview = () => {
    if (!canApply || editingBlocked || changes.length === 0) return
    applyMutation.reset()
    validateMutation.reset()
    setApplyReason('')
    setApplyReview(buildRequest())
  }

  const handleRollback = (revision: RuntimeConfigRevision) => {
    if (!canRollback || editingBlocked) return
    rollbackMutation.reset()
    setRollbackReason('')
    setRollbackReview({ revision, expectedVersion: observedSnapshot?.version ?? 0 })
  }

  const checkHistory = () => {
    setCheckingHistory(true)
    setViewMode('history')
    void snapshotQuery.refetch()
    void historyQuery.refetch()
  }

  const submitApply = async () => {
    if (
      !applyReview ||
      blocked ||
      !canApply ||
      (applyMutation.data && resultError(applyMutation.data))
    )
      return
    const payload = { ...applyReview, reason: applyReason.trim() || undefined }
    try {
      const checked = await validateMutation.mutateAsync(payload)
      if (!checked.valid) return
      const result = await applyMutation.mutateAsync(payload)
      if (resultError(result)) return
      setApplyReview(null)
      setApplyReason('')
      setDraft({})
      setResetKeys(new Set())
      setEditingSnapshot(undefined)
      setActiveRevision(result.revision)
    } catch {
      // Errors surfaced via mutation alerts and operation feedback.
    }
  }

  const submitRollback = async () => {
    if (
      !rollbackReview ||
      blocked ||
      !canRollback ||
      (rollbackMutation.data && resultError(rollbackMutation.data))
    )
      return
    try {
      const result = await rollbackMutation.mutateAsync({
        expectedVersion: rollbackReview.expectedVersion,
        targetVersion: rollbackReview.revision.version,
        reason: rollbackReason.trim() || undefined,
      })
      if (resultError(result)) return
      setRollbackReview(null)
      setRollbackReason('')
      setActiveRevision(result.revision)
    } catch {
      // Errors surfaced via mutation alerts.
    }
  }

  const reviewHighRiskChanges = useMemo(() => {
    if (!applyReview) return []
    return applyReview.changes
      .map((change) => {
        const item = itemByKey.get(change.key)
        const target = change.reset ? item?.defaultValue : change.value
        if (!isHighRiskChange(change.key, target)) return null
        return {
          key: change.key,
          label: item?.label || change.key,
          reason: HIGH_RISK_CONFIG_KEYS[change.key],
        }
      })
      .filter((entry): entry is NonNullable<typeof entry> => entry !== null)
  }, [applyReview, itemByKey])

  const reviewImpactSummary = useMemo(
    () => (applyReview ? summarizeRuntimeConfigChanges(applyReview.changes, allItems) : null),
    [applyReview, allItems],
  )

  const activeCategoryMeta =
    selectedCategory === 'all'
      ? {
          title: '全部运行时配置',
          description: `共展示 ${filteredItems.length} / ${allItems.length} 项配置；左侧选择分组可快速定位各领域参数。`,
        }
      : {
          title: CATEGORY_META[selectedCategory]?.title ?? selectedCategory,
          description:
            CATEGORY_META[selectedCategory]?.description ??
            `管理「${selectedCategory}」分组下的 ${filteredItems.length} 项运行时参数。`,
        }

  const revisionColumns: TableColumnsType<RuntimeConfigRevision> = [
    {
      title: '版本',
      dataIndex: 'version',
      key: 'version',
      width: 96,
      render: (value: number) => (
        <Space size={6}>
          <Typography.Text strong>v{value}</Typography.Text>
          {value === observedSnapshot?.version ? <Tag color="blue">当前</Tag> : null}
        </Space>
      ),
    },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      ...tableColumnPresets.status,
      render: (value: string) => <StatusTag value={value} />,
    },
    {
      title: '变更项',
      dataIndex: 'changes',
      key: 'changes',
      width: 100,
      render: (list: RuntimeConfigChange[]) => `${list?.length ?? 0} 项`,
    },
    {
      title: '操作人',
      dataIndex: 'actor',
      key: 'actor',
      width: 160,
      ellipsis: true,
    },
    {
      title: '变更说明',
      dataIndex: 'reason',
      key: 'reason',
      ellipsis: true,
      render: (value?: string) => value || '—',
    },
    {
      title: '时间',
      dataIndex: 'createdAt',
      key: 'createdAt',
      ...tableColumnPresets.datetime,
      render: (value: string) => formatDateTime(value),
    },
    {
      title: '操作',
      ...tableColumnPresets.action,
      render: (_, record) => (
        <TableRowActionMenu
          targetLabel={`版本 v${record.version}`}
          items={[
            {
              key: 'detail',
              label: '详情',
              onClick: () => setActiveRevision(record),
            },
            ...(canRollback && record.version !== observedSnapshot?.version
              ? [
                  {
                    key: 'rollback',
                    icon: <AnimatedIcon name="rotate-ccw" />,
                    label: '回滚到此版本',
                    disabled: editingBlocked,
                    onClick: () => handleRollback(record),
                  },
                ]
              : []),
          ]}
        />
      ),
    },
  ]

  const validationIssues =
    validateMutation.data?.valid === false ? validateMutation.data.issues : []

  if (!permissionsLoading && !canView) {
    return (
      <div className="soha-page soha-runtime-config-page">
        <ContextFeedback showIcon title="无权查看运行时配置" type="warning" />
      </div>
    )
  }

  return (
    <div className="soha-page soha-runtime-config-page">
      {!denied ? (
        <div className="soha-runtime-topbar">
          <div>
            <div className="soha-runtime-topbar__title-row">
              <h2 className="soha-runtime-topbar__title">运行时配置控制台</h2>
              {observedSnapshot ? (
                <Tag color="blue">当前版本 v{observedSnapshot.version}</Tag>
              ) : null}
              {observedSnapshot?.pendingRestart ? (
                <Tag color="warning" icon={<AnimatedIcon name="alert-triangle" />}>
                  存在 {overview.pendingRestart} 项待重启配置
                </Tag>
              ) : null}
            </div>
            <div className="soha-runtime-topbar__subtitle">
              在线管理动态热生效参数、模块开关、AI Gateway 中继策略、认证会话周期与启动配置覆盖。
            </div>
          </div>
          <div className="soha-runtime-topbar__actions">
            <Segmented
              value={viewMode}
              onChange={(value) => setViewMode(value as ViewMode)}
              options={[
                { label: `配置目录 (${allItems.length})`, value: 'config' },
                {
                  label: (
                    <Space size={4}>
                      <AnimatedIcon name="history" />
                      <span>变更历史 ({historyRevisions.length})</span>
                    </Space>
                  ),
                  value: 'history',
                },
              ]}
            />
            <Button
              icon={<AnimatedIcon name="refresh-cw" />}
              loading={snapshotQuery.isFetching}
              onClick={() => {
                void snapshotQuery.refetch()
                void historyQuery.refetch()
              }}
            >
              刷新
            </Button>
          </div>
        </div>
      ) : null}

      <ReadFeedback query={snapshotQuery} label="运行时配置" canRead={canView} />
      {runtimeSnapshot &&
      observedSnapshot &&
      runtimeSnapshot.version !== observedSnapshot.version ? (
        <ContextFeedback
          type="warning"
          title={`服务端已更新为 v${observedSnapshot.version}，保留草稿及原始版本 v${runtimeSnapshot.version}。保存将检查版本冲突；放弃草稿后读取新版。`}
        />
      ) : null}
      {!denied && !applyReview && !rollbackReview ? (
        <>
          {validateMutation.feedback}
          {applyMutation.feedback}
          {rollbackMutation.feedback}
        </>
      ) : null}
      {!denied && checkingHistory ? (
        <ContextFeedback
          type="warning"
          title="请求结果待核对"
          action={<Button onClick={() => setCheckingHistory(false)}>返回原确认</Button>}
        />
      ) : null}

      {denied ? null : (
        <>
          {applyMutation.error && !applyMutation.outcomeUnknown ? (
            <ContextFeedback
              showIcon
              className="soha-runtime-config-alert"
              type="error"
              title="应用配置失败"
              description={applyMutation.error.message}
            />
          ) : null}
          {rollbackMutation.error && !rollbackMutation.outcomeUnknown ? (
            <ContextFeedback
              showIcon
              className="soha-runtime-config-alert"
              type="error"
              title="回滚配置失败"
              description={rollbackMutation.error.message}
            />
          ) : null}
          {validationIssues.length > 0 ? (
            <ContextFeedback
              showIcon
              type="error"
              className="soha-runtime-config-alert"
              title={`配置校验未通过（${validationIssues.length} 个问题）`}
              description={
                <ul>
                  {validationIssues.map((issue) => (
                    <li key={`${issue.key}-${issue.message}`}>
                      <code>{issue.key}</code>: {issue.message}
                    </li>
                  ))}
                </ul>
              }
            />
          ) : null}

          {viewMode === 'history' ? (
            <>
              <ReadFeedback query={historyQuery} label="配置变更历史" canRead={canView} />
              <SettingsAdminTable
                rowKey="id"
                columns={revisionColumns}
                dataSource={historyRevisions}
                loading={historyQuery.isLoading}
                pagination={{ pageSize: 12, showSizeChanger: false }}
              />
            </>
          ) : (
            <>
              <div className="soha-runtime-kpi-grid" role="group" aria-label="配置状态概览筛选">
                {(
                  [
                    {
                      mode: 'all',
                      label: '全部配置项',
                      value: overview.total,
                      hint: `覆盖 ${orderedCategories.length} 个功能分组`,
                    },
                    {
                      mode: 'overridden',
                      label: '已启用运行时覆盖',
                      value: overview.overridden,
                      hint: '优先于静态配置文件',
                    },
                    {
                      mode: 'changed',
                      label: '待保存草稿',
                      value: overview.changed,
                      hint: changes.length > 0 ? '下方操作栏可校验并应用' : '暂无未保存修改',
                    },
                    {
                      mode: 'pending_restart',
                      label: '待重启生效',
                      value: overview.pendingRestart,
                      hint: '已写入持久化，重启服务后激活',
                    },
                    {
                      mode: 'locked',
                      label: '环境变量锁定',
                      value: overview.locked,
                      hint: '由部署环境变量固定为只读',
                    },
                  ] as Array<{ mode: QuickFilterMode; label: string; value: number; hint: string }>
                ).map((card) => {
                  const active = quickFilter === card.mode
                  return (
                    <button
                      key={card.mode}
                      type="button"
                      className={`soha-runtime-kpi-card${active ? ' is-active' : ''}`}
                      aria-pressed={active}
                      onClick={() =>
                        setQuickFilter((current) =>
                          current === card.mode && card.mode !== 'all' ? 'all' : card.mode,
                        )
                      }
                    >
                      <div className="soha-runtime-kpi-card__label">
                        <span>{card.label}</span>
                        {active && card.mode !== 'all' ? <Tag color="blue">筛选中</Tag> : null}
                      </div>
                      <div className="soha-runtime-kpi-card__value">{card.value}</div>
                      <div className="soha-runtime-kpi-card__hint">{card.hint}</div>
                    </button>
                  )
                })}
              </div>

              <div className="soha-runtime-workbench">
                <nav className="soha-runtime-category-rail" aria-label="配置分组导航">
                  <div className="soha-runtime-category-rail__heading">配置分组</div>
                  <button
                    type="button"
                    className={`soha-runtime-category-btn${selectedCategory === 'all' ? ' is-active' : ''}`}
                    onClick={() => setSelectedCategory('all')}
                  >
                    <span className="soha-runtime-category-btn__name">全部分组</span>
                    <span className="soha-runtime-category-btn__meta">
                      {overview.changed > 0 ? (
                        <span
                          className="soha-runtime-category-dot is-changed"
                          title="含未保存修改"
                        />
                      ) : null}
                      <span className="soha-runtime-category-btn__count">{overview.total}</span>
                    </span>
                  </button>
                  {orderedCategories.map((category) => {
                    const stats = overview.byCategory[category]
                    const active = selectedCategory === category
                    return (
                      <button
                        key={category}
                        type="button"
                        className={`soha-runtime-category-btn${active ? ' is-active' : ''}`}
                        onClick={() => setSelectedCategory(category)}
                      >
                        <span className="soha-runtime-category-btn__name">{category}</span>
                        <span className="soha-runtime-category-btn__meta">
                          {stats?.changed ? (
                            <span
                              className="soha-runtime-category-dot is-changed"
                              title={`${stats.changed} 项待保存`}
                            />
                          ) : null}
                          {stats?.pendingRestart ? (
                            <span
                              className="soha-runtime-category-dot is-restart"
                              title={`${stats.pendingRestart} 项待重启`}
                            />
                          ) : null}
                          {stats?.overridden ? (
                            <span
                              className="soha-runtime-category-dot is-overridden"
                              title={`${stats.overridden} 项已覆盖`}
                            />
                          ) : null}
                          <span className="soha-runtime-category-btn__count">
                            {stats?.total ?? 0}
                          </span>
                        </span>
                      </button>
                    )
                  })}
                </nav>

                <main className="soha-runtime-main">
                  <div className="soha-runtime-filter-bar">
                    <Input
                      allowClear
                      className="soha-runtime-filter-bar__search"
                      prefix={<AnimatedIcon name="search" />}
                      placeholder="搜索配置项名称、Key（如 ai_gateway、logger）或说明"
                      value={keyword}
                      onChange={(e) => setKeyword(e.target.value)}
                    />
                    <Select
                      aria-label="按生效方式筛选"
                      className="soha-runtime-filter-bar__select"
                      value={applyModeFilter}
                      onChange={setApplyModeFilter}
                      options={[
                        { label: '全部生效方式', value: 'all' },
                        { label: '立即热生效', value: 'hot' },
                        { label: '服务重配', value: 'reconfigure' },
                        { label: '模块启停', value: 'lifecycle' },
                        { label: '需重启生效', value: 'restart' },
                      ]}
                    />
                    {keyword || applyModeFilter !== 'all' || quickFilter !== 'all' ? (
                      <Button
                        size="small"
                        onClick={() => {
                          setKeyword('')
                          setApplyModeFilter('all')
                          setQuickFilter('all')
                        }}
                      >
                        清除筛选
                      </Button>
                    ) : null}
                  </div>

                  <div className="soha-runtime-category-header">
                    <div>
                      <h3 className="soha-runtime-category-header__title">
                        {activeCategoryMeta.title}
                      </h3>
                      <p className="soha-runtime-category-header__desc">
                        {activeCategoryMeta.description}
                      </p>
                    </div>
                    {selectedCategory === '模块' ? (
                      <Button size="small" onClick={() => setResourceExpanded((prev) => !prev)}>
                        {resourceExpanded ? '收起服务资源监控' : '查看服务资源监控'}
                      </Button>
                    ) : null}
                  </div>

                  {selectedCategory === 'AI 特性' ? (
                    <ContextFeedback
                      showIcon
                      type={aiWorkbenchDraftEnabled ? 'info' : 'warning'}
                      title={
                        aiWorkbenchDraftEnabled
                          ? 'AI 工作台当前已开启，可独立热控制下方各项 AI 子能力'
                          : 'AI 工作台总开关（modules.ai.enabled）当前未启用，下属特性处于暂停状态'
                      }
                      action={
                        !aiWorkbenchDraftEnabled ? (
                          <Button
                            size="small"
                            type="link"
                            onClick={() => setSelectedCategory('模块')}
                          >
                            前往模块开启
                          </Button>
                        ) : undefined
                      }
                    />
                  ) : null}

                  {selectedCategory === '模块' && resourceExpanded ? (
                    <RuntimeResourceOverview query={resourceQuery} />
                  ) : null}

                  {selectedCategory === '计算资源' && computeItems.length > 0 ? (
                    <div className="soha-runtime-section-card">
                      <div>
                        <Typography.Text strong>计算资源工作台联动（容器与虚拟化）</Typography.Text>
                        <div className="soha-runtime-config-row__desc">
                          一键开启或停用 Docker 与虚拟化两个子工作台入口；当前状态：
                          {computeGroupState === 'enabled'
                            ? '全部启用'
                            : computeGroupState === 'partial'
                              ? '部分启用'
                              : '已停用'}
                        </div>
                      </div>
                      <Switch
                        checked={computeGroupState !== 'disabled'}
                        checkedChildren={computeGroupState === 'partial' ? '部分开启' : '全部开启'}
                        unCheckedChildren="已关闭"
                        disabled={editingBlocked || !canApply}
                        onChange={(checked) => updateDraftValues(computeModuleDraft(checked))}
                      />
                    </div>
                  ) : null}

                  {filteredItems.length === 0 ? (
                    <div className="soha-runtime-config-list">
                      <Empty
                        style={{ padding: '36px 16px' }}
                        description="当前筛选条件下没有匹配的运行时配置项"
                      />
                    </div>
                  ) : (
                    <div className="soha-runtime-config-list">
                      {filteredItems.map((item) => {
                        const isReset = resetKeys.has(item.key)
                        const hasDraftValue = item.key in draft
                        const isChanged = changedKeySet.has(item.key)
                        const isOverridden = item.source === 'runtime_override'
                        const isLocked = !item.editable || item.source === 'environment'
                        const isHighRiskKey = item.key in HIGH_RISK_CONFIG_KEYS
                        const currentVal = isReset
                          ? item.defaultValue
                          : hasDraftValue
                            ? draft[item.key]
                            : item.effectiveValue

                        const disabledByWorkbench =
                          isAIWorkbenchChildConfig(item.key) && !aiWorkbenchDraftEnabled
                        const controlDisabled =
                          editingBlocked || !canApply || isLocked || disabledByWorkbench

                        const enumOptions = ENUM_OPTIONS_BY_KEY[item.key]

                        const itemClasses = [
                          'soha-runtime-config-item',
                          isChanged ? 'is-changed' : '',
                          !isChanged && item.pendingRestart ? 'is-pending-restart' : '',
                          !isChanged && isOverridden ? 'is-overridden' : '',
                          isLocked ? 'is-locked' : '',
                        ]
                          .filter(Boolean)
                          .join(' ')

                        return (
                          <div key={item.key} className={itemClasses}>
                            <div className="soha-runtime-config-row__grid">
                              <div className="soha-runtime-config-row__meta">
                                <div className="soha-runtime-config-row__head">
                                  <span className="soha-runtime-config-row__title">
                                    {item.label || item.key}
                                  </span>
                                  <MetadataTag
                                    label={APPLY_MODE_LABEL[item.applyMode]}
                                    tone={APPLY_MODE_TONE[item.applyMode]}
                                  />
                                  {isHighRiskKey ? <Tag color="error">高危</Tag> : null}
                                  {isOverridden ? <Tag color="cyan">已覆盖</Tag> : null}
                                  {isLocked ? <Tag>{SOURCE_LABEL[item.source]}</Tag> : null}
                                  {item.pendingRestart ? (
                                    <Tag color="warning">待重启生效</Tag>
                                  ) : null}
                                  {isReset ? (
                                    <Tag color="purple">待恢复默认</Tag>
                                  ) : isChanged ? (
                                    <Tag color="blue">待保存修改</Tag>
                                  ) : null}
                                  {item.sensitive ? <Tag>只写脱敏</Tag> : null}
                                </div>
                                {item.description ? (
                                  <div className="soha-runtime-config-row__desc">
                                    {item.description}
                                  </div>
                                ) : null}
                                {disabledByWorkbench ? (
                                  <div className="soha-runtime-config-row__desc">
                                    受「AI 工作台」总开关关闭约束，随工作台停用而冻结。
                                  </div>
                                ) : null}
                                <div className="soha-runtime-config-row__keys">
                                  <code className="soha-runtime-key-code">{item.key}</code>
                                  <span className="soha-runtime-config-row__default">
                                    默认: {formatConfigValue(item.defaultValue, item.sensitive)}
                                  </span>
                                </div>
                              </div>

                              <div className="soha-runtime-config-row__control">
                                <div
                                  className={`soha-runtime-config-row__editor-wrap${
                                    item.valueType === 'boolean' && !enumOptions
                                      ? ''
                                      : ' soha-runtime-config-row__editor-wrap--full'
                                  }`}
                                >
                                  {enumOptions ? (
                                    <Select
                                      aria-label={item.label || item.key}
                                      style={{ width: '100%' }}
                                      disabled={controlDisabled}
                                      value={
                                        currentVal !== undefined && currentVal !== null
                                          ? String(currentVal)
                                          : undefined
                                      }
                                      options={[...enumOptions]}
                                      onChange={(val) => updateDraftValue(item.key, val)}
                                    />
                                  ) : item.valueType === 'boolean' ? (
                                    <Switch
                                      aria-label={item.label || item.key}
                                      checked={Boolean(currentVal)}
                                      checkedChildren="已开启"
                                      unCheckedChildren="已关闭"
                                      disabled={controlDisabled}
                                      onChange={(checked) => {
                                        if (item.key === AI_WORKBENCH_CONFIG_KEY) {
                                          updateDraftValues(
                                            aiWorkbenchDraft(allItems, draft, resetKeys, checked),
                                          )
                                          return
                                        }
                                        updateDraftValue(item.key, checked)
                                      }}
                                    />
                                  ) : item.valueType === 'integer' ||
                                    item.valueType === 'number' ? (
                                    <InputNumber
                                      aria-label={item.label || item.key}
                                      style={{ width: '100%' }}
                                      precision={item.valueType === 'integer' ? 0 : undefined}
                                      step={1}
                                      disabled={controlDisabled}
                                      value={typeof currentVal === 'number' ? currentVal : null}
                                      onChange={(val) =>
                                        updateDraftValue(item.key, val === null ? undefined : val)
                                      }
                                    />
                                  ) : item.valueType === 'string_list' ? (
                                    <Select
                                      aria-label={item.label || item.key}
                                      mode="tags"
                                      style={{ width: '100%' }}
                                      tokenSeparators={[',', '\n', ' ']}
                                      disabled={controlDisabled}
                                      placeholder="输入域名或主机后回车添加"
                                      value={normalizeStringList(currentVal)}
                                      onChange={(vals) => updateDraftValue(item.key, vals)}
                                    />
                                  ) : item.sensitive ? (
                                    <Input.Password
                                      aria-label={item.label || item.key}
                                      disabled={controlDisabled}
                                      placeholder="输入新密钥（仅写入，不回显）"
                                      value={
                                        typeof draft[item.key] === 'string'
                                          ? (draft[item.key] as string)
                                          : ''
                                      }
                                      onChange={(e) =>
                                        updateDraftValue(item.key, e.target.value || undefined)
                                      }
                                    />
                                  ) : (
                                    <Input
                                      aria-label={item.label || item.key}
                                      disabled={controlDisabled}
                                      value={
                                        currentVal !== undefined && currentVal !== null
                                          ? String(currentVal)
                                          : ''
                                      }
                                      onChange={(e) => updateDraftValue(item.key, e.target.value)}
                                    />
                                  )}
                                </div>

                                <div className="soha-runtime-config-row__actions">
                                  {isChanged || hasDraftValue || isReset ? (
                                    <Button
                                      size="small"
                                      icon={<AnimatedIcon name="undo-2" />}
                                      onClick={() => revertItemDraft(item.key)}
                                    >
                                      撤销修改
                                    </Button>
                                  ) : isOverridden && !controlDisabled ? (
                                    <Button size="small" onClick={() => markReset(item.key)}>
                                      恢复默认
                                    </Button>
                                  ) : null}
                                </div>
                              </div>
                            </div>
                          </div>
                        )
                      })}
                    </div>
                  )}
                </main>
              </div>
            </>
          )}

          {changes.length > 0 && viewMode === 'config' ? (
            <div className="soha-runtime-action-dock" role="region" aria-label="未保存变更操作栏">
              <div className="soha-runtime-action-dock__summary">
                <Typography.Text strong>已暂存 {changes.length} 项变更</Typography.Text>
                {changeSummary.hot > 0 ? <Tag color="cyan">热生效 {changeSummary.hot}</Tag> : null}
                {changeSummary.reconfigure > 0 ? (
                  <Tag color="blue">服务重配 {changeSummary.reconfigure}</Tag>
                ) : null}
                {changeSummary.lifecycle > 0 ? (
                  <Tag color="purple">模块启停 {changeSummary.lifecycle}</Tag>
                ) : null}
                {changeSummary.restart > 0 ? (
                  <Tag color="warning">需重启 {changeSummary.restart}</Tag>
                ) : null}
              </div>
              <div className="soha-runtime-action-dock__buttons">
                <Button onClick={discardAllDrafts} disabled={editingBlocked}>
                  放弃全部草稿
                </Button>
                <Button
                  loading={validateMutation.isPending}
                  disabled={!canValidate || editingBlocked}
                  onClick={handleValidate}
                >
                  校验变更
                </Button>
                <Button
                  type="primary"
                  loading={applyMutation.isPending}
                  disabled={!canApply || editingBlocked}
                  onClick={handleOpenApplyReview}
                >
                  预览并应用变更
                </Button>
              </div>
            </div>
          ) : null}
        </>
      )}

      <Modal
        title="确认应用运行时配置变更"
        open={!denied && !checkingHistory && Boolean(applyReview)}
        width={680}
        destroyOnHidden
        style={viewportModalStyle}
        styles={operationModalStyles}
        okText="校验并应用"
        cancelText="取消"
        closable={!writeBlocked}
        keyboard={!writeBlocked}
        mask={{ closable: false }}
        cancelButtonProps={{ disabled: writeBlocked }}
        okButtonProps={{
          disabled:
            blocked || !canApply || Boolean(applyMutation.data && resultError(applyMutation.data)),
        }}
        confirmLoading={validateMutation.isPending || applyMutation.isPending}
        onCancel={() => {
          if (!writeBlocked) setApplyReview(null)
        }}
        onOk={() => void submitApply()}
      >
        {applyReview ? (
          <div className="soha-runtime-config-confirm">
            {reviewHighRiskChanges.length > 0 ? (
              <ContextFeedback
                showIcon
                type="error"
                title="包含高危安全/网络配置变更"
                description={
                  <ul>
                    {reviewHighRiskChanges.map((entry) => (
                      <li key={entry.key}>
                        <strong>{entry.label}</strong> (<code>{entry.key}</code>): {entry.reason}
                      </li>
                    ))}
                  </ul>
                }
              />
            ) : null}

            {reviewImpactSummary && reviewImpactSummary.restart > 0 ? (
              <ContextFeedback
                showIcon
                type="warning"
                title={`包含 ${reviewImpactSummary.restart} 项重启生效配置`}
                description="新值将在应用后持久化并标记为「待重启生效」，需重启 control plane 进程后正式接管。"
              />
            ) : null}

            <div className="soha-runtime-config-confirm__list">
              {applyReview.changes.map((change) => {
                const item = itemByKey.get(change.key)
                const beforeText = formatConfigValue(item?.effectiveValue, item?.sensitive)
                const afterText = change.reset
                  ? `${formatConfigValue(item?.defaultValue, item?.sensitive)}（恢复默认）`
                  : formatConfigValue(change.value, item?.sensitive)
                return (
                  <div key={change.key} className="soha-runtime-config-confirm__row">
                    <div>
                      <Typography.Text strong>{item?.label || change.key}</Typography.Text>{' '}
                      <code className="soha-runtime-key-code">{change.key}</code>
                    </div>
                    <Space size={6}>
                      <Typography.Text type="secondary">{beforeText}</Typography.Text>
                      <span>→</span>
                      <Typography.Text strong>{afterText}</Typography.Text>
                    </Space>
                  </div>
                )
              })}
            </div>

            <div>
              <Typography.Text strong>变更原因（可选，写入审计记录）</Typography.Text>
              <Input.TextArea
                disabled={writeBlocked}
                rows={2}
                placeholder="例如：开启 AI Gateway Fake-IP 上游访问以联调本地代理"
                value={applyReason}
                onChange={(e) => setApplyReason(e.target.value)}
                style={{ marginTop: 6 }}
              />
            </div>
          </div>
        ) : null}
        {validateMutation.feedback}
        {applyMutation.feedback}
        {applyMutation.outcomeUnknown ? <Button onClick={checkHistory}>查看变更历史</Button> : null}
        {applyMutation.data ? (
          <Button
            onClick={() => {
              setActiveRevision(applyMutation.data.revision)
              setApplyReview(null)
            }}
          >
            查看返回版本
          </Button>
        ) : null}
      </Modal>

      <Modal
        title={`确认回滚至版本 v${rollbackReview?.revision.version ?? ''}`}
        open={!denied && !checkingHistory && Boolean(rollbackReview)}
        width={520}
        destroyOnHidden
        style={viewportModalStyle}
        styles={operationModalStyles}
        okText="确认回滚"
        closable={!writeBlocked}
        keyboard={!writeBlocked}
        mask={{ closable: false }}
        cancelButtonProps={{ disabled: writeBlocked }}
        okButtonProps={{
          danger: true,
          disabled:
            blocked ||
            !canRollback ||
            Boolean(rollbackMutation.data && resultError(rollbackMutation.data)),
        }}
        cancelText="取消"
        confirmLoading={rollbackMutation.isPending}
        onCancel={() => {
          if (!writeBlocked) setRollbackReview(null)
        }}
        onOk={() => void submitRollback()}
      >
        <div className="soha-runtime-config-confirm">
          <ContextFeedback
            showIcon
            type="warning"
            title={`将从版本 v${rollbackReview?.expectedVersion ?? ''} 回滚到 v${rollbackReview?.revision.version ?? ''}`}
            description="回滚会生成一个新的历史修订版本并重新触发受影响组件的热更新；若包含重启类键，仍需重启后生效。"
          />
          <div>
            <Typography.Text strong>回滚说明（可选）</Typography.Text>
            <Input.TextArea
              disabled={writeBlocked}
              rows={2}
              placeholder="输入回滚原因，便于后续审计排查"
              value={rollbackReason}
              onChange={(e) => setRollbackReason(e.target.value)}
              style={{ marginTop: 6 }}
            />
          </div>
        </div>
        {rollbackMutation.feedback}
        {rollbackMutation.outcomeUnknown ? (
          <Button onClick={checkHistory}>查看变更历史</Button>
        ) : null}
        {rollbackMutation.data ? (
          <Button
            onClick={() => {
              setActiveRevision(rollbackMutation.data.revision)
              setRollbackReview(null)
            }}
          >
            查看返回版本
          </Button>
        ) : null}
      </Modal>

      <RuntimeConfigurationHistoryDrawer
        applicationId={
          [applyMutation.data, rollbackMutation.data].find(
            (result) => result && result.revision.id === activeRevision?.id,
          )?.application.id
        }
        canRollback={
          canRollback && !editingBlocked && activeRevision?.version !== observedSnapshot?.version
        }
        items={allItems}
        open={!denied && !queryAccessDenied(historyQuery) && Boolean(activeRevision)}
        revision={activeRevision}
        rollingBack={rollbackMutation.isPending}
        onClose={() => setActiveRevision(null)}
        onRollback={handleRollback}
      />
    </div>
  )
}
