import { AdminTable } from '@/components/admin-table'
import { AnimatedIcon } from '@/components/animated-icon'
import { ManagementIconButton, ManagementState } from '@/components/management-list'
import { ReadFeedback } from '@/components/request-feedback'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import {
  appHostingQueries,
  hostedAppKindLabel,
  hostedAppStatusLabel,
  hostedAppStatusTagValue,
  hostedAppVisibilitySummary,
  resolveSafeHostedAppUrl,
  type HostedApp,
} from '@/features/app-hosting'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { useI18n } from '@/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { queryAccessDenied, readableQueryData } from '@/utils/query-feedback'
import { useQuery } from '@tanstack/react-query'
import type { TableColumnsType } from 'antd'
import { App, Button, Empty, Input, Popover, Space, Typography } from 'antd'
import { useCallback, useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import '../provider-portal-pages.css'
import { formatPortalDateTime } from '../shared/formatters'
import { HostedAppIcon } from '../shared/hosted-app-icon'
import { HostedAppDetailDrawer } from './app-detail-drawer'

const { Paragraph, Text } = Typography

export function PortalMyHostedAppsPage() {
  const { message } = App.useApp()
  const { localeCode } = useI18n()
  const currentUserId = useAuthStore((state) => state.user?.userId ?? '')
  const permissionSnapshot = usePermissionSnapshot().data?.data
  const canPublish = hasPermission(permissionSnapshot, 'apphosting.apps.publish')
  const canView = hasPermission(permissionSnapshot, 'apphosting.apps.view') || canPublish
  const canOpenHeya = hasPermission(permissionSnapshot, 'observe.ai.chat')

  const [keyword, setKeyword] = useState('')
  const [activeAppId, setActiveAppId] = useState<string | null>(null)
  const [activeDrawerTab, setActiveDrawerTab] = useState<string | undefined>(undefined)

  const openAppDrawer = useCallback((id: string, tab = 'overview') => {
    setActiveAppId(id)
    setActiveDrawerTab(tab)
  }, [])

  const closeAppDrawer = useCallback(() => {
    setActiveAppId(null)
    setActiveDrawerTab(undefined)
  }, [])

  const copyAppUrl = useCallback(
    async (url: string) => {
      try {
        await navigator.clipboard.writeText(url)
        void message.success('已复制分享链接')
      } catch {
        void message.error('复制失败，请手动复制')
      }
    },
    [message],
  )

  const appsQuery = useQuery(appHostingQueries.myApps({ limit: 100 }, canView))

  const appsData = readableQueryData(appsQuery)
  const apps = useMemo(() => appsData?.items ?? [], [appsData])
  const denied = !canView || queryAccessDenied(appsQuery)
  const activeInitialApp = useMemo(
    () => apps.find((item) => item.id === activeAppId),
    [activeAppId, apps],
  )

  const filteredApps = useMemo(() => {
    const q = keyword.trim().toLowerCase()
    if (!q) return apps
    return apps.filter((record) => {
      const roleLabel =
        currentUserId && record.ownerUserId === currentUserId ? '作者 owner' : '协作者 maintainer'
      return [
        record.name,
        record.description,
        record.url,
        record.dnsLabel,
        record.host,
        record.kind,
        hostedAppKindLabel(record.kind),
        roleLabel,
        hostedAppVisibilitySummary(record.visibility),
        record.status,
        hostedAppStatusLabel(record.status),
      ]
        .filter(Boolean)
        .join(' ')
        .toLowerCase()
        .includes(q)
    })
  }, [apps, currentUserId, keyword])

  const columns = useMemo<TableColumnsType<HostedApp>>(
    () => [
      {
        key: 'name',
        dataIndex: 'name',
        title: '作品名称',
        width: 280,
        sorter: (a, b) => a.name.localeCompare(b.name),
        render: (_, record) => (
          <div className="soha-my-app-cell">
            <HostedAppIcon id={record.id} name={record.name} kind={record.kind} size={34} />
            <div className="soha-my-app-cell__copy">
              <div className="soha-my-app-cell__title">
                <Text ellipsis={{ tooltip: true }} strong>
                  {record.name}
                </Text>
                {record.activeRevisionNumber ? (
                  <span className="soha-my-app-cell__rev">v{record.activeRevisionNumber}</span>
                ) : null}
              </div>
              <Text type="secondary" ellipsis={{ tooltip: record.description || undefined }}>
                {record.description || '暂无简介'}
              </Text>
            </div>
          </div>
        ),
      },
      {
        key: 'url',
        dataIndex: 'url',
        title: '固定访问链接',
        width: 260,
        sorter: (a, b) => a.url.localeCompare(b.url),
        render: (_, record) => (
          <Space size={4} onClick={(event) => event.stopPropagation()}>
            <Text code ellipsis={{ tooltip: record.url }} style={{ maxWidth: 204 }}>
              {record.host || record.url}
            </Text>
            <ManagementIconButton
              size="small"
              icon={<AnimatedIcon name="copy" />}
              tooltip="复制访问链接"
              aria-label={`复制链接 ${record.name}`}
              onClick={() => void copyAppUrl(record.url)}
            />
          </Space>
        ),
      },
      {
        key: 'kind',
        dataIndex: 'kind',
        title: '类型',
        width: 110,
        sorter: (a, b) => hostedAppKindLabel(a.kind).localeCompare(hostedAppKindLabel(b.kind)),
        render: (_, record) => (
          <MetadataTag
            tone={record.kind === 'dynamic' ? 'purple' : 'blue'}
            label={hostedAppKindLabel(record.kind)}
          />
        ),
      },
      {
        key: 'role',
        title: '我的角色',
        width: 110,
        sorter: (a, b) => {
          const roleA = currentUserId && a.ownerUserId === currentUserId ? 0 : 1
          const roleB = currentUserId && b.ownerUserId === currentUserId ? 0 : 1
          return roleA - roleB
        },
        render: (_, record) => {
          const isOwner = Boolean(currentUserId && record.ownerUserId === currentUserId)
          return (
            <MetadataTag tone={isOwner ? 'cyan' : 'default'} label={isOwner ? '作者' : '协作者'} />
          )
        },
      },
      {
        key: 'visibility',
        title: '可见范围',
        width: 190,
        sorter: (a, b) =>
          hostedAppVisibilitySummary(a.visibility).localeCompare(
            hostedAppVisibilitySummary(b.visibility),
          ),
        render: (_, record) => (
          <Space size={6} wrap>
            <Text>{hostedAppVisibilitySummary(record.visibility)}</Text>
            {record.pendingVisibilityApproval?.status === 'pending' ? (
              <StatusTag value="pending" label="全公司待审批" />
            ) : null}
          </Space>
        ),
      },
      {
        key: 'status',
        dataIndex: 'status',
        title: '在线状态',
        width: 120,
        sorter: (a, b) =>
          hostedAppStatusLabel(a.status).localeCompare(hostedAppStatusLabel(b.status)),
        render: (_, record) => (
          <StatusTag
            value={hostedAppStatusTagValue(record.status)}
            label={hostedAppStatusLabel(record.status)}
          />
        ),
      },
      {
        key: 'updatedAt',
        dataIndex: 'updatedAt',
        title: '最近更新',
        width: 140,
        sorter: (a, b) => (a.updatedAt ?? '').localeCompare(b.updatedAt ?? ''),
        render: (_, record) => formatPortalDateTime(record.updatedAt, localeCode),
      },
      {
        key: 'actions',
        title: '操作',
        align: 'center',
        className: 'soha-table-actions-column',
        width: 88,
        render: (_, record) => {
          const safeUrl = resolveSafeHostedAppUrl(record.url)
          const isOnline = Boolean(safeUrl && record.status === 'online')
          const isOwner = Boolean(currentUserId && record.ownerUserId === currentUserId)
          return (
            <Space
              className="soha-row-action-icons"
              size={2}
              onClick={(event) => event.stopPropagation()}
            >
              <ManagementIconButton
                size="small"
                icon={<AnimatedIcon name="external-link" />}
                tooltip={isOnline ? '打开应用' : '当前未上线'}
                aria-label={`打开应用 ${record.name}`}
                disabled={!isOnline}
                href={isOnline ? safeUrl! : undefined}
                target="_blank"
                rel="noopener noreferrer"
              />
              <TableRowActionMenu
                targetLabel={record.name}
                items={[
                  {
                    key: 'detail',
                    icon: <AnimatedIcon name="inspect" />,
                    label: '管理与详情',
                  },
                  {
                    key: 'copy-url',
                    icon: <AnimatedIcon name="copy" />,
                    label: '复制访问链接',
                  },
                  {
                    key: 'revisions',
                    icon: <AnimatedIcon name="history" />,
                    label: '版本与回滚',
                  },
                  record.kind === 'dynamic'
                    ? {
                        key: 'runtime',
                        icon: <AnimatedIcon name="settings" />,
                        label: '运行配置',
                      }
                    : null,
                  isOwner
                    ? {
                        key: 'maintainers',
                        icon: <AnimatedIcon name="users" />,
                        label: '协作维护人',
                      }
                    : null,
                  isOwner ? { type: 'divider' } : null,
                  isOwner
                    ? {
                        key: 'lifecycle',
                        icon: <AnimatedIcon name="power" />,
                        label: '上下线与删除',
                        danger: true,
                      }
                    : null,
                ]}
                onSelect={(key) => {
                  if (key === 'copy-url') {
                    void copyAppUrl(record.url)
                    return
                  }
                  if (key === 'detail') {
                    openAppDrawer(record.id, 'overview')
                    return
                  }
                  openAppDrawer(record.id, key)
                }}
              />
            </Space>
          )
        },
      },
    ],
    [copyAppUrl, currentUserId, localeCode, openAppDrawer],
  )

  const publishGuideContent = (
    <Space orientation="vertical" size={6} style={{ maxWidth: 380 }}>
      <Paragraph style={{ marginBottom: 0 }}>
        1. <Text strong>本地 CLI / 外部 AI 编码工具</Text>：在构建目录执行{' '}
        <Text code copyable>
          soha host deploy ./dist --name &quot;季度看板&quot;
        </Text>
        ，自动分配固定 HTTPS 地址。
      </Paragraph>
      <Paragraph style={{ marginBottom: 0 }}>
        2. <Text strong>内置个人助手</Text>：前往 Heya
        个人助手工作空间切换至「发布应用」标签页一键发布。
      </Paragraph>
    </Space>
  )

  const hasFilters = Boolean(keyword.trim())

  return (
    <div className="soha-page soha-provider-portal soha-provider-portal-home is-app-shell soha-portal-my-apps">
      <ReadFeedback query={appsQuery} label="我的作品" canRead={canView} />

      {!canView ? (
        <ManagementState
          kind="no-permission"
          title="暂无作品管理权限"
          description="需要具备托管应用查看（apphosting.apps.view）或发布（apphosting.apps.publish）权限。"
        />
      ) : !denied ? (
        <AdminTable
          rowKey="id"
          columnLayoutKey="portal-my-apps"
          columns={columns}
          dataSource={filteredApps}
          enableDensity
          error={appsQuery.error}
          hasReadData={Boolean(appsData)}
          loading={appsQuery.isLoading}
          refreshing={appsQuery.isFetching}
          shellClassName="soha-management-table-shell"
          onRefresh={() => appsQuery.refetch()}
          onRetry={() => appsQuery.refetch()}
          onRow={(record: HostedApp) => ({
            onClick: () => openAppDrawer(record.id, 'overview'),
            style: { cursor: 'pointer' },
          })}
          toolbar={
            <Input
              allowClear
              aria-label="搜索我的作品"
              className="soha-workbench-toolbar__search"
              placeholder="搜索名称、链接、状态或角色"
              prefix={<AnimatedIcon name="search" />}
              value={keyword}
              onChange={(event) => setKeyword(event.target.value)}
            />
          }
          toolbarActions={
            <>
              <Popover
                content={publishGuideContent}
                placement="bottomRight"
                title="通过 CLI / AI 助手发布指引"
                trigger="click"
              >
                <ManagementIconButton
                  aria-label="发布指引"
                  icon={<AnimatedIcon name="circle-help" />}
                  tooltip="发布指引"
                />
              </Popover>
              {canOpenHeya ? (
                <Link to="/heya">
                  <Button type="primary">前往 Heya 发布</Button>
                </Link>
              ) : null}
            </>
          }
          empty={
            hasFilters ? (
              <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="没有符合当前搜索条件的作品">
                <Button onClick={() => setKeyword('')}>清空搜索条件</Button>
              </Empty>
            ) : (
              <Empty
                image={Empty.PRESENTED_IMAGE_SIMPLE}
                description="您还没有创建或参与维护任何托管作品"
              >
                <Space orientation="vertical" size={8} align="center">
                  <Text type="secondary">
                    使用命令行一键发布构建目录：
                    <Text code copyable style={{ marginLeft: 4 }}>
                      soha host deploy ./dist --name &quot;季度看板&quot;
                    </Text>
                  </Text>
                  {canOpenHeya ? (
                    <Link to="/heya">
                      <Button type="primary">前往 Heya 个人助手一键发布</Button>
                    </Link>
                  ) : (
                    <Text type="secondary">或前往 Heya 个人助手一键发布工作区代码与成果</Text>
                  )}
                </Space>
              </Empty>
            )
          }
        />
      ) : null}

      <HostedAppDetailDrawer
        appId={activeAppId}
        initialApp={activeInitialApp}
        initialTab={activeDrawerTab}
        currentUserId={currentUserId}
        canPublish={canPublish}
        onClose={closeAppDrawer}
        onDeleted={closeAppDrawer}
      />
    </div>
  )
}
