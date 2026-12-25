import { create } from 'zustand'
import { persist } from 'zustand/middleware'
import {
  buildResourceNamespaceStorageKey,
  resolveResourceNamespaces,
  type ResourceNamespaceSelection,
} from './platform-namespace-helpers'

export * from './platform-namespace-helpers'

interface PlatformScopeState {
  clusterId: string | null
  namespace: string | null
  resourceNamespaces: Record<string, ResourceNamespaceSelection>
  setClusterId: (id: string | null) => void
  setNamespace: (ns: string | null) => void
  setResourceNamespaces: (
    clusterId: string | null,
    resourceKey: string,
    selection: ResourceNamespaceSelection,
  ) => void
}

export const usePlatformScopeStore = create<PlatformScopeState>()(
  persist(
    (set) => ({
      clusterId: null,
      namespace: null,
      resourceNamespaces: {},
      setClusterId: (clusterId) => set({ clusterId, namespace: null }),
      setNamespace: (namespace) => set({ namespace }),
      setResourceNamespaces: (clusterId, resourceKey, selection) => {
        const normalizedClusterId = clusterId?.trim()
        const normalizedKey = resourceKey.trim()
        if (!normalizedClusterId || !normalizedKey) return
        const resolved = resolveResourceNamespaces(selection)
        const storageKey = buildResourceNamespaceStorageKey(normalizedClusterId, normalizedKey)
        set((state) => ({
          resourceNamespaces: {
            ...(state.resourceNamespaces ?? {}),
            [storageKey]: resolved,
          },
        }))
      },
    }),
    {
      name: 'soha-scope',
      version: 2,
      migrate: (persistedState) => {
        const prev = (persistedState ?? {}) as Partial<PlatformScopeState>
        return {
          ...prev,
          clusterId: prev.clusterId ?? null,
          namespace: prev.namespace ?? null,
          resourceNamespaces: prev.resourceNamespaces ?? {},
        } as PlatformScopeState
      },
    },
  ),
)
