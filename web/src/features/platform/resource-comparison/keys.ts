import type { ScopeKey } from '@/types'
import type { ComparisonKind } from './kinds'

export const comparisonKeys = {
  all: ['resource-comparison'] as const,
  names: (kind: ComparisonKind, scope: ScopeKey, permissionEpoch: number) =>
    [...comparisonKeys.all, 'names', kind, scope, permissionEpoch] as const,
  manifest: (
    kind: ComparisonKind,
    scope: ScopeKey,
    name: string,
    readId: readonly [string, number, number, number],
    enabled: boolean,
  ) =>
    [...comparisonKeys.all, 'manifest', ...readId, kind, scope, name, enabled] as const,
}
