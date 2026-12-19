import type { ReactNode } from 'react'
import { Input, Segmented, type SegmentedProps } from 'antd'
import { AnimatedIcon } from './animated-icon'
import { ManagementRefreshButton } from './management-list'
import { localeText, useI18n } from '@/i18n'
import './workbench-list-toolbar.css'

export interface WorkbenchToolbarSearchConfig {
  value: string
  onChange: (value: string) => void
  onSubmit?: () => void
  placeholder?: string
  ariaLabel?: string
  className?: string
}

export interface WorkbenchListToolbarProps {
  search?: WorkbenchToolbarSearchConfig
  segments?: Omit<SegmentedProps, 'size'>
  leadingExtra?: ReactNode
  summary?: ReactNode
  batchActions?: ReactNode
  actions?: ReactNode
  onRefresh?: () => void
  refreshing?: boolean
  refreshLabel?: string
  inline?: boolean
  className?: string
  role?: string
  ariaLabel?: string
}

/** Shared single-line top toolbar unifying search, segments, and right-side icon actions across workbenches. */
export function WorkbenchListToolbar({
  search,
  segments,
  leadingExtra,
  summary,
  batchActions,
  actions,
  onRefresh,
  refreshing = false,
  refreshLabel,
  inline = false,
  className,
  role,
  ariaLabel,
}: WorkbenchListToolbarProps) {
  const { localeCode } = useI18n()
  const resolvedPlaceholder =
    search?.placeholder ?? localeText(localeCode, '搜索名称或关键字', 'Search resources')
  const resolvedRefreshLabel = refreshLabel ?? localeText(localeCode, '刷新列表', 'Refresh')

  const controls = (
    <>
      {search ? (
        <Input
          allowClear
          value={search.value}
          prefix={<AnimatedIcon name="search" />}
          placeholder={resolvedPlaceholder}
          aria-label={search.ariaLabel ?? resolvedPlaceholder}
          className={['soha-workbench-toolbar__search', search.className].filter(Boolean).join(' ')}
          onChange={(event) => search.onChange(event.target.value)}
          onPressEnter={search.onSubmit}
        />
      ) : null}
      {segments ? <Segmented {...segments} /> : null}
      {leadingExtra}
    </>
  )

  const hasRight = Boolean(summary || batchActions || actions || onRefresh)

  if (inline) {
    return (
      <div
        role={role}
        aria-label={ariaLabel}
        className={['soha-workbench-toolbar', 'is-inline', className].filter(Boolean).join(' ')}
      >
        <div className="soha-workbench-toolbar__left">{controls}</div>
      </div>
    )
  }

  return (
    <div
      role={role}
      aria-label={ariaLabel}
      className={['soha-workbench-toolbar', className].filter(Boolean).join(' ')}
    >
      <div className="soha-workbench-toolbar__left">{controls}</div>
      {hasRight ? (
        <div className="soha-workbench-toolbar__right">
          {batchActions}
          {summary ? <span className="soha-workbench-toolbar__summary">{summary}</span> : null}
          {actions}
          {onRefresh ? (
            <ManagementRefreshButton
              aria-label={resolvedRefreshLabel}
              loading={refreshing}
              tooltip={resolvedRefreshLabel}
              onClick={onRefresh}
            />
          ) : null}
        </div>
      ) : null}
    </div>
  )
}
