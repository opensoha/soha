/** @vitest-environment jsdom */

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { AssetAuditsPage } from './audits-page'
import { AssetConsumablesPage } from './consumables-page'
import { AssetContractsPage } from './contracts-page'
import { AssetDiscoveryPage } from './discovery-page'
import { FixedAssetsPage } from './fixed-assets-page'
import { AssetLabelsPage } from './labels-page'
import { AssetLeaseWastePage } from './lease-waste-page'
import { AssetMasterDataPage } from './master-data-page'
import { AssetOverviewPage } from './overview-page'
import { AssetRequestsPage } from './requests-page'
import { AssetSettingsPage } from './settings-page'
import { formatMoneyCents } from './types'
import { assetApi } from './api'

vi.mock('./api', () => ({
  assetApi: {
    overview: vi.fn(),
    listAnomalies: vi.fn(),
    listAssets: vi.fn(),
    listConsumableStocks: vi.fn(),
    listDiscoveryPool: vi.fn(),
    listRequests: vi.fn(),
    listAudits: vi.fn(),
    listAuditItems: vi.fn(),
    listContracts: vi.fn(),
    leaseWasteReport: vi.fn(),
    listCategories: vi.fn(),
    listLocations: vi.fn(),
    listIdentifierStock: vi.fn(),
    listProviders: vi.fn(),
    listFeishuTemplates: vi.fn(),
    listBindings: vi.fn(),
    listApprovalRules: vi.fn(),
    receiptPdfUrl: (id: string) => `/api/v1/assets/requests/${id}/receipt.pdf`,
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
  vi.mocked(assetApi.listCategories).mockResolvedValue([])
  vi.mocked(assetApi.listLocations).mockResolvedValue([])
  vi.mocked(assetApi.listAnomalies).mockResolvedValue([])
  vi.mocked(assetApi.listAssets).mockResolvedValue({ items: [], total: 0, page: 1, pageSize: 100 })
  vi.mocked(assetApi.listConsumableStocks).mockResolvedValue([])
  vi.mocked(assetApi.listDiscoveryPool).mockResolvedValue([])
  vi.mocked(assetApi.listIdentifierStock).mockResolvedValue([])
  vi.mocked(assetApi.listProviders).mockResolvedValue([])
  vi.mocked(assetApi.listFeishuTemplates).mockResolvedValue([])
  vi.mocked(assetApi.listBindings).mockResolvedValue([])
  vi.mocked(assetApi.listApprovalRules).mockResolvedValue([])
  container = document.createElement('div')
  document.body.appendChild(container)
  root = createRoot(container)
})

afterEach(() => {
  act(() => root.unmount())
  container.remove()
})

async function renderWithQuery(ui: React.ReactElement, initialEntries?: string[]) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  await act(async () => {
    root.render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={initialEntries}>{ui}</MemoryRouter>
      </QueryClientProvider>,
    )
  })
  await act(async () => {
    await new Promise((r) => setTimeout(r, 30))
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

    await renderWithQuery(<AssetOverviewPage />)
    expect(container.textContent).toContain('42')
    expect((container.textContent ?? '').split('—').length - 1).toBeGreaterThanOrEqual(3)
    expect(container.querySelector('.soha-overview-hero-shell')).not.toBeNull()
  })

  it('renders fixed assets page with unified toolbar, localized labels, and no 5-tab bar', async () => {
    vi.mocked(assetApi.listAssets).mockResolvedValue({
      items: [
        {
          id: 'a-1',
          assetCode: 'SOHA-IT-0001',
          name: 'MacBook Pro 14',
          categoryId: 'cat-1',
          trackingMode: 'serialized',
          auditTrack: 'terminal_online',
          ownershipType: 'owned',
          usageStatus: 'assigned',
          healthStatus: 'healthy',
          lifecycleStatus: 'active',
          brand: 'Apple',
          model: 'MacBook Pro',
          specSummary: 'M4',
          currency: 'CNY',
          notes: '',
          version: 1,
          financialRedacted: false,
          createdAt: '2026-12-01T00:00:00Z',
          updatedAt: '2026-12-01T00:00:00Z',
        },
      ],
      total: 1,
      page: 1,
      pageSize: 100,
    })

    await renderWithQuery(<FixedAssetsPage />)
    expect(container.querySelector('.soha-workbench-toolbar')).not.toBeNull()
    expect(container.querySelector('.soha-table-row-action-menu')).not.toBeNull()
    expect(container.querySelector('.ant-segmented')).toBeNull()
    expect(container.textContent).toContain('自有')
    expect(container.textContent).toContain('领用中')
    expect(container.textContent).not.toContain('assigned')
  })

  it('renders dedicated consumables and discovery pool pages', async () => {
    vi.mocked(assetApi.listConsumableStocks).mockResolvedValue([
      {
        id: 'cs-1',
        assetId: 'a-c1',
        assetName: 'A4 打印纸',
        warehouseLocationId: 'loc-1',
        warehouseName: '3F 仓库',
        quantity: 2,
        safetyStock: 5,
        unit: '箱',
        lowStock: true,
        updatedAt: '2026-12-01T00:00:00Z',
      },
    ])
    await renderWithQuery(<AssetConsumablesPage />)
    expect(container.textContent).toContain('A4 打印纸')
    expect(container.querySelector('.soha-table-row-action-menu')).not.toBeNull()

    vi.mocked(assetApi.listDiscoveryPool).mockResolvedValue([
      {
        deviceId: 'dev-1',
        deviceName: 'MacBook-Pro.local',
        platform: 'darwin',
        serialNumber: 'D64T29CWC0',
        displayCount: 1,
        dummySerialFiltered: false,
        matchStatus: 'unmanaged',
      },
    ])
    vi.mocked(assetApi.listAnomalies).mockResolvedValue([
      {
        kind: 'disposed_reappeared',
        severity: 'critical',
        summary: '已报废设备重新出现',
      },
    ])
    await renderWithQuery(<AssetDiscoveryPage />)
    expect(container.textContent).toContain('MacBook-Pro.local')
    expect(container.textContent).toContain('高风险')
  })

  it('renders requests and audits pages with localized labels and action menus', async () => {
    vi.mocked(assetApi.listRequests).mockResolvedValue([
      {
        id: 'req-1',
        requestNo: 'AR-2026-001',
        requestKind: 'claim',
        status: 'pending_approval',
        requesterUserId: 'u-1',
        approvalMode: 'soha_native',
        approvalStatus: 'pending',
        version: 1,
        createdAt: '2026-12-01T00:00:00Z',
        updatedAt: '2026-12-01T00:00:00Z',
      },
    ])

    await renderWithQuery(<AssetRequestsPage />)
    expect(container.querySelector('.soha-workbench-toolbar')).not.toBeNull()
    expect(container.querySelector('.soha-table-row-action-menu')).not.toBeNull()
    expect(container.textContent).toContain('待审批')
    expect(container.textContent).toContain('Soha 内置审批')

    vi.mocked(assetApi.listAudits).mockResolvedValue([
      {
        id: 'aud-1',
        auditNo: 'AU-2026-Q4',
        title: '2026 Q4 全员盘点',
        status: 'running',
        enabledTracks: ['terminal_online', 'im_self'],
        onlineWindowDays: 14,
        createdBy: 'admin',
        createdAt: '2026-12-01T00:00:00Z',
      },
    ])
    vi.mocked(assetApi.listAuditItems).mockResolvedValue([])

    await renderWithQuery(<AssetAuditsPage />)
    expect(container.textContent).toContain('进行中')
    expect(container.textContent).toContain('终端在线')
    expect(container.textContent).toContain('员工自盘')
    expect(container.textContent).not.toContain('terminal_online')
  })

  it('renders split contracts and lease waste pages', async () => {
    vi.mocked(assetApi.listContracts).mockResolvedValue([
      {
        id: 'ct-1',
        contractNo: 'CT-2026-001',
        contractKind: 'lease',
        title: 'MacBook 租赁框架合同',
        vendorName: '示例租赁',
        billingCycle: 'monthly',
        currency: 'CNY',
        autoRenew: false,
        remindDaysBefore: 30,
        status: 'active',
        financialRedacted: false,
      },
    ])

    await renderWithQuery(<AssetContractsPage />)
    expect(container.querySelector('.soha-workbench-toolbar')).not.toBeNull()
    expect(container.querySelector('.ant-segmented')).toBeNull()
    expect(container.textContent).toContain('租赁合同')
    expect(container.textContent).toContain('履行中')

    vi.mocked(assetApi.leaseWasteReport).mockResolvedValue({
      offlineThresholdDays: 30,
      totalLeasedAssets: 10,
      wastedAssetCount: 2,
      monthlyWasteCents: 40000,
      annualizedWasteCents: 480000,
      financialRedacted: false,
      items: [],
    })
    await renderWithQuery(<AssetLeaseWastePage />)
    expect(container.textContent).toContain('租入设备总数')
    expect(container.textContent).toContain('400.00')
  })

  it('renders split master data, labels, and collaboration settings pages', async () => {
    await renderWithQuery(<AssetMasterDataPage />)
    expect(container.textContent).toContain('资产分类')
    expect(container.textContent).toContain('位置与房间码')

    await renderWithQuery(<AssetLabelsPage />)
    expect(container.textContent).toContain('导入标签库')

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

    await renderWithQuery(<AssetSettingsPage />)
    expect(container.querySelector('.soha-workbench-toolbar')).not.toBeNull()
    expect(container.textContent).toContain('T1 · IT 设备领用')
    expect(container.textContent).not.toContain('预编码标签库')
  })
})
