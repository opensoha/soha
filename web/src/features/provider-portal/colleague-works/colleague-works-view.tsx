import { AnimatedIcon } from '@/components/animated-icon'
import { ContextFeedback } from '@/components/context-feedback'
import { ManagementState } from '@/components/management-list'
import { ReadFeedback } from '@/components/request-feedback'
import { SplitInspector } from '@/components/split-card-drawer'
import { MetadataTag } from '@/components/status-tag'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import {
  appHostingQueries,
  hostedAppKindLabel,
  resolveSafeHostedAppUrl,
  type HostedAppKind,
  type PortalHostedAppAuthorSummary,
  type PortalHostedAppItem,
} from '@/features/app-hosting'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { useI18n } from '@/i18n'
import { queryAccessDenied, readableQueryData } from '@/utils/query-feedback'
import { ArrowLeftOutlined } from '@ant-design/icons'
import { useQuery } from '@tanstack/react-query'
import {
  Avatar,
  Button,
  Card,
  Empty,
  Pagination,
  Segmented,
  Skeleton,
  Space,
  Typography,
} from 'antd'
import { useEffect, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import '../provider-portal-pages.css'
import { formatPortalDateTime } from '../shared/formatters'
import { HostedAppIcon } from '../shared/hosted-app-icon'

const { Paragraph, Text } = Typography
const COLLEAGUE_WORKS_PAGE_SIZE = 60

type ColleagueKindFilter = 'all' | HostedAppKind

function AuthorSummaryChip({
  author,
  onSelect,
}: {
  author: PortalHostedAppAuthorSummary
  onSelect: (userId: string) => void
}) {
  const deptLabel = author.teamNames.slice(0, 2).join(' · ') || '未标注部门'
  return (
    <button
      type="button"
      className="soha-portal-author-card"
      aria-label={`查看 ${author.displayName} 的作品（${author.visibleAppCount} 个）`}
      onClick={() => onSelect(author.userId)}
    >
      <Avatar
        size={32}
        src={author.avatarUrl || undefined}
        icon={<AnimatedIcon name="identity" />}
      />
      <div className="soha-portal-author-card-body">
        <Text className="soha-portal-author-card-name" strong ellipsis title={author.displayName}>
          {author.displayName}
        </Text>
        <Text className="soha-portal-author-card-dept" type="secondary" ellipsis title={deptLabel}>
          {deptLabel}
        </Text>
      </div>
      <span className="soha-portal-author-card-count" aria-hidden="true">
        {author.visibleAppCount}
      </span>
    </button>
  )
}

function ColleagueWorkCard({
  item,
  localeCode,
  onInspect,
  onOpenAuthor,
}: {
  item: PortalHostedAppItem
  localeCode: 'zh_CN' | 'en_US'
  onInspect: (item: PortalHostedAppItem) => void
  onOpenAuthor: (userId: string) => void
}) {
  const safeUrl = resolveSafeHostedAppUrl(item.url)
  const primaryTeam = item.author.teamNames[0]
  return (
    <article className="soha-portal-work-card" onClick={() => onInspect(item)}>
      <div className="soha-portal-store-card-head">
        <HostedAppIcon id={item.id} name={item.name} kind={item.kind} size={46} />
        <div className="soha-portal-store-card-identity">
          <Text className="soha-portal-work-card-title" strong ellipsis={{ tooltip: item.name }}>
            {item.name}
          </Text>
          <div className="soha-portal-store-card-vendor">
            <button
              type="button"
              className="soha-portal-work-author-trigger"
              onClick={(event) => {
                event.stopPropagation()
                onOpenAuthor(item.author.userId)
              }}
            >
              {item.author.displayName}
            </button>
            {primaryTeam ? (
              <Text type="secondary" ellipsis className="soha-portal-store-card-team">
                · {primaryTeam}
              </Text>
            ) : null}
          </div>
        </div>
        <div className="soha-portal-store-card-cta" onClick={(event) => event.stopPropagation()}>
          {safeUrl ? (
            <Button
              className="soha-portal-store-open-btn"
              type="primary"
              shape="round"
              href={safeUrl}
              target="_blank"
              rel="noopener noreferrer"
              aria-label={`打开应用 ${item.name}`}
            >
              打开
            </Button>
          ) : (
            <Button className="soha-portal-store-open-btn" shape="round" disabled>
              链接不可用
            </Button>
          )}
        </div>
      </div>

      <Paragraph
        className="soha-portal-work-card-desc"
        ellipsis={{ rows: 2, tooltip: item.description || undefined }}
        type="secondary"
      >
        {item.description || '作者暂未填写简介'}
      </Paragraph>

      <div className="soha-portal-work-card-footer">
        <div className="soha-portal-store-card-meta">
          <MetadataTag
            tone={item.kind === 'dynamic' ? 'purple' : 'blue'}
            label={hostedAppKindLabel(item.kind, true)}
          />
          <Text type="secondary" className="soha-portal-store-card-time">
            更新于 {formatPortalDateTime(item.updatedAt, localeCode)}
          </Text>
        </div>
        <Button
          size="small"
          type="text"
          icon={<AnimatedIcon name="info" />}
          aria-label={`查看作品详情 ${item.name}`}
          onClick={(event) => {
            event.stopPropagation()
            onInspect(item)
          }}
        >
          详情
        </Button>
      </div>
    </article>
  )
}

export function ColleagueWorksView({ authorId = '' }: { authorId?: string }) {
  const navigate = useNavigate()
  const { localeCode } = useI18n()
  const permissionSnapshot = usePermissionSnapshot().data?.data
  const canOpenHeya = hasPermission(permissionSnapshot, 'observe.ai.chat')
  const canManageMyApps =
    hasPermission(permissionSnapshot, 'apphosting.apps.view') ||
    hasPermission(permissionSnapshot, 'apphosting.apps.publish')

  const [keyword, setKeyword] = useState('')
  const [kindFilter, setKindFilter] = useState<ColleagueKindFilter>('all')
  const [offset, setOffset] = useState(0)
  const [inspectedWorkId, setInspectedWorkId] = useState<string | null>(null)

  const normalizedAuthorId = authorId.trim()
  const catalogQuery = useQuery(
    appHostingQueries.portalApps({
      query: keyword.trim() || undefined,
      kind: kindFilter === 'all' ? undefined : kindFilter,
      authorUserId: normalizedAuthorId || undefined,
      limit: COLLEAGUE_WORKS_PAGE_SIZE,
      offset,
    }),
  )

  const catalog = readableQueryData(catalogQuery)
  const denied = queryAccessDenied(catalogQuery)
  const items = catalog?.items ?? []
  const authors = catalog?.authors ?? []
  const selectedAuthor = catalog?.selectedAuthor
  const hasActiveFilter = Boolean(keyword.trim() || kindFilter !== 'all')
  const total = catalog?.total ?? 0
  const currentPage = Math.floor(offset / COLLEAGUE_WORKS_PAGE_SIZE) + 1
  const inspectedWork = items.find((item) => item.id === inspectedWorkId) ?? null
  const inspectedSafeUrl = inspectedWork ? resolveSafeHostedAppUrl(inspectedWork.url) : null

  useEffect(() => {
    setOffset(0)
  }, [normalizedAuthorId])

  useEffect(() => {
    if (!catalog) return
    if (total > 0 && offset < total) return
    if (total === 0 && offset === 0) return
    const lastOffset =
      total > 0
        ? Math.floor((total - 1) / COLLEAGUE_WORKS_PAGE_SIZE) * COLLEAGUE_WORKS_PAGE_SIZE
        : 0
    setOffset(lastOffset)
  }, [catalog, offset, total])

  const openAuthorPage = (targetAuthorId: string) => {
    const trimmed = targetAuthorId.trim()
    if (!trimmed) return
    navigate(`/portal/colleague-works/authors/${encodeURIComponent(trimmed)}`)
  }

  return (
    <div className="soha-page soha-provider-portal soha-provider-portal-home is-app-shell soha-portal-colleague-works">
      <ReadFeedback query={catalogQuery} label="同事作品" />

      {!denied ? (
        <section className="soha-portal-hosted-surface">
          {normalizedAuthorId && selectedAuthor ? (
            <div className="soha-portal-selected-author-banner">
              <div className="soha-portal-selected-author-row">
                <Space size={12}>
                  <Avatar
                    size={44}
                    src={selectedAuthor.avatarUrl || undefined}
                    icon={<AnimatedIcon name="identity" />}
                  />
                  <div>
                    <Space size={8} wrap>
                      <Text strong className="soha-portal-selected-author-name">
                        {selectedAuthor.displayName}
                      </Text>
                      {selectedAuthor.teamNames.map((team) => (
                        <MetadataTag key={team} label={team} />
                      ))}
                    </Space>
                    <div>
                      <Text type="secondary">
                        当前对您开放 {selectedAuthor.visibleAppCount} 个在线作品
                      </Text>
                    </div>
                  </div>
                </Space>
                <Button
                  icon={<ArrowLeftOutlined />}
                  onClick={() => navigate('/portal/colleague-works')}
                >
                  返回全部同事作品
                </Button>
              </div>
            </div>
          ) : normalizedAuthorId ? (
            <div className="soha-portal-hosted-header">
              <Button
                icon={<ArrowLeftOutlined />}
                onClick={() => navigate('/portal/colleague-works')}
              >
                返回全部同事作品
              </Button>
            </div>
          ) : null}

          <WorkbenchListToolbar
            role="search"
            search={{
              ariaLabel: '搜索同事作品',
              placeholder: '搜索作品或发布者',
              value: keyword,
              onChange: (next) => {
                setKeyword(next)
                setOffset(0)
              },
            }}
            actions={
              <Segmented
                aria-label="作品类型筛选"
                options={[
                  { label: '全部', value: 'all' },
                  { label: '页面看板', value: 'static' },
                  { label: '交互工具', value: 'dynamic' },
                ]}
                value={kindFilter}
                onChange={(next) => {
                  setKindFilter(next as ColleagueKindFilter)
                  setOffset(0)
                }}
              />
            }
            refreshLabel="刷新同事作品"
            refreshing={catalogQuery.isFetching}
            onRefresh={() => void catalogQuery.refetch()}
          />

          {catalogQuery.isLoading && !catalog ? (
            <div
              className="soha-portal-work-grid"
              role="status"
              aria-busy="true"
              aria-label="正在加载同事作品"
            >
              {Array.from({ length: 6 }, (_, index) => (
                <Card key={index} size="small" variant="outlined">
                  <Skeleton active avatar paragraph={{ rows: 2 }} />
                </Card>
              ))}
            </div>
          ) : catalogQuery.isError && !catalog ? (
            <ManagementState
              kind="error"
              title="同事作品加载失败"
              description="暂时无法读取同事作品目录，请检查网络或稍后重试。"
              actions={
                <Button type="primary" onClick={() => void catalogQuery.refetch()}>
                  立即重试
                </Button>
              }
            />
          ) : (
            <>
              {!normalizedAuthorId && authors.length > 0 ? (
                <section aria-label="匹配的发布者" className="soha-portal-authors-section">
                  <Text strong className="soha-portal-subsection-title">
                    {keyword.trim() ? '匹配的同事主页' : '按发布者浏览'}
                  </Text>
                  <div className="soha-portal-author-strip">
                    {authors.map((author) => (
                      <AuthorSummaryChip
                        key={author.userId}
                        author={author}
                        onSelect={openAuthorPage}
                      />
                    ))}
                  </div>
                </section>
              ) : null}

              {items.length > 0 ? (
                <div className="soha-portal-work-grid">
                  {items.map((item) => (
                    <ColleagueWorkCard
                      key={item.id}
                      item={item}
                      localeCode={localeCode}
                      onInspect={(work) => setInspectedWorkId(work.id)}
                      onOpenAuthor={openAuthorPage}
                    />
                  ))}
                </div>
              ) : hasActiveFilter ? (
                <div className="soha-portal-empty">
                  <Empty
                    image={Empty.PRESENTED_IMAGE_SIMPLE}
                    description="未找到匹配的同事作品，请尝试更换作品名或同事姓名关键词"
                  >
                    <Button
                      onClick={() => {
                        setKeyword('')
                        setKindFilter('all')
                        setOffset(0)
                      }}
                    >
                      清空筛选条件
                    </Button>
                  </Empty>
                </div>
              ) : (
                <div className="soha-portal-empty soha-portal-empty-guide">
                  <Empty
                    image={Empty.PRESENTED_IMAGE_SIMPLE}
                    description={
                      normalizedAuthorId
                        ? '该同事当前没有对您开放的在线作品'
                        : '当前暂无对您开放的同事作品'
                    }
                  >
                    {!normalizedAuthorId ? (
                      <Space orientation="vertical" size={8} align="center">
                        <Text type="secondary">
                          您可以使用本地 CLI（
                          <code>soha host deploy ./dist --name &quot;季度看板&quot;</code>
                          ）或通过个人 AI 助手发布第一个内部作品。
                        </Text>
                        <Space wrap>
                          {canOpenHeya ? (
                            <Link to="/heya">
                              <Button type="primary">前往 Heya 个人助手发布</Button>
                            </Link>
                          ) : null}
                          {canManageMyApps ? (
                            <Link to="/portal/my-apps">
                              <Button>前往我的作品</Button>
                            </Link>
                          ) : null}
                        </Space>
                      </Space>
                    ) : (
                      <Button onClick={() => navigate('/portal/colleague-works')}>
                        返回全部同事作品
                      </Button>
                    )}
                  </Empty>
                </div>
              )}

              {total > COLLEAGUE_WORKS_PAGE_SIZE ? (
                <Pagination
                  align="end"
                  current={currentPage}
                  pageSize={COLLEAGUE_WORKS_PAGE_SIZE}
                  total={total}
                  showSizeChanger={false}
                  showTotal={(count) => `共 ${count} 个作品`}
                  onChange={(page) => setOffset((page - 1) * COLLEAGUE_WORKS_PAGE_SIZE)}
                />
              ) : null}
            </>
          )}
        </section>
      ) : null}

      <SplitInspector
        ariaLabel={inspectedWork ? `作品详情：${inspectedWork.name}` : '作品详情'}
        dataTestId="colleague-work-inspector"
        destroyOnHidden
        footer={
          inspectedWork ? (
            <div className="soha-portal-inspector__footer">
              {inspectedSafeUrl ? (
                <Button
                  type="primary"
                  icon={<AnimatedIcon name="external-link" />}
                  href={inspectedSafeUrl}
                  target="_blank"
                  rel="noopener noreferrer"
                >
                  打开应用
                </Button>
              ) : (
                <Button disabled icon={<AnimatedIcon name="external-link" />}>
                  链接不可用
                </Button>
              )}
            </div>
          ) : undefined
        }
        open={Boolean(inspectedWork)}
        title={inspectedWork?.name ?? '作品详情'}
        width={400}
        onClose={() => setInspectedWorkId(null)}
      >
        {inspectedWork ? (
          <div className="soha-portal-inspector">
            <div className="soha-portal-inspector__app-head">
              <HostedAppIcon
                id={inspectedWork.id}
                name={inspectedWork.name}
                kind={inspectedWork.kind}
                size={44}
              />
              <div className="soha-portal-inspector__tags">
                <MetadataTag
                  tone={inspectedWork.kind === 'dynamic' ? 'purple' : 'blue'}
                  label={hostedAppKindLabel(inspectedWork.kind, true)}
                />
              </div>
            </div>

            <Paragraph style={{ marginBottom: 0 }}>
              {inspectedWork.description || '作者暂未填写简介'}
            </Paragraph>

            <div className="soha-portal-inspector__identity">
              <Avatar
                size={36}
                src={inspectedWork.author.avatarUrl || undefined}
                icon={<AnimatedIcon name="identity" />}
              />
              <div className="soha-portal-inspector__copy">
                <button
                  type="button"
                  className="soha-portal-work-author-trigger"
                  onClick={() => {
                    const authorTarget = inspectedWork.author.userId
                    setInspectedWorkId(null)
                    openAuthorPage(authorTarget)
                  }}
                >
                  {inspectedWork.author.displayName}
                </button>
                {inspectedWork.author.teamNames.length > 0 ? (
                  <div className="soha-portal-inspector__tags">
                    {inspectedWork.author.teamNames.map((team) => (
                      <MetadataTag key={team} label={team} />
                    ))}
                  </div>
                ) : (
                  <Text type="secondary">未标注部门</Text>
                )}
              </div>
            </div>

            <div className="soha-portal-inspector__section">
              <span className="soha-portal-inspector__section-title">最近更新</span>
              <Text>{formatPortalDateTime(inspectedWork.updatedAt, localeCode)}</Text>
            </div>

            <div className="soha-portal-inspector__section">
              <span className="soha-portal-inspector__section-title">固定 HTTPS 链接</span>
              {inspectedSafeUrl ? (
                <div className="soha-portal-url-capsule">
                  <Text className="soha-portal-url" copyable>
                    {inspectedSafeUrl}
                  </Text>
                </div>
              ) : (
                <ContextFeedback
                  showIcon
                  type="warning"
                  title="链接不可用"
                  description="当前作品未提供可安全访问的 HTTPS 链接。"
                />
              )}
            </div>
          </div>
        ) : null}
      </SplitInspector>
    </div>
  )
}
