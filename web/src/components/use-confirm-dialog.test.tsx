/** @vitest-environment jsdom */

import { act } from 'react'
import { App } from 'antd'
import { createRoot } from 'react-dom/client'
import { afterEach, describe, expect, it } from 'vitest'
import { confirmModal, useConfirmDialog } from './use-confirm-dialog'

const roots: Array<ReturnType<typeof createRoot>> = []
const containers: HTMLDivElement[] = []

afterEach(() => {
  for (const root of roots.splice(0)) {
    act(() => root.unmount())
  }
  for (const el of containers.splice(0)) {
    el.remove()
  }
  document.body.innerHTML = ''
})

describe('useConfirmDialog', () => {
  it('resolves true on OK and false on Cancel inside Ant Design App context', async () => {
    const outcomes: boolean[] = []

    function Probe() {
      const confirm = useConfirmDialog()
      return (
        <button
          type="button"
          id="open-confirm"
          onClick={() => {
            void confirm({
              title: '放弃未保存更改？',
              content: '此操作不可撤销。',
              danger: true,
            }).then((ok) => outcomes.push(ok))
          }}
        >
          Trigger
        </button>
      )
    }

    const container = document.createElement('div')
    document.body.appendChild(container)
    containers.push(container)
    const root = createRoot(container)
    roots.push(root)

    await act(async () => {
      root.render(
        <App>
          <Probe />
        </App>,
      )
    })

    await act(async () => {
      container.querySelector<HTMLButtonElement>('#open-confirm')!.click()
    })
    expect(document.body.textContent).toContain('放弃未保存更改？')

    await act(async () => {
      const cancelBtn = document.querySelector<HTMLButtonElement>(
        '.ant-modal-confirm-btns .ant-btn:not(.ant-btn-primary):not(.ant-btn-dangerous)',
      )!
      cancelBtn.click()
    })
    expect(outcomes).toEqual([false])

    await act(async () => {
      container.querySelector<HTMLButtonElement>('#open-confirm')!.click()
    })
    await act(async () => {
      const okBtn = document.querySelector<HTMLButtonElement>(
        '.ant-modal-confirm-btns .ant-btn-dangerous, .ant-modal-confirm-btns .ant-btn-primary',
      )!
      okBtn.click()
    })
    expect(outcomes).toEqual([false, true])

    // Programmatic teardown (Modal.destroyAll) invokes afterClose without onCancel
    let capturedAfterClose: (() => void) | undefined
    const destroyPromise = confirmModal(
      {
        confirm: (cfg) => {
          capturedAfterClose = cfg.afterClose
          return { destroy: () => {}, update: () => {} }
        },
      },
      '销毁测试',
    )
    capturedAfterClose?.()
    expect(await destroyPromise).toBe(false)
  })
})
