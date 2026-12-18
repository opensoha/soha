import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { listTLSCertificates, retryTLSCertificate, type TLSFilters } from './api'
import {
  observationDuration,
  retryStage,
  tlsItemKey,
  type RetryAttempt,
  type RetryTarget,
} from './model'

const tlsKeys = {
  lists: (clusterId: string) => ['network', 'tls-certificates', 'list', clusterId] as const,
  observation: (attempt: RetryAttempt, visibility: string) =>
    [
      'network',
      'tls-certificates',
      'observation',
      attempt.target.clusterId,
      visibility,
      attempt.target.item.manager.uid,
      attempt.submittedAt,
    ] as const,
}

export function tlsCertificateQuery(clusterId: string, filters: TLSFilters, visibility: string) {
  return queryOptions({
    queryKey: [...tlsKeys.lists(clusterId), visibility, filters] as const,
    queryFn: ({ signal }) => listTLSCertificates(clusterId, filters, signal),
    enabled: Boolean(clusterId),
    retry: false,
  })
}

export function invalidateTLSCertificates(client: QueryClient, clusterId: string) {
  return client.invalidateQueries({ queryKey: tlsKeys.lists(clusterId) })
}

export function retryTLSCertificateMutation(client: QueryClient) {
  return {
    retry: false,
    mutationFn: ({ clusterId, item }: RetryTarget) =>
      retryTLSCertificate(clusterId, item.manager.namespace, item.manager.name, {
        uid: item.manager.uid,
        resourceVersion: item.manager.resourceVersion,
        secretName: item.secretName,
      }),
    onSuccess: (_: unknown, { clusterId }: RetryTarget) => {
      void invalidateTLSCertificates(client, clusterId)
    },
  }
}

export function tlsRetryObservationQuery(
  attempt: RetryAttempt,
  hidden: boolean,
  visibility: string,
) {
  const { clusterId, item, source } = attempt.target
  return queryOptions({
    queryKey: tlsKeys.observation(attempt, visibility),
    queryFn: async ({ signal }) => {
      let cursor: string | undefined
      for (let page = 0; page < 5; page += 1) {
        const result = await listTLSCertificates(
          clusterId,
          {
            sourceKind: source.kind,
            sourceName: source.name,
            namespaces: source.namespace,
            limit: 100,
            cursor,
          },
          signal,
        )
        const observed = result.items.find(
          (candidate) => tlsItemKey(candidate) === tlsItemKey(item),
        )
        if (observed || !result.nextCursor || result.nextCursor === cursor) {
          return {
            item: observed,
            observedAt: result.observedAt,
            incomplete: result.partial || !result.certificateLifecycle || !observed,
          }
        }
        cursor = result.nextCursor
      }
      return { incomplete: true }
    },
    retry: false,
    refetchOnWindowFocus: false,
    refetchInterval: (query) => {
      const stage = retryStage(attempt, query.state.data)
      if (
        hidden ||
        query.state.status === 'error' ||
        Date.now() >= attempt.submittedAt + observationDuration ||
        stage === 'new_secret' ||
        stage === 'failed'
      )
        return false
      return 5_000
    },
  })
}
