/** @vitest-environment jsdom */

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { AssetOverviewPage } from './overview-page'
import { AssetSettingsPage } from './settings-page'
import { formatMoneyCents } from './types'
import { assetApi } from './api'

vi.mock('./api', () => ({
  assetApi: {
    overview: vi.fn(),
    listAnomalies: vi.fn(),
    listCategories: vi.fn(),
    listLocations: vi.fn(),
    listIdentifierStock: vi.fn(),
    listProviders: vi.fn(),
    listFeishuTemplates: vi.fn(),
    listBindings: vi.fn(),
    listApprovalRules: vi.fn(),
  },
}))

let container: HTMLDivElement
let root: Root

beforeAll(() => {
  Object.defineProperty(window, 'matchMedia', {
    writable: true,
    value: () => ({
      matches: false,
      addListener: () => {},
      removeListener: () => {},
      addEventListener: () => {},
      removeEventListener: () => {},
      dispatchEvent: () => false,
    }),
  })
  globalThis.ResizeObserver = class {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
})

beforeEach(() => {
  vi.clearAllMocks()
  container = document.createElement('div')
  document.body.appendChild(container)
  root = createRoot(container)
})

afterEach(() => {
  act(() => root.unmount())
  container.remove()
})

async function renderWithQuery(ui: React.ReactElement) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  await act(async () => {
    root.render(
      <QueryClientProvider client={qc}>
        <MemoryRouter>{ui}</MemoryRouter>
      </QueryClientProvider>,
    )
  })
  await act(async () => {
    await new Promise((r) => setTimeout(r, 20))
  })
}

describe('asset workbench pages', () => {
  it('formats redacted financial values as em-dash', () => {
    expect(formatMoneyCents(150000, true)).toBe('—')
    expect(formatMoneyCents(null, false)).toBe('—')
    expect(formatMoneyCents(150000, false)).toContain('1,500.00')
  })

  it('renders redacted KPIs on overview page when financialRedacted is true', async () => {
    vi.mocked(assetApi.overview).mockResolvedValue({
      totalAssets: 42,
      inStockCount: 10,
      assignedCount: 25,
      borrowedCount: 3,
      idleCount: 4,
      inRepairCount: 1,
      pendingRequestCount: 2,
      pendingSignoffCount: 1,
      overdueBorrowCount: 0,
      expiringLeaseCount: 2,
      expiringWarrantyCount: 5,
      openAuditCount: 1,
      totalPurchaseCents: null,
      totalNetValueCents: null,
      monthlyLeaseCents: null,
      financialRedacted: true,
      byOwnership: [],
      byUsage: [],
    })
    vi.mocked(assetApi.listAnomalies).mockResolvedValue([])

    await renderWithQuery(<AssetOverviewPage />)
    expect(container.textContent).toContain('42')
    expect((container.textContent ?? '').split('—').length - 1).toBeGreaterThanOrEqual(3)
  })

  it('renders recommended Feishu T1 template on settings page', async () => {
    vi.mocked(assetApi.listCategories).mockResolvedValue([])
    vi.mocked(assetApi.listLocations).mockResolvedValue([])
    vi.mocked(assetApi.listIdentifierStock).mockResolvedValue([])
    vi.mocked(assetApi.listProviders).mockResolvedValue([
      { id: 'soha_native', name: 'Soha 内置', source: 'builtin', capabilities: ['messaging', 'approval'] },
      { id: 'feishu', name: '飞书', source: 'builtin', capabilities: ['messaging', 'approval'] },
    ])
    vi.mocked(assetApi.listFeishuTemplates).mockResolvedValue([
      {
        templateKey: 'T1',
        suggestedName: 'IT 设备领用/以旧换新',
        requestKinds: ['claim', 'replace'],
        approvalFlowHint: '直属上级 -> IT 管理员',
        fields: [{ customId: 'asset_code', label: '资产编号', widgetType: 'input', required: true, sourceField: 'assetCode' }],
        defaultFieldMapping: { asset_code: 'assetCode' },
      },
    ])
    vi.mocked(assetApi.listBindings).mockResolvedValue([])
    vi.mocked(assetApi.listApprovalRules).mockResolvedValue([])

    await renderWithQuery(<AssetSettingsPage />)
    expect(container.textContent).toContain('T1 · IT 设备领用')
  })
})
