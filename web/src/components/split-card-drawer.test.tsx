/** @vitest-environment jsdom */

import { Form, Input } from 'antd'
import { createContext, StrictMode, useContext, useState, type ReactNode } from 'react'
import { act } from 'react'
import { flushSync } from 'react-dom'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter, Route, Routes, useNavigate } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { useAuthStore } from '@/stores/auth-store'
import { usePreferencesStore } from '@/stores/preferences-store'
import { SplitCardDrawerHost, SplitInspector, useSplitCardDrawerStore } from './split-card-drawer'

const LocalBadgeContext = createContext('default-badge')

vi.mock('@/i18n', () => ({
  useI18n: () => ({
    localeCode: 'zh_CN' as const,
    t: (_key: string, fallback = '') => fallback,
  }),
}))

function RouteHarness() {
  const navigate = useNavigate()
  return (
    <div>
      <button type="button" data-testid="go-clusters" onClick={() => navigate('/clusters')}>
        Go Clusters
      </button>
      <SplitCardDrawerHost />
    </div>
  )
}

describe('SplitCardDrawerHost', () => {
  let container: HTMLDivElement
  let root: Root

  beforeAll(() => {
    ;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true
  })

  beforeEach(() => {
    useSplitCardDrawerStore.getState().resetSplitCard()
    usePreferencesStore.setState({ drawerPresentation: 'split-card' })
    Object.defineProperty(window, 'matchMedia', {
      configurable: true,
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
  })

  afterEach(async () => {
    if (root) {
      await act(async () => {
        root.unmount()
      })
    }
    container?.remove()
    document.body.innerHTML = ''
    useSplitCardDrawerStore.getState().resetSplitCard()
  })

  it('unmounts SplitInspector content on close button click and invokes onClose', async () => {
    const onClose = vi.fn()
    function Harness() {
      const [open, setOpen] = useState(true)
      return (
        <>
          <SplitCardDrawerHost />
          <SplitInspector
            onClose={() => {
              onClose()
              setOpen(false)
            }}
            open={open}
            title="明细面板"
          >
            <div>敏感集群数据</div>
          </SplitInspector>
        </>
      )
    }
    container = document.createElement('div')
    document.body.appendChild(container)
    root = createRoot(container)

    await act(async () => {
      root.render(
        <MemoryRouter initialEntries={['/']}>
          <Harness />
        </MemoryRouter>,
      )
    })

    expect(container.textContent).toContain('敏感集群数据')
    const closeBtn = container.querySelector<HTMLButtonElement>('button[aria-label="关闭右侧卡片"]')
    expect(closeBtn).not.toBeNull()

    await act(async () => {
      closeBtn!.click()
    })

    expect(container.textContent).not.toContain('敏感集群数据')
    expect(useSplitCardDrawerStore.getState().activePortal).toBeNull()
    expect(onClose).toHaveBeenCalledTimes(1)
  })

  it('resets activePortal and hides the inspector host when navigating to another route', async () => {
    container = document.createElement('div')
    document.body.appendChild(container)
    root = createRoot(container)

    await act(async () => {
      root.render(
        <MemoryRouter initialEntries={['/']}>
          <RouteHarness />
          <SplitInspector onClose={vi.fn()} open title="明细面板">
            <div>仅当前页详情</div>
          </SplitInspector>
        </MemoryRouter>,
      )
    })

    const aside = container.querySelector<HTMLElement>('.soha-split-card-drawer')
    expect(aside?.hidden).toBe(false)
    expect(container.textContent).toContain('仅当前页详情')
    const navBtn = container.querySelector<HTMLButtonElement>('button[data-testid="go-clusters"]')
    expect(navBtn).not.toBeNull()

    await act(async () => {
      navBtn!.click()
    })

    expect(aside?.hidden).toBe(true)
    expect(useSplitCardDrawerStore.getState().activePortal).toBeNull()
  })

  it('keeps SplitInspector content mounted when canClose vetoes close button or Escape', async () => {
    const canClose = vi.fn(() => false)
    const onClose = vi.fn()
    container = document.createElement('div')
    document.body.appendChild(container)
    root = createRoot(container)

    await act(async () => {
      root.render(
        <MemoryRouter initialEntries={['/']}>
          <SplitCardDrawerHost />
          <SplitInspector canClose={canClose} onClose={onClose} open title="操作中">
            <div>对象存储操作进行中</div>
          </SplitInspector>
        </MemoryRouter>,
      )
    })

    const closeBtn = container.querySelector<HTMLButtonElement>('button[aria-label="关闭右侧卡片"]')
    expect(closeBtn).not.toBeNull()

    await act(async () => {
      closeBtn!.click()
    })

    await act(async () => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    })

    expect(canClose).toHaveBeenCalledTimes(2)
    expect(onClose).not.toHaveBeenCalled()
    expect(container.textContent).toContain('对象存储操作进行中')
    expect(useSplitCardDrawerStore.getState().activePortal).not.toBeNull()
  })

  it('never leaks SplitInspector content across auth sessionGeneration transitions', async () => {
    container = document.createElement('div')
    document.body.appendChild(container)
    root = createRoot(container)

    await act(async () => {
      root.render(
        <MemoryRouter initialEntries={['/']}>
          <SplitCardDrawerHost />
          <SplitInspector onClose={vi.fn()} open title="租户 A 明细">
            <div>User A secret pod list</div>
          </SplitInspector>
        </MemoryRouter>,
      )
    })

    const aside = container.querySelector<HTMLElement>('.soha-split-card-drawer')
    expect(aside?.hidden).toBe(false)
    expect(container.textContent).toContain('User A secret pod list')

    await act(async () => {
      useAuthStore.setState((state) => ({ sessionGeneration: state.sessionGeneration + 1 }))
    })

    expect(aside?.hidden).toBe(true)
    expect(useSplitCardDrawerStore.getState().activePortal).toBeNull()
  })

  it('portals SplitInspector into SplitCardDrawerHost while preserving local Context and Antd Form state', async () => {
    const onClose = vi.fn()
    const onOpenFull = vi.fn()

    function InspectorContent({ children }: { children?: ReactNode }) {
      const badge = useContext(LocalBadgeContext)
      return (
        <div>
          <span data-testid="ctx-value">{badge}</span>
          {children}
        </div>
      )
    }

    function Harness() {
      const [form] = Form.useForm()
      return (
        <LocalBadgeContext.Provider value="live-context-token">
          <Form form={form}>
            <div className="soha-workspace-body">
              <SplitCardDrawerHost />
            </div>
            <SplitInspector
              ariaLabel="详情检查器"
              dataTestId="delivery-inspector"
              onClose={onClose}
              onOpenFull={onOpenFull}
              open
              title="流水线详情"
              width={440}
            >
              <InspectorContent>
                <Form.Item initialValue="canary-release" label="阶段" name="stage">
                  <Input />
                </Form.Item>
              </InspectorContent>
            </SplitInspector>
          </Form>
        </LocalBadgeContext.Provider>
      )
    }

    container = document.createElement('div')
    document.body.appendChild(container)
    root = createRoot(container)

    await act(async () => {
      root.render(
        <MemoryRouter initialEntries={['/']}>
          <Harness />
        </MemoryRouter>,
      )
    })

    const aside = container.querySelector<HTMLElement>('.soha-split-card-drawer')
    expect(aside).not.toBeNull()
    expect(aside?.hidden).toBe(false)
    expect(aside?.style.flexBasis).toBe('440px')
    expect(aside?.dataset.testid).toBe('delivery-inspector')
    expect(document.body.querySelector('.ant-drawer')).toBeNull()
    expect(aside?.querySelector('[data-testid="ctx-value"]')?.textContent).toBe(
      'live-context-token',
    )
    expect(aside?.querySelector<HTMLInputElement>('input')?.value).toBe('canary-release')

    const widenBtn = aside?.querySelector<HTMLButtonElement>('button[aria-label="加宽分栏"]')
    expect(widenBtn).not.toBeNull()
    await act(async () => {
      widenBtn!.click()
    })
    expect(aside?.classList.contains('is-wide')).toBe(true)

    const fullBtn = aside?.querySelector<HTMLButtonElement>('button[aria-label="打开完整详情页"]')
    expect(fullBtn).not.toBeNull()
    await act(async () => {
      fullBtn!.click()
    })
    expect(onOpenFull).toHaveBeenCalledTimes(1)

    await act(async () => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    })
    expect(onClose).toHaveBeenCalledTimes(1)
  })

  it('skips SplitInspector Escape close when immersive fullscreen is active and falls back to Antd Drawer in narrow/floating modes', async () => {
    const onClose = vi.fn()
    const fullscreenShell = document.createElement('div')
    fullscreenShell.className = 'soha-shell is-immersive-fullscreen'
    document.body.appendChild(fullscreenShell)

    container = document.createElement('div')
    document.body.appendChild(container)
    root = createRoot(container)

    await act(async () => {
      root.render(
        <MemoryRouter initialEntries={['/']}>
          <SplitCardDrawerHost />
          <SplitInspector onClose={onClose} open title="节点详情">
            <div>node-1</div>
          </SplitInspector>
        </MemoryRouter>,
      )
    })

    await act(async () => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    })
    expect(onClose).not.toHaveBeenCalled()

    await act(async () => {
      usePreferencesStore.setState({ drawerPresentation: 'floating' })
    })
    expect(document.body.querySelector('.ant-drawer')).not.toBeNull()

    fullscreenShell.remove()
  })

  it('keeps an initially open SplitInspector visible after navigating to a new route', async () => {
    function NavTest() {
      const navigate = useNavigate()
      return (
        <div>
          <button type="button" data-testid="go-to" onClick={() => navigate('/to')}>
            Go To
          </button>
          <Routes>
            <Route path="/from" element={<div>from</div>} />
            <Route
              path="/to"
              element={
                <SplitInspector
                  open
                  title="Arrived"
                  dataTestId="route-arrived-inspector"
                  onClose={() => {}}
                >
                  <p>Ready</p>
                </SplitInspector>
              }
            />
          </Routes>
          <SplitCardDrawerHost />
        </div>
      )
    }

    container = document.createElement('div')
    document.body.appendChild(container)
    root = createRoot(container)

    await act(async () => {
      root.render(
        <MemoryRouter initialEntries={['/from']}>
          <NavTest />
        </MemoryRouter>,
      )
    })

    await act(async () => {
      container.querySelector<HTMLButtonElement>('[data-testid="go-to"]')?.click()
    })

    const aside = container.querySelector<HTMLElement>(
      '.soha-split-card-drawer[data-testid="route-arrived-inspector"]:not([hidden])',
    )
    expect(aside).not.toBeNull()
    expect(aside?.textContent).toContain('Ready')
  })

  it('restores portalContainer and renders SplitInspector under React 18 StrictMode', async () => {
    function StrictHarness() {
      const [open, setOpen] = useState(false)
      return (
        <div>
          <button type="button" data-testid="strict-open" onClick={() => setOpen(true)}>
            Open
          </button>
          <SplitCardDrawerHost />
          <SplitInspector
            open={open}
            title="Strict Inspector"
            dataTestId="strict-mode-inspector"
            onClose={() => setOpen(false)}
          >
            <p>Strict Content</p>
          </SplitInspector>
        </div>
      )
    }

    container = document.createElement('div')
    document.body.appendChild(container)
    root = createRoot(container)

    await act(async () => {
      root.render(
        <StrictMode>
          <MemoryRouter initialEntries={['/workloads/deployments']}>
            <StrictHarness />
          </MemoryRouter>
        </StrictMode>,
      )
    })

    expect(useSplitCardDrawerStore.getState().portalContainer).not.toBeNull()

    await act(async () => {
      container.querySelector<HTMLButtonElement>('[data-testid="strict-open"]')?.click()
    })

    const aside = container.querySelector<HTMLElement>(
      '.soha-split-card-drawer[data-testid="strict-mode-inspector"]:not([hidden])',
    )
    expect(aside).not.toBeNull()
    expect(aside?.textContent).toContain('Strict Inspector')
    expect(aside?.textContent).toContain('Strict Content')
  })

  it('preserves the same focused form and draft across both width-driven presentation switches', async () => {
    container = document.createElement('div')
    document.body.appendChild(container)
    root = createRoot(container)

    let currentWidth = 900
    await act(async () => {
      root.render(
        <MemoryRouter initialEntries={['/workloads/deployments']}>
          <div className="soha-workspace-body">
            <SplitCardDrawerHost />
            <SplitInspector
              open
              width={400}
              title="Deployment Details"
              dataTestId="budget-inspector"
              onClose={() => {}}
            >
              <Form>
                <Form.Item name="deviceId" label="Device ID">
                  <Input />
                </Form.Item>
              </Form>
            </SplitInspector>
          </div>
        </MemoryRouter>,
      )
    })

    const workspaceEl = container.querySelector<HTMLElement>('.soha-workspace-body')!
    Object.defineProperty(workspaceEl, 'clientWidth', {
      configurable: true,
      get: () => currentWidth,
    })

    await act(async () => {
      window.dispatchEvent(new Event('resize'))
    })

    expect(
      container.querySelector(
        '.soha-split-card-drawer[data-testid="budget-inspector"]:not([hidden])',
      ),
    ).not.toBeNull()
    expect(document.body.querySelector('.ant-drawer-open')).toBeNull()
    const input = container.querySelector<HTMLInputElement>('.soha-split-card-drawer input')!
    await act(async () => {
      input.focus()
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(
        input,
        'vpn-device-draft',
      )
      input.dispatchEvent(new Event('input', { bubbles: true }))
    })
    expect(input.value).toBe('vpn-device-draft')

    currentWidth = 800
    await act(async () => {
      window.dispatchEvent(new Event('resize'))
    })

    expect(container.querySelector('.soha-split-card-drawer')?.hasAttribute('hidden')).toBe(true)
    expect(document.body.querySelector('.ant-drawer-open input')).toBe(input)
    expect(input.value).toBe('vpn-device-draft')
    expect(document.activeElement).toBe(input)

    currentWidth = 900
    await act(async () => {
      window.dispatchEvent(new Event('resize'))
    })

    expect(
      container.querySelector(
        '.soha-split-card-drawer[data-testid="budget-inspector"]:not([hidden])',
      ),
    ).not.toBeNull()
    expect(document.body.querySelector('.ant-drawer-open')).toBeNull()
    expect(container.querySelector('.soha-split-card-drawer input')).toBe(input)
    expect(input.value).toBe('vpn-device-draft')
    expect(document.activeElement).toBe(input)
  })

  it('dismisses a nested floating SplitInspector before the outer docked panel on Escape', async () => {
    const outerClose = vi.fn()
    const innerClose = vi.fn()
    const canClose = vi.fn(() => false)
    function Harness() {
      const [innerOpen, setInnerOpen] = useState(true)
      return (
        <>
          <SplitCardDrawerHost />
          <SplitInspector open title="服务详情" dataTestId="outer-inspector" onClose={outerClose}>
            <div>外层详情内容</div>
            <SplitInspector
              open={innerOpen}
              destroyOnHidden
              title="子配置抽屉"
              dataTestId="inner-inspector"
              canClose={canClose}
              onClose={() => {
                innerClose()
                flushSync(() => setInnerOpen(false))
              }}
            >
              <div>内层浮层内容</div>
            </SplitInspector>
          </SplitInspector>
        </>
      )
    }
    container = document.createElement('div')
    document.body.appendChild(container)
    root = createRoot(container)

    await act(async () => {
      root.render(
        <MemoryRouter initialEntries={['/']}>
          <Harness />
        </MemoryRouter>,
      )
    })

    const outerAside = container.querySelector<HTMLElement>(
      '.soha-split-card-drawer[data-testid="outer-inspector"]:not([hidden])',
    )
    expect(outerAside).not.toBeNull()
    expect(outerAside?.textContent).toContain('外层详情内容')
    expect(document.body.querySelector('.ant-drawer-open')?.textContent).toContain('内层浮层内容')

    const pressEscape = () =>
      act(async () => {
        window.dispatchEvent(
          new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }),
        )
      })

    await pressEscape()
    expect(innerClose).not.toHaveBeenCalled()
    expect(outerClose).not.toHaveBeenCalled()

    canClose.mockReturnValue(true)
    await pressEscape()
    expect(innerClose).toHaveBeenCalledTimes(1)
    expect(document.body.querySelector('.ant-drawer-open')).toBeNull()
    expect(outerClose).not.toHaveBeenCalled()

    await pressEscape()
    expect(outerClose).toHaveBeenCalledTimes(1)
  })
})
