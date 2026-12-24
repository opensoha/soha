import { useEffect, useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { App, Button, Descriptions, Form, Input, Select, Space, Tabs, Typography } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { ManagementState } from '@/components/management-list'
import { SplitInspector } from '@/components/split-card-drawer'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { TableCellText } from '@/components/table-cell-content'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { matchesCompiledSearch, useResourceSearch } from '@/utils/resource-search'
import { tableColumnPresets } from '@/utils/table-columns'
import { formatDateTime } from '@/utils/time'
import { AssetAdminTable } from './asset-admin-table'
import {
  compareDate,
  compareMoney,
  compareText,
  formatMatchSummary,
} from './asset-sort'
import {
  HEALTH_LABELS,
  IDENTIFIER_KIND_LABELS,
  IDENTIFIER_STATUS_LABELS,
  LIFECYCLE_LABELS,
  LINK_SOURCE_LABELS,
  LINK_STATUS_LABELS,
  OWNERSHIP_LABELS,
  OWNERSHIP_TONES,
  TRACKING_MODE_LABELS,
  USAGE_LABELS,
  labelOf,
  mapAssetStatusTone,
} from './labels'
import { useAssetMutations } from './mutations'
import { assetQueries } from './queries'
import { formatMoneyCents, type AssetItem } from './types'
import './asset.css'

const { Text } = Typography

export type AssetLedgerMode = 'fixed' | 'it' | 'leased'

const LEDGER_META: Record<
  AssetLedgerMode,
  { testId: string; searchLabel: string; placeholder: string; defaultOwnership: string }
> = {
  fixed: {
    testId: 'asset-fixed-page',
    searchLabel: '搜索固定资产',
    placeholder: '搜索编号、名称、品牌型号、状态或使用人（支持正则）',
    defaultOwnership: 'owned',
  },
  it: {
    testId: 'asset-it-page',
    searchLabel: '搜索 IT 终端',
    placeholder: '搜索编号、名称、品牌型号、状态或使用人（支持正则）',
    defaultOwnership: 'owned',
  },
  leased: {
    testId: 'asset-leased-page',
    searchLabel: '搜索租赁资产',
    placeholder: '搜索编号、名称、品牌型号、状态或使用人（支持正则）',
    defaultOwnership: 'leased',
  },
}

function AssetDetailPane({
  asset,
  canManage,
  onIsolate,
  onArchive,
}: {
  asset: AssetItem
  canManage: boolean
  onIsolate: (asset: AssetItem) => void
  onArchive: (asset: AssetItem) => void
}) {
  const { message } = App.useApp()
  const mutations = useAssetMutations()
  const eventsQuery = useQuery(assetQueries.itemEvents(asset.id))
  const identifiersQuery = useQuery(assetQueries.itemIdentifiers(asset.id))
  const linksQuery = useQuery(assetQueries.itemRuntimeLinks(asset.id))
  const impactQuery = useQuery(assetQueries.itemImpact(asset.id))
  const [newIdentKind, setNewIdentKind] = useState('qrcode')
  const [newIdentVal, setNewIdentVal] = useState('')

  return (
    <div className="soha-asset-inspector-stack">
      {canManage ? (
        <div className="soha-asset-inspector-actions">
          <Button danger icon={<AnimatedIcon name="shield-alert" />} onClick={() => onIsolate(asset)}>
            隔离终端
          </Button>
          <Button danger icon={<AnimatedIcon name="trash-2" />} onClick={() => onArchive(asset)}>
            归档/报废
          </Button>
        </div>
      ) : null}
      <Tabs
        items={[
        {
          key: 'base',
          label: '基本信息',
          children: (
            <Descriptions size="small" column={1} bordered>
              <Descriptions.Item label="资产编号">
                <Text code>{asset.assetCode}</Text>
              </Descriptions.Item>
              <Descriptions.Item label="名称">{asset.name}</Descriptions.Item>
              <Descriptions.Item label="品牌/型号">
                {[asset.brand, asset.model].filter(Boolean).join(' ') || '—'}
              </Descriptions.Item>
              <Descriptions.Item label="追踪模式">
                <MetadataTag label={labelOf(TRACKING_MODE_LABELS, asset.trackingMode)} />
              </Descriptions.Item>
              <Descriptions.Item label="所有权">
                <MetadataTag
                  label={labelOf(OWNERSHIP_LABELS, asset.ownershipType)}
                  tone={OWNERSHIP_TONES[asset.ownershipType] ?? 'default'}
                />
              </Descriptions.Item>
              <Descriptions.Item label="使用状态">
                <StatusTag
                  value={mapAssetStatusTone(asset.usageStatus)}
                  label={labelOf(USAGE_LABELS, asset.usageStatus)}
                />
              </Descriptions.Item>
              <Descriptions.Item label="健康状态">
                <StatusTag
                  value={mapAssetStatusTone(asset.healthStatus)}
                  label={labelOf(HEALTH_LABELS, asset.healthStatus)}
                />
              </Descriptions.Item>
              <Descriptions.Item label="生命周期">
                <StatusTag
                  value={mapAssetStatusTone(asset.lifecycleStatus)}
                  label={labelOf(LIFECYCLE_LABELS, asset.lifecycleStatus)}
                />
              </Descriptions.Item>
              <Descriptions.Item label="使用人">{asset.holderUserId || '—'}</Descriptions.Item>
              <Descriptions.Item label="位置">{asset.locationPath || '—'}</Descriptions.Item>
              <Descriptions.Item label="原值">
                {formatMoneyCents(asset.purchasePriceCents, asset.financialRedacted, asset.currency)}
              </Descriptions.Item>
              <Descriptions.Item label="估算净值">
                {formatMoneyCents(asset.estimatedNetValueCents, asset.financialRedacted, asset.currency)}
              </Descriptions.Item>
              <Descriptions.Item label="月租金">
                {formatMoneyCents(asset.leaseMonthlyCents, asset.financialRedacted, asset.currency)}
              </Descriptions.Item>
              <Descriptions.Item label="维保截止">{asset.warrantyExpiresAt || '—'}</Descriptions.Item>
            </Descriptions>
          ),
        },
        {
          key: 'identifiers',
          label: '标签识别',
          children: (
            <div className="soha-asset-inspector-stack">
              <div className="soha-asset-list">
                {(identifiersQuery.data ?? []).length === 0 ? (
                  <ManagementState
                    bordered={false}
                    compact
                    kind="empty"
                    title="尚未绑定标签"
                    description="可绑定二维码、条形码、RFID EPC 或 NFC 标识。"
                  />
                ) : (
                  (identifiersQuery.data ?? []).map((id) => (
                    <div key={id.id} className="soha-asset-list-row">
                      <Space size={8}>
                        <MetadataTag label={labelOf(IDENTIFIER_KIND_LABELS, id.kind)} tone="cyan" />
                        <Text code>{id.value}</Text>
                      </Space>
                      <StatusTag
                        value={mapAssetStatusTone(id.status)}
                        label={labelOf(IDENTIFIER_STATUS_LABELS, id.status)}
                      />
                    </div>
                  ))
                )}
              </div>
              {canManage ? (
                <div className="soha-asset-inspector-section">
                  <Text strong>绑定新标识</Text>
                  <div className="soha-asset-inline-form">
                    <Select
                      value={newIdentKind}
                      onChange={setNewIdentKind}
                      style={{ width: 132 }}
                      options={Object.entries(IDENTIFIER_KIND_LABELS).map(([value, label]) => ({
                        value,
                        label,
                      }))}
                    />
                    <Input
                      className="soha-asset-inline-form__grow"
                      placeholder="输入标识编码"
                      value={newIdentVal}
                      onChange={(e) => setNewIdentVal(e.target.value)}
                    />
                    <Button
                      type="primary"
                      loading={mutations.bindIdentifier.isPending}
                      onClick={async () => {
                        if (!newIdentVal.trim()) return
                        try {
                          await mutations.bindIdentifier.mutateAsync({
                            assetId: asset.id,
                            body: { kind: newIdentKind, value: newIdentVal.trim() },
                          })
                          setNewIdentVal('')
                          void message.success('标签已绑定')
                        } catch (err) {
                          void message.error(err instanceof Error ? err.message : '标签绑定失败')
                        }
                      }}
                    >
                      绑定
                    </Button>
                  </div>
                </div>
              ) : null}
            </div>
          ),
        },
        {
          key: 'cmdb',
          label: '运维关联与影响',
          children: (
            <div className="soha-asset-inspector-stack">
              <div className="soha-asset-inspector-section">
                <Text strong>运行时关联</Text>
                {(linksQuery.data ?? []).length === 0 ? (
                  <Text type="secondary">暂无关联终端、主机或集群。</Text>
                ) : (
                  <div className="soha-asset-list">
                    {(linksQuery.data ?? []).map((l) => (
                      <div key={l.id} className="soha-asset-list-row">
                        <Text code>{`${l.targetDomain}:${l.targetId}`}</Text>
                        <Space size={6}>
                          <MetadataTag label={labelOf(LINK_SOURCE_LABELS, l.linkSource)} />
                          <StatusTag
                            value={mapAssetStatusTone(l.linkStatus)}
                            label={labelOf(LINK_STATUS_LABELS, l.linkStatus)}
                          />
                        </Space>
                      </div>
                    ))}
                  </div>
                )}
              </div>
              <div className="soha-asset-inspector-section">
                <Text strong>下线影响评估</Text>
                {(impactQuery.data ?? []).length === 0 ? (
                  <Text type="secondary">暂无下游依赖影响节点。</Text>
                ) : (
                  <div className="soha-asset-list">
                    {(impactQuery.data ?? []).map((n) => (
                      <div key={`${n.domain}-${n.id}`} className="soha-asset-list-row">
                        <Text>{n.label}</Text>
                        <MetadataTag label={n.relation} tone="blue" />
                      </div>
                    ))}
                  </div>
                )}
              </div>
            </div>
          ),
        },
        {
          key: 'events',
          label: '变更履历',
          children: (
            <div>
              {(eventsQuery.data ?? []).length === 0 ? (
                <ManagementState bordered={false} compact kind="empty" title="暂无变更记录" />
              ) : (
                (eventsQuery.data ?? []).map((ev) => (
                  <div key={ev.id} className="soha-asset-event-item">
                    <Text>{ev.summary}</Text>
                    <Text type="secondary">
                      {`${ev.eventType} · ${ev.source} · ${formatDateTime(ev.createdAt)}`}
                    </Text>
                  </div>
                ))
              )}
            </div>
          ),
        },
      ]}
      />
    </div>
  )
}

export function AssetLedgerView({ mode }: { mode: AssetLedgerMode }) {
  const meta = LEDGER_META[mode]
  const { message, modal } = App.useApp()
  const permissionSnapshot = usePermissionSnapshot().data?.data
  const canManageAssets = hasPermission(permissionSnapshot, 'asset.assets.manage')
  const search = useResourceSearch()
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(50)
  const [selectedAssetId, setSelectedAssetId] = useState<string | null>(null)
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<AssetItem | null>(null)
  const [form] = Form.useForm()

  useEffect(() => {
    setPage(1)
    setSelectedAssetId(null)
    setEditing(null)
    setFormOpen(false)
  }, [mode])

  useEffect(() => {
    setPage(1)
  }, [search.compiled.query, search.regexMode])

  const mutations = useAssetMutations()
  const categoriesQuery = useQuery(assetQueries.categories())
  const locationsQuery = useQuery(assetQueries.locations())
  const categories = categoriesQuery.data ?? []
  const locations = locationsQuery.data ?? []

  const assetFilter = useMemo(() => {
    const base: Record<string, unknown> = {
      page: search.regexMode ? 1 : page,
      pageSize: search.regexMode ? 200 : pageSize,
    }
    if (mode === 'leased') base.ownershipType = 'leased'
    if (mode === 'it') base.trackingMode = 'serialized'
    if (!search.regexMode && search.compiled.query) {
      base.search = search.compiled.query
    }
    return base
  }, [mode, page, pageSize, search.compiled.query, search.regexMode])

  const assetsQuery = useQuery(assetQueries.items(assetFilter))
  const rawItems = useMemo(() => assetsQuery.data?.items ?? [], [assetsQuery.data?.items])
  const serverTotal = assetsQuery.data?.total ?? rawItems.length
  const items = useMemo(
    () =>
      search.regexMode
        ? rawItems.filter((item) =>
            matchesCompiledSearch(
              [
                item.assetCode,
                item.name,
                item.brand,
                item.model,
                [item.brand, item.model].filter(Boolean).join(' '),
                item.specSummary,
                item.ownershipType,
                labelOf(OWNERSHIP_LABELS, item.ownershipType),
                item.usageStatus,
                labelOf(USAGE_LABELS, item.usageStatus),
                item.healthStatus,
                labelOf(HEALTH_LABELS, item.healthStatus),
                item.lifecycleStatus,
                labelOf(LIFECYCLE_LABELS, item.lifecycleStatus),
                item.holderUserId,
                item.locationPath,
                item.warrantyExpiresAt,
                item.financialRedacted
                  ? ''
                  : formatMoneyCents(item.purchasePriceCents, false, item.currency),
                item.financialRedacted
                  ? ''
                  : formatMoneyCents(item.leaseMonthlyCents, false, item.currency),
              ],
              search.compiled,
            ),
          )
        : rawItems,
    [rawItems, search.compiled, search.regexMode],
  )

  const selectedAsset = useMemo(
    () => (selectedAssetId ? items.find((it) => it.id === selectedAssetId) ?? null : null),
    [items, selectedAssetId],
  )

  const openCreate = () => {
    setEditing(null)
    form.resetFields()
    form.setFieldsValue({
      trackingMode: 'serialized',
      ownershipType: meta.defaultOwnership,
      usageStatus: 'in_stock',
      healthStatus: 'healthy',
      lifecycleStatus: 'active',
    })
    setFormOpen(true)
  }

  const openEdit = (item: AssetItem) => {
    setEditing(item)
    form.resetFields()
    form.setFieldsValue(item)
    setFormOpen(true)
  }

  const confirmArchive = (asset: AssetItem) => {
    modal.confirm({
      title: `确认归档/报废资产 ${asset.assetCode}？`,
      content: '该操作会将生命周期变更为已处置，请确认关联业务已迁移。',
      okButtonProps: { danger: true },
      onOk: async () => {
        try {
          await mutations.archiveAsset.mutateAsync(asset.id)
          void message.success('资产已归档')
          if (selectedAssetId === asset.id) setSelectedAssetId(null)
        } catch (err) {
          void message.error(err instanceof Error ? err.message : '资产归档失败')
        }
      },
    })
  }

  const confirmIsolate = (asset: AssetItem) => {
    modal.confirm({
      title: `确认隔离资产 ${asset.assetCode} 的关联终端？`,
      content: '此操作会立即将关联 Soha Connect 终端置为隔离状态。',
      okButtonProps: { danger: true },
      onOk: async () => {
        try {
          await mutations.isolateEndpoint.mutateAsync({
            assetId: asset.id,
            reason: 'asset_workbench_manual_isolate',
          })
          void message.success('已下发终端隔离指令')
        } catch (err) {
          void message.error(err instanceof Error ? err.message : '终端隔离失败')
        }
      },
    })
  }

  const handleSaveAsset = async () => {
    try {
      const values = await form.validateFields()
      if (editing) {
        const payload = {
          name: values.name,
          categoryId: values.categoryId,
          ownershipType: values.ownershipType,
          trackingMode: values.trackingMode,
          locationId: values.locationId,
          brand: values.brand,
          model: values.model,
          warrantyExpiresAt: values.warrantyExpiresAt,
          usageStatus: editing.usageStatus,
          healthStatus: editing.healthStatus,
          lifecycleStatus: editing.lifecycleStatus,
          holderUserId: editing.holderUserId,
          custodianUserId: editing.custodianUserId,
          departmentTeamId: editing.departmentTeamId,
          specSummary: editing.specSummary,
          currency: editing.currency,
          notes: editing.notes,
          attributes: editing.attributes,
          version: editing.version,
        }
        await mutations.updateAsset.mutateAsync({ id: editing.id, body: payload })
        void message.success('资产已更新')
      } else {
        await mutations.createAsset.mutateAsync(values)
        void message.success('资产已创建')
      }
      setFormOpen(false)
      setEditing(null)
    } catch (err) {
      if (err && typeof err === 'object' && 'errorFields' in err) return
      void message.error(err instanceof Error ? err.message : '保存资产失败')
    }
  }

  const commonLeadingColumns = [
    {
      title: '资产编号',
      dataIndex: 'assetCode',
      key: 'assetCode',
      width: 156,
      minWidth: 120,
      sorter: (a: AssetItem, b: AssetItem) => compareText(a.assetCode, b.assetCode),
      render: (value: string, record: AssetItem) => (
        <Button
          type="link"
          className="soha-asset-table-link"
          onClick={() => setSelectedAssetId(record.id)}
        >
          <TableCellText value={value} />
        </Button>
      ),
    },
    {
      title: '名称',
      dataIndex: 'name',
      key: 'name',
      width: 200,
      minWidth: 140,
      sorter: (a: AssetItem, b: AssetItem) => compareText(a.name, b.name),
      render: (value: string) => <TableCellText value={value} />,
    },
    {
      title: '品牌 / 型号',
      key: 'brandModel',
      width: 160,
      minWidth: 120,
      sorter: (a: AssetItem, b: AssetItem) =>
        compareText(
          [a.brand, a.model].filter(Boolean).join(' '),
          [b.brand, b.model].filter(Boolean).join(' '),
        ),
      render: (_: unknown, record: AssetItem) => (
        <TableCellText value={[record.brand, record.model].filter(Boolean).join(' ') || '—'} />
      ),
    },
  ]

  const modeColumns =
    mode === 'it'
      ? [
          {
            title: '使用状态',
            dataIndex: 'usageStatus',
            key: 'usageStatus',
            width: 104,
            minWidth: 88,
            sorter: (a: AssetItem, b: AssetItem) =>
              compareText(labelOf(USAGE_LABELS, a.usageStatus), labelOf(USAGE_LABELS, b.usageStatus)),
            render: (value: string) => (
              <StatusTag value={mapAssetStatusTone(value)} label={labelOf(USAGE_LABELS, value)} />
            ),
          },
          {
            title: '健康状态',
            dataIndex: 'healthStatus',
            key: 'healthStatus',
            width: 104,
            minWidth: 88,
            sorter: (a: AssetItem, b: AssetItem) =>
              compareText(
                labelOf(HEALTH_LABELS, a.healthStatus),
                labelOf(HEALTH_LABELS, b.healthStatus),
              ),
            render: (value: string) => (
              <StatusTag value={mapAssetStatusTone(value)} label={labelOf(HEALTH_LABELS, value)} />
            ),
          },
          {
            title: '使用人',
            dataIndex: 'holderUserId',
            key: 'holderUserId',
            width: 130,
            minWidth: 100,
            sorter: (a: AssetItem, b: AssetItem) => compareText(a.holderUserId, b.holderUserId),
            render: (value?: string) => <TableCellText value={value || '—'} />,
          },
          {
            title: '位置',
            dataIndex: 'locationPath',
            key: 'locationPath',
            width: 180,
            minWidth: 120,
            sorter: (a: AssetItem, b: AssetItem) => compareText(a.locationPath, b.locationPath),
            render: (value?: string) => <TableCellText value={value || '—'} />,
          },
          {
            title: '维保截止',
            dataIndex: 'warrantyExpiresAt',
            key: 'warrantyExpiresAt',
            width: 124,
            minWidth: 108,
            sorter: (a: AssetItem, b: AssetItem) =>
              compareDate(a.warrantyExpiresAt, b.warrantyExpiresAt),
            render: (value?: string) => <TableCellText value={value || '—'} />,
          },
        ]
      : mode === 'leased'
        ? [
            {
              title: '使用状态',
              dataIndex: 'usageStatus',
              key: 'usageStatus',
              width: 104,
              minWidth: 88,
              sorter: (a: AssetItem, b: AssetItem) =>
                compareText(
                  labelOf(USAGE_LABELS, a.usageStatus),
                  labelOf(USAGE_LABELS, b.usageStatus),
                ),
              render: (value: string) => (
                <StatusTag value={mapAssetStatusTone(value)} label={labelOf(USAGE_LABELS, value)} />
              ),
            },
            {
              title: '使用人',
              dataIndex: 'holderUserId',
              key: 'holderUserId',
              width: 130,
              minWidth: 100,
              sorter: (a: AssetItem, b: AssetItem) => compareText(a.holderUserId, b.holderUserId),
              render: (value?: string) => <TableCellText value={value || '—'} />,
            },
            {
              title: '位置',
              dataIndex: 'locationPath',
              key: 'locationPath',
              width: 180,
              minWidth: 120,
              sorter: (a: AssetItem, b: AssetItem) => compareText(a.locationPath, b.locationPath),
              render: (value?: string) => <TableCellText value={value || '—'} />,
            },
            {
              title: '月租金',
              dataIndex: 'leaseMonthlyCents',
              key: 'leaseMonthlyCents',
              width: 124,
              minWidth: 104,
              sorter: (a: AssetItem, b: AssetItem) =>
                compareMoney(
                  a.leaseMonthlyCents,
                  a.financialRedacted,
                  b.leaseMonthlyCents,
                  b.financialRedacted,
                ),
              render: (_: unknown, record: AssetItem) => (
                <TableCellText
                  value={formatMoneyCents(
                    record.leaseMonthlyCents,
                    record.financialRedacted,
                    record.currency,
                  )}
                />
              ),
            },
            {
              title: '维保截止',
              dataIndex: 'warrantyExpiresAt',
              key: 'warrantyExpiresAt',
              width: 124,
              minWidth: 108,
              sorter: (a: AssetItem, b: AssetItem) =>
                compareDate(a.warrantyExpiresAt, b.warrantyExpiresAt),
              render: (value?: string) => <TableCellText value={value || '—'} />,
            },
          ]
        : [
            {
              title: '所有权',
              dataIndex: 'ownershipType',
              key: 'ownershipType',
              width: 100,
              minWidth: 84,
              sorter: (a: AssetItem, b: AssetItem) =>
                compareText(
                  labelOf(OWNERSHIP_LABELS, a.ownershipType),
                  labelOf(OWNERSHIP_LABELS, b.ownershipType),
                ),
              render: (value: string) => (
                <MetadataTag
                  label={labelOf(OWNERSHIP_LABELS, value)}
                  tone={OWNERSHIP_TONES[value] ?? 'default'}
                />
              ),
            },
            {
              title: '使用状态',
              dataIndex: 'usageStatus',
              key: 'usageStatus',
              width: 104,
              minWidth: 88,
              sorter: (a: AssetItem, b: AssetItem) =>
                compareText(
                  labelOf(USAGE_LABELS, a.usageStatus),
                  labelOf(USAGE_LABELS, b.usageStatus),
                ),
              render: (value: string) => (
                <StatusTag value={mapAssetStatusTone(value)} label={labelOf(USAGE_LABELS, value)} />
              ),
            },
            {
              title: '使用人',
              dataIndex: 'holderUserId',
              key: 'holderUserId',
              width: 130,
              minWidth: 100,
              sorter: (a: AssetItem, b: AssetItem) => compareText(a.holderUserId, b.holderUserId),
              render: (value?: string) => <TableCellText value={value || '—'} />,
            },
            {
              title: '位置',
              dataIndex: 'locationPath',
              key: 'locationPath',
              width: 180,
              minWidth: 120,
              sorter: (a: AssetItem, b: AssetItem) => compareText(a.locationPath, b.locationPath),
              render: (value?: string) => <TableCellText value={value || '—'} />,
            },
            {
              title: '原值',
              dataIndex: 'purchasePriceCents',
              key: 'purchasePriceCents',
              width: 124,
              minWidth: 104,
              sorter: (a: AssetItem, b: AssetItem) =>
                compareMoney(
                  a.purchasePriceCents,
                  a.financialRedacted,
                  b.purchasePriceCents,
                  b.financialRedacted,
                ),
              render: (_: unknown, record: AssetItem) => (
                <TableCellText
                  value={formatMoneyCents(
                    record.purchasePriceCents,
                    record.financialRedacted,
                    record.currency,
                  )}
                />
              ),
            },
          ]

  const assetColumns = [
    ...commonLeadingColumns,
    ...modeColumns,
    {
      ...tableColumnPresets.action,
      render: (_: unknown, record: AssetItem) => (
        <TableRowActionMenu
          targetLabel={record.assetCode}
          items={[
            {
              key: 'view',
              icon: <AnimatedIcon name="eye" />,
              label: '查看详情',
              onClick: () => setSelectedAssetId(record.id),
            },
            ...(canManageAssets
              ? [
                  {
                    key: 'edit',
                    icon: <AnimatedIcon name="pencil" />,
                    label: '编辑资产',
                    onClick: () => openEdit(record),
                  },
                  { type: 'divider' as const },
                  {
                    key: 'isolate',
                    icon: <AnimatedIcon name="shield-alert" />,
                    label: '隔离关联终端',
                    danger: true,
                    onClick: () => confirmIsolate(record),
                  },
                  {
                    key: 'archive',
                    icon: <AnimatedIcon name="trash-2" />,
                    label: '归档/报废',
                    danger: true,
                    onClick: () => confirmArchive(record),
                  },
                ]
              : []),
          ]}
        />
      ),
    },
  ]

  return (
    <div className="soha-page soha-asset-page" data-testid={meta.testId}>
      <AssetAdminTable
        tableId={`ledger-${mode}`}
        rowKey="id"
        columns={assetColumns}
        dataSource={items}
        loading={assetsQuery.isLoading}
        error={assetsQuery.error}
        hasReadData={assetsQuery.data !== undefined}
        onRetry={() => void assetsQuery.refetch()}
        localSorting
        toolbar={
          <WorkbenchListToolbar
            inline
            search={{
              value: search.keyword,
              onChange: search.setKeyword,
              allowRegex: true,
              regexMode: search.regexMode,
              onRegexModeChange: search.setRegexMode,
              invalid: search.compiled.invalid,
              invalidMessage: search.compiled.error,
              placeholder: meta.placeholder,
              ariaLabel: meta.searchLabel,
            }}
          />
        }
        toolbarSummary={formatMatchSummary(items.length, search.regexMode ? rawItems.length : serverTotal)}
        pagination={
          search.regexMode
            ? undefined
            : {
                current: page,
                pageSize,
                total: serverTotal,
                showSizeChanger: true,
                onChange: (nextPage: number, nextSize: number) => {
                  setPage(nextPage)
                  setPageSize(nextSize)
                },
              }
        }
        onRefresh={() => void assetsQuery.refetch()}
        refreshing={assetsQuery.isFetching}
        primaryActions={
          canManageAssets ? (
            <Button type="primary" icon={<AnimatedIcon name="plus" />} onClick={openCreate}>
              新建资产
            </Button>
          ) : null
        }
        rowClassName={(record: AssetItem) =>
          selectedAssetId === record.id || (formOpen && editing?.id === record.id)
            ? 'soha-table-row-inspected'
            : ''
        }
      />

      <SplitInspector
        open={Boolean(selectedAsset) && !formOpen}
        width={520}
        title={selectedAsset ? `${selectedAsset.assetCode} · ${selectedAsset.name}` : '资产详情'}
        onClose={() => setSelectedAssetId(null)}
        dataTestId="asset-detail-inspector"
        extra={
          selectedAsset && canManageAssets ? (
            <Button
              size="small"
              icon={<AnimatedIcon name="pencil" />}
              onClick={() => openEdit(selectedAsset)}
            >
              编辑
            </Button>
          ) : null
        }
      >
        {selectedAsset ? (
          <AssetDetailPane
            asset={selectedAsset}
            canManage={canManageAssets}
            onIsolate={confirmIsolate}
            onArchive={confirmArchive}
          />
        ) : null}
      </SplitInspector>

      <SplitInspector
        open={formOpen}
        width={500}
        title={editing ? '编辑资产' : '新建资产'}
        onClose={() => setFormOpen(false)}
        footer={
          <Space>
            <Button onClick={() => setFormOpen(false)}>取消</Button>
            <Button
              type="primary"
              loading={mutations.createAsset.isPending || mutations.updateAsset.isPending}
              onClick={() => void handleSaveAsset()}
            >
              保存
            </Button>
          </Space>
        }
      >
        <Form form={form} layout="vertical">
          {!editing && (
            <Form.Item name="assetCode" label="资产编号" rules={[{ required: true }]}>
              <Input placeholder="SOHA-IT-000128" />
            </Form.Item>
          )}
          <Form.Item name="name" label="资产名称" rules={[{ required: true }]}>
            <Input />
          </Form.Item>
          <Form.Item name="categoryId" label="分类" rules={[{ required: true }]}>
            <Select options={categories.map((c) => ({ value: c.id, label: c.name }))} />
          </Form.Item>
          <Form.Item name="ownershipType" label="所有权" rules={[{ required: true }]}>
            <Select
              options={Object.entries(OWNERSHIP_LABELS).map(([value, label]) => ({ value, label }))}
            />
          </Form.Item>
          <Form.Item name="trackingMode" label="追踪模式" rules={[{ required: true }]}>
            <Select
              options={Object.entries(TRACKING_MODE_LABELS).map(([value, label]) => ({
                value,
                label,
              }))}
            />
          </Form.Item>
          <Form.Item name="locationId" label="位置">
            <Select
              allowClear
              options={locations.map((l) => ({ value: l.id, label: l.fullPath || l.name }))}
            />
          </Form.Item>
          <Form.Item name="brand" label="品牌">
            <Input />
          </Form.Item>
          <Form.Item name="model" label="型号">
            <Input />
          </Form.Item>
          {!editing && (
            <Form.Item name="serialNumber" label="序列号">
              <Input />
            </Form.Item>
          )}
          <Form.Item name="warrantyExpiresAt" label="维保截止日期">
            <Input placeholder="YYYY-MM-DD" />
          </Form.Item>
        </Form>
      </SplitInspector>
    </div>
  )
}
