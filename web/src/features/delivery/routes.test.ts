import { describe, expect, it, vi } from 'vitest'
import { validateRouteDefinitions } from '@/routes/definitions'
import { deliveryRoutes } from './routes'

const routePages = vi.hoisted(() => ({
  overview: () => null,
  applications: () => null,
  applicationDetail: () => null,
  workloadDetail: () => null,
  workflowDesigner: () => null,
  workflows: () => null,
  batches: () => null,
  deliveryBatchDetail: () => null,
  executionTasks: () => null,
  executionTaskDetail: () => null,
  analysis: () => null,
  testPlans: () => null,
  testRuns: () => null,
  qualityGates: () => null,
  releaseBundles: () => null,
  releaseBundleDetail: () => null,
  artifacts: () => null,
  channels: () => null,
  blueprints: () => null,
  deploymentTemplates: () => null,
  buildTemplates: () => null,
  workflowTemplates: () => null,
  environmentCatalog: () => null,
  registries: () => null,
  runners: () => null,
  signingKeys: () => null,
}))

vi.mock('./workbench/overview-page', () => ({ DeliveryOverviewPage: routePages.overview }))
vi.mock('./applications/list-page', () => ({ ApplicationsPage: routePages.applications }))
vi.mock('./applications/workspace-page', () => ({
  ApplicationWorkspacePage: routePages.applicationDetail,
}))
vi.mock('./runtime/workload-detail-page', () => ({
  ApplicationWorkloadDetailPage: routePages.workloadDetail,
}))
vi.mock('./applications/workflow-designer-page', () => ({
  ApplicationWorkflowDesignerPage: routePages.workflowDesigner,
}))
vi.mock('./release-board/workflow-catalog', () => ({ WorkflowCatalog: routePages.workflows }))
vi.mock('./release-board/page', () => ({ ExecutionHistoryPage: routePages.batches }))
vi.mock('./batches/detail-page', () => ({
  DeliveryBatchDetailPage: routePages.deliveryBatchDetail,
}))
vi.mock('./execution-tasks/list-page', () => ({ ExecutionTasksPage: routePages.executionTasks }))
vi.mock('./execution-tasks/detail-page', () => ({
  ExecutionTaskDetailPage: routePages.executionTaskDetail,
}))
vi.mock('./workbench/analysis-page', () => ({ DeliveryAnalysisPage: routePages.analysis }))
vi.mock('./testing/plans-page', () => ({ DeliveryTestPlansPage: routePages.testPlans }))
vi.mock('./testing/runs-page', () => ({ DeliveryTestRunsPage: routePages.testRuns }))
vi.mock('./testing/gates-page', () => ({ DeliveryQualityGatesPage: routePages.qualityGates }))
vi.mock('./release-bundles/list-page', () => ({ ReleaseBundlesPage: routePages.releaseBundles }))
vi.mock('./release-bundles/detail-page', () => ({
  ReleaseBundleDetailPage: routePages.releaseBundleDetail,
}))
vi.mock('./release-bundles/artifacts-page', () => ({ DeliveryArtifactsPage: routePages.artifacts }))
vi.mock('./release-bundles/channels-page', () => ({ DeliveryChannelsPage: routePages.channels }))
vi.mock('./blueprints/page', () => ({ DeliveryBlueprintsPage: routePages.blueprints }))
vi.mock('./deployment-templates/page', () => ({
  DeploymentTemplatesPage: routePages.deploymentTemplates,
}))
vi.mock('./build-templates/page', () => ({ BuildTemplatesPage: routePages.buildTemplates }))
vi.mock('./workflow-templates/page', () => ({
  WorkflowTemplatesPage: routePages.workflowTemplates,
}))
vi.mock('./environments/catalog-page', () => ({
  EnvironmentCatalogPage: routePages.environmentCatalog,
}))
vi.mock('./registries/page', () => ({ RegistriesPage: routePages.registries }))
vi.mock('./runners/page', () => ({ DeliveryRunnersPage: routePages.runners }))
vi.mock('./signing-keys/page', () => ({ DeliverySigningKeysPage: routePages.signingKeys }))

describe('delivery route manifest', () => {
  it('maps all 26 routes directly to distinct leaf modules', async () => {
    const expectedPages = new Map([
      ['delivery-overview', routePages.overview],
      ['applications', routePages.applications],
      ['application-detail', routePages.applicationDetail],
      ['application-workload-detail', routePages.workloadDetail],
      ['application-workflow-designer', routePages.workflowDesigner],
      ['delivery-workflows', routePages.workflows],
      ['delivery-batches', routePages.batches],
      ['delivery-batch-detail', routePages.deliveryBatchDetail],
      ['delivery-execution-tasks', routePages.executionTasks],
      ['execution-tasks-detail', routePages.executionTaskDetail],
      ['delivery-analysis', routePages.analysis],
      ['delivery-test-plans', routePages.testPlans],
      ['delivery-test-runs', routePages.testRuns],
      ['delivery-quality-gates', routePages.qualityGates],
      ['delivery-release-bundles', routePages.releaseBundles],
      ['release-bundles-detail', routePages.releaseBundleDetail],
      ['delivery-artifacts', routePages.artifacts],
      ['delivery-channels', routePages.channels],
      ['delivery-blueprints', routePages.blueprints],
      ['delivery-deployment-templates', routePages.deploymentTemplates],
      ['delivery-build-templates', routePages.buildTemplates],
      ['delivery-workflow-templates', routePages.workflowTemplates],
      ['delivery-environments', routePages.environmentCatalog],
      ['delivery-registries', routePages.registries],
      ['delivery-runners', routePages.runners],
      ['delivery-signing-keys', routePages.signingKeys],
    ])

    const loadedPages = await Promise.all(
      deliveryRoutes.map(async (route) => {
        const module = await route.load()
        expect(module.default).toBe(expectedPages.get(route.meta.id))
        return module.default
      }),
    )

    expect(loadedPages).toHaveLength(26)
    expect(new Set(loadedPages).size).toBe(26)
  })

  it('exposes the 20 canonical nav-visible delivery routes and retires legacy hubs', () => {
    const navRoutes = deliveryRoutes.filter((route) => route.meta.navVisible)
    expect(navRoutes).toHaveLength(20)
    expect(navRoutes.map((route) => route.meta.path)).toEqual([
      '/delivery/overview',
      '/applications',
      '/delivery/workflows',
      '/delivery/batches',
      '/delivery/execution-tasks',
      '/delivery/analysis',
      '/delivery/test-plans',
      '/delivery/test-runs',
      '/delivery/quality-gates',
      '/delivery/release-bundles',
      '/delivery/artifacts',
      '/delivery/channels',
      '/delivery/blueprints',
      '/delivery/deployment-templates',
      '/delivery/build-templates',
      '/delivery/workflow-templates',
      '/delivery/environments',
      '/delivery/registries',
      '/delivery/runners',
      '/delivery/signing-keys',
    ])

    for (const retiredId of [
      'release-board',
      'execution-history',
      'delivery-testing',
      'delivery-templates',
      'delivery-infrastructure',
      'workflows-detail',
    ]) {
      expect(deliveryRoutes.some((route) => (route.meta.id as string) === retiredId)).toBe(false)
    }

    expect(
      deliveryRoutes.find((route) => route.meta.id === 'delivery-execution-tasks')?.meta.title,
    ).toBe('执行队列')
  })

  it('passes standalone route-definition validation', () => {
    expect(validateRouteDefinitions(deliveryRoutes)).toEqual([])
  })
})
