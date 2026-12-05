import type { IdentityOutpostMode } from './types'

export const identityOutpostModeOptions: Array<{
  label: string
  value: IdentityOutpostMode
}> = [
  { label: 'Embedded', value: 'embedded' },
  { label: 'Agent', value: 'agent' },
  { label: 'Kubernetes', value: 'kubernetes' },
  { label: 'External', value: 'external' },
]
