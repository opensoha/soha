/** @vitest-environment jsdom */

import type { PermissionSnapshot } from '@/types'
import type {
  ControlPlaneBackupConfig,
  ControlPlaneBackupRecord,
  ControlPlaneBackupRestoreResult,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App } from 'antd'
import { act, type ReactNode } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { ControlPlaneBackupSettingsPage } from './page'

const testState = vi.hoisted(() => ({
  snapshot: {
    permissionKeys: ['settings.backup.view', 'settings.backup.manage'],
    visibleMenuIds: [],
    visibleMenus: [],
  } as PermissionSnapshot,
}))

const apiGetMock = vi.hoisted(() => vi.fn())
const apiGetEnvelopeMock = vi.hoisted(() => vi.fn())
const apiPutMock = vi.hoisted(() => vi.fn())
const apiPostMock = vi.hoisted(() => vi.fn())

vi.mock('@/features/auth', async () => {
  const actual = await vi.importActual<typeof import('@/features/auth')>('@/features/auth')
  return {
    ...actual,
    usePermissionSnapshot: () => ({
      data: { data: testState.snapshot },
      isLoading: false,
    }),
  }
})

vi.mock('@/services/api-client', () => ({
  api: {
    get: apiGetMock,
    getEnvelope: apiGetEnvelopeMock,
    put: apiPutMock,
    post: apiPostMock,
  },
}))

vi.mock('@/components/admin-table', () => ({
  AdminTable: ({
    dataSource,
    columns,
    empty,
    title,
    headerExtra,
  }: {
    dataSource: unknown[]
    columns?: Array<{
      title?: ReactNode
      key?: string
      dataIndex?: string
      render?: (value: unknown, record: unknown, index: number) => ReactNode
    }>
    empty?: ReactNode
    title?: ReactNode
    headerExtra?: ReactNode
  }) => (
    <div data-testid="backup-admin-table">
      {title ? <div>{title}</div> : null}
      {headerExtra ? <div data-testid="backup-table-toolbar">{headerExtra}</div> : null}
      <div data-testid="backup-table-headers">
        {columns?.map((column, index) => (
          <span key={`${column.key ?? column.dataIndex ?? index}-header`}>{column.title}</span>
        ))}
      </div>
      {dataSource.length === 0 ? <div>{empty}</div> : null}
      {dataSource.map((item, index) => (
        <div key={index} data-testid={`backup-row-${index}`}>
          {columns?.map((column, columnIndex) => (
            <span key={`${column.key ?? column.dataIndex ?? columnIndex}-${index}`}>
              {column.render
                ? column.render(
                    column.dataIndex
                      ? (item as Record<string, unknown>)[column.dataIndex]
                      : undefined,
                    item,
                    index,
                  )
                : null}
            </span>
          ))}
        </div>
      ))}
    </div>
  ),
}))

vi.mock('@/components/table-row-action-menu', () => ({
  TableRowActionMenu: ({
    items,
    disabled,
    ariaLabel,
  }: {
    items?: Array<{
      key?: string
      label?: ReactNode
      danger?: boolean
      disabled?: boolean
      onClick?: () => void
      type?: string
    }>
    disabled?: boolean
    ariaLabel?: string
  }) => (
    <span data-testid="backup-row-actions" aria-label={ariaLabel}>
      {items
        ?.filter((item) => item && item.type !== 'divider')
        .map((item) => (
          <button
            key={item.key}
            type="button"
            disabled={disabled || item.disabled}
            onClick={item.onClick}
          >
            {item.label}
          </button>
        ))}
    </span>
  ),
}))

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
  updatedAt: '2026-11-30T08:00:00Z',
  accessKeyPreview: 'AKIA****',
  keyFingerprint: 'fp-123',
}

const records: ControlPlaneBackupRecord[] = [
  {
    id: 'bkp-20261130-001',
    triggerType: 'manual',
    status: 'succeeded',
    objectKey: 'control-plane/bkp-20261130-001.enc',
    sizeBytes: 1048576,
    sha256Digest: 'abc123digest',
    encryptionAlgorithm: 'AES-256-GCM',
    schemaMigrationVersion: 179,
    tableCounts: [
      { table: 'users', rows: 42 },
      { table: 'roles', rows: 5 },
    ],
    startedAt: '2026-11-30T08:00:00Z',
    completedAt: '2026-11-30T08:02:00Z',
    note: '发布前快照',
    keyFingerprint: 'fp-123',
  },
  {
    id: 'bkp-20261130-002',
    triggerType: 'scheduled',
    status: 'failed',
    objectKey: 'control-plane/bkp-20261130-002.enc',
    sizeBytes: 0,
    sha256Digest: '',
    encryptionAlgorithm: 'AES-256-GCM',
    schemaMigrationVersion: 179,
    tableCounts: [],
    startedAt: '2026-11-30T09:00:00Z',
    errorMessage: 'bucket unavailable',
  },
]

const testResult = {
  reachable: true,
  bucketAccessible: true,
  writeVerified: true,
  encryptionReady: true,
  checkedAt: '2026-11-30T10:00:00Z',
  message: 'ok',
}

const restoreResult: ControlPlaneBackupRestoreResult = {
  backupId: records[0].id,
  dryRun: false,
  verifiedIntegrity: true,
  schemaMigrationVersion: 179,
  restoredTables: ['users', 'roles'],
  completedAt: '2026-11-30T11:00:00Z',
  preRestoreBackupId: 'bkp-pre-restore',
}

let container: HTMLDivElement | undefined
let root: Root | undefined
let client: QueryClient | undefined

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
    configurable: true,
    value: vi.fn(() => ({
      matches: false,
      addEventListener() {},
      removeEventListener() {},
      addListener() {},
      removeListener() {},
      dispatchEvent() {
        return false
      },
    })),
  })
})

afterAll(() => vi.unstubAllGlobals())

beforeEach(() => {
  testState.snapshot = {
    permissionKeys: ['settings.backup.view', 'settings.backup.manage'],
    visibleMenuIds: [],
    visibleMenus: [],
  }
  apiGetMock.mockImplementation((path: string) => {
    if (path === '/settings/backups/config') return Promise.resolve({ data: config })
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })
  apiGetEnvelopeMock.mockImplementation(() => Promise.resolve({ items: records }))
  apiPutMock.mockImplementation(() => Promise.resolve({ data: config }))
  apiPostMock.mockImplementation((path: string, body: unknown) => {
    if (path === '/settings/backups/config/test') return Promise.resolve({ data: testResult })
    if (path === '/settings/backups') {
      return Promise.resolve({
        data: { ...records[0], id: 'bkp-new', note: (body as { note?: string }).note },
      })
    }
    if (path.endsWith('/restore')) return Promise.resolve({ data: restoreResult })
    return Promise.reject(new Error(`unexpected POST ${path}`))
  })
})

afterEach(async () => {
  await act(async () => root?.unmount())
  client?.clear()
  vi.clearAllMocks()
  document.body.innerHTML = ''
})

async function renderPage() {
  container = document.createElement('div')
  document.body.appendChild(container)
  root = createRoot(container)
  client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  await act(async () =>
    root?.render(
      <App>
        <QueryClientProvider client={client!}>
          <ControlPlaneBackupSettingsPage />
        </QueryClientProvider>
      </App>,
    ),
  )
}

function button(text: string, scope: ParentNode = container ?? document) {
  return Array.from(scope.querySelectorAll('button')).find((item) =>
    item.textContent?.includes(text),
  )
}

async function click(element: HTMLElement | undefined) {
  if (!element) throw new Error('button not found')
  await act(async () => {
    element.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }))
  })
}

function setInputValue(input: HTMLInputElement | HTMLTextAreaElement, value: string) {
  const prototype =
    input instanceof HTMLTextAreaElement
      ? HTMLTextAreaElement.prototype
      : HTMLInputElement.prototype
  Object.getOwnPropertyDescriptor(prototype, 'value')!.set!.call(input, value)
  input.dispatchEvent(new Event('input', { bubbles: true }))
  input.dispatchEvent(new Event('change', { bubbles: true }))
}

async function waitForText(text: string, scope: ParentNode = container ?? document) {
  await vi.waitFor(() => {
    expect(scope.textContent).toContain(text)
  })
}

async function openConfigDrawer() {
  await waitForText('备份目标与计划')
  await click(button('备份目标与计划'))
  await vi.waitFor(() => expect(document.querySelector('.ant-drawer')).not.toBeNull())
}

async function waitForFormValues() {
  await vi.waitFor(() => {
    expect(document.querySelector<HTMLInputElement>('input#endpoint')?.value).toBe(
      'https://minio.example.com',
    )
  })
}

describe('ControlPlaneBackupSettingsPage', () => {
  it('renders the standard backup records table and opens the config drawer', async () => {
    await renderPage()
    await waitForText('bkp-20261130-001')
    expect(apiGetMock).toHaveBeenCalledWith('/settings/backups/config')
    expect(apiGetEnvelopeMock).toHaveBeenCalledWith('/settings/backups?limit=200')
    expect(container?.querySelector('.soha-page')).not.toBeNull()
    expect(container?.textContent).toContain('共 2 条')
    expect(container?.textContent).toContain('ID/备注')
    expect(container?.textContent).toContain('加密与指纹')
    expect(container?.textContent).toContain('迁移版本/表行数')
    expect(container?.textContent).toContain('AES-256-GCM')
    expect(container?.textContent).toContain('v179')
    expect(container?.textContent).toContain('users: 42')
    expect(container?.textContent).toContain('成功')
    expect(container?.textContent).toContain('手动')
    await openConfigDrawer()
    await waitForFormValues()
  })

  it('labels the latest-record filter scope when the backend limit is reached', async () => {
    apiGetEnvelopeMock.mockImplementation(() =>
      Promise.resolve({
        items: Array.from({ length: 200 }, (_, index) => ({
          ...records[index % records.length],
          id: `bkp-${index.toString().padStart(3, '0')}`,
        })),
      }),
    )
    await renderPage()
    await waitForText('当前仅在最近 200 条记录内筛选')
    expect(container?.textContent).toContain('共 200 条')

    const search = document.querySelector<HTMLInputElement>(
      'input[placeholder="搜索备份 ID / 备注 / 对象键 / 指纹"]',
    )
    if (!search) throw new Error('backup search input not found')
    await act(async () => setInputValue(search, 'does-not-exist'))
    await waitForText('没有匹配的备份记录 · 当前仅在最近 200 条记录内筛选')
  })

  it('blocks the page when the view permission is missing', async () => {
    testState.snapshot = { permissionKeys: [], visibleMenuIds: [], visibleMenus: [] }
    await renderPage()
    await waitForText('无备份管理访问权限')
    expect(apiGetMock).not.toHaveBeenCalled()
    expect(apiGetEnvelopeMock).not.toHaveBeenCalled()
  })

  it('disables mutating controls without the manage permission', async () => {
    testState.snapshot = {
      permissionKeys: ['settings.backup.view'],
      visibleMenuIds: [],
      visibleMenus: [],
    }
    await renderPage()
    await waitForText('bkp-20261130-001')
    expect(button('立即创建加密备份')?.disabled).toBe(true)
    expect(button('执行恢复')?.disabled).toBe(true)
    expect(button('恢复演练')?.disabled).toBe(true)
    await openConfigDrawer()
    const drawer = document.querySelector('.ant-drawer')!
    expect(button('测试连接', drawer)?.disabled).toBe(true)
    expect(button('保存配置', drawer)?.disabled).toBe(true)
  })

  it('tests the S3/MinIO connection with the current form values', async () => {
    await renderPage()
    await openConfigDrawer()
    await waitForFormValues()
    const drawer = document.querySelector('.ant-drawer')!
    await click(button('测试连接', drawer))
    await vi.waitFor(() => {
      expect(apiPostMock).toHaveBeenCalledWith(
        '/settings/backups/config/test',
        expect.objectContaining({
          endpoint: 'https://minio.example.com',
          bucket: 'soha-backups',
          prefix: 'control-plane',
          region: 'us-east-1',
          forcePathStyle: true,
        }),
      )
    })
    await waitForText('连接与加密材料检查通过', drawer)
  })

  it('saves the backup configuration', async () => {
    await renderPage()
    await openConfigDrawer()
    await waitForFormValues()
    const drawer = document.querySelector('.ant-drawer')!
    await click(button('保存配置', drawer))
    await vi.waitFor(() => {
      expect(apiPutMock).toHaveBeenCalledWith(
        '/settings/backups/config',
        expect.objectContaining({
          endpoint: 'https://minio.example.com',
          bucket: 'soha-backups',
        }),
      )
    })
  })

  it('creates an encrypted backup with an optional note', async () => {
    await renderPage()
    await waitForText('立即创建加密备份')
    await click(button('立即创建加密备份'))
    await vi.waitFor(() => expect(document.querySelector('.ant-modal')).not.toBeNull())
    const modal = document.querySelector('.ant-modal')!
    const textarea = modal.querySelector<HTMLTextAreaElement>('textarea')!
    await act(async () => setInputValue(textarea, 'before release'))
    await click(button('创建备份', modal))
    await vi.waitFor(() => {
      expect(apiPostMock).toHaveBeenCalledWith('/settings/backups', { note: 'before release' })
    })
  })

  it('requires the exact backup ID before executing a restore', async () => {
    await renderPage()
    await waitForText('bkp-20261130-001')
    await click(button('执行恢复'))
    await vi.waitFor(() => expect(document.querySelector('.ant-modal')).not.toBeNull())
    const modal = document.querySelector('.ant-modal')!
    expect(modal.textContent).toContain('bkp-20261130-001')
    const confirmation = modal.querySelector<HTMLInputElement>('input[aria-label="备份 ID 确认"]')!
    expect(button('确认执行恢复', modal)?.disabled).toBe(true)
    await act(async () => setInputValue(confirmation, 'bkp-wrong'))
    expect(button('确认执行恢复', modal)?.disabled).toBe(true)
    await act(async () => setInputValue(confirmation, 'bkp-20261130-001'))
    await vi.waitFor(() => expect(button('确认执行恢复', modal)?.disabled).toBe(false))
    await click(button('确认执行恢复', modal))
    await vi.waitFor(() => {
      expect(apiPostMock).toHaveBeenCalledWith('/settings/backups/bkp-20261130-001/restore', {
        dryRun: false,
        confirmBackupId: 'bkp-20261130-001',
      })
    })
  })

  it('runs restore as a non-mutating dry run', async () => {
    await renderPage()
    await waitForText('bkp-20261130-001')
    await click(button('恢复演练'))
    await vi.waitFor(() => expect(document.querySelector('.ant-modal')).not.toBeNull())
    const modal = document.querySelector('.ant-modal')!
    const confirmation = modal.querySelector<HTMLInputElement>('input[aria-label="备份 ID 确认"]')!
    await act(async () => setInputValue(confirmation, 'bkp-20261130-001'))
    await vi.waitFor(() => expect(button('开始演练', modal)?.disabled).toBe(false))
    await click(button('开始演练', modal))
    await vi.waitFor(() => {
      expect(apiPostMock).toHaveBeenCalledWith('/settings/backups/bkp-20261130-001/restore', {
        dryRun: true,
        confirmBackupId: 'bkp-20261130-001',
      })
    })
  })
})
