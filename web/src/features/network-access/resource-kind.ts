import type { MetadataTagTone } from '@/components/status-tag'
import type { LocaleCode } from '@/i18n'
import type { NetworkResourceKind } from '@opensoha/contracts/gen/ts/sohaapi'
import { isIpAddress, parseCidr } from './subnet-mapping'

export const NETWORK_RESOURCE_KINDS = [
  'ip',
  'cidr',
  'fqdn',
  'wildcard_domain',
] as const satisfies readonly NetworkResourceKind[]

export type ResourceTargetError =
  | 'bare-wildcard'
  | 'invalid-wildcard'
  | 'invalid-ip'
  | 'invalid-cidr'
  | 'invalid-fqdn'

const KIND_LABELS: Record<NetworkResourceKind, readonly [string, string]> = {
  ip: ['单 IP', 'Single IP'],
  cidr: ['IP 网段', 'CIDR subnet'],
  fqdn: ['精确域名', 'Exact FQDN'],
  wildcard_domain: ['泛域名', 'Wildcard domain'],
}

const KIND_TONES: Record<NetworkResourceKind, MetadataTagTone> = {
  ip: 'blue',
  cidr: 'cyan',
  fqdn: 'purple',
  wildcard_domain: 'gold',
}

const KIND_PLACEHOLDERS: Record<NetworkResourceKind, readonly [string, string]> = {
  ip: ['203.0.113.10', '203.0.113.10'],
  cidr: ['10.10.0.0/16', '10.10.0.0/16'],
  fqdn: ['git.corp.internal', 'git.corp.internal'],
  wildcard_domain: ['*.corp.internal', '*.corp.internal'],
}

const DNS_LABEL = '[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?'
const WILDCARD_DOMAIN = new RegExp(`^\\*\\.(?:${DNS_LABEL})(?:\\.${DNS_LABEL})*$`)
const FQDN = new RegExp(`^(?:${DNS_LABEL})(?:\\.${DNS_LABEL})*$`)

export function isNetworkResourceKind(value: string): value is NetworkResourceKind {
  return (NETWORK_RESOURCE_KINDS as readonly string[]).includes(value)
}

export function resourceKindLabel(kind: NetworkResourceKind, locale: LocaleCode): string {
  const labels = KIND_LABELS[kind] ?? [kind, kind]
  return locale === 'zh_CN' ? labels[0] : labels[1]
}

export function resourceKindTone(kind: NetworkResourceKind): MetadataTagTone {
  return KIND_TONES[kind] ?? 'default'
}

export function resourceKindPlaceholder(kind: NetworkResourceKind, locale: LocaleCode): string {
  const placeholders = KIND_PLACEHOLDERS[kind] ?? ['', '']
  return locale === 'zh_CN' ? placeholders[0] : placeholders[1]
}

export function isWildcardDomainTarget(target: string): boolean {
  const trimmed = target.trim()
  return trimmed !== '*' && WILDCARD_DOMAIN.test(trimmed)
}

export function validateResourceTarget(
  kind: NetworkResourceKind,
  target: string,
): ResourceTargetError | null {
  const trimmed = target.trim()
  if (!trimmed) return null
  if (kind === 'wildcard_domain') {
    if (trimmed === '*') return 'bare-wildcard'
    return WILDCARD_DOMAIN.test(trimmed) ? null : 'invalid-wildcard'
  }
  if (kind === 'ip') return isIpAddress(trimmed) ? null : 'invalid-ip'
  if (kind === 'cidr') return parseCidr(trimmed) ? null : 'invalid-cidr'
  if (kind === 'fqdn') return FQDN.test(trimmed) ? null : 'invalid-fqdn'
  return null
}
