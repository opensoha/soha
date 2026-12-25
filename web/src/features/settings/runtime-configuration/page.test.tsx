/** @vitest-environment jsdom */

import { ApiError } from '@/services/api-error'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App } from 'antd'
import { act, type ComponentProps } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { RuntimeConfigurationPage } from './page'

const mockState = vi.hoisted(() => ({
  permissionKeys: ['settings.runtime-config.view'] as string[],
  apiGetImpl: null as ((path: string) => Promise<unknown>) | null,
  apiPostImpl: null as ((path: string, body?: unknown) => Promise<unknown>) | null,
}))

const feedbackRenders = vi.hoisted(() => ({ count: 0 }))
vi.mock('@/components/request-feedback', async () => {
  const actual = await vi.importActual<typeof import('@/components/request-feedback')>(
    '@/components/request-feedback',
  )
  return {
    ...actual,
    ReadFeedback: (props: ComponentProps<typeof actual.ReadFeedback>) => {
      if (props.label === '运行时配置' && ++feedbackRenders.count > 30)
        throw new Error('Configuration refusal caused a render loop')
      return <actual.ReadFeedback {...props} />
    },
  }
})

vi.mock('@/features/auth', async () => ({
  ...(await vi.importActual<typeof import('@/features/auth')>('@/features/auth')),
  usePermissionSnapshot: () => ({
    data: {
      data: {
        permissionKeys: mockState.permissionKeys,
        visibleMenuIds: [],
        visibleMenus: [],
      },
    },
    isLoading: false,
  }),
}))

vi.mock('@/services/api-client', () => ({
  api: {
    get: vi.fn(async (path: string) => {
      if (mockState.apiGetImpl) return mockState.apiGetImpl(path)
      throw new ApiError(403, 'Configuration refused', { method: 'GET' })
    }),
    getEnvelope: vi.fn(async () => ({ items: [] })),
    post: vi.fn(async (path: string, body?: unknown) => {
      if (mockState.apiPostImpl) return mockState.apiPostImpl(path, body)
      return {}
    }),
  },
}))

const SAMPLE_SNAPSHOT = {
  version: 3,
  activeRevisionId: 'rev-3',
  pendingRestart: true,
  items: [
    {
      key: 'logger.level',
      category: '系统',
      label: '日志级别',
      description: '控制运行期 zap 日志输出级别',
      valueType: 'string',
      effectiveValue: 'debug',
      defaultValue: 'info',
      source: 'runtime_override',
      applyMode: 'hot',
      editable: true,
      sensitive: false,
      pendingRestart: false,
    },
    {
      key: 'swagger.enabled',
      category: '系统',
      label: 'Swagger 文档',
      description: '是否挂载 /swagger/*any',
      valueType: 'boolean',
      effectiveValue: false,
      defaultValue: true,
      source: 'environment',
      applyMode: 'restart',
      editable: false,
      sensitive: false,
      pendingRestart: true,
    },
    {
      key: 'ai_gateway.relay.allow_private_upstream_hosts',
      category: 'AI Gateway',
      label: '允许私有/Fake-IP 上游主机',
      description: '允许访问私网/Fake-IP 上游',
      valueType: 'boolean',
      effectiveValue: false,
      defaultValue: false,
      source: 'default',
      applyMode: 'reconfigure',
      editable: true,
      sensitive: false,
      pendingRestart: false,
    },
  ],
}

let root: Root | undefined
let client: QueryClient | undefined

async function renderPage() {
  const container = document.createElement('div')
  document.body.appendChild(container)
  root = createRoot(container)
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  await act(async () =>
    root?.render(
      <App>
        <QueryClientProvider client={client!}>
          <RuntimeConfigurationPage />
        </QueryClientProvider>
      </App>,
    ),
  )
  return container
}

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
    configurable: true,
    value: vi.fn(() => ({
      matches: false,
      addEventListener() {},
      removeEventListener() {},
      addListener() {},
      removeListener() {},
    })),
  })
})
afterAll(() => vi.unstubAllGlobals())
beforeEach(() => {
  feedbackRenders.count = 0
  mockState.permissionKeys = ['settings.runtime-config.view']
  mockState.apiGetImpl = null
  mockState.apiPostImpl = null
})
afterEach(async () => {
  await act(async () => root?.unmount())
  client?.clear()
  vi.clearAllMocks()
  document.body.innerHTML = ''
})

describe('RuntimeConfigurationPage', () => {
  it('settles a refused configuration read without repeatedly resetting the empty draft', async () => {
    const container = await renderPage()
    await vi.waitFor(async () => {
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 0))
      })
      expect(container.textContent).toContain('运行时配置无访问权限')
    })
    expect(feedbackRenders.count).toBeLessThan(20)
    expect(container.textContent).toContain('Configuration refused')
    expect(container.querySelector('.soha-runtime-config-item')).toBeNull()
  })

  it('supports KPI quick-filters, category rail switching, and enum combobox for logger.level', async () => {
    mockState.permissionKeys = [
      'settings.runtime-config.view',
      'settings.runtime-config.apply',
      'settings.runtime-config.validate',
    ]
    mockState.apiGetImpl = async (path) => {
      if (path.includes('resources')) return { data: { uptimeSeconds: 10 } }
      return { data: SAMPLE_SNAPSHOT }
    }

    const container = await renderPage()
    await vi.waitFor(() => {
      expect(container.querySelectorAll('.soha-runtime-config-item')).toHaveLength(3)
    })

    // Enum Select renders for logger.level
    const loggerSelect = container.querySelector('[aria-label="日志级别"]')
    expect(loggerSelect).not.toBeNull()

    // Click "已启用运行时覆盖" KPI filter -> only logger.level
    const overriddenCard = Array.from(container.querySelectorAll('.soha-runtime-kpi-card')).find(
      (btn) => btn.textContent?.includes('已启用运行时覆盖'),
    ) as HTMLButtonElement
    await act(async () => {
      overriddenCard.click()
    })
    expect(container.querySelectorAll('.soha-runtime-config-item')).toHaveLength(1)
    expect(container.textContent).toContain('logger.level')

    // Click "待重启生效" KPI filter -> only swagger.enabled
    const restartCard = Array.from(container.querySelectorAll('.soha-runtime-kpi-card')).find(
      (btn) => btn.textContent?.includes('待重启生效'),
    ) as HTMLButtonElement
    await act(async () => {
      restartCard.click()
    })
    expect(container.querySelectorAll('.soha-runtime-config-item')).toHaveLength(1)
    expect(container.textContent).toContain('swagger.enabled')

    // Clear quick filter back to all, then click "AI Gateway" category button
    const allCard = container.querySelector('.soha-runtime-kpi-card') as HTMLButtonElement
    await act(async () => {
      allCard.click()
    })
    const aiGatewayNav = Array.from(container.querySelectorAll('.soha-runtime-category-btn')).find(
      (btn) => btn.textContent?.includes('AI Gateway'),
    ) as HTMLButtonElement
    await act(async () => {
      aiGatewayNav.click()
    })
    expect(container.querySelectorAll('.soha-runtime-config-item')).toHaveLength(1)
    expect(container.textContent).toContain('ai_gateway.relay.allow_private_upstream_hosts')
  })

  it('shows high-risk warning in apply preview modal and submits validate + apply', async () => {
    mockState.permissionKeys = [
      'settings.runtime-config.view',
      'settings.runtime-config.apply',
      'settings.runtime-config.validate',
    ]
    mockState.apiGetImpl = async (path) => {
      if (path.includes('resources')) return { data: { uptimeSeconds: 10 } }
      if (path.endsWith('/applications/app-4')) {
        return { data: { id: 'app-4', status: 'applied' } }
      }
      return { data: SAMPLE_SNAPSHOT }
    }
    const postCalls: string[] = []
    mockState.apiPostImpl = async (path) => {
      postCalls.push(path)
      if (path.includes('validate')) return { data: { valid: true, issues: [], changes: [] } }
      return {
        data: {
          revision: { id: 'rev-4', version: 4, status: 'applied', changes: [] },
          application: { id: 'app-4', status: 'applied' },
        },
      }
    }

    const container = await renderPage()
    await vi.waitFor(() => {
      expect(container.querySelectorAll('.soha-runtime-config-item')).toHaveLength(3)
    })

    const riskySwitch = container.querySelector(
      '[aria-label="允许私有/Fake-IP 上游主机"]',
    ) as HTMLButtonElement
    expect(riskySwitch).not.toBeNull()
    await act(async () => {
      riskySwitch.click()
    })

    expect(container.querySelector('.soha-runtime-action-dock')).not.toBeNull()
    const previewBtn = Array.from(
      container.querySelectorAll('.soha-runtime-action-dock button'),
    ).find((btn) => btn.textContent?.includes('预览并应用变更')) as HTMLButtonElement

    await act(async () => {
      previewBtn.click()
    })

    expect(document.body.textContent).toContain('包含高危安全/网络配置变更')

    const confirmBtn = Array.from(document.querySelectorAll('.ant-modal-footer button')).find(
      (btn) => btn.textContent?.includes('校验并应用'),
    ) as HTMLButtonElement
    await act(async () => {
      confirmBtn.click()
      await new Promise((resolve) => setTimeout(resolve, 0))
    })

    expect(postCalls.some((path) => path.includes('validate'))).toBe(true)
    expect(postCalls.some((path) => path.includes('apply'))).toBe(true)
  })

  it('retains a pending draft and submits the reviewed version after a snapshot refresh', async () => {
    mockState.permissionKeys = [
      'settings.runtime-config.view',
      'settings.runtime-config.apply',
      'settings.runtime-config.validate',
    ]
    let version = SAMPLE_SNAPSHOT.version
    mockState.apiGetImpl = async (path) => {
      if (path.includes('resources')) return { data: { uptimeSeconds: 10 } }
      return { data: { ...SAMPLE_SNAPSHOT, version } }
    }
    const postCalls: Array<{ path: string; body: unknown }> = []
    mockState.apiPostImpl = async (path, body) => {
      postCalls.push({ path, body })
      throw new ApiError(409, 'Version conflict', { method: 'POST' })
    }

    const container = await renderPage()
    const option = '[aria-label="允许私有/Fake-IP 上游主机"]'
    await vi.waitFor(() => expect(container.querySelector(option)).not.toBeNull())
    await act(async () => {
      container.querySelector<HTMLButtonElement>(option)?.click()
    })
    version = 4
    await act(async () => {
      await client?.refetchQueries()
    })
    await vi.waitFor(() => expect(container.textContent).toContain('服务端已更新为 v4'))
    expect(container.querySelector(option)?.getAttribute('aria-checked')).toBe('true')
    const preview = Array.from(
      container.querySelectorAll<HTMLButtonElement>('.soha-runtime-action-dock button'),
    ).find((button) => button.textContent === '预览并应用变更')
    await act(async () => preview?.click())
    const confirm = Array.from(
      document.querySelectorAll<HTMLButtonElement>('.ant-modal-footer button'),
    ).find((button) => button.textContent === '校验并应用')
    await act(async () => confirm?.click())
    await vi.waitFor(() =>
      expect(postCalls).toEqual([
        {
          path: '/settings/runtime-config/validate',
          body: expect.objectContaining({ expectedVersion: 3 }),
        },
      ]),
    )
    expect(container.querySelector(option)?.getAttribute('aria-checked')).toBe('true')
    expect(document.body.textContent).toContain('确认应用运行时配置变更')
  })
})
