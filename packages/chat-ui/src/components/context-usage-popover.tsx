import { useState, type ReactNode, type RefObject } from 'react'
import { Popover } from '@base-ui/react/popover'
import { Tabs } from '@base-ui/react/tabs'
import { useChatHost, useChatStrings } from '../host-context'
import { CheckIcon, CopyIcon } from '../icons'
import { formatTokenCount, summarizeModelContextUsage } from '../policy'
import type { ChatContextSummaryRow } from '../types'

export function MessageBackgroundPopover({ metadata }: { metadata?: Record<string, unknown> }) {
  const host = useChatHost()
  const [copiedId, setCopiedId] = useState<string | null>(null)
  const value = metadata?.contextSnapshot ?? metadata?.contextEnvelope
  if (!value || typeof value !== 'object' || Array.isArray(value)) return null

  const snapshot = value as Record<string, unknown>
  const citations = Array.isArray(snapshot.citations)
    ? snapshot.citations
        .slice(0, 20)
        .filter(
          (citation): citation is Record<string, unknown> =>
            Boolean(citation) && typeof citation === 'object' && !Array.isArray(citation),
        )
    : []
  const usage = snapshot.budgetUsage
  const tokens =
    usage && typeof usage === 'object' && 'evidenceTokens' in usage
      ? (usage as Record<string, unknown>).evidenceTokens
      : undefined
  const truncations = Array.isArray(snapshot.truncations)
    ? snapshot.truncations.filter((entry): entry is string => typeof entry === 'string').slice(0, 5)
    : []
  const readString = (raw: unknown) => (typeof raw === 'string' ? raw.slice(0, 512) : '')

  const copyUri = async (id: string, uri: string) => {
    try {
      if (host.copyText) {
        await host.copyText(uri)
      } else {
        await navigator.clipboard.writeText(uri)
      }
      setCopiedId(id)
      window.setTimeout(() => setCopiedId((prev) => (prev === id ? null : prev)), 1400)
    } catch {
      setCopiedId(null)
    }
  }

  return (
    <Popover.Root modal={false}>
      <Popover.Trigger className="soha-chat-bg-trigger" type="button">
        实际背景与来源
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Positioner align="start" side="top" sideOffset={8}>
          <Popover.Popup className="soha-chat-bg-popover soha-chat-popover soha-chat-glass">
            <div className="soha-chat-popover-title">实际背景与来源</div>
            <div className="soha-chat-bg-list">
              {citations.length ? (
                citations.map((citation, index) => {
                  const id = readString(citation.id) || String(index)
                  const uri = readString(citation.uri) || readString(citation.id)
                  const version = readString(citation.documentVersionId)
                  return (
                    <div className="soha-chat-bg-citation" key={id}>
                      <div className="soha-chat-bg-citation-title">
                        {readString(citation.documentTitle) || '已授权资料'}
                        {version ? ` · 版本 ${version}` : ''}
                      </div>
                      {uri ? (
                        <div className="soha-chat-bg-citation-uri">
                          <code>{uri}</code>
                          <button
                            aria-label={`复制来源 ${uri}`}
                            className="soha-chat-icon-btn"
                            onClick={() => void copyUri(id, uri)}
                            type="button"
                          >
                            {copiedId === id ? <CheckIcon size={12} /> : <CopyIcon size={12} />}
                          </button>
                        </div>
                      ) : null}
                    </div>
                  )
                })
              ) : (
                <p className="soha-chat-popover-muted">本条消息没有已保存的引用来源。</p>
              )}
              {typeof tokens === 'number' && Number.isFinite(tokens) && tokens >= 0 ? (
                <p className="soha-chat-popover-muted tabular-nums">
                  证据用量估算 {tokens} tokens，仅含背景资料。
                </p>
              ) : null}
              {truncations.length ? (
                <p className="soha-chat-popover-muted">
                  资料裁剪：
                  {truncations
                    .map((entry) =>
                      entry === 'memory_unavailable'
                        ? '长期记忆暂不可用，本次对话不使用无法读取的记忆'
                        : entry.slice(0, 512),
                    )
                    .join('；')}
                </p>
              ) : null}
            </div>
          </Popover.Popup>
        </Popover.Positioner>
      </Popover.Portal>
    </Popover.Root>
  )
}

export function ContextUsagePopover({
  usageValue,
  metadata,
  contextSummary,
  usedContextSummary,
  contextSource,
  escapeFocusRef,
  open: controlledOpen,
  onOpenChange,
}: {
  usageValue?: unknown
  metadata?: Record<string, unknown>
  contextSummary?: readonly ChatContextSummaryRow[]
  usedContextSummary?: readonly ChatContextSummaryRow[]
  contextSource?: ReactNode
  escapeFocusRef?: RefObject<HTMLTextAreaElement>
  open?: boolean
  onOpenChange?: (open: boolean) => void
}) {
  const strings = useChatStrings()
  const [internalOpen, setInternalOpen] = useState(false)
  const [closedByEscape, setClosedByEscape] = useState(false)
  const open = controlledOpen ?? internalOpen
  const setOpen = (next: boolean) => {
    setInternalOpen(next)
    onOpenChange?.(next)
  }
  const summary = summarizeModelContextUsage(usageValue)
  const count = (value: number | undefined) =>
    value === undefined
      ? '未知'
      : `${summary.estimated ? '估算 ' : ''}${formatTokenCount(value)} tokens`

  const radius = 5.5
  const circumference = 2 * Math.PI * radius
  const dashOffset =
    summary.percent === undefined ? circumference : circumference * (1 - summary.percent / 100)
  const hasTabs = Boolean(contextSummary || usedContextSummary)

  return (
    <Popover.Root
      modal={false}
      onOpenChange={(next, details) => {
        setClosedByEscape(!next && details.reason === 'escape-key')
        setOpen(next)
      }}
      open={open}
    >
      <Popover.Trigger
        aria-expanded={open}
        aria-label="上下文用量与背景来源"
        className={`soha-chat-context-trigger${summary.percent === undefined ? ' is-unknown' : ''}`}
        title={summary.label}
        type="button"
      >
        <svg aria-hidden="true" className="soha-chat-context-ring" viewBox="0 0 16 16">
          <circle
            className="ring-track"
            cx="8"
            cy="8"
            fill="none"
            r={radius}
            strokeDasharray={summary.percent === undefined ? '2 2' : undefined}
            strokeWidth="1.8"
          />
          {summary.percent !== undefined ? (
            <circle
              className="ring-fill"
              cx="8"
              cy="8"
              fill="none"
              r={radius}
              strokeDasharray={circumference}
              strokeDashoffset={dashOffset}
              strokeLinecap="round"
              strokeWidth="1.8"
              transform="rotate(-90 8 8)"
            />
          ) : null}
        </svg>
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Positioner align="end" side="top" sideOffset={10}>
          <Popover.Popup
            className="soha-chat-context-usage soha-ai-workbench__context-popover soha-chat-popover soha-chat-glass"
            finalFocus={closedByEscape ? escapeFocusRef : undefined}
          >
            <div className="soha-chat-popover-title">{strings.contextUsageTitle}</div>
            <strong className="tabular-nums">{summary.label}</strong>
            {summary.input !== undefined && summary.capacity ? (
              <progress
                aria-label={`${summary.estimated ? '估算' : ''}输入占模型窗口`}
                max={summary.capacity}
                value={Math.min(summary.input, summary.capacity)}
              />
            ) : null}
            <dl className="tabular-nums">
              <div>
                <dt>本次模型</dt>
                <dd>{summary.model ?? '未记录'}</dd>
              </div>
              <div>
                <dt>输入用量</dt>
                <dd>{count(summary.input)}</dd>
              </div>
              <div>
                <dt>输出用量</dt>
                <dd>{count(summary.output)}</dd>
              </div>
              <div>
                <dt>模型窗口</dt>
                <dd>
                  {summary.capacity
                    ? `${formatTokenCount(summary.capacity)} tokens · 路由配置`
                    : '容量未配置'}
                </dd>
              </div>
              <div>
                <dt>计量来源</dt>
                <dd>
                  {summary.estimated
                    ? '按输入与输出估算'
                    : summary.measured
                      ? '模型上游回报'
                      : '尚无用量回报'}
                </dd>
              </div>
            </dl>
            <p className="soha-chat-popover-muted">
              最近一次模型调用，包含系统提示、历史、背景与工具定义，不是当前草稿的预测用量。
            </p>
            {hasTabs ? (
              <div className="soha-chat-context-tabs">
                <div className="soha-chat-popover-subtitle">{strings.backgroundAndSources}</div>
                <Tabs.Root defaultValue="next">
                  <Tabs.List className="soha-chat-inline-tablist">
                    <Tabs.Tab className="soha-chat-inline-tab" value="next">
                      {strings.nextSendLabel}
                    </Tabs.Tab>
                    <Tabs.Tab className="soha-chat-inline-tab" value="used">
                      {strings.recentUsedLabel}
                    </Tabs.Tab>
                  </Tabs.List>
                  <Tabs.Panel className="soha-chat-inline-tab-panel" value="next">
                    <ContextSummaryRows items={contextSummary} />
                  </Tabs.Panel>
                  <Tabs.Panel className="soha-chat-inline-tab-panel" value="used">
                    {usedContextSummary?.length ? (
                      <ContextSummaryRows items={usedContextSummary} />
                    ) : (
                      <p className="soha-chat-popover-muted">{strings.noBackgroundSnapshot}</p>
                    )}
                  </Tabs.Panel>
                </Tabs.Root>
                {contextSource}
              </div>
            ) : null}
            {metadata ? <MessageBackgroundPopover metadata={metadata} /> : null}
          </Popover.Popup>
        </Popover.Positioner>
      </Popover.Portal>
    </Popover.Root>
  )
}

function ContextSummaryRows({ items }: { items?: readonly ChatContextSummaryRow[] }) {
  if (!items?.length) {
    return <p className="soha-chat-popover-muted">仅包含当前对话消息。</p>
  }
  return (
    <dl className="soha-chat-context-rows">
      {items.map((item) => (
        <div key={`${item.label}:${item.value}`}>
          <dt>{item.label}</dt>
          <dd>{item.value}</dd>
        </div>
      ))}
    </dl>
  )
}

export function TaskUsageDetails({ value }: { value: unknown }) {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return null
  const usage = value as Record<string, unknown>
  const total =
    typeof usage.totalTokens === 'number' &&
    Number.isSafeInteger(usage.totalTokens) &&
    usage.totalTokens >= 0
      ? usage.totalTokens
      : undefined
  if (total === undefined) return null
  const limit =
    typeof usage.taskTokenLimit === 'number' &&
    Number.isSafeInteger(usage.taskTokenLimit) &&
    usage.taskTokenLimit >= 0
      ? usage.taskTokenLimit
      : undefined
  return (
    <details className="soha-chat-task-usage tabular-nums">
      <summary>任务用量</summary>
      <p>
        累计消耗：{usage.estimatedTokens ? '估算 ' : ''}
        {formatTokenCount(total)} tokens
      </p>
      {limit ? <p>任务预算：{formatTokenCount(limit)} tokens</p> : null}
      <p>多次模型调用的累计输入与输出，不代表上下文窗口占用。</p>
    </details>
  )
}
