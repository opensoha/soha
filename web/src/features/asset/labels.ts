import type { MetadataTagTone } from '@/components/status-tag'

export const OWNERSHIP_LABELS: Record<string, string> = {
  owned: '自有',
  leased: '租入',
  borrowed_in: '借入',
  customer_owned: '客户寄存',
}

export const OWNERSHIP_TONES: Record<string, MetadataTagTone> = {
  owned: 'blue',
  leased: 'purple',
  borrowed_in: 'cyan',
  customer_owned: 'gold',
}

export const USAGE_LABELS: Record<string, string> = {
  in_stock: '在库',
  assigned: '领用中',
  borrowed: '借出中',
  in_transit: '调拨中',
  idle: '闲置',
}

export const HEALTH_LABELS: Record<string, string> = {
  healthy: '正常',
  faulty: '故障',
  in_repair: '维修中',
  damaged: '损坏',
}

export const LIFECYCLE_LABELS: Record<string, string> = {
  pending_acceptance: '待验收',
  active: '在册',
  pending_disposal: '待处置',
  disposed: '已处置',
}

export const TRACKING_MODE_LABELS: Record<string, string> = {
  serialized: '一物一码',
  bulk: '数量耗材',
  license: '软件授权',
  kit: '套装器材',
}

export const LOCATION_KIND_LABELS: Record<string, string> = {
  site: '园区/办公区',
  floor: '楼层',
  room: '房间/会议室',
  warehouse: '仓库',
  rack: '机柜',
}

export const REQUEST_KIND_LABELS: Record<string, string> = {
  claim: '领用',
  replace: '以旧换新',
  borrow: '借用',
  return: '退库',
  transfer: '转交',
  repair: '报修',
  scrap: '报废',
  offboarding_return: '离职回收',
}

export const REQUEST_STATUS_LABELS: Record<string, string> = {
  draft: '草稿',
  pending_approval: '待审批',
  approved: '已批准',
  rejected: '已驳回',
  pending_fulfillment: '待发放',
  pending_signoff: '待签收',
  completed: '已完成',
  cancelled: '已取消',
}

export const APPROVAL_MODE_LABELS: Record<string, string> = {
  none: '免审批直发',
  soha_native: 'Soha 内置审批',
  external: '外部 IM 审批',
}

export const APPROVAL_STATUS_LABELS: Record<string, string> = {
  not_required: '无需审批',
  pending: '审批中',
  approved: '已通过',
  rejected: '已驳回',
  cancelled: '已撤回',
}

export const AUDIT_STATUS_LABELS: Record<string, string> = {
  draft: '草稿',
  running: '进行中',
  completed: '已完成',
  cancelled: '已取消',
}

export const AUDIT_TRACK_LABELS: Record<string, string> = {
  terminal_online: '终端在线',
  im_self: '员工自盘',
  room_checklist: '房间清单',
  warehouse_bulk: '仓库耗材',
}

export const AUDIT_RESULT_LABELS: Record<string, string> = {
  pending: '待核验',
  matched: '账实一致',
  moved_during_audit: '盘点中流转',
  missing: '盘亏',
  surplus: '盘盈',
  location_mismatch: '位置不符',
  holder_mismatch: '使用人不符',
  damaged: '资产损坏',
}

export const DISCOVERY_MATCH_LABELS: Record<string, string> = {
  matched: '已匹配',
  suggested: '待确认',
  unmanaged: '未建档',
  unmatched: '未建档',
  conflict: '冲突',
  ignored: '已忽略',
}

export const CONTRACT_KIND_LABELS: Record<string, string> = {
  purchase: '采购合同',
  lease: '租赁合同',
  maintenance: '维保合同',
  subscription: '软件订阅',
}

export const CONTRACT_STATUS_LABELS: Record<string, string> = {
  draft: '草稿',
  active: '履行中',
  expiring: '即将到期',
  expired: '已到期',
  terminated: '已终止',
}

export const BILLING_CYCLE_LABELS: Record<string, string> = {
  one_time: '一次性',
  monthly: '按月',
  quarterly: '按季',
  yearly: '按年',
}

export const IDENTIFIER_KIND_LABELS: Record<string, string> = {
  qrcode: '二维码',
  barcode: '条形码',
  rfid_epc: 'UHF RFID',
  nfc_uid: 'NFC',
  serial: '序列号',
}

export const IDENTIFIER_STATUS_LABELS: Record<string, string> = {
  available: '空闲',
  bound: '已绑定',
  voided: '已作废',
}

export const ANOMALY_KIND_LABELS: Record<string, string> = {
  unregistered_device: '未建档终端',
  unmanaged_device: '未建档终端',
  holder_mismatch: '使用人不符',
  serial_mismatch: '序列号不符',
  retired_device_online: '报废设备上线',
  disposed_reappeared: '报废设备重新出现',
  returned_device_online: '退库设备上线',
  stale_asset: '长期未上线',
  duplicate_device: '重复终端记录',
  lease_idle: '租赁设备闲置',
  leased_offline_waste: '租入设备长期离线',
}

export const LINK_SOURCE_LABELS: Record<string, string> = {
  auto_sn: '序列号自动匹配',
  manual: '人工关联',
  endpoint_adopt: '终端纳管',
  cmdb_sync: 'CMDB 同步',
}

export const LINK_STATUS_LABELS: Record<string, string> = {
  confirmed: '已确认',
  suggested: '待确认',
  stale: '已失效',
}

export const BINDING_HEALTH_LABELS: Record<string, string> = {
  healthy: '连接正常',
  degraded: '降级',
  unhealthy: '异常',
  unknown: '未检查',
}

export function mapAssetStatusTone(value: string): string {
  switch (value) {
    case 'in_stock':
    case 'active':
    case 'matched':
    case 'bound':
    case 'healthy':
    case 'completed':
    case 'approved':
    case 'confirmed':
      return 'healthy'
    case 'assigned':
    case 'borrowed':
    case 'running':
    case 'available':
    case 'pending_signoff':
    case 'pending_fulfillment':
      return 'online'
    case 'idle':
    case 'in_transit':
    case 'pending':
    case 'pending_approval':
    case 'suggested':
    case 'expiring':
    case 'moved_during_audit':
    case 'degraded':
    case 'unmanaged':
    case 'stale':
      return 'warning'
    case 'faulty':
    case 'in_repair':
    case 'damaged':
    case 'missing':
    case 'conflict':
    case 'rejected':
    case 'unhealthy':
    case 'expired':
    case 'disposed':
    case 'voided':
      return 'error'
    case 'draft':
    case 'cancelled':
    case 'unmatched':
    case 'unknown':
    default:
      return 'unknown'
  }
}

export function labelOf(map: Record<string, string>, value?: string | null): string {
  if (!value) return '—'
  return map[value] ?? value
}
