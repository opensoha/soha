import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { App, Button, Form, Input, Select, Space } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { SplitInspector } from '@/components/split-card-drawer'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { TableCellText } from '@/components/table-cell-content'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { matchesCompiledSearch, useResourceSearch } from '@/utils/resource-search'
import { tableColumnPresets } from '@/utils/table-columns'
import { AssetAdminTable } from './asset-admin-table'
import { compareNumber, compareSeverity, compareText, formatMatchSummary } from './asset-sort'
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
  const { message } = App.useApp()
  const [view, setView] = useState<DiscoveryViewKey>('pool')
  const search = useResourceSearch()
  const [adoptTarget, setAdoptTarget] = useState<DiscoveryPoolItem | null>(null)
  const [adoptForm] = Form.useForm()

  const mutations = useAssetMutations()
  const categoriesQuery = useQuery(assetQueries.categories())
  const discoveryQuery = useQuery(assetQueries.discoveryPool())
  const anomaliesQuery = useQuery(assetQueries.anomalies())
  const categories = categoriesQuery.data ?? []
  const allDiscovery = useMemo(() => discoveryQuery.data ?? [], [discoveryQuery.data])
  const anomalies = useMemo(() => anomaliesQuery.data ?? [], [anomaliesQuery.data])

  const filteredDiscovery = useMemo(
    () =>
      allDiscovery.filter((it) =>
        matchesCompiledSearch(
          [
            it.deviceName,
            it.platform,
            it.manufacturer,
            it.model,
            [it.manufacturer, it.model].filter(Boolean).join(' '),
            it.serialNumber,
            it.dummySerialFiltered ? '已过滤占位 SN' : '',
            it.matchStatus,
            labelOf(DISCOVERY_MATCH_LABELS, it.matchStatus),
            it.matchedAssetCode,
          ],
          search.compiled,
        ),
      ),
    [allDiscovery, search.compiled],
  )

  const filteredAnomalies = useMemo(
    () =>
      anomalies.filter((a) => {
        const highRisk = a.severity === 'critical' || a.severity === 'high'
        return matchesCompiledSearch(
          [
            a.kind,
            labelOf(ANOMALY_KIND_LABELS, a.kind),
            a.severity,
            highRisk ? '高风险' : '待复核',
            a.assetCode,
            a.summary,
          ],
          search.compiled,
        )
      }),
    [anomalies, search.compiled],
  )

  const poolColumns = [
    {
      title: '设备名称',
      dataIndex: 'deviceName',
      key: 'deviceName',
      width: 220,
      minWidth: 150,
      sorter: (a: DiscoveryPoolItem, b: DiscoveryPoolItem) =>
        compareText(a.deviceName, b.deviceName),
      render: (value: string) => <TableCellText value={value} />,
    },
    {
      title: '平台',
      dataIndex: 'platform',
      key: 'platform',
      width: 110,
      minWidth: 88,
      sorter: (a: DiscoveryPoolItem, b: DiscoveryPoolItem) => compareText(a.platform, b.platform),
      render: (value: string) => <MetadataTag label={value || '—'} tone="cyan" />,
    },
    {
      title: '品牌 / 型号',
      key: 'hardwareModel',
      width: 180,
      minWidth: 120,
      sorter: (a: DiscoveryPoolItem, b: DiscoveryPoolItem) =>
        compareText(
          [a.manufacturer, a.model].filter(Boolean).join(' '),
          [b.manufacturer, b.model].filter(Boolean).join(' '),
        ),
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
      sorter: (a: DiscoveryPoolItem, b: DiscoveryPoolItem) =>
        compareText(
          a.dummySerialFiltered ? '已过滤占位 SN' : a.serialNumber,
          b.dummySerialFiltered ? '已过滤占位 SN' : b.serialNumber,
        ),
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
      sorter: (a: DiscoveryPoolItem, b: DiscoveryPoolItem) =>
        compareNumber(a.displayCount, b.displayCount),
      render: (value: number) => <TableCellText value={value} />,
    },
    {
      title: '匹配状态',
      dataIndex: 'matchStatus',
      key: 'matchStatus',
      width: 168,
      minWidth: 120,
      sorter: (a: DiscoveryPoolItem, b: DiscoveryPoolItem) =>
        compareText(
          `${labelOf(DISCOVERY_MATCH_LABELS, a.matchStatus)}${a.matchedAssetCode ?? ''}`,
          `${labelOf(DISCOVERY_MATCH_LABELS, b.matchStatus)}${b.matchedAssetCode ?? ''}`,
        ),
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
      sorter: (a: AssetAnomaly, b: AssetAnomaly) =>
        compareText(labelOf(ANOMALY_KIND_LABELS, a.kind), labelOf(ANOMALY_KIND_LABELS, b.kind)),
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
      sorter: (a: AssetAnomaly, b: AssetAnomaly) => compareSeverity(a.severity, b.severity),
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
      sorter: (a: AssetAnomaly, b: AssetAnomaly) => compareText(a.assetCode, b.assetCode),
      render: (value?: string) => <TableCellText value={value || '—'} />,
    },
    {
      title: '说明',
      dataIndex: 'summary',
      key: 'summary',
      width: 360,
      minWidth: 200,
      sorter: (a: AssetAnomaly, b: AssetAnomaly) => compareText(a.summary, b.summary),
      render: (value: string) => <TableCellText value={value} />,
    },
  ]

  const sharedToolbar = (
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
        placeholder:
          view === 'pool'
            ? '搜索设备名称、平台、型号或序列号（支持正则）'
            : '搜索异常类型、资产编号或说明（支持正则）',
        ariaLabel: view === 'pool' ? '搜索终端发现池' : '搜索对账异常',
      }}
      segments={{
        'aria-label': '发现池与对账异常切换',
        value: view,
        onChange: (value) => setView(value as DiscoveryViewKey),
        options: [
          { value: 'pool', label: `终端发现池 (${filteredDiscovery.length})` },
          { value: 'anomalies', label: `对账异常 (${filteredAnomalies.length})` },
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
          toolbarSummary={formatMatchSummary(filteredDiscovery.length, allDiscovery.length, '台设备')}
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
          toolbarSummary={formatMatchSummary(filteredAnomalies.length, anomalies.length, '项异常')}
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
                try {
                  const vals = await adoptForm.validateFields()
                  await mutations.adoptDevice.mutateAsync({
                    deviceId: adoptTarget.deviceId,
                    body: vals,
                  })
                  void message.success('已纳管为资产台账记录')
                  setAdoptTarget(null)
                } catch (err) {
                  if (err && typeof err === 'object' && 'errorFields' in err) return
                  void message.error(err instanceof Error ? err.message : '纳管失败')
                }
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
