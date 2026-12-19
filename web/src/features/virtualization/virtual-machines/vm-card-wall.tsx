import { useContext, useMemo, useState, type MouseEvent } from 'react'
import { Button, Empty, Pagination, Skeleton, Spin, Tooltip, Typography } from 'antd'
import { UNSAFE_LocationContext, useNavigate } from 'react-router-dom'
import { AnimatedIcon } from '@/components/animated-icon'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { hasAllowedAction } from '@/features/auth'
import { ComputeSplitLink } from '@/features/compute'
import { localeText, useI18n } from '@/i18n'
import { armComputeSplitDetail } from '@/stores/platform-split-detail-store'
import {
  isAbnormalOperation,
  isPendingOperation,
  latestNonEmptyOperationMessage,
  operationKindLabel,
  providerLabel,
  virtualMachineDisplayStatus,
  virtualMachineObservation,
  virtualizationPageSummary,
} from '@/features/virtualization/virtualization-model'
import type {
  VirtualMachine,
  VirtualizationCluster,
  VirtualizationOperation,
  VirtualizationPage,
} from '@/features/virtualization/virtualization-types'
import { extractVmAssetLabels, extractVmRuntimeHost } from './vm-labels'
import './vm-card-wall.css'

const { Text } = Typography

export type VmCardGroupMode = 'flat' | 'host'

interface VmCardWallProps {
  page: VirtualizationPage<VirtualMachine>
  clusters: VirtualizationCluster[]
  operations: VirtualizationOperation[]
  loading?: boolean
  errorMessage?: string
  groupMode: VmCardGroupMode
  isResourceSelected: (id?: string | null) => boolean
  canAccessConsole: boolean
  canCreateVMs: boolean
  canRetryOperations: boolean
  powerBusy: boolean
  pveVMSourceRef: (item: VirtualMachine) => string
  onPageChange: (pageNumber: number) => void
  onPageSizeChange: (pageSize: number) => void
  onStart: (vm: VirtualMachine) => void
  onRestart: (vm: VirtualMachine) => void
  onStop: (vm: VirtualMachine) => void
  onClone: (vm: VirtualMachine) => void
  onResize: (vm: VirtualMachine) => void
  onDelete: (vm: VirtualMachine) => void
  onRetryOperation: (operation: VirtualizationOperation) => void
}

function formatMemory(memoryMiB?: number) {
  if (!memoryMiB) return '-'
  return memoryMiB % 1024 === 0 ? `${memoryMiB / 1024} GiB` : `${memoryMiB} MiB`
}

function statusDotClass(status?: string) {
  const normalized = (status || '').toLowerCase()
  if (normalized === 'running') return 'is-running'
  if (normalized === 'stopped' || normalized === 'shutdown') return 'is-stopped'
  if (normalized === 'stale') return 'is-stale'
  if (normalized === 'failed' || normalized === 'error') return 'is-error'
  if (['pending', 'creating', 'starting', 'stopping', 'restarting'].includes(normalized)) {
    return 'is-pending'
  }
  return ''
}

function latestActionableOperation(
  vmId: string,
  operations: VirtualizationOperation[],
): VirtualizationOperation | null {
  for (const op of operations) {
    if (op.vmId !== vmId) continue
    if (isPendingOperation(op.status) || isAbnormalOperation(op.status)) return op
    return null
  }
  return null
}

function vmDetailPath(vmId: string, tab?: string) {
  const base = `/compute/virtualization/vms/${encodeURIComponent(vmId)}`
  return tab ? `${base}?tab=${encodeURIComponent(tab)}` : base
}

export function VmCardWall({
  page,
  clusters,
  operations,
  loading = false,
  errorMessage,
  groupMode,
  isResourceSelected,
  canAccessConsole,
  canCreateVMs,
  canRetryOperations,
  powerBusy,
  pveVMSourceRef,
  onPageChange,
  onPageSizeChange,
  onStart,
  onRestart,
  onStop,
  onClone,
  onResize,
  onDelete,
  onRetryOperation,
}: VmCardWallProps) {
  const { localeCode } = useI18n()
  const navigate = useNavigate()
  const currentPathname = useContext(UNSAFE_LocationContext)?.location?.pathname ?? null
  const [collapsedGroups, setCollapsedGroups] = useState<Record<string, boolean>>({})

  const clusterNameMap = useMemo(() => {
    const map = new Map<string, string>()
    for (const cluster of clusters) {
      map.set(cluster.id, cluster.name)
    }
    return map
  }, [clusters])

  const openVmInPane = (vmId: string, event: MouseEvent<HTMLElement>, tab?: string) => {
    const target = vmDetailPath(vmId, tab)
    armComputeSplitDetail(target, event, currentPathname)
    if (!event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey) {
      navigate(target)
    }
  }

  const toggleGroup = (key: string) => {
    setCollapsedGroups((current) => ({ ...current, [key]: !current[key] }))
  }

  const groups = useMemo(() => {
    if (groupMode !== 'host') return []
    const bucket = new Map<
      string,
      {
        key: string
        nodeLabel: string
        platformLabel: string
        totalCpu: number
        totalMemoryMiB: number
        items: VirtualMachine[]
      }
    >()
    for (const vm of page.items) {
      const node = vm.node || vm.namespace || localeText(localeCode, '未调度', 'Unscheduled')
      const platform =
        vm.connectionName ||
        (vm.connectionId ? clusterNameMap.get(vm.connectionId) : undefined) ||
        vm.connectionId ||
        '-'
      const key = `${vm.connectionId || 'unknown'}::${vm.node || vm.namespace || 'unscheduled'}`
      const existing = bucket.get(key) ?? {
        key,
        nodeLabel: node,
        platformLabel: platform,
        totalCpu: 0,
        totalMemoryMiB: 0,
        items: [],
      }
      existing.totalCpu += vm.cpu ?? 0
      existing.totalMemoryMiB += vm.memoryMiB ?? 0
      existing.items.push(vm)
      bucket.set(key, existing)
    }
    return Array.from(bucket.values())
  }, [clusterNameMap, groupMode, localeCode, page.items])

  const renderCard = (vm: VirtualMachine) => {
    const displayStatus = virtualMachineDisplayStatus(vm)
    const observation = virtualMachineObservation(vm)
    const isStale = displayStatus === 'stale'
    const isRunning = displayStatus === 'running'
    const isStopped = displayStatus === 'stopped' || displayStatus === 'shutdown'
    const canPower = (action: string) => hasAllowedAction(vm.allowedActions, action)
    const primaryIp = vm.ipAddresses?.[0]
    const platformName =
      vm.connectionName ||
      (vm.connectionId ? clusterNameMap.get(vm.connectionId) : undefined) ||
      vm.connectionId
    const labels = extractVmAssetLabels(vm.labels)
    const runtimeHost = extractVmRuntimeHost(vm)
    const microBadges: Array<{ key: string; label: string; tone: 'blue' | 'cyan' | 'gold' }> = []
    if (runtimeHost) {
      microBadges.push({ key: 'host', label: runtimeHost, tone: 'blue' })
    }
    if (labels.env && microBadges.length < 2) {
      microBadges.push({ key: 'env', label: labels.env, tone: 'cyan' })
    }
    if (labels.owner && microBadges.length < 2) {
      microBadges.push({ key: 'owner', label: labels.owner, tone: 'gold' })
    }
    const activeOp = latestActionableOperation(vm.id, operations)
    const opPending = activeOp ? isPendingOperation(activeOp.status) : false
    const opFailed = activeOp ? isAbnormalOperation(activeOp.status) : false
    const selected = isResourceSelected(vm.id)

    const menuItems = [
      ...(canPower('resize')
        ? [
            {
              key: 'resize',
              icon: <AnimatedIcon name="settings" />,
              label: localeText(localeCode, '调整虚拟机规格', 'Resize virtual machine'),
              onClick: () => onResize(vm),
            },
          ]
        : []),
      ...(canCreateVMs && vm.provider === 'pve' && pveVMSourceRef(vm)
        ? [
            {
              key: 'clone',
              icon: <AnimatedIcon name="copy" />,
              label: localeText(localeCode, '克隆虚拟机', 'Clone virtual machine'),
              onClick: () => onClone(vm),
            },
          ]
        : []),
      ...(canPower('restart')
        ? [
            {
              key: 'restart',
              icon: <AnimatedIcon name="refresh-cw" />,
              label: localeText(localeCode, '重启虚拟机', 'Restart virtual machine'),
              disabled: powerBusy,
              onClick: () => onRestart(vm),
            },
          ]
        : []),
      ...(canPower('stop')
        ? [
            {
              key: 'stop',
              icon: <AnimatedIcon name="power" />,
              label: localeText(localeCode, '停止虚拟机', 'Stop virtual machine'),
              danger: true,
              disabled: powerBusy,
              onClick: () => onStop(vm),
            },
          ]
        : []),
      {
        key: 'operations',
        icon: <AnimatedIcon name="file-search" />,
        label: localeText(localeCode, '历史操作', 'Operation history'),
        onClick: () => {
          const target = vmDetailPath(vm.id, 'operations')
          armComputeSplitDetail(target, undefined, currentPathname)
          navigate(target)
        },
      },
      ...(canPower('delete')
        ? [
            { type: 'divider' as const },
            {
              key: 'delete',
              icon: <AnimatedIcon name="trash-2" />,
              label: localeText(localeCode, '删除虚拟机', 'Delete virtual machine'),
              danger: true,
              onClick: () => onDelete(vm),
            },
          ]
        : []),
    ]

    return (
      <article
        key={vm.id}
        data-testid={`vm-card-${vm.id}`}
        className={['soha-vm-machine-card', selected ? 'soha-compute-card-inspected' : '']
          .filter(Boolean)
          .join(' ')}
        onClick={(event) => {
          const target = event.target as HTMLElement | null
          if (target?.closest('button, a, .ant-dropdown, .ant-typography-copy')) return
          openVmInPane(vm.id, event)
        }}
      >
        <div className="soha-vm-machine-card__header">
          <div className="soha-vm-machine-card__identity">
            <span
              className={`soha-vm-status-dot ${statusDotClass(displayStatus)}`}
              aria-hidden="true"
            />
            <span className="soha-vm-machine-card__icon" aria-hidden="true">
              <AnimatedIcon name="server" />
            </span>
            <div className="soha-vm-machine-card__titles">
              <ComputeSplitLink
                to={vmDetailPath(vm.id)}
                className="soha-vm-machine-card__name"
                label={vm.name}
                title={vm.name}
              />
              <div className="soha-vm-machine-card__subtitle">
                {isStale ? <StatusTag value="stale" /> : null}
                {!isStale && displayStatus ? <StatusTag value={displayStatus} /> : null}
                {observation.hostname && observation.hostname !== vm.name ? (
                  <span>{observation.hostname}</span>
                ) : vm.config?.osType ? (
                  <span>{String(vm.config.osType)}</span>
                ) : null}
              </div>
            </div>
          </div>
          <div
            className="soha-vm-machine-card__header-actions"
            onClick={(event) => event.stopPropagation()}
          >
            {vm.provider ? (
              <MetadataTag
                label={providerLabel(vm.provider)}
                tone={vm.provider === 'pve' ? 'gold' : 'cyan'}
              />
            ) : null}
            <TableRowActionMenu targetLabel={vm.name} items={menuItems} />
          </div>
        </div>

        <div className="soha-vm-machine-card__body">
          <div className="soha-vm-card-specs">
            <div className="soha-vm-card-spec-slot">
              <span className="soha-vm-card-spec-slot__label">vCPU</span>
              <span className="soha-vm-card-spec-slot__value">
                {vm.cpu != null ? `${vm.cpu}` : '-'}
              </span>
            </div>
            <div className="soha-vm-card-spec-slot">
              <span className="soha-vm-card-spec-slot__label">
                {localeText(localeCode, '内存', 'Memory')}
              </span>
              <span className="soha-vm-card-spec-slot__value">{formatMemory(vm.memoryMiB)}</span>
            </div>
            <div className="soha-vm-card-spec-slot">
              <span className="soha-vm-card-spec-slot__label">
                {localeText(localeCode, '磁盘', 'Disk')}
              </span>
              <span className="soha-vm-card-spec-slot__value">
                {vm.diskGiB != null ? `${vm.diskGiB} GiB` : '-'}
              </span>
            </div>
          </div>

          <div className="soha-vm-machine-card__meta">
            {primaryIp ? (
              <Text copyable={{ text: primaryIp }} className="soha-vm-machine-card__ip">
                {primaryIp}
              </Text>
            ) : vm.provider === 'pve' && isRunning ? (
              <span className="soha-vm-machine-card__ip-hint">
                {localeText(
                  localeCode,
                  '未上报 IP（需安装 Guest Agent）',
                  'No IP reported (install Guest Agent)',
                )}
              </span>
            ) : (
              <span className="soha-vm-machine-card__ip-hint">-</span>
            )}
            <div className="soha-vm-machine-card__location">
              <span>{vm.node || vm.namespace || '-'}</span>
              {platformName ? (
                <>
                  <span>·</span>
                  <span>{platformName}</span>
                </>
              ) : null}
            </div>
          </div>

          {microBadges.length > 0 ? (
            <div className="soha-vm-machine-card__badges">
              {microBadges.map((badge) => (
                <MetadataTag key={badge.key} label={badge.label} tone={badge.tone} />
              ))}
            </div>
          ) : null}
        </div>

        <div className="soha-vm-machine-card__footer" onClick={(event) => event.stopPropagation()}>
          <div className="soha-vm-machine-card__primary-actions">
            {isRunning ? (
              <>
                {canAccessConsole ? (
                  <Button
                    size="small"
                    icon={<AnimatedIcon name="desktop" />}
                    onClick={(event) => openVmInPane(vm.id, event, 'console')}
                  >
                    VNC
                  </Button>
                ) : null}
                <Button
                  size="small"
                  icon={<AnimatedIcon name="code" />}
                  onClick={(event) => openVmInPane(vm.id, event, 'ssh')}
                >
                  SSH
                </Button>
              </>
            ) : isStopped ? (
              <>
                {canPower('start') ? (
                  <Button
                    size="small"
                    type="primary"
                    icon={<AnimatedIcon name="play-circle" />}
                    disabled={powerBusy}
                    onClick={() => onStart(vm)}
                  >
                    {localeText(localeCode, '启动', 'Start')}
                  </Button>
                ) : null}
                {canPower('resize') ? (
                  <Button
                    size="small"
                    icon={<AnimatedIcon name="settings" />}
                    onClick={() => onResize(vm)}
                  >
                    {localeText(localeCode, '调整规格', 'Resize')}
                  </Button>
                ) : null}
              </>
            ) : (
              <Button size="small" onClick={(event) => openVmInPane(vm.id, event)}>
                {localeText(localeCode, '查看详情', 'Inspect')}
              </Button>
            )}
          </div>
          {isRunning ? (
            <div className="soha-vm-machine-card__quick-icons">
              {canPower('restart') ? (
                <Tooltip title={localeText(localeCode, '重启', 'Restart')}>
                  <Button
                    size="small"
                    type="text"
                    aria-label={localeText(localeCode, `重启 ${vm.name}`, `Restart ${vm.name}`)}
                    icon={<AnimatedIcon name="refresh-cw" />}
                    disabled={powerBusy}
                    onClick={() => onRestart(vm)}
                  />
                </Tooltip>
              ) : null}
              {canPower('stop') ? (
                <Tooltip title={localeText(localeCode, '关机', 'Stop')}>
                  <Button
                    size="small"
                    type="text"
                    danger
                    aria-label={localeText(localeCode, `关机 ${vm.name}`, `Stop ${vm.name}`)}
                    icon={<AnimatedIcon name="power" />}
                    disabled={powerBusy}
                    onClick={() => onStop(vm)}
                  />
                </Tooltip>
              ) : null}
            </div>
          ) : null}
        </div>

        {activeOp ? (
          <div
            className={['soha-vm-machine-card__task-bar', opFailed ? 'is-failed' : '']
              .filter(Boolean)
              .join(' ')}
            onClick={(event) => event.stopPropagation()}
          >
            <span className="soha-vm-machine-card__task-text">
              {opPending ? <Spin size="small" /> : null}
              <span>
                {operationKindLabel(activeOp, localeCode)}
                {latestNonEmptyOperationMessage(activeOp)
                  ? ` · ${latestNonEmptyOperationMessage(activeOp)}`
                  : ''}
              </span>
            </span>
            <span className="soha-vm-machine-card__task-actions">
              <Button
                size="small"
                type="link"
                onClick={(event) => openVmInPane(vm.id, event, 'operations')}
              >
                {localeText(localeCode, '查看日志', 'Logs')}
              </Button>
              {opFailed && canRetryOperations ? (
                <Button size="small" type="link" onClick={() => onRetryOperation(activeOp)}>
                  {localeText(localeCode, '重试', 'Retry')}
                </Button>
              ) : null}
            </span>
          </div>
        ) : null}
      </article>
    )
  }

  if (loading && page.items.length === 0) {
    return (
      <div className="soha-vm-card-wall-stage">
        <div className="soha-vm-card-grid">
          {Array.from({ length: 6 }).map((_, index) => (
            <div key={index} className="soha-vm-machine-card" style={{ padding: 14 }}>
              <Skeleton active paragraph={{ rows: 3 }} />
            </div>
          ))}
        </div>
      </div>
    )
  }

  if (page.items.length === 0) {
    return (
      <div className="soha-vm-card-wall-empty">
        <Empty
          description={
            errorMessage ||
            localeText(localeCode, '暂无匹配的虚拟机', 'No matching virtual machines')
          }
        />
      </div>
    )
  }

  return (
    <div className="soha-vm-card-wall-stage" data-testid="vm-card-wall">
      {groupMode === 'host' ? (
        groups.map((group) => {
          const collapsed = Boolean(collapsedGroups[group.key])
          return (
            <section key={group.key} className="soha-vm-host-group">
              <button
                type="button"
                className="soha-vm-host-group__header"
                aria-expanded={!collapsed}
                onClick={() => toggleGroup(group.key)}
              >
                <span className="soha-vm-host-group__title">
                  <AnimatedIcon name={collapsed ? 'chevron-right' : 'chevron-down'} />
                  <span>{group.nodeLabel}</span>
                  <span className="soha-vm-host-group__platform">{group.platformLabel}</span>
                </span>
                <span className="soha-vm-host-group__stats">
                  <span>
                    {localeText(
                      localeCode,
                      `${group.items.length} 台`,
                      `${group.items.length} VMs`,
                    )}
                  </span>
                  <span>{group.totalCpu} vCPU</span>
                  <span>{formatMemory(group.totalMemoryMiB)}</span>
                </span>
              </button>
              {!collapsed ? (
                <div className="soha-vm-card-grid">{group.items.map(renderCard)}</div>
              ) : null}
            </section>
          )
        })
      ) : (
        <div className="soha-vm-card-grid">{page.items.map(renderCard)}</div>
      )}
      <div className="soha-vm-card-wall-pagination">
        <Pagination
          current={page.page}
          pageSize={page.pageSize}
          total={page.total}
          pageSizeOptions={[12, 24, 48]}
          showSizeChanger
          showTotal={(total, range) =>
            localeText(
              localeCode,
              virtualizationPageSummary(total, range),
              total > 0 ? `${range[0]}-${range[1]} of ${total}` : '0 of 0',
            )
          }
          onChange={(nextPage, nextSize) => {
            if (nextSize !== page.pageSize) {
              onPageSizeChange(nextSize)
            } else {
              onPageChange(nextPage)
            }
          }}
        />
      </div>
    </div>
  )
}
