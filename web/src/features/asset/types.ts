export type AssetTrackingMode = 'serialized' | 'bulk' | 'license' | 'kit'
export type AssetAuditTrack = 'terminal_online' | 'im_self' | 'room_checklist' | 'warehouse_bulk'
export type AssetOwnershipType = 'owned' | 'leased' | 'borrowed_in' | 'customer_owned'
export type AssetUsageStatus = 'in_stock' | 'assigned' | 'borrowed' | 'in_transit' | 'idle'
export type AssetHealthStatus = 'healthy' | 'faulty' | 'in_repair' | 'damaged'
export type AssetLifecycleStatus = 'pending_acceptance' | 'active' | 'pending_disposal' | 'disposed'

export interface AssetItem {
  id: string
  assetCode: string
  name: string
  categoryId: string
  categoryName?: string
  trackingMode: AssetTrackingMode
  auditTrack: AssetAuditTrack
  ownershipType: AssetOwnershipType
  usageStatus: AssetUsageStatus
  healthStatus: AssetHealthStatus
  lifecycleStatus: AssetLifecycleStatus
  parentAssetId?: string
  holderUserId?: string
  custodianUserId?: string
  departmentTeamId?: string
  locationId?: string
  locationPath?: string
  brand: string
  model: string
  specSummary: string
  purchasePriceCents?: number | null
  salvageValueCents?: number | null
  usefulLifeMonths?: number | null
  estimatedNetValueCents?: number | null
  leaseMonthlyCents?: number | null
  currency: string
  purchaseDate?: string
  warrantyExpiresAt?: string
  lastAuditedAt?: string
  attributes?: Record<string, unknown>
  notes: string
  version: number
  financialRedacted: boolean
  createdAt: string
  updatedAt: string
}

export interface AssetOverviewStats {
  totalAssets: number
  inStockCount: number
  assignedCount: number
  borrowedCount: number
  idleCount: number
  inRepairCount: number
  pendingRequestCount: number
  pendingSignoffCount: number
  overdueBorrowCount: number
  expiringLeaseCount: number
  expiringWarrantyCount: number
  openAuditCount: number
  totalPurchaseCents?: number | null
  totalNetValueCents?: number | null
  monthlyLeaseCents?: number | null
  financialRedacted: boolean
  byOwnership: Array<{ key: string; count: number }>
  byUsage: Array<{ key: string; count: number }>
}

export interface AssetCategory {
  id: string
  parentId?: string
  code: string
  name: string
  defaultTrackingMode: AssetTrackingMode
  defaultAuditTrack: AssetAuditTrack
  sortOrder: number
  enabled: boolean
}

export interface AssetLocation {
  id: string
  parentId?: string
  code: string
  name: string
  kind: string
  fullPath: string
  locationQrCode?: string
  networkSiteId?: string
  spacemapFloorId?: string
  spacemapPlacementId?: string
  custodianUserId?: string
  enabled: boolean
}

export interface AssetIdentifier {
  id: string
  assetId?: string
  kind: string
  value: string
  status: string
  batchId?: string
  printedCode?: string
  boundAt?: string
  voidReason?: string
}

export interface ConsumableStock {
  id: string
  assetId: string
  assetName?: string
  warehouseLocationId: string
  warehouseName?: string
  quantity: number
  safetyStock: number
  unit: string
  lowStock: boolean
  updatedAt: string
}

export interface ConsumableLedgerEntry {
  id: string
  stockId: string
  movementType: string
  delta: number
  balanceAfter: number
  recipientUserId?: string
  reason?: string
  operatorUserId: string
  createdAt: string
}

export interface AssetRequest {
  id: string
  requestNo: string
  requestKind: string
  status: string
  requesterUserId: string
  targetUserId?: string
  targetLocationId?: string
  oldAssetId?: string
  newAssetId?: string
  requestedCategoryId?: string
  expectedReturnAt?: string
  reason?: string
  accessoriesSpec?: string[]
  approvalMode: string
  approvalBindingId?: string
  externalApprovalId?: string
  approvalStatus: string
  approverUserId?: string
  approvalComment?: string
  signoffTokenPreview?: string
  signoffExpiresAt?: string
  repairCostCents?: number | null
  vendorName?: string
  version: number
  createdAt: string
  updatedAt: string
}

export interface AssetAudit {
  id: string
  auditNo: string
  title: string
  status: string
  scopeFilter?: Record<string, unknown>
  enabledTracks: string[]
  onlineWindowDays: number
  baselineFrozenAt?: string
  completedAt?: string
  createdBy: string
  createdAt: string
}

export interface AssetAuditItem {
  id: string
  auditId: string
  assetId?: string
  assetCode?: string
  assetName?: string
  auditTrack: string
  expectedHolderUserId?: string
  expectedLocationId?: string
  verifyMethod?: string
  resultStatus: string
  verifiedByUserId?: string
  verifiedAt?: string
  note?: string
}

export interface AssetContract {
  id: string
  contractNo: string
  contractKind: string
  title: string
  vendorName: string
  vendorContact?: string
  vendorPhone?: string
  startDate?: string
  endDate?: string
  billingCycle: string
  totalAmountCents?: number | null
  monthlyAmountCents?: number | null
  depositCents?: number | null
  currency: string
  autoRenew: boolean
  remindDaysBefore: number
  status: string
  notes?: string
  financialRedacted: boolean
}

export interface LeaseWasteReport {
  offlineThresholdDays: number
  totalLeasedAssets: number
  wastedAssetCount: number
  monthlyWasteCents?: number | null
  annualizedWasteCents?: number | null
  financialRedacted: boolean
  items: Array<{
    assetId: string
    assetCode: string
    name: string
    holderUserId?: string
    offlineDays: number
    reason: string
    monthlyCostCents?: number | null
  }>
}

export interface DiscoveryPoolItem {
  deviceId: string
  deviceName: string
  ownerUserId?: string
  platform: string
  manufacturer?: string
  model?: string
  serialNumber?: string
  hardwareUuid?: string
  displayCount: number
  dummySerialFiltered: boolean
  lastSeenAt?: string
  matchStatus: string
  matchedAssetId?: string
  matchedAssetCode?: string
  matchReason?: string
}

export interface AssetAnomaly {
  kind: string
  severity: string
  summary: string
  assetId?: string
  assetCode?: string
  deviceId?: string
}

export interface AssetRuntimeLink {
  id: string
  assetId: string
  targetDomain: string
  targetId: string
  linkSource: string
  linkStatus: string
  confidence: number
  observedFacts?: Record<string, unknown>
}

export interface AssetImpactNode {
  domain: string
  id: string
  label: string
  relation: string
}

export interface AssetEvent {
  id: string
  assetId: string
  eventType: string
  actorUserId?: string
  source: string
  summary: string
  createdAt: string
}

export interface CollaborationProviderInfo {
  id: string
  name: string
  source: 'builtin' | 'plugin'
  capabilities: string[]
}

export interface FeishuTemplateSpec {
  templateKey: string
  suggestedName: string
  requestKinds: string[]
  approvalFlowHint: string
  fields: Array<{
    customId: string
    label: string
    widgetType: string
    required: boolean
    sourceField: string
  }>
  defaultFieldMapping: Record<string, string>
}

export interface CollaborationBinding {
  id: string
  providerId: string
  displayName: string
  enabled: boolean
  capabilities: string[]
  directoryConnectionId?: string
  config: Record<string, string>
  secretRefId?: string
  webhookVerifyKeyRef?: string
  webhookPath?: string
  lastHealthStatus: string
  lastHealthCheckedAt?: string
}

export interface CollaborationApprovalRule {
  id?: string
  requestKind: string
  approvalMode: 'none' | 'soha_native' | 'external'
  bindingId?: string
  externalTemplateCode?: string
  fieldMapping: Record<string, string>
  requireSignoff: boolean
  approverRoleIds: string[]
}

export interface TemplateVerificationResult {
  valid: boolean
  templateName?: string
  missingWidgets: string[]
  availableWidgets: string[]
  message?: string
}

export interface PortalMyAssets {
  heldAssets: AssetItem[]
  pendingSignoffs: AssetRequest[]
  pendingAuditItems: AssetAuditItem[]
  recentRequests: AssetRequest[]
}

export function formatMoneyCents(cents?: number | null, redacted?: boolean, currency = 'CNY'): string {
  if (redacted || cents === null || cents === undefined) return '—'
  const symbol = currency === 'USD' ? '$' : '¥'
  return `${symbol}${(cents / 100).toLocaleString('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`
}
