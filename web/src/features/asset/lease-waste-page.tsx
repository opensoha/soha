import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { InputNumber, Typography } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { OverviewMetricCard } from '@/components/overview-visuals'
import { ReadFeedback } from '@/components/request-feedback'
import { StatusTag } from '@/components/status-tag'
import { TableCellText } from '@/components/table-cell-content'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { AssetAdminTable } from './asset-admin-table'
import { assetQueries } from './queries'
import { formatMoneyCents } from './types'
import './asset.css'

const { Text } = Typography

export function AssetLeaseWastePage() {
  const [search, setSearch] = useState('')
  const [offlineDays, setOfflineDays] = useState(30)
  const wasteQuery = useQuery(assetQueries.leaseWaste(offlineDays))
  const waste = wasteQuery.data

  const filteredWasteItems = useMemo(() => {
    const items = waste?.items ?? []
    const kw = search.trim().toLowerCase()
    if (!kw) return items
    return items.filter((it) =>
      [it.assetCode, it.name, it.holderUserId, it.reason].some((v) =>
        String(v ?? '').toLowerCase().includes(kw),
      ),
    )
  }, [waste?.items, search])

  const columns = [
    {
      title: '资产编号',
      dataIndex: 'assetCode',
      key: 'assetCode',
      width: 164,
      minWidth: 120,
      render: (value: string) => <TableCellText value={value} />,
    },
    {
      title: '名称',
      dataIndex: 'name',
      key: 'name',
      width: 220,
      minWidth: 140,
      render: (value: string) => <TableCellText value={value} />,
    },
    {
      title: '使用人',
      dataIndex: 'holderUserId',
      key: 'holderUserId',
      width: 136,
      minWidth: 100,
      render: (value?: string) => <TableCellText value={value || '—'} />,
    },
    {
      title: '离线天数',
      dataIndex: 'offlineDays',
      key: 'offlineDays',
      width: 110,
      minWidth: 92,
      render: (days: number) => (
        <StatusTag value={days >= offlineDays ? 'warning' : 'unknown'} label={`${days} 天`} />
      ),
    },
    {
      title: '原因',
      dataIndex: 'reason',
      key: 'reason',
      width: 220,
      minWidth: 140,
      render: (value: string) => <TableCellText value={value} />,
    },
    {
      title: '月浪费租金',
      key: 'monthlyCostCents',
      width: 136,
      minWidth: 108,
      render: (_: unknown, record: { monthlyCostCents?: number | null }) => (
        <TableCellText
          value={formatMoneyCents(record.monthlyCostCents, waste?.financialRedacted)}
        />
      ),
    },
  ]

  return (
    <div className="soha-page soha-asset-page" data-testid="asset-lease-waste-page">
      <ReadFeedback query={wasteQuery} label="闲置租赁分析" />

      <div className="soha-overview-metric-grid soha-asset-waste-metrics">
        <OverviewMetricCard
          label="租入设备总数"
          value={waste?.totalLeasedAssets ?? 0}
          icon={<AnimatedIcon name="box" />}
        />
        <OverviewMetricCard
          label="闲置 / 离线数"
          value={waste?.wastedAssetCount ?? 0}
          tone={(waste?.wastedAssetCount ?? 0) > 0 ? 'warning' : 'default'}
          icon={<AnimatedIcon name="alert-triangle" />}
        />
        <OverviewMetricCard
          label="月度浪费估算"
          value={formatMoneyCents(waste?.monthlyWasteCents, waste?.financialRedacted)}
          icon={<AnimatedIcon name="calendar-clock" />}
        />
        <OverviewMetricCard
          label="年化浪费估算"
          value={formatMoneyCents(waste?.annualizedWasteCents, waste?.financialRedacted)}
          tone={(waste?.annualizedWasteCents ?? 0) > 0 ? 'danger' : 'default'}
          icon={<AnimatedIcon name="activity" />}
        />
      </div>

      <AssetAdminTable
        tableId="lease-waste"
        rowKey="assetId"
        columns={columns}
        dataSource={filteredWasteItems}
        loading={wasteQuery.isLoading}
        error={wasteQuery.error}
        hasReadData={wasteQuery.data !== undefined}
        onRetry={() => void wasteQuery.refetch()}
        localSorting
        toolbar={
          <WorkbenchListToolbar
            inline
            search={{
              value: search,
              onChange: setSearch,
              placeholder: '搜索资产编号、名称或使用人',
              ariaLabel: '搜索闲置租入设备',
            }}
            leadingExtra={
              <span className="soha-asset-threshold-control">
                <Text type="secondary">离线阈值（天）</Text>
                <InputNumber
                  min={7}
                  max={180}
                  value={offlineDays}
                  onChange={(v) => setOfflineDays(v ?? 30)}
                />
              </span>
            }
          />
        }
        toolbarSummary={`共 ${filteredWasteItems.length} 项`}
        onRefresh={() => void wasteQuery.refetch()}
        refreshing={wasteQuery.isFetching}
      />
    </div>
  )
}
