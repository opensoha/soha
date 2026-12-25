/** @vitest-environment jsdom */

import { act } from 'react'
import { App as AntdApp, Button } from 'antd'
import { createRoot } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { SplitCardDrawerHost } from '@/components/split-card-drawer'
import { usePlatformSplitDetailStore } from '@/stores/platform-split-detail-store'
import { usePlatformScopeStore } from '@/stores/platform-scope-store'
import { DeliveryTable } from '../delivery-table'
import { DeliveryFormInspector } from './delivery-form-inspector'
import { DeliverySplitLink } from './delivery-split-link'

const roots: Array<ReturnType<typeof createRoot>> = []

beforeAll(() => {
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
  Object.defineProperty(window, 'matchMedia', {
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
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
})

beforeEach(() => {
  usePlatformSplitDetailStore.getState().clear()
  usePlatformScopeStore.setState({ clusterId: 'cluster-prod' })
})

afterEach(async () => {
  await act(async () => {
    roots.splice(0).forEach((root) => root.unmount())
  })
  document.body.innerHTML = ''
})

async function renderNode(node: React.ReactNode, initialEntry = '/delivery/batches') {
  const container = document.createElement('div')
  document.body.appendChild(container)
  const root = createRoot(container)
  roots.push(root)
  await act(async () => {
    root.render(
      <AntdApp>
        <MemoryRouter initialEntries={[initialEntry]}>
          <SplitCardDrawerHost />
          {node}
        </MemoryRouter>
      </AntdApp>,
    )
    await new Promise((resolve) => setTimeout(resolve, 20))
  })
  return container
}

describe('Delivery shared B3 foundation', () => {
  it('DeliverySplitLink arms delivery split detail without K8s clusterId', async () => {
    const container = await renderNode(
      <DeliverySplitLink to="/delivery/batches/b-1" label="Batch 1" />,
      '/delivery/batches',
    )
    const link = container.querySelector('a')!
    await act(async () => {
      link.click()
    })
    const state = usePlatformSplitDetailStore.getState()
    expect(state.armedTarget).toBe('/delivery/batches/b-1')
    expect(state.armedDomain).toBe('delivery')
    expect(state.armedClusterId).toBeNull()
  })

  it('DeliveryFormInspector guards dirty close and renders submit footer', async () => {
    const onClose = vi.fn()
    const onSubmit = vi.fn()
    await renderNode(
      <DeliveryFormInspector
        open
        dirty
        title="新建测试资源"
        submitLabel="提交"
        onSubmit={onSubmit}
        onClose={onClose}
      >
        <div>表单主体</div>
      </DeliveryFormInspector>,
    )
    const submitBtn = Array.from(document.querySelectorAll('button')).find((b) =>
      b.textContent?.replace(/\s+/g, '').includes('提交'),
    )!
    await act(async () => {
      submitBtn.click()
    })
    expect(onSubmit).toHaveBeenCalledTimes(1)

    const cancelBtn = Array.from(document.querySelectorAll('button')).find((b) =>
      b.textContent?.replace(/\s+/g, '').includes('取消'),
    )!
    await act(async () => {
      cancelBtn.click()
    })
    expect(onClose).not.toHaveBeenCalled()
    expect(document.body.textContent).toContain('放弃未保存的修改？')
  })

  it('DeliveryTable renders single-row toolbar with summary and primary action', async () => {
    const container = await renderNode(
      <DeliveryTable
        rowKey="id"
        dataSource={[{ id: '1', name: 'beta' }, { id: '2', name: 'alpha' }]}
        columns={[{ title: '名称', dataIndex: 'name' }]}
        toolbar={
          <WorkbenchListToolbar
            inline
            search={{ value: '', onChange: () => {}, placeholder: '搜索资源' }}
          />
        }
        toolbarSummary="共 2 项"
        primaryActions={<Button type="primary">新建</Button>}
        onRefresh={() => {}}
      />,
    )
    expect(container.querySelector('.soha-workbench-toolbar.is-inline')).not.toBeNull()
    expect(container.textContent).toContain('共 2 项')
    expect(container.textContent?.replace(/\s+/g, '')).toContain('新建')
    // localSorting defaults to true, so Antd adds column sorter trigger automatically.
    expect(container.querySelector('.ant-table-column-sorters')).not.toBeNull()
  })
})
