/** @vitest-environment jsdom */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App } from 'antd'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { parse } from 'yaml'
import type { ResourceFormRendererProps } from '../forms'
import type { ResourceCreateContext } from '../types'
import { CreateShell } from './create-shell'

type FormValues = { name: string; namespace: string; value: string }

const mocks = vi.hoisted(() => ({
  decide: vi.fn(),
  preflight: vi.fn(),
  execute: vi.fn(),
  prepare: undefined as
    | (() => Promise<{
        content: string
        expectedApiVersion: string
        expectedKind: string
        resourceGroup: string
      }>)
    | undefined,
}))

vi.mock('@/i18n', async (original) => ({
  ...(await original<typeof import('@/i18n')>()),
  useI18n: () => ({
    localeCode: 'zh_CN',
    t: (key: string, fallback?: string) => fallback ?? key,
  }),
}))
vi.mock('@/features/platform/clusters/queries', () => ({
  clusterQueries: {
    list: () => ({
      queryKey: ['cluster-fixtures'],
      queryFn: async () => [{ id: 'a', name: '开发集群' }],
    }),
  },
}))
vi.mock('../api', () => ({
  decideResourceCreateScope: mocks.decide,
  listAuthorizedNamespaces: async () => [{ name: 'alpha' }, { name: 'beta' }],
  preflightResourceCreate: mocks.preflight,
  executeResourceCreate: mocks.execute,
}))
vi.mock('@/components/k8s-yaml-editor', () => ({
  K8sYamlEditor: (props: {
    value: string
    readOnly: boolean
    applyDisabled: boolean
    onChange: (value: string) => void
    onApply: () => void
  }) => (
    <>
      <textarea
        aria-label="YAML"
        readOnly={props.readOnly}
        value={props.value}
        onInput={(event) => props.onChange(event.currentTarget.value)}
      />
      <button disabled={props.applyDisabled} onClick={props.onApply}>
        预检
      </button>
    </>
  ),
}))
vi.mock('antd', async (original) => ({
  ...(await original<typeof import('antd')>()),
  Select: (props: {
    id: string
    disabled?: boolean
    options?: { label: string; value: string }[]
    value?: string
    onChange: (value?: string) => void
  }) => (
    <select
      id={props.id}
      disabled={props.disabled}
      value={props.value ?? ''}
      onChange={(event) => props.onChange(event.target.value || undefined)}
    >
      <option value="">—</option>
      {props.options?.map(({ value, label }) => (
        <option key={value} value={value}>
          {label}
        </option>
      ))}
    </select>
  ),
}))
vi.mock('../registry', () => ({
  hasResourceCreateForm: (kind?: string) =>
    ['ConfigMap', 'Secret', 'CronJob', 'Namespace'].includes(kind ?? ''),
  loadResourceCreateForm: async (kind: string) => ({
    defaultValues: (context: { namespace: string }) => ({
      name: 'example',
      namespace: context.namespace,
      value: 'synthetic',
    }),
    buildManifest: (values: FormValues) => ({
      kind,
      apiVersion: 'v1',
      metadata: { name: values.name, namespace: values.namespace },
      data: { token: values.value },
    }),
    prepareManifest: mocks.prepare,
    renderForm: ({ value, onChange, registerValidate }: ResourceFormRendererProps<FormValues>) => {
      registerValidate?.(async () => value)
      return (
        <div>
          <input
            aria-label="表单名称"
            value={value.name}
            onInput={(event) => onChange({ ...value, name: event.currentTarget.value })}
          />
          <input
            aria-label="表单命名空间"
            value={value.namespace}
            onInput={(event) => onChange({ ...value, namespace: event.currentTarget.value })}
          />
        </div>
      )
    },
  }),
}))

const context = {
  clusterId: 'a',
  defaultNamespace: 'alpha',
  expectedKind: 'ConfigMap',
  expectedApiVersion: 'v1',
  resourceGroup: 'configuration',
  scopeMode: 'namespace',
  source: 'list',
} satisfies ResourceCreateContext
const defaultTemplate = 'apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: example\n'
let root: Root
let container: HTMLDivElement
let client: QueryClient

async function render(overrides: Partial<ResourceCreateContext> = {}, allowGlobalYaml = false) {
  await act(async () => {
    root.render(
      <QueryClientProvider client={client}>
        <App>
          <CreateShell
            context={{ ...context, ...overrides }}
            allowGlobalYaml={allowGlobalYaml}
            targets={[{ ...context, ...overrides }]}
          />
        </App>
      </QueryClientProvider>,
    )
  })
  await until(() => expect(container.textContent).toContain('开发集群'))
}

async function until(assertion: () => void) {
  await vi.waitFor(async () => {
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0))
    })
    assertion()
  })
}

async function click(query: () => HTMLElement | undefined) {
  await until(() => expect(query()).toBeDefined())
  await act(async () => query()?.click())
}

function button(label: string) {
  return Array.from(container.querySelectorAll('button')).find(
    (item) => item.textContent?.trim().replace('预 检', '预检') === label,
  )
}

async function addForm() {
  await click(() => button('添加资源'))
  await until(() => expect(button('生成 YAML')).toBeDefined())
}

async function enter(label: string, value: string) {
  const input = container.querySelector<HTMLInputElement | HTMLTextAreaElement>(
    `[aria-label="${label}"]`,
  )!
  await act(async () => {
    Object.getOwnPropertyDescriptor(Object.getPrototypeOf(input), 'value')!.set!.call(input, value)
    input.dispatchEvent(new Event('input', { bubbles: true }))
  })
}

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  vi.stubGlobal(
    'matchMedia',
    vi.fn(() => ({
      matches: false,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    })),
  )
  vi.clearAllMocks()
  mocks.prepare = undefined
  mocks.decide.mockReset().mockResolvedValue({ allowed: true })
  mocks.preflight.mockReset().mockResolvedValue({ ready: true, contentHash: 'hash', items: [] })
  mocks.execute.mockReset().mockResolvedValue({ operationId: 'operation-a', items: [] })
  container = document.createElement('div')
  document.body.append(container)
  root = createRoot(container)
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
})

afterEach(async () => {
  await act(async () => root.unmount())
  client.clear()
  container.remove()
})

describe('Resource creation card content', () => {
  it('lets preflight authorize the entered name of a Namespace', async () => {
    mocks.decide.mockResolvedValue({ allowed: false })
    await render({ expectedKind: 'Namespace', scopeMode: 'cluster', resourceGroup: 'namespaces' })
    await addForm()
    await enter('表单名称', 'team-one')
    await click(() => button('生成 YAML'))
    await until(() => expect(button('预检')?.disabled).toBe(false))
    await click(() => button('预检'))
    await until(() => expect(button('确认创建')?.disabled).toBe(false))
    expect(mocks.decide).not.toHaveBeenCalled()
    const [, request] = mocks.preflight.mock.calls[0]
    expect(request.defaultNamespace).toBeUndefined()
    expect(parse(request.content)).toMatchObject({
      kind: 'Namespace',
      metadata: { name: 'team-one' },
    })
  })

  it('uses the selected form namespace and submits the exact preflight YAML', async () => {
    await render()
    expect(container.querySelector('[role=tab]')).toBeNull()
    await addForm()
    await enter('表单命名空间', 'beta')
    await enter('表单名称', 'updated')
    expect(button('预检')?.disabled).toBe(true)
    await click(() => button('生成 YAML'))
    await until(() => expect(button('预检')?.disabled).toBe(false))
    await click(() => button('预检'))
    await until(() => expect(button('确认创建')?.disabled).toBe(false))

    expect(mocks.decide).toHaveBeenLastCalledWith(
      'a',
      expect.objectContaining({ namespace: 'beta' }),
    )
    const [, request] = mocks.preflight.mock.calls[0]
    expect(request).toMatchObject({ source: 'form', defaultNamespace: 'beta' })
    expect(request.content).toMatch(/^kind: ConfigMap\n/)
    expect(parse(request.content)).toMatchObject({
      metadata: { name: 'updated', namespace: 'beta' },
    })
    expect(container.querySelector('textarea')?.value).toBe(request.content)

    let finish!: (result: unknown) => void
    mocks.execute.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve
        }),
    )
    await click(() => button('确认创建'))
    await until(() => expect(container.querySelector('textarea')?.readOnly).toBe(true))
    expect(button('生成 YAML')?.disabled).toBe(true)
    expect(mocks.execute).toHaveBeenCalledWith('a', request, expect.any(String))
    await act(async () => finish({ operationId: 'operation-a', items: [] }))
    await until(() => expect(container.textContent).toContain('创建结果'))
  })

  it('opens the generated Secret preview with masked values while preserving the request', async () => {
    await render({ expectedKind: 'Secret' })
    await addForm()
    await click(() => button('生成 YAML'))
    await until(() => expect(button('预检')?.disabled).toBe(false))
    await click(() => button('预检'))
    await until(() => expect(button('确认创建')?.disabled).toBe(false))
    expect(container.textContent).toContain('生成的 YAML（敏感值已隐藏）')
    expect(parse(container.querySelector('code')!.textContent!)).toMatchObject({
      data: { token: '••••' },
    })
    const [, request] = mocks.preflight.mock.calls[0]
    expect(parse(request.content)).toMatchObject({ data: { token: 'synthetic' } })
    await click(() => button('确认创建'))
    await until(() => expect(mocks.execute).toHaveBeenCalledWith('a', request, expect.any(String)))
  })

  it('masks each Secret in the combined YAML without modifying either submitted document', async () => {
    await render({ expectedKind: 'Secret' }, true)
    await addForm()
    await addForm()
    await click(() => button('生成 YAML'))
    await until(() => expect(button('预检')?.disabled).toBe(false))
    const preview = container.querySelector('code')!.textContent!
    expect(preview.match(/••••/g)).toHaveLength(2)
    expect(preview).not.toContain('synthetic')
    expect(preview).toContain('---')
    await click(() => button('预检'))
    await until(() => expect(button('确认创建')?.disabled).toBe(false))
    expect(mocks.preflight.mock.calls[0][1].content.match(/synthetic/g)).toHaveLength(2)
  })

  it('keeps YAML preflight disabled until an errored permission lookup is retried', async () => {
    mocks.decide.mockRejectedValueOnce(new Error('permission service unavailable'))
    await render({ expectedKind: 'Lease' })
    await enter('YAML', defaultTemplate.replace('ConfigMap', 'Lease'))
    await until(() => expect(container.textContent).toContain('permission service unavailable'))
    expect(button('预检')?.disabled).toBe(true)
    expect(mocks.preflight).not.toHaveBeenCalled()
    await click(() => button('重试读取创建权限'))
    await until(() => expect(button('预检')?.disabled).toBe(false))
  })

  it('invalidates preflight on form edits, retaining both drafts', async () => {
    await render()
    await addForm()
    await enter('表单名称', 'changed-form')
    await click(() => button('生成 YAML'))
    await until(() => expect(button('预检')?.disabled).toBe(false))
    await click(() => button('预检'))
    await until(() => expect(button('确认创建')?.disabled).toBe(false))
    await enter('表单名称', 'newer-form')
    await until(() => expect(button('预检')).toBeDefined())
    expect(button('确认创建')).toBeUndefined()
    await enter('YAML', 'yaml-draft')
    expect(container.querySelector<HTMLInputElement>('[aria-label="表单名称"]')?.value).toBe(
      'newer-form',
    )
    await until(() =>
      expect(container.querySelector<HTMLTextAreaElement>('textarea')?.value).toBe('yaml-draft'),
    )
  })

  it('requires one namespace for a YAML-only namespaced resource and blocks denied scopes', async () => {
    mocks.decide.mockImplementation(async (_cluster, target) => ({
      allowed: target.namespace === 'beta',
      reason: 'scope denied',
    }))
    await render({ expectedKind: 'Lease', defaultNamespace: undefined })
    await until(() => expect(button('预检')?.disabled).toBe(true))
    await enter('YAML', defaultTemplate.replace('ConfigMap', 'Lease'))
    expect(mocks.decide).not.toHaveBeenCalled()
    const select = container.querySelector<HTMLSelectElement>(
      '.soha-resource-create-namespace select',
    )!
    await until(() => expect(select.options.length).toBe(3))
    const choose = (value: string) =>
      act(async () => {
        select.value = value
        select.dispatchEvent(new Event('change', { bubbles: true }))
      })
    await choose('alpha')
    await until(() => expect(container.textContent).toContain('scope denied'))
    expect(button('预检')?.disabled).toBe(true)
    expect(mocks.preflight).not.toHaveBeenCalled()
    await choose('beta')
    await until(() => expect(button('预检')?.disabled).toBe(false))
    await click(() => button('预检'))
    await until(() =>
      expect(mocks.preflight).toHaveBeenCalledWith(
        'a',
        expect.objectContaining({
          source: 'list',
          defaultNamespace: 'beta',
          expectedKind: 'Lease',
          content: defaultTemplate.replace('ConfigMap', 'Lease'),
        }),
      ),
    )
  })

  it('checks the actual prepared target before sending a workload snapshot to preflight', async () => {
    mocks.prepare = async () => ({
      content:
        'apiVersion: workloads.soha.io/v1alpha1\nkind: WorkloadCronJob\nmetadata: {name: one}\n',
      expectedKind: 'WorkloadCronJob',
      expectedApiVersion: 'workloads.soha.io/v1alpha1',
      resourceGroup: 'extensions',
    })
    mocks.decide.mockImplementation(async (_cluster, target) => ({
      allowed: target.kind === 'CronJob',
      reason: 'snapshot target denied',
    }))
    await render({
      expectedKind: 'CronJob',
      expectedApiVersion: 'batch/v1',
      resourceGroup: 'workloads',
    })
    await addForm()
    await click(() => button('生成 YAML'))
    await until(() => expect(container.textContent).toContain('snapshot target denied'))
    expect(mocks.decide).toHaveBeenLastCalledWith('a', {
      action: 'create',
      apiVersion: 'workloads.soha.io/v1alpha1',
      kind: 'WorkloadCronJob',
      namespace: 'alpha',
      resourceGroup: 'extensions',
    })
    expect(mocks.preflight).not.toHaveBeenCalled()
  })

  it('allows manual additions after generation, and never submits a stale review', async () => {
    await render()
    await addForm()
    await click(() => button('生成 YAML'))
    await until(() => expect(button('预检')?.disabled).toBe(false))
    const original = container.querySelector('textarea')!.value
    expect(mocks.preflight).not.toHaveBeenCalled()
    await click(() => button('预检'))
    await until(() => expect(button('确认创建')?.disabled).toBe(false))
    const edited = original + 'immutable: true\n'
    await enter('YAML', edited)
    expect(button('确认创建')).toBeUndefined()
    await click(() => button('生成 YAML'))
    await click(() => button('保留 YAML'))
    await until(() => expect(container.querySelector('textarea')?.value).toBe(edited))
    await click(() => button('预检'))
    await until(() => expect(button('确认创建')?.disabled).toBe(false))
    await click(() => button('确认创建'))
    await until(() =>
      expect(mocks.execute).toHaveBeenCalledWith(
        'a',
        expect.objectContaining({ content: edited }),
        expect.any(String),
      ),
    )
  })

  it('detects different kinds and selects global authorization only with the matching permission', async () => {
    await render({}, true)
    await addForm()
    await click(() => button('生成 YAML'))
    await until(() => expect(button('预检')?.disabled).toBe(false))
    const multi =
      container.querySelector('textarea')!.value +
      '---\napiVersion: v1\nkind: Namespace\nmetadata: { name: team }\n'
    await enter('YAML', multi)
    await until(() => expect(container.textContent).toContain('识别到 2 个资源'))
    await click(() => button('预检'))
    await until(() =>
      expect(mocks.preflight).toHaveBeenCalledWith('a', {
        content: multi,
        source: 'global_yaml',
        defaultNamespace: 'alpha',
      }),
    )
    await render({}, false)
    expect(button('预检')?.disabled).toBe(true)
    expect(button('确认创建')?.disabled).not.toBe(false)
    expect(mocks.execute).not.toHaveBeenCalled()
  })

  it('blocks invalid syntax, field types and multi-document submissions without global permission', async () => {
    await render()
    await enter('YAML', defaultTemplate)
    await until(() => expect(button('预检')?.disabled).toBe(false))
    for (const text of [
      defaultTemplate + 'data: [',
      defaultTemplate + 'immutable: wrong',
      defaultTemplate + '---\n' + defaultTemplate,
    ]) {
      await enter('YAML', text)
      await until(() => expect(button('预检')?.disabled).toBe(true))
      await click(() => button('预检'))
    }
    expect(mocks.preflight).not.toHaveBeenCalled()
  })
})
