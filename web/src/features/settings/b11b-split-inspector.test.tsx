/** @vitest-environment jsdom */

import type { ControlPlaneBackupConfig } from '@opensoha/contracts/gen/ts/sohaapi'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App as AntdApp } from 'antd'
import { act, useState, type ReactNode } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { SplitCardDrawerHost, useSplitCardDrawerStore } from '@/components/split-card-drawer'
import type { AISkillSetting } from './ai-settings-model'
import { SkillsCatalogSection } from './ai/skills-catalog-section'
import { ControlPlaneBackupSettingsPage } from './backup/page'
import { controlPlaneBackupQueries } from './backup/queries'
import { RuntimeConfigurationHistoryDrawer } from './runtime-configuration/components/history-detail-drawer'
import { runtimeConfigurationQueries } from './runtime-configuration/queries'
import type { RuntimeConfigItem, RuntimeConfigRevision } from './runtime-configuration/types'

const testState = vi.hoisted(() => ({
  get: vi.fn(),
  getEnvelope: vi.fn(),
}))

vi.mock('@/services/api-client', () => ({
  api: {
    get: (...args: unknown[]) => testState.get(...args),
    getEnvelope: (...args: unknown[]) => testState.getEnvelope(...args),
    post: vi.fn(async () => ({ data: {} })),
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
      data: {
        data: {
          permissionKeys: ['settings.backup.view', 'settings.backup.manage'],
          visibleMenuIds: [],
          visibleMenus: [],
        },
      },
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

async function renderNode(ui: ReactNode, initialEntries = ['/settings/backup']) {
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
})

describe('B11b settings SplitInspector & polling guard behaviors', () => {
  it('renders RuntimeConfigurationHistoryDrawer in wide SplitInspector with sensitive value masking', async () => {
    const items: RuntimeConfigItem[] = [
      {
        key: 'ai_gateway.relay.master_key',
        category: 'AI',
        label: 'Relay Master Key',
        description: 'Sensitive credential',
        valueType: 'string',
        effectiveValue: '********',
        defaultValue: '',
        source: 'runtime_override',
        applyMode: 'hot',
        editable: true,
        sensitive: true,
        pendingRestart: false,
      },
    ]
    const revision: RuntimeConfigRevision = {
      id: 'rev-9',
      version: 9,
      status: 'applied',
      actor: 'admin',
      createdAt: '2026-12-16T08:00:00Z',
      reason: '轮换加密键',
      changes: [{ key: 'ai_gateway.relay.master_key', value: 'TOP_SECRET_VALUE', reset: false }],
    } as RuntimeConfigRevision

    const onClose = vi.fn()
    await renderNode(
      <RuntimeConfigurationHistoryDrawer
        open
        revision={revision}
        items={items}
        canRollback={false}
        rollingBack={false}
        onClose={onClose}
        onRollback={() => {}}
      />,
      ['/settings/runtime-configuration'],
    )

    const inspector = document.querySelector(
      '[data-testid="settings-runtime-config-history-inspector"]',
    ) as HTMLElement | null
    expect(inspector).not.toBeNull()
    expect(inspector!.classList.contains('is-wide')).toBe(true)
    expect(inspector!.textContent).toContain('********')
    expect(inspector!.textContent).not.toContain('TOP_SECRET_VALUE')

    const closeBtn = inspector!.querySelector(
      '.soha-split-card-drawer__close-btn',
    ) as HTMLButtonElement | null
    expect(closeBtn).not.toBeNull()
    await act(async () => {
      closeBtn!.click()
    })
    expect(onClose).toHaveBeenCalledOnce()
  })

  it('opens SkillsCatalogSection detail SplitInspector (wide) and closes cleanly', async () => {
    const skill: AISkillSetting = {
      id: 'k8s-debug',
      name: 'K8s 排障指南',
      category: 'platform',
      source: 'builtin',
      description: '诊断 Pod CrashLoopBackOff',
      enabled: true,
      scopes: ['cluster', 'namespace'],
      capabilityRefs: ['cluster.read'],
    }

    function SkillsHarness() {
      const [skills] = useState([skill])
      return (
        <SkillsCatalogSection
          skills={skills}
          loading={false}
          fetching={false}
          saving={false}
          blocked={false}
          canManage
          denied={false}
          onRefresh={() => {}}
          onSaveSkills={async () => {}}
        />
      )
    }

    await renderNode(<SkillsHarness />, ['/settings/ai'])

    const detailBtn = document.querySelector(
      'button[aria-label="查看详情 K8s 排障指南"]',
    ) as HTMLButtonElement | null
    expect(detailBtn).not.toBeNull()
    await act(async () => {
      detailBtn!.click()
    })
    await flush()

    const inspector = document.querySelector(
      '[data-testid="settings-ai-skill-inspector"]',
    ) as HTMLElement | null
    expect(inspector).not.toBeNull()
    expect(inspector!.classList.contains('is-wide')).toBe(true)
    expect(inspector!.textContent).toContain('k8s-debug')
    expect(inspector!.textContent).toContain('诊断 Pod CrashLoopBackOff')

    const closeBtn = inspector!.querySelector(
      '.soha-split-card-drawer__close-btn',
    ) as HTMLButtonElement | null
    expect(closeBtn).not.toBeNull()
    await act(async () => {
      closeBtn!.click()
    })
    await flush()

    expect(document.querySelector('[data-testid="settings-ai-skill-inspector"]')).toBeNull()
  })

  it('opens ControlPlaneBackupSettingsPage config SplitInspector (wide) with AES-256-GCM tag and footer actions', async () => {
    const config: ControlPlaneBackupConfig = {
      enabled: true,
      scheduleEnabled: true,
      intervalHours: 24,
      retentionCount: 7,
      endpoint: 'https://minio.example.com',
      bucket: 'soha-backups',
      prefix: 'control-plane',
      region: 'us-east-1',
      forcePathStyle: true,
      hasCredentials: true,
      hasEncryptionKey: true,
      encryptionAlgorithm: 'AES-256-GCM',
      updatedAt: '2026-12-16T08:00:00Z',
      accessKeyPreview: 'AKIA****',
      keyFingerprint: 'fp-123',
    }
    testState.get.mockResolvedValue({ data: config })
    testState.getEnvelope.mockResolvedValue({ items: [] })

    await renderNode(<ControlPlaneBackupSettingsPage />, ['/settings/backup'])

    const configBtn = findButton('备份目标与计划')
    expect(configBtn).toBeDefined()
    await act(async () => {
      configBtn!.click()
    })
    await flush()

    const inspector = document.querySelector(
      '[data-testid="settings-backup-config-inspector"]',
    ) as HTMLElement | null
    expect(inspector).not.toBeNull()
    expect(inspector!.classList.contains('is-wide')).toBe(true)
    expect(inspector!.textContent).toContain('AES-256-GCM')
    expect(findButton('测试连接', inspector!)).toBeDefined()
    expect(findButton('保存配置', inspector!)).toBeDefined()
  })

  it('sets refetchIntervalInBackground: false on all 3 B11b polling queries', () => {
    expect(controlPlaneBackupQueries.records().refetchIntervalInBackground).toBe(false)
    expect(runtimeConfigurationQueries.resources().refetchIntervalInBackground).toBe(false)
    expect(runtimeConfigurationQueries.application('app-1').refetchIntervalInBackground).toBe(false)
  })
})
