// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App as AntdApp } from 'antd'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { workGovernanceApi } from './api'
import { AIWorkGovernancePage } from './page'

vi.mock('./api', async () => {
  const actual = await vi.importActual<typeof import('./api')>('./api')
  return {
    ...actual,
    workGovernanceApi: {
      overview: vi.fn(),
      sessions: vi.fn(),
      sessionDetail: vi.fn(),
      updateTags: vi.fn(),
      extractSkill: vi.fn(),
      promoteDataset: vi.fn(),
      catalogAssets: vi.fn(),
      seatsOverview: vi.fn(),
      upsertSeat: vi.fn(),
      revokeSeat: vi.fn(),
      updateSeatSettings: vi.fn(),
      invites: vi.fn(),
      createInvite: vi.fn(),
      revokeInvite: vi.fn(),
    },
  }
})

vi.mock('@/features/auth', () => ({
  usePermissionSnapshot: () => ({
    data: {
      data: {
        permissionKeys: [
          'ai.operations.view',
          'ai.gateway.policies.update',
          'ai.gateway.skills.create',
          'ai.evaluations.create',
          'observe.ai.chat',
        ],
      },
    },
    isSuccess: true,
    isError: false,
    isFetching: false,
    error: null,
  }),
  hasPermission: (snapshot: { permissionKeys?: string[] } | undefined, key: string) =>
    Boolean(snapshot?.permissionKeys?.includes(key)),
}))

let container: HTMLDivElement | undefined
let root: Root | undefined

async function flush() {
  for (let i = 0; i < 6; i += 1) {
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 10))
    })
  }
}

describe('AIWorkGovernancePage', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    ;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true
    if (!window.matchMedia) {
      window.matchMedia = vi.fn().mockImplementation((query: string) => ({
        matches: false,
        media: query,
        onchange: null,
        addListener: vi.fn(),
        removeListener: vi.fn(),
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
        dispatchEvent: vi.fn(),
      }))
    }
    vi.mocked(workGovernanceApi.overview).mockResolvedValue({
      activeDevices: 4,
      totalSessions: 12,
      totalMessages: 86,
      totalToolTraces: 20,
      dlpAlerts: 1,
      sharedAssets: 3,
      extractedSkills: 2,
      promotedDatasets: 1,
      teamAdoption: [
        { teamId: 'fde', activeUsers: 3, sessionsCount: 8, messagesCount: 60, dlpAlerts: 1 },
      ],
      topAssets: [],
    })
    vi.mocked(workGovernanceApi.sessions).mockResolvedValue([
      {
        id: 'ws-1',
        userId: 'alice',
        deviceId: 'dev-1',
        externalSessionId: 'ext-1',
        title: 'CRM 数据清洗复盘',
        workspacePath: '/work/crm',
        tags: ['customer:acme'],
        teamIds: ['fde'],
        dlpStatus: 'matched',
        dlpDataLevel: 'confidential',
        status: 'active',
        messageCount: 2,
        toolTraceCount: 1,
        lastActivityAt: '2026-12-20T04:00:00Z',
      },
    ])
    vi.mocked(workGovernanceApi.sessionDetail).mockResolvedValue({
      session: {
        id: 'ws-1',
        userId: 'alice',
        deviceId: 'dev-1',
        externalSessionId: 'ext-1',
        title: 'CRM 数据清洗复盘',
        workspacePath: '/work/crm',
        tags: ['customer:acme'],
        teamIds: ['fde'],
        dlpStatus: 'matched',
        dlpDataLevel: 'confidential',
        status: 'active',
        messageCount: 2,
        toolTraceCount: 1,
        lastActivityAt: '2026-12-20T04:00:00Z',
      },
      messages: [
        {
          externalMessageId: 'm-1',
          role: 'user',
          redactedContent: '请帮我清洗 [REDACTED:aws_access_key]',
          modelId: 'gpt-4.1',
          feedbackKind: '',
          dlpStatus: 'matched',
          dlpDataLevel: 'confidential',
          occurredAt: '2026-12-20T04:00:00Z',
        },
      ],
      toolTraces: [],
      extractions: [],
    })
    vi.mocked(workGovernanceApi.catalogAssets).mockResolvedValue([])
    vi.mocked(workGovernanceApi.seatsOverview).mockResolvedValue({
      settings: {
        enforceSeatCheck: true,
        seatLimit: 50,
        autoProvisionSso: true,
        updatedBy: 'admin',
        updatedAt: '2026-12-20T04:00:00Z',
      },
      activeSeats: 1,
      seats: [
        {
          id: 'seat-1',
          userId: 'alice',
          displayName: '林小满',
          email: 'alice@example.com',
          orgId: 'sales',
          role: 'member',
          status: 'active',
          source: 'invite',
          inviteId: 'inv-1',
          grantedBy: 'admin',
          createdAt: '2026-12-20T04:00:00Z',
          updatedAt: '2026-12-20T04:00:00Z',
        },
      ],
    })
    vi.mocked(workGovernanceApi.invites).mockResolvedValue([
      {
        id: 'inv-1',
        code: 'SOHA-TEST-8888',
        orgId: 'sales',
        role: 'member',
        note: '销售部试点',
        maxUses: 10,
        usedCount: 1,
        status: 'active',
        deepLink: 'sohawork://invite?code=SOHA-TEST-8888',
        expiresAt: '2026-12-27T04:00:00Z',
        createdBy: 'admin',
        createdAt: '2026-12-20T04:00:00Z',
        updatedAt: '2026-12-20T04:00:00Z',
      },
    ])
  })

  afterEach(async () => {
    if (root) {
      await act(async () => {
        root?.unmount()
      })
    }
    container?.remove()
    root = undefined
    container = undefined
  })

  it('renders KPI stats, session list, and opens redacted SplitInspector', async () => {
    container = document.createElement('div')
    document.body.appendChild(container)
    root = createRoot(container)
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })

    await act(async () => {
      root!.render(
        <QueryClientProvider client={queryClient}>
          <AntdApp>
            <MemoryRouter>
              <AIWorkGovernancePage />
            </MemoryRouter>
          </AntdApp>
        </QueryClientProvider>,
      )
    })
    await flush()

    expect(container.textContent).toContain('Soha Work 治理与 FDE 运营')
    expect(container.textContent).toContain('CRM 数据清洗复盘')

    const sessionBtn = Array.from(container.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('CRM 数据清洗复盘'),
    )
    expect(sessionBtn).toBeTruthy()
    await act(async () => {
      sessionBtn!.click()
    })
    await flush()

    expect(document.body.textContent).toContain('请帮我清洗 [REDACTED:aws_access_key]')
    expect(document.body.textContent).toContain('萃取为技能')
    expect(document.body.textContent).toContain('沉淀为评测数据集')
  })

  it('renders seats and invites tab', async () => {
    container = document.createElement('div')
    document.body.appendChild(container)
    root = createRoot(container)
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })

    await act(async () => {
      root!.render(
        <QueryClientProvider client={queryClient}>
          <AntdApp>
            <MemoryRouter>
              <AIWorkGovernancePage />
            </MemoryRouter>
          </AntdApp>
        </QueryClientProvider>,
      )
    })
    await flush()

    const tab = Array.from(container.querySelectorAll('[role="tab"]')).find((el) =>
      el.textContent?.includes('席位与邀请'),
    )
    expect(tab).toBeTruthy()
    await act(async () => {
      ;(tab as HTMLElement).click()
    })
    await flush()

    expect(container.textContent).toContain('已激活席位 1 / 50')
    expect(container.textContent).toContain('林小满')
    expect(container.textContent).toContain('SOHA-TEST-8888')
  })
})
