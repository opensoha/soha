import { describe, expect, it } from 'vitest'
import { deliveryKeys, deliveryMutationKeys } from './keys'

describe('deliveryKeys', () => {
  it('keeps all capability keys under the stable delivery root', () => {
    expect(deliveryKeys.applications.list()).toEqual(['delivery', 'applications', 'list'])
    expect(deliveryKeys.environments.list()).toEqual(['delivery', 'environments', 'list'])
    expect(deliveryKeys.releaseBoard.list()).toEqual(['delivery', 'release-board', 'list'])
    expect(deliveryKeys.releaseBundles.list()).toEqual(['delivery', 'release-bundles', 'list'])
    expect(deliveryKeys.executionTasks.list()).toEqual(['delivery', 'execution-tasks', 'list'])
  })

  it('adds normalized bounded filters only when list options are provided', () => {
    expect(
      deliveryKeys.releaseBoard.list({ applicationId: ' app-1 ', environmentId: ' ', limit: 0 }),
    ).toEqual(['delivery', 'release-board', 'list', { applicationId: 'app-1' }])
    expect(
      deliveryKeys.releaseBundles.list({
        applicationEnvironmentId: ' binding-1 ',
        offset: -1,
        status: ' completed ',
        limit: 50,
      }),
    ).toEqual([
      'delivery',
      'release-bundles',
      'list',
      { applicationEnvironmentId: 'binding-1', status: 'completed', limit: 50 },
    ])
    expect(
      deliveryKeys.executionTasks.list({
        releaseBundleId: ' bundle-1 ',
        providerKind: ' ci_agent_runner ',
        limit: 100,
      }),
    ).toEqual([
      'delivery',
      'execution-tasks',
      'list',
      { releaseBundleId: 'bundle-1', providerKind: 'ci_agent_runner', limit: 100 },
    ])
  })

  it('normalizes identifiers and application list filters', () => {
    expect(deliveryKeys.applications.runtime(' app-1 ')).toEqual([
      'delivery',
      'applications',
      'detail',
      'app-1',
      'runtime',
    ])
    expect(deliveryKeys.workflows.list({ applicationId: ' app-1 ', limit: 200 })).toEqual([
      'delivery',
      'workflows',
      'list',
      { applicationId: 'app-1', limit: 200 },
    ])
    expect(deliveryKeys.releases.list({ applicationId: ' ' })).toEqual([
      'delivery',
      'releases',
      'list',
      {},
    ])
  })

  it('uses stable structured workload, rollout, gateway, and runtime keys', () => {
    expect(
      deliveryKeys.workloads.metrics({
        clusterId: ' cluster-1 ',
        namespace: ' default ',
        workloadName: ' api ',
      }),
    ).toEqual([
      'delivery',
      'workloads',
      'metrics',
      { clusterId: 'cluster-1', namespace: 'default', workloadName: 'api', rangeMinutes: 60 },
    ])
    expect(deliveryKeys.runtime.detail('release_bundle', ' bundle-1 ')).toEqual([
      'delivery',
      'runtime',
      'detail',
      'release_bundle',
      'bundle-1',
    ])
    expect(deliveryKeys.gateway.readiness({ skillId: ' delivery ' })).toEqual([
      'delivery',
      'gateway',
      'readiness',
      { skillId: 'delivery', source: 'delivery-workbench' },
    ])
  })

  it('normalizes repository and GitLab reference keys', () => {
    expect(deliveryKeys.repositories.list({ applicationId: ' app-1 ', search: ' api ' })).toEqual([
      'delivery',
      'repositories',
      'list',
      { applicationId: 'app-1', search: 'api', limit: undefined },
    ])
    expect(deliveryKeys.repositories.gitBranches({ projectId: ' project-1 ' })).toEqual([
      'delivery',
      'repositories',
      'gitlab',
      'branches',
      { projectId: 'project-1', search: undefined, limit: undefined },
    ])
  })

  it('provides canonical mutation keys', () => {
    expect(deliveryMutationKeys.plans('confirm')).toEqual([
      'delivery',
      'mutation',
      'plans',
      'confirm',
    ])
  })
})

it('separates deployment templates, build templates, batch and application workflow caches', () => {
  expect(deliveryKeys.deploymentTemplates.list()).not.toEqual(deliveryKeys.buildTemplates.list())
  expect(deliveryKeys.batches.list()).not.toEqual(deliveryKeys.workflows.list())
  expect(deliveryKeys.batches.list({ applicationId: ' a ', serviceId: ' svc ' })).toEqual([
    'delivery',
    'batches',
    'list',
    { applicationId: 'a', serviceId: 'svc' },
  ])
})
