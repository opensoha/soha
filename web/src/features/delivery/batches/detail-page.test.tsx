/** @vitest-environment jsdom */
import { act, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { App, ConfigProvider } from 'antd'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { ApiError } from '@/services/api-error'
import { api } from '@/services/api-client'
import { SplitCardDrawerHost, useSplitCardDrawerStore } from '@/components/split-card-drawer'
import { deliveryApi } from '../api'
import { deliveryKeys } from '../keys'
import type { DeliveryBatch, DeliveryPlan } from '../types'
import { DeliveryBatchDetailPage } from './detail-page'
import { DeliveryBatchPlanDrawer } from './plan-drawer'
import { templateUpdateKeys } from '../template-updates/queries'
import type {
  DeliveryPlanServiceReferenceImpact,
  TemplateUpdatePreview,
  TemplateUpdateCandidate,
} from '@opensoha/contracts/gen/ts/sohaapi'

vi.mock('@/features/auth', () => ({
  hasPermission: () => true,
  usePermissionSnapshot: () => ({ data: { data: {} } }),
}))

let root: ReturnType<typeof createRoot>, container: HTMLDivElement, client: QueryClient
const batch: DeliveryBatch = {
  id: 'batch',
  rootRunId: 'run',
  status: 'running',
  definition: { name: '应用交付', targets: [] },
  targets: [],
  nodes: [],
  serviceCount: 0,
  targetCount: 0,
  buildCount: 0,
  createdBy: 'tester',
  createdAt: '',
  updatedAt: '',
}

const referencePlan: DeliveryPlan = {
  id: 'reference-plan',
  source: 'delivery_batch',
  status: 'waiting_approval',
  applicationId: 'app',
  applicationEnvironmentId: 'source-env',
  action: 'deploy',
  riskLevel: 'high',
  requiresApproval: true,
  createdAt: '',
  updatedAt: '',
  impact: { hasServiceReferenceConsumers: false },
}

const referenceImpact: DeliveryPlanServiceReferenceImpact = {
  planId: referencePlan.id,
  sourceApplicationEnvironmentId: referencePlan.applicationEnvironmentId,
  revision: 'a'.repeat(64),
  currentRevision: 'a'.repeat(64),
  isCurrent: true,
  items: [],
  hasRestrictedConsumers: false,
}

const visibleConsumer = {
  referenceId: 'visible-reference',
  referenceRevision: 1,
  applicationEnvironmentId: 'consumer-binding',
  environmentId: 'consumer-environment',
  environmentKey: 'test-a',
  serviceId: 'service-a',
  sourceApplicationEnvironmentId: 'source-env',
  sourceTargetIds: ['target-a'],
}

it('uses authorized impact pages and keeps a stale plan blocked when returning to the preceding page', async () => {
  vi.mocked(deliveryApi.plans.referenceImpact).mockRestore()
  const fetcher = vi.fn(async (input: string) => {
    const url = new URL(input, 'http://localhost')
    expect(url.pathname).toBe('/api/v1/delivery/plans/reference-plan/service-reference-impact')
    return Response.json(
      url.searchParams.get('cursor') === 'visible-reference'
        ? {
            ...referenceImpact,
            isCurrent: false,
            currentRevision: 'b'.repeat(64),
            items: [{ ...visibleConsumer, referenceId: 'reference-b', environmentKey: 'test-b' }],
          }
        : {
            ...referenceImpact,
            items: [visibleConsumer],
            nextCursor: 'visible-reference',
            hasRestrictedConsumers: true,
          },
    )
  })
  vi.stubGlobal('fetch', fetcher)
  client.setQueryData(deliveryKeys.plans.detail(referencePlan.id), referencePlan)
  await render(<DeliveryBatchPlanDrawer id={referencePlan.id} onClose={() => undefined} />)
  const button = (name: string) =>
    [...document.querySelectorAll('button')].find(
      (item) => item.textContent?.replace(/\s/g, '') === name,
    )!

  await vi.waitFor(
    async () => {
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 0))
      })
      expect(document.body.textContent).toContain('test-a')
    },
    { timeout: 3000 },
  )
  expect(document.body.textContent).toContain('部分引用环境受权限保护')
  expect(button('批准此计划').disabled).toBe(false)
  await act(async () => button('下一页').click())
  await vi.waitFor(() => expect(document.body.textContent).toContain('test-b'))
  expect(document.body.textContent).not.toContain('test-a')
  expect(document.body.textContent).toContain('请重新预检并生成新的交付计划')
  expect(button('批准此计划').disabled).toBe(true)
  expect(button('拒绝').disabled).toBe(false)
  expect(fetcher.mock.calls.some(([input]) => input.includes('cursor=visible-reference'))).toBe(
    true,
  )
  await act(async () => button('上一页').click())
  await vi.waitFor(() => expect(document.body.textContent).toContain('test-a'))
  expect(button('批准此计划').disabled).toBe(true)
})

it('removes previously readable consumers on denial without treating the result as empty', async () => {
  vi.mocked(deliveryApi.plans.referenceImpact)
    .mockResolvedValueOnce({ ...referenceImpact, items: [visibleConsumer] })
    .mockRejectedValueOnce(new ApiError(403, 'reference source access denied'))
  client.setQueryData(deliveryKeys.plans.detail(referencePlan.id), referencePlan)
  await render(<DeliveryBatchPlanDrawer id={referencePlan.id} onClose={() => undefined} />)
  await vi.waitFor(
    async () => {
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 0))
      })
      expect(document.body.textContent).toContain('test-a')
    },
    { timeout: 3000 },
  )
  const refresh = [...document.querySelectorAll('button')].find((item) =>
    item.textContent?.includes('刷新引用影响'),
  )!
  await act(async () => refresh.click())
  await vi.waitFor(() => expect(document.body.textContent).not.toContain('test-a'))
  expect(document.body.textContent).not.toContain('当前没有下游引用')
})

it('blocks a migration Plan even with a comment, then requires that comment for the fresh legal Plan', async () => {
  const migration = {
    fromVersion: 1,
    toVersion: 2,
    blocked: true,
    requiresApproval: true,
    steps: [],
    reason: '先完成前置版本',
  }
  const plan: DeliveryPlan = {
    id: 'migration',
    source: 'delivery_batch',
    status: 'waiting_approval',
    applicationId: 'app',
    applicationEnvironmentId: 'test',
    action: 'deploy',
    riskLevel: 'high',
    requiresApproval: true,
    createdAt: '',
    updatedAt: '',
    impact: { templateMigration: migration },
  }
  client.setQueryData(deliveryKeys.plans.detail(plan.id), plan)
  const approval = vi
    .spyOn(deliveryApi.plans, 'approval')
    .mockResolvedValue({ ...plan, status: 'draft' })
  await render(<DeliveryBatchPlanDrawer id={plan.id} onClose={() => undefined} />)
  const button = [...document.querySelectorAll('button')].find((item) =>
    item.textContent?.includes('批准此计划'),
  )!
  const area = document.querySelector<HTMLTextAreaElement>('textarea[aria-label="迁移审批意见"]')!
  expect(button.disabled).toBe(true)
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')!.set!.call(
      area,
      '已核实备份与恢复方案',
    )
    area.dispatchEvent(new Event('input', { bubbles: true }))
  })
  expect(button.disabled).toBe(true)
  await act(async () => {
    client.setQueryData(deliveryKeys.plans.detail(plan.id), {
      ...plan,
      impact: { templateMigration: { ...migration, blocked: false } },
    })
    await new Promise((resolve) => setTimeout(resolve, 20))
  })
  expect(button.disabled).toBe(false)
  await act(async () => {
    button.click()
    await new Promise((resolve) => setTimeout(resolve, 20))
  })
  expect(approval).toHaveBeenCalledWith(plan.id, {
    action: 'approve',
    comment: '已核实备份与恢复方案',
  })
})

it('requires the exact frozen template comparison before allowing configuration approval', async () => {
  const plan: DeliveryPlan = {
    id: 'template-plan',
    source: 'delivery_batch',
    status: 'waiting_approval',
    applicationId: 'app',
    applicationEnvironmentId: 'prod',
    action: 'deploy',
    templateCandidateId: 'candidate',
    riskLevel: 'high',
    requiresApproval: true,
    createdAt: '',
    updatedAt: '',
    impact: { templatePreviewId: 'preview', configurationOnly: true },
  }
  const preview: TemplateUpdatePreview = {
    id: 'preview',
    kind: 'deployment',
    templateId: 'template',
    toVersion: 4,
    digest: 'frozen',
    configurationOnly: true,
    createdAt: '',
    expiresAt: '',
    candidates: [],
  }
  client.setQueryData(deliveryKeys.plans.detail(plan.id), plan)
  client.setQueryData(templateUpdateKeys.preview(preview.id), preview)
  await render(<DeliveryBatchPlanDrawer id={plan.id} onClose={() => undefined} />)
  const approve = [...document.querySelectorAll('button')].find(
    (button) => button.textContent?.replace(/\s/g, '') === '批准此计划',
  )!
  expect(approve.disabled).toBe(true)
  expect(document.body.textContent).toContain('模板配置采用计划')
  const candidate: TemplateUpdateCandidate = {
    id: 'candidate',
    target: {
      id: 'target',
      kind: 'deployment',
      templateId: 'template',
      applicationId: 'app',
      applicationName: 'App',
      serviceId: 'svc',
      serviceName: 'API',
      applicationEnvironmentId: 'prod',
      environmentName: 'Production',
      releaseTargetId: 'release',
      fromVersion: 1,
      mode: 'approval',
      requiresApproval: true,
      eligible: true,
      reason: '',
      independentOverrides: [],
      bindingRevision: 'binding',
      scope: 'environment',
    },
    toVersion: 4,
    digest: 'candidate-digest',
    parameters: {},
    cumulative: {
      fromVersion: 1,
      toVersion: 4,
      changes: [],
      renderStatus: 'available',
      diagnostics: [],
      historyGap: false,
    },
    versions: [],
    eligible: true,
    reason: '',
    requiresApproval: true,
    wave: 0,
  }
  await act(async () => {
    client.setQueryData(templateUpdateKeys.preview(preview.id), {
      ...preview,
      candidates: [candidate],
    })
    await new Promise((resolve) => setTimeout(resolve, 20))
  })
  expect(approve.disabled).toBe(false)
  expect(document.body.textContent).toContain('累计差异 v1 → v4')
  await act(async () => {
    client.setQueryData(templateUpdateKeys.preview(preview.id), {
      ...preview,
      candidates: [{ ...candidate, id: 'other-candidate' }],
    })
    await new Promise((resolve) => setTimeout(resolve, 20))
  })
  expect(approve.disabled).toBe(true)
})

beforeEach(() => {
  Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true })
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
  const getComputedStyle = window.getComputedStyle.bind(window)
  vi.spyOn(window, 'getComputedStyle').mockImplementation((element) => getComputedStyle(element))
  window.matchMedia = vi.fn().mockReturnValue({
    matches: false,
    addListener() {},
    removeListener() {},
    addEventListener() {},
    removeEventListener() {},
  })
  client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity }, mutations: { retry: false } },
  })
  vi.spyOn(deliveryApi.plans, 'referenceImpact').mockResolvedValue(referenceImpact)
  container = document.createElement('div')
  document.body.append(container)
  root = createRoot(container)
})
afterEach(async () => {
  await act(async () => root.unmount())
  useSplitCardDrawerStore.getState().resetSplitCard()
  client.clear()
  container.remove()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})
async function render(content: ReactNode, path = '/delivery/batches/batch') {
  useSplitCardDrawerStore.getState().resetSplitCard()
  await act(async () => {
    root.render(
      <ConfigProvider theme={{ token: { motion: false } }}>
        <QueryClientProvider client={client}>
          <MemoryRouter initialEntries={[path]}>
            <App>
              <div className="soha-workspace-body">
                <div className="soha-content">
                  <Routes>
                    <Route path="/delivery/batches/:batchId" element={content} />
                  </Routes>
                </div>
                <SplitCardDrawerHost />
              </div>
            </App>
          </MemoryRouter>
        </QueryClientProvider>
      </ConfigProvider>,
    )
    await new Promise((resolve) => setTimeout(resolve, 20))
  })
}

it('hides whole-batch cancel and retry actions for a filtered history view', async () => {
  client.setQueryData(deliveryKeys.batches.detail('batch'), { ...batch, partialView: true })
  await render(<DeliveryBatchDetailPage />)
  expect(document.body.textContent).toContain('当前仅显示可查看的目标')
  expect(document.body.textContent).not.toContain('停止交付')
  await act(async () => {
    client.setQueryData(deliveryKeys.batches.detail('batch'), {
      ...batch,
      status: 'completed',
      partialView: true,
    })
    await new Promise((resolve) => setTimeout(resolve, 20))
  })
  expect(document.body.textContent).not.toContain('按参数重跑整个流程')
  await act(async () => {
    client.setQueryData(deliveryKeys.batches.detail('batch'), { ...batch, status: 'completed' })
    await new Promise((resolve) => setTimeout(resolve, 20))
  })
  expect(document.body.textContent).toContain('按参数重跑整个流程')
})

it('restores an execution task evidence drawer from a batch deep link', async () => {
  client.setQueryData(deliveryKeys.batches.detail('batch'), batch)
  const detail = vi.spyOn(deliveryApi.runtime, 'detail').mockResolvedValue({
    object: {
      id: 'task-deep',
      applicationId: 'app',
      taskKind: 'build',
      status: 'failed',
      createdAt: '2026-09-12T00:00:00Z',
      updatedAt: '2026-09-12T00:00:00Z',
    },
    kind: 'execution_task',
    permissions: { canView: true },
  } as never)
  await render(
    <DeliveryBatchDetailPage />,
    '/delivery/batches/batch?evidenceKind=execution_task&evidenceId=task-deep',
  )
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 50))
  })
  await vi.waitFor(
    async () => {
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 0))
      })
      expect(detail).toHaveBeenCalledWith('execution_task', 'task-deep')
      expect(
        document.querySelector('[data-testid="delivery-batch-evidence-inspector"]')?.textContent,
      ).toContain('task-deep')
    },
    { timeout: 3000 },
  )
  expect(
    document.querySelector('[data-testid="delivery-batch-evidence-inspector"]')?.textContent,
  ).not.toContain('返回列表')
})

it('shows the frozen Helm rollback revision in batch history', async () => {
  client.setQueryData(deliveryKeys.batches.detail('batch'), {
    ...batch,
    targets: [
      {
        target: {
          id: 'helm',
          applicationId: 'app',
          serviceId: 'api',
          action: 'config_update',
          helmRevision: 7,
        },
        applicationName: '商城',
        serviceName: 'API',
        environmentName: '生产',
      },
    ],
  })
  await render(<DeliveryBatchDetailPage />)
  expect(document.body.textContent).toContain('恢复 Helm 版本 7')
  expect(document.body.textContent).not.toContain('仅更新配置')
})

it('shows frozen plan evidence and submits approval for that plan without confirming a deployment', async () => {
  const plan: DeliveryPlan = {
    id: 'plan',
    source: 'delivery_batch',
    status: 'waiting_approval',
    applicationId: 'app',
    applicationEnvironmentId: 'prod',
    action: 'deploy',
    riskLevel: 'high',
    requiresApproval: true,
    createdAt: '2026-09-12T00:00:00Z',
    updatedAt: '2026-09-12T00:00:00Z',
    releaseBundleId: 'verified-bundle',
    targetSummary: 'cluster / prod / web',
    dockerSnapshots: [
      {
        deliveryPlanId: 'plan',
        applicationId: 'app',
        applicationEnvironmentId: 'prod',
        serviceId: 'api',
        targetId: 'docker',
        hostId: 'approved-host',
        projectId: 'project',
        projectDigest: 'sha256:project-config',
        renderedDigest: 'sha256:docker-render',
        releaseBundleId: 'verified-bundle',
        preflightOperationId: 'docker-preflight',
        deployOperationId: 'docker-deploy',
        expectedServices: ['api'],
        images: { api: 'app@sha256:docker-image' },
      },
    ],
    impact: { approval: [{ actorName: 'Requester', status: 'requested' }] },
    manifestSnapshots: [
      {
        deliveryPlanId: 'plan',
        targetId: 'target',
        bindingId: 'binding',
        bindingVersion: 1,
        applicationEnvironmentId: 'prod',
        packageId: 'package',
        revision: 4,
        revisionDigest: 'sha256:revision',
        packageUpdatedAt: '2026-09-12T00:00:00Z',
        rendererVersion: 'raw-yaml-v1',
        inputDigest: 'sha256:input',
        expectedGeneration: 0,
        clusterId: 'cluster',
        namespace: 'prod',
        sourceCommit: 'frozen-commit',
        renderedDigest: 'sha256:frozen',
        preflightTaskId: 'preflight-task',
        documents: [
          {
            index: 0,
            path: 'deployment.yaml',
            contentDigest: 'sha256:document',
            apiVersion: 'apps/v1',
            kind: 'Deployment',
            namespace: 'prod',
            name: 'web',
            content: 'image: app@sha256:frozen',
          },
        ],
        gitOpsDocuments: [
          {
            index: 0,
            path: 'git/service.yaml',
            contentDigest: 'sha256:git-child',
            apiVersion: 'v1',
            kind: 'Service',
            namespace: 'prod',
            name: 'web',
            content: 'kind: Service # frozen GitOps child',
          },
        ],
      },
    ],
  }
  const approved: DeliveryPlan = { ...plan, status: 'draft' }
  client.setQueryData(deliveryKeys.plans.detail('plan'), plan)
  vi.spyOn(deliveryApi.plans, 'detail').mockResolvedValue(approved)
  const approval = vi.spyOn(deliveryApi.plans, 'approval').mockResolvedValue(approved)
  const confirm = vi.spyOn(deliveryApi.plans, 'confirm')
  await render(<DeliveryBatchPlanDrawer id="plan" onClose={() => {}} />)
  expect(document.body.textContent).toContain('frozen-commit')
  expect(document.body.textContent).toContain('approved-host')
  expect(document.body.textContent).toContain('app@sha256:docker-image')
  expect(document.body.textContent).toContain('docker-preflight')
  expect(document.querySelector('a[href^="/compute/tasks/"]')).toBeNull()
  expect(document.body.textContent).toContain('image: app@sha256:frozen')
  expect(document.body.textContent).toContain('frozen GitOps child')
  expect(document.body.textContent).toContain('查看待应用资源（2）')
  expect(document.body.textContent).toContain('已申请审批')
  expect(document.body.textContent).not.toContain('已拒绝')
  expect(
    document.querySelector('a[href="/delivery/execution-tasks/preflight-task"]'),
  ).not.toBeNull()
  const button = Array.from(document.querySelectorAll('button')).find((item) =>
    item.textContent?.includes('批准此计划'),
  )
  expect(button).toBeDefined()
  await act(async () => {
    button!.click()
    await new Promise((resolve) => setTimeout(resolve, 20))
  })
  expect(approval).toHaveBeenCalledWith('plan', { action: 'approve', comment: undefined })
  expect(confirm).not.toHaveBeenCalled()
})

it('opens Docker execution logs inline in delivery-batch-evidence-inspector and plan drawer', async () => {
  vi.spyOn(deliveryApi.batches, 'detail').mockResolvedValue(batch)
  vi.spyOn(api, 'get').mockImplementation(async (path: string) => {
    if (path === '/modules') {
      return {
        data: [{ descriptor: { id: 'docker', name: 'Docker', defaultPath: '/docker' }, enabled: true }],
      } as never
    }
    if (path === '/docker/operations/docker-op-1') {
      return {
        data: {
          id: 'docker-op-1',
          operationKind: 'project_deploy',
          status: 'succeeded',
          requestedBy: 'deployer',
          operationState: { cancelable: false, retryable: false },
        },
      } as never
    }
    if (path === '/docker/operations/docker-op-1/logs') {
      return {
        data: [
          {
            id: 'log-1',
            createdAt: '2026-09-12T00:00:00Z',
            logLevel: 'info',
            message: 'compose up finished cleanly',
          },
        ],
      } as never
    }
    return { data: {} } as never
  })

  client.setQueryData(deliveryKeys.batches.detail('batch'), batch)
  await render(
    <DeliveryBatchDetailPage />,
    '/delivery/batches/batch?evidenceKind=docker_operation&evidenceId=docker-op-1',
  )
  await vi.waitFor(
    async () => {
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 10))
      })
      const inspector = document.querySelector('[data-testid="delivery-batch-evidence-inspector"]')
      expect(inspector).not.toBeNull()
      expect(inspector?.textContent).toContain('Docker 执行日志')
      expect(inspector?.textContent).toContain('compose up finished cleanly')
    },
    { timeout: 3000 },
  )
  expect(document.querySelector('a[href^="/compute/tasks/"]')).toBeNull()

  const plan: DeliveryPlan = {
    id: 'plan-docker-logs',
    source: 'delivery_batch',
    status: 'draft',
    applicationId: 'app',
    applicationEnvironmentId: 'prod',
    action: 'deploy',
    riskLevel: 'medium',
    requiresApproval: false,
    createdAt: '2026-09-12T00:00:00Z',
    updatedAt: '2026-09-12T00:00:00Z',
    dockerSnapshots: [
      {
        deliveryPlanId: 'plan-docker-logs',
        applicationId: 'app',
        applicationEnvironmentId: 'prod',
        serviceId: 'api',
        targetId: 'docker-t1',
        hostId: 'host-1',
        projectId: 'project-1',
        projectDigest: 'sha256:a',
        renderedDigest: 'sha256:b',
        releaseBundleId: 'bundle-1',
        preflightOperationId: 'docker-op-1',
        deployOperationId: 'docker-op-2',
        expectedServices: ['api'],
        images: { api: 'app@sha256:c' },
      },
    ],
  }
  client.setQueryData(deliveryKeys.plans.detail(plan.id), plan)
  await render(<DeliveryBatchPlanDrawer id={plan.id} onClose={() => undefined} />)
  const viewBtn = Array.from(document.querySelectorAll('button')).find((item) =>
    item.textContent?.replace(/\s/g, '').includes('查看日志'),
  )
  expect(viewBtn).toBeDefined()
  await act(async () => {
    viewBtn!.click()
  })
  await vi.waitFor(
    async () => {
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 10))
      })
      expect(document.body.textContent).toContain('compose up finished cleanly')
    },
    { timeout: 3000 },
  )
  expect(document.querySelector('a[href^="/compute/tasks/"]')).toBeNull()
})
