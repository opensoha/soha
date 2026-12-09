/** @vitest-environment jsdom */
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { App, Form } from 'antd'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { BuildSourceFields } from './build-source-fields'

const mounted: Array<{ root: ReturnType<typeof createRoot>; container: HTMLDivElement }> = []

function Harness() {
  const [form] = Form.useForm()
  return (
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <App>
        <Form
          form={form}
          initialValues={{
            name: 'package-source',
            type: 'repo_dockerfile',
            enabled: true,
            isDefault: false,
            config: { repositoryBindings: [] },
          }}
        >
          <BuildSourceFields form={form} repositories={[]} section="build" />
        </Form>
      </App>
    </QueryClientProvider>
  )
}

async function render() {
  ;(globalThis as Record<string, unknown>).IS_REACT_ACT_ENVIRONMENT = true
  const getComputedStyle = window.getComputedStyle.bind(window)
  vi.spyOn(window, 'getComputedStyle').mockImplementation((target: Element) =>
    getComputedStyle(target),
  )
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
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
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 20))
  })
  return container
}

async function clickText(container: HTMLElement, text: string) {
  const target = Array.from(container.querySelectorAll<HTMLElement>('*')).find(
    (element) => element.children.length === 0 && element.textContent?.trim() === text,
  )
  if (!target) throw new Error(`text ${text} not found`)
  await act(async () => target.click())
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 20))
  })
}

describe('BuildSourceFields artifact output kind', () => {
  beforeEach(() => vi.clearAllMocks())

  afterEach(async () => {
    for (const item of mounted.splice(0)) {
      await act(async () => item.root.unmount())
      item.container.remove()
    }
    vi.restoreAllMocks()
  })

  it('defaults to OCI and reveals non-container output controls when selected', async () => {
    const container = await render()
    expect(container.textContent).toContain('输出产物类型')
    expect(container.textContent).toContain('产物镜像')
    expect(container.textContent).toContain('Dockerfile')

    await clickText(container, '通用文件包')

    expect(container.textContent).toContain('非容器制品输出配置')
    expect(container.textContent).toContain('留空使用平台默认对象存储')
    expect(container.textContent).toContain(
      '签名密钥只会签发给管理员登记且允许 SecretLease 的可信 Runner',
    )
    expect(container.textContent).toContain('非容器构建命令')
    expect(container.textContent).not.toContain('产物镜像')
    expect(container.textContent).not.toContain('Buildpacks 自动构建')
    expect(container.textContent).toContain('如 dist/*.apk, dist/app-linux-amd64.tar.gz')
  })
})
