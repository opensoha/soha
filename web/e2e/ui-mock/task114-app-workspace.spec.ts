import { test, expect } from '@playwright/test'
import { installMocks, verifyBrowserEvidence } from '../fixtures/mock-app'
import { activeInspector, closeInspectorButton } from '../fixtures/shell'
import { task114Response } from '../fixtures/task114-delivery'

for (const height of [1206, 800]) {
  test(`Task114 Plan A service inspector switches tabs without internal sidebar at ${height}px height`, async ({
    context,
    page,
  }) => {
    await page.setViewportSize({ width: 1112, height })
    const evidence = await installMocks(context, page, (url, method) => {
      if (/\/workloads\/pods\/order-api-pod-\d+\/metrics$/.test(url.pathname)) {
        const metricURL = new URL(url)
        metricURL.pathname = metricURL.pathname.replace(/order-api-pod-\d+/, 'order-api-pod-0')
        return task114Response(metricURL, method)
      }
      const response = task114Response(url, method)
      if (url.pathname.endsWith('/services/order-api/pods') && response) {
        const body = response.body as {
          data: { items: Array<{ pod: { name: string; uid: string } }> }
        }
        const item = body.data.items[0]
        body.data.items = Array.from({ length: 24 }, (_, index) => ({
          ...item,
          pod: { ...item.pod, name: `order-api-pod-${index}`, uid: `pod-uid-${index}` },
        }))
      }
      return response
    })
    await page.goto(
      '/applications/retail?applicationEnvironmentId=retail-test&serviceId=order-api&serviceTab=runtime',
    )
    await expect(page.locator('.soha-service-selector')).toHaveCount(0)
    const inspector = activeInspector(page, 'application-service-detail-inspector')
    await expect(inspector).toBeVisible()
    await expect(inspector.getByRole('heading', { name: '订单 API', exact: true })).toBeVisible()
    await expect(inspector.getByRole('combobox', { name: '切换服务' })).toBeVisible()
    await expect(inspector.getByRole('combobox', { name: '切换环境' })).toBeVisible()
    await expect(inspector.locator('.soha-service-runtime-overview')).toBeVisible()
    for (const name of [
      /^Pods/,
      /^指标$/,
      /^资源关系$/,
      /^配置$/,
      /^构建$/,
      /^测试$/,
      /^记录$/,
    ]) {
      await inspector.getByRole('tab', { name }).click()
      await expect(inspector.getByRole('tab', { name })).toHaveAttribute('aria-selected', 'true')
    }
    await expect(page.getByRole('list', { name: '服务卡片', exact: true })).toBeVisible()
    await closeInspectorButton(page).click()
    await expect(page).not.toHaveURL(/serviceId=/)
    await expect(inspector).toHaveCount(0)
    verifyBrowserEvidence(evidence)
  })
}

for (const width of [1440, 390]) {
  test(`Task114 application context and metrics stay isolated at ${width}px`, async ({
    context,
    page,
  }) => {
    await page.setViewportSize({ width, height: 1000 })
    const evidence = await installMocks(context, page, task114Response)
    page.on('pageerror', (error) => evidence.fatal.push(error.message))
    await page.goto(
      '/applications/retail?tab=services&applicationEnvironmentId=retail-test&serviceId=order-api',
    )
    const inspector = activeInspector(page, 'application-service-detail-inspector')
    await expect(inspector.getByRole('heading', { name: '订单 API', exact: true })).toBeVisible()
    const workspaceBar = page.locator('.soha-application-workspace-bar')
    if (width === 390) {
      await closeInspectorButton(page).click()
      await expect(inspector).toHaveCount(0)
      await expect(workspaceBar.getByRole('button', { name: /添加服务$/ })).toBeVisible()
      await page.getByRole('textbox', { name: '搜索服务', exact: true }).fill('no-match')
      await expect(page.locator('.soha-service-overview-grid')).toContainText('没有匹配的服务')
      await page.getByRole('textbox', { name: '搜索服务', exact: true }).fill('')
      await page
        .getByRole('list', { name: '服务卡片', exact: true })
        .getByRole('button', { name: '订单 API', exact: true })
        .click()
      await expect(inspector.getByRole('heading', { name: '订单 API', exact: true })).toBeVisible()
    } else {
      await expect(workspaceBar.getByRole('button', { name: /添加服务$/ })).toBeVisible()
      await page.getByRole('textbox', { name: '搜索服务', exact: true }).fill('no-match')
      await expect(page.locator('.soha-service-overview-grid')).toContainText('没有匹配的服务')
      await expect(inspector.getByRole('heading', { name: '订单 API', exact: true })).toBeVisible()
      await page.getByRole('textbox', { name: '搜索服务', exact: true }).fill('')
    }
    await inspector.getByRole('tab', { name: /^Pods/ }).click()
    const monitor = inspector.getByRole('button', { name: '查看监控 order-api-pod-0', exact: true })
    await monitor.scrollIntoViewIfNeeded()
    await expect(inspector.locator('.soha-pod-card-chart canvas').first()).toBeVisible()
    await monitor.click()
    await expect(inspector.getByRole('tab', { name: '指标', exact: true })).toHaveAttribute(
      'aria-selected',
      'true',
    )
    await expect(inspector.locator('.soha-service-metrics')).toContainText('order-api-pod-0')
    if (width === 390) {
      await closeInspectorButton(page).click()
      await page
        .getByRole('navigation', { name: '选择环境', exact: true })
        .getByRole('button', { name: /生产环境/ })
        .click()
      await expect(page).toHaveURL(/applicationEnvironmentId=retail-prod/)
      await expect(page).not.toHaveURL(/metricPod=/)
      await page
        .getByRole('navigation', { name: '选择环境', exact: true })
        .getByRole('button', { name: /测试环境/ })
        .click()
    } else {
      await page
        .getByRole('navigation', { name: '选择环境', exact: true })
        .getByRole('button', { name: /生产环境/ })
        .click()
      await expect(page).toHaveURL(/applicationEnvironmentId=retail-prod/)
      await expect(page).not.toHaveURL(/metricPod=/)
      await expect(inspector).not.toContainText('order-api-pod-0')
      await page
        .getByRole('navigation', { name: '选择环境', exact: true })
        .getByRole('button', { name: /测试环境/ })
        .click()
      await expect(inspector.locator('.soha-service-metrics')).toContainText('请选择 Pod 查看指标')
    }
    await page.getByRole('button', { name: '切换应用', exact: true }).click()
    const picker = page.getByRole('region', { name: '应用切换面板', exact: true })
    await picker.getByRole('textbox', { name: '搜索应用', exact: true }).fill('数据平台')
    await picker.getByRole('button', { name: /实时计算/ }).click()
    await expect(page).toHaveURL(/applications\/analytics/)
    await expect(page.locator('.soha-service-console__body')).toContainText('暂无服务')
    await page.getByRole('button', { name: '切换应用', exact: true }).click()
    await page
      .getByRole('region', { name: '应用切换面板', exact: true })
      .getByRole('button', { name: /零售业务/ })
      .click()
    await expect(page).toHaveURL(/applicationEnvironmentId=retail-test/)
    if (width === 1440) {
      await expect(page).toHaveURL(/serviceTab=metrics/)
      await expect(inspector.getByRole('heading', { name: '订单 API', exact: true })).toBeVisible()
    }
    await expect(picker).toBeHidden()
    const geometry = await page.evaluate(() => ({
      width: document.documentElement.clientWidth,
      scroll: document.documentElement.scrollWidth,
    }))
    expect(geometry.scroll).toBe(geometry.width)
    verifyBrowserEvidence(evidence)
  })
}
