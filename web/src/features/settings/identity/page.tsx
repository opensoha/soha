import { ContextFeedback } from '@/components/context-feedback'
import {
  ManagementDensityButton,
  ManagementRefreshButton,
  ManagementState,
  ManagementTableToolbar,
} from '@/components/management-list'
import { ReadFeedback } from '@/components/request-feedback'
import type { StepFormStep } from '@/components/step-form'
import { StepFormModal } from '@/components/step-form-modal'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { useOperationMutation } from '@/components/use-operation-mutation'
import { accessQueries } from '@/features/access'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { identityRuntimeQueries } from '@/features/identity'
import { queryAccessDenied, readableQueryData } from '@/utils/query-feedback'
import { tableColumnPresets } from '@/utils/table-columns'
import {
  DeleteOutlined,
  DownloadOutlined,
  EditOutlined,
  PlusOutlined,
  StarOutlined,
} from '@ant-design/icons'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import type { TableColumnsType } from 'antd'
import {
  App,
  Avatar,
  Button,
  Col,
  Form,
  Input,
  Row,
  Select,
  Space,
  Spin,
  Switch,
  Tag,
  Typography,
} from 'antd'
import { useEffect, useState } from 'react'
import { settingsMutations } from '../mutations'
import { settingsQueries } from '../queries'
import { SettingsAdminTable, TagSelect } from '../shared/components'
import '../shared/styles.css'
import type { LoginProviderSettings, SaveIdentitySettingsInput, SettingsPageProps } from '../types'
import {
  applyProviderPreset,
  defaultFrontendRedirectPath,
  defaultRedirectPath,
  LOGIN_PROVIDER_TYPE_OPTIONS,
  LOGIN_SYNC_MODE_OPTIONS,
  LOGIN_USER_MATCHING_MODE_OPTIONS,
  newLoginProviderID,
  samlMetadataDownloadPath,
} from './model'

const { Text } = Typography

export function LoginSettingsPage({ embedded = false }: SettingsPageProps = {}) {
  const { message, modal } = App.useApp()
  const queryClient = useQueryClient()
  const permissionSnapshotQuery = usePermissionSnapshot()
  const [providerForm] = Form.useForm()
  const syncRolesOnLogin = Form.useWatch('syncRolesOnLogin', providerForm)
  const syncOrgsOnLogin = Form.useWatch('syncOrgsOnLogin', providerForm)
  const [providerModalVisible, setProviderModalVisible] = useState(false)
  const [editingProvider, setEditingProvider] = useState<LoginProviderSettings | null>(null)
  const [newProviderId, setNewProviderId] = useState(newLoginProviderID)
  const [providerStep, setProviderStep] = useState(0)
  const [tableSize, setTableSize] = useState<'small' | 'middle'>('small')
  const canViewLoginSettings = hasPermission(
    readableQueryData(permissionSnapshotQuery)?.data,
    'settings.identity.view',
  )
  const canManageLoginSettings = hasPermission(
    readableQueryData(permissionSnapshotQuery)?.data,
    'settings.identity.update',
  )
  const canViewRoles = hasPermission(
    readableQueryData(permissionSnapshotQuery)?.data,
    'access.roles.view',
  )

  const identityQuery = useQuery(settingsQueries.identity(canViewLoginSettings))
  const runtimeQuery = useQuery({
    ...identityRuntimeQueries.capabilities(),
    enabled: canViewLoginSettings,
  })
  const { isLoading } = identityQuery
  const rolesQuery = useQuery(accessQueries.roles(canViewLoginSettings && canViewRoles))
  const saveMutation = useOperationMutation(settingsMutations.identity.save(queryClient), {
    label: ['保存登录设置', 'Save login settings'],
    target: () => '登录设置',
    receipt: (_, input) => ({
      message: input.successMessage || '登录设置已保存',
      evidence: '以实际登录和运行能力为准。',
    }),
  })
  const settings = canViewLoginSettings ? readableQueryData(identityQuery) : undefined
  const blocked = saveMutation.blocked || queryAccessDenied(saveMutation) || !settings
  const denied =
    !canViewLoginSettings || queryAccessDenied(identityQuery) || queryAccessDenied(saveMutation)
  useEffect(() => {
    if (!denied) return
    providerForm.resetFields()
    setProviderModalVisible(false)
    setEditingProvider(null)
  }, [denied, providerForm])
  const saveIdentity = (input: SaveIdentitySettingsInput, onSuccess?: () => void) => {
    if (blocked || !canManageLoginSettings) return
    saveMutation.mutate(
      {
        ...input,
        values: {
          localPasswordLoginEnabled: settings?.localPasswordLoginEnabled ?? true,
          ...input.values,
        },
      },
      { onSuccess },
    )
  }

  const providers = settings?.providers ?? []
  const samlAvailable = readableQueryData(runtimeQuery)?.samlLoginSource?.available === true
  const providerTypeOptions = LOGIN_PROVIDER_TYPE_OPTIONS.filter(
    (item) => item.value !== 'saml' || samlAvailable || editingProvider?.type === 'saml',
  ).map((item) => (item.value === 'saml' && !samlAvailable ? { ...item, disabled: true } : item))
  const roleOptions = (canViewRoles ? (readableQueryData(rolesQuery) ?? []) : []).map((role) => ({
    value: role.id,
    label: role.name || role.id,
  }))
  const providerInitialType = editingProvider?.type || 'oidc'
  const providerInitialID = editingProvider?.id || newProviderId
  const providerInitialValues = applyProviderPreset(providerInitialType, {
    ...editingProvider,
    id: providerInitialID,
    redirectUrl:
      editingProvider?.redirectUrl || defaultRedirectPath(providerInitialID, providerInitialType),
    frontendRedirectUrl: editingProvider?.frontendRedirectUrl || defaultFrontendRedirectPath(),
  })

  if (permissionSnapshotQuery.isLoading || isLoading) {
    return (
      <div className="soha-section-center">
        <Spin size="large" />
      </div>
    )
  }

  if (!settings && canViewLoginSettings)
    return (
      <div className="soha-page">
        <ReadFeedback query={identityQuery} label="登录设置" />
      </div>
    )

  if (!canViewLoginSettings) {
    return (
      <div className="soha-page">
        <ManagementState kind="no-permission" description="当前账号没有查看登录设置的权限。" />
      </div>
    )
  }

  const providerColumns: TableColumnsType<LoginProviderSettings> = [
    {
      title: '图标',
      key: 'icon',
      width: 64,
      align: 'center',
      render: (_: unknown, record: LoginProviderSettings) => (
        <Avatar
          alt={record.name}
          shape="square"
          size={24}
          src={record.iconUrl || undefined}
          style={{ background: '#1677ff', fontSize: 12 }}
        >
          {Array.from(record.name || record.type || '?')[0]}
        </Avatar>
      ),
    },
    {
      title: '名称',
      dataIndex: 'name',
      render: (value: string, record: LoginProviderSettings) =>
        canManageLoginSettings && !blocked ? (
          <Button
            type="link"
            style={{ padding: 0, height: 'auto', fontWeight: 600 }}
            onClick={() => {
              providerForm.resetFields()
              saveMutation.reset()
              setEditingProvider(record)
              setProviderStep(0)
              setProviderModalVisible(true)
            }}
          >
            {value}
          </Button>
        ) : (
          <Text strong>{value}</Text>
        ),
    },
    {
      title: '类型',
      dataIndex: 'type',
      render: (value: string) => {
        const item = LOGIN_PROVIDER_TYPE_OPTIONS.find((current) => current.value === value)
        return item?.label || value
      },
    },
    {
      title: '回调地址',
      dataIndex: 'redirectUrl',
      render: (value: string) => value || '-',
    },
    {
      title: '登录映射',
      dataIndex: 'id',
      render: (_: unknown, record: LoginProviderSettings) => {
        const items = []
        if (record.syncRolesOnLogin) {
          items.push(<Tag key="roles">角色</Tag>)
        }
        if (record.syncOrgsOnLogin) {
          items.push(<Tag key="orgs">组织</Tag>)
        }
        return items.length > 0 ? items : '-'
      },
    },
    {
      title: '启用',
      dataIndex: 'enabled',
      render: (value: boolean, record: LoginProviderSettings) => (
        <Switch
          checked={value}
          aria-label={`启用 ${record.name}`}
          disabled={
            !canManageLoginSettings || blocked || (record.type === 'saml' && !samlAvailable)
          }
          loading={saveMutation.isPending}
          size="small"
          onChange={(checked) => {
            const nextProviders = providers.map((item) =>
              item.id === record.id ? { ...item, enabled: checked } : item,
            )
            saveIdentity({
              values: {
                providers: nextProviders,
                defaultProviderId: settings?.defaultProviderId,
              },
            })
          }}
        />
      ),
    },
    {
      title: '默认',
      dataIndex: 'id',
      render: (value: string) =>
        settings?.defaultProviderId === value ? <Tag color="blue">默认</Tag> : '-',
    },
    {
      ...tableColumnPresets.action,
      title: '操作',
      key: 'actions',
      render: (_: unknown, record: LoginProviderSettings) => (
        <TableRowActionMenu
          targetLabel={record.name}
          items={
            canManageLoginSettings
              ? [
                  {
                    key: 'edit',
                    label: '编辑',
                    icon: <EditOutlined />,
                    disabled: blocked,
                    onClick: () => {
                      providerForm.resetFields()
                      saveMutation.reset()
                      setEditingProvider(record)
                      setProviderStep(0)
                      setProviderModalVisible(true)
                    },
                  },
                  ...(settings?.defaultProviderId !== record.id
                    ? [
                        {
                          key: 'default',
                          label: '设为默认',
                          icon: <StarOutlined />,
                          disabled: blocked || (record.type === 'saml' && !samlAvailable),
                          onClick: () =>
                            saveIdentity({
                              values: {
                                providers,
                                defaultProviderId: record.id,
                              },
                            }),
                        },
                      ]
                    : []),
                  { type: 'divider' as const },
                  {
                    key: 'delete',
                    label: '删除',
                    icon: <DeleteOutlined />,
                    danger: true,
                    disabled: blocked,
                    onClick: () => {
                      modal.confirm({
                        title: `确认删除登录源 ${record.name}？`,
                        content:
                          '删除后会立即保存；已有账号不会被禁用，关联记录保留，但该入口不可再登录。',
                        okText: '删除',
                        cancelText: '取消',
                        okButtonProps: { danger: true, disabled: blocked },
                        onOk: () => {
                          const nextProviders = providers.filter((item) => item.id !== record.id)
                          saveIdentity({
                            values: {
                              providers: nextProviders,
                              defaultProviderId:
                                settings?.defaultProviderId === record.id
                                  ? nextProviders[0]?.id || ''
                                  : settings?.defaultProviderId,
                            },
                            successMessage: '登录源已删除',
                          })
                        },
                      })
                    },
                  },
                ]
              : []
          }
        />
      ),
    },
  ]
  const providerSteps: StepFormStep[] = [
    {
      title: '连接配置',
      fieldNames: [
        'name',
        'type',
        'iconUrl',
        'enabled',
        'issuer',
        'authorizeUrl',
        'tokenUrl',
        'userInfoUrl',
        'profileUrl',
        'metadataUrl',
        'metadataXml',
        'entityId',
        'certificate',
        'clientId',
        'clientSecret',
        'agentId',
        'redirectUrl',
        'frontendRedirectUrl',
      ],
      children: (
        <>
          <Form.Item name="id" hidden>
            <Input />
          </Form.Item>
          <Row gutter={16}>
            <Col xs={24} md={12}>
              <Form.Item
                name="name"
                label="显示名称"
                rules={[{ required: true, message: '请输入显示名称' }]}
              >
                <Input placeholder="企业统一登录 / 飞书 / 钉钉" />
              </Form.Item>
            </Col>
            <Col xs={24} md={12}>
              <Form.Item
                name="type"
                label="类型"
                rules={[{ required: true, message: '请选择登录类型' }]}
              >
                <Select
                  loading={runtimeQuery.isLoading}
                  options={providerTypeOptions}
                  onChange={(value) => {
                    const nextType = String(value)
                    const current = providerForm.getFieldsValue()
                    const sourceID = String(current.id || editingProvider?.id || newProviderId).trim()
                    const prevDefaultOAuth = defaultRedirectPath(sourceID, 'oidc')
                    const prevDefaultSAML = defaultRedirectPath(sourceID, 'saml')
                    const currentRedirect = String(current.redirectUrl || '').trim()
                    const nextRedirect =
                      !currentRedirect ||
                      currentRedirect === prevDefaultOAuth ||
                      currentRedirect === prevDefaultSAML
                        ? defaultRedirectPath(sourceID, nextType)
                        : currentRedirect
                    providerForm.setFieldsValue(
                      applyProviderPreset(nextType, {
                        ...current,
                        redirectUrl: nextRedirect,
                        scopes: [],
                        authorizeUrl: '',
                        tokenUrl: '',
                        userInfoUrl: '',
                        profileUrl: '',
                        userIdField: '',
                        userNameField: '',
                        emailField: '',
                        phoneField: '',
                        avatarField: '',
                        roleField: '',
                        organizationField: '',
                        frontendRedirectUrl:
                          current.frontendRedirectUrl || defaultFrontendRedirectPath(),
                      }),
                    )
                  }}
                />
              </Form.Item>
            </Col>
          </Row>
          <Form.Item name="enabled" label="启用" valuePropName="checked">
            <Switch />
          </Form.Item>
          <Form.Item name="iconUrl" label="登录图标 URL">
            <Input placeholder="https://example.com/provider-icon.png" />
          </Form.Item>
          <Form.Item noStyle shouldUpdate={(prev, next) => prev.type !== next.type}>
            {({ getFieldValue }) => {
              const type = String(getFieldValue('type') || 'oidc')
              return (
                <>
                  {type === 'saml' ? (
                    <ContextFeedback
                      type="warning"
                      showIcon
                      style={{ marginBottom: 16 }}
                      title={samlAvailable ? 'SAML Runtime 已启用' : 'SAML Runtime 不可用'}
                      description={
                        samlAvailable
                          ? '此登录源将使用服务端 SAML SP runtime。'
                          : readableQueryData(runtimeQuery)?.samlLoginSource?.reason ||
                            '服务端尚未提供 SAML 登录运行时，历史配置仅可查看。'
                      }
                    />
                  ) : null}
                  {type === 'oidc' ? (
                    <Form.Item
                      name="issuer"
                      label="Issuer URL"
                      rules={[{ required: true, message: '请输入 Issuer URL' }]}
                    >
                      <Input placeholder="https://accounts.example.com" />
                    </Form.Item>
                  ) : null}
                  {type !== 'saml' ? (
                    <Row gutter={16}>
                      <Col xs={24} md={12}>
                        <Form.Item name="authorizeUrl" label="Authorize URL">
                          <Input placeholder="https://provider.example.com/oauth2/authorize" />
                        </Form.Item>
                      </Col>
                      <Col xs={24} md={12}>
                        <Form.Item name="tokenUrl" label="Token URL">
                          <Input placeholder="https://provider.example.com/oauth2/token" />
                        </Form.Item>
                      </Col>
                      <Col xs={24} md={12}>
                        <Form.Item name="userInfoUrl" label="UserInfo URL">
                          <Input placeholder="https://provider.example.com/userinfo" />
                        </Form.Item>
                      </Col>
                      <Col xs={24} md={12}>
                        <Form.Item name="profileUrl" label="用户详情 URL（可选）">
                          <Input placeholder="企业微信等需要二次查询用户详情时填写" />
                        </Form.Item>
                      </Col>
                      {type === 'wecom' ? (
                        <Col xs={24} md={12}>
                          <Form.Item
                            name="agentId"
                            label="企业微信 Agent ID"
                            extra="企业微信 OAuth 授权链接所需的自建应用 agentid"
                          >
                            <Input placeholder="1000002" />
                          </Form.Item>
                        </Col>
                      ) : null}
                    </Row>
                  ) : (
                    <>
                      {editingProvider?.id && editingProvider.type === 'saml' ? (
                        <Form.Item
                          label="SAML SP 元数据"
                          extra="将此地址或下载的 XML 导入企业 IdP 完成 SAML 互信配置"
                        >
                          <Space wrap>
                            <Text code copyable>
                              {samlMetadataDownloadPath(editingProvider.id)}
                            </Text>
                            <Button
                              icon={<DownloadOutlined />}
                              size="small"
                              href={samlMetadataDownloadPath(editingProvider.id)}
                              target="_blank"
                              rel="noopener noreferrer"
                              download={`soha-sp-${editingProvider.id}.xml`}
                            >
                              下载 SAML SP 元数据
                            </Button>
                          </Space>
                        </Form.Item>
                      ) : null}
                      <Form.Item name="metadataUrl" label="Metadata URL">
                        <Input placeholder="https://idp.example.com/metadata" />
                      </Form.Item>
                      <Form.Item
                        name="metadataXml"
                        label={
                          <Space size={6}>
                            <span>IdP Metadata XML（可选）</span>
                            {editingProvider?.hasMetadataXml ? (
                              <Tag color="green">已保存</Tag>
                            ) : null}
                          </Space>
                        }
                      >
                        <Input.TextArea
                          rows={4}
                          placeholder={
                            editingProvider?.hasMetadataXml
                              ? '已保存 IdP Metadata XML，留空保持不变'
                              : '无远程 Metadata URL 时可直接粘贴 IdP Metadata XML'
                          }
                        />
                      </Form.Item>
                      <Form.Item name="entityId" label="Entity ID">
                        <Input placeholder="https://soha.example.com/saml/sp" />
                      </Form.Item>
                      <Form.Item name="certificate" label="证书">
                        <Input.TextArea rows={4} placeholder="粘贴 IdP 证书内容" />
                      </Form.Item>
                    </>
                  )}
                </>
              )
            }}
          </Form.Item>
          <Row gutter={16}>
            <Col xs={24} md={12}>
              <Form.Item name="clientId" label="Client ID">
                <Input />
              </Form.Item>
            </Col>
            <Col xs={24} md={12}>
              <Form.Item
                name="clientSecret"
                label={
                  <Space size={6}>
                    <span>Client Secret</span>
                    {editingProvider?.hasClientSecret ? <Tag color="green">已保存</Tag> : null}
                  </Space>
                }
              >
                <Input.Password
                  placeholder={
                    editingProvider?.hasClientSecret ? '已保存密钥，留空保持不变' : undefined
                  }
                />
              </Form.Item>
            </Col>
          </Row>
          <Form.Item name="redirectUrl" label="回调地址">
            <Input />
          </Form.Item>
          <Form.Item name="frontendRedirectUrl" label="前端回跳地址">
            <Input />
          </Form.Item>
        </>
      ),
    },
    {
      title: '账号映射',
      children: (
        <>
          <Row gutter={16}>
            <Col xs={24} md={12}>
              <Form.Item
                name="userMatchingMode"
                label="账号匹配策略"
                extra="默认仅按外部唯一标识匹配；开启邮箱关联时仍会跳过管理员等特权账号及曾解除绑定的账号。"
              >
                <Select options={LOGIN_USER_MATCHING_MODE_OPTIONS} />
              </Form.Item>
            </Col>
            <Col xs={24} md={12}>
              <Form.Item name="scopes" label="Scopes">
                <TagSelect mode="tags" placeholder="openid / profile / email" />
              </Form.Item>
            </Col>
            <Col xs={24} md={12}>
              <Form.Item name="defaultRoles" label="默认角色">
                <TagSelect mode="tags" options={roleOptions} placeholder="选择默认角色" />
              </Form.Item>
            </Col>
          </Row>
          <Row gutter={16}>
            <Col xs={24} md={12}>
              <Form.Item name="syncRolesOnLogin" label="登录补充角色" valuePropName="checked">
                <Switch />
              </Form.Item>
            </Col>
            <Col xs={24} md={12}>
              <Form.Item name="syncOrgsOnLogin" label="登录补充组织" valuePropName="checked">
                <Switch />
              </Form.Item>
            </Col>
            {syncRolesOnLogin ? (
              <>
                <Col xs={24} md={12}>
                  <Form.Item name="roleField" label="角色字段">
                    <Input placeholder="roles / role_ids / realm_access.roles" />
                  </Form.Item>
                </Col>
                <Col xs={24} md={12}>
                  <Form.Item name="roleSyncMode" label="角色模式">
                    <Select options={LOGIN_SYNC_MODE_OPTIONS} />
                  </Form.Item>
                </Col>
                <Col xs={24}>
                  <Form.Item
                    name="allowedSyncRoles"
                    label="允许同步角色白名单"
                    extra="留空时会自动拦截特权角色；配置后仅允许同步白名单内的角色。"
                  >
                    <TagSelect
                      mode="tags"
                      options={roleOptions}
                      placeholder="选择或输入允许外部登录源同步的角色"
                    />
                  </Form.Item>
                </Col>
              </>
            ) : null}
            {syncOrgsOnLogin ? (
              <>
                <Col xs={24} md={12}>
                  <Form.Item name="organizationField" label="组织字段">
                    <Input placeholder="groups / department_ids / department" />
                  </Form.Item>
                </Col>
                <Col xs={24} md={12}>
                  <Form.Item name="orgSyncMode" label="组织模式">
                    <Select options={LOGIN_SYNC_MODE_OPTIONS} />
                  </Form.Item>
                </Col>
              </>
            ) : null}
            <Col xs={24} md={12}>
              <Form.Item name="userIdField" label="用户ID字段">
                <Input placeholder="sub / open_id / unionId / UserId" />
              </Form.Item>
            </Col>
            <Col xs={24} md={12}>
              <Form.Item name="userNameField" label="显示名字段">
                <Input placeholder="name / nick / display_name" />
              </Form.Item>
            </Col>
            <Col xs={24} md={12}>
              <Form.Item name="emailField" label="邮箱字段">
                <Input placeholder="email / enterprise_email" />
              </Form.Item>
            </Col>
            <Col xs={24} md={12}>
              <Form.Item name="phoneField" label="手机号字段">
                <Input placeholder="mobile / phone_number" />
              </Form.Item>
            </Col>
            <Col xs={24} md={12}>
              <Form.Item name="avatarField" label="头像字段">
                <Input placeholder="avatar_url / avatarUrl / picture" />
              </Form.Item>
            </Col>
          </Row>
        </>
      ),
    },
  ]
  const content = (
    <div className="soha-settings-table-section">
      <ReadFeedback query={permissionSnapshotQuery} label="权限" />
      <ReadFeedback query={identityQuery} label="登录设置" canRead={canViewLoginSettings} />
      <ReadFeedback query={runtimeQuery} label="登录运行能力" canRead={canViewLoginSettings} />
      <ReadFeedback
        query={rolesQuery}
        label="可选角色"
        canRead={canViewLoginSettings && canViewRoles}
      />
      {!providerModalVisible ? saveMutation.feedback : null}
      <SettingsAdminTable
        columnSettingPlacement="toolbar"
        toolbarExtra={
          <ManagementTableToolbar>
            <Space size={6}>
              <Switch
                size="small"
                checked={settings?.localPasswordLoginEnabled ?? true}
                aria-label="本地账号密码登录"
                disabled={!canManageLoginSettings || blocked}
                loading={saveMutation.isPending}
                onChange={(checked) =>
                  saveIdentity({
                    values: {
                      providers,
                      defaultProviderId: settings?.defaultProviderId,
                      localPasswordLoginEnabled: checked,
                    },
                    successMessage: checked ? '本地账号密码登录已开启' : '本地账号密码登录已关闭',
                  })
                }
              />
              <span>本地账号密码登录</span>
            </Space>
            {canManageLoginSettings ? (
              <Button
                icon={<PlusOutlined />}
                size="small"
                type="primary"
                disabled={blocked}
                onClick={() => {
                  providerForm.resetFields()
                  saveMutation.reset()
                  setNewProviderId(newLoginProviderID())
                  setEditingProvider(null)
                  setProviderStep(0)
                  setProviderModalVisible(true)
                }}
              >
                新增登录源
              </Button>
            ) : null}
            <ManagementDensityButton
              aria-label="切换表格密度"
              tooltip={tableSize === 'small' ? '切换为舒展密度' : '切换为紧凑密度'}
              onClick={() => setTableSize((current) => (current === 'small' ? 'middle' : 'small'))}
            />
            <ManagementRefreshButton
              aria-label="刷新登录源"
              loading={identityQuery.isFetching}
              tooltip="刷新"
              onClick={() => void identityQuery.refetch()}
            />
          </ManagementTableToolbar>
        }
        rowKey="id"
        tableSize={tableSize}
        paginationSummary={(total, range) => (
          <Text type="secondary">
            当前 {range[0]}-{range[1]} / {total} 条
          </Text>
        )}
        dataSource={providers}
        columns={providerColumns}
        empty={
          <ManagementState
            bordered={false}
            compact
            title="暂无登录源配置"
            description="新增登录源后，登录入口会按启用状态展示。"
          />
        }
      />
      <StepFormModal
        closeDisabled={blocked}
        key={editingProvider?.id || 'new-login-provider'}
        contentMaxWidth={680}
        current={providerStep}
        form={providerForm}
        initialValues={providerInitialValues}
        loading={saveMutation.isPending}
        disabled={blocked}
        feedback={saveMutation.feedback}
        open={providerModalVisible && !denied}
        onClose={() => {
          setProviderModalVisible(false)
          setEditingProvider(null)
          setProviderStep(0)
        }}
        onCurrentChange={setProviderStep}
        onFinish={(values) => {
          if (!canManageLoginSettings || blocked) return
          const sourceType = String(values.type || 'oidc')
          if (sourceType === 'saml' && !samlAvailable) {
            void message.error('SAML Runtime 不可用，无法启用或保存该登录源')
            return
          }
          const sourceID = String(values.id || editingProvider?.id || newProviderId).trim()
          const nextProvider = applyProviderPreset(sourceType, {
            ...values,
            id: sourceID,
            redirectUrl: String(values.redirectUrl || defaultRedirectPath(sourceID, sourceType)),
            frontendRedirectUrl: String(
              values.frontendRedirectUrl || defaultFrontendRedirectPath(),
            ),
          })
          const nextProviders = [...providers]
          const index = nextProviders.findIndex((item) => item.id === nextProvider.id)
          if (index >= 0) {
            nextProviders[index] = nextProvider
          } else {
            nextProviders.push(nextProvider)
          }
          saveIdentity(
            {
              values: {
                providers: nextProviders,
                defaultProviderId: settings?.defaultProviderId || nextProvider.id,
              },
              successMessage: editingProvider ? '登录源已保存' : '登录源已新增',
            },
            () => {
              providerForm.resetFields()
              setProviderModalVisible(false)
              setEditingProvider(null)
              setProviderStep(0)
            },
          )
        }}
        steps={providerSteps}
        title={editingProvider ? '编辑登录源' : '新增登录源'}
        width={760}
      />
    </div>
  )

  if (embedded) {
    return content
  }

  return <div className="soha-page">{content}</div>
}
