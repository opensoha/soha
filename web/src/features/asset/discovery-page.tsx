import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button, Form, Input, message, Select, Space, Typography } from 'antd'
import { AdminTable } from '@/components/admin-table'
import { AnimatedIcon } from '@/components/animated-icon'
import { OverviewSectionBar } from '@/components/overview-visuals'
import { SplitInspector } from '@/components/split-card-drawer'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { TableCellText } from '@/components/table-cell-content'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { tableColumnPresets } from '@/utils/table-columns'
import {
  ANOMALY_KIND_LABELS,
  DISCOVERY_MATCH_LABELS,
  labelOf,
  mapAssetStatusTone,
} from './labels'
import { useAssetMutations } from './mutations'
import { assetQueries } from './queries'
import type { DiscoveryPoolItem } from './types'
import './asset.css'

const { Text } = Typography

export function AssetDiscoveryPage() {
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
      [it.deviceName, it.platform, it.serialNumber, it.matchedAssetCode].some((v) =>
        String(v ?? '').toLowerCase().includes(kw),
      ),
    )
  }, [discoveryQuery.data, search])

  const columns = [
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

  return (
    <div className="soha-page soha-asset-page" data-testid="asset-discovery-page">
      <WorkbenchListToolbar
        search={{
          value: search,
          onChange: setSearch,
          placeholder: '搜索设备名称、平台或序列号',
          ariaLabel: '搜索终端发现池',
        }}
        summary={`共 ${filteredDiscovery.length} 台设备 · 异常 ${anomalies.length} 项`}
        onRefresh={() => {
          void discoveryQuery.refetch()
          void anomaliesQuery.refetch()
        }}
        refreshing={discoveryQuery.isFetching || anomaliesQuery.isFetching}
        refreshLabel="刷新发现池"
      />

      <AdminTable
        rowKey="deviceId"
        columns={columns}
        dataSource={filteredDiscovery}
        loading={discoveryQuery.isLoading}
        localSorting
        shellClassName="soha-management-table-shell"
        columnSettingPlacement="header"
        columnSettingIconOnly
        viewportScroll
      />

      {anomalies.length > 0 && (
        <section className="soha-asset-panel">
          <OverviewSectionBar title={`对账异常清单 (${anomalies.length})`} />
          <div className="soha-asset-list">
            {anomalies.map((a, idx) => {
              const highRisk = a.severity === 'critical' || a.severity === 'high'
              return (
                <div key={`${a.kind}-${idx}`} className="soha-asset-list-row">
                  <Text ellipsis>{a.summary}</Text>
                  <div className="soha-asset-list-row__meta">
                    <MetadataTag
                      label={labelOf(ANOMALY_KIND_LABELS, a.kind)}
                      tone={highRisk ? 'orange' : 'gold'}
                    />
                    <StatusTag
                      value={highRisk ? 'error' : 'warning'}
                      label={highRisk ? '高风险' : '待复核'}
                    />
                  </div>
                </div>
              )
            })}
          </div>
        </section>
      )}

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
