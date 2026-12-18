import { useQuery } from '@tanstack/react-query'
import { createContext, useCallback, useContext, useEffect, useMemo, useRef } from 'react'
import { useSearchParams } from 'react-router-dom'
import { namespaceQueries } from '@/features/platform/cluster-resources/queries'
import { toClusterScope } from '@/features/platform/cluster-resources/scope'
import {
  buildResourceNamespaceStorageKey,
  DEFAULT_PLATFORM_NAMESPACE,
  EMPTY_RESOURCE_NAMESPACES,
  resolveResourceNamespaces,
  serializeNamespacesQuery,
  type ResourceNamespaceSelection,
} from '@/stores/platform-namespace-helpers'
import { usePlatformScopeStore } from '@/stores/platform-scope-store'
import { readableQueryData } from '@/utils/query-feedback'

export interface ResourceNamespaceContextValue {
  selectSingle: (namespace: string) => void
  selectedKey: string | null
}

export const ResourceNamespaceContext = createContext<ResourceNamespaceContextValue | null>(null)

export const ResourceNamespaceProvider = ResourceNamespaceContext.Provider

export function useOptionalResourceNamespaceContext() {
  return useContext(ResourceNamespaceContext)
}

function parseEntryUrlNamespaces(searchParams: URLSearchParams): ResourceNamespaceSelection | null {
  const rawPlural = searchParams.getAll('namespaces')
  if (rawPlural.length > 0)
    return resolveResourceNamespaces(rawPlural.flatMap((raw) => raw.split(',')))
  if (searchParams.has('namespace')) {
    const single = searchParams.get('namespace')?.trim() ?? ''
    return single ? [single] : 'all'
  }
  return null
}

export function useResourceNamespaceParam(resourceKey: string): string | null {
  const store = usePlatformScopeStore()
  const clusterId = store.clusterId
  if (!clusterId) return null
  const resourceNamespaces = store.resourceNamespaces ?? EMPTY_RESOURCE_NAMESPACES
  const storageKey = buildResourceNamespaceStorageKey(clusterId, resourceKey)
  return serializeNamespacesQuery(resolveResourceNamespaces(resourceNamespaces[storageKey]))
}

export function useResourceNamespaces(
  resourceKey: string,
  options?: { enabled?: boolean; syncUrl?: boolean },
) {
  const enabled = options?.enabled ?? true
  const syncUrl = options?.syncUrl ?? true
  const store = usePlatformScopeStore()
  const clusterId = store.clusterId
  const resourceNamespaces = store.resourceNamespaces ?? EMPTY_RESOURCE_NAMESPACES
  const setResourceNamespaces = store.setResourceNamespaces
  const [searchParams] = useSearchParams()

  const storageKey = clusterId ? buildResourceNamespaceStorageKey(clusterId, resourceKey) : null
  const storedSelection = storageKey ? resourceNamespaces[storageKey] : undefined
  const entrySelection = useMemo(
    () => (enabled && syncUrl && storageKey ? parseEntryUrlNamespaces(searchParams) : null),
    [enabled, searchParams, storageKey, syncUrl],
  )
  const entryKey =
    entrySelection && `${storageKey}::${serializeNamespacesQuery(entrySelection) ?? ''}`
  const appliedEntryKey = useRef<string | null>(null)
  const pendingSelection = entryKey !== appliedEntryKey.current ? entrySelection : null
  const selection = useMemo(
    () => (enabled ? (pendingSelection ?? resolveResourceNamespaces(storedSelection)) : 'all'),
    [enabled, pendingSelection, storedSelection],
  )
  const isAll = selection === 'all'
  const selectedList = useMemo(() => (selection === 'all' ? [] : selection), [selection])
  const namespacesParam = useMemo(
    () => (enabled ? serializeNamespacesQuery(selection) : null),
    [enabled, selection],
  )
  const defaultCreateNamespace = useMemo(
    () => (enabled && selectedList.length === 1 ? selectedList[0] : undefined),
    [enabled, selectedList],
  )

  const namespacesQuery = useQuery({
    ...namespaceQueries.list(toClusterScope(clusterId)),
    enabled: Boolean(clusterId) && enabled,
  })
  const availableNamespaces = useMemo(
    () => readableQueryData(namespacesQuery) ?? [],
    [namespacesQuery],
  )
  const setSelection = useCallback(
    (next: ResourceNamespaceSelection) => {
      if (!clusterId || !setResourceNamespaces) return
      setResourceNamespaces(clusterId, resourceKey, next)
    },
    [clusterId, resourceKey, setResourceNamespaces],
  )

  const selectSingle = useCallback(
    (ns: string) => {
      const trimmed = ns.trim()
      if (!trimmed) return
      setSelection([trimmed])
    },
    [setSelection],
  )

  useEffect(() => {
    if (!enabled || !clusterId || !setResourceNamespaces) return
    const nextEntrySelection = entryKey !== appliedEntryKey.current ? entrySelection : null
    appliedEntryKey.current = entryKey
    if (nextEntrySelection) {
      setResourceNamespaces(clusterId, resourceKey, nextEntrySelection)
      return
    }
    if (namespacesQuery.isError || availableNamespaces.length === 0) return
    const availableNames = new Set(availableNamespaces.map((item) => item.name))
    const fallback = availableNames.has(DEFAULT_PLATFORM_NAMESPACE)
      ? DEFAULT_PLATFORM_NAMESPACE
      : availableNamespaces[0].name

    if (storedSelection === undefined) {
      if (!availableNames.has(DEFAULT_PLATFORM_NAMESPACE)) {
        setResourceNamespaces(clusterId, resourceKey, [fallback])
      }
      return
    }

    if (Array.isArray(storedSelection) && storedSelection.length > 0) {
      const valid = storedSelection.filter((item) => availableNames.has(item))
      if (valid.length === storedSelection.length) return
      setResourceNamespaces(clusterId, resourceKey, valid.length > 0 ? valid : [fallback])
    }
  }, [
    availableNamespaces,
    clusterId,
    enabled,
    entryKey,
    entrySelection,
    namespacesQuery.isError,
    resourceKey,
    setResourceNamespaces,
    storedSelection,
  ])

  const contextValue = useMemo<ResourceNamespaceContextValue>(
    () => ({
      selectSingle,
      selectedKey: enabled ? namespacesParam : null,
    }),
    [enabled, namespacesParam, selectSingle],
  )

  return useMemo(
    () => ({
      clusterId,
      selection,
      selectedList,
      isAll,
      namespacesParam,
      defaultCreateNamespace,
      namespaces: availableNamespaces,
      namespacesLoading: namespacesQuery.isPending,
      setSelection,
      selectSingle,
      contextValue,
    }),
    [
      availableNamespaces,
      clusterId,
      contextValue,
      defaultCreateNamespace,
      isAll,
      namespacesParam,
      namespacesQuery.isPending,
      selectSingle,
      selectedList,
      selection,
      setSelection,
    ],
  )
}
