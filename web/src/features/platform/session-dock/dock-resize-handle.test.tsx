// @vitest-environment jsdom

import { act, type ComponentProps } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { DockResizeHandle } from './dock-resize-handle'

const roots: Root[] = []

beforeAll(() => vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true))
afterAll(() => vi.unstubAllGlobals())
afterEach(() => {
  act(() => roots.splice(0).forEach((root) => root.unmount()))
  document.body.replaceChildren()
})

function renderHandle(overrides: Partial<ComponentProps<typeof DockResizeHandle>> = {}) {
  const container = document.createElement('div')
  document.body.append(container)
  const root = createRoot(container)
  roots.push(root)
  const onPreview = vi.fn()
  const onCommit = vi.fn()
  const props = {
    axis: 'x',
    direction: -1,
    label: 'Resize',
    value: 350,
    min: 300,
    max: 500,
    controls: 'dock',
    edge: 'left',
    onPreview,
    onCommit,
    ...overrides,
  } satisfies ComponentProps<typeof DockResizeHandle>
  const render = (nextProps?: Partial<ComponentProps<typeof DockResizeHandle>>) =>
    act(() => root.render(<DockResizeHandle {...props} {...nextProps} />))
  render()
  return { handle: container.querySelector('[role="separator"]')!, onPreview, onCommit, render }
}

function pointer(target: EventTarget, type: string, x: number, y = 0, pointerId = 1) {
  const event = new MouseEvent(type, { bubbles: true, cancelable: true, clientX: x, clientY: y })
  Object.defineProperty(event, 'pointerId', { value: pointerId })
  target.dispatchEvent(event)
}

function frame() {
  return new Promise(requestAnimationFrame)
}

describe('DockResizeHandle', () => {
  it('coalesces drag previews and commits the last size after callback changes', async () => {
    const { handle, onPreview, onCommit, render } = renderHandle()
    pointer(handle, 'pointerdown', 410)
    pointer(window, 'pointermove', 390)
    pointer(window, 'pointermove', 370)
    expect(onPreview).not.toHaveBeenCalled()
    await frame()
    expect(onPreview.mock.calls).toEqual([[390]])
    expect(handle.getAttribute('aria-valuenow')).toBe('390')

    const nextPreview = vi.fn()
    const nextCommit = vi.fn()
    render({ onPreview: nextPreview, onCommit: nextCommit })
    pointer(window, 'pointermove', 0, 0, 2)
    pointer(window, 'pointermove', 385)
    pointer(window, 'pointerup', 385)
    await frame()
    expect(onCommit).not.toHaveBeenCalled()
    expect(nextPreview.mock.calls).toEqual([[null]])
    expect(nextCommit.mock.calls).toEqual([[375]])
  })

  it('restores previews on lost capture and changing orientation', async () => {
    const { handle, onPreview, onCommit, render } = renderHandle()
    const move = async () => {
      pointer(handle, 'pointerdown', 410)
      pointer(window, 'pointermove', 390)
      await frame()
      expect(onPreview).toHaveBeenLastCalledWith(370)
    }

    await move()
    pointer(handle, 'lostpointercapture', 390)
    expect(onPreview).toHaveBeenLastCalledWith(null)
    expect(handle.getAttribute('aria-valuenow')).toBe('350')
    await move()
    render({ axis: 'y', edge: 'top' })
    expect(onPreview).toHaveBeenLastCalledWith(null)
    expect(handle.getAttribute('aria-orientation')).toBe('horizontal')
    pointer(window, 'pointerup', 390)
    expect(onCommit).not.toHaveBeenCalled()
  })

  it('supports arrow keys and bounds for an internal divider', async () => {
    const { handle, onCommit, onPreview } = renderHandle({
      axis: 'y',
      direction: 1,
      edge: 'bottom',
    })
    for (const key of ['ArrowUp', 'ArrowDown', 'Home', 'End', 'ArrowLeft']) {
      handle.dispatchEvent(new KeyboardEvent('keydown', { bubbles: true, key }))
    }
    expect(onCommit.mock.calls).toEqual([[318], [382], [300], [500]])
    pointer(handle, 'pointerdown', 0, 300)
    pointer(window, 'pointermove', 0, 330)
    await frame()
    expect(onPreview.mock.calls).toEqual([[380]])
    pointer(window, 'pointercancel', 0, 330)
    expect(onPreview).toHaveBeenLastCalledWith(null)
  })

  it('clears pending previews when the handle is removed', async () => {
    const { handle, onPreview, onCommit } = renderHandle()
    pointer(handle, 'pointerdown', 410)
    pointer(window, 'pointermove', 390)
    await frame()
    pointer(window, 'pointermove', 370)
    act(() => roots.pop()!.unmount())
    pointer(window, 'pointerup', 370)
    await frame()
    expect(onPreview.mock.calls).toEqual([[370], [null]])
    expect(onCommit).not.toHaveBeenCalled()
  })
})
