export type ComputeSortOrder = 'asc' | 'desc'

export interface ComputeSortState {
  sortBy?: string
  sortOrder?: ComputeSortOrder
}

/** Map current sort state onto Antd Table column `sortOrder`. */
export function antdSortOrder(
  sortBy: string | undefined,
  sortOrder: ComputeSortOrder | undefined,
  columnKey: string,
): 'ascend' | 'descend' | null {
  if (!sortBy || sortBy !== columnKey || !sortOrder) return null
  return sortOrder === 'asc' ? 'ascend' : 'descend'
}

/** Extract normalized `{ sortBy, sortOrder }` from an Antd Table `onChange` sorter argument. */
export function extractTableSort(sorter: unknown): ComputeSortState {
  const entry = Array.isArray(sorter) ? sorter[0] : sorter
  if (!entry || typeof entry !== 'object') return {}
  const record = entry as {
    order?: string | null
    columnKey?: string | number
    field?: string | number | Array<string | number>
  }
  if (record.order !== 'ascend' && record.order !== 'descend') return {}
  const rawKey =
    record.columnKey ?? (Array.isArray(record.field) ? record.field.join('.') : record.field)
  const sortBy = rawKey == null ? '' : String(rawKey).trim()
  if (!sortBy) return {}
  return {
    sortBy,
    sortOrder: record.order === 'ascend' ? 'asc' : 'desc',
  }
}

const SEVERITY_RANK: Record<string, number> = {
  failed: 0,
  error: 0,
  critical: 0,
  offline: 0,
  unavailable: 0,
  agent_failed: 0,
  timeout: 0,
  callback_timeout: 0,
  conflict: 0,
  warning: 1,
  degraded: 1,
  stale: 1,
  never_synced: 1,
  unknown: 1,
  pending: 1,
  creating: 1,
  starting: 1,
  stopping: 1,
  restarting: 1,
  migrating: 1,
  provisioning: 1,
  provisioned_waiting_agent: 1,
  agent_bootstrapping: 1,
  syncing: 1,
  downloading: 1,
  queued: 1,
  canceling: 1,
  stopped: 2,
  shutoff: 2,
  paused: 2,
  disabled: 2,
  inactive: 2,
  draft: 2,
  exited: 2,
  defined: 2,
  vm_ready: 2,
  agent_registered: 2,
  normal: 3,
  healthy: 3,
  active: 3,
  running: 3,
  online: 3,
  ready: 3,
  docker_ready: 3,
  available: 3,
  completed: 3,
  succeeded: 3,
}

/** Semantic severity rank (lower = more severe / abnormal first on ascending sort). */
export function computeSeverityRank(value?: string): number {
  const key = String(value ?? '')
    .trim()
    .toLowerCase()
  return Object.prototype.hasOwnProperty.call(SEVERITY_RANK, key) ? SEVERITY_RANK[key] : 4
}
