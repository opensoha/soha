import type { DeliveryChannelPublication } from '../types'

export function channelKindLabel(kind?: string): string {
  switch (kind) {
    case 'soha_software_library':
      return '软件库'
    case 'object_storage_or_apphosting':
      return '对象存储 / 托管'
    case 'controlled_webhook':
      return '受控 Webhook'
    default:
      return kind || '-'
  }
}

export function channelEffectiveStatusMeta(
  status?: DeliveryChannelPublication['targetEffectiveStatus'],
): { color: string; label: string } {
  switch (status) {
    case 'published_visible':
      return { color: 'success', label: '已对外可见' }
    case 'pending_channel_ack':
      return { color: 'processing', label: '等待渠道确认' }
    case 'withdrawn':
      return { color: 'default', label: '已撤回' }
    case 'failed':
      return { color: 'error', label: '分发失败' }
    case 'pending':
    default:
      return { color: 'warning', label: '待生效' }
  }
}

export function channelExecutionStatusMeta(
  status?: DeliveryChannelPublication['executionStatus'],
): { color: string; label: string } {
  switch (status) {
    case 'completed':
      return { color: 'success', label: '执行完成' }
    case 'running':
      return { color: 'processing', label: '执行中' }
    case 'failed':
      return { color: 'error', label: '执行失败' }
    case 'queued':
    default:
      return { color: 'default', label: '排队中' }
  }
}

export function channelVerificationStatusMeta(
  status?: DeliveryChannelPublication['verificationStatus'],
): { color: string; label: string } {
  switch (status) {
    case 'passed':
      return { color: 'success', label: '核验通过' }
    case 'failed':
      return { color: 'error', label: '核验失败' }
    case 'pending':
    default:
      return { color: 'default', label: '待核验' }
  }
}

export function formatArtifactBytes(bytes?: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB']
  let value = bytes
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024
    unit += 1
  }
  return `${value >= 10 || unit === 0 ? value.toFixed(0) : value.toFixed(1)} ${units[unit]}`
}
