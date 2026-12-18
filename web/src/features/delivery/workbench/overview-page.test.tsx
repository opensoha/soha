/** @vitest-environment jsdom */

import { act } from 'react'
import { App as AntdApp } from 'antd'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createRoot } from 'react-dom/client'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { SplitCardDrawerHost, useSplitCardDrawerStore } from '@/components/split-card-drawer'
import { usePreferencesStore } from '@/stores/preferences-store'
import { DeliveryOverviewPage } from './overview-page'

const apiGetMock = vi.hoisted(() => vi.fn())
const permissionState = vi.hoisted(() => ({ keys: [] as string[] }))
beforeEach(() => {
  usePreferencesStore.setState({ drawerPresentation: 'split-card' })
  useSplitCardDrawerStore.getState().resetSplitCard()
  permissionState.keys = [
    'delivery.applications.view',
    'delivery.application-environments.view',
    'delivery.application-services.view',
    'delivery.workflows.view',
    'delivery.release-board.view',
    'delivery.release-bundles.view',
    'delivery.execution-tasks.view',
  ]
})

vi.mock('@/features/auth', () => ({
  hasPermission: (snapshot: { permissionKeys?: string[] } | undefined, permission: string) =>
    snapshot?.permissionKeys?.includes(permission) ?? false,
  usePermissionSnapshot: () => ({
    data: {
      data: {
        permissionKeys: permissionState.keys,
      },
    },
    isError: false,
    isLoading: false,
    refetch: vi.fn(),
  }),
}))

vi.mock('@/services/api-client', () => ({
  api: { get: apiGetMock },
}))

const roots: Array<ReturnType<typeof createRoot>> = []

beforeAll(() => {
  Object.defineProperty(window, 'matchMedia', {
    writable: true,
    value: vi.fn().mockImplementation(() => ({
      matches: false,
      media: '',
      onchange: null,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      dispatchEvent: vi.fn(),
    })),
  })
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
})

afterEach(async () => {
  await act(async () => {
    roots.splice(0).forEach((root) => root.unmount())
  })
  useSplitCardDrawerStore.getState().resetSplitCard()
  document.body.innerHTML = ''
  vi.clearAllMocks()
})

async function renderOverview({ withHost = false } = {}) {
  const container = document.createElement('div')
  document.body.appendChild(container)
  const root = createRoot(container)
  roots.push(root)
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })

  await act(async () => {
    root.render(
      <AntdApp>
        <QueryClientProvider client={queryClient}>
          <MemoryRouter initialEntries={['/delivery/overview']}>
            {withHost ? (
              <div className="soha-workspace-body">
                <div className="soha-content">
                  <Routes>
                    <Route path="/delivery/overview" element={<DeliveryOverviewPage />} />
                    <Route path="/delivery/batches/:batchId" element={<div data-testid="batch-full-route" />} />
                    <Route path="/workflows/:workflowId" element={<div data-testid="workflow-full-route" />} />
                  </Routes>
                </div>
                <SplitCardDrawerHost />
              </div>
            ) : (
              <DeliveryOverviewPage />
            )}
          </MemoryRouter>
        </QueryClientProvider>
      </AntdApp>,
    )
    await Promise.resolve()
    await new Promise((resolve) => setTimeout(resolve, 0))
  })
  await act(async () => {
    await Promise.resolve()
    await new Promise((resolve) => setTimeout(resolve, 0))
  })

  return container
}

const workflow = (id: string, status: string, name: string) => ({
  id,
  kind: 'application',
  createdAt: '2026-09-22T12:00:00Z',
  application: {
    id,
    applicationId: 'app-1',
    workflowName: name,
    status,
    steps: [] as Array<{ name: string; status: string }>,
  },
})

describe('DeliveryOverviewPage', () => {
  it('keeps successful summaries visible and retries the failed source', async () => {
    let failed = true
    apiGetMock.mockImplementation((path: string) => {
      if (path === '/delivery/release-board' && failed)
        return Promise.reject(new Error('request failed'))
      if (path.startsWith('/delivery/execution-history?'))
        return Promise.resolve({ data: { items: [] } })
      return Promise.resolve({ data: [] })
    })
    const container = await renderOverview()

    expect(container.textContent).toContain('待处理记录加载失败')
    expect(container.textContent).toContain('发布目标涉及集群—')
    expect(container.textContent).toContain('应用0')
    expect(container.textContent).toContain('暂无正在运行的记录')

    failed = false
    const retry = [...container.querySelectorAll('button')].find(
      (el) => el.textContent?.replace(/\s/g, '') === '重试',
    )!
    await act(async () => {
      retry.click()
    })
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0))
    })
    expect(container.textContent).toContain('发布目标涉及集群0')
    expect(container.textContent).not.toContain('待处理记录加载失败')
  })

  it('keeps active, waiting and recent distinct and links exact records', async () => {
    const running = workflow('run-live', 'waiting_execution', '正在构建的工作流')
    running.application.steps = [{ name: '构建镜像', status: 'waiting_execution' }]
    const batch = {
      kind: 'batch',
      id: 'batch-live',
      batch: {
        id: 'batch-live',
        status: 'running',
        definition: { name: '多目标交付' },
        targets: [{ target: { applicationId: 'app-1' } }],
        serviceCount: 2,
        nodes: [
          { name: 'build-fingerprint', stage: 'build', status: 'waiting_execution' },
          { name: 'target-1:health', stage: 'health', status: 'running' },
          { name: 'target-2:deploy', stage: 'deploy', status: 'queued' },
        ],
      },
    }
    const waiting = workflow('run-review', 'waiting_approval', '待审核工作流')
    const finished = workflow('run-done', 'succeeded', '已完成工作流')
    apiGetMock.mockImplementation((path: string) => {
      if (path.startsWith('/delivery/execution-history?')) {
        const status = new URLSearchParams(path.split('?')[1]).get('status')
        return Promise.resolve({
          data: {
            items:
              status === 'running'
                ? [running, batch]
                : status === 'approval'
                  ? [waiting]
                  : [running, batch, waiting, finished],
          },
        })
      }
      const data: Record<string, unknown[]> = {
        '/applications': [
          { id: 'app-1', name: 'Payments', serviceCount: 2 },
          { id: 'app-2', name: 'Storefront', serviceCount: 1 },
        ],
        '/delivery/release-board': [
          {
            applicationEnvironmentId: 'blocked',
            applicationId: 'app-1',
            applicationName: 'Payments',
            environmentName: '生产',
            targets: [
              { id: 'target-1', clusterId: 'shared' },
              { id: 'target-2', clusterId: 'shared' },
              { id: 'target-3', clusterId: 'west' },
            ],
            latestExecutionTask: { status: 'failed' },
          },
        ],
      }
      const values = data[path] ?? []
      return Promise.resolve({ data: values })
    })
    const container = await renderOverview()
    const path = (href: string) => container.querySelectorAll(`a[href="${href}"]`)
    expect(path('/workflows/run-live')).toHaveLength(1)
    expect(path('/workflows/run-live')[0].textContent).toContain('等待执行器')
    expect(path('/workflows/run-live')[0].textContent).toContain('当前阶段 构建镜像')
    expect(path('/delivery/batches/batch-live')).toHaveLength(1)
    expect(path('/delivery/batches/batch-live')[0].textContent).toContain('当前阶段 构建 · 就绪')
    expect(path('/delivery/batches/batch-live')[0].textContent).not.toMatch(/target-1:health|部署/)
    expect(path('/workflows/run-review')).toHaveLength(1)
    expect(path('/workflows/run-done')).toHaveLength(1)
    expect(path('/delivery/analysis?applicationEnvironmentId=blocked')).toHaveLength(1)
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 10))
    })
    const statTexts = [...container.querySelectorAll('.soha-delivery-stat-tile')].map(
      (tile) => tile.textContent ?? '',
    )
    expect(statTexts.join('|')).toContain('应用2')
    expect(statTexts.join('|')).toContain('服务3')
    expect(statTexts.join('|')).toContain('发布目标涉及集群2')
    expect(statTexts.join('|')).toContain('正在运行2')
    expect(statTexts.join('|')).toContain('待处理2')
    expect(container.querySelectorAll('.soha-delivery-pipe').length).toBeGreaterThan(0)
    expect(
      apiGetMock.mock.calls.some(([requestPath]) =>
        /^\/applications\/[^/]+\/services$/.test(requestPath),
      ),
    ).toBe(false)
    expect(container.querySelector('[role="combobox"]')).toBeNull()
  })

  it('summarizes service counts for 100 applications without per-application service reads', async () => {
    const applications = Array.from({ length: 100 }, (_, index) => ({
      id: `app-${index}`,
      name: `Application ${index}`,
      serviceCount: index % 3,
    }))
    apiGetMock.mockImplementation((path: string) => {
      if (path === '/applications') return Promise.resolve({ data: applications })
      if (path.startsWith('/delivery/execution-history?'))
        return Promise.resolve({ data: { items: [] } })
      return Promise.resolve({ data: [] })
    })

    const container = await renderOverview()
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 10))
    })

    expect(container.textContent).toContain('应用100')
    expect(container.textContent).toContain('服务99')
    expect(
      apiGetMock.mock.calls.some(([requestPath]) =>
        /^\/applications\/[^/]+\/services$/.test(requestPath),
      ),
    ).toBe(false)
  })

  it('keeps restricted collections out of requests and navigation', async () => {
    permissionState.keys = ['delivery.release-bundles.view']
    apiGetMock.mockResolvedValue({ data: [] })
    const container = await renderOverview()

    expect(apiGetMock.mock.calls.map(([path]) => path)).toEqual(['/delivery/release-bundles'])
    expect(container.textContent).toContain('版本包0')
    expect(container.textContent).not.toContain('最近执行')
    expect(container.querySelector('a[href="/applications"]')).toBeNull()
  })

  it('shows each environment’s own release-board signal and filters the stream', async () => {
    const releaseBoardRows = [
      {
        key: 'prod',
        name: '生产',
        expected: '可推广',
        latestRelease: { status: 'deployed' },
        latestExecutionTask: { status: 'failed', applicationEnvironmentId: 'ae-stage' },
      },
      {
        key: 'stage',
        name: '预发',
        expected: '阻塞',
        latestExecutionTask: { status: 'failed', applicationEnvironmentId: 'ae-stage' },
      },
      {
        key: 'review',
        name: '审批',
        expected: '待审批',
        requiresApproval: true,
        latestWorkflow: { status: 'waiting_approval' },
      },
      {
        key: 'test',
        name: '测试',
        expected: '执行中',
        latestExecutionTask: { status: 'running', applicationEnvironmentId: 'ae-test' },
      },
      {
        key: 'sandbox',
        name: '沙盒',
        expected: '缺少目标',
        targets: [],
      },
      {
        key: 'dev',
        name: '开发',
        expected: '待验证',
        latestBuild: { status: 'running', metadata: { applicationEnvironmentId: 'ae-stage' } },
        latestBundle: { status: 'ready' },
      },
      {
        key: 'qa',
        name: '验收',
        expected: '待执行',
        latestWorkflow: {
          status: 'new_provider_status',
          nodeRuns: [{ type: 'smoke_test' }],
        },
      },
    ]
    apiGetMock.mockImplementation((path: string) => {
      if (path.startsWith('/delivery/execution-history?')) {
        return Promise.resolve({ data: { items: [] } })
      }
      if (path === '/delivery/release-board') {
        return Promise.resolve({
          data: releaseBoardRows.map(({ key, name, expected: _expected, ...signal }) => ({
            applicationEnvironmentId: `ae-${key}`,
            applicationId: 'app-1',
            applicationName: 'Payments',
            environmentId: `env-${key}`,
            environmentKey: key,
            environmentName: name,
            requiresApproval: false,
            targets: [{ id: `target-${key}` }],
            ...signal,
          })),
        })
      }
      return Promise.resolve({ data: [] })
    })

    const container = await renderOverview()
    const streamTab = [...container.querySelectorAll('.ant-segmented-item-label')].find(
      (el) => el.textContent === '流线预览',
    ) as HTMLElement | undefined
    expect(streamTab).toBeDefined()

    await act(async () => {
      streamTab?.click()
      await new Promise((resolve) => setTimeout(resolve, 20))
    })

    const stream = container.querySelector('.soha-delivery-stream')!
    const nodeLabels = () =>
      [...stream.querySelectorAll('.soha-delivery-stream__node-group')].map((node) =>
        node.getAttribute('aria-label'),
      )
    expect(nodeLabels()).toEqual(
      releaseBoardRows.map(({ name, expected }) => `Payments · ${name}，状态 ${expected}`),
    )

    const combo = container.querySelector('[role="combobox"]') as HTMLElement | null
    expect(combo).not.toBeNull()
    await act(async () => {
      combo?.dispatchEvent(new MouseEvent('mousedown', { bubbles: true }))
      await Promise.resolve()
    })
    const stagingOpt = [...document.querySelectorAll('.ant-select-item-option')].find((el) =>
      el.textContent?.includes('预发'),
    ) as HTMLElement | undefined
    await act(async () => {
      stagingOpt?.click()
      await Promise.resolve()
    })
    expect(nodeLabels()).toEqual(['Payments · 预发，状态 阻塞'])
  })

  it('shows empty state in DeliveryStreamView when release board has no entries', async () => {
    apiGetMock.mockResolvedValue({ data: { items: [] } })
    apiGetMock.mockImplementation((path: string) => {
      if (path.startsWith('/delivery/execution-history?')) {
        return Promise.resolve({ data: { items: [] } })
      }
      return Promise.resolve({ data: [] })
    })

    const container = await renderOverview()
    const streamTab = [...container.querySelectorAll('.ant-segmented-item-label')].find(
      (el) => el.textContent === '流线预览',
    ) as HTMLElement | undefined
    await act(async () => {
      streamTab?.click()
      await new Promise((resolve) => setTimeout(resolve, 20))
    })
    expect(container.querySelector('.soha-delivery-stream')?.textContent).toContain(
      '当前环境下暂无可展示的交付流线',
    )
  })

  it('opens quick-inspect SplitInspector at 440px without unmounting overview', async () => {
    const batch = {
      kind: 'batch',
      id: 'batch-live',
      batch: {
        id: 'batch-live',
        status: 'running',
        definition: { name: '多目标交付' },
        targets: [{ target: { applicationId: 'app-1' } }],
        serviceCount: 2,
        nodes: [{ name: 'build-step', stage: 'build', status: 'running' }],
      },
    }
    apiGetMock.mockImplementation((path: string) => {
      if (path.startsWith('/delivery/execution-history?')) {
        const status = new URLSearchParams(path.split('?')[1]).get('status')
        return Promise.resolve({
          data: { items: status === 'running' ? [batch] : status === 'approval' ? [] : [batch] },
        })
      }
      return Promise.resolve({ data: [] })
    })

    const container = await renderOverview({ withHost: true })
    const inspectBtn = container.querySelector(
      'button[aria-label="速览 多目标交付"]',
    ) as HTMLButtonElement | null
    expect(inspectBtn).not.toBeNull()

    await act(async () => {
      inspectBtn?.click()
      await Promise.resolve()
    })

    const aside = container.querySelector('aside.soha-split-card-drawer') as HTMLElement | null
    expect(aside).not.toBeNull()
    expect(aside?.hidden).toBe(false)
    expect(aside?.style.flexBasis).toBe('440px')
    expect(aside?.getAttribute('data-testid')).toBe('delivery-overview-inspector')
    expect(container.querySelector('.soha-delivery-overview-bar')).not.toBeNull()
    expect(aside?.querySelector('.soha-split-card-drawer__full-btn')).not.toBeNull()
  })
})
