import {
  test as base,
  expect,
  type Page,
  type BrowserContext,
  type Request,
} from '@playwright/test'
import { baselineResponse } from './baseline-data'
import { runContext } from '../../scripts/e2e-run-context.mjs'

export type ApiTraceEntry = {
  method: string
  path: string
  status: number
}

export type BrowserEvidence = {
  fatal: string[]
  failures: string[]
  missing: string[]
  requests: string[]
  navigations?: string[]
  apiTrace?: ApiTraceEntry[]
}
type MockResponse = { body: unknown; status?: number } | undefined
export type MockResolver = (
  url: URL,
  method: string,
  request: Request,
) => MockResponse | Promise<MockResponse>

const traceSyncers = new WeakMap<BrowserEvidence, () => void>()

export function serializeBrowserTrace(evidence: BrowserEvidence) {
  return {
    navigations: evidence.navigations ?? [],
    apiTrace: evidence.apiTrace ?? [],
    fatalCount: evidence.fatal.length,
    failureCount: evidence.failures.length,
    missingCount: evidence.missing.length,
  }
}

function bindTraceSync(evidence: BrowserEvidence) {
  let annotation: { type: string; description?: string } | undefined
  const sync = () => {
    try {
      const info = base.info()
      if (!annotation) {
        annotation = { type: 'soha-runtime-trace', description: '' }
        info.annotations.push(annotation)
      }
      annotation.description = JSON.stringify(serializeBrowserTrace(evidence))
    } catch {
      // Called outside active Playwright test execution context.
    }
  }
  traceSyncers.set(evidence, sync)
  return sync
}

export async function installMocks(context: BrowserContext, page: Page, resolve?: MockResolver) {
  const evidence: BrowserEvidence = {
    fatal: [],
    failures: [],
    missing: [],
    requests: [],
    navigations: [],
    apiTrace: [],
  }
  const syncTrace = bindTraceSync(evidence)
  syncTrace()
  page.on('framenavigated', (frame) => {
    if (frame !== page.mainFrame()) return
    try {
      const url = new URL(frame.url())
      if (url.origin !== runContext().baseURL) return
      const route = (url.pathname || '/') + url.search
      const navs = (evidence.navigations ??= [])
      if (navs.length < 30 && navs[navs.length - 1] !== route) {
        navs.push(route)
        syncTrace()
      }
    } catch {
      // Ignore transient about:blank navigations.
    }
  })
  page.on('pageerror', (error) => {
    evidence.fatal.push(
      `pageerror ${JSON.stringify({
        name: error.name,
        message: error.message,
        stack: error.stack,
        url: page.url(),
        time: new Date().toISOString(),
      })}`,
    )
    syncTrace()
  })
  page.on('console', (message) => {
    if (
      message.type() === 'error' &&
      /Uncaught|Failed to load module script|Minified React error|Error:.*React/i.test(
        message.text(),
      )
    ) {
      evidence.fatal.push(
        `fatal console ${JSON.stringify({
          message: message.text(),
          location: message.location(),
          url: page.url(),
          time: new Date().toISOString(),
        })}`,
      )
      syncTrace()
    }
  })
  page.on('requestfailed', (request) => {
    if (!request.failure()?.errorText.includes('ERR_ABORTED')) {
      evidence.failures.push(new URL(request.url()).pathname)
      syncTrace()
    }
  })
  await context.route('**/*', async (route) => {
    const request = route.request()
    const url = new URL(request.url())
    if (url.origin !== runContext().baseURL) {
      evidence.missing.push('external origin blocked')
      syncTrace()
      return route.abort('blockedbyclient')
    }
    if (!url.pathname.startsWith('/api/')) return route.continue()
    evidence.requests.push(url.pathname + url.search)
    const selected = await resolve?.(url, request.method(), request)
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
    const response =
      selected ?? (body && scoped && request.method() === 'GET' ? { body } : undefined)
    // Refresh is POST in the actual API client; mock authentication never proves real login.
    const refresh: MockResponse =
      url.pathname === '/api/v1/auth/refresh' && request.method() === 'POST' ? { body } : undefined
    if (!response && !refresh)
      evidence.missing.push(`${request.method()} ${url.pathname}${url.search}`)
    const status = (response ?? refresh)?.status ?? (response || refresh ? 200 : 500)
    const traceList = (evidence.apiTrace ??= [])
    const lastApi = traceList[traceList.length - 1]
    if (
      traceList.length < 40 &&
      (!lastApi ||
        lastApi.method !== request.method() ||
        lastApi.path !== url.pathname ||
        lastApi.status !== status)
    ) {
      traceList.push({ method: request.method(), path: url.pathname, status })
    }
    syncTrace()
    await route.fulfill({
      status,
      json: (response ?? refresh)?.body ?? {
        error: { code: 'mock_missing', message: 'Undefined mock' },
      },
    })
  })
  return evidence
}

export function verifyBrowserEvidence(evidence: BrowserEvidence) {
  traceSyncers.get(evidence)?.()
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
      traceSyncers.get(evidence)?.()
      verifyBrowserEvidence(evidence)
    },
    { auto: true },
  ],
})
export { expect }
