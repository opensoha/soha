import { describe, expect, it } from 'vitest'
import { validateRouteDefinitions } from '@/routes/definitions'
import { observabilityRouteManifests } from './routes'

describe('observability route manifests', () => {
  it('preserves canonical paths without duplicates or legacy aliases', () => {
    const routes = observabilityRouteManifests.flatMap((manifest) => [...manifest])
    expect(validateRouteDefinitions(routes)).toEqual([])
    const paths = routes.map((route) => route.meta.path)
    expect(new Set(paths).size).toBe(paths.length)
    expect(paths).not.toContain('/monitoring-workbench/explore')
    expect(paths.some((path) => path.startsWith('/observability'))).toBe(false)
    expect(paths).toContain('/monitoring-workbench/dashboards')
    expect(paths).toContain('/monitoring-workbench/dashboards/:dashboardId')
    const detail = routes.find((route) => route.meta.id === 'alert-event-detail')
    expect(detail?.meta.path).toBe('/monitoring-workbench/alerts/:eventId')
  })
})
