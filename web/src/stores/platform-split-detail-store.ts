import { create } from 'zustand'
import { useAuthStore } from './auth-store'
import { usePlatformScopeStore } from './platform-scope-store'

export interface SplitDetailLocation {
  pathname: string
  search: string
  hash: string
}

interface SplitDetailEntry extends SplitDetailLocation {
  key: string
}

export interface ArmSplitDetailOptions {
  fromPathname?: string | null
  fromList?: boolean
  clusterId?: string | null
  sessionGeneration?: number | null
}

interface PlatformSplitDetailState {
  background: SplitDetailLocation | null
  detailPathname: string | null
  detailSearch: string
  clusterId: string | null
  sessionGeneration: number | null
  history: SplitDetailEntry[]
  historyIndex: number
  armedTarget: string | null
  armedFromPathname: string | null
  armedFromList: boolean
  armedClusterId: string | null
  armedSessionGeneration: number | null
  arm: (targetPath: string, options?: ArmSplitDetailOptions) => void
  activate: (
    background: SplitDetailLocation,
    detail: SplitDetailEntry,
    meta: { clusterId: string | null; sessionGeneration: number | null },
  ) => void
  syncDetail: (detail: SplitDetailEntry, navigationType: 'POP' | 'PUSH' | 'REPLACE') => void
  clearArmed: () => void
  clear: () => void
}

const INITIAL_SPLIT_STATE = {
  background: null as SplitDetailLocation | null,
  detailPathname: null as string | null,
  detailSearch: '',
  clusterId: null as string | null,
  sessionGeneration: null as number | null,
  history: [] as SplitDetailEntry[],
  historyIndex: -1,
  armedTarget: null as string | null,
  armedFromPathname: null as string | null,
  armedFromList: false,
  armedClusterId: null as string | null,
  armedSessionGeneration: null as number | null,
}

export function normalizeSplitPathname(path: string): string {
  const raw = path.split(/[?#]/, 1)[0]
  try {
    return decodeURIComponent(raw)
  } catch {
    return raw
  }
}

function splitDetailResourceKey(detail: SplitDetailEntry): string {
  const namespace = new URLSearchParams(detail.search).get('namespace')?.trim() ?? ''
  return `${normalizeSplitPathname(detail.pathname)}?${namespace}`
}

export function previousSplitDetailOffset(
  history: readonly SplitDetailEntry[],
  index: number,
): number {
  const current = history[index]
  if (!current) return 0
  const currentResource = splitDetailResourceKey(current)
  for (let previous = index - 1; previous >= 0; previous--) {
    if (splitDetailResourceKey(history[previous]) !== currentResource) return previous - index
  }
  return 0
}

export const usePlatformSplitDetailStore = create<PlatformSplitDetailState>((set, get) => ({
  ...INITIAL_SPLIT_STATE,
  arm: (targetPath, options) => {
    const armedTarget = targetPath.split(/[?#]/, 1)[0]
    const armedFromPathname = options?.fromPathname ?? null
    const armedFromList = options?.fromList ?? true
    const armedClusterId =
      options && 'clusterId' in options
        ? (options.clusterId ?? null)
        : (usePlatformScopeStore?.getState?.()?.clusterId ?? null)
    const armedSessionGeneration =
      options && 'sessionGeneration' in options
        ? (options.sessionGeneration ?? null)
        : (useAuthStore?.getState?.()?.sessionGeneration ?? null)
    set({
      armedTarget,
      armedFromPathname,
      armedFromList,
      armedClusterId,
      armedSessionGeneration,
    })
  },
  activate: (background, detail, meta) => {
    set({
      background,
      detailPathname: detail.pathname,
      detailSearch: detail.search,
      clusterId: meta.clusterId,
      sessionGeneration: meta.sessionGeneration,
      history: [detail],
      historyIndex: 0,
      armedTarget: null,
      armedFromPathname: null,
      armedFromList: false,
      armedClusterId: null,
      armedSessionGeneration: null,
    })
  },
  syncDetail: (detail, navigationType) => {
    const current = get()
    let history = current.history
    let historyIndex = current.historyIndex
    if (navigationType === 'POP') {
      historyIndex = history.findIndex((entry) => entry.key === detail.key)
      if (historyIndex < 0) {
        history = [detail]
        historyIndex = 0
      }
    } else if (navigationType === 'REPLACE') {
      history = history.map((entry, index) => (index === historyIndex ? detail : entry))
    } else {
      history = [...history.slice(0, historyIndex + 1), detail]
      historyIndex = history.length - 1
    }
    set({
      detailPathname: detail.pathname,
      detailSearch: detail.search,
      history,
      historyIndex,
      armedTarget: null,
      armedFromPathname: null,
      armedFromList: false,
      armedClusterId: null,
      armedSessionGeneration: null,
    })
  },
  clearArmed: () => {
    const current = get()
    if (
      current.armedTarget === null &&
      current.armedFromPathname === null &&
      !current.armedFromList &&
      current.armedClusterId === null &&
      current.armedSessionGeneration === null
    ) {
      return
    }
    set({
      armedTarget: null,
      armedFromPathname: null,
      armedFromList: false,
      armedClusterId: null,
      armedSessionGeneration: null,
    })
  },
  clear: () => {
    const current = get()
    if (
      current.background === null &&
      current.detailPathname === null &&
      current.detailSearch === '' &&
      current.clusterId === null &&
      current.sessionGeneration === null &&
      current.history.length === 0 &&
      current.armedTarget === null &&
      current.armedFromPathname === null &&
      !current.armedFromList &&
      current.armedClusterId === null &&
      current.armedSessionGeneration === null
    ) {
      return
    }
    set(INITIAL_SPLIT_STATE)
  },
}))

export function armPlatformSplitDetail(
  to: string,
  event?: {
    metaKey?: boolean
    ctrlKey?: boolean
    shiftKey?: boolean
    altKey?: boolean
    button?: number
    currentTarget?: EventTarget | null
  },
  fromPathname?: string | null,
) {
  if (
    event &&
    (event.metaKey ||
      event.ctrlKey ||
      event.shiftKey ||
      event.altKey ||
      (typeof event.button === 'number' && event.button !== 0))
  ) {
    return
  }
  const fromList =
    event?.currentTarget instanceof Element
      ? !event.currentTarget.closest('.soha-split-card-drawer, .soha-split-card-drawer-floating')
      : true
  usePlatformSplitDetailStore.getState().arm(to, { fromPathname, fromList })
}
