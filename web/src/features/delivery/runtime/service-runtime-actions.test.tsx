/** @vitest-environment jsdom */
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App } from 'antd'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ServiceRuntimeActions } from './service-pod-workspace'
import type { ApplicationRuntimeWorkload } from '../types'

const testState = vi.hoisted(() => ({
  permissions: [
    'delivery.applications.view',
    'delivery.application.update',
    'platform.workloads.stateful-sets.restart',
    'platform.workloads.stateful-sets.scale',
    'platform.workloads.daemon-sets.restart',
    'platform.workloads.cron-jobs.view',
    'platform.workloads.cron-jobs.suspend',
    'platform.workloads.jobs.view',
    'platform.workloads.jobs.create',
  ] as string[],
  allowedActions: [] as string[],
  paused: false,
}))

vi.mock('@/i18n', () => ({
  useI18n: () => ({ localeCode: 'zh_CN' }),
  localeText: (_locale: string, zh: string) => zh,
}))

vi.mock('@/features/auth', () => ({
  usePermissionSnapshot: () => ({
    data: { data: { permissionKeys: testState.permissions } },
  }),
  hasPermission: (snapshot: { permissionKeys?: string[] } | undefined, key: string) =>
    Boolean(snapshot?.permissionKeys?.includes(key)),
}))

vi.mock('@/features/platform', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/features/platform')>()
  return {
    ...actual,
    useClusterCapabilityForCluster: () => ({ disabled: false, reason: '' }),
  }
})

vi.mock('../queries', () => ({
  deliveryQueries: {
    workloads: {
      runtime: (ref: { workloadName: string }) => ({
        queryKey: ['delivery', 'workload-runtime', ref.workloadName],
        queryFn: async () => ({
          environment: { name: 'dev', isProduction: false },
          deployment: {
            desiredReplicas: 2,
            strategy: testState.paused ? 'Suspended' : 'Active',
            allowedActions: testState.allowedActions,
          },
        }),
      }),
    },
  },
}))

let root: Root
let container: HTMLDivElement

function makeWorkload(
  kind: ApplicationRuntimeWorkload['workloadKind'],
  name: string,
): ApplicationRuntimeWorkload {
  return {
    applicationEnvironmentId: 'env-dev',
    clusterId: 'cluster-1',
    namespace: 'team-a',
    workloadKind: kind,
    workloadName: name,
    desiredReplicas: 2,
    readyReplicas: 2,
    updatedReplicas: 2,
    availableReplicas: 2,
    sourceStatus: 'linked',
  }
}

async function renderActions(workload: ApplicationRuntimeWorkload) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  await act(async () => {
    root.render(
      <App>
        <QueryClientProvider client={client}>
          <MemoryRouter>
            <ServiceRuntimeActions applicationId="app-1" workloads={[workload]} />
          </MemoryRouter>
        </QueryClientProvider>
      </App>,
    )
  })
  for (let i = 0; i < 4; i++) {
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0))
    })
  }
}

function buttonLabels(): string[] {
  return Array.from(container.querySelectorAll('button')).map((btn) =>
    (btn.textContent ?? '').replace(/\s+/g, ''),
  )
}

describe('ServiceRuntimeActions for five native workloads', () => {
  beforeEach(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
    vi.stubGlobal(
      'ResizeObserver',
      class {
        observe() {}
        unobserve() {}
        disconnect() {}
      },
    )
    window.matchMedia = vi.fn(() => ({
      matches: false,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    })) as unknown as typeof window.matchMedia
    container = document.createElement('div')
    document.body.appendChild(container)
    root = createRoot(container)
    testState.paused = false
  })

  afterEach(async () => {
    await act(async () => root.unmount())
    container.remove()
  })

  it('renders restart and scale for StatefulSet', async () => {
    testState.allowedActions = ['restart', 'scale']
    await renderActions(makeWorkload('StatefulSet', 'db'))
    expect(buttonLabels()).toEqual(['重启', '扩缩容'])
  })

  it('renders only restart and never scale for DaemonSet', async () => {
    testState.allowedActions = ['restart', 'scale']
    await renderActions(makeWorkload('DaemonSet', 'agent'))
    expect(buttonLabels()).toEqual(['重启'])
  })

  it('renders suspend and trigger once for CronJob', async () => {
    testState.allowedActions = ['suspend', 'trigger']
    await renderActions(makeWorkload('CronJob', 'nightly'))
    expect(buttonLabels()).toEqual(['暂停调度', '立即触发一次'])
  })

  it('renders rerun for Job', async () => {
    testState.allowedActions = ['rerun']
    await renderActions(makeWorkload('Job', 'migrate'))
    expect(buttonLabels()).toEqual(['重新运行'])
  })

  it('renders zero write buttons for observe_only targets with empty allowedActions', async () => {
    testState.allowedActions = []
    await renderActions(makeWorkload('StatefulSet', 'observed-db'))
    expect(buttonLabels()).toEqual([])
  })
})
