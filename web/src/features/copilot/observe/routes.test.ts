import { describe, expect, it, vi } from 'vitest'
import { validateRouteDefinitions } from '@/routes/definitions'
import { copilotObserveRouteManifests, copilotObserveRoutes } from './routes'

const routePages = vi.hoisted(() => ({
  chat: () => null,
  heya: () => null,
  rootCause: () => null,
  performance: () => null,
  operations: () => null,
  overview: () => null,
  knowledgeHub: () => null,
  tasksHub: () => null,
  evaluationHub: () => null,
  capabilitiesHub: () => null,
  sessionContextHub: () => null,
  agentRuntimeHub: () => null,
  modelSettingsRedirect: () => null,
  productionOperationsRedirect: () => null,
}))

vi.mock('../workbench/pages/chat-page', () => ({ AIWorkbenchChatPage: routePages.chat }))
vi.mock('../workbench/pages/heya-page', () => ({ HeyaPage: routePages.heya }))
vi.mock('../workbench/pages/root-cause-page', () => ({
  AIWorkbenchRootCausePage: routePages.rootCause,
}))
vi.mock('../workbench/pages/performance-page', () => ({
  AIWorkbenchPerformancePage: routePages.performance,
}))
vi.mock('./operations/page', () => ({ AIOperationsPage: routePages.operations }))
vi.mock('./overview/page', () => ({ AIObserveOverviewPage: routePages.overview }))
vi.mock('../hubs/knowledge-hub-page', () => ({ KnowledgeHubPage: routePages.knowledgeHub }))
vi.mock('../hubs/tasks-hub-page', () => ({ TasksHubPage: routePages.tasksHub }))
vi.mock('../hubs/evaluation-hub-page', () => ({ EvaluationHubPage: routePages.evaluationHub }))
vi.mock('../hubs/capabilities-hub-page', () => ({
  CapabilitiesHubPage: routePages.capabilitiesHub,
}))
vi.mock('../hubs/session-context-hub-page', () => ({
  SessionContextHubPage: routePages.sessionContextHub,
}))
vi.mock('../hubs/agent-runtime-hub-page', () => ({
  AgentRuntimeHubPage: routePages.agentRuntimeHub,
}))
vi.mock('../hubs/legacy-tab-redirect', () => ({
  LegacyModelSettingsRedirectPage: routePages.modelSettingsRedirect,
  LegacyProductionOperationsRedirectPage: routePages.productionOperationsRedirect,
}))

describe('Copilot Observe route manifests', () => {
  it('uses an authenticated focus shell only for standalone Heya routes', () => {
    const focused = copilotObserveRoutes.filter((route) => route.shell === 'focus')
    expect(focused.map((route) => route.meta.path)).toEqual(['/heya', '/heya/access'])
    for (const route of focused) {
      expect(route.meta).toMatchObject({
        requiresAuth: true,
        permissionKey:
          route.meta.path === '/heya/access' ? 'ai.environments.update' : 'observe.ai.chat',
      })
    }

    const appChatPaths = copilotObserveRoutes
      .filter(
        (route) =>
          route.shell === 'app' &&
          ['/ai-workbench/chat', '/ai-workbench/root-cause', '/ai-workbench/performance'].includes(
            route.meta.path,
          ),
      )
      .map((route) => route.meta.path)
    expect(appChatPaths).toEqual([
      '/ai-workbench/chat',
      '/ai-workbench/root-cause',
      '/ai-workbench/performance',
    ])
  })

  it('loads consolidated hub pages and redirects retired legacy paths to matching tabs', async () => {
    const loaded = new Map<string, unknown>()
    const redirects = new Map<string, string>()
    for (const route of copilotObserveRoutes) {
      if ('load' in route && route.load) loaded.set(route.meta.path, (await route.load()).default)
      if ('redirectTo' in route && route.redirectTo) {
        redirects.set(route.meta.path, route.redirectTo)
      }
    }

    expect(redirects.get('/ai-workbench')).toBe('/ai-workbench/overview')
    expect(loaded.get('/ai-workbench/overview')).toBe(routePages.overview)
    expect(loaded.get('/ai-workbench/knowledge')).toBe(routePages.knowledgeHub)
    expect(loaded.get('/ai-workbench/tasks')).toBe(routePages.tasksHub)
    expect(loaded.get('/ai-workbench/evaluations')).toBe(routePages.evaluationHub)
    expect(loaded.get('/ai-workbench/mcp')).toBe(routePages.capabilitiesHub)
    expect(loaded.get('/ai-workbench/tool-settings')).toBe(routePages.sessionContextHub)
    expect(loaded.get('/ai-workbench/agent-providers')).toBe(routePages.agentRuntimeHub)
    expect(loaded.get('/ai-workbench/chat')).toBe(routePages.chat)
    expect(loaded.get('/heya')).toBe(routePages.heya)
    expect(loaded.get('/heya/access')).toBe(routePages.heya)
    expect(loaded.get('/ai-workbench/root-cause')).toBe(routePages.rootCause)
    expect(loaded.get('/ai-workbench/performance')).toBe(routePages.performance)
    expect(loaded.get('/ai-workbench/inspection')).toBe(routePages.operations)
    expect(loaded.get('/ai-workbench/model-settings')).toBe(routePages.modelSettingsRedirect)
    expect(loaded.get('/ai-workbench/production-operations')).toBe(
      routePages.productionOperationsRedirect,
    )

    expect(redirects.get('/ai-workbench/knowledge-pipelines')).toBe(
      '/ai-workbench/knowledge?tab=pipelines',
    )
    expect(redirects.get('/ai-workbench/agent-runs')).toBe('/ai-workbench/tasks?tab=runs')
    expect(redirects.get('/ai-workbench/evaluation-lifecycle')).toBe(
      '/ai-workbench/evaluations?tab=lifecycle',
    )
    expect(redirects.get('/ai-workbench/skills')).toBe('/ai-workbench/mcp?tab=skills')
    expect(redirects.get('/ai-workbench/data-sources')).toBe('/ai-workbench/mcp?tab=data-sources')
    expect(redirects.get('/ai-workbench/context')).toBe('/ai-workbench/tool-settings?tab=context')
    expect(redirects.get('/ai-workbench/memory')).toBe('/ai-workbench/tool-settings?tab=memory')
    expect(redirects.get('/ai-workbench/provider-fleet')).toBe(
      '/ai-workbench/agent-providers?tab=fleet',
    )
    expect(redirects.get('/ai-workbench/environments')).toBe(
      '/ai-workbench/agent-providers?tab=environments',
    )
  })

  it('has unique, valid route definitions', () => {
    const routes = copilotObserveRouteManifests.flatMap((manifest) => [...manifest])
    expect(routes).toHaveLength(25)
    expect(validateRouteDefinitions(routes)).toEqual([])
  })
})
