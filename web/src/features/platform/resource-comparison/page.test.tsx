// @vitest-environment jsdom

import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { ResourceComparisonPage } from './page'

let mockPermissionKeys: string[] = []
let capturedInitialKind: string | undefined

vi.mock('@/features/auth', () => ({
  usePermissionSnapshot: () => ({
    data: { data: { permissionKeys: mockPermissionKeys } },
    isPending: false,
    isSuccess: true,
    error: null,
  }),
  hasPermission: (snapshot: { permissionKeys?: string[] } | undefined, key: string) =>
    Boolean(snapshot?.permissionKeys?.includes(key)),
}))

vi.mock('@/i18n', () => ({
  useI18n: () => ({ localeCode: 'zh_CN' }),
}))

vi.mock('./panel', () => ({
  default: ({ initialKind }: { initialKind: string }) => {
    capturedInitialKind = initialKind
    return <div data-testid="comparison-panel">{initialKind}</div>
  },
}))

const roots: Root[] = []

beforeAll(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
})

afterEach(() => {
  mockPermissionKeys = []
  capturedInitialKind = undefined
  while (roots.length > 0) {
    const root = roots.pop()!
    act(() => root.unmount())
  }
  document.body.innerHTML = ''
})

function renderPage(initialEntry: string) {
  const host = document.createElement('div')
  document.body.appendChild(host)
  const root = createRoot(host)
  roots.push(root)
  act(() => {
    root.render(
      <MemoryRouter initialEntries={[initialEntry]}>
        <ResourceComparisonPage />
      </MemoryRouter>,
    )
  })
  return host
}

describe('ResourceComparisonPage default kind selection', () => {
  it('defaults to the first permitted kind when the user lacks deployments access', () => {
    mockPermissionKeys = ['platform.configuration.config-maps.view']
    const host = renderPage('/resource-comparison')
    expect(capturedInitialKind).toBe('configmaps')
    expect(host.textContent).not.toContain('无可对比的资源读取权限')
  })

  it('shows warning feedback when the user has no permitted comparison kinds', () => {
    mockPermissionKeys = []
    const host = renderPage('/resource-comparison')
    expect(capturedInitialKind).toBe('deployments')
    expect(host.textContent).toContain('无可对比的资源读取权限')
  })
})
