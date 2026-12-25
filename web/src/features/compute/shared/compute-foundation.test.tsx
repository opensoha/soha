// @vitest-environment jsdom

import { act, useState, type ReactNode } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { App, Button } from 'antd'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  SplitCardDrawerHost,
  SplitInspector,
  useSplitCardDrawerStore,
} from '@/components/split-card-drawer'
import {
  antdSortOrder,
  ComputeFormInspector,
  ComputeFormSection,
  ComputeInteractivePaneBar,
  ComputeListToolbar,
  computeSeverityRank,
  ComputeSplitLink,
  extractTableSort,
  matchesComputeSearch,
  useComputeSplitSelection,
} from '@/features/compute'
import { I18nProvider } from '@/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { usePlatformScopeStore } from '@/stores/platform-scope-store'
import { useSplitDetailStore } from '@/stores/platform-split-detail-store'
import { usePreferencesStore } from '@/stores/preferences-store'

const roots: Root[] = []
const originalClientWidthDescriptor = Object.getOwnPropertyDescriptor(
  HTMLElement.prototype,
  'clientWidth',
)

beforeAll(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  class ResizeObserverMock {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
  vi.stubGlobal('ResizeObserver', ResizeObserverMock)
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
  Object.defineProperty(HTMLElement.prototype, 'clientWidth', {
    configurable: true,
    get() {
      return this.classList?.contains('soha-workspace-body') ? 1200 : 800
    },
  })
})

afterAll(() => {
  if (originalClientWidthDescriptor) {
    Object.defineProperty(HTMLElement.prototype, 'clientWidth', originalClientWidthDescriptor)
  }
})

beforeEach(() => {
  usePreferencesStore.setState({ drawerPresentation: 'split-card', localeCode: 'zh_CN' })
  useAuthStore.setState({ accessToken: 'synthetic-access', sessionGeneration: 1 })
  usePlatformScopeStore.setState({ clusterId: 'cluster-a', namespace: 'default' })
  useSplitDetailStore.getState().clear()
  useSplitCardDrawerStore.getState().resetSplitCard()
})

afterEach(async () => {
  await act(async () => {
    roots.splice(0).forEach((root) => root.unmount())
  })
  useSplitDetailStore.getState().clear()
  useSplitCardDrawerStore.getState().resetSplitCard()
  useAuthStore.getState().clearAuth()
  document.body.innerHTML = ''
})

async function renderNode(node: ReactNode, initialPath = '/compute/virtualization/vms') {
  const container = document.createElement('div')
  document.body.appendChild(container)
  const root = createRoot(container)
  roots.push(root)
  await act(async () => {
    root.render(
      <App>
        <I18nProvider>
          <MemoryRouter initialEntries={[initialPath]}>
            <div className="soha-workspace-body">{node}</div>
          </MemoryRouter>
        </I18nProvider>
      </App>,
    )
  })
  return { container }
}

describe('B2 Compute UI foundation', () => {
  it('renders ComputeListToolbar with single-line search, segments, summary, and actions', async () => {
    const onSearch = vi.fn()
    const { container } = await renderNode(
      <ComputeListToolbar
        search={{ value: '', onChange: onSearch, placeholder: '搜索虚拟机' }}
        segments={{
          value: 'all',
          options: [
            { label: '全部', value: 'all' },
            { label: '运行中', value: 'running' },
          ],
        }}
        summary="共 12 台"
        actions={<Button type="primary">创建虚拟机</Button>}
      />,
    )

    expect(container.querySelector('.soha-compute-toolbar__search input')).not.toBeNull()
    expect(container.querySelector('.ant-segmented')).not.toBeNull()
    expect(container.querySelector('button.soha-compute-filter-btn')).toBeNull()
    expect(container.textContent).toContain('共 12 台')
    expect(container.textContent).toContain('创建虚拟机')
  })

  it('supports inline ComputeListToolbar mode and multi-token fuzzy matchesComputeSearch', async () => {
    const { container } = await renderNode(
      <ComputeListToolbar
        inline
        search={{ value: '', onChange: () => {}, placeholder: '全表模糊搜索' }}
        segments={{
          value: 'all',
          options: [
            { label: '全部', value: 'all' },
            { label: '异常', value: 'abnormal' },
          ],
        }}
      />,
    )
    const toolbar = container.querySelector('.soha-compute-toolbar')
    expect(toolbar?.classList.contains('is-inline')).toBe(true)
    expect(toolbar?.querySelector('.soha-workbench-toolbar__right')).toBeNull()

    const candidate = {
      name: 'prod-pve-01',
      provider: 'PVE',
      labels: ['北京', 'core'],
      meta: { storage: 'local-lvm', enabled: true },
      cpu: 16,
    }
    expect(matchesComputeSearch('', [candidate])).toBe(true)
    expect(matchesComputeSearch('pve 北京 16', [candidate])).toBe(true)
    expect(matchesComputeSearch('LOCAL-LVM prod', [candidate])).toBe(true)
    expect(matchesComputeSearch('pve missing', [candidate])).toBe(false)
  })

  it('normalizes table sort state and ranks severity semantically', () => {
    expect(antdSortOrder('powerState', 'asc', 'powerState')).toBe('ascend')
    expect(antdSortOrder('powerState', 'desc', 'powerState')).toBe('descend')
    expect(antdSortOrder('powerState', 'asc', 'name')).toBeNull()
    expect(extractTableSort({ columnKey: 'status', order: 'ascend' })).toEqual({
      sortBy: 'status',
      sortOrder: 'asc',
    })
    expect(extractTableSort([{ field: 'hostPort', order: 'descend' }])).toEqual({
      sortBy: 'hostPort',
      sortOrder: 'desc',
    })
    expect(extractTableSort({ columnKey: 'status', order: null })).toEqual({})
    expect(computeSeverityRank('failed')).toBeLessThan(computeSeverityRank('degraded'))
    expect(computeSeverityRank('degraded')).toBeLessThan(computeSeverityRank('stopped'))
    expect(computeSeverityRank('stopped')).toBeLessThan(computeSeverityRank('running'))
  })

  it('protects unsaved drafts in ComputeFormInspector and docks without a modal mask', async () => {
    function FormHarness() {
      const [open, setOpen] = useState(true)
      const [dirty, setDirty] = useState(true)
      const [submitting, setSubmitting] = useState(false)
      return (
        <>
          <ComputeFormInspector
            open={open}
            title="调整 VM 规格"
            dirty={dirty}
            submitting={submitting}
            dataTestId="vm-resize-form-inspector"
            onSubmit={() => {}}
            onClose={() => setOpen(false)}
          >
            <ComputeFormSection
              title="高级默认值"
              description="按需展开配置"
              collapsible
              defaultCollapsed
            >
              <div data-testid="advanced-fields">advanced</div>
            </ComputeFormSection>
            <button type="button" data-testid="toggle-dirty" onClick={() => setDirty(false)}>
              Mark clean
            </button>
            <button
              type="button"
              data-testid="toggle-submitting"
              onClick={() => setSubmitting(true)}
            >
              Mark submitting
            </button>
          </ComputeFormInspector>
          <SplitCardDrawerHost />
        </>
      )
    }

    const { container } = await renderNode(<FormHarness />)
    expect(document.body.querySelector('.ant-drawer-mask')).toBeNull()
    expect(container.querySelector('[data-testid="advanced-fields"]')).toBeNull()

    await act(async () => {
      container
        .querySelector<HTMLButtonElement>('button.soha-compute-form-section__toggle')!
        .click()
    })
    expect(container.querySelector('[data-testid="advanced-fields"]')).not.toBeNull()

    await act(async () => {
      container.querySelector<HTMLButtonElement>('button[aria-label="关闭右侧卡片"]')!.click()
    })
    await vi.waitFor(() => {
      expect(document.body.textContent).toContain('放弃未保存的修改？')
    })

    const keepBtn = Array.from(
      document.body.querySelectorAll<HTMLButtonElement>('.ant-modal-confirm-btns button'),
    ).find((button) => button.textContent?.includes('继续编辑'))
    await act(async () => {
      keepBtn!.click()
    })
    expect(container.querySelector('[data-testid="vm-resize-form-inspector"]')).not.toBeNull()

    await act(async () => {
      container.querySelector<HTMLButtonElement>('[data-testid="toggle-submitting"]')!.click()
    })
    await act(async () => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    })
    expect(container.querySelector('[data-testid="vm-resize-form-inspector"]')).not.toBeNull()
  })

  it('renders ComputeInteractivePaneBar only inside SplitInspector and toggles width / full-page', async () => {
    const onOpenFull = vi.fn()
    function InteractiveHarness() {
      return (
        <>
          <div data-testid="outside-bar">
            <ComputeInteractivePaneBar hint="outside" />
          </div>
          <SplitInspector
            open
            title="VNC 控制台"
            dataTestId="interactive-inspector"
            onClose={() => {}}
            onOpenFull={onOpenFull}
          >
            <div data-testid="inside-bar">
              <ComputeInteractivePaneBar hint="窄栏内可直接操作，或切换宽视图" />
            </div>
          </SplitInspector>
          <SplitCardDrawerHost />
        </>
      )
    }

    const { container } = await renderNode(<InteractiveHarness />)
    expect(
      container.querySelector('[data-testid="outside-bar"] .soha-compute-interactive-bar'),
    ).toBeNull()
    const insideBar = container.querySelector(
      '[data-testid="inside-bar"] .soha-compute-interactive-bar',
    )
    expect(insideBar).not.toBeNull()

    const widenBtn = Array.from(insideBar!.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('加宽至 56%'),
    )!
    expect(widenBtn.getAttribute('aria-pressed')).toBe('false')
    await act(async () => {
      widenBtn.click()
    })
    expect(widenBtn.getAttribute('aria-pressed')).toBe('true')
    expect(
      container
        .querySelector('[data-testid="interactive-inspector"]')
        ?.classList.contains('is-wide'),
    ).toBe(true)

    const fullBtn = Array.from(insideBar!.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('打开完整页'),
    )!
    await act(async () => {
      fullBtn.click()
    })
    expect(onOpenFull).toHaveBeenCalledTimes(1)
  })

  it('arms ComputeSplitLink without K8s clusterId and highlights active selection', async () => {
    function SelectionProbe() {
      const location = useLocation()
      const { isResourceSelected } = useComputeSplitSelection('/compute/virtualization/vms')
      return (
        <>
          <ComputeSplitLink to="/compute/virtualization/vms/vm-42" label="vm-42" />
          <span data-testid="selected-42">{String(isResourceSelected('vm-42'))}</span>
          <span data-testid="current-path">{location.pathname}</span>
        </>
      )
    }

    const { container } = await renderNode(<SelectionProbe />)
    const link = container.querySelector<HTMLAnchorElement>('a')!

    await act(async () => {
      link.dispatchEvent(
        new MouseEvent('click', { bubbles: true, cancelable: true, metaKey: true }),
      )
    })
    expect(useSplitDetailStore.getState().armedTarget).toBeNull()

    await act(async () => {
      link.click()
    })
    expect(useSplitDetailStore.getState().armedTarget).toBe('/compute/virtualization/vms/vm-42')
    expect(useSplitDetailStore.getState().armedDomain).toBe('compute')
    expect(useSplitDetailStore.getState().armedClusterId).toBeNull()

    await act(async () => {
      useSplitDetailStore.getState().activate(
        { pathname: '/compute/virtualization/vms', search: '', hash: '' },
        {
          key: 'd-1',
          pathname: '/compute/virtualization/vms/vm-42',
          search: '',
          hash: '',
        },
        { domain: 'compute', clusterId: 'should-be-ignored', sessionGeneration: 1 },
      )
    })
    expect(useSplitDetailStore.getState().clusterId).toBeNull()
    expect(container.querySelector('[data-testid="selected-42"]')?.textContent).toBe('true')
  })
})
