/** @vitest-environment jsdom */

import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import type { PermissionSnapshot } from '@/types'
import { useSpaceMapActivityBeacon } from './use-space-map-activity'

const testState = vi.hoisted(() => ({
  snapshot: {
    permissionKeys: ['identity.portal.view'],
    visibleMenuIds: [],
    visibleMenus: [],
  } as PermissionSnapshot,
  userId: 'u-1' as string | undefined,
  recordActivity: vi.fn(async () => undefined),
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
  useAuthStore: (selector: (state: { user?: { userId: string } }) => unknown) =>
    selector({ user: testState.userId ? { userId: testState.userId } : undefined }),
}))

vi.mock('@/services/api-client', () => ({
  api: { postVoid: testState.recordActivity },
}))

function Beacon() {
  useSpaceMapActivityBeacon()
  return null
}

let containers: HTMLDivElement[] = []
let roots: Array<ReturnType<typeof createRoot>> = []

async function render(route = '/portal/space-map') {
  const container = document.createElement('div')
  document.body.appendChild(container)
  containers.push(container)
  const root = createRoot(container)
  roots.push(root)
  await act(async () => {
    root.render(
      <MemoryRouter initialEntries={[route]}>
        <Beacon />
      </MemoryRouter>,
    )
  })
  return container
}

function press(type: 'pointerdown' | 'keydown') {
  window.dispatchEvent(new Event(type, { bubbles: true }))
}

describe('useSpaceMapActivityBeacon', () => {
  let now = 1_000_000

  beforeAll(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
    Object.defineProperty(document, 'visibilityState', {
      configurable: true,
      get: () => 'visible',
    })
  })

  beforeEach(() => {
    now = 1_000_000
    testState.userId = 'u-1'
    testState.snapshot.permissionKeys = ['identity.portal.view']
    vi.spyOn(Date, 'now').mockImplementation(() => now)
    vi.spyOn(document, 'hasFocus').mockReturnValue(true)
  })

  afterEach(async () => {
    await act(async () => {
      for (const root of roots) root.unmount()
    })
    roots = []
    for (const container of containers) container.remove()
    containers = []
    vi.clearAllMocks()
    vi.restoreAllMocks()
  })

  it('records at most one interaction per minute while foregrounded', async () => {
    await render()
    await act(async () => {
      press('pointerdown')
    })
    expect(testState.recordActivity).toHaveBeenCalledTimes(1)

    now += 30_000
    await act(async () => {
      press('keydown')
    })
    expect(testState.recordActivity).toHaveBeenCalledTimes(1)

    now += 31_000
    await act(async () => {
      press('keydown')
    })
    expect(testState.recordActivity).toHaveBeenCalledTimes(2)
  })

  it('does not record while the document is unfocused', async () => {
    vi.spyOn(document, 'hasFocus').mockReturnValue(false)
    await render()
    await act(async () => {
      press('pointerdown')
    })
    expect(testState.recordActivity).not.toHaveBeenCalled()
  })

  it('records foreground interactions in a Soha workbench outside the portal', async () => {
    await render('/compute')
    await act(async () => {
      press('pointerdown')
    })
    expect(testState.recordActivity).toHaveBeenCalledTimes(1)
  })

  it('does not record without a user or without portal permission', async () => {
    testState.userId = undefined
    await render('/portal/space-map')
    await act(async () => {
      press('pointerdown')
    })
    expect(testState.recordActivity).not.toHaveBeenCalled()
    testState.userId = 'u-1'
    testState.snapshot.permissionKeys = []
    await render()
    await act(async () => {
      press('pointerdown')
    })
    expect(testState.recordActivity).not.toHaveBeenCalled()
  })
})
