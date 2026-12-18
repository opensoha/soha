import { ContextFeedback } from '@/components/context-feedback'
import { KubernetesResourceTable } from '@/features/platform/shared/kubernetes-resource-table'
import { ManagementBatchBar, ManagementTableToolbar } from '@/components/management-list'
import { TABLE_ACTIONS_COLUMN_CLASS_NAME } from '@/components/resource-actions'
import { TableCellText } from '@/components/table-cell-content'
import { hasAllowedAction, hasPermission, usePermissionSnapshot } from '@/features/auth'
import { encodeAIContextForElement, useAIPageContext } from '@/features/copilot'
import { useClusterCapability } from '@/features/platform/cluster-capabilities'
import { useRealtimeSessionDock } from '@/features/platform/session-dock'
import { useKubernetesResourceStream } from '@/features/platform/shared/resource-stream'
import { ResourceAutoRefreshPopover } from '@/features/platform/shared/resource-auto-refresh'
import { useWorkloadRefresh } from '../shared/workload-refresh'
import { ResourceSearchInput } from '@/features/platform/shared/resource-search-input'
import {
  matchesCompiledSearch,
  useResourceSearch,
} from '@/features/platform/shared/resource-search'
import {
  platformBatchReceipt,
  platformBatchUnknown,
  platformResourceTarget,
  usePlatformMutation,
} from '@/features/platform/shared/use-platform-mutation'
import {
  buildWorkloadDetailPath,
  compareStrings,
  parseReadyContainers,
} from '@/features/platform/workloads-model'
import '@/features/platform/workloads/styles.css'
import { ResourceNamespaceSelect } from '@/features/platform/shared/resource-namespace-select'
import {
  ResourceNamespaceProvider,
  useResourceNamespaces,
} from '@/features/platform/shared/use-resource-namespaces'
import { useI18n } from '@/i18n'
import { usePlatformScopeStore } from '@/stores/platform-scope-store'
import { toScopeKey } from '@/types'
import { readableQueryData } from '@/utils/query-feedback'
import { formatAgeSeconds } from '@/utils/time'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import type { MenuProps, TableColumnsType } from 'antd'
import { Button, Modal, Popconfirm, Tooltip } from 'antd'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Link as RouterLink, useNavigate } from 'react-router-dom'
import { armPlatformSplitDetail } from '@/stores/platform-split-detail-store'
import {
  WorkloadRefreshButton,
  WorkloadTableEmpty,
  useWorkloadTableDensity,
} from '../shared/list-controls'
import { podMutations } from './mutations'
import { podQueries } from './queries'
import { podTargetFromRecord, type Pod, type PodTarget } from './types'
import { PodContainersCell } from './pod-containers-cell'
import { KubernetesResourceActionsMenu } from '@/features/platform/shared/kubernetes-resource-actions-menu'
import { getPodResourceAmount, podResourceMinimumWidth, PodResourceCell } from './pod-resource-cell'
import { podContentWidths } from './pod-column-widths'
import { PodNameCell, PodNamespaceCell, PodPhaseCell, PodRestartCell } from './pod-identity-cells'
import { AnimatedIcon } from '@/components/animated-icon'
import { operationModalStyles, viewportModalStyle } from '@/components/modal-styles'

function podRowKey(pod: { namespace?: string | null; name: string; uid?: string }) {
  return `${pod.namespace}/${pod.name}${pod.uid ? `/${pod.uid}` : ''}`
}

/* ─── Pods ─── */

function podSorter(compareFn: (left: Pod, right: Pod) => number) {
  return (left?: Pod, right?: Pod) => {
    if (!left && !right) return 0
    if (!left) return -1
    if (!right) return 1
    return compareFn(left, right)
  }
}

export function WorkloadsPodsPage() {
  const { t, localeCode } = useI18n()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const permissionSnapshotQuery = usePermissionSnapshot()
  const permissionSnapshot = readableQueryData(permissionSnapshotQuery)?.data
  const canDeletePods =
    !permissionSnapshotQuery.isError && hasPermission(permissionSnapshot, 'platform.pods.delete')
  const canExecPods = hasPermission(permissionSnapshot, 'platform.pods.exec')
  const canViewPodLogs = hasPermission(permissionSnapshot, 'platform.pods.logs')
  const canViewNodes = hasPermission(permissionSnapshot, 'platform.nodes.view')
  const { clusterId } = usePlatformScopeStore()
  const resourceNamespace = useResourceNamespaces('workloads:pods')
  const namespace = resourceNamespace.namespacesParam
  const { openSession } = useRealtimeSessionDock()
  const podDeleteCapability = useClusterCapability('workload.mutations', localeCode)
  const podExecCapability = useClusterCapability('pod.exec', localeCode)
  const podLogsCapability = useClusterCapability('pod.logs', localeCode)
  const refresh = useWorkloadRefresh()
  const [manualRefreshPending, setManualRefreshPending] = useState(false)
  const search = useResourceSearch()
  const selectionScope = useMemo(
    () => ({
      clusterId,
      namespace,
      filterKey: search.filterKey,
    }),
    [clusterId, namespace, search.filterKey],
  )
  const activeSelectionScope = useRef(selectionScope)
  activeSelectionScope.current = selectionScope
  const [selectedPodKeys, setSelectedPodKeys] = useState<string[]>([])
  const [rowDeleteDraft, setRowDeleteDraft] = useState<{
    scope: typeof selectionScope
    target: PodTarget
  } | null>(null)
  const [batchDeleteDraft, setBatchDeleteDraft] = useState<{
    scope: typeof selectionScope
    targets: PodTarget[]
  } | null>(null)
  const { densityButton, tableSize } = useWorkloadTableDensity(localeCode)

  useEffect(() => {
    setSelectedPodKeys([])
    setRowDeleteDraft(null)
    setBatchDeleteDraft(null)
  }, [selectionScope])

  const listScope = toScopeKey(clusterId, namespace)
  const podsQueryOptions = podQueries.list(listScope)
  const podStream = useKubernetesResourceStream({
    clusterId,
    namespaces: namespace,
    kinds: ['Pod', 'Event'],
    eventDebounceMs: 250,
    fallbackIntervalMs: false,
    onEvent: () => void queryClient.invalidateQueries({ queryKey: podsQueryOptions.queryKey }),
    onResyncRequired: () => queryClient.invalidateQueries({ queryKey: podsQueryOptions.queryKey }),
  })
  const podsQuery = useQuery({
    ...podsQueryOptions,
    refetchInterval: podStream.live ? false : refresh.interval,
  })
  const visiblePodsQueryData = readableQueryData(podsQuery)

  const isLoading = podsQuery.isLoading

  const pods = visiblePodsQueryData ?? []
  const {
    cpu: cpuWidth,
    memory: memoryWidth,
    namespace: namespaceWidth,
    nodeName: nodeWidth,
    podIp: ipWidth,
    readyContainers: containersWidth,
  } = useMemo(() => podContentWidths(pods, localeCode === 'zh_CN'), [pods, localeCode])
  const resourceColumnWidths = useMemo(
    () => ({
      cpu: cpuWidth,
      memory: memoryWidth,
      namespace: namespaceWidth,
      nodeName: nodeWidth,
      podIp: ipWidth,
      readyContainers: containersWidth,
    }),
    [cpuWidth, memoryWidth, namespaceWidth, nodeWidth, ipWidth, containersWidth],
  )
  const [cpuMinimumWidth, memoryMinimumWidth] = useMemo(
    () => [podResourceMinimumWidth('cpu', pods), podResourceMinimumWidth('memory', pods)],
    [pods],
  )
  useAIPageContext({
    sourceWorkbench: 'platform',
    sourceTitle: localeCode === 'zh_CN' ? 'Pods 列表' : 'Pods',
    entityKind: 'kubernetes.pod.list',
    entityName: 'Pods',
    clusterId: clusterId ?? undefined,
    namespace: namespace ?? undefined,
    timeRangeMinutes: 60,
    visibleFilters: {
      searchKeyword: search.keyword,
      regexMode: search.regexMode,
    },
    pinnedData: { total: pods.length },
    promptHint:
      localeCode === 'zh_CN'
        ? '分析当前 Pod 列表中的异常状态、重启、节点分布和存储挂载风险。'
        : 'Analyze abnormal Pod states, restarts, node distribution, and storage mount risks.',
  })

  const filteredPods = useMemo(
    () =>
      pods.filter((item) =>
        matchesCompiledSearch(
          [
            item.name,
            item.namespace,
            item.nodeName,
            item.podIp,
            item.phase,
            item.qosClass,
            item.restarts > 0 ? 'restarting' : 'clean',
            (item.persistentVolumeClaims?.length ?? 0) > 0 ? 'pvc' : '',
          ],
          search.compiled,
        ),
      ),
    [pods, search.compiled],
  )

  const orderedPods = useMemo(
    () =>
      [...filteredPods].sort((left, right) => {
        const nameCompare = compareStrings(left.name, right.name)
        if (nameCompare !== 0) return nameCompare
        return compareStrings(left.namespace, right.namespace)
      }),
    [filteredPods],
  )

  useEffect(() => {
    const currentKeys = new Set((visiblePodsQueryData ?? []).map(podRowKey))
    setSelectedPodKeys((keys) => {
      const retained = keys.filter((key) => currentKeys.has(key))
      return retained.length === keys.length ? keys : retained
    })
  }, [visiblePodsQueryData])
  const selectedPods = useMemo(
    () => filteredPods.filter((item) => selectedPodKeys.includes(podRowKey(item))),
    [filteredPods, selectedPodKeys],
  )
  const hasSelectedPodsWithoutDeleteAction = selectedPods.some(
    (item) => !item.uid || !hasAllowedAction(item.allowedActions, 'delete'),
  )
  const podDeleteDisabled =
    podDeleteCapability.isLoading ||
    podDeleteCapability.disabled ||
    (podDeleteCapability.mode === 'agent' && podDeleteCapability.status === 'partial')
  const canShowPodDeleteActions =
    canDeletePods &&
    !podDeleteDisabled &&
    pods.some((item) => item.uid && hasAllowedAction(item.allowedActions, 'delete'))
  const podDeleteDisabledReason = podDeleteDisabled
    ? podDeleteCapability.isLoading
      ? localeCode === 'zh_CN'
        ? '正在读取当前集群的 Pod 删除能力。'
        : 'Reading pod delete capability for the current cluster.'
      : podDeleteCapability.reason ||
        (localeCode === 'zh_CN'
          ? '当前集群连接模式暂不支持 Pod 删除。'
          : 'The current cluster connection mode does not support pod deletion.')
    : ''
  const canDeleteSelectedPods =
    !!clusterId &&
    canDeletePods &&
    selectedPods.length > 0 &&
    !hasSelectedPodsWithoutDeleteAction &&
    !podDeleteDisabled
  const batchDeleteDisabledReason =
    selectedPods.length === 0
      ? localeCode === 'zh_CN'
        ? '先选择要删除的 Pod'
        : 'Select pods first'
      : podDeleteDisabledReason
        ? podDeleteDisabledReason
        : hasSelectedPodsWithoutDeleteAction
          ? localeCode === 'zh_CN'
            ? '部分 Pod 当前不允许删除'
            : 'Some selected pods do not allow delete'
          : ''

  const deletePodMutation = usePlatformMutation(podMutations.remove(queryClient), {
    label: ['删除 Pod', 'Delete Pod'],
    target: platformResourceTarget,
  })
  const batchDeletePodsMutation = usePlatformMutation(podMutations.removeBatch(queryClient), {
    label: ['批量删除 Pod', 'Delete Pods'],
    target: (v) => v.targets.map(platformResourceTarget).join(' · '),
    resultError: platformBatchUnknown,
    receipt: (results, variables) =>
      platformBatchReceipt(results, variables.targets.map(platformResourceTarget), localeCode),
  })
  const platformWriteBlocked = deletePodMutation.blocked || batchDeletePodsMutation.blocked
  const rowDeleteUnavailable = podDeleteDisabled || podsQuery.isError
  const rowDeleteTarget =
    rowDeleteDraft?.scope === selectionScope ? rowDeleteDraft.target : undefined
  const rowDeleteOpen = Boolean(rowDeleteTarget)
  const rowDeleteAllowed = Boolean(
    rowDeleteTarget?.uid &&
    canDeletePods &&
    !rowDeleteUnavailable &&
    pods.some(
      (item) =>
        item.namespace === rowDeleteTarget.scope.namespace &&
        item.name === rowDeleteTarget.name &&
        item.uid === rowDeleteTarget.uid &&
        hasAllowedAction(item.allowedActions, 'delete'),
    ),
  )
  const batchDeleteOpen = batchDeleteDraft?.scope === selectionScope
  const selectedPodIdentity = new Set(selectedPods.map(podRowKey))
  const canConfirmBatchDelete =
    batchDeleteOpen &&
    canDeleteSelectedPods &&
    !platformWriteBlocked &&
    batchDeleteDraft.targets.length === selectedPods.length &&
    batchDeleteDraft.targets.every((target) =>
      selectedPodIdentity.has(podRowKey({ ...target, namespace: target.scope.namespace })),
    )

  const handleRefresh = async () => {
    if (!clusterId || manualRefreshPending) {
      return
    }
    setManualRefreshPending(true)
    try {
      await podsQuery.refetch()
    } finally {
      setManualRefreshPending(false)
    }
  }

  const columns = useMemo<TableColumnsType<Pod>>(() => {
    const baseColumns: TableColumnsType<Pod> = [
      {
        title: 'Pod',
        dataIndex: 'name',
        fixed: 'left',
        width: 360,
        ellipsis: { showTitle: false },
        sorter: podSorter((left, right) => {
          const nameCompare = compareStrings(left.name, right.name)
          if (nameCompare !== 0) return nameCompare
          return compareStrings(left.namespace, right.namespace)
        }),
        defaultSortOrder: 'ascend',
        render: (_name: string, record: Pod) => (
          <PodNameCell
            name={record.name}
            pvcCount={record.persistentVolumeClaims?.length ?? 0}
            to={buildWorkloadDetailPath('pods', record.name, record.namespace, clusterId)}
            onNavigate={navigate}
          />
        ),
      },
      {
        title: localeCode === 'zh_CN' ? '命名空间' : 'Namespace',
        dataIndex: 'namespace',
        width: 132,
        sorter: podSorter((left, right) => compareStrings(left.namespace, right.namespace)),
        render: (value: string) => <PodNamespaceCell namespace={value} />,
      },
      {
        title: 'IP',
        dataIndex: 'podIp',
        width: 128,
        sorter: podSorter((left, right) => compareStrings(left.podIp, right.podIp)),
        render: (value?: string) => <span className="soha-table-mono-num">{value || '-'}</span>,
      },
      {
        title: localeCode === 'zh_CN' ? '节点' : 'Node',
        dataIndex: 'nodeName',
        width: 180,
        ellipsis: { showTitle: false },
        sorter: podSorter((left, right) => compareStrings(left.nodeName, right.nodeName)),
        render: (value?: string) => {
          const label = <TableCellText className="soha-pod-table-node-text" value={value} />
          if (!value || value === '-' || !canViewNodes) return label
          const nodePath = `/cluster-resources/nodes/${encodeURIComponent(value)}?clusterId=${encodeURIComponent(clusterId || '')}`
          return (
            <RouterLink
              className="soha-pod-table-node-link"
              to={nodePath}
              onClick={(event) => armPlatformSplitDetail(nodePath, event)}
            >
              {label}
            </RouterLink>
          )
        },
      },
      {
        title: 'QoS',
        dataIndex: 'qosClass',
        width: 112,
        sorter: podSorter((left, right) => compareStrings(left.qosClass, right.qosClass)),
        render: (value?: string) => <span className="soha-table-meta-text">{value || '—'}</span>,
      },
      {
        title: localeCode === 'zh_CN' ? '运行时间' : 'Age',
        dataIndex: 'ageSeconds',
        width: 96,
        sorter: podSorter((left, right) => left.ageSeconds - right.ageSeconds),
        render: (value: number) => (
          <span className="soha-table-meta-text">{formatAgeSeconds(value)}</span>
        ),
      },
      {
        title: localeCode === 'zh_CN' ? '运行状态' : 'Runtime',
        dataIndex: 'phase',
        width: 104,
        sorter: podSorter((left, right) => compareStrings(left.phase, right.phase)),
        render: (phase: string) => <PodPhaseCell value={phase} />,
      },
      {
        title: localeCode === 'zh_CN' ? '容器' : 'Containers',
        dataIndex: 'readyContainers',
        width: 160,
        sorter: podSorter((left, right) => {
          const leftReady = parseReadyContainers(left.readyContainers)
          const rightReady = parseReadyContainers(right.readyContainers)
          if (leftReady.total !== rightReady.total) return leftReady.total - rightReady.total
          return leftReady.ready - rightReady.ready
        }),
        render: (readyContainers: string, record: Pod) => (
          <PodContainersCell
            readyContainers={readyContainers}
            statuses={record.containerStatuses}
            zh={localeCode === 'zh_CN'}
          />
        ),
      },
      {
        title: localeCode === 'zh_CN' ? '重启' : 'Restarts',
        dataIndex: 'restarts',
        width: 64,
        sorter: podSorter((left, right) => left.restarts - right.restarts),
        render: (value: number) => <PodRestartCell restarts={value} />,
      },
      {
        title: 'CPU',
        key: 'cpu-resource',
        width: resourceColumnWidths.cpu,
        sorter: podSorter(
          (left, right) =>
            getPodResourceAmount('cpu', left.cpu) - getPodResourceAmount('cpu', right.cpu),
        ),
        render: (_: unknown, record: Pod) => (
          <PodResourceCell pod={record} resource="cpu" localeCode={localeCode} />
        ),
      },
      {
        title: localeCode === 'zh_CN' ? '内存' : 'Memory',
        key: 'memory-resource',
        width: resourceColumnWidths.memory,
        sorter: podSorter(
          (left, right) =>
            getPodResourceAmount('memory', left.memory) -
            getPodResourceAmount('memory', right.memory),
        ),
        render: (_: unknown, record: Pod) => (
          <PodResourceCell pod={record} resource="memory" localeCode={localeCode} />
        ),
      },
      {
        fixed: 'right',
        title: localeCode === 'zh_CN' ? '操作' : 'Actions',
        dataIndex: 'name',
        key: 'actions',
        width: 64,
        align: 'center',
        className: `${TABLE_ACTIONS_COLUMN_CLASS_NAME} soha-pod-actions-column`,
        onHeaderCell: () => ({
          className: `${TABLE_ACTIONS_COLUMN_CLASS_NAME} soha-pod-actions-column`,
        }),
        onCell: () => ({ className: `${TABLE_ACTIONS_COLUMN_CLASS_NAME} soha-pod-actions-column` }),
        render: (_value: string, record: Pod) => {
          const canOpenLogs = canViewPodLogs && hasAllowedAction(record.allowedActions, 'logs')
          const canOpenTerminal = canExecPods && hasAllowedAction(record.allowedActions, 'exec')
          const canDeletePod =
            canDeletePods &&
            Boolean(record.uid) &&
            hasAllowedAction(record.allowedActions, 'delete')
          const logsDisabled =
            !clusterId || podLogsCapability.isLoading || podLogsCapability.disabled
          const terminalDisabled =
            !clusterId ||
            podExecCapability.isLoading ||
            podExecCapability.disabled ||
            podExecCapability.status === 'partial'
          const logLabel = localeCode === 'zh_CN' ? '打开日志会话' : 'Open log session'
          const terminalLabel = localeCode === 'zh_CN' ? '打开终端会话' : 'Open terminal session'
          const deleteLabel = localeCode === 'zh_CN' ? '删除 Pod' : 'Delete pod'

          const actionLabel = (label: string, reason?: string) => (
            <span className="soha-pod-action-menu-label">
              <span>{label}</span>
              {reason ? <span className="soha-pod-action-menu-reason">{reason}</span> : null}
            </span>
          )
          const items: MenuProps['items'] = []
          const actions: Record<string, () => void> = {}
          if (canOpenLogs) {
            items.push({
              key: 'logs',
              label:
                logsDisabled || podLogsCapability.status === 'partial'
                  ? actionLabel(logLabel, podLogsCapability.reason)
                  : logLabel,
              icon: <AnimatedIcon name="results" />,
              disabled: logsDisabled,
            })
            actions.logs = () => {
              if (!clusterId) return
              openSession({
                clusterId,
                kind: 'logs',
                namespace: record.namespace,
                podName: record.name,
                podUid: record.uid,
                streamingDisabledReason:
                  podLogsCapability.status === 'partial' ? podLogsCapability.reason : undefined,
              })
            }
          }
          if (canOpenTerminal) {
            items.push({
              key: 'terminal',
              label: terminalDisabled
                ? actionLabel(terminalLabel, podExecCapability.reason)
                : terminalLabel,
              icon: <AnimatedIcon name="code" />,
              disabled: terminalDisabled,
            })
            actions.terminal = () => {
              if (!clusterId) return
              openSession({
                clusterId,
                kind: 'terminal',
                namespace: record.namespace,
                podName: record.name,
                podUid: record.uid,
                shell: '/bin/sh',
              })
            }
          }
          if (canDeletePod) {
            if (items.length) items.push({ type: 'divider', key: 'mutation-divider' })
            items.push({
              key: 'delete',
              label:
                platformWriteBlocked || rowDeleteUnavailable
                  ? actionLabel(deleteLabel, podDeleteCapability.reason)
                  : deleteLabel,
              danger: true,
              disabled: platformWriteBlocked || rowDeleteUnavailable,
              icon: deletePodMutation.isPending ? (
                <AnimatedIcon name="loader" spin />
              ) : (
                <AnimatedIcon name="trash-2" />
              ),
            })
            actions.delete = () => {
              if (!clusterId || !canDeletePod || rowDeleteUnavailable || platformWriteBlocked)
                return
              deletePodMutation.reset()
              setRowDeleteDraft({
                scope: selectionScope,
                target: podTargetFromRecord(clusterId, record),
              })
            }
          }
          return (
            <KubernetesResourceActionsMenu
              resourceLabel="Pod"
              name={record.name}
              localeCode={localeCode}
              items={items}
              onSelect={(key) => actions[key]?.()}
            />
          )
        },
      },
    ]

    const columnOrder = [
      'name',
      'namespace',
      'phase',
      'readyContainers',
      'restarts',
      'cpu-resource',
      'memory-resource',
      'nodeName',
      'ageSeconds',
      'podIp',
      'qosClass',
      'actions',
    ]
    const fittedWidths: Record<string, number> = resourceColumnWidths
    const compactWidths: Record<string, number> = {
      phase: 104,
      ageSeconds: 88,
      qosClass: 96,
      actions: 48,
    }
    return baseColumns
      .map((column) => {
        const key = String(column.key ?? ('dataIndex' in column ? column.dataIndex : ''))
        const widthKey = key.replace('-resource', '')
        const width = fittedWidths[widthKey] ?? compactWidths[key] ?? column.width
        const minWidth =
          key === 'name'
            ? 180
            : key.endsWith('-resource')
              ? widthKey === 'cpu'
                ? cpuMinimumWidth
                : memoryMinimumWidth
              : key === 'readyContainers'
                ? fittedWidths.readyContainers
                : key === 'phase'
                  ? 100
                  : key === 'namespace' || key === 'podIp'
                    ? 96
                    : key === 'nodeName'
                      ? 100
                      : 64
        return {
          ...column,
          key,
          width,
          minWidth,
          fixed: column.fixed,
        }
      })
      .sort((left, right) => columnOrder.indexOf(left.key) - columnOrder.indexOf(right.key))
  }, [
    navigate,
    clusterId,
    localeCode,
    canViewNodes,
    canViewPodLogs,
    canExecPods,
    canDeletePods,
    podLogsCapability.isLoading,
    podLogsCapability.disabled,
    podLogsCapability.reason,
    podLogsCapability.status,
    podExecCapability.isLoading,
    podExecCapability.disabled,
    podExecCapability.reason,
    podExecCapability.status,
    podDeleteCapability.reason,
    platformWriteBlocked,
    rowDeleteUnavailable,
    deletePodMutation.isPending,
    deletePodMutation.reset,
    selectionScope,
    openSession,
    resourceColumnWidths,
    cpuMinimumWidth,
    memoryMinimumWidth,
  ])

  const podRowProps = useCallback(
    (record: Pod) => ({
      'data-ai-context': encodeAIContextForElement({
        sourceWorkbench: 'platform',
        sourceRoute: buildWorkloadDetailPath('pods', record.name, record.namespace, clusterId),
        sourceTitle: `Pod ${record.name}`,
        entityKind: 'kubernetes.pod',
        entityName: record.name,
        clusterId: clusterId ?? undefined,
        namespace: record.namespace,
        pod: record.name,
        node: record.nodeName,
        timeRangeMinutes: 60,
      }),
    }),
    [clusterId],
  )
  const podTableEmpty = useMemo(
    () => (
      <WorkloadTableEmpty
        clusterId={clusterId}
        filteredCount={orderedPods.length}
        localeCode={localeCode}
        resourceLabel="Pods"
        totalCount={pods.length}
      />
    ),
    [clusterId, orderedPods.length, localeCode, pods.length],
  )
  const podRowSelection = useMemo(
    () =>
      canShowPodDeleteActions
        ? {
            columnWidth: 44,
            selectedRowKeys: selectedPodKeys,
            onChange: (selectedRowKeys: string[]) => setSelectedPodKeys(selectedRowKeys),
            getTitleCheckboxProps: () => ({
              'aria-label':
                localeCode === 'zh_CN'
                  ? `选择全部匹配的 ${orderedPods.length} 个 Pod`
                  : `Select all ${orderedPods.length} matching Pods`,
              title:
                localeCode === 'zh_CN'
                  ? `选择全部匹配的 ${orderedPods.length} 个 Pod`
                  : `Select all ${orderedPods.length} matching Pods`,
            }),
          }
        : undefined,
    [canShowPodDeleteActions, selectedPodKeys, localeCode, orderedPods.length],
  )

  const podBatchBar =
    canShowPodDeleteActions && selectedPodKeys.length > 0 ? (
      <ManagementBatchBar
        selectedCount={selectedPodKeys.length}
        selectedLabel={
          localeCode === 'zh_CN'
            ? `已选 ${selectedPodKeys.length} 个 Pod`
            : `${selectedPodKeys.length} pods selected`
        }
      >
        <Tooltip title={batchDeleteDisabledReason}>
          <span>
            <Popconfirm
              title={
                localeCode === 'zh_CN'
                  ? `确认删除 ${batchDeleteDraft?.targets.length ?? selectedPods.length} 个 Pod？`
                  : `Delete ${batchDeleteDraft?.targets.length ?? selectedPods.length} pods?`
              }
              description={
                localeCode === 'zh_CN'
                  ? '这会删除已选 Pod。受控制器管理的 Pod 会按控制器策略重建；独立 Pod 会直接消失。'
                  : 'This deletes the selected pods. Controller-managed pods may be recreated; standalone pods are removed.'
              }
              okText={localeCode === 'zh_CN' ? '删除' : 'Delete'}
              cancelText={localeCode === 'zh_CN' ? '取消' : 'Cancel'}
              okButtonProps={{
                disabled: !canConfirmBatchDelete,
                danger: true,
                loading: batchDeletePodsMutation.isPending,
              }}
              placement="topRight"
              open={batchDeleteOpen}
              onOpenChange={(open) => {
                if (!open) setBatchDeleteDraft(null)
                else if (canDeleteSelectedPods && !platformWriteBlocked)
                  setBatchDeleteDraft({
                    scope: selectionScope,
                    targets: selectedPods.map((item) => podTargetFromRecord(clusterId, item)),
                  })
              }}
              onConfirm={() => {
                if (!canConfirmBatchDelete) return
                const { scope, targets } = batchDeleteDraft
                batchDeletePodsMutation.mutate(
                  { targets },
                  {
                    onSuccess: (results, variables) => {
                      if (activeSelectionScope.current !== scope) return
                      const removedKeys = new Set(
                        variables.targets.flatMap((target, index) =>
                          results[index].status === 'fulfilled'
                            ? [podRowKey({ ...target, namespace: target.scope.namespace })]
                            : [],
                        ),
                      )
                      setSelectedPodKeys((current) =>
                        current.filter((key) => !removedKeys.has(key)),
                      )
                    },
                  },
                )
              }}
            >
              <Button
                autoInsertSpace={false}
                danger
                disabled={!canDeleteSelectedPods || platformWriteBlocked}
                loading={batchDeletePodsMutation.isPending}
                size="small"
                variant="outlined"
              >
                {localeCode === 'zh_CN' ? '批量删除' : 'Batch Delete'}
              </Button>
            </Popconfirm>
          </span>
        </Tooltip>
      </ManagementBatchBar>
    ) : null

  const podToolbarExtra = (
    <ManagementTableToolbar batchBar={podBatchBar}>
      <ResourceAutoRefreshPopover
        disabled={!podsQuery.isEnabled}
        paused={refresh.hidden}
        enabled={refresh.enabled}
        onEnabledChange={refresh.setEnabled}
        intervalSeconds={refresh.intervalSeconds}
        onIntervalChange={refresh.setIntervalSeconds}
        streamStatus={podStream.status}
        lastEventAt={podStream.lastEventAt}
        refreshing={podsQuery.isFetching}
        refreshFailed={podsQuery.isError}
        localeCode={localeCode}
      />
      {densityButton}
      <WorkloadRefreshButton
        label={t('common.refresh', 'Refresh')}
        loading={manualRefreshPending}
        disabled={!clusterId || manualRefreshPending}
        onRefresh={() => handleRefresh()}
      />
    </ManagementTableToolbar>
  )

  return (
    <ResourceNamespaceProvider value={resourceNamespace.contextValue}>
      <div className="soha-page">
        {!rowDeleteOpen && deletePodMutation.feedback}
        {batchDeletePodsMutation.feedback}

        <KubernetesResourceTable
          resourceKey={'pods'}
          resourceLabel={'Pods'}
          allRows={pods}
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
                  localeCode === 'zh_CN' ? '搜索 Pod / Node / IP' : 'Search pod / node / IP'
                }
              />
            </>
          }
          error={podsQuery.isEnabled === false ? null : podsQuery.error}
          hasReadData={podsQuery.data !== undefined}
          onRetry={podsQuery.isEnabled === false ? undefined : () => podsQuery.refetch()}
          className="soha-pods-table soha-platform-table"
          columnSettingIconOnly
          columnSettingPlacement="header"
          shellClassName="soha-management-table-shell"
          headerExtra={podToolbarExtra}
          columns={columns}
          dataSource={orderedPods}
          rowKey={podRowKey}
          onRow={podRowProps}
          loading={isLoading}
          localSorting
          empty={podTableEmpty}
          tableSize={tableSize}
          scroll={{ scrollToFirstRowOnChange: false }}
          rowSelection={podRowSelection}
        />
        <Modal
          destroyOnHidden
          open={rowDeleteOpen}
          title={
            localeCode === 'zh_CN'
              ? `确认删除 Pod ${rowDeleteDraft?.target.name ?? ''}？`
              : `Delete pod ${rowDeleteDraft?.target.name ?? ''}?`
          }
          okText={localeCode === 'zh_CN' ? '删除' : 'Delete'}
          cancelText={localeCode === 'zh_CN' ? '取消' : 'Cancel'}
          confirmLoading={deletePodMutation.isPending}
          okButtonProps={{ danger: true, disabled: !rowDeleteAllowed || platformWriteBlocked }}
          cancelButtonProps={{ disabled: deletePodMutation.isPending }}
          onCancel={() => {
            if (!deletePodMutation.isPending) setRowDeleteDraft(null)
          }}
          onOk={() => {
            if (!rowDeleteDraft || !rowDeleteAllowed || platformWriteBlocked) return
            deletePodMutation.mutate(rowDeleteDraft.target, {
              onSuccess: () =>
                setRowDeleteDraft((current) => (current === rowDeleteDraft ? null : current)),
            })
          }}
          style={viewportModalStyle}
          styles={operationModalStyles}
        >
          {rowDeleteDraft && <p>{platformResourceTarget(rowDeleteDraft.target)}</p>}
          <p>
            {localeCode === 'zh_CN'
              ? '独立 Pod 会直接消失；受控制器管理的 Pod 可能会自动创建替代实例。'
              : 'Standalone pods are removed. A controller-managed pod may be replaced automatically.'}
          </p>
          {rowDeleteOpen && !rowDeleteAllowed && (
            <ContextFeedback
              showIcon
              type="warning"
              title={
                podDeleteDisabledReason ||
                (localeCode === 'zh_CN'
                  ? '资源或操作权限已变化，请关闭后重新选择。'
                  : 'Resource or permission changed. Close and select again.')
              }
            />
          )}
          {deletePodMutation.feedback}
        </Modal>
      </div>
    </ResourceNamespaceProvider>
  )
}
