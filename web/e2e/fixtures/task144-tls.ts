import type { components } from '@opensoha/contracts/gen/ts/sohaapi'

export type TLSItem = components['schemas']['KubernetesTLSCertificateItem']
export type TLSPage = components['schemas']['KubernetesTLSCertificatePage']
export type TLSSource = components['schemas']['KubernetesTLSCertificateSource']
export type TLSQueryScope = {
  clusterId: string
  kind: TLSSource['kind']
  namespace: string
  name: string
}

export function tlsQueryPath(scope: TLSQueryScope) {
  return `/api/v1/clusters/${encodeURIComponent(scope.clusterId)}/network/tls-certificates`
}

export function matchesTLSQuery(url: URL, scope: TLSQueryScope) {
  return (
    url.pathname === tlsQueryPath(scope) &&
    url.searchParams.get('namespaces') === scope.namespace &&
    url.searchParams.get('sourceKind') === scope.kind &&
    url.searchParams.get('sourceName') === scope.name
  )
}

export function tlsItem(
  scope: TLSQueryScope,
  args: {
    secretName: string
    hosts?: string[]
    listener?: string
    secretReadable?: boolean
    certificate?: Partial<NonNullable<TLSItem['certificate']>>
    state?: TLSItem['state']
    manager?: TLSItem['manager']
    managerStatus?: TLSItem['managerStatus']
    canRetry?: boolean
  },
): TLSItem {
  const secretReadable = args.secretReadable ?? true
  const source: TLSSource = {
    kind: scope.kind,
    namespace: scope.namespace,
    name: scope.name,
    referenceGrant: 'same_namespace',
    ...(args.listener ? { listener: args.listener } : {}),
    ...(args.hosts?.length ? { hosts: args.hosts } : {}),
  }
  return {
    namespace: scope.namespace,
    secretName: args.secretName,
    sources: [source],
    secretReadable,
    ...(secretReadable
      ? {
          secretType: 'kubernetes.io/tls',
          certificate: {
            name: args.secretName,
            namespace: scope.namespace,
            status: 'available',
            selfSigned: true,
            notBefore: '2026-01-01T00:00:00Z',
            notAfter: '2027-02-01T00:00:00Z',
            ...args.certificate,
          },
        }
      : {}),
    ...(args.manager ? { manager: args.manager } : {}),
    managerStatus: args.managerStatus ?? 'unmanaged',
    state: args.state ?? 'unknown',
    canRetry: args.canRetry ?? false,
  }
}

export function tlsPage(items: TLSItem[], overrides: Partial<TLSPage> = {}): TLSPage {
  return {
    items,
    total: items.length,
    totalReferences: items.reduce((total, item) => total + item.sources.length, 0),
    failed: items.filter((item) => item.state === 'failed').length,
    expiring30: 0,
    expiring7: 0,
    certificateLifecycle: false,
    observedAt: '2026-11-02T01:00:00Z',
    partial: false,
    ...overrides,
  }
}
