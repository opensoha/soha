import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { useAuthStore } from '@/stores/auth-store'
import { readableQueryData } from '@/utils/query-feedback'
import { monitoringQueries } from '../node-metrics/queries'
import { NODE_LIST_METRIC_MINUTES, indexNodeMetrics } from './node-list-model'

export function useNodeMonitoring(
  clusterId: string | null,
  node?: string,
  rangeMinutes = NODE_LIST_METRIC_MINUTES,
  interval: number | false | ((query: { state: { status: string } }) => number | false) = 15000,
) {
  const principal = useAuthStore((s) => s.user?.userId || '')
  const permissions = usePermissionSnapshot()
  const snapshot = readableQueryData(permissions)?.data
  const canRead =
    hasPermission(snapshot, 'platform.nodes.view') &&
    hasPermission(snapshot, 'platform.nodes.metrics.view')
  const signature = `${(snapshot?.permissionKeys ?? []).slice().sort().join(',')}@${permissions.dataUpdatedAt}`
  const query = useQuery({
    ...monitoringQueries.view(principal, signature, clusterId ?? '', {
      node,
      rangeMinutes,
      stepSeconds: rangeMinutes > 360 ? 300 : 60,
    }),
    enabled: Boolean(clusterId) && canRead,
    refetchInterval: interval,
  })
  const data = canRead && !query.isError ? readableQueryData(query) : undefined
  const metrics = useMemo(() => indexNodeMetrics(data, clusterId), [data, clusterId])
  return { query, canRead, metrics }
}
