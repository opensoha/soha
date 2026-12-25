import { expect, type Locator, type Page } from '@playwright/test'

async function openPaletteModal(
  page: Page,
): Promise<{ dialog: Locator; closeDrawerAfter: boolean }> {
  const trigger = page.locator('.soha-header-palette-trigger:visible').first()
  let closeDrawerAfter = false
  await expect
    .poll(async () => {
      if ((await trigger.count()) > 0) return true
      const edgeTab = page.locator('.soha-dual-rail__left-edge-tab:visible').first()
      if ((await edgeTab.count()) > 0) {
        await edgeTab.click({ timeout: 500 }).catch(() => {})
        closeDrawerAfter = (await page.locator('.soha-dual-rail__backdrop:visible').count()) > 0
        if ((await trigger.count()) > 0) return true
      }
      return false
    })
    .toBe(true)

  await expect(trigger).toBeVisible()
  await trigger.click()

  const dialog = page.getByRole('dialog', { name: /外观与调色板|Appearance & Palette/ })
  await expect(dialog).toBeVisible()
  return { dialog, closeDrawerAfter }
}

/**
 * Switch the console appearance mode via the Appearance & Palette modal.
 * If Rail 1 is collapsed behind `.soha-dual-rail__left-edge-tab`, opens it first
 * and closes any phone backdrop overlay afterward.
 */
export async function switchThemeMode(page: Page, target: 'light' | 'dark') {
  const { dialog, closeDrawerAfter } = await openPaletteModal(page)

  const label = target === 'dark' ? /^(?:深色|Dark)$/ : /^(?:浅色|Light)$/
  await dialog.locator('.soha-palette-segmented').getByText(label).first().click()
  await expect(page.locator('html')).toHaveAttribute('data-theme-mode', target)

  // Move the pointer off the workspace and dispatch click directly so the mid-zoom
  // modal closes reliably without parking the cursor over underlying table rows.
  const closeBtn = dialog.locator('.ant-modal-close')
  await page.mouse.move(0, 0)
  if ((await closeBtn.count()) > 0) {
    await expect(closeBtn.first()).toBeVisible()
    await closeBtn.first().dispatchEvent('click')
  } else {
    await dialog.press('Escape')
  }
  await expect(dialog).toBeHidden()
  if (closeDrawerAfter) {
    const backdrop = page.locator('.soha-dual-rail__backdrop:visible').first()
    if ((await backdrop.count()) > 0) await backdrop.click()
  }
}

/**
 * Open the compact platform cluster/namespace scope popover (for non-K8s workbenches).
 */
export async function openScopePopover(page: Page): Promise<Locator> {
  const inline = page
    .locator(
      '.ant-popover:not(.ant-popover-hidden):not([class*="-leave"]) .soha-platform-scope-inline:visible',
    )
    .first()
  if ((await inline.count()) > 0) return inline

  const trigger = page.locator('.soha-platform-scope-compact-btn:visible').first()
  await expect(trigger).toBeVisible()
  await trigger.click()
  const popoverInline = page
    .locator(
      '.ant-popover:not(.ant-popover-hidden):not([class*="-leave"]) .soha-platform-scope-popover .soha-platform-scope-inline:visible',
    )
    .first()
  await expect(popoverInline).toBeVisible()
  return popoverInline
}

/**
 * Switch the active Kubernetes cluster from Rail 2 (Cluster Hub).
 */
export async function selectK8sCluster(page: Page, clusterName: string) {
  const hubButton = page
    .locator('.soha-k8s-hub__tile')
    .filter({ has: page.locator(`xpath=self::*[contains(@aria-label, "${clusterName}")]`) })
    .or(
      page.getByRole('listitem', {
        name: new RegExp(`^(?:切换集群|Switch cluster)\\s+${clusterName}$`),
      }),
    )
    .first()
  await expect(hubButton).toBeVisible()
  await hubButton.click()
}

/**
 * Update selected namespaces using the in-page multi-select namespace dropdown.
 */
export async function selectK8sNamespaces(page: Page, target: string[] | 'all') {
  const select = page.locator('.soha-resource-namespace-select:visible').first()
  await expect(select).toBeVisible()
  const allOption = /^(?:All（全部）|All)$/
  const currentlyAll =
    (await select.locator('.ant-select-selection-item').filter({ hasText: allOption }).count()) > 0
  if (target === 'all' && currentlyAll) {
    return
  }
  await select.getByRole('combobox').click()
  const dropdown = page.locator('.ant-select-dropdown:not(.ant-select-dropdown-hidden)').last()
  await expect(dropdown).toBeVisible()

  if (target === 'all') {
    await dropdown
      .locator('.soha-resource-ns-option__label')
      .filter({ hasText: allOption })
      .first()
      .click()
    await expect(dropdown).toBeHidden()
    return
  }

  if (target.length === 1) {
    const escaped = target[0].replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
    await dropdown
      .locator('.soha-resource-ns-option__label')
      .filter({ hasText: new RegExp(`^${escaped}$`) })
      .first()
      .click()
    await expect(dropdown).toBeHidden()
    return
  }

  if (!currentlyAll) {
    await dropdown.locator('.soha-resource-ns-option.is-all').getByRole('checkbox').click()
  }
  for (const ns of target) {
    const escaped = ns.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
    await dropdown
      .locator('.soha-resource-ns-option')
      .filter({
        has: dropdown.locator('.soha-resource-ns-option__label', {
          hasText: new RegExp(`^${escaped}$`),
        }),
      })
      .getByRole('checkbox')
      .click()
  }
  await page.keyboard.press('Escape')
  await expect(dropdown).toBeHidden()
}

/**
 * Switch the console UI locale via the Appearance & Palette modal.
 */
export async function switchLocale(page: Page, target: 'zh_CN' | 'en_US') {
  const { dialog, closeDrawerAfter } = await openPaletteModal(page)

  const label = target === 'en_US' ? 'English' : '简体中文'
  await dialog.locator('.soha-palette-segmented').getByText(label, { exact: true }).first().click()
  await expect(
    page.getByRole('dialog', {
      name: target === 'en_US' ? 'Appearance & Palette' : '外观与调色板',
    }),
  ).toBeVisible()

  const closeBtn = dialog.locator('.ant-modal-close')
  if ((await closeBtn.count()) > 0) {
    await closeBtn.first().click()
  } else {
    await page.keyboard.press('Escape')
  }
  await expect(dialog).toBeHidden()
  if (closeDrawerAfter) {
    const backdrop = page.locator('.soha-dual-rail__backdrop:visible').first()
    if ((await backdrop.count()) > 0) await backdrop.click()
  }
}

/**
 * Locate the active Pane 4 inspector (`<SplitInspector>` docked portal or floating Antd `<Drawer>`).
 */
export function activeInspector(page: Page, testId?: string): Locator {
  return testId
    ? page.locator(`[data-testid="${testId}"]:not([hidden]), .ant-drawer-open`)
    : page.locator('.soha-split-card-drawer:not([hidden]), .ant-drawer-open')
}

/**
 * Locate an active Pane 4 inspector by its rendered title text across both desktop portal and mobile fallback.
 */
export function activeInspectorByTitle(page: Page, title: string | RegExp): Locator {
  return activeInspector(page).filter({
    has: page.locator('.soha-split-card-drawer__title, .ant-drawer-title', { hasText: title }),
  })
}

/**
 * Locate the close button inside an active `<SplitInspector>` or fallback `<Drawer>`.
 */
export function closeInspectorButton(panel: Locator): Locator {
  return panel.locator('.soha-split-card-drawer__close-btn, .ant-drawer-close')
}
