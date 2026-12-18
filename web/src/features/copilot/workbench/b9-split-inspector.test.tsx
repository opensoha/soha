/** @vitest-environment jsdom */

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App as AntdApp } from 'antd'
import { act, useCallback, useEffect, useState } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  SplitCardDrawerHost,
  SplitInspector,
  useSplitCardDrawerStore,
} from '@/components/split-card-drawer'
import { useAuthStore } from '@/stores/auth-store'
import { usePreferencesStore } from '@/stores/preferences-store'
import { AssistantCompanionOverlay } from '../../companion/assistant-companion-overlay'
import { AIFloatButton } from '../global-assistant/ai-float-button'
import { AssistantMesh } from './components/assistant-mesh'
import { AssistantReception } from './components/assistant-reception'
import { WorkbenchMarkdown } from './components/markdown'
import { PersonalWorkspace } from './components/personal-workspace'
import { WorkbenchPanel } from './components/shell'

const testState = vi.hoisted(() => ({
  companionMounts: 0,
  companionUnmounts: 0,
  getEnvelope: vi.fn(),
  get: vi.fn(),
  post: vi.fn(),
}))

vi.mock('../../companion/companion-renderer', () => ({
  CompanionRenderer: ({ state }: { state: string }) => {
    useEffect(() => {
      testState.companionMounts += 1
      return () => {
        testState.companionUnmounts += 1
      }
    }, [])
    return <div data-testid="mock-companion-renderer" data-state={state} />
  },
}))

vi.mock('@/services/api-client', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/services/api-client')>()
  return {
    ...actual,
    api: {
      serviceScope: () => new URL('/api/v1', window.location.origin).toString(),
      get: (...args: unknown[]) => testState.get(...args),
      getEnvelope: (...args: unknown[]) => testState.getEnvelope(...args),
      post: (...args: unknown[]) => testState.post(...args),
      put: vi.fn(async () => ({ data: {} })),
      delete: vi.fn(async () => ({ data: {} })),
    },
  }
})

vi.mock('@/features/plugins', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/features/plugins')>()
  return {
    ...actual,
    pluginQueries: {
      installed: () => ({
        queryKey: ['plugins', 'installed'],
        queryFn: async () => [],
      }),
    },
  }
})

vi.mock('@/features/auth', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/features/auth')>()
  return {
    ...actual,
    hasPermission: () => true,
    usePermissionSnapshot: () => ({
      isSuccess: true,
      data: { data: { permissionKeys: ['observe.ai.chat', 'apphosting.apps.publish'] } },
    }),
  }
})

vi.mock('./queries', async (importOriginal) => {
  const actual = await importOriginal<typeof import('./queries')>()
  return {
    ...actual,
    workbenchQueries: {
      ...actual.workbenchQueries,
      workspaceRuntime: (owner: string, assistantId: string, enabled: boolean) => ({
        queryKey: ['workbench', 'workspace-runtime', owner, assistantId],
        enabled,
        queryFn: async () => ({
          data: { assistantId, environmentVersion: 3 },
        }),
      }),
      guestToolsOperation: (owner: string, assistantId: string, toolsId: string) => ({
        queryKey: ['workbench', 'guest-tools', owner, assistantId, toolsId],
        enabled: false,
        queryFn: async () => ({}),
      }),
    },
  }
})

const skillAsset = {
  id: 'skill-diagnose',
  kind: 'skill' as const,
  ownerUserId: 'author',
  originalAuthorUserId: 'author',
  draft: { kind: 'skill' as const, title: '诊断 Skill', body: '检查延迟与重试' },
  draftDigest: 'draft-digest',
  published: {
    input: { kind: 'skill' as const, title: '诊断 Skill', body: '检查延迟与重试' },
    digest: 'digest-1',
    version: 1,
    audience: { visibility: 'private' as const },
  },
}

function mockMatchMedia(lgMatches = true) {
  Object.defineProperty(window, 'matchMedia', {
    configurable: true,
    writable: true,
    value: vi.fn().mockImplementation((query: string) => {
      const matches = query.includes('max-width: 480px') ? false : lgMatches
      return {
        matches,
        media: query,
        onchange: null,
        addListener: vi.fn(),
        removeListener: vi.fn(),
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
        dispatchEvent: vi.fn(),
      }
    }),
  })
}

async function clickAria(label: string) {
  const button = document.querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`)
  expect(button).not.toBeNull()
  await act(async () => {
    button!.click()
  })
}

async function clickTextButton(label: string) {
  const button = Array.from(document.querySelectorAll<HTMLButtonElement>('button')).find(
    (node) => node.textContent?.trim() === label,
  )
  expect(button).toBeDefined()
  await act(async () => {
    button!.click()
  })
}

describe('B9 chat SplitInspector and companion regressions', () => {
  let container: HTMLDivElement
  let root: Root
  let queryClient: QueryClient

  beforeAll(() => {
    ;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true
  })

  beforeEach(() => {
    vi.clearAllMocks()
    testState.companionMounts = 0
    testState.companionUnmounts = 0
    mockMatchMedia(true)
    useSplitCardDrawerStore.getState().resetSplitCard()
    usePreferencesStore.setState({ drawerPresentation: 'split-card' })
    useAuthStore.setState({ user: { userId: 'owner-1', username: 'owner-1' } as never })
    testState.getEnvelope.mockImplementation(async (path: string) => {
      if (path.includes('/assistant-mesh/profile')) {
        return { data: { open: true, away: false, intro: '可以问发布问题', retentionDays: 30 } }
      }
      if (path.includes('/assistant-mesh/assets/skill-diagnose')) {
        return { data: skillAsset }
      }
      return { items: [skillAsset] }
    })
    testState.get.mockResolvedValue({ data: { level: 2, affinity: 8, xp: 40, revision: 1 } })
    testState.post.mockResolvedValue({ data: [] })

    container = document.createElement('div')
    document.body.appendChild(container)
    root = createRoot(container)
    queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    })
  })

  afterEach(async () => {
    if (root) {
      await act(async () => {
        root.unmount()
      })
    }
    queryClient.clear()
    container.remove()
    document.body.innerHTML = ''
    delete document.documentElement.dataset.themeMode
    useSplitCardDrawerStore.getState().resetSplitCard()
  })

  it('docks AssistantMesh, AssistantReception and PersonalWorkspace in SplitInspector with mutual exclusivity', async () => {
    function Harness({
      openRequest,
    }: {
      openRequest?: { assetId: string; version: number; digest: string; nonce: number }
    }) {
      const [dismiss, setDismiss] = useState({ mesh: 0, reception: 0, workspace: 0 })
      const activate = useCallback((active: 'mesh' | 'reception' | 'workspace') => {
        setDismiss((current) => ({
          mesh: active === 'mesh' ? current.mesh : current.mesh + 1,
          reception: active === 'reception' ? current.reception : current.reception + 1,
          workspace: active === 'workspace' ? current.workspace : current.workspace + 1,
        }))
      }, [])

      return (
        <MemoryRouter initialEntries={['/heya']}>
          <AntdApp>
            <QueryClientProvider client={queryClient}>
              <SplitCardDrawerHost />
              <AssistantMesh
                owner="owner-1"
                sessions={[{ id: 's1', title: 'Heya' }]}
                sessionId="s1"
                openRequest={openRequest}
                dismissSignal={dismiss.mesh}
                onOpenChange={(next) => next && activate('mesh')}
              />
              <AssistantReception
                owner="owner-1"
                dismissSignal={dismiss.reception}
                onOpenChange={(next) => next && activate('reception')}
              />
              <PersonalWorkspace
                owner="owner-1"
                environment={{
                  assistantId: 'assistant-1',
                  state: 'ready',
                  version: 3,
                  dataInitialized: true,
                  expiresAt: '2099-01-01T00:00:00Z',
                }}
                onRefresh={() => {}}
                dismissSignal={dismiss.workspace}
                onOpenChange={(next) => next && activate('workspace')}
              />
            </QueryClientProvider>
          </AntdApp>
        </MemoryRouter>
      )
    }

    await act(async () => {
      root.render(<Harness />)
    })

    await vi.waitFor(() => {
      expect(document.querySelector('[aria-label="能力共享"]')).not.toBeNull()
      expect(document.querySelector('[aria-label="助手问询"]')).not.toBeNull()
    })

    await clickAria('能力共享')
    await vi.waitFor(() =>
      expect(
        document.querySelector('[data-testid="copilot-assistant-mesh-inspector"]'),
      ).not.toBeNull(),
    )
    expect(document.body.querySelector('.ant-drawer')).toBeNull()

    await clickAria('助手问询')
    await vi.waitFor(() =>
      expect(
        document.querySelector('[data-testid="copilot-assistant-reception-inspector"]'),
      ).not.toBeNull(),
    )
    expect(document.querySelector('[data-testid="copilot-assistant-mesh-inspector"]')).toBeNull()

    await clickTextButton('打开个人工作空间')
    await vi.waitFor(() =>
      expect(
        document.querySelector('[data-testid="copilot-personal-workspace-inspector"]'),
      ).not.toBeNull(),
    )
    expect(
      document.querySelector('[data-testid="copilot-assistant-reception-inspector"]'),
    ).toBeNull()

    await act(async () => {
      root.render(
        <Harness
          openRequest={{ assetId: 'skill-diagnose', version: 1, digest: 'digest-1', nonce: 1 }}
        />,
      )
    })
    await vi.waitFor(() =>
      expect(
        document.querySelector('[data-testid="copilot-assistant-mesh-skill-inspector"]'),
      ).not.toBeNull(),
    )
    expect(
      document.querySelector('[data-testid="copilot-personal-workspace-inspector"]'),
    ).toBeNull()
  })

  it('preserves wide SplitInspector drawer fallback size when SplitCardDrawerHost is unmounted in focus shell', async () => {
    await act(async () => {
      root.render(
        <MemoryRouter initialEntries={['/heya']}>
          <AntdApp>
            <QueryClientProvider client={queryClient}>
              <AssistantMesh
                owner="owner-1"
                sessions={[{ id: 's1', title: 'Heya' }]}
                sessionId="s1"
              />
            </QueryClientProvider>
          </AntdApp>
        </MemoryRouter>,
      )
    })

    await vi.waitFor(() => expect(document.querySelector('[aria-label="能力共享"]')).not.toBeNull())
    await clickAria('能力共享')

    const drawerWrapper = await vi.waitFor(() => {
      const node = document.body.querySelector<HTMLElement>('.ant-drawer-content-wrapper')
      expect(node).not.toBeNull()
      return node!
    })
    expect(drawerWrapper.style.width).toBe('min(92vw, clamp(720px, 56vw, 960px))')
  })

  it('marks global assistant triggers for future Pane 6 and never remounts CompanionRenderer', async () => {
    function CompanionHarness({ panelOpen }: { panelOpen: boolean }) {
      const [inspectorOpen, setInspectorOpen] = useState(panelOpen)
      useEffect(() => {
        setInspectorOpen(panelOpen)
      }, [panelOpen])

      return (
        <MemoryRouter initialEntries={['/ai-workbench/chat']}>
          <AntdApp>
            <QueryClientProvider client={queryClient}>
              <SplitCardDrawerHost />
              <AIFloatButton
                onAction={() => {}}
                onOpenAssistant={() => {}}
                onOpenWorkbench={() => {}}
              />
              <AssistantCompanionOverlay
                messages={[]}
                panelOpen={panelOpen}
                onAction={() => {}}
                onOpenAssistant={() => {}}
                onOpenWorkbench={() => {}}
              />
              <SplitInspector
                open={inspectorOpen}
                onClose={() => setInspectorOpen(false)}
                title="会话检查"
                dataTestId="companion-regression-inspector"
              >
                <div>inspector</div>
              </SplitInspector>
            </QueryClientProvider>
          </AntdApp>
        </MemoryRouter>
      )
    }

    await act(async () => {
      root.render(<CompanionHarness panelOpen={false} />)
    })

    const floatShells = Array.from(
      document.querySelectorAll<HTMLElement>('[data-testid="soha-ai-global-float-shell"]'),
    )
    expect(floatShells).toHaveLength(2)
    for (const shell of floatShells) {
      expect(shell.dataset.pane6Slot).toBe('global-assistant')
    }
    expect(testState.companionMounts).toBe(1)
    expect(testState.companionUnmounts).toBe(0)

    await act(async () => {
      document.documentElement.dataset.themeMode = 'dark'
      root.render(<CompanionHarness panelOpen />)
    })
    await vi.waitFor(() =>
      expect(
        document.querySelector('[data-testid="companion-regression-inspector"]'),
      ).not.toBeNull(),
    )
    await act(async () => {
      document.documentElement.dataset.themeMode = 'light'
      root.render(<CompanionHarness panelOpen={false} />)
    })

    expect(testState.companionMounts).toBe(1)
    expect(testState.companionUnmounts).toBe(0)
  })

  it('keeps WorkbenchPanel desktop inline aside and safe ChatMarkdown links intact', async () => {
    mockMatchMedia(true)
    await act(async () => {
      root.render(
        <MemoryRouter initialEntries={['/ai-workbench/chat']}>
          <AntdApp>
            <WorkbenchPanel open title="会话设置" onClose={() => {}}>
              <WorkbenchMarkdown
                content={'[文档](https://opensoha.example/docs) · [危险](javascript:alert%281%29)'}
                sources={[]}
                onSource={() => {}}
              />
            </WorkbenchPanel>
          </AntdApp>
        </MemoryRouter>,
      )
    })

    const aside = container.querySelector<HTMLElement>('aside.soha-ai-workbench__detail')
    expect(aside).not.toBeNull()
    expect(
      aside?.querySelector('button.md-link[data-href="https://opensoha.example/docs"]'),
    ).not.toBeNull()
    expect(aside?.querySelectorAll('button.md-link')).toHaveLength(1)
    expect(aside?.textContent).toContain('危险')
    expect(aside?.querySelector('a[href^="javascript:"]')).toBeNull()
  })
})
