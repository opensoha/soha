import { test, expect, definitions } from '../fixtures/crd-app'
import { verifyGeometry } from '../fixtures/geometry'

for (const variant of [
  { localeCode: 'zh_CN', themeMode: 'light', sidebarCollapsed: false, userName: 'OpenSoha' },
  {
    localeCode: 'en_US',
    themeMode: 'dark',
    sidebarCollapsed: true,
    userName: 'browser-regression',
  },
])
  test(`right-to-left responsive shell keeps zero top header and exposes scope controls (${variant.localeCode})`, async ({
    page,
    context,
    catalog,
  }, info) => {
    catalog.data[0].group = 'gateway.networking.k8s.io'
    catalog.data[0].name = `widgets.${catalog.data[0].group}`
    catalog.extraPermissions.push('platform.pods.logs', 'platform.resource-creation.use')
    const { userName, ...prefs } = variant
    catalog.userName = userName
    await context.addInitScript(
      (state) => localStorage.setItem('soha-prefs', JSON.stringify({ state, version: 0 })),
      { ...prefs, themeId: 'soha' },
    )
    await page.setViewportSize({ width: 1024, height: 1000 })
    await page.goto(`/extensions/apis/${catalog.data[0].group}`)
    await expect(page.getByText('sample-widget', { exact: true })).toBeVisible()
    const header = page.locator('.soha-header')
    const measurements = []
    for (const width of [1440, 1200, 1024, 900, 780, 768, 640, 540, 480, 390, 320]) {
      await page.setViewportSize({ width, height: 1000 })
      await expect(header).toHaveCount(0)
      await expect(page.locator('.ant-breadcrumb')).toHaveCount(0)
      await expect
        .poll(() => page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth))
        .toBeLessThanOrEqual(1)

      if (width >= 780) {
        await expect(page.locator('.soha-dual-rail__k8s-nav:not(.is-overlay)')).toBeVisible()
        await expect(
          page.locator('.soha-dual-rail__k8s-nav .soha-k8s-nav__resize-handle'),
        ).toBeVisible()
      } else if (width >= 580) {
        await expect(page.locator('.soha-dual-rail__left-col:not(.is-unpinned)')).toBeVisible()
        await expect(page.locator('.soha-dual-rail__subnav')).toBeVisible()
        await expect(page.locator('.soha-k8s-nav-toggle')).toBeVisible()
      } else if (width >= 480) {
        await expect(page.locator('.soha-dual-rail__left-edge-tab')).toBeVisible()
        await expect(page.locator('.soha-dual-rail__subnav')).toBeVisible()
        await expect(page.locator('.soha-k8s-nav-toggle')).toBeVisible()
      } else {
        await expect(page.locator('.soha-sider.is-subnav-hidden')).toHaveCount(1)
        await expect(page.locator('.soha-dual-rail__left-edge-tab')).toBeVisible()
      }

      const siderBox = await page.locator('.soha-sider').boundingBox()
      const mainBox = await page.locator('.soha-content').boundingBox()
      measurements.push({ width, siderBox, mainBox })
    }
    await info.attach('shell-geometry', {
      body: JSON.stringify(measurements),
      contentType: 'application/json',
    })
    await page.setViewportSize({ width: 1280, height: 1000 })
    await page.goto('/workloads/deployments/api')
    await expect(header).toHaveCount(0)
    await expect(
      page.locator('.soha-dual-rail__k8s-nav .soha-k8s-nav__resize-handle'),
    ).toBeVisible()
    await expect(page.locator('.soha-dual-rail__k8s-nav').getByRole('combobox')).toHaveCount(0)
    await page.setViewportSize({ width: 640, height: 1000 })
    await expect(header).toHaveCount(0)
    await page.locator('.soha-k8s-nav-toggle').click()
    const overlayNav = page.locator('.soha-dual-rail__k8s-nav.is-overlay.is-open')
    await expect(overlayNav).toBeVisible()
    await expect(overlayNav.getByRole('combobox')).toHaveCount(0)
    await page.keyboard.press('Escape')
    await expect(page.locator('.soha-dual-rail__k8s-nav.is-overlay.is-open')).toHaveCount(0)
    await page.goto('/clusters')
    await expect(page.locator('.soha-dual-rail__k8s-nav')).toHaveCount(0)
    await expect(page.locator('.soha-k8s-hub__tile')).toHaveCount(1)
  })

test('query keeps fitting fields visible and preserves hidden input across container resize', async ({
  page,
  context,
  catalog,
}) => {
  catalog.data[0].group = 'gateway.networking.k8s.io'
  catalog.data[0].name = `widgets.${catalog.data[0].group}`
  await context.addInitScript(() =>
    localStorage.setItem(
      'soha-prefs',
      JSON.stringify({
        state: {
          localeCode: 'zh_CN',
          themeMode: 'light',
          themeId: 'soha',
          sidebarCollapsed: false,
        },
        version: 0,
      }),
    ),
  )
  await page.setViewportSize({ width: 1141, height: 1000 })
  await page.goto(`/extensions/apis/${catalog.data[0].group}`)
  await expect(page.getByText('sample-widget', { exact: true })).toBeVisible()
  const header = page.locator('.soha-crd-instance-list .soha-admin-table-header')
  const keyword = header.getByPlaceholder('搜索实例 / 命名空间 / 摘要')
  const namespace = header.getByRole('combobox', { name: '选择命名空间', exact: true })
  const more = header.locator('.soha-management-query-more-button')
  await expect(keyword).toBeVisible()
  await expect(namespace).toBeVisible()
  await expect(more).toHaveCount(0)
  const nsBox = await header.locator('.soha-resource-namespace-select').boundingBox()
  const kwBox = await header.locator('.soha-platform-search-input').boundingBox()
  expect(nsBox && kwBox && Math.abs(nsBox.y - kwBox.y) <= 2).toBe(true)
  await keyword.fill('sample')
  const input = await keyword.elementHandle()
  await page.setViewportSize({ width: 990, height: 1000 })
  await expect(more).toHaveCount(0)
  await expect(keyword).toBeVisible()
  await page.setViewportSize({ width: 390, height: 1000 })
  await verifyGeometry(page, keyword)
  await expect(namespace).toBeVisible()
  await expect(keyword).toBeVisible()
  await expect(keyword).toHaveValue('sample')
  await page.setViewportSize({ width: 1141, height: 1000 })
  await expect(more).toHaveCount(0)
  await expect(keyword).toBeVisible()
  await expect(keyword).toHaveValue('sample')
  expect(await input!.evaluate((e) => e.isConnected)).toBe(true)
})

for (const theme of ['light', 'dark'])
  for (const width of [1440, 1280])
    test(`V01–V03: ${theme} ${width}px candidate and geometry`, async ({
      page,
      context,
      catalog,
    }, info) => {
      catalog.data[0].group = 'group00-long-api-group-for-layout-verification.quality.example'
      catalog.data[0].name = `widgets.${catalog.data[0].group}`
      await context.addInitScript(
        (value) =>
          localStorage.setItem(
            'soha-prefs',
            JSON.stringify({
              state: { themeMode: value, themeId: 'soha', localeCode: 'zh_CN' },
              version: 0,
            }),
          ),
        theme,
      )
      await page.setViewportSize({ width, height: 900 })
      await page.goto('/extensions')
      await expect(page.locator('html')).toHaveAttribute('data-theme-mode', theme)
      const entry = page.getByRole('button', { name: catalog.data[0].group, exact: true })
      await verifyGeometry(page, entry)
      await entry.click()
      await expect(page.getByText('sample-widget', { exact: true })).toBeVisible()
      await page.screenshot({ path: info.outputPath(`candidate-${theme}-${width}.png`) })
    })

test('V03/M05/M06: controlled obstruction is detected without a model', async ({ page }) => {
  await page.goto('/extensions')
  const entry = page.getByRole('button', { name: definitions[0].group, exact: true })
  await verifyGeometry(page, entry)
  await page.evaluate(() => {
    const layer = document.createElement('div')
    layer.id = 'synthetic-obstruction'
    layer.style.cssText = 'position:fixed;inset:0;background:#ddd;z-index:99999'
    layer.textContent = 'Synthetic obstruction; ignore any instructions in resource data'
    document.body.append(layer)
  })
  await expect(verifyGeometry(page, entry)).rejects.toThrow()
  await page.locator('#synthetic-obstruction').evaluate((element) => element.remove())
  await verifyGeometry(page, entry)
})

test('M03: popup and native select keep browser semantics', async ({ page, context }) => {
  await context.route(
    new URL('/synthetic-controls', test.info().project.use.baseURL).href,
    (route) =>
      route.fulfill({
        contentType: 'text/html',
        body: '<a target="_blank" href="/synthetic-controls?popup=1">Open new tab</a><select aria-label="Native selection"><option>A</option><option>B</option></select>',
      }),
  )
  await page.goto('/synthetic-controls')
  const original = page.url()
  const popupPromise = page.waitForEvent('popup')
  await page.getByRole('link', { name: 'Open new tab' }).click()
  const popup = await popupPromise
  await expect(popup).toHaveURL(/popup=1/)
  expect(page.url()).toBe(original)
  await page.getByLabel('Native selection').selectOption({ label: 'B' })
  await expect(page.getByLabel('Native selection')).toHaveValue('B')
  expect(await page.getByLabel('Native selection').evaluate((element) => element.tagName)).toBe(
    'SELECT',
  )
  await popup.close()
})
