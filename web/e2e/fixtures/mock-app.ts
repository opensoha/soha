import {
  test as base,
  expect,
  type Page,
  type BrowserContext,
  type Request,
} from '@playwright/test'
import { baselineResponse } from './baseline-data'
import { runContext } from '../../scripts/e2e-run-context.mjs'

export type BrowserEvidence = {
  fatal: string[]
  failures: string[]
  missing: string[]
  requests: string[]
}
type MockResponse = { body: unknown; status?: number } | undefined
export type MockResolver = (
  url: URL,
  method: string,
  request: Request,
) => MockResponse | Promise<MockResponse>

function defaultHeyaReads(url: URL, method: string): MockResponse {
  if (method !== 'GET') return undefined
  const location = url.pathname + url.search
  if (location === '/api/v1/announcements/inbox?limit=10')
    return { body: { data: { items: [], unreadCount: 0 } } }
  if (url.pathname === '/api/v1/portal/inbox')
    return {
      body: {
        data: {
          items: [],
          counts: {
            totalActionable: 0,
            submittedPending: 0,
            delivery: 0,
            appHosting: 0,
            networkAccess: 0,
            heya: 0,
            aiGateway: 0,
          },
          degradedSources: [],
        },
      },
    }
  if (url.pathname === '/api/v1/portal/onboarding')
    return {
      body: {
        data: {
          dismissed: true,
          completedCount: 5,
          totalCount: 5,
          allCompleted: true,
          steps: [],
          updatedAt: '2026-10-16T01:00:00Z',
        },
      },
    }
  if (
    location === '/api/v1/copilot/assistant-mesh/assets?view=mine&offset=0' ||
    location === '/api/v1/copilot/assistant-mesh/profile'
  )
    return {
      status: 403,
      body: { error: { code: 'access_denied', message: 'Assistant mesh is disabled' } },
    }
  return undefined
}

export async function installMocks(context: BrowserContext, page: Page, resolve?: MockResolver) {
  const evidence: BrowserEvidence = { fatal: [], failures: [], missing: [], requests: [] }
  let uiPreferences: unknown = null
  page.on('pageerror', (error) => {
    // Playwright's `serviceWorkers: 'block'` init script touches `navigator.serviceWorker` in every frame,
    // which Chromium forbids inside opaque-origin `<iframe sandbox="allow-scripts">` frames.
    if (
      error.name === 'SecurityError' &&
      error.message.includes("Failed to read the 'serviceWorker' property from 'Navigator'") &&
      error.message.includes("lacks the 'allow-same-origin' flag")
    ) {
      return
    }
    evidence.fatal.push(
      `pageerror ${JSON.stringify({
        name: error.name,
        message: error.message,
        stack: error.stack,
        url: page.url(),
        time: new Date().toISOString(),
      })}`,
    )
  })
  page.on('console', (message) => {
    if (
      message.type() === 'error' &&
      /Uncaught|Failed to load module script|Minified React error|Error:.*React/i.test(
        message.text(),
      )
    )
      evidence.fatal.push(
        `fatal console ${JSON.stringify({
          message: message.text(),
          location: message.location(),
          url: page.url(),
          time: new Date().toISOString(),
        })}`,
      )
  })
  page.on('requestfailed', (request) => {
    if (!request.failure()?.errorText.includes('ERR_ABORTED'))
      evidence.failures.push(new URL(request.url()).pathname)
  })
  await context.route('**/*', async (route) => {
    const request = route.request()
    const url = new URL(request.url())
    if (url.origin !== runContext().baseURL) {
      evidence.missing.push('external origin blocked')
      return route.abort('blockedbyclient')
    }
    if (!url.pathname.startsWith('/api/')) return route.continue()
    evidence.requests.push(url.pathname + url.search)
    let selected = await resolve?.(url, request.method(), request)
    if (!selected && url.pathname === '/api/v1/auth/profile/ui-preferences' && !url.search) {
      if (request.method() === 'PUT') uiPreferences = request.postDataJSON()
      if (request.method() === 'GET' || request.method() === 'PUT')
        selected = { body: { data: uiPreferences } }
    }
    const body = baselineResponse(url.pathname)
    const scoped =
      url.pathname === '/api/v1/clusters/cluster-a/resources/graph'
        ? url.searchParams.get('namespace') === 'monitoring' &&
          url.searchParams.get('kind') === 'Deployment' &&
          url.searchParams.get('name') === 'api'
        : url.pathname === '/api/v1/clusters/cluster-a/namespaces'
          ? url.search === ''
          : !url.pathname.includes('/workloads/deployments/api/') ||
            url.searchParams.get('namespace') === 'monitoring'
    const isRefresh =
      url.pathname === '/api/v1/auth/refresh' ||
      url.pathname === '/api/v1/auth/refresh/application-workbench'
    const ambientPost: MockResponse =
      url.pathname === '/api/v1/space-map/activity' && request.method() === 'POST'
        ? { status: 204, body: {} }
        : undefined
    const response =
      selected ??
      (body && scoped && !isRefresh && request.method() === 'GET' ? { body } : undefined) ??
      defaultHeyaReads(url, request.method()) ??
      ambientPost
    // Refresh is POST in the actual API client; mock authentication never proves real login.
    const refresh: MockResponse = isRefresh && request.method() === 'POST' ? { body } : undefined
    if (!response && !refresh)
      evidence.missing.push(`${request.method()} ${url.pathname}${url.search}`)
    await route.fulfill({
      status: (response ?? refresh)?.status ?? (response || refresh ? 200 : 500),
      json: (response ?? refresh)?.body ?? {
        error: { code: 'mock_missing', message: 'Undefined mock' },
      },
    })
  })
  return evidence
}

export function verifyBrowserEvidence(evidence: BrowserEvidence) {
  expect(evidence.fatal, `fatal console/runtime\n${evidence.fatal.join('\n')}`).toEqual([])
  expect(evidence.failures, 'network failures').toEqual([])
  expect(evidence.missing, 'missing mocks or forbidden egress').toEqual([])
}

export async function verifyPage(page: Page, route: string, texts: string[]) {
  await expect(page).toHaveURL(new URL(route, runContext().baseURL).href)
  await expect(page.locator('#root > *').first(), 'React root rendered').toBeVisible()
  for (const text of texts) await expect(page.locator('body')).toContainText(text)
}

export const test = base.extend<{ evidence: BrowserEvidence }>({
  evidence: [
    async ({ context, page }, use) => {
      const evidence = await installMocks(context, page)
      await use(evidence)
      verifyBrowserEvidence(evidence)
    },
    { auto: true },
  ],
})
export { expect }
