/** @vitest-environment jsdom */

import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { ResourcePreflightTable } from './preflight-table'
import { ResourceCreateResultTable } from './result-table'
import type { ResourceCreateResultItem, ResourcePreflightItem } from '../types'

vi.mock('@/i18n', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/i18n')>()),
  useI18n: () => ({ localeCode: 'zh_CN' as const, t: (_key: string, fb?: string) => fb ?? _key }),
}))

const roots: Root[] = []

beforeAll(() => {
  const getComputedStyle = window.getComputedStyle.bind(window)
  Object.defineProperty(window, 'getComputedStyle', {
    configurable: true,
    value: (element: Element) => getComputedStyle(element),
  })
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
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    })),
  })
})

afterEach(async () => {
  await act(async () => {
    for (const root of roots.splice(0)) root.unmount()
  })
  document.body.innerHTML = ''
})

async function renderView(node: React.ReactNode) {
  const container = document.createElement('div')
  document.body.appendChild(container)
  const root = createRoot(container)
  roots.push(root)
  await act(async () => {
    root.render(node)
  })
  return container
}

describe('resource creation AdminTable views', () => {
  it('renders preflight warnings and document rows without column-setting chrome', async () => {
    const items: ResourcePreflightItem[] = [
      {
        document: {
          index: 0,
          apiVersion: 'v1',
          kind: 'ConfigMap',
          name: 'app-config',
          contentHash: 'h1',
        },
        resolvedNamespace: 'team-a',
        warnings: [{ code: 'namespace_required', message: 'Default namespace applied' }],
        authorization: {
          allowed: true,
          allowedActions: ['create'],
          resourceScope: { clusterIds: [], namespaces: [], resourceGroups: [], resourceKinds: [] },
        },
        capability: { key: 'resource.create', status: 'available', mode: 'direct' },
        dryRun: { status: 'passed' },
        errors: [],
      },
    ]

    const container = await renderView(<ResourcePreflightTable items={items} />)
    expect(container.querySelector('.soha-admin-table')).not.toBeNull()
    expect(container.textContent).toContain('ConfigMap / app-config')
    expect(container.textContent).toContain('team-a')
    expect(container.textContent).toContain('1 条规范化提示将在创建时应用')
    expect(container.textContent).not.toContain('列设置')
  })

  it('renders result rows and conditionally shows the View action link', async () => {
    const withRef: ResourceCreateResultItem[] = [
      {
        document: { index: 0, kind: 'Deployment', name: 'web-api', contentHash: 'h2' },
        status: 'succeeded',
        warnings: [],
        resourceRef: {
          clusterId: 'cluster-1',
          apiVersion: 'apps/v1',
          kind: 'Deployment',
          name: 'web-api',
          namespace: 'prod',
          scopeMode: 'namespace',
        },
      },
    ]
    const withAction = await renderView(<ResourceCreateResultTable items={withRef} />)
    expect(withAction.querySelector('.soha-admin-table')).not.toBeNull()
    expect(withAction.textContent).toContain('Deployment / web-api')
    expect(
      withAction.querySelector('a[href="/workloads/deployments/web-api?namespace=prod"]'),
    ).not.toBeNull()
    expect(withAction.textContent).toContain('查看')

    const failedWithoutRef: ResourceCreateResultItem[] = [
      {
        document: { index: 0, kind: 'Secret', name: 'bad-secret', contentHash: 'h3' },
        status: 'failed',
        warnings: [],
        error: { code: 'resource_create_failed', message: 'Invalid secret data' },
      },
    ]
    const withoutAction = await renderView(<ResourceCreateResultTable items={failedWithoutRef} />)
    expect(withoutAction.textContent).toContain('Invalid secret data')
    expect(withoutAction.textContent).not.toContain('查看')
  })
})
