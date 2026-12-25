import type { MonitoringQuery } from './types'

export const monitoringKeys = {
  all: ['platform', 'node-metrics'] as const,
  view: (
    principal: string,
    permissionSignature: string,
    clusterId: string,
    input: MonitoringQuery,
  ) => [...monitoringKeys.all, principal, permissionSignature, { clusterId, ...input }] as const,
}
