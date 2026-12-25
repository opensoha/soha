/** @vitest-environment jsdom */

import { act, useEffect } from 'react'
import { App as AntdApp } from 'antd'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createRoot } from 'react-dom/client'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { SplitCardDrawerHost, useSplitCardDrawerStore } from '@/components/split-card-drawer'
import { usePreferencesStore } from '@/stores/preferences-store'
import type { PermissionSnapshot } from '@/types'
import { PortalSpaceMapPage, SpaceMachineRoomPage, SpaceOfficePage } from './page'

function LocationProbe() {
  const { pathname, search, hash } = useLocation()
  return <span data-testid="location" data-href={pathname + search + hash} />
}

const sceneState = vi.hoisted(() => ({
  mounts: 0,
  unmounts: 0,
  renders: [] as Array<{
    selectedId?: string
    focusRequest: number
    placements: Array<{ id: string; activity?: string }>
    buildingFloors?: Array<{
      id: string
      floorNumber: number
      people: Array<{ userId: string; displayName: string; activity: string }>
    }>
  }>,
}))

vi.mock('./scene', () => {
  function MockSpaceMapScene(props: {
    selectedId?: string
    focusRequest: number
    placements: Array<{ id: string; activity?: string }>
    buildingFloors?: Array<{
      id: string
      floorNumber: number
      people: Array<{ userId: string; displayName: string; activity: string }>
    }>
  }) {
    useEffect(() => {
      sceneState.mounts += 1
      return () => {
        sceneState.unmounts += 1
      }
    }, [])
    sceneState.renders.push({
      selectedId: props.selectedId,
      focusRequest: props.focusRequest,
      placements: props.placements,
      buildingFloors: props.buildingFloors,
    })
    return (
      <div
        data-testid="space-map-scene"
        data-focus={String(props.focusRequest)}
        data-selected={props.selectedId ?? ''}
      />
    )
  }
  return { default: MockSpaceMapScene }
})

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
  useAuthStore: (
    selector: (state: { user: { userId: string }; sessionGeneration: number }) => unknown,
  ) => selector({ user: { userId: 'u-viewer' }, sessionGeneration: 1 }),
}))

vi.mock('@/services/api-client', async () => {
  const { ApiError } = await import('@/services/api-error')
  return {
    ApiError,
    api: {
      get: (path: string) => testState.get(path),
      getEnvelope: (path: string) => testState.get(path),
      put: vi.fn(),
      postVoid: vi.fn(async () => undefined),
    },
  }
})

let containers: HTMLDivElement[] = []
let roots: Array<ReturnType<typeof createRoot>> = []
const resizeObservers: Array<{
  callback: ResizeObserverCallback
  targets: Element[]
}> = []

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

function setDefaultResponses(options?: { machineRoom?: boolean; canManage?: boolean }) {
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
      canManage: options?.canManage ?? false,
      canViewMachineRoom: options?.machineRoom ?? false,
    },
    '/space-map/people': { items: [] },
    '/space-map/floors/floor-1/seats/seat-1/showcase': {
      unavailableSources: [],
      skills: [],
      experienceCards: [],
      demos: [],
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
    if (path in testState.responses) return testState.responses[path]
    return {}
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

async function render(route = '/space/office', options?: { withHost?: boolean }) {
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
            {options?.withHost ? <SplitCardDrawerHost /> : null}
          </MemoryRouter>
        </QueryClientProvider>
      </AntdApp>,
    )
  })
  await flush()
  return container
}

function findButtonByText(root: ParentNode, text: string) {
  return Array.from(root.querySelectorAll<HTMLButtonElement>('button')).find(
    (btn) => btn.textContent?.replace(/\s+/g, '') === text,
  )
}

describe('Space workbench map pages', () => {
  beforeAll(() => {
    class ResizeObserverMock {
      private readonly record: { callback: ResizeObserverCallback; targets: Element[] }
      constructor(callback: ResizeObserverCallback) {
        this.record = { callback, targets: [] }
        resizeObservers.push(this.record)
      }
      observe(target: Element) {
        this.record.targets.push(target)
      }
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
    usePreferencesStore.setState({ drawerPresentation: 'split-card' })
    sceneState.mounts = 0
    sceneState.unmounts = 0
    sceneState.renders = []
    resizeObservers.length = 0
    testState.snapshot.permissionKeys = ['identity.portal.view']
    setDefaultResponses()
  })

  afterEach(async () => {
    await act(async () => {
      useSplitCardDrawerStore.getState().resetSplitCard()
      for (const root of roots) root.unmount()
    })
    roots = []
    for (const container of containers) container.remove()
    containers = []
    document.querySelectorAll('.ant-modal-root').forEach((node) => node.remove())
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
    const buttons = () =>
      Array.from(container.querySelectorAll<HTMLButtonElement>('.soha-space-map-placement'))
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
    expect(
      container.querySelector('[data-testid="space-map-scene"]')?.getAttribute('data-selected'),
    ).toBe('seat-2')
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
      if (path === '/space-map/floors') return testState.responses[path]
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

  it('opens FloorLayoutEditor in Pane 4 with wide toggle and discard guard without remounting the 3D scene', async () => {
    setDefaultResponses({ canManage: true })
    const container = await render('/space/office', { withHost: true })
    await waitFor(container, '[data-testid="space-map-scene"]')
    expect(sceneState.mounts).toBe(1)

    const manageButton = container.querySelector<HTMLButtonElement>('button[aria-label="管理布局"]')
    expect(manageButton).not.toBeNull()
    await act(async () => {
      manageButton?.click()
    })
    await flush()
    const editItem = Array.from(document.querySelectorAll<HTMLElement>('[role="menuitem"]')).find(
      (item) => item.textContent?.includes('编辑当前楼层'),
    )
    expect(editItem).toBeDefined()
    await act(async () => {
      editItem?.click()
    })
    await flush()

    const inspector = await waitFor(container, '[data-testid="floor-layout-editor-inspector"]')
    expect(inspector.classList.contains('is-closed')).toBe(false)
    expect(inspector.classList.contains('is-wide')).toBe(true)
    expect(inspector.textContent).toContain('编辑楼层布局')

    const modeButton = inspector.querySelector<HTMLButtonElement>(
      '.soha-split-card-drawer__mode-btn',
    )
    expect(modeButton).not.toBeNull()
    await act(async () => {
      modeButton?.click()
    })
    await flush()
    expect(inspector.classList.contains('is-wide')).toBe(false)

    const nameInput = inspector.querySelector<HTMLInputElement>(
      '.soha-space-map-editor-fields input',
    )
    expect(nameInput).not.toBeNull()
    await act(async () => {
      const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set
      setter?.call(nameInput, 'North Office Updated')
      nameInput?.dispatchEvent(new Event('input', { bubbles: true }))
    })
    await flush()

    const closeButton = inspector.querySelector<HTMLButtonElement>(
      '.soha-split-card-drawer__close-btn',
    )
    await act(async () => {
      closeButton?.click()
    })
    await flush()
    expect(document.body.textContent).toContain('放弃未保存的布局修改？')
    expect(document.querySelectorAll('.ant-modal-confirm')).toHaveLength(1)

    await act(async () => {
      closeButton?.click()
    })
    await flush()
    expect(document.querySelectorAll('.ant-modal-confirm')).toHaveLength(1)

    const keepButton = findButtonByText(document.body, '继续编辑')
    await act(async () => {
      keepButton?.click()
    })
    await flush()
    expect(inspector.classList.contains('is-closed')).toBe(false)
    expect(nameInput?.value).toBe('North Office Updated')

    const cancelButton = findButtonByText(inspector, '取消')
    await act(async () => {
      cancelButton?.click()
    })
    await flush()
    const discardButton = findButtonByText(document.body, '放弃修改')
    await act(async () => {
      discardButton?.click()
    })
    await flush()

    expect(container.querySelector('[data-testid="floor-layout-editor-inspector"]')).toBeNull()
    expect(sceneState.mounts).toBe(1)
    expect(sceneState.unmounts).toBe(0)
  })

  it('opens placement details and avatar customizer in Pane 4 and yields to FloorLayoutEditor without remounting', async () => {
    setDefaultResponses({ canManage: true })
    const container = await render('/space/office', { withHost: true })
    await waitFor(container, '[data-testid="space-map-scene"]')
    expect(sceneState.mounts).toBe(1)

    expect(container.querySelector('.soha-space-map-details')).toBeNull()

    const firstPlacement = container.querySelector<HTMLButtonElement>('.soha-space-map-placement')
    await act(async () => {
      firstPlacement?.click()
    })
    await flush()

    const detailsInspector = await waitFor(container, '[data-testid="space-map-details-inspector"]')
    expect(detailsInspector.classList.contains('is-closed')).toBe(false)
    expect(detailsInspector.textContent).toContain('Seat 1')

    const manageButton = container.querySelector<HTMLButtonElement>('button[aria-label="管理布局"]')
    await act(async () => {
      manageButton?.click()
    })
    await flush()
    const editItem = Array.from(document.querySelectorAll<HTMLElement>('[role="menuitem"]')).find(
      (item) => item.textContent?.includes('编辑当前楼层'),
    )
    await act(async () => {
      editItem?.click()
    })
    await flush()

    expect(container.querySelector('[data-testid="space-map-details-inspector"]')).toBeNull()
    const editorInspector = await waitFor(
      container,
      '[data-testid="floor-layout-editor-inspector"]',
    )
    expect(editorInspector.classList.contains('is-closed')).toBe(false)
    expect(document.querySelector('.ant-modal')).toBeNull()
    expect(sceneState.mounts).toBe(1)
    expect(sceneState.unmounts).toBe(0)
  })

  it('opens SeatMapImportModal in Pane 4 SplitInspector instead of a modal', async () => {
    testState.snapshot.permissionKeys.push('observe.ai.chat')
    setDefaultResponses({ canManage: true })
    const container = await render('/space/office', { withHost: true })
    await waitFor(container, '[data-testid="space-map-scene"]')

    const manageButton = container.querySelector<HTMLButtonElement>('button[aria-label="管理布局"]')
    await act(async () => {
      manageButton?.click()
    })
    await flush()
    const importItem = Array.from(document.querySelectorAll<HTMLElement>('[role="menuitem"]')).find(
      (item) => item.textContent?.includes('AI 导入座位图'),
    )
    expect(importItem).toBeDefined()
    await act(async () => {
      importItem?.click()
    })
    await flush()

    const importInspector = await waitFor(container, '[data-testid="seat-map-import-inspector"]')
    expect(importInspector.classList.contains('is-closed')).toBe(false)
    expect(document.querySelector('.ant-modal')).toBeNull()
  })

  it('passes real multi-floor office datasets and headcounts into building overview instead of synthetic fixtures', async () => {
    const f1 = {
      id: 'hq-1f',
      name: '1F · 运营层',
      kind: 'office' as const,
      version: 1,
      width: 36,
      depth: 24,
      placements: [
        { id: 's1', label: 'OPS-01', kind: 'seat' as const, x: 2, y: 9, userId: 'u-1' },
        { id: 's2', label: 'OPS-02', kind: 'seat' as const, x: 4, y: 9, userId: 'u-2' },
      ],
      people: [
        { userId: 'u-1', displayName: 'Ada', activity: 'active' as const },
        { userId: 'u-2', displayName: 'Bob', activity: 'inactive' as const },
      ],
    }
    const f2 = {
      id: 'hq-2f',
      name: '2F · 研发层',
      kind: 'office' as const,
      version: 1,
      width: 36,
      depth: 24,
      placements: [{ id: 's3', label: 'DEV-01', kind: 'seat' as const, x: 2, y: 9, userId: 'u-3' }],
      people: [{ userId: 'u-3', displayName: 'Lin', activity: 'active' as const }],
    }
    testState.responses = {
      '/space-map/floors': {
        floors: [
          { id: f1.id, name: f1.name, kind: f1.kind, version: f1.version },
          { id: f2.id, name: f2.name, kind: f2.kind, version: f2.version },
        ],
        canManage: false,
        canViewMachineRoom: false,
      },
      '/space-map/floors/hq-1f': { item: f1 },
      '/space-map/floors/hq-2f': { item: f2 },
    }
    const container = await render('/space/office?floorId=hq-1f')
    await waitFor(container, '[data-testid="space-map-scene"]')
    await flush()
    await flush()
    const last = sceneState.renders.at(-1)
    expect(
      last?.buildingFloors?.map((item) => [item.id, item.floorNumber, item.people.length]),
    ).toEqual([
      ['hq-1f', 1, 2],
      ['hq-2f', 2, 1],
    ])
  })

  it('folds controls into floating card headers without a detached toolbar and shows real rack capacity', async () => {
    setDefaultResponses({ canManage: true })
    const container = await render('/space/office', { withHost: true })
    await waitFor(container, '[data-testid="space-map-scene"]')

    expect(container.querySelector('.soha-space-map-toolbar')).toBeNull()
    expect(
      container.querySelector('.soha-space-map-list-panel__head .soha-space-map-floor-select'),
    ).not.toBeNull()
    expect(
      container.querySelector('.soha-space-map-list-panel__head .soha-space-map-search'),
    ).not.toBeNull()
    expect(
      container.querySelector('.soha-space-map-stage__head button[aria-label="管理布局"]'),
    ).not.toBeNull()

    const rackButton = Array.from(
      container.querySelectorAll<HTMLButtonElement>('.soha-space-map-placement'),
    ).find((btn) => btn.textContent?.includes('Rack 1'))
    expect(rackButton).toBeDefined()
    await act(async () => {
      rackButton?.click()
    })
    await flush()

    const detailsInspector = await waitFor(container, '[data-testid="space-map-details-inspector"]')
    expect(detailsInspector.textContent).toContain('机柜 U 位容量')
    expect(detailsInspector.textContent).not.toContain('Prometheus')
    expect(detailsInspector.textContent).not.toContain('SNMP v3')
  })
})
