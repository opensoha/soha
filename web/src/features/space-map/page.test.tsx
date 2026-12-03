/** @vitest-environment jsdom */

import { act } from 'react'
import { App as AntdApp } from 'antd'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createRoot } from 'react-dom/client'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import type { PermissionSnapshot } from '@/types'
import { PortalSpaceMapPage, SpaceMachineRoomPage, SpaceOfficePage } from './page'

function LocationProbe() {
  const { pathname, search, hash } = useLocation()
  return <span data-testid="location" data-href={pathname + search + hash} />
}

const sceneState = vi.hoisted(() => ({
  renders: [] as Array<{
    selectedId?: string
    focusRequest: number
    placements: Array<{ id: string; activity?: string }>
  }>,
}))

vi.mock('./scene', () => ({
  default: (props: {
    selectedId?: string
    focusRequest: number
    placements: Array<{ id: string; activity?: string }>
  }) => {
    sceneState.renders.push({
      selectedId: props.selectedId,
      focusRequest: props.focusRequest,
      placements: props.placements,
    })
    return (
      <div
        data-testid="space-map-scene"
        data-focus={String(props.focusRequest)}
        data-selected={props.selectedId ?? ''}
      />
    )
  },
}))

const testState = vi.hoisted(() => ({
  snapshot: {
    permissionKeys: ['identity.portal.view'],
    visibleMenuIds: [],
    visibleMenus: [],
  } as PermissionSnapshot,
  responses: {} as Record<string, unknown>,
  get: vi.fn(),
}))

vi.mock('@/features/auth/permission-snapshot', async () => {
  const actual = await vi.importActual<typeof import('@/features/auth/permission-snapshot')>(
    '@/features/auth/permission-snapshot',
  )
  return {
    ...actual,
    usePermissionSnapshot: () => ({
      data: { data: testState.snapshot },
      isPending: false,
      isError: false,
      error: null,
    }),
  }
})

vi.mock('@/stores/auth-store', () => ({
  useAuthStore: (selector: (state: { user: { userId: string } }) => unknown) =>
    selector({ user: { userId: 'u-viewer' } }),
}))

vi.mock('@/services/api-client', async () => {
  const { ApiError } = await import('@/services/api-error')
  return {
    ApiError,
    api: {
      get: (path: string) => testState.get(path),
      put: vi.fn(),
      postVoid: vi.fn(async () => undefined),
    },
  }
})

let containers: HTMLDivElement[] = []
let roots: Array<ReturnType<typeof createRoot>> = []

function floorFixture() {
  return {
    id: 'floor-1',
    name: 'North Office',
    kind: 'office' as const,
    version: 3,
    width: 20,
    depth: 15,
    placements: [
      { id: 'seat-1', label: 'Seat 1', kind: 'seat' as const, x: 1, y: 1, userId: 'u-1' },
      { id: 'seat-2', label: 'Seat 2', kind: 'seat' as const, x: 2, y: 1 },
      { id: 'rack-1', label: 'Rack 1', kind: 'rack' as const, x: 5, y: 5, rackUnits: 42 },
    ],
    people: [
      { userId: 'u-1', displayName: 'Ada', activity: 'active' as const },
      { userId: 'u-2', displayName: 'Bob', activity: 'unknown' as const },
    ],
  }
}

function setDefaultResponses(options?: { machineRoom?: boolean }) {
  const floor = floorFixture()
  testState.responses = {
    '/space-map/floors': {
      floors: [
        { id: floor.id, name: floor.name, kind: floor.kind, version: floor.version },
        ...(options?.machineRoom
          ? [
              {
                id: 'floor-mr',
                name: 'Server Room',
                kind: 'machine_room',
                version: 1,
              },
            ]
          : []),
      ],
      canManage: false,
      canViewMachineRoom: options?.machineRoom ?? false,
    },
    '/space-map/floors/floor-1': { item: floor },
    '/space-map/floors/floor-mr': {
      item: {
        ...floor,
        id: 'floor-mr',
        name: 'Server Room',
        kind: 'machine_room',
        placements: [{ id: 'room-rack', label: 'Room Rack', kind: 'rack', x: 3, y: 3 }],
        people: [],
      },
    },
  }
  testState.get.mockImplementation(async (path: string) => {
    if (path in testState.responses) return { data: testState.responses[path] }
    return { data: {} }
  })
}

async function flush() {
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 0))
    await Promise.resolve()
  })
}

async function waitFor(container: HTMLElement, selector: string) {
  for (let attempt = 0; attempt < 20; attempt += 1) {
    const found = container.querySelector(selector)
    if (found) return found as HTMLElement
    await flush()
  }
  throw new Error(`Timed out waiting for ${selector}`)
}

async function render(route = '/space/office') {
  const container = document.createElement('div')
  document.body.appendChild(container)
  containers.push(container)
  const root = createRoot(container)
  roots.push(root)
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  await act(async () => {
    root.render(
      <AntdApp>
        <QueryClientProvider client={queryClient}>
          <MemoryRouter initialEntries={[route]}>
            <LocationProbe />
            <Routes>
              <Route path="/portal/space-map" element={<PortalSpaceMapPage />} />
              <Route path="/space/office" element={<SpaceOfficePage />} />
              <Route path="/space/machine-room" element={<SpaceMachineRoomPage />} />
            </Routes>
          </MemoryRouter>
        </QueryClientProvider>
      </AntdApp>,
    )
  })
  await flush()
  return container
}

describe('Space workbench map pages', () => {
  beforeAll(() => {
    class ResizeObserverMock {
      observe() {}
      unobserve() {}
      disconnect() {}
    }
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
    vi.stubGlobal('ResizeObserver', ResizeObserverMock)
    vi.spyOn(window, 'getComputedStyle').mockImplementation(
      () => ({ getPropertyValue: () => '' }) as unknown as CSSStyleDeclaration,
    )
  })

  beforeEach(() => {
    sceneState.renders = []
    testState.snapshot.permissionKeys = ['identity.portal.view']
    setDefaultResponses()
  })

  afterEach(async () => {
    await act(async () => {
      for (const root of roots) root.unmount()
    })
    roots = []
    for (const container of containers) container.remove()
    containers = []
    vi.clearAllMocks()
  })

  it('does not request or render floor data without the portal permission', async () => {
    testState.snapshot.permissionKeys = []
    const container = await render()
    await flush()
    expect(container.textContent).toContain('无法访问空间地图')
    expect(testState.get).not.toHaveBeenCalled()
    expect(container.querySelector('[data-testid="space-map-scene"]')).toBeNull()
  })

  it('blocks direct access to the room page without its independent permission', async () => {
    setDefaultResponses({ machineRoom: true })
    const container = await render('/space/machine-room')
    expect(container.textContent).toContain('需要组织门户访问权限和机房查看权限')
    expect(testState.get).not.toHaveBeenCalled()
  })

  it('opens an authorized room placement from the legacy link, preserving its query and fragment', async () => {
    testState.snapshot.permissionKeys.push('space_map.machine_room.view')
    setDefaultResponses({ machineRoom: true })
    const suffix = '?floorId=floor-mr&placementId=room-rack&source=inventory#rack'
    const container = await render('/portal/space-map' + suffix)
    const scene = await waitFor(container, '[data-testid="space-map-scene"]')
    await flush()
    expect(container.querySelector('[data-testid="location"]')?.getAttribute('data-href')).toBe(
      '/space/machine-room' + suffix,
    )
    expect(container.textContent).toContain('机房')
    expect(scene.getAttribute('data-selected')).toBe('room-rack')
    expect(testState.get).not.toHaveBeenCalledWith('/space-map/floors/floor-1')
  })

  it('routes an unauthorized legacy room link into the office floor warning without requesting it', async () => {
    const suffix = '?floorId=floor-mr&placementId=room-rack'
    const container = await render('/portal/space-map' + suffix)
    await flush()
    expect(container.querySelector('[data-testid="location"]')?.getAttribute('data-href')).toBe(
      '/space/office' + suffix,
    )
    expect(container.textContent).toContain('无法打开该楼层')
    expect(testState.get).not.toHaveBeenCalledWith('/space-map/floors/floor-mr')
  })

  it('keeps an explicitly opened office page scoped to office floors even with room permission', async () => {
    testState.snapshot.permissionKeys.push('space_map.machine_room.view')
    setDefaultResponses({ machineRoom: true })
    const container = await render('/space/office?floorId=floor-mr')
    await flush()
    expect(container.textContent).toContain('无法打开该楼层')
    expect(testState.get).not.toHaveBeenCalledWith('/space-map/floors/floor-mr')
  })

  it('feeds placement activity from floor people into the scene', async () => {
    const container = await render()
    await waitFor(container, '[data-testid="space-map-scene"]')
    const last = sceneState.renders.at(-1)
    expect(last?.placements.find((item) => item.id === 'seat-1')?.activity).toBe('active')
    expect(last?.placements.find((item) => item.id === 'rack-1')?.activity).toBeUndefined()
  })

  it('selects and focuses placements from the keyboard-navigable list', async () => {
    const container = await render()
    await waitFor(container, '[data-testid="space-map-scene"]')
    const buttons = () => Array.from(container.querySelectorAll<HTMLButtonElement>('.soha-space-map-placement'))
    await act(async () => {
      buttons()[0].focus()
    })
    await act(async () => {
      buttons()[0].dispatchEvent(
        new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true, cancelable: true }),
      )
    })
    expect(document.activeElement).toBe(buttons()[1])
    await act(async () => {
      buttons()[1].click()
    })
    await flush()
    expect(buttons()[1].getAttribute('aria-pressed')).toBe('true')
    expect(container.querySelector('[data-testid="space-map-scene"]')?.getAttribute('data-selected')).toBe(
      'seat-2',
    )
  })

  it('renders an explicit state for an unknown deep-linked floor', async () => {
    const container = await render('/portal/space-map?floorId=missing')
    await flush()
    expect(container.textContent).toContain('无法打开该楼层')
    expect(container.querySelector('[data-testid="location"]')?.getAttribute('data-href')).toBe(
      '/space/office?floorId=missing',
    )
    expect(container.querySelector('[data-testid="space-map-scene"]')).toBeNull()
  })

  it('hides floor content when the floor request is forbidden', async () => {
    testState.get.mockImplementation(async (path: string) => {
      if (path === '/space-map/floors') return { data: testState.responses[path] }
      const { ApiError } = await import('@/services/api-error')
      throw new ApiError(403, 'forbidden', { method: 'GET', path })
    })
    const container = await render('/portal/space-map?floorId=floor-1')
    await flush()
    await flush()
    expect(container.textContent).toContain('无权查看该楼层')
    expect(container.textContent).not.toContain('Seat 1')
    expect(container.querySelector('[data-testid="space-map-scene"]')).toBeNull()
  })
})
