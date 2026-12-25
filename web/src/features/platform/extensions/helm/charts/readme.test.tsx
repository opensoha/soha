/** @vitest-environment jsdom */

import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { I18nProvider } from '@/i18n'
import { usePreferencesStore } from '@/stores/preferences-store'
import { ChartReadme } from './readme'

let container: HTMLDivElement
let root: ReturnType<typeof createRoot>

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  usePreferencesStore.setState({ localeCode: 'zh_CN', themeMode: 'light' })
  container = document.createElement('div')
  document.body.appendChild(container)
  root = createRoot(container)
})

afterEach(() => {
  act(() => root.unmount())
  container.remove()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  usePreferencesStore.setState({ localeCode: 'zh_CN', themeMode: 'light' })
})

function renderReadme(value?: string) {
  act(() => {
    root.render(
      <I18nProvider>
        <ChartReadme value={value} />
      </I18nProvider>,
    )
  })
}

describe('ChartReadme', () => {
  it('renders localized empty state when README is missing or whitespace', () => {
    renderReadme(undefined)
    expect(container.textContent).toBe('此版本未提供 README')
    expect(container.querySelector('.soha-helm-chart-readme')).toBeNull()

    usePreferencesStore.setState({ localeCode: 'en_US' })
    renderReadme('   \n  ')
    expect(container.textContent).toBe('No README provided for this version')
  })

  it('renders markdown structures with localized ChatHostProvider strings and escapes raw HTML', () => {
    const markdown = [
      '# Chart Title',
      '',
      'Use `helm upgrade` with **care**.',
      '',
      '```yaml',
      'replicaCount: 2',
      '```',
      '',
      '- item one',
      '- item two',
      '',
      '| Key | Default |',
      '| --- | --- |',
      '| port | 8080 |',
      '',
      '<script>alert(1)</script>',
    ].join('\n')

    renderReadme(markdown)

    expect(container.querySelector('.soha-helm-chart-readme')).not.toBeNull()
    expect(container.querySelector('.soha-chat-root')).toBeNull()
    expect(container.querySelector('h1')?.textContent).toBe('Chart Title')
    expect(container.querySelector('.md-inline-code')?.textContent).toBe('helm upgrade')
    expect(container.querySelector('table.md-table')).not.toBeNull()
    expect(container.querySelectorAll('ul.md-list li')).toHaveLength(2)
    expect(container.querySelector('script')).toBeNull()
    expect(container.textContent).toContain('<script>alert(1)</script>')
    expect(container.querySelector('button.md-code-copy')?.textContent).toContain('复制')

    usePreferencesStore.setState({ localeCode: 'en_US' })
    renderReadme(markdown)
    expect(container.querySelector('button.md-code-copy')?.textContent).toContain('Copy')
  })

  it('opens only http/https URLs without credentials and keeps images as safe text', () => {
    const openSpy = vi.fn()
    vi.stubGlobal('open', openSpy)

    const markdown = [
      '[Valid HTTPS](https://charts.example.com/docs)',
      '[Mailto Link](mailto:admin@example.com)',
      '[Credential URL](https://user:pass@example.com/private)',
      '[JS Link](javascript:alert(1))',
      '![Architecture](https://charts.example.com/arch.png)',
    ].join('\n\n')

    renderReadme(markdown)

    expect(container.querySelector('img')).toBeNull()
    expect(container.querySelector('.md-image-alt')?.textContent).toContain('Architecture')

    const validBtn = container.querySelector<HTMLButtonElement>(
      'button.md-link[data-href="https://charts.example.com/docs"]',
    )
    expect(validBtn).not.toBeNull()
    act(() => {
      validBtn!.click()
    })
    expect(openSpy).toHaveBeenCalledTimes(1)
    expect(openSpy).toHaveBeenCalledWith(
      'https://charts.example.com/docs',
      '_blank',
      'noopener,noreferrer',
    )

    openSpy.mockClear()
    const mailtoBtn = Array.from(
      container.querySelectorAll<HTMLButtonElement>('button.md-link'),
    ).find((btn) => btn.textContent === 'Mailto Link')
    expect(mailtoBtn).not.toBeNull()
    act(() => {
      mailtoBtn!.click()
    })
    expect(openSpy).not.toHaveBeenCalled()

    expect(container.querySelector('button.md-link[data-href*="user:pass"]')).toBeNull()
    expect(container.querySelector('button.md-link[data-href*="javascript"]')).toBeNull()
  })
})
