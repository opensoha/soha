import type { NetworkVPNSubnetMapping } from '@opensoha/contracts/gen/ts/sohaapi'

export interface ParsedCidr {
  family: 4 | 6
  prefix: number
  address: string
  start: bigint
  end: bigint
}

export type SubnetMappingError =
  | 'invalid-real-cidr'
  | 'invalid-virtual-cidr'
  | 'family-mismatch'
  | 'prefix-mismatch'

export interface SubnetMappingCheck {
  error?: SubnetMappingError
  fakeIpCollision: boolean
}

const IPV4_PART = /^(?:0|[1-9]\d{0,2})$/

export function isIpv4(value: string): boolean {
  const parts = value.trim().split('.')
  return parts.length === 4 && parts.every((part) => IPV4_PART.test(part) && Number(part) <= 255)
}

export function isIpv6(value: string): boolean {
  const trimmed = value.trim()
  if (!trimmed.includes(':') || !/^[0-9a-fA-F:.]+$/.test(trimmed)) return false
  try {
    new URL(`http://[${trimmed}]/`)
    return true
  } catch {
    return false
  }
}

export function isIpAddress(value: string): boolean {
  return isIpv4(value) || isIpv6(value)
}

function ipv4ToBigInt(value: string): bigint {
  return value
    .trim()
    .split('.')
    .reduce((result, part) => (result << 8n) + BigInt(Number(part)), 0n)
}

function ipv6ToBigInt(value: string): bigint | null {
  let text = value.trim()
  const lastColon = text.lastIndexOf(':')
  const tail = text.slice(lastColon + 1)
  if (tail.includes('.')) {
    if (!isIpv4(tail)) return null
    const octets = tail.split('.').map(Number)
    const high = ((octets[0]! << 8) | octets[1]!).toString(16)
    const low = ((octets[2]! << 8) | octets[3]!).toString(16)
    text = `${text.slice(0, lastColon + 1)}${high}:${low}`
  }
  const halves = text.split('::')
  if (halves.length > 2) return null
  const left = halves[0] ? halves[0].split(':') : []
  const right = halves.length === 2 && halves[1] ? halves[1].split(':') : []
  if (halves.length === 1 && left.length !== 8) return null
  const fill = 8 - left.length - right.length
  if (halves.length === 2 && fill < 1) return null
  const groups = [...left, ...Array.from({ length: fill }, () => '0'), ...right]
  if (groups.length !== 8 || groups.some((group) => !/^[0-9a-fA-F]{1,4}$/.test(group))) {
    return null
  }
  return groups.reduce((result, group) => (result << 16n) + BigInt(parseInt(group, 16)), 0n)
}

function cidrRange(
  address: string,
  prefix: number,
  bits: number,
  toBigInt: (value: string) => bigint | null,
): { start: bigint; end: bigint } | null {
  const value = toBigInt(address)
  if (value == null) return null
  const hostBits = BigInt(bits - prefix)
  const mask = ((1n << BigInt(prefix)) - 1n) << hostBits
  const start = value & mask
  const end = start | ((1n << hostBits) - 1n)
  return { start, end }
}

export function parseCidr(value: string): ParsedCidr | null {
  const trimmed = value.trim()
  const slash = trimmed.indexOf('/')
  if (slash <= 0 || trimmed.indexOf('/', slash + 1) !== -1) return null
  const address = trimmed.slice(0, slash)
  const prefixText = trimmed.slice(slash + 1)
  if (!/^\d{1,3}$/.test(prefixText)) return null
  const prefix = Number(prefixText)
  if (isIpv4(address) && prefix <= 32) {
    const range = cidrRange(address, prefix, 32, (part) => ipv4ToBigInt(part))
    return range && { family: 4, prefix, address, ...range }
  }
  if (isIpv6(address) && prefix <= 128) {
    const range = cidrRange(address, prefix, 128, ipv6ToBigInt)
    return range && { family: 6, prefix, address, ...range }
  }
  return null
}

export function cidrsOverlap(left: ParsedCidr, right: ParsedCidr): boolean {
  return left.family === right.family && left.start <= right.end && right.start <= left.end
}

const FAKE_IP_START = ipv4ToBigInt('198.18.0.0')
const FAKE_IP_END = ipv4ToBigInt('198.19.255.255')

export function isFakeIpCidr(value: string): boolean {
  const parsed = typeof value === 'string' ? parseCidr(value) : null
  return (
    parsed != null &&
    parsed.family === 4 &&
    parsed.start <= FAKE_IP_END &&
    FAKE_IP_START <= parsed.end
  )
}

export function checkSubnetMapping(realCidr: string, virtualCidr: string): SubnetMappingCheck {
  const real = parseCidr(realCidr)
  const virtual = parseCidr(virtualCidr)
  const fakeIpCollision = isFakeIpCidr(realCidr) || isFakeIpCidr(virtualCidr)
  if (!real) return { error: 'invalid-real-cidr', fakeIpCollision }
  if (!virtual) return { error: 'invalid-virtual-cidr', fakeIpCollision }
  if (real.family !== virtual.family) return { error: 'family-mismatch', fakeIpCollision }
  if (real.prefix !== virtual.prefix) return { error: 'prefix-mismatch', fakeIpCollision }
  return { fakeIpCollision }
}

export function findVirtualCidrConflict(
  mappings: ReadonlyArray<{ realCidr?: string; virtualCidr?: string }> | undefined,
  index: number,
): number | null {
  const current = parseCidr(mappings?.[index]?.virtualCidr ?? '')
  if (!current) return null
  for (let candidate = 0; candidate < (mappings?.length ?? 0); candidate += 1) {
    if (candidate === index) continue
    const other = parseCidr(mappings?.[candidate]?.virtualCidr ?? '')
    if (other && cidrsOverlap(current, other)) return candidate
  }
  return null
}

export interface SubnetMappingInput {
  siteId?: string
  realCidr?: string
  virtualCidr?: string
  primaryForRawCidr?: boolean
  description?: string
}

export function normalizeSubnetMappings(
  mappings: ReadonlyArray<SubnetMappingInput> | undefined,
): NetworkVPNSubnetMapping[] {
  const normalized: NetworkVPNSubnetMapping[] = []
  for (const mapping of mappings ?? []) {
    const realCidr = (mapping.realCidr ?? '').trim()
    const virtualCidr = (mapping.virtualCidr ?? '').trim()
    if (!parseCidr(realCidr) || !parseCidr(virtualCidr)) continue
    if (checkSubnetMapping(realCidr, virtualCidr).error) continue
    const siteId = (mapping.siteId ?? '').trim()
    const description = (mapping.description ?? '').trim()
    normalized.push({
      siteId,
      realCidr,
      virtualCidr,
      ...(mapping.primaryForRawCidr ? { primaryForRawCidr: true } : {}),
      ...(description ? { description } : {}),
    })
  }
  return normalized
}
