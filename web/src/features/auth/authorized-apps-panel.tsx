import { AdminTable } from '@/components/admin-table'
import { ReadFeedback } from '@/components/request-feedback'
import { useOperationMutation } from '@/components/use-operation-mutation'
import { formatDateTime } from '@/utils/time'
import { readableQueryData } from '@/utils/query-feedback'
import { AppstoreOutlined } from '@ant-design/icons'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import type { TableColumnsType } from 'antd'
import { App, Avatar, Button, Empty, Space, Tag, Typography } from 'antd'
import { authKeys } from './keys'
import {
  describeOIDCScope,
  listAuthorizedApps,
  revokeAuthorizedApp,
  type OIDCAuthorizedApp,
} from './oidc-consent-api'

const { Text } = Typography

export function AuthorizedAppsPanel() {
  const { modal } = App.useApp()
  const queryClient = useQueryClient()
  const appsQuery = useQuery({
    queryKey: authKeys.authorizedApps(),
    queryFn: ({ signal }) => listAuthorizedApps(signal),
  })
  const revokeMutation = useOperationMutation(
    {
      mutationFn: (clientId: string) => revokeAuthorizedApp(clientId),
      onSuccess: () => {
        void queryClient.invalidateQueries({ queryKey: authKeys.authorizedApps() })
      },
    },
    {
      label: ['撤销应用授权', 'Revoke authorized app'],
      target: (clientId) => clientId,
      receipt: () => ({
        message: '已撤销应用授权',
        evidence: '相关 OIDC 会话与刷新令牌已同步失效。',
      }),
    },
  )

  const columns: TableColumnsType<OIDCAuthorizedApp> = [
    {
      title: '应用',
      key: 'applicationName',
      width: 240,
      render: (_, record) => (
        <Space size={10}>
          <Avatar
            shape="square"
            size={28}
            src={record.applicationIconUrl || undefined}
            icon={record.applicationIconUrl ? undefined : <AppstoreOutlined />}
          />
          <Space orientation="vertical" size={0}>
            <Text strong ellipsis={{ tooltip: true }}>
              {record.applicationName}
            </Text>
            <Text type="secondary" ellipsis={{ tooltip: true }} style={{ fontSize: 12 }}>
              {record.clientId}
            </Text>
          </Space>
        </Space>
      ),
    },
    {
      title: '已授权范围',
      dataIndex: 'grantedScopes',
      width: 300,
      render: (scopes: string[]) => (
        <Space size={[4, 4]} wrap>
          {(scopes ?? []).map((scope) => (
            <Tag key={scope} title={describeOIDCScope(scope).description}>
              {describeOIDCScope(scope).label}
            </Tag>
          ))}
        </Space>
      ),
    },
    {
      title: '活跃会话',
      dataIndex: 'activeSessionCount',
      width: 96,
      render: (count: number) => <Text>{count ?? 0}</Text>,
    },
    {
      title: '最近授权时间',
      dataIndex: 'updatedAt',
      width: 180,
      render: (value: string) => formatDateTime(value),
    },
    {
      title: '操作',
      key: 'actions',
      width: 110,
      render: (_, record) => (
        <Button
          danger
          size="small"
          type="link"
          loading={revokeMutation.isPending && revokeMutation.variables === record.clientId}
          disabled={revokeMutation.blocked}
          onClick={() => {
            modal.confirm({
              title: `撤销 ${record.applicationName} 的授权？`,
              content: '撤销后该应用当前的登录会话与刷新令牌将失效，下次登录需要重新确认授权。',
              okText: '撤销授权',
              cancelText: '取消',
              okButtonProps: { danger: true },
              onOk: () => revokeMutation.mutateAsync(record.clientId).catch(() => undefined),
            })
          }}
        >
          撤销授权
        </Button>
      ),
    },
  ]

  const rows = readableQueryData(appsQuery) ?? []

  return (
    <>
      <ReadFeedback label="已授权应用" query={appsQuery} />
      {revokeMutation.feedback}
      <AdminTable
        enableColumnSelection={false}
        columns={columns}
        dataSource={rows}
        loading={appsQuery.isLoading}
        empty={<Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无已授权的第三方应用" />}
        pagination={false}
        rowKey="id"
        scroll={{ x: 860 }}
        tableSize="small"
      />
    </>
  )
}
