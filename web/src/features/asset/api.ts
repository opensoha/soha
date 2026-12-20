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

export const assetApi = {
  overview: () => api.get<{ data: AssetOverviewStats }>('/assets/overview').then((r) => r.data),
  listAssets: (params: Record<string, unknown> = {}) =>
    api.get<AssetListResponse>(`/assets${qs(params)}`),
  getAsset: (assetId: string) =>
    api.get<{ data: AssetItem }>(`/assets/${enc(assetId)}`).then((r) => r.data),
  createAsset: (body: Partial<AssetItem> & { serialNumber?: string }) =>
    api.post<{ data: AssetItem }>('/assets', body).then((r) => r.data),
  updateAsset: (assetId: string, body: Partial<AssetItem>) =>
    api.patch<{ data: AssetItem }>(`/assets/${enc(assetId)}`, body).then((r) => r.data),
  archiveAsset: (assetId: string) => api.delete<void>(`/assets/${enc(assetId)}`),
  listEvents: (assetId: string) =>
    api.get<{ items: AssetEvent[] }>(`/assets/${enc(assetId)}/events`).then((r) => r.items ?? []),
  getImpact: (assetId: string) =>
    api.get<{ items: AssetImpactNode[] }>(`/assets/${enc(assetId)}/impact`).then((r) => r.items ?? []),
  listIdentifiers: (assetId: string) =>
    api.get<{ items: AssetIdentifier[] }>(`/assets/${enc(assetId)}/identifiers`).then((r) => r.items ?? []),
  bindIdentifier: (assetId: string, body: { kind: string; value: string; printedCode?: string }) =>
    api.post<{ data: AssetIdentifier }>(`/assets/${enc(assetId)}/identifiers`, body).then((r) => r.data),
  listRuntimeLinks: (assetId: string) =>
    api.get<{ items: AssetRuntimeLink[] }>(`/assets/${enc(assetId)}/runtime-links`).then((r) => r.items ?? []),
  isolateEndpoint: (assetId: string, reason: string) =>
    api.post<{ data: { assetId: string; isolatedDevices: number } }>(`/assets/${enc(assetId)}/isolate`, { reason }).then((r) => r.data),
  listDiscoveryPool: () =>
    api.get<{ items: DiscoveryPoolItem[] }>('/assets/discovery-pool').then((r) => r.items ?? []),
  adoptDiscoveryDevice: (deviceId: string, body: { name?: string; categoryId: string; ownershipType: string }) =>
    api.post<{ data: AssetItem }>(`/assets/discovery-pool/${enc(deviceId)}/adopt`, body).then((r) => r.data),
  listAnomalies: () =>
    api.get<{ items: AssetAnomaly[] }>('/assets/anomalies').then((r) => r.items ?? []),

  listCategories: () =>
    api.get<{ items: AssetCategory[] }>('/asset-categories').then((r) => r.items ?? []),
  createCategory: (body: Partial<AssetCategory>) =>
    api.post<{ data: AssetCategory }>('/asset-categories', body).then((r) => r.data),
  listLocations: () =>
    api.get<{ items: AssetLocation[] }>('/asset-locations').then((r) => r.items ?? []),
  createLocation: (body: Partial<AssetLocation>) =>
    api.post<{ data: AssetLocation }>('/asset-locations', body).then((r) => r.data),
  getLocationByQr: (qrCode: string) =>
    api.get<{ data: AssetLocation }>(`/asset-locations/by-qr/${enc(qrCode)}`).then((r) => r.data),

  listIdentifierStock: () =>
    api.get<{ items: AssetIdentifier[] }>('/asset-identifiers/stock').then((r) => r.items ?? []),
  importIdentifierStock: (body: { batchId: string; items: Array<{ kind: string; value: string; printedCode?: string }> }) =>
    api.post<{ data: { created: number; skipped: number } }>('/asset-identifiers/import-stock', body).then((r) => r.data),
  voidIdentifier: (identifierId: string, reason: string) =>
    api.post<{ data: AssetIdentifier }>(`/asset-identifiers/${enc(identifierId)}/void`, { reason }).then((r) => r.data),

  listConsumableStocks: () =>
    api.get<{ items: ConsumableStock[] }>('/asset-consumables/stocks').then((r) => r.items ?? []),
  createConsumableStock: (body: Partial<ConsumableStock>) =>
    api.post<{ data: ConsumableStock }>('/asset-consumables/stocks', body).then((r) => r.data),
  moveConsumableStock: (stockId: string, body: { movementType: string; delta: number; recipientUserId?: string; reason?: string }) =>
    api.post<{ data: ConsumableStock }>(`/asset-consumables/stocks/${enc(stockId)}/move`, body).then((r) => r.data),
  listConsumableLedger: (stockId: string) =>
    api.get<{ items: ConsumableLedgerEntry[] }>(`/asset-consumables/stocks/${enc(stockId)}/ledger`).then((r) => r.items ?? []),

  listRequests: (params: Record<string, unknown> = {}) =>
    api.get<{ items: AssetRequest[] }>(`/asset-requests${qs(params)}`).then((r) => r.items ?? []),
  getRequest: (requestId: string) =>
    api.get<{ data: AssetRequest }>(`/asset-requests/${enc(requestId)}`).then((r) => r.data),
  createRequest: (body: Record<string, unknown>) =>
    api.post<{ data: AssetRequest }>('/asset-requests', body).then((r) => r.data),
  submitRequest: (requestId: string) =>
    api.post<{ data: AssetRequest }>(`/asset-requests/${enc(requestId)}/submit`).then((r) => r.data),
  approveRequest: (requestId: string, body: { decision: 'approve' | 'reject'; comment?: string }) =>
    api.post<{ data: AssetRequest }>(`/asset-requests/${enc(requestId)}/approve`, body).then((r) => r.data),
  fulfillRequest: (requestId: string, body: { newAssetId?: string; oldAssetId?: string; oldAssetNextStatus?: string; accessoriesSpec?: string[] }) =>
    api.post<{ data: AssetRequest }>(`/asset-requests/${enc(requestId)}/fulfill`, body).then((r) => r.data),
  signoffRequest: (requestId: string, body: { token: string; signaturePngBase64: string; accessoriesChecked?: string[]; conditionNote?: string }) =>
    api.post<{ data: AssetRequest }>(`/asset-requests/${enc(requestId)}/signoff`, body).then((r) => r.data),
  cancelRequest: (requestId: string, reason?: string) =>
    api.post<{ data: AssetRequest }>(`/asset-requests/${enc(requestId)}/cancel`, { reason }).then((r) => r.data),
  syncRequestApproval: (requestId: string) =>
    api.post<{ data: AssetRequest }>(`/asset-requests/${enc(requestId)}/sync-approval`).then((r) => r.data),
  resendSignoff: (requestId: string) =>
    api.post<{ data: AssetRequest }>(`/asset-requests/${enc(requestId)}/resend-signoff`).then((r) => r.data),
  receiptPdfUrl: (requestId: string) => `/api/v1/asset-requests/${enc(requestId)}/receipt.pdf`,

  listAudits: () => api.get<{ items: AssetAudit[] }>('/asset-audits').then((r) => r.items ?? []),
  getAudit: (auditId: string) =>
    api.get<{ data: AssetAudit }>(`/asset-audits/${enc(auditId)}`).then((r) => r.data),
  createAudit: (body: { title: string; enabledTracks: string[]; onlineWindowDays?: number }) =>
    api.post<{ data: AssetAudit }>('/asset-audits', body).then((r) => r.data),
  startAudit: (auditId: string) =>
    api.post<{ data: AssetAudit }>(`/asset-audits/${enc(auditId)}/start`).then((r) => r.data),
  listAuditItems: (auditId: string, params: Record<string, unknown> = {}) =>
    api.get<{ items: AssetAuditItem[] }>(`/asset-audits/${enc(auditId)}/items${qs(params)}`).then((r) => r.items ?? []),
  verifyAuditQr: (auditId: string, body: { qrCode: string; note?: string }) =>
    api.post<{ data: AssetAuditItem }>(`/asset-audits/${enc(auditId)}/verify-qr`, body).then((r) => r.data),
  verifyAuditRoom: (auditId: string, body: { locationQrCode: string; note?: string }) =>
    api.post<{ data: { matchedCount: number } }>(`/asset-audits/${enc(auditId)}/verify-room`, body).then((r) => r.data),
  importAuditRfid: (auditId: string, epcs: string[]) =>
    api.post<{ data: { matchedCount: number; surplusCount: number } }>(`/asset-audits/${enc(auditId)}/import-rfid`, { epcs }).then((r) => r.data),
  resolveAuditItem: (auditId: string, body: { auditItemId: string; resultStatus: string; note?: string }) =>
    api.post<{ data: AssetAuditItem }>(`/asset-audits/${enc(auditId)}/resolve`, body).then((r) => r.data),
  completeAudit: (auditId: string) =>
    api.post<{ data: AssetAudit }>(`/asset-audits/${enc(auditId)}/complete`).then((r) => r.data),

  listContracts: (kind?: string) =>
    api.get<{ items: AssetContract[] }>(`/asset-contracts${qs({ kind })}`).then((r) => r.items ?? []),
  createContract: (body: Partial<AssetContract>) =>
    api.post<{ data: AssetContract }>('/asset-contracts', body).then((r) => r.data),
  leaseWasteReport: (offlineDays = 30) =>
    api.get<{ data: LeaseWasteReport }>(`/asset-contracts/lease-waste-report${qs({ offlineDays })}`).then((r) => r.data),

  listProviders: () =>
    api.get<{ items: CollaborationProviderInfo[] }>('/collaboration/providers').then((r) => r.items ?? []),
  listFeishuTemplates: () =>
    api.get<{ items: FeishuTemplateSpec[] }>('/collaboration/feishu-templates').then((r) => r.items ?? []),
  listBindings: () =>
    api.get<{ items: CollaborationBinding[] }>('/collaboration/bindings').then((r) => r.items ?? []),
  createBinding: (body: Partial<CollaborationBinding>) =>
    api.post<{ data: CollaborationBinding }>('/collaboration/bindings', body).then((r) => r.data),
  deleteBinding: (bindingId: string) =>
    api.delete<void>(`/collaboration/bindings/${enc(bindingId)}`),
  checkBindingHealth: (bindingId: string) =>
    api.post<{ data: { healthy: boolean; message: string } }>(`/collaboration/bindings/${enc(bindingId)}/health`).then((r) => r.data),
  verifyTemplate: (bindingId: string, body: { templateCode: string; fieldMapping: Record<string, string> }) =>
    api.post<{ data: TemplateVerificationResult }>(`/collaboration/bindings/${enc(bindingId)}/verify-template`, body).then((r) => r.data),
  listApprovalRules: () =>
    api.get<{ items: CollaborationApprovalRule[] }>('/collaboration/asset-approval-rules').then((r) => r.items ?? []),
  upsertApprovalRule: (body: CollaborationApprovalRule) =>
    api.put<{ data: CollaborationApprovalRule }>('/collaboration/asset-approval-rules', body).then((r) => r.data),

  getMyPortalAssets: () =>
    api.get<{ data: PortalMyAssets }>('/portal/my-assets').then((r) => r.data),
  selfConfirmAuditItem: (body: { auditItemId: string; resultStatus: string; note?: string }) =>
    api.post<{ data: AssetAuditItem }>('/portal/my-assets/self-confirm', body).then((r) => r.data),
  createMyPortalRequest: (body: { requestKind: string; oldAssetId?: string; reason?: string }) =>
    api.post<{ data: AssetRequest }>('/portal/my-assets/requests', body).then((r) => r.data),
}
