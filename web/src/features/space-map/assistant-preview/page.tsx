import type {
  SpaceMapAssistantVisitPage,
  SpaceMapAssistantVisitScope,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { useInfiniteQuery } from '@tanstack/react-query'
import { Button, Input, Segmented, Select, Skeleton, Tag } from 'antd'
import { useEffect, useMemo, useState } from 'react'
import { AnimatedIcon } from '@/components/animated-icon'
import { ContextFeedback } from '@/components/context-feedback'
import { CursorPager } from '@/components/cursor-pager'
import { ManagementRefreshButton } from '@/components/management-list'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { localeText, useI18n } from '@/i18n'
import type { LocaleCode } from '@/i18n'
import { ApiError, claimApiErrorPresentation } from '@/services/api-error'
import { useAuthStore } from '@/stores/auth-store'
import { queryAccessDenied } from '@/utils/query-feedback'
import type { AssistantVisitOwner } from '../keys'
import { spaceMapQueries } from '../queries'
import { AssistantCanvas } from './canvas'
import { assistantName, buildVisitScene, pagePeople, recentWindow, visitorOptions } from './model'
import type { Translate } from './model'
import './assistant-preview.css'

const ORGANIZATION_PERMISSION = 'space_map.assistant_visits.view_all'
const TIME_ZONE = 'Asia/Shanghai'

type VisitFilters = {
  scope: SpaceMapAssistantVisitScope
  visitorUserId?: string
  visitorQuery?: string
}

type WindowChoice = { days: number; from?: string; until?: string }

function counter(count: number, text: Translate) {
  return text(`${count} 次`, `${count} ${count === 1 ? 'visit' : 'visits'}`)
}

function visitFormatter(locale: LocaleCode) {
  return new Intl.DateTimeFormat(locale === 'zh_CN' ? 'zh-CN' : 'en-GB', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hourCycle: 'h23',
    timeZone: TIME_ZONE,
  })
}

function shortDateFormatter(locale: LocaleCode) {
  return new Intl.DateTimeFormat(locale === 'zh_CN' ? 'zh-CN' : 'en-GB', {
    month: '2-digit',
    day: '2-digit',
    timeZone: TIME_ZONE,
  })
}

function VisitTime({ at, formatter }: { at: string; formatter: Intl.DateTimeFormat }) {
  return (
    <time dateTime={at} title={at}>
      {formatter.format(new Date(at))}
    </time>
  )
}

function VisitorList({
  first,
  filters,
  search,
  onSearchChange,
  onSearchSubmit,
  onSelect,
  name,
  text,
}: {
  first: SpaceMapAssistantVisitPage
  filters: VisitFilters
  search: string
  onSearchChange: (next: string) => void
  onSearchSubmit: () => void
  onSelect: (id?: string) => void
  name: (id: string) => string
  text: Translate
}) {
  const options = visitorOptions(first, Boolean(filters.visitorQuery))
  return (
    <section
      className="soha-assistant-visitors"
      aria-label={text('选择发起方', 'Select an initiator')}
    >
      <div className="soha-assistant-panel-head soha-assistant-visitors__head">
        <div className="soha-assistant-visitors__title">
          <h2>{text('发起方', 'Initiators')}</h2>
          <span>{options.length}</span>
        </div>
        <Input
          className="soha-assistant-search"
          aria-label={text('搜索发起方', 'Search initiators')}
          placeholder={text('搜索发起方姓名或用户名', 'Search initiators')}
          prefix={<AnimatedIcon name="search" />}
          value={search}
          maxLength={100}
          allowClear
          onChange={(event) => onSearchChange(event.target.value)}
          onPressEnter={onSearchSubmit}
        />
      </div>
      <ul className="soha-assistant-visitor-list">
        <li>
          <button
            type="button"
            className="soha-assistant-visitor"
            aria-pressed={!filters.visitorUserId && !filters.visitorQuery}
            onClick={() => onSelect()}
          >
            {text('全部发起方', 'All initiators')}
          </button>
        </li>
        {options.map((person) => (
          <li key={person.userId}>
            <button
              type="button"
              className="soha-assistant-visitor"
              aria-pressed={filters.visitorUserId === person.userId}
              onClick={() => onSelect(person.userId)}
            >
              {name(person.userId)}
            </button>
          </li>
        ))}
      </ul>
    </section>
  )
}

function VisitPair({ from, to, text }: { from: string; to: string; text: Translate }) {
  return (
    <span className="soha-assistant-visit-pair">
      {from}
      <span className="soha-assistant-visit-arrow" role="img" aria-label={text('访问', 'visited')}>
        <AnimatedIcon name="arrow-right" />
      </span>
      {to}
    </span>
  )
}

function VisitLedger({
  filters,
  pages,
  locale,
  name,
  text,
  paging,
  hasNextPage,
  nextPageError,
  requestNextPage,
}: {
  filters: VisitFilters
  pages: SpaceMapAssistantVisitPage[]
  locale: LocaleCode
  name: (id: string) => string
  text: Translate
  paging: boolean
  hasNextPage: boolean
  nextPageError: boolean
  requestNextPage: () => Promise<number | undefined>
}) {
  const [current, setCurrent] = useState(0)
  const first = pages[0]
  const index = Math.min(current, pages.length - 1)
  const { records } = pages[index]
  const visitorId = filters.scope === 'self' ? first.viewerUserId : filters.visitorUserId
  const formatter = visitFormatter(locale)
  const visitCount = first.directions.reduce((count, edge) => count + edge.count, 0)

  async function next() {
    if (index < pages.length - 1) setCurrent(index + 1)
    else {
      const nextIndex = await requestNextPage()
      if (nextIndex !== undefined) setCurrent(nextIndex)
    }
  }

  return (
    <aside className="soha-assistant-ledger" aria-label={text('访问记录', 'Visit records')}>
      <div className="soha-assistant-panel-head">
        <h2>{text('访问记录', 'Visit records')}</h2>
      </div>
      <div className="soha-assistant-ledger-intro" aria-live="polite" aria-atomic="true">
        <h3>{visitorId ? name(visitorId) : text('组织发起方', 'Organization initiators')}</h3>
        {first.directions.length > 0 && (
          <p>
            {first.graphTruncated
              ? text(
                  `显示 ${first.directions.length} 个访问方向`,
                  `${first.directions.length} directions shown`,
                )
              : text(
                  `共 ${counter(visitCount, text)} · ${first.directions.length} 个访问方向`,
                  `${counter(visitCount, text)} · ${first.directions.length} ${first.directions.length === 1 ? 'direction' : 'directions'}`,
                )}
          </p>
        )}
      </div>
      {first.directions.length > 0 && (
        <section className="soha-assistant-ledger-section">
          <h4>{visitorId ? text('到访对象', 'Recipients') : text('按方向汇总', 'By direction')}</h4>
          <ul className="soha-assistant-recipients">
            {first.directions.map((edge) => (
              <li key={JSON.stringify([edge.visitorUserId, edge.recipientUserId])}>
                {visitorId ? (
                  <span>{name(edge.recipientUserId)}</span>
                ) : (
                  <VisitPair
                    from={name(edge.visitorUserId)}
                    to={name(edge.recipientUserId)}
                    text={text}
                  />
                )}
                <small>{counter(edge.count, text)}</small>
              </li>
            ))}
          </ul>
        </section>
      )}
      {records.length > 0 ? (
        <section className="soha-assistant-ledger-section soha-assistant-visit-log">
          <div className="soha-assistant-log-heading">
            <h4>{text('时间明细', 'Visit log')}</h4>
            <small>UTC+08:00</small>
          </div>
          <ol>
            {records.map((visit) => (
              <li key={JSON.stringify([visit.kind, visit.id])}>
                <VisitPair
                  from={name(visit.visitorUserId)}
                  to={name(visit.recipientUserId)}
                  text={text}
                />
                <div className="soha-assistant-record-meta">
                  <VisitTime at={visit.visitedAt} formatter={formatter} />
                  <span>
                    {visit.kind === 'inquiry'
                      ? text('询问', 'Inquiry')
                      : text('委托', 'Delegation')}
                  </span>
                </div>
              </li>
            ))}
          </ol>
          {nextPageError && (
            <ContextFeedback
              type="warning"
              title={text('下一页暂时无法读取。', 'The next page is temporarily unavailable.')}
            />
          )}
          <CursorPager
            pageNumber={index + 1}
            hasPrev={index > 0}
            hasNext={index < pages.length - 1 || hasNextPage}
            loading={paging}
            ariaLabel={text('访问记录分页', 'Visit record pagination')}
            prevLabel={text('上一页', 'Previous')}
            nextLabel={text('下一页', 'Next')}
            pageLabel={text(`第 ${index + 1} 页`, `Page ${index + 1}`)}
            onPrev={() => setCurrent(index - 1)}
            onNext={() => void next()}
          />
        </section>
      ) : (
        <p className="soha-assistant-empty">
          {text('这个时间段暂无发起的访问。', 'No visits were initiated in this window.')}
        </p>
      )}
    </aside>
  )
}

function AssistantVisitsWorkspace({
  owner,
  canRequestOrganization,
  locale,
  text,
}: {
  owner: AssistantVisitOwner
  canRequestOrganization: boolean
  locale: LocaleCode
  text: Translate
}) {
  const [filters, setFilters] = useState<VisitFilters>({ scope: 'self' })
  const [windowChoice, setWindowChoice] = useState<WindowChoice>({ days: 7 })
  const [search, setSearch] = useState('')
  const input = { ...filters, from: windowChoice.from, until: windowChoice.until }
  const query = useInfiniteQuery(spaceMapQueries.assistantVisits(owner, input))
  const denied = queryAccessDenied(query)
  const pages =
    !denied && (!query.isError || query.isFetchNextPageError) ? query.data?.pages : undefined
  const first = pages?.[0]
  const people = useMemo(() => pagePeople(pages ?? []), [pages])
  const directions = first?.directions
  const scene = useMemo(() => (directions ? buildVisitScene(directions) : undefined), [directions])
  const formatter = useMemo(() => visitFormatter(locale), [locale])
  const shortFormatter = useMemo(() => shortDateFormatter(locale), [locale])
  const isOrganization = filters.scope === 'organization'
  const canSwitchScope = canRequestOrganization && first?.canViewOrganization === true
  const sceneKey = JSON.stringify(scene?.directions)

  useEffect(() => claimApiErrorPresentation(query.error), [query.error])

  function selectVisitor(id?: string) {
    if (!isOrganization || !canRequestOrganization || !first?.canViewOrganization) return
    setSearch('')
    setFilters({ scope: 'organization', visitorUserId: id })
  }

  function name(id: string) {
    const person = people.get(id)
    if (!person && id === owner.userId) return text('我的助手', 'My assistant')
    return assistantName(person, text)
  }

  let failureTitle: string | undefined
  if (denied) {
    failureTitle =
      query.error instanceof ApiError && query.error.status === 401
        ? text('请重新登录后查看访问记录。', 'Sign in again to view visit records.')
        : text(
            '当前账号无权查看该范围的访问记录。',
            'This account cannot access visit records in this scope.',
          )
  } else if (query.isError && !first) {
    failureTitle =
      query.error instanceof ApiError && query.error.status === 503
        ? text('助手互访服务暂时不可用。', 'Assistant visits are temporarily unavailable.')
        : text('无法读取助手互访记录。', 'Could not load assistant visits.')
  }

  return (
    <div
      className="soha-assistant-workspace"
      data-scope={first ? filters.scope : undefined}
      data-state={first ? 'ready' : 'empty'}
    >
      {first && isOrganization && first.canViewOrganization && (
        <VisitorList
          first={first}
          filters={filters}
          search={search}
          name={name}
          text={text}
          onSearchChange={(next) => {
            setSearch(next)
            if (!next.trim() && filters.visitorQuery) {
              setFilters({ scope: 'organization' })
            }
          }}
          onSearchSubmit={() =>
            setFilters({ scope: 'organization', visitorQuery: search.trim() || undefined })
          }
          onSelect={selectVisitor}
        />
      )}
      <section
        className="soha-assistant-graph"
        aria-label={text('通信路由拓扑图', '2D communication topology')}
      >
        <div className="soha-assistant-panel-head soha-assistant-graph__head">
          <div className="soha-assistant-range">
            <Select
              aria-label={text('时间范围', 'Date range')}
              className="soha-assistant-range-select"
              value={windowChoice.days}
              options={[
                { value: 1, label: text('最近 24 小时', 'Last 24 hours') },
                { value: 7, label: text('最近 7 天', 'Last 7 days') },
                { value: 30, label: text('最近 30 天', 'Last 30 days') },
              ]}
              onChange={(days) =>
                setWindowChoice(days === 7 ? { days } : { days, ...recentWindow(days) })
              }
            />
            {first && (
              <div
                className="soha-assistant-window"
                aria-label={text('查询起止时间', 'Query window')}
                title={`${formatter.format(new Date(first.from))} – ${formatter.format(new Date(first.until))} UTC+08:00`}
              >
                <span>{shortFormatter.format(new Date(first.from))}</span>
                <span>–</span>
                <span>{shortFormatter.format(new Date(first.until))}</span>
              </div>
            )}
          </div>
          <div className="soha-assistant-scope">
            {canSwitchScope ? (
              <Segmented<SpaceMapAssistantVisitScope>
                aria-label={text('访问视角', 'Visit scope')}
                value={filters.scope}
                options={[
                  { value: 'self', label: text('我的发起', 'My outgoing') },
                  { value: 'organization', label: text('组织访问', 'Organization') },
                ]}
                onChange={(next) => {
                  setSearch('')
                  setFilters({ scope: next })
                }}
              />
            ) : (
              <Tag color={isOrganization ? 'blue' : 'default'}>
                {isOrganization
                  ? text('组织访问', 'Organization visits')
                  : text('我的发起', 'My outgoing')}
              </Tag>
            )}
            <ManagementRefreshButton
              aria-label={text('刷新访问记录', 'Refresh visit records')}
              tooltip={text('刷新访问记录', 'Refresh visit records')}
              loading={query.isFetching}
              onClick={() => void query.refetch()}
            />
          </div>
        </div>
        {query.isPending ? (
          <div
            className="soha-assistant-canvas-state"
            role="status"
            aria-label={text('正在读取访问记录', 'Loading visit records')}
          >
            <Skeleton active />
          </div>
        ) : failureTitle ? (
          <div className="soha-assistant-canvas-state">
            <ContextFeedback
              type={denied ? 'warning' : 'error'}
              title={failureTitle}
              action={
                denied ? undefined : (
                  <Button onClick={() => void query.refetch()}>{text('重试', 'Retry')}</Button>
                )
              }
            />
          </div>
        ) : first && scene ? (
          <>
            {first.graphTruncated && (
              <p className="soha-assistant-graph-note">
                {text(
                  '此范围的访问方向超过图表上限。按发起方筛选可查看更完整的方向和计数。',
                  'This scope exceeds the direction limit. Filter by initiator for a more complete set of directions and counts.',
                )}
              </p>
            )}
            {scene.nodeCapped && (
              <p className="soha-assistant-graph-note">
                {text(
                  '拓扑图显示部分参与者。返回的方向和计数均列于访问记录。',
                  'The topology shows a subset of participants. All returned directions and counts appear in Visit records.',
                )}
              </p>
            )}
            {scene.nodes.length ? (
              <AssistantCanvas
                key={sceneKey}
                graph={scene}
                selectedId={isOrganization ? filters.visitorUserId : first.viewerUserId}
                name={name}
                text={text}
                onSelect={isOrganization && first.canViewOrganization ? selectVisitor : undefined}
              />
            ) : (
              <div className="soha-assistant-canvas soha-assistant-canvas-notice-empty">
                <p>
                  {text(
                    '这个时间段暂无访问关系。',
                    'There are no visit directions in this window.',
                  )}
                </p>
              </div>
            )}
          </>
        ) : null}
      </section>
      {first && pages && (
        <VisitLedger
          key={JSON.stringify(input)}
          filters={filters}
          locale={locale}
          pages={pages}
          name={name}
          text={text}
          paging={query.isFetchingNextPage}
          hasNextPage={query.hasNextPage}
          nextPageError={query.isFetchNextPageError}
          requestNextPage={async () => {
            const result = await query.fetchNextPage({ cancelRefetch: false })
            return !result.isError && result.data ? result.data.pages.length - 1 : undefined
          }}
        />
      )}
    </div>
  )
}

export function SpaceAssistantPreviewPage() {
  const { localeCode } = useI18n()
  const text: Translate = (zh, en) => localeText(localeCode, zh, en)
  const user = useAuthStore((state) => state.user)
  const authenticated = useAuthStore((state) => Boolean(state.accessToken))
  const sessionGeneration = useAuthStore((state) => state.sessionGeneration)
  const permissionQuery = usePermissionSnapshot()
  const snapshot = permissionQuery.isError ? undefined : permissionQuery.data?.data
  const canRequestOrganization = hasPermission(snapshot, ORGANIZATION_PERMISSION)
  const canRequestSelf = hasPermission(snapshot, 'observe.ai.chat')
  const canOpen = !!(
    authenticated &&
    user?.userId &&
    hasPermission(snapshot, 'identity.portal.view') &&
    (canRequestSelf || canRequestOrganization)
  )
  const authority = JSON.stringify([
    user?.roles?.slice().sort(),
    canRequestSelf,
    canRequestOrganization,
  ])

  return (
    <div className="soha-page soha-floating-split-page soha-assistant-preview" data-ui>
      {canOpen && user ? (
        <AssistantVisitsWorkspace
          key={JSON.stringify([user.userId, sessionGeneration, authority])}
          owner={{ userId: user.userId, sessionGeneration, authority }}
          canRequestOrganization={canRequestOrganization}
          locale={localeCode}
          text={text}
        />
      ) : permissionQuery.isPending && authenticated ? (
        <div
          className="soha-assistant-loading"
          role="status"
          aria-label={text('正在读取权限', 'Checking permissions')}
        >
          <Skeleton active />
        </div>
      ) : (
        <ContextFeedback
          type="warning"
          title={text(
            '当前无法访问个人助手互访记录。',
            'Assistant visit records are unavailable to this session.',
          )}
        />
      )}
    </div>
  )
}
