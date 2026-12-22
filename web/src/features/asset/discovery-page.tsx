import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button, Form, Input, message, Select, Space } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { SplitInspector } from '@/components/split-card-drawer'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { TableCellText } from '@/components/table-cell-content'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { tableColumnPresets } from '@/utils/table-columns'
import { AssetAdminTable } from './asset-admin-table'
import {
  ANOMALY_KIND_LABELS,
  DISCOVERY_MATCH_LABELS,
  labelOf,
  mapAssetStatusTone,
} from './labels'
import { useAssetMutations } from './mutations'
import { assetQueries } from './queries'
import type { AssetAnomaly, DiscoveryPoolItem } from './types'
import './asset.css'

type DiscoveryViewKey = 'pool' | 'anomalies'

export function AssetDiscoveryPage() {
  const [view, setView] = useState<DiscoveryViewKey>('pool')
  const [search, setSearch] = useState('')
  const [adoptTarget, setAdoptTarget] = useState<DiscoveryPoolItem | null>(null)
  const [adoptForm] = Form.useForm()

  const mutations = useAssetMutations()
  const categoriesQuery = useQuery(assetQueries.categories())
  const discoveryQuery = useQuery(assetQueries.discoveryPool())
  const anomaliesQuery = useQuery(assetQueries.anomalies())
  const categories = categoriesQuery.data ?? []
  const anomalies = anomaliesQuery.data ?? []

  const filteredDiscovery = useMemo(() => {
    const list = discoveryQuery.data ?? []
    const kw = search.trim().toLowerCase()
    if (!kw) return list
    return list.filter((it) =>
      [it.deviceName, it.platform, it.manufacturer, it.model, it.serialNumber, it.matchedAssetCode].some(
        (v) => String(v ?? '').toLowerCase().includes(kw),
      ),
    )
  }, [discoveryQuery.data, search])

  const filteredAnomalies = useMemo(() => {
    const kw = search.trim().toLowerCase()
    if (!kw) return anomalies
    return anomalies.filter((a) =>
      [a.kind, labelOf(ANOMALY_KIND_LABELS, a.kind), a.assetCode, a.summary].some((v) =>
        String(v ?? '').toLowerCase().includes(kw),
      ),
    )
  }, [anomalies, search])

  const poolColumns = [
    {
      title: '设备名称',
      dataIndex: 'deviceName',
      key: 'deviceName',
      width: 220,
      minWidth: 150,
      render: (value: string) => <TableCellText value={value} />,
    },
    {
      title: '平台',
      dataIndex: 'platform',
      key: 'platform',
      width: 110,
      minWidth: 88,
      render: (value: string) => <MetadataTag label={value || '—'} tone="cyan" />,
    },
    {
      title: '品牌 / 型号',
      key: 'hardwareModel',
      width: 180,
      minWidth: 120,
      render: (_: unknown, record: DiscoveryPoolItem) => (
        <TableCellText
          value={[record.manufacturer, record.model].filter(Boolean).join(' ') || '—'}
        />
      ),
    },
    {
      title: '序列号',
      dataIndex: 'serialNumber',
      key: 'serialNumber',
      width: 180,
      minWidth: 130,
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
      width: 88,
      minWidth: 72,
      render: (value: number) => <TableCellText value={value} />,
    },
    {
      title: '匹配状态',
      dataIndex: 'matchStatus',
      key: 'matchStatus',
      width: 168,
      minWidth: 120,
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

  const anomalyColumns = [
    {
      title: '异常类型',
      dataIndex: 'kind',
      key: 'kind',
      width: 160,
      minWidth: 120,
      render: (value: string) => (
        <MetadataTag label={labelOf(ANOMALY_KIND_LABELS, value)} tone="orange" />
      ),
    },
    {
      title: '风险等级',
      dataIndex: 'severity',
      key: 'severity',
      width: 110,
      minWidth: 92,
      render: (value: string) => {
        const highRisk = value === 'critical' || value === 'high'
        return <StatusTag value={highRisk ? 'error' : 'warning'} label={highRisk ? '高风险' : '待复核'} />
      },
    },
    {
      title: '资产编号',
      dataIndex: 'assetCode',
      key: 'assetCode',
      width: 160,
      minWidth: 120,
      render: (value?: string) => <TableCellText value={value || '—'} />,
    },
    {
      title: '说明',
      dataIndex: 'summary',
      key: 'summary',
      width: 360,
      minWidth: 200,
      render: (value: string) => <TableCellText value={value} />,
    },
  ]

  const sharedToolbar = (
    <WorkbenchListToolbar
      inline
      search={{
        value: search,
        onChange: setSearch,
        placeholder: view === 'pool' ? '搜索设备名称、平台或序列号' : '搜索异常类型、资产编号或说明',
        ariaLabel: view === 'pool' ? '搜索终端发现池' : '搜索对账异常',
      }}
      segments={{
        'aria-label': '发现池与对账异常切换',
        value: view,
        onChange: (value) => setView(value as DiscoveryViewKey),
        options: [
          { value: 'pool', label: `终端发现池 (${filteredDiscovery.length})` },
          { value: 'anomalies', label: `对账异常 (${anomalies.length})` },
        ],
      }}
    />
  )

  const handleRefresh = () => {
    void discoveryQuery.refetch()
    void anomaliesQuery.refetch()
  }

  return (
    <div className="soha-page soha-asset-page" data-testid="asset-discovery-page">
      {view === 'pool' ? (
        <AssetAdminTable
          tableId="discovery-pool"
          rowKey="deviceId"
          columns={poolColumns}
          dataSource={filteredDiscovery}
          loading={discoveryQuery.isLoading}
          error={discoveryQuery.error}
          hasReadData={discoveryQuery.data !== undefined}
          onRetry={() => void discoveryQuery.refetch()}
          localSorting
          toolbar={sharedToolbar}
          toolbarSummary={`共 ${filteredDiscovery.length} 台设备`}
          onRefresh={handleRefresh}
          refreshing={discoveryQuery.isFetching || anomaliesQuery.isFetching}
          rowClassName={(record: DiscoveryPoolItem) =>
            adoptTarget?.deviceId === record.deviceId ? 'soha-table-row-inspected' : ''
          }
        />
      ) : (
        <AssetAdminTable
          tableId="discovery-anomalies"
          rowKey={(record: AssetAnomaly) =>
            `${record.kind}-${record.assetId ?? ''}-${record.deviceId ?? ''}-${record.summary}`
          }
          columns={anomalyColumns}
          dataSource={filteredAnomalies}
          loading={anomaliesQuery.isLoading}
          error={anomaliesQuery.error}
          hasReadData={anomaliesQuery.data !== undefined}
          onRetry={() => void anomaliesQuery.refetch()}
          localSorting
          toolbar={sharedToolbar}
          toolbarSummary={`共 ${filteredAnomalies.length} 项异常`}
          onRefresh={handleRefresh}
          refreshing={discoveryQuery.isFetching || anomaliesQuery.isFetching}
        />
      )}

      <SplitInspector
        open={Boolean(adoptTarget)}
        width={480}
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
