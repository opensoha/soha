/** @vitest-environment jsdom */

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App as AntdApp, Form } from 'antd'
import { act, useState } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter, useNavigate } from 'react-router-dom'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { SplitCardDrawerHost, useSplitCardDrawerStore } from '@/components/split-card-drawer'
import { AgentRunsPage } from './agent-runs/page'
import { CapabilityTasksPage } from './capability-tasks/page'
import { capabilityTaskQueries } from './capability-tasks/queries'
import { environmentQueries } from './environments/queries'
import { evaluationLifecycleQueries } from './evaluation-lifecycle/queries'
import { evaluationQueries } from './evaluation/queries'
import { GatewayEditorDrawer } from './gateway/editor-drawer'
import { GatewayCallLogsSection } from './gateway/sections/audit'
import { GatewayTokensSection } from './gateway/sections/tokens'
import { GatewayToolInvokeDrawer } from './gateway/tool-invoke-drawer'
import type { DrawerState, GatewayTool, LLMUpstream, ServiceAccount } from './gateway/types'
import { knowledgeProductionQueries } from './knowledge-production/queries'
import { AIToolsPage } from './observe/tools/page'
import { aiProductionOperationsQueries } from './production-operations/queries'
import { providerFleetQueries } from './provider-fleet/queries'

const testState = vi.hoisted(() => ({
  get: vi.fn(),
  getEnvelope: vi.fn(),
  post: vi.fn(),
}))

vi.mock('@/services/api-client', () => ({
  api: {
    get: (...args: unknown[]) => testState.get(...args),
    getEnvelope: (...args: unknown[]) => testState.getEnvelope(...args),
    post: (...args: unknown[]) => testState.post(...args),
    put: vi.fn(async () => ({ data: {} })),
    delete: vi.fn(async () => ({ data: {} })),
  },
}))

vi.mock('@/features/auth', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/features/auth')>()
  return {
    ...actual,
    hasPermission: () => true,
    usePermissionSnapshot: () => ({
      isLoading: false,
      isSuccess: true,
      data: { data: { permissionKeys: ['ai.gateway.invoke'], visibleMenuIds: [] } },
    }),
  }
})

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

async function renderNode(ui: React.ReactNode, initialEntries = ['/ai-workbench']) {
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
          <MemoryRouter initialEntries={initialEntries}>
            <div className="soha-split-page-grid">
              <SplitCardDrawerHost />
              {ui}
            </div>
          </MemoryRouter>
        </AntdApp>
      </QueryClientProvider>,
    )
  })
  await flush()
}

function findButton(label: string, scope: ParentNode = document.body) {
  return Array.from(scope.querySelectorAll('button')).find(
    (button) => button.textContent?.replace(/\s+/g, '') === label,
  ) as HTMLButtonElement | undefined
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
  testState.get.mockReset()
  testState.getEnvelope.mockReset()
  testState.post.mockReset()
})

describe('B10 AI workbench SplitInspector & polling guard behaviors', () => {
  it('opens 400px read-only SplitInspector for AgentRunsPage without exposing raw input or output', async () => {
    testState.get.mockImplementation(async (url: unknown) => {
      if (url === '/copilot/agent-runs') {
        return {
          data: [
            {
              id: 'run-alpha-1',
              providerId: 'provider-alpha',
              providerKind: 'native',
              capabilityId: 'ops.diagnose',
              status: 'completed',
              skillIds: ['k8s-debug'],
              sessionId: 'sess-alpha-1',
              createdAt: '2026-12-16T08:00:00Z',
              errorMessage: 'minor warning',
              input: { prompt: 'SECRET_INPUT_PROMPT' },
              output: { text: 'SECRET_OUTPUT_PAYLOAD' },
            },
          ],
        }
      }
      return { data: [] }
    })

    await renderNode(<AgentRunsPage />)

    const actionButton = document.querySelector(
      'button[aria-label="更多操作 run-alpha-1"]',
    ) as HTMLButtonElement | null
    expect(actionButton).not.toBeNull()

    await act(async () => {
      actionButton!.click()
    })
    await flush()

    const viewItem = Array.from(document.body.querySelectorAll('.ant-dropdown-menu-item')).find(
      (item) => item.textContent?.includes('查看详情'),
    ) as HTMLElement | undefined
    expect(viewItem).toBeDefined()

    await act(async () => {
      viewItem!.click()
    })
    await flush()

    const inspector = document.querySelector(
      '[data-testid="copilot-agent-run-inspector"]',
    ) as HTMLElement | null
    expect(inspector).not.toBeNull()
    expect(inspector!.classList.contains('is-wide')).toBe(false)
    expect(inspector!.style.flexBasis).toBe('400px')
    expect(inspector!.textContent).toContain('run-alpha-1')
    expect(inspector!.textContent).toContain('provider-alpha')
    expect(inspector!.textContent).toContain('ops.diagnose')
    expect(document.body.textContent).not.toContain('SECRET_INPUT_PROMPT')
    expect(document.body.textContent).not.toContain('SECRET_OUTPUT_PAYLOAD')
  })

  it('keeps CapabilityTasksPage detail and plan editor SplitInspectors mutually exclusive', async () => {
    const task = {
      id: 'goal-1',
      version: 7,
      planVersion: 2,
      status: 'blocked',
      createdBy: 'user',
      createdAt: '2026-12-16T01:00:00Z',
      updatedAt: '2026-12-16T01:00:00Z',
      plan: { goal: '部署并验证服务', steps: [], verificationSteps: [] },
      nodes: [{ id: 'deploy', status: 'blocked' }],
      assessment: { verdict: 'inconclusive', summary: '等待修订', evidence: [] },
    }
    testState.getEnvelope.mockResolvedValue({ items: [task] })
    testState.get.mockImplementation(async (url: unknown) => {
      if (String(url).includes('/ai-gateway/tasks/goal-1')) return { data: task }
      return { data: {} }
    })

    await renderNode(<CapabilityTasksPage />, ['/ai-workbench/tasks?taskId=goal-1'])

    expect(
      document.querySelector('[data-testid="copilot-capability-task-inspector"]'),
    ).not.toBeNull()
    expect(
      document.querySelector('[data-testid="copilot-capability-plan-editor-inspector"]'),
    ).toBeNull()

    const reviseBtn = findButton('修订并续接')
    expect(reviseBtn).toBeDefined()
    await act(async () => {
      reviseBtn!.click()
    })
    await flush()

    expect(
      document.querySelector('[data-testid="copilot-capability-plan-editor-inspector"]'),
    ).not.toBeNull()
    expect(document.querySelector('[data-testid="copilot-capability-task-inspector"]')).toBeNull()
  })

  it('yields GatewayTokensSection SAT inspector to GatewayEditorDrawer and keeps apiKey write-only', async () => {
    const account: ServiceAccount = {
      id: 'sa-1',
      name: 'ci-runner',
      status: 'active',
      roleIds: ['role-dev'],
      teamIds: ['team-core'],
      scopeGrantIds: [],
      createdBy: 'admin',
      createdAt: '2026-12-16T00:00:00Z',
      updatedAt: '2026-12-16T00:00:00Z',
    }
    const existingUpstream: LLMUpstream = {
      id: 'up-1',
      name: 'openai-prod',
      providerKind: 'openai',
      baseUrl: 'https://api.openai.com/v1',
      apiKeyPrefix: 'sk-live...',
      status: 'enabled',
      priority: 1,
      weight: 100,
    }

    function Harness() {
      const [form] = Form.useForm()
      const [managed, setManaged] = useState<ServiceAccount | null>(account)
      const [drawer, setDrawer] = useState<DrawerState | null>(null)
      return (
        <>
          <GatewayTokensSection
            view="service-accounts"
            tokenColumns={[]}
            personalTokens={[]}
            personalTokensLoading={false}
            onRefreshPersonalTokens={() => {}}
            serviceAccountColumns={[]}
            serviceAccounts={[account]}
            serviceAccountsLoading={false}
            onRefreshServiceAccounts={() => {}}
            managedServiceAccount={drawer ? null : managed}
            onCloseManagedServiceAccount={() => setManaged(null)}
            serviceTokenColumns={[]}
            managedServiceTokens={[]}
            serviceTokensLoading={false}
            onRefreshServiceTokens={() => {}}
            canCreate
            tokenFilter=""
            serviceAccountFilter=""
            serviceTokenFilter=""
            onTokenFilterChange={() => {}}
            onServiceAccountFilterChange={() => {}}
            onServiceTokenFilterChange={() => {}}
            onCreateServiceAccount={() => {}}
            onIssueServiceToken={(target) => setDrawer({ kind: 'service-token', record: target })}
          />
          {drawer ? (
            <GatewayEditorDrawer
              drawer={drawer}
              form={form}
              initialValues={{ apiKey: '' }}
              clients={[]}
              upstreams={[existingUpstream]}
              saving={false}
              canTestUpstream={false}
              testingUpstream={false}
              onClose={() => setDrawer(null)}
              onSubmit={() => {}}
              onTestUpstream={() => {}}
            />
          ) : null}
          <button
            type="button"
            onClick={() => setDrawer({ kind: 'relay-upstream', record: existingUpstream })}
          >
            OpenUpstreamEditor
          </button>
        </>
      )
    }

    await renderNode(<Harness />)

    expect(
      document.querySelector('[data-testid="copilot-gateway-service-tokens-inspector"]'),
    ).not.toBeNull()

    const issueBtn = findButton('签发密钥')
    expect(issueBtn).toBeDefined()
    await act(async () => {
      issueBtn!.click()
    })
    await flush()

    expect(
      document.querySelector('[data-testid="copilot-gateway-editor-inspector"]'),
    ).not.toBeNull()
    expect(
      document.querySelector('[data-testid="copilot-gateway-service-tokens-inspector"]'),
    ).toBeNull()

    const cancelBtn = findButton('取消')
    expect(cancelBtn).toBeDefined()
    await act(async () => {
      cancelBtn!.click()
    })
    await flush()

    expect(document.querySelector('[data-testid="copilot-gateway-editor-inspector"]')).toBeNull()
    expect(
      document.querySelector('[data-testid="copilot-gateway-service-tokens-inspector"]'),
    ).not.toBeNull()

    const upstreamBtn = findButton('OpenUpstreamEditor')
    await act(async () => {
      upstreamBtn!.click()
    })
    await flush()

    const passwordInput = document.querySelector(
      '[data-testid="copilot-gateway-editor-inspector"] input[type="password"][autocomplete="new-password"]',
    ) as HTMLInputElement | null
    expect(passwordInput).not.toBeNull()
    expect(passwordInput!.value).toBe('')
  })

  it('mounts and destroys GatewayToolInvokeDrawer inside SplitInspector', async () => {
    const sampleTool: GatewayTool = {
      name: 'k8s.pods.list',
      title: '列出 Pod',
      domain: 'platform',
      action: 'list',
      riskLevel: 'read',
      permissionKeys: ['cluster.read'],
      requiresApproval: false,
      requiredScopes: ['cluster.read'],
    }

    function ToolHarness() {
      const [tool, setTool] = useState<GatewayTool | undefined>(sampleTool)
      return <GatewayToolInvokeDrawer tool={tool} onClose={() => setTool(undefined)} />
    }

    await renderNode(<ToolHarness />)

    const inspector = document.querySelector(
      '[data-testid="copilot-gateway-tool-invoke-inspector"]',
    )
    expect(inspector).not.toBeNull()
    expect(inspector!.textContent).toContain('k8s.pods.list')
    expect(inspector!.textContent).toContain('Input JSON')

    const cancelBtn = findButton('取消', inspector!)
    expect(cancelBtn).toBeDefined()
    await act(async () => {
      cancelBtn!.click()
    })
    await flush()

    expect(
      document.querySelector('[data-testid="copilot-gateway-tool-invoke-inspector"]'),
    ).toBeNull()
  })

  it('closes GatewayCallLogsSection operations SplitInspector back to the last log tab', async () => {
    const onTabChange = vi.fn()
    await renderNode(
      <GatewayCallLogsSection
        showLogTabs
        activeTab="operations"
        onTabChange={onTabChange}
        operationsCapacityTab={<div data-testid="ops-capacity-body">Capacity</div>}
        columns={[]}
        logs={[]}
        loading={false}
        filters={{
          actor: '',
          aiClientId: '',
          toolName: '',
          action: '',
          riskLevel: '',
          result: '',
          from: '',
          to: '',
        }}
        clients={[]}
        upstreams={[]}
        expandedRowRender={() => null}
        modelCallColumns={[]}
        modelCalls={[]}
        modelCallsLoading={false}
        modelCallsFetching={false}
        modelCallFilters={{
          actor: '',
          tokenId: '',
          publicModel: '',
          upstreamId: '',
          providerKind: '',
          status: '',
          endpoint: '',
          cacheStatus: '',
          from: '',
          to: '',
        }}
        canRelayView
        expandedModelCallRowRender={() => null}
        onModelCallFiltersChange={() => {}}
        onRefreshModelCalls={() => {}}
        onFiltersChange={() => {}}
        onRefresh={() => {}}
      />,
    )

    const opsInspector = document.querySelector(
      '[data-testid="copilot-gateway-operations-inspector"]',
    )
    expect(opsInspector).not.toBeNull()
    expect(opsInspector!.textContent).toContain('Capacity')

    const closeBtn = opsInspector!.querySelector(
      '.soha-split-card-drawer__close-btn',
    ) as HTMLButtonElement | null
    expect(closeBtn).not.toBeNull()
    await act(async () => {
      closeBtn!.click()
    })
    expect(onTabChange).toHaveBeenCalledWith('model-calls')
  })

  it('renders Spin inside AIToolsPage SplitInspector while session detail is loading', async () => {
    testState.get.mockImplementation((url: unknown) => {
      if (url === '/copilot/workbench/catalog') {
        return Promise.resolve({ data: { adapters: [], dataSources: [], skillsRegistry: [] } })
      }
      if (url === '/copilot/sessions') {
        return Promise.resolve({
          data: [
            { id: 'sess-1', title: '调试会话 1' },
            { id: 'sess-2', title: '调试会话 2' },
          ],
        })
      }
      if (url === '/copilot/sessions/sess-1') {
        return Promise.resolve({ data: { id: 'sess-1', title: '调试会话 1', metadata: {} } })
      }
      if (url === '/copilot/sessions/sess-2') {
        return new Promise(() => {})
      }
      return Promise.resolve({ data: {} })
    })

    function ToolsHarness() {
      const navigate = useNavigate()
      return (
        <>
          <AIToolsPage />
          <button type="button" onClick={() => navigate('/ai-workbench/tools?session=sess-2')}>
            LoadPendingSession
          </button>
        </>
      )
    }

    await renderNode(<ToolsHarness />, ['/ai-workbench/tools?session=sess-1'])

    const debugBtn = findButton('高级调试覆盖')
    expect(debugBtn).toBeDefined()
    await act(async () => {
      debugBtn!.click()
    })
    await flush()

    const inspector = document.querySelector(
      '[data-testid="copilot-tools-debug-override-inspector"]',
    )
    expect(inspector).not.toBeNull()
    expect(inspector!.querySelector('.ant-spin-spinning')).toBeNull()

    const switchBtn = findButton('LoadPendingSession')
    expect(switchBtn).toBeDefined()
    await act(async () => {
      switchBtn!.click()
    })
    await flush(1)

    expect(
      document
        .querySelector('[data-testid="copilot-tools-debug-override-inspector"]')
        ?.querySelector('.ant-spin-spinning'),
    ).not.toBeNull()
  })

  it('sets refetchIntervalInBackground: false on all 8 B10 polling queries', () => {
    const pollingQueries = [
      capabilityTaskQueries.detail('goal-1', 0, true),
      environmentQueries.leases(),
      evaluationLifecycleQueries.replays(),
      evaluationQueries.runs(),
      knowledgeProductionQueries.jobs(),
      aiProductionOperationsQueries.snapshots(),
      providerFleetQueries.rollouts(),
      providerFleetQueries.conformance(),
    ]
    for (const q of pollingQueries) {
      expect(q.refetchInterval).toBeDefined()
      expect(q.refetchIntervalInBackground).toBe(false)
    }
  })
})
