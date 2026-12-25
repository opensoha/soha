import { matchPath, type PathMatch } from 'react-router-dom'
import { registeredRouteDefinitions } from './registry'
import type { ResolvedAppRouteDefinition } from './route-types'

export type SplitDetailDomain = 'platform' | 'compute' | 'delivery'

const EXCLUDED_SPLIT_DETAIL_IDS = new Set(['extensions-group-detail'])
const COMPUTE_SPLIT_DETAIL_IDS = new Set([
  'virtualization-workbench-vm-detail',
  'docker-workbench-host-detail',
  'docker-workbench-project-detail',
])
const DELIVERY_SPLIT_DETAIL_IDS = new Set([
  'delivery-batch-detail',
  'release-bundles-detail',
  'execution-tasks-detail',
])

export const splitDetailDefinitions: readonly ResolvedAppRouteDefinition[] =
  registeredRouteDefinitions.filter(
    (definition) =>
      definition.shell === 'app' &&
      !definition.redirectTo &&
      !definition.wildcard &&
      definition.meta.path.includes(':') &&
      ((definition.meta.group === 'platform' &&
        !EXCLUDED_SPLIT_DETAIL_IDS.has(definition.meta.id)) ||
        COMPUTE_SPLIT_DETAIL_IDS.has(definition.meta.id) ||
        DELIVERY_SPLIT_DETAIL_IDS.has(definition.meta.id)),
  )

/** Backwards-compatible alias kept for existing K8s consumers and tests. */
export const platformSplitDetailDefinitions = splitDetailDefinitions

const splitDetailIds = new Set(splitDetailDefinitions.map((definition) => definition.meta.id))

export function getSplitDetailDomain(definition: ResolvedAppRouteDefinition): SplitDetailDomain {
  if (definition.meta.group === 'compute') return 'compute'
  if (definition.meta.group === 'delivery') return 'delivery'
  return 'platform'
}

export function isSplitDetailDefinition(definition: ResolvedAppRouteDefinition): boolean {
  return splitDetailIds.has(definition.meta.id)
}

export const isPlatformSplitDetailDefinition = isSplitDetailDefinition

export function matchSplitDetailRoute(pathname: string): {
  definition: ResolvedAppRouteDefinition
  match: PathMatch<string>
  domain: SplitDetailDomain
} | null {
  for (const definition of splitDetailDefinitions) {
    const patterns = [definition.meta.path, ...(definition.aliases ?? [])]
    for (const pattern of patterns) {
      const match = matchPath({ path: pattern, end: true }, pathname)
      if (match) return { definition, match, domain: getSplitDetailDomain(definition) }
    }
  }
  return null
}

export const matchPlatformSplitDetailRoute = matchSplitDetailRoute

export function getSplitDetailLabel(
  definition: ResolvedAppRouteDefinition,
  pathname: string,
): { kind: string; name: string } {
  const kind =
    definition.meta.title.replace(/\s*(Detail|详情)$/, '').trim() || definition.meta.title
  const segment = pathname.split('/').filter(Boolean).pop() ?? ''
  try {
    return { kind, name: decodeURIComponent(segment) }
  } catch {
    return { kind, name: segment }
  }
}

export const getPlatformSplitDetailLabel = getSplitDetailLabel
