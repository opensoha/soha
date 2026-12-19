import { test, expect, type BrowserContext, type Page } from '@playwright/test'
import { installMocks, verifyBrowserEvidence } from '../fixtures/mock-app'
import { verifyGeometry } from '../fixtures/geometry'
import { activeInspector, closeInspectorButton, switchThemeMode } from '../fixtures/shell'

const stamp = '2026-10-14T00:00:00Z'
const vm = {
  id: 'vm-demo',
  name: 'sample-vm',
  provider: 'pve',
  connectionId: 'pve-demo',
  powerState: 'running',
  status: 'running',
  cpu: 2,
  memoryMiB: 2048,
  diskGiB: 20,
  allowedActions: ['stop', 'restart'],
  updatedAt: stamp,
}
const host = {
  id: 'host-demo',
  name: 'sample-host',
  status: 'online',
  endpoint: 'http://agent.example.test',
  architecture: 'amd64',
  vmId: vm.id,
  vmName: vm.name,
  updatedAt: stamp,
  config: {
    hardwareFingerprint: {
      productSerial: 'SN-DEMO-01',
      productUuid: '11111111-2222-3333-4444-555555555555',
      sysVendor: 'Dell Inc.',
      productName: 'PowerEdge R750',
      macAddresses: ['52:54:00:aa:bb:cc'],
      observedAt: stamp,
    },
  },
}
const project = {
  id: 'project-demo',
  name: 'sample-project',
  hostId: host.id,
  sourceKind: 'inline_compose',
  status: 'running',
  desiredState: 'running',
  composeContent: 'services: {}',
  updatedAt: stamp,
}
const resource = (domain: string, kind: string, id: string, displayName: string) => ({
  domain,
  kind,
  id,
  displayName,
})
const vmRef = resource('virtualization', 'vm', vm.id, vm.name)
const hostRef = resource('container_runtime', 'runtime_host', host.id, host.name)
const projectRef = resource('container_runtime', 'project', project.id, project.name)
const menus = [
  ['compute-workbench', '/compute', '计算资源'],
  ['compute-workbench-overview', '/compute/overview', '总览'],
  ['virtualization-workbench', '/compute/virtualization', '虚拟化'],
  ['virtualization-workbench-vms', '/compute/virtualization/vms', '虚拟机'],
  ['virtualization-workbench-clusters', '/compute/virtualization/clusters', '虚拟化平台'],
  ['virtualization-workbench-images', '/compute/virtualization/images', '系统镜像'],
  ['virtualization-workbench-storage', '/compute/virtualization/storage', '虚拟化存储'],
  ['virtualization-workbench-flavors', '/compute/virtualization/flavors', '实例规格'],
  ['docker-workbench', '/compute/runtimes', 'Docker'],
  ['docker-workbench-hosts', '/compute/runtimes/hosts', 'Docker 主机'],
  ['docker-workbench-projects', '/compute/runtimes/projects', 'Docker 容器'],
]
async function mocks(context: BrowserContext, page: Page) {
  const state = {
    relationPaged: false,
    relationStatus: 200,
    hostStatus: 200,
    writes: [] as string[],
    relationReads: 0,
  }
  const dockerOp = {
    id: 'op-demo',
    operationKind: 'project_deploy',
    status: 'succeeded',
    hostId: host.id,
    projectId: project.id,
    startedAt: stamp,
    finishedAt: stamp,
    requestedBy: 'deployer',
    operationState: { cancelable: false, retryable: false },
  }
  const evidence = await installMocks(context, page, (url, method) => {
    const path = url.pathname
    if (path === '/api/v1/access/permission-snapshot')
      return {
        body: {
          data: {
            permissionKeys: [
              'workbench.compute.view',
              'workbench.delivery.view',
              'delivery.workflows.view',
              ...['vms', 'clusters', 'images', 'storage', 'flavors', 'operations', 'sync'].map(
                (kind) => `virtualization.${kind}.view`,
              ),
              'virtualization.flavors.create',
              'virtualization.clusters.test',
              ...['hosts', 'projects', 'services', 'ports', 'operations'].map(
                (kind) => `docker.${kind}.view`,
              ),
              'docker.projects.create',
              'docker.projects.deploy',
              'docker.ports.create',
            ],
            visibleMenuIds: menus.map(([id]) => id),
            visibleMenus: menus.map(([id, path, labelZh]) => ({
              id,
              path,
              labelZh,
              parentId: id === 'compute-workbench' ? undefined : 'compute-workbench',
            })),
          },
        },
      }
    if (path === '/api/v1/modules')
      return {
        body: {
          data: ['virtualization', 'docker'].map((id) => ({
            descriptor: { id, name: id, defaultPath: '/compute/overview' },
            enabled: true,
          })),
        },
      }
    if (method !== 'GET') {
      state.writes.push(`${method} ${path}`)
      if (path === '/api/v1/auth/stream-ticket')
        return { body: { data: { ticket: 'synthetic-ticket', expiresAt: stamp } } }
      if (path === '/api/v1/virtualization/flavors' && method === 'POST')
        return {
          status: 422,
          body: { error: { code: 'invalid', message: '规格名称已被使用，请修改后保存' } },
        }
      return undefined
    }
    if (path === '/api/v1/compute/overview')
      return {
        body: {
          data: {
            generatedAt: stamp,
            freshness: { status: 'fresh', observedAt: stamp },
            virtualization: {
              status: 'ok',
              summary: {
                connectionsTotal: 1,
                connectionsHealthy: 1,
                connectionsDegraded: 0,
                connectionsUnsynced: 0,
                vmsTotal: 1,
                vmsRunning: 1,
                vmsStopped: 0,
                vmsError: 0,
              },
            },
            runtimes: { status: 'ok', summary: { total: 1, available: 1, error: 0 } },
            attention: [],
            providerHealth: [],
          },
        },
      }
    if (path === '/api/v1/compute/provider-instances') return { body: { items: [] } }
    if (path === '/api/v1/docker/operations/op-demo') return { body: { data: dockerOp } }
    if (path === '/api/v1/docker/operations/op-demo/logs')
      return {
        body: {
          data: [
            {
              id: 'log-op-demo',
              createdAt: stamp,
              logLevel: 'info',
              message: 'compose up finished cleanly',
            },
          ],
        },
      }
    if (path === '/api/v1/delivery-batches/batch-demo')
      return {
        body: {
          data: {
            id: 'batch-demo',
            rootRunId: 'run-demo',
            status: 'completed',
            definition: { name: 'Docker 发布批次', targets: [] },
            targets: [],
            nodes: [],
            serviceCount: 1,
            targetCount: 1,
            buildCount: 0,
            createdBy: 'deployer',
            createdAt: stamp,
            updatedAt: stamp,
          },
        },
      }
    if (path.startsWith('/api/v1/compute/resources/') && path.endsWith('/relations')) {
      state.relationReads++
      if (state.relationStatus !== 200)
        return {
          status: state.relationStatus,
          body: { error: { code: 'unavailable', message: '关系记录暂不可读' } },
        }
      return {
        body: {
          data: {
            resource: path.includes('/project/') ? projectRef : hostRef,
            nextCursor:
              state.relationPaged && !url.searchParams.has('cursor') ? 'next-batch' : undefined,
            relations: url.searchParams.has('cursor')
              ? [
                  {
                    from: resource('virtualization', 'image', 'image-demo', 'source-image'),
                    to: hostRef,
                    type: 'derived_from',
                    source: 'persisted',
                    observedAt: stamp,
                  },
                ]
              : [
                  {
                    from: vmRef,
                    to: hostRef,
                    type: 'provisions',
                    source: 'persisted',
                    observedAt: stamp,
                    stale: true,
                  },
                  {
                    from: projectRef,
                    to: hostRef,
                    type: 'runs_on',
                    source: 'derived',
                    observedAt: stamp,
                  },
                ],
          },
        },
      }
    }
    if (path === '/api/v1/virtualization/clusters')
      return {
        body: {
          data: [
            {
              id: 'pve-demo',
              name: 'sample-connection',
              provider: 'pve',
              enabled: true,
              endpoint: 'https://pve.example.test',
              vmCount: 1,
              config: {},
            },
          ],
        },
      }
    if (path === '/api/v1/virtualization/vms')
      return { body: { data: { items: [vm], total: 1, page: 1, pageSize: 15 } } }
    if (path === '/api/v1/virtualization/vms/vm-demo/detail')
      return { body: { data: { vm, disks: [], networks: [], operations: [] } } }
    if (path === '/api/v1/virtualization/images')
      return {
        body: {
          data: {
            items: [
              {
                id: 'image-demo',
                name: 'sample-image',
                provider: 'pve',
                type: url.searchParams.get('category') === 'storage' ? 'storage' : 'template',
                connectionId: 'pve-demo',
              },
            ],
            total: 1,
            page: 1,
            pageSize: 15,
          },
        },
      }
    if (path === '/api/v1/virtualization/flavors')
      return {
        body: {
          data: [
            { id: 'flavor-demo', name: 'sample-flavor', cpu: 2, memoryMiB: 2048, diskGiB: 20 },
          ],
        },
      }
    if (path === '/api/v1/virtualization/operations') return { body: { data: [] } }
    if (path === '/api/v1/docker/hosts/host-demo')
      return state.hostStatus === 200
        ? { body: { data: host } }
        : {
            status: state.hostStatus,
            body: { error: { code: 'forbidden', message: '主机访问已拒绝' } },
          }
    if (path === '/api/v1/docker/projects/project-demo') return { body: { data: project } }
    const lists: Record<string, unknown[]> = {
      hosts: [host],
      projects: [project],
      services: [],
      ports: [],
      operations: [],
    }
    const kind = path.replace('/api/v1/docker/', '')
    if (lists[kind])
      return {
        body: { data: { items: lists[kind], total: lists[kind].length, page: 1, pageSize: 15 } },
      }
    return undefined
  })
  return { state, evidence }
}

const routes = [
  ['/compute', '/compute/overview', '/compute/overview'],
  ['/compute/overview', '/compute/overview', '/compute/overview'],
  ['/compute/virtualization', '/compute/virtualization/vms', '/virtualization/vms'],
  ['/compute/virtualization/vms', '/compute/virtualization/vms', '/virtualization/vms'],
  [
    '/compute/virtualization/vms/vm-demo',
    '/compute/virtualization/vms/vm-demo',
    '/virtualization/vms/vm-demo/detail',
  ],
  ...['clusters', 'images', 'storage', 'flavors'].map((kind) => [
    `/compute/virtualization/${kind}`,
    `/compute/virtualization/${kind}`,
    `/virtualization/${kind === 'storage' ? 'images' : kind}`,
  ]),
  ['/compute/runtimes', '/compute/runtimes/hosts', '/docker/hosts'],
  ...['hosts', 'projects'].map((kind) => [
    `/compute/runtimes/${kind}`,
    `/compute/runtimes/${kind}`,
    `/docker/${kind}`,
  ]),
  [
    '/compute/runtimes/hosts/host-demo',
    '/compute/runtimes/hosts/host-demo',
    '/docker/hosts/host-demo',
  ],
  [
    '/compute/runtimes/projects/project-demo',
    '/compute/runtimes/projects/project-demo',
    '/docker/projects/project-demo',
  ],
]
for (const [route, target, request] of routes)
  test(`compute entry ${route}`, async ({ page, context }) => {
    const { evidence } = await mocks(context, page)
    await page.goto(route)
    await expect(page).toHaveURL(
      new RegExp(`${target.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}(?:\\?|$)`),
    )
    await expect
      .poll(() => evidence.requests.some((path) => path.startsWith(`/api/v1${request}`)))
      .toBe(true)
    await expect(page.locator('body')).not.toContainText('页面加载失败')
    verifyBrowserEvidence(evidence)
  })

test('relationship selection survives refresh and read failures while access denial removes evidence', async ({
  page,
  context,
}) => {
  const { state, evidence } = await mocks(context, page)
  await page.goto('/compute/runtimes/hosts/host-demo')
  await page.getByRole('tab', { name: '资源关系' }).click()
  await page.getByRole('button', { name: '选中关联对象 sample-project', exact: true }).focus()
  await page.keyboard.press('Enter')
  await expect(page.locator('.soha-compute-relation-row')).toHaveCount(1)
  await expect(
    page.getByRole('button', { name: '选中关联对象 sample-project', exact: true }),
  ).toHaveAttribute('aria-pressed', 'true')
  await page.getByRole('button', { name: '刷新资源关系' }).click()
  await expect.poll(() => state.relationReads).toBe(2)
  await expect(page.locator('.soha-compute-relation-row')).toHaveCount(1)
  await page.getByRole('textbox', { name: '筛选资源关系' }).fill('no-match')
  await expect(page.getByText('当前筛选没有关系')).toBeVisible()
  await page.getByRole('textbox', { name: '筛选资源关系' }).fill('')
  state.relationStatus = 503
  await page.getByRole('button', { name: '刷新资源关系' }).click()
  await expect(page.getByText('资源关系未更新，正在展示上次读取结果')).toBeVisible({
    timeout: 15_000,
  })
  await expect(page.locator('.soha-compute-relation-row')).toHaveCount(1)
  state.relationStatus = 403
  await expect(page.locator('.soha-read-feedback-notification')).toHaveCount(1)
  await page.getByRole('button', { name: '重试读取资源关系' }).click()
  await expect(page.getByText('资源关系无访问权限')).toBeVisible({ timeout: 15_000 })
  await expect(page.locator('.ant-notification-notice')).toHaveCount(0)
  await expect(page.locator('.soha-compute-relation-row')).toHaveCount(0)
  expect(state.writes.filter((path) => !path.includes('/auth/'))).toEqual([])
  verifyBrowserEvidence(evidence)
})

test('relationship pagination loads the remaining actual records without resource writes', async ({
  page,
  context,
}) => {
  const { state, evidence } = await mocks(context, page)
  state.relationPaged = true
  await page.goto('/compute/runtimes/hosts/host-demo')
  await page.getByRole('tab', { name: '资源关系' }).click()
  await expect(page.getByText('本次读取 2 条关系')).toBeVisible()
  await page.getByRole('button', { name: '继续加载关系' }).click()
  await expect(page.getByText('本次读取 3 条关系')).toBeVisible()
  await expect(page.locator('.soha-compute-relation-row')).toHaveCount(3)
  await expect(page.getByRole('button', { name: '继续加载关系' })).toHaveCount(0)
  expect(evidence.requests.some((path) => path.includes('cursor=next-batch'))).toBe(true)
  expect(state.writes.filter((path) => !path.includes('/auth/'))).toEqual([])
  verifyBrowserEvidence(evidence)
})

test('form rejection keeps input and contextual feedback', async ({ page, context }) => {
  const { state, evidence } = await mocks(context, page)
  await page.goto('/compute/virtualization/flavors')
  await page.getByRole('button', { name: '新增规格' }).click()
  const inspector = activeInspector(page, 'virtualization-flavor-form-inspector')
  await expect(inspector).toBeVisible()
  await inspector.getByLabel('名称', { exact: true }).fill('sample-flavor')
  await inspector.getByRole('button', { name: /^保\s*存$/ }).click()
  await expect(
    page.locator('.soha-operation-feedback').getByText('保存规格：操作请求失败'),
  ).toBeVisible()
  await expect(inspector.getByLabel('名称', { exact: true })).toHaveValue('sample-flavor')
  expect(state.writes.filter((path) => path.includes('/flavors'))).toHaveLength(1)
  verifyBrowserEvidence(evidence)
})

test('Docker host opens Pane-4 split detail with fingerprint, multi-hop to project, widen and close', async ({
  page,
  context,
}) => {
  const { evidence } = await mocks(context, page)
  await page.setViewportSize({ width: 1440, height: 1000 })
  await page.goto('/compute/runtimes/hosts')
  await expect(
    page.locator('.soha-admin-table-toolbar .soha-compute-toolbar.is-inline'),
  ).toBeVisible()
  await expect(page.locator('.soha-compute-filter-btn')).toHaveCount(0)
  await expect(page.getByRole('button', { name: '切换表格密度' })).toBeVisible()
  await expect(page.getByRole('button', { name: '列设置' })).toBeVisible()
  await expect(page.locator('.soha-vrt-query')).toHaveCount(0)
  await expect(page.getByText('VM 承载')).toBeVisible()
  await page.goto('/compute/virtualization/images')
  await expect(
    page.locator('.soha-admin-table-toolbar .soha-compute-toolbar.is-inline'),
  ).toBeVisible()
  await expect(page.locator('.soha-compute-filter-btn')).toHaveCount(0)
  await expect(page.getByRole('button', { name: '切换表格密度' })).toBeVisible()
  await expect(page.getByRole('button', { name: '列设置' })).toBeVisible()
  await page.screenshot({
    path: test.info().outputPath('compute-images-toolbar-1440.png'),
    fullPage: true,
    animations: 'disabled',
  })
  await page.goto('/compute/virtualization/clusters')
  await expect(
    page.locator('.soha-admin-table-toolbar .soha-compute-toolbar.is-inline'),
  ).toBeVisible()
  await expect(page.locator('.soha-compute-toolbar .ant-segmented')).toHaveCount(0)
  await expect(page.locator('.ant-table-column-sorters').first()).toBeVisible()
  await page.screenshot({
    path: test.info().outputPath('compute-clusters-toolbar-1440.png'),
    fullPage: true,
    animations: 'disabled',
  })
  await page.goto('/compute/runtimes/projects')
  await expect(
    page.locator('.soha-admin-table-toolbar .soha-compute-toolbar.is-inline'),
  ).toBeVisible()
  await expect(page.getByRole('button', { name: '快速启动' })).toHaveCount(0)
  await expect(page.getByRole('button', { name: '创建 Compose' })).toHaveCount(0)
  await page.getByRole('button', { name: '新建容器' }).click()
  const createInspector = activeInspector(page, 'docker-container-create-inspector')
  await expect(createInspector).toBeVisible()
  await expect(createInspector.getByText('单容器')).toBeVisible()
  await expect(createInspector.getByText('Compose 编排')).toBeVisible()
  await expect(createInspector.getByText('应用与目标')).toBeVisible()
  await page.screenshot({
    path: test.info().outputPath('compute-projects-create-1440.png'),
    fullPage: true,
    animations: 'disabled',
  })
  await closeInspectorButton(createInspector).click()
  await page.goto('/compute/runtimes/hosts')
  await page.getByRole('link', { name: 'sample-host', exact: true }).click()
  await expect(page).toHaveURL(/\/compute\/runtimes\/hosts\/host-demo/)
  const inspector = activeInspector(page)
  await expect(inspector).toBeVisible()
  await expect(inspector.locator('[data-testid="docker-host-hardware-fingerprint"]')).toContainText(
    'SN-DEMO-01',
  )
  await inspector.getByRole('tab', { name: '容器项目', exact: true }).click()
  await inspector.getByRole('link', { name: 'sample-project', exact: true }).click()
  await expect(page).toHaveURL(/\/compute\/runtimes\/projects\/project-demo/)
  await expect(inspector.getByRole('button', { name: /返回上一项/ })).toBeVisible()
  await page.screenshot({
    path: test.info().outputPath('compute-split-project-1440.png'),
    fullPage: true,
    animations: 'disabled',
  })
  await closeInspectorButton(inspector).click()
  await expect(page).toHaveURL(/\/compute\/runtimes\/hosts(?:\?|$)/)
  verifyBrowserEvidence(evidence)
})

test('delivery batch evidence inspector renders Docker operation logs inline without task-center links', async ({
  page,
  context,
}) => {
  const { evidence } = await mocks(context, page)
  await page.goto('/delivery/batches/batch-demo?evidenceKind=docker_operation&evidenceId=op-demo')
  const inspector = activeInspector(page, 'delivery-batch-evidence-inspector')
  await expect(inspector).toBeVisible()
  await expect(inspector).toContainText('Docker 执行日志')
  await expect(inspector).toContainText('compose up finished cleanly')
  await expect(page.locator('a[href^="/compute/tasks"]')).toHaveCount(0)
  verifyBrowserEvidence(evidence)
})

for (const theme of ['light', 'dark'] as const)
  for (const width of [1440, 720, 390] as const)
    test(`compute hosts and VM wall visual sweep ${theme} ${width}px`, async ({ page, context }) => {
      await page.addInitScript(
        (mode) =>
          localStorage.setItem(
            'soha-prefs',
            JSON.stringify({ state: { themeMode: mode, localeCode: 'zh_CN' }, version: 0 }),
          ),
        theme,
      )
      await page.setViewportSize({ width, height: 960 })
      const { evidence } = await mocks(context, page)
      await page.goto('/compute/virtualization/vms')
      await expect(page.getByTestId('vm-card-vm-demo')).toBeVisible()
      expect(
        await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1),
      ).toBe(true)
      await verifyGeometry(page, page.getByTestId('vm-card-vm-demo'))
      await page.screenshot({
        path: test.info().outputPath(`compute-vm-wall-${theme}-${width}.png`),
        fullPage: true,
        animations: 'disabled',
      })
      if (width === 1440) {
        await page.goto('/compute/runtimes/hosts')
        await expect(page.locator('.soha-compute-toolbar')).toBeVisible()
        await page.getByRole('link', { name: 'sample-host', exact: true }).click()
        const inspector = activeInspector(page)
        await expect(
          inspector.locator('[data-testid="docker-host-hardware-fingerprint"]'),
        ).toBeVisible()
        await page.screenshot({
          path: test.info().outputPath(`compute-hosts-split-${theme}-1440.png`),
          fullPage: true,
          animations: 'disabled',
        })
      }
      verifyBrowserEvidence(evidence)
    })

test('switching theme inside hosts split keeps toolbar and fingerprint readable', async ({
  page,
  context,
}) => {
  const { evidence } = await mocks(context, page)
  await page.setViewportSize({ width: 1440, height: 960 })
  await page.goto('/compute/runtimes/hosts')
  await page.getByRole('link', { name: 'sample-host', exact: true }).click()
  const inspector = activeInspector(page)
  await expect(inspector.locator('[data-testid="docker-host-hardware-fingerprint"]')).toBeVisible()
  await switchThemeMode(page, 'dark')
  await expect(page.locator('html')).toHaveAttribute('data-theme-mode', 'dark')
  await expect(inspector.locator('[data-testid="docker-host-hardware-fingerprint"]')).toContainText(
    'SN-DEMO-01',
  )
  verifyBrowserEvidence(evidence)
})

for (const width of [1440, 390])
  test(`compute detail and relationships geometry ${width}`, async ({ page, context }) => {
    const { evidence } = await mocks(context, page)
    await page.setViewportSize({ width, height: 1000 })
    await page.goto('/compute/runtimes/hosts/host-demo')
    await page.getByRole('tab', { name: '资源关系' }).click()
    await expect(page.getByText('本次读取 2 条关系')).toBeVisible()
    await verifyGeometry(page, page.getByRole('button', { name: '刷新资源关系' }))
    await page.screenshot({
      path: test.info().outputPath(`compute-relations-${width}.png`),
      fullPage: true,
    })
    verifyBrowserEvidence(evidence)
  })
