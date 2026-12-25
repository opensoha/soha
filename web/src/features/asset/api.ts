import { api } from '@/services/api-client'
import type {
  AssetAnomaly,
  AssetAudit,
  AssetAuditItem,
  AssetCategory,
  AssetContract,
  AssetEvent,
  AssetIdentifier,
  AssetImpactNode,
  AssetItem,
  AssetLocation,
  AssetOverviewStats,
  AssetRequest,
  AssetRuntimeLink,
  CollaborationApprovalRule,
  CollaborationBinding,
  CollaborationProviderInfo,
  ConsumableLedgerEntry,
  ConsumableStock,
  DiscoveryPoolItem,
  FeishuTemplateSpec,
  LeaseWasteReport,
  PortalMyAssets,
  TemplateVerificationResult,
} from './types'

const enc = (v: string) => encodeURIComponent(v)

function qs(params: Record<string, unknown>) {
  const sp = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== null && String(v).trim() !== '') sp.set(k, String(v))
  }
  const str = sp.toString()
  return str ? `?${str}` : ''
}

export interface AssetListResponse {
  items: AssetItem[]
  total: number
  page: number
  pageSize: number
}

interface RawAssetOverviewStats extends Partial<AssetOverviewStats> {
  totalPurchaseValueCents?: number | null
  totalEstimatedNetValueCents?: number | null
  idleLeaseMonthlyWasteCents?: number | null
}

interface RawPortalMyAssets extends Partial<PortalMyAssets> {
  pendingAudits?: AssetAuditItem[]
}

export const assetApi = {
  overview: () =>
    api.get<{ data: RawAssetOverviewStats }>('/assets/overview').then((r) => {
      const d = r.data ?? {}
      return {
        totalAssets: d.totalAssets ?? 0,
        inStockCount: d.inStockCount ?? 0,
        assignedCount: d.assignedCount ?? 0,
        borrowedCount: d.borrowedCount ?? 0,
        idleCount: d.idleCount ?? 0,
        inRepairCount: d.inRepairCount ?? 0,
        pendingRequestCount: d.pendingRequestCount ?? 0,
        pendingSignoffCount: d.pendingSignoffCount ?? 0,
        overdueBorrowCount: d.overdueBorrowCount ?? 0,
        expiringLeaseCount: d.expiringLeaseCount ?? 0,
        expiringWarrantyCount: d.expiringWarrantyCount ?? 0,
        openAuditCount: d.openAuditCount ?? 0,
        totalPurchaseCents: d.totalPurchaseCents ?? d.totalPurchaseValueCents ?? null,
        totalNetValueCents: d.totalNetValueCents ?? d.totalEstimatedNetValueCents ?? null,
        monthlyLeaseCents: d.monthlyLeaseCents ?? d.idleLeaseMonthlyWasteCents ?? null,
        financialRedacted: Boolean(d.financialRedacted),
        byOwnership: d.byOwnership ?? [],
        byUsage: d.byUsage ?? [],
      } satisfies AssetOverviewStats
    }),
  listAssets: (params: Record<string, unknown> = {}) =>
    api.getEnvelope<AssetListResponse>(`/assets${qs(params)}`).then((r) => ({
      items: r.items ?? [],
      total: r.total ?? 0,
      page: r.page ?? 1,
      pageSize: r.pageSize ?? 25,
    })),
  getAsset: (assetId: string) =>
    api.get<{ data: AssetItem }>(`/assets/${enc(assetId)}`).then((r) => r.data),
  createAsset: (body: Partial<AssetItem> & { serialNumber?: string }) =>
    api.post<{ data: AssetItem }>('/assets', body).then((r) => r.data),
  updateAsset: (assetId: string, body: Partial<AssetItem>) =>
    api.patch<{ data: AssetItem }>(`/assets/${enc(assetId)}`, body).then((r) => r.data),
  archiveAsset: (assetId: string) => api.delete<void>(`/assets/${enc(assetId)}`),
  listEvents: (assetId: string) =>
    api
      .getEnvelope<{ items: AssetEvent[] }>(`/assets/${enc(assetId)}/events`)
      .then((r) => r.items ?? []),
  getImpact: (assetId: string) =>
    api
      .get<{
        data: {
          nodes?: Array<{
            domain: string
            id: string
            name?: string
            label?: string
            relation?: string
          }>
        }
      }>(`/assets/${enc(assetId)}/impact`)
      .then((r) =>
        (r.data?.nodes ?? []).map(
          (n) =>
            ({
              domain: n.domain,
              id: n.id,
              label: n.label || n.name || n.id,
              relation: n.relation || 'anchored',
            }) satisfies AssetImpactNode,
        ),
      ),
  listIdentifiers: (assetId: string) =>
    api
      .getEnvelope<{ items: AssetIdentifier[] }>(`/assets/${enc(assetId)}/identifiers`)
      .then((r) => r.items ?? []),
  bindIdentifier: (assetId: string, body: { kind: string; value: string; printedCode?: string }) =>
    api
      .post<{ data: AssetIdentifier }>(`/assets/${enc(assetId)}/identifiers`, body)
      .then((r) => r.data),
  listRuntimeLinks: (assetId: string) =>
    api
      .getEnvelope<{ items: AssetRuntimeLink[] }>(`/assets/${enc(assetId)}/runtime-links`)
      .then((r) => r.items ?? []),
  isolateEndpoint: (assetId: string, reason: string) =>
    api
      .post<{ data: { assetId: string; isolatedDevices: number } }>(
        `/assets/${enc(assetId)}/isolate`,
        { reason },
      )
      .then((r) => r.data),
  listDiscoveryPool: () =>
    api
      .getEnvelope<{ items: DiscoveryPoolItem[] }>('/assets/discovery-pool')
      .then((r) => r.items ?? []),
  adoptDiscoveryDevice: (
    deviceId: string,
    body: { name?: string; categoryId: string; ownershipType: string },
  ) =>
    api
      .post<{ data: AssetItem }>(`/assets/discovery-pool/${enc(deviceId)}/adopt`, body)
      .then((r) => r.data),
  listAnomalies: () =>
    api.getEnvelope<{ items: AssetAnomaly[] }>('/assets/anomalies').then((r) => r.items ?? []),

  listCategories: () =>
    api.getEnvelope<{ items: AssetCategory[] }>('/asset-categories').then((r) => r.items ?? []),
  createCategory: (body: Partial<AssetCategory>) =>
    api.post<{ data: AssetCategory }>('/asset-categories', body).then((r) => r.data),
  listLocations: () =>
    api.getEnvelope<{ items: AssetLocation[] }>('/asset-locations').then((r) => r.items ?? []),
  createLocation: (body: Partial<AssetLocation>) =>
    api.post<{ data: AssetLocation }>('/asset-locations', body).then((r) => r.data),
  getLocationByQr: (qrCode: string) =>
    api
      .getEnvelope<{ location?: AssetLocation; data?: AssetLocation }>(
        `/asset-locations/by-qr/${enc(qrCode)}`,
      )
      .then((r) => r.location ?? r.data!),

  listIdentifierStock: () =>
    api
      .getEnvelope<{ items: AssetIdentifier[] }>('/asset-identifiers/stock')
      .then((r) => r.items ?? []),
  importIdentifierStock: (body: {
    batchId: string
    items: Array<{ kind: string; value: string; printedCode?: string }>
  }) =>
    api
      .post<{ data: { created: number; skipped: number } }>('/asset-identifiers/import-stock', body)
      .then((r) => r.data),
  voidIdentifier: (identifierId: string, reason: string) =>
    api
      .post<{ data: AssetIdentifier }>(`/asset-identifiers/${enc(identifierId)}/void`, { reason })
      .then((r) => r.data),

  listConsumableStocks: () =>
    api
      .getEnvelope<{ items: ConsumableStock[] }>('/asset-consumables/stocks')
      .then((r) => r.items ?? []),
  createConsumableStock: (body: Partial<ConsumableStock>) =>
    api.post<{ data: ConsumableStock }>('/asset-consumables/stocks', body).then((r) => r.data),
  moveConsumableStock: (
    stockId: string,
    body: { movementType: string; delta: number; recipientUserId?: string; reason?: string },
  ) =>
    api
      .post<{ data: ConsumableStock }>(`/asset-consumables/stocks/${enc(stockId)}/move`, body)
      .then((r) => r.data),
  listConsumableLedger: (stockId: string) =>
    api
      .getEnvelope<{ items: ConsumableLedgerEntry[] }>(
        `/asset-consumables/stocks/${enc(stockId)}/ledger`,
      )
      .then((r) => r.items ?? []),

  listRequests: (params: Record<string, unknown> = {}) =>
    api
      .getEnvelope<{ items: AssetRequest[] }>(`/asset-requests${qs(params)}`)
      .then((r) => r.items ?? []),
  getRequest: (requestId: string) =>
    api.get<{ data: AssetRequest }>(`/asset-requests/${enc(requestId)}`).then((r) => r.data),
  createRequest: (body: Record<string, unknown>) =>
    api.post<{ data: AssetRequest }>('/asset-requests', body).then((r) => r.data),
  submitRequest: (requestId: string) =>
    api.post<{ data: AssetRequest }>(`/asset-requests/${enc(requestId)}/submit`).then((r) => r.data),
  approveRequest: (
    requestId: string,
    body: { decision: 'approve' | 'reject'; comment?: string },
  ) =>
    api
      .post<{ data: AssetRequest }>(`/asset-requests/${enc(requestId)}/approve`, body)
      .then((r) => r.data),
  fulfillRequest: (
    requestId: string,
    body: {
      newAssetId?: string
      oldAssetId?: string
      oldAssetNextStatus?: string
      accessoriesSpec?: string[]
    },
  ) =>
    api
      .post<{ data: AssetRequest }>(`/asset-requests/${enc(requestId)}/fulfill`, body)
      .then((r) => r.data),
  signoffRequest: (
    requestId: string,
    body: {
      token: string
      signaturePngBase64: string
      accessoriesChecked?: string[]
      conditionNote?: string
    },
  ) =>
    api
      .post<{ data: AssetRequest }>(`/asset-requests/${enc(requestId)}/signoff`, body)
      .then((r) => r.data),
  cancelRequest: (requestId: string, reason?: string) =>
    api
      .post<{ data: AssetRequest }>(`/asset-requests/${enc(requestId)}/cancel`, { reason })
      .then((r) => r.data),
  syncRequestApproval: (requestId: string) =>
    api
      .post<{ data: AssetRequest }>(`/asset-requests/${enc(requestId)}/sync-approval`)
      .then((r) => r.data),
  resendSignoff: (requestId: string) =>
    api
      .post<{ data: AssetRequest }>(`/asset-requests/${enc(requestId)}/resend-signoff`)
      .then((r) => r.data),
  receiptPdfUrl: (requestId: string) => `/api/v1/asset-requests/${enc(requestId)}/receipt.pdf`,
  downloadReceiptPdf: async (requestId: string) => {
    const blob = await api.getBlob(`/asset-requests/${enc(requestId)}/receipt.pdf`)
    const url = URL.createObjectURL(blob)
    try {
      const link = document.createElement('a')
      link.href = url
      link.download = `asset-receipt-${requestId}.pdf`
      document.body.appendChild(link)
      link.click()
      link.remove()
    } finally {
      URL.revokeObjectURL(url)
    }
  },

  listAudits: () =>
    api.getEnvelope<{ items: AssetAudit[] }>('/asset-audits').then((r) => r.items ?? []),
  getAudit: (auditId: string) =>
    api.get<{ data: AssetAudit }>(`/asset-audits/${enc(auditId)}`).then((r) => r.data),
  createAudit: (body: { title: string; enabledTracks: string[]; onlineWindowDays?: number }) =>
    api.post<{ data: AssetAudit }>('/asset-audits', body).then((r) => r.data),
  startAudit: (auditId: string) =>
    api.post<{ data: AssetAudit }>(`/asset-audits/${enc(auditId)}/start`).then((r) => r.data),
  listAuditItems: (auditId: string, params: Record<string, unknown> = {}) =>
    api
      .getEnvelope<{ items: AssetAuditItem[] }>(`/asset-audits/${enc(auditId)}/items${qs(params)}`)
      .then((r) => r.items ?? []),
  verifyAuditQr: (auditId: string, body: { qrCode: string; note?: string }) =>
    api
      .post<{ data: AssetAuditItem }>(`/asset-audits/${enc(auditId)}/verify-qr`, {
        code: body.qrCode,
      })
      .then((r) => r.data),
  verifyAuditRoom: (auditId: string, body: { locationQrCode: string; note?: string }) =>
    api
      .post<{ data?: AssetAuditItem[]; items?: AssetAuditItem[] }>(
        `/asset-audits/${enc(auditId)}/verify-room`,
        { locationQrCode: body.locationQrCode },
      )
      .then((r) => ({ matchedCount: (r.data ?? r.items ?? []).length })),
  importAuditRfid: (auditId: string, epcs: string[]) =>
    api
      .post<{
        data: { matchedCount?: number; surplusCount?: number; surplusEpcs?: string[] }
      }>(`/asset-audits/${enc(auditId)}/import-rfid`, { epcs })
      .then((r) => ({
        matchedCount: r.data?.matchedCount ?? 0,
        surplusCount: r.data?.surplusCount ?? (r.data?.surplusEpcs?.length ?? 0),
      })),
  resolveAuditItem: (
    auditId: string,
    body: { auditItemId: string; resultStatus: string; note?: string },
  ) =>
    api
      .post<{ data: AssetAuditItem }>(`/asset-audits/${enc(auditId)}/resolve`, {
        itemId: body.auditItemId,
        resultStatus: body.resultStatus,
        resolutionNote: body.note,
      })
      .then((r) => r.data),
  completeAudit: (auditId: string) =>
    api.post<{ data: AssetAudit }>(`/asset-audits/${enc(auditId)}/complete`).then((r) => r.data),

  listContracts: (kind?: string) =>
    api
      .getEnvelope<{ items: AssetContract[] }>(`/asset-contracts${qs({ contractKind: kind })}`)
      .then((r) => r.items ?? []),
  createContract: (body: Partial<AssetContract>) =>
    api.post<{ data: AssetContract }>('/asset-contracts', body).then((r) => r.data),
  leaseWasteReport: (offlineDays = 30) =>
    api
      .get<{ data: LeaseWasteReport }>(
        `/asset-contracts/lease-waste-report${qs({ offlineDays })}`,
      )
      .then((r) => r.data),

  listProviders: () =>
    api
      .getEnvelope<{ items: CollaborationProviderInfo[] }>('/collaboration/providers')
      .then((r) => r.items ?? []),
  listFeishuTemplates: () =>
    api
      .getEnvelope<{ items: FeishuTemplateSpec[] }>('/collaboration/feishu-templates')
      .then((r) => r.items ?? []),
  listBindings: () =>
    api
      .getEnvelope<{ items: CollaborationBinding[] }>('/collaboration/bindings')
      .then((r) => r.items ?? []),
  createBinding: (body: Partial<CollaborationBinding>) =>
    api.post<{ data: CollaborationBinding }>('/collaboration/bindings', body).then((r) => r.data),
  deleteBinding: (bindingId: string) =>
    api.delete<void>(`/collaboration/bindings/${enc(bindingId)}`),
  checkBindingHealth: (bindingId: string) =>
    api
      .post<{ data: { healthy: boolean; message: string } }>(
        `/collaboration/bindings/${enc(bindingId)}/health`,
      )
      .then((r) => r.data),
  verifyTemplate: (
    bindingId: string,
    body: { templateCode: string; fieldMapping: Record<string, string> },
  ) =>
    api
      .post<{ data: TemplateVerificationResult }>(
        `/collaboration/bindings/${enc(bindingId)}/verify-template`,
        body,
      )
      .then((r) => r.data),
  listApprovalRules: () =>
    api
      .getEnvelope<{ items: CollaborationApprovalRule[] }>('/collaboration/asset-approval-rules')
      .then((r) => r.items ?? []),
  upsertApprovalRule: (body: CollaborationApprovalRule) =>
    api
      .put<{ data: CollaborationApprovalRule }>('/collaboration/asset-approval-rules', body)
      .then((r) => r.data),

  getMyPortalAssets: () =>
    api.get<{ data: RawPortalMyAssets }>('/portal/my-assets').then((r) => {
      const d = r.data ?? {}
      return {
        heldAssets: d.heldAssets ?? [],
        pendingSignoffs: d.pendingSignoffs ?? [],
        pendingAuditItems: d.pendingAuditItems ?? d.pendingAudits ?? [],
        recentRequests: d.recentRequests ?? [],
      } satisfies PortalMyAssets
    }),
  scanMyAsset: (code: string) =>
    api
      .get<{ data: AssetItem }>(`/portal/my-assets/scan${qs({ code })}`)
      .then((r) => r.data),
  selfConfirmAuditItem: (body: { auditItemId: string; resultStatus: string; note?: string }) =>
    api
      .post<{ data: AssetAuditItem }>('/portal/my-assets/self-confirm', body)
      .then((r) => r.data),
  createMyPortalRequest: (body: { requestKind: string; oldAssetId?: string; reason?: string }) =>
    api.post<{ data: AssetRequest }>('/portal/my-assets/requests', body).then((r) => r.data),
}
