import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  Button,
  Descriptions,
  Form,
  Input,
  InputNumber,
  message,
  Modal,
  Select,
  Space,
  Tabs,
  Typography,
} from 'antd'
import { useSearchParams } from 'react-router-dom'
import { AdminTable } from '@/components/admin-table'
import { AnimatedIcon } from '@/components/animated-icon'
import { ManagementState } from '@/components/management-list'
import { OverviewSectionBar } from '@/components/overview-visuals'
import { SplitInspector } from '@/components/split-card-drawer'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { TableCellText } from '@/components/table-cell-content'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { tableColumnPresets } from '@/utils/table-columns'
import { formatDateTime } from '@/utils/time'
import {
  ANOMALY_KIND_LABELS,
  DISCOVERY_MATCH_LABELS,
  HEALTH_LABELS,
  IDENTIFIER_KIND_LABELS,
  IDENTIFIER_STATUS_LABELS,
  LIFECYCLE_LABELS,
  OWNERSHIP_LABELS,
  OWNERSHIP_TONES,
  TRACKING_MODE_LABELS,
  USAGE_LABELS,
  labelOf,
  mapAssetStatusTone,
} from './labels'
import { useAssetMutations } from './mutations'
import { assetQueries } from './queries'
import {
  formatMoneyCents,
  type AssetItem,
  type ConsumableStock,
  type DiscoveryPoolItem,
} from './types'
import './asset.css'

const { Text } = Typography

type ItemTabKey = 'fixed' | 'it' | 'leased' | 'consumables' | 'discovery'

const ITEM_TAB_KEYS: ItemTabKey[] = ['fixed', 'it', 'leased', 'consumables', 'discovery']

function normalizeTab(value: string | null): ItemTabKey {
  if (value && ITEM_TAB_KEYS.includes(value as ItemTabKey)) return value as ItemTabKey
  return 'fixed'
}

function AssetDetailPane({ asset }: { asset: AssetItem }) {
  const mutations = useAssetMutations()
  const eventsQuery = useQuery(assetQueries.itemEvents(asset.id))
  const identifiersQuery = useQuery(assetQueries.itemIdentifiers(asset.id))
  const linksQuery = useQuery(assetQueries.itemRuntimeLinks(asset.id))
  const impactQuery = useQuery(assetQueries.itemImpact(asset.id))
  const [newIdentKind, setNewIdentKind] = useState('qrcode')
  const [newIdentVal, setNewIdentVal] = useState('')

  return (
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
                      await mutations.bindIdentifier.mutateAsync({
                        assetId: asset.id,
                        body: { kind: newIdentKind, value: newIdentVal.trim() },
                      })
                      setNewIdentVal('')
                      message.success('标签已绑定')
                    }}
                  >
                    绑定
                  </Button>
                </div>
              </div>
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
                          <MetadataTag label={l.linkSource} />
                          <StatusTag value={mapAssetStatusTone(l.linkStatus)} label={l.linkStatus} />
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
  )
}

export function AssetItemsPage() {
  const [searchParams, setSearchParams] = useSearchParams()
  const activeTab = normalizeTab(searchParams.get('tab'))
  const [search, setSearch] = useState('')
  const [selectedAsset, setSelectedAsset] = useState<AssetItem | null>(null)
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<AssetItem | null>(null)
  const [moveStock, setMoveStock] = useState<ConsumableStock | null>(null)
  const [adoptTarget, setAdoptTarget] = useState<DiscoveryPoolItem | null>(null)
  const [form] = Form.useForm()
  const [moveForm] = Form.useForm()
  const [adoptForm] = Form.useForm()

  const mutations = useAssetMutations()
  const categoriesQuery = useQuery(assetQueries.categories())
  const locationsQuery = useQuery(assetQueries.locations())
  const categories = categoriesQuery.data ?? []
  const locations = locationsQuery.data ?? []

  const setActiveTab = (nextTab: ItemTabKey) => {
    const next = new URLSearchParams(searchParams)
    if (nextTab === 'fixed') next.delete('tab')
    else next.set('tab', nextTab)
    setSearchParams(next, { replace: true })
  }

  const assetFilter = useMemo(() => {
    const base: Record<string, unknown> = { search: search.trim() || undefined, pageSize: 100 }
    if (activeTab === 'leased') base.ownershipType = 'leased'
    if (activeTab === 'it') base.trackingMode = 'serialized'
    return base
  }, [activeTab, search])

  const assetsQuery = useQuery({
    ...assetQueries.items(assetFilter),
    enabled: activeTab === 'fixed' || activeTab === 'it' || activeTab === 'leased',
  })
  const consumablesQuery = useQuery({
    ...assetQueries.consumables(),
    enabled: activeTab === 'consumables',
  })
  const discoveryQuery = useQuery({
    ...assetQueries.discoveryPool(),
    enabled: activeTab === 'discovery',
  })
  const anomaliesQuery = useQuery(assetQueries.anomalies())
  const anomalyCount = (anomaliesQuery.data ?? []).length

  const filteredConsumables = useMemo(() => {
    const list = consumablesQuery.data ?? []
    const kw = search.trim().toLowerCase()
    if (!kw) return list
    return list.filter((it) =>
      [it.assetName, it.warehouseName, it.unit].some((v) =>
        String(v ?? '').toLowerCase().includes(kw),
      ),
    )
  }, [consumablesQuery.data, search])

  const filteredDiscovery = useMemo(() => {
    const list = discoveryQuery.data ?? []
    const kw = search.trim().toLowerCase()
    if (!kw) return list
    return list.filter((it) =>
      [it.deviceName, it.platform, it.serialNumber, it.matchedAssetCode].some((v) =>
        String(v ?? '').toLowerCase().includes(kw),
      ),
    )
  }, [discoveryQuery.data, search])

  const openCreate = () => {
    setEditing(null)
    form.resetFields()
    form.setFieldsValue({
      trackingMode: 'serialized',
      ownershipType: activeTab === 'leased' ? 'leased' : 'owned',
      usageStatus: 'in_stock',
      healthStatus: 'healthy',
      lifecycleStatus: 'active',
    })
    setFormOpen(true)
  }

  const openEdit = (item: AssetItem) => {
    setEditing(item)
    form.setFieldsValue(item)
    setFormOpen(true)
  }

  const confirmArchive = (asset: AssetItem) => {
    Modal.confirm({
      title: `确认归档/报废资产 ${asset.assetCode}？`,
      content: '该操作会将生命周期变更为已处置，请确认关联业务已迁移。',
      okButtonProps: { danger: true },
      onOk: async () => {
        await mutations.archiveAsset.mutateAsync(asset.id)
        message.success('资产已归档')
        if (selectedAsset?.id === asset.id) setSelectedAsset(null)
      },
    })
  }

  const confirmIsolate = (asset: AssetItem) => {
    Modal.confirm({
      title: `确认隔离资产 ${asset.assetCode} 的关联终端？`,
      content: '此操作会立即将关联 Soha Connect 终端置为隔离状态。',
      okButtonProps: { danger: true },
      onOk: async () => {
        await mutations.isolateEndpoint.mutateAsync({
          assetId: asset.id,
          reason: 'asset_workbench_manual_isolate',
        })
        message.success('已下发终端隔离指令')
      },
    })
  }

  const handleSaveAsset = async () => {
    const values = await form.validateFields()
    if (editing) {
      await mutations.updateAsset.mutateAsync({
        id: editing.id,
        body: { ...values, version: editing.version },
      })
      message.success('资产已更新')
    } else {
      await mutations.createAsset.mutateAsync(values)
      message.success('资产已创建')
    }
    setFormOpen(false)
    setEditing(null)
  }

  const assetColumns = [
    {
      title: '资产编号',
      dataIndex: 'assetCode',
      key: 'assetCode',
      width: 170,
      render: (value: string, record: AssetItem) => (
        <Button
          type="link"
          className="soha-asset-table-link"
          onClick={() => setSelectedAsset(record)}
        >
          <TableCellText value={value} />
        </Button>
      ),
    },
    {
      title: '名称',
      dataIndex: 'name',
      key: 'name',
      width: 220,
      render: (value: string) => <TableCellText value={value} />,
    },
    {
      title: '所有权',
      dataIndex: 'ownershipType',
      key: 'ownershipType',
      width: 110,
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
      width: 110,
      render: (value: string) => (
        <StatusTag value={mapAssetStatusTone(value)} label={labelOf(USAGE_LABELS, value)} />
      ),
    },
    {
      title: '使用人',
      dataIndex: 'holderUserId',
      key: 'holderUserId',
      width: 150,
      render: (value?: string) => <TableCellText value={value || '—'} />,
    },
    {
      title: '位置',
      dataIndex: 'locationPath',
      key: 'locationPath',
      width: 200,
      render: (value?: string) => <TableCellText value={value || '—'} />,
    },
    {
      title: '原值',
      dataIndex: 'purchasePriceCents',
      key: 'purchasePriceCents',
      width: 130,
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
              onClick: () => setSelectedAsset(record),
            },
            {
              key: 'edit',
              icon: <AnimatedIcon name="pencil" />,
              label: '编辑资产',
              onClick: () => openEdit(record),
            },
            { type: 'divider' },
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
          ]}
        />
      ),
    },
  ]

  const consumableColumns = [
    {
      title: '耗材名称',
      dataIndex: 'assetName',
      key: 'assetName',
      render: (value?: string) => <TableCellText value={value} />,
    },
    {
      title: '仓库',
      dataIndex: 'warehouseName',
      key: 'warehouseName',
      width: 180,
      render: (value?: string) => <TableCellText value={value} />,
    },
    {
      title: '当前库存',
      dataIndex: 'quantity',
      key: 'quantity',
      width: 140,
      render: (value: number, record: ConsumableStock) => (
        <StatusTag
          value={record.lowStock ? 'error' : 'healthy'}
          label={`${value} ${record.unit}`}
        />
      ),
    },
    {
      title: '安全库存',
      dataIndex: 'safetyStock',
      key: 'safetyStock',
      width: 120,
      render: (value: number) => <TableCellText value={value} />,
    },
    {
      ...tableColumnPresets.action,
      render: (_: unknown, record: ConsumableStock) => (
        <TableRowActionMenu
          targetLabel={record.assetName || record.id}
          items={[
            {
              key: 'move',
              icon: <AnimatedIcon name="arrow-left-right" />,
              label: '登记出入库',
              onClick: () => {
                setMoveStock(record)
                moveForm.resetFields()
                moveForm.setFieldsValue({ movementType: 'out', delta: -1 })
              },
            },
          ]}
        />
      ),
    },
  ]

  const discoveryColumns = [
    {
      title: '设备名称',
      dataIndex: 'deviceName',
      key: 'deviceName',
      width: 220,
      render: (value: string) => <TableCellText value={value} />,
    },
    {
      title: '平台',
      dataIndex: 'platform',
      key: 'platform',
      width: 120,
      render: (value: string) => <MetadataTag label={value || '—'} tone="cyan" />,
    },
    {
      title: '序列号',
      dataIndex: 'serialNumber',
      key: 'serialNumber',
      width: 200,
      render: (value: string, record: DiscoveryPoolItem) =>
        record.dummySerialFiltered ? (
          <StatusTag value="warning" label="已过滤占位 SN" />
        ) : (
          <TableCellText value={value || '—'} />
        ),
    },
    {
      title: '外接屏',
      dataIndex: 'displayCount',
      key: 'displayCount',
      width: 100,
      render: (value: number) => <TableCellText value={value} />,
    },
    {
      title: '匹配状态',
      dataIndex: 'matchStatus',
      key: 'matchStatus',
      width: 180,
      render: (value: string, record: DiscoveryPoolItem) => (
        <StatusTag
          value={mapAssetStatusTone(value)}
          label={`${labelOf(DISCOVERY_MATCH_LABELS, value)}${record.matchedAssetCode ? ` · ${record.matchedAssetCode}` : ''}`}
        />
      ),
    },
    {
      ...tableColumnPresets.action,
      render: (_: unknown, record: DiscoveryPoolItem) =>
        record.matchStatus === 'matched' ? null : (
          <TableRowActionMenu
            targetLabel={record.deviceName}
            items={[
              {
                key: 'adopt',
                icon: <AnimatedIcon name="check-circle" />,
                label: '确认纳管',
                onClick: () => {
                  setAdoptTarget(record)
                  adoptForm.resetFields()
                  adoptForm.setFieldsValue({ name: record.deviceName, ownershipType: 'owned' })
                },
              },
            ]}
          />
        ),
    },
  ]

  const isAssetListTab = activeTab === 'fixed' || activeTab === 'it' || activeTab === 'leased'
  const currentCount = isAssetListTab
    ? (assetsQuery.data?.items?.length ?? 0)
    : activeTab === 'consumables'
      ? filteredConsumables.length
      : filteredDiscovery.length

  const refreshActive = () => {
    if (isAssetListTab) void assetsQuery.refetch()
    else if (activeTab === 'consumables') void consumablesQuery.refetch()
    else {
      void discoveryQuery.refetch()
      void anomaliesQuery.refetch()
    }
  }

  const refreshingActive = isAssetListTab
    ? assetsQuery.isFetching
    : activeTab === 'consumables'
      ? consumablesQuery.isFetching
      : discoveryQuery.isFetching || anomaliesQuery.isFetching

  return (
    <div className="soha-page soha-asset-page" data-testid="asset-items-page">
      <WorkbenchListToolbar
        search={{
          value: search,
          onChange: setSearch,
          placeholder:
            activeTab === 'discovery'
              ? '搜索设备名称、平台或序列号'
              : activeTab === 'consumables'
                ? '搜索耗材名称或仓库'
                : '搜索资产编号、名称或使用人',
          ariaLabel: '搜索资产台账',
        }}
        segments={{
          'aria-label': '资产视图切换',
          value: activeTab,
          onChange: (k) => setActiveTab(k as ItemTabKey),
          options: [
            { value: 'fixed', label: '固定资产' },
            { value: 'it', label: 'IT 终端' },
            { value: 'leased', label: '租借资产' },
            { value: 'consumables', label: '耗材库存' },
            { value: 'discovery', label: `发现池 (${anomalyCount})` },
          ],
        }}
        summary={`共 ${currentCount} 项`}
        onRefresh={refreshActive}
        refreshing={refreshingActive}
        refreshLabel="刷新列表"
        actions={
          <Button type="primary" icon={<AnimatedIcon name="plus" />} onClick={openCreate}>
            新建资产
          </Button>
        }
      />

      {isAssetListTab && (
        <AdminTable
          rowKey="id"
          columns={assetColumns}
          dataSource={assetsQuery.data?.items ?? []}
          loading={assetsQuery.isLoading}
          localSorting
          shellClassName="soha-management-table-shell"
          columnSettingPlacement="header"
          columnSettingIconOnly
          viewportScroll
        />
      )}

      {activeTab === 'consumables' && (
        <AdminTable
          rowKey="id"
          columns={consumableColumns}
          dataSource={filteredConsumables}
          loading={consumablesQuery.isLoading}
          localSorting
          shellClassName="soha-management-table-shell"
          columnSettingPlacement="header"
          columnSettingIconOnly
          viewportScroll
        />
      )}

      {activeTab === 'discovery' && (
        <>
          <AdminTable
            rowKey="deviceId"
            columns={discoveryColumns}
            dataSource={filteredDiscovery}
            loading={discoveryQuery.isLoading}
            localSorting
            shellClassName="soha-management-table-shell"
            columnSettingPlacement="header"
            columnSettingIconOnly
            viewportScroll
          />
          {anomalyCount > 0 && (
            <section className="soha-asset-panel">
              <OverviewSectionBar title={`对账异常清单 (${anomalyCount})`} />
              <div className="soha-asset-list">
                {(anomaliesQuery.data ?? []).map((a, idx) => (
                  <div key={`${a.kind}-${idx}`} className="soha-asset-list-row">
                    <Text ellipsis>{a.summary}</Text>
                    <div className="soha-asset-list-row__meta">
                      <MetadataTag
                        label={labelOf(ANOMALY_KIND_LABELS, a.kind)}
                        tone={a.severity === 'critical' || a.severity === 'high' ? 'orange' : 'gold'}
                      />
                      <StatusTag
                        value={a.severity === 'critical' || a.severity === 'high' ? 'error' : 'warning'}
                        label={a.severity === 'critical' || a.severity === 'high' ? '高风险' : '待复核'}
                      />
                    </div>
                  </div>
                ))}
              </div>
            </section>
          )}
        </>
      )}

      <SplitInspector
        open={Boolean(selectedAsset) && !formOpen}
        title={selectedAsset ? `${selectedAsset.assetCode} · ${selectedAsset.name}` : '资产详情'}
        onClose={() => setSelectedAsset(null)}
        dataTestId="asset-detail-inspector"
        extra={
          selectedAsset ? (
            <Space size={8}>
              <Button icon={<AnimatedIcon name="pencil" />} onClick={() => openEdit(selectedAsset)}>
                编辑
              </Button>
              <Button danger onClick={() => confirmIsolate(selectedAsset)}>
                隔离终端
              </Button>
              <Button danger onClick={() => confirmArchive(selectedAsset)}>
                归档
              </Button>
            </Space>
          ) : null
        }
      >
        {selectedAsset ? <AssetDetailPane asset={selectedAsset} /> : null}
      </SplitInspector>

      <SplitInspector
        open={formOpen}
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

      <SplitInspector
        open={Boolean(moveStock)}
        title={moveStock ? `耗材出入库 · ${moveStock.assetName}` : '出入库'}
        onClose={() => setMoveStock(null)}
        footer={
          <Space>
            <Button onClick={() => setMoveStock(null)}>取消</Button>
            <Button
              type="primary"
              loading={mutations.moveConsumable.isPending}
              onClick={async () => {
                if (!moveStock) return
                const vals = await moveForm.validateFields()
                await mutations.moveConsumable.mutateAsync({ id: moveStock.id, body: vals })
                message.success('库存已更新')
                setMoveStock(null)
              }}
            >
              提交
            </Button>
          </Space>
        }
      >
        <Form form={moveForm} layout="vertical">
          <Form.Item name="movementType" label="类型" rules={[{ required: true }]}>
            <Select
              options={[
                { value: 'in', label: '入库' },
                { value: 'out', label: '领用出库' },
                { value: 'adjust', label: '盘点调整' },
              ]}
            />
          </Form.Item>
          <Form.Item name="delta" label="变更数量（出库填负数）" rules={[{ required: true }]}>
            <InputNumber style={{ width: '100%' }} />
          </Form.Item>
          <Form.Item name="recipientUserId" label="领用人">
            <Input />
          </Form.Item>
          <Form.Item name="reason" label="说明">
            <Input />
          </Form.Item>
        </Form>
      </SplitInspector>

      <SplitInspector
        open={Boolean(adoptTarget)}
        title="确认纳管终端"
        onClose={() => setAdoptTarget(null)}
        footer={
          <Space>
            <Button onClick={() => setAdoptTarget(null)}>取消</Button>
            <Button
              type="primary"
              loading={mutations.adoptDevice.isPending}
              onClick={async () => {
                if (!adoptTarget) return
                const vals = await adoptForm.validateFields()
                await mutations.adoptDevice.mutateAsync({
                  deviceId: adoptTarget.deviceId,
                  body: vals,
                })
                message.success('已纳管为资产台账记录')
                setAdoptTarget(null)
              }}
            >
              确认纳管
            </Button>
          </Space>
        }
      >
        <Form form={adoptForm} layout="vertical">
          <Form.Item name="name" label="资产名称" rules={[{ required: true }]}>
            <Input />
          </Form.Item>
          <Form.Item name="categoryId" label="分类" rules={[{ required: true }]}>
            <Select options={categories.map((c) => ({ value: c.id, label: c.name }))} />
          </Form.Item>
          <Form.Item name="ownershipType" label="所有权确认" rules={[{ required: true }]}>
            <Select
              options={[
                { value: 'owned', label: '企业自有' },
                { value: 'leased', label: '企业租入' },
                { value: 'borrowed_in', label: '借入' },
              ]}
            />
          </Form.Item>
        </Form>
      </SplitInspector>
    </div>
  )
}
