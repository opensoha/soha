import type { ReactNode } from 'react'
import { Input, Segmented, type SegmentedProps } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { localeText, useI18n } from '@/i18n'
import './compute-foundation.css'

export interface ComputeToolbarSearchConfig {
  value: string
  onChange: (value: string) => void
  onSubmit?: () => void
  placeholder?: string
  ariaLabel?: string
  className?: string
}

export interface ComputeListToolbarProps {
  search?: ComputeToolbarSearchConfig
  segments?: Omit<SegmentedProps, 'size'>
  leadingExtra?: ReactNode
  summary?: ReactNode
  batchActions?: ReactNode
  actions?: ReactNode
  inline?: boolean
  className?: string
}

/** Single-line integrated top bar replacing standalone query panels in Compute views. */
export function ComputeListToolbar({
  search,
  segments,
  leadingExtra,
  summary,
  batchActions,
  actions,
  inline = false,
  className,
}: ComputeListToolbarProps) {
  const { localeCode } = useI18n()
  const controls = (
    <>
      {search ? (
        <Input
          allowClear
          value={search.value}
          prefix={<AnimatedIcon name="search" />}
          placeholder={
            search.placeholder ?? localeText(localeCode, '搜索名称或关键字', 'Search resources')
          }
          aria-label={
            search.ariaLabel ??
            search.placeholder ??
            localeText(localeCode, '搜索名称或关键字', 'Search resources')
          }
          className={['soha-compute-toolbar__search', search.className].filter(Boolean).join(' ')}
          onChange={(event) => search.onChange(event.target.value)}
          onPressEnter={search.onSubmit}
        />
      ) : null}
      {segments ? <Segmented {...segments} /> : null}
      {leadingExtra}
    </>
  )

  if (inline) {
    return (
      <div className={['soha-compute-toolbar', 'is-inline', className].filter(Boolean).join(' ')}>
        <div className="soha-compute-toolbar__left">{controls}</div>
      </div>
    )
  }

  return (
    <div className={['soha-compute-toolbar', className].filter(Boolean).join(' ')}>
      <div className="soha-compute-toolbar__left">{controls}</div>
      {summary || batchActions || actions ? (
        <div className="soha-compute-toolbar__right">
          {batchActions}
          {summary ? <span className="soha-compute-toolbar__summary">{summary}</span> : null}
          {actions}
        </div>
      ) : null}
    </div>
  )
}
