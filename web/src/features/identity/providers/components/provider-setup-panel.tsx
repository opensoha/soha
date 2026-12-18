import { ContextFeedback } from '@/components/context-feedback'
import { ManagementIconButton, ManagementState } from '@/components/management-list'
import { ReadFeedback } from '@/components/request-feedback'
import { StatusTag } from '@/components/status-tag'
import { useI18n } from '@/i18n'
import { isApiError } from '@/services/api-error'
import { readableQueryData } from '@/utils/query-feedback'
import { useQuery } from '@tanstack/react-query'
import { Button, Descriptions, Space, Typography } from 'antd'
import { identityProviderQueries } from '../queries'
import type { IdentityProvider } from '../types'
import { ProxySetupPanel } from './proxy-setup-panel'
import { AnimatedIcon } from '@/components/animated-icon'
const issues: Record<string, string> = {
  public_url_unconfigured: '尚未设置 Soha 公开访问地址，请在系统设置中配置。',
  remote_public_url_requires_https: '远程节点的登录回跳要求 Soha 公开访问地址使用 HTTPS。',
  outpost_identity_header_unsupported:
    '远程节点只支持默认 X-Soha 身份头、Remote-*、X-Forwarded-* 及 X-Auth-Request-User、Email、Groups。请调整身份头映射。',
  oidc_client_missing: '尚未创建 OIDC 客户端。',
  saml_sp_configuration_incomplete: 'SAML 服务提供方配置不完整。',
  proxy_external_host_missing: '尚未配置受保护域名。',
  proxy_reverse_proxy_retired: '历史 reverse_proxy 模式已下线，请迁移至 forward_auth_single_app 或 forward_auth_domain。',
  proxy_cookie_domain_required: '同父域模式必须配置覆盖 Soha 与业务域名的 Cookie 域。',
  proxy_cookie_domain_invalid: 'Cookie 域不符合公共后缀规范（PSL），请配置有效的私有父域。',
  proxy_cookie_domain_core_mismatch: 'Cookie 域未覆盖当前 Soha Core 访问域名，将导致登录后循环跳转。',
  proxy_cookie_domain_host_mismatch: 'Cookie 域未覆盖全部外部域名，跨父域应用请改用单应用/跨域模式。',
  proxy_skip_auth_path_invalid: '免认证路径必须以 / 开头且不可包含非法路径段。',
  outpost_missing: '绑定的接入节点不存在，请重新选择。',
  outpost_offline: '绑定的远程接入节点当前不在线，请检查节点运行状态。',
  outpost_forward_auth_url_missing: '请为远程节点配置完整的 Forward Auth 地址。',
  signing_key_unconfigured: '控制面尚未配置远程节点的签名密钥。',
}
const endpointLabels = {
  issuer: 'Issuer',
  discoveryUrl: 'OpenID configuration',
  authorizationUrl: 'Authorization endpoint',
  tokenUrl: 'Token endpoint',
  userInfoUrl: 'UserInfo endpoint',
  jwksUrl: 'Signing public keys (JWKS)',
  logoutUrl: 'Logout endpoint',
  samlMetadataUrl: 'SAML Metadata',
  samlSSOUrl: 'SAML SSO',
}
const endpointKeys = Object.keys(endpointLabels) as (keyof typeof endpointLabels)[]
export function ProviderSetupPanel({ provider }: { provider: IdentityProvider }) {
  const { t } = useI18n()
  const query = useQuery(identityProviderQueries.setup(provider.id))
  const visibleQueryData = query.isEnabled === false ? undefined : readableQueryData(query)
  if (query.isPending) return <ManagementState kind="loading" compact />
  if (!visibleQueryData)
    return (
      <>
        <ReadFeedback canRead={query.isEnabled} query={query} label="接入配置" />
        <Button
          disabled={query.isEnabled === false}
          loading={query.isFetching}
          onClick={() => void query.refetch()}
        >
          重新读取配置
        </Button>
      </>
    )
  const setup = visibleQueryData as typeof visibleQueryData & {
    migrationRequired?: boolean
    outpostRuntimeStatus?: string
    outpostRuntimeReason?: string
  }
  return (
    <div className="soha-identity-provider-setup">
      <ReadFeedback canRead={query.isEnabled} query={query} label="当前记录" />

      <div className="soha-identity-provider-setup-summary">
        <Space size={4} wrap>
          <StatusTag
            value={setup.configurationStatus === 'complete' ? 'success' : 'warning'}
            label={t(
              `identity.providers.setup.${setup.configurationStatus === 'complete' ? 'complete' : 'incomplete'}`,
            )}
          />
          {setup.outpostRuntimeStatus ? (
            <StatusTag
              value={setup.outpostRuntimeStatus === 'available' ? 'success' : 'warning'}
              label={`Outpost: ${setup.outpostRuntimeStatus}`}
            />
          ) : null}
          <ManagementIconButton
            aria-label={t('identity.providers.setup.statusHelp')}
            tooltip={t('identity.providers.setup.statusHint')}
            icon={<AnimatedIcon name="circle-help" />}
          />
          <Button
            disabled={query.isEnabled === false}
            loading={query.isFetching}
            onClick={() => void query.refetch()}
          >
            重新读取配置
          </Button>
        </Space>
      </div>
      {setup.migrationRequired ? (
        <ContextFeedback
          showIcon
          type="warning"
          title="需要迁移 Proxy 接入模式"
          description="当前 Provider 仍使用已下线的 reverse_proxy 模式。请编辑该 Provider 并切换为 forward_auth_single_app（单应用/跨域）或 forward_auth_domain（同父域单点）。"
        />
      ) : null}
      {setup.outpostRuntimeStatus && setup.outpostRuntimeStatus !== 'available' && setup.outpostRuntimeReason ? (
        <ContextFeedback
          showIcon
          type="warning"
          title="Outpost 运行状态异常"
          description={setup.outpostRuntimeReason}
        />
      ) : null}
      <ContextFeedback
        showIcon
        type="info"
        title="真实接入验证需在业务应用中完成"
        description="此处检查已保存配置的完整性，不执行真实登录。请在业务应用验证登录、无权拒绝和注销后的会话；修改回调、证书或网关配置后需要重新验证。此页面不保存验证结果。"
      />
      {setup.issues.map((issue) => (
        <Typography.Paragraph key={issue} type="warning">
          {issues[issue] ?? issue}
        </Typography.Paragraph>
      ))}
      {provider.type === 'proxy' ? (
        <ProxySetupPanel provider={provider} setup={setup} />
      ) : (
        <Descriptions
          bordered
          column={1}
          size="small"
          styles={{ label: { width: 160 }, content: { overflowWrap: 'anywhere' } }}
          items={endpointKeys
            .filter((key) => setup.endpoints[key])
            .map((key) => ({
              key,
              label: t(`identity.providers.endpoint.${key}`, endpointLabels[key]),
              children: (
                <Typography.Text copyable={{ text: setup.endpoints[key] }}>
                  {setup.endpoints[key]}
                </Typography.Text>
              ),
            }))}
        />
      )}
    </div>
  )
}
export function ProviderConfigurationStatus({ providerId }: { providerId: string }) {
  const { t } = useI18n()
  const query = useQuery(identityProviderQueries.setup(providerId))
  const visibleQueryData = query.isEnabled === false ? undefined : readableQueryData(query)
  if (query.isPending) return <Typography.Text type="secondary">检查中</Typography.Text>
  if (query.isError)
    return (
      <Typography.Text type="danger">
        {isApiError(query.error) && query.error.status === 403 ? '无查看权限' : '检查失败'}
      </Typography.Text>
    )
  if (!visibleQueryData) return <Typography.Text type="secondary">状态不可用</Typography.Text>
  const setup = visibleQueryData
  return (
    <Typography.Text type={setup.configurationStatus === 'complete' ? 'secondary' : 'warning'}>
      {t(
        `identity.providers.setup.${setup.configurationStatus === 'complete' ? 'complete' : 'incomplete'}`,
      )}
    </Typography.Text>
  )
}
