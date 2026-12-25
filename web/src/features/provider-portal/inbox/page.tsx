import { AnimatedIcon } from '@/components/animated-icon'
import { ContextFeedback } from '@/components/context-feedback'
import { ManagementRefreshButton } from '@/components/management-list'
import { ReadFeedback, requestErrorMessage } from '@/components/request-feedback'
import { SplitInspector } from '@/components/split-card-drawer'
import { useOperationMutation } from '@/components/use-operation-mutation'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { localeText, useI18n } from '@/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { queryAccessDenied, readableQueryData } from '@/utils/query-feedback'
import { formatDateTime } from '@/utils/time'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, Grid, Input, Segmented, Spin } from 'antd'
import { useState, type KeyboardEvent } from 'react'
import { providerPortalKeys } from '../keys'
import { providerPortalMutations } from '../mutations'
import '../provider-portal-pages.css'
import { providerPortalQueries } from '../queries'
import type { PortalInboxCategory, PortalInboxItem, PortalInboxView } from '../shared/types'
import { InboxDetailPanel } from './inbox-detail-panel'
import { inboxCategories, inboxCategoryKeys, inboxPriorities, inboxStatuses } from './inbox-labels'

const inboxLimit = 200

function moveQueueFocus(event: KeyboardEvent<HTMLButtonElement>, index: number, length: number) {
  const positions: Partial<Record<string, number>> = {
    ArrowDown: Math.min(index + 1, length - 1),
    ArrowUp: Math.max(index - 1, 0),
    Home: 0,
    End: length - 1,
  }
  const next = positions[event.key]
  if (next === undefined) return
  event.preventDefault()
  event.currentTarget.closest('ul')?.querySelectorAll('button').item(next)?.focus()
}

export function PortalInboxPage() {
  const { localeCode } = useI18n()
  const text = (zh: string, en: string) => localeText(localeCode, zh, en)
  const queryClient = useQueryClient()
  const wide = Boolean(Grid.useBreakpoint().lg)
  const permissionQuery = usePermissionSnapshot()
  const permission = readableQueryData(permissionQuery)?.data
  const canRead = hasPermission(permission, 'identity.portal.view')
  const userId = useAuthStore((state) => state.user?.userId)
  const [view, setView] = useState<PortalInboxView>('actionable')
  const [category, setCategory] = useState<PortalInboxCategory>()
  const [search, setSearch] = useState('')
  const [query, setQuery] = useState('')
  const [selectedId, setSelectedId] = useState<string>()
  const [focusedId, setFocusedId] = useState<string>()
  const inbox = useQuery(
    providerPortalQueries.inbox({ view, category, query, limit: inboxLimit }, canRead),
  )
  const decision = useOperationMutation(providerPortalMutations.decideInboxItem(queryClient), {
    label: ['处理待办', 'Resolve inbox item'],
    target: (variables) => variables.title,
    receipt: (result) => ({
      message: result.message || text(...inboxStatuses[result.status]),
    }),
  })

  const denied = queryAccessDenied(inbox)
  const data = canRead ? readableQueryData(inbox) : undefined
  const items = data?.items ?? []
  const selected = items.find((item) => item.id === selectedId) ?? (wide ? items[0] : undefined)
  const tabStop = items.some((item) => item.id === focusedId)
    ? focusedId
    : (selected?.id ?? items[0]?.id)
  const refreshLabel = text('刷新收件箱', 'Refresh inbox')
  const refresh = () =>
    void queryClient.invalidateQueries({ queryKey: providerPortalKeys.inboxAll() })
  const feedback =
    decision.variables &&
    (decision.error ? (
      <ContextFeedback
        type={decision.outcomeUnknown ? 'warning' : 'error'}
        title={`${decision.variables.title} · ${
          decision.outcomeUnknown
            ? text('处理结果待核对', 'Decision outcome unconfirmed')
            : text('处理失败', 'Decision failed')
        }`}
        description={requestErrorMessage(decision.error, localeCode)}
      />
    ) : decision.data ? (
      <div className="soha-inbox-receipt" role="status">
        <strong>{text(...inboxStatuses[decision.data.status])}</strong>
        <span>{decision.variables.title}</span>
        {decision.data.message ? <span>{decision.data.message}</span> : null}
      </div>
    ) : null)

  function select(item: PortalInboxItem) {
    setFocusedId(item.id)
    setSelectedId(item.id)
  }

  const decidedStatus =
    selected?.status === 'pending' && decision.data?.id === selected.id
      ? decision.data.status
      : undefined
  const detail = selected && (
    <InboxDetailPanel
      key={selected.id}
      blocked={decision.blocked || inbox.isError}
      item={decidedStatus ? { ...selected, status: decidedStatus } : selected}
      ownRequest={view === 'submitted' || Boolean(userId && selected.requesterId === userId)}
      pendingDecision={
        decision.isPending && decision.variables?.itemId === selected.id
          ? decision.variables.input.decision
          : undefined
      }
      onDecision={(input) =>
        decision.mutate({
          itemId: selected.id,
          category: selected.category,
          title: selected.title,
          input,
        })
      }
    />
  )

  return (
    <div className="soha-page soha-floating-split-page soha-provider-portal soha-provider-portal-inbox is-app-shell">
      <ReadFeedback query={permissionQuery} label={text('门户权限', 'Portal permissions')} />
      <ReadFeedback query={inbox} label={text('待办收件箱', 'Inbox')} canRead={canRead} />
      {!canRead && permissionQuery.isPending ? (
        <div className="soha-inbox-state soha-inbox-state--card" role="status">
          <Spin size="small" /> {text('正在检查门户权限', 'Checking portal permissions')}
        </div>
      ) : !canRead && !queryAccessDenied(permissionQuery) ? (
        <ContextFeedback
          type={permissionQuery.isError ? 'error' : 'warning'}
          title={
            permissionQuery.isError
              ? text('门户权限读取失败', 'Could not read portal permissions')
              : text('没有查看待办收件箱的权限', 'You do not have access to the inbox')
          }
          description={requestErrorMessage(permissionQuery.error, localeCode) || undefined}
        />
      ) : null}

      {canRead && !denied ? (
        <>
          {inbox.isError ? (
            <ContextFeedback
              type="error"
              title={
                data
                  ? text(
                      '收件箱刷新失败，当前显示上次读取的内容',
                      'Refresh failed. Showing the last loaded results.',
                    )
                  : text('收件箱读取失败', 'Could not load the inbox')
              }
              description={requestErrorMessage(inbox.error, localeCode)}
              action={
                <Button size="small" onClick={refresh}>
                  {text('重试', 'Retry')}
                </Button>
              }
            />
          ) : null}
          {data?.degradedSources.length ? (
            <ContextFeedback
              type="warning"
              title={text('部分来源暂不可用', 'Some sources are temporarily unavailable')}
              description={
                <ul className="soha-inbox-degraded">
                  {data.degradedSources.map(({ category: source, reason }) => (
                    <li key={source}>
                      <strong>{text(...inboxCategories[source].label)}</strong> {reason}
                    </li>
                  ))}
                </ul>
              }
            />
          ) : null}
          {decision.feedback}
          {wide || !selected ? feedback : null}

          {data || !inbox.isError ? (
            <div className={`soha-inbox-workspace${wide ? ' is-split' : ''}`}>
              <section
                className="soha-inbox-queue"
                aria-label={text('待办收件箱', 'Inbox')}
                aria-busy={inbox.isFetching}
              >
                <div className="soha-inbox-queue__controls">
                  <div className="soha-inbox-queue__top">
                    <Segmented<PortalInboxView>
                      aria-label={text('待办视图', 'Inbox view')}
                      className="soha-inbox-views"
                      value={view}
                      options={[
                        { value: 'actionable', label: text('待我处理', 'To review') },
                        { value: 'submitted', label: text('我发起的', 'My requests') },
                        { value: 'all', label: text('全部', 'All') },
                      ]}
                      onChange={(value) => {
                        setView(value)
                        setSelectedId(undefined)
                      }}
                    />
                    <div className="soha-inbox-queue__top-meta">
                      {data ? (
                        <span
                          className="soha-inbox-queue__count"
                          title={
                            items.length === inboxLimit
                              ? text(
                                  '已达到列表上限，可按来源或关键词缩小范围。',
                                  'List limit reached. Narrow by source or keyword.',
                                )
                              : undefined
                          }
                        >
                          {items.length === inboxLimit
                            ? text(`前 ${inboxLimit}`, `First ${inboxLimit}`)
                            : text(`${items.length} 项`, `${items.length}`)}
                        </span>
                      ) : null}
                      <ManagementRefreshButton
                        aria-label={refreshLabel}
                        loading={inbox.isFetching}
                        tooltip={refreshLabel}
                        onClick={refresh}
                      />
                    </div>
                  </div>

                  <div className="soha-inbox-queue__search">
                    <Input
                      allowClear
                      aria-label={text('搜索待办', 'Search inbox')}
                      placeholder={text('搜索待办', 'Search inbox')}
                      prefix={<AnimatedIcon name="search" />}
                      value={search}
                      onChange={(event) => {
                        const next = event.target.value
                        setSearch(next)
                        if (!next.trim() && query) {
                          setQuery('')
                          setSelectedId(undefined)
                        }
                      }}
                      onPressEnter={() => {
                        setQuery(search.trim())
                        setSelectedId(undefined)
                      }}
                    />
                  </div>

                  <div
                    className="soha-inbox-filters"
                    role="group"
                    aria-label={text('待办来源', 'Inbox sources')}
                  >
                    {([undefined, ...inboxCategoryKeys] as const).map((filter) => {
                      const fullLabel = filter
                        ? text(...inboxCategories[filter].label)
                        : text('全部', 'All')
                      const shortLabel = filter
                        ? text(...inboxCategories[filter].shortLabel)
                        : text('全部', 'All')
                      const count =
                        data?.counts[filter ? inboxCategories[filter].count : 'totalActionable']
                      return (
                        <button
                          key={filter ?? 'all'}
                          type="button"
                          title={fullLabel}
                          aria-label={count !== undefined ? `${fullLabel} ${count}` : fullLabel}
                          aria-pressed={category === filter}
                          className="soha-inbox-filter"
                          onClick={() => {
                            setCategory(filter)
                            if (category !== filter) setSelectedId(undefined)
                          }}
                        >
                          <span>{shortLabel}</span>
                          {count !== undefined ? (
                            <span
                              aria-label={text(`${count} 项待处理`, `${count} to review`)}
                              title={text('待处理数', 'Actionable count')}
                              className="soha-inbox-filter__count"
                            >
                              {count}
                            </span>
                          ) : null}
                        </button>
                      )
                    })}
                  </div>
                </div>

                <div className="soha-inbox-queue__body">
                  {inbox.isPending ? (
                    <div className="soha-inbox-state" role="status">
                      <Spin size="small" />
                      <span>{text('正在读取待办', 'Loading inbox')}</span>
                    </div>
                  ) : !items.length ? (
                    <div className="soha-inbox-state" role="status">
                      {data?.degradedSources.length
                        ? text(
                            '可用来源中没有符合条件的事项。',
                            'No matching items from the available sources.',
                          )
                        : query || category
                          ? text('没有符合条件的事项。', 'No items match these filters.')
                          : view === 'actionable'
                            ? text('当前没有需要你处理的事项。', 'You have no items to review.')
                            : text('当前没有待办记录。', 'There is no inbox activity yet.')}
                    </div>
                  ) : (
                    <ul className="soha-inbox-queue__rows">
                      {items.map((item, index) => (
                        <li key={item.id}>
                          <button
                            type="button"
                            className="soha-inbox-row"
                            data-priority={item.status === 'pending' ? item.priority : undefined}
                            data-status={item.status}
                            aria-pressed={wide ? selected?.id === item.id : undefined}
                            aria-haspopup={wide ? undefined : 'dialog'}
                            tabIndex={item.id === tabStop ? 0 : -1}
                            onFocus={() => setFocusedId(item.id)}
                            onClick={() => select(item)}
                            onKeyDown={(event) => moveQueueFocus(event, index, items.length)}
                          >
                            <span className="soha-inbox-row__line">
                              <strong title={item.title}>{item.title}</strong>
                              <time dateTime={item.createdAt}>
                                {formatDateTime(item.createdAt)}
                              </time>
                            </span>
                            <span className="soha-inbox-row__line">
                              <span className="soha-inbox-row__meta">
                                {text(...inboxCategories[item.category].label)}
                                {item.requesterName ? ` · ${item.requesterName}` : ''}
                              </span>
                              <span
                                className="soha-inbox-row__state"
                                data-priority={item.priority}
                                data-status={item.status}
                              >
                                {item.status === 'pending' && item.priority !== 'normal'
                                  ? text(...inboxPriorities[item.priority])
                                  : text(...inboxStatuses[item.status])}
                              </span>
                            </span>
                          </button>
                        </li>
                      ))}
                    </ul>
                  )}
                </div>
              </section>

              {wide ? (
                <div className="soha-inbox-inspector">
                  {detail ?? (
                    <div className="soha-inbox-state soha-inbox-state--detail">
                      <AnimatedIcon name="inbox" />
                      <span>{text('选择事项查看详情', 'Select an item to inspect')}</span>
                    </div>
                  )}
                </div>
              ) : (
                <SplitInspector
                  ariaLabel={text('事项详情', 'Inbox item details')}
                  dataTestId="inbox-item-inspector"
                  destroyOnHidden
                  open={Boolean(selected)}
                  title={text('事项详情', 'Inbox item details')}
                  width={400}
                  onClose={() => setSelectedId(undefined)}
                >
                  {feedback}
                  {detail}
                </SplitInspector>
              )}
            </div>
          ) : null}
        </>
      ) : null}
    </div>
  )
}
