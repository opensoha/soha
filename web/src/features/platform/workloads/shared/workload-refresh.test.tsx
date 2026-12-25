/** @vitest-environment jsdom */
import { act, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { ResourceAutoRefreshPopover } from '@/features/platform/shared/resource-auto-refresh'
import { WorkloadRefresh, useWorkloadRefresh } from './workload-refresh'

vi.mock('@/i18n', () => ({ useI18n: () => ({ localeCode: 'zh_CN' }) }))
let host: HTMLDivElement
let root: ReturnType<typeof createRoot>
let settings: ReturnType<typeof useWorkloadRefresh>
let query = { isFetching: false, isError: false, isEnabled: true }
const refresh = vi.fn()
function Harness({
  compact = false,
  disabled = false,
  beforeRefresh,
}: {
  compact?: boolean
  disabled?: boolean
  beforeRefresh?: ReactNode
}) {
  settings = useWorkloadRefresh()
  return (
    <WorkloadRefresh
      settings={settings}
      queries={[query]}
      onRefresh={refresh}
      resourceLabel="DaemonSet"
      compact={compact}
      disabled={disabled}
      beforeRefresh={beforeRefresh}
    />
  )
}
beforeAll(() => vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true))
afterEach(async () => {
  await act(async () => root?.unmount())
  host?.remove()
  Object.defineProperty(document, 'hidden', { configurable: true, value: false })
  refresh.mockReset()
})
async function render(fields: Partial<typeof query> = {}) {
  Object.defineProperty(document, 'hidden', { configurable: true, value: false })
  query = { isFetching: false, isError: false, isEnabled: true, ...fields }
  host = document.createElement('div')
  document.body.appendChild(host)
  root = createRoot(host)
  await act(async () => root.render(<Harness />))
  return host.querySelector('[role="switch"]') as HTMLButtonElement
}
function refreshIntervalOption(seconds: number) {
  const items = Array.from(document.querySelectorAll('.soha-auto-refresh-popover label'))
  return items
    .find((item) => item.textContent === `${seconds}s`)
    ?.querySelector<HTMLInputElement>('input[type="radio"]')
}

describe('shared workload refresh', () => {
  it('places status before supplied resource actions in keyboard order and retains both callbacks', async () => {
    await render()
    const scale = vi.fn()
    await act(async () =>
      root.render(<Harness beforeRefresh={<button onClick={scale}>扩缩容</button>} />),
    )
    const buttons = Array.from(host.querySelectorAll('button'))
    expect(buttons[0].getAttribute('role')).toBe('switch')
    expect(buttons[1].textContent).toBe('扩缩容')
    expect(buttons[2].getAttribute('aria-label')).toBe('刷新 DaemonSet')
    await act(async () => buttons[1].click())
    await act(async () => buttons[2].click())
    expect(scale).toHaveBeenCalledOnce()
    expect(refresh).toHaveBeenCalledOnce()
  })
  it('keeps collection actions compact and disables controls without a readable scope', async () => {
    await render({ isEnabled: false })
    await act(async () => root.render(<Harness compact />))
    const toggle = host.querySelector<HTMLButtonElement>('.soha-auto-refresh-trigger')!
    const manual = host.querySelector<HTMLButtonElement>('[aria-label="刷新 DaemonSet"]')!
    expect(toggle.disabled).toBe(true)
    expect(manual.disabled).toBe(true)
    expect(manual.textContent).toBe('')
    expect(toggle.dataset.refreshState).toBe('paused')
    expect(host.querySelector('.soha-workload-refresh')?.classList.contains('is-compact')).toBe(
      true,
    )
    await act(async () => manual.click())
    expect(refresh).not.toHaveBeenCalled()
  })
  it('applies the settings popover interval and switch to the compact list cadence', async () => {
    await render()
    await act(async () => root.render(<Harness compact />))
    const trigger = host.querySelector<HTMLButtonElement>('.soha-auto-refresh-trigger')!
    expect(trigger.getAttribute('aria-label')).toBe('自动刷新设置：每 15 秒自动刷新')
    expect(host.querySelector('[role="switch"]')).toBeNull()
    await act(async () => trigger.click())
    expect(trigger.getAttribute('aria-expanded')).toBe('true')
    const option = (seconds: number) => refreshIntervalOption(seconds)!
    const toggle = document.querySelector<HTMLButtonElement>(
      '.soha-auto-refresh-popover [role="switch"]',
    )!
    await act(async () => option(5).click())
    expect(settings.interval({ state: { status: 'success' } })).toBe(5_000)
    await act(async () => option(30).click())
    expect(settings.interval({ state: { status: 'success' } })).toBe(30_000)
    expect(settings.interval({ state: { status: 'error' } })).toBe(false)
    await act(async () => toggle.click())
    expect(trigger.dataset.refreshState).toBe('paused')
    expect(option(30).disabled).toBe(true)
    expect(settings.interval({ state: { status: 'success' } })).toBe(false)
    await act(async () => toggle.click())
    expect(settings.interval({ state: { status: 'success' } })).toBe(30_000)
    await act(async () => {
      Object.defineProperty(document, 'hidden', { configurable: true, value: true })
      document.dispatchEvent(new Event('visibilitychange'))
    })
    expect(trigger.getAttribute('aria-label')).toContain('页面在后台')
    expect(settings.interval({ state: { status: 'success' } })).toBe(false)
    await act(async () =>
      toggle.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true })),
    )
    expect(trigger.getAttribute('aria-expanded')).toBe('false')
    expect(document.activeElement).toBe(trigger)
  })
  it('keeps the live stream indicator distinct from polling and locks its unused settings', async () => {
    await render()
    await act(async () =>
      root.render(
        <ResourceAutoRefreshPopover
          enabled={false}
          intervalSeconds={15}
          localeCode="zh_CN"
          onEnabledChange={vi.fn()}
          onIntervalChange={vi.fn()}
          streamStatus="live"
          paused
        />,
      ),
    )
    const trigger = host.querySelector<HTMLButtonElement>('.soha-auto-refresh-trigger')!
    expect(trigger.getAttribute('aria-label')).toContain('实时流已连接')
    expect(trigger.getAttribute('aria-label')).not.toContain('每 15 秒')
    expect(trigger.dataset.refreshState).toBe('live')
    await act(async () => trigger.click())
    expect(
      document.querySelector<HTMLButtonElement>('.soha-auto-refresh-popover [role="switch"]')
        ?.disabled,
    ).toBe(true)
    expect(refreshIntervalOption(15)?.disabled).toBe(true)
  })
  it.each([
    [{}, 'live', 'success'],
    [{ isFetching: true }, 'refreshing', 'warning'],
    [{ isError: true }, 'failed', 'error'],
    [{ isFetching: true, isError: true }, 'refreshing', 'warning'],
    [{ isEnabled: false, isError: true }, 'paused', 'default'],
  ] as const)('shows query-backed state %s', async (fields, state, color) => {
    const toggle = await render(fields)
    expect(toggle.dataset.refreshState).toBe(state)
    expect(host.querySelector(`.ant-badge-status-${color}`)).not.toBeNull()
    expect(toggle.getAttribute('aria-label')).toContain('自动刷新')
    const manual = host.querySelector('[aria-label="刷新 DaemonSet"]') as HTMLButtonElement
    expect(manual.classList.contains('ant-btn-loading')).toBe(Boolean(query.isFetching))
    await act(async () => manual.click())
    expect(refresh).toHaveBeenCalledTimes(query.isFetching ? 0 : 1)
  })
  it('starts a real 15 second cadence and stops that query after errors', async () => {
    await render()
    expect(settings.interval({ state: { status: 'success' } })).toBe(15_000)
    expect(settings.interval({ state: { status: 'error' } })).toBe(false)
  })
  it('lets keyboard-compatible button activation pause and resume auto refresh', async () => {
    const toggle = await render()
    await act(async () => toggle.click())
    expect(toggle.getAttribute('aria-checked')).toBe('false')
    expect(toggle.dataset.refreshState).toBe('paused')
    expect(settings.interval({ state: { status: 'success' } })).toBe(false)
    await act(async () => toggle.click())
    expect(toggle.getAttribute('aria-checked')).toBe('true')
    expect(settings.interval({ state: { status: 'success' } })).toBe(15_000)
  })
  it('pauses in background pages and resumes when visible', async () => {
    const toggle = await render()
    await act(async () => {
      Object.defineProperty(document, 'hidden', { configurable: true, value: true })
      document.dispatchEvent(new Event('visibilitychange'))
    })
    expect(toggle.dataset.refreshState).toBe('paused')
    expect(settings.interval({ state: { status: 'success' } })).toBe(false)
    await act(async () => {
      Object.defineProperty(document, 'hidden', { configurable: true, value: false })
      document.dispatchEvent(new Event('visibilitychange'))
    })
    expect(toggle.dataset.refreshState).toBe('live')
    expect(settings.interval({ state: { status: 'success' } })).toBe(15_000)
  })
  it('keeps failed data red when automatic refresh is switched off and retains manual retry', async () => {
    const toggle = await render({ isError: true })
    await act(async () => toggle.click())
    expect(toggle.dataset.refreshState).toBe('failed')
    await act(async () =>
      (host.querySelector('[aria-label="刷新 DaemonSet"]') as HTMLButtonElement).click(),
    )
    expect(refresh).toHaveBeenCalledOnce()
  })
})
