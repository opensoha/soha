/** @vitest-environment jsdom */
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { Form } from 'antd'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { FloorPolicyFields } from './floor-policy'

const mounted: Array<{ root: ReturnType<typeof createRoot>; container: HTMLDivElement }> = []

function Harness() {
  const [form] = Form.useForm()
  return (
    <Form form={form} initialValues={{ requireSignedBundle: true }}>
      <FloorPolicyFields scope="platform_environment" />
    </Form>
  )
}

describe('FloorPolicyFields signed bundle gate', () => {
  afterEach(async () => {
    for (const item of mounted.splice(0)) {
      await act(async () => item.root.unmount())
      item.container.remove()
    }
  })

  it('allows configuring real Ed25519 bundle verification', async () => {
    ;(globalThis as Record<string, unknown>).IS_REACT_ACT_ENVIRONMENT = true
    window.matchMedia = vi.fn().mockReturnValue({
      matches: false,
      media: '',
      onchange: null,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      dispatchEvent: vi.fn(),
    })
    const container = document.createElement('div')
    document.body.append(container)
    const root = createRoot(container)
    mounted.push({ root, container })
    await act(async () => root.render(<Harness />))

    expect(container.textContent).toContain('已登记的 Ed25519 可信公钥')
    expect(container.textContent).toContain('未签名、未知密钥或验签失败都会阻止晋级')
    const switchElement = container.querySelector<HTMLButtonElement>('.ant-switch')
    expect(switchElement).not.toBeNull()
    expect(switchElement?.disabled).toBe(false)
  })
})
