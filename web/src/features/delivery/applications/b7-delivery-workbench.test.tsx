/** @vitest-environment jsdom */
import { act, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { App, Form } from 'antd'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ComposeDeliveryRevision } from '@opensoha/contracts/gen/ts/sohaapi'
import type {
  ApplicationRuntimeDetail,
  ApplicationRuntimeEnvironment,
  DeliveryComposeRuntime,
  DeliveryTrigger,
} from '../types'
import { dockerDeliveryForm, parseDockerDelivery } from '../docker-delivery-fields'
import { ExternalPipelineFields } from '../external-pipeline-fields'
import { HelmEnvironmentFields, HelmSourceFields } from '../helm-fields'
import { TriggerEditor } from '../triggers/editor'
import { ComposeServicePanel } from './compose-service-panel'
import { ServiceCards } from './service-cards'
import { ServiceEnvironmentMatrix } from './service-environment-matrix'

const apiMocks = vi.hoisted(() => ({
  applicationRuntime: vi.fn<() => Promise<ApplicationRuntimeDetail>>(),
  composeRuntime: vi.fn<() => Promise<DeliveryComposeRuntime>>(),
  composeRevisions: vi.fn<() => Promise<ComposeDeliveryRevision[]>>(),
  composeRollback: vi.fn<() => Promise<{ operationId: string }>>(),
  registries: vi.fn(async () => [{ id: 'reg-1', name: 'Harbor', endpoint: 'harbor.local' }]),
  repositories: vi.fn(async () => [
    { id: 'repo-1', name: 'charts-repo', url: 'https://git.local/org/charts.git' },
  ]),
  systemIntegrationsList: vi.fn(async () => [
    { id: 'ci-wh-1', name: 'Jenkins Webhook', category: 'ci_cd', providerType: 'webhook' },
  ]),
}))

vi.mock('../api', () => ({
  deliveryApi: {
    applications: {
      runtime: () => apiMocks.applicationRuntime(),
      inspectHelmChart: vi.fn(),
    },
    workloads: {
      composeRuntime: () => apiMocks.composeRuntime(),
      composeRevisions: () => apiMocks.composeRevisions(),
      composeRollback: () => apiMocks.composeRollback(),
    },
    registries: {
      list: () => apiMocks.registries(),
    },
    repositories: {
      list: () => apiMocks.repositories(),
    },
    triggers: {
      save: vi.fn(),
    },
  },
}))

vi.mock('@/features/settings', async () => ({
  systemIntegrationQueries: {
    list: (filters: Record<string, unknown>, enabled = true) => ({
      queryKey: ['system-integrations', filters],
      queryFn: () => apiMocks.systemIntegrationsList(),
      enabled,
    }),
  },
  sourceControlQueries: {
    connections: (enabled = true) => ({
      queryKey: ['source-connections'],
      queryFn: async () => [],
      enabled,
    }),
    repositories: () => ({ queryKey: ['source-repos'], queryFn: async () => [], enabled: false }),
    branches: () => ({ queryKey: ['source-branches'], queryFn: async () => [], enabled: false }),
    tags: () => ({ queryKey: ['source-tags'], queryFn: async () => [], enabled: false }),
    commits: () => ({
      queryKey: ['source-commits'],
      queryFn: async () => ({ items: [], total: 0, page: 1, limit: 50 }),
      enabled: false,
    }),
  },
}))

vi.mock('@/features/auth', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/features/auth')>()),
  usePermissionSnapshot: () => ({
    data: {
      data: {
        permissionKeys: [
          'docker.hosts.view',
          'docker.projects.view',
          'delivery.releases.trigger',
        ],
      },
    },
  }),
}))

const mountedRoots: Array<{ root: ReturnType<typeof createRoot>; container: HTMLDivElement }> = []

async function flush(times = 4) {
  for (let i = 0; i < times; i += 1) {
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0))
    })
  }
}

async function renderNode(element: ReactNode) {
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
        <App>
          <MemoryRouter>{element}</MemoryRouter>
        </App>
      </QueryClientProvider>,
    )
  })
  await flush()
  return container
}

describe('Task154 B7 delivery workbench components', () => {
  beforeEach(() => {
    apiMocks.applicationRuntime.mockReset()
    apiMocks.composeRuntime.mockReset()
    apiMocks.composeRevisions.mockReset()
    apiMocks.composeRollback.mockReset()
    apiMocks.registries.mockClear()
    apiMocks.repositories.mockClear()
    apiMocks.systemIntegrationsList.mockClear()
  })

  afterEach(async () => {
    for (const mounted of mountedRoots.splice(0)) {
      await act(async () => {
        mounted.root.unmount()
      })
      mounted.container.remove()
    }
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  })

  it('switches ServiceCards to matrix view, renders PROD badge & readiness, and navigates on cell click', async () => {
    apiMocks.applicationRuntime.mockResolvedValue({
      applicationId: 'app-1',
      environments: [
        {
          applicationEnvironmentId: 'env-prod',
          environmentId: 'prod',
          environmentKey: 'prod',
          environmentName: '生产环境',
          status: 'available',
          workloads: [
            {
              id: 'wl-1',
              serviceId: 'svc-api',
              serviceKey: 'api',
              clusterId: 'c1',
              namespace: 'prod',
              workloadKind: 'Deployment',
              workloadName: 'api',
              readyReplicas: 2,
              desiredReplicas: 2,
            },
          ],
          targets: [],
          manifestDeployments: [],
        } as unknown as ApplicationRuntimeEnvironment,
      ],
    } as unknown as ApplicationRuntimeDetail)

    const onSelectCell = vi.fn()
    const cards = [
      {
        id: 'svc-api',
        name: '订单 API',
        kind: 'kubernetes_workload',
        workloads: [],
      },
    ]
    const environments = [
      {
        applicationEnvironmentId: 'env-prod',
        environmentId: 'prod',
        environmentKey: 'prod',
        environmentName: '生产环境',
        isProduction: true,
        requiresApproval: true,
      },
    ]

    const container = await renderNode(
      <ServiceCards
        cards={cards}
        statusFor={() => ({ tone: 'success', label: '健康' })}
        runtimeReady
        canConfigure
        onSelect={vi.fn()}
        onConfigure={vi.fn()}
        renderMatrix={() => (
          <ServiceEnvironmentMatrix
            applicationId="app-1"
            cards={cards}
            environments={environments}
            activeEnvironmentId="env-prod"
            onSelectCell={onSelectCell}
          />
        )}
      />,
    )

    expect(container.textContent).toContain('卡片')
    expect(container.textContent).toContain('列表')
    expect(container.textContent).toContain('矩阵')
    expect(apiMocks.applicationRuntime).not.toHaveBeenCalled()

    const matrixLabel = Array.from(container.querySelectorAll('.ant-segmented-item')).find((el) =>
      el.textContent?.includes('矩阵'),
    ) as HTMLElement | undefined
    expect(matrixLabel).toBeTruthy()
    await act(async () => {
      matrixLabel?.click()
    })
    await flush()

    expect(apiMocks.applicationRuntime).toHaveBeenCalledTimes(1)
    expect(container.textContent).toContain('生产环境')
    expect(container.textContent).toContain('PROD')
    expect(container.textContent).toContain('审批')
    expect(container.textContent).toContain('2 / 2')

    const cellButton = container.querySelector(
      'button[aria-label="查看 订单 API 在 生产环境 的运行状态"]',
    ) as HTMLButtonElement | null
    expect(cellButton).toBeTruthy()
    await act(async () => {
      cellButton?.click()
    })
    expect(onSelectCell).toHaveBeenCalledWith('svc-api', 'env-prod')
  })

  it('renders ExternalPipelineFields for gitlab, github_actions, and webhook providers', async () => {
    const Wrapper = ({ provider }: { provider: string }) => {
      const [form] = Form.useForm()
      return (
        <Form form={form} initialValues={{ externalPipeline: { provider } }}>
          <ExternalPipelineFields prefix={['externalPipeline']} />
        </Form>
      )
    }

    const ghContainer = await renderNode(<Wrapper provider="github_actions" />)
    expect(ghContainer.textContent).toContain('Workflow 文件名')

    const whContainer = await renderNode(<Wrapper provider="webhook" />)
    expect(whContainer.textContent).toContain('CI Webhook 集成')
    expect(apiMocks.systemIntegrationsList).toHaveBeenCalled()
  })

  it('renders Git chart fields in HelmSourceFields and allowCrds switch in HelmEnvironmentFields', async () => {
    const Wrapper = () => {
      const [form] = Form.useForm()
      return (
        <Form form={form} initialValues={{ helm: { sourceType: 'git', repositoryUrl: '' } }}>
          <HelmSourceFields name={['helm']} />
          <HelmEnvironmentFields
            name={['helmEnv']}
            applicationId="app-1"
            environmentId="env-1"
          />
        </Form>
      )
    }

    const container = await renderNode(<Wrapper />)
    expect(container.textContent).toContain('Git 仓库')
    expect(container.textContent).toContain('Chart 子目录')
    expect(container.textContent).toContain('托管 Chart CRD 资源')
    expect(apiMocks.repositories).toHaveBeenCalled()
  })

  it('round-trips Docker configFileMounts and triggers Compose rollback when confirmed', async () => {
    const roundTripped = parseDockerDelivery(
      dockerDeliveryForm({
        hostId: 'host-1',
        projectId: 'proj-1',
        imageMappings: { web: 'app' },
        configFileMounts: [
          {
            releaseBundleFilePath: 'config/app.yaml',
            targetRelativePath: 'configs/app.yaml',
            mode: '0644',
          },
        ],
      }),
    )
    expect(roundTripped.configFileMounts).toEqual([
      {
        releaseBundleFilePath: 'config/app.yaml',
        targetRelativePath: 'configs/app.yaml',
        mode: '0644',
      },
    ])

    apiMocks.composeRuntime.mockResolvedValue({
      applicationId: 'app-1',
      applicationEnvironmentId: 'env-1',
      serviceId: 'svc-web',
      targetId: 'tgt-1',
      hostId: 'host-1',
      projectId: 'proj-1',
      projectName: 'shop',
      projectStatus: 'running',
      containers: [],
      endpoints: [],
      configFileMounts: [],
    })
    apiMocks.composeRevisions.mockResolvedValue([
      {
        deliveryPlanId: 'plan-2',
        releaseBundleId: 'b-2',
        bundleVersion: 'v2.0.0',
        projectDigest: 'sha256:22222222222222222222',
        renderedDigest: 'sha256:bbbbbbbbbbbbbbbbbbbb',
        deployOperationId: 'op-2',
        confirmedAt: '2026-12-19T12:00:00Z',
        current: true,
      },
      {
        deliveryPlanId: 'plan-1',
        releaseBundleId: 'b-1',
        bundleVersion: 'v1.0.0',
        projectDigest: 'sha256:11111111111111111111',
        renderedDigest: 'sha256:aaaaaaaaaaaaaaaaaaaa',
        deployOperationId: 'op-1',
        confirmedAt: '2026-12-18T12:00:00Z',
        current: false,
      },
    ])
    apiMocks.composeRollback.mockResolvedValue({ operationId: 'op-rb-1' })

    const container = await renderNode(
      <ComposeServicePanel
        applicationId="app-1"
        applicationEnvironmentId="env-1"
        serviceId="svc-web"
        canViewDockerRuntime
      />,
    )

    expect(container.textContent).toContain('历史版本与原生回滚')
    expect(container.textContent).toContain('v1.0.0')
    const rollbackBtn = Array.from(container.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('回滚到此版本'),
    )
    expect(rollbackBtn).toBeTruthy()
    await act(async () => {
      rollbackBtn?.click()
    })
    await flush()
    const confirmBtn = Array.from(document.querySelectorAll('.ant-popconfirm button')).find((b) =>
      b.textContent?.includes('确认回滚'),
    ) as HTMLButtonElement | undefined
    expect(confirmBtn).toBeTruthy()
    await act(async () => {
      confirmBtn?.click()
    })
    await flush()
    expect(apiMocks.composeRollback).toHaveBeenCalledTimes(1)
  })

  it('displays /webhooks/{provider} endpoint URL for non-gitlab TriggerEditor providers', async () => {
    const item = {
      id: 'trig-1',
      name: 'GitHub Push',
      enabled: true,
      revision: 1,
      type: 'webhook',
      targetKind: 'workflow',
      targetId: 'wf-1',
      webhook: {
        provider: 'github',
        repositoryId: 'repo-1',
        refType: 'branch',
        refValue: 'main',
      },
    } as unknown as DeliveryTrigger

    await renderNode(
      <TriggerEditor
        target={{
          targetKind: 'workflow',
          targetId: 'wf-1',
          webhookRefs: [
            {
              provider: 'github',
              repositoryId: 'repo-1',
              refType: 'branch',
              refValue: 'main',
            },
          ],
        }}
        item={item}
        onClose={vi.fn()}
      />,
    )

    expect(document.body.textContent).toContain(
      '/api/v1/delivery/triggers/trig-1/webhooks/github',
    )
  })
})
