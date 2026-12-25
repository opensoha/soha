import { useI18n } from '@/i18n'
import { readableQueryData } from '@/utils/query-feedback'
import { AnimatedIcon } from '@/components/animated-icon'
import type { NetworkVPNSubnetMapping } from '@opensoha/contracts/gen/ts/sohaapi'
import { useQuery } from '@tanstack/react-query'
import { Button, Card, Flex, Form, Input, Select, Switch, Typography } from 'antd'
import { networkAccessQueries } from './queries'
import {
  checkSubnetMapping,
  findVirtualCidrConflict,
  isFakeIpCidr,
  parseCidr,
} from './subnet-mapping'

const EMPTY_MAPPING: NetworkVPNSubnetMapping = {
  siteId: '',
  realCidr: '',
  virtualCidr: '',
  primaryForRawCidr: false,
}

export function VPNSubnetMappingsField({ can }: { can: (key: string) => boolean }) {
  const { localeCode } = useI18n()
  const text = (zh: string, en: string) => (localeCode === 'zh_CN' ? zh : en)
  const form = Form.useFormInstance()
  const mappings = Form.useWatch('subnetMappings', form) as NetworkVPNSubnetMapping[] | undefined
  const sites = useQuery(
    networkAccessQueries.sites({ limit: 200 }, can('network_access.sites.view')),
  )
  const siteOptions = (readableQueryData(sites) ?? []).map((site) => ({
    value: site.id,
    label: site.name,
  }))

  const subnetFormatError = text(
    '请输入合法 CIDR，例如 192.168.1.0/24 或 2001:db8::/32',
    'Enter a valid CIDR such as 192.168.1.0/24 or 2001:db8::/32',
  )

  function validateReal(_: unknown, value?: string) {
    const trimmed = (value ?? '').trim()
    if (!trimmed || parseCidr(trimmed)) return Promise.resolve()
    return Promise.reject(new Error(subnetFormatError))
  }

  function validateVirtual(index: number) {
    return (_: unknown, value?: string) => {
      const virtual = (value ?? '').trim()
      if (!virtual) return Promise.resolve()
      const real = String(form.getFieldValue(['subnetMappings', index, 'realCidr']) ?? '')
      const check = checkSubnetMapping(real.trim(), virtual)
      if (check.error === 'invalid-real-cidr') return Promise.resolve()
      if (check.error === 'invalid-virtual-cidr') {
        return Promise.reject(new Error(subnetFormatError))
      }
      if (check.error === 'family-mismatch') {
        return Promise.reject(
          new Error(
            text(
              '虚拟网段必须与原网段使用相同的 IPv4/IPv6 地址族',
              'Virtual and real subnets must use the same IPv4/IPv6 family',
            ),
          ),
        )
      }
      if (check.error === 'prefix-mismatch') {
        return Promise.reject(
          new Error(
            text(
              '虚拟网段前缀长度必须与原网段一致，例如 /24 对应 /24',
              'Virtual prefix length must match the real subnet, such as /24 to /24',
            ),
          ),
        )
      }
      const conflict = findVirtualCidrConflict(form.getFieldValue('subnetMappings'), index)
      if (conflict != null) {
        return Promise.reject(
          new Error(
            text(
              `虚拟网段不能与其他映射重叠（第 ${conflict + 1} 行）`,
              `Virtual subnet overlaps mapping ${conflict + 1}`,
            ),
          ),
        )
      }
      return Promise.resolve()
    }
  }

  return (
    <>
      <Typography.Paragraph type="secondary">
        {text(
          '1:1 主机号保留映射：原网段映射到等前缀长度的虚拟网段，末端主机号保持一致。虚拟网段之间不得重叠，也不要使用 198.18.0.0/15（Mihomo Fake-IP 段）。',
          '1:1 host-preserving mappings: each real subnet maps to an equal-prefix virtual subnet and keeps the host bits. Virtual subnets must not overlap and must not use 198.18.0.0/15 (Mihomo Fake-IP range).',
        )}
      </Typography.Paragraph>
      <Form.List name="subnetMappings">
        {(fields, { add, remove }) => (
          <Flex vertical gap="small">
            {fields.map((field, index) => {
              const realCidr = String(mappings?.[field.name]?.realCidr ?? '')
              const virtualCidr = String(mappings?.[field.name]?.virtualCidr ?? '')
              const fakeIpWarning = isFakeIpCidr(realCidr) || isFakeIpCidr(virtualCidr)
              return (
                <Card
                  key={field.key}
                  size="small"
                  title={text(`映射 ${index + 1}`, `Mapping ${index + 1}`)}
                  extra={
                    <Button
                      danger
                      type="text"
                      size="small"
                      icon={<AnimatedIcon name="trash-2" />}
                      aria-label={text('删除映射', 'Remove mapping')}
                      onClick={() => remove(field.name)}
                    >
                      {text('删除', 'Remove')}
                    </Button>
                  }
                >
                  <Flex wrap gap="small">
                    <Form.Item
                      name={[field.name, 'siteId']}
                      label={text('站点（可选）', 'Site (optional)')}
                      style={{ minWidth: 180, flex: 1 }}
                    >
                      <Select
                        allowClear
                        showSearch={{ optionFilterProp: 'label' }}
                        placeholder={text('冲突站点', 'Conflicting site')}
                        options={siteOptions}
                      />
                    </Form.Item>
                    <Form.Item
                      name={[field.name, 'realCidr']}
                      label={text('冲突原网段', 'Real subnet')}
                      style={{ minWidth: 190 }}
                      rules={[
                        {
                          required: true,
                          message: text(
                            '请输入冲突原网段，例如 192.168.1.0/24',
                            'Enter the real subnet, such as 192.168.1.0/24',
                          ),
                        },
                        { validator: validateReal },
                      ]}
                    >
                      <Input placeholder="192.168.1.0/24" maxLength={64} />
                    </Form.Item>
                    <Form.Item
                      name={[field.name, 'virtualCidr']}
                      label={text('1:1 虚拟网段', 'Virtual subnet')}
                      style={{ minWidth: 190 }}
                      dependencies={[['subnetMappings', field.name, 'realCidr']]}
                      rules={[
                        {
                          required: true,
                          message: text(
                            '请输入虚拟网段，例如 100.96.1.0/24',
                            'Enter the virtual subnet, such as 100.96.1.0/24',
                          ),
                        },
                        { validator: validateVirtual(field.name) },
                      ]}
                      extra={text('保留末位主机号', 'Preserves host bits')}
                    >
                      <Input placeholder="100.96.1.0/24" maxLength={64} />
                    </Form.Item>
                    <Form.Item
                      name={[field.name, 'primaryForRawCidr']}
                      label={text('裸原网段主站点', 'Primary for raw CIDR')}
                      valuePropName="checked"
                      style={{ minWidth: 150 }}
                    >
                      <Switch />
                    </Form.Item>
                    <Form.Item
                      name={[field.name, 'description']}
                      label={text('说明', 'Description')}
                      style={{ minWidth: 220, flex: 1 }}
                    >
                      <Input maxLength={200} />
                    </Form.Item>
                  </Flex>
                  {fakeIpWarning ? (
                    <Typography.Text type="warning">
                      {text(
                        '警告：该网段与 198.18.0.0/15（Mihomo Fake-IP）重叠，可能导致路由或 DNS 冲突。',
                        'Warning: this subnet overlaps 198.18.0.0/15 (Mihomo Fake-IP) and may conflict with routes or DNS.',
                      )}
                    </Typography.Text>
                  ) : null}
                </Card>
              )
            })}
            <Button
              type="dashed"
              block
              icon={<AnimatedIcon name="plus" />}
              disabled={fields.length >= 32}
              onClick={() => add({ ...EMPTY_MAPPING })}
            >
              {text('添加 1:1 网段映射（最多 32 条）', 'Add 1:1 subnet mapping (up to 32)')}
            </Button>
          </Flex>
        )}
      </Form.List>
    </>
  )
}
