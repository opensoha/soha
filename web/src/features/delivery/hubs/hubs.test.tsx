/** @vitest-environment jsdom */
import { act, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { DeliveryRecordsHub } from './delivery-records-hub'
import { ArtifactCenterHub } from './artifact-center-hub'
import { TemplateCenterHub } from './template-center-hub'
import { InfrastructureHub } from './infrastructure-hub'

const testState = vi.hoisted(() => ({
  permissions: [] as string[],
  bundles: [] as Array<{
    id: string
    version: string
    status: string
    applicationId: string
    applicationEnvironmentId?: string
    artifactRef?: string
    artifactDigest?: string
  }>,
}))

vi.mock('@/i18n', () => ({
  useI18n: () => ({ localeCode: 'zh_CN' }),
}))

vi.mock('@/features/auth', () => ({
  usePermissionSnapshot: () => ({
    data: {
      data: {
        permissionKeys: testState.permissions,
      },
    },
  }),
  hasPermission: (snapshot: { permissionKeys?: string[] } | undefined, key: string) =>
    Boolean(snapshot?.permissionKeys?.includes(key)),
}))

vi.mock('../queries', () => ({
  deliveryQueries: {
    releaseBundles: {
      list: () => ({
        queryKey: ['delivery', 'release-bundles', 'list'],
        queryFn: async () => testState.bundles,
      }),
    },
  },
}))

vi.mock('../release-board/page', () => ({
  ExecutionHistoryPage: () => <div>ExecutionHistoryStub</div>,
}))
vi.mock('../releases/list-page', () => ({
  ReleasesPage: () => <div>ReleasesStub</div>,
}))
vi.mock('../workbench/analysis-page', () => ({
  DeliveryAnalysisPage: () => <div>AnalysisStub</div>,
}))
vi.mock('../release-bundles/list-page', () => ({
  ReleaseBundlesPage: () => <div>ReleaseBundlesStub</div>,
}))
vi.mock('../build-templates/page', () => ({
  BuildTemplatesPage: () => <div>BuildTemplatesStub</div>,
}))
vi.mock('../deployment-templates/page', () => ({
  DeploymentTemplatesPage: () => <div>DeploymentTemplatesStub</div>,
}))
vi.mock('../workflow-templates/page', () => ({
  WorkflowTemplatesPage: () => <div>WorkflowTemplatesStub</div>,
}))
vi.mock('../blueprints/page', () => ({
  DeliveryBlueprintsPage: () => <div>BlueprintsStub</div>,
}))
vi.mock('../environments/catalog-page', () => ({
  EnvironmentCatalogPage: () => <div>EnvironmentCatalogStub</div>,
}))
vi.mock('../registries/page', () => ({
  RegistriesPage: () => <div>RegistriesStub</div>,
}))

const mountedRoots: Array<{ root: ReturnType<typeof createRoot>; container: HTMLDivElement }> = []

async function renderHub(element: ReactNode, initialEntry = '/') {
  ;(globalThis as Record<string, unknown>).IS_REACT_ACT_ENVIRONMENT = true
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
  window.matchMedia = vi.fn().mockReturnValue({
    matches: false,
    media: '',
    onchange: null,
    addListener: vi.fn(),
    removeListener: vi.fn(),
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
    dispatchEvent: vi.fn(),
  })

  const container = document.createElement('div')
  document.body.append(container)
  const root = createRoot(container)
  mountedRoots.push({ root, container })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  await act(async () => {
    root.render(
      <QueryClientProvider client={client}>
        <MemoryRouter initialEntries={[initialEntry]}>{element}</MemoryRouter>
      </QueryClientProvider>,
    )
  })
  await act(async () => {
    await Promise.resolve()
  })
  return container
}

function getTabElements(container: HTMLElement): HTMLElement[] {
  return Array.from(container.querySelectorAll<HTMLElement>('[role="tab"]'))
}

function getTabLabels(container: HTMLElement): string[] {
  return getTabElements(container).map((tab) => (tab.textContent ?? '').trim())
}

async function clickTab(container: HTMLElement, label: string) {
  const target = getTabElements(container).find((tab) => (tab.textContent ?? '').trim() === label)
  if (!target) {
    throw new Error(`tab ${label} not found`)
  }
  await act(async () => {
    target.click()
  })
  await act(async () => {
    await Promise.resolve()
  })
}

describe('delivery navigation hubs', () => {
  beforeEach(() => {
    testState.permissions = [
      'delivery.workflows.view',
      'delivery.releases.view',
      'delivery.execution-tasks.view',
      'delivery.build-templates.view',
      'delivery.deployment-templates.view',
      'delivery.workflow-templates.view',
      'delivery.applications.view',
      'delivery.application-environments.view',
      'delivery.registries.view',
    ]
    testState.bundles = []
  })

  afterEach(async () => {
    for (const mounted of mountedRoots.splice(0)) {
      await act(async () => {
        mounted.root.unmount()
      })
      mounted.container.remove()
    }
  })

  it('switches DeliveryRecordsHub tabs without conjunction labels', async () => {
    const container = await renderHub(<DeliveryRecordsHub />, '/execution-history')
    expect(container.textContent).toContain('ExecutionHistoryStub')
    const tabs = getTabLabels(container)
    expect(tabs).toEqual(['交付批次', '发布记录', '问题分析'])
    expect(tabs.every((label) => !label.includes('与'))).toBe(true)

    await clickTab(container, '发布记录')
    expect(container.textContent).toContain('ReleasesStub')

    await clickTab(container, '问题分析')
    expect(container.textContent).toContain('AnalysisStub')
  })

  it('switches ArtifactCenterHub tabs and shows honest channel guidance', async () => {
    const container = await renderHub(<ArtifactCenterHub />, '/delivery/release-bundles')
    expect(container.textContent).toContain('ReleaseBundlesStub')
    const tabs = getTabLabels(container)
    expect(tabs).toEqual(['版本包', '制品清单', '渠道分发'])
    expect(tabs.every((label) => !label.includes('与'))).toBe(true)

    await clickTab(container, '渠道分发')
    expect(container.textContent).toContain('渠道分发暂未接入。')
  })

  it('filters TemplateCenterHub tabs by permissions', async () => {
    testState.permissions = ['delivery.deployment-templates.view', 'delivery.applications.view']
    const container = await renderHub(<TemplateCenterHub />, '/delivery/templates?view=blueprint')
    expect(container.textContent).toContain('BlueprintsStub')
    const tabs = getTabLabels(container)
    expect(tabs).toEqual(['部署模板', '应用蓝图'])
    expect(tabs.every((label) => !label.includes('与'))).toBe(true)
  })

  it('renders InfrastructureHub tabs and storage/runner guidance', async () => {
    const container = await renderHub(<InfrastructureHub />, '/delivery/infrastructure?view=storage')
    expect(container.textContent).toContain('当前尚未接入制品对象存储。')
    const tabs = getTabLabels(container)
    expect(tabs).toEqual(['环境目录', '镜像仓库', '制品存储', '运行器池'])
    expect(tabs.every((label) => !label.includes('与'))).toBe(true)
  })

  it('lands single-permission users directly on their authorized tab', async () => {
    testState.permissions = ['delivery.releases.view']
    const recordsContainer = await renderHub(<DeliveryRecordsHub />, '/execution-history')
    expect(getTabLabels(recordsContainer)).toEqual(['发布记录'])
    expect(recordsContainer.textContent).toContain('ReleasesStub')

    testState.permissions = ['delivery.registries.view']
    const infraContainer = await renderHub(<InfrastructureHub />, '/delivery/infrastructure')
    expect(getTabLabels(infraContainer)).toEqual(['镜像仓库', '制品存储', '运行器池'])
    expect(infraContainer.textContent).toContain('RegistriesStub')

    await clickTab(infraContainer, '制品存储')
    expect(infraContainer.textContent).not.toContain('前往系统存储设置')

    testState.permissions = ['delivery.registries.view', 'software.package.view']
    const infraWithSoftware = await renderHub(
      <InfrastructureHub />,
      '/delivery/infrastructure?view=storage',
    )
    expect(infraWithSoftware.textContent).toContain('前往系统存储设置')
  })
})
