import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { afterEach, describe, expect, it } from 'vitest'
import {
  buildFeatureMap,
  defaultBaselinePath,
  defaultWebRoot,
  queryFeatureMap,
  selectImpactForChangedFiles,
  validateFeatureMapIntegrity,
} from './feature-map.mjs'

const cleanups = []
afterEach(() => {
  for (const fn of cleanups.splice(0).reverse()) fn()
})

describe('feature-map AST extraction and zero-drift guard', () => {
  const featureMap = buildFeatureMap(defaultWebRoot)

  it('indexes all 15 Web domains, 299 runtime paths, and 79 ui-mock/visual Playwright specs with zero integrity errors', () => {
    expect(validateFeatureMapIntegrity(featureMap, defaultWebRoot)).toEqual([])
    expect(featureMap.summary.domainCount).toBe(15)
    expect(featureMap.summary.runtimePathCount).toBe(299)
    expect(featureMap.summary.uiMockAndVisualSpecCount).toBe(79)
    expect(featureMap.summary.realSpecCount).toBe(4)
    expect(existsSync(defaultBaselinePath)).toBe(true)
    const saved = JSON.parse(readFileSync(defaultBaselinePath, 'utf8'))
    expect(saved).toEqual(featureMap)
  })

  it('resolves Chinese UI terminology queries to exact routes, opaque task* Playwright specs, and valid CLI commands', () => {
    const workflow = queryFeatureMap(featureMap, '工作流')
    expect(workflow.domains).toEqual(['delivery'])
    expect(workflow.routes.map((r) => r.id)).toContain('application-workflow-designer')
    expect(workflow.playwrightSpecs).toEqual([
      'e2e/ui-mock/delivery-execution-detail.spec.ts',
      'e2e/ui-mock/task114-workflow-stages.spec.ts',
      'e2e/ui-mock/task52-delivery-config.spec.ts',
    ])
    expect(workflow.cliHints.some((cmd) => cmd.startsWith('soha delivery '))).toBe(true)

    const topology = queryFeatureMap(featureMap, 'network-topology')
    expect(topology.domains).toEqual(['platform'])
    expect(topology.playwrightSpecs).toContain('e2e/ui-mock/task117-network-topology.spec.ts')

    // Inherited child route preserves parent permissionKey via inheritMetaFrom
    const deploymentDetail = featureMap.routes.find((r) => r.id === 'workloads-deployment-detail')
    expect(deploymentDetail?.permissions).toEqual(['platform.deployment.view'])

    // Every single registered route ID and UI title resolves to >= 1 runnable Playwright spec
    for (const route of featureMap.routes) {
      expect(
        queryFeatureMap(featureMap, route.id, defaultWebRoot).playwrightSpecs.length,
        `route id ${route.id}`,
      ).toBeGreaterThan(0)
      expect(
        queryFeatureMap(featureMap, route.title, defaultWebRoot).playwrightSpecs.length,
        `route title ${route.title}`,
      ).toBeGreaterThan(0)
    }
  })

  it('maps multi-domain changed files, nested capability subdirs, and root bundle inputs', () => {
    const multiDomain = selectImpactForChangedFiles(
      featureMap,
      [
        'src/features/delivery/manifests/operations-panel.tsx',
        'src/features/observability/dashboards/detail-page.tsx',
      ],
      defaultWebRoot,
    )
    expect(multiDomain.domains).toEqual(['delivery', 'observability'])
    expect(multiDomain.vitestSpecs).toContain(
      'src/features/delivery/manifests/operations-panel.test.ts',
    )
    expect(
      multiDomain.playwrightSpecs.some((s) => s.includes('delivery') || s.includes('task114')),
    ).toBe(true)
    expect(multiDomain.playwrightSpecs).toContain('e2e/ui-mock/task52-observation-query.spec.ts')

    // Nested capability component (depth >= 4) resolves exact capability routeId
    const nestedCap = selectImpactForChangedFiles(
      featureMap,
      ['src/features/identity/software/components/object-storage-config.tsx'],
      defaultWebRoot,
    )
    expect(nestedCap.routeIds).toContain('internal-workbench-software')
    expect(nestedCap.playwrightSpecs.length).toBeGreaterThan(0)

    // Shared src/ component and root Web bundle inputs outside src/ fall back to shared smoke specs
    for (const rootInput of ['src/components/admin-table.tsx', 'index.html', 'vite.config.ts']) {
      const impact = selectImpactForChangedFiles(featureMap, [rootInput], defaultWebRoot)
      expect(impact.playwrightSpecs, rootInput).toEqual([
        'e2e/ui-mock/baseline.spec.ts',
        'e2e/visual/catalog.spec.ts',
      ])
    }
  })

  it('fails closed when a route points to a missing module or an unmapped orphan spec is added', () => {
    const tempRoot = mkdtempSync(join(tmpdir(), 'soha-feature-map-test-'))
    cleanups.push(() => rmSync(tempRoot, { recursive: true, force: true }))
    mkdirSync(join(tempRoot, 'src/features/demo'), { recursive: true })
    mkdirSync(join(tempRoot, 'src/routes'), { recursive: true })
    mkdirSync(join(tempRoot, 'e2e/ui-mock'), { recursive: true })
    writeFileSync(
      join(tempRoot, 'src/routes/fallback-routes.ts'),
      `export const fallbackRoutes = defineRoutes([{ meta: { id: 'fallback', path: '*', title: '404' }, shell: 'app', redirectTo: '/' }])`,
    )
    writeFileSync(
      join(tempRoot, 'src/features/demo/routes.ts'),
      `export const demoRoutes = defineRoutes([{ meta: { id: 'demo-home', path: '/demo', title: '演示' }, load: () => import('./missing-page') }])`,
    )
    writeFileSync(
      join(tempRoot, 'e2e/ui-mock/orphan.spec.ts'),
      `import { test } from '@playwright/test'\ntest('orphan', async ({ page }) => { await page.setContent('<div/>') })\n`,
    )
    const brokenMap = buildFeatureMap(tempRoot)
    const issues = validateFeatureMapIntegrity(brokenMap, tempRoot)
    expect(issues.some((msg) => msg.includes('missing lazyModule'))).toBe(true)
    expect(issues.some((msg) => msg.includes('orphan.spec.ts'))).toBe(true)
  })
})
