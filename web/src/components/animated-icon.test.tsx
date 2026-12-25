/** @vitest-environment jsdom */

import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { AnimatedIcon, type AnimatedIconName } from './animated-icon'

const roots: Array<ReturnType<typeof createRoot>> = []

beforeAll(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
})

afterEach(async () => {
  await act(async () => {
    roots.splice(0).forEach((root) => root.unmount())
  })
  document.body.innerHTML = ''
})

describe('AnimatedIcon', () => {
  it('renders representative delivery and Kubernetes icons with matching data-icon and aria-hidden', async () => {
    const names: AnimatedIconName[] = [
      'plus',
      'refresh-cw',
      'trash-2',
      'pencil',
      'star-filled',
      'loader',
      'arrow-right',
      'rocket',
      'file-pen',
      'pause',
      'pause-circle',
      'eraser',
      'calendar-clock',
      'check-circle-filled',
      'panel-bottom',
      'flame',
      'hard-drive',
      'crosshair',
      'eye-off',
      'cloud-download',
      'area-chart',
      'cloud',
      'cloud-sync',
      'unlink',
      'file',
      'file-search',
      'folder',
      'power',
      'zap',
      'chevron-left',
      'filter',
      'line-chart',
      'share-2',
      'plug',
      'file-check',
      'user-cog',
      'lightbulb',
      'thumbs-up',
      'thumbs-down',
      'heart',
      'heart-filled',
      'highlighter',
      'list-ordered',
      'smile',
      'radar',
      'bug',
      'grid-2x2-plus',
      'pin',
      'box',
      'database',
      'workflow',
      'repeat',
      'chart-pie',
      'shield-alert',
      'arrow-right-to-line',
      'door-open',
      'route',
      'file-box',
      'package',
    ]
    const container = document.createElement('div')
    document.body.appendChild(container)
    const root = createRoot(container)
    roots.push(root)

    await act(async () => {
      root.render(
        <div>
          {names.map((name) => (
            <AnimatedIcon key={name} name={name} />
          ))}
        </div>,
      )
    })

    for (const name of names) {
      const el = container.querySelector(`[data-icon="${name}"]`)
      expect(el).not.toBeNull()
      expect(el?.getAttribute('aria-hidden')).toBe('true')
      expect(el?.querySelector('svg')).not.toBeNull()
    }
  })

  it('forwards spin (.anticon-spin) and inline style props', async () => {
    const container = document.createElement('div')
    document.body.appendChild(container)
    const root = createRoot(container)
    roots.push(root)

    await act(async () => {
      root.render(<AnimatedIcon name="loader" spin style={{ marginRight: 8 }} />)
    })

    const el = container.querySelector('[data-icon="loader"]') as HTMLElement | null
    expect(el).not.toBeNull()
    expect(el?.querySelector('.anticon-spin')).not.toBeNull()
    expect(el?.style.marginRight).toBe('8px')
  })
})
