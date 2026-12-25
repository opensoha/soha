import { KubernetesResourceTable } from '@/features/platform/shared/kubernetes-resource-table'
import {
  ResourceNameLink,
  ResourceNamespaceCell,
  ResourceStatusCell,
} from '@/features/platform/shared/resource-table-cells'
import { getNamespacedResourceKey } from '@/features/platform/shared/use-kubernetes-resource-actions'
import { AdminTable } from '@/components/admin-table'
import { ManagementTableToolbar } from '@/components/management-list'
import { TABLE_ACTIONS_COLUMN_CLASS_NAME } from '@/components/resource-actions'
import { hasAllowedAction } from '@/features/auth'
import { encodeAIContextForElement, useAIPageContext } from '@/features/copilot'
import {
  useClusterCapability,
  type ClusterCapabilityDecision,
} from '@/features/platform/cluster-capabilities'
import { useKubernetesResourceStream } from '@/features/platform/shared/resource-stream'
import { KubernetesResourceActionsMenu } from '@/features/platform/shared/kubernetes-resource-actions-menu'
import { ResourceStreamStatus } from '@/features/platform/shared/resource-stream-status'
import {
  platformBatchReceipt,
  platformBatchUnknown,
  platformResourceTarget,
  usePlatformMutation,
} from '@/features/platform/shared/use-platform-mutation'
import type { BatchRollbackDraft } from '@/features/platform/workloads-model'
import { buildWorkloadDetailPath, getDeploymentHealth } from '@/features/platform/workloads-model'
import '@/features/platform/workloads/styles.css'
import { ResourceNamespaceSelect } from '@/features/platform/shared/resource-namespace-select'
import { ResourceSearchInput } from '@/features/platform/shared/resource-search-input'
import {
  matchesCompiledSearch,
  useResourceSearch,
} from '@/features/platform/shared/resource-search'
import {
  ResourceNamespaceProvider,
  useResourceNamespaces,
} from '@/features/platform/shared/use-resource-namespaces'
import { useI18n } from '@/i18n'
import { usePlatformScopeStore } from '@/stores/platform-scope-store'
import { toScopeKey } from '@/types'
import { readableQueryData } from '@/utils/query-feedback'
import { formatAgeSeconds, formatDateTime } from '@/utils/time'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import type { MenuProps, TableColumnsType } from 'antd'
import { Button, InputNumber, Modal, Select, Spin, Typography } from 'antd'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { workloadKeys } from '../shared/keys'
import {
  WorkloadRefreshButton,
  WorkloadTableEmpty,
  useWorkloadTableDensity,
} from '../shared/list-controls'
import { WorkloadQuickEditModal } from '../shared/workload-quick-edit-modal'
import {
  listDeploymentRollouts,
  restartDeployment,
  rollbackDeployment,
  scaleDeployment,
} from './api'
import { deploymentMutations } from './mutations'
import { deploymentQueries } from './queries'
import type { Deployment, DeploymentTarget } from './types'
import { AnimatedIcon } from '@/components/animated-icon'
import { operationModalStyles, viewportModalStyle } from '@/components/modal-styles'

const { Text } = Typography
const WORKLOAD_ACTIONS_COLUMN_CLASS_NAME = `${TABLE_ACTIONS_COLUMN_CLASS_NAME} soha-workload-actions-column`

type DeploymentBatch<T = Deployment> = {
  items: T[]
  clusterId: string | null
  selectionScope: string
}

type RollbackItem = BatchRollbackDraft & { uid?: string }

type RollbackDraft = {
  requestId: symbol
  clusterId: string
  selectionScope: string
  scopeIdentity: { key: string }
  items?: RollbackItem[]
  error?: string
}

function batchTarget(
  batch: { clusterId: string | null },
  item: { name: string; namespace: string },
) {
  return { name: item.name, scope: toScopeKey(batch.clusterId, item.namespace) }
}

function batchTargets(batch: DeploymentBatch<{ name: string; namespace: string }>) {
  return batch.items.map((item) => platformResourceTarget(batchTarget(batch, item)))
}

function actionLabel(label: string, reason?: string) {
  return reason ? (
    <span className="soha-kubernetes-action-menu-label">
      <span>{label}</span>
      <span className="soha-kubernetes-action-menu-reason">{reason}</span>
    </span>
  ) : (
    label
  )
}

function buildWorkloadActionColumn({
  capability,
  blocked,
  deleteMutation,
  editCapability,
  localeCode,
  onEdit,
  onRestart,
  onRollback,
  onScale,
  onDelete,
  restartMutation,
  rollbackMutation,
}: {
  capability: Pick<ClusterCapabilityDecision, 'disabled' | 'reason'>
  blocked: boolean
  deleteMutation: { isPending: boolean; variables?: DeploymentTarget }
  editCapability: Pick<ClusterCapabilityDecision, 'disabled' | 'reason'>
  localeCode: 'zh_CN' | 'en_US'
  onEdit: (record: Deployment) => void
  onRestart: (record: Deployment) => void
  onRollback: (record: Deployment) => void
  onScale: (record: Deployment) => void
  onDelete: (record: Deployment) => void
  restartMutation: { isPending: boolean; variables?: DeploymentTarget }
  rollbackMutation: { isPending: boolean; variables?: DeploymentTarget }
}): TableColumnsType<Deployment>[number] {
  const zh = localeCode === 'zh_CN'
  return {
    fixed: 'right',
    title: '',
    dataIndex: 'name',
    key: 'actions',
    width: 64,
    align: 'center',
    onHeaderCell: () => ({ className: WORKLOAD_ACTIONS_COLUMN_CLASS_NAME }),
    onCell: () => ({ className: WORKLOAD_ACTIONS_COLUMN_CLASS_NAME }),
    render: (name: string, record: Deployment) => {
      const pending = (mutation: { isPending: boolean; variables?: DeploymentTarget }) =>
        mutation.isPending &&
        mutation.variables?.name === name &&
        mutation.variables.scope.namespace === record.namespace
      const entries = [
        {
          key: 'update',
          label: zh ? '编辑' : 'Edit',
          icon: <AnimatedIcon name="file-pen" />,
          capability: editCapability,
          run: onEdit,
        },
        {
          key: 'restart',
          label: zh ? '重启' : 'Restart',
          icon: pending(restartMutation) ? (
            <AnimatedIcon name="loader" spin />
          ) : (
            <AnimatedIcon name="refresh-cw" />
          ),
          capability,
          run: onRestart,
        },
        {
          key: 'scale',
          label: zh ? '扩缩' : 'Scale',
          icon: <AnimatedIcon name="pencil" />,
          capability,
          run: onScale,
        },
        {
          key: 'rollback',
          label: zh ? '回滚' : 'Rollback',
          icon: pending(rollbackMutation) ? (
            <AnimatedIcon name="loader" spin />
          ) : (
            <AnimatedIcon name="undo-2" />
          ),
          capability,
          run: onRollback,
        },
        {
          key: 'delete',
          label: zh ? '删除' : 'Delete',
          icon: pending(deleteMutation) ? (
            <AnimatedIcon name="loader" spin />
          ) : (
            <AnimatedIcon name="trash-2" />
          ),
          capability,
          run: onDelete,
        },
      ].filter(
        (entry) =>
          hasAllowedAction(record.allowedActions, entry.key) &&
          (entry.key !== 'delete' || record.uid),
      )
      const items: MenuProps['items'] = entries.flatMap((entry, index) => [
        ...(entry.key === 'delete' && index > 0
          ? [{ key: 'delete-divider', type: 'divider' as const }]
          : []),
        {
          key: entry.key,
          label:
            blocked || entry.capability.disabled
              ? actionLabel(entry.label, entry.capability.reason)
              : entry.label,
          icon: entry.icon,
          danger: entry.key === 'delete',
          disabled: blocked || entry.capability.disabled,
        },
      ])
      return (
        <KubernetesResourceActionsMenu
          resourceLabel="Deployment"
          name={name}
          localeCode={localeCode}
          items={items}
          onSelect={(key) => {
            const entry = entries.find((item) => item.key === key)
            if (entry && !blocked && !entry.capability.disabled) entry.run(record)
          }}
        />
      )
    },
  }
}

/* ─── Deployments ─── */

export function WorkloadsDeploymentsPage() {
  const { t, localeCode } = useI18n()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { clusterId } = usePlatformScopeStore()
  const resourceNamespace = useResourceNamespaces('workloads:deployments')
  const namespace = resourceNamespace.namespacesParam
  const listScope = toScopeKey(clusterId, namespace)
  const deploymentQueryOptions = deploymentQueries.list(listScope)
  const deploymentStream = useKubernetesResourceStream({
    clusterId,
    namespaces: namespace,
    kinds: ['Deployment', 'ReplicaSet', 'Pod', 'Event'],
    eventDebounceMs: 250,
    onEvent: () =>
      void queryClient.invalidateQueries({ queryKey: deploymentQueryOptions.queryKey }),
    onFallback: () => {
      if (queryClient.getQueryState(deploymentQueryOptions.queryKey)?.status !== 'error')
        void queryClient.invalidateQueries({ queryKey: deploymentQueryOptions.queryKey })
    },
    onResyncRequired: () =>
      queryClient.invalidateQueries({ queryKey: deploymentQueryOptions.queryKey }),
  })
  const deploymentsQuery = useQuery(deploymentQueryOptions)
  const visibleDeploymentsQueryData = readableQueryData(deploymentsQuery)
  const [scaleTarget, setScaleTarget] = useState<{
    name: string
    namespace: string
    replicas: number
  } | null>(null)
  const [editTarget, setEditTarget] = useState<Deployment | null>(null)
  const search = useResourceSearch()
  const selectionScope = JSON.stringify([clusterId, namespace])
  const activeScopeRef = useRef(selectionScope)
  activeScopeRef.current = selectionScope
  const rollbackScope = useMemo(() => ({ key: selectionScope }), [selectionScope])
  const activeRollbackScope = useRef(rollbackScope)
  activeRollbackScope.current = rollbackScope
  const [selection, setSelection] = useState({ scope: selectionScope, keys: [] as string[] })
  const setSelectedDeploymentKeys = useCallback(
    (keys: string[]) => setSelection({ scope: selectionScope, keys }),
    [selectionScope],
  )
  const [deleteTarget, setDeleteTarget] = useState<
    (DeploymentTarget & { selectionScope: string }) | null
  >(null)
  const [batchScaleDraft, setBatchScaleDraft] = useState<{
    scope: string
    clusterId: string | null
    items: Deployment[]
    replicas: number
  } | null>(null)
  const [batchRollbackDraft, setBatchRollbackDraft] = useState<RollbackDraft | null>(null)
  const currentRollback =
    batchRollbackDraft?.scopeIdentity === rollbackScope ? batchRollbackDraft : null
  const batchRollbackLoading = Boolean(
    currentRollback && !currentRollback.items && !currentRollback.error,
  )
  const { densityButton, tableSize } = useWorkloadTableDensity(localeCode)
  const workloadMutationCapability = useClusterCapability('workload.mutations', localeCode)
  const yamlApplyCapability = useClusterCapability('resource.yaml.apply', localeCode)
  const workloadMutationDisabled = workloadMutationCapability.disabled

  useEffect(() => {
    setDeleteTarget(null)
    setBatchScaleDraft(null)
    setBatchRollbackDraft(null)
    setScaleTarget(null)
    setEditTarget(null)
  }, [selectionScope])

  const deployments = visibleDeploymentsQueryData ?? []
  const canConfirmDelete = Boolean(
    deleteTarget?.selectionScope === selectionScope &&
    deleteTarget.uid &&
    deployments.some(
      (item) =>
        item.name === deleteTarget?.name &&
        item.namespace === deleteTarget?.scope.namespace &&
        item.uid === deleteTarget.uid &&
        hasAllowedAction(item.allowedActions, 'delete'),
    ),
  )
  const isLoading = deploymentsQuery.isLoading
  const canShowActions = deployments.some((item) =>
    ['update', 'restart', 'scale', 'rollback', 'delete'].some((action) =>
      hasAllowedAction(item.allowedActions, action),
    ),
  )
  const canSelectDeployments =
    !workloadMutationDisabled &&
    deployments.some((item) =>
      ['restart', 'scale', 'rollback'].some((action) =>
        hasAllowedAction(item.allowedActions, action),
      ),
    )
  const targetFor = useCallback(
    (name: string, targetNamespace: string) => ({
      name,
      scope: toScopeKey(clusterId, targetNamespace),
    }),
    [clusterId],
  )
  useAIPageContext({
    sourceWorkbench: 'platform',
    sourceTitle: localeCode === 'zh_CN' ? 'Deployments 列表' : 'Deployments',
    entityKind: 'kubernetes.deployment.list',
    entityName: 'Deployments',
    clusterId: clusterId ?? undefined,
    namespace: namespace ?? undefined,
    timeRangeMinutes: 60,
    visibleFilters: { searchKeyword: search.keyword, regexMode: search.regexMode },
    pinnedData: { total: deployments.length },
    promptHint:
      localeCode === 'zh_CN'
        ? '分析当前 Deployment 列表的健康状态、重启、滚动发布和相关事件。'
        : 'Analyze Deployment health, restarts, rollouts, and related events in this list.',
  })

  const restartMutation = usePlatformMutation(deploymentMutations.restart(queryClient), {
    label: ['重启工作负载', 'Restart workload'],
    target: platformResourceTarget,
  })
  const scaleMutation = usePlatformMutation(deploymentMutations.scale(queryClient), {
    label: ['调整副本数', 'Scale workload'],
    target: platformResourceTarget,
  })
  const rollbackMutation = usePlatformMutation(deploymentMutations.rollback(queryClient), {
    label: ['回滚资源', 'Roll back resource'],
    target: platformResourceTarget,
  })
  const deleteMutation = usePlatformMutation(deploymentMutations.remove(queryClient), {
    label: ['删除资源', 'Delete resource'],
    target: platformResourceTarget,
  })

  const batchRestartMutation = usePlatformMutation(
    {
      mutationFn: async (batch: DeploymentBatch) =>
        Promise.allSettled(batch.items.map((item) => restartDeployment(batchTarget(batch, item)))),
      onSuccess: (results, batch) => {
        if (batch.selectionScope === activeScopeRef.current)
          setSelection({
            scope: batch.selectionScope,
            keys: batch.items
              .filter((_item, index) => results[index].status === 'rejected')
              .map((item) => `${item.namespace}/${item.name}`),
          })
        void queryClient.invalidateQueries({ queryKey: workloadKeys.resource('deployments') })
      },
    },
    {
      label: ['批量重启 Deployment', 'Restart Deployments'],
      target: (batch) => batchTargets(batch).join(' · '),
      resultError: platformBatchUnknown,
      receipt: (results, batch) => platformBatchReceipt(results, batchTargets(batch), localeCode),
    },
  )

  const batchScaleMutation = usePlatformMutation(
    {
      mutationFn: async (batch: DeploymentBatch & { replicas: number }) =>
        Promise.allSettled(
          batch.items.map((item) =>
            scaleDeployment({ ...batchTarget(batch, item), replicas: batch.replicas }),
          ),
        ),
      onSuccess: (results, batch) => {
        const failed = batch.items.filter((_item, index) => results[index].status === 'rejected')
        if (batch.selectionScope === activeScopeRef.current) {
          if (!failed.length) setBatchScaleDraft(null)
          else
            setBatchScaleDraft((current) =>
              current?.scope === batch.selectionScope ? { ...current, items: failed } : current,
            )
          setSelection({
            scope: batch.selectionScope,
            keys: failed.map((item) => `${item.namespace}/${item.name}`),
          })
        }
        void queryClient.invalidateQueries({ queryKey: workloadKeys.resource('deployments') })
      },
    },
    {
      label: ['批量调整 Deployment 副本数', 'Scale Deployments'],
      target: (batch) => batchTargets(batch).join(' · '),
      resultError: platformBatchUnknown,
      receipt: (results, batch) => platformBatchReceipt(results, batchTargets(batch), localeCode),
    },
  )

  const batchRollbackMutation = usePlatformMutation(
    {
      mutationFn: async (batch: RollbackDraft & { items: RollbackItem[] }) => {
        if (!batch.items.length || batch.items.some((item) => !item.revision))
          throw new Error(
            localeCode === 'zh_CN'
              ? '请为每一个 Deployment 选择回滚 Revision'
              : 'Select a rollback revision for every Deployment',
          )
        return Promise.allSettled(
          batch.items.map((item) =>
            rollbackDeployment({ ...batchTarget(batch, item), revision: item.revision }),
          ),
        )
      },
      onSuccess: (results, batch) => {
        if (batch.scopeIdentity === activeRollbackScope.current) {
          const failed = batch.items.filter((_item, index) => results[index].status === 'rejected')
          const succeededKeys = new Set(
            batch.items
              .filter((_item, index) => results[index].status === 'fulfilled')
              .map((item) => item.key),
          )
          setBatchRollbackDraft((current) =>
            current?.requestId === batch.requestId
              ? failed.length
                ? { ...current, items: failed }
                : null
              : current,
          )
          setSelection((current) =>
            current.scope === batch.selectionScope
              ? { ...current, keys: current.keys.filter((key) => !succeededKeys.has(key)) }
              : current,
          )
        }
        void queryClient.invalidateQueries({ queryKey: workloadKeys.resource('deployments') })
      },
    },
    {
      label: ['批量回滚 Deployment', 'Roll back Deployments'],
      target: (batch) => batchTargets(batch).join(' · '),
      resultError: platformBatchUnknown,
      receipt: (results, batch) => platformBatchReceipt(results, batchTargets(batch), localeCode),
    },
  )
  const platformWriteBlocked =
    restartMutation.blocked ||
    scaleMutation.blocked ||
    rollbackMutation.blocked ||
    deleteMutation.blocked ||
    batchRestartMutation.blocked ||
    batchScaleMutation.blocked ||
    batchRollbackMutation.blocked

  const filteredDeployments = useMemo(
    () =>
      deployments.filter((item) => {
        const health = getDeploymentHealth(item)
        return matchesCompiledSearch([item.name, item.namespace, health], search.compiled)
      }),
    [deployments, search.compiled],
  )

  // Scope and current matches own selection; hidden/deleted resources cannot be batch targets.
  const selectedDeployments = useMemo(
    () =>
      selection.scope === selectionScope
        ? filteredDeployments.filter((item) =>
            selection.keys.includes(`${item.namespace}/${item.name}`),
          )
        : [],
    [filteredDeployments, selection, selectionScope],
  )
  const selectedDeploymentKeys = useMemo(
    () => selectedDeployments.map(getNamespacedResourceKey),
    [selectedDeployments],
  )
  const canConfirmBatchScale = Boolean(
    batchScaleDraft?.scope === selectionScope &&
    batchScaleDraft.items.length &&
    batchScaleDraft.items.every((target) =>
      deployments.some(
        (item) =>
          item.namespace === target.namespace &&
          item.name === target.name &&
          hasAllowedAction(item.allowedActions, 'scale'),
      ),
    ),
  )
  const canBatchRestart =
    selectedDeployments.length > 0 &&
    !workloadMutationDisabled &&
    selectedDeployments.every((item) => hasAllowedAction(item.allowedActions, 'restart'))
  const canBatchScale =
    selectedDeployments.length > 0 &&
    !workloadMutationDisabled &&
    selectedDeployments.every((item) => hasAllowedAction(item.allowedActions, 'scale'))
  const canBatchRollback =
    selectedDeployments.length > 0 &&
    !workloadMutationDisabled &&
    selectedDeployments.every((item) => hasAllowedAction(item.allowedActions, 'rollback'))
  const canConfirmBatchRollback = Boolean(
    !workloadMutationDisabled &&
    !platformWriteBlocked &&
    currentRollback?.items?.length &&
    currentRollback.items.every(
      (target) =>
        target.revision &&
        selectedDeployments.some(
          (item) =>
            item.namespace === target.namespace &&
            item.name === target.name &&
            item.uid === target.uid &&
            hasAllowedAction(item.allowedActions, 'rollback'),
        ),
    ),
  )
  const batchMutationDisabledReason = workloadMutationDisabled
    ? workloadMutationCapability.reason
    : localeCode === 'zh_CN'
      ? '部分所选资源不允许此操作。'
      : 'Some selected resources do not allow this action.'

  const openBatchRollbackModal = async () => {
    if (!clusterId || !canBatchRollback || platformWriteBlocked || batchRollbackLoading) return
    const requestId = Symbol()
    setBatchRollbackDraft({ requestId, clusterId, selectionScope, scopeIdentity: rollbackScope })
    try {
      const drafts = await Promise.all(
        selectedDeployments.map(async (item) => {
          const histories = await listDeploymentRollouts(targetFor(item.name, item.namespace))
          const options = histories
            .filter((history) => history.revision)
            .map((history) => ({
              value: history.revision,
              label: `${history.revision}${history.createdAt ? ` · ${formatDateTime(history.createdAt)}` : ''}`,
            }))
          return {
            key: `${item.namespace}/${item.name}`,
            name: item.name,
            namespace: item.namespace,
            uid: item.uid,
            options,
            revision: options[1]?.value ?? options[0]?.value ?? '',
          } satisfies RollbackItem
        }),
      )
      setBatchRollbackDraft((current) =>
        current?.requestId === requestId ? { ...current, items: drafts } : current,
      )
    } catch (err) {
      const error = err instanceof Error ? err.message : String(err)
      setBatchRollbackDraft((current) =>
        current?.requestId === requestId ? { ...current, error } : current,
      )
    }
  }

  const {
    isPending: restartMutationIsPending,
    variables: restartMutationVariables,
    mutate: restartMutationMutate,
  } = restartMutation
  const {
    isPending: rollbackMutationIsPending,
    variables: rollbackMutationVariables,
    mutate: rollbackMutationMutate,
  } = rollbackMutation
  const {
    isPending: deleteMutationIsPending,
    variables: deleteMutationVariables,
    reset: deleteMutationReset,
  } = deleteMutation

  const columns = useMemo<TableColumnsType<Deployment>>(
    () => [
      {
        title: localeCode === 'zh_CN' ? '名称' : 'Name',
        dataIndex: 'name',
        render: (name: string, record: Deployment) => (
          <ResourceNameLink
            name={name}
            to={buildWorkloadDetailPath('deployments', name, record.namespace, clusterId)}
            onNavigate={navigate}
          />
        ),
      },
      {
        title: t('common.namespace', 'Namespace'),
        dataIndex: 'namespace',
        render: (value: string) => <ResourceNamespaceCell namespace={value} />,
      },
      {
        title: localeCode === 'zh_CN' ? '状态' : 'Status',
        dataIndex: 'health',
        key: 'health',
        width: 120,
        sorter: (left, right) =>
          getDeploymentHealth(left).localeCompare(getDeploymentHealth(right)),
        render: (_: unknown, record: Deployment) => (
          <ResourceStatusCell value={getDeploymentHealth(record)} />
        ),
      },
      {
        title: localeCode === 'zh_CN' ? '就绪' : 'Ready',
        dataIndex: 'readyReplicas',
        width: 88,
        render: (_: number, record: Deployment) =>
          `${record.readyReplicas}/${record.desiredReplicas}`,
      },
      {
        title: localeCode === 'zh_CN' ? '已更新' : 'Up-to-date',
        dataIndex: 'updatedReplicas',
        width: 96,
      },
      { title: localeCode === 'zh_CN' ? '可用' : 'Available', dataIndex: 'available', width: 88 },
      {
        title: t('common.age', '时长'),
        dataIndex: 'ageSeconds',
        width: 104,
        render: (value: number) => formatAgeSeconds(value),
      },
      buildWorkloadActionColumn({
        capability: {
          disabled: workloadMutationCapability.disabled,
          reason: workloadMutationCapability.reason,
        },
        blocked: platformWriteBlocked,
        deleteMutation: { isPending: deleteMutationIsPending, variables: deleteMutationVariables },
        editCapability: {
          disabled: yamlApplyCapability.disabled,
          reason: yamlApplyCapability.reason,
        },
        localeCode,
        onEdit: (record) => setEditTarget(record),
        onRestart: (record) => restartMutationMutate(targetFor(record.name, record.namespace), {}),
        onRollback: (record) =>
          rollbackMutationMutate(targetFor(record.name, record.namespace), {}),
        onDelete: (record) => {
          deleteMutationReset()
          setDeleteTarget({
            ...targetFor(record.name, record.namespace),
            uid: record.uid,
            selectionScope,
          })
        },
        onScale: (record) =>
          setScaleTarget({
            name: record.name,
            namespace: record.namespace,
            replicas: record.desiredReplicas,
          }),
        restartMutation: {
          isPending: restartMutationIsPending,
          variables: restartMutationVariables,
        },
        rollbackMutation: {
          isPending: rollbackMutationIsPending,
          variables: rollbackMutationVariables,
        },
      }),
    ],
    [
      localeCode,
      t,
      clusterId,
      navigate,
      targetFor,
      selectionScope,
      platformWriteBlocked,
      workloadMutationCapability.disabled,
      workloadMutationCapability.reason,
      yamlApplyCapability.disabled,
      yamlApplyCapability.reason,
      restartMutationIsPending,
      restartMutationVariables,
      restartMutationMutate,
      rollbackMutationIsPending,
      rollbackMutationVariables,
      rollbackMutationMutate,
      deleteMutationIsPending,
      deleteMutationVariables,
      deleteMutationReset,
    ],
  )

  const rowProps = useCallback(
    (record: Deployment) => ({
      'data-ai-context': encodeAIContextForElement({
        sourceWorkbench: 'platform',
        sourceRoute: buildWorkloadDetailPath(
          'deployments',
          record.name,
          record.namespace,
          clusterId,
        ),
        sourceTitle: `Deployment ${record.name}`,
        entityKind: 'kubernetes.deployment',
        entityName: record.name,
        clusterId: clusterId ?? undefined,
        namespace: record.namespace,
        workload: record.name,
        timeRangeMinutes: 60,
      }),
    }),
    [clusterId],
  )
  const tableEmpty = useMemo(
    () => (
      <WorkloadTableEmpty
        clusterId={clusterId}
        filteredCount={filteredDeployments.length}
        localeCode={localeCode}
        resourceLabel="Deployments"
        totalCount={deployments.length}
      />
    ),
    [clusterId, filteredDeployments.length, localeCode, deployments.length],
  )
  const visibleColumns = useMemo(
    () => (canShowActions ? columns : columns.filter((column) => column.key !== 'actions')),
    [columns, canShowActions],
  )
  const rowSelection = useMemo(
    () =>
      canSelectDeployments
        ? {
            getCheckboxProps: () => ({
              disabled: platformWriteBlocked || batchRollbackLoading,
            }),
            selectedRowKeys: selectedDeploymentKeys,
            onChange: (selectedRowKeys: string[]) => setSelectedDeploymentKeys(selectedRowKeys),
          }
        : undefined,
    [
      canSelectDeployments,
      platformWriteBlocked,
      batchRollbackLoading,
      selectedDeploymentKeys,
      setSelectedDeploymentKeys,
    ],
  )

  const batchActions = [
    {
      key: 'restart',
      label: localeCode === 'zh_CN' ? '批量重启' : 'Restart selected',
      icon: <AnimatedIcon name="refresh-cw" />,
      allowed: canBatchRestart,
      run: () =>
        batchRestartMutation.mutate({ items: selectedDeployments, clusterId, selectionScope }),
    },
    {
      key: 'scale',
      label: localeCode === 'zh_CN' ? '批量扩缩' : 'Scale selected',
      icon: <AnimatedIcon name="pencil" />,
      allowed: canBatchScale,
      run: () =>
        setBatchScaleDraft({
          scope: selectionScope,
          clusterId,
          items: [...selectedDeployments],
          replicas: selectedDeployments[0]?.desiredReplicas ?? 1,
        }),
    },
    {
      key: 'rollback',
      label: localeCode === 'zh_CN' ? '批量回滚' : 'Roll back selected',
      icon: <AnimatedIcon name="undo-2" />,
      allowed: canBatchRollback,
      run: () => void openBatchRollbackModal(),
    },
  ]
  const selectionToolbar =
    selectedDeployments.length > 0 ? (
      <span className="soha-deployment-selection">
        <span role="status" aria-live="polite">
          {localeCode === 'zh_CN'
            ? `已选 ${selectedDeployments.length} 个`
            : `${selectedDeployments.length} selected`}
        </span>
        <KubernetesResourceActionsMenu
          resourceLabel="Deployments"
          name={
            localeCode === 'zh_CN'
              ? `已选 ${selectedDeployments.length} 个`
              : `${selectedDeployments.length} selected`
          }
          localeCode={localeCode}
          triggerLabel={localeCode === 'zh_CN' ? '批量操作' : 'Batch actions'}
          loading={
            batchRestartMutation.isPending ||
            batchScaleMutation.isPending ||
            batchRollbackMutation.isPending ||
            batchRollbackLoading
          }
          disabled={platformWriteBlocked || batchRollbackLoading}
          items={batchActions.map((action) => ({
            key: action.key,
            icon: action.icon,
            label:
              platformWriteBlocked || !action.allowed
                ? actionLabel(
                    action.label,
                    action.allowed
                      ? workloadMutationCapability.reason
                      : batchMutationDisabledReason,
                  )
                : action.label,
            disabled: platformWriteBlocked || !action.allowed,
          }))}
          onSelect={(key) => {
            const action = batchActions.find((item) => item.key === key)
            if (action?.allowed && !platformWriteBlocked) action.run()
          }}
        />
        <Button
          autoInsertSpace={false}
          size="small"
          type="text"
          disabled={platformWriteBlocked || batchRollbackLoading}
          onClick={() => setSelectedDeploymentKeys([])}
        >
          {localeCode === 'zh_CN' ? '清除' : 'Clear'}
        </Button>
      </span>
    ) : null
  const deploymentToolbarExtra = (
    <ManagementTableToolbar>
      {workloadMutationDisabled && workloadMutationCapability.reason ? (
        <Text type="danger" style={{ fontSize: 12 }}>
          {workloadMutationCapability.reason}
        </Text>
      ) : null}
      <ResourceStreamStatus
        refreshing={deploymentsQuery.isFetching}
        refreshFailed={deploymentsQuery.isError}
        status={deploymentStream.status}
        lastEventAt={deploymentStream.lastEventAt}
        localeCode={localeCode}
      />
      {densityButton}
      <WorkloadRefreshButton
        disabled={!clusterId || deploymentsQuery.isFetching}
        loading={deploymentsQuery.isFetching}
        label={t('common.refresh', 'Refresh')}
        onRefresh={() => deploymentsQuery.refetch()}
      />
    </ManagementTableToolbar>
  )

  return (
    <ResourceNamespaceProvider value={resourceNamespace.contextValue}>
      <div className="soha-page">
        {restartMutation.feedback}
        {scaleMutation.feedback}
        {rollbackMutation.feedback}
        {!deleteTarget ? deleteMutation.feedback : null}
        {batchRestartMutation.feedback}
        {batchScaleMutation.feedback}
        {batchRollbackMutation.feedback}

        <KubernetesResourceTable
          selectionToolbar={selectionToolbar}
          resourceKey={'deployments'}
          resourceLabel={'Deployments'}
          hideNamespaceWhenScoped={false}
          allRows={deployments}
          filterKey={search.filterKey}
          toolbarLeading={
            <>
              <ResourceNamespaceSelect
                bare
                clusterId={clusterId}
                selectedList={resourceNamespace.selectedList}
                isAll={resourceNamespace.isAll}
                namespaces={resourceNamespace.namespaces}
                namespacesLoading={resourceNamespace.namespacesLoading}
                onChange={resourceNamespace.setSelection}
              />
              <ResourceSearchInput
                value={search.keyword}
                onChange={search.setKeyword}
                regexMode={search.regexMode}
                onRegexModeChange={search.setRegexMode}
                invalid={search.compiled.invalid}
                invalidMessage={search.compiled.error}
                placeholder={
                  localeCode === 'zh_CN' ? '搜索 Deployment 名称' : 'Search deployment name'
                }
              />
            </>
          }
          error={deploymentsQuery.isEnabled === false ? null : deploymentsQuery.error}
          hasReadData={deploymentsQuery.data !== undefined}
          onRetry={
            deploymentsQuery.isEnabled === false ? undefined : () => deploymentsQuery.refetch()
          }
          className="soha-deployments-table soha-platform-table"
          columnSettingIconOnly
          columnSettingPlacement="header"
          shellClassName="soha-management-table-shell"
          headerExtra={deploymentToolbarExtra}
          columns={visibleColumns}
          dataSource={filteredDeployments}
          rowKey={getNamespacedResourceKey}
          onRow={rowProps}
          loading={isLoading}
          localSorting
          empty={tableEmpty}
          tableSize={tableSize}
          scroll={{ x: 'max-content' }}
          rowSelection={rowSelection}
        />
        <Modal
          title={
            localeCode === 'zh_CN'
              ? `确认删除 ${deleteTarget?.name ?? ''}？`
              : `Delete ${deleteTarget?.name ?? ''}?`
          }
          open={Boolean(deleteTarget)}
          okText={localeCode === 'zh_CN' ? '删除' : 'Delete'}
          cancelText={localeCode === 'zh_CN' ? '取消' : 'Cancel'}
          okButtonProps={{
            danger: true,
            disabled: platformWriteBlocked || workloadMutationDisabled || !canConfirmDelete,
          }}
          confirmLoading={deleteMutation.isPending}
          onOk={() => {
            if (
              deleteTarget &&
              canConfirmDelete &&
              !platformWriteBlocked &&
              !workloadMutationDisabled
            )
              deleteMutation.mutate(deleteTarget, { onSuccess: () => setDeleteTarget(null) })
          }}
          onCancel={() => {
            if (!deleteMutation.isPending) setDeleteTarget(null)
          }}
          style={viewportModalStyle}
          styles={operationModalStyles}
        >
          <p>
            {localeCode === 'zh_CN'
              ? '此操作不可恢复，删除后集群资源立即消失。'
              : 'This deletes the resource immediately and cannot be undone.'}
          </p>
          <Text type="secondary">
            {deleteTarget?.scope.namespace} / {deleteTarget?.name}
          </Text>
          {deleteMutation.feedback}
        </Modal>
        <Modal
          okButtonProps={{ disabled: platformWriteBlocked }}
          title={localeCode === 'zh_CN' ? '扩缩容' : 'Scale deployment'}
          open={!!scaleTarget}
          onOk={() => {
            if (scaleTarget && !platformWriteBlocked) {
              scaleMutation.mutate(
                {
                  ...targetFor(scaleTarget.name, scaleTarget.namespace),
                  replicas: scaleTarget.replicas,
                },
                {
                  onSuccess: () => {
                    setScaleTarget(null)
                  },
                },
              )
            }
          }}
          onCancel={() => {
            if (!platformWriteBlocked) (() => setScaleTarget(null))?.()
          }}
          confirmLoading={scaleMutation.isPending}
          style={viewportModalStyle}
          styles={operationModalStyles}
        >
          {restartMutation.feedback}
          {scaleMutation.feedback}
          {rollbackMutation.feedback}
          {deleteMutation.feedback}
          {batchRestartMutation.feedback}
          {batchScaleMutation.feedback}
          {batchRollbackMutation.feedback}

          <div className="soha-inline-row">
            <Text>{localeCode === 'zh_CN' ? '副本数:' : 'Replicas:'}</Text>
            <InputNumber
              value={scaleTarget?.replicas ?? 1}
              min={0}
              onChange={(v) =>
                scaleTarget && setScaleTarget({ ...scaleTarget, replicas: v as number })
              }
            />
          </div>
        </Modal>
        {editTarget ? (
          <WorkloadQuickEditModal
            kind="deployments"
            name={editTarget.name}
            namespace={editTarget.namespace}
            onClose={() => setEditTarget(null)}
          />
        ) : null}
        <Modal
          okButtonProps={{ disabled: !canConfirmBatchRollback }}
          title={localeCode === 'zh_CN' ? '批量回滚' : 'Batch rollback deployments'}
          open={Boolean(currentRollback)}
          onOk={() => {
            if (canConfirmBatchRollback && currentRollback?.items)
              batchRollbackMutation.mutate({ ...currentRollback, items: currentRollback.items })
          }}
          onCancel={() => {
            if (!platformWriteBlocked) setBatchRollbackDraft(null)
          }}
          confirmLoading={batchRollbackMutation.isPending}
          width={900}
          style={viewportModalStyle}
          styles={operationModalStyles}
        >
          {restartMutation.feedback}
          {scaleMutation.feedback}
          {rollbackMutation.feedback}
          {deleteMutation.feedback}
          {batchRestartMutation.feedback}
          {batchScaleMutation.feedback}
          {batchRollbackMutation.feedback}

          {batchRollbackLoading ? (
            <div className="soha-section-center soha-section-center--compact">
              <Spin size="large" />
            </div>
          ) : currentRollback?.error ? (
            <Text type="danger">{currentRollback.error}</Text>
          ) : (
            <AdminTable
              shellClassName="soha-management-table-shell"
              columns={[
                { title: localeCode === 'zh_CN' ? 'Deployment' : 'Deployment', dataIndex: 'name' },
                {
                  title: localeCode === 'zh_CN' ? '命名空间' : 'Namespace',
                  dataIndex: 'namespace',
                },
                {
                  title: localeCode === 'zh_CN' ? '目标 Revision' : 'Target Revision',
                  dataIndex: 'revision',
                  render: (_: string, record: RollbackItem) => (
                    <Select
                      value={record.revision || undefined}
                      disabled={platformWriteBlocked}
                      options={record.options}
                      style={{ width: 260 }}
                      placeholder={localeCode === 'zh_CN' ? '选择回滚版本' : 'Select revision'}
                      onChange={(value) =>
                        setBatchRollbackDraft((current) =>
                          current && current.requestId === currentRollback?.requestId
                            ? {
                                ...current,
                                items: current.items?.map((item) =>
                                  item.key === record.key
                                    ? { ...item, revision: String(value || '') }
                                    : item,
                                ),
                              }
                            : current,
                        )
                      }
                    />
                  ),
                },
              ]}
              dataSource={currentRollback?.items ?? []}
              rowKey="key"
              pageSize={10}
              enableColumnSelection={false}
            />
          )}
        </Modal>
        <Modal
          okButtonProps={{
            disabled: platformWriteBlocked || workloadMutationDisabled || !canConfirmBatchScale,
          }}
          title={localeCode === 'zh_CN' ? '批量扩缩容' : 'Batch scale deployments'}
          open={Boolean(batchScaleDraft)}
          onOk={() => {
            if (
              batchScaleDraft &&
              canConfirmBatchScale &&
              !platformWriteBlocked &&
              !workloadMutationDisabled
            )
              batchScaleMutation.mutate({
                items: batchScaleDraft.items,
                clusterId: batchScaleDraft.clusterId,
                selectionScope: batchScaleDraft.scope,
                replicas: batchScaleDraft.replicas,
              })
          }}
          onCancel={() => {
            if (!platformWriteBlocked) (() => setBatchScaleDraft(null))?.()
          }}
          confirmLoading={batchScaleMutation.isPending}
          style={viewportModalStyle}
          styles={operationModalStyles}
        >
          {restartMutation.feedback}
          {scaleMutation.feedback}
          {rollbackMutation.feedback}
          {deleteMutation.feedback}
          {batchRestartMutation.feedback}
          {batchScaleMutation.feedback}
          {batchRollbackMutation.feedback}

          <div className="soha-stack-md">
            <Text type="secondary">
              {localeCode === 'zh_CN'
                ? `将对 ${batchScaleDraft?.items.length ?? 0} 个 Deployment 应用相同副本数`
                : `Apply the same replica count to ${batchScaleDraft?.items.length ?? 0} deployments`}
            </Text>
            <div className="soha-inline-row">
              <Text>{localeCode === 'zh_CN' ? '副本数:' : 'Replicas:'}</Text>
              <InputNumber
                value={batchScaleDraft?.replicas ?? 1}
                min={0}
                onChange={(value) =>
                  setBatchScaleDraft((current) =>
                    current ? { ...current, replicas: Number(value) || 0 } : current,
                  )
                }
              />
            </div>
          </div>
        </Modal>
      </div>
    </ResourceNamespaceProvider>
  )
}
