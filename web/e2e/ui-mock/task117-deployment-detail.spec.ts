import { test, expect, type BrowserContext, type Page } from '@playwright/test'
import { baselineResponse } from '../fixtures/baseline-data'
import { installMocks, verifyBrowserEvidence } from '../fixtures/mock-app'
import { expectWorkloadDetailFrame } from '../fixtures/workload-detail-geometry'
import { switchThemeMode } from '../fixtures/shell'

const path = '/workloads/deployments/api?clusterId=cluster-a&namespace=monitoring'
const deploymentCollection = '/clusters/cluster-a/workloads/deployments'
const deploymentYamlEndpoint = `${deploymentCollection}/api/yaml`
const deploymentYaml = [
  'apiVersion: apps/v1',
  'kind: Deployment',
  'metadata:',
  '  name: api',
  '  namespace: monitoring',
  'spec:',
  '  selector:',
  '    matchLabels:',
  '      app: api',
  '  template:',
  '    metadata:',
  '      labels:',
  '        app: api',
  '    spec:',
  '      containers:',
  '        - name: api',
  '          image: registry/api:v12',
  '  replicas: 3',
].join('\n')

async function setup(
  context: BrowserContext,
  page: Page,
  options: { readonly?: boolean; count?: number; zero?: boolean; bound?: boolean } = {},
) {
  const count = options.zero ? 0 : options.count || 3
  const pods = Array.from({ length: count }, (_, index) => ({
    name: `api-${index === 2 && count === 3 ? 'old' : 'new'}-${String(index).padStart(3, '0')}`,
    namespace: 'monitoring',
    uid: `pod-uid-${index}`,
    phase: 'Running',
    readyContainers: '1/1',
    restarts: 0,
    nodeName: 'worker-a',
    podIp: '10.0.0.2',
    ageSeconds: 300,
    cpu: '140m',
    memory: '400Mi',
    requests: { cpu: '100m', memory: '256Mi' },
    limits: { cpu: '1', memory: '1Gi' },
    allowedActions: options.readonly ? ['view'] : ['view', 'logs', 'exec'],
    containerStatuses: [{ name: 'app', state: 'running', ready: true, restartCount: 0 }],
  }))
  const state = {
    reads: [] as string[],
    ranges: [] as string[],
    writes: [] as { path: string; body: unknown }[],
    failTemplate: false,
    wrongTemplate: false,
    failScale: false,
    failMetrics: false,
    failDelivery: false,
    pods,
    yaml: deploymentYaml,
    yamlWrites: [] as { method: string; namespace: string | null; body: { content: string } }[],
  }
  await context.addInitScript(() =>
    localStorage.setItem(
      'soha-scope',
      JSON.stringify({ state: { clusterId: 'cluster-a', namespace: 'monitoring' }, version: 0 }),
    ),
  )
  const evidence = await installMocks(context, page, (url, method, request) => {
    const endpoint = url.pathname.replace('/api/v1', '')
    state.reads.push(endpoint)
    if (endpoint === '/access/permission-snapshot') {
      const body = baselineResponse(url.pathname)!
      if (!body.data || !('permissionKeys' in body.data))
        throw new Error('Missing permission fixture')
      body.data.permissionKeys = body.data.permissionKeys!.filter(
        (key) =>
          !key.startsWith('platform.deployment.') &&
          !key.startsWith('delivery.') &&
          key !== 'platform.workloads.replica-sets.view',
      )
      body.data.permissionKeys.push(
        'platform.deployment.view',
        'platform.pods.view',
        'platform.nodes.view',
        ...(options.readonly ? [] : ['platform.workloads.replica-sets.view']),
        'platform.configuration.config-maps.view',
        ...(options.readonly
          ? []
          : [
              'platform.deployment.scale',
              'platform.deployment.restart',
              'platform.deployment.rollback',
              'platform.deployment.delete',
              'platform.deployment.update',
              'platform.pods.logs',
              'platform.pods.exec',
              'delivery.applications.view',
              'delivery.workflows.view',
              'delivery.releases.view',
            ]),
      )
      return { body }
    }
    if (endpoint === '/clusters')
      return {
        body: {
          data: [
            {
              id: 'cluster-a',
              name: 'Deployment 详情样板',
              connectionMode: 'direct_kubeconfig',
              health: { status: 'healthy' },
            },
          ],
        },
      }
    if (endpoint === '/clusters/capabilities')
      return {
        body: {
          data: [
            'workload.mutations',
            'resource.yaml.view',
            'resource.yaml.apply',
            'pod.logs',
            'pod.exec',
          ].map((key) => ({
            key,
            direct: { status: 'available' },
            agent: { status: 'unsupported' },
          })),
        },
      }
    if (endpoint === '/auth/stream-ticket' && method === 'POST')
      return {
        status: 503,
        body: { error: { code: 'unavailable', message: 'Synthetic polling mode' } },
      }
    if (endpoint === deploymentCollection && method === 'GET')
      return {
        body: {
          data: [
            {
              name: 'api',
              namespace: 'monitoring',
              uid: 'deployment-uid',
              desiredReplicas: count,
              readyReplicas: count,
              availableReplicas: count,
              updatedReplicas: count,
              allowedActions: ['view'],
            },
          ],
        },
      }
    if (endpoint === '/clusters/cluster-a/workloads/deployments/api/detail')
      return {
        body: {
          data: {
            name: 'api',
            namespace: 'monitoring',
            uid: 'deployment-uid',
            desiredReplicas: count,
            updatedReplicas: count === 3 ? 2 : count,
            readyReplicas: count,
            availableReplicas: count,
            observedGeneration: 17,
            strategy: 'RollingUpdate',
            createdAt: '2026-10-21T10:00:00Z',
            selector: { app: 'api' },
            labels: { app: 'api' },
            annotations: { checksum: 'abc' },
            containers: [{ name: 'app', image: 'registry/api:v12' }],
            conditions: [{ type: 'Available', status: 'True', reason: 'MinimumReplicasAvailable' }],
            pods,
            allowedActions: options.readonly
              ? ['view']
              : ['view', 'scale', 'restart', 'rollback', 'delete', 'update'],
          },
        },
      }
    if (endpoint.endsWith('/deployments/api/rollout-status'))
      return {
        body: {
          data: {
            name: 'api',
            namespace: 'monitoring',
            revision: '12',
            status: 'ready',
            desiredReplicas: count,
            updatedReplicas: count === 3 ? 2 : count,
            readyReplicas: count,
            availableReplicas: count,
            conditions: [
              { type: 'Available', status: 'True', message: 'Condition must not become an Event' },
            ],
          },
        },
      }
    if (endpoint.endsWith('/deployments/api/rollouts'))
      return {
        body: {
          data: Array.from({ length: 8 }, (_, index) => ({
            name: index === 0 ? 'api-new' : index === 1 ? 'api-old' : `api-history-${index}`,
            namespace: 'monitoring',
            revision: String(12 - index),
            replicas: index === 0 ? (count === 3 ? 2 : count) : index === 1 && count === 3 ? 1 : 0,
            readyReplicas:
              index === 0 ? (count === 3 ? 2 : count) : index === 1 && count === 3 ? 1 : 0,
            images: [`registry/api:v${12 - index}`],
            createdAt: '2026-10-30T10:00:00Z',
          })),
        },
      }
    if (endpoint.match(/\/replicasets\/[^/]+\/yaml$/)) {
      const name = endpoint.split('/').at(-2)!
      const revision =
        name === 'api-new'
          ? '12'
          : name === 'api-old'
            ? '11'
            : String(12 - Number(name.split('-').at(-1)))
      if (state.failTemplate)
        return {
          status: 503,
          body: { error: { code: 'unavailable', message: 'Synthetic template unavailable' } },
        }
      return {
        body: {
          data: {
            content: `apiVersion: apps/v1
kind: ReplicaSet
metadata:
  name: ${name}
  namespace: ${state.wrongTemplate ? 'other' : 'monitoring'}
  annotations:
    deployment.kubernetes.io/revision: "${revision}"
    kubernetes.io/change-cause: "Upgrade to v${revision}"
spec:
  template:
    metadata:
      labels:
        app: api
        pod-template-hash: ${name}
    spec:
      containers:
        - name: app
          image: registry/api:v${revision}
`,
          },
        },
      }
    }
    if (
      endpoint === '/clusters/cluster-a/resources/graph' &&
      method === 'GET' &&
      url.searchParams.get('namespace') === 'monitoring' &&
      url.searchParams.get('kind') === 'Deployment' &&
      url.searchParams.get('name') === 'api'
    )
      return {
        body: {
          data: {
            rootId: 'deployment',
            clusterId: 'cluster-a',
            generatedAt: '2026-10-30T10:00:00Z',
            warnings: [],
            evidence: [],
            nodes: [
              ['deployment', 'Deployment', 'api'],
              ['new', 'ReplicaSet', 'api-new'],
              ['old', 'ReplicaSet', 'api-old'],
              ...Array.from({ length: 6 }, (_, index) => [
                `history-${index + 2}`,
                'ReplicaSet',
                `api-history-${index + 2}`,
              ]),
              ['config', 'ConfigMap', 'api-config'],
              ...pods.map((pod) => [pod.name, 'Pod', pod.name]),
            ].map(([id, kind, name]) => ({
              id,
              resource: {
                clusterId: 'cluster-a',
                namespace: 'monitoring',
                kind,
                name,
                apiVersion: ['Deployment', 'StatefulSet', 'DaemonSet', 'ReplicaSet'].includes(kind)
                  ? 'apps/v1'
                  : ['Job', 'CronJob'].includes(kind)
                    ? 'batch/v1'
                    : 'v1',
                scopeMode: 'namespace',
              },
            })),
            edges: [
              ['deployment', 'new', 'owns'],
              ['deployment', 'old', 'owns'],
              ...Array.from({ length: 6 }, (_, index) => [
                'deployment',
                `history-${index + 2}`,
                'owns',
              ]),
              ['deployment', 'config', 'uses-config'],
              ...pods.map((pod) => [pod.name.includes('-old-') ? 'old' : 'new', pod.name, 'owns']),
            ].map(([sourceId, targetId, relation], index) => ({
              id: String(index),
              sourceId,
              targetId,
              relation,
            })),
          },
        },
      }
    if (endpoint.endsWith('/deployments/api/metrics')) {
      state.ranges.push(url.searchParams.get('rangeMinutes') || '')
      if (state.failMetrics)
        return {
          status: 503,
          body: {
            error: { code: 'metrics_unavailable', message: 'Synthetic metrics unavailable' },
          },
        }
      return {
        body: {
          data: {
            configured: true,
            source: 'synthetic',
            resourceKind: 'Deployment',
            resourceName: 'api',
            rangeMinutes: Number(url.searchParams.get('rangeMinutes') || 60),
            stepSeconds: 60,
            generatedAt: '2026-10-30T10:00:00Z',
            series: [
              ['cpu', 'cores', 0.42],
              ['memory', 'bytes', 1200000000],
              ['network_rx', 'bytes/s', 24576],
              ['network_tx', 'bytes/s', 9523],
              ['disk_read', 'bytes/s', 36864],
              ['disk_write', 'bytes/s', 24576],
              ['connections', 'count', 36],
            ].map(([key, unit, latest]) => ({
              key,
              unit,
              latest,
              label: key,
              points: [
                { timestamp: '2026-10-30T09:59:00Z', value: latest },
                { timestamp: '2026-10-30T10:00:00Z', value: latest },
              ],
            })),
          },
        },
      }
    }
    if (endpoint === '/delivery/manifest-deployments' && method === 'GET')
      return { body: { data: { items: [], total: 0, page: 1, pageSize: 100 } } }
    if (endpoint === '/clusters/cluster-a/workloads/pods' && method === 'GET')
      return { body: { data: pods } }
    if (endpoint === '/clusters/cluster-a/events') return { body: { data: [] } }
    if (endpoint === deploymentYamlEndpoint && url.searchParams.get('namespace') === 'monitoring') {
      if (method === 'PUT') {
        const body = request.postDataJSON() as { content: string }
        state.yamlWrites.push({ method, namespace: url.searchParams.get('namespace'), body })
        state.yaml = body.content
      } else if (method !== 'GET') {
        return undefined
      }
      return {
        body: {
          data: {
            kind: 'Deployment',
            name: 'api',
            namespace: 'monitoring',
            content: state.yaml,
          },
        },
      }
    }
    if (options.bound) {
      if (endpoint === '/application-environments')
        return {
          body: {
            data: [
              {
                id: 'binding-a',
                applicationId: 'app-a',
                environmentId: 'test',
                environmentKey: '测试',
                targets: [
                  {
                    id: 'target-a',
                    clusterId: 'cluster-a',
                    namespace: 'monitoring',
                    workloadKind: 'Deployment',
                    workloadName: 'api',
                    enabled: true,
                  },
                ],
              },
            ],
          },
        }
      if (endpoint === '/applications')
        return { body: { data: [{ id: 'app-a', name: '绑定的应用' }] } }
      if (['/builds', '/workflows', '/releases'].includes(endpoint)) {
        if (state.failDelivery && endpoint === '/builds')
          return {
            status: 503,
            body: {
              error: { code: 'builds_unavailable', message: 'Synthetic builds unavailable' },
            },
          }
        const prefix = endpoint.slice(1)
        return {
          body: {
            data: [
              {
                id: `${prefix}-older`,
                applicationId: 'app-a',
                clusterId: 'cluster-a',
                namespace: 'monitoring',
                deploymentName: 'api',
                status: 'succeeded',
                createdAt: '2026-10-29T10:00:00Z',
              },
              {
                id: `${prefix}-latest`,
                applicationId: 'app-a',
                clusterId: 'cluster-a',
                namespace: 'monitoring',
                deploymentName: 'api',
                status: 'succeeded',
                createdAt: '2026-10-30T10:00:00Z',
              },
              {
                id: `${prefix}-unrelated`,
                applicationId: 'app-b',
                clusterId: 'cluster-b',
                namespace: 'other',
                deploymentName: 'api',
                status: 'succeeded',
                createdAt: '2026-10-31T10:00:00Z',
              },
            ],
          },
        }
      }
    }
    if (
      ['/applications', '/application-environments', '/builds', '/workflows', '/releases'].includes(
        endpoint,
      )
    )
      return { body: { data: [] } }
    if (endpoint.startsWith('/clusters/cluster-a/workloads/deployments') && method !== 'GET') {
      state.writes.push({
        path: endpoint,
        body: request.postData() ? request.postDataJSON() : null,
      })
      if (state.failScale && endpoint.endsWith('/scale'))
        return {
          status: 409,
          body: { error: { code: 'scale_rejected', message: 'Synthetic scale rejection' } },
        }
      return { body: { data: null } }
    }
    return undefined
  })
  return { state, evidence }
}

test('Deployment detail connects eight tabs, four header actions, continuous history and actual ownership', async ({
  context,
  page,
}) => {
  const { state, evidence } = await setup(context, page)
  await page.goto(path)
  await expect(page.getByRole('heading', { name: 'api', exact: true })).toBeVisible()
  await expectWorkloadDetailFrame(page)
  await expect(page.locator('.soha-workload-detail-header')).not.toContainText('读取于')
  await expect(
    page.locator('.soha-workload-detail-header').getByRole('switch', { name: /自动刷新/ }),
  ).toBeChecked()
  const actions = page.locator('.soha-workload-detail-actions')
  await expect(actions.getByRole('button')).toHaveCount(4)
  const logs = actions.getByRole('button', { name: '日志', exact: true })
  await expect(logs).toBeEnabled()
  await logs.click()
  await expect(page.getByRole('menuitem', { name: 'api-new-000', exact: true })).toBeVisible()
  await expect(page.getByRole('menuitem', { name: 'api-old-002', exact: true })).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(actions.getByRole('button', { name: '终端', exact: true })).toBeVisible()
  await expect(actions.getByRole('button', { name: '删除', exact: true })).toBeVisible()
  await expect(actions).not.toContainText('YAML')
  await expect(actions).not.toContainText('回滚')
  expect(
    state.reads.some((endpoint) =>
      ['/applications', '/application-environments', '/builds', '/workflows', '/releases'].includes(
        endpoint,
      ),
    ),
  ).toBe(false)
  await page.getByRole('tab', { name: '版本历史', exact: true }).click()
  await expect(page.locator('.soha-workload-history-row')).toHaveCount(8)
  await expect(page.locator('.soha-workload-history .ant-pagination')).toHaveCount(0)
  await page.getByRole('textbox', { name: '搜索版本' }).fill('v5')
  await expect(page.locator('.soha-workload-history-row')).toHaveCount(1)
  await expect(page.locator('.soha-workload-history-row')).toContainText('版本 5')
  await page.getByRole('textbox', { name: '搜索版本' }).fill('')
  await page.getByRole('button', { name: '回滚到此版本', exact: true }).nth(1).click()
  await expect(page.getByRole('dialog')).toContainText('目标版本 11')
  await page.getByRole('button', { name: '取消', exact: true }).click()
  expect(state.writes).toHaveLength(0)
  await page.getByRole('tab', { name: '关联资源', exact: true }).click()
  const graph = page.getByRole('tabpanel', { name: '关联资源', exact: true })
  await expect(graph.locator('.react-flow__node[data-id="deployment"]')).toHaveClass(/is-root/)
  await expect(graph.locator('.react-flow__node[data-id="new"]')).toBeVisible()
  await expect(graph.locator('.react-flow__node[data-id="old"]')).toBeVisible()
  await expect(graph.locator('.react-flow__node[data-id="api-new-000"]')).toBeVisible()
  await expect(graph.locator('.react-flow__node[data-id="api-old-002"]')).toBeVisible()
  await expect(graph.locator('.react-flow__node[data-id^="history-"]')).toHaveCount(0)
  await expect(graph.locator('.react-flow__edge[data-id="0"]')).toHaveCount(1)
  await page.getByRole('switch', { name: '历史 ReplicaSets' }).click()
  await expect(graph.locator('.react-flow__node[data-id^="history-"]')).toHaveCount(6)
  await page
    .getByRole('radiogroup', { name: '关联资源视图' })
    .getByText('列表', { exact: true })
    .click()
  const config = graph.getByRole('button', { name: 'api-config', exact: true })
  await config.focus()
  await config.press('Enter')
  await expect(graph.getByRole('complementary', { name: '选中资源信息' })).toContainText(
    'api-config',
  )
  await page.getByRole('button', { name: '关闭资源信息' }).click()
  await expect(config).toBeFocused()
  verifyBrowserEvidence(evidence)
})

test('Deployment metrics keep four cards, range scope and true empty Events', async ({
  context,
  page,
}) => {
  const { state, evidence } = await setup(context, page)
  await page.goto(`${path}&tab=metrics&range=15`)
  await expect(page.locator('.soha-pod-detail-metric-card')).toHaveCount(4)
  await expect(page.locator('.soha-workload-metric-scope')).toContainText('monitoring / api')
  await page.getByRole('button', { name: '刷新指标', exact: true }).click()
  await expect(page.locator('.soha-pod-detail-metric-card').first()).toContainText('420 mCPU')
  await expect.poll(() => state.ranges).toContain('15')
  await page
    .getByRole('radiogroup', { name: '指标时间范围' })
    .getByText('6 小时', { exact: true })
    .click()
  await expect(page).toHaveURL(/range=360/)
  await expect.poll(() => state.ranges).toContain('360')
  state.failMetrics = true
  await page.getByRole('button', { name: '刷新 Deployment', exact: true }).click()
  const metricsPanel = page.getByRole('tabpanel', { name: '指标', exact: true })
  await expect(metricsPanel).toContainText('Synthetic metrics unavailable')
  state.failMetrics = false
  await metricsPanel.getByRole('button', { name: /^重\s*试$/ }).click()
  await expect(page.locator('.soha-pod-detail-metric-card')).toHaveCount(4)
  await page.getByRole('tab', { name: '事件', exact: true }).click()
  await expect(page.getByRole('tabpanel', { name: '事件', exact: true })).toContainText(
    '没有匹配的 Deployment 事件',
  )
  await expect(page.getByRole('tabpanel', { name: '事件', exact: true })).not.toContainText(
    'Condition must not become an Event',
  )
  verifyBrowserEvidence(evidence)
})

test('Deployment delivery reads exact binding, selects latest records and preserves cached results on failure', async ({
  context,
  page,
}) => {
  const { state, evidence } = await setup(context, page, { bound: true })
  await page.goto(`${path}&tab=delivery`)
  const panel = page.getByRole('tabpanel', { name: '交付联动', exact: true })
  await expect(panel).toContainText('绑定的应用')
  for (const prefix of ['builds', 'workflows', 'releases']) {
    await expect(panel).toContainText(`${prefix}-latest`)
    await expect(panel).not.toContainText(`${prefix}-older`)
    await expect(panel).not.toContainText(`${prefix}-unrelated`)
  }
  await expect(panel.getByRole('link', { name: '绑定的应用', exact: true })).toHaveAttribute(
    'href',
    '/applications/app-a',
  )
  await expect(panel.getByRole('link', { name: 'builds-latest', exact: true })).toHaveAttribute(
    'href',
    '/builds/builds-latest',
  )
  state.failDelivery = true
  await page.getByRole('button', { name: '刷新 Deployment', exact: true }).click()
  await expect(page.locator('.soha-read-feedback-notification')).toContainText(
    'Synthetic builds unavailable',
  )
  await expect(panel).toContainText('builds-latest')
  state.failDelivery = false
  await page
    .locator('.soha-read-feedback-notification')
    .getByRole('button', { name: /^重试读取/ })
    .click()
  await expect(page.locator('.soha-read-feedback-notification')).toHaveCount(0)
  expect(state.writes).toHaveLength(0)
  verifyBrowserEvidence(evidence)
})

test('Deployment deletion confirms its resource scope', async ({ context, page }) => {
  const { state, evidence } = await setup(context, page)
  await page.goto(path)
  await page.getByRole('button', { name: '删除', exact: true }).click()
  await expect(page.getByRole('dialog')).toContainText('cluster-a / monitoring / api')
  await page.getByRole('button', { name: '取消', exact: true }).click()
  expect(state.writes).toHaveLength(0)
  verifyBrowserEvidence(evidence)
})

test('Deployment current revision filters Pods from a cold detail link', async ({
  context,
  page,
}) => {
  const { evidence } = await setup(context, page)
  await page.goto(`${path}&tab=pods`)
  const panel = page.getByRole('tabpanel', { name: 'Pods', exact: true })
  await expect(panel.getByRole('link', { name: 'api-old-002', exact: true })).toBeVisible()
  const currentRevision = panel.getByRole('radio', { name: '当前版本', exact: true })
  await expect(currentRevision).toBeEnabled()
  await panel.getByText('当前版本', { exact: true }).click()
  await expect(panel.getByRole('link', { name: 'api-new-000', exact: true })).toBeVisible()
  await expect(panel.getByRole('link', { name: 'api-old-002', exact: true })).toHaveCount(0)
  verifyBrowserEvidence(evidence)
})

test('Deployment complete Pod table virtualizes, filters and stays bounded on narrow screens', async ({
  context,
  page,
}) => {
  const { state, evidence } = await setup(context, page, { count: 80 })
  await page.goto(`${path}&tab=pods`)
  await expect(page.locator('.soha-deployment-pods')).toContainText('80 / 80')
  expect(
    await page.locator('.ant-table-tbody-virtual-holder-inner .ant-table-row').count(),
  ).toBeLessThan(50)
  await expect(page.locator('.soha-deployment-pods .ant-pagination')).toHaveCount(0)
  const region = page
    .getByRole('tabpanel', { name: 'Pods', exact: true })
    .getByRole('region', { name: '资源列表，可连续滚动' })
  await region.focus()
  await region.press('End')
  await expect.poll(() => region.evaluate((el) => el.scrollTop)).toBeGreaterThan(500)
  const anchor = () =>
    region.evaluate((el) => {
      const top = el.getBoundingClientRect().top
      const row = [...el.querySelectorAll<HTMLElement>('[data-row-key]')].find(
        (item) => item.getBoundingClientRect().bottom > top + 1,
      )
      return {
        key: row?.dataset.rowKey,
        offset: row ? Math.round(row.getBoundingClientRect().top - top) : 0,
      }
    })
  const before = await anchor()
  state.pods.unshift({ ...state.pods[0], name: 'api-new-inserted' })
  await page.getByRole('button', { name: '刷新 Deployment', exact: true }).click()
  await expect(page.locator('.soha-deployment-pods')).toContainText('81 / 81')
  await expect.poll(anchor).toEqual(before)
  await page.getByRole('textbox', { name: '搜索 Pod' }).fill('079')
  await expect(page.getByRole('link', { name: 'api-new-079', exact: true })).toHaveAttribute(
    'href',
    /clusterId=cluster-a&namespace=monitoring/,
  )
  await switchThemeMode(page, 'dark')
  await page.setViewportSize({ width: 900, height: 1000 })
  await expect
    .poll(() =>
      page.locator('.soha-deployment-detail').evaluate((el) => el.scrollWidth - el.clientWidth),
    )
    .toBeLessThanOrEqual(1)
  await page.setViewportSize({ width: 320, height: 900 })
  await expect
    .poll(() =>
      page.locator('.soha-deployment-detail').evaluate((el) => el.scrollWidth - el.clientWidth),
    )
    .toBeLessThanOrEqual(1)
  verifyBrowserEvidence(evidence)
})

test('Deployment readonly and zero-replica states do not fabricate write capability or zero metrics', async ({
  context,
  page,
}) => {
  const { state, evidence } = await setup(context, page, { readonly: true, zero: true })
  await page.goto(`${path}&tab=metrics`)
  const actions = page.locator('.soha-workload-detail-actions')
  await expect(actions.getByRole('button')).toHaveCount(1)
  await expect(actions.getByRole('button', { name: '刷新 Deployment', exact: true })).toBeVisible()
  await expect(actions.getByRole('button', { name: '差异对比', exact: true })).toHaveCount(0)
  await expect(actions.getByRole('button', { name: '扩缩容', exact: true })).toHaveCount(0)
  await expect(actions.getByRole('button', { name: '重启', exact: true })).toHaveCount(0)
  await expect(actions.getByRole('button', { name: '删除', exact: true })).toHaveCount(0)
  await expect(page.locator('.soha-pod-detail-metric-missing')).toHaveCount(4)
  await expect(page.locator('.soha-pod-detail-metrics')).toContainText('当前没有 Pod，暂无指标')
  await page.getByRole('tab', { name: '交付联动', exact: true }).click()
  await expect(page.getByRole('tabpanel', { name: '交付联动', exact: true })).toContainText(
    '无权查看交付联动',
  )
  expect(
    state.reads.some((endpoint) =>
      ['/applications', '/application-environments', '/builds', '/workflows', '/releases'].includes(
        endpoint,
      ),
    ),
  ).toBe(false)
  expect(state.writes).toHaveLength(0)
  verifyBrowserEvidence(evidence)
})

test('Deployment history omits template comparison and preserves rollback controls', async ({
  context,
  page,
}) => {
  const { state, evidence } = await setup(context, page)
  await page.goto(`${path}&tab=revisions`)
  await expect(page.locator('.soha-workload-history-row')).toHaveCount(8)
  await expect(page.getByRole('button', { name: /模板与差异/ })).toHaveCount(0)
  await expect(
    page.getByRole('button', { name: '回滚到此版本', exact: true }).first(),
  ).toBeVisible()
  expect(state.reads.some((item) => item.includes('/replicasets/') && item.endsWith('/yaml'))).toBe(
    false,
  )
  verifyBrowserEvidence(evidence)
})

test('Deployment YAML links open the last tab with the shared editor', async ({
  context,
  page,
}) => {
  const { state, evidence } = await setup(context, page)
  await page.goto(`${path}&tab=yaml`)
  await switchThemeMode(page, 'dark')
  const tabs = page.getByRole('tab')
  await expect(tabs.last()).toHaveText('YAML')
  await expect(tabs.last()).toHaveAttribute('aria-selected', 'true')
  await expect(
    page.locator('.soha-k8s-yaml-editor .editor.modified .view-lines:not(.line-delete)'),
  ).toBeVisible()
  const draftInput = page.getByRole('textbox', { name: 'YAML 草稿编辑器', exact: true })
  await draftInput.focus()
  await expect(draftInput).toBeFocused()
  await expect(page.locator('.soha-k8s-yaml-footer')).toContainText('语法正确')
  await expect(page.getByRole('button', { name: /项诊断/ })).toHaveCount(0)
  await expect(page.locator('.soha-workload-detail-actions')).not.toContainText('YAML')
  expect(state.reads.filter((item) => item.endsWith('/deployments/api/yaml'))).toHaveLength(1)
  verifyBrowserEvidence(evidence)
})

test('Deployment YAML fills both detail layouts and opens diagnostics above the editor', async ({
  context,
  page,
}) => {
  const { state, evidence } = await setup(context, page)
  state.yaml = deploymentYaml.replace('kind: Deployment\n', '')
  await page.setViewportSize({ width: 1500, height: 952 })
  let finishYamlRead: () => void = () => {}
  const yamlRead = new Promise<void>((resolve) => {
    finishYamlRead = resolve
  })
  await page.route('**/deployments/api/yaml?*', async (route) => {
    await yamlRead
    await route.fallback()
  })
  await page.goto('/workloads/deployments?clusterId=cluster-a&namespace=monitoring')
  await page.getByRole('button', { name: 'api', exact: true }).click()
  await page.getByRole('tab', { name: 'YAML', exact: true }).click()
  const workspace = page.locator('.soha-k8s-yaml-workspace.is-inline')
  try {
    await expect(page.getByLabel('正在加载 YAML')).toBeVisible()
    await expect(page.locator('.soha-k8s-yaml-toolbar')).toHaveCount(0)
    await expect(page.getByRole('textbox', { name: 'YAML 草稿编辑器' })).toHaveCount(0)
  } finally {
    finishYamlRead()
  }
  const editor = workspace.locator('.soha-k8s-yaml-editor')
  const fitDetailPane = async (container: string) => {
    await expect(page.locator(container).locator(editor)).toBeVisible()
    await expect
      .poll(() =>
        workspace.evaluate((node, selector) => {
          const pane = node.closest<HTMLElement>(selector)!
          const bottom =
            pane.getBoundingClientRect().bottom - parseFloat(getComputedStyle(pane).paddingBottom)
          return Math.abs(bottom - node.getBoundingClientRect().bottom)
        }, container),
      )
      .toBeLessThan(3)
  }
  await fitDetailPane('.soha-split-card-drawer__body')

  const trigger = workspace.locator('.soha-yaml-inline-toolbar').getByRole('button', {
    name: '1 项诊断',
    exact: true,
  })
  const diagnostics = page.getByRole('region', { name: 'YAML 诊断', exact: true })
  await expect(trigger).toBeVisible()
  await expect(diagnostics).toBeHidden()
  const before = (await editor.boundingBox())!.height
  await trigger.click()
  await expect(diagnostics).toBeVisible()
  await expect(diagnostics.getByText('YAML 诊断', { exact: true })).toHaveCount(0)
  await expect(diagnostics).toContainText('缺少必填字段 kind。')
  const expectDiagnosticsInPane = async () => {
    await expect
      .poll(() =>
        diagnostics.evaluate((node) => {
          const pane = node.closest('.soha-k8s-yaml-workspace')!.getBoundingClientRect()
          const popup = node.getBoundingClientRect()
          return popup.left >= pane.left - 1 && popup.right <= pane.right + 1
        }),
      )
      .toBe(true)
  }
  await expectDiagnosticsInPane()
  expect((await editor.boundingBox())!.height).toBe(before)
  await diagnostics.getByRole('button', { name: /缺少必填字段 kind/ }).click()
  await expect(diagnostics).toBeHidden()
  await expect(workspace.getByRole('textbox', { name: 'YAML 草稿编辑器' })).toBeFocused()

  await page.setViewportSize({ width: 760, height: 840 })
  await fitDetailPane('.ant-drawer-body')
  await trigger.click()
  await expect(diagnostics).toBeVisible()
  await expectDiagnosticsInPane()
  await diagnostics.getByRole('button', { name: /缺少必填字段 kind/ }).click()
  await page.setViewportSize({ width: 1500, height: 952 })
  await fitDetailPane('.soha-split-card-drawer__body')
  expect(state.yamlWrites).toEqual([])
  verifyBrowserEvidence(evidence)
})

test('Deployment YAML formatting preserves the cluster sequence indentation', async ({
  context,
  page,
}) => {
  const { state, evidence } = await setup(context, page)
  state.yaml =
    deploymentYaml.replace(
      '        - name: api\n          image:',
      '      - name: api\n        image:',
    ) + '\n'
  await page.goto(`${path}&tab=yaml`)
  const workspace = page.locator('.soha-k8s-yaml-workspace.is-inline')
  const format = workspace.getByRole('button', { name: '格式化', exact: true })
  const editor = workspace.getByRole('textbox', { name: 'YAML 草稿编辑器', exact: true })
  const lines = workspace.locator('.editor.modified .view-lines:not(.line-delete) .view-line')
  const readLines = async () =>
    (await lines.allTextContents()).map((line) => line.replaceAll('\u00a0', ' '))

  await expect.poll(readLines).toContain('      - name: api')
  await format.click()
  await expect(workspace.locator('.soha-k8s-yaml-counts')).toHaveText('无变更')

  await editor.focus()
  await editor.press('ControlOrMeta+a')
  await page.keyboard.insertText(deploymentYaml.replace('replicas: 3', 'replicas:    5') + '\n')
  await expect.poll(readLines).toContain('  replicas:    5')
  await format.click()
  await expect.poll(readLines).toContain('  replicas: 5')
  await expect.poll(readLines).toContain('      - name: api')
  await expect(workspace.locator('.soha-k8s-yaml-counts')).toHaveText('+1−1')
  await expect(workspace.getByText('无法格式化 YAML。', { exact: true })).toHaveCount(0)
  await expect(page.locator('.ant-message-error')).toHaveCount(0)
  expect(state.yamlWrites).toEqual([])
  verifyBrowserEvidence(evidence)
})

test('Deployment YAML shows inline changes, reverts a hunk and requires confirmation before applying', async ({
  context,
  page,
}, info) => {
  const { state, evidence } = await setup(context, page)
  await page.setViewportSize({ width: 1264, height: 952 })
  await page.goto('/workloads/deployments?clusterId=cluster-a&namespace=monitoring')
  await page.getByRole('button', { name: 'api', exact: true }).click()
  const detail = page.locator('.soha-split-detail-surface')
  await detail.getByRole('tab', { name: 'YAML', exact: true }).click()
  const workspace = detail.locator('.soha-k8s-yaml-workspace')
  const diff = workspace.locator('.monaco-diff-editor')
  const editor = workspace.getByRole('textbox', { name: 'YAML 草稿编辑器', exact: true })
  const apply = workspace.getByRole('button', { name: /应\s*用$/ })
  const previous = workspace.getByRole('button', { name: '上一处', exact: true })
  const next = workspace.getByRole('button', { name: '下一处', exact: true })
  const undo = workspace.getByRole('button', { name: '撤销此处变更', exact: true })
  const deletedLine = diff.locator('.view-zones .line-delete-selectable:visible')
  const changedCharacter = diff.locator('.editor.modified .char-insert:visible')
  const draftLines = diff.locator('.editor.modified .view-lines:not(.line-delete)')
  await expect(draftLines).toBeVisible()
  await editor.focus()
  await expect(editor).toBeFocused()
  await expect(diff).toHaveCount(1)
  await expect(diff).not.toHaveClass(/side-by-side/)
  await expect(apply).toBeDisabled()
  await expect(draftLines).toContainText('replicas: 3')

  const changeReplicas = async (replicas: string) => {
    await diff
      .locator('.editor.modified .view-line')
      .filter({ hasText: 'replicas: 3' })
      .click({ position: { x: 175, y: 8 } })
    await expect(workspace.locator('.soha-k8s-yaml-footer')).toContainText('Ln 18, Col 14')
    await editor.press('Backspace')
    await page.keyboard.insertText(replicas)
    await expect(deletedLine).toContainText('replicas: 3')
    await expect(changedCharacter).toBeVisible()
    await expect(draftLines).toContainText(`replicas: ${replicas}`)
  }
  await changeReplicas('5')
  const hasColor = (element: HTMLElement, channel: 'red' | 'green') => {
    const [red, green, blue] = getComputedStyle(element)
      .backgroundColor.match(/[\d.]+/g)!
      .map(Number)
    return channel === 'red' ? red > green && red > blue : green > red && green > blue
  }
  expect(await deletedLine.evaluate(hasColor, 'red' as const)).toBe(true)
  expect(await changedCharacter.evaluate(hasColor, 'green' as const)).toBe(true)
  await expect
    .poll(() => workspace.evaluate((node) => node.getBoundingClientRect().width))
    .toBeLessThan(600)
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  await page.screenshot({ path: info.outputPath('yaml-inline.png') })
  await next.click()
  await previous.click()
  await undo.click()
  await expect(deletedLine).toHaveCount(0)
  await expect(draftLines).toContainText('replicas: 3')
  await expect(apply).toBeDisabled()
  expect(state.yamlWrites).toEqual([])

  await changeReplicas('6')
  const dialog = page.getByRole('dialog', { name: '确认应用 YAML', exact: true })
  await apply.click()
  await expect(dialog).toContainText('replicas: 3')
  await expect(dialog).toContainText('replicas: 6')
  await expect(dialog).not.toContainText('apiVersion')
  await expect(dialog).toHaveCSS('opacity', '1')
  await expect(dialog).not.toHaveClass(/zoom-(appear|enter)/)
  await page.screenshot({ path: info.outputPath('yaml-confirm.png') })
  expect(state.yamlWrites).toEqual([])
  await dialog.getByRole('button', { name: /^取\s*消$/ }).click()
  await expect(dialog).toBeHidden()
  await expect(draftLines).toContainText('replicas: 6')
  expect(state.yamlWrites).toEqual([])
  await apply.click()
  await dialog.getByRole('button', { name: '确认应用', exact: true }).click()
  await expect
    .poll(() => state.yamlWrites)
    .toEqual([
      {
        method: 'PUT',
        namespace: 'monitoring',
        body: { content: deploymentYaml.replace('replicas: 3', 'replicas: 6') },
      },
    ])
  await expect(dialog).toBeHidden()
  await expect(workspace.getByRole('status')).toHaveText('无变更')
  await expect(apply).not.toHaveClass(/ant-btn-loading/)
  await expect(apply).toBeDisabled()
  await expect(deletedLine).toHaveCount(0)
  verifyBrowserEvidence(evidence)
})

test('Deployment history aligns its current-template tag and keeps the refresh indicator before its refresh button', async ({
  context,
  page,
}) => {
  const { evidence } = await setup(context, page)
  await page.goto(`${path}&tab=revisions`)
  const actions = page.locator('.soha-workload-detail-actions')
  const toggle = actions.getByRole('switch', { name: /自动刷新/ })
  const refresh = actions.getByRole('button', { name: '刷新 Deployment', exact: true })
  const row = page.locator('.soha-workload-history-row').first()
  const tag = row.locator('.soha-metadata-tag')
  const time = row.locator('.ant-typography-secondary').first()
  for (const dark of [false, true]) {
    if (dark) await switchThemeMode(page, 'dark')
    for (const width of [1373, 900, 320]) {
      await page.setViewportSize({ width, height: 1502 })
      await expect
        .poll(async () => {
          const indicator = await toggle.boundingBox(),
            button = await refresh.boundingBox()
          return Boolean(
            indicator && button && (indicator.y < button.y - 1 || indicator.x < button.x),
          )
        })
        .toBe(true)
      if (width > 320)
        await expect
          .poll(async () => {
            const label = await tag.boundingBox(),
              text = await time.boundingBox()
            return label && text
              ? Math.abs(label.y + label.height / 2 - text.y - text.height / 2)
              : 100
          })
          .toBeLessThanOrEqual(1)
      await expect
        .poll(() =>
          page.locator('.soha-deployment-detail').evaluate((el) => el.scrollWidth - el.clientWidth),
        )
        .toBeLessThanOrEqual(1)
    }
  }
  await page.setViewportSize({ width: 1373, height: 1502 })
  await switchThemeMode(page, 'light')
  await page.screenshot({
    path: '../preview/runtime-private/wl01-header-feedback/history-aligned-mock.png',
  })
  verifyBrowserEvidence(evidence)
})
