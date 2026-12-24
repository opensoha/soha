import { queryOptions } from '@tanstack/react-query'
import { assetApi } from './api'
import { assetKeys } from './keys'

export const assetQueries = {
  overview: () =>
    queryOptions({ queryKey: assetKeys.overview(), queryFn: assetApi.overview }),
  items: (filters: Record<string, unknown> = {}) =>
    queryOptions({ queryKey: assetKeys.items(filters), queryFn: () => assetApi.listAssets(filters) }),
  item: (assetId: string) =>
    queryOptions({ queryKey: assetKeys.item(assetId), queryFn: () => assetApi.getAsset(assetId), enabled: Boolean(assetId) }),
  itemEvents: (assetId: string) =>
    queryOptions({ queryKey: assetKeys.itemEvents(assetId), queryFn: () => assetApi.listEvents(assetId), enabled: Boolean(assetId) }),
  itemIdentifiers: (assetId: string) =>
    queryOptions({ queryKey: assetKeys.itemIdentifiers(assetId), queryFn: () => assetApi.listIdentifiers(assetId), enabled: Boolean(assetId) }),
  itemRuntimeLinks: (assetId: string) =>
    queryOptions({ queryKey: assetKeys.itemRuntimeLinks(assetId), queryFn: () => assetApi.listRuntimeLinks(assetId), enabled: Boolean(assetId) }),
  itemImpact: (assetId: string) =>
    queryOptions({ queryKey: assetKeys.itemImpact(assetId), queryFn: () => assetApi.getImpact(assetId), enabled: Boolean(assetId) }),
  discoveryPool: () =>
    queryOptions({ queryKey: assetKeys.discoveryPool(), queryFn: assetApi.listDiscoveryPool }),
  anomalies: () =>
    queryOptions({ queryKey: assetKeys.anomalies(), queryFn: assetApi.listAnomalies }),
  categories: () =>
    queryOptions({ queryKey: assetKeys.categories(), queryFn: assetApi.listCategories }),
  locations: () =>
    queryOptions({ queryKey: assetKeys.locations(), queryFn: assetApi.listLocations }),
  identifierStock: () =>
    queryOptions({ queryKey: assetKeys.identifierStock(), queryFn: assetApi.listIdentifierStock }),
  consumables: () =>
    queryOptions({ queryKey: assetKeys.consumables(), queryFn: assetApi.listConsumableStocks }),
  consumableLedger: (stockId: string) =>
    queryOptions({ queryKey: assetKeys.consumableLedger(stockId), queryFn: () => assetApi.listConsumableLedger(stockId), enabled: Boolean(stockId) }),
  requests: (filters: Record<string, unknown> = {}) =>
    queryOptions({ queryKey: assetKeys.requests(filters), queryFn: () => assetApi.listRequests(filters) }),
  request: (requestId: string) =>
    queryOptions({ queryKey: assetKeys.request(requestId), queryFn: () => assetApi.getRequest(requestId), enabled: Boolean(requestId) }),
  audits: () =>
    queryOptions({ queryKey: assetKeys.audits(), queryFn: assetApi.listAudits }),
  audit: (auditId: string) =>
    queryOptions({ queryKey: assetKeys.audit(auditId), queryFn: () => assetApi.getAudit(auditId), enabled: Boolean(auditId) }),
  auditItems: (auditId: string, filters: Record<string, unknown> = {}) =>
    queryOptions({ queryKey: assetKeys.auditItems(auditId, filters), queryFn: () => assetApi.listAuditItems(auditId, filters), enabled: Boolean(auditId) }),
  contracts: (kind?: string) =>
    queryOptions({ queryKey: assetKeys.contracts(kind), queryFn: () => assetApi.listContracts(kind) }),
  leaseWaste: (offlineDays = 30) =>
    queryOptions({ queryKey: assetKeys.leaseWaste(offlineDays), queryFn: () => assetApi.leaseWasteReport(offlineDays) }),
  providers: () =>
    queryOptions({ queryKey: assetKeys.providers(), queryFn: assetApi.listProviders }),
  feishuTemplates: () =>
    queryOptions({ queryKey: assetKeys.feishuTemplates(), queryFn: assetApi.listFeishuTemplates }),
  bindings: () =>
    queryOptions({ queryKey: assetKeys.bindings(), queryFn: assetApi.listBindings }),
  approvalRules: () =>
    queryOptions({ queryKey: assetKeys.approvalRules(), queryFn: assetApi.listApprovalRules }),
  myPortal: () =>
    queryOptions({ queryKey: assetKeys.myPortal(), queryFn: assetApi.getMyPortalAssets }),
  scanMyAsset: (code: string) =>
    queryOptions({
      queryKey: [...assetKeys.all, 'scan', code] as const,
      queryFn: () => assetApi.scanMyAsset(code),
      enabled: Boolean(code.trim()),
      retry: false,
    }),
}
