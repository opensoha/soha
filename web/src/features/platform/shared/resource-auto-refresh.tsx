import { useRef, useState, type ComponentRef, type KeyboardEvent } from 'react'
import { Badge, Button, Popover, Segmented, Switch, Tooltip, Typography } from 'antd'
import type { KubernetesResourceStreamStatus } from './resource-stream'
import { formatStatusLabel } from '@/i18n/status'

const { Text } = Typography

const badgeStatusByStreamStatus = {
  idle: 'default',
  connecting: 'processing',
  live: 'success',
  reconnecting: 'processing',
  polling: 'error',
  degraded: 'error',
} as const

interface ResourceAutoRefreshPopoverProps {
  disabled?: boolean
  paused?: boolean
  enabled: boolean
  onEnabledChange: (enabled: boolean) => void
  intervalSeconds: number
  onIntervalChange: (seconds: number) => void
  streamStatus?: KubernetesResourceStreamStatus
  lastEventAt?: string
  refreshing?: boolean
  refreshFailed?: boolean
  localeCode: 'zh_CN' | 'en_US'
}

export function ResourceAutoRefreshPopover({
  disabled = false,
  paused = false,
  enabled,
  onEnabledChange,
  intervalSeconds,
  onIntervalChange,
  streamStatus,
  lastEventAt,
  refreshing = false,
  refreshFailed = false,
  localeCode,
}: ResourceAutoRefreshPopoverProps) {
  const [isOpen, setOpen] = useState(false)
  const open = isOpen && !disabled
  const trigger = useRef<ComponentRef<typeof Button>>(null)
  const refreshSwitch = useRef<HTMLButtonElement>(null)
  const zh = localeCode === 'zh_CN'
  const streamLive = streamStatus === 'live'
  const polling = enabled && !paused && !disabled
  const eventDate = lastEventAt ? new Date(lastEventAt) : null
  const eventTime =
    eventDate && !Number.isNaN(eventDate.getTime())
      ? new Intl.DateTimeFormat(zh ? 'zh-CN' : 'en-US', {
          hour: '2-digit',
          minute: '2-digit',
          second: '2-digit',
          hour12: false,
        }).format(eventDate)
      : null

  const readLabel = refreshing
    ? zh
      ? '刷新中'
      : 'Refreshing'
    : refreshFailed
      ? zh
        ? '刷新失败'
        : 'Refresh failed'
      : streamLive
        ? zh
          ? '实时流已连接'
          : 'Live stream'
        : polling
          ? zh
            ? `每 ${intervalSeconds} 秒自动刷新`
            : `Auto-refresh every ${intervalSeconds}s`
          : zh
            ? '自动刷新已暂停'
            : 'Auto-refresh paused'

  const fallbackStatus = paused && !streamLive && (zh ? '页面在后台' : 'Page is in the background')
  const statusLabel = streamStatus && formatStatusLabel(streamStatus, localeCode)
  const streamLabel = statusLabel && (eventTime ? `${statusLabel} (${eventTime})` : statusLabel)
  const summary = [readLabel, fallbackStatus, streamLabel].filter(Boolean).join(' · ')
  const buttonLabel = `${zh ? '自动刷新设置' : 'Auto-refresh settings'}：${summary}`

  const state = refreshing
    ? 'refreshing'
    : refreshFailed
      ? 'failed'
      : streamLive || polling
        ? 'live'
        : 'paused'
  const badgeStatus =
    state === 'refreshing'
      ? 'warning'
      : state === 'failed'
        ? 'error'
        : streamStatus && streamStatus !== 'idle'
          ? badgeStatusByStreamStatus[streamStatus]
          : polling
            ? 'success'
            : 'default'

  const handleEscape = (event: KeyboardEvent<HTMLElement>) => {
    if (event.key !== 'Escape' || !open) return
    event.stopPropagation()
    setOpen(false)
    trigger.current?.focus()
  }

  const content = (
    <div className="soha-auto-refresh-popover" onKeyDown={handleEscape}>
      <div className="soha-auto-refresh-popover__status">
        <Badge status={badgeStatus} />
        <Text type="secondary" style={{ fontSize: 12 }}>
          {summary}
        </Text>
      </div>
      <div className="soha-auto-refresh-popover__row">
        <Text style={{ fontSize: 12 }}>{zh ? '自动刷新' : 'Auto-refresh'}</Text>
        <Switch
          size="small"
          ref={refreshSwitch}
          aria-label={zh ? '自动刷新' : 'Auto-refresh'}
          checked={enabled}
          disabled={disabled || streamLive}
          onChange={onEnabledChange}
        />
      </div>
      <div className="soha-auto-refresh-popover__row">
        <Text style={{ fontSize: 12 }}>{zh ? '刷新间隔' : 'Interval'}</Text>
        <Segmented
          size="small"
          aria-label={zh ? '刷新间隔' : 'Refresh interval'}
          value={intervalSeconds}
          disabled={disabled || streamLive || !enabled}
          onChange={(val) => onIntervalChange(Number(val))}
          options={[
            { value: 5, label: '5s' },
            { value: 15, label: '15s' },
            { value: 30, label: '30s' },
          ]}
        />
      </div>
    </div>
  )

  return (
    <Popover
      trigger="click"
      placement="bottomRight"
      open={open}
      onOpenChange={setOpen}
      afterOpenChange={(visible) => {
        if (visible) refreshSwitch.current?.focus()
      }}
      content={content}
    >
      <Tooltip title={open ? null : summary} styles={{ root: { pointerEvents: 'none' } }}>
        <Button
          type="text"
          size="small"
          ref={trigger}
          disabled={disabled}
          aria-label={buttonLabel}
          aria-expanded={open}
          data-refresh-state={state}
          className="soha-auto-refresh-trigger"
          onKeyDown={handleEscape}
        >
          <Badge status={badgeStatus} aria-hidden />
        </Button>
      </Tooltip>
    </Popover>
  )
}
