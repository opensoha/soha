import { AdminTable } from '@/components/admin-table'
import { ManagementDataPage } from '@/components/management-data-page'
import {
  ManagementKeywordField,
  ManagementQueryActions,
  ManagementQueryPanel,
  ManagementQueryScope,
  ManagementState,
  ManagementTableToolbar,
  useManagementTextFilter,
} from '@/components/management-list'
import { StatusTag } from '@/components/status-tag'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { tableColumnPresets } from '@/utils/table-columns'
import type { MenuProps, TableColumnsType } from 'antd'
import { Space, Tabs } from 'antd'
import { useState, type ReactNode } from 'react'
import '../copilot-pages.css'

export interface ProductionRecord {
  id: string
  name?: string
  kind?: string
  status?: string
  version?: string
  updatedAt?: string
  [key: string]: unknown
}

export interface ProductionTab<T extends ProductionRecord = ProductionRecord> {
  key: string
  label: string
  records: T[]
  loading?: boolean
  error?: Error | null
  hasReadData?: boolean
  columns?: TableColumnsType<T>
  actionItems?: (record: T) => MenuProps['items']
  actions?: ReactNode
  emptyDescription: string
}

interface ProductionOperationsPageProps {
  tabs: ProductionTab[]
  actions?: ReactNode
  onRefresh: () => void
  refreshing?: boolean
  notice?: ReactNode
  feedback?: ReactNode
  children?: ReactNode
  embedded?: boolean
  activeTabKey?: string
  switcherStyle?: 'tabs' | 'scope'
}

const defaultColumns: TableColumnsType<ProductionRecord> = [
  { title: '名称 / ID', key: 'identity', render: (_, row) => row.name || row.id },
  {
    title: '类型',
    dataIndex: 'kind',
    key: 'kind',
    width: 150,
    render: (value) => String(value || '-'),
  },
  {
    title: '版本',
    dataIndex: 'version',
    key: 'version',
    width: 140,
    render: (value) => String(value || '-'),
  },
  {
    title: '状态',
    dataIndex: 'status',
    key: 'status',
    width: 130,
    render: (value) => <StatusTag value={String(value || 'unknown')} />,
  },
  {
    title: '更新时间',
    dataIndex: 'updatedAt',
    key: 'updatedAt',
    width: 190,
    render: (value) => String(value || '-'),
  },
]

function ProductionTabView({
  tab,
  actions,
  onRefresh,
  refreshing,
  scopeControl,
}: {
  tab: ProductionTab
  actions?: ReactNode
  onRefresh: () => void
  refreshing?: boolean
  scopeControl?: ReactNode
}) {
  const [keyword, setKeyword] = useState('')
  const filteredRecords = useManagementTextFilter(tab.records, keyword, (record) => [
    record.id,
    record.name,
    record.kind,
    record.version,
    record.status,
    record.fact,
    record.mode,
  ])
  const resolvedActions = tab.actions !== undefined ? tab.actions : actions

  return (
    <Space orientation="vertical" size={12} style={{ width: '100%' }}>
      <ManagementQueryPanel
        collapsible={false}
        onFinish={onRefresh}
        actions={
          <ManagementQueryActions
            disabledReset={!keyword}
            loading={refreshing}
            onReset={() => setKeyword('')}
          />
        }
      >
        {scopeControl}
        <ManagementKeywordField
          placeholder={`搜索${tab.label}名称 / ID / 状态`}
          value={keyword}
          onChange={setKeyword}
        />
      </ManagementQueryPanel>
      <AdminTable
        shellClassName="soha-management-table-shell"
        columnSettingIconOnly
        columnSettingPlacement="header"
        enableDensity
        onRefresh={onRefresh}
        refreshing={refreshing}
        tableSize="small"
        headerExtra={
          resolvedActions ? (
            <ManagementTableToolbar>{resolvedActions}</ManagementTableToolbar>
          ) : undefined
        }
        columns={[
          ...((tab.columns as TableColumnsType<ProductionRecord> | undefined) ?? defaultColumns),
          ...(tab.actionItems
            ? [
                {
                  ...tableColumnPresets.action,
                  title: '操作',
                  render: (_: unknown, record: ProductionRecord) => (
                    <TableRowActionMenu
                      ariaLabel={`更多操作 ${String(record.name || record.id)}`}
                      items={tab.actionItems?.(record)}
                    />
                  ),
                },
              ]
            : []),
        ]}
        dataSource={filteredRecords}
        loading={tab.loading}
        error={tab.error}
        hasReadData={tab.hasReadData}
        onRetry={onRefresh}
        rowKey="id"
        empty={<ManagementState title={`暂无${tab.label}`} description={tab.emptyDescription} />}
      />
    </Space>
  )
}

export function ProductionOperationsPage({
  tabs,
  actions,
  onRefresh,
  refreshing,
  notice,
  feedback,
  children,
  embedded = false,
  activeTabKey,
  switcherStyle = 'tabs',
}: ProductionOperationsPageProps) {
  const [selectedScopeKey, setSelectedScopeKey] = useState(tabs[0]?.key ?? '')
  const singleTab = activeTabKey
    ? (tabs.find((tab) => tab.key === activeTabKey) ?? tabs[0])
    : undefined
  const scopeTab =
    switcherStyle === 'scope'
      ? (tabs.find((tab) => tab.key === selectedScopeKey) ?? tabs[0])
      : undefined

  const contentNode = singleTab ? (
    <ProductionTabView
      key={singleTab.key}
      tab={singleTab}
      actions={actions}
      onRefresh={onRefresh}
      refreshing={refreshing}
    />
  ) : scopeTab ? (
    <ProductionTabView
      key={scopeTab.key}
      tab={scopeTab}
      actions={actions}
      onRefresh={onRefresh}
      refreshing={refreshing}
      scopeControl={
        tabs.length > 1 ? (
          <ManagementQueryScope
            label="视图"
            value={scopeTab.key}
            onChange={(value) => setSelectedScopeKey(String(value))}
            options={tabs.map((tab) => ({
              value: tab.key,
              label: `${tab.label} (${tab.loading || (tab.error && !tab.hasReadData) ? '—' : tab.records.length})`,
            }))}
          />
        ) : undefined
      }
    />
  ) : (
    <Tabs
      className="soha-resource-tabs"
      destroyOnHidden
      items={tabs.map((tab) => ({
        key: tab.key,
        label: `${tab.label} (${tab.loading || (tab.error && !tab.hasReadData) ? '—' : tab.records.length})`,
        children: (
          <ProductionTabView
            tab={tab}
            actions={actions}
            onRefresh={onRefresh}
            refreshing={refreshing}
          />
        ),
      }))}
    />
  )

  if (embedded) {
    return (
      <div className="soha-ai-production-capability soha-ai-production-capability--embedded">
        {notice}
        {feedback}
        {contentNode}
        {children}
      </div>
    )
  }

  return (
    <ManagementDataPage
      className="soha-ai-production-capability"
      beforeQuery={
        <>
          {notice}
          {feedback}
        </>
      }
      tableNode={contentNode}
    >
      {children ? (
        <Space orientation="vertical" size={12}>
          {children}
        </Space>
      ) : null}
    </ManagementDataPage>
  )
}
