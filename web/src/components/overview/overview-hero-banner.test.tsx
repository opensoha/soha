/** @vitest-environment jsdom */

import { act, useState } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { SplitCardDrawerHost, useSplitCardDrawerStore } from '../split-card-drawer'
import { OverviewHeroCard } from './overview-hero-banner'

vi.mock('@/i18n', () => ({
  useI18n: () => ({
    localeCode: 'zh_CN' as const,
    t: (_key: string, fallback = '') => fallback,
  }),
}))

vi.mock('./overview-artwork', () => ({
  OverviewDomainArtwork: ({ variant }: { variant: string }) => (
    <div data-testid="mock-overview-artwork">{variant}</div>
  ),
}))

vi.mock('./spatial-graphics', () => ({
  SpatialGraphicDeck: () => <div data-testid="mock-spatial-deck" />,
}))

describe('OverviewHeroCard SplitInspector integration', () => {
  let container: HTMLDivElement
  let root: Root

  beforeAll(() => {
    ;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true
  })

  beforeEach(() => {
    useSplitCardDrawerStore.getState().resetSplitCard()
    Object.defineProperty(window, 'matchMedia', {
      configurable: true,
      writable: true,
      value: vi.fn().mockImplementation(() => ({
        matches: false,
        media: '',
        onchange: null,
        addListener: vi.fn(),
        removeListener: vi.fn(),
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
        dispatchEvent: vi.fn(),
      })),
    })
  })

  afterEach(async () => {
    if (root) {
      await act(async () => {
        root.unmount()
      })
    }
    container?.remove()
    useSplitCardDrawerStore.getState().resetSplitCard()
  })

  it('opens overview-hero-detail-inspector inside SplitCardDrawerHost, closes it, and unregisters on unmount', async () => {
    function Harness() {
      const [mounted, setMounted] = useState(true)
      return (
        <div>
          <button type="button" data-testid="unmount-hero" onClick={() => setMounted(false)}>
            unmount
          </button>
          <div className="soha-workspace-body">
            {mounted ? (
              <OverviewHeroCard
                detailDrawerTitle="计算总览明细"
                eyebrowLabel="Compute Overview"
                value={12}
                variant="compute"
              >
                <div>详细指标明细内容</div>
              </OverviewHeroCard>
            ) : null}
            <SplitCardDrawerHost />
          </div>
        </div>
      )
    }

    container = document.createElement('div')
    document.body.appendChild(container)
    root = createRoot(container)

    await act(async () => {
      root.render(
        <MemoryRouter initialEntries={['/']}>
          <Harness />
        </MemoryRouter>,
      )
    })

    const trigger = container.querySelector<HTMLButtonElement>(
      '.soha-overview-detail-drawer-trigger',
    )
    expect(trigger).not.toBeNull()

    await act(async () => {
      trigger!.click()
    })

    const inspector = container.querySelector<HTMLElement>(
      '[data-testid="overview-hero-detail-inspector"]',
    )
    expect(inspector).not.toBeNull()
    expect(inspector?.hidden).toBe(false)
    expect(inspector?.textContent).toContain('计算总览明细')
    expect(inspector?.textContent).toContain('详细指标明细内容')

    const closeBtn = inspector?.querySelector<HTMLButtonElement>(
      '.soha-split-card-drawer__close-btn',
    )
    expect(closeBtn).not.toBeNull()
    await act(async () => {
      closeBtn!.click()
    })
    expect(useSplitCardDrawerStore.getState().activePortal).toBeNull()
    expect(container.querySelector('[data-testid="overview-hero-detail-inspector"]')).toBeNull()

    await act(async () => {
      trigger!.click()
    })
    expect(useSplitCardDrawerStore.getState().activePortal?.dataTestId).toBe(
      'overview-hero-detail-inspector',
    )

    const unmountBtn = container.querySelector<HTMLButtonElement>('[data-testid="unmount-hero"]')
    await act(async () => {
      unmountBtn!.click()
    })
    expect(useSplitCardDrawerStore.getState().activePortal).toBeNull()
  })
})
