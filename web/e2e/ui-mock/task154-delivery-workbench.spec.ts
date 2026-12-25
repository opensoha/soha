import { test, expect } from '@playwright/test'
import { installMocks, verifyBrowserEvidence } from '../fixtures/mock-app'
import { activeInspector } from '../fixtures/shell'
import { task114Response } from '../fixtures/task114-delivery'

const sampleBatch = {
  id: 'batch-demo-1',
  rootRunId: 'run-demo-1',
  workflowId: 'wf-demo-1',
  workflowVersion: 1,
  name: '全链路混合发布',
  mode: 'service_serial',
  status: 'completed',
  partialView: false,
  serviceCount: 1,
  targetCount: 1,
  buildCount: 1,
  definition: {
    name: '全链路混合发布',
    mode: 'service_serial',
    targets: [],
  },
  createdBy: 'opensoha',
  createdAt: '2026-12-19T12:00:00Z',
  updatedAt: '2026-12-19T12:05:00Z',
  targets: [
    {
      applicationName: '零售业务',
      serviceName: '订单 API',
      environmentName: '测试环境',
      target: {
        id: 'tgt-api',
        applicationId: 'retail',
        applicationEnvironmentId: 'retail-test',
        serviceId: 'order-api',
        clusterId: 'cluster-a',
        namespace: 'retail-test',
        workloadKind: 'Deployment',
        workloadName: 'order-api',
        executorKind: 'workload_patch',
        enabled: true,
      },
      action: 'build_deploy',
      status: 'completed',
    },
  ],
  nodes: [
    { nodeId: 'n-build', stage: 'build', status: 'succeeded', summary: '构建完成' },
    { nodeId: 'n-deploy', stage: 'deploy', status: 'succeeded', summary: '部署完成' },
    { nodeId: 'n-notify', stage: 'notify', status: 'succeeded', summary: '通知已发送' },
  ],
}

test('Task154 flat delivery routes render single-row toolbars and batch split inspector', async ({
  context,
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 960 })
  const evidence = await installMocks(context, page, (url, method) => {
    const path = url.pathname.replace(/^\/api\/v1/, '')
    if (path === '/access/permission-snapshot') {
      return {
        body: {
          data: {
            permissionKeys: [
              'workbench.delivery.view',
              'delivery.applications.view',
              'delivery.application-services.view',
              'delivery.workflows.view',
              'delivery.releases.view',
              'delivery.execution-tasks.view',
              'delivery.environments.view',
              'delivery.registries.view',
              'delivery.runners.view',
              'delivery.signing-keys.view',
              'delivery.tests.view',
              'platform.clusters.view',
              'platform.pods.view',
            ],
          },
        },
      }
    }
    if (method === 'GET' && path === '/delivery/execution-history') {
      return {
        body: {
          data: {
            items: [
              {
                id: 'batch-demo-1',
                kind: 'batch',
                createdAt: sampleBatch.createdAt,
                batch: sampleBatch,
              },
            ],
          },
        },
      }
    }
    if (method === 'GET' && path === '/delivery-batches') {
      const appId = url.searchParams.get('applicationId')
      const wfId = url.searchParams.get('workflowId')
      if (wfId === 'wf-demo-1' || appId === 'retail') {
        return {
          body: {
            data: [
              {
                ...sampleBatch,
                id: 'batch-demo-1',
                createdAt: '2026-12-19T12:00:00Z',
                status: 'completed',
                nodes: [
                  {
                    nodeId: 'n-build',
                    stage: 'build',
                    status: 'completed',
                    startedAt: '2026-12-19T12:00:00Z',
                    finishedAt: '2026-12-19T12:01:30Z',
                  },
                ],
              },
              {
                ...sampleBatch,
                id: 'batch-demo-2',
                createdAt: '2026-12-19T12:30:00Z',
                status: 'failed',
                nodes: [
                  {
                    nodeId: 'n-build',
                    stage: 'build',
                    status: 'failed',
                    startedAt: '2026-12-19T12:30:00Z',
                    finishedAt: '2026-12-19T12:30:45Z',
                  },
                ],
              },
            ],
          },
        }
      }
      return { body: { data: [sampleBatch] } }
    }
    if (method === 'GET' && path === '/delivery-batches/batch-demo-1') {
      return { body: { data: sampleBatch } }
    }
    if (method === 'GET' && path === '/delivery/workflow-catalog') {
      return {
        body: {
          data: {
            items: [
              {
                id: 'application_workflow/retail/retail-test',
                sourceKind: 'application_workflow',
                sourceId: 'retail-test',
                name: '开发极速流',
                context: '构建后直推测试环境',
                enabled: true,
                scopes: [
                  {
                    applicationId: 'retail',
                    applicationName: '零售业务',
                    applicationEnvironmentId: 'retail-test',
                    environmentId: 'env-test',
                    environmentKey: 'test',
                    environmentName: '测试',
                    exists: true,
                  },
                ],
              },
              {
                id: 'delivery_workflow/wf-demo-1',
                sourceKind: 'delivery_workflow',
                sourceId: 'wf-demo-1',
                name: '核心交易全链路发布（Recipe v2）',
                context: 'service_serial',
                enabled: true,
                scopes: [
                  {
                    applicationId: 'retail',
                    applicationName: '零售业务',
                    applicationEnvironmentId: 'retail-prod',
                    environmentId: 'env-prod',
                    environmentKey: 'prod',
                    environmentName: '生产',
                    exists: true,
                  },
                ],
              },
              {
                id: 'build_source/retail/bs-api',
                sourceKind: 'build_source',
                sourceId: 'bs-api',
                name: 'Order API Dockerfile',
                context: 'repo_dockerfile',
                enabled: true,
                scopes: [
                  {
                    applicationId: 'retail',
                    applicationName: '零售业务',
                    exists: true,
                  },
                ],
              },
            ],
            total: 3,
            offset: 0,
            limit: 12,
            hasMore: false,
          },
        },
      }
    }
    if (method === 'GET' && path === '/delivery-workflows') {
      return { body: { data: [] } }
    }
    if (method === 'GET' && path === '/delivery/release-bundles') {
      return { body: { data: [] } }
    }
    if (method === 'GET' && path === '/delivery/test-plans') {
      return { body: { data: [] } }
    }
    if (method === 'GET' && path === '/delivery/runner-identities') {
      return { body: { data: [] } }
    }
    if (method === 'GET' && path === '/delivery/signing-keys') {
      return { body: { data: [] } }
    }
    return task114Response(url, method)
  })
  page.on('pageerror', (error) => evidence.fatal.push(error.message))

  for (const route of [
    '/delivery/workflows',
    '/delivery/batches',
    '/delivery/release-bundles',
    '/delivery/test-plans',
    '/delivery/runners',
    '/delivery/signing-keys',
  ]) {
    await page.goto(route)
    await expect(page.locator('.soha-page')).toBeVisible()
    await expect(page.locator('.soha-workbench-toolbar').first()).toBeVisible()
  }

  await page.goto('/delivery/workflows')
  const workflowCards = page.locator('.soha-workflow-definition')
  await expect(workflowCards).toHaveCount(3)
  await expect(workflowCards.first().locator('.soha-execution-trend__plot')).toBeVisible()
  await expect(workflowCards.first().locator('.soha-workflow-catalog__card-actions')).toBeVisible()
  const box1 = await workflowCards.nth(0).boundingBox()
  const box2 = await workflowCards.nth(1).boundingBox()
  expect(box1).not.toBeNull()
  expect(box2).not.toBeNull()
  expect(box1!.y).toBe(box2!.y)
  expect(box2!.x).toBeGreaterThan(box1!.x)
  for (let i = 0; i < 3; i++) {
    const cardBox = await workflowCards.nth(i).boundingBox()
    expect(cardBox!.height).toBeLessThanOrEqual(175)
  }

  await page.goto('/delivery/batches')
  await expect(page.getByText('batch-demo-1').first()).toBeVisible()
  await page.locator('a[href="/delivery/batches/batch-demo-1"]').first().click()
  const inspector = activeInspector(page, 'delivery-split-detail-inspector')
  await expect(inspector).toBeVisible()
  await expect(inspector).toContainText('全链路混合发布')
  verifyBrowserEvidence(evidence)
})

test('Task154 application cards are compact and Plan A workspace opens Column 4 from matrix', async ({
  context,
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 960 })
  const evidence = await installMocks(context, page, (url, method) => {
    if (
      method === 'GET' &&
      /\/applications\/retail\/application-environments\/[^/]+\/services\/[^/]+\/pods$/.test(
        url.pathname,
      )
    ) {
      return { body: { data: { status: 'available', items: [] } } }
    }
    return task114Response(url, method)
  })
  page.on('pageerror', (error) => evidence.fatal.push(error.message))

  await page.goto('/applications')
  const appCard = page.locator('.soha-application-card').first()
  await expect(appCard).toBeVisible()
  await expect(page.getByText('查看应用')).toHaveCount(0)
  await appCard.click()
  await expect(page).toHaveURL(/\/applications\/retail/)

  await expect(page.locator('.soha-service-selector')).toHaveCount(0)
  const workspaceBar = page.locator('.soha-application-workspace-bar__actions')
  await expect(workspaceBar).toBeVisible()
  await expect(workspaceBar.getByRole('button', { name: /交付流水线/ })).toBeVisible()
  await expect(workspaceBar.getByRole('button', { name: '刷新应用运行态' })).toBeVisible()
  await expect(workspaceBar.getByRole('button', { name: '应用设置' })).toBeVisible()

  await page
    .getByRole('navigation', { name: '选择环境', exact: true })
    .getByRole('button', { name: '全部环境', exact: true })
    .click()
  const matrix = page.getByRole('region', { name: '多服务多环境状态矩阵', exact: true })
  await expect(matrix).toBeVisible()
  const firstCell = matrix.locator('button.soha-service-matrix__cell').first()
  await expect(firstCell).toBeVisible()
  await firstCell.click()
  await expect(page).toHaveURL(/view=matrix/)
  await expect(page).toHaveURL(/serviceId=/)
  const inspector = activeInspector(page, 'application-service-detail-inspector')
  await expect(inspector).toBeVisible()
  await expect(inspector.getByRole('combobox', { name: '切换服务' })).toBeVisible()
  await expect(inspector.getByRole('combobox', { name: '切换环境' })).toBeVisible()
  verifyBrowserEvidence(evidence)
})
