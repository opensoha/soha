import { expect, test, type BrowserContext, type Page } from '@playwright/test'
import { baselineResponse } from '../fixtures/baseline-data'
import { installMocks, verifyBrowserEvidence } from '../fixtures/mock-app'

const root = '/api/v1/clusters/cluster-a'
async function setup(context: BrowserContext, page: Page, globalYaml = false) {
  const state = {
    checks: [] as { kind: string; namespace?: string }[],
    preflights: [] as { content: string; source: string }[],
    executions: [] as unknown[],
    allowed: true,
  }
  const evidence = await installMocks(context, page, (url, method, request) => {
    if (url.pathname === '/api/v1/access/permission-snapshot') {
      const body = baselineResponse(url.pathname)!
      if (!body.data || !('permissionKeys' in body.data))
        throw new Error('Missing permission fixture')
      body.data.permissionKeys = [
        ...body.data.permissionKeys!.filter((key) => key !== 'platform.resource-creation.use'),
        'platform.configuration.config-maps.view',
        'platform.configuration.config-maps.create',
        'platform.namespaces.create',
        'platform.pods.logs',
        ...(globalYaml ? ['platform.resource-creation.use'] : []),
      ]
      return { body }
    }
    if (url.pathname === root + '/configuration/configmaps' && method === 'GET')
      return {
        body: {
          data: [
            { name: 'example-settings', namespace: 'monitoring', ageSeconds: 60, dataEntries: 1 },
          ],
        },
      }
    if (url.pathname === root + '/resource-creation/scope-decision' && method === 'POST') {
      state.checks.push(request.postDataJSON())
      return {
        body: {
          data: {
            allowed: state.allowed,
            scopeMode: 'namespace',
            reason: state.allowed ? '' : 'Scope denied',
          },
        },
      }
    }
    if (url.pathname === root + '/resource-creation/preflight' && method === 'POST') {
      state.preflights.push(request.postDataJSON())
      return { body: { data: { contentHash: 'test-content', ready: true, items: [] } } }
    }
    if (url.pathname === root + '/resource-creation/execute' && method === 'POST') {
      state.executions.push(request.postDataJSON())
      return { body: { data: { operationId: 'create-example', items: [], status: 'succeeded' } } }
    }
    if (url.pathname === '/api/v1/auth/stream-ticket' && method === 'POST')
      return {
        status: 503,
        body: { error: { code: 'unavailable', message: 'Synthetic polling mode' } },
      }
    return undefined
  })
  await page.goto('/configuration/configmaps?clusterId=cluster-a&namespaces=monitoring')
  await expect(page.getByText('example-settings', { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: '新增', exact: true })).toHaveCount(0)
  const trigger = page.locator('.soha-header-resource-create')
  await trigger.click()
  const card = page.getByRole('region', { name: '创建资源', exact: true })
  await expect(card).toBeVisible()
  await expect(page.locator('.ant-modal-mask, .ant-drawer-mask')).toHaveCount(0)
  await expect(card.locator('.soha-resource-create-kind')).toContainText('ConfigMap')
  await expect(card.locator('.soha-create-row')).toHaveCount(0)
  await expect(card.getByRole('textbox', { name: 'YAML 草稿编辑器' })).toBeVisible()
  return { state, evidence, card, trigger }
}

test('scoped creator keeps the draft and executes exactly the reviewed YAML', async ({
  context,
  page,
}, info) => {
  const { state, evidence, card, trigger } = await setup(context, page)
  const add = card.getByRole('button', { name: '添加资源', exact: true })
  await expect(card.locator('.monaco-editor .view-lines')).toHaveText('')
  await expect(card.locator('.soha-yaml-inline-toolbar')).toBeVisible()
  await expect(card.locator('.soha-k8s-yaml-footer')).toContainText('等待输入')
  await expect(card.getByRole('button', { name: '下一处', exact: true })).toHaveCount(0)
  await expect(card.getByRole('button', { name: '预检', exact: true })).toBeDisabled()
  await add.click()
  const rows = card.locator('.soha-create-row')
  await expect(rows).toHaveCount(1)
  await expect(add).toBeDisabled()
  const name = rows.first().getByPlaceholder('example', { exact: true })
  await name.fill('demo')
  await card.getByRole('button', { name: '收起创建卡片' }).click()
  await expect(card).toBeHidden()
  await trigger.click()
  await expect(name).toHaveValue('demo')
  await expect(card.getByRole('button', { name: '关闭创建卡片' })).toHaveCount(0)
  await card.getByRole('button', { name: '生成 YAML', exact: true }).click()
  await expect(
    rows.first().getByRole('button', { name: '展开 ConfigMap', exact: true }),
  ).toBeVisible()
  const editor = card.getByRole('textbox', { name: 'YAML 草稿编辑器' })
  await expect(card.locator('.monaco-editor .view-lines')).toBeVisible()
  await expect
    .poll(() => state.checks.at(-1))
    .toMatchObject({ kind: 'ConfigMap', namespace: 'monitoring' })
  await expect(card.locator('.soha-create-yaml-summary')).toContainText('monitoring/demo')
  expect(state.preflights).toHaveLength(0)
  await editor.press('ControlOrMeta+End')
  await page.keyboard.insertText('\nimmutable: true\n')
  await card.getByRole('button', { name: /^预\s*检$/ }).click()
  await expect(card.getByText('全部通过')).toBeVisible()
  expect(state.preflights).toHaveLength(1)
  expect(state.preflights[0].source).toBe('form')
  expect(state.preflights[0].content).toContain('kind: ConfigMap')
  expect(state.preflights[0].content).toContain('name: demo')
  expect(state.preflights[0].content).toContain('namespace: monitoring')
  expect(state.preflights[0].content).toContain('immutable: true')
  expect(state.executions).toHaveLength(0)
  const body = card.locator('.soha-resource-create-card__body')
  await expect.poll(() => body.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true)
  await page.screenshot({ path: info.outputPath('create-review.png') })
  await card.getByRole('button', { name: '确认创建' }).click()
  await expect(card.getByText('创建结果')).toBeVisible()
  expect(state.executions).toEqual(state.preflights)
  verifyBrowserEvidence(evidence)
})

test('removing a modified form requires confirmation and preserves the YAML draft', async ({
  context,
  page,
}) => {
  const { state, evidence, card } = await setup(context, page, true)
  await card.getByRole('button', { name: '添加资源', exact: true }).click()
  const rows = card.locator('.soha-create-row')
  const name = rows.first().getByPlaceholder('example', { exact: true })
  await name.fill('changed')
  await rows.first().getByRole('button', { name: '收起 ConfigMap', exact: true }).click()
  await rows.first().getByRole('button', { name: '展开 ConfigMap', exact: true }).click()
  await expect(name).toHaveValue('changed')
  await card.getByRole('button', { name: '生成 YAML', exact: true }).click()
  const summary = card.locator('.soha-create-yaml-summary')
  await expect(summary).toContainText('monitoring/changed')
  const remove = rows.first().getByRole('button', { name: '移除 ConfigMap', exact: true })
  const confirm = card.getByRole('button', { name: '移除表单', exact: true })
  await remove.click()
  await expect(confirm).toBeVisible()
  await card.getByRole('button', { name: '保留表单', exact: true }).click()
  await expect(rows).toHaveCount(1)
  await expect(summary).toContainText('monitoring/changed')
  await remove.click()
  await confirm.click()
  await expect(rows).toHaveCount(0)
  await expect(summary).toContainText('monitoring/changed')
  await page.setViewportSize({ width: 390, height: 760 })
  await expect(card.getByRole('button', { name: '收起创建卡片' })).toBeInViewport()
  await expect.poll(() => card.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true)
  expect(state.executions).toHaveLength(0)
  verifyBrowserEvidence(evidence)
})

test('generates editable multi-resource YAML and confirms any replacement of manual edits', async ({
  context,
  page,
}) => {
  await page.setViewportSize({ width: 1339, height: 952 })
  const { state, evidence, card } = await setup(context, page, true)
  const add = card.getByRole('button', { name: '添加资源', exact: true })
  const rows = card.locator('.soha-create-row')
  await add.click()
  await rows.nth(0).getByPlaceholder('example', { exact: true }).fill('example-config')
  await card.getByRole('combobox', { name: '资源类型', exact: true }).click()
  await page.locator('.ant-select-item-option:visible').filter({ hasText: 'Namespace' }).click()
  await add.click()
  await expect(rows).toHaveCount(2)
  const namespaceName = rows.nth(1).getByPlaceholder('example', { exact: true })
  await namespaceName.fill('example-namespace')
  await expect(page.locator('.ant-select-item-option:visible')).toHaveCount(0)
  await page.screenshot({ path: test.info().outputPath('form-rows.png') })

  const generate = card.getByRole('button', { name: '生成 YAML', exact: true })
  await expect(generate).toHaveCount(1)
  await generate.click()
  await expect(
    rows.nth(0).getByRole('button', { name: '展开 ConfigMap', exact: true }),
  ).toBeVisible()
  const expandNamespace = rows.nth(1).getByRole('button', { name: '展开 Namespace', exact: true })
  await expect(expandNamespace).toBeVisible()
  await page.screenshot({ path: test.info().outputPath('generated-rows.png') })
  await expect(card.locator('.soha-create-yaml-summary')).toContainText('识别到 2 个资源')

  const editor = card.getByRole('textbox', { name: 'YAML 草稿编辑器' })
  await editor.press('ControlOrMeta+End')
  await page.keyboard.insertText('\n# manually reviewed\n')
  await expandNamespace.click()
  await namespaceName.fill('updated-namespace')
  await generate.click()
  await card.getByRole('button', { name: '保留 YAML', exact: true }).click()
  const preflight = card.getByRole('button', { name: /^预\s*检$/ })
  await preflight.click()
  await expect(card.getByText('全部通过')).toBeVisible()
  expect(state.preflights).toHaveLength(1)
  const reviewed = state.preflights[0]
  expect(reviewed.source).toBe('global_yaml')
  expect(reviewed.content).toMatch(/kind: ConfigMap[\s\S]*\n---\n[\s\S]*kind: Namespace/)
  expect(reviewed.content).toContain('name: example-config')
  expect(reviewed.content).toContain('namespace: monitoring')
  expect(reviewed.content).toContain('name: example-namespace')
  expect(reviewed.content).toContain('# manually reviewed')
  expect(reviewed.content).not.toContain('updated-namespace')

  await generate.click()
  await card.getByRole('button', { name: '覆盖并生成', exact: true }).click()
  await expect(expandNamespace).toBeVisible()
  await expect(card.getByRole('button', { name: '确认创建' })).toHaveCount(0)
  await preflight.click()
  await expect(card.getByText('全部通过')).toBeVisible()
  expect(state.preflights).toHaveLength(2)
  expect(state.preflights[1].source).toBe('global_yaml')
  expect(state.preflights[1].content).toContain('name: updated-namespace')
  expect(state.preflights[1].content).not.toContain('# manually reviewed')
  expect(state.executions).toHaveLength(0)
  verifyBrowserEvidence(evidence)
})

test('creation resizes alongside the list and moves independently without losing a draft', async ({
  context,
  page,
}, info) => {
  await page.setViewportSize({ width: 1600, height: 960 })
  const { card, trigger, evidence, state } = await setup(context, page)
  const dock = page.locator('.soha-dock-creation')
  const list = page.locator('.soha-workspace-body > .soha-content')
  await card.getByRole('button', { name: '添加资源', exact: true }).click()
  const name = card.getByPlaceholder('example', { exact: true }).first()
  await name.fill('keep-me')
  await expect(dock).not.toHaveClass(/is-maximized/)
  await expect(card.locator('header button')).toHaveCount(3)
  await expect(card.locator('header strong')).not.toHaveCSS('cursor', 'grab')
  await card.locator('.soha-dock-grip').hover()
  await expect(page.getByRole('tooltip', { name: '拖动卡片以停靠或交换位置' })).toBeVisible()
  await card.getByRole('button', { name: '最大化创建卡片' }).click()
  await expect(dock).toHaveClass(/is-maximized/)
  await expect(page.locator('.soha-kubernetes-resource-count [data-icon="file-pen"]')).toHaveCount(
    1,
  )
  await page.screenshot({ path: info.outputPath('creation-expanded.png') })
  await card.getByRole('button', { name: '还原创建卡片' }).click()
  await expect(dock).not.toHaveClass(/is-maximized/)
  const drag = async (label: string, dx: number, dy: number) => {
    const handle = page.getByRole('separator', { name: label })
    await expect(handle).toBeVisible()
    const box = (await handle.boundingBox())!
    expect(dx ? box.height : box.width).toBeLessThanOrEqual(80)
    const x = box.x + box.width / 2
    const y = box.y + box.height / 2
    await page.mouse.move(x, y)
    const before = (await list.boundingBox())!
    await page.mouse.down()
    await page.mouse.move(x + dx, y + dy, { steps: 4 })
    await expect
      .poll(async () => {
        const current = (await list.boundingBox())!
        return dx ? before.width - current.width : before.height - current.height
      })
      .toBe(Math.abs(dx || dy))
    await page.mouse.up()
  }
  await expect(dock).toHaveAttribute('data-placement', 'right')
  const width = (await dock.boundingBox())!.width
  await drag('调整停靠区宽度', -80, 0)
  await expect.poll(async () => (await dock.boundingBox())!.width).toBe(width + 80)
  await expect
    .poll(async () => {
      const rect = (await list.boundingBox())!
      return (await dock.boundingBox())!.x - rect.x - rect.width
    })
    .toBeGreaterThanOrEqual(8)
  await page.screenshot({ path: info.outputPath('create-right.png') })
  await card.getByRole('button', { name: '切换为底部停靠' }).click()
  await expect(dock).toHaveAttribute('data-placement', 'bottom')
  const height = (await dock.boundingBox())!.height
  await drag('调整停靠区高度', 0, -48)
  await expect.poll(async () => (await dock.boundingBox())!.height).toBeGreaterThan(height + 45)
  await expect
    .poll(async () => {
      const rect = (await list.boundingBox())!
      return (await dock.boundingBox())!.y - rect.y - rect.height
    })
    .toBeGreaterThanOrEqual(7.5)
  await page.screenshot({ path: info.outputPath('create-bottom.png') })
  const sessions = page.locator('.soha-header-realtime-sessions')
  await expect(sessions).toHaveAttribute('aria-label', '实时会话')
  await sessions.click()
  await expect(dock).toHaveAttribute('data-placement', 'bottom')
  const live = page.locator('.soha-dock-sessions')
  await expect(live).toBeVisible()
  await expect(live).toHaveAttribute('data-placement', 'bottom')
  await expect(live.locator('[data-edge="top"]')).toBeVisible()
  await expect(dock.locator('[data-edge="top"]')).toBeVisible()
  await expect(name).toHaveValue('keep-me')
  const left = (await card.boundingBox())!
  expect((await live.boundingBox())!.x).toBeGreaterThanOrEqual(left.x + left.width)
  await page.screenshot({ path: info.outputPath('dual-bottom.png') })
  const moveGrip = async (x: number, y: number, label: string, cancel = false) => {
    const box = (await card.locator('.soha-dock-grip').boundingBox())!
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2)
    await page.mouse.down()
    await page.mouse.move(x, y, { steps: 6 })
    await expect(page.locator('.soha-dock-drop')).toHaveText(label)
    if (cancel && label === '交换位置')
      await page.screenshot({ path: info.outputPath('swap-preview.png') })
    if (cancel) await page.keyboard.press('Escape')
    await page.mouse.up()
    await expect(page.locator('.soha-dock-drop')).toHaveCount(0)
  }
  await moveGrip(1250, 700, '交换位置')
  expect((await dock.boundingBox())!.x).toBeGreaterThan((await live.boundingBox())!.x)
  await moveGrip(550, 700, '交换位置')
  expect((await dock.boundingBox())!.x).toBeLessThan((await live.boundingBox())!.x)
  await moveGrip(1584, 700, '停靠到右侧', true)
  await expect(live).toHaveAttribute('data-placement', 'bottom')
  await expect(dock).toHaveAttribute('data-placement', 'bottom')
  const enlarge = live.getByRole('button', { name: '最大化实时会话' })
  await enlarge.hover()
  await expect(page.getByRole('tooltip', { name: '最大化实时会话' })).toBeVisible()
  await enlarge.click()
  await expect(card).toBeHidden()
  await live.getByRole('button', { name: '还原实时会话' }).click()
  await expect(card).toBeVisible()
  await card.getByRole('button', { name: '切换为右侧停靠' }).click()
  await expect(dock).toHaveAttribute('data-placement', 'right')
  await expect(name).toHaveValue('keep-me')
  await expect(live).toHaveAttribute('data-placement', 'bottom')
  await drag('调整实时会话高度', 0, -16)
  await drag('调整创建资源宽度', -16, 0)
  const table = (await list.boundingBox())!
  const bottom = (await live.boundingBox())!
  const right = (await dock.boundingBox())!
  expect(bottom.x + bottom.width).toBeLessThanOrEqual(right.x - 8)
  expect(table.y + table.height).toBeLessThanOrEqual(bottom.y - 8)
  expect(table.x + table.width).toBeLessThanOrEqual(right.x - 8)
  await page.mouse.move(0, 0)
  await page.screenshot({ path: info.outputPath('mixed.png') })
  await live.getByRole('button', { name: '切换为右侧停靠' }).click()
  await expect(live).toHaveAttribute('data-placement', 'right')
  await expect(live.locator('[data-edge="left"]')).toBeVisible()
  await expect(dock.locator('[data-edge="left"]')).toBeVisible()
  const upper = (await card.boundingBox())!
  expect((await live.boundingBox())!.y).toBeGreaterThanOrEqual(upper.y + upper.height)
  await page.mouse.move(0, 0)
  await page.screenshot({ path: info.outputPath('dual-right.png') })
  const divider = (await page.getByRole('separator', { name: '调整卡片比例' }).boundingBox())!
  const start = divider.y + divider.height / 2
  await page.mouse.move(divider.x + divider.width / 2, start)
  await page.mouse.down()
  await page.mouse.move(divider.x + divider.width / 2, start + 45, { steps: 4 })
  await expect.poll(async () => (await card.boundingBox())!.height).toBe(upper.height + 45)
  await page.mouse.up()
  await moveGrip(1300, 770, '交换位置', true)
  expect((await dock.boundingBox())!.y).toBeLessThan((await live.boundingBox())!.y)
  await moveGrip(1300, 770, '交换位置')
  expect((await live.boundingBox())!.y).toBeLessThan((await dock.boundingBox())!.y)
  await page.screenshot({ path: info.outputPath('swapped.png') })
  await moveGrip(600, 910, '停靠到底部')
  await expect(dock).toHaveAttribute('data-placement', 'bottom')
  await expect(live).toHaveAttribute('data-placement', 'right')
  await moveGrip(1400, 90, '停靠到右侧')
  expect((await live.boundingBox())!.y).toBeLessThan((await dock.boundingBox())!.y)
  await moveGrip(1300, 240, '交换位置')
  await expect(dock).toHaveAttribute('data-placement', 'right')
  await expect(name).toHaveValue('keep-me')
  await page.setViewportSize({ width: 390, height: 800 })
  await expect(dock).toHaveAttribute('data-placement', 'bottom')
  await expect(card.getByRole('button', { name: '还原创建卡片' })).toHaveCount(0)
  await expect(card.getByRole('button', { name: '最大化创建卡片' })).toBeInViewport()
  await expect(live.getByRole('button', { name: '最大化实时会话' })).toBeInViewport()
  const title = (await card.locator('header strong').first().boundingBox())!
  const actions = (await card.locator('header .soha-realtime-session-dock__actions').boundingBox())!
  expect(Math.abs(title.y - actions.y)).toBeLessThan(10)
  const small = (await card.boundingBox())!
  expect((await live.boundingBox())!.y).toBeGreaterThanOrEqual(small.y + small.height)
  await page.screenshot({ path: info.outputPath('dual-narrow.png') })
  await page.setViewportSize({ width: 1600, height: 960 })
  await expect(dock).toHaveAttribute('data-placement', 'right')
  await card.getByRole('button', { name: '最大化创建卡片' }).click()
  await expect(live).toBeHidden()
  await card.getByRole('button', { name: '还原创建卡片' }).click()
  await expect(live).toBeVisible()
  await card.getByRole('button', { name: '收起创建卡片' }).click()
  await expect(live).toBeVisible()
  await trigger.click()
  await expect(name).toHaveValue('keep-me')
  await live.getByRole('button', { name: '收起实时会话' }).click()
  await expect(live).toBeHidden()
  await expect(name).toHaveValue('keep-me')
  const narrowed = (await list.boundingBox())!.width
  await card.getByRole('button', { name: '收起创建卡片' }).click()
  await expect(dock).toBeHidden()
  await expect.poll(async () => (await list.boundingBox())!.width).toBeGreaterThan(narrowed + 290)
  expect(state.executions).toHaveLength(0)
  verifyBrowserEvidence(evidence)
})

test('dock order follows the opening and docking sequence on both sides', async ({
  context,
  page,
}, info) => {
  await page.setViewportSize({ width: 1339, height: 952 })
  const { card, trigger, evidence } = await setup(context, page)
  const live = page.locator('.soha-dock-sessions')
  const sessions = page.locator('.soha-header-realtime-sessions')
  const checkHeaders = async () => {
    const gaps = await page.locator('.soha-dock-card:not([hidden])').evaluateAll((cards) =>
      cards.map((node) => {
        const header = node.querySelector('header, .soha-realtime-session-dock__header')!
        return node.getBoundingClientRect().right - header.getBoundingClientRect().right
      }),
    )
    expect(gaps).toEqual([1, 1])
  }
  const first = async (axis: 'x' | 'y', creationFirst: boolean) => {
    await expect
      .poll(async () => (await card.boundingBox())![axis] < (await live.boundingBox())![axis])
      .toBe(creationFirst)
  }
  await sessions.click()
  await expect(live).toHaveAttribute('data-placement', 'bottom')
  await expect(live.locator('.soha-realtime-session-dock__identity > [data-icon]')).toHaveCount(0)
  await expect(live.locator('.soha-realtime-session-dock__actions button')).toHaveCount(3)
  await first('x', true)
  await checkHeaders()
  await page.mouse.move(0, 0)
  await page.screenshot({ path: info.outputPath('creation-first.png') })
  await card.getByRole('button', { name: '最大化创建卡片' }).click()
  const expanded = (await page.locator('.soha-dock-creation').boundingBox())!
  expect(expanded.y).toBe(8)
  expect(expanded.y + expanded.height).toBe(952 - 8)
  await page.screenshot({ path: info.outputPath('creation-maximized.png') })
  await card.getByRole('button', { name: '还原创建卡片' }).click()
  await card.getByRole('button', { name: '收起创建卡片' }).click()
  await sessions.click()
  await expect(live).toBeHidden()
  await sessions.click()
  await expect(live).toBeVisible()
  await trigger.click()
  await first('x', false)
  await checkHeaders()
  await page.mouse.move(0, 0)
  await page.screenshot({ path: info.outputPath('sessions-first.png') })
  await live.getByRole('button', { name: '切换为右侧停靠' }).click()
  await card.getByRole('button', { name: '切换为右侧停靠' }).click()
  await first('y', false)
  await card.getByRole('button', { name: '切换为底部停靠' }).click()
  await live.getByRole('button', { name: '切换为底部停靠' }).click()
  await first('x', true)
  await card.getByRole('button', { name: '切换为右侧停靠' }).click()
  await live.getByRole('button', { name: '切换为右侧停靠' }).click()
  await first('y', true)
  await live.getByRole('button', { name: '最大化实时会话' }).click()
  await page.screenshot({ path: info.outputPath('sessions-maximized.png') })
  await live.getByRole('button', { name: '还原实时会话' }).click()
  await first('y', true)
  verifyBrowserEvidence(evidence)
})

test('direct YAML marks the error line and preflights multiple kinds together', async ({
  context,
  page,
}, info) => {
  await page.setViewportSize({ width: 1640, height: 980 })
  const { card, evidence, state } = await setup(context, page, true)
  const editor = card.getByRole('textbox', { name: 'YAML 草稿编辑器' })
  const preflight = card.getByRole('button', { name: /^预\s*检$/ })
  const diagnostics = card.getByRole('button', { name: /项诊断/ })
  const replace = async (value: string) => {
    await editor.press('ControlOrMeta+a')
    await page.keyboard.insertText(value)
  }
  const first = 'apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: common\n'
  await replace(first + 'immutable: wrong')
  await expect(card.locator('.soha-create-yaml-summary')).toContainText('common')
  await expect(card.getByRole('region', { name: 'YAML 诊断', exact: true })).toBeHidden()
  await diagnostics.click()
  const error = card.getByRole('button', { name: /第 5 行.*immutable/ })
  await expect(error).toBeVisible()
  await expect(preflight).toBeDisabled()
  await page.screenshot({ path: info.outputPath('yaml-error.png') })
  await error.click()
  await expect(editor).toBeFocused()
  await replace(first + 'data:\n\tfoo: bar')
  await diagnostics.click()
  await expect(card.getByRole('button', { name: /第 6 行.*缩进/ })).toBeVisible()
  await expect(preflight).toBeDisabled()
  expect(state.preflights).toHaveLength(0)
  const multi = first + '---\napiVersion: v1\nkind: Namespace\nmetadata:\n  name: testing'
  await replace(multi)
  const summary = card.locator('.soha-create-yaml-summary')
  await expect(summary).toContainText('识别到 2 个资源')
  await expect(summary).toContainText('ConfigMap')
  await expect(summary).toContainText('Namespace')
  await expect(preflight).toBeEnabled()
  await page.screenshot({ path: info.outputPath('yaml-multi.png') })
  await preflight.click()
  await expect(card.getByText('全部通过')).toBeVisible()
  expect(state.preflights).toEqual([
    expect.objectContaining({ source: 'global_yaml', content: multi }),
  ])
  const confirm = card.getByRole('button', { name: '确认创建' })
  await expect(confirm).toBeEnabled()
  await replace(first)
  await expect(confirm).toHaveCount(0)
  expect(state.executions).toHaveLength(0)
  verifyBrowserEvidence(evidence)
})

test('formats the YAML draft explicitly without changing its resource', async ({
  context,
  page,
}) => {
  const { card, state, evidence } = await setup(context, page)
  const editor = card.getByRole('textbox', { name: 'YAML 草稿编辑器' })
  await editor.press('ControlOrMeta+a')
  await page.keyboard.insertText(
    'apiVersion: v1\nkind: ConfigMap\nmetadata:\n      name: format-sample\n      finalizers:\n        - example.com/cleanup',
  )
  await expect(card.locator('.soha-create-yaml-summary')).toContainText('format-sample')
  await card.getByRole('button', { name: '格式化' }).click()
  const lines = card.locator('.monaco-editor .view-line')
  await expect
    .poll(async () => (await lines.nth(3).textContent())?.replaceAll('\u00a0', ' '))
    .toBe('  name: format-sample')
  await card.getByRole('button', { name: /^预\s*检$/ }).click()
  await expect(card.getByText('全部通过')).toBeVisible()
  expect(state.preflights[0].content).toContain('metadata:\n  name: format-sample')
  expect(state.preflights[0].content).toContain('  finalizers:\n  - example.com/cleanup')
  expect(state.executions).toHaveLength(0)
  verifyBrowserEvidence(evidence)
})
