import { useEffect, useMemo, useState } from 'react'
import { App, Badge, Button, Modal, Popover, Space, Tag, Tabs, Tooltip, Typography } from 'antd'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { AnimatedIcon } from '@/components/animated-icon'
import { HeaderActionButton } from '@/components/header-action-button'
import { ManagementState } from '@/components/management-list'
import { MarkdownContent, markdownToPlainText } from '@/components/markdown-content'
import { useAuthStore } from '@/stores/auth-store'
import { localeText, useI18n } from '@/i18n'
import type { LocaleCode } from '@/i18n'
import { formatDateTime } from '@/utils/time'
import { markAnnouncementRead } from './api'
import { announcementKeys } from './keys'
import type { AnnouncementInboxItem } from './types'
import { useAnnouncementInbox } from './use-inbox'

export type { AnnouncementInboxItem } from './types'

const { Paragraph, Text, Title } = Typography

export const announcementInboxQueryKey = announcementKeys.inboxRoot

function levelTag(level: string, localeCode: LocaleCode) {
  const normalized = String(level || '').toLowerCase()
  if (normalized === 'critical') {
    return <Tag color="red">{localeText(localeCode, '严重', 'Critical')}</Tag>
  }
  if (normalized === 'warning') {
    return <Tag color="gold">{localeText(localeCode, '警告', 'Warning')}</Tag>
  }
  return <Tag color="blue">{localeText(localeCode, '信息', 'Info')}</Tag>
}

function formatAnnouncementTime(item: AnnouncementInboxItem) {
  return formatDateTime(item.publishedAt || item.updatedAt || item.createdAt)
}

function AnnouncementList({
  items,
  onRead,
  onPreview,
  readingID,
  localeCode,
}: {
  items: AnnouncementInboxItem[]
  onRead: (id: string) => void
  onPreview: (item: AnnouncementInboxItem) => void
  readingID?: string | null
  localeCode: LocaleCode
}) {
  if (items.length === 0) {
    return (
      <ManagementState
        bordered={false}
        compact
        title={localeText(localeCode, '暂无公告', 'No announcements')}
        description={localeText(
          localeCode,
          '当前没有需要处理的公告。',
          'There are no announcements requiring attention.',
        )}
      />
    )
  }

  return (
    <div className="soha-announcement-center-list" role="list">
      {items.map((item) => (
        <div className="soha-announcement-center-item" key={item.id} role="listitem">
          <div className="soha-announcement-center-item__body">
            <Space size={8} wrap>
              <Button type="link" className="soha-system-linklike" onClick={() => onPreview(item)}>
                {item.title}
              </Button>
              {item.sticky ? (
                <Tag color="purple">{localeText(localeCode, '置顶', 'Pinned')}</Tag>
              ) : null}
              {levelTag(item.level, localeCode)}
            </Space>
            <Space orientation="vertical" size={4} style={{ width: '100%' }}>
              <Paragraph
                style={{ marginBottom: 0 }}
                ellipsis={{
                  rows: 2,
                  expandable: true,
                  symbol: localeText(localeCode, '展开', 'Expand'),
                }}
              >
                {markdownToPlainText(item.content)}
              </Paragraph>
              <Text type="secondary">{formatAnnouncementTime(item)}</Text>
            </Space>
          </div>
          <div className="soha-announcement-center-item__actions">
            <Button size="small" type="link" onClick={() => onPreview(item)}>
              {localeText(localeCode, '查看', 'View')}
            </Button>
            {item.isRead ? (
              <Text type="secondary">
                {item.readAt
                  ? `${localeText(localeCode, '已读', 'Read')} ${formatDateTime(item.readAt)}`
                  : localeText(localeCode, '已读', 'Read')}
              </Text>
            ) : (
              <Button
                size="small"
                type="link"
                loading={readingID === item.id}
                onClick={() => onRead(item.id)}
              >
                {localeText(localeCode, '标记已读', 'Mark as read')}
              </Button>
            )}
          </div>
        </div>
      ))}
    </div>
  )
}

export function AnnouncementBell({ compact = false }: { compact?: boolean } = {}) {
  const signedIn = useAuthStore((state) => state.isAuthenticated())
  const session = useAuthStore((state) => state.sessionGeneration)
  return signedIn ? <SessionAnnouncementBell key={session} compact={compact} /> : null
}

function SessionAnnouncementBell({ compact = false }: { compact?: boolean }) {
  const { localeCode } = useI18n()
  const { message } = App.useApp()
  const queryClient = useQueryClient()
  const inboxQuery = useAnnouncementInbox(10, true)
  const [modalID, setModalID] = useState<string | null>(null)
  const [autoOpenedID, setAutoOpenedID] = useState<string | null>(null)

  const items = inboxQuery.data?.data.items ?? []
  const modalItem = items.find((item) => item.id === modalID) ?? null
  const unreadCount = inboxQuery.data?.data.unreadCount ?? 0
  const unreadItems = useMemo(() => items.filter((item) => !item.isRead), [items])
  const topUnread = unreadItems.find((item) => item.audience !== 'personal')
  const personal = unreadItems.find((item) => item.audience === 'personal')
  const personalID = personal?.id
  const personalTitle = personal?.title
  const announcementOpening = modalItem !== null || (!!topUnread && autoOpenedID !== topUnread.id)

  useEffect(() => {
    if (!personalID || !personalTitle || announcementOpening) return
    const key = 'personal-notice-' + personalID
    void message.info({ content: personalTitle, key })
    return () => message.destroy(key)
  }, [announcementOpening, message, personalID, personalTitle])

  useEffect(() => {
    if (!topUnread) return
    if (autoOpenedID === topUnread.id) return
    setModalID(topUnread.id)
    setAutoOpenedID(topUnread.id)
  }, [autoOpenedID, topUnread])

  const markReadMutation = useMutation({
    mutationFn: markAnnouncementRead,
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: announcementInboxQueryKey })
      void message.success(
        localeText(localeCode, '公告已标记为已读', 'Announcement marked as read'),
      )
    },
    onError: (err: Error) => void message.error(err.message),
  })

  const handleMarkRead = async (announcementID: string) => {
    try {
      await markReadMutation.mutateAsync(announcementID)
      setModalID((current) => (current === announcementID ? null : current))
    } catch {
      // onError already reports the failure via message.error
    }
  }

  const triggerLabel =
    unreadCount > 0
      ? localeCode === 'zh_CN'
        ? `公告中心，${unreadCount} 条未读`
        : `Announcements, ${unreadCount} unread`
      : localeText(localeCode, '公告中心', 'Announcements')

  const triggerButton = (
    <HeaderActionButton
      ariaLabel={triggerLabel}
      className={
        compact
          ? 'soha-header-bell soha-dual-rail__wb-btn is-util soha-icon-trigger'
          : 'soha-header-bell'
      }
      icon={
        <Badge count={unreadCount} size="small" overflowCount={99}>
          <AnimatedIcon name="bell" />
        </Badge>
      }
    />
  )

  return (
    <>
      <Popover
        placement={compact ? 'rightBottom' : 'bottomRight'}
        trigger="click"
        content={
          <div style={{ width: 420, maxWidth: 'min(92vw, 420px)' }}>
            <div
              style={{
                display: 'flex',
                justifyContent: 'space-between',
                alignItems: 'center',
                marginBottom: 12,
              }}
            >
              <Title level={5} style={{ margin: 0 }}>
                {localeText(localeCode, '公告中心', 'Announcements')}
              </Title>
              <Text type="secondary">
                {localeCode === 'zh_CN' ? `${unreadCount} 条未读` : `${unreadCount} unread`}
              </Text>
            </div>
            <Tabs
              size="small"
              defaultActiveKey={unreadCount > 0 ? 'unread' : 'all'}
              items={[
                {
                  key: 'unread',
                  label: `${localeText(localeCode, '未读', 'Unread')} (${unreadCount})`,
                  children: (
                    <AnnouncementList
                      items={unreadItems}
                      localeCode={localeCode}
                      onRead={handleMarkRead}
                      onPreview={(item) => setModalID(item.id)}
                      readingID={markReadMutation.variables as string | null}
                    />
                  ),
                },
                {
                  key: 'all',
                  label: `${localeText(localeCode, '全部', 'All')} (${items.length})`,
                  children: (
                    <AnnouncementList
                      items={items}
                      localeCode={localeCode}
                      onRead={handleMarkRead}
                      onPreview={(item) => setModalID(item.id)}
                      readingID={markReadMutation.variables as string | null}
                    />
                  ),
                },
              ]}
            />
          </div>
        }
      >
        {compact ? (
          <Tooltip placement="right" title={triggerLabel}>
            {triggerButton}
          </Tooltip>
        ) : (
          triggerButton
        )}
      </Popover>

      <Modal
        open={Boolean(modalItem)}
        title={modalItem?.title || localeText(localeCode, '公告', 'Announcement')}
        width={600}
        onCancel={() => setModalID(null)}
        footer={[
          <Button key="close" onClick={() => setModalID(null)}>
            {localeText(localeCode, '稍后查看', 'Later')}
          </Button>,
          <Button
            key="read"
            type="primary"
            loading={markReadMutation.isPending}
            onClick={() => {
              if (modalItem) void handleMarkRead(modalItem.id)
            }}
          >
            {localeText(localeCode, '已读', 'Mark as read')}
          </Button>,
        ]}
        destroyOnHidden
      >
        {modalItem ? (
          <Space orientation="vertical" size={12} style={{ width: '100%' }}>
            <Space size={8} wrap>
              {modalItem.sticky ? (
                <Tag color="purple">{localeText(localeCode, '置顶', 'Pinned')}</Tag>
              ) : null}
              {levelTag(modalItem.level, localeCode)}
              <Text type="secondary">{formatAnnouncementTime(modalItem)}</Text>
            </Space>
            <MarkdownContent content={modalItem.content} />
          </Space>
        ) : null}
      </Modal>
    </>
  )
}
