import { createRequire } from 'node:module'
import { spawnSync } from 'node:child_process'
import { copyFile, mkdir, mkdtemp, rm, symlink, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'

const projectRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const sourceScript = join(projectRoot, 'scripts/check-frontend-boundaries.mjs')

let fixtureRoot
let fixtureScript

beforeEach(async () => {
  fixtureRoot = await mkdtemp(join(tmpdir(), 'soha-web-boundaries-'))
  fixtureScript = join(fixtureRoot, 'scripts/check-frontend-boundaries.mjs')

  await mkdir(dirname(fixtureScript), { recursive: true })
  await copyFile(sourceScript, fixtureScript)
  await symlink(
    dirname(dirname(createRequire(import.meta.url).resolve('typescript/package.json'))),
    join(fixtureRoot, 'node_modules'),
    'dir',
  )
})

afterEach(async () => {
  await rm(fixtureRoot, { force: true, recursive: true })
})

describe('check-frontend-boundaries', () => {
  it('enforces zero tolerance for page api-client imports and bare query keys with fix guidance', async () => {
    await writeSource(
      'src/features/orders/orders-page.tsx',
      `import { api } from '@/services/api-client'

export function OrdersPage() {
  const options = { queryKey: ['orders'] }
  return api && options ? null : null
}
`,
    )

    const result = runCheck('--enforce', '--json')
    const report = parseReport(result)

    expect(result.status).toBe(1)
    expect(report.summary.violations).toBe(2)
    expect(report.summary.byRule).toMatchObject({
      'page-direct-api-client': 1,
      'bare-query-key': 1,
    })
    expect(report.violations.map(({ rule }) => rule).sort()).toEqual([
      'bare-query-key',
      'page-direct-api-client',
    ])
    expect(
      report.violations.find((item) => item.rule === 'page-direct-api-client')?.message,
    ).toMatch(/api\.ts/)
    expect(report.violations.find((item) => item.rule === 'bare-query-key')?.message).toMatch(
      /keys\.ts/,
    )
  })

  it('detects supported bare query key forms outside key factories while allowing keys.ts', async () => {
    await writeSource(
      'src/features/orders/orders-queries.ts',
      `export const propertyForm = { queryKey: ['property'] }

export function variableForm() {
  const queryKey = ['variable']
  return queryKey
}

export function assignmentForm() {
  let queryKey = propertyForm.queryKey
  queryKey = ['assignment']
  return queryKey
}
`,
    )
    await writeSource(
      'src/features/orders/orders-keys.ts',
      `export const ordersKeys = {
  all: { queryKey: ['orders'] },
  list: () => ['orders', 'list'] as const,
}

export const queryKey = ['orders', 'legacy']
`,
    )

    const result = runCheck('--enforce', '--json')
    const report = parseReport(result)

    expect(result.status).toBe(1)
    expect(report.summary.byRule['bare-query-key']).toBe(3)
    expect(report.violations).toHaveLength(3)
    expect(report.violations.every(({ file }) => file.endsWith('orders-queries.ts'))).toBe(true)
  })

  it('enforces cross-feature, shared-page, aggregate-route, and barrel-loader rules', async () => {
    await writeSource('src/features/billing/index.ts', `export const BillingSummary = 'ok'\n`)
    await writeSource(
      'src/features/billing/invoices/api.ts',
      `export const fetchInvoices = () => []\n`,
    )
    await writeSource(
      'src/features/orders/list-page.tsx',
      `import { BillingSummary } from '@/features/billing'
import { fetchInvoices } from '@/features/billing/invoices/api'
export function OrdersListPage() {
  return [BillingSummary, fetchInvoices]
}
`,
    )
    await writeSource(
      'src/features/orders/shared/toolbar.ts',
      `import { OrdersListPage } from '../list-page'
export const ref = OrdersListPage
`,
    )
    await writeSource(
      'src/features/orders/multi/index.tsx',
      `export function FirstPage() { return null }
export function SecondPage() { return null }
`,
    )
    await writeSource(
      'src/features/orders/routes.ts',
      `export const routes = [
  () => import('./legacy-pages'),
  () => import('./multi/index'),
  () => import('./list-page'),
]
`,
    )

    const result = runCheck('--enforce', '--json')
    const report = parseReport(result)

    expect(result.status).toBe(1)
    expect(report.summary.byRule).toEqual({
      'page-direct-api-client': 0,
      'bare-query-key': 0,
      'cross-feature-deep-import': 1,
      'aggregate-route-module': 1,
      'route-page-barrel': 1,
      'shared-capability-page-dependency': 1,
    })
  })

  it('passes cleanly when all feature and route modules follow ownership boundaries', async () => {
    await writeSource('src/features/billing/index.ts', `export const billingPublic = 1\n`)
    await writeSource(
      'src/features/orders/keys.ts',
      `export const ordersKeys = { all: ['orders'] as const }\n`,
    )
    await writeSource(
      'src/features/orders/list-page.tsx',
      `import { billingPublic } from '@/features/billing'
import { ordersKeys } from './keys'
export function OrdersListPage() {
  return { billingPublic, key: ordersKeys.all }
}
`,
    )
    await writeSource(
      'src/features/orders/routes.ts',
      `export const loadOrders = () => import('./list-page')\n`,
    )

    const result = runCheck('--enforce', '--json')
    const report = parseReport(result)

    expect(result.status).toBe(0)
    expect(report.summary.violations).toBe(0)
  })

  it('rejects removed legacy baseline waiver flags with exit code 2', () => {
    for (const flag of ['--base', '--baseline', '--write-baseline']) {
      const result = runCheck(flag, 'origin/main')
      expect(result.status).toBe(2)
      expect(result.stderr).toMatch(/zero-tolerance/)
    }
  })
})

async function writeSource(path, source) {
  const destination = join(fixtureRoot, path)
  await mkdir(dirname(destination), { recursive: true })
  await writeFile(destination, source, 'utf8')
}

function runCheck(...args) {
  return spawnSync(process.execPath, [fixtureScript, ...args], {
    cwd: fixtureRoot,
    encoding: 'utf8',
    stdio: ['ignore', 'pipe', 'pipe'],
  })
}

function parseReport(result) {
  expect(result.error).toBeUndefined()
  expect(result.stderr).toBe('')
  expect(result.stdout).not.toBe('')
  return JSON.parse(result.stdout)
}
