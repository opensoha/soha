/** @vitest-environment jsdom */

import { act } from 'react'
import { Form } from 'antd'
import type { FormInstance } from 'antd'
import type { NamePath } from 'antd/es/form/interface'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createRoot } from 'react-dom/client'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import type { NetworkVPNProfileConfig } from '@opensoha/contracts/gen/ts/sohaapi'
import { VPNProfileFields, vpnProfileDefaults } from './vpn-fields'

vi.mock('./queries', () => ({
  networkAccessQueries: {
    sites: () => ({ queryKey: ['mock', 'sites'], queryFn: async () => [], enabled: false }),
    spaces: () => ({ queryKey: ['mock', 'spaces'], queryFn: async () => [], enabled: false }),
    gateways: () => ({ queryKey: ['mock', 'gateways'], queryFn: async () => [], enabled: false }),
    resources: () => ({ queryKey: ['mock', 'resources'], queryFn: async () => [], enabled: false }),
    devices: () => ({ queryKey: ['mock', 'devices'], queryFn: async () => [], enabled: false }),
  },
}))

vi.mock('./vpn-api', () => ({
  vpnKeys: { documents: (kind: string) => ['mock', 'vpn', kind] },
  vpnDocuments: async () => [],
}))

let container: HTMLDivElement
let root: ReturnType<typeof createRoot>
let form: FormInstance<NetworkVPNProfileConfig>

function Harness() {
  const [instance] = Form.useForm<NetworkVPNProfileConfig>()
  form = instance
  return (
    <Form form={instance} layout="vertical" initialValues={vpnProfileDefaults}>
      <VPNProfileFields can={() => false} />
    </Form>
  )
}

async function renderFields() {
  container = document.createElement('div')
  document.body.appendChild(container)
  root = createRoot(container)
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  await act(async () => {
    root.render(
      <QueryClientProvider client={queryClient}>
        <Harness />
      </QueryClientProvider>,
    )
  })
  await act(async () => new Promise((resolve) => window.setTimeout(resolve, 0)))
}

async function setValues(values: Partial<NetworkVPNProfileConfig>) {
  await act(async () => {
    form.setFieldsValue(values as NetworkVPNProfileConfig)
  })
  await act(async () => new Promise((resolve) => window.setTimeout(resolve, 0)))
}

async function validationErrors(names: NamePath[]) {
  let errors: string[] = []
  await act(async () => {
    try {
      await form.validateFields(names)
    } catch (error) {
      errors =
        (error as { errorFields?: Array<{ errors: string[] }> }).errorFields?.flatMap(
          (field) => field.errors,
        ) ?? []
    }
  })
  return errors.join(' | ')
}

describe('VPNProfileFields split-tunnel configuration', () => {
  beforeAll(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
    vi.stubGlobal(
      'ResizeObserver',
      class {
        observe() {}
        unobserve() {}
        disconnect() {}
      },
    )
    Object.defineProperty(window, 'matchMedia', {
      writable: true,
      value: vi.fn(() => ({
        matches: false,
        addListener: vi.fn(),
        removeListener: vi.fn(),
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
      })),
    })
  })

  beforeEach(() => {
    container?.remove()
  })

  afterEach(async () => {
    await act(async () => root?.unmount())
    container?.remove()
  })

  it('renders routing, coexistence, interception and subnet mapping fields', async () => {
    await renderFields()
    expect(container.textContent).toContain('分流模式')
    expect(container.textContent).toContain('VPN + Mihomo 共存策略')
    expect(container.textContent).toContain('流量劫持方式')
    expect(container.textContent).toContain('1:1 主机号保留映射')
    expect(container.textContent).toContain('添加 1:1 网段映射')
  })

  it('accepts the B4 defaults', async () => {
    await renderFields()
    let result: unknown
    await act(async () => {
      result = await form.validateFields([
        'routingMode',
        'coexistencePolicy',
        'interceptionPreference',
      ])
    })
    expect(result).toMatchObject({
      routingMode: 'split',
      coexistencePolicy: 'intersection',
      interceptionPreference: 'auto',
    })
  })

  it.each([
    ['routingMode', 'bogus'],
    ['coexistencePolicy', 'bogus'],
    ['interceptionPreference', 'bogus'],
  ] as const)('rejects unsupported %s values', async (field, value) => {
    await renderFields()
    await setValues({ [field]: value } as Partial<NetworkVPNProfileConfig>)
    expect(await validationErrors([field])).toContain('Unsupported value')
  })

  it('accepts a 1:1 mapping with equal prefix length', async () => {
    await renderFields()
    await setValues({
      subnetMappings: [
        { siteId: 'site-1', realCidr: '192.168.1.0/24', virtualCidr: '100.96.1.0/24' },
      ],
    })
    let result: unknown
    await act(async () => {
      result = await form.validateFields([['subnetMappings', 0, 'virtualCidr']])
    })
    expect(result).toBeTruthy()
  })

  it('rejects a virtual subnet with a different prefix length', async () => {
    await renderFields()
    await setValues({
      subnetMappings: [
        { siteId: 'site-1', realCidr: '192.168.1.0/24', virtualCidr: '100.96.1.0/25' },
      ],
    })
    expect(await validationErrors([['subnetMappings', 0, 'virtualCidr']])).toContain('前缀长度')
  })

  it('rejects a virtual subnet from a different address family', async () => {
    await renderFields()
    await setValues({
      subnetMappings: [
        { siteId: 'site-1', realCidr: '192.168.1.0/24', virtualCidr: '2001:db8::/24' },
      ],
    })
    expect(await validationErrors([['subnetMappings', 0, 'virtualCidr']])).toContain('地址族')
  })

  it('rejects overlapping virtual subnets', async () => {
    await renderFields()
    await setValues({
      subnetMappings: [
        { siteId: 'site-1', realCidr: '192.168.1.0/24', virtualCidr: '100.96.1.0/24' },
        { siteId: 'site-1', realCidr: '192.168.2.0/24', virtualCidr: '100.96.1.0/24' },
      ],
    })
    expect(await validationErrors([['subnetMappings', 1, 'virtualCidr']])).toContain('重叠')
  })

  it('warns when a mapping collides with the Fake-IP range', async () => {
    await renderFields()
    await setValues({
      subnetMappings: [
        { siteId: 'site-1', realCidr: '192.168.1.0/15', virtualCidr: '198.18.0.0/15' },
      ],
    })
    expect(container.textContent).toContain('警告')
    expect(container.textContent).toContain('Fake-IP')
  })
})
