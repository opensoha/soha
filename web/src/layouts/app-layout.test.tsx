/** @vitest-environment jsdom */

import { act } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createRoot } from 'react-dom/client'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { AppLayout } from './app-layout'
import { I18nProvider } from '@/i18n'
import { WORKBENCH_ENTRY_PERMISSION_KEYS } from '@/routes/meta'
import { api } from '@/services/api-client'
import type { PermissionSnapshot } from '@/types'

function setViewportWidth(width: number) {
  Object.defineProperty(window, 'innerWidth', {
    configurable: true,
    writable: true,
    value: width,
  })
  window.dispatchEvent(new Event('resize'))
}

const workbenchEntryPermissions = Object.values(WORKBENCH_ENTRY_PERMISSION_KEYS)
const manifestMenu = {
  id: 'platform-manifests',
  path: '/manifests',
  labelZh: '应用清单',
  labelEn: 'Application Manifests',
  iconKey: 'code',
  section: '',
  sortOrder: 100,
  enabled: true,
}
const environmentNavigationMock = vi.hoisted(() => vi.fn())
vi.mock('@/features/delivery/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/features/delivery/api')>()
  return {
    ...actual,
    deliveryApi: {
      ...actual.deliveryApi,
      applications: {
        ...actual.deliveryApi.applications,
        environmentNavigation: environmentNavigationMock,
      },
    },
  }
})

const testState = vi.hoisted(() => ({
  auth: {
    clearAuth: vi.fn(),
    user: { userId: 'user-admin', userName: 'Admin', email: 'admin@example.com', roles: ['ops'] },
  },
  prefs: {
    currentWorkspace: 'resource' as string | null,
    dualRailStage: 'rail-only' as 'expanded' | 'rail-only',
    localeCode: 'zh_CN',
    workbenchRailPinned: true,
    k8sNavWidth: 192,
    recentNavPaths: {} as Record<string, string[]>,
    setK8sNavWidth: vi.fn((width: number) => {
      testState.prefs.k8sNavWidth = width
    }),
    resetK8sNavWidth: vi.fn(() => {
      testState.prefs.k8sNavWidth = 192
    }),
    setCurrentWorkspace: vi.fn((workspace: string | null) => {
      testState.prefs.currentWorkspace = workspace
    }),
    setDualRailStage: vi.fn((stage: 'expanded' | 'rail-only') => {
      testState.prefs.dualRailStage = stage
    }),
    setWorkbenchRailPinned: vi.fn((pinned: boolean) => {
      testState.prefs.workbenchRailPinned = pinned
    }),
    toggleWorkbenchRailPinned: vi.fn(() => {
      testState.prefs.workbenchRailPinned = !testState.prefs.workbenchRailPinned
    }),
    recordRecentNavPath: vi.fn((userId: string, path: string) => {
      const current = testState.prefs.recentNavPaths[userId] ?? []
      if (current[0] === path) return
      testState.prefs.recentNavPaths = {
        ...testState.prefs.recentNavPaths,
        [userId]: [path, ...current.filter((item) => item !== path)].slice(0, 8),
      }
    }),
    setLocaleCode: vi.fn(),
    setThemeMode: vi.fn(),
    setThemeColorOverride: vi.fn(),
    clearThemeColorOverrides: vi.fn(),
    themeColors: { light: {}, dark: {} },
    themeMode: 'light',
  },
  snapshot: {
    permissionKeys: [],
    visibleMenuIds: [],
    visibleMenus: [],
  } as PermissionSnapshot,
}))

vi.mock('@/features/auth/permission-snapshot', async () => {
  const actual = await vi.importActual<typeof import('@/features/auth/permission-snapshot')>(
    '@/features/auth/permission-snapshot',
  )
  return {
    ...actual,
    usePermissionSnapshot: () => ({
      data: { data: testState.snapshot },
      isLoading: false,
    }),
  }
})

vi.mock('@/features/settings', () => ({
  useBrandingSettings: () => ({
    data: {
      data: {
        appTitle: 'Soha',
        sidebarTitle: 'Soha',
        loginLogoUrl: '',
        expandedLogoUrl: '',
        collapsedLogoUrl: '',
        darkExpandedLogoUrl: '/dark-expanded.svg',
        darkCollapsedLogoUrl: '/dark-compact.svg',
        faviconUrl: '',
      },
    },
  }),
  getNormalizedBranding: (value: any) => ({
    appTitle: value?.appTitle || 'Soha',
    sidebarTitle: value?.sidebarTitle || 'Soha',
    loginLogoUrl: value?.loginLogoUrl || '',
    expandedLogoUrl: value?.expandedLogoUrl || '',
    collapsedLogoUrl: value?.collapsedLogoUrl || '',
    darkExpandedLogoUrl: value?.darkExpandedLogoUrl || '',
    darkCollapsedLogoUrl: value?.darkCollapsedLogoUrl || '',
    faviconUrl: value?.faviconUrl || '',
  }),
}))

vi.mock('@/features/announcements/announcement-center', () => ({
  AnnouncementBell: () => <div data-testid="announcement-bell">bell</div>,
}))

vi.mock('@/components/header-action-button', async () => {
  const { forwardRef } = await vi.importActual<typeof import('react')>('react')
  return {
    HeaderActionButton: forwardRef<HTMLButtonElement, any>(function HeaderActionButtonMock(
      { ariaLabel, className, icon, label, onClick, title },
      ref,
    ) {
      return (
        <button
          ref={ref}
          aria-label={ariaLabel}
          className={className}
          onClick={onClick}
          title={title}
        >
          {icon}
          {label || title}
        </button>
      )
    }),
  }
})

vi.mock('@/components/platform-scope-toolbar', () => ({
  useAutoSelectPlatformCluster: vi.fn(),
  PlatformScopeTrigger: ({ scopeMode }: { scopeMode?: string }) => (
    <div data-testid="platform-scope-trigger">{scopeMode}</div>
  ),
}))

vi.mock('@/features/platform/resource-creation/components/resource-create-card', () => ({
  ResourceCreateCard: ({ onClose, collapsed }: { onClose: () => void; collapsed: boolean }) =>
    !collapsed ? (
      <div aria-label="创建资源" role="region">
        <button type="button" onClick={onClose}>
          关闭
        </button>
      </div>
    ) : null,
}))

vi.mock('@/features/system/menu-icons', () => ({
  resolveMenuIcon: () => null,
  resolveWorkbenchIcon: () => null,
}))

vi.mock('@/features/system/menu-schema', async () => {
  const actual = await vi.importActual<typeof import('@/features/system/menu-schema')>(
    '@/features/system/menu-schema',
  )
  return {
    ...actual,
    resolveMenuSectionLabel: (key: string) => {
      if (key === 'users') return '用户管理'
      if (key === 'logging') return '日志'
      if (key === 'observe-signals') return '探索'
      if (key === 'observe-data') return '数据与集成'
      if (key === 'dashboards') return '仪表盘'
      if (key === 'alerting') return '告警与响应'
      if (key === 'endpoint') return '终端'
      if (key === 'network') return '网络准入'
      if (key === 'vpn') return '零信任网络与 VPN'
      if (key === 'proxy') return '代理'
      return key
    },
  }
})

vi.mock('@/stores/auth-store', () => ({
  useAuthStore: (selector?: (state: any) => unknown) => {
    const state = {
      clearAuth: testState.auth.clearAuth,
      isAuthenticated: () => true,
      user: testState.auth.user,
    }
    return selector ? selector(state) : state
  },
}))

vi.mock('@/features/platform/clusters/queries', () => ({
  clusterQueries: {
    list: (enabled = true) => ({
      queryKey: ['clusters', 'list'],
      queryFn: async () => [
        {
          id: 'one-k3s',
          name: 'one-k3s',
          region: 'cn',
          environment: 'dev',
          labels: {},
          connectionMode: 'direct_kubeconfig',
          version: 'v1.31.1',
          health: { status: 'healthy' },
        },
        {
          id: 'study-k3s',
          name: 'study-k3s',
          region: 'cn',
          environment: 'test',
          labels: {},
          connectionMode: 'agent',
          version: 'v1.30.0',
          health: { status: 'unhealthy' },
        },
      ],
      enabled,
      staleTime: Infinity,
    }),
  },
}))

vi.mock('@/stores/preferences-store', () => ({
  usePreferencesStore: (selector: (state: any) => unknown) =>
    selector({
      currentWorkspace: testState.prefs.currentWorkspace,
      dualRailStage: testState.prefs.dualRailStage,
      localeCode: testState.prefs.localeCode,
      workbenchRailPinned: testState.prefs.workbenchRailPinned,
      recentNavPaths: testState.prefs.recentNavPaths,
      setCurrentWorkspace: testState.prefs.setCurrentWorkspace,
      setDualRailStage: testState.prefs.setDualRailStage,
      setWorkbenchRailPinned: testState.prefs.setWorkbenchRailPinned,
      toggleWorkbenchRailPinned: testState.prefs.toggleWorkbenchRailPinned,
      recordRecentNavPath: testState.prefs.recordRecentNavPath,
      setLocaleCode: testState.prefs.setLocaleCode,
      setThemeMode: testState.prefs.setThemeMode,
      setThemeColorOverride: testState.prefs.setThemeColorOverride,
      clearThemeColorOverrides: testState.prefs.clearThemeColorOverrides,
      themeColors: testState.prefs.themeColors,
      themeMode: testState.prefs.themeMode,
    }),
}))

let containers: HTMLDivElement[] = []
let roots: Array<ReturnType<typeof createRoot>> = []

function LocationProbe() {
  const location = useLocation()
  return (
    <div data-testid="page" data-pathname={location.pathname} data-search={location.search}>
      page
    </div>
  )
}

async function renderWithProviders(route: string, snapshotOverrides?: Partial<PermissionSnapshot>) {
  testState.snapshot = {
    ...testState.snapshot,
    ...snapshotOverrides,
    permissionKeys: [
      ...workbenchEntryPermissions,
      ...(snapshotOverrides?.permissionKeys ?? testState.snapshot.permissionKeys),
    ],
  }

  const container = document.createElement('div')
  document.body.appendChild(container)
  containers.push(container)

  const root = createRoot(container)
  roots.push(root)

  const queryClient = new QueryClient({
    defaultOptions: {
      queries: {
        retry: false,
      },
    },
  })

  await act(async () => {
    root.render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter initialEntries={[route]}>
          <I18nProvider>
            <Routes>
              <Route element={<AppLayout />}>
                <Route path="*" element={<LocationProbe />} />
              </Route>
            </Routes>
          </I18nProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    )
  })

  await act(async () => {
    await Promise.resolve()
    await Promise.resolve()
  })

  return container
}

describe('app layout workspace navigation', () => {
  beforeEach(() => {
    environmentNavigationMock.mockReset().mockResolvedValue([
      {
        applicationEnvironmentId: 'binding-test',
        environmentId: 'test',
        environmentName: 'Test',
        environmentKey: 'test',
        isProduction: false,
        requiresApproval: false,
      },
    ])
  })

  it.each([
    ['/applications/demo?applicationEnvironmentId=binding-test', true],
    ['/applications/demo?applicationEnvironmentId=removed', false],
    ['/applications/demo', true],
    ['/applications', false],
  ] as const)(
    'binds delivery sessions to a verified application environment at %s',
    async (route, visible) => {
      const container = await renderWithProviders(route, {
        permissionKeys: ['delivery.applications.view', 'platform.pods.logs'],
      })
      await vi.waitFor(() =>
        expect(Boolean(container.querySelector('.soha-header-realtime-sessions'))).toBe(visible),
      )
    },
  )

  beforeAll(() => {
    class ResizeObserverMock {
      observe() {}
      unobserve() {}
      disconnect() {}
    }

    Object.defineProperty(window, 'matchMedia', {
      writable: true,
      value: vi.fn().mockImplementation((query: string) => ({
        matches: false,
        media: query,
        onchange: null,
        addListener: vi.fn(),
        removeListener: vi.fn(),
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
        dispatchEvent: vi.fn(),
      })),
    })

    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
    vi.stubGlobal('ResizeObserver', ResizeObserverMock)
  })

  beforeEach(() => {
    Object.defineProperty(window, 'innerWidth', {
      configurable: true,
      writable: true,
      value: 1024,
    })
    testState.auth.clearAuth.mockClear()
    testState.auth.user = {
      userId: 'user-admin',
      userName: 'Admin',
      email: 'admin@example.com',
      roles: ['ops'],
    }
    testState.prefs.currentWorkspace = 'resource'
    testState.prefs.dualRailStage = 'rail-only'
    testState.prefs.localeCode = 'zh_CN'
    testState.prefs.themeMode = 'light'
    testState.prefs.workbenchRailPinned = true
    testState.prefs.recentNavPaths = {}
    testState.prefs.setDualRailStage.mockClear()
    testState.prefs.setCurrentWorkspace.mockClear()
    testState.prefs.setWorkbenchRailPinned.mockClear()
    testState.prefs.toggleWorkbenchRailPinned.mockClear()
    testState.prefs.recordRecentNavPath.mockClear()
    testState.prefs.setThemeColorOverride.mockClear()
    testState.prefs.clearThemeColorOverrides.mockClear()
    testState.prefs.themeColors = { light: {}, dark: {} }
    testState.snapshot = {
      permissionKeys: [
        'workspace.resource.view',
        'workspace.application.view',
        'overview.view',
        'delivery.applications.view',
        'system.menus.view',
      ],
      visibleMenuIds: ['dashboard', 'builds', 'system', 'menus'],
      visibleMenus: [
        {
          id: 'dashboard',
          path: '/',
          labelZh: '概览',
          labelEn: 'Overview',
          iconKey: 'gauge',
          section: 'platform',
          sortOrder: 1,
          enabled: true,
        },
        {
          id: 'builds',
          path: '/applications',
          labelZh: '应用中心',
          labelEn: 'Applications',
          iconKey: 'blocks',
          section: 'deliver',
          sortOrder: 2,
          enabled: true,
        },
        {
          id: 'system',
          path: '/system',
          labelZh: '系统管理',
          labelEn: 'System',
          iconKey: 'panels-top-left',
          section: 'admin',
          sortOrder: 3,
          enabled: true,
        },
        {
          id: 'menus',
          parentId: 'system',
          path: '/system/menus',
          labelZh: '菜单管理',
          labelEn: 'Menus',
          iconKey: 'menu-square',
          section: 'admin',
          sortOrder: 4,
          enabled: true,
        },
      ],
    }
  })

  afterEach(async () => {
    await act(async () => {
      for (const root of roots) {
        root.unmount()
      }
    })
    roots = []
    for (const container of containers) {
      container.remove()
    }
    containers = []
    vi.clearAllMocks()
  })

  it('shows only the workbench switcher when only one business workspace is available', async () => {
    const container = await renderWithProviders('/', {
      permissionKeys: ['workspace.resource.view', 'overview.view', 'system.menus.view'],
      visibleMenuIds: ['dashboard', 'system', 'menus'],
      visibleMenus: [
        {
          id: 'dashboard',
          path: '/',
          labelZh: '概览',
          labelEn: 'Overview',
          iconKey: 'gauge',
          section: 'platform',
          sortOrder: 1,
          enabled: true,
        },
        {
          id: 'system',
          path: '/system',
          labelZh: '系统管理',
          labelEn: 'System',
          iconKey: 'panels-top-left',
          section: 'admin',
          sortOrder: 3,
          enabled: true,
        },
        {
          id: 'menus',
          parentId: 'system',
          path: '/system/menus',
          labelZh: '菜单管理',
          labelEn: 'Menus',
          iconKey: 'menu-square',
          section: 'admin',
          sortOrder: 4,
          enabled: true,
        },
      ],
    })

    expect(
      container
        .querySelector('.soha-dual-rail__subnav.is-narrow')
        ?.getAttribute('data-workbench-label'),
    ).toBe('k8s工作台')
    expect(container.querySelector('.soha-header')).toBeNull()
    expect(container.querySelector('.ant-breadcrumb')).toBeNull()
    expect(container.querySelector('[data-testid="platform-scope-trigger"]')).toBeNull()
    expect(container.querySelector('.soha-workspace-switcher-shell')).toBeNull()
  })

  it.each([
    ['zh_CN', 'English', '深色', 'dark'],
    ['en_US', '简体中文', 'Dark', 'dark'],
  ] as const)(
    'moves appearance palette (%s) to bottom-left rail with AnimatedIcons, custom pickers, mode and language switches',
    async (localeCode, targetLocaleLabel, targetModeLabel, targetMode) => {
      testState.prefs.localeCode = localeCode
      testState.prefs.setLocaleCode.mockClear()
      testState.prefs.setThemeMode.mockClear()

      const container = await renderWithProviders('/')
      expect(container.querySelectorAll('[data-testid="announcement-bell"]')).toHaveLength(1)

      const utils = container.querySelector('.soha-dual-rail__utils')
      expect(utils).not.toBeNull()
      expect(utils?.querySelector('.soha-animated-icon[data-icon="palette"]')).not.toBeNull()
      expect(utils?.querySelector('.soha-animated-icon[data-icon="maximize"]')).not.toBeNull()
      expect(
        utils?.querySelector(
          'button[aria-label*="深色"], button[aria-label*="浅色"], button[aria-label*="theme" i]',
        ),
      ).toBeNull()

      const userButton = container.querySelector<HTMLButtonElement>('.soha-dual-rail__user-btn')
      await act(async () => {
        userButton?.click()
        await Promise.resolve()
      })

      const menuItems = Array.from(
        document.querySelectorAll<HTMLElement>('.ant-dropdown-menu-item'),
      )
      const itemTexts = menuItems.map((item) => item.textContent ?? '')
      expect(itemTexts.some((text) => text.includes('外观') || text.includes('Appearance'))).toBe(
        false,
      )
      expect(itemTexts.some((text) => text.includes('简体中文') || text.includes('中文'))).toBe(
        false,
      )
      expect(itemTexts.some((text) => text.includes('文档') || text.includes('Docs'))).toBe(true)
      expect(
        itemTexts.some((text) => text.includes('个人设置') || text.includes('Personal Settings')),
      ).toBe(true)
      expect(
        document.querySelector('.ant-dropdown-menu-item [data-icon="circle-help"]'),
      ).not.toBeNull()
      expect(document.querySelector('.ant-dropdown-menu-item [data-icon="log-out"]')).not.toBeNull()

      const paletteBtn = utils?.querySelector<HTMLButtonElement>('.soha-header-palette-trigger')
      expect(paletteBtn).not.toBeNull()
      expect(paletteBtn?.classList.contains('is-active')).toBe(false)

      await act(async () => {
        paletteBtn?.click()
        await Promise.resolve()
      })

      const paletteModal = document.querySelector(
        '.soha-palette-modal[role="dialog"], .soha-palette-modal',
      )
      expect(paletteModal).not.toBeNull()
      expect(paletteModal?.querySelectorAll('input[type="color"]')).toHaveLength(14)
      expect(paletteModal?.querySelector('.soha-palette-swatch-row')).toBeNull()
      expect(paletteModal?.querySelector('.soha-palette-canvas-pill')).toBeNull()
      expect(paletteModal?.querySelector('.soha-palette-grad-pill')).toBeNull()
      expect(paletteModal?.querySelector('.soha-palette-radius-pill')).toBeNull()
      expect(paletteModal?.querySelector('.ant-switch')).toBeNull()
      expect(paletteModal?.textContent).not.toContain('3D')
      expect(paletteModal?.textContent).not.toContain('噪点')

      const targetModeOption = Array.from(
        paletteModal?.querySelectorAll<HTMLElement>('.ant-segmented-item-label') ?? [],
      ).find((el) => el.textContent?.includes(targetModeLabel))
      expect(targetModeOption).toBeDefined()
      await act(async () => {
        targetModeOption?.click()
        await Promise.resolve()
      })
      expect(testState.prefs.setThemeMode).toHaveBeenCalledWith(targetMode)

      const targetLocaleOption = Array.from(
        paletteModal?.querySelectorAll<HTMLElement>('.ant-segmented-item-label') ?? [],
      ).find((el) => el.textContent?.includes(targetLocaleLabel))
      expect(targetLocaleOption).toBeDefined()
      await act(async () => {
        targetLocaleOption?.click()
        await Promise.resolve()
      })
      expect(testState.prefs.setLocaleCode).toHaveBeenCalledWith(
        localeCode === 'zh_CN' ? 'en_US' : 'zh_CN',
      )
    },
  )

  it('places authorized manifests, session, and create actions in the pane 2 footer', async () => {
    const container = await renderWithProviders('/', {
      permissionKeys: [
        'workspace.resource.view',
        'overview.view',
        'platform.pods.logs',
        'platform.resource-creation.use',
        'delivery.applications.view',
      ],
      visibleMenuIds: ['platform-manifests'],
      visibleMenus: [manifestMenu],
    })

    const subnavTools = container.querySelector(
      '.is-k8s-hub .soha-dual-rail__subnav-tools.is-bottom',
    )
    const k8sNav = container.querySelector('.soha-dual-rail__k8s-nav')
    expect(container.querySelector('.soha-header')).toBeNull()
    expect(subnavTools).not.toBeNull()
    expect(k8sNav).not.toBeNull()
    expect(subnavTools?.querySelector('.soha-dual-rail__subnav-tools')).toBeNull()
    expect(container.querySelectorAll('[data-testid="platform-scope-trigger"]')).toHaveLength(0)
    expect(container.querySelectorAll('[data-testid="announcement-bell"]')).toHaveLength(1)
    const sessionButton = subnavTools?.querySelector<HTMLButtonElement>(
      '.soha-header-realtime-sessions',
    )
    const createButton = subnavTools?.querySelector<HTMLButtonElement>(
      '.soha-header-resource-create',
    )
    const manifestButton = subnavTools?.querySelector<HTMLButtonElement>('[aria-label="应用清单"]')
    expect(manifestButton).not.toBeNull()
    expect(k8sNav?.querySelector('[title="应用清单"]')).toBeNull()

    expect(sessionButton).not.toBeNull()
    expect(sessionButton?.nextElementSibling).toBe(createButton)

    await act(async () => {
      createButton?.click()
    })
    await act(async () => {
      await vi.dynamicImportSettled()
    })
    expect(container.querySelector('[data-testid="page"]')?.getAttribute('data-pathname')).toBe('/')
    expect(container.querySelector('[role="region"][aria-label="创建资源"]')).not.toBeNull()
  })

  it('opens the application manifests route from the narrow pane 2 footer', async () => {
    setViewportWidth(390)
    const container = await renderWithProviders('/', {
      permissionKeys: ['workspace.resource.view', 'overview.view', 'delivery.applications.view'],
      visibleMenuIds: ['platform-manifests'],
      visibleMenus: [manifestMenu],
    })
    await act(async () => {
      container.querySelector<HTMLButtonElement>('.soha-dual-rail__left-edge-tab')?.click()
    })
    const hub = container.querySelector('.is-k8s-hub.is-floating')
    const manifestButton = hub?.querySelector<HTMLButtonElement>('[aria-label="应用清单"]')
    expect(manifestButton).toBeTruthy()
    await act(async () => {
      manifestButton?.click()
    })
    expect(container.querySelector('[data-testid="page"]')?.getAttribute('data-pathname')).toBe(
      '/manifests',
    )
    expect(manifestButton?.getAttribute('aria-current')).toBe('page')
    expect(hub?.classList.contains('is-floating')).toBe(false)
  })

  it('keeps the application manifests route discoverable in command search', async () => {
    const container = await renderWithProviders('/', {
      permissionKeys: ['workspace.resource.view', 'overview.view', 'delivery.applications.view'],
      visibleMenuIds: ['platform-manifests'],
      visibleMenus: [manifestMenu],
    })
    await act(async () => {
      container.querySelector<HTMLButtonElement>('.soha-dual-rail__search-slot button')?.click()
    })
    const input = document.body.querySelector<HTMLInputElement>('.soha-cmdk-input')
    expect(input).not.toBeNull()
    await act(async () => {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set?.call(
        input,
        '应用清单',
      )
      input?.dispatchEvent(new Event('input', { bubbles: true }))
    })
    const manifestResult = Array.from(
      document.body.querySelectorAll<HTMLButtonElement>('.soha-cmdk-item'),
    ).find((result) => result.textContent?.includes('/manifests'))
    expect(manifestResult?.textContent).toContain('应用清单')
    await act(async () => {
      manifestResult?.click()
    })
    expect(container.querySelector('[data-testid="page"]')?.getAttribute('data-pathname')).toBe(
      '/manifests',
    )
  })

  it('does not show the application manifests shortcut without route permission or menu visibility', async () => {
    const withoutPermission = await renderWithProviders('/', {
      permissionKeys: ['workspace.resource.view', 'overview.view'],
      visibleMenuIds: ['platform-manifests'],
      visibleMenus: [manifestMenu],
    })
    expect(withoutPermission.querySelector('[aria-label="应用清单"]')).toBeNull()

    const withoutMenu = await renderWithProviders('/', {
      permissionKeys: ['workspace.resource.view', 'overview.view', 'delivery.applications.view'],
      visibleMenuIds: [],
      visibleMenus: [],
    })
    expect(withoutMenu.querySelector('[aria-label="应用清单"]')).toBeNull()
  })

  it('opens the resource card from the create query and clears it on close', async () => {
    const container = await renderWithProviders('/?createResource=1', {
      permissionKeys: [
        'workspace.resource.view',
        'overview.view',
        'platform.resource-creation.use',
      ],
    })

    await act(async () => {
      await vi.dynamicImportSettled()
    })
    const dialog = container.querySelector('[role="region"][aria-label="创建资源"]')
    expect(dialog).not.toBeNull()
    expect(container.querySelector('[data-testid="page"]')?.getAttribute('data-search')).toBe(
      '?createResource=1',
    )

    await act(async () => {
      dialog?.querySelector<HTMLButtonElement>('button')?.click()
      await Promise.resolve()
    })
    expect(container.querySelector('[role="region"][aria-label="创建资源"]')).toBeNull()
    expect(container.querySelector('[data-testid="page"]')?.getAttribute('data-search')).toBe('')
  })

  it('hides resource creation without permission', async () => {
    const withoutPermission = await renderWithProviders('/')
    expect(withoutPermission.querySelector('.soha-header-resource-create')).toBeNull()
  })

  it('keeps resource creation global to the k8s workbench', async () => {
    const clusterPage = await renderWithProviders('/clusters', {
      permissionKeys: [
        'workspace.resource.view',
        'platform.clusters.view',
        'platform.resource-creation.use',
      ],
    })
    expect(clusterPage.querySelector('.soha-header-resource-create')).not.toBeNull()
    expect(clusterPage.querySelector('[data-testid="platform-scope-trigger"]')).toBeNull()

    const applicationPage = await renderWithProviders('/applications', {
      permissionKeys: [
        'workspace.application.view',
        'delivery.applications.view',
        'platform.resource-creation.use',
      ],
    })
    expect(applicationPage.querySelector('.soha-header-resource-create')).toBeNull()
  })

  it('does not render copyright inside the authenticated app shell', async () => {
    const container = await renderWithProviders('/')

    expect(container.querySelector('.soha-footer')).toBeNull()
    expect(container.textContent).not.toContain('© 2026 Soha 版权所有，由项目贡献者设计与开发。')
  })

  it('uses namespace scope in the k8s workbench header for namespaced routes', async () => {
    const snapshot = {
      permissionKeys: [
        'workspace.resource.view',
        'platform.workloads.overview.view',
        'system.menus.view',
      ],
      visibleMenuIds: ['workloads', 'workloads-overview', 'system', 'menus'],
      visibleMenus: [
        {
          id: 'workloads',
          path: '/workloads',
          labelZh: '工作负载',
          labelEn: 'Workloads',
          iconKey: 'boxes',
          section: 'platform',
          sortOrder: 1,
          enabled: true,
        },
        {
          id: 'workloads-overview',
          parentId: 'workloads',
          path: '/workloads/overview',
          labelZh: '概览',
          labelEn: 'Overview',
          iconKey: 'gauge',
          section: 'platform',
          sortOrder: 2,
          enabled: true,
        },
        {
          id: 'system',
          path: '/system',
          labelZh: '系统管理',
          labelEn: 'System',
          iconKey: 'panels-top-left',
          section: 'admin',
          sortOrder: 3,
          enabled: true,
        },
        {
          id: 'menus',
          parentId: 'system',
          path: '/system/menus',
          labelZh: '菜单管理',
          labelEn: 'Menus',
          iconKey: 'menu-square',
          section: 'admin',
          sortOrder: 4,
          enabled: true,
        },
      ],
    }

    const container = await renderWithProviders('/workloads/overview', snapshot)

    expect(container.querySelectorAll('[data-testid="platform-scope-trigger"]')).toHaveLength(0)
    expect(container.querySelector('.soha-header')).toBeNull()

    await act(async () => {
      setViewportWidth(700)
    })
    expect(container.querySelectorAll('[data-testid="platform-scope-trigger"]')).toHaveLength(0)
    expect(container.querySelectorAll('[data-testid="announcement-bell"]')).toHaveLength(1)
    expect(container.querySelector('.soha-header')).toBeNull()
    expect(container.querySelector('.ant-breadcrumb')).toBeNull()
  })

  it('filters the business menu by the current application workspace', async () => {
    const container = await renderWithProviders('/applications')

    expect(
      container
        .querySelector('.soha-dual-rail__subnav.is-narrow')
        ?.getAttribute('data-workbench-label'),
    ).toBe('持续交付工作台')
    expect(container.querySelector('[data-testid="platform-scope-trigger"]')).toBeNull()
    const subnavLabels = Array.from(
      container.querySelectorAll('.soha-dual-rail__subnav button'),
    ).map((button) => button.getAttribute('aria-label') ?? '')
    expect(subnavLabels.some((label) => label.includes('应用中心'))).toBe(true)
    expect(subnavLabels.some((label) => label.includes('概览'))).toBe(false)
    expect(container.querySelector('.soha-dual-rail__subnav')).not.toBeNull()
    expect(testState.prefs.setCurrentWorkspace).toHaveBeenCalledWith('application')
  })

  it('groups logs separately from alerting in the observability workbench', async () => {
    const container = await renderWithProviders('/monitoring-workbench/logs', {
      permissionKeys: [
        'workspace.resource.view',
        'observe.monitoring.view',
        'observe.log-data-sources.view',
        'observe.alert-rules.view',
        'observe.oncall.view',
      ],
      visibleMenuIds: [
        'monitoring-workbench',
        'monitoring-workbench-overview',
        'monitoring-workbench-metrics',
        'monitoring-workbench-traces',
        'monitoring-workbench-logs',
        'monitoring-workbench-log-data-sources',
        'monitoring-workbench-dashboards',
        'monitoring-workbench-rules',
        'monitoring-workbench-oncall',
        'monitoring-workbench-oncall-settings',
      ],
      visibleMenus: [
        {
          id: 'monitoring-workbench',
          path: '/monitoring-workbench',
          labelZh: '可观测性工作台',
          labelEn: 'Observability Workbench',
          iconKey: 'gauge',
          section: 'ops',
          sortOrder: 60,
          enabled: true,
        },
        {
          id: 'monitoring-workbench-overview',
          parentId: 'monitoring-workbench',
          path: '/monitoring-workbench/overview',
          labelZh: '总览',
          labelEn: 'Overview',
          iconKey: 'gauge',
          section: '',
          sortOrder: 61,
          enabled: true,
        },
        {
          id: 'monitoring-workbench-metrics',
          parentId: 'monitoring-workbench',
          path: '/monitoring-workbench/metrics',
          labelZh: '指标',
          labelEn: 'Metrics',
          iconKey: 'activity',
          section: 'observe-signals',
          sortOrder: 62,
          enabled: true,
        },
        {
          id: 'monitoring-workbench-traces',
          parentId: 'monitoring-workbench',
          path: '/monitoring-workbench/traces',
          labelZh: '链路',
          labelEn: 'Traces',
          iconKey: 'link',
          section: 'observe-signals',
          sortOrder: 63,
          enabled: true,
        },
        {
          id: 'monitoring-workbench-logs',
          parentId: 'monitoring-workbench',
          path: '/monitoring-workbench/logs',
          labelZh: '日志',
          labelEn: 'Logs',
          iconKey: 'file-clock',
          section: 'observe-signals',
          sortOrder: 64,
          enabled: true,
        },
        {
          id: 'monitoring-workbench-log-data-sources',
          parentId: 'monitoring-workbench',
          path: '/monitoring-workbench/log-data-sources',
          labelZh: '日志数据源',
          labelEn: 'Log Data Sources',
          iconKey: 'server',
          section: 'observe-data',
          sortOrder: 63,
          enabled: true,
        },
        {
          id: 'monitoring-workbench-dashboards',
          parentId: 'monitoring-workbench',
          path: '/monitoring-workbench/dashboards',
          labelZh: '表盘列表',
          labelEn: 'Dashboard List',
          iconKey: 'activity',
          section: 'dashboards',
          sortOrder: 64,
          enabled: true,
        },
        {
          id: 'monitoring-workbench-rules',
          parentId: 'monitoring-workbench',
          path: '/monitoring-workbench/rules',
          labelZh: '告警规则',
          labelEn: 'Alert Rules',
          iconKey: 'siren',
          section: 'alerting',
          sortOrder: 65,
          enabled: true,
        },
        {
          id: 'monitoring-workbench-oncall',
          parentId: 'monitoring-workbench',
          path: '/monitoring-workbench/oncall',
          labelZh: '值班协同',
          labelEn: 'On-Call Coordination',
          iconKey: 'users',
          section: 'alerting',
          sortOrder: 69,
          enabled: true,
        },
        {
          id: 'monitoring-workbench-oncall-settings',
          parentId: 'monitoring-workbench',
          path: '/monitoring-workbench/oncall/settings',
          labelZh: '值班设置',
          labelEn: 'On-Call Settings',
          iconKey: 'settings',
          section: 'alerting',
          sortOrder: 70,
          enabled: true,
        },
      ],
    })

    expect(
      container
        .querySelector('.soha-dual-rail__subnav.is-narrow')
        ?.getAttribute('data-workbench-label'),
    ).toBe('可观测性工作台')
    expect(
      Array.from(container.querySelectorAll('.soha-rail-narrow-group[data-group-title]')).map(
        (item) => item.getAttribute('data-group-title'),
      ),
    ).toEqual(['探索', '数据与集成', '仪表盘', '告警与响应'])
    const subnavLabels = Array.from(
      container.querySelectorAll('.soha-dual-rail__subnav button'),
    ).map((button) => button.getAttribute('aria-label') ?? '')
    expect(subnavLabels.some((label) => label.includes('总览'))).toBe(true)
    expect(subnavLabels.some((label) => label.includes('指标'))).toBe(true)
    expect(subnavLabels.some((label) => label.includes('链路'))).toBe(true)
    expect(subnavLabels.some((label) => label.includes('日志'))).toBe(true)
    expect(subnavLabels.some((label) => label.includes('Explore'))).toBe(false)
    expect(subnavLabels.some((label) => label.includes('日志数据源'))).toBe(true)
    expect(subnavLabels.some((label) => label.includes('告警规则'))).toBe(true)
    expect(subnavLabels.some((label) => label.includes('值班协同'))).toBe(true)
    expect(subnavLabels.some((label) => label.includes('值班设置'))).toBe(true)
    expect(
      container.querySelector('.soha-rail-narrow-btn.is-active')?.getAttribute('aria-label'),
    ).toContain('日志')
    expect(container.querySelector('[data-testid="platform-scope-trigger"]')).toBeNull()
  })

  it('keeps admission settings as one page and groups shared access under zero trust and VPN', async () => {
    const container = await renderWithProviders('/network-access/gateways', {
      permissionKeys: [
        'network_access.endpoint_devices.view',
        'network_access.sites.view',
        'network_access.enrollments.view',
        'network_access.gateways.view',
        'network_access.telemetry.view',
        'network_access.mihomo_profiles.view',
      ],
      visibleMenuIds: [
        'identity',
        'network-access-devices',
        'network-access-user-admission',
        'network-access-settings',
        'network-access-sites',
        'network-access-site-profile-bindings',
        'network-access-sessions',
        'network-access-telemetry',
        'network-access-gateways',
        'network-access-mihomo-profiles',
      ],
      visibleMenus: [
        {
          id: 'identity',
          path: '/internal-workbench',
          labelZh: '内网工作台',
          labelEn: 'Internal Workbench',
          iconKey: 'shield',
          section: 'admin',
          sortOrder: 220,
          enabled: true,
        },
        {
          id: 'network-access-devices',
          parentId: 'identity',
          path: '/network-access/devices',
          labelZh: '终端资产',
          labelEn: 'Endpoint Assets',
          iconKey: 'desktop',
          section: 'endpoint',
          sortOrder: 10,
          enabled: true,
        },
        {
          id: 'network-access-user-admission',
          parentId: 'identity',
          path: '/network-access/user-admission',
          labelZh: '用户入网',
          labelEn: 'User Admission',
          iconKey: 'user',
          section: 'network',
          sortOrder: 10,
          enabled: true,
        },
        {
          id: 'network-access-settings',
          parentId: 'identity',
          path: '/network-access/settings',
          labelZh: '入网设置',
          labelEn: 'Admission Settings',
          iconKey: 'settings',
          section: 'network',
          sortOrder: 20,
          enabled: true,
        },
        {
          id: 'network-access-sites',
          parentId: 'identity',
          path: '/network-access/sites',
          labelZh: '站点',
          labelEn: 'Sites',
          iconKey: 'globe',
          section: 'vpn',
          sortOrder: 10,
          enabled: true,
        },
        {
          id: 'network-access-site-profile-bindings',
          parentId: 'identity',
          path: '/network-access/site-profile-bindings',
          labelZh: '接入等级',
          labelEn: 'Access Levels',
          iconKey: 'shield',
          section: 'vpn',
          sortOrder: 50,
          enabled: true,
        },
        {
          id: 'network-access-sessions',
          parentId: 'identity',
          path: '/network-access/sessions',
          labelZh: '会话',
          labelEn: 'Sessions',
          iconKey: 'activity',
          section: 'vpn',
          sortOrder: 80,
          enabled: true,
        },
        {
          id: 'network-access-telemetry',
          parentId: 'identity',
          path: '/network-access/telemetry',
          labelZh: '遥测',
          labelEn: 'Telemetry',
          iconKey: 'gauge',
          section: 'vpn',
          sortOrder: 100,
          enabled: true,
        },
        {
          id: 'network-access-gateways',
          parentId: 'identity',
          path: '/network-access/gateways',
          labelZh: '网关',
          labelEn: 'Gateways',
          iconKey: 'network',
          section: 'vpn',
          sortOrder: 40,
          enabled: true,
        },
        {
          id: 'network-access-mihomo-profiles',
          parentId: 'identity',
          path: '/network-access/mihomo-profiles',
          labelZh: '代理隧道',
          labelEn: 'Proxy Tunnels',
          iconKey: 'link',
          section: 'proxy',
          sortOrder: 10,
          enabled: true,
        },
      ],
    })

    expect(
      Array.from(container.querySelectorAll('.soha-rail-narrow-group[data-group-title]')).map(
        (item) => item.getAttribute('data-group-title'),
      ),
    ).toEqual(['终端', '网络准入', '零信任网络与 VPN', '代理'])
    expect(
      container.querySelector('.soha-rail-narrow-btn.is-active')?.getAttribute('aria-label'),
    ).toContain('网关')
    const subnavLabels = Array.from(
      container.querySelectorAll('.soha-dual-rail__subnav button'),
    ).map((button) => button.getAttribute('aria-label') ?? '')
    expect(subnavLabels.some((label) => label.includes('终端资产'))).toBe(true)
    expect(subnavLabels.some((label) => label.includes('用户入网'))).toBe(true)
    expect(container.querySelector('.ant-menu-submenu-title')).toBeNull()
    expect(subnavLabels.some((label) => label.includes('入网设置'))).toBe(true)
    expect(subnavLabels.some((label) => label.includes('站点'))).toBe(true)
    expect(subnavLabels.some((label) => label.includes('接入等级'))).toBe(true)
    expect(subnavLabels.some((label) => label.includes('会话'))).toBe(true)
    expect(subnavLabels.some((label) => label.includes('遥测'))).toBe(true)
    expect(subnavLabels.some((label) => label.includes('RADIUS 服务'))).toBe(false)
    expect(subnavLabels.some((label) => label.includes('代理隧道'))).toBe(true)
  })

  it('switches the left nav into system workspace mode while visiting system pages', async () => {
    const container = await renderWithProviders('/system/menus')

    const subnav = container.querySelector('.soha-dual-rail__subnav.is-narrow')
    expect(subnav).not.toBeNull()
    expect(subnav?.getAttribute('data-workbench-label')).toBe('设置中心')
    const subnavLabels = Array.from(subnav?.querySelectorAll('button') ?? []).map(
      (button) => button.getAttribute('aria-label') ?? '',
    )
    expect(subnavLabels.some((label) => label.includes('菜单管理'))).toBe(true)
    expect(subnavLabels.some((label) => label.includes('概览'))).toBe(false)
    expect(
      container.querySelector('.soha-dual-rail__top > button.soha-dual-rail__brand'),
    ).not.toBeNull()
    expect(container.querySelector('button[aria-label="系统设置"]')).toBeNull()
    expect(testState.prefs.setCurrentWorkspace).not.toHaveBeenCalled()
  })

  it('uses top navigation only inside an application workspace', async () => {
    const container = await renderWithProviders(
      '/applications/app-1?tab=services&applicationEnvironmentId=env-1',
    )
    await act(async () => {
      await vi.dynamicImportSettled()
    })
    expect(container.querySelector('.soha-sider')).toBeNull()
    expect(container.querySelector('.soha-header')).toBeNull()
    expect(container.querySelector('.soha-header-sider-toggle')).toBeNull()
    expect(container.querySelector<HTMLElement>('.soha-main')?.style.width).toBe('100%')
    expect(
      container.querySelector(
        '.soha-application-topbar > .soha-application-brand .soha-sider-brand',
      ),
    ).not.toBeNull()
    expect(
      container.querySelector('.soha-application-topbar__nav .soha-application-identity'),
    ).not.toBeNull()
    expect(
      container.querySelector('.soha-application-topbar__nav [aria-label="应用导航"]'),
    ).not.toBeNull()
    expect(
      container.querySelector('.soha-application-topbar__nav [aria-label="切换应用"]')?.tagName,
    ).toBe('BUTTON')
    expect(
      container.querySelector('.soha-application-topbar__nav [aria-label="应用环境"]'),
    ).toBeNull()
    expect(container.querySelector('.soha-application-topbar [aria-label="应用设置"]')).toBeNull()
    expect(container.querySelector('.soha-application-back')?.getAttribute('href')).toBe(
      '/applications',
    )
    expect(
      container.querySelector('.soha-application-topbar__actions .soha-application-identity'),
    ).toBeNull()
    expect(container.querySelector('.soha-application-navigation')).toBeNull()
    const center = await renderWithProviders('/applications')
    expect(center.querySelector('.soha-sider')).not.toBeNull()
    expect(center.querySelector('.soha-application-topbar')).toBeNull()
    expect(center.querySelector('.soha-application-navigation')).toBeNull()
  })

  it('renders personal settings, about, and inbox in single-rail mode without a phantom account workbench', async () => {
    const portalContainer = await renderWithProviders('/portal/profile', {
      permissionKeys: [...testState.snapshot.permissionKeys, 'identity.portal.view'],
      visibleMenuIds: [...testState.snapshot.visibleMenuIds, 'home-workbench'],
      visibleMenus: [
        ...testState.snapshot.visibleMenus,
        {
          id: 'home-workbench',
          path: '/portal',
          labelZh: '门户',
          labelEn: 'Portal',
          iconKey: 'home',
          section: '',
          sortOrder: 1,
          enabled: true,
        },
      ],
    })

    expect(portalContainer.querySelector('.soha-sider')).not.toBeNull()
    expect(portalContainer.querySelector('.soha-dual-rail-shell.is-single-rail')).not.toBeNull()
    expect(portalContainer.querySelector('.soha-dual-rail__subnav')).toBeNull()
    expect(portalContainer.querySelector('.soha-dual-rail__user-btn.is-active')).not.toBeNull()

    const aboutContainer = await renderWithProviders('/about')
    expect(aboutContainer.querySelector('.soha-sider')).not.toBeNull()
    expect(aboutContainer.querySelector('.soha-dual-rail-shell.is-single-rail')).not.toBeNull()
    expect(aboutContainer.querySelector('.soha-dual-rail__subnav')).toBeNull()
    expect(aboutContainer.querySelector('.soha-dual-rail__user-btn.is-active')).not.toBeNull()
    expect(testState.prefs.setCurrentWorkspace).not.toHaveBeenCalled()
  })

  it('shows access-control pages as direct settings menu items', async () => {
    const container = await renderWithProviders('/settings/login', {
      permissionKeys: [
        'access.users.view',
        'access.roles.view',
        'access.groups.view',
        'access.policies.view',
        'access.directory.view',
        'identity.applications.view',
        'identity.providers.view',
        'identity.outposts.view',
        'identity.policies.view',
        'identity.audit.view',
        'system.announcements.view',
        'system.menus.view',
        'system.online-users.view',
        'system.operations.view',
        'system.audit.view',
        'settings.identity.view',
        'settings.branding.view',
      ],
      visibleMenuIds: [
        'access-users',
        'access-roles',
        'access-teams',
        'access-policies',
        'access-directory-sync',
        'identity',
        'identity-overview',
        'identity-applications',
        'identity-providers',
        'identity-outposts',
        'identity-audit',
        'system',
        'announcements',
        'menus',
        'system-online-users',
        'operations',
        'audit',
        'settings',
        'account-profile',
        'settings-about',
        'settings-login',
        'settings-branding',
      ],
      visibleMenus: [
        {
          id: 'access-users',
          path: '/access/users',
          labelZh: '用户',
          labelEn: 'Users',
          iconKey: 'user',
          section: 'users',
          sortOrder: 10,
          enabled: true,
        },
        {
          id: 'access-roles',
          path: '/access/roles',
          labelZh: '角色',
          labelEn: 'Roles',
          iconKey: 'shield',
          section: 'users',
          sortOrder: 20,
          enabled: true,
        },
        {
          id: 'access-teams',
          path: '/access/teams',
          labelZh: '组织',
          labelEn: 'Organizations',
          iconKey: 'users',
          section: 'users',
          sortOrder: 30,
          enabled: true,
        },
        {
          id: 'access-policies',
          path: '/access/policies',
          labelZh: '策略',
          labelEn: 'Policies',
          iconKey: 'shield',
          section: 'users',
          sortOrder: 40,
          enabled: true,
        },
        {
          id: 'access-directory-sync',
          path: '/access/directory-sync',
          labelZh: '目录同步',
          labelEn: 'Directory Sync',
          iconKey: 'sync',
          section: 'users',
          sortOrder: 50,
          enabled: true,
        },
        {
          id: 'identity',
          path: '/internal-workbench',
          labelZh: '身份',
          labelEn: 'Identity',
          iconKey: 'shield',
          section: 'admin',
          sortOrder: 220,
          enabled: true,
        },
        {
          id: 'identity-overview',
          parentId: 'identity',
          path: '/internal-workbench/overview',
          labelZh: '总览',
          labelEn: 'Overview',
          iconKey: 'gauge',
          section: '',
          sortOrder: 1,
          enabled: true,
        },
        {
          id: 'identity-applications',
          parentId: 'identity',
          path: '/identity/applications',
          labelZh: '应用目录',
          labelEn: 'Applications',
          iconKey: 'blocks',
          section: 'provider',
          sortOrder: 10,
          enabled: true,
        },
        {
          id: 'identity-providers',
          parentId: 'identity',
          path: '/identity/providers',
          labelZh: 'Provider',
          labelEn: 'Providers',
          iconKey: 'shield',
          section: 'provider',
          sortOrder: 20,
          enabled: true,
        },
        {
          id: 'identity-outposts',
          parentId: 'identity',
          path: '/identity/outposts',
          labelZh: 'Outpost',
          labelEn: 'Outposts',
          iconKey: 'radio-tower',
          section: 'provider',
          sortOrder: 30,
          enabled: true,
        },
        {
          id: 'identity-audit',
          parentId: 'identity',
          path: '/identity/audit',
          labelZh: '审计',
          labelEn: 'Audit',
          iconKey: 'file-clock',
          section: 'operations',
          sortOrder: 20,
          enabled: true,
        },
        {
          id: 'system',
          path: '/system',
          labelZh: '系统',
          labelEn: 'System',
          iconKey: 'panels-top-left',
          section: 'admin',
          sortOrder: 225,
          enabled: true,
        },
        {
          id: 'announcements',
          parentId: 'system',
          path: '/system/announcements',
          labelZh: '通知公告',
          labelEn: 'Announcements',
          iconKey: 'megaphone',
          section: 'operations',
          sortOrder: 30,
          enabled: true,
        },
        {
          id: 'menus',
          parentId: 'system',
          path: '/system/menus',
          labelZh: '菜单管理',
          labelEn: 'Menus',
          iconKey: 'menu-square',
          section: 'users',
          sortOrder: 50,
          enabled: true,
        },
        {
          id: 'system-online-users',
          parentId: 'system',
          path: '/system/online-users',
          labelZh: '在线用户',
          labelEn: 'Online Users',
          iconKey: 'users',
          section: 'operations',
          sortOrder: 40,
          enabled: true,
        },
        {
          id: 'operations',
          parentId: 'system',
          path: '/system/operations',
          labelZh: '操作日志',
          labelEn: 'Operations',
          iconKey: 'clipboard-list',
          section: 'operations',
          sortOrder: 50,
          enabled: true,
        },
        {
          id: 'audit',
          parentId: 'system',
          path: '/system/audit',
          labelZh: '审计日志',
          labelEn: 'Audit',
          iconKey: 'file-clock',
          section: 'operations',
          sortOrder: 60,
          enabled: true,
        },
        {
          id: 'settings',
          path: '/settings',
          labelZh: '设置中心',
          labelEn: 'Settings Center',
          iconKey: 'cog',
          section: 'admin',
          sortOrder: 260,
          enabled: true,
        },
        {
          id: 'account-profile',
          parentId: 'settings',
          path: '/account/profile',
          labelZh: '个人中心',
          labelEn: 'Profile',
          iconKey: 'user',
          section: 'account',
          sortOrder: 10,
          enabled: true,
        },
        {
          id: 'settings-about',
          parentId: 'settings',
          path: '/settings/about',
          labelZh: '关于',
          labelEn: 'About',
          iconKey: 'info',
          section: 'account',
          sortOrder: 20,
          enabled: true,
        },
        {
          id: 'settings-login',
          parentId: 'settings',
          path: '/settings/login',
          labelZh: '登录设置',
          labelEn: 'Login Settings',
          iconKey: 'shield',
          section: 'users',
          sortOrder: 60,
          enabled: true,
        },
        {
          id: 'settings-branding',
          parentId: 'settings',
          path: '/settings/branding',
          labelZh: '品牌设置',
          labelEn: 'Branding Settings',
          iconKey: 'palette',
          section: 'operations',
          sortOrder: 70,
          enabled: true,
        },
      ],
    })

    const menu = container.querySelector('.soha-dual-rail__subnav')
    const groupTitles = Array.from(
      menu?.querySelectorAll('.soha-rail-narrow-group[data-group-title]') ?? [],
    ).map((el) => el.getAttribute('data-group-title') ?? '')
    const itemLabels = Array.from(menu?.querySelectorAll('button') ?? []).map(
      (btn) => btn.getAttribute('aria-label') ?? '',
    )
    const combinedLabels = [...groupTitles, ...itemLabels].join('\n')
    expect(groupTitles).not.toContain('provider')
    expect(groupTitles).toContain('用户管理')
    expect(groupTitles).toContain('operations')
    expect(combinedLabels).not.toContain('总览')
    expect(combinedLabels).not.toContain('个人中心')
    expect(menu?.querySelector('[data-rail-section="bottom"] button[aria-label="关于"]')).toBeNull()
    expect(combinedLabels).not.toContain('应用目录')
    expect(combinedLabels).toContain('用户')
    expect(combinedLabels).toContain('角色')
    expect(combinedLabels).toContain('组织')
    expect(combinedLabels).toContain('策略')
    expect(combinedLabels).toContain('目录同步')
    expect(combinedLabels).toContain('登录设置')
    expect(combinedLabels).not.toContain('会话')
    expect(combinedLabels).toContain('通知公告')
    expect(combinedLabels).toContain('在线用户')
    expect(combinedLabels).toContain('操作日志')
    expect(combinedLabels).toContain('审计日志')
    expect(combinedLabels).toContain('品牌设置')
    expect(combinedLabels).not.toContain('访问控制')
    expect(menu?.querySelector('.ant-menu-submenu')).toBeNull()
  })

  it('uses the dark compact brand while desktop dual-rail stays permanently collapsed', async () => {
    testState.prefs.themeMode = 'dark'
    testState.prefs.dualRailStage = 'rail-only'
    const container = await renderWithProviders('/')
    expect(container.querySelector('.soha-dual-rail__logo')?.getAttribute('src')).toBe(
      '/dark-compact.svg',
    )
    const appContainer = await renderWithProviders(
      '/applications/app-1?tab=services&applicationEnvironmentId=env-1',
    )
    expect(appContainer.querySelector('.soha-brand-logo')?.getAttribute('src')).toBe(
      '/dark-compact.svg',
    )
  })

  it('renders six-pane shell with permanently collapsed pane 2, centered search in pane 1, and reserved pane 6', async () => {
    const container = await renderWithProviders('/')
    const leftCol = container.querySelector('.soha-dual-rail__left-col')
    const dock = container.querySelector('.soha-dual-rail__dock')
    const brandBar = container.querySelector('.soha-dual-rail__top')
    const workbenchCenter = container.querySelector('.soha-dual-rail__center')
    const userPod = container.querySelector('.soha-dual-rail__user-pod')
    const subnav = container.querySelector('.soha-dual-rail__subnav')
    const pane6Slot = container.querySelector<HTMLElement>('.soha-right-rail-slot[data-pane="6"]')

    expect(leftCol).not.toBeNull()
    expect(dock).not.toBeNull()
    expect(brandBar).not.toBeNull()
    expect(workbenchCenter).not.toBeNull()
    expect(userPod).not.toBeNull()
    expect(subnav).not.toBeNull()
    expect(subnav?.classList.contains('is-narrow')).toBe(true)
    expect(container.querySelector('.soha-dual-rail__search-slot .is-search')).not.toBeNull()
    expect(container.querySelector('.soha-dual-rail__narrow-head')).toBeNull()
    expect(container.querySelector('.soha-header-sider-toggle')).toBeNull()
    expect(pane6Slot).not.toBeNull()
    expect(pane6Slot?.hidden).toBe(true)
    expect(container.querySelector('.soha-header')).toBeNull()
    expect(container.querySelector('.ant-breadcrumb')).toBeNull()
    expect(container.querySelector('[data-testid="ambient-sky-workspace"]')).not.toBeNull()
    expect(container.querySelector('.soha-workspace-switcher-shell')).toBeNull()
    expect(brandBar?.nextElementSibling).toBe(workbenchCenter)
    expect(container.querySelector('.soha-dual-rail__utils')).not.toBeNull()
    expect(dock?.contains(userPod)).toBe(true)
    expect(dock?.nextElementSibling).toBeNull()
    expect(leftCol?.nextElementSibling).toBe(subnav)
  })

  it.each([true, false])(
    'keeps AI Assistant as a permission-gated shortcut beside the workbenches (chat=%s)',
    async (chat) => {
      testState.snapshot.permissionKeys.push(
        'workbench.home.view',
        'identity.portal.view',
        'workbench.ai.view',
        'observe.ai.view',
      )
      if (chat) testState.snapshot.permissionKeys.push('observe.ai.chat')
      const container = await renderWithProviders('/')
      const labels = Array.from(container.querySelectorAll('.soha-dual-rail__wb-list button')).map(
        (item) => item.getAttribute('aria-label') ?? '',
      )
      expect(labels.some((label) => label.includes('Heya'))).toBe(chat)
      expect(labels.some((label) => label.includes('AI工作台'))).toBe(true)
      if (chat)
        expect(labels.findIndex((label) => label.includes('Heya'))).toBe(
          labels.findIndex((label) => label.includes('门户')) + 1,
        )
    },
  )

  it.each([
    ['zh_CN', 'k8s工作台', '搜索与跳转', '退出全屏 · ESC'],
    ['en_US', 'K8s Workbench', 'Quick jump', 'Exit · ESC'],
  ] as const)(
    'keeps navigation named in %s and prioritizes Escape to exit immersive fullscreen',
    async (locale, name, searchLabel, exitPillLabel) => {
      testState.prefs.localeCode = locale
      const container = await renderWithProviders('/')
      const activeWb = container.querySelector<HTMLButtonElement>(
        '.soha-dual-rail__wb-btn.is-active',
      )!
      const searchBtn = container.querySelector<HTMLButtonElement>(
        '.soha-dual-rail__search-slot .is-search',
      )!

      expect(activeWb.getAttribute('aria-label')).toBe(name)
      expect(searchBtn.getAttribute('aria-label')).toBe(searchLabel)

      const fsTrigger = container.querySelector<HTMLButtonElement>(
        locale === 'zh_CN'
          ? 'button[aria-label="沉浸式全屏"]'
          : 'button[aria-label="Immersive fullscreen"]',
      )!
      await act(async () => {
        fsTrigger.click()
      })
      const exitPill = container.querySelector<HTMLButtonElement>('.soha-immersive-exit-pill')!
      expect(exitPill.textContent).toContain(exitPillLabel)

      const downstreamListener = vi.fn()
      window.addEventListener('keydown', downstreamListener)
      try {
        await act(async () => {
          window.dispatchEvent(
            new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }),
          )
        })
        expect(container.querySelector('.soha-shell.is-immersive-fullscreen')).toBeNull()
        expect(downstreamListener).not.toHaveBeenCalled()
      } finally {
        window.removeEventListener('keydown', downstreamListener)
      }
    },
  )

  it('shows workbenches in the product order', async () => {
    const container = await renderWithProviders('/', {
      permissionKeys: [
        'identity.portal.view',
        'overview.view',
        'delivery.applications.view',
        'observe.monitoring.view',
        'observe.ai.view',
        'identity.applications.view',
        'system.menus.view',
      ],
    })

    expect(
      Array.from(container.querySelectorAll('.soha-dual-rail__wb-list button')).map((item) =>
        item.getAttribute('aria-label'),
      ),
    ).toEqual([
      '门户',
      '空间工作台',
      'k8s工作台',
      '持续交付工作台',
      '可观测性工作台',
      '计算资源工作台',
      'AI工作台',
      '内网工作台',
      '设置中心',
    ])
  })

  it('syncs the persisted workspace when navigating directly to resource pages', async () => {
    testState.prefs.currentWorkspace = 'application'

    await renderWithProviders('/workloads/pods', {
      permissionKeys: ['workspace.resource.view', 'platform.pods.view', 'system.menus.view'],
      visibleMenuIds: ['workloads', 'workloads-pods', 'system', 'menus'],
      visibleMenus: [
        {
          id: 'workloads',
          path: '/workloads',
          labelZh: '工作负载',
          labelEn: 'Workloads',
          iconKey: 'boxes',
          section: 'platform',
          sortOrder: 1,
          enabled: true,
        },
        {
          id: 'workloads-pods',
          parentId: 'workloads',
          path: '/workloads/pods',
          labelZh: 'Pods',
          labelEn: 'Pods',
          iconKey: 'boxes',
          section: 'platform',
          sortOrder: 2,
          enabled: true,
        },
        {
          id: 'system',
          path: '/system',
          labelZh: '系统管理',
          labelEn: 'System',
          iconKey: 'panels-top-left',
          section: 'admin',
          sortOrder: 3,
          enabled: true,
        },
        {
          id: 'menus',
          parentId: 'system',
          path: '/system/menus',
          labelZh: '菜单管理',
          labelEn: 'Menus',
          iconKey: 'menu-square',
          section: 'admin',
          sortOrder: 4,
          enabled: true,
        },
      ],
    })

    expect(testState.prefs.setCurrentWorkspace).toHaveBeenCalledWith('resource')
  })

  it('renders ungrouped workbench menus without a group heading', async () => {
    const container = await renderWithProviders('/', {
      permissionKeys: ['workspace.resource.view', 'overview.view', 'platform.nodes.view'],
      visibleMenuIds: ['dashboard', 'cluster-resources-nodes'],
      visibleMenus: [
        {
          id: 'dashboard',
          path: '/',
          labelZh: '概览',
          labelEn: 'Overview',
          iconKey: 'gauge',
          section: '',
          sortOrder: 1,
          enabled: true,
        },
        {
          id: 'cluster-resources-nodes',
          path: '/nodes',
          labelZh: '节点',
          labelEn: 'Nodes',
          iconKey: 'server',
          section: '',
          sortOrder: 2,
          enabled: true,
        },
      ],
    })

    const k8sNav = container.querySelector('.soha-dual-rail__k8s-nav')
    const navTexts = Array.from(k8sNav?.querySelectorAll('.soha-rail-nav-item') ?? []).map(
      (btn) => btn.textContent ?? '',
    )
    expect(navTexts).toContain('概览')
    expect(navTexts).toContain('节点')
    expect(k8sNav?.querySelector('.soha-rail-group')).toBeNull()
    expect(container.querySelector('.soha-rail-narrow-group[data-group-title]')).toBeNull()
  })

  it('shows AI workbench menus in the standard business sidebar when the AI workbench is active', async () => {
    const container = await renderWithProviders('/ai-workbench/chat', {
      permissionKeys: [
        'workspace.resource.view',
        'observe.ai.view',
        'observe.ai.chat',
        'observe.monitoring.view',
        'overview.view',
        'system.menus.view',
      ],
      visibleMenuIds: [
        'dashboard',
        'ai-workbench',
        'ai-workbench-chat',
        'ai-workbench-inspection',
        'ai-workbench-model-settings',
        'monitoring-workbench',
        'monitoring-workbench-overview',
        'system',
        'menus',
      ],
      visibleMenus: [
        {
          id: 'dashboard',
          path: '/',
          labelZh: '概览',
          labelEn: 'Overview',
          iconKey: 'gauge',
          section: 'platform',
          sortOrder: 1,
          enabled: true,
        },
        {
          id: 'ai-workbench',
          path: '/ai-workbench',
          labelZh: 'AI工作台',
          labelEn: 'AI Workbench',
          iconKey: 'bot',
          section: 'ops',
          sortOrder: 15,
          enabled: true,
        },
        {
          id: 'ai-workbench-chat',
          parentId: 'ai-workbench',
          path: '/ai-workbench/chat',
          labelZh: '通用聊天',
          labelEn: 'Chat',
          iconKey: 'bot',
          section: 'ops',
          sortOrder: 16,
          enabled: true,
        },
        {
          id: 'ai-workbench-inspection',
          parentId: 'ai-workbench',
          path: '/ai-workbench/inspection',
          labelZh: '巡检',
          labelEn: 'Inspection',
          iconKey: 'bot',
          section: 'ops',
          sortOrder: 19,
          enabled: true,
        },
        {
          id: 'ai-workbench-model-settings',
          parentId: 'ai-workbench',
          path: '/ai-workbench/model-settings',
          labelZh: '模型设置',
          labelEn: 'Model Settings',
          iconKey: 'bot',
          section: 'ops',
          sortOrder: 20,
          enabled: true,
        },
        {
          id: 'monitoring-workbench',
          path: '/monitoring-workbench',
          labelZh: '监控工作台',
          labelEn: 'Monitoring Workbench',
          iconKey: 'gauge',
          section: 'ops',
          sortOrder: 60,
          enabled: true,
        },
        {
          id: 'monitoring-workbench-overview',
          parentId: 'monitoring-workbench',
          path: '/monitoring-workbench/overview',
          labelZh: '总览',
          labelEn: 'Overview',
          iconKey: 'gauge',
          section: 'ops',
          sortOrder: 61,
          enabled: true,
        },
        {
          id: 'system',
          path: '/system',
          labelZh: '系统管理',
          labelEn: 'System',
          iconKey: 'panels-top-left',
          section: 'admin',
          sortOrder: 99,
          enabled: true,
        },
        {
          id: 'menus',
          parentId: 'system',
          path: '/system/menus',
          labelZh: '菜单管理',
          labelEn: 'Menus',
          iconKey: 'menu-square',
          section: 'admin',
          sortOrder: 100,
          enabled: true,
        },
      ],
    })

    expect(
      container
        .querySelector('.soha-dual-rail__subnav.is-narrow')
        ?.getAttribute('data-workbench-label'),
    ).toBe('AI工作台')
    expect(container.querySelector('.soha-dual-rail__subnav')).not.toBeNull()
    const subnavLabels = Array.from(
      container.querySelectorAll('.soha-dual-rail__subnav button'),
    ).map((btn) => btn.getAttribute('aria-label') ?? '')
    expect(subnavLabels.some((label) => label.includes('通用聊天'))).toBe(true)
    expect(subnavLabels.some((label) => label.includes('巡检'))).toBe(true)
    expect(subnavLabels.some((label) => label.includes('监控工作台'))).toBe(false)
    expect(subnavLabels.some((label) => label.includes('系统管理'))).toBe(false)
    expect(subnavLabels.some((label) => label.includes('AI Gateway'))).toBe(false)
  })

  it('shows Gateway children inside the unified AI workbench sidebar', async () => {
    const container = await renderWithProviders('/ai-gateway/manifest', {
      permissionKeys: [
        'workspace.resource.view',
        'ai.gateway.view',
        'ai.gateway.clients.view',
        'ai.gateway.tokens.view',
        'ai.gateway.approvals.view',
        'ai.gateway.relay.view',
        'observe.ai.view',
        'observe.ai.chat',
        'observe.monitoring.view',
        'overview.view',
        'system.menus.view',
      ],
      visibleMenuIds: [
        'dashboard',
        'ai-workbench',
        'ai-workbench-chat',
        'ai-workbench-inspection',
        'ai-workbench-model-settings',
        'ai-gateway-manifest',
        'ai-gateway-clients',
        'ai-gateway-tokens',
        'ai-gateway-governance',
        'ai-gateway-call-logs',
        'monitoring-workbench',
        'monitoring-workbench-overview',
        'system',
        'menus',
      ],
      visibleMenus: [
        {
          id: 'dashboard',
          path: '/',
          labelZh: '概览',
          labelEn: 'Overview',
          iconKey: 'gauge',
          section: 'platform',
          sortOrder: 1,
          enabled: true,
        },
        {
          id: 'ai-workbench',
          path: '/ai-workbench',
          labelZh: 'AI工作台',
          labelEn: 'AI Workbench',
          iconKey: 'bot',
          section: 'ops',
          sortOrder: 15,
          enabled: true,
        },
        {
          id: 'ai-workbench-chat',
          parentId: 'ai-workbench',
          path: '/ai-workbench/chat',
          labelZh: '通用聊天',
          labelEn: 'Chat',
          iconKey: 'bot',
          section: 'ops',
          sortOrder: 16,
          enabled: true,
        },
        {
          id: 'ai-workbench-inspection',
          parentId: 'ai-workbench',
          path: '/ai-workbench/inspection',
          labelZh: '巡检',
          labelEn: 'Inspection',
          iconKey: 'bot',
          section: 'ops',
          sortOrder: 19,
          enabled: true,
        },
        {
          id: 'ai-gateway-relay',
          parentId: 'ai-workbench',
          path: '/ai-gateway/relay',
          labelZh: '模型管理',
          labelEn: 'Models & Routes',
          iconKey: 'link',
          section: 'ai-model-access',
          sortOrder: 10,
          enabled: true,
        },
        {
          id: 'ai-gateway-tokens',
          parentId: 'ai-workbench',
          path: '/ai-gateway/tokens',
          labelZh: '接入与凭证',
          labelEn: 'Clients & Tokens',
          iconKey: 'key',
          section: 'ai-model-access',
          sortOrder: 20,
          enabled: true,
        },
        {
          id: 'ai-gateway-governance',
          parentId: 'ai-workbench',
          path: '/ai-gateway/governance',
          labelZh: '治理策略',
          labelEn: 'Governance Policies',
          iconKey: 'shield',
          section: 'ai-governance',
          sortOrder: 10,
          enabled: true,
        },
        {
          id: 'ai-gateway-call-logs',
          parentId: 'ai-workbench',
          path: '/ai-gateway/call-logs',
          labelZh: '调用日志',
          labelEn: 'Call Logs',
          iconKey: 'history',
          section: 'ai-governance',
          sortOrder: 20,
          enabled: true,
        },
        {
          id: 'monitoring-workbench',
          path: '/monitoring-workbench',
          labelZh: '监控工作台',
          labelEn: 'Monitoring Workbench',
          iconKey: 'gauge',
          section: 'ops',
          sortOrder: 60,
          enabled: true,
        },
        {
          id: 'monitoring-workbench-overview',
          parentId: 'monitoring-workbench',
          path: '/monitoring-workbench/overview',
          labelZh: '总览',
          labelEn: 'Overview',
          iconKey: 'gauge',
          section: 'ops',
          sortOrder: 61,
          enabled: true,
        },
        {
          id: 'system',
          path: '/system',
          labelZh: '系统管理',
          labelEn: 'System',
          iconKey: 'panels-top-left',
          section: 'admin',
          sortOrder: 99,
          enabled: true,
        },
        {
          id: 'menus',
          parentId: 'system',
          path: '/system/menus',
          labelZh: '菜单管理',
          labelEn: 'Menus',
          iconKey: 'menu-square',
          section: 'admin',
          sortOrder: 100,
          enabled: true,
        },
      ],
    })

    expect(
      container
        .querySelector('.soha-dual-rail__subnav.is-narrow')
        ?.getAttribute('data-workbench-label'),
    ).toBe('AI工作台')
    const businessMenu = container.querySelector('.soha-dual-rail__subnav')
    expect(businessMenu).not.toBeNull()
    expect(businessMenu?.querySelector('.ant-menu-submenu')).toBeNull()
    const menuGroupTitles = Array.from(
      businessMenu?.querySelectorAll('.soha-rail-narrow-group[data-group-title]') ?? [],
    ).map((el) => el.getAttribute('data-group-title') ?? '')
    const menuItemLabels = Array.from(businessMenu?.querySelectorAll('button') ?? []).map(
      (btn) => btn.getAttribute('aria-label') ?? '',
    )
    const menuCombined = [...menuGroupTitles, ...menuItemLabels].join('\n')
    expect(menuCombined).not.toContain('AI Gateway')
    expect(menuCombined).toContain('模型管理')
    expect(menuCombined).not.toContain('接入与凭证')
    expect(menuCombined).toContain('治理策略')
    expect(menuCombined).toContain('调用日志')
    expect(menuCombined).toContain('通用聊天')
    expect(menuCombined).toContain('巡检')
    expect(menuCombined).not.toContain('系统管理')
  })

  it('keeps settings out of the header and routes system navigation through the main sidebar', async () => {
    const container = await renderWithProviders('/', {
      permissionKeys: [
        'workspace.resource.view',
        'overview.view',
        'settings.identity.view',
        'system.menus.view',
      ],
      visibleMenuIds: ['dashboard', 'settings', 'system', 'menus'],
      visibleMenus: [
        {
          id: 'dashboard',
          path: '/',
          labelZh: '概览',
          labelEn: 'Overview',
          iconKey: 'gauge',
          section: 'platform',
          sortOrder: 1,
          enabled: true,
        },
        {
          id: 'settings',
          path: '/settings',
          labelZh: '设置中心',
          labelEn: 'Settings',
          iconKey: 'settings',
          section: 'admin',
          sortOrder: 2,
          enabled: true,
        },
        {
          id: 'system',
          path: '/system',
          labelZh: '系统管理',
          labelEn: 'System',
          iconKey: 'panels-top-left',
          section: 'admin',
          sortOrder: 3,
          enabled: true,
        },
        {
          id: 'menus',
          parentId: 'system',
          path: '/system/menus',
          labelZh: '菜单管理',
          labelEn: 'Menus',
          iconKey: 'menu-square',
          section: 'admin',
          sortOrder: 4,
          enabled: true,
        },
      ],
    })

    expect(container.querySelector('button[aria-label="系统设置"]')).toBeNull()
    expect(container.querySelector('.soha-dual-rail__subnav')).not.toBeNull()
  })

  it('opens personal settings from the avatar dropdown', async () => {
    const container = await renderWithProviders('/')
    const userButton = container.querySelector(
      '.soha-dual-rail__user-btn',
    ) as HTMLButtonElement | null
    expect(userButton).not.toBeNull()

    await act(async () => {
      userButton?.click()
      await Promise.resolve()
    })

    const settingsItem = Array.from(document.querySelectorAll('.ant-dropdown-menu-item')).find(
      (item) => item.textContent?.includes('个人设置'),
    ) as HTMLElement | undefined
    expect(settingsItem).not.toBeUndefined()

    await act(async () => {
      settingsItem?.click()
      await Promise.resolve()
    })

    expect(container.querySelector('[data-testid="page"]')?.getAttribute('data-pathname')).toBe(
      '/portal/profile',
    )
    expect(testState.auth.clearAuth).not.toHaveBeenCalled()
  })

  it('exposes personal settings and about in the avatar dropdown while omitting duplicate portal links', async () => {
    const container = await renderWithProviders('/')
    const userButton = container.querySelector(
      '.soha-dual-rail__user-btn',
    ) as HTMLButtonElement | null

    await act(async () => {
      userButton?.click()
      await Promise.resolve()
    })

    const items = Array.from(document.querySelectorAll('.ant-dropdown-menu-item')).map(
      (item) => item.textContent ?? '',
    )
    expect(items.some((text) => text.includes('个人设置'))).toBe(true)
    expect(items.some((text) => text.includes('关于'))).toBe(true)
    expect(items.some((text) => text.includes('个人中心'))).toBe(false)
    expect(testState.auth.clearAuth).not.toHaveBeenCalled()
  })

  it('omits portal and password shortcuts from the avatar dropdown while keeping personal settings', async () => {
    const container = await renderWithProviders('/', {
      permissionKeys: [...testState.snapshot.permissionKeys, 'identity.portal.view'],
      visibleMenuIds: [...testState.snapshot.visibleMenuIds, 'home-workbench'],
      visibleMenus: [
        ...testState.snapshot.visibleMenus,
        {
          id: 'home-workbench',
          path: '/portal',
          labelZh: '首页',
          labelEn: 'Home',
          iconKey: 'home',
          section: '',
          sortOrder: 1,
          enabled: true,
        },
      ],
    })
    const userButton = container.querySelector(
      '.soha-dual-rail__user-btn',
    ) as HTMLButtonElement | null
    expect(userButton).not.toBeNull()

    await act(async () => {
      userButton?.click()
      await Promise.resolve()
    })

    const itemTexts = Array.from(document.querySelectorAll('.ant-dropdown-menu-item')).map(
      (item) => item.textContent ?? '',
    )
    expect(itemTexts.some((text) => text.includes('个人设置'))).toBe(true)
    expect(itemTexts.some((text) => text.includes('门户首页'))).toBe(false)
    expect(itemTexts.some((text) => text.includes('修改密码'))).toBe(false)
    expect(testState.auth.clearAuth).not.toHaveBeenCalled()
  })

  it('hides the portal shortcut when the home workbench menu is disabled', async () => {
    const container = await renderWithProviders('/')
    expect(container.querySelector('.soha-header')).toBeNull()
    expect(
      container.querySelector('.soha-dual-rail__utils button[aria-label^="待办收件箱"]'),
    ).toBeNull()
    const userButton = container.querySelector(
      '.soha-dual-rail__user-btn',
    ) as HTMLButtonElement | null

    await act(async () => {
      userButton?.click()
      await Promise.resolve()
    })

    expect(
      Array.from(document.querySelectorAll('.ant-dropdown-menu-item')).some((item) =>
        item.textContent?.includes('门户首页'),
      ),
    ).toBe(false)
  })

  it('unifies portal inside dual-rail sidebar with global Heya shortcut, group sub-menu, and header breadcrumb', async () => {
    const container = await renderWithProviders(
      '/portal?tag=AI%20%E4%B8%8E%E5%A4%A7%E6%A8%A1%E5%9E%8B',
      {
        permissionKeys: [
          ...testState.snapshot.permissionKeys,
          'identity.portal.view',
          'apphosting.apps.publish',
          'observe.ai.view',
          'observe.ai.chat',
        ],
        visibleMenuIds: [...testState.snapshot.visibleMenuIds, 'home-workbench'],
        visibleMenus: [
          ...testState.snapshot.visibleMenus,
          {
            id: 'home-workbench',
            path: '/portal',
            labelZh: '门户',
            labelEn: 'Portal',
            iconKey: 'home',
            section: '',
            sortOrder: 1,
            enabled: true,
          },
        ],
      },
    )

    const masterLabels = Array.from(
      container.querySelectorAll('.soha-dual-rail__wb-list button'),
    ).map((btn) => btn.getAttribute('aria-label') ?? '')
    expect(masterLabels[0]).toBe('门户')
    expect(masterLabels[1]).toBe('打开 Heya')
    expect(masterLabels[2]).toBe('空间工作台')

    const subnav = container.querySelector('.soha-dual-rail__subnav')
    const subnavLabels = Array.from(subnav?.querySelectorAll('button') ?? []).map(
      (btn) => btn.getAttribute('aria-label') ?? '',
    )
    expect(subnavLabels.some((label) => label.includes('企业应用'))).toBe(true)
    expect(subnavLabels.some((label) => label.includes('空间地图'))).toBe(false)
    expect(subnavLabels.some((label) => label.includes('同事作品'))).toBe(true)
    expect(subnavLabels.some((label) => label.includes('我的作品'))).toBe(true)
    expect(subnavLabels.some((label) => label.includes('待办收件箱'))).toBe(false)
    expect(subnavLabels.some((label) => label.includes('收藏'))).toBe(false)
    expect(subnavLabels.some((label) => label.includes('账户安全'))).toBe(false)
    expect(subnav?.querySelector('.soha-animated-icon[data-icon="layout-grid"]')).not.toBeNull()
    expect(
      container.querySelector('.soha-dual-rail [class*="anticon-"]:not(.soha-animated-icon)'),
    ).toBeNull()

    expect(container.querySelector('.soha-header')).toBeNull()
    expect(container.querySelector('[data-testid="announcement-bell"]')).not.toBeNull()

    const shortcut = container.querySelector<HTMLButtonElement>(
      '.soha-dual-rail__utils button[aria-label^="待办收件箱"]',
    )
    expect(shortcut).not.toBeNull()
    expect(shortcut?.querySelector('.soha-animated-icon[data-icon="inbox"]')).not.toBeNull()
    await act(async () => shortcut?.click())
    expect(container.querySelector('[data-testid="page"]')?.getAttribute('data-pathname')).toBe(
      '/portal/inbox',
    )
    expect(container.querySelector('.soha-dual-rail-shell.is-single-rail')).not.toBeNull()
    expect(container.querySelector('.soha-dual-rail__subnav')).toBeNull()
    expect(shortcut?.classList.contains('is-active')).toBe(true)
  })

  it('opens the office under the space workbench and filters its room navigation by permission', async () => {
    const container = await renderWithProviders('/portal', {
      permissionKeys: [...testState.snapshot.permissionKeys, 'identity.portal.view'],
    })
    const spaceButton = container.querySelector<HTMLButtonElement>(
      '.soha-dual-rail__wb-list button[aria-label="空间工作台"]',
    )
    expect(spaceButton).not.toBeNull()
    await act(async () => spaceButton?.click())
    expect(container.querySelector('[data-testid="page"]')?.getAttribute('data-pathname')).toBe(
      '/space/office',
    )
    const subnav = container.querySelector('.soha-dual-rail__subnav')
    const subnavLabels = Array.from(subnav?.querySelectorAll('button') ?? []).map(
      (btn) => btn.getAttribute('aria-label') ?? '',
    )
    expect(subnav?.querySelector('[aria-current="page"]')?.getAttribute('aria-label')).toContain(
      '办公区',
    )
    expect(subnavLabels.some((label) => label.includes('机房'))).toBe(false)
    expect(subnavLabels.some((label) => label.includes('公司网络'))).toBe(
      import.meta.env.VITE_SOHA_SPACE_NETWORK_PREVIEW === '1',
    )
    expect(subnavLabels.some((label) => label.includes('个人助手'))).toBe(false)
  })

  it.each(['observe.ai.chat', 'space_map.assistant_visits.view_all'])(
    'opens assistant visits with the Portal and %s permissions',
    async (assistantPermission) => {
      const container = await renderWithProviders('/space/office', {
        permissionKeys: [
          ...testState.snapshot.permissionKeys,
          'identity.portal.view',
          assistantPermission,
        ],
      })
      const subnav = container.querySelector('.soha-dual-rail__subnav')
      const item = Array.from(subnav?.querySelectorAll('button') ?? []).find((button) =>
        (button.getAttribute('aria-label') ?? '').includes('个人助手'),
      )
      expect(item).toBeDefined()
      await act(async () => item?.click())
      expect(container.querySelector('[data-testid="page"]')?.getAttribute('data-pathname')).toBe(
        '/space/assistants',
      )
    },
  )

  it('merges historical Chat message search into the global command palette (⌘K)', async () => {
    const getSpy = vi.spyOn(api, 'get').mockImplementation(async (path: string) => {
      if (path.startsWith('/copilot/messages/search?')) {
        return {
          data: {
            items: [
              {
                sessionId: 'session-42',
                sessionTitle: '集群 502 排障',
                messageId: 'msg-hit-1',
                role: 'assistant',
                snippet: 'ingress-nginx upstream timeout 排查步骤',
                createdAt: '2026-12-06T12:00:00Z',
              },
            ],
          },
        }
      }
      return { data: {} }
    })
    try {
      const container = await renderWithProviders('/ai-workbench/chat', {
        permissionKeys: [
          ...testState.snapshot.permissionKeys,
          'observe.ai.view',
          'observe.ai.chat',
        ],
      })
      const trigger = container.querySelector<HTMLButtonElement>(
        '.soha-dual-rail__search-slot button',
      )
      expect(trigger).not.toBeNull()
      await act(async () => {
        trigger!.click()
        await new Promise((resolve) => setTimeout(resolve, 30))
      })
      const input = document.body.querySelector<HTMLInputElement>('.soha-cmdk-input')
      expect(input).not.toBeNull()
      expect(input?.placeholder).toContain('历史对话')
      await act(async () => {
        Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(
          input,
          'ingress',
        )
        input!.dispatchEvent(new Event('input', { bubbles: true }))
        await new Promise((resolve) => setTimeout(resolve, 320))
      })
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 40))
      })
      expect(getSpy).toHaveBeenCalledWith(
        expect.stringContaining('/copilot/messages/search?q=ingress&workspace=chat'),
      )
      const hitButton = Array.from(
        document.body.querySelectorAll<HTMLButtonElement>('.soha-cmdk-item'),
      ).find((button) => button.textContent?.includes('集群 502 排障'))
      expect(hitButton).toBeDefined()
      expect(hitButton?.textContent).toContain('ingress-nginx upstream timeout')
      await act(async () => {
        hitButton!.click()
        await new Promise((resolve) => setTimeout(resolve, 20))
      })
      const pageProbe = container.querySelector('[data-testid="page"]')
      expect(pageProbe?.getAttribute('data-pathname')).toBe('/ai-workbench/chat')
      expect(pageProbe?.getAttribute('data-search')).toContain('session=session-42')
      expect(pageProbe?.getAttribute('data-search')).toContain('message=msg-hit-1')
    } finally {
      getSpy.mockRestore()
    }
  })

  it('renders Lens cluster hub + resource pane for K8s workbench only, supports unpinned edge-tab hover/pin, and ranks kubectl aliases + recent jumps in Cmd+K', async () => {
    const k8sSnapshot: Partial<PermissionSnapshot> = {
      permissionKeys: [
        'workspace.resource.view',
        'workspace.application.view',
        'overview.view',
        'platform.pods.view',
        'platform.network.services.view',
        'delivery.applications.view',
      ],
      visibleMenuIds: ['dashboard', 'workloads', 'pods', 'services', 'builds'],
      visibleMenus: [
        {
          id: 'dashboard',
          path: '/',
          labelZh: '总览',
          labelEn: 'Dashboard',
          iconKey: 'gauge',
          section: 'platform',
          sortOrder: 1,
          enabled: true,
        },
        {
          id: 'workloads',
          path: '/workloads',
          labelZh: '工作负载',
          labelEn: 'Workloads',
          iconKey: 'boxes',
          sortOrder: 10,
          enabled: true,
        },
        {
          id: 'pods',
          parentId: 'workloads',
          path: '/workloads/pods',
          labelZh: 'Pods',
          labelEn: 'Pods',
          iconKey: 'boxes',
          sortOrder: 11,
          enabled: true,
        },
        {
          id: 'services',
          path: '/network/services',
          labelZh: 'Services',
          labelEn: 'Services',
          iconKey: 'network',
          sortOrder: 20,
          enabled: true,
        },
        {
          id: 'builds',
          path: '/applications',
          labelZh: '应用中心',
          labelEn: 'Applications',
          iconKey: 'blocks',
          sortOrder: 30,
          enabled: true,
        },
      ],
    }

    const appContainer = await renderWithProviders('/applications', k8sSnapshot)
    expect(appContainer.querySelector('.soha-dual-rail__k8s-nav')).toBeNull()
    expect(appContainer.querySelector('.soha-k8s-hub__tile')).toBeNull()

    testState.prefs.workbenchRailPinned = false
    testState.prefs.recentNavPaths = { 'user-admin': ['/workloads/pods'] }
    const k8sContainer = await renderWithProviders('/', k8sSnapshot)

    expect(
      k8sContainer.querySelector('.soha-dual-rail__subnav.is-narrow.is-k8s-hub'),
    ).not.toBeNull()
    expect(k8sContainer.querySelector('.soha-dual-rail__k8s-nav')).not.toBeNull()
    await vi.waitFor(() =>
      expect(k8sContainer.querySelectorAll('.soha-k8s-hub__tile')).toHaveLength(2),
    )

    const edgeTab = k8sContainer.querySelector<HTMLButtonElement>('.soha-dual-rail__left-edge-tab')
    const leftCol = k8sContainer.querySelector('.soha-dual-rail__left-col')
    expect(edgeTab).not.toBeNull()
    expect(leftCol?.classList.contains('is-unpinned')).toBe(true)
    expect(leftCol?.classList.contains('is-floating')).toBe(false)

    await act(async () => {
      edgeTab!.click()
      await Promise.resolve()
    })
    expect(k8sContainer.querySelector('.soha-dual-rail__left-col.is-floating')).not.toBeNull()

    const searchBtn = k8sContainer.querySelector<HTMLButtonElement>(
      '.soha-dual-rail__search-slot button',
    )
    await act(async () => {
      searchBtn!.click()
      await new Promise((resolve) => setTimeout(resolve, 30))
    })

    const initialGroupTitles = Array.from(
      document.body.querySelectorAll('.soha-cmdk-group-title'),
    ).map((el) => el.textContent)
    expect(initialGroupTitles).toContain('最近访问')

    const input = document.body.querySelector<HTMLInputElement>('.soha-cmdk-input')!
    await act(async () => {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, ':svc')
      input.dispatchEvent(new Event('input', { bubbles: true }))
      await Promise.resolve()
    })
    const firstItem = document.body.querySelector('.soha-cmdk-item')
    expect(firstItem?.textContent).toContain('Services')
    expect(firstItem?.querySelector('.soha-cmdk-item__alias')?.textContent).toBe('svc')

    await act(async () => {
      document.body.querySelector<HTMLButtonElement>('.soha-cmdk-item')?.click()
      await Promise.resolve()
    })

    const pinBtn = k8sContainer.querySelector<HTMLButtonElement>('.soha-rail-pin-btn')
    expect(pinBtn).not.toBeNull()
    await act(async () => {
      pinBtn!.click()
      await Promise.resolve()
    })
    expect(testState.prefs.setWorkbenchRailPinned).toHaveBeenCalledWith(true)
  })

  it('degrades regular and K8s shells progressively right-to-left without rendering .soha-header', async () => {
    setViewportWidth(1280)
    const k8sContainer = await renderWithProviders('/workloads/overview')
    const sider = () => k8sContainer.querySelector<HTMLElement>('.soha-sider')!

    for (const width of [1280, 900, 700, 540, 390]) {
      await act(async () => {
        setViewportWidth(width)
      })
      expect(k8sContainer.querySelector('.soha-header')).toBeNull()
      expect(k8sContainer.querySelector('.ant-breadcrumb')).toBeNull()
    }

    await act(async () => {
      setViewportWidth(1280)
    })
    expect(sider().style.width).toBe('328px')
    expect(k8sContainer.querySelector('.soha-dual-rail__k8s-nav:not(.is-overlay)')).not.toBeNull()
    expect(k8sContainer.querySelector('.soha-k8s-nav-toggle')).toBeNull()
    expect(k8sContainer.querySelectorAll('[data-testid="platform-scope-trigger"]')).toHaveLength(0)
    expect(k8sContainer.querySelector('.soha-k8s-nav__filter')).toBeNull()
    expect(
      k8sContainer.querySelector('.soha-k8s-nav__resize-handle[role="separator"]'),
    ).not.toBeNull()

    await act(async () => {
      setViewportWidth(700)
    })
    expect(sider().style.width).toBe('128px')
    expect(
      k8sContainer.querySelector('.soha-dual-rail__k8s-nav.is-overlay:not(.is-open)'),
    ).not.toBeNull()
    expect(k8sContainer.querySelectorAll('[data-testid="platform-scope-trigger"]')).toHaveLength(0)
    const k8sToggle = k8sContainer.querySelector<HTMLButtonElement>('.soha-k8s-nav-toggle')!
    expect(k8sToggle).not.toBeNull()

    await act(async () => {
      k8sToggle.click()
    })
    expect(k8sContainer.querySelector('.soha-dual-rail__k8s-nav.is-overlay.is-open')).not.toBeNull()

    await act(async () => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    })
    expect(k8sContainer.querySelector('.soha-dual-rail__k8s-nav.is-overlay.is-open')).toBeNull()

    await act(async () => {
      setViewportWidth(540)
    })
    expect(sider().style.width).toBe('68px')
    expect(k8sContainer.querySelector('.soha-dual-rail__left-col.is-unpinned')).not.toBeNull()
    expect(k8sContainer.querySelector('.soha-dual-rail__left-edge-tab')).not.toBeNull()
    expect(k8sContainer.querySelector('.soha-sider.is-subnav-hidden')).toBeNull()
    const pinBtn = k8sContainer.querySelector<HTMLButtonElement>('.soha-rail-pin-btn')!
    expect(pinBtn.disabled).toBe(true)
    await act(async () => {
      pinBtn.click()
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'b', metaKey: true, bubbles: true }))
    })
    expect(k8sContainer.querySelector('.soha-dual-rail__left-col.is-floating')).not.toBeNull()
    expect(testState.prefs.setWorkbenchRailPinned).not.toHaveBeenCalled()
    expect(testState.prefs.toggleWorkbenchRailPinned).not.toHaveBeenCalled()

    await act(async () => {
      setViewportWidth(390)
    })
    expect(sider().style.width).toBe('0px')
    expect(k8sContainer.querySelector('.soha-sider.is-subnav-hidden')).not.toBeNull()
    const edgeTab = k8sContainer.querySelector<HTMLButtonElement>('.soha-dual-rail__left-edge-tab')!
    await act(async () => {
      edgeTab.click()
    })
    expect(k8sContainer.querySelector('.soha-dual-rail__left-col.is-floating')).not.toBeNull()
    expect(k8sContainer.querySelector('.soha-dual-rail__subnav.is-floating')).not.toBeNull()

    const backdrop = k8sContainer.querySelector<HTMLElement>('.soha-dual-rail__backdrop')!
    await act(async () => {
      backdrop.click()
    })
    expect(k8sContainer.querySelector('.soha-dual-rail__left-col.is-floating')).toBeNull()
    expect(k8sContainer.querySelector('.soha-dual-rail__subnav.is-floating')).toBeNull()

    await act(async () => {
      setViewportWidth(1280)
    })
    expect(sider().style.width).toBe('328px')
    expect(k8sContainer.querySelector('.soha-dual-rail__left-col.is-unpinned')).toBeNull()
    expect(k8sContainer.querySelector('.soha-dual-rail__k8s-nav:not(.is-overlay)')).not.toBeNull()

    setViewportWidth(700)
    const deliveryContainer = await renderWithProviders('/applications')
    const deliverySider = () => deliveryContainer.querySelector<HTMLElement>('.soha-sider')!
    expect(deliverySider().style.width).toBe('128px')

    await act(async () => {
      setViewportWidth(540)
    })
    expect(deliverySider().style.width).toBe('68px')

    await act(async () => {
      setViewportWidth(390)
    })
    expect(deliverySider().style.width).toBe('0px')
    expect(deliveryContainer.querySelector('.soha-sider.is-subnav-hidden')).not.toBeNull()

    setViewportWidth(1280)
    const clustersContainer = await renderWithProviders('/clusters', {
      permissionKeys: [
        'workspace.resource.view',
        'platform.clusters.view',
        'platform.deployment.view',
      ],
      visibleMenuIds: ['clusters', 'resource-comparison'],
      visibleMenus: [
        {
          id: 'clusters',
          path: '/clusters',
          labelZh: '集群',
          labelEn: 'Clusters',
          iconKey: 'globe',
          section: 'platform',
          sortOrder: 1,
          enabled: true,
        },
        {
          id: 'resource-comparison',
          path: '/resource-comparison',
          labelZh: '差异对比',
          labelEn: 'Resource Comparison',
          iconKey: 'diff',
          section: 'platform',
          sortOrder: 2,
          enabled: true,
        },
      ],
    })
    expect(clustersContainer.querySelector('.soha-dual-rail__k8s-nav')).toBeNull()
    expect(
      clustersContainer.querySelector('.soha-dual-rail__subnav.is-narrow.is-k8s-hub'),
    ).not.toBeNull()
    expect(clustersContainer.querySelector('[aria-label="差异对比"]')).not.toBeNull()
  })
})
