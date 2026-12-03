import { ReloadOutlined } from '@ant-design/icons'
import { useQuery } from '@tanstack/react-query'
import { Button, Skeleton, Typography } from 'antd'
import { Link } from 'react-router-dom'
import { ContextFeedback } from '@/components/context-feedback'
import { localeText, useI18n } from '@/i18n'
import { readableQueryData } from '@/utils/query-feedback'
import { isSafeInternalHref, showcaseSourceLabel } from './labels'
import { spaceMapQueries } from './queries'

const { Text } = Typography

export function SeatShowcase({
  floorId,
  seatId,
  userId,
  enabled,
}: {
  floorId: string
  seatId: string
  userId: string
  enabled: boolean
}) {
  const { localeCode } = useI18n()
  const text = (zh: string, en: string) => localeText(localeCode, zh, en)
  const query = useQuery(spaceMapQueries.showcase(userId, floorId, seatId, enabled))
  const data = query.isError ? undefined : readableQueryData(query)

  return (
    <section className="soha-space-map-showcase" aria-labelledby="space-map-showcase-title">
      <div className="soha-space-map-section-heading">
        <h3 id="space-map-showcase-title">{text('工位展示', 'Seat showcase')}</h3>
        <Button
          aria-label={text('刷新工位展示', 'Refresh seat showcase')}
          icon={<ReloadOutlined />}
          loading={query.isFetching}
          size="small"
          type="text"
          onClick={() => void query.refetch()}
        />
      </div>
      {query.isLoading ? <Skeleton active paragraph={{ rows: 3 }} title={false} /> : null}
      {query.isError ? (
        <ContextFeedback
          type="warning"
          showIcon
          title={text('展示信息暂不可用', 'Showcase unavailable')}
          description={text(
            '技能、经验和演示来源暂时无法读取，已隐藏其内容。',
            'Knowledge, experience and demo sources could not be read; their content is hidden.',
          )}
        />
      ) : null}
      {data ? (
        <>
          {data.unavailableSources.length ? (
            <ContextFeedback
              type="warning"
              showIcon
              title={text('部分来源暂不可用', 'Some sources are unavailable')}
              description={data.unavailableSources
                .map((source) => showcaseSourceLabel(source, text))
                .join(' · ')}
            />
          ) : null}
          {data.skills.length + data.experienceCards.length + data.demos.length === 0 ? (
            <Text type="secondary">
              {text('该工位暂无公开的技能、经验或演示。', 'No shared skills, experience or demos.')}
            </Text>
          ) : null}
          <ShowcaseGroup
            title={text('技能', 'Skills')}
            items={data.skills.map((item) => ({
              id: item.id,
              title: item.title,
              summary: item.summary,
            }))}
          />
          <ShowcaseGroup
            title={text('经验', 'Experience')}
            items={data.experienceCards.map((item) => ({
              id: item.id,
              title: item.title,
              summary: item.summary,
            }))}
          />
          {data.demos.length ? (
            <div className="soha-space-map-showcase-group">
              <h4>{text('演示', 'Demos')}</h4>
              <ul>
                {data.demos.map((demo) => {
                  const href = isSafeInternalHref(demo.accessUrl)
                  return (
                    <li key={demo.id}>
                      {href ? (
                        <Link to={href}>{demo.title}</Link>
                      ) : (
                        <span>{demo.title}</span>
                      )}
                    </li>
                  )
                })}
              </ul>
            </div>
          ) : null}
        </>
      ) : null}
    </section>
  )
}

function ShowcaseGroup({
  title,
  items,
}: {
  title: string
  items: Array<{ id: string; title: string; summary?: string }>
}) {
  if (!items.length) return null
  return (
    <div className="soha-space-map-showcase-group">
      <h4>{title}</h4>
      <ul>
        {items.map((item) => (
          <li key={item.id}>
            <span className="soha-space-map-showcase-title">{item.title}</span>
            {item.summary ? <span className="soha-space-map-showcase-summary">{item.summary}</span> : null}
          </li>
        ))}
      </ul>
    </div>
  )
}
