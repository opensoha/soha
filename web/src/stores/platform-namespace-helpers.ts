export const DEFAULT_PLATFORM_NAMESPACE = 'default'
export const ALL_NAMESPACES_VALUE = '__ALL__'
export const MAX_SELECTED_NAMESPACES = 32

export type ResourceNamespaceSelection = 'all' | string[]

export const EMPTY_RESOURCE_NAMESPACES: Readonly<Record<string, ResourceNamespaceSelection>> = {}

export function buildResourceNamespaceStorageKey(clusterId: string, resourceKey: string): string {
  return `${clusterId}::${resourceKey}`
}

export function resolveResourceNamespaces(
  raw?: ResourceNamespaceSelection,
): ResourceNamespaceSelection {
  if (raw === undefined) return [DEFAULT_PLATFORM_NAMESPACE]
  if (raw === 'all') return 'all'
  const seen = new Set<string>()
  const deduped: string[] = []
  for (const item of raw) {
    const trimmed = typeof item === 'string' ? item.trim() : ''
    if (!trimmed || seen.has(trimmed)) continue
    seen.add(trimmed)
    deduped.push(trimmed)
    if (deduped.length >= MAX_SELECTED_NAMESPACES) break
  }
  return deduped.length > 0 ? deduped : 'all'
}

export function serializeNamespacesQuery(selection: ResourceNamespaceSelection): string | null {
  if (selection === 'all') return null
  const normalized = resolveResourceNamespaces(selection)
  return normalized === 'all' ? null : normalized.join(',')
}
