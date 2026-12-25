/** @vitest-environment jsdom */

import { act, StrictMode, useEffect, type ComponentProps } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from 'antd'
import type Editor from '@monaco-editor/react'
import type { DiffEditor } from '@monaco-editor/react'
import { K8sYamlEditor } from './k8s-yaml-editor'

const monaco = vi.hoisted(() => ({
  props: {} as ComponentProps<typeof DiffEditor>,
  detach: vi.fn(),
  releaseOriginal: vi.fn(),
  releaseDraft: vi.fn(),
  modified: '',
  changes: 0,
  edits: new Set<() => void>(),
  diffs: new Set<() => void>(),
  navigate: vi.fn(),
  reveal: vi.fn(),
  position: vi.fn(),
  setValue: vi.fn(),
  executeEdits: vi.fn(),
  pushUndoStop: vi.fn(),
  editProps: {} as ComponentProps<typeof Editor>,
  enabledRuntime: false,
  setMarkers: vi.fn(),
  getMarkers: vi.fn(() => [] as unknown[]),
  format: vi.fn(async () => undefined),
  focus: vi.fn(),
  revealPosition: vi.fn(),
  disposeYaml: vi.fn(),
}))

const runtime = {
  MarkerSeverity: { Error: 8, Warning: 4 },
  editor: {
    defineTheme: vi.fn(),
    setTheme: vi.fn(),
    getModelMarkers: monaco.getMarkers,
    setModelMarkers: monaco.setMarkers,
    onDidChangeMarkers: () => ({ dispose: vi.fn() }),
  },
}

vi.mock('@monaco-editor/react', () => ({
  loader: { config: vi.fn() },
  useMonaco: () => (monaco.enabledRuntime ? runtime : null),
  default: function MonacoEditor(props: ComponentProps<typeof Editor>) {
    monaco.editProps = props
    useEffect(() => {
      const model = {
        uri: new URL('file:///k8s/test/standalone.yaml'),
        isDisposed: () => false,
        validatePosition: (position: unknown) => position,
        getLineMaxColumn: () => 80,
        onDidChangeContent: () => ({ dispose: vi.fn() }),
      }
      const editor = {
        getModel: () => model,
        getPosition: () => ({ lineNumber: 1, column: 1 }),
        onDidChangeCursorPosition: () => ({ dispose: vi.fn() }),
        setModel: vi.fn(),
        getAction: () => ({ isSupported: () => true, run: monaco.format }),
        setPosition: monaco.position,
        revealPositionInCenter: monaco.revealPosition,
        focus: monaco.focus,
      }
      props.onMount?.(
        editor as unknown as Parameters<NonNullable<typeof props.onMount>>[0],
        {} as never,
      )
    }, [])
    return <div data-testid="plain-editor" />
  },
  DiffEditor: (props: ComponentProps<typeof DiffEditor>) => {
    monaco.props = props
    useEffect(() => {
      monaco.modified = props.modified ?? ''
      const subscribe = (listeners: Set<() => void>, callback: () => void) => {
        listeners.add(callback)
        return { dispose: () => listeners.delete(callback) }
      }
      const models = {
        original: { dispose: monaco.releaseOriginal },
        modified: {
          dispose: monaco.releaseDraft,
          getLineCount: () => monaco.modified.split('\n').length,
          getFullModelRange: () => ({
            startLineNumber: 1,
            startColumn: 1,
            endLineNumber: 1,
            endColumn: 1,
          }),
        },
      }
      const editor = {
        getModel: () => models,
        setModel: monaco.detach,
        getLineChanges: () =>
          Array.from({ length: monaco.changes }, () => ({
            originalStartLineNumber: monaco.modified.split('\n').length,
            originalEndLineNumber: monaco.modified.split('\n').length,
            modifiedStartLineNumber: monaco.modified.split('\n').length,
            modifiedEndLineNumber: monaco.modified.split('\n').length,
          })),
        getOriginalEditor: () => ({ getValue: () => monaco.props.original ?? '' }),
        onDidUpdateDiff: (callback: () => void) => subscribe(monaco.diffs, callback),
        getModifiedEditor: () => ({
          getValue: () => monaco.modified,
          createDecorationsCollection: () => ({ set: vi.fn(), clear: vi.fn() }),
          onDidChangeCursorPosition: () => ({ dispose: vi.fn() }),
          getPosition: () => ({ lineNumber: 1, column: 1 }),
          getModel: () => models.modified,
          getAction: () => ({ isSupported: () => true, run: monaco.format }),
          setValue: (next: string) => {
            monaco.setValue(next)
            monaco.modified = next
          },
          executeEdits: (source: string, edits: Array<{ text: string }>) => {
            monaco.executeEdits(source, edits)
            monaco.modified = edits[0]?.text ?? ''
            monaco.edits.forEach((notify) => notify())
          },
          pushUndoStop: monaco.pushUndoStop,
          onDidChangeModelContent: (callback: (event: { changes: never[] }) => void) =>
            subscribe(monaco.edits, () => callback({ changes: [] })),
          setPosition: monaco.position,
          revealLineInCenter: monaco.reveal,
        }),
        goToDiff: monaco.navigate,
      }
      props.onMount?.(
        editor as unknown as Parameters<NonNullable<typeof props.onMount>>[0],
        {} as never,
      )
      // The real wrapper calls onMount once per editor instance.
    }, [])
    return <div data-testid="diff-editor" />
  },
}))
vi.mock('monaco-yaml', () => ({
  configureMonacoYaml: vi.fn(() => ({ dispose: monaco.disposeYaml })),
}))
vi.mock('monaco-editor', () => ({}))
vi.mock('./monaco-yaml-language', () => ({ ensureYamlLanguage: vi.fn() }))
vi.mock('@/i18n', () => ({
  useI18n: () => ({ localeCode: 'en_US', t: (_: string, fallback: string) => fallback }),
}))
vi.mock('@/stores/preferences-store', () => ({ usePreferencesStore: () => 'light' }))

let container: HTMLDivElement
let root: ReturnType<typeof createRoot>
let props: ComponentProps<typeof K8sYamlEditor>

function render(overrides: Partial<typeof props> = {}) {
  props = { ...props, ...overrides }
  act(() =>
    root.render(
      <StrictMode>
        <App>
          <K8sYamlEditor {...props} />
        </App>
      </StrictMode>,
    ),
  )
}

function button(text: string) {
  const result = [...container.querySelectorAll('button')].find(
    (item) => item.textContent === text || item.getAttribute('aria-label') === text,
  )
  if (!result) throw new Error(`Missing button: ${text}`)
  return result
}

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  monaco.changes = 0
  monaco.modified = ''
  monaco.navigate.mockClear()
  monaco.reveal.mockClear()
  monaco.position.mockClear()
  monaco.setValue.mockClear()
  monaco.executeEdits.mockClear()
  monaco.pushUndoStop.mockClear()
  monaco.enabledRuntime = false
  monaco.setMarkers.mockClear()
  monaco.getMarkers.mockReset().mockReturnValue([])
  monaco.format.mockReset().mockResolvedValue(undefined)
  monaco.focus.mockClear()
  monaco.revealPosition.mockClear()
  monaco.disposeYaml.mockClear()
  props = {
    value: 'replicas: 1',
    original: 'replicas: 1',
    onChange: vi.fn(),
    onReset: vi.fn(),
    onSave: vi.fn(),
    onApply: vi.fn(),
  }
  container = document.createElement('div')
  document.body.appendChild(container)
  root = createRoot(container)
})

afterEach(() => {
  act(() => root.unmount())
  expect(monaco.edits.size).toBe(0)
  expect(monaco.diffs.size).toBe(0)
  container.remove()
  vi.unstubAllGlobals()
})

describe('Kubernetes YAML diff editor', () => {
  it('opens a read-only resource without draft mutation controls', () => {
    render({ original: undefined, readOnly: true, header: <strong>Selected resource</strong> })
    expect(container.querySelector('.soha-k8s-yaml-body')?.textContent).toContain(
      'Selected resource',
    )
    expect(monaco.editProps.options?.readOnly).toBe(true)
    expect(container.textContent).toContain('YAML · Read-only')
    expect(container.textContent).toContain('Resource content · Read-only')
    expect(container.textContent).not.toContain('Draft · Editable')
    expect(container.querySelector<HTMLElement>('.soha-k8s-yaml-workspace')?.style.background).toBe(
      '',
    )
    expect(container.textContent).not.toContain('Save Draft')
    expect(container.textContent).not.toContain('Apply')
    expect(container.textContent).not.toContain('Reset')
  })

  it('opens a two-sided read-only comparison without an edit mode or mutation controls', () => {
    render({ value: 'replicas: 2', readOnly: true, mode: 'comparison' })
    expect(monaco.props.options).toMatchObject({
      readOnly: true,
      originalEditable: false,
      renderSideBySide: true,
    })
    expect(container.querySelector('[data-testid="plain-editor"]')).toBeNull()
    expect(container.querySelectorAll('input[type="radio"]')).toHaveLength(2)
    expect(container.textContent).toContain('Left resource · Read-only')
    expect(container.textContent).toContain('Right resource · Read-only')
    expect(container.textContent).not.toContain('Save Draft')
    expect(container.textContent).not.toContain('Apply')
    expect(container.textContent).not.toContain('Reset')
  })

  it('keeps an ordinary read-only resource single-pane even when a baseline is supplied', () => {
    render({ value: 'replicas: 1', original: 'replicas: 1', readOnly: true })
    expect(container.querySelector('[data-testid="plain-editor"]')).not.toBeNull()
    expect(container.querySelector('[data-testid="diff-editor"]')).toBeNull()
    expect(container.querySelectorAll('input[type="radio"]')).toHaveLength(0)
    expect(container.textContent).toContain('Resource content · Read-only')
    expect(container.textContent).not.toContain('Left resource · Read-only')
    expect(container.textContent).not.toContain('Right resource · Read-only')
    expect(container.textContent).not.toContain('Save Draft')
    expect(container.textContent).not.toContain('Apply')
    expect(container.textContent).not.toContain('Reset')
  })

  it('keeps the baseline read-only and disallows applying unchanged existing resources', () => {
    render()
    expect(container.querySelector('input[type="radio"]')).toBeNull()
    expect(container.querySelector('[data-testid="plain-editor"]')).toBeNull()
    expect(container.querySelector('[data-testid="diff-editor"]')).not.toBeNull()
    expect(container.querySelector('.soha-k8s-yaml-change')).toBeNull()
    expect(container.textContent).toContain('No changes')
    expect(button('Apply').disabled).toBe(true)
    expect(monaco.props.options).toMatchObject({
      originalEditable: false,
      ignoreTrimWhitespace: false,
      useInlineViewWhenSpaceIsLimited: true,
    })
  })

  it('waits for the resource baseline without mounting the creation editor or toolbar', () => {
    render({ value: '', original: undefined, loading: true })
    expect(container.querySelector('[aria-label="Loading YAML"]')).not.toBeNull()
    expect(container.querySelector('.soha-k8s-yaml-toolbar')).toBeNull()
    expect(container.querySelector('[data-testid="plain-editor"]')).toBeNull()

    render({ loading: false })
    expect(container.querySelector('.soha-k8s-yaml-toolbar')).toBeNull()
    expect(container.querySelector('[data-testid="plain-editor"]')).toBeNull()

    render({ error: new Error('YAML unavailable') })
    expect(container.textContent).toContain('YAML unavailable')
    expect(container.querySelector('[aria-label="Loading YAML"]')).toBeNull()

    render({ original: 'replicas: 1', value: 'replicas: 1', error: null })
    expect(container.querySelector('.soha-yaml-inline-toolbar')).not.toBeNull()
    expect(container.querySelector('[data-testid="diff-editor"]')).not.toBeNull()
  })

  it('keeps the same inline editor, saves the draft and requires approval of the reviewed changes', async () => {
    const original =
      'apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: api}\nspec: {replicas: 1}'
    const edited = original.replace('replicas: 1', 'replicas: 2')
    render({ original, value: original })
    const modelPath = monaco.props.modifiedModelPath
    expect(monaco.props.options).toMatchObject({
      renderSideBySide: false,
      ignoreTrimWhitespace: false,
      occurrencesHighlight: 'off',
      wordWrap: 'off',
    })
    expect(monaco.props.keepCurrentOriginalModel).toBe(true)
    expect(monaco.props.keepCurrentModifiedModel).toBe(true)
    act(() => {
      monaco.modified = edited
      monaco.edits.forEach((notify) => notify())
    })
    expect(props.onChange).toHaveBeenCalledWith(edited)
    render({ value: edited })
    expect(button('Apply').disabled).toBe(true)
    act(() => {
      monaco.changes = 1
      monaco.diffs.forEach((notify) => notify())
    })
    expect(container.querySelector('.soha-k8s-yaml-counts')?.textContent).toBe('+1−1')
    act(() => button('Next').click())
    expect(monaco.navigate).toHaveBeenCalledWith('next')
    act(() => button('Save Draft').click())
    expect(props.onSave).toHaveBeenCalledOnce()
    expect(monaco.props.modifiedModelPath).toBe(modelPath)
    await act(async () => button('Apply').click())
    const review = document.querySelector('.soha-yaml-review-patch')
    expect(review?.textContent).toContain('replicas: 1')
    expect(review?.textContent).toContain('replicas: 2')
    expect(review?.textContent).not.toContain('apiVersion')
    expect(props.onApply).not.toHaveBeenCalled()
    render({ serverChanged: true })
    expect(document.querySelector('.soha-yaml-review-patch')).toBeNull()
    expect(button('Apply').disabled).toBe(true)
    render({ serverChanged: false })
    await act(async () => button('Apply').click())
    const ok = document.querySelector<HTMLButtonElement>('.ant-modal-footer .ant-btn-primary')
    await act(async () => ok!.click())
    expect(props.onApply).toHaveBeenCalledOnce()
    render({ value: original.replace('replicas: 1', 'replicas: 3') })
    expect(monaco.executeEdits).toHaveBeenCalledTimes(1)
    expect(button('Apply').disabled).toBe(true)
  })
  it('keeps the directory and field navigation for independent read-only comparisons', () => {
    monaco.changes = 1
    render({ value: 'replicas: 2', readOnly: true, mode: 'comparison' })
    act(() => container.querySelectorAll<HTMLInputElement>('input[type="radio"]')[1].click())
    expect(container.querySelector('.soha-k8s-yaml-change')?.textContent).toContain('replicas')
    expect(container.querySelector('.soha-k8s-yaml-change-value.is-removed')?.textContent).toBe(
      '−1',
    )
    expect(container.querySelector('.soha-k8s-yaml-change-value.is-added')?.textContent).toBe('+2')
    act(() => button('Next').click())
    expect(monaco.reveal).toHaveBeenCalledWith(1)
    expect(monaco.position).toHaveBeenCalledWith({ lineNumber: 1, column: 1 })
  })

  it('does not overwrite in-flight local edits when stale value echoes arrive, while still syncing external resets', () => {
    render()
    act(() => {
      monaco.modified = '# replicas: 1'
      monaco.edits.forEach((notify) => notify())
      monaco.modified = '# preserved-ds-draft\nreplicas: 1'
      monaco.edits.forEach((notify) => notify())
    })
    expect(props.onChange).toHaveBeenNthCalledWith(1, '# replicas: 1')
    expect(props.onChange).toHaveBeenNthCalledWith(2, '# preserved-ds-draft\nreplicas: 1')
    // Simulate React committing the first keystroke while the editor already has newer keystrokes.
    render({ value: '# replicas: 1' })
    expect(monaco.modified).toBe('# preserved-ds-draft\nreplicas: 1')
    expect(monaco.executeEdits).not.toHaveBeenCalled()
    expect(monaco.setValue).not.toHaveBeenCalled()
    // Simulate React catching up to the latest keystroke.
    render({ value: '# preserved-ds-draft\nreplicas: 1' })
    expect(monaco.modified).toBe('# preserved-ds-draft\nreplicas: 1')
    expect(monaco.executeEdits).not.toHaveBeenCalled()
    // Simulate an external reset back to the baseline.
    render({ value: 'replicas: 1' })
    expect(monaco.modified).toBe('replicas: 1')
    expect(monaco.executeEdits).toHaveBeenCalledTimes(1)
    expect(monaco.pushUndoStop).toHaveBeenCalledTimes(1)
    expect(props.onChange).toHaveBeenCalledTimes(2)
  })

  it.each([
    ['busy', { applying: true }, { applying: false }],
    ['read-only', { readOnly: true, mode: 'comparison' }, { readOnly: false, mode: 'resource' }],
  ] as const)(
    'preserves in-flight edits when %s changes before the value prop updates, then accepts an external reset',
    (_label, changed, restored) => {
      render()
      act(() => {
        monaco.modified = '# in-flight edit\nreplicas: 1'
        monaco.edits.forEach((notify) => notify())
      })
      expect(props.onChange).toHaveBeenCalledWith('# in-flight edit\nreplicas: 1')
      expect(monaco.modified).toBe('# in-flight edit\nreplicas: 1')

      render(changed)
      expect(monaco.modified).toBe('# in-flight edit\nreplicas: 1')
      expect(monaco.executeEdits).not.toHaveBeenCalled()
      expect(monaco.setValue).not.toHaveBeenCalled()

      render({ ...restored, value: 'replicas: 2' })
      expect(monaco.modified).toBe('replicas: 2')
      expect(monaco.executeEdits).toHaveBeenCalledOnce()
      expect(monaco.pushUndoStop).toHaveBeenCalledOnce()
    },
  )

  it('blocks conflicts and failed loads while allowing an explicit latest-version comparison', () => {
    const compare = vi.fn()
    render({ value: 'edited', serverChanged: true, onCompareLatest: compare })
    expect(button('Apply').disabled).toBe(true)
    expect(container.textContent).toContain('Your draft is preserved')
    act(() => button('Compare latest').click())
    expect(compare).toHaveBeenCalledOnce()
    render({ serverChanged: false, error: new Error('Resource unavailable') })
    expect(button('Apply').disabled).toBe(true)
    expect(container.textContent).toContain('Resource unavailable')
    render({ error: null, applying: true })
    expect(monaco.props.options?.readOnly).toBe(true)
    expect(button('Reset').disabled).toBe(true)
  })

  it('preserves permission guards and plain-editor creation/preflight behavior', () => {
    render({ value: 'edited', applyDisabled: true, applyDisabledReason: 'Read-only cluster' })
    expect(button('Apply').disabled).toBe(true)
    expect(container.textContent).toContain('Read-only cluster')
    render({
      mode: 'create',
      original: undefined,
      applyDisabled: false,
      applyDisabledReason: undefined,
    })
    expect(container.querySelector('[data-testid="plain-editor"]')).not.toBeNull()
    expect(monaco.editProps.options).toMatchObject({
      autoIndent: 'none',
      autoIndentOnPaste: false,
      formatOnPaste: false,
      formatOnType: false,
    })
    expect(button('Apply').disabled).toBe(false)
    expect(monaco.edits.size).toBe(0)
    act(() => button('Apply').click())
    expect(props.onApply).toHaveBeenCalledOnce()
  })
  it('detaches the comparison before disposing its retained models on unmount', () => {
    render({ original: 'kind: Pod', value: 'kind: Pod' })
    monaco.detach.mockClear()
    monaco.releaseOriginal.mockClear()
    monaco.releaseDraft.mockClear()
    render({ original: undefined })
    act(() => root.unmount())
    expect(monaco.detach).toHaveBeenCalledWith(null)
    expect(monaco.releaseOriginal).toHaveBeenCalledTimes(1)
    expect(monaco.releaseDraft).toHaveBeenCalledTimes(1)
    expect(monaco.detach.mock.invocationCallOrder[0]).toBeLessThan(
      monaco.releaseOriginal.mock.invocationCallOrder[0],
    )
  })
})

describe('Kubernetes YAML diagnostics', () => {
  it('starts creation in the shared compact layout and runs preflight directly', () => {
    render({
      mode: 'create',
      original: undefined,
      value: '',
      onSave: undefined,
      applyLabel: 'Preflight',
    })
    expect(container.querySelector('.soha-yaml-inline-toolbar')).not.toBeNull()
    expect(container.querySelector('.soha-k8s-yaml-footer')?.textContent).toContain('Ln 1, Col 1')
    expect(container.textContent).toContain('Awaiting input')
    expect(monaco.editProps.value).toBe('')
    expect(container.querySelector('[data-testid="diff-editor"]')).toBeNull()
    expect(container.querySelector('[aria-label="Next"]')).toBeNull()
    expect(button('Preflight').disabled).toBe(true)

    render({ value: 'apiVersion: v1\nkind: ConfigMap\nmetadata: {name: example}\n' })
    act(() => button('Preflight').click())
    expect(props.onApply).toHaveBeenCalledOnce()
    expect(document.querySelector('[role="dialog"]')).toBeNull()
  })

  it('marks a blocking draft issue and opens its location, then allows corrected YAML', () => {
    monaco.enabledRuntime = true
    render({
      mode: 'create',
      original: undefined,
      onSave: undefined,
      value: 'apiVersion: v1\nkind: 42\nmetadata: {name: example}\n',
      analysis: {
        resources: [],
        issues: [{ message: 'kind must be a string.', line: 2, column: 7 }],
      },
    })
    expect(container.querySelector('.soha-k8s-yaml-diagnostics')).toBeNull()
    act(() => button('1 diagnostics').click())
    const diagnostic = container.querySelector<HTMLButtonElement>(
      '.soha-k8s-yaml-diagnostics button',
    )
    expect(diagnostic?.textContent).toContain('Line 2, column 7')
    expect(diagnostic?.textContent).toContain('kind must be a string.')
    expect(monaco.setMarkers).toHaveBeenLastCalledWith(expect.anything(), 'soha-k8s-yaml', [
      expect.objectContaining({ startLineNumber: 2, startColumn: 7, severity: 8 }),
    ])
    expect(button('Apply').disabled).toBe(true)
    expect(container.textContent).not.toContain('Save Draft')
    act(() => diagnostic?.click())
    expect(monaco.position).toHaveBeenCalledWith({ lineNumber: 2, column: 7 })
    expect(monaco.revealPosition).toHaveBeenCalledWith({ lineNumber: 2, column: 7 })
    expect(monaco.focus).toHaveBeenCalledOnce()

    render({
      value: 'apiVersion: v1\nkind: ConfigMap\nmetadata: {name: example}\n',
      analysis: { resources: [], issues: [] },
    })
    expect(container.querySelector('.soha-k8s-yaml-diagnostics')).toBeNull()
    expect(monaco.setMarkers).toHaveBeenLastCalledWith(expect.anything(), 'soha-k8s-yaml', [])
    expect(button('Apply').disabled).toBe(false)
  })

  it('offers formatting and treats worker schema hints as advisory for a valid draft', async () => {
    monaco.enabledRuntime = true
    monaco.getMarkers.mockReturnValue([
      { startLineNumber: 5, startColumn: 13, message: 'Incorrect type. Expected "integer".' },
    ])
    render({
      mode: 'create',
      original: undefined,
      value:
        'apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: example}\nspec:\n  replicas: "3"\n',
    })
    act(() => button('1 diagnostics').click())
    const diagnostics = container.querySelector('.soha-k8s-yaml-diagnostics')
    expect(diagnostics?.textContent).toContain('HintLine 5, column 13')
    expect(button('Apply').disabled).toBe(false)
    await act(async () => button('Format YAML').click())
    expect(monaco.format).toHaveBeenCalledOnce()

    render({ value: 'apiVersion: apps/v1\nkind: [\n' })
    expect(button('Apply').disabled).toBe(true)
    expect(button('Format YAML').disabled).toBe(true)
  })

  it('reports inline formatting failures with a message without changing the draft', async () => {
    const initial = 'apiVersion: v1\nkind:   Pod\nmetadata: {name: example}\n'
    monaco.format.mockRejectedValueOnce(new Error('worker unavailable'))
    render({ value: initial, original: initial })

    await act(async () => button('Format YAML').click())
    expect(document.body.querySelector('.ant-message-error')?.textContent).toContain(
      'Unable to format YAML.',
    )
    expect(container.querySelector('.soha-k8s-yaml-workspace .ant-alert-error')).toBeNull()
    expect(monaco.modified).toBe(initial)
    expect(props.onChange).not.toHaveBeenCalled()
  })
})
