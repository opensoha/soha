/** @vitest-environment jsdom */

import { afterEach, describe, expect, it, vi } from 'vitest'
import { assetApi } from './api'

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

describe('assetApi envelope integration', () => {
  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('preserves items from listDiscoveryPool and listAnomalies instead of losing them to normalizeResponseBody', async () => {
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(
        jsonResponse({
          items: [
            {
              deviceId: 'endpoint-mac-1',
              deviceName: 'MacBook Pro',
              platform: 'darwin',
              displayCount: 1,
              dummySerialFiltered: false,
              matchStatus: 'unmanaged',
            },
          ],
        }),
      )
      .mockResolvedValueOnce(
        jsonResponse({
          items: [
            {
              kind: 'unmanaged_device',
              severity: 'warning',
              summary: '在网终端 MacBook Pro 未登记到资产台账',
              deviceId: 'endpoint-mac-1',
            },
          ],
        }),
      )

    const pool = await assetApi.listDiscoveryPool()
    const anomalies = await assetApi.listAnomalies()

    expect(pool).toHaveLength(1)
    expect(pool[0].deviceId).toBe('endpoint-mac-1')
    expect(anomalies).toHaveLength(1)
    expect(anomalies[0].kind).toBe('unmanaged_device')
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })

  it('preserves pagination metadata for listAssets and uses contractKind for listContracts', async () => {
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(
        jsonResponse({
          items: [{ id: 'a-1', assetCode: 'SOHA-1', name: 'MBP' }],
          total: 42,
          page: 2,
          pageSize: 20,
        }),
      )
      .mockResolvedValueOnce(
        jsonResponse({
          items: [{ id: 'ct-1', contractKind: 'lease', title: 'Lease A' }],
        }),
      )

    const assets = await assetApi.listAssets({ page: 2, pageSize: 20 })
    const contracts = await assetApi.listContracts('lease')

    expect(assets.items).toHaveLength(1)
    expect(assets.total).toBe(42)
    expect(assets.page).toBe(2)
    expect(assets.pageSize).toBe(20)
    expect(contracts).toHaveLength(1)
    expect(String(fetchMock.mock.calls[1]?.[0])).toContain('/asset-contracts?contractKind=lease')
  })

  it('aligns overview, getImpact, audit mutations, and portal my-assets with Go handler contracts', async () => {
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(
        jsonResponse({
          data: {
            totalAssets: 5,
            totalPurchaseValueCents: 100000,
            totalEstimatedNetValueCents: 80000,
            idleLeaseMonthlyWasteCents: 2000,
            financialRedacted: false,
          },
        }),
      )
      .mockResolvedValueOnce(
        jsonResponse({
          data: {
            nodes: [{ domain: 'network_device', id: 'dev-1', name: 'mac-01', relation: 'anchored' }],
          },
        }),
      )
      .mockResolvedValueOnce(jsonResponse({ data: { id: 'ai-1', resultStatus: 'matched' } }))
      .mockResolvedValueOnce(jsonResponse({ items: [{ id: 'ai-1' }, { id: 'ai-2' }] }))
      .mockResolvedValueOnce(
        jsonResponse({ data: { matchedCount: 3, surplusEpcs: ['EPC-1', 'EPC-2'] } }),
      )
      .mockResolvedValueOnce(jsonResponse({ data: { id: 'ai-1', resultStatus: 'missing' } }))
      .mockResolvedValueOnce(
        jsonResponse({
          data: {
            heldAssets: [],
            pendingSignoffs: [],
            pendingAudits: [{ id: 'pa-1' }],
            recentRequests: [],
          },
        }),
      )

    const ov = await assetApi.overview()
    expect(ov.totalPurchaseCents).toBe(100000)
    expect(ov.totalNetValueCents).toBe(80000)
    expect(ov.monthlyLeaseCents).toBe(2000)

    const impact = await assetApi.getImpact('a-1')
    expect(impact).toEqual([
      { domain: 'network_device', id: 'dev-1', label: 'mac-01', relation: 'anchored' },
    ])

    await assetApi.verifyAuditQr('aud-1', { qrCode: 'QR-99' })
    expect(JSON.parse(String(fetchMock.mock.calls[2]?.[1]?.body))).toEqual({ code: 'QR-99' })

    const room = await assetApi.verifyAuditRoom('aud-1', { locationQrCode: 'LOC-1' })
    expect(room).toEqual({ matchedCount: 2 })

    const rfid = await assetApi.importAuditRfid('aud-1', ['EPC-1'])
    expect(rfid).toEqual({ matchedCount: 3, surplusCount: 2 })

    await assetApi.resolveAuditItem('aud-1', {
      auditItemId: 'ai-1',
      resultStatus: 'missing',
      note: 'not found',
    })
    expect(JSON.parse(String(fetchMock.mock.calls[5]?.[1]?.body))).toEqual({
      itemId: 'ai-1',
      resultStatus: 'missing',
      resolutionNote: 'not found',
    })

    const portal = await assetApi.getMyPortalAssets()
    expect(portal.pendingAuditItems).toHaveLength(1)
  })
})
