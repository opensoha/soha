import { test, expect, type BrowserContext, type FrameLocator } from '@playwright/test'
import { readFileSync } from 'node:fs'
import { installMocks, verifyBrowserEvidence } from '../fixtures/mock-app'

const manifest = {
  id: 'example.distribution-smoke',
  name: 'Distribution Smoke Pack',
  version: '0.1.0',
  publisher: 'example',
  type: 'skill-pack',
  runtime: { mode: 'manifest-only' },
}
const sourceInfo = {
  kind: 'github-repo',
  canonicalSource: 'https://github.com/example/soha-skill-pack',
  commitSha: '0123456789abcdef0123456789abcdef01234567',
  rawManifestChecksum: `sha256:${'e'.repeat(64)}`,
  official: false,
}
const installed = {
  ...manifest,
  manifest,
  source: 'github-repo',
  sourceInfo,
  status: 'disabled',
  checksumStatus: 'verified',
  signatureStatus: 'not_provided',
  installedAt: '2026-11-21T00:00:00Z',
  updatedAt: '2026-11-21T00:00:00Z',
  installedBy: 'browser-regression-user',
}

test('Task136 B8 reviews signed releases and rolls back with storage references present', async ({
  context,
  page,
}) => {
  const width = 390
  await page.setViewportSize({ width, height: 900 })
  const publisherKeyFingerprint = 'f'.repeat(64)
  const executable = {
    ...manifest,
    version: '0.2.0',
    runtime: { mode: 'executable-package-v1' },
    components: {
      backend: {
        driverId: 'example.blob',
        protocol: 'object-storage/v1',
        platforms: { 'linux/amd64': { name: 'driver', sha256: 'a'.repeat(64), byteLength: 1 } },
      },
    },
  }
  const detail = `/plugins/${manifest.id}`
  const repositoryUrl = sourceInfo.canonicalSource
  let previews = 0
  let installedVersion = ''
  let rollbacks = 0
  const evidence = await installMocks(context, page, (url, method, request) => {
    const path = url.pathname.replace(/^\/api\/v1/, '')
    if (path === '/access/permission-snapshot') {
      const snapshot = permissions(true, true)
      snapshot.data.permissionKeys.push(
        'plugin.configure',
        'plugin.lifecycle',
        'plugin.remove',
        'settings.system-integrations.view',
        'software.package.view',
      )
      return { body: snapshot }
    }
    if (path === '/plugins/marketplace') return { body: { items: [] } }
    if (path === '/plugins/updates') return { body: { items: [] } }
    if (path === '/plugins/installed') return { body: { data: [] } }
    if (path === '/extensions/runtime') return { body: { data: [] } }
    if (path === '/system-integrations') {
      expect(url.searchParams.get('category')).toBe('storage')
      expect(url.searchParams.get('providerType')).toBe('example.blob')
      return { body: { items: [{ id: 'archive', name: 'Archive storage' }] } }
    }
    const currentItem = {
      ...installed,
      version: installedVersion,
      manifest: { ...executable, version: installedVersion },
      sourceInfo: { ...sourceInfo, publisherKeyFingerprint },
      signatureStatus: 'verified',
      status: 'enabled',
      rollbackVersion: rollbacks ? executable.version : manifest.version,
      rollbackRequiresPermissionConfirmation: true,
      runtimeReady: true,
      referenceCount: 1,
    }
    if (path === detail && method === 'GET') return { body: { data: currentItem } }
    if (path === detail + '/manifest') return { body: { data: currentItem.manifest } }
    if (path === '/plugins/repository/preview') {
      previews += 1
      expect(request.postDataJSON()).toEqual(
        previews === 3
          ? { repositoryUrl, trustPublisherFingerprint: publisherKeyFingerprint }
          : { repositoryUrl },
      )
      return {
        body: {
          data: {
            manifest: executable,
            sourceInfo,
            expiresAt: new Date(Date.now() + 15 * 60_000).toISOString(),
            previewToken: previews === 3 ? 'signed-install-proof' : 'preview-only',
            checksumStatus: 'verified',
            signatureStatus: ['not_provided', 'untrusted', 'verified'][previews - 1],
            installEligibility: [
              'signed-release-required',
              'publisher-trust-required',
              'confirmable',
            ][previews - 1],
            ...(previews > 1
              ? {
                  publisherKeyFingerprint,
                  releaseAttestation: {
                    schemaVersion: '1',
                    pluginId: executable.id,
                    version: executable.version,
                    repository: repositoryUrl,
                    commitSha: sourceInfo.commitSha,
                    rawManifestSha256: 'e'.repeat(64),
                    components: executable.components,
                  },
                }
              : {}),
          },
        },
      }
    }
    if (path === '/plugins/repository/install') {
      expect(request.postDataJSON()).toEqual({ previewToken: 'signed-install-proof' })
      installedVersion = executable.version
      return {
        body: {
          data: {
            ...currentItem,
            version: installedVersion,
            status: 'installed',
            runtimeReady: false,
            referenceCount: 0,
          },
        },
      }
    }
    if (path === detail + '/repository/rollback') {
      expect(request.postDataJSON()).toEqual({
        expectedVersion: executable.version,
        expectedUpdatedAt: installed.updatedAt,
        version: manifest.version,
        confirmPermissionIncrease: true,
      })
      rollbacks += 1
      installedVersion = manifest.version
      return { body: { data: { ...currentItem, version: installedVersion } } }
    }
  })

  await page.goto('/plugins/marketplace')
  await page.getByRole('button', { name: /从仓库安装$/ }).click()
  const dialog = page.getByRole('dialog')
  const confirmation = dialog.getByRole('button', { name: '确认安装' })
  await dialog.getByLabel('仓库地址').fill(repositoryUrl)
  await dialog.getByRole('button', { name: /^预\s*览$/ }).click()
  await expect(dialog.getByText(/请先为此提交发布签名 Release/)).toBeVisible()
  await expect(confirmation).toHaveCount(0)
  await dialog.getByRole('button', { name: '重新预览' }).click()
  await expect(dialog.getByText(publisherKeyFingerprint, { exact: true })).toBeVisible()
  const geometry = await dialog.evaluate((node) => ({
    visible: node.getBoundingClientRect().width,
    scroll: node.scrollWidth,
  }))
  expect(geometry.visible).toBeLessThanOrEqual(width)
  expect(geometry.scroll).toBeLessThanOrEqual(geometry.visible + 1)
  const trust = dialog.getByRole('button', { name: '信任发布者并重新预览' })
  await expect(trust).toBeDisabled()
  await dialog.getByRole('checkbox', { name: /我已核对并信任/ }).check()
  await trust.click()
  await expect(dialog.getByText('发布者签名已验证')).toBeVisible()
  expect(installedVersion).toBe('')
  await confirmation.click()
  await expect(dialog.getByText(/安装记录已保存/).first()).toBeVisible()
  await expect(dialog.getByText(/仓库安装默认不启用/)).toBeVisible()

  await page.goto(`/plugins/installed/${manifest.id}`)
  await expect(page.getByText('Archive storage')).toBeVisible()
  await expect(page.getByRole('button', { name: /停\s*用$/ })).toBeDisabled()
  await expect(page.getByRole('button', { name: /移\s*除$/ })).toBeDisabled()
  await expect(page.getByText('已就绪', { exact: true })).toBeVisible()
  await page.getByRole('button', { name: '回退版本' }).click()
  const confirmRollback = dialog.getByRole('button', { name: '确认回退' })
  await expect(confirmRollback).toBeDisabled()
  await expect(dialog.getByText(/无需访问 GitHub 或市场/)).toBeVisible()
  await dialog.getByRole('checkbox', { name: /我已知悉回退/ }).check()
  await confirmRollback.click()
  await expect(dialog).toBeHidden()
  await expect(page.getByRole('main').getByText('v0.1.0', { exact: true })).toBeVisible()
  expect([previews, rollbacks]).toEqual([3, 1])
  verifyBrowserEvidence(evidence)
})

function permissions(canInstall: boolean, canUpgrade = false) {
  return {
    data: {
      permissionKeys: [
        'workbench.settings.view',
        'plugin.view',
        ...(canInstall ? ['plugin.install'] : []),
        ...(canUpgrade ? ['plugin.upgrade'] : []),
      ],
      visibleMenuIds: ['settings-extensions', 'settings-extensions-marketplace'],
      visibleMenus: [
        { id: 'settings-extensions', path: '/settings/extensions', labelZh: '扩展' },
        {
          id: 'settings-extensions-marketplace',
          parentId: 'settings-extensions',
          path: '/plugins/marketplace',
          labelZh: '市场',
        },
      ],
    },
  }
}

test('Task136 previews pinned evidence, recovers an expired proof and installs with the market offline', async ({
  context,
  page,
}) => {
  const width = 390
  await page.setViewportSize({ width, height: 900 })
  let previews = 0
  let writes = 0
  let installedSuccessfully = false
  const otherSource = { ...sourceInfo, canonicalSource: 'https://github.com/other/soha-skill-pack' }
  const evidence = await installMocks(context, page, (url, method, request) => {
    const path = url.pathname.replace(/^\/api\/v1/, '')
    if (path === '/access/permission-snapshot') return { body: permissions(true) }
    if (path === '/plugins/updates' && method === 'GET') return { body: { items: [] } }
    if (path === '/plugins/marketplace' && method === 'GET') {
      return { status: 502, body: { error: { code: 'unavailable', message: 'market offline' } } }
    }
    if (path === '/plugins/installed' && method === 'GET') {
      return { body: { data: installedSuccessfully ? [installed] : [] } }
    }
    if (path === '/plugins/repository/preview' && method === 'POST') {
      const source = installedSuccessfully ? otherSource : sourceInfo
      expect(request.postDataJSON()).toEqual({ repositoryUrl: source.canonicalSource })
      previews += 1
      return {
        body: {
          data: {
            manifest,
            sourceInfo: source,
            previewToken: `fixture-preview-${previews}`,
            expiresAt: new Date(Date.now() + 15 * 60_000).toISOString(),
            checksumStatus: 'verified',
            signatureStatus: 'not_provided',
          },
        },
      }
    }
    if (path === '/plugins/repository/install' && method === 'POST') {
      writes += 1
      expect(request.postDataJSON()).toEqual({ previewToken: `fixture-preview-${writes}` })
      if (writes === 1) {
        return {
          status: 409,
          body: { error: { code: 'plugin_preview_invalid', message: 'Preview again' } },
        }
      }
      if (writes === 3) {
        return {
          status: 409,
          body: { error: { code: 'plugin_source_conflict', message: 'Plugin source conflict' } },
        }
      }
      installedSuccessfully = true
      return { status: 201, body: { data: installed } }
    }
  })

  await page.goto('/plugins/marketplace')
  await page.getByRole('button', { name: /从仓库安装$/ }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('仓库地址').fill(sourceInfo.canonicalSource)
  const preview = dialog.getByRole('button', { name: /(?:^| )预\s*览$/ })
  const confirm = dialog.getByRole('button', { name: /确认安装$/ })
  await preview.click()
  await expect(dialog).toContainText(sourceInfo.commitSha)
  await expect(dialog).toContainText(sourceInfo.rawManifestChecksum)
  await expect(dialog).not.toContainText('fixture-preview-1')
  const bounds = await dialog.boundingBox()
  expect(bounds?.x).toBeGreaterThanOrEqual(0)
  expect((bounds?.x ?? width) + (bounds?.width ?? 1)).toBeLessThanOrEqual(width + 1)
  await confirm.click()
  await expect(dialog.getByText(/预览已过期或内容已变化/)).toBeVisible()
  await expect(confirm).toBeDisabled()
  await expect(dialog.getByLabel('仓库地址')).toHaveValue(sourceInfo.canonicalSource)
  await preview.click()
  await confirm.click()
  await dialog.getByRole('button', { name: '查看已安装插件' }).click()
  await expect(page).toHaveURL(/installation=installed/)
  await expect(page.getByRole('heading', { name: manifest.name, exact: true })).toBeVisible()
  expect([previews, writes]).toEqual([2, 2])

  await page.getByRole('button', { name: /从仓库安装$/ }).click()
  await dialog.getByLabel('仓库地址').fill(otherSource.canonicalSource)
  await preview.click()
  await confirm.click()
  await expect(dialog.getByText('Plugin source conflict')).toBeVisible()
  await expect(dialog.getByRole('button', { name: '查看已安装记录与当前来源' })).toBeEnabled()
  await expect(confirm).toBeDisabled()
  await expect(dialog.getByText(/预览已过期或内容已变化/)).toBeHidden()
  expect([previews, writes]).toEqual([3, 3])
  verifyBrowserEvidence(evidence)
})

test('Task136 shows an installed repository plugin to viewers while keeping preview unavailable', async ({
  context,
  page,
}) => {
  const evidence = await installMocks(context, page, (url, method) => {
    const path = url.pathname.replace(/^\/api\/v1/, '')
    if (path === '/access/permission-snapshot') return { body: permissions(false) }
    if (path === '/plugins/updates' && method === 'GET') return { body: { items: [] } }
    if (path === '/plugins/installed' && method === 'GET') return { body: { data: [installed] } }
  })
  await page.goto('/plugins/marketplace?installation=installed')
  await expect(page.getByText(manifest.name, { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: /从仓库安装$/ })).toBeDisabled()
  expect(evidence.requests.some((path) => path.startsWith('/api/v1/plugins/marketplace'))).toBe(
    false,
  )
  verifyBrowserEvidence(evidence)
})

test('Task136 requires a separate acknowledgement for added permissions on same-source upgrade', async ({
  context,
  page,
}) => {
  const target = {
    ...manifest,
    version: '0.2.0',
    permissions: { required: ['plugin.view'], domain: ['workspace.read'] },
  }
  const nextSource = { ...sourceInfo, commitSha: 'a'.repeat(40) }
  const nextItem = {
    ...installed,
    version: target.version,
    manifest: target,
    sourceInfo: nextSource,
    requestedPermissions: target.permissions,
    updatedAt: '2026-11-21T00:01:00Z',
  }
  const detail = `/plugins/${manifest.id}`
  const changedItem = { ...installed, updatedAt: '2026-11-21T00:00:30Z' }
  let previews = 0
  let writes = 0
  const evidence = await installMocks(context, page, (url, method, request) => {
    const path = url.pathname.replace(/^\/api\/v1/, '')
    if (path === '/access/permission-snapshot') return { body: permissions(true, true) }
    if (path === '/plugins/updates' && method === 'GET') return { body: { items: [] } }
    if (path === '/extensions/runtime' && method === 'GET') return { body: { data: [] } }
    if (path === detail && method === 'GET') {
      return { body: { data: writes ? nextItem : previews ? changedItem : installed } }
    }
    if (path === detail + '/manifest' && method === 'GET') {
      return { body: { data: writes ? target : manifest } }
    }
    if (path === '/plugins/repository/preview' && method === 'POST') {
      expect(request.postDataJSON()).toEqual({ repositoryUrl: sourceInfo.canonicalSource })
      previews += 1
      return {
        body: {
          data: {
            manifest: target,
            sourceInfo: nextSource,
            previewToken: 'fixture-upgrade',
            expiresAt: new Date(Date.now() + 15 * 60_000).toISOString(),
            checksumStatus: 'verified',
            signatureStatus: 'not_provided',
          },
        },
      }
    }
    if (path === detail + '/repository/upgrade' && method === 'POST') {
      expect(request.postDataJSON()).toEqual({
        previewToken: 'fixture-upgrade',
        confirmPermissionIncrease: true,
      })
      writes += 1
      return { body: { data: nextItem } }
    }
  })
  await page.goto(`/plugins/installed/${manifest.id}`)
  await page.getByRole('button', { name: /升\s*级$/ }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('button', { name: '预览升级' }).click()
  await expect(dialog.getByText('已安装插件在预览期间有变更，请重新预览。')).toBeVisible()
  const confirm = dialog.getByRole('button', { name: '确认升级' })
  await expect(confirm).toBeDisabled()
  await dialog.getByRole('button', { name: '预览升级' }).click()
  await expect(dialog.getByText('workspace.read', { exact: true }).first()).toBeVisible()
  await expect(confirm).toBeDisabled()
  expect(writes).toBe(0)
  await dialog.getByRole('checkbox', { name: /我已知悉/ }).check()
  await confirm.click()
  await expect(dialog).toBeHidden()
  await expect(page.getByRole('main').getByText('v0.2.0', { exact: true })).toBeVisible()
  expect(writes).toBe(1)
  verifyBrowserEvidence(evidence)
})

test('Task136 requires explicit branch selection and can use a branch from a later page', async ({
  context,
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 900 })
  const repositoryUrl = sourceInfo.canonicalSource
  const selectedRef = 'refs/heads/release/stable'
  let previews = 0
  const evidence = await installMocks(context, page, (url, method, request) => {
    const path = url.pathname.replace(/^\/api\/v1/, '')
    if (path === '/access/permission-snapshot') return { body: permissions(true) }
    if (path === '/plugins/marketplace' && method === 'GET') return { body: { items: [] } }
    if (path === '/plugins/installed' && method === 'GET') return { body: { data: [] } }
    if (path === '/plugins/repository/refs' && method === 'POST') {
      const branchPage = request.postDataJSON().page
      expect(request.postDataJSON()).toEqual({ repositoryUrl, kind: 'branch', page: branchPage })
      return {
        body: {
          data: {
            refs: [{ name: branchPage === 1 ? 'main' : 'release/stable' }],
            hasMore: branchPage === 1,
          },
        },
      }
    }
    if (path === '/plugins/repository/preview' && method === 'POST') {
      previews += 1
      if (previews === 1) {
        expect(request.postDataJSON()).toEqual({ repositoryUrl })
        return {
          status: 409,
          body: {
            error: { code: 'plugin_repository_branch_required', message: 'Choose a branch' },
          },
        }
      }
      expect(request.postDataJSON()).toEqual({ repositoryUrl, ref: selectedRef })
      return {
        body: {
          data: {
            manifest,
            sourceInfo: { ...sourceInfo, pinnedRef: selectedRef },
            previewToken: 'fixture-branch-preview',
            expiresAt: new Date(Date.now() + 15 * 60_000).toISOString(),
          },
        },
      }
    }
  })
  await page.goto('/plugins/marketplace')
  await page.getByRole('button', { name: /从仓库安装$/ }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('仓库地址').fill(repositoryUrl)
  const preview = dialog.getByRole('button', { name: /(?:^| )预\s*览$/ })
  const confirm = dialog.getByRole('button', { name: '确认安装' })
  await preview.click()
  await expect(dialog.getByText(/请选择分支后预览/)).toBeVisible()
  await expect(preview).toBeDisabled()
  await expect(confirm).toBeDisabled()
  await dialog.getByRole('button', { name: '下一页' }).click()
  const select = dialog.getByRole('combobox', { name: '仓库分支' })
  await expect(select).toBeEnabled()
  await select.press('ArrowDown')
  await select.press('Enter')
  await expect(preview).toBeEnabled()
  expect(previews).toBe(1)
  await preview.click()
  await expect(dialog.getByText(selectedRef, { exact: true })).toBeVisible()
  await expect(confirm).toBeEnabled()
  expect(previews).toBe(2)
  verifyBrowserEvidence(evidence)
})

test('Pack 04-A filters the five infrastructure slots and reviews sandbox boundaries', async ({
  context,
  page,
}) => {
  const repositoryUrl = 'https://git.example.com/ops/azure-blob'
  const packManifest = {
    ...manifest,
    id: 'opensoha.azure-blob',
    name: 'Azure Blob Storage',
    version: '0.2.0',
    publisher: 'OpenSoha',
    type: 'resource-extension',
    capabilities: { slots: ['storage.driver'] },
    bundleMode: 'dynamic',
    compatibility: { soha: '>=1.7.0', contracts: '>=0.9.0' },
    permissions: { required: ['storage.read'], domain: ['blob.core.windows.net'] },
    components: {
      backend: {
        driverId: 'opensoha.azure-blob',
        protocol: 'object-storage/v1',
        platforms: {
          'linux/amd64': { name: 'backend-linux-amd64', sha256: 'a'.repeat(64), byteLength: 1 },
          'linux/arm64': { name: 'backend-linux-arm64', sha256: 'b'.repeat(64), byteLength: 2 },
        },
      },
      desktop: { bundleMode: 'dynamic', targets: ['macos', 'windows'] },
      web: { name: 'web.tar.gz', sha256: 'c'.repeat(64), byteLength: 3 },
    },
  }
  const marketItem = {
    id: packManifest.id,
    name: packManifest.name,
    publisher: packManifest.publisher,
    type: packManifest.type,
    version: packManifest.version,
    latestVersion: packManifest.version,
    summary: 'Azure Blob Storage connection diagnostics and object access.',
    installed: false,
    verified: true,
    riskLevel: 'write',
    source: 'fixture-market',
    sourceId: 'pack04a-market',
    sourceUrl: 'https://plugins.example.com/catalog.json',
    repositoryUrl,
    sourceType: 'gitea',
    categories: ['storage'],
    slots: ['storage.driver'],
    bundleMode: 'dynamic',
    compatibility: packManifest.compatibility,
    manifest: packManifest,
  }
  const source = {
    kind: 'gitea-repo',
    canonicalSource: repositoryUrl,
    repositoryUrl,
    commitSha: '1'.repeat(40),
    rawManifestChecksum: `sha256:${'2'.repeat(64)}`,
    official: false,
  }
  let previews = 0
  const evidence = await installMocks(context, page, (url, method, request) => {
    const path = url.pathname.replace(/^\/api\/v1/, '')
    if (path === '/access/permission-snapshot') return { body: permissions(true) }
    if (path === '/plugins/installed' && method === 'GET') return { body: { data: [] } }
    if (path === '/plugins/marketplace' && method === 'GET') {
      expect(url.searchParams.get('slot')).toBe('storage.driver')
      expect(url.searchParams.get('bundleMode')).toBe('dynamic')
      return { body: { items: [marketItem] } }
    }
    if (path === `/plugins/marketplace/${packManifest.id}` && method === 'GET') {
      return { body: { data: marketItem } }
    }
    if (path === '/plugins/repository/preview' && method === 'POST') {
      previews += 1
      expect(request.postDataJSON()).toEqual({
        repositoryUrl,
        pluginId: packManifest.id,
        marketplaceSourceId: 'pack04a-market',
        sourceType: 'gitea',
      })
      return {
        body: {
          data: {
            manifest: packManifest,
            sourceInfo: source,
            previewToken: 'pack04a-preview',
            expiresAt: new Date(Date.now() + 15 * 60_000).toISOString(),
            checksumStatus: 'verified',
            signatureStatus: 'verified',
            installEligibility: 'confirmable',
          },
        },
      }
    }
  })

  await page.goto('/plugins/marketplace?slot=storage.driver&bundleMode=dynamic')
  await expect(page).toHaveURL(/slot=storage\.driver/)
  await expect(page).toHaveURL(/bundleMode=dynamic/)
  const slotSelect = page.getByRole('combobox', { name: '标准插槽' })
  await slotSelect.click()
  for (const label of [
    '对象存储驱动 / Storage Driver',
    'AI 认证与号池 / AI Auth Provider',
    '可观测信号源 / Observe Signal Provider',
    '身份凭据代理 / Credential Broker',
    '网络代理引擎 / Network Proxy Engine',
  ]) {
    await expect(
      page.locator('.ant-select-dropdown:not(.ant-select-dropdown-hidden) .ant-select-item-option', {
        hasText: label,
      }),
    ).toBeVisible()
  }
  await page.keyboard.press('Escape')
  await page.getByRole('link', { name: '查看 Azure Blob Storage 详情' }).click()
  await expect(page.getByText('宿主兼容矩阵 / Host Compatibility Matrix')).toBeVisible()
  for (const value of ['>=1.7.0', '>=0.9.0', '桌面热挂载 3A', 'linux/amd64', 'linux/arm64']) {
    await expect(page.getByRole('main')).toContainText(value)
  }
  await expect(page.getByRole('main')).toContainText('Go 对象存储驱动、沙箱自定义页')
  await page.getByRole('main').getByRole('button', { name: /安\s*装$/ }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('button', { name: /^预\s*览$/ }).click()
  await expect(dialog.getByLabel('沙箱隔离与权限对比')).toBeVisible()
  await expect(dialog.getByText(/Sandbox & Permission Diff/)).toBeVisible()
  await expect(dialog.getByText(/sandbox="allow-scripts"/)).toBeVisible()
  expect(previews).toBe(1)
  verifyBrowserEvidence(evidence)
})

test('Task136 previews and installs a self-hosted Gitea Azure Blob release', async ({
  context,
  page,
}) => {
  const repositoryUrl = 'https://git.example.com/ops/azure-blob'
  const commitSha = '3'.repeat(40)
  const rawManifestChecksum = `sha256:${'4'.repeat(64)}`
  const giteaManifest = {
    ...manifest,
    id: 'opensoha.azure-blob',
    name: 'Azure Blob Storage',
    version: '0.2.0',
    publisher: 'OpenSoha',
    type: 'resource-extension',
    capabilities: { slots: ['storage.driver'] },
    runtime: { mode: 'executable-package-v1' },
    permissions: { required: ['storage.read', 'storage.write'] },
    components: {
      backend: {
        driverId: 'opensoha.azure-blob',
        protocol: 'object-storage/v1',
        platforms: {
          'linux/amd64': {
            name: 'backend-linux-amd64',
            sha256: '5'.repeat(64),
            byteLength: 5,
          },
        },
      },
      web: { name: 'web.tar.gz', sha256: '6'.repeat(64), byteLength: 6 },
    },
  }
  const source = {
    kind: 'gitea-repo',
    canonicalSource: repositoryUrl,
    repositoryUrl,
    commitSha,
    rawManifestChecksum,
    official: false,
    publisherKeyFingerprint: '7'.repeat(64),
  }
  const installedGitea = {
    ...giteaManifest,
    manifest: giteaManifest,
    source: 'gitea-repo',
    sourceInfo: source,
    status: 'enabled',
    checksumStatus: 'verified',
    signatureStatus: 'verified',
    runtimeReady: true,
    referenceCount: 0,
    installedAt: '2026-11-21T00:00:00Z',
    updatedAt: '2026-11-21T00:00:00Z',
    installedBy: 'browser-regression-user',
  }
  let installation: typeof installedGitea | undefined
  const evidence = await installMocks(context, page, (url, method, request) => {
    const path = url.pathname.replace(/^\/api\/v1/, '')
    if (path === '/access/permission-snapshot') return { body: permissions(true) }
    if (path === '/plugins/marketplace' && method === 'GET') return { body: { items: [] } }
    if (path === '/plugins/updates' && method === 'GET') return { body: { items: [] } }
    if (path === '/plugins/installed' && method === 'GET') {
      return { body: { data: installation ? [installedGitea] : [] } }
    }
    if (path === '/plugins/repository/preview' && method === 'POST') {
      expect(request.postDataJSON()).toEqual({ repositoryUrl, sourceType: 'gitea' })
      return {
        body: {
          data: {
            manifest: giteaManifest,
            sourceInfo: source,
            previewToken: 'gitea-azure-preview',
            expiresAt: new Date(Date.now() + 15 * 60_000).toISOString(),
            checksumStatus: 'verified',
            signatureStatus: 'verified',
            publisherKeyFingerprint: source.publisherKeyFingerprint,
            releaseAttestation: {
              schemaVersion: '1',
              pluginId: giteaManifest.id,
              version: giteaManifest.version,
              repository: repositoryUrl,
              commitSha,
              rawManifestSha256: rawManifestChecksum.replace(/^sha256:/, ''),
              components: giteaManifest.components,
            },
            installEligibility: 'confirmable',
          },
        },
      }
    }
    if (path === '/plugins/repository/install' && method === 'POST') {
      expect(request.postDataJSON()).toEqual({ previewToken: 'gitea-azure-preview' })
      installation = installedGitea
      return { body: { data: installedGitea } }
    }
    if (path === `/plugins/${giteaManifest.id}` && method === 'GET') {
      return { body: { data: installedGitea } }
    }
    if (path === `/plugins/${giteaManifest.id}/manifest` && method === 'GET') {
      return { body: { data: giteaManifest } }
    }
    if (path === '/extensions/runtime' && method === 'GET') return { body: { data: [] } }
    if (path === `/plugins/${giteaManifest.id}/sandbox/sessions` && method === 'POST') {
      return {
        body: {
          data: {
            pluginId: giteaManifest.id,
            version: giteaManifest.version,
            entryPath: `/api/v1/plugins/${giteaManifest.id}/sandbox/assets/index.html`,
            expiresAt: new Date(Date.now() + 5 * 60_000).toISOString(),
          },
        },
      }
    }
  })
  await installSandboxAssets(
    context,
    giteaManifest.id,
    '<!doctype html><html><body><p>repository install sandbox idle</p></body></html>',
  )

  await page.goto('/plugins/marketplace')
  await page.getByRole('button', { name: /从仓库安装$/ }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('仓库地址').fill(repositoryUrl)
  const sourceType = dialog.getByRole('combobox', { name: '来源类型（可选）' })
  await sourceType.click()
  await page
    .locator('.ant-select-dropdown:not(.ant-select-dropdown-hidden) .ant-select-item-option', {
      hasText: 'Gitea',
    })
    .click()
  await dialog.getByRole('button', { name: /^预\s*览$/ }).click()
  await expect(dialog).toContainText(commitSha)
  await expect(dialog).toContainText(rawManifestChecksum)
  await expect(dialog.getByText('Gitea 仓库', { exact: true })).toBeVisible()
  await expect(dialog.getByLabel('沙箱隔离与权限对比')).toBeVisible()
  await expect(dialog.getByText(/sandbox="allow-scripts"/)).toBeVisible()
  await dialog.getByRole('button', { name: '确认安装' }).click()
  await expect(dialog.getByText(/安装记录已保存/).first()).toBeVisible()
  await dialog.getByRole('button', { name: '查看已安装插件' }).click()
  await expect(page).toHaveURL(/installation=installed/)
  await page.getByRole('link', { name: '管理 Azure Blob Storage' }).click()
  await expect(page.getByRole('main').getByText(commitSha, { exact: true })).toBeVisible()
  await expect(page.getByRole('main').getByText(rawManifestChecksum, { exact: true })).toBeVisible()
  await expect(page.getByRole('main').getByText('Gitea 仓库', { exact: true }).first()).toBeVisible()
  verifyBrowserEvidence(evidence)
})

test('Task136 B9 isolates and live-syncs the real plugin sandbox iframe, then surfaces stale_version', async ({
  context,
  page,
}) => {
  const pluginId = 'opensoha.azure-blob'
  const version = '0.2.0'
  const token = 'test-session-token'
  const entryPath = `/api/v1/plugins/${pluginId}/sandbox/sessions/${token}/assets/index.html`
  const sandboxManifest = {
    ...manifest,
    id: pluginId,
    name: 'Azure Blob Storage',
    version,
    publisher: 'OpenSoha',
    type: 'resource-extension',
    capabilities: { slots: ['storage.driver'] },
    runtime: { mode: 'executable-package-v1' },
    permissions: { required: ['storage.read'] },
    components: {
      web: { name: 'web.tar.gz', sha256: '8'.repeat(64), byteLength: 8 },
      backend: {
        driverId: pluginId,
        protocol: 'object-storage/v1',
        platforms: {
          'linux/amd64': { name: 'backend-linux-amd64', sha256: '9'.repeat(64), byteLength: 9 },
        },
      },
    },
  }
  const currentItem = {
    ...sandboxManifest,
    manifest: sandboxManifest,
    source: 'gitea-repo',
    status: 'enabled',
    checksumStatus: 'verified',
    signatureStatus: 'verified',
    runtimeReady: true,
    referenceCount: 0,
    installedAt: '2026-11-21T00:00:00Z',
    updatedAt: '2026-11-21T00:00:00Z',
    installedBy: 'browser-regression-user',
  }
  let sessions = 0
  let actions = 0
  let diagnosticPayload: Record<string, unknown> | undefined
  const evidence = await installMocks(context, page, (url, method, request) => {
    const path = url.pathname.replace(/^\/api\/v1/, '')
    if (path === '/access/permission-snapshot') {
      const snapshot = permissions(true, true)
      snapshot.data.permissionKeys.push('plugin.configure', 'plugin.lifecycle', 'plugin.remove')
      return { body: snapshot }
    }
    if (path === '/plugins/installed' && method === 'GET') return { body: { data: [] } }
    if (path === '/plugins/updates' && method === 'GET') return { body: { items: [] } }
    if (path === '/plugins/marketplace' && method === 'GET') return { body: { items: [] } }
    if (path === `/plugins/${pluginId}` && method === 'GET') return { body: { data: currentItem } }
    if (path === `/plugins/${pluginId}/manifest` && method === 'GET') {
      return { body: { data: sandboxManifest } }
    }
    if (path === '/extensions/runtime' && method === 'GET') return { body: { data: [] } }
    if (path === `/plugins/${pluginId}/sandbox/sessions` && method === 'POST') {
      sessions += 1
      return {
        body: {
          data: {
            pluginId,
            version,
            entryPath,
            expiresAt: new Date(Date.now() + 5 * 60_000).toISOString(),
          },
        },
      }
    }
    if (path === `/plugins/${pluginId}/actions` && method === 'POST') {
      actions += 1
      const body = request.postDataJSON()
      expect(body.version).toBe(version)
      if (actions === 1) {
        expect(body.actionId).toBe('storage.diagnostics')
        diagnosticPayload = body.payload
        return {
          body: {
            data: {
              result: { status: 'succeeded', isolationVerified: body.payload?.isolationVerified },
            },
          },
        }
      }
      expect(body.actionId).toBe('storage.probe')
      return {
        status: 409,
        body: { error: { code: 'stale_version', message: 'Plugin active version has changed' } },
      }
    }
  })
  await installSandboxAssets(context, pluginId)

  await page.goto(`/plugins/installed/${pluginId}`)
  const frame = page.locator('iframe[title="Azure Blob Storage"]')
  await expect(frame).toHaveAttribute('sandbox', 'allow-scripts')
  const src = await frame.getAttribute('src')
  expect(src).toContain(`${entryPath}#sohaDocument=`)
  expect(src).toMatch(/#sohaDocument=[0-9a-f]{64}$/)
  const sandbox = page.frameLocator('iframe[title="Azure Blob Storage"]')
  await expect(sandbox.locator('#status')).toContainText('diagnostics:', { timeout: 20_000 })
  await expect.poll(() => diagnosticPayload).toBeDefined()
  expect(diagnosticPayload).toMatchObject({
    isolationVerified: true,
    isolation: { cookie: 'SecurityError', parent: 'SecurityError' },
  })
  expect(sessions).toBe(1)
  expect(actions).toBe(1)
  await expect(sandbox.locator('html')).toHaveAttribute('data-soha-theme', 'light')
  await expect(sandbox.locator('html')).toHaveAttribute('data-soha-locale', 'zh-CN')
  await expect.poll(() => sandboxToken(sandbox, '--soha-palette-accent')).toBe('#1677ff')
  await expect.poll(() => sandboxToken(sandbox, '--soha-palette-canvas')).toBe('#f4f4f4')
  await expect.poll(() => sandboxToken(sandbox, '--soha-palette-radius')).toBe('10px')

  const paletteTrigger = page.locator('.soha-header-palette-trigger:visible').first()
  await paletteTrigger.click()
  const paletteDialog = page.getByRole('dialog', { name: /外观与调色板|Appearance & Palette/ })
  await expect(paletteDialog).toBeVisible()
  await paletteDialog.locator('.soha-palette-segmented').getByText('English', { exact: true }).click()
  await paletteDialog.locator('.soha-palette-segmented').getByText('Dark', { exact: true }).click()
  await paletteDialog.getByLabel('Custom accent color').fill('#5b3fd6')
  const radiusSlider = paletteDialog.getByRole('slider')
  await radiusSlider.focus()
  for (let step = 0; step < 20; step += 1) {
    if ((await radiusSlider.getAttribute('aria-valuenow')) === '16') break
    await radiusSlider.press('ArrowRight')
  }
  await expect(radiusSlider).toHaveAttribute('aria-valuenow', '16')
  await paletteDialog.locator('.ant-modal-close').first().click()
  await expect(paletteDialog).toBeHidden()
  await expect(sandbox.locator('html')).toHaveAttribute('data-soha-theme', 'dark')
  await expect(sandbox.locator('html')).toHaveAttribute('data-soha-locale', 'en-US')
  await expect.poll(() => sandboxToken(sandbox, '--soha-palette-accent')).toBe('#5b3fd6')
  await expect.poll(() => sandboxToken(sandbox, '--soha-palette-canvas')).toBe('#000000')
  await expect.poll(() => sandboxToken(sandbox, '--soha-palette-radius')).toBe('16px')

  await sandbox.getByRole('button', { name: 'Probe storage' }).click()
  await expect(sandbox.locator('#status')).toContainText('stale_version')
  await expect(page.getByText('Plugin version changed', { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Reload Panel' })).toBeVisible()
  expect(actions).toBe(2)
  verifyBrowserEvidence(evidence)
})

async function installSandboxAssets(context: BrowserContext, pluginId: string, document = sandboxDocument(pluginId, '0.2.0')) {
  const sdkDir = new URL('../../../plugin-sdk/ui/', import.meta.url)
  const assets = new Map<string, { body: string | Buffer; contentType: string }>()
  for (const file of ['index.js', 'page.js', 'protocol.js', 'host.js']) {
    assets.set(file, {
      body: readFileSync(new URL(file, sdkDir)),
      contentType: 'text/javascript; charset=utf-8',
    })
  }
  assets.set('index.html', {
    body: document,
    contentType: 'text/html; charset=utf-8',
  })
  const prefixes = [
    `/api/v1/plugins/${pluginId}/sandbox/sessions/test-session-token/assets/`,
    `/api/v1/plugins/${pluginId}/sandbox/assets/`,
  ]
  await context.route('**/*', async (route) => {
    const url = new URL(route.request().url())
    const prefix = prefixes.find((candidate) => url.pathname.startsWith(candidate))
    if (!prefix) return route.fallback()
    const asset = assets.get(url.pathname.slice(prefix.length))
    if (!asset) return route.fulfill({ status: 404, body: 'sandbox asset not found' })
    return route.fulfill({
      status: 200,
      headers: {
        'Content-Type': asset.contentType,
        'Access-Control-Allow-Origin': 'null',
        'Content-Security-Policy':
          "sandbox allow-scripts; default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; connect-src 'none'",
        'Cross-Origin-Resource-Policy': 'cross-origin',
        'Cache-Control': 'private, no-store',
        'X-Content-Type-Options': 'nosniff',
      },
      body: asset.body,
    })
  })
}

function sandboxDocument(pluginId: string, version: string) {
  return `<!doctype html>
<html lang="en">
  <head>
    <meta charset="utf-8" />
    <title>Azure Blob diagnostics</title>
    <style>
      body { background: var(--soha-palette-canvas, #fff); color: #1f2937; font: 14px system-ui; margin: 16px; }
      button { border: 1px solid currentColor; padding: 6px 10px; }
    </style>
  </head>
  <body>
    <p id="status">booting</p>
    <p id="context">waiting for host context</p>
    <button id="probe" type="button">Probe storage</button>
    <script type="module">
      import { connectPlugin } from './index.js'

      const status = document.querySelector('#status')
      const contextLine = document.querySelector('#context')
      let started = false
      let channel

      function probeIsolation() {
        let cookie = 'accessible'
        let parent = 'accessible'
        try { void document.cookie } catch (error) { cookie = error.name }
        try { void window.parent.document } catch (error) { parent = error.name }
        return { cookie, parent }
      }

      async function reportDiagnostics() {
        try {
          const isolation = probeIsolation()
          const result = await channel.invokePluginAction('storage.diagnostics', {
            isolationVerified: isolation.cookie === 'SecurityError' && isolation.parent === 'SecurityError',
            isolation,
            theme: document.documentElement.dataset.sohaTheme,
            locale: document.documentElement.dataset.sohaLocale,
          })
          status.textContent = 'diagnostics:' + JSON.stringify(result)
        } catch (error) {
          status.textContent = 'diagnostic_error:' + (error.code || error.name || 'unknown')
        }
      }

      channel = connectPlugin({
        pluginId: ${JSON.stringify(pluginId)},
        version: ${JSON.stringify(version)},
        autoApplyTheme: true,
        onContext(context) {
          contextLine.textContent =
            'theme=' + context.theme +
            ' locale=' + context.locale +
            ' accent=' + (context.palette?.accentColor || '') +
            ' canvas=' + (context.palette?.canvasColor || '') +
            ' radius=' + (context.palette?.cornerRadius ?? '')
          if (started) return
          started = true
          void reportDiagnostics()
        },
      })

      document.querySelector('#probe').addEventListener('click', async () => {
        try {
          await channel.invokePluginAction('storage.probe', { source: 'iframe' })
          status.textContent = 'probe:ok'
        } catch (error) {
          if (error.code === 'stale_version') {
            document.documentElement.dataset.staleVersion = 'true'
            status.textContent = 'stale_version: Plugin active version has changed'
            return
          }
          status.textContent = 'probe_error:' + (error.code || error.name || 'unknown')
        }
      })
    </script>
  </body>
</html>`
}

async function sandboxToken(frame: FrameLocator, token: string) {
  return frame
    .locator('html')
    .evaluate((element, name) => getComputedStyle(element).getPropertyValue(name).trim(), token)
}
