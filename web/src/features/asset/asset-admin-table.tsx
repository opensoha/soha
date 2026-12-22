import { useState, type ComponentProps, type ReactNode } from 'react'
import { AdminTable } from '@/components/admin-table'
import {
  ManagementDensityButton,
  ManagementRefreshButton,
  ManagementTableToolbar,
} from '@/components/management-list'
import { localeText, useI18n } from '@/i18n'
import { useAuthStore } from '@/stores/auth-store'
import './asset.css'

type AdminTableProps = ComponentProps<typeof AdminTable>

export type AssetAdminTableProps = Omit<
  AdminTableProps,
  | 'columnSettingIconOnly'
  | 'columnSettingPlacement'
  | 'paginationSummary'
  | 'shellClassName'
  | 'tableSize'
  | 'toolbarActions'
  | 'toolbarExtra'
  | 'columnLayoutKey'
> & {
  tableId: string
  actions?: ReactNode
  primaryActions?: ReactNode
  toolbarSummary?: ReactNode
  enableDensity?: boolean
  paginationSummary?: AdminTableProps['paginationSummary']
  refreshing?: boolean
  showColumnSettings?: boolean
  showRefresh?: boolean
  shellClassName?: string
  toolbarExtra?: ReactNode
  onRefresh?: () => void
}

function classNames(...items: Array<string | false | null | undefined>) {
  return items.filter(Boolean).join(' ')
}

export function AssetAdminTable({
  tableId,
  actions,
  autoFitColumns = true,
  className,
  enableDensity = true,
  onRefresh,
  pagination,
  paginationSummary,
  primaryActions,
  refreshing,
  shellClassName,
  showColumnSettings = true,
  showRefresh,
  title,
  toolbarExtra,
  toolbarSummary,
  viewportScroll = true,
  ...tableProps
}: AssetAdminTableProps) {
  const { localeCode } = useI18n()
  const userId = useAuthStore((state) => state.user?.userId)
  const [tableSize, setTableSize] = useState<NonNullable<AdminTableProps['tableSize']>>('small')

  const resolvedShowRefresh = showRefresh ?? Boolean(onRefresh)
  const resolvedPaginationSummary =
    paginationSummary ??
    ((total: number, range: [number, number]) =>
      total <= 0
        ? localeText(localeCode, '当前 0 / 0 条', '0 of 0')
        : localeText(
            localeCode,
            `当前 ${range[0]}-${range[1]} / ${total} 条`,
            `${range[0]}-${range[1]} of ${total}`,
          ))

  const hasUtilities = Boolean(
    toolbarSummary || toolbarExtra || actions || enableDensity || (resolvedShowRefresh && onRefresh),
  )

  const tableControls = hasUtilities ? (
    <ManagementTableToolbar>
      {toolbarSummary ? (
        <span className="soha-asset-toolbar__summary">{toolbarSummary}</span>
      ) : null}
      {toolbarExtra}
      {actions}
      {enableDensity ? (
        <ManagementDensityButton
          aria-label={localeText(localeCode, '切换表格密度', 'Toggle table density')}
          size="small"
          tooltip={
            tableSize === 'small'
              ? localeText(localeCode, '切换为宽松密度', 'Switch to relaxed density')
              : localeText(localeCode, '切换为紧凑密度', 'Switch to compact density')
          }
          onClick={() => setTableSize((current) => (current === 'small' ? 'middle' : 'small'))}
        />
      ) : null}
      {resolvedShowRefresh && onRefresh ? (
        <ManagementRefreshButton
          aria-label={localeText(localeCode, '刷新列表', 'Refresh list')}
          loading={refreshing}
          size="small"
          tooltip={localeText(localeCode, '刷新', 'Refresh')}
          onClick={onRefresh}
        />
      ) : null}
    </ManagementTableToolbar>
  ) : undefined

  return (
    <AdminTable
      {...tableProps}
      autoFitColumns={autoFitColumns}
      className={classNames('soha-asset-table', className)}
      columnLayoutKey={`asset:${tableId}:${userId || 'session'}:${localeCode}`}
      columnSettingIconOnly
      columnSettingPlacement={showColumnSettings ? (title ? 'header' : 'toolbar') : 'hidden'}
      pagination={pagination}
      paginationSummary={pagination === false ? undefined : resolvedPaginationSummary}
      shellClassName={classNames(
        'soha-management-table-shell',
        'soha-asset-table-shell',
        shellClassName,
      )}
      tableSize={tableSize}
      title={title}
      toolbarActions={primaryActions}
      toolbarExtra={tableControls}
      viewportScroll={viewportScroll}
    />
  )
}
