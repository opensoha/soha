import { AnimatedIcon } from '@/components/animated-icon'
import type { TableColumnsType } from 'antd'
import { Button, Card, Descriptions, Input, Space, Typography } from 'antd'
import { AdminTable } from '@/components/admin-table'
import { SplitInspector } from '@/components/split-card-drawer'
import {
  ManagementKeywordField,
  ManagementQueryActions,
  ManagementQueryPanel,
  ManagementRefreshButton,
  ManagementState,
  ManagementTableToolbar,
} from '@/components/management-list'
import { StatusTag } from '@/components/status-tag'
import { compactList } from '../presentation'
import type { PersonalAccessToken, ServiceAccount, ServiceAccountToken } from '../types'

const { Text } = Typography

export interface GatewayTokensSectionProps {
  view: 'service-accounts' | 'personal-tokens'
  tokenColumns: TableColumnsType<PersonalAccessToken>
  personalTokens: PersonalAccessToken[]
  personalTokensLoading: boolean
  personalTokensFetching?: boolean
  onRefreshPersonalTokens: () => void
  serviceAccountColumns: TableColumnsType<ServiceAccount>
  serviceAccounts: ServiceAccount[]
  serviceAccountsLoading: boolean
  serviceAccountsFetching?: boolean
  onRefreshServiceAccounts: () => void
  managedServiceAccount: ServiceAccount | null
  onCloseManagedServiceAccount: () => void
  serviceTokenColumns: TableColumnsType<ServiceAccountToken>
  managedServiceTokens: ServiceAccountToken[]
  serviceTokensLoading: boolean
  serviceTokensFetching?: boolean
  onRefreshServiceTokens: () => void
  canCreate: boolean
  tokenFilter: string
  serviceAccountFilter: string
  serviceTokenFilter: string
  onTokenFilterChange: (value: string) => void
  onServiceAccountFilterChange: (value: string) => void
  onServiceTokenFilterChange: (value: string) => void
  onCreateServiceAccount: () => void
  onIssueServiceToken: (account: ServiceAccount) => void
}

export function GatewayTokensSection({
  view,
  tokenColumns,
  personalTokens,
  personalTokensLoading,
  personalTokensFetching,
  onRefreshPersonalTokens,
  serviceAccountColumns,
  serviceAccounts,
  serviceAccountsLoading,
  serviceAccountsFetching,
  onRefreshServiceAccounts,
  managedServiceAccount,
  onCloseManagedServiceAccount,
  serviceTokenColumns,
  managedServiceTokens,
  serviceTokensLoading,
  serviceTokensFetching,
  onRefreshServiceTokens,
  canCreate,
  tokenFilter,
  serviceAccountFilter,
  serviceTokenFilter,
  onTokenFilterChange,
  onServiceAccountFilterChange,
  onServiceTokenFilterChange,
  onCreateServiceAccount,
  onIssueServiceToken,
}: GatewayTokensSectionProps) {
  if (view === 'personal-tokens') {
    return (
      <Space orientation="vertical" size={12} style={{ width: '100%' }}>
        <ManagementQueryPanel
          collapsible={false}
          onFinish={onRefreshPersonalTokens}
          actions={
            <ManagementQueryActions
              disabledReset={!tokenFilter}
              loading={personalTokensFetching}
              onReset={() => onTokenFilterChange('')}
            />
          }
        >
          <ManagementKeywordField
            placeholder="搜索密钥名称 / 前缀 / 所属用户"
            value={tokenFilter}
            onChange={onTokenFilterChange}
          />
        </ManagementQueryPanel>
        <AdminTable
          shellClassName="soha-management-table-shell"
          columnSettingIconOnly
          columnSettingPlacement="header"
          enableDensity
          onRefresh={onRefreshPersonalTokens}
          refreshing={personalTokensFetching}
          rowKey="id"
          tableSize="small"
          columns={tokenColumns}
          dataSource={personalTokens}
          loading={personalTokensLoading}
          scroll={{ x: 1520 }}
        />
      </Space>
    )
  }

  return (
    <>
      <Space orientation="vertical" size={12} style={{ width: '100%' }}>
        <ManagementQueryPanel
          collapsible={false}
          onFinish={onRefreshServiceAccounts}
          actions={
            <ManagementQueryActions
              disabledReset={!serviceAccountFilter}
              loading={serviceAccountsFetching}
              onReset={() => onServiceAccountFilterChange('')}
            />
          }
        >
          <ManagementKeywordField
            placeholder="搜索服务账号名称 / ID / 状态"
            value={serviceAccountFilter}
            onChange={onServiceAccountFilterChange}
          />
        </ManagementQueryPanel>
        <AdminTable
          shellClassName="soha-management-table-shell"
          columnSettingIconOnly
          columnSettingPlacement="header"
          enableDensity
          onRefresh={onRefreshServiceAccounts}
          refreshing={serviceAccountsFetching}
          rowKey="id"
          tableSize="small"
          columns={serviceAccountColumns}
          dataSource={serviceAccounts}
          loading={serviceAccountsLoading}
          scroll={{ x: 960 }}
          headerExtra={
            <ManagementTableToolbar>
              <Button
                type="primary"
                icon={<AnimatedIcon name="plus" />}
                disabled={!canCreate}
                onClick={onCreateServiceAccount}
              >
                新增服务账号
              </Button>
            </ManagementTableToolbar>
          }
        />
      </Space>
      <SplitInspector
        destroyOnHidden
        width={400}
        defaultWide
        dataTestId="copilot-gateway-service-tokens-inspector"
        ariaLabel={
          managedServiceAccount
            ? `服务账号密钥 · ${managedServiceAccount.name}`
            : '服务账号密钥'
        }
        open={Boolean(managedServiceAccount)}
        onClose={onCloseManagedServiceAccount}
        title={
          managedServiceAccount
            ? `服务账号密钥 · ${managedServiceAccount.name}`
            : '服务账号密钥'
        }
        extra={
          managedServiceAccount ? (
            <Space size={8}>
              <ManagementRefreshButton
                aria-label="刷新服务账号密钥"
                size="small"
                tooltip="刷新服务账号密钥"
                loading={serviceTokensFetching}
                onClick={onRefreshServiceTokens}
              />
              <Button
                type="primary"
                size="small"
                icon={<AnimatedIcon name="key" />}
                disabled={!canCreate || managedServiceAccount.status !== 'active'}
                onClick={() => onIssueServiceToken(managedServiceAccount)}
              >
                签发密钥
              </Button>
            </Space>
          ) : null
        }
      >
        {managedServiceAccount ? (
          <Space orientation="vertical" size={16} style={{ width: '100%' }}>
            <Descriptions
              size="small"
              bordered
              column={2}
              items={[
                {
                  key: 'id',
                  label: '账号 ID',
                  children: <Text copyable>{managedServiceAccount.id}</Text>,
                },
                {
                  key: 'status',
                  label: '状态',
                  children: <StatusTag value={managedServiceAccount.status} />,
                },
                {
                  key: 'roles',
                  label: '角色',
                  children: compactList(managedServiceAccount.roleIds, 4),
                },
                {
                  key: 'teams',
                  label: '组织',
                  children: compactList(managedServiceAccount.teamIds, 4),
                },
              ]}
            />
            <Input
              allowClear
              placeholder="筛选当前服务账号下的密钥名称 / 前缀 / 权限"
              value={serviceTokenFilter}
              onChange={(event) => onServiceTokenFilterChange(event.target.value)}
            />
            <Card
              size="small"
              className="soha-management-panel-card soha-management-panel-card--table"
              title={`已签发密钥 (SAT)（${managedServiceTokens.length}）`}
            >
              <AdminTable
                enableColumnSelection={false}
                rowKey="id"
                tableSize="small"
                columns={serviceTokenColumns}
                dataSource={managedServiceTokens}
                loading={serviceTokensLoading}
                pagination={false}
                scroll={{ x: 1180 }}
                empty={
                  <ManagementState
                    bordered={false}
                    compact
                    title="暂无已签发密钥"
                    description="点击右上角「签发密钥」为该服务账号创建自动化调用凭据。"
                  />
                }
              />
            </Card>
          </Space>
        ) : null}
      </SplitInspector>
    </>
  )
}
