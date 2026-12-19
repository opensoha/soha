import { operationModalStyles, viewportModalStyle } from '@/components/modal-styles'
import { ContextFeedback } from '@/components/context-feedback'
import { readableQueryData, writeOutcomeUnknown } from '@/utils/query-feedback'
import { ReadFeedback } from '@/components/request-feedback'
import {
  antdSortOrder,
  ComputeListToolbar,
  ComputeMutationFeedback,
  ComputeSplitLink,
  extractTableSort,
  useComputeSplitSelection,
} from '@/features/compute'
import { useCallback, useEffect, useLayoutEffect, useMemo, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  App,
  Button,
  Form,
  Input,
  Modal,
  Select,
  Space,
  Spin,
  Switch,
  Tooltip,
  Typography,
} from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { hasAllowedAction, hasPermission, usePermissionSnapshot } from '@/features/auth'
import { useAIPageContext } from '@/features/copilot'
import { useWorkbenchModuleEnabled } from '@/features/modules'
import { localeText, useI18n } from '@/i18n'
import { dockerApi, dockerKeys } from '@/features/docker'
import type { DockerQuickCreateHostInput } from '@/features/docker'
import { formatDateTime } from '@/utils/time'
import { tableColumnPresets } from '@/utils/table-columns'
import { createUUID } from '@/utils/uuid'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import type { OperationalPlan } from '@opensoha/contracts/gen/ts/sohaapi'
import { virtualizationKeys } from '@/features/virtualization/keys'
import {
  invalidateVirtualizationQueries,
  virtualizationMutations,
  withVirtualizationMutationSuccess,
} from '@/features/virtualization/mutations'
import { virtualizationQueries } from '@/features/virtualization/queries'
import { useVirtualizationPermissions } from '@/features/virtualization/shared/use-virtualization-permissions'
import { VirtualizationAdminTable } from '@/features/virtualization/shared/ui'
import { TableCellText } from '@/components/table-cell-content'
import {
  buildCreateVmPayload,
  buildRuntimeHostProvisionPayload,
  filterVmCreateFlavors,
  normalizePage,
  virtualMachineDisplayStatus,
  virtualMachineObservation,
  virtualizationPageSummary,
  providerLabel,
} from '@/features/virtualization/virtualization-model'
import type { VirtualMachineFormValues } from '@/features/virtualization/virtualization-model'
import { useTaskStream } from '@/features/virtualization/use-task-stream'
import { secretQueries, buildSecretReference } from '@/features/secrets'
import '@/features/virtualization/virtualization-workbench.css'
import './list-page.css'
import type {
  VirtualMachine,
  CreateVirtualMachineInput,
  VirtualMachineDevice,
  VirtualizationListParams,
  VirtualizationOperation,
  VirtualizationPage,
} from '@/features/virtualization/virtualization-types'
import { AnimatedIcon } from '@/components/animated-icon'
import { VmCardWall, type VmCardGroupMode } from './vm-card-wall'
import { VmCreateInspector } from './vm-create-inspector'
import { VmResizeInspector, type VirtualMachineResizeFormValues } from './vm-resize-inspector'

const { Text } = Typography
const VIEW_MODE_STORAGE_KEY = 'soha:compute:vm-view-mode'

type VmViewMode = 'card' | 'table'

type PendingCreate =
  | { kind: 'vm'; idempotencyKey: string; payload: CreateVirtualMachineInput }
  | { kind: 'runtime'; idempotencyKey: string; payload: DockerQuickCreateHostInput }

const tableEllipsis = { showTitle: false } as const

function loadSavedViewMode(): VmViewMode {
  try {
    return window.localStorage.getItem(VIEW_MODE_STORAGE_KEY) === 'table' ? 'table' : 'card'
  } catch {
    return 'card'
  }
}

function saveViewMode(mode: VmViewMode) {
  try {
    window.localStorage.setItem(VIEW_MODE_STORAGE_KEY, mode)
  } catch {
    /* Ignore storage quota/privacy restrictions. */
  }
}

export function pveVMSourceRef(item: VirtualMachine) {
  const reference = String(
    item.externalId || item.config?.vmid || item.sourceRef || item.config?.sourceRef || '',
  ).trim()
  return /^[1-9]\d*$/.test(reference) ? reference : ''
}

export function defaultRootDisk(
  disks: VirtualMachineDevice[],
  currentSizeGiB?: number,
): VirtualMachineDevice | undefined {
  const matchingSize = disks.filter((disk) => disk.sizeGiB === currentSizeGiB)
  return (
    matchingSize.find((disk) => /^(?:scsi|virtio|sata|ide)0$/i.test(disk.id)) ??
    matchingSize[0] ??
    disks.find((disk) => /^(?:scsi|virtio|sata|ide)0$/i.test(disk.id)) ??
    disks[0]
  )
}

function statusTag(value?: string) {
  if (!value) return <Text type="secondary">-</Text>
  return <StatusTag value={value} />
}

function tableTooltipText(value: unknown) {
  const text = String(value ?? '').trim() || '-'
  return <TableCellText className="soha-vrt-table-tooltip-text" value={text} />
}

function providerTag(provider?: string) {
  return <MetadataTag label={providerLabel(provider)} tone={provider === 'pve' ? 'gold' : 'cyan'} />
}

function vmResourceTag(value?: string, identity = value) {
  if (!value) return <Text type="secondary">-</Text>
  const tones = ['blue', 'cyan', 'purple', 'gold', 'orange'] as const
  let hash = 0
  for (const character of identity || value) hash = (hash * 31 + character.charCodeAt(0)) >>> 0
  return <MetadataTag label={value} title={value} tone={tones[hash % tones.length]} />
}

function vmIdentity(record: VirtualMachine) {
  const hostname = virtualMachineObservation(record).hostname
  return (
    <span className="soha-vrt-vm-identity-copy">
      <ComputeSplitLink
        className="soha-vrt-vm-name"
        to={`/compute/virtualization/vms/${encodeURIComponent(record.id)}`}
        label={record.name}
      />
      {hostname && hostname !== record.name ? <Text type="secondary">{hostname}</Text> : null}
    </span>
  )
}

function memoryLabel(memoryMiB?: number) {
  if (!memoryMiB) return ''
  return memoryMiB % 1024 === 0 ? `${memoryMiB / 1024} GiB` : `${memoryMiB} MiB`
}

interface TaskProgressBannerProps {
  task: VirtualizationOperation | null
  status: 'idle' | 'streaming' | 'done' | 'error'
  title: string
  onCancel?: () => void
  cancelling?: boolean
}

function TaskProgressBanner({
  task,
  status,
  title,
  onCancel,
  cancelling,
}: TaskProgressBannerProps) {
  const { localeCode } = useI18n()
  if (status === 'idle' || status === 'done') return null
  const isError = status === 'error'
  const description =
    task?.message ||
    (isError
      ? localeText(
          localeCode,
          '与服务器的实时连接已断开',
          'The real-time connection to the server was interrupted',
        )
      : localeText(localeCode, '正在等待任务完成...', 'Waiting for the task to complete...'))
  const taskStatus = task?.status ? <StatusTag value={task.status} /> : null
  return (
    <ContextFeedback
      className="soha-vrt-task-banner"
      type={isError ? 'warning' : 'info'}
      showIcon
      icon={isError ? undefined : <Spin size="small" />}
      title={
        <Space>
          <span>{title}</span>
          {taskStatus}
        </Space>
      }
      description={description}
      action={
        onCancel && task?.id ? (
          <Button size="small" danger onClick={onCancel} loading={cancelling}>
            {localeText(localeCode, '取消任务', 'Cancel task')}
          </Button>
        ) : null
      }
    />
  )
}

function pageTablePagination<T>(
  page: VirtualizationPage<T>,
  setFilters: React.Dispatch<React.SetStateAction<VirtualizationListParams>>,
) {
  return {
    current: page.page,
    pageSize: page.pageSize,
    pageSizeOptions: [12, 24, 48],
    total: page.total,
    onPageChange: (pageNumber: number) =>
      setFilters((current) => ({ ...current, page: pageNumber })),
    onPageSizeChange: (pageSize: number) =>
      setFilters((current) => ({ ...current, page: 1, pageSize })),
  }
}

export function VirtualizationVmsPage() {
  const [viewMode, setViewMode] = useState<VmViewMode>(loadSavedViewMode)
  const [groupMode, setGroupMode] = useState<VmCardGroupMode>('flat')
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [currentStep, setCurrentStep] = useState(0)
  const [filters, setFilters] = useState<VirtualizationListParams>({ page: 1, pageSize: 12 })
  const [searchParams, setSearchParams] = useSearchParams()
  const cloneSourceId = searchParams.get('clone') ?? ''
  const [form] = Form.useForm<VirtualMachineFormValues>()
  const [createFormVersion, setCreateFormVersion] = useState(0)
  const [pendingTaskId, setPendingTaskId] = useState<string | null>(null)
  const [createPlan, setCreatePlan] = useState<OperationalPlan | null>(null)
  const [pendingCreate, setPendingCreate] = useState<PendingCreate | null>(null)
  const [pendingResizeTaskId, setPendingResizeTaskId] = useState<string | null>(null)
  const [resizeTarget, setResizeTarget] = useState<VirtualMachine | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<VirtualMachine | null>(null)
  const [cloneSource, setCloneSource] = useState<VirtualMachine | null>(null)
  const [resizeForm] = Form.useForm<VirtualMachineResizeFormValues>()
  const { isResourceSelected } = useComputeSplitSelection('/compute/virtualization/vms')

  useLayoutEffect(() => {
    if (createFormVersion > 0) form.resetFields()
  }, [createFormVersion, form])

  const {
    virtualizationModuleEnabled,
    canCreateVMs,
    canViewVMOperations,
    canAccessConsole,
    canRetryOperations,
  } = useVirtualizationPermissions()
  const permissionSnapshotQuery = usePermissionSnapshot()
  const { moduleEnabled: dockerModuleEnabled } = useWorkbenchModuleEnabled('docker')
  const canCreateRuntimeHosts =
    dockerModuleEnabled && hasPermission(permissionSnapshotQuery.data?.data, 'docker.hosts.create')
  const queryClient = useQueryClient()
  const { message, modal } = App.useApp()
  const { localeCode } = useI18n()

  const createProvider = Form.useWatch('provider', form) ?? 'kubevirt'
  const createSourceMode =
    Form.useWatch('sourceMode', form) ??
    (createProvider === 'pve' ? 'template_clone' : 'datasource_clone')
  const enableCloudInit = Form.useWatch('enableCloudInit', form) ?? false
  const managedGuestAccess = Form.useWatch('managedGuestAccess', form) ?? false
  const guestSecretsQuery = useQuery(
    secretQueries.list({}, hasPermission(permissionSnapshotQuery.data?.data, 'secret.view')),
  )
  const registerRuntimeHost = Form.useWatch('registerRuntimeHost', form) ?? false
  const kubevirtNetworkType = Form.useWatch('kubevirtNetworkType', form) ?? 'pod'
  const selectedConnectionId = Form.useWatch('connectionId', form)
  const selectedFlavorId = Form.useWatch('flavorId', form)

  const { task: streamedTask, status: streamStatus } = useTaskStream(
    pendingTaskId,
    virtualizationModuleEnabled && canViewVMOperations,
  )
  const { task: streamedResizeTask, status: resizeStreamStatus } = useTaskStream(
    pendingResizeTaskId,
    virtualizationModuleEnabled && canViewVMOperations,
  )

  useEffect(() => {
    if (streamStatus === 'done') {
      const success = streamedTask?.status === 'completed'
      message[success ? 'success' : 'error'](
        success
          ? localeText(
              localeCode,
              '虚拟机创建任务已完成，资源记录待核对',
              'VM create task completed; verify the resource record',
            )
          : localeText(
              localeCode,
              `虚拟机创建失败: ${streamedTask?.message ?? '未知错误'}`,
              `Virtual machine creation failed: ${streamedTask?.message ?? 'Unknown error'}`,
            ),
      )
      setPendingTaskId(null)
      void invalidateVirtualizationQueries(queryClient, [virtualizationKeys.all])
    }
  }, [localeCode, message, queryClient, streamStatus, streamedTask])

  useEffect(() => {
    if (resizeStreamStatus !== 'done') return
    const success = streamedResizeTask?.status === 'completed'
    message[success ? 'success' : 'error'](
      success
        ? localeText(
            localeCode,
            '规格调整任务已完成，资源记录待核对',
            'Resize task completed; verify the resource record',
          )
        : localeText(
            localeCode,
            `虚拟机规格调整失败: ${streamedResizeTask?.message ?? '未知错误'}`,
            `Virtual machine resize failed: ${streamedResizeTask?.message ?? 'Unknown error'}`,
          ),
    )
    setPendingResizeTaskId(null)
    void invalidateVirtualizationQueries(queryClient, [virtualizationKeys.all])
  }, [localeCode, message, queryClient, resizeStreamStatus, streamedResizeTask])

  const cancelCreateMutation = useMutation(
    withVirtualizationMutationSuccess(virtualizationMutations.cancelOperation(queryClient), () =>
      message.info(
        localeText(localeCode, '已请求取消创建任务', 'Create task cancellation requested'),
      ),
    ),
  )
  const retryOperationMutation = useMutation(
    withVirtualizationMutationSuccess(virtualizationMutations.retryOperation(queryClient), () =>
      message.info(localeText(localeCode, '已提交重试请求', 'Retry submitted')),
    ),
  )

  const vmsQuery = useQuery(virtualizationQueries.vms(filters, virtualizationModuleEnabled))
  const vmOperationsQuery = useQuery(
    virtualizationQueries.operations(
      { assetType: 'vm' },
      virtualizationModuleEnabled && canViewVMOperations,
    ),
  )
  const cloneSourceQuery = useQuery(
    virtualizationQueries.vmDetail(
      cloneSourceId,
      virtualizationModuleEnabled && canCreateVMs && Boolean(cloneSourceId),
    ),
  )
  const clustersQuery = useQuery(virtualizationQueries.clusters(virtualizationModuleEnabled))
  const imagesQuery = useQuery(virtualizationQueries.imageOptions(virtualizationModuleEnabled))
  const flavorsQuery = useQuery(virtualizationQueries.flavors(virtualizationModuleEnabled))
  const pveCloneSourcesQuery = useQuery(
    virtualizationQueries.vms(
      { connectionId: selectedConnectionId, page: 1, pageSize: 500 },
      virtualizationModuleEnabled && createProvider === 'pve' && Boolean(selectedConnectionId),
    ),
  )

  const createPlanMutation = useMutation({
    ...virtualizationMutations.planCreateVm(),
    onSuccess: (plan, payload) => {
      setCreatePlan(plan)
      setPendingCreate({ kind: 'vm', idempotencyKey: createUUID(), payload })
      setCurrentStep(2)
    },
  })
  const runtimePlanMutation = useMutation({
    mutationFn: dockerApi.planQuickCreateHost,
    onSuccess: (plan, payload) => {
      setCreatePlan(plan)
      setPendingCreate({ kind: 'runtime', idempotencyKey: createUUID(), payload })
      setCurrentStep(2)
    },
  })
  const createMutation = useMutation(
    withVirtualizationMutationSuccess(
      virtualizationMutations.createVm(queryClient),
      (operation) => {
        const taskId = operation.id
        if (taskId) {
          message.info(
            localeText(
              localeCode,
              '虚拟机创建任务已提交，正在跟踪进度...',
              'Virtual machine create task submitted; tracking progress...',
            ),
          )
          setPendingTaskId(taskId)
        } else {
          message.success(
            localeText(localeCode, '虚拟机创建任务已提交', 'Virtual machine create task submitted'),
          )
        }
        setCreatePlan(null)
        setPendingCreate(null)
        setCurrentStep(0)
        setDrawerOpen(false)
        setCloneSource(null)
        form.resetFields()
      },
    ),
  )
  const runtimeCreateMutation = useMutation({
    mutationFn: ({ payload, idempotencyKey }: Extract<PendingCreate, { kind: 'runtime' }>) =>
      dockerApi.quickCreateHost(payload, idempotencyKey),
    onSuccess: () => {
      message.success(
        localeText(
          localeCode,
          '虚拟机与运行时主机构建任务已提交',
          'Virtual machine and runtime host build task submitted',
        ),
      )
      setCreatePlan(null)
      setPendingCreate(null)
      setCurrentStep(0)
      setDrawerOpen(false)
      form.resetFields()
      void queryClient.invalidateQueries({ queryKey: dockerKeys.all })
      void invalidateVirtualizationQueries(queryClient, [virtualizationKeys.all])
    },
    onError: (error) => void message.error(error.message),
  })
  const powerMutation = useMutation(
    withVirtualizationMutationSuccess(virtualizationMutations.powerVm(queryClient), () =>
      message.success(localeText(localeCode, '电源操作已提交', 'Power operation submitted')),
    ),
  )
  const resizeMutation = useMutation(
    withVirtualizationMutationSuccess(
      virtualizationMutations.resizeVm(queryClient),
      (operation) => {
        if (operation.id) {
          message.info(
            localeText(
              localeCode,
              '调整规格任务已提交，正在跟踪进度...',
              'Resize task submitted; tracking progress...',
            ),
          )
          setPendingResizeTaskId(operation.id)
        } else {
          message.success(localeText(localeCode, '调整规格任务已提交', 'Resize task submitted'))
        }
        setResizeTarget(null)
      },
    ),
  )
  const resizeDevicesQuery = useQuery(
    virtualizationQueries.vmDevices(resizeTarget?.id ?? '', Boolean(resizeTarget)),
  )

  const discoveredDisks = (resizeDevicesQuery.data ?? []).filter((item) => item.kind === 'disk')
  const discoveredNetworks = (resizeDevicesQuery.data ?? []).filter(
    (item) => item.kind === 'network',
  )
  const clusters = readableQueryData(clustersQuery) ?? []
  const providerOptions = useMemo(
    () =>
      Array.from(new Set(clusters.map((item) => item.provider).filter(Boolean))).map((value) => ({
        value: value!,
        label: providerLabel(value),
      })),
    [clusters],
  )
  const defaultProvider =
    providerOptions.find((item) => item.value === 'kubevirt')?.value ?? providerOptions[0]?.value
  const images = normalizePage(readableQueryData(imagesQuery), 1, 200).items
  const pveCloneSources = normalizePage(pveCloneSourcesQuery.data, 1, 500).items.filter(
    (item) =>
      item.provider === 'pve' &&
      item.connectionId === selectedConnectionId &&
      item.status !== 'deleted' &&
      pveVMSourceRef(item),
  )
  const flavors = readableQueryData(flavorsQuery) ?? []
  const compatibleFlavors = useMemo(
    () => filterVmCreateFlavors(flavors, createProvider, selectedConnectionId),
    [createProvider, flavors, selectedConnectionId],
  )
  useEffect(() => {
    if (selectedFlavorId && !compatibleFlavors.some((flavor) => flavor.id === selectedFlavorId)) {
      form.setFieldValue('flavorId', undefined)
    }
  }, [compatibleFlavors, form, selectedFlavorId])

  const selectedCluster = useMemo(
    () => clusters.find((item) => item.id === selectedConnectionId),
    [clusters, selectedConnectionId],
  )
  const pveCapabilityAssets = useMemo(
    () =>
      images.filter(
        (item) =>
          item.provider === 'pve' &&
          (!selectedConnectionId || item.connectionId === selectedConnectionId),
      ),
    [images, selectedConnectionId],
  )
  const pveNodeOptions = useMemo(
    () =>
      Array.from(
        new Set(
          [
            typeof selectedCluster?.config?.defaultNode === 'string'
              ? selectedCluster.config.defaultNode
              : '',
            ...pveCapabilityAssets.map((item) => item.node || ''),
          ]
            .map((value) => value.trim())
            .filter(Boolean),
        ),
      ).map((value) => ({ value, label: value })),
    [pveCapabilityAssets, selectedCluster?.config?.defaultNode],
  )
  const pveStorageOptions = useMemo(
    () =>
      Array.from(
        new Set(
          [
            typeof selectedCluster?.config?.defaultStorage === 'string'
              ? selectedCluster.config.defaultStorage
              : '',
            ...pveCapabilityAssets
              .filter((item) => item.assetKind === 'storage' || item.sourceKind === 'storage')
              .map((item) => item.storage || item.name || ''),
          ]
            .map((value) => value.trim())
            .filter(Boolean),
        ),
      ).map((value) => ({ value, label: value })),
    [pveCapabilityAssets, selectedCluster?.config?.defaultStorage],
  )
  const discoveredStorageOptions = Array.from(
    new Set([
      ...pveStorageOptions.map((item) => item.value),
      ...discoveredDisks.map((item) => item.storage).filter((v): v is string => Boolean(v)),
    ]),
  ).map((value) => ({ value, label: value }))
  const pveSnippetStorageOptions = useMemo(
    () =>
      Array.from(
        new Set(
          [
            typeof selectedCluster?.config?.defaultSnippetStorage === 'string'
              ? selectedCluster.config.defaultSnippetStorage
              : '',
            typeof selectedCluster?.config?.snippetStorage === 'string'
              ? selectedCluster.config.snippetStorage
              : '',
            ...pveCapabilityAssets
              .filter(
                (item) =>
                  (item.assetKind === 'storage' || item.sourceKind === 'storage') &&
                  (item.config?.supportsSnippets === true ||
                    item.config?.supportsSnippets === 'true' ||
                    String(item.config?.content || '')
                      .split(',')
                      .map((part) => part.trim())
                      .includes('snippets')),
              )
              .map((item) => item.storage || item.name || ''),
          ]
            .map((value) => value.trim())
            .filter(Boolean),
        ),
      ).map((value) => ({ value, label: value })),
    [
      pveCapabilityAssets,
      selectedCluster?.config?.defaultSnippetStorage,
      selectedCluster?.config?.snippetStorage,
    ],
  )
  const pveBridgeOptions = useMemo(
    () =>
      Array.from(
        new Set(
          [
            typeof selectedCluster?.config?.defaultBridge === 'string'
              ? selectedCluster.config.defaultBridge
              : '',
            ...pveCapabilityAssets
              .filter((item) => item.assetKind === 'network' || item.sourceKind === 'network')
              .filter(
                (item) =>
                  item.config?.bridge === true ||
                  item.config?.bridge === 'true' ||
                  item.name?.startsWith('vmbr'),
              )
              .map((item) =>
                item.config?.network && typeof item.config.network === 'string'
                  ? item.config.network
                  : item.name || '',
              ),
          ]
            .map((value) => value.trim())
            .filter(Boolean),
        ),
      ).map((value) => ({ value, label: value })),
    [pveCapabilityAssets, selectedCluster?.config?.defaultBridge],
  )
  const discoveredNetworkOptions = Array.from(
    new Set([
      ...discoveredNetworks.map((item) => item.network).filter((v): v is string => Boolean(v)),
      ...pveBridgeOptions.map((item) => item.value),
    ]),
  ).map((value) => ({ value, label: value }))

  const openCloneModal = useCallback(
    (source: VirtualMachine) => {
      if (createPlanMutation.isPending || runtimePlanMutation.isPending) return
      createPlanMutation.reset()
      runtimePlanMutation.reset()
      setCreatePlan(null)
      setPendingCreate(null)
      setCurrentStep(0)
      setCloneSource(source)
      setCreateFormVersion((version) => version + 1)
      setDrawerOpen(true)
    },
    [
      createPlanMutation.isPending,
      createPlanMutation.reset,
      runtimePlanMutation.isPending,
      runtimePlanMutation.reset,
    ],
  )

  useEffect(() => {
    const source = cloneSourceQuery.data?.vm
    if (!cloneSourceId || !source) return
    if (source.provider === 'pve' && pveVMSourceRef(source)) {
      openCloneModal(source)
    } else {
      void message.warning(
        localeText(
          localeCode,
          '当前 Provider 暂不支持从虚拟机快捷克隆',
          'This provider does not support quick cloning from a virtual machine',
        ),
      )
    }
    const next = new URLSearchParams(searchParams)
    next.delete('clone')
    setSearchParams(next, { replace: true })
  }, [
    cloneSourceId,
    cloneSourceQuery.data?.vm,
    localeCode,
    message,
    openCloneModal,
    searchParams,
    setSearchParams,
  ])

  const vmPage = normalizePage(
    readableQueryData(vmsQuery),
    filters.page ?? 1,
    filters.pageSize ?? 12,
  )
  const vmOperations = useMemo(() => {
    const raw = readableQueryData(vmOperationsQuery)
    const items = Array.isArray(raw)
      ? raw
      : ((raw as { items?: VirtualizationOperation[] } | undefined)?.items ?? [])
    const live = [streamedTask, streamedResizeTask].filter((op): op is VirtualizationOperation =>
      Boolean(op),
    )
    if (live.length === 0) return items
    const liveIds = new Set(live.map((item) => item.id))
    return [...live, ...items.filter((item) => !liveIds.has(item.id))]
  }, [streamedResizeTask, streamedTask, vmOperationsQuery])

  const selectedFlavor = compatibleFlavors.find((item) => item.id === selectedFlavorId)

  useAIPageContext({
    sourceWorkbench: 'compute',
    sourceTitle: localeText(localeCode, '虚拟机列表', 'Virtual machines'),
    entityKind: 'virtualization.vm-list',
    entityName: localeText(localeCode, '虚拟机列表', 'Virtual machines'),
    virtualizationConnectionId: selectedConnectionId,
    visibleFilters: {
      ...filters,
      createProvider,
      createSourceMode,
      kubevirtNetworkType,
    },
    pinnedData: {
      total: vmPage.total,
      pageItems: vmPage.items.length,
      clusterCount: clusters.length,
      imageCount: images.length,
      flavorCount: flavors.length,
      selectedFlavor: selectedFlavor?.name,
    },
  })

  const powerBusy = powerMutation.isPending || writeOutcomeUnknown(powerMutation.error)

  const handleStart = (record: VirtualMachine) => {
    powerMutation.mutate({ id: record.id, action: 'start' })
  }
  const handleRestart = (record: VirtualMachine) => {
    modal.confirm({
      title: localeText(localeCode, '确认重启虚拟机？', 'Restart this VM?'),
      content: record.name,
      onOk: () => powerMutation.mutateAsync({ id: record.id, action: 'restart' }),
    })
  }
  const handleStop = (record: VirtualMachine) => {
    modal.confirm({
      title: localeText(localeCode, '确认停止虚拟机？', 'Stop this VM?'),
      content: record.name,
      okButtonProps: { danger: true },
      onOk: () => powerMutation.mutateAsync({ id: record.id, action: 'stop' }),
    })
  }
  const handleOpenResize = (record: VirtualMachine) => {
    if (resizeMutation.isPending) return
    if (!writeOutcomeUnknown(resizeMutation.error)) resizeMutation.reset()
    setResizeTarget(record)
  }

  const columns: ColumnsType<VirtualMachine> = [
    {
      key: 'name',
      title: localeText(localeCode, '名称', 'Name'),
      dataIndex: 'name',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'name'),
      fixed: 'left',
      width: 200,
      render: (_value, record) => vmIdentity(record),
    },
    {
      key: 'powerState',
      title: localeText(localeCode, '电源', 'Power'),
      dataIndex: 'powerState',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'powerState'),
      render: (_value, record) => statusTag(virtualMachineDisplayStatus(record)),
      width: 112,
    },
    {
      key: 'resources',
      title: localeText(localeCode, '规格', 'Resources'),
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'resources'),
      render: (_value, record) => (
        <div className="soha-vm-list-resources">
          <span>
            {record.cpu != null ? `${record.cpu} vCPU` : '-'}
            <span className="soha-vm-list-separator"> / </span>
            {memoryLabel(record.memoryMiB) || '-'}
          </span>
          <Text type="secondary">
            {record.diskGiB != null ? `${record.diskGiB} GiB` : '-'}
            {record.flavorName ? ` · ${record.flavorName}` : ''}
          </Text>
        </div>
      ),
      width: 168,
    },
    {
      key: 'ipAddresses',
      title: localeText(localeCode, '地址', 'Addresses'),
      dataIndex: 'ipAddresses',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'ipAddresses'),
      render: (value: string[]) => tableTooltipText(value?.join(' · ') || '-'),
      width: 152,
    },
    {
      key: 'nodeName',
      title: localeText(localeCode, '命名空间/节点', 'Namespace / Node'),
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'nodeName'),
      render: (_value, record) =>
        record.namespace || record.node ? (
          <div className="soha-vm-list-resource-tags">
            {record.namespace ? vmResourceTag(record.namespace) : null}
            {record.node ? vmResourceTag(record.node) : null}
          </div>
        ) : (
          <Text type="secondary">-</Text>
        ),
      width: 148,
    },
    {
      key: 'provider',
      title: localeText(localeCode, '提供方', 'Provider'),
      dataIndex: 'provider',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'provider'),
      render: (value) => providerTag(value),
      width: 108,
    },
    {
      key: 'connectionName',
      title: localeText(localeCode, '连接', 'Connection'),
      dataIndex: 'connectionName',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'connectionName'),
      render: (value, record) =>
        vmResourceTag(
          value ||
            clusters.find((item) => item.id === record.connectionId)?.name ||
            record.connectionId,
          record.connectionId || value,
        ),
      ellipsis: tableEllipsis,
      width: 160,
    },
    {
      key: 'bootImageName',
      title: localeText(localeCode, '镜像', 'Image'),
      dataIndex: 'bootImageName',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'bootImageName'),
      render: (value, record) => tableTooltipText(value || record.bootImageId || '-'),
      width: 160,
    },
    {
      ...tableColumnPresets.datetime,
      key: 'createdAt',
      title: localeText(localeCode, '创建时间', 'Created at'),
      dataIndex: 'createdAt',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'createdAt'),
      render: formatDateTime,
    },
    {
      ...tableColumnPresets.action,
      key: 'actions',
      title: localeText(localeCode, '操作', 'Actions'),
      render: (_value, record) => {
        const canPower = (action: string) => hasAllowedAction(record.allowedActions, action)
        const menuItems = [
          ...(canPower('start')
            ? [
                {
                  key: 'start',
                  icon: <AnimatedIcon name="play-circle" />,
                  label: localeText(localeCode, '启动虚拟机', 'Start virtual machine'),
                  disabled: powerBusy,
                  onClick: () => handleStart(record),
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
                  onClick: () => handleRestart(record),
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
                  onClick: () => handleStop(record),
                },
              ]
            : []),
          ...(canCreateVMs && record.provider === 'pve' && pveVMSourceRef(record)
            ? [
                {
                  key: 'clone',
                  icon: <AnimatedIcon name="copy" />,
                  label: localeText(localeCode, '克隆虚拟机', 'Clone virtual machine'),
                  onClick: () => openCloneModal(record),
                },
              ]
            : []),
          ...(canPower('resize')
            ? [
                {
                  key: 'resize',
                  icon: <AnimatedIcon name="settings" />,
                  label: localeText(localeCode, '调整虚拟机规格', 'Resize virtual machine'),
                  onClick: () => handleOpenResize(record),
                },
              ]
            : []),
          { type: 'divider' as const },
          ...(canPower('delete')
            ? [
                {
                  key: 'delete',
                  icon: <AnimatedIcon name="trash-2" />,
                  label: localeText(localeCode, '删除虚拟机', 'Delete virtual machine'),
                  danger: true,
                  onClick: () => setDeleteTarget(record),
                },
              ]
            : []),
        ]
        return <TableRowActionMenu targetLabel={record.name} items={menuItems} />
      },
    },
  ]

  const guestCredentialFields = (
    <>
      <Form.Item name="managedGuestAccess" label="引用受管 SSH 公钥" valuePropName="checked">
        <Switch />
      </Form.Item>
      {managedGuestAccess ? (
        <>
          <ContextFeedback
            showIcon
            type="info"
            title="首次启动公钥初始化"
            description="需要已确认支持 cloud-init 的目录镜像。只注入公钥；不会向旧 VM 写入密钥。未知支持状态时服务端拒绝创建。"
          />
          <Form.Item
            name="guestUsername"
            label="登录账号"
            rules={[
              {
                required: true,
                pattern: /^(?!root$)[a-z_][a-z0-9_-]{0,31}$/,
              },
            ]}
          >
            <Input placeholder="soha" />
          </Form.Item>
          <Form.Item
            name="guestPublicKeyRefs"
            label="SSH 公钥版本引用"
            rules={[{ required: true, type: 'array', min: 1, max: 16 }]}
          >
            <Select
              mode="tags"
              tokenSeparators={['\n']}
              placeholder="选择凭证或粘贴 soha://secrets/…/versions/1"
              options={(guestSecretsQuery.data ?? [])
                .filter(
                  (secret) =>
                    secret.status === 'active' &&
                    ['ssh_keypair', 'ssh_public_key'].includes(secret.kind ?? '') &&
                    secret.bindings.some(
                      (binding) =>
                        binding.targetType === 'vm_create' &&
                        binding.targetRef === selectedConnectionId &&
                        binding.purpose === 'vm_cloud_init',
                    ),
                )
                .map((secret) => ({
                  value: buildSecretReference(secret.id, secret.currentVersion),
                  label: `${secret.name} · v${secret.currentVersion}`,
                }))}
            />
          </Form.Item>
        </>
      ) : null}
    </>
  )

  const toggleViewMode = () => {
    const next: VmViewMode = viewMode === 'card' ? 'table' : 'card'
    setViewMode(next)
    saveViewMode(next)
  }

  const createInitialValues = useMemo(
    () =>
      cloneSource
        ? {
            name: `${cloneSource.name}-clone`,
            provider: 'pve',
            connectionId: cloneSource.connectionId,
            sourceMode: 'vm_clone',
            templateId: pveVMSourceRef(cloneSource),
            node: cloneSource.node,
            pveBridge: cloneSource.network,
            enableCloudInit: false,
            registerRuntimeHost: false,
            startAfterCreate: true,
          }
        : {
            provider: defaultProvider,
            sourceMode: defaultProvider === 'pve' ? 'template_clone' : 'datasource_clone',
            kubevirtNetworkType: 'pod',
            kubevirtInterfaceBinding: 'bridge',
            enableCloudInit: false,
            registerRuntimeHost: false,
            runtimeAvailablePortStart: 20000,
            runtimeAvailablePortEnd: 39999,
            startAfterCreate: true,
          },
    [cloneSource, defaultProvider],
  )

  return (
    <div className="soha-page soha-virtualization-page soha-vm-resource-list">
      <ReadFeedback query={vmsQuery} label={localeText(localeCode, '虚拟机', 'Virtual machines')} />
      <ComputeMutationFeedback
        operations={[
          {
            label: localeText(localeCode, '电源操作', 'Power operation'),
            mutation: powerMutation,
            target: powerMutation.variables?.id,
            receipt: {
              message: localeText(localeCode, '电源操作任务已提交', 'Power task submitted'),
              taskId: powerMutation.data?.id,
              domain: 'virtualization',
            },
          },
          {
            label: localeText(localeCode, '创建虚拟机', 'Create VM'),
            mutation: createMutation,
            target: createMutation.variables?.payload.name,
            receipt: {
              message: localeText(localeCode, '虚拟机创建任务已提交', 'VM create task submitted'),
              taskId: createMutation.data?.id,
              domain: 'virtualization',
            },
          },
          {
            label: localeText(localeCode, '创建运行时主机', 'Create runtime host'),
            mutation: runtimeCreateMutation,
            target: runtimeCreateMutation.variables?.payload.name,
            receipt: {
              message: localeText(
                localeCode,
                '运行时主机构建任务已提交',
                'Runtime host build task submitted',
              ),
              taskId: runtimeCreateMutation.data?.id,
              domain: 'container_runtime',
            },
          },
          {
            label: localeText(localeCode, '调整规格', 'Resize VM'),
            mutation: resizeMutation,
            target: resizeMutation.variables?.id,
            receipt: {
              message: localeText(localeCode, '调整规格任务已提交', 'Resize task submitted'),
              taskId: resizeMutation.data?.id,
              domain: 'virtualization',
            },
          },
          {
            label: localeText(localeCode, '取消创建任务', 'Cancel create task'),
            mutation: cancelCreateMutation,
            target: cancelCreateMutation.variables,
            receipt: {
              message: localeText(localeCode, '取消请求已提交', 'Cancellation requested'),
            },
          },
        ]}
      />
      <TaskProgressBanner
        task={streamedTask}
        status={streamStatus}
        title={localeText(localeCode, '正在创建虚拟机', 'Creating virtual machine')}
        onCancel={streamedTask?.id ? () => cancelCreateMutation.mutate(streamedTask.id) : undefined}
        cancelling={cancelCreateMutation.isPending}
      />
      <TaskProgressBanner
        task={streamedResizeTask}
        status={resizeStreamStatus}
        title={localeText(localeCode, '正在调整虚拟机规格', 'Resizing virtual machine')}
      />

      {viewMode === 'card' ? (
        <>
          <ComputeListToolbar
            search={{
              value: filters.search ?? '',
              onChange: (value) =>
                setFilters((current) => ({ ...current, search: value || undefined, page: 1 })),
              placeholder: localeText(
                localeCode,
                '搜索虚拟机、IP、节点或标签',
                'Search VM, IP, node, or tags',
              ),
            }}
            summary={localeText(localeCode, `共 ${vmPage.total} 台`, `${vmPage.total} total`)}
            actions={
              <>
                <Tooltip
                  title={
                    groupMode === 'host'
                      ? localeText(localeCode, '切换为平铺视图', 'Switch to flat view')
                      : localeText(localeCode, '按宿主机分组', 'Group by host')
                  }
                >
                  <Button
                    aria-label={localeText(localeCode, '按宿主机分组', 'Group by host')}
                    aria-pressed={groupMode === 'host'}
                    className={
                      groupMode === 'host' ? 'soha-compute-toolbar-toggle is-active' : undefined
                    }
                    icon={<AnimatedIcon name="layers" />}
                    onClick={() => setGroupMode((mode) => (mode === 'host' ? 'flat' : 'host'))}
                  />
                </Tooltip>
                <Tooltip
                  title={localeText(
                    localeCode,
                    '切换为紧凑表格视图',
                    'Switch to compact table view',
                  )}
                >
                  <Button
                    aria-label={localeText(localeCode, '切换为表格视图', 'Switch to table view')}
                    icon={<AnimatedIcon name="list" />}
                    onClick={toggleViewMode}
                  />
                </Tooltip>
                <Button
                  aria-label={localeText(localeCode, '刷新', 'Refresh')}
                  icon={<AnimatedIcon name="refresh-cw" />}
                  loading={vmsQuery.isFetching}
                  onClick={() => void vmsQuery.refetch()}
                />
                {canCreateVMs ? (
                  <Button
                    type="primary"
                    aria-label={localeText(localeCode, '创建虚拟机', 'Create virtual machine')}
                    icon={<AnimatedIcon name="plus" />}
                    onClick={() => {
                      if (createPlanMutation.isPending || runtimePlanMutation.isPending) return
                      createPlanMutation.reset()
                      runtimePlanMutation.reset()
                      setCreatePlan(null)
                      setPendingCreate(null)
                      setCurrentStep(0)
                      setCloneSource(null)
                      setCreateFormVersion((version) => version + 1)
                      setDrawerOpen(true)
                    }}
                  >
                    {localeText(localeCode, '创建虚拟机', 'Create virtual machine')}
                  </Button>
                ) : null}
              </>
            }
          />
          <VmCardWall
            page={vmPage}
            clusters={clusters}
            operations={vmOperations}
            loading={vmsQuery.isLoading}
            errorMessage={
              vmsQuery.isError
                ? localeText(localeCode, '数据读取失败，请先重试', 'Read failed; retry first')
                : undefined
            }
            groupMode={groupMode}
            isResourceSelected={isResourceSelected}
            canAccessConsole={canAccessConsole}
            canCreateVMs={canCreateVMs}
            canRetryOperations={canRetryOperations}
            powerBusy={powerBusy}
            pveVMSourceRef={pveVMSourceRef}
            onPageChange={(pageNumber) =>
              setFilters((current) => ({ ...current, page: pageNumber }))
            }
            onPageSizeChange={(pageSize) =>
              setFilters((current) => ({ ...current, page: 1, pageSize }))
            }
            onStart={handleStart}
            onRestart={handleRestart}
            onStop={handleStop}
            onClone={openCloneModal}
            onResize={handleOpenResize}
            onDelete={setDeleteTarget}
            onRetryOperation={(op) => retryOperationMutation.mutate(op.id)}
          />
        </>
      ) : (
        <VirtualizationAdminTable
          rowKey="id"
          toolbar={
            <ComputeListToolbar
              inline
              search={{
                value: filters.search ?? '',
                onChange: (value) =>
                  setFilters((current) => ({ ...current, search: value || undefined, page: 1 })),
                placeholder: localeText(
                  localeCode,
                  '搜索虚拟机、IP、节点或标签',
                  'Search VM, IP, node, or tags',
                ),
              }}
            />
          }
          toolbarExtra={
            <>
              <span className="soha-compute-toolbar__summary">
                {localeText(localeCode, `共 ${vmPage.total} 台`, `${vmPage.total} total`)}
              </span>
              <Tooltip
                title={localeText(localeCode, '切换为机器卡片视图', 'Switch to machine card view')}
              >
                <Button
                  aria-label={localeText(localeCode, '切换为卡片视图', 'Switch to card view')}
                  icon={<AnimatedIcon name="layout-grid" />}
                  onClick={toggleViewMode}
                />
              </Tooltip>
            </>
          }
          showRefresh
          refreshing={vmsQuery.isFetching}
          onRefresh={() => void vmsQuery.refetch()}
          primaryActions={
            canCreateVMs ? (
              <Button
                type="primary"
                aria-label={localeText(localeCode, '创建虚拟机', 'Create virtual machine')}
                icon={<AnimatedIcon name="plus" />}
                onClick={() => {
                  if (createPlanMutation.isPending || runtimePlanMutation.isPending) return
                  createPlanMutation.reset()
                  runtimePlanMutation.reset()
                  setCreatePlan(null)
                  setPendingCreate(null)
                  setCurrentStep(0)
                  setCloneSource(null)
                  setCreateFormVersion((version) => version + 1)
                  setDrawerOpen(true)
                }}
              >
                {localeText(localeCode, '创建虚拟机', 'Create virtual machine')}
              </Button>
            ) : null
          }
          loading={vmsQuery.isLoading}
          dataSource={vmPage.items}
          columns={columns}
          onChange={(_pagination, _filters, sorter) => {
            const next = extractTableSort(sorter)
            setFilters((current) =>
              current.sortBy === next.sortBy && current.sortOrder === next.sortOrder
                ? current
                : { ...current, sortBy: next.sortBy, sortOrder: next.sortOrder, page: 1 },
            )
          }}
          rowClassName={(record: VirtualMachine) =>
            isResourceSelected(record.id) ? 'soha-table-row-inspected' : ''
          }
          scroll={{ x: 1410 }}
          pagination={pageTablePagination(vmPage, setFilters)}
          paginationSummary={(total, range) =>
            localeText(
              localeCode,
              virtualizationPageSummary(total, range),
              total > 0 ? `${range[0]}-${range[1]} of ${total}` : '0 of 0',
            )
          }
        />
      )}

      <VmCreateInspector
        open={drawerOpen}
        currentStep={currentStep}
        onCurrentStepChange={setCurrentStep}
        form={form}
        initialValues={createInitialValues}
        cloneSource={cloneSource}
        createProvider={createProvider}
        createSourceMode={createSourceMode}
        enableCloudInit={enableCloudInit}
        managedGuestAccess={managedGuestAccess}
        registerRuntimeHost={registerRuntimeHost}
        kubevirtNetworkType={kubevirtNetworkType}
        canCreateRuntimeHosts={canCreateRuntimeHosts}
        selectedCluster={selectedCluster}
        selectedFlavor={selectedFlavor}
        providerOptions={providerOptions}
        clusters={clusters}
        compatibleFlavors={compatibleFlavors}
        images={images}
        pveCloneSources={pveCloneSources}
        pveCloneSourcesLoading={pveCloneSourcesQuery.isLoading}
        pveNodeOptions={pveNodeOptions}
        pveStorageOptions={pveStorageOptions}
        pveSnippetStorageOptions={pveSnippetStorageOptions}
        pveBridgeOptions={pveBridgeOptions}
        pveVMSourceRef={pveVMSourceRef}
        guestCredentialFields={guestCredentialFields}
        clustersQuery={clustersQuery}
        imagesQuery={imagesQuery}
        flavorsQuery={flavorsQuery}
        createPlanMutation={createPlanMutation}
        runtimePlanMutation={runtimePlanMutation}
        createPlan={createPlan}
        planKind={pendingCreate?.kind ?? null}
        submitting={createMutation.isPending || runtimeCreateMutation.isPending}
        onGeneratePlan={(values) => {
          const vmPayload = buildCreateVmPayload(values)
          if (values.registerRuntimeHost) {
            runtimePlanMutation.mutate(buildRuntimeHostProvisionPayload(values, vmPayload))
            return
          }
          createPlanMutation.mutate(vmPayload)
        }}
        onConfirmCreate={() => {
          if (!pendingCreate) return
          if (pendingCreate.kind === 'runtime') {
            runtimeCreateMutation.mutate(pendingCreate)
            return
          }
          createMutation.mutate({
            payload: pendingCreate.payload,
            idempotencyKey: pendingCreate.idempotencyKey,
          })
        }}
        onInvalidatePlan={() => {
          setCreatePlan(null)
          setPendingCreate(null)
        }}
        onClose={() => {
          setDrawerOpen(false)
          setCloneSource(null)
          setCreatePlan(null)
          setPendingCreate(null)
          setCurrentStep(0)
        }}
      />

      <VmResizeInspector
        form={resizeForm}
        resizeTarget={resizeTarget}
        resizeDevicesQuery={resizeDevicesQuery}
        discoveredDisks={discoveredDisks}
        discoveredStorageOptions={discoveredStorageOptions}
        discoveredNetworkOptions={discoveredNetworkOptions}
        defaultRootDisk={defaultRootDisk}
        pending={resizeMutation.isPending}
        error={resizeMutation.error}
        errorTarget={resizeMutation.error ? resizeMutation.variables?.id : resizeTarget?.name}
        onSubmit={(payload) => {
          if (!resizeTarget) return
          resizeMutation.mutate({ id: resizeTarget.id, payload })
        }}
        onClose={() => setResizeTarget(null)}
      />

      <Modal
        title={localeText(
          localeCode,
          `删除虚拟机：${deleteTarget?.name ?? ''}`,
          `Delete virtual machine: ${deleteTarget?.name ?? ''}`,
        )}
        open={Boolean(deleteTarget)}
        okText={localeText(localeCode, '确认删除', 'Delete')}
        cancelText={localeText(localeCode, '取消', 'Cancel')}
        okButtonProps={{ danger: true, loading: powerMutation.isPending }}
        onCancel={() => setDeleteTarget(null)}
        style={viewportModalStyle}
        styles={operationModalStyles}
        onOk={() => {
          if (!deleteTarget) return
          powerMutation.mutate(
            { id: deleteTarget.id, action: 'delete' },
            {
              onSuccess: () => setDeleteTarget(null),
              onError: (error) => void message.error(error.message),
            },
          )
        }}
        destroyOnHidden
      >
        <ContextFeedback
          showIcon
          type="warning"
          title={localeText(
            localeCode,
            '从 Provider 删除虚拟机',
            'Delete the virtual machine from the provider',
          )}
          description={localeText(
            localeCode,
            `将删除 ${deleteTarget?.name ?? ''} 及其 Provider 资源。此操作不会删除虚拟化连接。`,
            `This deletes ${deleteTarget?.name ?? ''} and its provider resources. The virtualization connection is not deleted.`,
          )}
        />
      </Modal>
    </div>
  )
}
