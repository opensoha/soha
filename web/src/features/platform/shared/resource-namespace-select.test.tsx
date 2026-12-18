/** @vitest-environment jsdom */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { I18nProvider } from '@/i18n'
import {
  ALL_NAMESPACES_VALUE,
  MAX_SELECTED_NAMESPACES,
  resolveResourceNamespaces,
  serializeNamespacesQuery,
} from '@/stores/platform-namespace-helpers'
import { usePlatformScopeStore } from '@/stores/platform-scope-store'
import { ResourceNamespaceSelect } from './resource-namespace-select'
import { useResourceNamespaces } from './use-resource-namespaces'

const testState = vi.hoisted(() => ({
  namespaces: [{ name: 'default' }, { name: 'kube-system' }, { name: 'team-a' }],
  renderedProps: null as Record<string, unknown> | null,
  realSelect: false,
}))

vi.mock('@/features/platform/cluster-resources/queries', () => ({
  namespaceQueries: {
    list: ({ clusterId }: { clusterId: string | null }) => ({
      queryKey: ['platform', 'namespaces', clusterId],
      enabled: Boolean(clusterId),
      queryFn: async () => testState.namespaces,
    }),
  },
}))

vi.mock('antd', async () => {
  const actual = await vi.importActual<typeof import('antd')>('antd')
  return {
    ...actual,
    Select: (props: Record<string, unknown>) => {
      if (testState.realSelect) return <actual.Select {...props} />
      testState.renderedProps = props
      const value = (props.value as string[] | undefined) ?? []
      const options = (props.options as Array<{ value: string; label: string }> | undefined) ?? []
      const open = Boolean(props.open)
      const tagRender = props.tagRender as
        | ((tagProps: {
            value: string
            label: string
            closable: boolean
            onClose: () => void
          }) => unknown)
        | undefined
      const optionRender = props.optionRender as
        | ((opt: { value: string; label: string }) => unknown)
        | undefined
      const onSelect = props.onSelect as ((val: string) => void) | undefined
      const onDeselect = props.onDeselect as ((val: string) => void) | undefined
      const onOpenChange = props.onOpenChange as ((nextOpen: boolean) => void) | undefined
      return (
        <div
          data-testid="mock-ns-select"
          data-value={value.join(',')}
          data-allow-clear={String(Boolean(props.allowClear))}
          data-open={String(open)}
          data-variant={String(props.variant ?? '')}
          data-size={String(props.size ?? '')}
        >
          <button
            type="button"
            data-testid="mock-ns-combobox"
            onClick={() => onOpenChange?.(!open)}
          >
            toggle
          </button>
          <div data-testid="mock-ns-tags">
            {value.map((val) => {
              const matched = options.find((opt) => opt.value === val)
              const label = matched?.label ?? val
              return tagRender ? (
                <span key={val}>
                  {
                    tagRender({
                      value: val,
                      label,
                      closable: true,
                      onClose: () => onDeselect?.(val),
                    }) as never
                  }
                </span>
              ) : (
                <span key={val} className="ant-select-selection-item">
                  {label}
                </span>
              )
            })}
          </div>
          {options.map((opt) => (
            <div
              key={opt.value}
              data-option={opt.value}
              onClick={() => {
                if (value.includes(opt.value)) {
                  onDeselect?.(opt.value)
                } else {
                  onSelect?.(opt.value)
                }
              }}
            >
              {optionRender ? (optionRender(opt) as never) : opt.label}
            </div>
          ))}
        </div>
      )
    },
  }
})

let root: Root | null = null
let container: HTMLDivElement | null = null

function Harness({ resourceKey }: { resourceKey: string }) {
  const state = useResourceNamespaces(resourceKey)
  return (
    <div
      data-testid="ns-state"
      data-param={state.namespacesParam ?? ''}
      data-all={String(state.isAll)}
    >
      <ResourceNamespaceSelect
        bare
        clusterId={state.clusterId}
        selectedList={state.selectedList}
        isAll={state.isAll}
        namespaces={state.namespaces}
        namespacesLoading={state.namespacesLoading}
        onChange={state.setSelection}
      />
    </div>
  )
}

async function renderHarness(
  resourceKey: string,
  { entry = '/workloads/deployments', cached = false } = {},
) {
  if (!container) {
    container = document.createElement('div')
    document.body.appendChild(container)
    root = createRoot(container)
  }
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  if (cached)
    queryClient.setQueryData(['platform', 'namespaces', 'cluster-a'], testState.namespaces)
  await act(async () => {
    root!.render(
      <QueryClientProvider client={queryClient}>
        <I18nProvider>
          <MemoryRouter initialEntries={[entry]}>
            <Harness resourceKey={resourceKey} />
          </MemoryRouter>
        </I18nProvider>
      </QueryClientProvider>,
    )
  })
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 10))
  })
  return container
}

describe('platform-scope-store & ResourceNamespaceSelect', () => {
  beforeAll(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  })
  beforeEach(() => {
    testState.namespaces = [{ name: 'default' }, { name: 'kube-system' }, { name: 'team-a' }]
    testState.renderedProps = null
    testState.realSelect = false
    usePlatformScopeStore.setState({
      clusterId: 'cluster-a',
      namespace: null,
      resourceNamespaces: {},
    })
  })

  afterEach(async () => {
    if (root) {
      await act(async () => {
        root!.unmount()
      })
      root = null
    }
    container?.remove()
    container = null
  })

  it('defaults to ["default"], persists independently per cluster+resource, and supports Lens-style single-click vs checkbox multi-select', async () => {
    const el = await renderHarness('workloads:deployments')
    const stateNode = () => el.querySelector('[data-testid="ns-state"]')!
    const selectNode = () => el.querySelector('[data-testid="mock-ns-select"]')!
    const combobox = () => el.querySelector<HTMLButtonElement>('[data-testid="mock-ns-combobox"]')!
    expect(selectNode().getAttribute('data-variant')).toBe('outlined')
    expect(selectNode().getAttribute('data-size')).toBe('middle')
    expect(stateNode().getAttribute('data-param')).toBe('default')
    expect(stateNode().getAttribute('data-all')).toBe('false')

    // Open dropdown and toggle kube-system via checkbox -> multi-select while keeping dropdown open
    await act(async () => {
      combobox().click()
    })
    expect(selectNode().getAttribute('data-open')).toBe('true')
    await act(async () => {
      el.querySelector<HTMLInputElement>(
        '[data-option="kube-system"] input[type="checkbox"]',
      )?.click()
    })
    expect(stateNode().getAttribute('data-param')).toBe('default,kube-system')
    expect(selectNode().getAttribute('data-open')).toBe('true')

    // Different resource in same cluster retains its own default ['default']
    await renderHarness('workloads:pods')
    expect(stateNode().getAttribute('data-param')).toBe('default')

    // Switching clusters keeps independent state and switching back restores ['default', 'kube-system']
    await act(async () => {
      usePlatformScopeStore.getState().setClusterId('cluster-b')
    })
    await renderHarness('workloads:deployments')
    expect(stateNode().getAttribute('data-param')).toBe('default')

    await act(async () => {
      usePlatformScopeStore.getState().setClusterId('cluster-a')
    })
    await renderHarness('workloads:deployments')
    expect(stateNode().getAttribute('data-param')).toBe('default,kube-system')

    // Clicking the row label on team-a switches directly to single namespace and closes dropdown
    await act(async () => {
      el.querySelector<HTMLElement>(
        '[data-option="team-a"] .soha-resource-ns-option__label',
      )?.click()
    })
    expect(stateNode().getAttribute('data-all')).toBe('false')
    expect(stateNode().getAttribute('data-param')).toBe('team-a')
    expect(selectNode().getAttribute('data-open')).toBe('false')

    // Re-open, multi-select default + kube-system via checkboxes, then click row label on already-selected default -> narrows to default and closes
    await act(async () => {
      combobox().click()
    })
    await act(async () => {
      el.querySelector<HTMLInputElement>('[data-option="default"] input[type="checkbox"]')?.click()
      el.querySelector<HTMLInputElement>(
        '[data-option="kube-system"] input[type="checkbox"]',
      )?.click()
    })
    expect(stateNode().getAttribute('data-param')).toBe('team-a,default,kube-system')
    await act(async () => {
      el.querySelector<HTMLElement>(
        '[data-option="default"] .soha-resource-ns-option__label',
      )?.click()
    })
    expect(stateNode().getAttribute('data-param')).toBe('default')
    expect(selectNode().getAttribute('data-open')).toBe('false')

    // Namespace tag renders close button and clicking it removes the last namespace -> falls back to 'all'
    expect(el.querySelectorAll('.soha-resource-ns-tag__close').length).toBe(1)
    await act(async () => {
      el.querySelector<HTMLButtonElement>('.soha-resource-ns-tag__close')?.click()
    })
    expect(stateNode().getAttribute('data-all')).toBe('true')
    expect(stateNode().getAttribute('data-param')).toBe('')
    // All tag renders no close button
    expect(el.querySelector('.soha-resource-ns-tag.is-all')).not.toBeNull()
    expect(el.querySelectorAll('.soha-resource-ns-tag__close').length).toBe(0)

    // Unchecking the last selected namespace via checkbox falls back to 'all'
    await act(async () => {
      combobox().click()
    })
    await act(async () => {
      el.querySelector<HTMLInputElement>('[data-option="team-a"] input[type="checkbox"]')?.click()
    })
    expect(stateNode().getAttribute('data-param')).toBe('team-a')
    await act(async () => {
      el.querySelector<HTMLInputElement>('[data-option="team-a"] input[type="checkbox"]')?.click()
    })
    expect(stateNode().getAttribute('data-all')).toBe('true')

    // Clicking the All row switches to 'all' and closes dropdown
    await act(async () => {
      el.querySelector<HTMLInputElement>('[data-option="team-a"] input[type="checkbox"]')?.click()
    })
    expect(stateNode().getAttribute('data-param')).toBe('team-a')
    await act(async () => {
      el.querySelector<HTMLElement>(
        `[data-option="${ALL_NAMESPACES_VALUE}"] .soha-resource-ns-option__label`,
      )?.click()
    })
    expect(stateNode().getAttribute('data-all')).toBe('true')
    expect(selectNode().getAttribute('data-open')).toBe('false')
  })

  it('falls back to the first readable namespace when default is absent', async () => {
    testState.namespaces = [{ name: 'prod-core' }, { name: 'monitoring' }]
    const el = await renderHarness('workloads:pods')
    const stateNode = el.querySelector('[data-testid="ns-state"]')!
    expect(stateNode.getAttribute('data-param')).toBe('prod-core')
  })

  it('uses the entry namespace with cached inventory and no default namespace', async () => {
    testState.namespaces = [{ name: 'prod-core' }, { name: 'monitoring' }]
    const el = await renderHarness('workloads:pods', {
      entry: '/workloads/pods?namespace=monitoring',
      cached: true,
    })
    expect(el.querySelector('[data-testid="ns-state"]')?.getAttribute('data-param')).toBe(
      'monitoring',
    )
    expect(
      usePlatformScopeStore.getState().resourceNamespaces['cluster-a::workloads:pods'],
    ).toEqual(['monitoring'])
  })

  it('uses Enter to add and remove namespaces while keeping the listbox open', async () => {
    testState.realSelect = true
    const el = await renderHarness('workloads:pods')
    const combobox = el.querySelector<HTMLInputElement>('[role="combobox"]')!
    await act(async () => combobox.focus())
    const search = (value: string) =>
      act(async () => {
        Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(
          combobox,
          value,
        )
        combobox.dispatchEvent(new Event('input', { bubbles: true }))
      })
    const press = (key: string, keyCode: number) =>
      act(async () => {
        const init = { key, keyCode, which: keyCode, bubbles: true }
        combobox.dispatchEvent(new KeyboardEvent('keydown', init))
        combobox.dispatchEvent(new KeyboardEvent('keyup', init))
      })
    await press('ArrowDown', 40)
    expect(combobox.getAttribute('aria-expanded')).toBe('true')
    await search('kube-system')
    await press('Enter', 13)
    const stateNode = el.querySelector('[data-testid="ns-state"]')!
    expect(stateNode.getAttribute('data-param')).toBe('default,kube-system')
    expect(combobox.getAttribute('aria-expanded')).toBe('true')
    await search('kube-system')
    await press('Enter', 13)
    expect(stateNode.getAttribute('data-param')).toBe('default')
  })

  it('caps selection at 32 namespaces', () => {
    expect(ALL_NAMESPACES_VALUE).toBe('__ALL__')
    expect(resolveResourceNamespaces(undefined)).toEqual(['default'])
    expect(resolveResourceNamespaces([])).toBe('all')
    expect(serializeNamespacesQuery('all')).toBeNull()
    expect(serializeNamespacesQuery(['a', 'b', 'a'])).toBe('a,b')

    const overCap = Array.from({ length: MAX_SELECTED_NAMESPACES + 5 }, (_, i) => `ns-${i}`)
    const capped = resolveResourceNamespaces(overCap)
    expect(Array.isArray(capped)).toBe(true)
    expect((capped as string[]).length).toBe(MAX_SELECTED_NAMESPACES)
  })
})
