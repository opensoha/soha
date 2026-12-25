import { AdminTable } from '@/components/admin-table'
import { AnimatedIcon } from '@/components/animated-icon'
import { SplitInspector } from '@/components/split-card-drawer'
import { StatusTag } from '@/components/status-tag'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { tableColumnPresets } from '@/utils/table-columns'
import { formatDateTime } from '@/utils/time'
import { useQuery } from '@tanstack/react-query'
import type { TableProps } from 'antd'
import { Card, Descriptions, Space, Typography } from 'antd'
import { useState } from 'react'
import '../observability-pages.css'
import { observabilityEventQueries } from './queries'
import type { EventStreamEntry } from './types'

const { Text } = Typography

export function EventsPage() {
  const eventsQuery = useQuery(observabilityEventQueries.list())
  const [inspectedEvent, setInspectedEvent] = useState<EventStreamEntry | null>(null)

  const columns: TableProps<EventStreamEntry>['columns'] = [
    {
      ...tableColumnPresets.datetime,
      title: '发生时间',
      dataIndex: 'occurredAt',
      render: formatDateTime,
    },
    {
      title: '来源',
      dataIndex: 'source',
      width: 180,
      render: (value: string) => value || '-',
    },
    {
      title: '类别',
      dataIndex: 'category',
      width: 160,
      render: (value: string) => value || '-',
    },
    {
      ...tableColumnPresets.status,
      title: '严重度',
      dataIndex: 'severity',
      render: (value?: string) => <StatusTag value={value} />,
    },
    {
      title: '范围',
      dataIndex: 'namespace',
      width: 220,
      render: (value: string, record) =>
        [record.clusterId, value].filter(Boolean).join(' / ') || '-',
    },
    {
      title: '摘要',
      dataIndex: 'summary',
      ellipsis: true,
      render: (value: string) => value || '-',
    },
    {
      title: 'Payload',
      dataIndex: 'payload',
      ellipsis: true,
      render: (value: EventStreamEntry['payload']) => {
        if (!value || Object.keys(value).length === 0) return '-'
        return <Text code>{JSON.stringify(value)}</Text>
      },
    },
    {
      ...tableColumnPresets.action,
      title: '操作',
      key: 'action',
      render: (_: unknown, record) => (
        <TableRowActionMenu
          targetLabel={record.summary || record.id}
          items={[
            {
              key: 'inspect',
              label: '查看事件详情',
              icon: <AnimatedIcon name="eye" />,
              onClick: () => setInspectedEvent(record),
            },
          ]}
        />
      ),
    },
  ]

  return (
    <div className="soha-page">
      <h1 className="soha-observability-page-heading">事件流</h1>
      <AdminTable
        enableDensity
        error={eventsQuery.error}
        hasReadData={eventsQuery.data !== undefined}
        refreshing={eventsQuery.isFetching}
        onRefresh={() => eventsQuery.refetch()}
        columnSettingIconOnly
        columnSettingPlacement="header"
        shellClassName="soha-management-table-shell"
        columns={columns}
        dataSource={eventsQuery.data ?? []}
        rowKey="id"
        loading={eventsQuery.isLoading}
        pageSize={50}
        scroll={{ x: 'max-content' }}
      />
      <SplitInspector
        dataTestId="observability-event-inspector"
        destroyOnHidden
        onClose={() => setInspectedEvent(null)}
        open={Boolean(inspectedEvent)}
        title={inspectedEvent?.summary || '事件详情'}
        width={400}
      >
        {inspectedEvent ? (
          <Space orientation="vertical" size={12} style={{ width: '100%' }}>
            <Descriptions
              bordered
              column={1}
              size="small"
              items={[
                { key: 'id', label: '事件 ID', children: <Text code>{inspectedEvent.id}</Text> },
                {
                  key: 'occurredAt',
                  label: '发生时间',
                  children: formatDateTime(inspectedEvent.occurredAt),
                },
                { key: 'source', label: '来源', children: inspectedEvent.source || '-' },
                { key: 'category', label: '类别', children: inspectedEvent.category || '-' },
                {
                  key: 'severity',
                  label: '严重度',
                  children: <StatusTag value={inspectedEvent.severity} />,
                },
                {
                  key: 'scope',
                  label: '范围',
                  children:
                    [inspectedEvent.clusterId, inspectedEvent.namespace].filter(Boolean).join(' / ') ||
                    '-',
                },
                { key: 'summary', label: '摘要', children: inspectedEvent.summary || '-' },
              ]}
            />
            <Card size="small" title="Payload">
              {inspectedEvent.payload && Object.keys(inspectedEvent.payload).length > 0 ? (
                <pre className="soha-observability-json-pre">
                  {JSON.stringify(inspectedEvent.payload, null, 2)}
                </pre>
              ) : (
                <Text type="secondary">无附加 Payload</Text>
              )}
            </Card>
          </Space>
        ) : null}
      </SplitInspector>
    </div>
  )
}
