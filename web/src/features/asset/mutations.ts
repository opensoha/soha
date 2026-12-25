import { useMutation, useQueryClient } from '@tanstack/react-query'
import { assetApi } from './api'
import { assetKeys } from './keys'
import type {
  AssetCategory,
  AssetContract,
  AssetItem,
  AssetLocation,
  CollaborationApprovalRule,
  CollaborationBinding,
  ConsumableStock,
} from './types'

export function useAssetMutations() {
  const qc = useQueryClient()
  const invalidateAll = () => qc.invalidateQueries({ queryKey: assetKeys.all })

  return {
    createAsset: useMutation({
      mutationFn: (body: Partial<AssetItem> & { serialNumber?: string }) => assetApi.createAsset(body),
      onSuccess: invalidateAll,
    }),
    updateAsset: useMutation({
      mutationFn: ({ id, body }: { id: string; body: Partial<AssetItem> }) => assetApi.updateAsset(id, body),
      onSuccess: invalidateAll,
    }),
    archiveAsset: useMutation({
      mutationFn: (id: string) => assetApi.archiveAsset(id),
      onSuccess: invalidateAll,
    }),
    adoptDevice: useMutation({
      mutationFn: ({ deviceId, body }: { deviceId: string; body: { name?: string; categoryId: string; ownershipType: string } }) =>
        assetApi.adoptDiscoveryDevice(deviceId, body),
      onSuccess: invalidateAll,
    }),
    isolateEndpoint: useMutation({
      mutationFn: ({ assetId, reason }: { assetId: string; reason: string }) =>
        assetApi.isolateEndpoint(assetId, reason),
      onSuccess: invalidateAll,
    }),
    bindIdentifier: useMutation({
      mutationFn: ({ assetId, body }: { assetId: string; body: { kind: string; value: string; printedCode?: string } }) =>
        assetApi.bindIdentifier(assetId, body),
      onSuccess: invalidateAll,
    }),
    importIdentifierStock: useMutation({
      mutationFn: assetApi.importIdentifierStock,
      onSuccess: invalidateAll,
    }),
    voidIdentifier: useMutation({
      mutationFn: ({ id, reason }: { id: string; reason: string }) => assetApi.voidIdentifier(id, reason),
      onSuccess: invalidateAll,
    }),
    createCategory: useMutation({
      mutationFn: (body: Partial<AssetCategory>) => assetApi.createCategory(body),
      onSuccess: invalidateAll,
    }),
    createLocation: useMutation({
      mutationFn: (body: Partial<AssetLocation>) => assetApi.createLocation(body),
      onSuccess: invalidateAll,
    }),
    createConsumable: useMutation({
      mutationFn: (body: Partial<ConsumableStock>) => assetApi.createConsumableStock(body),
      onSuccess: invalidateAll,
    }),
    moveConsumable: useMutation({
      mutationFn: ({ id, body }: { id: string; body: { movementType: string; delta: number; recipientUserId?: string; reason?: string } }) =>
        assetApi.moveConsumableStock(id, body),
      onSuccess: invalidateAll,
    }),
    createRequest: useMutation({
      mutationFn: (body: Record<string, unknown>) => assetApi.createRequest(body),
      onSuccess: invalidateAll,
    }),
    submitRequest: useMutation({ mutationFn: assetApi.submitRequest, onSuccess: invalidateAll }),
    approveRequest: useMutation({
      mutationFn: ({ id, decision, comment }: { id: string; decision: 'approve' | 'reject'; comment?: string }) =>
        assetApi.approveRequest(id, { decision, comment }),
      onSuccess: invalidateAll,
    }),
    fulfillRequest: useMutation({
      mutationFn: ({ id, body }: { id: string; body: { newAssetId?: string; oldAssetId?: string; oldAssetNextStatus?: string; accessoriesSpec?: string[] } }) =>
        assetApi.fulfillRequest(id, body),
      onSuccess: invalidateAll,
    }),
    signoffRequest: useMutation({
      mutationFn: ({ id, body }: { id: string; body: { token: string; signaturePngBase64: string; accessoriesChecked?: string[]; conditionNote?: string } }) =>
        assetApi.signoffRequest(id, body),
      onSuccess: invalidateAll,
    }),
    cancelRequest: useMutation({
      mutationFn: ({ id, reason }: { id: string; reason?: string }) => assetApi.cancelRequest(id, reason),
      onSuccess: invalidateAll,
    }),
    syncApproval: useMutation({ mutationFn: assetApi.syncRequestApproval, onSuccess: invalidateAll }),
    resendSignoff: useMutation({ mutationFn: assetApi.resendSignoff, onSuccess: invalidateAll }),
    createAudit: useMutation({ mutationFn: assetApi.createAudit, onSuccess: invalidateAll }),
    startAudit: useMutation({ mutationFn: assetApi.startAudit, onSuccess: invalidateAll }),
    verifyAuditQr: useMutation({
      mutationFn: ({ id, qrCode, note }: { id: string; qrCode: string; note?: string }) =>
        assetApi.verifyAuditQr(id, { qrCode, note }),
      onSuccess: invalidateAll,
    }),
    verifyAuditRoom: useMutation({
      mutationFn: ({ id, locationQrCode, note }: { id: string; locationQrCode: string; note?: string }) =>
        assetApi.verifyAuditRoom(id, { locationQrCode, note }),
      onSuccess: invalidateAll,
    }),
    importAuditRfid: useMutation({
      mutationFn: ({ id, epcs }: { id: string; epcs: string[] }) => assetApi.importAuditRfid(id, epcs),
      onSuccess: invalidateAll,
    }),
    resolveAuditItem: useMutation({
      mutationFn: ({ id, auditItemId, resultStatus, note }: { id: string; auditItemId: string; resultStatus: string; note?: string }) =>
        assetApi.resolveAuditItem(id, { auditItemId, resultStatus, note }),
      onSuccess: invalidateAll,
    }),
    completeAudit: useMutation({ mutationFn: assetApi.completeAudit, onSuccess: invalidateAll }),
    createContract: useMutation({
      mutationFn: (body: Partial<AssetContract>) => assetApi.createContract(body),
      onSuccess: invalidateAll,
    }),
    createBinding: useMutation({
      mutationFn: (body: Partial<CollaborationBinding>) => assetApi.createBinding(body),
      onSuccess: invalidateAll,
    }),
    deleteBinding: useMutation({ mutationFn: assetApi.deleteBinding, onSuccess: invalidateAll }),
    checkHealth: useMutation({ mutationFn: assetApi.checkBindingHealth, onSuccess: invalidateAll }),
    verifyTemplate: useMutation({
      mutationFn: ({ id, templateCode, fieldMapping }: { id: string; templateCode: string; fieldMapping: Record<string, string> }) =>
        assetApi.verifyTemplate(id, { templateCode, fieldMapping }),
    }),
    upsertApprovalRule: useMutation({
      mutationFn: (body: CollaborationApprovalRule) => assetApi.upsertApprovalRule(body),
      onSuccess: invalidateAll,
    }),
    selfConfirmAuditItem: useMutation({
      mutationFn: assetApi.selfConfirmAuditItem,
      onSuccess: invalidateAll,
    }),
    createMyPortalRequest: useMutation({
      mutationFn: assetApi.createMyPortalRequest,
      onSuccess: invalidateAll,
    }),
  }
}
