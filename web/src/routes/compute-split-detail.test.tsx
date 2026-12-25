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
import { useSplitCardDrawerStore, useSplitInspectorContext } from '@/components/split-card-drawer'
import { clusterKeys } from '@/features/platform/clusters/keys'
import { I18nProvider } from '@/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { usePlatformScopeStore } from '@/stores/platform-scope-store'
import {
  armComputeSplitDetail,
  armPlatformSplitDetail,
  useSplitDetailStore,
} from '@/stores/platform-split-detail-store'
import { usePreferencesStore } from '@/stores/preferences-store'
import { AppRouter } from './index'

const metrics = vi.hoisted(() => ({
  vmListMountCount: 0,
  vmDetailMountCount: 0,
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
  return {
    AppLayout: ({ splitDetailOverlay }: { splitDetailOverlay?: ReactNode }) => (
      <div className="soha-workspace-body" data-app-shell>
        <div className="soha-content">
          <div className="soha-content-inner">
            <Outlet />
          </div>
        </div>
        {splitDetailOverlay}
        <SplitCardDrawerHost />
      </div>
    ),
  }
})

vi.mock('@/features/virtualization/virtual-machines/list-page', () => ({
  VirtualizationVmsPage: () => {
    const navigate = useNavigate()
    useEffect(() => {
      metrics.vmListMountCount += 1
    }, [])
    return (
      <div data-testid="mock-vm-list">
        <button
          type="button"
          data-testid="open-vm-1"
          onClick={(event) => {
            const to = '/compute/virtualization/vms/vm-1'
            armComputeSplitDetail(to, event)
            navigate(to)
          }}
        >
          vm-1
        </button>
      </div>
    )
  },
}))

vi.mock('@/features/virtualization/virtual-machines/detail-page', () => ({
  VirtualizationVmDetailPage: () => {
    const { id } = useParams()
    const [params, setParams] = useSearchParams()
    const navigate = useNavigate()
    const { inSplitInspector, isWide, toggleWide, openFull } = useSplitInspectorContext()
    useEffect(() => {
      metrics.vmDetailMountCount += 1
    }, [])
    return (
      <div data-testid="mock-vm-detail">
        <span data-testid="vm-detail-id">{id}</span>
        <span data-testid="vm-detail-tab">{params.get('tab') || 'overview'}</span>
        <span data-testid="vm-detail-split-state">
          {`${String(inSplitInspector)}:${String(isWide)}`}
        </span>
        <button
          type="button"
          data-testid="vm-switch-console-tab"
          onClick={() => {
            const next = new URLSearchParams(params)
            next.set('tab', 'console')
            setParams(next)
          }}
        >
          Console
        </button>
        <button
          type="button"
          data-testid="vm-switch-ssh-tab"
          onClick={() => {
            const next = new URLSearchParams(params)
            next.set('tab', 'ssh')
            setParams(next)
          }}
        >
          SSH
        </button>
        <button type="button" data-testid="vm-toggle-wide" onClick={toggleWide}>
          Toggle wide
        </button>
        <button type="button" data-testid="vm-open-full" onClick={() => openFull?.()}>
          Open full
        </button>
        <button
          type="button"
          data-testid="open-related-host"
          onClick={(event) => {
            const to = '/compute/runtimes/hosts/host-9'
            armComputeSplitDetail(to, event)
            navigate(to)
          }}
        >
          host-9
        </button>
      </div>
    )
  },
}))

vi.mock('@/features/docker', () => ({
  DockerHostDetailPage: () => {
    const { id } = useParams()
    const navigate = useNavigate()
    return (
      <div data-testid="mock-host-detail">
        <span data-testid="host-detail-id">{id}</span>
        <button
          type="button"
          data-testid="open-related-project"
          onClick={(event) => {
            const to = '/compute/runtimes/projects/proj-7'
            armComputeSplitDetail(to, event)
            navigate(to)
          }}
        >
          proj-7
        </button>
      </div>
    )
  },
}))

vi.mock('@/features/docker/projects/detail-page', () => ({
  DockerProjectDetailPage: () => {
    const { projectId } = useParams()
    return <div data-testid="mock-project-detail">{projectId}</div>
  },
}))

vi.mock('@/features/platform/workloads/pods/list-page', () => ({
  WorkloadsPodsPage: () => {
    const navigate = useNavigate()
    return (
      <div data-testid="mock-pods-list">
        <button
          type="button"
          data-testid="open-pod-a"
          onClick={(event) => {
            const to = '/workloads/pods/pod-a?clusterId=cluster-a&namespace=default'
            armPlatformSplitDetail(to, event)
            navigate(to)
          }}
        >
          pod-a
        </button>
        <button
          type="button"
          data-testid="jump-to-compute-host-direct"
          onClick={() => navigate('/compute/runtimes/hosts/host-9')}
        >
          direct-host
        </button>
      </div>
    )
  },
}))

vi.mock('@/features/platform/workloads/pods/detail-page', () => ({
  PodDetailPage: () => <div data-testid="mock-pod-detail">pod</div>,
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
  metrics.vmListMountCount = 0
  metrics.vmDetailMountCount = 0
  permissionState.keys = [
    'workbench.compute.view',
    'virtualization.vms.view',
    'docker.hosts.view',
    'docker.projects.view',
    'workbench.platform.view',
    'platform.pods.view',
  ]
  usePreferencesStore.setState({ drawerPresentation: 'split-card', localeCode: 'zh_CN' })
  useAuthStore.setState({ accessToken: 'synthetic-access', sessionGeneration: 1 })
  usePlatformScopeStore.setState({ clusterId: 'cluster-a', namespace: null })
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

describe('compute route-backed split detail inspector', () => {
  it('mounts VM detail in Pane 4 while keeping VM list alive and restoring query params on close', async () => {
    const { container } = await renderApp('/compute/virtualization/vms?page=2&status=running')
    const click = (selector: string) =>
      act(async () => {
        container.querySelector<HTMLButtonElement>(selector)!.click()
      })

    expect(metrics.vmListMountCount).toBe(1)
    await click('[data-testid="open-vm-1"]')

    const inspector = container.querySelector('[data-testid="compute-split-detail-inspector"]')
    expect(inspector).not.toBeNull()
    expect(inspector?.getAttribute('hidden')).toBeNull()
    expect(container.querySelector('[data-testid="vm-detail-id"]')?.textContent).toBe('vm-1')
    expect(container.querySelector('[data-testid="mock-vm-list"]')).not.toBeNull()
    expect(metrics.vmListMountCount).toBe(1)
    expect(useSplitDetailStore.getState().domain).toBe('compute')
    expect(useSplitDetailStore.getState().clusterId).toBeNull()

    await click('button[aria-label="关闭右侧卡片"]')
    expect(container.querySelector('[data-testid="location-probe"]')?.textContent).toBe(
      '/compute/virtualization/vms?page=2&status=running',
    )
    expect(metrics.vmListMountCount).toBe(1)
  })

  it('supports VM -> Host -> Project multi-hop history while ignoring intra-resource tab switches', async () => {
    const { container } = await renderApp('/compute/virtualization/vms')
    const click = (selector: string) =>
      act(async () => {
        container.querySelector<HTMLButtonElement>(selector)!.click()
      })

    await click('[data-testid="open-vm-1"]')
    await click('[data-testid="vm-switch-console-tab"]')
    await click('[data-testid="vm-switch-ssh-tab"]')

    expect(container.querySelector('[data-testid="vm-detail-tab"]')?.textContent).toBe('ssh')
    expect(container.querySelector('button[aria-label="返回上一项"]')).toBeNull()

    await click('[data-testid="open-related-host"]')
    expect(container.querySelector('[data-testid="host-detail-id"]')?.textContent).toBe('host-9')
    expect(container.querySelector('button[aria-label="返回上一项"]')).not.toBeNull()

    await click('[data-testid="open-related-project"]')
    expect(container.querySelector('[data-testid="mock-project-detail"]')?.textContent).toBe(
      'proj-7',
    )

    await click('button[aria-label="返回上一项"]')
    expect(container.querySelector('[data-testid="host-detail-id"]')?.textContent).toBe('host-9')

    await click('button[aria-label="返回上一项"]')
    expect(container.querySelector('[data-testid="vm-detail-id"]')?.textContent).toBe('vm-1')
  })

  it('keeps Compute split detail isolated from K8s clusterId changes and promotes/widens via SplitInspectorContext', async () => {
    const { container } = await renderApp('/compute/virtualization/vms')
    const click = (selector: string) =>
      act(async () => {
        container.querySelector<HTMLButtonElement>(selector)!.click()
      })

    await click('[data-testid="open-vm-1"]')
    expect(container.querySelector('[data-testid="vm-detail-split-state"]')?.textContent).toBe(
      'true:false',
    )

    await act(async () => {
      usePlatformScopeStore.getState().setClusterId('cluster-b')
    })

    const inspector = container.querySelector('[data-testid="compute-split-detail-inspector"]')
    expect(inspector?.getAttribute('hidden')).toBeNull()
    expect(container.querySelector('[data-testid="vm-detail-id"]')?.textContent).toBe('vm-1')

    await click('[data-testid="vm-toggle-wide"]')
    expect(inspector?.classList.contains('is-wide')).toBe(true)
    expect(container.querySelector('[data-testid="vm-detail-split-state"]')?.textContent).toBe(
      'true:true',
    )

    await click('[data-testid="vm-open-full"]')
    expect(useSplitDetailStore.getState().background).toBeNull()
    expect(container.querySelector('[data-testid="compute-split-detail-inspector"]')).toBeNull()
    expect(container.querySelector('[data-testid="vm-detail-split-state"]')?.textContent).toBe(
      'false:false',
    )
  })

  it('clears K8s split background when navigating to a Compute detail route directly', async () => {
    const { container } = await renderApp('/workloads/pods?clusterId=cluster-a')
    const click = (selector: string) =>
      act(async () => {
        container.querySelector<HTMLButtonElement>(selector)!.click()
      })

    await click('[data-testid="open-pod-a"]')
    expect(
      container.querySelector('[data-testid="platform-split-detail-inspector"]'),
    ).not.toBeNull()

    await click('[data-testid="jump-to-compute-host-direct"]')
    expect(useSplitDetailStore.getState().background).toBeNull()
    expect(container.querySelector('[data-testid="platform-split-detail-inspector"]')).toBeNull()
    expect(container.querySelector('[data-testid="compute-split-detail-inspector"]')).toBeNull()
    expect(container.querySelector('[data-testid="host-detail-id"]')?.textContent).toBe('host-9')
  })
})
