import type { components } from '@opensoha/contracts/gen/ts/sohaapi'
export type MonitoringView = components['schemas']['NodeMetricsView']
export type MonitoringNode = components['schemas']['ResourceMonitoringNode']
export type MonitoringPanel = components['schemas']['ResourceMonitoringPanel']
export type MonitoringSeries = components['schemas']['ResourceMonitoringSeries']
export interface MonitoringQuery {
  node?: string
  from?: string
  to?: string
  rangeMinutes: number
  stepSeconds: number
}
