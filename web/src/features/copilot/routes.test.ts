import { describe, expect, it, vi } from 'vitest'
import { validateRouteDefinitions } from '@/routes/definitions'
import { settingsRoutes } from '@/features/settings/routes'
import { copilotGatewayRoutes, copilotRouteManifests } from './routes'

const routePages = vi.hoisted(() => ({
  relay: () => null,
  manifest: () => null,
  clients: () => null,
  tokens: () => null,
  governance: () => null,
  callLogs: () => null,
  workGovernance: () => null,
}))

vi.mock('./gateway/pages/relay-page', () => ({ AIGatewayRelayPage: routePages.relay }))
vi.mock('./gateway/pages/manifest-page', () => ({
  AIGatewayManifestPage: routePages.manifest,
}))
vi.mock('./gateway/pages/clients-page', () => ({
  AIGatewayClientsPage: routePages.clients,
}))
vi.mock('./gateway/pages/tokens-page', () => ({ AIGatewayTokensPage: routePages.tokens }))
vi.mock('./gateway/pages/governance-page', () => ({
  AIGatewayGovernancePage: routePages.governance,
}))
vi.mock('./gateway/pages/call-logs-page', () => ({
  AIGatewayCallLogsPage: routePages.callLogs,
}))
vi.mock('./work-governance/page', () => ({
  AIWorkGovernancePage: routePages.workGovernance,
}))
describe('Copilot route manifests', () => {
  it('loads canonical UI routes from leaf modules and redirects merged legacy routes', async () => {
    const expectedPages = new Map([
      ['/ai-gateway/relay', routePages.relay],
      ['/ai-gateway/governance', routePages.governance],
      ['/ai-gateway/call-logs', routePages.callLogs],
      ['/ai-workbench/work-governance', routePages.workGovernance],
    ])
    const expectedRedirects = new Map([
      ['/ai-gateway/manifest', '/ai-gateway/governance?tab=manifest'],
      ['/ai-gateway/clients', '/ai-gateway/governance'],
    ])

    for (const route of copilotGatewayRoutes) {
      if ('redirectTo' in route && route.redirectTo) {
        expect(route.redirectTo).toBe(expectedRedirects.get(route.meta.path))
      } else if ('load' in route && route.load) {
        const loaded = (await route.load()).default
        if (route.meta.path === '/ai-gateway/tokens') {
          expect(typeof loaded).toBe('function')
          expect(loaded.name).toBe('LegacyGatewayTokensRedirect')
        } else {
          expect(loaded).toBe(expectedPages.get(route.meta.path))
        }
      }
    }
  })

  it('keeps Gateway and Work governance routes under the AI workbench', () => {
    expect(copilotGatewayRoutes).toHaveLength(7)
    expect(copilotGatewayRoutes.every((route) => route.meta.parentId === 'ai-workbench')).toBe(true)
    expect(copilotGatewayRoutes.some((route) => 'wildcard' in route && route.wildcard)).toBe(false)
  })

  it('places Gateway and AI engineering routes in one workbench', () => {
    const routes = copilotRouteManifests.flatMap((manifest) => [...manifest])
    const ids = [
      'ai-workbench-overview',
      'ai-workbench-knowledge',
      'ai-workbench-context',
      'ai-workbench-agent-runs',
      'ai-workbench-agent-providers',
      'ai-workbench-evaluations',
      'ai-gateway-relay',
      'ai-gateway-governance',
      'ai-workbench-work-governance',
    ]
    for (const id of ids) {
      const meta = routes.find((route) => route.meta.id === id)?.meta as
        | { workbenchId?: string }
        | undefined
      expect(meta?.workbenchId).toBe('ai')
    }
  })

  it('gates Agent Runtime with provider, fleet, environment, and AI settings view permissions', () => {
    const routes = copilotRouteManifests.flatMap((manifest) => [...manifest])
    const route = routes.find((item) => item.meta.id === 'ai-workbench-agent-providers')
    const meta = route?.meta as { permissionKeysAny?: readonly string[] } | undefined

    expect(meta?.permissionKeysAny).toEqual([
      'ai.agent-providers.view',
      'ai.agent-fleet.view',
      'ai.environments.view',
      'settings.ai.view',
    ])
  })

  it('forms one valid Copilot registry', () => {
    const routes = copilotRouteManifests.flatMap((manifest) => [...manifest])
    expect(routes).toHaveLength(32)
    expect(validateRouteDefinitions([...routes, ...settingsRoutes])).toEqual([])
  })
})
