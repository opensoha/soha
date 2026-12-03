/** @vitest-environment jsdom */

import { ApiError } from '@/services/api-error'
import { I18nProvider } from '@/i18n'
import { usePreferencesStore } from '@/stores/preferences-store'
import type {
  PortalOnboardingChecklist,
  PortalOnboardingStep,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App } from 'antd'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { PortalOnboardingChecklistCard } from './onboarding-checklist-card'

const apiGetMock = vi.hoisted(() => vi.fn())
const apiPutMock = vi.hoisted(() => vi.fn())

vi.mock('@/services/api-client', () => ({
  api: {
    get: apiGetMock,
    put: apiPutMock,
  },
}))

function step(
  key: PortalOnboardingStep['key'],
  overrides: Partial<PortalOnboardingStep> = {},
): PortalOnboardingStep {
  return {
    key,
    title: `title-${key}`,
    description: `description-${key}`,
    completed: false,
    verificationSource: 'manual',
    actionLabel: `action-${key}`,
    actionPath: `/path/${key}`,
    optional: key === 'meet_heya' || key === 'workspace_hosting',
    ...overrides,
  }
}

function checklist(overrides: Partial<PortalOnboardingChecklist> = {}): PortalOnboardingChecklist {
  return {
    dismissed: false,
    completedCount: 1,
    totalCount: 5,
    allCompleted: false,
    updatedAt: '2026-11-30T08:00:00Z',
    steps: [
      step('account_mfa', { completed: true, verificationSource: 'system' }),
      step('desktop_client'),
      step('launch_first_app'),
      step('meet_heya'),
      step('workspace_hosting'),
    ],
    ...overrides,
  }
}

let container: HTMLDivElement | undefined
let root: Root | undefined
let client: QueryClient | undefined

beforeAll(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
  Object.defineProperty(window, 'matchMedia', {
    configurable: true,
    value: vi.fn(() => ({
      matches: false,
      addEventListener() {},
      removeEventListener() {},
      addListener() {},
      removeListener() {},
      dispatchEvent() {
        return false
      },
    })),
  })
})

afterAll(() => vi.unstubAllGlobals())

afterEach(async () => {
  await act(async () => root?.unmount())
  client?.clear()
  vi.clearAllMocks()
  document.body.innerHTML = ''
  usePreferencesStore.setState({ localeCode: 'zh_CN' })
})

async function renderCard(options: { english?: boolean } = {}) {
  container = document.createElement('div')
  document.body.appendChild(container)
  root = createRoot(container)
  client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  await act(async () =>
    root?.render(
      <App>
        <QueryClientProvider client={client!}>
          <MemoryRouter initialEntries={['/portal']}>
            {options.english ? (
              <I18nProvider>
                <PortalOnboardingChecklistCard />
              </I18nProvider>
            ) : (
              <PortalOnboardingChecklistCard />
            )}
          </MemoryRouter>
        </QueryClientProvider>
      </App>,
    ),
  )
}

function button(text: string) {
  return Array.from(container?.querySelectorAll('button') ?? []).find((item) =>
    item.textContent?.includes(text),
  )
}

async function click(element: HTMLElement | undefined) {
  if (!element) throw new Error('button not found')
  await act(async () => {
    element.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }))
  })
}

async function waitForText(text: string) {
  await vi.waitFor(() => {
    expect(container?.textContent).toContain(text)
  })
}

describe('PortalOnboardingChecklistCard', () => {
  it('renders nothing when the onboarding read is forbidden', async () => {
    apiGetMock.mockRejectedValueOnce(new ApiError(403, 'forbidden', { method: 'GET' }))
    await renderCard()
    await vi.waitFor(() => {
      expect(apiGetMock).toHaveBeenCalled()
      expect(container?.querySelector('[data-testid="portal-onboarding-card"]')).toBeNull()
      expect(container?.querySelector('[data-testid="portal-onboarding-pill"]')).toBeNull()
    })
    expect(container?.textContent).not.toContain('新员工入职向导')
  })

  it('shows a compact reopen pill when dismissed and allows reopening', async () => {
    apiGetMock.mockResolvedValueOnce({ data: checklist({ dismissed: true }) })
    apiPutMock.mockResolvedValueOnce({ data: checklist({ dismissed: false }) })
    await renderCard()

    await vi.waitFor(() => {
      expect(
        container?.querySelector('[data-testid="portal-onboarding-pill"]')?.textContent,
      ).toContain('已完成 1/5')
    })
    await click(button('新员工入职向导'))
    await vi.waitFor(() => {
      expect(apiPutMock).toHaveBeenCalledWith('/portal/onboarding/state', { resetDismissed: true })
      expect(container?.querySelector('[data-testid="portal-onboarding-card"]')).not.toBeNull()
    })
  })

  it('renders progress and interactive steps, including system and manual badges', async () => {
    apiGetMock.mockResolvedValueOnce({ data: checklist() })
    await renderCard()

    await waitForText('已完成 1/5')
    expect(container?.querySelectorAll('[data-testid^="portal-onboarding-step-"]')).toHaveLength(5)
    expect(container?.textContent).toContain('系统已验证')
    const mfaStep = container?.querySelector('[data-testid="portal-onboarding-step-account_mfa"]')
    expect(mfaStep?.textContent).not.toContain('标记已体验')
    const desktopStep = container?.querySelector(
      '[data-testid="portal-onboarding-step-desktop_client"]',
    )
    expect(desktopStep?.textContent).toContain('标记已体验')
  })

  it('marks a manual step and sends only the canonical step key', async () => {
    apiGetMock.mockResolvedValueOnce({ data: checklist() })
    const updated = checklist({
      completedCount: 2,
      steps: checklist().steps.map((item) =>
        item.key === 'desktop_client'
          ? { ...item, completed: true, verificationSource: 'manual' }
          : item,
      ),
    })
    apiPutMock.mockResolvedValueOnce({ data: updated })
    await renderCard()
    await waitForText('已完成 1/5')

    const desktopStep = container?.querySelector(
      '[data-testid="portal-onboarding-step-desktop_client"]',
    )
    const mark = Array.from(desktopStep?.querySelectorAll('button') ?? []).find((item) =>
      item.textContent?.includes('标记已体验'),
    )
    await click(mark as HTMLButtonElement | undefined)
    await vi.waitFor(() => {
      expect(apiPutMock).toHaveBeenCalledWith('/portal/onboarding/state', {
        markStepCompleted: 'desktop_client',
      })
      expect(container?.textContent).toContain('已完成 2/5')
    })
  })

  it('dismisses the expanded checklist', async () => {
    apiGetMock.mockResolvedValueOnce({ data: checklist() })
    apiPutMock.mockResolvedValueOnce({ data: checklist({ dismissed: true }) })
    await renderCard()
    await waitForText('暂不显示')
    await click(button('暂不显示'))
    await vi.waitFor(() => {
      expect(apiPutMock).toHaveBeenCalledWith('/portal/onboarding/state', { dismissed: true })
      expect(container?.querySelector('[data-testid="portal-onboarding-pill"]')).not.toBeNull()
    })
  })

  it('hides completely when all steps are complete and the guide was dismissed', async () => {
    apiGetMock.mockResolvedValueOnce({
      data: checklist({
        dismissed: true,
        completedCount: 5,
        allCompleted: true,
        steps: checklist().steps.map((item) => ({
          ...item,
          completed: true,
          verificationSource: 'system',
        })),
      }),
    })
    await renderCard()
    await vi.waitFor(() => expect(apiGetMock).toHaveBeenCalled())
    expect(container?.querySelector('[data-testid="portal-onboarding-card"]')).toBeNull()
    expect(container?.querySelector('[data-testid="portal-onboarding-pill"]')).toBeNull()
  })

  it('uses the English copy through useI18n', async () => {
    usePreferencesStore.setState({ localeCode: 'en_US' })
    apiGetMock.mockResolvedValueOnce({ data: checklist({ dismissed: true }) })
    await renderCard({ english: true })
    await vi.waitFor(() => {
      expect(container?.textContent).toContain('Onboarding Guide · 1/5')
    })
  })
})
