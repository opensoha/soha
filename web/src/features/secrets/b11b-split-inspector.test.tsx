/** @vitest-environment jsdom */

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App as AntdApp } from 'antd'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { SplitCardDrawerHost, useSplitCardDrawerStore } from '@/components/split-card-drawer'
import { SecretsPage } from './page'

const testState = vi.hoisted(() => ({
  getEnvelope: vi.fn(),
}))

vi.mock('@/services/api-client', () => ({
  api: {
    getEnvelope: (...args: unknown[]) => testState.getEnvelope(...args),
    post: vi.fn(async () => ({ data: {} })),
    patch: vi.fn(async () => ({ data: {} })),
    delete: vi.fn(async () => ({ data: {} })),
  },
}))

vi.mock('@/features/auth', () => ({
  hasPermission: () => true,
  usePermissionSnapshot: () => ({
    isLoading: false,
    isSuccess: true,
    data: {
      data: {
        permissionKeys: [
          'secret.view',
          'secret.create',
          'secret.update',
          'secret.rotate',
          'secret.revoke',
        ],
        visibleMenuIds: [],
        visibleMenus: [],
      },
    },
  }),
}))

let container: HTMLDivElement | null = null
let root: Root | null = null
let queryClient: QueryClient | null = null

async function flush(ticks = 3) {
  for (let i = 0; i < ticks; i += 1) {
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0))
    })
  }
}

beforeAll(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
  Object.defineProperty(window, 'matchMedia', {
    writable: true,
    value: vi.fn(() => ({
      matches: false,
      media: '',
      onchange: null,
      addListener: () => {},
      removeListener: () => {},
      addEventListener: () => {},
      removeEventListener: () => {},
      dispatchEvent: () => false,
    })),
  })
  Object.defineProperty(window, 'getComputedStyle', {
    writable: true,
    value: vi.fn(() => ({
      width: '0px',
      height: '0px',
      overflow: 'auto',
      getPropertyValue: () => '',
    })),
  })
})

afterEach(async () => {
  if (root) {
    await act(async () => {
      root!.unmount()
    })
    root = null
  }
  queryClient?.clear()
  queryClient = null
  container?.remove()
  container = null
  document.body.innerHTML = ''
  useSplitCardDrawerStore.getState().resetSplitCard()
  testState.getEnvelope.mockReset()
})

describe('B11b secrets SplitInspector behavior', () => {
  it('opens wide SplitInspector for secret version metadata without exposing plaintext and closes cleanly', async () => {
    testState.getEnvelope.mockImplementation(async (path: unknown) => {
      if (String(path).startsWith('/secrets/secret-1/versions')) {
        return {
          items: [
            {
              version: 2,
              status: 'active',
              checksum: 'sha256:v2digest',
              createdAt: '2026-12-16T08:00:00Z',
              createdBy: 'admin',
              plaintextValue: 'SHOULD_NEVER_RENDER_SECRET',
            },
          ],
        }
      }
      return {
        items: [
          {
            id: 'secret-1',
            name: 'Registry token',
            scopeType: 'workspace',
            scopeId: 'default',
            status: 'active',
            currentVersion: 2,
            bindings: [{ targetType: 'capability', targetRef: 'docker.projects.deploy.plan' }],
            createdBy: 'admin',
            createdAt: '2026-12-16T00:00:00Z',
            updatedAt: '2026-12-16T08:00:00Z',
          },
        ],
      }
    })

    container = document.createElement('div')
    document.body.appendChild(container)
    root = createRoot(container)
    queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    })
    await act(async () => {
      root!.render(
        <QueryClientProvider client={queryClient!}>
          <AntdApp>
            <MemoryRouter initialEntries={['/settings/secrets']}>
              <div className="soha-split-page-grid">
                <SplitCardDrawerHost />
                <SecretsPage />
              </div>
            </MemoryRouter>
          </AntdApp>
        </QueryClientProvider>,
      )
    })
    await flush()

    const moreBtn = document.querySelector(
      'button[aria-label="更多操作：Registry token"]',
    ) as HTMLButtonElement | null
    expect(moreBtn).not.toBeNull()
    await act(async () => {
      moreBtn!.click()
    })
    await flush()

    const versionsItem = Array.from(
      document.body.querySelectorAll<HTMLElement>(
        '.ant-dropdown:not(.ant-dropdown-hidden) [role="menuitem"]',
      ),
    ).find((el) => el.textContent?.trim() === '版本')
    expect(versionsItem).toBeDefined()
    await act(async () => {
      versionsItem!.click()
    })
    await flush()

    const inspector = document.querySelector(
      '[data-testid="secrets-versions-inspector"]',
    ) as HTMLElement | null
    expect(inspector).not.toBeNull()
    expect(inspector!.classList.contains('is-wide')).toBe(true)
    expect(inspector!.textContent).toContain('Registry token · Versions')
    expect(document.body.textContent).not.toContain('SHOULD_NEVER_RENDER_SECRET')

    const closeBtn = inspector!.querySelector(
      '.soha-split-card-drawer__close-btn',
    ) as HTMLButtonElement | null
    expect(closeBtn).not.toBeNull()
    await act(async () => {
      closeBtn!.click()
    })
    await flush()

    expect(document.querySelector('[data-testid="secrets-versions-inspector"]')).toBeNull()
  })
})
