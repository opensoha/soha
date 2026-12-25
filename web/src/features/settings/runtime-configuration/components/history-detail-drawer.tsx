import { ReadFeedback } from '@/components/request-feedback'
import { SplitInspector } from '@/components/split-card-drawer'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { readableQueryData } from '@/utils/query-feedback'
import { formatDateTime } from '@/utils/time'
import { AnimatedIcon } from '@/components/animated-icon'
import { useQuery } from '@tanstack/react-query'
import type { TableColumnsType } from 'antd'
import { Button, Card, Descriptions, Space, Typography } from 'antd'
import { SettingsAdminTable } from '../../shared/components'
import { runtimeConfigurationQueries } from '../queries'
import type { RuntimeConfigItem, RuntimeConfigRevision } from '../types'

const { Text } = Typography

function displayValue(value: unknown, sensitive: boolean) {
  if (sensitive) return '********'
  if (value === undefined) return '-'
  if (Array.isArray(value)) return value.join(', ')
  return String(value)
}

export function RuntimeConfigurationHistoryDrawer({
  applicationId,
  canRollback,
  items,
  onClose,
  onRollback,
  open,
  revision,
  rollingBack,
}: {
  applicationId?: string
  canRollback: boolean
  items: RuntimeConfigItem[]
  onClose: () => void
  onRollback: (revision: RuntimeConfigRevision) => void
  open: boolean
  revision: RuntimeConfigRevision | null
  rollingBack: boolean
}) {
  const applicationQuery = useQuery({
    ...runtimeConfigurationQueries.application(applicationId),
    enabled: open && Boolean(applicationId),
  })
  const application = open ? readableQueryData(applicationQuery) : undefined
  const itemByKey = new Map(items.map((item) => [item.key, item]))
  const columns: TableColumnsType<RuntimeConfigRevision['changes'][number]> = [
    { title: '配置键', dataIndex: 'key', width: 280 },
    {
      title: '操作',
      dataIndex: 'reset',
      key: 'operation',
      width: 100,
      render: (_, change) => (
        <MetadataTag
          label={change.reset ? '移除覆盖' : '设置值'}
          tone={change.reset ? 'orange' : 'blue'}
        />
      ),
    },
    {
      title: '目标值',
      key: 'value',
      render: (_, change) => (
        <Text code>
          {displayValue(change.value, itemByKey.get(change.key)?.sensitive === true)}
        </Text>
      ),
    },
  ]

  return (
    <SplitInspector
      destroyOnHidden
      width={400}
      defaultWide
      dataTestId="settings-runtime-config-history-inspector"
      ariaLabel={revision ? `配置版本 v${revision.version}` : '配置版本'}
      open={open}
      title={revision ? `配置版本 v${revision.version}` : '配置版本'}
      extra={
        revision && canRollback ? (
          <Button
            danger
            icon={<AnimatedIcon name="rotate-ccw" />}
            loading={rollingBack}
            onClick={() => onRollback(revision)}
          >
            回滚到此版本
          </Button>
        ) : null
      }
      onClose={onClose}
    >
      {revision ? (
        <Space orientation="vertical" size={16} style={{ width: '100%' }}>
          {applicationId ? (
            <div className="soha-runtime-config-application">
              <Space wrap>
                <Text strong>应用记录</Text>
                <Text code>{applicationId}</Text>
                <Button
                  aria-label="刷新配置应用记录"
                  size="small"
                  icon={<AnimatedIcon name="refresh-cw" />}
                  loading={applicationQuery.isFetching}
                  onClick={() => void applicationQuery.refetch()}
                />
              </Space>
              <ReadFeedback query={applicationQuery} label="配置应用记录" canRead={open} />
              {application ? (
                <Space orientation="vertical">
                  <StatusTag value={application.status} label={application.status} />
                  {application.error ? <Text type="danger">{application.error}</Text> : null}
                  <Text type="secondary">更新于 {formatDateTime(application.updatedAt)}</Text>
                </Space>
              ) : null}
            </div>
          ) : null}
          <Descriptions
            bordered
            column={1}
            size="small"
            items={[
              { key: 'status', label: '状态', children: <StatusTag value={revision.status} /> },
              { key: 'actor', label: '操作者', children: revision.actor || '-' },
              { key: 'createdAt', label: '创建时间', children: formatDateTime(revision.createdAt) },
              { key: 'reason', label: '变更原因', children: revision.reason || '-' },
              {
                key: 'rollback',
                label: '回滚来源',
                children: revision.rollbackOfRevisionId || '-',
              },
            ]}
          />
          <Card
            size="small"
            className="soha-management-panel-card soha-management-panel-card--table"
            title="结构化变更"
          >
            <SettingsAdminTable
              columns={columns}
              dataSource={revision.changes}
              enableColumnSelection={false}
              pagination={false}
              rowKey="key"
            />
          </Card>
        </Space>
      ) : null}
    </SplitInspector>
  )
}
