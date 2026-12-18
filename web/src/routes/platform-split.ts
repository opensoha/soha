import { matchPath, type PathMatch } from 'react-router-dom'
import { registeredRouteDefinitions } from './registry'
import type { ResolvedAppRouteDefinition } from './route-types'

const EXCLUDED_SPLIT_DETAIL_IDS = new Set(['extensions-group-detail'])

export const platformSplitDetailDefinitions: readonly ResolvedAppRouteDefinition[] =
  registeredRouteDefinitions.filter(
    (definition) =>
      definition.shell === 'app' &&
      !definition.redirectTo &&
      !definition.wildcard &&
      definition.meta.path.includes(':') &&
      definition.meta.group === 'platform' &&
      !EXCLUDED_SPLIT_DETAIL_IDS.has(definition.meta.id),
  )

const platformSplitDetailIds = new Set(
  platformSplitDetailDefinitions.map((definition) => definition.meta.id),
)

export function isPlatformSplitDetailDefinition(definition: ResolvedAppRouteDefinition): boolean {
  return platformSplitDetailIds.has(definition.meta.id)
}

export function matchPlatformSplitDetailRoute(pathname: string): {
  definition: ResolvedAppRouteDefinition
  match: PathMatch<string>
} | null {
  for (const definition of platformSplitDetailDefinitions) {
    const patterns = [definition.meta.path, ...(definition.aliases ?? [])]
    for (const pattern of patterns) {
      const match = matchPath({ path: pattern, end: true }, pathname)
      if (match) return { definition, match }
    }
  }
  return null
}

export function getPlatformSplitDetailLabel(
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
