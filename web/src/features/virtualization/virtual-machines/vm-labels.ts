import type { VirtualMachine } from '@/features/virtualization/virtualization-types'

export const SOHA_VM_LABEL_KEYS = {
  owner: 'soha.io/owner',
  team: 'soha.io/team',
  env: 'soha.io/env',
  purpose: 'soha.io/purpose',
  assetId: 'soha.io/asset-id',
  runtimeHost: 'soha.io/runtime-host',
} as const

export interface VmAssetLabels {
  owner?: string
  team?: string
  env?: string
  purpose?: string
  assetId?: string
}

function cleanLabelValue(value: unknown): string | undefined {
  if (typeof value !== 'string') return undefined
  const trimmed = value.trim()
  return trimmed ? trimmed : undefined
}

/** Extract standardized `soha.io/*` ownership and asset correlation labels from a VM. */
export function extractVmAssetLabels(labels?: Record<string, string>): VmAssetLabels {
  return {
    owner: cleanLabelValue(labels?.[SOHA_VM_LABEL_KEYS.owner]),
    team: cleanLabelValue(labels?.[SOHA_VM_LABEL_KEYS.team]),
    env: cleanLabelValue(labels?.[SOHA_VM_LABEL_KEYS.env]),
    purpose: cleanLabelValue(labels?.[SOHA_VM_LABEL_KEYS.purpose]),
    assetId: cleanLabelValue(labels?.[SOHA_VM_LABEL_KEYS.assetId]),
  }
}

export function hasVmAssetLabels(labels?: Record<string, string>): boolean {
  const parsed = extractVmAssetLabels(labels)
  return Boolean(parsed.owner || parsed.team || parsed.env || parsed.purpose || parsed.assetId)
}

/** Resolve linked Docker runtime host name if exposed via VM config or labels. */
export function extractVmRuntimeHost(
  vm: Pick<VirtualMachine, 'config' | 'labels'>,
): string | undefined {
  return (
    cleanLabelValue(vm.config?.runtimeHostName) ??
    cleanLabelValue(vm.config?.dockerHostName) ??
    cleanLabelValue(vm.labels?.[SOHA_VM_LABEL_KEYS.runtimeHost])
  )
}
