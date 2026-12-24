/** @vitest-environment jsdom */

import { App } from 'antd'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { MobileAssetAuditPage } from './audit-page'
import { MobileAssetSignoffPage } from './signoff-page'
import { assetApi } from '@/features/asset/api'

vi.mock('@/features/asset/api', () => ({
  assetApi: {
    getRequest: vi.fn(),
    signoffRequest: vi.fn(),
    listAuditItems: vi.fn(),
    selfConfirmAuditItem: vi.fn(),
    receiptPdfUrl: (id: string) => `/api/v1/asset-requests/${id}/receipt.pdf`,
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
  HTMLCanvasElement.prototype.toDataURL = vi.fn(() => 'data:image/png;base64,ZmFrZQ==')
  HTMLCanvasElement.prototype.getContext = vi.fn(() => ({
    fillStyle: '',
    strokeStyle: '',
    lineWidth: 0,
    lineCap: 'round',
    fillRect: vi.fn(),
    beginPath: vi.fn(),
    moveTo: vi.fn(),
    lineTo: vi.fn(),
    stroke: vi.fn(),
  })) as unknown as typeof HTMLCanvasElement.prototype.getContext
  container = document.createElement('div')
  document.body.appendChild(container)
  root = createRoot(container)
})

afterEach(() => {
  act(() => root.unmount())
  container.remove()
})

async function renderRoute(ui: React.ReactElement, path: string, initialEntry: string) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  await act(async () => {
    root.render(
      <QueryClientProvider client={qc}>
        <App>
          <MemoryRouter initialEntries={[initialEntry]}>
            <Routes>
              <Route path={path} element={ui} />
            </Routes>
          </MemoryRouter>
        </App>
      </QueryClientProvider>,
    )
  })
  await act(async () => {
    await new Promise((r) => setTimeout(r, 20))
  })
}

describe('mobile asset H5 pages', () => {
  it('submits handwritten signature on signoff page', async () => {
    vi.mocked(assetApi.getRequest).mockResolvedValue({
      id: 'req-1',
      requestNo: 'AR-2026-001',
      requestKind: 'replace',
      status: 'pending_signoff',
      requesterUserId: 'alice',
      targetUserId: 'alice',
      approvalMode: 'soha_native',
      approvalStatus: 'approved',
      accessoriesSpec: ['charger'],
      version: 2,
      createdAt: '2026-12-19T00:00:00Z',
      updatedAt: '2026-12-19T00:00:00Z',
    })
    vi.mocked(assetApi.signoffRequest).mockResolvedValue({
      id: 'req-1',
      requestNo: 'AR-2026-001',
      requestKind: 'replace',
      status: 'completed',
      requesterUserId: 'alice',
      targetUserId: 'alice',
      approvalMode: 'soha_native',
      approvalStatus: 'approved',
      version: 3,
      createdAt: '2026-12-19T00:00:00Z',
      updatedAt: '2026-12-19T00:00:00Z',
    })

    await renderRoute(<MobileAssetSignoffPage />, '/m/assets/signoff/:requestId', '/m/assets/signoff/req-1?token=tok-123')
    expect(container.textContent).toContain('AR-2026-001')

    const btn = Array.from(container.querySelectorAll('button')).find((b) => b.textContent?.includes('确认本人签收'))
    expect(btn).toBeTruthy()
    expect(btn!.disabled).toBe(true)

    const canvas = container.querySelector('[data-testid="signature-canvas"]') as HTMLCanvasElement
    expect(canvas).toBeTruthy()
    await act(async () => {
      canvas.dispatchEvent(new Event('pointerdown', { bubbles: true }))
      canvas.dispatchEvent(new Event('pointermove', { bubbles: true }))
      canvas.dispatchEvent(new Event('pointerup', { bubbles: true }))
    })
    expect(btn!.disabled).toBe(false)

    await act(async () => {
      btn!.click()
      await new Promise((r) => setTimeout(r, 20))
    })
    expect(assetApi.signoffRequest).toHaveBeenCalledWith('req-1', expect.objectContaining({
      token: 'tok-123',
      signaturePngBase64: 'ZmFrZQ==',
    }))
  })

  it('accepts ?t= query fallback token on signoff page', async () => {
    vi.mocked(assetApi.getRequest).mockResolvedValue({
      id: 'req-2',
      requestNo: 'AR-2026-002',
      requestKind: 'issue',
      status: 'pending_signoff',
      requesterUserId: 'bob',
      targetUserId: 'bob',
      approvalMode: 'soha_native',
      approvalStatus: 'approved',
      version: 1,
      createdAt: '2026-12-19T00:00:00Z',
      updatedAt: '2026-12-19T00:00:00Z',
    })
    await renderRoute(<MobileAssetSignoffPage />, '/m/assets/signoff/:requestId', '/m/assets/signoff/req-2?t=short-tok')
    expect(container.querySelector('input[placeholder="输入签收凭证 Token"]')).toBeNull()
  })

  it('allows employee self-confirm on mobile audit page', async () => {
    vi.mocked(assetApi.listAuditItems).mockResolvedValue([
      {
        id: 'ai-1',
        auditId: 'au-1',
        assetCode: 'SOHA-001',
        assetName: 'MacBook Pro',
        auditTrack: 'im_self',
        resultStatus: 'pending',
      },
    ])
    vi.mocked(assetApi.selfConfirmAuditItem).mockResolvedValue({
      id: 'ai-1',
      auditId: 'au-1',
      assetCode: 'SOHA-001',
      assetName: 'MacBook Pro',
      auditTrack: 'im_self',
      resultStatus: 'matched',
    })

    await renderRoute(<MobileAssetAuditPage />, '/m/assets/audit/:auditId', '/m/assets/audit/au-1')
    expect(container.textContent).toContain('SOHA-001')

    const btn = Array.from(container.querySelectorAll('button')).find((b) => b.textContent?.includes('确认在手'))
    expect(btn).toBeTruthy()
    await act(async () => {
      btn!.click()
      await new Promise((r) => setTimeout(r, 20))
    })
    expect(assetApi.selfConfirmAuditItem).toHaveBeenCalledWith(
      expect.objectContaining({
        auditItemId: 'ai-1',
        resultStatus: 'matched',
      }),
      expect.anything(),
    )
  })
})
