import { ContextFeedback } from '@/components/context-feedback'
import { operationModalStyles, viewportModalStyle } from '@/components/modal-styles'
import { useI18n } from '@/i18n'
import { App, Button, Collapse, Form, Input, Modal, Select, Switch } from 'antd'
import type { ReactNode } from 'react'
import { useEffect } from 'react'
import {
  defaultProviderValues,
  defaultProxyHeaders,
  providerInputFromValues,
  providerTypeOptions,
  providerValuesFor,
  proxyModeOptions,
  SAML_NAME_ID_FORMAT_OPTIONS,
  type ProviderFormValues,
  type ProxyMode,
} from '../provider-form-model'
import type { IdentityProvider, IdentityProviderInput, IdentityRuntimeProviderType } from '../types'
interface ProviderFormModalProps {
  feedback?: ReactNode
  blocked?: boolean
  applicationOptions: Array<{
    label: string
    value: string
  }>
  applicationsLoading: boolean
  editing: IdentityProvider | null
  onCancel: () => void
  onProviderTypeChange: (providerType: IdentityRuntimeProviderType) => void
  onSubmit: (input: IdentityProviderInput) => void
  open: boolean
  outpostLoading: boolean
  outpostOptions: Array<{
    label: string
    value: string
  }>
  providerType: IdentityRuntimeProviderType
  samlAvailable: boolean
  samlUnavailableReason?: string
  submitting: boolean
  initialApplicationId?: string
  lockedType?: IdentityRuntimeProviderType
  title?: string
}
function SAMLConfigFields() {
  return (
    <div className="soha-identity-provider-config-section">
      <div className="soha-identity-provider-section-title">SAML Service Provider</div>
      <div className="soha-identity-provider-form-grid">
        <Form.Item label="Entity ID" name="samlEntityId" rules={[{ required: true }]}>
          <Input placeholder="https://grafana.example/saml/metadata" />
        </Form.Item>
        <Form.Item label="NameID format" name="samlNameIdFormat">
          <Select options={SAML_NAME_ID_FORMAT_OPTIONS} />
        </Form.Item>
        <Form.Item label="ACS URLs" name="samlAcsUrls" rules={[{ required: true }]}>
          <Select mode="tags" placeholder="http://grafana.internal/saml/acs" />
        </Form.Item>
      </div>
      <Form.Item
        label="Require signed AuthnRequest"
        name="samlWantAuthnRequestsSigned"
        valuePropName="checked"
      >
        <Switch />
      </Form.Item>
      <Form.Item label="SP certificate (PEM)" name="samlSpCertificatePem">
        <Input.TextArea autoSize={{ minRows: 3, maxRows: 8 }} />
      </Form.Item>
      <Form.Item label="Attribute mappings JSON" name="samlAttributeMappingsJson">
        <Input.TextArea autoSize={{ minRows: 3, maxRows: 8 }} />
      </Form.Item>
    </div>
  )
}
function ProxyConfigFields({
  outpostLoading,
  outpostOptions,
}: Pick<ProviderFormModalProps, 'outpostLoading' | 'outpostOptions'>) {
  const { localeCode } = useI18n()
  const zh = localeCode === 'zh_CN'
  const proxyMode = (Form.useWatch('proxyMode') as ProxyMode | undefined) ?? 'forward_auth'
  return (
    <div className="soha-identity-provider-config-section">
      <div className="soha-identity-provider-section-title">
        {zh ? 'Proxy 运行配置' : 'Proxy runtime'}
      </div>
      <div className="soha-identity-provider-form-grid">
        <Form.Item
          label={zh ? '外部域名' : 'External hosts'}
          name="proxyExternalHosts"
          rules={[{ required: true, message: '至少配置一个 External host' }]}
        >
          <Select mode="tags" placeholder="grafana.example.com" tokenSeparators={[',']} />
        </Form.Item>
        <Form.Item label={zh ? '上游地址（用于生成反代配置）' : 'Upstream URL'} name="proxyUpstreamUrl">
          <Input placeholder="http://grafana.monitoring.svc:3000" />
        </Form.Item>
        <Form.Item label={zh ? '模式' : 'Mode'} name="proxyMode">
          <Select
            options={proxyModeOptions.map((option) => ({
              ...option,
              label:
                option.value === 'forward_auth_domain'
                  ? zh
                    ? 'Forward auth（同父域单点）'
                    : option.label
                  : zh
                    ? 'Forward auth（单应用 / 跨域）'
                    : option.label,
            }))}
          />
        </Form.Item>
        {proxyMode === 'forward_auth_domain' ? (
          <Form.Item
            label={zh ? 'Cookie 域' : 'Cookie domain'}
            name="proxyCookieDomain"
            rules={[
              {
                required: true,
                message: zh
                  ? '同父域模式必须填写覆盖 Soha 与应用的 Cookie 域'
                  : 'Cookie domain is required for shared parent domain mode',
              },
            ]}
          >
            <Input placeholder="example.com" />
          </Form.Item>
        ) : null}
        <Form.Item label={zh ? '受保护路径前缀' : 'Protected path prefix'} name="proxyPathPrefix">
          <Input placeholder="/" />
        </Form.Item>
        <Form.Item label="Outpost" name="proxyOutpostId">
          <Select
            allowClear
            loading={outpostLoading}
            options={outpostOptions}
            placeholder={zh ? '内置 forward-auth' : 'Embedded forward-auth'}
            showSearch={{ optionFilterProp: 'label' }}
          />
        </Form.Item>
      </div>

      <Form.Item label={zh ? '免认证路径' : 'Skip auth paths'} name="proxySkipAuthPaths">
        <Select mode="tags" placeholder="/healthz, /public" tokenSeparators={[',']} />
      </Form.Item>

      <Form.Item
        label={zh ? '启用 WebSocket' : 'WebSocket enabled'}
        name="proxyWebsocketEnabled"
        valuePropName="checked"
      >
        <Switch />
      </Form.Item>

      <div className="soha-identity-provider-section-title">
        {zh ? '身份请求头' : 'Identity headers'}
      </div>
      <div className="soha-identity-provider-form-grid is-three">
        <Form.Item label="User header" name="proxyHeaderUser">
          <Input placeholder={defaultProxyHeaders.user} />
        </Form.Item>
        <Form.Item label="User ID header" name="proxyHeaderUserId">
          <Input placeholder={defaultProxyHeaders.userId} />
        </Form.Item>
        <Form.Item label="Name header" name="proxyHeaderName">
          <Input placeholder={defaultProxyHeaders.name} />
        </Form.Item>
        <Form.Item label="Email header" name="proxyHeaderEmail">
          <Input placeholder={defaultProxyHeaders.email} />
        </Form.Item>
        <Form.Item label="Roles header" name="proxyHeaderRoles">
          <Input placeholder={defaultProxyHeaders.roles} />
        </Form.Item>
        <Form.Item label="Teams header" name="proxyHeaderTeams">
          <Input placeholder={defaultProxyHeaders.teams} />
        </Form.Item>
        <Form.Item label="Groups header" name="proxyHeaderGroups">
          <Input placeholder={defaultProxyHeaders.groups} />
        </Form.Item>
        <Form.Item label="Projects header" name="proxyHeaderProjects">
          <Input placeholder={defaultProxyHeaders.projects} />
        </Form.Item>
        <Form.Item label="Tags header" name="proxyHeaderTags">
          <Input placeholder={defaultProxyHeaders.tags} />
        </Form.Item>
      </div>
    </div>
  )
}
export function ProviderFormModal({
  feedback,
  blocked = false,
  applicationOptions,
  applicationsLoading,
  editing,
  onCancel,
  onProviderTypeChange,
  onSubmit,
  open,
  outpostLoading,
  outpostOptions,
  providerType,
  samlAvailable,
  samlUnavailableReason,
  submitting,
  initialApplicationId,
  lockedType,
  title,
}: ProviderFormModalProps) {
  const { message } = App.useApp()
  const { localeCode } = useI18n()
  const zh = localeCode === 'zh_CN'
  const [form] = Form.useForm<ProviderFormValues>()
  useEffect(() => {
    if (!open) return
    const values = editing
      ? providerValuesFor(editing)
      : {
          ...defaultProviderValues(),
          applicationId: initialApplicationId ?? '',
          type: lockedType ?? 'oidc',
        }
    form.setFieldsValue(values)
    onProviderTypeChange(values.type)
  }, [editing, form, initialApplicationId, lockedType, onProviderTypeChange, open])
  const submit = (values: ProviderFormValues) => {
    try {
      onSubmit(providerInputFromValues(values))
    } catch (error) {
      message.error(error instanceof Error ? error.message : String(error))
    }
  }
  return (
    <Modal
      destroyOnHidden
      footer={null}
      onCancel={onCancel}
      open={open}
      title={
        title ??
        (editing ? (zh ? '编辑 Provider' : 'Edit Provider') : zh ? '新建 Provider' : 'New Provider')
      }
      width={860}
      style={viewportModalStyle}
      styles={operationModalStyles}
      closable={!blocked}
      okButtonProps={{ disabled: blocked }}
      cancelButtonProps={{ disabled: blocked }}
    >
      {feedback}

      <Form
        form={form}
        className="soha-identity-provider-form"
        initialValues={defaultProviderValues()}
        layout="vertical"
        onFinish={submit}
        onValuesChange={(changedValues: Partial<ProviderFormValues>) => {
          if (changedValues.type) onProviderTypeChange(changedValues.type)
        }}
        disabled={blocked}
      >
        <div className="soha-identity-provider-form-grid">
          <Form.Item
            label={zh ? '名称' : 'Name'}
            name="name"
            rules={[{ required: true, message: '请输入 Provider 名称' }]}
          >
            <Input placeholder="Example OIDC Provider" />
          </Form.Item>
          <Form.Item
            label={zh ? '应用' : 'Application'}
            name="applicationId"
            rules={[{ required: true, message: '请选择应用' }]}
          >
            <Select
              disabled={blocked || (!editing && Boolean(initialApplicationId))}
              loading={applicationsLoading}
              options={applicationOptions}
              placeholder="选择下游应用"
              showSearch={{ optionFilterProp: 'label' }}
            />
          </Form.Item>
          <Form.Item label={zh ? '类型' : 'Type'} name="type">
            <Select
              disabled={blocked || Boolean(editing) || Boolean(lockedType)}
              options={providerTypeOptions.map((option) => ({
                ...option,
                disabled: option.value === 'saml' && !samlAvailable && editing?.type !== 'saml',
              }))}
            />
          </Form.Item>
          <Form.Item label={zh ? '启用认证' : 'Enabled'} name="enabled" valuePropName="checked">
            <Switch />
          </Form.Item>
        </div>

        {editing?.type === 'proxy' &&
        typeof editing.config?.mode === 'string' &&
        editing.config.mode === 'reverse_proxy' ? (
          <ContextFeedback
            showIcon
            type="warning"
            title={zh ? '历史 reverse_proxy 模式已下线，请迁移' : 'Legacy reverse_proxy mode requires migration'}
            description={
              zh
                ? '保存此表单将迁移到受支持的 Forward Auth（单应用/跨域 或 同父域单点）模式；请同步更新边缘反代配置。'
                : 'Saving migrates this provider to a supported Forward Auth mode. Update your edge reverse proxy configuration accordingly.'
            }
          />
        ) : null}

        <ProviderConfigFields
          providerType={providerType}
          outpostLoading={outpostLoading}
          outpostOptions={outpostOptions}
          samlAvailable={samlAvailable}
          samlUnavailableReason={samlUnavailableReason}
          editing={Boolean(editing)}
        />

        <div className="soha-identity-provider-form-actions">
          <Button onClick={onCancel} disabled={blocked}>
            {zh ? '取消' : 'Cancel'}
          </Button>
          <Button
            disabled={blocked || (providerType === 'saml' && !samlAvailable)}
            htmlType="submit"
            loading={submitting}
            type="primary"
          >
            {zh ? '保存' : 'Save'}
          </Button>
        </div>
      </Form>
    </Modal>
  )
}
export function ProviderConfigFields({
  providerType,
  outpostLoading,
  outpostOptions,
  samlAvailable,
  samlUnavailableReason,
  editing = false,
}: Pick<
  ProviderFormModalProps,
  'providerType' | 'outpostLoading' | 'outpostOptions' | 'samlAvailable' | 'samlUnavailableReason'
> & {
  editing?: boolean
}) {
  return (
    <>
      {providerType === 'proxy' ? (
        <ProxyConfigFields outpostLoading={outpostLoading} outpostOptions={outpostOptions} />
      ) : null}

      {providerType === 'saml' ? (
        <>
          {!samlAvailable ? (
            <ContextFeedback
              showIcon
              title="SAML runtime unavailable"
              description={samlUnavailableReason || 'The server has not enabled SAML providers.'}
              type="warning"
            />
          ) : null}
          <SAMLConfigFields />
        </>
      ) : null}

      <Collapse
        items={[
          {
            key: 'advanced',
            label: '高级配置',
            forceRender: true,
            children: (
              <div className="soha-identity-provider-json-grid">
                <Form.Item
                  label={providerType === 'oidc' ? 'Config JSON' : 'Advanced config JSON'}
                  name="configJson"
                >
                  <Input.TextArea autoSize={{ minRows: 5, maxRows: 10 }} />
                </Form.Item>
                <Form.Item
                  label="Secret refs JSON"
                  name="secretRefsJson"
                  tooltip={editing ? 'Leave blank to keep configured references' : undefined}
                >
                  <Input.TextArea autoSize={{ minRows: 5, maxRows: 10 }} />
                </Form.Item>
              </div>
            ),
          },
        ]}
      />
    </>
  )
}
