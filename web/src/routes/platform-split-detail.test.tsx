// @vitest-environment jsdom

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, useEffect, type ReactNode } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import {
  MemoryRouter,
  useLocation,
  useNavigate,
  useParams,
  useSearchParams,
} from 'react-router-dom'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { clusterKeys } from '@/features/platform/clusters/keys'
import { useWorkloadDetailScope } from '@/features/platform/workloads/shared/detail-scope'
import { I18nProvider } from '@/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { usePlatformScopeStore } from '@/stores/platform-scope-store'
import {
  armPlatformSplitDetail,
  usePlatformSplitDetailStore,
} from '@/stores/platform-split-detail-store'
import { usePreferencesStore } from '@/stores/preferences-store'
import { useSplitCardDrawerStore } from '@/components/split-card-drawer'
import { AppRouter } from './index'

const metrics = vi.hoisted(() => ({
  nodeDetailMountCount: 0,
  podListMountCount: 0,
  podDetailMountCount: 0,
}))
const permissionState = vi.hoisted(() => ({ keys: [] as string[] }))

vi.mock('@/features/auth/permission-snapshot', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/features/auth/permission-snapshot')>()),
  usePermissionSnapshot: () => ({
    data: { data: { permissionKeys: permissionState.keys, visibleMenuIds: [], visibleMenus: [] } },
    isLoading: false,
    error: null,
  }),
}))

vi.mock('@/features/modules', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/features/modules')>()),
  useModuleStatuses: () => ({ data: undefined, isLoading: false, error: null }),
  areWorkbenchModuleFeaturesEnabled: () => true,
}))

vi.mock('@/layouts/app-layout', async () => {
  const { Outlet } = await import('react-router-dom')
  const { SplitCardDrawerHost } = await import('@/components/split-card-drawer')
  const { K8sClusterHub } = await import('@/layouts/k8s-cluster-hub')
  return {
    AppLayout: ({ splitDetailOverlay }: { splitDetailOverlay?: ReactNode }) => {
      const { pathname } = useLocation()
      const navigate = useNavigate()
      return (
        <div className="soha-workspace-body" data-app-shell>
          <K8sClusterHub
            activeWorkbenchLabel="K8s"
            currentPathname={pathname}
            localeCode="zh_CN"
            onNavigate={navigate}
          />
          <div className="soha-content">
            <div className="soha-content-inner">
              <Outlet />
            </div>
          </div>
          {splitDetailOverlay}
          <SplitCardDrawerHost />
        </div>
      )
    },
  }
})

vi.mock('@/features/platform/workloads/pods/list-page', () => ({
  WorkloadsPodsPage: () => {
    const navigate = useNavigate()
    useEffect(() => {
      metrics.podListMountCount += 1
    }, [])
    return (
      <div data-testid="mock-pods-list">
        <button
          type="button"
          data-testid="open-pod-a"
          onClick={(event) => {
            const to = '/workloads/pods/pod-a?clusterId=cluster-a&namespace=monitoring'
            armPlatformSplitDetail(to, event)
            navigate(to)
          }}
        >
          pod-a
        </button>
        <button
          type="button"
          data-testid="open-pod-b"
          onClick={(event) => {
            const to = '/workloads/pods/pod-b?clusterId=cluster-a&namespace=monitoring'
            armPlatformSplitDetail(to, event)
            navigate(to)
          }}
        >
          pod-b
        </button>
      </div>
    )
  },
}))

vi.mock('@/features/platform/workloads/pods/detail-page', () => ({
  PodDetailPage: () => {
    const scope = useWorkloadDetailScope()
    const { podName } = useParams()
    const [params, setParams] = useSearchParams()
    const navigate = useNavigate()
    useEffect(() => {
      metrics.podDetailMountCount += 1
    }, [])
    return (
      <div data-testid="mock-pod-detail">
        <span data-testid="detail-cluster">{scope.clusterId}</span>
        <span data-testid="detail-pod-name">{podName}</span>
        <span data-testid="detail-pod-tab">{params.get('tab') || 'overview'}</span>
        <button
          type="button"
          data-testid="switch-tab-yaml"
          onClick={() => {
            const next = new URLSearchParams(params)
            next.set('tab', 'yaml')
            setParams(next)
          }}
        >
          YAML
        </button>
        <button
          type="button"
          data-testid="open-nested-node"
          onClick={(event) => {
            const to = '/cluster-resources/nodes/node-1?clusterId=cluster-a'
            armPlatformSplitDetail(to, event)
            navigate(to)
          }}
        >
          node-1
        </button>
      </div>
    )
  },
}))

vi.mock('@/features/platform/cluster-resources/node-detail-page', () => ({
  NodeDetailPage: () => {
    const { nodeName } = useParams()
    const [params, setParams] = useSearchParams()
    useEffect(() => {
      metrics.nodeDetailMountCount += 1
    }, [])
    return (
      <div>
        <div data-testid="mock-node-detail">{nodeName}</div>
        <button
          type="button"
          data-testid="switch-node-tab"
          onClick={() => {
            const next = new URLSearchParams(params)
            next.set('tab', 'pods')
            setParams(next)
          }}
        >
          Pods
        </button>
      </div>
    )
  },
}))

vi.mock('@/features/platform/extensions/crds/list-page', () => ({
  CRDPage: () => {
    const navigate = useNavigate()
    return (
      <div data-testid="mock-crd-list">
        <button
          type="button"
          data-testid="open-crd-group"
          onClick={(event) => {
            const to = '/extensions/apis/cert-manager.io?clusterId=cluster-a'
            armPlatformSplitDetail(to, event)
            navigate(to)
          }}
        >
          cert-manager.io
        </button>
      </div>
    )
  },
}))

vi.mock('@/features/platform/extensions/crds/api-group-detail-page', () => ({
  CRDApiGroupDetailPage: () => {
    const { groupName } = useParams()
    return <div data-testid="mock-crd-group-detail">{groupName}</div>
  },
}))

function LocationProbe() {
  const location = useLocation()
  return (
    <output data-testid="location-probe">
      {location.pathname + location.search + location.hash}
    </output>
  )
}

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
  metrics.nodeDetailMountCount = 0
  metrics.podListMountCount = 0
  metrics.podDetailMountCount = 0
  permissionState.keys = [
    'workbench.platform.view',
    'platform.extensions.view',
    'platform.nodes.view',
    'platform.pods.view',
  ]
  usePreferencesStore.setState({ drawerPresentation: 'split-card', localeCode: 'zh_CN' })
  useAuthStore.setState({ accessToken: 'synthetic-access', sessionGeneration: 1 })
  usePlatformScopeStore.setState({ clusterId: 'cluster-a', namespace: null })
  usePlatformSplitDetailStore.getState().clear()
  useSplitCardDrawerStore.getState().resetSplitCard()
})

afterEach(async () => {
  await act(async () => {
    roots.splice(0).forEach((root) => root.unmount())
  })
  usePlatformSplitDetailStore.getState().clear()
  useSplitCardDrawerStore.getState().resetSplitCard()
  useAuthStore.getState().clearAuth()
  document.body.innerHTML = ''
})

async function renderApp(initialPath: string) {
  const container = document.createElement('div')
  document.body.appendChild(container)
  const root = createRoot(container)
  roots.push(root)
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  })
  queryClient.setQueryData(clusterKeys.list(), [
    { id: 'cluster-a', name: 'cluster-a' },
    { id: 'cluster-b', name: 'cluster-b' },
  ])
  await act(async () => {
    root.render(
      <QueryClientProvider client={queryClient}>
        <I18nProvider>
          <MemoryRouter initialEntries={[initialPath]}>
            <AppRouter />
            <LocationProbe />
          </MemoryRouter>
        </I18nProvider>
      </QueryClientProvider>,
    )
  })
  return { container }
}

describe('platform route-backed split detail inspector', () => {
  it('keeps the list and its scroll position through the exit animation and a quick reopen', async () => {
    const { container } = await renderApp('/workloads/pods?clusterId=cluster-a')
    const listSelector = '[data-testid="mock-pods-list"]'
    const inspectorSelector = '[data-testid="platform-split-detail-inspector"]'
    const click = (selector: string) =>
      act(async () => {
        container.querySelector<HTMLButtonElement>(selector)!.click()
      })
    await vi.waitFor(() => expect(container.querySelector(listSelector)).not.toBeNull())
    const list = container.querySelector<HTMLElement>(listSelector)!
    list.scrollTop = 840

    await click('[data-testid="open-pod-a"]')
    await vi.waitFor(() => expect(container.querySelector(inspectorSelector)).not.toBeNull())
    const inspector = container.querySelector<HTMLElement>(inspectorSelector)!
    let finishAnimation!: () => void
    const cancel = vi.fn()
    Object.defineProperty(inspector, 'getAnimations', {
      value: () => [
        {
          animationName: 'sohaSplitCardExit',
          cancel,
          finished: new Promise<void>((resolve) => {
            finishAnimation = resolve
          }),
        },
      ],
    })

    const closeButton = `${inspectorSelector} button[aria-label="关闭右侧卡片"]`
    await click(closeButton)
    expect(inspector.inert).toBe(true)
    expect(inspector.classList.contains('is-detail-closing')).toBe(true)
    expect(container.querySelector(listSelector)).toBe(list)
    expect(usePlatformSplitDetailStore.getState().background?.pathname).toBe('/workloads/pods')

    await click('[data-testid="open-pod-b"]')
    await act(async () => finishAnimation())
    expect(cancel).toHaveBeenCalledOnce()
    expect(inspector.inert).toBe(false)
    expect(inspector.querySelector('[data-testid="detail-pod-name"]')?.textContent).toBe('pod-b')

    await click(closeButton)
    await act(async () => finishAnimation())
    expect(container.querySelector(inspectorSelector)).toBeNull()
    expect(container.querySelector(listSelector)).toBe(list)
    expect(list.scrollTop).toBe(840)
    expect(metrics.podListMountCount).toBe(1)
    expect(usePlatformSplitDetailStore.getState().background).toBeNull()
  })

  it('opens real detail in 520px Pane 4, preserves background list mount, supports tab/nested navigation, Escape guard, promote & close', async () => {
    const { container } = await renderApp('/workloads/pods?clusterId=cluster-a')

    await vi.waitFor(() => {
      expect(container.querySelector('[data-testid="mock-pods-list"]')).not.toBeNull()
    })
    expect(metrics.podListMountCount).toBe(1)

    await act(async () => {
      ;(container.querySelector('[data-testid="open-pod-a"]') as HTMLButtonElement).click()
    })

    await vi.waitFor(() => {
      const aside = container.querySelector('[data-testid="platform-split-detail-inspector"]')
      expect(aside).not.toBeNull()
      expect(aside?.querySelector('[data-testid="detail-pod-name"]')?.textContent).toBe('pod-a')
    })

    const aside = container.querySelector(
      '[data-testid="platform-split-detail-inspector"]',
    ) as HTMLElement
    expect(aside.hidden).toBe(false)
    expect(aside.style.flexBasis).toBe('520px')
    expect(container.querySelector('.soha-content [data-testid="mock-pods-list"]')).not.toBeNull()
    expect(metrics.podListMountCount).toBe(1)

    await act(async () => {
      ;(container.querySelector('[data-testid="open-pod-b"]') as HTMLButtonElement).click()
    })
    await vi.waitFor(() => {
      expect(aside.querySelector('[data-testid="detail-pod-name"]')?.textContent).toBe('pod-b')
    })
    expect(metrics.podListMountCount).toBe(1)
    expect(usePlatformSplitDetailStore.getState().history).toHaveLength(1)
    expect(aside.querySelector('button[aria-label="返回上一项"]')).toBeNull()

    const mountBeforeTab = metrics.podDetailMountCount
    await act(async () => {
      ;(aside.querySelector('[data-testid="switch-tab-yaml"]') as HTMLButtonElement).click()
    })
    await vi.waitFor(() => {
      expect(aside.querySelector('[data-testid="detail-pod-tab"]')?.textContent).toBe('yaml')
    })
    expect(metrics.podDetailMountCount).toBe(mountBeforeTab)
    expect(metrics.podListMountCount).toBe(1)

    await act(async () => {
      ;(aside.querySelector('[data-testid="open-nested-node"]') as HTMLButtonElement).click()
    })
    await vi.waitFor(() => {
      expect(aside.querySelector('[data-testid="mock-node-detail"]')?.textContent).toBe('node-1')
    })
    expect(usePlatformSplitDetailStore.getState().history.length).toBeGreaterThan(1)
    await act(async () => {
      ;(aside.querySelector('[data-testid="switch-node-tab"]') as HTMLButtonElement).click()
    })
    expect(container.querySelector('[data-testid="location-probe"]')?.textContent).toContain(
      'tab=pods',
    )
    const backBtn = aside.querySelector(
      'button[aria-label="返回上一项"]',
    ) as HTMLButtonElement | null
    expect(backBtn).not.toBeNull()

    await act(async () => {
      backBtn!.click()
    })
    await vi.waitFor(() => {
      expect(aside.querySelector('[data-testid="detail-pod-name"]')?.textContent).toBe('pod-b')
      expect(aside.querySelector('[data-testid="detail-pod-tab"]')?.textContent).toBe('yaml')
    })

    const modalWrap = document.createElement('div')
    modalWrap.className = 'ant-modal-wrap'
    document.body.appendChild(modalWrap)
    await act(async () => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    })
    expect(
      container.querySelector('[data-testid="platform-split-detail-inspector"]'),
    ).not.toBeNull()

    modalWrap.remove()
    await act(async () => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    })
    await vi.waitFor(() => {
      expect(container.querySelector('[data-testid="platform-split-detail-inspector"]')).toBeNull()
      expect(container.querySelector('[data-testid="location-probe"]')?.textContent).toBe(
        '/workloads/pods?clusterId=cluster-a',
      )
    })

    await act(async () => {
      ;(container.querySelector('[data-testid="open-pod-a"]') as HTMLButtonElement).click()
    })
    await vi.waitFor(() => {
      expect(
        container.querySelector('[data-testid="platform-split-detail-inspector"]'),
      ).not.toBeNull()
    })
    const openFullBtn = container.querySelector(
      '[data-testid="platform-split-detail-inspector"] button[aria-label="打开完整详情页"]',
    ) as HTMLButtonElement
    await act(async () => {
      openFullBtn.click()
    })
    await vi.waitFor(() => {
      expect(container.querySelector('[data-testid="platform-split-detail-inspector"]')).toBeNull()
      expect(
        container.querySelector('.soha-content [data-testid="detail-pod-name"]')?.textContent,
      ).toBe('pod-a')
    })
    expect(usePlatformSplitDetailStore.getState().background).toBeNull()
  })

  it('renders deep-linked detail full-page and excludes /extensions/apis/:groupName from split mode', async () => {
    const deep = await renderApp('/workloads/pods/pod-a?clusterId=cluster-a&namespace=monitoring')
    await vi.waitFor(() => {
      expect(
        deep.container.querySelector('.soha-content [data-testid="detail-pod-name"]')?.textContent,
      ).toBe('pod-a')
    })
    expect(
      deep.container.querySelector('[data-testid="platform-split-detail-inspector"]'),
    ).toBeNull()

    const crd = await renderApp('/extensions?clusterId=cluster-a')
    await vi.waitFor(() => {
      expect(crd.container.querySelector('[data-testid="mock-crd-list"]')).not.toBeNull()
    })
    await act(async () => {
      ;(crd.container.querySelector('[data-testid="open-crd-group"]') as HTMLButtonElement).click()
    })
    await vi.waitFor(() => {
      expect(
        crd.container.querySelector('.soha-content [data-testid="mock-crd-group-detail"]')
          ?.textContent,
      ).toBe('cert-manager.io')
    })
    expect(
      crd.container.querySelector('[data-testid="platform-split-detail-inspector"]'),
    ).toBeNull()
  })

  it('denies a linked detail route without unmounting the permitted list', async () => {
    permissionState.keys = ['workbench.platform.view', 'platform.pods.view']
    const { container } = await renderApp('/workloads/pods')
    await vi.waitFor(() => {
      expect(container.querySelector('[data-testid="open-pod-a"]')).not.toBeNull()
    })
    await act(async () => {
      container.querySelector<HTMLButtonElement>('[data-testid="open-pod-a"]')!.click()
    })
    await vi.waitFor(() => {
      expect(container.querySelector('[data-testid="open-nested-node"]')).not.toBeNull()
    })
    await act(async () => {
      container.querySelector<HTMLButtonElement>('[data-testid="open-nested-node"]')!.click()
    })
    const inspector = container.querySelector('[data-testid="platform-split-detail-inspector"]')
    expect(inspector?.querySelector('.is-no-permission')).not.toBeNull()
    expect(inspector?.textContent).toContain('无访问权限')
    expect(metrics.nodeDetailMountCount).toBe(0)
    expect(metrics.podListMountCount).toBe(1)
  })

  it.each([
    ['/workloads/pods', '/workloads/pods'],
    [
      '/workloads/pods?clusterId=cluster-a&namespaces=monitoring&filter=running#list',
      '/workloads/pods?clusterId=cluster-b&filter=running#list',
    ],
  ])('returns to the preserved list under the new cluster from %s', async (initial, expected) => {
    const { container } = await renderApp(initial)
    await vi.waitFor(() => {
      expect(container.querySelector('[data-testid="open-pod-a"]')).not.toBeNull()
    })
    await act(async () => {
      container.querySelector<HTMLButtonElement>('[data-testid="open-pod-a"]')!.click()
    })
    await vi.waitFor(() => {
      expect(container.querySelector('[data-testid="detail-cluster"]')?.textContent).toBe(
        'cluster-a',
      )
    })

    await act(async () => {
      container.querySelector<HTMLButtonElement>('button[aria-label="切换集群 cluster-b"]')!.click()
    })
    await vi.waitFor(() => {
      expect(container.querySelector('[data-testid="platform-split-detail-inspector"]')).toBeNull()
      expect(container.querySelector('[data-testid="location-probe"]')?.textContent).toBe(expected)
      expect(usePlatformScopeStore.getState().clusterId).toBe('cluster-b')
    })
    expect(metrics.podListMountCount).toBe(1)
    expect(metrics.podDetailMountCount).toBe(1)
    expect(usePlatformSplitDetailStore.getState().background).toBeNull()
  })

  it('closes split detail and clears background when the session generation changes', async () => {
    const { container } = await renderApp('/workloads/pods?clusterId=cluster-a')
    await vi.waitFor(() => {
      expect(container.querySelector('[data-testid="open-pod-a"]')).not.toBeNull()
    })
    await act(async () => {
      container.querySelector<HTMLButtonElement>('[data-testid="open-pod-a"]')!.click()
    })
    await vi.waitFor(() => {
      expect(
        container.querySelector('[data-testid="platform-split-detail-inspector"]'),
      ).not.toBeNull()
    })

    await act(async () => {
      useAuthStore.setState({ sessionGeneration: 2 })
    })
    await vi.waitFor(() => {
      expect(container.querySelector('[data-testid="platform-split-detail-inspector"]')).toBeNull()
    })
    expect(usePlatformSplitDetailStore.getState().background).toBeNull()
  })
})
