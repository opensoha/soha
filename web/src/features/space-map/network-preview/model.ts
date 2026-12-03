export type Translate = (chinese: string, english: string) => string

const NODE_KINDS = ['gateway', 'firewall', 'switch', 'access-point'] as const
const NODE_STATUSES = ['configured', 'planned'] as const

export interface NetworkNode {
  id: string
  name: string
  kind: (typeof NODE_KINDS)[number]
  status: (typeof NODE_STATUSES)[number]
  x: number
  y: number
}

interface NetworkLink {
  id: string
  sourceId: string
  targetId: string
  label: string
}

export interface NetworkGraph {
  version: 1
  nodes: NetworkNode[]
  links: NetworkLink[]
}

export const IMPORT_LIMIT = 64 * 1024
export const NAME_LIMIT = 64
export const X_RANGE = { min: 16, max: 84 }
export const Y_RANGE = { min: 12, max: 88 }
const NODE_LIMIT = 24
const LINK_LIMIT = 48

const coreSwitch: NetworkNode = {
  id: 'core-switch', name: 'HQ-Core-SW01', kind: 'switch', status: 'configured', x: 50, y: 61,
}

export const SAMPLE_GRAPH: NetworkGraph = {
  version: 1,
  nodes: [
    { id: 'gateway-01', name: 'HQ-Gateway-01', kind: 'gateway', status: 'configured', x: 50, y: 14 },
    { id: 'firewall-01', name: 'HQ-Firewall-01', kind: 'firewall', status: 'configured', x: 50, y: 37 },
    coreSwitch,
    { id: 'access-switch-01', name: 'HQ-Access-SW01', kind: 'switch', status: 'configured', x: 27, y: 84 },
    { id: 'access-point-01', name: 'HQ-AP-01', kind: 'access-point', status: 'planned', x: 73, y: 84 },
  ],
  links: [
    { id: 'gateway-firewall', sourceId: 'gateway-01', targetId: 'firewall-01', label: '10 GbE' },
    { id: 'firewall-core', sourceId: 'firewall-01', targetId: 'core-switch', label: '10 GbE' },
    { id: 'core-access', sourceId: 'core-switch', targetId: 'access-switch-01', label: '802.1Q' },
    { id: 'core-wifi', sourceId: 'core-switch', targetId: 'access-point-01', label: 'PoE' },
  ],
}

const importNode: NetworkNode = {
  id: 'access-point-02', name: 'HQ-AP-02', kind: 'access-point', status: 'planned', x: 81, y: 37,
}

export const IMPORT_EXAMPLE = JSON.stringify({
  version: 1,
  nodes: [{ ...coreSwitch, name: 'HQ-Core-SW01-B1' }, importNode],
  links: [{ id: 'core-wifi-02', sourceId: 'core-switch', targetId: importNode.id, label: 'PoE' }],
}, null, 2)

export const CONFLICT_EXAMPLE = JSON.stringify({
  version: 1,
  nodes: [importNode, { ...importNode, name: 'HQ-AP-Duplicate' }],
  links: [{ id: 'unknown-uplink', sourceId: 'unknown-switch', targetId: importNode.id, label: 'PoE' }],
}, null, 2)

export function machineRoomLocation(id: string) {
  return ['core-switch', 'gateway-01', 'firewall-01'].includes(id)
    ? `/space/machine-room?floorId=room-demo-b1&placementId=${encodeURIComponent(id)}`
    : undefined
}

function recordWithKeys(value: unknown, keys: readonly string[]): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value) &&
    Object.keys(value).length === keys.length && keys.every((key) => Object.hasOwn(value, key))
}

function isId(value: unknown): value is string {
  return typeof value === 'string' && /^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$/.test(value)
}

function isLabel(value: unknown, maxLength: number): value is string {
  return typeof value === 'string' && value.trim().length > 0 && value.trim().length <= maxLength &&
    !/[\r\n\t]/.test(value)
}

function isOneOf<T extends string>(value: unknown, allowed: readonly T[]): value is T {
  return allowed.some((item) => item === value)
}

export function validCoordinate(value: unknown, range: { min: number; max: number }): value is number {
  return typeof value === 'number' && Number.isInteger(value) && value >= range.min && value <= range.max
}

function upsert<T extends { id: string }>(existing: T[], incoming: T[]) {
  const items = new Map(existing.map((item) => [item.id, item]))
  incoming.forEach((item) => items.set(item.id, item))
  return Array.from(items.values())
}

function changes<T extends { id: string }>(existing: T[], incoming: T[]) {
  const previous = new Map(existing.map((item) => [item.id, item]))
  return {
    added: incoming.filter((item) => !previous.has(item.id)),
    updated: incoming.filter((item) =>
      previous.has(item.id) && JSON.stringify(previous.get(item.id)) !== JSON.stringify(item)),
  }
}

export function validateNetworkImport(raw: string, base: NetworkGraph | undefined, text: Translate) {
  if (raw.length > IMPORT_LIMIT || new TextEncoder().encode(raw).length > IMPORT_LIMIT) {
    return { issues: [text('JSON 超过 64 KB。', 'JSON exceeds 64 KB.')] }
  }

  let input: unknown
  try {
    input = JSON.parse(raw)
  } catch {
    return { issues: [text('无法解析 JSON。请检查引号、逗号和括号。', 'Invalid JSON. Check quotation marks, commas and brackets.')] }
  }

  if (!recordWithKeys(input, ['version', 'nodes', 'links']) || input.version !== 1 ||
    !Array.isArray(input.nodes) || !Array.isArray(input.links)) {
    return { issues: [text('需要 version 为 1，并包含 nodes 和 links 数组。', 'Expected version 1 and arrays named nodes and links.')] }
  }
  if (input.nodes.length > NODE_LIMIT || input.links.length > LINK_LIMIT) {
    return {
      issues: [text(
        `每个站点最多包含 ${NODE_LIMIT} 台设备和 ${LINK_LIMIT} 条链路。`,
        `A site supports up to ${NODE_LIMIT} devices and ${LINK_LIMIT} links.`,
      )],
    }
  }

  const issues: string[] = []
  const nodes: NetworkNode[] = []
  const links: NetworkLink[] = []
  const nodeIds = new Set<string>()
  const linkIds = new Set<string>()

  input.nodes.forEach((node: unknown, index: number) => {
    const row = `nodes[${index}]`
    if (!recordWithKeys(node, ['id', 'name', 'kind', 'status', 'x', 'y']) ||
      !isId(node.id) || !isLabel(node.name, NAME_LIMIT) ||
      !isOneOf(node.kind, NODE_KINDS) || !isOneOf(node.status, NODE_STATUSES)) {
      issues.push(text(`${row} 的设备字段无效。`, `${row} has invalid device fields.`))
      return
    }
    if (nodeIds.has(node.id)) {
      issues.push(text(`设备 ID 重复：${node.id}。`, `Duplicate device ID: ${node.id}.`))
      return
    }
    nodeIds.add(node.id)
    if (!validCoordinate(node.x, X_RANGE) || !validCoordinate(node.y, Y_RANGE)) {
      issues.push(text(
        `${node.id} 的坐标无效，X 须为 ${X_RANGE.min}–${X_RANGE.max}、Y 须为 ${Y_RANGE.min}–${Y_RANGE.max} 的整数。`,
        `${node.id} needs integer coordinates in X ${X_RANGE.min}–${X_RANGE.max} and Y ${Y_RANGE.min}–${Y_RANGE.max}.`,
      ))
      return
    }
    nodes.push({ id: node.id, name: node.name.trim(), kind: node.kind, status: node.status, x: node.x, y: node.y })
  })

  input.links.forEach((link: unknown, index: number) => {
    const row = `links[${index}]`
    if (!recordWithKeys(link, ['id', 'sourceId', 'targetId', 'label']) ||
      !isId(link.id) || !isId(link.sourceId) || !isId(link.targetId) || !isLabel(link.label, 40)) {
      issues.push(text(`${row} 的链路字段无效。`, `${row} has invalid link fields.`))
      return
    }
    if (linkIds.has(link.id)) {
      issues.push(text(`链路 ID 重复：${link.id}。`, `Duplicate link ID: ${link.id}.`))
      return
    }
    linkIds.add(link.id)
    if (link.sourceId === link.targetId) {
      issues.push(text(`链路 ${link.id} 的两个端点相同。`, `Link ${link.id} connects a device to itself.`))
      return
    }
    links.push({ id: link.id, sourceId: link.sourceId, targetId: link.targetId, label: link.label.trim() })
  })

  const mergedNodes = upsert(base?.nodes ?? [], nodes)
  const mergedLinks = upsert(base?.links ?? [], links)
  const mergedIds = new Set(mergedNodes.map((node) => node.id))
  links.forEach((link) => {
    for (const endpoint of [link.sourceId, link.targetId]) {
      if (!mergedIds.has(endpoint)) {
        issues.push(text(
          `链路 ${link.id} 引用了不存在的设备 ${endpoint}。`,
          `Link ${link.id} refers to missing device ${endpoint}.`,
        ))
      }
    }
  })
  if (mergedNodes.length > NODE_LIMIT || mergedLinks.length > LINK_LIMIT) {
    issues.push(text(
      `合并后最多允许 ${NODE_LIMIT} 台设备和 ${LINK_LIMIT} 条链路。`,
      `The merged site is limited to ${NODE_LIMIT} devices and ${LINK_LIMIT} links.`,
    ))
  }

  if (issues.length > 0) return { issues }
  const graph: NetworkGraph = { version: 1, nodes: mergedNodes, links: mergedLinks }
  return {
    graph,
    nodeChanges: changes(base?.nodes ?? [], nodes),
    linkChanges: changes(base?.links ?? [], links),
  }
}

type StorageState = 'sample' | 'saved' | 'corrupt' | 'unavailable'

export interface NetworkStorage {
  graph: NetworkGraph
  state: StorageState
  raw?: string | null
}

export function storageKey(userId: string) {
  return `soha.space-network-preview.v1:${userId}`
}

export function loadNetwork(userId: string): NetworkStorage {
  try {
    const raw = window.localStorage.getItem(storageKey(userId))
    if (raw === null) return { graph: SAMPLE_GRAPH, state: 'sample', raw }
    const result = validateNetworkImport(raw, undefined, (_zh, en) => en)
    return result.graph
      ? { graph: result.graph, state: 'saved', raw }
      : { graph: SAMPLE_GRAPH, state: 'corrupt', raw }
  } catch {
    return { graph: SAMPLE_GRAPH, state: 'unavailable' }
  }
}
