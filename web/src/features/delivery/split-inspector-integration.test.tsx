/** @vitest-environment jsdom */

import { act, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { App as AntdApp } from 'antd'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { SplitCardDrawerHost, useSplitCardDrawerStore } from '@/components/split-card-drawer'
import { usePreferencesStore } from '@/stores/preferences-store'
import { DeliveryBatchPlanDrawer } from './batches/plan-drawer'
import { ArtifactTraceDrawer } from './release-bundles/artifact-trace-drawer'
import { DeliveryAssistDrawer } from './workbench/evidence-layout'

const apiGetMock = vi.hoisted(() => vi.fn().mockResolvedValue({ data: { matches: [] } }))

vi.mock('@/features/auth', () => ({
  hasPermission: () => true,
  usePermissionSnapshot: () => ({ data: { data: { permissionKeys: [] } } }),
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

beforeEach(() => {
  usePreferencesStore.setState({ drawerPresentation: 'split-card' })
  useSplitCardDrawerStore.getState().resetSplitCard()
})

afterEach(async () => {
  await act(async () => {
    roots.splice(0).forEach((root) => root.unmount())
  })
  useSplitCardDrawerStore.getState().resetSplitCard()
  document.body.innerHTML = ''
  vi.clearAllMocks()
})

async function renderWithHost(node: ReactNode) {
  const container = document.createElement('div')
  document.body.appendChild(container)
  const root = createRoot(container)
  roots.push(root)
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  await act(async () => {
    root.render(
      <MemoryRouter>
        <AntdApp>
          <QueryClientProvider client={client}>
            <div className="soha-workspace-body">
              <div className="soha-content">{node}</div>
              <SplitCardDrawerHost />
            </div>
          </QueryClientProvider>
        </AntdApp>
      </MemoryRouter>,
    )
    await Promise.resolve()
  })
  return { container, root }
}

describe('Delivery SplitInspector integration', () => {
  it('docks DeliveryAssistDrawer at 440px and closes cleanly', async () => {
    const onClose = vi.fn()
    const { container } = await renderWithHost(
      <DeliveryAssistDrawer
        open
        onClose={onClose}
        title="网关就绪协助"
        description="检查交付门禁工具"
        capabilities={['delivery.plan']}
        manualTitle="查看文档"
        skillId="delivery-assist"
      />,
    )

    const aside = container.querySelector('aside.soha-split-card-drawer') as HTMLElement | null
    expect(aside).not.toBeNull()
    expect(aside?.hidden).toBe(false)
    expect(aside?.style.flexBasis).toBe('440px')
    expect(aside?.getAttribute('data-testid')).toBe('delivery-assist-inspector')
    expect(aside?.textContent).toContain('网关就绪协助')

    const closeBtn = aside?.querySelector('.soha-split-card-drawer__close-btn') as HTMLButtonElement
    await act(async () => {
      closeBtn.click()
    })
    expect(onClose).toHaveBeenCalledTimes(1)
  })

  it('docks ArtifactTraceDrawer at 440px and closes cleanly', async () => {
    const onClose = vi.fn()
    const { container } = await renderWithHost(
      <ArtifactTraceDrawer sha256="sha256:abcdef123456" onClose={onClose} />,
    )

    const aside = container.querySelector('aside.soha-split-card-drawer') as HTMLElement | null
    expect(aside?.hidden).toBe(false)
    expect(aside?.style.flexBasis).toBe('440px')
    expect(aside?.getAttribute('data-testid')).toBe('delivery-artifact-trace-inspector')
    expect(aside?.textContent).toContain('sha256:abcdef123456')

    const closeBtn = aside?.querySelector('.soha-split-card-drawer__close-btn') as HTMLButtonElement
    await act(async () => {
      closeBtn.click()
    })
    expect(onClose).toHaveBeenCalledTimes(1)
  })

  it('docks DeliveryBatchPlanDrawer with defaultWide and toggles is-wide', async () => {
    const onClose = vi.fn()
    const { container } = await renderWithHost(
      <DeliveryBatchPlanDrawer id="plan-1" onClose={onClose} />,
    )

    const aside = container.querySelector('aside.soha-split-card-drawer') as HTMLElement | null
    expect(aside?.hidden).toBe(false)
    expect(aside?.classList.contains('is-wide')).toBe(true)
    expect(aside?.getAttribute('data-testid')).toBe('delivery-batch-plan-inspector')

    const modeBtn = aside?.querySelector('.soha-split-card-drawer__mode-btn') as HTMLButtonElement
    await act(async () => {
      modeBtn.click()
    })
    expect(aside?.classList.contains('is-wide')).toBe(false)
    expect(aside?.style.flexBasis).toBe('440px')

    await act(async () => {
      modeBtn.click()
    })
    expect(aside?.classList.contains('is-wide')).toBe(true)
  })
})
