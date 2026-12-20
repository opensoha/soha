import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  Button,
  Descriptions,
  Flex,
  Form,
  Input,
  InputNumber,
  message,
  Modal,
  Select,
  Space,
  Tabs,
  Tag,
  Typography,
} from 'antd'
import { AdminTable } from '@/components/admin-table'
import { SplitInspector } from '@/components/split-card-drawer'
import { useAssetMutations } from './mutations'
import { assetQueries } from './queries'
import {
  formatMoneyCents,
  type AssetItem,
  type ConsumableStock,
  type DiscoveryPoolItem,
} from './types'

const { Text } = Typography

const OWNERSHIP_LABELS: Record<string, string> = {
  owned: '自有',
  leased: '租入',
  borrowed_in: '借入',
  customer_owned: '客户寄存',
}

const USAGE_LABELS: Record<string, string> = {
  in_stock: '在库',
  assigned: '领用中',
  borrowed: '借出中',
  in_transit: '调拨中',
  idle: '闲置',
}

function AssetDetailPane({
  asset,
  onClose,
  onEdit,
}: {
  asset: AssetItem
  onClose: () => void
  onEdit: () => void
}) {
  const mutations = useAssetMutations()
  const eventsQuery = useQuery(assetQueries.itemEvents(asset.id))
  const identifiersQuery = useQuery(assetQueries.itemIdentifiers(asset.id))
  const linksQuery = useQuery(assetQueries.itemRuntimeLinks(asset.id))
  const impactQuery = useQuery(assetQueries.itemImpact(asset.id))
  const [newIdentKind, setNewIdentKind] = useState('qrcode')
  const [newIdentVal, setNewIdentVal] = useState('')

  const handleArchive = () => {
    Modal.confirm({
      title: `确认归档/报废资产 ${asset.assetCode}？`,
      content: '该操作会将生命周期变更为 disposed，请确认关联业务已迁移。',
      okButtonProps: { danger: true },
      onOk: async () => {
        await mutations.archiveAsset.mutateAsync(asset.id)
        message.success('资产已归档')
        onClose()
      },
    })
  }

  const handleIsolate = () => {
    Modal.confirm({
      title: `确认隔离资产 ${asset.assetCode} 的关联终端？`,
      content: '此操作会立即将关联 Soha Connect 终端置为 quarantined 状态。',
      okButtonProps: { danger: true },
      onOk: async () => {
        await mutations.isolateEndpoint.mutateAsync({ assetId: asset.id, reason: 'asset_workbench_manual_isolate' })
        message.success('已下发终端隔离指令')
      },
    })
  }

  return (
    <Flex vertical gap={12}>
      <Space wrap>
        <Button size="small" onClick={onEdit}>编辑</Button>
        <Button size="small" danger onClick={handleIsolate}>隔离终端</Button>
        <Button size="small" danger onClick={handleArchive}>归档</Button>
      </Space>
      <Tabs
        size="small"
        items={[
          {
            key: 'base',
            label: '基本信息',
            children: (
              <Descriptions size="small" column={1} bordered>
                <Descriptions.Item label="资产编号"><Text code>{asset.assetCode}</Text></Descriptions.Item>
                <Descriptions.Item label="名称">{asset.name}</Descriptions.Item>
                <Descriptions.Item label="品牌/型号">{[asset.brand, asset.model].filter(Boolean).join(' ') || '—'}</Descriptions.Item>
                <Descriptions.Item label="追踪模式">{asset.trackingMode}</Descriptions.Item>
                <Descriptions.Item label="所有权">{OWNERSHIP_LABELS[asset.ownershipType] ?? asset.ownershipType}</Descriptions.Item>
                <Descriptions.Item label="使用状态">{USAGE_LABELS[asset.usageStatus] ?? asset.usageStatus}</Descriptions.Item>
                <Descriptions.Item label="健康状态">{asset.healthStatus}</Descriptions.Item>
                <Descriptions.Item label="使用人">{asset.holderUserId || '—'}</Descriptions.Item>
                <Descriptions.Item label="位置">{asset.locationPath || '—'}</Descriptions.Item>
                <Descriptions.Item label="原值">{formatMoneyCents(asset.purchasePriceCents, asset.financialRedacted, asset.currency)}</Descriptions.Item>
                <Descriptions.Item label="估算净值">{formatMoneyCents(asset.estimatedNetValueCents, asset.financialRedacted, asset.currency)}</Descriptions.Item>
                <Descriptions.Item label="月租金">{formatMoneyCents(asset.leaseMonthlyCents, asset.financialRedacted, asset.currency)}</Descriptions.Item>
                <Descriptions.Item label="维保截止">{asset.warrantyExpiresAt || '—'}</Descriptions.Item>
              </Descriptions>
            ),
          },
          {
            key: 'identifiers',
            label: '标签识别',
            children: (
              <Flex vertical gap={8}>
                {(identifiersQuery.data ?? []).map((id) => (
                  <Flex key={id.id} justify="space-between" align="center">
                    <Space>
                      <Tag>{id.kind}</Tag>
                      <Text code>{id.value}</Text>
                    </Space>
                    <Tag color={id.status === 'bound' ? 'green' : 'default'}>{id.status}</Tag>
                  </Flex>
                ))}
                <Flex gap={8} style={{ marginTop: 8 }}>
                  <Select
                    size="small"
                    value={newIdentKind}
                    onChange={setNewIdentKind}
                    style={{ width: 120 }}
                    options={[
                      { value: 'qrcode', label: '二维码' },
                      { value: 'barcode', label: '条形码' },
                      { value: 'rfid_epc', label: 'UHF RFID' },
                      { value: 'nfc_uid', label: 'NFC' },
                      { value: 'serial', label: '序列号' },
                    ]}
                  />
                  <Input
                    size="small"
                    placeholder="输入标识编码"
                    value={newIdentVal}
                    onChange={(e) => setNewIdentVal(e.target.value)}
                  />
                  <Button
                    size="small"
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
                </Flex>
              </Flex>
            ),
          },
          {
            key: 'cmdb',
            label: '运维关联/影响',
            children: (
              <Flex vertical gap={8}>
                <Text strong>运行时关联</Text>
                {(linksQuery.data ?? []).length === 0 ? (
                  <Text type="secondary">暂无关联终端/主机/集群</Text>
                ) : (
                  (linksQuery.data ?? []).map((l) => (
                    <Flex key={l.id} justify="space-between">
                      <Text code>{l.targetDomain}:{l.targetId}</Text>
                      <Tag>{l.linkSource} / {l.linkStatus}</Tag>
                    </Flex>
                  ))
                )}
                <Text strong style={{ marginTop: 8 }}>下线影响评估</Text>
                {(impactQuery.data ?? []).length === 0 ? (
                  <Text type="secondary">暂无下游依赖影响节点</Text>
                ) : (
                  (impactQuery.data ?? []).map((n) => (
                    <Flex key={`${n.domain}-${n.id}`} justify="space-between">
                      <Text>{n.label}</Text>
                      <Tag color="blue">{n.relation}</Tag>
                    </Flex>
                  ))
                )}
              </Flex>
            ),
          },
          {
            key: 'events',
            label: '变更履历',
            children: (
              <Flex vertical gap={8}>
                {(eventsQuery.data ?? []).length === 0 ? (
                  <Text type="secondary">暂无变更记录</Text>
                ) : (
                  (eventsQuery.data ?? []).map((ev) => (
                    <Flex key={ev.id} vertical gap={2} style={{ borderBottom: '1px solid #f0f0f0', paddingBottom: 6 }}>
                      <Text>{ev.summary}</Text>
                      <Text type="secondary" style={{ fontSize: 12 }}>
                        {ev.eventType} · {ev.source} · {ev.createdAt}
                      </Text>
                    </Flex>
                  ))
                )}
              </Flex>
            ),
          },
        ]}
      />
    </Flex>
  )
}

export function AssetItemsPage() {
  const [activeTab, setActiveTab] = useState<'fixed' | 'it' | 'leased' | 'consumables' | 'discovery'>('fixed')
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
  const anomaliesQuery = useQuery({
    ...assetQueries.anomalies(),
    enabled: activeTab === 'discovery',
  })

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

  const handleSaveAsset = async () => {
    const values = await form.validateFields()
    if (editing) {
      await mutations.updateAsset.mutateAsync({ id: editing.id, body: { ...values, version: editing.version } })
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
      render: (v: string) => <Text code>{v}</Text>,
    },
    { title: '名称', dataIndex: 'name', key: 'name' },
    {
      title: '所有权',
      dataIndex: 'ownershipType',
      key: 'ownershipType',
      render: (v: string) => <Tag>{OWNERSHIP_LABELS[v] ?? v}</Tag>,
    },
    {
      title: '使用状态',
      dataIndex: 'usageStatus',
      key: 'usageStatus',
      render: (v: string) => <Tag color="blue">{USAGE_LABELS[v] ?? v}</Tag>,
    },
    { title: '使用人', dataIndex: 'holderUserId', key: 'holderUserId', render: (v?: string) => v || '—' },
    { title: '位置', dataIndex: 'locationPath', key: 'locationPath', render: (v?: string) => v || '—' },
    {
      title: '原值',
      dataIndex: 'purchasePriceCents',
      key: 'purchasePriceCents',
      render: (_: unknown, r: AssetItem) => formatMoneyCents(r.purchasePriceCents, r.financialRedacted, r.currency),
    },
    {
      title: '操作',
      key: 'actions',
      render: (_: unknown, r: AssetItem) => (
        <Button type="link" size="small" onClick={() => setSelectedAsset(r)}>详情</Button>
      ),
    },
  ]

  const consumableColumns = [
    { title: '名称', dataIndex: 'assetName', key: 'assetName' },
    { title: '仓库', dataIndex: 'warehouseName', key: 'warehouseName' },
    {
      title: '当前库存',
      dataIndex: 'quantity',
      key: 'quantity',
      render: (v: number, r: ConsumableStock) => (
        <Tag color={r.lowStock ? 'red' : 'green'}>{v} {r.unit}</Tag>
      ),
    },
    { title: '安全库存', dataIndex: 'safetyStock', key: 'safetyStock' },
    {
      title: '操作',
      key: 'actions',
      render: (_: unknown, r: ConsumableStock) => (
        <Button
          type="link"
          size="small"
          onClick={() => {
            setMoveStock(r)
            moveForm.resetFields()
            moveForm.setFieldsValue({ movementType: 'out', delta: -1 })
          }}
        >
          出入库
        </Button>
      ),
    },
  ]

  const discoveryColumns = [
    { title: '设备名称', dataIndex: 'deviceName', key: 'deviceName' },
    { title: '平台', dataIndex: 'platform', key: 'platform' },
    {
      title: '序列号',
      dataIndex: 'serialNumber',
      key: 'serialNumber',
      render: (v: string, r: DiscoveryPoolItem) =>
        r.dummySerialFiltered ? <Tag color="orange">已过滤占位SN</Tag> : v || '—',
    },
    { title: '外接屏', dataIndex: 'displayCount', key: 'displayCount' },
    {
      title: '匹配状态',
      dataIndex: 'matchStatus',
      key: 'matchStatus',
      render: (v: string, r: DiscoveryPoolItem) => (
        <Tag color={v === 'matched' ? 'green' : v === 'suggested' ? 'gold' : 'default'}>
          {v}{r.matchedAssetCode ? ` (${r.matchedAssetCode})` : ''}
        </Tag>
      ),
    },
    {
      title: '操作',
      key: 'actions',
      render: (_: unknown, r: DiscoveryPoolItem) =>
        r.matchStatus === 'matched' ? (
          <Text type="secondary">已建档</Text>
        ) : (
          <Button
            type="link"
            size="small"
            onClick={() => {
              setAdoptTarget(r)
              adoptForm.resetFields()
              adoptForm.setFieldsValue({ name: r.deviceName, ownershipType: 'owned' })
            }}
          >
            确认纳管
          </Button>
        ),
    },
  ]

  return (
    <Flex vertical gap={12} data-testid="asset-items-page">
      <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
        <Tabs
          activeKey={activeTab}
          onChange={(k) => setActiveTab(k as typeof activeTab)}
          items={[
            { key: 'fixed', label: '固定资产' },
            { key: 'it', label: 'IT 终端' },
            { key: 'leased', label: '租借资产' },
            { key: 'consumables', label: '耗材库存' },
            { key: 'discovery', label: `发现池 (${(anomaliesQuery.data ?? []).length} 异常)` },
          ]}
        />
        <Flex gap={8} align="center">
          {(activeTab === 'fixed' || activeTab === 'it' || activeTab === 'leased') && (
            <Input.Search
              allowClear
              placeholder="搜索编号/名称/使用人"
              style={{ width: 220 }}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          )}
          <Button type="primary" onClick={openCreate}>新建资产</Button>
        </Flex>
      </Flex>

      {(activeTab === 'fixed' || activeTab === 'it' || activeTab === 'leased') && (
        <AdminTable
          rowKey="id"
          columns={assetColumns}
          dataSource={assetsQuery.data?.items ?? []}
          loading={assetsQuery.isLoading}
          onRefresh={() => assetsQuery.refetch()}
        />
      )}

      {activeTab === 'consumables' && (
        <AdminTable
          rowKey="id"
          columns={consumableColumns}
          dataSource={consumablesQuery.data ?? []}
          loading={consumablesQuery.isLoading}
          onRefresh={() => consumablesQuery.refetch()}
        />
      )}

      {activeTab === 'discovery' && (
        <Flex vertical gap={12}>
          <AdminTable
            rowKey="deviceId"
            columns={discoveryColumns}
            dataSource={discoveryQuery.data ?? []}
            loading={discoveryQuery.isLoading}
            onRefresh={() => discoveryQuery.refetch()}
          />
          {(anomaliesQuery.data ?? []).length > 0 && (
            <Flex vertical gap={6}>
              <Text strong>对账异常列表</Text>
              {(anomaliesQuery.data ?? []).map((a, idx) => (
                <Flex key={`${a.kind}-${idx}`} justify="space-between" align="center">
                  <Text>{a.summary}</Text>
                  <Tag color={a.severity === 'high' ? 'red' : 'gold'}>{a.kind}</Tag>
                </Flex>
              ))}
            </Flex>
          )}
        </Flex>
      )}

      <SplitInspector
        open={Boolean(selectedAsset) && !formOpen}
        title={selectedAsset ? `${selectedAsset.assetCode} · ${selectedAsset.name}` : '资产详情'}
        onClose={() => setSelectedAsset(null)}
        dataTestId="asset-detail-inspector"
      >
        {selectedAsset ? (
          <AssetDetailPane
            asset={selectedAsset}
            onClose={() => setSelectedAsset(null)}
            onEdit={() => openEdit(selectedAsset)}
          />
        ) : null}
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
            <Select options={Object.entries(OWNERSHIP_LABELS).map(([value, label]) => ({ value, label }))} />
          </Form.Item>
          <Form.Item name="trackingMode" label="追踪模式" rules={[{ required: true }]}>
            <Select
              options={[
                { value: 'serialized', label: '一物一码' },
                { value: 'bulk', label: '数量耗材' },
                { value: 'license', label: '软件授权' },
                { value: 'kit', label: '套装器材' },
              ]}
            />
          </Form.Item>
          <Form.Item name="locationId" label="位置">
            <Select allowClear options={locations.map((l) => ({ value: l.id, label: l.fullPath || l.name }))} />
          </Form.Item>
          <Form.Item name="brand" label="品牌"><Input /></Form.Item>
          <Form.Item name="model" label="型号"><Input /></Form.Item>
          {!editing && <Form.Item name="serialNumber" label="序列号"><Input /></Form.Item>}
          <Form.Item name="warrantyExpiresAt" label="维保截止日期"><Input placeholder="YYYY-MM-DD" /></Form.Item>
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
          <Form.Item name="recipientUserId" label="领用人"><Input /></Form.Item>
          <Form.Item name="reason" label="说明"><Input /></Form.Item>
        </Form>
      </SplitInspector>

      <SplitInspector
        open={Boolean(adoptTarget)}
        title="确认纳管终端（不会将个人设备自动转企业资产）"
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
                await mutations.adoptDevice.mutateAsync({ deviceId: adoptTarget.deviceId, body: vals })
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
          <Form.Item name="name" label="资产名称" rules={[{ required: true }]}><Input /></Form.Item>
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
    </Flex>
  )
}
