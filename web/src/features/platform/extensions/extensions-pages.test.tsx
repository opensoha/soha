/** @vitest-environment jsdom */

import { act } from 'react'
import type { ReactNode } from 'react'
import { App as AntdApp } from 'antd'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createRoot } from 'react-dom/client'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { I18nProvider } from '@/i18n'
import { CRDApiGroupDetailPage } from './crds/api-group-detail-page'
import { CRDPage } from './crds/list-page'
import { HelmChartsPage } from './helm/charts/page'
import { HelmReleaseDetailPage } from './helm/releases/detail-page'
import { HelmReleasesPage } from './helm/releases/list-page'
import { helmQueries } from './helm/queries'

const testState = vi.hoisted(() => ({
  editorLoaded: false,
  client: null as QueryClient | null,
  tableProps: null as {
    columns: Array<Record<string, any>>
    dataSource: Array<Record<string, any>>
  } | null,
  permissionKeys: ['platform.helm.view', 'platform.helm.values.view'],
  normalizePath: (path: string) => {
    const [pathname, query] = path.split('?')
    if (!query) return path
    const params = new URLSearchParams(query)
    params.sort()
    const normalized = params.toString()
    return normalized ? `${pathname}?${normalized}` : pathname
  },
  responses: {} as Record<string, unknown>,
  scope: {
    clusterId: 'cluster-a' as string | null,
    namespace: 'team-a' as string | null,
    setClusterId: vi.fn(),
    setNamespace: vi.fn(),
  },
}))

const apiGetMock = vi.hoisted(() =>
  vi.fn((path: string) => {
    const key = path in testState.responses ? path : testState.normalizePath(path)
    const payload = testState.responses[key]
    if (payload instanceof Error) return Promise.reject(payload)
    return Promise.resolve({ data: payload ?? [] })
  }),
)
const apiDeleteMock = vi.hoisted(() => vi.fn(() => Promise.resolve()))
const apiPostMock = vi.hoisted(() => vi.fn())
const apiPutMock = vi.hoisted(() => vi.fn())

vi.mock('@/features/platform/cluster-capabilities', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/features/platform/cluster-capabilities')>()),
  useClusterCapability: () => ({ status: 'available', disabled: false, isLoading: false }),
}))

let cachedScopeKey = ''
let cachedResourceNamespaces: Record<string, string[] | 'all'> = {}
let cachedScopeRef = testState.scope as typeof testState.scope & {
  resourceNamespaces: Record<string, string[] | 'all'>
  setResourceNamespaces: ReturnType<typeof vi.fn>
}
function getTestScope() {
  const { clusterId, namespace } = testState.scope
  const key = `${clusterId ?? ''}::${namespace ?? ''}`
  if (key !== cachedScopeKey || !cachedScopeRef) {
    cachedScopeKey = key
    const val: string[] | 'all' = namespace ? [namespace] : 'all'
    cachedResourceNamespaces = clusterId
      ? {
          [`${clusterId}::helm:releases`]: val,
          [`${clusterId}::crd:widgets.example.io`]: val,
        }
      : {}
    cachedScopeRef = Object.assign(testState.scope, {
      resourceNamespaces: cachedResourceNamespaces,
      setResourceNamespaces: vi.fn(),
    })
  }
  return cachedScopeRef
}

vi.mock('@/stores/platform-scope-store', () => ({
  usePlatformScopeStore: Object.assign(
    (selector?: (state: ReturnType<typeof getTestScope>) => unknown) => {
      const scope = getTestScope()
      return selector ? selector(scope) : scope
    },
    {
      getState: () => getTestScope(),
      subscribe: () => () => {},
    },
  ),
}))

vi.mock('@/features/auth', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/features/auth')>()),
  usePermissionSnapshot: () => ({
    data: { data: { permissionKeys: testState.permissionKeys } },
  }),
}))

vi.mock('@/services/api-client', () => ({
  api: {
    delete: apiDeleteMock,
    get: apiGetMock,
    post: apiPostMock,
    put: apiPutMock,
  },
}))

vi.mock('@/components/k8s-yaml-editor', () => {
  testState.editorLoaded = true
  return { K8sYamlEditor: () => <div data-testid="k8s-editor" /> }
})

vi.mock('@/components/yaml-draft-diff-editor', () => {
  testState.editorLoaded = true
  return {
    YamlDraftDiffEditor: ({
      modified,
      original,
      leftLabel,
      rightLabel,
      onChange,
      onApply,
      applyDisabled,
      baselineOnLeft,
    }: {
      modified: string
      original: string
      leftLabel?: string
      rightLabel?: string
      onChange?: (value: string) => void
      onApply?: () => void
      applyDisabled?: boolean
      baselineOnLeft?: boolean
    }) => (
      <div data-testid="values-editor" data-baseline-on-left={baselineOnLeft}>
        <pre aria-label={leftLabel}>{original}</pre>
        <textarea
          aria-label={rightLabel}
          value={modified}
          onInput={(event) => onChange?.(event.currentTarget.value)}
        />
        {onApply ? (
          <button disabled={applyDisabled} onClick={onApply}>
            Test apply
          </button>
        ) : null}
      </div>
    ),
  }
})

vi.mock('@/components/admin-table', () => ({
  AdminTable: ({
    columns,
    dataSource,
    empty,
    headerExtra,
    onRow,
    paginationSummary,
    toolbar,
    toolbarExtra,
  }: {
    columns: Array<Record<string, any>>
    dataSource: Array<Record<string, any>>
    empty?: ReactNode
    headerExtra?: ReactNode
    onRow?: (record: Record<string, any>, index: number) => Record<string, any>
    paginationSummary?: ReactNode | ((total: number, range: [number, number]) => ReactNode)
    toolbar?: ReactNode
    toolbarExtra?: ReactNode
  }) => {
    testState.tableProps = { columns, dataSource }
    return (
      <div data-testid="admin-table">
        {headerExtra}
        {toolbar}
        {toolbarExtra}
        <div data-testid="pagination-summary">
          {typeof paginationSummary === 'function'
            ? paginationSummary(dataSource.length, [1, dataSource.length])
            : paginationSummary}
        </div>
        <div data-testid="row-count">{dataSource.length}</div>
        {dataSource.length ? null : empty}
        {dataSource.map((record, rowIndex) => (
          <div
            key={`${record.group || record.name}-${rowIndex}`}
            data-testid={`row-${rowIndex}`}
            onClick={onRow?.(record, rowIndex)?.onClick}
          >
            {columns.map((column, columnIndex) => {
              const value =
                typeof column.dataIndex === 'string' ? record[column.dataIndex] : undefined
              return (
                <div key={`${rowIndex}-${columnIndex}`}>
                  {typeof column.render === 'function'
                    ? column.render(value, record, rowIndex)
                    : value}
                </div>
              )
            })}
          </div>
        ))}
      </div>
    )
  },
}))

let containers: HTMLDivElement[] = []
let roots: Array<ReturnType<typeof createRoot>> = []

function setResponses(responses: Record<string, unknown>) {
  testState.responses = {}
  Object.entries(responses).forEach(([path, payload]) => {
    testState.responses[path] = payload
    testState.responses[testState.normalizePath(path)] = payload
  })
}

const helmReleasePath = '/clusters/cluster-a/helm/releases/demo'
const helmValuesPath = `${helmReleasePath}/values?namespace=team-a`
const helmDetail = { name: 'demo', namespace: 'team-a', revision: '3', status: 'deployed' }

function HelmTestRoute() {
  const { search } = useLocation()
  return (
    <>
      <HelmReleaseDetailPage />
      <output data-testid="helm-location">{search}</output>
    </>
  )
}

function renderHelmDetail(search: string) {
  return renderPage(
    <Routes>
      <Route path="/helm/releases/:releaseName" element={<HelmTestRoute />} />
    </Routes>,
    `/helm/releases/demo?namespace=team-a&${search}`,
  )
}

async function click(selector: string, within: ParentNode = document) {
  const node = await vi.waitFor(() => {
    const found = within.querySelector<HTMLElement>(selector)
    expect(found).not.toBeNull()
    return found!
  })
  await act(async () => {
    node.click()
    await flush()
  })
}

async function flush() {
  await Promise.resolve()
  await Promise.resolve()
  await new Promise((resolve) => window.setTimeout(resolve, 0))
  await new Promise((resolve) => window.setTimeout(resolve, 20))
}

async function renderPage(node: ReactNode, route: string) {
  const container = document.createElement('div')
  document.body.appendChild(container)
  containers.push(container)
  const root = createRoot(container)
  roots.push(root)
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  testState.client = queryClient
  await act(async () => {
    root.render(
      <AntdApp>
        <QueryClientProvider client={queryClient}>
          <I18nProvider>
            <MemoryRouter initialEntries={[route]}>{node}</MemoryRouter>
          </I18nProvider>
        </QueryClientProvider>
      </AntdApp>,
    )
  })
  await act(flush)
  return container
}

describe('extensions capability pages', () => {
  beforeAll(() => {
    class ResizeObserverMock {
      observe() {}
      unobserve() {}
      disconnect() {}
    }
    Object.defineProperty(window, 'matchMedia', {
      writable: true,
      value: vi.fn(() => ({
        matches: false,
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
      })),
    })
    Object.defineProperty(window, 'getComputedStyle', {
      writable: true,
      value: vi.fn(() => ({ getPropertyValue: vi.fn(() => '') })),
    })
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
    vi.stubGlobal('ResizeObserver', ResizeObserverMock)
  })

  beforeEach(() => {
    testState.editorLoaded = false
    testState.permissionKeys = ['platform.helm.view', 'platform.helm.values.view']
    setResponses({})
    apiDeleteMock.mockReset().mockResolvedValue(undefined)
    apiPostMock.mockReset()
    apiPutMock.mockReset()
  })

  afterEach(async () => {
    await act(async () => {
      roots.forEach((root) => root.unmount())
    })
    roots = []
    containers.forEach((container) => container.remove())
    containers = []
    document.querySelectorAll('.ant-drawer-root, .ant-modal-root').forEach((node) => node.remove())
    vi.clearAllMocks()
  })

  it('keeps Helm list columns stable on refresh while data, permissions and scoped navigation update', async () => {
    const rows = [
      {
        name: 'demo',
        namespace: 'team-a',
        chart: 'sample',
        revision: '1',
        status: 'deployed',
        ageSeconds: 10,
      },
    ]
    setResponses({ '/clusters/cluster-a/helm/releases?namespaces=team-a': rows })
    function LocationProbe() {
      const location = useLocation()
      return (
        <output data-testid="list-location">
          {location.pathname}
          {location.search}
        </output>
      )
    }
    const container = await renderPage(
      <>
        <HelmReleasesPage />
        <LocationProbe />
      </>,
      '/helm/releases',
    )
    await vi.waitFor(() => expect(testState.tableProps?.dataSource).toHaveLength(1))
    const columns = testState.tableProps!.columns
    await act(async () => {
      testState.client!.setQueryData(helmQueries.releases('cluster-a', 'team-a').queryKey, [
        { ...rows[0], revision: '2', ageSeconds: 25 },
      ])
      await flush()
    })
    await vi.waitFor(() => expect(testState.tableProps?.dataSource[0].revision).toBe('2'))
    expect(testState.tableProps!.columns).toBe(columns)
    expect(container.textContent).toContain('2')
    testState.permissionKeys = ['platform.helm.view']
    await act(async () => {
      testState.client!.setQueryData(helmQueries.releases('cluster-a', 'team-a').queryKey, [
        { ...rows[0], revision: '3', status: 'failed' },
      ])
      await flush()
    })
    await vi.waitFor(() =>
      expect(testState.tableProps!.columns.some((column) => column.key === 'actions')).toBe(false),
    )
    expect(testState.tableProps!.dataSource[0].status).toBe('failed')
    const name = Array.from(container.querySelectorAll('button')).find(
      (button) => button.textContent === 'demo',
    )!
    await act(async () => name.click())
    const target = new URL(
      container.querySelector('[data-testid="list-location"]')!.textContent!,
      'http://test',
    )
    expect(target.pathname).toBe('/helm/releases/demo')
    expect(target.searchParams.get('namespace')).toBe('team-a')
    expect(target.searchParams.get('clusterId')).toBe('cluster-a')
  })

  it('exports five independent route pages and groups the CRD catalog', async () => {
    expect([
      CRDPage,
      CRDApiGroupDetailPage,
      HelmReleasesPage,
      HelmReleaseDetailPage,
      HelmChartsPage,
    ]).toHaveLength(5)
    setResponses({
      '/clusters/cluster-a/extensions/crds': [
        {
          name: 'widgets.example.io',
          group: 'example.io',
          kind: 'Widget',
          plural: 'widgets',
          version: 'v1',
          scope: 'Namespaced',
        },
        {
          name: 'gadgets.example.io',
          group: 'example.io',
          kind: 'Gadget',
          plural: 'gadgets',
          version: 'v1',
          scope: 'Cluster',
        },
      ],
    })
    const container = await renderPage(<CRDPage />, '/extensions')
    expect(container.querySelector('[data-testid="row-count"]')?.textContent).toBe('1')
    expect(container.textContent).toContain('widgets.example.io')
    expect(container.textContent).toContain('gadgets.example.io')
    expect(container.querySelector('button[aria-label="查看详情"]')).toBeNull()
    expect(container.querySelector('button[aria-label="更多操作：example.io"]')).toBeNull()
  })

  it('requires one definition and its full name, preserves deletion errors and observed UID', async () => {
    testState.permissionKeys.push('platform.extensions.crds.delete')
    const definition = {
      name: 'widgets.example.io',
      uid: 'observed-uid',
      group: 'example.io',
      kind: 'Widget',
      plural: 'widgets',
      version: 'v1',
      scope: 'Namespaced',
      allowedActions: ['delete'],
    }
    setResponses({ '/clusters/cluster-a/extensions/crds': [definition] })
    const container = await renderPage(<CRDPage />, '/extensions')
    await act(async () => {
      container
        .querySelector<HTMLButtonElement>('button[aria-label="更多操作：example.io"]')!
        .click()
    })
    await act(async () => {
      ;[...document.querySelectorAll<HTMLElement>('[role="menuitem"]')]
        .find((item) => item.textContent === '删除 CRD 定义')!
        .click()
      await flush()
    })
    expect(document.body.textContent).toContain('所有命名空间')
    const confirmButton = () =>
      Array.from(document.querySelectorAll<HTMLButtonElement>('.ant-modal button')).find(
        (button) => button.textContent === '删除定义及实例',
      )!
    expect(confirmButton().disabled).toBe(true)
    await act(async () => {
      document
        .querySelector('.ant-modal .ant-select')!
        .dispatchEvent(new MouseEvent('mousedown', { bubbles: true }))
      await flush()
    })
    await act(async () => {
      document.querySelector<HTMLElement>('.ant-select-item-option')!.click()
      await flush()
    })
    const input = document.querySelector<HTMLInputElement>('#crd-definition-confirmation')!
    const setValue = async (value: string) =>
      act(async () => {
        Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(
          input,
          value,
        )
        input.dispatchEvent(new Event('input', { bubbles: true }))
      })
    await setValue('widgets')
    expect(confirmButton().disabled).toBe(true)
    await setValue(definition.name)
    expect(confirmButton().disabled).toBe(false)
    apiDeleteMock.mockRejectedValueOnce(new Error('Kubernetes denied deletion'))
    await act(async () => {
      confirmButton().click()
      await flush()
    })
    await vi.waitFor(() =>
      expect(document.body.textContent).toContain('Kubernetes denied deletion'),
    )
    expect(input.value).toBe(definition.name)
    expect(apiDeleteMock).toHaveBeenCalledWith(
      '/clusters/cluster-a/extensions/crds/widgets.example.io?expectedUid=observed-uid',
    )
    setResponses({
      '/clusters/cluster-a/extensions/crds': [{ ...definition, uid: 'replacement-uid' }],
    })
    await act(async () => {
      container.querySelector<HTMLButtonElement>('button[aria-label="刷新"]')!.click()
      await flush()
    })
    expect(confirmButton().disabled).toBe(true)
    expect(document.body.textContent).toContain('定义或权限已变化')
    expect(apiDeleteMock).toHaveBeenCalledTimes(1)
  })

  it('keeps CRD YAML code and requests unloaded before an editor action', async () => {
    setResponses({
      '/clusters/cluster-a/extensions/crds': [
        {
          name: 'widgets.example.io',
          group: 'example.io',
          kind: 'Widget',
          plural: 'widgets',
          version: 'v1',
          scope: 'Namespaced',
        },
      ],
      '/clusters/cluster-a/extensions/crds/widgets.example.io/resources?namespaces=team-a&version=v1':
        [],
    })
    await renderPage(
      <Routes>
        <Route path="/extensions/apis/:groupName" element={<CRDApiGroupDetailPage />} />
      </Routes>,
      '/extensions/apis/example.io',
    )
    expect(testState.editorLoaded).toBe(false)
    expect(apiGetMock.mock.calls.some(([path]) => String(path).includes('/yaml'))).toBe(false)
  })

  it('renders CRD catalog failures as errors instead of empty data', async () => {
    setResponses({
      '/clusters/cluster-a/extensions/crds': new Error('forbidden'),
    })

    const container = await renderPage(<CRDPage />, '/extensions')

    expect(container.querySelector('.soha-management-state.is-error')).not.toBeNull()
    expect(container.textContent).not.toContain('No CRDs in the current cluster.')
  })

  it('renders API group query failures as errors instead of not found', async () => {
    setResponses({
      '/clusters/cluster-a/extensions/crds': new Error('forbidden'),
    })

    const container = await renderPage(
      <Routes>
        <Route path="/extensions/apis/:groupName" element={<CRDApiGroupDetailPage />} />
      </Routes>,
      '/extensions/apis/example.io',
    )

    expect(container.querySelector('.soha-management-state.is-error')).not.toBeNull()
    expect(container.querySelector('.soha-management-state.is-not-found')).toBeNull()
  })

  it('loads Helm history without loading values or the diff editor', async () => {
    setResponses({
      '/clusters/cluster-a/helm/releases/demo/detail?namespace=team-a': {
        name: 'demo',
        namespace: 'team-a',
        status: 'deployed',
        ageSeconds: 1,
        valuesEditable: true,
        valuesDiffEnabled: true,
      },
      '/clusters/cluster-a/helm/releases/demo/history?namespace=team-a': [],
    })
    await renderPage(
      <Routes>
        <Route path="/helm/releases/:releaseName" element={<HelmReleaseDetailPage />} />
      </Routes>,
      '/helm/releases/demo?namespace=team-a&tab=history',
    )
    expect(apiGetMock.mock.calls.some(([path]) => String(path).includes('/history'))).toBe(true)
    expect(apiGetMock.mock.calls.some(([path]) => String(path).includes('/values'))).toBe(false)
    expect(testState.editorLoaded).toBe(false)
  })

  it('checks the frozen Helm values revision even when submitted YAML stays identical', async () => {
    testState.permissionKeys.push('platform.helm.releases.update')
    const submitted = {
      ...helmDetail,
      content: 'replicas: 1',
      editable: true,
      allowedActions: ['update'],
    }
    setResponses({
      [`${helmReleasePath}/detail?namespace=team-a`]: helmDetail,
      [helmValuesPath]: submitted,
    })
    apiPutMock.mockResolvedValue({ data: { ...submitted, revision: '5', content: 'replicas: 2' } })
    const page = await renderHelmDetail('tab=values&mode=edit&preserve=yes')
    expect(page.querySelector('a[aria-label="返回Helm Release列表"]')?.getAttribute('href')).toBe(
      '/helm/releases?clusterId=cluster-a&namespace=team-a',
    )
    const draft = await vi.waitFor(() => {
      const field = document.querySelector<HTMLTextAreaElement>('textarea[aria-label="更新草稿"]')
      expect(field?.value).toBe('replicas: 1')
      return field!
    })
    expect(document.querySelector('pre[aria-label="已提交参数"]')?.textContent).toBe('replicas: 1')
    expect(
      draft.closest('[data-testid="values-editor"]')?.getAttribute('data-baseline-on-left'),
    ).toBe('true')
    await act(async () => {
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')!.set!.call(
        draft,
        'replicas: 2',
      )
      draft.dispatchEvent(new Event('input', { bubbles: true }))
    })
    testState.responses[helmValuesPath] = { ...submitted, revision: '4' }
    const apply = document.querySelector<HTMLButtonElement>('[data-testid="values-editor"] button')!
    expect(apply.disabled).toBe(false)
    await act(async () => {
      apply.click()
      await flush()
    })
    await vi.waitFor(() => expect(apply.disabled).toBe(true))
    expect(apiPutMock).not.toHaveBeenCalled()
    expect(draft.value).toBe('replicas: 2')
    const compare = [...document.querySelectorAll<HTMLButtonElement>('button')].find(
      (button) => button.textContent?.replace(/\s/g, '') === '比对最新值',
    )!
    await act(async () => compare.click())
    expect(apply.disabled).toBe(false)
    await act(async () => {
      apply.click()
      await flush()
    })
    expect(apiPutMock).toHaveBeenCalledExactlyOnceWith(helmValuesPath, {
      content: 'replicas: 2',
      expectedRevision: 4,
    })
    await vi.waitFor(() =>
      expect(page.querySelector('[data-testid="helm-location"]')?.textContent).toBe(
        '?namespace=team-a&tab=values&preserve=yes',
      ),
    )
  })

  it('aligns current and historical Helm manifest content with the two pane labels', async () => {
    setResponses({
      [`${helmReleasePath}/detail?namespace=team-a`]: helmDetail,
      [`${helmReleasePath}/history?namespace=team-a`]: [{ revision: '2', status: 'superseded' }],
      [`${helmReleasePath}/manifest?namespace=team-a&revision=3`]: {
        revision: '3',
        content: 'replicas: 3',
      },
      [`${helmReleasePath}/manifest?namespace=team-a&revision=2`]: {
        revision: '2',
        content: 'replicas: 2',
      },
    })
    await renderHelmDetail('tab=history')
    await click('button[aria-label="更多操作：2"]')
    await click('[role="menuitem"]')
    await vi.waitFor(() => {
      expect(document.querySelector('pre[aria-label="当前 · Revision 3"]')?.textContent).toBe(
        'replicas: 3',
      )
      expect(
        document.querySelector<HTMLTextAreaElement>('textarea[aria-label="Revision 2"]')?.value,
      ).toBe('replicas: 2')
    })
    expect(document.querySelector('[data-baseline-on-left="true"]')).not.toBeNull()
  })

  it('keeps a rollback preflight paired with its requested revision while it is pending', async () => {
    testState.permissionKeys.push('platform.helm.releases.rollback')
    setResponses({
      [`${helmReleasePath}/detail?namespace=team-a`]: helmDetail,
      [`${helmReleasePath}/history?namespace=team-a`]: ['2', '1'].map((revision) => ({
        revision,
        status: 'superseded',
        allowedActions: ['rollback'],
      })),
    })
    let finishPreflight: (data: unknown) => void = () => {}
    apiPostMock.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finishPreflight = resolve
        }),
    )
    apiPostMock.mockResolvedValueOnce({ data: helmDetail })
    await renderHelmDetail('tab=history')
    await click('button[aria-label="更多操作：2"]')
    await click('[role="menuitem"]:last-child')
    await click('button[aria-label="更多操作：1"]')
    const second = [...document.querySelectorAll('[role="menuitem"]')].find(
      (node) => node.textContent?.includes('revision 1') && node.textContent?.includes('回滚'),
    )
    expect(second?.getAttribute('aria-disabled')).toBe('true')
    expect(document.querySelector('button[aria-label="确认回滚"]')).toBeNull()
    await act(async () => {
      finishPreflight({ data: { target: 'demo · 2', ready: true, changes: [] } })
      await flush()
    })
    await click('button[aria-label="确认回滚"]')
    expect(apiPostMock.mock.calls).toEqual([
      [
        `${helmReleasePath}/rollback/plan?namespace=team-a`,
        { revision: 2, wait: true, timeoutSeconds: 300 },
      ],
      [
        `${helmReleasePath}/rollback?namespace=team-a`,
        { revision: 2, wait: true, timeoutSeconds: 300 },
      ],
    ])
  })

  it.each([
    { description: 'revision changed', detail: { ...helmDetail, revision: '4' } },
    {
      description: 'the latest read failed',
      detail: new Error('Helm detail temporarily unavailable'),
    },
  ])('blocks a ready rollback after $description', async ({ detail }) => {
    testState.permissionKeys.push('platform.helm.releases.rollback')
    const detailPath = `${helmReleasePath}/detail?namespace=team-a`
    const historyPath = `${helmReleasePath}/history?namespace=team-a`
    setResponses({
      [detailPath]: helmDetail,
      [historyPath]: [{ revision: '2', status: 'superseded', allowedActions: ['rollback'] }],
    })
    apiPostMock.mockResolvedValueOnce({ data: { target: 'demo · 2', ready: true, changes: [] } })
    await renderHelmDetail('tab=history')
    await click('button[aria-label="更多操作：2"]')
    await click('[role="menuitem"]:last-child')
    const confirm = await vi.waitFor(() => {
      const button = document.querySelector<HTMLButtonElement>('button[aria-label="确认回滚"]')
      expect(button?.disabled).toBe(false)
      return button!
    })
    testState.responses[detailPath] = detail
    apiGetMock.mockClear()
    await act(async () => {
      confirm.click()
      await flush()
    })
    await vi.waitFor(() => expect(confirm.disabled).toBe(true))
    expect(apiGetMock).toHaveBeenCalledWith(detailPath)
    expect(apiGetMock).toHaveBeenCalledWith(historyPath)
    expect(apiPostMock).toHaveBeenCalledExactlyOnceWith(
      `${helmReleasePath}/rollback/plan?namespace=team-a`,
      { revision: 2, wait: true, timeoutSeconds: 300 },
    )
    expect(document.body.textContent).toContain('demo · 2')
  })

  it('falls back to Helm history when values access is not granted', async () => {
    testState.permissionKeys = ['platform.helm.view']
    setResponses({
      '/clusters/cluster-a/helm/releases/demo/detail?namespace=team-a': {
        name: 'demo',
        namespace: 'team-a',
        status: 'deployed',
      },
      '/clusters/cluster-a/helm/releases/demo/history?namespace=team-a': [],
    })

    const container = await renderPage(
      <Routes>
        <Route path="/helm/releases/:releaseName" element={<HelmReleaseDetailPage />} />
      </Routes>,
      '/helm/releases/demo?namespace=team-a&tab=values',
    )

    expect(container.textContent).not.toContain('values.yaml')
    expect(apiGetMock.mock.calls.some(([path]) => String(path).includes('/history'))).toBe(true)
    expect(apiGetMock.mock.calls.some(([path]) => String(path).includes('/values'))).toBe(false)
  })

  it('loads chart detail and default values only after opening the drawer and Values tab', async () => {
    const chart = {
      packageId: 'pkg-nginx',
      name: 'nginx',
      repositoryName: 'bitnami',
      repositoryUrl: 'https://charts.bitnami.com/bitnami',
      latestVersion: '1.2.3',
      versionCount: 1,
      allowedActions: ['create'],
    }
    setResponses({
      '/clusters/cluster-a/helm/charts?limit=15&offset=0': {
        repository: { id: 'artifacthub', name: 'Artifact Hub', url: 'https://artifacthub.io' },
        refreshedAt: '2026-01-01T00:00:00Z',
        totalCount: 1,
        chartCount: 1,
        versionCount: 1,
        charts: [chart],
      },
      '/clusters/cluster-a/helm/charts/bitnami/nginx?version=1.2.3': chart,
      '/clusters/cluster-a/helm/charts/values?name=nginx&packageId=pkg-nginx&version=1.2.3': {
        packageId: 'pkg-nginx',
        name: 'nginx',
        version: '1.2.3',
        content: 'replicaCount: 2\n',
      },
    })
    const container = await renderPage(<HelmChartsPage />, '/helm/charts')
    expect(apiGetMock.mock.calls.some(([path]) => String(path).includes('/bitnami/nginx'))).toBe(
      false,
    )
    await click('button[aria-label="更多操作：nginx"]', container)
    await click('[role="menuitem"]')
    await vi.waitFor(() => expect(document.body.textContent).toContain('Chart: bitnami/nginx'))
    expect(apiGetMock.mock.calls.some(([path]) => String(path).includes('/bitnami/nginx'))).toBe(
      true,
    )
    expect(apiGetMock.mock.calls.some(([path]) => String(path).includes('/charts/values'))).toBe(
      false,
    )
    const valuesTab = Array.from(document.body.querySelectorAll('[role="tab"]')).find((node) =>
      node.textContent?.includes('Values'),
    )
    await act(async () => {
      valuesTab?.dispatchEvent(new MouseEvent('click', { bubbles: true }))
      await flush()
    })
    await act(flush)
    expect(apiGetMock.mock.calls.some(([path]) => String(path).includes('/charts/values'))).toBe(
      true,
    )
    expect(
      (document.body.querySelector('textarea') as HTMLTextAreaElement | null)?.value,
    ).toContain('replicaCount: 2')
  })
})
