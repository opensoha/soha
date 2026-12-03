/** @vitest-environment jsdom */

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { ApiError } from '@/services/api-error'
import { useAuthStore } from '@/stores/auth-store'
import ComparisonPanel from './panel'

const get = vi.hoisted(() => vi.fn())
vi.mock('@/services/api-client', () => ({ api: { get } }))
vi.mock('@/i18n', () => ({ useI18n: () => ({ localeCode: 'en_US' }) }))
vi.mock('@/components/request-feedback', () => ({
  ReadFeedback: ({ query, label }: { query: { error?: ApiError }; label: string }) =>
    query.error ? (
      <span>
        {label}: {query.error.message}
      </span>
    ) : null,
}))
vi.mock('@/components/k8s-yaml-editor', () => ({
  K8sYamlEditor: ({ original, value }: { original: string; value: string }) => (
    <div data-testid="compare">
      <pre>{original}</pre>
      <pre>{value}</pre>
    </div>
  ),
}))

type FieldProps = {
  'aria-label': string
  value?: string
  options: { value: string; label: string; disabled?: boolean }[]
  onChange: (value: string) => void
  onBlur?: () => void
  disabled?: boolean
}
vi.mock('antd', () => ({
  Select: ({ value, options, onChange, disabled, ...props }: FieldProps) => (
    <select
      aria-label={props['aria-label']}
      value={value ?? ''}
      onChange={(event) => onChange(event.target.value)}
      disabled={disabled}
    >
      {!options.some((option) => option.value === '') ? <option value="">Select</option> : null}
      {options.map((item) => (
        <option key={item.value} value={item.value} disabled={item.disabled}>
          {item.label}
        </option>
      ))}
    </select>
  ),
  AutoComplete: ({ value, onChange, onBlur, disabled, ...props }: FieldProps) => (
    <input
      aria-label={props['aria-label']}
      value={value}
      onChange={(event) => onChange(event.target.value)}
      onBlur={onBlur}
      disabled={disabled}
    />
  ),
  Button: (props: {
    children: ReactNode
    htmlType: 'submit'
    disabled?: boolean
    loading?: boolean
  }) => (
    <button type={props.htmlType} disabled={props.disabled || props.loading}>
      {props.children}
    </button>
  ),
  Spin: () => <span>Loading</span>,
  Typography: { Text: ({ children }: { children: ReactNode }) => <span>{children}</span> },
}))

let client: QueryClient
let container: HTMLDivElement
let root: ReturnType<typeof createRoot>

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  useAuthStore.setState({ accessToken: 'session' })
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  container = document.createElement('div')
  document.body.append(container)
  root = createRoot(container)
})

afterEach(async () => {
  await act(async () => root.unmount())
  client.clear()
  container.remove()
  useAuthStore.setState({ accessToken: null })
  get.mockReset()
  vi.unstubAllGlobals()
})

async function waitFor(assertion: () => void) {
  await vi.waitFor(async () => {
    await act(async () => {})
    assertion()
  })
}

function field(label: string) {
  return container.querySelector<HTMLInputElement | HTMLSelectElement>(`[aria-label="${label}"]`)!
}

async function setValue(label: string, next: string) {
  const input = field(label)
  await act(async () => {
    Object.getOwnPropertyDescriptor(Object.getPrototypeOf(input), 'value')!.set!.call(input, next)
    input.dispatchEvent(
      new Event(input instanceof HTMLSelectElement ? 'change' : 'input', { bubbles: true }),
    )
  })
}

async function reload(side: string) {
  const form = container.querySelector(`section[aria-label="${side}"] form`)!
  await act(async () =>
    form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })),
  )
}

it('preserves the editor on same-target refresh and clears it on denial or a scope change', async () => {
  let stagingAllowed = true
  let stagingReplicas = 1
  let holdStaging = false
  let finishStagingRead!: () => void
  const stagingPending = new Promise<void>((resolve) => {
    finishStagingRead = resolve
  })
  get.mockImplementation(async (path: string) => {
    if (path === '/access/permission-snapshot') {
      return {
        data: {
          permissionKeys: ['platform.deployment.view'],
          visibleMenuIds: [],
          visibleMenus: [],
        },
      }
    }
    if (path === '/clusters') {
      return {
        data: [
          { id: 'production', name: 'Production', environment: 'prod' },
          { id: 'staging', name: 'Staging', environment: 'staging' },
        ],
      }
    }
    if (path.includes('/yaml?')) {
      const production = path.includes('/production/')
      if (!production) {
        if (holdStaging) await stagingPending
        if (!stagingAllowed) throw new ApiError(403, 'Access denied')
      }
      return {
        data: {
          kind: 'Deployment',
          name: 'app',
          namespace: production ? 'apps' : 'qa',
          content: `kind: Deployment\nmetadata: { name: app, namespace: ${production ? 'apps' : 'qa'}, uid: ${production ? 'prod-id' : 'stage-id'} }\nspec: { replicas: ${production ? 3 : stagingReplicas} }`,
        },
      }
    }
    return { data: [] }
  })

  await act(async () =>
    root.render(
      <QueryClientProvider client={client}>
        <ComparisonPanel
          initialKind="deployments"
          initialTarget={{ clusterId: 'production', namespace: 'apps', name: 'app' }}
        />
      </QueryClientProvider>,
    ),
  )
  await waitFor(() => expect(container.textContent).toContain('UID prod-id'))
  expect(field('Left · Environment').value).toBe('prod')
  expect(field('Right · Cluster').value).toBe('')
  await setValue('Right · Environment', 'staging')
  await setValue('Right · Cluster', 'staging')
  await setValue('Right · Namespace', 'qa')
  await setValue('Right · Resource name', 'app')
  await reload('Right')
  const compare = () => container.querySelector('[data-testid="compare"]')
  await waitFor(() => expect(compare()?.textContent).toContain('replicas: 1'))
  expect(compare()?.textContent).toContain('replicas: 3')
  const editor = compare()
  const manifestQueries = { queryKey: ['resource-comparison', 'manifest'], type: 'active' } as const
  const reloadButton = () =>
    container.querySelector<HTMLButtonElement>('section[aria-label="Right"] button')

  holdStaging = true
  let refresh = Promise.resolve()
  await act(async () => {
    refresh = client.refetchQueries(manifestQueries)
  })
  await waitFor(() => expect(reloadButton()?.disabled).toBe(true))
  expect(compare()).toBe(editor)
  await act(async () => {
    finishStagingRead()
    await refresh
  })
  await waitFor(() => expect(reloadButton()?.disabled).toBe(false))
  expect(compare()).toBe(editor)
  expect(compare()?.textContent).toContain('replicas: 1')

  stagingReplicas = 2
  await reload('Right')
  await waitFor(() => expect(compare()?.textContent).toContain('replicas: 2'))
  expect(compare()).toBe(editor)

  stagingReplicas = 3
  await reload('Right')
  await waitFor(() => expect(container.textContent).toContain('No semantic differences'))
  expect(compare()).toBeNull()

  stagingReplicas = 1
  await reload('Right')
  await waitFor(() => expect(compare()?.textContent).toContain('replicas: 1'))

  stagingAllowed = false
  await act(async () => client.refetchQueries(manifestQueries))
  await waitFor(() => expect(container.textContent).toContain('Right: Access denied'))
  expect(compare()).toBeNull()
  expect(container.textContent).not.toContain('UID stage-id')
  expect(container.textContent).toContain('UID prod-id')

  stagingAllowed = true
  await reload('Right')
  await waitFor(() => expect(compare()).not.toBeNull())
  await setValue('Right · Environment', '')
  expect(compare()).toBeNull()
  expect(container.textContent).not.toContain('UID stage-id')
  expect(field('Left · Cluster').value).toBe('production')
  expect(field('Right · Cluster').value).toBe('')
})
